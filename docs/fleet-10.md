# Managing publications on trusted routers

## Grants

Update both panels. On the router hosting the data or application, sign in as the owner. Open **My routers → Router access** and select the controlling node. Choose **Router administrator** only for a trusted router. The role itself already allows network and service administration. The following grants start disabled. Choose the ones you need, review and confirm.

| Operation | Additional permissions |
| --- | --- |
| Request files | USB and Taildrop → Public links → Request files on USB |
| Manage pages, limits and recipients | USB and Taildrop → Public links → Manage links and recipients |
| Create and delete VPS copies | USB and Taildrop → Public links → Manage VPS copies |
| Publish applications on the internet | Ports and services → Publish applications online with Funnel |

The grant applies to the **whole Tailscale node** in the current profile. Only grant it to a router you control. The controlling panel requires an owner login for new operations. Reverse access is separate. Older panels retain their original features. If controls are missing, check both panel versions and grants on the receiving router. Refresh the router list after changing permissions.

## Files

Choose **My routers → target router → Files**. The selected router handles file content directly. Configure the web application or reverse proxy on that router before first use.

- Choose **Request files** next to a subfolder. Set a domain, password, expiry within seven days, one to sixteen files and a per-file size up to 2048 MiB. The sender has upload access only. Copy or revoke the request under **Public links**. Received files remain on USB.
- Choose **Settings** for a download. Adjust credentials, quotas, expiry, speed, pause, recipient accounts and subfolders. **Page and resume** controls branding, browser preview, resumable downloads and history. **Page link** copies the download page address. Changing access may stop active transfers.
- If a change is unconfirmed, refresh the list on the selected router before retrying.

## Offline VPS copies

For a single file up to 8 GiB without expiry, quotas, additional recipients or rate limits choose **VPS copy**. Use your own tsk-replica server behind HTTPS. Enter the origin, publisher password and lifetime of 1–30 days. The selected router receives the publisher password and uploads the file directly. The panel adds no encryption at rest on the VPS.

Keep the dialog open until completion. Save the generated download password within two minutes. Transfers can continue after closing the dialog. If you lose the result, the password cannot be recovered. Check **VPS copies** on that router and delete unwanted copies with the publisher password. Deleting the main link or changing its password leaves the independent copy active.

## Funnel

Under **My routers → target router → Ports and services → Funnel** choose an available HTTPS port and the application’s HTTP port bound to 127.0.0.1. Check the application’s own authentication. All pages become public without a Tailscale login. Allow public access, select **Review**, verify the address and confirm within 90 seconds.

The target needs official Tailscale with Funnel permission, MagicDNS and HTTPS. Headscale networks show the reason for unavailability. The panel can revoke only its own links on that router. Use the Tailscale client to manage rules created elsewhere.
