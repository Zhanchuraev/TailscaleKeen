# Downloading to USB

On the **receiving router**, open **Files → File manager** and choose a drive and destination folder. On the Entware drive only `/opt/share/tsk-public` is available. Use a folder outside the panel's shares. Check whether other router software shares that folder separately.

## Direct URL

1. Select **Download from URL** and paste a direct HTTPS file link such as `https://example.org/archive.zip`. Use a secure connection to the panel for signed links.
2. Check the destination and file name. Edit the name if needed, then select **Download**.
3. After **Done**, refresh the folder and check the size. If the panel loses the acknowledgement, check the file before trying again.

The server must use HTTPS on port 443, a valid certificate and a known Content-Length. Redirects, embedded credentials, local and special-use addresses, directly connected networks and encoded responses are rejected. Login and preview pages may return an HTML page instead of the intended file. The panel does not persist the source URL in settings or logs.

## From another router

1. Both routers must use TailscaleKeen 3.0.0 or later. On the source, open **My routers → Router access**. Grant the destination router access and enable the separate **USB and Taildrop** permission. The entire receiving node gains permission to read, copy and change files within the file manager scope. Revoke this permission after a one-off copy.
2. On the receiving panel, choose a destination folder and select **From another router**. Choose the source, drive, folder and file. Check the name and select **Copy**.
3. The routers stream data over Tailscale on panel port 8092. Copying leaves the original in place and creates no public link. A source change or revoked permission interrupts the transfer.

Update both panels to copy a folder. Select **Copy folder** under its name and choose a new destination name. Only visible files and subfolders are copied. The manager skips hidden items, protected files and links. The whole tree is limited to 512 items and 2 GiB. If the operation fails, no partial destination folder is published.

For a batch, open a directory on the source router and enable **Select multiple**. Select 2–8 items on one page. Changing pages or folders clears the selection. Names are preserved. When the queue lacks sufficient slots, none of these jobs are admitted. After admission the jobs complete independently. A name conflict affects only the conflicting item.

## Queue and resume

One job runs at a time and seven more can wait. The queue handles HTTPS downloads, router copies and ZIP operations. Expand **Jobs** to see job types and numbers, move a job to the top or remove it. **Clear queue** keeps the current job running. Each job has a 2 GiB limit and 30 minutes from submission, including waiting and pauses. The panel stages data in a temporary file and never overwrites an existing name. Other USB writes may be unavailable until the transfer ends.

Individual router file copies support **Pause** and **Resume**. HTTPS requires a stable strong ETag and byte ranges (Accept-Ranges). After an interruption select **Resume** in the same login session. Start again if the source changed or the server cannot confirm the requested byte range. **Stop** cancels the transfer and discards incomplete data.

You can close the tab and return to the file manager within the same login session. Signing out, expiry or a panel restart stops the transfer. Re-add pending jobs after a restart.

For an individual file, select **Keep progress across restarts** before downloading. Sign back in with the same account and Tailscale profile, open the destination folder and select **Trash and downloads → Resume**. For HTTPS, enter the original URL again, including any signed parameters. The router never stores the URL. The file name and any peer source details are encrypted in the private checkpoint. Peer permissions are checked again. If the button is missing, for example for an older checkpoint, select the same source, destination drive, folder, name and option again. Use the same source file or the exact live URL with a strong ETag and byte ranges. The panel verifies the source and SHA-256 of the saved prefix. It saves the first checkpoint at about 1 MiB, then every 8 MiB. Partial downloads take up space until removed via **Trash and downloads** in the destination folder. Folder and ZIP jobs cannot resume.

A working Tailscale profile is required. Downloads and pauses leave automatic recovery available. Switching profiles in the panel cancels active transfers, including paused ones. The panel also checks for external network changes periodically and before saving. Start a new download after a switch.

## Browser uploads

Select **Upload file**. For files larger than 1 MiB, enable **Allow resuming after interruption**. Once connectivity returns, choose **Resume upload** in the same dialog. The router verifies the saved prefix and the browser sends only the bytes after the last checkpoint. Closing the dialog, reloading the page or signing out ends that recovery session. Start over and remove unused partials via **Trash and downloads**. If the final acknowledgement was lost, check the destination before retrying.

## Folder permissions

Choose **Actions → Device permissions** beside a folder. The panel opens the existing WebDAV rule for that path or offers a choice if several rules exist. New drafts start with sharing off. Assign **No access**, **Read** or **Read and add** separately for each device. Adding files does not include overwrite or delete permissions. Check the port, enable sharing and review before confirming. Also review other rules for the same path. Native Taildrive settings and public links are separate.

## Disk space

**Disk space** shows filesystem usage and free space. Writable space accounts for a reserve of 8 MiB, or 240 MiB on the Entware drive. On request the panel identifies up to eight largest visible files in the current folder and its subfolders. The scan covers up to 2,048 directory entries within five seconds. Open a subfolder to refine a partial result.

Select a file name to go to its folder. Choose which items to move to trash and confirm permanent deletion separately under **Trash and downloads**. File sizes are logical and can differ from actual space reclaimed. Automatic cleanup is off by default.

## Backups and shared folders

The panel owner can save up to 12 plans under **Files → File manager → Backups and shared folders**. Upgrading the panel enables no plans. Select **Preview**, check the source, destination and schedule, then select **Confirm**. Reopen the form if anything changes during review.

- **Local backup.** On a file or folder select **Actions → Backups and versions**. Choose a drive and an existing folder. Leave the path empty for the root of a regular drive. Use a private destination outside the source. Pick a separate drive to protect against drive failure.
- **One-way sync.** On the receiving router select **From another router** and open the source folder. Select **Sync or add shared folder**. The panel checks the existing USB grant, network profile, peer identity and drive ID. When source entries or metadata change, the receiver saves a full new version in a separate folder. Versions include files and folders visible to the manager. Changes and deletions at the receiver never propagate upstream. Keep version folders separate from other plans’ sources.
- **Shared folder.** In the same form select **Shared folder**. Save folders on several routers under different names. **Browse on router** checks access again and shows live contents. Copy selected items to the current drive. These shortcuts leave WebDAV permissions unchanged and create no mounts or public links.

Backup and sync default to manual runs. With a 1, 6, 24 or 168 hour interval, a plan becomes due on confirmation. The panel checks schedules once per minute and starts one plan at a time. Busy drives can delay the start. Schedules survive restarts and continue after sign-out. Manual runs and restores use the current session’s queue. You can pause a schedule or stop a running job.

### Two-way sync

1. Use version 8.0.0 or later on both routers. Both need an existing **USB and Taildrop** grant for the other router. Choose two private subfolders outside shared paths. Drive roots and the Entware root are excluded.
2. On the first router open the local folder, then **From another router**. Enter the remote folder and choose **Sync or add shared folder → Two-way sync**. Select the conflict policy, review both folders and confirm. On the second router set up the reverse plan using the same two folders and a matching conflict policy.
3. Schedule only one side. Even in manual mode the paired plan authorizes the other router to initiate the exchange. **Pause** blocks both directions. Run once from one router and check both folders.

Each router pulls missing files and subfolders in turn. By default existing files remain untouched. A file deleted on one side may return from the other. The resulting folder is limited to 512 entries and 2 GiB. An exchange has a 30-minute deadline. Comparing files with matching names can read their full contents over the network.

**Skip differing files** leaves each original on its router. **Keep both versions** adds a sibling copy with the suffix `.tsk-conflict-` followed by 16 digest characters. This suffix is reserved. These copies are excluded from reverse pulls. File and folder name collisions skip the conflicting subtree. Check the conflict count on each plan.

**Priority sync.** On the authoritative router choose **Prefer this router**. On the other router choose **Prefer the other router**. Both panels must support this mode and name the same authoritative router. Schedules now include **Every 15 minutes**. Start manually to assess the cost of comparing large files.

When same-name files differ, the authoritative version replaces its counterpart even if the latter was edited more recently. The receiving panel verifies the content digest and preserves the previous file beside it with a `.tsk-conflict-…` suffix. This requires atomic name exchange on the destination drive. If unsupported, the original stays in place and the verified copy may remain beside it. These files consume space and count towards folder limits. To restore, pause the exchange, rename the current version and restore the old file’s original name. Update the authoritative version before resuming.

After an interruption select **Compare and resume**. Completed files remain in place. The panel verifies the peer grant, source version, drive and saved prefix digest before resuming the interrupted file. An interrupted exchange can leave only one direction complete. Check both routers before retrying.

### Version history and recovery

Each run can copy up to 512 items and 2 GiB in 30 minutes. Under **Resume, quota, retention and VPS**, select 1–12 versions and 1–8192 MiB per plan. Defaults use the upper limits. Further copies pause at the quota. Optionally move old local versions to trash after 7, 30 or 90 days. Each run checks the version folders and keeps the latest copy. Edited versions require manual review. Trash still takes disk space.

**Resume interrupted copies** for local or one-way backups requires room for one additional copy. On retry the panel checks the source index and SHA-256 of the saved prefix, reads the remaining bytes and builds the complete version. If the source changed, discard the partial by plan ID under **Trash and downloads** in the destination folder. Check existing versions and unfinished transfers before removing a plan. **Remove plan** clears settings and history, leaving files on disk.

Use **Open latest version** or expand **Version history**. To recover one file, open the desired version and download the file. **Restore to new folder** checks the SHA-256 digest of the contents and creates a sibling folder starting with `Restore-`. The original stays in place. After a lost connection or restart check the destination and plan status before retrying.

**WebDAV permissions** opens a separate permissions form for the selected version. Check the path and devices. Choose **Read** if recipients only need to view the files. Changes require separate confirmation. New versions do not inherit that rule.

### Encrypted VPS backups

For local and one-way backups the owner can select **Encrypted VPS backup**. First set up the panel backup schedule on your own HTTPS WebDAV server. The server needs a valid certificate, PUT and GET access and conditional writes. Check the hostname in the preview. The panel uses that schedule’s saved credentials and passphrase and checks the active profile and storage binding. It does not install servers or change permissions.

After saving a local version the panel uploads a separate encrypted `.tskf` archive, reads it back and verifies the contents. A retry checks unfinished uploads first. The VPS upload can restart from the beginning. Under **Version history → Restore from VPS**, select a verified version. Recovery decrypts to a new folder on the original drive. Keep the original passphrase, storage configuration and plan history. The form needs all three for recovery. Removing a plan leaves server files in place. Version expiry is unavailable for VPS plans.

<a id="tskf"></a>

### Recover on another router

The local Tailscale client must be running to check shared folders. Copy archives larger than 2 GiB directly to USB. The panel upload limit is 2 GiB.

Copy a completed encrypted archive from the VPS to USB. Keep its original `tsk-usb-<32 characters>.tskf` name, which is authenticated. Sign in as owner over a trusted connection and choose **Files → USB → file actions → Restore from .tskf**. Enter a new folder name and the original archive passphrase. No schedule, credentials for the VPS or prior job history are needed. Check the restored contents before removing the archive.

The new folder appears next to the file only after authentication of all blocks and verification of the final digest. Existing folders are never overwritten. The importer restores files only, leaving permissions, schedules and routes unchanged.

### Limit and resume uploads

In the plan's **Resume, quota, retention and VPS** section, set a VPS upload limit in KiB/s. Zero removes the limit. Verification downloads are independent. Allow time for verification within the 30-minute run.

Optional resume needs [SabreDAV Partial Update](https://sabre.io/dav/http-patch/), strong ETags and MOVE. Without advertised support, ordinary PUT restarts the upload. On compatible servers, the panel verifies complete encrypted blocks of the temporary `.part` file and appends missing data. Contents are verified before and after the move to `.tskf`. If a partial is damaged, check the passphrase and move the partial aside before starting again.

### Automatic trash cleanup

Open the relevant folder and select **Backups and shared folders → Automatic trash cleanup**. Choose 7, 30 or 90 days and confirm. The panel checks only this folder’s trash once a day. Retention starts when the panel first observes an item and restarts if the contents change. One check removes up to eight expired entries and scans up to 512 objects. **Expired items are deleted permanently**, including the contents of trashed folders. Live files, incomplete uploads and trash in other folders stay untouched. Pause or remove the plan to disable cleanup.

## ZIP and trash

- Select **Actions → Create ZIP** on a file or folder. Choose **Extract ZIP** on an archive and enter a new folder name to unpack it. The original stays in place. Regular ZIP without a password or archive comment supports Store and Deflate. Limits are 512 items including directories, 2 GiB for both input and output and 1 MiB for the central directory. Unsafe paths, links, hidden or protected files stop the operation.
- **Move to trash** keeps the data on the same drive. Open **Trash and downloads** in the original folder and choose **Restore** or **Delete permanently**. Permanent deletion requires confirmation and includes folder contents. Rename any conflicting item before restoring. Up to 128 trash entries per folder and 512 objects in one moved tree. Panel administrators can access this trash.
- The manager, inter-router transfers and public panel links reject direct access to private staging paths. Check the settings of any other software sharing the drive separately.

## Preview files

In **Files → File manager**, select **Preview** beside a supported file. The panel streams JPEG, PNG, GIF, WebP, MP4 and WebM directly from the selected drive after signature checks. Playback depends on your browser and codecs. Text, Markdown, JSON, logs and CSV are displayed literally up to 512 KiB of UTF-8. DOCX and ODT show main document text only, with up to 1 MiB of main XML and 512 KiB of text. Large or unsupported files, including PDFs, remain available for download. HTML, SVG, links, macros and embedded objects do not run in the preview.

Preview uses the signed-in panel session and checks that the listed file has not changed. It creates no link and consumes no public download allowance. Use [Request file](public-links.md#request-files-on-usb) for a single upload from another person.
