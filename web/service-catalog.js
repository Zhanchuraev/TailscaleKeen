'use strict';

Object.assign(enMessages,{
 'Чтение каталога':'Catalog readers',
 'Обновите каталог и проверьте список разрешённых устройств.':'Refresh the catalog and check the list of allowed devices.',
 'Не удалось сохранить разрешения каталога.':'Could not save catalog permissions.',
 'Не удалось прочитать разрешения каталога. Доступ закрыт.':'Could not read catalog permissions. Access is blocked.',
 'Каталог недоступен. Проверьте разрешение на другом роутере и доступ по TCP 42589 внутри Tailscale.':'Catalog unavailable. Check permission on the other router and access to TCP 42589 over Tailscale.',
 'Выбранные устройства смогут узнать названия, протоколы и порты сервисов. Права на подключение к ним не изменятся.':'Selected devices will see service names, protocols and ports. Connection permissions will stay the same.',
 'Роутер закроет доступ к каталогу. Правила сервисов сохранятся.':'The router will stop sharing its catalog. Service rules will stay in place.'
});

const serviceCatalog=(()=>{
 const t=serveText;
 function render(s){
  const available=s.online&&s.peers.some(p=>p.online);
  const peers=new Map(s.peers.map(p=>[p.id,p]));
  const readers=s.readers.map(id=>peers.get(id)?.name||id);
  const status=!readers.length?t('Выключено','Off'):s.listening?t('Включено','On'):t('Неактивно','Inactive');
  return `<h2>${t('Сервисы других роутеров','Services on other routers')}</h2>
   <p class="serve-hint">${t('Выберите роутер с TailscaleKeen. На нём нужно разрешить этому устройству чтение каталога. Список запрашивается только по кнопке.','Choose a router running TailscaleKeen. Allow this device to read its catalog on that router. The list is requested only when you press the button.')}</p>
   <div class="serve-fields"><label>${t('Роутер в сети Tailscale','Router in this tailnet')}
    <select data-catalog="source" ${available?'':'disabled'}>
    <option value="">${available?t('Выберите роутер','Choose a router'):t('Нет доступных узлов','No peers online')}</option>
    ${s.peers.map(p=>`<option value="${E(p.id)}" ${p.online?'':'disabled'}>${E(p.name)} · ${E(p.ip)}${p.online?'':' · '+t('Не в сети','Offline')}</option>`).join('')}
   </select></label></div>
   <div class="actions"><button class="primary" data-catalog="read" disabled>${t('Получить каталог','Get catalog')}</button>
   <button data-catalog="reload">${t('Обновить узлы','Refresh peers')}</button></div>
   <div data-catalog="result" aria-live="polite"></div>
   <div class="serve-host"><strong>${t('Каталог этого роутера','This router’s catalog')}</strong>
    <span class="status-badge ${s.listening?'good':readers.length?'warn':''}">${status}</span>
    <button data-catalog="edit" ${!readers.length&&(!s.ready||!s.peers.length)?'disabled':''}>${t('Настроить доступ','Manage access')}</button>
   </div>
   ${readers.length?`<p class="small">${t('Чтение разрешено','Allowed readers')} · ${readers.map(E).join(', ')}</p>`:''}
   <p class="serve-hint">${t('Выбранные узлы увидят названия, протоколы и порты Serve и одобренных сервисов. Для устройств LAN видны только активные правила с разрешением для этого узла. Доступ к приложениям регулируют правила сети.','Selected peers see names, protocols and ports for Serve and approved services. LAN entries appear only for active rules that allow that peer. Network policy still controls access to applications.')}</p>
   ${!s.ready?`<p class="note">${t('Для публикации подключитесь к Tailscale и разрешите входящие соединения.','Connect to Tailscale and allow incoming connections to share this catalog.')}</p>`:
    readers.length&&!s.listening?`<p class="note warn">${t('Проверьте, свободен ли TCP 42589 на адресе Tailscale.','Check whether TCP 42589 is free on the Tailscale address.')}</p>`:''}
   <div id="serve-edit"></div>`;
 }
 function results(rows){
  if(!rows.length)return `<p class="note">${t('Роутер не опубликовал сервисы для этого узла.','The router has no services to share with this peer.')}</p>`;
  const kinds={router:t('Роутер','Router'),service:t('Сервис','Service'),lan:'LAN'};
  return `<div class="table-wrap"><table class="table serve-table"><thead><tr>
   <th>${t('Название и адрес','Name and address')}</th><th>${t('Протокол и порт','Protocol and port')}</th><th>${t('Источник','Source')}</th></tr></thead>
   <tbody>${rows.map(r=>`<tr><td><strong>${E(r.name)}</strong><div class="serve-endpoint"><span>${E(r.address)}</span>
    <button class="icon-button" data-catalog="copy" aria-label="${E(t('Копировать адрес','Copy address')+' '+r.name)}" title="${t('Копировать адрес','Copy address')}">${icon('copy')}</button></div></td>
    <td>${E(serveProtocols[r.protocol])} · ${E(r.port)}</td><td>${E(kinds[r.kind])}</td></tr>`).join('')}</tbody></table></div>
    <p class="muted small">${t('Доступность приложений не проверялась. Для HTTPS проверьте имя в сертификате.','Application reachability has not been tested. For HTTPS, check the certificate name.')}</p>`;
 }
 function edit(root,s,finish){
  const online=ok=>ok?t('В сети','Online'):t('Не в сети','Offline');
  const selected=new Set(s.readers);
  const peers=[...s.peers,...s.readers.filter(id=>!s.peers.some(p=>p.id===id)).map(id=>({name:id,id,missing:true}))];
  const box=$('#serve-edit',root);
  box.innerHTML=`<form id="serve-form" class="lan-service-form">
   <h3>${t('Кому разрешено читать каталог','Who can read this catalog')}</h3>
   <p class="small muted">${t('Для обмена нужен TCP 42589 в сети Tailscale. Снимите все отметки, чтобы закрыть каталог.','Sharing requires TCP 42589 over Tailscale. Clear all selections to stop sharing.')}</p>
   ${peers.length>6?`<label>${t('Поиск по имени или IP','Find by name or IP')}<input name="filter" type="search"></label>`:''}
   <div class="lan-service-peers">${peers.map(p=>`<label class="check-row">
    <input type="checkbox" name="reader" value="${E(p.id)}" ${selected.has(p.id)?'checked':!s.ready?'disabled':''}>
    <span>${E(p.name)}<small>${p.missing?t('Узел отсутствует','Missing peer'):E(p.ip)+' · '+online(p.online)}</small></span></label>`).join('')}</div>
   <p class="muted small" role="status" data-catalog="count"></p>
   <div class="actions"><button type="submit" class="primary">${t('Проверить изменения','Review changes')}</button>
    <button type="button" data-catalog="cancel">${t('Отмена','Cancel')}</button></div></form>`;
  const form=$('form',box),choices=$$('[name=reader]',form);
  decorateFields(form);
  choices.forEach(input=>input.removeAttribute('role'));
  const params=()=>({revision:s.revision,readers:choices.filter(p=>p.checked).map(p=>p.value).sort()});
  const refresh=serveDraft(form,params,'service-catalog',p=>p.readers.length<=64&&(p.readers.length!==selected.size||p.readers.some(id=>!selected.has(id))));
  form.oninput=()=>{
   const key=form.elements.filter?.value.trim().toLowerCase()||'';
   for(const c of choices)c.parentElement.hidden=!c.parentElement.textContent.toLowerCase().includes(key);
   const p=params();
   $('[data-catalog=count]',form).textContent=t('Выбрано','Selected')+' · '+p.readers.length+' / 64';
   refresh(p);
  };
  form.oninput();
  $('[data-catalog=cancel]',form).onclick=finish;
  (form.elements.filter||choices.find(p=>!p.disabled))?.focus();
 }
 function bind(root,s,reload,close){
  const get=key=>$('[data-catalog='+key+']',root);
  const source=get('source'),read=get('read'),out=get('result'),editor=get('edit'),refresh=get('reload');
  decorateFields(source.parentElement.parentElement);
  refresh.onclick=reload;
  editor.onclick=()=>{
   editor.disabled=refresh.disabled=true;
   edit(root,s,()=>{close();editor.disabled=refresh.disabled=false;editor.focus();});
  };
  source.onchange=()=>{out.replaceChildren();read.disabled=!source.value;};
  read.onclick=async()=>{
   if(read.disabled||!source.value)return;
   read.disabled=source.disabled=true;
   out.textContent=t('Получаем каталог…','Fetching catalog…');
   try{
    const reply=await api('/api/service-catalog-read',{realm:s.realm,source:source.value});
    if(!out.isConnected)return;
    out.innerHTML=results(reply.services);
    $$('[data-catalog=copy]',out).forEach((b,i)=>b.onclick=()=>copyAddress(reply.services[i].address,b));
   }catch(e){if(out.isConnected)out.innerHTML=`<p class="error" role="alert">${E(e.message)}</p>`;}
   finally{read.disabled=source.disabled=false;}
  };
 }
 return {render,bind};
})();
