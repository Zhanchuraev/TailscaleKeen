//go:build !linux

package main

import (
	"context"
	"fmt"
)

func launch(context.Context, config, profile) error { return fmt.Errorf("run requires Linux") }

func inspectHost(config, profile) error { return fmt.Errorf("preflight requires Linux") }

func changeDHCP(config, string, bool) error { return fmt.Errorf("dnsmasq integration requires Linux") }
