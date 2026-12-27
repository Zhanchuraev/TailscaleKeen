package main

import (
	"fmt"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
)

// Generate locally. No URL in logs, query strings, third-party APIs or
// SVG metadata. Only a fixed numeric path derived from the QR modules.
func (s *Service) publicLinkQR(data M) (M, error) {
	page := data["page"] == true
	expected := 2
	if page {
		expected++
	}
	if len(data) != expected || !linkIDPattern.MatchString(gs(data, "id")) {
		return nil, E("link_invalid")
	}
	_, g, e := s.publicLinkForCheck(data)
	if e != nil {
		return nil, e
	}
	if g == nil || g.link.spent(g.count.Load()) {
		return nil, E("link_changed", 409)
	}
	target := g.link.url()
	if page {
		if g.link.Folder {
			return nil, E("link_invalid")
		}
		target += "/page"
	}
	svg, e := linkQRTarget(target)
	if e != nil || g.ctx.Err() != nil {
		return nil, E("link_invalid")
	}
	return M{"svg": svg}, nil
}

func linkQR(l publicLink) (string, error) {
	return linkQRTarget(l.url())
}
func linkQRTarget(target string) (string, error) {
	q, e := qrcode.New(target, qrcode.Medium)
	if e != nil {
		return "", e
	}
	matrix := q.Bitmap()
	var svg strings.Builder
	fmt.Fprintf(&svg, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges"><rect width="100%%" height="100%%" fill="white"/><path fill="black" d="`, len(matrix), len(matrix))
	for y, row := range matrix {
		for x := 0; x < len(row); {
			if !row[x] {
				x++
				continue
			}
			start := x
			for x < len(row) && row[x] {
				x++
			}
			fmt.Fprintf(&svg, "M%d %dh%dv1H%dz", start, y, x-start, start)
		}
	}
	svg.WriteString(`"/></svg>`)
	return svg.String(), nil
}
