package main

import (
	"slices"
	"time"
)

const (
	exitBackupLimit     = 4
	exitRecoverySamples = 5
	exitHourlyLimit     = 6
	exitReturnCooldown  = 30 * time.Minute
)

// A legacy pair is not upgraded on read. In particular, "attempted" on
// a v1.15 pair means the one allowed command has already been issued.
func exitBackups(c M) []string {
	if v, ok := c["backups"]; ok {
		return strList(v)
	}
	if b := gs(c, "backup"); b != "" {
		return []string{b}
	}
	return []string{}
}

func exitExpected(c M) string {
	if !gb(c, "attempted") {
		return gs(c, "primary")
	}
	if id := gs(c, "active"); id != "" {
		if !contains(exitBackups(c), id) {
			return ""
		}
		return id
	}
	return gs(c, "backup")
}

func exitCandidate(snap M, id string) bool {
	peer := exitPeer(snap, id)
	return gb(peer, "Online") && !gb(peer, "ExitNode") && exitAddress(peer, snap) != ""
}

func exitNext(c, snap M) string {
	for _, id := range exitBackups(c) {
		if id != gs(c, "primary") && id != exitExpected(c) && !contains(strList(c["visited"]), id) && exitCandidate(snap, id) {
			return id
		}
	}
	return ""
}

// Count attempts, not successful CLI responses. A rollback must always
// be possible even if the trial itself used the last available attempt.
func exitRecent(c M, now time.Time) []string {
	var recent []string
	for _, stamp := range strList(c["attempts"]) {
		if at, err := time.Parse(time.RFC3339, stamp); err != nil || now.Sub(at) < time.Hour {
			recent = append(recent, stamp)
		}
	}
	return recent
}

func exitReturnAllowed(c M, now time.Time) bool {
	if !gb(c, "auto_return") || !gb(c, "attempted") {
		return false
	}
	if stamp := gs(c, "retry_after"); stamp != "" {
		after, e := time.Parse(time.RFC3339, stamp)
		return e == nil && !now.Before(after)
	}
	return true
}

// A healthy active reserve is the rollback path, not proof that the
// primary has internet. Only its own fresh HTTPS check can commit a trial.
func exitRecoveryCount(c, snap M, last, obs exitSample) int {
	if !exitReturnAllowed(c, time.Unix(obs.at, 0)) || obs.result != "ok" || !gb(exitPeer(snap, obs.id), "Online") || !exitCandidate(snap, gs(c, "primary")) {
		return 0
	}
	if last.rev != obs.rev || last.realm != obs.realm || last.id != obs.id || last.recovered == 0 || obs.at-last.recoveryAt >= 150 || obs.at < last.recoveryAt {
		return 1
	}
	if obs.at-last.recoveryAt < 45 {
		return 0
	}
	return min(exitRecoverySamples, last.recovered+1)
}

func exitRecordSwitch(c M, target, mode string, now time.Time) {
	stamp := now.UTC().Format(time.RFC3339)
	c["attempts"] = append(exitRecent(c, now), stamp)
	if gb(c, "smart") {
		recordSmartExit(c, target, mode, now)
		return
	}
	switch mode {
	case "return":
		c["trial_from"] = exitExpected(c)
		c["attempted"] = false
		delete(c, "active")
	case "rollback":
		c["attempted"], c["active"] = true, target
		c["retry_after"] = now.Add(exitReturnCooldown).UTC().Format(time.RFC3339)
		delete(c, "trial_from")
	default:
		if gb(c, "attempted") && !contains(strList(c["visited"]), exitExpected(c)) {
			c["visited"] = append(slices.Clone(strList(c["visited"])), exitExpected(c))
		}
		c["attempted"], c["active"] = true, target
	}
}

func exitRequestList(params M) ([]string, bool, bool) {
	if len(params) == 4 && gs(params, "backup") != "" {
		return []string{gs(params, "backup")}, false, true
	}
	back := strList(params["backups"])
	auto, ok := params["auto_return"].(bool)
	fields := 5
	if _, smart := params["smart"]; smart {
		if !gb(params, "smart") || auto {
			return nil, false, false
		}
		fields++
	}
	if !ok || len(params) != fields || len(back) == 0 || len(back) > exitBackupLimit {
		return nil, false, false
	}
	if raw, ok := params["backups"].([]any); ok && len(raw) != len(back) {
		return nil, false, false
	}
	for i, id := range back {
		if id == "" || id == gs(params, "primary") || contains(back[:i], id) {
			return nil, false, false
		}
	}
	return back, auto, true
}
