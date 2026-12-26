# Public links to USB files

Use **Files → Public links** to share a single file with people outside the VPN. The file stays on the attached drive. The router and drive must be online. Configure HTTPS once per dedicated download domain. Never point a public application at the management port.

### If you see the router login

1. Select **Change domain** and check the suggested `files` subdomain and HTTPS port, for example `files.router.example:8443`. This updates the address of every link on that endpoint and preserves the tokens, counters, passwords and expiration times. The old address does not redirect. Revoke a link if its token has leaked.
2. For the registered router name, a loopback listener on `127.0.0.1` and a port from 18100 to 18399, **Set up on router** can add a persistent web application. Review every file at this address before confirming public access without router login. Resolve any pending changes in the native configurator first. If unavailable, use manual setup below.
3. Use **Check link**. This sends a one-time HTTPS challenge without the file token or password and leaves the download count unchanged. When the router resolves its own domain to a non-public address or cannot connect, the panel can check its configured `files` application locally with TLS certificate verification. A local result confirms only the router-side configuration. Copy the new link and test it from a phone without Wi-Fi or VPN.
4. After revoking all links, remove the unused application under **Domain name** before reusing its port for another service.

## Check from the internet

**Check from router** tests the router's own path. **Check from the internet** requires an independent Linux VPS on your tailnet, with direct WAN egress. Choose a different VPS if this one already proxies the download.

After confirming that the USB file is present, the router sends only the domain with its port and a one-time challenge over Tailscale. The VPS checks public IPv4 DNS and HTTPS, verifies the certificate and reads a byte range of a synthetic response at `/d/check/<challenge>`. The panel verifies the 43 returned bytes. No file token, password or file contents are sent, and the download counter stays unchanged. Test large transfers and the recipient's password separately.

### Operator setup

1. From this release's source tree run `CGO_ENABLED=0 go build -mod=vendor -trimpath -o tsk-link-probe ./cmd/tsk-link-probe` on a Linux VPS with systemd. Install the executable at `/usr/local/lib/tsk-link-probe/tsk-link-probe` with mode 0755 and the [unit](../cmd/tsk-link-probe/tsk-link-probe.service) at `/etc/systemd/system/tsk-link-probe.service`.
2. Create root-only `/etc/tsk-link-probe/config.json` (0600). Replace the example overlay IPs of the VPS and router, interface names and exact allowed domains. Omit the port for HTTPS 443. Review the allowlist when devices change.

```json
{"listen":"100.80.0.2:19843","tunnel":"tailscale0","wan":"eth0","clients":{"100.80.0.3":["files.router.example:8443"]}}
```

3. Run `systemctl daemon-reload` and `systemctl enable --now tsk-link-probe`. Restart the service after configuration changes. Allow TCP 19843 only from trusted peers inside Tailscale. Keep this port off the WAN.
4. On the router create `/opt/etc/tailscale-panel/link-probe.json` (0600). Copy ControlURL from `tailscale debug prefs`, and the router and VPS IDs and the VPS tailnet IPv4 address from `tailscale status --json`.

```json
{"control":"https://controller.example","self":"router-id","peer":"probe-id","ip":"100.80.0.2"}
```

5. Refresh the list with the peer online. Allow five seconds between checks. If denied, verify the profile, exact allowed domain, port and peer address. If range verification fails, check the proxy path, Range header and 206 response.

Remove the router binding to disable the feature. Run `systemctl disable --now tsk-link-probe` on the VPS when no clients need it. Existing links remain active.

## KeenDNS or CrazeDNS

The panel shows the current IPv4 access mode. **Direct** requires a public IPv4 address and a reachable HTTPS port. **Cloud** works behind carrier NAT without a public IP. The router serves the file from USB through the relay. Automatic mode may switch between these paths.

The cloud relay supports external HTTPS ports `443`, `5083`, `5443`, `8083`, `8443` and `65083`. Use the router's configured HTTPS port. The panel warns about unsupported ports and preserves existing links and management settings. You can also use the VPS option. Keep the internal listener port out of the public URL.

1. Register the router domain in the native web configurator. See [Keenetic](https://support.keenetic.com/starter/kn-1112/en/15884-remote-access-to-home-network-resources-with-dns.html) or [Netcraze](https://support.netcraze.ru/giga/nc-1012/ru/15884-remote-access-to-home-network-resources-with-dns.html).
2. Choose **KeenDNS / CrazeDNS**. Use **Use router domain** if available and verify the suggestion. The HTTPS domain contains only the host and optional external port, for example `files.router.example:8443`. Select the internal address that the native proxy uses for this router, typically `127.0.0.1` or the router's LAN address, and a free backend port such as 18100.
3. After publishing, select **Set up on router** once. Skip this step if configured. For manual setup, create a dedicated HTTP web application on the router itself with that port and the matching subdomain, e.g. `files`. For downloads without a router login allow unrestricted access to **that application only**. Check the HTTPS redirect and certificate. Keep the backend port off the WAN.
4. Cloud speeds depend on the upstream and relay. Use the VPS option if the firmware does not support local applications, cannot reach the local service or cannot relay the Authorization header for protected links.

## VPS on the same Tailscale or Headscale network

Configure DNS and HTTPS for a dedicated download domain. Allow the chosen VPS to reach the router over Tailscale on the selected TCP port. Select **VPS**, choose the peer, enter the domain and select the backend port. In the dedicated HTTPS nginx server block use the router's Tailscale address and port shown by the panel in place of the sample address.

```nginx
location ^~ /d/ {
    access_log off;
    limit_except GET { deny all; }
    proxy_pass http://100.100.10.1:18100;
    proxy_set_header Host $http_host;
    proxy_set_header Authorization $http_authorization;
    proxy_set_header Cookie "";
    proxy_cache off;
    proxy_buffering off;
    proxy_read_timeout 90s;
}
location / { return 404; }
```

Use `nginx -t` before applying. Keep URLs out of error logs and intermediaries, and disable caching. See [nginx proxy documentation](https://nginx.org/en/docs/http/ngx_http_proxy_module.html).

## Share, replace or revoke

- Multiple links can share one endpoint. Select its existing address for additional files. Use a separate directory outside private shares. On the Entware drive use `/opt/share/tsk-public`.
- Each URL has the form `https://files.example.org/d/<random-token>`. Anyone with the URL can download an unprotected file. For optional HTTP Basic authentication use the username `file` and send the password separately. Expiration uses local browser time.
- Confirm, copy the link and verify a download from a cellular network with VPN disabled. The status shows local readiness only. The counter tracks complete GET 200 responses sent by the router, excluding HEAD and partial responses. The latest counts may be lost on power failure.
- Replacing the file preserves the URL, password, expiry and count. Re-select a file after its size or modification time changes. Revocation does not erase previously downloaded copies. Remove unused upstream mappings before reusing a backend port.
- The router supports 64 links on up to 8 endpoints and 8 concurrent downloads. VPS links pause outside their original profile or when the peer goes offline. To change the password or expiration, revoke and recreate the link.
