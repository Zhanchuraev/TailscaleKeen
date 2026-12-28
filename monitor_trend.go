package main

import "math"

// Fit the actual time stamps, never the peaks shown in the chart. Discard a
// series crossing a missing sample or a clock jump. Do not extrapolate a
// one-off spike, cooling trend or a plateau at the end of a heating cycle.
func (h *monitorHistory) heatTrend(now int64) M {
	var xs, ys [15]float64
	var sx, sy, sxy, sxx, syy float64
	n := 0
	prev := now
	for i := 1; i <= min(len(xs), len(h.points)); i++ {
		p := h.points[(h.next+monitorCapacity-i)%monitorCapacity]
		if p.at > now || prev-p.at > 90 || i > 1 && prev-p.at < 30 || p.resources == nil || p.resources.Temp < -400 || p.resources.Temp > 1600 {
			break
		}
		prev = p.at
		x, y := float64(p.at-now)/60, float64(p.resources.Temp)/10
		xs[n], ys[n] = x, y
		n++
		sx += x
		sy += y
		sxy += x * y
		sxx += x * x
		syy += y * y
	}
	out := M{"state": "short", "count": n}
	if n == 0 {
		return out
	}
	if ys[0] >= 85 {
		out["state"] = "hot"
		return out
	}
	if n < 9 || xs[0]-xs[n-1] < 7 {
		return out
	}
	out["state"] = "unclear"
	k := float64(n)
	cross := k*sxy - sx*sy
	vx, vy := k*sxx-sx*sx, k*syy-sy*sy
	slope := cross / vx
	if vy <= 0 || slope < 0.15 || cross*cross < 0.85*vx*vy || ys[0]-ys[3] < 0.3 || math.Abs(ys[0]-((sy-slope*sx)/k+slope*xs[0])) > 1.5 {
		return out
	}
	minutes := int(math.Ceil((85-ys[0])/slope + xs[0]))
	if minutes > 30 {
		return out
	}
	out["state"] = "rising"
	out["minutes"] = max(1, minutes)
	out["rate"] = math.Round(100*slope) / 100
	return out
}
