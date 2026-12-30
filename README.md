# TailscaleKeen

**[Русская инструкция](README.ru.md) · English guide** · [TailscaleKeen and ZHeadscale feature inventory (Russian)](docs/features.ru.md)

Manage Tailscale or your own Headscale network from a Keenetic or Netcraze router. The local web panel shows devices and connections, controls which LAN clients can reach remote subnets and lets you choose how exit-node traffic leaves the router. The interface is available in Russian and English.

One ARM64 Go executable serves the panel and handles the CLI, accounts, routing, installation, updates and removal. Python is not required. Run `tailscalekeen licenses` to read third-party notices. By default the official `tailscaled` service runs separately. The release contains no personal control server, account or enrollment key. [Releases](https://github.com/Zhanchuraev/TailscaleKeen/releases) · [Changelog](CHANGELOG.md) · [Licenses](THIRD_PARTY.md)

## TailscaleKeen 14.6.0

- [Transfer approved LAN routes and tune Tailscale/ZeroTier switching](docs/lan-146.ru.md).
- [Review whole subnet approvals and distribute group gateways via dnsmasq](docs/routing-146.ru.md).
- [Compare path history and signed Linux observations](docs/map-146.ru.md). The optional [VPS collector](docs/controller-history.ru.md) needs upgrading for 7 and 30 day history.
- [Linux key renewal, Tailnet Lock guide, posture rules and deployment tools](docs/admin-146.ru.md).
- [Offline USB image and replacement workflow](docs/usb-146.ru.md).

All new actions are opt-in. The upgrade preserves the current client, routing and service configuration. The linked operational guides are in Russian.

## TailscaleKeen 14.0.0

- In **Device access**, check an IP address and preview migration from the standalone LAN route adapter. Stop or restore the external adapter over SSH. Upgrading the panel retains the existing setup.
- Use the **Network map** to compare paths to one device from up to eight authorized routers. An optional [Headscale event collector](cmd/tsk-events/README.md) adds server session times to the timeline for the paired panel owner.
- **Network administration** supports per-node address selection for delayed approval cleanup, configurable key expiry warnings, independent network planning from a domain name and more device posture options for Tailscale.
- Filtering clients preserves input focus and existing rows. See the [14.0 operator guide](docs/lan-14.ru.md) and [interface checks](docs/interface-14.ru.md) in Russian.

## TailscaleKeen 13.8.0

- Choose trusted subnet routers for a whole LAN segment in **Device access**. Auto-accept is opt-in. The panel detects an existing `S99tsk-home-routes` installation and prevents duplicate policy management.
- Compare router events with current Headscale status, track subnet interruptions and test TCP or IPv6 on the active path.
- Review multiple Headscale nodes before scheduling approval cleanup. Import a deployment plan for an independent network. Tailscale users can review auth key replacement and set posture requirements for multiple operating systems.
- [Check LAN exit profiles, migrate a selection of settings and estimate full USB image space](docs/gateways-recovery-138.md). Concurrent exits require a separate Linux host. The update preserves existing network permissions.

Detailed guides in Russian cover [LAN access](docs/lan-auto-138.ru.md), [monitoring](docs/observability-138.ru.md) and [administration](docs/admin-138.ru.md).

### Appearance and cloud storage

The layout follows the spacing and colours of Netcraze Ultra. Select an icon in the collapsed sidebar to open the menu over the current page. Use the arrow at the bottom to keep it expanded. On phones, long tab rows wrap to keep every section within reach.

Check for the latest stable Tailscale-AWG build in **Internet → AmneziaWG**. Select the star next to a page title to add it to favourites. Use the magnifier in the top bar to search.

Open **Cloud → Home cloud** to manage WebDAV access, quotas and shared folders. The separate cloud site supports media previews, sharing, trash and version recovery. [Portal and network drive setup](docs/portal.md) · [Account permissions](docs/home-cloud-users.md)

SFTPGo and the gateway require separate provisioning. Updating the panel preserves settings and does not publish data.

## TailscaleKeen 12.6.1

Open **Cloud → Home cloud** as the panel owner to check the service and available USB storage. Under **Users**, create an account with a separate folder and quota, change a password or suspend access while retaining the files.

**VPS drive** opens the private server storage. **Sync** copies selected files from the owner's home cloud to the VPS on demand or on a schedule and retains older versions. SFTPGo requires separate setup. Copying is off by default. [Cloud guide](docs/home-cloud.md)

## TailscaleKeen 12.5.1

[Setup and upgrade](docs/release-125.md) · [Access](docs/access-125.md) · [Routing](docs/routing-125.md) · [Migration](docs/recovery-125.md)

Open **Files → File manager → VPS drive** to connect tsk-replica 12.5, store private files and manage folders. Use **Panel mode → Simple** for guided setup. Access simulation, service checks, opt-in path selection and compatibility checks for Entware are included. Separate LAN exit nodes require a Linux gateway. No network rules are enabled by upgrading.

## TailscaleKeen 12.0.1

Resume a folder transfer, compare contents before sync and copy up to two files at a time between routers. Peer transfers support up to 1 TiB. VPS copies offer trash, schedules, a previous folder version and separate logins with download budgets. Compare events across 32 remote panels and manage eligible Headscale containers and HTTPS. New permissions and schedules stay off until enabled.

[Upgrade and cloud](docs/release-12.md) · [Transfers](docs/transfers-12.md) · [Network history](docs/diagnostics-12.md) · [Headscale](docs/headscale-12.md)

## TailscaleKeen 11.5.1

Copy a folder between routers, resume a prebuilt archive or compare outages on the network map. Owners can combine VPS copies, launch approved Headscale projects and prepare group gateways with fallback exits. Existing grants and settings are retained. The Linux helpers require separate installation.

[Guide to stages 11.1–11.5](docs/release-115.md) · [Copy to USB](docs/copy-112.md) · [Move devices](docs/migration-115.md)

## TailscaleKeen 11.0.1

Use **My routers → Files** to search available drives, send a file to another router and review shared links. Enable extended uploads on a new request to receive folders. Serving a folder while the router is offline requires the optional tsk-replica 11 service on a VPS.

- [Link appearance, exclusions and folder sync](docs/release-11.md)
- [Resumable uploads](docs/inbox-11.md) · [Files across routers](docs/fleet-files-11.md) · [IPv6 and path comparison](docs/network-11.md)

## TailscaleKeen 10.5.0

Search public folders, sort and download selected files in one ZIP. Test connectivity from both routers on the map. Use the backup wizard to transfer settings or verify and restore an Entware archive on a separate disk.

- [All five stages and recovery instructions](docs/release-105.md)
- [File selection and ZIP resume](docs/files-105.md)
- [Network preferences and independent exits on Linux](docs/routes-105.md)
- [Approval cleanup, keys, Device Posture and Tailnet Lock](docs/admin-105.md)

## TailscaleKeen 10.0.0

Use **Files → Public links → Copy ZIP link** to share a direct folder download. Recipients can download the whole current directory or one subfolder from the new public page. Existing URLs, passwords and restrictions still apply.

- [Folder downloads, network insights and Entware rescue](docs/release-10.md)
- [Remote publications and Funnel](docs/fleet-10.md)
- [AAAA, per-device IPv6 and 4via6, route priority](docs/routes-10.md)
- [Cloud management, independent Headscale and SSH recording](docs/admin-10.md)

## TailscaleKeen 9.0.1

- [My routers → Control center](docs/center-9.md). Compare settings, review alerts and publications, and update selected Entware utilities. Use Essentials or Expert in the gear menu.
- [Files](docs/public-links.md). Resume metered downloads, customize the page, manage transfers and request multiple files. [Independent VPS snapshots](docs/center-9.md#independent-vps-file-copies) require a separate service. [USB exchange](docs/usb-transfer.md) supports a preferred router.
- [Routes](docs/routing-82.md). Compare source speeds, detect overlaps, create subnet groups and opt into public IPv6 prefixes.
- [Administration](docs/admin-cloud.md). Switch controllers and manage Tailscale cloud policy, logs, webhooks and certificates.

## TailscaleKeen 8.8.1

- [Public links](docs/public-links.md#delivery). Give recipients separate logins and quotas, pause or extend an existing link and limit its transfer speed.
- [Settings transfer](docs/backup-transfer.md). Compare encrypted archives and select settings for a replacement router. A local snapshot is available for manual recovery.
- [Monitoring](docs/monitor-83.md). Enable on-disk history to retain outages and device visibility events across restarts.
- [Headscale](docs/rooms.md). Edit the group permissions matrix, allow access to a single port temporarily or invite an ephemeral device. Applying groups can replace access rules. Review the plan before confirming.

## TailscaleKeen 8.4.1

- **Files → Public links**. Set a custom username when publishing. The default username for password-protected links remains `file`.
- **Settings → Link access**. Add, change or remove a password for an existing file or folder. Leave the new password blank when changing only the username. Removing protection requires explicit confirmation. The URL, QR code, expiry and counters remain unchanged.
- Remote administration is available in **My routers** when both panels are updated and the target has granted publication rights. [Instructions](docs/public-links.md#access)

## TailscaleKeen 8.4.0

- **Routing**. Review and trial a Site-to-Site setup on both routers for up to two minutes. Apply Tailscale or ZeroTier preferences to groups of authorized clients. Compare up to eight sources per list. [Setup and rollback](docs/routing-82.md)
- **Monitoring**. Review process memory trends, device presence history and events around a disconnect. An optional, separate permission allows the network map to show another router's perspective. [Reading the results](docs/monitor-83.md)
- **USB files**. Resume an upload after closing the browser or select saved jobs to restart after a panel reboot. Preview replacements and deletions before mirroring a folder. The previous destination stays in the trash. [Requirements and recovery](docs/files-84.md)

## TailscaleKeen 8.1.0

- **Route publishing**. A policy conflict points to both original list entries. Select a list name to highlight its matching line. Under “DNS, site health and statistics” review list traffic for a day, a week or 30 days. [How sampling works](docs/lists-81.md)
- **Files**. An owner can restore an encrypted USB `.tskf` file on another router without the original job. VPS backups now support upload limits and optional resume on compatible WebDAV storage. [Restore and resume](docs/usb-transfer.md#tskf)
- Persistent list history and resumable uploads are opt-in. Existing routes and schedules are preserved.

## TailscaleKeen 8.0.0

- **Route publishing**. Compare two permitted sources for one list. Optionally select by response time. Inspect live connection counters grouped by list.
- **My routers**. Select routers on the map, compare settings, inspect clients and preview a rollback of confirmed changes. [Management and recovery](docs/fleet-center.md)
- **Files**. Paired jobs synchronize nested folders. Local versions support resumed copies, quotas and retention. Optionally store encrypted copies on your WebDAV server. [Setup and limits](docs/usb-transfer.md)
- **Diagnostics**. Inspect the expected path, WAN traffic history and warnings when traffic drops during high resource usage or heat. Filter sidebar sections and select compact desktop navigation.
- Upgrading retains existing source preferences, access grants and schedules. [Upgrade checks](docs/network-8.md)

## TailscaleKeen 7.0.0

- **Route publishing**. Merge up to four TXT, GeoSite or GeoIP feeds. Review exclusions, overlaps and entries before saving. Updating an active list requires explicit opt-in.
- **My routers**. Apply a policy to 1–16 clients, copy group policies and manage DNS. Unconfirmed local and remote network trials revert after two minutes.
- **Files**. One-way folder synchronization with version history, scheduled copies, recovery into a new folder and optional trash retention. Only the owner can set up jobs.
- **Diagnostics**. 90 days of daily summaries, per-list DNS counters, observed LAN connections and Netfilter changes by component. Use the gear menu to customize columns for the current page.
- Keep a backup before upgrading. Installation grants no new permissions and enables no new automatic actions.

[Subscriptions and diagnostics](docs/network-7.md) · [My routers](docs/fleet-center.md) · [USB backups](docs/usb-transfer.md)

## TailscaleKeen 6.0.0

- **Route publishing**. Import GeoSite and GeoIP from a file or HTTPS. An opt-in TXT subscription can replace one active list on a schedule. Manual changes to its entries or policy require a fresh confirmation.
- **DNS and source selection**. Test a website from the router, count list queries and select a standby after two HTTPS checks. Optional DNS on port 42587 supports DoH and DoT upstreams, split rules and a memory-only journal. New listeners and automatic actions default to off.
- **My routers**. Combined client and publication views, targeted Wake-on-LAN, combined events and selective configuration transfer with a preview. Tabs in the same profile with identical grants can share an in-flight poll.
- **Files**. Batch copy, resumable transfers, WebDAV permissions and USB usage. The owner can enable a download page with a QR code for an individual file.
- The upgrade preserves existing grants and routes. Earlier versions may lack some remote commands. Upgrade one panel at a time.

[DNS and subscriptions](docs/network-6.md) · [My routers](docs/fleet-center.md) · [USB](docs/usb-transfer.md) · [Public links](docs/public-links.md)

## TailscaleKeen 5.0.0

- **Route publishing** can combine adjacent IPv4 prefixes within one list, including DNS results, without adding addresses. The editor flags duplicates. Authorized split DNS reads reuse the current answer for its TTL. Subscribers can prefer one of the selected publishers for matching list names.
- **My routers** adds temperature charts on a shared scale, an hourly summary and a report download. A busy peer prompts a brief retry of settings reads only.
- **Diagnostics** separates Tailscale disconnections from missing data, tracks uplink state and Direct, DERP and Peer Relay changes, and shows the route, interface and stage of site checks. Transient failures before the HTTP request allow one extra attempt.
- **[Headscale management](docs/rooms.md)** supports eight maintenance slots, key expiry warnings, bulk renaming with checked undo and three encrypted API snapshots. Policy recovery starts with a draft.
- **[USB files](docs/usb-transfer.md)** supports inline images, video, text and plain text from DOCX and ODT. [One-time file requests](docs/public-links.md) require a password, size limit and expiry. Senders cannot browse the folder. Check the `/u/` proxy path on a VPS. New permissions and schedules require explicit setup.

[Routes, diagnostics and upgrade notes](docs/network-5.md)

## TailscaleKeen 4.0.0

- **My routers → Network checks** compares DNS, route acceptance, SNAT and filtering against this router. For website checks on another router, its owner must grant Website checks to the admin node. The socket source interface is a diagnostic hint. Transparent proxies and LAN policy may change the actual path.
- **Group settings → Per-router exceptions** preserves the checked settings. Review and confirm one router at a time. If you lose connectivity, wait for the trial to revert. Confirmed routers keep their changes. Migrate with a [portable backup](docs/portable.md) and [list exchange](docs/route-sync.md).
- **Route publication** maps DNS names to active routes and flags shared IPs. Background resolution observes A and CNAME TTLs. Short TTLs may expire before the next check. Approval and acceptance are still required.
- **Files** adds [queues, resume, ZIP, folder transfer and trash](docs/usb-transfer.md). **Network management** adds [invitations, group address checks, temporary access and approval maintenance](docs/rooms.md). Scheduled changes require explicit setup. If the router cannot close temporary access, check server rules manually.
- Choose **Customize menu** under the gear. Layout is specific to the current account and browser. Dashboard shortcuts open routers, publication, diagnostics and backups.

## TailscaleKeen 3.0.0

- [Route list exchange](docs/route-sync.md) with multi-list transfers, a scheduled inbox and HTTPS text imports. Review changes before publishing. Dynamic LAN groups include only clients already granted device access.
- [Scheduled encrypted backups](docs/portable.md) to a WebDAV directory on your VPS. The owner selects retention and checks the first upload. Restore on replacement hardware through the import preview.
- [Diagnostics](docs/insights.md) with HTTPS timing, recent load, CPU temperature graphs and local network rule history.
- [USB file transfers](docs/usb-transfer.md) from HTTPS and other authorized routers with pause and resume. Review existing USB and Taildrop grants before updating.
- Use **Jump to section** in Diagnostics, Subnets and DNS, and Client and panel. Existing publications, roles and schedules stay in place.

## TailscaleKeen 2.11.0

- [Network priority](docs/path-choice.md) for this router, authorized LAN clients and group selections. Preview and test overlapping private IPv4 paths with optional Tailscale and ZeroTier failover.
- [Group settings and external backups](docs/portable.md). Copy preferences from another router or template, compare changes and store encrypted archives on USB or an HTTPS WebDAV server.
- [Device traffic](docs/monitor-devices.md) over one hour, one day, a week or 30 days. Daily records on disk are opt-in.
- [Users and security](docs/access.md). Additional panel accounts, roles, optional two-factor authentication, session controls and owner activity log.

## Customize the system monitor

Open **Status → System monitor** and select **Customize**. Choose the tiles you want, use the arrows to change the order, then select **Save**. Choose **Restore defaults → Save** to bring all five tiles back. Network health and warnings stay visible.

- Drag the six dots at the top right of a tile onto another tile. Dropping saves the order immediately. Press Escape before dropping to cancel. A tap opens the layout dialog with that tile selected.
- Use Tab to focus a handle, then press Alt + ↑ or Alt + ↓ to move the tile. On a phone, swipe outside the handle to scroll.
- Select the star next to the page title to pin the current section at the top of the menu. Select it again to remove the shortcut from **Favourites**.

Layout and favourites are local to the current browser, panel origin and login. Clearing site data resets them. Tailscale settings and routes remain unchanged.

[System monitor](docs/screenshots/en/overview.png) · [Mobile layout controls](docs/screenshots/en/layout.png)

## Features introduced in 2.0

Upgrading the panel preserves the Tailscale client, existing routes and access policies. All new actions are opt-in. Start by inspecting the map and overlapping routes.

| Section | Workflow |
| --- | --- |
| Status → Network map | Filter devices by name, address or connection type. Select a peer to measure latency or open its device card. |
| [Network priority](docs/path-choice.md) | Compare Tailscale and ZeroTier. For an eligible identical private prefix, preview a path for the router or authorized LAN clients, test it and confirm within 45 seconds. |
| Network administration → Headscale → Network checks → Unadvertised | Select a device and choose obsolete approvals. “Select matches” includes filtered matches across pages. Check the full selection before confirming. |
| [Access policy → Device isolation](docs/rooms.md) | Assign devices to groups, add directional grants and review the policy replacement. Keep independent access to the server. |
| [Automation](docs/automation.md) | Schedule route publications and backups, monitor peer availability or switch between two local publication lists. |

The map shows connections from the current router to its Tailscale peers. Use My routers to open the view from another router. Rates require two dashboard samples. Down means incoming, up means outgoing. Dots move only when counters increase. A long pause, a network change or a counter reset leaves a dash. Only the selected peer is probed on request. ICMP filtering can prevent a measurement.

Bulk revocation requires the Headscale v0 API. The panel waits for confirmation, fetches fresh announcements, checks the node revision and submits the remaining approvals in one conditional request. It then verifies the result. Advertised routes, overlapping approvals and exit routes are excluded. Auto-approval rules can approve a route again. To restore a normal approval, advertise the prefix again and approve it on the device card.

Before upgrading, download a settings backup and keep SSH available. Update the panel under Client and panel. Check the version, devices and subnets after restart. Before a manual downgrade, disable automation and return path priorities to Router default. Restore any Headscale policy changes separately on the server.

## Release checks in 1.58.0

Network status separates tailnet IPv6, public IPv6 reachability and DNS records for the control server. IPv4-only internet access does not trigger an IPv6 outage warning. If the Exit Node summary still says offline, the panel checks the selected identity and its unique IPv4 host address before proceeding with connectivity checks. [Failover, rollback and Peer Relay tests](docs/audit-158.md).

## Network tools in 1.55.0

Open **Network health** to [watch subnet failover](docs/subnet-ha.md), [check permissions and configure Peer Relay](docs/peer-relay.md), or [diagnose packet loss, packet size and DNS](docs/path-diagnostics.md). [Smart exit selection](docs/smart-exit.md) is in the exit node failover settings. New modes are opt-in. The upgrade keeps existing routing and access rights.

## Panel performance

Starting in 1.51.0, editors, files and logs request the general dashboard every 15 seconds after the first poll on a stable connection. System monitor and Clients retain their 5-second interval. Hidden tabs pause dashboard polling and catch up on return if the last response is at least 5 seconds old. Server checks and VPN availability are independent of this timer.

Release builds include precompressed UI files for browsers that support gzip. History storage grows on demand. The optional archive keeps its existing format and skips identical checkpoints. Selecting one router in the journal narrows subsequent journal requests to that router.

## Quick navigation

Select a sidebar group heading to collapse it. The browser remembers the setting. Use the magnifier or **Ctrl+K** (**⌘K** on Mac) outside text fields to find a setting. Try “speed test” or “archive”. Search runs locally and can retry the other Russian or English keyboard layout when there are no matches.

Select an interval on the traffic graph in **System monitor**. In **Network health → History**, selecting a time on one graph shows the matching samples across charts. Use touch, a pointer or the arrow keys.

Open **Actions** on a remote row in **My routers**. Available actions depend on permissions and panel version. Opening the speed tab does not trigger a transfer.

## Public links

For KeenDNS or CrazeDNS use the suggested `files` subdomain and HTTPS port. Use **Change domain** to repair links pointing at the router login. **Check link** tests the HTTPS path from the router. Test from another network to confirm external access.

Use **Files → Public links** to share a USB file or folder over HTTPS via KeenDNS, CrazeDNS or a VPS. Recipients can download files without joining a VPN. Configure a dedicated HTTPS endpoint once. [Set up a download domain, replace a file or revoke a link](docs/public-links.md).

## Recovery and alerts

Open **Network health → Recovery**. Choose the local checks, select **Review changes**, review the list and click **Apply**. All four switches default to off. Settings belong to this node and network. **My routers** shows the status of panels running 1.48.0 or later. Change settings on each router individually.

- **Restart Tailscale** requires a previously healthy client. When both the CLI and the local API stop responding, the panel verifies the process, service files and HTTPS access to the controller. After a crash it can start the daemon if the original socket remains. A stopped or logged-out client or an unreachable controller prevents intervention. Turn this option off before stopping the service over SSH. A restart can briefly interrupt connectivity.
- **Restore routes** covers only missing public IPv4 prefixes from active publications owned by this panel. The panel rechecks the profile, current advertisements, DNS and egress policy. A conflict blocks changes. Disable the publication here to withdraw it permanently. Removing it in the CLI alone may trigger recovery. LAN, third-party routes, firewall rules and controller approvals are preserved.
- **Control server DNS** checks the server name through the system resolver. Literal IP addresses skip the lookup.
- **Router temperature** uses a SoC or CPU sensor when available. Choose 50–110 °C, initially 85 °C. The alert clears more than 3 °C below the threshold. Both DNS and temperature are notification-only.

Checks run about once a minute. Two consecutive failures trigger an alert and three allow action. The two actions share a rolling budget of two attempts per hour, at least 15 minutes apart, across panel restarts. The log shows up to 20 recent recovery events for this network. Configure backups separately under **Internet access**.

## My routers

### Comparison and throughput

Open **Performance** to compare panel statistics over the last hour. The report uses existing view access and requires panel 1.49.0 or later. Online counts only known Tailscale connection states. Latency and loss refer to each router’s first background probe target, which may differ across routers. Twelve five-minute summaries omit target names and addresses. The resource columns cover the last five minutes.

Open a remote router and select **Speed** to confirm a test. Both panels require 1.49.0 or later. The receiving panel must grant **Router administrator** to the initiating node. This permission covers the entire node and also allows network changes. Each transfer sends 4 MiB each way over Tailscale on port 8092, at most once per minute on each end, with a 20-second deadline. Results reflect short-transfer throughput under the current load and Direct, DERP or Peer Relay path.

When checking a site or IP, compare the Linux route with the device policy. An interface name is shown only when the local IPv4 uniquely identifies an active WAN via RCI. Incomplete evidence or signs of interference from another service require investigation. No third-party rules are changed.

### Manage routers from one panel in 1.47.0

1. Upgrade both panels. On the router to be managed, open **My routers → Router access**. Choose a trusted node and a role. The new permissions are initially off even for administrators and apply to the entire Tailscale node.
2. **USB and Taildrop** allows browsing storage, reading and copying files to the authorized router, creating folders, moving and renaming files and sending files to eligible recipients on the same account. **Public links** additionally allows creating, copying and revoking links. Configure the download domain and web application on the source router first. **Ports and services** allows individual local Serve and Services ports. This view does not manage Funnel.
3. Review and confirm the grant. Select the router by name on the managing panel. Files and Ports and services appear according to the grant. The source router sends files directly using Taildrop. Closing the page does not stop a transfer. Removing link management permission does not revoke published links.

**Journal** combines recent events on routers where you have administrator access. **Group settings** previews changes and prompts for confirmation or rollback on each router in sequence. An unconfirmed trial rolls back after two minutes. Previously confirmed routers keep their settings.

Lists, router cards, comparisons and updates show SoC or CPU temperature when the sensor and peer version support it. Existing access permissions are unchanged.

Starting with 1.35.0, open **Management → [My routers](docs/client-coverage.md#my-routers)** to see panels on the same Tailscale or Headscale network. Click a router name and use the **Router** selector to switch views. Find LAN clients, compare settings and check overlapping advertised subnets without changing the active connection.

To view your office router from home, open **My routers → Router access** on the **office router**. Give the home router **View** or **View and wake** permission, review the changes and confirm. Click **Refresh** at home. Panel discovery requires access to TCP port `8092` over Tailscale IPv4.

Access is off by default. **A grant covers the entire node**, including every local process that can connect over Tailscale. Choose only trusted devices. Panels do not forward passwords, login sessions or administrator tokens to each other.

### Remote management

Update both panels to 1.40.0 or later. On the office router, open **My routers → Router access** and grant the home node **Router administrator**. At home, refresh **My routers → Routers** and select **Manage** in the office row. This one-way permission applies to the entire Tailscale node. Revoke it on the office router.

Review the destination and the proposed changes. After applying network settings, verify connectivity and select **Keep changes** within 120 seconds. Select **Undo changes** for an immediate rollback. Without confirmation the remote panel starts recovery automatically.

### Update multiple routers

When upgrading from 1.35.0, open **Client and panel** on each router and update the panel itself to 1.36.0 or later. On the office router, grant the home router **View and update**. Check that TCP port `8092` is reachable over Tailscale IPv4 in both directions. Existing permissions stay unchanged.

At home, open **My routers → [Updates](docs/client-coverage.md#update-multiple-routers)**. Choose the panel or the official stable Tailscale client, select up to 32 routers and review the installation order. If you select the current router, it updates last. UTC scheduling is optional. If the queue stops, check **Update history** before starting another run.

## Network administration

Open **Management → Network administration**. This view does not switch the router's VPN profile. Sign in to the panel first, then use an administrator API token for your server. Device enrollment keys cannot sign in.

1. Open the panel at the router’s local IP, for example `http://192.168.1.1:8092/#admin`. Check the server selected from your active profile, paste an API token and press **Connect** or Enter. No SSH tunnel is required.
2. To manage another network choose **Headscale** or **Tailscale**. Confirm the new destination if you edit the Headscale address. Use a public HTTPS origin on port 443 or 8443. Tailscale uses a fixed endpoint.
3. For [Headscale 0.30.0-beta.1](https://github.com/juanfont/headscale/releases/tag/v0.30.0-beta.1), the panel uses `/api/headscale/v0`. Use an existing key or run `headscale api keys create --expiry 90d` on your server to create one. For the [Tailscale API v2](https://tailscale.com/docs/reference/tailscale-api), use an API access token from [Keys](https://console.tailscale.com/admin/settings/keys).
4. Select a device to review its addresses, status and last connection, approve or withdraw advertised routes and exit nodes, change authorization, rename or remove it. Removal requires the device to rejoin. Permissions and server settings determine available operations. Headscale also supports creating users and registering a device by request ID.
5. Open **Users** to change the username, display name or email of a local Headscale user. To delete a user review the server preview and type the username. Deletion is blocked for the last user, or if any devices or key records remain, including expired and revoked keys. External accounts and Tailscale users are read-only.
6. **Expire device key** requires the device to authenticate again. Edit the existing tags of a tagged device with care as tags affect access permissions.

**Remember token in this browser** is on by default. Turn it off on a shared device. Only a successful sign-in saves a token. Store up to 16 profiles per panel address. A new token replaces the entry for that server under the same VPN controller. See [profiles, cloud policies, logs, webhooks and certificates](docs/admin-cloud.md). Sign in again to use another browser or panel address.

- **Disconnect** pauses automatic sign-in. Select **Use saved token** to resume.
- **Forget token** deletes this browser’s record. Revoke the API key separately on the issuing server if needed.
- The active management session closes after ten minutes without API requests. Changing the router profile’s control server pauses automatic sign-in. Changing or resetting the panel password requires entering the token again.

**Plain HTTP exposes the entered token on the way to the router.** Use a trusted network. The browser stores an encrypted record. Using it requires a panel login, the original API destination and a key kept on the router. Panel settings exports exclude the token. If saving fails, the panel warns you and keeps the current session usable. HTTP is available at private IPs, Tailscale addresses within 100.64.0.0/10 and loopback. The upstream API connection uses HTTPS.

Server-side auto-approval can re-enable routes. Revoking approval does not stop a device from advertising them.

### Headscale access rules

In **Management → Network administration**, connect to Headscale and open **Access rules**. The editor uses the [Headscale v0 policy API](https://github.com/juanfont/headscale/blob/v0.30.0-beta.1/hscontrol/api/headscale/v0/policy.go), tested with 0.30.0-beta.1. Reading needs policy read permission. Validation and saving require policy write permission.

1. Create a user group or a host alias. For a device group, define tag owners and assign the same tag to the intended nodes. Tag owners control who may assign a tag.
2. Add ACLs or grants for TCP or UDP and specific ports. Permissions are additive. A broad allow rule still applies if you add a narrower rule.
3. Use autoApprovers for trusted subnet advertisers and configure exit node approval separately. Traffic permissions and approval are independent. Review existing approvals separately.
4. Use the HuJSON editor for complex entries or tests. **Check policy** asks Headscale to validate against its users and devices and run the policy tests. Limits are 256 KiB of text and 512 KiB for the complete JSON request.
5. File-backed policies support validation and draft downloads. API writes require database mode and an existing policy. Configure the storage mode and initial policy on the server.
6. Check the destination, changes and independent access before confirming within three minutes. The editor checks the revision before saving. If you lose the response, download your draft and reload from the server.
7. **Restore backup** loads a previous version as a draft. Review and confirm again to restore. The encrypted copy belongs to this router, server and token. It may become unavailable after an external edit or a token change. Download your own copy before important changes. There is no automatic rollback for controller policies.

## Per-device limits

1. Open **Device access → Per device**. Choose a LAN computer with a stable IPv4 address and MAC. Select its remote subnets or automatic route sources.
2. Open **Protocol, ports and schedule**. For example, select TCP + UDP and port `3389` for Remote Desktop. Use a single destination address (`/32`) for one remote PC. The destination must already accept RDP connections.
3. Optionally select days, start and end times and a fixed UTC offset. Friday from 22:00 to 02:00 ends on Saturday at 02:00, exclusive. Adjust the offset manually for daylight saving time.
4. Click **Review and save**, review the changes and confirm. To undo, use **Remove limits** and save again.

One set of limits covers every IPv4 subnet assigned to that device, including future automatic routes. Choose all protocols, TCP, UDP, TCP + UDP or ICMP. TCP and UDP accept up to eight destination ports or ranges such as `80,443,8000-8100`. Leave the field blank for all ports of the chosen protocol. TCP and UDP permissions exclude ping.

Schedules require an accurate router clock and `xt_time`. The panel loads the running firmware's module if necessary and checks rules before saving. If the module becomes unavailable after restart, recovery withholds scheduled permits. Check the firmware components and panel log. Before reverting to a panel older than 1.14.0, block the affected devices. Older panels do not enforce these limits.

## Router menu and refresh

Use the gear for language, theme, support and sign-out. Links to the system log, RCI console and command line open the router interface at the current hostname or IP on its default web port. They may require a separate sign-in. The command line requires the web shell component. Click the gear again, click outside or press Esc to close the menu.

**Reboot** requires confirmation and restarts the entire router. Internet, VPN and panel access will be interrupted. If the connection drops, verify the router state before trying again.

Refresh data next to **System monitor**. The last refresh time and GitHub link appear at the bottom of **Client and panel**.

## Wake a computer

Open **Devices → Router clients**. The **Tailscale** tab keeps the peer list and notes. Router clients reads the local inventory from Keenetic. Search by name, IP or MAC and toggle **Show offline clients**. Use the refresh icon next to the search box for a new snapshot.

Select a row to see the addresses, segment, connection, traffic, policy and priority reported by the router. Online and unregistered clients cannot be woken from this view. Saved panel devices missing from the current inventory appear separately. The SSH command `tailscalekeen router-clients-status` reports total, registered and online counts without listing device details.

On the computer’s card click **Wake on LAN**. Verify the MAC address, LAN segment and IPv4 address if known. If a sleeping computer’s DHCP lease has expired and the router no longer remembers the segment, select it manually. The panel checks the registered device again before sending. **Send wake packet** sends a single packet to the local segment. Wait a few seconds and click **Check if online**. Successful transmission alone cannot confirm the computer has started.

Enable Wake-on-LAN in the computer's firmware and network adapter settings first. Wired Ethernet is usually required. The panel uses registered Keenetic clients and saved LAN bindings. Conflicting addresses and devices already online or without an eligible segment cannot be targeted. No public port is required.

Run `tailscalekeen wake-status` to count devices, including those online and those without an IPv4 address. This command sends no wake packets and reveals no addresses or names.

## Route map

Go to **Network rules → Route map** and refresh the view. Search by subnet or device name. Each prefix links to local interfaces, local advertisements and known remote sources. Primary status comes from `PrimaryRoutes`. Another source might be a standby router. Table 52 tells you whether a prefix is installed through the tunnel. It cannot identify which peer carried a specific packet.

### Overlapping IPv4 sites

1. On the first site, enter a local network such as `10.1.1.0/24` and a site ID such as `7`. Give the other site a different ID.
2. Enter a device address such as `10.1.1.16` to calculate its IPv6 address. Site 7 maps the subnet to `fd7a:115c:a1e0:b1a:0:7:a01:100/120` and the device to `fd7a:115c:a1e0:b1a:0:7:a01:110`. Previewing leaves the network unchanged.
3. Check [4via6 support](https://tailscale.com/docs/features/subnet-routers/4via6-subnets) on your clients and controller. If the route is already advertised by a peer, confirm redundancy only for two routers serving the same physical LAN.
4. Review the change before applying it. Existing subnet advertisements and Exit Node defaults are kept. The original IPv4 address does not switch sites.
5. Approve the new route and allow access on the controller. Check the service through its mapped IPv6 address from a separate Tailscale client. Use brackets around the address in a URL. For devices behind the router, check IPv6 routing and permissions separately. Device access rules still target IPv4.

### Site-to-site

Enter the local and remote IPv4 networks in **Connect networks · Site-to-Site**. The panel checks connected LANs, advertisements, known routes, forwarding and overlap. Incomplete data or conflicting local networks block the change.

**Review the scope.** Applying the change advertises the local subnet, accepts approved routes from all peers and disables subnet SNAT globally, including existing advertisements. Check return paths and keep an independent management connection. The remote prefix is used for diagnostics, not access control.

Repeat on the other router with the subnets reversed. Verify forwarding, approvals, access policies, return routes, LAN rules and TCP MSS at each end. The wizard configures the local Tailscale client only. Test a service in both directions. See [Tailscale site-to-site](https://tailscale.com/docs/features/site-to-site) and [Headscale routes](https://headscale.net/stable/ref/routes/).

Back up settings before starting. To undo, remove the added prefix in **Subnets and DNS** and restore the previous route acceptance and SNAT settings. Run `tailscalekeen routing-status` for a summary without names or addresses.

### Runtime

Go handles panel startup, shutdown, PID checks, log rotation, route planning and rendering the map. Entware S98 and the managed S07 delegate to the Go executable. Old S07 migration requires an active service, a recognized digest and its matching migration record. Custom scripts are preserved.

The initial shell bootstrap verifies SHA-256 before executing the binary. HTML, CSS and JavaScript are embedded. The archive retains small adapters for the 1.2.0 updater. Python is not required for native installs.

## Route checks and troubleshooting

1. In **Diagnostics → Check a route**, choose the router or a LAN device with a unique IPv4 address. Enter one IP or domain, select TCP or UDP and a port. A domain query uses the router's resolver, which may return different addresses from the device. Expand each result to compare up to eight unique IPv4 and IPv6 addresses.
2. Compare the unmarked kernel lookup with the client's IPv4 policy and the panel's LAN rules. The client lookup uses its source address and ingress interface. When the client's IPv6 source is unknown, the panel leaves that lookup unavailable. The port and protocol are used for permission and schedule checks. No connection is opened to the destination service. Packet marks, other filters and controller ACLs can affect actual traffic.
3. Run **Troubleshooting → Check compatibility**. Review subnet overlaps, rule priorities, marks, chain order, DNS redirection and TPROXY. File, process and chain evidence is listed separately. Missing data is flagged. Checks are cached for up to 15 seconds and the route map for up to 20 seconds. Follow the links to review settings. Repairs for supported refresh hooks require confirmation and retain a backup. Other packages' rules stay untouched.
4. For Headscale, use **Network checks** to review unavailable routers and exit nodes, expiring keys, common subnets and approvals without active advertisements. Check prefix lengths and possible failover before revoking any approval. **Access rules** identifies broad ACL or grant entries separately.

The overview reads the SoC or CPU [thermal zone](https://github.com/torvalds/linux/blob/master/Documentation/ABI/testing/sysfs-class-thermal) with the normal dashboard refresh. If no suitable sensor is available the reading is shown as unavailable.

## Network health

Open **Status → Network health** to troubleshoot a peer that appears online but whose subnet is unreachable. The overview links to this page and warns 14 days before the router key expires when the client reports an expiry date.

1. **Network map** groups active connections by direct, DERP or Peer Relay path. An idle device may still be online. Byte counters are cumulative totals across all peers for each transport.
2. In **Routes**, search by subnet or device. Compare the source, Tailscale's primary route and the exact prefix via the tunnel in table 52. Multiple sources can provide redundancy. LAN and ZeroTier overlaps can explain unexpected routing. Check per-device LAN access separately. Verify approval of local advertisements on the control server.
3. **Run checks** tests IPv4 and IPv6 HTTPS and Headscale health, DNS, MagicDNS, AdGuard indicators, DERP region timings and interface MTU. Headscale checks do not apply to Tailscale Cloud. Results stay in memory for up to five minutes. Requests within 15 seconds reuse the previous check.
4. **History** shows the last hour, day or week at 1, 5 or 30 minute resolution. The router samples traffic and peer availability every minute even with the browser closed. Rates need two samples. Gaps and counter resets do not produce spikes. Direct, DERP and Peer Relay totals require client counters.
5. **Download report** on this page saves a local JSON summary without addresses, device names, domains, raw messages, keys or subnet lists.
6. Select up to four peers in **History** and save. Each online target gets one TSMP request per minute in parallel, with a five-second timeout. The charts show latency, unanswered probes and jitter between successive responses. Skipped checks and local API failures do not count as losses. On DERP, use **Check UDP and NAT** to inspect the local side. Results are reused for one minute.
7. **Events** shows open issues, failures and recoveries with duration. A second observation confirms outages and lost primary routes. A healthy replacement for a route counts as continuity. DNS and DERP warnings use client health, interface MTU uses the local link, and key expiry requires a reported date. **Run checks** repeats the active DNS, MagicDNS and DERP tests.

Resource plots show interval averages. Client CPU is a share of all cores and memory is process RSS. A decrease in actual traffic alone does not establish a bandwidth problem. Compare timing with path changes, probes and CPU usage.

Seven days of samples and the last 256 events stay in RAM. **Save history to storage** writes samples from the current hour, then checkpoints approximately every 15 minutes and on clean shutdown. Power loss may discard recent samples. Events remain in RAM. Each network and device has its own archive. After changing targets, older blocks with a different probe selection restore only general metrics. Disabling storage removes this archive and keeps live graphs in memory.

### Prometheus and Grafana

Under **History → Prometheus · Grafana**, download metrics using your session or generate a separate, read-only bearer token for aggregate metrics. Token access is disabled by default. Use a different token per router, stored in a file accessible only to Prometheus. Copy the configuration snippet from the panel, including the actual address, `metrics_path: /api/monitor/metrics`, a one-minute interval and `authorization` with `type: Bearer` and `credentials_file`. The endpoint uses the existing panel port, rejects query parameters and omits IPs, device names and subnet prefixes. Use HTTPS, Tailscale or a trusted LAN. HTTP exposes the token in transit. Rotation or revocation invalidates the previous credential.

In Grafana, add Prometheus and import [the dashboard](docs/grafana/tailscalekeen.json). Select your data source and router. Prometheus and Grafana run separately.

Tabs share the route and counter snapshot for 20 seconds while settings are unchanged. The view processes up to 12,288 route entries and flags partial data. Files from HydraRoute Neo, NeoFit or a ZeroTier interface alone cannot establish a conflict. AdGuard filtering, path MTU and end-to-end forwarding via individual DERPs require separate tests. Diagnostics never change settings or run netfilter hooks.

## Ports and services

**Files and sites** gives selected Tailscale devices read-only access to a USB file, folder or static site. **Proxies** offers SOCKS5 or HTTP access to public TCP ports 80 and 443. Select recipients, enable the rule, review it and confirm. [Choose a folder, test the address and revoke access](docs/client-coverage.md#files-sites-and-proxies).

**Funnel** creates a public link to a local HTTP application. Anyone on the internet can open this link. The panel requires explicit confirmation and verified Tailscale support. This feature is unavailable on Headscale.

For a NAS, camera or Home Assistant, go to **Network rules → Ports and services → LAN devices → Add rule**. Select the local device, app preset and permitted Tailscale peers. Save the rule disabled, use **Check**, then switch it on and confirm. [NAS and DNS example](docs/client-coverage.md#access-a-lan-device).

Under **Network rules → Ports and services**, forward incoming HTTP, HTTPS or TCP to an application on the router. For example, choose **Router → Add rule**, select HTTP, listening port `18080`, path `/` and local target `8080`. Review the address before applying. For two applications with distinct names, use **Services** if your control server supports Tailscale Services. The panel reads existing SSH rules from the client. Public internet access stays unchanged.

Use **Domains and nginx** for multiple HTTP apps behind one port. Choose the built-in proxy or an isolated Entware nginx process. The firmware web server stays unchanged. Use **Network catalog** to request entries from another authorized router and **Rule backups** to export, import and restore rules by section. All new sharing features default to off.

[Walkthrough, nginx examples, diagnostics and client feature map](docs/client-coverage.md)

## Panel screenshots

[![Network map in TailscaleKeen 1.11.1](docs/screenshots/en/network-map.png)](docs/screenshots/README.md)

See how to choose a Keenetic device, give it access to specific subnets, configure an exit node or review an update. The screenshots use a fictional network. [Browse in English](docs/screenshots/README.md) · [Смотреть на русском](docs/screenshots/README.ru.md)

## Install

1. On the router, enable the firmware components for Entware and TUN/OpkgTun, install Entware **aarch64-k3.10** and confirm that `/opt` is mounted. In the **Entware root SSH shell**, `uname -m` should return `aarch64`. Allow about 300 MB of free storage for the first install or a client update. The installer uses the existing Entware feed, curl and CA certificates. GitHub and the official Tailscale package site must be reachable over HTTPS.
2. Run the installer in that shell:

   ```sh
   (set -e; opkg update; opkg install curl ca-bundle; mkdir -p /opt/tmp; f="$(mktemp /opt/tmp/tailscalekeen.XXXXXX)"; trap 'rm -f "$f"' EXIT; curl -fLsS --connect-timeout 15 --max-time 90 https://raw.githubusercontent.com/Zhanchuraev/TailscaleKeen/main/install.sh -o "$f"; sh "$f")
   ```

3. Open `http://<router-LAN-IP>:8092/` from your trusted LAN. Use the language list below the sign-in button. On first use, enter a username and password, confirm the password and click **Create account**. The panel signs you in. On later visits, use **Sign in**. The account is separate from the firmware administrator. Each browser remembers its language.
4. Open **Client and panel → Connect to a network**. For the official service use `https://controlplane.tailscale.com`. For Headscale enter your own HTTPS URL, for example `https://headscale.example.com`. Enter a **Device name**. For browser login leave **Auth key** blank, or paste a one-time key for the selected server. Click **Connect**, review the changes and click **Apply**. For browser login, complete the authorization on your controller.

On a fresh install the panel listens on all IPv4 interfaces on port 8092. Router routing and firewall policy determine which networks can reach it. Use a trusted LAN, VPN or your own HTTPS reverse proxy for administration. To choose a different port during installation, run the downloaded script with `--port 8093`. Upgrades preserve the configured bind address, port and account.

### Upgrading to TailscaleKeen 1.11.1

Starting with 1.11.1, update directly in **Client and panel**. Starting with 1.12.0, an incomplete GitHub response triggers a second check by exact tag. If files are still being uploaded, check again later.

The project name now uses a lowercase **s**. Version 1.11.0 and earlier may report `Incomplete release assets` after the repository name change. If that happens, update the panel once over SSH. This command assumes an existing ARM64 installation with curl and preserves your current panel port and Tailscale client.

~~~sh
(set -e; f="$(mktemp /opt/tmp/tsk-update.XXXXXX)"; trap 'rm -f "$f"' EXIT; curl -fLsS --connect-timeout 15 --max-time 90 https://raw.githubusercontent.com/Zhanchuraev/TailscaleKeen/main/install.sh -o "$f"; sh "$f" --panel-only)
~~~

## Connection profiles

Open **Internet → Connection profiles**. The Tailscale client stores the profiles. One network can be active at a time.

1. Check the network name, account and ID in the list. Profiles can have the same display name.
2. **Save settings for comparison** records the active profile’s server, hostname, DNS, route acceptance, advertised routes and exit node settings on the router. This snapshot contains no login keys and is for comparison only.
3. Select **Add profile**, enter a unique name and hostname, and choose Tailscale or your own Headscale HTTPS server. Leave the key blank for browser sign-in. Signing in to an existing account may replace that profile's settings. A new login starts with tailnet DNS, route acceptance, route advertisements, Tailscale SSH and exit nodes off. Check which settings you need after login.
4. To use a saved profile, select it, review the change and confirm. Check the connection status. If prompted, follow the sign-in link, choose **Sign in again**, or wait for admin approval. To return, select the profile marked **Previous**.

**Use LAN or an independent management path before switching.** The current tunnel will disconnect. The selected profile can have its own routes and exit node. With active LAN access rules or a custom egress policy for exit node clients, switching is blocked to prevent transferring permissions between networks. Record those rules separately before deciding whether to disable them. Viewing profiles and comparing settings do not require disabling any rules. Let Taildrop transfers finish first.

Listing and adding profiles depend on the installed client’s capabilities. Profiles do not change the panel login. See [Tailscale fast user switching](https://tailscale.com/docs/features/client/fast-user-switching).

## Client controls and access

- In **System monitor**, **Disconnect** pauses the client and retains its registration. **Connect** resumes it with its saved settings. **Restart** briefly interrupts the tunnel. To leave a network, open **Client and panel → Sign out of Tailscale**. A new sign-in is required to reconnect afterward.
- In **Client and panel → Advanced settings**, **Tailscale SSH** enables the SSH server built into the Tailscale client. Access depends on your tailnet’s SSH rules. Configure Entware SSH separately in KeeneticOS.
- **Built-in Tailscale web client** enables the device’s interface on port `5252` over Tailscale. Opening that interface requires a route to the device and permission in the tailnet policy. Available management actions depend on control-server authorization support.
- **Firewall integration** selects how Tailscale uses netfilter. With `on`, Tailscale creates its chains and hooks them into the packet path. With `nodivert`, it creates chains and leaves the hooks to the administrator. With `off`, existing router rules handle the traffic. Account for Keenetic and other VPN rules before applying a change.
- Choose **Review settings** to see the proposed changes and commands. Apply the preview after checking it. If someone changes the settings in the meantime, refresh the page and prepare a new preview. Open **System monitor → Recent operations** to see a job’s result and its original command output.

## Routes, DNS and LAN access

### Delays during network rule refresh

In TailscaleKeen 1.19.3 open **Diagnostics → Network rule updates**. On some legacy Entware installations, a DHCP renewal triggers `95-tailscale-policy.sh`, which restarts `S07tailscale-policy`. Waiting for a missing exit route can delay subsequent callbacks by 20 seconds. The warning identifies a possible delay. It does not measure throughput.

1. Run the check again in the panel or run `tailscalekeen policy-hook-status` over SSH. The check reads the scripts without running them. Installing the update leaves them unchanged.
2. If a repair is available, review and confirm the change. The panel saves the original and checksums to `/opt/etc/tailscale-panel/policy-hook-v1.bak`. Only `/opt/etc/ndm/netfilter.d/95-tailscale-policy.sh` is replaced. S07 startup and exit node selection are preserved. The next network event uses the fast path.
3. Restore from the saved copy to recover the original callback and permissions. This can bring back the delay. The backup is retained. Both scripts are checked before any replacement.

Repairs require a known template and trusted directory permissions. Review custom or subsequently edited scripts manually. If S07 changes, the generated stand-alone callback skips synchronization to avoid applying stale rules.

### Public routes without an exit node

Open **Network rules → Route publishing**. A home router and an office router can publish different destinations. Another router or phone can use both sources at once. Unrelated traffic keeps its normal path.

1. Under **Publish → Domain and IP lists**, select **Add**. Name the list and enter exact domains, public IPv4 and IPv6 addresses or networks, one per line. You can import UTF-8 TXT. Saving a new list leaves it unpublished.
2. Select **Choose policy** in the list row, select an access policy and save. Review the resolved networks and confirm. Removing a rule keeps the list. Disable rules to withdraw their advertisements.
   For individual policies, leave global egress on the router default. The panel checks the router’s mark and routing table. The `TSK_PUB4` chain marks packets and connections arriving from Tailscale for the selected networks. Overlapping destinations across different policies prevent application. Native static routes and **Subnets and DNS** remain separate.
   List capacity depends on the compact JSON size. The catalog can occupy up to 512 KiB and the full request including the active projection up to 1 MiB. Check the size below the lists. Search live routes and browse them in pages of 50. Use public IPv4 network masks from `/14` to `/32`. [Publishing explicit IPv6 prefixes `/32`–`/128`](docs/routing-82.md) requires a separate opt-in and external IPv6. Receivers may impose stricter limits on prefix sizes and route counts.
3. Check route approval and access rules on the controller, including newly resolved addresses. Avoid duplicate prefixes across sources. Tailscale treats them as alternative paths to the same address.
4. Add clients under **Device access** on the receiving router. In **Receive**, choose **Add group** for a persistent rule or **Select devices** for a one-time assignment. Pick the sources, save reception and review the changes. Existing one-time assignments keep their scope.
5. On iPhone, use [ZHeadscale 0.19.0](https://github.com/Zhanchuraev/ZHeadscale/releases/tag/v0.19.0) or later. To publish from the phone, keep the tunnel connected and check which network the phone is using.

#### Named lists and split DNS

Grant trusted nodes **List access** on the publisher. This exposes all active IPv4 lists and DNS for their suffixes over TCP 42587 inside Tailscale. No WAN port forwarding is required. In [ZHeadscale 0.22.0](https://github.com/Zhanchuraev/ZHeadscale/releases/tag/v0.22.0) use the source's list selector. In a receiving panel, pick LAN clients and sources. Turn off **All routes from this device**, select lists per source, review and apply. Named filters support up to eight sources. Selections persist across pages and searches. Failed lookups do not switch a filter to all routes.

The optional LAN DNS listener accepts only selected IP/MAC pairs on their bridge. Configure conditional forwarding for those suffixes on the client to the router LAN address on port 42588 (UDP or TCP). Port 53 and DHCP are unchanged. ZHeadscale handles system DNS directly without this step. Newly seen subdomains expire after ten idle minutes (up to 1024 temporary names) and may need another refresh and Headscale approval. Until then, ordinary routing can apply. Apps using their own DNS may bypass split DNS. Use tailnet policy for network access enforcement.

**List exchange in 1.36.2.** Two updated panels can exchange up to 2,048 active named lists in pages of 256 within a 1 MiB catalog. Earlier readers cannot load catalogs larger than 256 lists. Upgrade both panels or keep at most 256 lists active. These limits are independent of the number of IP routes advertised. List access does not grant route access.

### Public route groups

1. Under **Device access**, select **Per device** and add clients. Joining Wi-Fi or plugging in a cable grants no group access.
2. Go to **Route publishing → Receive → Add group**. Name it and choose **All devices**, **Selected devices** or **All except selected**. The first and last options include future entries in **Device access**. Membership and exceptions use MAC addresses. Update the IP/MAC pair under **Device access** after an address change.
3. Choose sources, optional named lists and optional DNS on port 42588. DNS also requires client configuration. Save the group, save reception, review and apply.
4. Move specific groups above general ones with the arrows. For example, assign TVs to the home router first and all other clients to the office router second. Denied devices never participate.

**First match wins.** Exceptions continue to the next group. When no group matches, individual settings apply. To turn off automatic reception for certain devices, put a **Do not accept** group first. An unavailable source never triggers fallback to a lower group. Fixed permissions, private subnets, port limits, schedules, advertisements and Exit Node remain independent.

Up to 16 groups cover the 16 entries in **Device access**, with up to 64 sources per group. The eight filtered sources and 2,048 list assignments are checked separately for individual choices, group definitions and effective assignments. A list applied to three clients costs three assignments. Exceeding capacity rejects the edit. Switching off device access or removing the last device rule also clears groups after confirmation. Unfiltered external routes support /24–/32. A named list supports /14–/32.

As of 1.36.1, optional LAN split DNS considers all names in the received lists, including entries beyond 1,024. The most specific suffix wins. If sources conflict on that suffix, the panel does not fall back to a broader domain. An incomplete refresh pauses that client's split DNS until all selected lists are available. List filtering still supports up to eight sources and a response of up to 1 MiB per source.

In ordinary IP mode, the router refreshes domain IPv4 addresses via DNS. List subdomains separately. CDN answers may differ on the receiver, IPv6 can take another path and sites sharing an IP share its route. The panel checks whether all resulting prefixes, local subnets and preserved default routes fit in a single 128 KiB Tailscale argument including the flag and terminating NUL. Each command replaces the entire set. Oversized updates leave the existing announcements in place. Unresolved names are shown for review and do not produce routes. No default route is added. Ordinary Tailscale clients accepting subnet routes can use approved prefixes without the panel’s per-device controls.

**Before upgrading from the old integration**, disable service sharing and automatic import in the previous panel, clear old source selections on LAN clients and switch to system routing or a Keenetic policy. The previous version must remove its active rules. Installing the panel leaves third-party services alone.

### Manual subnets and DNS settings

Settings forms save separately. **Discard changes** resets only the form marked **Unsaved changes**. If you edit a field while the preview is loading, review the new values again. Drafts last only for the current page.

**No response** means the panel could not refresh its data. Retry from the warning to keep your edits. **Offline** means the router responded and reported that its running Tailscale client was offline.

In **Device access**, a single address such as `192.0.2.7` means `192.0.2.7/32`. The manual list also accepts dotted masks such as `192.0.2.0/255.255.255.0` for `192.0.2.0/24`. Disabling the policy and confirming the change removes the panel’s own netfilter hook.

| Task | How to configure it |
| --- | --- |
| Advertise a local network | Open **Subnets and DNS → Subnets behind this router**. Enter one local CIDR per line, for example `192.168.10.0/24`. Click **Review routes**, apply the changes, then approve the advertised routes on your Tailscale or Headscale controller. |
| Reach networks advertised by other routers | In **Subnets and DNS**, enable **Accept routes** and confirm. The advertising peer must be online, its route approved and the tailnet policy must allow the traffic. |
| Give one LAN device access | Open **Network rules → Device access**. Under **Keenetic segments**, select the LAN segment. Choose **Per device** as the **Access mode**, then click **+ Add from Keenetic**. Search by name, IP or MAC, choose the device and set **Access for this device**. Click **Review and save**, then **Apply**. Reserve its IP in Keenetic for a persistent rule. |
| Give different clients different networks | Add a separate client card for each device and tick its permitted subnets. Selecting all destinations on one card applies only to that client. Open **Advanced settings → Remote subnets** to add missing IPv4 networks, or click **Add networks from Tailscale**. |
| Allow an entire segment | Under **Keenetic segments**, select the segments. Under **Advanced settings → Access mode**, choose **All devices on selected segments**. Review the destination list before applying. Removing a prefix from the managed list also removes this section's restriction for that prefix. Turning off the feature restores the previous route-acceptance setting. |
| Configure DNS and subnet forwarding | **Use DNS settings from the server** applies tailnet DNS to the router client. SNAT rewrites the source for subnet traffic and usually simplifies the return path. The stateful filtering and incoming-connection options control different aspects of forwarding and peer access. Review their effect on your topology before applying. |

LAN access rules apply on the router to devices behind the selected interfaces. Tailnet permissions and approvals are managed on the controller. Overlapping local and remote subnets need an explicit routing design.

You can revoke existing permissions while a subnet route is unavailable. The panel checks routes for newly granted access.

### Choose access for each device

Open a client card in **Device access**. The **Access for this device** menu applies only to that card.

| Choice | Effect |
|---|---|
| **All Tailscale subnets** | Automatically follows eligible current and future IPv4 networks from all online primary subnet routers in this tailnet. The card shows active prefixes after you apply the rule. New destinations unique to this mode leave other clients' existing paths alone. |
| **Selected Tailscale devices** | Follows the chosen sources, including a phone that changes Wi-Fi. Select **Also allow manual subnets** to keep fixed exceptions. |
| **Manual subnets** | Tick specific networks. **Allow all** selects today's list. Add destinations under **Advanced settings → Remote subnets**. |
| **Block access** | Blocks IPv4 forwarding from this device's MAC and LAN segment to the router's Tailscale tunnel, including exit nodes. It does not switch the device to a WAN policy or block an independent VPN running on the device. |

The upgrade preserves existing permissions. A card with both fixed and automatic grants opens with **Also allow manual subnets** selected. Clear that box to follow the source alone. A fixed grant survives a source going offline. Removing a card removes its rule, including any explicit block. The shared managed list remains editable under **Advanced settings**.

### Follow a phone's advertised networks

1. Open **Network rules → Device access** in **Per device** mode. Select the LAN segment and the computer's card, or use **+ Add from Keenetic**.
2. Choose **Selected Tailscale devices**. Under **Subnets from Tailscale devices**, choose the phone by name and address and click **Add**. Leave **Also allow manual subnets** clear to follow that phone alone.
3. Click **Review and save**, verify the client, source and active networks, then click **Apply**. A source with no active routes stays configured until a route appears.
4. To replace a source, add its replacement first, then click **Remove** next to the old source. **Remove rule** removes the client card. Review and apply your changes. Deleting the last rule restores normal router policy.

The panel checks primary routes about every 20 seconds. When a phone changes Wi-Fi, its newly advertised and approved networks follow it. Automatic grants disappear when the source goes offline or withdraws a route. Manual grants stay in place. Sources are bound to stable node IDs in the current Tailscale network. Select the device again if it registers under a new ID.

Choose trusted sources only. Future subnets are included and per-device rules restrict other clients' access to managed destinations. Use manual subnets for a fixed list. You can receive more than 64 IPv4 prefixes, including /32 hosts. Search by name or address. Selecting matches includes all result pages and preserves other selections. Default routes, reserved ranges, local networks and conflicting routes are excluded. Exit node selection is independent. Configure subnet advertising, route approval and tailnet permissions separately.

**Policy size.** Starting with 1.30.0, capacity depends on clients, segments, ports and schedules. The panel allows 512 KiB for subscription CIDRs including repeats across lists, an estimated 1 MiB of LAN routing rules and an estimated 4 MiB of firewall rules. The separate automatic integration allows 512 KiB of destination commands per address family. Performance depends on the router.

Oversized edits fail as a whole before any changes. An oversized automatic update displays a warning and keeps only previous grants still confirmed by their source. If the full feed cannot be verified, the panel suspends dynamic grants. Manual rules stay in place. Automatic access resumes on the next successful refresh.

**Before upgrading**, check all-subnet subscriptions. If a source already advertises more than 64 networks, a subscribed device may gain access to networks beyond the old cutoff. Use manual selections for fixed permissions.

For root automation, `tailscalekeen lan-access-plan` and `tailscalekeen lan-access-apply` read up to 1 MiB of JSON from stdin. Send the complete policy in `params`. To apply, include the top-level `revision` returned by the plan. If another operator has edited the rules, review a fresh plan.

In `selected` mode send `bridges`, and use each exact `"IPv4 MAC"` row from `devices` as a key in `device_modes`, `grants` and `peer_grants`. Values for `device_modes` are `all`, `peers`, `manual`, `deny` or `mixed` (manual and selected sources). Both grant arrays must be empty for `all` and `deny`. Use stable peer IDs for `peer_grants` and prefixes from `subnets` for `grants`. The router calculates `peer_routes`, including the shared `*` entry for automatic access. Do not send this derived field.

## USB file manager

Open **Files → File manager** and select a USB drive. On the Entware drive you can browse only `/opt/share/tsk-public`. If it is missing, choose **Create folder**. Creating the folder leaves sharing off.

- Use **New folder** or **Upload file** in the destination folder. Uploads never overwrite existing files. **Download** saves a copy on your device.
- Choose **Actions → Rename** or **Move**. To move an item, browse to another folder on the same drive and click **Move here**. The panel blocks changes to shared paths and skips hidden and system files. Folders containing these files cannot be moved or renamed.
- **Actions → Send via Taildrop** sends a file directly from the router to an eligible device on your account.
- **Create link** opens a [public link](docs/public-links.md) draft. Check the settings before confirming. A folder link includes its subfolders and files added later.

Uploads and Taildrop transfers are limited to 2 GiB and 30 minutes per file. Leave at least 8 MiB free after an upload, or 240 MiB on the Entware drive. If a transfer stops without confirmation, check the destination before retrying.

## Files with Taildrop

Use **Files → Taildrop** for a one-time transfer or to save an incoming file to USB. Use **[Network drive](docs/client-coverage.md#network-drive)** to share a router folder.

- Select **Inbox → Refresh** to read the list from Tailscale. When the directory exists, use the copy button beside its path. The usual location is `/opt/var/lib/tailscale/files/<profile>-uid-<number>/`. Over SSH, run `tailscalekeen files-status` for a summary.
- **Download** saves a copy on your device. **Forward** sends a file directly from the router. To save an incoming file to a drive, choose **Save to USB**, select a separate folder with no shares and click **Save a copy**. All three actions keep the original in the inbox. If the name is taken, choose a different folder.
- To upload from a phone or computer, choose **Recipient → Select files → Send**. You can select multiple files. The picker lists online devices on the same account that can receive [Taildrop](https://tailscale.com/docs/features/taildrop) files.
- Use the **Transfer queue** to cancel a job or retry a failed transfer. Retries start from the beginning. If confirmation is missing, check the destination before retrying.

The queue runs up to two jobs at a time. Sending, forwarding and copying to USB are limited to 2 GiB and 30 minutes per file. The panel writes one file to USB at a time, including WebDAV uploads. The queue lives in the current browser tab. Keep it open without reloading or switching Tailscale profiles until the jobs finish.

In **Files → Network drive**, share a USB folder with selected devices over WebDAV or use native Taildrive if your network policy allows it. [Set permissions and test access](docs/client-coverage.md#network-drive).

Use the panel on a trusted network. HTTP leaves the browser-to-router connection unencrypted. Taildrop encrypts the transfer between Tailscale peers.

## Optional AmneziaWG 3.1

New installations use [official Tailscale Stable](https://pkgs.tailscale.com/stable/). Panel-only upgrades preserve the installed client and its settings. **Internet → AmneziaWG** offers an optional [third-party ARM64 build by LiuTangLei](https://github.com/LiuTangLei/tailscale/releases/latest). It replaces the Entware `tailscale` and `tailscaled` executables. The KeeneticOS kernel, control server address and panel port stay the same. Headscale requires no extra service.

**Before you start**, use the LAN or an independent management connection. Replacing the client and switching transports briefly interrupt the VPN. AWG applies to the whole node. Peers need a compatible client with a matching profile. Stock clients, including the official iPhone app, may lose access to this router and its subnets.

1. Check both versions in **AmneziaWG**. Select **Download and install Tailscale-AWG** and review the change. The panel verifies both SHA-256 digests and backs up the old files and state. Standard WireGuard remains active after installation.
2. Moving to an older base requires an additional checkbox. A downgrade is blocked when Tailnet Lock is enabled or its status is unknown. The panel rechecks this before switching. You can wait for a newer build instead.
3. You can generate and download a JSON profile before installing the fork. For a connection, select **AmneziaWG 3.1**. Generate one profile or load an existing JSON and share the same profile with compatible devices. The format is specific to Tailscale-AWG. WireGuard `.conf` files are unsupported.
4. Apply the profile, test a peer and the required subnets and confirm within 120 seconds. Without confirmation the panel attempts to restore the previous transport. The JSON contains a shared secret. Use a trusted channel and keep it out of screenshots and logs.
5. To return to stock, download the active profile first if you need it later. Select **WireGuard**, test and confirm. Choose **Restore official client**. The panel downloads the current stable release and checks the device identity, addresses and settings.

**Updates.** Stock clients use Stable. With Tailscale-AWG installed, the AmneziaWG page checks its own channel even in WireGuard mode and displays the official version for comparison. Opening the page checks the latest stable GitHub release. The ARM64 metadata must agree across the GitHub API, `BUILD-MANIFEST.json` and `SHA256SUMS`. These integrity checks rely on the same third-party publisher. Installing requires separate confirmation. Retry failed checks later. The panel never falls back to an older download.

Use `tailscalekeen awg-status` over SSH for status. For manual recovery over a connection independent of Tailscale, `tailscalekeen restore-official-client` reinstalls the official client and restarts the daemon. Verify `tailscale status` and connectivity to the devices you need.

## Sharing an Entware router with other networking tools

The network rules take into account [ZeroTier](https://docs.zerotier.com/route-between-phys-and-virt/), [HydraRoute Neo](https://github.com/Ground-Zerro/HydraRoute/blob/main/Neo/docs/CORE.md) and [NeoFit](https://github.com/pegakmop/neofit).

The panel applies rules without flushing entire netfilter tables. Cleanup checks rule ownership and detects external jumps into managed chains. An interface name or priority alone is insufficient to remove a rule. LAN access rules for Tailscale subnets match the intended outgoing interface.

For HydraRoute Neo and NeoFit, isolated tests cover preservation of neighbouring chains, marks and policy routing rules. We did not run full installations of these two packages in the test environment. If subnets overlap or you use custom policies, check the route from a specific LAN device before granting wider access. Keep an independent way to reach the router.

## Keenetic integration and internet exit

**OpkgTun.** The installer detects the supported client tunnel or selects an available OpkgTun for a fresh installation. Open **Keenetic connection → Check connection**. If the tunnel is marked **Missing**, click **Create Tailscale connection**. Review the proposed commands. A tunnel already held by a running client may require a brief interruption, so open the panel through the LAN for this operation. The panel checks that the same client comes back online. A grey firmware status indicator alone does not establish a tunnel failure. Use the peer connection diagnostic to check actual reachability.

**Use a remote exit node.** Open **Internet access → Internet through another device** and select an available peer. Enable local network access there if the router client should retain access to its nearby LAN while using that exit.

With a LAN access policy enabled, keep local network access enabled for the selected exit node. Device and segment permissions control access to the configured IPv4 subnets. If a subnet route disappears, access to that subnet pauses until the route returns.

**Exit node for LAN devices** (since 1.16.0)

1. Select an online exit node under **Internet through another device** and enable **Allow local network access**. All LAN devices on the Tailscale policy share the active profile’s exit node and switch to the backup together.
2. In Keenetic’s **Connection priorities**, find or create a policy that allows only the Tailscale `OpkgTun`. Its routing table must have an IPv4 default route through that tunnel.
3. Open **Internet access → Exit node for LAN devices**. Search registered clients by name, IP or MAC. Check whether the client inherits its segment’s policy or has an explicit assignment. **Block access** in **Device access** prevents a new Tailscale assignment.
4. Resolve any unsaved Keenetic changes first. Choose the policy for one device. Review its MAC and the policy change, then confirm. If the preview is stale, refresh and review again.

Confirmation saves the assignment in Keenetic without adding firewall rules. Upgrading leaves assignments unchanged. Check the public IPv4 address, DNS and IPv6 on that device before switching another.

**If the exit stops, the assignment stays in place and the device may lose internet access.** Even after deselecting the exit, you can choose **Use segment policy** or another available policy without Tailscale and confirm.

**Exit node failover** (since 1.15.0)

1. In **Internet access → Internet through another device**, choose a primary exit node. The panel checks connectivity after the change. Use **Check internet access** to repeat the test.
2. Rank one to four available backup nodes and confirm failover. Each must be approved as an exit node.
3. After three consecutive failed checks the panel verifies the profile and selects the first available backup. Further failures can move traffic to the next backup. LAN preferences are preserved and direct internet access is never selected automatically.
4. With automatic return enabled, five successful checks on the backup while the primary is online allow a trial return. A separate HTTPS check through the primary confirms it. If that fails, the panel attempts to restore the previous backup and delays another return for at least 30 minutes. Six switches per hour are allowed, with an exception for rollback. Existing pairs retain manual return.
5. If a command is unconfirmed, check the selected node and configure failover again. Restarting the panel never replays an uncertain command. Manually changing the exit disables the old rule. Disabling failover leaves the current exit in place.

HTTPS checks originate on the router, bound to its Tailscale interface, and target `www.gstatic.com/generate_204` and `cp.cloudflare.com/`. One HTTP 204 is sufficient. A failure requires two independent network failures or a confirmed offline node with no successful probe. A DNS or certificate error, an unverified route or missing external IPv6 alone will not trigger a switch. Manual checks cannot trigger failover. This verifies IPv4 via the selected exit. Test clients using a separate Keenetic LAN policy from those devices as well.

**Offer this router as an exit node.** Open **Internet access**, enable **Share internet with Tailscale devices**, click **Review and apply**, approve it on the controller and select the router on a second device. The router can either use another exit node or advertise itself as one. The preview shows any related changes. For incoming exit traffic, select system routing, an available WAN or a Keenetic policy. With an explicit exit selected, the panel blocks that traffic if the exit becomes unavailable. LAN and private destinations are excluded from this selection.

The supported Entware client layout uses `/opt/bin/tailscale`, `/opt/bin/tailscaled`, `S06tailscaled` and `opkgtun0` through `opkgtun15`. Existing supported policy integrations retain ownership of their routing. Fresh installations use dedicated hooks and chains. Conflicts with existing routing rules require review.

For recognized legacy KGTS installations the installer migrates policy reconciliation to Go, retains the device-specific settings, and backs up replaced files under `/opt/etc/tailscale-panel/native-legacy-backup/`. The journal is `native-legacy.json` in the panel settings directory. An `unrecognized_preserved` result means custom third-party hooks were left in place. A `needs_review` result calls for inspecting that integration over SSH. Custom applications may still need their own Entware packages.

### Site routes

Since 1.17.0, open **Internet access → Site routes**. Choose the tab based on where the request starts.

**Via exit node** routes selected sites for devices behind this router. The panel uses the router's DNS routes here, so Headscale does not need App Connector support.

1. Use KeeneticOS or NetcrazeOS 5.1 or later with dns-proxy and [DNS routes](https://support.netcraze.ru/air/nc-1613/en/51150-dns-based-routes.html). Check that the Tailscale OpkgTun interface is registered and listed in connection priorities. Select an online remote exit node and enable **Allow local network access**.
2. The device must use the default policy and the router's DNS. A browser DNS override or another policy can change the path. Enter one domain such as `example.org` without a scheme, path, port or wildcard. Use Punycode for international names.
3. Review the change and confirm. The panel creates one group per domain, up to 32. Each rule covers all subdomains and can affect other sites sharing an IP address. If the exit node is unavailable, the site may be unreachable.
4. From the device, compare the site's path with a control site on a different IP address. The counters only show addresses learned through DNS.
5. **Pause** restores normal routing and keeps the domain group. **Resume** uses the currently selected exit node after checking its availability. To remove the group too, click **Delete** and confirm.

The panel checks for overlapping domains and reads back the configuration after writing. It protects other groups and manually modified rules from deletion. If the router has unsaved settings, review them in its own web interface before refreshing the list.

**App Connector** lets other Tailscale devices reach selected sites through this router. Configure domains, tags and access rules [in Tailscale](https://tailscale.com/docs/features/app-connectors/how-to/setup). Check that the router is online, IPv4 forwarding is enabled and the tagged device has the required access. Click **Enable App Connector** and confirm. Verify route approval on the controller and site access from another client. The panel disables activation on Headscale. You can turn off an existing role if the client reports it.

Run `tailscalekeen site-routes-status` and `tailscalekeen app-connector-status` for summaries without domain names.

## Devices, diagnostics and backups

- **Dashboard and clients.** See connection status, Tailscale IPv4/IPv6 addresses, direct or DERP transport and traffic counters. Use the copy button next to an IP address. Open the device details to add a note or store a link to its web interface.
- **Connectivity.** Use netcheck to inspect UDP and DERP availability. Peer ping shows the path to a selected device. TSMP checks the Tailscale/WireGuard tunnel. An application such as RDP can still have its own firewall or authentication requirements.
- **Health and logs.** Check services, the panel's own memory use, free storage, recent jobs and diagnostic messages. The downloadable support report omits account names, addresses and registration keys. Treat ordinary logs and configuration backups as private.
- **Settings backups.** Create, download, import, restore or delete a snapshot of supported client settings. Review the restore preview. Keep a separate protected backup of Entware and device keys for full disaster recovery.
- **Find a setting.** Click the magnifying glass next to the gear, or press Ctrl+K (⌘K on Mac) outside a text field. Try “DNS”, “password” or “Wake-on-LAN”. Click a result or use the arrow keys and Enter to open and highlight a setting. Press Esc to dismiss. Queries stay in your browser.
- **Sign-in help.** Below the language selector, **Can't sign in** lets you copy the SSH command. If copying is blocked, copy the selected text manually. **Support center** links to the setup guide, GitHub project, releases, issue tracker and contact email.
- **Panel account and port.** Change credentials by confirming the current password. To change ports, open the proposed new address and confirm within 120 seconds. For a forgotten password run `tailscalekeen reset-password` over Entware SSH, then create a new account. This resets the panel login and sessions.

## Upgrade an existing panel

When updating the panel, the installer also restarts an active S07 routing service previously migrated to Go by TailscaleKeen. It checks the executable, routing table, mark, route count and exit state. A failed check triggers rollback. Custom and inactive S07 services are left alone.

When updating the **client**, the panel records working tunnel routes in table 52. It rechecks routes still advertised by the network and previously working Tailscale rules after startup. Persistent loss triggers rollback. Diagnostics check iptables chains in `nodivert` mode and also check jumps in `on` mode. The check is skipped for `off` and unknown firewall backends.

**If session validation prevents sign-in on 1.9.1**, connect to the Entware shell over SSH and run `tailscalekeen update`. Wait for the panel update to finish, check `tailscalekeen --version` (1.9.2 or later) and reopen the sign-in page. Your password and Tailscale settings are preserved.

After signing in, open **System monitor**. The panel checks the stable releases of Tailscale and TailscaleKeen in the background. When an update is available, the monitor shows the component, its installed and available versions, and an update button. Select the button, review the change and choose **Apply** to install it. Checking at sign-in does not start an installation. Updating the Tailscale client briefly interrupts the tunnel.

Open **Release notes** in the notice to see the panel release, the AWG release or the official Tailscale changelog. The panel footer links to the GitHub project.

Open **Client and panel → Update TailscaleKeen WebUI**, review the version and click **Apply**. The update checks the release, keeps the previous code, restarts the web panel and probes its HTTP API. The result appears in the update window. Sign back in after restart. The panel account, port and client registration are preserved. Allow at least 64 MB of free space for a panel-only update.

For version 1.2.0, use the SSH command with `--panel-only` above. Keep Python until the migration succeeds in case you need to roll back. The new service, CLI and updates run without Python.

The equivalent SSH commands are:

```sh
tailscalekeen check-update
tailscalekeen update
tailscalekeen status
```

On the standard channel the **Update Tailscale client** button fetches an official ARM64 build and restarts `tailscaled`. If your only path is through that client, arrange a LAN or independent management path first.

## Remove

Preview what would be removed:

```sh
tailscalekeen uninstall --dry-run
```

To **remove the panel and its managed Tailscale client**, including the local device registration, panel account and managed rules:

```sh
tailscalekeen uninstall --purge
```

Shared Entware packages and other applications stay installed. Remove the old node from your controller separately if desired.

## Files and troubleshooting

| Item | Location |
| --- | --- |
| Installed panel and Go server | `/opt/share/tailscale-panel/` |
| Settings, account, notes, backups, update results | `/opt/etc/tailscale-panel/` |
| Panel and Tailscale services | `/opt/etc/init.d/S98tailscale-panel`, `/opt/etc/init.d/S06tailscaled` |
| Panel log | `/opt/var/log/tailscale-panel.log` |
| Previous panel after an in-app update | `/opt/share/.tailscale-panel-previous` |

If the page will not open, check `tailscalekeen status`, the configured bind address and port, then network reachability from the client. For a missing remote subnet, check both route approval on the controller and the selected device's LAN access rule. When reporting a problem, include the router model, software versions and the sanitized support report. [Security policy](SECURITY.md)

## Build from source

Use Linux, the Go toolchain pinned in `scripts/go-version` and Node.js for the JavaScript syntax checks.

```sh
go test -mod=vendor ./...
node --check web/i18n.js
node --check web/app.js
sh tests/lan-netns.sh
go run -mod=vendor ./scripts/buildrelease
```

On an ARM64 Linux host with Docker, run `sh tests/no-python.sh` to exercise the installer and CLI in a Python-free container.

Use the Go version pinned by the release workflow when reproducing published files. `dist/` contains the release assets for the router. The router does not need the Go compiler. TailscaleKeen is an independent MIT-licensed project for Keenetic and Netcraze users.
