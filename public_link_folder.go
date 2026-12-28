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
	var archive publicArchiveRequest
	if !preview {
		var valid bool
		child, archive, valid = parseArchiveRequest(child, r)
		if !valid {
			return false
		}
	}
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
	hidden := l.exclusions()
	target := p
	if rel != "" {
		target += "/" + rel
	}
	if hidden != nil && hidden(target) {
		return false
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
		if archive.mode != "" || page != 0 || !st.Mode().IsRegular() {
			return false
		}
		l.Path, l.Size, l.Modified = p, st.Size(), st.ModTime().UnixNano()
		s.servePublicFile(g, w, r, f, l, preview)
		return true
	}
	if preview {
		return false
	}
	if archive.mode != "" {
		if view.spent(count) && (archive.mode == "browse" || r.Header.Get("Range") == "") {
			return false
		}
		return s.servePublicArchive(v, g, w, r, p, f, archive)
	}
	items, more, err := v.filteredItems(f, p, page*usbPageSize, hidden)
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
	renderPublicFolder(w, view, count, path.Base(p), rel, page, items, more)
	return true
}

func linkFolderZip(l publicLink, rel string) string {
	if rel == "" {
		return "/d/" + l.Token + "/zip"
	}
	return "/d/" + l.Token + "/zip/" + base64.RawURLEncoding.EncodeToString([]byte(rel))
}

func renderPublicFolder(w http.ResponseWriter, l publicLink, count int64, name, rel string, page int, items []usbItem, more bool) {
	l.pageStart(w, name, false)
	if rel != "" {
		parent := path.Dir(rel)
		if parent == "." {
			parent = ""
		}
		fmt.Fprintf(w, `<a class="arrow" href="%s">← На уровень выше</a>`, linkChildPath(l, parent, 0))
	}
	dirs := 0
	for _, item := range items {
		if item.Dir {
			dirs++
		}
	}
	scope := ""
	if page > 0 || more {
		scope = "На странице · "
	}
	fmt.Fprintf(w, `<section><div class="lead">%s<div class="head"><h1><bdi>%s</bdi></h1><div class="meta">%sПапки · %d &nbsp; Файлы · %d</div></div><a class="primary" href="%s" download>%sСкачать папку ZIP</a></div><div class="note">`, publicFolderIcon, html.EscapeString(name), scope, dirs, len(items)-dirs, linkFolderZip(l, rel), publicDownloadIcon)
	linkPageLimits(w, l, count)
	fmt.Fprintf(w, `</div><div class="note"><a class="action" href="%s">Поиск, сортировка и выбор файлов</a></div>`, strings.Replace(linkFolderZip(l, rel), "/zip", "/browse", 1))
	for _, item := range items {
		target := path.Join(rel, item.Name)
		label := html.EscapeString(item.Name)
		dest := linkChildPath(l, target, 0)
		icon, detail, action, download, kind := publicFileIcon(item.Name), linkPageSize(item.Size), "Скачать", dest, "file"
		if item.Dir {
			icon, detail, action, download, kind = publicFolderIcon, "Открыть папку →", "ZIP", linkFolderZip(l, target), "folder"
		}
		fmt.Fprintf(w, `<div class="entry %s"><a class="name" href="%s">%s<span><bdi>%s</bdi><small>%s</small></span></a><div class="tools">`, kind, dest, icon, label, detail)
		if !item.Dir {
			l.previewLink(w, item.Name, strings.Replace(dest, "/0/", "/preview/0/", 1))
		}
		fmt.Fprintf(w, `<a class="action" download href="%s" aria-label="Скачать %s%s">%s<span>%s</span></a></div></div>`, download, label, map[bool]string{true: " в ZIP"}[item.Dir], publicDownloadIcon, action)
	}
	if len(items) == 0 && !more && page == 0 {
		fmt.Fprint(w, `<div class="empty">Нет доступных файлов</div>`)
	}
	if page > 0 || more {
		fmt.Fprint(w, "<nav><span>")
		if page > 0 {
			fmt.Fprintf(w, `<a href="%s">← Назад</a>`, linkChildPath(l, rel, page-1))
		}
		fmt.Fprintf(w, "</span>Страница %d<span>", page+1)
		if more && page < 8192 {
			fmt.Fprintf(w, `<a href="%s">Далее →</a>`, linkChildPath(l, rel, page+1))
		}
		fmt.Fprint(w, "</span></nav>")
	}
	publicPageEnd(w)
}
