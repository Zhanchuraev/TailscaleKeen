'use strict';

const panelPeerRelay=(()=>{
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const refresh=t('Обновить','Refresh');
 let current=null;
 const valid=s=>current===s&&s.root.isConnected&&s.root.dataset.section==='relay'&&session.authenticated&&page==='monitor'&&data?.tailscale?.monitor_epoch===s.epoch;
 function leave(){
  return !current||!current.saving&&(!current.dirty||window.confirm(t('Сбросить выбор устройств и порта?','Discard the device and port selection?')));
 }
 function reset(){
  if(!current)return;
  current.request?.abort();current=null;
  settingsEditors.delete('peer-relay');
 }
 function mount(root,epoch){
  reset();
  if(!epoch){root.textContent=t('Нет данных о сети Tailscale','Tailscale network unavailable');return}
  const s=current={root,epoch,ids:new Set(),port:'40000'};
  settingsEditors.set('peer-relay',{changed:()=>!!(s.dirty||s.saving)});
  root.textContent=t('Проверяем клиент Tailscale…','Checking the Tailscale client…');
  void load(s);
 }
 function tick(){
  const s=current;
  if(s&&valid(s)&&!s.request&&!s.failed&&!s.dirty&&!s.allowed&&!s.plan&&!document.hidden&&!s.root.contains(document.activeElement)&&performance.now()-s.at>=60000)void load(s);
 }
 async function load(s,body){
  if(!valid(s)||s.request)return;
  const req=s.request=new AbortController(),timer=setTimeout(()=>req.abort(),30000);
  s.saving=body?.action==='apply';
  if(body)$$('button,input',s.root).forEach(b=>b.disabled=true);
  try{
   const v=await api('/api/monitor/relay',body,req.signal);
   if(!valid(s)||!body&&s.dirty)return;
   if(!v?.revision||v.epoch!==s.epoch||body?.action==='inspect'&&(body.revision!==v.revision||!Array.isArray(v.allowed)))throw Error(t('Сеть изменилась. Обновите страницу.','The network changed. Reload this page.'));
   s.failed=false;s.plan=false;s.value=v;s.allowed=v.allowed;
   if(!body||s.saving){s.ids.clear();s.dirty=false;s.port='40000'}
   else if(!s.ids.size)s.ids=new Set(v.allowed);
   render(s);
   if(s.saving)toast(t('Изменение Peer Relay подтверждено','Peer Relay change verified'));
  }catch(e){
   if(!valid(s)||!body&&s.dirty)return;
   if(body?.action==='inspect'){
    s.allowed=null;s.plan=false;render(s);
    $('[data-relay-summary]',s.root).textContent=t('Проверка прав не удалась. ','Grant check failed. ')+e.message;
    return;
   }
   s.failed=true;s.dirty=false;s.plan=false;
   s.root.innerHTML=`<p role="alert">${s.saving?t('Изменение не подтверждено. Проверьте состояние.','Change unconfirmed. Verify the current state.'):t('Не удалось проверить Peer Relay.','Unable to check Peer Relay.')} ${E(e.message)}</p><button class="secondary" type="button" data-relay-refresh>${refresh}</button>`;
   $('[data-relay-refresh]',s.root).onclick=()=>void load(s);
  }finally{clearTimeout(timer);s.request=null;s.saving=false;s.at=performance.now()}
 }
 function blocked(v){
  if(!v.supported)return t('Этот клиент не сообщает состояние сервера Peer Relay. Проверьте поддержку функции в сборке Tailscale.','This client does not report Peer Relay server status. Check support in your Tailscale build.');
  if(!v.online)return t('Для проверки прав подключите Tailscale.','Connect Tailscale to check grants.');
  if(v.blocked)return t('Сервер управления запретил этому роутеру роль ретранслятора.','The control server has disabled the relay role on this router.');
  if(!v.complete)return t('Не удалось сопоставить все адреса и идентификаторы устройств.','Could not match all peer addresses and identities.');
  if(v.port<0&&v.endpoints)return t('Для клиента заданы статические адреса Peer Relay. Настройте запуск через CLI.','Static relay endpoints are configured. Use the CLI to start the relay.');
  if(v.port<0&&v.listening)return t('Настройки и состояние порта расходятся. Обновите данные.','Port status differs from preferences. Refresh the data.');
  if(!v.peers?.length)return t('В этом профиле не видно других устройств.','No other devices are visible in this profile.');
  return '';
 }
 function traffic(m){
  if(!Number.isSafeInteger(m?.bytes)||!Number.isSafeInteger(m?.packets))return '—';
  return E(bytes(m.bytes)+' · '+m.packets.toLocaleString(panelLocale)+' '+t('пак.','pkts'));
 }
 function render(s){
  const {root,value:v}=s,on=v.port>=0,reason=blocked(v);
  const state=!v.supported?t('Нет данных','Unknown'):v.active?t('Запущен','Running'):on?t('Настроен, запуск не подтверждён','Configured, start unconfirmed'):t('Выключен','Off');
  const port=on?(v.port===0?t('Автоматический','Automatic'):v.port):'—';
  const inspect=t('Проверить права на сервере','Check server grants');
  const start=t('Включить Peer Relay','Enable Peer Relay'),stop=t('Выключить Peer Relay','Disable Peer Relay');
  const base={epoch:s.epoch,revision:v.revision};
  const peers=v.peers||[],grantSet=s.allowed&&new Set(s.allowed);
  const choices=peers.map((p,i)=>`<div class="rec-row">${check('relay'+i,p.name||p.ip,p.ip,s.ids.has(p.id))}<span class="rec-state">${!grantSet?t('Не проверено','Unchecked'):grantSet.has(p.id)?t('Разрешено сервером','Granted by server'):t('Нет разрешения','No grant')}</span></div>`).join('');
  root.innerHTML=`<div class="rec-pane">
   <div class="section-heading"><h2>Peer Relay</h2><button class="secondary" type="button" data-relay-refresh>${refresh}</button></div>
   <p class="muted">${t('Роутер может пересылать зашифрованные пакеты между устройствами, если прямое соединение не удалось. Клиенты сами выбирают путь.','This router can forward encrypted traffic between devices when a direct connection fails. Clients choose the path.')}</p>
   ${pairs([[t('Ретранслятор','Relay'),E(state)],[t('Адрес в сети','Tailnet address'),E(v.self)],['UDP',E(port)],[t('Сеансы','Sessions'),E(v.sessions??'—')],[t('В текущих сеансах','In current sessions'),traffic(v.traffic)],[t('Счётчики ретранслятора','Relay counters'),traffic(v.metrics)]])}
   <p class="muted">${t('Передачу подтверждают сеансы с трафиком. Прочерк означает отсутствие данных. Счётчики могут сбрасываться при перезапуске.','Traffic in open sessions confirms forwarding. A dash indicates missing data. Counters can reset on restart.')}</p>
   ${reason?`<p class="fleet-warning" role="status">${E(reason)}</p>`:''}
   ${on&&v.supported?`<button type="button" class="secondary" data-relay-stop>${stop}</button>`:''}
   <div data-relay-disable hidden></div>
   ${reason?'':`<h2>${t('Доступ устройств','Device access')}</h2>
   <p class="muted">${v.cloud?'Tailscale':t('Свой сервер. Для Headscale проверьте поддержку Peer Relay и grants в вашей версии.','Custom server. Verify that your Headscale version supports Peer Relay and grants.')} ${t('Обоим клиентам нужен Tailscale 1.86 или новее. Отметьте устройства для подготовки правила и проверьте действующие разрешения.','Both clients need Tailscale 1.86 or later. Select devices to draft a rule and check the effective grants.')}</p>
   <div class="actions"><button type="button" class="secondary" data-relay-inspect>${inspect}</button></div>
   <p data-relay-summary role="status"></p>
   <form id="peer-relay">
    <details open><summary>${t('Видимые устройства','Visible devices')} · ${peers.length}</summary>${choices}</details>
    <div data-relay-grant hidden>
     <p>${t('Добавьте этот объект в массив grants политики доступа и сохраните её на сервере. Панель не меняет политику.','Add this object to the grants array in the access policy and save it on the server. The panel leaves the policy unchanged.')}</p>
     <pre data-relay-json></pre>
     <button type="button" class="secondary" data-relay-copy>${t('Скопировать правило','Copy rule')}</button>
    </div>
    <p class="muted">${t('Доступ определяют все правила сервера. Выбор в панели сам по себе не выдаёт и не отзывает права. После правок на сервере повторите проверку.','All server rules determine access. Selecting devices here does not grant or revoke access. Check again after editing the server policy.')}</p>
    ${on?'':`<label class="rec-limit">${t('Порт UDP','UDP port')}<input type="number" min="1024" max="65535" step="1" name="port" required value="${E(s.port)}"></label>
     <p class="muted">${t('Для запуска все выданные права у видимых устройств должны совпадать с выбором. Нужен свободный UDP-порт, доступный клиентам.','To start, grants for all visible devices must match the selection. Clients need to reach a free UDP port.')}</p>
     <button type="submit" class="primary" data-relay-start disabled>${start}</button>`}
   </form>
   <div data-relay-enable hidden></div>`}
  </div>`;
  const form=$('#peer-relay',root),enable=$('[data-relay-enable]',root),disable=$('[data-relay-disable]',root);
  function confirmChange(turnOn){
   if(!valid(s)||s.request)return;
   const box=turnOn?enable:disable;
   s.plan=true;box.hidden=false;
   const ids=turnOn?[...s.ids]:[],port=turnOn?Number(s.port):-1;
   const note=turnOn?t('Tailscale начнёт слушать UDP на всех интерфейсах. Доступ извне зависит от действующего межсетевого экрана. Панель не меняет проброс портов.','Tailscale will listen on UDP on all interfaces. External reachability depends on the existing firewall. The panel does not change port forwarding.'):t('Текущие сеансы прервутся. Клиенты заново выберут путь. Права на сервере сохранятся.','Current sessions will close. Clients will choose a new path. Server grants remain in place.');
   box.innerHTML=`<h3>${turnOn?start+' · UDP '+port:stop}?</h3><p>${E(note)}</p>
    ${turnOn?`<p>${E(peers.filter(p=>s.ids.has(p.id)).map(p=>p.ip).join(', '))}</p>`:''}
    <div class="actions"><button type="button" class="primary" data-relay-apply>${t('Подтвердить','Confirm')}</button><button type="button" class="secondary" data-relay-back>${t('Отмена','Cancel')}</button></div>`;
   $('[data-relay-back]',box).onclick=()=>{box.hidden=true;s.plan=false};
   const apply=$('[data-relay-apply]',box);
   apply.onclick=()=>{if(!box.hidden&&s.plan)void load(s,{...base,action:'apply',port,ids,confirm:true})};
   apply.focus();
  }
  $('[data-relay-refresh]',root).onclick=()=>{if(!s.request&&leave()){s.dirty=false;s.plan=false;void load(s)}};
  const off=$('[data-relay-stop]',root);
  if(off)off.onclick=()=>confirmChange(false);
  if(!form)return;
  $('[data-relay-inspect]',root).onclick=()=>void load(s,{...base,action:'inspect'});
  const json=$('[data-relay-json]',root),startButton=$('[data-relay-start]',root);
  function sync(){
   const selected=peers.filter((p,i)=>form.elements['relay'+i].checked);
   s.ids=new Set(selected.map(p=>p.id));
   if(startButton)s.port=form.elements.port.value;
   const matches=grantSet&&grantSet.size===s.ids.size&&selected.every(p=>grantSet.has(p.id));
   if(startButton)startButton.disabled=!(matches&&selected.length&&form.checkValidity());
   $('[data-relay-grant]',root).hidden=!selected.length;
   json.textContent=selected.length?JSON.stringify({src:selected.map(p=>p.ip),dst:[v.self],app:{'tailscale.com/cap/relay':[]}},null,2):'';
   $('[data-relay-summary]',root).textContent=t('Выбрано ','Selected ')+selected.length+(!grantSet?'':t(' · разрешено ',' · granted ')+grantSet.size+(matches?'':t(' · выбор и права различаются',' · grants differ from selection')));
  }
  form.oninput=()=>{s.dirty=true;s.plan=false;enable.hidden=disable.hidden=true;sync()};
  form.onsubmit=e=>{e.preventDefault();if(startButton&&!startButton.disabled)confirmChange(true)};
  $('[data-relay-copy]',root).onclick=async()=>{
   const value=json.textContent;
   if(!value)return;
   try{
    if(window.isSecureContext&&navigator.clipboard?.writeText)await navigator.clipboard.writeText(value);
    else copySelection(value,json);
    toast(t('Правило скопировано','Rule copied'));
   }catch{toast(t('Выделите и скопируйте правило вручную','Select and copy the rule manually'),true)}
  };
  sync();
 }
 return {mount,reset,tick,leave};
})();
