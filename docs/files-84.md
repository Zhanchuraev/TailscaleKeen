# Files in panel 8.4.0

Open **Files → USB**. The three new features are opt-in. Regular uploads and paired sync still preserve existing files.

## Resume an upload after closing the browser

1. For a file larger than 1 MiB and up to 2 GiB, choose **Upload file → Allow resuming after closing the browser**. The browser reads the entire file to calculate its SHA-256 before sending it.
2. If the connection drops or the browser closes, sign in with the same username. Open the original destination folder on the same drive, then **Trash and downloads**.
3. Select the original file and click **Resume**. The browser recalculates SHA-256. The router checks the saved prefix, receives the remaining bytes and verifies the whole file before publishing it. Matching names and sizes alone are insufficient.

Closing the browser stops transmission. The first data checkpoint is saved after about 1 MiB and subsequent checkpoints about every 8 MiB. Bytes after the last checkpoint are sent again. If the upload never started, select the file again. Keep the dialog open when using the older **Allow resuming after interruption** option.

If the original file changed, cancel recovery and upload the new version under an unused name. Discard unwanted partial files in **Trash and downloads**.

## Recover the queue after a restart

The panel owner can enable **Keep this job in the queue across restarts** for HTTPS downloads, single or multiple items copied from another router, and ZIP creation or extraction. Up to eight jobs can be saved per user and network profile. Each item in a batch takes one slot.

- For individual files, also check **Keep progress across restarts** to resume from saved bytes. HTTPS requires a stable ETag and Range support. Transfers without checkpoints, folders and ZIP jobs restart from the beginning.
- Sign in to the same profile, open **Saved queue**, check the paths and reconnect any missing drives. Select jobs, re-enter the exact original URL for each HTTPS download, click **Run selected** and confirm. Nothing starts automatically. The panel encrypts the queue with its local key. URLs and passwords are never saved in the queue.
- Active jobs appear in the transfer panel. Completed or explicitly stopped jobs are removed. A failure or sign-out leaves unfinished saved jobs available for review. Changes in permissions, source or object identity may require a new job. Existing destinations block retries.
- **Forget selected** removes only queue entries. Partial files remain in the destination folder. If you finished a transfer through **Trash and downloads**, verify the file and remove any remaining queue entry.

## Mirror a folder once

1. On this router, open a dedicated destination subfolder. Check that the drive has room for a complete copy. The other router must grant USB access through **My routers**.
2. Click **From another router**, choose the router, drive and source subfolder, then **Mirror into this folder**. The source is read-only for this operation.
3. Check the direction, additions, replacements and deletions. The comparison reads source files over the network. Applying the mirror copies the whole tree again. Review removals carefully even if the source appears empty. Acknowledge any deletions separately, click **Apply mirror** and confirm within five minutes.
4. When complete, open **Trash and downloads** in the parent folder of the destination. It holds the entire previous folder. To roll back, rename the new mirror first and restore the old folder. Check any scheduled trash cleanup policy.

Only visible source items are mirrored. Each side can contain up to 511 nested items and 2 GiB of data. Hidden or restricted destination items, links, case or type conflicts, changes after review and shared destinations block replacement. Check the destination and trash before retrying after an interruption. If power fails before the exchange, an incomplete staging copy may remain in trash.

Choose a destination outside paired sync and managed version folders. The USB filesystem must support Linux `RENAME_EXCHANGE`. If exchange fails, the original directory stays in place. Mirrors never run on a schedule or enter the recovery queue.
