'use strict';

// Never cache remote client details across pages, accounts or networks.
const fleetPanel=(()=>{
 const t=serveText;
 let current=null,returnToUpdates=null;
 const rights={none:t('Нет доступа','No access'),view:t('Просмотр','View'),wake:t('Просмотр и пробуждение','View and wake'),
  update:t('Просмотр и обновления','View and update'),manage:t('Просмотр, пробуждение и обновления','View, wake and update'),
  admin:t('Администратор роутера','Router administrator')};
 const allowsWake=role=>['wake','manage','admin'].includes(role);
 const allowsUpdates=role=>['update','manage','admin'].includes(role);
 const discard=()=>!settingsEditors.get('fleet')?.changed()||window.confirm(t('Сбросить несохранённые изменения?','Discard unsaved changes?'));
 const adminTitle=t('Управление','Manage');
 const tabs=(items,key,active)=>`<div role="group" class="serve-tabs" aria-label="${key==='tab'?t('Мои роутеры','My routers'):t('Сведения о роутере','Router details')}">
  ${items.map(([id,text,hint])=>`<button type="button" data-fleet-${key}="${id}" aria-pressed="${active===id}"${hint?` title="${E(hint)}"`:''}>${E(text)}</button>`).join('')}</div>`;
 const title=t('Мои роутеры','My routers');
 const refreshText=t('Обновить','Refresh');
 const aggregateTitles={map:t('Карта сети','Network map'),inventory:t('Клиенты','Clients'),publications:t('Публикации','Publications'),dns:'DNS'};
 function render(){
  return intro(title,'',
   `<button type="button" data-fleet-refresh>${icon('refresh')} ${refreshText}</button>`)+
   `<div id="fleet-content">${tabs([['routers',t('Роутеры','Routers')],...Object.entries(aggregateTitles),['files',t('Файлы','Files')],...(typeof panelPerformance!=='undefined'?[['performance',t('Производительность','Performance')]]:[]),...(session.role==='owner'?[['hub',t('Центр управления','Control center')]]:[]),['review',t('Сверка сети','Network checks')],['journal',t('Журнал','Journal')],['batch',t('Групповая настройка','Group settings')],['updates',t('Обновления','Updates')],['access',t('Доступ к роутеру','Router access')]],'tab','routers')}
    <div data-fleet-status role="status"></div><div data-fleet-body></div></div>`;
 }
 const statusText=r=>({
  locked:t('Нужен доступ','Access required'),legacy:t('Нужно обновление','Update required'),
  offline:t('Не в сети','Offline'),unavailable:t('Нет ответа','No response'),
  ready:rights[r.role]
 })[r.status]||'—';
 function panelLink(r){
  // The server provides a verified peer address, never an arbitrary URL.
  const ip=String(r.ip),port=Number(r.port);
  const octets=ip.split('.');
  if(!['ready','locked','legacy'].includes(r.status)||!r.online||ip==='100.100.100.100'||!Number.isInteger(port)||port<1||port>65535||
   octets.length!==4||octets[0]!=='100'||Number(octets[1])<64||Number(octets[1])>127||
   !octets.every(x=>/^(?:0|[1-9]\d{0,2})$/.test(x)&&Number(x)<=255))return '';
  return `<a class="fleet-link" href="http://${ip}:${port}/" target="_blank" rel="noopener noreferrer" title="${t('Открыть панель в новой вкладке','Open the panel in a new tab')}">${icon('external')} ${t('Панель','Panel')}</a>`;
 }
 const cell=(label,content)=>`<td data-label="${E(label)}">${content}</td>`;
 const table=(headers,rows,kind)=>`<div class="table-wrap"><table class="table fleet-table fleet-${kind}"><thead><tr>${headers.map(x=>`<th scope="col">${E(x)}</th>`).join('')}</tr></thead><tbody>${rows.join('')}</tbody></table></div>`;
 const label=r=>r.name||r.ip||r.id;
 const dot=up=>`<i class="fleet-dot ${up?'up':''}" aria-hidden="true"></i>`;
 const load=r=>Number.isFinite(r?.load1)?r.load1.toLocaleString(panelLocale,{minimumFractionDigits:2,maximumFractionDigits:2}):'—';
 const memory=r=>r?.memory_total>0&&r.memory_available>0?Math.round(100*(1-r.memory_available/r.memory_total))+'%':'—';
 const durationText=sec=>sec>0?[Math.floor(sec/86400)+t(' д',' d'),Math.floor(sec/3600)%24+t(' ч',' h'),Math.floor(sec/60)%60+t(' мин',' min')].slice(sec>=86400?0:sec>=3600?1:2).join(' '):'—';
 const peerList=s=>[s.self,...s.peers];
 const canRead=r=>r?.status==='ready'&&['view','wake','update','manage','admin'].includes(r.role);
 const thermalLabel=t('Температура','Temperature');
 const temperature=(r,local=false)=>canRead(r)&&(local||r.online)?thermalReading(r.report?.thermal):'—';
 const speedSupported=r=>versionOK(r.version)&&!older(r.version,'1.49.0');
 function quickLinks(r,local){
  if(!canRead(r)||(!local&&!r.online))return '';
  const items=[['clients',t('Клиенты','Clients')],['routes',t('Маршруты','Routes')]];
  if(local||r.role==='admin'){
   items.push(['control',adminTitle]);
   if(!local&&speedSupported(r))items.push(['speed',t('Скорость','Speed')]);
  }
  const title=t('Действия','Actions');
  return `<details class="fleet-quick" data-router="${E(r.id)}">
   <summary aria-label="${title} · ${E(label(r))}">${title}</summary>
   <div>${items.map(([view,text])=>`<button type="button" class="text-link" data-fleet-quick="${view}" aria-label="${text} · ${E(label(r))}">${text}</button>`).join('')}</div>
  </details>`;
 }
 const backLink=state=>`<button type="button" class="text-link" data-fleet-back>← ${aggregateTitles[state.tab]||(state.tab==='performance'?t('Производительность','Performance'):t('Все роутеры','All routers'))}</button>`;
 function overview(s,expanded){
  const headers=[t('Роутер','Router'),t('Доступ','Access'),t('Панель и клиент','Panel and client'),t('Нагрузка за 1 мин','1 min load'),t('Память','Memory used'),thermalLabel,t('Маршруты','Routes'),''];
  const unavailable=r=>['offline','unavailable'].includes(r.status);
  const hidden=s.peers.filter(unavailable);
  const rows=list=>list.map(r=>{
   const live=canRead(r),local=r===s.self,v=live?r.report:null;
   const name=live?`<button type="button" class="text-link" data-fleet-open="${E(r.id)}">${E(label(r))}</button>`:E(label(r));
   return `<tr><td>${dot(r.online&&r.status!=='unavailable')}<div>${name}<small>${E(r.ip)}</small></div></td>
    ${cell(headers[1],local?t('Этот роутер','This router'):live&&r.role==='admin'?`<button type="button" class="text-link" data-fleet-admin="${E(r.id)}">${adminTitle}</button>`:E(statusText(r)))}
    ${cell(headers[2],`${E(r.version||'—')}${v?`<small>Tailscale ${E(v.client_version||'—')}</small>`:''}`)}
    ${cell(headers[3],load(v)+panelRecovery.summary(v?.recovery)+(v?.alerts>0?`<small class="fleet-warning">${t('Предупреждения','Alerts')} · ${E(v.alerts)}</small>`:''))}${cell(headers[4],memory(v))}${cell(headers[5],E(temperature(r,local)))}${cell(headers[6],E(v?.route_count??'—'))}
    <td>${quickLinks(r,local)}${local?'':panelLink(r)}</td></tr>`;
  });
  const available=peerList(s).filter(r=>!unavailable(r));
  const monitored=available.filter(r=>canRead(r)&&versionOK(r.version)&&!older(r.version,'1.40.0'));
  const alerts=monitored.reduce((sum,r)=>sum+(r.report?.alerts||0),0);
  return `<div class="section-heading"><h2>${t('Панели в сети','Panels on this network')} <span class="pill">${available.length}</span></h2>
    ${monitored.length?`<span class="${alerts?'fleet-warning':'muted'}">${dot(!alerts)}${t('Мониторинг роутеров','Monitored routers')} · ${monitored.length} &nbsp; ${t('Предупреждения','Alerts')} · ${alerts}</span>`:''}</div>
   <p class="muted">${t('В «Действиях» выберите раздел роутера. Ссылка «Панель» открывает отдельный вход по адресу Tailscale.','Choose a section under Actions. The Panel link opens a separate sign-in at the Tailscale address.')}</p>
   ${!s.ready?`<p class="note warn">${t('Проверьте соединение Tailscale и разрешение входящих подключений.','Check Tailscale connectivity and allow incoming connections.')}</p>`:''}
   ${s.truncated?`<p class="note">${t('Удалённых узлов в обзоре','Remote peers in this view')} · ${s.peers.length} / ${s.choices.length}. ${t('Первыми показаны узлы с доступом к этому роутеру.','Peers with access to this router are listed first.')}</p>`:''}
   ${table(headers,rows(available),'routers')}
   ${s.peers.some(r=>r.status==='locked')?`<p class="note">${t('Для просмотра откройте «Мои роутеры → Доступ к роутеру» на нужном устройстве и разрешите доступ для','To view a locked router, open My routers → Router access on that router and grant access to')} <strong>${E(label(s.self))}</strong> (${E(s.self.ip)}).</p>`:''}
   ${s.peers.some(r=>r.status==='legacy')?`<p class="muted">${t('Для общего обзора обновите старые панели до версии 1.35.0 или новее.','Update older panels to version 1.35.0 or later to include them in this view.')}</p>`:''}
   ${hidden.length?`<details data-fleet-hidden ${expanded?'open':''}><summary>${t('Узлы без ответа и не в сети','Unreachable and offline peers')} · ${hidden.length}</summary>${table(headers,rows(hidden),'routers')}</details>`:''}`;
 }
 function clients(r,local){
  const v=r.report,list=v.clients||[];
  if(v.clients_error)return `<p class="note warn">${t('Не удалось получить список клиентов. Попробуйте обновить данные.','Could not retrieve clients. Try refreshing.')}</p>`;
  if(!list.length)return `<p class="muted">${t('Нет клиентов локальной сети','No LAN clients')}</p>`;
  const h=[t('Клиент','Client'),t('Адрес','Address'),t('Сегмент','Segment'),t('Состояние','Status'),''];
  const rows=list.map((c,i)=>{
   const wake=wakeable(r,c);
   return `<tr><td>${dot(c.online)}<div>${E(c.name||c.ip||c.mac)}</div></td>
   ${cell(h[1],`${E(c.ip||'—')}<small>${E(c.mac)}</small>`)}${cell(h[2],E(c.segment||'—'))}
   ${cell(h[3],c.online?t('В сети','Online'):t('Не в сети','Offline'))}
   <td>${wake?`<button type="button" data-fleet-wake="${i}">${t('Разбудить по сети','Wake on LAN')}</button>`:''}</td></tr>`;
  });
  return `<div class="section-heading"><h3>${t('Клиенты локальной сети','LAN clients')} <span class="pill">${list.filter(c=>c.online).length} / ${list.length}</span></h3>
   <input type="search" class="search" data-fleet-query placeholder="${t('Имя, IP или MAC','Name, IP or MAC')}" aria-label="${t('Поиск клиентов','Find clients')}"></div>
   ${!local&&r.role==='view'?`<p class="muted">${t('Этому роутеру разрешён только просмотр.','This router has view-only access.')}</p>`:''}
   ${list.length<v.client_count?`<p class="note">${t('Показано клиентов','Showing clients')} · ${list.length} / ${E(v.client_count)}</p>`:''}
   ${table(h,rows,'clients')}<p data-fleet-empty hidden>${t('Ничего не найдено','No matches')}</p>`;
 }
 function routes(r){
  const v=r.report,conflicts=r.compare?.overlaps||[],items=v.routes||[];
  const warnings=conflicts.length?`<h3>${t('Пересечения с этим роутером','Overlaps with this router')}</h3>
   <p class="muted">${t('Одинаковые подсети могут быть резервными. Сопоставьте назначения маршрутов до изменения настроек.','Identical subnets may provide failover. Check the purpose of both routes before making changes.')}</p>
   ${table([t('Этот роутер','This router'),label(r),t('Совпадение','Match')],conflicts.map(c=>`<tr><td>${E(c.local)}</td><td>${E(c.remote)}</td><td>${c.duplicate?t('Полное','Exact'):t('Пересечение','Overlap')}</td></tr>`),'overlaps')}`:'';
  return `${warnings}${r.compare?.truncated?`<p class="note warn">${t('Сравнение маршрутов выполнено частично.','Only part of the routing data was compared.')}</p>`:''}
   <h3>${t('Объявленные маршруты','Advertised routes')} <span class="pill">${items.length<v.route_count?items.length+' / ':''}${E(v.route_count)}</span></h3>
   <p class="muted">${t('Без маршрутов Exit Node. Одобрение проверьте на сервере.','Excludes exit routes. Check approvals on the server.')}</p>
   ${items.length?`<ul class="fleet-prefixes">${items.map(item=>`<li>${E(item)}</li>`).join('')}</ul>`:`<p>${t('Нет объявленных маршрутов','No advertised routes')}</p>`}`;
 }
 function settings(s,r){
  const options={client_version:t('Клиент Tailscale','Tailscale client'),thermal:thermalLabel,accept_dns:t('Приём DNS','Accept DNS'),accept_routes:t('Приём маршрутов','Accept routes'),
   exit_advertised:t('Предлагать себя как Exit Node','Advertise as an exit node'),exit_selected:t('Выбран Exit Node','Exit node selected'),
   allow_lan:t('Доступ к LAN при использовании Exit Node','LAN access with an exit node'),shields_up:t('Блокировать входящие подключения','Block incoming connections'),no_snat:t('Отключить SNAT','Disable SNAT')};
  const cellValue=(node,k)=>k==='thermal'?E(temperature(node,node.id===s.self.id)):typeof node.report?.[k]==='boolean'?(node.report[k]?t('Да','Yes'):t('Нет','No')):E(node.report?.[k]||'—');
  const same=r.id===s.self.id,diff=r.compare?.differences||[];
  const rows=Object.entries(options).map(([k,name])=>`<tr class="${diff.includes(k)?'fleet-diff':''}"><td>${name}${diff.includes(k)?`<small>${t('Различается','Different')}</small>`:''}</td>
   ${!same?`<td>${cellValue(s.self,k)}</td>`:''}<td>${cellValue(r,k)}</td></tr>`);
  return table([t('Параметр','Setting'),...(!same?[t('Этот роутер','This router')]:[]),label(r)],rows,'settings');
 }
 function access(state){
  const {body,s}=state;
  const grants=new Map((s.access||[]).map(g=>[g.id,g.role]));
  const peers=[...s.choices];
  for(const id of grants.keys())if(!peers.some(p=>p.id===id))peers.push({id,missing:true});
  peers.sort((a,b)=>Number(grants.has(b.id))-Number(grants.has(a.id)));
  const rows=peers.map((r,i)=>{
   const current=grants.get(r.id)||'none';
   const extra=s.access.find(g=>g.id===r.id)?.extras||{};
   const choices=[['packages',t('Обновление утилит Entware (для управления)','Entware utility updates (admin only)')],['files',t('USB и Taildrop','USB and Taildrop')],['publish',t('Публичные ссылки','Public links')],
    ['requests',t('Запрашивать файлы на USB','Request files on USB')],['linkOptions',t('Настраивать ссылки и получателей','Manage links and recipients')],
    ['replicas',t('Управлять копиями на VPS','Manage VPS copies')],['services',t('Порты и сервисы','Ports and services')],['funnel',t('Открывать приложения в интернете через Funnel','Publish applications online with Funnel')],['probe',t('Проверка сайтов (для управления)','Website checks (admin only)')],['topology',t('Связи на карте (для управления) — видимость и тип связи с узлами','Map connections (admin only) — peer visibility and path types')],['activePath',t('Проверять связь с узлами на карте (TSMP)','Test peer connectivity on the map (TSMP)')]];
   const more=`<div class="fleet-extra-grants" ${current==='none'?'hidden':''}>${choices.map(([key,text])=>
    `<label class="check-row"><input type="checkbox" data-extra-grant="${key}" ${extra[key]?'checked':''} ${(!s.ready||r.missing)&&!extra[key]?'data-no-grant':''}><span>${text}</span></label>`).join('')}</div>`;
   const canGrant=s.ready&&!r.missing;
   const option=role=>`<option value="${role}" ${current===role?'selected':''}>${rights[role]}</option>`;
   return `<tr><td>${dot(r.online)}<div>${E(label(r))}<small>${E(r.ip||'')}</small></div></td>
   <td>${r.missing?t('Нет в списке устройств','Not in device list'):r.online?t('В сети','Online'):t('Не в сети','Offline')}</td>
   <td><select aria-label="${E(label(r))}" data-fleet-grant="${i}" ${!canGrant&&current==='none'?'disabled':''}>${Object.keys(rights).filter(role=>canGrant||current==='admin'||current==='manage'&&role!=='admin'||role==='none'||role===current||current!=='none'&&role==='view').map(option).join('')}</select>${more}</td></tr>`;
  });
  body.innerHTML=`<h2>${t('Доступ к роутеру','Router access')} · ${E(label(s.self))}</h2>
   <p>${t('Выбранные устройства смогут просматривать локальных клиентов, маршруты и настройки этого роутера. Право на пробуждение позволяет отправлять клиентам Wake-on-LAN.','Selected devices can view LAN clients, routes and settings on this router. Wake access allows sending Wake-on-LAN packets to clients.')}</p>
   ${!s.ready?`<p class="note warn">${t('Пока Tailscale недоступен, права можно только сократить или отозвать.','While Tailscale is unavailable, you can only reduce or revoke permissions.')}</p>`:''}
   <form id="fleet-access"><div class="section-heading"><span data-fleet-count role="status"></span>
    <input type="search" class="search" data-fleet-query placeholder="${t('Имя или IP','Name or IP')}" aria-label="${t('Поиск устройств','Find devices')}"></div>
    ${table([t('Устройство','Device'),t('Состояние','Status'),t('Права','Permissions')],rows,'grants')}
    <p data-fleet-empty hidden>${t('Ничего не найдено','No matches')}</p>
    <p class="note warn" data-extra-warning hidden>${t('Права получает весь выбранный узел. USB разрешает читать, копировать и менять файлы, отправлять их через Taildrop. Публичные ссылки открывают скачивание из интернета. Для запросов файлов, настроек ссылок и VPS нужны права администратора, USB и публичных ссылок. Для Funnel нужны администратор и управление портами. По отдельному разрешению узел сможет открыть приложение всему интернету. Управление портами позволяет менять Serve и Services. Проверка сайтов отправляет запросы HTTPS с этого роутера.','Permissions apply to the entire selected node. USB allows reading, copying and changing files and sending via Taildrop. Public links allow internet downloads. File requests, link settings and VPS copies require router administrator, USB and public link permissions. Funnel requires router administrator and port management permissions and can expose an application to the internet. Port access allows changing Serve and Services. Website checks send HTTPS requests from this router.')}</p>
    <p class="note warn" data-fleet-grant-warning hidden>${t('Право на обновление позволит всему выбранному узлу запускать установку панели и официального клиента на этом роутере, в том числе по расписанию. Во время обновления возможен перерыв связи. Разрешайте это только доверенным роутерам.','Update permission lets the entire selected node start panel and official client updates on this router, including scheduled runs. Connectivity can be interrupted. Grant this only to trusted routers.')}</p>
    <p class="note warn" data-fleet-admin-warning hidden>${t('Весь выбранный узел получит права на просмотр журналов, изменение маршрутов, доступа и Exit Node, резервное копирование, восстановление настроек и перезапуск служб. Включает пробуждение, обновления и ручной замер скорости до 8 МиБ в минуту.','The entire selected node can read logs, change routes, access and exit nodes, back up and restore settings and restart services. Includes wake, update and manual speed tests up to 8 MiB per minute.')}</p>
    <div class="form-actions"><button type="submit" class="primary">${t('Проверить изменения','Review changes')}</button><button type="button" data-fleet-reset>${t('Сбросить изменения','Discard changes')}</button></div>
   </form>`;
  const form=$('form',body),selectors=$$('[data-fleet-grant]',form);
  function syncExtras(){
   for(const select of selectors){
    const box=$('.fleet-extra-grants',select.closest('td'));
    box.hidden=select.value==='none';
    const enabled=key=>$('[data-extra-grant='+key+']',box).checked;
    const restricted=['requests','linkOptions','replicas','funnel','packages'];
    for(const input of $$('[data-extra-grant]',box)){
     const name=input.dataset.extraGrant;
     const missing=name==='activePath'&&!enabled('topology')||name==='publish'&&!enabled('files')||name==='funnel'&&!enabled('services')||['requests','linkOptions','replicas'].includes(name)&&!enabled('publish');
     input.disabled=box.hidden||(['probe','topology','activePath'].includes(name)||restricted.includes(name))&&select.value!=='admin'||input.hasAttribute('data-no-grant')||missing;
     if(input.disabled)input.checked=false;
     if(restricted.includes(name)&&session.role!=='owner')input.disabled=true;
    }
   }
  }
  syncExtras();
  const params=()=>({revision:s.revision,grants:selectors.filter(x=>x.value!=='none').map(x=>{
   const g={id:peers[Number(x.dataset.fleetGrant)].id,role:x.value};
   const selected=$$('[data-extra-grant]:checked',x.closest('td'));
   if(selected.length)g.extras=Object.fromEntries(selected.map(input=>[input.dataset.extraGrant,true]));
   return g;
  })});
  const refresh=serveDraft(form,params,'fleet-access',p=>alive(state)&&form.isConnected&&s===state.s&&p.grants.length<=32&&settingsEditors.get('fleet')?.changed(),'fleet');
  function update(){
   syncExtras();
   const p=params(),count=$('[data-fleet-count]',form);
   $('[data-extra-warning]',form).hidden=!p.grants.some(g=>g.extras);
   count.textContent=t('Устройства с доступом','Devices with access')+' · '+p.grants.length+' / 32';
   count.classList.toggle('warn',p.grants.length>32);
   $('[data-fleet-grant-warning]',form).hidden=!p.grants.some(g=>allowsUpdates(g.role));
   $('[data-fleet-admin-warning]',form).hidden=!p.grants.some(g=>g.role==='admin');
   $('[data-fleet-reset]',form).disabled=!settingsEditors.get('fleet').changed();
   refresh(p);
  }
  $('[data-fleet-reset]',form).onclick=()=>{if(alive(state))access(state)};
  form.onchange=update;
  filter(body,peers);update();
 }
 function filter(body,rows){
  const query=$('[data-fleet-query]',body);
  if(!query)return;
  const items=$$('tbody tr',body);
  query.oninput=()=>{
   const value=query.value.trim().toLowerCase();
   items.forEach((tr,i)=>{const r=rows[i];tr.hidden=![r.name,r.id,r.ip,r.mac,r.segment].join(' ').toLowerCase().includes(value)});
   $('[data-fleet-empty]',body).hidden=items.some(tr=>!tr.hidden);
  };
  query.oninput();
 }
 function details(state,r){
  const {body,s}=state,local=r.id===s.self.id,v=r.report;
  const admin=local||r.role==='admin';
  if(['control','speed'].includes(state.view)&&!admin||local&&state.view==='speed')state.view='clients';
  if(['files','services'].includes(state.view)&&!r.extras?.[state.view])state.view='clients';
  const other=peerList(s).filter(canRead);
  const warnings=r.compare?.overlaps?.length||0;
  body.innerHTML=`${backLink(state)}
   <div class="fleet-select"><label>${t('Роутер','Router')}<select data-fleet-select>${other.map(p=>`<option value="${E(p.id)}" ${p.id===r.id?'selected':''}>${E(label(p))} · ${E(p.ip)}</option>`).join('')}</select></label>
   ${local?'':panelLink(r)}</div>
   <p class="muted">${local?t('Этот роутер','This router'):E(statusText(r))} · TailscaleKeen ${E(r.version)} · Tailscale ${E(v.client_version)}</p>
   ${panelRecovery.summary(v.recovery,true)}
   <dl class="fleet-stats">${[[t('Время работы','Uptime'),durationText(v.uptime)],[t('Нагрузка за 1 мин','1 min load'),load(v)],[t('Занято памяти','Memory used'),memory(v)],[thermalLabel,temperature(r,local)],[t('Маршруты','Routes'),v.route_count]].map(([k,value])=>`<div><dt>${k}</dt><dd>${E(value)}</dd></div>`).join('')}</dl>
   ${tabs([['clients',t('Клиенты','Clients')],['routes',t('Маршруты','Routes')+(warnings?' · '+warnings:''),warnings?t('Пересечений маршрутов','Route overlaps')+' · '+warnings:''],['settings',local?t('Настройки','Settings'):t('Сравнение','Compare')],...(admin?[['control',adminTitle]]:[]),...(admin&&!local?[['speed',t('Скорость','Speed')]]:[]),...(r.extras?.files?[['files',t('Файлы','Files')]]:[]),...(r.extras?.services?[['services',t('Порты и сервисы','Ports and services')]]:[])],'view',state.view)}
   ${!admin&&!local?`<p class="muted">${t('Чтобы менять настройки, на удалённом роутере в разделе «Доступ к роутеру» дайте право «Администратор роутера» этому устройству','To change settings, open Router access on the other router and grant Router administrator to this device')} · ${E(label(s.self))}.</p>`:''}
   ${!local&&(!r.extras?.files||!r.extras?.services||!r.extras?.publish)?note(r.extras?t('Для работы с USB, публичными ссылками и портами выдайте отдельные права на этом роутере в разделе «Доступ к роутеру».','To use USB, public links and ports, grant separate permissions on this router under Router access.'):t('Для управления файлами и портами нужна панель 1.47.0 или новее.','Files and ports require panel version 1.47.0 or later.')):''}
   <div data-fleet-detail></div>`;
  decorateFields(body);
  $('[data-fleet-select]',body).onchange=e=>{
   if(!discard()){e.target.value=r.id;return}
   void read(state,e.target.value);
  };
  const pane=$('[data-fleet-detail]',body);
  function show(view){
   leaveControl(state);
   leaveExtra(state);
   state.view=view;
   for(const b of $$('[data-fleet-view]',body))b.setAttribute('aria-pressed',String(b.dataset.fleetView===view));
   if(view==='control'&&admin){void control(state,r,pane);return}
   if(view==='speed'&&admin){
    const scope=startExtra(state);
    trackExtra(scope,fleetSpeed.mount(pane,{node:r,self:s.self,realm:s.realm,supported:speedSupported(r),alive:scope.alive}));
    return;
   }
   if((view==='files'||view==='services')&&r.extras?.[view]){
    pane.replaceChildren();
    const scope=startExtra(state);
    const module=view==='files'?fleetFiles:fleetServices;
    const call=(params,kind=view)=>callExtra(state,scope,r,kind,params);
    const advanced=session.role==='owner'&&(local||r.role==='admin');
    const node=advanced&&local?{...r,extras:{...r.extras,requests:true,linkOptions:true,replicas:true,funnel:true}}:r;
    trackExtra(scope,module.mount(pane,{node,advanced,peers:peerList(s),call,alive:scope.alive,publications:state.tab==='hub'&&state.center==='links'}));
    return;
   }
   pane.innerHTML=view==='clients'?clients(r,local):view==='routes'?routes(r):settings(s,r);
   filter(pane,v.clients||[]);
   for(const b of $$('[data-fleet-wake]',pane))bindWake(state,b,r,v.clients[Number(b.dataset.fleetWake)]);
  }
  for(const b of $$('[data-fleet-view]',body))b.onclick=()=>{if(b.dataset.fleetView!==state.view&&discard())show(b.dataset.fleetView)};
  show(state.view);
 }
 const controlTopics={
  settings:t('Подсети и DNS','Subnets and DNS'),routes:t('Публикация подсетей','Advertise subnets'),
  list:t('Списки маршрутов','Route lists'),exit:'Exit Node',device:t('Доступ устройств','Device access'),
  devices:t('Групповой доступ LAN','Batch LAN access'),policy:t('Копирование политики доступа','Copy access policy'),
  group:t('Политики доступа','Access policies'),history:t('История изменений','Change history'),
  dns:t('DNS роутера и клиентов','Router and client DNS'),sync:t('Обмен списками маршрутов','Route list exchange'),
  copy:t('Копирование настроек','Copy settings'),backups:t('Резервные копии','Backups'),
  health:t('Диагностика и журнал','Diagnostics and log'),restart:t('Перезапуск служб','Restart services')
 };
 const prefs=['accept_dns','accept_routes','snat','stateful'];
 const review=t('Проверить изменения','Review changes');
 const retryRead=t('Проверьте состояние роутера перед повтором.','Check the router status before trying again.');
 const waiting=t('Запрашиваю состояние роутера…','Checking router status…');
 const flagText=value=>value?t('Включено','On'):t('Выключено','Off');
 const option=(id,name,selected=false,disabled=false)=>'<option value="'+E(id)+'"'+(selected?' selected':'')+(disabled?' disabled':'')+'>'+E(name)+'</option>';
 const chooser=(name,caption,items)=>'<label>'+E(caption)+'<select name="'+name+'">'+items.join('')+'</select></label>';
 const toggle=(key,name,on)=>'<label class="check-row"><input type="checkbox" name="'+key+'"'+(on?' checked':'')+'><span>'+E(name)+'</span></label>';
 const note=(text,warn=false)=>'<p class="'+(warn?'note warn':'muted')+'">'+E(text)+'</p>';
 function leaveControl(state){
  const c=state?.control;
  if(!c)return;
  state.control=null;
  c.abort.abort();clearInterval(c.clock);clearTimeout(c.timer);
  if(state.root.isConnected)settingsEditors.delete('fleet');
 }
 function checkView(view,id){
  if(view?.source!==id||!view.revision||!view.network?.settings||!view.maintenance||
    !prefs.every(k=>typeof view.network.settings[k]==='boolean'))throw Error(t('Неполные данные роутера. Обновите список.','Incomplete router information. Refresh the list.'));
  return view;
 }
 async function control(state,r,pane,topic='settings',notice='',listID='',focus={}){
  leaveControl(state);
  const local=r.id===state.s.self.id;
  if(!alive(state)||state.selected!==r.id||!local&&r.role!=='admin'||!pane.isConnected)return;
  const c=state.control={abort:new AbortController(),topic};
  const active=()=>alive(state)&&state.control===c&&pane.isConnected&&state.selected===r.id;
  const target={realm:state.s.realm,source:r.id};
  const refresh=(message='')=>{if(active())void control(state,r,pane,c.topic,message,listID,focus)};
  const readView=async (source,signal)=>{
   const signals=[c.abort.signal,AbortSignal.timeout(45000)];
   if(signal)signals.push(signal);
   const response=await api('/api/fleet-control',{...target,source},AbortSignal.any(signals));
   return checkView(response,source);
  };
  pane.innerHTML='<div class="fleet-control"><div class="section-heading"><h3>'+E(label(r))+'</h3>'+
   '<button type="button" data-control-refresh>'+icon('refresh')+' '+t('Проверить состояние','Check status')+'</button></div>'+
   '<p role="status" data-control-info></p><div data-control-content></div></div>';
  const content=$('[data-control-content]',pane),info=$('[data-control-info]',pane);
  const retry=$('[data-control-refresh]',pane);
  retry.onclick=()=>{if(discard())refresh()};
  retry.disabled=true;info.textContent=[notice,waiting].filter(Boolean).join(' ');
  let view;
  try{view=await readView(r.id)}
  catch(e){if(active())info.textContent=[notice,e.message,retryRead].filter(Boolean).join(' ');return}
  finally{if(active())retry.disabled=false}
  if(!active())return;
  info.textContent=notice;
  if(view.pending){pendingTrial(c,content,info,target,view.pending,active,refresh);return}
  const topics=Object.entries(controlTopics).filter(([id])=>{
   if(id==='sync')return !local&&session.role==='owner';
   if(id==='history')return !!view.history;
   if(id==='group')return !!view.history&&!!view.network.access;
   if(local&&['backups','restart'].includes(id))return false;
   return !['devices','policy'].includes(id)||!!view.network.access;
  });
  if(!topics.some(([id])=>id===c.topic)){
   content.innerHTML=note(t('Раздел недоступен. Проверьте права, профиль и версию панели.','Section unavailable. Check permissions, profile and panel version.'),true);return;
  }
  content.innerHTML=(local?note(t('Пробные изменения на этом роутере действуют две минуты. Проверьте связь и подтвердите их здесь. При потере связи настройки вернутся автоматически.','Trial changes on this router expire in two minutes. Check connectivity and confirm here. Connection loss triggers automatic rollback.')):'')+
   chooser('topic',t('Раздел','Section'),topics.map(([id,name])=>option(id,name,c.topic===id)))+
   '<div data-control-section></div>';
  const picker=$('[name=topic]',content),section=$('[data-control-section]',content);
  decorateFields(content);
  function open(topic){
   if(!active())return;
   c.scope?.copyRequest?.abort();
   settingsEditors.delete('fleet');
   c.topic=topic;
   const scope={};c.scope=scope;
   const live=()=>active()&&c.scope===scope;
   function run(action,values,snapshot){
    if(!live()||!values||preparingPlan||pendingPlan||c.busy)return;
    const editor={
     snapshot:()=>live()?JSON.stringify([target,view.revision,action,snapshot()]):'',
     active:live,
     started:()=>{
      c.busy=true;retry.disabled=true;picker.disabled=true;settingsEditors.delete('fleet');
      section.innerHTML=note(t('Выполняю команду на роутере…','Running on the router…'));
     },
     finished:job=>{
      if(!live())return;
      const restart=action.startsWith('restart-')&&job?.state==='done';
      if(restart){
       info.textContent=t('Перезапуск запрошен. Через несколько секунд проверим доступность.','Restart requested. Checking connectivity in a few seconds.');
       section.replaceChildren();retry.disabled=false;c.timer=setTimeout(()=>refresh(),6000);
      }else refresh(job?.state==='done'?'':retryRead);
     }
    };
    void plan('fleet-control',{...target,action,revision:view.revision,values},undefined,editor);
   }
   function form(markup,action,values,caption=review){
    section.innerHTML='<form>'+markup+'<div class="form-actions"><button type="submit" class="primary">'+E(caption)+'</button></div></form>';
    const el=$('form',section),submit=$('[type=submit]',el);
    const params=()=>values(el.elements);
    const update=()=>{submit.disabled=!params()};
    settingsEditors.set('fleet',{changed:()=>live()&&el.isConnected&&!!params()});
    el.oninput=el.onchange=update;
    el.onsubmit=e=>{e.preventDefault();update();if(!submit.disabled)run(action,params(),params)};
    update();return el;
   }
   const n=view.network,m=view.maintenance,settings=n.settings;
   switch(topic){
    case 'settings':
     form(prefs.map(k=>toggle(k,labels[k],settings[k])).join('')+
      note(t('Приём маршрутов и публикация своих подсетей настраиваются отдельно.','Receiving routes and advertising subnets are independent.')),'settings',fields=>{
      const changes=prefs.filter(k=>fields[k].checked!==settings[k]);
      return changes.length?Object.fromEntries(changes.map(k=>[k,fields[k].checked])):null;
     });
     break;
    case 'routes':{
     if(n.routes_locked){section.innerHTML=note(t('Для изменения полного списка откройте «Подсети и DNS» на самом роутере.','Edit the full list under Subnets and DNS on the router itself.'),true);break}
     const routes=n.routes||[];
     form('<label>'+t('Локальные подсети','Local subnets')+'<textarea name="routes" rows="5" spellcheck="false" placeholder="192.168.10.0/24">'+E(routes.join('\n'))+'</textarea></label>'+
      note(t('До 128 частных подсетей IPv4 или IPv6, по одной в строке. Очистка снимает только эти объявления. Публичные адреса, 4via6, списки и Exit Node сохранятся.','Up to 128 private IPv4 or IPv6 subnets, one per line. Clearing this field withdraws only these subnets. Public addresses, 4via6, lists and Exit Node remain unchanged.')),
      'routes',fields=>{
       const next=fields.routes.value.split(/[\s,]+/).filter(Boolean);
       return next.join(',')===routes.join(',')?null:{routes:next};
      });
     break;
    }
    case 'list':
     selectRule(n.lists||[],section,form,false,listID,id=>{listID=id});
     break;
    case 'device':
     selectRule(n.devices||[],section,form,true,focus.device||'',id=>{focus.device=id});
     break;
    case 'group':
     editAccessGroup(section,n.access,form,focus);break;
    case 'history':
     changeHistory(section,view.history,run,focus.history);break;
    case 'devices':
     batchClients(section,n,form);break;
    case 'dns':
     dnsClients(section,n,form,run,local,r);break;
    case 'policy':
     copyPolicy(state,r,section,n,form,readView,live,scope);break;
    case 'sync':
     if(!local&&session.role==='owner')exchangeLists(state,r,section,live,scope);
     break;
    case 'exit':{
     const exits=n.exits||[];
     const initial=settings.advertise_exit?'advertise':settings.exit_node?'via':'direct';
     if(n.failover){section.innerHTML=note(t('Выход задан автоматически или с резервированием. Проверьте Exit Node на самом роутере.','Automatic or backup exit node selection is active. Check Exit Node on the router first.'),true);break}
     const options=exits.map(x=>option(x.id,x.name||x.id,x.id===settings.exit_node,!x.online));
     if(settings.exit_node&&!exits.some(x=>x.id===settings.exit_node))options.push(option(settings.exit_node,t('Недоступный узел','Unavailable node'),true,true));
     const el=form(chooser('mode',t('Режим выхода','Exit mode'),[
      option('direct',t('Напрямую','Direct'),initial==='direct'),option('advertise',t('Предлагать этот роутер как Exit Node','Advertise this router as an exit node'),initial==='advertise'),
      option('via',t('Через другой узел','Use another exit node'),initial==='via',!exits.some(x=>x.online))])+
      '<div data-exit-options>'+chooser('exit_node','Exit Node',[option('',t('Выберите узел','Choose a node'),!settings.exit_node),...options])+
      note(t('Доступ к локальной сети останется включённым.','Local network access will stay enabled.'))+'</div>',
      'settings',fields=>{
       const via=fields.mode.value==='via',id=via?fields.exit_node.value:'';
       if(via&&!exits.some(x=>x.id===id&&x.online))return null;
       const next={exit_node:id,advertise_exit:fields.mode.value==='advertise'};
       if(via)next.allow_lan=true;
       const keys=Object.keys(next).filter(k=>settings[k]!==next[k]);
       return keys.length?Object.fromEntries(keys.map(k=>[k,next[k]])):null;
      });
     const sync=()=>{$('[data-exit-options]',el).hidden=el.elements.mode.value!=='via'};
     el.elements.mode.onchange=sync;sync();break;
    }
    case 'copy':
     copySettings(state,r,section,form,readView,live,settings,scope);break;
    case 'health':
     diagnostics(section,m);break;
    case 'backups':
     backups(section,m,run);break;
    case 'restart':
     section.innerHTML=note(t('Перезапуск клиента прервёт соединение Tailscale. После перезапуска панели останутся только сохранённые замеры. Роутер продолжит работу.','Restarting the client interrupts Tailscale connectivity. Only saved samples survive a panel restart. The router stays on.'))+
      '<div class="form-actions"><button type="button" data-run="restart-panel">'+t('Перезапустить панель','Restart panel')+'</button>'+
      '<button type="button" data-run="restart-client">'+t('Перезапустить Tailscale','Restart Tailscale')+'</button></div>';
     for(const btn of $$('[data-run]',section))btn.onclick=()=>run(btn.dataset.run,{},()=>({}));
     break;
   }
   decorateFields(section);
  }
  picker.onchange=()=>{
   if(!discard()){picker.value=c.topic;return}
   open(picker.value);
  };
  open(c.topic);
 }
 function selectRule(rows,section,form,device,selectedID='',select=null){
  if(!rows.length){
   section.innerHTML=note(device?t('Для удалённой настройки добавьте клиента в «Доступ устройств» на самом роутере.','Add a client in Device access on the router first.'):t('Создайте список в разделе «Публикация маршрутов» на самом роутере.','Create a list in Route publication on the router first.'));
   return;
  }
  const modes={deny:t('Нет доступа','No access'),all:t('Все подсети','All subnets'),manual:t('Выбранные подсети','Selected subnets'),mixed:t('Подсети и источники','Subnets and sources'),peers:t('Выбранные источники','Selected sources')};
  function show(index){
   const item=rows[index];
   select?.(item.id);
   const options=rows.map((row,i)=>option(i,device?row.id:row.name,i===index));
   let markup=chooser('item',device?t('Устройство','Device'):t('Список','List'),options);
   const external=!item.grouped&&!item.filtered;
   if(device){
    const choices=['deny','all'];
    if(!choices.includes(item.mode))choices.unshift(item.mode);
    markup+=chooser('mode',t('Доступ к подсетям','Subnet access'),choices.map(k=>option(k,modes[k],k===item.mode,item.limited&&k==='deny'&&item.mode!=='deny')))+
     (external?'<div data-rule-external>'+toggle('external',t('Приём внешних маршрутов по режиму доступа','Accept external routes according to the access mode'),item.external)+'</div>':
      note(t('Внешние маршруты задаются группой или индивидуальным выбором источников.','External routes follow a group or custom source selection.')))+
     '<div data-rule-warning hidden>'+note(t('Смена режима сбросит индивидуальный выбор подсетей. Отключение доступа также очистит источники, списки и настройки DNS этого устройства.','Changing the mode resets individual subnet selections. Removing access also clears sources, lists and DNS settings for this device.'),true)+'</div>';
   }else{
    if(item.policy)markup+=note(t('Политика','Policy')+' · '+item.policy);
    markup+=item.available?toggle('enabled',t('Публиковать список','Publish list'),item.enabled):
     note(t('Проверьте политику списка на самом роутере.','Check the list policy on the router.'));
   }
   const el=form(markup,device?'device':'list',fields=>{
    if(!device)return item.available&&fields.enabled.checked!==item.enabled?{id:item.id,enabled:fields.enabled.checked}:null;
    const mode=fields.mode.value,next={id:item.id};
    if(mode!==item.mode)next.mode=mode;
    if(external&&mode!=='deny'&&(fields.external.checked!==item.external||item.mode==='deny'))next.external=fields.external.checked;
    return Object.keys(next).length>1?next:null;
   });
   el.elements.namedItem('item').onchange=e=>{
    if(discard())show(Number(e.target.value));else e.target.value=String(index);
   };
   if(device){
    const mode=el.elements.mode;
    const sync=()=>{
     if(external)$('[data-rule-external]',el).hidden=mode.value==='deny';
     $('[data-rule-warning]',el).hidden=mode.value===item.mode||mode.value!=='deny'&&['all','deny'].includes(item.mode);
    };
    mode.onchange=sync;sync();
   }
   decorateFields(el);
  }
  const first=selectedID?rows.findIndex(row=>row.id===selectedID):0;
  if(first<0){section.innerHTML=note(device?t('Адрес клиента изменился. Обновите карту сети.','The client address has changed. Refresh the network map.'):t('Список изменился. Вернитесь к публикациям и обновите данные.','The list has changed. Return to Publications and refresh.'),true);return}
  show(first);
 }
 // All clients are selected explicitly on the destination. Do not retain
 // IP/MAC selections when the operator changes router, source or policy.
 function clientChoices(rows,selected=null){
  return rows.map((d,i)=>'<label class="check-row"><input type="checkbox" name="client'+i+'"'+
   (selected?' disabled'+(selected.includes(d.id)?' checked':''):'')+'><span>'+E(d.id)+(d.note?' · '+E(d.note):'')+'</span></label>').join('');
 }
 const pickedClients=(el,rows)=>rows.filter((_,i)=>el['client'+i].checked).map(d=>d.id);
 function batchClients(section,n,form){
  const rows=n.devices||[];
  if(!rows.length){section.innerHTML=note(t('Сначала добавьте устройства в правила доступа LAN.','First enroll devices in LAN access.'));return}
  const options={deny:t('Запретить доступ','Deny access'),all:t('Все подсети','All subnets'),
   off:t('Закрыть внешние маршруты','Block external routes'),on:t('Внешние маршруты по режиму доступа','External routes by access mode')};
  const markup=chooser('operation',t('Действие для выбранных клиентов','Action for selected clients'),
   [option('',t('Выберите действие','Choose an action')),...Object.entries(options).map(([v,title])=>option(v,title))])+
   note(t('Смена режима сбрасывает индивидуальные подсети. Запрет удалит также источники, списки и DNS выбранных устройств. Настройки групп и расписания меняются отдельно.','Changing mode clears individual subnets. Denying access also clears sources, lists and DNS for the selected devices. Group settings and schedules are separate.'),true)+
   clientChoices(rows.map(d=>({...d,note:d.grouped?t('Группа','Group'):d.filtered?t('Свои источники','Custom sources'):d.limited?t('Ограничения','Limits'):''})));
  const el=form(markup,'devices',fields=>{
   const op=fields.operation.value,ids=pickedClients(fields,rows);
   if(!op||!ids.length)return null;
   return ['deny','all'].includes(op)?{ids,mode:op}:{ids,external:op==='on'};
  });
  el.elements.operation.onchange=()=>{
   const op=el.elements.operation.value;
   rows.forEach((d,i)=>{
    const box=el.elements['client'+i];
    box.disabled=op==='deny'&&(d.limited||d.mode==='deny')||op==='all'&&d.mode==='all'||
     ['off','on'].includes(op)&&(d.grouped||d.filtered||d.mode==='deny'||d.external===(op==='on'));
    if(box.disabled)box.checked=false;
   });
  };
 }
 function dnsClients(section,n,form,run,local,r){
  const rows=(n.devices||[]).filter(d=>typeof n.access?.dns?.[d.id]==='boolean').map(d=>({...d,note:flagText(n.access.dns[d.id])}));
  const on=n.settings.accept_dns;
  const head='<h3>Tailscale DNS · '+flagText(on)+'</h3><button type="button" data-router-dns>'+
   t(on?'Отключить приём DNS':'Принимать DNS',on?'Stop accepting DNS':'Accept DNS')+'</button>'+
   note(t('Правила защищённого DNS на порту 42587 настраивает владелец в разделе «Публикация маршрутов» выбранной панели.','Only the owner can edit secure resolver rules on port 42587 under Route publication on the selected panel.'))+
   (local?'<a href="#publish">'+t('Публикация маршрутов','Route publication')+'</a>':panelLink(r))+
   '<h3>'+t('DNS для списков LAN','LAN list DNS')+' · 42588</h3>'+
   note(t('Для клиентов с собственными именованными списками. Задайте порт 42588 на клиенте или пересылку DNS. Правила группы сохранятся.','For clients with individual named lists. Configure port 42588 or DNS forwarding on the client. Group rules remain unchanged.'));
  if(rows.length){
   form(head+chooser('dns',t('Изменение DNS','Change DNS'),[option('',t('Выберите действие','Choose an action')),option('on',flagText(true)),option('off',flagText(false))])+clientChoices(rows),
    'devices',fields=>{
     const dns=fields.dns.value==='on',ids=pickedClients(fields,rows).filter(id=>n.access.dns[id]!==dns);
     return fields.dns.value&&ids.length?{ids,dns}:null;
    });
  }else section.innerHTML=head+note(n.access?t('Нет отдельных клиентов с именованными списками.','No individual clients with named lists.'):t('Для доступа к DNS клиентов обновите панель и проверьте профиль.','Update the panel and check the profile for client DNS access.'));
  $('[data-router-dns]',section).onclick=()=>{if(discard())run('settings',{accept_dns:!on},()=>!on)};
 }
 async function dnsOverview(state){
  const {s,body}=state,scope=startExtra(state);
  const routers=peerList(s),queue=routers.filter(r=>r===s.self||s.ready&&r.online&&canRead(r)&&r.role==='admin');
  const results=new Map();
  body.innerHTML=note(waiting);
  async function collect(){
   while(scope.alive()&&queue.length){
    const r=queue.shift();
    try{
     const v=await api('/api/fleet-control',{realm:s.realm,source:r.id},AbortSignal.any([scope.abort.signal,AbortSignal.timeout(30000)]));
     results.set(r,checkView(v,r.id));
    }catch{/* Leave the unavailable router visible. */}
   }
  }
  await Promise.all(Array.from({length:Math.min(3,queue.length)},collect));
  if(!scope.alive())return;
  const h=[t('Роутер','Router'),'Tailscale DNS',t('Личные правила LAN · 42588','Individual LAN rules · 42588'),adminTitle];
  body.innerHTML='<h2>DNS</h2>'+note(t('Приём DNS для нескольких роутеров можно изменить в «Групповой настройке». В таблице показаны включённые личные правила и число клиентов, которым доступна настройка.','Use Group settings to change DNS acceptance on multiple routers. Counts show enabled individual DNS rules and eligible clients.'))+
   table(h,routers.map((r,i)=>{
    const v=results.get(r),n=v?.network,dns=Object.values(n?.access?.dns||{});
    return '<tr><td>'+E(label(r))+'<small>'+E(r.ip)+'</small></td>'+cell(h[1],v?flagText(n.settings.accept_dns):'—')+
     cell(h[2],n?.access?dns.filter(Boolean).length+' / '+dns.length:'—')+'<td>'+
     (v?'<button type="button" data-dns-router="'+i+'">'+(v.pending?t('Проверить','Check'):adminTitle)+'</button>':
      t('Нет связи или права управления','Unavailable or missing administrator access'))+'</td></tr>';
   }),'review');
  for(const btn of $$('[data-dns-router]',body))btn.onclick=()=>{
   if(!scope.alive()||!btn.isConnected||state.busy||preparingPlan||pendingPlan)return;
   const r=routers[Number(btn.dataset.dnsRouter)];
   leaveExtra(state);state.selected=r.id;state.view='control';
   body.innerHTML=backLink(state)+'<div data-dns-control></div>';
   void control(state,r,$('[data-dns-control]',body),'dns');
  };
 }
 function editAccessGroup(section,access,form,focus){
  const groups=access.policies.filter(g=>Object.hasOwn(access.members,g.name));
  if(!groups.length){
   section.innerHTML=note(t('Нет групп с полным составом выбранных местных устройств. Скопируйте политику или проверьте состав группы на роутере.','No complete groups of explicitly selected local devices. Copy a policy or check group membership on the router.'));return;
  }
  function show(index){
   const g=groups[index];
   if(!g){section.innerHTML=note(retryRead,true);return}
   focus.group=g.name;
   const markup=chooser('policyName',t('Группа','Group'),groups.map((item,i)=>option(i,item.name,i===index)))+
    '<h3>'+t('Клиенты LAN','LAN clients')+'</h3>'+note(access.members[g.name].join(' · '))+
    '<h3>'+t('Источники внешних маршрутов','External route sources')+'</h3>'+
    note(t('Снимите отметку, чтобы отключить источник для всей группы. Фильтры оставшихся источников сохранятся. Если снять все отметки, внешние маршруты группы закроются.','Clear a source to disable it for this group. Remaining list filters are preserved. Clearing all sources blocks external routes for this group.'))+
    (g.sources.length?g.sources.map((id,i)=>toggle('source'+i,id+' · '+(Object.hasOwn(g.lists,id)?t('Списки','Lists')+' '+g.lists[id].length:t('Все маршруты','All routes')),true)).join(''):note(t('Источники отключены','All sources disabled')))+
    toggle('dns','DNS · 42588',g.dns);
   const selected=fields=>g.sources.filter((id,i)=>fields['source'+i].checked);
   const el=form(markup,'group',fields=>{
    const sources=selected(fields),dns=fields.dns.checked;
    if(dns&&!sources.some(id=>Object.hasOwn(g.lists,id)))return null;
    return sources.length===g.sources.length&&dns===g.dns?null:{name:g.name,sources,dns};
   });
   const sync=()=>{
    const input=el.elements.dns;
    input.disabled=!selected(el.elements).some(id=>Object.hasOwn(g.lists,id));
    if(input.disabled)input.checked=false;
   };
   for(const input of $$('input[type=checkbox]',el))input.oninput=sync;
   el.elements.policyName.onchange=e=>{
    if(!discard()){e.target.value=String(index);return}
    show(Number(e.target.value));
   };
   sync();decorateFields(el);
  }
  show(focus.group?groups.findIndex(g=>g.name===focus.group):0);
 }
 function changeSummary(item){
  const first=item.first;
  return '<time>'+E(date(item.at))+'</time><span><strong>'+(item.reverted?t('Возврат · ','Reversal · '):'')+E(controlTopics[item.kind]||item.kind)+'</strong><br>'+
   E(uiText(first.name))+' · '+E(uiText(first.before)||'—')+' → '+E(uiText(first.after)||'—')+
   (item.count>1?' · +'+(item.count-1):'')+'</span>';
 }
 function changeHistory(section,history,run,selected){
  const items=history.items||[];
  if(history.unavailable||selected&&!items.some(item=>item.id===selected)){
   section.innerHTML=note(t('История изменилась или недоступна. Обновите карту сети.','History changed or is unavailable. Refresh the network map.'),true);return;
  }
  section.innerHTML=note(t('Здесь показаны подтверждённые изменения с этой панели. Возврат создаст новый план только для затронутых настроек. При расхождении проверка остановится. После применения подтвердите связь в течение двух минут.','Confirmed changes from this panel. Reversing creates a new plan for the affected settings only. Conflicting edits stop the review. After applying, confirm connectivity within two minutes.'))+
   (items.length?'<ul class="fleet-events">'+items.map((item,i)=>'<li>'+changeSummary(item)+'<button type="button" data-revert="'+i+'">'+t('Проверить возврат','Review reversal')+'</button></li>').join('')+'</ul>':note(t('Подтверждённых изменений пока нет.','No confirmed changes yet.')));
  for(const button of $$('[data-revert]',section)){
   const item=items[Number(button.dataset.revert)];
   button.onclick=()=>{if(button.isConnected)run('revert',{id:item.id},()=>item.id)};
   if(item.id===selected)button.focus();
  }
 }
 function copyPolicy(state,r,section,n,form,readView,live,scope){
  const sources=peerList(state.s).filter(x=>x.id!==r.id&&(x===state.s.self||x.online&&canRead(x)&&x.role==='admin'));
  const devices=(n.devices||[]).filter(d=>d.mode!=='deny');
  const caption=t('Выберите роутер','Select a router');
  function show(from='',view=null,index=-1){
   const policies=view?.network?.access?.policies||[],rule=policies[index];
   const group=rule&&Object.hasOwn(n.access.members||{},rule.name)?n.access.members[rule.name]:null;
   const rows=devices.filter(d=>group?group.includes(d.id):!d.grouped);
   let markup=chooser('source',t('Источник политики','Policy source'),[option('',caption,!from),...sources.map(x=>option(x.id,label(x)+' · '+x.ip,x.id===from))])+
    note(t('Копируются источники внешних маршрутов, фильтры списков и DNS группы. Состав одноимённой группы сохраняется. Для новой группы выберите местных клиентов вне групп.','Copies external sources, list filters and group DNS. Existing groups retain their members. For a new group choose ungrouped local clients.'))+
    '<p role="status" data-policy-status></p>';
   if(view)markup+=policies.length?chooser('group',t('Группа','Group'),[option('',t('Выберите группу','Select a group'),!rule),...policies.map((g,i)=>option(i,g.name,index===i))]):
    note(t('Нет доступных групп. Проверьте профиль и версию панели источника.','No available groups. Check the source profile and panel version.'));
   const locked=rule&&!group&&n.access.policies.some(g=>g.name===rule.name);
   if(rule){
    markup+=note(t('Источники','Sources')+' · '+(rule.sources.join(', ')||'—')+' · DNS '+flagText(rule.dns));
    if(rule.sources.length)markup+='<details><summary>'+t('Проверить фильтры списков','Review list filters')+'</summary>'+
     rule.sources.map(id=>note(id+' · '+(Object.hasOwn(rule.lists,id)?rule.lists[id].join(', '):t('Все списки источника','All source lists')))).join('')+'</details>';
    markup+=locked||!rows.length?note(t('Проверьте состав группы и доступные устройства на получателе.','Check target membership and eligible clients.'),true):clientChoices(rows,group);
   }
   const el=form(markup,'policy',fields=>{
    if(!rule||locked||!rows.length)return null;
    const ids=pickedClients(fields,rows);
    return ids.length?{from,revision:view.revision,name:rule.name,ids}:null;
   });
   el.elements.source.onchange=async e=>{
    if(!discard()){e.target.value=from;return}
    scope.copyRequest?.abort();
    const id=e.target.value;
    show(id);
    if(!id)return;
    const request=scope.copyRequest=new AbortController();
    const status=$('[data-policy-status]',section);status.textContent=waiting;
    try{
     const source=await readView(id,request.signal);
     if(!live()||request.signal.aborted)return;
     if(source.pending!==null){status.textContent=retryRead;return}
     show(id,source);
    }catch(err){if(live()&&!request.signal.aborted)status.textContent=err.message}
   };
   if(el.elements.group)el.elements.group.onchange=e=>{
    if(!discard()){e.target.value=rule?String(index):'';return}
    show(from,view,e.target.value===''?-1:Number(e.target.value));
   };
   decorateFields(el);
  }
  show();
 }
 // Route exchange has its own owner permission, revision and receipt.
 // Never feed drafts into a publication or change exchange grants here.
 function exchangeLists(state,r,section,live,scope){
  const realm=state.s.realm,peer=r.id,other=label(r)+' · '+r.ip,here=label(state.s.self);
  const request=scope.copyRequest=new AbortController();
  const call=(op,q={})=>api('/api/route-sync',{op,...q},AbortSignal.any([request.signal,AbortSignal.timeout(30000)]));
  const stale=()=>Error(t('Проверьте права обмена и обновите данные.','Check exchange permissions and refresh.'));
  section.innerHTML=note(t('Обмениваются только черновики до 56 КиБ. Действующие списки и политики сохранятся. На втором роутере отдельно разрешите обмен списками для этой панели.','Only drafts up to 56 KiB are exchanged. Active lists and policies stay unchanged. Allow list exchange separately for this panel on the other router.'))+
   '<a href="#publish">'+t('Черновики, задания и права обмена','Drafts, jobs and exchange permissions')+'</a>'+
   '<fieldset class="fleet-sync">'+chooser('direction',t('Направление','Direction'),[option('push',here+' → '+other),option('pull',other+' → '+here)])+
   chooser('hours',t('Обновление черновика','Draft refresh interval'),[option('0',t('Однократно','Once')),...[1,6,24].map(h=>option(h,h+t(' ч',' h')))])+
   '<button type="button" data-sync-load>'+t('Показать списки','Show lists')+'</button><div data-sync-options></div><div data-sync-check></div></fieldset><p role="status" data-sync-info></p>';
  const box=$('fieldset',section),kind=$('[name=direction]',box),hours=$('[name=hours]',box),names=$('[data-sync-options]',box),out=$('[data-sync-check]',box),status=$('[data-sync-info]',section);
  const view=async()=>{
   const v=await call('view');
   if(!live()||v?.realm!==realm||!v.revision||!v.peers?.some(x=>x.id===peer&&x.ip===r.ip&&x.online)||!v.drafts)throw stale();
   return v;
  };
  const act=async fn=>{
   if(box.disabled||!live())return;
   box.disabled=true;status.textContent=waiting;
   try{const msg=await fn();if(live())status.textContent=msg||''}
   catch(e){if(live())status.textContent=e.message}
   finally{if(live())box.disabled=false}
  };
  kind.onchange=()=>names.replaceChildren();
  box.onchange=()=>{out.replaceChildren();status.textContent=''};
  settingsEditors.set('fleet',{changed:()=>live()&&!!$('[data-sync-save]',out)});
  $('[data-sync-load]',box).onclick=()=>act(async()=>{
   names.replaceChildren();out.replaceChildren();
   const {revision}=await view(),direction=kind.value;
   // Index is a read-only check of the peer's separate exchange ACL.
   const index=await call('index',{revision,peer});
   let options=index.names;
   if(direction==='push'){
    const local=await api('/api/public-routes',undefined,AbortSignal.any([request.signal,AbortSignal.timeout(30000)]));
    if(local?.list_realm!==realm||local.pending)throw stale();
    options=(local.catalog||[]).filter(row=>row.kind!=='ipv4').map(row=>row.name);
   }
   if(!live()||!Array.isArray(options))throw stale();
   if(!options.length)return t('Нет сохранённых списков.','No saved lists.');
   names.innerHTML=options.map((name,i)=>toggle('list'+i,name,false)).join('')+'<button type="button" data-sync-preview>'+review+'</button>';
   $('[data-sync-preview]',names).onclick=()=>act(async()=>{
    out.replaceChildren();
    const chosen=options.filter((_,i)=>$('[name=list'+i+']',names).checked);
    if(!chosen.length)return t('Выберите списки.','Select lists.');
    const spec={kind:direction,peer,names:chosen,hours:Number(hours.value)};
    const preview=await call('preview',{revision,spec});
    if(!live()||!preview?.receipt||!Array.isArray(preview.lists)||preview.lists.length!==chosen.length||preview.lists.some((v,i)=>v.name!==chosen[i]||!Array.isArray(v.entries)))throw stale();
    out.innerHTML=note(t('Заменит соответствующий черновик. Получатель','Replaces a matching draft. Destination')+' · '+(direction==='push'?other:here)+' · '+hours.selectedOptions[0].textContent,true)+
     preview.lists.map(row=>'<details><summary>'+E(row.name)+' · '+row.entries.length+'</summary><textarea readonly aria-label="'+E(row.name)+'">'+E(row.entries.join('\n'))+'</textarea></details>').join('')+
     '<button type="button" class="primary" data-sync-save>'+t('Подтвердить обмен','Confirm exchange')+'</button>';
    $('[data-sync-save]',out).onclick=()=>act(async()=>{
     out.replaceChildren();names.replaceChildren();
     try{
      const saved=await call('save',{revision,spec,receipt:preview.receipt,confirm:true});
      if(!saved?.saved)throw stale();
      const after=await view();
      if(!Object.values(after.drafts).some(d=>d.spec?.peer===peer&&d.spec.kind===direction&&d.spec.hours===spec.hours&&JSON.stringify(d.spec.names)===JSON.stringify(chosen)&&JSON.stringify(d.lists)===JSON.stringify(preview.lists)))throw stale();
      return t('Черновик сохранён и проверен.','Draft saved and verified.');
     }catch{throw Error(t('Результат не подтверждён. Проверьте черновики на обоих роутерах перед повтором.','Outcome unconfirmed. Check drafts on both routers before retrying.'))}
    });
   });
  });
 }
 function copySettings(state,r,section,form,readView,live,to,scope){
  const sources=peerList(state.s).filter(x=>x.id!==r.id&&(x===state.s.self||canRead(x)&&x.role==='admin'));
  let selected='';
  function show(source,from){
   const keys=from?prefs.filter(k=>from[k]!==to[k]):[];
   let markup=chooser('source',t('Откуда копировать','Copy from'),[option('',t('Выберите роутер','Select a router'),!source),
    ...sources.map(x=>option(x.id,label(x)+' · '+x.ip,x.id===source))])+note(t('Копируются только выбранные переключатели. Ключи, адреса и списки остаются на своих роутерах.','Only selected switches are copied. Keys, addresses and lists stay on each router.'));
   if(from&&!keys.length)markup+=note(t('Все четыре параметра совпадают.','All four settings match.'));
   for(const k of keys)markup+=toggle(k,labels[k]+' · '+flagText(to[k])+' → '+flagText(from[k]),false);
   const el=form(markup+'<p data-copy-status role="status"></p>','settings',fields=>{
    const checked=keys.filter(k=>fields[k].checked);
    return checked.length?Object.fromEntries(checked.map(k=>[k,from[k]])):null;
   });
   selected=source;
   el.elements.source.onchange=async e=>{
    if(!discard()){e.target.value=selected;return}
    if(!live())return;
    scope.copyRequest?.abort();
    const id=e.target.value;
    show(id,null);
    if(!id)return;
    const request=scope.copyRequest=new AbortController();
    const status=$('[data-copy-status]',section);status.textContent=waiting;
    try{
     const response=await readView(id,request.signal);
     if(!live()||request.signal.aborted)return;
     if(response.pending){status.textContent=t('Дождитесь подтверждения настроек на источнике.','Wait for the source settings to be confirmed.');return}
     show(id,response.network.settings);
    }catch(error){if(live()&&!request.signal.aborted)status.textContent=error.message}
    finally{if(scope.copyRequest===request)scope.copyRequest=null}
   };
   decorateFields(el);
  }
  show('',null);
 }
 const eventNames={
   ...panelRecovery.events,
   fleet_wake:t('Отправлено пробуждение по сети','Wake-on-LAN packet sent'),fleet_install:t('Запущена установка обновления','Update installation started'),
   fleet_usb_mkdir:t('Создана папка','Folder created'),fleet_usb_move:t('Файл или папка перемещены','File or folder moved'),fleet_usb_prepare:t('Подготовлена папка USB','USB folder prepared'),
   fleet_usb_send:t('Отправка Taildrop запущена','Taildrop transfer started'),fleet_link_create:t('Создана публичная ссылка','Public link created'),fleet_link_revoke:t('Ссылка отозвана','Link revoked'),
   fleet_usb_stop:t('Остановка копирования USB запрошена','USB copy stop requested'),
   fleet_usb_skip:t('Файл исключён из очереди USB','File removed from USB queue'),
   fleet_usb_first:t('Порядок копирования USB изменён','USB copy order changed'),
   fleet_usb_copy:t('Копирование на USB запущено','USB copy started'),
   fleet_link_access:t('Изменён доступ к публичной ссылке','Public link access changed'),
   fleet_service_apply:t('Изменены порты и сервисы','Ports and services changed'),fleet_change_failed:t('Изменение не подтверждено','Change not confirmed'),
   self:t('Подключение роутера','Router connection'),peer:t('Доступность устройства','Peer availability'),key_soon:t('Скоро истекает ключ','Key expires soon'),key_expired:t('Ключ истёк','Key expired'),
   rss_growth:t('Устойчивый рост памяти процесса','Sustained process memory growth'),
   snapshot:t('Связь с клиентом','Client status'),route:t('Основной маршрут','Primary route'),dns:'DNS',magic:'MagicDNS',derp:'DERP',mtu:'MTU',
   fleet_control_apply:t('Применены настройки','Settings applied'),fleet_control_confirm:t('Настройки подтверждены','Settings confirmed'),fleet_control_rollback:t('Возврат настроек','Settings rollback'),
   fleet_control_failed:t('Ошибка управления','Management error'),fleet_restart_panel:t('Перезапуск панели','Panel restart'),fleet_restart_client:t('Перезапуск клиента','Client restart'),
   fleet_restart_failed:t('Ошибка перезапуска','Restart failed'),fleet_restore:t('Восстановление настроек','Settings restore'),backup_created:t('Создана копия','Backup created')
  };
 function leaveExtra(state){
  const scope=state?.extra;
  if(!scope)return;
  state.extra=null;
  scope.abort.abort();
  if(typeof scope.module==='function')scope.module();
  else scope.module?.dispose?.();
  if(settingsEditors.get('fleet')===scope.module)settingsEditors.delete('fleet');
 }
 function startExtra(state){
  const scope={abort:new AbortController(),alive:()=>alive(state)&&state.extra===scope};
  state.extra=scope;
  return scope;
 }
 function trackExtra(scope,module){
  scope.module=module;
  if(typeof module?.changed==='function')settingsEditors.set('fleet',module);
 }
 async function callExtra(state,scope,r,kind,params,signal){
  const check=()=>{if(!scope.alive())throw new DOMException('Aborted','AbortError')};
  check();
  const result=await api('/api/fleet-extra',{source:r.id,realm:state.s.realm,kind,params},signal?AbortSignal.any([scope.abort.signal,signal]):scope.abort.signal);
  check();
  return result;
 }
 // The comparison is read-only. Active HTTPS checks are separate and only
 // run on the routers explicitly selected for this submission.
 async function controlCenter(state){
  const {body,s}=state,scope=startExtra(state),all=peerList(s);
  if(session.role!=='owner')return;
  const remote=s.peers.filter(r=>r.role==='admin'&&r.status==='ready');
  const current=state.center||'sync';
  const options={sync:t('Эталон настроек','Settings baseline'),alerts:t('Оповещения','Alerts'),links:t('Публичные ссылки','Public links'),packages:'Entware'};
  const names={ok:t('Совпадает','Matches'),applied:t('Обновлено','Updated'),trial:t('Идёт проверка','Trial pending'),offline:t('Нет ответа или прав','Offline or no permission'),drift:t('Есть отличия','Drift detected'),review:t('Проверьте пробное изменение','Check pending change'),blocked:t('Применение отклонено','Change refused')};
  const title=x=>label(all.find(r=>r.id===x)||{id:x});
  body.innerHTML='<div class="hub-menu">'+Object.entries(options).map(([id,n])=>'<button data-hub="'+id+'" aria-pressed="'+(current===id)+'">'+E(n)+'</button>').join('')+'</div><div class="hub-content" aria-live="polite"></div>';
  const main=$('.hub-content',body);
  const drawNext=id=>{leaveExtra(state);state.center=id;void controlCenter(state)};
  let changed=false,working=false;
  trackExtra(scope,{changed:()=>changed||working});
  for(const btn of $$('[data-hub]',body))btn.onclick=()=>{if(!working&&discard())drawNext(btn.dataset.hub)};
  const hub=(action,params={})=>api('/api/fleet-hub',{realm:s.realm,action,...params},AbortSignal.any([scope.abort.signal,AbortSignal.timeout(210000)]));
  const pkg=(r,params)=>api('/api/fleet-extra',{source:r.id,realm:s.realm,kind:'packages',params},AbortSignal.any([scope.abort.signal,AbortSignal.timeout(105000)]));
  const when=stamp=>stamp?new Date(stamp*1000).toLocaleString():'—';
  const text=t('Загрузка…','Loading…');
  const error=t('Не удалось проверить результат. Обновите данные.','Could not verify the result. Refresh the data.');
  try{
   main.textContent=text;
   if(current==='links'){
    const list=all.filter(r=>r===s.self||r.status==='ready'&&r.extras?.publish&&r.extras?.files);
    main.innerHTML='<h2>'+options.links+'</h2>'+note(t('Выберите «Управление», чтобы изменить параметры ссылки, запросить файлы или создать копию на VPS. Для каждого действия нужны отдельные права.','Choose Manage for link settings, file requests or VPS copies. Each action needs its own permission.'));
    for(const node of list){
     if(!scope.alive())return;
     const item=document.createElement('section');
     const button=node===s.self?'<a href="?tab=public#files" target="_blank" rel="noopener">'+t('Открыть','Open')+'</a>':'<button data-fleet-open="'+E(node.id)+'" data-fleet-quick="files">'+t('Управление','Manage')+'</button>';
     item.innerHTML='<div class="section-heading"><h3>'+E(label(node))+'</h3>'+button+'</div><div data-links>'+text+'</div>';
     main.append(item);
     const area=$('[data-links]',item);
     try{
      const answer=await callExtra(state,scope,node,'files',{action:'links'});
      if(node.extras?.requests||node===s.self&&answer.revision){
       const uploads=await callExtra(state,scope,node,'file-requests',{action:'links'});
       if(uploads.revision!==answer.revision)throw Error();
       answer.links.push(...(uploads.links||[]));
      }
      if(!scope.alive())return;
      const h=[t('Файл','File'),t('Доступ','Access'),t('Передач','Transfers'),t('Срок','Expires')];
      area.innerHTML=answer.links.length?table(h,answer.links.map(r=>'<tr>'+cell(h[0],(r.uploadMiB?t('Запрос · ','Request · '):'')+E(r.name)+'<small>'+E(r.domain)+'</small>')+cell(h[1],!r.active||!r.available||r.exhausted?t('Недоступно','Unavailable'):r.protected?t('С паролем','Password'):t('По ссылке','By link'))+cell(h[2],E(r.downloads)+' / '+(r.limit?E(r.limit):'∞'))+cell(h[3],E(when(r.expires)))+'</tr>'),'hub'):note(t('Нет публикаций','No publications'));
     }catch{area.textContent=error}
    }
    return;
   }
   if(current==='packages'){
    const nodes=[s.self,...remote.filter(r=>r.extras?.packages)];
    main.innerHTML='<h2>Entware</h2>'+note(t('Доступны обновления отдельных утилит. Сетевые службы и системные пакеты показаны для справки. Для удалённого управления выдайте отдельное разрешение Entware.','Updates for selected utilities only. System and network packages are read-only. Remote control requires a separate Entware grant.'))+
     '<div class="hub-menu"><select data-package-node aria-label="'+t('Роутер','Router')+'">'+nodes.map((r,i)=>'<option value="'+i+'">'+E(label(r))+'</option>').join('')+'</select><button data-load>'+t('Показать обновления','Check local index')+'</button><button data-feed>'+t('Обновить индекс','Refresh index')+'</button></div><div data-packages></div>';
    const area=$('[data-packages]',main),pick=$('select',main);
    pick.onchange=()=>area.replaceChildren();
    async function run(params){
     if(working||!scope.alive())return;
     working=true;pick.disabled=true;area.textContent=text;
     const node=nodes[Number(pick.value)];
     try{
      const result=await pkg(node,params);
      if(!scope.alive())return;
      if(params.action==='upgrade'){
       area.textContent=result.upgraded===params.name?t('Установлено','Installed')+' · '+result.upgraded+' '+result.version:error;return;
      }
      const h=[t('Пакет','Package'),t('Установлено','Installed'),t('Доступно','Available'),''];
      const rows=result.packages;
      area.innerHTML=rows.length?table(h,rows.map((r,i)=>'<tr>'+cell(h[0],E(r.name))+cell(h[1],E(r.old))+cell(h[2],E(r.next))+cell('',r.allowed?'<button data-upgrade="'+i+'">'+refreshText+'</button>':'—')+'</tr>'),'hub'):note(t('По локальному индексу обновлений нет.','No upgrades in the local index.'));
      for(const b of $$('[data-upgrade]',area))b.onclick=()=>{
       const r=rows[Number(b.dataset.upgrade)];
       if(window.confirm(label(node)+' · '+r.name+' '+r.old+' → '+r.next+'\n'+t('Установить обновление и необходимые зависимости? Автоматического отката пакетов нет.','Upgrade with required dependencies? Packages cannot roll back automatically.')))void run({action:'upgrade',name:r.name,revision:r.revision,confirm:true});
      };
     }catch{area.textContent=error}finally{pick.disabled=false;working=false}
    }
    $('[data-load]',main).onclick=()=>run({action:'list'});
    $('[data-feed]',main).onclick=()=>{if(window.confirm(t('Загрузить индекс Entware на выбранном роутере?','Refresh the Entware index on the selected router?')))void run({action:'refresh',confirm:true})};
    return;
   }
   const {hub:v,revision,settings}=await hub('view');
   if(!scope.alive())return;
   const c=v.config,fields=c.fields||[],targets=c.targets||[];
   if(current==='alerts'){
    const h=[t('Когда','When'),t('Роутер','Router'),t('Событие','Event')];
    const rows=v.history||[];
    main.innerHTML='<h2>'+options.alerts+'</h2>'+note(t('Последние 1024 события за 30 дней. Запись включается в разделе «Эталон настроек».','Last 1,024 events in 30 days. Enable recording in Settings baseline.'))+
     (rows.length?table(h,rows.map(r=>'<tr>'+cell(h[0],E(when(r.at)))+cell(h[1],E(title(r.source)))+cell(h[2],E((r.recovered?'✓ ':'')+(Object.hasOwn(eventNames,r.kind)?eventNames[r.kind]:names[r.kind.replace(/^sync_/,'')]||r.kind)))+'</tr>'),'hub'):note(t('Пока нет записей.','No saved events.')));
    return;
   }
   const fieldsUI={accept_dns:'DNS',accept_routes:t('Приём маршрутов','Accept routes'),snat:'SNAT',stateful:t('Фильтрация соединений','Stateful filtering')};
   const box=(key,id,title,on)=>'<label class="check-row"><input type="checkbox" data-sync="'+key+'" value="'+E(id)+'" '+(on?'checked':'')+'><span>'+E(title)+'</span></label>';
   const ids=[...new Set([...remote.map(r=>r.id),...targets])];
   main.innerHTML='<h2>'+options.sync+' · '+E(label(s.self))+'</h2>'+note(t('Каждые 15 минут сравниваем выбранные параметры с этим роутером. По умолчанию изменения только отображаются.','Compare selected settings to this router every 15 minutes. Monitoring only by default.'))+
    '<form><div class="hub-grid"><fieldset><legend>'+t('Параметры','Settings')+'</legend>'+Object.keys(fieldsUI).map(k=>box('fields',k,fieldsUI[k]+' · '+flagText(settings[k]),fields.includes(k))).join('')+'</fieldset><fieldset><legend>'+t('Получатели','Targets')+'</legend>'+
    (ids.map(id=>box('targets',id,title(id)+' · '+(names[v.state?.[id]]||'—'),targets.includes(id))).join('')||note(t('Нужны права администратора другого роутера.','Remote administrator access required.')))+'</fieldset></div>'+
    box('archive','1',t('Хранить историю оповещений на Entware','Store alert history on Entware'),c.archive)+box('auto','1',t('Автоматически исправлять расхождения на получателях','Automatically correct drift on targets'),c.auto)+
    '<p class="muted small">'+t('Последняя проверка','Last check')+' · '+E(when(v.updated))+'</p><div class="actions"><button type="submit" class="primary">'+t('Сохранить','Save')+'</button><button type="button" data-compare>'+t('Сверить без изменений','Compare only')+'</button></div></form>';
   const form=$('form',main),compare=$('[data-compare]',main);
   form.onchange=()=>{changed=true;compare.disabled=true};
   const chosen=key=>$$('[data-sync="'+key+'"]:checked',form).map(el=>el.value);
   async function send(action,params){
    if(working)return;
    working=true;
    try{await hub(action,{...params,revision});if(scope.alive()){changed=false;drawNext('sync')}}
    catch{if(scope.alive())toast(error,true)}finally{working=false}
   }
   compare.onclick=()=>send('check',{});
   form.onsubmit=e=>{
    e.preventDefault();
    const params={fields:chosen('fields'),targets:chosen('targets'),auto:!!chosen('auto').length,archive:!!chosen('archive').length,confirm:true};
    if(params.targets.length>16||params.auto&&(!params.targets.length||!params.fields.length)||!params.fields.length&&!params.archive&&params.targets.length){toast(t('Проверьте параметры и получателей (до 16).','Check settings and targets (up to 16).'),true);return}
    const message=params.auto?t('На этих роутерах выбранные настройки будут заменяться автоматически. После двух успешных проверок связи изменения сохранятся. Это может повлиять на клиентов LAN.','Selected settings will be overwritten automatically on these routers. Changes will be kept after two connectivity checks. LAN clients may be affected.'):t('Сохранить режим наблюдения?','Save monitoring settings?');
    if(window.confirm(message+'\n'+params.targets.map(title).join(', ')+'\n'+params.fields.map(k=>fieldsUI[k]).join(', ')+(c.archive&&!params.archive?'\n'+t('История оповещений будет удалена.','Alert history will be deleted.') :'')))void send('save',params);
   };
  }catch{if(scope.alive())main.textContent=error}
 }
 function networkReview(state){
  const scope=startExtra(state),{body,s}=state;
  const nodes=peerList(s).filter(r=>r===s.self||canRead(r)&&r.online&&r.role==='admin');
  const sites=nodes.filter(r=>s.ready&&(r===s.self||r.extras?.probe));
  const names=[t('Роутер','Router'),'DNS',t('Маршруты','Routes'),'SNAT',t('Фильтрация','Stateful'),t('Рекомендации','Recommendations')];
  const pending=t('Проверяю…','Checking…'),unknown=t('Нет данных','Unavailable');
  const btn=t('Проверить сайт','Check website');
  body.innerHTML='<h2>'+t('Сравнение с этим роутером','Compare with this router')+'</h2>'+
   '<p class="muted">'+t('Выделены отличия. Разные настройки допустимы.','Differences are highlighted. Different settings can be intentional.')+'</p>'+
   '<div data-review-matrix aria-live="polite">'+pending+'</div><div class="keyline"></div>'+
   '<h2>'+t('Путь до сайта','Website path')+'</h2>'+
   '<p class="muted">'+t('HTTPS-запрос от самого роутера, без перехода по ссылкам. Путь клиентов LAN может отличаться. На удалённом узле нужны роль управления и право «Проверка сайтов».','HTTPS from the router itself, without redirects. LAN clients may take another path. A remote router needs admin and Website checks permission.')+'</p>'+
   '<form data-review-site><div class="fleet-journal-filter"><label>'+t('Домен','Domain')+'<input name="host" required maxlength="253" placeholder="example.org" autocomplete="off"></label>'+
   '<label>'+t('Ожидаемый интерфейс (необязательно)','Expected interface (optional)')+'<input name="expected" maxlength="32" placeholder="eth0" autocomplete="off"></label></div>'+
   sites.map((r,i)=>'<label class="check-row"><input type="checkbox" data-probe-node="'+i+'" '+(r===s.self?'checked':'')+'><span>'+E(label(r))+'</span></label>').join('')+
   '<div class="form-actions"><button type="submit" class="primary">'+btn+'</button></div></form>'+
   '<div data-site-results role="status"></div>';
  const form=$('[data-review-site]',body),result=$('[data-site-results]',body);
  decorateFields(form);
  const submit=$('button',form), boxes=$$('[data-probe-node]',form);
  let busy=false;
  const reset=()=>{submit.disabled=busy||!boxes.some(x=>x.checked)};
  form.onchange=reset;reset();
  async function collect(list,task){
   const queue=list.slice(),out=new Map();
   async function worker(){
    while(scope.alive()&&queue.length){
     const r=queue.shift();
     try{out.set(r,await task(r))}catch{out.set(r,null)}
    }
   }
   await Promise.all([worker(),worker()]);
   return out;
  }
  async function compare(){
   const out=await collect(nodes,async r=>{
    const v=await api('/api/fleet-control',{source:r.id,realm:s.realm},scope.abort.signal);
    if(v?.source!==r.id||v.pending!==null||!prefs.every(k=>typeof v.network?.settings?.[k]==='boolean'))return null;
    return v.network.settings;
   });
   if(!scope.alive())return;
   const self=out.get(s.self);
   $('[data-review-matrix]',body).innerHTML=table(names,nodes.map(r=>{
    const v=out.get(r),h=r.report||{},hints=[];
    if(!v)hints.push(t('Проверьте доступ и незавершённые изменения','Check access and pending changes'));
    if(h.alerts>0)hints.push(t('Проверьте журнал','Check journal')+' · '+h.alerts);
    if(h.memory_total>0&&h.memory_available>=0&&h.memory_available/h.memory_total<0.1)hints.push(t('Свободно менее 10% памяти. Проверьте службы.','Under 10% free memory. Review services.'));
    const history=Array.isArray(h.performance?.slots)?h.performance.slots.slice(-3):[];
    const tries=history.reduce((a,x)=>a+(Number.isInteger(x?.attempts)?x.attempts:0),0);
    const answers=history.reduce((a,x)=>a+(Number.isInteger(x?.answers)?x.answers:0),0);
    if(tries>=3&&answers<tries*0.9)hints.push(t('Есть потери до контрольного узла. Сверьте задержку и тип связи.','Probe loss. Review latency and connection type.'));
    if(history.at(-1)?.metrics?.CPU>=9000)hints.push(t('Высокая загрузка ЦП. Проверьте фоновые задачи.','High CPU usage. Review background jobs.'));
    if(h.thermal?.milli_c>=85000)hints.push(t('Проверьте охлаждение','Check cooling'));
    if(v&&self&&v.accept_routes!==self.accept_routes)hints.push(t('Сверьте приём подсетей','Review subnet acceptance'));
    return '<tr>'+cell(names[0],E(label(r)))+prefs.map((k,i)=>{
     const text=v?v[k]?t('Да','Yes'):t('Нет','No'):'—';
     return cell(names[i+1],self&&v&&self[k]!==v[k]?'<strong class="fleet-warning" data-different="'+k+'">'+text+'</strong>':text)
    }).join('')+cell(names[5],E(hints.join(' · ')||'—'))+'</tr>';
   }),'review');
  }
  if(s.ready)void compare();else $('[data-review-matrix]',body).textContent=unknown;
  form.onsubmit=async e=>{
   e.preventDefault();
   const selected=sites.filter((r,i)=>boxes[i].checked);
   if(busy||!scope.alive()||!selected.length)return;
   const host=form.elements.host.value.trim().toLowerCase(),expected=form.elements.expected.value.trim();
   if(!/^[a-z0-9.-]+$/.test(host)||!host.includes('.')||!/^[a-zA-Z0-9._:-]*$/.test(expected)){
    result.textContent=t('Проверьте домен и интерфейс. Укажите домен без https:// и пути.','Check domain and interface. Enter only the domain, without https:// or a path.');return
   }
   busy=true;reset();
   $$('input',form).forEach(b=>b.disabled=true);
   result.textContent=pending;
   try{
    const out=await collect(selected,r=>callExtra(state,scope,r,'probe',{action:'head',host}));
    if(!scope.alive())return;
    const heads=[names[0],t('Адрес','Address'),t('Маршрут / источник','Route / source'),t('Задержка, мс','Time, ms'),t('Результат','Result')];
    const reason={restricted:t('Адрес недоступен для этой проверки','Address excluded'),dns:t('Проверьте DNS','Check DNS'),tcp:t('Проверьте маршрут и порт 443','Check routing and port 443'),tls:t('Проверьте сертификат и часы','Check certificate and clock'),http:t('Сайт не ответил','No HTTP response')};
    result.innerHTML='<h3>'+E(host)+'</h3>'+table(heads,selected.map(r=>{
     const v=out.get(r)||{},steps=[['DNS','dns_ms'],['TCP','tcp_ms'],['TLS','tls_ms'],['HTTP','reply_ms']];
     const times=steps.filter(([,k])=>Number.isSafeInteger(v[k])).map(([n,k])=>n+' '+v[k]).join(' · ');
     const mismatch=v.source_dev&&(expected||v.route)&&(expected||v.route)!==v.source_dev;
     let verdict=v.stage==='done'&&Number.isInteger(v.status)?'HTTP '+v.status:Object.hasOwn(reason,v.stage)?reason[v.stage]:unknown;
     if(mismatch)verdict+=' · '+t('Интерфейс источника отличается. Сверьте политику.','Source interface differs. Review policy.');
     else if(expected&&!v.source_dev)verdict+=' · '+t('Выход не подтверждён','Egress unconfirmed');
     if(v.attempts===2)verdict+=' · '+t('Повтор после ','Retried after ')+String(v.first_stage||'').toUpperCase();
     if(v.provider)verdict+=' · '+v.provider;
     if(v.primary)verdict+=' · '+v.primary+' · '+v.prefix;
     if(v.certificate_error)verdict+=' · '+t('Ошибка сертификата','Certificate error');
     const values=[label(r),v.ip||'—',(v.route||'—')+' / '+(v.source_dev||'—'),times||'—',verdict];
     return '<tr>'+values.map((v,i)=>cell(heads[i],E(String(v)))).join('')+'</tr>';
    }),'review');
   }finally{if(scope.alive()){busy=false;$$('input',form).forEach(b=>b.disabled=false);reset()}}
  };
 }
 function wakeable(r,c){
  return c?.online===false&&typeof c.wake==='string'&&/^[a-f0-9]{64}$/.test(c.wake)&&allowsWake(r.role);
 }
 function bindWake(state,button,r,c){
  const {s}=state,local=r.id===s.self.id;
  const live=()=>button.isConnected&&alive(state)&&state.s===s&&wakeable(r,c);
  button.onclick=()=>{
   if(!live()||state.busy||preparingPlan||pendingPlan)return;
   const editor={snapshot:()=>live()?[s.realm,r.id,c.wake].join('/') :''};
   void plan(local?'wake':'fleet-wake',local?{target:c.wake}:{realm:s.realm,source:r.id,target:c.wake},undefined,editor);
  };
 }
 // Keep the DOM bounded on large installations. The current page and
 // its handlers belong only to this snapshot, never to the fleet summary.
 function pages(root,items,renderPage){
  const step=50;
  function show(start){
   if(!items.length){root.innerHTML=note(t('Нет записей по выбранным условиям','No matching entries'));return}
   const page=items.slice(start,start+step);
   root.innerHTML='<div class="fleet-pages"><span>'+E(start+1)+'–'+E(start+page.length)+' / '+E(items.length)+'</span>'+
    (items.length>step?'<button type="button" data-prev '+(start?'':'disabled')+'>'+t('Назад','Previous')+'</button>'+
     '<button type="button" data-next '+(start+page.length<items.length?'':'disabled')+'>'+t('Далее','Next')+'</button>':'')+'</div><div data-page-items></div>';
   renderPage($('[data-page-items]',root),page);
   for(const b of $$('[data-prev],[data-next]',root))b.onclick=()=>{
    if(b.isConnected&&!b.disabled){
     const next=b.hasAttribute('data-next');
     show(start+(next?step:-step));
     ($(next?'[data-next]:enabled':'[data-prev]:enabled',root)||$('button:enabled',root))?.focus();
    }
   };
  }
  show(0);
 }
 function inventoryRows(state,root,items){
  const h=[t('Клиент','Client'),t('Роутер','Router'),t('Адрес','Address'),t('Состояние','Status'),''];
  root.innerHTML=table(h,items.map(({router:r,client:c},i)=>
   '<tr><td>'+dot(c.online)+'<div>'+E(c.name||c.ip||c.mac)+'<small>'+E(c.segment)+'</small></div></td>'+
   cell(h[1],'<button type="button" class="text-link" data-fleet-open="'+E(r.id)+'">'+E(label(r))+'</button><small>'+E(r.ip)+'</small>')+
   cell(h[2],E(c.ip||'—')+'<small>'+E(c.mac)+'</small>')+
   cell(h[3],c.online?t('В сети','Online'):t('Не в сети','Offline'))+
   '<td>'+(wakeable(r,c)?'<button type="button" data-fleet-wake="'+i+'">'+t('Разбудить по сети','Wake on LAN')+'</button>':'')+'</td></tr>'),'clients');
  for(const b of $$('[data-fleet-wake]',root)){
   const {router,client}=items[Number(b.dataset.fleetWake)];
   bindWake(state,b,router,client);
  }
 }
 function publicationRows(state,scope,root,items){
  const h=[t('Маршруты','Routes'),t('Роутер','Router'),t('Публикация','Publication'),t('Управление','Manage')];
  root.innerHTML=table(h,items.map(({router:r,item,routes,pending,locked},i)=>{
   const text=item?E(item.name)+(item.policy?'<small>'+E(item.policy)+'</small>':''):
    t('Локальные подсети','Local subnets')+(routes.length?'<small>'+E(routes.slice(0,3).join(', '))+(routes.length>3?' +'+(routes.length-3):'')+'</small>':'');
   const status=pending?t('Пробное изменение','Trial in progress'):locked?t('Требуется проверка','Check locally'):
    (item?item.enabled:routes.length)?t('Включено','Enabled'):t('Выключено','Disabled');
   const change=r===state.s.self?'<a href="'+(item?'#publish':'#routes')+'">'+t('Открыть','Open')+'</a>':
    pending||!locked?'<button type="button" data-publication-edit="'+i+'">'+(pending?t('Проверить','Check'):t('Изменить','Edit'))+'</button>':panelLink(r);
   return '<tr><td>'+text+'</td>'+cell(h[1],E(label(r))+'<small>'+E(r.ip)+'</small>')+cell(h[2],status)+'<td>'+change+'</td></tr>';
  }),'review');
  for(const b of $$('[data-publication-edit]',root))b.onclick=()=>{
   if(!scope.alive()||!b.isConnected||state.busy||preparingPlan||pendingPlan)return;
   const {router:r,item}=items[Number(b.dataset.publicationEdit)];
   if(!canRead(r)||r.role!=='admin'||r===state.s.self)return;
   // Read a fresh revision before editing. A removed list must not fall
   // back to whichever list now occupies the same position.
   leaveExtra(state);
   state.selected=r.id;state.view='control';
   state.body.innerHTML=backLink(state)+'<div data-publication-control></div>';
   void control(state,r,$('[data-publication-control]',state.body),item?'list':'routes','',item?.id||'');
  };
 }
 // This is a containment map, not a guess about peer-to-peer paths.
 // Keep every client under its reported router, even for overlapping LANs.
 async function networkMap(state){
  const {s,body}=state,scope=startExtra(state),routers=peerList(s);
  const records=routers.map((node,i)=>({node,i,local:node===s.self,clients:[],ready:false}));
  const queue=records.filter(x=>x.local||s.ready&&x.node.online&&canRead(x.node));
  const selected=new Set();
  const valid=()=>scope.alive()&&!state.busy&&!preparingPlan&&!pendingPlan;
  const read=(path,node)=>api(path,{realm:s.realm,source:node.id},AbortSignal.any([scope.abort.signal,AbortSignal.timeout(30000)]));
  body.innerHTML='<div class="section-heading"><h2>'+aggregateTitles.map+'</h2><span role="status" data-map-progress></span></div>'+
   note(t('Выберите роутеры для сравнения и синхронизации. Клиенты сгруппированы по локальной сети каждого роутера. Линии показывают принадлежность, а путь трафика может отличаться.','Select routers to compare and synchronize. Clients are grouped under their own LAN. Lines indicate membership, not traffic paths.'))+
   (s.truncated?note(t('Показана часть роутеров','Showing a subset of routers')+' · '+s.peers.length+' / '+s.choices.length,true):'')+
   '<div class="fleet-map-tools"><label>'+t('Поиск по сети','Search network')+'<input type="search" data-map-query maxlength="160" placeholder="'+t('Роутер, имя, IP, MAC, сегмент','Router, name, IP, MAC, segment')+'"></label>'+
   '<button type="button" disabled data-map-show="compare">'+t('Сравнить','Compare')+'</button>'+
   '<button type="button" disabled data-map-sync>'+t('Синхронизировать','Synchronize')+'</button>'+
   '<button type="button" disabled data-map-show="history">'+controlTopics.history+'</button></div>'+
   '<p class="muted" data-map-choice role="status"></p><div data-map-result></div>'+
   '<div class="fleet-map-network"><strong>Tailscale</strong></div><div class="fleet-map-grid">'+
    records.map(x=>'<section class="fleet-map-node" data-map-router="'+x.i+'"></section>').join('')+'</div>';
  const cards=$$('[data-map-router]',body),query=$('[data-map-query]',body),output=$('[data-map-result]',body);
  const progress=$('[data-map-progress]',body),compare=$('[data-map-show=compare]',body),sync=$('[data-map-sync]',body);
  const open=(x,topic,focus={})=>{
   if(!valid()||!x.control)return;
   leaveExtra(state);
   state.selected=x.node.id;state.view='control';
   body.innerHTML=backLink(state)+'<div data-map-control></div>';
   void control(state,x.node,$('[data-map-control]',body),topic,'','',focus);
  };
  const chosen=()=>records.filter(x=>selected.has(x));
  const update=()=>{
   const list=chosen();
   sync.disabled=list.length<2||!s.ready||list.some(x=>!x.control||x.control.pending||!x.node.online);
   compare.disabled=list.length<2||typeof panelPerformance==='undefined';
   $('[data-map-choice]',body).textContent=t('Выбрано','Selected')+' · '+list.length+
    (list.length>=2&&sync.disabled?' · '+t('Для синхронизации нужны доступ администратора на всех выбранных роутерах и отсутствие пробных изменений.','Synchronization requires administrator access and no pending trials on all selected routers.'):'');
  };
  const action=(key,title)=>'<button type="button" class="text-link" data-map-action="'+key+'">'+E(title)+'</button>';
  const includes=(q,...values)=>values.join(' ').toLowerCase().includes(q);
  function drawClients(x){
   const card=cards[x.i],root=$('[data-map-clients]',card),q=query.value.toLowerCase().trim();
   const all=!q||includes(q,label(x.node),x.node.ip);
   const rows=all?x.clients:x.clients.filter(c=>includes(q,c.name,c.ip,c.mac,c.segment));
   card.hidden=!all&&!rows.length&&!selected.has(x);
   if(!root)return;
   const count=x.expanded||q?rows.length:8,shown=rows.slice(0,count);
   const devices=x.control?.network?.devices||[];
   root.innerHTML=shown.map((c,i)=>{
    const id=c.ip+' '+String(c.mac||'').toLowerCase();
    const device=devices.find(d=>d.id===id);
    const title=c.online?t('В сети','Online'):t('Не в сети','Offline');
    return '<details><summary>'+dot(c.online)+E(c.name||c.ip||c.mac)+'<small>'+E(c.ip||'—')+' · '+title+'</small></summary>'+
     '<div>'+E(c.mac||'—')+'<br>'+E(c.segment||'—')+'</div>'+
     (device?'<button type="button" class="text-link" data-map-client="'+i+'">'+controlTopics.device+'</button>':'')+
     (wakeable(x.node,c)?'<button type="button" class="text-link" data-map-wake="'+i+'">'+t('Разбудить по сети','Wake on LAN')+'</button>':'')+'</details>';
   }).join('')+(rows.length>8&&!q?'<button type="button" class="text-link" data-map-more>'+(x.expanded?t('Свернуть','Collapse'):t('Все клиенты','All clients')+' · '+rows.length)+'</button>':'');
   for(const button of $$('[data-map-client]',root)){
    const c=shown[Number(button.dataset.mapClient)];
    button.onclick=()=>open(x,'device',{device:c.ip+' '+c.mac.toLowerCase()});
   }
   for(const button of $$('[data-map-wake]',root))bindWake(state,button,x.node,shown[Number(button.dataset.mapWake)]);
   const more=$('[data-map-more]',root);
   if(more)more.onclick=()=>{x.expanded=!x.expanded;drawClients(x);$('[data-map-more]',root)?.focus()};
  }
  function drawRouter(x){
   const r=x.node,card=cards[x.i],view=x.control,auth=x.local||r.role==='admin';
   const status=x.local?t('Этот роутер','This router'):statusText(r),up=x.ready&&r.online;
   const title=x.ready?'<button class="text-link" type="button" data-fleet-open="'+E(r.id)+'">'+E(label(r))+'</button>':'<strong>'+E(label(r))+'</strong>';
   card.innerHTML='<header>'+dot(up)+'<div>'+title+'<small>'+E(r.ip)+' · '+E(status)+'</small></div></header>'+
    (x.loading?note(waiting):!x.ready?note(t('Клиенты недоступны','Clients unavailable')):
     '<label class="fleet-map-select"><input type="checkbox" data-map-select="'+x.i+'" '+(r.online?'':'disabled')+'><span>'+t('Выбрать','Select')+' · '+E(label(r))+'</span></label>'+
     (view?'<div class="fleet-map-links">'+(view.pending?action('settings',t('Проверить изменения','Check changes')):
      action('settings',adminTitle)+action('copy',controlTopics.copy)+
      (view.network.access?action('devices',controlTopics.devices)+action('policy',controlTopics.policy):'')+
      (view.network.access&&view.history?action('group',controlTopics.group):''))+
      (view.history?action('history',controlTopics.history):'')+'</div>':auth?note(t('Настройки недоступны','Settings unavailable')):'')+
     (x.failed?note(t('Не удалось получить клиентов LAN','Could not read LAN clients'),true):
     '<strong class="fleet-map-count">LAN · '+x.clients.filter(c=>c.online).length+' / '+x.clients.length+' '+t('в сети','online')+'</strong>'+
     (x.total>x.clients.length?note(t('Всего клиентов','Total clients')+' · '+x.total):'')+'<div data-map-clients></div>'));
   const box=$('[data-map-select]',card);
   if(box)box.onchange=()=>{
    if(box.checked)selected.add(x);else selected.delete(x);
    output.replaceChildren();update();drawClients(x);
   };
   for(const b of $$('[data-map-action]',card))b.onclick=()=>open(x,b.dataset.mapAction);
   drawClients(x);
  }
  for(const x of records){x.loading=queue.includes(x);drawRouter(x)}
  query.oninput=()=>records.forEach(drawClients);
  function results(mode){
   if(!valid())return;
   const chosenRows=chosen();
   output.innerHTML='<button type="button" class="text-link" data-map-close>'+t('Закрыть','Close')+'</button><div data-map-panel></div>';
   const panel=$('[data-map-panel]',output),close=$('[data-map-close]',output);
   close.onclick=()=>{output.replaceChildren();$('[data-map-show='+mode+']',body)?.focus()};
   if(mode==='compare'){
    if(compare.disabled)return;
    panelPerformance.fleet(panel,chosenRows.map(x=>({
     name:label(x.node),status:statusText(x.node),ready:x.ready,performance:x.report?.performance
    })));
   }else{
    const list=chosenRows.length?chosenRows:records;
    const items=list.flatMap(x=>(x.control?.history?.items||[]).map(item=>({x,item}))).sort((a,b)=>b.item.at-a.item.at);
    const skipped=list.filter(x=>!x.control?.history||x.control.history.unavailable);
    panel.innerHTML='<h3>'+controlTopics.history+'</h3>'+note(t('Подтверждённые операции этой панели. Для возврата откройте нужную запись и проверьте новый план.','Confirmed operations from this panel. Open an entry to review a new reversal plan.'))+
     (skipped.length?note(t('История недоступна','History unavailable')+' · '+skipped.map(x=>label(x.node)).join(', ')):'')+'<div data-map-events></div>';
    pages($('[data-map-events]',panel),items,(root,rows)=>{
     root.innerHTML='<ul class="fleet-events">'+rows.map(({x,item},i)=>'<li><b>'+E(label(x.node))+'</b>'+changeSummary(item)+'<button type="button" data-map-history="'+i+'">'+t('Открыть','Open')+'</button></li>').join('')+'</ul>';
     for(const btn of $$('[data-map-history]',root))btn.onclick=()=>{
      const {x,item}=rows[Number(btn.dataset.mapHistory)];open(x,'history',{history:item.id});
     };
    });
   }
   close.focus();
  }
  for(const btn of $$('[data-map-show]',body))btn.onclick=()=>results(btn.dataset.mapShow);
  sync.onclick=()=>{
   if(!valid()||sync.disabled)return;
   state.batchSelection=chosen().map(x=>x.node.id);
   state.tab='batch';draw(state);
  };
  decorateFields(body);update();
  const total=queue.length;
  let done=0;
  const report=()=>{progress.textContent=t('Проверено','Checked')+' · '+done+' / '+total};
  report();
  async function collect(){
   while(scope.alive()&&queue.length){
    const x=queue.shift(),r=x.node;
    try{
     const v=await read('/api/fleet-read',r);
     if(!scope.alive())return;
     if(v?.id!==r.id||v.ip!==r.ip||!canRead(v)||v.role!==r.role||!v.report)continue;
     x.ready=true;x.report=v.report;
     const {clients=[],client_count:count,clients_error:failed}=v.report;
     x.failed=failed||!Array.isArray(clients)||!Number.isInteger(count)||clients.length!==Math.min(count,256);
     if(!x.failed){
      x.total=count;
      x.clients=clients.slice().sort((a,b)=>Number(b.online)-Number(a.online));
     }
     if(x.local||r.role==='admin'){
      const control=checkView(await read('/api/fleet-control',r),r.id);
      if(control.pending!==undefined)x.control=control;
     }
    }catch{/* Keep unavailable routers visible and isolate failures. */}
    finally{
     if(scope.alive()){x.loading=false;done++;report();drawRouter(x)}
    }
   }
  }
  await Promise.all(Array.from({length:Math.min(3,queue.length)},collect));
  if(scope.alive()){
   scope.done=Date.now();
   $('[data-map-show=history]',body).disabled=false;
   update();
  }
 }
 async function aggregate(state,publish){
  const scope=startExtra(state),{body,s}=state;
  const all=peerList(s);
  const eligible=all.filter(r=>r===s.self||s.ready&&r.online&&canRead(r)&&(!publish||r.role==='admin'));
  const filter=state.aggregateFilter??={id:'',type:'all',query:''};
  // A refresh of a filtered view only needs one LAN inventory. Keep
  // the filter even if that router goes offline or revokes the grant.
  const only=filter.id;
  const selected=eligible.filter(r=>!only||r.id===only);
  const queue=selected.slice(),reports=new Map(),partial=[];
  body.innerHTML=note(publish?t('Проверяю публикации…','Checking publications…'):t('Получаю клиентов локальных сетей…','Reading LAN clients…'));
  async function collect(){
   while(scope.alive()&&queue.length){
    const r=queue.shift(),params={realm:s.realm,source:r.id};
    try{
     const result=await api(publish?'/api/fleet-control':'/api/fleet-read',params,AbortSignal.any([scope.abort.signal,AbortSignal.timeout(30000)]));
     if(!scope.alive())return;
     if(publish){
      const {network:n,pending}=checkView(result,r.id);
      if(!Array.isArray(n.routes)||!Array.isArray(n.lists)||n.lists.some(v=>!v?.id)||pending===undefined)continue;
      const base={router:r,pending:!!pending};
      const lists=n.lists.map(item=>({...base,item,locked:!item.available}));
      reports.set(r,[{...base,routes:n.routes,locked:n.routes_locked},...lists]);
      if(lists.length>=128)partial.push(label(r));
     }else{
      if(result?.id!==r.id||result.ip!==r.ip||!canRead(result)||result.role!==r.role||!result.report||result.report.clients_error)continue;
      const {clients=[],client_count:count}=result.report;
      if(!Array.isArray(clients)||!Number.isInteger(count)||clients.length!==Math.min(count,256))continue;
      reports.set(r,clients.map(client=>({router:r,client})));
      if(count>clients.length)partial.push(label(r)+' · '+clients.length+' / '+count);
     }
    }catch{/* An unreachable router cannot block the other reports. */}
   }
  }
  await Promise.all(Array.from({length:Math.min(3,queue.length)},collect));
  if(!scope.alive())return;
  const rows=selected.flatMap(r=>reports.get(r)||[]);
  const missing=selected.filter(r=>!reports.has(r));
  const unavailable=all.filter(r=>!eligible.includes(r));
  const modes=publish?{all:t('Все публикации','All publications'),lan:t('Локальные подсети','Local subnets'),lists:t('Списки маршрутов','Route lists'),enabled:t('Включённые списки','Enabled lists'),disabled:t('Выключенные списки','Disabled lists')}:
   {all:t('Все клиенты','All clients'),online:t('В сети','Online'),offline:t('Не в сети','Offline'),wake:t('Можно разбудить','Wake available')};
  const choices=[option('',t('Все роутеры','All routers')),...eligible.map(r=>option(r.id,label(r)+' · '+r.ip,r.id===filter.id))];
  if(only&&!selected.length)choices.push(option(only,t('Роутер недоступен','Router unavailable'),true));
  const prompt=publish?t('Список, подсеть или политика','List, subnet or policy'):t('Имя, IP, MAC или сегмент','Name, IP, MAC or segment');
  body.innerHTML='<h2>'+(publish?t('Публикация маршрутов','Route publication'):t('Клиенты локальных сетей','LAN clients'))+' <span class="pill">'+rows.length+'</span></h2>'+
   '<div class="fleet-journal-filter">'+chooser('aggregate-router',t('Роутер','Router'),choices)+
   chooser('aggregate-mode',t('Показать','Show'),Object.entries(modes).map(([id,name])=>option(id,name,id===filter.type)))+
   '<label>'+t('Поиск','Search')+'<input data-aggregate-search type="search" maxlength="160" placeholder="'+E(prompt)+'" value="'+E(filter.query)+'"></label></div>'+
   (missing.length?note(t('Нет данных. Обновите список. ','No data. Refresh the list. ')+missing.map(label).join(', '),true):'')+
   (partial.length?note((publish?t('Показано до 128 списков на роутер. ','Showing up to 128 lists per router. '):t('Показана часть клиентов. ','Some clients were omitted. '))+partial.join(', ')):'')+
   (unavailable.length?note((publish?t('Нужны подключение и право администратора. ','Online routers with administrator access only. '):t('Нет связи или права просмотра. ','Offline or view permission missing. '))+unavailable.map(label).join(', ')):'')+
   '<div data-aggregate-rows aria-live="polite"></div>';
  const source=$('[name=aggregate-router]',body),mode=$('[name=aggregate-mode]',body),search=$('[data-aggregate-search]',body);
  function show(){
   if(!scope.alive())return;
   filter.id=source.value;filter.type=mode.value;filter.query=search.value;
   if(only&&only!==filter.id){
    leaveExtra(state);
    void aggregate(state,publish);
    return;
   }
   const q=filter.query.toLowerCase().trim();
   const items=rows.filter(({router:r,item,client:c,routes})=>{
    if(filter.id&&filter.id!==r.id)return false;
    switch(filter.type){
     case 'lan':if(item)return false;break;
     case 'lists':if(!item)return false;break;
     case 'enabled':case 'disabled':if(item?.enabled!==(filter.type==='enabled'))return false;break;
     case 'wake':if(!wakeable(r,c))return false;break;
     case 'online':case 'offline':if(c.online!==(filter.type==='online'))return false;break;
    }
    return !q||[r.name,r.ip,c?.name,c?.mac,c?.ip,c?.segment,item?.name,item?.policy,routes?.join(' ')].join(' ').toLowerCase().includes(q);
   });
   pages($('[data-aggregate-rows]',body),items,(root,page)=>publish?publicationRows(state,scope,root,page):inventoryRows(state,root,page));
  }
  source.onchange=mode.onchange=search.oninput=show;
  show();decorateFields(body);scope.done=Date.now();
 }
 async function journal(state){
  const scope=startExtra(state),{body,s}=state;
  const routers=peerList(s),eligible=routers.filter(r=>r===s.self||s.ready&&r.online&&canRead(r)&&r.role==='admin'&&r.extras);
  const filter=state.journalFilter??={id:'',type:'all',period:'all',query:''};
  if(!eligible.some(r=>r.id===filter.id))filter.id='';
  // After the next refresh fetch only the selected journal. Never keep
  // another router's entries around to serve a later filter change.
  const only=filter.id;
  const queue=eligible.filter(r=>!only||r.id===only);
  const seen=new Set(),rows=[];
  body.innerHTML=note(t('Собираю события с роутеров…','Collecting router events…'));
  async function collect(){
   while(scope.alive()&&queue.length){
    const router=queue.shift();
    try{
     const result=await callExtra(state,scope,router,'journal',{action:'recent'});
     if(!['alerts','events','logs'].every(k=>Array.isArray(result?.[k])))continue;
     seen.add(router.id);
     const active=new Set();
     for(const kind of ['alerts','events','logs']){
      for(const row of result[kind].slice(0,100)){
       const code=kind==='logs'?row?.event:row?.kind;
       if(typeof code!=='string'||!Object.hasOwn(eventNames,code)||!Number.isSafeInteger(row.at)||row.at<1||row.at>253402300799)continue;
       const subject=typeof row.subject==='string'?row.subject.slice(0,128):'';
       const key=JSON.stringify([code,subject,row.at]);
       if(kind==='alerts')active.add(key);
       if(kind==='events'&&active.has(key)&&row.state!=='recovered')continue;
       rows.push({router,kind,at:row.at,name:eventNames[code],subject,resolved:row.state==='recovered'});
      }
     }
    }catch{/* Other routers can still report independently. */}
   }
  }
  await Promise.all(Array.from({length:Math.min(3,queue.length)},collect));
  if(!scope.alive())return;
  rows.sort((a,b)=>b.at-a.at);
  const missing=routers.filter(r=>(!only||r.id===only)&&!seen.has(r.id));
  const types={all:t('Все события','All entries'),alerts:t('Активные предупреждения','Active alerts'),events:t('События сети','Network events'),logs:t('Управление','Management')};
  const periods={all:t('Все доступные записи','All available entries'),day:t('Последние сутки','Last 24 hours'),week:t('Последняя неделя','Last 7 days')};
  const option=(id,name,on)=>`<option value="${E(id)}"${on?' selected':''}>${E(name)}</option>`;
  body.innerHTML=`<h2>${t('Журнал роутеров','Router journal')}</h2>
   <div class="fleet-journal-filter">
   <label>${t('Роутер','Router')}<select data-journal-router>${option('',t('Все роутеры','All routers'),!filter.id)}${eligible.map(r=>option(r.id,r.name||r.ip,r.id===filter.id)).join('')}</select></label>
   <label>${t('События','Entries')}<select data-journal-type>${Object.entries(types).map(([id,name])=>option(id,name,id===filter.type)).join('')}</select></label>
   <label>${t('Период','Period')}<select data-journal-period>${Object.entries(periods).map(([id,name])=>option(id,name,id===filter.period)).join('')}</select></label>
   <label>${t('Поиск','Search')}<input type="search" data-journal-query maxlength="160" value="${E(filter.query)}" placeholder="${t('Событие, устройство или роутер','Event, device or router')}"></label>
   </div><div data-journal-rows aria-live="polite"></div>`+
   (missing.length?note(t('Нет данных. Проверьте подключение, версию панели и право администратора. ','No data. Check connection, version and administrator access. ')+missing.map(r=>r.name||r.ip).join(', '),true):'');
  const source=$('[data-journal-router]',body),type=$('[data-journal-type]',body);
  const search=$('[data-journal-query]',body),period=$('[data-journal-period]',body);
  const columns=[t('Время','Time'),t('Роутер','Router'),t('Событие','Event'),t('Состояние','Status')];
  function renderRows(){
   if(!scope.alive())return;
   filter.id=source.value;filter.type=type.value;filter.query=search.value;filter.period=period.value;
   if(only&&only!==filter.id){
    leaveExtra(state);
    void journal(state);
    return;
   }
   const since=filter.period==='all'?0:Math.floor(Date.now()/1000)-86400*(filter.period==='week'?7:1);
   const q=filter.query.toLowerCase().trim();
   const items=rows.filter(v=>v.at>=since&&(!filter.id||v.router.id===filter.id)&&(filter.type==='all'||filter.type===v.kind)&&
    (!q||[v.router.name,v.router.ip,v.name,v.subject].join(' ').toLowerCase().includes(q)));
   pages($('[data-journal-rows]',body),items,(root,page)=>{
    root.innerHTML=table(columns,page.map(v=>{
     const status=v.kind==='logs'?types.logs:v.resolved?t('Восстановлено','Resolved'):v.kind==='alerts'?t('Активно','Active'):t('Сбой','Issue');
     return '<tr>'+cell(columns[0],E(date(v.at)))+cell(columns[1],E(v.router.name||v.router.ip))+
      cell(columns[2],E(v.name)+(v.subject?'<small>'+E(v.subject)+'</small>':''))+
      cell(columns[3],v.kind==='alerts'?'<span class="fleet-warning">'+status+'</span>':status)+'</tr>';
    }),'journal');
   });
  }
  source.onchange=type.onchange=period.onchange=search.oninput=renderRows;
  renderRows();decorateFields(body);scope.done=Date.now();
 }
 function diagnostics(section,m){
  const names=eventNames;
  const n=m.monitor,number=(v,unit)=>Number.isFinite(v)?v.toLocaleString(panelLocale,{maximumFractionDigits:1})+unit:'—';
  const speed=v=>Number.isFinite(v)?bytes(v)+t('/с','/s'):'—';
  const stats=[['MTU',m.mtu||'—'],[t('Замечания Tailscale','Tailscale health issues'),m.health_count]];
  if(n)stats.push([t('В сети','Online'),n.online+' / '+n.total],[t('Приём / передача','Download / upload'),speed(n.rx)+' / '+speed(n.tx)],
   [t('Задержка','Latency'),number(n.latency,t(' мс',' ms'))],[t('Потери','Loss'),number(n.loss,'%')]);
  const list=(heading,items)=>'<h3>'+heading+'</h3>'+(items?.length?'<ul class="fleet-events">'+items.map(row=>{
   const name=names[row.event||row.kind];
   return '<li><time>'+date(row.at)+'</time><span>'+E(name)+(row.subject?' · '+E(row.subject):'')+'</span>'+
    (row.event?'':'<span class="'+(row.state==='recovered'?'':'fleet-warning')+'">'+
     (row.state==='recovered'?t('Восстановлено','Resolved'):t('Сбой','Issue'))+(row.duration>0?' · '+durationText(row.duration):'')+'</span>')+'</li>';
  }).join('')+'</ul>':note(t('Записей нет','No entries')));
  section.innerHTML=note(n?t('Последний замер','Last sample')+' · '+date(n.at):t('Замеров пока нет','No samples yet'))+
   '<dl class="fleet-stats">'+stats.map(([k,v])=>'<div><dt>'+k+'</dt><dd>'+E(v)+'</dd></div>').join('')+'</dl>'+
   list(t('Активные предупреждения','Active alerts'),m.alerts)+list(t('События сети','Network events'),m.events)+
   list(t('Журнал управления','Management log'),m.logs);
 }
 function backups(section,m,run){
  const rows=m.backups||[];
  section.innerHTML='<button data-backup type="button">'+t('Создать резервную копию','Create backup')+'</button>'+
   note(t('Копии остаются на удалённом роутере. Из совместимой копии можно восстановить приём DNS и маршрутов, SNAT и фильтрацию соединений.','Backups remain on the remote router. Compatible backups can restore DNS and route acceptance, SNAT and stateful filtering.'))+
   (rows.length?chooser('backup',t('Копия настроек','Settings backup'),[option('',t('Выберите копию','Select a backup')),...rows.map(row=>option(row.id,date(row.created_at)+' · '+row.id.slice(0,8)))])+
   '<button type="button" data-restore disabled>'+t('Проверить восстановление','Review restore')+'</button>':note(t('Совместимых копий нет','No compatible backups')));
  $('[data-backup]',section).onclick=()=>run('backup',{},()=>({}));
  if(rows.length){
   const el=$('[name=backup]',section),restore=$('[data-restore]',section),params=()=>({backup:el.value});
   el.onchange=()=>{restore.disabled=!el.value};
   restore.onclick=()=>run('restore',params(),params);
  }
 }
 function pendingTrial(c,content,info,target,pending,active,refresh){
  const actionable=pending.owner&&/^[a-f0-9]{32}$/.test(pending.id);
  const deadline=Date.now()+Math.max(0,Number(pending.seconds)||0)*1000;
  const notice=pending.failed?t('Автоматический возврат не подтверждён. Проверьте состояние на роутере.','Automatic rollback is unconfirmed. Check the router locally.'):
   !pending.owner?t('Другой роутер проверяет свои изменения.','Another router is testing its changes.'):
   t('Проверьте связь и доступ к сети. Сохраните изменения до окончания отсчёта, иначе роутер вернёт прежние настройки.','Check connectivity and network access. Keep the changes before the timer expires or the router will restore its previous settings.');
  const heading=pending.action==='restore'?t('Восстановление настроек','Settings restore'):controlTopics[pending.action]||t('Изменение настроек','Settings change');
  content.innerHTML='<div class="fleet-trial" tabindex="-1"><h3>'+E(heading)+'</h3>'+note(notice,true)+
   (!pending.failed?'<p>'+t('До возврата настроек','Time to rollback')+' · <strong role="timer" data-trial-time></strong></p>':'')+
   (actionable?'<div class="form-actions">'+(!pending.failed?'<button type="button" class="primary" data-decision="confirm">'+t('Сохранить изменения','Keep changes')+'</button>':'')+
   '<button type="button" data-decision="undo">'+t('Вернуть прежние настройки','Undo changes')+'</button></div>':'')+'</div>';
  const buttons=$$('[data-decision]',content),clock=$('[data-trial-time]',content);
  const disable=()=>{for(const btn of buttons)btn.disabled=true};
  if(clock){
   const update=()=>{
    if(!active()){clearInterval(c.clock);return}
    const left=Math.max(0,Math.ceil((deadline-Date.now())/1000));
    clock.textContent=Math.floor(left/60)+':'+String(left%60).padStart(2,'0');
    if(left===0){
     clearInterval(c.clock);disable();
     if(!c.busy)info.textContent=t('Срок подтверждения истёк. Обновите данные для проверки возврата.','The confirmation period expired. Refresh to check rollback.');
    }
   };
   c.clock=setInterval(update,1000);update();
  }
  for(const button of buttons)button.onclick=async()=>{
   if(!active()||c.busy||button.disabled||(!pending.failed&&Date.now()>=deadline))return;
   c.busy=true;disable();info.textContent=waiting;
   const decision=button.dataset.decision;
   try{
    const reply=await api('/api/fleet-decision',{...target,id:pending.id,decision},AbortSignal.timeout(90000));
    if(!active())return;
    if(reply?.ok!==true)throw Error(t('Результат пока неизвестен.','Outcome unknown.'));
    refresh(decision==='confirm'?t('Изменения сохранены.','Changes saved.'):t('Прежние настройки восстановлены.','Previous settings restored.'));
   }catch(e){if(active())info.textContent=e.message+' '+retryRead}
  };
  if(actionable&&!$('dialog[open]'))$('.fleet-trial',content).focus();
 }
 const weekdays=[t('Пн','Mon'),t('Вт','Tue'),t('Ср','Wed'),t('Чт','Thu'),t('Пт','Fri'),t('Сб','Sat'),t('Вс','Sun')];
 // The schedule stays in UTC. Convert only its nearest occurrence so
 // changes in the browser's time zone or seasonal offset are respected.
 function nextLocal(days,time){
  if(!days.length||!/^([01]\d|2[0-3]):[0-5]\d$/.test(time))return '';
  const now=Date.now(),next=new Date(now);
  const [hour,minute]=time.split(':').map(Number);
  next.setUTCHours(hour,minute,0,0);
  for(let i=0;i<=7;i++,next.setUTCDate(next.getUTCDate()+1)){
   if(next.getTime()<=now||!days.includes(next.getUTCDay()||7))continue;
   return t('Ближайший запуск по времени браузера','Next run in browser time')+' · '+
    next.toLocaleString(panelLocale,{weekday:'short',day:'numeric',month:'short',hour:'2-digit',minute:'2-digit',timeZoneName:'short'});
  }
  return '';
 }
 const product=kind=>kind==='panel'?t('Панель TailscaleKeen','TailscaleKeen panel'):t('Клиент Tailscale','Tailscale client');
 const updateStatuses={
  queued:t('В очереди','Queued'),running:t('Обновление','Updating'),done:t('Готово','Completed'),
  current:t('Уже актуально','Up to date'),failed:t('Ошибка','Failed'),rolled_back:t('Предыдущая версия восстановлена','Rolled back'),
  denied:t('Нет доступа','Access denied'),offline:t('Не в сети','Offline'),skipped:t('Пропущено','Skipped'),interrupted:t('Прервано','Interrupted'),
  busy:t('Роутер занят','Router busy')
 };
 function statusBadge(status){
  const theme=['done','current'].includes(status)?'good':['failed','denied','interrupted'].includes(status)?'bad':'warn';
  return `<span class="status-badge ${theme}">${E(Object.hasOwn(updateStatuses,status)?updateStatuses[status]:'—')}</span>`;
 }
 function updateLog(state,queue){
  const root=$('[data-fleet-history]',state.body);
  const names=new Map(peerList(state.s).map(row=>[row.id,label(row)]));
  const expanded=new Map($$('details',root).map(d=>[d.dataset.run,d.open]));
  const badge=(item,i)=>i===0&&queue.busy&&item.status==='running'&&queue.waiting_id===item.id&&Number.isInteger(queue.retry_after)&&queue.retry_after>0?
   `<span class="status-badge warn" data-fleet-wait>${t('Ожидание','Waiting')} · ${queue.retry_after} ${t('с','s')}</span>`:statusBadge(item.status);
  const rows=queue.history.map((run,i)=>{
   const when=new Date(run.started*1000).toLocaleString(panelLocale,{dateStyle:'short',timeStyle:'short'});
   const trigger=run.scheduled?t('По расписанию','Scheduled'):t('Вручную','Manual');
   const open=expanded.get(String(run.started))??i===0;
   return `<details data-run="${E(run.started)}" ${open?'open':''}><summary>${statusBadge(run.status)} ${E(product(run.kind))} ${E(run.version)} · ${E(when)} · ${trigger}</summary>
    <ul>${run.items.map(item=>`<li><span>${E(names.get(item.id)||item.id)}</span>${badge(item,i)}</li>`).join('')}</ul></details>`;
  });
  root.innerHTML=`<h3>${t('Журнал обновлений','Update history')}</h3>${rows.join('')||`<p class="muted">${t('Обновлений ещё не было.','No updates yet.')}</p>`}`;
  if(queue.busy)$('form',state.body).before(root);
 }
 const versionOK=v=>typeof v==='string'&&/^\d{1,4}\.\d{1,4}\.\d{1,4}$/.test(v);
 function older(installed,latest){
  const a=installed.split('.').map(Number),b=latest.split('.').map(Number);
  for(let i=0;i<3;i++)if(a[i]!==b[i])return a[i]<b[i];
  return false;
 }
 function targetReason(s,r,kind){
  if(!s.ready||r.missing)return t('Нет связи','Disconnected');
  if(r!==s.self&&s.self.port!==8092)return t('Для связи нужен порт 8092','Requires port 8092');
  if(!r.online||r.status==='offline'||r.status==='unavailable')return statusText(r);
  if(r.status==='legacy'||versionOK(r.version)&&older(r.version,'1.36.0'))return t('Нужна панель 1.36.0 или новее','Panel 1.36.0 or newer required');
  if(!canRead(r)||r!==s.self&&!allowsUpdates(r.role))return t('Нет права на обновление','Update permission required');
  if(r.updates!==true)return t('Обновление недоступно','Updates unavailable');
  if(kind==='client'&&r.official!==true)return t('Нужен официальный клиент','Official client required');
  return '';
 }
 function updateEditor(state,scope){
  const {body,s}=state,queue=scope.queue,rule=queue.schedule;
  const active=()=>alive(state)&&scope===state.updates;
  const peerByID=new Map(peerList(s).map(r=>[r.id,r]));
  const retained=queue.paused&&rule.ids?.length>0,hasPlan=rule.enabled||retained;
  const existing=hasPlan?rule.ids.map(id=>label(peerByID.get(id)||{id})):[];
  const scheduleInfo=hasPlan?`<div class="fleet-schedule">
   <div><strong>${product(rule.kind)} · ${E(rule.time)} UTC · ${E(rule.days.map(d=>weekdays[d-1]).join(', '))}</strong>
    <div>${E(existing.join(', '))}</div><small class="muted" data-fleet-next></small></div>
   ${retained?`<button type="button" data-fleet-resume>${t('Возобновить','Resume')}</button>`:''}
   <button type="button" data-fleet-edit>${t('Изменить','Edit')}</button>
   <button type="button" data-fleet-stop>${retained?t('Удалить расписание','Delete schedule'):t('Отключить расписание','Disable schedule')}</button></div>`:'';
  body.innerHTML=`<div class="section-heading"><h2>${t('Обновление роутеров','Router updates')}</h2><a href="#system">${t('Клиент и панель','Client and panel')}</a></div>
   <p class="muted">${t('Роутеры обновляются по очереди с проверкой связи. При ошибке очередь остановится. Текущий роутер обновится последним, после перезапуска может потребоваться вход.','Routers update one at a time with connectivity checks. A failure stops the queue. This router updates last and may require signing in again after it restarts.')}</p>
   ${queue.paused?`<p class="note warn">${retained?t('Расписание на паузе после сбоя. Проверьте журнал перед возобновлением. Прерванное задание не повторится.','Schedule paused after a failure. Check the history before resuming. The interrupted run will not be retried.'):t('Расписание отключено после сбоя. Проверьте журнал и задайте расписание заново.','Scheduling was disabled after a failure. Review the history and set up scheduling again.')}</p>`:''}
   ${scheduleInfo}
   <p class="note" data-fleet-progress role="status" hidden>${t('Идёт обновление. Ход установки виден в журнале.','Update in progress. See the history for progress.')}</p>
   <p class="note warn" data-fleet-stale role="status" hidden>${t('Расписание изменилось. Обновите данные перед продолжением.','The schedule changed. Refresh before proceeding.')}</p>
   <form id="fleet-updates">
    <div class="fleet-update-fields">
     <label>${t('Что обновить','Component')}<select data-fleet-kind><option value="panel">${product('panel')}</option><option value="client">${product('client')}</option></select></label>
     <label>${t('Когда','When')}<select data-fleet-mode><option value="run">${t('Сейчас','Now')}</option><option value="schedule">${t('По расписанию','On a schedule')}</option></select></label>
     <button type="button" data-fleet-check>${t('Проверить обновления','Check for updates')}</button>
    </div>
    <p data-fleet-latest role="status"></p>
    <div class="fleet-clock" hidden>
     <label>${t('Время (UTC)','Time (UTC)')}<input type="time" data-fleet-time required></label>
     <fieldset><legend>${t('Дни недели','Days of the week')}</legend>
     ${weekdays.map((name,i)=>`<label><input type="checkbox" value="${i+1}" data-fleet-day>${name}</label>`).join('')}</fieldset>
    </div>
    <p data-fleet-local hidden></p>
    <p class="muted" data-fleet-automatic hidden>${t('В указанное время роутер проверит стабильную версию и установит доступное обновление без повторного подтверждения. Дни и время указаны в UTC.','At the selected time the router will check for a stable release and install any available update without another confirmation. All days and times are in UTC.')}</p>
    <div class="section-heading"><h3>${t('Выберите роутеры','Select routers')} <span class="pill" data-fleet-total></span></h3>
     <button type="button" class="text-link" data-fleet-all></button></div>
    <div data-fleet-targets></div>
    <p data-fleet-update-access class="muted">${t('Для удалённого обновления на нужном роутере откройте «Мои роутеры → Доступ к роутеру» и разрешите обновление для','To update another router, open My routers → Router access on it and grant update permission to')} <strong>${E(label(s.self))}</strong> (${E(s.self.ip)}).</p>
    <div class="form-actions"><button type="submit" class="primary"></button><span role="status" data-fleet-hint></span></div>
   </form>
   <section data-fleet-history></section>`;
  const form=$('#fleet-updates',body),mode=$('[data-fleet-mode]',form),kind=$('[data-fleet-kind]',form);
  const time=$('[data-fleet-time]',form),days=$$('[data-fleet-day]',form),check=$('[data-fleet-check]',form);
  const latest=$('[data-fleet-latest]',form),selectAll=$('[data-fleet-all]',form),submit=$('[type=submit]',form);
  const stopping=$('[data-fleet-stop]',body),editing=$('[data-fleet-edit]',body),resuming=$('[data-fleet-resume]',body);
  const scheduled=()=>mode.value==='schedule';
  const at=()=>days.filter(x=>x.checked).map(x=>Number(x.value));
  const buttons=()=>$$('[data-fleet-target]',form);
  const selected=()=>buttons().filter(x=>x.checked).map(x=>x.value);
  const params=()=>scheduled()?{realm:s.realm,revision:queue.revision,schedule:{enabled:true,kind:kind.value,time:time.value,days:at(),ids:selected()}}:{realm:s.realm,kind:kind.value,version:scope.version,ids:selected()};
  const snapshot=()=>active()&&form.isConnected&&!scope.queue.busy&&queue.revision===scope.queue.revision?JSON.stringify(params()):'';
  let baseline='',sending=false;
  const saved=value=>{
   if(!active())return;
   baseline=value;
   returnToUpdates={account:session,realm:state.realm,network:state.network};
  };
  const editor={snapshot,saved,changed:()=>active()&&form.isConnected&&(scheduled()||selected().length>0)&&JSON.stringify(params())!==baseline};
  settingsEditors.set('fleet',editor);
  const refresh=()=>{
   const onTimer=scheduled(),stale=queue.revision!==scope.queue.revision,busy=scope.queue.busy;
   const rows=buttons(),eligible=rows.filter(x=>!x.hasAttribute('data-blocked')),ids=selected();
   const all=eligible.length&&eligible.every(x=>x.checked);
   const blocked=rows.some(x=>x.checked&&x.hasAttribute('data-blocked'));
   const lock=busy||stale||sending||!!scope.check;
   $('[data-fleet-stale]',body).hidden=!stale;
   $('[data-fleet-progress]',body).hidden=!busy;
   if(rule.enabled)$('[data-fleet-next]',body).textContent=nextLocal(rule.days,rule.time);
   const local=$('[data-fleet-local]',form);
   local.textContent=onTimer?nextLocal(at(),time.value):'';
   local.hidden=!local.textContent;
   if(stopping)stopping.disabled=stale||sending||busy;
   if(resuming)resuming.disabled=lock||editor.changed();
   if(editing)editing.disabled=lock;
   for(const el of [kind,mode,check])el.disabled=lock;
   for(const el of [time,...days])el.disabled=lock||!onTimer;
   for(const row of rows)row.disabled=lock||row.hasAttribute('data-blocked')&&!row.checked;
   selectAll.disabled=lock||!eligible.length;
   selectAll.textContent=all?t('Снять выбор','Clear selection'):t('Выбрать доступные','Select available');
   $('[data-fleet-total]',form).textContent=String(ids.length);
   submit.textContent=onTimer?t('Проверить расписание','Review schedule'):t('Проверить и обновить','Review and update');
   const warning=ids.length>32?t('Выберите не более 32 роутеров.','Choose up to 32 routers.'):
    !s.ready?t('Проверьте соединение Tailscale и разрешение входящих подключений.','Check Tailscale connectivity and allow incoming connections.'):
    blocked?t('Снимите отметки с недоступных роутеров.','Deselect unavailable routers.'):
    onTimer&&!at().length?t('Выберите дни недели.','Choose days of the week.'):
    !onTimer&&!scope.version?t('Сначала проверьте обновления.','Check for updates first.'):
    !onTimer&&!eligible.length&&rows.some(x=>x.hasAttribute('data-current'))?t('Установлена актуальная версия.','Already up to date.'):'';
   $('[data-fleet-hint]',form).textContent=warning;
   submit.disabled=lock||!s.ready||!!warning||!ids.length||onTimer&&(!time.value||!editor.changed());
  };
  function targets(checked){
   const onTimer=scheduled();
   const all=[...s.peers,...(s.self.updates===true?[s.self]:[])];
   const missing=checked.filter(id=>!all.some(r=>r.id===id)).map(id=>({id,missing:true}));
   const headers=[t('Роутер','Router'),t('Установлено','Installed'),thermalLabel,t('Состояние','Status'),''];
   const visible=[],hidden=[];
   let needsAccess=false;
   for(const r of [...all,...missing]){
    const version=kind.value==='client'?r.report?.client_version:r.version;
    const reason=targetReason(s,r,kind.value)||(!versionOK(version)?t('Версия неизвестна','Unknown version'):'');
    const current=!reason&&scope.version&&!older(version,scope.version);
    const denied=!!reason||!onTimer&&current;
    const checkedHere=checked.includes(r.id)&&(!denied||onTimer);
    const status=reason||(current?updateStatuses.current:scope.version?t('Есть обновление','Update available'):t('Доступен','Available'));
    if(r!==s.self&&['ready','locked'].includes(r.status)&&!allowsUpdates(r.role))needsAccess=true;
    const group=!checkedHere&&['unavailable','offline'].includes(r.status)?hidden:visible;
    group.push(`<tr><td><label class="fleet-target"><input type="checkbox" data-fleet-target value="${E(r.id)}" ${checkedHere?'checked':''}
      ${denied?'data-blocked':''} ${current?'data-current':''}><span>${E(label(r))}<small>${r===s.self?t('Этот роутер','This router'):E(r.ip||'')}</small></span></label></td>
      ${cell(headers[1],E(version||'—'))}${cell(headers[2],E(temperature(r,r===s.self)))}${cell(headers[3],E(status))}<td>${r===s.self?'':panelLink(r)}</td></tr>`);
   }
   $('[data-fleet-targets]',form).innerHTML=(visible.length?table(headers,visible,'targets'):`<p class="muted">${t('Нет доступных роутеров','No routers available')}</p>`)+
    (hidden.length?`<details><summary>${t('Узлы без ответа и не в сети','Unreachable and offline peers')} · ${hidden.length}</summary>${table(headers,hidden,'targets')}</details>`:'');
   $('[data-fleet-update-access]',form).hidden=!needsAccess;
   refresh();
  }
  function chooseMode(){
   const enabled=scheduled(),restore=enabled&&hasPlan;
   const checked=enabled?selected():[];
   $('[data-fleet-automatic]',form).hidden=!enabled;
   $('.fleet-clock',form).hidden=!enabled;
   time.value=restore?rule.time:'02:00';
   days.forEach(x=>x.checked=restore?rule.days.includes(Number(x.value)):false);
   if(restore&&kind.value!==rule.kind){
    kind.value=rule.kind;
    scope.version='';latest.textContent='';
   }
   targets(restore?rule.ids:hasPlan?[]:checked);
   baseline=JSON.stringify(params());
   refresh();
  }
  mode.onchange=chooseMode;
  kind.onchange=()=>{
   scope.version='';latest.textContent='';
   targets(scheduled()?selected():[]);
  };
  form.onchange=refresh;
  time.oninput=refresh;
  selectAll.onclick=()=>{
   const items=buttons().filter(x=>!x.disabled);
   const all=items.every(x=>x.checked||x.hasAttribute('data-blocked'));
   for(const item of items)item.checked=!all&&!item.hasAttribute('data-blocked');
   refresh();
  };
  check.onclick=async()=>{
   if(!active()||check.disabled)return;
   const type=kind.value,request=scope.check=new AbortController();
   const timer=setTimeout(()=>request.abort(),40000);
   scope.version='';latest.textContent=t('Проверяю версию…','Checking version…');refresh();
   try{
    const reply=await api('/api/fleet-check',{realm:s.realm,kind:type},request.signal);
    if(!active()||scope.check!==request||type!==kind.value)return;
    if(reply?.realm!==s.realm||reply.kind!==type||!versionOK(reply.latest))throw Error(t('Не удалось проверить версию. Обновите данные.','Unable to check the version. Refresh the data.'));
    scope.version=reply.latest;
    latest.textContent=t('Последняя стабильная версия','Latest stable version')+' · '+scope.version;
   }catch(err){
    if(active())latest.textContent=err.message;
   }finally{
    clearTimeout(timer);
    if(active()&&scope.check===request){
     scope.check=null;
     targets(selected());
    }
   }
  };
  if(editing)editing.onclick=()=>{if(!scheduled()){mode.value='schedule';chooseMode()}time.focus()};
  for(const button of [stopping,resuming])if(button)button.onclick=()=>{
   if(!active()||button.disabled||preparingPlan||pendingPlan)return;
   const schedule=button===resuming?{...rule,enabled:true}:{enabled:false};
   const snap=()=>active()&&button.isConnected&&!button.disabled&&scope.queue.revision===queue.revision&&!scope.queue.busy?queue.revision:'';
   void plan('fleet-schedule',{realm:s.realm,revision:queue.revision,schedule},undefined,{snapshot:snap,saved:()=>saved(JSON.stringify(params()))});
  };
  form.onsubmit=async e=>{
   e.preventDefault();
   refresh();
   if(!active()||submit.disabled||pendingPlan||preparingPlan)return;
   sending=true;refresh();
   try{await plan(scheduled()?'fleet-schedule':'fleet-run',params(),undefined,editor)}
   finally{if(active()){sending=false;refresh()}}
  };
  scope.refresh=refresh;
  chooseMode();
  decorateFields(form);
 }
 async function updateStatus(state,scope,initial=false){
  const {s,body,status}=state;
  const request=scope.poll=new AbortController();
  const valid=()=>alive(state)&&scope===state.updates&&scope.poll===request;
  const timer=setTimeout(()=>request.abort(),15000);
  try{
   const queue=await api('/api/fleet-updates',undefined,request.signal);
   if(!valid())return;
   if(queue?.realm!==s.realm||!queue.revision||!queue.schedule||typeof queue.busy!=='boolean'||!Array.isArray(queue.history))
    throw Error(t('Не удалось проверить очередь обновлений. Обновите список.','Unable to verify the update queue. Refresh the list.'));
   const previous=scope.queue;
   const replaced=previous&&previous.revision!==queue.revision;
   const finished=scope.queue?.busy&&!queue.busy;
   const editing=settingsEditors.get('fleet')?.changed()||scope.check;
   scope.queue=queue;
   if(finished&&!editing){void read(state);return}
   const rebuild=initial||!scope.refresh||replaced&&!editing;
   if(rebuild)updateEditor(state,scope);
   scope.refresh();
   // The server revision covers the schedule, not queue progress. Preserve
   // keyboard focus and expanded rows on unchanged four-second polls.
   if(rebuild||previous.busy!==queue.busy||previous.waiting_id!==queue.waiting_id||
    previous.retry_after!==queue.retry_after||JSON.stringify(previous.history)!==JSON.stringify(queue.history))updateLog(state,queue);
   status.textContent='';
  }catch(e){
   if(!valid())return;
   status.textContent=e.message;
   if(initial)body.replaceChildren();
   else if(scope.refresh){scope.queue={...scope.queue,revision:''};scope.refresh()}
  }finally{
   clearTimeout(timer);
   if(valid()){scope.poll=null;scope.last=Date.now()}
  }
 }
 function updates(state){
  const scope=state.updates={version:''};
  state.body.innerHTML=`<p class="muted">${t('Загрузка…','Loading…')}</p>`;
  void updateStatus(state,scope,true);
 }
 function leaveUpdates(state){
  state?.updates?.poll?.abort();
  state?.updates?.check?.abort();
  if(state)state.updates=null;
 }
 function reset(){
  leaveExtra(current);
  leaveControl(current);
  leaveUpdates(current);
  current?.pending?.abort();
  current?.body.replaceChildren();
  current=null;
  settingsEditors.delete('fleet');
 }
 const alive=state=>current===state&&state.root.isConnected&&state.account===session&&session.authenticated&&data&&networkIdentity(data)===state.network&&data.list_realm===state.realm;
 function markTab(state){
  for(const b of $$('[data-fleet-tab]',state.root))b.setAttribute('aria-pressed',String(b.dataset.fleetTab===state.tab));
 }
 function draw(state){
  const {body,s,tab}=state;
  const expandedMenus=new Set($$('.fleet-quick[open]',body).map(menu=>menu.dataset.router));
  leaveExtra(state);
  leaveControl(state);
  leaveUpdates(state);
  settingsEditors.delete('fleet');
  markTab(state);
  if(!s)return;
  if(tab==='access')access(state);
  else if(tab==='updates')updates(state);
  else if(tab==='journal')void journal(state);
  else if(tab==='map')void networkMap(state);
  else if(tab==='dns')void dnsOverview(state);
  else if(Object.hasOwn(aggregateTitles,tab))void aggregate(state,tab==='publications');
  else if(tab==='performance'){
   const routers=peerList(s);
   panelPerformance.fleet(body,routers.map(r=>({
    name:label(r),ready:canRead(r),status:statusText(r),performance:canRead(r)&&(r===s.self||r.online)?r.report?.performance:null
   })),index=>quickLinks(routers[index],index===0));
  }
  else if(tab==='files'){
   const scope=startExtra(state);
   body.replaceChildren();
   trackExtra(scope,fleetFiles.all(body,{
    peers:peerList(s),ready:s.ready,owner:session.role==='owner',alive:scope.alive,
    call:(router,params,kind,signal)=>callExtra(state,scope,router,kind,params,signal)
   }));
  }
  else if(tab==='hub')void controlCenter(state);
  else if(tab==='review')networkReview(state);
  else if(tab==='batch'){
   const scope=startExtra(state);
   body.replaceChildren();
   const selectedIDs=state.batchSelection;
   state.batchSelection=null;
   trackExtra(scope,fleetBatch.mount(body,{state:s,selectedIDs,alive:scope.alive,refresh:()=>{if(scope.alive())void read(state)}}));
  }
  else body.innerHTML=overview(s,state.expanded);
  if(expandedMenus.size)for(const menu of $$('.fleet-quick',body))menu.open=expandedMenus.has(menu.dataset.router);
 }
 function cancel(state){
  leaveExtra(state);
  leaveControl(state);
  leaveUpdates(state);
  state.pending?.abort();
  state.pending=null;state.summaryPending=false;state.busy=false;state.button.disabled=false;
  state.status.textContent='';
 }
 async function read(state,id='',navigate=false){
  if(!alive(state))return;
  cancel(state);
  const {body,button,status}=state,request=new AbortController();
  const valid=()=>alive(state)&&state.pending===request;
  const previous=state.s,source=id&&previous?peerList(previous).find(p=>p.id===id):null;
  if(id&&!canRead(source)){state.selected='';draw(state);return}
  state.pending=request;state.summaryPending=!id;state.busy=true;button.disabled=true;
  const timer=setTimeout(()=>request.abort(),40000);
  const loading=t('Получаю данные…','Loading…');
  status.textContent=loading;
  if(id)body.innerHTML=backLink(state);
  try{
   if(id){
    const row=await api('/api/fleet-read',{realm:previous.realm,source:id},request.signal);
    if(!valid())return;
    if(id===previous.self.id)row.status='ready';
    if(row.id!==id||row.ip!==source.ip||!canRead(row)||!row.report)throw Error(t('Роутер недоступен или права изменились. Обновите список.','Router unavailable or access changed. Refresh the list.'));
    // Keep the summary current on return without retaining the LAN inventory.
    if(source.report)source.report.thermal=row.report.thermal;
    state.selected=id;
    details(state,row);
    if(navigate&&document.activeElement===document.body)$('[data-fleet-view][aria-pressed=true]',body)?.focus();
   }else{
    const s=await api('/api/fleet',undefined,request.signal);
    if(!valid())return;
    if(!s?.self?.id||!s.realm||!s.revision||!Array.isArray(s.peers)||!Array.isArray(s.choices)||!Array.isArray(s.access))throw Error(t('Нет данных о роутерах.','No router information.'));
    if(state.realm&&state.realm!==s.realm||data.tailscale.self?.ID&&String(data.tailscale.self.ID)!==s.self.id)throw Error(t('Сеть изменилась. Обновите страницу.','The network changed. Reload the page.'));
    s.self.status='ready';
    state.s=s;state.selected='';
    draw(state);
   }
   status.textContent='';
  }catch(e){
   if(!valid())return;
   status.textContent=e.message;
   state.selected='';state.s=null;
   body.innerHTML='';
   settingsEditors.delete('fleet');
  }finally{
   clearTimeout(timer);
   if(valid()){button.disabled=false;state.pending=null;state.summaryPending=false;state.busy=false;state.last=Date.now()}
  }
 }
 function bind(){
  reset();
  const root=$('#fleet-content');
  if(!root)return;
  const state=current={root,body:$('[data-fleet-body]',root),status:$('[data-fleet-status]',root),button:$('[data-fleet-refresh]'),tab:'routers',view:'clients',account:session,network:networkIdentity(data),realm:data.list_realm,selected:''};
  if(returnToUpdates?.account===session&&returnToUpdates.realm===state.realm&&returnToUpdates.network===state.network)state.tab='updates';
  returnToUpdates=null;
  state.button.onclick=()=>{if(discard()){if(state.tab!=='routers'){settingsEditors.delete('fleet');state.body.innerHTML=''}void read(state,state.selected)}};
  root.addEventListener('toggle',event=>{if(event.target.matches('[data-fleet-hidden]'))state.expanded=event.target.open},true);
  root.addEventListener('keydown',event=>{
   const menu=event.target.closest('.fleet-quick[open]');
   if(menu&&event.key==='Escape'){
    event.preventDefault();
    menu.open=false;
    $('summary',menu).focus();
   }
  });
  root.onclick=event=>{
   const b=event.target.closest('button');
   if(!b||!alive(state))return;
   const tab=b.dataset.fleetTab;
   if(tab||b.hasAttribute('data-fleet-back')){
    if(tab===state.tab&&!state.selected&&!state.busy||!discard())return;
    if(tab&&tab!==state.tab){state.aggregateFilter=null;state.journalFilter=null}
    // A summary polls the entire fleet. It belongs to the session and
    // network, not the originating tab. Mount editors only after it arrives.
    if(tab&&state.summaryPending){
     if(tab===state.tab)return;
     state.tab=tab;
     if(state.s&&['routers','performance'].includes(tab))draw(state);
     else{markTab(state);state.body.replaceChildren()}
     return;
    }
    if(state.s)cancel(state);
    const previous=state.selected;
    state.tab=tab||state.tab;state.selected='';
    draw(state);
    if(!tab){
     const menu=$$('.fleet-quick',state.body).find(el=>el.dataset.router===previous);
     (menu?.querySelector('summary')||$('[data-fleet-tab][aria-pressed=true]',root))?.focus();
    }
    if(!state.s&&!state.busy)void read(state);
   }
   const id=b.dataset.fleetOpen||b.dataset.fleetAdmin||b.closest('.fleet-quick')?.dataset.router;
   if(id){
    state.view=b.dataset.fleetQuick||(b.dataset.fleetAdmin?'control':'clients');
    void read(state,id,true);
   }
  };
  return read(state);
 }
 function tick(){
  const state=current;
  if(state?.control)return;
  if(state?.extra){
   if(['journal','inventory'].includes(state.tab)&&state.extra.done&&alive(state)&&!state.busy&&!pendingPlan&&!preparingPlan&&!document.hidden&&!state.root.contains(document.activeElement)&&Date.now()-state.extra.done>=60000)void read(state);
   return;
  }
  const scope=state?.updates;
  if(scope&&alive(state)&&!scope.poll&&!state.busy&&!document.hidden&&!pendingPlan&&!preparingPlan&&Date.now()-scope.last>=(scope.queue?.busy?4000:30000)){
   void updateStatus(state,scope);
   return;
  }
  if(!state||!alive(state)||state.busy||!['routers','performance'].includes(state.tab)||Date.now()-state.last<60000||document.hidden||preparingPlan||pendingPlan||$('dialog[open]')||state.root.contains(document.activeElement)||$('[data-fleet-query]',state.root)?.value)return;
  void read(state,state.selected);
 }
 return {render,bind,tick,reset};
})();
