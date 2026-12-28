'use strict';

const troublePanel=(function(){
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 let active=null;
 const epoch=()=>data?.tailscale?.monitor_epoch;
 const reset=()=>{active?.abort();active=null};
 const view=()=>`
 <section id="traffic-check" class="surface" aria-labelledby="traffic-heading">
  <h2 id="traffic-heading">${uiText('Проверка маршрута')}</h2>
  <form id="traffic-form" autocomplete="off">
   <div class="tr-fields">
    <label>${t('Откуда','Source')}<select id="traffic-source" name="source"><option value="router">${t('Этот роутер','This router')}</option></select></label>
    <label>${t('Домен или IP-адрес','Domain or IP address')}<input id="traffic-destination" name="destination" placeholder="example.org" required maxlength="254" spellcheck="false" autocapitalize="off"></label>
    <label>${t('Протокол','Protocol')}<select name="protocol"><option value="tcp">TCP</option><option value="udp">UDP</option></select></label>
    <label>${t('Порт','Port')}<input name="port" type="number" inputmode="numeric" min="1" max="65535" step="1" required value="443"></label>
   </div>
   <div id="tr-inventory" class="muted small"></div>
   <p class="muted small">${t('Для домена роутер запросит адреса по DNS. Порт и протокол нужны для проверки правил. Подключения к сайту не будет.','The router resolves domain names using DNS. Protocol and port are used to check rules. No connection is made to the site.')}</p>
   <button id="traffic-run" class="primary" type="submit">${t('Проверить маршрут','Check route')}</button>
  </form>
  <div id="traffic-output" role="status"></div>
 </section>
 <section class="surface" id="insight" aria-labelledby="insight-heading">
  <h2 id="insight-heading">${t('Ответ сайта HTTPS','HTTPS site response')}</h2>
  <form id="insight-form" autocomplete="off">
   <label>${t('Домен','Domain')}<input id="insight-site" placeholder="example.org" maxlength="253" required autocapitalize="off" spellcheck="false"></label>
   <button id="insight-run" type="submit">${t('Подключиться','Connect')}</button>
  </form>
  <p class="muted small">${t('Роутер отправит один запрос HEAD на порт 443. Страница не скачивается. У клиента в локальной сети может быть другой путь.','The router sends one HEAD request on port 443 without downloading the page. A LAN client may use a different path.')}</p>
  <div id="insight-result" role="status"></div>
 </section>
 ${session.role==='owner'?fleetPathView():''}
 <section class="surface" id="insight-history" aria-labelledby="insight-history-heading">
  <div class="section-heading"><h2 id="insight-history-heading">${t('Нагрузка и сетевые правила','Load and network rules')}</h2>
  <div class="actions"><select id="insight-period" aria-label="${t('Период','Period')}"><option value="hour">${t('Час','Hour')}</option><option value="day">${t('Сутки','Day')}</option><option value="week">${t('Неделя','Week')}</option></select>
  <button type="button" id="insight-refresh">${t('Показать историю','Show history')}</button></div></div>
  <div id="insight-log" role="status"></div>
 </section>
 <section id="coexistence" class="surface" aria-labelledby="coexist-heading">
  <div class="section-heading"><h2 id="coexist-heading">${uiText('Центр устранения проблем')}</h2>
   <button type="button" id="coexist-check">${t('Проверить совместимость','Check compatibility')}</button>
  </div>
  <p class="muted small">${t('Проверка пересечений подсетей, приоритетов, меток и правил сетевых служб. Настройки и файлы служб сохраняются.','Check overlapping subnets, priorities, marks and network service rules. Service files and settings stay unchanged.')}</p>
  <div id="coexist-output" role="status"></div>
  <div class="actions tr-links"><a href="#routing">${uiText('Карта маршрутов')}</a><a href="#admin">${t('Headscale · Проверка сети','Headscale · Network checks')}</a><button type="button" class="link-button" id="tr-hook">${uiText('Обновление правил сети')}</button></div>
 </section>`;
 function describe(x){
  const kinds={direct:t('Основная сеть','Regular network'),lan:t('Локальная сеть','Local network'),exit:'Exit Node',other:t('Другой интерфейс','Other interface'),tailscale:'Tailscale'};
  const access={allowed:t('Разрешено правилами LAN','Allowed by LAN rules'),denied:t('Ограничено правилами LAN','Restricted by LAN rules'),router:t('Запрос с роутера','From the router'),unknown:t('Доступ через LAN не подтверждён','LAN access unconfirmed')};
  const notes={
   lookup:t('Нет ответа от таблицы маршрутизации.','No route lookup result.'),
   offline:t('Клиент отключён. Проверьте подключение.','Client offline. Check its connection.'),
   ipv6:t('У клиента нет исходного IPv6 для проверки.','No client IPv6 address for the lookup.'),
   limited:t('Доступна только часть данных.','Incomplete data.'),
   overlap:t('Адрес есть и в локальной таблице, и в Tailscale.','Both the local table and Tailscale cover this address.'),
   zerotier:t('Сверьте длины префиксов ZeroTier и Tailscale на карте маршрутов.','Compare the ZeroTier and Tailscale prefix lengths on the route map.'),
   policy_unknown:t('Не удалось однозначно определить маршрут политики. Проверьте доступность её подключений.','No unique policy route was found. Check the connections assigned to this policy.'),
   policy_differs:t('У политики и маршрута без метки разные пути. Проверьте приоритеты подключений и правила маркировки.','The policy and unmarked lookup differ. Check connection priority and packet marking rules.'),
   multiple:t('Подсеть объявляют несколько узлов. Возможен резерв.','More than one router offers this subnet. This may provide redundancy.'),
   not_accepted:t('Приём маршрутов отключён.','Route acceptance is off.'),
   no_grant:t('В доступе устройств для этой подсети нет разрешения.','No device permission for this subnet.'),
   blocked:t('Правило доступа запрещает этот путь.','A device rule blocks this path.'),
   port:t('Проверьте разрешённые порты и протоколы.','Check allowed ports and protocols.'),
   schedule:t('Сейчас доступ закрыт по расписанию.','Access is outside the schedule.'),
   other_path:t('В таблице ядра выбран другой путь.','Kernel lookup selected a different path.'),
   peer_offline:t('Удалённый узел не в сети.','The remote node is offline.'),
   exit:t('Выбран Exit Node.','An exit node is selected.'),
   candidate:t('Узел найден по списку адресов. Основной маршрут не подтверждён.','Candidate from allowed addresses. The primary route is unconfirmed.'),
   not_installed:t('Префикс не найден в таблице 52.','No matching prefix in table 52.')
  };
  const lookup={forward:t('По источнику и входному интерфейсу','Source and inbound interface'),local:t('От роутера','From router')};
  const label=(title,value)=>value?`<div><dt>${title}</dt><dd>${E(value)}</dd></div>`:'';
  const lines=x.paths.map((p,i)=>{
   const note=[...new Set(p.notes||[])].filter(n=>Object.hasOwn(notes,n)).map(n=>notes[n]);
   const path=[p.dev,p.gateway,p.table&&t('таблица ','table ')+p.table].filter(Boolean).join(' · ');
   const policy=[p.policy,p.policy_table&&t('таблица ','table ')+p.policy_table].filter(Boolean).join(' · ');
   const choice=[p.policy_prefix,p.policy_dev,p.policy_gateway,p.policy_provider].filter(Boolean).join(' · ');
   const wan=p.provider||(['direct','other'].includes(p.kind)?t('Не удалось сопоставить интерфейс с подключением','Interface could not be matched to a connection'):'');
   return `<article class="tr-result"><details ${i?'':'open'}>
    <summary><b>${E(p.ip)}</b> <span class="status-badge ${p.access==='denied'?'warn':''}">${E(kinds[p.kind]||t('Не определено','Undetermined'))}</span> ${p.access==='denied'?E(access.denied):''}</summary>
    <div class="tr-hops" aria-label="${t('Расчётный путь','Expected path')}">${[x.source==='router'?t('Этот роутер','This router'):x.source,p.policy,p.dev,p.peer||p.gateway||p.provider,p.ip].filter(Boolean).map(s=>'<span>'+E(s)+'</span>').join('')}</div>
    <p class="muted small">${t('Путь по таблицам маршрутизации. Ответы подтверждают обмен с IP, но не каждый переход.','Path from routing tables. Replies confirm traffic with the IP, not each hop.')}</p>
    <dl>${label(t('Маршрут ядра','Kernel route'),path||'—')}${label(t('Проверка','Lookup'),lookup[p.lookup])}
    ${x.source==='router'?'':label(t('Соединения клиента с этим IP','Client connections to this IP'),p.observed?(p.observed.connections+' · '+t('с ответом ','with replies ')+p.observed.replies+(p.observed.partial?t(' (частичные данные)',' (partial)'):'')):t('Нет доступа к таблице соединений','Connection table unavailable'))}
    ${label(t('Подключение провайдера','WAN connection'),wan)}
    ${label(t('Политика клиента','Client policy'),policy|| (x.source!=='router'?t('По умолчанию или не указана','Default or unspecified'):''))}
    ${label(t('Маршрут политики','Policy route'),choice)}
    ${label(t('Подсеть Tailscale','Tailscale subnet'),p.prefix)}${label(t('Узел Tailscale','Tailscale node'),p.peer)}
    ${label(t('Доступ','Access'),access[p.access])}</dl>
    ${note.length?`<p class="note">${note.map(E).join(' ')}</p>`:''}</details></article>`;
  }).join('');
  return `<p class="muted small">${date(x.checked_at)} · ${E(x.destination)} · ${E(x.protocol.toUpperCase())} ${E(x.port)} · ${t('Адресов','Addresses')} ${x.paths.length}/${E(x.resolved)}</p>
   ${lines}<p class="muted small">${t('Маршрут ядра проверен без меток. Политика клиента, фильтры, DNS на устройстве и правила Headscale могут изменить результат.','Kernel lookup excludes packet marks. Client policy, filters, device DNS and Headscale rules may change the result.')}</p>
   <div class="actions tr-links"><a href="#lan-access">${uiText('Доступ устройств')}</a><a href="#routing">${uiText('Карта маршрутов')}</a><a href="#exit">${uiText('Выход в интернет')}</a></div>`;
 }

 function report(x){
  const {components,effects,overlay_prefixes:prefixes,findings:f,unread}=x.sample.data;
  const items=[];
  function add(test,body,page,label){
   if(test)items.push(`<li>${E(body)} <a href="#${page}">${E(label||pages[page])}</a></li>`);
  }
  add(f['overlay-overlap'],t('Подсети Tailscale пересекаются с ZeroTier. Проверьте источник.','Tailscale subnets overlap ZeroTier. Review the source.')+(prefixes?.length?' '+prefixes.join(', '):''),'routing');
  add(f['local-overlap'],t('Удалённая сеть пересекается с локальной. Сверьте маски.','A remote subnet overlaps the LAN. Compare prefix lengths.'),'routing');
  add(f.duplicate,t('Один маршрут виден через несколько узлов. Это может быть резерв.','More than one node advertises a route. This can be intentional failover.'),'routing');
  const prio=['66','67','69','70'].filter(p=>f['priority-'+p]).join(', ');
  add(prio,t('Другие правила используют приоритет панели','Another rule shares panel priority')+' '+prio+'. '+t('Сверьте порядок обработки.','Review rule order.'),'lan-access');
  add(f.missing,t('В ядре отсутствует часть сохранённых правил панели. Сверьте доступ устройств.','Some saved panel rules are missing from the kernel. Check device access.'),'lan-access');
  add(f['bypass-mark']||f['exit-mark'],t('Более раннее или равноприоритетное правило может изменить путь отмеченных пакетов.','An earlier or equal priority rule may redirect marked packets.')+' '+(f['bypass-mark']?'0x80000 ':'')+(f['exit-mark']?'0x5a000000':''),'routing');
  add(f.order,t('Общее правило стоит перед ограничением LAN или выхода. Проверьте цепочки.','A general rule precedes a LAN or exit restriction. Review chain order.'),'lan-access');
  add(f.dns,t('В правилах есть перенаправление порта 53. Проверьте, какой DNS получает запрос.','Port 53 is redirected in a rule. Check which DNS resolver receives queries.'),'monitor');
  add(f.tunnel,t('Есть перенаправление с интерфейса Tailscale. Проверьте условия правила.','A redirect names the Tailscale interface. Review its conditions.'),'routing');
  add(f.proxy,t('Есть правила TPROXY. Для подходящих пакетов путь может отличаться от таблицы ядра.','TPROXY rules can change the path for matching packets.'),'routing');
  const hook=data.policy_hook;
  if(hook?.state==='risk')items.unshift(`<li>${t('Обработчик обновления может задерживать сеть.','A refresh handler may delay networking.')} <button class="link-button" data-tr-fix>${hook.can_fix?t('Проверить исправление','Review fix'):uiText('Обновление правил сети')}</button></li>`);
  if(!data.tailscale.online)items.unshift(`<li>${t('Нет связи с Tailscale.','Tailscale is offline.')} <a href="#overview">${E(pages.overview)}</a></li>`);
  const evidence={hook:t('обработчик','hook'),service:t('скрипт запуска','startup script'),binary:t('файл программы','binary'),interface:t('интерфейс','interface'),route:t('маршрут','route'),running:t('процесс запущен','running process'),chain:t('правила','rules')};
  const tips={
   dns:t('Сверьте перенаправление DNS с настройками MagicDNS.','Compare DNS redirects with your MagicDNS settings.'),
   mark:t('Сверьте маски меток с правилами Tailscale и выхода в интернет.','Compare packet mark masks with the Tailscale and exit rules.'),
   proxy:t('Проверьте, на какие адреса и порты действует TPROXY.','Check which addresses and ports match TPROXY.'),
   tunnel:t('Проверьте условия перенаправления входящих пакетов Tailscale.','Check redirects for inbound Tailscale packets.'),
   redirect:t('Сверьте порты перенаправления и назначение трафика.','Review redirected ports and destinations.'),
   block:t('Проверьте, какие пакеты из Tailscale могут попасть под DROP или REJECT.','Check which incoming Tailscale packets may match DROP or REJECT.'),
   subnet:t('Сравните маски пересекающихся подсетей на карте маршрутов.','Compare overlapping prefix lengths on the route map.')
  };
  const rows=Object.entries({xkeen:'XKeen',xray:'Xray',zerotier:'ZeroTier',hydraroute:'HydraRoute Neo',neofit:'NeoFit',adguard:'AdGuard Home'}).map(([k,name])=>{
   const signs=(components[k]||[]).map(v=>evidence[v]).filter(Boolean);
   const actions=effects?.[k]||[];
   const extra=actions.filter(v=>['block','mark','redirect'].includes(v));
   const checks=actions.filter(v=>Object.hasOwn(tips,v)&&!extra.includes(v)).map(v=>tips[v]);
   if(extra.length)add(true,name+' · '+extra.map(v=>tips[v]).join(' '),'routing');
   return `<div><dt>${name}</dt><dd>${signs.length?E(signs.join(' · ')):t('Нет данных','No evidence')}${checks.length?`<div>${E(checks.join(' '))}</div>`:''}</dd></div>`;
  }).join('');
  return `<div class="tr-result">
   <h3>${t('Что проверить','Review')} · ${items.length}</h3>
   ${items.length?`<ul>${items.join('')}</ul>`:`<p>${t('В доступных данных пересечений не найдено.','No overlaps found in the available data.')}</p>`}
   ${unread.length?`<p class="note warn">${t('Неполная проверка. Нет данных','Incomplete check. Unavailable')} · ${E(unread.map(k=>({routes:t('маршруты','routes'),chains:t('часть цепочек','some chains'),ownership:t('записи панели','panel records')}[k]||k.replace(/^rules/,t('правила','rules')).replace(/-([46])$/,' IPv$1'))).join(', '))}</p>`:''}
   <dl>${rows}</dl>
   <p class="muted small">${t('Проверка','Checked')} ${date(x.sample.at)} · ${t('Маршруты','Routes')} ${date(x.route_at)}. ${t('Установка службы сама по себе не означает конфликт. Условия отдельных пакетов могут различаться.','An installed service alone does not mean a conflict. Actual packet conditions vary.')}</p>
   </div>`;
 }
 function fleetPathView(){
  return `<section class="surface" id="route-check-fleet">
   <div class="section-heading"><h2>${t('Путь с нескольких роутеров','Paths from multiple routers')}</h2>
   <button id="route-discover" type="button" class="secondary">${t('Загрузить роутеры','Load routers')}</button></div>
   <p class="muted small">${t('При загрузке панель проверит цепочки Exit Node. Активную проверку запускайте только на выбранных роутерах.','Loading routers checks Exit Node chains. Active tests run only on the routers you select.')}</p>
   <div role="status" id="route-cycles"></div>
   <form id="route-compare" hidden autocomplete="off">
    <div class="tr-fields">
     <label>${t('Что проверить','Check')}<select id="route-method"><option value="route">${t('Частную подсеть','Private subnet')}</option><option value="site">${t('Сайт по HTTPS','HTTPS site')}</option></select></label>
     <label>${t('Подсеть и её роутер','Subnet and router')}<select id="route-target"></select></label>
     <label hidden>${t('Домен','Domain')}<input id="route-host" placeholder="example.org" maxlength="253" spellcheck="false" autocapitalize="off"></label>
    </div>
    <p class="muted small" id="route-help"></p>
    <div id="route-sources"></div>
    <button class="primary" type="submit">${t('Сравнить пути','Compare paths')}</button>
   </form>
   <div id="route-proofs" role="status"></div>
  </section>`;
 }
 // Each node has at most one selected exit. Never infer an edge from an
 // overlapping advertisement or an unreachable managed panel.
 function exitCycles(edges){
  const done=new Set(),cycles=[];
  for(const id of edges.keys()){
   const chain=[],at=new Map();
   let next=id;
   while(edges.has(next)&&!done.has(next)){
    if(at.has(next)){cycles.push([...chain.slice(at.get(next)),next]);break}
    at.set(next,chain.length);chain.push(next);next=edges.get(next);
   }
   for(const item of chain)done.add(item);
  }
  return cycles;
 }
 function bindFleetPath(ctrl,current){
  const discover=$('#route-discover'),cycles=$('#route-cycles'),form=$('#route-compare'),method=$('#route-method'),target=$('#route-target'),host=$('#route-host'),sources=$('#route-sources'),proofs=$('#route-proofs'),go=$('button[type=submit]',form);
  let rows=[],destinations=[],realm='',self='',busy=false,expire,expireCycles,truncated=false;
  const title=r=>String(r.name||r.ip||r.id);
  const local=r=>r.id===self;
  const site=()=>method.value==='site';
  const live=()=>current()&&!ctrl.signal.aborted&&ctrl.epoch===epoch()&&session.role==='owner';
  const stale=t('Обновите список роутеров.','Reload the router list.');
  const missing=t('Нет ответа или прав. Проверьте версию панели и разрешения.','No response or permission. Check version and grants.');
  const signal=ms=>AbortSignal.any([ctrl.signal,AbortSignal.timeout(ms)]);
  const clear=()=>{clearTimeout(expire);proofs.replaceChildren()};
  ctrl.signal.addEventListener('abort',()=>{clearTimeout(expire);clearTimeout(expireCycles)},{once:true});
  async function collect(input,check){
   // Keep the initiating router first, even when a peer replies faster.
   const out=new Map(input.map(row=>[row.id,null]));
   let i=0;
   async function worker(){
    while(i<input.length&&live()){
     const row=input[i++];
     try{out.set(row.id,await check(row))}catch{out.set(row.id,null)}
    }
   }
   await Promise.all([worker(),worker()]);
   return out;
  }
  function controls(lock){
   busy=lock;discover.disabled=lock;
   for(const f of form.elements)f.disabled=lock;
   if(!lock){go.disabled=!site()&&!target.options.length;host.disabled=!site();target.disabled=site()}
  }
  const eligible=r=>local(r)||(site()?r.extras?.probe===true:r.extras?.topology===true&&r.extras?.activePath===true);
  function select(){
   clear();
   host.closest('label').hidden=!site();host.required=site();target.closest('label').hidden=site();
   if(site()&&!host.value)host.value=$('#insight-site').value;
   const hint=site()?t('Требуется разрешение на проверку сайтов. Панели получат домен и отправят HEAD без перехода по ссылкам.','Requires website checks permission. Selected panels receive the domain and send HEAD without following redirects.'):
    destinations.length?t('Требуются топология и активные проверки. Ping получает только узел Tailscale. Для первого адреса подсети проверяется таблица ядра без запроса устройству.','Requires topology and active checks. Only the Tailscale peer receives a ping. The kernel looks up a sample address without contacting a device.'):
    t('Нет активных частных подсетей других узлов.','No active private subnets from other peers.');
   $('#route-help').textContent=hint+(!site()&&truncated?t(' Показаны первые 1024 подсети.',' Showing the first 1,024 subnets.'):'');
   sources.innerHTML=rows.map((r,i)=>eligible(r)?`<label class="check-row"><input type="checkbox" value="${i}" ${local(r)?'checked':''}><span>${E(title(r))} · ${E(r.ip||'')}</span></label>`:'').join('');
   controls(false);
  }
  function loadTargets(){
   const opts=[],seen=new Set();truncated=false;
   for(const peer of data.tailscale.peers||[]){
    if(!peer.Online||peer.Expired||!peer.ID)continue;
    for(const prefix of peer.PrimaryRoutes||[]){
     if(typeof prefix!=='string')continue;
     const [net,len]=prefix.split('/');
     if(!(/^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(net)||/^f[cd]/i.test(net)&&net.includes(':')&&Number(len)>=48&&!/^fd7a:115c:a1e0:/i.test(net)))continue;
     if(seen.has(prefix))continue;
     if(opts.length>=1024){truncated=true;break}
     seen.add(prefix);
     opts.push({prefix,target:peer.ID,label:prefix+' · '+String(peer.HostName||peer.ID)});
    }
   }
   destinations=opts.sort((a,b)=>a.label.localeCompare(b.label));
   target.replaceChildren(...destinations.map((x,i)=>new Option(x.label,String(i))));
  }
  // A dashboard refresh can re-bind this same form in a new tailnet.
  // Never reuse peer names, host input, selected routers or pending UI.
  form.hidden=true;host.value='';target.replaceChildren();sources.replaceChildren();
  cycles.replaceChildren();clear();controls(false);
  discover.textContent=t('Загрузить роутеры','Load routers');
  discover.onclick=async()=>{
   if(!live()||busy)return;
   clear();clearTimeout(expireCycles);controls(true);form.hidden=true;cycles.textContent=t('Проверяю маршрутизаторы…','Checking routers…');
   try{
    const v=await api('/api/fleet',undefined,signal(45000));
    if(!live())return;
    if(!v.ready||!v.realm||v.self?.id!==data.tailscale.self.ID||!Array.isArray(v.peers))throw Error();
    self=v.self.id;realm=v.realm;
    const available=[v.self,...v.peers.filter(r=>r.status==='ready'&&r.online&&r.role==='admin')];
    rows=available.slice(0,8);
    const settings=await collect(rows,async r=>{
     const x=await api('/api/fleet-control',{source:r.id,realm},signal(25000));
     if(x.source!==r.id||x.pending!==null||typeof x.network?.settings?.exit_node!=='string')return null;
     return x.network.settings;
    });
    if(!live())return;
    const names=new Map(rows.map(r=>[r.id,title(r)])),edges=new Map();
    for(const [id,p] of settings)if(p?.exit_node)edges.set(id,p.exit_node);
    const loops=exitCycles(edges),checked=[...settings.values()].filter(Boolean).length;
    const partial=checked<available.length||v.truncated||v.peers.some(r=>r.status!=='ready'||r.role!=='admin')||[...edges.values()].some(id=>!settings.get(id));
    const status=t('Проверено настроек Exit Node','Exit Node settings checked')+' · '+checked+' / '+available.length;
    cycles.innerHTML=`<p>${E(status)}. ${partial?t('Часть путей недоступна для проверки.','Some paths could not be checked.'):''}</p>`+
     (loops.length?loops.map(chain=>`<p class="note warn">${t('Цикл в настройках Exit Node','Exit Node configuration cycle')} · ${E(chain.map(id=>names.get(id)||id).join(' → '))}. ${t('Проверьте выбранный выход каждого участника.','Review each selected exit.')}</p>`).join(''):
      checked?`<p class="muted small">${t('В проверенных цепочках циклов не найдено.','No cycles detected in checked chains.')}</p>`:'');
    expireCycles=setTimeout(()=>{if(live())cycles.textContent=t('Данные о цепочках Exit Node устарели. Обновите список роутеров.','Exit Node data expired. Reload the routers.')},60000);
    loadTargets();method.value=destinations.length?'route':'site';select();form.hidden=false;
    discover.textContent=t('Обновить','Refresh');
   }catch{if(live())cycles.textContent=missing}
   finally{if(live())controls(false)}
  };
  method.onchange=select;
  target.onchange=sources.onchange=host.oninput=clear;
  form.onsubmit=async e=>{
   e.preventDefault();if(!live()||busy)return;
   clear();
   const selected=$$('input:checked',sources).map(el=>rows[Number(el.value)]).filter(r=>r&&eligible(r));
   if(!selected.length){proofs.textContent=t('Выберите роутер.','Select a router.');return}
   const domain=host.value.trim().toLowerCase(),dst=destinations[Number(target.value)];
   if(site()&&!/^[a-z0-9.-]+\.[a-z0-9-]+$/.test(domain)){proofs.textContent=t('Введите домен без пути и протокола.','Enter a domain without protocol or path.');return}
   if(!site()&&!dst){proofs.textContent=stale;return}
   controls(true);proofs.textContent=t('Проверяю пути…','Checking paths…');
   try{
    const result=await collect(selected,async r=>{
     const params=site()?{action:'head',host:domain}:{action:'route',target:dst.target,prefix:dst.prefix};
     const v=await api('/api/fleet-extra',{source:r.id,realm,kind:site()?'probe':'topology',params},signal(18000));
     if(site()&&(!['dns','tcp','restricted','tls','http','done'].includes(v.stage)||v.stage==='done'&&(!Number.isInteger(v.status)||v.status<100||v.status>599)||[v.ip,v.route,v.primary,v.cause].some(x=>x!=null&&(typeof x!=='string'||x.length>255))))return null;
     if(!site()&&(v.epoch!==ctrl.epoch||v.from!==r.id||v.to!==dst.target||v.prefix!==dst.prefix||!v.at))return null;
     return v;
    });
    if(!live())return;
    const label={tunnel:t('Через Tailscale','Via Tailscale'),other:t('Выбран другой интерфейс','Another interface wins'),disabled:t('Приём маршрутов выключен','Route acceptance disabled'),absent:t('Узел не подтверждает маршрут','Route not confirmed by node'),overlap:t('Другой или более точный маршрут','Different or more specific route'),egress:t('Пакет выходит из туннеля','Packet leaves the tunnel'),hairpin:t('Возможная петля. Путь из туннеля возвращается в тот же туннель. Проверьте объявления и приоритеты.','Possible loop. Traffic arriving on the tunnel would exit through the same tunnel. Check advertisements and priorities.'),unknown:t('Нет подтверждения пути','Path unconfirmed')};
    const values=selected.map(r=>{
     const v=result.get(r.id);
     if(!v)return [title(r),'—',missing];
     if(site()){
      const status=v.stage==='done'&&Number.isInteger(v.status)?'HTTP '+v.status:String(v.stage||'—').toUpperCase();
      return [title(r),[v.ip,v.route,v.primary].filter(Boolean).join(' · ')||'—',[status,siteCauseText(v.cause)].filter(Boolean).join(' · ')];
     }
     const ping=r.id===dst.target?t('На входе','Ingress'):v.ping?.state==='ok'&&Number.isFinite(v.ping.ms)?v.ping.ms.toFixed(1)+t(' мс',' ms')+' · '+(v.ping.path||'—'):v.ping?.state==='timeout'?t('Нет ответа','Timed out'):'—';
     return [title(r),[v.witness,ping].filter(Boolean).join(' · '),Object.hasOwn(label,v.lookup)?label[v.lookup]:missing];
    });
    const details=site()?t('Ответы относятся к корню сайта. Разные адреса могут быть результатом работы CDN.','Results cover the website root. A CDN can return different addresses.'):t('Ping проверяет связь с роутером. Доступность устройств за ним проверяйте отдельно.','The check tests the router path. Check devices behind it separately.');
    proofs.innerHTML=`<div class="tr-result"><h3>${E(site()?domain:dst.label)}</h3><div class="table-wrap"><table class="table"><thead><tr><th>${t('Роутер','Router')}</th><th>${site()?t('Адрес и путь','Address and path'):t('Адрес проверки и ping узла','Sample and peer ping')}</th><th>${t('Результат','Result')}</th></tr></thead><tbody>${values.map(c=>'<tr>'+c.map(v=>'<td>'+E(v)+'</td>').join('')+'</tr>').join('')}</tbody></table></div><p class="muted small">${details}</p></div>`;
    expire=setTimeout(()=>{if(live())proofs.textContent=t('Снимок устарел. Повторите проверку.','Snapshot expired. Check again.')},60000);
   }finally{if(live())controls(false)}
  };
 }
 function siteCauseText(code){
  const messages={
   dns_missing:t('DNS сообщает, что имени нет. Проверьте написание домена и фильтры DNS.','DNS reports that the name is missing. Check the spelling and DNS filters.'),
   dns_temporary:t('Временная ошибка DNS. Проверьте доступность настроенного DNS-сервера.','Temporary DNS failure. Check the configured resolver.'),
   dns_empty:t('DNS не вернул записей A или AAAA.','DNS returned no A or AAAA records.'),
   dns_private:t('DNS вернул непубличный адрес. Проверьте локальные перенаправления и фильтры.','DNS returned a non-public address. Check local rewrites and filters.'),
   dns_limit:t('DNS вернул больше 64 адресов. Проверка остановлена.','DNS returned over 64 addresses. Check stopped.'),
   timeout:t('Истекло время ожидания. Сравните результат с другим роутером.','The request timed out. Compare with another router.'),
   unreachable:t('Система сообщает о недоступности сети или узла. Проверьте маршрут и шлюз.','Host or network unreachable. Review the route and gateway.'),
   refused:t('Соединение отклонено. Проверьте службу HTTPS и правила порта 443.','Connection refused. Check the HTTPS service and port 443 policy.'),
   reset:t('Соединение сброшено. Сравните путь через другого провайдера.','Connection reset. Compare via a second provider.'),
   closed:t('Соединение закрыто до завершения обмена.','Connection closed before the exchange completed.'),
   policy:t('Система запретила подключение. Проверьте локальные правила доступа.','The system denied the connection. Review local access rules.'),
   cert_time:t('Срок сертификата не соответствует часам роутера. Сверьте дату и время.','Certificate validity does not match the router clock. Verify date and time.'),
   cert_name:t('Имя сайта не совпадает с сертификатом. Проверьте DNS и перенаправления.','Certificate name mismatch. Check DNS and redirects.'),
   cert_authority:t('Центр сертификации не распознан. Проверьте цепочку доверия.','Unknown certificate authority. Check the trust chain.'),
   auth:t('Сервер запрашивает авторизацию.','Authentication requested.'),
   forbidden:t('Сервер ограничил доступ. Проверьте условия доступа сайта.','The server refused this request. Check site access requirements.'),
   missing_path:t('На сайте нет запрошенного пути /.','The site has no resource at /.'),
   head_unsupported:t('Сайт не поддерживает проверку HEAD. Открытие в браузере может работать.','HEAD is unsupported. Browser access may still work.'),
   rate_limit:t('Сервер ограничил частоту запросов. Повторите позже.','The server rate-limited the request. Retry later.'),
   legal:t('Сервер сообщил об ограничении доступа по правовым причинам.','The server reported a legal restriction.'),
   server:t('Сайт или его шлюз вернул ошибку сервера.','The site or its gateway returned a server error.'),
   redirect:t('Сайт вернул перенаправление. Следующий адрес не запрашивался.','The site redirected the request. The next address was not contacted.')
  };
  return Object.hasOwn(messages,code)?messages[code]:'';
 }
 function siteResult(x){
  const v=x.test,labels={dns:t('Нет ответа DNS','DNS failed'),restricted:t('Нужен публичный сайт вне сети роутера','Use a public site outside the router network'),tcp:t('Нет соединения TCP','TCP connection failed'),tls:t('Не удалось проверить TLS','TLS handshake failed'),http:t('Сайт не ответил по HTTP','No HTTP response'),done:'HTTP '+v.status};
  const ms=n=>n+t(' мс',' ms');
  const stages=[['dns_ms','DNS'],['tcp_ms','TCP'],['tls_ms','TLS'],['reply_ms',t('Ответ','Response')]];
  const delays=stages.filter(([key])=>Number.isFinite(v[key]));
  const tips=[];
  if(siteCauseText(v.cause))tips.push(siteCauseText(v.cause));
  if(v.first_cause!==v.cause&&siteCauseText(v.first_cause))tips.push(t('Первая попытка. ','First attempt. ')+siteCauseText(v.first_cause));
  if(v.attempts===2)tips.push(t('Повтор после сбоя на этапе ','Retried after a failure at ')+String(v.first_stage||'').toUpperCase()+'.');
  if(v.certificate_error)tips.push(t('Сертификат не прошёл проверку.','Certificate verification failed.'));
  if(v.provider)tips.push(t('Подключение по таблице маршрутов','Connection via route lookup')+' · '+v.provider);
  if(v.primary)tips.push(t('Активный маршрут Tailscale по данным клиента','Active route reported by Tailscale')+' · '+v.primary+' · '+v.prefix);
  if(v.ambiguous)tips.push(t('Несколько узлов сообщают об одном маршруте.','Multiple peers report the same route.'));
  if(v.route&&v.source_dev&&v.route!==v.source_dev)tips.push(t('Интерфейс исходного адреса отличается от маршрута. Сверьте политику, VPN и правила переадресации.','Source and route interfaces differ. Review policy, VPN and forwarding rules.'));
  if(v.stage==='dns'||v.dns_ms>=500)tips.push(t('Сравните ответ DNS на роутере и на устройстве. Проверьте фильтры и доступность DNS.','Compare router and device DNS answers. Check filtering and resolver availability.'));
  if(v.stage==='tcp'||v.tcp_ms>=500)tips.push(t('Проверьте потери до узла, тип подключения и доступность порта 443.','Check packet loss, connection type and reachability of port 443.'));
  if(v.stage==='tls'||v.tls_ms>=500)tips.push(t('Сверьте время, цепочку сертификата и MTU пути.','Check the clock, certificate chain and path MTU.'));
  if(v.reply_ms>=1000||v.status>=500)tips.push(t('Сравните ответ того же сайта через другой роутер в разделе «Мои роутеры → Сверка сети».','Compare this site on another router under My routers → Network checks.'));
  const slow=delays.filter(([k])=>v[k]>=(k==='reply_ms'?1000:500));
  return `<div class="tr-result">
   <h3>${E(labels[v.stage]||'—')}</h3>
   <p>${[v.source_dev,v.ip].filter(Boolean).map(E).join(' → ')}${v.route?' · '+t('Таблица маршрутов','Route lookup')+' '+E(v.route):''}</p>
   <dl>${delays.map(([key,title])=>`<div><dt>${title}</dt><dd>${E(ms(v[key]))}</dd></div>`).join('')}</dl>
   ${tips.length?'<ul data-site-advice>'+tips.map(item=>'<li>'+E(item)+'</li>').join('')+'</ul>':''}
   ${slow.length?`<p class="note warn">${t('Долгое ожидание','Slow stages')} · ${slow.map(([,label])=>label).join(', ')}</p>`:''}
   <p class="muted small">${t('Интерфейс определён по исходному адресу. Прозрачный прокси может изменить дальнейший путь. Задержка ответа не измеряет скорость загрузки.','The source address identifies the interface. A transparent proxy may change the onward path. Response time does not measure download speed.')}</p></div>`;
 }
 function incidentContext(event){
  const w=event.before,lines=[];
  if(event.wan_known>0){
   lines.push(t('Подключено внешних интерфейсов по данным роутера','Connected uplinks reported by the router')+' · '+Number(event.wan_up||0)+' / '+Number(event.wan_known));
   if(event.wan_lost>0)lines.push(event.wan_up>0?t('Часть подключений сохранилась. Проверьте переход на резервного провайдера.','Some uplinks stayed connected. Check provider failover.'):
    t('Все наблюдаемые интерфейсы отключены. Начните с проверки WAN.','All observed uplinks were down. Check WAN first.'));
  }
  if(w?.samples>0){
   lines.push(t('Замеров до обрыва','Samples before disconnect')+' · '+Number(w.samples));
   if(w.probes>0){
    lines.push(t('Без ответа на проверку узлов','Unanswered peer probes')+' · '+Number(w.missed)+' / '+Number(w.probes));
    if(w.probes>=3&&w.missed*2>=w.probes)lines.push(t('Ещё до обрыва терялась связь с наблюдаемыми узлами. Сравните их доступность и пути Direct / DERP.','Peer probes were already failing before the drop. Compare peer reachability and Direct / DERP paths.'));
   }
   const warnings=[['loaded','CPU ≥ 90 %'],['low_ram','RAM ≥ 90 %'],['hot','≥ 85 °C']].filter(([key])=>w[key]>0);
   if(warnings.length)lines.push(t('Превышения до обрыва','Prior threshold crossings')+' · '+warnings.map(([key,label])=>label+' × '+Number(w[key])).join(', '));
  }
  if(event.recovered>event.at)lines.push(t('До следующего замера в сети','Until next online sample')+' · '+Number(event.recovered-event.at)+' '+t('с','s'));
  return lines.length?'<p class="muted small">'+lines.map(E).join('<br>')+'</p>':'';
 }
 function disconnectEvidence(events,older,saved){
  if(!Array.isArray(events))return '';
  const reason={
   stopped:t('Клиенту задана остановка. Проверьте управление службой.','The client was instructed to stop. Check service controls.'),
   login:t('Нужны вход или одобрение устройства. Проверьте авторизацию.','Sign-in or device approval required. Check authentication.'),
   expired:t('Ключ истёк. Проверьте срок действия и часы роутера.','Key expired. Check its expiry and the router clock.'),
   process:t('Сменился процесс tailscaled. Проверьте журнал перезапусков.','The tailscaled process changed. Check restart logs.'),
   starting:t('Клиент запускался. Проверьте журнал службы.','The client was starting. Check service logs.'),
   uplink:t('Одновременно отключились внешние интерфейсы. Проверьте WAN и резервирование.','Uplinks disconnected at the same time. Check WAN and failover.'),
   dns:t('В предупреждении клиента указан DNS. Проверьте разрешение имён.','The client mentioned DNS in a warning. Check name resolution.'),
   derp:t('В предупреждении клиента указан DERP. Проверьте доступ к ретрансляторам.','The client mentioned DERP in a warning. Check relay reachability.'),
   ram:t('Мало свободной памяти. Проверьте системный журнал и процессы.','Low available memory. Check system logs and processes.'),
   cpu:t('Высокая загрузка CPU. Сверьте фоновые задачи.','High CPU usage. Review background work.'),
   temperature:t('Высокая температура. Проверьте охлаждение.','High temperature. Check cooling.'),
   unknown:t('Причина неизвестна. Сверьте журнал клиента и роутера в это время.','Cause unknown. Compare client and router logs at this time.')
  };
  function focus(event){
   const signs=event.signs;
   const classes=[
    ['stopped',t('Клиент остановлен','Client stopped')],['expired',t('Ключ истёк','Key expired')],
    ['login',t('Ожидание авторизации','Waiting for authentication')],
    ['uplink',event.wan_known>0&&event.wan_up===0?t('Все наблюдаемые WAN отключены','All observed WANs down'):null],
    ['process',t('Перезапуск клиента','Client restart')],['starting',t('Запуск службы','Service startup')],
    ['dns',t('Предупреждение DNS','DNS warning')],['derp',t('Предупреждение DERP','DERP warning')],
    ['uplink',t('Потеря одного из каналов','WAN change')],['temperature',t('Нагрев','Heat')],
    ['ram',t('Память','Memory')],['cpu',t('Нагрузка CPU','CPU load')]];
   return classes.find(([key,label])=>label&&signs.includes(key))?.[1]||t('Нет явных признаков','No clear signs');
  }
  const rows=list=>list.map((event,i)=>{
    const outcome=event.recovered?t('Восстановлено','Recovered')+' · '+date(event.recovered):event.interrupted?t('Наблюдение прервано','Observation interrupted'):t('Восстановление не подтверждено','Recovery unconfirmed');
    return `<details ${i?'':'open'}><summary>${E(date(event.at))} · ${E(focus(event))} · ${E(outcome)}</summary>
     <ul>${event.signs.map(k=>{
      const metric=k==='uplink'?Number(event.wan_lost):k==='cpu'||k==='ram'?(Number(event[k])/100).toLocaleString(panelLanguage)+' %':k==='temperature'?(Number(event.temperature)/10).toLocaleString(panelLanguage)+' °C':'';
      return `<li>${metric?E(metric)+' · ':''}${E(Object.hasOwn(reason,k)?reason[k]:reason.unknown)}</li>`;
     }).join('')}</ul>${incidentContext(event)}</details>`;
   }).join('');
  const completed=events.filter(e=>!e.interrupted&&e.recovered>e.at);
  const duration=completed.reduce((sum,e)=>sum+e.recovered-e.at,0);
  const allDown=events.filter(e=>e.wan_known>0&&e.wan_up===0).length;
  const partial=events.filter(e=>e.wan_up>0&&e.wan_lost>0).length;
  const clues={};
  for(const event of events)for(const k of event.signs)if(k!=='unknown'&&Object.hasOwn(reason,k))clues[k]=(clues[k]||0)+1;
  const repeated=Object.entries(clues).filter(([,n])=>n>1).sort((a,b)=>b[1]-a[1]);
  return `<section data-disconnects><h3>${t('Возможные причины обрыва','Possible causes of disconnection')}</h3>
   <p class="muted small">${saved?t('Архив за 30 дней, до 128 обрывов.','30-day archive, up to 128 disconnects.'):t('До 32 обрывов с запуска панели.','Up to 32 disconnects since panel startup.')}
   ${t('Признаки в момент обрыва и до пяти предыдущих замеров помогают проверке, но не доказывают причину. Пропуски не считаются обрывом.','Signals at the transition and up to five preceding samples are clues only. Gaps do not count as outages.')}</p>
   ${events.length?`<p data-outage-summary>${t('До восстановления по замерам','Sampled time to recovery')} · ${duration} ${t('с','s')} (${completed.length}/${events.length}) · ${t('Все известные WAN отключены','All known uplinks down')} · ${allDown} · ${t('Потеря части WAN','Partial uplink loss')} · ${partial}</p>`:''}
   ${repeated.length?`<p data-repeated>${t('Частый признак за выбранный период','Frequent signal in selected period')} · ${repeated[0][1]} / ${events.length} · ${E(reason[repeated[0][0]])}</p>`:''}
   ${events.length?rows(events):t('Нет переходов с соседними замерами.','No transitions between adjacent samples.')}
   ${saved&&Array.isArray(older)&&older.length?`<details data-earlier><summary>${t('До выбранного периода','Earlier than selected period')} · ${older.length}</summary>${rows(older)}</details>`:''}</section>`;
 }
 function continuity(x){
  const u=x.outages,j=x.continuity,a=x.archive;
  if(!j||!u)return '';
  const path=k=>({direct:'Direct',derp:'DERP',relay:'Peer Relay'})[k]||'—';
  const lines=[
   u.samples?t('Минутных замеров вне сети','Offline samples')+' · '+u.offline+' / '+u.samples:t('Пока нет замеров связи','No connectivity samples yet'),
   t('Переходы в офлайн','Offline transitions')+' · '+u.drops+(u.last?' · '+date(u.last):''),
   t('Пропуски / ошибки чтения клиента','Gaps / client read errors')+' · '+u.gaps+' / '+u.invalid
  ];
  if(a?.enabled)lines.push(t('Из архива восстановлено замеров','Samples recovered from archive')+' · '+a.restored+' · '+t('Пропущено блоков','Skipped blocks')+' · '+a.skipped);
  if(a?.error)lines.push(t('Ошибка архива. Проверьте накопитель.','History archive error. Check storage.'));
  if(u.drops||u.invalid)lines.push(u.invalid?t('Проверьте журнал службы tailscaled и свободную память. Ошибка чтения сама по себе не подтверждает обрыв VPN.','Check the tailscaled log and free memory. A read error alone does not establish a VPN outage.'):t('Сопоставьте время обрыва с состоянием провайдера и журналом Tailscale.','Compare the outage time with provider status and the Tailscale log.'));
  const rate=n=>Number.isFinite(n)?(n*8/1e6).toLocaleString(panelLanguage,{maximumFractionDigits:2})+' '+t('Мбит/с','Mbps'):'—';
  function history(r){
   if(!r)return '';
   const hours=r.hours||[],max=Math.max(1,...hours.map(h=>h.peak));
   if(!hours.length&&!r.at)return '';
   return `<details class="wan-history"><summary>${t('Трафик','Traffic')} · ↓ ${rate(r.rx)} ↑ ${rate(r.tx)}</summary>
    <p class="muted small">${t('Средние значения по часовым интервалам с запуска панели. Пик за минуту. Снижение трафика может означать уменьшение спроса.','Hourly averages since startup with one-minute peaks. Lower demand can also reduce traffic.')}</p>
    ${hours.slice().reverse().map(h=>`<div><time>${E(date(h.at))}</time><meter min="0" max="${Number(max)}" value="${Number(h.peak)}" aria-label="${t('Пик','Peak')}"></meter>
    <span>↓ ${rate(h.rx)} ↑ ${rate(h.tx)} · ${t('пик','peak')} ${rate(h.peak)} · ${Math.round(h.seconds/60)} ${t('мин','min')}</span>
    ${h.drops?`<small>${t('Снижений вдвое','Halvings')} · ${Number(h.drops)} · CPU ≥90% × ${Number(h.cpu)} · RAM ≥90% × ${Number(h.ram)} · ≥85°C × ${Number(h.hot)}</small>`:''}</div>`).join('')}</details>`;
  }
  const providers=j.providers.map(r=>'<li>'+E(r.name)+' · '+t('Подключено','Connected')+' '+r.connected+' / '+r.samples+' · '+t('Обрывы','Drops')+' '+r.drops+(r.changed?' · '+t('Смена состояния','State changed')+' '+E(date(r.changed)):'')+history(r.rate)+'</li>').join('');
  const events=j.changes.map(r=>'<li>'+E(date(r.at))+' · '+E(r.name)+' · '+path(r.from)+' → '+path(r.to)+'</li>').join('');
  return '<section data-continuity><h3>'+t('Связь Tailscale','Tailscale connectivity')+'</h3><ul>'+lines.map(s=>'<li>'+E(s)+'</li>').join('')+'</ul>'+
   disconnectEvidence(x.disconnects,x.older_disconnects,a?.events)+
   '<h3>'+t('Внешние подключения','Uplinks')+'</h3><p class="muted small">'+t('Состояние интерфейсов по данным роутера с запуска панели. Доступность интернета проверьте запросом к сайту.','Interface state reported by the router since panel startup. Check internet reachability with a website test.')+'</p>'+
   (providers?'<ul>'+providers+'</ul>':t('Нет данных','No data'))+
   '<h3>'+t('Смена пути к узлам','Peer path changes')+' · '+j.changes.length+'</h3><p class="muted small">'+t('До 96 переходов между соседними минутными замерами активной связи с запуска панели.','Up to 96 changes between consecutive active samples one minute apart since startup.')+'</p>'+(events?'<ul>'+events+'</ul>':'')+'</section>';
 }
 function heatForecast(v){
  if(!v)return '';
  const text=v.state==='hot'?t('Уже достигнут порог внимания 85 °C.','Already at the 85 °C alert threshold.'):
   v.state==='rising'?t('При сохранении роста примерно через ','At this rate, 85 °C in about ')+v.minutes+t(' мин до 85 °C.',' minutes.')+' +'+v.rate.toLocaleString(panelLanguage)+t(' °C/мин.',' °C/min.'):
   v.state==='short'?t('Для оценки требуется 9 последовательных минутных замеров.','The estimate needs 9 consecutive minute samples.'):
   t('Нет устойчивого роста с выходом на 85 °C в ближайшие 30 минут.','No consistent rise towards 85 °C in the next 30 minutes.');
  return `<p data-heat-trend class="${['rising','hot'].includes(v.state)?'note warn':'muted small'}">${t('Тенденция','Trend')} · ${E(text)} ${t('Последних замеров','Recent samples')} · ${v.count}</p>`;
 }
 function insights(x){
  const r=x.resources,h=x.rules,deg=n=>Number.isFinite(n)?(n/10).toLocaleString(panelLanguage)+' °C':'—';
  const hints={heat:t('Температура достигала 85 °C. Проверьте охлаждение.','Temperature reached 85 °C. Check cooling.'),cpu:t('Загрузка процессора достигала 90 %. Проверьте фоновые задачи.','CPU reached 90%. Check background tasks.'),ram:t('Память была занята на 90 % или больше. Проверьте службы.','Memory use reached 90%. Check running services.'),delay:t('Средняя задержка до контрольного узла от 150 мс.','Average latency to the monitored peer reached 150 ms.'),loss:t('Часть проверок контрольного узла осталась без ответа.','Some monitored peer checks received no response.')};
  const temps=r.points.filter(Number.isFinite),min=Math.min(...temps)-10,span=Math.max(50,r.peak-min);
  const title=t('Температура процессора','CPU temperature'),note=t('Максимум за интервал','Maximum per interval');
  const chart=temps.length?`<p>${t('Последнее значение','Latest')} ${deg(r.latest)} · ${t('Средняя','Average')} ${deg(r.mean)} · ${t('Пик','Peak')} ${deg(r.peak)}</p>
  <svg class="thermal-bars" viewBox="0 0 600 90" preserveAspectRatio="none" role="img" aria-label="${title+' · '+note+' '+deg(r.peak)}">${r.points.map((value,i)=>{
    if(!Number.isFinite(value))return '';
    const size=600/r.points.length,height=(value-min)*82/span;
    return `<rect x="${size*i}" y="${88-height}" width="${size-2}" height="${height}"><title>${E(date(r.start+r.step*i))} · ${deg(value)}</title></rect>`;
  }).join('')}</svg>
  <div class="thermal-labels small muted"><span>${E(date(r.start))}</span><span>${E(date(r.start+r.step*r.points.length))}</span></div>
  <p class="muted small">${note} · ${r.step/60} ${t('мин. Пропуски означают отсутствие данных.','min. Gaps indicate missing samples.')}</p>`:`<p class="muted">${t('Нет показаний за этот период.','No temperature readings in this period.')}</p>`;
  const recent=(h.events??[]).filter(ev=>ev.at>=r.start).reverse();
  return `<div class="tr-result">
   <h3>${t('За последние 5 минут','Last 5 minutes')}</h3>
   ${r.hints.length?'<ul>'+r.hints.map(k=>'<li>'+E(hints[k])+'</li>').join('')+'</ul>':`<p>${r.samples?t('По доступным замерам признаков перегрузки нет.','No overload indicated by the available samples.'):t('Пока нет замеров.','No samples yet.')}</p>`}
   ${r.attempts?`<p>${t('Ответы узла','Peer replies')} · ${r.answers} / ${r.attempts}</p>`:''}
   <h3>${title}</h3>${chart}${heatForecast(r.trend)}
   ${x.daily?.length?`<details><summary>${t('Температура и нагрузка за 90 дней','Temperature and load over 90 days')} · ${x.daily.length}</summary>
    <p class="muted small">${t('Среднее и максимум за сутки по UTC. После перезапуска данные сохраняются при включённом архиве.','Average and peak per UTC day. Enable the archive to keep data across restarts.')}</p>
    <div class="table-wrap"><table class="table"><thead><tr><th>${t('Дата','Date')}</th><th>°C</th><th>CPU</th><th>RAM</th><th>${t('Замеры','Samples')}</th></tr></thead><tbody>
    ${x.daily.map(d=>{const pct=v=>Number.isFinite(v)?(v/100).toFixed(1)+'%':'—';return `<tr><td>${E(new Date(d.day*1000).toISOString().slice(0,10))}</td><td>${deg(d.temp)} / ${deg(d.peak)}</td><td>${pct(d.cpu)} / ${pct(d.busy)}</td><td>${pct(d.ram)} / ${pct(d.memory)}</td><td>${E(d.samples)}</td></tr>`}).join('')}</tbody></table></div></details>`:''}
   ${continuity(x)}
   ${h.check?`<h3>${t('Автопроверка Entware','Entware check')}</h3>
   <p>${t('Возможные пересечения','Potential overlaps')} · ${Object.values(h.check.findings||{}).filter(Boolean).length}
   ${h.check.partial?t(' · часть таблиц недоступна',' · partial data'):''}</p>
   ${Object.entries(h.check.effects||{}).map(([app,tags])=>`<p>${E(app)} · ${tags.map(k=>E(({mark:t('Метки','Marks'),dns:'DNS',proxy:'TPROXY',tunnel:t('Туннель','Tunnel'),redirect:t('Перенаправление','Redirect')})[k]||k)).join(', ')}</p>`).join('')}
   <p class="muted small">${t('Сверьте порядок и маски в проверке совместимости. Присутствие компонента само по себе не означает конфликт.','Review rule order and masks in the compatibility check. A detected component alone does not establish a conflict.')}</p>`:''}
   <h3>${t('Изменения правил','Rule changes')} · ${recent.length}</h3>
   <p class="muted small">${h.at?t('Последняя проверка','Last sample')+' '+E(date(h.at)):t('Ожидание первой проверки','Waiting for the first check')} · ${t('До 64 изменений с запуска панели. Интервал 5 минут. Краткие изменения могут не попасть в журнал.','Up to 64 changes since startup, sampled every 5 minutes. Brief changes may be missed.')}</p>
   ${recent.length?`<div class="table-wrap"><table class="table"><thead><tr><th>${t('Время','Time')}</th><th>${t('Таблица','Table')}</th><th>${t('Строки','Lines')}</th></tr></thead><tbody>${recent.map(row=>`<tr><td>${E(date(row.at))}</td><td>${E(row.table.replace(/^rules/,t('Правила','Rules')).replace(/-([46])$/,' IPv$1'))}</td><td>${row.from===row.to?t('Изменилось содержимое','Content changed'):E(row.from)+' → '+E(row.to)}${Object.entries(row.components||{}).map(([id,delta])=>' · '+E(id)+' '+(delta>0?'+':'')+E(delta)).join('')}</td></tr>`).join('')}</tbody></table></div>`:''}
  </div>`;
 }
 function errorText(e){
  const msg={
   invalid_source:t('Обновите список и выберите клиента с уникальным IPv4.','Reload and select a client with a unique IPv4.'),
   invalid_destination:t('Укажите домен без https:// и пути или IP-адрес.','Use an IP or a domain without https:// or a path.'),
   invalid_request:t('Проверьте поля и порт от 1 до 65535.','Check the fields and enter a port from 1 to 65535.'),
   dns:t('DNS роутера не вернул подходящих адресов.','Router DNS returned no usable addresses.'),
   busy:t('Дождитесь окончания другой проверки.','Wait for the other check to finish.'),
   unavailable:t('Нет данных клиента Tailscale. Проверьте подключение.','No Tailscale client data. Check the connection.'),
   changed:t('Настройки изменились. Повторите проверку.','Settings changed. Run the check again.')
  };
  return Object.hasOwn(msg,e.message)?msg[e.message]:e.message;
 }
 function observe(){
  if(active&&active.epoch!==epoch()){
   reset();
   if($('#traffic-form')){bind();$('#traffic-output').textContent=errorText(Error('changed'))}
  }
 }
 function bind(){
  reset();
  const controller=active=new AbortController(),owner=session;
  controller.epoch=epoch();
  const form=$('#traffic-form'),src=$('#traffic-source'),hint=$('#tr-inventory'),go=$('#traffic-run'),check=$('#coexist-check');
  const current=()=>active===controller&&owner===session&&form.isConnected&&page==='diagnostics';
  const output=$('#traffic-output'),box=$('#coexist-output');
  if(session.role==='owner'&&$('#route-check-fleet'))bindFleetPath(controller,current);
  const log=$('#insight-log'),period=$('#insight-period'),site=$('#insight-site'),reply=$('#insight-result'),connect=$('#insight-run'),hist=$('#insight-refresh');
  log.replaceChildren();reply.replaceChildren();connect.disabled=hist.disabled=false;period.disabled=false;
  let siteRevision=0;
  site.oninput=()=>{siteRevision++;reply.replaceChildren()};
  $('#insight-form').onsubmit=e=>{
   e.preventDefault();
   const rev=siteRevision;
   void run('/api/network-insights',{epoch:epoch(),site:site.value.trim(),period:period.value},reply,siteResult,()=>rev===siteRevision);
  };
  period.onchange=hist.onclick=()=>run('/api/network-insights',{epoch:epoch(),period:period.value},log,insights);
  output.replaceChildren();box.replaceChildren();hint.textContent='';
  src.options.length=1;
  let revision=0;
  form.oninput=form.onchange=()=>{revision++;output.replaceChildren()};
  go.disabled=check.disabled=false;
  async function inventory(){
   try{
    const clients=await api('/api/router-clients',undefined,AbortSignal.any([controller.signal,AbortSignal.timeout(12000)]));
    if(!current())return;
    const counts=new Map();
    for(const c of clients)if(c.ip)counts.set(c.ip,(counts.get(c.ip)||0)+1);
    const list=clients.filter(c=>c.ip&&c.bridge&&c.mac&&counts.get(c.ip)===1);
    list.sort((a,b)=>Number(b.online)-Number(a.online)||String(a.name).localeCompare(String(b.name)));
    for(const c of list)src.add(new Option([c.name,c.ip,!c.online&&t('не в сети','offline')].filter(Boolean).join(' · '),c.ip));
    if(!list.length)hint.textContent=t('Нет клиентов с уникальным IPv4 и сегментом LAN.','No clients with a unique IPv4 and LAN segment.');
   }catch{if(current())hint.textContent=t('Список LAN недоступен. Можно проверить путь от роутера.','LAN clients unavailable. You can check from the router.')}
  }
  if(epoch())void inventory();
  async function run(url,body,dest,format,validInput=()=>true){
   if(!current()||go.disabled||check.disabled)return;
   const seq=revision,valid=()=>current()&&validInput()&&(dest!==output||seq===revision);
   go.disabled=check.disabled=hist.disabled=connect.disabled=period.disabled=true;
   dest.textContent=t('Проверка…','Checking…');
   try{
    const x=await api(url,body,AbortSignal.any([controller.signal,AbortSignal.timeout(38000)]));
    if(!valid())return;
    if(x.epoch!==epoch())throw Error('changed');
    dest.innerHTML=format(x);
   }catch(e){if(valid())dest.textContent=errorText(e)}
   finally{if(current())go.disabled=check.disabled=hist.disabled=connect.disabled=period.disabled=false}
  }
  form.onsubmit=e=>{
   e.preventDefault();
   const values=Object.fromEntries(new FormData(form));
   values.port=Number(values.port);values.destination=values.destination.trim();
   void run('/api/traffic-path',values,output,describe);
  };
  check.onclick=()=>run('/api/coexistence',{},box,report);
  const review=()=>{
   const btn=$('#policy-hook-action');
   const target=btn&&!btn.hidden?btn:$('#check-policy-hook');
   target?.focus({preventScroll:true});target?.scrollIntoView({block:'center'});
  };
  $('#tr-hook').onclick=review;
  box.onclick=e=>{if(e.target.closest('[data-tr-fix]'))review()};
 }
 return {view,bind,reset,observe};
})();
