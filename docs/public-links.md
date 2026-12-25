# Public links to USB files

Use **Files → Public links** to share a single file with people outside the VPN. The file stays on the attached drive. The router and drive must be online. The panel does not change your DNS, certificates, router proxy, firewall or VPS. Configure HTTPS once per dedicated download domain. Never point a public application at the management port.

## KeenDNS or CrazeDNS

1. Register the router domain in the native web configurator. See [Keenetic](https://support.keenetic.com/starter/kn-1112/en/15884-remote-access-to-home-network-resources-with-dns.html) or [Netcraze](https://support.netcraze.ru/giga/nc-1012/ru/15884-remote-access-to-home-network-resources-with-dns.html).
2. Choose **KeenDNS / CrazeDNS**. Use **Use router domain** if available and verify the suggestion. The HTTPS domain contains only the host and optional external port, for example `files.router.example:8443`. Select the internal address that the native proxy uses for this router, typically `127.0.0.1` or the router's LAN address, and a free backend port such as 18100.
3. In the native web configurator create a dedicated HTTP web application for the router itself with that port and the matching subdomain, e.g. `files`. For downloads without a router login allow unrestricted access to **that application only**. Check HTTPS and its certificate. Do not expose the backend port on the WAN.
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
- The router supports 64 links on up to 8 endpoints and 8 concurrent downloads. VPS links pause outside their original profile or when the peer goes offline. To change the password, expiration or domain, revoke and recreate the link.
