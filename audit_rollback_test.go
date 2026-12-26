package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Exercise the real Go-to-Go directory swap and transaction journal. The
// candidate only reports its version. Service control, HTTP and the failing
// integration step are local fixtures, never commands against the host.
func TestAuditPanelRollbackAfterIntegrationFailure(t *testing.T) {
	for _, restoredHealthy := range []bool{true, false} {
		name := "restored"
		if !restoredHealthy {
			name = "old health failed"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			at := func(path string) string { return filepath.Join(root, strings.TrimPrefix(path, "/")) }
			state, app := at(liveState), at(appPath)
			const previous = "1.54.0"
			config := filepath.Join(state, "config.json")
			auth := filepath.Join(state, "auth.json")
			receipt := filepath.Join(state, "panel-update", "transaction.json")
			hook := at(integrationHook)
			neighbor := filepath.Join(filepath.Dir(hook), "95-neighbor.sh")
			candidate := at("fixture-candidate")
			newBinary := "#!/bin/sh\n[ \"$1\" = --version ] || exit 1\necho " + Version + "\n"
			if err := putFile(candidate, []byte(newBinary), 0755); err != nil {
				t.Fatal(err)
			}
			type original struct {
				data string
				mode os.FileMode
			}
			before := map[string]original{
				at(panelInit):                         {"original service\n", 0755},
				at("/opt/bin/tailscalekeen"):          {"old launcher\n", 0755},
				filepath.Join(app, serverFile):        {"old Go executable\n", 0755},
				filepath.Join(app, "VERSION"):         {previous + "\n", 0644},
				config:                                {`{"version":"` + previous + `","port":8155,"managed_policy_sync":true}`, 0600},
				auth:                                  {`{"password_hash":"test-owner"}`, 0600},
				filepath.Join(state, "manifest.json"): {`{"schema":1,"created":[]}`, 0600},
				hook:                                  {"prior integration\n", 0750},
				neighbor:                              {"independent service\n", 0700},
			}
			for path, old := range before {
				if err := putFile(path, []byte(old.data), old.mode); err != nil {
					t.Fatal(err)
				}
			}
			assertRestored := func() {
				t.Helper()
				for path, old := range before {
					b, err := os.ReadFile(path)
					if err != nil || string(b) != old.data {
						t.Errorf("original bytes missing for %s (%v)", path, err)
					}
					if fi, err := os.Lstat(path); err != nil || fi.Mode() != old.mode {
						t.Errorf("original file type or permissions lost for %s (%v)", path, err)
					}
				}
				if _, err := os.Lstat(at("/opt/bin/tailscale-panel")); !os.IsNotExist(err) {
					t.Error("new compatibility launcher survived rollback")
				}
			}

			var calls []string
			var integrationStarted bool
			control := func(init, action string, _ time.Duration) error {
				if init != at(panelInit) {
					t.Fatalf("unexpected service %q", init)
				}
				calls = append(calls, action)
				if action == "start" && integrationStarted {
					assertRestored() // Must precede the previous server's startup.
				}
				return nil
			}
			health := func(cfg M, version string, configured bool) bool {
				calls = append(calls, "check "+version)
				if !configured || cfg["port"] != float64(8155) || gs(cfg, "version") != version {
					t.Error("health did not use this installation's settings")
				}
				return version == Version || (version == previous && restoredHealthy)
			}
			failure := errors.New("fixture integration failed after writing hook")
			finish := func(s *Service, cfg M) (any, error) {
				integrationStarted = true
				calls = append(calls, "integrate")
				if s.state != state || !gb(cfg, "managed_policy_sync") || gs(readJSON(receipt), "state") != "checking" {
					t.Fatal("wrong state or journal at integration")
				}
				if b, err := os.ReadFile(filepath.Join(app, serverFile)); err != nil || string(b) != newBinary {
					t.Fatal("candidate never became active", err)
				}
				if err := putFile(hook, []byte("new hook\n"), 0755); err != nil {
					t.Fatal(err)
				}
				if err := putFile(auth, []byte(`{"password_hash":"changed-by-fixture"}`), 0644); err != nil {
					t.Fatal(err)
				}
				return nil, failure
			}
			rec := M{"id": randHex(12), "version": Version, "token": randHex(16)}
			err := withOpLock(state, func() error {
				return activatePanelAt(root, candidate, readJSON(config), rec, control, health, finish)
			})
			want := []string{"stop", "start", "check " + Version, "integrate", "stop", "start", "check " + previous}
			if !errors.Is(err, failure) || !slices.Equal(calls, want) {
				t.Fatalf("unexpected recovery %v (%v)", calls, err)
			}
			assertRestored()
			journal := readJSON(receipt)
			if restoredHealthy {
				if gs(journal, "state") != "rolled_back" || journal["token"] != nil || !strings.Contains(gs(journal, "error"), failure.Error()) {
					t.Error("confirmed recovery did not retain the failure or clear the token")
				}
			} else if !strings.Contains(err.Error(), "Previous panel did not pass") || gs(journal, "state") == "rolled_back" || gs(journal, "state") == "done" {
				t.Error("unhealthy previous installation reported as recovered")
			}
		})
	}
}
