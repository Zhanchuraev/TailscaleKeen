'use strict';

// Keep the remote draft and confirmation private to the currently selected
// router. Only its verified peer can redeem the ticket, once, within 90s.
const fleetServices=(()=>{
 function mount(root,{node,call,alive,advanced=false}){
  const t=serveText;
  const router=[node.name,node.ip].filter(Boolean).join(' · ');
  const refresh=t('Обновить','Refresh'), cancel=t('Отмена','Cancel');
  let s,named=false,busy=false,closed=false,dirty=false,funnel=false;
  const canFunnel=advanced&&node.extras?.funnel;
  const send=params=>funnel?call(params,'funnel'):call(params);
  root.innerHTML=`<section class="fleet-control">
   <div class="section-heading"><h3>${E(router)}</h3><button type="button" data-refresh>${refresh}</button></div>
   <div role="status" aria-live="polite"></div><div data-body></div></section>`;
  const panel=root.firstElementChild, body=panel.querySelector('[data-body]');
  const info=panel.querySelector('[role=status]'), reload=panel.querySelector('[data-refresh]');
  const active=()=>!closed&&panel.isConnected&&alive();
  const status=(text='',error=false)=>{
   info.className=error?'error':'muted';
   info.textContent=text;
  };
  function lock(value){
   busy=value;
   body.inert=value;
   reload.disabled=value;
   panel.setAttribute('aria-busy',String(value));
  }
  async function load(message=''){
   if(busy||!active())return;
   lock(true);
   body.replaceChildren();
   status(t('Получаем правила…','Reading rules…'));
   try{
    const data=await send({action:'list'});
    if(!active())return;
    s=data;
    list(message);
   }catch(e){
    if(active())status([message,e.message].filter(Boolean).join(' '),true);
   }finally{if(active())lock(false)}
  }
  function list(message=''){
   dirty=false;
   reload.hidden=false;
   status(message);
   if(funnel){renderFunnel();return}
   const disabled=!s.supported||(named&&(!s.services_supported||!s.tagged));
   const hint=named?
    t('Сначала задайте имя и порт сервиса в консоли Tailscale. Для публикации нужны тег роутера и одобрение сети.','Define the service name and port in the Tailscale console first. Hosting requires a tagged router and tailnet approval.'):
    t('Доступ к приложению на роутере из сети Tailscale. Публичные порты Funnel здесь доступны только для просмотра.','Reach an application on this router within your tailnet. Public Funnel ports are read-only.');
   const notes=(s.warnings||[]).map(w=>panelMessage(w));
   if(!s.supported)notes.push(t('Serve недоступен. Проверьте подключение и версию Tailscale.','Serve unavailable. Check your connection and Tailscale version.'));
   else if(named&&(!s.services_supported||!s.tagged))notes.push(t('Нужны клиент с поддержкой Services, домен MagicDNS и тег роутера.','Requires Services support, a MagicDNS domain and a tagged router.'));
   if(named&&s.custom_controller)notes.push(t('Поддержка именованных сервисов зависит от вашего сервера управления.','Named services depend on support from your custom control server.'));
   const items=(s.rules||[]).filter(r=>!!r.service===named);
   const services=named?s.services||[]:[];
   const hosts=services.map((v,i)=>{
    const label=!v.advertised?t('Приостановлен','Paused'):v.approved?t('Одобрен','Approved'):t('Одобрение не подтверждено','Approval unconfirmed');
    const action=v.advertised?t('Приостановить','Pause'):t('Объявить','Advertise');
    return `<div class="serve-host"><strong>${E(v.service)}</strong>
     <span class="status-badge ${!v.advertised?'':v.approved?'good':'warn'}">${label}</span>
     ${v.editable&&s.supported&&s.services_supported&&(v.advertised||s.tagged)?`<button type="button" data-service="${i}" aria-label="${action} ${E(v.service)}">${action}</button>`:''}</div>`;
   }).join('');
   const headings=[t('Адрес в Tailscale','Tailnet address'),t('Назначение','Target'),t('Действия','Actions')];
   const rows=items.map((r,i)=>{
    const service=services.find(v=>v.service===r.service);
    const endpoint=r.address||[r.service,r.port,r.path].filter(Boolean).join(' ');
    const title=[r.service,endpoint].filter(Boolean).join(' · ');
    const readOnly=!s.supported||!r.editable||r.public||named&&!service?.editable;
    const last=service?.advertised&&items.filter(v=>v.service===r.service).length===1;
    const edit=!disabled&&!serveProtocolUnavailable(s,r.protocol)&&(!named||service?.advertised)&&/^(http|tcp):\/\/127\.0\.0\.1:\d+$/.test(r.target);
    const button=(key,label)=>`<button type="button" class="text-link" data-${key}="${i}" aria-label="${label} ${E(title)}">${label}</button>`;
    const actions=readOnly?t('Только чтение','Read only'):
     [edit?button('edit',t('Изменить','Edit')):'',last?`<small>${t('Перед удалением приостановите сервис.','Pause the service before deleting.')}</small>`:button('remove',t('Удалить','Delete'))].join(' ');
    return `<tr><td>${E(title)}<small>${E(serveProtocols[r.protocol]||r.protocol)} · ${E(r.port)}${r.public?' · Funnel':''}</small></td>
     <td data-label="${headings[1]}"><span>${E(r.target||'—')}${r.proxy_protocol?`<small>PROXY v${E(r.proxy_protocol)}</small>`:''}</span></td>
     <td>${actions}</td></tr>`;
   }).join('');
   body.innerHTML=`<div class="serve-tabs" role="group" aria-label="${t('Тип публикации','Publication type')}">
    <button type="button" data-tab="serve" aria-pressed="${!named}">Serve</button>
    <button type="button" data-tab="services" aria-pressed="${named}">Services</button>${canFunnel?'<button type="button" data-tab="funnel" aria-pressed="false">Funnel</button>':''}</div>
    <p class="muted">${hint}</p>${notes.map(n=>`<p class="note">${E(n)}</p>`).join('')}
    <button type="button" data-add class="primary" ${disabled?'disabled':''}>${t('Добавить правило','Add rule')}</button>
    ${hosts}${rows?`<div class="table-wrap"><table class="table fleet-table fleet-clients"><thead><tr>${headings.map(h=>`<th>${h}</th>`).join('')}</tr></thead><tbody>${rows}</tbody></table></div>`:`<p class="muted">${t('Нет правил','No rules')}</p>`}`;
   for(const b of body.querySelectorAll('[data-tab]'))b.onclick=()=>{
    if(b.dataset.tab==='funnel'){funnel=true;void load();return}
    named=b.dataset.tab==='services';
    list();
    body.querySelector('[aria-pressed=true]').focus();
   };
   body.querySelector('[data-add]').onclick=()=>editor();
   for(const b of body.querySelectorAll('[data-edit]'))b.onclick=()=>editor(items[b.dataset.edit]);
   for(const b of body.querySelectorAll('[data-remove]'))b.onclick=()=>{
    const {service,protocol,port,path}=items[b.dataset.remove];
    void plan({operation:'remove',service,protocol,port,path});
   };
   for(const b of body.querySelectorAll('[data-service]'))b.onclick=()=>{
    const v=services[b.dataset.service];
    void plan({operation:v.advertised?'drain':'advertise',service:v.service});
   };
  }
  function renderFunnel(){
   const hint={headscale:t('Funnel доступен только в официальной сети Tailscale. На этом роутере используется Headscale.','Funnel requires the official Tailscale network. This router uses Headscale.'),
    permission:t('У сети нет разрешения Funnel на доступные порты.','No Funnel grant for the available ports.'),
    busy:t('Нет свободных публичных портов.','No available public ports.'),
    https:t('Проверьте MagicDNS и сертификаты HTTPS.','Check MagicDNS and HTTPS certificates.')};
   const rules=s.rules||[];
   body.innerHTML=`<div class="serve-tabs" role="group" aria-label="Tailscale">
    <button type="button" data-tab="serve" aria-pressed="false">Serve</button>
    <button type="button" data-tab="services" aria-pressed="false">Services</button>
    <button type="button" aria-pressed="true" data-tab="funnel">Funnel</button></div>
    ${s.reason?`<p class="note">${Object.hasOwn(hint,s.reason)?hint[s.reason]:t('Проверьте подключение и разрешения Funnel.','Check connectivity and Funnel grants.')}</p>`:''}
    ${!s.reason&&s.ports?.length?`<form>
     <div class="serve-fields">
      <label>${t('Публичный порт HTTPS','Public HTTPS port')}<select name="port">${s.ports.map(port=>`<option value="${E(port)}">${E(port)}</option>`).join('')}</select></label>
      <label>${t('Порт HTTP на 127.0.0.1','HTTP port on 127.0.0.1')}<input type="number" inputmode="numeric" name="target" min="1024" max="65535" required></label>
     </div>
     <p class="note warn">${t('Все страницы приложения будут доступны из интернета без входа в Tailscale. Проверьте защиту приложения. Не публикуйте панели управления.','All application pages will be public without Tailscale login. Verify application security. Do not publish admin panels.')}</p>
     <label class="check-row"><input type="checkbox" name="public" required>${t('Разрешаю доступ из интернета','Allow public access')}</label>
     <button type="submit" class="primary">${t('Проверить','Review')}</button>
    </form>`:''}
    ${rules.map((r,i)=>`<div class="serve-host"><code>${E(r.address)}</code><span>127.0.0.1:${E(r.target_port)}</span>
     <button data-copy="${i}">${t('Копировать','Copy')}</button><button data-unpublish="${i}">${t('Закрыть доступ','Revoke access')}</button></div>`).join('')}
    ${s.foreign?`<p class="muted">${t('Чужие правила Funnel доступны через клиент Tailscale.','Use the Tailscale client to manage rules created elsewhere.')}</p>`:''}`;
   for(const tab of body.querySelectorAll('[data-tab]'))tab.onclick=()=>{
    if(tab.dataset.tab==='funnel'||dirty&&!window.confirm(t('Сбросить изменения?','Discard changes?')))return;
    funnel=false;named=tab.dataset.tab==='services';void load();
   };
   for(const b of body.querySelectorAll('[data-copy]'))b.onclick=()=>copyAddress(rules[b.dataset.copy].address,b);
   for(const b of body.querySelectorAll('[data-unpublish]'))b.onclick=()=>void plan({operation:'remove',port:rules[b.dataset.unpublish].port});
   const form=body.querySelector('form');
   if(!form)return;
   decorateFields(form);
   const fields=form.elements;
   form.oninput=form.onchange=e=>{dirty=true;if(e.target!==fields.public)fields.public.checked=false};
   form.onsubmit=e=>{
    e.preventDefault();
    if(form.reportValidity())void plan({operation:'publish',port:Number(fields.port.value),target_port:Number(fields.target.value),public:fields.public.checked});
   };
  }
  function editor(rule){
   status();
   reload.hidden=true;
   const locked=rule?'disabled':'';
   body.innerHTML=`<form>
    <h3>${rule?t('Изменение правила','Edit rule'):t('Новое правило','New rule')} · ${named?'Services':'Serve'}</h3>
    <p class="muted">${t('Локальное приложение должно слушать на 127.0.0.1. Для веб-приложений используется HTTP. Служебные порты недоступны.','The local application must listen on 127.0.0.1. Web targets use HTTP. Administrative ports are unavailable.')}</p>
    ${named?`<label>${t('Имя сервиса','Service name')}<input name="service" ${locked} required maxlength="67" placeholder="svc:web" autocapitalize="off" spellcheck="false" value="${E(rule?.service||'')}"></label>`:''}
    <div class="serve-fields">
    <label>${t('Протокол','Protocol')}<select name="protocol" ${locked}>${Object.entries(serveProtocols).map(([v,label])=>`<option value="${v}" ${rule?.protocol===v?'selected':''} ${serveProtocolUnavailable(s,v)?'disabled':''}>${label}</option>`).join('')}</select></label>
    <label>${t('Входной порт','Listening port')}<input name="port" type="number" inputmode="numeric" min="1" max="65535" required ${locked} value="${E(rule?.port||80)}"></label>
    <label>${t('Путь','Path')}<input name="path" maxlength="256" spellcheck="false" ${locked} value="${E(rule?.path||'/')}"></label>
    ${s.proxy_protocol_supported?`<label hidden>PROXY protocol<select name="proxy_protocol"><option value="0">${t('Выключен','Off')}</option>${[1,2].map(n=>`<option value="${n}" ${rule?.proxy_protocol===n?'selected':''}>v${n}</option>`).join('')}</select></label>`:''}
    <label>${t('Порт приложения','Application port')}<input name="target" type="number" inputmode="numeric" min="1024" max="65535" required placeholder="8000" value="${E(rule?.target?.split(':').pop()||'')}"></label></div>
    <div class="form-actions"><button type="submit" class="primary">${t('Проверить','Review')}</button>
    <button type="button" data-cancel>${cancel}</button></div></form>`;
   const form=body.querySelector('form'), f=form.elements;
   form.oninput=()=>{dirty=true};
   decorateFields(form);
   const web=()=>['http','https'].includes(f.protocol.value);
   function sync(){
    f.path.closest('label').hidden=!web();
    if(f.proxy_protocol)f.proxy_protocol.closest('label').hidden=web();
   }
   f.protocol.onchange=sync;
   sync();
   form.onsubmit=e=>{
    e.preventDefault();
    const draft={operation:rule?'update':'add',service:f.service?.value.trim()||'',protocol:f.protocol.value,port:Number(f.port.value),path:web()?f.path.value.trim()||'/':'',target:f.target.value};
    if(!web()&&f.proxy_protocol)draft.proxy_protocol=Number(f.proxy_protocol.value);
    void plan(draft);
   };
   bindCancel();
   form.querySelector('input:not(:disabled),select:not(:disabled)')?.focus();
  }
  function bindCancel(){
   body.querySelector('[data-cancel]').onclick=()=>{
    list();
    body.querySelector('[aria-pressed=true]').focus();
   };
  }
  async function plan(rule){
   if(!active()||busy)return;
   lock(true);
   status(t('Проверка…','Checking…'));
   try{
    const review=await send({action:'plan',rule:{...rule,revision:s.revision}});
    if(!active())return;
    if(review.problem){
     const msg=review.problem.startsWith('Укажите свободный локальный порт')?t(review.problem,'Choose an available local application port from 1024 to 65535. Administrative ports are reserved.'):panelMessage(review.problem);
     status(msg,true);
     return;
    }
    if(!/^[a-f0-9]{32}$/.test(review.ticket))throw Error(t('Обновите список правил.','Refresh the rule list.'));
    const labels={publish:t('Опубликовать через Funnel','Publish with Funnel'),remove:t('Удалить правило','Delete rule'),drain:t('Приостановить сервис','Pause service'),advertise:t('Объявить сервис','Advertise service'),update:t('Изменить правило','Edit rule'),add:t('Добавить правило','Add rule')};
    const value=v=>v==='Приостановлено'?t(v,'Paused'):v==='Включено'?t(v,'Enabled'):v||'—';
    status();
    dirty=true;
    reload.hidden=true;
    body.innerHTML=`<h3>${labels[rule.operation]}</h3><p>${E(review.name)}</p>
     <dl class="fleet-stats"><div><dt>${t('Сейчас','Before')}</dt><dd>${E(value(review.before))}</dd></div>
     <div><dt>${t('После изменения','After')}</dt><dd>${E(value(review.after))}</dd></div></dl>
     <p class="muted">${funnel?(rule.operation==='publish'?t('Все страницы приложения станут общедоступными.','All application pages will be public.'):t('Ссылка Funnel перестанет работать.','The Funnel link will stop working.')):['drain','advertise'].includes(rule.operation)?t('Изменятся все порты этого сервиса на выбранном роутере.','This affects all ports of this service on the selected router.'):t('Проверьте адрес и права доступа в сети Tailscale.','Check the address and tailnet access rules.')}</p>
     <div class="form-actions"><button type="button" class="primary" data-apply>${t('Подтвердить','Confirm')}</button><button type="button" data-cancel>${cancel}</button></div>`;
    bindCancel();
    body.querySelector('[data-apply]').onclick=()=>void apply(review.ticket);
   }catch(e){
    if(active())status(e.message,true);
   }finally{
    if(active()){
     lock(false);
     body.querySelector('[data-apply]')?.focus();
    }
   }
  }
  async function apply(ticket){
   if(!active()||busy)return;
   dirty=false;
   lock(true);
   body.replaceChildren();
   status(t('Применяем и проверяем…','Applying and verifying…'));
   try{
    const result=await send({action:'apply',ticket,confirm:true});
    if(!result?.ok)throw Error();
   }catch(e){
    if(active()){
     reload.hidden=false;
     lock(false);
     status([e.message,t('Результат не подтверждён. Обновите список перед повтором.','Result unconfirmed. Refresh the list before trying again.')].filter(Boolean).join(' '),true);
    }
    return;
   }
   if(active()){
    lock(false);
    reload.hidden=false;
    await load(t('Роутер подтвердил изменение.','Router confirmed the change.'));
   }
  }
  reload.onclick=()=>void load();
  void load();
  const dispose=()=>{closed=true};
  dispose.changed=()=>active()&&dirty;
  return dispose;
 }
 return {mount};
})();
