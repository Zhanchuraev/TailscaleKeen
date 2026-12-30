# Optional Headscale session history

TailscaleKeen 14 can correlate a router's observations with session changes logged by a paired Headscale server. This collector is separate from the four router release assets. No Headscale admin token, server restart, WAN listener or access to the Headscale database is required.

## Requirements

Use a systemd Linux VPS with the `headscale.service` journal, a Tailscale interface named `tailscale0` and one reader router in the same tailnet. The examples below use the text events emitted by Headscale 0.30.0-beta.1 with the numeric node ID in `node.id`. Other versions, service names, log levels or structured logging formats may give no matches. Check an export before enabling. Use the actual node IDs, addresses and ControlURL from this network. Permit the reader to reach the collector via TCP 18139 inside Tailscale only.

## Build and check

From the repository root build on the VPS or for its Linux architecture using the Go version in `scripts/go-version`. The router runs a different executable.

```sh
go test -mod=vendor ./cmd/tsk-events
go build -mod=vendor -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o tsk-events ./cmd/tsk-events
journalctl -u headscale.service --quiet --no-pager --since=-24h -o json --output-fields=MESSAGE,_SYSTEMD_UNIT | ./tsk-events export
```

The export reads chronological journal JSON, strips original messages, and emits at most 1,024 session events from the past day. The timer reads newest entries first. Raw logs remain on the VPS. Treat even the reduced output as private.

## Pair one router

1. On the router create `/opt/var/lib/tsk-events` with mode 0700, owned by root. Save `reader.json` with mode 0600. Use the following fields. Generate a fresh random 32-byte value encoded as 64 lower-case hex characters. Use a private file transfer and avoid console history. This is a separate pairing secret, never a Headscale credential.

```json
{"control":"https://controller.example.org","source":"2","peer":"1","address":"100.64.10.1","secret":"REPLACE_WITH_64_RANDOM_HEX_CHARACTERS"}
```

`source` is the router's Tailscale stable ID. `peer` and `address` belong to the controller's Tailscale node. `control` must match the router's active ControlURL exactly. Compute the checksum on the router with `jq -j .secret /opt/var/lib/tsk-events/reader.json | sha256sum`. Transfer only the checksum to the server.

2. Use a clean installation path. Check for an existing installation, socket or occupied port first. On the VPS as root, from the repository root, set `SERVER` to the VPS Tailscale IPv4 and `READER` to the router Tailscale IPv4. Set `SUM` to the checksum alone.

```sh
set -eu
umask 077
: "${SERVER:?}" "${READER:?}" "${SUM:?}"
test ! -e /etc/tsk-events
test ! -e /usr/local/libexec/tsk-events
for unit in /etc/systemd/system/tsk-events*; do test ! -e "$unit" && test ! -L "$unit"; done
install -d -m 700 /etc/tsk-events
printf 'READER=%s\nREADER_SHA256=%s\n' "$READER" "$SUM" > /etc/tsk-events/reader
install -D -m 755 tsk-events /usr/local/libexec/tsk-events
d=cmd/tsk-events/systemd
install -m 644 "$d"/*.service "$d"/*.timer /etc/systemd/system/
sed -e "s/@SERVER@/$SERVER/g" -e "s/@READER@/$READER/g" "$d/tsk-events.socket.in" >/etc/systemd/system/tsk-events.socket
chmod 644 /etc/systemd/system/tsk-events.socket
systemd-analyze verify /etc/systemd/system/tsk-events*.service /etc/systemd/system/tsk-events.socket /etc/systemd/system/tsk-events-collect.timer
systemctl daemon-reload
systemctl start tsk-events-collect.service
systemctl enable --now tsk-events-collect.timer tsk-events.socket
```

3. Check `systemctl status tsk-events-collect.timer tsk-events.socket`. Check that `ss -lnt 'sport = :18139'` shows only the VPS Tailscale address, bound to tailscale0. A request without the pairing key from the paired IP should return 403. Do not forward the socket or expose it via a reverse proxy. Connections use the encrypted Tailscale tunnel and a separate reader credential. The panel binds to the tunnel and verifies the peer identity with the local Tailscale service. It never follows redirects.
4. Sign in as owner, open **Network map**, and compare disconnections with the VPS option selected. Only events for known nodes from the same current profile are included. The comparison uses a two-minute window. A session ending is not proof of logout or a WAN failure. Controller records older than the local cache freshness threshold are rejected. The panel does not store or relay the imported journal.

## Upgrade an existing collector

The original `GET /v1/sessions` remains available. Version 14.6 adds `GET /v1/sessions/7d` and `GET /v1/sessions/30d` with the same reader and credentials. Both use a shared window of up to 4096 records per VPS. The one-day endpoint retains the previous 1024 limit. Recent records are filtered in memory. The first run reads up to 8192 matching journal lines from the past 30 days, then the timer refreshes the last day and keeps earlier records in `/run/tsk-events/month.json`. Restarting the VPS rebuilds the window from the available journal. No disk archive or journal retention changes are needed.

Compile the verified release as above. With the new binary in your current directory, run the following as root on the VPS. Preserve a copy of the old binary for rollback. Do not rerun initial pairing.

```sh
set -eu
binary=/usr/local/libexec/tsk-events
test -x "$binary"
test ! -e "$binary.before-146"
cp -p "$binary" "$binary.before-146"
install -m 0755 ./tsk-events "$binary.next"
mv "$binary.next" "$binary"
systemctl start tsk-events-collect.service
systemctl try-restart tsk-events.service
systemctl is-active tsk-events.socket tsk-events-collect.timer
```

Verify the three periods from the paired owner account. A fresh snapshot can still be incomplete after journal rotation. To roll back, restore the previous executable via the same atomic replacement, rerun the collection service and restart the active reader. The original socket, systemd timer and reader credentials are unchanged.

## Stop or revoke

Disable `tsk-events.socket` and `tsk-events-collect.timer` with `systemctl disable --now`, stop `tsk-events.service` and `tsk-events-collect.service`, and remove the paired reader file from the router. No restart of Headscale is needed. To rotate the pairing credentials, replace both files and restart the reader service. To change the reader IP, regenerate the socket as well. A server log or panel backup is not a substitute for the original pairing secret.
