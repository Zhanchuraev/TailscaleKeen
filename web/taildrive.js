'use strict';

Object.assign(enMessages,{
 'Сетевой диск':'Network drive',
 'Добавление файлов':'Add files',
 'Файл с таким именем уже есть. Выберите другую папку.':'A file with this name already exists. Choose another folder.',
 'Нет доступа на запись. Для входящих выберите папку без общего доступа.':'Write access denied. Choose an unshared folder for incoming files.',
 'Недостаточно свободного места на USB-накопителе.':'Not enough free space on the USB drive.',
 'Проверьте имя файла, размер и папку на USB-накопителе.':'Check the file name, size and folder on the USB drive.',
 'На USB можно сохранить файл размером до 2 ГиБ.':'USB copies are limited to 2 GiB per file.',
 'Не удалось записать файл. Проверьте подключение и файловую систему накопителя.':'Unable to write the file. Check the drive connection and file system.',
 'Запись не подтверждена. Перед повтором проверьте файл на накопителе.':'Write not confirmed. Check the drive before retrying.',
 'Дождитесь завершения записи на USB-накопитель.':'Wait for the current USB write to finish.',
 'Папка и всё её содержимое станут доступны выбранным устройствам по WebDAV внутри Tailscale. Добавление разрешает только новые файлы.':'Selected devices can access this folder and its contents over WebDAV within Tailscale. Writers can only add new files.',
 'Путь уже используется для общего доступа. Выберите отдельную папку.':'Path already shared. Choose a separate folder.',
 'Проверьте имя Taildrive, папку и подтверждение прав доступа.':'Check the Taildrive name, folder and access confirmation.',
 'Состояние Taildrive изменилось. Обновите список папок.':'Taildrive changed. Refresh shared folders.',
 'Не удалось подтвердить изменение. Проверьте общие папки в Taildrive перед повтором.':'Could not verify the change. Check Taildrive shares before retrying.',
 'Доступ определяют правила сервера, включая ранее выданные права на запись и удаление. Откроется вся папка с вложенными файлами.':'Server policy applies, including previous grants to write and delete files. The entire folder and its contents will be shared.',
 'Клиент не публикует эту папку. Панель снимет только свою отметку о публикации. Файлы и права доступа не изменятся.':'The client is not sharing this folder. The panel will clear its local reservation only. Files and access permissions will stay unchanged.',
 'Доступ через Taildrive будет закрыт. Файлы останутся на накопителе.':'Taildrive access will be removed. Files will stay on the drive.'
});

const taildrive=(()=>{
 const t=serveText;
 let dispose;
 const reset=()=>{dispose?.();dispose=null;settingsEditors.delete('files')};
 const render=()=>`<div id="drive-content"><p role="status">${t('Проверяю доступ к папкам…','Checking access to folders…')}</p></div>`;
 const btn=(op,text,n='',attrs='')=>`<button type="button" data-drive="${op}" data-i="${n}" ${attrs}>${text}</button>`;
 const tool=(op,text,n,image)=>btn(op,icon(image),n,`class="icon-button" aria-label="${E(text)}" title="${E(text)}"`);
 const addr=(s,r)=>s.ip&&s.ip!=='invalid IP'?`http://${s.ip}:${r.port}/`:'';
 function nativeView(native){
  let info;
  switch(native.reason){
  case 'permission':info=t('Сервер пока не разрешает этому роутеру публиковать папки. Нужны drive:share для роутера, drive:access для клиентов и права на папки в правилах сети.','The server has not enabled sharing on this router. Set drive:share for the router, drive:access for clients and grant access to specific folders in network policy.');break;
  case 'unsupported':info=t('Установленный клиент не поддерживает Taildrive.','This client does not support Taildrive.');break;
  case 'unavailable':info=t('Не удалось получить список Taildrive. Проверьте клиент Tailscale.','Could not load shares. Check the Tailscale client.');break;
  default:info=t('Штатный диск Tailscale. Права чтения, записи и удаления задаёт администратор сети. Правила WebDAV на него не распространяются.','The native Tailscale drive uses network policy for read, write and delete permissions. WebDAV rules do not apply.');
  }
  return `<section><h2>Taildrive</h2><p>${info} <a href="https://tailscale.com/docs/features/taildrive" target="_blank" rel="noopener noreferrer">${t('Инструкция','Setup guide')}</a></p>
  ${native.ready?`<div class="actions">${btn('native-add',t('Добавить в Taildrive','Add to Taildrive'))}</div>`:''}
  <div id="drive-native-edit"></div>
  ${native.pending?.length?`<h3>${t('Требуется сверка','Review required')}</h3>
   <p>${t('Проверьте папку на исходном USB-накопителе. Если клиент её не публикует, можно снять отметку в панели и повторить настройку.','Check the folder on the original USB drive. If the client is not sharing it, you can clear the reservation and set it up again.')}</p>
   ${native.pending.map((item,i)=>`<div class="drive-native"><div><strong>${E(item.name)}</strong> · <bdi>${E(item.path)}</bdi></div>
    ${btn('native-reconcile',t('Сверить','Review'),i)}</div>`).join('')}`:''}
  ${(native.shares||[]).map((item,i)=>`<div class="drive-native"><strong>${E(item.name)}</strong>
   ${item.owned?btn('native-remove',t('Закрыть доступ','Stop sharing'),i):`<span>${t('Настроено вне панели','Managed externally')}</span>`}</div>`).join('')}</section>`;
 }
 function webdav(s){
  const peers=new Map(s.peers.map(p=>[p.id,p]));
  const rows=s.rules.map(({rule:r,active},i)=>{
   const writers=r.writers||[],url=addr(s,r);
   const names=r.peers.map(id=>(peers.get(id)?.name||id)+(writers.includes(id)?t(' · добавление',' · add files'):''));
   return `<tr><td><strong>${E(r.name)}</strong><small>${E(r.path)}</small></td>
   <td><div class="serve-endpoint"><span>${E(url||'—')}</span>${active&&url?tool('copy',t('Копировать адрес','Copy address'),i,'copy'):''}</div></td>
   <td title="${E(names.join(', '))}">${E(names.slice(0,3).join(', '))}${names.length>3?' +'+(names.length-3):''}</td>
   <td><label class="check-row drive-state"><input type="checkbox" role="switch" data-drive="toggle" data-i="${i}" aria-label="${E(r.name)}" ${r.enabled?'checked':''} ${!s.ready&&!r.enabled?'disabled':''}>${lanServiceBadge(active,r.enabled)}</label></td>
   <td><div class="serve-tools">${tool('edit',t('Изменить','Edit')+' '+r.name,i,'edit')}${tool('remove',t('Удалить','Delete')+' '+r.name,i,'close')}</div></td></tr>`;
  }).join('');
  return `<section><h2>${t('Папки WebDAV','WebDAV folders')}</h2>
   <p>${t('Откройте папку на USB для выбранных устройств Tailscale. Для скачивания откройте адрес в браузере. Для добавления файлов укажите этот же адрес в клиенте WebDAV.','Share a USB folder with selected Tailscale devices. Open its address in a browser to download files or in a WebDAV client to add files.')}</p>
   ${!s.ready?`<p class="note warn">${t('Проверьте соединение Tailscale и разрешите входящие подключения.','Check Tailscale connectivity and allow incoming connections.')}</p>`:''}
   ${s.full?`<p class="note warn">${t('В профиле уже 32 правила общего доступа.','This profile already has 32 sharing rules.')}</p>`:''}
   <div class="actions">${btn('new',t('Добавить папку','Add folder'),'','class="primary"'+(s.full?' disabled':''))}${btn('reload',t('Обновить','Refresh'))}</div>
   <div id="drive-edit"></div>
   <div class="table-wrap"><table class="table serve-table"><thead><tr>${[t('Папка','Folder'),t('Адрес в Tailscale','Tailscale address'),t('Устройства','Devices'),t('Состояние','Status'),t('Управление','Actions')].map(label=>`<th>${label}</th>`).join('')}</tr></thead>
   <tbody>${rows||`<tr><td class="serve-empty" colspan="5">${t('Нет общих папок WebDAV','No WebDAV shares')}</td></tr>`}</tbody></table></div>
   ${s.rules.some(x=>x.rule.enabled&&!x.active)?`<p class="note warn">${t('Проверьте папку на USB, порт и подключение к Tailscale.','Check the USB folder, port and Tailscale connection.')}</p>`:''}</section>`;
 }
 function edit(root,s,r,native,close,selected){
  const draft={kind:'folder',purpose:'drive',volume:r?.volume||selected?.volume||'',path:r?.path||selected?.path||''};
  const missing=r?.peers.filter(id=>!s.peers.some(p=>p.id===id))||[];
  const host=$(native?'#drive-native-edit':'#drive-edit',root);
  host.innerHTML=`<form id="serve-form" class="lan-service-form">
   <h3>${native?'Taildrive':r?t('Изменение папки','Edit folder'):t('Новая папка WebDAV','New WebDAV share')}</h3>
   <div class="serve-fields">
   <label>${t('Название','Name')}<input name="title" value="${E(r?.name||selected?.path.split('/').pop().slice(0,64)||'')}" autocomplete="off" ${native?'maxlength="63" pattern="[a-z0-9][a-z0-9_\\-]{0,62}"':'maxlength="64"'} required></label>
   ${native?'':`<label>${t('Порт','Port')}<input type="number" inputmode="numeric" name="port" min="1024" max="65535" required value="${E(r?.port||s.suggest.dav||'')}"></label>`}</div>
   ${native?`<p class="small muted">${t('Имя начинается со строчной латинской буквы или цифры. Допустимы дефис и подчёркивание. На диске Entware выберите вложенную папку в share/tsk-public.','Start with a lowercase letter or digit. Hyphens and underscores are allowed. On Entware storage select a subfolder under share/tsk-public.')}</p>`:''}
   <div data-drive-picker></div>
   ${native?`<label class="check-row"><input type="checkbox" name="consent" required><span>${t('Я проверил правила Taildrive на сервере, включая права на изменение и удаление файлов.','I checked Taildrive policy on the server, including write and delete permissions.')}</span></label>`:
    `<fieldset><legend>${t('Права устройств','Device permissions')}</legend>
     <p class="small muted">${t('Можно добавлять новые файлы до 2 ГиБ. Перезапись и удаление запрещены.','New files up to 2 GiB each. Overwriting and deleting are disabled.')}</p>
     ${missing.length?`<p class="note warn">${t('При сохранении будут исключены отсутствующие устройства','Missing devices will be removed on save')} · ${E(missing.join(', '))}</p>`:''}
     ${s.peers.length>6?`<label>${t('Поиск по имени или IP','Find by name or IP')}<input type="search" name="filter"></label>`:''}
     ${s.peers.length>1?`<label class="check-row"><input type="checkbox" name="grantedOnly">${t('Показать только устройства с доступом','Show allowed devices only')}</label>`:''}
     <div class="drive-permissions">${s.peers.map((p,i)=>`<div data-drive-peer><label>${E(p.name||p.id)} · ${E(p.ip)}
      <select data-right="${i}"><option value="">${t('Нет доступа','No access')}</option><option value="ro" ${r?.peers.includes(p.id)&&!r?.writers?.includes(p.id)?'selected':''}>${t('Чтение','Read')}</option>
       <option value="add" ${r?.writers?.includes(p.id)?'selected':''}>${t('Чтение и добавление','Read and add')}</option></select></label></div>`).join('')}</div>
     <p class="small muted" data-drive-count role="status"></p></fieldset>
     <label class="check-row"><input type="checkbox" role="switch" name="enabled" ${r?.enabled?'checked':''} ${!r?.enabled&&!s.ready?'disabled':''}>${t('Включить доступ','Enable sharing')}</label>`}
   <div class="actions"><button type="submit" class="primary">${t('Проверить изменения','Review changes')}</button>${btn('cancel',t('Отмена','Cancel'))}</div></form>`;
  const form=$('form',host),f=form.elements;
  decorateFields(form);
  const permissions=$$('[data-right]',form);
  const ids=match=>permissions.filter(x=>match(x.value)).map(x=>s.peers[Number(x.dataset.right)].id).sort();
  const params=()=>{
   const base={name:f.title.value.trim(),volume:draft.volume,path:draft.path};
   if(native)return {...base,operation:'add',revision:s.native.revision,confirm:f.consent.checked};
   return {operation:'save',revision:s.revision,rule:{...base,id:r?.id||'',kind:'webdav',port:Number(f.port.value),enabled:f.enabled.checked,peers:ids(Boolean),writers:ids(v=>v==='add')}};
  };
  const valid=p=>!!(draft.volume&&draft.path&&f.title.value.trim()&&form.checkValidity()&&(native?p.confirm:p.rule.peers.length&&p.rule.peers.length<=64));
  const refresh=serveDraft(form,params,native?'taildrive':'service-share',valid,'files');
  function update(){
   const p=params();
   if(!native)$('[data-drive-count]',form).textContent=s.peers.length?`${t('С доступом','Allowed')} · ${p.rule.peers.length} / 64   ·   ${t('С добавлением','Can add')} · ${p.rule.writers.length}`:t('В сети пока нет других устройств.','No other devices in this network.');
   if(!native&&r&&!p.rule.peers.length)$('[data-drive-count]',form).textContent=t('Чтобы закрыть доступ всем устройствам, отмените редактирование и отключите правило в таблице.','To revoke access for all devices, cancel editing and disable the rule in the table.');
   const query=f.filter?.value.trim().toLowerCase()||'';
   for(const select of permissions){
    const peer=s.peers[+select.dataset.right];
    select.closest('[data-drive-peer]').hidden=!!f.grantedOnly?.checked&&!select.value||![peer.name,peer.ip,peer.id].join(' ').toLowerCase().includes(query);
   }
   refresh(p);
  }
  $('[data-drive=cancel]',form).onclick=()=>{close();$(native?'[data-drive=native-add]':'[data-drive=new]',root)?.focus()};
  form.addEventListener('change',update);
  form.addEventListener('input',update);
  dispose=shareUSB.bind($('[data-drive-picker]',form),draft,update);
  update();f.title.focus();
 }
 async function bind(parent,selected){
  reset();
  const root=$('#drive-content',parent);
  if(!root)return;
  try{
   const s=await api('/api/taildrive');
   if(!root.isConnected)return;
   root.innerHTML=webdav(s)+nativeView(s.native);
   function close(){reset();$('#drive-edit',root).replaceChildren();$('#drive-native-edit',root).replaceChildren()}
   for(const b of $$('[data-drive]',root))b.onclick=()=>{
    const op=b.dataset.drive,i=Number(b.dataset.i),r=s.rules[i]?.rule;
    if(op==='copy')return void copyAddress(addr(s,r),b);
    if(op==='toggle')b.checked=r.enabled;
    if(settingsEditors.get('files')?.changed()&&!window.confirm(t('Сбросить изменения в правиле?','Discard changes to this rule?')))return;
    close();
    if(op==='reload'){parent.innerHTML=render();return void bind(parent)}
    if(op==='new'||op==='edit'||op==='native-add')return edit(root,s,op==='edit'?r:null,op==='native-add',close);
    if(op==='native-remove')return void plan('taildrive',{operation:'remove',revision:s.native.revision,name:s.native.shares[i].name});
    if(op==='native-reconcile'){
     const {name,mark}=s.native.pending[i];
     return void plan('taildrive',{operation:'reconcile',revision:s.native.revision,name,mark});
    }
    if(r)void plan('service-share',{operation:op==='toggle'?(r.enabled?'disable':'enable'):op,id:r.id,revision:s.revision});
   };
   if(selected?.webdav&&selected.volume&&selected.path){
    const hits=s.rules.filter(({rule:r})=>r.volume===selected.volume&&r.path===selected.path);
    if(hits.length===1||(!hits.length&&!s.full))edit(root,s,hits[0]?.rule,false,close,selected);
    else if(hits.length>1){
     const out=$('#drive-edit',root);
     out.innerHTML=`<p>${t('У этой папки несколько правил. Выберите нужное.','This folder has multiple rules. Choose one.')}</p>`;
     for(const {rule} of hits){
      const choice=document.createElement('button');choice.type='button';choice.textContent=rule.name+' · '+rule.port;
      choice.onclick=()=>edit(root,s,rule,false,close);
      out.append(choice);
     }
    }
   }
  }catch(e){
   if(root.isConnected){root.innerHTML=`<p class="note warn" role="alert">${E(e.message)}</p>${btn('retry',t('Повторить','Try again'))}`;$('[data-drive=retry]',root).onclick=()=>{parent.innerHTML=render();void bind(parent)}}
  }
 }
 return {render,bind,reset};
})();
