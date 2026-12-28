# Monitoring and network map

[Русский](monitor-83.ru.md)

The panel samples the local client once a minute even when the browser is closed. Times use the browser’s time zone. By default, visibility and disconnect records stay in RAM for the current network profile until the panel restarts or changes networks.

## Keep events across restarts

1. In **Network health → History**, enable **Save history to storage**.
2. Enable **Keep disconnects and device visibility for 30 days** and confirm storage on the Entware drive. Each network requires separate consent.
3. In **Events**, filter visibility changes by day, week or all available history. In **Diagnostics**, expand earlier records below disconnects in the selected period.

The archive holds up to 2,048 visibility changes and 128 disconnects over 30 days. It stores times, short device codes and failure signals without names, IP addresses or raw client warnings. Restored records use names from the current peer list. Search by code for missing devices. The panel does not infer a recovery time during a restart.

Checkpoints run with numeric history about every 15 minutes and at clean shutdown. Sudden power loss can discard the latest changes. **History** displays the restored event count and archive errors. Turning off event storage deletes this log from the drive. Turning off general storage also removes numeric history. Disable event storage before downgrading to a panel without this feature.

## MON-05. Process memory growth

Open **Network health → History → Process memory growth**. The panel and `tailscaled` each have four hourly medians of resident memory (RSS), oldest first. The rolling four-hour window is independent of the chart scale.

- Each hour needs 45 or more usable minute samples. A new daemon process or a sampling gap over 100 seconds resets the window. Failed reads, counter resets and an offline client do not produce zero readings.
- The panel compares hourly load medians. Router CPU can vary by 10 percentage points and client CPU by 5 points. For online peers, client-reported primary routes and combined receive and transmit rates, tolerance is 25% of the smallest median or 2 peers, 4 routes and 128 KiB/s respectively, whichever is greater.
- An RSS increase of at least 256 KiB per step, 8 MiB overall and 20% overall raises a warning under **Events**. Prometheus exposes the alert count under `kind="rss_growth"`.
- Missing data or a load change suspends evaluation and clears the current warning without reporting a recovery. Cache growth can resemble a leak. Review subsequent samples and process logs. The panel does not restart services.

## MON-14. Device visibility history

Open **Network health → Events**. Search by name or short node code and filter by change type. The code distinguishes devices with identical names.

The first complete list sets the baseline. Two consecutive samples confirm an appearance, disappearance, change to online or offline, or key expiry. Entries show the first observation time and how long the previous state was observed. Visibility rules can hide devices. These events cannot establish user sign-in, sign-out or removal from the controller.

Without event storage, the panel retains up to 512 changes over seven days. It shows observation gaps and an eviction count. Failed reads, incomplete or duplicate lists, over 1,024 peers, an offline router and gaps over 100 seconds interrupt comparison. The next complete list sets a new baseline. Changes between samples or during gaps may be missed.

## DIAG-10. Possible causes of disconnection

In **Diagnostics → Load and network rules**, choose an hour, day or week and select **Show history**. Expand a record under **Possible causes of disconnection**.

Without event storage, the panel retains up to 32 recent offline transitions for this router between samples no more than 100 seconds apart. Evidence at the transition can include client stop or startup, required sign-in, expired keys, a daemon restart, loss of a monitored uplink, DNS or DERP warnings, CPU or memory use of at least 90%, or temperature of at least 85 °C. With no evidence the cause remains unknown. A sampling gap interrupts recovery tracking.

For each disconnect the panel checks up to five preceding minute samples, counts unanswered probes to monitored peers and reports prior resource threshold crossings. If an uplink went down, check whether other uplinks stayed connected. A recurring signal in the selected period shows its frequency. Time until the next online sample can differ from the actual outage duration.

Compare client and router logs at the indicated time. Coincidence cannot establish causation, an ISP failure or phone VPN termination. Archived totals may include older transitions without this evidence.

## MAP-02. Connections from a remote router

1. On the remote router, open **My routers → Router access** and choose a trusted observing router. The management role (`admin`) and the separate **Map connections** permission are both required. Review the role before confirming. It gives the entire selected node broad powers, including configuration changes.
2. On the observing router, open **Network map → Connections from other routers**. Select **Find panels**, choose a source and select **Show connections**. Snapshots are requested manually and hidden after a minute, on network changes or when the source becomes unavailable. Revoke the additional permission on the remote router to prevent future requests.
3. Check direction. The chosen remote router is the root and peers visible to both routers are its branches. Active paths can be direct, via DERP or via Peer Relay. Dashed lines indicate an unconfirmed active path. An idle device’s home DERP region cannot establish an active connection.

Discovery uses the **My routers** list and warns if the list is truncated. The paths reply contains status codes and derived identifiers specific to this pair of routers. The receiver sees how many records exist and can match identifiers it knows. Display names and addresses come from local data. The report is limited to 1,024 peers. The reverse direction needs its own authorized source. Older panels and panels lacking permission are excluded. The new permission defaults to off. Clear it before downgrading the remote panel to keep its access file compatible.
