'use strict';

// Only metadata moves through the management panel. The source router
// streams to Taildrop and creates public links using its own listener.
const fleetFiles=(()=>{
 const t=serveText;
 const button=(key,text,cl='')=>`<button type="button" class="${cl}" data-ff="${key}">${text}</button>`;
 const b=(root,key)=>root.querySelector('[data-ff="'+key+'"]');
 const join=(p,n)=>p?p+'/'+n:n;
 const parent=p=>p.split('/').slice(0,-1).join('/');
 const clampName=n=>n&&n===n.trim()&&!/^[.]|[.]$|[\\/:]|\p{Cc}|\p{Cf}/u.test(n)&&new TextEncoder().encode(n).length<=255;
 const titles={
  mkdir:t('Создать папку','New folder'),prepare:t('Создать папку Entware','Set up Entware folder'),
  rename:t('Переименовать','Rename'),move:t('Переместить','Move'),send:t('Отправить через Taildrop','Send via Taildrop'),
  create:t('Создать ссылку','Create link'),revoke:t('Отозвать ссылку','Revoke link'),
  access:t('Доступ по ссылке','Link access'),request:t('Запросить файлы','Request files')
 };
 const loginName=r=>r.username||'file';
 const credentials=(custom,protectedLink=false,upload=false)=>`
  ${custom?`<label>${upload?t('Логин для отправки','Upload username'):t('Логин для скачивания','Download username')}<input data-ff="username" maxlength="64" autocomplete="off" autocapitalize="none" spellcheck="false" placeholder="file"></label>`:''}
  <label>${protectedLink?t('Новый пароль','New password'):t('Пароль','Password')}<input type="password" data-ff="password" autocomplete="new-password" maxlength="128"></label>`;
 const credentialHint=t('Пароль от 8 до 128 байт. Если оставить логин пустым, будет использован file.','Password length is 8 to 128 bytes. Leave the username blank to use file.');
 function readCredentials(area,required){
  const username=b(area,'username')?.value||'',password=b(area,'password').value;
  const size=s=>new TextEncoder().encode(s).length;
  if(username&&(!/^[\p{L}\p{Nd}_.@+-]+$/u.test(username)||size(username)>64))return {error:t('Логин до 64 байт. Допустимы буквы, цифры и . _ @ + -','Use up to 64 bytes for the username. Letters, digits and . _ @ + - are allowed.')};
  if((required||password)&&(size(password)<8||size(password)>128))return {error:t('Пароль должен занимать от 8 до 128 байт.','Password must be 8–128 bytes.')};
  return {username,password};
 }
 const failed=t('Запрос отклонён. Проверьте права и обновите список.','Request denied. Check permissions and refresh the list.');
 const unknown=t('Результат не подтверждён. Перед повтором обновите список.','Result not confirmed. Refresh the list before trying again.');
 const uncertain=t('Доставка не подтверждена. Перед повтором проверьте входящие получателя.','Delivery unconfirmed. Check the recipient’s inbox before trying again.');
 const waiting=t('Запрашиваю данные…','Loading…');
 const sending=t('Идёт передача через Taildrop…','Sending via Taildrop…');
 const format=node=>[node.name,node.ip].filter(Boolean).join(' · ');
 function mount(root,{node,peers=[],call,alive,publications=false,advanced=false}){
  if(!node.extras?.files){root.textContent=t('Нет доступа к файлам.','File access is disabled.');return}
  const publish=!!node.extras.publish;
  const requests=advanced&&publish&&node.extras.requests,options=advanced&&publish&&node.extras.linkOptions,replicas=advanced&&publish&&node.extras.replicas;
  const links=(p,upload=false)=>upload?call(p,'file-requests'):call(p);
  const copies=t('Копии на VPS','VPS copies');
  const saveText=t('Изменения сохранены.','Changes saved.');
  root.innerHTML=`<section id="usb-manager">
   <div class="section-heading"><h2>${t('Файлы USB','USB files')}</h2><div class="actions">
    ${replicas?button('replicas',copies):''}
    ${publish?button('tab',t('Публичные ссылки','Public links')):''}
    ${button('refresh',icon('refresh')+t('Обновить','Refresh'))}</div></div>
   <div role="status" data-ff="notice" hidden></div>
   <div data-ff="delivery" role="status" hidden></div>
   <div data-ff="body"></div><dialog aria-labelledby="ff-title"></dialog>
  </section>`;
  const panel=root.querySelector('#usb-manager'),content=b(panel,'body'),dialog=panel.querySelector('dialog'),notice=b(panel,'notice');
  let disposed=false;
  const current=()=>!disposed&&panel.isConnected&&alive();
  const selectors=()=>current()&&dialog.open;
  let volume='',dir='',offset=0,mode=publications&&publish?'links':'usb',turn=0,busy=false,tracking='',timer;
  const say=(text,warn=false,el=notice)=>{el.className=warn?'note warn':'note';el.textContent=text;el.hidden=!text};
  const alert=(text)=>{if(selectors())say(text,true,dialog.querySelector('[role=alert]'))};
  const close=()=>{dialog.close();dialog.replaceChildren()};
  dialog.oncancel=e=>{e.preventDefault();if(!busy)close()};
  const guard=(key,fn)=>{const el=b(content,key);if(el)el.onclick=()=>{if(current()&&!busy&&!dialog.open)fn()}};
  const list=(id,path,page=0)=>call({action:'list',volume:id,path,...(page?{offset:page}:{})});
  const pager=s=>`<div class="fm-pager">${s.offset?button('prev',t('Назад','Previous')):''}${s.truncated?button('next',t('Далее','Next')):''}</div>`;
  const nav=(s,base)=>`<div class="fm-path">${s.path&&s.path!==base?button('up',t('Выше','Up')):''}<bdi dir="ltr">${E('/'+s.path)}</bdi></div>`;
  function bindNav(el,s,fn){
   if(b(el,'up'))b(el,'up').onclick=()=>fn(parent(s.path));
   if(b(el,'prev'))b(el,'prev').onclick=()=>fn(s.path,Math.max(0,s.offset-128));
   if(b(el,'next'))b(el,'next').onclick=()=>fn(s.path,s.next);
  }
  function follow(transfer){
   clearTimeout(timer);
   const id=tracking=transfer.id,el=b(panel,'delivery');
   let delay=1500;
   say(sending,false,el);
   async function poll(){
    if(!current()||tracking!==id)return;
    if(busy||dialog.open){timer=setTimeout(poll,2000);return}
    let result;
    try{result=await call({action:'status',id})}catch{}
    if(!current()||tracking!==id)return;
    if(result?.status==='sending'){
     // Checking a fleet status also revalidates the peers on both routers.
     delay=Math.min(12000,delay*2);timer=setTimeout(poll,delay);return;
    }
    tracking='';
    if(result?.status==='sent')say(t('Получатель подтвердил передачу через Taildrop.','The recipient confirmed the Taildrop transfer.'),false,el);
    else say(result?.status==='failed'?t('Файл не отправлен. Проверьте диск и получателя.','File not sent. Check the drive and recipient.'):uncertain,true,el);
   }
   timer=setTimeout(poll,delay);
  }
  async function load(message=''){
   if(!current()||busy||dialog.open)return;
   const seq=++turn;
   say(message);content.textContent=waiting;
   if(publish)b(panel,'tab').textContent=mode==='usb'?t('Публичные ссылки','Public links'):t('К файлам','Back to files');
   try{
    if(mode==='links'){
     const x=await call({action:'links'});
     if(requests&&current()&&turn===seq){
      const inbox=await links({action:'links'},true);
      if(inbox.revision!==x.revision)throw Error();
      x.links.push(...inbox.links);
     }
     if(current()&&turn===seq)renderLinks(x);
     return;
    }
    let s=await list(volume,dir,offset);
    if(!current()||turn!==seq)return;
    if(!volume&&s.volumes?.length===1){
     volume=s.volumes[0].id;s=await list(volume,'');
    }
    if(!current()||turn!==seq)return;
    if(s.transfer?.id&&tracking!==s.transfer.id)follow(s.transfer);
    renderUSB(s);
   }catch{
    if(!current()||turn!==seq)return;
    say(message||failed,true);
    volume='';dir='';offset=0;
    content.textContent=t('Обновите список для повторного чтения.','Refresh to reload.');
   }
  }
  if(replicas)b(panel,'replicas').onclick=()=>replicaDialog();
  b(panel,'refresh').onclick=()=>load();
  if(publish)b(panel,'tab').onclick=()=>{if(current()&&!busy&&!dialog.open){mode=mode==='usb'?'links':'usb';void load()}};
  function renderUSB(s){
   const disks=s.volumes||[],disk=disks.find(v=>v.id===volume);
   dir=s.path||'';offset=s.offset||0;
   content.innerHTML=`<div class="fm-toolbar"><div class="serve-fields">
    <label>${t('Накопитель USB','USB drive')}<select data-ff="volume" ${disks.length?'':'disabled'}>
     <option value="">${disks.length?t('Выберите накопитель','Select drive'):t('Нет доступных накопителей','No drives available')}</option>
     ${disks.map(v=>`<option value="${E(v.id)}" ${v.id===volume?'selected':''}>${E(v.name)}</option>`).join('')}
    </select></label></div>
    ${disk?button(s.setup?'prepare':'mkdir',s.setup?titles.prepare:titles.mkdir,'primary'):''}
    ${Number.isFinite(s.free)?`<span class="muted small">${t('Свободно','Free')} · ${bytes(s.free)}</span>`:''}</div>`;
   decorateFields(content);
   b(content,'volume').onchange=e=>{volume=e.target.value;dir='';offset=0;void load()};
   if(!disk)return;
   if(s.setup){
    content.insertAdjacentHTML('beforeend',`<p class="note">${t('Для Entware доступна только папка','Only the following folder is available on Entware')} <code>/opt/share/tsk-public</code>.</p>`);
    guard('prepare',()=>prompt('prepare',{}));return;
   }
   const enter=(p,page=0)=>{dir=p;offset=page;void load()};
   const entries=s.entries||[];
   content.insertAdjacentHTML('beforeend',nav(s,disk.base)+`<div class="fm-list">
    ${entries.map((r,i)=>`<div class="fm-row" data-ff-row="${i}"><div class="fm-item"><div>
     ${r.dir?button('open',`<bdi>${E(r.name)}</bdi>`,'text-link'):`<bdi>${E(r.name)}</bdi>`}
     <small class="muted">${r.dir?t('Папка','Folder'):bytes(r.size)}</small></div></div>
     <div class="actions">${r.dir?'':button('send',t('Отправить','Send'),'text-link')}
     ${publish?button('create',titles.create,'text-link'):''}
     ${requests&&r.dir?button('request',titles.request,'text-link'):''}
     ${button('edit',t('Действия','Actions'))}</div></div>`).join('')||`<p class="muted">${t('Папка пуста.','Folder is empty.')}</p>`}</div>`+pager(s)+
    `<p class="muted small">${t('Файл отправляется с выбранного роутера прямо во входящие Taildrop получателя. До 2 ГиБ.','Files go directly from this router to the recipient’s Taildrop inbox. Up to 2 GiB.')}</p>`);
   guard('mkdir',()=>prompt('mkdir',{}));
   bindNav(content,s,enter);
   for(const el of content.querySelectorAll('[data-ff-row]')){
    const r=entries[Number(el.dataset.ffRow)];
    if(r.dir)b(el,'open').onclick=()=>enter(join(dir,r.name));
    for(const action of ['send','create','request','edit']){
     const trigger=b(el,action);
     if(trigger)trigger.onclick=()=>prompt(action,r,disk);
    }
   }
  }
  function renderLinks(s){
   const rows=s.links||[];
   content.innerHTML=`<h3>${t('Публичные ссылки','Public links')} · ${rows.length}</h3>
    <div class="fm-list">${rows.map((r,i)=>`<div class="fm-row" data-ff-link="${i}"><div class="fm-item"><div>
     <bdi>${r.uploadMiB?t('Запрос · ','Request · '):''}${E(r.name)}</bdi><small class="muted">${E(r.domain)} · ${r.protected?t('С паролем, логин','Password protected, username')+' <bdi>'+E(loginName(r))+'</bdi>':t('Без пароля','No password')} · ${r.uploadMiB?t('Получено','Received'):t('Скачиваний','Downloads')} ${E(r.downloads)}${r.limit?' / '+E(r.limit):''}</small>
     ${r.uploadMiB?`<small>${t('На файл до','Up to per file')} ${E(r.uploadMiB)} ${t('МиБ','MiB')}</small>`:''}
     ${r.paused?`<small>${t('На паузе','Paused')}</small>`:''}
     ${r.expires?`<small>${t('Срок действия','Expires')} · ${E(new Date(r.expires*1000).toLocaleString(panelLocale))}</small>`:''}
     ${r.setup==='ready'?`<small>${t('Настройте веб-приложение на этом роутере.','Set up the web application on this router.')}</small>`:''}
     ${r.setup==='conflict'?`<small>${t('Имя или порт заняты. Проверьте веб-приложение.','Domain or port in use. Check the web application.')}</small>`:''}
    </div></div><div class="actions">
    ${r.active&&r.available?button('copy',t('Скопировать','Copy'),'text-link'):`<span class="muted">${r.exhausted?t('Лимит исчерпан','Limit reached'):t('Недоступно','Unavailable')}</span>`}
    ${options&&!r.uploadMiB&&r.active&&r.available&&!r.folder?button('page',t('Ссылка на страницу','Page link'),'text-link'):''}
    ${options&&!r.uploadMiB?button('options',t('Параметры','Settings')):''}
    ${replicas&&!r.uploadMiB&&!r.folder&&r.active&&r.available&&!r.paused&&!r.limit&&!r.expires?button('replica',t('Копия на VPS','VPS copy'),'text-link'):''}
    ${s.linkAccess===true&&!r.uploadMiB&&(!r.expires||r.expires>Date.now()/1000)?button('access',t('Доступ','Access'),'text-link'):''}
    ${button('revoke',t('Отозвать','Revoke'))}</div></div>`).join('')||`<p class="muted">${t('Нет ссылок. Выберите файл или папку на USB.','No links. Select a USB file or folder first.')}</p>`}</div>`;
   for(const el of content.querySelectorAll('[data-ff-link]')){
    const r=rows[Number(el.dataset.ffLink)],copy=b(el,'copy');
    const edit=b(el,'access');
    if(edit)edit.onclick=()=>prompt('access',r,null,s.revision);
    b(el,'revoke').onclick=()=>prompt('revoke',r,null,s.revision);
    if(b(el,'options'))b(el,'options').onclick=()=>configure(r,s.revision);
    if(b(el,'replica'))b(el,'replica').onclick=()=>replicaDialog(r,s.revision);
    for(const copy of [b(el,'copy'),b(el,'page')].filter(Boolean))copy.onclick=async()=>{
     const seq=turn;
     copy.disabled=true;
     try{
      const data=await links({action:'copy',id:r.id,revision:s.revision},!!r.uploadMiB);
      if(!current()||turn!==seq||!el.isConnected)return;
      const link=new URL(data.url);
      if(link.href!==data.url||link.protocol!=='https:'||link.host!==r.domain||link.username||link.password||link.hash||link.search||!(r.uploadMiB?/^\/u\/[a-zA-Z0-9_-]{43}$/:/^\/d\/[a-zA-Z0-9_-]{43}$/).test(link.pathname))throw Error();
      const code=document.createElement('code');
      code.textContent=data.url+(copy.dataset.ff==='page'?'/page':'');
      copy.before(code);
      try{await copyAddress(code.textContent,copy)}finally{code.remove()}
     }catch{if(current()&&turn===seq)say(failed,true)}
     finally{copy.disabled=false}
    };
   }
  }

  function extraBox(title,name){
   if(!current()||busy||dialog.open)return;
   dialog.innerHTML=`<div class="dialog-head"><h2 id="ff-title">${title}</h2></div>
    <p><bdi>${E(format(node))}</bdi> · <bdi>${E(name)}</bdi></p>
    <div data-fm="details">${waiting}</div><div role="alert"></div>
    <div class="dialog-actions">${button('cancel',t('Закрыть','Close'))}</div>`;
   b(dialog,'cancel').onclick=()=>{if(!busy)close()};
   dialog.showModal();
   return dialog.querySelector('[data-fm=details]');
  }
  async function configure(r,revision){
   const area=extraBox(t('Параметры ссылки','Link settings'),r.name);
   if(!area)return;
   const callOption=p=>call({...p,id:r.id,revision},'link-options');
   const submit=async patch=>{
    if(!current()||busy)return;
    busy=true;
    let ok=false;
    try{ok=(await callOption({...patch,confirm:true})).ok}catch{}finally{busy=false}
    if(!current())return;
    if(ok)void load(saveText);
    else say(unknown,true);
   };
   try{
    const x=await callOption({action:'view'});
    if(!selectors()||!area.isConnected)return;
    const cfg={...r,...x,path:r.name};
    area.innerHTML=`<div class="fm-options">
     ${!r.expires||r.expires>Date.now()/1000?button('settings',t('Лимит и доступ','Limit and access')):''}
     ${button('delivery',t('Срок, скорость и пауза','Expiry, speed and pause'))}
     ${button('presentation',t('Страница и докачка','Page and resume'))}
     ${r.protected&&(!r.expires||r.expires>Date.now()/1000)?button('people',t('Пользователи','Users')):''}</div>
     <p class="muted small">${t('Активные скачивания','Active downloads')} · ${x.transfers?.length||0}</p>
     ${(x.transfers||[]).map((v,i)=>`<div class="actions"><bdi>${E(v.login||'—')}</bdi> ${bytes(v.bytes)} / ${bytes(v.size)} · ${bytes(v.speed)}/${t('с','s')}
      ${button('stop-'+i,t('Остановить','Stop'),'text-link')}</div>`).join('')}`;
    for(const k of ['settings','people','presentation','delivery']){
     const bt=b(area,k);
     if(bt)bt.onclick=()=>{
      if(!current()||busy)return;
      close();
      const entry=publicLinks.editors[k];
      if(k==='settings')entry(panel,x,cfg,submit);
      else entry(panel,cfg,submit);
     };
    }
    (x.transfers||[]).forEach((v,i)=>b(area,'stop-'+i).onclick=()=>{
     if(current()&&window.confirm(t('Остановить эту передачу?','Stop this transfer?'))){
      close();void submit({action:'cancel-transfer',transfer:v.id});
     }
    });
   }catch{if(area.isConnected){area.textContent='';alert(failed)}}
  }
  async function replicaDialog(row,revision){
   const area=extraBox(copies,row?.name||t('Управление','Manage'));
   if(!area)return;
   const active=()=>selectors()&&area.isConnected;
   const rpc=p=>call(p,'replicas');
   const until=stamp=>new Date(stamp*1000).toLocaleString(panelLocale);
   let entries=[];
   if(!row){
    try{entries=(await rpc({action:'view'})).copies||[]}catch{if(active()){area.textContent='';alert(failed)}return}
    if(!active())return;
    if(!entries.length){area.textContent=t('Копий пока нет.','No copies yet.');return}
   }
   area.innerHTML=`<form>
    <p class="note warn">${t('Пароль загрузки будет передан выбранному роутеру. Используйте только доверенный роутер и свой сервер tsk-replica.','The selected router receives your publisher password. Use only a trusted router and your own tsk-replica server.')}</p>
    ${row?`<label>${t('Адрес службы HTTPS','Service HTTPS origin')}<input type="url" required name="base" placeholder="https://files.example.org"></label>
     <label>${t('Срок в днях','Days')}<input type="number" min="1" max="30" name="days" required value="7"></label>
     <p class="small">${t('До 8 ГиБ. Файл отправляется по HTTPS и хранится на сервере без дополнительного шифрования. У копии отдельный пароль. Отзыв основной ссылки не удалит копию. При наличии дополнительных логинов или ограничений публикация недоступна.','Up to 8 GiB. HTTPS transfer, no additional encryption at rest. The copy has a separate password and survives revocation of the main link. Extra logins or limits prevent copying.')}</p>`:
     `<label>${t('Копия на VPS','VPS copy')}<select name="item">${entries.map((r,i)=>`<option value="${i}">${E(r.file)} · ${E(r.base)} · ${E(until(r.until))}</option>`).join('')}</select></label>
      <p data-ff="replica-url"></p>`}
    <label>${t('Пароль загрузки VPS','VPS publisher password')}<input type="password" name="password" autocomplete="new-password" minlength="32" maxlength="128" required></label>
    <label class="check-row"><input type="checkbox" required name="confirmed">${row?t('Подтверждаю отправку файла на VPS','Confirm file upload to VPS'):t('Удалить копию с VPS. Оригинал останется на USB.','Delete this copy from the VPS. The USB original stays in place.')}</label>
    <button type="submit" class="primary">${row?t('Создать копию','Create copy'):t('Удалить с VPS','Delete from VPS')}</button></form>`;
   const form=area.querySelector('form'),fields=form.elements;
   if(!row){
    const show=()=>{
     const r=entries[+fields.item.value];
     b(area,'replica-url').textContent=r.verified?r.base+'/tsk-download/'+r.id:t('Получение не подтверждено. Можно повторить удаление.','Upload unconfirmed. You may retry deletion.');
     fields.confirmed.checked=false;fields.password.value='';
    };
    fields.item.onchange=show;show();
   }
   form.oninput=e=>{if(e.target!==fields.confirmed)fields.confirmed.checked=false};
   decorateFields(form);
   form.onsubmit=async e=>{
    e.preventDefault();
    if(!active()||busy||!form.reportValidity())return;
    const password=fields.password.value;
    const req=row?{action:'create',id:row.id,revision,base:fields.base.value,days:+fields.days.value,password,confirm:true}:
     {action:'delete',id:entries[+fields.item.value].id,password,confirm:true};
    fields.password.value='';
    busy=true;b(dialog,'cancel').disabled=true;area.textContent=waiting;
    let clear;
    try{
     let result=await rpc(req);
     if(!active())return;
     if(!row){
      if(!result.ok)throw Error();
      area.textContent=t('Копия удалена.','Copy deleted.');return;
     }
     const job=result.job;
     if(!/^[a-f0-9]{32}$/.test(job))throw Error();
     area.innerHTML=`<p>${t('Файл отправляется с роутера на VPS. Не закрывайте окно, чтобы получить пароль.','Uploading from the router to the VPS. Keep this window open for the password.')}</p>${button('stop-copy',t('Остановить','Stop'))}`;
     const stop=b(area,'stop-copy');
     stop.onclick=()=>{stop.disabled=true;void rpc({action:'stop',job,confirm:true}).catch(()=>{if(active())alert(unknown)})};
     do{
      await new Promise(done=>setTimeout(done,1500));
      if(!active())return;
      result=await rpc({action:'status',job});
     }while(active()&&result.status==='sending');
     if(!active())return;
     const url=new URL(result.url);
     if(url.protocol!=='https:'||url.origin!==new URL(req.base).origin||url.username||url.password||url.search||url.hash||!/^\/tsk-download\/[a-f0-9]{48}$/.test(url.pathname)||result.login!=='file'||!/^[a-f0-9]{48}$/.test(result.password))throw Error();
     area.innerHTML=`<p>${t('Действует до','Expires')} ${E(until(result.until))}</p>
      <p class="note warn">${t('Сохраните пароль в течение двух минут. Повторно показать его нельзя.','Save the password within two minutes. It cannot be shown again.')}</p>
      <textarea readonly rows="5" aria-label="${copies}"></textarea>${button('copy-all',t('Скопировать данные','Copy details'))}`;
     const out=area.querySelector('textarea');
     out.value=[result.url,result.login,result.password].join('\n');
     b(area,'copy-all').onclick=()=>{out.select();void copyAddress(out.value,b(area,'copy-all'))};
     clear=()=>{out.value='';if(active())close()};
     const timeout=setTimeout(clear,120000);
     dialog.addEventListener('close',()=>{clearTimeout(timeout);out.value=''}, {once:true});
    }catch{if(active()){area.textContent='';alert(unknown)}}
    finally{busy=false;if(active())b(dialog,'cancel').disabled=false}
   };
  }
  async function prompt(action,row,disk,revision){
   if(!current()||busy||dialog.open)return;
   const request=action==='request';
   const title=titles[action]||t('Действия','Actions');
   const linkAction=action==='revoke'||action==='access';
   const path=row.name&&!linkAction?join(dir,row.name):dir;
   dialog.innerHTML=`<div class="dialog-head"><h2 id="ff-title">${title}</h2></div>
    <p><bdi>${E(format(node))}</bdi> · <bdi dir="ltr">${E(linkAction?row.domain+' / '+row.name:'/'+path)}</bdi></p>
    <form><div data-fm="details">${waiting}</div><div role="alert"></div><div class="dialog-actions">
     <button class="primary" type="submit" disabled>${title}</button>${button('cancel',t('Отмена','Cancel'))}
    </div></form>`;
   const form=dialog.querySelector('form'),area=form.firstElementChild,submit=form.querySelector('button[type=submit]'),cancel=b(form,'cancel');
   const active=()=>selectors()&&form.isConnected;
   cancel.onclick=()=>{if(!busy)close()};
   dialog.showModal();
   const req={action,volume,path,confirm:true};
   if(row.stamp)req.stamp=row.stamp;
   let selected,targets,origins,removeProtection=false;
   const none=text=>{area.textContent=text;submit.hidden=true};
   try{
    if(action==='edit'){
     area.innerHTML=`<div class="fm-options">${button('rename',titles.rename)}${button('move',titles.move)}</div>`;
     for(const key of ['rename','move'])b(area,key).onclick=()=>{close();void prompt(key,row,disk)};
     submit.hidden=true;return;
    }
    if(action==='move'){
     area.innerHTML='<div data-ff="folders"></div>';
     const box=b(area,'folders');
     let serial=0;
     const browse=async(p,page=0)=>{
      if(!active()||busy)return;
      const seq=++serial;
      submit.disabled=true;
      box.textContent=waiting;
      try{
       const s=await list(volume,p,page);
       if(seq!==serial||!active())return;
       selected=s.path||'';
       const folders=s.entries.filter(x=>x.dir&&join(selected,x.name)!==path);
       box.innerHTML=nav(s,disk.base)+'<div class="fm-folders">'+folders.map((x,i)=>button('dir'+i,E(x.name),'text-link')).join('')+'</div>'+pager(s);
       folders.forEach((x,i)=>b(box,'dir'+i).onclick=()=>browse(join(selected,x.name)));
       bindNav(box,s,browse);
       submit.disabled=selected===dir;
      }catch{if(seq===serial&&active()){box.textContent=failed;submit.disabled=true}}
     };
     void browse(dir);
    }else if(action==='rename'||action==='mkdir'){
     area.innerHTML=`<label>${t('Имя','Name')}<input data-ff="new-name" required maxlength="255" autocomplete="off"></label>`;
     const field=b(area,'new-name');
     field.value=row.name||'';
     field.oninput=()=>{submit.disabled=!clampName(field.value)||field.value===row.name};
     field.focus();field.select();
    }else if(action==='send'){
     if(row.size>2147483648)return none(t('Файл больше 2 ГиБ.','The file exceeds 2 GiB.'));
     const info=await call({action:'targets'});
     if(!active())return;
     req.revision=info.revision;
     targets=info.targets.filter(x=>x.id!==node.id);
     if(!targets.length)return none(t('Нет доступных получателей Taildrop в этом аккаунте.','No eligible Taildrop recipients in this account.'));
     area.innerHTML=`<label>${t('Получатель','Recipient')}<select data-ff="target" required><option value="">${t('Выберите устройство','Select device')}</option>
      ${targets.map((x,i)=>`<option value="${i}">${E(format(x))}${peers.some(v=>v.id===x.id)?t(' · роутер',' · router'):''}</option>`).join('')}
     </select></label><p class="muted">${bytes(row.size)} · ${t('Оригинал останется на USB. После запуска передача продолжится в фоне.','The USB original is kept. Transfer continues in the background.')}</p>`;
     b(area,'target').onchange=e=>{submit.disabled=!e.target.value};
    }else if(action==='create'||request){
     const info=await links({action:'links'},request);
     if(!active())return;
     req.revision=info.revision;
     origins=info.origins;
     if(!origins?.length)return none(t('Настройте домен в разделе «Публичные ссылки» на этом роутере.','Set up a domain in Public links on this router first.'));
     area.innerHTML=`<div class="serve-fields">
      <label>${t('Домен','Domain')}<select data-ff="origin" required>${origins.map((o,i)=>`<option value="${i}">${E(o.domain)} · ${o.mode==='vps'?'VPS':'KeenDNS'}</option>`).join('')}</select></label>
      ${credentials(info.linkAccess===true,false,request)}
      ${request?`<label>${t('Файлов от 1 до 16','Files (1–16)')}<input type="number" min="1" max="16" required value="1" data-ff="count"></label>
       <label>${t('На файл, МиБ','Per file, MiB')}<input type="number" min="1" max="2048" required value="128" data-ff="size"></label>
       <label>${t('Срок до 7 дней','Expiry within 7 days')}<input type="datetime-local" data-ff="expires" required></label>`:`
      <label>${t('Действует до (необязательно)','Expires (optional)')}<input type="datetime-local" data-ff="expires"></label>
      <label>${t('Скачивания (0 — без лимита)','Downloads (0 = unlimited)')}<input type="number" min="0" max="1000000" required data-ff="limit" value="0"></label>`}
     </div><p class="muted small">${request?t('Пароль обязателен.','A password is required.'):t('Пароль необязателен.','Password is optional.')} ${info.linkAccess===true?credentialHint:t('На этой панели логин для скачивания — file. Для выбора логина обновите панель роутера.','This router uses the username file. Update its panel to choose another username.')}</p>
     <div class="note warn">${request?t('Разрешить приём файлов из интернета. Содержимое папки получателю не показывается.','Allow uploads from the internet. Folder contents stay private.'):row.dir?t('Папка станет доступна из интернета по ссылке, включая новые файлы.','This folder, including future files, will be public on the internet via the link.'):t('Файл станет доступен из интернета по ссылке.','This file will be public on the internet via the link.')}
     ${t('Проверьте настройку веб-приложения или прокси на выбранном роутере.','Check that the web app or proxy is configured on the chosen router.')}</div>`;
     if(request){
      b(area,'password').required=true;
      const until=new Date(Date.now()+86400000);
      b(area,'expires').value=new Date(+until-until.getTimezoneOffset()*60000).toISOString().slice(0,16);
     }
     submit.disabled=false;
    }else if(action==='access'){
     area.innerHTML=`<div class="serve-fields">${credentials(true,row.protected)}</div>
      <p class="muted small">${credentialHint} ${row.protected?t('Чтобы изменить только логин, оставьте новый пароль пустым.','Leave the new password blank to change only the username.'):''}</p>
      <p>${t('Адрес ссылки сохранится.','The link URL will stay the same.')}</p>
      ${row.protected?button('remove-password',t('Убрать пароль','Remove password'),'text-link'):''}`;
     const username=b(area,'username'),password=b(area,'password');
     username.value=row.protected?loginName(row):'';
     password.required=!row.protected;
     submit.textContent=row.protected?t('Сохранить','Save'):t('Задать пароль','Set password');
     username.oninput=password.oninput=()=>{
      submit.disabled=!password.value&&(!row.protected||(username.value||'file')===loginName(row));
     };
     if(row.protected)b(area,'remove-password').onclick=()=>{
      if(!active()||busy)return;
      removeProtection=true;
      password.value='';
      area.innerHTML=`<p class="note warn">${t('Любой, у кого есть эта ссылка, сможет скачивать данные без логина и пароля. Адрес ссылки сохранится.','Anyone with this link will be able to download without a username or password. The URL will stay the same.')}</p>`;
      submit.textContent=t('Убрать пароль','Remove password');
      submit.disabled=false;
      cancel.focus();
     };
    }else if(action==='revoke'){
     area.textContent=t('Ссылка перестанет работать. Данные на USB сохранятся.','The link will stop working. Files on the drive will be kept.');
     submit.disabled=false;
    }else if(action==='prepare'){
     area.textContent=t('Создать папку /opt/share/tsk-public на накопителе Entware?','Create /opt/share/tsk-public on the Entware drive?');
     submit.disabled=false;
    }
   }catch{if(active())none(failed);return}
   decorateFields(area);
   form.onsubmit=async e=>{
    e.preventDefault();
    if(!active()||submit.disabled||busy)return;
    let data={...req};
    switch(action){
    case 'rename':case 'mkdir':{
     const name=b(area,'new-name').value;
     if(!clampName(name))return;
     if(action==='rename')Object.assign(data,{action:'move',destination:join(dir,name)});
     else data.name=name;
     break;
    }
    case 'move':data.destination=join(selected,row.name);break;
    case 'send':{
     const target=targets[b(area,'target').value];
     if(!target)return;
     data.target=target.id;break;
    }
    case 'create':case 'request':{
     const o=origins[b(area,'origin').value];
     const expires=b(area,'expires').value;
     if(expires&&!(Date.parse(expires)>Date.now()))return alert(t('Укажите будущее время.','Choose a future expiry time.'));
     if(request&&(!expires||Date.parse(expires)>Date.now()+604800000))return alert(t('Срок запроса не больше 7 дней.','Requests expire in 7 days or less.'));
     const {error,username,password}=readCredentials(area,request);
     if(error)return alert(error);
     if(username&&!password)return alert(t('Задайте пароль или очистите логин.','Set a password or clear the username.'));
     if(username)data.username=username;
     Object.assign(data,{domain:o.domain,port:o.port,password,expires:expires?Math.floor(Date.parse(expires)/1000):0});
     if(request)Object.assign(data,{uploadCount:+b(area,'count').value,uploadMiB:+b(area,'size').value});
     else Object.assign(data,{folder:!!row.dir,limit:+b(area,'limit').value});
     b(area,'password').value='';break;
    }
    case 'access':{
     data={action,id:row.id,revision,confirm:true};
     if(removeProtection)data.access={mode:'remove'};
     else{
      const {error,username,password}=readCredentials(area,!row.protected);
      if(error)return alert(error);
      if(!password&&(username||'file')===loginName(row))return;
      data.access=password?{mode:'set',username:username||'file',password}:{mode:'rename',username:username||'file'};
      b(area,'password').value='';
     }
     break;
    }
    case 'revoke':data={action,id:row.id,revision,confirm:true};break;
    case 'prepare':delete data.path;break;
    default:return;
    }
    busy=true;submit.disabled=cancel.disabled=true;
    let result;
    try{result=await links(data,request||!!row.uploadMiB)}catch{}finally{busy=false}
    if(!active())return;
    close();
    if(!result||!(action==='send'?result.id:result.ok)){
     say(action==='send'?uncertain:unknown,true);return;
    }
    if(action==='send'){follow(result);return}
    if(action==='create'||request)mode='links';
    void load(action==='revoke'?t('Ссылка отозвана.','Link revoked.'):action==='create'?t('Ссылка создана. Проверьте доступ извне.','Link created. Verify external access.'):t('Изменения сохранены.','Changes saved.'));
   };
  }
  void load();
  return {
   changed:()=>current()&&(busy||!!panel.querySelector('dialog[open]')),
   dispose(){disposed=true;clearTimeout(timer);if(dialog.open)close();panel.remove()}
  };
 }
 return {mount};
})();
