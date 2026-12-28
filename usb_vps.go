package main

import (
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"time"
)

// Dedicated file archives never enter the panel settings importer or its
// retention policy. The existing WebDAV schedule supplies the destination,
// password, CA-checked client and passphrase. Plans store no credentials.
var usbDAVName = regexp.MustCompile(`^tsk-usb-[a-f0-9]{32}\.tskf$`)

const usbDAVBlock = 128 << 10
const usbDAVManifestMax = 2 << 20

func (a *App) usbVPSConfig(expected string) (*storeSchedule, string, error) {
	cfg, _, e := a.svc.loadStoreSchedule()
	if e != nil || cfg == nil || !serviceScopeRE.MatchString(cfg.Realm) || cfg.Realm != a.svc.usbRealm() {
		return nil, "", E("usb_vps", 409)
	}
	binding := policyRevision(M{"url": cfg.URL, "user": cfg.User, "realm": cfg.Realm})
	if expected != "" && expected != binding {
		return nil, "", E("usb_vps", 409)
	}
	return cfg, binding, nil
}

type usbDAVRecord struct {
	Name      string
	Directory bool
	Size      int64
}
type usbDAVFrame struct {
	key      cipher.AEAD
	name     string
	sequence int
}

func (f *usbDAVFrame) aad() []byte {
	f.sequence++
	return []byte("TSKF1/" + f.name + "/" + strconv.Itoa(f.sequence))
}
func (f *usbDAVFrame) write(dst io.Writer, raw []byte) error {
	sealed := f.key.Seal(nil, nil, raw, f.aad())
	if n, e := dst.Write(sealed); e != nil || n != len(sealed) {
		return E("usb_vps", 502)
	}
	return nil
}
func (f *usbDAVFrame) read(src io.Reader, n int) ([]byte, error) {
	if n < 0 || n > usbDAVManifestMax {
		return nil, E("usb_vps", 409)
	}
	buf := make([]byte, n+f.key.Overhead())
	if _, e := io.ReadFull(src, buf); e != nil {
		return nil, E("usb_vps", 502)
	}
	plain, e := f.key.Open(nil, nil, buf, f.aad())
	if e != nil || len(plain) != n {
		return nil, E("usb_vps", 409)
	}
	return plain, nil
}

type usbDAVEncoder struct {
	frame    usbDAVFrame
	header   [25]byte
	manifest []byte
	length   int64
}

func newUSBDAVEncoder(password, name string, index usbSnapshotIndex) (*usbDAVEncoder, error) {
	if !usbDAVName.MatchString(name) || len(index.Entries) > usbTreeLimit {
		return nil, E("usb_invalid")
	}
	enc := &usbDAVEncoder{}
	copy(enc.header[:], "TSKF1")
	rand.Read(enc.header[5:21])
	key, e := storeCipher(password, enc.header[5:21])
	if e != nil {
		return nil, E("usb_vps", 409)
	}
	enc.frame = usbDAVFrame{key: key, name: name}
	rows := make([]usbDAVRecord, 0, len(index.Entries))
	blocks := int64(2) // manifest + final digest
	for _, row := range index.Entries {
		rows = append(rows, usbDAVRecord{row.Name, row.Directory, row.Size})
		blocks += (row.Size + usbDAVBlock - 1) / usbDAVBlock
	}
	enc.manifest = jsonBytes(rows)
	if len(enc.manifest) > usbDAVManifestMax {
		return nil, E("usb_archive")
	}
	binary.BigEndian.PutUint32(enc.header[21:], uint32(len(enc.manifest)))
	enc.length = int64(len(enc.header)+len(enc.manifest)+sha256.Size) + index.Bytes + blocks*int64(key.Overhead())
	return enc, nil
}
func (enc *usbDAVEncoder) encode(ctx context.Context, w io.Writer, r usbSnapshotReader, index usbSnapshotIndex, digest string) error {
	if _, e := w.Write(enc.header[:]); e != nil {
		return e
	}
	return enc.frames(ctx, r, index, digest, func(raw []byte) error { return enc.frame.write(w, raw) })
}

func (enc *usbDAVEncoder) frames(ctx context.Context, r usbSnapshotReader, index usbSnapshotIndex, digest string, emit func([]byte) error) error {
	if e := emit(enc.manifest); e != nil {
		return e
	}
	h := sha256.New()
	buf := make([]byte, usbDAVBlock)
	defer clear(buf)
	for _, row := range index.Entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		h.Write(jsonBytes([]any{row.Name, row.Directory, row.Size}))
		h.Write([]byte{0})
		if row.Directory {
			continue
		}
		f, e := r.open(ctx, row)
		if e != nil {
			return e
		}
		for left := row.Size; left > 0; {
			block := buf[:min(int64(len(buf)), left)]
			if _, e = io.ReadFull(f, block); e != nil || ctx.Err() != nil {
				f.Close()
				return E("usb_changed", 409)
			}
			h.Write(block)
			if e = emit(block); e != nil {
				f.Close()
				return e
			}
			left -= int64(len(block))
		}
		f.Close()
	}
	after, e := r.index(ctx)
	if e != nil || ctx.Err() != nil || after.revision() != index.revision() || hex.EncodeToString(h.Sum(nil)) != digest {
		return E("usb_changed", 409)
	}
	return emit(h.Sum(nil))
}

type usbDAVFile struct {
	frame *usbDAVFrame
	src   io.Reader
	left  int64
	buf   []byte
}

func (f *usbDAVFile) Read(b []byte) (int, error) {
	if len(f.buf) == 0 {
		if f.left == 0 {
			return 0, io.EOF
		}
		block, e := f.frame.read(f.src, int(min(int64(usbDAVBlock), f.left)))
		if e != nil {
			return 0, e
		}
		f.buf = block
		f.left -= int64(len(block))
	}
	n := copy(b, f.buf)
	clear(f.buf[:n])
	f.buf = f.buf[n:]
	return n, nil
}

// Verify every authenticated block and the version's independently recorded
// content digest. An incomplete GET never publishes a restored tree.
func usbDAVDecode(ctx context.Context, src io.Reader, password string, v usbVersion, w *usbTreeWriter) error {
	return readUSBArchive(ctx, src, password, v.Remote, &v, w)
}

// Standalone imports have no job record. Still authenticate the original
// filename, every record and the terminal digest before publishing the tree.
func readUSBArchive(ctx context.Context, src io.Reader, password, remote string, expected *usbVersion, w *usbTreeWriter) error {
	bad := E("usb_vps", 409)
	var header [25]byte
	if !usbDAVName.MatchString(remote) {
		return bad
	}
	if _, e := io.ReadFull(src, header[:]); e != nil || string(header[:5]) != "TSKF1" {
		return bad
	}
	key, e := storeCipher(password, header[5:21])
	if e != nil {
		return bad
	}
	frame := usbDAVFrame{key: key, name: remote}
	manifest, e := frame.read(src, int(binary.BigEndian.Uint32(header[21:])))
	if e != nil {
		return bad
	}
	var rows []usbDAVRecord
	if json.Unmarshal(manifest, &rows) != nil || rows == nil || len(rows) > usbTreeLimit || (expected != nil && len(rows) != expected.Count) {
		return bad
	}
	h := sha256.New()
	var total int64
	last := ""
	for _, row := range rows {
		if ctx.Err() != nil || !usbPathOK(row.Name) || row.Name <= last || row.Size < 0 || row.Size > dropMax-total || row.Directory && row.Size != 0 {
			return bad
		}
		last = row.Name
		total += row.Size
		h.Write(jsonBytes([]any{row.Name, row.Directory, row.Size}))
		h.Write([]byte{0})
		f := &usbDAVFile{frame: &frame, src: src, left: row.Size}
		if w != nil {
			e = w.add(row.Name, row.Directory, row.Size, func() (io.ReadCloser, error) { return io.NopCloser(io.TeeReader(f, h)), nil })
			if e != nil {
				return e
			}
		} else if n, e := io.Copy(h, f); e != nil || n != row.Size {
			return bad
		}
	}
	digest, e := frame.read(src, sha256.Size)
	if e != nil || !bytes.Equal(digest, h.Sum(nil)) ||
		(expected != nil && (total != expected.Bytes || hex.EncodeToString(digest) != expected.Digest)) {
		return bad
	}
	var extra [1]byte
	if n, e := src.Read(extra[:]); n != 0 || e != io.EOF || ctx.Err() != nil {
		return bad
	}
	return nil
}

func usbDAVRead(dav *backupDAV, pass string, v usbVersion, w *usbTreeWriter) error {
	bad := E("usb_vps", 502)
	if !usbDAVName.MatchString(v.Remote) {
		return bad
	}
	req, e := http.NewRequestWithContext(dav.ctx, http.MethodGet, dav.base+v.Remote, nil)
	if e != nil {
		return bad
	}
	req.SetBasicAuth(dav.user, dav.password)
	req.Header.Set("Accept-Encoding", "identity")
	resp, e := dav.client.Do(req)
	if e != nil {
		return bad
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Encoding") != "" || resp.ContentLength > dropMax+(4<<20) {
		return bad
	}
	return usbDAVDecode(dav.ctx, resp.Body, pass, v, w)
}
func usbDAVWrite(dav *backupDAV, pass string, v usbVersion, r usbSnapshotReader) error {
	ctx := dav.ctx
	index, e := r.index(ctx)
	if e != nil || index.revision() != v.Output {
		return E("usb_changed", 409)
	}
	enc, e := newUSBDAVEncoder(pass, v.Remote, index)
	if e != nil {
		return e
	}
	reader, writer := io.Pipe()
	defer reader.Close()
	req, e := http.NewRequestWithContext(ctx, http.MethodPut, dav.base+v.Remote, usbPlanStream(ctx, reader))
	if e != nil {
		writer.Close()
		return E("usb_vps", 409)
	}
	req.ContentLength = enc.length
	req.Header.Set("If-None-Match", "*")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.SetBasicAuth(dav.user, dav.password)
	done := make(chan error, 1)
	go func() {
		err := enc.encode(ctx, writer, r, index, v.Digest)
		writer.CloseWithError(err)
		done <- err
	}()
	resp, err := dav.client.Do(req)
	reader.Close()
	streamErr := <-done
	if err != nil {
		return E("usb_vps", 502)
	}
	resp.Body.Close()
	// A lost response can leave the exact archive on the server. An existing
	// name is accepted only after decrypting and comparing against the receipt.
	if resp.StatusCode != 412 && (streamErr != nil || resp.StatusCode != 201 && resp.StatusCode != 204 && resp.StatusCode != 200) {
		return E("usb_vps", 502)
	}
	return usbDAVRead(dav, pass, v, nil)
}

func (a *App) usbVPSOperation(ctx context.Context, disk usbVolume, p *usbPlan, v *usbVersion, dest string) error {
	if !a.svc.backupStoreMu.TryLock() {
		return E("usb_busy", 409)
	}
	defer a.svc.backupStoreMu.Unlock()
	cfg, _, e := a.usbVPSConfig(p.Binding)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go watchUSBRealm(ctx, cfg.Realm, a.svc.usbRealm, cancel, 10*time.Second)
	dav, e := openBackupDAV(ctx, M{"url": cfg.URL, "user": cfg.User, "password": cfg.Password}, net.DefaultResolver.LookupNetIP)
	if e != nil {
		return E("usb_vps", 409)
	}
	defer dav.close()
	dav.client.Timeout = dropTimeout
	if dest != "" {
		e = a.usbNewTree(ctx, disk, dest, func(w *usbTreeWriter) error {
			if e := usbDAVRead(dav, cfg.Passphrase, *v, w); e != nil {
				return e
			}
			if a.svc.usbRealm() != cfg.Realm {
				return E("usb_changed", 409)
			}
			return nil
		})
		if e == nil {
			p.Status = "restored"
		}
		return e
	}
	remote := *v
	remote.Remote = "tsk-usb-" + policyRevision(M{"plan": p.ID, "version": v.Name, "digest": v.Digest})[:32] + ".tskf"
	reader := usbSnapshotReader{disk: disk, usbSnapshotSource: usbSnapshotSource{Volume: disk.ID, Path: path.Join(p.Path, v.Name), Directory: true}}
	v.Upload, e = usbDAVUpload(dav, cfg.Passphrase, remote, reader, p.VPSResume)
	if e != nil {
		return e
	}
	if a.svc.usbRealm() != cfg.Realm {
		return E("usb_changed", 409)
	}
	v.Remote = remote.Remote
	return nil
}
