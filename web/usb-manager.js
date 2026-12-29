'use strict';

// All keys are scoped to this view. A move, a Taildrop transfer and a
// download operate on the exact entry returned by the directory listing.
Object.assign(enMessages,{'Файловый менеджер':'File manager'});
const usbManager=(()=>{
 const t=serveText, endpoint='/api/usb-manager', limit=2**31, peerLimit=2**40;
 const messages={
  usb_upload_mismatch:t('Выберите исходный файл. Его размер или SHA-256 не совпадает с сохранённой загрузкой.','Select the original file. Its size or SHA-256 differs from the saved upload.'),
  usb_queue:t('Не удалось прочитать или сохранить очередь. Проверьте место на диске и ключ панели.','Cannot read or save the queue. Check disk space and the panel key.'),
  usb_queue_url:t('Для каждого задания HTTPS введите ту же ссылку, что и при первом запуске.','Use the exact original URL for each HTTPS job.'),
  usb_queue_full:t('Сохранено до восьми заданий. Освободите место в разделе «Сохранённая очередь».','Up to eight jobs can be saved. Remove an item from Saved queue.'),
  usb_mirror_conflict:t('Одинаковые имена отличаются регистром или типом объекта. Переименуйте конфликтующие объекты.','Names differ only by case or refer to different types. Rename the conflicting items.'),
  usb_mirror_plan:t('В этой папке есть версии резервных копий или парная синхронизация. Выберите другую папку.','This folder overlaps stored backups or paired sync. Choose another destination.'),
  usb_exchange:t('Не удалось выполнить атомарный обмен. Проверьте поддержку RENAME_EXCHANGE на USB. Исходный объект остался на месте.','Atomic swap unavailable. Check RENAME_EXCHANGE support on the USB drive. The original item is intact.'),
  usb_plan_state:t('Не удалось прочитать или сохранить задания. Проверьте настройки и свободное место.','Cannot read or save plans. Check settings and free space.'),
  usb_quota:t('Проверьте квоту, число версий и размер папки. Существующие файлы сохранены.','Check the quota, version count and folder size. Existing files were kept.'),
  usb_pair:t('Проверьте обе папки, разрешения USB, согласованные правила конфликтов и паузу на обоих роутерах. После обрыва проверьте результат с обеих сторон.','Check both folders, USB grants, matching conflict policies and pause state on both routers. After an interruption check both sides.'),
  usb_vps:t('Проверьте расписание WebDAV для резервных копий панели, профиль сети и доступ к VPS. Локальные версии сохраняются.','Check the panel backup WebDAV schedule, network profile and VPS access. Local versions stay on disk.'),
  usb_vps_partial:t('Не удалось проверить файл .part на VPS. Сверьте пароль архива и повторите проверку. Если файл повреждён, переместите его в другую папку на VPS перед повторной отправкой.','Could not verify the .part file on the VPS. Check the archive password and try again. If the file is damaged, move it to another folder on the VPS before retrying.'),
  usb_import:t('Не удалось проверить архив. Проверьте пароль, исходное имя файла и целостность копии.','Archive verification failed. Check the passphrase, original file name and file integrity.'),
  usb_archive:t('Проверьте ZIP и имена файлов. До 512 объектов и 2 ГиБ. Ссылки, скрытые и системные файлы запрещены.','Check ZIP and file names. Up to 512 items and 2 GiB. No links, hidden or system files.'),
  usb_trash_full:t('Освободите место в корзине этой папки.','Free space in this folder’s trash.'),
  usb_checkpoint:t('Продолжение недоступно. Проверьте исходный файл и поддержку ETag и Range. Можно скачать заново без возобновления.','Cannot resume. Check the original file and ETag and Range support. You can download again without resuming.'),
  usb_changed:t('Содержимое папки изменилось. Обновите список.','The folder changed. Refresh the list.'),
  usb_conflict:t('Путь используется для общего доступа. Выберите другую папку.','This path is shared. Choose a different folder.'),
  usb_exists:t('Такое имя уже занято. Укажите другое.','This name is in use. Choose another.'),
  usb_move:t('Не удалось переместить объект. Проверьте папку и файловую систему.','Move failed. Check the destination and file system.'),
  usb_pending:t('Результат не подтверждён. Проверьте файлы перед повтором.','Result unknown. Check the files before retrying.'),
  usb_source:t('Проверьте доступ к файлу, его размер и доступность источника. Для HTTPS нужна прямая ссылка без перенаправлений.','Check file access, size and availability. HTTPS requires a direct link without redirects.'),
  usb_transfer:t('Загрузка прервана. Проверьте соединение и накопитель.','Download interrupted. Check the connection and the drive.'),
  usb_busy:t('Дождитесь окончания записи на USB.','Wait for the current USB write.'),
  usb_full:t('Недостаточно места на накопителе.','Not enough space on the drive.'),
  usb_invalid:t('Проверьте имя и путь на накопителе.','Check the name and path on the drive.')
 };
 const message=err=>Object.hasOwn(messages,err.message)?messages[err.message]:err.message;
 const join=(path,name)=>path?path+'/'+name:name;
 const up=path=>path.split('/').slice(0,-1).join('/');
 const button=(key,text,cl='')=>`<button type="button" class="${cl}" data-fm="${key}">${text}</button>`;
 const get=(root,key)=>$('[data-fm="'+key+'"]',root);
 const queueTitle=t('Сохранённая очередь','Saved queue');
 const queueOption=`<label class="fm-resume"><input type="checkbox" data-fm="save-queue">${t('Сохранить задание в очереди после перезапуска','Keep this job in the queue across restarts')}</label>
  <p class="small muted">${t('До 8 заданий. После входа откройте «Сохранённую очередь» и подтвердите запуск. Для HTTPS снова понадобится ссылка. Без сохранения прогресса передача начнётся заново.','Up to 8 jobs. After sign-in, open Saved queue and confirm. HTTPS needs the original URL again. Transfers restart from the beginning unless progress was saved.')}</p>`;
 const picture=dir=>`<svg class="icon" viewBox="0 0 24 24" aria-hidden="true"><path d="${dir?'M2 5h7l2 2h11v13H2zM2 10h20':'M5 3h9l5 5v13H5zM14 3v6h5M9 13h6M9 17h4'}"/></svg>`;
 const read=(volume,path,offset,signal)=>api(endpoint,{action:'list',volume,path,...(offset?{offset}:{})},signal);
 const nav=(s,base)=>`<div class="fm-path">${s.path&&s.path!==base?button('up',icon('arrow')+t('Выше','Up')):''}<bdi dir="ltr">${E('/'+(s.path||''))}</bdi></div>`;
 const pager=s=>`<div class="fm-pager">${s.offset?button('previous',t('Назад','Previous')):''}${s.truncated?button('next',t('Далее','Next')):''}</div>`;
 function bindNav(box,s,load){
  const path=s.path||'';
  if(get(box,'up'))get(box,'up').onclick=()=>load(up(path));
  if(get(box,'previous'))get(box,'previous').onclick=()=>load(path,Math.max(0,s.offset-128));
  if(get(box,'next'))get(box,'next').onclick=()=>load(path,s.next);
 }
 function valid(name){
  return !!name&&name.trim()===name&&!/^[.]|[.]$|[\\/:]|\p{Cc}|\p{Cf}/u.test(name)&&new TextEncoder().encode(name).length<=255;
 }
 const render=(vpsOnly=false)=>`<section class="surface" id="usb-manager" aria-labelledby="fm-title">
   <div class="section-heading"><h2 id="fm-title">${vpsOnly?t('Облако VPS','VPS drive'):t('Файловый менеджер','File manager')}</h2>
   ${button('reload',icon('refresh')+t('Обновить','Refresh'))}</div>
   ${!vpsOnly&&session.role==='owner'?`<div class="serve-tabs" role="group" aria-label="${t('Хранилище','Storage')}"><button type="button" aria-pressed="true" data-storage="usb">USB</button><button type="button" aria-pressed="false" data-storage="vps">${t('Облако VPS','VPS drive')}</button></div>`:''}
   <div role="status" data-fm="status" hidden></div>
   <div data-fm="fetch" role="status" hidden></div><div data-fm="content"></div>
   <dialog aria-labelledby="fm-action"></dialog>
  </section>`;
 let dispose;
 function reset(){dispose?.();dispose=null}
 function bind(parent,publish,vpsOnly=false,exchangeMode=false){
  reset();
  const root=$('#usb-manager',parent),box=get(root,'content'),status=get(root,'status'),dialog=$('dialog',root);
  let current,modal,transfer,location={volume:'',path:''},closed=false,drives=[];
  const owner=!session.role||session.role==='owner';
  const alive=()=>!closed&&root.isConnected;
  const editor={changed:()=>alive()&&!!transfer};
  settingsEditors.set('files',editor);
  dispose=()=>{
   closed=true;clearTimeout(fetchTimer);
   current?.abort();
   modal?.abort();
   transfer?.abort();
   if(dialog.open)dialog.close();
   if(settingsEditors.get('files')===editor)settingsEditors.delete('files');
  };
  function report(text='',error=false){
   status.className=error?'note warn':'note';
   status.hidden=!text;
   status.textContent=text;
  }
  async function load(volume='',path='',offset=0,notice=''){
   if(!alive()||transfer||cloud)return;
   current?.abort();
   const request=current=new AbortController();
   const watching=()=>alive()&&current===request;
   const timer=setTimeout(()=>request.abort(),30000);
   location={volume,path,offset};
   box.innerHTML=`<p class="muted small" role="status">${t('Чтение накопителя…','Reading drive…')}</p>`;
   report(notice);
   try{
    const s=await read(volume,path,offset,request.signal);
    if(!watching())return;
    if(!volume&&s.volumes.length===1)return load(s.volumes[0].id,'',0,notice);
    const disk=s.volumes.find(v=>v.id===volume);
    if(volume&&!disk)throw Error(messages.usb_changed);
    location.path=s.path||'';
    track(s.fetch);
    display(s,disk);
   }catch(e){
    if(!watching())return;
    box.innerHTML=button('drives',t('Показать накопители','Show drives'));
    get(box,'drives').onclick=()=>load();
    report([notice,message(e)].filter(Boolean).join(' '),true);
   }finally{clearTimeout(timer)}
  }
  let cloud=vpsOnly&&session.role==='owner',origin='',tree=null,folderID='';
  const pickers=$$('[data-storage]',root);
  for(const picker of pickers)picker.onclick=()=>{
   if(!alive()||transfer||dialog.open)return;
   const next=picker.dataset.storage==='vps';
   if(cloud===next)return;
   cloud=next;
   for(const b of pickers)b.setAttribute('aria-pressed',String(b===picker));
   current?.abort();current=null;
   get(root,'fetch').hidden=cloud||!get(root,'fetch').childElementCount;
   if(cloud)void openDrive();
   else void load(location.volume,location.path,location.offset);
  };
  get(root,'reload').onclick=()=>cloud?openDrive():load(location.volume,location.path,location.offset);
  const remote='/api/usb-replica';
  const unavailable=t('Проверьте адрес HTTPS, пароль и версию tsk-replica 12.5. Обновите список перед повтором.','Check the HTTPS origin, password and tsk-replica 12.5. Refresh before retrying.');
  function connect(){
   box.innerHTML=`<form class="cloud-connect" autocomplete="off">
    <h3>1. ${t('Подключение к VPS','Connect your VPS')}</h3>
    <p>${t('Укажите HTTPS-адрес службы tsk-replica 12.5 и пароль загрузки. Используйте защищённое подключение к панели.','Enter your tsk-replica 12.5 HTTPS origin and publisher password. Use a secure connection to the panel.')}</p>
    <label>${t('Адрес службы','Service origin')}<input name="base" required type="url" pattern="https://.+" value="${E(origin)}" placeholder="https://files.example.org"></label>
    <label>${t('Пароль загрузки VPS','VPS publisher password')}<input name="secret" type="password" minlength="32" maxlength="128" required autocomplete="new-password"></label>
    <p class="small muted">${t('После проверки роутер сохранит пароль в зашифрованном виде для файлового менеджера и копий. Доступ только у владельца панели.','After verification, the router stores an encrypted password for the drive and copies. Only the panel owner has access.')}</p>
    <div class="actions"><button type="submit" class="primary">2. ${t('Проверить и сохранить','Verify and save')}</button>
    ${origin?button('return',t('Назад','Back'))+button('unlink',t('Забыть подключение','Forget connection'),'text-link'):''}</div></form>`;
   const form=$('form',box);decorateFields(form);
   form.onsubmit=e=>{
    e.preventDefault();
    const base=form.elements.base.value.trim();
    if(origin&&base!==origin&&!confirm(t('Заменить сохранённое подключение?','Replace the saved connection?')))return;
    const password=form.elements.secret.value;form.elements.secret.value='';
    void openDrive({action:'remember',base,previous:origin,password,confirm:true});
   };
   if(origin){
    get(box,'return').onclick=()=>openDrive();
    get(box,'unlink').onclick=()=>{
     if(confirm(t('Удалить пароль подключения с роутера? Файлы VPS, публичные копии и отдельные пароли заданий синхронизации сохранятся.','Forget the router connection? VPS files, public copies and independent sync credentials will remain.')))void openDrive({action:'forget',base:origin,confirm:true});
    };
   }
  }
  async function openDrive(cmd,files){
   if(!alive()||!cloud||transfer)return;
   const controller=transfer=new AbortController(),signal=controller.signal;
   box.inert=true;
   report(t('Подключение…','Connecting…'));
   const send=p=>api(remote,p,signal);
   try{
    if(!cmd&&!files){
     const result=await send({action:'view'});
     if(origin!==(result.base||'')){folderID='';tree=null}
     origin=result.base||'';
     if(!origin){report();connect();return}
     cmd={action:'drive',op:'list',base:origin,confirm:true};
    }
    let result;
    if(files){
     for(const [i,file] of files.entries()){
      if(!valid(file.name)||new TextEncoder().encode(file.name).length>180||tree.quota>0&&file.size>tree.quota-tree.used||tree.items.length>=512||
       tree.items.some(it=>it.parent===folderID&&it.name.toLowerCase()===file.name.toLowerCase()))throw Error('check');
      report(t('Загрузка','Uploading')+' '+(i+1)+' / '+files.length+' · '+file.name+' · '+bytes(file.size));
      const response=await fetch(remote,{method:'POST',redirect:'error',mode:'same-origin',cache:'no-store',signal,
       headers:{'X-CSRF-Token':session.csrf,'X-Drive-Rev':tree.revision,'X-Drive-Parent':folderID,'X-Drive-Origin':origin,'X-Drive-Name':encodeURIComponent(file.name)},body:file});
      if(!response.ok)throw Error('upload');
      result=await response.json();tree=result.drive;
     }
    }else result=await send(cmd);
    if(!alive())return;
    report();
    if(cmd?.action==='forget'){folderID=origin='';tree=null;connect();return}
    if(cmd?.action==='remember')folderID='';
    origin=result.base;tree=result.drive;
    draw();
   }catch(e){
    if(!alive())return;
    if(!files&&(!cmd||['remember','forget'].includes(cmd.action)||cmd.op==='list'))connect();
    else if(tree)draw();
    report(files||cmd?.action==='drive'&&cmd.op!=='list'?t('Действие не подтверждено. Обновите список, проверьте свободное место и имя. Папку можно удалить только пустой.','Operation not confirmed. Refresh and check space and file name. Only empty folders can be deleted.'):unavailable,true);
   }finally{if(transfer===controller)transfer=null;box.inert=false}
  }
  function draw(){
   const items=tree.items,byID=new Map(items.map(f=>[f.id,f]));
   if(!byID.get(folderID)?.folder)folderID='';
   const path=id=>{const parts=[];while(id&&parts.length<26){const f=byID.get(id);parts.unshift(f.name);id=f.parent}return '/'+parts.join('/')};
   const rows=items.filter(f=>f.parent===folderID).sort((a,b)=>Number(b.folder)-Number(a.folder)||a.name.localeCompare(b.name,panelLocale,{numeric:true}));
   box.innerHTML=`<div class="fm-toolbar"><div class="cloud-space"><strong>${E(origin)}</strong>
    <progress ${tree.quota?'':'hidden'} max="${Number(tree.quota)||1}" value="${Number(tree.used)}"></progress>
    <span class="muted small">${tree.quota?t('Свободно','Free')+' '+bytes(Math.max(0,tree.quota-tree.used))+' / '+bytes(tree.quota):t('Занято','Used')+' '+bytes(tree.used)} · ${items.length} / 512</span></div>
    <div class="actions">${button('upload-vps',t('Загрузить','Upload'),'primary')}<input type="file" multiple hidden data-fm="vps-file">
    ${button('folder-vps',t('Создать папку','New folder'))}${button('setup',t('Подключение','Connection'),'text-link')}</div></div>
    <div class="fm-path">${folderID?button('up-vps','↑ '+t('Назад','Back')):''}<bdi>VPS ${E(path(folderID))}</bdi></div>
    <div class="fm-list">${rows.map(f=>`<div class="fm-row"><div class="fm-item">${picture(f.folder)}<div>${f.folder?button('enter',E(f.name),'text-link'):`<bdi>${E(f.name)}</bdi><small>${bytes(f.size)}</small>`}</div></div>
    <div class="actions">${f.folder?'':`<a class="text-link" download href="/api/usb-replica?drive=${encodeURIComponent(f.id)}&amp;rev=${encodeURIComponent(tree.revision)}">${t('Скачать','Download')}</a>`}
    ${button('change',t('Изменить','Edit'),'text-link')}${button('remove',t('Удалить','Delete'),'text-link')}</div></div>`).join('')}</div>
    ${rows.length?'':`<p>${t('Папка пуста.','This folder is empty.')}</p>`}
    <p class="muted small">${t('Файлы видит только владелец панели. Публичные копии используют ту же квоту и управляются на вкладке «Публичные ссылки».','Only the panel owner can view these files. Public copies share the quota and are managed in Public links.')}</p>`;
   const input=get(box,'vps-file');
   get(box,'upload-vps').onclick=()=>input.click();
   input.onchange=()=>{if(input.files?.length)void openDrive(null,Array.from(input.files))};
   get(box,'setup').onclick=()=>{report();connect()};
   get(box,'folder-vps').onclick=()=>edit();
   if(folderID)get(box,'up-vps').onclick=()=>{folderID=byID.get(folderID).parent;draw()};
   const change=(op,id='',name='',parent='')=>openDrive({action:'drive',base:origin,confirm:true,op,id,name,parent,rev:tree.revision});
   for(const [i,row] of $$('.fm-row',box).entries()){
    const f=rows[i];
    if(f.folder)get(row,'enter').onclick=()=>{folderID=f.id;draw()};
    get(row,'change').onclick=()=>edit(f);
    const remove=get(row,'remove');
    remove.disabled=f.folder&&items.some(v=>v.parent===f.id);
    remove.onclick=()=>{if(confirm(t('Удалить с VPS без возможности восстановления?','Permanently delete from VPS?')+'\n'+f.name))void change('remove',f.id)};
   }
   function edit(f){
    const choices=items.filter(it=>{
     if(!it.folder)return false;
     for(let v=it;v;v=byID.get(v.parent))if(v.id===f?.id)return false;
     return true;
    });
    dialog.oncancel=null;
    dialog.innerHTML=`<form autocomplete="off"><h2 id="fm-action">${f?t('Переименовать или переместить','Rename or move'):t('Создать папку','New folder')}</h2>
      <label>${t('Имя','Name')}<input name="label" required maxlength="180" value="${E(f?.name||'')}" autofocus></label>
      <label>${t('Папка назначения','Destination folder')}<select name="to"><option value="">VPS /</option>${choices.map(v=>`<option value="${E(v.id)}" ${folderID===v.id?'selected':''}>${E(path(v.id))}</option>`).join('')}</select></label>
      <p class="error" role="alert"></p><div class="dialog-actions"><button type="submit" class="primary">${t('Сохранить','Save')}</button>${button('back',t('Отмена','Cancel'))}</div></form>`;
    const form=$('form',dialog);decorateFields(form);
    get(form,'back').onclick=()=>dialog.close();
    form.onsubmit=e=>{
     e.preventDefault();
     const name=form.elements.label.value.trim(),parent=form.elements.to.value;
     if(!valid(name)||new TextEncoder().encode(name).length>180||items.some(v=>v.id!==f?.id&&v.parent===parent&&v.name.toLowerCase()===name.toLowerCase())){
      $('[role=alert]',form).textContent=t('Укажите допустимое и свободное имя до 180 байт.','Choose a valid, unused name up to 180 bytes.');return
     }
     dialog.close();void change(f?'edit':'mkdir',f?.id,name,parent);
    };
    dialog.showModal();
   }
  }
  function display(s,disk){
   const volume=disk?.id||'',path=s.path||'';
   drives=s.volumes;
   box.innerHTML=`<div class="fm-toolbar"><div class="serve-fields">
    <label>${t('Накопитель USB','USB drive')}<select data-fm="volume" ${s.volumes.length?'':'disabled'}>
     <option value="">${s.volumes.length?t('Выберите накопитель','Select drive'):t('Нет доступных накопителей','No drives available')}</option>
     ${s.volumes.map(v=>`<option value="${E(v.id)}" ${v.id===volume?'selected':''}>${E(v.name)}</option>`).join('')}
    </select></label></div>
    ${disk&&!s.setup?`<div class="actions">${button('upload',t('Загрузить файл','Upload file'),'primary')}
     ${button('fetch-url',t('Скачать по ссылке','Download from URL'))}
     ${button('fetch-peer',t('С другого роутера','From another router'))}
     ${button('mkdir',t('Создать папку','New folder'))}
     ${button('bin',t('Корзина и загрузки','Trash and downloads'))}${button('space',t('Место на диске','Disk space'))}<input type="file" data-fm="file" hidden></div>`:''}
    ${owner?button('plans',t('Копии и общие папки','Backups and shared folders')):''}
    ${owner?button('queue-recover',queueTitle):''}
    ${disk&&Number.isFinite(s.free)?`<span class="muted small">${t('Свободно','Free')} · ${bytes(s.free)}</span>`:''}</div>`;
   if(exchangeMode&&session.role==='owner'&&!vpsOnly){
    const ready=disk&&!s.setup&&path&&path!==disk.base;
    box.insertAdjacentHTML('afterbegin',`<div class="fm-toolbar"><div class="cloud-space">
     <strong>${t('Двусторонний обмен между роутерами','Two-way router sync')}</strong>
     <small>${ready?'1 · '+E(disk.name)+' / '+E(path):t('1 · Выберите накопитель и откройте вложенную папку. Корень диска использовать нельзя.','1 · Select a drive and open a subfolder. The drive root cannot be used.')}</small></div>
     ${button('exchange-peer',t('2 · Выбрать второй роутер','2 · Choose second router'),'primary')}
     ${button('exchange-end',t('Выйти из мастера','Leave wizard'),'text-link')}</div>`);
    const peer=get(box,'exchange-peer');
    peer.disabled=!ready;
    peer.onclick=()=>{if(ready)void fetchDialog(disk,path,true,null,true)};
    get(box,'exchange-end').onclick=()=>{exchangeMode=false;void load(volume,path,location.offset)};
   }
   if(owner)get(box,'plans').onclick=()=>planDialog(s.setup?null:disk,path);
   if(owner)get(box,'queue-recover').onclick=()=>reviewDialog();
   decorateFields(box);
   get(box,'volume').onchange=e=>load(e.target.value);
   if(!disk){
    if(!s.volumes.length)box.insertAdjacentHTML('beforeend',`<p class="muted">${t('Подключите USB-накопитель и обновите список.','Connect a USB drive and refresh.')}</p>`);
    return;
   }
   const refresh=notice=>load(volume,path,0,notice);
   if(s.setup){
    box.insertAdjacentHTML('beforeend',`<p class="note">${t('На диске Entware менеджер работает только в папке','On the Entware drive the file manager can only use')} <code>/opt/share/tsk-public</code>.</p>
      ${button('prepare',t('Создать папку','Create folder'))}`);
    get(box,'prepare').onclick=()=>promptAction('prepare',disk,path,refresh);
    return;
   }
   const list=s.entries||[];
   box.insertAdjacentHTML('beforeend',nav(s,disk.base)+`<div class="fm-list" role="list">
    ${list.map(row=>`<div role="listitem" class="fm-row">
     <div class="fm-item">${picture(row.dir)}<div>
      ${row.dir?button('open',`<bdi>${E(row.name)}</bdi>`,'text-link'):`<bdi>${E(row.name)}</bdi>`}
      <small class="muted">${row.dir?t('Папка','Folder'):bytes(row.size)}${row.modified>0?' · '+new Date(row.modified*1000).toLocaleString(panelLocale,{dateStyle:'short',timeStyle:'short'}):''}</small></div></div>
     <div class="actions" role="group" aria-label="${E(row.name)}">
      ${previewTag(row)?button('preview',t('Просмотр','Preview'),'text-link'):''}
      ${row.dir?'':`<a data-fm="download" class="text-link" download>${t('Скачать','Download')}</a>`}
      ${button('publish',t('Создать ссылку','Create link'),'text-link')}
      ${button('more',t('Действия','Actions'))}</div></div>`).join('')}
    </div>`+(list.length?'':`<p class="muted">${t('Папка пуста.','This folder is empty.')}</p>`)+pager(s)+
    `<p class="small muted">${t('До 2 ГиБ на файл. Скрытые и системные файлы не отображаются.','Up to 2 GiB per upload. Hidden and system files are not shown.')}</p>`);
   const input=get(box,'file');
   get(box,'upload').onclick=()=>input.click();
   get(box,'bin').onclick=()=>trashDialog(volume,path,refresh);
   get(box,'space').onclick=()=>spaceDialog(volume,path,refresh);
   get(box,'fetch-url').onclick=()=>fetchDialog(disk,path,false);
   get(box,'fetch-peer').onclick=()=>fetchDialog(disk,path,true);
   input.onchange=()=>{
    const file=input.files[0];input.value='';
    if(!file||!alive()||!input.isConnected)return;
    if(file.size>limit)return report(uiText('На USB можно сохранить файл размером до 2 ГиБ.'),true);
    if(Number.isFinite(s.free)&&file.size>s.free)return report(uiText('Недостаточно свободного места на USB-накопителе.'),true);
    promptAction('upload',disk,path,refresh,file);
   };
   get(box,'mkdir').onclick=()=>promptAction('mkdir',disk,path,refresh);
   const enter=(value,page=0)=>load(volume,value,page);
   bindNav(box,s,enter);
   $$('.fm-row',box).forEach((el,i)=>{
    const row=list[i],item=join(path,row.name);
    if(row.dir)get(el,'open').onclick=()=>enter(item);
    else get(el,'download').href='/api/usb-download?'+new URLSearchParams({volume,path:item,stamp:row.stamp});
    if(get(el,'preview'))get(el,'preview').onclick=()=>preview(row,get(el,'download').href);
    get(el,'publish').onclick=()=>publish({volume,path:item,folder:!!row.dir});
    get(el,'more').onclick=()=>promptAction('more',disk,path,refresh,row);
   });
  }
  function previewTag(row){
   if(row.dir)return '';
   if(/\.(png|jpe?g|gif|webp)$/i.test(row.name))return 'img';
   if(/\.(webm|mp4)$/i.test(row.name))return 'video';
   if(/\.(docx|odt)$/i.test(row.name)||row.size<=524288&&/\.(txt|log|json|csv|md)$/i.test(row.name))return 'pre';
   return '';
  }
  async function preview(row,href){
   if(!alive()||dialog.open||transfer)return;
   modal?.abort();
   const controller=modal=new AbortController(),tag=previewTag(row),view=document.createElement(tag),url=href+'&preview=1';
   dialog.classList.add('fm-preview');
   dialog.innerHTML=`<div class="dialog-head"><h2 id="fm-action"><bdi>${E(row.name)}</bdi></h2>${button('close',icon('close'),'icon-button')}</div>
    <p class="muted small" role="status">${t('Загрузка…','Loading…')}</p>
    <div class="dialog-actions"><a data-fm="save" class="button" download>${t('Скачать','Download')}</a></div>`;
   const note=$('[role=status]',dialog);
   note.after(view);
   get(dialog,'save').href=href;
   controller.signal.onabort=()=>{
    view.onerror=view.onload=view.onloadedmetadata=null;
    if(tag==='video'){view.pause();view.removeAttribute('src');view.load()}
    dialog.classList.remove('fm-preview');dialog.replaceChildren();
   };
   const close=()=>{controller.abort();dialog.close()};
   dialog.oncancel=e=>{e.preventDefault();close()};
   get(dialog,'close').onclick=close;
   get(dialog,'close').setAttribute('aria-label',t('Закрыть','Close'));
   dialog.showModal();
   const failed=()=>{
    if(controller.signal.aborted)return;
    view.remove();
    note.textContent=t('Предпросмотр недоступен. Скачайте файл или обновите список.','Preview unavailable. Download the file or refresh the list.');
   };
   if(tag==='pre'){
    try{
     const r=await fetch(url,{cache:'no-store',redirect:'error',signal:AbortSignal.any([controller.signal,AbortSignal.timeout(30000)])});
     if(!r.ok||!r.headers.get('Content-Type')?.startsWith('text/plain'))return failed();
     view.textContent=await r.text();
     note.textContent=/\.(docx|odt)$/i.test(row.name)?t('Только текст документа','Document text only'):'';
    }catch{failed()}
   }else{
    if(tag==='video'){view.controls=true;view.playsInline=true;view.preload='metadata'}
    else view.alt=row.name;
    view.onload=view.onloadedmetadata=()=>{note.textContent=''};
    view.onerror=failed;view.src=url;
   }
  }
  async function spaceDialog(volume,path,refresh){
   if(!alive()||dialog.open||transfer)return;
   modal?.abort();
   const controller=modal=new AbortController();
   const live=()=>alive()&&modal===controller&&dialog.open&&!controller.signal.aborted;
   const close=()=>{controller.abort();dialog.close();dialog.replaceChildren()};
   dialog.innerHTML=`<div class="dialog-head"><h2 id="fm-action">${t('Место на диске','Disk space')}</h2>${button('close',icon('close'),'icon-button')}</div>
    <div data-fm="usage" role="status">${t('Чтение…','Loading…')}</div>`;
   dialog.oncancel=e=>{e.preventDefault();close()};
   get(dialog,'close').onclick=close;
   get(dialog,'close').setAttribute('aria-label',t('Закрыть','Close'));
   dialog.showModal();
   const usage=get(dialog,'usage');
   try{
    const info=await api(endpoint,{action:'space',volume,path},AbortSignal.any([controller.signal,AbortSignal.timeout(15000)]));
    if(!live())return;
    usage.innerHTML=`<p>${t('Занято','Used')} · ${bytes(info.used)} / ${bytes(info.total)}</p>
     <progress max="${Number(info.total)||1}" value="${Number(info.used)}" aria-label="${t('Занято','Used')}"></progress>
     <p>${t('Свободно','Free')} · ${bytes(info.free)}<br>${t('Для записи','Available to write')} · ${bytes(info.available)}<br>${t('Резерв','Reserve')} · ${bytes(info.reserve)}</p>
     ${button('cleanup',t('Корзина и загрузки','Trash and downloads'))}
     <h3>${t('Крупные файлы','Largest files')}</h3>
     <bdi dir="ltr">${E('/'+path)}</bdi>
     <p class="muted small">${t('Папок','Folders')} · ${Number(info.folders)} · ${t('Файлов','Files')} · ${Number(info.files)}<br>${t('Учитываются видимые файлы в этой папке и подпапках. При перемещении в корзину место не освобождается.','Visible files in this folder and subfolders only. Moving files to trash does not release space.')}</p>
     ${info.partial?`<p class="note warn">${t('Показан неполный результат. Для уточнения откройте подпапку.','Partial result. Open a subfolder to narrow the scan.')}</p>`:''}
     <div class="fm-folders">${info.largest.map(f=>button('locate',`<bdi>${E(f.path)}</bdi> · ${bytes(f.size)}`,'text-link')).join('')}</div>`;
    get(usage,'cleanup').onclick=()=>{close();void trashDialog(volume,path,refresh)};
    $$('[data-fm=locate]',usage).forEach((el,i)=>el.onclick=()=>{
     const file=info.largest[i].path;close();void load(volume,up(file),info.largest[i].offset||0,t('Файл','File')+' · '+file);
    });
   }catch(e){if(live())usage.textContent=message(e)}
  }
  async function trashDialog(volume,path,refresh){
   if(!alive()||dialog.open||transfer)return;
   modal?.abort();
   const controller=modal=new AbortController();
   const live=()=>alive()&&modal===controller&&dialog.open&&!controller.signal.aborted;
   const close=()=>{if(!transfer){controller.abort();dialog.close();dialog.replaceChildren()}};
   dialog.innerHTML=`<div class="dialog-head"><h2 id="fm-action">${t('Корзина и загрузки','Trash and downloads')}</h2>${button('close',icon('close'),'icon-button')}</div>
    <p class="muted small">${t('Папка','Folder')} <bdi dir="ltr">${E('/'+path)}</bdi></p>
    <div class="fm-trash" role="list"></div><p class="error" role="alert"></p>`;
   dialog.oncancel=e=>{e.preventDefault();close()};
   get(dialog,'close').onclick=close;
   get(dialog,'close').setAttribute('aria-label',t('Закрыть','Close'));
   dialog.showModal();
   const rows=$('.fm-trash',dialog),err=$('[role=alert]',dialog);
   rows.textContent=t('Чтение…','Loading…');
   try{
    const list=await api(endpoint,{action:'trash-list',volume,path},AbortSignal.any([controller.signal,AbortSignal.timeout(30000)]));
    if(!live())return;
    rows.replaceChildren();
    const items=[...(list.entries||[]),...(list.partials||[]).map(entry=>({...entry,name:entry.name||(entry.plan?t('Копия по заданию','Backup plan')+' · '+entry.plan:entry.browser?t('Прерванная отправка из браузера','Interrupted browser upload'):t('Незавершённая загрузка','Incomplete download'))}))];
    if(!items.length)rows.textContent=t('Корзина и список загрузок этой папки пусты.','Trash and downloads are empty in this folder.');
    else{
     const sum=items.reduce((n,x)=>n+(x.dir?0:x.size),0);
     rows.textContent=t('Объём файлов без подпапок','File size excluding subfolders')+' · '+bytes(sum);
    }
    for(const entry of items){
     const el=document.createElement('div');
     el.setAttribute('role','listitem');
     el.innerHTML=`<div class="fm-item">${picture(entry.dir)}<div><bdi>${E(entry.name)}</bdi>
       <small class="muted">${entry.kind?t('Загрузка','Download')+' · '+bytes(entry.offset)+' / '+bytes(entry.total):entry.dir?t('Папка','Folder'):bytes(entry.size)}${entry.deleted>0?' · '+new Date(entry.deleted*1000).toLocaleString(panelLocale):''}</small></div></div>
       ${entry.kind==='https'?`<label class="small">${t('Исходная ссылка HTTPS','Original HTTPS URL')}<input data-fm="resume-url" type="url" autocomplete="off" spellcheck="false" maxlength="4096" required></label>`:''}
       ${entry.kind==='browser'?`<label class="small">${t('Выберите исходный файл для проверки SHA-256','Select the original file for a SHA-256 check')}<input data-fm="resume-file" type="file"></label><p class="small" role="status"></p>`:''}
       <div class="actions">${entry.kind?button('resume-partial',t('Продолжить','Resume'),'text-link'):''}${entry.partial?'':button('restore',t('Восстановить','Restore'),'text-link')}${button('purge',t('Удалить навсегда','Delete permanently'),'text-link')}</div>`;
     rows.append(el);
     for(const action of entry.kind?['resume-partial','purge']:entry.partial?['purge']:['restore','purge']){
      get(el,action).onclick=async()=>{
       if(!live()||transfer)return;
       if(action==='purge'&&!window.confirm(t('Удалить без возможности восстановления вместе с содержимым?','Permanently delete this item and its contents?')+'\n'+entry.name))return;
       transfer=controller;
       rows.inert=true;err.textContent='';
       try{
        const params={volume,path,id:entry.id,stamp:entry.stamp,confirm:true};
        if(action==='resume-partial'){
         if(entry.kind==='browser'){
          const file=get(el,'resume-file').files[0],label=$('[role=status]',el);
          if(!file||file.size!==entry.total){err.textContent=messages.usb_upload_mismatch;return}
          const source={volume,path,name:entry.name,size:file.size};
          const stop=new AbortController();
          const signal=AbortSignal.any([controller.signal,stop.signal]);
          const cancel=document.createElement('button');
          cancel.textContent=t('Прервать передачу','Stop transfer');
          cancel.onclick=()=>stop.abort();
          dialog.append(cancel);
          try{
           const token=await fileDigest(file,signal,n=>label.textContent='SHA-256 · '+Math.floor(100*n/file.size)+'%');
           const q={...source,action:'upload-state',persist:true,id:entry.id,stamp:entry.stamp,token};
           const state=await api(endpoint,q,AbortSignal.any([signal,AbortSignal.timeout(20000)]));
           if(!live()||signal.aborted)return;
           if(!Number.isSafeInteger(state?.offset)||state.offset!==entry.offset||state.offset<0||state.offset>=file.size)throw Error(messages.usb_checkpoint);
           await upload(file,source,signal,(n,total)=>label.textContent=bytes(n)+' / '+bytes(total),token,state.offset,true);
           if(live()){transfer=null;close();refresh(t('Файл загружен.','File uploaded.'))}
          }finally{cancel.remove();label.textContent=''}
          return;
         }
         const url=get(el,'resume-url');
         if(url&&!url.value.startsWith('https://')){err.textContent=messages.usb_source;return}
         const job=await api(endpoint,{...params,action,...(url?{url:url.value}:{})},AbortSignal.timeout(30000));
         if(!live())return;
         if(!job?.id)throw Error(messages.usb_pending);
         transfer=null;close();track(job);return;
        }
        const result=await api(endpoint,{...params,action:entry.partial?'discard-partial':action},AbortSignal.timeout(30000));
        if(!live())return;
        if(!result?.ok)throw Error(messages.usb_pending);
        transfer=null;close();
        refresh(action==='restore'?t('Восстановлено.','Restored.'):t('Удалено навсегда.','Deleted permanently.'));
       }catch(e){if(live())err.textContent=e.status?message(e):messages.usb_pending}
       finally{rows.inert=false;if(transfer===controller)transfer=null}
      };
     }
    }
   }catch(e){if(live()){rows.replaceChildren();err.textContent=message(e)}}
  }
  // A transfer is owned by this login. Re-opening the manager discovers
  // its progress in the normal list reply. Do not retry writes on timeout.
  let fetchTimer,fetchTurn=0;
  const fetchPanel=get(root,'fetch');
  function track(job,finished=false){
   clearTimeout(fetchTimer);
   const turn=++fetchTurn;
   const expanded=!!get(fetchPanel,'jobs')?.open;
   fetchPanel.replaceChildren();
   fetchPanel.hidden=cloud||!job;
   if(!job)return;
   const titles={
    connecting:t('Подключение…','Connecting…'),running:t('Выполняется','In progress'),
    checking:t('Запись на накопитель…','Saving to drive…'),stopping:t('Остановка…','Stopping…'),
    stopped:t('Загрузка остановлена.','Download stopped.'),paused:t('На паузе','Paused'),
    interrupted:t('Связь прервалась. Можно продолжить загрузку.','Connection lost. You can resume.'),
    done:t('Готово.','Done.'),failed:messages[job.error]||messages.usb_pending
   };
   const end=['failed','done','stopped'].includes(job.phase);
   const paused=['paused','interrupted'].includes(job.phase);
   const kinds={mirror:t('Зеркало папки','Folder mirror'),'restore-tskf':t('Восстановление файлов','Restore files'),snapshot:t('Хранилище','Storage'),folder:t('Папка с роутера','Router folder'),https:'HTTPS',peer:t('Файл с роутера','Router file'),archive:t('Создание ZIP','Create ZIP'),extract:t('Распаковка ZIP','Extract ZIP')};
   const describe=q=>(q.position?'№'+q.position+' · ':'')+(kinds[q.kind]||t('Задание','Job'))+' · '+q.id.slice(0,6);
   const details=document.createElement('span');
   details.textContent=(job.unattended?t('Автопродолжение','Resuming automatically')+' · ':job.auto_resume?t('Продолжение после перезапуска','Restart recovery enabled')+' · ':'')+(job.kind?describe(job)+' · ':'')+(titles[job.phase]||messages.usb_pending)+(job.total>=0?' · '+bytes(job.received)+' / '+bytes(job.total):'');
   fetchPanel.append(details);
   const completed=job.recent||[];
   if(job.queued||completed.length){
    const summary=document.createElement('span');
    const failed=completed.filter(q=>q.phase==='failed').length;
    summary.textContent=t('В очереди','Queued')+' · '+(job.queued||0)+' / 7'+(completed.length?' · '+t('Завершено','Finished')+' '+completed.length:'')+(failed?' · '+t('Ошибок','Failed')+' '+failed:'');
    if(failed)summary.className='error';
    fetchPanel.append(summary);
   }
   fetchPanel.className=job.phase==='failed'?'note warn':'note';
   const current=()=>alive()&&turn===fetchTurn;
   async function control(op,pending){
    if(!current())return;
    if(op==='empty'&&!window.confirm(t('Снять все задания с очереди? Текущее задание продолжится.','Remove pending jobs and keep the current job running?')))return;
    if(op==='remove'&&!window.confirm(t('Снять задание с очереди?','Remove this pending job?')))return;
    if(op==='stop'&&!window.confirm(t('Остановить загрузку? Несохранённые данные будут удалены.','Stop downloading and discard partial data?')))return;
    clearTimeout(fetchTimer);
    const seq=++fetchTurn;
    fetchPanel.inert=true;
    try{
     const result=await api(endpoint,{action:'fetch-'+op,id:job.id,...(pending?{pending}:{})},AbortSignal.timeout(15000));
     if(!alive()||seq!==fetchTurn)return;
     track(op==='clear'?null:result,true);
    }catch{
     if(!alive()||seq!==fetchTurn)return;
     fetchPanel.textContent=messages.usb_pending;
    }finally{if(alive())fetchPanel.inert=false}
   }
   function action(key,label){
    fetchPanel.insertAdjacentHTML('beforeend',button(key,label,'text-link'));
    get(fetchPanel,key).onclick=()=>control(key);
   }
   if(!end&&job.total>0){
    const progress=document.createElement('progress');
    progress.max=job.total;progress.value=job.received;
    progress.setAttribute('aria-label',titles.running);fetchPanel.append(progress);
   }
   if(paused)action('resume',t('Продолжить','Resume'));
   if(job.phase==='running'&&job.resumable&&job.received<job.total)action('pause',t('Пауза','Pause'));
   if(paused||['running','connecting'].includes(job.phase))action('stop',t('Остановить','Stop'));
   if(job.queued)action('empty',t('Очистить очередь','Clear queue'));
   if(end)action('clear',t('Закрыть','Dismiss'));
   if(job.queue?.length||completed.length){
    const list=document.createElement('details');
    list.dataset.fm='jobs';list.open=expanded;
    const label=document.createElement('summary');label.textContent=t('Задания','Jobs');
    list.append(label);
    for(const [i,q] of (job.queue||[]).entries()){
     const line=document.createElement('div');line.className='actions';
     line.textContent=(i+1)+'. '+describe(q);
     if(i>0){
      line.insertAdjacentHTML('beforeend',button('first',t('В начало','Move to top'),'text-link'));
      get(line,'first').onclick=()=>control('first',q.id);
     }
     line.insertAdjacentHTML('beforeend',button('remove',t('Убрать','Remove'),'text-link'));
     get(line,'remove').onclick=()=>control('remove',q.id);
     list.append(line);
    }
    for(const q of completed){
     const line=document.createElement('p');
     line.className=q.phase==='failed'?'error':'muted';
     line.textContent=describe(q)+' · '+(q.phase==='failed'?messages[q.error]||messages.usb_pending:titles[q.phase]);
     list.append(line);
    }
    fetchPanel.append(list);
   }
   if(!end)fetchTimer=setTimeout(()=>control('state'),paused?8000:1700);
   if(finished&&job.phase==='done'&&!dialog.open&&!transfer)void load(location.volume,location.path,0);
  }
  // No plan reads during normal browsing. Saving always requires a preview
  // of the current source, exact destination and plan store revision.
  async function planDialog(disk,path,draft=null){
   if(!owner||!alive()||dialog.open||transfer)return;
   modal?.abort();
   const controller=modal=new AbortController();
   const live=()=>alive()&&modal===controller&&dialog.open&&!controller.signal.aborted;
   const close=()=>{if(!transfer){controller.abort();dialog.close();dialog.replaceChildren()}};
   const title=t('Копии и общие папки','Backups and shared folders');
   const kinds={backup:t('Резервная копия','Backup'),sync:t('Копирование в одну сторону','One-way sync'),exchange:t('Двусторонняя синхронизация','Two-way sync'),shared:t('Общая папка','Shared folder'),cleanup:t('Автоочистка корзины','Automatic trash cleanup')};
   const conflicts={skip:t('Пропустить разные файлы','Skip differing files'),both:t('Сохранить обе версии','Keep both versions'),
    local:t('Приоритет этого роутера','Prefer this router'),peer:t('Приоритет другого роутера','Prefer the other router')};
   const direction=policy=>policy==='peer'?t('Разные файлы будут заменены на этом роутере. На другом выберите «Приоритет этого роутера».','Differing files on this router will be replaced. On the other router choose “Prefer this router”.'):
    policy==='local'?t('Разные файлы будут заменены на другом роутере. На нём выберите «Приоритет другого роутера».','Differing files on the other router will be replaced. On that router choose “Prefer the other router”.'):'';
   const exchangeNote=policy=>direction(policy)?direction(policy)+' '+t('Прежняя версия останется рядом с суффиксом .tsk-conflict-… до ручной очистки.','The old version stays beside the file with a .tsk-conflict-… suffix until manually removed.'):t('На другом роутере выберите такое же правило конфликтов. Замены файлов нет.','Choose the same conflict policy on the other router. Existing files are preserved.');
   const cadence=h=>h===0.25?t('Каждые 15 минут','Every 15 minutes'):h?t('Каждые ','Every ')+h+t(' ч',' h'):t('Вручную','Manual');
   const when=at=>new Date(at*1000).toLocaleString(panelLocale,{dateStyle:'short',timeStyle:'short'});
   const driveName=id=>drives.find(d=>d.id===id)?.name||('USB · '+id.slice(-6));
   const format=p=>E(driveName(p.volume))+' · <bdi dir="ltr">'+E('/'+p.path)+'</bdi>';
   const sourceText=src=>src.peer?'<bdi>'+E(src.peer)+'</bdi> · USB '+E(src.volume.slice(-6))+' · <bdi dir="ltr">'+E('/'+src.path)+'</bdi>':format(src);
   const statuses={idle:t('Ожидает запуска','Waiting'),done:t('Выполнено','Done'),unchanged:t('Изменений нет','No changes'),restored:t('Копия восстановлена','Copy restored'),interrupted:t('Операция прервана. Проверьте диск.','Interrupted. Check the drive.'),failed:t('Сбой. Проверьте доступ и оба накопителя.','Failed. Check permissions and both drives.')};
   dialog.innerHTML='<div class="dialog-head"><h2 id="fm-action">'+title+'</h2>'+button('close',icon('close'),'icon-button')+'</div><div class="fm-plans"></div><p role="alert" class="error"></p>';
   const body=$('.fm-plans',dialog),err=$('[role=alert]',dialog);
   dialog.oncancel=e=>{e.preventDefault();close()};
   get(dialog,'close').onclick=close;
   get(dialog,'close').setAttribute('aria-label',t('Закрыть','Close'));
   dialog.showModal();
   let state,loading=false;
   const request=async(payload,done,write=false)=>{
    if(!live()||loading||transfer)return;
    loading=true;
    if(write)transfer=controller;
    err.textContent='';
    body.inert=true;
    body.setAttribute('aria-busy','true');
    try{
     const data=await api(endpoint,payload,AbortSignal.any([controller.signal,AbortSignal.timeout(45000)]));
     if(!live())return;
     if(write)transfer=null;
     done(data);
    }catch(e){
     if(!live())return;
     if(write&&!e.status){transfer=null;close();void load(location.volume,location.path,0,messages.usb_pending);return}
     if(e.message==='usb_changed'&&get(body,'save-plan')){
      get(body,'save-plan').hidden=true;get(body,'preview-plan').hidden=false;
     }
     err.textContent=message(e);
    }finally{
     if(transfer===controller)transfer=null;
     loading=false;
     body.inert=false;
     body.removeAttribute('aria-busy');
    }
   };
   const uploadRate=p=>p.vps_rate_kib?Number(p.vps_rate_kib)+' '+t('КиБ/с','KiB/s'):t('Без ограничения скорости','No speed limit');
   const putMode=t('Обычный PUT без докачки. При обрыве файл отправляется заново.','Single PUT without resume. Interrupted uploads restart from the beginning.');
   const patchMode=t('Докачка через PATCH при поддержке сервера. Иначе обычный PUT с повтором целиком.','Resume via PATCH when supported. Otherwise a single PUT restarts the entire upload.');
   function receive(s){
    if(!s?.revision||!Array.isArray(s.plans))throw Error(messages.usb_pending);
    state=s;
    if(draft)edit(draft);else show();
   }
   function refresh(){void request({action:'plan-list'},receive)}
   function show(){
    draft=null;
    err.textContent='';
    body.innerHTML='<div class="actions">'+button('plan-refresh',icon('refresh')+t('Обновить','Refresh'))+
     (disk?button('plan-peer',t('С другого роутера','From another router'))+button('plan-clean',kinds.cleanup):'')+'</div>'+
     '<p class="small muted">'+(disk?t('Для локальной копии откройте «Действия → Копии и версии» у файла или папки. Для синхронизации войдите в папку другого роутера.','For a local backup use Actions → Backups and versions on a file or folder. For sync open a folder on another router.'):t('Выберите накопитель для создания заданий.','Select a drive to add plans.'))+'</p>'+
     (state.plans.length?'':'<p class="note">'+t('Нет сохранённых заданий.','No saved plans.')+'</p>');
    get(body,'plan-refresh').onclick=refresh;
    if(disk){
     get(body,'plan-peer').onclick=()=>{close();void fetchDialog(disk,path,true)};
     get(body,'plan-clean').onclick=()=>edit({kind:'cleanup',source:{}});
    }
    for(const p of state.plans){
     const card=document.createElement('section'),running=p.id===state.running,shared=p.kind==='shared',cleanup=p.kind==='cleanup',exchange=p.kind==='exchange';
     card.className='fm-plan-card';
     const versions=(p.versions||[]).slice().reverse();
     const actions=(running?button('plan-stop',t('Остановить','Stop')):
      (shared||exchange&&p.paused?'':button('plan-run',cleanup?t('Проверить срок','Check retention'):(exchange||p.resume||p.vps_resume)&&p.last?t('Сверить и продолжить','Compare and resume'):t('Запустить','Run now')))+
      (p.hours||exchange?button('plan-pause',p.paused?t('Возобновить','Resume'):t('Пауза','Pause')):'')+button('plan-remove',t('Убрать задание','Remove plan'),'text-link'));
     const status=running?t('Выполняется','Running'):statuses[p.status]||messages[p.status]||messages.usb_pending;
     card.innerHTML='<h3><bdi>'+E(p.label)+'</bdi></h3><div class="small muted">'+kinds[p.kind]+
      (cleanup?' · '+p.days+t(' дн.',' days'):shared?'':' · '+cadence(p.minutes?0.25:p.hours))+(p.paused?' · '+t('Пауза','Paused'):'')+'</div>'+
      '<p class="small">'+(cleanup?'':sourceText(p.source)+(shared?'':exchange?' ↔ ':' → '))+(shared?'':format(p))+'</p>'+
      (exchange?'<p class="small">'+conflicts[p.conflict]+' · '+t('Получено','Received')+' '+(p.copied||0)+' · '+t('Конфликтов','Conflicts')+' '+(p.conflicts||0)+'</p>':'')+
      (p.expire_days?'<p class="small">'+t('В корзину через','Move to trash after')+' '+p.expire_days+t(' дн.',' days')+'</p>':'')+
      (p.vps?'<p class="small">VPS · '+t('Подтверждено','Verified')+' '+versions.filter(v=>v.remote).length+' / '+versions.length+' · '+uploadRate(p)+'<br>'+(p.vps_resume?patchMode:putMode)+'</p>':'')+
      (p.resume?'<p class="small">'+t('Продолжение после обрыва','Resume after interruption')+' · '+E(p.id.slice(0,8))+'</p>':'')+
      (shared?'':'<div role="status" class="small">'+E(status)+(p.last?' · '+when(p.last):'')+
       (cleanup&&p.last?' · '+t('Очищено','Purged')+' '+(p.cleaned||0):'')+(p.next&&!p.paused&&!running?'<br>'+t('Следующий запуск','Next run')+' · '+when(p.next):'')+'</div>')+
      '<div class="actions">'+(p.source.peer&&disk?button('plan-open',t('Открыть на роутере','Browse on router')):'')+actions+'</div>';
     body.append(card);
     if(get(card,'plan-open'))get(card,'plan-open').onclick=()=>{close();void fetchDialog(disk,path,true,p.source)};
     const command=(action,question,version)=>{
      if(!live()||loading||!window.confirm(question+'\n'+p.label+(version?'\n'+version:'')))return;
      void request({action,revision:state.revision,id:p.id,confirm:true,...(version?{version}:{})},data=>{
       if(action==='plan-run'||action==='plan-restore'||action==='plan-vps-restore'){
        if(!data?.id)throw Error(messages.usb_pending);
        close();track(data);
       }else receive(data);
      },true);
     };
     const prompts={
      'plan-stop':t('Остановить задание? Уже выполненные действия сохранятся.','Stop this plan? Completed actions will remain.'),
      'plan-run':cleanup?t('Удалить безвозвратно объекты этой корзины с истёкшим сроком?','Permanently delete expired items from this trash?'):exchange?t('Сверить обе папки и продолжить обмен?','Compare both folders and resume?')+'\n'+exchangeNote(p.conflict):t('Проверить источник и запустить задание с сохранёнными параметрами хранения?','Check the source and run with the saved retention settings?'),
      'plan-pause':exchange?(p.paused?t('Разрешить обмен в обе стороны?','Allow two-way sync?'):t('Приостановить обмен в обе стороны?','Pause two-way sync?')):p.paused?t('Возобновить расписание со следующей минуты?','Resume on the next scheduled check?'):t('Приостановить расписание?','Pause this schedule?'),
      'plan-remove':p.vps?t('Убрать задание и доступ к восстановлению через эту историю? Архивы останутся на VPS.','Remove this plan and its recovery history? Archives stay on the VPS.'):t('Убрать задание и его историю? Файлы останутся на диске.','Remove this plan and its history? Files will stay on disk.')
     };
     for(const [key,prompt] of Object.entries(prompts))if(get(card,key))get(card,key).onclick=()=>command(key,prompt);
     if(!versions.length)continue;
     const latest=button('version-current',t('Открыть последнюю версию','Open latest version'),'text-link');
     card.insertAdjacentHTML('beforeend',latest);
     get(card,'version-current').onclick=()=>{close();void load(p.volume,join(p.path,versions[0].name))};
     const list=document.createElement('details');
     list.innerHTML='<summary>'+t('История версий','Version history')+' · '+versions.length+' / '+(p.keep||12)+' · '+bytes(versions.reduce((n,v)=>n+v.bytes,0))+' / '+bytes((p.quota_mib||8192)*2**20)+'</summary>';
     card.append(list);
     for(const v of versions){
      const row=document.createElement('div');
      row.className='fm-version';
      const upload=p.vps?'<small>'+ (v.remote?t('VPS проверен','VPS verified'):t('VPS не подтверждён','VPS unverified'))+
       (v.upload==='patch'?' · PATCH':v.upload==='put'?' · '+putMode:'')+'</small>':'';
      row.innerHTML='<bdi>'+E(v.name)+'</bdi><small class="muted">'+when(v.at)+' · '+bytes(v.bytes)+'</small>'+upload+'<div class="actions">'+button('version-open',t('Открыть','Open'),'text-link')+
       button('version-dav',t('Права WebDAV','WebDAV permissions'),'text-link')+
       (v.remote&&!running?button('vps-restore',t('Восстановить с VPS','Restore from VPS'),'text-link'):'')+
       (!running?button('version-restore',t('Восстановить в новую папку','Restore to new folder'),'text-link'):'')+'</div>';
      list.append(row);
      get(row,'version-open').onclick=()=>{close();void load(p.volume,join(p.path,v.name))};
      get(row,'version-dav').onclick=()=>{close();publish({volume:p.volume,path:join(p.path,v.name),webdav:true})};
      if(get(row,'vps-restore'))get(row,'vps-restore').onclick=()=>command('plan-vps-restore',t('Загрузить зашифрованную копию с VPS и восстановить в новую папку?','Download the encrypted VPS backup and restore to a new folder?'),v.name);
      if(!running)get(row,'version-restore').onclick=()=>command('plan-restore',t('Проверить содержимое и восстановить рядом в новую папку Restore-…?','Verify contents and restore next to this version in a new Restore-… folder?'),v.name);
     }
    }
   }
   function edit(item){
    draft=item;
    const remote=item.kind==='sync',clean=item.kind==='cleanup',src=item.source;
    const suggested=clean?'Trash-'+(path.split('/').at(-1)||disk.id.slice(-6)):src.path.split('/').at(-1);
    body.innerHTML='<form autocomplete="off"><div data-fm="details">'+
     (remote?'<label>'+t('Действие','Action')+'<select data-fm="plan-kind"><option value="sync">'+kinds.sync+'</option><option value="exchange">'+kinds.exchange+'</option><option value="shared">'+kinds.shared+'</option></select></label>':'<h3>'+kinds[item.kind]+'</h3>')+
     '<p class="small">'+(clean?format({volume:disk.id,path}):sourceText(src))+'</p>'+
     '<label>'+t('Название','Name')+'<input data-fm="plan-label" required maxlength="80" value="'+E(suggested)+'"></label>'+
     (clean?'<label>'+t('Хранить с первой проверки','Keep from first check')+'<select data-fm="plan-days">'+[7,30,90].map(d=>'<option value="'+d+'" '+(d===30?'selected':'')+'>'+d+t(' дн.',' days')+'</option>').join('')+'</select></label>':
     '<div data-fm="destination"><label>'+t('Накопитель для копий','Destination drive')+'<select data-fm="plan-disk">'+drives.map(v=>'<option value="'+E(v.id)+'" '+(v.id===disk.id?'selected':'')+'>'+E(v.name)+'</option>').join('')+'</select></label>'+
     '<label>'+t('Существующая папка от корня диска','Existing folder from drive root')+'<input data-fm="plan-dir" value="'+E(path)+'" placeholder="/" maxlength="2048"></label>'+
     '<label>'+t('Расписание','Schedule')+'<select data-fm="plan-hours">'+[0,0.25,1,6,24,168].map(h=>'<option value="'+h+'">'+cadence(h)+'</option>').join('')+'</select></label></div>')+
     (remote?'<label data-fm="exchange-options" hidden>'+t('Если имена совпадают','If names match')+'<select data-fm="plan-conflict"><option value="skip">'+conflicts.skip+'</option><option value="both">'+conflicts.both+'</option><option value="local">'+conflicts.local+'</option><option value="peer">'+conflicts.peer+'</option></select></label>':'')+
     (!clean?'<details data-fm="retention"><summary>'+t('Продолжение, квота, хранение и VPS','Resume, quota, retention and VPS')+'</summary>'+
      '<label class="fm-resume"><input type="checkbox" data-fm="plan-resume">'+t('Продолжать с места обрыва','Resume interrupted copies')+'</label>'+
      '<p class="muted small">'+t('Нужно место ещё для одной копии. При изменении источника удалите незавершённую копию по номеру задания в «Корзина и загрузки».','Requires space for one extra copy. If the source changes, remove the partial by plan ID in Trash and downloads.')+'</p>'+
      '<label>'+t('Максимум версий','Maximum versions')+'<input data-fm="keep" type="number" min="1" max="12" value="12" required></label>'+
      '<label>'+t('Квота на задание, МиБ','Plan quota, MiB')+'<input data-fm="quota" type="number" min="1" max="8192" value="8192" required></label>'+
      '<label>'+t('Перемещать старые версии в корзину','Move old versions to trash')+'<select data-fm="expire"><option value="0">'+t('Выключено','Off')+'</option>'+[7,30,90].map(d=>'<option value="'+d+'">'+d+t(' дн.',' days')+'</option>').join('')+'</select></label>'+
      '<p class="muted small">'+t('Последняя версия останется. При заполнении квоты задание остановится. Корзина занимает место.','The latest version stays. Reaching the quota pauses new copies. Trash still takes disk space.')+'</p>'+
      '<label class="fm-resume"><input type="checkbox" data-fm="vps">'+t('Зашифрованная копия на VPS','Encrypted VPS backup')+'</label>'+
      '<div data-fm="vps-settings" hidden><label class="fm-resume"><input type="checkbox" data-fm="vps-resume">'+t('Продолжать отправку на VPS после обрыва','Resume interrupted VPS uploads')+'</label>'+
      '<p class="small muted" data-fm="vps-method"></p>'+
      '<label>'+t('Скорость отправки на VPS, КиБ/с','VPS upload limit, KiB/s')+'<input data-fm="vps-rate" type="number" min="0" max="1048576" step="1" value="0" required></label>'+
      '<p class="small muted">'+t('0 снимает ограничение. На запуск отводится 30 минут. Оставьте время на проверку архива.','0 means unlimited. Allow time for verification within the 30-minute run.')+'</p></div>'+
      '<p class="small muted">'+t('Используются HTTPS WebDAV и пароль архива из расписания копий панели. Автоудаление версий отключается. Сохраните пароль и историю задания для восстановления.','Uses HTTPS WebDAV and the passphrase from the panel backup schedule. Version expiry is disabled. Keep the passphrase and plan history for recovery.')+'</p></details>':'')+
     '<p class="muted small" data-fm="plan-hint"></p></div><div role="status" data-fm="plan-review"></div>'+
     '<div class="dialog-actions">'+button('preview-plan',t('Проверить','Preview'))+button('save-plan',t('Подтвердить','Confirm'),'primary')+button('cancel',t('Отмена','Cancel'))+'</div></form>';
    const form=$('form',body),save=get(body,'save-plan'),preview=get(body,'preview-plan'),review=get(body,'plan-review');
    if(remote&&item.exchange)get(body,'plan-kind').value='exchange';
    const kind=()=>get(body,'plan-kind')?.value||item.kind;
    form.onsubmit=e=>e.preventDefault();
    let payload;
    const resetReview=()=>{
     payload=null;save.hidden=true;preview.hidden=false;review.textContent='';err.textContent='';
     const shared=kind()==='shared';
     const exchange=kind()==='exchange';
     if(remote)get(body,'exchange-options').hidden=!exchange;
     if(!clean){
      const schedule=get(body,'plan-hours'),quarter=schedule.querySelector('option[value="0.25"]');
      quarter.hidden=quarter.disabled=!exchange;
      if(!exchange&&schedule.value==='0.25')schedule.value='0';
     }
     if(!clean){
      get(body,'retention').hidden=shared||exchange;
      get(body,'keep').disabled=get(body,'quota').disabled=shared||exchange;
      get(body,'expire').disabled=get(body,'vps').checked;
      const vps=!shared&&!exchange&&get(body,'vps').checked;
      get(body,'vps-settings').hidden=get(body,'vps-rate').disabled=get(body,'vps-resume').disabled=!vps;
      get(body,'vps-method').textContent=get(body,'vps-resume').checked?
       t('Для докачки нужны sabredav-partialupdate, сильный ETag и MOVE. На VPS до проверки остаётся зашифрованный файл .part. При отсутствии поддержки используется обычный PUT с повтором целиком.','Resume requires sabredav-partialupdate, a strong ETag and MOVE. An encrypted .part file stays on the VPS until verified. Unsupported servers use a single PUT with a full retry.'):putMode;
      if(get(body,'vps').checked)get(body,'expire').value='0';
     }
     if(!clean)get(body,'destination').hidden=shared;
     get(body,'plan-hint').textContent=clean?t('Раз в сутки навсегда удаляет только записи корзины этой папки с истёкшим сроком. Отсчёт начинается с первой проверки, после изменений начинается заново.','Once a day permanently deletes expired trash items in this folder only. Retention starts at first check and restarts after changes.'):
      shared?t('Ярлык общей папки в этой панели. Действующие права не меняются.','A shortcut to a shared folder in this panel. Existing permissions stay unchanged.'):
      exchange?t('Выберите вложенную папку и подтвердите встречное задание на другом роутере. Расписание достаточно настроить на одной стороне. Удаление не переносится. ','Use a subfolder and approve a reverse plan on the other router. Schedule just one side. Deletions do not propagate. ')+exchangeNote(get(body,'plan-conflict').value):
      t('При изменениях создаётся новая папка со всеми видимыми файлами. Без замены и удаления. До 512 объектов, 2 ГиБ и 30 минут за раз. На задание до 12 версий или 8 ГиБ.','Changes create a new folder with all visible files. No overwrites or deletions. Up to 512 items, 2 GiB and 30 minutes per run. Up to 12 versions or 8 GiB per plan.');
    };
    form.oninput=resetReview;
    form.onchange=resetReview;
    if(!clean)get(body,'plan-disk').onchange=e=>{get(body,'plan-dir').value=drives.find(d=>d.id===e.target.value)?.base||''};
    resetReview();
    get(body,'cancel').onclick=show;
    preview.onclick=()=>{
     if(!form.reportValidity()||loading)return;
     const label=get(body,'plan-label').value,shared=kind()==='shared';
     if(!valid(label)){err.textContent=messages.usb_invalid;return}
     const spec={kind:kind(),label,source:src,volume:clean||shared?disk.id:get(body,'plan-disk').value,path:clean||shared?path:get(body,'plan-dir').value.replace(/^\/+|\/+$/g,''),hours:clean?24:shared?0:+get(body,'plan-hours').value,days:clean?+get(body,'plan-days').value:0};
     if(kind()==='exchange'){
      if(!spec.path||spec.path===drives.find(d=>d.id===spec.volume)?.base){err.textContent=messages.usb_invalid;return}
      spec.conflict=get(body,'plan-conflict').value;
      if(spec.hours===0.25){spec.hours=0;spec.minutes=15}
     }else if(!clean&&!shared){
      if(+get(body,'keep').value!==12)spec.keep=+get(body,'keep').value;
      if(+get(body,'quota').value!==8192)spec.quota_mib=+get(body,'quota').value;
      if(+get(body,'expire').value)spec.expire_days=+get(body,'expire').value;
      if(get(body,'vps').checked){
       spec.vps=true;
       if(get(body,'vps-resume').checked)spec.vps_resume=true;
       if(+get(body,'vps-rate').value)spec.vps_rate_kib=+get(body,'vps-rate').value;
      }
      if(get(body,'plan-resume').checked)spec.resume=true;
     }
     const data={revision:state.revision,spec};
     void request({action:'plan-preview',...data},s=>{
      if(!s?.proof)throw Error(messages.usb_pending);
      payload={action:'plan-save',...data,proof:s.proof,confirm:true};
      review.className='note';
      review.innerHTML=shared?sourceText(src):format(spec)+'<br>'+t('Объектов','Items')+' · '+s.count+(clean?' · '+spec.days+t(' дн.',' days'):' · '+bytes(s.bytes)+' · '+cadence(spec.minutes?0.25:spec.hours))+
       (spec.hours||spec.minutes?'<br>'+t('Первый запуск после подтверждения в течение минуты. Расписание работает и после выхода из панели.','First run within a minute of confirmation. Scheduling continues after sign-out.'):'');
      if(spec.conflict)review.innerHTML+='<br>'+t('Объектов на этом роутере','Local items')+' · '+Number(s.outgoing)+' · '+conflicts[spec.conflict]+'<br>'+exchangeNote(spec.conflict);
      if(spec.conflict&&Array.isArray(s.comparison?.differences)){
       const labels={unchecked:t('Не проверено за 20 секунд','Not checked within 20 seconds'),remote:t('Только на другом роутере','Only on the other router'),local:t('Только здесь','Only here'),type:t('Разные типы','Type mismatch'),different:t('Разное содержимое','Different content')};
       const rows=s.comparison.differences;
       review.innerHTML+=`<details class="fm-differences" open><summary>${t('Сравнение папок','Folder comparison')} · ${t('Различий','Differences')} ${rows.length-Number(s.comparison.unchecked||0)} · ${t('Совпало','Identical')} ${Number(s.comparison.same)}${s.comparison.unchecked?' · '+t('Не проверено','Unchecked')+' '+Number(s.comparison.unchecked):''}</summary>
        <div class="fm-folders">${rows.map(x=>`<div><bdi dir="ltr">${E(x.name)}</bdi> · ${E(Object.hasOwn(labels,x.kind)?labels[x.kind]:'—')}${x.kind==='different'?' · '+bytes(x.remote)+' / '+bytes(x.local):''}</div>`).join('')}</div>
        <small>${t('Показаны видимые объекты. Размеры указаны в порядке «другой роутер / этот роутер».','Visible items only. Sizes are shown in remote / local order.')}</small></details>`;
      }
      if(spec.expire_days)review.innerHTML+='<br>'+t('В корзину через','Move to trash after')+' '+spec.expire_days+t(' дн.',' days');
      if(spec.vps){
       review.innerHTML+='<br>VPS · HTTPS WebDAV · '+E(s.storage)+' · '+uploadRate(spec)+'<br>'+(spec.vps_resume?patchMode:putMode);
       if(spec.vps_rate_kib&&s.bytes>=spec.vps_rate_kib*1024*1800)review.innerHTML+='<br>'+t('При этой скорости одной попытки не хватит. Для обычного PUT повысьте скорость.','This speed needs multiple attempts. Raise the limit for single PUT uploads.');
      }
      save.hidden=false;preview.hidden=true;
     });
    };
    save.onclick=()=>{if(payload&&!loading)void request(payload,data=>{draft=null;receive(data)},true)};
    decorateFields(form);
   }
   body.textContent=t('Чтение…','Loading…');
   refresh();
  }
  // Both actions below require a fresh read and a separate explicit choice.
  async function reviewDialog(mirror,diskName,peerName){
   if(!alive()||transfer||dialog.open)return;
   modal?.abort();
   const controller=modal=new AbortController();
   const live=()=>alive()&&modal===controller&&dialog.open&&!controller.signal.aborted;
   const close=()=>{if(!transfer){controller.abort();dialog.close();dialog.replaceChildren()}};
   const title=mirror?t('Зеркало папки','Folder mirror'):queueTitle;
   dialog.innerHTML=`<div class="dialog-head"><h2 id="fm-action">${title}</h2>${button('close',icon('close'),'icon-button')}</div>
    <div class="fm-review">
     ${mirror?`<p><bdi>${E(peerName)} · /${E(mirror.source.path)}</bdi> → <bdi>${E(diskName)} · /${E(mirror.path)}</bdi></p>
      <p class="small">${t('Разовая замена содержимого локальной папки видимыми файлами источника. Прежняя папка целиком попадёт в корзину родительской папки. Нужны место для полной копии и поддержка обмена папок на USB.','One-time replacement of the local folder contents with the visible source files. The old folder goes to the parent folder’s trash. Requires room for a full copy and support for atomic folder exchange on USB.')}</p>`:
      `<p class="small">${t('Выберите незавершённые задания. Активные задания здесь не показаны. После запуска роутер проверит доступ к источнику. Задания без сохранённого прогресса начнутся заново.','Select unfinished jobs. Active jobs are hidden. The router will check access to the source when you start. Jobs without saved progress will restart from the beginning.')}</p>`}
     <p role="status">${mirror?t('Проверяю папки и содержимое файлов…','Checking folders and file contents…'):t('Чтение…','Loading…')}</p>
     <div data-fm="review-rows"></div><p class="error" role="alert"></p>
     <div class="dialog-actions" hidden>
      ${mirror?button('mirror-apply',t('Применить зеркало','Apply mirror'),'primary'):
       button('queue-run',t('Запустить выбранные','Run selected'),'primary')+button('queue-forget',t('Убрать из списка','Forget selected'))}
     </div>
    </div>`;
   dialog.oncancel=e=>{e.preventDefault();close()};
   get(dialog,'close').onclick=close;
   get(dialog,'close').setAttribute('aria-label',t('Закрыть','Close'));
   dialog.showModal();
   const review=$('.fm-review',dialog),rows=get(review,'review-rows'),label=$('[role=status]',review),err=$('[role=alert]',review);
   const actions=$('.dialog-actions',review);
   const apply=async payload=>{
    if(!live()||transfer)return;
    transfer=controller;
    review.inert=true;
    err.textContent='';
    try{
     const data=await api(endpoint,payload,AbortSignal.timeout(30000));
     if(!live())return;
     if(payload.action==='queue-forget'?data?.ok!==true:!data?.id)throw Error(messages.usb_pending);
     transfer=null;
     close();
     if(data.id)track(data);
     else void reviewDialog();
    }catch(error){
     if(!live())return;
     err.textContent=error.status?message(error):messages.usb_pending;
     if(!error.status||mirror)actions.hidden=true;
    }finally{if(transfer===controller)transfer=null;review.inert=false}
   };
   try{
    const request=mirror?{action:'mirror-preview',...mirror}:{action:'queue-list'};
    const data=await api(endpoint,request,AbortSignal.any([controller.signal,AbortSignal.timeout(mirror?1800000:30000)]));
    if(!live())return;
    if(mirror){
     if(!data.id||!Array.isArray(data.changes)||data.changes.filter(x=>x.op==='delete').length!==data.removed)throw Error(messages.usb_changed);
     if(!data.changes.length){label.textContent=t('Папки совпадают.','Folders match.');return}
     const titles={add:t('Добавить','Add'),replace:t('Заменить','Replace'),delete:t('Удалить','Delete')};
     label.textContent=t('Полная копия','Full copy')+' · '+bytes(data.bytes)+' · '+t('Подтвердите в течение 5 минут.','Confirm within 5 minutes.');
     for(const op of ['delete','replace','add']){
      const entries=data.changes.filter(x=>x.op===op);
      if(!entries.length)continue;
      const group=document.createElement('section');
      group.innerHTML=`<h3>${titles[op]} · ${entries.length}</h3>`;
      for(const row of entries){
       const size=op==='replace'?bytes(row.old)+' → '+bytes(row.size):bytes(op==='delete'?row.old:row.size);
       const line=document.createElement('div');
       line.innerHTML=`<bdi dir="ltr">${E(row.name)}${row.dir?'/':''}</bdi>${row.dir?'':` <small class="muted">${size}</small>`}`;
       group.append(line);
      }
      rows.append(group);
     }
     const run=get(review,'mirror-apply');
     if(data.removed){
      rows.insertAdjacentHTML('beforeend',`<label class="fm-resume"><input type="checkbox" data-fm="mirror-deletions">${t('Подтверждаю удаление лишних объектов из локальной папки','I confirm removal of extra items from the local folder')} · ${data.removed}</label>`);
      run.disabled=true;
      get(review,'mirror-deletions').onchange=e=>run.disabled=!e.target.checked;
     }
     run.onclick=()=>{
      if(run.disabled||!window.confirm(t('Заменить содержимое локальной папки по этому списку?','Replace the local folder contents according to this list?')+'\n'+diskName+' · /'+mirror.path))return;
      void apply({action:'mirror-apply',volume:mirror.volume,path:mirror.path,id:data.id,removed:data.removed,confirm:true});
     };
    }else{
     if(!data.revision||!Array.isArray(data.items))throw Error(messages.usb_changed);
     label.textContent=data.items.length?t('Доступно для восстановления','Saved jobs')+' · '+data.items.length:t('Нет сохранённых заданий для восстановления.','No saved jobs to recover.');
     if(!data.items.length)return;
     const run=get(review,'queue-run'),forget=get(review,'queue-forget');
     const blocked={owner:t('Данные владельца изменились. Создайте задание заново.','Owner credentials changed. Create a new job.'),disk:t('Подключите исходный накопитель','Reconnect the original drive'),source:t('Исходный объект изменён или отсутствует','Source changed or missing'),folder:t('Папка недоступна','Folder unavailable'),exists:messages.usb_exists};
     const types={archive:t('Создать ZIP','Create ZIP'),extract:t('Распаковать ZIP','Extract ZIP'),https:'HTTPS',peer:t('Файл с роутера','Router file'),folder:t('Папка с роутера','Router folder')};
     const choices=[];
     const selected=()=>choices.filter(x=>x.check.checked);
     const update=()=>{
      const jobs=selected();
      forget.disabled=!jobs.length;
      run.disabled=!jobs.length||jobs.some(x=>x.row.blocked||x.url&&!x.url.value.startsWith('https://'));
     };
     for(const row of data.items){
      const card=document.createElement('section');
      const zip=row.kind==='archive'||row.kind==='extract';
      const source=zip?'/'+row.path:row.peer?row.peer+' · /'+row.source:'';
      const destination='/'+join(zip?up(row.path):row.path,row.name);
      card.innerHTML=`<label class="fm-resume"><input type="checkbox" data-fm="queue-select"><bdi>${types[row.kind]} · ${E(row.label||row.volume.slice(0,12))}</bdi></label>
       <div>${source?`<bdi>${E(source)}</bdi> → `:''}<bdi dir="ltr">${E(destination)}</bdi></div>
       ${row.blocked?`<small class="error">${blocked[row.blocked]||messages.usb_changed}</small>`:
        `<small class="muted">${row.auto_resume?t('Автопродолжение после перезапуска','Automatic recovery after restart'):row.restart?t('Проверить сохранённую часть','Check saved progress'):t('Запустить заново','Start from the beginning')}</small>
         ${row.kind==='https'?`<label>${t('Исходная ссылка HTTPS','Original HTTPS URL')}<input data-fm="queue-url" type="url" autocomplete="off" spellcheck="false" maxlength="4096"></label>`:''}`}`;
      const check=get(card,'queue-select'),url=get(card,'queue-url');
      choices.push({row,check,url});
      check.onchange=update;
      if(url)url.oninput=update;
      rows.append(card);
     }
     update();
     for(const action of ['queue-run','queue-forget'])get(review,action).onclick=()=>{
      const jobs=selected(),ids=jobs.map(x=>x.row.id),urls={};
      const start=action==='queue-run';
      if(!jobs.length||!window.confirm((start?t('Запустить выбранные задания?','Run selected jobs?'):t('Убрать задания из списка? Файлы и неполные загрузки сохранятся.','Forget selected jobs? Files and partial downloads will remain.'))+' · '+ids.length))return;
      if(start)for(const job of jobs)if(job.url)urls[job.row.id]=job.url.value;
      void apply({action,ids,revision:data.revision,confirm:true,...(start?{urls}:{})});
     };
    }
    actions.hidden=false;
   }catch(error){if(live()){label.textContent='';err.textContent=message(error)}}
  }
  async function fetchDialog(disk,path,isPeer,bookmark=null,exchange=false){
   if(exchange&&(!isPeer||session.role!=='owner'||!path||path===disk.base))return;
   if(!alive()||transfer||dialog.open)return;
   modal?.abort();
   const controller=modal=new AbortController();
   const live=()=>alive()&&modal===controller&&dialog.open&&!controller.signal.aborted;
   const title=exchange?t('Папка на втором роутере','Folder on the second router'):isPeer?t('Копирование с роутера','Copy from router'):t('Скачать по ссылке','Download from URL');
   const name=isPeer?t('Имя файла или папки','File or folder name'):t('Имя файла','File name');
   dialog.innerHTML='<div class="dialog-head"><h2 id="fm-action">'+title+'</h2>'+button('close',icon('close'),'icon-button')+'</div>'+
    '<p class="muted small">'+t('Куда сохранить','Save to')+' · <bdi>'+E(disk.name)+'</bdi> · <bdi dir="ltr">'+E('/'+path)+'</bdi></p>'+
    '<form autocomplete="off"><div data-fm="details">'+
    (isPeer?'<label>'+t('Роутер','Router')+'<select data-fm="router" required disabled></select></label><div data-fm="remote"></div>':
     '<label>'+t('Прямая ссылка HTTPS','Direct HTTPS link')+'<input type="url" required maxlength="4096" data-fm="url" placeholder="https://example.org/file.zip" autocomplete="off" spellcheck="false"></label>')+
    '<label>'+name+'<input data-fm="name" maxlength="255" required></label>'+
    '<div data-fm="checkpoint"><label class="fm-resume"><input data-fm="restart" type="checkbox">'+t('Сохранять прогресс после перезапуска','Keep progress across restarts')+'</label>'+
    '<p class="muted small">'+t('Продолжите в разделе «Корзина и загрузки» этой папки. Для HTTPS повторите исходную ссылку, она не сохраняется.','Resume under Trash and downloads in this folder. Enter the original HTTPS URL again. It is never stored.')+'</p></div>'+(owner?isPeer?
    '<label class="fm-resume"><input type="checkbox" data-fm="save-queue">'+t('Сохранить задание в очереди','Keep job in saved queue')+'</label>'+
    '<div data-fm="auto-block" hidden><label class="fm-resume"><input type="checkbox" data-fm="auto-resume">'+t('Продолжить автоматически после перезапуска роутера или панели','Resume automatically after router or panel restart')+'</label>'+
    '<p class="muted small">'+t('Для папок и непустых файлов. Продолжение без входа возможно после проверки источника, диска и прав. Пауза отменяет автозапуск.','For folders and non-empty files. Resumes without signing in after source, drive and access checks. Pausing prevents automatic recovery.')+'</p></div>':queueOption:'')+'</div>'+
    '<p class="muted small">'+(isPeer?t('До 1 ТиБ на файл или папку и до 512 объектов. Обновите оба роутера. Для докачки папки нужно место на две копии. Изменённый источник требует новой передачи.','Up to 1 TiB per file or folder and 512 entries. Update both routers. Folder recovery requires room for two copies. Changed sources require a new transfer.'):t('До 2 ГиБ и 30 минут с учётом очереди и паузы. Запись без замены. Выход из учётной записи остановит загрузку.','Up to 2 GiB and 30 minutes including queue time and pauses. No overwrite. Signing out stops the download.'))+
    (isPeer?'':' '+t('Нужны прямая ссылка и известный размер. Пауза требует поддержки ETag и Range.','A direct link and known size are required. Pause requires ETag and Range support.'))+
    '</p><p class="error" role="alert"></p><div class="dialog-actions"><button type="submit" class="primary">'+(isPeer?t('Копировать','Copy'):t('Скачать','Download'))+'</button>'+button('cancel',t('Отмена','Cancel'))+'</div></form>';
   const form=$('form',dialog),submit=$('[type=submit]',form),err=$('[role=alert]',form),field=get(dialog,'name');
   const router=get(dialog,'router'),remote=get(dialog,'remote'),url=get(dialog,'url');
   const close=()=>{if(!transfer){controller.abort();dialog.close();dialog.replaceChildren()}};
   dialog.oncancel=e=>{e.preventDefault();close()};
   get(dialog,'close').onclick=close;
   get(dialog,'close').setAttribute('aria-label',t('Закрыть','Close'));
   get(dialog,'cancel').onclick=close;
   let selected,batch,seq=0;
   const automatic=get(dialog,'auto-resume'),progress=get(dialog,'restart'),save=get(dialog,'save-queue');
   if(exchange){
    field.disabled=field.closest('label').hidden=submit.hidden=true;
    get(dialog,'checkpoint').hidden=save.closest('label').hidden=true;
    $(':scope > p.small',form).textContent=t('Выберите роутер, откройте вложенную папку USB и проверьте параметры обмена.','Select a router, open a USB subfolder and review the sync settings.');
   }
   const syncAuto=()=>{
    if(!automatic)return;
    const available=batch?batch.length>=2&&batch.every(x=>x.directory||x.size>0):selected?.directory||selected?.size>0;
    get(dialog,'auto-block').hidden=!available;
    if(!available)automatic.checked=false;
    if(automatic.checked)progress.checked=save.checked=true;
    progress.disabled=save.disabled=automatic.checked;
   };
   if(automatic)automatic.onchange=syncAuto;
   submit.disabled=isPeer;
   decorateFields(dialog);
   dialog.showModal();
   form.onsubmit=async e=>{
    e.preventDefault();
    if(exchange||!live()||transfer||submit.disabled||isPeer&&!selected&&!batch)return;
    if(!batch&&!valid(field.value)){err.textContent=messages.usb_invalid;field.focus();return}
    if(!isPeer&&!url.value.startsWith('https://')){err.textContent=messages.usb_source;return}
    transfer=controller;
    submit.disabled=true;
    get(dialog,'details').inert=true;
    try{
     const payload=batch?{action:'copy-batch',confirm:true,volume:disk.id,path,items:batch,restart:get(dialog,'restart').checked}:{action:'fetch',confirm:true,volume:disk.id,path,name:field.value,
      ...(get(dialog,'restart').checked?{restart:true}:{}),
      ...(isPeer?{peer:selected}:{url:url.value})};
     if(save?.checked)payload.save_queue=true;
     if(automatic?.checked)payload.auto_resume=true;
     const data=await api(endpoint,payload,AbortSignal.timeout(15000));
     if(!live())return;
     if(!data?.id)throw Error(messages.usb_pending);
     transfer=null;
     close();
     track(data);
    }catch(ex){
     if(!live())return;
     if(!ex.status){transfer=null;close();void load(disk.id,path,0,messages.usb_pending);return}
     err.textContent=message(ex);
     get(dialog,'details').inert=false;
     submit.disabled=false;
    }finally{if(transfer===controller)transfer=null}
   };
   if(!isPeer){
    url.focus();
    let auto='';
    url.oninput=()=>{
     if(field.value&&field.value!==auto)return;
     let proposed='';
     try{proposed=decodeURIComponent(new URL(url.value).pathname.split('/').pop())}catch{}
     field.value=auto=valid(proposed)?proposed:'';
    };
    return;
   }
   const loading=t('Чтение…','Loading…');
   router.replaceChildren(new Option(loading,''));
   const signal=()=>AbortSignal.any([controller.signal,AbortSignal.timeout(40000)]);
   const empty=t('Нет доступных источников. В «Мои роутеры» на другом роутере разрешите этому узлу доступ к USB.','No sources available. In My routers on the other router, grant USB access to this node.');
   try{
    const fleet=await api('/api/fleet',undefined,signal());
    if(!live())return;
    const peers=fleet.ready?fleet.peers.filter(r=>r.id!==fleet.self.id&&r.online&&r.status==='ready'&&r.extras?.files):[];
    router.replaceChildren(new Option(t('Выберите роутер','Select router'),''),...peers.map(r=>new Option([r.name||r.id,r.ip].filter(Boolean).join(' · '),r.id)));
    if(!peers.length){err.textContent=empty;return}
    router.disabled=false;
    const browse=async(volume='',folder='',offset=0)=>{
     const turn=++seq,source=router.value,realm=fleet.realm;
     selected=batch=null;field.value='';submit.disabled=true;syncAuto();
     field.disabled=field.closest('label').hidden=exchange;
     get(dialog,'checkpoint').hidden=exchange;
     err.textContent='';
     remote.textContent=source?loading:'';
     if(!source)return;
     try{
      const data=await api('/api/fleet-extra',{source,realm,kind:'files',params:{action:'list',volume,path:folder,...(offset?{offset}:{})}},signal());
      if(!live()||turn!==seq)return;
      remote.replaceChildren();
      if(!volume){
       if(!data.volumes?.length){remote.textContent=t('Нет накопителей','No drives available');return}
       for(const v of data.volumes){
        const el=document.createElement('button');el.type='button';el.textContent=v.name;el.dataset.fm='peer-drive';el.onclick=()=>browse(v.id);remote.append(el);
       }
       return;
      }
      const drive=data.volumes.find(v=>v.id===volume);
      if(!drive||data.setup)throw Error(messages.usb_changed);
      remote.innerHTML=button('drives',t('К накопителям','Drives'),'text-link')+nav(data,drive.base)+'<div class="fm-folders"></div>'+pager(data);
      get(remote,'drives').onclick=()=>browse();
      bindNav(remote,data,(f,n)=>browse(volume,f,n));
      const rows=$('.fm-folders',remote);
      if(owner&&data.path&&data.path!==drive.base&&data.directory_stamp){
       rows.insertAdjacentHTML('beforebegin',button('plan-source',exchange?t('3 · Настроить обмен','3 · Set up sync'):t('Синхронизация или общая папка','Sync or add shared folder')));
       if(!exchange&&path&&path!==disk.base){
        rows.insertAdjacentHTML('beforebegin',button('mirror-preview',t('Зеркало в эту папку','Mirror into this folder')));
        get(remote,'mirror-preview').onclick=()=>{
         if(!live()||turn!==seq||transfer)return;
         close();
         void reviewDialog({volume:disk.id,path,source:{realm,peer:source,volume,path:data.path},stamp:data.directory_stamp},disk.name,router.selectedOptions[0].textContent);
        };
       }else if(!exchange){
        rows.insertAdjacentHTML('beforebegin',`<p class="muted small">${t('Для зеркала сначала откройте вложенную папку на этом роутере.','For a mirror, open a local subfolder first.')}</p>`);
       }
       get(remote,'plan-source').onclick=()=>{
        if(!live()||turn!==seq||transfer)return;
        close();
        void planDialog(disk,path,{kind:'sync',exchange,source:{realm,peer:source,volume,path:data.path,directory:true}});
       };
      }
      if(!exchange&&data.entries.length>1){
       rows.insertAdjacentHTML('beforebegin',`<label class="fm-resume"><input type="checkbox" data-fm="multi">${t('Выбрать несколько','Select multiple')}</label>
        <div class="fm-folders" data-fm="batch" hidden></div><div class="small muted" data-fm="batch-note" role="status"></div>`);
       const many=get(remote,'batch'),note=get(remote,'batch-note');
       get(remote,'multi').onchange=e=>{
        const enabled=e.target.checked;
        batch=enabled?[]:null;
        selected=null;syncAuto();field.value='';submit.disabled=true;err.textContent='';
        for(const other of rows.children)other.removeAttribute('aria-pressed');
        field.disabled=field.closest('label').hidden=rows.hidden=enabled;
        many.hidden=!enabled;many.replaceChildren();note.textContent='';
        get(dialog,'checkpoint').hidden=enabled;
        if(!enabled)return;
        const disabled=row=>!valid(row.name)||/[<>"*|]|\.(?:partial|deleted)$/u.test(row.name)||!row.dir&&row.size>peerLimit;
        const choices=data.entries.map(row=>({source,realm,volume,path:join(data.path,row.name),stamp:row.stamp,...(row.dir?{directory:true}:{size:row.size})}));
        many.innerHTML=data.entries.map((row,i)=>`<label class="fm-resume"><input type="checkbox" data-fm="peer-check" data-index="${i}" ${disabled(row)?'disabled':''}>${picture(row.dir)}<bdi>${E(row.name)}</bdi>${row.dir?'':' · '+bytes(row.size)}</label>`).join('');
        const check=()=>{
         batch=$$('input:checked',many).map(x=>choices[+x.dataset.index]);
         for(const input of $$('input',many))input.disabled=!input.checked&&(batch.length>=8||disabled(data.entries[+input.dataset.index]));
         get(dialog,'checkpoint').hidden=!batch.some(x=>x.directory||x.size>0);
         submit.disabled=batch.length<2;syncAuto();
         note.textContent=t('Выберите от 2 до 8 объектов на странице. Имена сохранятся. Можно продолжить файлы и целые папки.','Select 2–8 items on this page. Names are preserved. Resume files and whole folders after a restart.')+' · '+batch.length+' / 8';
        };
        many.onchange=check;check();
       };
      }
      if(exchange&&!data.entries.some(r=>r.dir))rows.textContent=t('Нет вложенных папок.','No subfolders.');
      else if(!data.entries.length)rows.textContent=t('Папка пуста.','This folder is empty.');
      for(const row of data.entries){
       if(exchange&&!row.dir)continue;
       const el=document.createElement('button'),item=join(data.path,row.name);
       el.type='button';el.dataset.fm='peer-file';el.className='text-link';
       el.innerHTML=picture(row.dir)+'<bdi>'+E(row.name)+'</bdi>'+(row.dir?'':' · '+bytes(row.size));
       el.disabled=!row.dir&&row.size>peerLimit;
       el.onclick=()=>{
        if(row.dir){void browse(volume,item);return}
        get(dialog,'checkpoint').hidden=false;
        selected={realm,source,volume,path:item,stamp:row.stamp,size:row.size};syncAuto();
        for(const other of rows.children)other.setAttribute('aria-pressed',String(other===el));
        field.value=row.name;submit.disabled=false;field.focus();
       };
       rows.append(el);
       if(row.dir&&!exchange){
        const copy=document.createElement('button');
        copy.type='button';copy.dataset.fm='peer-directory';copy.className='text-link';
        copy.textContent=t('Копировать папку','Copy folder')+' · '+row.name;
        copy.onclick=()=>{
         selected={realm,source,volume,path:item,stamp:row.stamp,directory:true};if(automatic)automatic.checked=false;syncAuto();
         get(dialog,'checkpoint').hidden=false;
         for(const other of rows.children)other.setAttribute('aria-pressed',String(other===copy));
         field.value=row.name;submit.disabled=false;field.focus();
         err.textContent='';
        };
        rows.append(copy);
       }
      }
     }catch(e){if(live()&&turn===seq){remote.replaceChildren();err.textContent=message(e)}}
    };
    router.onchange=()=>browse();
    if(bookmark){
     if(bookmark.realm!==fleet.realm||!peers.some(p=>p.id===bookmark.peer))throw Error(messages.usb_changed);
     router.value=bookmark.peer;
     await browse(bookmark.volume,bookmark.path);
    }
   }catch(e){if(live())err.textContent=message(e)}
  }
  function promptAction(mode,disk,path,refresh,row){
   if(!alive()||transfer)return;
   modal?.abort();
   const controller=modal=new AbortController();
   const signal=controller.signal;
   const volume=disk.id,name=row?.name||'',source=join(path,name);
   const titles={
    'restore-tskf':t('Восстановить из .tskf','Restore from .tskf'),
    archive:t('Создать ZIP-архив','Create ZIP'),extract:t('Распаковать ZIP','Extract ZIP'),trash:t('В корзину','Move to trash'),
    more:t('Действия','Actions'),mkdir:t('Создать папку','New folder'),prepare:t('Создать папку Entware','Set up Entware folder'),
    upload:t('Загрузить файл','Upload file'),move:t('Переместить','Move'),rename:t('Переименовать','Rename'),send:t('Отправить через Taildrop','Send via Taildrop')
   };
   const submitLabel={
    'restore-tskf':t('Проверить и восстановить','Verify and restore'),
    archive:titles.archive,extract:titles.extract,trash:titles.trash,
    mkdir:t('Создать','Create'),prepare:t('Создать','Create'),upload:t('Загрузить','Upload'),
    move:t('Переместить сюда','Move here'),rename:titles.rename,send:t('Отправить','Send')
   };
   const importing=mode==='restore-tskf';
   const zipped=mode==='archive'||mode==='extract'||importing;
   const proposed=importing?'Restore-'+name.slice(8,16):mode==='archive'?name+'.zip':mode==='extract'?name.slice(0,-4):name;
   const input=zipped||['mkdir','rename','upload'].includes(mode);
   const target=mode==='prepare'?'/opt/share/tsk-public':'/'+(mode==='upload'||mode==='mkdir'?path:source);
   dialog.innerHTML=`<div class="dialog-head"><h2 id="fm-action">${titles[mode]}</h2>
    <button type="button" class="icon-button" data-fm="close" aria-label="${t('Закрыть','Close')}">${icon('close')}</button></div>
    <p class="muted small"><bdi>${E(disk.name)}</bdi> · <bdi dir="ltr">${E(target)}</bdi></p>
    <form autocomplete="off">
     <div data-fm="details">
      ${mode==='more'?`<div class="fm-options">${button('rename',titles.rename)}${button('move',titles.move)}${row.dir?'':button('send',titles.send)}
       ${row.dir?button('permissions',t('Права устройств','Device permissions')):''}${button('archive',titles.archive)}${!row.dir&&name.toLowerCase().endsWith('.zip')?button('extract',titles.extract):''}
       ${owner&&!row.dir&&/^tsk-usb-[a-f0-9]{32}\.tskf$/.test(name)?button('restore-tskf',titles['restore-tskf']):''}
       ${owner?button('plan-new',t('Копии и версии','Backups and versions')):''}
       ${button('trash',titles.trash)}</div>`:''}
      ${input?`<label>${mode==='mkdir'||mode==='extract'||importing?t('Имя папки','Folder name'):mode==='rename'?t('Новое имя','New name'):t('Имя файла','File name')}<input data-fm="name" maxlength="255" value="${E(proposed)}" required></label>`:''}
      ${importing?`<label>${t('Пароль архива','Archive passphrase')}<input type="password" data-fm="archive-pass" autocomplete="off" minlength="12" maxlength="512" required></label>
       <p class="muted small">${t('Новая папка появится рядом с архивом после полной проверки. Нужно исходное имя файла. Пароль не сохраняется.','A new folder will appear next to the archive after verification. Keep the original file name. The passphrase is not saved.')}</p>`:''}
      ${zipped?`<p class="muted small">${t('Не более 512 объектов и 2 ГиБ. Скрытые и системные файлы останавливают операцию. Существующие файлы сохранятся.','Up to 512 items and 2 GiB. Hidden or system files stop the job. Existing files are kept.')}</p>`:''}
      ${zipped&&!importing&&owner?queueOption:''}
      ${mode==='trash'?`<p>${t('Переместить в корзину этой папки? Восстановить можно здесь же.','Move to this folder’s trash? You can restore the item here.')}</p>`:''}
      ${row?.dir&&['move','rename'].includes(mode)?`<p class="muted small">${t('Папки с общим доступом, скрытыми или системными файлами нельзя перемещать и переименовывать.','Shared folders and folders with hidden or system files cannot be moved or renamed.')}</p>`:''}
      ${mode==='prepare'?`<p>${t('Общий доступ останется выключенным.','Sharing will stay off.')}</p>`:''}
      ${mode==='upload'?`<p class="muted small">${bytes(row.size)} · ${t('Существующие файлы не заменяются.','Existing files will not be overwritten.')}</p>`:''}
      ${mode==='upload'&&row.size>2**20?`<label class="fm-resume"><input type="checkbox" data-fm="upload-keep">${t('Продолжить при обрыве связи','Allow resuming after interruption')}</label>
       <p class="small muted">${t('Для этого режима оставьте окно открытым.','Keep this dialog open for this mode.')}</p>
       <label class="fm-resume"><input type="checkbox" data-fm="upload-persist">${t('Продолжить после закрытия браузера','Allow resuming after closing the browser')}</label>
       <p class="small muted">${t('Перед отправкой браузер проверит весь файл. После входа откройте «Корзина и загрузки» в этой папке и выберите тот же файл.','The browser will check the entire file first. After sign-in, open Trash and downloads in this folder and select the same file.')}</p>`:''}
      ${mode==='send'?`<label>${t('Получатель','Recipient')}<select data-fm="target" disabled required><option value="">${t('Загружаю список…','Loading…')}</option></select></label>`:''}
      ${mode==='move'?`<h3>${t('Папка назначения','Destination folder')}</h3><div data-fm="destination"></div>`:''}
     </div>
     <div data-fm="pending" hidden><progress max="100" aria-label="${t('Ход передачи','Transfer progress')}"></progress><p role="status"></p></div>
     <p class="error" role="alert"></p>
     ${mode!=='more'?`<div class="dialog-actions">
      <button type="submit" class="primary" ${mode==='send'||mode==='move'?'disabled':''}>${submitLabel[mode]}</button>
      ${button('cancel',t('Отмена','Cancel'))}</div>`:''}
    </form>`;
   decorateFields(dialog);
   const form=$('form',dialog),submit=$('[type=submit]',form),err=$('[role=alert]',form),details=get(form,'details');
   const field=get(form,'name'),to=get(form,'target'),cancel=get(form,'cancel'),progress=get(form,'pending');
   let destination,revision,uploadKey,finished=false;
   const persistent=get(form,'upload-persist'),temporary=get(form,'upload-keep');
   if(persistent){
    persistent.onchange=()=>{if(persistent.checked)temporary.checked=false};
    temporary.onchange=()=>{if(temporary.checked)persistent.checked=false};
   }
   const live=()=>alive()&&modal===controller&&!signal.aborted&&dialog.open;
   const secret=get(form,'archive-pass');
   const close=()=>{if(secret)secret.value='';controller.abort();dialog.close()};
   function dismiss(){
    if(!transfer){close();return}
    if(window.confirm(t('Прервать операцию? Перед повтором проверьте результат.','Stop the operation? Check its result before retrying.')))controller.abort();
   }
   dialog.oncancel=e=>{e.preventDefault();dismiss()};
   get(dialog,'close').onclick=dismiss;
   if(cancel)cancel.onclick=dismiss;
   if(!dialog.open)dialog.showModal();
   if(mode==='more'){
    if(owner)get(dialog,'plan-new').onclick=()=>{if(live()){close();void planDialog(disk,path,{kind:'backup',source:{volume,path:source,directory:!!row.dir}})}};
    if(row.dir)get(dialog,'permissions').onclick=()=>{if(live()){close();publish({volume,path:source,webdav:true})}};
    for(const action of ['rename','move','send','archive','extract','restore-tskf','trash']){
     const choice=get(dialog,action);
     if(choice)choice.onclick=()=>promptAction(action,disk,path,refresh,row);
    }
    get(dialog,'rename').focus();
    return;
   }
   if(field){field.focus();field.select()}
   if(to){
    to.onchange=()=>{submit.disabled=!to.value};
    api('/api/taildrop',undefined,AbortSignal.any([signal,AbortSignal.timeout(30000)])).then(data=>{
     if(!live())return;
     if(!/^[a-f0-9]{64}$/.test(data.revision)||data.targets_error)throw Error(uiText('Не удалось обновить список получателей.'));
     const targets=data.targets||[];
     revision=data.revision;
     to.replaceChildren(new Option(t('Выберите устройство','Select device'),''));
     for(const p of targets)to.add(new Option(p.name+' · '+p.ip,p.id));
     if(!targets.length){err.textContent=uiText('Нет доступных получателей. Подключите второе устройство к Tailscale.');return}
     to.disabled=false;
     to.focus();
    }).catch(e=>{if(live())err.textContent=message(e)});
   }
   if(mode==='move'){
    const dest=get(form,'destination');
    async function choose(folder,offset=0){
     destination=undefined;submit.disabled=true;
     dest.textContent=t('Чтение накопителя…','Reading drive…');
     err.textContent='';
     try{
      const listing=await read(volume,folder,offset,AbortSignal.any([signal,AbortSignal.timeout(30000)]));
      if(!live())return;
      if(listing.setup||!listing.volumes.some(v=>v.id===volume)||listing.path!==folder)throw Error(messages.usb_changed);
      const dirs=listing.entries.filter(r=>r.dir&&join(folder,r.name)!==source);
      dest.innerHTML=nav(listing,disk.base)+`<div class="fm-folders">${dirs.map(r=>button('folder',picture(true)+`<bdi>${E(r.name)}</bdi>`,'text-link')).join('')}</div>`+pager(listing);
      bindNav(dest,listing,choose);
      $$('[data-fm=folder]',dest).forEach((el,i)=>el.onclick=()=>choose(join(folder,dirs[i].name)));
      destination=join(folder,name);
      submit.disabled=folder===path;
      if(submit.disabled)err.textContent=t('Выберите другую папку.','Choose a different folder.');
     }catch(e){if(live()){dest.replaceChildren();err.textContent=message(e)}}
    }
    void choose(path);
   }
   form.onsubmit=async e=>{
    e.preventDefault();
    if(!live()||finished||transfer||submit.disabled)return;
    const value=field?.value;
    if(input&&!valid(value)){err.textContent=messages.usb_invalid;field.focus();return}
    if(mode==='rename'&&value===name){field.focus();return}
    if(mode==='move'&&!destination||mode==='send'&&(!revision||!to.value))return;
    transfer=controller;
    err.textContent='';
    submit.disabled=true;
    details.inert=true;
    progress.hidden=false;
    const label=$('p',progress),bar=$('progress',progress);
    label.textContent=mode==='send'?t('Передаю файл…','Sending file…'):t('Сохраняю…','Saving…');
    const unknown=mode==='send'?t('Доставка не подтверждена. Перед повтором проверьте входящие получателя.','Delivery unconfirmed. Check the recipient’s inbox before trying again.'):messages.usb_pending;
    try{
     let result;
     if(mode==='upload'){
      const params={volume,path,name:value,size:row.size};
      let offset=0;
      if(persistent?.checked){
       uploadKey=await fileDigest(row,signal,n=>{
        bar.value=Math.floor(100*n/row.size);
        label.textContent='SHA-256 · '+bar.value+'%';
       });
       if(!live())return;
       bar.value=0;
       label.textContent=t('Отправка…','Uploading…');
      }else if(uploadKey){
       const state=await api(endpoint,{...params,action:'upload-state',token:uploadKey},AbortSignal.any([signal,AbortSignal.timeout(20000)]));
       if(!live())return;
       if(!Number.isSafeInteger(state?.offset)||state.offset<0||state.offset>=row.size)throw Error(messages.usb_checkpoint);
       offset=state.offset;
      }else if(get(form,'upload-keep')?.checked){
       uploadKey=Array.from(crypto.getRandomValues(new Uint8Array(32)),x=>x.toString(16).padStart(2,'0')).join('');
      }
      result=await upload(row,params,signal,(loaded,total)=>{
       if(!live())return;
       if(loaded===total){bar.removeAttribute('value');label.textContent=t('Проверяю запись…','Verifying upload…');return}
       bar.value=Math.floor(100*loaded/total);
       label.textContent=bar.value+'% · '+bytes(loaded)+' / '+bytes(total);
      },uploadKey,offset,persistent?.checked);
     }else{
      const body=mode==='prepare'?{volume,confirm:true}:mode==='mkdir'?{action:mode,volume,path,name:value}:
       zipped?{action:mode,volume,path:source,stamp:row.stamp,name:value,confirm:true}:
       mode==='trash'?{action:mode,volume,path:source,stamp:row.stamp,confirm:true}:
       mode==='send'?{action:mode,volume,path:source,stamp:row.stamp,target:to.value,revision}:
       {action:'move',volume,path:source,stamp:row.stamp,destination:mode==='rename'?join(path,value):destination};
      if(importing){body.passphrase=secret.value;secret.value=''}
      if(get(form,'save-queue')?.checked)body.save_queue=true;
      const route=mode==='prepare'?'/api/share-usb-prepare':endpoint;
      result=await api(route,body,AbortSignal.any([signal,AbortSignal.timeout(mode==='send'?1800000:60000)]));
     }
     if(!alive()||modal!==controller)return;
     if(zipped&&result?.id){finished=true;transfer=null;close();track(result);return}
     if(result?.ok!==true)throw Error(unknown);
     finished=true;
     transfer=null;
     close();
     const done={trash:t('Перемещено в корзину.','Moved to trash.'),prepare:t('Папка готова.','Folder ready.'),mkdir:t('Папка создана.','Folder created.'),
      upload:t('Файл загружен.','File uploaded.'),send:t('Файл отправлен через Taildrop.','File sent via Taildrop.'),
      rename:t('Имя изменено.','Renamed.'),move:t('Перемещено','Moved to')+' · /'+destination};
     refresh(done[mode]);
    }catch(error){
     if(!alive()||modal!==controller)return;
     if(uploadKey&&!persistent?.checked&&live()&&(!error.status||error.status>=500||error.status===429)){
      submit.textContent=t('Продолжить загрузку','Resume upload');
      submit.disabled=false;progress.hidden=true;
      err.textContent=t('Передача прервалась. При продолжении роутер проверит сохранённую часть.','Transfer interrupted. The router will verify saved data before resuming.');
      return;
     }
     const retry=error.status&&['usb_exists','usb_invalid'].includes(error.message)&&input;
     uploadKey=null;
     if(retry){
      details.inert=false;
      submit.disabled=false;
      progress.hidden=true;
      err.textContent=message(error);
      field.focus();
      return;
     }
     const text=(error.status?message(error):unknown)+(persistent?.checked?' '+t('Проверьте «Корзина и загрузки» в этой папке.','Check Trash and downloads in this folder.'):'');
     transfer=null;
     close();
     void refresh(text);
     report(text,true);
    }finally{if(transfer===controller)transfer=null}
   };
  }
  if(cloud)void openDrive();
  else void load();
 }
 // File integrity on local HTTP origins where SubtleCrypto is unavailable.
 // Feed standard SHA-256 one bounded, block-aligned slice at a time.
 async function fileDigest(file,signal,progress){
  const k=new Uint32Array([
   0x428a2f98,0x71374491,0xb5c0fbcf,0xe9b5dba5,0x3956c25b,0x59f111f1,0x923f82a4,0xab1c5ed5,
   0xd807aa98,0x12835b01,0x243185be,0x550c7dc3,0x72be5d74,0x80deb1fe,0x9bdc06a7,0xc19bf174,
   0xe49b69c1,0xefbe4786,0x0fc19dc6,0x240ca1cc,0x2de92c6f,0x4a7484aa,0x5cb0a9dc,0x76f988da,
   0x983e5152,0xa831c66d,0xb00327c8,0xbf597fc7,0xc6e00bf3,0xd5a79147,0x06ca6351,0x14292967,
   0x27b70a85,0x2e1b2138,0x4d2c6dfc,0x53380d13,0x650a7354,0x766a0abb,0x81c2c92e,0x92722c85,
   0xa2bfe8a1,0xa81a664b,0xc24b8b70,0xc76c51a3,0xd192e819,0xd6990624,0xf40e3585,0x106aa070,
   0x19a4c116,0x1e376c08,0x2748774c,0x34b0bcb5,0x391c0cb3,0x4ed8aa4a,0x5b9cca4f,0x682e6ff3,
   0x748f82ee,0x78a5636f,0x84c87814,0x8cc70208,0x90befffa,0xa4506ceb,0xbef9a3f7,0xc67178f2]);
  const hash=new Uint32Array([0x6a09e667,0xbb67ae85,0x3c6ef372,0xa54ff53a,0x510e527f,0x9b05688c,0x1f83d9ab,0x5be0cd19]);
  const w=new Uint32Array(64),rotate=(x,n)=>(x>>>n)|(x<<(32-n)),chunk=1<<20;
  for(let start=0;start<file.size;start+=chunk){
   signal.throwIfAborted();
   const end=Math.min(start+chunk,file.size),buf=await file.slice(start,end).arrayBuffer();
   signal.throwIfAborted();
   let view=new DataView(buf);
   if(end===file.size){
    const tail=new Uint8Array(Math.ceil((buf.byteLength+9)/64)*64);
    tail.set(new Uint8Array(buf));
    tail[buf.byteLength]=128;
    view=new DataView(tail.buffer);
    view.setUint32(tail.length-8,Math.floor(file.size/2**29));
    view.setUint32(tail.length-4,file.size*8);
   }
   for(let pos=0;pos<view.byteLength;pos+=64){
    for(let i=0;i<16;i++)w[i]=view.getUint32(pos+i*4);
    for(let i=16;i<64;i++){
     const x=w[i-15],y=w[i-2];
     w[i]=w[i-16]+(rotate(x,7)^rotate(x,18)^(x>>>3))+w[i-7]+(rotate(y,17)^rotate(y,19)^(y>>>10));
    }
    let a=hash[0],b=hash[1],c=hash[2],d=hash[3],e=hash[4],f=hash[5],g=hash[6],h=hash[7];
    for(let i=0;i<64;i++){
     const u=h+(rotate(e,6)^rotate(e,11)^rotate(e,25))+((e&f)^(~e&g))+k[i]+w[i];
     const v=(rotate(a,2)^rotate(a,13)^rotate(a,22))+((a&b)^(a&c)^(b&c));
     h=g;g=f;f=e;e=(d+u)|0;d=c;c=b;b=a;a=(u+v)|0;
    }
    hash[0]+=a;hash[1]+=b;hash[2]+=c;hash[3]+=d;
    hash[4]+=e;hash[5]+=f;hash[6]+=g;hash[7]+=h;
   }
   progress(end);
  }
  return Array.from(hash,x=>x.toString(16).padStart(8,'0')).join('');
 }
 function upload(file,params,signal,progress,key,offset,persistent=false){
  return new Promise((resolve,reject)=>{
   const xhr=new XMLHttpRequest();
   const abort=()=>xhr.abort();
   signal.addEventListener('abort',abort,{once:true});
   xhr.open('POST','/api/usb-upload?'+new URLSearchParams(params));
   xhr.responseType='json';
   xhr.timeout=30*60*1000;
   xhr.setRequestHeader('Content-Type','application/octet-stream');
   xhr.setRequestHeader('X-CSRF-Token',session.csrf);
   if(key){
    xhr.setRequestHeader('X-USB-Transfer',key);
    xhr.setRequestHeader('X-USB-Offset',String(offset));
    if(persistent)xhr.setRequestHeader('X-USB-Persist','sha256');
   }
   xhr.upload.onprogress=e=>{if(e.lengthComputable)progress(offset+e.loaded,file.size)};
   xhr.onload=()=>{
    if(xhr.status===200&&xhr.response?.ok===true){resolve(xhr.response);return}
    const err=Error(panelMessage(xhr.response?.error)||messages.usb_pending);
    err.status=xhr.status;
    reject(err);
    if(xhr.status===401&&session.authenticated){session.authenticated=false;void boot()}
   };
   xhr.onerror=xhr.ontimeout=xhr.onabort=()=>reject(Error(messages.usb_pending));
   xhr.onloadend=()=>signal.removeEventListener('abort',abort);
   xhr.send(offset?file.slice(offset):file);
  });
 }
 return {render,bind,reset};
})();
