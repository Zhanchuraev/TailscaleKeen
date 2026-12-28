# Controller profiles and Tailscale administration

## Independent controller profiles

Open **Management → Network administration**. Enter the HTTPS origin and admin token of each existing Headscale server. For **Tailscale**, the API origin is fixed. Check the destination before pasting a token. HTTP sends it to the router unencrypted. Use HTTPS or a trusted connection.

Enable **Remember token in this browser**, sign in and **Disconnect**. Repeat with the next server. Select **Use saved token** on the desired row to switch. **Forget token** removes just that entry. Use **Switch server** next to the heading to move directly between remembered servers. Revoke a token on its issuing server.

- Each panel origin stores up to 16 profiles in this browser. With the same active VPN controller, a new token replaces the matching server entry. There is one Tailscale cloud entry per VPN controller. Free a slot and sign in again if the list fills up.
- Only the most recent active entry can reconnect automatically, and only with the same router control server. Disconnect pauses this behavior. Enter the tokens again after changing the panel password.
- The browser stores addresses and encrypted records. The decryption key stays on the router. Verify the selected server next to the heading.
- The router remains on its current VPN profile. Provision independent servers separately. See [Headscale groups](rooms.md) for segmentation within one network.

## Tailscale policy

Panel owners need access to the device directory and the appropriate read or write scopes for the policy. See the [API reference](https://tailscale.com/api). The token selects the tailnet.

1. Open **Tailscale → Access rules** to fetch HuJSON with comments and its ETag.
2. Edit simple rules individually or use the **HuJSON editor**. **Check policy** submits a draft for validation without saving. Review the diff and retain an independent access path.
3. Confirm within three minutes. The panel rereads and validates the draft against the latest policy and keeps an encrypted previous version. The conditional write uses If-Match to reject intervening changes. The panel rereads the document to verify the result.
4. Refresh after an uncertain result and compare the server document with your draft. **Restore backup** loads a previous version when both the current revision and token match. Check and confirm the restored draft separately.

Policies are limited to 256 KiB. Headscale isolation groups and timed permissions are specific to Headscale.

## History, logs and webhooks

**Change history** combines recent controller operations from this panel. Up to 128 entries from the available local logs show the time, panel user, provider, short server code, action and panel HTTP response. Rotation can remove older entries. An HTTP response does not establish whether a scheduled operation completed. The history omits tokens, policy contents and webhook URLs.

Choose **Logs and webhooks**, select a view and press **Refresh**. Availability depends on plan and API permissions.

- **Configuration audit** lists actors, timestamps, operations, target IDs and origins, including changes made outside the panel.
- **Network flows** shows endpoints, protocol, interval start, device and byte counts.
- Select five minutes, one hour or one day. The panel displays up to 250 recent rows. Choose a shorter interval if the response exceeds 8 MiB.
- **Log streaming** shows counters and last activity for an existing stream. Configure destinations separately in Tailscale.
- **Webhooks** supports adding an HTTPS endpoint on port 443 or 8443, changing subscriptions, requesting a test event and deleting a subscription. Confirm the recipient before sending tailnet events. Save the signing secret when shown following creation. See [webhook verification](https://tailscale.com/docs/features/webhooks). The list shows host and ID. The panel rereads each webhook before modification. Verify test receipt at the destination.

## This router’s HTTPS certificate

Panel owners can use this section before connecting to a controller. The local client must be connected to official Tailscale with HTTPS enabled for its own `.ts.net` name. Selecting another admin profile leaves the local client unchanged.

1. Click **Check certificate**. Confirm that you intend to publish that hostname in certificate transparency logs.
2. Use **Issue certificate** or **Refresh files**. The [tailscale cert command](https://tailscale.com/docs/reference/tailscale-cli#cert) requests at least seven days of validity. It may return an existing pair.
3. Configure your local application with `cert.pem` and `key.pem` in the displayed protected router directory. The panel verifies matching keys, name, dates and the active profile before switching the pair. The browser never receives the private key.

Renew manually and reload the pair in your application. This leaves Keenetic HTTPS settings and running services unchanged.
