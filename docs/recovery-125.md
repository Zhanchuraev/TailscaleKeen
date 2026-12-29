# Moving Entware to a replacement router

Sign in as the owner and open **Backups → Migrate or recover Entware from USB**. To move only Tailscale client settings and subnets, use **New router wizard** in external storage with an encrypted `.tskb` backup.

## Migration steps

1. Connect a separate private drive supporting Linux permissions to the source router. Disable network sharing of that drive. Choose **Create local backup**. The archive can contain unencrypted passwords and keys. For encrypted storage, follow the SSH and age guide in the panel.
2. Wait for automatic verification. Safely disconnect the drive and attach it to the new router with Entware and TailscaleKeen already installed. Back up the current settings of the new router. Select the original archive and choose **Check readiness**. For an encrypted backup use **Stage an .age file from a computer**. It leaves a plaintext copy on USB.
3. Compare the model, architecture, firmware, packages and available space. On an exact hardware and firmware match, **Extract all** stages archived programs, libraries, settings, the opkg database and startup-config. On a different model, architecture or firmware, only **Stage settings** is available. If there are no eligible settings or package inventory this option is disabled.
4. After confirmation the panel rechecks the archive, extracts the selection to a new private `.tsk-recovery/.tsk-rescue-…` folder, and compares SHA-256 digests on read-back. Record the displayed path. Verify again if the drive was remounted, the archive changed or the panel restarted.
5. Where available, compare the package names and versions in `entware-packages.tsv` against the new installation. Install missing packages from the destination router’s repository and review dependencies. Compare the staged `opt/etc` files with current settings. Apply reviewed changes one at a time. Verify services, panel access, the new device’s own identity, routes and connectivity before taking the original router offline.

## Verification coverage

- The panel checks archive readability, checksum, directory and link structure, hardware profile and estimated free space with a reserve. Matching profiles do not guarantee package or interface compatibility. Integrity checks do not authenticate the source. Use trusted backups.
- Package versions come from `opt/lib/opkg/status` or `opt/var/lib/opkg/status`. The inventory supports up to 4 MiB and 4096 packages. The table shows the first 256 entries. Unavailable or unreadable inventories skip version comparison.
- Settings migration selects non-executable configuration files under `opt/etc`, including CONF, INI, JSON, YAML and TOML. Links, programs, startup-config, startup directories, SSH, Tailscale and panel configuration directories are excluded. Other configurations may still contain secrets.
- Both modes stage files in a separate folder. Neither replaces live `/opt`, installs packages into the running system, starts services or applies startup-config. The archive covers selected Entware directories and excludes firmware images and user files on USB. Retain the source system and original archive throughout the migration.
