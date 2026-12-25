package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// A missing value must never be shown as a reading of zero.
type thermalSample struct {
	MilliC *int64 `json:"milli_c"`
	Sensor string `json:"sensor"`
}

func (v *thermalSample) valid() bool {
	return v != nil && (v.Sensor == "SoC" || v.Sensor == "CPU") &&
		v.MilliC != nil && *v.MilliC >= -273150 && *v.MilliC < 1<<31-1
}

// The Linux thermal ABI reports signed millidegrees Celsius. A zone number
// alone does not identify a CPU: radios and Ethernet have separate sensors.
func routerThermal(root string) *thermalSample {
	zones, _ := filepath.Glob(filepath.Join(root, "thermal_zone[0-9]*"))
	for i, zone := range zones {
		if i >= 32 {
			break
		}
		kind, err := os.ReadFile(filepath.Join(zone, "type"))
		if err != nil {
			continue
		}
		var sensor string
		switch strings.TrimSpace(string(kind)) {
		case "soc_thermal", "soc-thermal":
			sensor = "SoC"
		case "cpu-thermal", "cpu_thermal":
			sensor = "CPU"
		default:
			continue
		}
		b, err := os.ReadFile(filepath.Join(zone, "temp"))
		if err != nil {
			continue
		}
		value, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 32)
		// Exclude physically impossible values and invalid kernel readings.
		sample := &thermalSample{MilliC: &value, Sensor: sensor}
		if err == nil && sample.valid() {
			return sample
		}
	}
	return nil
}
