# TailscaleKeen 11.0.0

[Русский](release-11.ru.md) · [Installation](../README.md)

This release combines five stages. A panel update preserves existing links, router permissions, Tailscale preferences and network priorities. To use autonomous folder copies, upgrade the optional service on your VPS separately.

## 10.6. Link appearance and autonomous folders

1. Under **Files → Public links**, open **Appearance and address** on a download link. Choose a background or keep the system theme. **Page and resume** controls the heading and PNG logo.
2. On password-protected links, enter a unique short name such as `distrib`. Use 3–32 lowercase ASCII letters, digits, hyphens or underscores, starting with a letter or digit. Save and click **Short link**. The resulting address ends with `/d/distrib`. The original address remains valid. Clearing the name or removing the password disables the alias.
3. For folders, list excluded paths relative to the published root, one per line. For example, enter `Private` and `Photos/original.jpg` on separate lines. Up to 64 exact paths and 4096 bytes total. Exclusions apply to all recipients, including direct access, previews, ZIP downloads and new copies. Editing a link interrupts its active transfers.
4. Choose **VPS copy** as the owner. Select an active folder without additional recipients, quotas, expiry or speed limits. Enter the service HTTPS origin, publisher password and retention from 1 to 30 days. Save the new download password when displayed. It is shown only once.
5. The URL with `?browse=1` lists individual files with their relative paths. Visitors can download one file or the entire folder as a ZIP. The same URL without the query returns the ZIP. Both work while the router is offline.

### Optional synchronization

**Update the copy hourly** starts off. Enabling it stores encrypted credentials on the router. An hourly check compares names and metadata. A change triggers a complete replacement including future files. The URL, password and expiry stay the same. A broken upload leaves the previous version available. Allow enough space on the VPS for both generations.

Use **Offline VPS copies** to check the status, stop synchronization or delete the snapshot. Changing or revoking the source link stops future updates on the next check. The independent copy remains accessible until deleted or expired. Delete old copies immediately when excluding confidential items.

### VPS service

Build with `go build -mod=vendor -trimpath -o tsk-replica ./cmd/tsk-replica` on Linux using version 11. Back up the data and the previous executable before replacing it. Keep the existing directory and publisher password. Follow the [service and nginx guide](center-9.md). Older services can continue serving individual files. Folders require support on both sides.

Forward query parameters, HEAD, GET, PUT, DELETE and the Authorization, If-Match, Range and X-Replica-* headers. Disable caching. The panel checks support before transferring a folder, then checks the size, SHA-256 and password requirement. The service stores data without additional disk encryption.

A snapshot can contain 4096 entries including its root, with up to 8 GiB including ZIP overhead, 1 MiB of combined paths, a 25-second traversal and 30-minute transfer budget. Choose a subfolder for larger trees. The service reads the ZIP without extracting it.

## 10.7. Receiving files

Enable the extended option when creating a request. Preserve folder structure, transfer two files concurrently, resume from an acknowledged block and receive notifications. [Limits and recovery](inbox-11.md).

## 10.8. Files across routers

Browse drives and publications together, search by name and copy between authorized routers. Each source checks its own permissions. [File management guide](fleet-files-11.md).

## 10.9. Networks and diagnostics

Select the IPv6 path for a specific LAN device, compare routes across routers and identify website connection issues. [Prerequisites and limits](network-11.md).

## 11.0. Performance and recovery

During a directory walk the panel reads regular file metadata from the verified parent. It reopens each file and checks the volume and version before streaming its data. ZIP generation uses bounded buffers and requires no temporary archive on USB. Folder search reuses normalized names.

Back up before upgrading. When rolling back after enabling new features, restore a matching configuration together with the previous executable. Review any independent VPS publications separately. Restoring a router does not remove them.
