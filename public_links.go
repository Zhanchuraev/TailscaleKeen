package main

import (
	"encoding/json"
	"io"
	"net"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// An origin is one dedicated, non-management HTTP backend. TLS terminates
// on the selected reverse proxy. Never install a path on the panel mux.
type linkOrigin struct {
	Mode   string
	Domain string
	Port   int
	Bind   string
	Peer   string
	PeerID string
	Realm  string
}
type publicLink struct {
	Style        linkStyle        `json:",omitzero"`
	Presentation linkPresentation `json:",omitzero"`
	linkOrigin
	ID, Token, Password                string
	Username                           string `json:",omitempty"`
	Volume, Path                       string
	Size, Modified, Expires, Downloads int64
	UploadBatch                        bool                           `json:",omitempty"`
	UploadMiB                          int                            `json:",omitempty"`
	Folder                             bool                           `json:",omitempty"`
	DirectoryID                        uint64                         `json:",omitempty"`
	Limit                              int64                          `json:",omitempty"`
	Bytes                              int64                          `json:"-"`
	AutoCheck                          bool                           `json:",omitempty"`
	Paused                             bool                           `json:",omitempty"`
	ProxyAddress                       bool                           `json:",omitempty"`
	SpeedKiB                           int                            `json:",omitempty"`
	Primary                            linkAllowance                  `json:",omitzero"`
	Guests                             [extraRecipients]linkRecipient `json:",omitzero"`
}
type linkConfig struct {
	Links []publicLink
}

var linkIDPattern = regexp.MustCompile("^[0-9a-f]{32}$")
var linkTokenPattern = regexp.MustCompile("^[A-Za-z0-9_-]{43}$")
var linkHashPattern = regexp.MustCompile("^pbkdf2:sha256:600000[$][0-9a-f]{32}[$][0-9a-f]{64}$")

func linkDomain(raw string) string {
	h, p, has := strings.Cut(strings.ToLower(strings.TrimSpace(raw)), ":")
	if h == "" || siteDomain(h) != h {
		return ""
	}
	if !has {
		return h
	}
	port, e := strconv.ParseUint(p, 10, 16)
	if e != nil || port == 0 || strconv.Itoa(int(port)) != p {
		return ""
	}
	if port == 443 {
		return h
	}
	return h + ":" + p
}
func (o linkOrigin) valid() bool {
	if !domainPortValid(o.Port) || o.Domain == "" || linkDomain(o.Domain) != o.Domain {
		return false
	}
	ip, e := netip.ParseAddr(o.Bind)
	if e != nil || !ip.Is4() {
		return false
	}
	switch o.Mode {
	case "keendns":
		return (ip.IsPrivate() || o.Bind == "127.0.0.1") && o.Peer == "" && o.PeerID == "" && o.Realm == ""
	case "vps":
		v, e := netip.ParseAddr(o.Peer)
		return e == nil && v != ip && lanServiceTunnelIP(v) && lanServiceTunnelIP(ip) && lanPeerID.MatchString(o.PeerID) && serviceScopeRE.MatchString(o.Realm)
	}
	return false
}
func (l publicLink) expired() bool { return l.Expires != 0 && time.Now().Unix() >= l.Expires }
func (l publicLink) file() shareRule {
	kind := "file"
	if l.Folder {
		kind = "folder"
	}
	return shareRule{Kind: kind, Volume: l.Volume, Path: l.Path}
}
func (l publicLink) url() string {
	if l.UploadMiB > 0 {
		return "https://" + l.Domain + "/u/" + l.Token
	}
	return "https://" + l.Domain + "/d/" + l.Token
}
func (l publicLink) spent(count int64) bool { return l.Limit > 0 && count >= l.Limit }
func (l publicLink) withoutStats() publicLink {
	l.Downloads, l.Bytes = 0, 0
	l.Primary.Used = 0
	for i := range l.Guests {
		l.Guests[i].Allowance.Used = 0
	}
	return l
}
func (l publicLink) open(disks []usbVolume) (*os.File, error) {
	v, e := usbFind(disks, l.Volume)
	if e != nil {
		return nil, e
	}
	f, e := v.open(l.Path)
	if e != nil {
		return nil, e
	}
	info, e := f.Stat()
	if e == nil && l.Folder {
		st, ok := info.Sys().(*syscall.Stat_t)
		if ok && info.IsDir() && l.Path != "" && l.Path != v.Base && (l.Size < 0 || l.DirectoryID == st.Ino) {
			return f, nil
		}
		f.Close()
		return nil, E(usbMissing, 409)
	}
	if e != nil || !info.Mode().IsRegular() || (l.Size >= 0 && (info.Size() != l.Size || info.ModTime().UnixNano() != l.Modified)) {
		f.Close()
		return nil, E(usbMissing, 409)
	}
	return f, nil
}
func (l *publicLink) selectFile(volume, p string, disks []usbVolume) error {
	l.Volume, l.Path, l.Size = volume, p, -1
	if !validUSBShare(l.file()) {
		return E("link_invalid")
	}
	f, e := l.open(disks)
	if e != nil {
		return e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return E(usbMissing, 409)
	}
	l.Size, l.Modified = st.Size(), st.ModTime().UnixNano()
	if l.Folder {
		l.DirectoryID = st.Sys().(*syscall.Stat_t).Ino
		l.Size, l.Modified = 0, 0
	}
	return nil
}
func (c linkConfig) validate() error {
	if len(c.Links) > 64 {
		return E("link_full", 409)
	}
	ports := map[int]linkOrigin{}
	domains := map[string]linkOrigin{}
	seen := map[string]bool{}
	for _, l := range c.Links {
		if !l.valid() || !linkIDPattern.MatchString(l.ID) || !linkTokenPattern.MatchString(l.Token) || seen[l.ID] || seen[l.Token] ||
			!validUSBShare(l.file()) || l.Expires < 0 || l.Downloads < 0 || l.Size < 0 || l.Bytes < 0 || l.Limit < 0 || l.Limit > 1000000 || l.Folder != (l.DirectoryID != 0) || l.Password != "" && !linkHashPattern.MatchString(l.Password) {
			return E("link_invalid")
		}
		if !l.validStyle() || l.Style.Alias != "" && seen["alias/"+l.Style.Alias] {
			return E("link_invalid")
		}
		seen["alias/"+l.Style.Alias] = true
		if !l.validDelivery() || l.Username != "" && (l.Password == "" || !validLinkUsername(l.Username)) {
			return E("link_invalid")
		}
		maxSize, maxCount := uploadLimits(l.UploadBatch)
		if (l.UploadMiB != 0 || l.UploadBatch) && (!l.Folder || l.Password == "" || l.Expires <= 0 || l.Limit < 1 || l.Limit > int64(maxCount) || l.Downloads > l.Limit || l.AutoCheck || l.UploadMiB < 1 || l.UploadMiB > maxSize) {
			return E("link_invalid")
		}
		if l.Folder {
			for _, other := range c.Links {
				if other.ID != l.ID && usbOverlap(l.file(), other.file()) {
					return E("link_overlap", 409)
				}
			}
		}
		if p, ok := ports[l.Port]; ok && p != l.linkOrigin {
			return E("link_busy", 409)
		}
		if d, ok := domains[l.Domain]; ok && d != l.linkOrigin {
			return E("link_busy", 409)
		}
		seen[l.ID], seen[l.Token] = true, true
		ports[l.Port], domains[l.Domain] = l.linkOrigin, l.linkOrigin
	}
	if len(ports) > 8 {
		return E("link_full", 409)
	}
	return nil
}
func (c linkConfig) revision() string {
	links := slices.Clone(c.Links)
	for i := range links {
		links[i] = links[i].withoutStats()
	}
	return policyRevision(M{"links": links})
}
func (s *Service) linkPath() string { return filepath.Join(s.state, "public-links.private.json") }
func (s *Service) readLinks() (linkConfig, error) {
	empty := linkConfig{Links: []publicLink{}}
	f, e := os.Open(s.linkPath())
	if os.IsNotExist(e) {
		return empty, nil
	}
	if e != nil {
		return empty, E("link_store", 409)
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() > 2<<20 {
		return empty, E("link_store", 409)
	}
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	var c linkConfig
	if dec.Decode(&c) != nil || dec.Decode(new(any)) != io.EOF || c.Links == nil || c.validate() != nil {
		return empty, E("link_store", 409)
	}
	return c, nil
}
func (s *Service) publicLinkConflict(r shareRule) bool {
	cfg, e := s.readLinks()
	return e != nil || slices.ContainsFunc(cfg.Links, func(l publicLink) bool { return usbOverlap(l.file(), r) })
}

func linkLAN() []string {
	ips := []string{}
	all, _ := net.Interfaces()
	for _, v := range all {
		if v.Flags&net.FlagUp == 0 || !lanBridgeRE.MatchString(v.Name) {
			continue
		}
		addrs, _ := v.Addrs()
		for _, a := range addrs {
			p, e := netip.ParsePrefix(a.String())
			if e == nil && p.Addr().Is4() && p.Addr().IsPrivate() {
				ips = append(ips, p.Addr().String())
			}
		}
	}
	return ips
}
func (o linkOrigin) ready(snap M, lan []string) bool {
	if o.Mode == "keendns" {
		return o.Bind == "127.0.0.1" || slices.Contains(lan, o.Bind)
	}
	return lanServiceReady(snap) && o.Realm == lanPeerRealm(snap) && o.Bind == listIP(gm(snap, "self")).String() && o.Peer == catalogPeer(snap, o.PeerID).String()
}
func makeOrigin(data, snap M, lan []string) (linkOrigin, error) {
	port, _ := nativeInteger(data["port"], 1024, 65535)
	o := linkOrigin{Mode: gs(data, "mode"), Domain: linkDomain(gs(data, "domain")), Port: port, Peer: gs(data, "peer"), Bind: gs(data, "bind")}
	if o.Mode == "vps" {
		if o.Bind != "" || !lanServiceReady(snap) {
			return o, E("link_source", 409)
		}
		o.Realm, o.Bind = lanPeerRealm(snap), listIP(gm(snap, "self")).String()
		peers, _ := lanServicePeerRows(snap)
		for _, p := range peers {
			if gs(p, "ip") == o.Peer {
				o.PeerID = gs(p, "id")
			}
		}
		if o.PeerID == "" {
			return o, E("link_source", 409)
		}
	}
	if !o.valid() {
		return o, E("link_invalid")
	}
	if !o.ready(snap, lan) {
		return o, E("link_source", 409)
	}
	return o, nil
}
func (c linkConfig) change(data, snap M, lan []string, disks []usbVolume) (linkConfig, *publicLink, error) {
	if data["confirm"] != true || gs(data, "revision") != c.revision() {
		return c, nil, E("link_changed", 409)
	}
	next := linkConfig{Links: slices.Clone(c.Links)}
	action := gs(data, "action")
	index := slices.IndexFunc(next.Links, func(x publicLink) bool { return x.ID == gs(data, "id") })
	if action == "create" || action == "request" {
		upload := action == "request"
		size := len(data)
		username, named := data["username"].(string)
		if named {
			size--
		} else if _, exists := data["username"]; exists {
			return c, nil, E("link_invalid")
		}
		batch := false
		if raw, set := data["uploadBatch"]; set {
			if !upload || raw != true {
				return c, nil, E("link_request")
			}
			batch = true
			size--
		}
		maxSize, maxCount := uploadLimits(batch)
		amount := 1
		if raw, set := data["uploadCount"]; set && upload {
			n, ok := nativeInteger(raw, 1, maxCount)
			if !ok {
				return c, nil, E("link_request")
			}
			size--
			amount = n
		}
		if upload && size != 13 || !upload && size != 12 && size != 15 {
			return c, nil, E("link_invalid")
		}
		for _, k := range []string{"mode", "domain", "peer", "bind", "password", "volume", "path"} {
			if _, ok := data[k].(string); !ok {
				return c, nil, E("link_invalid")
			}
		}
		origin, e := makeOrigin(data, snap, lan)
		if e != nil {
			return c, nil, e
		}
		exp, ok := linkExpiry(data["expires"])
		pwd := gs(data, "password")
		if !ok || exp != 0 && int64(exp) <= time.Now().Unix() || pwd == "" && username != "" {
			return c, nil, E("link_invalid")
		}
		l := publicLink{linkOrigin: origin, ID: randHex(16), Token: b64Token(), Expires: int64(exp)}
		if upload {
			cap, ok := nativeInteger(data["uploadMiB"], 1, maxSize)
			if !ok || pwd == "" || exp == 0 || int64(exp) > time.Now().Add(7*24*time.Hour).Unix() {
				return c, nil, E("link_request")
			}
			l.Folder, l.UploadMiB, l.Limit, l.UploadBatch = true, cap, int64(amount), batch
		}
		if size == 15 {
			folder, ok := data["folder"].(bool)
			if !ok || !l.options(data) {
				return c, nil, E("link_invalid")
			}
			l.Folder = folder
		}
		if pwd != "" && !l.setCredentials(username, pwd) {
			return c, nil, E("link_invalid")
		}
		index = len(next.Links)
		next.Links = append(next.Links, l)
	} else if index < 0 {
		return c, nil, E("link_changed", 409)
	} else if action == "revoke" && len(data) == 4 {
		next.Links = slices.Delete(next.Links, index, index+1)
		return next, nil, nil
	} else if action == "domain" && len(data) == 5 {
		from, to := next.Links[index].Domain, linkDomain(gs(data, "domain"))
		if to == "" || to == from || next.Links[index].expired() {
			return c, nil, E("link_invalid")
		}
		for i := range next.Links {
			if next.Links[i].Domain == from {
				next.Links[i].Domain = to
			}
		}
		if e := next.validate(); e != nil {
			return c, nil, e
		}
		return next, &next.Links[index], nil
	} else if action == "style" {
		l := &next.Links[index]
		a := gm(data, "style")
		alias, ok1 := a["alias"].(string)
		theme, ok2 := a["theme"].(string)
		hidden, ok3 := a["hidden"].(string)
		if len(data) != 5 || len(a) != 3 || !(ok1 && ok2 && ok3) || l.UploadMiB != 0 {
			return c, nil, E("link_invalid")
		}
		l.Style = linkStyle{Alias: alias, Theme: theme, Hidden: hidden}
		if err := next.validate(); err != nil {
			return c, nil, err
		}
		return next, l, nil
	} else if action == "presentation" {
		l := &next.Links[index]
		a := gm(data, "presentation")
		archive, ok1 := a["archive"].(bool)
		preview, ok2 := a["preview"].(bool)
		resume, ok3 := a["resume"].(bool)
		title, ok4 := a["title"].(string)
		logo, ok5 := a["logo"].(string)
		if len(data) != 5 || len(a) != 5 || !(ok1 && ok2 && ok3 && ok4 && ok5) || l.UploadMiB != 0 {
			return c, nil, E("link_invalid")
		}
		l.Presentation = linkPresentation{Archive: archive, Preview: preview, Resume: resume, Title: title, Logo: logo}
		if err := next.validate(); err != nil {
			return c, nil, err
		}
		return next, l, nil
	} else if action == "recipient" || action == "delivery" {
		l := &next.Links[index]
		if len(data) != 5 || l.UploadMiB > 0 {
			return c, nil, E("link_invalid")
		}
		if action == "recipient" {
			if l.expired() || !l.editRecipient(gm(data, "recipient")) {
				return c, nil, E("link_invalid")
			}
		} else if !l.setDelivery(gm(data, "delivery")) {
			return c, nil, E("link_invalid")
		}
		if e := next.validate(); e != nil {
			return c, nil, e
		}
		return next, l, nil
	} else if action == "options" || action == "access" {
		l := &next.Links[index]
		_, edit := data["access"]
		fields := len(data)
		if edit {
			fields--
		}
		if action == "options" {
			if fields != 6 || !l.options(data) {
				return c, nil, E("link_invalid")
			}
		} else if !edit || fields != 4 {
			return c, nil, E("link_invalid")
		}
		if l.UploadMiB > 0 || l.expired() || edit && !l.changeCredentials(gm(data, "access")) {
			return c, nil, E("link_invalid")
		}
		if e := next.validate(); e != nil {
			return c, nil, e
		}
		return next, l, nil
	} else if action != "replace" || len(data) != 6 || next.Links[index].expired() || next.Links[index].Folder {
		return c, nil, E("link_invalid")
	}
	selected := &next.Links[index]
	if e := selected.selectFile(gs(data, "volume"), gs(data, "path"), disks); e != nil {
		return c, nil, e
	}
	if e := next.validate(); e != nil {
		return c, nil, e
	}
	return next, selected, nil
}

func (l *publicLink) options(data M) bool {
	limit, ok := nativeInteger(data["limit"], 0, 1000000)
	auto, valid := data["autoCheck"].(bool)
	if !ok || !valid {
		return false
	}
	l.Limit, l.AutoCheck = int64(limit), auto
	return true
}

// The base name belongs to the router's own configurator. Native web
// applications have their own subdomain and share the HTTPS port.
func validRouterLinkHost(domain, hint string) bool {
	if hint == "" {
		return true
	}
	root, port, _ := strings.Cut(strings.TrimPrefix(hint, "files."), ":")
	host, actual, _ := strings.Cut(domain, ":")
	return host != root && (!strings.HasSuffix(host, "."+root) || actual == port)
}

// Only the suggested host, HTTPS port and access mode leave the router.
func linkDomainHint(status, config string) string {
	var name, domain, port string
	for line := range strings.SplitSeq(status, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		switch f[0] {
		case "name:":
			if name == "" {
				name = f[1]
			}
		case "domain:":
			if domain == "" {
				domain = f[1]
			}
		}
	}
	if name == "" || strings.Contains(name, ".") || siteDomain(domain) == "" {
		return ""
	}
	for line := range strings.SplitSeq(config, "\n") {
		if strings.HasPrefix(line, "ip http ssl port ") {
			port = ":" + strings.TrimSpace(strings.TrimPrefix(line, "ip http ssl port "))
		}
	}
	return linkDomain("files." + name + "." + domain + port)
}
func (s *Service) publicLinks(data M) (M, error) {
	if gs(data, "action") == "view" && len(data) == 2 && linkIDPattern.MatchString(gs(data, "id")) {
		return M{"transfers": s.shares.public.transfers.rows(gs(data, "id"))}, nil
	}
	if gs(data, "action") == "check" || gs(data, "action") == "external-check" {
		return s.checkPublicLink(data)
	}
	if gs(data, "action") == "setup" {
		if e := s.setupPublicLink(data); e != nil {
			return nil, e
		}
		data = nil
	}
	native := routerAt(s, "/").linkNative()
	hint := native.hint
	a := &s.shares
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopped || s.updateActive() {
		return nil, E("link_changed", 409)
	}
	cfg, e := s.readLinks()
	if e != nil {
		return nil, e
	}
	a.public.merge(&cfg)
	var snap M
	if s.ts != nil {
		snap, _ = s.ts.snapshot(false)
	}
	lan := linkLAN()
	disks, _ := usbDisks()
	if data != nil {
		if gs(data, "action") == "cancel-transfer" {
			if len(data) != 5 || data["confirm"] != true || gs(data, "revision") != cfg.revision() || !a.public.transfers.stop(gs(data, "id"), gs(data, "transfer")) {
				return nil, E("link_changed", 409)
			}
			return M{"stopped": true}, nil
		}
		next, link, e := cfg.change(data, snap, lan, disks)
		if e != nil {
			return nil, e
		}
		if link != nil && cfg.offlineEdit(gs(data, "action"), *link) {
			// Updating credentials alone and disabling checks must also work
			// while the proxy is offline. No new listener is requested.
			link = nil
		}
		if link != nil {
			if gs(data, "action") == "delivery" {
				f, err := link.open(disks)
				if err != nil {
					return nil, E(usbMissing, 409)
				}
				f.Close()
			}
			if link.AutoCheck {
				if b, ok := s.probePeer(snap); !ok || (link.Mode == "vps" && (link.PeerID == b.Peer || link.Peer == b.IP)) {
					return nil, E("link_probe", 409)
				}
			}
			if gs(data, "action") != "replace" && !validRouterLinkHost(link.Domain, hint) {
				return nil, E("link_router_domain", 409)
			}
			if gs(data, "action") != "replace" && native.blocked(*link) {
				return nil, E("link_cloud_port", 409)
			}
			if link.UploadMiB > 0 && gs(data, "action") == "request" {
				v, err := usbFind(disks, link.Volume)
				if err != nil || s.fleet.files == nil || !s.fleet.files.drivePrivate(v, link.Path) || s.dropSaving.Load() || !v.allows(path.Join(link.Path, link.uploadName())) {
					return nil, E("link_request", 409)
				}
			}
			if s.existingShareConflict(link.file()) {
				return nil, E(usbMissing, 409)
			}
			if !link.ready(snap, lan) {
				return nil, E("link_source", 409)
			}
		}
		if e = s.installLinks(next, link, snap, lan); e != nil {
			return nil, e
		}
		cfg = next
	}
	busy := localTCPListeners()
	p := 18100
	for ; p < 18400; p++ {
		if !busy[p] && !a.reserves(p) && s.lanServicePort() != p && !s.serviceDomainPortBusy(p) && !s.funnelTargetBusy(p) {
			break
		}
	}
	if p >= 18400 {
		p = 0
	}
	if previous := native.filesPort(); previous != 0 && !busy[previous] && !a.reserves(previous) && s.lanServicePort() != previous && !s.serviceDomainPortBusy(previous) && !s.funnelTargetBusy(previous) {
		p = previous
	}
	ip := ""
	if addr := listIP(gm(snap, "self")); addr.IsValid() {
		ip = addr.String()
	}
	peers, _ := lanServicePeerRows(snap)
	s.syncLinkJournal(cfg, false)
	rows := make([]M, 0, len(cfg.Links))
	for _, l := range cfg.Links {
		f, e := l.open(disks)
		if f != nil {
			f.Close()
		}
		status := a.public.lastProbe(l)
		exhausted := l.spent(l.Downloads)
		rows = append(rows, M{"id": l.ID, "mode": l.Mode, "domain": l.Domain, "port": l.Port, "bind": l.Bind, "peer": l.Peer, "volume": l.Volume, "path": l.Path,
			"folder": l.Folder, "uploadMiB": l.UploadMiB, "uploadBatch": l.UploadBatch, "uploadName": l.uploadName(), "limit": l.Limit, "bytes": l.Bytes, "autoCheck": l.AutoCheck, "exhausted": exhausted, "lastCheck": status.when, "lastResult": status.code,
			"name": path.Base(l.Path), "expires": l.Expires, "protected": l.Password != "", "downloads": l.Downloads, "url": l.url(),
			"active": !l.expired() && !exhausted && a.public.active(l) && l.ready(snap, lan), "available": e == nil, "setup": native.status(l)})
		if l.Password != "" {
			rows[len(rows)-1]["username"] = l.loginName()
		}
		if l.UploadMiB == 0 {
			row := rows[len(rows)-1]
			row["recipients"], row["speedKiB"], row["paused"] = l.recipientRows(), l.SpeedKiB, l.Paused
			row["journal"] = a.public.journal.rows(l.ID)
			row["proxyAddress"] = l.ProxyAddress
			row["style"] = l.Style
			row["presentation"] = l.Presentation
			row["archiveError"] = l.Presentation.Archive && a.public.journal.failed()
			row["transfers"] = a.public.transfers.rows(l.ID)
		}
	}
	_, enabled := s.probePeer(snap)
	return M{"links": rows, "ip": ip, "lan": lan, "peers": peers, "suggest": p, "keendns": hint, "externalCheck": enabled,
		"dnsAccess": native.access, "cloudPortUnsupported": native.unsupportedCloudPort(), "revision": cfg.revision()}, nil
}
