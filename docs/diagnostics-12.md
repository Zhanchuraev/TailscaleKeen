# Network map and connection history

## Compare sites

Open **Network map → Disconnects and path changes → Compare disconnects**. Viewers can read the local timeline. To include a remote panel, its owner must grant your router administration and Map connections permissions under **My routers**. Upgrading does not change permissions.

The site table compares receive and send rates from this router to each available site. These are averages of observed usage from the last hour of minute counters. The table shows how many seconds contributed to each rate. Missing intervals and counter resets are excluded. Zero means no measured traffic. A dash means no data. Select up to four monitoring targets in **Network health → History** for latency and the percentage of unanswered probes. The number after the slash is the number of TSMP attempts. Comparison starts no speed tests or additional TSMP probes.

The 24-hour disconnect count groups observations of one device from different routers within two minutes. Transitions between Direct, DERP and Peer Relay do not count as disconnects. Filter the timeline by observer and event type.

## Where to start

- When several observers lose one device together, check that device and its network connection.
- When multiple routers themselves disconnect together, check their shared network and control server reachability.
- For local outages, guidance uses evidence from the time of the event. Signals include authentication issues, uplink loss, client startup, DNS and DERP warnings. High load alone or a gap in observations does not prove a failure.

Confirm the suspected location independently. Results cover the last 24 hours, currently visible peers and available reports. Up to 32 remote panels are queried two at a time with a one-minute overall deadline. Partial results are flagged. Refresh the comparison after one minute. Map permission shares only coded events and path types. Counters and local incident clues stay on the observing panel.

## Keep events through reboots

1. In **Network health → History**, enable saving samples on Entware storage.
2. Enable **Keep 24 hours of map history across restarts** and confirm. The setting is specific to this network and router. Repeat on each site where persistence is needed.
3. Reopen the comparison after a restart. The restored record count appears above the summary and in History settings.

By default the journal stays in memory. An independent archive holds up to 256 peer disconnects and path changes plus 128 local disconnects. It stores times, codes and states without names or IP addresses. A separate 30-day archive option retains detailed disconnect evidence. Per-device minute rates start accumulating again after restart.

The panel checkpoints roughly every 15 minutes, at hour boundaries and on clean shutdown. Intact unchanged files are not rewritten. Sudden power loss can discard recent events. Invalid archives are skipped. The panel never infers a disconnect or route transition during downtime. Turning off persistence deletes the network’s map archive while leaving the live log in memory.
