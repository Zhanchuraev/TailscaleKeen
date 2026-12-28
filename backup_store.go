package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"slices"
	"time"
)

// Portable backups hold only transferable Tailscale preferences. API tokens,
// device identity, ACLs and host-specific policy state stay on the original node.
const (
	storeMax         = 2 << 20
	storeInvalid     = "Проверьте параметры хранилища и пароль архива (от 12 символов)."
	storeUnreadable  = "Не удалось проверить копию. Проверьте пароль и целостность файла."
	storeUnavailable = "Хранилище недоступно. Проверьте путь, права и свободное место."
)

var storeName = regexp.MustCompile(`^tsk-[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}-[a-f0-9]{24}\.tskb$`)

type backupStorage interface {
	list() ([]string, error)
	put(string, []byte) error
	get(string) ([]byte, error)
	close()
}

func storeCipher(password string, salt []byte) (cipher.AEAD, error) {
	if len([]rune(password)) < 12 || len(password) > 512 || len(salt) != 16 {
		return nil, E(storeInvalid)
	}
	key, e := pbkdf2.Key(sha256.New, password, salt, 600000, 32)
	if e != nil {
		return nil, E(storeInvalid)
	}
	defer clear(key)
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, E(storeInvalid)
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func storeSeal(password, name string, item M) ([]byte, error) {
	raw, e := json.Marshal(item)
	if e != nil || len(raw) > storeMax-64 || !storeName.MatchString(name) {
		return nil, E(storeInvalid)
	}
	defer clear(raw)
	header := make([]byte, 20)
	copy(header, "TSK1")
	rand.Read(header[4:])
	a, e := storeCipher(password, header[4:])
	if e != nil {
		return nil, e
	}
	return a.Seal(header, nil, raw, []byte(name)), nil
}

// A peer exports private routes only. Even an empty list is partial.
// Older panels replace all routes on import and only accept schema 1.
// Keep the envelope unchanged, but make those readers reject partial lists.
func storeItem(settings M, created int64, remote bool) M {
	item := M{"schema": 1, "created_at": created, "settings": settings}
	if remote {
		item["remote"] = true
		if _, ok := settings["routes"]; ok {
			item["schema"] = 2
		}
	}
	return item
}

func storeSchemaValid(item M) bool {
	if v, present := item["remote"]; present && v != true {
		return false
	}
	routes, present := gm(item, "settings")["routes"]
	if !gb(item, "remote") || !present {
		return item["schema"] == float64(1)
	}
	list, ok := netStrings(routes)
	if item["schema"] != float64(2) || !ok || len(list) > fleetNetLimit {
		return false
	}
	for _, route := range list {
		if !fleetNetPrivate(route) {
			return false
		}
	}
	return true
}

func storeOpen(password, name string, buf []byte) (M, error) {
	bad := E(storeUnreadable, 422)
	if !storeName.MatchString(name) || len(buf) < 48 || len(buf) > storeMax || string(buf[:4]) != "TSK1" {
		return nil, bad
	}
	a, e := storeCipher(password, buf[4:20])
	if e != nil {
		return nil, e
	}
	raw, e := a.Open(nil, nil, buf[20:], []byte(name))
	if e != nil {
		return nil, bad
	}
	defer clear(raw)
	var item M
	if json.Unmarshal(raw, &item) != nil || !storeSchemaValid(item) || !backupSettingsValid(gm(item, "settings")) {
		return nil, bad
	}
	for k := range gm(item, "settings") {
		switch k {
		case "accept_dns", "accept_routes", "shields_up", "ssh", "webclient", "snat", "stateful", "netfilter", "routes", "hostname":
		default:
			return nil, bad
		}
	}
	return item, nil
}

func (s *Service) storeSource(ctx context.Context, p M) (M, string, error) {
	if id := gs(p, "backup"); id != "" {
		rec, e := s.getBackup(id)
		if e != nil {
			return nil, "", e
		}
		return gm(rec, "settings"), id, nil
	}
	if id := gs(p, "source"); id != "" {
		v, e := s.fleetControlView(context.WithValue(ctx, storeSourceKey{}, true), M{"source": id, "realm": gs(p, "realm")})
		if e != nil {
			return nil, "", e
		}
		settings, err := remoteStoreSettings(v)
		return settings, id, err
	}
	snap, e := s.ts.snapshot(true)
	if e != nil {
		return nil, "", e
	}
	var settings M
	// Match the native backup JSON representation, including []any for routes.
	if json.Unmarshal(jsonBytes(backupPreferences(snap)), &settings) != nil {
		return nil, "", E(storeInvalid)
	}
	return settings, idOf(gm(snap, "self")), nil
}

func storeCompare(left, right M) []M {
	keys := M{}
	for k := range left {
		keys[k] = true
	}
	for k := range right {
		keys[k] = true
	}
	var rows = []M{}
	for _, k := range sortedKeys(keys) {
		a, b := left[k], right[k]
		if k == "routes" {
			aa, bb := strList(a), strList(b)
			slices.Sort(aa)
			slices.Sort(bb)
			if a != nil && b != nil && slices.Equal(aa, bb) {
				continue
			}
		}
		if !netEqual(a, b) {
			rows = append(rows, M{"name": k, "before": a, "after": b})
		}
	}
	return rows
}

func (s *Service) backupStore(ctx context.Context, p M) (M, error) {
	if !s.backupStoreMu.TryLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.backupStoreMu.Unlock()
	op := gs(p, "op")
	if op == "options" {
		volumes, e := usbDisks()
		if e != nil {
			return nil, e
		}
		return M{"volumes": volumes}, nil
	}
	if op == "local-diff" {
		one, e := s.getBackup(gs(p, "first"))
		if e != nil {
			return nil, e
		}
		two, e := s.getBackup(gs(p, "second"))
		if e != nil {
			return nil, e
		}
		return M{"changes": storeCompare(gm(one, "settings"), gm(two, "settings"))}, nil
	}
	password := gs(p, "passphrase")
	if op != "list" && (len(password) > 512 || len([]rune(password)) < 12) {
		return nil, E(storeInvalid)
	}
	ctx, cancel := context.WithTimeout(ctx, 42*time.Second)
	defer cancel()
	var storage backupStorage
	var err error
	switch gs(p, "kind") {
	case "usb":
		disks, e := usbDisks()
		if e != nil {
			return nil, e
		}
		disk, e := usbFind(disks, gs(p, "volume"))
		if e != nil {
			return nil, e
		}
		storage, err = openBackupUSB(disk, op == "save")
	case "dav":
		storage, err = openBackupDAV(ctx, p, net.DefaultResolver.LookupNetIP)
	default:
		return nil, E(storeInvalid)
	}
	if err != nil {
		return nil, err
	}
	defer storage.close()
	return s.storeOperation(ctx, storage, p)
}

func (s *Service) storeOperation(ctx context.Context, storage backupStorage, p M) (M, error) {
	op, pass := gs(p, "op"), gs(p, "passphrase")
	read := func(name, password string) (M, error) {
		if !storeName.MatchString(name) {
			return nil, E(storeInvalid)
		}
		buf, e := storage.get(name)
		if e != nil {
			return nil, e
		}
		return storeOpen(password, name, buf)
	}
	switch op {
	case "list":
		files, e := storage.list()
		if e != nil {
			return nil, e
		}
		slices.Sort(files)
		slices.Reverse(files)
		return M{"files": slices.Compact(files)}, nil
	case "save":
		if gs(p, "source") != "" && gs(p, "backup") != "" {
			return nil, E(storeInvalid)
		}
		settings, source, e := s.storeSource(ctx, p)
		if e != nil {
			return nil, e
		}
		now := time.Now().UTC()
		id := policyRevision(M{"source": source})[:12]
		name := fmt.Sprintf("tsk-%s-%s-%s.tskb", now.Format("20060102T150405Z"), id, randHex(12))
		item := storeItem(settings, now.Unix(), gs(p, "source") != "")
		if !backupSettingsValid(settings) {
			return nil, E(storeInvalid)
		}
		buf, e := storeSeal(pass, name, item)
		if e != nil {
			return nil, e
		}
		if e = storage.put(name, buf); e != nil {
			return nil, e
		}
		after, e := storage.get(name)
		if e != nil || !bytes.Equal(buf, after) {
			return nil, E(storeUnreadable, 502)
		}
		if _, e = storeOpen(pass, name, after); e != nil {
			return nil, e
		}
		return M{"verified": true, "file": name, "fields": sortedKeys(settings)}, nil
	case "verify", "compare", "import", "transfer", "prepare":
		item, e := read(gs(p, "file"), pass)
		if e != nil {
			return nil, e
		}
		if op == "transfer" || op == "prepare" {
			return s.storeTransfer(ctx, p, item)
		}
		if op == "import" {
			if p["confirmed"] != true {
				return nil, E(storeInvalid)
			}
			// A partial list from a remote node must not replace routes
			// already advertised by this device. Use the merge preview.
			if gb(item, "remote") && gm(item, "settings")["routes"] != nil {
				return nil, E(storeMergeRequired)
			}
			rec, e := s.importBackup(item)
			if e != nil {
				return nil, e
			}
			return M{"verified": true, "backup": rec["id"]}, nil
		}
		var before M
		if op == "compare" {
			otherPass := gs(p, "other_passphrase")
			if otherPass == "" {
				otherPass = pass
			}
			b, e := read(gs(p, "other"), otherPass)
			if e != nil {
				return nil, e
			}
			before = gm(b, "settings")
		} else {
			before, _, e = s.storeSource(ctx, M{})
			if e != nil {
				return nil, e
			}
			for k := range before {
				if _, ok := gm(item, "settings")[k]; !ok {
					delete(before, k)
				}
			}
		}
		return M{"verified": true, "changes": storeCompare(before, gm(item, "settings")), "fields": sortedKeys(gm(item, "settings")), "remote": gb(item, "remote")}, nil
	}
	return nil, E(storeInvalid)
}
