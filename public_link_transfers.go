package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"image/png"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
)

type linkPresentation struct {
	Archive bool   `json:"archive"`
	Resume  bool   `json:"resume"`
	Preview bool   `json:"preview"`
	Title   string `json:"title"`
	Logo    string `json:"logo"`
}

func (p linkPresentation) valid() bool {
	if len(p.Title) > 180 || !utf8.ValidString(p.Title) || strings.IndexFunc(p.Title, unicode.IsControl) >= 0 {
		return false
	}
	if p.Logo == "" {
		return true
	}
	if len(p.Logo) > 8192 {
		return false
	}
	raw, e := base64.StdEncoding.Strict().DecodeString(p.Logo)
	if e != nil || base64.StdEncoding.EncodeToString(raw) != p.Logo {
		return false
	}
	cfg, e := png.DecodeConfig(bytes.NewReader(raw))
	return e == nil && cfg.Width <= 256 && cfg.Height <= 256
}

func (p linkPresentation) heading() string {
	var logo string
	if p.Logo != "" {
		logo = `<img width="60" height="60" style="object-fit:contain;display:block;margin-bottom:.75rem" alt="" src="data:image/png;base64,` + html.EscapeString(p.Logo) + `">`
	}
	return logo + html.EscapeString(p.Title)
}

func (l *publicLink) inlineMedia(name string) string {
	if !l.Presentation.Preview || l.Limit > 0 {
		return ""
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".pdf":
		return "application/pdf"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wave"
	case ".ogg":
		return "application/ogg"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	}
	return ""
}

func (l *publicLink) preview(f *os.File, name string) string {
	mime := l.inlineMedia(name)
	if mime == "" {
		return ""
	}
	var data [512]byte
	n, _ := f.ReadAt(data[:], 0)
	if n == 0 || http.DetectContentType(data[:n]) != mime {
		return ""
	}
	return mime
}

func (l *publicLink) previewLink(w io.Writer, name, target string) {
	if l.inlineMedia(name) != "" {
		fmt.Fprintf(w, `<a rel="noreferrer" href="%s">Открыть в браузере</a>`, html.EscapeString(target))
	}
}

// The journal shares the private Entware installation volume with panel
// settings. Never create it in a published USB directory. Only explicitly
// selected links are restored, and stale records are removed on configuration changes.
type archivedLinkEvent struct {
	Link  string
	Event linkDownloadEvent
}

func (s *Service) syncLinkJournal(c linkConfig, force bool) {
	j := &s.shares.public.journal
	j.mu.Lock()
	defer j.mu.Unlock()
	enabled := map[string]bool{}
	for _, l := range c.Links {
		if l.Presentation.Archive {
			enabled[l.ID] = true
		}
	}
	file := s.linkPath() + ".history"
	if !j.loaded {
		j.loaded = true
		f, e := os.Open(file)
		if e == nil {
			defer f.Close()
			var entries []archivedLinkEvent
			data, err := io.ReadAll(io.LimitReader(f, 128<<10))
			if err != nil || len(data) >= 128<<10 || json.Unmarshal(data, &entries) != nil || len(entries) > 128 {
				j.archiveError = true
			} else {
				prior := make([]linkDownloadEvent, 0, len(entries))
				for _, entry := range entries {
					if !enabled[entry.Link] {
						j.dirty = true
						continue
					}
					d := entry.Event
					d.ID = entry.Link
					d.Archive = true
					if d.Time <= 0 || d.Bytes < 0 || len(d.Login) > 64 || len(d.Peer) > 64 || len(d.Client) > 64 {
						continue
					}
					prior = append(prior, d)
				}
				j.events = append(prior, j.events...)
				if len(j.events) > 128 {
					j.events = j.events[len(j.events)-128:]
				}
			}
		} else if !os.IsNotExist(e) {
			j.archiveError = true
		}
	}
	if force {
		for i := range j.events {
			if !enabled[j.events[i].ID] {
				j.events[i].Archive = false
			}
		}
	}
	if force && len(enabled) == 0 {
		e := os.Remove(file)
		j.archiveError = e != nil && !os.IsNotExist(e)
		j.dirty = j.archiveError
		return
	}
	if !force && (!j.dirty || time.Since(j.lastFlush) < time.Minute) {
		return
	}
	entries := []archivedLinkEvent{}
	for _, d := range j.events {
		if enabled[d.ID] && d.Archive {
			entries = append(entries, archivedLinkEvent{d.ID, d})
		}
	}
	j.lastFlush = time.Now()
	if len(entries) == 0 {
		e := os.Remove(file)
		j.archiveError = e != nil && !os.IsNotExist(e)
	} else {
		j.archiveError = writeJSON(file, entries) != nil
	}
	j.dirty = j.archiveError
}

func (j *downloadJournal) failed() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.archiveError
}

type linkTransfer struct {
	id, link, login string
	size, offset    int64
	start           time.Time
	sent            atomic.Int64
	cancel          context.CancelFunc
	stopped         atomic.Bool
}

type linkTransfers struct {
	mu   sync.Mutex
	live map[string]*linkTransfer
}

func (a *linkTransfers) begin(l publicLink, user string, offset int64, cancel context.CancelFunc) *linkTransfer {
	t := &linkTransfer{id: randHex(16), link: l.ID, login: user, size: l.Size, offset: offset, start: time.Now(), cancel: cancel}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.live == nil {
		a.live = map[string]*linkTransfer{}
	}
	a.live[t.id] = t
	return t
}

func (a *linkTransfers) end(t *linkTransfer) {
	if t == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.live, t.id)
}

func (a *linkTransfers) rows(id string) []M {
	a.mu.Lock()
	defer a.mu.Unlock()
	rows := []M{}
	for _, t := range a.live {
		if t.link != id || t.stopped.Load() {
			continue
		}
		count := t.sent.Load()
		rows = append(rows, M{"id": t.id, "login": t.login, "bytes": t.offset + count, "size": t.size, "started": t.start.Unix(), "speed": int64(float64(count) / max(time.Since(t.start).Seconds(), 0.05))})
	}
	return rows
}

func (a *linkTransfers) stop(id, tid string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := a.live[tid]
	if t == nil || t.link != id || t.stopped.Swap(true) {
		return false
	}
	t.cancel()
	return true
}

// A paid attempt gets a unique strong ETag. Only a single suffix request
// with that If-Range, the same principal, unchanged file and grant may
// consume its checkpoint. An ordinary GET always reserves a new attempt.
type paidSuffix struct {
	login, object string
	sent, offset  int64
	expires       time.Time
}
type linkResumes struct {
	mu      sync.Mutex
	tickets map[string]paidSuffix
}

func suffixRange(r *http.Request) (string, int64) {
	if r.Method != "GET" || len(r.Header.Values("If-Range")) != 1 || len(r.Header.Values("Range")) != 1 {
		return "", 0
	}
	span := r.Header.Get("Range")
	pos, e := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(span, "bytes="), "-"), 10, 64)
	if e != nil || pos < 1 || span != "bytes="+strconv.FormatInt(pos, 10)+"-" {
		return "", 0
	}
	return r.Header.Get("If-Range"), pos
}

func (a *linkResumes) resume(r *http.Request, user, file string, take bool) (string, int64) {
	tag, pos := suffixRange(r)
	if pos <= 0 {
		return "", 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	ticket, ok := a.tickets[tag]
	if !ok || ticket.login != user || time.Now().After(ticket.expires) || pos > ticket.sent || pos <= ticket.offset || ticket.sent-pos > 1<<20 {
		return "", 0
	}
	if take {
		if file != ticket.object {
			return "", 0
		}
		delete(a.tickets, tag)
	}
	return tag, pos
}

func (a *linkResumes) save(tag, login, file string, offset, sent int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.tickets == nil {
		a.tickets = map[string]paidSuffix{}
	}
	now := time.Now()
	for k, ticket := range a.tickets {
		if now.After(ticket.expires) {
			delete(a.tickets, k)
		}
	}
	if len(a.tickets) >= 32 {
		oldest := ""
		for k, ticket := range a.tickets {
			if oldest == "" || ticket.expires.Before(a.tickets[oldest].expires) {
				oldest = k
			}
		}
		delete(a.tickets, oldest)
	}
	a.tickets[tag] = paidSuffix{login, file, sent, offset, now.Add(time.Hour)}
}
