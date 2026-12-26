# Automation

Open **Automation** on the router that will run the rules. All tasks start disabled. Saved tasks run inside the panel service even when the browser is closed. Notifications stay on the router.

## Set up a rule

1. Save the lists on this router in the route publication section. Assign an egress policy to mixed lists. Check publication manually and verify approval on the control server.
2. Choose a fixed UTC offset in **Automation**. Adjust it manually for seasonal clock changes.
3. Add a rule, check the selected lists or device, and choose **Save**. Confirmation authorizes subsequent automatic actions. To stop a rule, remove it and save. This leaves its lists in their current state.
4. After the first run, refresh **Notifications** and check the actual advertisements in the publication section.

| Rule | Effect |
| --- | --- |
| Scheduled publication | Enables the list during the selected period and disables it outside that window, including on first evaluation. For Monday 22:00 to Tuesday 06:00 select Monday. The last active minute begins at 05:59. |
| Device status | Shows a notification when a peer goes offline and when it returns. |
| Standby publication | When a peer goes offline, the router enables its standby list and disables the primary list. It reverses these actions when the peer returns. With only a standby list selected, that list turns off when the peer returns. |

You can configure up to eight rules. Use any device or list only once. Pick distinct lists for the two states. Both lists reside on this router. Rules leave Exit Node selection, other panels and the control server's choice of router for overlapping subnets unchanged.

The peer status comes from Tailscale. Switching requires three consistent readings about 30 seconds apart. This does not probe a service behind the peer. When the peer disappears from the peer list, its switch pauses. A disconnected router, a different network or a running update suspends tasks. On recovery the current schedule applies. Timing depends on client availability and DNS resolution.

## Backups and notifications

Select **Save Tailscale preferences daily**, choose a time and save. A new task with a time already past starts tomorrow. If the panel is unavailable at the scheduled time it can catch up later that same day. The panel reserves the date before writing the file. Check the result manually after an interrupted write.

These are the same preference copies as in **Backups**. They exclude the node key, Exit Node selection, publication catalog, automation tasks and full router configuration. Copies stay on the router. Automatic creation stops at 256 copies. Download important files elsewhere and remove old ones manually.

The panel retains 32 events and shares the unread count between sessions. Refresh to see new activity. The number refers to the rule position when the event occurred.

## Troubleshooting

- After manually editing a list, its policy or enabled state, check the publications, reselect changed lists and save the rules again. An inconsistent list pauses the batch of changes.
- Check Tailscale connectivity and complete route information. Disable App Connector and confirm pending operations first. For overlapping routes, incomplete writes or DNS failures inspect the log and active advertisements.
- The panel stores a single schedule in `automation.json` in its state directory, bound to the local node and control server. Changing profiles pauses previous rules. Confirming replacement discards previous rules and notifications.
