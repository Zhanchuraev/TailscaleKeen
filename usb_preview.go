package main

import (
	"bytes"
	"encoding/xml"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"unicode/utf8"
)

const usbPreviewMax = 512 << 10

// Never serve arbitrary bytes under a user supplied MIME type. Keep range
// support for approved media. For documents send only bounded UTF-8 text.
func serveUSBPreview(w http.ResponseWriter, r *http.Request, f *os.File, name string, st os.FileInfo) {
	ext := strings.ToLower(path.Ext(name))
	var source io.ReadSeeker = f
	kind := ""
	switch ext {
	case ".txt", ".log", ".json", ".csv", ".md", ".docx", ".odt":
		var text []byte
		if ext == ".docx" || ext == ".odt" {
			text = usbDocumentText(f, st.Size(), ext)
		} else if st.Size() <= usbPreviewMax {
			if b, err := io.ReadAll(io.LimitReader(f, usbPreviewMax+1)); err == nil && len(b) <= usbPreviewMax && utf8.Valid(b) && !bytes.Contains(b, []byte{0}) {
				text = b
			}
		}
		if text != nil {
			kind = "text/plain; charset=utf-8"
			source = bytes.NewReader(text)
		}
	default:
		media := map[string]string{".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp", ".mp4": "video/mp4", ".webm": "video/webm"}
		var head [512]byte
		n, err := f.ReadAt(head[:], 0)
		if (err == nil || err == io.EOF) && media[ext] == http.DetectContentType(head[:n]) {
			kind = media[ext]
		}
	}
	if kind == "" {
		http.Error(w, "Preview unavailable", http.StatusUnsupportedMediaType)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	http.ServeContent(w, r, "", st.ModTime(), source)
}

// Read only text nodes in the main document. Never unpack the document,
// resolve references, follow hyperlinks, or return XML/HTML to the client.
func usbDocumentText(f io.ReaderAt, n int64, ext string) []byte {
	z, err := usbZipReader(f, n)
	if err != nil {
		return nil
	}
	main := "word/document.xml"
	if ext == ".odt" {
		main = "content.xml"
	}
	const xmlMax = 1 << 20
	for _, part := range z.File {
		if part.Name != main {
			continue
		}
		if part.Flags&1 != 0 || !part.Mode().IsRegular() || part.UncompressedSize64 > xmlMax || part.CompressedSize64 > xmlMax {
			return nil
		}
		src, err := part.Open()
		if err != nil {
			return nil
		}
		defer src.Close()
		decoder := xml.NewDecoder(io.LimitReader(src, xmlMax+1))
		depth, textDepth, count := 0, 0, 0
		var out bytes.Buffer
		for out.Len() <= usbPreviewMax && count < 100000 {
			token, err := decoder.Token()
			if err == io.EOF && depth == 0 {
				return bytes.TrimSpace(out.Bytes())
			}
			if err != nil {
				return nil
			}
			count++
			switch x := token.(type) {
			case xml.Directive:
				return nil
			case xml.StartElement:
				depth++
				if depth > 64 {
					return nil
				}
				if textDepth == 0 && (ext == ".docx" && x.Name.Local == "t" || ext == ".odt" && (x.Name.Local == "p" || x.Name.Local == "h")) {
					textDepth = depth
				}
			case xml.CharData:
				if textDepth > 0 {
					out.Write(x)
				}
			case xml.EndElement:
				if x.Name.Local == "p" || x.Name.Local == "h" {
					out.WriteByte('\n')
				}
				if textDepth == depth {
					textDepth = 0
				}
				depth--
			}
		}
		return nil
	}
	return nil
}
