'use strict';

// Both resource and network graphs receive chronological buckets. On a
// pointer move inspect only the neighbours, retaining the earlier one on ties.
function nearestHistoryPoint(points,at){
 let l=0,r=points.length;
 while(l<r){
  const m=(l+r)>>>1;
  if(points[m].at<at)l=m+1;else r=m;
 }
 if(l===0)return 0;
 return l===points.length||at-points[l-1].at<=points[l].at-at?l-1:l;
}

// Passive data shares the dashboard clock. Client probes are opt-in.
const panelMonitor=(()=>{
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const title=()=>uiText('Состояние сети');
 const ts=()=>data.tailscale;
 const peers=()=>ts().peers||[];
 const name=p=>p.HostName||p.DNSName||p.TailscaleIPs?.[0]||'—';
 const address=p=>p.TailscaleIPs?.[0]||'';
 const paths=['direct','derp','relay','idle','unknown','offline'];
 const labels=()=>({direct:t('Напрямую','Direct'),derp:'DERP',relay:'Peer Relay',idle:t('Без обмена','Idle'),unknown:t('Путь неизвестен','Unknown path'),offline:t('Не в сети','Offline')});
 function path(p){
  if(p.Online===false)return 'offline';
  if(p.Active!==true)return p.Online&&p.Active===false?'idle':'unknown';
  return p.CurAddr?'direct':p.PeerRelay?'relay':p.Relay?'derp':'unknown';
 }
 function pathLabel(p){return labels()[path(p)]}
 function groups(){
  const grouped=Object.fromEntries(paths.map(k=>[k,[]]));
  for(const p of peers())grouped[path(p)].push(p);
  return grouped;
 }
 let epoch='',generation=0,snapshot=null,passive=false,active=false,failed=false,checkError=false;
 let previouslyChecked=false;
 let lastRequest=-Infinity,tab='map',filter='',issuesOnly=false,selected='',samples=[],series=false,seriesId=0,probeError=false;
 const routing=()=>snapshot?.sample?.data?.routing;
 const routes=()=>routing()?.routes||[];
 // Count down from the router's timestamp even if the browser clock differs.
 const fresh=()=>snapshot?.checks?.at&&performance.now()<snapshot.expires;
 const results=()=>fresh()?snapshot.checks.data:null;
 const stamp=at=>at?new Date(at*1000).toLocaleTimeString(panelLocale):'—';
 const sections=()=>({map:t('По типу связи','By connection type'),routes:t('Маршруты','Routes'),ha:t('Резерв подсетей','Subnet failover'),checks:t('Проверки','Checks'),path:t('Диагностика пути','Path diagnostics'),relay:'Peer Relay',history:t('История','History'),devices:t('Трафик устройств','Device traffic'),events:t('События','Events'),recovery:t('Восстановление','Recovery')});
 const tag=(str,kind='')=>`<span class="status-badge ${kind}">${E(str)}</span>`;
 const badges=()=>({ok:t('В порядке','OK'),warn:t('Проверить','Check'),unknown:t('Нет данных','Unknown'),unreachable:t('Нет пути','No path'),off:t('Выключено','Off'),na:t('Неприменимо','N/A'),
  absent:t('Нет','Absent'),present:t('Есть','Present'),unconfirmed:t('Не подтверждён','Unconfirmed')});
 const facts=['control4','control6','tunnel6','netcheck6','dns','magic','adguard','derp','mtu_state'];
 // Preserve failures reported by /health. A failed IPv6 dial without a
 // default route or a positive netcheck does not invalidate a working IPv4 path.
 const v4Fallback=(k,r)=>k==='control6'&&r.control4==='ok'&&r.control6==='warn'&&r.https6===false&&r.default6==='absent'&&r.netcheck6==='unconfirmed';
 const statusValue=v=>typeof v==='string'&&Object.hasOwn(badges(),v)?v:'unknown';
 const checkState=(k,r)=>v4Fallback(k,r)?'unconfirmed':statusValue(r[k]);
 const conflicts=['local-overlap','overlay-overlap','duplicate','nested'];
 const hasIssue=r=>r.issues?.some(v=>conflicts.includes(v));
 function notices(){
  const warnings=panelRecovery.alerts(data.recovery),self=ts().self||{};
  if(failed)warnings.push(t('Снимок сети недоступен. Обновите страницу.','Network snapshot unavailable. Refresh the page.'));
  if(ts().backend_state!=='Running'||!ts().online)warnings.push(t('Роутер не подтверждает подключение к сети Tailscale.','The router has not confirmed a Tailscale connection.'));
  const expiry=Date.parse(self.KeyExpiry);
  if(self.Expired||expiry>0&&expiry<=Date.now())warnings.push(t('Срок действия ключа роутера истёк. Войдите в сеть заново.','Router key expired. Sign in again.'));
  else if(expiry>0&&expiry-Date.now()<=14*86400000)warnings.push(t('Ключ роутера истекает ','Router key expires ')+date(expiry/1000));
  // One source on each overlay often means intentional redundancy.
  // Show those prefixes in Routes, not a double warning on the overview.
  const n=new Set(routes().filter(r=>r.issues?.includes('local-overlap')).map(r=>r.prefix)).size;
  if(ts().prefs?.RouteAll===true&&routes().some(r=>r.source==='peer'&&r.primary&&r.online&&r.installed===false&&!r.prefix.endsWith('/0')))
   warnings.push(t('Основная подсеть отсутствует в таблице 52. Проверьте приём маршрутов и интерфейс туннеля.','A primary subnet is missing from table 52. Check route acceptance and the tunnel interface.'));
  if(n)warnings.push(t('Пересечений с LAN — ','LAN overlaps — ')+n+t('. Сверьте источники во вкладке «Маршруты».','. Compare sources under Routes.'));
  if(routing()&&(!routing().complete||routing().truncated))warnings.push(t('Часть маршрутов недоступна. Список пересечений может быть неполным.','Some routes are unavailable. Overlap detection may be incomplete.'));
  if(checkError)warnings.push(t('Не удалось завершить проверку. Повторите позже.','Check failed. Try again later.'));
  const checks=results();
  const bad=checks?facts.filter(k=>checkState(k,checks)==='warn'||(checks[k]==='unreachable'&&!['control4','control6'].some(f=>checks[f]==='ok'))).map(k=>checkNames()[k]):[];
  if(bad.length)warnings.push(t('Требуют внимания — ','Check ')+bad.join(', '));
  const alerts=historyAlerts();
  if(alerts.length){
   const first=alerts[0];
   const problem=first.subject&&first.kind==='peer'?t('Устройство не в сети','Device offline')+' · '+first.subject:
    first.subject&&first.kind==='route'?t('Маршрут потерян','Route lost')+' · '+first.subject:incidentName(first);
   warnings.unshift(problem+t('. Подробности во вкладке «События».','. See Events for details.'));
  }
  return warnings;
 }
 function summaryContent(){
  const set=groups(),warnings=notices();
  return `<span><strong>${title()}</strong><small>${t('В сети','Online')} ${peers().filter(p=>p.Online).length} ${t('из','of')} ${peers().length}</small></span>
   <span class="mon-counts">${paths.slice(0,3).map(k=>`<span>${labels()[k]} <b>${set[k].length}</b></span>`).join('')}</span>
   ${warnings.length?tag(t('Внимание · ','Attention · ')+warnings.length,'warn'):''}<span class="mon-more">${t('Подробнее','Details')} ›</span>
   ${warnings.length?`<small class="mon-attention">${E(warnings[0])}</small>`:''}`;
 }
 function summary(){return `<a id="mon-summary" href="#monitor">${summaryContent()}</a>`}
 function view(){
  return intro(title(),t('Подключения, маршруты и история работы Tailscale на этом роутере.','Connections, routes and Tailscale history on this router.'),
   `<button id="mon-save">${t('Скачать отчёт','Download report')}</button><button id="mon-run" class="primary">${t('Проверить сеть','Run checks')}</button>`)
   +`<div id="mon-notice" role="status"></div>
   <div class="mon-tabs" role="group" aria-label="${title()}">${Object.entries(sections()).map(([k,v])=>`<button type="button" data-mon="${k}">${v}${k==='events'?'<span id="mon-alert-count"></span>':''}</button>`).join('')}</div>
   <section id="mon-content"></section>
   <p class="mon-note">${t('В отчёте JSON только сводные показатели. Имена, IP-адреса, маршруты и ключи в него не входят.','The JSON report only includes summary statistics. Names, IPs, routes and keys are excluded.')}</p>`;
 }
 function networkMap(){
  const self=ts().self||{},set=groups(),metrics=snapshot?.sample?.data?.metrics;
  const byPath=k=>metrics?.paths?.find(p=>p.path===k);
  const total=n=>Number.isSafeInteger(n)&&n>=0?bytes(n):'—';
  return `<div class="mon-root"><span class="mon-indicator ${ts().online?'online':''}"></span><strong>${E(name(self))}</strong> <span>${E(address(self))}</span><small>${t('Этот роутер','This router')}</small>${localThermalLabel()} <a href="#topology">${uiText('Карта сети')}</a></div>
   <div class="mon-branches">${paths.filter(k=>set[k].length||byPath(k)).map(k=>{
    const v=byPath(k),nodes=set[k];
    return `<section class="mon-branch"><div class="mon-group"><h2>${labels()[k]} <span>${nodes.length}</span></h2>
      ${v?`<small>${t('Приём','Received')} ${total(v.rx)} · ${t('Передача','Sent')} ${total(v.tx)}</small>`:''}</div>
      ${nodes.length?`<div class="mon-children">${nodes.map(p=>`<div class="mon-peer"><span class="mon-indicator ${p.Online?'online':''}"></span><div><b>${E(name(p))}</b><small>${E(address(p))}${k==='derp'?' · '+E(p.Relay):''}</small></div></div>`).join('')}</div>`:''}</section>`;
   }).join('')}</div>
   ${!peers().length?`<p>${t('Клиент не сообщил об устройствах сети.','The client reported no peers.')}</p>`:''}
   <p class="mon-note">${t('Способ соединения показан только для активного обмена.','Connection paths are shown only for active peers.')}
   ${metrics?.state==='ok'?t('Счётчики накоплены по всем устройствам для каждого пути. Снимок в ','Counters cover all devices on each path. Sampled at ')+stamp(snapshot.sample.at):t('Счётчики по путям недоступны.','Path counters unavailable.')}</p>`;
 }
 function routeNames(){
  return {'local-overlap':t('Пересечение с LAN','LAN overlap'),'overlay-overlap':t('Также в ZeroTier','Also in ZeroTier'),duplicate:t('Другой источник','Another source'),nested:t('Вложенная сеть','Nested subnet')};
 }
 function routeList(){
  const r=routing();
  if(!r)return pending();
  const names=new Map(peers().map(p=>[p.ID,name(p)]));
  const rows=routes().map(x=>{
   const via=x.source==='peer'?names.get(x.via)||x.via:x.source==='local'?x.via:t('Этот роутер','This router');
   const kernel=x.installed===true?t('Есть в таблице 52','In table 52'):x.installed===false?t('Нет в таблице 52','Absent in table 52'):t('Таблица 52 недоступна','Table 52 unavailable');
   const detail=x.source==='peer'?kernel:x.source==='advertised'?t('Одобрение неизвестно','Approval unknown'):'';
   const state=x.source==='local'?(x.online?t('Локальный','Local'):t('Нет связи','Link down')):x.source==='advertised'?t('Объявляется','Advertised'):
    !x.online?t('Не в сети','Offline'):x.primary?t('Основной','Primary'):t('Известен клиенту','Known to client');
   if(issuesOnly&&!hasIssue(x)||filter&&!(x.prefix+' '+via).toLowerCase().includes(filter.toLowerCase().trim()))return '';
   return `<div class="mon-row" role="row"><strong role="cell">${E(x.prefix)}</strong><span role="cell">${E(via)}</span><span role="cell">${state}${detail?`<small>${detail}</small>`:""}</span>
    <div role="cell">${(x.issues||[]).filter(k=>conflicts.includes(k)).map(k=>tag(routeNames()[k],k==='local-overlap'?'warn':'')).join(' ')||'—'}</div></div>`;
  }).filter(Boolean);
  const shared=new Set(routes().filter(x=>x.source==='peer'&&x.issues?.includes('overlay-overlap')).map(x=>x.prefix)).size;
  const sharedInfo=shared?t('Подсетей Tailscale с пересечениями в ZeroTier — ','Tailscale prefixes overlapping ZeroTier — ')+shared+t('. Сверьте приоритеты, если трафик идёт через другую сеть.','. Check route priorities if traffic takes an unexpected path.'):'';
  const accept=ts().prefs?.RouteAll;
  const mode=accept===true?t('Приём маршрутов включён','Accepting routes'):accept===false?t('Приём маршрутов выключен','Route acceptance is off'):t('Состояние приёма неизвестно','Route acceptance unknown');
  return `<p class="mon-note">${mode} · <a href="#routes">${uiText('Подсети и DNS')} ›</a></p>${sharedInfo?`<p class="mon-note">${sharedInfo}</p>`:''}<div role="table" aria-label="${sections().routes}"><div role="row" class="mon-row mon-heading">${[t('Подсеть','Subnet'),t('Источник','Source'),t('Статус','Status'),t('Пересечения','Overlaps')].map(v=>`<span role="columnheader">${v}</span>`).join('')}</div>${rows.join('')}</div>
    ${rows.length?'':`<p>${t('Нет подходящих маршрутов.','No matching routes.')}</p>`}
    <p class="mon-note">${t('Таблица 52 показывает, есть ли подсеть на интерфейсе Tailscale. Выбор пути из LAN зависит от правил доступа. Несколько источников могут служить резервом. Для вложенных сетей проверьте более точный маршрут.','Table 52 shows whether the Tailscale interface has the prefix. LAN traffic depends on access rules. Duplicate sources can provide redundancy. For nested networks, check the more specific route.')} ${t('Снимок в ','Sampled at ')}${stamp(snapshot.sample.at)}</p>
    <h2>${t('Другие сетевые службы','Other networking services')}</h2>
    ${(r.integrations||[]).map(integration).join('')}
    <p class="mon-note">${t('Наличие файлов или интерфейса не подтверждает работу службы или конфликт. Проверяем локальные маршруты, без изменения правил netfilter.','Files and interfaces alone cannot establish service health or conflicts. Local routes are inspected without changing netfilter rules.')}</p>`;
 }
 function integration(i){
  const names={hydraroute:'HydraRoute',zerotier:'ZeroTier',neofit:'NeoFit'};
  const evidence={hook:t('Обработчик','Hook'),service:t('Служба','Service'),binary:t('Программа','Binary'),interface:t('Интерфейс','Interface'),route:t('Маршрут','Route')};
  const overlap=i.state==='overlap';
  return `<div class="mon-check"><strong>${E(names[i.id]||i.id)}</strong><span>${E((i.evidence||[]).map(v=>evidence[v]||v).join(' · ')||'—')}</span>
   ${tag(overlap?t('Есть пересечение','Overlap'):i.state==='detected'?t('Обнаружено','Detected'):badges().unknown)}</div>`;
 }

 function pending(){return `<p class="mon-note">${failed||!ts().monitor_epoch?t('Нет актуальных данных.','No current data.'):t('Получаем данные…','Loading…')}</p>`}
 const checkNames=()=>({control4:'Headscale · IPv4',control6:'Headscale · IPv6',tunnel6:t('IPv6 в Tailscale','Tailscale IPv6'),netcheck6:t('Внешний IPv6','External IPv6'),dns:t('DNS роутера','Router DNS'),magic:'MagicDNS',adguard:'AdGuard Home',derp:'DERP',mtu_state:t('MTU интерфейса','Interface MTU')});
 const ms=n=>Number.isFinite(n)?n.toLocaleString(panelLocale,{maximumFractionDigits:2})+t(' мс',' ms'):'—';
 function hint(k,r){
  const v=r[k];
  if(k.startsWith('control')){
   if(v4Fallback(k,r))return t('По IPv6 нет ответа. Сервер доступен по IPv4.','No IPv6 reply. The server is reachable over IPv4.');
   if(v==='unreachable'&&k==='control6'&&r.control4==='ok')return t('Нет пути к серверу по IPv6. Подключение по IPv4 работает.','No IPv6 path to the server. The IPv4 connection works.');
   if(v==='unreachable')return t('Роутер не смог выбрать доступный путь или исходный адрес для этого протокола.','The router could not use a route or source address for this protocol.');
   if(v==='na'&&r['dns'+k.slice(-1)]==='absent')return k==='control6'?t('DNS не вернул запись AAAA для сервера.','DNS returned no AAAA record for the server.'):t('DNS не вернул запись A для сервера.','DNS returned no A record for the server.');
   if(v==='na'&&r.dns==='na')return t('Для сервера указан IP другого семейства.','The server uses an IP of the other family.');
   if(v==='na')return t('Нет адреса этого семейства или используется Tailscale Cloud.','No address in this family or using Tailscale Cloud.');
   if(v==='ok')return t('Сервер подтвердил готовность по HTTPS.','Server reported healthy over HTTPS.');
   if(r['https'+k.slice(-1)])return t('HTTPS отвечает, но /health не подтвердил готовность.','HTTPS responded, but /health did not confirm readiness.');
   return v==='warn'?t('Нет ответа по HTTPS. Проверьте маршрут и сертификат.','HTTPS failed. Check routing and certificate.'):t('Нужны адрес сервера HTTPS и ответ DNS.','Requires an HTTPS control server and DNS resolution.');
  }
  if(k==='tunnel6')return v==='ok'?t('Адрес назначен внутри сети Tailscale. Внешний IPv6 для этого не требуется.','The client has a tailnet IPv6 address. This is possible on IPv4-only connections.'):
   v==='absent'?t('В списке адресов клиента есть только IPv4.','The client only lists IPv4 addresses.'):t('Клиент не передал полный список адресов.','The client did not report a complete address list.');
  if(k==='netcheck6'){
   const route=r.default6==='present'?t('В основной таблице есть маршрут по умолчанию.','The main table contains a default route.'):
    r.default6==='absent'?t('В основной таблице нет общего маршрута вне Tailscale и ZeroTier.','No general default route outside Tailscale and ZeroTier in the main table.'):t('Данных о маршруте по умолчанию нет.','Default route information is unavailable.');
   const probe=v==='ok'?t('Клиент подтвердил связь по IPv6.','The client confirmed IPv6 connectivity.'):v==='unconfirmed'?t('Netcheck не подтвердил связь по IPv6.','Netcheck could not confirm IPv6 connectivity.'):t('Нет результата IPv6 от netcheck.','No IPv6 result from netcheck.');
   return probe+' '+route;
  }
  if(k==='dns'){
   if(v==='na')return t('Сервер указан по IP.','The server uses an IP address.');
   if(v==='warn')return t('Нет записей A и AAAA. Проверьте DNS роутера.','A and AAAA records are missing. Check router DNS.');
   const result=value=>value==='ok'?t('есть','found'):value==='absent'?t('нет','absent'):t('нет данных','unknown');
   return 'A · '+result(r.dns4)+'   /   AAAA · '+result(r.dns6);
  }
  if(k==='magic')return t('Запрос адреса этого устройства через Tailscale.','Lookup of this device through Tailscale.');
  if(k==='adguard')return (v==='ok'?t('Локальный процесс запущен. ','Local process is running. '):'')+
   (r.adguard_configured?t('В настройках есть публичный DNS AdGuard. ','Public AdGuard DNS is configured. '):'')+t('Фильтрация не проверялась.','Filtering was not tested.');
  if(k==='derp')return r.regions?.length?t('Задержка до регионов по netcheck.','Region latency from netcheck.'):t('Клиент не сообщил задержку до регионов.','No region timings reported.');
  return (r.mtu>0?r.mtu+t(' байт. ',' bytes. '):'')+(v==='warn'?t('Меньше 1280 байт. Проверьте настройки IPv6.','Below 1280 bytes. Check IPv6 settings.'):t('Размер пакета на интерфейсе, без измерения всего пути.','Interface packet size, not end-to-end path MTU.'));
 }
 function checks(){
  const r=results();
  if(!epoch)return `<p>${t('Нет связи с клиентом. Обновите состояние роутера.','Client unavailable. Refresh the router status.')}</p>`;
  if(!r)return `<p>${active?t('Проверяем доступность сервера и ретрансляторов…','Checking server and relay reachability…'):previouslyChecked&&!checkError?t('Проверка устарела. Нажмите «Проверить сеть».','Results expired. Run the checks again.'):t('Нажмите «Проверить сеть», чтобы получить результаты.','Select Run checks to see results.')}</p>
   <p class="mon-note">${t('Роутер проверит адрес сервера по IPv4 и IPv6, DNS, MagicDNS, AdGuard Home, регионы DERP и MTU интерфейса.','Checks the control server over IPv4 and IPv6, DNS, MagicDNS, AdGuard Home, DERP regions and interface MTU.')}</p>`;
  return `<p class="mon-note">${t('Последняя проверка','Last check')} · ${date(snapshot.checks.at)} · ${t('Результат действителен 5 минут.','Valid for 5 minutes.')}</p>`+
   facts.map(k=>{
    const value=checkState(k,r);
    return `<div class="mon-check" data-check="${k}"><strong>${checkNames()[k]}</strong><span>${E(hint(k,r))}</span>${tag(badges()[value]||badges().unknown,value==='ok'?'good':value==='warn'?'warn':'')}</div>`;
   }).join('')+
   (r.regions?.length?`<h2>${t('Регионы DERP','DERP regions')}</h2><div class="mon-regions">${r.regions.map(x=>`<span>#${E(x.code)} <b>${ms(x.ms)}</b></span>`).join('')}</div>
    <p class="mon-note">${t('Показаны только регионы с замером. Это не проверка передачи данных через DERP.','Only measured regions are shown. Data forwarding through DERP was not tested.')}</p>`:'');
 }

 const targets=()=>peers().filter(p=>p.Online&&p.ID&&address(p));
 function stop(){seriesId++;series=false}
 function selectPeer(id){
  stop();
  selected=id;
  samples=[];
  probeError=false;
 }
 function latency(){
  const probes=samples.filter(v=>v.ms!==null);
  const lost=samples.length-probes.length;
  const changes=samples.flatMap((v,i)=>i&&v.ms!==null&&samples[i-1].ms!==null&&v.at-samples[i-1].at<=3&&v.at>=samples[i-1].at?[Math.abs(v.ms-samples[i-1].ms)]:[]);
  const max=Math.max(1,...probes.map(v=>v.ms));
  const stats=samples.length?`<p>${t('Ответы','Replies')} <b>${probes.length} / ${samples.length}</b> · ${t('Без ответа','Unanswered')} <b>${Math.round(100*lost/samples.length)}%</b> · ${t('Среднее','Average')} <b>${ms(probes.reduce((n,x)=>n+x.ms,0)/probes.length)}</b> · ${t('Джиттер','Jitter')} <b>${ms(changes.reduce((a,b)=>a+b,0)/changes.length)}</b></p>
  <div class="mon-plot" role="list" aria-label="ICMP">${samples.map(x=>{
    const alt=stamp(x.at)+' · '+(x.ms===null?t('Без ответа','No reply'):ms(x.ms));
    return `<div role="listitem" title="${alt}" aria-label="${alt}" class="${x.ms===null?'lost':''}"><progress max="${max}" value="${x.ms===null?max:Math.max(max*.04,x.ms)}"></progress></div>`;
  }).join('')}</div>
  <small>${stamp(samples[0].at)} – ${stamp(samples.at(-1).at)} · ${t('Последний замер','Latest sample')} ${ms(samples.at(-1).ms)}</small>`:'';
  return stats+(probeError?`<p class="mon-attention">${t('Замер недоступен. Пропущенные пробы в расчёт не входят.','Measurement unavailable. Skipped probes are excluded.')}</p>`:'');
 }
 async function measure(){
  if(series){stop();paint();return}
  const p=targets().find(x=>x.ID===selected);
  if(!epoch||!p||active||!session.authenticated)return;
  series=true;probeError=false;
  const run=++seriesId,target=address(p);
  paint();
  for(let n=0;n<5;n++){
   if(run!==seriesId)return;
   try{
    const reply=await api('/api/client-tools',{kind:'icmp',id:p.ID,target});
    if(run!==seriesId)return;
    const value=reply.ICMP;
    const ok=value?.state==='ok'&&Number.isFinite(value.ms)&&value.ms>=0;
    if(reply.state!=='ok'||reply.target!==target||(!ok&&value?.state!=='no-reply'))throw Error();
    samples.push({at:Math.floor(Date.now()/1000),ms:ok?value.ms:null});
    samples=samples.slice(-30);
    paint();
   }catch{
    if(run!==seriesId)return;
    probeError=true;break;
   }
   if(n<4)await new Promise(resolve=>setTimeout(resolve,1000));
  }
  if(run===seriesId){series=false;paint()}
 }

 // Export only explicitly allowed aggregates, never the API response.
 function report(){
  const set=groups(),r=results(),safe=n=>Number.isFinite(n)&&n>=0?n:null;
  const pathsData=snapshot?.sample?.data?.metrics?.paths||[];
  const measured=samples.filter(x=>x.ms!==null);
  return {
   schema:1,
   peers:Object.fromEntries(paths.map(k=>[k,set[k].length])),
   bytes:snapshot?Object.fromEntries(paths.slice(0,3).map(k=>{
    const v=pathsData.find(x=>x.path===k);
    return [k,{rx:safe(v?.rx),tx:safe(v?.tx)}];
   })):null,
   routes:routing()?{complete:routing().complete===true,entries:routes().length,
    flagged:routes().filter(hasIssue).length,installed_entries:routes().filter(x=>x.installed===true).length,...Object.fromEntries(conflicts.map(k=>[k,routes().filter(x=>x.issues?.includes(k)).length]))}:null,
   checks:r?{...Object.fromEntries([...facts,'dns4','dns6','default6'].map(k=>[k,statusValue(r[k])])),
    mtu:safe(r.mtu)||null,derp_ms:(r.regions||[]).map(x=>safe(x.ms))}:null,
   icmp:samples.length?{samples:samples.length,unanswered:samples.length-measured.length,ms:measured.map(x=>x.ms)}:null
  };
 }
 function download(){
  const a=document.createElement('a');
  a.href=URL.createObjectURL(new Blob([JSON.stringify(report(),null,2)],{type:'application/json'}));
  a.download='tailscalekeen-network.json';
  a.click();
  setTimeout(()=>URL.revokeObjectURL(a.href),30000);
 }

 // The alert strip also appears in the dashboard summary. A dismissed
 // browser session must not leave the last network's event subjects behind.
 const issueNames=()=>({
  snapshot:t('Связь с клиентом Tailscale','Tailscale client status'),
  self:t('Подключение роутера к Tailscale','Router connection to Tailscale'),
  probe:t('Повторные потери связи при проверке','Repeated unanswered probes'),
  rss_growth:t('Устойчивый рост памяти процесса','Sustained process memory growth'),
  peer:t('Доступность устройства','Device availability'),
  route:t('Основной маршрут','Primary route'),
  ha_route:t('Путь через выбранную пару недоступен','No route via selected pair'),
  ha_switch:t('Смена маршрутизатора','Router change'),
  ha_standby:t('Подсеть на резервном узле','Subnet on standby'),
  ha_backup_down:t('Второй узел недоступен','Other router unavailable'),
  ha_probe:t('Не удалось подтвердить доступность адреса или порта','Probe address or port unavailable'),
  peer_unstable:t('Нестабильное подключение · от трёх обрывов за час','Unstable connection · three or more drops in an hour'),
  dns:t('Разрешение имён DNS','DNS resolution'),
  wan_pressure:t('Снижение трафика при высокой нагрузке или температуре','Traffic fell with high load or temperature'),
  magic:'MagicDNS',mtu:t('MTU туннеля','Tunnel MTU'),derp:'DERP',
  key_soon:t('Скоро истекает ключ','Key expires within 14 days'),
  key_expired:t('Срок действия ключа','Key expiration')
 });
 const historyAlerts=()=>snapshot?.history?.alerts||[];
 function incidentName(row){
  const k=issueNames();
  return [Object.hasOwn(k,row.kind)?k[row.kind]:t('Состояние сети','Network health'),row.subject].filter(Boolean).join(' · ');
 }
 function elapsed(seconds){
  if(!Number.isFinite(seconds)||seconds<0)return '—';
  const unit=(n,ru,en)=>n+' '+t(ru,en);
  const minutes=Math.floor(seconds/60),hours=Math.floor(minutes/60);
  if(!minutes)return unit(Math.floor(seconds),'с','s');
  if(!hours)return unit(minutes,'мин','min');
  if(hours<24)return unit(hours,'ч','h')+' '+unit(minutes%60,'мин','min');
  return unit(Math.floor(hours/24),'д','d')+' '+unit(hours%24,'ч','h');
 }
 function eventLog(){
  const alerts=historyAlerts(),log=historyData?.events||[],health=panelRecovery.alerts(data.recovery);
  function row(event){
   const ok=event.state==='recovered';
   const label=event.state==='changed'?t('Переключение','Switched'):ok?t('Восстановлено','Resolved'):['key_soon','rss_growth','peer_unstable'].includes(event.kind)?t('Предупреждение','Warning'):
    event.kind==='key_expired'?t('Ключ истёк','Key expired'):event.kind==='peer'||event.kind==='self'?t('Не в сети','Offline'):
    event.kind==='route'?t('Маршрут потерян','Route lost'):t('Сбой','Problem');
   return '<div class="mon-event" role="listitem"><time>'+date(event.at)+'</time><span>'+E(incidentName(event))+'</span>'+
    tag(label,ok?'good':'warn')+'<small>'+(ok||event.duration>0?elapsed(event.duration):'')+'</small></div>';
  }
  return '<h2>'+t('Требуют внимания','Needs attention')+'</h2>'+
   health.map(x=>'<p class="mon-attention">'+E(x)+'</p>').join('')+
   (alerts.length?'<div role="list">'+alerts.map(row).join('')+'</div>':health.length?'':'<p class="mon-note">'+t('Нет активных предупреждений.','No active alerts.')+'</p>')+
   '<button data-thermal type="button" class="link">'+t('Настроить уведомления о температуре и DNS','Configure temperature and DNS alerts')+'</button>'+
   '<h2>'+t('Журнал сетевых событий','Network event log')+'</h2>'+
   (historyData?(log.length?'<div role="list">'+log.map(row).join('')+'</div>':'<p class="mon-note">'+t('В журнале пока нет записей.','No events recorded yet.')+'</p>'):'')+
   '<p class="mon-note">'+t('Последние события с запуска панели. Время указано по часам браузера. Для устранённых сбоев показана длительность.','Recent events since the panel started. Times use the browser’s time zone. Resolved incidents include their duration.')+'</p>';
 }
 const periods={hour:3600,day:86400,week:604800};
 let period='hour',historyData=null,historySeq=0,historyBusy=false,historyFailed=false,historyAt=-Infinity;
 let targetDraft=null,targetBusy=false,presenceOffset=0,summaryOffset=0;
 const visibilityLabels=()=>({appeared:t('Появилось','Appeared'),hidden:t('Исчезло из списка','Left peer list'),online:t('В сети','Online'),offline:t('Не в сети','Offline'),expired:t('Ключ истёк','Key expired'),unknown:t('Состояние неизвестно','Status unknown')});
 function presenceFrame(){
  const kinds=visibilityLabels();
  return `<section id="mon-presence" hidden><h2>${t('История видимости устройств','Device visibility history')}</h2>
   <p class="mon-note">${t('Два последовательных минутных замера подтверждают изменение. Указано время первого из них и длительность предыдущего наблюдаемого состояния. Исчезновение из списка возможно при смене прав видимости. Эти события не подтверждают вход или выход из аккаунта.','Changes require two consecutive minute samples. Times show the first of the two and the previous observed duration. Permissions can hide devices. These events cannot confirm account sign-in or sign-out.')}</p>
   <p class="mon-note" id="presence-coverage"></p>
   <details id="availability-subnets" hidden><summary></summary><p class="mon-note"></p><div></div></details>
   <div class="topo-filters">
    <input id="presence-query" type="search" class="search" maxlength="160" placeholder="${t('Имя или код узла','Name or node code')}" aria-label="${uiText('Поиск')}">
    <select id="presence-node" aria-label="${t('История узла','Node history')}"><option value="">${t('Все узлы','All nodes')}</option></select>
    <select id="presence-range" aria-label="${t('Период наблюдения','Observation period')}"><option value="">${t('Весь период','All available')}</option>
     <option value="1">${t('Сутки','Day')}</option><option value="7">${t('Неделя','Week')}</option></select>
    <select id="presence-kind" aria-label="${t('Изменение видимости','Visibility change')}"><option value="">${t('Все изменения','All changes')}</option>
     ${['appeared','hidden','online','offline','expired'].map(k=>`<option value="${k}">${kinds[k]}</option>`).join('')}</select>
   </div>
   <details id="presence-stats" hidden><summary></summary>
    <p class="mon-note">${t('Узлы по частоте обрывов. Завершённые интервалы вне сети и текущий простой до последнего наблюдения показаны отдельно. Исчезновение из списка не считается обрывом. JSON содержит имена и все события выборки.','Nodes by disconnect count. Completed offline intervals and current downtime up to the last observation are shown separately. Leaving the peer list is not a disconnect. JSON includes names and all selected events.')}</p>
    <button id="presence-export" type="button">${t('Скачать JSON','Download JSON')}</button>
    <div id="presence-summary"></div>
    <div class="actions" id="presence-summary-nav" hidden><button type="button" id="presence-summary-prev">${t('Назад','Back')}</button>
    <span id="presence-summary-range"></span><button type="button" id="presence-summary-next">${t('Далее','Next')}</button></div></details>
   <div id="presence-list" role="list"></div>
   <div id="presence-actions" class="actions"><button type="button" id="presence-back">${t('Назад','Back')}</button>
    <span id="presence-total"></span><button type="button" id="presence-next">${t('Далее','Next')}</button></div></section>`;
 }
 function paintSubnets(from){
  const view=historyData.availability,section=$('#availability-subnets');
  section.hidden=!view;
  if(!view)return;
  const list=view.subnets.filter(g=>g.at>=from||g.recovered>=from||(!g.interrupted&&!g.recovered));
  const labels={hidden:t('Узел исчез из списка','Router no longer listed'),withdrawn:t('Маршрут больше не виден','Route no longer visible'),offline:t('Маршрутизатор не в сети','Router offline'),expired:t('Ключ истёк','Key expired')};
  $('summary',section).textContent=t('Исчезновение и возврат подсетей','Subnet interruptions and recovery')+' · '+list.length;
  $('p',section).textContent=[t('Активные частные маршруты за 7 дней в памяти роутера. Смена узла без перерыва не считается сбоем.','Active private routes in router memory over 7 days. Seamless failover does not count as an outage.'),
   view.tracking?'':t('Наблюдение приостановлено. Проверьте приём подсетей и полноту списка.','Monitoring paused. Check route acceptance and peer list completeness.'),
   view.omitted?t('Вытеснено записей','Evicted records')+' · '+view.omitted:''].filter(Boolean).join(' ');
  replace($('div',section),list.map(g=>`<div class="mon-event"><time>${date(g.at)}</time><span>${E(g.prefix)}<small>${E(labels[g.reason]||'—')}</small></span>
   <span>${g.recovered?t('Возврат','Restored')+' · '+date(g.recovered):g.interrupted?t('Наблюдение прервано','Observation interrupted'):t('Ещё недоступна','Still unavailable')}</span>
   <small>${g.interrupted?'—':elapsed((g.recovered||historyData.presence.last)-g.at)}</small></div>`).join(''));
 }
 function paintPresence(){
  const p=historyData?.presence,section=$('#mon-presence');
  if(!section)return;
  section.hidden=!p;
  if(!p)return;
  const size=20,kinds=visibilityLabels(),q=$('#presence-query').value.toLowerCase().trim(),kind=$('#presence-kind').value;
  const extended=!!historyData.archive?.events,days=Number($('#presence-range').value)||(extended?30:7);
  const from=historyData.server_time-days*86400;
  paintSubnets(from);
  const losses=new Map((historyData.availability?.losses||[]).map(r=>[r.node+'@'+r.at,r]));
  const result=r=>{
   const gap=losses.get(r.node+'@'+r.at);
   if(!gap)return r.seconds?E(kinds[r.before]||'—')+' · '+elapsed(r.seconds):'—';
   if(gap.recovered)return t('Восстановлено','Restored')+' · '+date(gap.recovered)+' · '+elapsed(gap.recovered-r.at);
   return gap.open?t('Не в сети','Offline')+' · '+elapsed(p.last-r.at):t('Время восстановления неизвестно','Recovery time unknown');
  };
  const picker=$('#presence-node'),names=new Map();
  for(const item of p.rows)if(!names.has(item.node))names.set(item.node,item.name||item.node);
  const only=names.has(picker.value)?picker.value:'';
  const rev=JSON.stringify([...names]);
  if(picker.nodesRevision!==rev){
   picker.nodesRevision=rev;
   picker.replaceChildren(new Option(t('Все узлы','All nodes'),''));
   for(const [id,label] of [...names].sort((a,b)=>a[1].localeCompare(b[1])))picker.add(new Option(label===id?id:label+' · '+id,id));
   picker.value=only;
  }
  const rows=p.rows.filter(r=>(!only||r.node===only)&&r.at>from&&(!kind||r.kind===kind)&&(r.name+' '+r.node).toLowerCase().includes(q));
  const byNode=new Map();
  for(const r of rows){
   const item=byNode.get(r.node)||{node:r.node,name:r.name,offline:0,hidden:0,observed_offline_seconds:0,events:0};
   item.events++;
   if(r.kind==='offline'){
    item.offline++;
    const active=losses.get(r.node+'@'+r.at);
    if(active?.open&&!active.recovered&&p.last>=r.at)item.current_offline_seconds=p.last-r.at;
   }
   if(r.kind==='hidden')item.hidden++;
   if(r.before==='offline'&&r.seconds>0)item.observed_offline_seconds+=Math.min(r.seconds,r.at-from);
   byNode.set(r.node,item);
  }
  const totals=[...byNode.values()].sort((a,b)=>b.offline-a.offline||b.events-a.events);
  $('#presence-export').disabled=!rows.length;
  $('#presence-export').onclick=()=>{
   const a=document.createElement('a');
   const out={from,until:historyData.server_time,gaps:p.gaps,omitted:p.omitted,kind,node:only,totals,rows};
   a.href=URL.createObjectURL(new Blob([JSON.stringify(out,null,2)],{type:'application/json'}));
   a.download='tailscalekeen-presence.json';a.click();setTimeout(()=>URL.revokeObjectURL(a.href),30000);
  };
  $('#presence-stats').hidden=!rows.length;
  $('#presence-stats summary').textContent=t('Сводка по узлам','Node summary')+' · '+totals.length;
  summaryOffset=Math.min(summaryOffset,Math.max(0,Math.floor((totals.length-1)/size)*size));
  $('#presence-summary-nav').hidden=totals.length<=size;
  $('#presence-summary-prev').disabled=!summaryOffset;
  $('#presence-summary-next').disabled=summaryOffset+size>=totals.length;
  $('#presence-summary-prev').onclick=()=>{summaryOffset-=size;paintPresence()};
  $('#presence-summary-next').onclick=()=>{summaryOffset+=size;paintPresence()};
  $('#presence-summary-range').textContent=`${summaryOffset+1}–${Math.min(summaryOffset+size,totals.length)} / ${totals.length}`;
  replace($('#presence-summary'),totals.slice(summaryOffset,summaryOffset+size).map(v=>`<div class="mon-event">
   <button type="button" class="link" data-presence-focus="${E(v.node)}"><bdi>${E(v.name||v.node)}</bdi></button><span>${t('Уходы из сети','Offline transitions')} · ${v.offline}</span>
   <span>${t('Скрытия','Hidden')} · ${v.hidden}</span>
   <small>${v.observed_offline_seconds?elapsed(v.observed_offline_seconds):'—'}${Number.isFinite(v.current_offline_seconds)?'<br>'+t('Текущий простой','Current downtime')+' · '+elapsed(v.current_offline_seconds):''}</small></div>`).join(''));
  for(const button of $$('[data-presence-focus]',section))button.onclick=()=>{
   picker.value=button.dataset.presenceFocus;
   $('#presence-kind').value=$('#presence-query').value='';
   $('#presence-stats').open=false;
   presenceOffset=summaryOffset=0;paintPresence();picker.focus();
  };
  presenceOffset=Math.min(presenceOffset,Math.max(0,Math.floor((rows.length-1)/size)*size));
  const shown=rows.slice(presenceOffset,presenceOffset+size);
  const state={offline:t('Роутер не в сети','Router offline'),incomplete:t('Неполный список устройств','Incomplete peer list'),missing:t('Нет свежих данных','No fresh data')};
  $('#presence-coverage').textContent=[extended?t('Архив за 30 дней, до 2048 событий. Для сохранённых записей имя берётся из текущего списка устройств.','30-day archive, up to 2,048 events. Saved records use names from the current peer list.'):t('До 512 событий за 7 дней в памяти панели','Up to 512 events over 7 days in panel memory'),
   p.start&&p.last&&p.last>=from?date(Math.max(p.start,from))+' — '+date(p.last):'',
   p.gaps?t('Перерывы наблюдения','Observation gaps')+' · '+p.gaps:'',
   p.gaps&&p.baseline?t('Непрерывно с ','Continuous since ')+date(p.baseline):'',
   p.omitted?t('Вытеснено записей','Evicted records')+' · '+p.omitted:'',state[p.state]].filter(Boolean).join(' · ');
  replace($('#presence-list'),shown.length?shown.map(r=>`<div class="mon-event" role="listitem"><time>${date(r.at)}</time>
   <span>${r.name?' <bdi>'+E(r.name)+'</bdi> · ':''}${E(r.node)}</span><span>${E(kinds[r.kind])}${r.kind==='appeared'?' · '+E(kinds[r.after]):''}</span>
   <small>${result(r)}</small></div>`).join(''):`<p class="mon-note">${t('Нет подходящих событий.','No matching events.')}</p>`);
  $('#presence-actions').hidden=rows.length<=size;
  $('#presence-back').disabled=!presenceOffset;$('#presence-next').disabled=presenceOffset+size>=rows.length;
  $('#presence-total').textContent=`${presenceOffset+1}–${presenceOffset+shown.length} / ${rows.length}`;
  $('#presence-back').onclick=()=>{presenceOffset-=size;paintPresence()};
  $('#presence-next').onclick=()=>{presenceOffset+=size;paintPresence()};
  $('#presence-node').onchange=$('#presence-query').oninput=$('#presence-kind').onchange=$('#presence-range').onchange=()=>{presenceOffset=summaryOffset=0;paintPresence()};
 }
 const historical=()=>page==='monitor'&&(tab==='history'||tab==='events');
 const metric=n=>Number.isFinite(n)&&n>=0;
 function rate(n){
  if(!metric(n))return '—';
  const bits=n*8,i=Math.min(3,Math.floor(Math.log10(Math.max(1,bits))/3));
  return (bits/1000**i).toLocaleString(panelLocale,{maximumSignificantDigits:3})+' '+
   t(['бит/с','кбит/с','Мбит/с','Гбит/с'],['bit/s','kbit/s','Mbit/s','Gbit/s'])[i];
 }
 function pathTotals(){
  const pathsData=historyData.paths||[],fmt=n=>metric(n)?bytes(n):'—';
  return '<h2>'+t('Трафик за период','Traffic for this period')+'</h2><div class="mon-totals">'+paths.slice(0,3).map(k=>{
   const counts=pathsData.find(r=>r.path===k);
   return '<div><strong>'+labels()[k]+'</strong><span>↓ '+fmt(counts?.rx)+'</span><span>↑ '+fmt(counts?.tx)+'</span></div>';
  }).join('')+'</div>';
 }
 // Leave holes for missing intervals and breaks in each series. Position
 // samples by router timestamps even when the browser clock is different.
 function chart(root,kind,source=historyData.points,report=historyData){
  const speed=kind==='speed';
  const keys=speed?['rx','tx']:['latency','loss'];
  const legend=speed?[t('Приём','Download'),t('Передача','Upload')]:[t('Задержка','Latency'),t('Без ответа','Unanswered')];
  const format=speed?[rate,rate]:[ms,n=>metric(n)?n.toLocaleString(panelLocale,{maximumFractionDigits:1})+'%':'—'];
  if(kind==='peer'){keys.push('jitter');legend.push(t('Джиттер','Jitter'));format.push(ms)}
  const traces=['rx','tx','jitter'];
  const end=report.server_time,start=report.start??(end-periods[period]),span=end-start,step=report.step;
  // The server timestamps a bucket at its opening. The initial partial
  // bucket may begin just before the requested period.
  const points=(source||[]).filter(p=>p.at>start-step&&p.at<=end);
  if(!points.some(p=>keys.some(k=>metric(p[k])))){
   root.innerHTML='<p class="mon-note">'+(speed?t('Ждём первых замеров скорости.','Waiting for the first traffic samples.'):t('Пока нет результатов фоновых проверок.','No background probes recorded yet.'))+'</p>';
   return;
  }
  const scaledKeys=speed?keys:['latency','jitter'];
  let max=1;
  for(const p of points)for(const k of scaledKeys)if(metric(p[k])&&p[k]>max)max=p[k];
  const x=p=>Math.max(0,(p.at-start)*600/span).toFixed(2);
  const stampAt=at=>new Date(at*1000).toLocaleString(panelLocale,span>86400?{day:'2-digit',month:'2-digit'}:{hour:'2-digit',minute:'2-digit'});
  function line(k,i){
   let prev=null,d='';
   for(const p of points){
    if(!metric(p[k])){prev=null;continue}
    const y=100-100*p[k]/(k==='loss'?100:max);
    const adjacent=prev&&p.at-prev.at<=step*1.5;
    d+=(adjacent?'L':'M')+x(p)+' '+y.toFixed(2)+(adjacent?'':'h0');
    prev=p;
   }
   return d?'<path class="traffic-line traffic-'+traces[i]+'" d="'+d+'"/>':'';
  }
  root.innerHTML='<figure class="mon-history-plot"><figcaption><time></time>'+
   legend.map((s,i)=>'<span class="traffic-legend traffic-'+traces[i]+'">'+s+' <b></b></span>').join('')+
   (speed?'<span class="mon-online"></span>':'')+'</figcaption><div class="traffic-plot">'+
   '<div class="traffic-axis"><span>'+format[0](max)+'</span><span>'+format[0](max/2)+'</span><span>0</span></div>'+
   '<div class="traffic-traces"><svg role="slider" tabindex="0" aria-label="'+legend.join(', ')+'" aria-valuemin="1" aria-valuemax="'+points.length+'" viewBox="0 0 600 100" preserveAspectRatio="none">'+
   '<path class="traffic-grid" d="M0 0 H600 M0 25 H600 M0 50 H600 M0 75 H600 M0 100 H600 M0 0 V100 M150 0 V100 M300 0 V100 M450 0 V100 M600 0 V100"/>'+
   keys.map(line).join('')+'<path class="mon-cursor"/></svg><div class="traffic-ticks">'+
   [start,start+span/2,end].map(at=>'<span>'+stampAt(at)+'</span>').join('')+'</div></div>'+
   (speed?'':'<div class="traffic-axis mon-loss"><span>100%</span><span>50%</span><span>0</span></div>')+'</div></figure>';
  const svg=$('svg',root),cursor=$('.mon-cursor',svg),time=$('time',root),values=$$('b',root),online=$('.mon-online',root);
  let index;
  function show(i){
   if(i===index)return;
   index=i;
   const point=points[i];
   cursor.setAttribute('d','M'+x(point)+' 0 V100');
   time.textContent=chartPeriodLabel(point.at,step,end);
   values.forEach((v,n)=>{v.textContent=format[n](point[keys[n]])});
   if(online)online.textContent=metric(point.online)&&metric(point.total)?t('В сети ','Online ')+point.online+' / '+point.total:'';
   svg.setAttribute('aria-valuenow',String(i+1));
   svg.setAttribute('aria-valuetext',[time.textContent,...legend.map((s,n)=>s+' '+values[n].textContent),online?.textContent].filter(Boolean).join(', '));
  }
  svg.onpointermove=svg.onpointerdown=e=>{
   const rect=svg.getBoundingClientRect();
   const at=start+span*(e.clientX-rect.left)/rect.width;
   show(nearestHistoryPoint(points,at));
  };
  svg.onkeydown=e=>{
   const next=chartKeyIndex(e,index,points.length);
   if(next!==null)show(next);
  };
  show(points.length-1);
 }

 let refreshDevices=null;
 function mountDevices(root){
  const titles={hour:t('Час','Hour'),day:t('Сутки','Day'),week:t('Неделя','Week'),month:t('30 дней','30 days')};
  root.innerHTML=`<div class="mon-head"><h2>${sections().devices}</h2>
   <div class="mon-period" role="group" aria-label="${t('Период','Time period')}">${Object.entries(titles).map(([v,n])=>`<button type="button" data-device-span="${v}">${n}</button>`).join('')}</div></div>
   <div class="mon-controls mon-device-options"><label class="outlined-field"><span class="field-caption">${t('Устройство','Device')}</span>
   <select id="mon-device" disabled></select></label><span id="mon-device-status"></span></div>
   <div role="status" id="mon-device-note" class="mon-note"></div>
   <div id="mon-device-report"></div>
   <p class="mon-note">${t('Счётчики Tailscale показывают обмен этого роутера с узлом. Для LAN показаны счётчики Keenetic. Пропущенные интервалы и сбросы счётчиков исключены.','Tailscale counts traffic between this router and a peer. LAN shows Keenetic counters. Gaps and counter resets are excluded.')}</p>
   <button type="button" class="link" data-device-store>${t('Настроить сохранение истории','Configure history storage')}</button>`;
  const menu=$('#mon-device'),note=$('#mon-device-note'),body=$('#mon-device-report'),status=$('#mon-device-status');
  const buttons=$$('[data-device-span]',root);
  let device='',range='hour',seq=0,last=-Infinity;
  const active=()=>menu.isConnected&&session.authenticated&&page==='monitor'&&tab==='devices'&&epoch&&ts().monitor_epoch===epoch;
  function show(report){
   const list=report.devices||[],w=report.window;
   const source=row=>row.source==='lan'?'LAN':'Tailscale';
   const opt=row=>`<option value="${E(row.id)}">${E([source(row),row.name,row.address].filter(Boolean).join(' · '))}</option>`;
   replace(menu,(report.selected?'':`<option value="">${t('Выберите устройство','Select device')}</option>`)+list.map(opt).join(''));
   menu.disabled=!list.length;
   menu.value=device=report.selected||'';
   const item=list.find(x=>x.id===device);
   const stale=report.server_time-report.at>120;
   status.innerHTML=!item||stale||(!report.online&&item.source==='tailscale')?'':goodBadge(item.online);
   const messages=[];
   if(!report.at)messages.push(t('Ждём первый минутный замер.','Waiting for the first minute sample.'));
   else{
    if(stale)messages.push(t('Замер устарел.','Sample is stale.'));
    if(!report.lan_ok)messages.push(t('Нет свежих данных LAN.','No fresh LAN data.'));
    if(!report.online)messages.push(t('Tailscale не подключён.','Tailscale disconnected.'));
    if(report.limited)messages.push(t('Показаны первые 1024 устройства.','Showing the first 1,024 devices.'));
    if(report.archive_error)messages.push(t('Ошибка архива. Проверьте накопитель.','Archive error. Check storage.'));
    if(!item)messages.push(list.length?t('Выберите устройство из списка.','Select a listed device.'):t('Пока нет доступных устройств.','No devices available yet.'));
   }
   note.textContent=messages.join(' ');
   note.classList.toggle('mon-attention',!!report.at&&!!messages.length);
   if(!item||!w){body.replaceChildren();return}
   const total=(key,title)=>`<div><strong>${title}</strong><span>${w.seconds?bytes(w[key]):'—'}</span></div>`;
   const logs=(w.breaks||[]).map(b=>`<div class="mon-event" role="listitem"><time>${date(b.start)}</time><span>${b.end?date(b.end):'—'}</span>
    ${tag(b.end?t('Восстановлено','Reconnected'):t('Нет связи','Disconnected'),b.end?'good':'warn')}<small>${elapsed((b.end||report.server_time)-b.start)}</small></div>`);
   body.innerHTML=`<div class="mon-totals">${total('rx',t('Получено','Received'))}${total('tx',t('Отправлено','Sent'))}
    <div><strong>${t('Время учёта','Measured time')}</strong><span>${elapsed(w.seconds)}</span></div></div>
    <h2>${t('Средняя скорость','Average speed')} · ${elapsed(w.step)}</h2>
    <div id="mon-device-speed"></div>
    <p class="mon-note">${date(w.start)} — ${date(report.server_time)} · ${report.archived?t('Суточные итоги сохраняются','Daily totals saved'):t('До перезапуска панели','Until the panel restarts')}</p>
    <h2>${t('Обрывы соединения','Disconnects')}</h2>
    ${logs.length?'<div role="list">'+logs.join('')+'</div>':'<p class="mon-note">'+t('Нет подтверждённых обрывов за период.','No confirmed disconnects in this period.')+'</p>'}
    <p class="mon-note">${t('Последние 16 отключений с запуска панели. Два замера подряд вне сети, включая переход в сон.','Last 16 disconnects since startup. Two offline samples in a row, including devices going to sleep.')}</p>`;
   chart($('#mon-device-speed'),'speed',w.points,{start:w.start,step:w.step,server_time:report.server_time});
  }
  refreshDevices=async(force=false)=>{
   if(!active()||document.hidden||(!force&&(performance.now()-last<30000||$('svg:focus',body))))return;
   const request=++seq;
   last=performance.now();
   if(force){
    body.replaceChildren();status.replaceChildren();
    note.textContent=t('Загрузка…','Loading…');
   }
   for(const b of buttons)b.setAttribute('aria-pressed',String(b.dataset.deviceSpan===range));
   try{
    const reply=await api('/api/monitor/devices?'+new URLSearchParams({device,period:range,epoch}));
    if(!active()||request!==seq)return;
    if(reply?.epoch!==epoch||reply.period!==range||(device&&reply.selected&&device!==reply.selected))throw Error();
    show(reply);
   }catch{
    if(active()&&request===seq){
     status.replaceChildren();
     last=performance.now()-20000;
     note.classList.add('mon-attention');
     note.textContent=t('Не удалось обновить данные устройства.','Could not update device traffic.');
    }
   }
  };
  menu.onchange=()=>{device=menu.value;void refreshDevices(true)};
  for(const button of buttons)button.onclick=()=>{range=button.dataset.deviceSpan;void refreshDevices(true)};
  $('[data-device-store]',root).onclick=()=>{switchTab('history');$('#mon-performance')?.scrollIntoView({block:'center'})};
  void refreshDevices(true);
 }
 function historyFrame(){
  const titles={hour:t('Час','Hour'),day:t('Сутки','Day'),week:t('Неделя','Week')};
  return '<div class="mon-head"><h2>'+t('Скорость соединения','Connection speed')+'</h2>'+
   '<div class="mon-period" role="group" aria-label="'+t('Период','Time period')+'">'+
   Object.keys(periods).map(p=>'<button type="button" data-period="'+p+'">'+titles[p]+'</button>').join('')+'</div></div>'+
   '<p id="mon-history-state" class="mon-note" role="status"></p><div id="mon-speed"></div>'+
   '<div id="mon-performance"></div>'+
   '<div id="mon-paths"></div><h2>'+t('Фоновая проверка связи','Background connection check')+'</h2>'+
   '<div class="mon-controls"><details id="mon-peer-picker" hidden><summary></summary><div id="mon-peer-options"></div></details>'+
   '<label class="outlined-field"><span class="field-caption">'+t('Устройство Tailscale','Tailscale device')+'</span>'+
   '<select id="mon-watch" disabled></select></label><button type="button" id="mon-apply" class="primary" disabled>'+uiText('Сохранить')+'</button></div>'+
   '<p id="mon-watch-note" class="mon-note"></p><div id="mon-peer-results"></div><div id="mon-latency"></div>';
 }
 let targetRevision='',qualityID='',pathCheck=null,checkingPath=false;
 const samePeers=(a,b)=>Array.isArray(a)&&a.length===b.length&&a.every((id,i)=>id===b[i]);
 function syncPeerPicker(btn){
  const picker=$('#mon-peer-picker'),root=$('#mon-peer-options');
  const current=historyData.targets,draft=targetDraft??current;
  const stale=targetDraft!==null&&targetRevision!==historyData.target_revision;
  const list=peers().filter(p=>p.ID&&address(p));
  const unknown=draft.filter(id=>!list.some(p=>p.ID===id));
  const caption=t('Выбрать устройства','Select devices')+' · '+draft.length+' / 4';
  $('summary',picker).textContent=caption;
  replace(root,[...unknown.map(ID=>({ID})),...list].map(p=>{
   const info=address(p)?E(name(p))+'<small>'+E(address(p))+(p.Online===false?t(' · Не в сети',' · Offline'):'')+'</small>':t('Устройство недоступно','Device unavailable');
   return '<label><input type="checkbox" value="'+E(p.ID)+'"><span>'+info+'</span></label>';
  }).join('')||'<p class="mon-note">'+t('Нет доступных устройств','No available devices')+'</p>');
  for(const item of $$('input',root)){
   item.checked=draft.includes(item.value);
   item.disabled=targetBusy||historyFailed||stale||(!item.checked&&draft.length>=4);
  }
  btn.disabled=targetBusy||historyFailed||stale||unknown.length>0||samePeers(current,draft);
  const deleting=current.some(id=>!draft.includes(id));
  const warning=deleting?t('После сохранения история снятых с проверки устройств будет удалена. ','Saving removes the history of deselected devices. '):'';
  const note=$('#mon-watch-note');
  note.classList.toggle('mon-attention',stale||deleting);
  if(stale){
   replace(note,t('В другой вкладке изменили выбор. ','Selection changed in another tab. ')+'<button type="button" class="link" id="mon-peer-reload">'+t('Принять изменения','Load changes')+'</button>');
  }else replace(note,warning+t('По одному запросу TSMP в минуту для каждого устройства в сети. Пропущенные проверки в потери не входят.','One TSMP probe per minute for each online device. Skipped probes do not count as loss.'));
 }
 function pathEvidence(row){
  const recent=pathCheck&&historyData.server_time-pathCheck.at<300?pathCheck.data:null;
  const transition=row.derp_since?t('Переход на DERP · ','Switched to DERP · ')+date(row.derp_since):t('Соединение через DERP','Connected via DERP');
  let detail=t('Прямой путь не установлен. Проверьте UDP и NAT на этом роутере и на втором устройстве.','No direct path established. Check UDP and NAT on this router and on the other device.');
  if(recent?.busy)detail=t('Диагностика занята. Повторите через минуту.','Diagnostics busy. Retry in a minute.');
  else if(recent?.udp===false)detail=t('Роутер не получил ответа по UDP. Фильтрация UDP может мешать прямому соединению.','This router received no UDP reply. UDP filtering can prevent a direct connection.');
  else if(recent?.mapping_varies===true)detail=t('Внешний адрес или порт UDP меняется в зависимости от назначения. Такой NAT может мешать прямому соединению.','The external UDP address or port varies by destination. This kind of NAT can prevent a direct connection.');
  else if(recent?.udp===true)detail=t('UDP на этом роутере отвечает. Причина перехода не установлена. Проверьте NAT и сетевые ограничения второго устройства.','UDP responded on this router. The cause is unknown. Check NAT and network restrictions on the other device.');
  else if(recent)detail=t('Нет данных о доступности UDP. Причина перехода не установлена.','No UDP data available. The cause is unknown.');
  return '<div class="mon-path-detail"><strong>'+transition+'</strong><p>'+detail+'</p><button id="mon-peer-check" type="button" '+(checkingPath?'disabled':'')+'>'+
   (checkingPath?t('Идёт проверка…','Checking…'):t('Проверить UDP и NAT','Check UDP and NAT'))+'</button>'+(recent?' <time>'+stamp(pathCheck.at)+'</time>':'')+'</div>';
 }
 function paintPeerQuality(){
  const rows=historyData.peer_quality,root=$('#mon-peer-results'),plot=$('#mon-latency');
  const selectedRow=rows.find(p=>p.id===qualityID)||rows[0];
  qualityID=selectedRow?.id||'';
  if(!selectedRow){replace(root,'');plot.replaceChildren();return}
  const choice=rows.map(row=>{
   const p=peers().find(p=>p.ID===row.id);
   const desc=p?name(p):t('Недоступно','Unavailable');
   const connection=!p||p.Online===false?labels().offline:labels()[row.path]||'—';
   return '<button type="button" data-quality="'+E(row.id)+'" aria-pressed="'+(row.id===qualityID)+'"><strong>'+E(desc)+'</strong><small>'+E(connection)+' · '+ms(row.latency)+'</small></button>';
  }).join('');
  const q=selectedRow;
  const stats=[[t('Ответы','Replies'),q.answers+' / '+q.attempts],[t('Задержка','Latency'),ms(q.latency)],
   [t('Потери','Loss'),metric(q.loss)?q.loss.toLocaleString(panelLocale,{maximumFractionDigits:1})+'%':'—'],[t('Джиттер','Jitter'),ms(q.jitter)]];
  const connected=peers().some(p=>p.ID===q.id&&p.Online);
  replace(root,'<div class="mon-peer-list" role="group" aria-label="'+t('Устройства','Devices')+'">'+choice+'</div>'+
   '<dl class="mon-peer-stats">'+stats.map(([label,value])=>'<div><dt>'+label+'</dt><dd>'+E(value)+'</dd></div>').join('')+'</dl>'+
   (connected&&q.path==='derp'?pathEvidence(q):'')+
   '<p class="mon-note">'+t('За выбранный период. Джиттер — средняя разница задержек между соседними успешными проверками.','For the selected period. Jitter is the mean absolute latency change between adjacent successful probes.')+'</p>');
  chart(plot,'peer',q.points);
 }
 async function checkPeerPath(){
  if(!historyData||checkingPath||!epoch||!session.authenticated)return;
  const gen=generation;
  checkingPath=true;
  paintPeerQuality();
  try{
   const reply=await api('/api/monitor/peer-path',{epoch});
   if(gen!==generation||!session.authenticated||reply?.epoch!==epoch)return;
   pathCheck=reply.check;
  }catch{
   if(gen===generation)toast(t('Не удалось проверить UDP и NAT','Could not check UDP and NAT'),true);
  }finally{
   if(gen===generation){
    checkingPath=false;
    if(tab==='history'&&historyData?.peer_quality&&$('#mon-peer-results'))paintPeerQuality();
   }
  }
 }
 function bindPeers(){
  $('#mon-peer-options').onchange=e=>{
   if(!historyData||targetBusy||!e.target.matches('input[type=checkbox]'))return;
   const id=e.target.value,draft=targetDraft??historyData.targets;
   if(!targetDraft)targetRevision=historyData.target_revision;
   targetDraft=e.target.checked?[...draft,id]:draft.filter(v=>v!==id);
   if(samePeers(targetDraft,historyData.targets)){targetDraft=null;targetRevision=''}
   syncWatch();
  };
  $('#mon-watch-note').onclick=e=>{
   if(e.target.id!=='mon-peer-reload')return;
   targetDraft=null;targetRevision='';syncWatch();
  };
  $('#mon-peer-results').onclick=e=>{
   if(e.target.id==='mon-peer-check'){void checkPeerPath();return}
   const item=e.target.closest('button[data-quality]');
   if(!item||!historyData)return;
   qualityID=item.dataset.quality;
   paintPeerQuality();
   $('[data-quality][aria-pressed=true]')?.focus({preventScroll:true});
  };
 }
 function syncWatch(){
  const menu=$('#mon-watch');
  if(!menu)return;
  const btn=$('#mon-apply');
  if(!historyData){menu.disabled=btn.disabled=true;return}
  const multi=Array.isArray(historyData.targets)&&!!historyData.target_revision;
  $('#mon-peer-picker').hidden=!multi;
  menu.parentElement.hidden=multi;
  if(multi){syncPeerPicker(btn);return}
  const current=historyData.target||'',draft=targetDraft??current;
  const list=peers().filter(p=>p.ID&&address(p));
  const available=id=>!id||list.some(p=>p.ID===id);
  const html='<option value="">'+t('Выключено','Off')+'</option>'+
   (!available(draft)?'<option value="'+E(draft)+'" disabled>'+t('Устройство недоступно','Device unavailable')+'</option>':'')+
   list.map(p=>'<option value="'+E(p.ID)+'">'+E(name(p))+' · '+E(address(p))+(p.Online===false?t(' · Не в сети',' · Offline'):'')+'</option>').join('');
  replace(menu,html);
  if(menu.value!==draft)menu.value=draft;
  menu.disabled=targetBusy||historyFailed;
  btn.disabled=menu.disabled||draft===current||!available(draft);
  const activePeer=list.find(p=>p.ID===current);
  const text=current?t('Устройство для проверки — ','Selected device — ')+(activePeer?name(activePeer):t('недоступно','unavailable'))+'. ':'';
  const reset=current&&draft!==current?t('После сохранения замеры задержки и потерь начнутся заново. ','Saving this change will reset latency and loss history. '):'';
  $('#mon-watch-note').textContent=text+reset+t('Один запрос TSMP в минуту, когда устройство в сети. Потери считаются по запросам без ответа.','One TSMP probe per minute while the device is online. Loss is the share of unanswered probes.');
 }
 function paintHistory(){
  if(!historical()||!$('#mon-history-state'))return;
  const message=$('#mon-history-state');
  message.textContent=historyFailed||failed?t('Не удалось обновить историю. Проверьте подключение и повторите попытку.','Unable to refresh history. Check your connection and try again.'):
   !historyData?t('Загрузка истории…','Loading history…'):
   tab==='history'?t('Интервал замеров на графике · ','Chart interval · ')+elapsed(historyData.step)+
    (historyData.points?.length?t('. Выберите время на графике касанием, мышью или стрелками.','. Select a time on the chart by touch, mouse or arrow keys.'):''):'';
  message.classList.toggle('mon-attention',historyFailed||failed);
  message.hidden=!message.textContent;
  if(tab==='events'){replace($('#mon-body'),eventLog());paintPresence();$('[data-thermal]',$('#mon-body')).onclick=()=>switchTab('recovery');return}
  for(const b of $$('[data-period]'))b.setAttribute('aria-pressed',String(period===b.dataset.period));
  syncWatch();
  const root=$('#mon-speed');
  if(!historyData){
   root.replaceChildren();
   $('#mon-performance').replaceChildren();
   $('#mon-latency').replaceChildren();
   if($('#mon-peer-results'))replace($('#mon-peer-results'),'');
   $('#mon-paths').replaceChildren();
   return;
  }
  if(root._sample===historyData||$('.mon-history-plot svg:focus,.perf-charts svg:focus'))return;
  root._sample=historyData;
  chart(root,'speed');
  if(typeof panelPerformance!=='undefined')panelPerformance.history($('#mon-performance'),historyData,()=>{historyAt=-Infinity;void loadHistory(true)});
  $('#mon-paths').innerHTML=pathTotals();
  if(Array.isArray(historyData.peer_quality))paintPeerQuality();
  else if(historyData.target)chart($('#mon-latency'),'quality');
  else $('#mon-latency').replaceChildren();
  const exporter=$('#mon-export-section');
  if(exporter&&!exporter.hasChildNodes()&&typeof panelMonitorExport!=='undefined'){
   exporter.innerHTML=panelMonitorExport.view(!!historyData.token_enabled);
   panelMonitorExport.mount(enabled=>{if(historyData)historyData.token_enabled=enabled});
  }
 }
 async function loadHistory(force=false){
  if(!historical()||!epoch||!session.authenticated||document.hidden||targetBusy||!snapshot?.history?.enabled)return;
  if(!force&&(historyBusy||performance.now()-historyAt<30000))return;
  const id=++historySeq;
  historyBusy=true;
  historyAt=performance.now();
  try{
   const next=await api('/api/monitor/history?period='+period);
   if(id!==historySeq||!session.authenticated)return;
   if(next?.epoch!==epoch||next?.period!==period||!Number.isFinite(next?.server_time)||!(next.step>0))throw Error();
   historyData=next;
   historyFailed=false;
   if(snapshot?.history&&Array.isArray(next.alerts))snapshot.history.alerts=next.alerts;
  }catch{
   if(id===historySeq)historyFailed=true;
  }finally{
   if(id===historySeq){historyBusy=false;paint()}
  }
 }
 async function saveTarget(){
  if(!historyData||targetBusy||targetDraft==null||targetDraft===historyData.target||!session.authenticated||!epoch)return;
  const gen=generation,target=targetDraft,multi=Array.isArray(target);
  if(multi&&($('#mon-apply').disabled||targetRevision!==historyData.target_revision))return;
  ++historySeq;
  targetBusy=true;historyBusy=false;
  syncWatch();
  try{
   const saved=await api('/api/monitor/target',multi?{targets:target,epoch,revision:targetRevision}:{target,epoch});
   if(gen!==generation||!session.authenticated)return;
   if(multi?!samePeers(saved?.targets,target):saved?.target!==target)throw Error();
   targetDraft=null;targetRevision='';
   if(multi)$('#mon-peer-picker')?.removeAttribute('open');
   historyData=null;
   toast(t('Фоновая проверка сохранена','Background check saved'));
  }catch{
   if(gen===generation)toast(t('Не удалось подтвердить выбор устройства. Проверьте настройки.','Could not confirm the selected device. Check the settings.'),true);
  }finally{
   if(gen===generation){
    targetBusy=false;historyAt=-Infinity;
    paintHistory();
    void loadHistory(true);
   }
  }
 }
 function bindHistory(){
  for(const b of $$('[data-period]'))b.onclick=()=>{
   if(period===b.dataset.period&&!historyFailed)return;
   period=b.dataset.period;
   historyData=null;historyFailed=false;
   paintHistory();
   void loadHistory(true);
  };
  bindPeers();
  $('#mon-watch').onchange=e=>{targetDraft=e.target.value;syncWatch()};
  $('#mon-apply').onclick=saveTarget;
 }

 function frame(){
  const root=$('#mon-content');
  if(!root)return;
  for(const b of $$('[data-mon]'))b.setAttribute('aria-pressed',String(tab===b.dataset.mon));
  root.dataset.section=tab;
  if(tab==='devices'){mountDevices(root);return}
  if(tab==='ha'){panelSubnetHA.mount(root,epoch);return}
  if(tab==='path'){panelPathDiagnostics.mount(root,epoch);return}
  if(tab==='relay'){panelPeerRelay.mount(root,epoch);return}
  if(tab==='recovery'){panelRecovery.mount(root,epoch);return}
  if(tab==='routes'){
   root.innerHTML=`<div class="mon-controls"><input type="search" id="mon-filter" aria-label="${t('Поиск маршрута','Find route')}" placeholder="${t('Подсеть или устройство','Subnet or device')}" value="${E(filter)}">
     <label><input type="checkbox" id="mon-overlap" ${issuesOnly?'checked':''}> ${t('Только пересечения','Overlaps only')}</label></div><div id="mon-body"></div>`;
   $('#mon-filter').oninput=e=>{filter=e.target.value;paint()};
   $('#mon-overlap').onchange=e=>{issuesOnly=e.target.checked;paint()};
  }else if(tab==='events'){
   presenceOffset=summaryOffset=0;
   root.innerHTML='<p id="mon-history-state" class="mon-note" role="status"></p>'+presenceFrame()+'<div id="mon-body"></div>';
  }else if(tab==='history'){
   root.innerHTML=`${historyFrame()}<h2>${t('Проверка вручную','Manual check')}</h2>
    <div class="mon-controls"><select id="mon-target" aria-label="${t('Устройство','Device')}"></select>
     <button id="mon-measure"></button></div><div id="mon-body" role="status"></div>
    <p class="mon-note">${t('Серия из 5 запросов. Последние 30 проб хранятся во вкладке до смены устройства. Отсутствие ответа может означать фильтрацию ICMP.','Five requests per run. This tab keeps the last 30 probes until you switch devices. Unanswered requests may reflect ICMP filtering.')}</p>
    ${trafficView()}<div id="mon-export-section"></div>`;
   bindHistory();
   $('#mon-target').onchange=e=>{selectPeer(e.target.value);paint()};
   $('#mon-measure').onclick=measure;
  }else{
   root.innerHTML='<div id="mon-body"></div>';
   if(tab==='map')root.insertAdjacentHTML('beforeend',`<a href="#peers">${t('Открыть таблицу клиентов','Open client table')} ›</a>`);
  }
 }
 function syncTargets(){
  const menu=$('#mon-target'),btn=$('#mon-measure'),list=targets();
  if(!list.some(p=>p.ID===selected))selectPeer(list[0]?.ID||'');
  const html=list.map(p=>`<option value="${E(p.ID)}">${E(name(p))} · ${E(address(p))}</option>`).join('')||
   `<option value="">${t('Нет доступных устройств','No online devices')}</option>`;
  replace(menu,html);
  menu.value=selected;
  menu.disabled=series||!list.length;
  btn.textContent=series?t('Остановить','Stop'):t('Проверить задержку','Measure latency');
  btn.disabled=!epoch||!selected||active||ts().backend_state!=='Running';
 }
 const painted=new WeakMap();
 function replace(el,html){
  if(el&&painted.get(el)!==html){el.innerHTML=html;painted.set(el,html)}
 }
 function paint(){
  if(!data||!session.authenticated)return;
  if(page==='overview'){replace($('#mon-summary'),summaryContent());return}
  if(page!=='monitor'||!$('#mon-content'))return;
  const b=$('#mon-run');
  b.disabled=active||series||!epoch;
  b.textContent=active?t('Идёт проверка…','Checking…'):t('Проверить сеть','Run checks');
  $('#mon-save').disabled=active||!snapshot;
  const w=notices();
  replace($('#mon-notice'),w.length?`<ul>${w.map(x=>`<li>${E(x)}</li>`).join('')}</ul>`:'');
  replace($('#mon-alert-count'),String(historyAlerts().length+panelRecovery.alerts(data.recovery).length||''));
  if(tab==='devices'){void refreshDevices?.();return}
  if(tab==='ha'){panelSubnetHA.tick();return}
  if(tab==='path'){panelPathDiagnostics.tick();return}
  if(tab==='relay'){panelPeerRelay.tick();return}
  if(tab==='recovery'){panelRecovery.tick();return}
  if(historical()){
   paintHistory();
   void loadHistory();
   if(tab==='events')return;
  }
  if(tab==='history')syncTargets();
  replace($('#mon-body'),({map:networkMap,routes:routeList,history:latency,checks})[tab]());
 }
 function resetTools(){
  refreshDevices=null;
  panelRecovery.reset();
  if(typeof panelSubnetHA!=='undefined')panelSubnetHA.reset();
  if(typeof panelPathDiagnostics!=='undefined')panelPathDiagnostics.reset();
  if(typeof panelPeerRelay!=='undefined')panelPeerRelay.reset();
 }
 function switchTab(next){
  if(next!==tab){
   if(tab==='recovery'&&!panelRecovery.leave())return false;
   if(tab==='relay'&&!panelPeerRelay.leave())return false;
   if(tab==='ha'&&!panelSubnetHA.leave())return false;
   resetTools();stop();tab=next;frame();
  }
  paint();return true;
 }
 async function collect(manual){
  if(active||!session.authenticated||!data||(!manual&&(passive||performance.now()-lastRequest<20000)))return;
  const gen=generation;
  if(manual){if(!switchTab('checks'))return;active=true;checkError=false;paint()}
  else passive=true;
  lastRequest=performance.now();
  try{
   const next=manual?await api('/api/monitor/check',{}):await api('/api/monitor');
   if(gen!==generation||!session.authenticated)return;
   if(!next?.sample?.data||next.epoch!==ts().monitor_epoch)throw Error();
   if(!manual&&active)return;
   if(!snapshot||next.sample.at>=snapshot.sample.at||manual){
    if(!manual&&fresh()&&(!next.checks||next.checks.at<snapshot.checks.at)){
     next.checks=snapshot.checks;next.expires=snapshot.expires;
    }else if(next.checks){
     previouslyChecked=true;
     const age=(next.server_time??Date.now()/1000)-next.checks.at;
     next.expires=performance.now()+Math.max(0,300-Math.max(0,age))*1000;
    }
    snapshot=next;failed=false;
   }
   if(manual&&!next.checks)checkError=true;
  }catch{
   if(gen!==generation)return;
   if(manual){checkError=true;if(snapshot)snapshot.checks=null}
   else if(!active){failed=true;snapshot=null}
  }finally{
   if(gen===generation){
    if(manual)active=false;else passive=false;
    paint();
   }
  }
 }
 function tick(){
  if(!data||!session.authenticated||!['monitor','overview'].includes(page))return;
  paint();
  if(epoch&&!document.hidden)void collect(false);
 }
 function mount(){
  if(page!=='monitor'){resetTools();stop()}
  else{
   $('#mon-run').onclick=()=>void collect(true);
   $('#mon-save').onclick=download;
   for(const b of $$('[data-mon]'))b.onclick=()=>switchTab(b.dataset.mon);
   frame();
  }
  tick();
 }
 function reset(){
  resetTools();generation++;epoch='';snapshot=null;active=passive=failed=checkError=false;
  historySeq++;historyData=null;historyBusy=historyFailed=targetBusy=false;
  historyAt=-Infinity;targetDraft=null;period='hour';
  targetRevision=qualityID='';pathCheck=null;checkingPath=false;
  if(typeof panelMonitorExport!=='undefined')panelMonitorExport.reset();
  lastRequest=-Infinity;previouslyChecked=false;filter='';issuesOnly=false;tab='map';selectPeer('');
 }
 function observe(dashboard){
  const next=dashboard.tailscale.monitor_epoch||'';
  if(epoch!==next){
   reset();resetTraffic();epoch=next;
   if(page==='monitor'&&$('#mon-content'))frame();
  }
 }
 function unavailable(){
  reset();resetTraffic();failed=true;
  if(page==='monitor'&&$('#mon-content'))frame();
  paint();
 }
 document.addEventListener('visibilitychange',()=>{if(document.hidden&&series){stop();paint()}});
 return {summary,view,path,pathLabel,observe,mount,tick,reset,unavailable};
})();
