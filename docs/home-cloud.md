# Home cloud and VPS copies

[Русский](home-cloud.ru.md) · [Guide](../README.md)

Sign in to TailscaleKeen as the **panel owner** and open **Cloud**. Use a secure connection when signing in and managing passwords.

| Tab | Where files live | What you can do |
| --- | --- | --- |
| **Home cloud** | Router USB drive | Open files, check the service and manage users |
| **VPS drive** | A separate server | Connect private storage, upload and download files |
| **Sync** | Originals on USB, selected versions on the VPS | Copy the owner's files manually or on a schedule |

**Updating the panel does not install SFTPGo, expose a service to the internet or start copying files.** If the home cloud is missing, see [Setup](#setup). You can use the VPS drive independently.

## Open home files

1. On **Home cloud**, select **Refresh**. Check the service, domain and free space. The storage indicator covers the entire USB drive.
2. If the service is stopped, select **Start** and confirm. Stopping the service interrupts access for all home cloud users and leaves their files on disk.
3. Select **Open cloud**. Sign in with a cloud username and password in the new tab. Use the [home cloud portal](portal.md) to upload, download and organise files.

**Domain configured** means the panel recognised the KeenDNS or CrazeDNS rule. To check internet access, open the same address on a phone using mobile data with Wi-Fi and VPN off. Home files require the router to be online and the USB drive to be attached.

If the open button is missing, check the USB drive, service, local certificate and domain rule. If cloud sign-in works but users are unavailable, check the local management API on the router. Keep it off the internet.

## Users

1. Select **Home cloud → Users → Create user**.
2. Choose a username with 3–32 characters. Use lowercase Latin letters, digits, hyphens and underscores. Start with a letter or digit.
3. Enter a separate cloud password twice. Use at least 10 characters and at most 72 UTF-8 bytes. Some characters need multiple bytes. Avoid the username, a leading `$`, reserved password hash prefixes, control characters and leading or trailing spaces.
4. Set an integer quota in GiB and select **Create**. Setting `0` allows the user to consume all remaining disk space. Give the user the cloud address and their own sign-in details.

Each new user gets a separate folder. A cloud account grants no TailscaleKeen permissions. **Change password** sets a new password. You cannot retrieve the current password. **Disable** blocks access and keeps the files. **Enable** restores access. The panel requests disconnection of the user's current sessions after changes. You cannot disable the cloud owner from the panel.

## Save copies on a VPS

1. Open **VPS drive**. Enter the HTTPS origin and publisher password of a `tsk-replica` server supporting the version 12.5 private drive. Select **Verify and save**. The router stores the password encrypted. Everyone using that publisher password shares the same VPS directory. [VPS setup details](release-125.md).
2. In **Sync**, open folders and select up to **32 individual files** from the owner's home folder. Whole folders and other users' directories are outside the selection.
3. For an initial test, leave **Copy on a schedule** off. Select **Save**, then **Copy now**. When the job finishes, open the indicated `USB-…` folder on the VPS and check the copy.
4. For automatic copies, enable the schedule, choose an interval of 15 minutes, 1 hour, 6 hours or 1 day, and save. The first scheduled check happens after the interval elapses.
5. To stop future runs, turn off the schedule and save. Stopping the home cloud web service leaves this job active. The panel reads the USB drive directly.

Copies travel **from USB to VPS only**. Changed files get new names with a timestamp and version identifier. Earlier copies remain on the server. Deleting the original or clearing a selection leaves its copies intact. To restore a file, download the required version from the VPS and upload it to your home cloud. Copying does not create a public link.

| Status | What to check |
| --- | --- |
| No changes | The selected versions are already on the VPS. |
| Some files were not copied | Review the selected files. Make sure they are available and no longer being written. |
| Source, connection or destination changed | Check the USB drive, VPS address and existing copies. Once verified, save the selection again to copy into a new folder. |
| Not enough space | Check quota, server storage and proxy upload limits. The VPS drive allows up to 512 items and 64 GiB per file. Your server may impose lower limits. |

## Setup

This section is for router administrators. The integration requires a separately provisioned **SFTPGo 2.8** service on Entware. Back up router settings, the account database and files before making changes. Use a USB filesystem with Unix permissions, such as ext4.

- Create the owner's `Cloud` folder and the `CloudUsers` parent directory on the same disk under `/tmp/mnt/<UUID>`. Set UID and GID `40101:40101` and mode `0700` on the former, `0:0` and `0711` on the latter. Run the service as `40101:40101`. Create an SFTPGo owner account with `Cloud` as its home. Avoid symlinks. Keep the original owner directory in place. Review SMB and FTP permissions separately.
- Disable the SFTPGo web client and WebAdmin. Bind the private HTTPS REST API to `127.0.0.1:18442`. The panel checks that `GET /healthz` returns HTTP 200 with body `ok`. Restrict its dedicated service account to `127.0.0.1/32` and the permissions `view_users`, `add_users`, `edit_users`, `view_conns` and `close_conns`. Disable unused protocols.
- The script `/opt/etc/init.d/S97usbcloud` must support `start`, `stop` and `status`. Under `/opt/etc/usbcloud/`, provide `upstream.crt` with the trusted PEM certificate for the local SFTPGo services, `identity` with the decimal inode number of the owner directory, and `panel.json` with the fields below. The certificate must be valid for IP `127.0.0.1`. The script and files must be owned by root with no group or world write access. Set mode `0600` on `panel.json`.
- Install the [cloud portal](portal.md#provisioning). Configure the `cloud` web application in KeenDNS or CrazeDNS with `domain ndns`, `ssl redirect`, `security-level public` and a single `upstream https 127.0.0.1 18444`. The portal checks cloud credentials against SFTPGo. Only publish after verifying that unauthenticated clients cannot access files. Never publish the API, administration panel or disk root.

| Field in `panel.json` | Value |
| --- | --- |
| `Admin`, `Password` | A dedicated local API username and a random 32–128 byte password. |
| `Owner` | The file owner's username, distinct from `Admin`. Both names must follow the username rules above. |
| `Root`, `UsersDir` | Absolute paths to `Cloud` and `CloudUsers` using the disk UUID. |
| `URL` | External HTTPS origin for the `cloud` subdomain, including any nonstandard port. Omit the path and trailing slash. |

After setup, verify sign-in, upload and download a small test file, and confirm that access without a password is denied. Keep `panel.json` and the account database out of support requests.
