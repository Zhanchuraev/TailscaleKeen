package main

import (
	"encoding/xml"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShareDAVPropfind(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "album"), 0700); err != nil {
		t.Fatal(err)
	}
	const file = "отчёт & 2.txt"
	if err := os.WriteFile(filepath.Join(root, file), []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(depth, body string, status int) string {
		t.Helper()
		f, err := os.Open(root)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("PROPFIND", "/", strings.NewReader(body))
		req.Header.Set("Depth", depth)
		w := httptest.NewRecorder()
		davPropfind(w, req, f, info, "Collection", "My <Drive>", func(p string) (*os.File, error) {
			if depth != "1" || p != "Collection/"+file && p != "Collection/album" {
				t.Fatalf("unexpected child %q", p)
			}
			return os.Open(filepath.Join(root, strings.TrimPrefix(p, "Collection/")))
		})
		if w.Code != status {
			t.Fatalf("depth %q: %d want %d: %s", depth, w.Code, status, w.Body.String())
		}
		text := w.Body.String()
		if status == 207 {
			var msg struct {
				XMLName   xml.Name `xml:"DAV: multistatus"`
				Responses []struct {
					Href string `xml:"DAV: href"`
				} `xml:"DAV: response"`
			}
			if err := xml.Unmarshal(w.Body.Bytes(), &msg); err != nil || len(msg.Responses) == 0 || msg.Responses[0].Href != "/" || depth == "0" && len(msg.Responses) != 1 || depth == "1" && len(msg.Responses) != 3 {
				t.Fatalf("invalid multistatus: %v %s", err, text)
			}
		}
		return text
	}
	got := run("0", "", 207)
	if !strings.Contains(got, "<displayname>My &lt;Drive&gt;</displayname>") || !strings.Contains(got, "<collection>") || strings.Contains(got, "album") {
		t.Fatal(got)
	}
	got = run("1", `<D:propfind xmlns:D="DAV:"><D:allprop/></D:propfind>`, 207)
	for _, want := range []string{"<href>/album/</href>", "<displayname>отчёт &amp; 2.txt</displayname>", "<getcontentlength>5</getcontentlength>", "<getetag>", "%D0%BE", "%20&amp;%202.txt"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %s in %s", want, got)
		}
	}
	got = run("1", `<propfind xmlns="DAV:" xmlns:x="urn:client"><prop><displayname/><x:custom/><resourcetype/></prop></propfind>`, 207)
	if !strings.Contains(got, "HTTP/1.1 404 Not Found") || !strings.Contains(got, `<custom xmlns="urn:client"`) || !strings.Contains(got, "<displayname>album") || strings.Contains(got, "getcontentlength") {
		t.Fatal(got)
	}
	got = run("0", `<propfind xmlns="DAV:"><propname/></propfind>`, 207)
	if !strings.Contains(got, "<displayname>") || strings.Contains(got, "Drive") {
		t.Fatal(got)
	}
	if !strings.Contains(run("infinity", "", 403), "propfind-finite-depth") {
		t.Fatal("missing DAV precondition")
	}
	run("2", "", 400)
	run("0", "<propfind>", 400)
	run("0", `<propfind xmlns="DAV:"><allprop/><propname/></propfind>`, 400)
	run("0", `<propfind xmlns="DAV:"><prop><getcontentlength/></prop></propfind><root/>`, 400)
	run("0", strings.Repeat("x", davMaxXML+1), 413)
}
