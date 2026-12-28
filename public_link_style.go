package main

import (
	"regexp"
	"strings"
)

// Comparable so credential and grant changes still invalidate in-flight readers.
type linkStyle struct {
	Alias  string `json:"alias,omitempty"`
	Theme  string `json:"theme,omitempty"`
	Hidden string `json:"hidden,omitempty"`
}

var publicAlias = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{2,31}$`)

func (l publicLink) validStyle() bool {
	s := l.Style
	if s == (linkStyle{}) {
		return true
	}
	if l.UploadMiB != 0 || s.Alias != "" && (!publicAlias.MatchString(s.Alias) || l.Password == "") {
		return false
	}
	if s.Theme != "" && s.sheet() == "" {
		return false
	}
	if s.Hidden == "" {
		return true
	}
	if !l.Folder || len(s.Hidden) > 4096 || strings.Count(s.Hidden, "\n") >= 64 {
		return false
	}
	for p := range strings.SplitSeq(s.Hidden, "\n") {
		if !usbPathOK(l.Path + "/" + p) {
			return false
		}
	}
	return true
}

// Only fixed CSS is rendered. No arbitrary remote URLs or user-supplied styles.
func (s linkStyle) sheet() string {
	switch s.Theme {
	case "lagoon":
		return `:root{color-scheme:light;--bg:linear-gradient(145deg,#c7eee6,#f3faf9 65%,#dfeef8) fixed;--paper:#fff;--line:#c8dfde;--fg:#103637;--sub:#456563;--action:#006e68;--hover:#ecf9f7;--tag:#d9f3ef;--rule:#e5efee}`
	case "night":
		return `:root{color-scheme:dark;--bg:radial-gradient(ellipse at top,#2b3759,#0d1323 80%) fixed;--paper:#182239;--line:#344365;--fg:#f7f9ff;--sub:#afbfda;--action:#95caff;--hover:#203252;--tag:#293f61;--rule:#293854;--shade:none}`
	case "sand":
		return `:root{color-scheme:light;--bg:#f4efe7;--paper:#fffdf9;--line:#dcd3c9;--fg:#302116;--sub:#705949;--action:#934622;--hover:#faf1e6;--tag:#fae6d3;--rule:#ece2d6}`
	}
	return ""
}

func (l publicLink) exclusions() func(string) bool {
	if l.Style.Hidden == "" {
		return nil
	}
	paths := make(map[string]bool)
	for p := range strings.SplitSeq(l.Style.Hidden, "\n") {
		paths[strings.ToLower(l.Path+"/"+p)] = true
	}
	return func(p string) bool {
		for p = strings.ToLower(p); p != ""; {
			if paths[p] {
				return true
			}
			i := strings.LastIndexByte(p, '/')
			if i < 0 {
				break
			}
			p = p[:i]
		}
		return false
	}
}
