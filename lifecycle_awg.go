package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	awgUnknown       = "unverified"
	awgChannelError  = "Не удалось подтвердить установленную сборку Tailscale-AWG. Замена клиента заблокирована."
	awgUpdateChanged = "Выпуск Tailscale-AWG изменился или не проверен. Повторите проверку обновлений."
	awgUpdateWarning = "Будет обновлён неофициальный клиент Tailscale-AWG от LiuTangLei. Панель проверит SHA-256 обоих файлов и сохранит текущий транспорт и профиль. Туннель временно прервётся."
)

var awgIdentity struct {
	sync.Mutex
	path  string
	files clientFileState
	extra awgBuild
	tag   string
}

// The receipt is written only after verification and a successful restart.
// It extends identification across panel restarts, never the download catalog.
func (s *Service) awgReceipt() (awgBuild, bool) {
	var r struct {
		Channel string
		Version string
		Build   awgBuild `json:"verified_build"`
		CLI     string   `json:"cli_sha256"`
		Daemon  string   `json:"daemon_sha256"`
	}
	raw, err := os.ReadFile(filepath.Join(s.state, "client-update", "receipt.json"))
	if err != nil || json.Unmarshal(raw, &r) != nil || r.Channel != "awg" {
		return awgBuild{}, false
	}
	b := r.Build
	if b.Tag != r.Version || !b.valid() || b.Files[0].sum != r.CLI || b.Files[1].sum != r.Daemon {
		return awgBuild{}, true
	}
	return b, true
}

func (s *Service) awgVersion(tag string) string {
	if v := awgRunningVersions[tag]; v != "" {
		return v
	}
	if b, ok := s.awgReceipt(); ok && b.Tag == tag {
		return b.Long
	}
	return ""
}

func awgBinaryTag(bin string, extra awgBuild) string {
	files := installedClientFiles(bin)
	awgIdentity.Lock()
	defer awgIdentity.Unlock()
	if awgIdentity.path == bin && awgIdentity.files == files && awgIdentity.extra == extra {
		return awgIdentity.tag
	}
	tag := ""
	pairs := awgKnownPairs
	if extra.Tag != "" && extra.valid() {
		pairs = make(map[string]awgPair, len(awgKnownPairs)+1)
		for k, v := range awgKnownPairs {
			pairs[k] = v
		}
		pairs[extra.Tag] = extra.Files
	}
	for candidate, pair := range pairs {
		if files[0].size != pair[0].size && files[1].size != pair[1].size {
			continue
		}
		// A partial replacement or a bad checksum must not opt into stable.
		tag = awgUnknown
		if files[0].size != pair[0].size || files[1].size != pair[1].size {
			continue
		}
		valid := true
		for _, b := range pair {
			v, err := digestFile(filepath.Join(filepath.Dir(bin), b.name))
			if err != nil || v != b.sum {
				valid = false
				break
			}
		}
		if valid {
			tag = candidate
			break
		}
	}
	awgIdentity.path, awgIdentity.files, awgIdentity.tag, awgIdentity.extra = bin, files, tag, extra
	return tag
}

// Receipts and a fork-specific prefs field can veto a stock install but never
// prove an AWG revision. Only a complete, matching binary pair can do that.
func currentAWG(s *Service) string {
	if s == nil || s.ts == nil || s.ts.bin == "" {
		return ""
	}
	receipt, wasAWG := s.awgReceipt()
	if tag := awgBinaryTag(s.ts.bin, receipt); tag != "" {
		return tag
	}
	if wasAWG {
		return awgUnknown
	}
	s.ts.mu.Lock()
	defer s.ts.mu.Unlock()
	if gb(s.ts.cache, "awg_capable") {
		return awgUnknown
	}
	for _, version := range awgRunningVersions {
		if gs(s.ts.cache, "version") == version {
			return awgUnknown
		}
	}
	return ""
}

// The installer can run without a dashboard snapshot, e.g. after the daemon
// was stopped. An independently installed fork may have no panel receipt.
func awgCLIHint(bin string) bool {
	r, err := run([]string{bin, "awg", "--help"}, 4*time.Second, false, "")
	return err == nil && strings.Contains(r.Stdout+r.Stderr, "tailscale awg [subcommand]")
}

func awgClientInstalled(s *Service) bool {
	tag := currentAWG(s)
	return tag != "" && tag != awgUnknown
}

func (s *Service) awgReleaseInfo(current string) (M, error) {
	if s.awgVersion(current) == "" {
		return nil, E(awgChannelError, 409)
	}
	release, err := latestAWGBuild()
	if err != nil {
		return nil, err
	}
	if release.Tag == current {
		if recorded, ok := s.awgReceipt(); ok && recorded.Tag == current && recorded != release {
			return nil, E(awgUpdateChanged, 409)
		}
	} else if !awgNewer(release.Tag, current) {
		return nil, E(awgUpdateChanged, 409)
	}
	return M{"current": current, "latest": release.Tag, "available": release.Tag != current, "blocked": false,
		"channel": "awg", "source": awgAPI, "checked_at": time.Now().Unix()}, nil
}

// Bind the confirmation to all executable bytes, not just a reusable tag.
// Never accept a binary, URL or checksum supplied by the browser.
func (b awgBuild) pin(record M) {
	record["awg_target"] = b.Tag
	record["awg_revision_id"] = policyRevision(M{"build": b})
}
func (b awgBuild) matches(record M) bool {
	return b.valid() && b.Tag == gs(record, "awg_target") && gs(record, "awg_revision_id") == policyRevision(M{"build": b})
}

const (
	awgLockWarning     = "Понижение версии запрещено. Tailnet Lock включён или его состояние не подтверждено."
	awgAckRequired     = "Подтвердите переход на более старую версию Tailscale."
	awgRollbackWarning = "Сторонняя сборка основана на более старой версии Tailscale. Новые исправления могут отсутствовать. Туннель временно прервётся."
)

// False must be explicit. A missing field, a failed command or an unknown
// reply cannot grant permission to move back to an older client.
func lockDisabled(raw string) bool {
	var state struct{ Enabled *bool }
	return json.Unmarshal([]byte(raw), &state) == nil && state.Enabled != nil && !*state.Enabled
}

func (s *Service) tailnetLockOff() bool {
	r, e := s.ts.run(4*time.Second, true, "lock", "status", "--json")
	return e == nil && r != nil && r.Code == 0 && lockDisabled(r.Stdout)
}

func awgTransition(running, cli, daemon, base string, checkLock func() bool) (string, error) {
	if !releaseVersionRE.MatchString(base) || !releaseVersionRE.MatchString(running) || running != cli || cli != daemon {
		return "", E("Невозможно подтвердить совместимость версии клиента без понижения", 409)
	}
	if !newer(running, base) {
		return "", nil
	}
	if !checkLock() {
		return "", E(awgLockWarning, 409)
	}
	return running, nil
}

func (s *Service) awgInstallFrom(before M, build awgBuild) (string, error) {
	if s.ts.bin != "/opt/bin/tailscale" || currentAWG(s) != "" {
		return "", E(awgChannelError, 409)
	}
	if gs(before, "backend_state") != "Running" || !gb(before, "online") || idOf(gm(before, "self")) == "" {
		return "", E("Подключите роутер к Tailscale перед заменой клиента", 409)
	}
	return awgTransition(versionOf(gs(before, "version")), installedBinaryVersion(s.ts.bin, "version"), installedBinaryVersion(filepath.Join(filepath.Dir(s.ts.bin), "tailscaled"), "--version"), build.Base, s.tailnetLockOff)
}

func checkAWGAck(from, target string, params M) error {
	if from == "" && len(params) == 0 {
		return nil
	}
	if from == "" || len(params) != 2 || gs(params, "downgrade_from") != from || gs(params, "downgrade_to") != target {
		return E(awgAckRequired, 409)
	}
	return nil
}

func (s *Service) recheckAWGInstall(rec M, build awgBuild) error {
	snap, e := s.ts.snapshot(true)
	if e != nil {
		return E(awgUnavailable, 503)
	}
	if idOf(gm(snap, "self")) != gs(rec, "awg_node") || gs(snap, "version") != gs(rec, "awg_base") || policyRevision(gm(snap, "prefs")) != gs(rec, "prefs_revision") {
		return E(awgChanged, 409)
	}
	from, e := s.awgInstallFrom(snap, build)
	if e != nil {
		return e
	}
	return checkAWGAck(from, build.Tag, gm(rec, "params"))
}

func stageAWGClient(build awgBuild, dir string, fetch func(string, string, string, int64) error) error {
	if !build.valid() {
		return E(awgUpdateChanged, 409)
	}
	for _, b := range build.Files {
		target := filepath.Join(dir, b.name)
		if err := fetch(build.downloadURL(b.name), target, b.sum, b.size); err != nil {
			return err
		}
		if info, err := os.Lstat(target); err != nil || !info.Mode().IsRegular() || info.Size() != b.size {
			return E("Некорректный файл клиента AWG")
		}
		if err := os.Chmod(target, 0700); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) planAWGUpdate(snap, record, preview M) error {
	current := currentAWG(s)
	if target := s.awgVersion(current); target == "" || gs(snap, "version") != target {
		return E(awgChannelError, 409)
	}
	build, err := latestAWGBuild()
	if err != nil {
		return err
	}
	if !awgNewer(build.Tag, current) {
		return E(awgUpdateChanged, 409)
	}
	state, err := s.readAWG()
	if err != nil {
		return err
	}
	if !state.editable || state.pending {
		return E(awgExternal, 409)
	}
	if state.node == "" || state.node != idOf(gm(snap, "self")) || !gb(snap, "online") || gs(snap, "backend_state") != "Running" {
		return E("Сначала подключите роутер к сети Tailscale", 409)
	}
	record["awg_current"] = current
	build.pin(record)
	record["awg_revision"], record["awg_node"] = policyRevision(state.profile), state.node
	preview["changes"] = []M{{"name": "Tailscale-AWG", "before": current, "after": build.Tag}}
	preview["message"] = awgUpdateWarning
	return nil
}

func sameAWGState(state awgState, plan M) bool {
	return state.editable && !state.pending && state.node != "" && state.node == gs(plan, "awg_node") && policyRevision(state.profile) == gs(plan, "awg_revision")
}

// Reserve both pairs without relying on prompt release of unlinked inodes.
// Include the state files and a margin for metadata, journal and rounding.
func awgSwapSpaceMiB(build awgBuild, old clientFileState, saved []savedFile) uint64 {
	var total uint64
	for i, f := range build.Files {
		total += uint64(f.size) + uint64(old[i].size)
	}
	for _, item := range saved {
		total += uint64(len(item.data))
	}
	return 8 + ((total + (1 << 20) - 1) >> 20)
}
