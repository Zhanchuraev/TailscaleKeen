# Headscale device groups

[Русский](rooms.ru.md)

Open Network administration → Headscale → Access rules → Device isolation. A panel update makes no policy changes. Groups control access within one Headscale network. Devices still share the same server and retain their users and addresses.

## Before you start

Verify independent access to both server and router. Download the current policy. Applying this draft **replaces all network ACLs and grants**, including any network-wide allow rule. The new rules omit subnet and exit-node access. Include routers and administrator devices in your design. Do not apply this mode if you need subnet routes, exit nodes or per-port restrictions.

## Configure access

1. Name at least two groups and check at least one device in each. Verify device names and IP addresses. Checking a member of another group moves it here. Unchecking leaves it without access under these rules.
2. In Group permissions, find the source row and check the destination column. For example, in the Staff row check Printers so staff can connect to printers. Replies on existing connections work. For printers to initiate connections back to staff, enable the reverse direction too. All ports and protocols are open within each group.
3. Choose Create draft. Review directions, unassigned devices and the addresses in grants. You can discard the draft at any time before applying. File mode supports validation and downloads only.
4. Choose Check policy. Compare both versions and verify your management path. Check both acknowledgements, then choose Apply. Verify permitted and blocked traffic from actual devices.
5. To revert, use Restore backup, check the draft and confirm restoration. This is a manual operation. If panel access is lost, use your independent server access and the downloaded policy.

## Scope and checks

The editor generates [Headscale network grants](https://headscale.net/stable/ref/policy/) for exact /32 and /128 host addresses. Newly registered devices with new IPs do not get access. **A reassigned IP inherits the previous holder's permissions.** Remove a device from groups and apply changes before deleting or registering it again. Isolation governs traffic through Headscale. Direct LAN traffic, other VPNs and proxies on reachable devices may offer independent paths.

A HuJSON comment records membership and permitted directions. The panel checks node IDs and addresses with the server at review and again before writing. If membership changes, reopen Device isolation and review the assignments. The editor keeps membership only if the ID and all IPs match. There is no automatic monitoring after a save. Removing the comment manually leaves the grants in force but loses the group labels and membership model.

Limits are 2–32 groups, up to 4096 devices and a 256 KiB policy. The draft keeps groups, hosts, tagOwners, autoApprovers and tests. Original comments are removed. Extra sections and application grants block visual conversion. Review them in the HuJSON editor. Saving requires a Headscale version supporting policy validation and a non-empty database policy.

## Headscale maintenance

Tasks default to off. The panel owner can keep up to eight tasks per router. A task from 4.0 stays in its original slot and counts toward that limit. Check the controller address and keep an independent login. Only after explicit confirmation does the panel retain an encrypted API token on the router to run this task. Signing out or forgetting the browser credential does not cancel it. Use **Network administration → Headscale maintenance** to cancel. The router removes the token from the task when it finishes. If you rotate the token, reconnect as the same owner to the same controller with policy read permission.

### Task compatibility

Each controller shows only its own tasks. Separate devices may be checked in parallel. Do not schedule two cleanups for a single node. Finish monitoring and clear any unneeded recovery record before using a batch to rename that device. A temporary grant changes the whole policy and cannot overlap another pending grant or approval observation on that controller. Closing grants takes priority. An unreadable record blocks new plans but other intact tasks can still be stopped.

Use one address for each controller and manage its schedule from one router. Conflict checks cover this panel only. DNS aliases, other routers and independent edits are outside the scheduler's view.

### Daily snapshots

1. Under **Headscale maintenance** select **Backups → Review scope**. Confirm the controller, user and device counts, allow encrypted token storage and select **Enable backups**. The router rereads the data before saving the first snapshot. Review again if it changed.
2. Snapshots run immediately and then every 24 hours. The router keeps up to three encrypted snapshots of at most 900 KiB each. API failures or open temporary grants postpone the next attempt by one hour. **Stop** removes the task credential. Snapshots remain available until separately erased.
3. **Download JSON** exports unencrypted data, including names and email addresses. Keep the file private. **Load policy draft** loads only the access policy. Review addresses, groups and permissions, then use the usual policy check and explicit confirmation. Users, devices and routes are not recreated.

The API snapshot includes access policy, user records, device names, ownership, tags, addresses, approval status, advertised and enabled routes. The policy revision is checked before and after collection. Individual devices may still change during collection. Full VPS recovery requires separate backups of the database, keys, certificates, config.yaml and related files.

### Batch name changes

In **Devices** choose **Rename devices**. In **Users** choose **Edit names**. Select up to 12 items and fill in the new names. For local accounts only the display name changes, preserving login and permissions. Device names affect MagicDNS. To swap names, first release one of them by choosing an unused temporary name.

Preview approval is single-use and lasts three minutes. The panel checks each object before and after writing. The users API lacks conditional PATCH, so avoid simultaneous edits on other panels. Execution stops at the first error. Check any uncertain write directly on the controller.

**Headscale maintenance → Change history** lets you review and undo verified changes after a fresh check. An encrypted history retains 16 recent batches per router. Entries are scoped to this owner, controller and token. Rotating the token hides older records. Only the verified part of a partial batch can be undone. Later changes block undo.

### Key expiry

Opening **Headscale maintenance → Key expiry** reads metadata for API and enrollment keys. The panel shows IDs, expiration dates and states, including keys expiring within seven days, without showing secret values. Limited permissions can restrict the result to one category. Reopen this view to refresh.

### One-time approval cleanup

1. Select an online device, then **Check addresses**. Only approved public IPv4 /32s no longer advertised by that device are considered. LAN, wider networks, IPv6, exit routes, overlapping advertisements and approvals on other devices, and autoApprovers ranges are protected. Ambiguous policy data stops the check.
2. Review all candidates, acknowledge token storage and click **Schedule**. The batch cannot grow. The panel checks hourly for seven days. It can miss brief advertisements between polls. Address changes, policy or approval changes, offline devices at a check, or gaps exceeding two hours cancel the task.
3. Before writing, the panel stores an encrypted recovery copy. It checks the node revision and reads back the result. A lost response never causes an automatic replay. Verify the controller state.
4. To recover, advertise **all** removed addresses again from that same device, then select **Restore approvals**. If the remaining approval set changed, review manually. Deleting the backup releases the task slot.

### Temporary access

Refresh **Access rules** and choose **Temporary access** for a saved, database-backed group policy. A change to device IDs or addresses triggers a warning and blocks scheduling. Pick a direction between groups, local start time within 30 days and duration from 5 minutes to 24 hours. All ports and protocols are granted in one direction. The router checks membership at scheduling and at policy changes. Opening and closing use the existing server dry run, revision check and policy backup.

**The router closes access.** Queued tasks or server latency can delay revocation. It skips starts missed by more than two minutes. Choose **Close access** to revoke early. Outages, password, permission, token, membership or policy changes can leave access open. Verify access independently and revoke it manually on Headscale if necessary. The panel never overwrites an intervening policy edit. Use **Reviewed manually** to clear a conflict only after verifying the result. The panel checks that groups and their members still match and the temporary grant is absent.

If closure is overdue, fails or cannot be verified, the system dashboard and network administration show a persistent owner-only warning. The notice contains no group names, server addresses or credentials.

### Temporary access to one device port

The panel owner can open **Access rules → Temporary device access**. Select two approved devices, TCP or UDP and one destination port. For example, a laptop can access a web server over TCP on port 443. Set a local start time 1 minute to 30 days ahead and a duration of 5 minutes to 24 hours.

Choose **Check access**, verify the IDs, addresses, port and times, then confirm the task separately. This requires a saved restrictive policy with ACLs or grants in the Headscale database. Device groups are optional. If using isolation, pick members of two different groups without permanent access in that direction. The panel checks the browser, router and server clocks, scheduler, node IDs, addresses and Headscale dry run. The controller must return an HTTP Date header. Clocks must agree within one minute.

The router handles the schedule after the browser closes. It adds a single grant with /32 and /128 host selectors. Keep addresses, policies and device ownership stable during the task. **Revocation removes only that grant.** Other ACLs and grants remain in effect. If a failure occurs, verify the policy independently and remove the grant manually if required. The panel will not overwrite intervening policy edits. Clearing the conflict record for this task requires an exact match to the original policy.

### Single-device invitation

Choose **Ephemeral device** when creating the key to have [Headscale](https://headscale.net/development/ref/configuration-options/#nodeephemeralinactivity_timeout) remove the new node after the offline period configured on the server. Connected nodes stay enrolled. After removal, the device must register again. Regular invitations remain the default.

Under **Users**, open a local user and choose **Invite device**. Pick 5, 15 or 60 minutes. The key can only be viewed, copied or revoked in the creation dialog. It is single-use, untagged and does not request automatic approval. Expiry applies only to enrollment. Revoking the key does not disconnect an enrolled device. Assign the device to a group if needed.
