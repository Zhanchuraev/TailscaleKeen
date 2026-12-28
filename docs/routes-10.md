# TailscaleKeen 10 routing

Append each fragment below to your panel URL. Existing profiles keep their current behavior. Each new option requires an explicit selection.

## Domain publishing · `#publish`

Open a list on the DNS routes tab. Select the router's default egress and check “Include domain IPv6 addresses from DNS (AAAA)”. Static IPv6 remains a separate choice. Existing static IPv6 lists continue using only A for hostnames until you enable AAAA.

The router needs working external IPv6 and public addresses. The panel checks for conflicts with connected and advertised prefixes. AAAA adds host routes (/128). Other sites may share those addresses. Withdrawing a DNS answer leaves an independent static advertisement intact. Confirm route approval and recipient permissions on the controller.

## Network priority · `#path-choice`

For example, Tailscale carries `10.3.0.0/16` and ZeroTier carries `10.3.2.0/24`. The Router action changes the path only for the router itself in `10.3.2.0/24`. Enter a reachable address inside that smaller network. Check the path before confirming. An unconfirmed trial rolls back. The preference becomes inactive if the original pair changes.

Only unambiguous private IPv4 routes from /16 to /32 are eligible. Local or competing more specific routes prevent a choice. LAN client preferences still require matching prefixes.

## Device access · `#lan-access`

1. Select per-device mode and a client with verified IPv4 and MAC.
2. Open IPv6 / 4via6, enter its stable IPv6 address on the same bridge, and select up to 16 active routes. For 4via6, select an existing site-specific advertisement and use the translated IPv6 addresses.
3. Review and confirm. Port and schedule constraints also apply to this address and MAC. Other LAN addresses, including temporary client addresses, cannot use Tailscale for these selected destinations.
4. To remove an assignment, clear the selections, review and confirm.

Requirements include LAN IPv6, forwarding, NDP, table 52 routes via OpkgTun, free IPv6 priority 67, `ip6tables-restore` with test support and IPv6 MASQUERADE. Review grants when switching networks or site assignments. These grants follow destination prefixes independently of the remote node's identity.

## Lab checks

* Use an isolated network with alternate management access, a test domain with A and AAAA records, and two LAN clients. Compare previews before and after enabling AAAA. Verify rejection of a private AAAA.
* Repeat the nested example. Compare `ip -4 route get 10.3.2.8` and `ip -4 route get 10.3.1.8` before, during and after cancelling the trial. The latter must keep its path.
* For IPv6 compare `ip -6 rule show`, `ip -6 route show table 52` and counters in `ip6tables -L TSKL6_FWD -nv`. Test the chosen destination from both clients, existing LAN access and rule removal. After errors compare live state with the original snapshot.

## Internet egress · `#exit`

One active [Tailscale profile](https://github.com/tailscale/tailscale/blob/main/ipn/prefs.go) selects one exit node. Simultaneous exits require independent instances with separate identities, state, sockets and isolated routing. The panel does not install additional services. Subnet priority changes leave the exit node selection alone.
