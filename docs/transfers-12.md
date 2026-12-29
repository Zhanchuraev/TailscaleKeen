# Router transfers in TailscaleKeen 12

Update the source, destination and controller panels. Grant USB and Taildrop only to trusted nodes. The receiver needs access to the source, and the controller needs access to both endpoints. Updating does not grant access.

## Resume an interrupted folder

1. On the receiving panel open Files → File manager and choose a destination drive and folder.
2. Select From another router, browse the source drive and select Copy folder.
3. Enable Keep progress across restarts. Save the job as well if you want to restore the queue. Automatic restart recovery requires a separate owner opt-in.
4. After disconnecting, resume from Trash and downloads in the same folder or restore the saved job from Saved queue. Start only one copy.

Allow space for two copies. A private staging file stores visible file contents in index order. Recovery verifies source names, sizes and object stamps, the original staging inode and the SHA-256 of the saved prefix. Final publication rechecks the index and uses a no-overwrite rename. If the source changed, start a new transfer and remove the obsolete partial from Trash and downloads.

USB peer limit is 1 TiB per file or folder and 512 visible folder entries. Each attempt lasts up to 24 hours, subject to session, sign-out, profile and access checks. The filesystem and available space must support the requested size. Taildrop, browser, archive, scheduled snapshot and VPS limits are separate.

## Two streams and queues

In My routers → Files → File manager choose the source, click Select files and mark 2–8 files from one folder. Click Copy to USB, check receiver, drive, folder and item numbers, then confirm. The destination pulls bytes directly from the source. Only commands and metadata go through the control panel.

Each destination accepts one group with up to two concurrent streams. Each file commits independently without overwriting. A failure prevents further dispatch. The other active stream can finish.

My routers → Files → Queues shows this controller’s latest transfer on each accessible receiver. Stop a transfer, prioritize the next waiting file or skip an item by its number in the confirmation list. Closing the page does not stop a transfer. Group status lives in receiver memory. Other controllers’ jobs and private login queues remain hidden. Use the receiver’s own file manager for restart recovery.

## Compare before sync

Open the destination folder, browse a remote source folder and preview a two-way sync plan. The preview lists files present on only one side, type and content mismatches, and the count of equal entries. Matching sizes trigger SHA-256 comparisons over the network. The preview labels files that could not be checked within 20 seconds. Sync performs its own conflict checks at runtime. Review the conflict policy before saving. Previewing a plan does not start synchronization or delete files.
