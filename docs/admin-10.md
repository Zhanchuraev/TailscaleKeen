# Network administration in TailscaleKeen 10

[Русский](admin-10.ru.md) · [Server profiles and policy](admin-cloud.md)

As panel owner, open **Network administration → Tailscale → Access and security**. Select a view and press **Check**. Availability depends on your plan and [API permissions](https://tailscale.com/api). The panel requests confirmation and reads the selected resource again before a change. These endpoints can still receive concurrent changes between the read and write. Press **Check** to verify the result. If the connection drops, verify the upstream state before retrying.

## Members, keys and devices

- **Users** lets you approve, suspend and restore membership and change roles. Ownership transfer is unavailable. Consider the effect on all devices that belong to the user and retain a backup administrator login.
- **Tailnet invitations** sends an email through Tailscale with the `member` role. For access to a single machine, use **Share one device** with a personal API token. Device invitations are single-use, with exit node access disabled. You can cancel pending single-use invitations. Revoke accepted shares in the [Tailscale console](https://console.tailscale.com/admin/machines).
- **Key expiry and replacement** lists keys visible to your credential and counts those expiring within seven days. Create a single-use auth key for 1–90 days, optionally for an ephemeral device. **Replace** issues a fresh enrollment key without tags or preapproval. Copy it at issuance. Verify enrollment before revoking the previous key separately. Revocation prevents new registrations and leaves enrolled machines connected. The form does not replace administrative tokens or OAuth clients.
- **Device posture** compares a reported [attribute](https://tailscale.com/docs/features/device-posture) to a text value and checks its expiry locally. Define access conditions separately in the validated HuJSON editor. A match does not grant access.
- **Tailnet Lock** checks the local router client, whose network can differ from the API token’s tailnet. The router must be connected to official Tailscale. Only trusted signers can sign a filtered peer. Verify its public `nodekey:…` and `tlpub:…` with `tailscale lock status` on the joining device through a separate trusted channel. After confirmation check status and connectivity on both devices. Follow [Tailscale documentation](https://tailscale.com/docs/features/tailnet-lock) for initialization, trust changes, disabling and recovery.

## Log streaming

Open **Log streaming** or **Logs and webhooks → Log streaming → Configure stream**. Configuration audit and network flow streams are independent. Supported destinations include Elastic, Splunk, Panther, Cribl, CrowdStrike, Datadog and Axiom over HTTPS on ports 443 or 8443. Manage S3 in the provider console.

Enter the destination URL without a query string, a separate destination token, optional username, compression and interval. This fully replaces the selected stream configuration. Keep a private copy of the previous settings first. The panel only returns the hostname and non-secret settings. A 404 can also indicate insufficient permissions or plan limits. Check delivery at the receiver and verify the activity and error counters under **Logs and webhooks**. **Stop streaming** deletes the selected configuration. Existing records remain at the receiver.

## Headscale approval cleanup

In **Headscale maintenance → Approval cleanup**, optionally include public IPv6 /128 hosts. Existing jobs keep their original scope. The router monitors one node hourly for seven days. It excludes overlapping routes, default routes, private addresses, larger subnets and auto-approved destinations. Re-advertisement, changes to the plan or missed checks cancel cleanup. The original node must advertise the removed hosts again before a restore.

## Independent Headscale network

Expand **Prepare a Headscale server or SSH recorder**. The browser generates a new [Docker Compose 2.23.1 or later](https://docs.docker.com/reference/compose-file/configs/) project. Your existing controller and its database remain in place.

1. Choose [0.30.0-beta.1](https://github.com/juanfont/headscale/releases/tag/v0.30.0-beta.1) for the panel’s `/api/headscale/v0` API. [Stable 0.29.9](https://github.com/juanfont/headscale/releases/tag/v0.29.9) uses the older v1 API and requires separate administration. Supply a new name, domain, subnet number and free loopback port. Check for DNS, network, port and project collisions on your host. Independent address ranges can overlap with existing networks.
2. Save the Compose file in a separate directory. Ensure the environment does not override the project name. Each project has its own Docker network, named volume, keys and SQLite database. Configuration is embedded in the YAML. Images are pinned by SHA-256 for amd64 and arm64. Back up state and check compatibility before selecting updates.
3. Run the validation commands shown in the wizard. [Beta](https://github.com/juanfont/headscale/blob/v0.30.0-beta.1/docs/ref/configuration.md) uses `headscale check config`. [0.29.9](https://headscale.net/stable/ref/configuration/) uses `headscale configtest`. Configure DNS, certificates and an [HTTPS reverse proxy](https://headscale.net/stable/ref/integration/reverse-proxy/) on the host that forwards protocol upgrades. The published port binds to 127.0.0.1. Verify that it is inaccessible from the LAN.
4. After startup check `/ready` on beta or `/health` on stable. Set policy and administrator access before enrolling a test node. To roll back, stop only this new project using the displayed command and remove its proxy entry. Retain the volume. Running `down -v` deletes data.

## SSH recording preparation

[Tailscale has deprecated tsrecorder](https://tailscale.com/docs/features/tailscale-ssh/tailscale-ssh-session-recording). Support for existing customers is scheduled to end in August 2027. Tailscale recommends PAM for new deployments. Verify eligibility, notify participants and define retention before recording sessions.

The wizard generates a separate Compose file with no published ports or recording UI. Supply a single-use tagged key via `TS_AUTHKEY` in the Docker host environment at enrollment. Restrict access to Docker and the volume. After enrollment remove the key from the environment, recreate the container using the same volume and check node status, disk space and access to `/data/recordings`.

Select **SSH recording** in the cloud policy editor or paste the `ssh` and `tagOwners` sections into the wizard. Select an existing rule number and tag. The generated JSON Patch tests the original rule and adds `recorder`. Optional enforcement adds `enforceRecorder`, which blocks new sessions and terminates active ones when the recorder becomes unavailable. Enforcement defaults to off. Keep the patch private because it contains the selected rule. The wizard never applies it. Copy only the listed additions to the original policy, validate the draft and confirm separately. Verify a test session while retaining an independent login. Restore the original rule before stopping the recorder.
