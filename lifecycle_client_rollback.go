package main

import (
	"errors"
	"fmt"
	"time"
)

// S06 can return while the daemon is still exiting. Probe immediately, then
// allow up to five seconds for slow exits and transient /proc read failures.
func waitClientStopped(probe func(string) (string, error)) error {
	deadline := time.Now().Add(5 * time.Second)
	for {
		active, err := probe("/")
		if err == nil && active == "" {
			return nil
		}
		left := time.Until(deadline)
		if left <= 0 {
			if err != nil {
				return fmt.Errorf("verify tailscaled stopped: %w", err)
			}
			return errors.New("tailscaled is still running, client files left in place")
		}
		time.Sleep(min(left, 250*time.Millisecond))
	}
}

// Until the first write we only need to recover the existing service. Arm
// recovery before stop, including when S06 fails after signalling the daemon.
// A late exit during the recovery window restarts the previous client once.
func stopClientForUpdate(probe func(string) (string, error), control func(string) error, wasRunning bool) (failure, recovery error) {
	defer func() {
		if failure == nil || !wasRunning {
			return
		}
		if recovery = waitClientStopped(probe); recovery == nil {
			recovery = control("start")
		}
	}()
	if err := control("stop"); err != nil {
		return err, nil
	}
	return waitClientStopped(probe), nil
}

// A fresh installation has no service to control. For an update, S06 may
// report success before tailscaled exits, or fail because it already exited.
// The process check, not S06's exit status, gates all writes to client state.
func rollbackClientPair(probe func(string) (string, error), control func(string) error, restore func() error, wasRunning bool) error {
	active, err := probe("/")
	if err != nil {
		return fmt.Errorf("check tailscaled before rollback: %w", err)
	}
	if active != "" {
		if control == nil {
			return errors.New("unexpected running tailscaled, client files left in place")
		}
		stopErr := control("stop")
		if err := waitClientStopped(probe); err != nil {
			return errors.Join(stopErr, err)
		}
	}
	if err := restore(); err != nil {
		return fmt.Errorf("incomplete client restore, restart cancelled: %w", err)
	}
	if control != nil && wasRunning {
		return control("start")
	}
	return nil
}
