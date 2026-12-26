'use strict';

// The daemon owns the configuration. The UI holds only this page's draft and
// the revision it was based on. Review and apply go through normal panel jobs.
let serveTab='router';
let serveRead;
function cancelServeRead(){
 serveRead?.abort();
 serveRead=null;
}
const serveText=(ru,en)=>panelLanguage==='en'?en:ru;
const serveProtocols={http:'HTTP',https:'HTTPS',tcp:'TCP','tls-terminated-tcp':'TLS → TCP'};
function serveView(){
 const t=serveText;
 return intro(uiText("Порты и сервисы"),t('Для доступа из интернета используйте вкладку Funnel.','For public internet access, use the Funnel tab.'))+
 `<div class="serve-tabs" role="group" aria-label="${uiText('Порты и сервисы')}">
 <button data-serve-tab="router">${t('Роутер','Router')}</button><button data-serve-tab="services">${t('Сервисы','Services')}</button>
 <button data-serve-tab="lan">${t('Устройства LAN','LAN devices')}</button>
 <button data-serve-tab="domains">${t('Домены и nginx','Domains and nginx')}</button>
 <button data-serve-tab="shares">${t('Файлы и сайты','Files and sites')}</button>
 <button data-serve-tab="proxies">${t('Прокси','Proxies')}</button>
 <button data-serve-tab="funnel">Funnel</button>
 <button data-serve-tab="catalog">${t('Каталог сети','Network catalog')}</button>
 <button data-serve-tab="backups">${t('Копии правил','Rule backups')}</button>
 </div><section id="serve-content" aria-live="polite"></section>`;
}
function serveControl(action,id,label,shape,disabled=false){
 const drawing=shape==='edit'?'<path d="M4 20l5-1 12-12-4-4L5 15zM14 6l4 4"/>':
 shape==='remove'?'<path d="M3 6h18M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7m4-7v7"/>':'';
 const graphic=drawing?`<svg viewBox="0 0 24 24" class="icon" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round" stroke-linecap="round">${drawing}</svg>`:icon('copy');
 return `<button type="button" class="icon-button" data-serve="${action}" data-id="${id}" title="${E(label)}" aria-label="${E(label)}" ${disabled?'disabled':''}>${graphic}</button>`;
}
function serveList(s){
 const t=serveText, named=serveTab==='services';
 const disabled=!s.supported||(named&&(!s.tagged||!s.services_supported));
 const note=named?t('Сначала создайте сервис и укажите порт в консоли Tailscale. Для публикации нужны тег на роутере и одобрение сети.','Define the service and its port in the Tailscale console first. Hosting requires a tagged router and tailnet approval.'):
 t('Укажите порт в сети Tailscale и локальный порт приложения, например nginx.','Choose the tailnet port and the local port of your application, such as nginx.');
 const issues=[...s.warnings];
 if(named&&!s.services_supported)issues.push(t('Проверьте поддержку Services в клиенте и наличие домена MagicDNS.','Check that your client supports Services and that a MagicDNS suffix is available.'));
 if(named&&!s.tagged)issues.push(t('У роутера нет тега. Для обычной переадресации откройте вкладку «Роутер».','This router is untagged. Use the Router tab for ordinary port forwarding.'));
 if(named&&data.tailscale.prefs.ControlURL&&!/^https:\/\/(controlplane|login)\.tailscale\.com\/?$/.test(data.tailscale.prefs.ControlURL))issues.push(t('Подключён свой сервер управления. Возможность использовать именованные сервисы зависит от его поддержки Tailscale Services.','You are using a custom control server. Named services depend on its support for Tailscale Services.'));
 const items=s.rules.map((r,i)=>({...r,i})).filter(r=>!!r.service===named);
 const rows=items.map(r=>{
  const svc=s.services.find(v=>v.service===r.service);
  const readonly=!r.editable||!s.supported;
  const paused=svc&&!svc.advertised;
  const unavailable=serveProtocolUnavailable(s,r.protocol);
  const reserved=!named&&r.port>=42587&&r.port<=42589;
  const drainFirst=svc?.advertised&&items.filter(v=>v.service===r.service).length===1;
  const reason=r.reason?panelMessage(r.reason):drainFirst?t('Для удаления последнего правила приостановите сервис.','Pause the service before removing its last rule.'):
   unavailable?t('Сертификаты недоступны.','Certificates unavailable.'):reserved?t('Порт зарезервирован панелью.','The panel reserves this port.'):'';
  const address=r.address||[r.service,r.port,r.path].filter(Boolean).join(' ');
  return `<tr><td><div class="serve-endpoint"><span>${E(address)}</span>${r.address?serveControl('copy',r.i,t('Копировать адрес','Copy address')+' '+address):''}</div>
   ${r.public?'<span class="status-badge warn">Funnel</span>':''}
   ${reason?`<small>${E(reason)}</small>`:''}</td>
   <td>${E(serveProtocols[r.protocol]||r.protocol)} · ${E(r.port)}${r.proxy_protocol?`<small>PROXY v${E(r.proxy_protocol)}</small>`:''}</td><td>${E(r.target||'—')}</td>
   <td><div class="serve-tools">${readonly?`<small>${t('Только чтение','Read only')}</small>`:
    serveControl('edit',r.i,t('Изменить','Edit')+' '+address,'edit',paused||(named&&!s.tagged)||unavailable||reserved)+
    serveControl('remove',r.i,t('Удалить','Delete')+' '+address,'remove',drainFirst)}</div></td></tr>`;
 }).join('');
 const hosts=named?s.services.map((v,i)=>`<div class="serve-host"><strong>${E(v.service)}</strong>
 <span class="status-badge ${!v.advertised?'':v.approved?'good':'warn'}">${!v.advertised?t('Приостановлен','Paused'):v.approved?t('Одобрен','Approved'):t('Одобрение не подтверждено','Approval unconfirmed')}</span>
 ${v.editable&&s.supported?`<button data-serve="${v.advertised?'drain':'advertise'}" data-id="${i}" ${!v.advertised&&!s.tagged?'disabled':''}>${v.advertised?t('Приостановить','Pause'):t('Объявить','Advertise')}</button>`:''}</div>`).join(''):'';
 return `<h2>${named?t('Именованные сервисы','Named services'):t('Правила переадресации','Port forwarding rules')}</h2>
 <p class="serve-hint">${note} <a rel="noopener noreferrer" target="_blank" href="https://tailscale.com/docs/${named?'features/tailscale-services':'reference/tailscale-cli/serve'}">${t('Подробнее','Learn more')} ↗</a></p>
 ${issues.map(w=>`<p class="note">${E(panelMessage(w))}</p>`).join('')}
 <div class="actions"><button data-serve="new" class="primary" ${disabled?'disabled':''}><span aria-hidden="true">＋</span> ${t('Добавить правило','Add rule')}</button>
 <button data-serve="reload">${t('Обновить','Refresh')}</button></div>
 <div id="serve-edit"></div>${hosts}
 <div class="table-wrap"><table class="table serve-table"><thead><tr><th>${t('Адрес в сети Tailscale','Tailnet address')}</th><th>${t('Протокол и порт','Protocol and port')}</th><th>${t('Локальный адрес','Local target')}</th><th aria-label="${t('Действия','Actions')}"></th></tr></thead>
 <tbody>${rows||`<tr><td class="serve-empty" colspan="4">${named?t('Нет настроенных сервисов','No services configured'):t('Нет правил переадресации','No port forwarding rules')}</td></tr>`}</tbody></table></div>`;
}

function serveProtocolUnavailable(s,protocol){
 return protocol==='https'&&!s.https_supported||protocol==='tls-terminated-tcp'&&!(s.tls_tcp_supported??s.https_supported);
}
function servePreset(presets){
 const t=serveText;
 return `<label>${t('Шаблон','Preset')}<select name="preset"><option value="">${t('Вручную','Custom')}</option>
 ${presets.map(([label,protocol,port],i)=>`<option value="${i}">${E(label)} · ${port}</option>`).join('')}</select></label>`;
}
function serveDraft(form,params,action='serve',canSubmit=()=>true,section='serve'){
 const snapshot=()=>form.isConnected?JSON.stringify(params()):'';
 let baseline=snapshot();
 const editor={snapshot,changed:()=>baseline!==snapshot(),saved:value=>{baseline=value;}};
 settingsEditors.set(section,editor);
 const button=$('[type=submit]',form);
 let busy=false;
 const refresh=p=>{button.disabled=busy||!canSubmit(p);};
 form.onsubmit=async e=>{
  e.preventDefault();
  const p=params();
  if(busy||!canSubmit(p))return;
  busy=true;
  button.disabled=true;
  try{await plan(action,p,undefined,editor);}finally{busy=false;refresh(params());}
 };
 return refresh;
}
function serveEditor(s,rule,close){
 const t=serveText, named=serveTab==='services', locked=rule?'disabled':'';
 const limit=!rule&&Number.isInteger(s.range_limit)&&s.range_limit>1?s.range_limit:0;
 const presets=[['HTTP','http',80],['Home Assistant','http',8123],['Plex','http',32400],['MQTT','tcp',1883]];
 if(s.https_supported)presets.splice(1,0,['HTTPS','https',443]);
 const box=$('#serve-edit');
 box.innerHTML=`<form id="serve-form">
 <h3>${rule?t('Изменение правила','Edit rule'):t('Новое правило','New rule')}</h3>
 <div class="serve-fields">
 ${!named&&!rule?servePreset(presets):''}
 ${named?`<label>${t('Имя сервиса','Service name')}<input name="service" ${locked} required maxlength="67" placeholder="svc:web" autocapitalize="off" spellcheck="false" value="${E(rule?.service||'')}" list="serve-names"></label>
 <datalist id="serve-names">${s.services.filter(v=>v.advertised&&v.editable).map(v=>`<option value="${E(v.service)}"></option>`).join('')}</datalist>`:''}
 <label>${t('Протокол','Protocol')}<select name="protocol" ${locked}>${Object.entries(serveProtocols).map(([v,label])=>`<option value="${v}" ${rule?.protocol===v?'selected':''} ${serveProtocolUnavailable(s,v)?'disabled':''}>${label}</option>`).join('')}</select></label>
 <label>${t('Входной порт','Listening port')}<input name="port" type="number" inputmode="numeric" min="1" max="65535" required ${locked} value="${E(rule?.port||80)}"></label>
 ${limit?`<label>${t('Конец диапазона','Last port')}<input name="port_end" type="number" inputmode="numeric" min="2" max="65535" placeholder="${t('Необязательно','Optional')}" aria-describedby="serve-range-help"></label>`:''}
 <label>${t('Путь','Path')}<input name="path" maxlength="256" spellcheck="false" ${locked} value="${E(rule?.path||'/')}"></label>
 ${s.proxy_protocol_supported?`<label hidden>PROXY protocol<select name="proxy_protocol" aria-describedby="serve-proxy-help">
 <option value="0">${t('Выключен','Off')}</option><option value="1" ${rule?.proxy_protocol===1?'selected':''}>v1</option><option value="2" ${rule?.proxy_protocol===2?'selected':''}>v2</option></select></label>`:''}
 <label class="serve-target">${t('Локальный адрес','Local target')}<input name="target" required maxlength="320" spellcheck="false" autocapitalize="off" placeholder="8080" value="${E(rule?.target||'')}"></label>
 </div>
 <p class="muted small">${t('Введите порт приложения или локальный адрес, например 127.0.0.1:8080. Доступ получают устройства, которым это разрешено политикой сети.','Enter an application port or loopback address, such as 127.0.0.1:8080. Access is subject to tailnet policy.')}</p>
 ${limit?`<p class="muted small" id="serve-range-help">${t(`Для диапазона укажите последний входной порт. Панель создаст до ${limit} правил подряд, начиная с указанного локального порта.`,`For a range, enter the last listening port. The panel creates up to ${limit} rules using consecutive local ports starting at the target port.`)}</p>`:''}
 <p class="muted small" id="serve-proxy-help" hidden>${s.proxy_protocol_supported?t('PROXY передаёт приложению исходный IP и порт клиента. Включайте только при поддержке выбранной версии приложением.','PROXY sends the original client IP and port to the application. Enable it only if the application supports the selected version.'):t('Установленный клиент Tailscale не поддерживает PROXY protocol.','The installed Tailscale client does not support the PROXY protocol.')}</p>
 ${!s.https_supported?`<p class="muted small">${t('Для HTTPS и TLS → TCP нужны сертификаты Tailscale.','HTTPS and TLS → TCP require Tailscale certificates.')}</p>`:''}
 <div class="serve-preview"><output></output></div>
 <div class="actions"><button type="submit" class="primary">${t('Проверить','Review')}</button><button type="button" data-serve="cancel">${t('Отмена','Cancel')}</button></div>
 </form>`;
 const form=$('#serve-form'),f=form.elements;
 decorateFields(form);
 function params(){
  const raw=f.service?.value.trim()||'',protocol=f.protocol.value;
  const p={operation:rule?'update':'add',revision:s.revision,service:raw&&!raw.startsWith('svc:')?'svc:'+raw:raw,protocol,
   port:Number(f.port.value),path:protocol.startsWith('http')?f.path.value.trim()||'/':'',target:f.target.value.trim()};
  if(f.port_end?.value)p.port_end=Number(f.port_end.value);
  if(!protocol.startsWith('http')&&f.proxy_protocol&&(f.proxy_protocol.value!=='0'||rule?.proxy_protocol))p.proxy_protocol=Number(f.proxy_protocol.value);
  return p;
 }
 serveDraft(form,params);
 function preview(){
  const p=params(),web=p.protocol.startsWith('http');
  f.path.closest('label').hidden=!web;
  if(f.proxy_protocol)f.proxy_protocol.closest('label').hidden=web;
  $('#serve-proxy-help',form).hidden=web;
  const host=named?(p.service||'svc:web').slice(4)+'.'+s.magic_dns_suffix:s.dns_name;
  const end=p.port_end??p.port,span=end-p.port;
  const reserved=!named&&p.port<=42589&&end>=42587;
  const invalid=p.port_end!==undefined&&(!Number.isInteger(span)||span<1||span>=limit||end>65535);
  const port=span===0&&((p.protocol==='http'&&p.port===80)||(p.protocol==='https'&&p.port===443))?'':':'+(p.port||'…')+(span?'–'+end:'');
  let target=/^\d+$/.test(p.target)?'127.0.0.1:'+p.target:p.target;
  const parts=target.match(/^((?:(?:http|https|tcp):\/\/)?(?:127\.0\.0\.1|localhost|\[::1\]):)([1-9]\d{0,4})(\/.*)?$/);
  const badTarget=span>0&&p.target&&(!parts||Number(parts[2])+span>65535);
  const rangeError=invalid?t(`Укажите от 2 до ${limit} последовательных портов.`,`Enter 2 to ${limit} consecutive ports.`):'';
  const portError=reserved?t('Порты 42587–42589 зарезервированы панелью.','The panel reserves ports 42587–42589.'):'';
  const targetError=badTarget?t('Проверьте локальный адрес и диапазон портов от 1 до 65535.','Check the local address and port range from 1 to 65535.'):'';
  f.port_end?.setCustomValidity(rangeError);
  f.port.setCustomValidity(portError);
  f.target.setCustomValidity(targetError);
  if(span>0&&parts)target=parts[1]+parts[2]+'–'+(Number(parts[2])+span)+(parts[3]||'');
  const proxy=p.proxy_protocol?' · PROXY v'+p.proxy_protocol:'';
  $('output',form).textContent=rangeError||portError||targetError||((web?p.protocol+'://':'')+host+port+p.path+' → '+(target||'…')+proxy);
 }
 form.oninput=e=>{
  if(f.preset&&e.target!==f.preset)f.preset.value='';
  preview();
 };
 if(f.preset)f.preset.onchange=()=>{
  const preset=presets[f.preset.value];
  if(!preset)return;
  const [,protocol,port]=preset;
  f.protocol.value=protocol;
  if(f.port_end)f.port_end.value='';
  if(f.proxy_protocol)f.proxy_protocol.value='0';
  f.port.value=port;
  f.target.value=protocol==='https'?'https://127.0.0.1:443':port;
  preview();
 };
 f.protocol.onchange=()=>{
  if(f.proxy_protocol&&f.protocol.value.startsWith('http'))f.proxy_protocol.value='0';
  if(f.port.value==='80'&&f.protocol.value==='https')f.port.value='443';
  else if(f.port.value==='443'&&f.protocol.value==='http')f.port.value='80';
  preview();
 };
 preview();
 $('[data-serve=cancel]',form).onclick=()=>{close();$('[data-serve=new]')?.focus();};
 (rule?f.target:named?f.service:f.protocol).focus();
}
function lanServiceBadge(active,enabled){
 const t=serveText;
 const status=active?t('Активно','Active'):enabled?t('Неактивно','Inactive'):t('Выключено','Off');
 return `<span class="status-badge ${active?'good':enabled?'warn':''}">${status}</span>`;
}
function lanServiceList(s){
 const t=serveText, peers=new Map(s.peers.map(p=>[p.id,p]));
 const rows=s.rules.map((r,i)=>{
  const recipients=r.peers.map(id=>{
   const peer=peers.get(id);
   return E(peer?peer.name||peer.ip:id+' · '+t('узел отсутствует','missing peer'));
  });
  const label=t('Правило','Rule')+' '+r.name;
  return `<tr>
   <td><strong>${E(r.name)}</strong>
    <div class="serve-endpoint"><span>${E(r.address)}</span>${r.address?serveControl('copy',i,t('Копировать адрес','Copy address')+' '+r.address):''}</div>
    ${r.issue?`<span class="error">${E(panelMessage(r.issue))}</span>`:''}
    <small role="status" data-check-result></small></td>
   <td>${E(r.protocol.toUpperCase())} · ${E(r.ip)}:${E(r.target_port)}<small>${E(r.mac)}</small></td>
   <td>${recipients.length>2?`<details><summary>${t('Разрешённые узлы','Allowed peers')} · ${recipients.length}</summary>${recipients.join('<br>')}</details>`:
    `<small class="lan-peers-caption">${t('Разрешённые узлы','Allowed peers')}</small>${recipients.join(', ')||'—'}`}</td>
   <td><label class="check-row"><input data-serve="toggle" data-id="${i}" type="checkbox" role="switch" aria-label="${E(label)}" ${r.enabled?'checked':''}>
   ${lanServiceBadge(r.active,r.enabled)}</label></td>
   <td><div class="serve-tools">
    <button class="text-link" data-serve="check" data-id="${i}" aria-label="${E(t('Проверить','Check')+' '+r.name)}">${t('Проверить','Check')}</button>
    ${serveControl('edit',i,t('Изменить','Edit')+' '+r.name,'edit')}${serveControl('remove',i,t('Удалить','Delete')+' '+r.name,'remove')}</div></td>
  </tr>`;
 }).join('');
 const notes=[...s.warnings];
 if(!s.clients.length)notes.push(t('У роутера нет устройств LAN с известными IP и MAC. Подключите устройство и обновите список.','No LAN devices with both an IP and MAC address. Connect a device and refresh the list.'));
 if(!s.peers.length)notes.push(t('В сети Tailscale нет других узлов для выбора.','There are no other Tailscale peers to select.'));
 return `<h2>${t('Доступ к устройствам LAN','Access to LAN devices')}</h2>
  <p class="serve-hint">${t('Роутер перенаправляет TCP-соединения от выбранных узлов Tailscale на один порт устройства. Для каждого активного правила нужен отдельный входной порт.','The router forwards TCP connections from selected Tailscale peers to one port on a LAN device. Each active rule needs a unique listening port.')}</p>
  ${notes.map(w=>`<p class="note">${E(panelMessage(w))}</p>`).join('')}
  <div class="actions"><button data-serve="new" class="primary" ${!s.clients.length||!s.peers.length?'disabled':''}><span aria-hidden="true">＋</span> ${t('Добавить правило','Add rule')}</button>
   <button data-serve="reload">${t('Обновить','Refresh')}</button></div>
  <div id="serve-edit"></div>
  <div class="table-wrap"><table class="table serve-table lan-service-table"><thead><tr>
   <th>${t('Адрес в сети Tailscale','Tailnet address')}</th><th>${t('Устройство LAN','LAN device')}</th><th>${t('Разрешённые узлы','Allowed peers')}</th>
   <th>${t('Состояние','Status')}</th><th aria-label="${t('Действия','Actions')}"></th></tr></thead>
  <tbody>${rows||`<tr><td class="serve-empty" colspan="5">${t('Нет правил доступа к устройствам LAN','No LAN access rules')}</td></tr>`}</tbody></table></div>
  ${rows?`<p class="small muted lan-check-hint">${t('Роутер проверяет TCP-порт устройства и A-запись указанного домена. Чтобы проверить доступ через Tailscale, откройте приложение с разрешённого узла.','The router checks the device TCP port and any custom DNS A record. To verify Tailscale access, open the application from an allowed peer.')}</p>`:''}`;
}
async function checkLanService(s,rule,button){
 const t=serveText,result=$('[data-check-result]',button.closest('tr'));
 button.disabled=true;
 result.textContent=t('Идёт проверка…','Checking…');
 try{
  const c=await api('/api/lan-service-check',{revision:s.revision,id:rule.id});
  if(!button.isConnected)return;
  $('.status-badge',button.closest('tr')).outerHTML=lanServiceBadge(c.active,rule.enabled);
  const dns={none:'',match:t('DNS совпадает','DNS matches'),mismatch:t('DNS не совпадает','DNS mismatch'),unknown:t('DNS не удалось проверить','DNS check inconclusive')};
  result.textContent=[
   c.reachable?t('TCP доступен','TCP reachable')+` (${c.latency_ms} ${t('мс','ms')})`:t('TCP недоступен','TCP unreachable'),
   c.active?t('правило активно','rule active'):t('правило неактивно','rule inactive'),dns[c.dns]
  ].filter(Boolean).join(' · ');
 }catch(e){result.textContent=e.message;}
 finally{button.disabled=false;}
}

function lanServiceEditor(s,rule,close){
 const t=serveText,online=v=>v?t('В сети','Online'):t('Не в сети','Offline');
 const presets=[['HTTP','http',80],['HTTPS','https',443],['Home Assistant','http',8123],['Plex','http',32400],
  ['Synology DSM · HTTPS','https',5001],[t('Камера · RTSP','Camera · RTSP'),'tcp',554],['RDP','tcp',3389]];
 const selected=rule?s.clients.findIndex(c=>c.mac===rule.mac&&c.ip===rule.ip):-1;
 const peers=new Set(rule?.peers||[]);
 const missing=[...peers].filter(id=>!s.peers.some(p=>p.id===id));
 const portField=(name,title,value)=>`<label>${title}<input name="${name}" type="number" inputmode="numeric" min="1" max="65535" required value="${E(value||80)}"></label>`;
 $('#serve-edit').innerHTML=`<form id="serve-form" class="lan-service-form">
  <h3>${rule?t('Изменение правила','Edit rule'):t('Новое правило','New rule')}</h3>
  <div class="serve-fields">
   <label class="serve-target">${t('Устройство LAN','LAN device')}<select name="client" required>
    <option value="">${t('Выберите устройство','Select a device')}</option>
    ${s.clients.map((c,i)=>`<option value="${i}" ${i===selected?'selected':''}>${E([c.name,c.ip,c.mac,c.segment,online(c.online)].filter(Boolean).join(' · '))}</option>`).join('')}
   </select></label>
   <label class="serve-target">${t('Название правила','Rule name')}<input name="name" required maxlength="64" value="${E(rule?.name)}" placeholder="${t('Камера в гараже','Garage camera')}"></label>
   ${servePreset(presets)}
   <label>${t('Протокол','Protocol')}<select name="protocol">${['http','https','tcp'].map(p=>`<option value="${p}" ${rule?.protocol===p?'selected':''}>${serveProtocols[p]}</option>`).join('')}</select></label>
   ${portField('port',t('Порт Tailscale','Tailscale port'),rule?.port)}
   ${portField('target_port',t('Порт устройства','Device port'),rule?.target_port)}
   <label class="serve-target">${t('Домен для ссылки','Link domain')}<input name="domain" maxlength="253" spellcheck="false" autocapitalize="off" placeholder="${t('Необязательно','Optional')}" value="${E(rule?.domain)}"></label>
   <p class="serve-target muted small">${t('Для своего домена создайте у DNS-провайдера A-запись на IPv4 роутера в Tailscale','For a custom domain, point its A record to the router’s Tailscale IPv4 in your DNS settings')} <strong>${E(s.ip||'—')}</strong>.</p>
  </div>
  ${rule&&selected<0?`<p class="note warn">${t('Сохранённая пара IP и MAC отсутствует. Выберите устройство заново.','The saved IP and MAC pair is missing. Select the device again.')} ${E(rule.ip)} · ${E(rule.mac)}</p>`:''}
  <p class="small muted" data-tls hidden>${t('Роутер передаёт TLS без расшифровки. Сертификат на устройстве должен подходить для имени в ссылке.','The router passes TLS through unchanged. The device certificate must match the name in the link.')}</p>
  <div class="serve-preview"><output></output></div>
  <fieldset>
   <legend>${t('Разрешённые узлы Tailscale','Allowed Tailscale peers')}</legend>
   ${missing.length?`<p class="note warn">${t('Этих узлов уже нет в сети. При сохранении они будут исключены.','These peers are no longer in the network and will be removed on save.')} ${E(missing.join(', '))}</p>`:''}
   ${s.peers.length>6?`<label>${t('Поиск по имени или IP','Find by name or IP')}<input type="search" name="filter"></label>`:''}
   <div class="lan-service-peers">${s.peers.map(p=>`<label class="check-row"><input type="checkbox" name="peers" value="${E(p.id)}" ${peers.has(p.id)?'checked':''}>
    <span>${E(p.name||p.id)}<small>${E(p.ip)} · ${online(p.online)}</small></span></label>`).join('')}</div>
   <p class="small muted" role="status" data-peer-count></p>
  </fieldset>
  <label class="check-row"><input name="enabled" type="checkbox" ${rule?.enabled?'checked':''}><span>${t('Включить правило','Enable rule')}</span></label>
  <div class="actions"><button type="submit" class="primary">${t('Проверить изменения','Review changes')}</button><button type="button" data-serve="cancel">${t('Отмена','Cancel')}</button></div>
 </form>`;
 const form=$('#serve-form'),f=form.elements;
 decorateFields(form);
 const choices=$$('[name=peers]',form);
 choices.forEach(input=>input.removeAttribute('role'));
 const params=()=>{
  const client=s.clients[f.client.value];
  return {operation:'save',revision:s.revision,id:rule?.id||'',name:f.name.value.trim(),mac:client?.mac||'',ip:client?.ip||'',
   protocol:f.protocol.value,port:Number(f.port.value),target_port:Number(f.target_port.value),domain:f.domain.value.trim().toLowerCase().replace(/\.$/,''),
   peers:choices.filter(p=>p.checked).map(p=>p.value),enabled:f.enabled.checked};
 };
 const refresh=serveDraft(form,params,'lan-service',p=>s.clients.length>0&&p.peers.length>=1&&p.peers.length<=64);
 function preview(){
  const p=params(),web=p.protocol!=='tcp';
  const host=p.domain||s.dns_name||s.ip||'…';
  $('output',form).textContent=(web?p.protocol+'://':'')+host+':'+(p.port||'…')+' → '+(p.ip||'…')+':'+(p.target_port||'…');
  $('[data-tls]',form).hidden=p.protocol!=='https';
  const reserved=[22,53,222,8092,42587,42588,42589,5252,Number(data.config?.port)].includes(p.port);
  f.port.setCustomValidity(reserved?t('Этот порт зарезервирован. Выберите другой.','This port is reserved. Choose another port.'):'');
  f.name.setCustomValidity(!p.name?t('Введите название правила.','Enter a rule name.'):'');
  const valid=!f.domain.value.trim()||(/\.[a-z0-9-]*[a-z][a-z0-9-]*$/.test(p.domain)&&p.domain.split('.').every(part=>/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(part)));
  f.domain.setCustomValidity(valid?'':t('Введите домен латиницей без протокола, порта и пути.','Enter an ASCII domain without a scheme, port or path.'));
  const n=p.peers.length;
  $('[data-peer-count]',form).textContent=n>64?t('Выберите не более 64 узлов.','Choose up to 64 peers.'):
   n?t('Выбрано','Selected')+` · ${n} / 64`:t('Выберите хотя бы один узел.','Choose at least one peer.');
  refresh(p);
 }
 form.oninput=e=>{
  if(e.target===f.filter){
   const key=f.filter.value.trim().toLowerCase();
   for(const c of choices)c.parentElement.hidden=!c.parentElement.textContent.toLowerCase().includes(key);
   return;
  }
  if([f.port,f.target_port,f.protocol].includes(e.target))f.preset.value='';
  preview();
 };
 let autoName='';
 f.preset.onchange=()=>{
  const preset=presets[f.preset.value];
  if(!preset)return;
  const [label,protocol,port]=preset;
  f.protocol.value=protocol;
  f.port.value=f.target_port.value=port;
  if(!f.name.value||f.name.value===autoName)f.name.value=autoName=label;
  preview();
 };
 $('[data-serve=cancel]',form).onclick=()=>{close();$('[data-serve=new]')?.focus();};
 preview();
 f.client.focus();
}

async function bindServe(){
 const t=serveText,root=$('#serve-content');
 if(!root)return;
 const tabs=$$('[data-serve-tab]');
 let state,request=0;
 const modules={catalog:()=>serviceCatalog,domains:()=>serviceDomains,backups:()=>serviceBackups,shares:()=>serviceShares,proxies:()=>serviceShares,funnel:()=>serviceFunnel};
 function close(){
  settingsEditors.delete('serve');
  $('#serve-edit',root)?.replaceChildren();
 }
 function discard(){
  if(settingsEditors.get('serve')?.changed()&&!window.confirm(t('Сбросить изменения в правиле?','Discard changes to this rule?')))return false;
  close();
  return true;
 }
 function select(){
  tabs.forEach(b=>b.setAttribute('aria-pressed',String(b.dataset.serveTab===serveTab)));
  if(!state)return;
  const extra=modules[serveTab]?.();
  if(extra){
   root.innerHTML=extra.render(state);
   extra.bind(root,state,load,close);
  }else root.innerHTML=serveTab==='lan'?lanServiceList(state):serveList(state);
 }
 async function load(){
  if(!root.isConnected)return;
  cancelServeRead();
  const controller=serveRead=new AbortController();
  const id=++request,lan=serveTab==='lan';
  state=null;
  select();
  root.textContent=lan?t('Чтение устройств LAN…','Reading LAN devices…'):t('Загрузка…','Loading…');
  try{
   const next=await api(modules[serveTab]?'/api/service-'+serveTab:lan?'/api/lan-services':'/api/serve',
    undefined,AbortSignal.any([controller.signal,AbortSignal.timeout(45000)]));
   if(controller.signal.aborted||!root.isConnected||id!==request)return;
   if(lan){
    next.clients=(next.clients||[]).filter(c=>c.mac&&c.ip);
    next.peers=(next.peers||[]).filter(p=>p.id);
    next.rules=next.rules||[];
    next.warnings=next.warnings||[];
   }
   state=next;
   select();
  }catch(e){
   if(!controller.signal.aborted&&root.isConnected&&id===request)root.innerHTML=`<p class="error" role="alert">${E(e.message)}</p><button data-serve="reload">${t('Повторить','Try again')}</button>`;
  }finally{
   if(serveRead===controller)serveRead=null;
  }
 }
 tabs.forEach(b=>b.onclick=()=>{
  if(serveTab===b.dataset.serveTab||!discard())return;
  const previous=serveTab;
  serveTab=b.dataset.serveTab;
  if(serveTab==='lan'||previous==='lan'||modules[serveTab]||modules[previous]||!state)void load();
  else select();
 });
 root.onclick=e=>{
  const b=e.target.closest('[data-serve]');
  if(!b||b.disabled)return;
  const op=b.dataset.serve,i=Number(b.dataset.id);
  if(op==='reload'){if(discard())void load();return;}
  if(!state||op==='cancel')return;
  const r=state.rules[i];
  if(op==='copy'){void copyAddress(r.address,b);return;}
  if(op==='check'){void checkLanService(state,r,b);return;}
  if(op==='toggle')e.preventDefault(); // Keep the saved switch position until the reviewed job succeeds.
  if(!discard())return;
  if(serveTab==='lan'){
   if(op==='new'||op==='edit'){lanServiceEditor(state,r,close);return;}
   const params={operation:op,revision:state.revision,id:r.id};
   if(op==='toggle')params.enabled=!r.enabled;
   void plan('lan-service',params);
   return;
  }
  if(op==='new'||op==='edit'){serveEditor(state,r,close);return;}
  if(op==='remove'){
   const {service,protocol,port,path}=r;
   void plan('serve',{operation:op,revision:state.revision,service,protocol,port,path});
  }else if(op==='drain'||op==='advertise'){
   void plan('serve',{operation:op,revision:state.revision,service:state.services[i].service});
  }
 };
 return load();
}
