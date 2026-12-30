// tsk-events reduces Headscale's local journal to a bounded list of
// controller sessions. The network process cannot read the journal.
package main

import (
	"bufio"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const path = "/v1/sessions"
const maxEvents = 1024
const cache = "/run/tsk-events/events.json"

type event struct {
	At    int64  `json:"at"`
	ID    string `json:"id"`
	State string `json:"state"`
}
type record struct {
	At      int64   `json:"at"`
	Events  []event `json:"events"`
	Limited bool    `json:"limited"`
}

var ansi = regexp.MustCompile("\x1b\\[[0-9;]*m")
var message = regexp.MustCompile(`^(?:[0-9T:.Z+-]+ )?(?:INF |INFO )?node (connected|disconnected) (?:[^ ]+ )*?node\.id=([1-9][0-9]{0,18})(?: |$)`)
var decimalID = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)

func parse(line []byte, now int64) (event, bool) {
	var v struct {
		Unit    string `json:"_SYSTEMD_UNIT"`
		Micros  string `json:"__REALTIME_TIMESTAMP"`
		Message string `json:"MESSAGE"`
	}
	if json.Unmarshal(line, &v) != nil || v.Unit != "headscale.service" {
		return event{}, false
	}
	t, err := strconv.ParseInt(v.Micros, 10, 64)
	t /= 1000000
	if err != nil || t < now-86400 || t > now {
		return event{}, false
	}
	m := message.FindStringSubmatch(ansi.ReplaceAllString(v.Message, ""))
	if m == nil {
		return event{}, false
	}
	return event{t, m[2], m[1]}, true
}

func collect(input io.Reader, now int64) (record, error) {
	return scanEvents(input, now, false)
}
func scanEvents(input io.Reader, now int64, newestFirst bool) (record, error) {
	out := record{At: now, Events: []event{}}
	scan := bufio.NewScanner(input)
	scan.Buffer(make([]byte, 8192), 256<<10)
	for scan.Scan() {
		item, ok := parse(scan.Bytes(), now)
		if !ok {
			continue
		}
		if len(out.Events) == maxEvents {
			out.Limited = true
			if newestFirst {
				continue
			}
			out.Events = out.Events[1:]
		}
		out.Events = append(out.Events, item)
	}
	if newestFirst {
		slices.Reverse(out.Events)
	}
	return out, scan.Err()
}

func save(out record) error {
	f, e := os.CreateTemp("/run/tsk-events", ".new-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	e = json.NewEncoder(f).Encode(out)
	if err := f.Close(); e == nil {
		e = err
	}
	if e != nil {
		return e
	}
	return os.Rename(f.Name(), cache)
}

func handler(ip netip.Addr, expected []byte, read func() ([]byte, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, e := netip.ParseAddrPort(r.RemoteAddr)
		auth := r.Header.Get("Authorization")
		hash := sha256.Sum256([]byte(strings.TrimPrefix(auth, "Bearer ")))
		if e != nil || p.Addr() != ip || r.Method != "GET" || r.RequestURI != path || r.ContentLength != 0 ||
			len(r.Header.Values("Authorization")) != 1 || !strings.HasPrefix(auth, "Bearer ") || len(auth) != 71 ||
			subtle.ConstantTimeCompare(hash[:], expected) != 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		var out record
		b, e := read()
		now := time.Now().Unix()
		if e != nil || len(b) > 128<<10 || json.Unmarshal(b, &out) != nil || len(out.Events) > maxEvents ||
			out.At < now-240 || out.At > now+5 || out.Events == nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		for _, v := range out.Events {
			if !decimalID.MatchString(v.ID) || v.At < out.At-86400 || v.At > out.At || (v.State != "connected" && v.State != "disconnected") {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(out)
	}
}

func serve() error {
	deny := fmt.Errorf("invalid pairing or socket")
	peer, e := netip.ParseAddr(os.Getenv("READER"))
	if e != nil || !netip.MustParsePrefix("100.64.0.0/10").Contains(peer) {
		return deny
	}
	sum, e := hex.DecodeString(os.Getenv("READER_SHA256"))
	if e != nil || len(sum) != 32 || os.Getenv("LISTEN_FDS") != "1" || os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) {
		return deny
	}
	fd := os.NewFile(3, "systemd")
	if fd == nil {
		return deny
	}
	listener, e := net.FileListener(fd)
	fd.Close()
	if e != nil {
		return e
	}
	defer listener.Close()
	a, e := netip.ParseAddrPort(listener.Addr().String())
	if e != nil || a.Port() != 18139 || !netip.MustParsePrefix("100.64.0.0/10").Contains(a.Addr()) || a.Addr() == peer {
		return deny
	}
	srv := http.Server{Handler: handler(peer, sum, func() ([]byte, error) { return os.ReadFile(cache) }), ReadTimeout: 4 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 4096}
	srv.SetKeepAlivesEnabled(false)
	return srv.Serve(listener)
}

// No output is published until the journal reader has finished. The
// collector never passes stderr or an original MESSAGE to the network.
func refresh() error {
	cmd := exec.Command("/usr/bin/journalctl", "--quiet", "--no-pager", "-u", "headscale.service", "--since=-24h", "-g", "node (connected|disconnected)", "--reverse", "-n", "4096", "-o", "json", "--output-fields=MESSAGE,_SYSTEMD_UNIT")
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	result, scanErr := scanEvents(pipe, time.Now().Unix(), true)
	if scanErr != nil {
		_ = pipe.Close()
	}
	waitErr := cmd.Wait()
	if scanErr != nil {
		return scanErr
	}
	if waitErr != nil {
		// journalctl -g returns 1 for an empty match. Verify journal access
		// separately before replacing the last snapshot with an empty result.
		if cmd.ProcessState.ExitCode() != 1 || len(result.Events) != 0 {
			return waitErr
		}
		out, e := exec.Command("/usr/bin/journalctl", "--no-pager", "--quiet", "-u", "headscale.service", "-n", "1", "-o", "json", "--output-fields=_SYSTEMD_UNIT").Output()
		if e != nil || len(out) == 0 {
			return waitErr
		}
	}
	return save(result)
}

func run() error {
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "refresh":
			return refresh()
		case "export":
			result, e := collect(os.Stdin, time.Now().Unix())
			if e != nil {
				return e
			}
			return json.NewEncoder(os.Stdout).Encode(result)
		case "serve":
			return serve()
		}
	}
	return fmt.Errorf("usage: tsk-events refresh|export|serve")
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
