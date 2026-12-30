// Command exit-profiles is a standalone, opt-in Linux LAN gateway helper.
// There is no invocation path from the panel, installer or router startup.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
)

type profile struct {
	Members []netip.Addr `json:"members,omitempty"`
	Backup  netip.Addr   `json:"backup,omitzero"`
	Client  netip.Addr   `json:"client"`
	Gateway netip.Addr   `json:"gateway"`
	Exit    netip.Addr   `json:"exit"`
}

type config struct {
	Parent   string       `json:"interface"`
	LAN      netip.Prefix `json:"lan"`
	Router   netip.Addr   `json:"router"`
	Server   string       `json:"server"`
	Profiles []profile    `json:"profiles"`
}

func readConfig(r io.Reader) (config, error) {
	var c config
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || d.Decode(new(any)) != io.EOF {
		return c, fmt.Errorf("invalid profile JSON")
	}
	if !regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9._-]{0,14}$`).MatchString(c.Parent) || c.Parent == "lo" {
		return c, fmt.Errorf("choose a wired LAN interface")
	}
	if c.Server != "" {
		u, err := url.Parse(c.Server)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || strings.ContainsAny(c.Server, "#\t\r\n ") {
			return c, fmt.Errorf("server must be an HTTPS origin")
		}
	}
	if !c.LAN.Addr().Is4() || !c.LAN.Addr().IsPrivate() || c.LAN.Bits() < 16 || c.LAN.Bits() > 29 || c.LAN != c.LAN.Masked() || len(c.Profiles) == 0 || len(c.Profiles) > 16 {
		return c, fmt.Errorf("expected a private /16 to /29 LAN and 1 to 16 profiles")
	}
	used := map[netip.Addr]bool{}
	accept := func(a netip.Addr) bool {
		if !c.LAN.Contains(a) || !c.LAN.Contains(a.Next()) || a == c.LAN.Addr() || used[a] {
			return false
		}
		used[a] = true
		return true
	}
	if !accept(c.Router) {
		return c, fmt.Errorf("invalid LAN router")
	}
	pool := netip.MustParsePrefix("100.64.0.0/10")
	for i, p := range c.Profiles {
		if !accept(p.Client) || !accept(p.Gateway) || !pool.Contains(p.Exit) || len(p.Members) > 31 || p.Backup.IsValid() && (!pool.Contains(p.Backup) || p.Exit == p.Backup) {
			return c, fmt.Errorf("profile %d: duplicate or invalid address", i+1)
		}
		for _, addr := range p.Members {
			if !accept(addr) {
				return c, fmt.Errorf("profile %d: duplicate or invalid group address", i+1)
			}
		}
	}
	return c, nil
}

func (p profile) clients() []netip.Addr { return append([]netip.Addr{p.Client}, p.Members...) }
func (p profile) alternate(active netip.Addr) netip.Addr {
	if active == p.Exit {
		return p.Backup
	}
	return p.Exit
}
func (p profile) name() string {
	a := p.Gateway.As4()
	return fmt.Sprintf("tsk-%x", a)
}

// Do not create the first namespace until every gateway passes preflight.
func checkPlan(c config, check func(config, profile) error) error {
	for _, p := range c.Profiles {
		if err := check(c, p); err != nil {
			return fmt.Errorf("gateway %s: %w", p.Gateway, err)
		}
	}
	return nil
}

func execute(args []string) error {
	dhcp := len(args) == 3 && (args[0] == "dhcp-plan" || args[0] == "dhcp-apply" || args[0] == "dhcp-undo")
	if !dhcp && !(len(args) == 2 && (args[0] == "check" || args[0] == "preflight" || args[0] == "run-all") || len(args) == 3 && args[0] == "run") {
		return fmt.Errorf("usage: exit-profiles check FILE | exit-profiles preflight FILE | exit-profiles run FILE GATEWAY_IP | exit-profiles run-all FILE | exit-profiles dhcp-plan|dhcp-apply|dhcp-undo FILE CLIENTS")
	}
	f, e := os.Open(args[1])
	if e != nil {
		return e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Size() > 16384 {
		return fmt.Errorf("expected a regular file up to 16 KiB")
	}
	c, e := readConfig(io.LimitReader(f, 16385))
	if e != nil {
		return e
	}
	if dhcp {
		pairs, e := os.Open(args[2])
		if e != nil {
			return e
		}
		defer pairs.Close()
		st, e := pairs.Stat()
		if e != nil || !st.Mode().IsRegular() || st.Size() > 32768 {
			return fmt.Errorf("expected a regular client list up to 32 KiB")
		}
		data, e := dhcpConfig(c, io.LimitReader(pairs, 32769))
		if e != nil {
			return e
		}
		if args[0] == "dhcp-plan" {
			fmt.Print(data)
			return nil
		}
		return changeDHCP(c, data, args[0] == "dhcp-undo")
	}
	fmt.Printf("LAN %s on %s via %s, control %s\n", c.LAN, c.Parent, c.Router, map[bool]string{true: "Tailscale", false: c.Server}[c.Server == ""])
	for _, p := range c.Profiles {
		fmt.Printf("%v -> %s (%s) -> %s", p.clients(), p.Gateway, p.name(), p.Exit)
		if p.Backup.IsValid() {
			fmt.Printf(" / backup %s", p.Backup)
		}
		fmt.Println()
		if args[0] == "run" && args[2] == p.Gateway.String() {
			ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer cancel()
			return launch(ctx, c, p)
		}
	}
	if args[0] == "preflight" || args[0] == "run-all" {
		if e := checkPlan(c, inspectHost); e != nil {
			return e
		}
	}
	if args[0] == "preflight" {
		fmt.Println("Local prerequisites found. No traffic sent. Verify DHCP exclusions, switch support and Exit Node access before assigning gateways.")
		return nil
	}
	if args[0] == "run-all" {
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		done := make(chan error, len(c.Profiles))
		for _, p := range c.Profiles {
			go func() {
				e := launch(ctx, c, p)
				if e != nil {
					fmt.Fprintf(os.Stderr, "gateway %s: %v\n", p.Gateway, e)
				}
				done <- e
			}()
		}
		var result error
		for range c.Profiles {
			if e := <-done; e != nil {
				result = e
			}
		}
		return result
	}
	if args[0] == "run" {
		return fmt.Errorf("gateway is not in this plan")
	}
	return nil
}
func main() {
	if err := execute(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
