//go:build !linux

package main

import (
	"context"
	"fmt"
)

func launch(context.Context, config, profile) error { return fmt.Errorf("run requires Linux") }
