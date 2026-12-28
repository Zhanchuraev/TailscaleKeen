# Public links to USB files and folders

Use **Files → Public links** to share a file or folder with people outside the VPN. The data stays on the attached drive. The router and drive must be online. Configure HTTPS once per dedicated download domain. Never point a public application at the management port.

### If you see the router login

1. Select **Change domain** and check the suggested `files` subdomain and HTTPS port, for example `files.router.example:8443`. This updates the address of every link on that endpoint and preserves the tokens, counters, passwords and expiration times. The old address does not redirect. Revoke a link if its token has leaked.
2. For the registered router name, a loopback listener on `127.0.0.1` and a port from 18100 to 18399, **Set up on router** can add a persistent web application. Review every file at this address before confirming public access without router login. Resolve any pending changes in the native configurator first. If unavailable, use manual setup below.
3. Use **Check from router**. This sends a one-time HTTPS challenge without the file token or password and leaves the download count unchanged. When the router resolves its own domain to a non-public address or cannot connect, the panel can check its configured `files` application locally with TLS certificate verification. A local result confirms only the router-side configuration. Copy the new link and test it from a phone without Wi-Fi or VPN.
4. After revoking all links, remove the unused application under **Domain name** before reusing its port for another service.

## Check from the internet

**Check from router** tests the router's own path. **Check from the internet** requires an independent Linux VPS on your tailnet, with direct WAN egress. Choose a different VPS if this one already proxies the download.

After confirming that the USB file or folder is present, the router sends only the domain with its port and a one-time challenge over Tailscale. The VPS checks public IPv4 DNS and HTTPS, verifies the certificate and reads a byte range of a synthetic response at `/d/check/<challenge>`. The panel verifies the 43 returned bytes. No file token, password or file contents are sent, and the download counter stays unchanged. Test large transfers and the recipient's password separately.

For automatic monitoring, open the link's **Settings** and enable **Check from the internet every hour**. This optional switch is off by default and requires the independent probe service. The router checks active links in turn even when the browser is closed. Checks stop when the link expires or reaches its limit. Select **Refresh** to see the last external check and its time. Results are held in memory and reset on panel restart.

### Operator setup

1. From this release's source tree run `CGO_ENABLED=0 go build -mod=vendor -trimpath -o tsk-link-probe ./cmd/tsk-link-probe` on a Linux VPS with systemd. Install the executable at `/usr/local/lib/tsk-link-probe/tsk-link-probe` with mode 0755 and the [unit](../cmd/tsk-link-probe/tsk-link-probe.service) at `/etc/systemd/system/tsk-link-probe.service`.
2. Create root-only `/etc/tsk-link-probe/config.json` (0600). Replace the example overlay IPs of the VPS and router, interface names and exact allowed domains. Omit the port for HTTPS 443. Review the allowlist when devices change.

```json
{"listen":"100.80.0.2:19843","tunnel":"tailscale0","wan":"eth0","clients":{"100.80.0.3":["files.router.example:8443"]}}
```

3. Run `systemctl daemon-reload` and `systemctl enable --now tsk-link-probe`. Restart the service after configuration changes. Allow TCP 19843 only from trusted peers inside Tailscale. Keep this port off the WAN.
4. On the router create `/opt/etc/tailscale-panel/link-probe.json` (0600). Copy ControlURL from `tailscale debug prefs`, and the router and VPS IDs and the VPS tailnet IPv4 address from `tailscale status --json`.

```json
{"control":"https://controller.example","self":"router-id","peer":"probe-id","ip":"100.80.0.2"}
```

5. Refresh the list with the peer online. Allow five seconds between checks. If denied, verify the profile, exact allowed domain, port and peer address. If range verification fails, check the proxy path, Range header and 206 response.

Remove the router binding to disable the feature. Run `systemctl disable --now tsk-link-probe` on the VPS when no clients need it. Existing links remain active.

## KeenDNS or CrazeDNS

The panel shows the current IPv4 access mode. **Direct** requires a public IPv4 address and a reachable HTTPS port. **Cloud** works behind carrier NAT without a public IP. The router serves the file from USB through the relay. Automatic mode may switch between these paths.

The cloud relay supports external HTTPS ports `443`, `5083`, `5443`, `8083`, `8443` and `65083`. Use the router's configured HTTPS port. The panel warns about unsupported ports and preserves existing links and management settings. You can also use the VPS option. Keep the internal listener port out of the public URL.

1. Register the router domain in the native web configurator. See [Keenetic](https://support.keenetic.com/starter/kn-1112/en/15884-remote-access-to-home-network-resources-with-dns.html) or [Netcraze](https://support.netcraze.ru/giga/nc-1012/ru/15884-remote-access-to-home-network-resources-with-dns.html).
2. Choose **KeenDNS / CrazeDNS**. Use **Use router domain** if available and verify the suggestion. The HTTPS domain contains only the host and optional external port, for example `files.router.example:8443`. Select the internal address that the native proxy uses for this router, typically `127.0.0.1` or the router's LAN address, and a free backend port such as 18100.
3. After publishing, select **Set up on router** once. Skip this step if configured. For manual setup, create a dedicated HTTP web application on the router itself with that port and the matching subdomain, e.g. `files`. For downloads without a router login allow unrestricted access to **that application only**. Check the HTTPS redirect and certificate. Keep the backend port off the WAN.
4. Cloud speeds depend on the upstream and relay. Use the VPS option if the firmware does not support local applications, cannot reach the local service or cannot relay the Authorization header for protected links.

## VPS on the same Tailscale or Headscale network

Configure DNS and HTTPS for a dedicated download domain. Allow the chosen VPS to reach the router over Tailscale on the selected TCP port. Select **VPS**, choose the peer, enter the domain and select the backend port. In the dedicated HTTPS nginx server block use the router's Tailscale address and port shown by the panel in place of the sample address.

```nginx
location ^~ /d/ {
    access_log off;
    limit_except GET { deny all; }
    proxy_pass http://100.100.10.1:18100;
    proxy_set_header Host $http_host;
    proxy_set_header Authorization $http_authorization;
    proxy_set_header Cookie "";
    proxy_cache off;
    proxy_buffering off;
    proxy_read_timeout 90s;
}
location / { return 404; }
```

Use `nginx -t` before applying. Keep URLs out of error logs and intermediaries, and disable caching. See [nginx proxy documentation](https://nginx.org/en/docs/http/ngx_http_proxy_module.html).

## Create a link

1. Open **Files → Public links → Create link**. Choose **File** or **Folder and contents**. From the USB file manager, **Create link** opens the same form with the item selected. Nothing is published until you review and confirm.
2. Select a saved address or set up a dedicated domain as described above. Keep public data separate from private shares. On the Entware drive put files in `/opt/share/tsk-public`. To publish a folder there, choose a subfolder. You cannot publish a drive root or the entire Entware public directory.
3. Choose an optional username and password, expiry in the browser's local time and a download limit. Select the item, click **Review**, verify the address and access, then confirm **Publish**. A configured proxy can make the link public immediately.
4. Choose **Copy link** or **QR code**. The router generates the QR code locally from the URL. Anyone with the link or a picture of the code can open it. Send the username and password separately. Neither is included in the QR code. Verify a download over a cellular connection with Wi-Fi and VPN off.

**Folder access includes future files.** Recipients can browse subfolders and download individual files. New files and subfolders become available through the same link. Keep only material intended for these recipients in the selected tree. Hidden files, symbolic links and restricted names are filtered. A public folder cannot overlap another public link. Folder access is read-only.

<a id="delivery"></a>

## Recipients, pause and history

Open **Files → Public links** on the router with the USB drive. Changes keep the existing URL, landing page and QR code. Active transfers may stop.

1. Set a primary login when creating a link or in **Settings**. **Generate password** makes a 20-character password in the browser. After saving, the button to copy the link, username and newly entered password together is available for two minutes or until dismissal or refresh. Copying places the password on the clipboard. Old passwords cannot be retrieved.
2. Open **Users** on a password-protected link. Add up to eight extra logins, replace their passwords, set personal quotas or remove a login. Edit the primary login in **Settings**. Remove additional users before removing protection.
3. Individual and global quotas both apply. Zero disables the corresponding limit. With either limit active, starting a transfer consumes a download with resume disabled by default. Password changes retain personal charges. A disabled personal limit accrues no new charges. Deleting and recreating a user resets their personal count. The global count stays intact.
4. Under **Expiry, speed and pause**, set an expiry in local time or clear it for unlimited duration. Pause and resume without changing the address. Renew an expired link by selecting a future date or clearing the field. Concurrent transfers share the rate in KiB/s. Zero disables throttling.
5. **Download history** shows time, login, proxy IP, transfer size and result. The panel retains the last 128 transfers across all links in memory until restart unless archiving is enabled. Range requests appear separately. Failed sign-ins and probes are excluded.

For the connecting IP behind a private VPS, set `proxy_set_header X-TSK-Viewer $remote_addr;` in the dedicated nginx download location. Validate the proxy configuration before enabling **Show the client IP reported by the VPS** under **Expiry, speed and pause**. Only enable this if the proxy overwrites the header. Another upstream proxy may be the connecting client. The reported IP is informational and never grants access. KeenDNS and CrazeDNS show the immediate peer only.

For a downgrade to 8.4.1 use a compatible snapshot. Earlier panels cannot read new delivery settings. Verify previously revoked links remain revoked after restoring.

<a id="access"></a>
## Manage access

Go to **Files → Public links**, click **Settings** beside a file or folder, then open **Link access**.

- **Add password**. Enter 8–128 bytes. Leave the username blank to use `file`, the default for protected links created before 8.4.1.
- **Change username or password**. Leave the new password blank to keep the current one. Keep the existing username to change just the password. Usernames are case-sensitive and can contain letters, decimal digits and `. _ @ + -` without spaces, up to 64 UTF-8 bytes.
- **Remove password**. Confirm that anyone with the existing URL or QR code may access the publication without signing in. Save the settings. For folders this includes future files.

The same credentials apply to both the direct URL and the download page. The URL, QR code, expiry and counters stay the same. Active transfers may stop. If your browser supplies stored credentials, test in a private window. Leave access unchanged when editing just the quota or automatic checks.

In **My routers** both panels need the update and the target must grant file and publication access. Incoming file requests require a password and accept a custom username at creation. Revoke and reissue a request to change its credentials.

Before downgrading to 8.4.0 or earlier, switch protected links back to `file` and revoke upload requests with custom usernames. Older versions cannot read the new `Username` field. Normal upgrades require no link edits.

## File exchange page

On an active file link, select **Page with a download button**, then **Copy page address** or **QR code**. The page shows the file name, size and download button, plus UTC expiry and remaining downloads where applicable. Viewing the page consumes no downloads.

The page appends `/page` to the direct URL. Both remain available with the same password, expiry, quota and revocation. The panel selection only changes the copied or QR address. Folder links already show a listing. File requests have a separate upload page. Both KeenDNS and VPS use the existing `/d/` and `/u/` routes. Make sure a custom proxy allows nested paths under `/d/`.

## Page settings and active downloads

Open **Page and resume** on a download link. The extra options start disabled. Applying a change stops current transfers.

- Set a heading and a PNG logo up to 256 × 256 pixels and 6 KiB. For individual files, select **Page with a download button** before copying the URL.
- **Allow browser preview** offers inline PDF, JPEG, PNG, GIF, WebP, MP3, WAV, Ogg, MP4 and WebM files after a format check. Both the shared and personal quotas must be unlimited. Playback and display depend on browser support.
- **Allow resume with a quota** allows the same user to continue a counted, interrupted request for one hour. The downloader must send the original ETag as `If-Range` along with `Range: bytes=N-`. The restart point must move forward and be within 1 MiB of the last byte sent. The proxy must preserve the headers. Up to 32 checkpoints per publication live in RAM. Starting over uses another download. Manual cancellation, a changed link or file, or restarting the panel invalidates the checkpoint.
- **Save download history** retains records in the panel’s private Entware directory, on USB if that is where Entware is installed. Logins, IPs, timestamps and sizes are saved for selected links from the last 128 requests across the panel. Passwords and file names are excluded. Writes are batched about once a minute and on orderly shutdown. Disabling the option clears the saved history for that link.

Under **Users**, set a shared bandwidth cap per account in KiB/s. Use **Restrict to subfolder** on an additional account to present a directory such as `Docs/2026` as its root. Leaving the field empty grants read access to the entire shared folder, including future files. To accept uploads, use **Request file** for a separate, private folder.

**Active downloads** shows current progress and average speed while the dialog is open. Choose **Stop** and confirm to interrupt one transfer. Charged slots remain spent. Other downloads continue.

## Limits and traffic

Choose **Settings** on a link to change its limit or hourly check. Changes keep the existing counter and URL.

- **Unlimited** (blank or `0`). Each completed full file response (HTTP 200) adds one download. Range requests support resume and add traffic only.
- **Limited** (`1` to `1,000,000`). A download counts when it starts, even if interrupted. The router records it before sending file data and by default ignores range requests, so a retry starts from the beginning and consumes another download. All files in a folder share one limit. Browsing, HEAD requests and panel checks do not use the allowance.
- **Limit reached** closes access, including folder browsing. Setting the limit at or below the current count closes access immediately. Raise the limit above that count or clear it to restore access while the link is valid.
- **Sent** totals file bytes delivered by the router, including partial responses and data sent before an interruption. The latest traffic and unlimited-download counts may be lost on power failure. The **Downloads** total retains earlier counts if you change the mode.

## Replace, revoke or downgrade

- **Replace file** preserves the URL, password, expiry, limit and counters. Reselect a file if its size or modification time changes. To change the published folder, revoke the old link and create another.
- **Revoke** closes the link. USB data and previously downloaded copies remain. Remove unused upstream mappings before reusing a backend port.
- The router supports 64 links on up to 8 endpoints and 8 concurrent transfers. VPS links pause outside their original profile or when the peer is unavailable.
- **Before downgrading**, keep a private backup of the current data. Restore a backup of the panel and its link configuration made before the upgrade. Version 1.44.0 and older cannot read new fields in `public-links.private.json`, including traffic counters. Restoring an older backup can bring back revoked links and earlier counters. Review all links before restoring public access.

## Request files on USB

1. Open **Files → Public links → Request file**. Choose a dedicated private subfolder, never a shared folder or the root of a drive. Check SMB, FTP and third-party services independently. This is separate from **Download from URL**, where the router fetches an existing HTTPS file.
2. Select an HTTPS endpoint. Enter a separate 8–128 byte password, an expiry within seven days a file count from 1 to 16 and a size limit per file of 1–2048 MiB. Review and explicitly confirm. Updating the panel does not enable uploads or convert download links.
3. Share the link or local QR code and send the chosen username and password separately. The sender opens the HTTPS URL in a browser, signs in, selects one or more non-empty files and selects **Send**. The browser uploads these one at a time. The sender cannot read the directory, select a destination name, replace files or download the result. The request rate limit depends on the maximum file count. Transfers stop at expiry or after 30 minutes.
4. Refresh the list and check the generated `incoming-….bin` files on USB. Multi-file requests number them starting at one. Check the contents before opening. Revoke the request to release the folder for management. A full transfer consumes one slot before the final no-replace rename. After a storage error or lost acknowledgement, check USB before creating another request. Revocation does not delete the file. Revoke requests before downgrading to a version without upload support.

**KeenDNS / CrazeDNS** proxies the dedicated application. Direct and cloud modes need HTTPS, HTTP Basic authorization, the original `Origin` header, `X-TSK-Upload` and a known Content-Length. Cloud and firmware limits may reduce the maximum upload size. Use a small test file first. Download checks do not test uploading. Use the VPS option if the relay does not preserve these headers or blocks POST.

**VPS** requires an additional optional location in the dedicated HTTPS server alongside `/d/`. Keep `/d/` read-only. Substitute the router address and chosen port. Match `client_max_body_size` to the desired upper bound. Do not log request URLs or authorization. Validate with `nginx -t` before reloading. Removing this location turns off VPS uploads.

```nginx
location ^~ /u/ {
    access_log off;
    limit_except GET POST { deny all; }
    client_max_body_size 128m;
    proxy_pass http://100.100.10.1:18100;
    proxy_http_version 1.1;
    proxy_set_header Host $http_host;
    proxy_set_header Authorization $http_authorization;
    proxy_set_header Origin $http_origin;
    proxy_set_header Cookie "";
    proxy_request_buffering off;
    proxy_cache off;
    proxy_buffering off;
    proxy_read_timeout 90s;
}
```
