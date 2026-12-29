# Users and shared folders on USB

[Русский](home-cloud-users.ru.md) · [Home cloud](home-cloud.md)

As the panel owner, open **Cloud → Home cloud → Users**. These accounts grant file access. Panel access is separate.

## Grant file access

1. Select **Create user**, set the username, password and personal folder quota in GiB. Zero means unlimited. Use **Access and quota** to edit an existing account.
2. **Read only** allows browsing and downloads. **Read and write** also allows making directories, uploading and overwriting files. **Read, write and delete** adds deletion and renaming.
3. Enable **WebDAV** when needed. Both the service and the user permission must be enabled. Connect using the HTTPS address in the panel. **Create public links** is independent. Check and revoke existing links separately when disabling it.
4. Save the settings. Current connections for that account may close. If another administrator has changed the account, refresh the list and review permissions again.

Password changes are separate. To remove an account, disable it first, open **Access and quota**, select **Delete user** and enter its username. Files remain on USB and continue to use disk space. Recreating the same username gives it a new empty home. You cannot disable or delete the primary owner.

## Share a folder

Under **Shared folders**, choose **Create folder**. Set a name and a separate quota. The owner now sees `Shared-Name`. For each additional member, select **Manage access**, choose a user and grant a permission level. Choose **No access** to revoke access while retaining the files. Personal folder permissions stay unchanged.

The panel supports up to 16 shared folders. Rename any conflicting item in a personal folder before granting access. If creation is interrupted, refresh the list and check SFTPGo before retrying. It may have created the directory before losing the response.

## Login activity

**Login activity** shows active requests and recent successful logins. Clients can disappear between transfers. Addresses can refer to an upstream proxy. WebDAV can reuse cached authentication. SFTPGo may update the last login time with a delay. The history stores only time, username and protocol and displays up to 32 entries per user and 256 total.

## SFTPGo administrator notes

- Grant the local service account `view_users`, `add_users`, `edit_users`, `del_users`, `view_conns`, `close_conns` and `manage_folders`. Keep the administrative API on loopback only. Enable SFTPGo quota tracking.
- Use `40101:40101` and `0700` for the owner's `Cloud` directory and `root:root` and `0711` for its sibling `CloudUsers`. The panel creates private and shared directories with random IDs inside the latter using `40101:40101` and `0700`. Exclude both roots from USB sharing.
- For history, configure `data_provider.post_login_scope=2` and set `data_provider.post_login_hook` to an absolute executable script path. Keep the script owned by `root:root` with mode `0755`. The service runs it as UID 40101. Install a separate copy of the panel binary at `/opt/etc/usbcloud/portal` owned by `root:root` with mode `0755`. Update that copy with the panel. Keep the main panel directory private. Example script follows.

```sh
#!/bin/sh
exec /opt/etc/usbcloud/portal cloud-login-event
```

The service needs write access to `/opt/var/lib/usbcloud`. The `logins.tsv` file uses mode `0600` and is capped at 24 KiB. History starts when the hook is enabled. To verify, sign in again and refresh after a few seconds. Web portal login via `/api/v2/user/token` appears as HTTP even over TLS.
