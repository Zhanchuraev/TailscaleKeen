# Network priority

[Русский](path-choice.ru.md)

Open **Network priority** to compare routes installed in Tailscale table 52 with routes using a ZeroTier interface in the main table. The comparison includes nested prefixes and IPv6 when available. It reflects the kernel on this router. Unapproved Headscale advertisements and routes on other devices may be absent.

## Test one preference

1. Choose **Edit** beside a matching subnet. Select Tailscale or ZeroTier. For an existing preference, **Router default** removes the override.
2. Enter an address of a known host inside that subnet. Choose a host that answers ICMP on both networks. If two locations use identical addresses, confirm the identity of the destination independently.
3. **Preview** reads the current interface and sends a ping. No routing changes occur during preview. A preview expires in one minute and is bound to this session and the inspected state.
4. Choose **Try on router**. The server verifies the selected interface and pings the host again. Check access to your application before choosing **Keep route**. A ping alone cannot verify the application or the host's identity.
5. Choose **Cancel** to restore the previous preference. A failed trial check or missing confirmation within 45 seconds triggers rollback. Closing the tab leaves the timer running on the router. The watchdog checks about every four seconds, so cleanup may follow the deadline by a check interval and command timeouts.

## Scope and recovery

- Initially disabled. Only **unmarked connections originating on this router** are eligible. Forwarded LAN traffic, policy-marked connections, ACLs, netfilter and advertisements are unchanged. Table 52 and the main table stay intact.
- Matching private IPv4 prefixes from /16 to /32 can be selected when routing is unambiguous. Local overlap, extra more-specific routes, duplicate destinations and a changed ZeroTier device block selection. Nested or public networks and IPv6 are for inspection. Default routes are omitted.
- The [Linux policy routing rule](https://man7.org/linux/man-pages/man8/ip-rule.8.html) uses priority 6, destination prefix, `iif lo` and mark zero. `suppress_prefixlength` excludes less specific routes in the selected table. Firmware must support these selectors. An unrelated priority 6 rule of the form `from all to prefix lookup number` only blocks overlapping destinations. An ambiguous or global rule blocks all changes. The panel never flushes the table or deletes by priority alone.
- Up to 64 saved preferences and 1,024 displayed overlaps. Incomplete scans prevent new trials. Keep Tailscale online with route acceptance enabled. If the Tailscale profile changes or a required route disappears, periodic reconciliation suspends the preference. The panel restores eligible preferences when both paths return. **Forget preference** removes an inactive entry after the rule is gone.
- During a trial a local watchdog tests connectivity. After confirmation it checks route availability about every 30 seconds without continuous pings. A saved preference is not a permanent host failover monitor. Use a separate management path when testing. The watchdog requires a running panel, a working `ip` tool and writable state storage.
- The panel journals preferences and pending changes in `path-choices.json` in its private state directory. A normal stop removes owned kernel rules. An interrupted trial is discarded on the next service start. After a crash without restart, temporary rules may remain until the service starts or the router reboots. Avoid manually removing the journal while rules exist.
