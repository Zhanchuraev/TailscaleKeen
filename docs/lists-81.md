# Route policy conflicts and traffic by list

[Guide](../README.md) · [Русский](lists-81.ru.md)

Check the draft in **Route publishing**. When two active policies cover the same address, the panel identifies a conflicting pair, including the original lines, matching address or network and policies. This uses the DNS results from the same check, including when routes were compacted. Select a list name to open the matching line, edit the draft and repeat. Multiple conflicts may require several checks. Failed checks leave active advertisements unchanged.

Under **Route publishing → DNS, site health and statistics → List traffic history**, select a day, a week or 30 days. Wait for at least two minute samples with an active connection. The panel counts increments between comparable IPv4 connection counters. Ambiguous owners, counter resets and missing samples cannot be attributed reliably. Short connections and bytes outside the sampled interval can be missed. Kernel accounting is never switched on automatically.

Each sample tracks up to 4096 flows. Up to 64 measured list versions fit in a day. Changing list membership starts a separate series. Use this for troubleshooting, not billing.

History normally lives in memory until restart. To retain hourly totals enable monitoring storage and then list traffic retention under network health. The archive stores identifiers and aggregates without individual addresses or payloads.
