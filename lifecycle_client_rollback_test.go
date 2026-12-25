package main

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestClientStopGuard(t *testing.T) {
	stopFailure := errors.New("stop command failed")
	startFailure := errors.New("restart failed")
	unreadable := errors.New("cannot read process state")
	for _, tc := range []struct {
		name                   string
		stopErr, startErr      error
		exitsAfter             time.Duration
		unknownFor             time.Duration
		initiallyStopped       bool
		failed, recoveryFailed bool
		want                   string
	}{
		{name: "already exited", want: "stop"},
		{name: "delayed exit", exitsAfter: time.Second, want: "stop"},
		{name: "transient read failure", unknownFor: 500 * time.Millisecond, want: "stop"},
		{name: "exit after timeout", exitsAfter: 6 * time.Second, failed: true, want: "stop start"},
		{name: "S06 error before delayed exit", stopErr: stopFailure, exitsAfter: time.Second, failed: true, want: "stop start"},
		{name: "S06 error inactive service", stopErr: stopFailure, initiallyStopped: true, failed: true, want: "stop"},
		{name: "old client restart failed", stopErr: stopFailure, startErr: startFailure, failed: true, recoveryFailed: true, want: "stop start"},
		{name: "status unknown", unknownFor: time.Hour, failed: true, recoveryFailed: true, want: "stop"},
		{name: "still running", exitsAfter: time.Hour, failed: true, recoveryFailed: true, want: "stop"},
		{name: "S06 error status unknown", stopErr: stopFailure, unknownFor: time.Hour, failed: true, recoveryFailed: true, want: "stop"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				started := time.Now()
				var calls []string
				probe := func(root string) (string, error) {
					if root != "/" || len(calls) != 1 {
						t.Fatal("unexpected process check")
					}
					if time.Since(started) < tc.unknownFor {
						return "", unreadable
					}
					if time.Since(started) < tc.exitsAfter {
						return "opkgtun0", nil
					}
					return "", nil
				}
				control := func(action string) error {
					calls = append(calls, action)
					if action == "stop" {
						return tc.stopErr
					}
					if time.Since(started) < max(tc.exitsAfter, tc.unknownFor) {
						t.Fatal("restart without confirmed exit")
					}
					return tc.startErr
				}
				failure, recovery := stopClientForUpdate(probe, control, !tc.initiallyStopped)
				if (failure != nil) != tc.failed || (recovery != nil) != tc.recoveryFailed || strings.Join(calls, " ") != tc.want {
					t.Fatalf("stop %v, recovery %v, calls %v", failure, recovery, calls)
				}
				if tc.stopErr != nil && !errors.Is(failure, tc.stopErr) || tc.startErr != nil && !errors.Is(recovery, tc.startErr) {
					t.Fatal("lost service error")
				}
				if time.Since(started) > 10*time.Second || failure == nil && time.Since(started) < max(tc.exitsAfter, tc.unknownFor) {
					t.Fatal("invalid stop deadline")
				}
			})
		})
	}
}

func TestClientRollbackSequence(t *testing.T) {
	fail := errors.New("test failure")
	for _, tc := range []struct {
		name        string
		fresh       bool
		wasStopped  bool
		probes      string // + running, - stopped, ? cannot verify
		failStep    string
		expectError bool
		sequence    string
	}{
		{name: "healthy", probes: "+-", sequence: "probe stop probe restore start"},
		{name: "never started", probes: "-", sequence: "probe restore start"},
		{name: "stop reports error but exited", probes: "+-", failStep: "stop", sequence: "probe stop probe restore start"},
		{name: "stop reports success but running", probes: "+" + strings.Repeat("+", 21), expectError: true, sequence: "probe stop" + strings.Repeat(" probe", 21)},
		{name: "stop failed", probes: "+" + strings.Repeat("+", 21), failStep: "stop", expectError: true, sequence: "probe stop" + strings.Repeat(" probe", 21)},
		{name: "unknown daemon", probes: "?", expectError: true, sequence: "probe"},
		{name: "cannot verify stop", probes: "+" + strings.Repeat("?", 21), expectError: true, sequence: "probe stop" + strings.Repeat(" probe", 21)},
		{name: "slow stop during recovery", probes: "++?-", sequence: "probe stop probe probe probe restore start"},
		{name: "partial restore", probes: "+-", failStep: "restore", expectError: true, sequence: "probe stop probe restore"},
		{name: "start failed", probes: "-", failStep: "start", expectError: true, sequence: "probe restore start"},
		{name: "previously stopped", wasStopped: true, probes: "+-", sequence: "probe stop probe restore"},
		{name: "fresh inactive", fresh: true, probes: "-", sequence: "probe restore"},
		{name: "fresh unexpected daemon", fresh: true, probes: "+", expectError: true, sequence: "probe"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var steps []string
				run := func(step string) error {
					steps = append(steps, step)
					if tc.failStep == step {
						return fail
					}
					return nil
				}
				probes := tc.probes
				probe := func(root string) (string, error) {
					if root != "/" || len(probes) == 0 {
						t.Fatal("unexpected process check")
					}
					steps = append(steps, "probe")
					result := probes[0]
					probes = probes[1:]
					switch result {
					case '+':
						return "opkgtun0", nil
					case '-':
						return "", nil
					default:
						return "", fail
					}
				}
				control := run
				if tc.fresh {
					control = nil
				}
				err := rollbackClientPair(probe, control, func() error { return run("restore") }, !tc.fresh && !tc.wasStopped)
				if (err != nil) != tc.expectError || (err != nil && tc.failStep != "" && !errors.Is(err, fail)) {
					t.Fatalf("unexpected rollback result: %v", err)
				}
				if actual := strings.Join(steps, " "); actual != tc.sequence {
					t.Fatalf("got %q, want %q", actual, tc.sequence)
				}
			})
		})
	}
}
