# Public folders

The ordinary link opens a script-free listing with direct downloads and ZIP links for the current folder and its subfolders. Choose **Поиск, сортировка и выбор файлов** to open the enhanced browser. Existing folder links also support this view.

## Download a selection

1. Open a folder, then open search. It matches names and paths throughout that folder and its descendants. The query stays in your browser.
2. Sort by name, size or modification time. The arrow reverses the order. Folder sizes include all descendants.
3. Check files or entire folders. During a search, **Выбрать всё** selects every result across pages. Changing the sort order or navigating inside the enhanced browser keeps the selection.
4. Check the total size and file count. Children of selected folders count only once. Choose **Скачать выбранное ZIP**. The displayed content size excludes ZIP headers.

Search and ZIP support up to 4,096 entries including the root. Separate limits apply to scanned names, path lengths and scan time. Open a smaller subfolder from the ordinary listing if the tree is too large. Refresh and reselect if the folder or its contents have changed.

## Preview and resume

The owner controls these features under **Files → Public links → Page and resume**. Preview supports compatible PDF, image, audio and video files. The server checks both extension and content type. Browser support varies. A global or personal download limit disables preview. Recipients can only browse their own subtree.

A ZIP, including a selection, consumes one attempt. Opening the list, searching and HEAD requests are free. With resume enabled, a client can continue an interrupted ZIP transfer for up to an hour using `Range: bytes=N-` with the original ETag in `If-Range`. The same link, recipient, unchanged tree and selection are required. The server allows up to 1 MiB of overlap without charging a second attempt. Restarting from the beginning uses a new attempt. Client and proxy support are required.

The server streams archives without temporary USB copies. On resume it rereads the prefix locally to reconstruct checksums. Large archives may take time to resume. Each link keeps at most 32 checkpoints in memory. Restarting the panel or changing access resets them. Stopping a transfer from the panel does not issue a new checkpoint.
