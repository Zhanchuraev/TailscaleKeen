package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUSBStandaloneImport(t *testing.T) {
	ctx := t.Context()
	a, source, _, _ := usbManagerFixture(t)
	want := strings.Repeat("data", 40000)
	usbTestWrite(t, source.root, "Input/sub/file", want)
	usbTestWrite(t, source.root, "Input/empty", "")
	reader := usbSnapshotReader{disk: source, usbSnapshotSource: usbSnapshotSource{Volume: source.ID, Path: "Input", Directory: true}}
	index, err := reader.index(ctx)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := a.copySnapshot(ctx, reader, index, source, "Version", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	name := "tsk-usb-" + randHex(16) + ".tskf"
	const pass = "standalone fixture"
	enc, err := newUSBDAVEncoder(pass, name, index)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err = enc.encode(ctx, &buf, reader, index, digest); err != nil {
		t.Fatal(err)
	}
	// No schedule, version record or copy of the original tree on the target.
	b, disk, _, _ := usbManagerFixture(t)
	restore := func(file, folder, password string, raw []byte) error {
		t.Helper()
		if err := os.WriteFile(filepath.Join(disk.root, file), raw, 0600); err != nil {
			t.Fatal(err)
		}
		return b.usbImport(ctx, disk, file, usbManagerStamp(t, disk, file), folder, password)
	}
	if err = restore(name, "First", pass, buf.Bytes()); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(disk.root, "First/sub/file")); err != nil || string(got) != want {
		t.Fatal("wrong content", err)
	}
	if err = restore(name, "First", pass, buf.Bytes()); err == nil {
		t.Fatal("destination overwritten")
	}
	for _, bad := range []struct {
		file, password string
		data           []byte
	}{
		{name, "another password", buf.Bytes()},
		{"tsk-usb-" + randHex(16) + ".tskf", pass, buf.Bytes()},
		{name, pass, buf.Bytes()[:buf.Len()-3]},
		{name, pass, append(bytes.Clone(buf.Bytes()), 1)},
	} {
		if err = restore(bad.file, "Bad", bad.password, bad.data); err == nil {
			t.Fatal("invalid import accepted")
		}
		if _, err := os.Stat(filepath.Join(disk.root, "Bad")); !os.IsNotExist(err) {
			t.Fatal("partial output")
		}
	}
	if _, err = b.startUSBImport(&Session{role: "admin"}, disk, M{}); err == nil || err.Error() != "Недостаточно прав" {
		t.Fatal("owner-only check missing")
	}
}
