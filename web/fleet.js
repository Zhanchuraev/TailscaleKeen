'use strict';

// Never cache remote client details across pages, accounts or networks.
const fleetPanel=(()=>{
 const t=serveText;
 let current=null,returnToUpdates=null;
 const rights={none:t('Нет доступа','No access'),view:t('Просмотр','View'),wake:t('Просмотр и пробуждение','View and wake'),
  update:t('Просмотр и обновления','View and update'),manage:t('Просмотр, пробуждение и обновления','View, wake and update')};
 const allowsWake=role=>role==='wake'||role==='manage';
 const allowsUpdates=role=>role==='update'||role==='manage';
 const tabs=(items,key,active)=>`<div role="group" class="serve-tabs" aria-label="${key==='tab'?t('Мои роутеры','My routers'):t('Сведения о роутере','Router details')}">
  ${items.map(([id,text,hint])=>`<button type="button" data-fleet-${key}="${id}" aria-pressed="${active===id}"${hint?` title="${E(hint)}"`:''}>${E(text)}</button>`).join('')}</div>`;
 const title=t('Мои роутеры','My routers');
 const refreshText=t('Обновить','Refresh');
 function render(){
  return intro(title,t('Подключённые панели TailscaleKeen и доступ к этому роутеру из сети Tailscale.','TailscaleKeen panels and access to this router from Tailscale.'),
   `<button type="button" data-fleet-refresh>${icon('refresh')} ${refreshText}</button>`)+
   `<div id="fleet-content">${tabs([['routers',t('Роутеры','Routers')],['updates',t('Обновления','Updates')],['access',t('Доступ к роутеру','Router access')]],'tab','routers')}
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
 const canRead=r=>r?.status==='ready'&&['view','wake','update','manage'].includes(r.role);
 function overview(s,expanded){
  const headers=[t('Роутер','Router'),t('Доступ','Access'),t('Панель и клиент','Panel and client'),t('Нагрузка за 1 мин','1 min load'),t('Память','Memory used'),t('Маршруты','Routes'),''];
  const unavailable=r=>['offline','unavailable'].includes(r.status);
  const hidden=s.peers.filter(unavailable);
  const rows=list=>list.map(r=>{
   const live=canRead(r),local=r===s.self,v=live?r.report:null;
   const name=live?`<button type="button" class="text-link" data-fleet-open="${E(r.id)}">${E(label(r))}</button>`:E(label(r));
   return `<tr><td>${dot(r.online&&r.status!=='unavailable')}<div>${name}<small>${E(r.ip)}</small></div></td>
    ${cell(headers[1],local?t('Этот роутер','This router'):E(statusText(r)))}
    ${cell(headers[2],`${E(r.version||'—')}${v?`<small>Tailscale ${E(v.client_version||'—')}</small>`:''}`)}
    ${cell(headers[3],load(v))}${cell(headers[4],memory(v))}${cell(headers[5],E(v?.route_count??'—'))}
    <td>${local?'':panelLink(r)}</td></tr>`;
  });
  const available=peerList(s).filter(r=>!unavailable(r));
  return `<div class="section-heading"><h2>${t('Панели в сети','Panels on this network')} <span class="pill">${available.length}</span></h2></div>
   <p class="muted">${t('Нажмите на имя роутера, чтобы посмотреть клиентов и маршруты. Ссылка «Панель» открывает отдельный вход по адресу Tailscale.','Choose a router name to view clients and routes. The Panel link opens a separate sign-in at its Tailscale address.')}</p>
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
   const wake=!c.online&&c.wake&&allowsWake(r.role);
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
  const options={client_version:t('Клиент Tailscale','Tailscale client'),accept_dns:t('Приём DNS','Accept DNS'),accept_routes:t('Приём маршрутов','Accept routes'),
   exit_advertised:t('Предлагать себя как Exit Node','Advertise as an exit node'),exit_selected:t('Выбран Exit Node','Exit node selected'),
   allow_lan:t('Доступ к LAN при использовании Exit Node','LAN access with an exit node'),shields_up:t('Блокировать входящие подключения','Block incoming connections'),no_snat:t('Отключить SNAT','Disable SNAT')};
  const cellValue=(v,k)=>typeof v?.[k]==='boolean'?(v[k]?t('Да','Yes'):t('Нет','No')):E(v?.[k]||'—');
  const same=r.id===s.self.id,diff=r.compare?.differences||[];
  const rows=Object.entries(options).map(([k,name])=>`<tr class="${diff.includes(k)?'fleet-diff':''}"><td>${name}${diff.includes(k)?`<small>${t('Различается','Different')}</small>`:''}</td>
   ${!same?`<td>${cellValue(s.self.report,k)}</td>`:''}<td>${cellValue(r.report,k)}</td></tr>`);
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
   const canGrant=s.ready&&!r.missing;
   const option=role=>`<option value="${role}" ${current===role?'selected':''}>${rights[role]}</option>`;
   return `<tr><td>${dot(r.online)}<div>${E(label(r))}<small>${E(r.ip||'')}</small></div></td>
   <td>${r.missing?t('Нет в списке устройств','Not in device list'):r.online?t('В сети','Online'):t('Не в сети','Offline')}</td>
   <td><select aria-label="${E(label(r))}" data-fleet-grant="${i}" ${!canGrant&&current==='none'?'disabled':''}>${Object.keys(rights).filter(role=>canGrant||current==='manage'||role==='none'||role===current||current!=='none'&&role==='view').map(option).join('')}</select></td></tr>`;
  });
  body.innerHTML=`<h2>${t('Доступ к роутеру','Router access')} · ${E(label(s.self))}</h2>
   <p>${t('Выбранные устройства смогут просматривать локальных клиентов, маршруты и настройки этого роутера. Право на пробуждение позволяет отправлять клиентам Wake-on-LAN.','Selected devices can view LAN clients, routes and settings on this router. Wake access allows sending Wake-on-LAN packets to clients.')}</p>
   ${!s.ready?`<p class="note warn">${t('Пока Tailscale недоступен, права можно только сократить или отозвать.','While Tailscale is unavailable, you can only reduce or revoke permissions.')}</p>`:''}
   <form id="fleet-access"><div class="section-heading"><span data-fleet-count role="status"></span>
    <input type="search" class="search" data-fleet-query placeholder="${t('Имя или IP','Name or IP')}" aria-label="${t('Поиск устройств','Find devices')}"></div>
    ${table([t('Устройство','Device'),t('Состояние','Status'),t('Права','Permissions')],rows,'grants')}
    <p data-fleet-empty hidden>${t('Ничего не найдено','No matches')}</p>
    <p class="note warn" data-fleet-grant-warning hidden>${t('Право на обновление позволит всему выбранному узлу запускать установку панели и официального клиента на этом роутере, в том числе по расписанию. Во время обновления возможен перерыв связи. Разрешайте это только доверенным роутерам.','Update permission lets the entire selected node start panel and official client updates on this router, including scheduled runs. Connectivity can be interrupted. Grant this only to trusted routers.')}</p>
    <div class="form-actions"><button type="submit" class="primary">${t('Проверить изменения','Review changes')}</button><button type="button" data-fleet-reset>${t('Сбросить изменения','Discard changes')}</button></div>
   </form>`;
  const form=$('form',body),selectors=$$('[data-fleet-grant]',form);
  const params=()=>({revision:s.revision,grants:selectors.filter(x=>x.value!=='none').map(x=>({id:peers[Number(x.dataset.fleetGrant)].id,role:x.value}))});
  const refresh=serveDraft(form,params,'fleet-access',p=>alive(state)&&form.isConnected&&s===state.s&&p.grants.length<=32&&settingsEditors.get('fleet')?.changed(),'fleet');
  function update(){
   const p=params(),count=$('[data-fleet-count]',form);
   count.textContent=t('Устройства с доступом','Devices with access')+' · '+p.grants.length+' / 32';
   count.classList.toggle('warn',p.grants.length>32);
   $('[data-fleet-grant-warning]',form).hidden=!p.grants.some(g=>allowsUpdates(g.role));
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
  const other=peerList(s).filter(canRead);
  const warnings=r.compare?.overlaps?.length||0;
  body.innerHTML=`<button type="button" class="text-link" data-fleet-back>← ${t('Все роутеры','All routers')}</button>
   <div class="fleet-select"><label>${t('Роутер','Router')}<select data-fleet-select>${other.map(p=>`<option value="${E(p.id)}" ${p.id===r.id?'selected':''}>${E(label(p))} · ${E(p.ip)}</option>`).join('')}</select></label>
   ${local?'':panelLink(r)}</div>
   <p class="muted">${local?t('Этот роутер','This router'):E(statusText(r))} · TailscaleKeen ${E(r.version)} · Tailscale ${E(v.client_version)}</p>
   <dl class="fleet-stats">${[[t('Время работы','Uptime'),durationText(v.uptime)],[t('Нагрузка за 1 мин','1 min load'),load(v)],[t('Занято памяти','Memory used'),memory(v)],[t('Маршруты','Routes'),v.route_count]].map(([k,value])=>`<div><dt>${k}</dt><dd>${E(value)}</dd></div>`).join('')}</dl>
   ${tabs([['clients',t('Клиенты','Clients')],['routes',t('Маршруты','Routes')+(warnings?' · '+warnings:''),warnings?t('Пересечений маршрутов','Route overlaps')+' · '+warnings:''],['settings',local?t('Настройки','Settings'):t('Сравнение','Compare')]],'view',state.view)}
   <div data-fleet-detail></div>`;
  decorateFields(body);
  $('[data-fleet-select]',body).onchange=e=>void read(state,e.target.value);
  const pane=$('[data-fleet-detail]',body);
  function show(view){
   state.view=view;
   for(const b of $$('[data-fleet-view]',body))b.setAttribute('aria-pressed',String(b.dataset.fleetView===view));
   pane.innerHTML=view==='clients'?clients(r,local):view==='routes'?routes(r):settings(s,r);
   filter(pane,v.clients||[]);
   for(const b of $$('[data-fleet-wake]',pane))b.onclick=()=>{
    if(!alive(state)||state.busy||preparingPlan||pendingPlan)return;
    const c=v.clients[Number(b.dataset.fleetWake)];
    if(!c?.wake||c.online||!allowsWake(r.role))return;
    const editor={snapshot:()=>b.isConnected&&alive(state)?[s.realm,r.id,c.wake].join('/') :''};
    void plan(local?'wake':'fleet-wake',local?{target:c.wake}:{realm:s.realm,source:r.id,target:c.wake},undefined,editor);
   };
  }
  for(const b of $$('[data-fleet-view]',body))b.onclick=()=>show(b.dataset.fleetView);
  show(state.view);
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
   const headers=[t('Роутер','Router'),t('Установлено','Installed'),t('Состояние','Status'),''];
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
      ${cell(headers[1],E(version||'—'))}${cell(headers[2],E(status))}<td>${r===s.self?'':panelLink(r)}</td></tr>`);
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
   const replaced=scope.queue&&scope.queue.revision!==queue.revision;
   const finished=scope.queue?.busy&&!queue.busy;
   const editing=settingsEditors.get('fleet')?.changed()||scope.check;
   scope.queue=queue;
   if(finished&&!editing){void read(state);return}
   if(initial||!scope.refresh||replaced&&!editing)updateEditor(state,scope);
   scope.refresh();
   updateLog(state,queue);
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
  leaveUpdates(current);
  current?.pending?.abort();
  current?.body.replaceChildren();
  current=null;
  settingsEditors.delete('fleet');
 }
 const alive=state=>current===state&&state.root.isConnected&&state.account===session&&session.authenticated&&data&&networkIdentity(data)===state.network&&data.list_realm===state.realm;
 function draw(state){
  const {body,root,s,tab}=state;
  leaveUpdates(state);
  settingsEditors.delete('fleet');
  for(const b of $$('[data-fleet-tab]',root))b.setAttribute('aria-pressed',String(b.dataset.fleetTab===tab));
  if(!s)return;
  if(tab==='access')access(state);
  else if(tab==='updates')updates(state);
  else body.innerHTML=overview(s,state.expanded);
 }
 function cancel(state){
  leaveUpdates(state);
  state.pending?.abort();
  state.pending=null;state.busy=false;state.button.disabled=false;
  state.status.textContent='';
 }
 async function read(state,id=''){
  if(!alive(state))return;
  cancel(state);
  const {body,button,status}=state,request=new AbortController();
  const valid=()=>alive(state)&&state.pending===request;
  const previous=state.s,source=id&&previous?peerList(previous).find(p=>p.id===id):null;
  if(id&&!canRead(source)){state.selected='';draw(state);return}
  state.pending=request;state.busy=true;button.disabled=true;
  const timer=setTimeout(()=>request.abort(),40000);
  const loading=t('Получаю данные…','Loading…');
  status.textContent=loading;
  if(id)body.innerHTML=`<button type="button" class="text-link" data-fleet-back>← ${t('Все роутеры','All routers')}</button>`;
  try{
   if(id){
    const row=await api('/api/fleet-read',{realm:previous.realm,source:id},request.signal);
    if(!valid())return;
    if(id===previous.self.id)row.status='ready';
    if(row.id!==id||row.ip!==source.ip||!canRead(row)||!row.report)throw Error(t('Роутер недоступен или права изменились. Обновите список.','Router unavailable or access changed. Refresh the list.'));
    state.selected=id;
    details(state,row);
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
   if(valid()){button.disabled=false;state.pending=null;state.busy=false;state.last=Date.now()}
  }
 }
 function bind(){
  reset();
  const root=$('#fleet-content');
  if(!root)return;
  const state=current={root,body:$('[data-fleet-body]',root),status:$('[data-fleet-status]',root),button:$('[data-fleet-refresh]'),tab:'routers',view:'clients',account:session,network:networkIdentity(data),realm:data.list_realm,selected:''};
  if(returnToUpdates?.account===session&&returnToUpdates.realm===state.realm&&returnToUpdates.network===state.network)state.tab='updates';
  returnToUpdates=null;
  const discard=()=>!settingsEditors.get('fleet')?.changed()||window.confirm(t('Сбросить несохранённые изменения?','Discard unsaved changes?'));
  state.button.onclick=()=>{if(discard()){if(state.tab!=='routers'){settingsEditors.delete('fleet');state.body.innerHTML=''}void read(state,state.selected)}};
  root.addEventListener('toggle',event=>{if(event.target.matches('[data-fleet-hidden]'))state.expanded=event.target.open},true);
  root.onclick=event=>{
   const b=event.target.closest('button');
   if(!b||!alive(state))return;
   const tab=b.dataset.fleetTab;
   if(tab||b.hasAttribute('data-fleet-back')){
    if(tab===state.tab&&!state.selected&&!state.busy||!discard())return;
    if(state.s)cancel(state);
    state.tab=tab||'routers';state.selected='';
    draw(state);
    if(!state.s&&!state.busy)void read(state);
   }
   if(b.dataset.fleetOpen){state.view='clients';void read(state,b.dataset.fleetOpen)}
  };
  return read(state);
 }
 function tick(){
  const state=current;
  const scope=state?.updates;
  if(scope&&alive(state)&&!scope.poll&&!state.busy&&!document.hidden&&!pendingPlan&&!preparingPlan&&Date.now()-scope.last>=(scope.queue?.busy?4000:30000)){
   void updateStatus(state,scope);
   return;
  }
  if(!state||!alive(state)||state.busy||state.tab!=='routers'||Date.now()-state.last<60000||document.hidden||preparingPlan||pendingPlan||$('dialog[open]')||state.root.contains(document.activeElement)||$('[data-fleet-query]',state.root)?.value)return;
  void read(state,state.selected);
 }
 return {render,bind,tick,reset};
})();
