'use strict';
const $=(s,r=document)=>r.querySelector(s), $$=(s,r=document)=>[...r.querySelectorAll(s)];
const E=x=>String(x??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
let session={}, data=null, page='overview', query='', activeJob=null, pendingPlan=null, refreshBusy=null, credentialsBusy=false, activeDevice=null;
let lanDraft=null, preparingPlan=false;
const pages={'automation':uiText("Автоматизация"),'path-choice':uiText("Приоритет сетей"),'topology':uiText("Карта сети"),fleet:uiText("Мои роутеры"),admin:uiText("Управление сетью"),profiles:uiText("Профили подключения"),monitor:uiText("Состояние сети"),serve:uiText("Порты и сервисы"),awg:'AmneziaWG',overview:uiText("Системный монитор"),exit:uiText("Выход в интернет"),peers:uiText("Клиенты"),files:uiText("Файлы"),cloud:uiText("Облако"),routes:uiText("Подсети и DNS"),publish:uiText("Публикация маршрутов"),routing:uiText("Карта маршрутов"),'lan-access':uiText("Доступ устройств"),native:uiText("Подключение Keenetic"),diagnostics:uiText("Диагностика"),logs:uiText("Журналы"),backups:uiText("Резервные копии"),system:uiText("Клиент и панель")};
const labels={accept_dns:uiText("Принимать DNS с сервера"),accept_routes:uiText("Принимать маршруты подсетей"),allow_lan:uiText("Доступ к своей LAN при использовании внешнего Exit node"),shields_up:uiText("Блокировать входящие подключения"),ssh:'Tailscale SSH',webclient:uiText("Встроенный веб-клиент"),snat:uiText("SNAT подсетей"),stateful:uiText("Фильтрация соединений")};
async function api(url,body,signal){
 const opt={headers:{},credentials:'same-origin',signal:signal||AbortSignal.timeout(45000)};
 if(url==='/api/dashboard'&&body===undefined)opt.headers['X-Panel-Jobs']='summary';
 if(url==='/api/awg'||url==='/api/updates')opt.cache='no-store';
 if(url==='/api/lan-handover'){opt.redirect='error';opt.mode='same-origin';opt.cache='no-store'}
 if(url==='/api/home-cloud'||url==='/api/headscale-deploy'||url==='/api/usb-replica'||url==='/api/fleet-extra'||url==='/api/access'||url==='/api/login'||url==='/api/admin'||url==='/api/public-links'||url==='/api/backup-store'||url==='/api/usb-manager'){opt.redirect='error';opt.mode='same-origin';opt.cache='no-store'}
 if(body!==undefined){opt.method='POST';opt.headers={'Content-Type':'application/json','X-CSRF-Token':session.csrf||''};opt.body=JSON.stringify(body)}
 let r;try{r=await fetch(url,opt)}catch(error){if(['AbortError','TimeoutError'].includes(error.name))throw Error(uiText("Роутер не ответил вовремя. Проверьте состояние операции перед повтором."));throw Error(uiText("Нет связи с панелью. Проверьте подключение к роутеру."))}
 let d;try{d=await r.json()}catch{throw Error(uiText("Роутер вернул неполный ответ. Проверьте соединение."))}
 if(!r.ok){if(r.status===401&&!url.endsWith('/login')&&!credentialsBusy&&session.authenticated){session.authenticated=false;void boot()}const error=Error(panelMessage(d.error)||uiText("Не удалось выполнить запрос"));error.status=r.status;error.otp=d.otp_required===true;
  if(url==='/api/actions/plan'&&r.status===409&&body?.action==='public_routes')error.routeConflict=d.route_conflicts?.length?{groups:d.route_conflicts}:d.route_conflict;
  if(url==='/api/actions/plan'&&body?.action==='fleet-control'&&body?.params?.action==='site'&&r.status===409)error.siteReady=d.error==='Обе настройки и объявление этой площадки уже действуют.';
  throw error}
 return d
}
function toast(text,bad=false){const p=document.createElement('div');p.className='toast'+(bad?' bad':'');p.textContent=text;$('#toasts').append(p);setTimeout(()=>p.remove(),6500)}
function date(t){return t?new Date(t*1000).toLocaleString(panelLocale,{day:'2-digit',month:'2-digit',hour:'2-digit',minute:'2-digit'}):'—'}
const trafficNumber=new Intl.NumberFormat(panelLocale,{maximumSignificantDigits:3});
const trafficUnits=['Б','КБ','МБ','ГБ','ТБ'].map(unit=>uiText(unit));
function bytes(n){n=Number(n)||0;let i=0;while(n>=1000&&i<4){n/=1000;i++}return trafficNumber.format(n)+' '+trafficUnits[i]}
function duration(n){if(!Number.isFinite(n)||n<0)return '—';return Math.floor(n/86400)+` ${uiText("д")} `+Math.floor(n%86400/3600)+` ${uiText("ч")}`}
function stateLabel(s){return {Running:uiText("Подключён"),Stopped:uiText("Отключён"),NeedsLogin:uiText("Нужен вход"),NeedsMachineAuth:uiText("Нужно одобрение"),Starting:uiText("Подключение"),NoState:uiText("Не настроен"),Unavailable:uiText("Недоступен")}[s]||s}
function connectionLabel(s){
 return s.backend_state==='Running'&&!s.online?uiText("Не в сети"):stateLabel(s.backend_state);
}
function showConnection(label,good){
 for(const badge of $$('#live-state,#overview-state')){
  if(badge.textContent!==label)badge.textContent=label;
  badge.className='status-badge '+(good?'good':'warn');
  badge.hidden=good&&badge.id==='live-state';
 }
}
let lastUpdateText='';
function renderConnectionStatus(){
 if(data.upload_notice)publicLinks.incoming(data.upload_notice);
 for(const el of $$('#overview-thermal,[data-local-thermal]')){
  el.textContent=thermalReading(data.system?.thermal);
  if(el.closest('[data-thermal-inline]'))el.parentElement.hidden=!data.system?.thermal;
 }
 const monitorLink=$('.nav-group a[data-page="monitor"]');
 if(monitorLink){
  if(Number.isInteger(data.monitor_alerts)&&data.monitor_alerts>0)monitorLink.dataset.alerts=String(data.monitor_alerts);
  else delete monitorLink.dataset.alerts;
 }
 const actionsLink=$('.nav-group a[data-page="automation"]');
 if(actionsLink){
  if(Number.isInteger(data.automation_unread)&&data.automation_unread>0)actionsLink.dataset.alerts=String(data.automation_unread);
  else delete actionsLink.dataset.alerts;
 }
 renderAWGTrial(data.awg_trial);
 const s=data.tailscale;
 $('#connection-warning').hidden=true;
 showConnection(connectionLabel(s),s.backend_state==='Running'&&s.online);
 lastUpdateText=uiText("Обновлено")+' '+new Date().toLocaleTimeString(panelLocale);
 const stamp=$('#last-update');
 if(stamp)stamp.textContent=lastUpdateText;
}
function thermalReading(value){
 if(!['SoC','CPU'].includes(value?.sensor)||!Number.isInteger(value.milli_c)||value.milli_c< -273150||value.milli_c>=2147483647)return panelLanguage==='en'?'No data':'Нет данных';
 const degrees=(value.milli_c/1000).toLocaleString(panelLocale,{minimumFractionDigits:1,maximumFractionDigits:1});
 return `${degrees}\u00a0°C · ${value.sensor}`;
}
function localThermalLabel(){
 return `<span data-thermal-inline ${data.system?.thermal?'':'hidden'}> · <span data-local-thermal>${E(thermalReading(data.system?.thermal))}</span></span>`;
}
function showUnavailable(message){
 panelMonitor.unavailable();
 showConnection(uiText("Нет ответа"),false);
 const warning=$('#connection-warning');
 if(!warning.hidden)return;
 warning.hidden=false;
 $('span',warning).textContent=message===uiText("Нет связи с панелью. Проверьте подключение к роутеру.")?
  uiText("Нет связи с панелью. Показаны последние полученные данные."):message;
 const retry=$('button',warning);
 retry.textContent=uiText("Проверить ещё раз");
 // Recheck the connection without reloading the active editor.
 retry.onclick=async()=>{
  retry.disabled=true;
  try{await refresh(false)}finally{retry.disabled=false}
 };
}
// Links use the usual hash navigation and its unsaved-changes guard.
function sectionGuide(){
 const routes=['routes','publish','lan-access','routing','exit'];
 const system=['fleet','admin','profiles','system'];
 const services=session.role==='owner'?['files','cloud','serve']:['files','serve'];
 const group=[routes,system,services].find(keys=>keys.includes(page));
 if(!group)return;
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const hints={
  routes:t('Открыть доступ к локальным подсетям или настроить DNS.','Share local subnets or configure DNS.'),
  publish:t('Передавать трафик отдельных сайтов и IP через другой узел.','Send traffic for selected sites and IPs through another node.'),
  'lan-access':t('Выбрать устройства домашней сети, которым доступны маршруты.','Choose which LAN devices can use the routes.'),
  routing:t('Посмотреть источники маршрутов и пересечения сетей.','Inspect route sources and overlapping networks.'),
  exit:t('Направить весь интернет через выходной узел.','Use an exit node for all internet traffic.'),
  fleet:t('Проверить подключённые панели и права на удалённое управление.','Check connected panels and remote permissions.'),
  admin:t('Управлять пользователями и устройствами на сервере сети.','Manage users and devices on the network server.'),
  profiles:t('Переключить учётную запись Tailscale или Headscale на этом роутере.','Switch the Tailscale or Headscale account on this router.'),
  system:t('Обновить клиент или панель, изменить пароль или порт.','Update the client or panel, change the password or port.'),
  cloud:t('Открыть личное облако, управлять пользователями и копированием на VPS.','Open the home cloud, manage users and copy files to a VPS.'),
  files:t('Отправить файл через Taildrop или создать ссылку на файл с USB.','Send a file with Taildrop or share a link to a USB file.'),
  serve:t('Опубликовать приложение или веб-сайт через Tailscale.','Publish an application or website through Tailscale.')
 };
 const links=group.map(key=>`<div>${key===page?`<strong>${E(pages[key])}</strong>`:`<a href="#${key}">${E(pages[key])}</a>`}<span>${E(hints[key])}</span></div>`).join('');
 const intro=$('#main .page-intro');
 if(intro)intro.insertAdjacentHTML('afterend',`<details class="section-guide"><summary>${t('Какой раздел выбрать?','Which section do I need?')}</summary>${links}</details>`);
}
// Build an in-page index from the visible sections. It never navigates away
// or submits a form, so partially edited fields and active checks survive.
function pageDirectory(){
 if(!['system','routes','diagnostics'].includes(page))return;
 const root=$('#main'),top=$('.page-intro',root);
 if(!top||$('.page-index',top))return;
 const headings=$$('h2',root).filter(el=>el.getClientRects().length&&!el.closest('details:not([open]),dialog,[hidden]'));
 if(headings.length<3)return;
 const select=document.createElement('select'),title=panelLanguage==='en'?'Jump to section':'Перейти к разделу';
 select.className='page-index';
 select.setAttribute('aria-label',title);
 select.add(new Option(title,''));
 const seen=new Set(),sections=[];
 for(const h of headings){
  const name=[...h.childNodes].filter(n=>n.nodeType===3).map(n=>n.textContent).join(' ').trim()||h.innerText.trim();
  if(!name||seen.has(name))continue;
  seen.add(name);
  select.add(new Option(name,String(sections.length)));sections.push(h);
 }
 if(sections.length<3)return;
 select.onchange=()=>{
  const h=sections[select.value];
  select.selectedIndex=0;
  if(!h?.isConnected||!h.getClientRects().length)return;
  h.tabIndex=-1;
  h.focus({preventScroll:true});
  h.scrollIntoView({block:'start',behavior:'instant'});
 };
 top.append(select);
}
function intro(title,description,buttons='',titleAction=''){
 const heading=`<h1>${E(title)}</h1>`;
 return `<div class="page-intro"><div><div class="title-row">${heading}${titleAction}</div>${description?`<p>${E(description)}</p>`:''}</div>${buttons?`<div class="actions">${buttons}</div>`:''}</div>`}
function check(key,title,description,value){return `<label class="check-row"><span>${E(title)}<small>${E(description)}</small></span><input type="checkbox" name="${E(key)}" ${value?'checked':''}></label>`}
function pairs(items){return '<dl class="definition">'+items.map(([k,v])=>`<dt>${E(k)}</dt><dd>${v}</dd>`).join('')+'</dl>'}
function address(n){return (n?.TailscaleIPs||[]).find(x=>!x.includes(':'))||(n?.TailscaleIPs||[])[0]||'—'}
function selectedExit(){const s=data.tailscale;return s.peers.find(n=>n.ID===s.prefs.ExitNodeID)}
function goodBadge(online){return `<span class="state-dot ${online?'online':''}"></span>${online?uiText("В сети"):uiText("Не в сети")}`}
function health(){return data.tailscale.health.map(x=>`<div class="alert">${E(x)}</div>`).join('')}
const policyHook=(()=>{
 const fix='policy-hook-fix',restore='policy-hook-restore';
 const handles=action=>action===fix||action===restore;
 function notice(){
  if(data.policy_hook?.state!=='risk')return '';
  return `<div id="policy-hook-warning" class="note warn">${uiText("При обновлении правил сети возможны задержки из-за ожидания Exit Node.")} <a href="#diagnostics">${uiText("Открыть диагностику")}</a></div>`;
 }
 function view(){
  return `<section class="surface" id="policy-hook" aria-labelledby="policy-hook-title">
   <div class="section-heading"><h2 id="policy-hook-title">${uiText("Обновление правил сети")}</h2>
    <button id="check-policy-hook" type="button">${uiText("Проверить ещё раз")}</button></div>
   <div id="policy-hook-result" role="status" aria-atomic="true"></div>
   <button id="policy-hook-action" type="button" hidden></button>
  </section>`;
 }
 function show(hook){
  const result=$('#policy-hook-result'),button=$('#policy-hook-action');
  if(!result||$('#check-policy-hook').disabled)return;
  const revision=typeof hook?.revision==='string'&&hook.revision.trim()?hook.revision:null;
  let tone='',label=uiText("Нет данных"),info=uiText("Не удалось проверить обработчик. Панель не будет менять файлы."),action=null;
  switch(hook?.state){
   case 'clear':
    tone='good';label=uiText("В порядке");info=uiText("Обработчик с ожиданием Exit Node не обнаружен.");break;
   case 'protected':
    tone='good';label=uiText("В порядке");info=uiText("Правила обновляются без ожидания Exit Node.");break;
   case 'risk':
    tone='warn';label=uiText("Возможны задержки");
    info=uiText("При обновлении правил старый обработчик 95 перезапускает S07 и ждёт Exit Node.");
    if(Number.isSafeInteger(hook.wait_seconds)&&hook.wait_seconds>0)info+=' '+uiText("Время ожидания до {seconds} с.").replace('{seconds}',hook.wait_seconds);
    if(hook.can_fix===true&&revision){
     action=fix;
     info+=' '+uiText("Панель сохранит копию и заменит только обработчик 95 на этом роутере. S07 останется без изменений. VPN не перезапустится.");
    }else info+=' '+uiText("Этот вариант требует ручной проверки.");
    break;
   case 'repaired':
    tone='good';label=uiText("Исправлено");info=uiText("Правила обновляются без ожидания Exit Node.");
    if(hook.can_restore===true&&revision){
     action=restore;
     info+=' '+uiText("При восстановлении вернётся старый обработчик с ожиданием. Копия сохранится.");
    }
    break;
   case 'changed':
    tone='warn';label=uiText("Проверьте");info=uiText("Файлы изменились после создания копии или недоступны. Восстановление заблокировано. Проверьте обработчики 95 и S07 вручную.");break;
  }
  const content=`<span class="status-badge ${tone}">${label}</span> ${info}`;
  if(result.innerHTML!==content)result.innerHTML=content;
  button.hidden=!action;
  button.classList.toggle('primary',action===fix);
  button.textContent=action===fix?uiText("Исправить обработчик"):action===restore?uiText("Восстановить из копии"):'';
  // Use only the revision from the check displayed to the user.
  button.onclick=action?()=>plan(action,{hook_revision:revision}):null;
 }
 async function recheck(){
  const check=$('#check-policy-hook');
  if(!check||check.disabled||!session.authenticated)return;
  check.disabled=true;check.textContent=uiText("Проверяю…");
  $('#policy-hook-action').hidden=true;
  let hook;
  try{
   hook=await api('/api/policy-hook');
   if(check.isConnected)data.policy_hook=hook;
  }catch(error){if(check.isConnected)toast(error.message,true)}
  finally{
   check.disabled=false;check.textContent=uiText("Проверить ещё раз");
   if(check.isConnected)show(hook);
  }
 }
 function bind(){
  show(data.policy_hook);
  $('#check-policy-hook').onclick=()=>{if(!preparingPlan)void recheck()};
 }
 return {notice,view,bind,show,handles,recheck};
})();
let updateNotices=null, noticeRequest=null, nextNoticeCheck=0;

const validAWGTag=tag=>typeof tag==='string'&&/^v(?:0|[1-9]\d{0,3})(?:\.(?:0|[1-9]\d{0,3})){2}(?:-(?:r|fix\.)[1-9]\d{0,5})?$/.test(tag);
function awgNotes(tag){
 if(!validAWGTag(tag))return '';
 return `<a data-update-notes="client" href="https://github.com/LiuTangLei/tailscale/releases/tag/${tag}" target="_blank" rel="noopener noreferrer" aria-label="${uiText("Список изменений")} · Tailscale-AWG ${tag}">${uiText("Список изменений")}</a>`;
}
function awgNotice(info){
 if(info?.status&&info.status!=='ok'||!validAWGTag(info?.current)||!validAWGTag(info?.latest))return uiText("Не удалось проверить версию");
 if(info.blocked)return `${E(info.latest)} · ${uiText("Не удалось подтвердить совместимость сборки. Установка недоступна.")}`;
 if(info.available)return `${E(info.current)} → ${E(info.latest)}`;
 return `${uiText("Актуальная сборка Tailscale-AWG")} ${E(info.current)}.`;
}

function updateNoticeRows(){
 if(!updateNotices)return '';
 const rows=[];
 let updates=0;
 let retry=false;
 for(const component of ['client','panel']){
  const info=updateNotices[component];
  const client=component==='client';
  const awg=client&&data.client_channel==='awg';
  const sameChannel=!client||awg===(info?.channel==='awg');
  const name=awg?'Tailscale-AWG':client?uiText("Клиент Tailscale"):uiText("Панель TailscaleKeen");
  let description,button='',notes='';
  if(sameChannel&&awg&&info?.status==='ok'&&info.current===data.client_release&&validAWGTag(info.current)&&validAWGTag(info.latest)){
   if(!info.available&&!info.blocked)continue;
   description=awgNotice(info);
   notes=awgNotes(info.latest);
   if(info.available&&!info.blocked&&info.current!==info.latest){
    updates++;
    button=`<button type="button" data-update-action="update_awg">${uiText("Обновить Tailscale-AWG")}</button>`;
   }
  }else if(sameChannel&&!awg&&info?.status==='ok'){
   if(!info.available||!info.latest)continue;
   const repair=client&&info.current===info.latest;
   if(!repair)updates++;
   if(!repair && /^\d{1,4}(?:\.\d{1,4}){2}$/.test(info.latest)){
    const url=client?'https://tailscale.com/changelog':
     'https://github.com/Zhanchuraev/TailscaleKeen/releases/tag/v'+info.latest;
    const label=uiText("Список изменений");
    notes=`<a data-update-notes="${component}" href="${url}" target="_blank" rel="noopener noreferrer" aria-label="${E(label+' · '+name+' '+info.latest)}">${label}</a>`;
   }
   description=repair?`${E(info.latest)} · ${uiText("Требуется восстановление клиента")}`:
    info.current?`${E(info.current)} → ${E(info.latest)}`:`${uiText("Доступная версия")} ${E(info.latest)}`;
   const label=client?(repair?uiText("Восстановить клиент"):info.current?uiText("Обновить клиент"):uiText("Установить клиент")):uiText("Обновить панель");
   button=`<button type="button" data-update-action="${client?'update_client':'update_panel'}">${label}</button>`;
  }else{
   retry=true;
   description=uiText("Не удалось проверить версию");
   if(info?.status==='stale'&&info.checked_at)description+=` · ${uiText("Последняя проверка")} ${E(date(info.checked_at))}`;
  }
  rows.push(`<li data-update-component="${component}"><div><strong>${name}</strong><span>${description}</span>${notes}</div>${button}</li>`);
 }
 if(!rows.length)return '';
 const title=updates>1?uiText("Доступны обновления"):updates===1?uiText("Доступно обновление"):uiText("Проверка обновлений");
 return `<section class="update-notice" aria-labelledby="update-notice-title"><h2 id="update-notice-title">${title}</h2><ul>${rows.join('')}</ul>${retry?`<button type="button" data-retry-updates>${uiText("Проверить ещё раз")}</button>`:''}</section>`;
}

function resetUpdateNotices(){
 updateNotices=null;
 noticeRequest=null;
 nextNoticeCheck=0;
}

async function loadUpdateNotices(fresh=false){
 if(session.role==='viewer'||!session.authenticated||noticeRequest||(!fresh&&Date.now()<nextNoticeCheck))return;
 const request=api('/api/update-notices'+(fresh?'?fresh=1':''));
 noticeRequest=request;
 let result;
 try{result=await request;}catch{result={};}
 if(request!==noticeRequest)return;
 noticeRequest=null;
 if(!session.authenticated)return;
 updateNotices=result||{};
 const note=$('#update-info');
 if(note&&data.client_channel==='awg'&&updateNotices.client?.channel==='awg'&&updateNotices.client.current===data.client_release&&!$('#check-update')?.disabled)showAWGRelease(note,updateNotices.client);
 const complete=['client','panel'].every(component=>updateNotices[component]?.status==='ok');
 nextNoticeCheck=Date.now()+(complete?900000:60000);
 const host=$('#update-notices');
 if(host){
  const active=host.contains(document.activeElement)?document.activeElement:null;
  host.innerHTML=updateNoticeRows();
  if(active){
   const next=active.hasAttribute('data-update-notes')?
    $$('[data-update-notes]',host).find(link=>link.dataset.updateNotes===active.dataset.updateNotes):
    $$('button',host).find(button=>button.dataset.updateAction===active.dataset.updateAction);
   (next||$('button',host)||$('#refresh')||$('#main')).focus({preventScroll:true});
  }
 }
}

async function onUpdateNoticeClick(event){
 const button=event.target.closest('button');
 if(!button||button.getAttribute('aria-busy')==='true')return;
 button.setAttribute('aria-busy','true');
 button.setAttribute('aria-disabled','true');
 try{
  if(button.hasAttribute('data-retry-updates'))await loadUpdateNotices(true);
  else if(button.dataset.updateAction==='update_panel'&&panelUpdateTask)openUpdateStatus();
  else if(button.dataset.updateAction)await plan(button.dataset.updateAction);
 }finally{button.removeAttribute('aria-busy');button.removeAttribute('aria-disabled');}
}
function jobRows(){return (data.jobs||[]).slice(0,5).map(j=>`<li><button class="job-link" data-job="${E(j.id)}">${E(panelMessage(j.label))}</button><span class="muted">${j.state==='done'?uiText("Готово"):j.state==='error'?uiText("Ошибка"):j.state==='interrupted'?uiText("Прервано"):uiText("Выполняется")}</span></li>`).join('')||`<li class="muted">${uiText("Операций пока нет")}</li>`}
function addressCell(peer){
 const addresses=(peer?.TailscaleIPs||[]).filter(ip=>typeof ip==='string'&&ip);
 const ipv4=addresses.find(ip=>!ip.includes(':')),ipv6=addresses.find(ip=>ip.includes(':'));
 const row=(ip,secondary=false)=>`<span class="address-line${secondary?' secondary':''}"><span>${E(ip)}</span><button type="button" class="copy-address" data-copy-address="${E(ip)}" aria-label="${uiText("Скопировать IP-адрес")} ${E(ip)}" title="${uiText("Скопировать IP-адрес")}">${icon('copy')}</button></span>`;
 return ipv4||ipv6?`<span class="address-stack">${ipv4?row(ipv4):''}${ipv6?row(ipv6,Boolean(ipv4)):''}</span>`:'—'
}

function copySelection(text,node){
 const selection=window.getSelection();
 if(!node||node.textContent!==text||!selection)throw Error('Clipboard unavailable');
 const range=document.createRange();range.selectNodeContents(node);selection.removeAllRanges();selection.addRange(range);
 if(!document.execCommand('copy'))throw Error('Clipboard unavailable')
}
async function copyAddress(text,button){
 try{
  if(window.isSecureContext&&navigator.clipboard?.writeText){button.disabled=true;try{await navigator.clipboard.writeText(text)}catch{button.disabled=false;copySelection(text,button.previousElementSibling)}}
  else copySelection(text,button.previousElementSibling);
  toast(uiText("Адрес скопирован"))
 }catch{toast(uiText("Не удалось скопировать. Выделите адрес и нажмите Ctrl+C."),true)}
 finally{button.disabled=false}
}

function peerTable(peers,short=false){return `<div class="table-wrap device-table-region"><table class="table peer-table" role="table"><thead role="rowgroup"><tr role="row"><th role="columnheader" scope="col">${uiText("Клиент")}</th><th role="columnheader" scope="col">${uiText("Адрес Tailscale")}</th><th role="columnheader" scope="col">${uiText("Состояние")}</th>${short?'':`<th role="columnheader" scope="col">${uiText("Соединение")}</th><th role="columnheader" scope="col">${uiText("Трафик")}</th>`}<th role="columnheader" scope="col">${uiText("Управление")}</th></tr></thead><tbody role="rowgroup">${peers.map(n=>{const card=data.devices?.[n.ID]||{},url=deviceURL(n,card);const isPanel=n.is_self&&!card.custom_url,linkLabel=isPanel?uiText("Панель"):uiText("Веб");return `<tr role="row"><td role="cell" class="peer-identity"><span class="peer-name">${E(n.HostName||n.DNSName||uiText("Устройство"))}<small>${n.is_self?uiText("Этот роутер")+(short?'':localThermalLabel()):E(n.OS||'—')}${n.ExitNodeOption?' · Exit node':''}</small></span>${card.notes?`<span class="peer-note">${E(card.notes.slice(0,85))}${card.notes.length>85?'…':''}</span>`:''}</td><td role="cell" class="ip">${addressCell(n)}</td><td role="cell" class="peer-state">${goodBadge(n.Online)}</td>${short?'':`<td role="cell" class="peer-connection"><span class="compact-label" aria-hidden="true">${uiText("Соединение")}</span>${n.is_self?uiText("Локально"):panelMonitor.pathLabel(n)}</td><td role="cell" class="peer-traffic"><span class="compact-label" aria-hidden="true">${uiText("Трафик")}</span><span aria-label="${uiText("Получено")} ${bytes(n.RxBytes)}"><span class="traffic-direction" aria-hidden="true">↓</span>${bytes(n.RxBytes)}</span><span aria-label="${uiText("Отправлено")} ${bytes(n.TxBytes)}"><span class="traffic-direction" aria-hidden="true">↑</span>${bytes(n.TxBytes)}</span></td>`}<td role="cell" class="peer-controls"><div class="peer-actions">${url?`<a class="button" href="${E(url)}" target="_blank" rel="noopener noreferrer" aria-label="${linkLabel} — ${E(n.HostName||uiText("Устройство"))}" title="${isPanel?uiText("Панель этого роутера"):uiText("Требуется доступ к устройству; доступность порта не проверена")}">${icon('external')} ${linkLabel}</a>`:''}<button class="text-link" data-device="${E(n.ID)}" aria-label="${uiText("Карточка")} ${E(n.HostName||uiText("устройства"))}">${icon('edit')}</button>${n.is_self?'':`<button class="text-link" data-ping="${E(address(n))}" aria-label="${uiText("Проверить")} ${E(n.HostName||uiText("устройство"))}">${icon('pulse')}</button>`}</div></td></tr>`}).join('')}</tbody></table>${peers.length?'':`<div class="empty">${uiText("В этой сети пока нет доступных клиентов.")}</div>`}</div>`}
function authLink(){const url=data.tailscale.auth_url;if(!url||!/^https:\/\//.test(url))return '';return `<div class="note warn">${uiText("Подтвердите вход в браузере:")} <a href="${E(url)}" target="_blank" rel="noopener noreferrer">${uiText("Открыть страницу регистрации")}</a></div>`}
function overview(){return systemDashboard.view()}
// Read native Keenetic assignments only while the user is viewing the list.
// The revision and MAC both come from that same read, never from row text.
const deviceEgress=(()=>{
 let generation=0,job=null;
 const segment=()=>uiText("По политике сегмента");
 function bind(){
  const heading=$('.page-exit .page-intro');
  heading.insertAdjacentHTML('beforeend',`<div class="actions"><button type="button" id="device-egress-toggle" aria-expanded="false" aria-controls="device-egress">${uiText("Выход для устройств")}</button></div>`);
  heading.insertAdjacentHTML('afterend',`<section class="surface" id="device-egress" aria-labelledby="device-egress-heading" hidden>
   <div class="router-toolbar">
    <h2 id="device-egress-heading">${uiText("Зарегистрированные клиенты")}</h2>
    <input type="search" class="search" id="device-egress-search" aria-label="${uiText("Имя, IP или MAC")}" placeholder="${uiText("Имя, IP или MAC")}">
    <button type="button" id="device-egress-refresh" class="icon-button" aria-label="${uiText("Обновить")}" title="${uiText("Обновить")}">${icon('refresh')}</button>
   </div>
   <p>${uiText("Устройства с политикой Tailscale используют общий Exit Node роутера. При переходе на резервный узел они переключатся вместе.")}</p>
   <div id="device-egress-info" role="status"></div>
   <div id="device-egress-error" class="error" role="alert"></div>
   <ul id="device-egress-list" aria-labelledby="device-egress-heading"></ul>
  </section>`);
  const root=$('#device-egress'),toggle=$('#device-egress-toggle');
  toggle.onclick=()=>{
   if(root.hidden&&!$('#site-routes').hidden){
    $('#site-routes-toggle').click();
    if(!$('#site-routes').hidden)return;
   }
   root.hidden=!root.hidden;
   toggle.setAttribute('aria-expanded',String(!root.hidden));
   load();
  };
  $('#device-egress-refresh').onclick=load;
 }
 function hints(state){
  const exits=state.policies.filter(p=>p.exit),lines=[];
  if(state.unsaved)lines.push(uiText("В Keenetic есть несохранённые изменения. Сохраните или отмените их и обновите список."));
  if(!exits.length)lines.push(uiText("В разделе «Приоритеты подключений» Keenetic создайте отдельную политику и разрешите в ней только подключение Tailscale")+(state.tun?' ('+state.tun+')':'')+'.');
  if(!state.exit_selected)lines.push(uiText("Сначала выберите внешний Exit Node на этой странице."));
  else if(!exits.some(p=>p.ready))lines.push(uiText("Проверьте, что выходной узел в сети, включён «Доступ к своей LAN» и работает маршрут IPv4 через Tailscale."));
  if(!state.clients.length)lines.push(uiText("Зарегистрируйте устройства в списке клиентов Keenetic."));
  return lines.join(' ');
 }
 function draw(state,list,search){
  const term=search.value.trim().toLowerCase(),mac=term.replace(/[-:.]/g,'');
  const clients=state.clients.filter(c=>[c.name,c.ip,c.mac].some(v=>v?.toLowerCase().includes(term))||
   (mac&&c.mac.toLowerCase().replace(/[-:.]/g,'').includes(mac)));
  const policies=new Map(state.policies.map(p=>[p.id,p]));
  const exits=state.policies.filter(p=>p.exit&&p.ready&&state.exit_selected);
  const others=state.policies.filter(p=>!p.exit&&p.ready);
  function options(c){
   if(state.unsaved||(c.policy_id&&!policies.has(c.policy_id)))return [];
   const targets=c.blocked?[]:exits.filter(p=>p.id!==c.policy_id);
   if(policies.get(c.policy_id)?.exit)return [...targets,{id:'',name:segment()},...others];
   return targets;
  }
  list.innerHTML=clients.map((c,i)=>{
   const current=policies.get(c.policy_id);
   const name=current?.name||c.policy_id||segment();
   return `<li>
    <div><bdi id="device-name-${i}">${E(c.name||c.ip||c.mac)}</bdi>
     <small>${E(c.ip||uiText("IPv4 неизвестен"))} · ${E(c.mac)}</small>
     <small>${goodBadge(c.online)}${c.segment?' · '+E(c.segment):''}</small>
    </div>
    <div><small>${uiText("Политика")}</small><bdi>${E(name)}</bdi>${current?.exit?' <span class="pill">Exit Node</span>':''}
     ${c.blocked?`<small class="exit-warning">${uiText("В разделе «Доступ устройств» запрещён доступ к Tailscale.")}</small>`:''}
    </div>
    ${options(c).length?`<button type="button" data-egress-client="${i}" aria-expanded="false" aria-describedby="device-name-${i}">${uiText("Изменить политику")}</button>`:''}
   </li>`;
  }).join('')||(!state.clients.length?'':`<li role="status">${uiText("Нет подходящих устройств.")}</li>`);
  list.onclick=event=>{
   const button=event.target.closest('[data-egress-client]');
   if(!button)return;
   const expanded=button.getAttribute('aria-expanded')==='true';
   $('#device-egress-form',list)?.remove();
   $('[aria-expanded=true]',list)?.setAttribute('aria-expanded','false');
   if(expanded)return;
   const c=clients[button.dataset.egressClient];
   button.setAttribute('aria-expanded','true');
   button.insertAdjacentHTML('afterend',`<form id="device-egress-form">
    <p id="device-egress-warning" class="muted small">${uiText("Политика заменит прежнюю. Без рабочего Exit Node устройство может остаться без интернета. После смены проверьте внешний IP на самом устройстве.")}</p>
    <label>${uiText("Политика устройства")}<select name="policy_id" aria-describedby="device-egress-warning">
     <option disabled selected>${uiText("Выберите политику")}</option>
     ${options(c).map(p=>`<option value="${E(p.id)}">${p.exit?'Exit Node · ':''}${E(p.name||p.id)}</option>`).join('')}
    </select></label>
    <button type="submit" class="primary" disabled>${uiText("Проверить и применить")}</button>
    <button type="button" class="text-link">${uiText("Отмена")}</button>
   </form>`);
   const form=$('#device-egress-form',list),select=form.elements.policy_id,submit=$('[type=submit]',form);
   decorateFields(form);
   select.focus();
   select.onchange=()=>{submit.disabled=select.selectedIndex<1};
   $('.text-link',form).onclick=()=>{button.click();button.focus()};
   form.onsubmit=event=>{
    event.preventDefault();
    if(submit.disabled||select.selectedIndex<1)return;
    const editor={client:c,snapshot:()=>form.isConnected?select.value:null};
    return plan('device_egress',{mac:c.mac,policy_id:select.value,revision:state.revision},undefined,editor);
   };
  };
 }
 async function load(){
  const root=$('#device-egress'),request=++generation,owner=session;
  if(!root)return;
  const list=$('#device-egress-list'),info=$('#device-egress-info'),error=$('#device-egress-error');
  const search=$('#device-egress-search'),refresh=$('#device-egress-refresh');
  const current=()=>root.isConnected&&request===generation&&owner===session&&session.authenticated;
  list.replaceChildren();
  list.onclick=search.oninput=null;
  info.className='muted';
  info.textContent=job?uiText("Выполняется"):uiText("Загрузка…");
  error.textContent='';
  refresh.disabled=search.disabled=true;
  if(root.hidden||job)return;
  list.setAttribute('aria-busy','true');
  try{
   const state=await api('/api/device-egress');
   if(!current())return;
   if(!Array.isArray(state?.clients)||!Array.isArray(state.policies)||!state.revision||
    typeof state.unsaved!=='boolean'||typeof state.exit_selected!=='boolean'||
    state.clients.some(c=>!c?.mac||typeof c.policy_id!=='string'||typeof c.blocked!=='boolean')||
    state.policies.some(p=>!p?.id||typeof p.ready!=='boolean'||typeof p.exit!=='boolean')){
    throw Error(uiText("Роутер вернул неполный ответ. Проверьте соединение."));
   }
   info.textContent=hints(state);
   if(info.textContent)info.className='note warn';
   draw(state,list,search);
   search.disabled=!state.clients.length;
   search.oninput=()=>draw(state,list,search);
  }catch(e){
   if(!current())return;
   info.textContent='';
   error.textContent=e.status===404?uiText("Управление выходом для устройств недоступно в этой версии панели."):e.message;
  }finally{
   if(current()){list.setAttribute('aria-busy','false');refresh.disabled=false}
  }
 }
 function review(client,target){
  const row=$('#confirm-changes .change-row');
  if(!row)return;
  $('strong',row).textContent=[client.name,client.ip,client.mac].filter(Boolean).join(' · ');
  if(!client.policy_id)$('.before',row).textContent=segment();
  if(!target)$('.after',row).textContent='→ '+segment();
 }
 return {bind,load,review,pending:j=>job===j,start(j){job=j;void load()},finish(){job=null;void load()},reset(){job=null;generation++}};
})();

// Outbound DNS routes on Keenetic and the connector role point in opposite
// directions. Read only the open tab. Bind every change to its own revision.
const siteRoutes=(()=>{
 let generation=0,job=null;
 const malformed=()=>Error(uiText("Роутер вернул неполный ответ. Проверьте соединение."));
 const bools=(o,keys)=>keys.every(k=>typeof o[k]==='boolean');
 const count=x=>Number.isSafeInteger(x)&&x>=0;
 function validate(s,connector){
  if(typeof s?.revision!=='string'||!/^[a-f0-9]{64}$/.test(s.revision))throw malformed();
  if(connector){
   if(!bools(s,['enabled','available','cloud','tagged','online','forwarding','can_enable','can_disable','routes_known','truncated'])||
      !Array.isArray(s.domains)||s.domains.some(d=>typeof d?.name!=='string'||!d.name||!count(d.routes)))throw malformed();
  }else if(!bools(s,['supported','exit_selected','ready','unsaved','stats_known'])||typeof s.tun!=='string'||!count(s.other_groups)||
     !Array.isArray(s.rules)||s.rules.some(r=>typeof r?.domain!=='string'||!r.domain||typeof r.editable!=='boolean'||
       (r.paused!==undefined&&typeof r.paused!=='boolean')||!count(r.ipv4)||!count(r.ipv6)))throw malformed();
 }
 function matches(action,params,editor,preview){
  const c=preview?.changes?.[0];
  if(!preview?.id||!Array.isArray(preview.changes)||preview.changes.length!==1||!c)return false;
  if(action==='app_connector')return c.name==='App Connector'&&c.before===!params.enabled&&c.after===params.enabled;
  const before=params.operation==='add'?'—':editor.paused(params.domain)?'Выкл.':editor.tun;
  const after=params.operation==='remove'?'—':params.operation==='pause'?'Выкл.':editor.tun;
  return c.name===params.domain&&c.before===before&&c.after===after;
 }
 function bind(){
  $('#device-egress-toggle').insertAdjacentHTML('afterend',`<button type="button" id="site-routes-toggle" aria-expanded="false" aria-controls="site-routes">${uiText("Маршруты сайтов")}</button>`);
  $('#device-egress').insertAdjacentHTML('afterend',`<section class="surface" id="site-routes" aria-labelledby="site-routes-toggle" hidden>
   <div class="serve-tabs" role="group" aria-label="${uiText("Маршруты сайтов")}">
    <button type="button" aria-pressed="true" data-site-view="router">${uiText("Через Exit Node")}</button>
    <button type="button" aria-pressed="false" data-site-view="connector">App Connector</button>
    <button type="button" id="site-refresh" class="icon-button" aria-label="${uiText("Обновить")}" title="${uiText("Обновить")}">${icon('refresh')}</button>
   </div>
   <div id="site-status" role="status"></div>
   <div id="site-error" class="error" role="alert"></div>
   <div id="site-content"></div>
  </section>`);
  const root=$('#site-routes'),toggle=$('#site-routes-toggle');
  const discard=()=>!settingsEditors.get('site-form')?.changed()||window.confirm(uiText("Обновить данные и сбросить несохранённые изменения?"));
  toggle.onclick=()=>{
   if(!discard())return;
   root.hidden=!root.hidden;
   toggle.setAttribute('aria-expanded',String(!root.hidden));
   if(!root.hidden&&!$('#device-egress').hidden)$('#device-egress-toggle').click();
   void load();
  };
  for(const button of $$('[data-site-view]',root))button.onclick=()=>{
   if(button.getAttribute('aria-pressed')==='true'||!discard())return;
   for(const tab of $$('[data-site-view]',root))tab.setAttribute('aria-pressed',String(tab===button));
   void load();
  };
  $('#site-refresh').onclick=()=>{if(discard())void load()};
 }
 function drawNative(container,s){
  const writable=s.supported&&!s.unsaved;
  const canRoute=writable&&s.ready&&s.exit_selected&&!!s.tun;
  const canAdd=canRoute&&s.rules.length<32;
  const hint=!s.supported?uiText("Не удалось подтвердить поддержку маршрутов DNS на этом роутере."):
   s.unsaved?uiText("В Keenetic есть несохранённые изменения. Сохраните или отмените их и обновите список."):
   !s.exit_selected?uiText("Сначала выберите внешний Exit Node на этой странице."):
   !s.ready||!s.tun?uiText("Проверьте доступность выбранного выхода, подключение Tailscale и настройку «Доступ к своей LAN»."):
   !canAdd?uiText("Добавлено максимально допустимое число доменов."):'';
  container.innerHTML=`<div class="section-heading"><h2>${uiText("Сайты через Exit Node")}</h2>
   ${s.supported?`<span class="pill">${s.rules.length} / 32</span>`:''}</div>
   <p>${uiText("Роутер направляет трафик к этим сайтам через выбранный Exit Node. Правила действуют для устройств с политикой по умолчанию, которые используют DNS роутера.")}</p>
   ${hint?`<div class="note warn">${hint}</div>`:''}
   ${canAdd?`<form id="site-form">
    <label>${uiText("Домен сайта")}<input name="domain" placeholder="example.org" inputmode="url" autocomplete="off" autocapitalize="off" spellcheck="false" required aria-describedby="site-hint site-invalid"></label>
    <button type="submit" class="primary" disabled>${uiText("Добавить")}</button>
   </form><div id="site-invalid" class="error" role="alert"></div>`:''}
   <p class="muted small" id="site-hint">${uiText("Укажите домен без маски. Правило охватывает все поддомены и может затронуть другие сайты с тем же IP. Если выход недоступен, сайт может не открыться.")}</p>
   ${s.rules.length?`<ul class="site-list">${s.rules.map((r,i)=>`<li>
    <bdi>${E(r.domain)}</bdi>
    ${r.paused?`<span class="status-badge">${uiText("На паузе")}</span>`:s.stats_known?`<small>IPv4 · ${r.ipv4} &nbsp; IPv6 · ${r.ipv6}</small>`:''}
    ${writable&&r.editable?`<div class="actions">
     ${!r.paused||canRoute?`<button type="button" data-toggle-site="${i}" aria-label="${r.paused?uiText("Возобновить"):uiText("Приостановить")} ${E(r.domain)}">${r.paused?uiText("Возобновить"):uiText("Приостановить")}</button>`:''}
     <button type="button" data-remove-site="${i}" aria-label="${uiText("Удалить правило")} ${E(r.domain)}">${uiText("Удалить")}</button>
    </div>`:`<small>${uiText("Только просмотр")}</small>`}
   </li>`).join('')}</ul>`:''}
   ${s.stats_known&&s.rules.some(r=>!r.paused)?`<p class="muted small">${uiText("Счётчики показывают адреса, обнаруженные через DNS. Проверьте доступ к сайту с устройства.")}</p>`:''}
   ${s.other_groups?`<p class="muted small">${uiText("Других групп доменов на роутере")} · ${s.other_groups}. ${uiText("Панель не меняет эти группы.")}</p>`:''}`;
  const form=$('#site-form',container);
  const input=form?.elements.domain;
  const request=generation;
  const editor={tun:s.tun,paused:domain=>s.rules.find(r=>r.domain===domain)?.paused,
   snapshot:()=>container.isConnected&&generation===request?input?.value||'':null,
   changed:()=>!!input?.isConnected&&!!input.value};
  const review=(operation,domain)=>plan('site_route',{operation,domain,revision:s.revision},undefined,editor);
  for(const btn of $$('[data-remove-site]',container))btn.onclick=()=>review('remove',s.rules[btn.dataset.removeSite].domain);
  for(const btn of $$('[data-toggle-site]',container))btn.onclick=()=>{
   const rule=s.rules[btn.dataset.toggleSite];
   return review(rule.paused?'resume':'pause',rule.domain);
  };
  if(!form)return;
  settingsEditors.set(form.id,editor);
  decorateFields(form);
  const submit=$('[type=submit]',form),invalid=$('#site-invalid');
  editor.reject=message=>{
   input.setAttribute('aria-invalid','true');
   invalid.textContent=message;
   input.focus();
  };
  input.oninput=()=>{
   submit.disabled=!input.value.trim();
   invalid.textContent='';
   input.removeAttribute('aria-invalid');
   for(const b of $$('[data-remove-site],[data-toggle-site]',container))b.disabled=!!input.value.trim();
  };
  form.onsubmit=event=>{
   event.preventDefault();
   const typed=input.value.trim(),domain=typed.toLowerCase().replace(/\.$/,'');
   const parts=domain.split('.');
   if(/[^A-Za-z0-9.-]/.test(typed)||domain.length>253||parts.length<2||parts.some(part=>!/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(part))||/^\d+$/.test(parts.at(-1))){
    return editor.reject(uiText("Введите домен латиницей или в Punycode, без адреса страницы, порта и звёздочки."));
   }
   if(s.rules.some(r=>r.domain===domain))return editor.reject(uiText("Такой домен уже добавлен."));
   return review('add',domain);
  };
 }
 function drawConnector(container,s){
  const hints=[];
  if(!s.available)hints.push(uiText("Запустите клиент Tailscale и проверьте поддержку App Connector в его версии."));
  else if(!s.cloud)hints.push(uiText("Поддержка App Connector на этом сервере управления не подтверждена. Включение недоступно."));
  else{
   if(!s.online)hints.push(uiText("Подключите роутер к сети Tailscale."));
   if(!s.tagged)hints.push(uiText("Назначьте роутеру тег коннектора в Tailscale. Смена тега может повлиять на права доступа."));
   if(!s.forwarding)hints.push(uiText("Проверьте пересылку IP-пакетов на роутере."));
  }
  const enabled=s.enabled,canChange=enabled?s.can_disable:s.available&&s.cloud&&s.online&&s.tagged&&s.forwarding&&s.can_enable;
  if(!canChange&&!hints.length)hints.push(uiText("Невозможно изменить роль App Connector. Проверьте требования и обновите список."));
  container.innerHTML=`<div class="section-heading"><h2>${uiText("Через этот роутер")}</h2>
    <span class="status-badge ${enabled?'good':''}">${enabled?uiText("Включено"):s.available?uiText("Выключено"):uiText("Нет данных")}</span></div>
   <p>${uiText("Другие устройства Tailscale смогут открывать выбранные сайты через этот роутер. Домены и разрешения задаются в консоли Tailscale.")}</p>
   ${hints.length?`<div class="note warn">${hints.join(' ')}</div>`:''}
   <div class="site-actions">
    ${canChange?`<button id="site-role" type="button">${enabled?uiText("Выключить App Connector"):uiText("Включить App Connector")}</button>`:''}
    <a target="_blank" rel="noopener noreferrer" href="https://tailscale.com/docs/features/app-connectors/how-to/setup">${uiText("Как настроить App Connector")}</a>
   </div>
   ${enabled?`<h3>${uiText("Домены коннектора")}</h3>
    ${s.routes_known&&s.domains.length?`<ul class="site-list">${s.domains.map(d=>`<li><bdi>${E(d.name)}</bdi><small>${uiText("Адресов")} · ${d.routes}</small></li>`).join('')}</ul>
    ${s.truncated?`<p>${uiText("Показана только часть списка.")}</p>`:''}
    <p class="muted small">${uiText("Обнаруженные адреса ещё не подтверждают одобрение маршрутов. Проверьте его на сервере и откройте сайт с другого устройства.")}</p>`:
    `<p class="muted">${s.routes_known&&!s.truncated?uiText("Коннектор пока не обнаружил домены."):uiText("Нет данных об обнаруженных доменах.")}</p>`}`:''}`;
  const control=$('#site-role',container);
  if(control)control.onclick=()=>plan('app_connector',{enabled:!enabled,revision:s.revision},undefined,{snapshot:()=>control.isConnected?s.revision:null});
 }
 async function load(){
  const root=$('#site-routes'),request=++generation,owner=session;
  if(!root)return;
  settingsEditors.delete('site-form');
  const status=$('#site-status'),error=$('#site-error'),container=$('#site-content'),refresh=$('#site-refresh');
  const current=()=>root.isConnected&&generation===request&&owner===session&&session.authenticated;
  const connector=$('[data-site-view="connector"]',root).getAttribute('aria-pressed')==='true';
  error.textContent='';
  container.replaceChildren();
  refresh.disabled=true;
  status.textContent=job?uiText("Выполняется"):uiText("Загрузка…");
  if(root.hidden||job)return;
  container.setAttribute('aria-busy','true');
  try{
   const state=await api(connector?'/api/app-connector':'/api/site-routes');
   if(!current())return;
   validate(state,connector);
   if(connector)drawConnector(container,state);
   else drawNative(container,state);
  }catch(e){
   if(!current())return;
   error.textContent=e.status===404?uiText("Обновите панель для работы с маршрутами сайтов."):e.message;
  }finally{
   if(current()){
    status.textContent='';
    refresh.disabled=false;
    container.setAttribute('aria-busy','false');
   }
  }
 }
 return {bind,load,matches,pending:j=>job===j,start(j){job=j;void load()},finish(){job=null;void load()},reset(){job=null;generation++}};
})();

function actionEditor(action){
 if(action==='public_routes')return publicRoutes;
 if(action==='device_egress')return deviceEgress;
 if(action==='site_route'||action==='app_connector')return siteRoutes;
}


// The dashboard owns the active exit. Never infer a working path from Online.
const exitFailover=(()=>{
 const t=serveText;
 const priorities=f=>f.enabled?(f.backups?.length?f.backups:[f.backup]):[''];
 const title=n=>n.HostName||n.DNSName||address(n);
 const name=id=>id?title(data.tailscale.peers.find(n=>n.ID===id)||{HostName:id}):'—';
 const choices=s=>s.peers.filter(n=>n.ID&&n.ID!==s.self?.ID&&!n.is_self&&n.ExitNodeOption&&!n.Expired);
 const signature=s=>JSON.stringify([s.prefs.ExitNodeID,s.prefs.ExitNodeExpression,s.exit_advertised,s.backend_state,s.online,data.exit_failover?.revision,
  choices(s).map(n=>[n.ID,n.Online,title(n),address(n)])]);
 function view(s){
  const f=data.exit_failover;
  if(!f)return '';
  const id=s.prefs.ExitNodeID;
  const online=choices(s).filter(n=>n.Online===true);
  const fixed=id&&!s.exit_advertised&&!s.prefs.ExitNodeExpression;
  const ready=fixed&&s.online&&s.backend_state==='Running'&&online.some(n=>n.ID===id);
  const candidates=online.filter(n=>n.ID!==id);
  const edit=ready&&(!f.enabled||id===f.primary)&&candidates.length>0;
  const list=priorities(f);
  const hint=s.exit_advertised?uiText("При выборе внешнего узла роутер перестанет раздавать интернет через Tailscale."):
   !fixed?uiText("Выберите внешний узел ниже, чтобы проверить интернет и настроить резерв."):
   f.enabled&&f.smart&&!edit?t("Выход выбирается по качеству связи. Ручная смена выхода отключит умный выбор.","The router selects an exit by link quality. Switching manually turns off smart selection."):
   f.enabled&&list.includes(id)?(f.auto_return?t("Роутер проверит основной выход после пяти успешных проверок на резерве при доступном основном узле.","The router will try the primary after five successful checks on this backup while the primary is online."):uiText("Чтобы вернуться, выберите основной узел вручную. Резервирование отключится.")):
   !ready?uiText("Основной узел должен быть доступен."):
   !candidates.length?uiText("Для резерва нужен ещё один выходной узел в сети."):
   t("Выберите до четырёх резервов. Без умного выбора после трёх сбоев подряд роутер включит первый доступный резерв по порядку.","Choose up to four backups. With smart selection off, the router picks the first available backup in order after three failures.");
  return `<section id="exit-failover" aria-labelledby="exit-failover-heading">
   <div class="section-heading"><h3 id="exit-failover-heading">${uiText("Резервный выход")}</h3>
    <span id="exit-mode" class="status-badge" role="status"></span></div>
   ${id||f.enabled?`<p class="exit-pair">${uiText("Основной узел")} · <strong>${E(name(f.enabled?f.primary:id))}</strong></p>`:''}
   ${f.enabled&&!edit?list.map((b,i)=>`<p class="exit-pair">${uiText("Резервный узел")} ${i+1} · <strong>${E(name(b))}</strong>${id===b?' · '+t('Выбран','Selected'):''}</p>`).join(''):''}
   <p class="muted small" id="exit-return-status" hidden></p>
   <p class="muted small" id="exit-hint">${hint}</p>
   ${f.enabled&&f.smart?`<details id="exit-quality" open>
    <summary>${t('Качество выходов','Exit quality')}</summary>
    <div data-exit-quality></div>
    <p class="muted small">${t('Медиана задержки и доля пропущенных ответов TSMP за пять последних проверок. Они показывают связь с узлом. Интернет проверяется отдельно через выбранный выход.','Median latency and TSMP reply loss over up to five recent checks measure the link to each node. A separate internet check uses the selected exit.')}</p>
   </details>`:''}
   ${edit?`<form id="exit-backup-form">
    <div data-exit-priorities></div>
    <button type="button" class="text-link" data-exit-more>${t('Добавить резерв','Add backup')}</button>
    ${check('smart',uiText('Умный выбор выхода'),t('Сравнивать задержку и потери раз в минуту. Нестабильные узлы пропускаются. При равной оценке выше приоритет основного узла, затем важен порядок резервов.','Compare latency and loss every minute. Unstable candidates are skipped. Ties favor the primary, then the backup order.'),f.smart)}
    <div class="muted small" data-exit-smart-note hidden>${t('Смена выхода действует на весь профиль и может прервать соединения. Для разных устройств LAN одновременно доступен один выход. После пробной смены роутер проверит интернет и при неудаче попробует вернуть прежний выход.','A switch affects the entire profile and can interrupt connections. LAN devices share a single exit at a time. The router tests internet access after a trial switch and tries to restore the previous exit if the test fails.')}</div>
    ${check('auto_return',uiText('Автовозврат на основной узел'),t('После пяти успешных проверок на резерве при доступном основном узле роутер попробует вернуться. Если интернет не заработает, роутер попытается восстановить резерв.','After five successful checks on the backup while the primary is online, the router tries the primary. If internet access fails it tries to restore the previous backup.'),f.auto_return)}
    <div class="draft-actions" hidden><span>${uiText('Изменения не сохранены')}</span><button type="button" class="text-link">${uiText('Отменить изменения')}</button></div>
    <button type="submit" class="primary" disabled>${f.enabled?uiText("Сменить резерв"):uiText("Включить резервирование")}</button>
   </form>`:''}
   ${f.enabled?`<button id="exit-backup-off" type="button" class="text-link">${uiText("Отключить резервирование")}</button>`:''}
   ${fixed?`<div class="exit-health">
    <button id="exit-check" type="button" aria-describedby="exit-scope">${uiText("Проверить интернет")}</button>
    <span class="muted small" id="exit-scope">${uiText("IPv4 с роутера через")} ${E(name(id))}</span>
    <div id="exit-result" role="status" aria-atomic="true"></div>
   </div>`:''}
   <div id="exit-stale" class="note" role="alert" hidden>${uiText("Выход или настройки резерва изменились. Обновите страницу.")}
    <button type="button" class="text-link">${uiText("Обновить данные")}</button></div>
  </section>`;
 }
 function priorityForm(form,s,f,id,revision){
  const holder=$('[data-exit-priorities]',form),more=$('[data-exit-more]',form),auto=form.elements.auto_return,notice=$('.draft-actions',form);
  const smart=form.elements.smart;
  const candidates=choices(s).filter(n=>n.Online===true&&n.ID!==id);
  const available=v=>candidates.some(n=>n.ID===v);
  let list=priorities(f).slice();
  const params=()=>smart.checked?{enabled:true,primary:id,backups:[...list],auto_return:false,smart:true,revision}:
   list.length===1&&!auto.checked?{enabled:true,primary:id,backup:list[0],revision}:
   {enabled:true,primary:id,backups:[...list],auto_return:auto.checked,revision};
  const changed=()=>settingsEditors.get(form.id)?.changed();
  const ready=()=>form.isConnected&&$('#exit-stale')?.hidden&&list.every(available)&&new Set(list).size===list.length&&changed();
  const refresh=serveDraft(form,params,'exit_failover',ready,form.id);
  function update(){
   auto.disabled=smart.checked;
   auto.closest('label').hidden=smart.checked;
   $('[data-exit-smart-note]',form).hidden=!smart.checked;
   notice.hidden=!changed();
   more.hidden=list.length>=Math.min(4,candidates.length);
   more.disabled=!list.every(available);
   for(const select of $$('select',holder)){
    for(const option of select.options)option.disabled=!!option.value&&(!available(option.value)||option.value!==select.value&&list.includes(option.value));
   }
   refresh(params());
  }
  function render(focus){
   holder.innerHTML=list.map((v,i)=>{
    const label=uiText("Резервный узел")+(list.length===1?'':' '+(i+1));
    const up=t('Поднять выше','Move up')+' · '+label,remove=uiText('Удалить')+' · '+label;
    return `<div class="exit-priority-row">
     <label>${label}<select name="backup" required>
      <option value="">${t('Выберите узел','Select an exit node')}</option>
      ${v&&!available(v)?`<option selected disabled value="${E(v)}">${E(name(v))} · ${t('Недоступен','Unavailable')}</option>`:''}
      ${candidates.map(n=>`<option value="${E(n.ID)}" ${v===n.ID?'selected':''}>${E(title(n))} · ${E(address(n))}</option>`).join('')}
     </select></label>
     ${i?`<button type="button" class="icon-button" data-exit-up="${i}" aria-label="${up}" title="${up}">↑</button>`:''}
     ${list.length>1?`<button type="button" class="icon-button" data-exit-remove="${i}" aria-label="${remove}" title="${remove}">${icon('close')}</button>`:''}
    </div>`;
   }).join('');
   decorateFields(holder);
   const selects=$$('select',holder);
   selects.forEach((select,i)=>select.onchange=()=>{list[i]=select.value;update()});
   for(const btn of $$('[data-exit-up]',holder))btn.onclick=()=>{
    const i=+btn.dataset.exitUp;
    [list[i-1],list[i]]=[list[i],list[i-1]];render(i-1);
   };
   for(const btn of $$('[data-exit-remove]',holder))btn.onclick=()=>{
    const i=+btn.dataset.exitRemove;
    list.splice(i,1);render(Math.min(i,list.length-1));
   };
   update();
   if(focus!=null)selects[focus]?.focus();
  }
  more.onclick=()=>{list.push('');render(list.length-1)};
  smart.onchange=update;
  auto.onchange=update;
  $('.draft-actions button',form).onclick=()=>{list=priorities(f).slice();smart.checked=!!f.smart;auto.checked=!!f.auto_return;render(0)};
  render();
 }
 function quality(f){
  const box=$('[data-exit-quality]');
  if(!box)return;
  const statuses={unavailable:t('Недоступен','Unavailable'),excluded:t('Исключён до','Excluded until'),learning:t('Идёт замер','Sampling'),
   stable:t('Стабильно','Stable'),unstable:t('Нестабильно','Unstable'),leader:t('Лучший кандидат','Best candidate')};
  const html=(f.quality||[]).map(q=>{
   const state=statuses[q.status]||t('Ожидание замера','Awaiting measurement');
   const when=Date.parse(q.until||'');
   const latency=q.ms>=0?q.ms+t(' мс',' ms'):'—';
   const stats=q.count?` · ${latency} · ${t('Потери','Loss')} ${Math.round(100*q.missed/q.count)}% (${q.missed}/${q.count})`:'';
   const text=state+(Number.isFinite(when)?' '+date(when/1000):'')+stats;
   return `<p class="small"><strong>${E(name(q.id))}</strong>${q.id===f.selected?' · '+t('Выбран','Selected'):''}<br><span class="muted">${E(text)}</span></p>`;
  }).join('');
  if(box.innerHTML!==html)box.innerHTML=html;
 }
 function status(f){
  quality(f);
  const mode=$('#exit-mode');
  const label={
   off:uiText("Выключено"),primary:uiText("Выбран основной"),backup:uiText("На резерве"),
   paused:uiText("Резервирование приостановлено"),unavailable:uiText("Резерв недоступен"),
   testing:t('Проверка нового выхода','Testing new exit'),
   returning:t('Проверка основного выхода','Testing primary exit'),return_failed:t('На резерве','On backup'),limited:t('Пауза переключений','Switching paused'),
   switch_error:uiText("Ошибка переключения"),checking:uiText("Проверяю…"),switching:uiText("Переключение…")
  }[f.state]||uiText("Нет данных");
  if(mode.textContent!==label)mode.textContent=label;
  mode.className='status-badge '+({primary:'good',switch_error:'bad',paused:'warn',unavailable:'warn',backup:'warn',return_failed:'warn',limited:'warn'}[f.state]||'');
  const progress=$('#exit-return-status');
  const next=Date.parse(f.retry_after||'')/1000;
  progress.textContent=f.state==='limited'?t('Достигнут лимит в шесть переключений за час. Проверки продолжаются.','Six switches in an hour. Health checks continue.'):
   f.state==='return_failed'&&Number.isFinite(next)?t('Основной выход не прошёл проверку. Следующая попытка не раньше ','Primary check failed. Next attempt no earlier than ')+date(next):
   f.state==='backup'&&f.auto_return?t('До пробного возврата · успешных проверок ','Checks toward a trial return · ')+(f.return_successes||0)+' / 5':'';
  progress.hidden=!progress.textContent;
  const button=$('#exit-check'),out=$('#exit-result');
  if(!button||button.dataset.busy)return;
  button.disabled=['checking','switching'].includes(f.state)||data.tailscale.backend_state!=='Running'||!data.tailscale.online;
  if(!f.checked_at||f.checked_id!==data.tailscale.prefs.ExitNodeID){out.textContent='';return}
  const msg={
   ok:uiText("Интернет доступен"),failed:uiText("Нет ответа от обеих контрольных точек"),
   dns:uiText("Нет ответа DNS"),route:uiText("Маршрут через Tailscale не подтверждён"),
   timeout:uiText("Время проверки истекло"),offline:uiText("Узел не в сети")
  }[f.result]||uiText("Проверка не дала однозначного результата");
  const failures=f.enabled&&f.failures>0?` · ${uiText("Сбоев подряд")} ${f.failures}`:'';
  const text=`${msg}${failures} · ${date(f.checked_at)}`;
  out.className=f.result==='ok'?'exit-ok':'exit-warning';
  if(out.textContent!==text)out.textContent=text;
 }
 function bind(){
  const root=$('#exit-failover');
  if(!root)return;
  const s=data.tailscale,id=s.prefs.ExitNodeID,f=data.exit_failover,revision=f.revision;
  root.dataset.source=signature(s);
  $('#exit-stale button').onclick=()=>refresh(true);
  const form=$('#exit-backup-form'),off=$('#exit-backup-off'),check=$('#exit-check');
  if(form){
   priorityForm(form,s,f,id,revision);
  }
  if(off)off.onclick=()=>plan('exit_failover',{enabled:false,revision},undefined,form&&settingsEditors.get(form.id));
  if(check)check.onclick=async()=>{
   if(check.disabled||check.dataset.busy)return;
   const out=$('#exit-result');
   check.disabled=true;check.dataset.busy='1';
   out.className='muted';out.textContent=uiText("Проверяю…");
   try{
    const reply=await api('/api/exit-check',{id});
    if(!root.isConnected||!session.authenticated)return;
    if(reply?.checked_id!==id||!reply.checked_at)throw Error(uiText("Проверка не дала однозначного результата"));
    delete check.dataset.busy;
    if(root.dataset.source===signature(data.tailscale)&&$('#exit-stale').hidden){
     const latest=data.exit_failover;
     status(latest.checked_at>reply.checked_at?latest:reply);
    }
   }catch(error){
    if(!root.isConnected||!$('#exit-stale').hidden)return;
    delete check.dataset.busy;
    check.disabled=false;out.className='exit-warning';out.textContent=error.message;
   }
  };
  status(f);
 }
 function tick(){
  const root=$('#exit-failover');
  if(!root||!data.exit_failover)return;
  if(root.dataset.source===signature(data.tailscale)&&$('#exit-stale').hidden){status(data.exit_failover);return}
  if(preparingPlan||pendingPlan||$('dialog[open]'))return;
  if(!hasDrafts()){void render();return}
  // A new selection must never silently become the primary of a pending edit.
  $('#exit-stale').hidden=false;
  $('#exit-mode').textContent=uiText("Нет данных");
  $('#exit-mode').className='status-badge warn';
  $('#exit-quality')?.remove();
  const out=$('#exit-result');if(out)out.textContent='';
  for(const el of $$('#exit-backup-form select,#exit-backup-form input,#exit-backup-form button,#exit-backup-off,#exit-check,[data-exit],#exit-options [type=submit]'))el.disabled=true;
 }
 return {choices,view,bind,tick};
})();
function exitView(){const s=data.tailscale,p=s.prefs,selected=p.ExitNodeID||p.ExitNodeIP||p.ExitNodeExpression,nodes=exitFailover.choices(s);return intro(uiText("Выход в интернет"),uiText("Настройка внешнего Exit node и раздачи интернета через этот роутер."))+`<div class="split"><section class="surface"><div class="section-heading"><h2 id="exit-chooser">${uiText("Выход через другое устройство")}</h2><span class="pill">${nodes.length} ${uiText("доступно")}</span></div>${exitFailover.view(s)}<div class="node-choice ${!selected?'selected':''}"><div><h3>${uiText("Прямое подключение")}</h3><p>${uiText("Не использовать другой Exit node")}</p></div><button data-exit="" ${!selected?'disabled':''}>${!selected?uiText("Выбрано"):uiText("Выбрать")}</button></div>${nodes.map(n=>`<div class="node-choice ${n.ID===p.ExitNodeID?'selected':''}"><div><h3>${E(n.HostName)} ${n.ID===p.ExitNodeID?`<span class="pill">${uiText("Текущий")}</span>`:''}</h3><p>${goodBadge(n.Online)} · ${E(address(n))} · ${E(n.OS||uiText("Устройство"))}</p></div><button data-exit="${E(n.ID)}" ${!n.Online||n.ID===p.ExitNodeID?'disabled':''}>${n.ID===p.ExitNodeID?uiText("Выбран"):uiText("Выбрать")}</button></div>`).join('')}${nodes.length?'':`<p class="empty">${uiText("В сети пока нет одобренных Exit nodes. Сначала включите эту роль на одном из устройств и разрешите её в консоли сервера.")}</p>`}<form id="exit-options">${check('allow_lan',uiText("Доступ к своей LAN"),uiText("Исключение для локальной сети при использовании внешнего Exit node. Не управляет объявлением подсетей."),p.ExitNodeAllowLANAccess)}<div class="form-actions"><button type="submit" ${!selected?'disabled':''}>${uiText("Сохранить доступ к LAN")}</button></div></form></section><section class="surface"><h2>${uiText("Этот роутер — Exit node")}</h2><p class="muted">${uiText("Другие устройства смогут использовать интернет-подключение вашего роутера.")}</p><form id="advertise-form">${check('advertise_exit',uiText("Раздавать интернет в Tailscale"),uiText("Объявить этот роутер как выходной узел."),s.exit_advertised)}<div class="note">${uiText("После включения разрешите маршруты")} <code>0.0.0.0/0</code> ${uiText("и")} <code>::/0</code> ${uiText("в консоли Tailscale / Headscale.")}</div><div class="form-actions"><button type="submit" class="primary">${uiText("Проверить и применить")}</button></div></form><div id="egress-section" class="egress-control"><h3>${uiText("Через что раздавать интернет")}</h3><p class="muted">${uiText("Получение политик подключений…")}</p></div><div class="keyline"></div><h3>${uiText("Проверка выхода")}</h3><p class="muted small">${uiText("HTTPS-запрос через интерфейс Tailscale без изменения настроек.")}</p><button data-diag="exit">${uiText("Проверить выход")}</button></section></div>`}
function clientRows(){
 return [{...data.tailscale.self,Online:data.tailscale.online,is_self:true},...data.tailscale.peers];
}
function peersView(){
 if(wakePanel.active())return wakePanel.view();
 const all=clientRows();
 return intro(uiText("Клиенты"),uiText("Клиенты сети Tailscale, их веб-интерфейсы и ваши личные заметки."))+wakePanel.tabs()+`<section class="surface"><div class="section-heading"><h2>${uiText("Узлы сети")} <span class="pill" id="peer-count" aria-live="polite">${all.length}</span></h2><input id="peer-search" aria-controls="peer-results" class="search" type="search" aria-label="${uiText("Найти клиента")}" placeholder="${uiText("Имя, IP или заметка")}" value="${E(query)}"></div><div id="peer-results">${peerTable(all)}</div><div id="peer-none" class="empty" hidden>${uiText("Нет подходящих устройств.")}</div><p class="device-help">${uiText("«Панель» открывает управление этим роутером. «Веб» — адрес другого узла, обычно Tailscale :5252. Это ссылка, а не подтверждение доступности: нужен включённый веб-клиент и доступ через Tailscale. На Headscale 0.29.7 встроенный веб-клиент работает для просмотра сведений. Другой адрес и заметку можно задать в карточке.")}</p></section>`}

function bindPeerActions(root){
 $$('[data-copy-address]',root).forEach(b=>b.onclick=()=>copyAddress(b.dataset.copyAddress,b));
 $$('[data-ping]',root).forEach(b=>b.onclick=()=>diagnose('ping',b.dataset.ping));
 $$('[data-device]',root).forEach(b=>b.onclick=()=>openDevice(b.dataset.device));
}
function bindPeerSearch(input){
 const results=$('#peer-results'),count=$('#peer-count'),empty=$('#peer-none');
 let snapshot=data.tailscale.peers,index;
 // Search the existing rows in place to keep focus, selection, IME and column choices.
 input.oninput=()=>{
  query=input.value;
  const needle=query.toLowerCase();
  if(!index||snapshot!==data.tailscale.peers){
   const all=clientRows();
   // An automatic refresh can arrive while the user is typing.
   if(snapshot!==data.tailscale.peers){
    snapshot=data.tailscale.peers;
    results.innerHTML=peerTable(all);
    bindPeerActions(results);
   }
   const rows=$$('tbody tr',results);
   index=all.map((p,i)=>({row:rows[i],text:[p.HostName,p.DNSName,...(p.TailscaleIPs||[]),data.devices?.[p.ID]?.notes].join(' ').toLowerCase()}));
  }
  let found=0;
  for(const item of index){
   const hide=!item.text.includes(needle);
   if(item.row.hidden!==hide)item.row.hidden=hide;
   if(!hide)found++;
  }
  count.textContent=needle?`${found} / ${index.length}`:String(found);
  empty.hidden=found>0;
 };
 if(query)input.oninput();
}
// Public IPv4 advertisements are independent of default routes. A manually
// entered prefix must never take ownership of an address maintained by DNS.
const publicRoutes=(()=>{
 let generation=0,job=null;
 const malformed=()=>Error(uiText("Роутер вернул неполный ответ. Проверьте соединение."));
 const items=values=>Array.isArray(values)&&values.every(x=>typeof x==='string'&&x.length>0&&x.length<=253);
 function supported(){
  const match=/^v?(\d+)\.(\d+)\./.exec(data.panel_version||session.version||'');
  return !match||Number(match[1])>1||Number(match[1])===1&&Number(match[2])>=17;
 }
 function publishView(){
  if(data.route_catalog)return publicationPanel.view();
  return intro(uiText("Публикация маршрутов"),uiText("Направляйте трафик к выбранным адресам через нужный роутер или телефон без Exit Node."))+
   `<div class="split" id="route-directions">
   <section class="surface" id="public-routes" aria-labelledby="public-title">
    <div class="section-heading"><h2 id="public-title">${uiText("Через этот роутер")}</h2>
    <button type="button" class="icon-button" id="public-refresh" title="${uiText("Обновить")}" aria-label="${uiText("Обновить")}">${icon('refresh')}</button></div>
    <div id="public-status" role="status"></div><div id="public-error" class="error" role="alert"></div>
    <div id="public-content"></div>
   </section>
   <div class="publish-side">
    <section class="surface" id="egress-section"><p class="muted">${uiText("Получение политик подключений…")}</p></section>
    <section class="surface" id="route-receive"><h2>${uiText("Через другие устройства")}</h2>
     ${lanCapacityNotice()}<div id="receiver-editor"></div>
     <a href="#lan-access">${uiText("Настроить доступ устройств")}</a>
    </section>
   </div></div>
   <p class="muted small">${uiText("Локальные сети публикуются отдельно.")} <a href="#routes">${uiText("Подсети и DNS")}</a></p>`;
 }
 function receiveEditor(){
  const root=$('#receiver-editor');
  if(!root)return;
  const state=data.lan_access||{},revision=data.lan_access_revision;
  const devices=state.mode==='selected'?(state.devices||[]).filter(row=>state.device_modes?.[row]!=='deny'):[];
  const groups=data.route_groups===true&&state.mode==='selected'?(state.public_groups||[]):undefined;
  if(!data.route_sources||(!devices.length&&!groups)||!state.bridges||!state.grants||!state.device_modes||!revision){
   root.innerHTML=`<a class="button-link" href="#lan-access">${uiText("Принимать внешние маршруты")}</a><p class="muted small">${uiText("В разделе «Доступ устройств» добавьте устройство и выберите источники внешних маршрутов.")}</p>`;
   root.nextElementSibling.hidden=true;
   return;
  }
  const peers=new Map(data.tailscale.peers.filter(p=>p.ID&&p.ID!==data.tailscale.self.ID).map(p=>[String(p.ID),p]));
  const name=id=>peers.get(id)?.HostName||'#'+id;
  const draft=new Map(Object.entries(state.public_sources||{}));
  if(data.route_catalog){
   publicationPanel.receive(root,state,revision,devices,peers,name,groups,state.group_matches||{});
   return;
  }
  const rows=devices.map((row,i)=>`<option value="${i}">${E(row.split(' ')[0])}</option>`).join('');
  root.innerHTML=`<form id="receiver-form"><label>${uiText("Устройство в локальной сети")}<select name="client">${rows}</select></label>
   <div id="receiver-fields"></div><div class="form-actions"><button type="submit">${uiText("Сохранить приём")}</button>
   <button type="button" class="text-link" id="receiver-reset">${uiText("Отменить изменения")}</button></div></form>`;
  const form=$('#receiver-form'),client=form.elements.client,fields=$('#receiver-fields');
  decorateFields(form);
  const snapshot=()=>JSON.stringify([...draft].sort(([a],[b])=>a.localeCompare(b)));
  let initial=snapshot();
  const changed=()=>form.isConnected&&initial!==snapshot();
  const editor={snapshot,changed,saved(value){initial=value;paint()}};
  settingsEditors.set(form.id,editor);
  function paint(){
   const row=devices[Number(client.value)];
   const follow=!draft.has(row),ids=draft.get(row)||[];
   const auto=follow&&['all','peers','mixed'].includes(state.device_modes[row]);
   $('[type=submit]',form).disabled=!changed();
   $('#receiver-reset').hidden=!changed();
   fields.innerHTML=sourceControls(row,auto,follow,ids,peers,name);
   bindSourceControls(fields,row,draft,paint,peers);
  }
  client.onchange=paint;
  $('#receiver-reset').onclick=()=>{
   draft.clear();
   for(const [row,ids] of JSON.parse(initial))draft.set(row,ids);
   paint();
  };
  form.onsubmit=e=>{
   e.preventDefault();
   const params={};
   for(const k of ['mode','bridges','devices','grants','device_modes','subnets','peer_grants','ipv6_grants','limits'])if(state[k]!=null)params[k]=state[k];
   params.public_sources=Object.fromEntries(draft);
   if(changed())plan('lan_access',params,revision,editor);
  };
  paint();
 }
 function sourceControls(row,auto,follow,ids,peers,name){
  const on=auto||ids.length>0;
  const options=[...new Set([...ids,...peers.keys()])].sort((a,b)=>name(a).localeCompare(name(b)));
  return `<div class="external-sources">
   ${check('external',uiText("Принимать внешние маршруты"),uiText("Для выбранного устройства. Доступ к локальным сетям и публикация своих маршрутов сохраняются."),on)}
   ${follow?`<p class="muted small">${uiText("Как в режиме доступа")}</p>`:''}
   ${on?`<label class="external-pick">${uiText("Добавить источник")}<select data-route-peer><option value="">${uiText("Выберите устройство Tailscale")}</option>${options.filter(id=>!ids.includes(id)).map(id=>`<option value="${E(id)}">${E(name(id))} · ${E(address(peers.get(id)))}</option>`).join('')}</select></label>`:''}
   ${ids.map(id=>`<div class="route-line"><div>${E(name(id))}<div class="muted small">${!peers.get(id)?.Online?uiText("Не в сети"):lanRouteSummary(data.lan_access?.peer_routes?.['@'+id])}</div></div><button type="button" class="text-link" data-drop-peer="${E(id)}">${uiText("Убрать источник")}</button></div>`).join('')}
   ${auto?`<p class="muted small">${uiText("Выбор источника ограничит приём внешних адресов отмеченными узлами.")}</p>`:''}
   <p class="small" role="status" data-source-note></p>
   ${!follow?`<button type="button" class="text-link" data-follow-access>${uiText("Как в режиме доступа")}</button>`:''}
  </div>`;
 }
 function bindSourceControls(root,row,draft,render,peers){
  const box=$('[name=external]',root);
  if(!box)return;
  const set=(ids)=>{if(ids===null)draft.delete(row);else draft.set(row,[...new Set(ids)].sort());render()};
  box.onchange=()=>{
   if(!box.checked){set([]);return}
   // Do not subscribe to a new source without an explicit user choice.
   const selection=document.createElement('label');
   selection.className='external-pick';
   selection.textContent=uiText("Добавить источник");
   const select=document.createElement('select');
   select.dataset.routePeer='';
   select.add(new Option(uiText("Выберите устройство Tailscale"),''));
   for(const [id,p] of peers)select.add(new Option((p.HostName||'#'+id)+' · '+address(p),id));
   select.onchange=()=>{if(select.value)set([select.value])};
   selection.append(select);
   const note=$('[data-source-note]',root);
   note.textContent=uiText("Выберите хотя бы один источник, чтобы включить приём.");
   note.before(selection);
   select.focus();
  };
  const select=$('[data-route-peer]',root);
  if(select)select.onchange=()=>{if(select.value)set([...(draft.get(row)||[]),select.value])};
  $$('[data-drop-peer]',root).forEach(b=>b.onclick=()=>set((draft.get(row)||[]).filter(id=>id!==b.dataset.dropPeer)));
  const reset=$('[data-follow-access]',root);
  if(reset)reset.onclick=()=>set(null);
 }
 function manualList(form,state){
  const input=form.elements.entries,wrap=document.createElement('div'),count=document.createElement('p');
  wrap.id='route-list';
  count.className='muted small';count.setAttribute('role','status');
  const help=$('#public-help',form);
  help.before(count);
  help.after(wrap);
  const paint=()=>{
   const lines=input.value.split(/[,\n]+/).map(x=>x.trim()).filter(Boolean);
   count.textContent=uiText("Записей")+' · '+lines.length+' / 32';
   wrap.innerHTML=lines.slice(0,32).map((value,i)=>{
    const normal=entriesOf(value)?.[0];
    const label=!normal?uiText("Проверьте адрес"):!normal.includes('/')?uiText("Домен"):normal.endsWith('/32')?'IPv4':uiText("Подсеть");
    return `<div class="route-line"><span>${E(value)}<small>${label}</small></span>
     <button type="button" data-edit-route="${i}" class="text-link" aria-label="${uiText("Изменить")} ${E(value)}">${uiText("Изменить")}</button>
     <button type="button" data-delete-route="${i}" class="text-link" aria-label="${uiText("Удалить")} ${E(value)}">${uiText("Удалить")}</button></div>`;
   }).join('');
   $$('[data-edit-route]',wrap).forEach(b=>b.onclick=()=>{
    const match=[...input.value.matchAll(/[^,\n]+/g)].filter(m=>m[0].trim())[Number(b.dataset.editRoute)];
    input.focus();input.setSelectionRange(match.index,match.index+match[0].length);
   });
   $$('[data-delete-route]',wrap).forEach(b=>b.onclick=()=>{
    lines.splice(Number(b.dataset.deleteRoute),1);input.value=lines.join('\n');
    if(!lines.length)form.elements.enabled.checked=false;
    input.dispatchEvent(new Event('input',{bubbles:true}));input.focus();
   });
  };
  input.addEventListener('input',paint);
  $('.draft-actions button',form).addEventListener('click',paint);
  paint();
 }


 function view(){
  const accept=`<form id="accept-routes-form">
   ${check('accept_routes',uiText("Принимать маршруты"),uiText("Использовать разрешённые сервером маршруты других устройств без выбора Exit Node."),data.tailscale.prefs.RouteAll)}
   <div id="accept-lan" class="note warn" hidden>${uiText("Для доступа устройств из LAN нужен приём маршрутов. Сначала измените правила в разделе")} <a href="#lan-access">${uiText("Доступ устройств")}</a>.</div>
   <div class="form-actions"><button type="submit">${uiText("Сохранить приём маршрутов")}</button></div>
  </form>`;
  if(!supported())return `<section class="surface">${accept}</section>`;
  return `<div class="split" id="route-directions">
   <section class="surface">
    <h2>${uiText("Через другие устройства")}</h2>${accept}
    <div class="keyline"></div>
    <div id="egress-section"><p class="muted">${uiText("Получение политик подключений…")}</p></div>
   </section>
   <section class="surface" id="public-routes" aria-labelledby="public-title">
    <div class="section-heading"><h2 id="public-title">${uiText("Через этот роутер")}</h2>
     <button type="button" class="icon-button" id="public-refresh" title="${uiText("Обновить")}" aria-label="${uiText("Обновить")}">${icon('refresh')}</button></div>
    <div id="public-status" role="status"></div><div id="public-error" class="error" role="alert"></div>
    <div id="public-content"></div>
   </section>
  </div>`;
 }
 function manualPrefix(value){
  if(value.includes('/'))return value;
  if(/^\d+(?:\.\d+){3}$/.test(value))return value+'/32';
  if(value.includes(':')&&/^[a-f0-9:.]+$/i.test(value))return value+'/128';
  return value;
 }
 function manualParams(values,form){
  const manual=values.routes.split(/[\n,]+/).map(x=>x.trim()).filter(Boolean).map(manualPrefix);
  return {routes:[...new Set([...manual,...(form.managedRoutes||[])])]};
 }
 function updateManual(state){
  if(!$('#routes-form'))return;
  const form=$('#routes-form'),editor=settingsEditors.get(form.id);
  const old=form.managedRoutes||[],owned=state.owned;
  const unsafe=state.pending||state.drift;
  $('[type=submit]',form).disabled=unsafe;
  $('#manual-protected').hidden=!unsafe;
  form.managedRoutes=owned;
  if(editor.changed())return;
  const managed=new Set([...old,...owned]);
  const previous=form.elements.routes.value.split('\n').filter(x=>x&&!managed.has(x));
  form.elements.routes.value=previous.join('\n');
  editor.saved(editor.snapshot());
 }
 function setAccept(state){
  if(!$('#accept-routes-form'))return;
  const form=$('#accept-routes-form'),editor=settingsEditors.get(form.id);
  const box=form.elements.accept_routes;
  if(state&&(!editor.changed()||state.lan_required&&state.accept)){
   box.checked=state.accept;
   editor.saved(editor.snapshot());
  }
  const required=state?.lan_required===true;
  $('#accept-lan').hidden=!required;
  box.disabled=required&&state.accept;
  $('[type=submit]',form).disabled=box.disabled;
 }
 function entriesOf(text,max=32){
  const lines=text.split(/[,\n]+/).map(x=>x.trim()).filter(Boolean);
  if(lines.length>max)return null;
  const unique=new Set();
  for(const raw of lines){
   if(/[^a-zA-Z0-9./-]/.test(raw))return null;
   const item=raw.toLowerCase(),ip=/^(\d+(?:\.\d+){3})(?:\/(2[4-9]|3[0-2]))?$/.exec(item);
   if(ip){
    const octets=ip[1].split('.').map(Number),bits=Number(ip[2]||32);
    if(octets.some(n=>n>255)||octets.join('.')!==ip[1]||octets[3]%2**(32-bits)!==0)return null;
    unique.add(ip[1]+'/'+bits);
   }else{
    const domain=item.replace(/\.$/,''),parts=domain.split('.');
    if(domain.length>253||parts.length<2||!/^[a-z0-9-]*[a-z]/.test(parts.at(-1))||
     parts.some(x=>!/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(x)))return null;
    unique.add(domain);
   }
  }
  return [...unique];
 }
 function matches(params,preview){
  const changes=preview?.changes;
  if(!preview?.id||!Array.isArray(changes))return false;
  if(params.catalog&&changes.length===5){
   const requested=new Set(params.entries);
   if(changes[4]?.name!=='Без ответа DNS'||!items(changes[4].after)||!changes[4].after.every(s=>requested.has(s)))return false;
  }else if(changes.length!==(params.catalog?4:3))return false;
  if(params.catalog&&(changes[3]?.name!=='Записи и списки'||!publicationPanel.matches(preview.catalog,params.catalog)))return false;
  const [toggle,entries,announced]=changes;
  return toggle?.name==='Раздавать маршруты'&&toggle.after===params.enabled&&
   entries?.name==='Список адресов и доменов'&&JSON.stringify(entries.after)===JSON.stringify(params.entries)&&
   announced?.name==='Объявляемые подсети'&&items(announced.after)&&
   announced.after.every(x=>!x.endsWith('/0')&&/^[\da-fA-F:.]+\/\d+$/.test(x));
 }
 function draw(root,state){
  setAccept(state);
  updateManual(state);
  if(page==='routes'&&data.route_sources){
   $('#public-title').textContent=uiText("Публикация маршрутов");
   root.innerHTML=`<p>${uiText("Внешние маршруты")} · <strong>${state.owned.length}</strong></p><p class="muted small">${uiText("Для доменов, внешних IPv4 и подсетей используйте отдельный список.")}</p><a class="button-link" href="#publish">${uiText("Публикация маршрутов")}</a>`;
   return;
  }
  const warnings=[];
  if(state.pending)warnings.push(uiText("Результат предыдущей записи неизвестен. Сверьте маршруты перед повторным применением."));
  if(state.drift)warnings.push(uiText("Объявленные маршруты изменены вне панели. Проверьте список и примените нужные настройки."));
  if(state.degraded)warnings.push(uiText("Не удалось обновить адреса по DNS. Проверьте домены и соединение."));
  if(items(state.dns_missing)&&state.dns_missing.length)warnings.push(state.dns_missing.length>12?
   routeDetails(uiText("Без ответа DNS"),state.dns_missing):'DNS · '+state.dns_missing.map(E).join(', '));
  if(page==='publish'&&data.route_catalog){
   publicationPanel.draw(root,state,warnings,entriesOf);
   return;
  }
  root.innerHTML=`<form id="public-routes-form">
   ${check('enabled',uiText("Раздавать маршруты"),uiText("Предоставить доступ к выбранным адресам через этот роутер без раздачи всего интернета."),state.enabled)}
   <label>${uiText("Список адресов и доменов")}<textarea name="entries" rows="4" placeholder="example.org&#10;1.1.1.1&#10;8.8.8.0/24" spellcheck="false" autocapitalize="off" autocomplete="off" aria-describedby="public-help public-error">${E(state.entries.join('\n'))}</textarea></label>
   <p class="muted small" id="public-help">${uiText("Вставьте до 32 доменов, IPv4 или сетей /24–/32 через запятую или с новой строки. Поддомены добавляйте отдельно. Всего до 64 маршрутов с учётом локальных сетей.")}</p>
   <p class="muted small">${uiText("Роутер обновляет IPv4 доменов по DNS. Сайты с общим IP тоже могут сменить маршрут. Проверьте одобрение и доступ в Headscale или Tailscale.")}</p>
   ${warnings.length?`<div class="note warn">${warnings.join(' ')}</div>`:''}
   <div class="form-actions"><button type="submit" class="primary">${uiText("Проверить и применить")}</button></div>
  </form>
  ${state.owned.length?`<details id="public-owned"><summary>${uiText("Адреса под управлением панели")} · ${state.owned.length}</summary><ul>${state.owned.map(cidr=>`<li>${E(cidr)}</li>`).join('')}</ul></details>`:''}`;
  const form=$('#public-routes-form',root),error=$('#public-error'),input=form.elements.entries;
  decorateFields(form);
  bindSettingsForm(form,['enabled','entries'],'public_routes',({enabled,entries})=>{
   if(page==='publish'&&settingsEditors.get('egress-form')?.changed()){
    error.textContent=uiText("Сначала примените или отмените выбор политики доступа.");return null;
   }
   const values=entriesOf(entries);
   if(!values||enabled&&!values.length){
    error.textContent=uiText("Укажите до 32 точных доменов, внешних IPv4 или сетей от /24 до /32.");
    input.setAttribute('aria-invalid','true');input.focus();return null;
   }
   return {enabled,entries:values,revision:state.revision};
  });
  const clear=()=>{error.textContent='';input.removeAttribute('aria-invalid')};
  form.oninput=clear;
  $('.draft-actions button',form).addEventListener('click',clear);
  if(page==='publish'){
   manualList(form,state);
   form.refreshPolicy=async()=>{
    try{
     const next=await api('/api/public-routes');
     if(form.isConnected&&state.input_revision&&state.input_revision===next.input_revision&&/^[a-f0-9]{64}$/.test(next.revision)){
      state.revision=next.revision;
      return;
     }
    }catch{}
    if(form.isConnected)error.textContent=uiText("Настройки или профиль изменились. Обновите список маршрутов.");
   };
  }
 }
 async function load(){
  const root=$('#public-content'),request=++generation,owner=session;
  if(!root)return;
  const current=()=>root.isConnected&&generation===request&&owner===session&&session.authenticated;
  const status=$('#public-status'),error=$('#public-error'),button=$('#public-refresh');
  settingsEditors.delete('public-routes-form');
  root.replaceChildren();
  $('#pub-live')?.replaceChildren();
  error.textContent='';
  button.disabled=true;
  root.setAttribute('aria-busy','true');
  status.textContent=job?uiText("Выполняется"):uiText("Загрузка…");
  if(job)return;
  try{
   const state=await api('/api/public-routes');
   if(!current())return;
   if(typeof state?.revision!=='string'||!/^[a-f0-9]{64}$/.test(state.revision)||!items(state.entries)||(!data.route_catalog&&state.entries.length>32)||!items(state.owned)||
    !['enabled','accept','lan_required','pending','drift','degraded'].every(k=>typeof state[k]==='boolean'))throw malformed();
   if(page==='publish'&&data.route_catalog){
    try{state.policy_choices=(await api('/api/egress')).choices}catch{state.policy_choices=[]}
    if(!current())return;
   }
   draw(root,state);
  }catch(e){
   if(!current())return;
   error.textContent=e.status===404?uiText("Обновите панель для работы с публичными маршрутами."):e.message;
  }finally{
   if(current()){
    status.textContent='';
    button.disabled=false;
    root.setAttribute('aria-busy','false');
   }
  }
 }
 function bind(){
  if(page==="publish"){
   if(data.route_catalog)publicationPanel.bind();
   receiveEditor();
  }
  const button=$('#public-refresh');
  if(!button)return;
  button.onclick=()=>{
   if(settingsEditors.get('public-routes-form')?.changed()&&!window.confirm(uiText("Обновить данные и сбросить несохранённые изменения?")))return;
   void load();
  };
  void load();
  void loadEgress();
 }
 return {view,publishView,receiveEditor,sourceControls,bindSourceControls,bind,manualParams,matches,load,pending:j=>job===j,start(j){job=j;void load()},finish(){job=null;void load();void refresh()},reset(){job=null;generation++}};
})();

function routesView(){const p=data.tailscale.prefs;return intro(uiText("Подсети и DNS"),uiText("Управление маршрутами клиента без перезаписи остальных параметров."), `<a class="button-link" href="#lan-access">${uiText("Настроить доступ устройств")}</a>`)+publicRoutes.view()+`<div class="split"><section class="surface"><h2>${uiText("Маршруты подсетей")}</h2><form id="routes-form"><label>${uiText("Подсети за этим роутером")}<textarea name="routes" spellcheck="false" placeholder="192.168.10.0/24">${E((p.AdvertiseRoutes||[]).filter(x=>!x.endsWith('/0')).join('\n'))}</textarea></label><p class="muted small">${uiText("Для локальных сетей и отдельных адресов. Укажите по одной записи в строке. Для IP без маски панель добавит /32 или /128. Разрешите маршруты на сервере.")}</p><div id="manual-protected" class="note warn" hidden>${uiText("Сначала сверьте раздачу публичных маршрутов и обновите список.")}</div><button type="submit" class="primary">${uiText("Проверить маршруты")}</button></form><div class="keyline"></div><form id="route-options">${check('snat',uiText("SNAT для маршрутов подсетей"),uiText("Подменять адрес источника при доступе из Tailscale в локальные сети."),!p.NoSNAT)}${check('stateful',uiText("Фильтрация перенаправленных соединений"),uiText("Отслеживать состояния соединений между интерфейсами."),!p.NoStatefulFiltering)}<div class="form-actions"><button type="submit">${uiText("Сохранить параметры")}</button></div></form></section><section class="surface"><h2>${uiText("DNS и доступ")}</h2><form id="dns-form">${check('accept_dns',uiText("Принимать DNS с сервера"),uiText("На Keenetic обычно выключено, чтобы сохранить штатный DNS роутера."),p.CorpDNS)}${check('shields_up',uiText("Блокировать входящие подключения"),uiText("Узел останется в сети, но перестанет принимать входящие подключения от пиров."),p.ShieldsUp)}<div class="form-actions"><button type="submit">${uiText("Сохранить DNS и доступ")}</button></div></form><div class="note">${uiText("Настройки DHCP и DNS в самой KeeneticOS эта панель не заменяет.")}</div><div class="keyline"></div><h3>${uiText("Объявленные другими узлами сети")}</h3>${pairs(data.tailscale.peers.filter(n=>n.PrimaryRoutes?.length).map(n=>[n.HostName,E(n.PrimaryRoutes.join(', '))]))}</section></div>`}
function nativeView(){
 const button=`<a id="native-web-link" href="${E(routerWebURL('/'))}" target="_blank" rel="noopener noreferrer">${uiText("Веб-конфигуратор роутера")}</a><button type="button" id="native-check">${uiText("Проверить подключение")}</button>`;
 return intro(uiText("Подключение Keenetic"),uiText("Регистрация туннеля Tailscale в KeeneticOS."),button)+
  `<div id="native-status" aria-busy="true"><section class="surface muted" role="status">${uiText("Читаю настройки подключения…")}</section></div>`;
}
let nativeRequest=null, nativeJobId=null;
function nativeResult(n){
 if(!n.available)return `<section class="surface"><h2>${uiText("Не удалось проверить подключение")}</h2><p role="alert">${E(panelMessage(n.error)||uiText("KeeneticOS не вернула состояние интерфейса."))}</p></section>`;
 const routerLink=`<a href="${E(location.protocol+'//'+location.hostname+'/')}" target="_blank" rel="noopener">${uiText("Открыть веб-конфигуратор роутера")}</a>`;
 if(!n.exists)return `<section class="surface"><div class="section-heading"><h2>${E(n.name)}</h2><span class="status-badge warn">${uiText("Отсутствует")}</span></div>
  <p>${uiText("Создайте запись для туннеля")} <code>${E(n.tun)}</code>${uiText(", чтобы KeeneticOS распознавала его в таблице маршрутов.")}</p>
  <form id="native-form"><details><summary>${uiText("Параметры подключения")}</summary>
  <div class="form-grid"><label>${uiText("Название подключения")}<input name="description" value="Tailscale" maxlength="50" required></label>
  <label>MTU<select name="mtu">${[1280,1360,1420,1500].map(m=>`<option>${m}</option>`).join('')}</select></label></div>
  ${check('global',uiText("Показывать в «Приоритетах подключений» Keenetic"),n.priority_available?uiText("Tailscale получит приоритет 1, ниже действующего приоритета основного интернет-подключения."):uiText("KeeneticOS не подтвердила основной выход с более высоким приоритетом. Доступна регистрация туннеля без добавления в этот список."),n.priority_available===true)}
  ${check('save',uiText("Сохранить после перезагрузки"),uiText("Записать подключение в конфигурацию KeeneticOS."),true)}</details>
  <p class="muted small">${uiText("Если туннель уже работает, при его регистрации связь через Tailscale может ненадолго прерваться.")}</p>
  <div class="form-actions"><button class="primary" type="submit" ${nativeJobId?'disabled':''}>${uiText("Создать подключение Tailscale")}</button></div></form></section>`;
 const policies=n.policies||[];
 return `<div class="split"><section class="surface"><div class="section-heading"><h2>${E(n.description||n.name)}</h2><span class="status-badge good">${uiText("Зарегистрировано")}</span></div>
  ${pairs([[uiText("Интерфейс KeeneticOS"),E(n.name)],[uiText("Тип"),'OpkgTun'],[uiText("Интерфейс Linux"),E(n.tun)],[uiText("Состояние"),n.connected?uiText("Подключён"):uiText("Отключён")],['MTU',E(n.mtu)],[uiText("В «Приоритетах подключений»"),n.global?uiText("Да"):uiText("Нет")]])}
  ${routerLink}</section><section class="surface"><h2>${uiText("Связанные политики")}</h2>
  ${policies.length?pairs(policies.map(p=>[p.name,`${uiText("Таблица")} `+E(p.table)])):`<p class="muted">${uiText("Политик с этим подключением пока нет.")}</p>`}</section></div>`;
}
async function checkNativeConnection(){
 const root=$('#native-status'),button=$('#native-check');
 if(!root||!session.authenticated)return;
 button.disabled=true;button.textContent=uiText("Проверяю…");root.setAttribute('aria-busy','true');
 const oldForm=$('#native-form',root);
 if(oldForm)oldForm.querySelector('[type=submit]').disabled=true;
 if(!nativeRequest)nativeRequest=api('/api/native').finally(()=>{nativeRequest=null;});
 let result;
 try{result=await nativeRequest;}catch(error){result={available:false,error:error.message};}
 if(!root.isConnected||!session.authenticated)return;
 const draft=oldForm?fields(oldForm,['description','mtu','global','save']):null;
 const expanded=oldForm?.querySelector('details').open;
 root.innerHTML=nativeResult(result);
 root.setAttribute('aria-busy','false');
 button.disabled=false;button.textContent=uiText("Проверить подключение");
 const form=$('#native-form',root);
 if(form){
  form.elements.global.disabled=result.priority_available!==true;
  if(draft){
   form.elements.description.value=draft.description;form.elements.mtu.value=draft.mtu;
   if(!form.elements.global.disabled&&!oldForm.elements.global.disabled)form.elements.global.checked=draft.global;
   form.elements.save.checked=draft.save;
   form.querySelector('details').open=expanded;
  }
  form.onsubmit=e=>{
   e.preventDefault();
   if(!nativeJobId&&!nativeRequest)plan('native_create',{description:form.elements.description.value,mtu:Number(form.elements.mtu.value),global:form.elements.global.checked,save:form.elements.save.checked});
  };
 }
 decorateFields(root);
}
function diagnosticsView(){return intro(uiText("Диагностика"),uiText("Проверки выполняются на роутере и не меняют его сетевые настройки."))+`
 ${troublePanel.view()}
 ${policyHook.view()}
 <section class="surface"><div class="section-heading"><h2>${uiText("Состояние панели и клиента")}</h2><div class="actions"><button id="check-health" class="primary">${uiText("Проверить состояние")}</button><a href="/api/support-report" download>${uiText("Скачать отчёт")}</a></div></div><p class="muted small">${uiText("Версии компонентов, интерфейс, права доступа и место для обновлений. Отчёт не включает адреса, имена устройств, сервер управления, заметки, журналы и ключи.")}</p><div id="health-result" aria-live="polite"></div></section>
 <div class="split"><section class="surface"><h2>${uiText("Проверки сети")}</h2><div class="node-choice"><div><h3>${uiText("Соединение и DERP")}</h3><p>${uiText("NAT, UDP и доступность серверов ретрансляции.")}</p></div><button data-diag="netcheck">${uiText("Проверить")}</button></div><div class="node-choice"><div><h3>${uiText("Выход в интернет")}</h3><p>${uiText("HTTPS-запрос через")} ${E(data.config.tun)}.</p></div><button data-diag="exit">${uiText("Проверить")}</button></div><div class="node-choice"><div><h3>${uiText("Правила маршрутизации")}</h3><p>${uiText("Просмотр действующих правил IPv4.")}</p></div><button data-diag="routes">${uiText("Показать")}</button></div></section>
 <section class="surface"><h2>${uiText("Проверка устройства")}</h2><form id="ping-form"><label>${uiText("Устройство")}<select name="target">${data.tailscale.peers.map(n=>`<option value="${E(address(n))}">${E(n.HostName)} — ${E(address(n))}</option>`).join('')}</select></label><label>${uiText("Тип проверки")}<select name="kind"><option value="ping">${uiText("Соединение: direct / DERP")}</option><option value="tsmp">${uiText("Туннель WireGuard: TSMP")}</option></select></label><button type="submit" class="primary" ${data.tailscale.peers.length?'':'disabled'}>${uiText("Проверить устройство")}</button></form><div class="note">${uiText("Первая проверка показывает путь к узлу. TSMP дополнительно проверяет обмен пакетами через WireGuard. Доступность отдельного приложения зависит от его настроек и ACL.")}</div><h3>${uiText("Последние операции")}</h3><ul class="job-list">${jobRows()}</ul></section></div>`}
async function loadHealth(){
 const b=$('#check-health');b.disabled=true;
 try{const x=await api('/api/health'),root=$('#health-result');if(!root)return;root.innerHTML=`<div class="table-wrap"><table class="table"><thead><tr><th>${uiText("Проверка")}</th><th>${uiText("Результат")}</th></tr></thead><tbody>${x.checks.map(c=>`<tr><td>${E(uiText(c.label))}</td><td><span class="status-badge ${c.state==='ok'?'good':'warn'}">${c.state==='ok'?uiText("В порядке"):uiText("Проверьте")}</span><p class="muted small">${E(panelMessage(c.detail))}</p></td></tr>`).join('')}</tbody></table></div><p class="muted small">CLI: ${E(x.versions.cli||'—')} ${uiText("· Демон:")} ${E(x.versions.daemon_file||'—')} ${uiText("· Работает:")} ${E(x.versions.running||'—')}<br>${uiText("Память панели:")} ${x.resources.panel_rss_bytes===null?'—':bytes(x.resources.panel_rss_bytes)} ${uiText("· Потоков:")} ${E(x.resources.panel_threads??'—')} ${uiText("· Свободно:")} ${bytes(x.resources.free_bytes)}</p>`}
 catch(error){toast(error.message,true)}finally{b.disabled=false}
}
function logsView(){return intro(uiText("Журналы"),uiText("События панели и доступные журналы клиента. Ключи и секреты скрываются."))+`<section class="surface"><div class="section-heading"><h2>${uiText("События")}</h2><div class="actions"><select id="log-kind" aria-label="${uiText("Выбрать журнал")}"><option value="panel">${uiText("Панель")}</option><option value="client">Tailscale</option></select><button id="load-logs">${uiText("Обновить")}</button></div></div><pre id="logs-output" class="console" tabindex="0" aria-labelledby="log-kind">${uiText("Загрузка…")}</pre></section>`}
function backupsView(){return intro(uiText("Резервные копии"),uiText("Сохранение настроек клиента без переноса секретного ключа устройства."),`<button class="primary" id="create-backup">${uiText("Создать копию")}</button><button id="import-backup">${uiText("Импортировать")}</button><input type="file" id="backup-file" accept="application/json,.json" hidden>`)+`<section class="surface"><h2>${uiText("Сохранённые настройки")}</h2><div id="backup-list" class="muted">${uiText("Загрузка…")}</div><div class="note">${uiText("Копия содержит настройки клиента и подсетей. Выбор Exit node, его объявление и ключ устройства не восстанавливаются автоматически: они управляются отдельно.")}</div></section>`+backupStorePanel.view()+rescueGuide.view()}
function awgView(){
 return intro('AmneziaWG',uiText("Дополнительный режим подключения Tailscale. По умолчанию используется официальный клиент с WireGuard."))+
  `<section id="awg-section" aria-live="polite"><p class="muted">${uiText("Загрузка…")}</p></section>`;
}
function awgPrivacy(){
 return `<p class="muted small awg-privacy">${uiText("Профиль содержит общий ключ. Создавайте и передавайте JSON только в доверенной сети.")}</p>`;
}
function awgSetup(info){
 const tag=info.install_version,known=validAWGTag(tag);
 const downgrade=info.downgrade_from;
 const validSource=!downgrade||(/^\d{1,4}(?:\.\d{1,4}){2}$/.test(downgrade)&&downgrade===data.tailscale.version.split('-')[0]);
 const blocked=info.install_blocked||(known?(validSource?'':uiText("Не удалось проверить версию")):uiText("Не удалось подтвердить выпуск Tailscale-AWG на GitHub."));
 return `<div class="awg-grid awg-setup">
  <section class="surface">
   <div class="section-heading"><h2>${uiText("Клиент Tailscale")}</h2><span class="pill">WireGuard</span></div>
   <p>${uiText("Официальный клиент Tailscale")} ${E(data.tailscale.version.split('-')[0])}</p>
   <p>${uiText("Для AmneziaWG нужна неофициальная сборка Tailscale от LiuTangLei. Панель проверит SHA-256 и перезапустит клиент. Режим WireGuard сохранится.")}</p>
   ${known?`<div class="awg-version"><strong>Tailscale-AWG ${E(tag)}</strong> ${awgNotes(tag)}</div>`:''}
   ${blocked?`<div class="note warn">${E(panelMessage(blocked))}</div>`:downgrade?`<div class="note warn" id="awg-downgrade-note">
    <strong>${uiText("Понижение версии Tailscale")} · ${E(downgrade)} → ${E(tag.slice(1).split('-')[0])}</strong>
    <p>${uiText("В сборке AWG могут отсутствовать новые исправления, в том числе для Tailnet Lock. Сейчас Tailnet Lock выключен. VPN ненадолго отключится.")}</p>
    <label class="awg-consent"><input type="checkbox" autocomplete="off" id="awg-downgrade"><span>${uiText("Понимаю риск и согласен установить более старую версию Tailscale")}</span></label>
   </div>`:`<p class="muted small">${uiText("Соединение с роутером через Tailscale ненадолго прервётся.")}</p>`}
   <div class="actions"><button type="button" class="primary" id="awg-install" ${blocked||downgrade?'disabled':''}>${uiText("Скачать и установить Tailscale-AWG")}</button>
    <button type="button" id="awg-refresh">${blocked?uiText("Проверить ещё раз"):uiText("Проверить обновления")}</button></div>
  </section>
  <section class="surface">
   <h2>${uiText("Профиль AmneziaWG 3.1")}</h2>
   <p>${uiText("Создайте общий профиль заранее или используйте JSON с другого устройства. Выбрать режим и применить профиль можно после установки Tailscale-AWG.")}</p>
   <button id="awg-create-file" type="button">${uiText("Создать и скачать JSON")}</button>
   ${awgPrivacy()}
  </section>
 </div>`;
}
function awgConnection(info){
 const current={wireguard:'WireGuard',awg2:'AWG v2',awg3:'AWG v3',awg31:'AWG v3.1',external:uiText("Внешнее управление")};
 const active=info.mode!=='wireguard';
 const restore=info.restore_allowed&&!active;
 const heading=`<div class="section-heading"><h2>${uiText("Режим подключения")}</h2><span id="awg-current" class="pill">${E(current[info.mode]||uiText("Нет ответа"))}</span></div>`;
 if(!info.editable||info.trial||info.pending_restart||info.unverified||!info.available){
  const text=info.trial?uiText("Подтвердите новый транспорт или дождитесь возврата прежнего режима."):
   info.unverified?uiText("Не удалось подтвердить установленную сборку Tailscale-AWG. Замена клиента заблокирована."):
   info.available?uiText("Транспорт управляется вне панели или ожидает перезапуска. Параметры сохранены без изменений."):uiText("Не удалось проверить транспорт локального клиента Tailscale.");
  return heading+`<p class="note warn">${E(text)}</p><button type="button" id="awg-refresh">${uiText("Проверить ещё раз")}</button>`;
 }
 return `<div class="awg-grid">
 <section class="surface">${heading}
  <form id="awg-form" autocomplete="off">
   <label>${uiText("Протокол")}<select id="awg-mode"><option value="wireguard">WireGuard</option><option value="awg">AmneziaWG 3.1</option></select></label>
   ${active?`<div class="awg-active"><button type="button" id="awg-export">${uiText("Скачать действующий профиль")}</button></div>`:''}
   <div id="awg-editor">
    <p class="note warn">${uiText("Прямые соединения с обычными клиентами могут прерваться.")}</p>
    <p class="muted small">${active?uiText("Действующий профиль скрыт. Чтобы заменить его, создайте или импортируйте новый."):uiText("Создайте общий профиль или загрузите JSON с другого устройства.")}</p>
    <div class="actions">
     <button type="button" id="awg-generate">${uiText("Создать профиль v3.1")}</button>
     <input id="awg-file" type="file" accept=".json,application/json" hidden><button type="button" id="awg-open">${uiText("Открыть JSON")}</button>
    </div>
    <label>${uiText("Общий профиль AWG")}<input id="awg-json" type="password" autocomplete="new-password" spellcheck="false" maxlength="61440" placeholder="${uiText("Вставьте JSON профиля")}"></label>
    <div class="actions">
     <button type="button" id="awg-save" disabled>${uiText("Скачать JSON")}</button>
     <span id="awg-draft" class="muted small" role="status"></span>
    </div>
    ${awgPrivacy()}
   </div>
   <p class="note" id="awg-guidance"></p>
   <p class="error" role="alert" id="awg-error"></p>
   <div class="form-actions"><button type="submit" class="primary">${uiText("Проверить и применить")}</button></div>
  </form>
 </section>
 <div>
  ${clientUpdateCard()}
  <section class="surface awg-return"><h2>${uiText("Официальный клиент")}</h2>
   <div id="awg-comparison" aria-live="polite">${awgComparison(updateNotices?.client)}</div>
   <p class="muted small">${active?uiText("Сначала скачайте действующий профиль, выберите WireGuard и подтвердите переключение. Затем можно вернуть официальный клиент."):
    restore?uiText("Панель загрузит стабильную версию Tailscale. VPN ненадолго отключится."):uiText("Для возврата проверьте подключение к Tailscale.")}</p>
   <button type="button" id="awg-restore" ${restore?'':'disabled'}>${uiText("Вернуть официальный клиент")}</button>
  </section>
  <details class="awg-help"><summary>${uiText("Совместимость и доступ к профилю")}</summary>
   <p class="muted small">${uiText("Для прямой связи всем устройствам нужен одинаковый профиль. На обычных клиентах связь может прерваться.")}</p>
   <p class="muted small">${uiText("Через awg sync совместимые узлы, известные роутеру, могут получить общий профиль с ключом защиты заголовков. Используйте AWG только в доверенной сети.")}</p>
  </details>
 </div></div>`;
}
// The server never includes profile material in the dashboard. Fetch a profile
// only after an explicit action, without persisting it in navigation or storage.
function checkedAWGJSON(text){
 let obj;
 try{obj=JSON.parse(text);}catch{}
 if(!obj||typeof obj!=='object'||Array.isArray(obj)||new TextEncoder().encode(text).length>61440)
  throw Error(uiText("Проверьте формат JSON."));
 return text;
}
function downloadAWGProfile(text){
 const url=URL.createObjectURL(new Blob([checkedAWGJSON(text)],{type:'application/json'}));
 const a=document.createElement('a');a.href=url;a.download='tailscale-awg-profile.json';
 document.body.append(a);a.click();a.remove();
 setTimeout(()=>URL.revokeObjectURL(url),30000);
}
function allowAWGDownload(){
 return window.confirm(uiText("Файл содержит общий ключ AWG. Скачать его на это устройство?"));
}
async function requestAWGProfile(action,button,receive){
 if(button.disabled)return;
 button.disabled=true;
 try{
  const result=await api('/api/awg/'+action,{});
  if(button.isConnected&&session.authenticated)receive(checkedAWGJSON(JSON.stringify(result.profile)));
 }catch(e){if(button.isConnected)toast(e.message,true);}
 finally{button.disabled=false;}
}
function bindAWGForm(info){
 const mode=$('#awg-mode'),input=$('#awg-json'),file=$('#awg-file'),save=$('#awg-save'),form=$('#awg-form'),error=$('#awg-error');
 const submit=$('[type="submit"]',form),draft=$('#awg-draft'),generate=$('#awg-generate');
 const active=info.mode!=='wireguard';
 mode.value=active?'awg':'wireguard';
 function update(){
  const standard=mode.value==='wireguard';
  $('#awg-editor').hidden=standard;
  save.disabled=!input.value.trim();
  submit.disabled=standard?!active:save.disabled;
  $('#awg-guidance').textContent=standard?(active?
   uiText("При переходе на WireGuard профиль AWG будет удалён с роутера. Сначала сохраните его на устройстве."):
   uiText("Сейчас работает WireGuard. Выберите AmneziaWG, чтобы настроить профиль.")):
   uiText("На других устройствах нужен такой же профиль. Проверьте связь после перезапуска и подтвердите её в течение 120 секунд. При отсутствии подтверждения вернётся прежний режим.");
  error.textContent='';
 }
 mode.onchange=update;
 input.oninput=()=>{draft.textContent='';update();};
 update();
 $('#awg-open').onclick=()=>file.click();
 file.onchange=async()=>{
  const f=file.files[0];file.value='';
  if(!f)return;
  try{
   if(f.size>61440)throw Error(uiText("Файл слишком большой"));
   const text=checkedAWGJSON(await f.text());
   if(!form.isConnected||!session.authenticated)return;
   input.value=text;draft.textContent=uiText("Файл загружен");update();
  }catch(e){error.textContent=e.message;input.value='';save.disabled=submit.disabled=true;draft.textContent='';}
 };
 generate.onclick=()=>{
  if(input.value&&!window.confirm(uiText("Заменить введённый профиль новым?")))return;
  void requestAWGProfile('generate',generate,text=>{input.value=text;draft.textContent=uiText("Профиль создан");update();});
 };
 save.onclick=()=>{
  try{if(allowAWGDownload())downloadAWGProfile(input.value);}
  catch(e){error.textContent=e.message;}
 };
 const exp=$('#awg-export');
 if(exp)exp.onclick=()=>{if(allowAWGDownload())void requestAWGProfile('export',exp,downloadAWGProfile);};
 form.onsubmit=async event=>{
  event.preventDefault();
  if(submit.disabled)return;
  const params={mode:mode.value}, original=input.value;
  try{
   if(mode.value==='awg')params.profile=checkedAWGJSON(input.value.trim());
   const editor={snapshot:()=>JSON.stringify([mode.value,input.value])};
   await plan('awg',params,undefined,editor);
   if(pendingPlan?.action==='awg'&&pendingPlan.savedDraft.editor===editor&&form.isConnected){
    // Retain a cancelled edit only while the confirmation dialog is open.
    pendingPlan.savedDraft=null;
    const label=draft.textContent;
    pendingPlan.restoreDraft=()=>{
     if(form.isConnected&&session.authenticated&&!input.value){
      input.value=original;draft.textContent=label;update();
     }
    };
    input.value='';draft.textContent='';update();
   }
  }catch(e){error.textContent=e.message;}
 };
}
async function loadAWG(){
 const root=$('#awg-section');
 if(!root)return;
 const loading=document.createElement('p');loading.className='muted';loading.setAttribute('role','status');
 loading.textContent=data.client_channel==='awg'?uiText("Загрузка…"):uiText("Проверяю выпуски Tailscale-AWG на GitHub…");
 root.setAttribute('aria-busy','true');
 root.replaceChildren(loading);
 let info;
 try{
  info=await api('/api/awg');
  if(typeof info?.installed!=='boolean')throw Error(uiText("Роутер вернул неполный ответ. Проверьте соединение."));
 }
 catch(e){
  if(loading.isConnected){
   loading.className='note warn';loading.textContent=e.message;
   const retry=document.createElement('button');retry.id='awg-refresh';retry.type='button';retry.textContent=uiText("Проверить ещё раз");retry.onclick=loadAWG;root.append(retry);
  }
  return;
 }finally{if(loading.isConnected)root.removeAttribute('aria-busy');}
 if(!loading.isConnected||!session.authenticated)return;
 data.client_channel=info.installed?'awg':'';
 data.client_release=info.installed?info.version:'';
 root.innerHTML=info.installed?awgConnection(info):awgSetup(info);
 decorateFields(root);
 const action=(id,fn)=>{const b=$(id,root);if(b)b.onclick=fn;};
 action('#awg-refresh',loadAWG);
 const consent=$('#awg-downgrade',root),install=$('#awg-install',root);
 if(consent){
  consent.removeAttribute('role');
  consent.checked=false;
  consent.onchange=()=>{install.disabled=!consent.checked;};
 }
 action('#awg-install',()=>{
  if(!install.isConnected||install.disabled||info.install_blocked||!validAWGTag(info.install_version))return;
  if(!info.downgrade_from)return plan('install_awg');
  if(!consent?.checked)return;
  consent.checked=false;install.disabled=true;
  return plan('install_awg',{downgrade_from:info.downgrade_from,downgrade_to:info.install_version});
 });
 action('#awg-restore',()=>plan('restore_official'));
 action('#check-update',checkUpdate);
 action('#awg-create-file',e=>{if(allowAWGDownload())void requestAWGProfile('generate',e.currentTarget,downloadAWGProfile);});
 if($('#awg-form'))bindAWGForm(info);
 if(info.trial)renderAWGTrial(info.trial);
}
let awgTrialTimer=null;
function renderAWGTrial(trial){
 const root=$('#awg-trial');
 clearInterval(awgTrialTimer);
 if(!trial){
  const wasOpen=!root.hidden;
  root.hidden=true;root.replaceChildren();delete root.dataset.key;
  if(wasOpen&&$('#awg-section'))void loadAWG();
  return;
 }
 const pending=trial.phase==='pending',key=trial.id+'-'+trial.phase;
 if(root.dataset.key!==key){
  root.hidden=false;root.dataset.key=key;
  root.innerHTML=`<strong>${pending?uiText("Проверьте связь с другим устройством и подтвердите сохранение транспорта."):uiText("Не удалось подтвердить возврат прежнего транспорта. Проверьте службу Tailscale и повторите откат.")}</strong>`+
   '<span id="awg-remaining" class="small" aria-live="off"></span><div class="actions"></div>';
  const action=(name,label)=>{
   const b=document.createElement('button');b.type='button';b.textContent=label;b.id='awg-'+name;
   if(name==='confirm')b.className='primary';
   b.onclick=async()=>{
    for(const item of $$('button',root))item.disabled=true;
    try{
     const result=await api('/api/awg/'+name,{id:trial.id});
     if(name==='confirm'){renderAWGTrial(null);toast(panelMessage(result.message));await refresh(false);}
     else await showJob(result.id,null,'awg_rollback');
    }catch(e){toast(e.message,true);for(const item of $$('button',root))item.disabled=false;}
   };
   $('.actions',root).append(b);
  };
  if(pending&&trial.id)action('confirm',uiText("Связь работает, сохранить"));
  if(trial.id)action('rollback',uiText("Вернуть прежний режим"));
 }
 if(pending){
  const until=Date.now()+trial.remaining*1000;
  const tick=()=>{
   const left=Math.max(0,Math.ceil((until-Date.now())/1000));
   $('#awg-remaining').textContent=uiText("До автоматического возврата")+ ' · '+left+' '+uiText("сек.");
   if(!left){clearInterval(awgTrialTimer);for(const b of $$('button',root))b.disabled=true;}
  };
  awgTrialTimer=setInterval(tick,1000);tick();
 }
}

function awgComparison(info){
 if(info?.channel!=='awg'||info.current!==data.client_release||info.status!=='ok'||!/^\d{1,4}(?:\.\d{1,4}){2}$/.test(info.official_latest))return '';
 const title=info.official_newer?uiText("Вышла более новая официальная версия."):uiText("Стабильная версия");
 return `<p class="${info.official_newer?'note warn':'muted small'}">${title} <a href="https://tailscale.com/changelog" target="_blank" rel="noopener noreferrer">Tailscale ${E(info.official_latest)}</a></p>`;
}
function awgUpdateLabel(info){
 return info?.channel==='awg'&&info.current===data.client_release&&info.status==='ok'&&validAWGTag(info.current)&&validAWGTag(info.latest)&&info.available&&!info.blocked&&info.current!==info.latest?
  uiText("Обновить Tailscale-AWG"):uiText("Проверить обновления");
}
function showAWGRelease(note,info){
 const comparison=$('#awg-comparison');
 if(comparison)comparison.innerHTML=awgComparison(info);
 $('#check-update').textContent=awgUpdateLabel(info);
 note.innerHTML=awgNotice(info)+' '+awgNotes(info.status&&info.status!=='ok'?data.client_release:info.latest);
}
function clientUpdateCard(){
 const awg=data.client_channel==='awg',current=awg?data.client_release:data.tailscale.version.split('-')[0];
 const description=awg?uiText("Неофициальный канал LiuTangLei для ARM64. Проверка SHA-256 и сохранение профиля AWG."):uiText("Официальный стабильный ARM64-клиент. Проверка SHA256 и сохранение ключей устройства.");
 const info=updateNotices?.client;
 let note=uiText("Кнопка проверит версию и предложит установку, если есть обновление.");
 if(awg){
  if(!validAWGTag(current))note=uiText("Не удалось подтвердить установленную сборку Tailscale-AWG. Замена клиента заблокирована.");
  else if(info?.channel==='awg'&&info.current===current)note=awgNotice(info)+' '+awgNotes(info.status==='ok'?info.latest:current);
  else note+=' '+awgNotes(current);
 }
 return `<section class="surface" id="client-updates">
  <div class="section-heading"><h2>${awg?'Tailscale-AWG':uiText("Клиент Tailscale")}</h2><span class="pill">${E(current||uiText("Не проверен"))}</span></div>
  <p class="muted small">${description}</p>
  <div id="update-info" class="note" role="status">${note}</div>
  <div class="actions"><button class="primary" id="check-update" ${awg&&!validAWGTag(current)?'disabled':''}>${awg?awgUpdateLabel(info):uiText("Обновить клиент Tailscale")}</button>${page==='system'?`<a href="#awg">${awg?uiText("Настроить AmneziaWG"):uiText("Необязательный модуль AmneziaWG")}</a>`:''}</div>
 </section>`;
}
function systemView(){
 const p=data.tailscale.prefs;
 return intro(uiText("Клиент и панель"),uiText("Отдельное обновление WebUI и клиента Tailscale. Установка выполняется после подтверждения."))+`
 <div class="split updates-grid">
  ${clientUpdateCard()}
  <section class="surface"><div class="section-heading"><h2 id="panel-update-heading-card">WebUI TailscaleKeen</h2><span class="pill">${E(data.panel_version)}</span></div><p class="muted small">${uiText("Панель из GitHub Releases. Сохранение учётной записи, порта и настроек; откат при ошибке запуска.")}</p><div id="panel-update-info" class="note">${uiText("Кнопка проверит версию и предложит установку, если есть обновление.")}</div><div class="actions"><button class="primary" id="check-panel-update">${uiText("Обновить WebUI TailscaleKeen")}</button></div></section>
 </div><div class="keyline"></div><div class="split"><div class="stack">
 <section class="surface"><h2>${uiText("Дополнительные параметры")}</h2><form id="advanced-form"><label>${uiText("Имя устройства")}<input name="hostname" value="${E(p.Hostname||data.tailscale.self.HostName||'keenetic')}" maxlength="63"></label><label>${uiText("Интеграция firewall")}<select name="netfilter">${['on','nodivert','off'].map(x=>`<option value="${x}" ${x===({0:'off',1:'nodivert',2:'on'}[p.NetfilterMode])?'selected':''}>${x}${x==='nodivert'?` ${uiText("— собственные правила Keenetic")}`:''}</option>`).join('')}</select></label>${check('ssh','Tailscale SSH',uiText("Доступ по правилам SSH вашей сети; это отдельный SSH-сервер Tailscale."),p.RunSSH)}${check('webclient',uiText("Встроенный веб-клиент Tailscale"),uiText("Просмотр сведений на порту 5252 через сеть Tailscale. Управление требует поддержки авторизации сервером."),p.RunWebClient)}<div class="form-actions"><button type="submit">${uiText("Проверить параметры")}</button></div></form></section>
 <section class="surface"><h2>${uiText("Управление панелью")}</h2>${pairs([[uiText("Вход"),E(uiText(data.config.auth_source))],[uiText("Порт"),E(data.config.port)],[uiText("Среда"),E(data.system.architecture)+' / Entware'],[panelLanguage==='en'?'Temperature':'Температура',`<span data-local-thermal>${E(thermalReading(data.system?.thermal))}</span>`]])}<div class="keyline"></div><h3>${uiText("Полное удаление")}</h3><p class="muted small">${uiText("Удаление панели, клиента, его ключей и интеграции выполняется одной SSH-командой.")}</p><pre class="console">tailscalekeen uninstall --purge</pre><button id="purge-plan">${uiText("Посмотреть список удаления")}</button><pre id="purge-output" hidden></pre></section></div>
 <div class="stack"><section class="surface"><h2>${uiText("Подключение к сети")}</h2><p><a href="#profiles">${uiText("Профили подключения")}</a></p><form id="connect-form"><label>${uiText("Сервер управления")}<input type="url" name="server" value="${E(p.ControlURL||'https://controlplane.tailscale.com')}" required></label><label>${uiText("Имя устройства")}<input name="hostname" value="${E(p.Hostname||data.tailscale.self.HostName||'keenetic')}" required maxlength="63"></label><label>${uiText("Ключ регистрации")} <span class="small">${uiText("необязательно")}</span><input name="auth_key" type="password" autocomplete="off" placeholder="${uiText("Оставьте пустым для входа в браузере")}"></label><p class="muted small">${uiText("Для Headscale укажите URL своего сервера. Ключ передаётся клиенту через защищённый файл и сразу удаляется.")}</p><button type="submit" class="primary">${uiText("Подключить")}</button></form>${authLink()}<div class="keyline"></div><button class="danger" data-action="logout">${uiText("Выйти из сети Tailscale")}</button></section></div></div>`
}
function lanCapacityNotice(){
 return `<div class="note warn" role="alert" data-lan-capacity ${data.lan_access?.capacity_warning?'':'hidden'}>${uiText("Обновление не помещается в правила LAN. Новые маршруты не добавлены. Проверьте источники и списки.")}</div>`;
}
function lanRouteSummary(routes){
 if(!routes?.length)return uiText("Нет активных подсетей");
 return routes.length>12?routeDetails(uiText("Активные подсети"),routes):E(routes.join(' · '));
}
function segmentTransferView(t){
 return '<details data-lan-handover hidden><summary>'+t('Переход с отдельной службы','Migrate from the standalone service')+'</summary>'+
  '<p data-lan-step class="muted small" role="status"></p>'+
  '<button type="button" class="quiet" data-lan-prepare>'+t('Выбрать источники для br0','Choose sources for br0')+'</button>'+
  '<p data-lan-review></p>'+
  '<p data-lan-file-status class="muted small"></p>'+
  '<label data-lan-trust hidden><input type="checkbox" data-lan-trusted> '+t('Проверил источники, исключения и доступ к роутеру без VPN. Доверяю установленной службе.','I checked the sources, exclusions and access without VPN. I trust the installed service.')+'</label>'+
  '<div data-lan-ssh hidden><p data-lan-instructions></p><label>'+t('Команда для SSH на роутере','Command for the router SSH session')+
  '<textarea data-lan-shell rows="5" readonly spellcheck="false"></textarea></label>'+
  '<button type="button" class="quiet" data-lan-copy>'+t('Скопировать команду','Copy command')+'</button></div>'+
  '<button type="button" data-lan-transfer hidden></button>'+
  '<div data-lan-proposal hidden><div data-lan-summary role="status"></div>'+
  '<button type="button" data-lan-commit></button> <button type="button" class="quiet" data-lan-discard>'+t('Отмена','Cancel')+'</button></div>'+
  '<button type="button" class="quiet" data-lan-recheck>'+t('Проверить состояние','Check status')+'</button>'+
  '<button type="button" class="quiet" data-lan-restore hidden>'+t('Подготовить возврат к службе','Prepare to return to the service')+'</button></details>';
}

// Manual fallback only. The API never accepts shell text.
// These commands use fixed paths and refuse to replace an existing launcher.
function segmentSSH(restore){
 const checks='(set -eu; a=/opt/etc/init.d/S99tsk-home-routes; b=/opt/etc/tsk-home-routes/launcher.before-panel; d=/opt/etc/tailscale-panel; test ! -e "$d/lan-access-pending.json"; jq -e \'.mode=="off"\' "$d/lan-access.json" >/dev/null; ';
 return checks+(restore?
  'test ! -e "$a"; test ! -L "$a"; test -f "$b"; test -x "$b"; test ! -L "$b"; mv "$b" "$a"; "$a" start)':
  'test ! -e "$b"; test ! -L "$b"; test -f "$a"; test -x "$a"; test ! -L "$a"; "$a" stop; mv "$a" "$b" || { "$a" start; exit 1; })');
}

function segmentNetwork(text){
 const parts=text.split('/'), digits=parts[0].split('.');
 if(parts.length>2||digits.length!==4||!digits.every(n=>/^(0|[1-9]\d{0,2})$/.test(n)&&+n<256))return;
 const bits=parts.length===1?32:+parts[1];
 if(!Number.isInteger(bits)||bits<0||bits>32||parts.length===2&&String(bits)!==parts[1])return;
 const addr=digits.reduce((n,x)=>n*256+Number(x),0), size=2**(32-bits);
 const start=Math.floor(addr/size)*size;
 return {addr,start,end:start+size-1,bits};
}
function segmentOverlaps(a,b){return !!(a&&b&&a.start<=b.end&&b.start<=a.end);}
function segmentValidException(value){
 const net=segmentNetwork(value);
 return net&&value.includes('/')&&net.addr===net.start&&['10.0.0.0/8','172.16.0.0/12','192.168.0.0/16'].some(raw=>{
  const within=segmentNetwork(raw);
  return within.start<=net.start&&within.end>=net.end;
 });
}

function segmentAutoView(state){
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 return '<div class="note warn" data-lan-adapter hidden></div>'+
  segmentTransferView(t)+'<section data-lan-auto hidden>'+
  check('segment_auto',t('Принимать частные подсети автоматически','Automatically accept private subnets'),
   t('Для всех клиентов выбранных сегментов, включая новые устройства. Интернет и Exit Node остаются без изменений.',
    'For all clients on the selected segments, including new devices. Internet and Exit Node settings stay unchanged.'),!!state.segment_sources?.length)+
  '<div data-lan-source-options hidden><fieldset class="lan-segments"><legend>'+t('Доверенные источники','Trusted sources')+'</legend>'+
  '<p class="muted small">'+t('Отметьте узлы, которым доверяете публиковать новые частные сети IPv4. Сети из ручного списка сохраняются отдельно.',
    'Choose nodes you trust to advertise new private IPv4 networks. Manual subnets are kept separately.')+'</p>'+
  '<div class="lan-segment-grid" data-lan-source-list></div></fieldset>'+
  '<details'+(state.segment_exclusions?.length?' open':'')+'><summary>'+t('Исключения автоприёма','Auto-accept exclusions')+'</summary>'+
  '<label>'+t('Частные IPv4-сети с маской, по одной в строке','Private IPv4 networks in CIDR notation, one per line')+
  '<textarea data-lan-exclusions rows="3" placeholder="192.168.10.0/24" spellcheck="false">'+E((state.segment_exclusions||[]).join('\n'))+'</textarea></label>'+
  '<p class="muted small">'+t('Панель пропустит всю объявленную сеть, если она пересекается с исключением. До 256 записей.','The panel skips the entire advertised subnet if it overlaps an exclusion. Up to 256 entries.')+'</p></details></div>'+
  '<p class="muted small" data-lan-source-hint role="status"></p></section>'+
  '<details data-lan-scan hidden><summary>'+t('Проверить IP или подсеть','Check an IP or subnet')+'</summary>'+
  '<div class="lan-inline"><input class="search" type="search" data-lan-find aria-label="'+t('IPv4, подсеть или узел','IPv4, subnet or node')+
   '" placeholder="192.168.10.0/24"><button type="button" class="quiet" data-lan-check>'+uiText("Обновить")+'</button></div>'+
  '<div data-lan-candidates aria-live="polite"></div></details>';
}

const refreshAfterHandover=()=>refresh(false,{});
function segmentAutoEditor(form,state,mode,refresh,getSegments){
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const toggle=form.elements.segment_auto, list=$('[data-lan-source-list]',form), hint=$('[data-lan-source-hint]',form);
 const selected=new Set(state.segment_sources||[]), scan=$('[data-lan-scan]',form), search=$('[data-lan-find]',form);
 const button=$('[data-lan-check]',form), adapter=$('[data-lan-adapter]',form), direct=$('[data-lan-autostart]',form);
 const reasons={
  busy:t('Часть правил 64–69 уже занята. Проверьте конфликты до перехода.','Some of priorities 64–69 are in use. Check for conflicts first.'),
  existing:t('В панели уже настроен доступ. Проверьте действующие правила.','Panel access is already configured. Check the current rules.'),
  exit:t('Сейчас выбран Exit Node. Проверьте путь без него перед переносом.','An Exit Node is selected. Check the path without it first.'),
  excluded:t('Совпадение с исключением автоприёма','Overlaps an auto-accept exclusion'),
  profile:t('Изменился профиль Tailscale. Отключите прежнее правило и выберите источники заново.','Tailscale profile changed. Disable the old rule and reselect the sources.'),
  bridge:t('Изменился адрес сегмента. Проверьте и сохраните настройки.','The segment address changed. Review and save the settings.'),
  unknown:t('Не удалось проверить маршруты','Cannot inspect routes'),
  capacity:t('Слишком много маршрутов','Too many routes'),
  offline:t('Роутер не подключён','Router is offline'),
  expired:t('Ключ источника истёк','Source key expired'),
  'peer-offline':t('Источник не в сети','Source offline'),
  standby:t('Нет основного маршрута от узла. Проверьте одобрение и резерв.','No primary route from this node. Check approval and standby status.'),
  'not-allowed':t('Нет в разрешённых адресах узла','Not in the allowed IPs for this node'),
  multiple:t('Несколько основных источников','Multiple primary sources'),
  manual:t('Пересечение с ручным списком','Overlaps the manual list'),
  zerotier:t('Пересечение с ZeroTier','Overlaps ZeroTier'),
  local:t('Локальная или объявляемая сеть','Local or advertised subnet'),
  policy:t('Приоритет другого правила','Higher priority routing rule'),
  other:t('Маршрут в другой таблице','Route in a different table'),
  nested:t('Вложенный маршрут Tailscale','Nested Tailscale route'),
  accept:t('Приём маршрутов на роутере выключен','Route acceptance is off on this router'),
  absent:t('Нет точного маршрута в таблице 52','No exact route in table 52'),
  proxy:t('Не подтверждено исключение из правил XKeen','Cannot confirm an exception in XKeen rules')
 };
 let report, pending=false, checkedAt=0, last='';
 const hasAdapter=()=>report?.transition==='parked'?false:data.segment_adapter===true||report?.block==='adapter';
 const choices=()=>new Map((data.tailscale.peers||[]).filter(p=>p.ID&&p.ID!==data.tailscale.self?.ID).map(p=>[String(p.ID),p]));
 const label=(peers,id)=>peers.get(id)?.HostName||peers.get(id)?.DNSName||'#'+id;
 const wizard=$('[data-lan-handover]',form), prepare=$('[data-lan-prepare]',wizard), recheck=$('[data-lan-recheck]',wizard);
 const trust=$('[data-lan-trusted]',wizard), restore=$('[data-lan-restore]',wizard), command=$('[data-lan-shell]',wizard);
 const exceptions=$('[data-lan-exclusions]',form);
 let exclusions=[],ranges=[];
 function readExclusions(){
  exclusions=[...new Set(exceptions.value.split(/\r?\n/).map(x=>x.trim()).filter(Boolean))];
  ranges=exclusions.slice(0,256).map(segmentNetwork);
 }
 readExclusions();
 const invalidExclusions=()=>exclusions.length>256||exclusions.some(x=>!segmentValidException(x));
 const excludedRoute=p=>{
  if(!ranges.length)return false;
  const route=segmentNetwork(p);
  return ranges.some(value=>segmentOverlaps(value,route));
 };
 let migrating=false, handoverKey='', proposal=null, transferring=false;
 const transfer=$('[data-lan-transfer]',wizard),confirmTransfer=$('[data-lan-commit]',wizard),proposalBox=$('[data-lan-proposal]',wizard);
 const fileStatus=$('[data-lan-file-status]',wizard);
 function drawTransfer(){
  const parked=report?.transition==='parked', ready=report?.transition==='ready', block=report?.previewBlock;
  wizard.hidden=!report?.transition||!!session.role&&session.role!=='owner';
  if(wizard.hidden)return;
  const off=state.mode==='off', clean=off&&getSegments().length===1&&getSegments()[0]==='br0'&&!form.elements.subnets.value.trim();
  const preparing=migrating&&clean&&mode.value==='all'&&toggle.checked;
  const step=$('[data-lan-step]',wizard), review=$('[data-lan-review]',wizard);
  const routes=(report.rows||[]).filter(row=>!row.reason&&selected.has(row.id)&&!excludedRoute(row.prefix)).map(row=>row.prefix);
  const proposed=new Set(routes), missing=(report.active||[]).filter(x=>!proposed.has(x));
  const verified=report.trust==='verified',unsafe=!!report.trust&&!verified;
  const reserves=report.reserves||[], incomplete=reserves.some(x=>!exclusions.includes(x));
  const key=JSON.stringify([report.transition,block,[...selected],routes,report.active,missing,exclusions,preparing,off,mode.value,report.block,report.trust,reserves]);
  if(key!==handoverKey){trust.checked=false;handoverKey=key;proposal=null;}
  prepare.hidden=unsafe||!clean||!off||!!block||(!parked&&!ready)||mode.value!=='off';
  prepare.disabled=pending;
  restore.hidden=!(parked&&state.mode==='all'&&state.segment_sources?.length&&!state.subnets?.length&&mode.value!=='off');
  recheck.disabled=pending;
  const move=ready&&!block&&preparing&&selected.size>0&&selected.size<=64&&!invalidExclusions();
  const rollback=parked&&off&&mode.value==='off';
  const allowed=(move||rollback)&&!unsafe&&!(verified&&(move&&(incomplete||missing.length)||rollback&&report.block));
  if(!trust.checked||!allowed)proposal=null;
  trust.closest('label').hidden=!allowed;
  const showCommand=!report.trust&&allowed&&trust.checked;
  $('[data-lan-ssh]',wizard).hidden=!showCommand;
  command.value=showCommand?segmentSSH(rollback):'';
  fileStatus.hidden=!report.trust;
  fileStatus.textContent=unsafe?t('Локальные файлы не прошли проверку. Сверьте права и контрольные суммы с владельцем роутера.','Local files failed verification. Check permissions and checksums with the owner.'):
   move&&missing.length?t('Для переноса сохраните все действующие сети службы.','All live service routes must be retained for the migration.'):
   preparing&&incomplete?t('Верните обязательные исключения из файла доверия.','Restore the required exclusions from the trust file.')+' '+reserves.join(', '):
   t('Файлы службы проверены. Обязательные исключения','Service files verified. Required exclusions')+' · '+reserves.length+
   (rollback?t('. Возврат запустит прежнюю программу вместе с её собственными правилами.','. Restoring will start the previous program with its own rules.'):'');
  transfer.hidden=!verified||!allowed||!trust.checked||!!proposal;
  transfer.disabled=pending||transferring;
  transfer.textContent=rollback?t('Проверить возврат','Review restoration'):t('Проверить перенос','Review migration');
  proposalBox.hidden=!proposal;
  confirmTransfer.textContent=rollback?t('Вернуть и запустить службу','Restore and start service'):t('Перейти на автоприём панели','Migrate to panel auto-acceptance');
  $('[data-lan-instructions]',wizard).textContent=rollback?
   t('Для отмены переноса выполните команду по SSH. Она вернёт сохранённый файл и запустит службу.','To cancel the migration, run this command over SSH. It restores the saved launcher and starts the service.'):
   t('Выполните по SSH и проверьте состояние. Доступ через службу прервётся. Команда останавливает её и сохраняет файл запуска вне автозагрузки.','Run over SSH, then check status. This interrupts access through the service, stops it and preserves the launcher outside startup.');
  review.textContent=preparing?
   t('К приёму после переключения · ','Eligible after switching · ')+routes.length+
   (missing.length?' · '+t('Без переноса · ','Not carried over · ')+missing.join(', '):'')+
   (routes.length?'':t('. Проверьте узел. Если он не в сети, панель повторит проверку при возвращении.','. Check the node. If offline, it will be rechecked when it returns.')):'';
  step.textContent=parked?
   (!off?t('Файл запуска сохранён. Чтобы вернуть службу, сначала отключите доступ через панель и подтвердите изменения.','Launcher preserved. To restore the service, first disable panel access and confirm the change.'):
   preparing?t('Служба выведена из автозагрузки. Проверьте выбранные сети ниже и нажмите «Проверить и сохранить». Для отмены выберите режим «Выключено».','Launcher parked. Review networks below, then choose Review and save. To cancel, select Off.'):
   t('Файл запуска сохранён. Можно продолжить перенос или вернуть службу через SSH.','Launcher preserved. You can continue the migration or restore the service via SSH.')):
   (reasons[block]||(!ready?t('Нужна ручная проверка внешней службы и резервной копии.','Inspect the external service and backup manually.'):
   !clean?t('Сначала проверьте черновик. Для перехода нужны выключенные правила панели, только br0 и пустой ручной список.','Check your draft. Migration requires panel access off, only br0 and an empty manual list.'):
   verified?t('Выберите доверенные узлы. Панель добавит исключения из файла доверия. Новые частные сети выбранных узлов также будут доступны всем клиентам br0.','Choose trusted nodes. The panel adds reserved networks from the trust file. New private subnets from these nodes will also be available to all br0 clients.'):
   t('Выберите доверенные узлы. Внесите исключения вручную, включая сети, зарезервированные во внешней программе. Учитываются будущие сети этих узлов. Проверьте список перед остановкой службы.','Choose trusted nodes. Enter exclusions manually, including networks reserved by the external program. Future subnets from these nodes will be included. Review the list before stopping the service.')));
  if(parked&&off&&!preparing&&verified)step.textContent=t('Файл запуска сохранён. Можно продолжить перенос или вернуть службу после проверки.','Launcher preserved. Continue migration or review restoring the service.');
 }
 prepare.onclick=()=>{
  if(report.trust==='verified'&&report.reserves?.length){
   exceptions.value=[...new Set([...exclusions,...report.reserves])].join('\n');readExclusions();
   exceptions.closest('details').open=true;
  }
  migrating=true;mode.value='all';toggle.checked=true;scan.open=true;refresh();load();
 };
 transfer.onclick=async()=>{
  if(transferring||pending||transfer.hidden)return;
  const rollback=report.transition==='parked', key=handoverKey;
  transferring=true;transfer.disabled=true;
  try{
   const plan=await api('/api/lan-handover',{action:'preview',direction:rollback?'restore':'migrate',
    ...rollback?{}:{sources:[...selected],exclusions}});
   if(key!==handoverKey||!form.isConnected||!trust.checked||!plan.ticket)return;
   const peers=choices();
   proposal=plan;
   const summary=(rollback?
    t('Панель вернёт исходный файл в автозагрузку и запустит службу.','The panel will restore the original launcher and start the service.'):
    t('Служба остановится. Доступ временно прервётся. Все клиенты br0 получат доступ к частным сетям выбранных узлов, включая будущие.','Service stops and access will be interrupted. All br0 clients will have access to current and future private subnets from the selected nodes.')+
    '\n'+[...selected].map(id=>label(peers,id)+' · '+id+' → '+(Array.isArray(plan.routes?.[id])?plan.routes[id].join(', '):t('нет активных маршрутов','no active routes'))).join('\n')+
    '\n'+t('Исключения','Exclusions')+' · '+(exclusions.join(', ')||'—'))+
    '\n'+t('Подтвердите в течение минуты.','Confirm within one minute.');
   $('[data-lan-summary]',wizard).replaceChildren(...summary.split('\n').map(line=>{const el=document.createElement('p');el.textContent=line;return el;}));
  }catch(e){toast(e.message,true);}
  finally{transferring=false;if(form.isConnected)drawTransfer();}
 };
 $('[data-lan-discard]',wizard).onclick=()=>{trust.checked=false;drawTransfer();};
 confirmTransfer.onclick=async()=>{
  if(transferring||!proposal||!trust.checked)return;
  transferring=true;form.inert=true;
  try{
   await api('/api/lan-handover',{action:'apply',ticket:proposal.ticket,confirm:true},AbortSignal.timeout(120000));
   toast(t('Переход завершён. Проверьте доступ с клиента LAN.','Transition complete. Check access from a LAN client.'));
   if(form.isConnected){lanDraft=null;await refreshAfterHandover();}
  }catch(e){toast(e.message,true);}
  finally{
   transferring=false;form.inert=false;
   if(form.isConnected){trust.checked=false;drawTransfer();load();}
  }
 };
 restore.onclick=()=>{mode.value='off';toggle.checked=false;refresh();$('[type="submit"]',form).focus();};
 trust.onchange=drawTransfer;
 recheck.onclick=load;
 exceptions.oninput=()=>{readExclusions();refresh();};
 $('[data-lan-copy]',wizard).onclick=async()=>{
  if(!command.value)return;
  command.select();
  try{
   if(window.isSecureContext&&navigator.clipboard?.writeText)await navigator.clipboard.writeText(command.value);
   else if(!document.execCommand('copy'))throw Error();
   toast(uiText('Команда скопирована'));
  }catch{toast(uiText('Скопируйте команду вручную.'),true);}
 };
 function status(){
  const peers=choices(), term=search.value.toLowerCase().trim(), rows=$('[data-lan-candidates]',form);
  if(!report||report.block&&report.block!=='adapter'){rows.textContent=report?reasons[report.block]||'':t('Проверяем…','Checking…');return;}
  if(report.block==='adapter'&&!report.rows){rows.textContent=reasons[report.previewBlock]||adapter.textContent;return;}
  const target=segmentNetwork(term);
  if(!target&&/^[\d.]+(?:\/\d*)?$/.test(term)&&term.split('.').length>=4){
   rows.textContent=t('Проверьте IPv4-адрес и маску сети.','Check the IPv4 address and prefix length.');return;
  }
  const matches=(report.rows||[]).filter(r=>target?segmentOverlaps(target,segmentNetwork(r.prefix)):(r.prefix+' '+label(peers,r.id)).toLowerCase().includes(term));
  if(!matches.length&&target&&state.subnets?.some(p=>segmentOverlaps(target,segmentNetwork(p)))){
   rows.textContent=t('Есть в ручном списке. Проверьте выбранный сегмент и права клиента.','Found in the manual list. Check the segment and client permissions.');return;
  }
  if(!matches.length){
   rows.textContent=t('Подсеть не найдена. Проверьте публикацию на источнике, одобрение на сервере и права доступа.','Subnet not found. Check the source advertisement, server approval and access rules.');
   return;
  }
  rows.innerHTML=matches.slice(0,100).map(row=>{
   const live=state.segment_sources?.includes(row.id)&&data.lan_access?.peer_routes?.[row.id]?.includes(row.prefix);
   const detail=report.active?.includes(row.prefix)&&!row.reason?t('В правилах отдельной службы','In standalone service rules'):
    reasons[row.reason]||(toggle.checked&&excludedRoute(row.prefix)?reasons.excluded:live?t('В правилах панели','In panel rules'):
    state.mode==='selected'&&mode.value==='selected'?t('Зависит от разрешений клиента','Depends on client permissions'):
    !toggle.checked||!selected.has(row.id)?t('Источник не выбран','Source not selected'):t('Доступна для приёма','Eligible'));
   return '<div class="route-line"><div><strong>'+E(row.prefix)+'</strong><small>'+E(label(peers,row.id))+'</small></div><span>'+E(detail)+'</span></div>';
  }).join('')+(matches.length>100?'<p>'+t('Показаны первые 100. Уточните поиск.','Showing the first 100. Refine your search.')+'</p>':'');
 }
 function draw(){
  const all=mode.value==='all', mounted=hasAdapter();
  adapter.hidden=!mounted;
  if(mounted){
   const active=report?.active||(report?.transition==='ready'?[]:null);
   adapter.textContent=t('Установлен отдельный адаптер S99tsk-home-routes. ','The standalone S99tsk-home-routes adapter is installed. ')+
    (active?.length?t('В таблице 52 с правилами 64/65 · ','In table 52 with rules 64/65 · ')+active.join(', '):
     active?t('Подтверждённых пар правил нет.','No confirmed rule pairs.'):t('Статус правил пока неизвестен.','Rule status is unknown.'))+
    t(' Автоприём панели недоступен. При включении доступа через панель адаптер снимет свои правила.',
     ' Panel auto-acceptance is unavailable. The adapter will withdraw its rules if panel access is enabled.');
  }
  direct.hidden=mounted;
  $('[data-lan-auto]',form).hidden=!all;
  toggle.disabled=mounted&&(!toggle.checked||migrating);
  $('[data-lan-source-options]',form).hidden=!toggle.checked;
  scan.hidden=false;
  drawTransfer();
  if(all&&toggle.checked){
   const peers=choices();
   const ids=[...new Set([...selected,...peers.keys()])].sort((a,b)=>label(peers,a).localeCompare(label(peers,b),panelLocale));
   const counts=new Map();
   for(const row of report?.rows||[]){
    if(!row.reason&&!excludedRoute(row.prefix))counts.set(row.id,(counts.get(row.id)||0)+1);
   }
   const html=ids.map(id=>{
    const node=peers.get(id), address=node?.TailscaleIPs?.[0]||'#'+id;
    const count=counts.get(id)||0;
    return '<label class="lan-route-option"><input type="checkbox" value="'+E(id)+'" '+(selected.has(id)?'checked':'')+
     '><span class="lan-route-name"><strong>'+E(label(peers,id))+'</strong><small>'+E(address)+' · '+
     (!node?.Online?uiText("Не в сети"):report&&(!report.block||report.transition==='ready')?t('Доступно сетей · ','Eligible networks · ')+count:uiText("В сети"))+'</small></span></label>';
   }).join('');
   if(html!==last){
    const focus=list.contains(document.activeElement)?document.activeElement.value:null;
    list.innerHTML=html;last=html;
    for(const box of $$('input',list)){
     box.onchange=()=>{if(box.checked)selected.add(box.value);else selected.delete(box.value);refresh();};
     if(box.value===focus)box.focus({preventScroll:true});
    }
   }
  }
  hint.textContent=!toggle.checked?(state.segment_sources?.length&&!form.elements.subnets.value.trim()?
   t('После применения доступ для сегментов будет выключен.','Applying will disable access for these segments.'):''):
   reasons[report?.block]||(invalidExclusions()?t('Проверьте до 256 частных IPv4-сетей с маской.','Check up to 256 private IPv4 networks in CIDR notation.'):!selected.size?t('Выберите хотя бы один источник.','Choose at least one source.'):
   t('Выбрано источников · ','Selected sources · ')+selected.size+' / 64');
  if(all&&toggle.checked&&(!selected.size||selected.size>64||invalidExclusions()||mounted||!!report?.block))$('[type="submit"]',form).disabled=true;
  if(scan.open)status();
 }
 async function load(){
  if(pending||transferring||!form.isConnected)return;
  pending=true;button.disabled=true;
  try{report=await api('/api/lan-auto');}
  catch{report={block:'unknown'};}
  finally{pending=false;checkedAt=Date.now();button.disabled=false;}
  if(form.isConnected){if(mode.value==='all')refresh();else draw();}
 }
 direct.onclick=()=>{mode.value='all';toggle.checked=true;refresh();load();toggle.focus();};
 toggle.onchange=()=>{refresh();if(toggle.checked)load();};
 button.onclick=load;
 search.oninput=status;
 search.onkeydown=e=>{if(e.key==='Enter'){e.preventDefault();status();load();}};
 scan.ontoggle=()=>{if(scan.open){status();load();}};
 if(hasAdapter()||data.segment_parked||toggle.checked)load();
 return {
  draw,
  refresh(){if(hasAdapter()||report?.transition||mode.value==='all'&&toggle.checked||scan.open){draw();if(Date.now()-checkedAt>19000)load();}},
  apply(params){
   if(mode.value==='all'&&toggle.checked){
    params.segment_sources=[...selected].sort();
    if(exclusions.length||state.segment_exclusions)params.segment_exclusions=exclusions;
   }
   else if(state.segment_sources?.length){
    params.segment_sources=[];
    if(mode.value==='all'&&!params.subnets.length)params.mode='off';
   }
  }
 };
}

function lanAccessView(){
 const c=data.lan_access||{mode:'off',bridge:'br0',subnets:[]};
 const modes={off:uiText("Выключено"),selected:uiText("По устройствам"),all:uiText("Все устройства выбранных сегментов")};
 return intro(uiText("Доступ устройств"),uiText("Выберите локальные сегменты и настройте доступ к удалённым подсетям."))+
  lanCapacityNotice()+'<section class="surface lan-access"><form id="lan-access-form">'+
  `<fieldset class="lan-segments" data-lan-scope><legend>${uiText("Сегменты Keenetic")}</legend>`+
  '<div class="lan-segment-grid" data-lan-segments></div><p class="muted small" data-lan-segment-status role="status"></p></fieldset>'+
  '<div class="lan-device-area" data-lan-selected><div class="lan-device-list">'+
  `<h2>${uiText("Кому дать доступ?")}</h2><div data-lan-devices></div>`+
  `<button type="button" class="lan-add-button" data-lan-open>${uiText("+ Добавить из Keenetic")}</button></div>`+
  '<div class="lan-device-editor" data-lan-editor></div></div>'+
  `<div class="note lan-state" data-lan-all><strong>${uiText("Доступ для всех устройств выбранных сегментов")}</strong>`+
  `<p>${uiText("Чтобы выбирать сети отдельно для каждого устройства, переключите режим.")}</p>`+
  `<button type="button" data-lan-enable>${uiText("Выбрать устройства")}</button></div>`+
  `<div class="note lan-state" data-lan-off><strong>${uiText("Правила доступа выключены")}</strong>`+
  `<button type="button" data-lan-enable>${uiText("Настроить доступ")}</button>`+
  `<button type="button" class="quiet" data-lan-autostart>${uiText("Автоприём для сегментов")}</button></div>`+
  segmentAutoView(c)+
  `<details class="lan-advanced"><summary>${uiText("Дополнительные настройки")}</summary>`+
  `<div class="lan-advanced-grid"><label class="lan-mode">${uiText("Режим доступа")}<select name="mode">`+
  Object.entries(modes).map(([value,label])=>'<option value="'+value+'" '+(c.mode===value?'selected':'')+'>'+label+'</option>').join('')+
  '</select></label></div>'+
  `<label>${uiText("Список удалённых подсетей")} <span data-lan-count></span><textarea name="subnets" spellcheck="false" placeholder="192.168.10.0/24">`+
  E((c.subnets||[]).join('\n'))+'</textarea></label>'+
  `<div class="lan-inline"><p class="muted small">${uiText("По одному IPv4-адресу или подсети в строке. Адрес без маски означает одно устройство (/32). Удаление из списка снимает ограничение для этой подсети.")} ${uiText("Вместимость зависит от числа устройств и объёма правил.")}</p>`+
  `<button type="button" class="quiet" data-lan-import>${uiText("Добавить сети из Tailscale")}</button></div></details>`+
  `<div class="form-actions lan-footer"><button type="submit" class="primary">${uiText("Проверить и сохранить")}</button></div>`+
  '<dialog class="lan-picker" aria-labelledby="lan-picker-title"><div class="dialog-head">'+
  `<h2 id="lan-picker-title">${uiText("Устройства Keenetic")}</h2><button type="button" class="icon-button" data-lan-close aria-label="${uiText("Закрыть")}">×</button></div>`+
  `<label class="lan-picker-search">${uiText("Поиск по имени или адресу")}<input type="search" name="device_search" placeholder="${uiText("Например, ноутбук")}" autocomplete="off"></label>`+
  '<p class="muted small lan-picker-status" data-lan-picker-status role="status"></p>'+
  '<div class="lan-picker-list" data-lan-picker-list></div>'+
  `<details><summary>${uiText("Ввести IP и MAC вручную")}</summary><label>${uiText("IPv4 устройства")}<input name="manual_ip" placeholder="192.168.1.20" autocomplete="off"></label>`+
  `<label>${uiText("MAC устройства")}<input name="manual_mac" placeholder="00:11:22:33:44:55" autocomplete="off"></label>`+
  `<button type="button" data-lan-manual>${uiText("Добавить вручную")}</button></details></dialog></form></section>`;
}

// The same restriction follows fixed and automatic destinations for this device.
// Keep partially edited values outside the DOM when changing device or source.
const lanDayNames=[uiText("Пн"),uiText("Вт"),uiText("Ср"),uiText("Чт"),uiText("Пт"),uiText("Сб"),uiText("Вс")];
const lanProtocols={all:uiText("Все протоколы"),tcp:'TCP',udp:'UDP',tcpudp:'TCP + UDP',icmp:'ICMP'};
function lanOffset(minutes){
 const two=n=>String(n).padStart(2,'0'), absolute=Math.abs(minutes);
 return (minutes<0?'-':'+')+two(Math.floor(absolute/60))+':'+two(absolute%60);
}
function lanLimitError(limit){
 if(limit.ports){
  const ports=limit.ports.split(',');
  if(ports.length>8||ports.some(part=>{
   if(!/^\d{1,5}(?:-\d{1,5})?$/.test(part))return true;
   const [start,end=start]=part.split('-').map(Number);
   return start<1||start>end||end>65535;
  }))return ['ports',uiText("Укажите до 8 портов или диапазонов от 1 до 65535")];
 }
 const s=limit.schedule;
 if(s&&!s.days)return ['day',uiText("Выберите хотя бы один день недели")];
 if(s&&(!s.start||!s.end||s.start===s.end))
  return [s.start?'end':'start',uiText("Укажите разное время начала и окончания в формате ЧЧ:ММ")];
}
function lanLimitSummary(limit){
 if(!limit)return uiText("Без ограничений");
 const s=limit.schedule;
 const parts=[lanProtocols[limit.protocol]];
 if(limit.ports)parts.push(limit.ports);
 if(s){
  const days=s.days==='1234567'?uiText("Ежедневно"):[...s.days].map(day=>lanDayNames[Number(day)-1]).join(' ');
  parts.push(days+' '+s.start+'–'+s.end+' UTC'+s.offset);
 }
 return parts.join(' · ');
}
function lanLimitView(limit,open){
 const protocol=limit?.protocol||'all';
 const localOffset=lanOffset(Math.max(-720,Math.min(840,Math.round(-new Date().getTimezoneOffset()/15)*15)));
 const s=limit?.schedule||{days:'1234567',start:'09:00',end:'18:00',offset:localOffset};
 const offsets=Array.from({length:105},(_,i)=>lanOffset(-720+i*15));
 return `<details class="lan-limits" ${open?'open':''}>
  <summary>${uiText("Протокол, порты и расписание")}<span data-limit-summary>${E(lanLimitSummary(limit))}</span></summary>
  <div class="lan-limit-fields">
   <label>${uiText("Протокол")}<select data-limit-protocol>${Object.entries(lanProtocols).map(([v,text])=>`<option value="${v}" ${v===protocol?'selected':''}>${E(text)}</option>`).join('')}</select></label>
   <label>${uiText("Порты назначения")}<input type="text" data-limit-ports value="${E(limit?.ports)}" placeholder="${uiText("Все порты")}" autocomplete="off" spellcheck="false">
    <span>${uiText("До 8 портов или диапазонов, например 80,443,8000-8100. Оставьте пустым для всех портов.")}</span></label>
  </div>
  <label class="lan-combine"><input type="checkbox" data-limit-scheduled ${limit?.schedule?'checked':''}>${uiText("Доступ по расписанию")}</label>
  <div data-limit-schedule>
   <div role="group" aria-label="${uiText("Дни недели")}" class="lan-limit-days">
    ${lanDayNames.map((day,i)=>`<button type="button" data-limit-day="${i+1}" aria-pressed="${s.days.includes(String(i+1))}">${day}</button>`).join('')}
   </div>
   <div class="lan-limit-fields">
    <label>${uiText("Начало")}<input type="time" data-limit-start value="${E(s.start)}"></label>
    <label>${uiText("Окончание")}<input type="time" data-limit-end value="${E(s.end)}"></label>
    <label>${uiText("Смещение UTC")}<select data-limit-offset>${offsets.map(v=>`<option value="${v}" ${v===s.offset?'selected':''}>UTC${v}</option>`).join('')}</select></label>
   </div>
   <p class="muted" data-limit-overnight>${uiText("День недели задаёт начало доступа. Окончание придётся на следующий день.")}</p>
   <p class="muted">${uiText("Смещение UTC фиксированное. Для расписания на роутере нужен модуль xt_time.")}</p>
  </div>
  <p class="lan-limit-error" role="alert" id="lan-limit-error"></p>
  <p class="muted">${uiText("После подтверждения правило действует для всех разрешённых этому устройству подсетей, включая новые. Только IPv4 через Tailscale.")}</p>
  <button type="button" class="quiet" data-limit-reset>${uiText("Снять ограничения")}</button>
 </details>`;
}
function bindLanAccess(){
 lanDraft=null;
 const form=$('#lan-access-form');
 if(!form)return;
 const state=data.lan_access||{mode:'off',bridge:'br0',devices:[],subnets:[]};
 const revision=data.lan_access_revision;
 const {mode,subnets,manual_ip:manualIp,manual_mac:manualMac,device_search:search}=form.elements;
 const autoSegments=segmentAutoEditor(form,state,mode,render,()=>[...bridges]);
 const devices=$('[data-lan-devices]',form), editor=$('[data-lan-editor]',form);
 const picker=$('.lan-picker',form), pickerList=$('[data-lan-picker-list]',picker), pickerStatus=$('[data-lan-picker-status]',picker);
 const openPicker=$('[data-lan-open]',form);
 const grants=new Map((state.devices||[]).map(device=>[device,new Set(state.grants?.[device]??state.subnets)]));
 const peerGrants=new Map((state.devices||[]).map(device=>[device,new Set(state.peer_grants?.[device]||[])]));
 const v6=lanV6Editor(state);
 const externalSupported=data.route_sources===true;
 const groups=data.route_groups===true?state.public_groups||[]:[];
 const groupFor=row=>groups.length&&deviceModes.get(row)!=='deny'?publicationPanel.groupAssignments([row],groups).get(row):undefined;
 // Missing = follow the existing access mode, empty = no automatic public routes.
 const externalSources=new Map(Object.entries(externalSupported?state.public_sources||{}:{}));
 const deviceModes=new Map((state.devices||[]).map(device=>[device,state.device_modes?.[device]||
  (peerGrants.get(device).size?(grants.get(device).size?'mixed':'peers'):'manual')]));
 const modeLabels={all:uiText("Все подсети Tailscale"),peers:uiText("Выбранные устройства Tailscale"),
  manual:uiText("Подсети вручную"),deny:uiText("Запретить доступ")};
 // Match the editor's key order for stable snapshots even when the API sorts keys.
 const expandedLimits=new Set(),limits=new Map();
 for(const [device,{protocol,ports,schedule}] of Object.entries(state.limits||{})){
  const limit={protocol,ports};
  if(schedule){
   const {days,start,end,offset}=schedule;
   limit.schedule={days,start,end,offset};
  }
  limits.set(device,limit);
 }
 const hasPeers=device=>['peers','mixed'].includes(deviceModes.get(device));
 const hasManual=device=>['manual','mixed'].includes(deviceModes.get(device));
 const bridges=new Set(state.bridges||[state.bridge]);
 const deviceBridges=new Map((state.devices||[]).map(device=>[device,state.device_bridges?.[device]||state.bridge]));
 const segmentList=$('[data-lan-segments]',form), segmentStatus=$('[data-lan-segment-status]',form);
 const segments=new Map();
 let segmentLoadFailed=false;
 const nearby=new Map();
 const sources=new Map();
 const peers=new Map();
 for(const peer of data.tailscale.peers){
  if(peer.ID)peers.set(String(peer.ID),peer);
  for(const route of peer.PrimaryRoutes||[]){if(peer.HostName)sources.set(route,peer.HostName);}
 }
 let deviceQuery=null, deviceRequest=null, loading=false, loadFailed=false;
 let active=grants.keys().next().value;
 const routes=()=>[...new Set(subnets.value.split(/\r?\n/).map(value=>value.trim()).filter(Boolean))];
 const name=device=>nearby.get(device)?.name||device.split(' ')[0];
 const segmentName=id=>segments.get(id)?.name||id;
 const visibleDevices=()=>[...grants.keys()].filter(device=>bridges.has(deviceBridges.get(device)));
 const peerName=id=>{
  const p=peers.get(id);
  return p?[p.HostName,address(p)].filter(Boolean).join(' · '):uiText("Узел недоступен")+' · '+id;
 };

 function removeDevice(){
  const last=grants.size===1&&state.mode!=='off';
  if(last&&!window.confirm(uiText("Удалить последнее правило? После применения панель снимет ограничения доступа для всех устройств. Другие правила роутера останутся в силе.")))return;
  grants.delete(active);
  peerGrants.delete(active);
  v6.remove(active);
  externalSources.delete(active);
  deviceModes.delete(active);
  limits.delete(active);
  expandedLimits.delete(active);
  deviceBridges.delete(active);
  active=visibleDevices()[0];
  if(last)mode.value='off';
  render();
  (last?$('[type="submit"]',form):$('[aria-pressed="true"]',devices)||openPicker).focus();
 }

 function peerDetails(id){
  const saved=state.peer_grants?.[active]?.includes(id);
  const routes=saved?(data.lan_access?.peer_routes?.[id]||[]):[];
  const detail=!saved?uiText("Подсети будут проверены перед применением."):lanRouteSummary(routes);
  return `<strong>${E(peerName(id))}</strong> <span class="muted small">${goodBadge(peers.get(id)?.Online)}</span><div class="lan-peer-routes">${detail}</div>`;
 }

 function peerOptions(){
  return [...peers].filter(([id])=>!peerGrants.get(active).has(id)).map(([id,p])=>
   `<option value="${E(id)}">${E(peerName(id))}${p.Online?'':' · '+uiText("Не в сети")}</option>`).join('');
 }

 function externalField(){
  const group=groupFor(active);
  if(group){
   const sources=group.sources.map(id=>E(peerName(id))).join(', ')||uiText("Не принимать");
   return `<section class="lan-mode-info"><strong>${uiText("Группа приёма")} · ${E(group.name)}</strong>
    <p>${sources}${group.dns?' · DNS 42588':''}</p>
    <a href="#publish" data-receive-group>${uiText("Приём маршрутов")}</a>
    <p class="muted small">${uiText("Пока действует группа, индивидуальные настройки приёма сохраняются в резерве.")}</p></section>`;
  }
  const follow=!externalSources.has(active);
  return publicRoutes.sourceControls(active,follow&&(hasPeers(active)||deviceModes.get(active)==='all'),follow,externalSources.get(active)||[],peers,peerName);
 }
 function peerRows(){
  const selected=peerGrants.get(active);
  const rows=[...selected].map(id=>
   `<div class="lan-peer"><div data-lan-peer-info="${E(id)}">${peerDetails(id)}</div>`+
   `<button type="button" class="quiet" data-lan-peer-remove="${E(id)}" aria-label="${E(uiText("Убрать источник")+' '+peerName(id))}">${uiText("Убрать")}</button></div>`).join('');
  const choices=peerOptions();
  return `<section class="lan-peer-section"><h3>${uiText("Подсети от устройств Tailscale")}</h3>`+
   `<p class="muted small">${(externalSources.has(active)||groupFor(active))?uiText("Ниже показаны все подсети источников до фильтрации внешних адресов. Доступ уточняется при проверке изменений."):uiText("Клиент получит доступ к текущим и новым IPv4-подсетям выбранных устройств. Выход в интернет останется прежним.")}</p>`+
   `<div data-lan-peer-rows>${rows}</div>`+
   `<div class="lan-peer-picker" ${choices?'':'hidden'}><select data-lan-peer aria-label="${uiText("Источник подсетей")}"><option value="">${uiText("Выберите устройство Tailscale")}</option>${choices}</select>`+
   `<button type="button" data-lan-peer-add disabled>${uiText("Добавить")}</button></div>`+
   `<p class="muted small" data-lan-peer-empty ${choices||rows?'hidden':''}>${uiText("Нет доступных устройств Tailscale")}</p></section>`;
 }

 function bindPeers(){
  const select=$('[data-lan-peer]',editor), add=$('[data-lan-peer-add]',editor);
  const focusPeer=()=>($('.lan-peer-picker:not([hidden]) select',editor)||$('[data-lan-peer-remove]',editor)||$('[data-lan-remove]',editor)).focus();
  select.onchange=()=>{add.disabled=!select.value;};
  add.onclick=()=>{
   if(!peers.has(select.value))return;
   peerGrants.get(active).add(select.value);
   render();
   focusPeer();
  };
  $$('[data-lan-peer-remove]',editor).forEach(button=>button.onclick=()=>{
   if(peerGrants.get(active).size===1&&!routes().length&&grants.size===1&&state.mode==='selected'&&!externalSources.has(active)&&!groupFor(active)){
    removeDevice();
    return;
   }
   peerGrants.get(active).delete(button.dataset.lanPeerRemove);
   if(!peerGrants.get(active).size&&(deviceModes.get(active)==='mixed'||externalSources.has(active)||groupFor(active)))deviceModes.set(active,'manual');
   render();
   focusPeer();
  });
 }

 function renderSegments(){
  const ids=[...new Set([...segments.keys(),...bridges])].sort();
  segmentList.innerHTML=ids.map(id=>'<label class="lan-route-option"><input type="checkbox" value="'+E(id)+'" '+
   (bridges.has(id)?'checked':'')+'><span class="lan-route-name"><strong>'+E(segmentName(id))+'</strong><small>'+
   E([id,...(segments.get(id)?.networks||[])].join(' · '))+'</small></span></label>').join('');
  $$('input',segmentList).forEach(box=>box.onchange=()=>{
   if(box.checked)bridges.add(box.value);else bridges.delete(box.value);
   if(!visibleDevices().includes(active))active=visibleDevices()[0];
   render();
   if(mode.value==='selected')loadDevices();
  });
 }

 async function loadSegments(){
  try{
   const found=await api('/api/lan-segments');
   if(!form.isConnected)return;
   for(const segment of found)segments.set(segment.id,segment);
  }catch(e){segmentLoadFailed=true;}
  if(form.isConnected){
   const focused=segmentList.contains(document.activeElement)?document.activeElement.value:null;
   renderSegments();
   if(focused)$$('input',segmentList).find(box=>box.value===focused)?.focus();
   updateInventory();
   if(segmentLoadFailed)segmentStatus.textContent=uiText("Не удалось загрузить список сегментов. Обновите страницу.");
  }
 }

 function automaticDetail(){
  if(state.device_modes?.[active]!=='all')return uiText("Подсети будут проверены перед применением.");
  const live=data.lan_access?.peer_routes?.['*']||[];
  return lanRouteSummary(live);
 }

 function bindLimits(device){
  const box=$('.lan-limits',editor);
  const field=id=>$('[data-limit-'+id+']',box);
  const protocol=field('protocol'),ports=field('ports'),scheduled=field('scheduled');
  const days=$$('[data-limit-day]',box);
  box.ontoggle=()=>{
   if(!box.isConnected)return;
   if(box.open)expandedLimits.add(device);else expandedLimits.delete(device);
  };
  function update(){
   const supportsPorts=['tcp','udp','tcpudp'].includes(protocol.value);
   ports.parentElement.hidden=!supportsPorts;
   field('schedule').hidden=!scheduled.checked;
   field('start').disabled=field('end').disabled=!scheduled.checked;
   const limit={protocol:protocol.value,ports:supportsPorts?ports.value.trim().replace(/\s*([,-])\s*/g,'$1'):''};
   if(scheduled.checked){
    const checked=days.filter(button=>button.getAttribute('aria-pressed')==='true');
    const start=field('start').value,end=field('end').value;
    limit.schedule={days:checked.map(button=>button.dataset.limitDay).join(''),start,end,offset:field('offset').value};
    field('overnight').hidden=!end||end>=start;
   }
   const had=limits.has(device);
   if(limit.protocol==='all'&&!limit.schedule)limits.delete(device);else limits.set(device,limit);
   if(had!==limits.has(device))renderDevices();
   field('summary').textContent=lanLimitSummary(limits.get(device));
   field('reset').hidden=!limits.has(device);
   const error=lanLimitError(limit);
   const alert=$('#lan-limit-error',box);
   alert.textContent=error?.[1]||'';
   for(const node of $$('[aria-invalid]',box)){
    node.removeAttribute('aria-invalid');
    node.removeAttribute('aria-describedby');
   }
   if(error){
    const node=field(error[0]);
    node.setAttribute('aria-invalid','true');
    node.setAttribute('aria-describedby',alert.id);
   }
  }
  for(const button of days)button.onclick=()=>{
   button.setAttribute('aria-pressed',String(button.getAttribute('aria-pressed')!=='true'));
   update();
  };
  field('reset').onclick=()=>{
   limits.delete(device);
   expandedLimits.add(device);
   render();
   $('.lan-limits summary',editor).focus();
  };
  box.oninput=update;
  box.onchange=update;
  update();
 }

 function renderEditor(){
  if(!active){
   editor.innerHTML=`<div class="lan-empty"><h2>${uiText("Куда разрешить доступ?")}</h2><p class="muted">${uiText("Сначала добавьте устройство из Keenetic.")}</p></div>`;
   return;
  }
  const available=routes(), current=grants.get(active), access=deviceModes.get(active);
  const selectedMode=access==='mixed'?'peers':access;
  editor.innerHTML=`<div class="lan-editor-head"><div><h2>${uiText("Куда разрешить доступ?")}</h2><p class="muted small">${uiText("Устройство")} <strong data-lan-editor-name>`+E(name(active))+'</strong></p></div>'+
   `<button type="button" class="quiet" data-lan-remove>${uiText("Удалить правило")}</button></div>`+
   `<label class="lan-access-mode">${uiText("Доступ этого устройства")}<select data-lan-mode>`+
   Object.entries(modeLabels).map(([value,label])=>`<option value="${value}" ${selectedMode===value?'selected':''}>${E(label)}</option>`).join('')+
   '</select></label>'+
   (access!=='deny'&&externalSupported?externalField():'')+
   (access==='deny'?'':lanLimitView(limits.get(active),expandedLimits.has(active)))+
   (access==='all'?`<section class="lan-mode-info"><p>${(externalSources.has(active)||groupFor(active))?uiText("Ниже показаны все подсети источников до фильтрации внешних адресов. Доступ уточняется при проверке изменений."):uiText("Все подходящие IPv4-подсети этой сети Tailscale, включая новые. Локальные сети и маршрут выхода в интернет исключены.")}</p>`+
    `<div class="muted small" data-lan-automatic>${automaticDetail()}</div></section>`:'')+
   (access==='deny'?`<p class="lan-mode-info">${uiText("Роутер заблокирует IPv4-трафик этого устройства через Tailscale, включая Exit Node. Обычный выход через WAN сохранится.")}</p>`:'')+
   (hasPeers(active)?peerRows()+
    `<label class="lan-combine"><input type="checkbox" data-lan-combine ${access==='mixed'?'checked':''}>${uiText("Дополнительно разрешить подсети вручную")}</label>`:'')+
   (hasManual(active)?
   `<div class="lan-inline lan-fixed-head"><h3>${uiText("Подсети вручную")} <small class="muted" data-lan-chosen role="status"></small></h3><div class="actions" ${available.length?'':'hidden'}>`+
   `<button type="button" data-lan-select>${uiText("Разрешить все")}</button><button type="button" data-lan-clear>${uiText("Снять все отметки")}</button></div></div>`+
   (available.length?'<div data-lan-routes></div>':`<button type="button" class="quiet" data-lan-setup-fixed>${uiText("Добавить подсети вручную")}</button>`):'');
  $('[data-lan-remove]',editor).onclick=removeDevice;
  if(access!=='deny')v6.mount(editor,active);
  const choose=$('[data-lan-mode]',editor);
  choose.onchange=()=>{
   deviceModes.set(active,choose.value);
   if(choose.value==='deny'){
    limits.delete(active);
    expandedLimits.delete(active);
   }
   render();
   $('[data-lan-mode]',editor).focus();
  };
  const groupLink=$('[data-receive-group]',editor);
  if(groupLink)groupLink.onclick=e=>{
   if(e.metaKey||e.ctrlKey||e.shiftKey||e.altKey)return;
   e.preventDefault();
   settingsSearch.choose({page:'publish',selector:'#route-receive'});
  };
  if(access!=='deny')bindLimits(active);
  if(access!=='deny'&&externalSupported&&!groupFor(active))publicRoutes.bindSourceControls(editor,active,externalSources,()=>{
   if(externalSources.has(active)&&hasPeers(active)&&!peerGrants.get(active).size)deviceModes.set(active,'manual');
   render();
  },peers);
  if(hasPeers(active)){
   bindPeers();
   const combine=$('[data-lan-combine]',editor);
   combine.onchange=()=>{
    deviceModes.set(active,combine.checked?'mixed':'peers');
    render();
    $('[data-lan-combine]',editor).focus();
   };
  }
  if(!hasManual(active))return;
  const setup=$('[data-lan-setup-fixed]',editor);
  if(setup)setup.onclick=()=>{$('.lan-advanced',form).open=true;subnets.focus();};
  const counter=$('[data-lan-chosen]',editor);
  function updateCount(){
   counter.textContent=available.length?available.filter(route=>current.has(route)).length+` ${uiText("из")} `+available.length:'';
  }
  updateCount();
  if(!available.length)return;
  const select=$('[data-lan-select]',editor),clear=$('[data-lan-clear]',editor);
  publicationPanel.routePages($('[data-lan-routes]',editor),available,(results,rows,matches)=>{
   const filtered=matches!==available;
   select.disabled=clear.disabled=!matches.length;
   select.textContent=filtered?uiText("Разрешить найденные")+' · '+matches.length:uiText("Разрешить все");
   clear.textContent=filtered?uiText("Снять отметки с найденных"):uiText("Снять все отметки");
   results.innerHTML=rows.length?'<div class="lan-route-grid">'+rows.map(route=>'<label class="lan-route-option"><input type="checkbox" data-lan-fixed value="'+E(route)+'" '+
    (current.has(route)?'checked':'')+'><span class="lan-route-name">'+
    (sources.has(route)?'<strong>'+E(sources.get(route))+'</strong>':'')+'<code>'+E(route)+'</code></span></label>').join('')+'</div>':
    `<p class="muted">${uiText("Совпадений нет. Попробуйте другое имя или адрес.")}</p>`;
   const boxes=$$('[data-lan-fixed]',results);
   function mark(allowed){
    for(const route of matches)if(allowed)current.add(route);else current.delete(route);
    for(const box of boxes)box.checked=allowed;
    updateCount();
    renderDevices();
   }
   select.onclick=()=>mark(true);
   clear.onclick=()=>mark(false);
   boxes.forEach(box=>box.onchange=()=>{
    if(box.checked)current.add(box.value);else current.delete(box.value);
    updateCount();
    renderDevices();
   });
  },sources);
 }

 function renderDevices(){
  const available=routes();
  const visible=visibleDevices();
  devices.innerHTML=visible.map((device,index)=>
   '<button type="button" class="lan-device" aria-pressed="'+(device===active)+'" data-lan-index="'+index+'">'+
   '<span><strong>'+E(name(device))+'</strong><small>'+E(device.split(' ')[0]+' · '+segmentName(deviceBridges.get(device)))+'</small></span>'+
   '<span class="lan-device-count">'+(hasManual(device)?available.filter(route=>grants.get(device).has(route)).length+` ${uiText("из")} `+available.length:'')+
   (hasPeers(device)?`<small>${uiText("Источники")} · ${peerGrants.get(device).size}</small>`:'')+
   (deviceModes.get(device)==='all'?`<small>${uiText("Все сети")}</small>`:'')+
   (groupFor(device)?`<small>${uiText("Группа приёма")} · ${E(groupFor(device).name)}</small>`:
    deviceModes.get(device)!=='deny'&&externalSources.get(device)?.length?`<small>${uiText("Внешние маршруты")}</small>`:'')+
   (deviceModes.get(device)!=='deny'&&limits.has(device)?`<small>${uiText("Ограничения")}</small>`:'')+
   (deviceModes.get(device)==='deny'?uiText("Запрещено"):'')+'</span></button>').join('');
  $$('[data-lan-index]',devices).forEach(button=>button.onclick=()=>{
   active=visible[Number(button.dataset.lanIndex)];
   render();
   $('[aria-pressed="true"]',devices)?.focus();
  });
 }

 function renderPicker(){
  if(!picker.open)return;
  const focused=document.activeElement?.dataset.lanDevice;
  const query=search.value.trim().toLowerCase();
  const choices=[...nearby].filter(([,entry])=>bridges.has(entry.bridge)&&
   [entry.name,entry.ip,entry.mac,segmentName(entry.bridge)].some(value=>value.toLowerCase().includes(query)));
  if(!choices.length){
   const message=loading?uiText("Загружаем устройства…"):loadFailed?uiText("Не удалось загрузить. Закройте окно и откройте его снова."):
    query?uiText("Совпадений нет. Попробуйте другое имя или адрес."):uiText("Подключите устройство к Keenetic или введите его IP и MAC вручную.");
   pickerStatus.textContent=message;
   pickerList.innerHTML='';
   if(focused)search.focus();
   return;
  }
  pickerStatus.textContent=`${uiText("Найдено устройств:")} `+choices.length;
  pickerList.innerHTML=choices.map(([device,entry],index)=>
   '<button type="button" class="lan-picker-device" data-lan-choice="'+index+'" data-lan-device="'+E(device)+'"><span><strong>'+E(entry.name)+'</strong>'+
   '<small>'+E(entry.ip+' · '+entry.mac)+'</small><small>'+E(segmentName(entry.bridge))+'</small></span><span class="lan-picker-action">'+
   (grants.has(device)?uiText("Открыть"):uiText("Выбрать"))+'</span></button>').join('');
  $$('[data-lan-choice]',pickerList).forEach(button=>button.onclick=()=>{
   picker.close('selected');
   const [device,entry]=choices[Number(button.dataset.lanChoice)];
   add(device,entry.bridge);
  });
  if(focused)($$('[data-lan-choice]',pickerList).find(button=>button.dataset.lanDevice===focused)||search).focus();
 }

 function updateInventory(){
  if(mode.value==='selected'){
   const focused=devices.contains(document.activeElement);
   renderDevices();
   if(focused)$('[aria-pressed="true"]',devices)?.focus();
   const label=$('[data-lan-editor-name]',editor);
   if(label&&active)label.textContent=name(active);
  }
  renderPicker();
 }

 function render(){
  const enabled=mode.value!=='off', selected=mode.value==='selected';
  $('[data-lan-scope]',form).hidden=!enabled;
  $('[data-lan-off]',form).hidden=enabled;
  $('[data-lan-selected]',form).hidden=!selected;
  $('[data-lan-all]',form).hidden=mode.value!=='all';
  $('[data-lan-count]',form).textContent=String(routes().length);
  $('.lan-footer',form).hidden=!enabled&&state.mode==='off';
  const excluded=grants.size-visibleDevices().length;
  segmentStatus.textContent=segmentLoadFailed?uiText("Не удалось загрузить список сегментов. Обновите страницу."):
   !bridges.size?uiText("Выберите хотя бы один сегмент."):
   selected&&excluded?uiText("Правила для устройств снятых сегментов будут удалены при сохранении."):'';
  openPicker.disabled=!bridges.size;
  $('[type="submit"]',form).disabled=enabled&&!bridges.size;
  autoSegments.draw();
  if(selected){renderDevices();renderEditor();}else editor.replaceChildren();
  renderPicker();
 }

 async function loadDevices(){
  const params=new URLSearchParams();
  for(const bridge of bridges)params.append('bridge',bridge);
  const query=params.toString();
  if(deviceRequest&&deviceQuery===query)return;
  deviceQuery=query;
  if(!bridges.size){deviceRequest=null;nearby.clear();loading=false;updateInventory();return;}
  loading=true;
  loadFailed=false;
  renderPicker();
  const request=api('/api/lan-devices?'+query);
  deviceRequest=request;
  try{
   const found=await request;
   if(request!==deviceRequest||!form.isConnected)return;
   nearby.clear();
   for(const entry of found)nearby.set(entry.ip+' '+entry.mac,entry);
  }catch(e){if(request===deviceRequest)loadFailed=true;}
  finally{
   if(request===deviceRequest&&form.isConnected){deviceRequest=null;loading=false;updateInventory();}
  }
 }

 function add(device,bridge){
  if(!device)return;
  if(grants.size>=16&&!grants.has(device)){toast(uiText("Можно добавить до 16 устройств."),true);return;}
  if(!grants.has(device))grants.set(device,new Set());
  if(!peerGrants.has(device))peerGrants.set(device,new Set());
  if(!deviceModes.has(device)){
   // A group alone can make a new client useful. Removing it must never
   // turn a group-only choice into an inherited wildcard subscription.
   if(groupFor(device)){
    deviceModes.set(device,'manual');
    externalSources.set(device,[]);
   }else deviceModes.set(device,routes().length?'manual':'peers');
  }
  deviceBridges.set(device,bridge);
  active=device;
  render();
  $('[aria-pressed="true"]',devices)?.focus();
 }

 openPicker.onclick=()=>{
  search.value='';
  picker.returnValue='';
  picker.showModal();
  search.focus();
  renderPicker();
  loadDevices();
 };
 $('[data-lan-close]',form).onclick=()=>picker.close();
 picker.onkeydown=event=>{
  if(event.key==='Escape'){event.preventDefault();picker.close();}
 };
 picker.addEventListener('close',()=>{if(picker.returnValue!=='selected')openPicker.focus();});
 search.oninput=renderPicker;
 $$('[data-lan-enable]',form).forEach(button=>button.onclick=()=>{
  mode.value='selected';
  render();
  $('[data-lan-open]',form).focus();
  loadDevices();
 });
 $('[data-lan-manual]',form).onclick=()=>{
  const ip=manualIp.value.trim(), mac=manualMac.value.trim().toLowerCase().replace(/-/g,':');
  if(!/^(?:\d{1,3}\.){3}\d{1,3}$/.test(ip)||ip.split('.').some(part=>Number(part)>255)||
     !/^(?:[0-9a-f]{2}:){5}[0-9a-f]{2}$/.test(mac)){
   toast(uiText("Введите IPv4 и MAC устройства."),true);
   return;
  }
  const ipNumber=address=>address.split('.').reduce((number,part)=>(number*256)+Number(part),0);
  const bridge=[...bridges].find(id=>segments.get(id)?.networks.some(cidr=>{
   const [network,prefix]=cidr.split('/'), size=2**(32-Number(prefix));
   return Math.floor(ipNumber(ip)/size)===Math.floor(ipNumber(network)/size);
  }))||(bridges.size===1?bridges.values().next().value:null);
  if(!bridge){toast(uiText("IP устройства должен относиться к одному из выбранных сегментов."),true);return;}
  picker.close('selected');
  add(ip+' '+mac,bridge);
  manualIp.value=manualMac.value='';
 };
 const advertised=[...sources.keys()].filter(route=>/^(?:\d{1,3}\.){3}\d{1,3}\/(?:[1-9]|[12]\d|3[0-2])$/.test(route));
 const importButton=$('[data-lan-import]',form);
 importButton.hidden=!advertised.length;
 importButton.onclick=()=>{subnets.value=[...new Set([...routes(),...advertised])].join('\n');render();};
 mode.onchange=()=>{render();if(mode.value==='selected')loadDevices();};
 subnets.oninput=()=>{$('[data-lan-count]',form).textContent=String(routes().length)};
 subnets.onchange=render;
 function paramsForPlan(){
  const available=routes();
  const params={mode:mode.value,bridges:[...bridges].sort(),subnets:available,devices:[]};
  autoSegments.apply(params);
  if(mode.value==='selected'){
   params.devices=visibleDevices().sort();
   params.grants=Object.fromEntries(params.devices.map(device=>[device,hasManual(device)?available.filter(route=>grants.get(device).has(route)):[]]));
   params.device_modes=Object.fromEntries(params.devices.map(device=>[device,
    deviceModes.get(device)==='mixed'&&!params.grants[device].length?'peers':deviceModes.get(device)]));
   const restricted=params.devices.filter(device=>deviceModes.get(device)!=='deny'&&limits.has(device));
   if(state.limits||restricted.length)params.limits=Object.fromEntries(restricted.map(device=>[device,limits.get(device)]));
   if(state.peer_grants||params.devices.some(hasPeers)){
    params.peer_grants=Object.fromEntries(params.devices.map(device=>[device,hasPeers(device)?[...peerGrants.get(device)].sort():[]]));
   }
  }else if(state.limits)params.limits={};
  if(groups.length)params.public_groups=mode.value==='selected'?groups:[];
  if(externalSupported){
   const explicit=params.devices.filter(device=>deviceModes.get(device)!=='deny'&&externalSources.has(device));
   if(explicit.length||state.public_sources)params.public_sources=Object.fromEntries(explicit.map(device=>[device,externalSources.get(device)]));
   if(state.public_lists){
    params.public_lists={};
    for(const row of explicit){
     const retained=Object.entries(state.public_lists[row]||{}).filter(([id])=>externalSources.get(row).includes(id));
     if(retained.length)params.public_lists[row]=Object.fromEntries(retained);
    }
    if(state.public_dns)params.public_dns=state.public_dns.filter(row=>params.public_lists[row]);
   }
  }
  v6.save(params);
  return params;
 }
 const snapshot=()=>JSON.stringify(paramsForPlan());
 const initial=snapshot();
 const liveSummaries=new WeakMap();
 function refreshRoutes(root,markup){
  if(liveSummaries.get(root)===markup)return;
  liveSummaries.set(root,markup);
  const previous=$('.pub-expanded',root);
  const focused=previous?.contains(document.activeElement)?document.activeElement.tagName:null;
  const scroll=previous?.querySelector('div')?.scrollTop;
  root.innerHTML=markup;
  const next=$('.pub-expanded',root);
  if(!previous||!next)return;
  next.open=previous.open;
  if(next.open)$('div',next).scrollTop=scroll;
  if(focused)$(focused==='SUMMARY'?'summary':'div',next).focus({preventScroll:true});
 }
 function refreshPeers(){
  if(form.isConnected&&revision===data.lan_access_revision)autoSegments.refresh();
  if(!form.isConnected||mode.value!=='selected'||!active||revision!==data.lan_access_revision)return;
  peers.clear();
  for(const peer of data.tailscale.peers)if(peer.ID)peers.set(String(peer.ID),peer);
  // Refresh live prefixes independently of unsaved grants and keyboard focus.
  const automatic=$('[data-lan-automatic]',editor);
  if(automatic)refreshRoutes(automatic,automaticDetail());
  for(const info of $$('[data-lan-peer-info]',editor)){
   const id=info.dataset.lanPeerInfo;
   refreshRoutes(info,peerDetails(id));
   info.nextElementSibling.setAttribute('aria-label',uiText("Убрать источник")+' '+peerName(id));
  }
  const select=$('[data-lan-peer]',editor);
  if(!select||select===document.activeElement||select.value)return;
  const choices=peerOptions();
  select.innerHTML=`<option value="">${uiText("Выберите устройство Tailscale")}</option>`+choices;
  select.parentElement.hidden=!choices;
  $('[data-lan-peer-empty]',editor).hidden=!!choices||!!peerGrants.get(active).size;
 }
 lanDraft={snapshot,changed:()=>snapshot()!==initial,refreshPeers};
 form.onsubmit=e=>{
  e.preventDefault();
  if(picker.open||$('[type="submit"]',form).disabled)return;
  const params=paramsForPlan();
  if(params.mode==='selected'){
   const invalid=Object.keys(params.limits||{}).find(device=>lanLimitError(params.limits[device]));
   if(invalid){
    active=invalid;
    expandedLimits.add(active);
    render();
    $('.lan-limits [aria-invalid]',editor)?.focus();
    return;
   }
   const missing=params.devices.find(device=>(hasPeers(device)&&!peerGrants.get(device).size)||
    (deviceModes.get(device)==='manual'&&!params.subnets.length&&!params.ipv6_grants?.[device]?.length&&!externalSources.has(device)&&!groupFor(device)));
   if(missing){
    active=missing;
    render();
    ($('[data-lan-peer]',editor)||$('[data-lan-setup-fixed]',editor))?.focus();
    toast(hasPeers(missing)?uiText("Выберите устройство Tailscale"):uiText("Добавьте источник или укажите подсеть вручную."),true);
    return;
   }
  }
  plan('lan_access',params,revision);
 };
 renderSegments();
 render();
 loadSegments();
 if(mode.value==='selected')loadDevices();
}


// Taildrop uses a binary stream all the way to the destination. Keep the
// browser's File object outside dashboard data and release it after sending.
function filesView(){return fileQueue.view()}
// A snapshot is independent of the router. Never reuse link access or DAV passwords.
document.addEventListener('click',event=>{
 const button=event.target.closest?.('[data-mirror-id],[data-replica-manager]');
 if(!button||session.role!=='owner'||page!=='files'||!button.closest('#file-content'))return;
 openReplicaDialog(button);
});
function openReplicaDialog(button){
 const t=serveText,account=session,host=$('#file-content'),id=button.dataset.mirrorId,folder=button.dataset.folder==='1';
 const box=document.createElement('dialog'),cancel=new AbortController();
 const alive=()=>box.open&&box.isConnected&&account===session&&session.role==='owner'&&host.contains(button);
 box.setAttribute('aria-labelledby','replica-title');
 box.className='replica-dialog';
 box.innerHTML=`<div class="dialog-head"><h2 id="replica-title">${t('Автономные копии на VPS','Offline VPS copies')}</h2></div>
  <div data-content>
   ${id?'':`<div role="group" aria-labelledby="replica-title" class="serve-tabs">
    <button type="button" data-tab="copies">${t('Копии','Copies')}</button>
    <button type="button" data-tab="library">${t('Все копии','All copies')}</button>
    <button type="button" data-tab="catalog">${t('Общий каталог','Catalog')}</button>
    <button type="button" data-tab="health">${t('Служба','Service')}</button>
   </div>`}
   <div data-body></div>
  </div>
  <p class="note" role="status"></p><p class="note warn" role="alert"></p>
  <div class="actions"><button type="button" data-close>${t('Закрыть','Close')}</button></div>`;
 host.append(box);box.showModal();
 const area=$('[data-body]',box),content=$('[data-content]',box),error=$('[role=alert]',box),status=$('[role=status]',box);
 const changed=new MutationObserver(()=>{if(!alive())stop()});
 function stop(){changed.disconnect();cancel.abort();box.remove()}
 box.onclose=stop;$('[data-close]',box).onclick=()=>box.close();
 changed.observe(document.getElementById('main'),{childList:true,subtree:true});

 const password=`<label>${t('Пароль загрузки VPS','VPS publisher password')}<input autocomplete="new-password" type="password" minlength="32" maxlength="128" name="password" required></label>`;
 const service=`<label>${t('Адрес службы','Service origin')}<input name="base" type="url" required pattern="https://.+" placeholder="https://files.example.org" autocomplete="off"></label>`;
 const forever=t('Бессрочно','No expiry');
 const when=stamp=>stamp===0?forever:new Date(stamp*1000).toLocaleString(panelLocale);
 const term=`<div class="replica-term">
  <label>${t('Срок в днях','Days')}<input name="days" type="number" value="7" min="1" max="30" required></label>
  <label class="check-row"><input type="checkbox" name="forever"><span>${forever}</span></label>
 </div><p data-indefinite class="note warn" hidden>${t('Ссылка останется на VPS, пока вы не удалите её или не зададите срок. Требуется tsk-replica 11.5.','The link remains on the VPS until you delete it or set an expiry. Requires tsk-replica 11.5.')}</p>`;
 const independent=t('Копия доступна, даже если роутер выключен. Отзыв основной ссылки не закрывает доступ к копии.','The copy works when this router is off. Revoking the original link does not revoke the copy.');
 const request=data=>api('/api/usb-replica',data,AbortSignal.any([cancel.signal,AbortSignal.timeout(86400000)]));
 const tabs=$$('[data-tab]',box);
 let list=[],saved='';
 function useSaved(form,source){
  if(!saved||!form.elements.password)return;
  const {password:field,base}=form.elements;
  if(base&&!base.value)base.value=saved;
  const caption=document.createElement('span');
  caption.className='muted small';
  field.closest('label').after(caption);
  function refresh(){
   const match=(base?base.value.trim():source)===saved;
   field.required=!match;
   field.placeholder=match?t('Используется сохранённый пароль','Using saved password'):'';
   caption.textContent=match?t('Сохранённое подключение','Saved connection')+' · '+saved:'';
   if(match)field.value='';
  }
  if(base){base.addEventListener('change',refresh);base.addEventListener('input',refresh)}
  refresh();
 }
 function clear(){error.textContent='';status.textContent=''}
 function showError(text){error.textContent=text;error.scrollIntoView({block:'nearest'})}
 function build(html){
  area.innerHTML=`<form autocomplete="off">${html}</form>`;
  const form=$('form',area);
  useSaved(form);
  bindTerm(form);
  decorateFields(form);
  return form;
 }
 function bindTerm(form){
  const fields=form.elements;
  if(fields.forever)fields.forever.onchange=()=>{
   fields.days.disabled=fields.forever.checked;
   $('[data-indefinite]',form).hidden=!fields.forever.checked;
  };
 }
 function days(form){return form.elements.forever.checked?0:Number(form.elements.days.value)}
 async function run(params,title,done){
  if(content.inert||!alive())return;
  const secret=$('[name=password]',area);
  if(title){
   const expiry=params.days===0?t('\nВключить бессрочный доступ?','\nAllow access without an expiry?'):'';
   if(!window.confirm(title+'?'+expiry))return;
   params.confirm=true;
   if(secret&&params.action!=='unsync'&&params.action!=='sync-now'&&params.action!=='schedule'){
    if(saved&&!secret.value&&!secret.required)params.saved=saved;
    else params.password=secret.value;
   }
   if(secret)secret.value='';
  }
  clear();content.inert=true;
  status.textContent=title?t('Выполняется… Оставьте окно открытым.','Working… Keep this window open.'):t('Загрузка…','Loading…');
  try{
   const result=await request(params);
   if(alive()){clear();await done(result)}
  }catch(e){
   if(!alive())return;
   clear();
   if(params.action==='view')showError(t('Не удалось получить список копий. Откройте окно заново.','Could not load copies. Reopen this dialog.'));
   else if(params.action==='health')showError(t('Проверьте HTTPS-адрес, пароль загрузки и версию tsk-replica. Для проверки нужна версия 11.5.','Check the HTTPS origin, publisher password and service version. Service status requires tsk-replica 11.5.'));
   else showError(t('Операция не подтверждена. Перед повтором проверьте список копий, версию службы, пароль загрузки и ограничения VPS.','Operation not confirmed. Check the copies list, service version, publisher password and VPS limits before retrying.'));
  }finally{content.inert=false}
 }
 function receipt(result){
  if(tabs.length)tabs[0].parentElement.hidden=true;
  area.innerHTML=`<p>${t('Сохраните данные сейчас. Пароль повторно не показывается.','Save these details now. Password is shown once.')}</p>
   <textarea rows="6" readonly aria-label="${t('Данные для скачивания','Download details')}"></textarea>
   <button type="button" data-copy>${t('Скопировать','Copy')}</button>`;
  const output=$('textarea',area);
  output.value=[result.url,result.login,result.password,when(result.until)].join('\n');
  $('[data-copy]',area).onclick=async()=>{
   output.select();
   try{await navigator.clipboard.writeText(output.value)}catch{document.execCommand('copy')}
  };
 }
 function create(){
  const form=build(`<p>${independent}</p>
   <p class="muted small">${t('Передача по HTTPS. Панель не шифрует диск VPS. У копии будет новый пароль для скачивания.','HTTPS transfer. The panel does not encrypt VPS storage. The copy gets a new download password.')}</p>
   ${service}${password}${term}
   <p class="muted small">${t('В tsk-replica 11.5 доступно до 64 ГиБ. В более ранних версиях до 8 ГиБ.','Up to 64 GiB with tsk-replica 11.5 or 8 GiB with older versions.')}</p>
   ${folder?`<p class="muted small">${t('До 4 096 объектов вместе с корневой папкой. Учитывается размер ZIP. Исключения применяются до передачи.','Up to 4,096 entries including the root. ZIP overhead counts. Exclusions apply before transfer.')}</p>
   <label class="check-row"><input type="checkbox" name="syncFolder"><span>${t('Обновлять копию каждый час','Update the copy hourly')}</span></label>
   <p class="small muted">${t('Роутер сохранит пароли в зашифрованном виде. В версии 11.5 передаются только новые и изменённые файлы, в старых версиях вся папка. Изменение настроек исходной ссылки остановит обновления.','The router stores encrypted credentials. Version 11.5 sends only new and changed files. Older versions upload the whole folder. Changing the original link settings stops updates.')}</p>`:''}
   <button type="submit" class="primary">${t('Создать копию','Create copy')}</button>`);
  form.onsubmit=e=>{
   e.preventDefault();
   const base=form.elements.base.value.trim();
   const kind=folder?{action:'folder',sync:form.elements.syncFolder.checked}:{action:'create'};
   run({...kind,id,revision:button.dataset.mirrorRevision,base,days:days(form)},t('Создать копию','Create copy')+' · '+base,receipt);
  };
 }
 const live=r=>!r.cloudPending&&!r.trashUntil&&!r.pending&&r.verified&&(r.until===0||r.until>Date.now()/1000);
 const kind=r=>r.catalog?t('Каталог','Catalog'):r.folder?t('Папка','Folder'):t('Файл','File');
 const link=r=>r.base+'/tsk-download/'+r.id+(r.folder||r.catalog?'?browse=1':'');
 function library(){
  area.innerHTML=`<div class="replica-term">
   <label>${t('Найти копию','Find a copy')}<input type="search" maxlength="160" name="findCopy" autocomplete="off"></label>
   <label>${t('Сортировка','Sort by')}<select name="copyOrder">
    <option value="name">${t('По имени','Name')}</option><option value="base">${t('По серверу','Server')}</option>
    <option value="until">${t('Истекающие сначала','Expiring first')}</option><option value="trash">${t('Корзина','Trash')}</option>
   </select></label></div><div data-library></div>`;
  const filter=$('[name=findCopy]',area),order=$('[name=copyOrder]',area),items=$('[data-library]',area);
  function render(){
   const q=filter.value.trim().toLocaleLowerCase(),k=order.value;
   const byName=(a,b)=>a.file.localeCompare(b.file,panelLocale,{numeric:true});
   const byEnd=r=>r.trashUntil||r.until||Infinity;
   const rows=list.filter(r=>(k!=='trash'||r.trashUntil)&&[r.file,r.base,kind(r)].join(' ').toLocaleLowerCase().includes(q));
   rows.sort((a,b)=>(k==='base'?a.base.localeCompare(b.base):k==='until'||k==='trash'?byEnd(a)-byEnd(b):0)||byName(a,b));
   items.innerHTML=rows.map((r,i)=>`<button type="button" class="text-link" data-copy-index="${i}">${E(r.file)}
    <small>${E(r.base)} · ${E(kind(r))} · ${r.cloudPending||!r.verified||r.pending?t('Нужна проверка','Check status'):r.trashUntil?t('В корзине до ','In trash until ')+E(when(r.trashUntil)):E(when(r.until))}</small></button>`).join('')||t('Нет копий','No copies');
   items.onclick=e=>{
    const button=e.target.closest('[data-copy-index]');
    if(!button)return;
    const r=rows[Number(button.dataset.copyIndex)];if(!r)return;
    navigate('copies');copies(r.id);
   };
  }
  filter.oninput=render;order.onchange=render;decorateFields(area);render();
 }
 function copies(selected){
  if(!list.length){area.textContent=t('Копий пока нет. Создайте копию из публичной ссылки.','No copies yet. Create one from a public link.');return}
  area.innerHTML=`<label>${t('Копия на сервере','Server copy')}<select name="copyIndex">${list.map((r,i)=>`<option value="${i}">${E([kind(r),r.file,r.base,when(r.until)].join(' · '))}</option>`).join('')}</select></label>
   <div data-copy-view></div>`;
  decorateFields(area);
  const select=$('[name=copyIndex]',area),view=$('[data-copy-view]',area);
  if(selected)select.selectedIndex=Math.max(0,list.findIndex(r=>r.id===selected));
  const show=()=>{
   clear();
   const r=list[select.selectedIndex],sync=live(r)&&r.folder&&!r.catalog&&!!r.next;
   view.innerHTML=`<strong>${E(r.file)}</strong>
    <p class="small muted">${E(kind(r))} · ${r.pending?t('Срок не подтверждён. Задайте его повторно или удалите копию.','Expiry unconfirmed. Set it again or remove the copy.'):E(when(r.until))}</p>
    <p data-info>${r.cloudPending?t('Проверьте доступ в разделе «Облако».','Verify access in Cloud.'):r.trashUntil?E(t('В корзине до ','In trash until ')+when(r.trashUntil)):live(r)?E(link(r)):t('Передача не подтверждена или срок истёк. Можно удалить остатки на VPS.','Transfer not confirmed or expired. You can delete partial files on the VPS.')}</p>
    <p class="small muted">${r.catalog?t('Отзыв каталога сохранит отдельные ссылки на папки.','Revoking the catalog keeps individual folder links active.'):independent}</p>
    <p data-sync-info class="small muted"></p>
    <div class="actions">
     <button type="button" data-cloud ${live(r)||r.cloudPending||r.trashUntil?'':'hidden'}>${t('Облако','Cloud')}</button>
     <button type="button" data-sync-now ${sync?'':'hidden'}>${t('Обновить сейчас','Sync now')}</button>
     <button type="button" class="text-link" data-unsync ${sync?'':'hidden'}>${t('Остановить синхронизацию','Stop sync')}</button>
     <button type="button" data-renew ${live(r)||r.pending?'':'hidden'}>${t('Изменить срок','Change expiry')}</button>
     <button type="button" class="text-link" data-delete>${r.catalog?t('Отозвать каталог','Revoke catalog'):t('Удалить копию с VPS','Delete VPS copy')}</button>
    </div><div data-edit></div>`;
   $('[data-sync-info]',view).textContent=[
    r.last?t('Последняя успешная проверка','Last successful check')+' · '+when(r.last):'',
    r.state==='retry'?t('Не удалось обновить копию.','Update failed.'):r.state==='stopped'?t('Синхронизация остановлена.','Sync stopped.'):r.folder&&!r.catalog&&!r.next?t('Разовая копия','One-time copy'):'',
    sync?(r.delta?t('Передаются изменения','Changes only'):t('Передаётся вся папка','Full folder uploads')):'',
    sync?t('Следующая проверка','Next check')+' · '+when(r.next):''
   ].filter(Boolean).join(' · ');
   $('[data-unsync]',view).onclick=()=>run({action:'unsync',id:r.id},t('Оставить копию на VPS без дальнейших обновлений','Keep the snapshot without future updates'),()=>{
    r.next=0;r.state='stopped';show();
   });
   $('[data-sync-now]',view).onclick=()=>run({action:'sync-now',id:r.id},t('Проверить изменения и обновить копию','Check for changes and update the copy')+' · '+r.file,async()=>{
    list=(await request({action:'view'})).copies||[];
    if(alive())copies(r.id);
   });
   function cloud(data){
    clear();
    const target=$('[data-edit]',view);
    const action=(op,title,danger=false)=>`<button type="submit" data-op="${op}" class="${danger?'danger':''}" formnovalidate>${title}</button>`;
    const users=data?.users||[];
    const schedule=sync?`<div class="replica-term">
     <label>${t('Проверять изменения','Check for changes')}<select name="minutes">${[15,30,60,360,720,1440].map(n=>`<option value="${n}" ${(r.minutes||60)===n?'selected':''}>${n<60?n+t(' мин',' min'):n/60+t(' ч',' h')}</option>`).join('')}</select></label>
     <button type="button" data-interval>${t('Сохранить расписание','Save schedule')}</button></div>`:'';
    target.innerHTML=`${schedule}<form autocomplete="off">
     <h3>${t('Облако','Cloud')} · tsk-replica 12</h3>
     ${data&&!data.trashUntil?`<p>${t('Доступ к этой копии','Access to this copy')} · ${users.length} / 16</p>
      ${users.map(u=>`<div class="cloud-user"><strong>${E(u.name)}</strong> ${E(bytes(u.used||0))} / ${E(bytes(u.limit))}</div>`).join('')}
      <label>${t('Пользователь','User')}<select name="account"><option value="">${t('Новый пользователь','New user')}</option>${users.map(u=>`<option>${E(u.name)}</option>`).join('')}</select></label>
      <label data-new>${t('Логин','Login')}<input name="username" maxlength="32" pattern="[A-Za-z0-9._\\-]{1,32}" autocomplete="off" required></label>
      <label>${t('Всего на скачивание, МиБ','Total download budget, MiB')}<input type="number" min="1" max="1073741824" name="mib" value="1024" required></label>
      <p class="small muted">${t('Объём списывается при старте, даже при обрыве. Квота действует для этого логина на этой ссылке.','Reserved at download start, even on interruption. Applies to this user on this link.')}</p>`:''}
     ${password}
     ${!data?action('status',t('Проверить настройки','Load settings')):data.trashUntil?
      `<p>${t('В корзине до','In trash until')} ${E(when(data.trashUntil))}</p>${action('restore',t('Восстановить прежний доступ','Restore previous access'))}`:
      `<div class="actions">${action('add',t('Добавить пользователя','Add user'))}${action('limit',t('Изменить квоту','Change limit'))}${action('remove',t('Отозвать логин','Revoke login'),true)}</div>
       ${r.folder?`<h3>${t('Версии папки','Folder versions')}</h3>
        <p class="small muted">${t('При синхронизации можно сохранять предыдущий ZIP. Восстановление вернёт файлы всем получателям и остановит синхронизацию.','Keep the previous ZIP on sync. Restoring it shares old files with all recipients and stops sync.')}</p>
        <div class="actions">${data.keep?action('forget',t('Отключить и удалить версию','Disable and discard history'),true):action('keep',t('Хранить предыдущую версию','Keep previous version'))}
        ${data.previous?action('rollback',t('Вернуть версию','Restore version')+' · '+E(bytes(data.previousBytes))):''}</div>`:''}
       <p class="small muted">${t('Корзина закроет доступ и остановит синхронизацию. Срок хранения до 7 дней, в пределах срока ссылки.','Trash suspends access and stops sync. Retained up to 7 days or expiry, whichever comes first.')}</p>
       ${action('trash',t('В корзину','Move to trash'),true)}`}
     </form>`;
    const form=$('form',target),f=form.elements;
    useSaved(form,r.base);
    if(sync)$('[data-interval]',target).onclick=()=>{
     const minutes=Number($('[name=minutes]',target).value);
     run({action:'schedule',id:r.id,minutes},t('Изменить расписание','Change schedule')+' · '+r.file,out=>{r.minutes=minutes;r.next=out.next;show();status.textContent=t('Расписание сохранено','Schedule saved')});
    };
    if(f.account){
     f.account.onchange=()=>{
      const u=users.find(a=>a.name===f.account.value);
      $('[data-new]',form).hidden=!!u;
      f.username.disabled=!!u;
      f.mib.value=u?Math.ceil(u.limit/1048576):1024;
      $('[data-op=add]',form).hidden=!!u;
      $('[data-op=limit]',form).hidden=$('[data-op=remove]',form).hidden=!u;
     };f.account.onchange();
    }
    decorateFields(target);
    form.onsubmit=e=>{
     e.preventDefault();
     const op=e.submitter?.dataset.op;
     if(!op||!f.password.reportValidity())return;
     const params={action:'cloud',op,id:r.id};
     if(op==='add'&&!f.username.reportValidity())return;
     if(['add','limit','remove'].includes(op)){
      params.name=op==='add'?f.username.value:f.account.value;
      if(op!=='remove'){if(!f.mib.reportValidity())return;params.mib=Number(f.mib.value)}
     }
     if(op==='rollback')params.previous=data.previous;
     const title=[e.submitter.textContent,params.name,r.file,r.base].filter(Boolean).join(' · ');
     run(params,title,out=>{
      if(op==='add'){receipt(out);return}
      const wasTrashed=!!r.trashUntil,pending=r.cloudPending;r.cloudPending=false;
      if(out.trashUntil||op==='rollback'){r.next=0;r.state='stopped'}
      r.trashUntil=out.trashUntil||0;
      if(['trash','restore','rollback'].includes(op)||pending||sync&&!r.next||wasTrashed!==!!r.trashUntil){copies(r.id)}
      else cloud(out);
      status.textContent=t('Настройки проверены','Settings verified');
     });
    };
   }
   $('[data-cloud]',view).onclick=()=>cloud(null);
   function edit(renew){
    clear();
    const target=$('[data-edit]',view),label=renew?t('Изменить срок','Change expiry'):$('[data-delete]',view).textContent;
    target.innerHTML=`<form autocomplete="off">
     ${renew?`<p>${t('Новый срок отсчитывается с текущего момента.','The new term starts now.')}</p>${term}`:
      `<p class="note warn">${r.catalog?t('Общая ссылка перестанет работать.','The shared catalog link will stop working.'):t('Удаление отключит ссылку на копию и уберёт её из общих каталогов. Оригинал на USB сохранится.','Deleting this copy revokes its link and removes it from catalogs. The USB original stays intact.')}</p>`}
     ${password}<div class="actions">
     <button type="submit" class="${renew?'primary':'danger'}">${label}</button>
     <button type="button" data-cancel>${t('Отмена','Cancel')}</button></div></form>`;
    const form=$('form',target);
    decorateFields(form);
    useSaved(form,r.base);
    if(renew)bindTerm(form);
    $('[data-cancel]',form).onclick=show;
    $('input',form).focus();
    form.onsubmit=e=>{
     e.preventDefault();
     const op=renew?{action:'renew',days:days(form)}:{action:'delete'};
     run({...op,id:r.id},[label,r.file,r.base].join(' · '),result=>{
      if(renew){r.until=result.until;r.pending=false}else list=list.filter(item=>item.id!==r.id);
      copies(renew?r.id:null);
      status.textContent=renew?t('Новый срок','New expiry')+' · '+when(r.until):t('Удалено с VPS.','Deleted from VPS.');
     });
    };
   }
   $('[data-renew]',view).onclick=()=>edit(true);
   $('[data-delete]',view).onclick=()=>edit(false);
  };
  select.onchange=show;show();
 }
 function catalog(){
  const groups=new Map();
  for(const r of list){
   if(!live(r)||!r.folder||r.catalog)continue;
   if(!groups.has(r.base))groups.set(r.base,[]);
   groups.get(r.base).push(r);
  }
  const servers=[...groups.keys()].filter(k=>groups.get(k).length>=2);
  if(!servers.length){area.textContent=t('Для общего каталога нужны хотя бы две действующие копии папок на одном VPS.','A catalog needs at least two active folder copies on one VPS.');return}
  const form=build(`<p>${t('Один логин и пароль откроют все выбранные папки, включая будущие изменения. Если удалить копию с VPS, она исчезнет из каталога.','One username and password grant access to all selected folders, including future changes. Deleting a VPS copy removes it from the catalog.')}</p>
   <label>${t('Сервер','Server')}<select name="base">${servers.map(base=>`<option>${E(base)}</option>`).join('')}</select></label>
   <label>${t('Название каталога','Catalog name')}<input type="text" name="catalogName" maxlength="80" required></label>
   <fieldset><legend>${t('Папки','Folders')} · <span data-count aria-live="polite"></span></legend>
    <div data-folders></div></fieldset>
   <p class="small muted">${t('Выберите от 2 до 16 папок. Для каждой действует собственный срок.','Select 2–16 folders. Each folder retains its own expiry.')}</p>
   ${term}${password}<button type="submit" class="primary">${t('Создать каталог','Create catalog')}</button>`);
  const fields=form.elements,items=$('[data-folders]',form),submit=$('[type=submit]',form);
  const chosen=()=>$$('input:checked',items).map(el=>el.value);
  const update=()=>{
   const n=chosen().length;
   $('[data-count]',form).textContent=n+' / 16';
   for(const input of $$('input',items))input.disabled=n>=16&&!input.checked;
   submit.disabled=n<2||n>16||!fields.catalogName.value.trim()||/[\\/\x00-\x1f\x7f]/.test(fields.catalogName.value);
  };
  const load=()=>{
   clear();fields.password.value='';
   items.innerHTML=groups.get(fields.base.value).map(r=>`<label class="check-row"><input type="checkbox" value="${E(r.id)}">
    <span>${E(r.file)}<small>${E(when(r.until))} · …${E(r.id.slice(-8))}</small></span></label>`).join('');
   update();
  };
  fields.base.onchange=load;fields.catalogName.oninput=update;items.onchange=update;load();
  form.onsubmit=e=>{
   e.preventDefault();update();
   if(submit.disabled)return;
   const params={action:'catalog',base:fields.base.value,name:fields.catalogName.value.trim(),ids:chosen(),days:days(form)};
   run(params,t('Открыть доступ по одному паролю ко всем выбранным папкам','Share all selected folders with one password')+' · '+params.ids.length+' · '+params.base,receipt);
  };
 }
 function health(){
  const form=build(`<p>${t('Проверьте службу tsk-replica 11.5 и объём копий на VPS. Файлы не передаются.','Check tsk-replica 11.5 and storage use without transferring files.')}</p>
   ${service}${password}<button type="submit" class="primary">${t('Проверить службу','Check service')}</button>
   <div data-health aria-live="polite"></div>`);
  const fields=form.elements,info=$('[data-health]',form);
  fields.base.value=saved||list[0]?.base||'';
  fields.base.oninput=()=>{clear();fields.password.value='';info.textContent=''};
  form.onsubmit=e=>{
   e.preventDefault();info.textContent='';
   const base=fields.base.value.trim();
   run({action:'health',base},t('Проверить службу','Check service')+' · '+base,result=>{
    const data=[['tsk-replica',result.version],[t('Файлы','Files'),result.files],[t('Папки','Folders'),result.folders],
     [t('Каталоги','Catalogs'),result.catalogs],[t('Объём копий','Stored copies'),bytes(result.bytes)],[t('Лимит','Limit'),bytes(result.maxBytes)]];
    if(result.quota>0)data.push([t('С версиями и корзиной','With versions and trash'),bytes(result.used)+' / '+bytes(result.quota)]);
    info.innerHTML=`<dl class="definition">${data.map(([label,value])=>`<dt>${label}</dt><dd>${E(value)}</dd>`).join('')}</dl>`;
   });
  };
 }
 function navigate(key){
  if(content.inert||!alive())return;
  clear();
  for(const tab of tabs)tab.setAttribute('aria-pressed',String(tab.dataset.tab===key));
  if(key==='catalog')catalog();else if(key==='health')health();else if(key==='library')library();else copies();
 }
 for(const tab of tabs)tab.onclick=()=>navigate(tab.dataset.tab);
 run({action:'view'},'',result=>{
  saved=result.base||'';
  if(id){create();return}
  list=result.copies||[];
  copies();
  tabs[0].setAttribute('aria-pressed','true');
 });
}
function bindFiles(){fileQueue.bind()}

function systemFooter(){
 return `<footer class="system-footer">
  <span id="last-update">${E(lastUpdateText||uiText("Получение состояния…"))}</span>
  <div class="footer-meta"><span>TailscaleKeen · Entware</span>
   <a href="https://github.com/Zhanchuraev/TailscaleKeen" target="_blank" rel="noopener noreferrer" aria-label="${uiText("TailscaleKeen на GitHub")}">GitHub</a>
  </div>
 </footer>`;
}
const renderers={'automation':()=>intro(pages.automation,'')+automationPanel.view(),'path-choice':()=>intro(pages['path-choice'],'')+pathChoicePanel.view(),'topology':()=>intro(pages.topology,'')+topologyPanel.view(),fleet:fleetPanel.render,admin:()=>networkAdmin.view()+deploymentPanel.view(),profiles:networkProfiles.view,monitor:panelMonitor.view,serve:serveView,awg:awgView,overview,exit:exitView,peers:peersView,files:filesView,cloud:()=>cloudPanel.render(),routes:routesView,publish:publicRoutes.publishView,routing:routeMap.view,'lan-access':lanAccessView,native:nativeView,diagnostics:()=>diagnosticsView()+clientToolsView(),logs:logsView,backups:backupsView,system:()=> (session.role==='viewer'?intro(pages.system,''):systemView())+panelAccounts.view()+(!session.role||session.role==='owner'?panelAccessView():'')+systemFooter()};
async function render(){if(!data)return;systemDashboard.cancel();if(page==='serve')cancelServeRead();if(page==='diagnostics')troublePanel.reset();if(page==='admin')networkAdmin.reset();if(page==='topology')topologyPanel.reset();if(page==='path-choice')pathChoicePanel.reset();if(page==='automation')automationPanel.reset();if(page==='fleet')fleetPanel.reset();if(page==='files'&&typeof publicLinks!=='undefined')publicLinks.reset();if(page==='cloud')cloudPanel.reset();if(page==='files'&&typeof usbManager!=='undefined')usbManager.reset();page=location.hash.slice(1)||'overview';if(!pages[page])page='overview';panelAccounts.navigation();if(page!=='peers')wakePanel.reset();$('#page-title').textContent=pages[page];$$('#nav a').forEach(a=>{a.classList.toggle('active',a.dataset.page===page);if(a.dataset.page===page){a.setAttribute('aria-current','page');revealNavLink(a)}else a.removeAttribute('aria-current')});$('#main').className='page-'+page;
 $('#main').innerHTML=session.role==='viewer'&&page!=='system'?panelAccounts.viewer():renderers[page]();
 panelFavorites.sync();
 if(session.role==='viewer'){
 panelAccounts.bind();
 if($('#refresh'))$('#refresh').onclick=refreshOverview;
 return;
}
 sectionGuide();decorateFields($('#main'));bindView();panelMonitor.mount();if(page==='diagnostics'||page==='exit')bindClientTools();if(page==='serve')void bindServe();bindPanelAccess();bindLanAccess();if(!$('#connection-warning').hidden)showConnection(uiText("Нет ответа"),false);if(page==='topology')void topologyPanel.bind();if(page==='path-choice')void pathChoicePanel.bind();if(page==='automation')void automationPanel.bind();if(page==='fleet')void fleetPanel.bind();if(page==='files')bindFiles();if(page==='cloud')cloudPanel.bind();if(page==='native'){ $('#native-check').onclick=checkNativeConnection; await checkNativeConnection(); }if(page==='exit')loadEgress();if(page==='logs')loadLogs();if(page==='backups')loadBackups();if(page==='system'){panelAccounts.bind();if($('#account-form'))loadPanelSettings()}pageDirectory();panelFavorites.focusPending()}
async function refresh(manual=false,completedJob=null){
 if(profileJob||credentialsBusy||!session.authenticated)return;
 if(refreshBusy){
  if(!manual&&!completedJob)return;
  await refreshBusy;
 }
 const origin=$('#main').firstElementChild, owner=session;
 const request=api('/api/dashboard');
 const pending=request.catch(()=>{});
 refreshBusy=pending;
 try{
  const previous=data;
  const dashboard=await request;
  if(owner!==session||!session.authenticated)return;
  const changedNetwork=previous&&networkIdentity(previous)!==networkIdentity(dashboard);
  if(changedNetwork)clearNetworkView();
  lastDashboard=performance.now();
  const repaint=['overview','peers'].includes(page)&&!systemDashboard.busy()&&!wakePanel.active()&&!preparingPlan&&!$('dialog[open]')&&!$('#main :focus');
  data=dashboard;panelMonitor.observe(data);if(page==='diagnostics')troublePanel.observe();
  sampleTraffic(data,!repaint||manual||completedJob);
  const capacity=$('[data-lan-capacity]');
  if(capacity)capacity.hidden=!data.lan_access?.capacity_warning;
  renderConnectionStatus();
  if(completedJob?.updatedClient||(previous&&(previous.panel_version!==data.panel_version||previous.tailscale.version!==data.tailscale.version||previous.client_channel!==data.client_channel||previous.client_release!==data.client_release))){
   resetUpdateNotices();
   void loadUpdateNotices();
  }else if(page==='overview')void loadUpdateNotices(manual);
  if(changedNetwork||!previous){
   await render();
  }else if(manual){
   if(origin!==$('#main').firstElementChild)return;
   if(hasDrafts()&&!window.confirm(lanDraft?uiText("Загрузить сохранённые правила с роутера и сбросить изменения на экране?"):uiText("Обновить данные и сбросить несохранённые изменения?")))return;
   const restoreFocus=document.activeElement.id==='refresh';
   await render();
   if(restoreFocus&&document.activeElement===document.body)$('#refresh')?.focus({preventScroll:true});
   toast(uiText("Данные обновлены"));
  }else if(completedJob){
   const applied=completedJob.savedDraft;
   applied?.editor?.saved?.(applied.snapshot);
   if(!hasDrafts()||(lanDraft&&applied?.editor===lanDraft&&applied.snapshot===lanDraft.snapshot()))await render();
   else if(page==='publish'&&applied?.editor===settingsEditors.get('receiver-form'))publicRoutes.receiveEditor();
   else if(page==='publish'&&applied?.editor===settingsEditors.get('egress-form')){
    if(!settingsEditors.get('public-routes-form')?.changed())void publicRoutes.load();
    else await $('#public-routes-form')?.refreshPolicy?.();
    if(page==='publish'&&!applied.editor.changed())void loadEgress();
   }
  }else if(page==='routing'&&previous.tailscale.monitor_epoch!==dashboard.tailscale.monitor_epoch)await render();
  else if(page==='profiles'&&previous.tailscale.backend_state!==dashboard.tailscale.backend_state&&!preparingPlan&&!hasDrafts()&&!$('dialog[open]'))await render();
  else if(repaint)await render();
  else if(page==='topology')topologyPanel.tick();
  else if(page==='fleet')fleetPanel.tick();
  else if(session.role!=='viewer'&&(page==='monitor'||page==='overview'))panelMonitor.tick();
  else if(page==='diagnostics'&&!preparingPlan&&!$('dialog[open]'))policyHook.show(data.policy_hook);
  else if(page==='exit')exitFailover.tick();
  else if(page==='lan-access'&&!preparingPlan&&!$('dialog[open]'))lanDraft?.refreshPeers();
 }catch(e){
  if(owner!==session||!session.authenticated)return;
  showUnavailable(e.message);
  // Keep the failure visible once. A scrolled editor may hide the inline notice.
  if(manual&&$('#connection-warning').getBoundingClientRect().bottom<=64)toast(e.message,true);
 }finally{if(refreshBusy===pending)refreshBusy=null;}
}
function routeDetails(label,values){
 return `<details class="pub-expanded"><summary>${E(label)} · ${values.length}</summary><div tabindex="0">${E(values.join('\n'))}</div></details>`;
}
function previewChange(c,action,params){
 const title=`<strong>${E(labels[c.name]||panelMessage(c.name))}</strong>`;
 if(action==='lan_access'&&c.name==='Группы внешних маршрутов'&&Array.isArray(c.before)&&Array.isArray(c.after)){
  const lines=items=>items.map(line=>line.replace(/^(Все устройства|Все, кроме выбранных|Выбранные устройства)(?= · )/,uiText)
   .replace(/Не принимать(?= · DNS [–+]$)/,uiText("Не принимать")));
  const list=(label,items)=>items.length>12?routeDetails(label,items):`<div><strong>${E(label)}</strong>${items.map(text=>`<div>${E(text)}</div>`).join('')||E(uiText("Нет"))}</div>`;
  return `<div class="change-row">${title}${list(uiText("До изменения"),lines(c.before))}${list(uiText("После изменения"),lines(c.after))}</div>`;
 }
 if((action==='lan_access'||action==='public_routes'||action==='fleet-control'||action==='settings'&&c.name==='Объявляемые подсети')&&
    Array.isArray(c.before)&&Array.isArray(c.after)&&(c.before.length>12||c.after.length>12)){
  return `<div class="change-row">${title}${routeDetails(uiText("До изменения"),c.before)}${routeDetails(uiText("После изменения"),c.after)}</div>`;
 }
 return `<div class="change-row">${title}<span class="before">${E(formatValue(c.before,c.name,action,params))}</span><span class="after">→ ${E(formatValue(c.after,c.name,action,params))}</span></div>`;
}
async function plan(action,params={},revision,editor=null){
 if(preparingPlan||pendingPlan||$('#confirm').open)return;
 const reboot=action==='router_reboot';
 if(reboot&&Date.now()<Number($('#router-reboot').dataset.rebootUntil)){
  toast(uiText("Перезагрузка уже запрошена. Дождитесь восстановления связи с роутером."),true);
  return;
 }
 preparingPlan=true;
 const origin=$('#main').firstElementChild;
 const savedDraft=editor?{editor,snapshot:editor.snapshot()}:
  action==='lan_access'?{editor:lanDraft,snapshot:JSON.stringify(params)}:null;
 try{
  const body={action,params};
  if(revision!==undefined)body.lan_revision=revision;
  if((action==='lan_access'||action==='public_routes'||action==='settings'&&params.routes)&&new TextEncoder().encode(JSON.stringify(body)).length>1024*1024)
   throw Error(uiText("Размер запроса превышает 1 МиБ. Уменьшите объём списков."));
  const preview=await api('/api/actions/plan',body,action==='fleet-control'?AbortSignal.timeout(90000):undefined);
  if(origin!==$('#main').firstElementChild||!session.authenticated||(savedDraft&&savedDraft.snapshot!==savedDraft.editor?.snapshot())){
   await api('/api/actions/cancel',{plan_id:preview.id});
   if(editor&&origin.isConnected)toast(uiText("Настройки изменились. Проверьте их ещё раз."));
   else if(savedDraft?.editor===lanDraft&&lanDraft)toast(uiText("Правила были изменены. Проверьте их ещё раз."));
   return;
  }
  if((action==='fleet-control'&&(!preview?.id||preview.action!==action||!preview.message||!preview.changes?.length))||
     (action==='device_egress'&&(!preview?.id||preview.changes?.length!==1||preview.changes[0]?.name!==params.mac))||
     (policyHook.handles(action)&&(!preview?.id||preview.action!==action||!preview.message||!preview.changes?.length))||
     (action==='public_routes'&&!publicRoutes.matches(params,preview))||
     (actionEditor(action)===siteRoutes&&!siteRoutes.matches(action,params,editor,preview))){
   if(preview?.id)await api('/api/actions/cancel',{plan_id:preview.id});
   throw Error(uiText("Роутер вернул неполный ответ. Проверьте соединение."));
  }
  $('#confirm-title').textContent=reboot?uiText("Перезагрузить роутер?"):uiText("Проверка изменений");
  $('#confirm-description').textContent=panelMessage(preview.message);
  if(reboot){
   $('#confirm-changes').replaceChildren();
   if(hasDrafts())$('#confirm-description').append(' '+uiText("Несохранённые изменения могут быть потеряны."));
  }else $('#confirm-changes').innerHTML=preview.changes.length?preview.changes.map(c=>previewChange(c,action,params)).join(''):`<div class="note">${uiText("Изменений не требуется.")}</div>`;
  $('#confirm-error').textContent='';
  $('#confirm-apply').hidden=false;
  $('#confirm .dialog-actions [value=cancel]').textContent=uiText("Отмена");
  $('#command-details').open=false;
  $('#confirm-commands').textContent=preview.commands.map(x=>Array.isArray(x)?x.join(' '):x).join('\n');
  $('#command-details').hidden=!preview.commands.length;
  $('#confirm-apply').textContent=reboot?uiText("Перезагрузить роутер"):
   ['install_awg','update_awg','restore_official','awg'].includes(action)?uiText("Применить и перезапустить"):preview.changes.length?uiText("Применить"):uiText("Подтвердить проверку");
  if(action==='wake')wakePanel.review(preview.device,params.target);
  if(action==='device_egress')deviceEgress.review(editor.client,params.policy_id);
  pendingPlan={id:preview.id,savedDraft,action};
  if(action==='update_panel')pendingPlan.update={version:preview.version||preview.changes[0].after,transaction:preview.transaction||null};
  $('#confirm').showModal();
  if(reboot)$('#confirm .dialog-actions [value=cancel]').focus();
 }catch(e){
  if(policyHook.handles(action)&&origin.isConnected)void policyHook.recheck();
  if(actionEditor(action)){
   if(!origin.isConnected||!session.authenticated||savedDraft?.snapshot!==editor?.snapshot())return;
   if(action==='public_routes'){
    $('#public-error').textContent=e.message;
    if(editor?.showConflict?.(e.routeConflict))return;
    if(data.route_catalog)toast(e.message,true);
    return;
   }
   if(action==='site_route'&&params.operation==='add'&&e.status===400)return editor.reject(e.message);
   void actionEditor(action).load();
  }
  toast(e.message,true)
 }finally{preparingPlan=false;}
}
function formatValue(x,field,action,params){
 if(action==='fleet-control'&&typeof x==='string')return panelMessage(x);
 if(policyHook.handles(action)&&typeof x==='string')return panelMessage(x);
 if(action==='lan_access'&&(field.startsWith('Маршруты внешних адресов · ')||field.startsWith('Личные источники · '))&&['Как в режиме доступа','Не принимать'].includes(x))return uiText(x);
 if((field==='Резервный выход'||action==='site_route')&&x==='Выкл.')return uiText(x);
 if(action==='egress'&&['Как настроено в роутере','Основной провайдер — напрямую'].includes(x))return uiText(x);
 if(typeof x==='string'&&field.startsWith('Ограничения IPv4 · ')){
  return x.replace(/Все протоколы|Без ограничений|Пн|Вт|Ср|Чт|Пт|Сб|Вс/g,word=>panelMessage(word));
 }
 if(typeof x==='string'&&(['Действие','Доступ из LAN','Через Tailscale из остальных сегментов','Exit node прежней сети','Общий профиль AWG'].includes(field)||field.startsWith('Режим доступа · ')))return panelMessage(x);
 if(field==='Подключение Keenetic'&&x==='Отсутствует')return uiText(x);
 return Array.isArray(x)?x.join(', ')||uiText("Нет"):typeof x==='boolean'?x?uiText("Включено"):uiText("Выключено"):x??uiText("Нет")}
// A profile switch can sever the connection to the UI. Retire current
// dashboard requests and data immediately, then follow only the original job.
let profileJob=null;
function changesNetwork(action){
 return ['add_profile','switch_profile','login_profile','connect'].includes(action);
}
function networkIdentity(d){
 return JSON.stringify([d.tailscale.self?.ID,d.tailscale.prefs?.ControlURL]);
}
function clearNetworkView(){
 troublePanel.reset();
 $('.nav-group a[data-page="monitor"]')?.removeAttribute('data-alerts');
 topologyPanel.reset();
 pathChoicePanel.reset();
 automationPanel.reset();
 fleetPanel.reset();
 networkAdmin.reset();
 fileQueue.reset();
 if((actionEditor(pendingPlan?.action)||pendingPlan?.action?.startsWith('fleet-')||(pendingPlan?.action==='wake'&&pendingPlan.savedDraft?.editor))&&!$('#confirm-apply').disabled)$('#confirm').close();
 deviceEgress.reset();siteRoutes.reset();publicRoutes.reset();
 session={...session};
 data=activeDevice=lanDraft=refreshBusy=null;
 query='';wakePanel.reset();settingsEditors.clear();
 resetTraffic();panelMonitor.reset();serveTab='router';
 $('#device-dialog').close();
 $('#device-form').reset();
 $('#device-form').elements.url.placeholder='';
 $('#device-open').removeAttribute('href');
 $('#device-title').textContent=uiText("Устройство");
 $('#device-addresses').replaceChildren();
 $('#main').textContent=uiText("Загрузка…");
 showConnection(uiText("Подключение"),false);
}
async function showJob(id,savedDraft=null,action=null){
 const job={id,savedDraft,action};
 actionEditor(action)?.start(job);
 if(changesNetwork(action)){
  profileJob=job;
  clearNetworkView();
 }
 if(action==='native_create'){
  nativeJobId=id;
  const create=$('#native-form [type=submit]');if(create)create.disabled=true;
 }
 activeJob=job;
 $('#job-title').textContent=uiText("Выполнение");
 $('#job-state').textContent=uiText("Загрузка…");
 $('#job-state').className='status-badge';
 $('#job-output').textContent='';
 $('#job-result').textContent='';
 if(!$('#job-dialog').open)$('#job-dialog').showModal();
 await pollJob(job);
}
async function pollJob(job){
 const control=job.action==='fleet-control'?job.savedDraft?.editor:null;
 const native=job.action==='native_create';
 const reboot=job.action==='router_reboot';
 const hook=policyHook.handles(job.action)&&session.authenticated;
 const manager=actionEditor(job.action),egress=manager?.pending(job);
 const switching=profileJob===job;
 const clientUpdate=['update_client','update_awg','install_awg','awg','awg_rollback','restore_official'].includes(job.action)&&session.authenticated;
 if(job!==activeJob&&!native&&!clientUpdate&&!switching&&!egress&&!hook&&!control?.active())return;
 try{
  let j;
  try{
   j=await api('/api/jobs/'+job.id);
   delete job.reconnectUntil;
  }catch(error){
   // A transport change can disconnect this browser. Retry only the
   // read-only job status. Never resubmit the original apply request.
   if((!clientUpdate&&!switching)||!session.authenticated||(error.status&&![502,503,504].includes(error.status)))throw error;
   job.reconnectUntil??=Date.now()+90000;
   if(Date.now()>=job.reconnectUntil)throw error;
   if(job===activeJob&&$('#job-dialog').open){
    $('#job-state').textContent=uiText("Восстанавливаю связь с роутером…");
    $('#job-state').className='status-badge warn';
   }
   setTimeout(()=>pollJob(job),1500);
   return;
  }
  if(egress){
   if(!manager?.pending(job))return;
   if(!['running','done','error','interrupted'].includes(j?.state))throw Error(uiText("Результат пока неизвестен"));
   if(j.state!=='running')manager.finish();
  }
  if(switching){
   if(profileJob!==job)return;
   if(j.state!=='running')profileJob=null;
  }
  if(native&&j.state!=='running'&&nativeJobId===job.id)nativeJobId=null;
  const controlTrial=control?.active()&&j?.state==='done'&&j?.result?.pending;
  if(control){
   if(!['running','done','interrupted','error'].includes(j?.state))throw Error(uiText("Результат пока неизвестен"));
   if(j.state!=='running')control.finished(j);
  }
  if(job!==activeJob||!$('#job-dialog').open){
   if(control&&j.state==='running'&&control.active())setTimeout(()=>pollJob(job),1200);
   if(egress){
    if(j.state==='running')setTimeout(()=>pollJob(job),1200);
   }else if((switching||hook)&&session.authenticated){
    if(j.state==='running')setTimeout(()=>pollJob(job),1200);
    else await refresh(false,{});
   }else if(native&&session.authenticated){
    if(j.state==='running')setTimeout(()=>pollJob(job),1200);
    else await checkNativeConnection();
   }else if(clientUpdate&&session.authenticated){
    if(j.state==='running')setTimeout(()=>pollJob(job),1200);
    else{resetUpdateNotices();void loadUpdateNotices();if(job.action!=='update_client')void refresh(false,{updatedClient:true});}
   }
   return;
  }
  if(reboot&&!['running','done','error'].includes(j.state))throw Error(uiText("Результат пока неизвестен"));
  $('#job-title').textContent=panelMessage(j.label);
  const awaitingLogin=j.state==='done'&&j.result?.needs_login;
  const stateText=reboot&&j.state==='done'?uiText("Перезагрузка"):
   awaitingLogin?(j.result.needs_approval?uiText("Нужно одобрение"):uiText("Нужен вход")):
   {running:uiText("Выполняется"),done:uiText("Готово"),error:uiText("Ошибка"),interrupted:uiText("Прервано")}[j.state]||j.state;
  if($('#job-state').textContent!==stateText)$('#job-state').textContent=stateText;
  $('#job-state').className='status-badge '+(j.state==='done'&&!awaitingLogin?'good':j.state==='error'?'bad':'warn');
  const hookResult=hook||['Исправить обработчик','Восстановить из копии'].includes(j.label);
  $('#job-output').textContent=(j.log||[]).map(x=>new Date(x.at*1000).toLocaleTimeString(panelLocale)+'  '+(reboot||egress||hookResult?panelMessage(x.text):x.text)).join('\n')||uiText("Подготовка…");
  $('#job-result').textContent=panelMessage(j.error||j.result?.message)||'';
  if(hookResult&&j.state==='done'&&!j.error){
   $('#job-result').textContent=j.result?.state==='repaired'?uiText("Правила обновляются без ожидания Exit Node."):
    j.result?.state==='risk'?uiText("При обновлении правил старый обработчик 95 перезапускает S07 и ждёт Exit Node."):uiText("Результат пока неизвестен");
  }
  if(reboot&&j.state!=='running'){
   // A successful job only confirms dispatch. The router can go offline now.
   activeJob=null;
   return;
  }
  if(job.action==='wake'&&j.state==='done'&&j.result?.target)wakePanel.receipt(j.result.target,j.result.identity);
  if(job.action==='update_awg'&&j.state==='done'&&j.result?.version)$('#job-result').textContent='Tailscale-AWG '+j.result.version;
  if(j.result?.auth_url&&/^https:\/\//.test(j.result.auth_url)){
   const a=document.createElement('a');
   a.href=j.result.auth_url;a.target='_blank';a.rel='noopener noreferrer';
   a.textContent=uiText("Открыть страницу регистрации");
   $('#job-result').append(document.createElement('br'),a);
  }
  if(j.result?.panel_update){
   activeJob=null;
   $('#job-dialog').close();
   if(!panelUpdateTask)rememberUpdate({transaction:j.result.transaction,version:j.result.version,at:Date.now()});
   openUpdateStatus();
  }else if(j.state==='running')setTimeout(()=>pollJob(job),1200);
  else{
   activeJob=null;
   if(j.state==='done'&&j.result?.awg_trial){
    $('#job-dialog').close();
    renderAWGTrial(j.result.awg_trial);
    $('#awg-trial').scrollIntoView({block:'center'});
   }
   if(control){
    if(controlTrial)$('#job-dialog').close();
   }else if(!egress)await refresh(false,{savedDraft:j.state==='done'?job.savedDraft:null,updatedClient:clientUpdate});
  }
 }catch(e){
  control?.finished(null);
  if(manager?.pending(job))manager.finish();
  if(profileJob===job){profileJob=null;void refresh(false,{});}
  if(native&&nativeJobId===job.id){nativeJobId=null;void checkNativeConnection();}
  if(job===activeJob){
   if($('#job-dialog').open){
    if(reboot)$('#job-title').textContent=uiText("Перезагрузка роутера");
    $('#job-state').textContent=reboot||egress?uiText("Результат пока неизвестен"):uiText("Ошибка");
    $('#job-state').className=reboot?'status-badge warn':'status-badge bad';
    $('#job-result').textContent=reboot?uiText("Роутер не подтвердил команду перезагрузки. Проверьте его состояние перед повтором."):e.message;
   }else toast(e.message,true);
   activeJob=null;
  }
 }
}
function fields(form,names){const r={};for(const n of names){const x=form.elements[n];r[n]=x.type==='checkbox'?x.checked:x.value}return r}
// Keep independent settings drafts in this view only. In particular, do not
// serialize password, enrollment or file inputs into a generic form snapshot.
const settingsEditors=new Map();
function hasDrafts(){
 return !!lanDraft?.changed()||[...settingsEditors.values()].some(editor=>editor.changed());
}
function bindSettingsForm(form,names,action='settings',params=values=>values){
 const read=()=>fields(form,names);
 const snapshot=()=>JSON.stringify(read());
 let initial=snapshot();
 const notice=document.createElement('div'), label=document.createElement('span'), undo=document.createElement('button');
 notice.className='draft-actions';
 notice.hidden=true;
 label.textContent=uiText("Изменения не сохранены");
 undo.type='button';undo.className='text-link';undo.textContent=uiText("Отменить изменения");
 notice.append(label,undo);
 form.append(notice);
 const changed=()=>form.isConnected&&initial!==snapshot();
 const paint=()=>{notice.hidden=!changed();};
 const editor={snapshot,changed,saved(value){initial=value;paint();}};
 settingsEditors.set(form.id,editor);
 form.addEventListener('input',paint);
 form.addEventListener('change',paint);
 undo.onclick=()=>{
  for(const [name,value] of Object.entries(JSON.parse(initial))){
   const input=form.elements[name];
   if(input.type==='checkbox')input.checked=value;else input.value=value;
  }
  paint();form.elements[names[0]].focus();
 };
 form.onsubmit=event=>{
  event.preventDefault();
  const values=read();
  const request=form.id==='routes-form'?publicRoutes.manualParams(values,form):params(values);
  if(request)return plan(action,request,undefined,editor);
 };
}
function bindView(){
 if(page==='overview')systemDashboard.bind();
 const refreshButton=$('#refresh');
 if(refreshButton)refreshButton.onclick=refreshOverview;
 settingsEditors.clear();const root=$('#main');const notices=$('#update-notices',root);if(notices)notices.onclick=onUpdateNoticeClick;$$('[data-action]',root).forEach(b=>b.onclick=()=>plan(b.dataset.action));$$('[data-exit]',root).forEach(b=>b.onclick=()=>plan('settings',{exit_node:b.dataset.exit}));$$('[data-diag]',root).forEach(b=>b.onclick=()=>diagnose(b.dataset.diag));$$('[data-job]',root).forEach(b=>b.onclick=()=>showJob(b.dataset.job));
 bindPeerActions(root);
const forms={'exit-options':['allow_lan'],'advertise-form':['advertise_exit'],'accept-routes-form':['accept_routes'],'route-options':['snat','stateful'],'dns-form':['accept_dns','shields_up'],'advanced-form':['hostname','netfilter','ssh','webclient']};forms['routes-form']=['routes'];
for(const [id,names] of Object.entries(forms)){
 const form=$('#'+id);if(form)bindSettingsForm(form,names);
}
if($('#ping-form'))$('#ping-form').onsubmit=e=>{e.preventDefault();diagnose(e.target.elements.kind.value,e.target.elements.target.value)};
if($('#connect-form'))$('#connect-form').onsubmit=e=>{e.preventDefault();const f=e.target,params=fields(f,['server','hostname','auth_key']);plan('connect',params);f.elements.auth_key.value=''};
if(page==='routes'||page==='publish')publicRoutes.bind();
if(page==='peers')wakePanel.bind();
if(page==='exit'){exitFailover.bind();deviceEgress.bind();siteRoutes.bind()}
if($('#peer-search'))bindPeerSearch($('#peer-search'));
if($('#load-logs')){$('#load-logs').onclick=loadLogs;$('#log-kind').onchange=loadLogs}
if($('#create-backup'))bindBackups();
if($('#check-health')){$('#check-health').onclick=loadHealth;policyHook.bind();troublePanel.bind()}
if(page==='admin'){networkAdmin.bind();deploymentPanel.bind()}
if($('#profiles'))networkProfiles.bind();
if($('#routing'))routeMap.bind();
if($('#awg-section'))void loadAWG();
if($('#check-panel-update')){$('#check-panel-update').onclick=checkPanelUpdate;loadPanelUpdateStatus()}
if($('#check-update'))$('#check-update').onclick=checkUpdate;
if($('#purge-plan')){$('#purge-plan').onclick=async()=>{try{const p=await api('/api/uninstall-plan');$('#purge-output').hidden=false;$('#purge-output').textContent=JSON.stringify({...p,scope:uiText(p.scope),server_record:uiText(p.server_record),external_archives:uiText(p.external_archives)},null,2)}catch(e){toast(e.message,true)}}}}
async function diagnose(kind,target=''){try{const j=await api('/api/diagnostics',{kind,target});await showJob(j.id)}catch(e){toast(e.message,true)}}
let logsRequest=0, backupsRequest=0, backupBusy=false;
async function loadLogs(){
 const output=$('#logs-output'), kind=$('#log-kind').value, request=++logsRequest;
 const current=()=>output.isConnected&&request===logsRequest;
 output.setAttribute('aria-busy','true');
 output.textContent=uiText("Загрузка…");
 try{
  const entries=await api('/api/logs?kind='+encodeURIComponent(kind));
  if(current())output.textContent=entries.map(x=>x.name+'\n'+x.text).join('\n\n')||uiText("Записей пока нет.");
 }catch(e){if(current())output.textContent=e.message}
 finally{if(current())output.removeAttribute('aria-busy')}
}
function syncBackupButtons(){
 for(const button of $$('#create-backup,#import-backup,#backup-list button'))button.disabled=backupBusy;
}
async function changeBackups(write,message){
 if(backupBusy)return;
 backupBusy=true;syncBackupButtons();
 try{
  await write();
  if(!session.authenticated)return;
  if(message)toast(message);
  await loadBackups();
 }catch(e){if(session.authenticated)toast(e.message,true)}
 finally{backupBusy=false;syncBackupButtons()}
}
function bindBackups(){
 backupStorePanel.bind();rescueGuide.bind();
 const input=$('#backup-file');
 syncBackupButtons();
 $('#create-backup').onclick=()=>changeBackups(()=>api('/api/backups',{}),uiText("Настройки сохранены"));
 $('#import-backup').onclick=()=>input.click();
 input.onchange=()=>{
  const file=input.files[0];input.value='';
  if(!file)return;
  void changeBackups(async()=>{
   if(file.size>1024*1024)throw Error(uiText("Файл слишком большой"));
   const backup=JSON.parse(await file.text());
   if(!input.isConnected||!session.authenticated)throw Error(uiText("Импорт отменён."));
   await api('/api/backups/import',{backup});
  },uiText("Копия импортирована. Для применения выберите «Восстановить»."));
 };
}
function backupRow(b){
 const id=typeof b?.id==='string'&&/^[a-f0-9]{24}$/.test(b.id)?b.id:'';
 const dateCell=`<td role="cell" class="backup-date">${E(date(Number(b?.created_at)))}</td>`;
 if(!id||b.damaged||!b.settings||typeof b.settings!=='object'||Array.isArray(b.settings)){
  return `<tr role="row">${dateCell}<td role="cell" class="backup-name"><span class="status-badge warn">${uiText("Не удалось прочитать копию настроек")}</span>${id?`<small>${E(id)}</small>`:''}</td><td role="cell">—</td></tr>`;
 }
 const name=typeof b.settings.hostname==='string'&&b.settings.hostname||uiText("Настройки клиента");
 return `<tr role="row">${dateCell}<td role="cell" class="backup-name">${E(name)}</td>
  <td role="cell" class="backup-actions"><div class="actions">
   <a href="/api/backups/${id}" download>${uiText("Скачать")}</a>
   <button class="text-link" data-restore="${id}">${uiText("Восстановить")}</button>
   <button class="text-link" data-delete="${id}">${uiText("Удалить")}</button>
  </div></td></tr>`;
}
async function loadBackups(pageNumber=1){
 const root=$('#backup-list');
 if(!root)return;
 const request=++backupsRequest;
 const current=()=>root.isConnected&&request===backupsRequest;
 try{
  const result=await api('/api/backups?page='+pageNumber);
  if(!current())return;
  const list=Array.isArray(result)?result:result.items;
  backupStorePanel.local(list);
  const {page=1,pages=1}=result;
  const pager=pages>1?`<div class="form-actions">
   ${page>1?`<button data-backup-page="${page-1}">${uiText("Назад")}</button>`:''}
   <span role="status">${E(page)} / ${E(pages)}</span>
   ${page<pages?`<button data-backup-page="${+page+1}">${uiText("Далее")}</button>`:''}
  </div>`:'';
  root.innerHTML=list.length?`<table class="table backup-table" role="table"><thead role="rowgroup"><tr role="row"><th role="columnheader" scope="col">${uiText("Создана")}</th><th role="columnheader" scope="col">${uiText("Копия настроек")}</th><th role="columnheader" scope="col">${uiText("Действия")}</th></tr></thead><tbody role="rowgroup">${list.map(backupRow).join('')}</tbody></table>${pager}`:`<div class="empty">${uiText("Сохранённых копий пока нет.")}</div>`;
  $$('[data-backup-page]',root).forEach(b=>b.onclick=()=>loadBackups(Number(b.dataset.backupPage)));
  $$('[data-restore]',root).forEach(b=>b.onclick=()=>plan('restore',{backup:b.dataset.restore}));
  $$('[data-delete]',root).forEach(b=>b.onclick=()=>{
   if(window.confirm(uiText("Удалить выбранную копию настроек?")))void changeBackups(()=>api('/api/backups/delete',{backup:b.dataset.delete}));
  });
  syncBackupButtons();
 }catch(e){if(current())root.textContent=e.message}
}
async function checkUpdate(){
 const button=$('#check-update'),note=$('#update-info');
 const awg=data.client_channel==='awg';
 button.disabled=true;note.textContent=awg?uiText("Проверяю выпуски Tailscale-AWG на GitHub…"):uiText("Проверяю официальный каталог…");
 try{
  const result=await api('/api/updates');
  if(!note.isConnected)return;
  if(awg!==(result.channel==='awg'))throw Error(uiText("Канал клиента изменился. Обновите страницу."));
  if(awg){
   if((result.status&&result.status!=='ok')||!validAWGTag(result.current)||!validAWGTag(result.latest)||result.current!==data.client_release)throw Error(uiText("Не удалось проверить версию"));
   const info={...result,status:'ok'};
   if(updateNotices)updateNotices.client=info;
   showAWGRelease(note,info);
   if(result.available&&!result.blocked&&result.current!==result.latest)await plan('update_awg');
   return;
  }
  note.textContent=result.available?`${uiText("Доступно обновление или восстановление клиента до")} ${result.latest}.`:`${uiText("Установлен актуальный стабильный клиент")} ${result.current}.`;
  if(result.available)await plan('update_client');
 }catch(e){if(note.isConnected){
  note.textContent=e.message;
  if(awg){
   button.textContent=uiText("Проверить обновления");
   $('#awg-comparison')?.replaceChildren();
  }
  toast(e.message,true);
 }}
 finally{button.disabled=false;}
}
function showLogin(guest=null){
 if(typeof cloudPanel!=='undefined')cloudPanel.reset();
 if(page==='serve')cancelServeRead();
 networkAdmin.reset();
 // Login and first setup both need the fresh guest session. On logout
 // or a failed session load, discard the previous session immediately.
 session=guest||{configured:session.configured,authenticated:false};
 panelFavorites.reset();systemDashboard.reset();
 deviceEgress.reset();siteRoutes.reset();publicRoutes.reset();
 clearInterval(awgTrialTimer);
 data=activeDevice=activeJob=pendingPlan=lanDraft=profileJob=null;resetTraffic();panelMonitor.reset();serveTab='router';
 query='';wakePanel.reset();settingsEditors.clear();
 topologyPanel.reset();
 pathChoicePanel.reset();
 automationPanel.reset();
 fleetPanel.reset();
 fileQueue.reset();
 for(const dialog of $$('dialog[open]:not(#panel-update-dialog)'))dialog.close();
 $('#device-form').reset();
 $('#device-form').elements.url.placeholder='';
 $('#device-open').removeAttribute('href');
 $('#device-title').textContent=uiText("Устройство");
 for(const id of ['main','toasts','device-addresses','device-error','confirm-changes','confirm-description','confirm-commands','confirm-error','job-output','job-result','awg-trial']){
  $('#'+id).replaceChildren();
 }
 $('#awg-trial').hidden=true;
 $('#connection-warning').hidden=true;
 lastUpdateText='';
 resetUpdateNotices();mobileMenu(false);
 $('#app').hidden=true;$('#login-screen').hidden=false;
}
let booting=null;
function boot(){if(booting)return booting;booting=loadSession().finally(()=>{booting=null});return booting}
async function loadSession(){
 try{
  session=await api('/api/session');
  observeLatestUpdate(session.panel_update,session.version);
  if(session.authenticated){
   $('#login-help').close();
   $('#login-screen').hidden=true;
   $('#app').hidden=false;
   data=await api('/api/dashboard');lastDashboard=performance.now();panelMonitor.observe(data);sampleTraffic(data);
   renderConnectionStatus();void loadUpdateNotices();
   await render();
   const trial=new URLSearchParams(location.hash.slice(1)).get('port-confirm');
   if(trial)await showPortTrial(trial);
   return;
  }
  showLogin(session);
  const first=!session.configured,f=$('#login-form');
  const code=f.elements.otp;
  code.hidden=true;code.required=false;code.value='';
  code.placeholder=panelLanguage==='en'?'Authenticator code':'Код из приложения';
  code.setAttribute('aria-label',code.placeholder);
  $('#password-confirm-label').hidden=!first;
  f.elements.password_confirm.required=first;
  f.elements.password.minLength=first?6:0;
  f.elements.password.autocomplete=first?'new-password':'current-password';
  f.elements.username.autocomplete=first?'off':'username';
  if(first){f.reset();f.elements.username.value='';f.elements.password.value='';f.elements.password_confirm.value=''}
  $('#login-title').textContent=first?uiText("Создание учётной записи"):uiText("Вход в веб-конфигуратор");
  $('#login-description').hidden=!first;
  $('#login-form button[type=submit]').textContent=first?uiText("Создать учётную запись"):uiText("Войти");
  $('#login-hint').hidden=!first;
  $('#login-hint').textContent=first?uiText("Задайте логин и дважды введите пароль — от 6 знаков, в том числе только цифры."):'';
  $('#login-recovery').hidden=first;
 }catch(e){showLogin();$('#login-error').textContent=e.message}
}
function initLoginHelp(){
 const dialog=$('#login-help'),copy=$('#login-copy-command'),feedback=$('#login-copy-status');
 const recovery=$('#login-recovery'),support=$('#login-support');
 let revision=0;
 function open(reset){
  revision++;
  $('#login-help-title').textContent=reset?uiText("Сброс пароля панели"):support.textContent;
  $('#login-reset-help').hidden=!reset;
  $('#login-support-help').hidden=reset;
  $('#login-help-version').textContent=session.version?'TailscaleKeen '+session.version:'TailscaleKeen';
  feedback.textContent='';
  dialog.showModal();
 }
 $('#login-guide').href='https://github.com/Zhanchuraev/TailscaleKeen/blob/main/'+(panelLanguage==='ru'?'README.ru.md':'README.md');
 for(const link of $$('.support-links a'))link.insertAdjacentHTML('beforeend',icon(link.protocol==='mailto:'?'mail':'external'));
 recovery.onclick=()=>open(true);
 support.onclick=$('#appearance-support').onclick=()=>open(false);
 $('#login-help-close').innerHTML=icon('close');
 $('#login-help-close').onclick=()=>dialog.close();
 $('span',copy).innerHTML=icon('copy');
 copy.onclick=async()=>{
  const id=++revision,command=$('#login-command'),text=command.textContent;
  const current=()=>dialog.open&&revision===id;
  feedback.textContent='';
  let copied=false;
  if(window.isSecureContext&&navigator.clipboard?.writeText){
   try{await navigator.clipboard.writeText(text);copied=true}catch{}
  }
  if(!current())return;
  if(!copied){
   // The router normally serves HTTP, where the async clipboard API is unavailable.
   try{copySelection(text,command);copied=true}catch{}
  }
  feedback.classList.toggle('error',!copied);
  feedback.textContent=copied?uiText("Команда скопирована"):uiText("Скопируйте команду вручную.");
 };
}
initLoginHelp();
const loginForm=$('#login-form');
function showPassword(show){
 loginForm.elements.password.type=show?'text':'password';
 const button=$('#show-password');
 button.setAttribute('aria-pressed',String(show));
 button.innerHTML=icon(show?'eye':'eyeOff');
 button.title=show?uiText("Скрыть пароль"):uiText("Показать пароль");
}
loginForm.oninput=event=>{
 if(event.target===loginForm.elements.username){
  const otp=loginForm.elements.otp;
  otp.hidden=true;otp.required=false;otp.value='';
 }
 loginForm.elements.password_confirm.removeAttribute('aria-invalid');
 loginForm.elements.password_confirm.removeAttribute('aria-describedby');
 $('#login-error').textContent='';
};
loginForm.onsubmit=async event=>{
 event.preventDefault();
 const button=loginForm.querySelector('[type=submit]'), error=$('#login-error');
 const {password,password_confirm:confirmation}=loginForm.elements;
 if(button.disabled)return;
 error.textContent='';
 if(!session.csrf){
  // If the guest session is still loading, wait for the form to be
  // ready. Never submit credentials against an unknown session.
  button.disabled=true;
  try{await boot()}finally{button.disabled=false}
  return;
 }
 if(!session.configured&&password.value!==confirmation.value){
  error.textContent=uiText("Пароли не совпадают.");
  confirmation.setAttribute('aria-invalid','true');
  confirmation.setAttribute('aria-describedby','login-error');
  confirmation.focus();
  return;
 }
 button.disabled=true;
 try{
  const result=await api(session.configured?'/api/login':'/api/setup',fields(loginForm,session.configured?(loginForm.elements.otp.hidden?['username','password']:['username','password','otp']):['username','password','password_confirm']));
  session={...session,...result,configured:true};
  loginForm.reset();
  showPassword(false);
  await boot();
 }catch(e){
  const otp=loginForm.elements.otp;
  if(e.otp){otp.hidden=false;otp.required=true}
  if(!otp.hidden){otp.value='';otp.focus()}
  error.textContent=e.otp&&panelLanguage==='en'?'Enter the six-digit code from your authenticator.':e.message;
 }
 finally{button.disabled=false}
};
$('#logout').onclick=async()=>{
 networkAdmin.reset();
 $('#appearance-error').textContent='';
 try{await api('/api/logout',{});showLogin();await boot()}
 catch(e){if(session.authenticated&&page==='admin')networkAdmin.bind();if($('#appearance').open)$('#appearance-error').textContent=e.message;else toast(e.message,true)}
};
$('#confirm-apply').onclick=async()=>{
 const button=$('#confirm-apply'), preview=pendingPlan;
 if(!preview||button.disabled)return;
 const reboot=preview.action==='router_reboot';
 const egress=actionEditor(preview.action);
 if((egress||preview.action?.startsWith('fleet-')||preview.action==='wake'||preview.action==='lan_access'||preview.action==='egress')&&preview.savedDraft?.editor&&preview.savedDraft.editor.snapshot()!==preview.savedDraft.snapshot){
  $('#confirm').close();
  toast(uiText("Настройки изменились. Проверьте их ещё раз."),true);
  return;
 }
 $('#confirm-error').textContent='';
 button.disabled=true;
 try{
  if(preview.update){
   if(panelUpdateTask){$('#confirm').close();openUpdateStatus();return;}
   pendingPlan=null;
   $('#confirm').close();
   await applyPanelUpdate(preview);
   return;
  }
  if(reboot)$('#router-reboot').dataset.rebootUntil=String(Date.now()+60000);
  const control=preview.action==='fleet-control'?preview.savedDraft?.editor:null;
  control?.started();
  const job=await api('/api/actions/apply',{plan_id:preview.id});
  if(pendingPlan!==preview||!session.authenticated)return;
  if((reboot||egress||control||policyHook.handles(preview.action))&&!job?.id)throw Error(uiText("Результат пока неизвестен"));
  pendingPlan=null;
  $('#confirm').close();
  await showJob(job.id,preview.savedDraft,preview.action);
 }catch(e){
  if(reboot&&pendingPlan===preview){
   // A dropped apply response may mean the reboot already started.
   pendingPlan=null;
   button.hidden=true;
   const uncertain=!e.status||e.status>=500;
   if(!uncertain)delete $('#router-reboot').dataset.rebootUntil;
   $('#confirm-error').textContent=uncertain?uiText("Результат пока неизвестен")+'. '+uiText("Роутер не подтвердил команду перезагрузки. Проверьте его состояние перед повтором."):e.message;
   $('#confirm .dialog-actions [value=cancel]').textContent=uiText("Закрыть");
   $('#confirm .dialog-actions [value=cancel]').focus();
   return;
  }
  if((egress||policyHook.handles(preview.action)||['wake','exit_failover','fleet-access','fleet-wake','fleet-run','fleet-schedule','fleet-control'].includes(preview.action))&&pendingPlan===preview){
    if(preview.action==='fleet-control')preview.savedDraft?.editor?.finished(null);
    if(egress)void egress.load();
    if(policyHook.handles(preview.action))void policyHook.recheck();
    if(preview.action==='exit_failover')void refresh();
   pendingPlan=null;
   button.hidden=true;
   $('#confirm-error').textContent=(!e.status||e.status>=500?uiText("Результат пока неизвестен")+'. ':'')+e.message;
   return;
  }
  if(changesNetwork(preview.action)&&pendingPlan===preview&&session.authenticated&&(!e.status||e.status>=500)){
   // The server might already be switching. Read state instead of applying twice.
   pendingPlan=null;
   button.hidden=true;
   $('#confirm-error').textContent=uiText("Результат пока неизвестен")+'. '+e.message;
   clearNetworkView();
   void refresh(false,{});
   return;
  }
  if($('#confirm').open)$('#confirm-error').textContent=e.message;
  else toast(e.message,true);
 }finally{button.disabled=false;}
};
for(const type of ['cancel','submit'])$('#confirm').addEventListener(type,event=>{
 if($('#confirm-apply').disabled)event.preventDefault();
});
$('#confirm').addEventListener('close',()=>{
 const old=pendingPlan;pendingPlan=null;old?.restoreDraft?.();
 if(!old)return;
 api('/api/actions/cancel',{plan_id:old.id}).catch(error=>toast(error.message,true));
 if(policyHook.handles(old.action))void policyHook.recheck();
});
$('#job-close').onclick=()=>$('#job-dialog').close();
$('#job-dialog').addEventListener('close',()=>{if(!$('#job-dialog').open)activeJob=null;});
async function refreshOverview(event){
 const button=event.currentTarget;
 if(button.getAttribute('aria-busy')==='true')return;
 button.setAttribute('aria-busy','true');
 button.setAttribute('aria-disabled','true');
 try{await refresh(true)}
 finally{button.removeAttribute('aria-busy');button.removeAttribute('aria-disabled')}
}
$('.skip-link').onclick=event=>{
 event.preventDefault();
 $('#main').focus();
};
const narrowNav=matchMedia('(max-width:760px)');
const sidebar=$('.sidebar'), menuButton=$('#menu');
const currentNavLink=()=>$('#nav [aria-current="page"]')||$('#nav a');
// Opening a group from the rail leaves the saved sidebar width untouched.
let railOpener=null;
function peekGroup(button){
 railOpener=button;
 document.documentElement.classList.add('menu-peek');
 collapseMenu(false,false);
 mobileMenu(true);
}
function mobileMenu(open){
 const active=document.activeElement;
 const wasOpen=sidebar.classList.contains('open');
 open=open&&(narrowNav.matches||!!railOpener);
 const restore=railOpener;
 if(!open&&railOpener){
  railOpener=null;
  document.documentElement.classList.remove('menu-peek');
  collapseMenu(true,false);
 }
 sidebar.classList.toggle('open',open);
 sidebar.inert=narrowNav.matches&&!open;
 const mobileOpen=open&&narrowNav.matches;
 menuButton.setAttribute('aria-expanded',String(mobileOpen));
 menuButton.setAttribute('aria-label',uiText(mobileOpen?'Закрыть меню':'Открыть меню'));
 menuButton.innerHTML=icon(mobileOpen?'close':'menu');
 $('#menu-scrim').hidden=!open;
 document.body.classList.toggle('mobile-nav-open',open);
 for(const region of $$('.skip-link, .topbar > :not(#menu), .workspace > :not(.topbar)')) region.inert=open;
 if(open&&railOpener)return; // The selected group will place focus on its own link.
 if(open){
  const link=currentNavLink();
  revealNavLink(link);
  link.focus();
 }
 else if(narrowNav.matches&&(wasOpen||sidebar.contains(active))) menuButton.focus();
 else if(restore?.isConnected)restore.focus();
 else if(!narrowNav.matches&&(active===menuButton||wasOpen&&document.documentElement.classList.contains('menu-collapsed'))){
  const link=currentNavLink();
  (link.getClientRects().length?link:link.parentElement.querySelector('.rail-group')).focus();
 }
}
narrowNav.addEventListener('change',()=>mobileMenu(false));
menuButton.onclick=()=>mobileMenu(!sidebar.classList.contains('open'));
$('#menu-scrim').onclick=()=>mobileMenu(false);
// These are toggle buttons. Arrow navigation must not apply a change,
// open a dialog or discard an unsaved draft. Enter and Space activate.
$('#main').addEventListener('keydown',event=>{
 if(event.defaultPrevented||event.ctrlKey||event.metaKey||event.altKey||event.shiftKey)return;
 const button=event.target.closest('.serve-tabs>button,.mon-tabs>button');
 if(!button||!['ArrowLeft','ArrowRight','Home','End'].includes(event.key))return;
 const buttons=Array.from(button.parentElement.children).filter(el=>el.matches('button:enabled')&&el.getClientRects().length);
 const index=buttons.indexOf(button);
 if(index<0)return;
 const delta=event.key==='ArrowRight'?1:-1;
 const next=event.key==='Home'?0:event.key==='End'?buttons.length-1:(index+delta+buttons.length)%buttons.length;
 event.preventDefault();
 buttons[next].focus();
});
$('#nav').addEventListener('click',event=>{
 const link=event.target.closest('a');
 if(link&&link===currentNavLink()&&sidebar.classList.contains('open')){
  mobileMenu(false);
  $('#main').focus();
 }
});
document.addEventListener('keydown',event=>{
 if(!sidebar.classList.contains('open')||document.querySelector('dialog[open]'))return;
 if(event.key==='Escape'){event.preventDefault();mobileMenu(false);return}
 if(event.key!=='Tab')return;
 const visible=$$('#nav a,#nav button').filter(el=>el.getClientRects().length);
 const first=visible[0],last=visible.at(-1);
 if(railOpener){
  const close=$('#collapse-menu');
  if(event.shiftKey&&document.activeElement===first){event.preventDefault();close.focus()}
  else if(!event.shiftKey&&document.activeElement===close){event.preventDefault();first.focus()}
  return;
 }
 if((event.shiftKey&&document.activeElement===first)||(!event.shiftKey&&document.activeElement===last)){
  event.preventDefault();menuButton.focus();
 }else if(document.activeElement===menuButton){
  event.preventDefault();(event.shiftKey?last:first).focus();
 }
});
mobileMenu(false);
const preferredTheme=matchMedia('(prefers-color-scheme: dark)');
function applyTheme(mode){if(!['auto','light','dark'].includes(mode))mode='auto';document.documentElement.dataset.theme=mode==='auto'?(preferredTheme.matches?'dark':'light'):mode;$('#theme-mode').value=mode;localStorage.setItem('ts-panel-theme',mode)}
applyTheme(localStorage.getItem('ts-panel-theme')||'auto');preferredTheme.addEventListener('change',()=>{if($('#theme-mode').value==='auto')applyTheme('auto')});
function routerWebURL(path){
 return location.protocol+'//'+location.hostname+path;
}
function initAppearance(){
 const drawer=$('#appearance');
 $('#theme-mode').onchange=e=>applyTheme(e.target.value);
 for(const link of $$('[data-keenetic-path]',drawer))link.href=routerWebURL(link.dataset.keeneticPath);
 $('#theme').onclick=()=>{
  $('#appearance-error').textContent='';
  drawer.showModal();
  drawer.scrollTop=0;
 };
 $('#appearance-close').onclick=()=>drawer.close();
 $('#appearance-search').onclick=()=>{
  drawer.close();
  $('#settings-search-open').click();
 };
 drawer.addEventListener('click',event=>{
  if(event.target===drawer&&event.clientX<drawer.getBoundingClientRect().left)drawer.close();
 });
 $('#router-reboot').onclick=()=>{
  drawer.close();
  void plan('router_reboot');
 };
}
initAppearance();
function revealNavLink(link){
 const group=link.closest('.nav-group');
 if(group?.classList.contains('folded'))setNavFold(group,false);
}
function setNavFold(group,folded){
 group.classList.toggle('folded',folded);
 const button=$('.rail-group',group);
 if(button)button.setAttribute('aria-expanded',String(!folded&&!isNavRail()));
}
function isNavRail(){return !narrowNav.matches&&document.documentElement.classList.contains('menu-collapsed')}
function syncNavGroups(){
 for(const group of $$('.nav-group'))setNavFold(group,group.classList.contains('folded'));
}
narrowNav.addEventListener('change',syncNavGroups);
function collapseMenu(collapsed,save=true){
 document.documentElement.classList.toggle('menu-collapsed',collapsed);
 $('#collapse-menu').setAttribute('aria-expanded',String(!collapsed));
 $('#collapse-menu').setAttribute('aria-label',collapsed?uiText("Показывать меню"):uiText("Скрывать меню"));
 if(save)localStorage.setItem('ts-panel-menu-collapsed',String(collapsed));
 syncNavGroups();
}
collapseMenu(localStorage.getItem('ts-panel-menu-collapsed')==='true',false);
$('#collapse-menu').onclick=()=>railOpener?mobileMenu(false):collapseMenu(!isNavRail());
$$('.nav-group-title').forEach(title=>{
 const button=document.createElement('button');
 button.type='button';
 button.className='rail-group';
 button.title=title.textContent.trim();
 button.setAttribute('aria-label',button.title);
 const group=title.parentElement,links=$$('a',group);
 const key='ts-panel-nav-'+links[0].dataset.page;
 button.setAttribute('aria-controls',links.map(link=>link.id='nav-'+link.dataset.page).join(' '));
 button.onclick=()=>{
  if(isNavRail()){
   peekGroup(button);
   setNavFold(group,false);
   (group.querySelector('a[aria-current="page"]')||links.find(a=>!a.matches('.nav-hidden,.nav-expert,[hidden]')))?.focus();
  }else setNavFold(group,!group.classList.contains('folded'));
  localStorage.setItem(key,group.classList.contains('folded')?'closed':'open');
 };
 title.append(button);
 setNavFold(group,localStorage.getItem(key)==='closed');
});
const settingsSearch=initSettingsSearch();
window.addEventListener('hashchange',()=>{
 const target=settingsSearch.takeTarget();
 if(hasDrafts()&&!window.confirm(lanDraft?uiText("Покинуть раздел и сбросить несохранённые правила доступа?"):uiText("Покинуть раздел и сбросить несохранённые изменения?"))){
  history.replaceState(history.state,'','#'+page);
  return;
 }
 const fromNav=sidebar.classList.contains('open')||sidebar.contains(document.activeElement);
 mobileMenu(false);
 render();
 if(target&&data&&target.page===page)settingsSearch.focusTarget(target);
 else if(fromNav&&data) $('#main').focus();
 catchUpDashboard();
});
window.addEventListener('beforeunload',event=>{
 if(!panelLanguageReload&&hasDrafts()){event.preventDefault();event.returnValue=true;}
});
// Only slow down background reads in editors. Monitoring, network changes,
// job completion and explicit refreshes keep their own update paths.
const editorPages=new Set(['system','routes','publish','logs','backups','files','cloud','serve','admin','native']);
let lastDashboard=0,editorTicks=0;
function catchUpDashboard(){
 editorTicks=0;
 if(data&&!document.hidden&&performance.now()-lastDashboard>=5000)void refresh(false);
}
document.addEventListener('visibilitychange',catchUpDashboard);
setInterval(()=>{
 if(document.hidden||!session.authenticated||refreshBusy)return;
 if(!data){editorTicks=0;void refresh(false);return}
 const ts=data.tailscale;
 const slow=editorPages.has(page)&&!profileJob&&!activeJob&&!pendingPlan&&!data.awg_trial&&
  ts.backend_state==='Running'&&ts.online&&$('#connection-warning').hidden;
 if(slow&&editorTicks>0){editorTicks--;return}
 editorTicks=slow?2:0;
 void refresh(false);
},5000);
boot();

// Sidebar glyphs use a 24-unit grid. Toolbar glyphs use a 20-unit grid so
// their strokes stay on whole pixels at the native toolbar size.
function icon(name,sidebar=false){
 const gear='M8 0h4l.6 2.5 2 1.15 2.5-.6 2 3.5-1.9 1.9v3.1l1.9 1.9-2 3.5-2.5-.6-2 1.15L12 20H8l-.6-2.5-2-1.15-2.5.6-2-3.5 1.9-1.9v-3.1L.9 6.55l2-3.5 2.5.6 2-1.15Z';
 const glyphs={
  monitor:'<path fill="currentColor" stroke="none" d="M2 2h9v11H2zM13 2h9v7h-9zM2 15h9v7H2zM13 11h9v11h-9z"/>',
  globe:'<circle cx="12" cy="12" r="10"/><ellipse cx="12" cy="12" rx="4" ry="10"/><path d="M3 9h18M3 15h18"/>',
  lan:'<path d="M8 2h8v6H8zM2 16h7v6H2zM15 16h7v6h-7zM12 8v4M5.5 16v-4h13v4"/>',
  shield:'<path d="M12 2 21 5.5V11c0 5.3-4.1 9-9 11-4.9-2-9-5.7-9-11V5.5Z"/>',
  settings:sidebar?
   `<g transform="translate(2 2)"><path d="${gear}"/><circle cx="10" cy="10" r="3.5"/></g>`:
   `<path fill="currentColor" stroke="none" fill-rule="evenodd" d="${gear}M6.6 10a3.4 3.4 0 1 0 6.8 0 3.4 3.4 0 1 0-6.8 0Z"/>`,
  search:'<circle cx="8.5" cy="8.5" r="6.5"/><path d="m13.2 13.2 5 5"/>',
  menu:'<path d="M1 4h18M1 10h18M1 16h18" stroke-linecap="butt"/>',
  close:'<path d="M4 4l12 12M16 4 4 16"/>',
  arrow:'<path d="M8 4 2 10l6 6M2 10h16"/>',
  refresh:'<path d="M17 8a7 7 0 1 0-.8 6M17 2v6h-6"/>',
  mail:'<rect x="2" y="4" width="20" height="16" rx="1"/><path d="m3 5 9 8 9-8"/>',
  copy:'<rect x="8" y="6" width="12" height="16" rx="1"/><path d="M16 2H4v16"/>',
  wifi:'<path d="M2 8a16 16 0 0 1 20 0M5 12a11 11 0 0 1 14 0M8 16a6 6 0 0 1 8 0"/><circle cx="12" cy="20" r="1.5" fill="currentColor" stroke="none"/>',
  devices:'<path d="M12 15H2V4h16v1M9 15v4M5 19h7"/><rect x="15" y="8" width="7" height="13" rx="1"/>',
  external:'<path d="M13 3h8v8M21 3 10 14M9 4H3v17h17v-6"/>',
  edit:'<path d="m16 3 5 5L8 21H3v-5ZM13 6l5 5"/>',
  pulse:'<path d="M2 14h5l3-10 4 16 3-10 2 4h3"/>',
  theme:'<path fill="currentColor" stroke="none" d="M12 2a10 10 0 0 0 0 20z"/><circle cx="12" cy="12" r="10"/>',
  eyeOff:'<path fill="currentColor" stroke="none" fill-rule="evenodd" d="M1 12Q4.5 4 12 4T23 12Q19.5 20 12 20T1 12ZM7 12a5 5 0 1 0 10 0 5 5 0 1 0-10 0Z"/><circle cx="12" cy="12" r="2" fill="currentColor" stroke="none"/><path d="M3 21 21 3"/>',
  eye:'<path d="M2 12s3-7 10-7 10 7 10 7-3 7-10 7S2 12 2 12Z"/><circle cx="12" cy="12" r="3"/>',
  route:'<circle cx="5" cy="5" r="2"/><circle cx="19" cy="19" r="2"/><path d="M7 5h10a3.5 3.5 0 0 1 0 7H7a3.5 3.5 0 0 0 0 7h10"/>'
 };
 const size=!sidebar&&['settings','search','menu','close','arrow','refresh'].includes(name)?20:24;
 const shape=Object.hasOwn(glyphs,name)?glyphs[name]:glyphs.globe;
 return `<svg class="icon" width="${size}" height="${size}" viewBox="0 0 ${size} ${size}" aria-hidden="true" focusable="false"><g stroke-width="2">${shape}</g></svg>`;
}
function egressLabel(id,label){
 if(id==='system'||label==='Основной провайдер — напрямую')return uiText(label);
 return label;
}
async function loadEgress(){
 if(page==='publish'&&data.route_catalog)return;
 const root=$('#egress-section');
 if(!root)return;
 try{
  const {current,choices}=await api('/api/egress');
  if(!root?.isConnected)return;
  if(!current?.target||!Array.isArray(choices))throw Error(uiText("Роутер вернул неполный ответ. Проверьте соединение."));
  const known=choices.some(x=>x.id===current.target);
  const title=egressLabel(current.target,current.label||current.target);
  const external=page==='routes'||page==='publish';
  root.innerHTML=`<h3>${external?uiText("Выход для внешних адресов"):uiText("Через что раздавать интернет")}</h3>
   <p class="muted small">${uiText("Выбранная политика действует на все публичные маршруты и всех клиентов этого Exit Node. Локальные сети остаются доступны напрямую.")}</p>
   <form id="egress-form">
    <label>${uiText("Подключение или политика")}
     <select name="target" aria-label="${external?uiText("Выход для внешних адресов"):uiText("Выход для клиентов Exit node")}" aria-describedby="exit-provider-note">
      ${known?'':`<option selected disabled value="">${E(title)} ${uiText("— нет подключения")}</option>`}
      ${choices.map(x=>`<option value="${E(x.id)}" ${x.id===current.target?'selected':''} ${!x.available?'disabled':''}>${E(egressLabel(x.id,x.label))}${!x.available?` ${uiText("— нет подключения")}`:''}</option>`).join('')}
     </select>
    </label>
    <p class="egress-status">${uiText("Сейчас:")} ${E(title)}.</p>
    <p id="exit-provider-note" class="muted small" role="status"></p>
    <div class="form-actions"><button type="submit">${external?uiText("Применить политику"):uiText("Проверить и применить")}</button></div>
   </form>`;
  decorateFields(root);
  const form=$('#egress-form'),select=form.elements.target,submit=$('[type=submit]',form),note=$('#exit-provider-note');
  bindSettingsForm(form,['target'],'egress');
  const update=()=>{
   const option=choices.find(x=>x.id===select.value);
   submit.disabled=option?.available!==true;
   note.textContent=uiText("LAN и связь между устройствами Tailscale сохраняются. VPN выбирается через его политику Keenetic. При отказе выбранного выхода другой провайдер не используется. IPv6 без рабочего выхода блокируется.");
  };
  select.onchange=update;
  $('.draft-actions button',form).addEventListener('click',update);
  update();
 }catch(e){if(root?.isConnected){root.textContent=e.message}}
}
function openDevice(id){const peer=[data.tailscale.self,...data.tailscale.peers].find(n=>String(n.ID)===id);const card=data.devices?.[id];if(!peer||!card)return;activeDevice={id,revision:card.revision};$('#device-title').textContent=peer.HostName||peer.DNSName||uiText("Устройство");$('#device-addresses').textContent=(peer.TailscaleIPs||[]).join(' · ');if(peer===data.tailscale.self)$('#device-addresses').insertAdjacentHTML('beforeend',localThermalLabel());const f=$('#device-form');f.elements.notes.value=card.notes||'';f.elements.url.value=card.custom_url||'';f.elements.url.placeholder=card.url||'';$('#device-open').href=deviceURL({...peer,is_self:String(data.tailscale.self.ID)===id},card);$('#device-open').hidden=!$('#device-open').getAttribute('href');$('#device-error').textContent='';$('#device-dialog').showModal()}
$('#device-form').onsubmit=async e=>{
 e.preventDefault();
 if(!activeDevice)return;
 const device=activeDevice,f=e.target,b=f.querySelector('[type=submit]'),dialog=$('#device-dialog');
 b.disabled=true;
 $('#device-error').textContent='';
 try{
  const card=await api('/api/devices',{...device,notes:f.elements.notes.value,url:f.elements.url.value.trim()});
  if(!session.authenticated||!data)return;
  data.devices[device.id]=card;
  if(activeDevice===device&&dialog.open)dialog.close();
  if(!dialog.open&&!hasDrafts()&&['overview','peers'].includes(page))await render();
  toast(uiText("Карточка устройства сохранена"));
 }catch(err){
  if(activeDevice===device&&dialog.open)$('#device-error').textContent=err.message;
  else toast(err.message,true);
 }finally{b.disabled=false}
};
$('#device-close').onclick=()=>$('#device-dialog').close();
$('#theme').innerHTML=icon('settings');$$('[data-nav-icon]').forEach(e=>e.innerHTML=icon(e.dataset.navIcon,true));

function deviceURL(peer,card){return peer.is_self&&!card.custom_url?location.origin+'/':card.url||''}
function decorateFields(root){
 $$('label',root).forEach(label=>{if(label.classList.contains('outlined-field')||label.classList.contains('check-row'))return;const input=[...label.children].find(e=>e.matches('input:not([type=checkbox]),select,textarea'));if(!input)return;const caption=document.createElement('span');caption.className='field-caption';[...label.childNodes].filter(n=>n!==input&&!(n.nodeType===1&&n.matches('button'))).forEach(n=>caption.append(n));label.prepend(caption);label.classList.add('outlined-field')});
 $$('input[type=checkbox]',root).forEach(input=>input.setAttribute('role','switch'));
}
decorateFields(document);
$$('[data-ui-icon]').forEach(e=>e.innerHTML=icon(e.dataset.uiIcon));
$$('.dialog-head .icon-button').forEach(e=>e.innerHTML=icon('close'));
showPassword(false);
$('#show-password').onclick=()=>showPassword(loginForm.elements.password.type==='password');

function panelAccessView(){return `<div class="keyline"></div><div class="split"><section class="surface"><h2>${uiText("Учётная запись панели")}</h2><p class="muted small">${uiText("Отдельные логин и пароль TailscaleKeen. После сохранения другие сеансы будут завершены.")}</p><form id="account-form"><label>${uiText("Логин")}<input name="username" autocomplete="username" required maxlength="64" value="${E(session.user||'')}"></label><label>${uiText("Текущий пароль")}<input name="current_password" type="password" autocomplete="current-password" required maxlength="256"></label><label>${uiText("Новый пароль")}<input name="password" type="password" autocomplete="new-password" required minlength="6" maxlength="256"></label><label>${uiText("Повторите новый пароль")}<input name="password_confirm" type="password" autocomplete="new-password" required minlength="6" maxlength="256"></label><p id="account-error" class="error" role="alert"></p><button type="submit" class="primary">${uiText("Сохранить учётную запись")}</button></form><p class="muted small recovery-hint">${uiText("Если пароль забыт, в SSH:")} <code>tailscalekeen reset-password</code></p></section><section class="surface"><h2>${uiText("Доступ к панели")}</h2><form id="panel-port-form"><label>${uiText("Порт панели")}<input name="port" type="number" min="1024" max="65535" step="1" required value="${E(data.config.port)}"></label><p class="muted small">${uiText("Откройте новый адрес и подтвердите, что панель работает. До подтверждения прежний адрес остаётся доступным. Через две минуты неподтверждённое изменение отменяется.")}</p><p id="panel-port-error" class="error" role="alert"></p><button type="submit">${uiText("Изменить порт")}</button></form><p id="panel-port-status" class="muted small recovery-hint"></p></section></div>`}
function bindPanelAccess(){
 const form=$('#account-form');if(form)form.onsubmit=async e=>{e.preventDefault();const b=form.querySelector('[type=submit]');$('#account-error').textContent='';try{if(form.elements.password.value!==form.elements.password_confirm.value)throw Error(uiText("Пароли не совпадают."));b.disabled=true;credentialsBusy=true;while(refreshBusy)await new Promise(resolve=>setTimeout(resolve,25));const result=await api('/api/password',fields(form,['username','current_password','password','password_confirm']));form.reset();session={...session,...result};await boot();toast(uiText("Учётная запись сохранена. Другие сеансы завершены."))}catch(e){if($('#account-error'))$('#account-error').textContent=e.message}finally{credentialsBusy=false;b.disabled=false}};
 const port=$('#panel-port-form');if(port)port.onsubmit=async e=>{e.preventDefault();if(credentialsBusy){toast(uiText("Дождитесь сохранения учётной записи."));return}$('#panel-port-error').textContent='';const b=port.querySelector('button');b.disabled=true;try{const value=await api('/api/panel-port/begin',{port:Number(port.elements.port.value)});if(value.unchanged){toast(uiText("Этот порт уже используется"));return}await showPortTrial(value.id)}catch(e){$('#panel-port-error').textContent=e.message}finally{b.disabled=false}}
}
async function loadPanelSettings(){
 const note=$('#panel-port-status'), username=$('#account-form').elements.username;
 try{
  const settings=await api('/api/panel-settings');
  if(!note.isConnected)return;
  note.textContent=settings.pending?`${uiText("Проверяется порт")} `+settings.pending.new_port+`${uiText(". Прежний порт")} `+settings.pending.old_port+` ${uiText("пока доступен.")}`:`${uiText("Текущий порт:")} `+settings.port+'.';
  if(username.value===username.defaultValue)username.value=username.defaultValue=settings.username;
 }catch(e){if(note.isConnected)toast(e.message,true);}
}
let portTrial=null;
function portURL(port,hash){const u=new URL(location.href);u.port=String(port);u.pathname='/';u.search='';u.hash=hash;return u.href}
async function showPortTrial(id){const settings=await api('/api/panel-settings'),p=settings.pending;if(!p||p.id!==id){toast(uiText("Проверка порта уже завершена. Используйте прежний адрес, если изменение не было подтверждено."),true);return}portTrial=p;const atNew=Number(location.port||(location.protocol==='https:'?443:80))===p.new_port;$('#port-message').textContent=atNew?`${uiText("Новый адрес открылся. Подтвердите смену порта до")} `+new Date(p.expires_at*1000).toLocaleTimeString(panelLocale)+'.':`${uiText("Откройте новый адрес и подтвердите смену. До")} `+new Date(p.expires_at*1000).toLocaleTimeString(panelLocale)+` ${uiText("прежний адрес остаётся доступным.")}`;$('#port-old-link').href=portURL(p.old_port,'system');$('#port-old-link').textContent=$('#port-old-link').href;$('#port-new-link').href=portURL(p.new_port,'port-confirm='+p.id);$('#port-new-link').hidden=atNew;$('#port-confirm').hidden=!atNew;$('#port-error').textContent='';if(!$('#port-dialog').open)$('#port-dialog').showModal()}
$('#port-confirm').onclick=async()=>{try{await api('/api/panel-port/confirm',{id:portTrial.id});$('#port-dialog').close();location.hash='system';await boot();toast(uiText("Новый порт сохранён"))}catch(e){$('#port-error').textContent=e.message}};
$('#port-cancel').onclick=async()=>{try{const result=await api('/api/panel-port/cancel',{});location.href=portURL(result.port,'system')}catch(e){$('#port-error').textContent=e.message}};
$('#port-dialog-close').onclick=()=>$('#port-dialog').close();

async function checkPanelUpdate(){
 if(panelUpdateTask){openUpdateStatus();return;}
 const button=$('#check-panel-update'),note=$('#panel-update-info');
 button.disabled=true;note.textContent=uiText("Проверяю стабильные релизы GitHub…");
 try{
  const info=await api('/api/panel-updates?fresh=1');
  if(!note.isConnected)return;
  note.textContent=info.available?`${uiText("Установлена")} ${info.current}${uiText(". Доступна")} ${info.latest}.`:`${uiText("Установлена актуальная панель")} ${info.current}.`;
  if(info.available)await plan('update_panel');
 }catch(error){if(note.isConnected){note.textContent=error.message;toast(error.message,true);}}
 finally{button.disabled=false;}
}
const updateKey='tailscalekeen-update', updateAckKey='tailscalekeen-update-ack';
const runningUpdateStates=['preparing','prepared','installing','checking'];
const terminalUpdateStates=['done','rolled_back','error'];
let panelUpdateTask=null, updateWatcher=null, updateUncertain=false, showUpdateAfterLogin=false;
try{
 const saved=JSON.parse(localStorage.getItem(updateKey)||'null');
 if(saved&&typeof saved.version==='string'&&Number.isFinite(saved.at))panelUpdateTask=saved;
}catch{localStorage.removeItem(updateKey);}

function rememberUpdate(task){
 panelUpdateTask=task;
 const {transaction,version,at,job,final,message,installed}=task;
 localStorage.setItem(updateKey,JSON.stringify(final?{transaction,version,at,final,message,installed}:{transaction,version,at,job}));
}
function describeUpdate(task){
 const titles={done:uiText("Панель обновлена"),rolled_back:uiText("Восстановлена прежняя версия"),error:uiText("Обновление не завершено"),installed:uiText("Установленная версия подтверждена")};
 $('#panel-update-heading').textContent=titles[task.final]||(updateUncertain?uiText("Результат пока неизвестен"):uiText("Обновление TailscaleKeen"));
 $('#panel-update-message').textContent=panelMessage(task.message)||uiText("Роутер готовит обновление. Во время перезапуска связь может прерваться.");
 $('#panel-update-version').textContent=task.installed?`${uiText("Установленная версия")} `+task.installed:`${uiText("Версия обновления")} `+task.version;
 $('#panel-update-retry').hidden=!updateUncertain;
 const failure=task.transaction&&['error','rolled_back'].includes(task.final);
 $('#panel-update-details').hidden=!session.authenticated||!failure;
 $('#panel-update-login').hidden=session.authenticated||!failure;
 if($('#panel-update-details').hidden){$('#panel-update-detail').hidden=true;$('#panel-update-detail').textContent='';}
 $('#panel-update-dismiss').textContent=task.final?uiText("Закрыть"):updateUncertain?uiText("Завершить проверку"):uiText("Скрыть");
}
function showUpdateDialog(){
 if(!panelUpdateTask)return;
 describeUpdate(panelUpdateTask);
 const dialog=$('#panel-update-dialog');
 if(!dialog.open)dialog.showModal();
}
function openUpdateStatus(){
 showUpdateDialog();
 if(panelUpdateTask&&!panelUpdateTask.final)void watchPanelUpdate();
}
function dismissUpdate(){
 const task=panelUpdateTask;
 if(task&&(task.final||updateUncertain)){
  if(task.final&&task.transaction)localStorage.setItem(updateAckKey,task.transaction);
  localStorage.removeItem(updateKey);panelUpdateTask=null;updateUncertain=false;
 }
 $('#panel-update-dialog').close();
 $('#panel-update-detail').textContent='';$('#panel-update-detail').hidden=true;
}
$('#panel-update-dismiss').onclick=dismissUpdate;
window.addEventListener('storage',event=>{
 if(event.key===updateAckKey&&event.newValue&&panelUpdateTask?.transaction===event.newValue){
  panelUpdateTask=null;updateUncertain=false;$('#panel-update-dialog').close();
 }
});
$('#panel-update-dialog').addEventListener('cancel',event=>{event.preventDefault();dismissUpdate();});
$('#panel-update-retry').onclick=()=>{if(panelUpdateTask&&!updateWatcher)void watchPanelUpdate();};
$('#panel-update-login').onclick=()=>{
 showUpdateAfterLogin=true;$('#panel-update-dialog').close();void boot();
};
$('#panel-update-details').onclick=async()=>{
 const task=panelUpdateTask, button=$('#panel-update-details'), output=$('#panel-update-detail');
 if(!task?.transaction||!session.authenticated)return;
 button.disabled=true;
 try{
  let detail=task.applyError;
  if(!detail){
   const job=await updateStatusResponse('/api/jobs/'+encodeURIComponent(task.transaction));
   if(job?.id===task.transaction&&job.panel_update_version===task.version)detail=job.error;
  }
  if(!detail){
   const journal=await updateStatusResponse('/api/panel-update-status');
   if(journal?.id===task.transaction&&journal.version===task.version&&journal.state===task.final)detail=journal.error||journal.message;
  }
  if(task===panelUpdateTask&&session.authenticated){
   output.textContent=panelMessage(detail)||uiText("Причина для этой операции не сохранилась в журнале.");
   output.hidden=false;
  }
 }catch{if(task===panelUpdateTask&&session.authenticated){output.textContent=uiText("Не удалось загрузить подробности. Проверьте связь и повторите запрос.");output.hidden=false;}}
 finally{button.disabled=false;}
};

function finishUpdate(task,state,message,installed,reload=false){
 if(task!==panelUpdateTask||task.final)return;
 // The result survives logout. Keep authenticated job errors and journal details out of storage.
 if(state==='done')message="Роутер подтвердил завершение обновления.";
 if(state==='error')message="Роутер не завершил обновление. Подробности доступны после входа.";
 if(state==='rolled_back')message="Роутер восстановил предыдущую версию панели.";
 Object.assign(task,{final:state,message,installed});
 updateUncertain=false;
 rememberUpdate(task);
 showUpdateDialog();
 if(reload&&!hasDrafts())location.reload();
}
async function applyPanelUpdate(preview){
 const task={...preview.update,at:Date.now()};
 rememberUpdate(task);
 updateUncertain=false;
 openUpdateStatus();
 try{
  const job=await api('/api/actions/apply',{plan_id:preview.id});
  if(panelUpdateTask===task&&!task.final){task.job=job.id;rememberUpdate(task);}
 }catch(error){
  if(panelUpdateTask!==task||task.final)return;
  if([400,403,404,409,429].includes(error.status)){
   task.applyError=error.message;
   finishUpdate(task,'error',error.message,session.version);
  }else{
   task.message=uiText("Ответ на запрос установки не получен. Проверяем состояние операции на роутере.");
   describeUpdate(task);
  }
 }
}
function observeLatestUpdate(result,installed){
 if(panelUpdateTask?.final)describeUpdate(panelUpdateTask);
 if(panelUpdateTask?.final&&showUpdateAfterLogin&&session.authenticated){
  showUpdateAfterLogin=false;showUpdateDialog();
 }
 if(panelUpdateTask?.final&&installed&&panelUpdateTask.installed&&installed!==panelUpdateTask.installed){
  $('#panel-update-version').textContent=`${uiText("Сейчас установлена")} `+installed+`${uiText(". После операции —")} `+panelUpdateTask.installed+'.';
 }
 if(panelUpdateTask||location.hash!=='#system'||!result?.id||!result.version||result.id===localStorage.getItem(updateAckKey))return;
 const finished=terminalUpdateStates.includes(result.state);
 const timestamp=finished?result.finished_at:result.started_at;
 const age=Date.now()-Number(timestamp)*1000;
 if(!Number.isFinite(age)||age < -300000||age>86400000)return;
 if(!finished&&!runningUpdateStates.includes(result.state))return;
 if(result.state==='done'&&result.version!==installed)return;
 const task={transaction:result.id,version:result.version,at:Date.now()};
 rememberUpdate(task);
 if(finished){
  finishUpdate(task,result.state,result.message,installed);
 }else openUpdateStatus();
}
async function loadPanelUpdateStatus(){
 try{
  const result=await api('/api/panel-update-status');
  const note=$('#panel-update-info');
  if(note&&result.state)note.textContent=`${uiText("Последняя операция —")} `+panelMessage(result.message||result.state).replace(/[.!]$/,'')+`${uiText(". Установленная версия")} `+data.panel_version+'.';
  observeLatestUpdate(result,data.panel_version);
 }catch(error){if($('#panel-update-info'))toast(error.message,true);}
}
async function updateStatusResponse(url){
 const response=await fetch(url,{credentials:'same-origin',cache:'no-store',signal:AbortSignal.timeout(5000)});
 if(!response.ok)return null;
 return response.json();
}
async function watchPanelUpdate(){
 const task=panelUpdateTask;
 if(!task||task.final||updateWatcher)return;
 updateWatcher=task;
 updateUncertain=false;
 const until=Date.now()+180000;
 try{
  do{
   try{
    if(booting)await booting;
    const url='/api/session'+(task.transaction?'?update_id='+encodeURIComponent(task.transaction):'');
    const current=await updateStatusResponse(url);
    if(task!==panelUpdateTask||task.final)return;
    if(!current?.version)throw Error();
    task.installed=current.version;
    let result=current.panel_update||{};
    // Rollback may restore a build that lacks a transaction id on the public endpoint.
    if(!result.id&&result.state&&result.version===task.version&&current.authenticated){
     result=await updateStatusResponse('/api/panel-update-status')||result;
    }
    if(task!==panelUpdateTask||task.final)return;
    if(!task.transaction&&task.job&&task.job===result.id){task.transaction=result.id;rememberUpdate(task);}
    if(task.transaction&&result.id===task.transaction&&result.version===task.version){
     if(terminalUpdateStates.includes(result.state)&&(result.state!=='done'||current.version===task.version)){
      finishUpdate(task,result.state,result.message,current.version,result.state==='done');
      return;
     }
     task.message=result.state==='done'?uiText("Роутер завершил операцию. Проверяем запущенную версию."):result.message;
    }else if(!task.transaction&&current.version===task.version){
     // Old clients saved just a target version. Only the running version can be confirmed.
     if(result.version===task.version&&result.id)task.transaction=result.id;
     finishUpdate(task,'installed',"Роутер отвечает на запрошенной версии панели.",current.version,true);
     return;
    }else{
     task.message=!current.authenticated&&result.state&&!result.id?uiText("Войдите в панель, чтобы проверить результат обновления прежней версии."):
      uiText("Ожидаем подтверждения операции от роутера.");
    }
   }catch{if(task===panelUpdateTask&&!task.final)task.message=uiText("Ожидаем восстановления связи с панелью.");}
   if(task!==panelUpdateTask||task.final)return;
   describeUpdate(task);
   await new Promise(resolve=>setTimeout(resolve,1800));
  }while(Date.now()<until);
  updateUncertain=true;
  task.message=uiText("Роутер пока не подтвердил результат. Кнопка ниже повторяет только проверку состояния.");
  showUpdateDialog();
 }finally{if(updateWatcher===task)updateWatcher=null;}
}
if(panelUpdateTask)openUpdateStatus();

// Column choices belong to this browser. Retain only layout fingerprints
// and numeric indexes, never the contents of tables or client names.
;(()=>{
 const main=document.querySelector('#main'),drawer=document.querySelector('#appearance');
 if(!main||!drawer)return;
 const key='tsk.columns.v1',el=(name,text)=>{const e=document.createElement(name);if(text)e.textContent=text;return e};
 let prefs={};
 try{const p=JSON.parse(localStorage.getItem(key));if(p&&typeof p==='object'&&!Array.isArray(p))prefs=p}catch{}
 const words=(ru,en)=>panelLanguage==='en'?en:ru;
 const schemas=()=>{
  const models=new Map();
  for(const table of main.querySelectorAll('table.table')){
   if(table.closest('dialog')||table.tHead?.rows.length!==1||!table.getClientRects().length)continue;
   const cols=Array.from(table.tHead.rows[0].cells);
   if(cols.length<4||cols.length>24||cols.some(c=>c.colSpan!==1||c.rowSpan!==1))continue;
   const labels=cols.map(c=>c.textContent.trim().replace(/\s+/g,' '));
   let signature=0;
   for(const c of [page,...labels].join('\n'))signature=Math.imul(31,signature)+c.charCodeAt(0)|0;
   const id='v'+(signature>>>0);
   if(!models.has(id))models.set(id,{labels,tables:[]});
   models.get(id).tables.push(table);
  }
  return models;
 };
 function render(){
  main.querySelectorAll('[data-tsk-hidden]').forEach(x=>x.removeAttribute('data-tsk-hidden'));
  if(!Object.keys(prefs).length)return;
  for(const [id,{tables,labels}] of schemas()){
   if(!Array.isArray(prefs[id]))continue;
   for(const table of tables)for(const row of table.rows){
    if(row.cells.length!==labels.length)continue;
    for(const i of prefs[id])if(Number.isInteger(i)&&i>0&&i<labels.length-1&&labels[i])
     row.cells[i].setAttribute('data-tsk-hidden','');
   }
  }
 }
 function update(id,hidden){
  delete prefs[id];
  if(hidden.length)prefs[id]=hidden;
  for(const k of Object.keys(prefs).slice(0,-80))delete prefs[k];
  try{localStorage.setItem(key,JSON.stringify(prefs))}catch{}
  render();
 }
 function configure(){
  drawer.querySelector('.drawer-columns')?.remove();
  const box=el('details');box.className='drawer-columns';
  box.append(el('summary',words('Столбцы таблиц','Table columns')));
  for(const [id,{labels}] of schemas()){
   const group=el('fieldset');group.append(el('legend',labels[0]||labels[1]));
   const hidden=new Set(Array.isArray(prefs[id])?prefs[id]:[]);
   for(let i=1;i<labels.length-1;i++){
    if(!labels[i])continue;
    const label=el('label'),input=el('input');input.type='checkbox';input.checked=!hidden.has(i);
    input.onchange=()=>{if(input.checked)hidden.delete(i);else hidden.add(i);update(id,[...hidden])};
    label.append(input,document.createTextNode(labels[i]));group.append(label);
   }
   if(group.children.length<2)continue;
   const reset=el('button',words('Показать все','Show all'));reset.type='button';
   reset.onclick=()=>{hidden.clear();update(id,[]);group.querySelectorAll('input').forEach(c=>c.checked=true)};
   group.append(reset);box.append(group);
  }
  if(box.children.length>1)drawer.querySelector('.drawer-links')?.before(box);
 }
 document.querySelector('#theme')?.addEventListener('click',configure);
 let frame=0;
 function queue(){
  if(!frame&&Object.keys(prefs).length)frame=requestAnimationFrame(()=>{frame=0;render()});
 }
 new MutationObserver(records=>{
  if(!Object.keys(prefs).length)return;
  for(const r of records)for(const node of r.addedNodes){
   if(node.nodeType===1&&(node.matches('table,tr,tbody,thead')||node.querySelector('table'))){queue();return}
  }
 }).observe(main,{childList:true,subtree:true});
 main.addEventListener('toggle',queue,true);
 queue();
})();
