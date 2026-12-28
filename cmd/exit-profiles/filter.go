package main

// All forwarding, filtering, TCP MSS and NAT commands run in the newly
// created namespace. Never enable forwarding on the host. Even there the
// default remains DROP and the only public path goes through tsk0.
func filter(p profile) [][]string {

	commands := [][]string{{"iptables", "-P", "FORWARD", "DROP"}, {"iptables", "-A", "FORWARD", "-j", "DROP"}}
	for _, network := range []string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.168.0.0/16", "224.0.0.0/3"} {
		commands = append(commands, []string{"iptables", "-A", "FORWARD", "-i", "lan0", "-d", network, "-j", "DROP"})
	}
	for _, ip := range p.clients() {
		client := ip.String()
		commands = append(commands,
			[]string{"iptables", "-A", "FORWARD", "-i", "lan0", "-o", "tsk0", "-s", client, "-j", "ACCEPT"},
			[]string{"iptables", "-A", "FORWARD", "-i", "tsk0", "-o", "lan0", "-d", client, "-m", "conntrack", "--ctstate", "ESTABLISHED,RELATED", "-j", "ACCEPT"},

			[]string{"iptables", "-t", "nat", "-A", "POSTROUTING", "-s", client, "-o", "tsk0", "-j", "MASQUERADE"})

	}
	return append(commands, []string{"iptables", "-t", "mangle", "-A", "FORWARD", "-o", "tsk0", "-p", "tcp", "--tcp-flags", "SYN,RST", "SYN", "-j", "TCPMSS", "--clamp-mss-to-pmtu"})
}
