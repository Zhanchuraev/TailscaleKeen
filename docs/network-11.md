# Network preference and route diagnostics in TailscaleKeen 11

[Русский](network-11.ru.md)

Upgrading preserves network policy and grants. The panel owner starts cross-router checks on demand. Diagnostics do not change routes or switch Exit Nodes.

## IPv6 preference for LAN clients

1. In Device access, choose a client with a known MAC and LAN segment. Enter its stable IPv6 address and explicitly grant the relevant Tailscale prefix. An IPv4 grant alone does not grant IPv6 access.
2. Open Network preference and choose LAN clients next to an overlap between Tailscale and ZeroTier. Select the individual addresses. The rules bind to IPv6, MAC and bridge. Future group members and temporary IPv6 addresses do not inherit them.
3. Choose a network and an IPv6 address in the intersection that answers ping. For automatic failover it must respond on both paths. The panel checks the MAC in the IPv6 neighbor table. If missing, generate ordinary traffic from the device and refresh.
4. Preview the change, run the trial and check access from the device itself. Confirm within 45 seconds. Cancellation, failed checks, panel restart or expiry trigger rollback. Use Router default to remove a saved preference.

Supported destinations are locally assigned ULA prefixes within `fd00::/8`, /48–/128, excluding the Tailscale and 4via6 address space. A nested overlap affects only the narrower subnet. Preferences apply only to unmarked traffic. The panel checks the kernel path for the client and pings from the router. Verify the return route through ZeroTier, firewall policy and connectivity from the client. A ZeroTier handoff keeps the client’s port and schedule limits, then returns control to the router firewall. The panel does not add ZeroTier NAT.

This requires `ip -6 rule` with `suppress_prefixlength` and `ping6`. ZeroTier handoff also requires an active IPv6 device-access chain and `ip6tables-restore --test`. Local ULA routing works independently of ISP IPv6 support. [Other preference options](routes-105.md)

## Compare paths and detect loops

Open Diagnostics → Paths from multiple routers → Load routers. The panel reads settings from up to eight routers including itself, two at a time. It checks selected Exit Nodes for cycles such as A → B → C → A. Unreachable routers and unconfirmed settings are excluded. Results cover the checked portion of the network and expire in one minute.

**Private subnet.** Pick an active route advertised by a peer. Select the routers to check and click Compare paths. By default only the local router is checked. Remote sources require the admin role, map connections and active peer connectivity permission.

- Each source checks the advertisement, route acceptance and kernel lookup for a sample address in the prefix. A Tailscale ping measures connectivity to the advertising peer. The sample LAN address receives no packets.
- Select the advertising router too to check its forwarding path for traffic from the local panel. If the selected outgoing interface is the same tunnel the packet entered, the panel flags a possible loop. Review route advertisements and priorities before changing settings.
- More specific routes, another winning interface, disabled route acceptance and unavailable data are reported separately. An answering peer does not prove a specific service behind it is accessible.

**HTTPS site.** Enter a domain without protocol or path. The selected routers with website-check permission receive the name and test it from their own connection. Compare resolved addresses, interfaces and HTTP status. CDNs may return different addresses.

## Diagnose an unavailable website

Diagnostics → HTTPS site response shows details for one router. It separates DNS failures, unreachable networks, connection refusal, resets, timeouts and certificate validity, name or trust errors. HTTP hints cover authentication, permission errors, rate limits and server failures.

The probe sends HEAD to `https://domain/` without credentials, downloading a page or following redirects. Only public addresses are eligible. A transient failure before sending the request can trigger one retry. Some sites reject HEAD while allowing a browser request. Use Check route to inspect a particular client’s policy as well.
