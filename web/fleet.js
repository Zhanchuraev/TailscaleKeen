'use strict';

// Never cache remote client details across pages, accounts or networks.
const fleetPanel=(()=>{
 const t=serveText;
 let current=null;
 const tabs=(items,key,active)=>`<div role="group" class="serve-tabs" aria-label="${key==='tab'?t('Мои роутеры','My routers'):t('Сведения о роутере','Router details')}">
  ${items.map(([id,text,hint])=>`<button type="button" data-fleet-${key}="${id}" aria-pressed="${active===id}"${hint?` title="${E(hint)}"`:''}>${E(text)}</button>`).join('')}</div>`;
 const title=t('Мои роутеры','My routers');
 const refreshText=t('Обновить','Refresh');
 function render(){
  return intro(title,t('Подключённые панели TailscaleKeen и доступ к этому роутеру из сети Tailscale.','TailscaleKeen panels and access to this router from Tailscale.'),
   `<button type="button" data-fleet-refresh>${icon('refresh')} ${refreshText}</button>`)+
   `<div id="fleet-content">${tabs([['routers',t('Роутеры','Routers')],['access',t('Доступ к роутеру','Router access')]],'tab','routers')}
    <div data-fleet-status role="status"></div><div data-fleet-body></div></div>`;
 }
 const statusText=r=>({
  locked:t('Нужен доступ','Access required'),legacy:t('Нужно обновление','Update required'),
  offline:t('Не в сети','Offline'),unavailable:t('Нет ответа','No response'),
  ready:r.role==='wake'?t('Просмотр и пробуждение','View and wake'):t('Просмотр','View')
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
 const canRead=r=>r?.status==='ready'&&['view','wake'].includes(r.role);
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
   const wake=!c.online&&c.wake&&r.role==='wake';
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
  const rights={none:t('Нет доступа','No access'),view:t('Просмотр','View'),wake:t('Просмотр и пробуждение','View and wake')};
  const rows=peers.map((r,i)=>{
   const current=grants.get(r.id)||'none';
   const canGrant=s.ready&&!r.missing;
   const option=role=>`<option value="${role}" ${current===role?'selected':''}>${rights[role]}</option>`;
   return `<tr><td>${dot(r.online)}<div>${E(label(r))}<small>${E(r.ip||'')}</small></div></td>
   <td>${r.missing?t('Нет в списке устройств','Not in device list'):r.online?t('В сети','Online'):t('Не в сети','Offline')}</td>
   <td><select aria-label="${E(label(r))}" data-fleet-grant="${i}" ${!canGrant&&current==='none'?'disabled':''}>${option('none')}${canGrant||current!=='none'?option('view'):''}${canGrant||current==='wake'?option('wake'):''}</select></td></tr>`;
  });
  body.innerHTML=`<h2>${t('Доступ к роутеру','Router access')} · ${E(label(s.self))}</h2>
   <p>${t('Выбранные устройства смогут просматривать локальных клиентов, маршруты и настройки этого роутера. Право на пробуждение позволяет отправлять клиентам Wake-on-LAN.','Selected devices can view LAN clients, routes and settings on this router. Wake access allows sending Wake-on-LAN packets to clients.')}</p>
   ${!s.ready?`<p class="note warn">${t('Пока Tailscale недоступен, права можно только сократить или отозвать.','While Tailscale is unavailable, you can only reduce or revoke permissions.')}</p>`:''}
   <form id="fleet-access"><div class="section-heading"><span data-fleet-count role="status"></span>
    <input type="search" class="search" data-fleet-query placeholder="${t('Имя или IP','Name or IP')}" aria-label="${t('Поиск устройств','Find devices')}"></div>
    ${table([t('Устройство','Device'),t('Состояние','Status'),t('Права','Permissions')],rows,'grants')}
    <p data-fleet-empty hidden>${t('Ничего не найдено','No matches')}</p>
    <div class="form-actions"><button type="submit" class="primary">${t('Проверить изменения','Review changes')}</button><button type="button" data-fleet-reset>${t('Сбросить изменения','Discard changes')}</button></div>
   </form>`;
  const form=$('form',body),selectors=$$('[data-fleet-grant]',form);
  const params=()=>({revision:s.revision,grants:selectors.filter(x=>x.value!=='none').map(x=>({id:peers[Number(x.dataset.fleetGrant)].id,role:x.value}))});
  const refresh=serveDraft(form,params,'fleet-access',p=>alive(state)&&form.isConnected&&s===state.s&&p.grants.length<=32&&settingsEditors.get('fleet')?.changed(),'fleet');
  function update(){
   const p=params(),count=$('[data-fleet-count]',form);
   count.textContent=t('Устройства с доступом','Devices with access')+' · '+p.grants.length+' / 32';
   count.classList.toggle('warn',p.grants.length>32);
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
    if(!c?.wake||c.online||r.role!=='wake')return;
    const editor={snapshot:()=>b.isConnected&&alive(state)?[s.realm,r.id,c.wake].join('/') :''};
    void plan(local?'wake':'fleet-wake',local?{target:c.wake}:{realm:s.realm,source:r.id,target:c.wake},undefined,editor);
   };
  }
  for(const b of $$('[data-fleet-view]',body))b.onclick=()=>show(b.dataset.fleetView);
  show(state.view);
 }
 function reset(){
  current?.pending?.abort();
  current?.body.replaceChildren();
  current=null;
  settingsEditors.delete('fleet');
 }
 const alive=state=>current===state&&state.root.isConnected&&state.account===session&&session.authenticated&&data&&networkIdentity(data)===state.network&&data.list_realm===state.realm;
 function draw(state){
  const {body,root,s,tab}=state;
  settingsEditors.delete('fleet');
  for(const b of $$('[data-fleet-tab]',root))b.setAttribute('aria-pressed',String(b.dataset.fleetTab===tab));
  if(!s)return;
  if(tab==='access')access(state);
  else body.innerHTML=overview(s,state.expanded);
 }
 function cancel(state){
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
  const discard=()=>!settingsEditors.get('fleet')?.changed()||window.confirm(t('Сбросить несохранённые права доступа?','Discard unsaved permission changes?'));
  state.button.onclick=()=>{if(discard()){if(state.tab==='access'){settingsEditors.delete('fleet');state.body.innerHTML=''}void read(state,state.selected)}};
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
  if(!state||!alive(state)||state.busy||state.tab!=='routers'||Date.now()-state.last<60000||document.hidden||preparingPlan||pendingPlan||$('dialog[open]')||state.root.contains(document.activeElement)||$('[data-fleet-query]',state.root)?.value)return;
  void read(state,state.selected);
 }
 return {render,bind,tick,reset};
})();
