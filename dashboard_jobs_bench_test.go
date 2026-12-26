package main

import (
	"fmt"
	"path/filepath"
	"testing"
)

func BenchmarkDashboardJobs(b *testing.B) {
	j := NewJobs(b.TempDir())
	logs := make([]M, 20)
	for i := range logs {
		logs[i] = M{"at": 1700000000 + i, "text": "Completed a status read on a test device"}
	}
	for n := 0; n < 100; n++ {
		id := fmt.Sprintf("%024x", n)
		if err := writeJSON(filepath.Join(j.dir, id+".json"), M{"id": id, "started_at": float64(n), "label": "Read status", "log": logs, "state": "done"}); err != nil {
			b.Fatal(err)
		}
	}
	read := func() int { return len(jsonBytes(j.dashboardRows())) }
	b.ReportMetric(float64(read()), "wire-B/op")
	b.ReportAllocs()
	for b.Loop() {
		read()
	}
}
