package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestServiceArchiveRetention(t *testing.T) {
	s := NewService(t.TempDir())
	snap := lanTestSnapshot()
	realm := lanPeerRealm(snap)
	c := lanServiceConfig{Realm: realm, Rules: []lanServiceRule{relayTestRule()}}
	for n := 0; n < 9; n++ {
		c.Rules[0].Name = fmt.Sprintf("NAS %d", n)
		id, e := s.saveServiceCopy(archiveLAN(c))
		if e != nil || id == "" {
			t.Fatal(id, e)
		}
		id2, e := s.saveServiceCopy(archiveLAN(c))
		if e != nil || id2 != id {
			t.Fatal("duplicate backup", e)
		}
		if _, e = s.loadServiceCopy(strings.Repeat("a", 64), id); e == nil {
			t.Fatal("cross-profile read")
		}
	}
	items, e := s.serviceCopies(realm)
	if e != nil || len(items) != 5 {
		t.Fatal(items, e)
	}
	for i, item := range items {
		f, e := s.loadServiceCopy(realm, item.ID)
		if e != nil || f.LAN[0].Name != fmt.Sprintf("NAS %d", 8-i) {
			t.Fatal(item, e)
		}
	}
	for _, id := range []string{"../config", strings.Repeat(".", 32), ""} {
		if _, e := s.loadServiceCopy(realm, id); e == nil {
			t.Fatal("invalid key accepted")
		}
	}
	cfg := serviceDomainConfig{Realm: realm, Engine: "builtin", Port: 18081, Rules: []serviceDomainRule{{Domain: "wiki.example.org", TargetPort: 8080, Enabled: true}}}
	if e := s.backupServiceDomains(snap, cfg); e != nil {
		t.Fatal(e)
	}
	if len(mustServiceEntries(t, s, realm)) != 6 {
		t.Fatal("separate rotation")
	}
	cfg.Rules[0].Domain = "invalid\nserver"
	if _, e := decodeArchive(jsonBytes(archiveDomains(snap, cfg))); e == nil {
		t.Fatal("invalid domain")
	}
}

func mustServiceEntries(t *testing.T, s *Service, realm string) []archiveEntry {
	t.Helper()
	entries, e := s.serviceCopies(realm)
	if e != nil {
		t.Fatal(e)
	}
	return entries
}

func TestServiceArchiveServe(t *testing.T) {
	s := NewService(t.TempDir())
	snap := serveTestSnapshot()
	cfg := serveTestWeb("router.example.test")
	gm(cfg, "TCP")["9000"] = M{"TCPForward": "127.0.0.1:8002"}
	st := parseServeState(cfg, snap, serveTestHelp)
	st.rules = append(st.rules, serveRule{Editable: true, Public: true, Target: "sensitive"}, serveRule{Reason: "unsupported", Target: "sensitive"})
	f := archiveServe(snap, st)
	if f.count() != 3 || f.Omitted != 2 || bytes.Contains(jsonBytes(f), []byte("sensitive")) {
		t.Fatal(f)
	}
	if e := s.backupNativeServe(snap, st); e != nil {
		t.Fatal(e)
	}
	if len(mustServiceEntries(t, s, f.Realm)) != 1 {
		t.Fatal("missing native copy")
	}
	f.Serve[0].Target = "http://invalid.example:5555"
	if _, e := decodeArchive(jsonBytes(f)); e == nil {
		t.Fatal("remote target accepted")
	}
	b := jsonBytes(archiveServe(snap, st))
	for _, raw := range [][]byte{append([]byte("{\"extra\":true,"), b[1:]...), append(b, '{', '}'), bytes.Repeat([]byte(" "), serviceArchiveLimit+1)} {
		if _, e := decodeArchive(raw); e == nil {
			t.Fatal("malformed copy accepted")
		}
	}
}

func TestServiceArchiveLANImport(t *testing.T) {
	s := NewService(t.TempDir())
	snap := lanTestSnapshot()
	r := relayTestRule()
	c := lanServiceConfig{Realm: lanPeerRealm(snap), Rules: []lanServiceRule{r}}
	if e := writeJSON(s.lanServicePath(c.Realm), c); e != nil {
		t.Fatal(e)
	}
	added := r
	added.ID = strings.Repeat("b", 32)
	added.Port = 8181
	p := M{"realm": c.Realm, "revision": c.revision(), "rules": []lanServiceRule{r, added}}
	preview := M{}
	if e := s.planServiceImport(p, snap, preview); e != nil {
		t.Fatal(e)
	}
	old, next, changes, e := s.serviceImportChanges(p, snap)
	if e != nil || len(changes) != 2 || !netEqual(old, c) || !next.Rules[0].Enabled || next.Rules[1].Enabled {
		t.Fatal(old, next, changes, e)
	}
	if now, e := s.lanServiceRead(snap); e != nil || !netEqual(now, c) {
		t.Fatal("plan wrote to storage")
	}
	r.Name = "New name"
	p["rules"] = []lanServiceRule{r}
	_, next, _, e = s.serviceImportChanges(p, snap)
	if e != nil || next.Rules[0].Enabled || next.Rules[0].Name != r.Name {
		t.Fatal("unsafe replace", e)
	}
	reject := func() {
		if e := s.planServiceImport(p, snap, M{}); e == nil {
			t.Fatal("invalid LAN import accepted")
		}
	}
	p["revision"] = "stale"
	reject()
	p["revision"] = c.revision()
	p["realm"] = "other"
	reject()
	p["realm"] = c.Realm
	added.Peers = []string{"expired"}
	p["rules"] = []lanServiceRule{added}
	reject()
	added.Peers = r.Peers
	added.Port = 42589
	p["rules"] = []lanServiceRule{added}
	reject()
	p["rules"] = []lanServiceRule{r, r}
	reject()
}

func TestServiceArchiveSession(t *testing.T) {
	a := testPanel(t)
	for _, path := range []string{"/api/service-backups", "/api/service-domains", "/api/service-catalog", "/api/service-archive", "/api/service-catalog-read"} {
		method := "GET"
		if strings.HasSuffix(path, "-archive") || strings.HasSuffix(path, "-read") {
			method = "POST"
		}
		w := panelRequest(a, method, path, M{}, nil, "")
		if w.Code != 401 && w.Code != 403 {
			t.Fatal(path, w.Code)
		}
	}
}
