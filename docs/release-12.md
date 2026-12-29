# TailscaleKeen 12.0.0

[Русский](release-12.ru.md) · [Inventory in Russian](features.ru.md) · [Installation](../README.md)

Update both endpoints and any separate controller. Existing grants and tasks stay in place. New permissions, background tasks and external helpers are opt-in. The router package does not install Linux services on other hosts.

| Task | Where to start | Limits |
|---|---|---|
| [Resume a folder](transfers-12.md) | Files → File manager → From another router | Enable saved progress. Recovery may require twice the folder size. |
| [Compare two folders](transfers-12.md) | Preview a two-way sync plan | Files that cannot be compared in 20 seconds are marked unverified. |
| [Copy several files](transfers-12.md) | My routers → Files → File manager | Pick 2–8 files. Up to two streams run at once. Queues shows this controller's latest task per receiver. |
| [Compare disconnects](diagnostics-12.md) | Network map → Disconnects and path changes | Observers must grant access. Enable a rolling 24-hour archive in Network health → History. |
| [Operate a separate network](headscale-12.md) | Management → Headscale | New managed projects require a separate tsk-deployer, Docker, DNS and Caddy. Token rotation is checked on sign-in or refresh after the chosen time. |

Direct USB peer transfers allow up to 1 TiB and 512 entries per folder. Each attempt can run for up to 24 hours. Limits for Taildrop, browser uploads and cloud copies are separate.

## Cloud

1. As the owner, open **Files → Public links → VPS copies → Service**. Enter the HTTPS origin without a path and the publisher password. Verify version 12.0 and storage use. Use a trusted panel connection. The publisher password controls the entire vault.
2. Create an [independent copy](cloud-115.md). **All copies** supports search by name or server and sorting by expiry. Create a shared catalog for recipients of multiple folders. Search folders at the catalog level or paths inside a folder. Search and sorting run locally in the browser.
3. Open **Copies → Cloud** on an automatically updated folder. Choose 15 or 30 minutes or 1, 6, 12 or 24 hours. The interval starts on save and after completion. One folder runs at a time. Changes to the source publication may stop sync.
4. Choose **Load settings**. Add up to 16 logins per link using ASCII letters, numbers, dots, hyphens and underscores. Save the generated password immediately. Set or change a lifetime download allowance in MiB or revoke a login. The service reserves the response size up front even if interrupted. Access through the primary `file` login or other links stays independent.
5. Turn on **Keep previous version** before syncing a folder. Restoring verifies the ZIP with SHA-256, makes previous content visible to recipients and catalogs again and stops sync on request. You can swap back while the previous ZIP exists. Standalone files without updates have no version history.
6. **Move to trash** interrupts downloads and stops sync for up to seven days or until expiry, whichever comes first. Restoring returns the old credentials and catalog access. Sync stays off. **Delete VPS copy** permanently removes the copy without using trash. If a reply is lost, reload settings before retrying.

## Service setup

Build `go build -trimpath -o tsk-replica ./cmd/tsk-replica` for the VPS. Follow the [base setup](cloud-115.md) for wire protocol 2. The listener binds to `127.0.0.1:18198`. Forward only `/tsk-publish/` and `/tsk-download/` over HTTPS, preserve Authorization and Range, disable caching, URL logs and request buffering. For nginx set [proxy_intercept_errors off](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_intercept_errors) on both locations to preserve authentication challenges.

Set `TSK_QUOTA_BYTES` to a byte count such as `1073741824`. Unset means no aggregate service cap. A single copy can contain up to 64 GiB and 4096 entries. Include active, previous, trashed and temporary data for rebuilding a ZIP. Leave room for filesystem allocation and metadata. The vault provides no disk encryption. Keep the directory private and never serve it directly.

## Recovery

Back up the vault and configuration privately before upgrading. Compare counts and bytes, test authentication, range requests and revocation on a temporary link. Check peer grants, routes and Entware services. Disable external publishing before a service downgrade. Previous versions do not recognize trash, additional accounts or previous generations. Restore compatible backups before starting an older binary.
