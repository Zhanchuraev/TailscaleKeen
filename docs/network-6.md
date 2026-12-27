# Subscriptions and DNS in TailscaleKeen 6

Open **Route publishing** as the owner. Settings belong to the current router profile. An upgrade preserves the router's built-in rules and remote grants.

## Import and scheduling

1. Supply a public HTTPS URL with no credentials, query string or redirects. TXT accepts one entry per line up to 512 KiB. For GeoSite or GeoIP, choose a local .dat file or a URL up to 48 MiB and enter a single group code.
2. Review the draft. The importer supports the [V2Fly format](https://github.com/v2fly/v2ray-core/blob/master/app/router/routercommon/common.proto). Both RootDomain and Full become list domains and may also match subdomains. The importer skips regular expressions, string patterns, private and overbroad prefixes. Public IPv4 accepts /14 through /32. IPv6 can be stored. Inverted GeoIP groups are rejected.
3. Review the list and egress policy before publishing. Some sites share IPs. Recipients can only use routes that have been approved and granted.
4. To replace a published list from TXT, choose a 1, 6 or 24 hour interval. Publish an exact copy, then confirm the link separately. This trusts the source to change entries. After a manual edit or a failed apply, review the binding and confirm again. A failed download preserves the previous entries. Geo and router exchange refresh drafts only.
5. For time-limited publishing, schedule the list in Automation. Review overlapping jobs before enabling URL replacement.

## Source selection

Allow two routers for the same list and set a primary. On each source, explicitly grant HTTPS checks to the controlling administrator node. Select the standby and a public hostname without a path. Both routers receive that name. Each tests the root URL using HEAD from the router. Some sites reject HEAD. This check does not measure throughput or replicate an individual LAN policy.

The panel waits 90 seconds between rounds. Two consecutive primary failures with two successful standby responses (HTTP 200–399) select the standby. Two primary successes restore priority. Unknown or stale results and restarts revert to configured priority. Selection applies only to allowed routes. Probe state lives in memory.

## Resolver and journal

Add a suffix, server and public IP address. For example, `.`, `tls://dns.google` and `8.8.8.8` serve as a catch-all. DoH requires a path such as `https://dns.google/dns-query`. Certificate validation uses the hostname. The longest suffix at a label boundary wins. Missing rules refuse the query.

Check listeners after enabling the resolver. It defaults to `127.0.0.1:42587` over UDP and TCP. LAN clients need a known IP and MAC pair under device access. DNS on this port does not bind to Tailscale. Check the listener status for conflicts. Port 53, DHCP, stock DNS and AdGuard Home settings stay unchanged. For AdGuard running on the same router you can set the loopback address and port as an upstream manually. The journal will show the forwarder's address.

The website test uses the system resolver. The DNS server in its report indicates a matching rule. To exercise the listener directly use `dig @127.0.0.1 -p 42587 example.org`. Counters measure list DNS requests, not website visits or bytes. The last 128 requests are kept in memory only if logging is enabled. Clearing history, changing settings or restarting the service discards it.

To revert, disconnect subscriptions, probes and DNS. Restore the original upstream on manually configured clients. Restore already applied list changes from a verified backup.
