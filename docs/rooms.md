# Headscale device groups

[Русский](rooms.ru.md)

Open Network administration → Headscale → Access rules → Device isolation. A panel update makes no policy changes. Groups control access within one Headscale network. Devices still share the same server and retain their users and addresses.

## Before you start

Verify independent access to both server and router. Download the current policy. Applying this draft **replaces all network ACLs and grants**, including any network-wide allow rule. The new rules omit subnet and exit-node access. Include routers and administrator devices in your design. Do not apply this mode if you need subnet routes, exit nodes or per-port restrictions.

## Configure access

1. Name at least two groups and check at least one device in each. Verify device names and IP addresses. Checking a member of another group moves it here. Unchecking leaves it without access under these rules.
2. Choose a source group, then check destinations under Allow connections to. For example, select Staff and check Printers so staff can connect to printers. Replies on existing connections work. For printers to initiate connections back to staff, enable the reverse direction too. All ports and protocols are open within each group.
3. Choose Create draft. Review directions, unassigned devices and the addresses in grants. You can discard the draft at any time before applying. File mode supports validation and downloads only.
4. Choose Check policy. Compare both versions and verify your management path. Check both acknowledgements, then choose Apply. Verify permitted and blocked traffic from actual devices.
5. To revert, use Restore backup, check the draft and confirm restoration. This is a manual operation. If panel access is lost, use your independent server access and the downloaded policy.

## Scope and checks

The editor generates [Headscale network grants](https://headscale.net/stable/ref/policy/) for exact /32 and /128 host addresses. Newly registered devices with new IPs do not get access. **A reassigned IP inherits the previous holder's permissions.** Remove a device from groups and apply changes before deleting or registering it again. Isolation governs traffic through Headscale. Direct LAN traffic, other VPNs and proxies on reachable devices may offer independent paths.

A HuJSON comment records membership and permitted directions. The panel checks node IDs and addresses with the server at review and again before writing. If membership changes, reopen Device isolation and review the assignments. The editor keeps membership only if the ID and all IPs match. There is no automatic monitoring after a save. Removing the comment manually leaves the grants in force but loses the group labels and membership model.

Limits are 2–32 groups, up to 4096 devices and a 256 KiB policy. The draft keeps groups, hosts, tagOwners, autoApprovers and tests. Original comments are removed. Extra sections and application grants block visual conversion. Review them in the HuJSON editor. Saving requires a Headscale version supporting policy validation and a non-empty database policy.
