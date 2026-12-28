# Transfer Tailscale settings to a replacement router

Join the replacement router to the intended Tailscale or Headscale network with its own key. Verify local access before starting. Store the archive password separately. Open **Backups → External storage → USB or HTTPS VPS**.

## Create an archive

1. Select the USB drive or the WebDAV directory on the VPS. Set an archive password of at least 12 characters.
2. Select current settings, a local backup, or **Choose another router**. A remote source must grant administrator access to this panel.
3. Select **Save and verify**. The panel reads the `.tskb` file back, verifies it and lists the fields it saved. Keep the original file name for verification.

Two updated panels can transfer up to ten client settings. These cover accepting DNS and routes, SNAT, stateful filtering, blocking incoming connections, Tailscale SSH, the web client, Netfilter, a configured hostname and private subnets. An unknown hostname or Netfilter mode is omitted. If subnet editing is locked or the list exceeds 128 private subnets, the remote backup omits that field. Older sources provide the first four switches and private subnets when available.

Device keys, tokens, Exit Node selection, management grants, Keenetic policies and firmware are excluded. External route advertisements stay on the original remote router. To restore a `.tskf` archive of USB files, use the [file recovery instructions](usb-transfer.md#tskf).

Update the destination panel first. Remote backups containing private subnets use schema 2, even if the list is empty. Older panels reject these backups to avoid replacing active advertisements. Ordinary schema 1 backups remain compatible.

## Compare

* **Verify and compare with router** shows how archived fields differ from the current settings.
* **Compare backups** shows changes from the second archive to the selected one. Enter the second archive password only if it differs. Added and removed subnets are listed separately.
* **Compare local backups** compares two records on the current page of local backups.

## Transfer selected settings

1. Open the same storage on the new router. Select **List backups**, choose the archive, enter its password and select **Transfer to this router**.
2. Check only the changes you want. Confirm hostname availability, local subnet reachability, and compatibility with your SSH and firewall settings. Only additional private subnets are offered. Existing advertisements remain in place. Overlapping private advertisements, a route limit or an active App Connector prevent subnet transfer.
3. Select **Back up and review transfer**. Two entries are saved locally. The first is a rollback copy of the original settings. The second contains your selection. Keep the first identifier. Restart the transfer if the profile or settings change.
4. Review the final changes and commands. **Cancel** keeps both local copies and leaves current settings unchanged. **Apply** updates the client. Check connectivity and route approvals on the controller.
5. To revert, select the original local backup, click **Restore**, review the plan and confirm it. This workflow does not automatically roll back on loss of connectivity.
