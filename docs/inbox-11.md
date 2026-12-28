# Receive a folder or a large file

## Create a request

1. In the local panel, open **Files → Public links → Request a file**. Choose a dedicated private USB directory. Check that SMB, FTP and web servers do not expose it.
2. Set an HTTPS address, password and expiry of up to seven days. Select **Advanced file and folder uploads**. Set a limit of 1–256 files and a per-file size of 1–65,536 MiB (64 GiB). Large files need a compatible filesystem and enough free space. Every file in a folder uses one slot.
3. Review and confirm the request. Share the link and send the credentials separately. The sender can upload files without listing or downloading anything in the directory.
4. After delivery, the panel shows a notification. Open **Public links** to check the counter. Files are stored under `incoming-<request ID>` inside the chosen directory. Notifications contain a count only and remain available for up to an hour or until the panel restarts. Revoke the request to manage the received files. Inspect them before opening.

Existing requests keep their settings. With the new option off, uploads run sequentially with up to 16 files of 2,048 MiB each and automatically assigned `.bin` names. Revoke advanced requests before downgrading.

## Send and resume

Open the HTTPS link in a modern browser. Choose files or a folder, review the list and click **Send**. The browser uploads up to two files at a time and preserves names and nested folders. Empty files are supported. Browsers omit empty directories. If your browser lacks a folder picker, send an archive. Hidden and reserved names, dangerous extensions and invalid paths are rejected. Existing files are never replaced.

After an interruption, click **Resume** in the same tab. You can also **Pause** or **Cancel**. After a reload, select the same files again in the same tab. This requires access to session storage, which stores a random value without passwords or file lists. The browser verifies the previously sent contents before continuing at the last confirmed 8 MiB block. Cancelling leaves completed files in place.

Incomplete transfers expire after an hour of inactivity or at the request expiry, whichever comes first. Closing the tab, revoking or changing a request, or restarting the panel can require a fresh upload. Each router allows two simultaneous writes and eight pending files, at most two pending per link. The free-space check includes pending files. Each completed transfer consumes one slot before the final no-replace operation. Check the directory and counter after a storage error or lost acknowledgement.

## Proxy requirements for `/u/`

Use [a dedicated web application or VPS location](public-links.md). Allow HTTPS GET, HEAD and POST on `/u/`, including empty POST bodies for status and cancellation. Keep `/d/` read-only. Never expose the administrative panel.

Pass `Authorization`, `Origin`, `Content-Type` (`application/octet-stream`), `Content-Length`, `X-TSK-Upload`, `X-TSK-Key`, `X-TSK-Name`, `X-TSK-Size` and `X-TSK-Offset` unchanged. Preserve the original host and port. Disable caching, request buffering, URL and header logging. Keep `proxy_http_version 1.1` and `proxy_request_buffering off` in nginx. Set `client_max_body_size` to accommodate 8 MiB blocks and complete files for standard requests. The `128m` example supports advanced mode. Run `nginx -t` before reloading. Each block has a 30-minute deadline, subject to earlier expiry or proxy timeouts.

Firmware and cloud KeenDNS / CrazeDNS limits can interfere with uploads. Test with a file larger than 8 MiB, pause and resume. A successful link reachability check alone does not test uploads.
