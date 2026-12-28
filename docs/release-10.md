# TailscaleKeen 10.0.0

[Русский](release-10.ru.md) · [Installation](../README.md)

## Download a shared folder

Under **Files → Public links**, **Copy link** opens the folder browser. **Copy ZIP link** starts a direct archive download. Both use the same grant, passwords, expiry, user subfolder, rate limits and revocation. Existing URLs remain valid.

Select a folder name to browse it. **ZIP** downloads that subfolder. The top download button includes every accessible item under the current folder across all pages. File previews still require owner permission. The public page uses no scripts or external resources.

- One started ZIP GET uses one limited download. HEAD and listing requests are free. ZIP streams directly without compression, temporary files or range resume. Download very large individual files separately for resume support.
- Up to 4,096 entries including the root, 1 MiB of paths, 16,384 scanned entries and 25 seconds to enumerate. Use individual subfolders for larger collections. Hidden and restricted files, links and nested mounts are excluded. Changing files while downloading may interrupt the transfer.
- Forward the complete `/d/` path on a reverse proxy. Proxy and cloud limits still apply. VPS replication is for single files.

## Network and administration

[Remote routers](fleet-10.md) covers new opt-in permissions, upload requests, links, VPS copies and Funnel. [Routing](routes-10.md) covers optional AAAA publication, IPv6 and 4via6 rules and nested LAN priorities for router traffic. A single Tailscale profile still uses one active exit.

On the map, use **Find panels → Compare both directions**. At least one remote observer is required. Each direction needs its own visibility and permissions. Missing data stays unknown. No traffic is generated between the selected endpoints.

The events page offers per-node totals and filtered JSON including node names. Keep the report private. Offline totals include completed observed intervals only. Visibility changes do not prove sign-in or logout. Diagnostics distinguish complete and partial uplink loss and show the time until a confirmed recovery. These observations cannot establish root cause.

[Network administration](admin-10.md) covers users, keys, invitations, posture, Tailnet Lock and log streaming. The setup assistants generate configuration for separate Headscale instances and SSH recording. Review and deploy those files separately. Updating the panel neither starts servers nor enables recording.

## Entware recovery

Open **Backups → Emergency Entware and startup-config backup** as owner. Use a trusted PC with Bash, SSH and [age](https://github.com/FiloSottile/age). Check the router address, SSH port and host key. Run the generated commands in order in the same directory. Avoid text-only PowerShell 5.1 pipelines.

1. Pause writes. Save the encrypted backup and passphrase separately. Never redirect `rescue create --stdout` to an unencrypted file. It includes secrets and client identity.
2. Verify until the pipeline exits successfully and prints `Verified`. Router model, OS version and architecture must match.
3. Extract onto a separate mounted drive under `/tmp/mnt` with Unix permissions and enough free space. Inspect the new private `.tsk-rescue-*` directory and compare settings before any manual restore. Never run one Tailscale identity on two hosts.

Captures `more startup-config` and regular files and internal symlinks in `/opt/{bin,sbin,etc,lib,lib64,share,usr,var/lib/opkg}`. Limits are 60,000 entries and 16 GiB. This is a staged file backup. Firmware, live processes, unsaved settings, external databases and other user volumes are excluded. Ownership, extended attributes and full permission bits are not replayed. Extraction leaves the running system alone. Use portable settings backups when moving to different hardware.
