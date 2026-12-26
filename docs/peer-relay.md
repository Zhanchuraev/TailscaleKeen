# Using the router as a Peer Relay

[Русский](peer-relay.ru.md) · [Guide](../README.md)

Open **Network health → Peer Relay**. The router can forward encrypted traffic between devices when a direct connection fails. DERP remains available when no suitable relay is reachable. Subnet routes and exit node settings stay unchanged. Installing the panel does not start a relay. [How Tailscale selects a path](https://tailscale.com/docs/features/peer-relay).

## Set up the relay

1. Check that the router and both clients run Tailscale 1.86 or newer with Peer Relay support. For Headscale, verify that your build supports `grants` and distributes the capabilities. The [Headscale tracker](https://github.com/juanfont/headscale/issues/2841) lists the 0.29.0 milestone. Early builds had a [relay visibility issue](https://github.com/juanfont/headscale/issues/3256).
2. Select **Check server grants**. With no prior selection, the panel selects the peers currently allowed to request relay allocations. Choose just the intended sources. The checkboxes edit a draft.
3. If needed, use **Copy rule** and add the object to the policy’s `grants` array. Use **Access rules** for Headscale if available for writing, or the policy editor in the Tailscale admin console. Review existing grants, especially wildcards. Adding a narrow grant leaves broader grants in force. Relay permission is separate from network access between clients.
4. Check again after saving the policy. The panel checks `tailscale.com/cap/relay` using local WhoIs for every visible peer, including offline devices. Startup requires at least one source and an exact match between the selection and observed grants. This check cannot cover invisible nodes or future policy changes.
5. Choose an unused UDP port such as `40000` that both clients can reach. After confirmation Tailscale binds to all interfaces. Review current firewall rules and WAN exposure before starting. The panel leaves NAT, firewall rules and static relay endpoints untouched. If static endpoints are already configured, use the CLI to start the relay.

## Verify and stop

Refresh the tab while traffic is flowing. **In current sessions** totals the bytes and packets sent by the two clients in each open session. **Relay counters** shows all forwarding through this router across IPv4 and IPv6 since the counters began. A restart can reset them. The network map shows the router’s own traffic via other relays. To check a specific connection, look for `peer-relay` in `tailscale status` on the client. A direct connection can leave the relay idle. [Tailscale metrics implementation](https://github.com/tailscale/tailscale/blob/v1.106.6/net/udprelay/metrics.go).

The panel rechecks grants and listener status after starting. If verification fails it attempts to disable only the newly added port in the same profile. For an unconfirmed result, refresh and check `tailscale debug peer-relay-sessions`. Stop the role before changing the port. Stopping closes existing sessions and clients select another path. To revoke access, edit the server policy separately.

To stop manually on the intended profile, run `tailscale set --relay-server-port=` with the value empty. [Zero enables a random port](https://github.com/tailscale/tailscale/blob/v1.106.6/cmd/tailscale/cli/set.go).
