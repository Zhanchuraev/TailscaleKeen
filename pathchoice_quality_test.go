package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestChoiceMonitoringOptIn(t *testing.T) {
	if m, ok := choiceMonitorRequest(M{}, true); !ok || m != (choiceMonitor{}) {
		t.Fatal("legacy behavior changed")
	}
	for _, v := range []any{nil, true, M{}, M{"quality": "true"}, M{"quality": true, "tcp": 0}, M{"quality": true, "tcp": 65536}, M{"quality": false, "tcp": 25.5}, M{"quality": true, "device": "lo"}} {
		if _, ok := choiceMonitorRequest(M{"monitor": v}, true); ok {
			t.Fatalf("accepted %v", v)
		}
	}
	if _, ok := choiceMonitorRequest(M{"monitor": M{"quality": true}}, false); ok {
		t.Fatal("quality requires two paths")
	}
	monitor, ok := choiceMonitorRequest(M{"monitor": M{"quality": true, "tcp": 443.0}}, true)
	if !ok || monitor.TCP != 443 || !monitor.Quality {
		t.Fatal(monitor)
	}
	const dst, key, mac = "10.44.0.0/24", "10.44.0.0/24|192.168.10.8|br0", "02:00:00:00:00:08"
	cfg := choiceState{Trial: &choiceTrial{Prefix: dst, Group: "Lab", Clients: map[string]string{key: mac}, Target: "10.44.0.4", Next: choicePreference{"ts", "zt0"}, Failover: true, Monitor: monitor}}
	if !cfg.validClients() || cfg.groups()[dst+"|Lab"].Monitor != monitor {
		t.Fatal("group dropped monitor")
	}
	cfg.Trial.Group = ""
	cfg.LAN = cfg.clients()
	cfg.Trial = nil
	b, e := json.Marshal(cfg)
	var loaded choiceState
	if e != nil || json.Unmarshal(b, &loaded) != nil || !loaded.validClients() || loaded.LAN[key].Monitor != monitor {
		t.Fatal("policy failed to reload", string(b))
	}
	c := loaded.LAN[key]
	c.Failover = false
	loaded.LAN[key] = c
	if loaded.validClients() {
		t.Fatal("invalid automatic policy loaded")
	}
}

func TestChoiceQualityGuardrails(t *testing.T) {
	for _, m := range []string{"ts", "zt"} {
		paths := choicePaths{"opkgtun0", "zt0"}
		backup := choiceAlternate(m)
		k := choiceProbe{mode: m, monitor: choiceMonitor{Quality: true}}
		var h choiceHealth
		now := time.Now()
		step := func(a, b int, want, current string) {
			t.Helper()
			now = now.Add(30 * time.Second)
			h.record(k, a, b, now)
			if got := h.pick(k, current, paths); got != want {
				t.Fatalf("expected %s, have %s (%+v)", want, got, h)
			}
		}
		for i := 0; i < 4; i++ {
			step(31, 17, m, m)
			step(200, 175, m, m)
		}
		step(120, 50, m, m)
		step(110, 50, m, m)
		now = now.Add(2 * time.Minute)
		step(104, 50, m, m)
		step(103, 50, m, m)
		step(100, 50, backup, m)
		h.holdUntil = now.Add(2 * time.Minute)
		for i := 0; i < 3; i++ {
			step(30, 120, backup, backup)
		}
		step(30, 120, m, backup)
		h.holdUntil = now.Add(2 * time.Minute)
		step(0, 20, m, m)
		step(0, 20, backup, m)
		step(0, 0, backup, backup)
		step(0, 0, backup, backup)
		step(55, 0, m, backup)
		step(0, 0, "", "")
		k.monitor.Quality = false
		for i := 0; i < 4; i++ {
			step(150, 10, m, m)
		}
	}
}

func TestPathCompareThresholds(t *testing.T) {
	for _, input := range []M{{"quality": true, "gap_ms": 14}, {"quality": true, "gap_ms": 1001}, {"quality": true, "gain_percent": 19}, {"quality": false, "gap_ms": 32}, {"quality": true, "gain_percent": 91}, {"quality": true, "gap_ms": 34.5}} {
		if _, ok := choiceMonitorRequest(M{"monitor": input}, true); ok {
			t.Fatal(input)
		}
	}
	m, ok := choiceMonitorRequest(M{"monitor": M{"quality": true, "gap_ms": 40, "gain_percent": 35, "tcp": 443}}, true)
	if !ok || m.GapMS != 40 || m.GainPercent != 35 || m.TCP != 443 || m.faster(100, 61) || m.faster(200, 131) || !m.faster(200, 130) {
		t.Fatal(m)
	}
	for _, mode := range []string{"ts", "zt"} {
		paths := choicePaths{"opkgtun0", "zt0"}
		k := choiceProbe{mode: mode, monitor: m}
		h := choiceHealth{}
		for i := range 6 {
			h.record(k, 100, 61, time.Now())
			if h.pick(k, mode, paths) != mode {
				t.Fatal(i)
			}
		}
		for i := range 3 {
			h.record(k, 200, 130, time.Now())
			if (h.pick(k, mode, paths) == mode) != (i < 2) {
				t.Fatal(i)
			}
		}
		h.holdUntil = time.Now().Add(time.Minute)
		h.record(k, 0, 180, time.Now())
		h.record(k, 0, 180, time.Now())
		if h.pick(k, mode, paths) != choiceAlternate(mode) {
			t.Fatal("threshold prevented failover")
		}
	}
}

func TestChoiceQualitySharedSamples(t *testing.T) {
	const dst = "10.44.0.0/24"
	paths := choicePaths{"opkgtun0", "zt0"}
	cfg := choiceState{LAN: map[string]choiceClient{}, Owned: map[string]string{}}
	v := choiceScan{paths: map[string]choicePaths{dst: paths}, grants: map[string]string{}}
	for i := 1; i <= 3; i++ {
		key := choiceKey(dst, fmt.Sprintf("192.168.1.%d", i), "br0")
		mac := fmt.Sprintf("02:00:00:00:00:%02d", i)
		cfg.LAN[key] = choiceClient{choicePreference: choicePreference{"ts", "zt0"}, MAC: mac, Target: "10.44.0.8", Failover: true, Monitor: choiceMonitor{Quality: true}}
		cfg.Owned[key] = "ts"
		if i < 3 {
			v.grants[key] = mac
		}
	}
	p := pathChoiceRuntime{}
	calls := 0
	run := func(ctx context.Context, args ...string) (string, error) {
		calls++
		switch strings.Join(args, " ") {
		case "ping -n -c 1 -W 1 -I opkgtun0 10.44.0.8":
			return "time=91.4 ms", nil
		case "ping -n -c 1 -W 1 -I zt0 10.44.0.8":
			return "time=24.6 ms", nil
		}
		t.Errorf("unknown command: %v", args)
		return "", fmt.Errorf("unknown")
	}
	for i := 0; i < 3; i++ {
		p.checkBackups(t.Context(), run, &cfg, &v)
		if calls != 2*(i+1) || len(v.overrides) != 2 {
			t.Fatal(calls, v.overrides)
		}
		for key, mode := range v.overrides {
			if v.grants[key] == "" || i < 2 && mode != "ts" || i == 2 && mode != "zt" {
				t.Fatal(v.overrides)
			}
			h := p.health[cfg.LAN[key].probe(dst)]
			if h.PrimaryMS != 91 || h.BackupMS != 25 || i == 2 && (h.streak != 0 || h.holdUntil.Before(time.Now())) {
				t.Fatal(h)
			}
		}
	}
	v.grants = map[string]string{}
	p.checkBackups(t.Context(), run, &cfg, &v)
	if len(v.overrides) != 0 || len(p.health) != 0 || calls != 6 {
		t.Fatal("checked a revoked client")
	}
}

func TestChoiceServiceProbeScope(t *testing.T) {
	if choiceLatency("time<1 ms", 2*time.Second) != 1 || choiceLatency("", 3*time.Millisecond) != 3 {
		t.Fatal("ping formats")
	}
	for _, v := range [][2]string{{"127.0.0.1", "zt0"}, {"::1", "zt0"}, {"10.0.0.1", "lo"}, {"example.org", "opkgtun0"}, {"192.168.1.1", "br0"}, {"1.1.1.1", "zt0"}} {
		if choiceTCP(t.Context(), v[0], v[1], 443) {
			t.Fatalf("out-of-scope probe: %v", v)
		}
	}
}

func TestChoiceManualCheckUsesOnlyConfirmedEndpoint(t *testing.T) {
	const dst, key, mac = "10.44.0.0/24", "10.44.0.0/24|192.168.10.8|br0", "02:00:00:00:00:08"
	c := choiceClient{choicePreference: choicePreference{"ts", "zt0"}, MAC: mac, Target: "10.44.0.8"}
	cfg := choiceState{Realm: "a", LAN: map[string]choiceClient{key: c}, Owned: map[string]string{key: "ts"}}
	live := choiceLive{entries: map[string]string{key: "ts"}}
	v := choiceScan{realm: "a", paths: map[string]choicePaths{dst: {"opkgtun0", "zt0"}}, eligible: map[string]string{dst: "zt0"}, grants: map[string]string{key: mac}}
	device := "opkgtun0"
	calls := 0
	run := func(ctx context.Context, args ...string) (string, error) {
		calls++
		switch strings.Join(args, " ") {
		case "ip -4 route get 10.44.0.8 from 192.168.10.8 iif br0":
			return "dev " + device, nil
		case "ping -n -c 1 -W 1 -I opkgtun0 10.44.0.8":
			return "time=18.4 ms", nil
		case "ping -n -c 1 -W 1 -I zt0 10.44.0.8":
			return "time=34.2 ms", nil
		}
		t.Errorf("unknown command: %v", args)
		return "", fmt.Errorf("unknown")
	}
	r, e := v.checkClient(t.Context(), run, &cfg, live, key)
	if e != nil || netNumber(r["ms"]) != 18 || calls != 2 {
		t.Fatal(e, r, calls)
	}
	c.Failover = true
	cfg.LAN[key] = c
	r, e = v.checkClient(t.Context(), run, &cfg, live, key)
	if e != nil || netNumber(gm(r, "alternate")["ms"]) != 34 || calls != 5 || cfg.Owned[key] != "ts" {
		t.Fatal(e, r, calls)
	}
	calls = 0
	device = "eth0"
	r, e = v.checkClient(t.Context(), run, &cfg, live, key)
	if e != nil || r["ms"] != nil || gs(r, "device") != "eth0" || calls != 1 {
		t.Fatal("probed unexpected path", e, r, calls)
	}
	delete(v.grants, key)
	if _, e = v.checkClient(t.Context(), run, &cfg, live, key); e == nil || calls != 1 {
		t.Fatal("revoked client was checked")
	}
}
