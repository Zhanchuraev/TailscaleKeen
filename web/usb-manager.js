'use strict';

// All keys are scoped to this view. A move, a Taildrop transfer and a
// download operate on the exact entry returned by the directory listing.
Object.assign(enMessages,{'Файловый менеджер':'File manager'});
const usbManager=(()=>{
 const t=serveText, endpoint='/api/usb-manager', limit=2**31;
 const messages={
  usb_plan_state:t('Не удалось прочитать или сохранить задания. Проверьте настройки и свободное место.','Cannot read or save plans. Check settings and free space.'),
  usb_quota:t('Проверьте квоту, число версий и размер папки. Существующие файлы сохранены.','Check the quota, version count and folder size. Existing files were kept.'),
  usb_pair:t('Проверьте обе папки, разрешения USB, одинаковое правило конфликтов и паузу на обоих роутерах. После обрыва проверьте результат с обеих сторон.','Check both folders, USB grants, matching conflict policies and pause state on both routers. After an interruption check both sides.'),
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
 const render=()=>`<section class="surface" id="usb-manager" aria-labelledby="fm-title">
   <div class="section-heading"><h2 id="fm-title">${t('Файловый менеджер','File manager')}</h2>
   ${button('reload',icon('refresh')+t('Обновить','Refresh'))}</div>
   <div role="status" data-fm="status" hidden></div>
   <div data-fm="fetch" role="status" hidden></div><div data-fm="content"></div>
   <dialog aria-labelledby="fm-action"></dialog>
  </section>`;
 let dispose;
 function reset(){dispose?.();dispose=null}
 function bind(parent,publish){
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
   if(!alive()||transfer)return;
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
  get(root,'reload').onclick=()=>load(location.volume,location.path,location.offset);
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
    ${disk&&Number.isFinite(s.free)?`<span class="muted small">${t('Свободно','Free')} · ${bytes(s.free)}</span>`:''}</div>`;
   if(owner)get(box,'plans').onclick=()=>planDialog(s.setup?null:disk,path);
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
   fetchPanel.hidden=!job;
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
   const kinds={'restore-tskf':t('Восстановление файлов','Restore files'),snapshot:t('Хранилище','Storage'),folder:t('Папка с роутера','Router folder'),https:'HTTPS',peer:t('Файл с роутера','Router file'),archive:t('Создание ZIP','Create ZIP'),extract:t('Распаковка ZIP','Extract ZIP')};
   const describe=q=>(q.position?'№'+q.position+' · ':'')+(kinds[q.kind]||t('Задание','Job'))+' · '+q.id.slice(0,6);
   const details=document.createElement('span');
   details.textContent=(job.kind?describe(job)+' · ':'')+(titles[job.phase]||messages.usb_pending)+(job.total>=0?' · '+bytes(job.received)+' / '+bytes(job.total):'');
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
   const conflicts={skip:t('Пропустить разные файлы','Skip differing files'),both:t('Сохранить обе версии','Keep both versions')};
   const cadence=h=>h?t('Каждые ','Every ')+h+t(' ч',' h'):t('Вручную','Manual');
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
      (cleanup?' · '+p.days+t(' дн.',' days'):shared?'':' · '+cadence(p.hours))+(p.paused?' · '+t('Пауза','Paused'):'')+'</div>'+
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
      'plan-run':cleanup?t('Удалить безвозвратно объекты этой корзины с истёкшим сроком?','Permanently delete expired items from this trash?'):exchange?t('Сверить обе папки и продолжить обмен без замены и удаления файлов?','Compare both folders and resume without replacing or deleting files?'):t('Проверить источник и запустить задание с сохранёнными параметрами хранения?','Check the source and run with the saved retention settings?'),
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
     '<label>'+t('Расписание','Schedule')+'<select data-fm="plan-hours">'+[0,1,6,24,168].map(h=>'<option value="'+h+'">'+cadence(h)+'</option>').join('')+'</select></label></div>')+
     (remote?'<label data-fm="exchange-options" hidden>'+t('Если имена совпадают','If names match')+'<select data-fm="plan-conflict"><option value="skip">'+conflicts.skip+'</option><option value="both">'+conflicts.both+'</option></select></label>':'')+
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
    const kind=()=>get(body,'plan-kind')?.value||item.kind;
    form.onsubmit=e=>e.preventDefault();
    let payload;
    const resetReview=()=>{
     payload=null;save.hidden=true;preview.hidden=false;review.textContent='';err.textContent='';
     const shared=kind()==='shared';
     const exchange=kind()==='exchange';
     if(remote)get(body,'exchange-options').hidden=!exchange;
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
      exchange?t('Выберите отдельную вложенную папку. На втором роутере подтвердите встречное задание с тем же правилом конфликтов. Каждый из двух роутеров сможет запускать обмен. Расписание достаточно задать на одном. Подпапки включены, удаление и замена запрещены. Прерванные файлы продолжаются при следующем запуске.','Choose a dedicated subfolder. Approve a reverse plan with the same conflict policy on the second router. Either router can start the exchange. Schedule just one. Subfolders are included. No deletions or replacements. Interrupted files resume on the next run.'):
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
      review.innerHTML=shared?sourceText(src):format(spec)+'<br>'+t('Объектов','Items')+' · '+s.count+(clean?' · '+spec.days+t(' дн.',' days'):' · '+bytes(s.bytes)+' · '+cadence(spec.hours))+
       (spec.hours?'<br>'+t('Первый запуск после подтверждения в течение минуты. Расписание работает и после выхода из панели.','First run within a minute of confirmation. Scheduling continues after sign-out.'):'');
      if(spec.conflict)review.innerHTML+='<br>'+t('Объектов на этом роутере','Local items')+' · '+Number(s.outgoing)+' · '+conflicts[spec.conflict];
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
  async function fetchDialog(disk,path,isPeer,bookmark=null){
   if(!alive()||transfer||dialog.open)return;
   modal?.abort();
   const controller=modal=new AbortController();
   const live=()=>alive()&&modal===controller&&dialog.open&&!controller.signal.aborted;
   const title=isPeer?t('Копирование с роутера','Copy from router'):t('Скачать по ссылке','Download from URL');
   const name=isPeer?t('Имя файла или папки','File or folder name'):t('Имя файла','File name');
   dialog.innerHTML='<div class="dialog-head"><h2 id="fm-action">'+title+'</h2>'+button('close',icon('close'),'icon-button')+'</div>'+
    '<p class="muted small">'+t('Куда сохранить','Save to')+' · <bdi>'+E(disk.name)+'</bdi> · <bdi dir="ltr">'+E('/'+path)+'</bdi></p>'+
    '<form autocomplete="off"><div data-fm="details">'+
    (isPeer?'<label>'+t('Роутер','Router')+'<select data-fm="router" required disabled></select></label><div data-fm="remote"></div>':
     '<label>'+t('Прямая ссылка HTTPS','Direct HTTPS link')+'<input type="url" required maxlength="4096" data-fm="url" placeholder="https://example.org/file.zip" autocomplete="off" spellcheck="false"></label>')+
    '<label>'+name+'<input data-fm="name" maxlength="255" required></label>'+
    '<div data-fm="checkpoint"><label class="fm-resume"><input data-fm="restart" type="checkbox">'+t('Сохранять прогресс после перезапуска','Keep progress across restarts')+'</label>'+
    '<p class="muted small">'+t('Продолжите в разделе «Корзина и загрузки» этой папки. Для HTTPS повторите исходную ссылку, она не сохраняется.','Resume under Trash and downloads in this folder. Enter the original HTTPS URL again. It is never stored.')+'</p></div></div>'+
    '<p class="muted small">'+t('До 2 ГиБ и 30 минут с учётом очереди и паузы. Запись без замены. Выход из учётной записи остановит загрузку.','Up to 2 GiB and 30 minutes including queue time and pauses. No overwrite. Signing out stops the download.')+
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
   submit.disabled=isPeer;
   decorateFields(dialog);
   dialog.showModal();
   form.onsubmit=async e=>{
    e.preventDefault();
    if(!live()||transfer||submit.disabled||isPeer&&!selected&&!batch)return;
    if(!batch&&!valid(field.value)){err.textContent=messages.usb_invalid;field.focus();return}
    if(!isPeer&&!url.value.startsWith('https://')){err.textContent=messages.usb_source;return}
    transfer=controller;
    submit.disabled=true;
    get(dialog,'details').inert=true;
    try{
     const payload=batch?{action:'copy-batch',confirm:true,volume:disk.id,path,items:batch,restart:get(dialog,'restart').checked}:{action:'fetch',confirm:true,volume:disk.id,path,name:field.value,
      ...(get(dialog,'restart').checked&&!selected?.directory?{restart:true}:{}),
      ...(isPeer?{peer:selected}:{url:url.value})};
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
     selected=batch=null;field.value='';submit.disabled=true;
     field.disabled=field.closest('label').hidden=false;
     get(dialog,'checkpoint').hidden=false;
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
       rows.insertAdjacentHTML('beforebegin',button('plan-source',t('Синхронизация или общая папка','Sync or add shared folder')));
       get(remote,'plan-source').onclick=()=>{
        if(!live()||turn!==seq||transfer)return;
        close();
        void planDialog(disk,path,{kind:'sync',source:{realm,peer:source,volume,path:data.path,directory:true}});
       };
      }
      if(data.entries.length>1){
       rows.insertAdjacentHTML('beforebegin',`<label class="fm-resume"><input type="checkbox" data-fm="multi">${t('Выбрать несколько','Select multiple')}</label>
        <div class="fm-folders" data-fm="batch" hidden></div><div class="small muted" data-fm="batch-note" role="status"></div>`);
       const many=get(remote,'batch'),note=get(remote,'batch-note');
       get(remote,'multi').onchange=e=>{
        const enabled=e.target.checked;
        batch=enabled?[]:null;
        selected=null;field.value='';submit.disabled=true;err.textContent='';
        for(const other of rows.children)other.removeAttribute('aria-pressed');
        field.disabled=field.closest('label').hidden=rows.hidden=enabled;
        many.hidden=!enabled;many.replaceChildren();note.textContent='';
        get(dialog,'checkpoint').hidden=enabled;
        if(!enabled)return;
        const disabled=row=>!valid(row.name)||/[<>"*|]|\.(?:partial|deleted)$/u.test(row.name)||!row.dir&&row.size>limit;
        const choices=data.entries.map(row=>({source,realm,volume,path:join(data.path,row.name),stamp:row.stamp,...(row.dir?{directory:true}:{size:row.size})}));
        many.innerHTML=data.entries.map((row,i)=>`<label class="fm-resume"><input type="checkbox" data-fm="peer-check" data-index="${i}" ${disabled(row)?'disabled':''}>${picture(row.dir)}<bdi>${E(row.name)}</bdi>${row.dir?'':' · '+bytes(row.size)}</label>`).join('');
        const check=()=>{
         batch=$$('input:checked',many).map(x=>choices[+x.dataset.index]);
         for(const input of $$('input',many))input.disabled=!input.checked&&(batch.length>=8||disabled(data.entries[+input.dataset.index]));
         get(dialog,'checkpoint').hidden=!batch.some(x=>x.size>0);
         submit.disabled=batch.length<2;
         note.textContent=t('Выберите от 2 до 8 объектов на странице. Имена сохранятся. После перезапуска можно продолжить отдельные файлы.','Select 2–8 items on this page. Names are preserved. Restart recovery applies to individual files.')+' · '+batch.length+' / 8';
        };
        many.onchange=check;check();
       };
      }
      if(!data.entries.length)rows.textContent=t('Папка пуста.','This folder is empty.');
      for(const row of data.entries){
       const el=document.createElement('button'),item=join(data.path,row.name);
       el.type='button';el.dataset.fm='peer-file';el.className='text-link';
       el.innerHTML=picture(row.dir)+'<bdi>'+E(row.name)+'</bdi>'+(row.dir?'':' · '+bytes(row.size));
       el.disabled=!row.dir&&row.size>limit;
       el.onclick=()=>{
        if(row.dir){void browse(volume,item);return}
        get(dialog,'checkpoint').hidden=false;
        selected={realm,source,volume,path:item,stamp:row.stamp,size:row.size};
        for(const other of rows.children)other.setAttribute('aria-pressed',String(other===el));
        field.value=row.name;submit.disabled=false;field.focus();
       };
       rows.append(el);
       if(row.dir){
        const copy=document.createElement('button');
        copy.type='button';copy.dataset.fm='peer-directory';copy.className='text-link';
        copy.textContent=t('Копировать папку','Copy folder')+' · '+row.name;
        copy.onclick=()=>{
         selected={realm,source,volume,path:item,stamp:row.stamp,directory:true};
         get(dialog,'checkpoint').hidden=true;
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
      ${mode==='trash'?`<p>${t('Переместить в корзину этой папки? Восстановить можно здесь же.','Move to this folder’s trash? You can restore the item here.')}</p>`:''}
      ${row?.dir&&['move','rename'].includes(mode)?`<p class="muted small">${t('Папки с общим доступом, скрытыми или системными файлами нельзя перемещать и переименовывать.','Shared folders and folders with hidden or system files cannot be moved or renamed.')}</p>`:''}
      ${mode==='prepare'?`<p>${t('Общий доступ останется выключенным.','Sharing will stay off.')}</p>`:''}
      ${mode==='upload'?`<p class="muted small">${bytes(row.size)} · ${t('Существующие файлы не заменяются.','Existing files will not be overwritten.')}</p>`:''}
      ${mode==='upload'&&row.size>2**20?`<label class="fm-resume"><input type="checkbox" data-fm="upload-keep">${t('Продолжить при обрыве связи','Allow resuming after interruption')}</label>
       <p class="small muted">${t('Для продолжения оставьте окно открытым. После закрытия неполный файл можно удалить в разделе «Корзина и загрузки».','Keep this dialog open to resume. After closing, discard the partial in Trash and downloads.')}</p>`:''}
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
      if(uploadKey){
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
      },uploadKey,offset);
     }else{
      const body=mode==='prepare'?{volume,confirm:true}:mode==='mkdir'?{action:mode,volume,path,name:value}:
       zipped?{action:mode,volume,path:source,stamp:row.stamp,name:value,confirm:true}:
       mode==='trash'?{action:mode,volume,path:source,stamp:row.stamp,confirm:true}:
       mode==='send'?{action:mode,volume,path:source,stamp:row.stamp,target:to.value,revision}:
       {action:'move',volume,path:source,stamp:row.stamp,destination:mode==='rename'?join(path,value):destination};
      if(importing){body.passphrase=secret.value;secret.value=''}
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
     if(uploadKey&&live()&&(!error.status||error.status>=500||error.status===429)){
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
     const text=error.status?message(error):unknown;
     transfer=null;
     close();
     void refresh(text);
     report(text,true);
    }finally{if(transfer===controller)transfer=null}
   };
  }
  void load();
 }
 function upload(file,params,signal,progress,key,offset){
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
