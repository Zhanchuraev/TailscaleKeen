package main

// No third-party assets. The tab remembers only a random local seed, never a
// link, password, filename or file bytes. Re-selecting a folder in that tab
// re-derives the transfer keys and checks the already confirmed block chain.
const linkUploadBatchPage = `<!doctype html><html lang="ru"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Передать файлы · TailscaleKeen</title>
<style nonce="@nonce">
:root{color-scheme:light dark;--bg:#f4f7fb;--paper:#fff;--line:#dce4ef;--fg:#142941;--sub:#53687d;--action:#006cae;--hover:#eef6ff;--err:#af271f;font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}
@media(prefers-color-scheme:dark){:root{--bg:#101823;--paper:#192535;--line:#314158;--fg:#f0f6ff;--sub:#a9bdd2;--action:#75c5ff;--hover:#213349;--err:#ffa7a0}}
*{box-sizing:border-box}[hidden]{display:none!important}body{margin:0;color:var(--fg);background:var(--bg)}main{max-width:680px;margin:6vh auto;padding:0 20px;overflow-wrap:anywhere}
header{display:flex;align-items:center;gap:8px;font-size:16px;font-weight:650;margin-bottom:20px}header svg{color:var(--action);width:28px;height:28px}
section{padding:26px 30px;background:var(--paper);border:1px solid var(--line);border-radius:18px;box-shadow:0 6px 26px #173a6609}
h1{font-size:25px;line-height:1.2;letter-spacing:-.4px;margin:0}p{margin:6px 0;color:var(--sub)}
.actions{display:flex;flex-wrap:wrap;gap:10px;margin-top:18px}
button{color:var(--action);background:var(--hover);border:1px solid transparent;border-radius:9px;min-height:44px;padding:10px 16px;font:inherit;font-weight:600;cursor:pointer}
button:focus-visible,button:hover{border-color:currentColor}button:disabled{opacity:.55;cursor:default}
.primary{color:white;background:#006fbb;flex:1}
progress{display:block;width:100%;height:8px;accent-color:#008bc5;margin:16px 0}
#queue{max-height:18rem;overflow:auto;list-style:none;padding:0;margin:18px 0}
li{display:flex;align-items:center;justify-content:space-between;gap:16px;padding:10px 0;border-bottom:1px solid var(--line)}
li span{color:var(--sub);font-variant-numeric:tabular-nums;flex:none}
li[data-ok] span{color:var(--action)}
#status{margin-top:12px}#status.error{color:var(--err)}
footer{color:var(--sub);padding:16px 4px 36px;font-size:13px}
@media(max-width:500px){main{margin:0 auto;padding:20px 12px}section{padding:18px 16px}h1{font-size:22px}.actions button{width:100%}li{font-size:14px;gap:9px}}
</style></head>
<body><main><header><svg aria-hidden="true" viewBox="0 0 28 28" fill="currentColor"><circle cx="5" cy="5" r="3.3"/><circle cx="14" cy="5" r="3.3"/><circle cx="23" cy="5" r="3.3"/><path d="M1.7 14a3.3 3.3 0 0 1 3.3-3.3h18a3.3 3.3 0 0 1 0 6.6H5A3.3 3.3 0 0 1 1.7 14"/><circle cx="14" cy="23" r="3.3"/></svg>TailscaleKeen</header>
<section><h1>Передать файлы</h1><p id="info"></p>
<input id="files" type="file" multiple hidden><input id="folder" type="file" webkitdirectory multiple hidden>
<div class="actions"><button id="choose">Выбрать файлы</button><button id="tree">Выбрать папку</button></div>
<ul id="queue" hidden></ul><strong id="summary"></strong>
<progress id="progress" max="1" value="0" aria-label="Передано" hidden></progress>
<div class="actions"><button id="send" class="primary" disabled>Отправить</button><button id="pause" hidden>Пауза</button><button id="stop" hidden>Отменить</button></div>
<p role="status" id="status"></p><noscript>Для загрузки нужен JavaScript.</noscript></section>
<footer>Имена и вложенные папки сохраняются. Пустые папки не передаются. При обрыве нажмите «Продолжить» в этой вкладке в течение часа. После обновления страницы выберите те же файлы.</footer>
</main><script nonce="@nonce">
(()=>{
'use strict';
const ui={};for(const el of document.querySelectorAll('main [id]'))ui[el.id]=el;
const en=!navigator.language.toLowerCase().startsWith('ru'),t=(ru,eng)=>en?eng:ru;
if(en){
 document.documentElement.lang='en';document.title='Send files · TailscaleKeen';
 document.querySelector('h1').textContent='Send files';
 document.querySelector('footer').textContent='Names and nested folders are preserved. Empty directories are skipped. After an interruption choose Resume in this tab within one hour. If you refresh the page, select the same files again.';
 ui.choose.textContent='Choose files';ui.tree.textContent='Choose folder';ui.send.textContent='Send';
 ui.pause.textContent='Pause';ui.stop.textContent='Cancel';ui.progress.setAttribute('aria-label','Transferred');
}
const chunk=@chunk, max=@limit*1048576, cap=@maxFiles;
let remaining=@remaining, jobs=[],busy=false,paused=false;
const fmt=new Intl.NumberFormat(en?'en':'ru',{maximumFractionDigits:1});
function bytes(n){
 let i=0;while(n>=1024&&i<3){n/=1024;i++;}
 return fmt.format(n)+' '+(en?['B','KiB','MiB','GiB']:['Б','КиБ','МиБ','ГиБ'])[i];
}
function say(text,error=false){ui.status.textContent=text;ui.status.className=error?'error':'';}
function controls(){
 ui.info.textContent=t('Осталось файлов · ','Files left · ')+remaining+t(', до ',', up to ')+bytes(max)+t(' каждый.',' each.');
 ui.files.disabled=ui.choose.disabled=ui.tree.disabled=ui.folder.disabled=busy||!remaining||paused;
 ui.send.disabled=busy||!jobs.some(j=>!j.done);
 ui.send.textContent=paused?t('Продолжить','Resume'):t('Отправить','Send');
 ui.pause.disabled=false;ui.pause.hidden=!busy;ui.stop.hidden=busy||!paused;
 ui.queue.hidden=!jobs.length;ui.progress.hidden=!jobs.length;
}
function progress(job,label){
 job.badge.textContent=label;
 if(job.done)job.row.dataset.ok='';
 const total=jobs.reduce((n,j)=>n+j.file.size,0),sent=jobs.reduce((n,j)=>n+j.loaded,0);
 const count=jobs.filter(j=>j.done).length;
 ui.progress.value=total?sent/total:count/jobs.length;
 ui.summary.textContent=t('Готово · ','Sent · ')+count+' / '+jobs.length+' · '+bytes(sent)+' / '+bytes(total);
}
const encoder=new TextEncoder(),hex=b=>Array.from(new Uint8Array(b),n=>n.toString(16).padStart(2,'0')).join('');
const sha=async data=>new Uint8Array(await crypto.subtle.digest('SHA-256',data));
let seed='';
try{seed=sessionStorage.getItem('tsk-upload-tab')||'';}catch{}
if(!/^[a-f0-9]{64}$/.test(seed)){
 seed=hex(crypto.getRandomValues(new Uint8Array(32)));
 try{sessionStorage.setItem('tsk-upload-tab',seed);}catch{}
}
const coded=raw=>btoa(String.fromCharCode(...raw)).replace(/\+/g,'-').replace(/\//g,'_').replace(/=+$/,'');
const invalidPath=t('Недопустимое имя или служебный файл · ','Unsupported or reserved name · ');
const retryText=t('Передача прервана. Нажмите «Продолжить».','Transfer interrupted. Choose Resume.');
const countText=t('Проверьте количество файлов.','Check the file count.');
const forbidden=new Set('lost+found $recycle.bin entware opkg opt tailscale-panel tailscalekeen tailscaled.state tailscale xray xkeen zerotier-one id_rsa id_ed25519 authorized_keys shadow passwd credentials credentials.json auth.json wp-config.php'.split(' '));
function valid(s){
 return s&&s.trim()===s&&encoder.encode(s).length<=255&&!s.startsWith('.')&&!s.endsWith('.')&&!/[\\:*?"<>|\p{Cc}\p{Cf}]/u.test(s)&&
  !forbidden.has(s.toLowerCase())&&s.toLowerCase()!=='system volume information'&&!/\.(partial|deleted|pem|key|p12|pfx|ovpn|conf|dpapi|kdbx|env|jks|ppk|sql|sqlite|sqlite3|db|bak|php|asp|aspx|cgi|sh)$/i.test(s);
}
function select(input){
 const files=Array.from(input.files);input.value='';
 if(!files.length||busy||paused)return;
 jobs=[];ui.queue.replaceChildren();ui.summary.textContent='';controls();say('');
 if(!crypto.subtle)return say(t('Откройте ссылку по HTTPS.','Open the HTTPS link.'),true);
 if(files.length>cap)return say(countText,true);
 const names=new Set(),pending=[];
 for(const file of files){
  const name=file.webkitRelativePath||file.name,parts=name.split('/'),raw=encoder.encode(name);
  if(parts.length>=32||!parts.every(valid)||raw.length>2048||names.has(name))return say(invalidPath+name,true);
  if(file.size>max)return say(t('Слишком большой файл · ','File too large · ')+name,true);
  names.add(name);
  const row=document.createElement('li'),title=document.createElement('bdi'),badge=document.createElement('span');
  title.textContent=name;badge.textContent=bytes(file.size);row.append(title,badge);
  pending.push({file,name,label:coded(raw),row,badge,key:'',done:false,loaded:0});
 }
 jobs=pending;ui.queue.append(...jobs.map(j=>j.row));
 controls();progress(jobs[0],bytes(jobs[0].file.size));
}
ui.tree.hidden=!('webkitdirectory' in ui.folder);
ui.choose.onclick=()=>ui.files.click();ui.tree.onclick=()=>ui.folder.click();
ui.files.onchange=()=>select(ui.files);ui.folder.onchange=()=>select(ui.folder);
const requests=new Set();
function post(job,op,offset=0,body=null){
 return new Promise(resolve=>{
  const r=new XMLHttpRequest();
  r.open('POST',location.pathname);
  r.setRequestHeader('Content-Type','application/octet-stream');
  r.setRequestHeader('X-TSK-Upload',op);r.setRequestHeader('X-TSK-Key',job.key);
  r.setRequestHeader('X-TSK-Name',job.label);r.setRequestHeader('X-TSK-Size',String(job.file.size));r.setRequestHeader('X-TSK-Offset',String(offset));
  if(body)r.upload.onprogress=e=>{
   if(!e.lengthComputable)return;
   job.loaded=Math.min(job.file.size,offset+e.loaded);
   progress(job,Math.floor(job.loaded*100/Math.max(1,job.file.size))+'%');
  };
  r.onloadend=()=>{requests.delete(r);resolve({status:r.status,text:r.responseText})};
  r.timeout=1800000;
  requests.add(r);r.send(body);
 });
}
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
async function request(job,op,offset,body){
 for(let attempt=0;;attempt++){
  if(paused&&op!=='cancel')throw Error(retryText);
  const response=await post(job,op,offset,body);
  const code=response.status;
  if(code===429&&attempt<3){await sleep(700*(attempt+1));continue}
  if(code===401||code===404)throw Error(t('Ссылка недоступна или срок истёк.','Link unavailable or expired.'));
  if(code===413)throw Error(t('Прокси отклонил размер блока.','The proxy rejected the block size.'));
  if(code===507)throw Error(t('На накопителе получателя недостаточно места.','Not enough space on the receiving drive.'));
  if(code===409)throw Error(t('Проверьте соединение и имя. Существующие файлы не заменяются.','Check connection and name. Existing files are never replaced.'));
  if(code<200||code>=300)throw Error(retryText);
  return response;
 }
}
async function inspect(job){
 if(job.done)return;
 if(!job.key)job.key=hex(await sha(encoder.encode(JSON.stringify([seed,location.pathname,job.name,job.file.size,job.file.lastModified]))));
 const response=await request(job,'status');
 const info=JSON.parse(response.text);
 if(Number.isSafeInteger(info.remaining))remaining=Math.min(remaining,info.remaining);
 if(!Number.isSafeInteger(info.offset)||info.offset<0||info.offset>job.file.size||(!info.done&&info.offset%chunk!==0)||info.done&&info.offset!==job.file.size)throw Error(retryText);
 if(info.offset>0){
  let chain=new Uint8Array(32);
  for(let offset=0;offset<info.offset;offset+=chunk){
   if(paused)throw Error(retryText);
   progress(job,t('Проверка · ','Checking · ')+Math.floor(100*offset/info.offset)+'%');
   const pair=new Uint8Array(64);pair.set(chain);
   pair.set(await sha(await job.file.slice(offset,offset+chunk).arrayBuffer()),32);
   chain=await sha(pair);
  }
  if(hex(chain)!==info.proof)throw Error(t('Файл изменился. Отмените незавершённую передачу.','File changed. Cancel the incomplete transfer.'));
 }
 job.done=!!info.done;job.loaded=info.offset;
 progress(job,job.done?t('Готово','Done'):bytes(job.file.size));
}
async function upload(job){
 while(!job.done){
  const offset=job.loaded,blob=job.file.slice(offset,offset+chunk);
  const response=await request(job,'chunk',offset,blob);
  const end=offset+blob.size;
  if(response.status!==(end===job.file.size?201:204))throw Error(retryText);
  job.loaded=end;
  if(end===job.file.size){
   job.done=true;remaining=Math.max(0,remaining-1);progress(job,t('Готово','Done'));
  }else progress(job,Math.floor(100*end/job.file.size)+'%');
 }
}
async function workers(work){
 const order=work===upload?[...jobs].sort((a,b)=>Number(b.loaded>0)-Number(a.loaded>0)):jobs;
 let at=0,problem;
 async function run(){
  while(!problem&&!paused&&at<jobs.length){
   const job=order[at++];
   if(job.done)continue;
   try{await work(job)}catch(err){
    if(!problem){problem=err;for(const r of requests)r.abort()}
    progress(job,t('Остановлено','Stopped'));
   }
  }
 }
 await Promise.all([run(),run()]);
 if(problem)throw problem;
}
ui.send.onclick=async()=>{
 if(busy||!jobs.length)return;
 busy=true;paused=false;controls();say(t('Проверяем файлы…','Checking files…'));
 try{
  // Resolve old receipts before checking the count, so selecting the same
  // folder after a reload does not require unused slots for completed files.
  await workers(inspect);
  if(!paused){
   if(jobs.filter(j=>!j.done).length>remaining)throw Error(countText);
   say(t('Передача…','Sending…'));await workers(upload);
  }
  if(!paused)say(t('Получатель подтвердил все файлы.','All files confirmed by the recipient.'));
 }catch(err){
  if(!paused)say(err instanceof SyntaxError?retryText:err.message||retryText,true);
  paused=jobs.some(j=>!j.done);
 }finally{busy=false;controls()}
};
ui.pause.onclick=()=>{
 paused=true;ui.pause.disabled=true;
 for(const r of requests)r.abort();
 say(t('Приостановлено. Не закрывайте вкладку.','Paused. Keep this tab open.'));
};
ui.stop.onclick=async()=>{
 if(busy||!paused)return;
 busy=true;ui.stop.disabled=true;ui.send.disabled=true;
 let failed=false;
 for(const j of jobs)if(j.key&&!j.done)try{await request(j,'cancel')}catch{failed=true}
 jobs=[];ui.queue.replaceChildren();ui.summary.textContent='';busy=false;paused=false;ui.stop.disabled=false;
 say(failed?t('Отмена не подтверждена. Временные данные удалятся автоматически.','Cancellation unconfirmed. Partial files expire automatically.'):t('Незавершённые загрузки отменены.','Incomplete uploads cancelled.'),failed);
 controls();
};
controls();
})();
</script></html>`
