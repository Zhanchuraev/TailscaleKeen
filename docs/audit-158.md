# Release 1.58.0 verification

[Русский](audit-158.ru.md)

The integration test runs Headscale 0.30.0-beta.1, a private DERP, four Tailscale 1.106.6 clients and a fifth network namespace behind two routers. It generates short-lived test keys. It has no connection to the production network.

- Block direct UDP between two clients. Start Peer Relay through the panel, confirm a peer-relay reply, send iperf3 traffic, check session counters and stop the relay.
- Block the primary exit from reaching a synthetic HTTP endpoint. After three failed checks, verify the source address through the backup exit. Fail the trial exit as well and verify rollback. The test shortens scheduling delays. TSMP, HTTP, client settings and forwarding use actual packets and daemons.
- Take the active subnet router down. Check that Headscale elects the other one, the panel recognizes it and a host on the shared LAN answers through the new route. Election time varies.

An offline Exit Node summary can lag the peer record. The panel only tolerates this discrepancy for the same selected ID and a unique matching IPv4 host prefix. Internet checks still determine trial success.

The audit covers the project's Go packages, 34 browser scripts, session cancellation, saved credentials, upgrades, post-health migration failure and failed recovery. Canceling a request cannot undo a change already applied by a controller. Tests cover overlaps, mark masks, chain order and preserving adjacent rules. These fixtures do not certify every version or configuration of XKeen, ZeroTier, HydraRoute or NeoFit.

Three runs of 256 HTTP handler requests with populated monitoring history returned 576 successes and 192 expected denials. Worker counts returned to baseline. This short in-process test does not measure internet bandwidth or exclude long-term leaks.

## Reproduce

Use a disposable Linux host with root for the network test. It needs TUN, iproute2, iptables, unshare, OpenSSL, curl, jq, iperf3, Python 3 with PyYAML and both daemons installed with default directories. The script starts in private network, PID and mount namespaces and verifies that the only link is lo. These packages are not panel dependencies.

```sh
go test -mod=vendor -run '^Test(Audit|Coexist|MonitorIPv6|AdminSession|ExitStale)' -v .
go test -mod=vendor -tags headscale_lab -c -o net.test .
sudo bash tests/headscale-lab.sh --isolated
```

Run from a clean checkout. Look for `ISOLATED_OK`. Never run the lab on a production router.
