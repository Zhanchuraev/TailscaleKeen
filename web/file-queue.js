'use strict';

// Files are held in this tab only. Jobs keep the original recipient and profile
// even when the form changes or another section of the panel is opened.
const fileQueue=(()=>{
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const busy=job=>job.status==='waiting'||job.status==='active';
 const owns=job=>jobs.includes(job);
 const retryable=job=>job.status==='error'||job.status==='cancelled'||job.status==='paused';
 const profileUnknown=()=>t('Не удалось проверить профиль Tailscale. Обновите список.','Could not verify the Tailscale profile. Refresh the list.');
 const profileChanged=()=>t('Профиль Tailscale изменился. Выберите получателя и файлы заново.','The Tailscale profile changed. Select the recipient and files again.');
 let tab='taildrop',revision=null,target='',selection=[],tracked=null,jobs=[],sequence=0;
 let refreshForm,disposePicker,ready=false,scopeEpoch=0;

 function view(){
  return intro(uiText("Файлы"),'')+
  `<div class="serve-tabs" role="group" aria-label="${uiText("Файлы")}">
   <button type="button" data-file-tab="taildrop">Taildrop</button>
   <button type="button" data-file-tab="usb">${t('Файловый менеджер','File manager')}</button>
   <button type="button" data-file-tab="taildrive">${t('Сетевой диск','Network drive')}</button>
   <button type="button" data-file-tab="public">${t('Публичные ссылки','Public links')}</button>
  </div><div id="file-content"></div>`;
 }
 let pendingExchange=false;
 function openExchange(){
  if(session.role!=='owner'||location.hash==='#files')return;
  pendingExchange=true;
  // The main navigation guard may decline to discard unsaved cloud settings.
  window.addEventListener('hashchange',()=>{if(location.hash!=='#files')pendingExchange=false},{once:true});
  location.hash='files';
 }
 function bind(){
  const root=$('#file-content'),buttons=$$('[data-file-tab]');
  const sectionFor=name=>name==='public'?publicLinks:name==='usb'?usbManager:name==='taildrive'?taildrive:null;
  function open(next,draft,exchange=false){
   if(tab!=='taildrop'&&next!==tab){
    if(settingsEditors.get('files')?.changed()&&!window.confirm(tab==='usb'?t('Прервать операцию с USB? Перед повтором проверьте результат.','Stop the USB operation? Check its result before retrying.'):t('Сбросить изменения в правиле?','Discard changes to this rule?')))return;
    sectionFor(tab).reset();
   }
   closePicker();
   refreshForm=null;
   tab=next;
   for(const b of buttons)b.setAttribute('aria-pressed',String(b.dataset.fileTab===tab));
   const section=sectionFor(tab);
   root.innerHTML=section?section.render():dropView();
   decorateFields(root);
   if(tab==='usb')void section.bind(root,selection=>open(selection.webdav?'taildrive':'public',selection),false,exchange);
   else if(section)void section.bind(root,draft);
   else bindDrop(root);
  }
  for(const b of buttons)b.onclick=()=>{if(b.dataset.fileTab!==tab)open(b.dataset.fileTab)};
  const initial=new URLSearchParams(location.search).get('tab');
  if(location.hash==='#files'&&['usb','public'].includes(initial)){
   const url=new URL(location.href);
   url.searchParams.delete('tab');
   history.replaceState(history.state,'',url);
   tab=initial;
  }
  const exchange=pendingExchange&&session.role==='owner';
  pendingExchange=false;
  if(exchange)tab='usb';
  open(tab,null,exchange);
 }
 function closePicker(){
  disposePicker?.();
  disposePicker=null;
  const pane=$('#drop-usb');
  if(pane){pane.hidden=true;pane.replaceChildren()}
 }
 function clearJobs(){
  scopeEpoch++;
  const old=jobs;
  jobs=[];selection=[];tracked=null;target='';revision=null;ready=false;
  window.removeEventListener('beforeunload',leave);
  for(const job of old)job.xhr?.abort();
  closePicker();
 }
 // Keep in-flight requests bound to their original profile. Only the server
 // can report the outcome. Queued work needs explicit consent after a gap.
 function pauseJobs(){
  scopeEpoch++;
  ready=false;
  for(const job of jobs)if(job.status==='waiting')job.status='paused';
 }
 function reset(){
  refreshForm=null;
  clearJobs();
  tab='taildrop';
  if(typeof taildrive!=='undefined')taildrive.reset?.();
  if(typeof publicLinks!=='undefined')publicLinks.reset();
  if(typeof usbManager!=='undefined')usbManager.reset();
 }
 function leave(e){
  e.preventDefault();
  e.returnValue=true;
 }
 function dropView(){
  return `<div class="drop-layout">
   <section class="surface drop-inbox" aria-labelledby="drop-title">
    <div class="section-heading"><h2 id="drop-title">${uiText("Входящие")} <span class="pill" id="drop-count" hidden></span></h2>
    <button type="button" id="drop-refresh">${uiText("Обновить")}</button></div>
    <div id="drop-dir" hidden><code dir="ltr"></code><button type="button" class="icon-button" aria-label="${uiText("Скопировать путь")}" title="${uiText("Скопировать путь")}">${icon('copy')}</button></div>
    <div id="drop-list" aria-live="polite">${uiText("Загружаю входящие…")}</div>
    <div id="drop-usb" hidden></div>
    <p class="muted small">${t('После скачивания, пересылки или копирования на USB оригинал остаётся во входящих.','The original stays in the inbox after a download, forward or copy to USB.')}</p>
   </section>
   <section class="surface drop-out" aria-labelledby="drop-send-title">
    <h2 id="drop-send-title">${t('Отправить файлы','Send files')}</h2>
    <form id="drop-send">
     <label>${uiText("Получатель")}<select id="drop-target" required disabled></select></label>
     <p id="drop-target-note" class="muted small"></p>
     <input type="file" id="drop-file" multiple hidden>
     <div class="drop-choice"><button type="button" id="drop-pick">${t('Выбрать файлы','Select files')}</button>
      <span id="drop-filename" dir="auto"></span>
      <button type="button" class="icon-button" id="drop-clear" aria-label="${uiText("Снять выбор файла")}" hidden>${icon('close')}</button></div>
     <p class="muted small">${t('До 2 ГиБ на файл. Одновременно идут две передачи. До завершения оставьте вкладку открытой.','Up to 2 GiB per file. Two transfers run at a time. Keep this browser tab open until they finish.')}</p>
     <div class="form-actions"><button class="primary" type="submit" disabled>${uiText("Отправить")}</button></div>
     <div id="drop-result" role="status"></div>
    </form>
   </section>
  </div>
  <section id="drop-queue" class="surface" aria-labelledby="drop-queue-title" hidden>
   <div class="section-heading">
    <h2 id="drop-queue-title">${t('Очередь передач','Transfer queue')} <span class="pill" id="drop-total"></span></h2>
    <button type="button" id="drop-clean">${t('Убрать завершённые','Clear completed')}</button>
   </div>
   <p id="drop-pause" class="note warn" role="status" hidden></p>
   <div id="drop-jobs" role="list"></div>
   <div id="drop-summary" class="muted small" role="status"></div>
  </section>`;
 }
 function report(text='',error=false){
  const result=$('#drop-result');
  if(result){result.classList.toggle('error',error);result.textContent=text}
 }
 function paintProgress(job){
  const row=$('#drop-job-'+job.id);
  if(!row)return;
  const bar=$('progress',row),annotation=$('[data-progress]',row);
  const loaded=job.loaded;
  if(loaded==null){
   bar.removeAttribute('value');
   annotation.textContent=job.save?t('Копирование на USB…','Copying to USB…'):uiText("Ожидаю подтверждения получателя…");
  }else{
   bar.value=Math.floor(100*loaded/Math.max(1,job.size));
   const speed=loaded/Math.max(.001,(performance.now()-job.started)/1000);
   annotation.textContent=t('На роутер','To router')+' · '+bar.value+'% · '+bytes(speed)+t('/с','/s');
  }
 }
 function paint(){
  refreshForm?.();
  const section=$('#drop-queue');
  if(!section)return;
  section.hidden=!jobs.length;
  $('#drop-total').textContent=jobs.length;
  $('#drop-clean').disabled=!jobs.some(j=>j.status==='done');
  const list=$('#drop-jobs');
  const active=list.contains(document.activeElement)?document.activeElement:null;
  const focused=active?.closest('[data-drop-job]');
  const notice=$('#drop-pause');
  notice.hidden=!jobs.some(job=>job.status==='paused');
  if(!notice.hidden)notice.textContent=ready?t('Профиль подтверждён. Продолжите нужные передачи по одной.','Profile verified. Resume the transfers you want individually.'):t('Очередь на паузе. Обновите входящие для проверки профиля.','Queue paused. Refresh the inbox to verify the profile.');
  const labels={waiting:t('В очереди','Queued'),paused:t('На паузе','Paused'),done:t('Готово','Completed'),error:t('Ошибка','Failed'),cancelled:t('Отменено','Cancelled')};
  const rows=new Map([...list.children].map(row=>[Number(row.dataset.dropJob),row]));
  for(const j of jobs){
   let row=rows.get(j.id);
   if(!row){
    row=document.createElement('div');
    row.id='drop-job-'+j.id;
    row.dataset.dropJob=j.id;
    row.setAttribute('role','listitem');
    list.append(row);
   }
   rows.delete(j.id);
   // Preserve the buttons and progress indicators of unrelated jobs.
   const showError=!!j.error&&tracked!==j;
   if(row.dataset.state===j.status&&row.dataset.detail===String(showError)){
    const retry=$('[data-retry]',row);
    if(retry)retry.disabled=!ready;
    continue;
   }
   row.dataset.state=j.status;
   row.dataset.detail=String(showError);
   row.innerHTML=`<div><bdi>${E(j.name)}</bdi><small>${bytes(j.size)} · <bdi>${E(j.label)}</bdi></small></div>
    <div>${j.status==='active'?`<progress max="100" aria-label="${uiText("Ход передачи")} · ${E(j.name)}"></progress><small data-progress></small>`:
      `<span>${labels[j.status]}</span>${showError?`<small>${E(j.error)}</small>`:''}`}</div>
    <div class="actions" role="group" aria-label="${E(j.name)} · ${E(j.label)}">${busy(j)?`<button type="button" data-cancel>${uiText("Отменить передачу")}</button>`:
      `${retryable(j)?`<button type="button" data-retry ${ready?'':'disabled'}>${j.status==='paused'?t('Продолжить','Resume'):t('Повторить','Retry')}</button>`:''}
       <button type="button" data-remove>${t('Убрать','Remove')}</button>`}</div>`;
   if(j.status==='active')paintProgress(j);
  }
  for(const row of rows.values())row.remove();
  const summary=$('#drop-summary');
  const counts=Object.entries({...labels,active:t('В процессе','In progress')}).map(([key,title])=>{
   const count=jobs.filter(j=>j.status===key).length;
   return count?title+' '+count:'';
  }).filter(Boolean).join(' · ');
  if(summary.textContent!==counts)summary.textContent=counts;
  if(focused&&!active.isConnected)(focused.isConnected&&$('button:not(:disabled)',focused)||$('#drop-pick')).focus({preventScroll:true});
 }
 function enqueue(file,destination){
  const job={...file,...destination,id:++sequence,revision,status:'waiting'};
  jobs.push(job);
  return job;
 }
 function pump(){
  const running=jobs.filter(j=>j.status==='active');
  for(const j of jobs){
   if(!ready||running.length>=2)break;
   if(j.status!=='waiting'||j.revision!==revision||!session.authenticated)continue;
   if(j.save&&running.some(other=>other.save))continue;
   if(running.some(other=>other.target===j.target&&other.name.toLowerCase()===j.name.toLowerCase()))continue;
   running.push(j);
   transmit(j);
  }
  if(jobs.some(job=>busy(job)||job.status==='paused'))window.addEventListener('beforeunload',leave);
  else window.removeEventListener('beforeunload',leave);
  paint();
 }
 function transmit(job){
  const {name,size,target,upload,save}=job;
  const xhr=job.xhr=new XMLHttpRequest();
  job.status='active';
  job.started=performance.now();
  job.loaded=upload?0:null;
  const current=()=>owns(job)&&job.xhr===xhr;
  function finish(error,cancelled=false){
   if(!current())return;
   job.xhr=null;job.error=error;
   job.status=cancelled?'cancelled':error?'error':'done';
   if(!error)delete job.upload;
   if(tracked===job){
    if(!error)tracked=null;
    report(error||uiText("Файл отправлен.")+' '+name,!!error);
   }
   pump();
  }
  const failure=save?t('Проверьте папку на накопителе перед повтором.','Check the destination on the drive before retrying.'):uiText("Получатель не подтвердил передачу. Проверьте входящие перед повтором.");
  xhr.onload=()=>{
   if(!current())return;
   if(xhr.status===401){
    reset();
    if(session.authenticated){session.authenticated=false;void boot()}
    return;
   }
   const error=xhr.response?.error;
   if(xhr.status===409&&xhr.response?.scope==='changed'){
    clearJobs();
    $('#drop-refresh')?.click();
    paint();
    report(profileChanged(),true);
    return;
   }
   // Older panels also returned 409 for a failed profile lookup. Require a
   // fresh listing to distinguish that from an actual change of account.
   const legacyMismatch=xhr.status===409&&error==='Профиль Tailscale изменился. Обновите список файлов и заново выберите получателя.';
   if(xhr.response?.scope==='unavailable'||legacyMismatch){
    pauseJobs();
    job.xhr=null;
    job.status='paused';
    pump();
    if(legacyMismatch)$('#drop-refresh')?.click();
    return;
   }
   finish(xhr.status===200&&xhr.response?.ok===true?'':panelMessage(error)||failure);
  };
  xhr.onerror=xhr.ontimeout=()=>finish(failure);
  xhr.onabort=()=>finish(save?failure:uiText("Передача прервана. Проверьте входящие получателя."),true);
  try{
   const params=new URLSearchParams({target,name,size});
   if(job.revision)params.set('revision',job.revision);
   xhr.open('POST','/api/taildrop/'+(save?'save':(upload?'send':'forward')+'?'+params));
   xhr.responseType='json';
   xhr.timeout=30*60*1000;
   xhr.setRequestHeader('X-CSRF-Token',session.csrf);
   xhr.setRequestHeader('Content-Type',save?'application/json':'application/octet-stream');
   if(upload){
    xhr.upload.onprogress=e=>{
     if(!current()||!e.lengthComputable)return;
     job.loaded=e.loaded;paintProgress(job);
    };
    xhr.upload.onload=()=>{if(current()){job.loaded=null;paintProgress(job)}};
   }
   xhr.send(save?JSON.stringify({name,size,...save,revision:job.revision}):upload||null);
  }catch{queueMicrotask(()=>finish(failure))}
 }

 function openUSB(file){
  closePicker();
  const pane=$('#drop-usb'),draft={kind:'folder',purpose:'save',volume:'',path:''};
  pane.hidden=false;
  pane.innerHTML=`<h3>${t('Сохранить на USB','Save to USB')}</h3>
   <p><bdi>${E(file.name)}</bdi> · ${bytes(file.size)}</p>
   <div data-picker></div>
   <div class="form-actions"><button class="primary" data-save disabled>${t('Сохранить копию','Save a copy')}</button>
   <button data-close>${t('Отмена','Cancel')}</button></div>`;
  const save=$('[data-save]',pane);
  $('[data-close]',pane).onclick=closePicker;
  disposePicker=shareUSB.bind($('[data-picker]',pane),draft,()=>{
   save.disabled=!draft.volume||!draft.path;
  });
  save.onclick=()=>{
   if(!ready||!revision||!draft.volume||!draft.path||!save.isConnected)return;
   const {volume,path}=draft;
   const label='USB · '+$('[data-usb=volume]',pane).selectedOptions[0].text+' / '+path;
   enqueue(file,{save:{volume,path},label});
   closePicker();
   pump();
   $('#drop-queue').scrollIntoView({block:'nearest'});
  };
  pane.scrollIntoView({block:'nearest'});
 }

 function bindDrop(root){
  const form=$('#drop-send'),select=$('#drop-target'),input=$('#drop-file'),list=$('#drop-list');
  const refresh=$('#drop-refresh'),dir=$('#drop-dir'),count=$('#drop-count'),note=$('#drop-target-note');
  let limit=2**31;
  refreshForm=()=>{
   if(!form.isConnected)return;
   const files=tracked?[tracked]:selection;
   const names=files.map(f=>f.name).join(', ');
   $('#drop-filename').textContent=files.length>1?t('Файлов','Files')+' · '+files.length+' · '+bytes(files.reduce((sum,f)=>sum+f.size,0)):names;
   $('#drop-filename').title=names;
   $('#drop-clear').hidden=!files.length;
   select.disabled=!ready||select.options.length<2;
   $('button[type=submit]',form).disabled=select.disabled||!select.value||!files.length||files.some(f=>f.size>limit)||(tracked&&!retryable(tracked));
   if(tracked?.error)report(tracked.error,true);
  };
  function choose(files){
   selection=files;
   tracked=null;
   input.value='';
   const big=files.some(f=>f.size>limit);
   report(big?uiText("Максимальный размер отправляемого файла — 2 ГиБ."):'',big);
   paint();
  }
  function addIncoming(f){
   const row=document.createElement('div');row.className='drop-row';
   row.innerHTML=`<div><bdi>${E(f.name)}</bdi><small>${bytes(f.size)}</small></div>
    <div class="actions"><a class="button" download>${uiText("Скачать")}</a>
    <button type="button" data-forward>${uiText("Переслать")}</button>
    ${revision?`<button type="button" data-save-usb>${t('На USB','Save to USB')}</button>`:''}</div>`;
   const params=new URLSearchParams({name:f.name,size:f.size});
   if(revision)params.set('revision',revision);
   $('a',row).href='/api/taildrop/download?'+params;
   $('[data-forward]',row).onclick=()=>{
    choose([{name:f.name,size:f.size}]);
    form.scrollIntoView({block:'nearest'});
    if(!select.disabled)select.focus({preventScroll:true});
   };
   if(revision)$('[data-save-usb]',row).onclick=()=>openUSB({name:f.name,size:f.size});
   list.append(row);
  }
  async function load(){
   const epoch=scopeEpoch;
   ready=false;
   closePicker();
   refresh.disabled=true;
   list.textContent=uiText("Загружаю входящие…");
   count.hidden=dir.hidden=true;
   paint();
   try{
    const info=await api('/api/taildrop');
    if(!form.isConnected)return;
    if(epoch!==scopeEpoch){list.textContent=profileUnknown();return}
    const legacy=info.revision===undefined&&/^v?1\.([0-9]|[12][0-9]|3[0-3])\./.test(session.version);
    const next=legacy?'':info.revision;
    if(!legacy&&(typeof next!=='string'||!/^[a-f0-9]{64}$/.test(next)))throw Error(profileUnknown());
    if(revision!==null&&revision!==next){
     clearJobs();
     report(profileChanged(),true);
    }
    const targets=info.targets||[],files=info.files||[];
    limit=info.limit||2**31;
    select.replaceChildren(new Option(uiText("Выберите устройство"),''));
    for(const p of targets)select.add(new Option(p.name+' · '+p.ip,p.id));
    if(!targets.some(p=>String(p.id)===target))target='';
    select.value=target;
    note.textContent=info.targets_error?uiText("Не удалось обновить список получателей."):targets.length?uiText("В списке только ваши устройства в сети с поддержкой Taildrop."):uiText("Нет доступных получателей. Подключите второе устройство к Tailscale.");
    revision=next;ready=true;
    dir.hidden=!info.path;
    $('code',dir).textContent=info.path||'';
    count.hidden=!!info.inbox_error;count.textContent=files.length;
    list.replaceChildren();
    if(info.inbox_error)list.textContent=uiText("Не удалось открыть входящие Taildrop. Проверьте подключение Tailscale.");
    else if(!files.length)list.textContent=uiText("Входящих файлов пока нет.");
    else for(const f of files)addIncoming(f);
    if(selection.some(p=>!p.upload&&!files.some(f=>f.name===p.name&&f.size===p.size))){
     selection=[];
     report(uiText("Файл изменился или отсутствует. Обновите входящие."),true);
    }
   }catch(e){
    if(form.isConnected){
     if(epoch===scopeEpoch)pauseJobs();
     list.textContent=e.message||profileUnknown();
    }
   }finally{
    if(form.isConnected){refresh.disabled=false;pump()}
   }
  }
  refresh.onclick=load;
  $('#drop-dir button').onclick=async e=>{
   const el=e.currentTarget.previousElementSibling,text=el.textContent;
   try{
    if(window.isSecureContext&&navigator.clipboard?.writeText)await navigator.clipboard.writeText(text);
    else copySelection(text,el);
    toast(uiText("Путь скопирован"));
   }catch{toast(uiText("Выделите и скопируйте путь вручную."),true)}
  };
  $('#drop-pick').onclick=()=>input.click();
  input.onchange=()=>{
   if(input.files.length)choose(Array.from(input.files,upload=>({name:upload.name,size:upload.size,upload})));
  };
  $('#drop-clear').onclick=()=>choose([]);
  select.onchange=()=>{
   target=select.value;
   if(tracked&&tracked.target!==target)choose([]);
   else refreshForm();
  };
  function remove(done){
   jobs=jobs.filter(j=>!done(j));
   if(tracked&&!owns(tracked))tracked=null;
   if(!tracked)report();
   paint();
  }
  function retry(job){
   if(!ready||!retryable(job))return;
   job.status='waiting';job.error='';
   if(job===tracked)report();
   pump();
  }
  $('#drop-clean').onclick=()=>remove(job=>job.status==='done');
  $('#drop-jobs').onclick=e=>{
   const button=e.target.closest('button');
   if(!button)return;
   const job=jobs.find(j=>j.id===Number(button.closest('[data-drop-job]').dataset.dropJob));
   if(!job)return;
   if(button.hasAttribute('data-retry'))retry(job);
   if(button.hasAttribute('data-remove')&&!busy(job))remove(j=>j===job);
   if(button.hasAttribute('data-cancel')){
    if(job.xhr)job.xhr.abort();
    else if(job.status==='waiting'){job.status='cancelled';pump()}
   }
  };
  form.onsubmit=e=>{
   e.preventDefault();
   if($('button[type=submit]',form).disabled||!target||!ready)return;
   if(tracked){if(tracked.target===target)retry(tracked);return}
   report();
   const label=select.selectedOptions[0].text;
   const first=sequence+1;
   for(const f of selection){
    const job=enqueue(f,{target,label});
    if(selection.length===1)tracked=job;
   }
   selection=[];
   pump();
   $('#drop-job-'+first)?.scrollIntoView({block:'nearest'});
  };
  void load();
 }
 return {view,bind,reset,openExchange};
})();
