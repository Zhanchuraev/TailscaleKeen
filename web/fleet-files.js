'use strict';

// Only metadata moves through the management panel. The source router
// streams to Taildrop or to the selected USB peer and serves its own links.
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
 const incoming=r=>r.uploadBatch===true||!!r.uploadMiB;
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
 async function copyPublished(url,row,copy,page=false){
  const link=new URL(url);
  if(link.href!==url||link.protocol!=='https:'||link.host!==row.domain||link.username||link.password||link.hash||link.search||!(incoming(row)?/^\/u\/[a-zA-Z0-9_-]{43}$/:/^\/d\/[a-zA-Z0-9_-]{43}$/).test(link.pathname))throw Error();
  const code=document.createElement('code');
  code.textContent=url+(page?'/page':'');
  copy.before(code);
  try{await copyAddress(code.textContent,copy)}finally{code.remove()}
 }
 function mount(root,{node,peers=[],call,alive,publications=false,advanced=false,initial={},drag,peerCall,showFolder,fleetOnly=false}){
  if(!node.extras?.files){root.textContent=t('Нет доступа к файлам.','File access is disabled.');return}
  const publish=!!node.extras.publish;
  const requests=advanced&&publish&&node.extras.requests,options=advanced&&publish&&node.extras.linkOptions,replicas=advanced&&publish&&node.extras.replicas;
  const links=(p,upload=false)=>upload?call(p,'file-requests'):call(p);
  const copies=t('Копии на VPS','VPS copies');
  const linkLabel=fleetOnly?t('Ссылки роутера','Router links'):t('Публичные ссылки','Public links');
  const saveText=t('Изменения сохранены.','Changes saved.');
  const receivers=peerCall?peers.filter(p=>p.id!==node.id):[];
  const usbTitle=t('Копировать на USB','Copy to USB');
  const canCopy=r=>receivers.length>0&&(r.dir||Number.isSafeInteger(r.size)&&r.size>=0&&r.size<=2**40);
  root.innerHTML=`<section id="usb-manager">
   <div class="section-heading"><h2>${fleetOnly?'<bdi>'+E(node.name||node.ip)+'</bdi>':t('Файлы USB','USB files')}</h2><div class="actions">
    ${replicas?button('replicas',copies):''}
    ${publish?button('tab',linkLabel):''}
    ${button('refresh',icon('refresh')+t('Обновить','Refresh'))}</div></div>
   <div role="status" data-ff="notice" hidden></div>
   <div data-ff="delivery" role="status" hidden></div>
   <div data-ff="usb-job" class="ff-copy-job" role="status" hidden></div>
   <div data-ff="body"></div><dialog aria-labelledby="ff-title"></dialog>
  </section>`;
  const panel=root.querySelector('#usb-manager'),content=b(panel,'body'),dialog=panel.querySelector('dialog'),notice=b(panel,'notice');
  let disposed=false,copyTrack,copyTimer;
  const current=()=>!disposed&&panel.isConnected&&alive();
  const selectors=()=>current()&&dialog.open;
  let volume=initial.volume||'',dir=initial.path||'',offset=initial.offset||0,focus=initial.stamp||initial.link||'',mode=publications&&publish?'links':'usb',turn=0,busy=false,tracking='',timer;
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
  function followUSB(receiver,job,destination){
   if(!receiver||!job?.id)return;
   const box=b(panel,'usb-job'),track=copyTrack={id:job.id};
   const active=()=>current()&&copyTrack===track;
   const denied=t('Проверьте доступ «USB и Taildrop» на обоих роутерах. Получателю нужен доступ к источнику.','Check USB and Taildrop permissions on both routers. The recipient needs access to the source.');
   const status={
    partial:t('Копирование завершено с пропусками.','Copy finished with skipped items.'),copied:t('Копирование завершено.','Copy complete.'),stopped:t('Копирование остановлено.','Copy stopped.'),
    denied,exists:t('Такое имя уже занято.','This name is already in use.'),full:t('Недостаточно места на накопителе.','Not enough space on the drive.'),
    failed:t('Копирование прервано. Проверьте соединение, права и файлы на диске.','Copy failed. Check connectivity, permissions and files on the drive.')
   };
   clearTimeout(copyTimer);
   box.hidden=false;
   box.innerHTML=`<div><strong><bdi>${E(format(receiver))}</bdi></strong> <span data-ff="progress"></span></div><div class="actions"></div>`;
   const progress=b(box,'progress'),actions=box.querySelector('.actions');
   function finish(result){
    if(!active())return;
    copyTrack=null;
    progress.textContent=Object.hasOwn(status,result)?status[result]:unknown;
    box.classList.toggle('warn',result!=='copied');
    actions.replaceChildren();
    if(destination&&(result==='copied'||result==='partial')){
     actions.innerHTML=button('show-copy',t('Открыть папку','Open folder'),'text-link');
     b(actions,'show-copy').onclick=()=>showFolder(receiver,destination);
    }
   }
   function draw(x){
    if(!active())return;
    if(x?.id!==track.id||x.status!=='copying')return finish(x?.id===track.id?x.status:'unknown');
    const size=x.total>0?' / '+bytes(x.total):'';
    progress.textContent=t('Копирование на USB','Copying to USB')+' · '+bytes(x.received||0)+size;
    box.classList.remove('warn');
    copyTimer=setTimeout(poll,3000);
   }
   async function poll(){
    if(!active())return;
    if(busy||dialog.open){copyTimer=setTimeout(poll,2500);return}
    try{draw(await peerCall(receiver,{action:'usb-copy-status',id:track.id}))}catch{finish('unknown')}
   }
   actions.innerHTML=button('stop-copy',t('Остановить','Stop'),'text-link');
   b(actions,'stop-copy').onclick=async()=>{
    if(!active()||busy||dialog.open)return;
    busy=true;clearTimeout(copyTimer);
    try{
     const reply=await peerCall(receiver,{action:'usb-copy-stop',id:track.id,confirm:true});
     if(active()){actions.replaceChildren();draw(reply)}
    }catch{finish('unknown')}finally{busy=false}
   };
   draw(job);
  }

  function copyUSB(row,disk,preset,group=null){
   if(!canCopy(row)||preset&&!receivers.includes(preset)||!current()||busy||dialog.open||volume!==disk.id)return;
   if(copyTrack){say(t('Дождитесь завершения текущего копирования.','Wait for the current copy to finish.'),true);return}
   const rows=group||[row];
   if(group&&(group.length<2||group.length>8||group.some(x=>x.dir||!canCopy(x))))return;
   const items=rows.map(x=>({volume:disk.id,path:join(dir,x.name),stamp:x.stamp,directory:!!x.dir,size:x.dir?0:x.size}));
   const total=items.reduce((sum,x)=>sum+x.size,0);
   const area=extraBox(usbTitle,group?t('Файлов','Files')+' · '+items.length:'/'+items[0].path);
   if(!area)return;
   const active=()=>selectors()&&area.isConnected;
   const cancel=b(dialog,'cancel');
   cancel.textContent=t('Отмена','Cancel');
   cancel.insertAdjacentHTML('beforebegin',button('confirm-copy',t('Копировать','Copy'),'primary'));
   const submit=b(dialog,'confirm-copy');
   submit.disabled=true;
   area.innerHTML=`<div class="serve-fields">
    <label>${t('Роутер назначения','Destination router')}<select data-ff="receiver">
     <option value="">${t('Выберите роутер','Select router')}</option>
     ${receivers.map((x,i)=>`<option value="${i}" ${x===preset?'selected':''}>${E(format(x))}</option>`).join('')}
    </select></label>
    <label>${t('Накопитель USB','USB drive')}<select data-ff="destination" disabled><option value="">—</option></select></label></div>
    <div data-ff="folders"></div><div data-ff="copy-summary" class="ff-copy-summary" hidden></div>
    <p class="muted small">${row.dir?t('До 512 видимых элементов, всего до 1 ТиБ. Скрытые и служебные файлы пропускаются.','Up to 512 visible items and 1 TiB total. Hidden and system files are skipped.'):bytes(total)}
     ${group?t('До двух одновременных передач. Порядок можно изменить в разделе «Очереди».','Up to two concurrent transfers. Change the order under Queues.'):''}
     ${t('Оригинал сохранится. Совпадающие имена не заменяются. Получателю нужен доступ «USB и Taildrop» на исходном роутере.','The original stays in place. Existing names are never replaced. The source must grant USB and Taildrop access to the recipient.')}</p>`;
   const receiver=b(area,'receiver'),drive=b(area,'destination'),folders=b(area,'folders'),review=b(area,'copy-summary');
   let serial=0,selection=null;
   const reset=()=>{
    selection=null;submit.disabled=true;review.hidden=true;folders.replaceChildren();
    dialog.querySelector('[role=alert]').replaceChildren();return ++serial;
   };
   async function browse(p='',page=0){
    if(!active()||busy)return;
    const seq=reset(),target=receivers[receiver.value],id=drive.value;
    if(!id||!target)return;
    folders.textContent=waiting;
    try{
     const s=await peerCall(target,{action:'list',volume:id,path:p,...(page?{offset:page}:{})});
     if(!active()||seq!==serial)return;
     const dest=s.volumes.find(x=>x.id===id);
     if(!dest||s.path!==(p||dest.base||'')||!s.directory_stamp||!Array.isArray(s.entries))throw Error();
     const dirs=s.entries.filter(x=>x.dir);
     folders.innerHTML=nav(s,dest.base)+'<div class="fm-folders">'+dirs.map((x,i)=>button('dir'+i,E(x.name),'text-link')).join('')+'</div>'+pager(s);
     dirs.forEach((x,i)=>b(folders,'dir'+i).onclick=()=>browse(join(s.path,x.name)));
     bindNav(folders,s,browse);
     review.innerHTML=`<strong>${t('Куда сохранить','Save as')}</strong><bdi>${E(format(target))} · ${E(dest.name)}</bdi>
      ${rows.map((entry,i)=>`<bdi dir="ltr">${group?(i+1)+'. ':''}${E('/'+join(s.path,entry.name))}</bdi>`).join('')}${Number.isFinite(s.free)?`<small>${t('Свободно','Free')} · ${bytes(s.free)}</small>`:''}`;
     review.hidden=false;
     if(s.entries.some(x=>rows.some(r=>r.name===x.name)))return alert(t('Такое имя уже занято. Выберите другую папку.','This name is already in use. Choose another folder.'));
     if(!row.dir&&Number.isFinite(s.free)&&s.free<total)return alert(t('Недостаточно места.','Not enough free space.'));
     selection={target,volume:id,path:s.path,stamp:s.directory_stamp};
     submit.disabled=false;
    }catch{if(active()&&seq===serial)folders.textContent=failed}
   }
   async function select(){
    if(!active()||busy)return;
    const seq=reset(),target=receivers[receiver.value];
    drive.disabled=true;drive.innerHTML='<option value="">—</option>';
    if(!target)return;
    folders.textContent=waiting;
    try{
     const s=await peerCall(target,{action:'list',volume:'',path:''});
     if(!active()||seq!==serial)return;
     folders.textContent='';
     if(!s.volumes?.length)return alert(t('Нет доступных накопителей.','No drives available.'));
     drive.innerHTML=`<option value="">${t('Выберите накопитель','Select drive')}</option>`+s.volumes.map(x=>`<option value="${E(x.id)}">${E(x.name)}</option>`).join('');
     drive.disabled=false;
     if(s.volumes.length===1){drive.value=s.volumes[0].id;void browse()}
    }catch{if(active()&&seq===serial)folders.textContent=failed}
   }
   drive.onchange=()=>void browse();
   receiver.onchange=()=>void select();
   submit.onclick=async()=>{
    if(!active()||busy||copyTrack||!selection||submit.disabled)return;
    const {target,volume:id,path,stamp}=selection;
    if(target!==receivers[receiver.value]||id!==drive.value)return;
    busy=true;submit.disabled=cancel.disabled=receiver.disabled=drive.disabled=true;
    let result;
    try{result=await peerCall(target,{...(group?{action:'usb-copy-batch',items}:{action:'usb-copy',item:items[0]}),source:node.id,volume:id,path,stamp,confirm:true})}
    catch{}finally{busy=false}
    if(!active())return;
    close();
    if(result?.id)followUSB(target,result,{volume:id,path});
    else say(unknown,true);
   };
   if(preset)void select();
   decorateFields(area);
  }

  async function load(message=''){
   if(!current()||busy||dialog.open)return;
   const seq=++turn;
   say(message);content.textContent=waiting;
   if(publish)b(panel,'tab').textContent=mode==='usb'?linkLabel:t('К файлам','Back to files');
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
    if(s.usbCopy?.id&&!copyTrack&&peerCall)followUSB(peers.find(p=>p.id===node.id),s.usbCopy);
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
   const multiple=entries.filter(x=>!x.dir&&canCopy(x)).length>1;
   content.insertAdjacentHTML('beforeend',nav(s,disk.base)+(multiple?`<div class="actions"><label class="fm-resume"><input type="checkbox" data-ff="select-batch">${t('Выбрать файлы','Select files')}</label>
     <button type="button" class="primary" data-ff="batch-copy" hidden disabled>${usbTitle}</button></div>`:'')+`<div class="fm-list">
    ${entries.map((r,i)=>`<div class="fm-row" data-ff-row="${i}"><div class="fm-item">${multiple&&!r.dir&&canCopy(r)?`<label class="fm-resume" hidden><input type="checkbox" data-ff="batch-file" data-index="${i}" aria-label="${E(r.name)}"></label>`:''}<div>
     ${r.dir?button('open',`<bdi>${E(r.name)}</bdi>`,'text-link'):`<bdi>${E(r.name)}</bdi>`}
     <small class="muted">${r.dir?t('Папка','Folder'):bytes(r.size)}</small></div></div>
     <div class="actions">${r.dir||fleetOnly&&(peers.length<2||r.size>2147483648)?'':button('send',fleetOnly?'Taildrop':t('Отправить','Send'),'text-link')}
     ${canCopy(r)?button('copy-usb',usbTitle,'text-link'):''}
     ${publish?button('create',titles.create,'text-link'):''}
     ${requests&&r.dir?button('request',titles.request,'text-link'):''}
     ${button('edit',t('Действия','Actions'))}</div></div>`).join('')||`<p class="muted">${t('Папка пуста.','Folder is empty.')}</p>`}</div>`+pager(s)+
    (fleetOnly?'':`<p class="muted small">${t('Файл отправляется с выбранного роутера прямо во входящие Taildrop получателя. До 2 ГиБ.','Files go directly from this router to the recipient’s Taildrop inbox. Up to 2 GiB.')}</p>`));
   guard('mkdir',()=>prompt('mkdir',{}));
   bindNav(content,s,enter);
   if(multiple){
    const select=b(content,'select-batch'),send=b(content,'batch-copy'),inputs=[...content.querySelectorAll('[data-ff=batch-file]')];
    const chosen=()=>inputs.filter(x=>x.checked).map(x=>entries[Number(x.dataset.index)]);
    const update=()=>{
     if(!select.checked)for(const x of inputs)x.checked=false;
     const count=chosen().length;
     for(const x of inputs){x.closest('label').hidden=!select.checked;x.disabled=count>=8&&!x.checked}
     send.hidden=!select.checked;send.disabled=count<2||count>8;
     send.textContent=usbTitle+' · '+count+' / 8';
    };
    select.onchange=update;
    for(const x of inputs)x.onchange=update;
    send.onclick=()=>{const group=chosen();if(!send.disabled&&select.checked)copyUSB(group[0],disk,undefined,group)};
   }
   for(const el of content.querySelectorAll('[data-ff-row]')){
    const r=entries[Number(el.dataset.ffRow)];
    if(r.dir)b(el,'open').onclick=()=>enter(join(dir,r.name));
    if(canCopy(r))b(el,'copy-usb').onclick=()=>copyUSB(r,disk);
    if(drag&&canCopy(r)){
     const path=dir;
     el.draggable=true;
     el.ondragstart=event=>drag(event,target=>{
      if(!current()||!el.isConnected||path!==dir||volume!==disk.id||busy||dialog.open)return;
      if(r.dir||r.size>2147483648)copyUSB(r,disk,target);
      else void prompt('send',r,disk,null,target);
     });
    }
    if(focus&&focus===r.stamp)highlight(el);
    for(const action of ['send','create','request','edit']){
     const trigger=b(el,action);
     if(trigger)trigger.onclick=()=>prompt(action,r,disk);
    }
   }
   if(focus){focus='';say(t('Файл изменился или перемещён. Повторите поиск.','The file changed or moved. Search again.'),true)}
  }
  function highlight(el){
   focus='';el.classList.add('ff-highlight');el.tabIndex=-1;el.focus({preventScroll:true});el.scrollIntoView({block:'nearest'});
  }
  function renderLinks(s){
   const rows=s.links||[];
   content.innerHTML=`<h3>${t('Публичные ссылки','Public links')} · ${rows.length}</h3>
    <div class="fm-list">${rows.map((r,i)=>`<div class="fm-row" data-ff-link="${i}"><div class="fm-item"><div>
     <bdi>${incoming(r)?t('Запрос · ','Request · '):''}${E(r.name)}</bdi><small class="muted">${E(r.domain)} · ${r.protected?t('С паролем, логин','Password protected, username')+' <bdi>'+E(loginName(r))+'</bdi>':t('Без пароля','No password')} · ${incoming(r)?t('Получено','Received'):t('Скачиваний','Downloads')} ${E(r.downloads)}${r.limit?' / '+E(r.limit):''}</small>
     ${r.uploadMiB?`<small>${r.uploadBatch?t('Приём частями · ','Chunked upload · '):''}${t('На файл до','Up to per file')} ${E(r.uploadMiB)} ${t('МиБ','MiB')}</small>`:''}
     ${r.paused?`<small>${t('На паузе','Paused')}</small>`:''}
     ${r.expires?`<small>${t('Срок действия','Expires')} · ${E(new Date(r.expires*1000).toLocaleString(panelLocale))}</small>`:''}
     ${r.setup==='ready'?`<small>${t('Настройте веб-приложение на этом роутере.','Set up the web application on this router.')}</small>`:''}
     ${r.setup==='conflict'?`<small>${t('Имя или порт заняты. Проверьте веб-приложение.','Domain or port in use. Check the web application.')}</small>`:''}
    </div></div><div class="actions">
    ${r.active&&r.available?button('copy',t('Скопировать','Copy'),'text-link'):`<span class="muted">${r.exhausted?t('Лимит исчерпан','Limit reached'):t('Недоступно','Unavailable')}</span>`}
    ${options&&!incoming(r)&&r.active&&r.available&&!r.folder?button('page',t('Ссылка на страницу','Page link'),'text-link'):''}
    ${options&&!incoming(r)?button('options',t('Параметры','Settings')):''}
    ${replicas&&!incoming(r)&&!r.folder&&r.active&&r.available&&!r.paused&&!r.limit&&!r.expires?button('replica',t('Копия на VPS','VPS copy'),'text-link'):''}
    ${s.linkAccess===true&&!incoming(r)&&(!r.expires||r.expires>Date.now()/1000)?button('access',t('Доступ','Access'),'text-link'):''}
    ${button('revoke',t('Отозвать','Revoke'))}</div></div>`).join('')||`<p class="muted">${t('Нет ссылок. Выберите файл или папку на USB.','No links. Select a USB file or folder first.')}</p>`}</div>`;
   for(const el of content.querySelectorAll('[data-ff-link]')){
    const r=rows[Number(el.dataset.ffLink)],copy=b(el,'copy');
    if(focus&&focus===r.id)highlight(el);
    const edit=b(el,'access');
    if(edit)edit.onclick=()=>prompt('access',r,null,s.revision);
    b(el,'revoke').onclick=()=>prompt('revoke',r,null,s.revision);
    if(b(el,'options'))b(el,'options').onclick=()=>configure(r,s.revision);
    if(b(el,'replica'))b(el,'replica').onclick=()=>replicaDialog(r,s.revision);
    for(const copy of [b(el,'copy'),b(el,'page')].filter(Boolean))copy.onclick=async()=>{
     const seq=turn;
     copy.disabled=true;
     try{
      const data=await links({action:'copy',id:r.id,revision:s.revision},incoming(r));
      if(!current()||turn!==seq||!el.isConnected)return;
      await copyPublished(data.url,r,copy,copy.dataset.ff==='page');
     }catch{if(current()&&turn===seq)say(failed,true)}
     finally{copy.disabled=false}
    };
   }
   if(focus){focus='';say(t('Ссылка больше недоступна. Обновите каталог.','This link is no longer available. Refresh the catalog.'),true)}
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
   const until=stamp=>stamp===0?t('Бессрочно','No expiry'):new Date(stamp*1000).toLocaleString(panelLocale);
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
     <p class="small">${t('До 64 ГиБ с tsk-replica 11.5 или новее, до 8 ГиБ с ранними версиями. Файл отправляется по HTTPS и хранится на сервере без дополнительного шифрования. У копии отдельный пароль. Отзыв основной ссылки не удалит копию. При наличии дополнительных логинов или ограничений публикация недоступна.','Up to 64 GiB with tsk-replica 11.5 or later, 8 GiB on older servers. HTTPS transfer, no additional encryption at rest. The copy has a separate password and survives revocation of the main link. Extra logins or limits prevent copying.')}</p>`:
     `<label>${t('Копия на VPS','VPS copy')}<select name="item">${entries.map((r,i)=>`<option value="${i}">${E(r.file)} · ${E(r.base)} · ${E(until(r.until))}</option>`).join('')}</select></label>
      <p data-ff="replica-url"></p>`}
    <label>${t('Пароль загрузки VPS','VPS publisher password')}<input type="password" name="password" autocomplete="new-password" minlength="32" maxlength="128" required></label>
    <label class="check-row"><input type="checkbox" required name="confirmed">${row?t('Подтверждаю отправку файла на VPS','Confirm file upload to VPS'):t('Удалить копию с VPS. Оригинал останется на USB.','Delete this copy from the VPS. The USB original stays in place.')}</label>
    <button type="submit" class="primary">${row?t('Создать копию','Create copy'):t('Удалить с VPS','Delete from VPS')}</button></form>`;
   const form=area.querySelector('form'),fields=form.elements;
   if(!row){
    const show=()=>{
     const r=entries[+fields.namedItem('item').value];
     const live=r.verified===true&&!r.pending&&!r.cloudPending&&!r.trashUntil&&Number.isSafeInteger(r.until)&&(r.until===0||r.until>Date.now()/1000);
     b(area,'replica-url').textContent=live?r.base+'/tsk-download/'+r.id+(r.folder||r.catalog?'?browse=1':''):
      r.cloudPending?t('Проверьте доступ в разделе «Облако» на этом роутере.','Verify access in Cloud on this router.'):
      r.trashUntil?t('В корзине до ','In trash until ')+until(r.trashUntil):
      t('Передача не подтверждена или срок истёк.','Unconfirmed or expired.');
     fields.confirmed.checked=false;fields.password.value='';
    };
    fields.namedItem('item').onchange=show;show();
   }
   form.oninput=e=>{if(e.target!==fields.confirmed)fields.confirmed.checked=false};
   decorateFields(form);
   form.onsubmit=async e=>{
    e.preventDefault();
    if(!active()||busy||!form.reportValidity())return;
    const password=fields.password.value;
    const req=row?{action:'create',id:row.id,revision,base:fields.base.value,days:+fields.days.value,password,confirm:true}:
     {action:'delete',id:entries[+fields.namedItem('item').value].id,password,confirm:true};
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
  async function prompt(action,row,disk,revision,receiver){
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
     targets=info.targets.filter(x=>x.id!==node.id&&(!fleetOnly||peers.some(v=>v.id===x.id&&v.ip===x.ip)));
     if(receiver){
      targets=targets.filter(x=>x.id===receiver.id&&x.ip===receiver.ip);
      if(targets.length!==1)return none(t('Этот роутер недоступен для Taildrop. Проверьте сеть и аккаунт.','This router is not a Taildrop recipient. Check the network and account.'));
      area.innerHTML=`<p>${t('Получатель','Recipient')} · <strong><bdi>${E(format(receiver))}</bdi></strong></p>
       <p>${bytes(row.size)} · ${t('Копия поступит во входящие Taildrop. Оригинал останется на USB.','A copy goes to the Taildrop inbox. The original stays on USB.')}</p>`;
      submit.disabled=false;
     }else{
      if(!targets.length)return none(t('Нет доступных получателей Taildrop в этом аккаунте.','No eligible Taildrop recipients in this account.'));
      area.innerHTML=`<label>${t('Получатель','Recipient')}<select data-ff="target" required><option value="">${t('Выберите устройство','Select device')}</option>
       ${targets.map((x,i)=>`<option value="${i}">${E(format(x))}${peers.some(v=>v.id===x.id)?t(' · роутер',' · router'):''}</option>`).join('')}
      </select></label><p class="muted">${bytes(row.size)} · ${t('Оригинал останется на USB. После запуска передача продолжится в фоне.','The USB original is kept. Transfer continues in the background.')}</p>`;
      b(area,'target').onchange=e=>{submit.disabled=!e.target.value};
     }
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
     const target=receiver?targets[0]:targets[b(area,'target').value];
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
    try{result=await links(data,request||incoming(row))}catch{}finally{busy=false}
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
   dispose(){disposed=true;clearTimeout(timer);clearTimeout(copyTimer);if(dialog.open)close();panel.remove()}
  };
 }
 // A single visible manager owns all editing dialogs. Switching pages
 // aborts outstanding reads and drops the previous router's in-memory state.
 function all(root,{peers,ready,owner,alive,call}){
  const sections={
   manager:t('Файловый менеджер','File manager'),search:t('Поиск файлов','Find files'),
   queues:t('Очереди','Queues'),links:t('Публичные ссылки','Public links'),storage:t('Накопители','Drives')
  };
  const eligible=peer=>ready&&peer.online&&peer.status==='ready'&&peer.extras?.files&&['view','wake','update','manage','admin'].includes(peer.role);
  const local=peers[0],routers=peers.filter(eligible);
  const advanced=node=>owner&&(node===local||node.role==='admin');
  const allowsInbox=node=>advanced(node)&&node.extras.publish&&(node===local||node.extras.requests);
  const noAccess=t('Нет доступа к USB','USB access disabled');
  const offline=t('Не в сети','Offline');
  const missing=t('Нет данных. Проверьте права и версию панели.','No data. Check access and panel version.');
  const summary=t('Доступно роутеров','Accessible routers');
  const unavailable=node=>!ready||!node.online?offline:node.status==='ready'||node.status==='locked'?noAccess:missing;
  root.innerHTML=`<section class="ff-all">
   <div class="section-heading"><h2>${t('Файлы на роутерах','Router files')}</h2><span class="muted small">${summary} · ${routers.length} / ${peers.length}</span></div>
   <div class="serve-tabs" role="group" aria-label="${t('Файлы','Files')}">${Object.entries(sections).map(([k,v])=>`<button type="button" data-ff-tab="${k}" aria-pressed="false">${v}</button>`).join('')}</div>
   <div data-ff="workspace"></div></section>`;
  const panel=root.querySelector('.ff-all'),workspace=b(panel,'workspace');
  const tabs=panel.querySelectorAll('[data-ff-tab]');
  const current=()=>panel.isConnected&&alive();
  let active,manager,selected=routers[0],dragged;
  const changed=()=>!!manager?.changed();
  const leave=()=>{
   active?.abort();
   manager?.dispose();
   manager=null;
   dragged=null;
  };
  const choices=(nodes,allLabel)=>`<label>${t('Роутер','Router')}<select data-ff="scope"><option value="">${allLabel}</option>${nodes.map((n,i)=>`<option value="${i}">${E(format(n))}</option>`).join('')}</select></label>`;
  function show(view,node=selected,initial={}){
   if(!current()||changed())return;
   leave();
   const controller=active=new AbortController();
   const valid=()=>current()&&!controller.signal.aborted;
   const request=(source,p,kind='files',signal=controller.signal)=>{
    if(!valid()||!eligible(source)||!routers.includes(source))throw Error();
    return call(source,p,kind,signal);
   };
   for(const tab of tabs)tab.setAttribute('aria-pressed',String(tab.dataset.ffTab===view));
   workspace.replaceChildren();
   if(view==='search'){search(request,valid,controller.signal);return}
   if(view==='links'){void catalog(request,valid);return}
   if(view==='storage'){void storage(request,valid);return}
   if(view==='queues'){void queues(request,valid,controller.signal);return}
   selected=node;
   workspace.innerHTML=`<div class="ff-routers" role="group" aria-label="${t('Роутер','Router')}">
    ${peers.map((p,i)=>`<button type="button" class="ff-router" data-ff-router="${i}" aria-pressed="${p===node}" ${eligible(p)?'':'disabled'}>
     <strong><bdi>${E(p.name||p.ip)}</bdi></strong><small>${eligible(p)?E(p.ip):unavailable(p)}</small></button>`).join('')}</div>
    ${routers.length>1?`<p class="muted small">${t('Перетащите папку или файл больше 2 ГиБ на роутер, чтобы выбрать папку USB. Файлы до 2 ГиБ при перетаскивании идут через Taildrop. Кнопка «Копировать на USB» доступна для обоих вариантов.','Drag a folder or a file over 2 GiB onto a router to choose a USB folder. Smaller files use Taildrop when dragged. Use Copy to USB for either size.')}</p>`:''}
    <div data-ff="manager"></div>`;
   const area=b(workspace,'manager');
   if(!routers.includes(node)){
    area.textContent=t('Нет доступных роутеров. Проверьте подключение и право «USB и Taildrop».','No accessible routers. Check connectivity and the USB and Taildrop permission.');
    return;
   }
   const cards=workspace.querySelectorAll('[data-ff-router]');
   const type='application/x-tsk-fleet-copy';
   const resetDrag=()=>{dragged=null;for(const card of cards)card.classList.remove('ff-over')};
   const drag=(event,transfer)=>{
    if(!valid()||!event.dataTransfer||event.target.closest('button:not([data-ff=open])')){event.preventDefault();return}
    resetDrag();
    // Never put a filename, a filesystem path or a token on the clipboard.
    event.dataTransfer.effectAllowed='copy';
    event.dataTransfer.setData(type,'copy');
    dragged={source:event.currentTarget,transfer};
    event.currentTarget.ondragend=resetDrag;
   };
   for(const card of cards){
    const target=peers[Number(card.dataset.ffRouter)];
    if(!eligible(target)||target===node)continue;
    card.onclick=()=>show('manager',target);
    const accepted=event=>valid()&&dragged?.source.isConnected&&event.dataTransfer?.types.includes(type);
    card.ondragover=event=>{
     if(!accepted(event))return;
     event.preventDefault();event.dataTransfer.dropEffect='copy';card.classList.add('ff-over');
    };
    card.ondragleave=event=>{if(!card.contains(event.relatedTarget))card.classList.remove('ff-over')};
    card.ondrop=event=>{
     event.preventDefault();
     const transfer=accepted(event)&&event.dataTransfer.getData(type)==='copy'&&dragged.transfer;
     resetDrag();
     if(transfer)transfer(target);
    };
   }
   const source=advanced(node)&&node===local?{...node,extras:{...node.extras,requests:true,linkOptions:true,replicas:true}}:node;
   manager=mount(area,{node:source,peers:routers,advanced:advanced(node),alive:valid,initial,
    publications:!!initial.link,fleetOnly:true,drag:routers.length>1?drag:undefined,call:(p,k)=>request(node,p,k),
    peerCall:request,showFolder:(receiver,initial)=>show('manager',receiver,initial)});
  }
  // Only jobs started by this router are visible, even with USB permission.
  async function queues(request,valid,signal){
   const states={idle:t('Нет заданий','Idle'),copying:t('Копирование','Copying'),waiting:t('В очереди','Queued'),skipped:t('Пропущено','Skipped'),
    partial:t('Завершено с пропусками','Finished with skipped items'),copied:t('Скопировано','Copied'),failed:t('Ошибка','Failed'),stopped:t('Остановлено','Stopped'),denied:t('Доступ закрыт','Access denied'),
    exists:t('Имя занято','Name in use'),full:t('Недостаточно места','Not enough space'),unknown:t('Проверьте результат','Check result')};
   const label=key=>Object.hasOwn(states,key)?states[key]:missing;
   workspace.innerHTML=`<div class="section-heading"><h3>${t('Копирование между роутерами','Router-to-router copies')}</h3>${button('reload',t('Обновить','Refresh'))}</div>
    <p class="muted small">${t('Здесь показано последнее задание с этой панели для каждого получателя. Номера файлов соответствуют порядку при подтверждении. Уже сохранённые файлы останутся на диске.','Last job from this panel per destination. File numbers match the confirmation order. Completed files stay on disk.')}</p>
    <div data-ff="disks"></div>`;
   b(workspace,'reload').onclick=()=>show('queues');
   const boxes=b(workspace,'disks');
   for(const node of peers){
    if(!valid())return;
    const block=document.createElement('section');
    boxes.append(block);
    block.innerHTML=`<h3><bdi>${E(format(node))}</bdi></h3><div role="status">${eligible(node)?waiting:unavailable(node)}</div>`;
    if(!eligible(node))continue;
    const area=block.lastElementChild;
    let timer,seq=0;
    signal.addEventListener('abort',()=>clearTimeout(timer),{once:true});
    const render=async(command={action:'usb-copy-queue'})=>{
     const tag=++seq;
     clearTimeout(timer);
     if(!valid())return;
     if(command.confirm)area.textContent=waiting;
     let job;
     try{job=await request(node,command)}catch{}
     if(!valid()||seq!==tag)return;
     if(!job||command.confirm&&job.id!==command.id){area.textContent=command.confirm?unknown:missing;return}
     const busy=job.status==='copying'&&typeof job.id==='string'&&job.id;
     const formatted=x=>Number.isSafeInteger(x)&&x>=0?bytes(x):'—';
     const items=Array.isArray(job.items)?job.items.slice(0,8):[];
     area.innerHTML=`<div class="section-heading"><span>${label(job.status)}${job.id?' · '+formatted(job.received)+(job.total>0?' / '+formatted(job.total):''):''}</span>
      ${busy?button('stop-copy',t('Остановить','Stop'),'text-link'):''}</div>`+
      items.map((item,i)=>`<div class="section-heading"><span>№ ${Number(item.position)} · ${label(item.status)}</span>
       ${busy&&item.status==='waiting'?`<div class="actions">${button('first'+i,t('Следующим','Move up'),'text-link')}${button('skip'+i,t('Пропустить','Skip'),'text-link')}</div>`:''}</div>`).join('');
     if(!busy)return;
     const change=(action,position)=>void render({action:'usb-copy-'+action,id:job.id,confirm:true,...(position?{position}:{})});
     b(area,'stop-copy').onclick=()=>change('stop');
     items.forEach((item,i)=>{
      if(item.status!=='waiting')return;
      b(area,'first'+i).onclick=()=>change('first',item.position);
      b(area,'skip'+i).onclick=()=>change('skip',item.position);
     });
     timer=setTimeout(()=>void render(),5000);
    };
    await render();
   }
  }
  // Aggregate only confirmed volumes. Available space can be smaller than
  // capacity minus used space because of filesystem reservations.
  async function storage(request,valid){
   workspace.innerHTML=`<div class="section-heading"><h3>${t('Использование дисков','Disk usage')}</h3>${button('reload',t('Обновить','Refresh'))}</div>
    <div data-ff="totals" role="status">${waiting}</div><div data-ff="disks"></div>`;
   b(workspace,'reload').onclick=()=>show('storage');
   const drives=b(workspace,'disks'),totals=b(workspace,'totals');
   const names=[t('Занято','Used'),t('Доступно','Available'),t('Ёмкость','Capacity')];
   const stats=(used,free,total)=>`<dl class="fleet-stats">${[used,free,total].map((n,i)=>`<div><dt>${names[i]}</dt><dd>${bytes(n)}</dd></div>`).join('')}</dl>`;
   const sum={used:0,free:0,total:0};
   let count=0;
   for(const node of peers){
    if(!valid())return;
    const block=document.createElement('section');
    drives.append(block);
    block.innerHTML=`<h3><bdi>${E(format(node))}</bdi></h3><div>${eligible(node)?waiting:unavailable(node)}</div>`;
    if(!eligible(node))continue;
    const output=block.lastElementChild;
    try{
     const reply=await request(node,{action:'storage'});
     if(!valid())return;
     if(!Array.isArray(reply.volumes))throw Error();
     output.textContent=reply.volumes.length?'':t('Нет доступных накопителей','No drives available');
     for(const v of reply.volumes){
      const known=v.readable===true&&[v.used,v.free,v.total].every(n=>Number.isSafeInteger(n)&&n>=0)&&v.total>0&&v.used+v.free<=v.total;
      const row=document.createElement('div');
      row.className='ff-volume';
      const percent=known?Math.round(v.used*100/v.total):0;
      row.innerHTML=`<div class="section-heading"><strong><bdi>${E(v.name)}</bdi></strong>${button('drive',t('Открыть','Open'),'text-link')}</div>
       ${known?`<div class="ff-usage"><progress aria-label="${names[0]}" max="100" value="${percent}"></progress><span>${percent}%</span></div>${stats(v.used,v.free,v.total)}`:`<p class="muted">${missing}</p>`}`;
      b(row,'drive').onclick=()=>show('manager',node,{volume:v.id});
      output.append(row);
      if(known){for(const key of Object.keys(sum))sum[key]+=v[key];count++}
     }
    }catch{if(valid())output.textContent=missing}
   }
   if(valid())totals.innerHTML=`<p class="muted">${t('В сумме учтены накопители с подтверждёнными данными','Only drives with confirmed usage are included')} · ${count}</p>`+(count?stats(sum.used,sum.free,sum.total):'');
  }
  function pageRows(area,items,render,bind,focus=0){
   const size=24;
   function draw(start){
    const visible=items.slice(start,start+size);
    area.innerHTML=`<div class="ff-list">${visible.map((row,i)=>`<div class="ff-line" data-ff-line="${i}">${render(row)}</div>`).join('')}</div>
     ${items.length>size?`<div class="fleet-pages">${start?button('prev',t('Назад','Previous')):''}
      <span>${start+1}–${start+visible.length} / ${items.length}</span>${start+size<items.length?button('next',t('Далее','Next')):''}</div>`:''}`;
    for(const el of area.querySelectorAll('[data-ff-line]'))bind(el,visible[Number(el.dataset.ffLine)]);
    if(b(area,'prev'))b(area,'prev').onclick=()=>draw(start-size);
    if(b(area,'next'))b(area,'next').onclick=()=>draw(start+size);
   }
   draw(Math.floor(focus/size)*size);
  }
  async function catalog(request,valid){
   const nodes=routers.filter(n=>n.extras.publish);
   const title=t('Публичные ссылки','Public links');
   if(!nodes.length){workspace.textContent=t('Нет роутеров с доступом к публичным ссылкам.','No routers permit public link access.');return}
   workspace.innerHTML=`<div class="section-heading"><h3>${t('Общий каталог','All publications')}</h3>${button('reload',t('Обновить','Refresh'))}</div>
    <div class="ff-tools">${choices(nodes,t('Все доступные','All accessible'))}
    <label>${t('Имя или домен','Name or domain')}<input data-ff="find" type="search" autocomplete="off"></label></div>
    <div class="muted small" data-ff="status" role="status">${waiting}</div>
    <div class="fleet-warning" role="alert" data-ff="issue"></div><div data-ff="rows"></div>`;
   decorateFields(workspace);
   const filter=b(workspace,'find'),scope=b(workspace,'scope'),output=b(workspace,'rows'),notes=b(workspace,'issue'),status=b(workspace,'status');
   b(workspace,'reload').onclick=()=>show('links');
   const entries=[],warnings=[];
   let done=0;
   // Do not retain a router's URL, login, proxy settings or recipient history
   // in the catalog. Resolve each secret only in the explicit copy action.
   function ingest(node,list,inbound){
    if(!Array.isArray(list?.links)||!list.revision)throw Error();
    for(const row of list.links){
     const {id,name,domain,active,available,exhausted,protected:locked,expires,downloads,limit,paused,uploadMiB,uploadBatch}=row;
     if(!id||incoming(row)!==inbound)continue;
     entries.push({node,revision:list.revision,id,name,domain,active,available,exhausted,locked,expires,downloads,limit,paused,uploadMiB,uploadBatch});
    }
   }
   const available=row=>row.active&&row.available&&!row.paused&&!row.exhausted&&(!row.expires||row.expires>Date.now()/1000);
   function draw(){
    const term=filter.value.trim().toLowerCase();
    const rows=entries.filter(row=>(!scope.value||row.node===nodes[Number(scope.value)])&&[row.name,row.domain,row.node.name].some(v=>String(v).toLowerCase().includes(term)));
    status.textContent=title+' · '+rows.length+' / '+entries.length+(done<nodes.length?' · '+waiting:'');
    notes.textContent=warnings.length?missing+' '+warnings.join(', '):'';
    if(!rows.length){output.textContent=done===nodes.length?t('Нет подходящих ссылок.','No matching links.'):'';return}
    pageRows(output,rows,row=>{
     const state=row.paused?t('На паузе','Paused'):row.exhausted?t('Лимит исчерпан','Limit reached'):!available(row)?t('Недоступно','Unavailable'):
      row.locked?t('С паролем','Password protected'):t('По ссылке','By link');
     const expiry=row.expires?new Date(row.expires*1000).toLocaleString(panelLocale):t('Бессрочно','No expiry');
     return `<div><strong><bdi>${E(row.name)}</bdi></strong><small>${incoming(row)?t('Запрос · ','Request · '):''}${E(format(row.node))} · ${E(row.domain)}</small></div>
      <div>${state}<small>${incoming(row)?t('Получено','Received'):t('Скачиваний','Downloads')} · ${E(row.downloads||0)} / ${row.limit?E(row.limit):'∞'} · ${E(expiry)}</small></div>
      <div class="actions">${available(row)?button('copy',t('Скопировать','Copy'),'text-link'):''}${button('manage',t('Управление','Manage'))}</div>`;
    },(el,row)=>{
     b(el,'manage').onclick=()=>show('manager',row.node,{link:row.id});
     const copy=b(el,'copy');
     if(copy)copy.onclick=async()=>{
      if(!valid()||copy.disabled)return;
      copy.disabled=true;
      try{
       const reply=await request(row.node,{action:'copy',id:row.id,revision:row.revision},incoming(row)?'file-requests':'files');
       if(valid()&&copy.isConnected)await copyPublished(reply.url,row,copy);
      }catch{if(valid())notes.textContent=failed}
      finally{copy.disabled=false}
     };
    });
   }
   filter.oninput=scope.onchange=draw;
   for(const node of nodes){
    if(!valid())return;
    try{
     const main=await request(node,{action:'links'});
     if(!valid())return;
     ingest(node,main,false);
     if(allowsInbox(node)){
      const uploads=await request(node,{action:'links'},'file-requests');
      if(!valid())return;
      if(uploads.revision!==main.revision)throw Error();
      ingest(node,uploads,true);
     }
    }catch{warnings.push(format(node))}
    if(!valid())return;
    done++;draw();
   }
  }
  function search(request,valid,signal){
   if(!routers.length){workspace.textContent=noAccess;return}
   workspace.innerHTML=`<form class="ff-tools" autocomplete="off">
    <label>${t('Часть имени файла','File name contains')}<input data-ff="term" type="search" required maxlength="255" spellcheck="false"></label>
    ${choices(routers,t('Все доступные','All accessible'))}
    <button class="primary" type="submit">${t('Найти','Search')}</button>${button('stop',t('Остановить','Stop'))}</form>
    <p class="muted small">${t('Поиск по именам в доступных папках USB. Содержимое файлов не читается.','Search names in accessible USB directories. File contents stay on the drive.')}</p>
    <p data-ff="status" role="status"></p><div data-ff="issue" class="fleet-warning" role="alert"></div>
    <div data-ff="rows"></div>${button('more',t('Продолжить поиск','Continue search'))}`;
   decorateFields(workspace);
   const form=workspace.querySelector('form'),submit=form.querySelector('button[type=submit]'),scope=b(form,'scope'),term=b(form,'term');
   const status=b(workspace,'status'),issue=b(workspace,'issue'),output=b(workspace,'rows'),more=b(workspace,'more'),stop=b(form,'stop');
   let task,queue=[],matches=[],warnings,total;
   function reset(){
    task?.abort();task=null;queue=[];matches=[];warnings=new Set();total=0;
    more.hidden=stop.hidden=true;submit.disabled=false;output.replaceChildren();status.textContent=issue.textContent='';
   }
   function render(rows){
    // Retain a bounded history for going back after Continue. No index
    // survives leaving this tab, changing the query or switching profiles.
    matches=matches.concat(rows).slice(-640);
    const start=Math.max(0,matches.length-Math.max(1,rows.length));
    const visible=matches.length<total?' · '+t('Показаны последние','Showing the last')+' '+matches.length:'';
    status.textContent=t('Найдено файлов','Matches')+' · '+total+visible+(queue.length?' · '+t('Проверены не все папки','More folders to check'):t(' · Поиск завершён',' · Search finished'));
    issue.textContent=warnings.size?t('Часть папок не проверена. Обновите список или проверьте доступ. ','Some folders were not checked. Refresh or check access. ')+[...warnings].join(', '):'';
    pageRows(output,matches,({node,volume,hit})=>`<div><strong><bdi>${E(hit.path.split('/').pop())}</bdi></strong><small><bdi dir="ltr">${E('/'+hit.path)}</bdi></small></div>
      <div><bdi>${E(format(node))}</bdi><small>${E(volume.name)} · ${bytes(hit.size)}</small></div>
      <div class="actions">${button('open',t('Показать в папке','Show in folder'))}</div>`,
     (el,{node,volume,hit})=>{
      b(el,'open').onclick=()=>show('manager',node,{volume:volume.id,path:parent(hit.path),offset:hit.offset,stamp:hit.stamp});
     },start);
    more.hidden=!queue.length;
   }
   async function run(first){
    if(task||!valid())return;
    const query=term.value.trim();
    if(first){
     reset();
     if(!query||query.includes('/')||query.includes('\\')||new TextEncoder().encode(query).length>255){
      issue.textContent=t('Введите часть имени без пути, до 255 байт.','Enter part of a name without its path, up to 255 bytes.');return;
     }
    }
    const controller=task=new AbortController(),active=()=>valid()&&!controller.signal.aborted;
    const read=(n,p)=>request(n,p,'files',AbortSignal.any([signal,controller.signal]));
    status.textContent=waiting;stop.hidden=false;submit.disabled=true;more.hidden=true;
    const rows=[];
    if(first)for(const node of scope.value?[routers[Number(scope.value)]]:routers){
     if(!active())return;
     try{
      const data=await read(node,{action:'storage'});
      if(!active())return;
      for(const volume of data.volumes){
       if(volume.readable)queue.push({node,volume});
       else warnings.add(format(node));
      }
     }catch{if(active())warnings.add(format(node))}
    }
    // Rotate across drives and stop after a bounded amount of work rather
    // than retaining an ever-growing search index in the panel.
    for(let i=0;i<8&&queue.length;i++){
     if(!active())return;
     const {node,volume,cursor}=queue.shift();
     try{
      status.textContent=waiting+' '+format(node)+' · '+volume.name;
      const data=await read(node,{action:'search',query,volume:volume.id,...(cursor?{cursor}:{})});
      if(!active())return;
      if(!Array.isArray(data.matches)||data.matches.length>20)throw Error();
      for(const hit of data.matches){
       if(typeof hit.path!=='string'||!hit.stamp||!Number.isInteger(hit.offset))throw Error();
       rows.push({node,volume,hit});
      }
      if(data.partial)warnings.add(format(node));
      if(data.cursor){
       if(typeof data.cursor!=='string'||data.cursor.length>24576||cursor===data.cursor)throw Error();
       queue.push({node,volume,cursor:data.cursor});
      }
     }catch{if(active())warnings.add(format(node))}
    }
    if(!active())return;
    total+=rows.length;task=null;stop.hidden=true;submit.disabled=false;render(rows);
   }
   form.onsubmit=event=>{event.preventDefault();void run(true)};
   stop.onclick=()=>{reset();status.textContent=t('Поиск остановлен.','Search stopped.')};
   term.oninput=scope.onchange=reset;
   more.onclick=()=>void run(false);
   reset();term.focus();
  }
  for(const tab of tabs)tab.onclick=()=>show(tab.dataset.ffTab);
  show('manager');
  return {changed,dispose(){leave();panel.remove()}};
 }
 return {mount,all};
})();
