# Routing and diagnostics in 8.0.0

## Comparing sources

1. Allow two sources of the same named list for the client and select a primary in Receive. Grant this router separate site-check permissions on both peers.
2. Open Route publishing → DNS, site health and statistics. Choose a standby and a domain. Compare now checks both peers concurrently without saving or affecting automatic decisions.
3. Availability remains the default. Two consecutive failures with a healthy standby prefer the standby. Optionally select by response time and save. Rounds run 90 seconds after the last round. Two consecutive wins of at least 20% and 50 ms change the preference. Timing includes the peer round trip and an HTTPS HEAD request from the peer to the site root. This measures responsiveness, not download capacity.
4. Unknown or stale checks and missing standby routes return to normal selection among permitted routes. Preference changes apply on route refresh. Tailscale controls actual prefix availability. Verify the client path separately. Select Off for standby and save to disable the check.

## Reading the results

Show traffic matches original conntrack tuples against active local lists and selected LAN client grants. Counters cover open connections only. Missing byte counters are labelled. Ambiguous matches are excluded. The scan is time bounded and capped at 4 MiB and 16,384 rows. No kernel accounting changes or stored snapshots. A CDN address can serve unrelated sites. Diagnostics separates expected forwarding from observed replies.

Uplinks shows utilization on unambiguously matched IPv4 interfaces. Hourly averages and one-minute peaks reflect actual bytes. Up to one week is retained in RAM until restart. Counter resets and gaps are excluded. After three minutes at 1 MB/s or more, two readings at half the earlier traffic or less trigger a warning if CPU or RAM reaches 90%, or temperature reaches 85 °C. This correlation does not establish an ISP failure.

## After upgrading

Compare profiles, primary and alternate routes, access, tasks, login and peer panel readings. Open the gear menu → Customize menu for compact layout. Read [USB setup](usb-transfer.md) and [rollback](fleet-center.md) before enabling exchange. Pause new jobs and back up settings before reverting to older versions.
