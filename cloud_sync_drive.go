package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync/atomic"
	"time"

	"tailscalekeen/internal/drive"
)

// Private drive PUT is append-only. A dated snapshot keeps the extension,
// distinguishes equal basenames, and never needs to rename or remove a
// previously saved version. Repeating an uncertain PUT cannot overwrite it.
func cloudSyncLabel(name, stamp string, mtime int64) string {
	base := path.Base(name)
	ext := path.Ext(base)
	if len(ext) > 32 {
		ext = ""
	}
	base = strings.TrimSuffix(base, ext)
	suffix := " · " + time.Unix(mtime, 0).UTC().Format("2006-01-02 15-04-05") + " " + stamp[:16] + ext
	for i := range base {
		if len(suffix)+i > 176 {
			base = base[:i]
			break
		}
	}
	return base + suffix
}

type cloudSink struct {
	ctx          context.Context
	client       *http.Client
	base, secret string
	view         drive.View
}

func (c *cloudSink) folder(p *cloudSyncPlan) string {
	for _, it := range c.view.Items {
		if it.Parent == "" && strings.EqualFold(it.Name, p.Folder) {
			if it.ID == p.Parent && it.Name == p.Folder && it.Folder {
				return ""
			}
			return "conflict"
		}
	}
	if p.Parent != "" {
		return "conflict"
	}
	if len(c.view.Items) >= drive.MaxItems {
		return "space"
	}
	old := c.view.Revision
	view, ok := driveList(c.ctx, c.client, c.base, c.secret, M{"op": "mkdir", "parent": "", "name": p.Folder, "rev": old})
	if !ok || view.Revision == old {
		return "vps"
	}
	for _, it := range view.Items {
		if it.Parent == "" && it.Name == p.Folder && it.Folder {
			p.Parent = it.ID
			c.view = view
			return ""
		}
	}
	return "conflict"
}

// Stop before completing the request if the open file was changed during
// the transfer. Also re-open the selected path to catch atomic replacement.
type cloudReader struct {
	f           *os.File
	left        int64
	v           usbVolume
	name, stamp string
	changed     atomic.Bool
}

func (r *cloudReader) Read(b []byte) (int, error) {
	if r.left == 0 {
		return 0, io.EOF
	}
	n, e := r.f.Read(b[:min(int64(len(b)), r.left)])
	r.left -= int64(n)
	if r.left == 0 {
		current, _, stamp := cloudSyncFile(r.v, r.name)
		if current != nil {
			current.Close()
		}
		if stamp != r.stamp {
			r.changed.Store(true)
			return 0, io.ErrUnexpectedEOF
		}
	} else if e != nil {
		r.changed.Store(true)
	}
	return n, e
}

func (c *cloudSink) put(v usbVolume, p *cloudSyncPlan, name string) string {
	f, st, stamp := cloudSyncFile(v, name)
	if f == nil {
		return "source"
	}
	defer f.Close()
	prior, tracked := p.Copies[name]
	found := false
	label := cloudSyncLabel(name, stamp, int64(st.Mtim.Sec))
	for _, it := range c.view.Items {
		if it.Parent != p.Parent {
			continue
		}
		if tracked && it.ID == prior.ID && !it.Folder && it.Name == prior.Name {
			if prior.Stamp == stamp && it.Size == st.Size {
				return "unchanged"
			}
			found = true
		}
		if strings.EqualFold(label, it.Name) {
			return "conflict"
		}
	}
	if tracked && !found {
		return "conflict"
	}
	if len(c.view.Items) >= drive.MaxItems || c.view.Quota > 0 && st.Size > c.view.Quota-c.view.Used {
		return "space"
	}

	var body io.Reader
	reader := &cloudReader{f: f, left: st.Size, v: v, name: name, stamp: stamp}
	if st.Size > 0 {
		body = reader
	}
	req, e := http.NewRequestWithContext(c.ctx, "PUT", c.base+"/tsk-publish/"+randHex(24), body)
	if e != nil {
		return "vps"
	}
	req.ContentLength = st.Size
	req.SetBasicAuth("publisher", c.secret)
	req.Header.Set("X-Replica-Action", "drive-put")
	req.Header.Set("X-Drive-Rev", c.view.Revision)
	req.Header.Set("X-Drive-Parent", p.Parent)
	req.Header.Set("X-Drive-Name", url.PathEscape(label))
	res, e := c.client.Do(req)
	if e != nil {
		if reader.changed.Load() {
			return "source"
		}
		return "vps"
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusConflict:
		return "conflict"
	case http.StatusRequestEntityTooLarge, http.StatusInsufficientStorage:
		return "space"
	}
	if res.StatusCode != http.StatusOK || res.Header.Get("X-Replica-Protocol") != "2" {
		return "vps"
	}
	var view drive.View
	b, e := io.ReadAll(io.LimitReader(res.Body, 320<<10))
	if e != nil || len(b) >= 320<<10 || json.Unmarshal(b, &view) != nil || !view.Valid() || view.Revision == c.view.Revision {
		return "vps"
	}
	for _, it := range view.Items {
		if it.Name == label && it.Parent == p.Parent && !it.Folder && it.Size == st.Size {
			c.view = view
			p.Copies[name] = cloudSyncRecord{ID: it.ID, Name: label, Stamp: stamp}
			return "ok"
		}
	}
	return "vps"
}

func (s *Service) sendCloudSync(ctx context.Context, p *cloudSyncPlan) string {
	d, v := s.driveProfile(), s.cloudDisk()
	if v.ID == "" {
		return "offline"
	}
	if !p.matches(d, v) {
		return "conflict"
	}
	secret, err := s.drivePassword(d.Base)
	if err != nil {
		return "vps"
	}
	client, err := adminClient(ctx, d.Base, net.DefaultResolver.LookupNetIP)
	if err != nil {
		return "vps"
	}
	defer client.CloseIdleConnections()
	view, ok := driveList(ctx, client, d.Base, secret, M{"op": "list"})
	if !ok {
		return "vps"
	}
	dst := cloudSink{ctx: ctx, client: client, base: d.Base, secret: secret, view: view}
	create := p.Parent == ""
	if status := dst.folder(p); status != "" {
		return status
	}
	if create && writeJSON(s.cloudPlanFile(), p) != nil {
		return "vps"
	}
	replicaLongClient(client)
	result := "unchanged"
	missing := false
	for _, name := range p.Paths {
		if ctx.Err() != nil || s.updateActive() || !p.matches(s.driveProfile(), s.cloudDisk()) {
			return "conflict"
		}
		switch status := dst.put(v, p, name); status {
		case "ok":
			result = "ok"
			if writeJSON(s.cloudPlanFile(), p) != nil {
				return "vps"
			}
		case "unchanged":
		case "source":
			missing = true
		default:
			return status
		}
	}
	if missing {
		if result == "ok" {
			return "partial"
		}
		return "source"
	}
	return result
}

func (s *Service) executeCloudSync(parent context.Context, p cloudSyncPlan) {
	defer s.hub.mirror.Unlock()
	defer s.cloudJobs.busy.Store(false)
	ctx, cancel := context.WithTimeout(parent, time.Hour)
	defer cancel()
	p.State = s.sendCloudSync(ctx, &p)
	p.Last = time.Now().Unix()
	if p.Enabled {
		p.Next = p.Last + int64(p.Minutes*60)
	}
	if writeJSON(s.cloudPlanFile(), p) != nil {
		s.event("cloud_sync_write_failed", M{})
	}
}
