package main

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// Only the built-in files subdomain can be created automatically. The
// destination is derived from a live download listener, never form data.
const filesProxy = "ip http proxy files"

type linkNative struct {
	hint, config, access string
}

// IPv6 (access6) can be cloud even on a router with direct IPv4.
func linkAccess(status string) string {
	for line := range strings.SplitSeq(status, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "access:" && (f[1] == "direct" || f[1] == "cloud") {
			return f[1]
		}
	}
	return ""
}

// Only the HTTPS port exposed by the vendor relay is constrained. The
// loopback listener uses a separate, unadvertised port.
func (n linkNative) unsupportedCloudPort() bool {
	if n.access != "cloud" || n.hint == "" {
		return false
	}
	_, port, _ := strings.Cut(n.hint, ":")
	switch port {
	case "", "443", "5083", "5443", "8083", "8443", "65083":
		return false
	}
	return true
}

func (n linkNative) blocked(l publicLink) bool {
	if l.Mode != "keendns" || !n.unsupportedCloudPort() {
		return false
	}
	root, _, _ := strings.Cut(strings.TrimPrefix(n.hint, "files."), ":")
	host, _, _ := strings.Cut(l.Domain, ":")
	return strings.HasSuffix(host, "."+root)
}

func (r *keenRouter) linkNative() linkNative {
	status, e := r.cli("show ndns")
	if e != nil {
		return linkNative{}
	}
	cfg, e := r.cli("show running-config")
	if e != nil {
		return linkNative{}
	}
	return linkNative{hint: linkDomainHint(status, cfg), config: normNative(cfg), access: linkAccess(status)}
}

func filesUpstream(port int) string {
	return "upstream http 127.0.0.1 " + strconv.Itoa(port)
}

func (n linkNative) filesPort() int {
	for line := range strings.SplitSeq(n.config, "\n") {
		if raw, ok := strings.CutPrefix(strings.TrimSpace(line), "upstream http 127.0.0.1 "); ok {
			port, err := strconv.Atoi(raw)
			if err == nil && port >= 18100 && port < 18400 {
				if _, _, _, complete := filesBlock(n.config, port); complete {
					return port
				}
			}
		}
	}
	return 0
}

// Never overwrite an existing rule. Reject additional options such as a
// second upstream, authentication, or an unexpected host binding.
func filesBlock(cfg string, port int) (rest string, present, valid, complete bool) {
	rest, b, valid := inspectFilesBlock(cfg, port)
	return rest, b.present, valid, valid && b.public && b.up && b.ndns && b.redirect
}

type filesProxyState struct {
	present, up, ndns, public, private, redirect bool
}

func inspectFilesBlock(cfg string, port int) (rest string, b filesProxyState, valid bool) {
	lines := strings.Split(cfg, "\n")
	restLines := make([]string, 0, len(lines))
	in := false
	for _, line := range lines {
		field := strings.TrimSpace(line)
		if field == line {
			in = false
		}
		if strings.EqualFold(field, filesProxy) {
			if b.present || line != filesProxy {
				return cfg, filesProxyState{present: true}, false
			}
			b.present, in = true, true
			continue
		}
		if !in {
			restLines = append(restLines, line)
			continue
		}
		switch {
		case field == filesUpstream(port) && !b.up:
			b.up = true
		case field == "domain ndns" && !b.ndns:
			b.ndns = true
		case field == "ssl redirect" && !b.redirect:
			b.redirect = true
		case field == "security-level public" && !b.public && !b.private:
			b.public = true
		case field == "security-level private" && !b.public && !b.private:
			b.private = true
		default:
			return cfg, b, false
		}
	}
	return strings.Join(restLines, "\n"), b, true
}

func (n linkNative) status(l publicLink) string {
	if l.Mode != "keendns" || l.Bind != "127.0.0.1" || l.Port < 18100 || l.Port >= 18400 || n.hint == "" || l.Domain != n.hint || l.expired() || n.unsupportedCloudPort() {
		return ""
	}
	rest, found, _, ok := filesBlock(n.config, l.Port)
	for line := range strings.SplitSeq(rest, "\n") {
		f := strings.Fields(line)
		if len(f) > 0 && f[0] == "upstream" && slices.Contains(f, strconv.Itoa(l.Port)) {
			return "conflict"
		}
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), filesProxy+" ") {
			return "conflict"
		}
	}
	if ok {
		return "configured"
	}
	if found {
		return "conflict"
	}
	if !slices.Contains(strings.Split(n.config, "\n"), "ip http ssl enable") {
		return ""
	}
	return "ready"
}

func (s *Service) setupPublicLink(data M) error {
	if len(data) != 4 || data["confirm"] != true || gs(data, "action") != "setup" || !linkIDPattern.MatchString(gs(data, "id")) {
		return E("link_invalid")
	}
	if s.state != liveState || s.jobs == nil || !s.jobs.lock.TryLock() {
		return E("link_native_failed", 409)
	}
	defer s.jobs.lock.Unlock()
	return withOpLock(s.state, func() error {
		if !s.profileGate.TryLock() {
			return E("link_native_failed", 409)
		}
		defer s.profileGate.Unlock()
		a := &s.shares
		a.mu.Lock()
		defer a.mu.Unlock()
		cfg, e := s.readLinks()
		if e != nil {
			return e
		}
		idx := slices.IndexFunc(cfg.Links, func(l publicLink) bool { return l.ID == gs(data, "id") })
		if idx < 0 || cfg.revision() != gs(data, "revision") || a.stopped || s.updateActive() || s.fleetTrialActive() {
			return E("link_changed", 409)
		}
		a.public.merge(&cfg)
		l := cfg.Links[idx]
		if !a.public.active(l) || l.expired() || l.spent(l.Downloads) {
			return E("link_changed", 409)
		}
		disks, _ := usbDisks()
		f, e := l.open(disks)
		if e != nil {
			return E(usbMissing, 409)
		}
		f.Close()
		return s.devicesExit().createFilesProxy(l, func() bool { return !s.updateActive() && !l.expired() && a.public.active(l) })
	})
}

func (d deviceRuntime) createFilesProxy(l publicLink, active func() bool) error {
	n := d.linkNative()
	failed := E("link_native_failed", 502)
	unknown := E("link_native_unknown", 502)
	if n.status(l) != "ready" {
		return E("link_native_conflict", 409)
	}
	live, disk, e := d.configPair()
	if e != nil || live != n.config {
		return failed
	}
	if live != disk {
		return E("link_native_dirty", 409)
	}
	before := live
	// Roll back only an identifiable new block, with the original startup
	// configuration intact. Never save changes made concurrently elsewhere.
	undo := func() error {
		cfg, saved, err := d.configPair()
		if err != nil || saved != before {
			return unknown
		}
		if cfg == before {
			return failed
		}
		rest, found, safe, _ := filesBlock(cfg, l.Port)
		if !found || !safe || rest != before {
			return unknown
		}
		_, _ = d.cli("no " + filesProxy)
		cfg, saved, err = d.configPair()
		if err != nil || cfg != before || saved != before {
			return unknown
		}
		return failed
	}
	// On 5.2.2 the upstream command fails unless the proxy already exists.
	// Check the private defaults and the actual target before granting access.
	privateStage := func(ready bool) bool {
		cfg, saved, err := d.configPair()
		if err != nil || saved != before {
			return false
		}
		rest, b, safe := inspectFilesBlock(cfg, l.Port)
		return safe && rest == before && b.present && b.private && b.up == ready &&
			b.ndns == ready && (!ready || b.redirect)
	}
	if !active() {
		return failed
	}
	if _, err := d.cli(filesProxy); err != nil || !privateStage(false) {
		return undo()
	}
	for _, part := range []string{filesUpstream(l.Port), "domain ndns", "ssl redirect"} {
		if !active() {
			return undo()
		}
		if _, err := d.cli(filesProxy + " " + part); err != nil {
			return undo()
		}
	}
	if !privateStage(true) || !active() {
		return undo()
	}
	if _, err := d.cli(filesProxy + " security-level public"); err != nil {
		return undo()
	}
	live, disk, e = d.configPair()
	rest, _, _, ok := filesBlock(live, l.Port)
	if e != nil || !ok || rest != before || disk != before || !active() {
		return undo()
	}
	_, _ = d.cli("system configuration save")
	for _, ms := range []time.Duration{0, 200, 500, 1000, 2000} {
		time.Sleep(ms * time.Millisecond)
		current, saved, err := d.configPair()
		if err != nil || current != live {
			return unknown
		}
		if saved == live {
			return nil
		}
		if saved != before {
			return unknown
		}
	}
	return undo()
}
