# Disconnects and path changes

[Русский](topology-115.ru.md)

Open **Network map → Disconnects and path changes** and choose **Compare disconnects**. The panel reads local history and up to eight remote panels, two at a time. Each remote router must run version 11.5 or later and grant this node admin and **Map connections** permissions. Viewers can only read local history. This does not require active probes or network changes.

## Reading the report

* Each entry shows the node, observing router and event time in the browser's time zone. **Direct** indicates direct traffic. **DERP** and **Peer Relay** indicate a relayed connection. Switching paths alone does not establish a disconnect.
* Reports from different routers about the same device disconnecting within two minutes count as one incident. The journal keeps each observation. If multiple routers themselves lost connectivity within this interval, their entries are marked separately. Close timing does not prove a common cause.
* The review list highlights nodes with at least two disconnects or at least three path changes observed by a single router within the last 24 hours. Path changes count only between consecutive active samples. A peer must appear offline twice in succession. A router excludes intentional client stops from its own disconnect list.

## Data and limits

The existing minute sampler can miss short events between samples. A profile change or panel restart clears the in-memory path journal. Each router keeps up to 256 peer changes plus up to 32 local disconnects, or 128 with the [event archive](monitor-83.md) enabled. Incomplete history is marked.

Remote reports use pair-specific identifiers, timestamps and transition types. No names, IP addresses or local incident details are sent. The panel displays only shared devices. If reports are missing, check permissions, panel versions and clock synchronization. Reports with over one minute of clock skew are rejected. The browser clears the comparison after a minute. Request it again to refresh.
