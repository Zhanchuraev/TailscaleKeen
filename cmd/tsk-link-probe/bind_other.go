//go:build !linux

package main

import (
	"errors"
	"syscall"
)

func bind(string) func(string, string, syscall.RawConn) error {
	return func(string, string, syscall.RawConn) error { return errors.New("Linux interface binding required") }
}
