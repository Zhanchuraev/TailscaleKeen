# Files across routers

Open **My routers → Files**. Each router card shows its name and Tailscale address or the reason it is unavailable. Select a card to browse the drives on that router. Operations run on the selected router.

## Permissions

- Remote browsing, search, disk usage and sending require **USB and Taildrop**. This grant also permits file operations. Only give it to trusted nodes.
- The link catalog additionally requires publishing access. File requests, link settings and VPS copies require a panel owner session, router administrator access and the corresponding separate grant on a remote router.
- Updating the panel preserves existing permissions. Offline routers and routers without USB access receive no file listing requests. For search and storage summaries, update both panels to 11.0 or later.
- The workspace requires an active Tailscale connection. For local storage only, use **Files → File manager**.

## Sending a file with Taildrop

1. Select the source router, drive and folder.
2. Drag a file up to 2 GiB onto another router card. On mobile or with a keyboard use **Taildrop** and select a recipient.
3. Check the recipient name and address. Confirm the transfer and wait for Taildrop to acknowledge delivery.

The copy arrives in **Files → Taildrop** on the receiving router. The original stays on USB. The managing panel handles commands and metadata. The source router sends the file through Tailscale.

Both routers must be reachable and Taildrop must permit the transfer within the same account. If an address or profile changes, refresh the list and choose the recipient again. If delivery is uncertain, check the inbox before retrying.

## Choosing a destination folder

Select **Copy to USB** or drag a folder or a file over 2 GiB onto the recipient's card. Review the drive and folder before confirming. Files and folders up to 64 GiB total are supported. The source must grant the receiver **USB and Taildrop** access. [Destination selection, permissions and limits](copy-112.md).

## Finding files and checking disks

In **Find files**, enter part of a name and choose all accessible routers or a single source. Matching is case insensitive. **Show in folder** opens the correct directory page and highlights the matching version of the file.

Search reads names and metadata in approved directories. Hidden and system paths, symbolic links, files with multiple hard links and nested mounts are excluded. Entware drives expose only `/opt/share/tsk-public`. File contents are never indexed.

Search rotates across drives. A request examines up to 1,024 new names and returns up to 20 matches. After eight requests, use **Continue search** if more folders remain. The current tab retains the last 640 matches. Changing the query or leaving the tab stops the search. If the directory changes or the drive disconnects, start again. A warning indicates incomplete coverage.

**Drives** displays capacity, used space and available space per drive. Totals include only drives with confirmed readings. Filesystem reservations can reduce the available space. Sizes refer to the whole filesystem even if only one directory is accessible.

## Shared publication catalog

In **Public links**, select a router or filter by name or domain. The catalog shows access state, transfer counts, limits and expiration. **Manage** opens the publication on its source router. The full URL is requested when you click **Copy**. Share it only with intended recipients.

Upload requests are separate from downloads. Configure extended chunked uploads directly on the source router. Requests created remotely retain limits of 2,048 MiB per file and 16 files.
