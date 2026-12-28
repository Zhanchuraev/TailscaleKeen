# Move a device between Headscale servers

[Русский](migration-115.ru.md)

The wizard helps the panel owner register a device with another Headscale server. Someone must choose the new login server on the device itself. Signing in may disconnect the old session. Keep an independent way to reach the device, especially for remote routers.

## Prepare

1. In **Network administration**, connect to the destination Headscale server, save its token in this browser and make sure the intended owner exists.
2. Return to the source Headscale. Use the same browser, panel origin and router network profile. Profiles for other router networks and the official Tailscale service are excluded.
3. Choose **Devices → Move device**. Select the device by name and IP, then select the destination. Verify the complete address including the port, tick the confirmation and choose **Check server**.

## Sign in again

1. The wizard records the destination's device IDs before registration. On the device, add a profile or choose another login server. Enter the new network address shown by the wizard. Keep the old profile for rollback where possible.
2. Start sign-in, verify the registration page origin and copy only the fresh `hskey-authreq-…` code from this device. Choose the owner from the **destination** server's list. Enter the code and review the summary before applying.
3. Return to the client. If the connection is still starting, choose **Check again**. This only reads the list. A lost response never triggers automatic registration retries.

## Verify or return

Headscale acknowledges registration without returning the new node ID. The wizard looks for exactly one new entry with the same hostname and selected owner. If the client was renamed, an existing ID was reused or several records match, check manually. Compare the IP shown on the device, connection status, network admission and key expiry. Open the intended resource from the device to verify access under the new network policy.

The wizard preserves the source registration, permissions, tags and routes. Each server uses only its own token. The destination's policy determines new access. To return, choose the old client profile or sign back into the previous server.
