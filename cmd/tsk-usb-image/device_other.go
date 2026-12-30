//go:build !linux || (!amd64 && !arm64)

package main

import (
	"fmt"
	"os"
)

func openUSB(string, bool) (*os.File, disk, error) {
	return nil, disk{}, fmt.Errorf("attach the unmounted USB drive to an independent amd64 or arm64 Linux computer")
}
