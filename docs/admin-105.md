# Network administration in TailscaleKeen 10.5

## Scheduled Headscale approval cleanup

As panel owner, open **Management → Headscale maintenance → Approval cleanup**. Pick a connected device. The default scope is public IPv4 /32 addresses. Include public IPv6 /128 explicitly if needed. Subnets, private addresses, auto-approvals, overlaps with other devices and exit routes are excluded.

1. Choose a single run after 7 days or weekly batches over 2, 4 or 8 weeks. Each week requires at least one eligible address.
2. Select **Check addresses** and review the device ID and exact addresses in each batch. New approvals require a separate review.
3. Confirm the weekly schedule and encrypted API token storage on this router. Select **Schedule**. Signing out leaves the task running.

The router checks eligibility hourly. It waits seven days before the first removal and at least seven days between batches. Changes to the tracked set, policy, panel owner credentials or device identity, gaps over two hours and failed verification stop further removals. A brief advertisement between observations can go unnoticed. If a server update remains unconfirmed, check the device manually. The panel does not automatically retry that write.

**Cancel task** stops future batches. A cumulative recovery copy remains after partial cleanup. Re-advertise all removed addresses from the original node before using **Restore approvals**. The panel refuses to overwrite unrelated changes to approvals. **Delete backup** removes this recovery option.

## Tailscale enrollment keys

Open **Key expiry and replacement** and select **Check**. Filter your keys by ID, purpose or expiration. **Details** shows dates, reuse, ephemeral device status, preapproval and tag count. A dash indicates missing data. Existing secrets are never displayed.

A new single-use auth key can have a description of up to 50 characters. Start with a letter or digit and use ASCII letters, digits, spaces and hyphens. Choose 1–90 days. The panel grants no tags or preapproval. Copy the new key before closing the dialog. For replacement, verify enrollment first and revoke the old key separately. API tokens, OAuth clients and federated identities are excluded from replacement and revocation.

## Tailscale Device Posture

Open **Device Posture** in the Tailscale policy editor. Enter a name and choose at least one condition from OS, minimum client version and stable release channel. All selected conditions must pass.

Optionally attach the check to an existing grant. Grants with `srcPosture` are excluded. When `defaultSrcPosture` exists, the builder only edits definitions to preserve inherited checks. It creates no grants and adds no alternatives to existing conditions. An unused definition has no effect on access. Editing a shared definition affects all its references. The builder only deletes unused simple definitions. Use HuJSON for advanced expressions and entries containing comments.

**Update draft** changes the local text. Review the diff, validate against the server and separately approve any write. Keep an independent access path. Use **Device posture** in tenant management to compare actual device attributes.

## Tailnet Lock

Open **Tailnet Lock** and select **Check**. The panel queries the router's own official Tailscale client. Its network may differ from the token's network. Review public key suffixes, weights, the local signer indicator and up to 12 recent trust changes where the CLI supports JSON v1. Raw changes, signatures and recovery material stay out of the browser.

Only a signed, trusted router can sign a pending device after verification of both public keys. Use the official console for initialization, disabling, changes to trusted signers and recovery. Cloud features depend on plan and API permissions.

See [auth keys](https://tailscale.com/docs/features/access-control/auth-keys), [Device Posture conditions](https://tailscale.com/docs/features/device-posture/postures-and-attributes), [grant examples](https://tailscale.com/docs/reference/examples/grants) and [Tailnet Lock commands](https://tailscale.com/docs/reference/tailscale-cli/lock).
