//go:build !linux

package main

import "context"

func choiceTCP(context.Context, string, string, uint16) bool { return false }
