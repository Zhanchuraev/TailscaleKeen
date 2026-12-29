# Network preference and LAN gateways

[Русский](routing-125.ru.md) · [Manual network priority](path-choice.md)

Upgrading retains the current settings. Latency selection and Linux gateway startup both require a separate action. A network preference cannot grant access to a subnet.

## Check the path to a service

1. Under **Network priority**, find a private subnet routed by both Tailscale and ZeroTier. Choose **LAN clients**. This option is available for clients already authorized under **Device access**. Select individual clients or an inheriting group.
2. Select the primary network. Enter a host IP inside the overlap. Leave the port blank for ping or enter the service TCP port, for example `443` for a web server. IPv6 requires a stable client address and confirmed MAC in the same LAN segment.
3. For failover select **Switch to the other network on failure**. To compare latency, also select **Prefer the faster network**.
4. Choose **Preview**. The panel checks the kernel route and measures response time. Failover requires a response over both paths. Make sure both routes lead to the intended device at that IP.
5. Choose **Try on router**, test your application from the selected client, then choose **Keep route** within 45 seconds. The panel restores the previous rule if you do not confirm. Choose **Cancel** for immediate rollback.
6. In the LAN clients table choose **Check path**. The panel shows the source IP, LAN segment, interface reported by `ip route get`, and destination. If the interface does not match the confirmed preference, the service check is skipped. Manual checks do not count toward automatic switching.

Checks originate on the router through the selected interface. ICMP reports ping time, falling back to the full command duration when ping omits the measurement. TCP reports connection setup time without sending application data. A successful handshake alone cannot verify server identity, HTTPS, login or access from the client. Marked packets retain the router's policy.

### When the path changes

- Only rules with failover enabled keep probing about every 30 seconds. Identical policies share checks. Up to eight distinct probe pairs are supported.
- In latency mode a network must win **three consecutive checks** by at least **15 ms and 20%**. Smaller differences keep the current path. For example, 60 ms versus 90 ms qualifies, while 20 ms versus 30 ms does not. Refresh the table to see timestamps and consecutive wins.
- After switching, latency alone cannot trigger another change for two minutes. Two consecutive failures can override this hold if the other path responds. If an interface disappears, a working alternative may be selected immediately. A switch requires a positive response on the alternative.
- Failure-only preferences retain their original return-to-primary behavior. Connections can break when switching. Keep independent access to the router.
- To disable latency selection, clear that switch and confirm. To remove an individual override, choose **Router default**. An inherited group rule may then apply.

## Different Exit Nodes on one LAN

Independent exits require a separate wired Linux computer. Read [Linux prerequisites and rollback](routes-105.md) first. Each gateway has a separate Tailscale or Headscale identity.

1. In **Network priority** open **Multiple Exit Nodes for LAN clients**. Enter the Linux interface, private /16–/29 IPv4 LAN, and router address for DNS. For Headscale, enter the HTTPS origin without a path or keys.
2. Choose **Add profile**. Pick clients from **Device access** or enter comma-separated addresses. Specify a free gateway outside DHCP, a primary exit and an optional fallback. Choose from online Exit Nodes visible to the panel or enter addresses manually. Verify that the new identity can use each exit.
3. Choose **Save to plan** and repeat for other groups. You can use 16 profiles with up to 32 clients per profile. Client and gateway addresses must be unique. Edit or remove individual rows or paste them into **Plan rows**.
4. Choose **Download JSON plan** and transfer the file to Linux. The browser builds the plan locally. The network stays unchanged until you configure Linux.
5. Build the helper from the matching release root on Linux. Run the local checks.

```sh
go build -mod=vendor -o exit-profiles ./cmd/exit-profiles
./exit-profiles check exit-profiles.json
./exit-profiles preflight exit-profiles.json
```

The `preflight` command checks tools, the interface, host address collisions, the TUN device and existing namespace paths. It sends no test traffic and creates no gateways. Verify multiple MAC support on the switch port, DHCP exclusions and Exit Node access separately.

For initial enrollment, run the command shown after download for each gateway in a separate terminal. This example starts one profile.

```sh
sudo ./exit-profiles run exit-profiles.json 192.168.10.240
```

Wait for `Ready`, then assign that gateway to the corresponding clients. Verify external IPv4 on each client. DNS and IPv6 retain their previous paths. Restore the original gateways or DHCP before stopping the processes with Ctrl+C. Registration state stays in `/var/lib/tsk-exits/`.
