# Offline VPS copies

[Русский](cloud-115.ru.md)

Sign in as the panel owner and open **Files → Public links**. A copy remains available even when the router is offline. Use your own HTTPS server with `tsk-replica`. The new features require version 11.5. Ordinary [reverse proxy publishing](public-links.md) alone does not create a copy.

## Check the service

Open **VPS copies → Service**, enter an origin such as `https://files.example.org` and the service publisher password. Verify the origin in the confirmation. The panel displays the service version, file, folder and catalog counts, stored bytes and service limit. The check sends no files. Keep the publisher password private.

## Create a copy

1. Choose **VPS copy** on an active file or folder link. Use a link with no expiry, speed or download limits and no extra recipients.
2. Enter the service origin and publisher password. The default term is 7 days. Choose 1–30 days or explicitly enable **No expiry**. A permanent link works until you revoke it or set an expiry.
3. For a folder, optionally enable **Update the copy hourly**. The default is a one-time copy. For sync, the router stores encrypted credentials. New copies on version 11.5 send only new and changed files after the first upload. Check the mode shown for older copies. Changing the original link settings stops sync.
4. Confirm and keep the window open. Save the link, username and new download password. The password appears only once. Share it separately from the link.

Version 11.5 supports files and folders up to 64 GiB. Older versions support up to 8 GiB. ZIP overhead counts toward the limit. Folders support 4,096 entries including the root. Exclusions apply before transfer. Uploads use HTTPS. Configure any storage encryption on the VPS separately.

## Combine folders

In **VPS copies → Catalog**, choose a server with at least two active folder copies. Enter a name, select 2–16 folders, choose a term and enter the publisher password. The catalog gets its own link and one set of credentials. Anyone with these details can access all selected folders and future changes. Each folder keeps its own expiry. Deleting a VPS copy removes it from the catalog.

## Change expiry or revoke access

In **VPS copies → Copies**, select a record. **Change expiry** sets a new term starting now. For a synced folder, choose **Sync now** or **Stop sync**. Stopping sync leaves the latest copy available.

**Revoke catalog** closes the shared link and keeps individual folder links alive. **Delete VPS copy** preserves the USB original. Revoking the link on the router does not revoke the VPS copy. If a transfer was interrupted, check the list before retrying. You can delete partial files from an unconfirmed transfer.
