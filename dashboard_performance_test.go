package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDashboardJobRows(t *testing.T) {
	j := NewJobs(t.TempDir())
	write := func(n int, state string) string {
		id := fmt.Sprintf("%024x", n)
		name := filepath.Join(j.dir, id+".json")
		writeTestJSON(t, name, M{"id": id, "started_at": float64(n), "label": "test", "state": state, "log": []string{"private detail"}, "result": M{"example": "private result"}})
		return name
	}
	for i := 0; i < 101; i++ {
		write(i, "done")
	}
	last := write(101, "running")
	rows := j.dashboardRows()
	if len(rows) != 5 || rows[0].State != "running" || rows[4].Started != 97 || len(j.rows) > 100 || strings.Contains(string(jsonBytes(rows)), "private") {
		t.Fatal("unexpected dashboard summaries")
	}
	write(101, "done")
	if j.dashboardRows()[0].State != "done" {
		t.Fatal("running state cached")
	}
	if len(j.list()) != 30 || !strings.Contains(string(jsonBytes(j.list()[0])), "private detail") {
		t.Fatal("legacy API changed")
	}
	if err := os.Remove(last); err != nil {
		t.Fatal(err)
	}
	if j.dashboardRows()[0].Started != 100 {
		t.Fatal("deleted record retained")
	}
}

func TestDashboardJobReplacement(t *testing.T) {
	j := NewJobs(t.TempDir())
	id := "100000000000000000000000"
	path := filepath.Join(j.dir, id+".json")
	m := M{"id": id, "state": "done", "label": "A", "started_at": 1}
	writeTestJSON(t, path, m)
	stat, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	j.dashboardRows()
	m["label"] = "B"
	writeTestJSON(t, path, m)
	if err := os.Chtimes(path, stat.ModTime(), stat.ModTime()); err != nil {
		t.Fatal(err)
	}
	if j.dashboardRows()[0].Label != "B" {
		t.Fatal("replaced record cached")
	}
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if len(j.dashboardRows()) != 0 || len(j.rows) != 0 {
		t.Fatal("bad record retained")
	}
}

func TestDashboardAssetNegotiation(t *testing.T) {
	// Model both variants even in a source build without precompressed files.
	alt := &asset{etag: "\"compressed\"", size: 40}
	orig := &asset{etag: "\"original\"", size: 100, gzip: alt}
	a := &App{assets: map[string]*asset{"test.js": orig, "index.html": orig}}
	for value, want := range map[string]bool{"gzip": true, "br, GZip; q=1": true, "gzip;q=0, *": false, "deflate": false, "gzip;q=bogus": false, "*;q=0.1": true, "": false} {
		req := httptest.NewRequest(http.MethodHead, "/static/test.js", nil)
		req.Header.Set("Accept-Encoding", value)
		out := a.staticReply(req, "test.js")
		rec := httptest.NewRecorder()
		a.write(rec, req, out)
		if rec.Header().Get("Vary") != "Accept-Encoding" || (rec.Header().Get("Content-Encoding") == "gzip") != want || rec.Body.Len() != 0 || out.encoded != want {
			t.Fatal(value, rec.Header())
		}
		if want && (out.etag != alt.etag || rec.Header().Get("Content-Length") != "40") {
			t.Fatal("variant metadata")
		}
		req.Header.Set("If-None-Match", orig.etag)
		if (a.staticReply(req, "test.js").status == 304) == want {
			t.Fatal("wrong variant reused")
		}
		req.Header.Set("If-None-Match", out.etag)
		if a.staticReply(req, "test.js").status != 304 || a.staticReply(req, "index.html").status != 200 || a.staticReply(req, "index.html").etag != "" {
			t.Fatal("cache scope")
		}
	}
	if a.staticReply(httptest.NewRequest("GET", "/", nil), "test.js.gz").status != 404 {
		t.Fatal("unlisted file")
	}
}
