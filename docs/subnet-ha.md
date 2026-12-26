# Subnet failover

[Русский](subnet-ha.ru.md) · [Guide](../README.md)

Open **Network health → Subnet failover** on the receiving router. For example, monitor two routers serving the same office LAN from home.

1. Advertise the exact same prefix and mask from two routers with access to the same network at the same site. Two unrelated sites with identical addressing are unsafe to combine.
2. Approve both announcements, verify access rules and enable route acceptance on the receiver. Route and policy changes are separate operations.
3. Choose **Add pair**, select the prefix and assign the expected primary and standby routers. The controller elects the active router. The roles determine how changes are reported. A hidden advertisement stays unconfirmed even if its router is online.
4. Optionally select an ICMP-enabled private IPv4 host behind the routers. Click **Test** for one check or enable a probe per minute. Private IPv6 prefixes support passive monitoring. The probe follows the current tunnel route. It cannot test a hidden standby path before failover.
5. Review the elected route, installation via the tunnel in table 52 and overlapping prefixes. Probes pause for ambiguous paths. A change of owner during a test invalidates the result.

**Events** records observed changes and flags operation on standby. Two consecutive samples are required to flag an outage. ICMP filtering can cause missed replies even when applications work. A missed probe does not force failover. Short changes between minute samples may go unseen. Events and results live in memory. Up to 16 pairs are saved per network. Removing a pair leaves route announcements and access rules intact.

[Headscale election](https://headscale.net/stable/ref/routes/#high-availability) · [Tailscale overlapping routes](https://tailscale.com/docs/reference/troubleshooting/network-configuration/overlapping-subnet-route-failover)
