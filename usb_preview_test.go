package main

import (
	"archive/zip"
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUSBManagerPreview(t *testing.T) {
	a, v, cookie, _ := usbManagerFixture(t)
	send := func(name, stamp, fragment string, auth bool) *httptest.ResponseRecorder {
		if stamp == "" {
			stamp = usbManagerStamp(t, v, name)
		}
		r := httptest.NewRequest("GET", "/api/usb-download?volume="+v.ID+"&path="+name+"&stamp="+stamp+"&preview=1", nil)
		if auth {
			r.AddCookie(cookie)
		}
		if fragment != "" {
			r.Header.Set("Range", fragment)
		}
		w := httptest.NewRecorder()
		a.serveUSBManager(w, r, func() ([]usbVolume, error) { return []usbVolume{v}, nil })
		return w
	}
	const raw = "<h1>Show literal text</h1>"
	usbTestWrite(t, v.root, "note.txt", raw)
	if w := send("note.txt", "", "", false); w.Code != 401 {
		t.Fatal("unprotected preview", w.Code)
	}
	if w := send("note.txt", strings.Repeat("0", 64), "", true); w.Code == 200 {
		t.Fatal("stale stamp")
	}
	if w := send("note.txt", "", "", true); w.Code != 200 || w.Body.String() != raw || w.Header().Get("Content-Type") != "text/plain; charset=utf-8" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("unsafe text", w.Code, w.Header())
	}
	for _, name := range []string{"fake.jpg", "fake.mp4", "fake.docx", "fake.svg", "fake.html"} {
		usbTestWrite(t, v.root, name, raw)
		if w := send(name, "", "", true); w.Code != 415 || strings.Contains(w.Body.String(), raw) {
			t.Fatal(name, w.Code)
		}
	}
	usbTestWrite(t, v.root, "large.log", strings.Repeat("x", usbPreviewMax+1))
	if w := send("large.log", "", "", true); w.Code != 415 {
		t.Fatal(w.Code)
	}
	usbTestWrite(t, v.root, "photo.jpg", "\xff\xd8\xffabc")
	if w := send("photo.jpg", "", "", true); w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatal(w.Code)
	}
	usbTestWrite(t, v.root, "movie.webm", "\x1a\x45\xdf\xa3abc")
	if w := send("movie.webm", "", "bytes=4-6", true); w.Code != 206 || w.Body.String() != "abc" || w.Header().Get("Content-Type") != "video/webm" {
		t.Fatal("seek", w.Code)
	}
}
func TestUSBManagerDocumentText(t *testing.T) {
	doc := func(ext, name, xml string) string {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		w, e := z.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write([]byte(xml)); e != nil {
			t.Fatal(e)
		}
		if e = z.Close(); e != nil {
			t.Fatal(e)
		}
		return string(usbDocumentText(bytes.NewReader(buf.Bytes()), int64(buf.Len()), ext))
	}
	const main = "word/document.xml"
	if got := doc(".docx", main, `<doc><p><t>Hello </t><t>world</t></p><p><t>&amp; again</t></p></doc>`); got != "Hello world\n& again" {
		t.Fatal(got)
	}
	if got := doc(".odt", "content.xml", `<doc><p>A<span>B</span></p><p>C</p></doc>`); got != "AB\nC" {
		t.Fatal(got)
	}
	if doc(".docx", main, `<!DOCTYPE doc><doc><p><t>no</t></p></doc>`) != "" || doc(".docx", main, "<doc><t>"+strings.Repeat("z", usbPreviewMax+1)+"</t></doc>") != "" {
		t.Fatal("unbounded document")
	}
}
