'use strict';
const panelPathDiagnostics=(()=>{
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const num=n=>Number.isFinite(n)?n.toLocaleString(panelLocale,{maximumFractionDigits:1}):'—';
 const ms=n=>Number.isFinite(n)?num(n)+t(' мс',' ms'):'—';
 const pairs=rows=>'<dl>'+rows.map(([k,v])=>`<div><dt>${E(k)}</dt><dd>${E(v)}</dd></div>`).join('')+'</dl>';
 const notes=lines=>'<ul>'+lines.map(s=>`<li>${E(s)}</li>`).join('')+'</ul>';
 const stamp=at=>`<p class="mon-note">${E(date(at))}</p>`;
 let root=null,epoch='',request=null,signature='',selected='',address='';
 function reset(){
  request?.abort();request=null;root=null;epoch=signature=selected=address='';
 }
 function routeResult(r){
  const q=r.icmp,paths={direct:t('Напрямую','Direct'),derp:'DERP',relay:'Peer Relay'};
  const path=k=>Object.hasOwn(paths,k)?paths[k]:t('Нет данных','Unknown');
  const bytes=n=>n?num(n)+t(' байт',' bytes'):'—';
  const hints=[],rows=[
    [t('Путь до и после','Path before and after'),path(r.before)+' → '+path(r.after)],
    [t('Отклик Tailscale (TSMP)','Tailscale response (TSMP)'),ms(r.tsmp_ms)],
    [t('MTU интерфейса','Interface MTU'),bytes(q.mtu)],
    [t('Подтверждённый размер IPv4','Confirmed IPv4 size'),bytes(q.confirmed)]
  ];
  if(q.sent>0){
   rows.push([t('Ответы ICMP','ICMP replies'),q.received+' / '+q.sent],
     [t('Без ответа','Unanswered'),num(100*(q.sent-q.received)/q.sent)+'%'],
     [t('Средняя задержка','Mean latency'),ms(q.mean_ms)],
     [t('Средняя разница соседних ответов','Mean change between replies'),ms(q.variation_ms)]);
  }
  if(Number.isFinite(r.cpu))rows.push([t('Нагрузка CPU роутера','Router CPU'),num(r.cpu)+'%']);
  if(Number.isFinite(r.client_cpu))rows.push([t('Доля CPU клиента Tailscale','Tailscale CPU share'),num(r.client_cpu)+'%']);
  if(q.state==='unsupported'||q.state==='error')hints.push(t('ICMP с запретом фрагментации недоступен. Проверьте туннель и права на сетевые сокеты.','ICMP with DF is unavailable. Check the tunnel and socket permissions.'));
  if(q.state==='partial')hints.push(t('Проверка размера не завершена. Показаны полученные ответы.','Size test incomplete. Available replies are shown.'));
  if(q.sent&&q.received===0)hints.push(Number.isFinite(r.tsmp_ms)?
   t('Tailscale отвечает. Проверьте разрешение ICMP на устройстве и в правилах сети.','Tailscale replied. Check device and network permissions for ICMP.'):
   t('Нет ответов. Проверьте доступ к устройству. Блокировка ICMP также возможна.','No replies. Check access to the device. ICMP may also be filtered.'));
  else if(q.received<q.sent)hints.push(t('Часть проб без ответа. Повторите проверку, сравните потери на графике и состояние Wi-Fi.','Some probes went unanswered. Repeat the check and compare loss history and Wi-Fi conditions.'));
  if(q.confirmed&&q.confirmed<q.limit)hints.push(t('Крупные пакеты не подтверждены. Возможны меньший MTU, фильтрация или потери. Повторите до изменения настроек.','Larger packets unconfirmed. Possible lower MTU, filtering or loss. Repeat before changing settings.'));
  if(q.mean_ms>=150||q.variation_ms>=30)hints.push(t('Большая задержка или её разброс могут замедлять загрузку. Сравните с другим узлом.','High latency or variation can slow downloads. Compare with another peer.'));
  if(r.after==='derp'||r.after==='relay')hints.push(t('Во время проверки активен ретранслятор. Во вкладке «История» проверьте доступность UDP и сравните с прямым соединением.','A relay was active during the test. Check UDP availability in History and compare with a direct path.'));
  if(r.cpu>=85)hints.push(t('Высокая нагрузка на роутер. Повторите замер без параллельной передачи данных.','High CPU usage. Repeat without concurrent transfers.'));
  if(!hints.length)hints.push(t('В этой серии явной причины замедления нет. Для проверки пропускной способности между роутерами откройте «Мои роутеры» → «Скорость».','No obvious bottleneck in this sample. For throughput between routers, use My routers → Speed.'));
  const states={echo:t('Ответ','Reply'),timeout:t('Нет ответа','No reply'),too_large:t('Размер отклонён системой','Size rejected locally')};
  const trace=q.checks?.length?`<details><summary>${t('Проверенные размеры','Sizes tested')}</summary>${pairs(q.checks.map(v=>[bytes(v.size),states[v.state]||'—']))}</details>`:'';
  return stamp(r.at)+pairs(rows)+trace+notes(hints);
 }
 function dnsResult(r){
  const d=r.dns,labels={public:t('Публичный адрес','Public address'),matched:t('Контрольное правило сработало','Test rewrite matched'),sink:t('Нулевой или локальный адрес','Null or loopback address'),other:t('Особый адрес','Special address'),empty:t('Нет A-записи для имени','No A record for this name'),mixed:t('Разные типы адресов','Mixed results'),nxdomain:'NXDOMAIN',servfail:'SERVFAIL',refused:'REFUSED',timeout:t('Истекло время ожидания','Timed out'),invalid:t('Неполный или неверный ответ','Incomplete or invalid reply'),error:t('DNS недоступен','DNS unavailable')};
  const label=k=>Object.hasOwn(labels,k)?labels[k]:'—';
  const rows=[['AdGuard Home',d.process?t('Процесс запущен','Process running'):t('Процесс не обнаружен','Process not detected')],['example.org',label(d.control)],['doubleclick.net',label(d.advert)],['tsk-probe.test',label(d.marker)]];
  const hints=[d.marker==='matched'?t('Локальный DNS вернул контрольный адрес 192.0.2.123. Если правило стоит только в AdGuard Home, запрос прошёл через него.','The local DNS returned the test address 192.0.2.123. If the rule only exists in AdGuard Home, the query passed through it.'):
   t('Контрольная подмена не обнаружена. Без отдельного правила участие AdGuard Home определить нельзя.','Test rewrite not detected. A specific rule is needed to verify AdGuard Home participation.')];
  if(d.control!=='public')hints.push(t('Обычное имя не дало публичный адрес. Проверьте локальный DNS перед оценкой фильтрации.','Control name produced no public address. Check local DNS before interpreting filtering.'));
  else if(d.advert==='public')hints.push(t('Рекламное имя вернуло публичный адрес. Проверьте списки и исключения DNS.','The advertising name returned a public address. Review DNS lists and exceptions.'));
  else if(['sink','nxdomain','refused'].includes(d.advert))hints.push(t('Ответ для рекламного имени похож на блокировку. Так может отвечать и вышестоящий DNS.','The ad name response is consistent with blocking. An upstream DNS server may also produce this result.'));
  else hints.push(t('Данных недостаточно для оценки блокировки.','Not enough data to assess blocking.'));
  return stamp(r.at)+pairs(rows)+notes(hints);
 }
 function controls(){
  const busy=!!request;
  $('#diag-go').disabled=busy||!selected||!epoch;
  $('#diag-dns').disabled=busy||!epoch;
  $('#diag-cancel').hidden=!busy;
 }
 function cancel(){
  if(!request)return;
  request.abort();request=null;
  $('#diag-status').textContent=t('Проверка отменена.','Check cancelled.');
  controls();
 }
 function tick(){
  if(!root?.isConnected||!$('#diag-peer',root))return;
  const peers=(data?.tailscale?.peers||[]).filter(p=>p.Online===true&&!p.Expired&&p.ID&&p.ID!==data.tailscale.self?.ID).map(p=>[String(p.ID),(p.TailscaleIPs||[]).find(ip=>/^100\.(?:6[4-9]|[7-9]\d|1[01]\d|12[0-7])\.\d+\.\d+$/.test(ip)&&ip!=='100.100.100.100'),p.HostName||p.DNSName||'']).filter(a=>a[1]);
  const key=JSON.stringify(peers);
  if(signature!==key){
   signature=key;
   const select=$('#diag-peer'),prior=selected;
   select.innerHTML=`<option value="">${peers.length?t('Выберите устройство','Select device'):t('Нет узлов IPv4 в сети','No online IPv4 peers')}</option>`+peers.map(([id,ip,name])=>`<option value="${E(id)}" data-ip="${E(ip)}">${E(name?name+' · '+ip:ip)}</option>`).join('');
   selected=peers.some(([id,ip])=>id===prior&&ip===address)?prior:'';
   select.value=selected;
   if(prior&&!selected){cancel();address='';$('#diag-route-out').replaceChildren();$('#diag-status').textContent=t('Устройство изменилось. Выберите его заново.','Peer changed. Select it again.')}
  }
  controls();
 }
 async function start(kind){
  if(request||!epoch||(kind==='path'&&!selected))return;
  const ctrl=request=new AbortController(),payload={kind,epoch};
  if(kind==='path')payload.id=selected;
  const box=$(kind==='path'?'#diag-route-out':'#diag-dns-out'),status=$('#diag-status');
  box.before(status.parentElement);
  box.replaceChildren();controls();
  status.textContent=t('Идёт проверка…','Checking…');
  const timer=setTimeout(()=>ctrl.abort(),38000);
  try{
   const r=await api('/api/monitor/path-diagnostics',payload,ctrl.signal);
   if(request!==ctrl||!box.isConnected)return;
   if(r?.epoch!==epoch||r.kind!==kind||!Number.isFinite(r.at)||(kind==='path'?(!r.icmp?.state||r.id!==selected):!r.dns?.control))throw Error();
   box.innerHTML=kind==='path'?routeResult(r):dnsResult(r);
   status.textContent=t('Проверка завершена.','Check complete.');
  }catch(e){
   if(request!==ctrl||!box.isConnected)return;
   status.textContent=e.status===409?t('Сеть изменилась. Обновите список устройств.','Network changed. Refresh the device list.'):e.status===503?t('Роутер занят. Повторите проверку позже.','Router busy. Try again later.'):t('Проверка не завершена. Обновите панель и повторите.','Check incomplete. Refresh the panel and try again.');
  }finally{clearTimeout(timer);if(request===ctrl){request=null;controls()}}
 }
 function mount(el,key){
  reset();root=el;epoch=key;
  root.innerHTML=`<h2>${t('Потери и MTU до устройства','Packet loss and MTU to a peer')}</h2>
  <div class="mon-controls"><select id="diag-peer" aria-label="${t('Устройство Tailscale','Tailscale device')}"></select>
  <button type="button" class="primary" id="diag-go">${t('Проверить путь','Check path')}</button></div>
  <p class="mon-note">${t('До 32 секунд. Восемь коротких эхо-запросов и серия IPv4 с запретом фрагментации. Показывается наибольший подтверждённый размер внутри туннеля. Внешний MTU провайдера может отличаться.','Up to 32 seconds. Eight small echoes and a series of IPv4 probes with DF. Shows the largest confirmed size inside the tunnel. Provider MTU may differ.')}</p>
  <div class="tr-result" id="diag-route-out"></div>
  <h2>${t('Фильтрация AdGuard Home','AdGuard Home filtering')}</h2>
  <p class="mon-note">${t('Запрашивает example.org, doubleclick.net и tsk-probe.test через 127.0.0.1 на порту 53. Клиенты LAN могут использовать другой DNS.','Queries example.org, doubleclick.net and tsk-probe.test through 127.0.0.1 on port 53. LAN clients may use a different DNS resolver.')}</p>
  <details class="tr-result"><summary>${t('Как точно проверить AdGuard Home','How to verify AdGuard Home')}</summary>
  <p>${t('При желании временно добавьте в пользовательские правила только в AdGuard Home эту строку. После проверки удалите её. Панель ничего не записывает.','Optionally add this temporary custom rule only in AdGuard Home. Remove it after testing. The panel does not change any rules.')}</p>
  <code>||tsk-probe.test^$dnsrewrite=NOERROR;A;192.0.2.123</code></details>
  <div class="mon-controls"><button type="button" id="diag-dns">${t('Проверить DNS','Check DNS')}</button></div>
  <div class="tr-result" id="diag-dns-out"></div>
  <div class="mon-controls"><span id="diag-status" role="status"></span><button type="button" id="diag-cancel" hidden>${t('Отмена','Cancel')}</button></div>`;
  $('#diag-peer').onchange=e=>{cancel();selected=e.target.value;address=e.target.selectedOptions[0]?.dataset.ip||'';$('#diag-route-out').replaceChildren();$('#diag-status').textContent='';controls()};
  $('#diag-go').onclick=()=>start('path');
  $('#diag-dns').onclick=()=>start('dns');
  $('#diag-cancel').onclick=cancel;
  tick();
 }
 return {mount,reset,tick};
})();
