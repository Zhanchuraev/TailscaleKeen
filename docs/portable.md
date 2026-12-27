# Group settings and portable backups

## Copy preferences

In **My routers → Group settings**, select one or more online routers that grant this panel administrator access. Choose this router, another managed router or a browser template and click **Load settings**. The four portable preferences are DNS acceptance, subnet acceptance, SNAT and stateful filtering. Edit any value or leave it unchanged. To reuse a selection, give it a unique name under **Save as template**. Up to 40 templates are stored in this browser per router, account and network.

**Review changes** compares each target with the snapshot in the form. Reload the source to pick up later changes. Each target is rechecked before a trial. Check real connectivity before confirming within two minutes. Closing the tab leaves the trial unconfirmed. The queue stops on failure and keeps earlier confirmed changes. Published subnets, permissions and exit nodes are managed independently.

## Backups

Compare two local entries on the current page under **Backups**. For off-device storage expand **External storage → USB or HTTPS VPS**.

- USB archives go in `.tailscalekeen-backups` at the root of the selected disk. The first save creates this directory.
- Prepare an existing [WebDAV](https://www.rfc-editor.org/rfc/rfc4918.html) folder on the VPS, such as `https://files.example.org/backups/`. Use a dedicated account restricted to the folder. Support PUT, GET and depth-one PROPFIND, Basic authentication, public DNS and trusted HTTPS on port 443 or 8443, with no redirects. Use ASCII letters, digits and `._-/` for the path.
- Use HTTPS or a trusted network between browser and panel. Choose a separate archive password of at least 12 characters. Store it separately. The panel does not save either password. External writes are manual. Scheduled backups remain local.

Choose current client settings, a local backup, or **Choose another router**. Managed remote copies include only the four portable settings described above. For subnets, hostname and other client preferences, create the backup directly on the source router. Device keys, user accounts, controller credentials, exit node selection and router firmware configuration are excluded.

**Save and verify** reads the file back, compares the bytes and verifies authenticated decryption. Files use [PBKDF2](https://pkg.go.dev/crypto/pbkdf2) with SHA-256 and [AES-GCM](https://pkg.go.dev/crypto/cipher#NewGCMWithRandomNonce). Keep the original filename, which includes the UTC timestamp. **List backups** lets you compare an archive to the current settings or two archives protected with the same password.

On the replacement router running version 2.11.0 or later, connect to the same storage, select an archive, enter its password and choose **Import**. This creates a local backup. Select **Restore** to review and separately confirm the changes. Check the hostname, subnets and network compatibility before applying.
