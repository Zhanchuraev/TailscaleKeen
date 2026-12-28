package main

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

// Local CLI only. Never accept auth keys, filenames, global lock operations,
// raw CLI flags or disablement secrets from a browser.
var (
	tailLockNode   = regexp.MustCompile(`^nodekey:[a-f0-9]{64}$`)
	tailLockPublic = regexp.MustCompile(`^[tn]lpub:[a-f0-9]{64}$`)
)

type adminLockState struct {
	Enabled       *bool
	NodeKeySigned bool
	PublicKey     string
	Head          json.RawMessage
	TrustedKeys   []struct {
		Public, Key string
		Votes       uint
	}
	VisiblePeers  []struct{}
	FilteredPeers []struct{ Name, DNSName, NodeKey string }
}

func lockReport(raw string, self string, data M) (M, error) {
	var st adminLockState
	if self == "" || len(raw) > adminMaxBytes || json.Unmarshal([]byte(raw), &st) != nil || st.Enabled == nil || len(st.FilteredPeers) > adminMaxRows {
		return nil, errAdminInvalid
	}
	trusted := false
	if len(st.TrustedKeys) > adminMaxRows {
		return nil, errAdminInvalid
	}
	signers := []M{}
	for _, k := range st.TrustedKeys {
		value := k.Public
		if value == "" {
			value = k.Key
		}
		if tailLockPublic.MatchString(value) {
			local := tailLockPublic.MatchString(st.PublicKey) && value[1:] == st.PublicKey[1:]
			trusted = trusted || local
			signers = append(signers, M{"suffix": value[len(value)-12:], "votes": k.Votes, "local": local})
		}
	}
	canSign := *st.Enabled && st.NodeKeySigned && trusted
	revision := policyRevision(M{"local": self, "lock": st})
	pending := []M{}
	matches := 0
	for _, p := range st.FilteredPeers {
		name := p.DNSName
		if name == "" {
			name = p.Name
		}
		if !tailLockNode.MatchString(p.NodeKey) || len(name) > 300 {
			return nil, errAdminInvalid
		}
		pending = append(pending, M{"name": name, "suffix": p.NodeKey[len(p.NodeKey)-12:]})
		if p.NodeKey == gs(data, "node") {
			matches++
		}
	}
	if gs(data, "action") == "tailLockSign" && (!canSign || matches != 1 || revision != gs(data, "revision") || !tailLockPublic.MatchString(gs(data, "rotation"))) {
		return nil, errAdminConflict
	}
	return M{"router": self, "revision": revision, "enabled": *st.Enabled, "signed": st.NodeKeySigned, "trusted": len(st.TrustedKeys), "signers": signers, "canSign": canSign, "visible": len(st.VisiblePeers), "pending": pending}, nil
}

// AUMs can contain disablement material, signatures and private metadata.
// Decode only the operation and report an allow-listed label, never Raw/State.
func lockChanges(raw string) []string {
	var log struct {
		Messages []struct{ AUM struct{ MessageKind string } }
	}
	if len(raw) > adminMaxBytes || json.Unmarshal([]byte(raw), &log) != nil || log.Messages == nil || len(log.Messages) > 12 {
		return nil
	}
	out := make([]string, 0, len(log.Messages))
	for _, item := range log.Messages {
		switch op := item.AUM.MessageKind; op {
		case "add-key", "remove-key", "update-key", "no-op", "checkpoint":
			out = append(out, op)
		default:
			out = append(out, "unknown")
		}
	}
	return out
}

func (a *App) tailLock(ctx context.Context, data M, active func() bool) (M, error) {
	sign := gs(data, "action") == "tailLockSign"
	if (sign && (len(data) != 5 || gs(data, "expect") != "tailLockSign" || !tailLockNode.MatchString(gs(data, "node")) || !tailLockPublic.MatchString(gs(data, "rotation")))) || (!sign && len(data) != 1) {
		return nil, E(errAdminRequest.Error())
	}
	select {
	case a.adminSem <- struct{}{}:
		defer func() { <-a.adminSem }()
	default:
		return nil, E(errPolicyBusy.Error(), 429)
	}
	snap, e := a.svc.ts.snapshot(true)
	control := strings.TrimSuffix(gs(gm(snap, "prefs"), "ControlURL"), "/")
	self := idOf(gm(snap, "self"))
	if e != nil || self == "" || (control != "https://controlplane.tailscale.com" && control != "https://login.tailscale.com") || !gb(snap, "online") || gs(snap, "backend_state") != "Running" {
		return nil, E("Подключите сам роутер к официальной сети Tailscale.")
	}
	r, e := a.svc.ts.run(6*time.Second, false, "lock", "status", "--json")
	if e != nil || r == nil || r.Code != 0 {
		return nil, E("Клиент роутера не вернул статус Tailnet Lock.")
	}
	out, e := lockReport(r.Stdout, self, data)
	if e != nil || ctx.Err() != nil || !active() {
		return nil, E(errAdminConflict.Error())
	}
	if !sign {
		if gb(out, "enabled") {
			history, err := a.svc.ts.run(4*time.Second, false, "lock", "log", "--json", "--limit=12")
			if err == nil && history != nil && history.Code == 0 {
				out["changes"] = lockChanges(history.Stdout)
			}
			if ctx.Err() != nil || !active() {
				return nil, E(errAdminConflict.Error())
			}
		}
		return out, nil
	}
	r, e = a.svc.ts.run(12*time.Second, false, "lock", "sign", gs(data, "node"), gs(data, "rotation"))
	if e != nil || r == nil || r.Code != 0 {
		return nil, E("Не удалось подтвердить подпись. Проверьте статус Tailnet Lock на устройстве.")
	}
	return M{"ok": true}, nil
}
