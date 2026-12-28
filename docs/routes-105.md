# Network priority and independent exits

## Overlapping Tailscale and ZeroTier routes

Open **Network priority**. Select the router, LAN clients or a group for private IPv4 /16–/32 routes. When Tailscale offers `10.44.0.0/16` and ZeroTier offers `10.44.2.0/24`, only traffic to `10.44.2.0/24` changes. The same applies with the two roles reversed. The rest of the /16 keeps its original route.

1. Under Device access, grant the client its original Tailscale subnet. A client requires an IPv4 address, MAC and bridge. A preference adds no permissions. Individual preferences override inherited ones.
2. Select the overlap and choose Router or LAN clients. Choose a network and a host in the narrower subnet that responds to ping. Optional client failover checks both paths.
3. Preview, start a trial, check from the client and confirm within 45 seconds. Failed checks, timeout or panel restart cancel a trial. The forwarded lookup and ping from the router cannot prove that ZeroTier has a return path to the client. Configure that separately.
4. Saved preferences are bound to the exact pair. If it changes, remove the inactive preference and repeat the trial.

Router-originated traffic also supports locally assigned IPv6 ULA `fd00::/8`, prefix lengths /48–/128, excluding Tailscale and 4via6 addresses. This requires `ip -6 rule`, `suppress_prefixlength` and `ping6`. It does not test ISP IPv6 availability. Local overlaps, more specific routes, ambiguous paths or conflicting third-party rules may block a selection. Marked traffic keeps the router's policy.

## Simultaneous Exit Nodes

This is an experimental option for a separate wired Linux computer on a trusted LAN. The panel only exports JSON. Each client uses a different gateway address on that computer with its own `tailscaled` process, network namespace, Unix socket, keys and registration. Nothing starts automatically or switches the router's existing Tailscale exit. Start with one test client.

**Scope.** Only public IPv4 is forwarded. Add explicit routes via the original gateway first if you need other private networks. Client DNS and IPv6 settings stay unchanged, so IPv6 may go directly. A source IPv4 check is suitable only on trusted LANs and cannot prevent address spoofing. Save the original client settings. When a process stops, clients using that gateway lose connectivity until their gateway is restored.

### Prepare

- Use a separate Linux host with root access, Ethernet supporting multiple MAC addresses on its switch port, macvlan, network namespaces, TUN and conntrack. Install `iproute2`, `iptables` with MASQUERADE and TCPMSS, `sysctl`, `arping` from iputils, `tailscale` and `tailscaled`. The LAN router must provide DNS. The helper does not install dependencies.
- Under **Network priority → Multiple Exit Nodes for LAN clients**, enter the Linux interface, LAN network /16–/29 and router address. Enter the HTTPS server origin for Headscale or leave it blank for Tailscale. Do not enter credentials.
- Reserve stable client IPs and unused gateway IPs outside the DHCP pool. Enter up to 16 profiles per plan, one per line. The three IPv4 addresses are the LAN client, new gateway and approved Exit Node.

```text
192.168.10.20 192.168.10.240 100.64.0.2
192.168.10.21 192.168.10.241 100.64.0.3
```

Replace these examples with your own addresses. Download `exit-profiles.json`, copy it to Linux and inspect the values. Both Exit Nodes must be online and available to the new identities.

### Run and verify

In the root of the reviewed source release on Linux, use the Go version from `go.mod` to build and check the plan as a regular user.

```sh
go build -mod=vendor -o exit-profiles ./cmd/exit-profiles
./exit-profiles check exit-profiles.json
```

Run the first profile in a dedicated terminal. Register the new node using the link shown there. Keep the link private. Wait for `Ready`, then set the default IPv4 gateway on client `192.168.10.20` to `192.168.10.240`. Check the client's external IPv4 with a trusted external service and compare it with the selected exit.

```sh
sudo ./exit-profiles run exit-profiles.json 192.168.10.240
```

Run the second command in another terminal. Register the second node and wait for `Ready` before setting the gateway on `192.168.10.21` to `192.168.10.241`.

```sh
sudo ./exit-profiles run exit-profiles.json 192.168.10.241
```

`Ready` confirms the selected online exit in Tailscale status and a kernel lookup from the client IPv4 through the tunnel. This check repeats every 15 seconds. The helper exits on failure. Verify actual internet access on each client separately.

### Rollback

Restore the original gateway or DHCP on the client first. Press Ctrl+C in the corresponding terminal. The helper stops the separate process and removes its namespace. Registration state stays in a private directory under `/var/lib/tsk-exits/` for reuse. Revoke retired nodes in your network administration console. After a hard crash inspect `ip netns list` and `/etc/netns/`. The helper refuses to reuse an existing namespace or configuration directory.

See [Tailscale CLI](https://tailscale.com/docs/reference/tailscale-cli), [tailscaled](https://tailscale.com/docs/reference/tailscaled), [network namespaces](https://man7.org/linux/man-pages/man8/ip-netns.8.html) and [macvlan](https://man7.org/linux/man-pages/man8/ip-link.8.html).
