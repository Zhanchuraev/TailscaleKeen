# Copy between routers' USB drives

[Русский](copy-112.ru.md)

In **My routers → Files → File manager**, open the source router, select the drive and locate the file or folder.

1. Select **Copy to USB**. On a desktop you can also drag a folder or a file larger than 2 GiB onto a second router's card.
2. Choose the destination router, drive and folder. Review the full destination path and available space, then select **Copy**. Browsing folders is read-only.
3. Follow the byte counter or select **Stop** to interrupt the transfer. When the receiver confirms the write, select **Open folder**. If you closed the page, open the destination router in the same section to see an ongoing transfer.

Dragging a file up to 2 GiB still prompts for delivery to the Taildrop inbox. Use **Copy to USB** to choose a folder instead.

## Permissions and limits

- Update all participating panels. The controlling router needs **USB and Taildrop** access on each remote router. The receiver pulls the data and also needs this permission on the source. Grant it only to trusted nodes. It applies to the whole router and allows access to other eligible files. Updates do not grant any new rights.
- The receiver downloads via Tailscale. The browser handles commands and metadata. Closing the page does not cancel a confirmed copy. No public links are created.
- Each copy handles one file or one folder up to 64 GiB total, 512 nested entries and 12 hours. Only items visible in the file manager are eligible. Hidden files, system files, symbolic links and restricted paths are excluded. Check disk space and filesystem limits.
- Choose a private destination. The receiver publishes the file or folder after validation. Copies never merge folders, overwrite existing files or remove originals. Choose another destination if a name is taken.
- Check the receiver after changes to the source object, profile or permissions, connection loss or a restart. Fleet copies are not persistent queue entries. Use the [local file manager](queue-112.md) for saved transfers and resume options.
