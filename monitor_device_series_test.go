package main

import (
	"testing"
	"time"
)

func TestDeviceSeriesGapsAndBreaks(t *testing.T) {
	start := int64(1800000000)
	var d deviceSeries
	d.observe(start, true, true, 250, 10)
	d.observe(start+60, true, true, 850, 130)
	d.observe(start+120, true, true, 0, 0) // counter reset
	d.observe(start+180, true, false, 5, 5)
	d.observe(start+240, true, true, 300, 10)
	d.observe(start+420, false, true, 800, 400) // gap
	d.observe(start+480, false, true, 800, 400)
	d.observe(start+540, true, true, 800, 400)
	for _, period := range []string{"hour", "day", "week", "month"} {
		v := d.window(start+540, period)
		if v.Seconds != 180 || v.RX != 600 || v.TX != 120 || len(v.Breaks) != 1 || v.Breaks[0] != (deviceBreak{Start: start + 420, End: start + 540}) {
			t.Fatal(v, period)
		}
	}
	if v := d.window(start+540, "hour"); len(v.Points) != 3 || v.Points[0].RX != 10 || v.Points[0].TX != 2 {
		t.Fatal(v)
	}
	d.observe(start, false, true, 0, 0)
	if v := d.window(start, "hour"); v.Seconds != 0 || len(v.Breaks) > 0 {
		t.Fatal("clock reversal", v)
	}
	d.observe(start+60, false, true, 3, 3)
	if len(d.breaks) > 0 {
		t.Fatal("already sleeping peer")
	}
}
func TestDeviceSeriesRing(t *testing.T) {
	start := time.Unix(1800000000, 0).UTC().Truncate(24 * time.Hour).Unix()
	var d deviceSeries
	for i := int64(0); i <= 32*1440; i++ {
		d.observe(start+i*60, i%3 == 0, true, uint64(i*6), uint64(i*2))
	}
	for _, item := range []struct {
		key            string
		count, minutes int
	}{{"hour", 60, 60}, {"day", 24, 1440}, {"week", 7, 7 * 1440}, {"month", 30, 30 * 1440}} {
		w := d.window(start+32*86400, item.key)
		if len(w.Points) != item.count || w.RX != uint64(item.minutes*6) || w.TX != uint64(item.minutes*2) || len(w.Breaks) != 16 {
			t.Fatal(item.key, w)
		}
	}
}
func TestDeviceSeriesDetectsRebootAndOverflow(t *testing.T) {
	var d deviceSeries
	d.observe(1000, true, true, 0, 0)
	d.observe(1060, true, true, ^uint64(0), 1000)
	d.observe(1120, true, true, 42, 6)
	d.observe(1180, true, true, 142, 36)
	if w := d.window(1180, "hour"); w.RX != 100 || w.TX != 30 || w.Seconds != 60 {
		t.Fatal(w)
	}
}
