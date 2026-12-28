package main

import (
	"fmt"
	"html"
	"io"
	"path"
	"strings"
)

// Public views are self-contained: no external scripts, fonts or trackers.
const publicSheet = `
:root{color-scheme:light dark;--bg:#f4f7fb;--paper:#fff;--line:#dce4ef;--fg:#142941;--sub:#53687d;--action:#006cae;--hover:#eef6ff;--tag:#e6f3ff;--rule:#edf1f6;--shade:0 6px 26px #173a6609;font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}
@media(prefers-color-scheme:dark){:root{--bg:#101823;--paper:#192535;--line:#314158;--fg:#f0f6ff;--sub:#a9bdd2;--action:#75c5ff;--hover:#213349;--tag:#263e59;--rule:#2a384c;--shade:none}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg)}main{max-width:920px;margin:6vh auto;padding:0 24px 36px;overflow-wrap:anywhere}
header,.brand,.lead,.primary,.action,.name,.entry,.tools,.hint,nav,.arrow{display:flex;align-items:center}
header{justify-content:space-between;margin:0 0 24px;gap:12px}
.brand{font-size:16px;font-weight:650;gap:10px;min-width:0}.brand img{width:34px;height:34px;margin:0!important;flex-shrink:0}
.brand svg{height:28px;width:28px;color:var(--action)}
.hint,.note,.meta,small,footer,nav{color:var(--sub);font-size:13px}.hint{gap:6px;flex-shrink:0}
svg{width:18px;height:18px;flex:none}a{color:var(--action);text-decoration:none}a:focus-visible{outline:3px solid #009add;outline-offset:2px}
section{background:var(--paper);border:1px solid var(--line);border-radius:18px;box-shadow:var(--shade);overflow:hidden}
.lead{padding:26px 28px;gap:18px;flex-wrap:wrap}.lead>svg,.single .tile{height:62px;width:68px}.head{min-width:120px;flex:1}
h1{font-size:25px;line-height:1.24;margin:0 0 5px;letter-spacing:-.4px}p{margin:4px 0}
.primary,.action{gap:8px;justify-content:center;white-space:nowrap;font-weight:600;line-height:1.2}
.primary{padding:14px 19px;border-radius:10px;background:#006fbb;color:white;box-shadow:0 3px 7px #006db71f}
.primary:hover{background:#005e9f}.action{font-size:14px;padding:10px 12px;border-radius:8px;background:var(--tag);color:var(--action)}
.action:hover{box-shadow:inset 0 0 0 1px currentColor}.note{margin:0 28px 18px}.note:empty{display:none}
.entry,nav{border-top:1px solid var(--rule);padding:0 28px;gap:16px}
.entry:hover,.entry:focus-within{background:var(--hover)}.entry{min-height:74px}
.name{color:inherit;font-weight:550;gap:14px;min-width:0;flex:1;align-self:stretch;padding:13px 0}.name:hover{color:var(--action)}
.name small{font-weight:400;display:block;margin-top:1px}.name>svg,.tile{height:35px;width:38px;flex-shrink:0}
.tile{display:grid;place-items:center;position:relative;color:#487bab}.tile svg{height:100%;width:100%}.tile b{position:absolute;font:700 9px/1.4 system-ui;background:#3971a3;color:#fff;bottom:3px;left:2px;padding:0 4px;border-radius:3px}
.tile b.media{background:#7555bd}.tile b.doc{background:#b44938}.tile b.pkg{background:#317b71}
.tools{gap:14px;font-size:13px;flex-wrap:wrap;justify-content:flex-end}.tools a[rel]:hover,nav a:hover,.arrow:hover{text-decoration:underline}
.arrow{font-size:14px;gap:7px;margin-bottom:12px;width:fit-content}nav{justify-content:space-between;padding-block:16px}
footer{padding:18px 8px;text-align:center}.single{max-width:530px;text-align:center;margin-top:10vh}.single section{padding:34px 26px}
.single .tile{margin:0 auto 18px}.single .tile b{font-size:14px}.single .primary{margin:24px auto 10px}.single .note{margin:16px 0}
.empty{text-align:center;padding:24px;color:var(--sub);border-top:1px solid var(--rule)}
@media(max-width:620px){main,.single{margin:0 auto;padding:20px 12px}.lead{gap:12px;padding:20px 16px}.lead>svg{height:44px;width:49px}.primary{width:100%}h1{font-size:22px}
header{margin:0 3px 16px}.hint{display:none}.entry,nav{padding-inline:14px;gap:10px}.entry{min-height:68px}.tools{flex-direction:column-reverse;gap:4px;max-width:90px;padding:10px 0;text-align:center}.tools a[rel]{font-size:12px}
.name{font-size:14px;gap:9px}.name>svg,.name .tile{height:29px;width:31px}.tile b{font-size:8px;bottom:0}.action{padding:10px;gap:4px;min-height:40px}.file .action span{position:absolute;clip-path:inset(50%);width:1px;height:1px;overflow:hidden}.note{margin:0 16px 15px}}
`

const publicFolderIcon = `<svg aria-hidden="true" viewBox="0 0 48 42" fill="none"><path fill="#2182d2" d="M2 9a5 5 0 0 1 5-5h10c5 0 6 6 10 6h14a5 5 0 0 1 5 5v17a6 6 0 0 1-6 6H8a6 6 0 0 1-6-6z"/><rect x="6" y="12" width="36" height="19" rx="3" fill="#d2edff"/><path fill="#54b8ff" d="M1 19a4 4 0 0 1 4-4h38a4 4 0 0 1 4 4l-2 15a5 5 0 0 1-5 5H8a5 5 0 0 1-5-5z"/><path fill="#258de6" fill-opacity=".52" d="M3 32q22 1 44-13l-2 15a5 5 0 0 1-5 5H8a5 5 0 0 1-5-5z"/></svg>`
const publicDownloadIcon = `<svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3v12m-5-5 5 5 5-5M4 15v4a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-4"/></svg>`

func publicFileIcon(name string) string {
	ext := strings.ToUpper(strings.TrimPrefix(path.Ext(name), "."))
	if len(ext) > 4 || len(ext) == 0 || strings.IndexFunc(ext, func(r rune) bool { return !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') }) >= 0 {
		ext = "FILE"
	}
	class := ""
	switch ext {
	case "IMG", "ISO", "ZIP", "7Z", "RAR", "DMG", "TAR", "GZ":
		class = "pkg"
	case "PDF", "PPT", "PPTX":
		class = "doc"
	case "MP3", "MP4", "WEBM", "PNG", "JPG", "JPEG", "MOV", "WAV":
		class = "media"
	}
	return `<span aria-hidden="true" class="tile"><svg viewBox="0 0 38 38"><path fill="#d0e6f9" d="M7 5q0-4 4-4h12l9 9v23q0 4-4 4H11q-4 0-4-4z"/><path fill="#78afd9" d="M23 1v7q0 2 2 2h7zM12 14h15v2H12zm0 4h11v2H12z"/></svg><b class="` + class + `">` + ext + `</b></span>`
}

func (l *publicLink) pageStart(w io.Writer, name string, single bool) {
	class, title := "", "Общая папка"
	if single {
		class, title = "single", "Скачать файл"
	}
	heading := l.Presentation.heading()
	if heading == "" {
		heading = `<svg aria-hidden="true" viewBox="0 0 28 28" fill="currentColor"><circle cx="5" cy="5" r="3.3"/><circle cx="14" cy="5" r="3.3"/><circle cx="23" cy="5" r="3.3"/><path d="M1.7 14a3.3 3.3 0 0 1 3.3-3.3h18a3.3 3.3 0 0 1 0 6.6H5A3.3 3.3 0 0 1 1.7 14"/><circle cx="14" cy="23" r="3.3"/></svg>TailscaleKeen`
	}
	fmt.Fprintf(w, `<!doctype html><html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>%s · %s</title><style>%s</style></head><body><main class="%s"><header><div class="brand">%s</div><div class="hint">Обмен файлами</div></header>`, html.EscapeString(name), title, publicSheet+l.Style.sheet(), class, heading)
}

func publicPageEnd(w io.Writer) {
	fmt.Fprint(w, `</section><footer>Открывайте файлы только от знакомых отправителей.</footer></main></body></html>`)
}
