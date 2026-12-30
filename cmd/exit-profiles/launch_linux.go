package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

func privateDir(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	fi, e := os.Lstat(path)
	if e != nil || !fi.IsDir() || fi.Mode().Perm()&0077 != 0 || fi.Sys().(*syscall.Stat_t).Uid != 0 {
		return fmt.Errorf("expected a private, root-owned directory at %s", path)
	}
	return nil
}

// Both preflight and launch apply the same local-only checks. The existing
// exclusive creation, ARP duplicate detection and TUN setup remain mandatory.
func inspectHost(c config, p profile) error {
	if err := os.Setenv("PATH", "/usr/sbin:/usr/bin:/sbin:/bin:/usr/local/sbin:/usr/local/bin"); err != nil {
		return err
	}
	for _, tool := range []string{"ip", "iptables", "sysctl", "arping", "tailscale", "tailscaled"} {
		if _, e := exec.LookPath(tool); e != nil {
			return e
		}
	}
	nic, e := net.InterfaceByName(c.Parent)
	if e != nil || nic.Flags&net.FlagUp == 0 || nic.Flags&net.FlagLoopback != 0 || len(nic.HardwareAddr) != 6 {
		return fmt.Errorf("wired LAN interface unavailable")
	}
	addrs, e := net.InterfaceAddrs()
	if e != nil {
		return e
	}
	for _, a := range addrs {
		addr, err := netip.ParsePrefix(a.String())
		if err == nil && (addr.Addr() == p.Gateway || slices.Contains(p.clients(), addr.Addr()) || addr.Addr() == c.Router) {
			return fmt.Errorf("use a separate host, LAN address already belongs to this machine")
		}
	}
	if fi, e := os.Stat("/dev/net/tun"); e != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return fmt.Errorf("TUN device unavailable")
	}
	if _, err := os.Readlink("/proc/self/ns/net"); err != nil {
		return fmt.Errorf("network namespaces unavailable, check Linux kernel and /proc")
	}
	for _, base := range []string{"/run/netns", "/etc/netns"} {
		name := filepath.Join(base, p.name())
		if _, e := os.Lstat(name); !os.IsNotExist(e) {
			return fmt.Errorf("namespace path exists or cannot be checked: %s", name)
		}
	}
	return nil
}

func launch(ctx context.Context, c config, p profile) (result error) {
	if os.Geteuid() != 0 {
		return fmt.Errorf("run requires root on a separate Linux host")
	}
	if err := inspectHost(c, p); err != nil {
		return err
	}
	var e error
	name := p.name()
	// Keep the identity directory of plans generated before group support.
	legacy := struct{ Client, Gateway, Exit netip.Addr }{p.Client, p.Gateway, p.Exit}
	fingerprint := sha256.Sum256([]byte(fmt.Sprint(c.Parent, c.LAN, c.Server, c.Router, legacy)))
	root := "/var/lib/tsk-exits"
	dir := filepath.Join(root, fmt.Sprintf("%s-%x", name, fingerprint[:12]))
	for _, folder := range []string{root, dir} {
		if e := privateDir(folder); e != nil {
			return e
		}
	}
	sock := filepath.Join(dir, "daemon.sock")
	// Commands take fixed arguments, never shell text or login keys.
	cmd := func(ctx context.Context, args ...string) *exec.Cmd {
		command := exec.CommandContext(ctx, args[0], args[1:]...)
		command.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "LANG=C"}
		command.Stderr = os.Stderr
		return command
	}
	run := func(ctx context.Context, args ...string) error {
		timeout, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		proc := cmd(timeout, args...)
		if err := proc.Run(); err != nil {
			return fmt.Errorf("%s: %w", strings.Join(args, " "), err)
		}
		return nil
	}
	if e = run(ctx, "ip", "netns", "add", name); e != nil {
		return e
	}
	defer func() {
		if err := run(context.Background(), "ip", "netns", "del", name); err != nil {
			result = fmt.Errorf("inspect namespace %s: %w", name, err)
		}
	}()
	// Provide a real resolver for machines whose host resolv.conf only points
	// at a loopback stub. Refuse existing per-namespace files.
	dnsRoot := "/etc/netns"
	if err := os.Mkdir(dnsRoot, 0755); err != nil && !os.IsExist(err) {
		return err
	}
	info, e := os.Lstat(dnsRoot)
	if e != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 || info.Sys().(*syscall.Stat_t).Uid != 0 {
		return fmt.Errorf("unsafe netns configuration directory")
	}
	conf := filepath.Join(dnsRoot, name)
	if e = os.Mkdir(conf, 0700); e != nil {
		return e
	}
	defer os.Remove(conf)
	dns := filepath.Join(conf, "resolv.conf")
	defer os.Remove(dns)
	if e = os.WriteFile(dns, []byte("nameserver "+c.Router.String()+"\n"), 0644); e != nil {
		return e
	}

	// Create the macvlan directly in the new namespace. There is no host-side
	// interface to adopt or delete on a failed start.
	if e = run(ctx, "ip", "link", "add", "link", c.Parent, "name", "lan0", "netns", name, "type", "macvlan", "mode", "private"); e != nil {
		return e
	}
	ns := func(a ...string) []string { return append([]string{"ip", "netns", "exec", name}, a...) }
	setup := [][]string{
		{"sysctl", "-qw", "net.ipv4.ip_forward=0", "net.ipv6.conf.all.forwarding=0"},
		{"ip", "link", "set", "lo", "up"},
		{"ip", "link", "set", "lan0", "up"},
		{"arping", "-D", "-I", "lan0", "-c", "3", p.Gateway.String()},
		{"ip", "addr", "add", fmt.Sprintf("%s/%d", p.Gateway, c.LAN.Bits()), "dev", "lan0"},
		{"ip", "route", "add", "default", "via", c.Router.String(), "dev", "lan0"},
	}
	for _, args := range append(setup, filter(p)...) {
		if e = run(ctx, ns(args...)...); e != nil {
			return e
		}
	}
	daemon := cmd(ctx, ns("tailscaled", "--tun=tsk0", "--port=0", "--socket="+sock, "--state="+filepath.Join(dir, "tailscaled.state"), "--statedir="+dir)...)
	// Pdeathsig follows the creating thread on Linux.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	daemon.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	daemon.Cancel = func() error { return daemon.Process.Signal(syscall.SIGTERM) }
	daemon.WaitDelay = 5 * time.Second
	if e = daemon.Start(); e != nil {
		return e
	}
	done := make(chan error, 1)
	go func() { done <- daemon.Wait(); close(done) }()
	defer func() {
		select {
		case <-done:
			return
		default:
		}
		_ = daemon.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = daemon.Process.Kill()
			<-done
		}
	}()
	cli := func(a ...string) []string { return ns(append([]string{"tailscale", "--socket=" + sock}, a...)...) }
	for i := 0; i < 100; i++ {
		select {
		case <-done:
			return fmt.Errorf("tailscaled stopped during startup")
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
		if fi, e := os.Stat(sock); e == nil && fi.Mode()&os.ModeSocket != 0 {
			break
		}
		if i == 99 {
			return fmt.Errorf("daemon socket unavailable")
		}
	}
	args := []string{"up", "--reset", "--netfilter-mode=off", "--accept-dns=false", "--accept-routes=false", "--hostname=" + name}
	if c.Server != "" {
		args = append(args, "--login-server="+c.Server)
	}
	up := cmd(ctx, cli(args...)...)
	up.Stdout = os.Stdout
	if e = up.Run(); e != nil {
		return fmt.Errorf("register this separate node: %w", e)
	}
	active := p.Exit
	choose := func(ip netip.Addr) bool {
		return run(ctx, cli("set", "--exit-node="+ip.String(), "--exit-node-allow-lan-access=true")...) == nil
	}
	if !choose(active) && !p.Backup.IsValid() {
		return fmt.Errorf("cannot select primary exit")
	}
	// Linux may reject a forwarded route lookup before ip_forward is
	// enabled. The first FORWARD rule still blocks every packet.
	if e = run(ctx, ns("sysctl", "-qw", "net.ipv4.ip_forward=1", "net.ipv4.conf.all.send_redirects=0", "net.ipv4.conf.lan0.send_redirects=0")...); e != nil {
		return e
	}
	defer run(context.Background(), ns("sysctl", "-qw", "net.ipv4.ip_forward=0")...)
	ready := func() bool {
		check, cancel := context.WithTimeout(ctx, 4*time.Second+time.Duration(len(p.Members))*350*time.Millisecond)
		defer cancel()
		raw, err := cmd(check, cli("status", "--json")...).Output()
		var status struct {
			BackendState   string
			ExitNodeStatus struct {
				Online       bool
				TailscaleIPs []netip.Prefix
			}
		}
		if err != nil || json.Unmarshal(raw, &status) != nil || status.BackendState != "Running" || !status.ExitNodeStatus.Online {
			return false
		}
		for _, ip := range status.ExitNodeStatus.TailscaleIPs {
			if ip.Addr() == active {
				for _, client := range p.clients() {
					// FIB lookup only, no request to a public IP.
					out, err := cmd(check, ns("ip", "-4", "route", "get", "1.1.1.1", "from", client.String(), "iif", "lan0")...).Output()
					if err != nil || !strings.Contains(" "+strings.Join(strings.Fields(string(out)), " ")+" ", " dev tsk0 ") {
						return false
					}
				}
				return true
			}
		}
		return false
	}

	// While selecting and verifying a route, the unconditional DROP precedes
	// every per-client ACCEPT, even for established connections.
	blocked, failures, started := true, 0, false
	for {
		if ready() {
			failures = 0
			if blocked {
				if err := run(ctx, ns("iptables", "-D", "FORWARD", "-j", "DROP")...); err != nil {
					return err
				}
				blocked, started = false, true
				fmt.Printf("Ready: %v via %s to %s. Restore the original gateway before stopping.\n", p.clients(), p.Gateway, active)
			}
		} else {
			failures++
			if !blocked {
				if err := run(ctx, ns("iptables", "-I", "FORWARD", "1", "-j", "DROP")...); err != nil {
					return err
				}
				blocked = true
			}
			limit := 3
			if !started {
				limit = 20
			}
			if failures >= limit {
				next := p.alternate(active)
				if !next.IsValid() {
					return fmt.Errorf("exit offline or path not verified, restore the client gateway")
				}
				if choose(next) {
					fmt.Printf("Gateway %s verifying %s after %s failed\n", p.Gateway, next, active)
					active = next
				} else if !started {
					_ = choose(active)
				}
				failures = 0
			}
		}
		delay := 15 * time.Second
		if blocked {
			delay = 5 * time.Second
			if !started {
				delay = time.Second
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-done:
			return fmt.Errorf("tailscaled exited")
		case <-time.After(delay):
		}
	}
}
