package main

import (
	"context"
	"net"
	"regexp"
	"strings"
	"time"
)

var copyUserPattern = regexp.MustCompile("^[A-Za-z0-9._-]{1,32}$")
var oldCopyPattern = regexp.MustCompile("^[a-f0-9]{64}$")

func (r usbCopyReceipt) interval() int64 {
	switch r.Minutes {
	case 15, 30, 60, 360, 720, 1440:
		return int64(r.Minutes) * 60
	}
	return 3600
}

type cloudReceipt struct {
	OK                        bool
	TrashUntil, PreviousBytes int64
	Keep                      bool
	Previous                  string
	Users                     []struct {
		Name  string `json:"name"`
		Limit int64  `json:"limit"`
		Used  int64  `json:"used"`
	}
}

func (s *Service) cloudSettings(ctx context.Context, file string, rows []usbCopyReceipt, p M) (M, error) {
	invalid, failed := E(fleetNetInvalid), E(storeUnavailable, 502)
	var r *usbCopyReceipt
	for i := range rows {
		if rows[i].ID == p["id"] && rows[i].Verified && !rows[i].Pending {
			r = &rows[i]
		}
	}
	if r == nil || p["confirm"] != true {
		return nil, invalid
	}
	if p["action"] == "schedule" {
		n, ok := nativeInteger(p["minutes"], 15, 1440)
		if r.CloudPending || !ok || len(p) != 4 || !r.Folder || r.Sync == "" || r.Next <= 0 || r.TrashUntil != 0 || (usbCopyReceipt{Minutes: n}).interval() != int64(n)*60 {
			return nil, invalid
		}
		r.Minutes = n
		r.Next = time.Now().Unix() + r.interval()
		if writeJSON(file, rows) != nil {
			return nil, failed
		}
		return M{"ok": true, "next": r.Next}, nil
	}
	op, secret := gs(p, "op"), gs(p, "password")
	if len(secret) < 32 || len(secret) > 128 {
		return nil, invalid
	}
	count := 5
	body := M{"op": op}
	access := ""
	switch op {
	case "status":
		body = nil
	case "trash", "restore":
	case "keep", "forget", "rollback":
		if !r.Folder || r.Catalog {
			return nil, invalid
		}
		if op == "rollback" {
			if !oldCopyPattern.MatchString(gs(p, "previous")) {
				return nil, invalid
			}
			count++
			body["previous"] = p["previous"]
		}
	case "add", "limit", "remove":
		name := gs(p, "name")
		if !copyUserPattern.MatchString(name) || strings.EqualFold(name, "file") {
			return nil, invalid
		}
		count++
		body["name"] = name
		if op != "remove" {
			n, ok := nativeInteger(p["mib"], 1, 1<<30)
			if !ok {
				return nil, invalid
			}
			count++
			body["limit"] = int64(n) << 20
		}
		if op == "add" {
			access = randHex(24)
			body["key"] = replicaHash(access)
		}
	default:
		return nil, invalid
	}
	if len(p) != count || r.CloudPending && op != "status" {
		return nil, invalid
	}
	c, e := adminClient(ctx, r.Base, net.DefaultResolver.LookupNetIP)
	if e != nil {
		return nil, failed
	}
	defer c.CloseIdleConnections()
	replicaLongClient(c)
	// Preserve the revocation handle and suspend background work if a
	// successful remote change loses its reply, including restore near expiry.
	if op == "restore" || op == "trash" || op == "rollback" {
		r.CloudPending = true
		if op == "rollback" && r.Next != 0 {
			r.Sync, r.Next, r.State = "", 0, "stopped"
		}
		if writeJSON(file, rows) != nil {
			return nil, failed
		}
	}
	var reply cloudReceipt
	if !replicaCommand(ctx, c, *r, secret, "cloud", "", "", body, &reply) || !reply.OK || reply.TrashUntil < 0 || len(reply.Users) > 16 || reply.Previous != "" && !oldCopyPattern.MatchString(reply.Previous) {
		return nil, failed
	}
	for _, u := range reply.Users {
		if !copyUserPattern.MatchString(u.Name) || u.Limit < 1 || u.Used < 0 {
			return nil, failed
		}
	}
	changed := r.CloudPending || r.TrashUntil != reply.TrashUntil
	r.CloudPending = false
	r.TrashUntil = reply.TrashUntil
	if (r.TrashUntil != 0 || op == "rollback") && r.Next != 0 {
		r.Sync, r.Next, r.State = "", 0, "stopped"
		changed = true
	}
	if changed && writeJSON(file, rows) != nil {
		return nil, failed
	}
	if access != "" {
		url := r.Base + "/tsk-download/" + r.ID
		if r.Folder || r.Catalog {
			url += "?browse=1"
		}
		return M{"url": url, "login": body["name"], "password": access, "until": r.Until}, nil
	}
	return M{"ok": true, "trashUntil": r.TrashUntil, "previous": reply.Previous, "previousBytes": reply.PreviousBytes, "keep": reply.Keep, "users": reply.Users}, nil
}
