# Smart exit selection

[Русский](smart-exit.ru.md) · [Guide](../README.md)

Under **Internet access → Exit node failover**, you can configure an ordered list or let the router compare link quality. Smart selection stays off after an upgrade.

1. Select an online external exit node as the primary. A router advertising itself as an exit must first stop advertising that role.
2. Add one to four available, approved backups. Order them by preference. Equal scores favor the primary and then the first backup in the list.
3. Enable **Smart exit selection**, review the list and confirm. This mode replaces automatic return to the primary. Only the listed nodes are considered.
4. **Exit quality** shows the measurements to each peer. The router checks internet access separately through the selected exit. Switching can interrupt connections.
5. Disable failover to keep the current exit fixed. Manually selecting a different exit also cancels the rule.

## How the router decides

- About once a minute the router uses the local client to send one TSMP probe per available candidate with a three-second reply timeout. An unavailable local API does not count as packet loss. Only fresh measurements are used. The quality window is held in memory.
- The score is the median latency in milliseconds plus 100 for each missed reply among the last five probes. Lower is better. A candidate is skipped if any of the latest three probes timed out, more than one of five was lost, or the latency range exceeds both 80 ms and the median.
- When internet access is working, both paths need five measurements. A candidate must win by at least 20 points and 20% for two consecutive rounds. After a switch, optimization waits ten minutes.
- After three confirmed failures the router can use a stable candidate with three measurements without waiting for the optimization interval. Without a reliable alternative, the router keeps the existing selection. It never clears the exit to use the direct WAN. An unconfirmed route or failed DNS lookup alone is insufficient to trigger failover.
- Following a switch, the router verifies the selected peer and makes a fresh IPv4 HTTPS connectivity check through the tunnel. The existing probes use www.gstatic.com and cp.cloudflare.com and expect HTTP 204. An unsuccessful trial triggers an attempt to restore the previous available exit. If that peer is unavailable, the router waits for three confirmed failures before comparing other candidates again. A failed trial excludes that candidate for 30 minutes. The limit is six attempts per hour, with rollback still allowed at the limit.
- Rules are bound to a login profile, controller and stable node IDs. Scores restart after a panel restart. An uncertain switch requires verification. The command is never blindly repeated.

## Separate exits for LAN devices

A single active profile in the standard tailscaled client selects one exit node. Some devices can use the policy for that exit while others keep their ordinary policies. Using two exits simultaneously requires independent gateways, for example two routers with separate clients and routing policies. The panel does not create an additional daemon or automatically change LAN access. Check the external address and LAN access from each affected client separately.

See [Tailscale 1.106.6 preferences](https://github.com/tailscale/tailscale/blob/v1.106.6/ipn/prefs.go#L76-L100), [CLI options](https://tailscale.com/docs/reference/tailscale-cli) and [exit nodes](https://tailscale.com/docs/features/exit-nodes).
