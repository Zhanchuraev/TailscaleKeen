package main

import (
	"slices"
	"strings"
	"time"
)

// Both families participate in the same LAN write-ahead journal.
// Never inspect or modify the IPv6 firewall on an unconfigured router.
func (n *networkRuntime) syncLAN6(c, prior M, test bool, other ...M) error {
	if c["ipv6_grants"] == nil && prior["ipv6_grants"] == nil && len(other) == 0 {
		return nil
	}
	wanted, e := renderLAN6(c, n.tun)
	if e != nil {
		return e
	}
	old, e := renderLAN6(prior, n.tun)
	if e != nil {
		return e
	}
	if !test && len(wanted.rules) > 0 && len(old.rules) == 0 {
		// Restoring an interrupted removal may find the original chains intact.
		other = append(other, n.lanCurrent())
	}
	for _, cfg := range other {
		p, err := renderLAN6(cfg, n.tun)
		if err != nil {
			return err
		}
		for rule := range p.rules {
			old.rules[rule] = true
		}
	}
	if len(wanted.rules) == 0 && len(old.rules) == 0 {
		return nil
	}
	rules, e := n.output(true, "ip", "-6", "rule", "show")
	if e != nil {
		return e
	}
	var batch ipRuleBatch
	live := map[string]bool{}
	for line := range strings.SplitSeq(rules, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || f[0] != "67:" {
			continue
		}
		for _, key := range []string{"from", "to"} {
			if i := slices.Index(f, key); i >= 0 && i+1 < len(f) {
				f[i+1] = strings.TrimSuffix(f[i+1], "/128")
			}
		}
		r := strings.Join(f[1:], " ")
		if !old.rules[r] && !wanted.rules[r] || test && !old.rules[r] {
			return E(lan6Busy, 409)
		}
		if !wanted.rules[r] || live[r] {
			batch.queue("del", "67", r)
		}
		live[r] = true
	}
	for _, r := range netSorted(wanted.rules) {
		if !live[r] {
			batch.queue("add", "67", r)
		}
	}
	if len(wanted.filter) > 0 {
		wanted.filter = append(n.Service.choiceForward6(c), wanted.filter...)
	}
	var lines []string
	for _, table := range []struct {
		name, base, chain string
		body              []string
	}{{"filter", "FORWARD", "TSKL6_FWD", wanted.filter}, {"nat", "POSTROUTING", "TSKL6_NAT", wanted.nat}} {
		listing, err := n.output(true, "ip6tables", "-t", table.name, "-S")
		if err != nil {
			return err
		}
		exists, jumps := false, 0
		for line := range strings.SplitSeq(listing, "\n") {
			f := netWords(line)
			if len(f) < 2 {
				continue
			}
			if f[0] == "-N" && f[1] == table.chain {
				exists = true
			}
			if slices.Equal(f, []string{"-A", table.base, "-j", table.chain}) {
				jumps++
				continue
			}
			if netChainTarget(f) == table.chain {
				return E(lan6Busy, 409)
			}
		}
		if exists && len(old.rules) == 0 {
			return E(lan6Busy, 409)
		}
		if !exists && len(table.body) == 0 {
			continue
		}
		lines = append(lines, "*"+table.name)
		if len(table.body) > 0 {
			lines = append(lines, ":"+table.chain+" - [0:0]")
		}
		for i := 0; i < jumps; i++ {
			lines = append(lines, "-D "+table.base+" -j "+table.chain)
		}
		if exists {
			lines = append(lines, "-F "+table.chain)
		}
		if len(table.body) > 0 {
			lines = append(lines, "-I "+table.base+" 1 -j "+table.chain)
			lines = append(lines, table.body...)
		} else {
			lines = append(lines, "-X "+table.chain)
		}
		lines = append(lines, "COMMIT")
	}
	if len(lines) > 0 {
		body := strings.Join(lines, "\n") + "\n"
		args := []string{"ip6tables-restore", "--noflush"}
		if _, e = n.exec(append(args, "--test"), 45*time.Second, true, body); e != nil {
			return e
		}
		if !test {
			if _, e = n.exec(args, 45*time.Second, true, body); e != nil {
				return e
			}
		}
	}
	if test {
		return nil
	}
	return batch.apply(n.exec, "-6")
}
