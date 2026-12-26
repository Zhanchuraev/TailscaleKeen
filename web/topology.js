// The local client is the only vantage point. Never infer links between remote peers.
const topologyPanel=(()=>{
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const title=p=>p?.HostName||p?.DNSName||p?.TailscaleIPs?.[0]||'—';
 const ip=p=>p?.TailscaleIPs?.[0]||'';
 const key=p=>String(p.ID);
 const size=8;
 let epoch='',samples=new Map(),request=null,selected='',offset=0,measurement='',root=null;
 function reset(){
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
  </section>`;
 }
 const current=()=>data.tailscale.peers.find(p=>key(p)===selected);
 function select(id){
  if(id===selected)return;
  request?.abort();request=null;measurement='';selected=id;
 }
 function tick(){
  if(!root?.isConnected)return;
  const ts=data.tailscale,now=performance.now();
  if(epoch!==ts.monitor_epoch||!ts.online){
   select('');samples.clear();epoch=ts.monitor_epoch;offset=0;
  }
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
