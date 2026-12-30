// Package pathreport handles only point-in-time observations from a paired Linux node.
package pathreport

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/netip"
	"regexp"
)

const domain = "TailscaleKeen/TSMP/v1\n"

type Sample struct {
	Source   string `json:"source"`
	SourceIP string `json:"source_ip"`
	Target   string `json:"target"`
	TargetIP string `json:"target_ip"`
	At       int64  `json:"at"`
	Path     string `json:"path"`
	Micros   int64  `json:"us"`
}
type Report struct {
	Sample    Sample `json:"sample"`
	Signature string `json:"signature"`
}

var idPattern = regexp.MustCompile("^[A-Za-z0-9_-]{1,128}$")
var block = netip.MustParsePrefix("100.64.0.0/10")

func NodeID(s string) bool { return idPattern.MatchString(s) }
func TunnelIP(ip string) bool {
	addr, e := netip.ParseAddr(ip)
	return e == nil && block.Contains(addr) && ip != "100.100.100.100" && addr.String() == ip
}

func (s Sample) valid() bool {
	if !NodeID(s.Source) || !NodeID(s.Target) || s.Target == s.Source || !TunnelIP(s.SourceIP) || !TunnelIP(s.TargetIP) || s.TargetIP == s.SourceIP || s.At <= 0 {
		return false
	}
	switch s.Path {
	case "timeout":
		return s.Micros == -1
	case "direct", "derp", "relay", "unknown":
		return s.Micros >= 0 && s.Micros <= 60000000
	}
	return false
}
func (s Sample) payload() []byte {
	data, _ := json.Marshal(s)
	return append([]byte(domain), data...)
}
func Sign(key ed25519.PrivateKey, s Sample) (Report, error) {
	if len(key) != ed25519.PrivateKeySize || !s.valid() {
		return Report{}, errors.New("invalid sample")
	}
	return Report{s, hex.EncodeToString(ed25519.Sign(key, s.payload()))}, nil
}

func (r Report) Verify(publicKey string, now int64) bool {
	if !r.Sample.valid() || r.Sample.At < now-900 || r.Sample.At > now+30 {
		return false
	}
	pub, e := hex.DecodeString(publicKey)
	if e != nil || len(pub) != ed25519.PublicKeySize {
		return false
	}
	sig, e := hex.DecodeString(r.Signature)
	return e == nil && len(sig) == ed25519.SignatureSize && ed25519.Verify(pub, r.Sample.payload(), sig)
}
