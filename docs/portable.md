# Group settings and portable backups

## Copy preferences

In **My routers → Group settings**, select one or more online routers that grant this panel administrator access. Choose this router, another managed router or a browser template and click **Load settings**. The four portable preferences are DNS acceptance, subnet acceptance, SNAT and stateful filtering. Edit any value or leave it unchanged. To reuse a selection, give it a unique name under **Save as template**. Up to 40 templates are stored in this browser per router, account and network.

**Review changes** compares each target with the snapshot in the form. Reload the source to pick up later changes. Each target is rechecked before a trial. Check real connectivity before confirming within two minutes. Closing the tab leaves the trial unconfirmed. The queue stops on failure and keeps earlier confirmed changes. Published subnets, permissions and exit nodes are managed independently.

## Backups

Compare two local entries on the current page under **Backups**. For off-device storage expand **External storage → USB or HTTPS VPS**.

- USB archives go in `.tailscalekeen-backups` at the root of the selected disk. The first save creates this directory.
- Prepare an existing [WebDAV](https://www.rfc-editor.org/rfc/rfc4918.html) folder on the VPS, such as `https://files.example.org/backups/`. Use a dedicated account restricted to the folder. Support PUT, GET and depth-one PROPFIND, Basic authentication, public DNS and trusted HTTPS on port 443 or 8443, with no redirects. Use ASCII letters, digits and `._-/` for the path.
- Use HTTPS or a trusted network between browser and panel. Choose a separate archive password of at least 12 characters. Store it separately. Manual backups do not save either password. The local and external schedules work independently.

Choose current client settings, a local backup, or **Choose another router**. Managed remote copies include only the four portable settings described above. For subnets, hostname and other client preferences, create the backup directly on the source router. Device keys, user accounts, controller credentials, exit node selection and router firmware configuration are excluded.

**Save and verify** reads the file back, compares the bytes and verifies authenticated decryption. Files use [PBKDF2](https://pkg.go.dev/crypto/pbkdf2) with SHA-256 and [AES-GCM](https://pkg.go.dev/crypto/cipher#NewGCMWithRandomNonce). Keep the original filename, which includes the UTC timestamp. **List backups** lets you compare an archive to the current settings or two archives protected with the same password.

On the replacement router running version 2.11.0 or later, connect to the same storage, select an archive, enter its password and choose **Import**. This creates a local backup. Select **Restore** to review and separately confirm the changes. Check the hostname, subnets and network compatibility before applying.

## Daily backups to a VPS

1. Prepare a separate WebDAV folder for each router. Restrict its account to that folder. Automatic cleanup requires strong ETags on GET and [conditional DELETE with If-Match](https://www.rfc-editor.org/rfc/rfc9110.html#section-13.1.1).
2. Sign in as owner on each router. Open **Backups → External storage → Scheduled VPS backups**. The schedule starts disabled. Enter UTC time, retention from 1 to 90 days, folder URL, username and both passwords. Keep a separate record of your folder credentials and archive password.
3. Confirm **Back up and enable**. The panel immediately writes the current profile's client settings and subnets, reads back and compares the bytes, decrypts the settings and prepares commands for a fresh client without executing them. A failed initial verification leaves the previous schedule unchanged. After a lost connection, press **Refresh** and check the folder before trying again.
4. The browser may be closed. Each router supports one schedule, paused while another Tailscale profile is active. The panel catches up once after a missed slot. After a VPS connection error, the next attempt occurs at the next daily slot. Use **Back up now** for an extra run.

After a successful verification the panel can remove up to four expired files recorded by this schedule per run. It checks the original upload receipt, checksum and strong ETag. If these checks fail, the file remains. Manual backups and archives from other routers are excluded. At 192 outstanding receipts uploads pause. Review storage permissions and remaining files before reconfiguring.

The router encrypts schedule credentials with a local key. Anyone with root access to the router can recover them. **Disable and forget passwords** removes local credentials and upload receipts. Existing files on the VPS remain. Manage previous files manually after changing the folder, username or archive password. On a replacement router import the archive manually, review the changes and set up a new schedule.
