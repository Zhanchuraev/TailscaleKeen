//go:build !linux

package main

import (
	"context"
	"fmt"
)

func launch(context.Context, config, profile) error { return fmt.Errorf("run requires Linux") }

func inspectHost(config, profile) error { return fmt.Errorf("preflight requires Linux") }
