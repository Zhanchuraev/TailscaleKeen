'use strict';

const panelRecovery=(()=>{
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const names={
  client:t('Перезапуск Tailscale','Restart Tailscale'),
  routes:t('Восстановление маршрутов','Restore routes'),
  dns:t('DNS сервера управления','Control server DNS'),
  thermal:t('Температура роутера','Router temperature')
 };
 const help={
  client:t('Если клиент завис или аварийно завершился, панель попробует его запустить. Связь может прерваться. Перед остановкой по SSH выключите эту опцию.','Restart a stalled or crashed client. Connectivity may be interrupted. Turn this off before stopping Tailscale over SSH.'),
  routes:t('Возвращать пропавшие IPv4-маршруты активных публикаций этой панели. Чтобы снять маршрут, отключите публикацию в панели. Ручные маршруты и LAN сохраняются.','Restore missing IPv4 routes from active publications managed here. To withdraw a route, disable its publication in the panel. Manual routes and LAN are preserved.'),
  dns:t('Проверять, получает ли роутер адрес сервера по имени. Настройки DNS сохраняются.','Check whether the router can resolve the server name. DNS settings are left unchanged.'),
  thermal:t('Предупредить при достижении порога. Снять предупреждение после охлаждения более чем на 3 °C ниже порога.','Warn at the threshold. Clear the alert after cooling more than 3 °C below it.')
 };
 const states={ok:t('В норме','Healthy'),off:t('Выключено','Off'),unavailable:t('Недостаточно данных','Insufficient data'),
   offline:t('Клиент отключён','Client offline'),stalled:t('Клиент не отвечает','Client unresponsive'),
   missing:t('Не хватает маршрутов','Missing routes'),conflict:t('Конфликт маршрутов','Route conflict'),
   dns:t('Не удалось получить адрес','Lookup failed'),literal:t('Сервер задан IP-адресом','Server uses an IP address'),hot:t('Высокая температура','High temperature')};
 const actions={busy:t('Роутер занят','Router busy'),limited:t('Пауза между попытками','Waiting between attempts'),client:t('Клиент восстановлен','Client recovered'),
  routes:t('Маршруты восстановлены','Routes restored'),failed:t('Не удалось подтвердить восстановление','Recovery unconfirmed'),blocked:t('Проверьте настройки и журнал','Check settings and log')};
 const events={
  recovery_settings:t('Изменены настройки восстановления','Recovery settings changed'),
  recovery_client_alert:t('Клиент перестал отвечать','Client stopped responding'),
  recovery_client_ok:t('Клиент снова доступен','Client is available again'),
  recovery_client_start:t('Сбой клиента. Запущено восстановление','Client failure. Starting recovery'),
  recovery_client_done:actions.client,recovery_client_failed:t('Запуск клиента не подтверждён','Client start unconfirmed'),
  recovery_routes_alert:t('Нарушена публикация маршрутов','Route publication issue'),
  recovery_routes_ok:t('Публикация снова в норме','Publications healthy again'),
  recovery_routes_start:t('Пропали маршруты. Начато восстановление','Missing routes. Starting recovery'),
  recovery_routes_done:actions.routes,recovery_routes_failed:t('Восстановление маршрутов не подтверждено','Route recovery unconfirmed'),
  recovery_dns_alert:states.dns,recovery_dns_ok:t('DNS снова работает','DNS recovered'),
  recovery_thermal_alert:states.hot,recovery_thermal_ok:t('Температура снова в норме','Temperature back to normal'),
  exit_return_trial:t('Основной Exit Node в сети. Проверяем выход','Primary online. Testing internet access'),
  exit_smart_trial:t('Умный выбор. Проверяем новый выход','Smart selection. Testing the new exit'),
  exit_smart_confirmed:t('Интернет через новый выход подтверждён','Internet confirmed through the new exit'),
  exit_smart_failed:t('Новый выход не прошёл проверку','New exit check failed'),
  exit_smart_rollback:t('Умный выбор вернул прежний выход','Smart selection restored the previous exit'),
  exit_return_failed:t('Возврат не подтверждён. Пробуем прежний резерв','Return unconfirmed. Trying previous backup'),
  exit_backup_ok:t('Интернет через резерв доступен','Backup internet access confirmed'),
  exit_backup_unconfirmed:t('Интернет через резерв не подтверждён','Backup internet access unconfirmed'),
  exit_failover_attempt:t('Проверки Exit Node не прошли. Переход на резерв','Exit node checks failed. Trying backup'),
  exit_failover_selected:t('Выбран резервный Exit Node','Backup exit node selected'),
  exit_failover_blocked:t('Переключение Exit Node не подтверждено','Exit node switch unconfirmed'),
  exit_failover_limited:t('Достигнут лимит переключений Exit Node','Exit node switch limit reached'),
  exit_return_selected:t('Возврат на основной Exit Node','Primary exit node restored'),
  exit_return_rollback:t('Проверка основного выхода не прошла. Восстановлен резерв','Primary check failed. Backup restored')
 };
 const keys=Object.keys(names);
 const waiting=t('Ожидание проверки','Awaiting check');
 function caption(v,k){
  const x=v?.[k];
  if(k==='routes'&&x?.state==='off')return t('Нет активных публикаций','No active publications');
  return (states[x?.state]||waiting)+(x?.consecutive>0?' · '+Math.min(['stalled','missing'].includes(x.state)?3:2,x.consecutive)+'/'+(['stalled','missing'].includes(x.state)?3:2):'');
 }
 function alerts(v){
  return keys.filter(k=>v?.[k]?.alert).map(k=>states[v[k].state]||names[k]);
 }
 function summary(v,full=false){
  if(!v)return '';
  const label=t('Восстановление','Recovery');
  let text=t('Выкл.','Off');
  if(v.enabled){
   const faults=alerts(v);
   text=full?keys.filter(k=>v[k]?.state&&v[k].state!=='off').map(k=>names[k]+' — '+caption(v,k)).join(' · ')||waiting:
        faults.join(', ')||(v.at?t('Вкл.','On'):waiting);
   if(full&&actions[v.action])text+=' · '+actions[v.action];
  }
  return `<small data-recovery-summary class="${alerts(v).length?'fleet-warning':'muted'}">${E(label)} · ${E(text)}</small>`;
 }
 let current=null;
 const valid=s=>current===s&&s.root.isConnected&&s.root.dataset.section==='recovery'&&session.authenticated&&page==='monitor'&&data?.tailscale?.monitor_epoch===s.epoch;
 const discard=t('Отменить несохранённые изменения восстановления?','Discard unsaved recovery settings?');
 function leave(){return !current||!current.dirty&&!current.saving||!current.saving&&window.confirm(discard)}
 function reset(){
  if(!current)return;
  current.request?.abort();current=null;
  settingsEditors.delete('recovery-form');
 }
 function mount(root,epoch){
  reset();
  const s=current={root,epoch,dirty:false};
  if(!epoch){root.textContent=t('Нет данных о сети Tailscale','Tailscale network unavailable');return}
  settingsEditors.set('recovery-form',{changed:()=>s.dirty||!!s.saving});
  root.textContent=t('Проверка настроек…','Checking settings…');
  void load(s);
 }
 function tick(){
  const s=current;
  if(s&&valid(s)&&!s.request&&!s.dirty&&!s.failed&&!document.hidden&&performance.now()-s.at>=60000)void load(s);
 }
 async function load(s,config){
  if(!valid(s)||s.request)return;
  const request=s.request=new AbortController();
  const timer=setTimeout(()=>request.abort(),25000);
  s.saving=!!config;
  if(config)$$('button,input',s.root).forEach(el=>el.disabled=true);
  try{
   const body=config?{epoch:s.epoch,revision:s.value.revision,config,confirm:true}:undefined;
   const reply=await api('/api/monitor/recovery',body,request.signal);
   if(!valid(s)||!config&&s.dirty)return;
   if(!reply?.config||!reply.revision||reply.epoch!==s.epoch)throw Error(t('Сеть изменилась. Обновите страницу.','Network changed. Reload the page.'));
   const focus=document.activeElement;
   const id=s.root.contains(focus)?focus.name:'';
   s.value=reply;s.failed=false;s.dirty=false;
   render(s);
   if(id)$('#recovery-form',s.root)?.elements.namedItem(id)?.focus({preventScroll:true});
   if(config)toast(t('Настройки восстановления сохранены','Recovery settings saved'));
  }catch(e){
   if(!valid(s)||!config&&s.dirty)return;
   s.failed=true;s.dirty=false;
   s.root.innerHTML=`<p role="alert">${E(config?t('Сохранение не подтверждено. Проверьте текущие настройки.','Save unconfirmed. Check current settings.'):t('Не удалось прочитать настройки.','Could not read settings.'))} ${E(e.message)}</p><button type="button" class="secondary" data-rec-refresh>${t('Обновить','Refresh')}</button>`;
   $('[data-rec-refresh]',s.root).onclick=()=>void load(s);
  }finally{clearTimeout(timer);s.request=null;s.saving=false;s.at=performance.now()}
 }
 function render(s){
  const {root,value:{config:c,status:v,events:history,thermal}}=s;
  const rows=(history||[]).filter(row=>Object.hasOwn(events,row.event)&&Number.isSafeInteger(row.at));
  const until=v?.next>Date.now()/1000?t('Следующая попытка возможна после ','Next attempt after ')+date(v.next):'';
  const row=k=>`<div class="rec-row">${check(k,names[k],help[k],c[k])}<span class="rec-state ${v?.[k]?.alert?'fleet-warning':''}">${!c[k]?states.off:E(caption(v,k))}${k==='thermal'?' · '+E(thermalReading(thermal)):''}</span></div>`;
  root.innerHTML=`<div class="rec-pane">
   <form id="recovery-form">
    <div class="section-heading"><h2>${t('Автовосстановление','Automatic recovery')}</h2><button type="button" class="secondary" data-rec-refresh>${t('Обновить','Refresh')}</button></div>
    <p class="muted">${t('Проверка раз в минуту. Для вмешательства нужны три подтверждения подряд. На оба действия вместе действует лимит в две попытки за час с перерывом не менее 15 минут.','Checked every minute. Action requires three consecutive failures. The two actions share a limit of two attempts per hour, at least 15 minutes apart.')}</p>
    ${row('client')}${row('routes')}
    <h2>${t('Только предупреждения','Alerts only')}</h2>
    ${row('dns')}${row('thermal')}
    <label class="rec-limit">${t('Порог, °C','Threshold, °C')}<input type="number" required name="threshold" min="50" max="110" step="1" value="${E(c.threshold)}" ${c.thermal?'':'disabled'}></label>
    <p class="muted">${E([v?.at?t('Проверено ','Checked ')+date(v.at):'',actions[v?.action],until].filter(Boolean).join(' · '))}</p>
    <div class="actions"><button type="submit" class="primary" data-rec-review disabled>${t('Проверить изменения','Review changes')}</button><button type="button" class="secondary" data-rec-reset hidden>${t('Отменить','Discard')}</button></div>
    <div data-rec-plan hidden></div>
   </form>
   <h2>${t('Журнал восстановления','Recovery log')}</h2>
   ${rows.length?rows.map(r=>`<div class="rec-log"><time>${E(date(r.at))}</time><span>${E(events[r.event])}</span></div>`).join(''):`<p class="muted">${t('Событий пока нет','No events yet')}</p>`}
   </div>`;
  const form=$('#recovery-form',root),plan=$('[data-rec-plan]',root),review=$('[data-rec-review]',root),undo=$('[data-rec-reset]',root);
  const draft=()=>({...Object.fromEntries(keys.map(k=>[k,form.elements[k].checked])),threshold:form.elements.threshold.valueAsNumber});
  const changes=next=>[...keys,'threshold'].filter(k=>c[k]!==next[k]);
  form.oninput=()=>{
   form.elements.threshold.disabled=!form.elements.thermal.checked;
   if(!form.elements.thermal.checked)form.elements.threshold.value=c.threshold;
   s.dirty=!!changes(draft()).length;
   review.disabled=undo.hidden=!s.dirty;
   plan.hidden=true;plan.textContent='';
  };
  undo.onclick=()=>{s.dirty=false;render(s)};
  $('[data-rec-refresh]',root).onclick=()=>{if(!s.request&&leave()){s.dirty=false;render(s);void load(s)}};
  form.onsubmit=e=>{
   e.preventDefault();
   if(!s.dirty||!valid(s)||s.saving)return;
   const next=draft(),changed=changes(next);
   plan.hidden=false;
   plan.innerHTML=`<h3>${t('Подтвердите изменения','Confirm changes')}</h3><ul>${changed.map(k=>`<li>${k==='threshold'?t('Порог','Threshold')+' — '+E(next[k])+' °C':names[k]+' — '+(next[k]?t('включить','enable'):t('выключить','disable'))}</li>`).join('')}</ul>
    <div class="actions"><button type="button" class="primary" data-rec-save>${t('Применить','Apply')}</button><button type="button" class="secondary" data-rec-cancel>${t('Назад','Back')}</button></div>`;
   $('[data-rec-cancel]',plan).onclick=()=>{plan.hidden=true;review.focus()};
   const save=$('[data-rec-save]',plan);
   save.onclick=()=>{if(!plan.hidden&&JSON.stringify(next)===JSON.stringify(draft()))void load(s,next)};
   save.focus();
  };
 }
 return {mount,reset,tick,leave,summary,alerts,events};
})();
