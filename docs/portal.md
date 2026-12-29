# Home cloud 13.0

Choose **Cloud → Home cloud → Open cloud** and sign in with a cloud account. Search, star and preview files. Deleting and replacing files through the portal saves trash and earlier versions on USB against the quota. WebDAV, direct USB access and the original client at `/web/client/login` bypass this history. Keep a separate backup. Anyone receiving a public file link can access its target until expiry or revocation. Revoke it before reusing a path.

Enable WebDAV, grant it to individual [accounts](home-cloud-users.md) and copy the full HTTPS URL including its port. Use Finder (⌘K), a Windows WebDAV network location or a WebDAV client. ZHeadscale accepts the same URL for photo uploads. Test one photo before enabling automatic uploads. iOS determines background execution. Disabling WebDAV blocks new requests and keeps browser access available.

**Sync** offers [versioned VPS copies](home-cloud.md) and access to paired USB folder transfers. Transfers require explicit grants. Private cloud directories remain excluded from general USB access. No automatic transfers start on upgrade.

## Provisioning

Back up SFTPGo, its database and the drive first. Follow [initial setup](home-cloud.md) and [account permissions](home-cloud-users.md). Restrict all local listeners to 127.0.0.1. Enable [SFTPGo 2.8 WebDAV](https://docs.sftpgo.com/2.8/config-file/) over HTTPS on 18443 with user caching disabled. Deny DAV for every unauthorized account. Keep the web client on 18441 and the private REST API on 18442.

Install a verified copy of the release binary as `/opt/etc/usbcloud/portal`. Run `portal cloud-portal` as UID/GID 40102 without additional groups. Create `/opt/var/lib/cloudportal` owned by this user with mode 0700. In `/opt/etc/usbcloud` provision the following files.

- `upstream.crt` pins the local certificate with SAN 127.0.0.1. Set up a trusted loopback TLS certificate and matching key as `portal.crt` and `portal.key`. Restrict key access to root and group 40102.
- `portal.json` (root:40102, 0640) has keys `Origin` (exact external HTTPS origin for cloud without a trailing slash), `Observer` and `Secret`. Use a separate loopback-only administrator with just `view_users` and a random password of at least 32 characters.
- The owner controls `dav.enabled` through the panel. Its absence keeps WebDAV closed.

Check the local HTTPS listeners. Route the KeenDNS/CrazeDNS cloud name to HTTPS 127.0.0.1:18444 and dav to HTTPS 127.0.0.1:18445 with TLS redirect. The gateway and WebDAV service handle authentication. Keep direct access to private ports, admin and REST closed. Test PROPFIND, MKCOL, PUT, MOVE and DELETE through the actual proxy. Panel checks run locally. For rollback disable WebDAV, remove only the new dav mapping and restore the old cloud upstream. Preserve metadata, database and files.