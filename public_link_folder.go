package main

import (
	"encoding/base64"
	"fmt"
	"html"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
)

// A relative name is encoded as one URL segment. No absolute disk paths,
// user-supplied HTML, raw file names or redirects in links.
func linkChildPath(l publicLink, rel string, page int) string {
	root := "/d/" + l.Token
	if rel == "" && page == 0 {
		return root
	}
	name := "-"
	if rel != "" {
		name = base64.RawURLEncoding.EncodeToString([]byte(rel))
	}
	return root + "/" + strconv.Itoa(page) + "/" + name
}

func parseLinkChild(child string) (string, int, bool) {
	if child == "" {
		return "", 0, true
	}
	page, name, ok := strings.Cut(child, "/")
	n, err := strconv.Atoi(page)
	if !ok || err != nil || n < 0 || n > 8192 || strconv.Itoa(n) != page || len(name) > 2800 {
		return "", 0, false
	}
	if name == "-" {
		return "", n, n > 0
	}
	raw, e := base64.RawURLEncoding.Strict().DecodeString(name)
	return string(raw), n, e == nil && usbPathOK(string(raw))
}

func (s *Service) servePublicChild(v usbVolume, root *os.File, g *linkGrant, w http.ResponseWriter, r *http.Request, child string) bool {
	l := g.link
	child, preview := strings.CutPrefix(child, "preview/")
	rel, page, ok := parseLinkChild(child)
	if !ok {
		return false
	}
	p, f := l.Path, root
	view, count := g.pageQuota(r)
	scoped := false
	if l.Password != "" {
		user, _, _ := r.BasicAuth()
		_, q := l.lookupLogin(user)
		if q == nil {
			return false
		}
		if q.Subfolder != "" {
			scoped = true
			p += "/" + q.Subfolder
			dir, e := v.open(p)
			if e != nil {
				return false
			}
			defer dir.Close()
			st, e := dir.Stat()
			if e != nil || !st.IsDir() {
				return false
			}
			f = dir
		}
	}
	if rel != "" {
		p += "/" + rel
		var err error
		f, err = v.open(p)
		if err != nil {
			return false
		}
		defer f.Close()
	}
	if rel != "" || scoped {
		// Fail closed on a directory swap while opening the child.
		check, err := l.open([]usbVolume{v})
		if err != nil {
			return false
		}
		check.Close()
	}
	st, err := f.Stat()
	if err != nil || g.ctx.Err() != nil || l.expired() {
		return false
	}
	if !st.IsDir() {
		if page != 0 || !st.Mode().IsRegular() {
			return false
		}
		l.Path, l.Size, l.Modified = p, st.Size(), st.ModTime().UnixNano()
		s.servePublicFile(g, w, r, f, l, preview)
		return true
	}
	if preview {
		return false
	}
	items, more, err := v.items(f, p, page*usbPageSize)
	if err != nil || g.ctx.Err() != nil || l.expired() || view.spent(count) {
		return false
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src data:; base-uri 'none'; frame-ancestors 'none'; form-action 'none'; style-src 'unsafe-inline'; sandbox allow-downloads")
	if r.Method == http.MethodHead {
		w.WriteHeader(200)
		return true
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(20 * time.Second))
	title := html.EscapeString(path.Base(p))
	fmt.Fprintf(w, `<!doctype html><html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>%s</title><style>:root{color-scheme:light dark}body{max-width:48rem;margin:3rem auto;padding:0 1.25rem;font:16px/1.5 system-ui;overflow-wrap:anywhere}a{display:flex;align-items:center;gap:1em;justify-content:space-between;color:#008bd2;padding:.85rem 0;text-decoration:none;border-bottom:1px solid #8885}a:hover{text-decoration:underline}small{opacity:.82;white-space:nowrap}h1{font-size:1.55rem}</style>%s<h1>%s</h1>`, title, l.Presentation.heading(), title)
	linkPageLimits(w, view, count)
	row := func(label, detail, p string, n int) {
		fmt.Fprintf(w, `<a href="%s"><span>%s</span><small>%s</small></a>`, linkChildPath(l, p, n), html.EscapeString(label), detail)
	}
	if rel != "" {
		parent := path.Dir(rel)
		if parent == "." {
			parent = ""
		}
		row("↑ На уровень выше", "", parent, 0)
	}
	if page > 0 {
		row("← Назад", "", rel, page-1)
	}
	for _, item := range items {
		if g.ctx.Err() != nil || l.expired() {
			return true
		}
		detail := linkPageSize(item.Size)
		if item.Dir {
			detail = "Папка →"
		}
		target := path.Join(rel, item.Name)
		row(item.Name, detail, target, 0)
		if !item.Dir {
			view.previewLink(w, item.Name, strings.Replace(linkChildPath(l, target, 0), "/0/", "/preview/0/", 1))
		}
	}
	if len(items) == 0 && !more && page == 0 {
		fmt.Fprint(w, "<p>Нет доступных файлов</p>")
	}
	if more && page < 8192 {
		row("Далее →", "", rel, page+1)
	}
	fmt.Fprint(w, "</html>")
	return true
}
