# TailscaleKeen 9.0.0

[Русский](center-9.ru.md) · [Guide](../README.md)

Use the gear menu to switch between **Essentials** and **Expert**. Search can reveal sections hidden by Essentials. The choice is local to this user and browser and does not change permissions. Mobile shortcuts open Overview, Clients, Files and Routers.

## My routers → Control center

Only the owner can open this section. New jobs and permissions start disabled.

1. On the source router, open **Settings baseline**. Choose up to 16 targets that allow remote administration. Select DNS acceptance, route acceptance, SNAT or stateful filtering. This operation leaves lists, policies and exit node selection alone.
2. Save with automatic correction off. Use **Compare only** to review differences. A check runs every 15 minutes. Use one source per setting and avoid circular jobs.
3. Before enabling automatic changes, verify independent access to each router. Targets run sequentially with a 120-second trial on the receiving panel. Confirmation requires two successful management checks and matching values. Check actual LAN connectivity separately.
4. An uncertain reply pauses writes for that node. Wait for the trial to finish, inspect the target and compare again. Matching values clear the pause. To retry unresolved differences after review, save the task again. Turn automatic correction off to keep monitoring only.

**Alerts** retains up to 1,024 events from the past 30 days when enabled under Settings baseline. The archive stores time, source ID, event type and recovery flag. Disabling recording clears this history.

**Public links** lists local publications and routers granting both file and publishing permissions. Manage upload requests on the hosting router.

**Entware** checks the local package index. Refresh it explicitly to contact the configured feeds. Review versions before updating an eligible utility such as htop or tree. Dependencies may change and there is no automatic package rollback. System and network packages are read-only here. For remote use the target owner must separately grant **Entware utility updates** to an administrative node. This trusts the entire node.

## Independent VPS file copies

A snapshot on your server remains available when the router or USB disk is offline. **Revoking or replacing the original does not change its copies**. Each has its own URL, password and expiry. See [regular VPS links](public-links.md) for forwarding without server storage.

### Prepare a server

From the matching source tree on Linux run `go build -mod=vendor -trimpath -o tsk-replica ./cmd/tsk-replica`. Run one instance as a dedicated unprivileged user. Provide a private environment with `TSK_DIRECTORY` set to an absolute, empty, dedicated directory with mode 0700. Set `TSK_PUBLISH_PASSWORD` to a random 32–128 byte secret. Set a filesystem quota and protect the disk. The service stores file contents without additional encryption.

The service listens on 127.0.0.1 port 18198. Configure a dedicated public HTTPS host on port 443 or 8443 with a valid certificate. Place this example inside the nginx server block. Disable logging of request paths and authentication headers at all proxy layers, close other paths and restrict the publishing endpoint to the sending address where possible.

```nginx
location ~ "^/tsk-(publish|download)/[0-9a-f]{48}$" {
    access_log off;
    client_max_body_size 8g;
    proxy_http_version 1.1;
    proxy_set_header Host $http_host;
    proxy_set_header Authorization $http_authorization;
    proxy_set_header Cookie "";
    proxy_request_buffering off;
    proxy_buffering off;
    proxy_cache off;
    proxy_send_timeout 30m;
    proxy_read_timeout 30m;
    proxy_pass http://127.0.0.1:18198;
}
```

### Publish and revoke

1. Use a protected connection to the panel as owner. Open **Files → Public links → VPS copy**. Choose a nonempty single file up to 8 GiB with no additional recipients, quotas, pauses, expiry or speed caps.
2. Supply the origin such as `https://files.example.org`, the publisher password and a lifetime of 1–30 days. Check the address, confirm and keep the window open. The router checks the digest and tests access.
3. Save the download credentials now. The username is `file` and the new password is displayed once. Keep the publisher password private.
4. Use **Offline VPS copies** below the list and the publisher password to remove a snapshot. Check this list first after a failed transfer. The router tracks up to 64 receipts. Downloads stop at expiry. Hourly cleanup removes expired files.

## Related guides

- [Public access, resuming transfers and page settings](public-links.md)
- [USB exchange](usb-transfer.md)
- [Source selection and IPv6](routing-82.md)
- [Conflict detection and subnet groups](route-sync.md)
- [Managing Headscale and Tailscale](admin-cloud.md)
