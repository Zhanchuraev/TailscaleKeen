# TailscaleKeen 11.5.0

[Русский](release-115.ru.md) · [Installation](../README.md)

The five stages ship together. Panel updates retain current settings. The optional Linux programs require separate installation. The update grants no permissions and starts no jobs, gateways or deployments.

## 11.1. USB transfers

In **My routers → Files** drag a folder onto a second router or use **Copy to USB**. Choose the destination disk and folder. Direct USB copies allow 64 GiB and 512 objects. Taildrop keeps its 2 GiB limit. For automatic recovery use the receiving file manager and opt in before starting a file or prebuilt archive pull. Restart interrupted folder copies manually.

[Permissions and copying](copy-112.md) · [Queue and resume](queue-112.md)

## 11.2. Independent copies

Use the VPS copy dialog under **Files → Public links** to check service version and usage, change or remove expiry, refresh a synchronized copy and combine 2–16 folders from one server under a separate password. Removing a catalog keeps the originals. Revoking a VPS folder also removes access through its catalogs.

Back up the service binary and data directory. Build `go build -mod=vendor -trimpath -o tsk-replica ./cmd/tsk-replica` on Linux from this tag. Retain the [previous directory and password](center-9.md). Preserve the URI, query, Basic Auth, If-Match, Range and X-Replica-* headers. Allow GET, HEAD, PUT, POST and DELETE on /tsk-publish/. Raise `client_max_body_size` to `64g` on this upload location. Disable proxy buffering and allow time for streaming and assembly. The panel operation deadline is 24 hours.

New synced folders start with a full ZIP. Subsequent refreshes use file metadata to identify unchanged entries and reuse them on the VPS. Reserve disk space for the previous generation, delta and complete new archive. Final ZIP size including metadata must fit in 64 GiB and 4096 entries. Older services accept expiring full copies up to 8 GiB. Before reverting, disable new jobs and preserve or revoke new catalogs and indefinite copies. Restore the matching data directory with the previous program.

[Copy controls and revocation](cloud-115.md)

## 11.3. Group gateways

Open **Network priority → Multiple Exit Nodes for LAN clients**. Each of up to 16 profiles accepts up to 32 comma-separated clients, a free gateway address outside DHCP, a primary exit and an optional fallback.

```text
192.168.10.20,192.168.10.25 192.168.10.240 100.64.0.2 100.64.0.3
192.168.10.21 192.168.10.241 100.64.0.3
```

Read [separate wired Linux host requirements and rollback](routes-105.md) first. Network namespaces, macvlan and TUN are required. Keep independent access to the clients. Run on the Linux host

```sh
go build -mod=vendor -o exit-profiles ./cmd/exit-profiles
./exit-profiles check exit-profiles.json
sudo ./exit-profiles run-all exit-profiles.json
```

For initial enrollment use `run exit-profiles.json GATEWAY_IP` individually. Each gateway has its own Tailscale identity. Set client IPv4 gateways only after Ready. Each group checks its current exit and the route through tsk0 for every client. Forwarding is blocked on a failed check. Three successive failures of a previously working path trigger a fallback attempt. A healthy backup stays selected until it fails or the helper restarts. A failed profile does not terminate the others. Route checks do not prove website reachability. Existing connections may break. IPv6 and DNS keep their previous paths. Restore client gateways before stopping the helper.

## 11.4. Headscale

[Access editor and scheduled checks](admin-114.md) · [Moving devices between networks](migration-115.md)

The owner can still export Compose locally. To start a new isolated project from the panel, first allow the exact plan on a dedicated Linux VPS.

1. Choose a separate domain, unused loopback port and non-overlapping subnet slot in the Headscale server wizard. Review Compose. Expand **Start on VPS** and download the plan entry.
2. Install Docker Compose 2.23.1 or later. Prefer a dedicated account with rootless Docker where practical. Standard Docker access gives host-level control. Build `go build -mod=vendor -trimpath -o tsk-deployer ./cmd/tsk-deployer`.
3. Set `TSK_DEPLOY_DIRECTORY` to an absolute private directory with mode 0700. Place `plans.json` there. Merge up to 32 approved records into one array with distinct domains, slots and ports. Provide a separate random 32–128 character `TSK_DEPLOY_PASSWORD` through the protected service environment. Never reuse the Headscale key. Start the helper. It reads the list at startup.
4. Reverse proxy only POST /tsk-deploy from trusted router addresses to 127.0.0.1:18199 over an HTTPS origin on port 443 or 8443. Preserve Authorization and Content-Type, disable caching and redirects, and allow more than four minutes. Use a protected panel connection.
5. Enter the HTTPS origin without a path. Check the VPS and confirm deployment. The helper uses its own pinned template, refuses occupied projects and checks container health. Inspect Docker and the project directory after any failure before retrying.
6. Connect the new HTTPS hostname to the chosen local port and verify /health. Set up users and policies before enrollment. Use API v0 for panel management. Remove the entry and restart the helper to revoke launch permission. To stop the new network, run `docker compose stop headscale` in its own project directory. Keep the volume and keys.

## 11.5. Network diagnostics

Use **Network map** to correlate outages and Direct, DERP or Peer Relay changes over 24 hours. History is kept in memory and resets on restart. Correlations are diagnostic clues. Group preferences select Tailscale or ZeroTier for permitted overlapping IPv6 ULA routes. ISP and client address selection remain unchanged.

[Path history](topology-115.md) · [Route priority](path-choice.md)
