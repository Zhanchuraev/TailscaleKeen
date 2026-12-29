package cloudportal

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const vault = ".tsk-history"
const staging = ".tsk-upload-"

type entry struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Folder   bool   `json:"folder"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
	Favorite bool   `json:"favorite"`
	ID       string `json:"id,omitempty"`
}
type saved struct {
	Favorites map[string]bool
	Trash     map[string]entry
	Versions  map[string]entry
}

func valid(name string) bool {
	if name == "" || len(name) > 2048 || !utf8.ValidString(name) || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == ".." || part == "." || len(part) > 255 || strings.EqualFold(part, vault) || strings.HasPrefix(strings.ToLower(part), staging) {
			return false
		}
	}
	return true
}
func (p *portal) metadata(s session) (*saved, int) {
	v := &saved{map[string]bool{}, map[string]entry{}, map[string]entry{}}
	b, e := os.ReadFile(filepath.Join(p.storage, s.Identity+".json"))
	if os.IsNotExist(e) {
		return v, 0
	}
	if e != nil || len(b) > 4<<20 || json.Unmarshal(b, v) != nil || v.Favorites == nil || v.Trash == nil || v.Versions == nil {
		return nil, 503
	}
	return v, 0
}
func (p *portal) persist(s session, v *saved) int {
	data, e := json.Marshal(v)
	if e != nil || len(data) > 4<<20 {
		return 507
	}
	f, e := os.CreateTemp(p.storage, ".tmp-*")
	if e != nil {
		return 503
	}
	defer os.Remove(f.Name())
	_, e = f.Write(data)
	if e == nil {
		e = f.Sync()
	}
	if f.Close() != nil || e != nil || os.Rename(f.Name(), filepath.Join(p.storage, s.Identity+".json")) != nil {
		return 503
	}
	return 0
}
func (p *portal) list(ctx context.Context, s session, folder string, v *saved, private bool) ([]entry, int) {
	var raw []struct {
		Name     string
		Size     int64
		Mode     uint32
		Modified time.Time `json:"last_modified"`
	}
	code, _ := p.call(ctx, s, "GET", "user/dirs?path="+url.QueryEscape("/"+folder), nil, &raw)
	if code != 0 {
		return nil, code
	}
	rows := make([]entry, 0, len(raw))
	for _, q := range raw {
		d := fs.FileMode(q.Mode)
		name := path.Join(folder, q.Name)
		if !d.IsRegular() && !d.IsDir() || q.Name != path.Base(q.Name) || q.Name == "." || q.Name == ".." || strings.Contains(q.Name, "/") || (!private && !valid(name)) {
			continue
		}
		rows = append(rows, entry{Name: q.Name, Path: name, Folder: d.IsDir(), Size: q.Size, Modified: q.Modified.Unix(), Favorite: v.Favorites[name]})
	}
	return rows, 0
}
func (p *portal) find(ctx context.Context, s session, v *saved, name string) (entry, int) {
	rows, code := p.list(ctx, s, parent(name), v, true)
	if code != 0 {
		return entry{}, code
	}
	for _, r := range rows {
		if r.Path == name {
			return r, 0
		}
	}
	return entry{}, 404
}
func parent(n string) string {
	d := path.Dir(n)
	if d == "." {
		return ""
	}
	return d
}
func (p *portal) mkdir(ctx context.Context, s session, name string) int {
	c, _ := p.call(ctx, s, "POST", "user/dirs?path="+url.QueryEscape("/"+name), nil, nil)
	return c
}
func (p *portal) move(ctx context.Context, s session, src, dst string) int {
	code, _ := p.call(ctx, s, "POST", "user/file-actions/move?"+url.Values{"path": {"/" + src}, "target": {"/" + dst}}.Encode(), nil, nil)
	return code
}
func (p *portal) remove(ctx context.Context, s session, n string, folder bool) int {
	k := "files"
	if folder {
		k = "dirs"
	}
	c, _ := p.call(ctx, s, "DELETE", "user/"+k+"?path="+url.QueryEscape("/"+n), nil, nil)
	return c
}
func (p *portal) archive(ctx context.Context, s session, v *saved, row entry, version bool) (string, int) {
	if len(v.Trash)+len(v.Versions) >= 2048 {
		return "", 507
	}
	if item, c := p.find(ctx, s, v, vault); c == 404 {
		if code := p.mkdir(ctx, s, vault); code != 0 {
			return "", code
		}
	} else if c != 0 || !item.Folder {
		return "", 409
	}
	records := v.Trash
	if version {
		records = v.Versions
	}
	row.ID = random()
	row.Modified = time.Now().Unix()
	records[row.ID] = row
	// Write the recovery mapping before moving the original.
	if c := p.persist(s, v); c != 0 {
		return "", c
	}
	code := p.move(ctx, s, row.Path, vault+"/"+row.ID)
	if code != 0 {
		// On a timeout the remote rename might have completed.
		if code < 500 {
			delete(records, row.ID)
			p.persist(s, v)
		}
		return "", code
	}
	return row.ID, 0
}
func (p *portal) restore(ctx context.Context, s session, v *saved, id, name string, version bool) int {
	records := v.Trash
	if version {
		records = v.Versions
	}
	row, ok := records[id]
	if !ok || !valid(row.Path) || version && row.Path != name {
		return 404
	}
	src := vault + "/" + id
	if _, e := p.find(ctx, s, v, src); e != 0 {
		return e
	}
	existing, c := p.find(ctx, s, v, row.Path)
	if c == 0 {
		if !version || existing.Folder {
			return 409
		}
	} else if c != 404 {
		return c
	}
	if c := p.install(ctx, s, v, src, row.Path, existing); c != 0 {
		return c
	}
	delete(records, id)
	return p.persist(s, v)
}
func (p *portal) query(ctx context.Context, s session, v *saved, op, folder, q string) (obj, int) {
	out := []entry{}
	truncated := false
	switch op {
	case "list":
		if folder != "" && !valid(folder) {
			return nil, 400
		}
		rows, c := p.list(ctx, s, folder, v, false)
		if c != 0 {
			return nil, c
		}
		out = rows
	case "search":
		q = strings.ToLower(strings.TrimSpace(q))
		if q == "" || len(q) > 256 {
			return nil, 400
		}
		queue := []string{""}
		for i := 0; len(queue) > 0; i++ {
			if i >= 128 || len(out) >= 500 || ctx.Err() != nil {
				truncated = true
				break
			}
			dir := queue[0]
			queue = queue[1:]
			rows, c := p.list(ctx, s, dir, v, false)
			if c != 0 {
				if i == 0 {
					return nil, c
				}
				truncated = true
				continue
			}
			for _, r := range rows {
				if r.Folder {
					if len(queue) < 128 {
						queue = append(queue, r.Path)
					} else {
						truncated = true
					}
				}
				if strings.Contains(strings.ToLower(r.Name), q) {
					if len(out) >= 500 {
						truncated = true
						break
					}
					out = append(out, r)
				}
			}
		}
	case "favorites":
		groups := map[string]bool{}
		for n := range v.Favorites {
			if valid(n) {
				groups[parent(n)] = true
			}
		}
		for d := range groups {
			if ctx.Err() != nil {
				truncated = true
				break
			}
			list, c := p.list(ctx, s, d, v, false)
			if c != 0 {
				continue
			}
			for _, r := range list {
				if r.Favorite {
					out = append(out, r)
				}
			}
		}
	case "trash", "versions":
		m := v.Trash
		if op == "versions" {
			if !valid(folder) {
				return nil, 400
			}
			m = v.Versions
		}
		for _, r := range m {
			if op == "trash" || r.Path == folder {
				out = append(out, r)
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Modified > out[j].Modified })
	default:
		return nil, 404
	}
	return obj{"items": out, "truncated": truncated}, 0
}
