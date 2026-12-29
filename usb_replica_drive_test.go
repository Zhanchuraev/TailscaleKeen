package main

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestUSBPrivateDriveScope(t *testing.T) {
	s := NewService(t.TempDir())
	d := driveProfile{Base: "https://files.example.org"}
	key := strings.Repeat("x", 40)
	var err error
	d.Sealed, err = sealAdminToken(s.state, d.scope(), key)
	if err != nil || writeJSON(s.driveFile(), d) != nil {
		t.Fatal(err)
	}
	b, e := os.ReadFile(s.driveFile())
	if e != nil || strings.Contains(string(b), key) {
		t.Fatal("unsealed")
	}
	p := M{"action": "view"}
	out, e := s.usbReplica(context.Background(), p)
	if e != nil || out["base"] != d.Base || strings.Contains(string(jsonBytes(out)), d.Sealed) {
		t.Fatal("private view")
	}
	other := "https://other.example.org"
	r := usbCopyReceipt{Base: other, ID: strings.Repeat("a", 48)}
	for _, m := range []M{{"action": "create", "base": other}, {"action": "health", "base": other}, {"action": "delete", "id": r.ID}, {"action": "cloud", "id": r.ID}, {"action": "catalog", "base": other}, {"action": "other", "base": d.Base}} {
		m["saved"] = d.Base
		if _, e := s.withDrivePassword(m, []usbCopyReceipt{r}); e == nil {
			t.Fatal("origin mismatch", m["action"])
		}
	}
	q := M{"action": "health", "saved": d.Base, "base": d.Base}
	connected, e := s.withDrivePassword(q, nil)
	if e != nil || connected["password"] != key || q["password"] != nil {
		t.Fatal("credential handoff")
	}
	d.Base = other
	if writeJSON(s.driveFile(), d) != nil {
		t.Fatal("write")
	}
	if _, e = s.drivePassword(other); e == nil {
		t.Fatal("modified origin")
	}
	if _, e = s.usbReplica(context.Background(), M{"action": "forget", "confirm": true, "base": other}); e != nil {
		t.Fatal(e)
	}
	if s.driveProfile().Base != "" {
		t.Fatal("forget")
	}
}
