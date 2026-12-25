'use strict';

Object.assign(enMessages,{
 'Общий доступ':'Sharing','Файлы и сайты':'Files and sites','Прокси':'Proxies',
 'Проверьте тип публикации, название, порт и список устройств.':'Check the type, name, port and device list.',
 'Не удалось прочитать публикации этого профиля. Доступ закрыт.':'Cannot read this profile’s shares. Access is closed.',
 'Не удалось сохранить публикацию. Проверьте свободное место.':'Could not save this share. Check free space.',
 'Выбранные устройства смогут читать файлы по HTTP внутри Tailscale. Доступ к сайту распространяется на его содержимое.':'Selected devices can read files over HTTP within Tailscale. Website access covers all its content.',
 'Выбранные устройства смогут открывать публичные сайты через этот роутер по TCP на портах 80 и 443.':'Selected devices can access public websites through this router over TCP ports 80 and 443.',
 'Подключения к этой публикации будут закрыты. Файлы останутся на диске.':'Connections to the share will close. Files will stay on disk.',
 'Публикация будет выключена. Доступ к сети не изменится.':'The share will be off. Network access will not change.'
});

const serviceShares=(()=>{
 const t=serveText;
 const types=()=>({file:t('Файл','File'),folder:t('Папка','Folder'),site:t('Статический сайт','Static site'),socks5:'SOCKS5','http-proxy':t('HTTP-прокси','HTTP proxy')});
 const endpoint=(s,r)=>s.ip&&s.ip!=='invalid IP'&&r.port? (s.proxies?`${s.ip}:${r.port}`:`http://${s.ip}:${r.port}/`):'';
 function render(s){
  const kinds=types(),peers=new Map(s.peers.map(p=>[p.id,p]));
  const tool=(op,n,label,image)=>`<button type="button" class="icon-button" data-share="${op}" data-i="${n}" title="${E(label)}" aria-label="${E(label)}">${icon(image)}</button>`;
  const rows=s.rules.map(({rule:r,active},i)=>{
   const addr=endpoint(s,r);
   const names=r.peers.map(id=>peers.get(id)?.name||id);
   return `<tr><td><strong>${E(r.name)}</strong><small>${E(kinds[r.kind])}</small>${r.path?`<small>${E(r.path)}</small>`:''}</td>
    <td><div class="serve-endpoint"><span>${E(addr||'—')}</span>${addr&&active?tool('copy',i,t('Копировать адрес','Copy address')+' '+r.name,'copy'):''}</div></td>
    <td title="${E(names.join(', '))}">${E(names.slice(0,3).join(', '))}${names.length>3?' +'+(names.length-3):''}</td>
    <td><label class="check-row"><input type="checkbox" role="switch" data-share="toggle" data-i="${i}" aria-label="${E(r.name)}" ${r.enabled?'checked':''} ${!r.enabled&&!s.ready?'disabled':''}>${lanServiceBadge(active,r.enabled)}</label></td>
    <td><div class="serve-tools">${tool('edit',i,t('Изменить','Edit')+' '+r.name,'edit')}${tool('remove',i,t('Удалить','Delete')+' '+r.name,'close')}</div></td></tr>`;
  }).join('');
  return `<h2>${s.proxies?t('Прокси','Proxies'):t('Файлы и сайты','Files and sites')}</h2>
   <p class="serve-hint">${s.proxies?t('Выберите устройства Tailscale и укажите адрес прокси в их настройках. Доступны публичные сайты на портах TCP 80 и 443. Локальные сети и UDP закрыты.','Select Tailscale devices and enter the proxy address in their settings. Only public websites on TCP ports 80 and 443 are available. Private networks and UDP are blocked.'):t('Откройте выбранным устройствам Tailscale доступ к файлу, папке или сайту на USB-накопителе. Файлы доступны только для чтения.','Share a file, folder or site on a USB drive with selected Tailscale devices. Files are read-only.')}</p>
   ${s.ready?'':`<p class="note warn">${t('Для включения проверьте соединение Tailscale и разрешите входящие подключения.','To enable, check Tailscale connectivity and allow incoming connections.')}</p>`}
   ${s.full?`<p class="note warn">${t('В профиле уже 32 правила для файлов, сайтов и прокси.','This profile already has 32 file, site and proxy rules.')}</p>`:''}
   <div class="actions"><button type="button" class="primary" data-share="new" ${s.full?'disabled':''}><span aria-hidden="true">＋</span> ${s.proxies?t('Добавить прокси','Add proxy'):t('Открыть доступ','Add share')}</button>
    <button type="button" data-share="reload">${t('Обновить','Refresh')}</button></div>
   <div id="serve-edit"></div>
   <div class="table-wrap"><table class="table serve-table"><thead><tr>${[t('Название','Name'),t('Адрес в Tailscale','Tailscale address'),t('Кому разрешено','Allowed devices'),t('Состояние','Status'),t('Управление','Actions')].map(h=>`<th>${h}</th>`).join('')}</tr></thead>
    <tbody>${rows||`<tr><td class="serve-empty" colspan="5">${t('Правил пока нет','No rules yet')}</td></tr>`}</tbody></table></div>
   ${s.rules.some(x=>x.rule.enabled&&!x.active)?`<p class="note warn">${s.proxies?t('Проверьте порт и доступность Tailscale.','Check the port and Tailscale connection.'):t('Проверьте USB-накопитель, выбранный путь, порт и доступность Tailscale.','Check the USB drive, selected path, port and Tailscale connection.')}</p>`:''}`;
 }
 function edit(root,s,r,close){
  const kinds=types(),options=s.proxies?['socks5','http-proxy']:['file','folder','site'];
  const suggested=k=>s.suggest[s.proxies?k:'usb']||'';
  const draft={kind:r?.kind||options[0],volume:r?.volume||'',path:r?.path||''};
  const ids=new Set(r?.peers||[]),missing=[...ids].filter(id=>!s.peers.some(p=>p.id===id));
  $('#serve-edit',root).innerHTML=`<form id="serve-form" class="lan-service-form">
   <h3>${r?t('Изменение правила','Edit rule'):t('Новое правило','New rule')}</h3>
   <div class="serve-fields">
    <label>${t('Название','Name')}<input name="title" value="${E(r?.name||'')}" autocomplete="off" maxlength="64" required></label>
    <label>${t('Тип','Type')}<select name="kind">${options.map(k=>`<option value="${k}" ${draft.kind===k?'selected':''}>${E(kinds[k])}</option>`).join('')}</select></label>
    <label>${t('Порт','Port')}<input type="number" inputmode="numeric" name="port" min="1024" max="65535" required value="${E(r?.port||suggested(draft.kind))}"></label>
   </div>
   <p class="small muted" data-share-hint></p><div data-share-picker></div>
   <fieldset><legend>${t('Кому разрешён доступ','Allowed devices')}</legend>
    ${missing.length?`<p class="note warn">${t('При сохранении будут исключены отсутствующие устройства','Missing peers will be removed on save')} · ${E(missing.join(', '))}</p>`:''}
    ${s.peers.length>6?`<label>${t('Поиск по имени или IP','Find by name or IP')}<input type="search" name="filter"></label>`:''}
    <div class="lan-service-peers">${s.peers.map(p=>`<label class="check-row"><input type="checkbox" name="peers" value="${E(p.id)}" ${ids.has(p.id)?'checked':''}><span>${E(p.name||p.id)}<small>${E(p.ip)} · ${p.online?t('В сети','Online'):t('Не в сети','Offline')}</small></span></label>`).join('')}</div>
    <p class="small muted" data-count role="status"></p>
   </fieldset>
   <label class="check-row"><input name="enabled" type="checkbox" role="switch" ${r?.enabled?'checked':''} ${!s.ready&&!r?.enabled?'disabled':''}><span>${t('Включить правило','Enable rule')}</span></label>
   <div class="serve-preview"><output></output></div>
   <div class="actions"><button type="submit" class="primary">${t('Проверить изменения','Review changes')}</button><button type="button" data-share="cancel">${t('Отмена','Cancel')}</button></div>
  </form>`;
  const form=$('#serve-form',root),f=form.elements;
  decorateFields(form);
  const boxes=$$('[name=peers]',form);
  const params=()=>({operation:'save',revision:s.revision,rule:{id:r?.id||'',kind:draft.kind,name:f.title.value.trim(),path:draft.path,volume:draft.volume,port:Number(f.port.value),peers:boxes.filter(b=>b.checked).map(b=>b.value).sort(),enabled:f.enabled.checked}});
  const refresh=serveDraft(form,params,'service-share',({rule:x})=>!!x.name&&x.port>=1024&&x.port<=65535&&x.peers.length>0&&x.peers.length<=64&&(s.proxies||x.path&&x.volume)&&(!x.enabled||s.ready));
  function update(){
   const p=params(),x=p.rule;
   $('[data-count]',form).textContent=boxes.length?t('Выбрано устройств','Selected devices')+' · '+x.peers.length+' / 64':t('В сети нет других устройств.','There are no other devices in this network.');
   $('.serve-preview output',form).textContent=x.enabled?[kinds[x.kind],endpoint(s,x)].filter(Boolean).join(' · '):t('Сохранить без включения доступа','Save without granting access');
   refresh(p);
  }
  function choose(){
   if(draft.kind!==f.kind.value){
    if(f.port.value===String(suggested(draft.kind)))f.port.value=suggested(f.kind.value);
    draft.kind=f.kind.value;draft.volume='';draft.path='';
   }
   $('[data-share-hint]',form).textContent=s.proxies?t('Подключение без пароля. Роутер проверяет устройство через Tailscale.','No password required. The router verifies each device through Tailscale.'):draft.kind==='site'?t('Выберите папку с index.html или index.htm. Доступ распространяется на файлы сайта.','Select a folder containing index.html or index.htm. Access covers the site files.'):draft.kind==='folder'?t('Будут доступны также вложенные папки и файлы.','Subfolders and their contents will also be shared.'):'';
   if(!s.proxies)shareUSB.bind($('[data-share-picker]',form),draft,update);
   update();
  }
  if(f.filter)f.filter.oninput=()=>{for(const b of boxes)b.closest('label').hidden=!b.closest('label').textContent.toLowerCase().includes(f.filter.value.toLowerCase().trim());};
  f.kind.onchange=choose;
  form.addEventListener('input',update);
  form.addEventListener('change',update);
  $('[data-share=cancel]',form).onclick=()=>{close();$('[data-share=new]',root).focus();};
  choose();
  f.title.focus();
 }
 function bind(root,s,load,close){
  for(const b of $$('[data-share]',root))b.onclick=()=>{
   const op=b.dataset.share,r=s.rules[+b.dataset.i]?.rule;
   if(op==='copy'){void copyAddress(endpoint(s,r),b);return;}
   if(op==='toggle')b.checked=r.enabled;
   if(settingsEditors.get('serve')?.changed()&&!window.confirm(t('Сбросить изменения в правиле?','Discard changes to this rule?')))return;
   close();
   if(op==='reload')return void load();
   if(op==='new'||op==='edit')return edit(root,s,r,close);
   if(r)void plan('service-share',{operation:op==='toggle'?(r.enabled?'disable':'enable'):op,id:r.id,revision:s.revision});
  };
 }
 return {render,bind};
})();
