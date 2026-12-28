package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type publicPickerData struct {
	URL    string             `json:"url"`
	Zip    string             `json:"zip"`
	Prefix string             `json:"prefix"`
	Items  []publicPickerItem `json:"items"`
}

func readPicker(t *testing.T, w *httptest.ResponseRecorder) publicPickerData {
	t.Helper()
	var data publicPickerData
	_, raw, found := strings.Cut(w.Body.String(), `<script type="application/json" id="catalog">`)
	raw, _, closed := strings.Cut(raw, "</script>")
	csp := w.Header().Get("Content-Security-Policy")
	if w.Code != 200 || !found || !closed || !strings.Contains(csp, "script-src 'sha256-") || strings.Contains(csp, "allow-same-origin") || json.Unmarshal([]byte(raw), &data) != nil {
		t.Fatalf("bad picker response %d", w.Code)
	}
	return data
}

func TestPublicPickerSelectionAndSnapshot(t *testing.T) {
	s, v, l, send := setupLinkBrowser(t, true, 1)
	usbTestWrite(t, v.root, "out/a/б & <test>.txt", "child")
	usbTestWrite(t, v.root, "out/a/sub/p.png", "\x89PNG\r\n\x1a\n")
	usbTestWrite(t, v.root, "out/a-1", "unrelated")
	usbTestWrite(t, v.root, "out/a/.private", "hidden")
	usbTestWrite(t, v.root, "out/a/test.key", "private")
	if err := os.Symlink("../demo.txt", filepath.Join(v.root, "out", "a", "alias")); err != nil {
		t.Fatal(err)
	}
	base := linkChildPath(l, "", 0)
	if !strings.Contains(send("GET", base, "").Body.String(), base+"/browse") {
		t.Fatal("missing picker")
	}
	catalog := send("GET", base+"/browse", "")
	d := readPicker(t, catalog)
	for _, exclude := range []string{"test.key", ".private", "alias", "<test>"} {
		if strings.Contains(catalog.Body.String(), exclude) {
			t.Fatal("hidden or unsafe", exclude)
		}
	}
	if len(d.Items) != 6 || d.Items[0].Name != "a" || d.Items[1].Name != "a-1" || d.Items[5].Name != "demo.txt" || !d.Items[0].Dir {
		t.Fatalf("bad order: %+v", d.Items)
	}
	for _, bad := range []string{"", "00", "02cc", "01", "80", "xx", "-", "FF", "0", "02/"} {
		if send("GET", d.Zip+bad, "").Code != 404 {
			t.Fatal("invalid mask", bad)
		}
	}
	for _, bad := range []string{base + "/browse/-", base + "/browse/", base + "/pick/", base + "/browse/a/b", base + "/browse?x", base + "/browse/" + strings.TrimPrefix(linkChildPath(l, "demo.txt", 0), base+"/0/")} {
		if send("GET", bad, "").Code != 404 {
			t.Fatal("bad picker target")
		}
	}
	inside := readPicker(t, send("GET", strings.Replace(linkFolderZip(l, "a"), "/zip/", "/browse/", 1), ""))
	if inside.Prefix != "a" || len(inside.Items) != 3 || inside.Items[1].Name != "sub/p.png" || inside.Items[1].Preview {
		t.Fatal("subtree")
	}
	if send("HEAD", d.Zip+"02", "").Code != 200 {
		t.Fatal("selection HEAD")
	}
	usbTestWrite(t, v.root, "out/a/new.txt", "new")
	if send("GET", d.Zip+"02", "").Code != 409 {
		t.Fatal("stale mask accepted")
	}
	d = readPicker(t, send("GET", base+"/browse", ""))
	// Directory, one of its members, and an unrelated individual file.
	files := publicArchiveFiles(t, send("GET", d.Zip+"8a", ""))
	if len(files) != 7 || files["out/demo.txt"] != "alpha" || files["out/a/б & <test>.txt"] != "child" || files["out/a/new.txt"] != "new" || files["out/a-1"] != "" {
		t.Fatal(files)
	}
	if send("GET", d.Zip+"02", "").Code != 404 || send("GET", base+"/browse", "").Code != 404 {
		t.Fatal("quota bypass")
	}
	conf, _ := s.readLinks()
	if conf.Links[0].Downloads != 1 {
		t.Fatal("wrong number of attempts")
	}
}

func TestPublicPickerScopedMedia(t *testing.T) {
	s, v, l, _ := setupLinkBrowser(t, true, 0)
	cfg, _ := s.readLinks()
	row := &cfg.Links[0]
	row.Password = passwordHash("primary-pass")
	row.Presentation.Preview = true
	for i, login := range []string{"read", "once"} {
		if !row.editRecipient(M{"mode": "add", "name": login, "password": "scoped-pass", "subfolder": "docs", "limit": i, "speedKiB": 0}) {
			t.Fatal("user")
		}
	}
	if e := s.installLinks(cfg, row, nil, nil); e != nil {
		t.Fatal(e)
	}
	usbTestWrite(t, v.root, "out/docs/example.pdf", "%PDF-1.6\n")
	usbTestWrite(t, v.root, "out/docs/image.png", "\x89PNG\r\n\x1a\n")
	usbTestWrite(t, v.root, "out/docs/sample.mp4", "\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom")
	send := func(user, target string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", target, nil)
		r.RemoteAddr = "127.0.0.1:9654"
		r.SetBasicAuth(user, "scoped-pass")
		w := httptest.NewRecorder()
		s.handlePublicDownload(s.shares.public.servers[l.Port], w, r, s.linkCaller, func() ([]usbVolume, error) { return []usbVolume{v}, nil })
		return w
	}
	browse := linkChildPath(l, "", 0) + "/browse"
	d := readPicker(t, send("read", browse))
	if d.Prefix != "" || len(d.Items) != 3 {
		t.Fatal("unexpected recipient tree")
	}
	for i, kind := range []string{"application/pdf", "image/png", "video/mp4"} {
		item := d.Items[i]
		target := strings.Replace(linkChildPath(l, item.Name, 0), "/0/", "/preview/0/", 1)
		result := send("read", target)
		policy := result.Header().Get("Content-Security-Policy")
		if !item.Preview || result.Header().Get("Content-Type") != kind ||
			!strings.Contains(policy, "script-src 'none'") || !strings.Contains(policy, []string{"object-src 'self'", "img-src 'self'", "media-src 'self'"}[i]) {
			t.Fatal("missing or blocked preview", item.Name)
		}
		if send("once", target).Code != 404 {
			t.Fatal("preview not allowed with personal quota")
		}
	}
	if readPicker(t, send("once", browse)).Items[0].Preview {
		t.Fatal("personal quota preview displayed")
	}
	files := publicArchiveFiles(t, send("once", d.Zip+"0a"))
	if len(files) != 3 || files["docs/example.pdf"] == "" || files["docs/sample.mp4"] == "" || send("once", d.Zip+"0a").Code != 404 {
		t.Fatal("personal scope or charge")
	}
}

func TestPublicZipResume(t *testing.T) {
	for _, quota := range []int64{0, 1} {
		t.Run(strconv.FormatInt(quota, 10), func(t *testing.T) {
			s, v, l, send := setupLinkBrowser(t, true, quota)
			cfg, _ := s.readLinks()
			cfg.Links[0].Presentation.Resume = true
			if e := s.installLinks(cfg, &cfg.Links[0], nil, nil); e != nil {
				t.Fatal(e)
			}
			usbTestWrite(t, v.root, "out/тест/ещё.txt", "payload")
			d := readPicker(t, send("GET", linkChildPath(l, "", 0)+"/browse", ""))
			whole := linkFolderZip(l, "")
			which := d.Zip + "06"
			attempt := func(target, tag, span string, abort bool) (w *httptest.ResponseRecorder) {
				r := httptest.NewRequest("GET", target, nil)
				r.RemoteAddr = "127.0.0.1:5792"
				if tag != "" {
					r.Header.Set("If-Range", tag)
				}
				if span != "" {
					r.Header.Set("Range", span)
				}
				w = httptest.NewRecorder()
				var writer http.ResponseWriter = w
				if abort {
					writer = twoByteWriter{w}
					defer func() {
						if recover() != http.ErrAbortHandler {
							t.Fatal("interruption expected")
						}
					}()
				}
				s.handlePublicDownload(s.shares.public.servers[l.Port], writer, r, s.linkCaller, func() ([]usbVolume, error) { return []usbVolume{v}, nil })
				return w
			}
			first := attempt(which, "", "", true)
			tag := first.Header().Get("ETag")
			if tag == "" || first.Body.String() != "PK" || first.Header().Get("Accept-Ranges") != "bytes" {
				t.Fatal("checkpoint missing")
			}
			other := []string{whole, d.Zip + "02"}
			if quota > 0 {
				other = append(other, linkChildPath(l, "demo.txt", 0))
			}
			for _, bad := range other {
				if attempt(bad, tag, "bytes=2-", false).Code != 404 {
					t.Fatal("checkpoint reused for another object")
				}
			}
			if attempt(which, tag, "bytes=3-", false).Code != 404 {
				t.Fatal("skip beyond paid bytes")
			}
			suffix := attempt(which, tag, "bytes=2-", false)
			data := append(first.Body.Bytes(), suffix.Body.Bytes()...)
			if suffix.Code != 206 || suffix.Header().Get("Content-Range") != fmt.Sprintf("bytes 2-%d/%d", len(data)-1, len(data)) || first.Header().Get("Content-Length") != strconv.Itoa(len(data)) {
				t.Fatal("wrong ZIP extent", suffix.Code)
			}
			z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
			if e != nil || len(z.File) != 4 {
				t.Fatal("bad suffix", e)
			}
			for _, file := range z.File {
				r, e := file.Open()
				if e != nil {
					t.Fatal(e)
				}
				if _, e = io.Copy(io.Discard, r); e != nil {
					t.Fatal(e)
				}
				r.Close()
			}
			if attempt(which, tag, "bytes=2-", false).Code != 404 {
				t.Fatal("replayed ticket")
			}
			cfg, _ = s.readLinks()
			s.shares.public.merge(&cfg)
			if cfg.Links[0].Downloads != 1 || cfg.Links[0].Bytes != int64(len(data)) {
				t.Fatal("double charge or bad bytes", cfg.Links[0].Downloads, cfg.Links[0].Bytes, len(data))
			}
		})
	}
}

func TestPublicZip64Length(t *testing.T) {
	const high int64 = 1<<32 - 1
	const first = "head"
	for _, payload := range []int64{3, high, high + 1} {
		// Avoid a 4 GiB fixture: let the standard library emit the actual
		// descriptors and ZIP64 extras after a virtual first member.
		var out bytes.Buffer
		z := zip.NewWriter(&out)
		z.SetOffset(high)
		_, e := z.CreateRaw(&zip.FileHeader{Name: "next", Flags: 8, CompressedSize64: uint64(payload), UncompressedSize64: uint64(payload), Extra: make([]byte, 9)})
		if e != nil {
			t.Fatal(e)
		}
		if e = z.Close(); e != nil {
			t.Fatal(e)
		}
		plan := publicZipPlan{entries: []publicZipEntry{{file: first, size: high - 30 - 4 - 9 - 16}, {file: "next", size: payload}}}
		want := high + int64(out.Len()) + payload + 46 + 4 + 9
		if got := plan.zipSize(""); got != want {
			t.Fatalf("payload %d: size %d want %d", payload, got, want)
		}
	}
}
