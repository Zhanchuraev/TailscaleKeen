# My routers

Open **My routers** on the managing panel. The tabs use existing permissions on the receiving routers. Updating the panel grants no additional access. If a router is unavailable or denies access, the panel identifies the gap and shows results from the remaining routers.

## Network map

Open **My routers → Network map**. Each branch groups a router with its LAN clients. The lines show membership. Actual traffic paths can differ. Search by name, address, MAC or segment. Expand the first eight clients to see more. Each router reports up to 256 clients and the total count if truncated. Unavailable routers stay visible. Identical addresses on separate LANs remain separate devices.

- Select at least two routers and click **Compare**. Select all four to compare four routers. Charts use recorded samples. Gaps indicate missing data. No speed test runs automatically.
- To transfer individual settings, choose **Copy settings** on the destination. For a one-time sync, select the source and destinations on the map, click **Synchronize**, choose the source and review differences. Only DNS acceptance, route acceptance, SNAT and stateful filtering are portable. You can exclude settings per destination. Manage addresses, keys, profiles, grants, exit nodes and local subnets separately.
- Managing a remote router requires its existing administrator grant. Synchronization excludes the source and rechecks its settings. Review and confirm targets one at a time. If the managing router is a destination, it runs last. On failure the queue stops and previous confirmations remain in effect.
- Expand a client to check its MAC and segment. Only previously enrolled IP and MAC pairs link to device controls. **Access policies** lets you disable external route sources for a group of explicitly selected clients with complete membership. Remaining filters stay in place. Group DNS requires a named list filter. To transfer a different policy use **Copy access policy** and select local clients explicitly.

## Change history

Open **Change history** on the map for selected routers or leave the selection empty to see all available entries. History covers network changes confirmed through My routers from this managing panel after the upgrade. Each target retains up to 12 entries per profile within 1 MiB. The private configuration for reversal stays on the target. Access grants, restarts and backup restores are outside this history.

Open an entry and choose **Review reversal**. The target checks current permissions, profile and affected values. If they changed, refresh the map and review the differences. A reversal requires a new plan. Check connectivity and confirm within two minutes after applying. Without confirmation, the router attempts to undo the trial. Check the target directly if rollback fails. Reversal is unavailable on older panels or when the history is corrupt.

## Clients and Wake-on-LAN

In **Clients**, select one router or keep **All routers**. Search by name, IP, MAC, segment or router name. Identical addresses on different networks appear as separate rows. Click a router name for details. Each router reports up to 256 clients, displayed 50 per page. A notice shows the actual count when the report is truncated.

**Wake available** shows offline devices whose wake target can be identified unambiguously. Remote wake requires wake permission. Click **Wake on LAN**, check the router and target, confirm the request and refresh the list. Packet delivery alone does not confirm that a computer has powered on.

## Publications

Open **Publications**, select a router and filter by subnet or route list. Remote control requires **Router administrator**. The panel shows up to 128 eligible lists per router. Edit list contents and policies on the originating router. Here you can enable or disable an existing list or edit the set of local subnets. If a selected list was deleted or renamed, return to Publications and refresh.

Review additions and withdrawals before applying. Large changes show sample prefixes and a count of the remainder. Check connectivity and confirm the trial within two minutes. If unconfirmed, the router attempts a rollback. Check the target router directly if this fails. Check Headscale or Tailscale approvals separately.

## One-time synchronization

In **Group settings**, select remote routers with administrator access, choose the source and click **Synchronize**. The local router can be a source. The source is excluded from all destinations. Only four flags are synchronized — accepting DNS, accepting routes, SNAT and stateful filtering. Use **Per-router exceptions** to preserve selected settings. Advertisements, route lists, exit nodes, passwords and keys stay unchanged.

Click **Review changes** to see differences by router. Choose **Apply in sequence** and confirm or undo each trial. Before each new plan, the panel verifies the four source settings again. Mismatches, lost connectivity or pending trials stop the queue. Previously confirmed changes remain in place. Leaving the page stops the queue. Nothing runs in the background.

## Network trials and automatic rollback

Open **My routers**, choose a router and select **Manage**. Remote network edits require **Router administrator**. Starting with 7.0.0 you can also run a trial on the managing router itself. The trial covers Tailscale settings, exit node selection, private subnets, list toggles, access policies and LAN edits in this section.

Review the plan before applying. Reopen the panel, check the intended service from a client and choose **Keep changes** within two minutes or **Undo changes**. If the connection drops or the page closes without confirmation, the target router attempts to restore its previous settings. Its private rollback journal survives a panel restart. Check the target directly if the profile changed, another edit conflicts or restoration failed. Check the outcome before retrying. Other panel editors retain their own apply procedures.

### LAN clients and policies

In **Batch LAN access**, select one operation and clients on one router. Every selected IPv4 and MAC pair must pass validation. Denying access clears individual subnet assignments, sources, lists and DNS. Groups and individual limits remain in place. **All subnets** also includes future Tailscale subnets.

In **Copy access policy**, choose a source router and an external route group. Compatible 7.0.0 panels recheck access and the source revision at preview and apply. The name, route sources, list filters and DNS flag are copied. The receiving router must be able to reach each route source on Tailscale. Choose ungrouped local clients for a new group. Updating an existing group requires an exact name match and all explicitly selected local members. Broad groups, subnets and exclusions can serve as sources only. IPs, MACs, segments, priorities, schedules and administrative grants stay local.

### DNS

The **DNS** tab compares Tailscale DNS acceptance and individual LAN list DNS rules. Choose **Manage** for one router or use **Group settings** to change DNS acceptance across routers. Clients with individual named lists can enable or disable DNS on port 42588 together. Check DNS forwarding separately on each client. Secure resolver configuration on port 42587 remains available only to the respective panel owner.

### List exchange

As the managing panel owner, open **Manage → Route list exchange** on a remote router. That router must grant the managing node both administrator access and separate list exchange permission. Pick a direction, choose one transfer or a 1, 6 or 24 hour interval, then review the names and entries. Confirmation saves a draft of up to 56 KiB and schedules refreshes if selected. Active publications stay unchanged. Review drafts and stop jobs under **Route publication**. Check both panels after a lost response before retrying.

## Journal

The **Journal** tab combines recent alerts, network events and management entries, including Wake-on-LAN requests and update starts. Filter by router, category and time or search by name. Time filters apply to the available entries. History depends on the local logs. Remote journals require a compatible panel and administrator access. The shared journal receives only the management event type and time.
