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

Set a preferred source for a matching list in Receive and grant HTTPS checks on the participating routers. Under **Choose source by site availability**, select a backup and up to six additional sources, then specify the test host.

The site root is checked roughly every 90 seconds. Selection normally follows availability in the chosen order. **Select by response time** counts the peer round trip plus the response from the site. To replace a healthy path the same candidate must win twice in a row by at least 20% and 50 ms. An unreachable panel alone cannot establish that the site failed. This check measures responsiveness for one address. Video throughput can vary independently.
