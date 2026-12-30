package main

import (
	"bytes"
	"os"
	"strings"
	"time"

	"tailscalekeen/internal/pathreport"
)

// The trust list is local to this router, independent of the Headscale
// collector. An observation never grants permissions to a peer.
const agentTrustFile = "/opt/var/lib/tsk-events/path-agents.json"
const agentDenied = "Проверьте подпись, разрешённые устройства, подключение и время отчёта. Допустимый возраст отчёта — 15 минут."

type pathAgentTrust struct {
	Control string `json:"control"`
	Reader  string `json:"reader"`
	Agents  []struct {
		Source  string   `json:"source"`
		Key     string   `json:"key"`
		Targets []string `json:"targets"`
	} `json:"agents"`
}

func checkPathAgent(file string, snap M, epoch, raw string, now int64) (pathreport.Sample, error) {
	fail := E(agentDenied, 403)
	deny := pathreport.Sample{}
	var signed pathreport.Report
	if epoch == "" || epoch != gs(snap, "monitor_epoch") || len(raw) > 2048 || !catalogDecode(strings.NewReader(raw), 2048, &signed) {
		return deny, fail
	}
	st, e := os.Lstat(file)
	if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 32768 {
		return deny, fail
	}
	b, e := os.ReadFile(file)
	var trust pathAgentTrust
	if e != nil || !catalogDecode(bytes.NewReader(b), 32768, &trust) || trust.Control == "" || trust.Control != gs(gm(snap, "prefs"), "ControlURL") || trust.Reader == "" || trust.Reader != idOf(gm(snap, "self")) || len(trust.Agents) > 32 {
		return deny, fail
	}
	report := signed.Sample
	target := catalogPeer(snap, report.Target)
	if report.Target == trust.Reader {
		target = listIP(gm(snap, "self"))
	}
	if catalogPeer(snap, report.Source).String() != report.SourceIP || target.String() != report.TargetIP {
		return deny, fail
	}
	var key string
	seen := map[string]bool{}
	for _, a := range trust.Agents {
		if !lanPeerID.MatchString(a.Source) || seen[a.Source] || len(a.Targets) > 64 || len(a.Key) != 64 || a.Source == trust.Reader {
			return deny, fail
		}
		seen[a.Source] = true
		for _, id := range a.Targets {
			if !lanPeerID.MatchString(id) || id == a.Source {
				return deny, fail
			}
			if a.Source == report.Source && id == report.Target {
				key = a.Key
			}
		}
	}
	if !signed.Verify(key, now) {
		return deny, fail
	}
	return report, nil
}

func (s *Service) verifyPathAgent(epoch, raw string) (any, error) {
	if !s.profileGate.TryRLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.profileGate.RUnlock()
	snap, e := s.ts.snapshot(false)
	if e != nil {
		return nil, E(agentDenied, 403)
	}
	report, e := checkPathAgent(agentTrustFile, snap, epoch, raw, time.Now().Unix())
	if e != nil {
		return nil, e
	}
	return M{"epoch": epoch, "sample": report}, nil
}
