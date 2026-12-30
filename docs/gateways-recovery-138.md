# LAN exit profiles and Entware recovery

[Русский](gateways-recovery-138.ru.md) · [Installation](../README.md)

## Concurrent exit profiles

Open **Network priority → Multiple Exit Nodes for LAN clients**. Create a plan or reopen an exported `exit-profiles.json` of up to 16 KiB. Import and review run in the browser. Confirm replacement of existing form values. Check the controller, wired interface and gateways before using an imported file. Credentials and extra fields are not accepted.

**Review assignments** lists each client with its IPv4 gateway, primary and alternate exit. The router flags exits absent from its current online list. Each Linux gateway will enroll separately and may see different peers. Reserve client IPs and keep gateway addresses outside DHCP. Use the [Linux setup guide](routing-125.md).

```sh
./exit-profiles check exit-profiles.json
./exit-profiles preflight exit-profiles.json
sudo ./exit-profiles run-all exit-profiles.json
```

The last command checks prerequisites for all profiles before starting any. A duplicate IP on the wire, enrollment problem or exit failure can still affect individual profiles at runtime. Change a client's IPv4 gateway only after its group reports `Ready`. Restore the original gateways before stopping the helper. DNS and IPv6 are unchanged.

The router keeps one active exit. Multiple profiles use separate Linux network namespaces, macvlan, TUN and independent Tailscale processes. The panel reports the presence of the network namespace handle and TUN without changing the host. This check alone cannot certify a firmware build. The helper requires a separate Linux host. Panel installation never starts it.

## Restore selected settings

As the owner, select a separate USB drive in **Backups → Migrate or recover Entware from USB**. Verify an archive, check hardware, packages and its content digest. This SHA-256 covers the internal archive format, not the compressed file. **Choose settings to migrate** supports a complete catalog of up to 256 eligible names of up to 240 bytes each. A partial catalog is never offered. Otherwise use the existing all-settings workflow.

**Stage settings** verifies the full archive again, extracts the selection into a private directory and includes the package inventory when available. It supports a different model. **Extract all** ignores the selection and requires matching model, firmware and architecture. Both modes verify written data. Protect backups from unauthorized access as files may contain secrets. [Review and apply settings manually](recovery-125.md). No active configuration or identity is replaced.

**Will a full USB disk image fit?** compares the entire physical Entware drive to the free space on another disk, with 64 MiB in reserve. The panel flags the same physical disk and the 4 GiB FAT limit. Confirm filesystem limits on the destination. The panel never opens raw devices or unmounts storage. For an exact image use a computer with the source offline and read-only. A USB image does not include internal router firmware.
