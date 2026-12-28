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
	name := html.EscapeString(path.Base(l.Path))
	heading := l.Presentation.heading()
	if heading == "" {
		heading = "Обмен файлами"
	}
	fmt.Fprintf(w, `<!doctype html><html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s · Скачать файл</title><style>
:root{color-scheme:light dark;font:16px/1.5 system-ui,sans-serif}
body{margin:0}main{max-width:29rem;margin:10vh auto;padding:1.5rem;overflow-wrap:anywhere}
h1{font-size:1.55rem;line-height:1.25;margin:.6rem 0}p{opacity:.82}
a{display:block;color:white;text-align:center;text-decoration:none;background:#0078b8;border-radius:4px;padding:.7rem;margin:1.6rem 0;font-weight:600}
a:hover,a:focus{background:#005e95}small{font-size:.875rem}
</style><main><small>%s</small><h1><bdi>%s</bdi></h1><p>%s</p>`, name, heading, name, linkPageSize(l.Size))
	linkPageLimits(w, l, count)
	l.previewLink(w, l.Path, "/d/"+l.Token+"/preview")
	fmt.Fprintf(w, `<a href="/d/%s" download>Скачать файл</a><small>Открывайте файлы только от знакомых отправителей.</small></main></html>`, html.EscapeString(l.Token))
}
