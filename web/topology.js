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
 let probeMembers=null,agentRequest=null,agentTimer;
 const probeLimit=8;
 const pathTypes={direct:'Direct',derp:'DERP',relay:'Peer Relay'};
 function reset(){
  clearAgent();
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
    <p class="small muted">${t('Выберите период для событий этого роутера и подключённого VPS. Удалённые панели с разрешением «Связи на карте» показывают последние сутки. Активные проверки не запускаются.','Choose the period for this router and its paired VPS. Other panels with Map connections permission share only the last day. No active probes.')}</p>
    <div class="topo-filters"><select id="topo-period" aria-label="${t('Период журнала','History period')}">
     <option value="day">${t('Сутки','Day')}</option><option value="week">${t('7 дней','7 days')}</option><option value="month">${t('30 дней','30 days')}</option>
    </select></div>
    ${networkAdmin.canCompare()?`<label class="ha-checkbox"><input type="checkbox" id="topo-headscale">${t('Сверить с Headscale по сохранённому ключу. Показать текущий статус и последнюю связь с сервером.','Check Headscale with the saved key. Show current status and last contact.')}</label>`:''}
    ${session.role==='owner'&&data.controller_history===true?`<label class="ha-checkbox"><input type="checkbox" id="topo-vps" checked>${t('Включать события Headscale с подключённого VPS','Include the paired VPS’s Headscale sessions')}</label>`:''}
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
    <details id="topo-multi" hidden>
     <summary>${t('Проверить узел с нескольких роутеров','Test a node from multiple routers')}</summary>
     <p class="muted small">${t('Выберите узел и до восьми роутеров. Каждый отправит один запрос TSMP. Обратное направление проверяется отдельно.','Choose a node and up to eight routers. Each sends one TSMP request. Test the reverse direction separately.')}</p>
     <div class="topo-filters"><select id="topo-target" aria-label="${t('Проверяемый узел','Target device')}"></select></div>
     <fieldset id="topo-observers"><legend>${t('Откуда проверить','Test from')}</legend><div></div></fieldset>
     <p class="muted small" id="topo-restricted"></p>
     <div class="actions"><button type="button" class="primary" id="topo-probe" disabled></button>
      <button type="button" id="topo-cancel" hidden>${t('Остановить','Stop')}</button></div>
     <p id="topo-probe-status" role="status"></p><div id="topo-probe-map"></div>
    </details>
    ${session.role==='owner'?`<details id="topo-agent">
     <summary>${t('Проверка с устройства Linux без панели','Test from a Linux device without the panel')}</summary>
     <p class="muted small">${t('Выберите подписанный файл JSON от tsk-path-agent, созданный в последние 15 минут. Для проверки нужна разрешённая пара устройств и открытый ключ агента на этом роутере.','Select a signed JSON file from tsk-path-agent created in the last 15 minutes. A permitted device pair and the agent’s public key must be configured on this router.')}</p>
     <div class="actions"><button type="button" id="topo-agent-pick">${t('Открыть отчёт','Open report')}</button>
      <input id="topo-agent-file" hidden type="file" accept=".json,application/json">
      <a href="https://github.com/Zhanchuraev/TailscaleKeen/blob/main/docs/map-146.ru.md" target="_blank" rel="noopener noreferrer">${t('Как подключить агент','Set up the agent')}</a></div>
     <p id="topo-agent-result" role="status"></p>
    </details>`:''}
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
  const list=$('#topo-observers div'),target=$('#topo-target');
  target.add(new Option(t('Выберите проверяемый узел','Choose target device'),''));
  for(const p of choices)target.add(new Option(title(p)+' · '+ip(p),key(p)));
  const observers=[local,...Array.from(activeSources,id=>remotePeer(id)).filter(Boolean)];
  list.innerHTML=observers.map((p,i)=>`<label class="ha-checkbox"><input type="checkbox" value="${E(key(p))}" ${i<probeLimit?'checked':''}><bdi>${E(title(p))} · ${E(ip(p))}${i===0?t(' (этот роутер)',' (this router)'):''}</bdi></label>`).join('');
  const restricted=$('#topo-source').options.length-activeSources.size;
  $('#topo-restricted').textContent=restricted?t('Роутеры без разрешения на активную проверку не показаны','Routers without permission to run active tests are omitted')+' · '+restricted:'';
  $('#topo-multi').hidden=false;
  countProbes();
 }
 async function measure(source,target,signal){
  if(source!==key(data.tailscale.self)&&!activeSources.has(source))return 'denied';
  try{
   const v=await api('/api/fleet-extra',{source,realm:remoteRealm,kind:'topology',params:{action:'ping',target}},signal);
   if(v.epoch!==epoch||v.from!==source||v.to!==target||!Number.isSafeInteger(v.at)||v.at<=0)return 'unknown';
   if(v.ping?.state==='timeout')return 'timeout';
   if(v.ping?.state!=='ok'||!Number.isFinite(v.ping.ms)||v.ping.ms<0||v.ping.ms>60000)return 'unknown';
   return {ms:v.ping.ms,path:Object.hasOwn(pathTypes,v.ping.path)?v.ping.path:''};
  }catch(e){return e.status===403?'denied':e.status===409?'changed':'unavailable'}
 }
 async function comparePair(active=false){
  if(remoteRequest||!epoch||!remoteRealm||!data.tailscale.online)return;
  const a=$('#topo-a').value,b=$('#topo-b').value,result=$('#topo-both');
  clearRemote(true);
  if(!adjacent(a)||!adjacent(b)||a===b)return void(result.textContent=t('Выберите два разных узла в сети.','Select two different online nodes.'));
  const allowed=new Set(Array.from($('#topo-source').options,o=>o.value)),local=key(data.tailscale.self);
  const ctrl=remoteRequest=new AbortController(),timer=setTimeout(()=>ctrl.abort(),22000);
  const check=async(source,target)=>{
   if(active)return measure(source,target,ctrl.signal);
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
   if(ctrl!==remoteRequest)return;
   if(ctrl.signal.aborted)return clearRemote(true,t('Время проверки истекло.','Test timed out.'));
   const second=await check(b,a);
   if(ctrl!==remoteRequest||!root?.isConnected)return;
   if(ctrl.signal.aborted)return clearRemote(true,t('Время проверки истекло.','Test timed out.'));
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
 const picked=()=>$$('#topo-observers input:checked:not(:disabled)').map(c=>c.value);
 function countProbes(){
  const target=$('#topo-target').value;
  for(const c of $$('#topo-observers input')){
   if(c.value===target&&!c.disabled){
    c.dataset.previous=String(c.checked);c.checked=false;c.disabled=true;
   }else if(c.value!==target&&c.disabled){
    c.checked=c.dataset.previous==='true';delete c.dataset.previous;c.disabled=false;
   }
  }
  const n=picked().length;
  $('#topo-probe').textContent=t('Проверить','Test')+' · '+n;
  $('#topo-probe').disabled=!target||!n||n>probeLimit||!!remoteRequest;
  if(n>probeLimit)$('#topo-probe-status').textContent=t('Оставьте не более восьми роутеров.','Select no more than eight routers.');
 }
 function clearProbes(keep){
  probeMembers=null;
  if(!root?.isConnected||!$('#topo-multi'))return;
  $('#topo-observers').disabled=$('#topo-target').disabled=false;
  $('#topo-cancel').hidden=true;
  $('#topo-probe-status').textContent='';
  $('#topo-probe-map').replaceChildren();
  if(!keep){
   $('#topo-multi').hidden=true;
   $('#topo-target').replaceChildren();
   $('#topo-observers div').replaceChildren();
  }
  countProbes();
 }
 // Keep directed measurements separate. No reply is not the same as a missing observation.
 function drawProbes(target,rows){
  const replies=rows.filter(r=>typeof r.value==='object'),timeouts=rows.filter(r=>r.value==='timeout').length;
  const paths=Object.entries(pathTypes).flatMap(([code,name])=>{
   const count=replies.filter(r=>r.value.path===code).length;
   return count?[name+' · '+count]:[];
  });
  const missing=rows.length-replies.length-timeouts;
  const summary=[t('Ответили','Replies')+' · '+replies.length+' / '+rows.length,...paths];
  if(timeouts)summary.push(t('Без ответа','Timeouts')+' · '+timeouts);
  if(missing)summary.push(t('Нет измерения','No measurement')+' · '+missing);
  $('#topo-probe-status').textContent=summary.join(' · ');
  const labels={timeout:t('Нет ответа за 4 с','No reply within 4 s'),denied:t('Нет разрешения','Permission denied'),
   changed:t('Проверьте доступность и лимит проверок','Check availability and test limits'),
   unavailable:t('Наблюдатель недоступен','Observer unavailable'),unknown:t('Нет измерения','No measurement')};
  const hint=timeouts?(replies.length?
   t('Узел ответил другим роутерам. Проверьте выделенные направления и правила доступа.','Other routers received a reply. Check the highlighted paths and their access rules.'):
   t('Ответов нет. Проверьте узел и повторите тест. Один тайм-аут не подтверждает обрыв.','No replies. Check the target and repeat. A single timeout does not confirm a disconnect.')):missing?
   t('Часть проверок не выполнена. Проверьте разрешения и повторите поиск панелей.','Some tests could not run. Verify permissions and find panels again.'):'';
  const label=id=>`<bdi>${E(title(adjacent(id)))}</bdi> · ${E(ip(adjacent(id)))}`;
  $('#topo-probe-map').innerHTML=`<div class="topo-hub">${t('К узлу','To')} ${label(target)}</div>
   <div class="topo-tree">${rows.map(({source,value})=>{
    const ok=typeof value==='object',type=ok&&value.path?value.path:value==='timeout'?'miss':'unknown';
    const result=ok?[pathTypes[value.path],value.ms.toFixed(1)+t(' мс',' ms')].filter(Boolean).join(' · '):labels[value];
    return `<div class="topo-leaf topo-${type}"><span class="topo-wire" aria-hidden="true"></span>
     <div class="topo-observation"><div>${label(source)}</div><span class="topo-path">${result}</span></div></div>`;
   }).join('')}</div>
   ${hint?`<p class="topo-flags">${hint}</p>`:''}<p class="small muted">${t('Снимок на минуту. Числа отражают отдельные ответы TSMP.','Snapshot valid for one minute. Results are individual TSMP observations.')}</p>`;
 }
 function probeMembershipValid(){
  return !probeMembers||[...probeMembers].every(([id,address])=>adjacent(id)&&ip(adjacent(id))===address);
 }
 async function probeGroup(){
  if(remoteRequest||!epoch||!remoteRealm||!data.tailscale.online||session.role==='viewer')return;
  const target=$('#topo-target').value,sources=picked();
  if(!target||!sources.length||sources.length>probeLimit||sources.includes(target))return;
  clearRemote(true);
  const changed=()=>clearRemote(false,t('Список узлов изменился. Найдите панели заново.','Node list changed. Find panels again.'));
  const members=[target,...sources];
  if(!members.every(adjacent)||new Set(members).size!==members.length)return changed();
  probeMembers=new Map(members.map(id=>[id,ip(adjacent(id))]));
  const ctrl=remoteRequest=new AbortController(),timer=setTimeout(()=>ctrl.abort(),45000);
  const active=()=>remoteRequest===ctrl&&root?.isConnected;
  const status=$('#topo-probe-status'),rows=[];
  $('#topo-target').disabled=$('#topo-observers').disabled=$('#topo-probe').disabled=true;
  $('#topo-cancel').hidden=false;
  try{
   for(let i=0;i<sources.length&&active()&&!ctrl.signal.aborted;i+=2){
    if(!probeMembershipValid()||epoch!==data.tailscale.monitor_epoch)return changed();
    status.textContent=t('Получено результатов','Results received')+' · '+rows.length+' / '+sources.length;
    rows.push(...await Promise.all(sources.slice(i,i+2).map(async source=>({source,value:await measure(source,target,ctrl.signal)}))));
   }
   if(!active())return;
   if(!probeMembershipValid()||epoch!==data.tailscale.monitor_epoch)return changed();
   if(ctrl.signal.aborted)return clearRemote(true,t('Проверка заняла слишком много времени. Выберите меньше роутеров.','Test timed out. Select fewer routers.'));
   drawProbes(target,rows);
   remoteTimer=setTimeout(()=>clearRemote(true,t('Снимок устарел. Повторите запрос.','Snapshot expired. Request again.')),60000);
  }finally{
   clearTimeout(timer);
   if(active()){
    remoteRequest=null;
    $('#topo-target').disabled=$('#topo-observers').disabled=false;
    $('#topo-cancel').hidden=true;
    countProbes();
   }
  }
 }
 function clearRemote(keep=false,message=''){
  remoteRequest?.abort();remoteRequest=null;remoteData=null;remoteOffset=0;clearTimeout(remoteTimer);
  clearProbes(keep);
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
   if(remoteRequest===ctrl){remoteRequest=null;$('#topo-find').disabled=$('#topo-source').disabled=$('#topo-read').disabled=false;countProbes()}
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
     <span class="topo-wire" aria-hidden="true"></span><div class="topo-observation" data-observed-id="${E(id)}"><bdi>${E(title(visible.get(id)))}</bdi><small>${E(ip(visible.get(id)))}</small><span class="topo-path">${labels[state]}</span></div></div>`).join('')}</div>
     <p class="muted small">${t('Пунктир означает, что активный путь не подтверждён.','A dashed line means there is no confirmed active path.')}</p>`:
     `<p>${t('Нет совпадающих устройств.','No matching devices.')}</p>`);
  $('#topo-move').hidden=rows.length<=size;
  $('#topo-before').disabled=!remoteOffset;$('#topo-after').disabled=remoteOffset+size>=rows.length;
  $('#topo-total').textContent=`${remoteOffset+1}–${remoteOffset+page.length} / ${rows.length}`;
  markDirections($('#topo-links'),remoteData.from);
 }
 const current=()=>data.tailscale.peers.find(p=>key(p)===selected);
 function select(id){
  if(id===selected)return;
  request?.abort();request=null;measurement='';selected=id;
 }
 // Correlate reports in memory. Different observers of the same outage
 // count once per two-minute window. Never label a relay as a fault.
 let timelineRequest=null,timelineTimer;
 const routeWarnings=new Map();
 function markDirections(tree,from){
  if(!tree)return;
  const issues=routeWarnings.get(from);
  for(const node of $$('[data-topo-id],[data-observed-id]',tree)){
   const text=issues?.get(node.dataset.topoId||node.dataset.observedId);
   node.parentElement.classList.toggle('topo-review',!!text);
   const badge=$('.topo-issue',node);
   if(!text){badge?.remove();continue}
   const note=badge||document.createElement('small');
   note.className='topo-issue';note.textContent=text;
   if(!badge)node.append(note);
  }
 }
 function markTrees(){
  markDirections($('#topo-tree'),String(data?.tailscale?.self?.ID||''));
  if(remoteData)markDirections($('#topo-links'),remoteData.from);
 }
 // Aggregate only observed, directed edges. Arrival counts do not measure time on a path.
 function clearAgent(){
  clearTimeout(agentTimer);agentRequest?.abort();agentRequest=null;
  if(root?.isConnected&&$('#topo-agent-result'))$('#topo-agent-result').textContent='';
 }
 async function readAgent(file){
  clearAgent();
  if(!file||session.role!=='owner'||!epoch||!data.tailscale.online)return;
  const output=$('#topo-agent-result'),ctrl=agentRequest=new AbortController(),stamp=epoch;
  const valid=()=>ctrl===agentRequest&&output.isConnected&&stamp===epoch&&session.role==='owner';
  try{
   if(!file.size||file.size>2048)throw Error();
   const raw=await file.text();
   if(!valid())return;
   const obj=JSON.parse(raw);
   if(!obj?.sample||typeof obj.signature!=='string')throw Error();
   output.textContent=t('Проверяю подпись…','Verifying signature…');
   const res=await api('/api/monitor/controller-history',{epoch:stamp,agent_report:raw},ctrl.signal);
   if(!valid())return;
   const v=res.sample,from=remotePeer(v?.source),to=adjacent(v?.target);
   if(res.epoch!==stamp||!from||!to||!Number.isSafeInteger(v.at)||!Number.isSafeInteger(v.us)||from===to)throw Error();
   const label=v.path==='timeout'?t('Время ожидания TSMP истекло','TSMP timed out'):
    (Object.hasOwn(pathTypes,v.path)?pathTypes[v.path]:t('Тип пути неизвестен','Unknown path'))+' · '+(v.us/1000).toLocaleString(panelLocale)+t(' мс',' ms');
   output.textContent=title(from)+' → '+title(to)+' · '+label+' · '+new Date(v.at*1000).toLocaleString(panelLocale)+' · '+t('Подпись проверена','Signature verified');
   agentTimer=setTimeout(clearAgent,60000);
  }catch{if(valid())output.textContent=t('Отчёт не принят. Проверьте файл, время, ключ и разрешённые устройства.','Report rejected. Check the file, timestamp, public key and permitted devices.')}
  finally{if(valid())agentRequest=null}
 }
 function renderPathSummary(reports,area,nodes){
  const edges=[];
  for(const report of reports){
   if(!nodes.has(report.from))continue;
   const targets=new Map(),warnings=new Map(),days=report.days||1;
   for(const r of report.rows){
    if(!nodes.has(r.id)||r.id===report.from||!Number.isSafeInteger(r.at)||r.at>report.at||r.at<report.at-days*86400)continue;
    const lost=r.before==='online'&&r.after==='offline';
    if(!lost&&(!Object.hasOwn(pathTypes,r.before)||!Object.hasOwn(pathTypes,r.after)||r.before===r.after))continue;
    if(!targets.has(r.id))targets.set(r.id,{from:report.from,id:r.id,losses:0,changes:0,events:[],counts:{direct:0,derp:0,relay:0}});
    const edge=targets.get(r.id);
    edge.events.push(r);
    if(lost)edge.losses++;
    else{edge.changes++;edge.counts[r.after]++}
   }
   for(const edge of targets.values()){
    edge.events.sort((a,b)=>b.at-a.at);
    edge.attention=edge.losses>=2||edge.changes>=3;
    if(edge.attention)warnings.set(edge.id,(days===1?t('За сутки · обрывы ','24 h · disconnects '):days+t(' дн. · обрывы ',' d · disconnects '))+edge.losses+t(' · смены пути ',' · path changes ')+edge.changes);
    edges.push(edge);
   }
   if(warnings.size)routeWarnings.set(report.from,warnings);
  }
  markTrees();
  if(!edges.length)return;
  edges.sort((a,b)=>Number(b.attention)-Number(a.attention)||b.losses-a.losses||b.changes-a.changes||b.events[0].at-a.events[0].at);
  const block=document.createElement('details');
  block.id='topo-directions';
  block.innerHTML=`<summary>${t('История по направлениям','History by direction')} · ${edges.length}</summary>
   <p class="small muted">${t('Показано число переходов на каждый тип связи. Чтобы увидеть все доступные события направления, раскройте строку. Промежуточный узел сам по себе не означает сбой.','Counts show transitions to each path type. Open a row to browse its available events. A relay alone does not indicate a fault.')}</p>
   <div data-edges></div><div class="actions" data-edge-nav><button type="button" data-edge-prev>${t('Назад','Back')}</button>
    <span data-edge-range></span><button type="button" data-edge-next>${t('Далее','Next')}</button></div>`;
  const who=id=>`<bdi>${E(title(nodes.get(id)))}</bdi>`;
  let start=0;
  const page=()=>{
   const shown=edges.slice(start,start+size);
   $('[data-edges]',block).innerHTML=shown.map(edge=>`<details class="topo-direction${edge.attention?' topo-review':''}">
    <summary><span>${who(edge.from)} → ${who(edge.id)}${edge.attention?`<span class="topo-issue"> · ${edge.losses>=2?t('Повторные обрывы','Repeated disconnects'):t('Частая смена пути','Frequent changes')}</span>`:''}</span>
     <small>${Object.entries(pathTypes).map(([k,label])=>label+' '+edge.counts[k]).join(' · ')} · ${t('Обрывы','Disconnects')} ${edge.losses}</small></summary>
    <div data-edge-items></div>
    <div class="actions" data-items-nav hidden><button type="button" data-items-prev>${t('Назад','Back')}</button>
     <span data-items-range></span><button type="button" data-items-next>${t('Далее','Next')}</button></div>
   </details>`).join('');
   $$('.topo-direction',block).forEach((el,i)=>{
    const events=shown[i].events;
    let pos=0;
    const show=()=>{
     $('[data-edge-items]',el).innerHTML=events.slice(pos,pos+size).map(r=>`<div>${new Date(r.at*1000).toLocaleString(panelLocale)} · ${r.after==='offline'?t('Потеря связи','Disconnect'):pathTypes[r.before]+' → '+pathTypes[r.after]}</div>`).join('');
     $('[data-items-prev]',el).disabled=!pos;
     $('[data-items-next]',el).disabled=pos+size>=events.length;
     $('[data-items-range]',el).textContent=`${pos+1}–${Math.min(pos+size,events.length)} / ${events.length}`;
     $('[data-items-nav]',el).hidden=events.length<=size;
    };
    $('[data-items-prev]',el).onclick=()=>{pos-=size;show()};
    $('[data-items-next]',el).onclick=()=>{pos+=size;show()};
    show();
   });
   $('[data-edge-range]',block).textContent=`${start+1}–${start+shown.length} / ${edges.length}`;
   $('[data-edge-prev]',block).disabled=!start;
   $('[data-edge-next]',block).disabled=start+size>=edges.length;
   $('[data-edge-nav]',block).hidden=edges.length<=size;
  };
  $('[data-edge-prev]',block).onclick=()=>{start-=size;page()};
  $('[data-edge-next]',block).onclick=()=>{start+=size;page()};
  page();
  area.prepend(block);
 }
 function clearTimeline(){
  timelineRequest?.abort();timelineRequest=null;clearTimeout(timelineTimer);
  routeWarnings.clear();
  if(!root?.isConnected)return;
  markTrees();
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
 function drawTimeline(reports,missing,sites,control,journal){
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
  const recent=new Map(),local=[],stats=new Map(),paths=new Map();
  for(const r of rows){
   if(!stats.has(r.id))stats.set(r.id,{losses:0,paths:new Map()});
   const s=stats.get(r.id);
   if(!r.loss){
    paths.set(r.observer+'@'+r.id,r.at);
    s.paths.set(r.observer,(s.paths.get(r.observer)||0)+1);
    continue;
   }
   const previousPath=paths.get(r.observer+'@'+r.id);
   if(previousPath&&r.at-previousPath<=120)r.afterChange=true;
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
  // Session restarts without a disconnect are not evidence of a fault.
  // Events are paired only inside this report and for a single stable ID.
  const sourceRows=[],down=new Map(),unpaired=new Map();
  for(const entry of [...(journal?.events||[])].sort((a,b)=>a.at-b.at)){
   if(!nodes.has(entry.id)||!Number.isSafeInteger(entry.at)||entry.at<=at-86400*journal.days||entry.at>at+30||
      !['connected','disconnected'].includes(entry.state))continue;
   const id=entry.id,off=entry.state==='disconnected',open=unpaired.get(id);
   const item={id,at:entry.at,observer:'@vps',kind:'vps',change:off?t('Сеанс Headscale прерван','Headscale session ended'):t('Сеанс Headscale открыт','Headscale session opened')};
   if(off){
    if(!down.has(id))down.set(id,[]);
    down.get(id).push(item.at);
    if(!open)unpaired.set(id,item);
   }else if(open){
    if(item.at>open.at)open.seconds=item.seconds=item.at-open.at;
    unpaired.delete(id);
   }
   sourceRows.push(item);
  }
  // Loss rows and per-device session times are sorted in ascending order.
  const cursor=new Map();
  for(const r of rows){
   const times=r.loss&&down.get(r.id);
   if(!times)continue;
   let i=cursor.get(r.id)||0;
   while(i<times.length&&times[i]<r.at-120)i++;
   cursor.set(r.id,i);
   r.sessionEnd=i<times.length&&times[i]<=r.at+120;
  }
  rows.push(...extra,...sourceRows);rows.sort((a,b)=>b.at-a.at);
  const who=id=>`<bdi>${E(title(nodes.get(id)))}</bdi>`;
  const feedback=$('#topo-history-status');
  feedback.textContent=[t('Получено отчётов','Reports')+' · '+reports.length,missing?t('Часть панелей недоступна.','Some panels unavailable.'):'',
   reports.some(v=>v.partial)?t('Журнал за выбранный период неполный.','Incomplete history for this period.'):'',
   localReport?.days>1?t('Расширенная история маршрутов использует память этого роутера. На диске сохраняется не более суток.','Extended path history uses this router’s memory. Disk history is limited to one day.'):'',
   localReport?.saved?(localReport.fault?t('Ошибка архива карты','Map archive error'):t('Восстановлено на этом роутере','Restored locally')+' · '+Number(localReport.restored||0)):
    localReport?.saved===false?t('Чтобы сохранить журнал после перезагрузки, откройте «Состояние сети» → «История».','Enable persistence in Network health → History to keep events across restarts.'):''].filter(Boolean).join(' · ');
  const vpsReport=journal===null?`<p role="status">${t('Журнал VPS недоступен. Проверьте часы, связь и службу сбора. Наблюдения роутеров сохранены.','VPS history unavailable. Check clocks, connection and collector. Router reports are still shown.')}</p>`:
   journal?`<p>Headscale · VPS · ${t('События видимых узлов','Events for visible nodes')} · ${sourceRows.length} · ${E(new Date(journal.at*1000).toLocaleString(panelLocale))}${journal.limited?' · '+t('Журнал неполный','Truncated journal'):''}</p>`:'';
  const comparison=vpsReport+(control===null?`<p role="status">${t('Не удалось сверить состояние с Headscale. Проверьте сохранённый ключ и сервер.','Headscale comparison failed. Check the saved key and server.')}</p>`:control?`<p>Headscale · ${t('Сопоставлено по адресу в сети','Matched by network address')} · ${control.length}</p>`:'')+compareSites(localReport,sites,nodes,stats,who);
  if(!rows.length){area.innerHTML=comparison+`<p>${t('За доступное время изменений не зафиксировано.','No changes recorded in the available period.')}</p>`;return}
  const clues={login:t('Авторизация Tailscale или срок ключа','Tailscale sign-in or key expiry'),
   uplink:t('Внешнее подключение этого роутера','This router’s internet uplink'),
   client:t('Запуск клиента Tailscale','Tailscale client startup'),dns:'DNS',derp:'DERP'};
  const cause=r=>Object.hasOwn(clues,r.hint)?clues[r.hint]:r.sessionEnd?t('Связь узла с сервером управления','Device connection to the controller'):r.concurrent?t('Общая сеть или связь с сервером управления','Shared network or connection to the control server'):
   r.witness?.size>1?t('Сам узел или его подключение к сети','The device or its network connection'):'';
  const notices=r=>[
   r.seconds?t('Длительность','Duration')+' · '+Math.floor(r.seconds/60)+t(' мин ',' min ')+r.seconds%60+t(' с',' s'):'',
   r.mismatch?t('Статус сервера и роутера различается. Проверьте время обновления и подключение к серверу.','Router and controller disagree. Check update times and the controller connection.'):'',
   cause(r)?t('Где проверить в первую очередь','Check first')+' · '+cause(r):'',
   r.afterChange?t('Перед обрывом этот же наблюдатель видел смену пути в пределах двух минут','The same observer saw a path change within two minutes before the disconnect'):'',
   r.sessionEnd?t('В пределах двух минут VPS зафиксировал разрыв сеанса этого узла','VPS observed a session drop for this node within two minutes'):'',
   r.witness?.size>1?t('Заметили несколько роутеров','Seen by multiple routers')+' · '+r.witness.size:'',
   r.concurrent?t('В это время отключался и другой роутер','Another router disconnected around the same time'):''
  ].filter(Boolean).join(' · ');
  area.innerHTML=`${comparison}${flags.length?`<h3>${t('Проверьте эти узлы','Nodes to review')} · ${flags.length}</h3>
   <div class="topo-flags">${flags.map(f=>`<div>${who(f.id)} · ${t('Обрывы','Disconnects')} · ${f.losses} · ${t('Смены пути','Path changes')} · ${f.switches}</div>`).join('')}</div>`:''}
   <p class="muted small">${t('Отмечены узлы с двумя обрывами или тремя сменами пути с одного роутера. Совпадения в пределах двух минут не доказывают общую причину.','Review nodes with two disconnects or three path changes from one router. Events within two minutes may have different causes.')}</p>
   <h3>${t('Общий журнал','Combined timeline')}</h3>
   <div class="topo-filters"><select data-observer aria-label="${t('Наблюдатель','Observer')}"><option value="">${t('Все роутеры','All routers')}</option></select>
    <select data-kind aria-label="${t('События','Events')}"><option value="">${t('Все события','All events')}</option>
     <option value="loss">${t('Обрывы','Disconnects')}</option><option value="recovered">${t('Восстановление','Reconnections')}</option><option value="subnet">${t('Подсети','Subnets')}</option><option value="switch">${t('Смена пути','Path changes')}</option>${control?' <option value="control">Headscale</option>':''}${journal?'<option value="vps">Headscale · VPS</option>':''}</select></div>
   <div data-log></div><div class="actions" data-nav>
    <button type="button" data-prev>${t('Назад','Back')}</button>
    <span data-range></span><button type="button" data-next>${t('Далее','Next')}</button></div>`;
  let start=0;
  const prev=$('[data-prev]',area),next=$('[data-next]',area);
  const observer=$('[data-observer]',area),kind=$('[data-kind]',area);
  for(const {from} of reports)if(nodes.has(from))observer.add(new Option(title(nodes.get(from)),from));
  if(control)observer.add(new Option('Headscale','@control'));
  if(journal)observer.add(new Option('Headscale · VPS','@vps'));
  let matches=rows;
  observer.onchange=kind.onchange=()=>{
   matches=rows.filter(r=>(!observer.value||observer.value===r.observer)&&(!kind.value||r.kind===kind.value));
   start=0;paint();
  };
  renderPathSummary(reports,area,nodes);
  function paint(){
   const visible=matches.slice(start,start+size);
   $('[data-log]',area).innerHTML=visible.map(r=>`<div class="topo-event">
    <div><strong>${r.prefix?E(r.prefix):who(r.id)}</strong><small>${t('Наблюдение','Observed by')} · ${r.observer==='@control'?'Headscale':r.observer==='@vps'?'Headscale · VPS':who(r.observer)}</small></div>
    <div>${r.change}<small>${new Date(r.at*1000).toLocaleString(panelLocale)}</small></div>
    ${notices(r)?`<div class="topo-match">${notices(r)}</div>`:r.loss?`<small>${t('Недостаточно данных для определения причины','Insufficient evidence to infer a cause')}</small>`:''}</div>`).join('');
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
  const period=$('#topo-period').value,days=period==='month'?30:period==='week'?7:1;
  let missing=false,control,journal;
  const includeVPS=session.role==='owner'&&data.controller_history===true&&$('#topo-vps')?.checked;
  const compare=$('#topo-headscale')?.checked;
  $('#topo-history').disabled=true;
  feedback.textContent=t('Собираю события…','Loading events…');
  const collect=async (source,version)=>{
   try{
    const [major,minor]=/^\d{1,4}\.\d{1,4}\.\d{1,4}$/.test(version)?version.split('.').map(Number):[];
    const action=major>13||major===13&&minor>=8?'history-v2':'history';
    const report=await (source===self?api('/api/monitor/history?period=paths'+(days===1?'':'-'+period),undefined,signal):
     api('/api/fleet-extra',{source,realm:fleet.realm,kind:'topology',params:{action}},signal));
    if(report.epoch!==epoch||report.from!==source||!Array.isArray(report.rows)||source!==self&&!remotePeer(source))throw Error();
    reports.push({...report,days:source===self?days:1});
   }catch{missing=true}
  };
  let fleet,sites=[];
  try{
   await collect(self);
   if(!active())return;
   if(includeVPS){
    try{
     const v=await api('/api/monitor/controller-history',days===1?{epoch}:{epoch,period},signal);
     if(v.epoch!==epoch||!Number.isSafeInteger(v.report?.at)||!Array.isArray(v.report.events)||v.report.events.length>(days===1?1024:4096))throw Error();
     journal={...v.report,days};
    }catch{journal=null}
    if(!active()||session.role!=='owner')return;
   }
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
    if(reports.length||journal)drawTimeline(reports,missing||signal.aborted,sites,control,journal);
    else feedback.textContent=t('Журналы недоступны. Проверьте версии панелей и время на роутерах.','History unavailable. Check panel versions and router clocks.');
    timelineTimer=setTimeout(()=>{clearTimeline();if(root?.isConnected)$('#topo-history-status').textContent=t('Обновите сравнение.','Refresh the comparison.')},60000);
   }
  }
 }

 function tick(){
  if(!root?.isConnected)return;
  const ts=data.tailscale,now=performance.now();
  if(epoch!==ts.monitor_epoch||!ts.online){
   clearAgent();
   if(epoch!==ts.monitor_epoch)clearTimeline();
   select('');samples.clear();epoch=ts.monitor_epoch;offset=0;
   clearRemote();
  }
  drawRemote();
  if(!probeMembershipValid())clearRemote(false,t('Список узлов изменился. Найдите панели заново.','Node list changed. Find panels again.'));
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
  markDirections(tree,key(ts.self));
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
  $('#topo-period').onchange=clearTimeline;
  if($('#topo-vps'))$('#topo-vps').onchange=clearTimeline;
  if($('#topo-agent')){
   const file=$('#topo-agent-file');
   $('#topo-agent-pick').onclick=()=>file.click();
   file.onchange=()=>{const item=file.files?.[0];file.value='';readAgent(item)};
   $('#topo-agent').ontoggle=()=>{if(!$('#topo-agent')?.open)clearAgent()};
  }
  if($('#topo-remote')){
   $('#topo-find').onclick=()=>readRemote(true);
   $('#topo-read').onclick=()=>readRemote(false);
   $('#topo-source').onchange=()=>clearRemote(true);
   $('#topo-a').onchange=$('#topo-b').onchange=()=>clearRemote(true);
   $('#topo-check').onclick=()=>comparePair();
   $('#topo-test-pair').onclick=()=>comparePair(true);
   $('#topo-observers').onchange=$('#topo-target').onchange=()=>clearRemote(true);
   $('#topo-probe').onclick=probeGroup;
   $('#topo-cancel').onclick=()=>clearRemote(true,t('Проверка остановлена.','Test stopped.'));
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
