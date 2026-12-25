package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestThermalPrimaryAndUnavailable(t *testing.T) {
	dir := t.TempDir()
	zone := func(name, kind, reading string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		for file, value := range map[string]string{"type": kind, "temp": reading} {
			if err := os.WriteFile(filepath.Join(path, file), []byte(value+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	check := func(want string) {
		t.Helper()
		got, err := json.Marshal(routerThermal(dir))
		if err != nil || string(got) != want {
			t.Fatalf("got %s, error %v, want %s", got, err, want)
		}
	}
	check("null")
	zone("thermal_zone0", "ethsys_thermal0", "78000")
	zone("thermal_zone1", "mcusys_thermal1", "80000")
	zone("thermal_zone2", "wifi", "58000")
	check("null")
	zone("thermal_zone3", "soc_thermal", "74042")
	check(`{"milli_c":74042,"sensor":"SoC"}`)
	for _, invalid := range []string{"", "?", "-274000", "2147483647", "74.04", "72000 C", "1\n2"} {
		zone("thermal_zone3", "soc_thermal", invalid)
		check("null")
	}
	zone("thermal_zone4", "cpu-thermal", "57784")
	check(`{"milli_c":57784,"sensor":"CPU"}`)
	zone("thermal_zone4", "cpu-thermal", "0")
	check(`{"milli_c":0,"sensor":"CPU"}`)
	zone("thermal_zone4", "cpu-thermal", "-3000")
	check(`{"milli_c":-3000,"sensor":"CPU"}`)
	if err := os.Remove(filepath.Join(dir, "thermal_zone4", "temp")); err != nil {
		t.Fatal(err)
	}
	check("null")
}
