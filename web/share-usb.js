'use strict';

Object.assign(enMessages,{
 'Не удалось создать папку. Проверьте накопитель Entware и права на запись.':'Cannot create the directory. Check the Entware drive and write permissions.',
 'Выберите файл или папку на USB-накопителе.':'Select a file or folder on a USB drive.',
 'Накопитель или выбранный путь недоступен. Проверьте подключение и выберите путь заново.':'The drive or selected path is unavailable. Check the connection and select the item again.',
 'В папке сайта нужен файл index.html или index.htm.':'The site folder needs index.html or index.htm.'
});

// The picker reads one page at a time. Opening a directory never publishes it.
// A selection is committed only by choosing a file or the current directory.
const shareUSB=(()=>{
 const pending=new WeakMap(),t=serveText;
 function bind(root,draft,onchange){
  pending.get(root)?.();
  const kind=draft.kind,asFile=kind==='file',asSite=kind==='site';
  let active,closed=false;
  const dispose=()=>{if(closed)return;closed=true;active?.abort();pending.delete(root);};
  pending.set(root,dispose);
  function choose(volume,path){
   draft.volume=volume;
   draft.path=path;
   onchange();
  }
  async function load(volume='',path='',offset=0,clear=false){
   active?.abort();
   const controller=active=new AbortController();
   const alive=()=>!closed&&active===controller&&root.isConnected&&draft.kind===kind;
   if(clear&&draft.path)choose('','');
   if(closed)return;
   root.innerHTML=`<p role="status" class="small muted">${t('Чтение накопителя…','Reading drive…')}</p>`;
   const timeout=setTimeout(()=>controller.abort(),30000);
   try{
    const params={volume,path};
    if(offset)params.offset=offset;
    const state=await api('/api/share-usb-list',params,controller.signal);
    if(!alive())return;
    if(!volume&&state.volumes.length===1)return load(state.volumes[0].id);
    display(state,volume);
   }catch(e){
    if(!alive())return;
    root.innerHTML=`<p class="note" role="alert">${E(e.message)}</p>
     <div class="actions"><button type="button" data-usb="retry">${t('Повторить','Try again')}</button>
      <button type="button" data-usb="disks">${t('Выбрать накопитель','Select drive')}</button></div>`;
    $('[data-usb=retry]',root).onclick=()=>load(volume,path,offset);
    $('[data-usb=disks]',root).onclick=()=>load('','',0,true);
   }finally{clearTimeout(timeout);}
  }
  function display(s,volume){
   const disk=s.volumes.find(v=>v.id===volume),path=s.path||'',offset=s.offset||0;
   const rows=s.entries.filter(v=>asFile||v.dir);
   const title=asFile?t('Выберите файл','Select a file'):asSite?t('Выберите папку с index.html или index.htm','Select a folder with index.html or index.htm'):draft.purpose==='save'?t('Выберите папку для сохранения','Choose a destination folder'):draft.purpose==='drive'?t('Выберите папку','Select a folder'):t('Выберите папку для чтения','Select a read-only folder');
   const controls=rows.map((entry,i)=>`<tr>
    <td><button type="button" class="text-link" data-usb-item="${i}">${E(entry.name)}${entry.dir?'/':''}</button></td>
    <td>${entry.dir?t('Папка','Folder'):E(bytes(entry.size))}</td></tr>`).join('');
   const previous=Math.max(0,offset-128);
   const empty=t('Нет подходящих элементов на этой странице.','No matching entries on this page.');
   root.innerHTML=`<div class="serve-fields">
    <label>${t('Накопитель USB','USB drive')}
     <select data-usb="volume" ${s.volumes.length?'':'disabled'}>
     <option value="">${s.volumes.length?t('Выберите накопитель','Select drive'):t('Нет доступных накопителей','No drives available')}</option>
     ${s.volumes.map(v=>`<option value="${E(v.id)}" ${v.id===volume?'selected':''}>${E(v.name)}</option>`).join('')}
     </select>
    </label>
    <div class="actions"><button data-usb="refresh" type="button">${t('Обновить','Refresh')}</button></div>
   </div>
   ${disk&&s.setup?`<p class="note">${t('На диске Entware для публикаций нужна отдельная папка.','A dedicated folder is required on the Entware drive.')} <code>/opt/share/tsk-public</code></p>
   <div class="actions"><button type="button" data-usb="prepare">${t('Создать папку','Create folder')}</button></div><p role="alert" data-usb="error"></p>`:''}
   ${disk&&!s.setup?`<p class="small muted">${title}</p>
    <div class="actions">
     ${path&&path!==disk.base?`<button type="button" data-usb="up">↑ ${t('Выше','Up')}</button>`:''}
     <span class="recovery-hint">${E('/'+path)}</span>
     ${!asFile&&path&&(draft.purpose!=='public'||path!==disk.base)?`<button type="button" data-usb="choose">${t('Выбрать эту папку','Use this folder')}</button>`:''}
    </div>
    ${controls?`<div class="table-wrap"><table class="table serve-table"><thead><tr><th>${t('Имя','Name')}</th><th>${t('Размер','Size')}</th></tr></thead><tbody>${controls}</tbody></table></div>`:`<p class="small muted">${empty}</p>`}
    <div class="actions">
     ${offset?`<button type="button" data-usb="previous">${t('Назад','Previous')}</button>`:''}
     ${s.truncated?`<button type="button" data-usb="next">${t('Далее','Next')}</button>`:''}
    </div>`:''}
    <output data-usb="selected" class="serve-preview" hidden></output>`;
   decorateFields(root);
   const get=key=>$('[data-usb="'+key+'"]',root);
   const show=()=>{
    const out=get('selected');
    if(!out)return;
    out.hidden=!draft.path;
    out.textContent=draft.path?t('Выбрано','Selected')+' · '+draft.path:'';
   };
   const commit=value=>{choose(volume,value);show();};
   show();
   get('volume').onchange=e=>void load(e.target.value,'',0,true);
   get('refresh').onclick=()=>load(volume,path,offset);
   if(get('prepare'))get('prepare').onclick=async e=>{
    if(!window.confirm(t('Создать пустую папку /opt/share/tsk-public на этом накопителе? Общий доступ останется выключенным.','Create an empty /opt/share/tsk-public folder on this drive? Sharing will stay off.')))return;
    const b=e.currentTarget,err=get('error');
    b.disabled=true;
    try{
     await api('/api/share-usb-prepare',{volume,confirm:true});
     if(!closed&&b.isConnected)void load(volume);
    }catch(error){err.textContent=error.message;b.disabled=false;}
   };
   if(get('up'))get('up').onclick=()=>load(volume,path.split('/').slice(0,-1).join('/'),0,true);
   if(get('choose'))get('choose').onclick=()=>commit(path);
   if(get('previous'))get('previous').onclick=()=>load(volume,path,previous);
   if(get('next'))get('next').onclick=()=>load(volume,path,s.next);
   for(const button of $$('[data-usb-item]',root))button.onclick=()=>{
    const entry=rows[+button.dataset.usbItem];
    const value=(path?path+'/':'')+entry.name;
    if(entry.dir)void load(volume,value,0,true);
    else if(asFile)commit(value);
   };
  }
  const initial=draft.path||'';
  void load(draft.volume||'',asFile?initial.split('/').slice(0,-1).join('/'):initial);
  return dispose;
 }
 return {bind};
})();
