# What you can configure in TailscaleKeen

[Installation and setup](../README.md) · [Русский](client-coverage.ru.md)

To share an application on the router with people in your Tailscale network, open **Network rules → Ports and services**. You can leave the WAN port forwarding settings in KeeneticOS untouched.

| Goal | Where to configure it | Example address for a client |
| --- | --- | --- |
| Access a LAN device from selected peers | **LAN devices** · one port per rule | `https://nas.example.org:9443/` |
| Reach an app by router name and port | **Router** · Tailscale Serve | `http://router:18080/` |
| Reach several apps on one port | **Router** · different paths | `http://router:18080/photos/`, `http://router:18080/music/` |
| Give each app its own name and virtual IP | **Services** · Tailscale Services | `http://photos.<tailnet>.ts.net/`, `http://music.<tailnet>.ts.net/` |
| Read a USB file or website | Files and sites | Choose devices for each rule |
| Mount a shared folder | [Files → Network drive](#network-drive) | WebDAV at the address in the rule or native Taildrive |
| Browser proxy | Proxies | SOCKS5 or HTTP, public TCP destinations on ports 80 and 443 |
| Allow public internet access | [Tailscale Funnel](https://tailscale.com/docs/features/tailscale-funnel) | Explicitly confirm public access. Unavailable on Headscale |

Replace `router` and `<tailnet>` with names from your network. Use the address shown in the rule and test it from a **second** device connected to the same tailnet. The network policy must allow the recipient to connect. If an app trusts all requests from the router, check its own authentication settings before sharing it.

Run `tailscalekeen serve-status` over SSH for a read-only JSON view of the same rules and client capabilities.

## Files, sites and proxies

1. Open **Network rules → Ports and services → Files and sites → Add share**. Enter a name and a free port. Port suggestions take existing listeners into account.
2. Choose a file or browse into a folder and select **Use this folder**. Static sites need `index.html` or `index.htm`. Sharing includes subdirectories. Keep private documents outside this folder. Sites run in a browser sandbox without server-side scripts.
3. On an Entware drive use **Create folder** and confirm to create an empty `/opt/share/tsk-public` without enabling network access. Only this subtree is available. On a separate USB volume choose a file or directory below the root. System directories, hidden files, links and nested mounts are excluded.
4. Select permitted devices, enable the rule, review and confirm. Copy the active address and open it over HTTP from an allowed Tailscale peer using the exact address and port. Tailnet policy must allow the connection. Disable the rule and confirm to revoke access. Files stay on disk.

For **Proxies**, choose SOCKS5 or HTTP. Configure the client with the matching type, router Tailscale address and port. Tailscale identifies each device without a separate password. TCP CONNECT and plain HTTP requests are restricted to public addresses on ports 80 and 443. UDP, private networks and local interface addresses are blocked. Existing router routing policies apply.

Each profile supports up to 32 file, site, WebDAV and proxy rules combined, 64 recipients per rule and 24 concurrent connections across these rules. Switching profiles closes previous connections. Use **Refresh** to check status. For inactive shares check the USB drive, path, port and Tailscale connectivity, including incoming permissions.

### Network drive

**Files → Network drive** offers two ways to share a folder. For a one-time transfer, use [Taildrop](../README.md#files-with-taildrop). **Save to USB** in the inbox saves a copy without creating a share. Choose a separate folder outside all shares. The panel checks for overlaps with active rules. Check any other file servers on the router separately.

**WebDAV through the panel** also works with Headscale. You grant access to individual devices. The panel must be running and the network policy must allow connections to the selected port.

1. Under **WebDAV folders**, click **Add folder**. Enter a name and a free port, browse to a USB folder and click **Use this folder**. Sharing includes subfolders. On Entware, prepare separate subfolders under `/opt/share/tsk-public` for private copies and shared files.
2. Select **No access**, **Read** or **Read and add** for each device. Select **Enable sharing**, click **Review changes** and confirm.
3. Copy the full HTTP address from the active rule. Enter it in a WebDAV client on an allowed device connected to Tailscale. To test read access, open the address in a browser. The panel identifies the device through Tailscale without a separate password.
4. To test write access, upload a small file under a new name. Clients that require file renaming or locking may only be able to read. Disable the rule and confirm to revoke access. Files stay on the drive.

The panel accepts `PUT` with a known file size up to 2 GiB and a 30-minute transfer limit. Overwriting, deleting, moving files and creating directories are unavailable over WebDAV. The panel allows one USB write at a time across Taildrop copies and WebDAV uploads.

- If you receive `429`, wait for the current write to finish and retry.
- A `507` during upload means too little space would remain on the drive. The panel reserves 240 MiB on the Entware drive and 8 MiB on a separate drive.
- Directory listings via `PROPFIND` support depths 0 and 1. If a folder contains over 2,048 entries, the server returns `507` to avoid giving the client a partial listing.

**Native Taildrive** runs in the router’s Tailscale client. Availability depends on the client and the coordination server.

1. Review the [Taildrive policy](https://tailscale.com/docs/features/taildrive). In Tailscale, the router needs the `drive:share` attribute, recipients need `drive:access`, and the network policy needs `grants` for `tailscale.com/cap/drive`. The panel leaves that policy unchanged. **Existing permissions may allow changes and deletions throughout the folder.**
2. Click **Add to Taildrive**. Select a dedicated USB folder. On an Entware drive choose a subfolder under `/opt/share/tsk-public`. Enter a unique name of up to 63 characters, such as `family-photos`. Use lowercase letters (a–z), digits, hyphens and underscores, starting with a letter or digit. Review and confirm the permissions. The panel stops adding shares when the client has 32.
3. On the receiving device connect your WebDAV client to `http://100.100.100.100:8080/`. Open your network, the router and the shared folder. If your network lacks Taildrive support, use WebDAV through the panel.
4. Click **Stop sharing** to revoke a share created by the panel in the current profile. This keeps the files on disk. Manage other shares with the tool that created them. If a change is unconfirmed, refresh the list and test access before retrying.

### Public Funnel links

Use only for applications intended for the public internet. Select a local HTTP application bound to `127.0.0.1` and one of the offered HTTPS ports. The panel checks the application and requires explicit consent. Verify the link from an external network. Revoke it from this tab. Manage manually created publications with their original tool.

Availability requires an official Tailscale network, MagicDNS, HTTPS and permitted Funnel ports (443, 8443, 10000). Tailscale manages public links and can keep them running while the panel is stopped. If the result is uncertain, check `tailscale funnel status`.

## Public route groups

1. Under **Device access**, select **Per device** and add clients. Joining Wi-Fi or plugging in a cable grants no group access.
2. Go to **Route publishing → Receive routes → Add group**. Name it and choose **All devices**, **Selected devices** or **All except selected**. The first and last options include future entries in **Device access**. Membership and exceptions use MAC addresses. Update the IP/MAC pair under **Device access** after an address change.
3. Choose sources, optional named lists and optional DNS on port 42588. DNS also requires client configuration. Save the group, save reception, review and apply.
4. Move specific groups above general ones with the arrows. For example, assign TVs to the home router first and all other clients to the office router second. Denied devices never participate.

**First match wins.** Exceptions continue to the next group. When no group matches, individual settings apply. To turn off automatic reception for certain devices, put a **Do not accept** group first. An unavailable source never triggers fallback to a lower group. Fixed permissions, private subnets, port limits, schedules, advertisements and Exit Node remain independent.

Up to 16 groups cover the 16 entries in **Device access**, with up to 64 sources per group. The eight filtered sources and 2,048 list assignments are checked separately for individual choices, group definitions and effective assignments. A list applied to three clients costs three assignments. Exceeding capacity rejects the edit. Switching off device access or removing the last device rule also clears groups after confirmation.

## Access a LAN device

1. Open **Ports and services → LAN devices → Add rule**. Only connected clients with an unambiguous IPv4, MAC and local segment are offered. Reserve the NAS address in Keenetic if it changes frequently.
2. Select the NAS and **Synology DSM · HTTPS**. Keep device port `5001` and choose a free Tailscale port such as `9443`. Name the rule and select the permitted peers. A temporarily offline laptop can be included.
3. Leave the domain empty or create an A record for `nas.example.org` pointing to the **router's Tailscale IPv4** in your network DNS. The NAS must accept this host name and present a matching certificate. The panel passes TLS through unchanged and does not issue certificates or rewrite HTTP headers.
4. Save the rule disabled. **Check** connects to the device from the router without sending application data, reports listener status and checks the custom A record. Clients may see different DNS answers.
5. Enable and confirm the rule, then open the copied address from an allowed peer. Verify app login and denial for a different peer. Network ACLs and router inbound settings must allow the port. The app sees the router as its source, so keep app authentication enabled.

The panel must be running. Use a separate port for each service. The relay supports private IPv4 targets, 64 rules per profile, 64 peers per rule and 32 concurrent connections overall. Select TCP media transport for RTSP. WAN ports are unchanged. Existing LAN and subnet route access remains independent.

If the IP or MAC changes, reselect the device. If a port conflicts with Serve, Funnel or another application, choose another listening port. Run `tailscalekeen lan-services-status` to count eligible devices, peers and saved rules without printing addresses. Check listener status in the panel.

## Share your first port with Serve

Suppose a web app on the router already responds at `http://127.0.0.1:8080`. The address `127.0.0.1` here refers to the router itself.

1. Open **Router → Add rule**.
2. Select `HTTP` as the **Protocol**, enter `18080` for **Listening port** and `/` for **Path**.
3. Enter `http://127.0.0.1:8080` under **Local target**. The shorthand `8080` works for this example.
4. Select **Review**. Check both port numbers, then select **Apply**.
5. Open `http://router:18080/` from an authorized device. The short name requires working MagicDNS. If it does not resolve, try the router's full tailnet DNS name.

This sets the [Serve `--http` flag](https://tailscale.com/docs/reference/tailscale-cli/serve). Tailscale listens on the first port. The app already listens on the local port. For a second app, use another listening port or path. When using paths, test images, redirects and sign-in. Apps that redirect to the site root often work better on distinct names or ports.

| Protocol | How traffic reaches the application |
| --- | --- |
| HTTP | The browser uses HTTP inside the tailnet. Tailscale proxies requests to the local web app. |
| HTTPS | Tailscale accepts HTTPS and forwards requests to a local web app such as `http://127.0.0.1:8080`. |
| TCP | Forwards the stream directly to a target such as `tcp://127.0.0.1:9000`. The app handles TLS if needed. |
| TLS → TCP | Tailscale terminates TLS and forwards a plain TCP stream to the application. |

For HTTPS and TLS termination, check MagicDNS and [certificate provisioning](https://tailscale.com/docs/how-to/set-up-https-certificates). Use the fully qualified DNS name. It may appear in public certificate transparency logs. The network policy still controls access to the application.

Serve accepts a port number or a target on `127.0.0.1`, `localhost` or `[::1]` with an explicit port. For an app running on another LAN device, use the **LAN devices** tab. Leave the path out for TCP. This editor does not forward UDP.

## Two names, two applications and nginx

[Tailscale Services](https://tailscale.com/docs/features/tailscale-services) gives each Service its own virtual IP. Two Services can therefore use the same listening port. Check that the controller supports Services and that the router runs Tailscale 1.86 or later with the `--service` flag.

**Before tagging the router**, check how it will retain access to your networks. Official Tailscale requires a [tagged Service host](https://tailscale.com/docs/features/tags). Tagging replaces the user identity and changes which permissions apply. Tagged nodes cannot use [Taildrop](https://tailscale.com/docs/features/taildrop). If you need file transfers to this router, consider Serve on the device name.

1. In the Tailscale admin console open **Services → Advertise → Define a Service**. Create `photos` and `music`, specifying `tcp:80` for each one. Grant the intended users access to these Services.
2. In TailscaleKeen open **Network rules → Ports and services → Services → Add rule**. Create, review and apply each of the following rules separately.

   | Service name | Protocol | Listening port | Path | Local target |
   | --- | --- | --- | --- | --- |
   | `svc:photos` | HTTP | 80 | `/` | `http://127.0.0.1:8081` |
   | `svc:music` | HTTP | 80 | `/` | `http://127.0.0.1:8082` |

3. In the admin console open **Services**, select each Service and choose **Service hosts → Approve** for the router unless automatic approval is already configured. Check all ports in the Service definition. Saving the router rule alone does not confirm approval.
4. Open both full names from a second device. Linux clients before Tailscale 1.94 may need route acceptance enabled to discover Services. Clients on 1.94 and later can use Services independently of that setting.

**If nginx already serves both names on one port**, both rules can point to the same address, such as `http://127.0.0.1:8080`. Set each site's `server_name` in nginx to the corresponding full Tailscale DNS name. [nginx selects a site using the Host header](https://nginx.org/en/docs/http/request_processing.html). Reject unexpected names in the default virtual server. The panel preserves existing nginx configurations. Register your own domain separately. If the applications already listen on separate ports, the example in the table works without nginx.

**For Headscale**, check the [features of your installed version](https://headscale.net/stable/about/features/). The presence of a client command alone does not establish support for Service virtual IPs or certificate issuance by the controller. Start with a router HTTP rule if supported by your client. For custom names you can also use [Headscale DNS records](https://headscale.net/stable/ref/dns/) pointing to the router's Tailscale address and forward TCP to local nginx. Configure DNS, virtual hosts and certificates separately for that setup.

## Custom names in Domains and nginx

1. Point internal DNS names such as `wiki.example.org` and `photos.example.org` at the router's Tailscale IP. Use a domain you control.
2. Choose the built-in engine or an installed Entware nginx in **Domains and nginx**. Add exact names and loopback HTTP application ports, for example 8080 and 8081. Enable the entries and confirm.
3. In **Router**, add a **TCP** rule from port 80 to `tcp://127.0.0.1:18081` if 18081 is your local proxy port. Leave PROXY off. Check port availability and network permissions first. If using another listening port, include it in the browser URL.
4. From another device, test `http://wiki.example.org/` and `http://photos.example.org/`. The proxy matches the exact Host header. It does not provision DNS, certificates or WebSocket support. Enforce access at the Tailscale port and in each app. A host name alone is not an access control.

The nginx engine validates and starts a separate Entware process with a private Unix socket. It leaves the firmware web server and existing nginx files intact.

## Port ranges and PROXY

Enter a start and end port for a new router or service rule. For example, 9000–9003 with local base 8000 maps to 8000–8003. Add two to eight ports at once and edit individually afterwards. If configuration changes externally mid-operation, check actual rules before retrying. Enable PROXY v1 or v2 only for TCP or TLS → TCP when the backend expects the header.

## Network catalog

Allow a specific second router to view the first router's catalog. On the second router, open **Network catalog**, pick the source and request entries. Both routers need compatible panels and TCP 42589 over Tailscale. Headscale also works when peer identity is available. There is no network scan. Entries include root web and TCP Serve rules, approved advertised services and active LAN shares granted to the requesting device. Listing grants no connection rights. A browser follows links from the user's device, which needs its own access.

## Rule backups

Use **Rule backups** to download JSON or save a router copy. The panel automatically retains the last five non-empty states per section and profile before edits. Consecutive duplicates are merged. Files can contain private addresses, names and IDs. Keep them private.

Load a saved copy or upload JSON up to 768 KiB. Review and apply Serve and Services rules individually. Define services and obtain any required approvals separately. New and changed LAN and domain entries are restored disabled. Existing domain rules retain their engine and port on merge. LAN restoration requires the original profile and known peers. Unrelated entries stay in place. Funnel links, catalog permissions, USB shares, WebDAV rules, Taildrive shares, forward proxies and unsupported handlers are excluded.

## Editing and troubleshooting

- **If you configured rules over SSH**, refresh the list first. You can change the local target of a supported rule or remove that individual rule. To change the listening port or path, add and verify the replacement before removing the old one. If the configuration changes during review, refresh the list and review the changes again.
- **If the port is in use**, check the protocol and path. All paths on one hostname and port share one protocol. Paths such as `/photos` and `/photos/` conflict. Use distinct paths or ports for different applications.
- **Before removing the last rule of a named Service**, select **Pause** (`drain`). This router stops accepting new connections on all ports of that Service. Wait for active connections to finish. To use the saved rules again, select **Advertise** (`advertise`).
- **Read-only entries** protect configurations the editor cannot fully represent, including externally managed Funnel links, temporary foreground rules and files shared through Serve. Manage them with the original tool. To check over SSH, use `tailscale serve status --json`. Review the output before sharing it.
- **If the site won't load**, check the local app, rule address and protocol, host approval and recipient permissions. Check whether **Subnets and DNS** blocks incoming connections. A successful ping to the router alone does not verify HTTP access.

## Find a subnet source

[Network health](../README.md#network-health) lets you search devices and prefixes, compare overlaps and check table 52. Both IPv4 and IPv6 host and subnet routes are shown. Default routes are excluded from overlap detection. A prefix on the tunnel interface cannot identify which redundant peer carries traffic.

## Check connectivity

Open **Management → Diagnostics → Test a device**. Choose a device, select **Full device check** and click **Test device**. You can also repeat each test individually.

- **Path** shows how this particular probe reached the device. It can go directly, through a DERP server or through a peer relay.
- **TSMP** checks packet delivery inside the tunnel. If TSMP succeeds but **ICMP** times out, the device may block regular ping. **PeerAPI** checks the built-in Tailscale service on that device.
- **MagicDNS** compares A (IPv4) and AAAA (IPv6) records from Tailscale's internal resolver with the selected device's addresses. Test a separate Service name from the receiving device.
- **Show DNS settings** displays DNS acceptance, the network domain, resolvers, search domains, split DNS rules and certificate domains where available. Details depend on the client.

## My routers

Update both panels to 1.35.0 or later and connect both routers to the same Tailscale or Headscale network. Network policy must allow connections to the remote panel on TCP port `8092` at its Tailscale IPv4 address. No WAN port forwarding is required.

### View an office router from home

1. Sign in to the **office router**. Open **Management → My routers → Router access**. Find the home router by name or IP and verify its address.
2. Select **View** to share metrics, advertised routes, settings and LAN client details. Choose **View and wake** if you also want to wake an office computer from home. Click **Review changes** and confirm.
3. At home, open **My routers → Routers**, click **Refresh** and select the office router by name. Use the **Router** selector to switch views while staying in the home panel. The **Panel** link opens a separate sign-in at the remote Tailscale address. The computer running your browser needs its own route to that address.
4. To revoke access, choose **No access** on the office router and confirm. You can remove a grant even if the device has left the network.

**Who gets access.** Other nodes have no access by default. Each grant is one-way and tied to a Tailscale node in the current profile. Any process on that node that can reach the panel over Tailscale can use the grant. Trust only devices you control. A router can grant access to up to 32 nodes. The overview excludes passwords, browser sessions, API tokens and logs.

### Read a router's details

- The overview shows panel and client versions, uptime, one-minute load average, memory usage and the advertised route count.
- **Clients** retrieves LAN names, IPs, MAC addresses, segments and online status on demand. With wake permission, click **Wake on LAN** beside an eligible offline computer and confirm. The office router sends the packet. Refresh after a few seconds to check whether the computer came online. [Wake-on-LAN setup](../README.md#wake-a-computer).
- **Routes** lists the router's own advertisements, excluding default exit routes. Check approvals on the controller. The panel highlights overlaps with the current router's advertised prefixes. Identical prefixes may provide failover.
- **Compare** highlights differences in client version, DNS and route acceptance, exit node settings, LAN access, incoming connection blocking and SNAT. It never changes these settings automatically.

The report displays up to 256 clients, 512 routes and 128 overlaps. A warning indicates a partial comparison. These display limits do not restrict route advertisements.

**If a router is missing**, check how it appears in Tailscale. The panel checks up to 32 peers, prioritizing those already granted access on this router. Other candidates must run Linux and either have subnet routes or have `keenetic`, `netcraze` or `router` in their name. Matching is case-insensitive.

Expand **Unreachable and offline peers**. Check the panel version, connectivity on the standard port and whether Tailscale allows incoming connections. For **Access required**, grant permission on the router you want to view.

### Remote management

Update both panels to 1.40.0 or later. On the office router, open **My routers → Router access** and grant the home node **Router administrator**. At home, refresh **My routers → Routers** and select **Manage** in the office row. This one-way permission applies to the entire Tailscale node. Revoke it on the office router.

Review the destination and the proposed changes. After applying network settings, verify connectivity and select **Keep changes** within 120 seconds. Select **Undo changes** for an immediate rollback. Without confirmation the remote panel starts recovery automatically.

- Select an exit node, change DNS and route acceptance, advertise private IPv4/IPv6 subnets, toggle existing publication lists or manage access for enrolled LAN clients.
- Copy selected settings from another router or restore a compatible local backup. The four supported settings are DNS acceptance, route acceptance, SNAT and stateful filtering. Backup files stay on the target.
- Diagnostics include status and recent events. Administrators can wake clients, run updates, create backups and restart the panel or Tailscale. Restarting Tailscale interrupts connectivity. Backup creation and service restarts run after approval without a rollback timer.
- If the reply is lost, refresh status before retrying. The target records recovery data before changing settings and resumes recovery after a panel restart. If recovery fails, check connectivity and the active profile on the target.

### Update multiple routers

**First upgrade from 1.35.0.** Sign in to each router separately and update its panel to 1.36.0 or later under **Client and panel** (`#system`). This page remains available for local updates. For a shared queue, all participating panels must be reachable on TCP port `8092` over Tailscale IPv4. Check both directions and synchronize the clocks. The controlling router sends the job and each recipient verifies that it can reach the controller over Tailscale.

**Grant permission.** On each remote router, open **My routers → Router access**, choose the controlling node and confirm **View and update**. To retain Wake-on-LAN, select **View, wake and update**. The entire node can initiate installation without another confirmation on the remote router. **View** and **View and wake** do not grant update rights. Upgrading the panel adds no permissions.

**Run now**

1. On the controlling router, open **My routers → Updates**. Under **Component**, choose **TailscaleKeen panel** or **Tailscale client**. Client updates use the official stable channel and exclude AWG clients. Replacing the client briefly interrupts the VPN on the router being updated.
2. Choose **Now → Check for updates**. Tick individual routers or click **Select available**. A run can include up to 32 routers, including the controlling router. If selected, it updates last.
3. Click **Review and update**, check the targets and versions, then confirm. If the release changed, check again. The queue updates one router at a time. You may need to sign in again after your panel restarts.

**Scheduled updates.** On the controlling router select a component, **On a schedule**, weekdays, a UTC time and the routers. Click **Review schedule** and confirm. Automatic updates are off by default. This router stores one schedule per network. At the selected time it checks the stable release and installs available updates without asking again. You can close the browser. The controlling router must be running on the selected network. A missed minute does not trigger a late installation. To stop scheduling, click **Disable schedule** and confirm.

**If connectivity fails.** Each recipient saves a settings backup and the previous version's files before installation. It checks the original network, settings and return connection to the controlling router after installation. If that check fails, the recipient attempts to restore the previous version. An error stops the queue. Routers that already completed their updates keep their new versions.

**Update history** retains the last 20 runs. Expand a run to see each router's status. **Rolled back** confirms recovery. For **Failed** or **Interrupted**, check the installed version, connectivity and access on the router. Verify that installation has finished before retrying. Starting with 1.36.2 an installation failure, interruption or rollback pauses the saved schedule. Review its settings and confirm before resuming. Missed runs are not replayed. Recreate schedules already cleared by an older version. Updated peers show the remaining cooldown. Installs wait for the pending reboot window to clear. If the router was offline before installation or denied access, check the configuration before the next scheduled run.

## Other client features

| Task | Where to find it |
| --- | --- |
| Connect the router to Tailscale or Headscale | **Client and panel → Connect to a network**. Select a server and use browser sign-in or an auth key. One network is active at a time. |
| View status, devices, addresses and traffic | **System monitor** and **Devices**. The router stores notes and links locally. |
| Compare routers or wake a computer at another site | **Management → [My routers](#my-routers)**. Grant access on each router individually. |
| Advertise or accept subnets, configure SNAT, filtering and DNS acceptance | **Subnets and DNS**. The controller approves announced routes. **Device access** controls which LAN devices behind the router can reach remote subnets. |
| Share selected public destinations and set sources per LAN device | **Network rules → Route publishing**. Select a Keenetic policy per list or use normal routing. Named lists accept public IPv4 prefixes /14–/32. Unfiltered reception uses /24–/32. IPv6 entries are stored and exported only. Group assignments cover the devices listed at save time. [Setup](../README.md#public-routes-without-an-exit-node). |
| Choose an exit node or offer this router as one | In **Internet access**, click **Suggest an exit node** when nodes are online. Recommendations depend on the network and client. Confirm your selection before switching. |
| Configure SSH, the web client, device name and netfilter | **Client and panel → Advanced settings**. Tailscale SSH also uses its own access rules. |
| Send files or save an incoming file to USB | **[Files → Taildrop](../README.md#files-with-taildrop)**. Both devices must support Taildrop and belong to the same account. |
| Connect to a shared USB folder | **[Files → Network drive](#network-drive)**. Grant selected devices WebDAV access or configure native Taildrive. |
| Test connectivity or save a report | **Diagnostics** offers connectivity tests and **Download report**. Review the report before sharing. |
| Maintain the router installation | **Keenetic connection** for OpkgTun, **Logs**, **Backups** and **Client and panel** for updates. The [main guide](../README.md) also covers the optional AmneziaWG client. |

[Getting started with Tailscale](https://tailscale.com/docs/install/start) also covers network creation, identity providers, network names and contact preferences. The network administrator manages these tasks, membership, tags, access rules, global DNS and approvals. Other platforms, MDM deployments and the Kubernetes Operator have their own installation procedures. See the [CLI reference](https://tailscale.com/docs/reference/tailscale-cli) for other version-specific client functions.
