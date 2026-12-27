# Downloading to USB

On the **receiving router**, open **Files → File manager** and choose a drive and destination folder. On the Entware drive only `/opt/share/tsk-public` is available. Use a folder outside the panel's shares. Check whether other router software shares that folder separately.

## Direct URL

1. Select **Download from URL** and paste a direct HTTPS file link such as `https://example.org/archive.zip`. Use a secure connection to the panel for signed links.
2. Check the destination and file name. Edit the name if needed, then select **Download**.
3. After **File saved**, refresh the folder and check the size. If the panel loses the acknowledgement, check the file before trying again.

The server must use HTTPS on port 443, a valid certificate and a known Content-Length. Redirects, embedded credentials, local and special-use addresses, directly connected networks and encoded responses are rejected. Login and preview pages may return an HTML page instead of the intended file. The panel does not persist the source URL in settings or logs.

## From another router

1. Both routers must use TailscaleKeen 3.0.0 or later. On the source, open **My routers → Router access**. Grant the destination router access and enable the separate **USB and Taildrop** permission. The entire receiving node gains permission to read, copy and change files within the file manager scope. Revoke this permission after a one-off copy.
2. On the receiving panel, choose a destination folder and select **From another router**. Choose the source, drive, folder and file. Check the name and select **Copy**.
3. The routers stream data over Tailscale on panel port 8092. Copying leaves the original in place and creates no public link. A source change or revoked permission interrupts the transfer.

## Pause, resume and stop

One transfer runs at a time, up to 2 GiB and 30 minutes per file including pauses. The panel stages data in a temporary file and never overwrites an existing name. Other USB writes may be unavailable until the transfer ends.

Router copies support **Pause** and **Resume**. HTTPS requires a stable strong ETag and byte ranges (Accept-Ranges). After an interruption select **Resume** in the same login session. Start again if the source changed or the server cannot confirm the requested byte range. **Stop** cancels the transfer and discards incomplete data.

You can close the tab and return to the file manager within the same login session. Signing out, expiry or a panel restart stops the transfer. Resume is unavailable after a restart.

A working Tailscale profile is required. Downloads and pauses leave automatic recovery available. Switching profiles in the panel cancels active transfers, including paused ones. The panel also checks for external network changes periodically and before saving. Start a new download after a switch.
