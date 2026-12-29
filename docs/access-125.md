# Comparing access rules

[Русский](access-125.ru.md) · [Guide](../README.md)

Open **Network administration → Access rules → Who can connect to whom**. The comparison uses the loaded Headscale or Tailscale snapshot. Cloud policies require the panel owner and API access to the policy.

## Walk through a change

1. Select the workstation address, **Outgoing connections**, TCP and destination port 443. Filter by NAS name and click **Compare**. Choose the workstation's IPv6 address to see IPv6 peers. Only addresses in the same family appear.
2. Compare **Server** and **Draft**. Each row points to matching ACL and grant numbers. To review the same connection in the opposite view, select the NAS address and **Incoming connections**.
3. Where there is no explicit match, click **Draft a grant**. Check both IP addresses, protocol and port, then save to the draft. The preview updates for that pair. An address may later belong to another device.
4. Review the warnings and click **Check policy**. Saving to the controller requires separate confirmation. Headscale file mode supports validation and draft downloads.

The comparison runs in your browser. It sends no traffic probes, changes no permissions and requires no additional token requests. Refresh server data after devices change. Download important drafts before reloading the page.

## Reading the results

- **Match** identifies an explicit network rule in the panel's model. **No match** means the model found no matching rule.
- **Unknown** calls for server review. Examples include via, Device Posture, unsupported selectors, implicit defaults, unverified devices and expired nodes.
- The model covers simple users and groups, tags, hosts aliases, IPv4 and IPv6 addresses and prefixes, TCP, UDP and SCTP. Rule numbers start at one in each section. Totals cover the current filtered page of up to 24 addresses.
- Results describe new connections between node addresses. They cannot establish service reachability or routing behind a device. Check SSH, app capabilities, external firewalls and actual device attributes separately.

## Conditions and warnings

The network grant editor supports ICMP with a wildcard port. On Tailscale, choose multiple existing Device Posture alternatives on a grant. A device must meet every requirement of one selected posture. Additional alternatives can broaden access. The editor preserves inherited defaults on grants without explicit checks. [Grant syntax](https://tailscale.com/docs/reference/syntax/grants) · [How grants combine](https://tailscale.com/docs/features/access-control/grants/grants-explained).

Warnings cover duplicate rules, unconditional grants overlapping restricted rules, conflicting OS requirements, invalid port ranges and references missing from the snapshot. The panel displays up to 64 findings. Checks are selective. Missing users, tags or addresses can reflect an incomplete snapshot. The panel never removes these rules automatically.
