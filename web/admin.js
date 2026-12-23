'use strict';

// Keep administrator credentials separate from dashboard data, drafts and exports.
const networkAdmin=(()=>{
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const title=()=>uiText('Управление сетью');
 const cloud='https://api.tailscale.com';
 // Mirror adminAllowedRequest. The panel checks the peer and Origin separately.
 function allowedPanel(){
  if(location.protocol==='https:')return true;
  if(location.protocol!=='http:')return false;
  const host=location.hostname;
  if(['127.0.0.1','[::1]','localhost'].includes(host))return true;
  if(/^\[f[cd][0-9a-f]{2}:/.test(host))return true;
  if(!/^\d+\.\d+\.\d+\.\d+$/.test(host))return false;
  const [a,b]=host.split('.').map(Number);
  return a===10||(a===172&&b>=16&&b<=31)||(a===192&&b===168)||(a===100&&b>=64&&b<=127);
 }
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
 // One slot per panel origin. Only the router can open this opaque value.
 const storageKey='ts-panel-admin-v1';
 const forgetLabel=()=>t('Забыть токен','Forget token');
 const sealed=value=>typeof value==='string'&&/^[A-Za-z0-9_-]{39,5600}$/.test(value);
 function activeControl(){
  try{return new URL(data?.tailscale?.prefs?.ControlURL).origin}catch{return ''}
 }
 function readSaved(){
  try{
   const {provider,server,savedToken,control,auto}=JSON.parse(localStorage.getItem(storageKey));
   if(!sealed(savedToken)||typeof server!=='string'||server.length>280||typeof control!=='string')return null;
   const url=new URL(server);
   if(provider==='tailscale'?server!==cloud:provider!=='headscale'||url.protocol!=='https:'||
      url.origin!==server||!allowedHost(url.hostname)||(url.port&&url.port!=='8443'))return null;
   return {provider,server,savedToken,control,auto:auto===true};
  }catch{return null}
 }
 function writeSaved({provider,server,savedToken},auto,control=activeControl()){
  if(!sealed(savedToken))return false;
  try{
   localStorage.setItem(storageKey,JSON.stringify({provider,server,savedToken,control,auto}));
   return readSaved()?.savedToken===savedToken;
  }catch{return false}
 }
 function pauseSaved(){
  const entry=readSaved();
  if(entry?.auto&&!writeSaved(entry,false,entry.control)){
   // If storage is full, remove the old auto-login rather than reusing it.
   try{localStorage.removeItem(storageKey)}catch{}
  }
 }
 const ttl=10*60*1000;
 let abandon=null;
 function reset(){abandon?.()}
 window.addEventListener('pagehide',reset);
 window.addEventListener('pageshow',e=>{
  if(e.persisted&&page==='admin'&&session.authenticated&&$('#admin-shell'))bind();
 });

 function bind(){
  reset();
  const root=$('#admin-shell'),owner=session;
  if(!allowedPanel()){
   root.innerHTML='<p class="note warn">'+E(uiText('Откройте панель по локальному IP-адресу роутера или по HTTPS.'))+'</p>';
   return;
  }
  let login=null,state=null,flight=null,timer,deadline,stale=false;
  let section='devices',query='',dialog=null;
  const alive=()=>root.isConnected&&session===owner&&session.authenticated&&abandon===dispose;
  const connected=()=>alive()&&!!login;
  function forget(){
   clearTimeout(timer);
   flight?.abort();flight=null;
   if(login){login.token='';login.savedToken=''}
   login=null;state=null;query='';section='devices';stale=false;
   clear(root);
   dialog?.close();dialog=null;
   root.removeAttribute('aria-busy');
   root.replaceChildren();
  }
  function dispose(){
   abandon=null;
   document.removeEventListener('visibilitychange',checkTime);
   window.removeEventListener('storage',storageChanged);
   forget();
  }
  function removeSaved(){
   if(flight)return;
   try{localStorage.removeItem(storageKey)}
   catch{toast(t('Не удалось удалить токен. Проверьте настройки браузера.','Could not forget the token. Check browser settings.'),true);return}
   signIn();
   toast(t('Токен удалён из этого браузера.','Token removed from this browser.'));
  }
  function resume(entry){
   if(!alive()||flight||!entry||entry.control!==activeControl()||readSaved()?.savedToken!==entry.savedToken)return;
   forget();
   login={provider:entry.provider,server:entry.server,savedToken:entry.savedToken};
   root.innerHTML='<p role="status">'+E(uiText('Загрузка…'))+' · '+E(entry.server)+'</p>';
   renew();
   void refreshList();
  }
  function storageChanged(event){
   if(!alive()||(event.key!==storageKey&&event.key!==null))return;
   const now=readSaved();
   if(login?.savedToken&&now?.savedToken!==login.savedToken){
    signIn(t('Сохранённый токен изменён в другой вкладке.','The saved token changed in another tab.'));
   }else if(!login&&!$('#admin-token')?.value)signIn();
  }
  function checkTime(){
   if(alive()&&(login||$('#admin-token')?.value)&&deadline<=Date.now())signIn(t('Сеанс управления завершён. Подключитесь снова.','Administration session ended. Connect again.'));
  }
  function renew(){
   clearTimeout(timer);deadline=Date.now()+ttl;
   timer=setTimeout(checkTime,ttl);
  }
  abandon=dispose;
  document.addEventListener('visibilitychange',checkTime);
  window.addEventListener('storage',storageChanged);
  function signIn(message='',target=null){
   forget();
   const stored=readSaved();
   const router=data?.tailscale?.self?.HostName||data?.tailscale?.prefs?.Hostname||'';
   const active=data?.tailscale?.prefs?.ControlURL||'';
   let server='',official=false;
   try{
    const url=new URL(active);
    official=['controlplane.tailscale.com','login.tailscale.com'].includes(url.hostname);
    if(url.protocol==='https:'&&!url.username&&!url.password&&!official&&url.pathname==='/'&&!url.search&&!url.hash)server=url.origin;
   }catch{}
   // Only the authenticated dashboard's current HTTPS origin is preselected.
   // Retrying a failed connection must never promote a custom destination.
   const configuredServer=server;
   if(target){
    official=target.provider==='tailscale';
    if(!official)server=target.server;
   }
   root.innerHTML=`<section class="surface admin-connect">
    <h2>${t('Доступ администратора','Administrator access')}</h2>
    ${stored?`<div class="admin-saved">
     <div><strong>${t('Сохранённый токен','Saved token')}</strong><div dir="ltr" class="muted small">${E(stored.server)}</div></div>
     <div class="actions">${stored.control===activeControl()?actionButton('admin-resume',t('Войти с сохранённым токеном','Use saved token'),'primary'):''}${actionButton('admin-forget',forgetLabel(),'text-link')}</div>
    </div>`:''}
    ${router?`<p>${t('Роутер','Router')} · <strong>${E(router)}</strong></p>`:''}
    <p>${stored?t('Для входа с другим токеном проверьте адрес сервера и введите новый ключ.','To use a different token, check the server address and enter the new key.'):t('Проверьте адрес сервера и введите API-токен администратора. Ключ для подключения устройств не подходит.','Verify the server address and enter an administrator API token. Device registration keys cannot be used.')}</p>
    ${location.protocol==='http:'&&!['127.0.0.1','[::1]','localhost'].includes(location.hostname)?`<p class="small muted" id="admin-http-note">${t('До роутера токен передаётся по HTTP без шифрования. Используйте доверенную сеть.','HTTP sends the token to the router without encryption. Use a trusted network.')}</p>`:''}
    <form id="admin-login" autocomplete="off">
     <label>${t('Сервис','Service')}<select id="admin-provider"><option value="headscale">Headscale 0.30+</option><option value="tailscale" ${official?'selected':''}>Tailscale</option></select></label>
     ${slots('server',uiText('Сервер управления'),'https://headscale.example.org','type="url" maxlength="256"')}
     <label class="check-row" id="admin-trust"><input id="admin-trusted" type="checkbox"><span>${t('Подтверждаю адрес сервера Headscale','I trust this Headscale server')}<small id="admin-destination" dir="ltr"></small></span></label>
     ${password('token',t('API-токен администратора','Administrator API token'))}
     <label class="check-row" id="admin-remember-row"><input type="checkbox" id="admin-remember" checked>
      <span>${t('Запомнить токен в этом браузере','Remember token in this browser')}
       <small>${stored?t('После входа новый токен заменит сохранённый.','Signing in will replace the saved token.'):t('В следующий раз вводить токен не придётся. На общем устройстве отключите эту опцию.','Skip token entry next time. Turn off on a shared device.')}</small></span></label>
     <p id="admin-sign-error" role="alert" class="error">${E(message)}</p>
     <button id="admin-connect" class="primary" type="submit">${t('Подключиться','Connect')}</button>
    </form>
    <details><summary>${t('Где получить токен?','How do I get a token?')}</summary>
     <p id="admin-head-help">${t('Выполните на сервере Headscale 0.30 для выпуска ключа на 90 дней.','Run this on the Headscale 0.30 server to issue a key valid for 90 days.')} <code>headscale api keys create -e 90d</code></p>
     <p id="admin-ts-help"><a href="https://console.tailscale.com/admin/settings/keys" target="_blank" rel="noopener noreferrer">${t('Открыть раздел Keys в Tailscale','Open Keys in Tailscale')}</a> · API access tokens</p>
    </details>
   </section>`;
   decorateFields(root);
   if(stored){
    if($('#admin-resume'))$('#admin-resume').onclick=()=>resume(stored);
    $('#admin-forget').onclick=removeSaved;
   }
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
    const known=ts||!!url&&url===configuredServer;
    $('#admin-trust').hidden=known;
    $('#admin-destination').textContent=url||t('Укажите домен или публичный IPv4 с https:// без пути и параметров. Доступны порты 443 и 8443.','Enter an https:// domain or public IPv4 address without a path or parameters. Use port 443 or 8443.');
    trust.checked=known;trust.disabled=!url;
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
    if(flight||!alive()||!allowedPanel())return;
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
    const remember=$('#admin-remember');
    if(remember.checked)login.remember=true;
    remember.disabled=true;
    for(const button of $$('.admin-saved button',root))button.disabled=true;
    trust.disabled=provider.disabled=address.disabled=token.disabled=submit.disabled=true;
    submit.textContent=uiText('Загрузка…');err.textContent='';
    await refreshList();
   };
  }

  async function send(action,fields={}){
   if(!connected()||!allowedPanel()||flight||deadline<=Date.now()){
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
    let notice='';
    if(!state&&owner.remember){
     delete owner.remember;
     if(!result.saveFailed&&sealed(result.savedToken)&&result.savedToken!==owner.token){
      delete owner.token;
      owner.savedToken=result.savedToken;
     }
     if(!owner.savedToken||!writeSaved(owner,true)){
      pauseSaved();
      notice=t('Вход выполнен, но токен не сохранён. Проверьте доступное место и настройки браузера.','Connected, but the token could not be saved. Check free space and browser settings.');
     }
    }else if(!state&&owner.savedToken){
     const current=readSaved();
     if(current?.savedToken!==owner.savedToken){signIn();return}
     if(!current.auto||current.control!==activeControl())writeSaved(owner,true);
    }else if(!state)pauseSaved();
    delete result.savedToken;
    state=result;stale=false;
    dashboard();
    if(notice)toast(notice,true);
    if(saved)status(t('Изменения применены. Список обновлён.','Changes applied. List refreshed.'));
   }catch(error){
    if(!connected()||owner!==login)return;
    if(!state){if(owner.savedToken)pauseSaved();signIn(error.message,owner);return}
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
    <div class="actions">${actionButton('admin-refresh',uiText('Обновить'))}${actionButton('admin-disconnect',uiText('Отключить'))}${login.savedToken&&readSaved()?.savedToken===login.savedToken?actionButton('admin-forget',forgetLabel(),'text-link'):''}</div>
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
   $('#admin-disconnect').onclick=()=>{pauseSaved();signIn()};
   if($('#admin-forget'))$('#admin-forget').onclick=removeSaved;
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
    const users=state.users.filter(u=>filter([u.id,u.name,u.displayName,u.email,u.provider,u.role]));
    el.innerHTML=users.length?table([t('Пользователь','User'),t('Почта','Email'),t('Тип входа','Sign-in'),devicesLabel,'ID'],
     users.map((u,i)=>{
      const label=E(u.name||u.displayName||u.id);
      const title=stale?label:`<button type="button" class="text-link" data-admin-user="${i}">${label}</button>`;
      return [title+(u.displayName&&u.displayName!==u.name?`<small>${E(u.displayName)}</small>`:''),
       E(u.email),providerName(u),E(u.deviceCount),E(u.id)];
     })):'';
    for(const b of $$('[data-admin-user]',el))b.onclick=()=>{
     if(!flight&&!stale)userDetails(users[Number(b.dataset.adminUser)]);
    };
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
  function providerName(user){
   if(login.provider==='tailscale')return 'Tailscale'+(user.role?`<small>${E(user.role)}</small>`:'');
   if(user.provider==='local')return t('Локальный','Local');
   return user.provider==='oidc'?'OIDC':E(user.provider||'—');
  }
  function validUserName(name){
   return /^[\p{L}0-9][\p{L}\p{Nd}_.@-]{1,253}$/u.test(name)&&name.indexOf('@')===name.lastIndexOf('@');
  }
  function userNameHint(){
   return t('От 2 до 254 знаков. Начните с буквы или цифры. Допустимы также точка, дефис, подчёркивание и один знак @.','Use 2–254 characters. Start with a letter or digit. Periods, hyphens, underscores and a single @ are also allowed.');
  }
  function userDetails(user,warning=''){
   const hs=login.provider==='headscale',local=hs&&user.provider==='local';
   const linked=state.devices.filter(n=>n.userId?n.userId===user.id:
    !hs&&n.user&&(n.user===user.email||n.user===user.name));
   const count=Math.max(linked.length,user.deviceCount||0);
   const fields=[['ID',E(user.id)],[t('Имя в профиле','Display name'),E(user.displayName)||'—'],
    [t('Электронная почта','Email'),E(user.email)||'—'],[t('Тип входа','Sign-in'),providerName(user)]];
   const list=linked.length?`<ul class="admin-linked">${linked.map((node,i)=>
    `<li><button type="button" class="text-link" data-owner-node="${i}">${E(deviceName(node))}</button>
     <span class="muted small">${E(node.ips[0]||node.id)}</span></li>`).join('')}</ul>`:'';
   const readOnly=hs?t('Внешняя учётная запись. Профилем управляет поставщик входа.','This account is managed by its identity provider.'):
    t('Пользователи Tailscale доступны для просмотра. Изменяйте их в консоли Tailscale.','Tailscale accounts are read-only here. Manage them in the Tailscale console.');
   const info=!local?readOnly:count?t('Удаление недоступно, пока у пользователя есть устройства.','This user cannot be deleted while they own devices.'):
    state.users.length<2?t('Последнего пользователя удалить нельзя.','The last user cannot be deleted.'):'';
   openEditor(user.name||user.displayName||user.id,pairs(fields)+
    `<h3>${devicesLabel} <span class="pill">${E(count)}</span></h3>${list}
     ${info?`<p class="muted small">${info}</p>`:''}
     ${local?`<div class="dialog-actions">${actionButton('admin-user-edit',t('Изменить профиль','Edit profile'),'primary')}
       ${actionButton('admin-user-delete',t('Удалить пользователя','Delete user'),'danger')}</div>`:''}`);
   for(const button of $$('[data-owner-node]',dialog))button.onclick=()=>details(linked[Number(button.dataset.ownerNode)]);
   if(local){
    $('#admin-user-edit').onclick=()=>userEdit(user);
    $('#admin-user-delete').disabled=!!info;
    $('#admin-user-delete').onclick=()=>void reviewUserDelete(user);
   }
   if(warning)$('#admin-editor-error').textContent=warning;
  }
  function userEdit(user){
   const fields=[
    ['name','previousName',t('Имя пользователя','Username')],
    ['displayName','previousDisplayName',t('Имя в профиле','Display name')],
    ['email','previousEmail',t('Электронная почта','Email')]
   ];
   openEditor(t('Изменить профиль','Edit profile'),`<p>${E(user.name)} · ID ${E(user.id)}</p>
    <form id="admin-edit-user" autocomplete="off">
    ${fields.map(([field,,label])=>`<label>${label}<input id="admin-user-${field}" type="${field==='email'?'email':'text'}"
     ${field==='name'?'required autofocus':''} maxlength="${field==='displayName'?128:254}" value="${E(user[field])}" spellcheck="false" autocapitalize="off"></label>`).join('')}
     <div class="dialog-actions"><button type="submit" class="primary">${t('Проверить','Review')}</button>${actionButton('admin-cancel',uiText('Отмена'))}</div>
    </form>`);
   $('#admin-cancel').onclick=()=>userDetails(user);
   $('#admin-edit-user').onsubmit=e=>{
    e.preventDefault();
    if(flight||!connected()||stale)return;
    const request={userId:user.id},diff=[],error=$('#admin-editor-error');
    for(const [field,prev,label] of fields){
     const input=$('#admin-user-'+field);
     request[field]=input.value.trim();
     request[prev]=user[field]||'';
     if(request[field]!==request[prev]){
      diff.push([label,`${E(request[prev]||'—')} → ${E(request[field]||'—')}`]);
     }
    }
    if(request.name!==request.previousName&&!validUserName(request.name)){error.textContent=userNameHint();return}
    if(!diff.length){error.textContent=t('Изменений нет.','No changes.');return}
    review('updateUser',request,t('Изменить профиль?','Update profile?'),
     `<p>${E(user.name)} · ID ${E(user.id)}</p>${pairs(diff)}`+
     (request.name===request.previousName?'':`<p class="note warn">${t('Если имя используется в правилах доступа, проверьте их после переименования.','If this name appears in access rules, review the rules after renaming.')}</p>`));
   };
  }
  async function reviewUserDelete(user){
   if(!connected()||flight||stale||state.users.length<2||user.deviceCount||user.provider!=='local'||login.provider!=='headscale')return;
   const curr=dialog,request={userId:user.id,previousName:user.name};
   lockEditor();
   try{
    const preview=await send('reviewUserDelete',request);
    if(!connected()||dialog!==curr||!curr.open)return;
    const counts=[preview?.deviceCount,preview?.authKeyCount,preview?.apiKeyCount];
    if(!counts.every(n=>Number.isSafeInteger(n)&&n>=0))throw Error(t('Не удалось проверить связанные устройства и ключи.','Could not verify linked devices and keys.'));
    const body=`<p><strong>${E(user.name)}</strong> · ID ${E(user.id)}</p>`+pairs([
     [devicesLabel,String(counts[0])],[t('Ключи регистрации','Auth keys'),String(counts[1])],[t('Ключи API','API keys'),String(counts[2])]]);
    if(counts.some(Boolean)){
     openEditor(t('Удаление недоступно','Deletion unavailable'),body+
      `<p class="note warn">${t('У пользователя есть устройства или ключи. Учитываются и отозванные, и истёкшие ключи. Профиль сохранён.','The user still owns devices or keys, including revoked or expired keys. The profile was retained.')}</p>`+
      actionButton('admin-cancel',uiText('Закрыть')));
     $('#admin-cancel').onclick=()=>dialog.close();return;
    }
    if(typeof preview.expect!=='string'||!/^([a-f0-9]{16})$/.test(preview.expect)||!user.name)throw Error(t('Обновите список пользователей.','Refresh the user list.'));
    review('deleteUser',{...request,expect:preview.expect},t('Удалить пользователя?','Delete user?'),body+
     `<p class="note warn">${t('Профиль будет удалён без возможности отмены.','The user profile will be deleted permanently.')}</p>`+
     slots('confirm-user',t('Для подтверждения введите имя пользователя','Type the username to confirm')),true);
    const input=$('#admin-confirm-user'),apply=$('#admin-apply');
    apply.disabled=true;
    input.oninput=()=>{apply.disabled=input.value!==user.name};
    input.focus();
   }catch(error){
    if(connected()&&dialog===curr&&curr.open)userDetails(user,error.message);
   }
  }
  function editTags(node,request,description){
   if(!node.tags.length)return;
   openEditor(t('Изменить теги','Edit tags'),description+
    `<form id="admin-tags-form" autocomplete="off">
     <p>${t('Укажите хотя бы один тег. Разделяйте теги запятыми или переносами строк.','Keep at least one tag. Separate tags with commas or line breaks.')}</p>
     <label>${t('Теги','Tags')}<textarea id="admin-tags-input" autofocus required maxlength="18000" spellcheck="false" autocapitalize="off">${E(node.tags.join('\n'))}</textarea></label>
     <div class="dialog-actions"><button type="submit" class="primary">${t('Проверить','Review')}</button>${actionButton('admin-cancel',uiText('Отмена'))}</div>
    </form>`);
   $('#admin-cancel').onclick=()=>details(node);
   $('#admin-tags-form').onsubmit=e=>{
    e.preventDefault();
    if(flight||!connected()||stale)return;
    const tags=$('#admin-tags-input').value.split(/[,\s]+/).filter(Boolean);
    const error=$('#admin-editor-error');
    if(!tags.length||tags.length>256||tags.some(s=>!/^tag:[a-z][a-z0-9-]{0,62}$/.test(s))||new Set(tags).size!==tags.length){
     error.textContent=t('Введите от 1 до 256 разных тегов вида tag:office.','Enter 1 to 256 unique tags such as tag:office.');return;
    }
    const removed=node.tags.filter(s=>!tags.includes(s)),added=tags.filter(s=>!node.tags.includes(s));
    if(!removed.length&&!added.length){error.textContent=t('Изменений нет.','No changes.');return}
    review('tags',{...request,tags,previousTags:node.tags},t('Изменить теги?','Change tags?'),description+
     pairs([[t('Добавить','Add'),added.map(E).join('<br>')||'—'],[t('Убрать','Remove'),removed.map(E).join('<br>')||'—']])+
     `<p class="note warn">${t('Теги влияют на правила доступа. Устройство может получить или потерять доступ к ресурсам сети.','Tags affect access rules. This device may gain or lose access to network resources.')}</p>`);
   };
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
   if(node.tags.length)actions.push(['tags',t('Изменить теги','Edit tags')]);
   if(node.routesUnavailable&&login.provider==='tailscale')actions.unshift(['getRoutes',t('Запросить маршруты','Load routes')]);
   if(typeof node.authorized==='boolean')actions.push(['authorize',node.authorized?t('Отозвать доступ','Revoke access'):t('Разрешить доступ','Allow access')]);
   actions.push(['expire',t('Завершить сеанс','Expire device key')],['delete',t('Удалить устройство','Remove device')]);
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
   if(action==='expire'){
    review(action,request,t('Завершить сеанс устройства?','Expire this device key?'),description+
     `<p class="note warn">${t('Ключ устройства перестанет действовать. Для подключения потребуется новый вход. Запись об устройстве останется в сети.','The device will need to sign in again. Its record will remain in the network.')} ${caution}</p>`,true);
    return;
   }
   if(action==='tags'){
    editTags(node,request,description);
    return;
   }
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
     if(user&&!validUserName(request.name)){error.textContent=userNameHint();return}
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
     section=['createUser','updateUser','deleteUser'].includes(action)?'users':'devices';query='';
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
  const stored=readSaved();
  if(stored?.auto&&stored.control===activeControl())resume(stored);
  else signIn();
 }
 return {view,bind,reset};
})();
