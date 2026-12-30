// Each tree has exactly one observer. Never infer a third link from two spokes.
const topologyPanel=(()=>{
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const title=p=>p?.HostName||p?.DNSName||p?.TailscaleIPs?.[0]||'—';
 const ip=p=>p?.TailscaleIPs?.[0]||'';
 const key=p=>String(p.ID);
 const size=8;
 let epoch='',samples=new Map(),request=null,selected='',offset=0,measurement='',root=null;
 const activeSources=new Set();
 let remoteRequest=null,remoteTimer,remoteRealm='',remoteData=null,remoteOffset=0;
 function reset(){
  clearTimeline();
  clearRemote();
  request?.abort();request=null;root=null;samples.clear();epoch=selected=measurement='';offset=0;
 }
 function view(){
  return `<section id="topo">
   <div class="section-heading">
    <h2>${t('Соединения роутера','Router connections')} <span class="count" id="topo-count"></span></h2>
    <a href="#fleet">${uiText('Мои роутеры')}</a>
   </div>
   <div class="topo-filters">
    <input id="topo-search" type="search" class="search" placeholder="${t('Имя или IP-адрес','Name or IP address')}" aria-label="${uiText('Поиск')}" maxlength="160">
    <select id="topo-filter" aria-label="${t('Тип связи','Connection type')}">
     ${Object.entries({all:t('Все устройства','All devices'),online:t('В сети','Online'),direct:t('Напрямую','Direct'),derp:'DERP',relay:'Peer Relay',idle:t('Без обмена','Idle'),offline:t('Не в сети','Offline'),unknown:t('Путь неизвестен','Unknown path')}).map(([k,v])=>`<option value="${k}">${v}</option>`).join('')}
    </select>
   </div>
   <div class="topo-hub" id="topo-hub"></div>
   <div class="topo-tree" id="topo-tree"></div>
   <div class="actions" id="topo-pages"><button type="button" id="topo-prev">${t('Назад','Back')}</button>
    <span id="topo-range"></span><button type="button" id="topo-next">${t('Далее','Next')}</button></div>
   <p class="muted small">${t('Скорости показаны со стороны роутера. Выберите устройство для проверки задержки.','Rates as seen by this router. Select a device to check latency.')}</p>
   <div id="topo-detail" hidden>
    <div id="topo-summary"></div>
    <div class="actions"><button type="button" class="primary" id="topo-manage">${t('Карточка клиента','Device details')}</button>
    <button type="button" id="topo-ping">${t('Проверить задержку','Check latency')}</button></div>
    <p role="status" id="topo-result"></p>
   </div>
   <section id="topo-journal">
    <h2>${t('Обрывы и смена пути','Disconnects and path changes')}</h2>
    <p class="small muted">${t('За последние 24 часа. Сравнение использует наблюдения этого роутера и доступных панелей с правом «Связи на карте». Активные проверки не запускаются.','Last 24 hours. Compare existing observations from this router and panels with Map connections permission. No active probes.')}</p>
    ${networkAdmin.canCompare()?`<label class="ha-checkbox"><input type="checkbox" id="topo-headscale">${t('Сверить с Headscale по сохранённому ключу. Показывается последняя связь с сервером, журнал VPS не запрашивается.','Check Headscale with the saved key. Shows last contact, without reading VPS logs.')}</label>`:''}
    <button id="topo-history" type="button">${session.role==='viewer'?t('Показать журнал','Show history'):t('Сопоставить обрывы','Compare disconnects')}</button>
    <p id="topo-history-status" role="status"></p><div id="topo-history-body"></div>
   </section>
   ${session.role==='viewer'?'':`<section id="topo-remote">
    <h2>${t('Связи других роутеров','Connections from other routers')}</h2>
    <p class="muted small">${t('На удалённом роутере разрешите этому узлу управление и «Связи на карте». По запросу показываются только общие устройства. Указан путь со стороны выбранного роутера, без проверки обратного направления.','On the remote router, grant this node admin and Map connections permissions. Only shared devices appear on request. Paths are observed by the selected router. The reverse direction is unverified.')}</p>
    <div class="topo-filters">
     <button id="topo-find" type="button">${t('Найти панели','Find panels')}</button>
     <select id="topo-source" hidden aria-label="${t('Удалённый роутер','Remote router')}"></select>
     <button id="topo-read" type="button" hidden>${t('Показать связи','Show connections')}</button>
    </div>
    <p id="topo-feedback" role="status"></p>
    <details id="topo-pair" hidden>
     <summary>${t('Сравнить два направления','Compare both directions')}</summary>
     <div class="topo-filters">
      <select id="topo-a" aria-label="${t('Первый узел','First node')}"></select>
      <select id="topo-b" aria-label="${t('Второй узел','Second node')}"></select>
      <button id="topo-check" type="button">${t('Сравнить','Compare')}</button>
      <button id="topo-test-pair" type="button">${t('Проверить связь','Test connection')}</button>
     </div>
     <p id="topo-both" role="status"></p>
     <p class="muted small">${t('Для каждого направления нужен собственный наблюдатель. Удалённый снимок скрывает запрашивающий роутер. «Проверить связь» отправляет по одному TSMP-запросу с каждой доступной панели. Право выдаётся отдельно в разделе «Мои роутеры».','Each direction needs its own observer. Remote snapshots hide the requesting router. Test connection sends one TSMP request from each authorized panel. Grant access separately in My routers.')}</p>
    </details>
    <div id="topo-observed" hidden>
     <input id="topo-query" class="search" type="search" maxlength="160" placeholder="${t('Имя или IP-адрес','Name or IP address')}" aria-label="${uiText('Поиск')}">
     <div id="topo-links"></div>
     <div class="actions" id="topo-move"><button id="topo-before" type="button">${t('Назад','Back')}</button>
      <span id="topo-total"></span><button id="topo-after" type="button">${t('Далее','Next')}</button></div>
    </div>
   </section>`}
  </section>`;
 }
 const remotePeer=id=>data.tailscale.peers.find(p=>key(p)===id&&p.Online&&!p.Expired);
 function adjacent(id){
  return id===key(data.tailscale.self)?data.tailscale.self:remotePeer(id);
 }
 function pairOptions(){
  const local=data.tailscale.self,choices=[local,...data.tailscale.peers.filter(p=>p.Online&&!p.Expired)];
  for(const id of ['#topo-a','#topo-b']){
   const select=$(id);
   select.replaceChildren();
   for(const p of choices)select.add(new Option(title(p)+' · '+ip(p),key(p)));
  }
  $('#topo-a').value=$('#topo-source').value;
  $('#topo-pair').hidden=false;
 }
 async function comparePair(active=false){
  if(remoteRequest||!epoch||!remoteRealm||!data.tailscale.online)return;
  const a=$('#topo-a').value,b=$('#topo-b').value,result=$('#topo-both');
  clearRemote(true);
  if(!adjacent(a)||!adjacent(b)||a===b)return void(result.textContent=t('Выберите два разных узла в сети.','Select two different online nodes.'));
  const allowed=new Set(Array.from($('#topo-source').options,o=>o.value)),local=key(data.tailscale.self);
  const ctrl=remoteRequest=new AbortController(),timer=setTimeout(()=>ctrl.abort(),22000);
  const check=async(source,target)=>{
   if(active){
    if(source!==local&&!activeSources.has(source))return 'denied';
    try{
     const v=await api('/api/fleet-extra',{source,realm:remoteRealm,kind:'topology',params:{action:'ping',target}},ctrl.signal);
     if(v.epoch!==epoch||v.from!==source||v.to!==target||!v.at)return 'unknown';
     if(v.ping?.state==='timeout')return 'timeout';
     if(v.ping?.state!=='ok'||!Number.isFinite(v.ping.ms))return 'unknown';
     return v.ping;
    }catch{return 'unavailable'}
   }
   if(source===local)return panelMonitor.path(adjacent(target));
   if(!allowed.has(source)||target===local)return 'unavailable';
   try{
    const v=await api('/api/fleet-extra',{source,realm:remoteRealm,kind:'topology',params:{action:'paths'}},ctrl.signal);
    if(v.epoch!==epoch||v.from!==source||!Array.isArray(v.rows)||!v.at)return 'unknown';
    return v.rows.find(r=>r.id===target)?.state||'unknown';
   }catch{return 'unavailable'}
  };
  $('#topo-test-pair').disabled=$('#topo-check').disabled=true;
  result.textContent=t('Проверка…','Checking…');
  try{
   const first=await check(a,b);
   if(ctrl!==remoteRequest||ctrl.signal.aborted)return;
   const second=await check(b,a);
   if(ctrl!==remoteRequest||!root?.isConnected)return;
   if(!adjacent(a)||!adjacent(b))return clearRemote(false,t('Список узлов изменился.','Node list changed.'));
   const labels={timeout:t('Нет ответа за 4 с','No reply within 4 s'),denied:t('Нет разрешения на проверку','Test permission required'),direct:t('Напрямую','Direct'),derp:'DERP',relay:'Peer Relay',idle:t('Без обмена','Idle'),offline:t('Не в сети','Offline'),unavailable:t('Нет данных наблюдателя','No observer data')};
   const describe=(x,y,k)=>title(adjacent(x))+' → '+title(adjacent(y))+' · '+(typeof k==='object'?k.ms.toFixed(1)+t(' мс',' ms')+(Object.hasOwn(labels,k.path)?' · '+labels[k.path]:''):Object.hasOwn(labels,k)?labels[k]:t('Нет измерения','No measurement'));
   result.textContent=describe(a,b,first)+'\n'+describe(b,a,second);
   remoteTimer=setTimeout(()=>clearRemote(true,t('Снимок устарел. Повторите запрос.','Snapshot expired. Request again.')),60000);
  }finally{
   clearTimeout(timer);
   if(remoteRequest===ctrl){remoteRequest=null;$('#topo-test-pair').disabled=$('#topo-check').disabled=false}
  }
 }
 function clearRemote(keep=false,message=''){
  remoteRequest?.abort();remoteRequest=null;remoteData=null;remoteOffset=0;clearTimeout(remoteTimer);
  if(!keep){remoteRealm='';activeSources.clear()}
  if(!root?.isConnected||!$('#topo-remote'))return;
  $('#topo-both').textContent='';$('#topo-test-pair').disabled=$('#topo-check').disabled=false;
  if(!keep){
   $('#topo-pair').hidden=true;
   $('#topo-a').replaceChildren();$('#topo-b').replaceChildren();
   $('#topo-source').replaceChildren();$('#topo-source').hidden=$('#topo-read').hidden=true;
  }
  $('#topo-find').disabled=!data.tailscale.online||!epoch;
  $('#topo-source').disabled=$('#topo-read').disabled=false;
  $('#topo-feedback').textContent=message;
  $('#topo-observed').hidden=true;$('#topo-links').replaceChildren();$('#topo-query').value='';
 }
 async function readRemote(find){
  if(remoteRequest||!epoch||!data.tailscale.online)return;
  const source=$('#topo-source').value;
  clearRemote(!find);
  if(!find&&(!remoteRealm||!remotePeer(source)))return clearRemote(false,t('Обновите список панелей.','Refresh the panel list.'));
  const ctrl=remoteRequest=new AbortController(),timer=setTimeout(()=>ctrl.abort(),find?45000:20000);
  $('#topo-find').disabled=$('#topo-source').disabled=$('#topo-read').disabled=true;
  $('#topo-feedback').textContent=t('Получение данных…','Requesting data…');
  try{
   const v=find?await api('/api/fleet',undefined,ctrl.signal):await api('/api/fleet-extra',{source,realm:remoteRealm,kind:'topology',params:{action:'paths'}},ctrl.signal);
   if(ctrl!==remoteRequest||!root?.isConnected)return;
   if(find){
    if(!v.ready||!v.realm||v.self?.id!==key(data.tailscale.self))throw Error();
    const sources=v.peers.filter(r=>r.status==='ready'&&r.online&&r.role==='admin'&&r.extras?.topology===true&&remotePeer(r.id));
    const limited=v.truncated?t(' Проверена только часть роутеров.',' Only a subset of routers was checked.'):'';
    if(!sources.length)return clearRemote(false,t('Нет доступных источников. Проверьте права, версию и состояние удалённых панелей.','No available sources. Check permissions, versions and remote panel status.')+limited);
    remoteRealm=v.realm;
    for(const r of sources)if(r.extras.activePath===true)activeSources.add(r.id);
    for(const r of sources)$('#topo-source').add(new Option(title(remotePeer(r.id))+' · '+ip(remotePeer(r.id)),r.id));
    $('#topo-source').hidden=$('#topo-read').hidden=false;
    pairOptions();
    $('#topo-feedback').textContent=t('Доступные панели','Available panels')+' · '+sources.length+limited;
   }else{
    if(v.epoch!==epoch||v.from!==source||!remotePeer(source)||!Array.isArray(v.rows)||!v.at)throw Error();
    remoteData=v;
    $('#topo-observed').hidden=false;
    $('#topo-feedback').textContent=new Date(v.at*1000).toLocaleTimeString()+' · '+(v.partial?t('Неполный снимок','Partial snapshot'):t('Снимок на минуту','Snapshot valid for one minute'));
    drawRemote();
    remoteTimer=setTimeout(()=>clearRemote(true,t('Снимок устарел. Повторите запрос.','Snapshot expired. Request again.')),60000);
   }
  }catch{if(remoteRequest===ctrl)clearRemote(false,t('Данные недоступны. Проверьте доступ и повторите поиск.','Data unavailable. Check access and find panels again.'))}
  finally{
   clearTimeout(timer);
   if(remoteRequest===ctrl){remoteRequest=null;$('#topo-find').disabled=$('#topo-source').disabled=$('#topo-read').disabled=false}
  }
 }
 function drawRemote(){
  if(!remoteData)return;
  const source=remotePeer(remoteData.from),visible=new Map(data.tailscale.peers.map(p=>[key(p),p]));
  if(!source)return clearRemote(false,t('Роутер недоступен.','Router unavailable.'));
  const labels={direct:t('Напрямую','Direct'),derp:'DERP',relay:'Peer Relay',idle:t('Без обмена','Idle'),unknown:t('Путь неизвестен','Unknown path'),offline:t('Не в сети','Offline'),expired:t('Ключ истёк','Key expired')};
  const filter=$('#topo-query').value.trim().toLowerCase();
  const rows=remoteData.rows.filter(r=>visible.has(r.id)&&r.id!==remoteData.from&&Object.hasOwn(labels,r.state)&&
   (title(visible.get(r.id))+' '+(visible.get(r.id).TailscaleIPs||[]).join(' ')).toLowerCase().includes(filter));
  remoteOffset=Math.min(remoteOffset,Math.max(0,Math.floor((rows.length-1)/size)*size));
  const page=rows.slice(remoteOffset,remoteOffset+size);
  $('#topo-links').innerHTML=`<div class="topo-hub"><bdi>${E(title(source))}</bdi> · ${E(ip(source))}</div>`+
   (page.length?`<div class="topo-tree">${page.map(({id,state})=>`<div class="topo-leaf topo-${state==='expired'?'offline':state}">
     <span class="topo-wire" aria-hidden="true"></span><div class="topo-observation"><bdi>${E(title(visible.get(id)))}</bdi><small>${E(ip(visible.get(id)))}</small><span class="topo-path">${labels[state]}</span></div></div>`).join('')}</div>
     <p class="muted small">${t('Пунктир означает, что активный путь не подтверждён.','A dashed line means there is no confirmed active path.')}</p>`:
     `<p>${t('Нет совпадающих устройств.','No matching devices.')}</p>`);
  $('#topo-move').hidden=rows.length<=size;
  $('#topo-before').disabled=!remoteOffset;$('#topo-after').disabled=remoteOffset+size>=rows.length;
  $('#topo-total').textContent=`${remoteOffset+1}–${remoteOffset+page.length} / ${rows.length}`;
 }
 const current=()=>data.tailscale.peers.find(p=>key(p)===selected);
 function select(id){
  if(id===selected)return;
  request?.abort();request=null;measurement='';selected=id;
 }
 // Correlate reports in memory. Different observers of the same outage
 // count once per two-minute window. Never label a relay as a fault.
 let timelineRequest=null,timelineTimer;
 function clearTimeline(){
  timelineRequest?.abort();timelineRequest=null;clearTimeout(timelineTimer);
  if(!root?.isConnected)return;
  $('#topo-history-body').replaceChildren();$('#topo-history-status').textContent='';
  $('#topo-history').disabled=false;
 }
 function compareSites(local,sites,nodes,stats,who){
  if(!Array.isArray(local?.sites)||!sites.length)return '';
  const measured=new Map(local.sites.map(row=>[row.id,row]));
  const fields=[t('Роутер','Router'),t('Приём ↓','Receive ↓'),t('Отправка ↑','Send ↑'),t('Замер трафика','Coverage'),
   t('Задержка','Latency'),t('Без ответа','Unanswered'),t('Обрывы за сутки','24 h disconnects')];
  const num=n=>Number.isFinite(n)&&n>=0;
  const speed=n=>{
   if(!num(n))return '—';
   const bits=n*8,[divisor,unit]=bits>=1e6?[1e6,t('Мбит/с','Mbps')]:bits>=1000?[1000,t('кбит/с','kbps')]:[1,t('бит/с','bps')];
   return (bits/divisor).toLocaleString(panelLocale,{maximumFractionDigits:2})+' '+unit;
  };
  const value=(n,unit)=>num(n)?n.toLocaleString(panelLocale,{maximumFractionDigits:1})+unit:'—';
  const entries=sites.filter(id=>nodes.has(id)).map(id=>{
   const m=measured.get(id)||{};
   const values=[speed(m.rx),speed(m.tx),value(m.seconds,t(' с',' s')),value(m.latency,t(' мс',' ms')),
    m.attempts>0?value(m.loss,'%')+' / '+Number(m.attempts):'—',stats.get(id)?.losses||0];
   return `<tr><th scope="row">${who(id)}</th>${values.map((v,i)=>`<td data-label="${fields[i+1]}">${v}</td>`).join('')}</tr>`;
  });
  if(!entries.length)return '';
  return `<h3>${t('Связь с площадками за час','Site connections over the last hour')}</h3>
   <table class="perf-compare"><thead><tr>${fields.map(x=>`<th scope="col">${x}</th>`).join('')}</tr></thead><tbody>${entries.join('')}</tbody></table>
   <p class="muted small">${t('Приём и отправка на этом роутере усреднены по времени замеров. Это объём обмена в секунду, пропускная способность может быть выше. Для задержки и доли запросов без ответа выберите узлы в мониторинге. После дроби указано число проверок. Прочерк означает отсутствие данных.',
   'Receive and send rates show actual usage on this router over measured intervals. Available capacity may be higher. Select monitoring targets for latency and unanswered probes. The number after the slash is the probe count. Dashes mean no data.')}</p>`;
 }
 function drawTimeline(reports,missing,sites,control){
  const area=$('#topo-history-body'),ts=data.tailscale;
  const localReport=reports.find(r=>r.from===key(ts.self));
  const nodes=new Map([ts.self,...ts.peers].map(p=>[key(p),p]));
  const names={direct:'Direct',derp:'DERP',relay:'Peer Relay'};
  const rows=[],extra=[];
  for(const report of reports){
   if(!nodes.has(report.from))continue;
   for(const r of report.rows){
    if(!nodes.has(r.id)||!Number.isSafeInteger(r.at))continue;
    const loss=r.before==='online'&&r.after==='offline';
    if(!loss&&(!Object.hasOwn(names,r.before)||!Object.hasOwn(names,r.after)||r.before===r.after))continue;
    const hint=loss&&report===localReport&&r.id===report.from?r.hint:'';
    const restored=loss&&Number.isSafeInteger(r.recovered)&&r.recovered>r.at&&r.recovered<=report.at;
    const seconds=restored?r.recovered-r.at:0;
    rows.push({at:r.at,observer:report.from,id:r.id,loss,hint,seconds,kind:loss?'loss':'switch',change:loss?t('Потеря связи','Disconnect'):names[r.before]+' → '+names[r.after]});
    if(restored)extra.push({at:r.recovered,observer:report.from,id:r.id,kind:'recovered',seconds,change:t('Связь восстановлена','Reconnected')});
   }
  }
  rows.sort((a,b)=>a.at-b.at);
  const recent=new Map(),local=[],stats=new Map();
  for(const r of rows){
   if(!stats.has(r.id))stats.set(r.id,{losses:0,paths:new Map()});
   const s=stats.get(r.id);
   if(!r.loss){
    s.paths.set(r.observer,(s.paths.get(r.observer)||0)+1);
    continue;
   }
   let group=recent.get(r.id);
   if(!group||r.at-group.at>120||group.by.has(r.observer)){
    group={at:r.at,by:new Set()};recent.set(r.id,group);s.losses++;
   }
   group.by.add(r.observer);r.witness=group.by;
   if(r.id===r.observer)local.push(r);
  }
  // Nearest different observer in each direction. Keep this linear even
  // when dozens of routers all had their own connection interruptions.
  for(const group of [local,local.slice().reverse()]){
   let previous,other;
   for(const row of group){
    if(previous?.id!==row.id)other=previous;
    if(other&&Math.abs(other.at-row.at)<=120)row.concurrent=true;
    previous=row;
   }
  }
  const flags=[];
  for(const [id,s] of stats){
   const switches=Math.max(0,...s.paths.values());
   if(s.losses>=2||switches>=3)flags.push({id,losses:s.losses,switches});
  }
  flags.sort((a,b)=>b.losses-a.losses||b.switches-a.switches);
  for(const gap of localReport?.subnets||[]){
   const base={observer:localReport.from,prefix:gap.prefix,kind:'subnet'};
   extra.push({...base,at:gap.at,change:t('Подсеть недоступна','Subnet unavailable')});
   if(gap.recovered>gap.at)extra.push({...base,at:gap.recovered,seconds:gap.recovered-gap.at,change:t('Подсеть вернулась','Subnet returned')});
  }
  const at=localReport?.at||Math.floor(Date.now()/1000);
  for(const r of control||[]){
   if(!nodes.has(r.id))continue;
   const base={observer:'@control',id:r.id,kind:'control'};
   if(r.at>at-86400&&r.at<=at)extra.push({...base,at:r.at,change:t('Последняя связь с Headscale','Last contact with Headscale')});
   const mismatch=typeof nodes.get(r.id).Online==='boolean'&&r.online!==nodes.get(r.id).Online;
   extra.push({...base,at,mismatch,change:r.online?t('На связи с сервером','Connected to controller'):t('Нет связи с сервером','Disconnected from controller')});
  }
  rows.push(...extra);rows.sort((a,b)=>b.at-a.at);
  const who=id=>`<bdi>${E(title(nodes.get(id)))}</bdi>`;
  const feedback=$('#topo-history-status');
  feedback.textContent=[t('Получено отчётов','Reports')+' · '+reports.length,missing?t('Часть панелей недоступна.','Some panels unavailable.'):'',
   reports.some(v=>v.partial)?t('Журнал за сутки неполный.','Incomplete 24-hour history.'):'',
   localReport?.saved?(localReport.fault?t('Ошибка архива карты','Map archive error'):t('Восстановлено на этом роутере','Restored locally')+' · '+Number(localReport.restored||0)):
    localReport?.saved===false?t('Чтобы сохранить журнал после перезагрузки, откройте «Состояние сети» → «История».','Enable persistence in Network health → History to keep events across restarts.'):''].filter(Boolean).join(' · ');
  const comparison=(control===null?`<p role="status">${t('Не удалось сверить состояние с Headscale. Проверьте сохранённый ключ и сервер.','Headscale comparison failed. Check the saved key and server.')}</p>`:control?`<p>Headscale · ${t('Сопоставлено по адресу в сети','Matched by network address')} · ${control.length}</p>`:'')+compareSites(localReport,sites,nodes,stats,who);
  if(!rows.length){area.innerHTML=comparison+`<p>${t('За доступное время изменений не зафиксировано.','No changes recorded in the available period.')}</p>`;return}
  const clues={login:t('Авторизация Tailscale или срок ключа','Tailscale sign-in or key expiry'),
   uplink:t('Внешнее подключение этого роутера','This router’s internet uplink'),
   client:t('Запуск клиента Tailscale','Tailscale client startup'),dns:'DNS',derp:'DERP'};
  const cause=r=>Object.hasOwn(clues,r.hint)?clues[r.hint]:r.concurrent?t('Общая сеть или связь с сервером управления','Shared network or connection to the control server'):
   r.witness?.size>1?t('Сам узел или его подключение к сети','The device or its network connection'):'';
  const notices=r=>[
   r.seconds?t('Длительность','Duration')+' · '+Math.floor(r.seconds/60)+t(' мин ',' min ')+r.seconds%60+t(' с',' s'):'',
   r.mismatch?t('Статус сервера и роутера различается. Проверьте время обновления и подключение к серверу.','Router and controller disagree. Check update times and the controller connection.'):'',
   cause(r)?t('Где проверить в первую очередь','Check first')+' · '+cause(r):'',
   r.witness?.size>1?t('Заметили несколько роутеров','Seen by multiple routers')+' · '+r.witness.size:'',
   r.concurrent?t('В это время отключался и другой роутер','Another router disconnected around the same time'):''
  ].filter(Boolean).join(' · ');
  area.innerHTML=`${comparison}${flags.length?`<h3>${t('Проверьте эти узлы','Nodes to review')} · ${flags.length}</h3>
   <div class="topo-flags">${flags.map(f=>`<div>${who(f.id)} · ${t('Обрывы','Disconnects')} · ${f.losses} · ${t('Смены пути','Path changes')} · ${f.switches}</div>`).join('')}</div>`:''}
   <p class="muted small">${t('Отмечены узлы с двумя обрывами или тремя сменами пути с одного роутера. Совпадения в пределах двух минут не доказывают общую причину.','Review nodes with two disconnects or three path changes from one router. Events within two minutes may have different causes.')}</p>
   <h3>${t('Общий журнал','Combined timeline')}</h3>
   <div class="topo-filters"><select data-observer aria-label="${t('Наблюдатель','Observer')}"><option value="">${t('Все роутеры','All routers')}</option></select>
    <select data-kind aria-label="${t('События','Events')}"><option value="">${t('Все события','All events')}</option>
     <option value="loss">${t('Обрывы','Disconnects')}</option><option value="recovered">${t('Восстановление','Reconnections')}</option><option value="subnet">${t('Подсети','Subnets')}</option><option value="switch">${t('Смена пути','Path changes')}</option>${control?' <option value="control">Headscale</option>':''}</select></div>
   <div data-log></div><div class="actions" data-nav>
    <button type="button" data-prev>${t('Назад','Back')}</button>
    <span data-range></span><button type="button" data-next>${t('Далее','Next')}</button></div>`;
  let start=0;
  const prev=$('[data-prev]',area),next=$('[data-next]',area);
  const observer=$('[data-observer]',area),kind=$('[data-kind]',area);
  for(const {from} of reports)if(nodes.has(from))observer.add(new Option(title(nodes.get(from)),from));
  if(control)observer.add(new Option('Headscale','@control'));
  let matches=rows;
  observer.onchange=kind.onchange=()=>{
   matches=rows.filter(r=>(!observer.value||observer.value===r.observer)&&(!kind.value||r.kind===kind.value));
   start=0;paint();
  };
  function paint(){
   const visible=matches.slice(start,start+size);
   $('[data-log]',area).innerHTML=visible.map(r=>`<div class="topo-event">
    <div><strong>${r.prefix?E(r.prefix):who(r.id)}</strong><small>${t('Наблюдение','Observed by')} · ${r.observer==='@control'?'Headscale':who(r.observer)}</small></div>
    <div>${r.change}<small>${new Date(r.at*1000).toLocaleString(panelLocale)}</small></div>
    ${notices(r)?`<div class="topo-match">${notices(r)}</div>`:''}</div>`).join('');
   if(!visible.length)$('[data-log]',area).textContent=t('Нет подходящих событий','No matching events');
   $('[data-range]',area).textContent=`${start+1}–${start+visible.length} / ${matches.length}`;
   $('[data-nav]',area).hidden=matches.length<=size;
   prev.disabled=start===0;next.disabled=start+size>=matches.length;
  }
  prev.onclick=()=>{start-=size;paint()};next.onclick=()=>{start+=size;paint()};paint();
 }
 async function loadTimeline(){
  if(!epoch||timelineRequest||!root?.isConnected)return;
  clearTimeline();
  const ctrl=timelineRequest=new AbortController(),signal=AbortSignal.any([ctrl.signal,AbortSignal.timeout(60000)]);
  const self=key(data.tailscale.self),active=()=>timelineRequest===ctrl&&root?.isConnected&&data.tailscale.monitor_epoch===epoch;
  const reports=[],feedback=$('#topo-history-status');
  let missing=false,control;
  const compare=$('#topo-headscale')?.checked;
  $('#topo-history').disabled=true;
  feedback.textContent=t('Собираю записи за сутки…','Reading the last 24 hours…');
  const collect=async (source,version)=>{
   try{
    const [major,minor]=/^\d{1,4}\.\d{1,4}\.\d{1,4}$/.test(version)?version.split('.').map(Number):[];
    const action=major>13||major===13&&minor>=8?'history-v2':'history';
    const report=await (source===self?api('/api/monitor/history?period=paths',undefined,signal):
     api('/api/fleet-extra',{source,realm:fleet.realm,kind:'topology',params:{action}},signal));
    if(report.epoch!==epoch||report.from!==source||!Array.isArray(report.rows)||source!==self&&!remotePeer(source))throw Error();
    reports.push(report);
   }catch{missing=true}
  };
  let fleet,sites=[];
  try{
   await collect(self);
   if(!active())return;
   if(compare){
    try{control=await networkAdmin.timelineNodes(signal)}catch{control=null}
    if(!active())return;
   }
   if(session.role!=='viewer'&&data.tailscale.online){
    fleet=await api('/api/fleet',undefined,signal);
    if(!active())return;
    if(!fleet.ready||!fleet.realm||fleet.self?.id!==self)throw Error();
    const eligible=fleet.peers.filter(r=>r.status==='ready'&&r.online&&r.role==='admin'&&r.extras?.topology===true&&remotePeer(r.id));
    sites=fleet.peers.filter(r=>r.status==='ready'&&r.online&&r.role!=='none'&&remotePeer(r.id)).map(r=>r.id);
    if(fleet.truncated||eligible.length>32)missing=true;
    for(let i=0;i<Math.min(32,eligible.length)&&active()&&!signal.aborted;i+=2){
     await Promise.all(eligible.slice(i,i+2).map(r=>collect(r.id,r.version)));
    }
   }
  }catch{missing=true}
  finally{
   if(active()){
    timelineRequest=null;$('#topo-history').disabled=false;
    if(reports.length)drawTimeline(reports,missing||signal.aborted,sites,control);
    else feedback.textContent=t('Журналы недоступны. Проверьте версии панелей и время на роутерах.','History unavailable. Check panel versions and router clocks.');
    timelineTimer=setTimeout(()=>{clearTimeline();if(root?.isConnected)$('#topo-history-status').textContent=t('Обновите сравнение.','Refresh the comparison.')},60000);
   }
  }
 }

 function tick(){
  if(!root?.isConnected)return;
  const ts=data.tailscale,now=performance.now();
  if(epoch!==ts.monitor_epoch||!ts.online){
   if(epoch!==ts.monitor_epoch)clearTimeline();
   select('');samples.clear();epoch=ts.monitor_epoch;offset=0;
   clearRemote();
  }
  drawRemote();
  if($('#topo-pair')&&!$('#topo-pair').hidden&&(!adjacent($('#topo-a').value)||!adjacent($('#topo-b').value)))clearRemote(false,t('Список узлов изменился.','Node list changed.'));
  const next=new Map();
  if(ts.online)for(const p of ts.peers){
   const prev=samples.get(key(p)),elapsed=prev?(now-prev.now)/1000:0;
   const delta=field=>{
    if(!prev||!prev.online||!p.Online||elapsed<0.25||elapsed>60||!Number.isSafeInteger(p[field])||!Number.isSafeInteger(prev[field])||p[field]<prev[field])return null;
    return (p[field]-prev[field])/elapsed;
   };
   next.set(key(p),{now,online:p.Online,RxBytes:p.RxBytes,TxBytes:p.TxBytes,rx:delta('RxBytes'),tx:delta('TxBytes')});
  }
  samples=next;
  if(!current())select('');
  if(current()&&!current().Online){request?.abort();request=null;measurement=''}
  $('#topo-hub').innerHTML=`<span class="mon-indicator ${ts.online?'online':''}"></span><b>${E(title(ts.self))}</b> <span>${E(ip(ts.self))}</span>${localThermalLabel()}`;
  draw();
 }
 const speed=n=>n==null?'—':bytes(n)+t('/с','/s');
 function draw(){
  const ts=data.tailscale,filter=$('#topo-filter').value,q=$('#topo-search').value.toLowerCase().trim();
  const matches=ts.peers.filter(p=>(filter==='all'||(filter==='online'?p.Online:panelMonitor.path(p)===filter))&&
   (!q||[title(p),p.DNSName,...(p.TailscaleIPs||[]),data.devices?.[key(p)]?.notes].join(' ').toLowerCase().includes(q)));
  const total=matches.length;
  offset=Math.min(offset,Math.max(0,Math.floor((total-1)/size)*size));
  const rows=matches.slice(offset,offset+size);
  if(!rows.some(p=>key(p)===selected))select('');
  $('#topo-count').textContent=total+' / '+ts.peers.length;
  const tree=$('#topo-tree'),focus=document.activeElement?.dataset?.topoId;
  tree.innerHTML=rows.length?rows.map(p=>{
   const id=key(p),type=panelMonitor.path(p),sample=samples.get(id),suffix=type==='derp'?' · '+p.Relay:'';
   return `<div class="topo-leaf topo-${type}"><div aria-hidden="true" class="topo-wire ${sample?.rx>0?'topo-rx':''} ${sample?.tx>0?'topo-tx':''}"></div>
    <button class="topo-peer" type="button" data-topo-id="${E(id)}" aria-pressed="${id===selected}">
     <span><span class="mon-indicator ${p.Online?'online':''}"></span><bdi>${E(title(p))}</bdi></span>
     <small>${E(ip(p))}</small>
     <span class="topo-path">${E(panelMonitor.pathLabel(p)+suffix)}</span>
     <small>↓ ${E(speed(sample?.rx))} &nbsp; ↑ ${E(speed(sample?.tx))}</small>
    </button></div>`;
  }).join(''):`<p class="muted">${t('Нет подходящих устройств','No matching devices')}</p>`;
  if(focus)for(const button of $$('[data-topo-id]',tree))if(button.dataset.topoId===focus)button.focus({preventScroll:true});
  $('#topo-pages').hidden=total<=size;
  $('#topo-prev').disabled=!offset;
  $('#topo-next').disabled=offset+size>=total;
  $('#topo-range').textContent=`${offset+1}–${offset+rows.length} / ${total}`;
  detail();
 }
 function detail(){
  const peer=current();
  $('#topo-detail').hidden=!peer;
  if(!peer)return;
  $('#topo-summary').innerHTML=`<h2>${E(title(peer))}</h2><p>${E((peer.TailscaleIPs||[]).join(' · '))} · ${E(panelMonitor.pathLabel(peer))}</p>`;
  $('#topo-manage').disabled=!data.devices?.[selected];
  $('#topo-ping').disabled=!!request||!epoch||!data.tailscale.online||!peer.Online||!!peer.Expired;
  $('#topo-result').textContent=request?t('Идёт проверка…','Checking…'):measurement;
 }
 async function ping(){
  if(request||!current()||$('#topo-ping').disabled)return;
  const ctrl=request=new AbortController(),id=selected;
  const timer=setTimeout(()=>ctrl.abort(),38000);
  detail();
  try{
   const r=await api('/api/monitor/path-diagnostics',{kind:'path',id,epoch},ctrl.signal);
   if(request!==ctrl)return;
   const q=r?.icmp;
   if(r?.epoch!==epoch||r.kind!=='path'||r.id!==id||!q?.state)throw Error();
   measurement=new Date().toLocaleTimeString()+' · '+(q.received>0&&Number.isFinite(q.mean_ms)?
    `${q.mean_ms} ${t('мс','ms')} · ICMP ${q.received}/${q.sent}`:t('Нет подтверждённого ответа ICMP','No confirmed ICMP reply'));
  }catch{if(request===ctrl)measurement=t('Проверка не завершена. Повторите позже.','Check incomplete. Try again later.')}
  finally{clearTimeout(timer);if(request===ctrl){request=null;detail()}}
 }
 function bind(){
  root=$('#topo');
  $('#topo-history').onclick=loadTimeline;
  if($('#topo-remote')){
   $('#topo-find').onclick=()=>readRemote(true);
   $('#topo-read').onclick=()=>readRemote(false);
   $('#topo-source').onchange=()=>clearRemote(true);
   $('#topo-a').onchange=$('#topo-b').onchange=()=>clearRemote(true);
   $('#topo-check').onclick=()=>comparePair();
   $('#topo-test-pair').onclick=()=>comparePair(true);
   $('#topo-query').oninput=()=>{remoteOffset=0;drawRemote()};
   $('#topo-before').onclick=()=>{remoteOffset-=size;drawRemote()};
   $('#topo-after').onclick=()=>{remoteOffset+=size;drawRemote()};
  }
  $('#topo-tree').onclick=e=>{
   const b=e.target.closest('[data-topo-id]');if(!b)return;
   select(b.dataset.topoId);draw();
   $('#topo-detail').scrollIntoView({block:'nearest'});
  };
  $('#topo-ping').onclick=ping;
  $('#topo-manage').onclick=()=>openDevice(selected);
  $('#topo-prev').onclick=()=>{offset-=size;draw()};
  $('#topo-next').onclick=()=>{offset+=size;draw()};
  $('#topo-search').oninput=$('#topo-filter').onchange=()=>{offset=0;draw()};
  tick();
 }
 return {view,bind,tick,reset};
})();
