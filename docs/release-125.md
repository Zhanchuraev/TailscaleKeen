# TailscaleKeen 12.5.0

[Русский](release-125.ru.md) · [Installation](../README.md)

This release combines five changes. Existing routes, authorizations, jobs and menu preferences remain in place.

## Private VPS drive

1. Sign in as the panel owner over a trusted secure connection. Open **Files → File manager → VPS drive**.
2. Enter the HTTPS origin, for example `https://files.example.org`, and publisher password. Choose **Verify and save**. The router checks the directory and stores an encrypted credential bound to that origin. It can reuse the connection for standalone copies. Replacing the origin requires confirmation.
3. Check quota, create a folder, choose **Upload** and select files on the computer or phone. The panel streams each file to the server without USB staging. Keep the page open. Refresh after an interruption to see which transfers finished.
4. **Edit** renames or moves items on the same VPS. Only empty directories can be removed. Deleting a private file is permanent. Refresh if an edit conflicts with another writer.
5. **Connection → Forget connection** removes the saved credential. Remote files and separate sync credentials remain. Stop individual jobs in the copy manager.

Owners sharing a publisher password share one private drive. The router must be online for panel access. Limits are 512 entries, 24 ancestor folders, 180 bytes per name and 64 GiB per file, subject to quota, disk space and proxy limits. Remaining quota includes private files, public copies, previous versions and trash. With no configured quota, only usage is shown. Long operations may temporarily block other management actions. Uploading private files never publishes them.

## Which device serves downloads?

A USB link uses router upstream bandwidth in both direct and cloud KeenDNS or CrazeDNS modes. To offload downloads, use **Files → Public links** to create a standalone VPS copy of a USB share and give recipients its separate link. A copy remains available while the router is offline and requires separate revocation.

## Service upgrade

[Initial setup and quota](release-12.md). Build from the release tag for your VPS using `go build -trimpath -o tsk-replica ./cmd/tsk-replica`. Back up the program, private directory and service configuration. Wait for transfers to finish, then replace the executable. Forward `Authorization`, `X-Replica-*`, `X-Drive-*` and the correct PUT content length through the HTTPS reverse proxy for `/tsk-publish/`. Review request limits and disable request buffering for streaming. Keep the service on `127.0.0.1:18198`. Restart and verify a test upload and download. Keep `drive.json` and `drive-*.bin` together during rollback. Older servers cannot browse this drive.

## Other changes

- [Access simulation](access-125.md) compares a draft to the current policy and labels uncertainty. Simulation does not apply changes.
- [Network preference](routing-125.md) checks service reachability from the router. Latency selection is optional. Different exit nodes per LAN client require a separate Linux host.
- [Entware migration](recovery-125.md) compares model, firmware, architecture and packages. Different hardware supports staging settings on a separate disk. Activation stays manual.
- Choose **Settings → Panel mode → Simple** and open **Guided setup**. **Open** locates the controls. **Next** only advances the instructions. Advanced restores all sections allowed by your role. Preferences are per user in this browser.
