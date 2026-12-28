# Routing between sites, groups and list sources

[Русский](routing-82.ru.md) · [Guide](../README.md)

Stage 8.2 ships in 8.4.0. Updating the panel preserves existing rules. Site links require explicit setup.

## Connect two sites

1. Update both panels and grant management access to the controller on each remote panel. Check IPv4 forwarding, administrative access and return routes.
2. In **My routers → Batch settings → Connect two sites · Site-to-Site**, choose distinct routers and their attached, non-overlapping private IPv4 subnets, such as `192.168.10.0/24` and `192.168.20.0/24`.
3. Review both changes. Each router will advertise its own subnet, accept **all approved routes** and disable SNAT **for all subnets**. Existing advertisements remain. The wizard leaves Exit Node, LAN gateways and server approvals alone.
4. Start the trial. Each changed router has its own rollback timer of up to 120 seconds. Check client reachability in both directions before confirming. Unconfirmed trials revert automatically.
5. Confirmation runs sequentially. If connectivity fails during confirmation, inspect both panels under **Routers → Manage** and use change history to undo a confirmed side if necessary. Check subnet approvals and client grants separately.

## Group preferences

For a matching Tailscale and ZeroTier subnet, open **Network priority → LAN clients**. Under **Apply preference**, choose a group, a preferred path and a test address within that subnet. Enable failover if needed. Confirm within 45 seconds.

- Rules use exact group names in the current network. Review preferences after a rename and before reusing a group name.
- Only clients with an existing grant, matching IP, MAC, bridge and subnet access qualify. A device preference takes precedence. Clearing it can restore a group preference.
- A membership change during the trial requires a fresh review. After confirmation, eligible new members inherit the preference. Up to 16 group bindings and 64 active path selectors are supported. Check effective paths when capacity is reached.

## Up to eight sources per list

Set a preferred source for a matching list in Receive and grant HTTPS checks on the participating routers. Under **Choose source by site availability**, select a backup and up to six additional sources, then enter one to three comma-separated domains. Every site must respond. An unavailable check or missing permission does not establish a site failure.

The next round starts roughly 90 seconds after the previous one ends. Selection normally follows availability in the chosen order. **Select by response time** uses the average of peer round trips plus site response times. To replace a healthy path the same candidate must win twice in a row by at least 20% and 50 ms.

## Speed selection

1. On each source grant **Website checks** to the controller router. Under **Route publishing → DNS, site health and statistics** enable **Allow download samples from this router** and save. This allows sampling for all nodes already granted website checks.
2. In the same section on the receiving router place a site with a substantial home page first. Enable **Select by download speed**, then use **Compare now**. Comparison leaves routes unchanged.
3. Review results by domain number and save. Switching away from a healthy source requires two consecutive wins by at least 20%.

The source requests the first site's home page over HTTPS, up to 128 KiB per sample and eight samples per minute per router. Timing starts when the HTTPS request is sent. Redirects, bodies under 4 KiB and missing permissions give no estimate. Further sites use HEAD requests. Consider traffic costs. Actual video throughput and paths used by LAN clients can differ.

## Publishing IPv6

Enter public /32–/128 IPv6 prefixes and select **Advertise listed IPv6 addresses and networks** in the list editor. Existing lists retain their previous behavior until selected. Use router default egress for both the rule and overall egress. Enable the rule, review advertisements, confirm and check route approval on the controller.

The panel requires a global address and main IPv6 default route on the same external interface. It rejects overlaps with local and learned networks. Route tables alone do not prove internet connectivity. Leave the option off with IPv4-only providers.

The Tailscale client accepts approved subnets through its regular route acceptance setting. **Receive** shows active sources reported by the controller. DNS resolution for lists, LAN device filters and per-list policy egress are still IPv4-only. An active profile has one [ExitNodeID](https://github.com/tailscale/tailscale/blob/main/ipn/prefs.go) for the entire client.
