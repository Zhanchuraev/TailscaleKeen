# Headscale management in TailscaleKeen 12

Upgrading the panel preserves existing servers, policies and credentials. Server controls require a separate deployment service. Policy and token features use the v0 controller API directly.

## Managed projects

1. On a dedicated Linux host, install this release of [tsk-deployer](release-115.md). Configure Docker Compose, a private `TSK_DEPLOY_DIRECTORY`, approved `plans.json`, a separate random `TSK_DEPLOY_PASSWORD` and protected access to `/tsk-deploy` limited to your routers. Use HTTPS for the service and panel. Standard Docker access gives host-level control.
2. Set `TSK_DEPLOY_MANAGE=1` in the service environment **before the first launch**. For automatic HTTPS, also configure Caddy as described below. Verify the new name, free local port, domain and address ranges with the host administrator.
3. In **Network administration → Prepare a Headscale server or SSH recorder → Independent Headscale network**, the owner checks the plan and starts the project. Investigate failed launches on the host. The helper keeps a `managed` receipt in the private project directory containing the complete container ID, Compose digest and Caddyfile path.
4. To return later, choose **Manage Headscale server**, enter the original plan, service origin and service password. Select **Check VPS**. This mode cannot create a new server. Choose start, stop or restart, confirm and check again. Container health may take a while to refresh. Disable the managed Caddy site before stopping. The volume, database and keys remain intact.
5. Disable managed mode or remove a plan from the allowlist and restart the helper to withdraw control. Both the server and any configured site remain active. Keep an independent access path.

The helper verifies the plan, Compose manifest, full ID, labels and current container state. Recreated and pre-existing containers are excluded. If the Caddyfile path changes, state drifts or startup fails, inspect the project on the host. Never copy a receipt between projects. Image upgrades, data removal and user migration are separate operations.

## HTTPS for new domains

Use a dedicated [Caddy](https://caddyserver.com/docs/automatic-https) with its local administration endpoint. Configure public DNS for the new domain and allow inbound TCP 80/443. Confirm the domain is unused. Public certificates disclose hostnames in transparency logs. Avoid enabling automation on a shared proxy with unsaved changes.

* Put `import tsk-sites/*.caddy` on its own top-level line in the active Caddyfile. Use LF endings. Create a private sibling directory `tsk-sites`. Give the worker write access and Caddy read access to mode 0600 files. Both processes can run under the same dedicated account with rootless Docker.
* Check the configuration and have Caddy load it at startup. The helper runs [caddy validate and caddy reload](https://caddyserver.com/docs/command-line) for the **entire** file with the caddyfile adapter. Set `TSK_DEPLOY_CADDY` to its absolute path and make sure `caddy` is in the service PATH. Keep that path unchanged.
* Check the running container and click **Enable HTTPS**. The worker adds only the planned domain and a reverse proxy to `127.0.0.1` on the approved port. The panel separately checks HTTPS without credentials via `/ready` on beta or `/health` on stable. Repeat after issuance. HTTP 200 confirms endpoint availability. Sign in separately to verify API access.
* **Disable Caddy site** removes that site only. On a reload failure, the worker attempts to restore the prior file and reload. A remaining `.pending` file blocks further changes. Compare the active site, filesystem and Caddy status manually before recovery. Never free a port while its proxy is active.

## Access conditions

Under **Access rules → Grants**, open **Router conditions** and select up to 64 tags such as `tag:west`. Any listed tag can match [via](https://headscale.net/stable/ref/routes/). An empty field removes the condition. Other grants are additive. Choose TCP, UDP or SCTP ports, save to the draft, validate it on the controller and confirm separately. Verify server support for the fields and keep a backup access path before applying.

## API token rotation

As the owner, save your token in a trusted browser and open **Headscale maintenance → API token rotation**. Issue a different token on the same controller. Enter it and the local date and time. Select **Verify and schedule**. The panel checks read access to devices and users. The browser profile stores a sealed replacement.

On the first sign-in or list refresh after that time the panel checks the new token again. On failure it keeps the previous profile and retries on another sign-in or refresh. Cancel through the same dialog. Rotation waits while the browser is closed. Forgetting the profile removes its pending replacement.

Read access does not prove write permissions. Migrate scheduled tasks and other browsers separately before revoking the old token on the controller. Server keys are never revoked automatically.
