// Offline whole-disk imaging helper. This program is not linked into the panel.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"strings"
)

type disk struct {
	ID     string `json:"id"`
	Bytes  int64  `json:"bytes"`
	Sector int64  `json:"sector"`
}
type record struct {
	Format string `json:"format"`
	Source disk   `json:"source"`
	SHA256 string `json:"sha256"`
}

const format = "tsk-usb-v1"

var hex64 = regexp.MustCompile("^[a-f0-9]{64}$")

func (d disk) valid() bool {
	return hex64.MatchString(d.ID) && d.Bytes > 0 && d.Bytes < 1<<53 && (d.Sector == 512 || d.Sector == 4096) && d.Bytes%d.Sector == 0
}
func copyExactly(out io.Writer, in io.Reader, n int64) (string, error) {
	h := sha256.New()
	written, e := io.CopyN(io.MultiWriter(out, h), in, n)
	if e != nil || written != n {
		return "", fmt.Errorf("incomplete transfer at %d bytes: %v", written, e)
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
func readRecord(in io.Reader) (record, error) {
	var r record
	b, e := io.ReadAll(io.LimitReader(in, 4097))
	if e != nil || len(b) > 4096 {
		return r, fmt.Errorf("manifest read failed")
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if dec.Decode(&r) != nil || dec.Decode(new(any)) != io.EOF || r.Format != format || !r.Source.valid() || !hex64.MatchString(r.SHA256) {
		return r, fmt.Errorf("invalid USB manifest")
	}
	return r, nil
}
func checkImage(r record, f io.ReadSeeker) error {
	sz, e := f.Seek(0, io.SeekEnd)
	if e != nil || sz != r.Source.Bytes {
		return fmt.Errorf("wrong image size")
	}
	if _, e = f.Seek(0, io.SeekStart); e != nil {
		return e
	}
	sum, e := copyExactly(io.Discard, f, sz)
	if e != nil || sum != r.SHA256 {
		return fmt.Errorf("image checksum failed")
	}
	_, e = f.Seek(0, io.SeekStart)
	return e
}

// Both image and the replacement device must match a previous dry run.
func confirmation(r record, d disk) (string, error) {
	if !d.valid() || r.Source.ID == d.ID || d.Bytes != r.Source.Bytes || d.Sector != r.Source.Sector {
		return "", fmt.Errorf("a different unmounted USB drive with the same size and sector size is required")
	}
	h := sha256.Sum256([]byte(d.ID + ":" + r.SHA256))
	return fmt.Sprintf("ERASE-%x", h[:12]), nil
}
func createImage(dev *os.File, src disk, path string) error {
	if _, e := os.Lstat(path + ".json"); !os.IsNotExist(e) {
		return fmt.Errorf("manifest already present or inaccessible")
	}
	img, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer img.Close()
	sum, e := copyExactly(img, dev, src.Bytes)
	if e != nil {
		return e
	}
	if e = img.Sync(); e != nil {
		return e
	}
	r := record{format, src, sum}
	if e = checkImage(r, img); e != nil {
		return e
	}
	meta, e := os.OpenFile(path+".json", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer meta.Close()
	if e = json.NewEncoder(meta).Encode(r); e != nil {
		return e
	}
	if e = meta.Sync(); e != nil {
		return e
	}
	fmt.Println("Verified image SHA-256", r.SHA256)
	return nil
}
func restoreImage(r record, in io.Reader, out *os.File) error {
	sum, e := copyExactly(out, in, r.Source.Bytes)
	if e != nil || sum != r.SHA256 {
		return fmt.Errorf("incomplete restore, do not use this disk: %v", e)
	}
	if e = out.Sync(); e != nil {
		return e
	}
	return checkImage(r, out)
}
func loadImage(path string) (record, *os.File, error) {
	var r record
	for _, p := range []string{path, path + ".json"} {
		st, e := os.Lstat(p)
		if e != nil || !st.Mode().IsRegular() || runtime.GOOS != "windows" && st.Mode().Perm()&0022 != 0 {
			return r, nil, fmt.Errorf("expected protected regular file %s", p)
		}
	}
	meta, e := os.Open(path + ".json")
	if e != nil {
		return r, nil, e
	}
	defer meta.Close()
	r, e = readRecord(meta)
	if e != nil {
		return r, nil, e
	}
	f, e := os.Open(path)
	if e != nil {
		return r, nil, e
	}
	if e = checkImage(r, f); e != nil {
		f.Close()
		return r, nil, e
	}
	return r, f, nil
}
func execute(a []string) error {
	if len(a) == 3 && a[0] == "create" {
		dev, d, e := openUSB(a[1], false)
		if e != nil {
			return e
		}
		defer dev.Close()
		return createImage(dev, d, a[2])
	}
	if !(len(a) == 2 && a[0] == "verify" || len(a) == 3 && a[0] == "plan" || len(a) == 4 && a[0] == "restore") {
		return fmt.Errorf("usage: tsk-usb-image create /dev/sdX IMAGE | verify IMAGE | plan IMAGE /dev/sdY | restore IMAGE /dev/sdY ERASE-code")
	}
	r, img, e := loadImage(a[1])
	if e != nil {
		return e
	}
	defer img.Close()
	fmt.Println("Verified image SHA-256", r.SHA256)
	if a[0] == "verify" {
		return nil
	}
	write := a[0] == "restore"
	dev, d, e := openUSB(a[2], write)
	if e != nil {
		return e
	}
	defer dev.Close()
	code, e := confirmation(r, d)
	if e != nil {
		return e
	}
	if !write {
		fmt.Printf("No writes. Restore would erase all %d bytes of %s, USB ID %s. Verify the device before confirming with %s\n", d.Bytes, a[2], d.ID, code)
		return nil
	}
	if a[3] != code {
		return fmt.Errorf("confirmation does not match this image and drive")
	}
	if e = restoreImage(r, img, dev); e != nil {
		return e
	}
	fmt.Println("Restore verified. Eject safely before moving the disk.")
	return nil
}
func main() {
	if e := execute(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
