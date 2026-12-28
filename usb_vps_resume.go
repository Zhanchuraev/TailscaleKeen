package main

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
)

// Only the opt-in uploader negotiates https://sabre.io/dav/http-patch/.
// Never append to the final name. Existing, verified TSKF1 archives and the
// regular PUT path require neither this extension nor a new archive codec.
const usbDAVBatch = 1 << 20

var errUSBNoPatch = errors.New("WebDAV partial upload unavailable")

type usbDAVUploadState struct {
	dav     *backupDAV
	version usbVersion
	tag     string
	size    int64
	buf     bytes.Buffer
}

func usbDAVHas(h http.Header, name, token string) bool {
	for _, line := range h.Values(name) {
		for _, val := range strings.Split(line, ",") {
			if strings.EqualFold(strings.TrimSpace(val), token) {
				return true
			}
		}
	}
	return false
}

func (u *usbDAVUploadState) request(method string) (*http.Response, error) {
	d := u.dav
	url := d.base + u.version.Remote + ".part"
	if method == "OPTIONS" {
		url = d.base
	}
	var body io.Reader
	if method == "PATCH" || method == "PUT" {
		body = usbPlanReader(d.ctx, bytes.NewReader(u.buf.Bytes()))
	}
	req, err := http.NewRequestWithContext(d.ctx, method, url, body)
	if err != nil {
		return nil, E("usb_vps", 409)
	}
	req.SetBasicAuth(d.user, d.password)
	req.Header.Set("Accept-Encoding", "identity")
	if body != nil {
		req.ContentLength = int64(u.buf.Len())
	}
	switch method {
	case "PUT":
		req.Header.Set("If-None-Match", "*")
		req.Header.Set("Content-Type", "application/octet-stream")
	case "PATCH":
		req.Header.Set("If-Match", u.tag)
		req.Header.Set("Content-Type", "application/x-sabredav-partialupdate")
		req.Header.Set("X-Update-Range", "append")
	case "MOVE":
		req.Header.Set("If-Match", u.tag)
		req.Header.Set("Overwrite", "F")
		req.Header.Set("Destination", d.base+u.version.Remote)
	case "GET":
		if u.tag != "" {
			req.Header.Set("If-Match", u.tag)
		}
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, E("usb_vps", 502)
	}
	if resp.StatusCode == 405 || resp.StatusCode == 501 || method == "PATCH" && resp.StatusCode == 415 {
		resp.Body.Close()
		return nil, errUSBNoPatch
	}
	return resp, nil
}

func usbDAVTag(resp *http.Response) (string, error) {
	if resp.StatusCode != 200 || resp.Uncompressed || resp.Header.Get("Content-Encoding") != "" || len(resp.Header.Values("Content-Range")) != 0 || resp.ContentLength < 0 || resp.ContentLength > dropMax+(4<<20) {
		return "", E("usb_vps", 502)
	}
	tag := resp.Header.Get("ETag")
	if len(resp.Header.Values("ETag")) != 1 || !usbStrongETag.MatchString(tag) {
		return "", errUSBNoPatch
	}
	return tag, nil
}

func (u *usbDAVUploadState) flush() error {
	if u.buf.Len() == 0 {
		return nil
	}
	method := "PUT"
	if u.tag != "" {
		method = "PATCH"
	}
	resp, e := u.request(method)
	if e != nil {
		return e
	}
	resp.Body.Close()
	if resp.StatusCode != 200 && resp.StatusCode != 204 && !(method == "PUT" && resp.StatusCode == 201) {
		return E("usb_vps", 502)
	}
	head, e := u.request("HEAD")
	if e != nil {
		return e
	}
	head.Body.Close()
	tag, e := usbDAVTag(head)
	if e != nil {
		return e
	}
	if head.ContentLength != u.size+int64(u.buf.Len()) || tag == u.tag {
		return E("usb_vps", 409)
	}
	u.tag, u.size = tag, head.ContentLength
	// A transport can finish closing the request body asynchronously.
	// Never reuse a slice that may still be read by the transport.
	u.buf = bytes.Buffer{}
	return nil
}

func (u *usbDAVUploadState) run(pass string, r usbSnapshotReader) error {
	d, v := u.dav, u.version
	options, e := u.request("OPTIONS")
	if e != nil {
		return e
	}
	options.Body.Close()
	if options.StatusCode != 200 && options.StatusCode != 204 {
		return E("usb_vps", 502)
	}
	if !usbDAVHas(options.Header, "DAV", "sabredav-partialupdate") ||
		len(options.Header.Values("Allow")) != 0 && !usbDAVHas(options.Header, "Allow", "MOVE") {
		return errUSBNoPatch
	}
	index, e := r.index(d.ctx)
	if e != nil || index.revision() != v.Output {
		return E("usb_changed", 409)
	}
	// A successful MOVE may have lost its reply. Never issue another write
	// to an existing final name, even if its contents cannot be validated.
	req, e := http.NewRequestWithContext(d.ctx, "HEAD", d.base+v.Remote, nil)
	if e != nil {
		return E("usb_vps", 409)
	}
	req.SetBasicAuth(d.user, d.password)
	final, e := d.client.Do(req)
	if e != nil {
		return E("usb_vps", 502)
	}
	final.Body.Close()
	switch final.StatusCode {
	case 200:
		return usbDAVRead(d, pass, v, nil)
	case 404:
	case 405, 501:
		return errUSBNoPatch
	default:
		return E("usb_vps", 502)
	}
	enc, e := newUSBDAVEncoder(pass, v.Remote, index)
	if e != nil {
		return e
	}
	prior, e := u.request("GET")
	if e != nil {
		return e
	}
	partial := E("usb_vps_partial", 409)
	var prefix *io.LimitedReader
	switch prior.StatusCode {
	case 404:
		prior.Body.Close()
		u.buf.Write(enc.header[:])
	case 200:
		defer prior.Body.Close()
		u.tag, e = usbDAVTag(prior)
		if e != nil {
			return e
		}
		u.size = prior.ContentLength
		prefix = &io.LimitedReader{R: prior.Body, N: u.size}
		var header [25]byte
		_, readErr := io.ReadFull(prefix, header[:])
		if readErr != nil || u.size > enc.length || u.size < int64(len(header)+len(enc.manifest)+enc.frame.key.Overhead()) ||
			!bytes.Equal(header[:5], enc.header[:5]) || !bytes.Equal(header[21:], enc.header[21:]) {
			return partial
		}
		enc.frame.key, e = storeCipher(pass, header[5:21])
		if e != nil {
			return E("usb_vps", 409)
		}
	default:
		prior.Body.Close()
		return E("usb_vps", 502)
	}
	// Match each complete, authenticated frame against the source in order.
	// No partial block, changed manifest, or mismatching version is appended.
	// The existing AEAD generates fresh random nonces for all new frames.
	e = enc.frames(d.ctx, r, index, v.Digest, func(raw []byte) error {
		if prefix != nil && prefix.N != 0 {
			old, err := enc.frame.read(prefix, len(raw))
			equal := err == nil && bytes.Equal(old, raw)
			clear(old)
			if !equal {
				return partial
			}
			return nil
		}
		if e := enc.frame.write(&u.buf, raw); e != nil {
			return e
		}
		if u.buf.Len() >= usbDAVBatch {
			return u.flush()
		}
		return nil
	})
	if e != nil {
		return e
	}
	if e = u.flush(); e != nil {
		return e
	}
	if u.size != enc.length {
		return E("usb_vps", 409)
	}
	// A server can acknowledge a write without persisting the right bytes.
	// Authenticate the whole temporary file before a conditional MOVE.
	check, e := u.request("GET")
	if e != nil {
		return e
	}
	defer check.Body.Close()
	tag, e := usbDAVTag(check)
	if e != nil || tag != u.tag || check.ContentLength != u.size ||
		usbDAVDecode(d.ctx, check.Body, pass, v, nil) != nil {
		return partial
	}
	after, e := r.index(d.ctx)
	if e != nil || after.revision() != v.Output || d.ctx.Err() != nil {
		return E("usb_changed", 409)
	}
	move, e := u.request("MOVE")
	if e != nil {
		return e
	}
	move.Body.Close()
	if move.StatusCode != 201 && move.StatusCode != 204 && move.StatusCode != 200 && move.StatusCode != 412 {
		return E("usb_vps", 502)
	}
	return usbDAVRead(d, pass, v, nil)
}

func usbDAVUpload(d *backupDAV, pass string, v usbVersion, r usbSnapshotReader, resume bool) (string, error) {
	if !usbDAVName.MatchString(v.Remote) {
		return "", E("usb_vps", 409)
	}
	if resume {
		u := usbDAVUploadState{dav: d, version: v}
		if e := u.run(pass, r); e != errUSBNoPatch {
			return "patch", e
		}
	}
	return "put", usbDAVWrite(d, pass, v, r)
}
