# Access rules and Headscale maintenance

## Visual editor

Under **Network management → Access rules**, choose ACLs or grants. Search filters the current section. Duplicate opens a copy of an editable rule. Select a source and destination and use the SSH, HTTPS, DNS over UDP or RDP presets, or enter custom ports. A preset fills only its own row. For DNS over TCP, add TCP 53 separately.

One network grant can combine up to 16 protocol and port entries, such as TCP 443 and UDP 443. ACLs use one protocol per rule. Edit unsupported fields in HuJSON and use the group editor for managed isolation policies. Changes stay in the draft until you validate the policy on the server and confirm the diff.

## Daily key audit

The owner opens **Headscale maintenance → Check keys daily**, selects 7, 30 or 90 days, checks the preview and separately consents to token storage. No job is scheduled by default. The router retains the encrypted token until completion and stores a numeric summary. Reports contain no key IDs or key values.

The job reads enrollment and API key metadata. Expired keys, keys with up to seven days remaining or an interrupted check produce an owner-only dashboard warning. If either list is unavailable, the task stops and keeps its last complete result. Open **Key expiry** for a fresh list. Issuing, rotating and revoking keys remain separate actions. Stop removes the local job and report.

## Narrowing approval cleanup

Under **Approval cleanup**, check the device's addresses. If there are multiple eligible addresses, click **Select specific addresses**, choose up to 128 and recheck. Weekly cleanup needs at least one address for each week. Newly discovered approvals cannot join the plan.

Review the final list and schedule before enabling. The router checks permissions, device, policy and eligibility hourly. Removal requires seven days of observation and covers only unused public /32 and optional /128 approvals. Local networks, exit routes, overlapping routes and automatic approvals are excluded. Changes or missed checks can stop the job. Restoration requires the source device to advertise the removed addresses again.
