package main

import (
	"bufio"
	"encoding/binary"
	"io"
	"net/netip"
	"regexp"
	"strings"
)

// Read V2Fly routercommon.GeoSiteList / GeoIPList without allocating the
// complete database. A group is required. Never expand a pattern to a prefix.
const geoMax = 48 << 20

var geoName = regexp.MustCompile(`^[a-zA-Z0-9_!.-]{1,80}$`)

const geoInvalid = "Проверьте тип базы и код группы. Нужна база GeoSite или GeoIP до 48 МиБ."
const geoEmpty = "В группе нет подходящих доменов или публичных сетей."

type geoReader struct {
	*bufio.Reader
	left int64
}

func (g *geoReader) scalar() (uint64, error) {

	var v uint64
	for i := 0; i < 10 && g.left > 0; i++ {
		v8, e := g.ReadByte()
		g.left--
		if e != nil {
			return 0, e
		}
		if i == 9 && v8 > 1 {
			return 0, E(geoInvalid)
		}
		v |= uint64(v8&127) << (7 * i)
		if v8 < 128 {
			return v, nil
		}
	}
	return 0, E(geoInvalid)
}
func (g *geoReader) field() (int, int, uint64, error) {
	t, e := g.scalar()
	if e != nil || t>>3 == 0 || t>>3 >= 1<<29 {
		return 0, 0, 0, E(geoInvalid)
	}
	n := uint64(0)
	switch t & 7 {
	case 0, 2:
		n, e = g.scalar()
	case 1:
		n = 8
	case 5:
		n = 4
	default:
		return 0, 0, 0, E(geoInvalid)
	}
	if e != nil || t&7 != 0 && n > uint64(g.left) {
		return 0, 0, 0, E(geoInvalid)
	}
	return int(t >> 3), int(t & 7), n, nil
}
func (g *geoReader) take(size uint64, max int) ([]byte, error) {
	if size > uint64(g.left) {
		return nil, E(geoInvalid)
	}
	g.left -= int64(size)
	if max == 0 {
		_, e := g.Discard(int(size))
		return nil, e
	}
	if size > uint64(max) {
		return nil, E(geoInvalid)
	}
	b := make([]byte, int(size))
	_, e := io.ReadFull(g, b)
	return b, e
}
func geoValue(b []byte, ip bool) (string, error) {
	var raw []byte
	var code uint64
	seen := false
	for len(b) > 0 {
		t, n := binary.Uvarint(b)
		if n <= 0 || t < 8 {
			return "", E(geoInvalid)
		}
		b = b[n:]
		v, n := binary.Uvarint(b)
		if n <= 0 {
			return "", E(geoInvalid)
		}
		b = b[n:]
		if t&7 == 0 {
			if t == 8 && !ip || t == 16 && ip {
				if seen {
					return "", E(geoInvalid)
				}
				code = v
				seen = true
			}
			continue
		}
		if t&7 != 2 || v > uint64(len(b)) {
			return "", E(geoInvalid)
		}
		if t == 10 && ip || t == 18 && !ip {
			if raw != nil {
				return "", E(geoInvalid)
			}
			raw = b[:v]
		}
		b = b[v:]
	}
	if ip {
		a, ok := netip.AddrFromSlice(raw)
		if !ok || code > uint64(a.BitLen()) {
			return "", E(geoInvalid)
		}
		return netip.PrefixFrom(a, int(code)).String(), nil
	}
	if code != 2 && code != 3 {
		return "", nil
	}
	return siteDomain(string(raw)), nil
}
func parseGeo(r io.Reader, format, name string) ([]string, error) {
	if !geoName.MatchString(name) || format != "geoip" && format != "geosite" {
		return nil, E(geoInvalid)
	}
	lr := &io.LimitedReader{R: r, N: geoMax + 1}
	g := geoReader{bufio.NewReaderSize(lr, 16<<10), geoMax}
	var out []string
	seen := map[string]bool{}
	used := 0
	for {
		if _, err := g.Peek(1); err == io.EOF {
			break
		} else if err != nil || g.left <= 0 {
			return nil, E(geoInvalid)
		}
		field, wire, n, e := g.field()
		if e != nil || field != 1 || wire != 2 {
			return nil, E(geoInvalid)
		}
		outer := g.left - int64(n)
		g.left = int64(n)
		field, wire, n, e = g.field()
		if e != nil || field != 1 || wire != 2 {
			return nil, E(geoInvalid)
		}
		group, e := g.take(n, 256)
		if e != nil {
			return nil, E(geoInvalid)
		}
		match := strings.EqualFold(name, string(group))
		if !match {
			if _, e = g.take(uint64(g.left), 0); e != nil {
				return nil, E(geoInvalid)
			}
		}
		for g.left > 0 {
			field, wire, v, e := g.field()
			if e != nil || field == 1 || format == "geoip" && field == 3 && (wire != 0 || v != 0) {
				return nil, E(geoInvalid)
			}
			if field != 2 {
				if wire != 0 {
					if _, e = g.take(v, 0); e != nil {
						return nil, E(geoInvalid)
					}
				}
				continue
			}
			if wire != 2 {
				return nil, E(geoInvalid)
			}
			b, e := g.take(v, 4096)
			if e != nil {
				return nil, E(geoInvalid)
			}
			s, e := geoValue(b, format == "geoip")
			if e != nil {
				return nil, e
			}
			if seen[s] || !validListEntry(s) {
				continue
			}
			used += len(s) + 3
			if used > catalogBytes {
				return nil, E(catalogLimit)
			}
			seen[s] = true
			out = append(out, s)
		}
		g.left = outer
	}
	if len(out) == 0 {
		return nil, E(geoEmpty)
	}
	return out, nil
}
