'use strict';

// Deliberately separate from the dashboard, drafts, restore and saved profiles.
// Only the active view knows the upstream credential. No persisted reconnect.
const networkAdmin=(()=>{
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const title=()=>uiText('Управление сетью');
 const cloud='https://api.tailscale.com';
 const secure=()=>window.isSecureContext&&(location.protocol==='https:'||
  (location.protocol==='http:'&&['127.0.0.1','[::1]'].includes(location.hostname)));
 // Match adminOrigin's public IPv4 check for literal addresses. DNS answers
 // and the actual dial target are verified separately on the router.
 function allowedHost(host){
  if(!host.includes('.')||host.length>253||host==='api.tailscale.com')return false;
  const parts=host.split('.');
  if(!parts.every(p=>/^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(p)))return false;
  if(parts.length!==4||!parts.every(p=>/^\d+$/.test(p)))return true;
  const [a,b,c]=parts.map(Number);
  return !(a===0||a===10||a===127||a>=224||
   (a===100&&b>=64&&b<=127)||(a===169&&b===254)||(a===172&&b>=16&&b<=31)||
   (a===192&&(b===168||(b===0&&(c===0||c===2))||(b===88&&c===99)))||
   (a===198&&(b===18||b===19||(b===51&&c===100)))||(a===203&&b===0&&c===113));
 }
 const view=()=>intro(title(),t('Устройства, маршруты и пользователи Headscale или Tailscale.','Manage devices, routes and users in Headscale or Tailscale.'))+
  '<div id="admin-shell"></div>';
 const formatDate=s=>s&&Date.parse(s)>0?new Date(s).toLocaleString(panelLocale,{dateStyle:'medium',timeStyle:'short'}):'—';
 const exitRoutes=['0.0.0.0/0','::/0'];
 const exitRoute=cidr=>exitRoutes.includes(cidr);
 const routesFor=node=>[...new Set([...node.advertised,...node.approved])];
 const deviceName=node=>node.name||node.hostname||node.id;
 const userName=u=>[u.name||u.displayName,u.email!==u.name&&u.email].filter(Boolean).join(' · ')||u.id;
 const actionButton=(id,label,style='')=>`<button type="button" class="${style}" id="${id}">${label}</button>`;
 const slots=(name,text,placeholder='',extra='')=>`<label>${text}<input id="admin-${name}" autocomplete="off" spellcheck="false" autocapitalize="off" placeholder="${E(placeholder)}" required ${extra}></label>`;
 const password=(name,text)=>slots(name,text,'','type="password" maxlength="4096"');
 const clear=el=>{for(const input of $$('input[type=password]',el))input.value=''};
 const ttl=10*60*1000;
 let abandon=null;
 function reset(){abandon?.()}
 window.addEventListener('pagehide',reset);
 window.addEventListener('pageshow',e=>{
  if(e.persisted&&page==='admin'&&session.authenticated&&$('#admin-shell'))bind();
 });

 function localHelp(root){
  const host=location.hostname.replace(/^\[|\]$/g,''),port=location.port||'80';
  if(!/^[a-z0-9][a-z0-9.-]*$|^[0-9a-f:]+$/i.test(host)){
   root.innerHTML=`<p class="note warn">${t('Откройте панель по HTTPS или через локальный SSH-туннель.','Open the panel over HTTPS or a local SSH tunnel.')}</p>`;
   return;
  }
  root.innerHTML=`<section class="surface admin-guide">
    <h2>${t('Защищённое подключение','Secure connection')}</h2>
    <p>${t('По HTTP внутри сети ввод токена заблокирован. Откройте панель по HTTPS или подключитесь к роутеру через SSH.','Token entry is blocked on plain HTTP over the network. Open the panel over HTTPS or connect to the router over SSH.')}</p>
    <ol>
     <li>${t('Скопируйте команду и выполните её на своём компьютере в PowerShell или терминале.','Copy the command and run it in PowerShell or a terminal on your computer.')}
      <div class="admin-forward">
       <label>${t('Порт на компьютере','Local port')}<input id="admin-port" type="number" value="18092" min="1024" max="65535" required></label>
       <label>${t('Порт SSH на роутере','Router SSH port')}<input id="admin-ssh-port" type="number" value="222" min="1" max="65535" required></label>
      </div>
      <p class="error" id="admin-port-error" role="alert"></p>
      <div class="admin-command"><code id="admin-ssh"></code>${actionButton('admin-copy',t('Скопировать','Copy'))}</div>
     </li>
     <li>${t('Проверьте ключ SSH роутера, войдите и оставьте терминал открытым. Убедитесь, что порт не занят.','Verify the router SSH key, sign in and leave the terminal open. Make sure the port is free.')}</li>
     <li>${t('Откройте панель через туннель, войдите и проверьте имя роутера. После работы закройте туннель сочетанием Ctrl+C.','Open the panel through the tunnel, sign in and check the router name. When finished, close the tunnel with Ctrl+C.')}
      <div class="admin-open"><a class="button primary" id="admin-local" target="_blank" rel="noopener noreferrer">${t('Открыть через SSH','Open via SSH')}</a><code id="admin-address"></code></div>
     </li>
    </ol>
    <p class="small muted">${t('Для одновременной работы с другим роутером выберите другой локальный порт и отдельный профиль браузера.','To manage another router at the same time, use a different local port and a separate browser profile.')}</p>
   </section>`;
  decorateFields(root);
  const local=$('#admin-port'),remote=$('#admin-ssh-port'),cmd=$('#admin-ssh'),copy=$('#admin-copy'),link=$('#admin-local');
  function configure(){
   const ok=local.validity.valid&&remote.validity.valid;
   const dest=ok?`http://127.0.0.1:${local.valueAsNumber}/#admin`:'';
   cmd.textContent=ok?`ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:${local.valueAsNumber}:127.0.0.1:${port} -p ${remote.valueAsNumber} root@${host}`:'';
   $('#admin-port-error').textContent=ok?'':t('Проверьте номера портов.','Check both port numbers.');
   $('#admin-address').textContent=dest;
   if(ok)link.href=dest;else link.removeAttribute('href');
   link.setAttribute('aria-disabled',String(!ok));
   copy.disabled=!ok;
  }
  local.oninput=remote.oninput=configure;
  configure();
  copy.onclick=()=>{
   try{copySelection(cmd.textContent,cmd);toast(t('Команда скопирована','Command copied'))}
   catch{toast(t('Выделите команду и скопируйте вручную.','Select the command and copy it manually.'),true)}
  };
 }

 function bind(){
  reset();
  const root=$('#admin-shell'),owner=session;
  if(!secure()){localHelp(root);return}
  let login=null,state=null,flight=null,timer,deadline,stale=false;
  let section='devices',query='',dialog=null;
  const alive=()=>root.isConnected&&session===owner&&session.authenticated&&abandon===dispose;
  const connected=()=>alive()&&!!login;
  function forget(){
   clearTimeout(timer);
   flight?.abort();flight=null;
   if(login)login.token='';
   login=null;state=null;query='';section='devices';stale=false;
   clear(root);
   dialog?.close();dialog=null;
   root.removeAttribute('aria-busy');
   root.replaceChildren();
  }
  function dispose(){
   abandon=null;
   document.removeEventListener('visibilitychange',checkTime);
   forget();
  }
  function checkTime(){
   if(alive()&&(login||$('#admin-token')?.value)&&deadline<=Date.now())signIn(t('Сеанс управления завершён. Введите токен заново.','Administration session ended. Enter the token again.'));
  }
  function renew(){
   clearTimeout(timer);deadline=Date.now()+ttl;
   timer=setTimeout(checkTime,ttl);
  }
  abandon=dispose;
  document.addEventListener('visibilitychange',checkTime);
  function signIn(message='',target=null){
   forget();
   const router=data?.tailscale?.self?.HostName||data?.tailscale?.prefs?.Hostname||'';
   const active=data?.tailscale?.prefs?.ControlURL||'';
   let server='',official=false;
   try{
    const url=new URL(active);
    official=['controlplane.tailscale.com','login.tailscale.com'].includes(url.hostname);
    if(url.protocol==='https:'&&!url.username&&!url.password&&!official&&url.pathname==='/'&&!url.search&&!url.hash)server=url.origin;
   }catch{}
   if(target){
    official=target.provider==='tailscale';
    if(!official)server=target.server;
   }
   root.innerHTML=`<section class="surface admin-connect">
    <h2>${t('Доступ администратора','Administrator access')}</h2>
    ${router?`<p>${t('Роутер','Router')} · <strong>${E(router)}</strong></p>`:''}
    <p>${t('Проверьте адрес сервера. Для управления нужен API-токен администратора. Ключ для подключения устройств не подходит.','Verify the server address. You need an administrator API token. Device registration keys cannot be used.')}</p>
    <form id="admin-login" autocomplete="off">
     <label>${t('Сервис','Service')}<select id="admin-provider"><option value="headscale">Headscale 0.30+</option><option value="tailscale" ${official?'selected':''}>Tailscale</option></select></label>
     ${slots('server',uiText('Сервер управления'),'https://headscale.example.org','type="url" maxlength="256"')}
     <label class="check-row" id="admin-trust"><input id="admin-trusted" type="checkbox"><span>${t('Подтверждаю адрес сервера Headscale','I trust this Headscale server')}<small id="admin-destination" dir="ltr"></small></span></label>
     ${password('token',t('API-токен администратора','Administrator API token'))}
     <p class="muted small">${t('Панель забудет токен при выходе из раздела или через 10 минут без запросов к серверу.','The panel forgets the token when you leave this page or after 10 minutes without an API request.')}</p>
     <p id="admin-sign-error" role="alert" class="error">${E(message)}</p>
     <button id="admin-connect" class="primary" type="submit">${t('Подключиться','Connect')}</button>
    </form>
    <details><summary>${t('Где получить токен?','How do I get a token?')}</summary>
     <p id="admin-head-help">${t('Выполните на сервере Headscale 0.30 для выпуска ключа на 90 дней.','Run this on the Headscale 0.30 server to issue a key valid for 90 days.')} <code>headscale api keys create -e 90d</code></p>
     <p id="admin-ts-help"><a href="https://console.tailscale.com/admin/settings/keys" target="_blank" rel="noopener noreferrer">${t('Открыть раздел Keys в Tailscale','Open Keys in Tailscale')}</a> · API access tokens</p>
    </details>
   </section>`;
   decorateFields(root);
   const form=$('#admin-login'),provider=$('#admin-provider'),address=$('#admin-server'),token=$('#admin-token');
   const submit=$('#admin-connect'),err=$('#admin-sign-error');
   const trust=$('#admin-trusted');
   let trusted='';
   function destination(){
    if(provider.value==='tailscale')return cloud;
    try{
     const candidate=address.value.trim().replace(/\/$/,'').toLowerCase();
     const u=new URL(candidate);
     if(u.protocol==='https:'&&(u.origin===candidate||u.origin+':443'===candidate)&&
      (!u.port||u.port==='8443')&&allowedHost(u.hostname))return u.origin;
    }catch{}
    return '';
   }
   function trustChanged(){
    trusted=trust.checked?destination():'';
    token.value='';token.disabled=submit.disabled=!trusted;
    renew();
   }
   function addressChanged(){
    const ts=provider.value==='tailscale',url=destination();
    $('#admin-trust').hidden=ts;
    $('#admin-destination').textContent=url||t('Укажите домен или публичный IPv4 с https:// без пути и параметров. Доступны порты 443 и 8443.','Enter an https:// domain or public IPv4 address without a path or parameters. Use port 443 or 8443.');
    trust.checked=ts;trust.disabled=!url;
    trustChanged();
   }
   function chooseServer(){
    const ts=provider.value==='tailscale';
    address.readOnly=ts;address.value=ts?cloud:server;
    addressChanged();
    $('#admin-head-help').hidden=ts;
    $('#admin-ts-help').hidden=!ts;
   }
   chooseServer();
   provider.onchange=()=>{chooseServer();err.textContent=''};
   address.oninput=addressChanged;
   trust.onchange=trustChanged;
   token.oninput=renew;
   form.onsubmit=async e=>{
    e.preventDefault();
    if(flight||!alive()||!secure())return;
    if(deadline<=Date.now()){checkTime();return}
    const candidate=destination();
    if(!candidate||candidate!==trusted){addressChanged();address.focus();return}
    const key=token.value.trim();token.value='';
    if(!key){token.focus();return}
    if((provider.value==='headscale'&&/^tskey-/.test(key))||(provider.value==='tailscale'&&/^hskey-/.test(key))||
       /^(?:hskey-(?:auth|authreq)|tskey-(?:auth|client))-/.test(key)){
     err.textContent=t('Нужен API-токен выбранного сервиса. Проверьте тип ключа.','Enter an API token for the selected service. Check the key type.');
     token.focus();return;
    }
    login={server:candidate,provider:provider.value,token:key};
    trust.disabled=provider.disabled=address.disabled=token.disabled=submit.disabled=true;
    submit.textContent=uiText('Загрузка…');err.textContent='';
    await refreshList();
   };
  }

  async function send(action,fields={}){
   if(!connected()||!secure()||flight||deadline<=Date.now()){
    checkTime();throw Error(t('Сеанс управления недоступен.','Administration session unavailable.'));
   }
   renew();
   const controller=flight=new AbortController();
   const cutoff=setTimeout(()=>controller.abort(),45000);
   root.setAttribute('aria-busy','true');
   try{return await api('/api/admin',{...fields,...login,action},controller.signal)}
   finally{
    clearTimeout(cutoff);
    if(flight===controller){flight=null;root.removeAttribute('aria-busy')}
   }
  }
  function status(text,bad=false){
   const el=$('#admin-status',root);
   if(el){el.textContent=text;el.classList.toggle('error',bad)}
  }
  async function refreshList(saved=false){
   if(flight)return;
   const owner=login,reload=$('#admin-refresh',root);
   if(reload)reload.disabled=true;
   status(uiText('Загрузка…'));
   try{
    const result=await send('list');
    if(!connected()||owner!==login)return;
    if(!Array.isArray(result?.devices)||!Array.isArray(result?.users))throw Error(t('Сервер не вернул список устройств.','Server did not return a device list.'));
    for(const node of result.devices){
     for(const key of ['ips','advertised','approved','tags'])if(!Array.isArray(node[key]))node[key]=[];
    }
    state=result;stale=false;
    dashboard();
    if(saved)status(t('Изменения применены. Список обновлён.','Changes applied. List refreshed.'));
   }catch(error){
    if(!connected()||owner!==login)return;
    if(!state){signIn(error.message,owner);return}
    stale=true;
    dashboard();
    status((saved?t('Изменение принято. Обновите список для проверки. ','Change accepted. Refresh the list to verify. '):
     t('Показаны прежние данные. Обновите список перед изменениями. ','Showing previous data. Refresh before making changes. '))+error.message,true);
   }
  }

  const devicesLabel=t('Устройства','Devices'),usersLabel=t('Пользователи','Users'),routesLabel=t('Маршруты','Routes');
  function dashboard(){
   const hs=login.provider==='headscale';
   root.innerHTML=`<div class="section-heading admin-header">
    <div><h2>${hs?'Headscale':'Tailscale'}</h2><span class="muted" dir="ltr">${E(login.server)}</span></div>
    <div class="actions">${actionButton('admin-refresh',uiText('Обновить'))}${actionButton('admin-disconnect',uiText('Отключить'))}</div>
   </div>
   <p role="status" id="admin-status"></p>
   ${state.warning?`<p class="note warn">${E(panelMessage(state.warning))}</p>`:''}
   <div class="serve-tabs admin-tabs">
    <button id="admin-devices" type="button" aria-pressed="${section==='devices'}">${devicesLabel} <span class="pill">${state.devices.length}</span></button>
    <button id="admin-users" type="button" aria-pressed="${section==='users'}">${usersLabel} <span class="pill">${state.users.length}</span></button>
   </div>
   <div class="section-heading admin-tools">
    <input id="admin-filter" class="search" type="search" autocomplete="off" placeholder="${t('Имя, адрес или пользователь','Name, address or user')}" aria-label="${t('Поиск в списке','Search this list')}" maxlength="160">
    ${hs&&!stale?`<div class="actions">${actionButton('admin-new-user',t('Добавить пользователя','Add user'),section==='users'?'primary':'')}${state.users.length?actionButton('admin-register',t('Зарегистрировать устройство','Register device'),section==='devices'?'primary':''):''}</div>`:''}
   </div>
   <div id="admin-results"></div>
   <dialog id="admin-editor" aria-labelledby="admin-title"></dialog>`;
   dialog=$('#admin-editor');
   dialog.oncancel=e=>{if(flight)e.preventDefault()};
   dialog.onclose=function(){if(!this.open){clear(this);this.replaceChildren()}};
   $('#admin-disconnect').onclick=()=>signIn();
   $('#admin-refresh').onclick=()=>void refreshList();
   for(const tab of ['users','devices'])$('#admin-'+tab).onclick=()=>{
    if(flight||section===tab)return;
    section=tab;query='';dashboard();$('#admin-'+tab).focus();
   };
   const filter=$('#admin-filter');
   filter.value=query;
   filter.oninput=()=>{query=filter.value;results()};
   if($('#admin-new-user'))$('#admin-new-user').onclick=()=>startAction('createUser');
   if($('#admin-register'))$('#admin-register').onclick=()=>startAction('register');
   results();
  }

  function table(columns,rows){
   const head=columns.map(x=>`<th scope="col">${E(x)}</th>`).join('');
   const body=rows.map(items=>`<tr>${items.map((value,i)=>`<td data-label="${E(columns[i])}">${value||'—'}</td>`).join('')}</tr>`).join('');
   return `<table class="table admin-table"><thead><tr>${head}</tr></thead><tbody>${body}</tbody></table>`;
  }
  function results(){
   const el=$('#admin-results'),search=query.trim().toLowerCase();
   const filter=fields=>fields.join(' ').toLowerCase().includes(search);
   if(section==='users'){
    const users=state.users.filter(u=>filter([u.id,u.name,u.displayName,u.email]));
    el.innerHTML=users.length?table([t('Пользователь','User'),t('Имя','Name'),t('Электронная почта','Email'),'ID'],
     users.map(u=>[E(u.name||u.displayName||u.id),E(u.displayName),E(u.email),E(u.id)])):'';
   }else{
    const devices=state.devices.filter(n=>filter([n.name,n.hostname,n.id,n.user,...n.ips,...n.tags,...n.advertised,...n.approved]));
    el.innerHTML=devices.length?table([uiText('Устройство'),uiText('Адрес'),t('Пользователь','User'),uiText('Состояние'),routesLabel],
     devices.map((n,i)=>{
      const title=stale?E(deviceName(n)):`<button type="button" class="text-link" data-admin-device="${i}">${E(deviceName(n))}</button>`;
      return [title+(n.hostname&&n.hostname!==n.name?`<small>${E(n.hostname)}</small>`:''),
       n.ips.map(E).join('<br>'),E(n.user)||n.tags.map(E).join('<br>'),
       goodBadge(n.online)+(n.authorized===false?`<small class="admin-warn">${t('Без допуска','Not authorized')}</small>`:''),
       n.routesUnavailable?t('Нет данных','Unavailable'):routeCounts(n)];
     })):'';
    for(const b of $$('[data-admin-device]',el)){
     const node=devices[Number(b.dataset.adminDevice)];
     b.onclick=()=>{if(!flight&&!stale)details(node)};
    }
   }
   if(!el.firstChild)el.innerHTML=`<p class="muted">${search?t('Совпадений нет','No matches'):t('Список пуст','No entries')}</p>`;
  }
  function routeCounts(n){
   const advertised=n.advertised.filter(r=>!exitRoute(r)),enabled=advertised.filter(r=>n.approved.includes(r));
   const extra=n.approved.filter(r=>!n.advertised.includes(r)).length;
   const labels=[];
   if(advertised.length)labels.push(`${enabled.length} / ${advertised.length}`);
   if(n.advertised.some(exitRoute))labels.push(exitRoutes.every(r=>n.approved.includes(r))?'Exit Node':t('Exit Node ожидает одобрения','Exit node pending'));
   if(extra)labels.push(`${t('Не объявляются','No longer advertised')} · ${extra}`);
   return labels.join('<br>')||'—';
  }
  function openEditor(heading,body){
   clear(dialog);
   dialog.innerHTML=`<div class="dialog-head"><h2 id="admin-title">${E(heading)}</h2>
    <button type="button" id="admin-close" class="icon-button" aria-label="${uiText('Закрыть')}">${icon('close')}</button></div>
    ${body}<p id="admin-editor-error" class="dialog-error error" role="alert"></p>`;
   decorateFields(dialog);
   $('#admin-close').onclick=()=>dialog.close();
   if(!dialog.open)dialog.showModal();
   dialog.scrollTop=0;
   ($('[autofocus]',dialog)||$('#admin-close')).focus();
  }
  function details(node){
   const yes=t('Разрешено','Allowed'),no=t('Без допуска','Not authorized');
   const info=[['ID',E(node.id)],[uiText('Адрес'),node.ips.map(E).join('<br>')||'—'],
    [t('Пользователь','User'),E(node.user)||'—'],[t('Теги','Tags'),node.tags.map(E).join(', ')||'—'],
    [uiText('Состояние'),goodBadge(node.online)],[t('Добавлено','Added'),formatDate(node.created)],
    [t('Последняя связь','Last seen'),formatDate(node.lastSeen)],[t('Срок ключа','Key expiry'),formatDate(node.expiry)]];
   if(typeof node.authorized==='boolean')info.push([t('Доступ к сети','Network access'),node.authorized?yes:no]);
   if(!node.routesUnavailable)info.push([t('Одобрено маршрутов','Approved routes'),routeCounts(node)]);
   const actions=[['rename',t('Переименовать','Rename')]];
   if(!node.routesUnavailable&&routesFor(node).length)actions.unshift(['routes',routesLabel]);
   if(node.routesUnavailable&&login.provider==='tailscale')actions.unshift(['getRoutes',t('Запросить маршруты','Load routes')]);
   if(typeof node.authorized==='boolean')actions.push(['authorize',node.authorized?t('Отозвать доступ','Revoke access'):t('Разрешить доступ','Allow access')]);
   actions.push(['delete',t('Удалить устройство','Remove device')]);
   openEditor(deviceName(node),pairs(info)+`<div class="dialog-actions">${actions.map(([key,label])=>actionButton('admin-'+key,label,key==='delete'?'danger':key==='routes'?'primary':'')).join('')}</div>`);
   for(const [key] of actions)$('#admin-'+key).onclick=()=>key==='getRoutes'?loadRoutes(node):startAction(key,node);
  }
  function lockEditor(){
   for(const el of $$('button,input,select',dialog))el.disabled=true;
   $('#admin-editor-error').textContent=uiText('Загрузка…');
  }
  async function loadRoutes(node){
   const curr=dialog;
   lockEditor();
   try{
    const r=await send('getRoutes',{id:node.id});
    if(!connected()||dialog!==curr||!curr.open)return;
    if(!Array.isArray(r?.advertised)||!Array.isArray(r?.approved))throw Error(t('Маршруты недоступны.','Routes unavailable.'));
    Object.assign(node,{advertised:r.advertised,approved:r.approved,routesUnavailable:false});
    results();
    if(routesFor(node).length)startAction('routes',node);else details(node);
   }catch(error){
    if(!connected()||dialog!==curr||!curr.open)return;
    details(node);$('#admin-editor-error').textContent=error.message;
   }
  }

  function routeSwitches(node){
   const all=routesFor(node),approved=new Set(node.approved),advertised=new Set(node.advertised);
   const toggles=[];
   if(all.some(exitRoute))toggles.push({title:'Exit Node',items:exitRoutes,offered:exitRoutes.some(r=>advertised.has(r))});
   for(const cidr of all.filter(r=>!exitRoute(r)))toggles.push({title:cidr,items:[cidr],offered:advertised.has(cidr)});
   const rows=toggles.map(({title,items,offered},index)=>{
    const active=items.every(r=>approved.has(r));
    const hint=!offered?t('Больше не объявляется','No longer advertised'):items.length===2?t('Весь интернет через это устройство','All Internet traffic via this device'):'';
    return `<label class="check-row"><input type="checkbox" data-choice="${index}" ${active?'checked':''}><span>${E(title)}${hint?`<small>${hint}</small>`:''}</span></label>`;
   });
   return {
    html:`<p>${t('Отметьте разрешённые маршруты. Если отключить подсеть, доступ через этот узел может прерваться.','Select the routes to allow. Disabling a subnet may interrupt access through this device.')}</p>
     ${rows.length>8?`<input type="search" id="admin-route-filter" autocomplete="off" placeholder="${t('Найти адрес','Find address')}" aria-label="${t('Найти адрес','Find address')}">`:''}
     <div id="admin-choices">${rows.join('')}</div>`,
    selected:()=>$$('#admin-choices input:checked',dialog).flatMap(input=>toggles[input.dataset.choice].items)
   };
  }
  function startAction(action,node){
   if(!connected()||flight||stale)return;
   const hs=login.provider==='headscale',user=action==='createUser';
   const request=node?{id:node.id,revision:node.revision,previousName:node.name}:{};
   const description=node?`<p><strong>${E(deviceName(node))}</strong> · ${E(node.ips[0]||node.id)}</p>`:'';
   const caution=t('Проверьте, что у вас останется другой способ доступа к роутеру.','Make sure you have another way to reach the router.');
   if(action==='delete'){
    review(action,request,t('Удалить устройство?','Remove this device?'),description+
     `<p class="note warn">${t('Для повторного подключения потребуется новая регистрация.','The device must register again to reconnect.')} ${caution}</p>`,true);
    return;
   }
   if(action==='authorize'){
    request.authorized=!node.authorized;
    const hint=hs?t('В Headscale изменение действует на все регистрации этого физического устройства.','In Headscale, this affects all registrations of this physical device.'):'';
    review(action,request,request.authorized?t('Разрешить доступ к сети?','Allow access to the network?'):t('Отозвать доступ к сети?','Revoke network access?'),
     description+`<p>${hint}</p>`+(request.authorized?'':`<p class="note warn">${caution}</p>`),!request.authorized);
    return;
   }
   const routes=action==='routes'?routeSwitches(node):null;
   let heading,body;
   if(routes){
    heading=routesLabel;body=routes.html;
   }else if(action==='register'){
    heading=t('Зарегистрировать устройство','Register device');
    body=`<p>${t('Введите код hskey-authreq-… со страницы регистрации и выберите владельца.','Enter the hskey-authreq-… code from the registration screen, then select the owner.')}</p>
     <label>${t('Владелец','Owner')}<select id="admin-owner" required><option value="">${t('Выберите пользователя','Select a user')}</option>${state.users.map(u=>`<option value="${E(u.id)}">${E(userName(u))} · ${E(u.id)}</option>`).join('')}</select></label>
     ${password('auth-id',t('Код регистрации','Registration ID'))}`;
   }else{
    heading=user?t('Добавить пользователя','Add user'):t('Переименовать устройство','Rename device');
    body=slots('name',user?t('Имя пользователя','Username'):uiText('Имя устройства'),'',user?'autofocus maxlength="254"':'autofocus maxlength="63"')+
     (user?'':`<p class="muted small">${t('Строчные латинские буквы и цифры, дефис внутри имени.','Use lowercase letters, digits and internal hyphens.')}</p>`);
   }
   openEditor(heading,description+`<form id="admin-change" autocomplete="off">${body}
    <div class="dialog-actions"><button type="submit" class="primary">${t('Проверить','Review')}</button>${actionButton('admin-cancel',uiText('Отмена'))}</div></form>`);
   if(action==='rename')$('#admin-name').value=node.name;
   $('#admin-cancel').onclick=()=>dialog.close();
   const filter=$('#admin-route-filter');
   if(filter)filter.oninput=()=>{
    for(const row of $$('#admin-choices label'))row.hidden=!row.textContent.toLowerCase().includes(filter.value.trim().toLowerCase());
   };
   $('#admin-change').onsubmit=e=>{
    e.preventDefault();
    if(flight||!connected()||stale)return;
    const error=$('#admin-editor-error');
    let body=description;
    if(routes){
     request.approved=routes.selected();
     request.previous=node.approved;
     const before=new Set(request.previous),after=new Set(request.approved);
     const added=request.approved.filter(r=>!before.has(r)),removed=request.previous.filter(r=>!after.has(r));
     if(!added.length&&!removed.length){error.textContent=t('Маршруты не изменены.','No route changes.');return}
     const diff=(label,list)=>list.length?`<h3>${label}</h3><div class="admin-diff">${list.some(exitRoute)?'Exit Node<br>':''}${list.map(E).join('<br>')}</div>`:'';
     body+=diff(t('Разрешить','Allow'),added)+diff(t('Отозвать','Withdraw'),removed);
     if(added.some(exitRoute))body+=`<p class="note warn">${t('Клиенты смогут выбрать этот узел для выхода в интернет.','Clients will be able to select this device as their internet exit.')}</p>`;
    }else if(action==='register'){
     const code=$('#admin-auth-id');
     request.userId=$('#admin-owner').value;
     request.authId=code.value.trim();code.value='';
     if(!/^hskey-authreq-[a-zA-Z0-9_-]{1,50}$/.test(request.authId)){request.authId='';error.textContent=t('Проверьте код регистрации.','Check the registration ID.');return}
     body+=pairs([[t('Владелец','Owner'),E($('#admin-owner').selectedOptions[0].textContent)],[t('Код регистрации','Registration ID'),'hskey-authreq-…'+E(request.authId.length>20?request.authId.slice(-4):'')]]);
    }else{
     request.name=$('#admin-name').value.trim();
     if(!request.name||/\s/.test(request.name)||(!user&&(!/^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/.test(request.name)||request.name===node.name))){
      error.textContent=t('Проверьте новое имя.','Check the new name.');return;
     }
     body+=pairs([[user?t('Имя пользователя','Username'):t('Новое имя','New name'),E(request.name)]]);
    }
    review(action,request,heading,body);
   };
  }
  function review(action,request,heading,body,danger=false){
   const submitLabel=danger?t('Подтвердить','Confirm'):uiText('Применить');
   openEditor(heading,`<p class="muted">${E(login.server)}</p>${body}
    <div class="dialog-actions">${actionButton('admin-apply',submitLabel,danger?'danger':'primary')}${actionButton('admin-cancel',uiText('Отмена'))}</div>`);
   $('#admin-cancel').onclick=()=>dialog.close();
   $('#admin-cancel').focus();
   $('#admin-apply').onclick=async()=>{
    if(!connected()||flight||stale)return;
    const curr=dialog;
    lockEditor();
    try{
     const result=await send(action,request);
     if(!connected()||dialog!==curr)return;
     if(result?.ok!==true)throw Error(t('Результат операции неизвестен. Обновите список.','Operation result unknown. Refresh the list.'));
     curr.close();
     section=action==='createUser'?'users':'devices';query='';
     await refreshList(true);
    }catch(error){
     if(!connected()||dialog!==curr)return;
     // A network failure can occur after a mutation succeeds. No automatic replay.
     stale=true;
     curr.close();dashboard();
     status(error.message+' '+t('Перед повтором обновите список.','Refresh the list before trying again.'),true);
    }finally{if(request.authId)request.authId=''}
   };
  }
  signIn();
 }
 return {view,bind,reset};
})();
