# Device traffic and disconnects

Open **Network health → Device traffic** and select a device and period. Tailscale measures exchange between this router and a peer. LAN shows counters from the Keenetic client table, potentially including traffic outside the VPN. Do not sum the two sources.

Sampling runs approximately every minute without a request per device. The chart appears after two consecutive readings. Inspect times by touch, mouse or arrow keys. The two traces show average receive and transmit rates. Measured time excludes missing intervals, counter resets and gaps longer than 100 seconds.

| Period | Resolution |
| --- | --- |
| Hour | 60 one-minute slots |
| Day | 24 hourly slots |
| Week | 7 daily slots |
| 30 days | 30 daily slots |

Each range includes the current partial slot. Days use UTC boundaries. Labels use the browser time zone. The panel retains up to 1,024 devices in the active network and lists devices from the latest inventory. Changing a LAN device’s MAC starts a new series.

## Storage

By default, device traffic stays in RAM. Under **Network health → History**, enable **Save history to storage**, then **Keep daily device traffic for 30 days**. An existing general archive does not enable per-device writes.

The panel saves daily totals to Entware storage about once per hour and on clean shutdown. Records use a network-specific derived identifier in place of device names and addresses. A fresh reading identifies devices again after restart. Minute and hour device charts and disconnects start over. Sudden power loss can discard updates since the last checkpoint. Turning off daily storage removes device files while retaining the general archive. Turning off general storage removes both.

## Alerts

The chart lists the latest 16 confirmed disconnects since startup that overlap the selected period. A device must first be online and then offline for two consecutive readings. Sleep can count as a disconnect. Loss of Tailscale on the router does not trigger a disconnect for each peer.

**Events** shows current warnings. For nodes selected in **History**, two consecutive background probe timeouts trigger a warning until a reply. Skipped probes do not count as losses. **Recovery** lets you enable temperature and DNS alerts independently of automated restarts. Notifications stay in the panel.
