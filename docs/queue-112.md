# Router-to-router copy recovery

In **Files → File manager**, open the destination folder and choose to copy from another router. Update both panels and grant the receiver USB access on the source.

* For a nonempty file (including an existing ZIP) or a batch of 2–8 nonempty files, the owner can select **Resume automatically after router or panel restart**. This also saves the job and its progress. Existing saved requests remain manual.
* Startup waits up to five minutes for the network and drive. Recovery verifies the profile, owner, disk and directory, requests fresh permission from the source and checks the file size and stamp. It rehashes the saved prefix with SHA-256, requests only the missing suffix and publishes without overwriting.
* Pausing prevents automatic recovery. Stopping removes the job. Check **Saved queue** if the source or permissions have changed. After an owner credential change, forget the old request and create a new one. Retry manually if the source was temporarily unavailable. Manage partials under **Trash and downloads** in the destination folder.
* Up to 64 GiB per file or folder and 512 entries per folder. Interactive work ends with the login session. Startup recovery allows up to 12 hours for the queue. Free space and filesystem support for large files are required. Folders restart from the beginning. HTTPS, browser uploads, local ZIP creation and extraction keep their existing limits.
