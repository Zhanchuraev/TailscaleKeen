package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Opt-in only on a separate Linux host already acting as the LAN DHCP
// server. Never start a second DHCP server or touch the Keenetic DHCP pool.
func changeDHCP(c config, data string, undo bool) error {
	const dir = "/etc/dnsmasq.d"
	const file = dir + "/tsk-exit-profiles.conf"
	if os.Geteuid() != 0 {
		return fmt.Errorf("root required")
	}
	if e := os.Setenv("PATH", "/usr/sbin:/usr/bin:/sbin:/bin"); e != nil {
		return e
	}
	run := func(tool string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, tool, args...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C"}
		raw, e := cmd.Output()
		if e != nil {
			return "", fmt.Errorf("%s %s failed: %w", tool, args[0], e)
		}
		return " " + strings.Join(strings.Fields(string(raw)), " ") + " ", nil
	}
	st, e := os.Lstat(dir)
	if e != nil || !st.IsDir() || st.Mode().Perm()&0022 != 0 || st.Sys().(*syscall.Stat_t).Uid != 0 {
		return fmt.Errorf("expected root-owned %s", dir)
	}
	lock, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer lock.Close()
	if e = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		return e
	}
	const unit = "dnsmasq.service"
	if _, e = run("systemctl", "is-active", "--quiet", unit); e != nil {
		return e
	}
	if !undo {
		conf, e := os.ReadFile("/etc/dnsmasq.conf")
		if e != nil {
			return e
		}
		include, dhcp := false, false
		for _, line := range strings.Split(string(conf), "\n") {
			line = strings.TrimSpace(line)
			if line == "conf-dir="+dir || line == "conf-dir="+dir+",*.conf" {
				include = true
			}
			if strings.HasPrefix(line, "dhcp-range=") {
				dhcp = true
			}
		}
		if !include || !dhcp {
			return fmt.Errorf("existing dhcp-range and conf-dir=/etc/dnsmasq.d required in dnsmasq.conf")
		}
		for _, p := range c.Profiles {
			ns := []string{"netns", "exec", p.name()}
			line, err := run("ip", append(ns, "ip", "-o", "-4", "addr", "show", "dev", "lan0")...)
			if err != nil || !strings.Contains(line, fmt.Sprintf(" %s/%d ", p.Gateway, c.LAN.Bits())) {
				return fmt.Errorf("missing gateway %s", p.Gateway)
			}
			for _, client := range p.clients() {
				line, err = run("ip", append(ns, "ip", "-4", "route", "get", "1.1.1.1", "from", client.String(), "iif", "lan0")...)
				if err != nil || !strings.Contains(line, " dev tsk0 ") {
					return fmt.Errorf("gateway not ready for %s", client)
				}
			}
			rules, err := run("ip", append(ns, "iptables", "-S", "FORWARD")...)
			if err != nil || !strings.HasPrefix(rules, " -P FORWARD DROP ") || strings.Contains(rules, " -A FORWARD -j DROP ") {
				return fmt.Errorf("gateway %s not ready", p.Gateway)
			}
			for _, client := range p.clients() {
				if _, err = run("ip", append(ns, "iptables", "-C", "FORWARD", "-i", "lan0", "-o", "tsk0", "-s", client.String(), "-j", "ACCEPT")...); err != nil {
					return err
				}
			}
		}
	}
	replace := func(remove bool) error {
		if remove {
			info, e := os.Lstat(file)
			if e != nil || !info.Mode().IsRegular() || info.Size() != int64(len(data)) || info.Sys().(*syscall.Stat_t).Uid != 0 {
				return fmt.Errorf("expected original assignment file")
			}
			b, e := os.ReadFile(file)
			if e != nil || string(b) != data {
				return fmt.Errorf("file changed, refusing removal")
			}
			return os.Remove(file)
		}
		tmp, e := os.CreateTemp(dir, ".tsk-stage-*")
		if e != nil {
			return e
		}
		defer os.Remove(tmp.Name())
		_, e = tmp.WriteString(data)
		if e == nil {
			e = tmp.Sync()
		}
		ce := tmp.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
		return os.Link(filepath.Clean(tmp.Name()), file)
	}
	if e = replace(undo); e != nil {
		return e
	}
	reload := func() error {
		if _, err := run("dnsmasq", "--test"); err != nil {
			return err
		}
		if _, err := run("systemctl", "restart", unit); err != nil {
			return err
		}
		_, err := run("systemctl", "is-active", "--quiet", unit)
		return err
	}
	if e = reload(); e != nil {
		if restore := replace(!undo); restore != nil {
			return fmt.Errorf("%v; restore failed: %w", e, restore)
		}
		if retry := reload(); retry != nil {
			return fmt.Errorf("%v; check dnsmasq immediately: %w", e, retry)
		}
		return fmt.Errorf("rolled back DHCP assignments: %w", e)
	}
	fmt.Println("dnsmasq active. Renew client leases and verify the actual gateways.")
	return nil
}
