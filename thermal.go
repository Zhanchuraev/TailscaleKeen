package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// The Linux thermal ABI reports signed millidegrees Celsius. A zone number
// alone does not identify a CPU: radios and Ethernet have separate sensors.
func routerThermal(root string) M {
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
		if err == nil && value >= -273150 && value != 1<<31-1 {
			return M{"sensor": sensor, "milli_c": value}
		}
	}
	return nil
}
