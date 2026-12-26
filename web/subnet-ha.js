'use strict';
const panelSubnetHA=(()=>{
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const states={
  unavailable:t('Неполные данные','Incomplete data'),offline:t('Нет связи с Tailscale','Tailscale offline'),
  disabled:t('Приём маршрутов выключен','Route acceptance off'),ambiguous:t('Несколько активных узлов','Multiple active nodes'),
  conflict:t('Пересечение маршрутов','Route conflict'),missing:t('Нет активного маршрута','No active route'),
  unexpected:t('Выбран другой узел','Unexpected router'),absent:t('Нет записи в таблице 52','Missing from table 52'),
  down:t('Маршрутизатор не в сети','Router offline'),primary:t('На основном','On primary'),backup:t('На резервном','On standby'),
  echo:t('Получен ответ','Echo reply'),timeout:t('Нет ответа ICMP','No ICMP reply'),unsupported:t('Проверка недоступна','Check unavailable'),
  error:t('Ошибка проверки','Probe failed')
 };
 const warnings={
  local:t('Пересечение с локальной сетью','Overlaps LAN'),zerotier:t('Пересечение с ZeroTier. Проверьте путь клиентов LAN.','Overlaps ZeroTier. Check LAN paths.'),
  self:t('Подсеть объявляет и этот роутер','Also advertised locally'),nested:t('Вложенные сети','Nested prefixes'),
  specific:t('Для адреса проверки есть более точный маршрут','A more specific route covers the probe address'),other:t('Есть третий источник','Additional router visible')
 };
 const endpoint='/api/monitor/subnet-ha';
 let current=null;
 const valid=s=>current===s&&session.authenticated&&page==='monitor'&&data?.tailscale?.monitor_epoch===s.epoch&&s.root.isConnected&&s.root.dataset.section==='ha';
 const peers=()=>new Map((data.tailscale.peers||[]).filter(p=>p.ID&&p.TailscaleIPs?.length).map(p=>[p.ID,p]));
 const name=(m,id)=>{const p=m.get(id);return p?[p.HostName||p.DNSName||id,p.TailscaleIPs[0]].join(' · '):id};
 const status=(m,id,visible)=>{
  const p=m.get(id);
  return E(name(m,id))+'<small>'+(!p?t('Узел отсутствует','Node missing'):!p.Online?t('Не в сети','Offline'):visible?t('Маршрут виден клиенту','Route visible'):t('Маршрут не подтверждён','Route unconfirmed'))+'</small>';
 };
 function reset(){
  current?.pending?.abort();current=null;
  settingsEditors.delete('ha-form');
 }
 function leave(){return !current||!current.saving&&(!current.edit||confirm(t('Закрыть без сохранения?','Discard your changes?')))}
 function mount(root,epoch){
  reset();
  if(!epoch){root.textContent=t('Нет данных Tailscale','Tailscale unavailable');return}
  const s=current={root,epoch};
  settingsEditors.set('ha-form',{changed:()=>!!s.edit||!!s.saving});
  root.innerHTML=`<p role="status">${t('Проверяем маршруты…','Reading routes…')}</p>`;
  void load(s);
 }
 function tick(){
  const s=current;
  if(s&&valid(s)&&!s.edit&&!s.pending&&!s.failed&&!document.hidden&&performance.now()-s.at>30000&&!s.root.contains(document.activeElement))void load(s);
 }
 async function load(s,body){
  if(!valid(s)||s.pending)return;
  const abort=s.pending=new AbortController(),timer=setTimeout(()=>abort.abort(),24000);
  s.saving=!!body;
  s.root.setAttribute('aria-busy','true');
  const msg=s.root.querySelector('#ha-msg');
  if(msg)msg.textContent=body?.action==='test'?t('Проверяем адрес…','Checking address…'):t('Обновляем…','Refreshing…');
  const form=s.root.querySelector('fieldset');
  if(form)form.disabled=true;
  try{
   const v=await api(endpoint,body?{epoch:s.epoch,revision:s.value.revision,...body}:undefined,abort.signal);
   if(!valid(s))return;
   if(!v||v.epoch!==s.epoch||!v.revision||!Array.isArray(v.rules))throw Error();
   s.failed=s.edit=false;s.value=v;
   paint(s);
   if(body)$('#ha-msg',s.root).textContent=body.action==='test'?t('Проверка завершена. Результат в строке подсети.','See the subnet row for the result.'):t('Настройки наблюдения сохранены','Monitoring saved');
  }catch(err){
   if(!valid(s))return;
   s.failed=!!body||!s.value;
   const note=t('Не удалось обновить данные. Сверьте сеть и повторите проверку.','Unable to refresh. Check the network and retry.');
   if(!msg){
    s.root.innerHTML=`<p role="alert">${note}</p><button class="secondary">${t('Повторить','Retry')}</button>`;
    s.root.querySelector('button').onclick=()=>void load(s);
   }else msg.textContent=[note,err?.message].filter(Boolean).join(' ');
  }finally{
   clearTimeout(timer);
   if(valid(s)){s.pending=null;s.at=performance.now();s.saving=false;s.root.removeAttribute('aria-busy');if(form)form.disabled=false}
  }
 }
 function paint(s){
  const m=peers(),{root,value:v}=s;
  const rows=v.rules.map((r,i)=>{
   const q=r.last,good=r.state==='primary',ready=good||r.state==='backup';
   const last=q?`<small>${E(states[q.state]||'—')} · ${E(new Date(q.at*1000).toLocaleString(panelLocale))} · ${E(name(m,q.owner))}</small>`:'';
   return `<article class="ha-row">
    <div><button class="text-link" data-ha-edit="${i}">${E(r.prefix)}</button><small class="${good?'':'fleet-warning'}">${E(states[r.state]||'—')}</small>
     ${r.active?`<small>${t('Активен','Active')} · ${E(name(m,r.active))}</small>`:''}
     ${(r.issues||[]).map(k=>`<small class="fleet-warning">${E(warnings[k]||k)}</small>`).join('')}</div>
    <div><b>${t('Основной','Primary')}</b>${status(m,r.primary,r.primary_visible)}</div>
    <div><b>${t('Резервный','Standby')}</b>${status(m,r.backup,r.backup_visible)}</div>
    <div><b>${t('Контрольный адрес','Probe address')}</b>${E(r.target||'—')}${r.auto?`<small>${t('Раз в минуту','Every minute')}</small>`:''}${last}</div>
    <div class="ha-actions">${r.target?`<button data-ha-test="${i}" class="secondary" ${ready?'':'disabled'}>${t('Проверить','Test')}</button>`:''}
    <button class="text-link" data-ha-remove="${i}">${t('Удалить','Remove')}</button></div>
   </article>`;
  }).join('');
  root.innerHTML=`<div class="section-heading"><h2>${t('Резервирование подсетей','Subnet failover')}</h2>
   <button class="secondary" data-ha-refresh>${t('Обновить','Refresh')}</button></div>
   <p class="mon-note">${t('Укажите два узла одной площадки. Сервер выбирает маршрут автоматически. Панель следит за переключениями и сообщает о сбоях во вкладке «События».','Choose two routers at the same site. The controller elects a router automatically. The panel tracks changes and reports failures in Events.')}</p>
   <details class="ha-hint"><summary>${t('Как подготовить резерв','Set up failover')}</summary>
    <ol><li>${t('На двух маршрутизаторах с доступом к одной сети объявите одинаковую подсеть с одной и той же маской.','Advertise exactly the same subnet and mask on two routers that reach the same site.')} <a href="#fleet">${t('Мои роутеры','My routers')}</a></li>
    <li>${t('Одобрите оба объявления и проверьте доступ.','Approve both advertisements and check access.')} <a href="#admin">${t('Управление сетью','Network administration')}</a></li>
    <li>${t('На принимающем роутере включите приём маршрутов. Подключите наблюдение ниже. Резервный маршрут может быть скрыт до переключения.','Enable route acceptance on the receiving router. Add monitoring below. The standby route can stay hidden until failover.')} <a href="#routes">${t('Подсети и DNS','Subnets and DNS')}</a></li></ol></details>
   <div id="ha-msg" role="status" class="mon-note"></div>
   <section id="ha-editor"></section>
   <div id="ha-list"><div class="mon-controls"><button data-ha-add ${v.complete&&v.choices?.some(c=>!v.rules.some(i=>i.prefix===c.prefix))&&v.rules.length<v.limit&&m.size>=2?'':'disabled'}>${t('Добавить пару','Add pair')}</button>
   <span class="muted">${v.rules.length} / ${v.limit}</span></div>
   ${!v.complete?`<p role="alert">${t('Карта маршрутов неполная. Проверки приостановлены.','Route map incomplete. Probes paused.')}</p>`:''}
   ${rows||`<p>${v.choices?.length&&m.size>=2?t('Нет настроенных пар.','No monitored pairs.'):t('Нужны два узла и хотя бы один видимый маршрут к частной сети.','Two peers and at least one visible private route are required.')}</p>`}</div>`;
  $('[data-ha-refresh]',root).onclick=()=>{if(leave())void load(s)};
  $('[data-ha-add]',root).onclick=()=>edit(s);
  for(const b of root.querySelectorAll('[data-ha-edit]'))b.onclick=()=>edit(s,v.rules[b.dataset.haEdit]);
  for(const b of root.querySelectorAll('[data-ha-test]'))b.onclick=()=>{
   const r=v.rules[b.dataset.haTest];
   if(confirm(t('Отправить один ICMP-запрос через Tailscale к ','Send one ICMP probe through Tailscale to ')+r.target+'?'))void load(s,{action:'test',prefix:r.prefix});
  };
  for(const b of root.querySelectorAll('[data-ha-remove]'))b.onclick=()=>{
   const r=v.rules[b.dataset.haRemove];
   if(confirm(t('Удалить наблюдение за ','Stop monitoring ')+r.prefix+'? '+t('Маршруты сохранятся.','Routes will stay unchanged.')))void load(s,{action:'remove',prefix:r.prefix});
  };
 }
 function edit(s,r){
  if(s.pending)return;
  s.edit=true;
  const m=peers(),v=s.value,f=$('#ha-editor',s.root);
  const groups=new Map();
  for(const c of v.choices||[]){
   if(!groups.has(c.prefix))groups.set(c.prefix,[]);
   groups.get(c.prefix).push(c);
  }
  const opts=(list,id)=>list.map(([val,text])=>`<option value="${E(val)}" ${val===id?'selected':''}>${E(text)}</option>`).join('');
  const input=(key,title,html)=>`<label>${title}<select required name="${key}"><option value="">${t('Выберите','Select')}</option>${html}</select></label>`;
  $('#ha-list',s.root).hidden=true;
  f.innerHTML=`<form id="ha-form"><fieldset><div class="ha-grid">
   ${input('prefix',t('Подсеть','Subnet'),opts((r?[r.prefix]:[...groups.keys()].filter(k=>!v.rules.some(i=>i.prefix===k))).map(k=>[k,k]),r?.prefix))}
   <label>${t('Адрес устройства для проверки · необязательно','Probe address · optional')}<input name="target" placeholder="192.168.10.1" maxlength="15" value="${E(r?.target)}" autocomplete="off"></label>
   ${input('primary',t('Основной маршрутизатор','Primary router'),'')}
   ${input('backup',t('Резервный маршрутизатор','Standby router'),'')}
   </div><p class="mon-note" data-ha-tip></p>
   <label class="ha-checkbox"><input type="checkbox" name="auto" ${r?.auto?'checked':''}>${t('Отправлять один ICMP-запрос в минуту на указанный IPv4 через активный туннель','Send one ICMP request per minute to the selected IPv4 through the active tunnel')}</label>
   <label class="ha-checkbox"><input type="checkbox" required name="same">${t('Оба роутера подключены к одной и той же сети на одной площадке','Both routers reach the same network at the same site')}</label>
   <p class="mon-note">${t('Разные площадки с одинаковыми адресами не объединяйте. Роли нужны для наблюдения. Приоритеты сервера и маршруты не изменятся.','Do not combine unrelated sites with identical addresses. Roles are for monitoring. Server priorities and routes remain unchanged.')}</p>
   <div class="mon-controls"><button type="submit">${t('Сохранить','Save')}</button><button type="button" class="secondary" data-ha-cancel>${t('Отмена','Cancel')}</button></div>
   </fieldset></form>`;
  const form=$('#ha-form',f),{prefix,primary,backup,target,auto,same}=form.elements;
  prefix.disabled=!!r;
  const tip=$('[data-ha-tip]',f);
  function options(){
   const list=groups.get(prefix.value)||[],owner=list.find(x=>x.primary)?.via;
   const items=[...m.keys()].map(id=>[id,name(m,id)+(list.some(x=>x.via===id)?t(' · виден',' · visible'):'')]);
   for(const [el,id] of [[primary,r?.primary||owner],[backup,r?.backup]]){
    el.innerHTML=`<option value="">${t('Выберите','Select')}</option>`+opts(items,id);
    el.disabled=!prefix.value;
   }
   const ipv6=prefix.value.includes(':');
   target.disabled=auto.disabled=ipv6;if(ipv6){target.value='';auto.checked=false}
   same.checked=false;
   tip.textContent=owner?t('Сейчас сеть обслуживает ','Currently served by ')+name(m,owner):t('Сервер выбирает активный узел. Для IPv6 доступно только наблюдение за маршрутом.','The controller elects the active router. IPv6 supports passive monitoring only.');
   validate();
  }
  function validate(){
   backup.setCustomValidity(backup.value&&backup.value===primary.value?t('Выберите другой узел','Choose another router'):'');
   target.required=auto.checked;
  }
  prefix.onchange=options;options();
  form.onchange=validate;
  $('[data-ha-cancel]',f).onclick=()=>{s.edit=false;paint(s)};
  form.onsubmit=e=>{
   e.preventDefault();
   if(!form.reportValidity())return;
   void load(s,{action:'set',prefix:prefix.value,primary:primary.value,backup:backup.value,target:target.value.trim(),auto:auto.checked,same_site:same.checked});
  };
 }
 return {mount,reset,tick,leave};
})();
