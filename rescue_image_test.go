package main

import (
	"strings"
	"testing"
)

func TestImageCheckUsesWholeDisk(t *testing.T) {
	src, ds := rescueDevices(strings.NewReader("18 1 8:1 / /tmp/mnt/usb rw - ext4 /dev/sda1 rw\n19 1 8:17 / /tmp/mnt/entware rw - ext4 /dev/sdb1 rw\n20 1 8:17 / /opt rw - ext4 /dev/sdb1 rw\n"))
	if src != "sdb" || ds["18"].disk != "sda" || ds["19"].disk != "sdb" {
		t.Fatal(src, ds)
	}
	size := imageCapacity("250626566\n")
	if size != 128320801792 || imageCapacity("0") != 0 || imageCapacity("9223372036854775807") != 0 {
		t.Fatal(size)
	}
	for _, c := range []struct {
		vol  rescueMount
		free int64
		want string
	}{
		{ds["18"], size * 2, "capacity"}, {ds["19"], size * 2, "same"}, {ds["18"], size, "space"}, {rescueMount{"sda", "vfat"}, size * 2, "fat"}, {ds["absent"], size * 2, "unknown"},
	} {
		if got := imageSpace(size, c.free, src, c.vol); got != c.want {
			t.Fatal(c, got)
		}
	}
}
