# Route list exchange

Open **Route publication → Publish → List exchange and import from URL** as the panel owner. Exchange updates a separate draft inbox. Existing announcements, policies, LAN access, Exit Node and credentials stay local.

## Between routers

For example, to send two saved lists from home to your office, install TailscaleKeen 3.0.0 or later on both routers. They must be reachable over Tailscale.

1. On the office router, give the trusted home node management access under **My routers**. This grants substantial control to the entire node.
2. On the office router, open **List exchange and import from URL → Exchange permissions** and explicitly allow the home node. This lets that node read every named list, including inactive ones, and submit drafts. Confirm this permission again after changing the **My routers** access file.
3. At home, select **Send to router**, the office router and the lists. Save editor changes first. Jobs follow saved lists by name.
4. Choose **Once** or an interval of 1, 6 or 24 hours. Review the destination and entries under **Preview** and select **Send draft**. If you rename a list, revisit the job.
5. At the office, expand **Drafts and jobs**. Inspect the entries, then select **Load in editor**. New lists are disabled. Pick a local policy, review and apply through the publication editor. Disable an active rule before replacing its list. Replacing inactive lists requires confirmation.

To copy in the opposite direction from the same home panel choose **Get from router → Show lists**. No reverse management grant is needed. A transfer carries up to 128 names and 56 KiB of serialized entries. Split larger batches or use TXT.

## From a URL

Enter a name and a direct public HTTPS link on port 443, without credentials or a query string. The URL is stored for refreshes. Do not include secrets in paths. Private targets and redirects are blocked.

Use plain UTF-8 text up to 512 KiB, one exact hostname, IP address or prefix per line. Blank lines and lines beginning with # are ignored.

    example.org
    video.example.org
    8.8.8.8
    1.1.1.0/24
    2606:4700::/32

Duplicate entries in a TXT import are removed. A malformed line rejects the entire file. List subdomains separately. Public IPv4 prefixes /14–/32 can be published. [IPv6 publishing](routing-82.md) requires a separate opt-in in the editor. **Check overlaps** identifies duplicate entries and nested prefixes in the editor without resolving domains. The publication review checks resolved address conflicts.

The panel holds up to 16 jobs and incoming drafts totaling 1 MiB. Jobs refresh one at a time. Timestamps show the last change. A failed refresh retains the last draft. Use **Stop syncing** on the initiating router. Deleting a received draft does not cancel the sender's job.

## Receive by LAN subnet

Under **Receive → Add group**, choose **By LAN subnet** and enter a private IPv4 network /16–/32, such as 192.168.10.0/24. The first matching group wins. Only eligible IP/MAC rows in **Device access** can match, including future additions. Denied and unregistered clients remain excluded.
