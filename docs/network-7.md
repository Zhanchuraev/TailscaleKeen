# Subscriptions and diagnostics in 7.0.0

## Build a list

Open **Route publishing → List exchange and import from URL**. Enter the name, HTTPS source, format and, for GeoSite or GeoIP, the exact group. Add up to three more sources, one per line. A TXT source needs only the URL. For a database use the format, group and URL separated by spaces, for example `geosite VIDEO https://example.org/site.dat`. This is a placeholder URL. The panel validates each download. A failure prevents partial replacement.

Exclude up to 128 domains, addresses or networks. Excluding `example.org` also removes `m.example.org`. Excluding only a child when its parent matches the whole domain stops the update. Splitting a network around an excluded IP keeps the rest of the original range. Other lists and DNS answers for other names may still include that address. IPv6 entries are available for storage and export. Advertising uses IPv4.

1. Review entries and overlaps. Overlaps never select a policy automatically.
2. Save the draft, load it in the editor, assign a policy and review the publication plan before confirming.
3. For automatic replacement choose 1, 6 or 24 hours and authorize the specific active list. Name and entries must match. Changing sources or exclusions creates a separate draft. Disable the existing binding first. A manual policy change requires another review.

## Recovery

Subscriptions retain up to three previous versions within a shared 1 MiB budget. Restoring a draft stops its schedule. **Previous publications** holds up to three earlier catalogs in memory until restart. Loading an earlier version requires another review before applying it. To revert to 6.0.0 also restore the matching configuration backup, including the original subscription files. The older parser may reject new fields.

In **My routers**, confirm network trials within two minutes. This rollback applies only to network trials in this section. It cannot reverse file transfers or grants. [Network trial guide](fleet-center.md).

## Diagnose connectivity and load

- Open a connection from a LAN device. Use the same device, domain, port and protocol in diagnostics. The route lookup uses router tables. Where conntrack is available, separate counters show matching connections and replies for each resolved IP. An address alone does not establish a hostname or prove the full path. The scan is bounded at 4 MiB and 16,384 entries. Partial scans are labeled.
- Under **Load and network rules**, choose **Show history**. Review the five-minute indicators and daily UTC means and peaks. Up to 90 days remain in memory. An enabled archive persists aggregates roughly hourly. Missing samples are omitted.
- The Entware check looks for DNS interception, marks, TPROXY and rule ordering. Five-minute snapshots retain 64 changes. Component names indicate changes in line counts for recognized chains. Use the full compatibility view for details. Rules are never repaired automatically.
- Per-list counters cover lookups through the panel resolver for the session and for the current and preceding 23 hours. They cannot measure bytes per domain.
- Use the gear menu on pages with a table to change **Table columns**. Layouts are browser-local. The first and last columns stay visible.
