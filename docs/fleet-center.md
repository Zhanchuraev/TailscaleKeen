# My routers

Open **My routers** on the managing panel. The tabs use existing permissions on the receiving routers. Updating the panel grants no additional access. If a router is unavailable or denies access, the panel identifies the gap and shows results from the remaining routers.

## Clients and Wake-on-LAN

In **Clients**, select one router or keep **All routers**. Search by name, IP, MAC, segment or router name. Identical addresses on different networks appear as separate rows. Click a router name for details. Each router reports up to 256 clients, displayed 50 per page. A notice shows the actual count when the report is truncated.

**Wake available** shows offline devices whose wake target can be identified unambiguously. Remote wake requires wake permission. Click **Wake on LAN**, check the router and target, confirm the request and refresh the list. Packet delivery alone does not confirm that a computer has powered on.

## Publications

Open **Publications**, select a router and filter by subnet or route list. Remote control requires **Router administrator**. The panel shows up to 128 eligible lists per router. Edit list contents and policies on the originating router. Here you can enable or disable an existing list or edit the set of local subnets. If a selected list was deleted or renamed, return to Publications and refresh.

Review additions and withdrawals before applying. Large changes show sample prefixes and a count of the remainder. Check connectivity and confirm the trial within two minutes. If unconfirmed, the router attempts a rollback. Check the target router directly if this fails. Check Headscale or Tailscale approvals separately.

## One-time synchronization

In **Group settings**, select remote routers with administrator access, choose the source and click **Synchronize**. The local router can be a source. The source is excluded from all destinations. Only four flags are synchronized — accepting DNS, accepting routes, SNAT and stateful filtering. Use **Per-router exceptions** to preserve selected settings. Advertisements, route lists, exit nodes, passwords and keys stay unchanged.

Click **Review changes** to see differences by router. Choose **Apply in sequence** and confirm or undo each trial. Before each new plan, the panel verifies the four source settings again. Mismatches, lost connectivity or pending trials stop the queue. Previously confirmed changes remain in place. Leaving the page stops the queue. Nothing runs in the background.

## Journal

The **Journal** tab combines recent alerts, network events and management entries, including Wake-on-LAN requests and update starts. Filter by router, category and time or search by name. Time filters apply to the available entries. History depends on the local logs. Remote journals require a compatible panel and administrator access. The shared journal receives only the management event type and time.
