# Panel users and security

Open **Client and panel → Users and security → Open**. Accounts apply to this panel only. They are separate from Keenetic, Headscale and fleet permissions.

| Role | Permissions |
| --- | --- |
| Owner | The existing account. Manages additional users, roles, the panel port and other users' sessions. |
| Administrator | Manages the network, files, updates and router reboots. Grant this role only to trusted people. |
| Viewer | Sees the router summary and Tailscale peer counters. No access to files, logs or network settings. |

Add up to 32 users with individual passwords of at least 12 characters. Viewer is the default role. Confirm with your owner password. Changing a role or deleting an account ends its sessions. Already submitted jobs may continue.

## Two-factor sign-in

Use a trusted connection, preferably HTTPS. Check the router and phone clocks. Each user can enable 2FA with their current password, scan a locally generated QR code or enter the key manually, then confirm a six-digit code within five minutes. Save a secure backup of the key. Other sessions of that account end. At login, the code field appears after password verification. Wait for a new code after a successful verification. Disabling 2FA requires both the password and a fresh code.

The [TOTP configuration](https://www.rfc-editor.org/rfc/rfc6238.html) in `auth.json` requires the local `admin-browser.key`. Do not remove the key or copy it to another router. Older releases do not enforce 2FA after a downgrade. The owner can delete and recreate additional accounts if necessary. As a last resort, SSH command `tailscalekeen reset-password` resets **all** local accounts and second factors. Run it on a trusted network and create a new owner immediately.

## Sessions and activity

Sessions expire after eight hours. Use **Sign out** for the current one. Other sessions can be revoked from the table. The owner sees all sessions. Other users see only their own.

The activity log shows up to 60 recent available sign-ins, sign-outs and JSON API operations with username, address and HTTP status. Check job logs for actual completion of queued operations. Streaming file transfers and background activity are outside this list.
