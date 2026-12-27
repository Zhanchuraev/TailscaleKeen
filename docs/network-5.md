# Routing and diagnostics in 5.0

## Upgrading

Keep a backup and an independent management path. Update one panel at a time under **Client and panel**. Check the Tailscale IP, local subnets and advertisements. Before downgrading, disable new rules, complete any file requests and close temporary access windows. Restore matching application and configuration backups. Older releases do not understand new fields or additional maintenance slots.

## Address aggregation

In **Route publishing**, open a list and enable exact IPv4 aggregation. Review the plan before applying. For example, 1.1.1.2/32 and 1.1.1.3/32 form 1.1.1.2/31. A gap prevents that merge. Only complete pairs within a single list can merge. Source entries remain editable. Overlapping policies are rejected. A new prefix may need fresh approval. Sparse sets may not shrink. CLI, client and catalogue size limits still apply.

## DNS and source selection

Ordinary Tailscale announcements carry prefixes. To share names, permit the specific reader on the publisher. On the receiving panel, choose the recipient and named lists, then enable list DNS. Send conditional DNS queries to the receiving router on UDP or TCP port 42588. The panel leaves port 53 alone. Applications using their own DoH may bypass the conditional resolver. Up to 1024 learned subdomains remain in memory for ten minutes. The publisher validates its own public DNS answers and scopes cached addresses to the profile and reader set. Updates are spaced at least 15 seconds apart. A new address can only be used after the route is approved and available.

Select matching list names from two sources for a recipient. Compare their contents. Under **List failover**, pick the preferred router, save and review. By default all selected sources are used. A preference applies by list name but only among the sources each recipient picked. If the preferred publisher has no usable grant for this list, another selected publisher with available routes takes over until the preferred routes return. A list without addresses can request DNS learning from one authorized catalog without extending its grants.

The health signal is route and catalog availability. A failed website alone does not trigger a switch. Tailscale selects the active owner of identical prefixes. When another selected list is unavailable and a more specific suffix cannot be ruled out, the row's split DNS pauses. LAN grants and Exit Node remain independent.

## Reading the charts

**My routers → Performance** compares five-minute intervals over an hour. The browser builds a text report with router names locally. Refresh history in Diagnostics to see Tailscale drops between successive valid samples. Read failures and gaps are separate. If the history archive is enabled, restored samples and skipped blocks are shown. Check the outcome of interrupted operations after restarting.

Local RCI reports interface state for up to 32 uplinks for one week at most, starting at panel launch. A connected uplink may lack internet access. Up to 96 path changes between adjacent active samples remain in memory. Restarting clears this data. Short events can fall between samples.

Enter a public DNS name for HTTPS checks. The panel validates the certificate and sends HEAD to the root without following redirects. A transient pre-request failure permits one retry. Busy router settings reads permit two retries. The route describes the tested address at check time. LAN policies and transparent proxies may change the actual client path.
