package main

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"path"
	"time"
)

// The page is an alternative view of one existing grant, never a new grant.
// Render locally and charge only the attachment request against its quota.
func linkPageLimits(w io.Writer, l publicLink, count int64) {
	if l.Expires > 0 {
		fmt.Fprintf(w, `<p>Доступ до <time datetime="%s">%s</time></p>`, time.Unix(l.Expires, 0).UTC().Format(time.RFC3339), time.Unix(l.Expires, 0).UTC().Format("02.01.2006 15:04 UTC"))
	}
	if l.Limit > 0 {
		fmt.Fprintf(w, `<p>Осталось скачиваний · %d<br>Каждое начатое скачивание учитывается, даже если передача прервётся.</p>`, max(int64(0), l.Limit-count))
	}
}

func linkPageSize(n int64) string {
	for _, u := range []struct {
		n    int64
		name string
	}{{1 << 30, "ГиБ"}, {1 << 20, "МиБ"}, {1 << 10, "КиБ"}} {
		if n >= u.n {
			return fmt.Sprintf("%.1f %s", float64(n)/float64(u.n), u.name)
		}
	}
	return fmt.Sprintf("%d Б", n)
}

func (l publicLink) filePage(w http.ResponseWriter, r *http.Request, count int64) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; img-src data:; base-uri 'none'; frame-ancestors 'none'; form-action 'none'; style-src 'unsafe-inline'; sandbox allow-downloads")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(20 * time.Second))
	name := path.Base(l.Path)
	l.pageStart(w, name, true)
	fmt.Fprintf(w, `<section>%s<h1><bdi>%s</bdi></h1><p class="meta">%s</p><div class="note">`, publicFileIcon(name), html.EscapeString(name), linkPageSize(l.Size))
	linkPageLimits(w, l, count)
	fmt.Fprintf(w, `</div><a class="primary" href="/d/%s" download>%sСкачать файл</a>`, html.EscapeString(l.Token), publicDownloadIcon)
	l.previewLink(w, l.Path, "/d/"+l.Token+"/preview")
	publicPageEnd(w)
}
