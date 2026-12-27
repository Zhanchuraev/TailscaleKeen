package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// A schedule belongs to this router and one logged-in Tailscale profile.
// Its receipts, not directory contents or matching filenames, define the
// complete set of objects that this schedule may prune.
type storeReceipt struct {
	File string
	SHA  string
	At   int64
}

type storeSchedule struct {
	URL, User, Password, Passphrase string
	Realm                           string
	UTC                             string
	Days                            int
	Attempt, Verified               int64
	Issue                           string
	Receipts                        []storeReceipt
}

const storeScheduleFile = "backup-schedule.private.json"
const storeChanged = "Состояние изменилось. Обновите расписание."
const storeScheduleBad = "Не удалось прочитать или сохранить расписание копий."
const storeScheduledMax = 192

var storeScope = []byte("TailscaleKeen/WebDAV-schedule/v1")
var storeTime = regexp.MustCompile("^([01][0-9]|2[0-3]):[0-5][0-9]$")
var strongStoreTag = regexp.MustCompile("^\"[!#-~]{1,256}\"$")

func (s *Service) storeSchedulePath() string { return filepath.Join(s.state, storeScheduleFile) }

func (s *Service) loadStoreSchedule() (*storeSchedule, string, error) {
	path := s.storeSchedulePath()
	st, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return nil, "off", nil
	}
	bad := E(storeScheduleBad, 409)
	if e != nil || st.Mode().Perm()&0077 != 0 || !st.Mode().IsRegular() {
		return nil, "unreadable", bad
	}
	const limit = 80 << 10
	buf, e := readInitFile(path, limit)
	if e != nil || len(buf) > limit {
		return nil, "unreadable", bad
	}
	rev := fmt.Sprintf("%x", sha256.Sum256(buf))
	var sealed []byte
	if json.Unmarshal(buf, &sealed) != nil {
		return nil, rev, bad
	}
	key, e := adminCipher(s.state, false)
	if e != nil {
		return nil, rev, bad
	}
	raw, e := key.Open(nil, nil, sealed, storeScope)
	if e != nil {
		return nil, rev, bad
	}
	defer clear(raw)
	var cfg storeSchedule
	if json.Unmarshal(raw, &cfg) != nil || len(cfg.Realm) != 64 || !storeTime.MatchString(cfg.UTC) || cfg.Days < 1 || cfg.Days > 90 || len(cfg.Receipts) > storeScheduledMax {
		return nil, rev, bad
	}
	for _, row := range cfg.Receipts {
		if !storeName.MatchString(row.File) || !strings.Contains(row.File, "-"+cfg.Realm[:12]+"-") || len(row.SHA) != 64 || row.At <= 0 {
			return nil, rev, bad
		}
	}
	return &cfg, rev, nil
}

func (s *Service) saveStoreSchedule(cfg *storeSchedule) error {
	bad := E(storeScheduleBad, 500)
	key, e := adminCipher(s.state, true)
	if e != nil {
		return bad
	}
	raw, e := json.Marshal(cfg)
	if e != nil {
		return bad
	}
	defer clear(raw)
	if writeJSON(s.storeSchedulePath(), key.Seal(nil, nil, raw, storeScope)) != nil {
		return bad
	}
	return nil
}

func (c *storeSchedule) next() int64 {
	point := time.Unix(c.Attempt, 0).UTC()
	t, _ := time.Parse("15:04", c.UTC)
	slot := time.Date(point.Year(), point.Month(), point.Day(), t.Hour(), t.Minute(), 0, 0, time.UTC)
	if !slot.After(point) {
		slot = slot.Add(24 * time.Hour)
	}
	return slot.Unix()
}

func storeScheduleStatus(c *storeSchedule, rev, realm string, broken bool) M {
	m := M{"enabled": c != nil, "revision": rev, "realm": realm, "broken": broken}
	if c != nil {
		m["utc"], m["days"], m["last"], m["next"], m["verified"], m["issue"] = c.UTC, c.Days, c.Attempt, c.next(), c.Verified, c.Issue
		m["same_profile"] = c.Realm == realm
		if len(c.Receipts) > 0 {
			m["file"] = c.Receipts[len(c.Receipts)-1].File
		}
	}
	return m
}

// Never issue a bare DELETE. Re-read the recorded object, match its exact
// bytes and require the server to condition on the same strong entity tag.
func (v *backupDAV) prune(r storeReceipt) bool {
	if !storeName.MatchString(r.File) {
		return false
	}
	send := func(method, tag string) (*http.Response, error) {
		req, e := http.NewRequestWithContext(v.ctx, method, v.base+r.File, nil)
		if e != nil {
			return nil, e
		}
		req.SetBasicAuth(v.user, v.password)
		if tag != "" {
			req.Header.Set("If-Match", tag)
		}
		return v.client.Do(req)
	}
	resp, e := send("GET", "")
	if e != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return true
	}
	tag := resp.Header.Get("ETag")
	if resp.StatusCode != 200 || !strongStoreTag.MatchString(tag) {
		return false
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, storeMax+1))
	if e != nil || len(b) > storeMax || fmt.Sprintf("%x", sha256.Sum256(b)) != r.SHA {
		return false
	}
	gone, e := send("DELETE", tag)
	if e != nil {
		return false
	}
	defer gone.Body.Close()
	return gone.StatusCode == 204 || gone.StatusCode == 200 || gone.StatusCode == 404
}

// Verify decryption, parse with the same validator as local import, then
// prepare a dry-run against a replacement profile without applying a command.
func (c *storeSchedule) writeDAV(dav *backupDAV, snap M, now time.Time) string {
	if monitorRealm(snap) != c.Realm || len(c.Realm) != 64 {
		return "profile"
	}
	settings := backupPreferences(snap)
	name := fmt.Sprintf("tsk-%s-%s-%s.tskb", now.UTC().Format("20060102T150405Z"), c.Realm[:12], randHex(12))
	item := M{"schema": 1, "created_at": now.Unix(), "settings": settings}
	if len(c.Receipts) >= storeScheduledMax {
		return "full"
	}
	if _, e := dav.list(); e != nil {
		return "storage"
	}
	b, e := storeSeal(c.Passphrase, name, item)
	if e != nil {
		return "invalid"
	}
	if dav.put(name, b) != nil {
		return "storage"
	}
	buf, e := dav.get(name)
	if e != nil || !bytes.Equal(b, buf) {
		return "verify"
	}
	recovered, e := storeOpen(c.Passphrase, name, buf)
	if e != nil || !netEqual(item, recovered) {
		return "verify"
	}
	if _, _, e = setArgs(gm(recovered, "settings"), M{"prefs": M{}}); e != nil {
		return "verify"
	}
	c.Verified = now.Unix()
	c.Receipts = append(c.Receipts, storeReceipt{name, fmt.Sprintf("%x", sha256.Sum256(buf)), now.Unix()})
	// Bound the cleanup effort for short router maintenance windows. A failed
	// verification above always retains the last known good copy.
	cutoff := now.UTC().AddDate(0, 0, -c.Days).Unix()
	for n := 0; len(c.Receipts) > 1 && c.Receipts[0].At <= cutoff; n++ {
		if n >= 4 || !dav.prune(c.Receipts[0]) {
			return "cleanup"
		}
		c.Receipts = c.Receipts[1:]
	}
	return ""
}

func (c *storeSchedule) run(ctx context.Context, snap M, now time.Time) string {
	if !scheduleReady(snap) || monitorRealm(snap) != c.Realm {
		return "profile"
	}
	client, e := openBackupDAV(ctx, M{"url": c.URL, "user": c.User, "password": c.Password}, net.DefaultResolver.LookupNetIP)
	if e != nil {
		return "storage"
	}
	defer client.close()
	return c.writeDAV(client, snap, now)
}

func scheduleReady(snap M) bool {
	p := gm(snap, "prefs")
	routes, ok := p["AdvertiseRoutes"]
	if _, valid := netStrings(routes); !ok || routes != nil && !valid {
		return false
	}
	if !gb(snap, "online") || gs(snap, "backend_state") != "Running" || gs(p, "ControlURL") == "" || monitorRealm(snap) == "" || netfilterName(p["NetfilterMode"]) == "" {
		return false
	}
	for _, k := range []string{"CorpDNS", "RouteAll", "ShieldsUp", "RunSSH", "RunWebClient", "NoSNAT"} {
		if _, ok := p[k].(bool); !ok {
			return false
		}
	}
	var settings M
	return json.Unmarshal(jsonBytes(backupPreferences(snap)), &settings) == nil && backupSettingsValid(settings)
}

func (s *Service) backupSchedule(ctx context.Context, p M) (M, error) {
	switch gs(p, "op") {
	case "view", "save", "run", "stop":
		return s.checkStoreSchedule(ctx, p, time.Now().UTC())
	}
	return nil, E(storeInvalid)
}

func (s *Service) checkStoreSchedule(ctx context.Context, p M, now time.Time) (M, error) {
	if !s.backupStoreMu.TryLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.backupStoreMu.Unlock()
	c, rev, err := s.loadStoreSchedule()
	op := gs(p, "op")
	tick := op == "tick"
	if tick && (err != nil || c == nil || now.Unix() < c.next()) {
		return nil, nil
	}
	if op == "view" {
		snap, _ := s.ts.snapshot(false)
		return storeScheduleStatus(c, rev, monitorRealm(snap), err != nil), nil
	}
	if !tick && (p["confirmed"] != true || gs(p, "revision") != rev) {
		return nil, E(storeChanged, 409)
	}
	if op == "stop" {
		if st, e := os.Lstat(s.storeSchedulePath()); e == nil && !st.Mode().IsRegular() {
			return nil, E(storeScheduleBad, 409)
		}
		if e := os.Remove(s.storeSchedulePath()); e != nil && !os.IsNotExist(e) {
			return nil, E(storeScheduleBad, 500)
		}
		return storeScheduleStatus(nil, "off", gs(p, "realm"), false), nil
	}
	if err != nil {
		return nil, err
	}
	if !s.profileGate.TryRLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.profileGate.RUnlock()
	if s.fleetControlBusy() {
		return nil, E(fleetBusy, 409)
	}
	snap, e := s.ts.snapshot(true)
	realm := monitorRealm(snap)
	if e != nil || realm == "" || !tick && gs(p, "realm") != realm || c != nil && c.Realm != realm {
		return nil, E(storeChanged, 409)
	}
	if op == "save" {
		n := &storeSchedule{
			URL: strings.TrimSpace(gs(p, "url")), User: gs(p, "user"),
			Password: gs(p, "password"), Passphrase: gs(p, "passphrase"),
			Realm: realm, UTC: gs(p, "utc"), Days: netNumber(p["days"]),
		}
		if n.Days < 1 || n.Days > 90 || !storeTime.MatchString(n.UTC) || len([]rune(n.Passphrase)) < 12 || len(n.Passphrase) > 512 {
			return nil, E(storeInvalid)
		}
		if c != nil && c.URL == n.URL && c.User == n.User && c.Passphrase == n.Passphrase {
			n.Receipts = c.Receipts
		}
		c = n
	}
	if c == nil || !scheduleReady(snap) {
		return nil, E("Нет доступного профиля для копии.", 409)
	}
	if now.Unix() < c.Attempt+60 {
		return nil, E("Повторите через минуту.", 409)
	}
	c.Attempt = now.Unix()
	c.Issue = "interrupted"
	if op != "save" {
		// Persist the attempt before PUT to avoid replay after interrupted I/O.
		if err := s.saveStoreSchedule(c); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 42*time.Second)
	defer cancel()
	c.Issue = c.run(ctx, snap, now)
	s.event("backup_schedule", M{"verified": c.Verified == c.Attempt, "issue": c.Issue})
	if op == "save" && c.Verified != c.Attempt {
		return nil, E("Не удалось проверить первую копию. Расписание не изменено. Проверьте папку на VPS.", 502)
	}
	if err = s.saveStoreSchedule(c); err != nil {
		return nil, err
	}
	c, rev, err = s.loadStoreSchedule()
	if err != nil {
		return nil, err
	}
	return storeScheduleStatus(c, rev, realm, false), nil
}

func (s *Service) watchBackupSchedule(ctx context.Context) {
	timer := time.NewTicker(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case t := <-timer.C:
			if _, err := os.Lstat(s.storeSchedulePath()); err == nil {
				_, _ = s.checkStoreSchedule(ctx, M{"op": "tick"}, t.UTC())
			}
		}
	}
}
