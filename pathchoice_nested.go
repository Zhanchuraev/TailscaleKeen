package main

import (
	"strconv"
	"strings"
)

// Nested choices belong to the router only. A shorter matching route must
// never broaden the destination selector, or revive a saved exact preference.
func (v *choiceScan) pair(key string) string {
	if row, ok := v.nested[key]; ok {
		return row.TS + "|" + row.ZT
	}
	return ""
}
func (v *choiceScan) routerDevice(key string) string {
	if row, ok := v.nested[key]; ok {
		return row.Device
	}
	return v.eligible[key]
}
func (v *choiceScan) selectorMode(key, mode string) string {
	row, ok := v.nested[key]
	if !ok {
		return mode
	}
	route := row.TS
	if mode == "zt" {
		route = row.ZT
	}
	if route == key {
		return mode
	}
	p, _ := nativePrefix(route)
	return mode + "/" + strconv.Itoa(p.Bits())
}
func validNestedPair(key, pair string) bool {
	a, b, ok := strings.Cut(pair, "|")
	if !ok || !choicePrefix(a) || !choicePrefix(b) || a == b {
		return false
	}
	t, _ := nativePrefix(a)
	z, _ := nativePrefix(b)
	if t.Bits() > z.Bits() {
		return key == a && z.Contains(t.Addr())
	}
	return key == b && t.Contains(z.Addr())
}
func (c *choiceState) validNested() bool {
	for key, pair := range c.Nested {
		if c.Saved[key].Device == "" || !validNestedPair(key, pair) {
			return false
		}
	}
	t := c.Trial
	return t == nil || t.Nested == "" || len(t.Clients) == 0 && validNestedPair(t.Prefix, t.Nested)
}
