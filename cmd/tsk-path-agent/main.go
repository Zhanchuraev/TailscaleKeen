// tsk-path-agent is an offline, one-shot reporter. It has no network
// listener. Its only connection is the local tailscaled UNIX socket.
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"time"

	"tailscalekeen/internal/pathreport"
)

const socket = "/var/run/tailscale/tailscaled.sock"

var unavailable = errors.New("check tailscaled, socket permissions and online node IDs")
var invalidKey = errors.New("invalid key file or permissions")

type node struct {
	ID              string
	Online, Expired bool
	TailscaleIPs    []string
}
type status struct {
	BackendState string
	Self         node
	Peer         map[string]node
}

func (s status) address(id string) string {
	var found string
	for _, p := range s.Peer {
		if p.ID != id {
			continue
		}
		if !p.Online || p.Expired || found != "" {
			return ""
		}
		for _, ip := range p.TailscaleIPs {
			if pathreport.TunnelIP(ip) {
				found = ip
				break
			}
		}
		if found == "" {
			return ""
		}
	}
	if found != "" {
		for _, p := range s.Peer {
			if p.ID != id {
				for _, ip := range p.TailscaleIPs {
					if ip == found {
						return ""
					}
				}
			}
		}
	}
	return found
}

func (s status) sample(source, target string) (pathreport.Sample, error) {
	var v pathreport.Sample
	if !pathreport.NodeID(source) || !pathreport.NodeID(target) || source == target || s.Self.ID != source || s.BackendState != "Running" || s.Self.Expired || !s.Self.Online {
		return v, unavailable
	}
	v.Source, v.Target = source, target
	for _, ip := range s.Self.TailscaleIPs {
		if pathreport.TunnelIP(ip) {
			v.SourceIP = ip
			break
		}
	}
	v.TargetIP = s.address(target)
	if v.SourceIP == "" || v.TargetIP == "" || v.SourceIP == v.TargetIP {
		return pathreport.Sample{}, unavailable
	}
	return v, nil
}

type call func(context.Context, string, string, any) error

func localAPI(ctx context.Context, method, path string, dst any) error {
	req, e := http.NewRequestWithContext(ctx, method, "http://local-tailscaled.sock/localapi/v0/"+path, nil)
	if e != nil {
		return unavailable
	}
	tx := http.Transport{DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 8192, DialContext: func(c context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: time.Second}).DialContext(c, "unix", socket)
	}}
	defer tx.CloseIdleConnections()
	res, e := tx.RoundTrip(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return unavailable
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, 4<<20+1))
	if e != nil || len(b) > 4<<20 || json.Unmarshal(b, dst) != nil {
		return unavailable
	}
	return nil
}
func probe(ctx context.Context, source, target string, api call) (pathreport.Sample, error) {
	snapshot := func() (pathreport.Sample, error) {
		var s status
		if e := api(ctx, "GET", "status", &s); e != nil {
			return pathreport.Sample{}, unavailable
		}
		return s.sample(source, target)
	}
	before, e := snapshot()
	if e != nil {
		return pathreport.Sample{}, e
	}
	q := url.Values{"type": {"TSMP"}, "ip": {before.TargetIP}, "size": {"0"}}
	var pong struct {
		IP, Err, Endpoint, PeerRelay string
		IsLocalIP                    bool
		LatencySeconds               *float64
		DERPRegionID                 int
	}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := api(pctx, "POST", "ping?"+q.Encode(), &pong)
	at := time.Now().Unix()
	after, e := snapshot()
	if e != nil || before != after {
		return pathreport.Sample{}, unavailable
	}
	before.At = at
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		before.Path = "timeout"
		before.Micros = -1
		return before, nil
	}
	if err != nil || pong.IP != before.TargetIP || pong.Err != "" || pong.IsLocalIP || pong.LatencySeconds == nil || *pong.LatencySeconds < 0 || *pong.LatencySeconds > 60 {
		return pathreport.Sample{}, unavailable
	}
	before.Micros = int64(*pong.LatencySeconds*1000000 + 0.5)
	switch {
	case pong.PeerRelay != "":
		before.Path = "relay"
	case pong.DERPRegionID > 0:
		before.Path = "derp"
	case pong.Endpoint != "":
		before.Path = "direct"
	default:
		before.Path = "unknown"
	}
	return before, nil
}

type agentKey struct {
	Source  string   `json:"source"`
	Targets []string `json:"targets"`
	Seed    string   `json:"seed"`
}

func (k agentKey) valid() bool {
	if !pathreport.NodeID(k.Source) || len(k.Targets) == 0 || len(k.Targets) > 64 {
		return false
	}
	seen := map[string]bool{}
	for _, id := range k.Targets {
		if !pathreport.NodeID(id) || id == k.Source || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func initKey(file, source string, targets []string) error {
	cfg := agentKey{Source: source, Targets: targets}
	if !cfg.valid() {
		return invalidKey
	}
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		return e
	}
	f, e := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return invalidKey
	}
	cfg.Seed = hex.EncodeToString(key.Seed())
	e = json.NewEncoder(f).Encode(cfg)
	if err := f.Close(); err != nil || e != nil {
		return invalidKey
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"source": source, "targets": targets, "key": hex.EncodeToString(pub)})
}
func loadKey(file, target string) (string, ed25519.PrivateKey, error) {
	st, e := os.Lstat(file)
	if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 16384 {
		return "", nil, invalidKey
	}
	b, e := os.ReadFile(file)
	var k agentKey
	if e != nil || json.Unmarshal(b, &k) != nil || !k.valid() || !slices.Contains(k.Targets, target) {
		return "", nil, invalidKey
	}
	seed, e := hex.DecodeString(k.Seed)
	if e != nil || len(seed) != ed25519.SeedSize {
		return "", nil, invalidKey
	}
	return k.Source, ed25519.NewKeyFromSeed(seed), nil
}
func run(a []string) error {
	if len(a) >= 4 && a[0] == "init" {
		return initKey(a[1], a[2], a[3:])
	}
	if len(a) != 3 || a[0] != "probe" || !pathreport.NodeID(a[2]) {
		return errors.New("usage: tsk-path-agent init KEY_FILE SOURCE_ID TARGET_ID... | probe KEY_FILE TARGET_ID")
	}
	source, k, e := loadKey(a[1], a[2])
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	s, e := probe(ctx, source, a[2], localAPI)
	if e != nil {
		return e
	}
	rep, e := pathreport.Sign(k, s)
	if e != nil {
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(rep)
}
func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
