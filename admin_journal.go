package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// Use the panel's rotating audit log. Never include a raw host, user-supplied
// operation, URL, registration ID, token or policy body in a controller entry.
func adminAuditLabel(fields M) (string, string) {
	op := gs(fields, "action")
	switch op {
	case "tailLockSign":
		return "admin/local/tailLockSign", ""
	case "certIssue":
		return "admin/local/certIssue", ""
	case "memberRole", "memberSuspend", "memberRestore", "memberApprove", "authIssue", "authRevoke", "shareInvite", "shareCancel", "memberInvite", "memberCancel", "streamSet", "streamStop",
		"applyPolicy", "cloudApply", "cloudCreate", "cloudDelete", "cloudUpdate", "cloudTest", "register", "routes", "revokeUnused", "rename", "delete", "authorize", "expire", "tags", "createUser", "updateUser", "deleteUser", "invite", "inviteRevoke", "roomSchedule", "peerSchedule", "careEnable", "keyAuditEnable", "careStop", "careRestore", "careDiscard", "archiveEnable", "archivePause", "archiveResume", "archiveErase", "batchCommit", "batchUndo":
	default:
		return "admin", ""
	}
	provider := gs(fields, "provider")
	server, e := adminOrigin(provider, gs(fields, "server"))
	if e != nil {
		return "admin", ""
	}
	return "admin/" + provider + "/" + op, policyRevision(M{"origin": server})[:12]
}

func (a *App) controllerJournal() []M {
	rows := []M{}
	for _, name := range []string{a.svc.audit, filepath.Join(a.state, "audit.previous.jsonl")} {
		data, ok := tailFile(name, 128<<10)
		if !ok {
			continue
		}
		lines := strings.Split(data, "\n")
		for i := len(lines) - 1; i >= 0 && len(rows) < 128; i-- {
			if !strings.Contains(lines[i], "panel_access") {
				continue
			}
			var event M
			if json.Unmarshal([]byte(lines[i]), &event) != nil || gs(event, "event") != "panel_access" {
				continue
			}
			details := gm(event, "details")
			parts := strings.Split(gs(details, "operation"), "/")
			if len(parts) != 3 || parts[0] != "admin" {
				continue
			}
			row := pick(details, []string{"user", "status", "target"})
			row["at"] = event["at"]
			row["provider"] = parts[1]
			row["action"] = parts[2]
			rows = append(rows, row)
		}
	}
	return rows
}
