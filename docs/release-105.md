# TailscaleKeen 10.5.0

This release combines five stages. Updating the panel preserves existing routes and access grants. Enabling tests, scheduling changes and writing system backups require separate action.

## 10.1. Public folders

Open an existing folder link and choose **Search, sort and select files**. Select individual files or folders, check their total size and download the selection as one ZIP. Resuming requires owner permission, unchanged content and a client supporting Range and If-Range. [Viewing, selecting and resuming](files-105.md)

## 10.2. Network priority

Select a preferred network for nested IPv4 routes on the router or for permitted LAN clients and groups. IPv6 ULA preferences apply to the router itself. For simultaneous exit nodes the panel can export a plan for independent Tailscale instances on a separate Linux machine. Running the helper and assigning a gateway to each client are manual steps. [Examples, validation and rollback](routes-105.md)

## 10.3. Connectivity and temperature

1. On each remote observer open **My routers → Router access**. Authorize the trusted controller for administration, map connections and the optional TSMP connection test. The entire controller node receives this grant.
2. On the controller open the map, find panels and open **Compare both directions**. Select different online nodes. Compare reads passive snapshots. Test connection sends one TSMP request from each authorized observer to a known Tailscale address, with a four-second timeout and up to eight tests per observer per minute. A missing grant or measurement is distinct from a timeout. Reachability of a node cannot establish service or LAN availability.
3. In Events, select a node or click a name in the summary to see its timeline. Disappearance from the peer list alone cannot establish logout.
4. Open **Load and network rules → Show history**. Each incident highlights one observation and retains all supporting signals. A CPU temperature estimate uses 9–15 consecutive minute readings and only appears for a consistent rise towards 85 °C within 30 minutes. This monitoring threshold is independent of model-specific manufacturer limits.

## 10.4. Administration

The [Headscale and Tailscale guide](admin-105.md) covers weekly approval cleanup batches, key filters and conditions, Device Posture drafts and Tailnet Lock history. Scheduled cleanup never adds new addresses to the reviewed list.

## 10.5. Recovery and migration

**New router wizard.** On the destination router open Backups and start the wizard. Choose USB or HTTPS WebDAV, list .tskb archives, enter the archive password, choose a file and select **Transfer to this router**. Review changes and conflicts. The panel saves the current settings before showing the plan for separate confirmation. Keep local access available. Use the saved backup to revert.

**System recovery.** As owner open **Verify and restore Entware on USB**. Use a separate private filesystem such as ext4 supporting Linux permissions, hard links and directory sync. The active /opt volume is excluded. The .tsk-recovery directory is private (0700), with archive permissions 0600. The archive and extracted files contain plaintext secrets. Use private offline media without network shares. For encrypted long-term storage use [SSH and age](release-10.md).

1. Choose the volume and confirm creation of a local backup. To stage an existing .age file, copy the provided SSH command to a trusted computer and replace backup.age with its filename. Decryption takes place on the computer. The staged file on USB is unencrypted.
2. Select **Check readiness**. The panel reads the entire file, checks its format, checksum, hardware, architecture and firmware version, then estimates space including a reserve. Only use trusted backups. A checksum detects corruption but cannot authenticate the creator.
3. Confirm restoration to recheck the selected archive and extract into a fresh private directory inside .tsk-recovery. The result shows the directory name. Keep the drive attached. Reopen this section and refresh to check progress after closing the tab. Status is kept in memory until the panel restarts.
4. Inspect the restored opt directory and startup-config.txt before use. The process leaves live /opt, firmware and running services unchanged. Use .tskb migration between incompatible models. Firmware, disk images and data shares are excluded. The system archive is limited to 16 GiB unpacked and 60,000 entries. Avoid creating backups while packages are being installed.
