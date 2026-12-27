package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"syscall"
)

// Outside all paths accessible through the USB web/file manager.
const storeDir = ".tailscalekeen-backups"

type backupUSB struct {
	disk usbVolume
	dir  *os.File
}

func openBackupUSB(v usbVolume, create bool) (backupStorage, error) {
	bad := E(storeUnavailable, 409)
	flags := syscall.O_CLOEXEC | syscall.O_DIRECTORY | syscall.O_NOFOLLOW | syscall.O_RDONLY
	root, e := syscall.Open(v.root, flags, 0)
	if e != nil {
		return nil, bad
	}
	defer syscall.Close(root)
	if _, ok := v.safeFD(root); !ok {
		return nil, bad
	}
	if create {
		if e = syscall.Mkdirat(root, storeDir, 0700); e != nil && !errors.Is(e, syscall.EEXIST) {
			return nil, bad
		}
	}
	fd, e := syscall.Openat(root, storeDir, flags, 0)
	if e != nil {
		if errors.Is(e, syscall.ENOENT) && !create {
			return &backupUSB{disk: v}, nil
		}
		return nil, bad
	}
	dir := os.NewFile(uintptr(fd), storeDir)
	if _, ok := v.safeFD(fd); !ok {
		dir.Close()
		return nil, bad
	}
	return &backupUSB{v, dir}, nil
}

func (u *backupUSB) close() {
	if u.dir != nil {
		u.dir.Close()
	}
}
func (u *backupUSB) list() ([]string, error) {
	files := []string{}
	if u.dir == nil {
		return files, nil
	}
	names, e := u.dir.Readdirnames(4097)
	if len(names) > 4096 || e != nil && e != io.EOF {
		return nil, E(storeUnavailable, 409)
	}
	for _, name := range names {
		if storeName.MatchString(name) {
			files = append(files, name)
		}
	}
	return files, nil
}
func (u *backupUSB) put(name string, b []byte) error {
	bad := E(storeUnavailable, 409)
	if u.dir == nil || !storeName.MatchString(name) || len(b) > storeMax {
		return bad
	}
	if err := dropUSBCheckSpace(u.dir, int64(len(b)), u.disk.Base != ""); err != nil {
		return err
	}
	root := int(u.dir.Fd())
	fd, e := syscall.Openat(root, name, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
	if e != nil {
		return bad
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	if _, ok := u.disk.safeFD(fd); !ok {
		return bad
	}
	if n, e := f.Write(b); e != nil || n != len(b) || f.Sync() != nil {
		syscall.Unlinkat(root, name)
		return bad
	}
	return nil
}
func (u *backupUSB) get(name string) ([]byte, error) {
	bad := E(storeUnavailable, 409)
	if u.dir == nil || !storeName.MatchString(name) {
		return nil, bad
	}
	fd, e := syscall.Openat(int(u.dir.Fd()), name, usbOPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if e != nil {
		return nil, bad
	}
	defer syscall.Close(fd)
	if st, ok := u.disk.safeFD(fd); !ok || st.Mode&syscall.S_IFMT != syscall.S_IFREG || st.Size > storeMax {
		return nil, bad
	}
	f, e := os.Open(usbFDPath(fd))
	if e != nil {
		return nil, bad
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, storeMax+1))
	if e != nil || len(b) > storeMax {
		return nil, bad
	}
	return b, nil
}

type backupDAV struct {
	ctx                  context.Context
	client               *http.Client
	base, user, password string
}

var davPath = regexp.MustCompile(`^/[a-zA-Z0-9._/-]*$`)

func openBackupDAV(ctx context.Context, p M, lookup adminLookup) (backupStorage, error) {
	raw, user, password := gs(p, "url"), gs(p, "user"), gs(p, "password")
	u, e := url.Parse(raw)
	if e != nil || len(raw) > 800 || u.Scheme != "https" || !davPath.MatchString(u.Path) || raw != "https://"+u.Host+u.Path ||
		path.Clean(u.Path) != strings.TrimSuffix(u.Path, "/") && u.Path != "/" || user == "" || strings.ContainsAny(user, ":\r\n") || len(user) > 128 || password == "" || len(password) > 512 {
		return nil, E(storeInvalid)
	}
	origin, e := adminOrigin("headscale", "https://"+u.Host)
	if e != nil {
		return nil, E(storeInvalid)
	}
	client, e := adminClient(ctx, origin, lookup)
	if e != nil {
		return nil, E(storeUnavailable, 502)
	}
	return &backupDAV{ctx, client, strings.TrimSuffix(raw, "/") + "/", user, password}, nil
}
func (v *backupDAV) close() { v.client.CloseIdleConnections() }
func (v *backupDAV) request(method, name string, buf []byte) ([]byte, error) {
	bad := E(storeUnavailable, 502)
	if method != "PROPFIND" && !storeName.MatchString(name) {
		return nil, bad
	}
	req, e := http.NewRequestWithContext(v.ctx, method, v.base+name, bytes.NewReader(buf))
	if e != nil {
		return nil, bad
	}
	req.SetBasicAuth(v.user, v.password)
	switch method {
	case "PROPFIND":
		req.Header.Set("Depth", "1")
		req.Header.Set("Content-Type", "application/xml")
	case "PUT":
		req.Header.Set("If-None-Match", "*")
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	resp, e := v.client.Do(req)
	if e != nil {
		return nil, bad
	}
	defer resp.Body.Close()
	if method == "PUT" {
		if resp.StatusCode == 201 || resp.StatusCode == 204 || resp.StatusCode == 200 {
			return nil, nil
		}
		return nil, bad
	}
	if method == "GET" && resp.StatusCode != 200 || method == "PROPFIND" && resp.StatusCode != 207 {
		return nil, bad
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, storeMax+1))
	if e != nil || len(b) > storeMax {
		return nil, bad
	}
	return b, nil
}
func (v *backupDAV) list() ([]string, error) {
	buf, e := v.request("PROPFIND", "", []byte(`<propfind xmlns="DAV:"><prop><resourcetype/></prop></propfind>`))
	if e != nil {
		return nil, e
	}
	var listing struct {
		Rows []struct {
			Href string `xml:"href"`
		} `xml:"response"`
	}
	if xml.Unmarshal(buf, &listing) != nil || len(listing.Rows) > 4097 {
		return nil, E(storeUnavailable, 502)
	}
	files := []string{}
	for _, row := range listing.Rows {
		// Never send credentials or requests to hrefs returned by the server.
		name := path.Base(row.Href)
		if storeName.MatchString(name) {
			files = append(files, name)
		}
	}
	return files, nil
}
func (v *backupDAV) get(name string) ([]byte, error) { return v.request("GET", name, nil) }
func (v *backupDAV) put(name string, b []byte) error { _, e := v.request("PUT", name, b); return e }
