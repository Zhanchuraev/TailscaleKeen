// Package drive defines the private VPS drive manifest shared with the router.
// Names are labels only. They are never used as OS paths or as public URLs.
package drive

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var id = regexp.MustCompile("^[0-9a-f]{48}$")

func ID(s string) bool { return id.MatchString(s) }
func Name(s string) bool {
	return s != "" && len(s) <= 180 && utf8.ValidString(s) && strings.TrimSpace(s) == s &&
		!strings.HasPrefix(s, ".") && !strings.HasSuffix(s, ".") && !strings.ContainsAny(s, `\/:`) &&
		!strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) })
}

type Entry struct {
	ID     string `json:"id"`
	Parent string `json:"parent"`
	Name   string `json:"name"`
	Folder bool   `json:"folder"`
	Size   int64  `json:"size"`
}
type Tree struct {
	Revision string  `json:"revision"`
	Items    []Entry `json:"items"`
}
type View struct {
	Tree
	Used  int64 `json:"used"`
	Quota int64 `json:"quota"`
}
type Edit struct {
	Op     string `json:"op"`
	Rev    string `json:"rev"`
	ID     string `json:"id"`
	Parent string `json:"parent"`
	Name   string `json:"name"`
}

const MaxItems = 512

func (t Tree) Valid() bool {
	if !ID(t.Revision) || len(t.Items) > MaxItems || t.Items == nil {
		return false
	}
	items := map[string]Entry{}
	seen := map[string]bool{}
	for _, it := range t.Items {
		k := it.Parent + "/" + strings.ToLower(it.Name)
		if !ID(it.ID) || items[it.ID].ID != "" || !Name(it.Name) || seen[k] || it.Size < 0 || it.Folder && it.Size != 0 {
			return false
		}
		seen[k] = true
		items[it.ID] = it
	}
	for _, it := range t.Items {
		for depth := 0; it.Parent != ""; depth++ {
			it = items[it.Parent]
			if !it.Folder || depth >= 24 {
				return false
			}
		}
	}
	return true
}
func (v View) Valid() bool { return v.Tree.Valid() && v.Used >= 0 && v.Quota >= 0 }
