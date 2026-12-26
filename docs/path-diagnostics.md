# Path diagnostics

[Panel setup](../README.md) · [Русский](path-diagnostics.ru.md)

Open **Network health → Path diagnostics**. Select a device and choose **Check path**. The tab sends no probes until you request a check. Checks take up to 32 seconds. Cancel to stop a run. Profile changes discard previous results. No MTU, DNS or access rules are changed.

## Tailscale peer

Choose an online node with a Tailscale IPv4 address. Results cover the path from this router to that peer. A device on the far LAN may take a different path.

- Compare the active path before and after the test. A connection can switch from DERP to direct while traffic flows. An idle path may be unknown.
- TSMP checks connectivity between Tailscale clients. If TSMP succeeds but ICMP is silent, check device and network permissions for ICMP.
- The panel sends eight 64-byte IPv4 echo requests with an 850 ms reply timeout. Each unanswered probe accounts for 12.5% of a complete run. Variation is the mean absolute difference between consecutive received latencies. Repeat the check or inspect History to assess longer periods.
- When a small echo succeeds the panel tries the tunnel MTU, capped at 9,000 bytes, with IPv4 DF set. Smaller sizes are tested as needed. Up to 14 sizes are attempted, with one retry for silence, at most 28 extra packets. The largest acknowledged size includes the IPv4 header. It describes the inner tunnel path. Loss and filtering can lower the estimate. This check cannot report individual segment MTUs or the provider's outer MTU.
- The raw socket is bound to the tunnel interface and its address. If permissions, raw ICMP or DF support are missing, the test reports that limitation without a WAN fallback.
- Latency of at least 150 ms, variation of at least 30 ms, missing replies, relays and router CPU load of at least 85% trigger suggestions. These thresholds are diagnostic hints. CPU is a share of all cores during the run. For actual throughput, run the separate test in **My routers → Speed**.

## DNS and AdGuard Home

Choose **Check DNS** to query the router's local UDP resolver at `127.0.0.1:53`. It may forward queries upstream. Only three fixed A queries are sent.

1. `example.org` checks ordinary DNS resolution.
2. `doubleclick.net` tests an advertising domain. A null address, refusal or NXDOMAIN may be caused by an upstream service. Public answers may reflect an exception.
3. For an explicit confirmation, optionally add the following temporary [DNS rewrite rule](https://adguard-dns.io/kb/general/dns-filtering-syntax/) **only to your AdGuard Home instance**.

```text
||tsk-probe.test^$dnsrewrite=NOERROR;A;192.0.2.123
```

Run the check and remove the rule. A reply of `192.0.2.123` for `tsk-probe.test` demonstrates that the rewrite was applied on this path if no other resolver has it. Allow for caching. If AdGuard Home uses another port, local DNS must forward these queries to it. LAN devices using another resolver, DoH or MagicDNS can take a different path. Manual test results stay out of exported monitor reports.

[Tailscale connectivity checks](https://tailscale.com/docs/reference/troubleshooting/network-configuration/tcp-connection-two-devices) · [Linux IPv4 path MTU handling](https://man7.org/linux/man-pages/man7/raw.7.html)
