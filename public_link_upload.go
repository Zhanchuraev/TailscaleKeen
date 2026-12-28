package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A file request is a separate capability. It never routes through the
// download or folder handlers. The original mode uses opaque file names.
func (l publicLink) uploadName() string {
	if l.UploadMiB <= 0 {
		return ""
	}
	if l.UploadBatch {
		return "incoming-" + l.ID
	}
	if l.Limit > 1 {
		return "incoming-" + l.ID + "-" + strconv.FormatInt(min(l.Limit, l.Downloads+1), 10) + ".bin"
	}
	return "incoming-" + l.ID + ".bin"
}

type uploadThrottle struct {
	mu       sync.Mutex
	start    time.Time
	attempts int
}

func (t *uploadThrottle) allow(now time.Time) bool { return t.permit(now, 8) }
func (t *uploadThrottle) permit(now time.Time, limit int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.start.IsZero() || now.Sub(t.start) >= time.Minute {
		t.start = now
		t.attempts = 0
	}
	if t.attempts >= limit {
		return false
	}
	t.attempts++
	return true
}

func (l publicLink) validUploadRequest(r *http.Request) bool {
	if l.UploadBatch {
		_, ok := l.uploadPart(r)
		return ok
	}
	if l.UploadMiB <= 0 || r.ContentLength <= 0 || r.ContentLength > int64(l.UploadMiB)<<20 || len(r.TransferEncoding) > 0 || len(r.Trailer) > 0 {
		return false
	}
	for _, key := range []string{"Content-Encoding", "Content-Range", "Content-Disposition"} {
		if len(r.Header.Values(key)) != 0 {
			return false
		}
	}
	for key, value := range map[string]string{"Origin": "https://" + l.Domain, "Content-Type": "application/octet-stream", "X-TSK-Upload": "1"} {
		if len(r.Header.Values(key)) != 1 || r.Header.Get(key) != value {
			return false
		}
	}
	return true
}

// No external assets, cookies, file names or credentials in the form. The
// fixed script only submits a raw File after an explicit click. The token
// stays in the address bar and the password stays in HTTP authentication.
func (l publicLink) uploadPage(w http.ResponseWriter, r *http.Request) {
	nonce := randHex(16)
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+nonce+"'; style-src 'nonce-"+nonce+"'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	if r.Method == http.MethodHead {
		return
	}
	page := linkUploadPage
	if l.UploadBatch {
		page = linkUploadBatchPage
	}
	_, _ = io.WriteString(w, strings.NewReplacer("@maxFiles", strconv.FormatInt(l.Limit, 10), "@chunk", strconv.FormatInt(uploadChunkSize, 10), "@nonce", nonce, "@limit", strconv.Itoa(l.UploadMiB), "@remaining", strconv.FormatInt(max(int64(0), l.Limit-l.Downloads), 10)).Replace(page))
}

const linkUploadPage = `<!doctype html><html lang="ru"><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Передать файл · TailscaleKeen</title>
<style nonce="@nonce">
:root{color-scheme:light dark;font:16px/1.5 system-ui,sans-serif}
body{margin:0}main{max-width:28rem;margin:10vh auto;padding:1.5rem}
h1{font-size:1.65rem;line-height:1.2}small{color:#008bc5;font-weight:600}
input,button,progress{display:block;box-sizing:border-box;width:100%;margin:1rem 0;font:inherit}
input{overflow:hidden;padding:.85rem;border:1px solid #8795a5;border-radius:4px}
button{color:white;background:#0079ac;border:0;border-radius:4px;padding:.65rem;cursor:pointer}
button:disabled{opacity:.55;cursor:default}progress{accent-color:#008bc5;height:8px} [hidden]{display:none}
</style><main><small>TailscaleKeen</small><h1>Передать файл</h1>
<p id="info">Осталось файлов · @remaining, до @limit МиБ каждый.</p>
<input id="file" type="file" aria-label="Выберите файл">
<button id="send" disabled>Отправить</button>
<progress id="progress" max="1" value="0" aria-label="Загрузка" hidden></progress>
<p role="status" id="status"></p><noscript>Для загрузки нужен JavaScript.</noscript></main>
<script nonce="@nonce">
'use strict';
const file=document.getElementById('file'),send=document.getElementById('send'),bar=document.getElementById('progress'),out=document.getElementById('status');
const en=!navigator.language.toLowerCase().startsWith('ru'),t=(ru,eng)=>en?eng:ru;
if(en){
 document.documentElement.lang='en';document.title='Send file · TailscaleKeen';
 document.querySelector('h1').textContent='Send a file';
 document.getElementById('info').textContent='One file up to @limit MiB. The link closes after transfer.';
 file.setAttribute('aria-label','Choose file');send.textContent='Send';bar.setAttribute('aria-label','Uploading');
}
let remaining=Number('@remaining');
if(!Number.isInteger(remaining))remaining=1;
function refresh(){
 file.multiple=remaining>1;
 file.disabled=!remaining;
 document.querySelector('h1').textContent=remaining>1?t('Передать файлы','Send files'):t('Передать файл','Send a file');
 document.getElementById('info').textContent=t('Осталось файлов · ','Files left · ')+remaining+t(', до @limit МиБ каждый.',', up to @limit MiB each.');
}
refresh();
const valid=files=>files.length>0&&files.length<=remaining&&files.every(f=>f.size>0&&f.size<=@limit*1048576);
file.onchange=()=>{
 send.disabled=!valid(Array.from(file.files));
 out.textContent=send.disabled?t('Проверьте размер и количество файлов.','Check file sizes and count.'):'';
};
send.onclick=()=>{
 const files=Array.from(file.files);if(send.disabled||!valid(files))return;
 send.disabled=true;file.disabled=true;bar.hidden=false;
 let sent=0;
 function step(){
 const req=new XMLHttpRequest();
 req.open('POST',location.pathname);
 req.setRequestHeader('Content-Type','application/octet-stream');
 req.setRequestHeader('X-TSK-Upload','1');
 req.upload.onprogress=e=>{if(e.lengthComputable){bar.value=(sent+e.loaded/e.total)/files.length;out.textContent=Math.floor(bar.value*100)+'%'}};
 req.onloadend=()=>{
 if(req.status===201){
  remaining--;sent++;
  if(sent<files.length){step();return}
  refresh();
  out.textContent=sent===1?t('Файл передан.','File sent.'):t('Передано файлов · ','Files sent · ')+sent;
 }else{
  out.textContent=t('Приём не подтверждён. Уточните результат у получателя. Передано · ','Upload unconfirmed. Check with the recipient. Files sent · ')+sent;
 }
 bar.hidden=true;file.value='';
 };
 req.send(files[sent]);
 }
 step();
};
</script></html>`

type uploadBody struct {
	io.Reader
	verify   func() bool
	complete bool
}

func (b *uploadBody) Read(buf []byte) (int, error) {
	n, e := b.Reader.Read(buf)
	if e == io.EOF {
		if !b.verify() {
			return 0, io.ErrClosedPipe
		}
		b.complete = true
	}
	return n, e
}

func (s *Service) receivePublicFile(v usbVolume, root *os.File, h *linkServer, g *linkGrant, w http.ResponseWriter, r *http.Request, caller func(linkOrigin, *http.Request) bool) {
	l := g.link
	if s.fleet.files == nil || !l.validUploadRequest(r) {
		http.NotFound(w, r)
		return
	}
	deadline := time.Now().Add(dropTimeout)
	if expires := time.Unix(l.Expires, 0); expires.Before(deadline) {
		deadline = expires
	}
	ctx, cancel := context.WithDeadline(r.Context(), deadline)
	defer cancel()
	revoke := context.AfterFunc(g.ctx, cancel)
	defer revoke()
	ctrl := http.NewResponseController(w)
	_ = ctrl.SetReadDeadline(deadline)
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = ctrl.SetReadDeadline(time.Now())
		close(done)
	})
	defer func() {
		if !stop() {
			<-done
		}
	}()
	body := &uploadBody{Reader: r.Body, verify: func() bool { return ctx.Err() == nil && caller(h.origin, r) }}
	// copyUSBNew checks this under shares.mu before writing and before the
	// no-replace rename. Charge exactly once, only after the body reached EOF.
	// Persist first so loss of power cannot grant a second write.
	locked := false
	defer func() {
		if locked {
			s.profileGate.RUnlock()
		}
	}()
	allowed := func() bool {
		if ctx.Err() != nil || g.ctx.Err() != nil || l.expired() || h.grant(l.Token) != g || l.spent(g.count.Load()) ||
			s.existingShareConflict(l.file()) || !s.fleet.files.drivePrivate(v, l.Path) {
			return false
		}
		current, e := l.open([]usbVolume{v})
		if e != nil {
			return false
		}
		defer current.Close()
		if !usbSameObject(root, current) {
			return false
		}
		if !body.complete {
			return true
		}
		locked = s.usbCommitGuard(ctx)
		return locked && s.reserveLinkLocked(g)
	}
	l.Downloads = g.count.Load()
	if e := s.writeUSBNew(ctx, v, l.Path, l.uploadName(), r.ContentLength, body, allowed); e != nil {
		http.Error(w, "Upload not confirmed", http.StatusConflict)
		return
	}
	if g.traffic != nil {
		g.traffic.Add(r.ContentLength)
	}
	w.WriteHeader(http.StatusCreated)
}
