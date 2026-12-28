package main

import (
	"os"
	"slices"
	"strconv"
	"strings"
)

// A live four-hour window. Never compare a restarted daemon, archived
// observations from another boot, missing counters or unrelated traffic.
type memoryObservation struct {
	at                                                int64
	panel, client, cpu, clientCPU, peers, routes, kib int64
}
type memoryWatch struct {
	rows     []memoryObservation
	instance string
	at       int64
	report   M
}

func panelRSS() int64 {
	raw, e := readInitFile("/proc/self/statm", 256)
	fields := strings.Fields(string(raw))
	if e != nil || len(fields) < 2 {
		return -1
	}
	n, err := strconv.ParseUint(fields[1], 10, 32)
	if err != nil || n == 0 {
		return -1
	}
	return int64(n) * int64(os.Getpagesize()/1024)
}

func resourceMedian(values []int64) int64 {
	slices.Sort(values)
	return (values[(len(values)-1)/2] + values[len(values)/2]) / 2
}
func memoryRouteCount(snap M) int {
	peers, ok := snap["peers"].([]M)
	if !ok || len(peers) > monitorRoutePeerLimit || snap["peer_list_complete"] == false {
		return -1
	}
	reader := monitorRouteMap{complete: true}
	n := 0
	for _, peer := range peers {
		if _, ok := peer["Online"].(bool); !ok {
			return -1
		}
		n += len(monitorRouteList[string](&reader, peer["PrimaryRoutes"], monitorRouteLimit-n))
		if reader.truncated || !reader.complete {
			return -1
		}
	}
	return n
}
func memoryCheck(at int64, rows []memoryObservation) M {
	var bins [4][7][]int64
	for _, r := range rows {
		age := at - r.at
		if age < 0 || age >= 14400 {
			continue
		}
		slot := 3 - age/3600
		for i, n := range [...]int64{r.panel, r.client, r.cpu, r.clientCPU, r.peers, r.routes, r.kib} {
			bins[slot][i] = append(bins[slot][i], n)
		}
	}
	var medians [7][4]int64
	for i, bin := range bins {
		if len(bin[0]) < 45 {
			return M{"state": "collecting", "samples": len(rows), "at": at}
		}
		for j, values := range bin {
			medians[j][i] = resourceMedian(values)
		}
	}
	// Tolerate small absolute differences at low loads, not a large increase
	// in throughput, CPU, registered routes or the number of online peers.
	for i, tolerance := range []int64{1000, 500, 2, 4, 128} {
		m := medians[i+2][:]
		low, high := slices.Min(m), slices.Max(m)
		if i >= 2 {
			tolerance = max(tolerance, low/4)
		}
		if high-low > tolerance {
			return M{"state": "load", "field": []string{"cpu", "client_cpu", "peers", "routes", "traffic"}[i], "at": at}
		}
	}
	reports := []M{}
	for i, id := range []string{"panel", "client"} {
		r := medians[i]
		rise := r[3] - r[0]
		growing := rise >= 8192 && rise*5 >= r[0]
		for k := 1; k < len(r); k++ {
			growing = growing && r[k]-r[k-1] >= 256
		}
		reports = append(reports, M{"process": id, "medians": r, "suspect": growing})
	}
	return M{"state": "compared", "processes": reports, "at": at, "samples": len(rows)}
}
func (g *memoryWatch) sample(now int64, instance string, panel int64, p monitorPoint, events *monitorEvents) {
	if g.instance != instance || now <= g.at || now-g.at > 100 {
		g.rows = nil
		for _, id := range []string{"client", "panel"} {
			delete(events.issues, monitorSignal{"rss_growth", id})
		}
	}
	g.instance, g.at = instance, now
	// Retain strictly chronological samples without keeping the monitor ring alive.
	g.rows = slices.DeleteFunc(g.rows, func(r memoryObservation) bool { return now-r.at >= 14400 })
	v := p.resources
	if !p.up || p.invalid || instance == "" || v == nil || v.ClientRSS <= 0 || v.CPU < 0 || v.ClientCPU < 0 || panel <= 0 || p.routes < 0 ||
		p.seconds < 30 || p.seconds > 100 || p.delta[0] < 0 || p.delta[1] < 0 {
		g.report = M{"state": "missing", "at": now}
	} else {
		traffic := (p.delta[0]/1024 + p.delta[1]/1024) / int64(p.seconds)
		g.rows = append(g.rows, memoryObservation{now, panel, int64(v.ClientRSS), int64(v.CPU), int64(v.ClientCPU), int64(p.online), int64(p.routes), traffic})
		if len(g.rows) > 480 {
			g.rows = slices.Clone(g.rows[len(g.rows)-480:])
		}
		g.report = memoryCheck(now, g.rows)
	}
	if gs(g.report, "state") != "compared" {
		for _, id := range []string{"client", "panel"} {
			delete(events.issues, monitorSignal{"rss_growth", id})
		}
		return
	}
	for _, row := range nativeMaps(g.report["processes"]) {
		id := gs(row, "process")
		events.update(now, "rss_growth", id, map[string]string{"panel": "TailscaleKeen", "client": "tailscaled"}[id], gb(row, "suspect"), true)
	}
}
func (g *memoryWatch) view(now int64) M {
	if g.at <= 0 {
		return M{"state": "collecting", "samples": 0}
	}
	if now-g.at > 100 || now < g.at {
		return M{"state": "missing", "at": g.at}
	}
	return g.report
}
