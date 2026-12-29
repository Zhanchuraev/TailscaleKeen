package main

import (
	"cmp"
	"context"
	"math"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Reuse the minute worker and the ordinary read slot. No per-device CLI
// calls, policy queries, pings or work on behalf of an open browser tab.
func monitorHotspot(parent context.Context) ([]routerClient, bool) {
	select {
	case routerReads <- struct{}{}:
		defer func() { <-routerReads }()
	default:
		return nil, false
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ndmc", "-c", "show ip hotspot")
	cmd.WaitDelay = 200 * time.Millisecond
	var out hotspotOutput
	cmd.Stdout = &out
	if cmd.Run() != nil {
		return nil, false
	}
	rows, err := parseRouterClients(out.text.String())
	return rows, err == nil
}

const monitoredDevices = 1024

type deviceLabel struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Source  string `json:"source"`
	Address string `json:"address"`
	Online  bool   `json:"online"`
}

type deviceLedger struct {
	data           map[string]*deviceSeries
	labels         []deviceLabel
	lanOK, limited bool
	stamp, saved   int64
}

func deviceCounter(v any) (uint64, bool) {
	n, ok := v.(float64) // status --json decoded into M
	if !ok || n < 0 || n > 1<<53-1 || n != math.Trunc(n) {
		return 0, false
	}
	return uint64(n), true
}

func deviceSampleID(realm, source, identity string) string {
	return policyRevision(M{"realm": realm, "source": source, "identity": identity})
}

func (d *deviceLedger) sample(now int64, realm string, snap M, lan []routerClient, lanOK bool) {
	if now <= d.stamp {
		*d = deviceLedger{}
	}
	d.stamp, d.lanOK, d.limited = now, lanOK, false
	if d.data == nil {
		d.data = make(map[string]*deviceSeries)
	}
	current := make(map[string]bool)
	d.labels = nil
	// Only currently listed devices get labels. Keep the bounded anonymous
	// totals across transient omissions, especially sleeping LAN devices.
	type observation struct {
		label  deviceLabel
		rx, tx uint64
		valid  bool
	}
	observations := make([]observation, 0, min(len(peersOf(snap))+len(lan), monitoredDevices))
	collect := func(source, identity, name, addr string, online, valid bool, rx, tx uint64) {
		if len(observations) >= monitoredDevices {
			d.limited = true
			return
		}
		id := deviceSampleID(realm, source, identity)
		if current[id] {
			return
		}
		current[id] = true
		observations = append(observations, observation{deviceLabel{id, name, source, addr, online}, rx, tx, valid})
	}
	up := gb(snap, "online") && gs(snap, "backend_state") == "Running"
	for _, p := range peersOf(snap) {
		id := idOf(p)
		online, known := p["Online"].(bool)
		if !lanPeerID.MatchString(id) || !known {
			continue
		}
		rx, vr := deviceCounter(p["RxBytes"])
		tx, vt := deviceCounter(p["TxBytes"])
		ip := ""
		if ips := strList(p["TailscaleIPs"]); len(ips) > 0 {
			ip = ips[0]
		}
		collect("tailscale", id, monitorEventName(p), ip, online, vr && vt, rx, tx)
	}
	for _, c := range lan {
		var rx, tx uint64
		valid := c.RXBytes != nil && c.TXBytes != nil
		if valid {
			rx, tx = *c.RXBytes, *c.TXBytes
		}
		collect("lan", c.MAC, c.Name, cmp.Or(c.IP, c.MAC), c.Online, valid, rx, tx)
	}
	missing := 0
	for id := range current {
		if d.data[id] == nil {
			missing++
		}
	}
	for id, series := range d.data {
		if !current[id] && (len(d.data)+missing > monitoredDevices || series.last > 0 && now-series.last > 30*86400) {
			delete(d.data, id)
		}
	}
	for _, o := range observations {
		label := o.label
		s := d.data[label.ID]
		if s == nil {
			if len(d.data) == monitoredDevices {
				d.limited = true
				continue
			}
			s = &deviceSeries{}
			d.data[label.ID] = s
		}
		d.labels = append(d.labels, label)
		if label.Source == "lan" || up {
			s.observe(now, label.Online, o.valid, o.rx, o.tx)
		}
	}
	slices.SortFunc(d.labels, func(a, b deviceLabel) int {
		return cmp.Or(cmp.Compare(a.Source, b.Source), strings.Compare(a.Name, b.Name), strings.Compare(a.Address, b.Address), strings.Compare(a.ID, b.ID))
	})
}

func (s *Service) monitorDeviceView(device, period, epoch string) (M, error) {
	switch period {
	case "hour", "day", "week", "month":
	default:
		return nil, E("Неизвестный период истории")
	}
	if device != "" && !serviceScopeRE.MatchString(device) {
		return nil, E("Неверное устройство")
	}
	if !s.profileGate.TryRLock() {
		return nil, E("Дождитесь смены профиля", 409)
	}
	defer s.profileGate.RUnlock()
	snap, err := s.ts.snapshot(false)
	if err != nil {
		return nil, err
	}
	realm := monitorRealm(snap)
	if realm == "" || epoch != monitorEpoch(snap) {
		return nil, E("Сеть изменилась. Обновите список устройств.", 409)
	}
	m := &s.monitor
	m.historyMu.Lock()
	defer m.historyMu.Unlock()
	h := s.bindMonitor(realm)
	d := &h.devices
	now := time.Now().Unix()
	labels := slices.Clone(d.labels)
	v := M{"devices": labels, "period": period, "server_time": now, "epoch": epoch, "at": d.stamp, "lan_ok": d.lanOK, "limited": d.limited,
		"online": gb(snap, "online") && gs(snap, "backend_state") == "Running", "archived": h.archive.Enabled && h.archive.Devices, "archive_error": h.archive.fault}
	if device == "" && len(labels) > 0 {
		device = labels[0].ID
		for _, label := range labels {
			if label.Online {
				device = label.ID
				break
			}
		}
	}
	for _, label := range labels {
		if label.ID == device {
			v["selected"] = device
			v["window"] = d.data[device].window(now, period)
			break
		}
	}
	return v, nil
}
