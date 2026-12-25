package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
)

// Keep a bounded, single-level PROPFIND independent of the paged HTML view.
// Never follow an unverified pathname, including when reading metadata.
const (
	davMaxXML      = 16 << 10
	davMaxChildren = 2048
)

func davETag(info os.FileInfo) string {
	return fmt.Sprintf(`W/"%x-%x"`, info.ModTime().UnixNano(), info.Size())
}

func davHref(p string, dir bool) string {
	if dir && !strings.HasSuffix(p, "/") {
		p += "/"
	}
	return (&url.URL{Path: p}).EscapedPath()
}

type davNames struct {
	Names []struct{ XMLName xml.Name } `xml:",any"`
}

type davFind struct {
	XMLName   xml.Name  `xml:"DAV: propfind"`
	All       *struct{} `xml:"DAV: allprop"`
	NamesOnly *struct{} `xml:"DAV: propname"`
	Prop      *davNames `xml:"DAV: prop"`
	Include   *davNames `xml:"DAV: include"`
}

func (q davFind) requested() *davNames {
	if q.All != nil {
		return q.Include
	}
	return q.Prop
}

func (q *davFind) parse(data []byte) bool {
	if len(bytes.TrimSpace(data)) == 0 {
		q.All = &struct{}{}
		return true
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	if dec.Decode(q) != nil || dec.Decode(new(struct{})) != io.EOF {
		return false
	}
	switch {
	case q.All != nil:
		if q.NamesOnly != nil || q.Prop != nil {
			return false
		}
	case q.Include != nil || (q.NamesOnly == nil) == (q.Prop == nil):
		return false
	}
	if list := q.requested(); list != nil {
		// Unknown names must be echoed with a 404 for each child. Bound
		// their aggregate size, including any repeated namespace URI.
		budget := 1536
		if len(list.Names) == 0 || len(list.Names) > 32 {
			return false
		}
		for _, prop := range list.Names {
			budget -= len(prop.XMLName.Space) + len(prop.XMLName.Local)
			if budget < 0 {
				return false
			}
		}
	}
	return true
}

type davProperty struct {
	XMLName    xml.Name
	Value      string    `xml:",chardata"`
	Collection *struct{} `xml:"collection,omitempty"`
}

type davPropstat struct {
	Properties []davProperty `xml:"prop>*"`
	Status     string        `xml:"status"`
}

type davResponse struct {
	XMLName xml.Name      `xml:"response"`
	Href    string        `xml:"href"`
	Stats   []davPropstat `xml:"propstat"`
}

func (q davFind) response(p, name string, info os.FileInfo) davResponse {
	available := []davProperty{
		{XMLName: xml.Name{Local: "displayname"}, Value: name},
		{XMLName: xml.Name{Local: "resourcetype"}},
		{XMLName: xml.Name{Local: "getlastmodified"}, Value: info.ModTime().UTC().Format(http.TimeFormat)},
	}
	if info.IsDir() {
		available[1].Collection = &struct{}{}
	} else {
		available = append(available,
			davProperty{XMLName: xml.Name{Local: "getcontentlength"}, Value: strconv.FormatInt(info.Size(), 10)},
			davProperty{XMLName: xml.Name{Local: "getcontenttype"}, Value: "application/octet-stream"},
			davProperty{XMLName: xml.Name{Local: "getetag"}, Value: davETag(info)})
	}
	found := davPropstat{Status: "HTTP/1.1 200 OK"}
	missing := davPropstat{Status: "HTTP/1.1 404 Not Found"}
	if q.All != nil || q.NamesOnly != nil {
		found.Properties = available
		if q.NamesOnly != nil {
			for i := range found.Properties {
				found.Properties[i] = davProperty{XMLName: available[i].XMLName}
			}
		}
	}
	if list := q.requested(); list != nil {
		for _, prop := range list.Names {
			hit := false
			for _, a := range available {
				if prop.XMLName.Space == "DAV:" && prop.XMLName.Local == a.XMLName.Local {
					if q.All == nil {
						found.Properties = append(found.Properties, a)
					}
					hit = true
					break
				}
			}
			if !hit {
				missing.Properties = append(missing.Properties, davProperty{XMLName: prop.XMLName})
			}
		}
	}
	response := davResponse{Href: davHref(p, info.IsDir())}
	for _, stat := range []davPropstat{found, missing} {
		if len(stat.Properties) > 0 {
			response.Stats = append(response.Stats, stat)
		}
	}
	return response
}

func davPropfind(w http.ResponseWriter, req *http.Request, f *os.File, info os.FileInfo, p, name string, open func(string) (*os.File, error)) {
	depth := strings.ToLower(strings.TrimSpace(req.Header.Get("Depth")))
	switch depth {
	case "0", "1":
	case "", "infinity":
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, xml.Header+`<error xmlns="DAV:"><propfind-finite-depth/></error>`)
		return
	default:
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	data, err := io.ReadAll(io.LimitReader(req.Body, davMaxXML+1))
	var q davFind
	if len(data) > davMaxXML {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil || !q.parse(data) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var names []string
	if depth == "1" && info.IsDir() {
		names, err = f.Readdirnames(davMaxChildren + 1)
		if len(names) > davMaxChildren {
			// Reporting a partial collection as complete can cause sync
			// clients to delete local copies of omitted files.
			w.WriteHeader(http.StatusInsufficientStorage)
			return
		}
		if err != nil && err != io.EOF {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	if _, err = io.WriteString(w, xml.Header+`<multistatus xmlns="DAV:">`); err != nil {
		return
	}
	enc := xml.NewEncoder(w)
	if err := enc.Encode(q.response(req.URL.Path, name, info)); err != nil {
		return
	}
	for _, child := range names {
		if req.Context().Err() != nil {
			return
		}
		file, err := open(p + "/" + child)
		if err != nil {
			continue
		}
		childInfo, err := file.Stat()
		file.Close()
		if err != nil {
			continue
		}
		if err := enc.Encode(q.response(path.Join(req.URL.Path, child), child, childInfo)); err != nil {
			return
		}
	}
	_, _ = io.WriteString(w, "</multistatus>")
}
