'use strict';

// All keys are scoped to this view. A move, a Taildrop transfer and a
// download operate on the exact entry returned by the directory listing.
Object.assign(enMessages,{'Файловый менеджер':'File manager'});
const usbManager=(()=>{
 const t=serveText, endpoint='/api/usb-manager', limit=2**31;
 const messages={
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
  let current,modal,transfer,location={volume:'',path:''},closed=false;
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
   box.innerHTML=`<div class="fm-toolbar"><div class="serve-fields">
    <label>${t('Накопитель USB','USB drive')}<select data-fm="volume" ${s.volumes.length?'':'disabled'}>
     <option value="">${s.volumes.length?t('Выберите накопитель','Select drive'):t('Нет доступных накопителей','No drives available')}</option>
     ${s.volumes.map(v=>`<option value="${E(v.id)}" ${v.id===volume?'selected':''}>${E(v.name)}</option>`).join('')}
    </select></label></div>
    ${disk&&!s.setup?`<div class="actions">${button('upload',t('Загрузить файл','Upload file'),'primary')}
     ${button('fetch-url',t('Скачать по ссылке','Download from URL'))}
     ${button('fetch-peer',t('С другого роутера','From another router'))}
     ${button('mkdir',t('Создать папку','New folder'))}<input type="file" data-fm="file" hidden></div>`:''}
    ${disk&&Number.isFinite(s.free)?`<span class="muted small">${t('Свободно','Free')} · ${bytes(s.free)}</span>`:''}</div>`;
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
      ${row.dir?'':`<a data-fm="download" class="text-link" download>${t('Скачать','Download')}</a>`}
      ${button('publish',t('Создать ссылку','Create link'),'text-link')}
      ${button('more',t('Действия','Actions'))}</div></div>`).join('')}
    </div>`+(list.length?'':`<p class="muted">${t('Папка пуста.','This folder is empty.')}</p>`)+pager(s)+
    `<p class="small muted">${t('До 2 ГиБ на файл. Скрытые и системные файлы не отображаются.','Up to 2 GiB per upload. Hidden and system files are not shown.')}</p>`);
   const input=get(box,'file');
   get(box,'upload').onclick=()=>input.click();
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
    get(el,'publish').onclick=()=>publish({volume,path:item,folder:!!row.dir});
    get(el,'more').onclick=()=>promptAction('more',disk,path,refresh,row);
   });
  }
  // A transfer is owned by this login. Re-opening the manager discovers
  // its progress in the normal list reply. Do not retry writes on timeout.
  let fetchTimer,fetchTurn=0;
  const fetchPanel=get(root,'fetch');
  function track(job,finished=false){
   clearTimeout(fetchTimer);
   const turn=++fetchTurn;
   fetchPanel.replaceChildren();
   fetchPanel.hidden=!job;
   if(!job)return;
   const titles={
    connecting:t('Подключение…','Connecting…'),running:t('Скачивание','Downloading'),
    checking:t('Запись на накопитель…','Saving to drive…'),stopping:t('Остановка…','Stopping…'),
    stopped:t('Загрузка остановлена.','Download stopped.'),paused:t('На паузе','Paused'),
    interrupted:t('Связь прервалась. Можно продолжить загрузку.','Connection lost. You can resume.'),
    done:t('Файл сохранён.','File saved.'),failed:messages[job.error]||messages.usb_pending
   };
   const end=['failed','done','stopped'].includes(job.phase);
   const paused=['paused','interrupted'].includes(job.phase);
   const details=document.createElement('span');
   details.textContent=(titles[job.phase]||messages.usb_pending)+(job.total>=0?' · '+bytes(job.received)+' / '+bytes(job.total):'');
   fetchPanel.append(details);
   fetchPanel.className=job.phase==='failed'?'note warn':'note';
   const current=()=>alive()&&turn===fetchTurn;
   async function control(op){
    if(!current())return;
    if(op==='stop'&&!window.confirm(t('Остановить загрузку? Несохранённые данные будут удалены.','Stop downloading and discard partial data?')))return;
    clearTimeout(fetchTimer);
    const seq=++fetchTurn;
    fetchPanel.inert=true;
    try{
     const result=await api(endpoint,{action:'fetch-'+op,id:job.id},AbortSignal.timeout(15000));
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
   if(end)action('clear',t('Закрыть','Dismiss'));
   if(!end)fetchTimer=setTimeout(()=>control('state'),paused?8000:1700);
   if(finished&&job.phase==='done'&&!dialog.open&&!transfer)void load(location.volume,location.path,0);
  }
  async function fetchDialog(disk,path,isPeer){
   if(!alive()||transfer||dialog.open)return;
   modal?.abort();
   const controller=modal=new AbortController();
   const live=()=>alive()&&modal===controller&&dialog.open&&!controller.signal.aborted;
   const title=isPeer?t('Копирование с роутера','Copy from router'):t('Скачать по ссылке','Download from URL');
   const name=t('Имя файла','File name');
   dialog.innerHTML='<div class="dialog-head"><h2 id="fm-action">'+title+'</h2>'+button('close',icon('close'),'icon-button')+'</div>'+
    '<p class="muted small">'+t('Куда сохранить','Save to')+' · <bdi>'+E(disk.name)+'</bdi> · <bdi dir="ltr">'+E('/'+path)+'</bdi></p>'+
    '<form autocomplete="off"><div data-fm="details">'+
    (isPeer?'<label>'+t('Роутер','Router')+'<select data-fm="router" required disabled></select></label><div data-fm="remote"></div>':
     '<label>'+t('Прямая ссылка HTTPS','Direct HTTPS link')+'<input type="url" required maxlength="4096" data-fm="url" placeholder="https://example.org/file.zip" autocomplete="off" spellcheck="false"></label>')+
    '<label>'+name+'<input data-fm="name" maxlength="255" required></label></div>'+
    '<p class="muted small">'+t('До 2 ГиБ и 30 минут с учётом паузы. Запись без замены. Выход из учётной записи остановит загрузку.','Up to 2 GiB and 30 minutes including pauses. No overwrite. Signing out stops the download.')+
    (isPeer?'':' '+t('Нужны прямая ссылка и известный размер. Пауза требует поддержки ETag и Range.','A direct link and known size are required. Pause requires ETag and Range support.'))+
    '</p><p class="error" role="alert"></p><div class="dialog-actions"><button type="submit" class="primary">'+(isPeer?t('Копировать','Copy'):t('Скачать','Download'))+'</button>'+button('cancel',t('Отмена','Cancel'))+'</div></form>';
   const form=$('form',dialog),submit=$('[type=submit]',form),err=$('[role=alert]',form),field=get(dialog,'name');
   const router=get(dialog,'router'),remote=get(dialog,'remote'),url=get(dialog,'url');
   const close=()=>{if(!transfer){controller.abort();dialog.close();dialog.replaceChildren()}};
   dialog.oncancel=e=>{e.preventDefault();close()};
   get(dialog,'close').onclick=close;
   get(dialog,'close').setAttribute('aria-label',t('Закрыть','Close'));
   get(dialog,'cancel').onclick=close;
   let selected,seq=0;
   submit.disabled=isPeer;
   decorateFields(dialog);
   dialog.showModal();
   form.onsubmit=async e=>{
    e.preventDefault();
    if(!live()||transfer||submit.disabled||isPeer&&!selected)return;
    if(!valid(field.value)){err.textContent=messages.usb_invalid;field.focus();return}
    if(!isPeer&&!url.value.startsWith('https://')){err.textContent=messages.usb_source;return}
    transfer=controller;
    submit.disabled=true;
    get(dialog,'details').inert=true;
    try{
     const data=await api(endpoint,{action:'fetch',confirm:true,volume:disk.id,path,name:field.value,
      ...(isPeer?{peer:selected}:{url:url.value})},AbortSignal.timeout(15000));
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
     selected=null;field.value='';submit.disabled=true;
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
      if(!data.entries.length)rows.textContent=t('Папка пуста.','This folder is empty.');
      for(const row of data.entries){
       const el=document.createElement('button'),item=join(data.path,row.name);
       el.type='button';el.dataset.fm='peer-file';el.className='text-link';
       el.innerHTML=picture(row.dir)+'<bdi>'+E(row.name)+'</bdi>'+(row.dir?'':' · '+bytes(row.size));
       el.disabled=!row.dir&&row.size>limit;
       el.onclick=()=>{
        if(row.dir){void browse(volume,item);return}
        selected={realm,source,volume,path:item,stamp:row.stamp,size:row.size};
        for(const other of rows.children)other.setAttribute('aria-pressed',String(other===el));
        field.value=row.name;submit.disabled=false;field.focus();
       };
       rows.append(el);
      }
     }catch(e){if(live()&&turn===seq){remote.replaceChildren();err.textContent=message(e)}}
    };
    router.onchange=()=>browse();
   }catch(e){if(live())err.textContent=message(e)}
  }
  function promptAction(mode,disk,path,refresh,row){
   if(!alive()||transfer)return;
   modal?.abort();
   const controller=modal=new AbortController();
   const signal=controller.signal;
   const volume=disk.id,name=row?.name||'',source=join(path,name);
   const titles={
    more:t('Действия','Actions'),mkdir:t('Создать папку','New folder'),prepare:t('Создать папку Entware','Set up Entware folder'),
    upload:t('Загрузить файл','Upload file'),move:t('Переместить','Move'),rename:t('Переименовать','Rename'),send:t('Отправить через Taildrop','Send via Taildrop')
   };
   const submitLabel={
    mkdir:t('Создать','Create'),prepare:t('Создать','Create'),upload:t('Загрузить','Upload'),
    move:t('Переместить сюда','Move here'),rename:titles.rename,send:t('Отправить','Send')
   };
   const input=['mkdir','rename','upload'].includes(mode);
   const target=mode==='prepare'?'/opt/share/tsk-public':'/'+(mode==='upload'||mode==='mkdir'?path:source);
   dialog.innerHTML=`<div class="dialog-head"><h2 id="fm-action">${titles[mode]}</h2>
    <button type="button" class="icon-button" data-fm="close" aria-label="${t('Закрыть','Close')}">${icon('close')}</button></div>
    <p class="muted small"><bdi>${E(disk.name)}</bdi> · <bdi dir="ltr">${E(target)}</bdi></p>
    <form autocomplete="off">
     <div data-fm="details">
      ${mode==='more'?`<div class="fm-options">${button('rename',titles.rename)}${button('move',titles.move)}${row.dir?'':button('send',titles.send)}</div>`:''}
      ${input?`<label>${mode==='mkdir'?t('Имя папки','Folder name'):mode==='rename'?t('Новое имя','New name'):t('Имя файла','File name')}<input data-fm="name" maxlength="255" value="${E(name)}" required></label>`:''}
      ${row?.dir&&['move','rename'].includes(mode)?`<p class="muted small">${t('Папки с общим доступом, скрытыми или системными файлами нельзя перемещать и переименовывать.','Shared folders and folders with hidden or system files cannot be moved or renamed.')}</p>`:''}
      ${mode==='prepare'?`<p>${t('Общий доступ останется выключенным.','Sharing will stay off.')}</p>`:''}
      ${mode==='upload'?`<p class="muted small">${bytes(row.size)} · ${t('Существующие файлы не заменяются.','Existing files will not be overwritten.')}</p>`:''}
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
   let destination,revision,finished=false;
   const live=()=>alive()&&modal===controller&&!signal.aborted&&dialog.open;
   const close=()=>{controller.abort();dialog.close()};
   function dismiss(){
    if(!transfer){close();return}
    if(window.confirm(t('Прервать операцию? Перед повтором проверьте результат.','Stop the operation? Check its result before retrying.')))controller.abort();
   }
   dialog.oncancel=e=>{e.preventDefault();dismiss()};
   get(dialog,'close').onclick=dismiss;
   if(cancel)cancel.onclick=dismiss;
   if(!dialog.open)dialog.showModal();
   if(mode==='more'){
    for(const action of ['rename','move','send']){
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
      result=await upload(row,{volume,path,name:value,size:row.size},signal,(loaded,total)=>{
       if(!live())return;
       if(loaded===total){bar.removeAttribute('value');label.textContent=t('Проверяю запись…','Verifying upload…');return}
       bar.value=Math.floor(100*loaded/total);
       label.textContent=bar.value+'% · '+bytes(loaded)+' / '+bytes(total);
      });
     }else{
      const body=mode==='prepare'?{volume,confirm:true}:mode==='mkdir'?{action:mode,volume,path,name:value}:
       mode==='send'?{action:mode,volume,path:source,stamp:row.stamp,target:to.value,revision}:
       {action:'move',volume,path:source,stamp:row.stamp,destination:mode==='rename'?join(path,value):destination};
      const route=mode==='prepare'?'/api/share-usb-prepare':endpoint;
      result=await api(route,body,AbortSignal.any([signal,AbortSignal.timeout(mode==='send'?1800000:60000)]));
     }
     if(!alive()||modal!==controller)return;
     if(result?.ok!==true)throw Error(unknown);
     finished=true;
     transfer=null;
     close();
     const done={prepare:t('Папка готова.','Folder ready.'),mkdir:t('Папка создана.','Folder created.'),
      upload:t('Файл загружен.','File uploaded.'),send:t('Файл отправлен через Taildrop.','File sent via Taildrop.'),
      rename:t('Имя изменено.','Renamed.'),move:t('Перемещено','Moved to')+' · /'+destination};
     refresh(done[mode]);
    }catch(error){
     if(!alive()||modal!==controller)return;
     const retry=error.status&&['usb_exists','usb_invalid'].includes(error.message)&&input;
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
 function upload(file,params,signal,progress){
  return new Promise((resolve,reject)=>{
   const xhr=new XMLHttpRequest();
   const abort=()=>xhr.abort();
   signal.addEventListener('abort',abort,{once:true});
   xhr.open('POST','/api/usb-upload?'+new URLSearchParams(params));
   xhr.responseType='json';
   xhr.timeout=30*60*1000;
   xhr.setRequestHeader('Content-Type','application/octet-stream');
   xhr.setRequestHeader('X-CSRF-Token',session.csrf);
   xhr.upload.onprogress=e=>{if(e.lengthComputable)progress(e.loaded,e.total)};
   xhr.onload=()=>{
    if(xhr.status===200&&xhr.response?.ok===true){resolve(xhr.response);return}
    const err=Error(panelMessage(xhr.response?.error)||messages.usb_pending);
    err.status=xhr.status;
    reject(err);
    if(xhr.status===401&&session.authenticated){session.authenticated=false;void boot()}
   };
   xhr.onerror=xhr.ontimeout=xhr.onabort=()=>reject(Error(messages.usb_pending));
   xhr.onloadend=()=>signal.removeEventListener('abort',abort);
   xhr.send(file);
  });
 }
 return {render,bind,reset};
})();
