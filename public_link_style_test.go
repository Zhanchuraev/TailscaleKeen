package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLinkStyleAndVPSManifest(t *testing.T) {
	s, v, l, send := setupLinkBrowser(t, true, 0)
	usbTestWrite(t, v.root, "out/Secret/name.txt", "hidden")
	usbTestWrite(t, v.root, "out/Фото/personal.jpg", "personal")
	usbTestWrite(t, v.root, "out/Фото/public.jpg", "photo")
	cfg, e := s.readLinks()
	if e != nil {
		t.Fatal(e)
	}
	change := func(alias, theme, hidden string) (linkConfig, *publicLink, error) {
		return cfg.change(M{"action": "style", "revision": cfg.revision(), "confirm": true, "id": l.ID, "style": M{"alias": alias, "theme": theme, "hidden": hidden}}, nil, nil, nil)
	}
	if _, _, e := change("public", "", ""); e == nil {
		t.Fatal("unprotected alias")
	}
	if _, _, e := change("", "night", "../../private"); e == nil {
		t.Fatal("relative escape")
	}
	if _, _, e := change("", "url(x)", ""); e == nil {
		t.Fatal("arbitrary CSS")
	}
	next, link, e := change("", "night", "secret\nФото/personal.jpg")
	if e != nil {
		t.Fatal(e)
	}
	if e = writeJSON(s.linkPath(), next); e != nil {
		t.Fatal(e)
	}
	s.syncPublicLinks(next, nil, nil, nil)
	for _, p := range []string{"Secret", "Secret/name.txt", "Фото/personal.jpg"} {
		if r := send("GET", linkChildPath(l, p, 0), ""); r.Code != 404 {
			t.Fatal("hidden child", p)
		}
	}
	if r := send("GET", linkFolderZip(l, "Secret"), ""); r.Code != 404 {
		t.Fatal("hidden folder ZIP")
	}
	if r := send("GET", linkChildPath(l, "", 0), ""); r.Code != 200 || strings.Contains(r.Body.String(), "Secret") || !strings.Contains(r.Body.String(), "radial-gradient") {
		t.Fatal("theme/exclusion", r.Code)
	}
	if r := send("GET", linkChildPath(l, "Фото/public.jpg", 0), ""); r.Body.String() != "photo" {
		t.Fatal("visible file")
	}
	files := publicArchiveFiles(t, send("GET", linkFolderZip(l, ""), ""))
	if len(files) != 4 || files["out/Фото/public.jpg"] != "photo" {
		t.Fatal(files)
	}
	disks := func() ([]usbVolume, error) { return []usbVolume{v}, nil }
	cp, e := s.folderPlan(context.Background(), *link, []usbVolume{v})
	if e != nil {
		t.Fatal(e)
	}
	var buf bytes.Buffer
	if e = cp.write(context.Background(), &buf, disks); e != nil || int64(buf.Len()) != cp.size {
		t.Fatal(e, buf.Len(), cp.size)
	}
	z, e := zip.NewReader(bytes.NewReader(buf.Bytes()), cp.size)
	if e != nil || len(z.File) != 4 {
		t.Fatal("VPS plan leaked an exclusion", e)
	}
	usbTestWrite(t, v.root, "out/added.txt", "new")
	buf.Reset()
	if e = cp.write(context.Background(), &buf, disks); e == nil || int64(buf.Len()) >= cp.size {
		t.Fatal("published changed folder")
	}
	if !cfg.Links[0].setCredentials("file", "new-download-pass") {
		t.Fatal("credentials")
	}
	withAlias, link, e := change("my-folder", "lagoon", "")
	if e != nil {
		t.Fatal(e)
	}
	s.syncPublicLinks(withAlias, nil, nil, nil)
	if send("GET", "/d/my-folder", "").Code != 401 {
		t.Fatal("alias auth")
	}
	h := s.shares.public.servers[link.Port]
	req := httptest.NewRequest("GET", "/d/my-folder", nil)
	req.RemoteAddr = "127.0.0.1:18111"
	req.SetBasicAuth("file", "new-download-pass")
	w := httptest.NewRecorder()
	s.handlePublicDownload(h, w, req, s.linkCaller, disks)
	if w.Code != 200 {
		t.Fatal("alias", w.Code)
	}
	if !link.changeCredentials(M{"mode": "remove"}) || link.Style.Alias != "" {
		t.Fatal("password removed but alias stayed")
	}
}
func TestFolderSyncScopeAndStop(t *testing.T) {
	s := NewService(t.TempDir())
	row := usbCopyReceipt{ID: strings.Repeat("a", 48), Base: "https://files.example.org", File: "files.zip", Verified: true, Folder: true, Until: time.Now().Unix() + 7200, Next: time.Now().Unix() + 1000}
	key := folderSyncKey{Publisher: strings.Repeat("p", 32), Access: randHex(24)}
	if !s.sealFolder(&row, key) {
		t.Fatal("sealing failed")
	}
	alt := row
	alt.Base = "https://other.example.org"
	if _, e := openAdminToken(s.state, alt.scope(), row.Sync); e == nil {
		t.Fatal("changed endpoint")
	}
	f := filepath.Join(s.state, "usb-replicas.json")
	if writeJSON(f, []usbCopyReceipt{row}) != nil {
		t.Fatal("receipt")
	}
	view, e := s.usbReplica(context.Background(), M{"action": "view"})
	b, _ := json.Marshal(view)
	if e != nil || bytes.Contains(b, []byte("sealed")) || !bytes.Contains(b, []byte("files.zip")) {
		t.Fatal("receipt disclosure", e)
	}
	if _, e = s.usbReplica(context.Background(), M{"action": "unsync", "id": row.ID, "confirm": true}); e != nil {
		t.Fatal(e)
	}
	b, e = os.ReadFile(f)
	if e != nil || bytes.Contains(b, []byte("sealed")) || !bytes.Contains(b, []byte("stopped")) {
		t.Fatal("stop")
	}
}
