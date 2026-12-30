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
  accessNotice(false)+'<div id="admin-shell"></div>';
 function accessNotice(link){
  if(session.role!=='owner')return '';
  return `<div class="note warn" role="alert" id="admin-key-warning"${data.admin_key_warning?'':' hidden'}><strong>${t('Проверьте сроки ключей Headscale.','Check Headscale key expiry.')}</strong> ${t('Срок ключа истёк, скоро истекает или проверка прервана.','A key has expired, is approaching its deadline or the check stopped.')} ${link?`<a href="#admin">${E(title())}</a>`:t('Откройте «Обслуживание Headscale».','Open Headscale maintenance.')}</div>`+
   `<div class="note warn" role="alert" id="admin-access-warning"${data.admin_access_warning?'':' hidden'}><strong>${t('Проверьте временный доступ Headscale.','Check temporary Headscale access.')}</strong> ${t('Закрытие не подтверждено. Проверьте права на сервере и при необходимости отзовите доступ вручную.','Closure is unconfirmed. Verify permissions on the server and revoke access manually if needed.')} ${link?`<a href="#admin">${E(title())}</a>`:t('Откройте «Обслуживание Headscale».','Open Headscale maintenance.')}</div>`;
 }
 // Use the ordinary authenticated dashboard poll. Do not query the controller
 // or keep the administration session alive for these notices.
 function watchNotice(){
  const el=$('#admin-access-warning'),keys=$('#admin-key-warning');
  if(!el||session.role!=='owner')return;
  const timer=setInterval(()=>{
   if(!el.isConnected||!session.authenticated||session.role!=='owner'){el.hidden=true;if(keys)keys.hidden=true;clearInterval(timer);return}
   el.hidden=!data?.admin_access_warning;
   if(keys)keys.hidden=!data?.admin_key_warning;
  },5000);
 }
 const formatDate=s=>s&&Date.parse(s)>0?new Date(s).toLocaleString(panelLocale,{dateStyle:'medium',timeStyle:'short'}):'—';
 const warningWindows=[1,3,7,14,30,90];
 const deadlineLabel=d=>d===1?t('В ближайшие сутки','Within 24 hours'):t('Срок до '+(d||7)+' дн.','Within '+(d||7)+' days');
 const expiryDays=(when,now)=>Math.ceil((Date.parse(when)-now)/86400000);
 const dueIn=(when,now)=>{
  const days=expiryDays(when,now);
  return days>0?' · '+t('дней до истечения','days left')+' '+days:'';
 };
 const exitRoutes=['0.0.0.0/0','::/0'];
 const exitRoute=cidr=>exitRoutes.includes(cidr);
 const routesFor=node=>[...new Set([...node.advertised,...node.approved])];
 const deviceName=node=>node.name||node.hostname||node.id;
 const userName=u=>[u.name||u.displayName,u.email!==u.name&&u.email].filter(Boolean).join(' · ')||u.id;
 const actionButton=(id,label,style='')=>`<button type="button" class="${style}" id="${id}">${label}</button>`;
 const slots=(name,text,placeholder='',extra='')=>`<label>${text}<input id="admin-${name}" autocomplete="off" spellcheck="false" autocapitalize="off" placeholder="${E(placeholder)}" required ${extra}></label>`;
 const password=(name,text)=>slots(name,text,'','type="password" maxlength="4096"');
 const clear=el=>{for(const input of $$('input[type=password]',el))input.value=''};
 // The most recent profile stays v1 compatible. Other controller tokens are never auto-selected.
 const storageKey='ts-panel-admin-v1';
 const forgetLabel=()=>t('Забыть токен','Forget token');
 const sealed=value=>typeof value==='string'&&/^[A-Za-z0-9_-]{39,5600}$/.test(value);
 function activeControl(){
  try{return new URL(data?.tailscale?.prefs?.ControlURL).origin}catch{return ''}
 }
 const sameProfile=(a,b)=>a?.server===b?.server&&a?.provider===b?.provider&&a?.control===b?.control;
 function checkedProfile({provider,server,savedToken,control,auto,rotation}={}){
  try{
   if(!sealed(savedToken)||typeof server!=='string'||server.length>280||typeof control!=='string'||control.length>280)return null;
   const url=new URL(server);
   if(provider==='tailscale'?server!==cloud:provider!=='headscale'||url.protocol!=='https:'||
      url.origin!==server||!allowedHost(url.hostname)||(url.port&&url.port!=='8443'))return null;
   const entry={provider,server,savedToken,control,auto:auto===true};
   if(provider==='headscale'&&sealed(rotation?.sealed)&&rotation.sealed!==savedToken&&Number.isSafeInteger(rotation.at)&&rotation.at>0&&rotation.at<8640000000000000)
    entry.rotation={sealed:rotation.sealed,at:rotation.at};
   return entry;
  }catch{return null}
 }
 function profiles(){
  try{
   const row=JSON.parse(localStorage.getItem(storageKey)),first=checkedProfile(row);
   if(!first)return [];
   const list=[first];
   if(Array.isArray(row.others))for(const item of row.others.slice(0,15)){
    const profile=item&&checkedProfile(item);
    if(profile&&!list.some(v=>sameProfile(v,profile)))list.push({...profile,auto:false});
   }
   return list;
  }catch{return []}
 }
 function readSaved(){return profiles()[0]}
 // An explicit, owner-only comparison. Never give the map credentials, user
 // records, or controller-only devices. A saved secondary server does not
 // represent the current tailnet, even if it uses the same address range.
 function timelineProfile(){
  const control=activeControl();
  if(!session.authenticated||session.role!=='owner'||!allowedPanel()||!control)return null;
  return profiles().find(v=>v.provider==='headscale'&&v.server===control&&v.control===control);
 }
 async function timelineNodes(signal){
  const entry=timelineProfile(),epoch=data.tailscale.monitor_epoch;
  if(!entry||!epoch)throw Error();
  const {provider,server,savedToken}=entry;
  const reply=await api('/api/admin',{provider,server,savedToken,action:'list'},signal);
  if(signal.aborted||epoch!==data?.tailscale?.monitor_epoch||timelineProfile()?.savedToken!==savedToken||!Array.isArray(reply?.devices))throw Error();
  const ids=new Map(),add=(ip,id)=>ids.set(ip,ids.has(ip)?null:id);
  for(const p of [data.tailscale.self,...data.tailscale.peers])for(const ip of p.TailscaleIPs||[])add(ip,String(p.ID));
  const rows=new Map();
  for(const node of reply.devices){
   if(!Array.isArray(node.ips)||typeof node.online!=='boolean')continue;
   const matches=new Set(node.ips.map(ip=>ids.get(ip)).filter(Boolean));
   if(matches.size!==1)continue;
   const [id]=matches;
   rows.set(id,rows.has(id)?null:{id,online:node.online,at:Math.floor(Date.parse(node.lastSeen)/1000)});
  }
  return [...rows.values()].filter(Boolean);
 }
 function storeProfiles(list){
  if(list.length>16)return false;
  try{
   if(!list.length)localStorage.removeItem(storageKey);
   else{
    const others=list.slice(1).map(v=>({...v,auto:undefined}));
    localStorage.setItem(storageKey,JSON.stringify({...list[0],auto:list[0].auto||undefined,others:others.length?others:undefined}));
   }
   return profiles().length===list.length&&(!list.length||readSaved()?.savedToken===list[0].savedToken);
  }catch{return false}
 }
 function writeSaved({provider,server,savedToken},auto,control=activeControl()){
  const entry=checkedProfile({provider,server,savedToken,auto,control});
  const all=profiles(),old=all.find(v=>sameProfile(v,entry));
  if(old&&old.savedToken===savedToken&&old.rotation)entry.rotation=old.rotation;
  return !!entry&&storeProfiles([entry,...all.filter(v=>!sameProfile(v,entry))]);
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

 // Keep source offsets, comments and unknown fields. Only the server can
 // validate a policy. Unsupported syntax stays editable in the source view.
 function policyTree(source){
  if(!source.trim())source='{}';
  // eslint-disable-next-line no-control-regex -- JSON strings reject unescaped U+0000 through U+001F.
  const token=/\s+|\/\/[^\r\n]*|\/\*[\s\S]*?\*\/|"(?:[^"\\\u0000-\u001f]|\\.)*"|true|false|null|-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?|[{}[\],:]/y;
  const fail=()=>{throw Error(t('Проверьте синтаксис в редакторе HuJSON.','Check syntax in the HuJSON editor.'))};
  let at=0,comments=0;
  function peek(){
   while(at<source.length){
    token.lastIndex=at;
    const raw=token.exec(source)?.[0];
    if(!raw)fail();
    if(!/^\s/.test(raw)&&!raw.startsWith('/'))return raw;
    if(raw.startsWith('/'))comments++;
    at=token.lastIndex;
   }
  }
  function take(expected){
   const raw=peek();
   if(!raw||(expected&&expected!==raw))fail();
   at+=raw.length;return raw;
  }
  function read(depth){
   if(depth>64)fail();
   const raw=take(),start=at-raw.length,array=raw==='[',entries=new Map();
   if(!array&&raw!=='{')return {start,end:at,value:JSON.parse(raw)};
   const close=array?']':'}',value=array?[]:Object.create(null);
   while(peek()!==close){
    const from=at,count=comments,key=array?entries.size:JSON.parse(take());
    if(!array){
     if(typeof key!=='string'||entries.has(key))fail();
     take(':');
    }
    const item=read(depth+1);
    entries.set(key,{...item,from,commented:count!==comments});
    value[key]=item.value;
    if(peek()===close)break;
    entries.get(key).comma=at;take(',');
   }
   take(close);
   return {start,end:at,entries,array,value};
  }
  const root=read(0);
  if(peek()||!root.entries||root.array)fail();
  return {source,root};
 }

 function policyPatch(doc,path,value,remove=false){
  const {source}=doc;
  let parent=doc.root;
  const unsupported=()=>{throw Error(t('В этой записи есть комментарий или нестандартные поля. Измените её в редакторе HuJSON.','This entry has a comment or custom fields. Use the HuJSON editor.'))};
  for(let i=0;i<path.length;i++){
   const key=path[i];
   if(!parent.entries||parent.array!==(typeof key==='number'))unsupported();
   const child=parent.entries.get(key);
   if(child&&i<path.length-1){parent=child;continue}
   if(child){
    if(child.commented)unsupported();
    if(!remove)return source.slice(0,child.start)+JSON.stringify(value)+source.slice(child.end);
    if(child.comma!==undefined)return source.slice(0,child.from)+source.slice(child.comma+1);
    const prev=[...parent.entries.values()].at(-2);
    return (prev?source.slice(0,prev.comma)+source.slice(prev.comma+1,child.from):source.slice(0,child.from))+source.slice(child.end);
   }
   if(remove||parent.array&&key!==parent.entries.size)unsupported();
   if(!parent.array&&[...parent.entries.keys()].some(k=>k.toLowerCase()===key.toLowerCase()))unsupported();
   for(let j=path.length-1;j>i;j--)value=typeof path[j]==='number'?[value]:{[path[j]]:value};
   const last=[...parent.entries.values()].at(-1),end=last?last.comma===undefined?last.end:last.comma+1:parent.start+1;
   const indent=source.slice(source.lastIndexOf('\n',parent.start)+1,parent.start).match(/^\s*/)[0];
   const entry=(last&&last.comma===undefined?',':'')+'\n'+indent+'  '+
    (parent.array?'':JSON.stringify(key)+': ')+JSON.stringify(value)+(last?.comma!==undefined?',':'');
   return source.slice(0,end)+entry+(source.slice(end,parent.end).includes('\n')?'':'\n'+indent)+source.slice(end);
  }
 }

 function policyDiff(before,after){
  let start=0,end=0;
  while(start<before.length&&start<after.length&&before[start]===after[start])start++;
  while(end<Math.min(before.length,after.length)-start&&before.at(-end-1)===after.at(-end-1))end++;
  function block(text,label,side){
   return '<h3>'+label+'</h3><pre class="policy-diff '+side+'">'+E(text.slice(0,start))+
    '<mark>'+E(text.slice(start,text.length-end))+'</mark>'+E(text.slice(text.length-end))+'</pre>';
  }
  return block(before,t('Сейчас','Current'),'previous')+block(after,t('После применения','After applying'),'next');
 }
 function bind(){
  reset();
  const root=$('#admin-shell'),owner=session;
  watchNotice();
  if(!allowedPanel()){
   root.innerHTML='<p class="note warn">'+E(uiText('Откройте панель по локальному IP-адресу роутера или по HTTPS.'))+'</p>';
   return;
  }
  let login=null,state=null,flight=null,timer,deadline,stale=false;
  let section='devices',query='',dialog=null,policy=null,snapshot='';
  const alive=()=>root.isConnected&&session===owner&&session.authenticated&&abandon===dispose;
  const connected=()=>alive()&&!!login;
  function forget(){
   deploymentPanel.reset();
   clearTimeout(timer);
   flight?.abort();flight=null;
   if(login){login.token='';login.savedToken=''}
   login=null;state=null;query='';section='devices';stale=false;policy=null;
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
  function removeSaved(entry){
   if(flight)return;
   const kept=profiles().filter(v=>!sameProfile(v,entry)||v.savedToken!==entry.savedToken);
   if(!storeProfiles(kept)){toast(t('Не удалось удалить токен. Проверьте настройки браузера.','Could not forget the token. Check browser settings.'),true);return}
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
  function switchProfile(v){
   if(flight||!alive()||v.control!==activeControl())return;
   const valid=profiles().some(p=>sameProfile(p,v)&&v.savedToken===p.savedToken);
   if(!valid||!writeSaved(v,false,v.control)){signIn(t('Проверьте сохранённые профили.','Review saved profiles.'));return}
   resume(v);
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
  function certMarkup(){
   return owner.role==='owner'?`<details class="admin-local-cert"><summary>${t('HTTPS-сертификат этого роутера','This router’s HTTPS certificate')}</summary>
    <p>${t('Только для собственного имени роутера в официальном Tailscale. Подключение к другому серверу управления не меняет локальный профиль.','Only for this router’s own name on official Tailscale. Selecting a different administration server does not switch the local profile.')}</p>
    ${actionButton('cert-view',t('Проверить сертификат','Check certificate'))}<div id="cert-info" aria-live="polite"></div></details>`:'';
  }
  function bindCertificate(){
   const button=$('#cert-view'),el=$('#cert-info');
   if(!button||!el)return;
   button.onclick=()=>load();
   async function load(revision){
    if(flight||!alive()||!el.isConnected||owner.role!=='owner'||button.disabled)return;
    const c=flight=new AbortController();
    const timeout=setTimeout(()=>c.abort(),40000);
    button.disabled=true;el.textContent=uiText('Загрузка…');
    try{
     const info=await api('/api/admin',revision?{action:'certIssue',revision,expect:'certIssue'}:{action:'certView'},c.signal);
     if(!alive()||!el.isConnected)return;
     el.innerHTML=`<p><strong>${E(info.domain)}</strong> · ${info.installed?E(formatDate(info.expires)):t('Сертификат не выгружен','No exported certificate')}</p>
      ${info.installed?`<p>${t('Папка на роутере','Router folder')} · <code>${E(info.path)}</code> · cert.pem, key.pem</p>`:''}
      <p class="muted small">${t('Имя попадёт в публичный журнал сертификатов. Для загрузки обновлённой пары перезапустите своё приложение.','Certificate transparency logs will include the name. Reload your application to use the current pair.')}</p>
      ${actionButton('cert-issue',info.installed?t('Обновить файлы','Refresh files'):t('Выпустить сертификат','Issue certificate'))}`;
     $('#cert-issue').onclick=()=>{if(window.confirm(t('Запросить сертификат для ','Request certificate for ')+info.domain+'?'))load(info.revision)};
    }catch(error){if(el.isConnected)el.textContent=error.message}
    finally{clearTimeout(timeout);button.disabled=false;if(flight===c)flight=null}
   }
  }
  function signIn(message='',target=null){
   forget();
   const savedList=profiles(),stored=savedList[0];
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
    ${savedList.map((item,i)=>`<div class="admin-saved">
     <div><strong>${item.provider==='tailscale'?'Tailscale':'Headscale'}</strong><div dir="ltr" class="muted small">${E(item.server)}</div></div>
     <div class="actions">${item.control===activeControl()?actionButton(i?'admin-resume-'+i:'admin-resume',t('Войти с сохранённым токеном','Use saved token'),i?'':'primary'):''}${actionButton(i?'admin-forget-'+i:'admin-forget',forgetLabel(),'text-link')}</div>
    </div>`).join('')}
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
       <small>${stored?t('До 16 серверов. Новый токен заменит только токен этого сервера.','Up to 16 servers. Only the token for this server will be replaced.'):t('В следующий раз вводить токен не придётся. На общем устройстве отключите эту опцию.','Skip token entry next time. Turn off on a shared device.')}</small></span></label>
     <p id="admin-sign-error" role="alert" class="error">${E(message)}</p>
     <button id="admin-connect" class="primary" type="submit">${t('Подключиться','Connect')}</button>
    </form>
    <details><summary>${t('Где получить токен?','How do I get a token?')}</summary>
     <p id="admin-head-help">${t('Выполните на сервере Headscale 0.30 для выпуска ключа на 90 дней.','Run this on the Headscale 0.30 server to issue a key valid for 90 days.')} <code>headscale api keys create -e 90d</code></p>
     <p id="admin-ts-help"><a href="https://console.tailscale.com/admin/settings/keys" target="_blank" rel="noopener noreferrer">${t('Открыть раздел Keys в Tailscale','Open Keys in Tailscale')}</a> · API access tokens</p>
    </details>
   ${certMarkup()}</section>`;
   decorateFields(root);bindCertificate();
   savedList.forEach((v,i)=>{
    const b=$(i?'#admin-resume-'+i:'#admin-resume');
    if(b)b.onclick=()=>switchProfile(v);
    $(i?'#admin-forget-'+i:'#admin-forget').onclick=()=>removeSaved(v);
   });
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

  async function send(action,fields={},destination=null){
   if(!connected()||!allowedPanel()||flight||deadline<=Date.now()){
    checkTime();throw Error(t('Сеанс управления недоступен.','Administration session unavailable.'));
   }
   let account=login;
   if(destination){
    // A move may only list or register against the explicitly selected
    // controller. Never merge credentials from two admin sessions.
    const target=profiles().find(v=>sameProfile(v,destination)&&v.savedToken===destination.savedToken);
    if(owner.role!=='owner'||login.provider!=='headscale'||target?.provider!=='headscale'||target.server===login.server||
       target.control!==activeControl()||!['list','register'].includes(action))throw Error(t('Сохранённый сервер изменился. Откройте мастер заново.','Saved server changed. Reopen the wizard.'));
    account={provider:target.provider,server:target.server,savedToken:target.savedToken};
    fields=action==='register'?{userId:fields.userId,authId:fields.authId}:{};
   }
   renew();
   if(account.provider==='tailscale')action=({getPolicy:'cloudRead',checkPolicy:'cloudCheck',getPolicyBackup:'cloudBackup',applyPolicy:'cloudApply'})[action]||action;
   const controller=flight=new AbortController();
   const cutoff=setTimeout(()=>controller.abort(),45000);
   root.setAttribute('aria-busy','true');
   try{return await api('/api/admin',['controllerJournal','tailLockView','tailLockSign'].includes(action)?{...fields,action}:{...fields,...account,action},controller.signal)}
   finally{
    clearTimeout(cutoff);
    if(flight===controller){flight=null;root.removeAttribute('aria-busy')}
   }
  }
  function status(text,bad=false){
   const el=$('#admin-status',root);
   if(el){el.textContent=text;el.classList.toggle('error',bad)}
  }
  // Pending replacements are sealed for this panel origin, login and API
  // origin. Never send them with a normal command or mix two credentials.
  function rotationProfile(){
   const v=readSaved();
   return owner.role==='owner'&&login?.provider==='headscale'&&login.savedToken&&v?.savedToken===login.savedToken&&v.control===activeControl()&&v.server===login.server?v:null;
  }
  async function rotationProbe(entry,candidate){
   if(flight||!connected()||!allowedPanel()||deadline<=Date.now()||entry.savedToken!==rotationProfile()?.savedToken)throw Error();
   renew();
   const c=flight=new AbortController(),timeout=setTimeout(()=>c.abort(),45000);
   try{
    const reply=await api('/api/admin',{provider:'headscale',server:entry.server,action:'list',...candidate},c.signal);
    if(!connected()||!Array.isArray(reply?.users)||!Array.isArray(reply.devices)||reply.warning||reply.saveFailed)throw Error();
    return reply;
   }finally{clearTimeout(timeout);if(flight===c)flight=null}
  }
  function storeRotation(entry,next){
   const active=rotationProfile();
   if(!active||active.savedToken!==entry.savedToken||entry.rotation?.sealed!==active.rotation?.sealed||entry.rotation?.at!==active.rotation?.at)return false;
   const changed={...active,rotation:next};
   if(!storeProfiles([changed,...profiles().slice(1)]))return false;
   const written=rotationProfile();
   return !!written&&written.rotation?.sealed===next?.sealed&&written.rotation?.at===next?.at;
  }
  const rotationTitle=t('Замена API-токена','API token rotation');
  function rotationForm(){
   const entry=rotationProfile();
   if(!entry||flight)return;
   const pending=entry.rotation;
   openEditor(rotationTitle,`<form id="rotation-form" autocomplete="off">
    <p>${E(entry.server)}</p>
    <p>${t('Проверим новый токен сейчас и при первом входе или обновлении списка после указанного времени в этом браузере. При ошибке останется прежний токен.','We check the new token now and on the first sign-in or list refresh after the chosen time in this browser. On failure the current token stays in use.')}</p>
    <p class="note warn">${t('Ключи на сервере и задания роутера сохраняются. Перед отзывом старого ключа проверьте доступ и перенесите задания.','Server keys and router tasks stay unchanged. Verify access and migrate tasks before revoking the old key.')}</p>
    ${pending?`<p>${t('Запланировано','Scheduled')} · ${E(new Date(pending.at).toLocaleString())}</p>`:
     password('replacement',t('Новый API-токен','New API token'))+`<label>${t('Дата и время на этом устройстве','Date and time on this device')}<input type="datetime-local" required id="rotation-at"></label>`}
    <div class="dialog-actions"><button type="submit" class="primary">${pending?t('Отменить замену','Cancel rotation'):t('Проверить и запланировать','Verify and schedule')}</button>
    ${actionButton('admin-cancel',uiText('Отмена'))}</div></form>`);
   const form=$('#rotation-form'),err=$('#admin-editor-error');
   $('#admin-cancel').onclick=()=>dialog.close();
   form.onsubmit=async e=>{
    e.preventDefault();
    if(flight||!form.isConnected)return;
    form.inert=true;
    try{
     let next;
     if(!pending){
      const at=new Date($('#rotation-at').value).getTime();
      if(!Number.isFinite(at)||at<=Date.now()){err.textContent=t('Укажите будущее время.','Choose a future time.');return}
      const token=$('#admin-replacement').value.trim();clear(form);
      const result=await rotationProbe(entry,{token,replaces:entry.savedToken,remember:true});
      if(!form.isConnected||!sealed(result.savedToken)||result.savedToken===entry.savedToken||result.savedToken===token)throw Error();
      next={at,sealed:result.savedToken};
     }
     if(!storeRotation(entry,next))throw Error();
     dialog.close();status(next?t('Токен проверен. Замена запланирована.','Token verified. Rotation scheduled.'):t('Замена отменена.','Rotation cancelled.'));
    }catch{err.textContent=t('Не удалось сохранить изменение. Проверьте другой токен и текущий профиль.','Could not save this change. Check the replacement token and current profile.')}
    finally{form.inert=false}
   };
  }
  async function refreshList(saved=false){
   if(flight)return;
   const owner=login,reload=$('#admin-refresh',root);
   if(reload)reload.disabled=true;
   status(uiText('Загрузка…'));
   try{
    let result,notice='';
    const currentRotation=rotationProfile();
    if(!saved&&currentRotation?.rotation&&currentRotation.rotation.at<=Date.now()){
     try{
      const savedToken=currentRotation.rotation.sealed;
      const tested=await rotationProbe(currentRotation,{savedToken});
      const current=rotationProfile();
      if(!current||current.rotation?.sealed!==savedToken||current.rotation.at!==currentRotation.rotation.at||
       !storeProfiles([{...current,savedToken,rotation:undefined},...profiles().slice(1)]))throw Error();
      owner.savedToken=savedToken;result=tested;
      notice=t('Подключение с новым токеном проверено. Токен профиля заменён.','New connection verified. Profile token replaced.');
     }catch{
      if(!connected()||owner!==login)return;
      notice=t('Замена отложена. Проверьте новый токен. Используется прежний.','Rotation deferred. Verify the new token. The previous token is still in use.');
     }
    }
    if(!result)result=await send('list');
    if(!connected()||owner!==login)return;
    if(!Array.isArray(result?.devices)||!Array.isArray(result?.users))throw Error(t('Сервер не вернул список устройств.','Server did not return a device list.'));
    for(const node of result.devices){
     for(const key of ['ips','advertised','approved','tags'])if(!Array.isArray(node[key]))node[key]=[];
    }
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
    state=result;stale=false;snapshot=new Date().toISOString();
    dashboard();
    if(notice){if(result&&currentRotation?.rotation&&!rotationProfile()?.rotation)status(notice);else toast(notice,true)}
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
  function dashboard(loadedPolicy=null){
   const hs=login.provider==='headscale',cloudOwner=!hs&&owner.role==='owner';
   const alternatives=profiles().filter(v=>v.control===activeControl()&&(v.provider!==login.provider||v.server!==login.server));
   root.innerHTML=`<div class="section-heading admin-header">
    <div><h2>${hs?'Headscale':'Tailscale'}</h2><span class="muted" dir="ltr">${E(login.server)}</span></div>
    ${alternatives.length?`<label class="admin-profile-switch">${t('Сменить сервер','Switch server')}<select id="admin-switch"><option value="">${E(login.server)}</option>${alternatives.map((v,i)=>`<option value="${i}">${E(v.server)}</option>`).join('')}</select></label>`:''}
    <div class="actions">${hs&&owner.role==='owner'&&!stale?actionButton('admin-care',careTitle):''}${actionButton('admin-refresh',uiText('Обновить'))}${actionButton('admin-disconnect',uiText('Отключить'))}${login.savedToken&&readSaved()?.savedToken===login.savedToken?actionButton('admin-forget',forgetLabel(),'text-link'):''}</div>
   </div>
   <p role="status" id="admin-status"></p>
   ${state.warning?`<p class="note warn">${E(panelMessage(state.warning))}</p>`:''}
   <div class="serve-tabs admin-tabs" role="group" aria-label="${t('Управление сетью','Network administration')}">
    <button id="admin-devices" type="button" aria-pressed="${section==='devices'}">${devicesLabel} <span class="pill">${state.devices.length}</span></button>
    <button id="admin-users" type="button" aria-pressed="${section==='users'}">${usersLabel} <span class="pill">${state.users.length}</span></button>
    ${hs?`<button id="admin-policy" type="button" aria-pressed="${section==='policy'}">${t('Правила доступа','Access rules')}</button>`:''}
    ${cloudOwner?`<button id="admin-cloud-policy" type="button" aria-pressed="${section==='policy'}">${t('Правила доступа','Access rules')}</button>
      <button id="admin-tenant" type="button" aria-pressed="${section==='tenant'}">${t('Доступ и безопасность','Access and security')}</button>
      <button id="admin-cloud" type="button" aria-pressed="${section==='cloud'}">${t('Журналы и вебхуки','Logs and webhooks')}</button>`:''}
    ${hs?`<button id="admin-health" type="button" aria-pressed="${section==='health'}">${t('Проверка сети','Network checks')}</button>`:''}
    ${owner.role==='owner'?`<button id="admin-journal" type="button" aria-pressed="${section==='journal'}">${t('История изменений','Change history')}</button>`:''}
   </div>
   ${section==='policy'||section==='health'||section==='cloud'||section==='tenant'||section==='journal'?'':`<div class="section-heading admin-tools">
    <input id="admin-filter" class="search" type="search" autocomplete="off" placeholder="${t('Имя, адрес или пользователь','Name, address or user')}" aria-label="${t('Поиск в списке','Search this list')}" maxlength="160">
    ${hs&&!stale?`<div class="actions">${owner.role==='owner'?actionButton('admin-batch',section==='users'?t('Изменить имена','Edit names'):t('Переименовать','Rename devices')):''}
     ${owner.role==='owner'&&section==='devices'&&state.devices.length?actionButton('admin-move',moveTitle):''}
     ${actionButton('admin-new-user',t('Добавить пользователя','Add user'),section==='users'?'primary':'')}${state.users.length?actionButton('admin-register',t('Зарегистрировать устройство','Register device'),section==='devices'?'primary':''):''}</div>`:''}
   </div>`}
   <div id="admin-results"></div>${certMarkup()}
   <dialog id="admin-editor" aria-labelledby="admin-title"></dialog>`;
   bindCertificate();dialog=$('#admin-editor');
   dialog.oncancel=e=>{if(flight)e.preventDefault()};
   dialog.onclose=function(){if(!this.open){clear(this);this.replaceChildren()}};
   const canLeave=()=>!policy||policy.draft===policy.policy||window.confirm(t('Сбросить черновик правил доступа?','Discard your access rule draft?'));
   if($('#admin-switch')){
    decorateFields($('.admin-header',root));
    $('#admin-switch').onchange=e=>{
     const select=e.target,target=select.value===''?null:alternatives[Number(select.value)];
     select.value='';
     if(target&&!flight&&canLeave())switchProfile(target);
    };
   }
   if($('#admin-care'))$('#admin-care').onclick=showCare;
   if($('#admin-batch'))$('#admin-batch').onclick=editBatch;
   $('#admin-disconnect').onclick=()=>{if(canLeave()){pauseSaved();signIn()}};
   if($('#admin-forget'))$('#admin-forget').onclick=()=>{if(canLeave()&&readSaved()?.savedToken===login.savedToken)removeSaved(readSaved())};
   $('#admin-refresh').onclick=()=>{if(!flight&&canLeave()){policy=null;void refreshList()}};
   const tabs=hs?['users','devices','policy','health']:cloudOwner?['users','devices','policy','cloud','tenant']:['users','devices'];
   if(owner.role==='owner')tabs.push('journal');
   for(const tab of tabs){
    const selector=tab==='policy'&&!hs?'#admin-cloud-policy':'#admin-'+tab;
    $(selector).onclick=()=>{
    if(flight||section===tab||!canLeave())return;
    policy=null;
    section=tab;query='';dashboard();$(selector).focus();
    };
   }
   if(section==='tenant'&&cloudOwner)return tenantTools();
   if(section==='cloud'&&cloudOwner)return cloudTools();
   if(section==='journal'&&owner.role==='owner')return void controllerJournal();
   if(section==='policy'){
    if(loadedPolicy){policy={...loadedPolicy,draft:loadedPolicy.policy,kind:'grants',restore:false};showPolicy()}
    else if(!stale)void readPolicy();
    return;
   }
   if(section==='health')return healthReport();
   const filter=$('#admin-filter');
   filter.value=query;
   filter.oninput=()=>{query=filter.value;results()};
   if($('#admin-new-user'))$('#admin-new-user').onclick=()=>startAction('createUser');
   if($('#admin-register'))$('#admin-register').onclick=()=>startAction('register');
   if($('#admin-move'))$('#admin-move').onclick=moveDevice;
   results();
  }

  async function controllerJournal(){
   const el=$('#admin-results'),identity=login;
   status(uiText('Загрузка…'));
   try{
    const reply=await send('controllerJournal');
    if(login!==identity||!connected()||!el.isConnected)return;
    const actionLabels={
     applyPolicy:t('Правила доступа','Access rules'),cloudApply:t('Правила доступа','Access rules'),cloudCreate:t('Создание вебхука','Create webhook'),
     cloudDelete:t('Удаление вебхука','Delete webhook'),cloudUpdate:t('Подписки вебхука','Webhook subscriptions'),cloudTest:t('Проверка вебхука','Test webhook'),
     register:t('Регистрация','Register'),routes:routesLabel,revokeUnused:t('Отзыв маршрутов','Withdraw routes'),rename:t('Имя устройства','Device name'),
     delete:t('Удаление устройства','Delete device'),authorize:t('Одобрение устройства','Device approval'),expire:t('Срок ключа','Key expiration'),
     tags:t('Изменение тегов','Edit tags'),createUser:t('Новый пользователь','Create user'),deleteUser:t('Удаление пользователя','Delete user'),
     updateUser:t('Изменение пользователя','Update user'),invite:t('Приглашение','Invitation'),inviteRevoke:t('Отзыв приглашения','Revoke invitation'),
     roomSchedule:t('Доступ групп','Group access'),peerSchedule:t('Доступ устройств','Device access'),certIssue:t('Сертификат HTTPS','HTTPS certificate')
    };
    status('');
    el.innerHTML=`<p class="muted small">${t('До 128 недавних операций через эту панель на всех серверах. Код HTTP относится к ответу панели. Для изменений вне панели откройте аудит Tailscale.','Up to 128 recent operations from this panel across all servers. HTTP status reflects the panel response. See Tailscale audit for external changes.')}</p>`;
    if(!reply.events.length){el.insertAdjacentHTML('beforeend',`<p>${t('Пока нет записей.','No records yet.')}</p>`);return}
    el.insertAdjacentHTML('beforeend',table([t('Время','Time'),t('Сервер','Server'),t('Пользователь','User'),t('Действие','Action'),'HTTP'],
     reply.events.map(item=>[E(formatDate(new Date(item.at*1000).toISOString())),E(item.provider)+'<small>'+E(item.target||'')+'</small>',E(item.user),E(actionLabels[item.action]||item.action),E(String(item.status))])));
   }catch(error){if(login===identity&&connected()&&el.isConnected)status(error.message,true)}
  }

  // Export only public identifiers. Authentication and the subsequent identity
  // check run on the chosen host, without a remote command or credential API.
  function renewalPlan(node,days){
   const tags=[...node.tags].sort();
   if(!(node.canRenew||node.renewCheck)||!/^[a-zA-Z0-9_-]{1,64}$/.test(node.id)||!tags.length||tags.length>32||
      !tags.every(tag=>/^tag:[a-zA-Z][a-zA-Z0-9-]{0,62}$/.test(tag))||![1,3,7,14].includes(days))throw Error();
   return String.raw`#!/usr/bin/env python3
# Install as /etc/tsk-renew/renew.py on this Linux machine only.
# Requires a dedicated OAuth client with auth_keys write for the exact tags.
import datetime, fcntl, json, os, re, stat, subprocess, sys, time
from pathlib import Path
NODE = ${JSON.stringify(node.id)}
TAGS = ${JSON.stringify(tags)}
DAYS = ${days}
ROOT = Path('/etc/tsk-renew')
FILE = ROOT / 'client.oauth'
MARK = ROOT / 'review-required'

def require(ok):
    if not ok:
        raise ValueError()

def call(*args, parse=True):
    p = subprocess.run(['/usr/bin/tailscale', *args], check=True, timeout=100,
                       stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                       stderr=subprocess.DEVNULL, env={'PATH':'/usr/bin:/bin'})
    if parse:
        return json.loads(p.stdout)

def status():
    data = call('status', '--json')
    me = data['Self']
    require(data['BackendState']=='Running' and me['ID']==NODE and me['OS'].lower()=='linux')
    require(sorted(me['Tags'])==TAGS and not me.get('ExitNodeOption') and not me.get('Expired'))
    require(call('lock','status','--json')['Enabled'] is False)
    prefs = call('debug','prefs')
    require(prefs['ControlURL'].rstrip('/') in ('https://controlplane.tailscale.com','https://login.tailscale.com'))
    require(prefs['AdvertiseRoutes'] in (None, []) and prefs['ExitNodeID']=='' and prefs['RunSSH'] is False)
    require(not prefs.get('AutoExitNode') and not prefs.get('ExitNodeExpression'))
    require(me['KeyExpiry'] and not me['KeyExpiry'].startswith('0001-'))
    expiry = datetime.datetime.fromisoformat(me['KeyExpiry'].replace('Z','+00:00'))
    require(expiry.tzinfo and expiry.timestamp()>time.time())
    require(me['TailscaleIPs'] and prefs['ExitNodeIP'] in (None,''))
    return expiry.timestamp(), sorted(me['TailscaleIPs'])

def secure(path, directory=False):
    st = path.lstat()
    require(st.st_uid==0 and not (st.st_mode & 0o077))
    require(stat.S_ISDIR(st.st_mode) if directory else stat.S_ISREG(st.st_mode) and st.st_nlink==1)

def run(mode):
    require(mode in ('--check','--run') and sys.platform=='linux' and os.geteuid()==0)
    os.umask(0o077)
    secure(ROOT,True)
    secure(FILE)
    with FILE.open('rb') as f:
        fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
        require(not MARK.exists())
        # OAuth registration defaults to ephemeral. Reject a bare secret.
        require(re.fullmatch(rb'tskey-client-[a-zA-Z0-9_-]+\?ephemeral=false&preauthorized=false\n?',f.read(4097)) and f.tell()<=4096)
        end, addresses = status()
        if end-time.time()>DAYS*86400 or mode=='--check':
            print('Identity and deadline checked. No changes.')
            return
        # A failed or interrupted reauth needs local review, never a retry loop.
        MARK.touch(exist_ok=False)
        call('up','--force-reauth','--timeout=75s','--auth-key=file:'+str(FILE),
             '--advertise-tags='+','.join(TAGS),parse=False)
        # The control-plane map may lag the CLI success indication.
        for _ in range(6):
            new, current = status()
            require(current==addresses)
            if new>end and new-time.time()>DAYS*86400:
                break
            time.sleep(2)
        else:
            raise ValueError()
        MARK.unlink()
        print('Renewed. Device, addresses, tags and expiry verified.')

if __name__=='__main__':
    try:
        run(sys.argv[1] if len(sys.argv)==2 else '--check')
    except Exception:
        sys.exit('Renewal unavailable or not confirmed. Inspect the device locally before retrying.')
`;
  }
  function renewalGuide(area,current){
   const eligible=state.devices.filter(n=>(n.canRenew||n.renewCheck)&&n.tags?.length&&Date.parse(n.expiry)>Date.now());
   area.insertAdjacentHTML('beforeend',`<details id="tenant-auto"><summary>${t('Автозамена ключа устройства · Linux','Automatic device key renewal · Linux')}</summary>
    <p>${t('Для отмеченных тегами Linux-узлов с включённым сроком ключа. Сценарий проверяет узел ежедневно при запуске из cron. Не подходит для маршрутизаторов подсетей, Exit Node, Tailnet Lock и Tailscale SSH.','For tagged Linux nodes with expiring keys. Schedule daily checks via cron. Excludes subnet routers, exit nodes, Tailnet Lock and Tailscale SSH.')}</p>
    ${eligible.length?`<label>${uiText('Устройство')}<select id="renew-node">${eligible.map((n,i)=>`<option value="${i}">${E(deviceName(n))} · ${E(n.id)}</option>`).join('')}</select></label>
     <label>${t('За сколько дней до истечения','Days before expiry')}<select id="renew-days">${[1,3,7,14].map(n=>`<option ${n===7?'selected':''}>${n}</option>`).join('')}</select></label>
     <p id="renew-info"></p><p class="note warn">${t('Повторная авторизация может прервать связь. Нужен отдельный вход и выделенный OAuth-клиент этой сети с правом записи auth_keys только для указанных тегов. Файл секрета создайте на узле.','Reauthentication can interrupt access. Keep independent access. Use a dedicated same-tailnet OAuth client with auth_keys write for the exact tags. Create the credential file on the device.')}</p>
     <ol><li>${t('На узле с Python 3.11+ создайте /etc/tsk-renew (root, 0700). Сохраните там renew.py и client.oauth (root, 0600). К секрету в client.oauth допишите','On Python 3.11+ create /etc/tsk-renew (root, 0700). Store renew.py and client.oauth there (root, 0600). Append to the secret in client.oauth')}: <code>?ephemeral=false&amp;preauthorized=false</code></li>
     <li><code>python3 -I /etc/tsk-renew/renew.py --check</code></li>
     <li>${t('После проверки добавьте в crontab root','After checking, add to root’s crontab')}<pre>15 4 * * * /usr/bin/python3 -I /etc/tsk-renew/renew.py --run</pre></li></ol>
     <small>${t('При ошибке после начала замены повтор блокируется файлом review-required. Проверьте узел вручную. Для отмены удалите строку cron и отзовите выделенный OAuth-клиент.','After an unconfirmed renewal, review-required blocks retries. Inspect the machine manually. To disable, remove the cron entry and revoke the dedicated OAuth client.')}</small>
     <label class="check-row"><input id="renew-ack" type="checkbox"><span>${t('Проверил узел, теги и запасной вход','I verified the device, tags and backup access')}</span></label>
     ${actionButton('renew-download',t('Скачать renew.py','Download renew.py'))}`:t('Нет подходящих устройств.','No eligible devices.')}</details>`);
   if(!eligible.length)return;
   const device=$('#renew-node'),days=$('#renew-days'),ack=$('#renew-ack'),save=$('#renew-download'),info=$('#renew-info');
   function change(){
    const n=eligible[Number(device.value)];
    ack.checked=false;save.disabled=true;
    info.textContent=n.tags.join(', ')+' · '+formatDate(n.expiry)+' · '+(n.renewCheck?
     t('Сервер не сообщил маршруты. Перед настройкой обязательно выполните локальную проверку.','Routes missing from server data. Run the local check before scheduling.'):
     t('Нужна проверка на устройстве.','Device verification required.'));
   }
   device.onchange=days.onchange=change;change();
   ack.onchange=()=>save.disabled=!ack.checked;
   save.onclick=()=>{
    if(!current()||!ack.checked||owner.role!=='owner')return;
    try{
     const content=renewalPlan(eligible[Number(device.value)],Number(days.value));
     const link=document.createElement('a');
     link.href=URL.createObjectURL(new Blob([content],{type:'text/plain'}));link.download='renew.py';link.click();
     setTimeout(()=>URL.revokeObjectURL(link.href),2000);
    }catch{status(t('Проверьте теги устройства.','Verify the device tags.'),true)}
   };
   decorateFields($('#tenant-auto'));
  }

  function lockGuide(area,reply,current){
   const choices=reply.enabled?[
    ['replace',t('Заменить доверенное устройство','Replace signing device')],
    ['disable',t('Отключить Tailnet Lock','Disable Tailnet Lock')],
    ['recover',t('Вернуть доступ','Recover access')]
   ]:[['init',t('Включить Tailnet Lock','Enable Tailnet Lock')]];
   const steps={
    init:[
     t('На всех узлах установлена Tailscale 1.46.1 или новее. В консоли выбрана сеть этого роутера.','All nodes run Tailscale 1.46.1 or later. I selected the router’s network in the console.'),
     t('В Device management → Enable Tailnet Lock выбраны минимум два разных подписывающих устройства. Я сверил ключи на каждом через tailscale lock status и выбрал способ хранения секретов.','In Device management → Enable Tailnet Lock, I chose at least two distinct signers, checked their keys with tailscale lock status and chose recovery options.'),
     t('Команду tailscale lock init из консоли выполнил на выбранном подписывающем узле. Однократно показанные секреты отключения сохранил вне панели.','I ran the console-generated tailscale lock init on a signing node and stored the one-time disablement secrets outside this panel.'),
     t('На обоих узлах tailscale lock status показывает одинаковые доверенные ключи.','Both signers report the same trusted keys in tailscale lock status.')
    ],
    replace:[
     t('Старое устройство не скомпрометировано. При компрометации используйте раздел отзыва в инструкции Tailscale.','The old device is not compromised. For a compromise follow the official revocation procedure.'),
     t('На новом устройстве получил публичный tlpub через tailscale lock status. На доверенном узле выполнил tailscale lock add с полным проверенным tlpub.','I obtained the public tlpub with tailscale lock status and ran tailscale lock add with the verified full tlpub on a trusted signer.'),
     t('Другой подписывающий узел видит новый ключ. Я проверил доступ через него и оставляю не менее двух подписывающих узлов.','Another signer sees the new key. I tested access and will keep at least two signing nodes.'),
     t('На сохраняемом узле выполнил tailscale lock remove с полным старым tlpub и сверил повторные подписи.','I ran tailscale lock remove with the old full tlpub on a retained signer and verified re-signing.')
    ],
    disable:[
     t('Понимаю, что новые узлы смогут подключаться без дополнительной подписи во всей этой сети.','I understand this removes the extra signature requirement across the tailnet.'),
     t('В Device management → Disable Tailnet Lock ввёл один секрет отключения только в официальной консоли и подтвердил действие. Считаю использованный секрет публичным.','In Device management → Disable Tailnet Lock I entered one disablement secret only in the official console and confirmed. The used secret is now public.'),
     t('Сверил tailscale lock status на нескольких устройствах. При новом включении сохраню новые секреты.','I checked tailscale lock status on multiple devices. Reinitialization requires fresh recovery secrets.')
    ],
    recover:[
     t('Сверил tailscale lock status и tailscale lock log на оставшихся узлах. Если утеряно одно доверенное устройство, но осталось второе, сначала добавлю новое через «Заменить».','I checked tailscale lock status and tailscale lock log on surviving nodes. If a trusted signer remains, I will use Replace to add a new one.'),
     t('Если подписывающих узлов нет, использовал сохранённый секрет в Device management → Disable Tailnet Lock. Если секрет утерян и при включении создан резерв для поддержки, обратился в Tailscale. Без секрета или резерва остановитесь.','If all signers are lost, I used my stored disablement secret in Device management → Disable Tailnet Lock or contacted support if escrow was configured. Without a secret or escrow, stop here.'),
     t('Проверил состояние сети. Если блокировка снята, заново включу её с новыми подписывающими устройствами и сохраню новые секреты.','I verified the network state. If disabled, I will initialize with new trusted signers and save fresh secrets.')
    ]
   };
   area.insertAdjacentHTML('beforeend',`<details id="lock-guide"><summary>${t('Пошаговое управление Tailnet Lock','Tailnet Lock walkthrough')}</summary>
    <p class="note warn">${t('Сначала проверьте независимый вход. Эти действия выполняет владелец или администратор в консоли Tailscale и терминале. Секреты и вывод команд сюда не вставляйте.','Test independent access first. An owner or administrator performs these steps in the Tailscale console and terminal. Keep all secrets and command output outside this panel.')}</p>
    <a target="_blank" rel="noopener noreferrer" href="https://tailscale.com/docs/features/tailnet-lock">${t('Официальная инструкция','Official guide')}</a> ·
    <a target="_blank" rel="noopener noreferrer" href="https://console.tailscale.com/admin/settings/device-management">Device management</a>
    <label>${t('Задача','Task')}<select id="lock-operation">${choices.map(([v,label])=>`<option value="${v}">${label}</option>`).join('')}</select></label>
    <div id="lock-steps"></div>${actionButton('lock-verify',t('Сверить с роутером','Verify router state'))}<p role="status"></p></details>`);
   const guide=$('#lock-guide'),select=$('#lock-operation'),stepsBox=$('#lock-steps'),verify=$('#lock-verify'),note=$('[role=status]',guide);
   const update=()=>{
    note.textContent='';verify.disabled=true;
    stepsBox.innerHTML=[t('У меня есть независимый вход и права администратора этой сети.','I have independent access and administrator permissions for this tailnet.'),...steps[select.value]].map((label,i)=>
     `<label class="check-row" ${i?'hidden':''}><input type="checkbox"><span>${i+1}. ${label}</span></label>`).join('');
    const fields=$$('input',stepsBox);
    stepsBox.onchange=()=>{
     let done=true;
     fields.forEach(box=>{box.parentNode.hidden=!done;if(!done)box.checked=false;done=done&&box.checked});
     verify.disabled=!done;note.textContent='';
    };
   };
   decorateFields(guide);select.onchange=update;update();
   verify.onclick=async()=>{
    if(!current()||flight||verify.disabled)return;
    const task=select.value;
    verify.disabled=select.disabled=true;stepsBox.inert=true;
    try{
     const fresh=await send('tailLockView',{});
     if(!current()||!guide.isConnected)return;
     const ok=fresh.router===reply.router&&(
      task==='disable'?!fresh.enabled:
      task==='recover'?(!fresh.enabled||fresh.signed&&fresh.trusted>=2):
      fresh.enabled&&fresh.signed&&fresh.trusted>=2&&(task!=='replace'||fresh.revision!==reply.revision));
     note.textContent=(ok?t('Проверено на роутере.','Router verified.'):t('Результат не подтверждён.','Result not confirmed.'))+' '+(fresh.enabled?t('Включено','Enabled'):t('Отключено','Disabled'))+' · '+t('Доверенных ключей','Trusted keys')+' '+fresh.trusted+'. '+t('Обновите статус и сверьте полные ключи на устройствах.','Refresh status and compare the full keys on each device.');
    }catch{note.textContent=t('Не удалось перечитать статус.','Could not refresh state.')}
    finally{verify.disabled=select.disabled=stepsBox.inert=false}
   };
  }
  function tenantTools(){
   const pane=$('#admin-results'),identity=login,valid=()=>connected()&&login===identity&&section==='tenant'&&pane.isConnected;
   if(stale||!valid())return;
   const topics=[
    ['memberView',usersLabel],['memberInvites',t('Приглашения в сеть','Tailnet invitations')],
    ['authKeys',t('Сроки и замена ключей','Key expiry and replacement')],
    ['shareList',t('Доступ к одному устройству','Share one device')],
    ['postureView',t('Проверка устройства','Device posture')],
    ['tailLockView','Tailnet Lock'],['streamView',t('Экспорт журналов','Log streaming')]
   ];
   const options=items=>items.map(([id,text])=>`<option value="${E(id)}">${E(text)}</option>`).join('');
   const select=(id,label,items)=>`<label>${label}<select id="${id}">${options(items)}</select></label>`;
   pane.innerHTML=`<section class="admin-cloud-tools"><p class="muted small">${t('Доступ зависит от прав токена и тарифа. Tailnet Lock относится к сети самого роутера.','Features depend on token scopes and plan. Tailnet Lock refers to the router’s own network.')}</p>
   <div class="section-heading">${select('tenant-kind',t('Раздел','View'),topics)}
    <div id="tenant-target"></div>${actionButton('tenant-load',t('Проверить','Check'),'primary')}</div>
    <div id="tenant-area" aria-live="polite"></div></section>`;
   const area=$('#tenant-area'),target=$('#tenant-target'),kind=$('#tenant-kind'),load=$('#tenant-load');
   decorateFields(pane);
   const actions=t('Действия','Actions'),revoke=t('Отозвать','Revoke'),expiry=t('Действует до','Expires'),until=t('Дней до истечения','Lifetime in days');
   function change(){
    const view=kind.value;
    target.innerHTML=view==='memberView'?select('tenant-id',t('Пользователь','User'),state.users.map(u=>[u.id,userName(u)])):
     view==='streamView'?select('tenant-id',t('Тип журнала','Log type'),[['configuration',t('Аудит изменений','Configuration audit')],['network',t('Сетевые потоки','Network flows')]]):
     ['shareList','postureView'].includes(view)?select('tenant-id',uiText('Устройство'),state.devices.map(d=>[d.id,deviceName(d)+' · '+d.id])):'';
    const item=$('#tenant-id',target);
    decorateFields(target);
    const reset=()=>{
     area.replaceChildren();status('');
     load.disabled=!!item&&!item.value;
     if(load.disabled)area.textContent=t('Нет доступных записей.','No entries available.');
    };
    if(item)item.onchange=reset;
    reset();
   }
   kind.onchange=change;change();
   load.onclick=async()=>{
    if(!valid()||flight)return;
    const view=kind.value,item=$('#tenant-id',target),id=item?.value,label=item?.selectedOptions[0]?.textContent;
    const params=item?(view==='streamView'?{name:id}:{id}):{};
    const current=()=>valid()&&view===kind.value&&(!item||(item.isConnected&&item.value===id));
    area.replaceChildren();status(uiText('Загрузка…'));
    load.disabled=true;
    try{
     const reply=await send(view,params);
     if(!current())return;
     status('');
     const revision=reply.revision;
     const button=(id,text,fn,style='')=>{
      area.insertAdjacentHTML('beforeend',actionButton(id,text,style));
      $('#'+id,area).onclick=fn;
     };
     function review(op,title,hint,fields='',read=()=>({})){
      if(!current()||flight)return;
      openEditor(title,`<div class="admin-care"><strong>${E(label||topics.find(([k])=>k===view)[1])}</strong>
       <p>${E(hint)}</p><form id="tenant-form" autocomplete="off">${fields}
       <label class="check-row"><input id="tenant-ack" type="checkbox" required><span>${t('Подтверждаю действие','I confirm this action')}</span></label>
       <div class="dialog-actions"><button type="submit" class="primary">${title}</button>${actionButton('admin-cancel',uiText('Отмена'))}</div></form></div>`);
      const curr=dialog;
      $('#admin-cancel').onclick=()=>curr.close();
      $('#tenant-form').onsubmit=async ev=>{
       ev.preventDefault();if(!current()||flight||!curr.open||!$('#tenant-ack').checked)return;
       const body={...params,revision,...read(),expect:op};
       lockEditor();
       try{
        const result=await send(op,body);
        if(!current()||curr!==dialog||!curr.open)return;
        area.replaceChildren();
        if(result.issued){
         openEditor(title,`<p>${t('Скопируйте ключ сейчас. Прежний ключ можно отозвать отдельно после проверки нового.','Copy the key now. You can revoke the previous key separately after checking the new one.')}</p>
          <strong>ID ${E(result.id)}</strong><input id="tenant-key" type="password" aria-label="Auth key" autocomplete="off" readonly>
          ${op==='authIssue'&&body.id&&result.rotationProof?`<div class="admin-care">
           <label class="check-row"><input type="checkbox" id="tenant-replacement-saved"><span>${t('Новый ключ сохранён. Разрешаю повторную проверку и отзыв прежнего ключа','I saved the new key. Recheck and revoke the old key')} · ID ${E(body.id)}</span></label>
           ${actionButton('tenant-replacement-finish',t('Завершить замену','Complete rotation'),'danger')}
           <small id="tenant-replacement-state" role="status">${t('Если одноразовый ключ уже использован, проверьте устройство и отзовите прежний ключ вручную.','If the single-use key was already consumed, verify the device and revoke the old key separately.')}</small></div>`:''}
          <div class="dialog-actions">${actionButton('tenant-copy',t('Скопировать','Copy'),'primary')}${actionButton('admin-cancel',uiText('Закрыть'))}</div>`);
         const box=$('#tenant-key');box.value=result.issued;result.issued='';
         $('#tenant-copy').onclick=async ev=>{
          const btn=ev.currentTarget;
          try{if(!window.isSecureContext||!navigator.clipboard?.writeText)throw Error();await navigator.clipboard.writeText(box.value);btn.textContent=t('Скопировано','Copied')}
          catch{if(box.isConnected){box.type='text';box.select();btn.textContent=t('Скопируйте вручную','Copy manually')}}
         };
         const finish=$('#tenant-replacement-finish'),saved=$('#tenant-replacement-saved');
         if(finish){
          finish.disabled=true;
          saved.onchange=()=>finish.disabled=!saved.checked;
          finish.onclick=async()=>{
           if(!current()||flight||!saved.checked||finish.disabled||!window.confirm(t('Отозвать прежний ключ после проверки нового?','Revoke the old key after verifying the new one?')+' ID '+body.id+' → '+result.id))return;
           saved.disabled=finish.disabled=true;
           const note=$('#tenant-replacement-state'),validDialog=()=>current()&&curr===dialog&&curr.open&&box.isConnected;
           note.textContent=uiText('Загрузка…');
           try{
            const fresh=await send('authKeys');
            if(!validDialog())return;
            if(!fresh.revision||body.id===result.id||![body.id,result.id].every(key=>fresh.keys.some(k=>k.id===key&&k.keyType==='auth'&&!k.invalid&&!k.revoked))){
             note.textContent=t('Один из ключей недоступен. Отзыв не отправлен.','One key is unavailable. No revocation sent.');return;
            }
            await send('authRevoke',{id:body.id,replacementId:result.id,rotationProof:result.rotationProof,revision:fresh.revision,expect:'authRevoke'});
            if(validDialog())note.textContent=t('Прежний ключ отозван.','Old key revoked.');
           }catch{if(validDialog())note.textContent=t('Проверьте состояние обоих ключей в списке. Повторный отзыв не отправлен.','Check both keys in the list. Revocation was not retried.')}
          };
         }
         $('#admin-cancel').onclick=()=>{box.value='';curr.close()};
        }else curr.close();
        status(t('Запрос принят. Нажмите «Проверить» для повторной сверки.','Request accepted. Select Check to verify the result.'));
       }catch(e){if(current()&&dialog===curr){clear(curr);curr.close();area.replaceChildren();status(e.message,true)}}
      };
     }
     if(view==='memberView'){
      const u=reply.member;
      area.innerHTML=table([t('Пользователь','User'),t('Роль','Role'),uiText('Состояние'),devicesLabel],[[E(u.loginName),E(u.role),E(u.status),E(String(u.deviceCount))]]);
      if(u.type!=='member'||u.role==='owner')return;
      const warn=t('Действие затронет все устройства пользователя.','This affects all devices owned by this user.');
      const control=(op,text)=>button('tenant-'+op,text,()=>review(op,text,u.loginName+' · '+warn));
      if(u.status==='needs-approval')control('memberApprove',t('Одобрить','Approve'));
      if(u.status==='suspended')control('memberRestore',t('Вернуть доступ','Restore access'));
      if(['active','idle'].includes(u.status)){
       const role=t('Сменить роль','Change role');
       button('tenant-role',role,()=>review('memberRole',role,u.loginName+' · '+u.role+'. '+t('Проверьте, какие права вы передаёте. Изменение собственной роли может закрыть доступ к API.','Check the permissions you grant. Changing your own role can remove API access.'),
        select('tenant-role-value',t('Новая роль','New role'),['member','auditor','it-admin','network-admin','billing-admin','admin'].filter(v=>v!==u.role).map(v=>[v,v])),()=>({name:$('#tenant-role-value').value})));
       control('memberSuspend',t('Приостановить доступ','Suspend access'));
      }
     }else if(view==='memberInvites'||view==='shareList'){
      const one=view==='shareList',title=one?t('Открыть доступ к узлу','Share device'):t('Пригласить в сеть','Invite to tailnet');
      const info=one?t('Используйте личный токен API. Tailscale отправит на почту одноразовое приглашение к этому устройству без права использовать Exit Node. Уже принятый доступ отзывайте в консоли Tailscale.','Use a personal API token. Tailscale will email a single-use invitation to this device without exit node access. Revoke accepted shares in the Tailscale console.'):
       t('Tailscale отправит приглашение в сеть с ролью member. Доступ определяют правила сети.','Tailscale will email a tailnet invitation with the member role. Access depends on network policy.');
      area.innerHTML=`<p>${info}</p>`+table([t('Получатель','Recipient'),t('Доступ','Access'),actions],reply.entries.map((v,i)=>[E(v.email||v.id),
       E(one?(v.exit?'Exit Node':t('Только узел','Device only')):v.role),v.accepted?t('Принято','Accepted'):v.multi?'—':actionButton('tenant-cancel-'+i,revoke,'text-link')]));
      reply.entries.forEach((v,i)=>{
       const b=$('#tenant-cancel-'+i);if(b)b.onclick=()=>review(one?'shareCancel':'memberCancel',revoke,v.email||v.id,'',()=>({userId:v.id}));
      });
      button('tenant-invite',title,()=>review(one?'shareInvite':'memberInvite',title,info,slots('recipient',t('Электронная почта','Email'),'','type="email" maxlength="254"'),()=>({email:$('#admin-recipient').value.trim()})));
     }else if(view==='authKeys'){
      const issue=t('Создать одноразовый ключ','Create single-use key'),replace=t('Заменить','Replace');
      const create=old=>review('authIssue',old?replace:issue,(old?old.id+' · ':'')+t('Новый ключ для регистрации одного устройства без тегов и автоматического одобрения. Старый ключ продолжит действовать до отдельного отзыва.','The new key enrolls one device without tags or preapproval. The old key remains valid until you explicitly revoke it.'),
       slots('days',until,'','type="number" min="1" max="90" value="1"')+`<label>${t('Название в Tailscale (по желанию)','Tailscale description (optional)')}<input id="tenant-description" maxlength="50" pattern="[a-zA-Z0-9][a-zA-Z0-9 \\-]{0,49}" placeholder="TailscaleKeen" autocomplete="off"></label>
       <small>${t('Латинские буквы, цифры, пробелы и дефис. Не указывайте пароли.','Letters A–Z, digits, spaces and hyphens. Do not enter credentials.')}</small><label class="check-row"><input id="tenant-ephemeral" type="checkbox"><span>${t('Временное устройство','Ephemeral device')}</span></label>`,
       ()=>({id:old?.id||'',name:$('#tenant-description').value.trim(),days:Number($('#admin-days').value),ephemeral:$('#tenant-ephemeral').checked}));
      const eligible=v=>v.keyType==='auth'&&!v.invalid&&!v.revoked;
      const checked=Date.now();
      const soon=(v,days)=>eligible(v)&&expiryDays(v.expires,checked)>0&&expiryDays(v.expires,checked)<=days;
      area.innerHTML=`<p>${t('Ключи моей учётной записи. Срок ключей регистрации истечёт за 7 дней','My account keys. Auth keys expiring in 7 days')} · <strong>${reply.keys.filter(v=>soon(v,7)).length}</strong></p>
       <div class="section-heading">${select('tenant-key-scope',t('Показывать','Show'),[['all',t('Все ключи','All keys')],['auth',t('Для регистрации','Auth keys')],['soon',t('Истекают за 7 дней','Expiring in 7 days')],['30',t('Истекают за 30 дней','Expiring in 30 days')],['90',t('Истекают за 90 дней','Expiring in 90 days')]])}
        <label>${t('Поиск по ID','Find key ID')}<input id="tenant-key-find" autocomplete="off" type="search"></label></div><div id="tenant-key-table"></div>`;
      decorateFields(area);
      const showKeys=()=>{
       const scope=$('#tenant-key-scope').value,find=$('#tenant-key-find').value.trim().toLowerCase();
       const filtered=reply.keys.map((v,i)=>({v,i})).filter(({v})=>v.id.toLowerCase().includes(find)&&(scope==='all'||(scope==='auth'?v.keyType==='auth':soon(v,scope==='soon'?7:Number(scope)))));
       if(scope!=='all'&&scope!=='auth')filtered.sort((a,b)=>Date.parse(a.v.expires)-Date.parse(b.v.expires));
       $('#tenant-key-table').innerHTML=filtered.length?table(['ID',t('Тип','Type'),expiry,actions],filtered.map(({v,i})=>[E(v.id),E(v.keyType),E(formatDate(v.expires)+(eligible(v)?dueIn(v.expires,checked):'')),eligible(v)?`<div class="actions">${actionButton('tenant-detail-'+i,t('Условия','Details'),'text-link')}${actionButton('tenant-rotate-'+i,replace,'text-link')}${actionButton('tenant-revoke-'+i,revoke,'text-link')}</div>`:'—'])):t('Нет записей','No entries');
       for(const {v,i} of filtered){
        if(!eligible(v))continue;
        $('#tenant-detail-'+i).onclick=async()=>{
         if(!current()||flight)return;
         try{
          const info=await send('authDetails',{id:v.id,revision});
          if(!current()||info.id!==v.id)return;
          const yn=value=>value==null?'—':value?t('Да','Yes'):t('Нет','No');
          openEditor(t('Ключ регистрации','Auth key')+' · '+v.id,'<dl class="definition">'+[
           [t('Создан','Created'),E(formatDate(v.created))],[expiry,E(formatDate(v.expires))],
           [t('Многоразовый','Reusable'),yn(info.reusable)],[t('Временное устройство','Ephemeral device'),yn(info.ephemeral)],
           [t('Автоодобрение','Preapproved'),yn(info.preauthorized)],[t('Тегов','Tags'),E(String(info.tagCount))]].map(([k,val])=>`<dt>${k}</dt><dd>${val}</dd>`).join('')+'</dl>');
         }catch(err){if(current())status(err.message,true)}
        };
        $('#tenant-rotate-'+i).onclick=()=>create(v);
        $('#tenant-revoke-'+i).onclick=()=>review('authRevoke',revoke,v.id+' · '+t('Новые регистрации по этому ключу станут невозможны. Уже подключённые устройства сохранят доступ.','New registrations with this key will stop. Already enrolled devices retain access.'),'',()=>({id:v.id}));
       }
      };
      $('#tenant-key-scope').onchange=showKeys;$('#tenant-key-find').oninput=showKeys;showKeys();
      button('tenant-key-new',issue,()=>create());
      renewalGuide(area,current);
     }else if(view==='postureView'){
      const rows=reply.rows.sort((a,b)=>a.attribute.localeCompare(b.attribute));
      area.innerHTML=`<p>${t('Проверка фактических атрибутов устройства. Окончательный доступ определяют правила сети.','Check actual device attributes. Tailnet policy determines effective access.')}</p>`;
      if(!rows.length){area.append(t('Нет атрибутов.','No attributes.'));return}
      area.insertAdjacentHTML('beforeend',table([t('Атрибут','Attribute'),t('Значение','Value'),expiry],rows.map(v=>[E(v.attribute),E(String(v.value)),(v.expired?`<span class="error">${t('Истёк','Expired')}</span> `:'')+E(formatDate(v.expires))])));
      area.insertAdjacentHTML('beforeend',`<form id="tenant-compare">${select('tenant-attr',t('Атрибут','Attribute'),rows.map((v,i)=>[String(i),v.attribute]))}${slots('expected',t('Ожидаемое значение','Expected value'),'','maxlength="512"')}<button type="submit">${t('Сравнить','Compare')}</button><output></output></form>`);
      const form=$('#tenant-compare');decorateFields(form);
      form.oninput=form.onchange=()=>{$('output',form).textContent=''};
      form.onsubmit=e=>{
       e.preventDefault();const row=rows[Number($('#tenant-attr').value)];
       const validUntil=!row.expires||Date.parse(row.expires)>Date.now();
       $('output',form).textContent=validUntil&&!row.expired&&String(row.value)===$('#admin-expected').value?t('Совпадает','Match'):t('Значение отличается или срок истёк','Mismatch or expired');
      };
     }else if(view==='tailLockView'){
      const yes=v=>v?t('Да','Yes'):t('Нет','No');
      area.innerHTML=`<p>${t('Локальный клиент роутера. Включение, отключение и восстановление выполняются в штатной консоли.','Local router client. Use the official console for initialization, disabling and recovery.')}</p>`+
       table([t('Роутер','Router'),t('Включено','Enabled'),t('Подписан','Signed'),t('Доверенные ключи','Trusted keys'),t('Видимые узлы','Visible peers')],[[E(reply.router),yes(reply.enabled),yes(reply.signed),String(reply.trusted),String(reply.visible)]]);
      if(reply.signers?.length)area.insertAdjacentHTML('beforeend',table([t('Конец публичного ключа','Public key suffix'),t('Вес','Weight'),t('Этот роутер','This router')],reply.signers.map(k=>[E(k.suffix),E(String(k.votes)),yes(k.local)])));
      if(reply.enabled){
       const labels=new Map([['add-key',t('Добавлен ключ','Added key')],['remove-key',t('Удалён ключ','Removed key')],['update-key',t('Обновлён ключ','Updated key')],['checkpoint',t('Контрольная точка','Checkpoint')],['no-op',t('Без изменений','No changes')]]);
       area.insertAdjacentHTML('beforeend',`<details id="tenant-lock-log"><summary>${t('Последние изменения доверия','Recent trust changes')}</summary>${Array.isArray(reply.changes)?
        reply.changes.length?'<ol>'+reply.changes.map(k=>'<li>'+E(labels.get(k)||t('Другая операция','Other operation'))+'</li>').join('')+'</ol>':t('Нет записей','No entries'):
        t('Клиент не вернул журнал в поддерживаемом формате.','This client did not return a supported log.')}</details>`);
      }
      lockGuide(area,reply,current);
      if(!reply.pending.length)return;
      area.insertAdjacentHTML('beforeend',table([t('Без подписи','Filtered peers'),t('Конец ключа','Key suffix')],reply.pending.map(v=>[E(v.name),E(v.suffix)])));
      if(!reply.canSign){area.append(t('Для подписи нужен доверенный роутер.','A trusted router is required to sign.'));return}
      const sign=t('Подписать узел','Sign device');
      button('tenant-sign',sign,()=>review('tailLockSign',sign,reply.router+' · '+t('Сверьте оба публичных ключа на самом добавляемом устройстве командой tailscale lock status. Подпись разрешит подключение узла.','Verify both public keys on the joining device using tailscale lock status. Signing authorizes the node.'),
       slots('node-key',t('Публичный ключ узла','Public node key'),'nodekey:…','pattern="nodekey:[a-f0-9]{64}"')+slots('rotation',t('Публичный ключ ротации','Public rotation key'),'tlpub:…','pattern="[tn]lpub:[a-f0-9]{64}"'),
       ()=>({node:$('#admin-node-key').value.trim(),rotation:$('#admin-rotation').value.trim()})));
     }else if(view==='streamView'){
      const destinations=['elastic','splunk','panther','cribl','crowdstrike','datadog','axiom'];
      area.innerHTML=reply.destination?table([t('Приёмник','Destination'),t('Сервер','Server'),t('Сжатие','Compression'),t('Интервал, мин','Interval, min')],[[E(reply.destination),E(reply.host),E(reply.compression),E(String(reply.period))]]):`<p>${reply.unconfirmed?t('Нет настроек или чтение недоступно. Проверьте права и тариф до замены.','No configuration or read access unavailable. Verify permissions and plan before replacing.'):t('Выгрузка не настроена.','No stream configured.')}</p>`;
      if(reply.destination&&!destinations.includes(reply.destination)){area.append(t('Используйте консоль Tailscale для этого приёмника.','Manage this destination in the Tailscale console.'));return}
      const setup=t('Настроить выгрузку','Configure stream'),stop=t('Остановить выгрузку','Stop streaming');
      button('tenant-setup',setup,()=>review('streamSet',setup,(reply.host?reply.host+' · ':'')+t('Полная замена настроек. Tailscale будет отправлять данные этого журнала указанному получателю. Используйте отдельный токен получателя.','Replaces the entire configuration. Tailscale will send this log to the specified recipient. Enter a separate destination token.'),
       select('tenant-destination',t('Приёмник','Destination'),destinations.map(v=>[v,v]))+slots('stream-url','HTTPS','https://logs.example.org/events','type="url" maxlength="2048" pattern="https://.+"')+
       `<label>${t('Логин, если нужен','Optional username')}<input id="tenant-user" autocomplete="off" maxlength="256"></label>`+
       password('stream-token',t('Токен получателя','Destination token'))+select('tenant-compression',t('Сжатие','Compression'),['none','gzip','zstd'].map(v=>[v,v]))+
       slots('period',t('Интервал, мин','Interval, min'),'','type="number" min="0" max="1440" value="5"'),
       ()=>({stream:{destinationType:$('#tenant-destination').value,url:$('#admin-stream-url').value.trim(),user:$('#tenant-user').value,token:$('#admin-stream-token').value,compressionFormat:$('#tenant-compression').value,uploadPeriodMinutes:Number($('#admin-period').value)}})));
      if(reply.destination)button('tenant-stop',stop,()=>review('streamStop',stop,reply.host+' · '+t('Настройки получателя будут удалены.','The destination configuration will be deleted.')));
     }
    }catch(error){if(current())status(error.message,true)}
    finally{if(current())load.disabled=false}
   };
  }
  function cloudTools(){
   const pane=$('#admin-results'),identity=login,valid=()=>connected()&&login===identity&&section==='cloud'&&pane.isConnected;
   if(stale||!valid())return;
   const desc=t('Подключённый токен определяет сеть. Доступ зависит от разрешений API и тарифного плана.','The connected token determines the tailnet. Access depends on API scopes and plan.');
   const actions=[
    ['cloudAudit',t('Аудит изменений','Configuration audit')],
    ['cloudTraffic',t('Сетевые потоки','Network flows')],
    ['cloudHooks',t('Вебхуки','Webhooks')],
    ['cloudStatus',t('Отправка журналов','Log streaming')]
   ];
   pane.innerHTML=`<section class="admin-cloud-tools"><p class="muted small">${desc}</p>
   <div class="section-heading">
    <label>${t('Раздел','View')}<select id="cloud-kind">${actions.map(([key,label])=>`<option value="${key}">${label}</option>`).join('')}</select></label>
    <div id="cloud-period-row"><label>${t('Период','Period')}<select id="cloud-period"><option value="5">5 ${t('минут','minutes')}</option><option value="60">1 ${t('час','hour')}</option><option value="1440">24 ${t('часа','hours')}</option></select></label></div>
    <div id="cloud-stream-row" hidden><label>${t('Тип журнала','Log type')}<select id="cloud-stream"><option value="configuration">${actions[0][1]}</option><option value="network">${actions[1][1]}</option></select></label></div>
    ${actionButton('cloud-read',uiText('Обновить'),'primary')}
    <button id="cloud-stream-settings" type="button" hidden>${t('Настроить выгрузку','Configure stream')}</button>
   </div>
   <div id="cloud-table" aria-live="polite"></div></section>`;
   decorateFields(pane);
   const area=$('#cloud-table'),kind=$('#cloud-kind'),period=$('#cloud-period'),stream=$('#cloud-stream'),refresh=$('#cloud-read');
   const hookLabel=t('Добавить вебхук','Add webhook');
   function change(){
    if(!valid())return;
    area.replaceChildren();status('');
    $('#cloud-period-row').hidden=!['cloudAudit','cloudTraffic'].includes(kind.value);
    $('#cloud-stream-row').hidden=kind.value!=='cloudStatus';
    $('#cloud-stream-settings').hidden=kind.value!=='cloudStatus';
   }
   $('#cloud-stream-settings').onclick=()=>{
    if(!valid()||flight)return;
    const name=stream.value;$('#admin-tenant').click();
    $('#tenant-kind').value='streamView';$('#tenant-kind').onchange();
    $('#tenant-id').value=name;$('#tenant-id').onchange();$('#tenant-load').click();
   };
   kind.onchange=period.onchange=stream.onchange=change;
   refresh.onclick=()=>load();
   async function load(){
    if(!valid()||flight)return;
    const action=kind.value,minutes=Number(period.value),name=stream.value;
    status(uiText('Загрузка…'));area.replaceChildren();refresh.disabled=true;
    try{
     const fields=action==='cloudStatus'?{name}:action==='cloudHooks'?{}:{minutes};
     const data=await send(action,fields);
     if(!valid()||action!==kind.value||minutes!==Number(period.value)||name!==stream.value)return;
     status('');
     if(action==='cloudHooks'){hooks(data);return}
     if(action==='cloudStatus'){
      area.innerHTML=table([t('События','Entries'),t('Отправлено','Sent'),t('Ошибки запросов','Failed requests'),t('Активность','Last activity')],
       [[E(String(data.numEntriesSent)),E(bytes(data.numBytesSent)),E(data.numFailedRequests+' / '+data.numTotalRequests),E(formatDate(data.lastActivity))]]);
      return;
     }
     if(!data.rows.length){area.textContent=t('Нет записей за этот период.','No records in this period.');return}
     const hdr=t('Время','Time');
     area.innerHTML=(data.truncated?`<p class="note warn">${t('Показаны последние 250 записей ответа.','Showing the last 250 response entries.')}</p>`:'')+
      (action==='cloudAudit'?table([hdr,t('Инициатор','Actor'),t('Действие','Action'),t('Объект','Target'),t('Источник','Origin')],
        data.rows.map(v=>[formatDate(v.time),v.actor,v.action,v.target,v.origin].map(E))):
       table([hdr,t('Узел','Node'),t('Источник','Source'),t('Назначение','Destination'),t('Трафик','Traffic')],
        data.rows.map(v=>[E(formatDate(v.time)),E(v.node)+'<small>'+E(v.type)+' · '+E(v.proto)+'</small>',E(v.src),E(v.dst),E('↓ '+bytes(v.rx)+' · ↑ '+bytes(v.tx))])));
    }catch(error){if(valid())status(error.message,true)}
    finally{refresh.disabled=false}
   }
   function hooks(data){
    const labels={cloudUpdate:t('Подписки','Subscriptions'),cloudTest:t('Тест','Test'),cloudDelete:t('Удалить','Delete'),cloudCreate:hookLabel};
    area.innerHTML=actionButton('cloud-create',hookLabel)+table([t('Адрес','Host'),t('Подписки','Subscriptions'),t('Действия','Actions')],data.hooks.map((v,i)=>[
     E(v.host)+'<small>ID '+E(v.id)+'</small>',E((v.events||[]).join(', ')),`<div class="actions">${['cloudUpdate','cloudTest','cloudDelete'].map(k=>actionButton(k+i,labels[k],'text-link')).join('')}</div>`
    ]));
    $('#cloud-create').onclick=()=>edit('cloudCreate');
    data.hooks.forEach((v,i)=>['cloudUpdate','cloudTest','cloudDelete'].forEach(k=>$('#'+k+i).onclick=()=>edit(k,v)));
    function edit(op,hook){
     const editing=op==='cloudCreate'||op==='cloudUpdate';
     const hint=op==='cloudTest'?t('Tailscale отправит тестовое событие на этот адрес.','Tailscale will send a test event to this address.'):
      op==='cloudDelete'?t('Доставка всех событий на этот адрес прекратится.','All event delivery to this address will stop.'):
      t('Отмеченные события сети будут отправляться на этот адрес.','Selected tailnet events will be sent to this address.');
     if(hook&&op==='cloudUpdate'&&(hook.events||[]).some(k=>!data.events.includes(k))){status(t('Есть неизвестные события. Измените подписку в Tailscale.','This subscription includes unknown events. Edit in Tailscale.'),true);return}
     openEditor(labels[op],`<p>${hint}</p><form id="cloud-hook-form">${hook?`<strong>${E(hook.host)} · ID ${E(hook.id)}</strong>`:slots('endpoint','HTTPS','https://example.org/hook','type="url" maxlength="2048"')}
      ${editing?`<div class="admin-cloud-events">${data.events.map((key,i)=>`<label class="check-row"><input type="checkbox" data-event="${i}" ${hook?.events?.includes(key)?'checked':''}><span>${E(key)}</span></label>`).join('')}</div>`:''}
      <label class="check-row"><input id="cloud-ack" type="checkbox" required><span>${t('Подтверждаю действие','I confirm this action')}</span></label>
      <div class="dialog-actions"><button type="submit" class="primary">${labels[op]}</button>${actionButton('admin-cancel',uiText('Отмена'))}</div></form>`);
     const curr=dialog;
     $('#admin-cancel').onclick=()=>curr.close();
     $('#cloud-hook-form').onsubmit=async e=>{
      e.preventDefault();if(!valid()||flight||!curr.open||!$('#cloud-ack').checked)return;
      const fields=hook?{id:hook.id,revision:hook.revision}:{endpoint:$('#admin-endpoint').value.trim()};
      if(editing){
       fields.events=$$('input[data-event]:checked',curr).map(b=>data.events[Number(b.dataset.event)]);
       if(!fields.events.length){$('#admin-editor-error').textContent=t('Выберите событие.','Select an event.');return}
      }
      lockEditor();
      try{
       const result=await send(op,{...fields,expect:op});
       if(!valid()||dialog!==curr)return;
       if(result.signing){
        openEditor(hookLabel,`<p>${t('Сохраните секрет проверки подписи. Повторно он не отображается.','Save the signing secret. It will not be shown again.')}</p><input aria-label="Webhook secret" id="cloud-secret" type="password" readonly autocomplete="off"><div class="dialog-actions">${actionButton('cloud-copy',t('Скопировать','Copy'))}${actionButton('admin-cancel',uiText('Закрыть'))}</div>`);
        const box=$('#cloud-secret');box.value=result.signing;result.signing='';
        $('#cloud-copy').onclick=async()=>{
         try{
          if(!window.isSecureContext||!navigator.clipboard?.writeText)throw Error();
          await navigator.clipboard.writeText(box.value);
          if(box.isConnected)$('#cloud-copy').textContent=t('Скопировано','Copied');
         }catch{if(box.isConnected){box.type='text';box.select();$('#cloud-copy').textContent=t('Скопируйте вручную','Copy manually')}}
        };
        $('#admin-cancel').onclick=()=>curr.close();
       }else curr.close();
       if(op==='cloudTest')status(t('Тест запрошен. Проверьте получение.','Test requested. Check receipt.'));
       else if(kind.value==='cloudHooks')await load();
      }catch(error){if(valid()){curr.close();area.replaceChildren();status(error.message+' '+t('Обновите список перед повтором.','Refresh before retrying.'),true)}}
     };
    }
   }
   change();
  }
  function healthReport(){
   const root=$('#admin-results'),now=Date.parse(snapshot),week=7*86400000;
   const categories=[
    ['offline',t('Недоступные узлы','Unavailable routers')],
    ['expiry',t('Срок ключа','Key expiry')],
    ['shared',t('Общие подсети','Shared subnets')],
    ['unused',t('Без объявления','Unadvertised')]
   ];
   const findings={offline:[],expiry:[],shared:[],unused:[]};
   const names=new Map(categories),byPrefix=new Map(),index=new Map();
   let incomplete=0;
   for(const node of state.devices){
    index.set(node,[node.id,node.name,node.hostname,node.user,...node.ips,...node.tags].join(' ').toLowerCase());
    const date=Date.parse(node.expiry),expired=node.expired||date>0&&date<=now;
    if(expired||date>now&&date-now<=week)findings.expiry.push({nodes:[node],item:
     expired?t('Ключ истёк','Key expired'):t('До 7 дней','Within 7 days'),info:formatDate(node.expiry)});
    if(node.routesUnavailable){incomplete++;continue}
    const ads=new Set(node.advertised);
    const exit=exitRoutes.some(r=>ads.has(r)),subnets=node.advertised.some(r=>!exitRoute(r));
    if((exit||subnets)&&(!node.online||node.authorized===false||expired)){
     const item=[exit?'Exit Node':'',subnets?t('Роутер подсетей','Subnet router'):''].filter(Boolean).join(' · ');
     const info=expired?t('Ключ истёк','Key expired'):node.authorized===false?t('Без допуска','Not authorized'):t('Нет связи с Headscale','Disconnected from Headscale');
     findings.offline.push({nodes:[node],item,info});
    }
    for(const prefix of ads){
     if(exitRoute(prefix))continue;
     const previous=byPrefix.get(prefix);
     if(!previous)byPrefix.set(prefix,node);
     else if(Array.isArray(previous))previous.push(node);
     else byPrefix.set(prefix,[previous,node]);
    }
    const overlap=new Set(node.overlapApprovals||[]);
    node.approved.forEach((prefix,i)=>{
     if(exitRoute(prefix)||ads.has(prefix))return;
     findings.unused.push({nodes:[node],item:prefix,route:true,eligible:!overlap.has(i)&&!!node.revision,info:overlap.has(i)?
      t('Есть пересечение с объявленной сетью. Сверьте обе маски.','Overlaps an advertised network. Compare the prefix lengths.'):
      t('Одобрено, но сейчас не объявляется.','Approved but currently not advertised.')});
    });
    if(!exit&&node.approved.some(exitRoute))findings.unused.push({nodes:[node],item:'Exit Node',route:true,
     info:t('Выход разрешён, но сейчас не объявляется.','Exit approved but currently not advertised.')});
   }
   for(const [item,nodes] of byPrefix)if(Array.isArray(nodes))findings.shared.push({nodes,item,info:t('Несколько объявлений. Возможен резерв.','Multiple advertisements. May be intentional failover.')});
   const hints={
    offline:t('Проверьте связь с сервером и срок ключа. Здесь видны узлы, объявляющие подсети или Exit Node. Передача пакетов не проверяется.','Check control connectivity and key expiry. These nodes advertise subnets or an exit. Packet delivery is not tested.'),
    expiry:t('Подготовьте повторный вход до истечения ключа. Для устройства с истёкшим ключом войдите в сеть заново.','Plan to sign in again before the key expires. Sign in again on devices with expired keys.'),
    shared:t('Одинаковые подсети могут служить для резервирования. Сверьте одобрения на каждом узле. Активный путь по объявлениям определить нельзя.','Identical prefixes may provide failover. Review approvals on each node. Advertisements do not identify the active path.'),
    unused:t('Одобрение может понадобиться после повторного объявления. Снимайте его, только если маршрут больше не нужен. Оба маршрута Exit Node учитываются вместе.','An approval may be needed when a route returns. Revoke it only if the route is no longer needed. Both exit routes count as one.')
   };
   let category=categories.find(([key])=>findings[key].length)?.[0]||'offline',offset=0;
   root.innerHTML=`<div class="admin-health">
    <p class="muted small">${t('Снимок Headscale','Headscale snapshot')} · ${E(formatDate(snapshot))}. ${t('Проверка не изменяет настройки.','Reviewing these results does not change settings.')}</p>
    ${incomplete?`<p class="note warn">${t('Нет данных о маршрутах части узлов. Пропущено','Route data is incomplete. Nodes skipped')} · ${incomplete}</p>`:''}
    <div class="actions" id="admin-health-types">${categories.map(([key,label])=>`<button type="button" data-health-type="${key}">${label} · ${findings[key].length}</button>`).join('')}</div>
    <p id="admin-health-info" class="muted"></p>
    <div class="section-heading admin-tools">
     <input class="search" type="search" id="admin-health-filter" autocomplete="off" placeholder="${t('Устройство, адрес или подсеть','Device, address or subnet')}" aria-label="${t('Поиск в проверках','Search checks')}" maxlength="160">
     <button id="admin-health-policy" type="button" class="text-link" ${stale?'disabled':''}>${t('Посмотреть разрешения ACL и grants','Review ACLs and grants')}</button>
    </div>
    <div id="admin-prune" hidden>
     <div class="actions">
      <select id="admin-prune-node" aria-label="${t('Узел для очистки','Device to clean up')}"></select>
      ${actionButton('admin-prune-all',t('Выбрать найденные','Select matches'))}
      ${actionButton('admin-prune-none',t('Снять выбор','Clear selection'))}
      ${actionButton('admin-prune-review',t('Проверить снятие одобрений','Review revocations'))}
     </div>
     <p class="muted small" role="status" id="admin-prune-count"></p>
    </div>
    <div id="admin-health-rows"></div>
    <div class="actions" id="admin-health-pages">
     ${actionButton('admin-health-prev',t('Назад','Back'))}<span role="status" id="admin-health-summary"></span>${actionButton('admin-health-next',t('Далее','Next'))}
    </div></div>`;
   const buttons=$$('[data-health-type]',root),filter=$('#admin-health-filter'),box=$('#admin-health-rows');
   const prev=$('#admin-health-prev'),next=$('#admin-health-next'),size=24;
   const candidates=[...new Set(findings.unused.filter(row=>row.eligible).map(row=>row.nodes[0]))];
   const picker=$('#admin-prune-node'),remove=new Set(),reviewPrune=$('#admin-prune-review');
   for(const node of candidates)picker.add(new Option(deviceName(node)+' · '+(node.ips?.[0]||node.id),node.id));
   const canPick=row=>!!row.eligible&&row.nodes[0].id===picker.value&&!stale;
   function refreshCount(){
    reviewPrune.disabled=!remove.size;
    $('#admin-prune-none').disabled=!remove.size;
    $('#admin-prune-all').disabled=!rows.some(canPick);
    $('#admin-prune-count').textContent=t('Выбрано для снятия одобрения','Selected for revocation')+' · '+remove.size+' · '+t('Выбор сохраняется при поиске. Пересечения и Exit Node пропущены.','Filtering preserves selections. Overlaps and exit routes are excluded.');
   }
   picker.onchange=()=>{remove.clear();render()};
   $('#admin-prune-all').onclick=()=>{for(const entry of rows)if(canPick(entry))remove.add(entry.item);render()};
   $('#admin-prune-none').onclick=()=>{remove.clear();render()};
   reviewPrune.onclick=()=>{
    if(stale||flight||!connected()||section!=='health'||!remove.size)return;
    const node=candidates.find(n=>n.id===picker.value);
    if(!node)return;
    const approved=node.approved.filter(s=>!remove.has(s));
    review('revokeUnused',{id:node.id,revision:node.revision,previousName:node.name,previous:node.approved,approved},
     t('Снять одобрения?','Revoke approvals?'),
     `<p><b>${E(deviceName(node))}</b> · ${E(node.ips?.[0]||node.id)}</p>
      <p>${t('Будут отозваны','To revoke')} · ${remove.size} &nbsp; ${t('Останется','Remaining')} · ${approved.length}</p>
      <pre class="prune-list">${E([...remove].join('\n'))}</pre>
      <p>${t('При повторном объявлении может потребоваться новое одобрение.','Future advertisements may need fresh approval.')}</p>`,true);
   };
   let rows=[],groupOffsets=new Map();
   function render(){
    const end=Math.min(offset+size,rows.length),links=[];
    function deviceLink(node,entry){
     const label=E(deviceName(node)),i=links.push({node,entry})-1;
     return stale?label:`<button type="button" class="text-link" data-health-action="${i}">${label}</button>`;
    }
    function devices(entry,i){
     const start=groupOffsets.get(entry)||0,count=entry.nodes.length;
     const links=entry.nodes.slice(start,start+6).map(n=>deviceLink(n,entry)).join('<br>');
     if(count<=6)return links;
     const label=start+6<count?t('Далее','Next'):t('В начало','First');
     return links+`<br><button type="button" class="text-link" data-health-group="${i}">${label} · ${start+1}–${Math.min(start+6,count)} / ${count}</button>`;
    }
    const pruning=category==='unused'&&candidates.length>0&&!stale;
    $('#admin-prune').hidden=!pruning;
    if(pruning)refreshCount();
    function itemLabel(entry,i){
     if(!pruning||!canPick(entry))return E(entry.item);
     return `<label><input type="checkbox" data-prune="${i}" ${remove.has(entry.item)?'checked':''}> ${E(entry.item)}</label>`;
    }
    box.innerHTML=rows.length?table([names.get(category),devicesLabel,t('Что проверить','What to check')],
     rows.slice(offset,end).map((entry,i)=>[itemLabel(entry,i),devices(entry,i),E(entry.info)])):
      `<p class="muted">${filter.value.trim()?t('Совпадений нет','No matches'):t('В этой категории нет записей.','No findings in this category.')}</p>`;
    for(const input of $$('[data-prune]',box))input.onchange=()=>{
     const key=rows[offset+Number(input.dataset.prune)].item;
     if(input.checked)remove.add(key);else remove.delete(key);
     refreshCount();
    };
    for(const button of $$('[data-health-group]',box))button.onclick=()=>{
     const i=button.dataset.healthGroup,entry=rows[offset+Number(i)],start=(groupOffsets.get(entry)||0)+6;
     groupOffsets.set(entry,start<entry.nodes.length?start:0);
     render();$('[data-health-group="'+i+'"]',box).focus();
    };
    for(const button of $$('[data-health-action]',box))button.onclick=()=>{
     if(stale||flight||!connected()||section!=='health')return;
     const {node,entry}=links[Number(button.dataset.healthAction)];
     if(!entry.route||!node.revision)return details(node);
     startAction('routes',node);
     const input=$('#admin-route-filter');
     if(input){input.value=entry.item;input.oninput()}
    };
    prev.hidden=next.hidden=rows.length<=size;
    prev.disabled=!offset;next.disabled=end>=rows.length;
    $('#admin-health-summary').textContent=names.get(category)+' · '+(rows.length?`${offset+1}–${end} / ${rows.length}`:'0');
   }
   function choose(key){
    category=key;offset=0;groupOffsets.clear();
    for(const b of buttons)b.setAttribute('aria-pressed',String(b.dataset.healthType===key));
    $('#admin-health-info').textContent=hints[key];
    const search=filter.value.trim().toLowerCase();
    if(!search)rows=findings[key];
    else {
     const hits=new Set([...index].filter(([,label])=>label.includes(search)).map(([n])=>n));
     rows=findings[key].filter(x=>{
      if(x.item.toLowerCase().includes(search))return true;
      const i=x.nodes.findIndex(n=>hits.has(n));
      if(i>=6)groupOffsets.set(x,i-i%6);
      return i>=0;
     });
    }
    render();
   }
   for(const b of buttons)b.onclick=()=>choose(b.dataset.healthType);
   filter.oninput=()=>choose(category);
   prev.onclick=()=>{offset-=size;render();if(prev.disabled)next.focus()};
   next.onclick=()=>{offset+=size;render();if(next.disabled)prev.focus()};
   $('#admin-health-policy').onclick=()=>$('#admin-policy').click();
   choose(category);
  }

  const policyKinds={
   acls:t('Правила ACL','ACL rules'),
   grants:t('Разрешения (grants)','Grants'),
   groups:t('Группы пользователей','User groups'),
   hosts:t('Имена устройств и подсетей','Hosts and subnets'),
   tagOwners:t('Группы устройств по тегам','Device groups by tag'),
   routes:t('Автоодобрение подсетей','Subnet auto-approval'),
   exitNode:t('Автоодобрение Exit Node','Exit node auto-approval')
  };
  const policySections=kind=>['routes','exitNode'].includes(kind)?['autoApprovers',kind]:[kind];
  const policyBusy=()=>!connected()||section!=='policy'||!policy||stale||flight||policy.uncertain;
  const policySize=text=>new TextEncoder().encode(text).length;
  async function readPolicy(saved=false){
   const owner=login;
   status(uiText('Загрузка…'));
   policy=null;$('#admin-results').replaceChildren();
   try{
    const result=await send('getPolicy');
    if(!connected()||login!==owner)return;
    if(!['database','file'].includes(result?.mode)||typeof result.policy!=='string'||!result.revision)
     throw Error(t('Сервер не вернул правила.','The server did not return a policy.'));
    policy={...result,draft:result.policy,kind:result.policy.startsWith(roomHeader)?'grants':'acls',restore:false};
    showPolicy();
    status(saved?t('Изменения применены. Правила загружены заново.','Changes applied. Policy reloaded.'):'');
   }catch(error){
    if(connected()&&login===owner)status((saved?t('Изменения приняты. Повторно загрузите правила. ','Changes accepted. Reload the policy. '):'')+error.message,true);
   }
  }

  // Device rooms are an explicit whole-policy conversion, not extra additive
  // allow rules. The controller stores the model as one HuJSON comment.
  const roomHeader='// TailscaleKeen rooms v1 ';
  const peerHeader='// TailscaleKeen device window v1 ';
  const peerTitle=t('Временный доступ к устройству','Temporary device access');
  const roomTitle=t('Изоляция устройств','Device isolation');
  const roomWarning=t('Заменяются все ACL и сетевые grants. Устройства вне групп, новые узлы, маршруты подсетей и Exit Node останутся без доступа по этим правилам. При передаче IP другому устройству оно получит прежние права. Сохраните независимый вход на сервер.','This replaces every ACL and network grant. Unassigned and new devices, subnet routes and exit nodes will have no access under these rules. A reassigned IP inherits its previous rights. Keep an independent way to reach the server.');
  const roomUnsupported=()=>Error(t('Проверьте правила в редакторе HuJSON. Изоляция поддерживает только сетевые ACL и grants, группы, владельцев тегов, hosts, autoApprovers и tests.','Review the HuJSON source. Device isolation supports network ACLs and grants, groups, tag owners, hosts, autoApprovers and tests only.'));
  const roomInvalid=()=>Error(t('Модель групп не совпадает с правилами. Верните исходный черновик или удалите служебный комментарий для ручного редактирования.','The group model and grants differ. Revert your draft or remove the room comment to edit the policy manually.'));
  function roomBase(doc){
   const keep=Object.create(null);
   for(const [key,value] of Object.entries(doc.root.value)){
    if(['acls','grants'].includes(key)){
     const fields=key==='acls'?['action','src','dst','proto']:['src','dst','ip'];
     if(!Array.isArray(value)||value.some(rule=>!rule||typeof rule!=='object'||
       Object.keys(rule).some(f=>!fields.includes(f))||key==='grants'&&!Array.isArray(rule.ip)))throw roomUnsupported();
    }else if(['groups','hosts','tagOwners','autoApprovers','tests'].includes(key))keep[key]=value;
    else throw roomUnsupported();
   }
   return keep;
  }
  function roomGrants(plan){
   const {groups,peers,allow}=plan;
   if(!Array.isArray(groups)||groups.length<2||groups.length>32||
      !Array.isArray(allow)||allow.length!==groups.length||!Array.isArray(peers)||peers.length>4096)throw roomInvalid();
   const members=groups.map(()=>[]),names=new Set(),ids=new Set(),addresses=new Set();
   for(const name of groups){
    if(typeof name!=='string'||!name.trim()||name.trim()!==name||name.length>48||/\p{Cc}/u.test(name)||names.has(name.toLowerCase()))
     throw Error(t('Укажите разные названия групп до 48 знаков.','Give each group a unique name up to 48 characters.'));
    names.add(name.toLowerCase());
   }
   for(const {id,ips,room} of peers){
    if(typeof id!=='string'||!/^[1-9]\d*$/.test(id)||ids.has(id)||!Array.isArray(ips)||!ips.length||ips.length>2||
      !Number.isInteger(room)||room< -1||room>=groups.length)throw roomInvalid();
    ids.add(id);
    for(const ip of ips){
     if(typeof ip!=='string'||!/^[0-9a-f:.]+$/.test(ip)||addresses.has(ip))throw roomInvalid();
     addresses.add(ip);
     if(room>=0)members[room].push(ip+(ip.includes(':')?'/128':'/32'));
    }
   }
   return members.map((src,i)=>{
    const to=allow[i];
    if(!src.length)throw Error(t('Добавьте устройство в группу «','Add a device to “')+groups[i]+t('».','”.'));
    if(!Array.isArray(to)||to.some((v,j)=>!Number.isInteger(v)||v<0||v>=groups.length||v===i||j&&v<=to[j-1]))throw roomInvalid();
    return {src,dst:src.concat(...to.map(k=>members[k])),ip:['*']};
   });
  }
  function roomPlan(source,doc){
   if(!source.startsWith(roomHeader)){
    if(source.includes(roomHeader))throw roomInvalid();
    return null;
   }
   try{
    const plan=JSON.parse(source.slice(roomHeader.length,source.indexOf('\n')));
    roomBase(doc);
    if('acls' in doc.root.value||JSON.stringify(roomGrants(plan))!==JSON.stringify(doc.root.value.grants))throw roomInvalid();
    return plan;
   }catch{throw roomInvalid()}
  }
  function roomSummary(plan,details=false){
   const counts=plan.groups.map(()=>0);
   let outside=0;
   for(const p of plan.peers){if(p.room<0)outside++;else counts[p.room]++}
   let members='';
   if(details){
    const names=plan.groups.concat(t('Вне групп','Unassigned'));
    const rows=names.map(()=>[]);
    for(const p of plan.peers)rows[p.room<0?plan.groups.length:p.room].push('ID '+p.id+' · '+p.ips.join(', '));
    members=names.map((name,i)=>rows[i].length?`<details class="room-hosts"><summary>${E(name)} · ${rows[i].length}</summary><p>${rows[i].map(E).join('<br>')}</p></details>`:'').join('');
   }
   return `<ul class="room-summary">${plan.groups.map((name,i)=>`<li><strong>${E(name)} · ${counts[i]}</strong> → ${plan.allow[i].length?plan.allow[i].map(j=>E(plan.groups[j])).join(', '):t('Только своя группа','Own group only')}</li>`).join('')}</ul>
     <p class="muted">${t('Без доступа','No access')} · ${outside}</p>${members}`;
  }
  async function editRooms(){
   if(policyBusy())return;
   const p=policy,source=p.draft;
   try{
    const doc=policyTree(source),keep=roomBase(doc),previous=roomPlan(source,doc);
    policyFeedback(uiText('Загрузка…'));
    const list=await send('list');
    if(!connected()||p!==policy||source!==p.draft||policyBusy())return;
    if(!Array.isArray(list?.devices)||list.devices.length<2)
     throw Error(t('Для изоляции нужны минимум два устройства.','At least two devices are required.'));
    const old=new Map((previous?.peers||[]).map(peer=>[peer.id,peer]));
    const groups=previous?.groups||[t('Группа 1','Group 1'),t('Группа 2','Group 2')];
    const allow=previous?.allow||[[],[]];
    let changed=0;
    const peers=list.devices.map(d=>{
     const prior=old.get(d.id),ips=[...d.ips].sort();
     old.delete(d.id);
     const same=prior&&JSON.stringify(prior.ips)===JSON.stringify(ips);
     if(!same&&previous)changed++;
     return {id:d.id,ips,room:same?prior.room:-1};
    });
    policyFeedback('');
    roomEditor(p,source,keep,{groups,peers,allow},list.devices,old.size+changed);
   }catch(e){if(connected()&&policy===p)policyFeedback(e.message,true)}
  }

  function roomEditor(p,source,keep,plan,devices,changed){
   const {groups,peers,allow}=plan;
   let index=0,limit=32;
   const deviceLabels=devices.map((d,i)=>deviceName(d)+' · '+peers[i].ips.join(', '));
   openEditor(roomTitle,`<div class="room-editor">
    <p>${t('Каждое устройство входит в одну группу. Внутри неё открыты все порты. Чтобы разрешить соединения в другую группу, отметьте её ниже. Обратное направление включается отдельно.','Choose one group per device. All ports are open within each group. Select destination groups below to allow outgoing connections. Allow the reverse direction separately.')}</p>
    <p class="note warn">${roomWarning} ${t('Комментарии исходного файла будут удалены.','Original policy comments will be removed.')}</p>
    ${changed?`<p id="rooms-changed" class="note warn">${t('Состав сети изменился. Устройства с новым ID или IP оставлены вне групп. Проверьте участников.','Network membership changed. Devices with new IDs or IPs are unassigned. Review group membership.')}</p>`:''}
    <label>${t('Группа','Group')}<select id="rooms-group"></select></label>
    <div class="actions">${actionButton('rooms-new',t('Добавить группу','Add group'))}${actionButton('rooms-remove',t('Удалить группу','Delete group'),'text-link')}</div>
    <label>${t('Название группы','Group name')}<input id="rooms-name" maxlength="48" autocomplete="off"></label>
    <h3>${t('Устройства','Devices')}</h3>
    <label>${t('Поиск по имени или IP','Find by name or IP')}<input id="rooms-filter" type="search" autocomplete="off"></label>
    <div id="rooms-members"></div>
    <h3>${t('Доступ между группами','Group permissions')}</h3>
    <p class="muted small">${t('Строка указывает, кто может подключаться, столбец — куда. Галочка разрешает одно направление. Внутри группы доступ открыт.','Rows are sources and columns are destinations. Each check allows one direction. Access within a group is always open.')}</p>
    <div id="rooms-to" tabindex="0" role="region" aria-label="${t('Доступ между группами','Group permissions')}"></div>
    <h3>${t('Направления доступа','Access summary')}</h3>
    <div id="rooms-review" aria-live="polite"></div>
    <div class="dialog-actions">${actionButton('rooms-build',t('Создать черновик','Create draft'),'primary')}${actionButton('admin-cancel',uiText('Отмена'))}</div>
   </div>`);
   const selector=$('#rooms-group'),name=$('#rooms-name'),filter=$('#rooms-filter'),members=$('#rooms-members'),targets=$('#rooms-to');
   const error=$('#admin-editor-error');
   function review(){
    error.textContent='';
    $('#rooms-review').innerHTML=roomSummary(plan);
   }
   function matrix(){
    targets.innerHTML=`<table class="rooms-matrix"><thead><tr><th>${t('Откуда ↓ Куда →','From ↓ To →')}</th>${groups.map(g=>`<th scope="col">${E(g)}</th>`).join('')}</tr></thead>
      <tbody>${groups.map((from,i)=>`<tr class="${i===index?'current':''}"><th scope="row">${E(from)}</th>${groups.map((to,j)=>
       `<td><label class="check-row"><input type="checkbox" data-room-origin="${i}" data-room-target="${j}" ${i===index&&i!==j?`data-room-to="${j}"`:''}
        aria-label="${E(from+' → '+to)}" ${i===j?'checked disabled':allow[i].includes(j)?'checked':''}></label></td>`).join('')}</tr>`).join('')}</tbody></table>`;
   }
   function paint(){
    const query=filter.value.trim().toLowerCase();
    let count=0;
    members.innerHTML=deviceLabels.map((label,i)=>{
     const {room}=peers[i];
     if(!label.toLowerCase().includes(query)||++count>limit)return '';
     return `<label class="check-row"><input type="checkbox" data-room-member="${i}" ${room===index?'checked':''}><span>${E(label)}
      <small>${room<0?t('Вне групп','Unassigned'):room===index?t('В этой группе','In this group'):t('Переместить из группы «','Move from “')+E(groups[room])+t('»','”')}</small></span></label>`;
    }).join('')+(count>limit?actionButton('rooms-more',t('Показать ещё','Show more'),'text-link'):count?'':`<p>${t('Ничего не найдено','No matches')}</p>`);
    const more=$('#rooms-more');
    if(more)more.onclick=()=>{limit+=32;paint()};
   }
   function show(){
    selector.replaceChildren(...groups.map((label,i)=>new Option(label,String(i),false,i===index)));
    selector.value=String(index);
    name.value=groups[index];
    $('#rooms-new').disabled=groups.length>=32;
    $('#rooms-remove').disabled=groups.length<=2;
    matrix();
    filter.value='';limit=32;paint();members.scrollTop=0;review();
   }
   selector.onchange=()=>{index=Number(selector.value);show()};
   name.oninput=()=>{groups[index]=name.value;selector.options[index].textContent=name.value;matrix();review()};
   $('#rooms-new').onclick=()=>{
    let num=groups.length+1;
    while(groups.includes(t('Группа ','Group ')+num))num++;
    index=groups.length;groups.push(t('Группа ','Group ')+num);allow.push([]);show();name.select();
   };
   $('#rooms-remove').onclick=()=>{
    if(groups.length<=2||!window.confirm(t('Удалить группу и оставить её устройства без доступа?','Delete this group and leave its devices without access?')))return;
    groups.splice(index,1);allow.splice(index,1);
    const remap=k=>k===index?-1:k>index?k-1:k;
    for(const peer of peers)peer.room=remap(peer.room);
    for(let i=0;i<allow.length;i++)allow[i]=allow[i].map(remap).filter(k=>k>=0);
    index=Math.min(index,groups.length-1);show();
   };
   filter.oninput=()=>{limit=32;paint();members.scrollTop=0};
   members.onchange=({target})=>{
    const peer=peers[target.dataset.roomMember];
    if(!peer)return;
    peer.room=target.checked?index:-1;
    target.nextElementSibling.querySelector('small').textContent=target.checked?t('В этой группе','In this group'):t('Вне групп','Unassigned');
    review();
   };
   targets.onchange=({target})=>{
    const from=Number(target.dataset.roomOrigin),to=Number(target.dataset.roomTarget);
    if(!allow[from]||!Number.isInteger(to)||from===to||to<0||to>=groups.length)return;
    allow[from]=allow[from].filter(id=>id!==to);
    if(target.checked)allow[from].push(to);
    allow[from].sort((a,b)=>a-b);
    review();
   };
   $('#admin-cancel').onclick=()=>dialog.close();
   $('#rooms-build').onclick=()=>{
    if(policyBusy()||p!==policy||source!==p.draft)return;
    try{
     const body={...keep,grants:roomGrants(plan)};
     const text=roomHeader+JSON.stringify(plan)+'\n'+JSON.stringify(body,null,2);
     if(policySize(text)>256*1024)throw Error(t('Превышен размер 256 КиБ.','Size exceeds 256 KiB.'));
     p.kind='grants';$('#policy-kind').value=p.kind;
     setDraft(text);dialog.close();
     policyFeedback(t('Черновик готов. Нажмите «Проверить правила» и сравните изменения.','Draft ready. Choose Check policy and review the differences.'));
    }catch(e){error.textContent=e.message;error.scrollIntoView({block:'nearest'})}
   };
   show();
  }

  // Match explicit network selectors only. This is a local explanation of two
  // snapshots, never an authorization decision, connectivity probe or write.
  const accessList=a=>Array.isArray(a)&&a.length>0&&a.every(s=>typeof s==='string'&&s.length>0);
  const postureAssertions=value=>Array.isArray(value)?value:value?.assertions;
  function accessNetwork(input){
   if(typeof input!=='string'||input.length>64)return;
   const [address,prefix,...extra]=input.split('/');
   if(extra.length||prefix!==undefined&&!/^(0|[1-9]\d{0,2})$/.test(prefix))return;
   const v6=address.includes(':'),size=v6?128:32,bits=prefix===undefined?size:Number(prefix);
   if(bits>size)return;
   let hex;
   if(v6){
    const sides=address.split('::');
    if(sides.length>2)return;
    const [left,right=[]]=sides.map(s=>s?s.split(':'):[]);
    const pad=8-left.length-right.length;
    if(sides.length===1?pad!==0:pad<1)return;
    const parts=left.concat(Array(pad).fill('0'),right);
    if(!parts.every(x=>/^[a-f\d]{1,4}$/i.test(x)))return;
    hex=parts.map(x=>x.padStart(4,'0')).join('');
   }else{
    const parts=address.split('.');
    if(parts.length!==4||!parts.every(x=>/^(0|[1-9]\d{0,2})$/.test(x)&&Number(x)<=255))return;
    hex=parts.map(x=>Number(x).toString(16).padStart(2,'0')).join('');
   }
   const number=BigInt('0x'+hex),shift=BigInt(size-bits);
   if((number>>shift)<<shift!==number)return;
   return {size,bits,number,contains:ip=>ip.size===size&&ip.number>>shift===number>>shift};
  }
  function accessPorts(service,proto,port){
   if(typeof service!=='string')return null;
   if(service==='icmp:*')return false;
   const parsed=/^(?:(tcp|udp|sctp|6|17|132):)?(\*|[\d,-]+)$/.exec(service);
   if(!parsed)return null;
   if(parsed[1]&&parsed[1]!==proto&&({6:'tcp',17:'udp',132:'sctp'})[parsed[1]]!==proto)return false;
   if(parsed[2]==='*')return !parsed[1]&&proto==='sctp'?null:true;
   let hit=false;
   for(const segment of parsed[2].split(',')){
    if(!/^\d{1,5}(-\d{1,5})?$/.test(segment))return null;
    const [lo,hi=lo]=segment.split('-').map(Number);
    if(lo<1||hi<lo||hi>65535)return null;
    if(lo<=port&&port<=hi)hit=true;
   }
   return !parsed[1]&&proto==='sctp'&&hit?null:hit;
  }
  const accessLogin=name=>name&&!name.includes('@')?name+'@':name;
  const accessUnverified=d=>d.expired||d.authorized!==true||Boolean(d.expiry&&Date.parse(d.expiry)<=Date.now());
  function accessModel(root){
   const rules=[],warnings=new Set(),dupes=new Map(),plain=new Map();
   const knownTags=new Set(state.devices.flatMap(d=>d.tags));
   const knownUsers=new Set([...state.users.flatMap(u=>[u.name,u.email]),...state.devices.map(d=>d.user)].filter(Boolean).map(accessLogin));
   const activeLists=obj=>new Set(Object.keys(obj||{}).filter(key=>accessList(obj[key])));
   const groups=activeLists(root.groups),postures=new Set(Object.keys(root.postures||{}).filter(key=>accessList(postureAssertions(root.postures[key]))));
   const disabledIPs=new Set(state.devices.filter(accessUnverified).flatMap(d=>d.ips).map(ip=>accessNetwork(ip)?.number));
   const knownIPs=new Set(state.devices.flatMap(d=>d.ips).map(ip=>accessNetwork(ip)?.number));
   const pools=['100.64.0.0/10','fd7a:115c:a1e0::/48'].map(accessNetwork);
   const defaultCheck=Object.hasOwn(root,'defaultSrcPosture');
   const miscase=Object.keys(root).some(key=>['acls','grants','defaultsrcposture','groups','hosts'].includes(key.toLowerCase())&&
    !['acls','grants','defaultSrcPosture','groups','hosts'].includes(key));
   let globalUnknown=miscase||!('acls' in root||'grants' in root),openRule;
   const flag=(id,text)=>{if(warnings.size<64)warnings.add(id+' · '+text)};
   const checkSelector=(id,s)=>{
    if(s.includes('@')&&!s.includes(':')&&knownUsers.size&&!knownUsers.has(s))flag(id,t('В снимке нет пользователя ','User missing from snapshot ')+s);
    if(s.startsWith('group:')&&!groups.has(s))flag(id,t('Нет участников или группы ','Empty or missing group ')+s);
    if(s.startsWith('tag:')&&!knownTags.has(s))flag(id,t('В снимке нет устройств с тегом ','No device in the snapshot has ')+s);
    const net=accessNetwork(root.hosts?.[s]??s);
    if(net&&net.size===net.bits&&disabledIPs.has(net.number))flag(id,t('Устройство не подтверждено или срок истёк ','Unverified or expired device ')+s);
    if(net&&net.size===net.bits&&pools.some(pool=>pool.contains(net))&&!knownIPs.has(net.number)){
     flag(id,t('Адрес отсутствует в снимке ','Address missing from snapshot ')+s);
    }
   };
   const checkPosture=(id,keys)=>{
    if(!accessList(keys))return;
    for(const key of keys)if(!postures.has(key))flag(id,t('Не найдена проверка ','Missing posture ')+key);
   };
   checkPosture('defaultSrcPosture',root.defaultSrcPosture);
   for(const name of groups)for(const member of root.groups[name])checkSelector(name,member);
   for(const [key,definition] of Object.entries(root.postures||{})){
    const checks=postureAssertions(definition);
    if(!accessList(checks))continue;
    const systems=checks.filter(x=>/^node:os\s*==\s*'[^']+'$/.test(x)).map(x=>x.split("'")[1]);
    if(new Set(systems).size>1)flag(key,t('Взаимоисключающие требования к ОС','Conflicting operating system requirements'));
   }
   for(const kind of ['acls','grants']){
    if(!(kind in root))continue;
    const acl=kind==='acls',list=root[kind];
    if(!Array.isArray(list)){globalUnknown=true;continue}
    for(const [i,r] of list.entries()){
     const id=(acl?'ACL':'grants')+' №'+(i+1);
     if(!accessList(r?.src)||!accessList(r?.dst)||acl&&r.action!=='accept'){
      globalUnknown=true;flag(id,acl&&r?.action==='deny'?t('Запрет не отменяет разрешения. Допустимо только accept.','A deny cannot override an allow rule. Only accept is valid.'):t('Проверьте действие, источник и назначение','Review action, source and destination'));continue;
     }
     const fields=acl?['action','proto','src','dst','srcPosture']:['src','dst','ip','via','srcPosture','app'];
     const unsupported=Object.keys(r).some(k=>!fields.includes(k));
     const conditional=unsupported||'via' in r||'srcPosture' in r||defaultCheck;
     const conditions=[unsupported&&'?',('via' in r)&&'via',('srcPosture' in r||defaultCheck)&&'Device Posture'].filter(Boolean).join(', ');
     const dst=acl?r.dst.map(s=>s.slice(0,s.lastIndexOf(':'))):r.dst;
     const prefix=r.proto===undefined?'':typeof r.proto==='string'&&r.proto.length<=12?r.proto+':':'?';
     const services=acl?r.dst.map(s=>prefix+s.slice(s.lastIndexOf(':')+1)):r.ip;
     if(acl&&r.dst.some(x=>x.lastIndexOf(':')<1)||!accessList(services)){
      if(!acl&&'app' in r&&!('ip' in r)&&!unsupported)continue;
      globalUnknown=true;flag(id,t('Не удалось разобрать порты','Cannot interpret ports'));continue;
     }
     for(const s of [...r.src,...dst,...(accessList(r.via)?r.via:[])])checkSelector(id,s);
     checkPosture(id,r.srcPosture);
     const signature=JSON.stringify([[...r.src].sort(),acl?[...r.dst].sort():[...dst].sort(),acl?r.proto:[...services].sort(),acl]);
     const exact=JSON.stringify([signature,r.via,r.srcPosture]);
     if(!unsupported&&!('app' in r)){
      if(dupes.has(exact))flag(id,t('Повтор правила ','Duplicates ')+dupes.get(exact));
      else dupes.set(exact,id);
      if(!conditional){
       plain.set(signature,id);
       if(r.src.includes('*')&&(acl?!r.proto&&r.dst.includes('*:*'):dst.includes('*')&&services.includes('*')))openRule=id;
      }
     }
     for(const service of services){
      const item=/^(?:(tcp|udp|sctp):)?[\d,-]+$/.exec(service);
      if(item&&accessPorts(service,item[1]||'tcp',443)===null){
       flag(id,t('Проверьте диапазон портов ','Check port range ')+service);
      }
     }
     rules.push({id,acl,src:r.src,dst,services,conditional,conditions,signature,unsupported});
    }
   }
   for(const rule of rules){
    const other=plain.get(rule.signature)||openRule;
    if(!rule.unsupported&&rule.conditional&&other)flag(rule.id,t('Условие не ограничит другой доступ по ','Condition does not restrict access already granted by ')+other);
    else if(!rule.unsupported&&openRule&&rule.id!==openRule)flag(rule.id,t('Сетевой доступ уже покрывает ','Network access also covered by ')+openRule);
   }
   if(globalUnknown)flag('ACL / grants',t('Часть правил или поведение по умолчанию требует проверки на сервере','Some rules or defaults require server review'));
   return {root,rules,globalUnknown,warnings:[...warnings]};
  }
  function accessWarnings(model){
   const list=model.warnings;
   if(!list.length)return '';
   return `<details class="note warn" open><summary>${t('Проверьте черновик','Review draft')} · ${list.length}${list.length>=64?'+':''}</summary>
    <ul class="admin-diff">${list.map(text=>`<li>${E(text.slice(0,320))}</li>`).join('')}</ul></details>`;
  }
  function accessQuery(model,proto,port){
   const {rules,root,globalUnknown}=model;
   // Each ACL destination carries its own port expression. Grants instead
   // share their ip services across the entire destination list.
   const prepared=rules.map(r=>{
    const ports=r.services.map(s=>accessPorts(s,proto,port));
    return {...r,ports:r.acl?ports:[ports.includes(true)?true:ports.includes(null)?null:false]};
   });
   const nets=new Map(),owners=new Map(state.users.map(u=>[u.id,u.name]));
   function selector(value,node,ip,groups,member=false){
    if(value==='*')return true;
    if(value.startsWith('tag:'))return node.tags.includes(value);
    if(value==='autogroup:tagged')return !!node.tags.length;
    if(value.startsWith('group:')){
     if(member)return null;
     if(!groups.has(value)){
      const members=root.groups?.[value];
      groups.set(value,accessList(members)?any(members,node,ip,groups,true):null);
     }
     return groups.get(value);
    }
    if(value.includes('@')&&!value.includes(':')){
     if(node.tags.length)return false;
     const owner=login.provider==='tailscale'?node.user:owners.get(node.userId)||node.user;
     if(!owner)return null;
     return accessLogin(owner)===value;
    }
    if(!nets.has(value))nets.set(value,accessNetwork(root.hosts?.[value]??value));
    const net=nets.get(value);
    return net?net.contains(ip):null;
   }
   function any(values,node,ip,groups,member=false,ports){
    let result=false;
    for(const [i,value] of values.entries()){
     const service=ports?ports[i]:true;
     if(service===false)continue;
     const match=selector(value,node,ip,groups,member);
     if(match===false)continue;
     if(match===true&&service===true)return true;
     result=null;
    }
    return result;
   }
   return (src,dst)=>{
    const from=accessNetwork(src.ip),to=accessNetwork(dst.ip);
    if(!from||!to||accessUnverified(src.device)||accessUnverified(dst.device)){
     return {match:null,reason:t('Проверьте адрес и одобрение устройства','Check address and device approval')};
    }
    let unknown=globalUnknown;
    const hits=[],uncertain=[],sourceGroups=new Map(),targetGroups=new Map();
    for(const r of prepared){
     if(!r.acl&&r.ports[0]===false)continue;
     const a=any(r.src,src.device,from,sourceGroups);
     if(a===false)continue;
     const b=any(r.dst,dst.device,to,targetGroups,false,r.acl?r.ports:undefined);
     if(b===false)continue;
     if(a&&b&&!r.conditional&&(r.acl||r.ports[0]))hits.push(r.id);
     else{unknown=true;uncertain.push(r.id+(r.conditions?' · '+r.conditions:''))}
    }
    const match=hits.length?true:unknown?null:false;
    const refs=hits.length?hits:uncertain;
    return {match,reason:refs.slice(0,4).join(', ')+(refs.length>4?'…':'')};
   };
  }
  function accessPanel(p){
   const el=$('#policy-access-body');
   if(!el||p!==policy||!$('#policy-access').open)return;
   if(p.uncertain||stale){
    el.textContent=t('Обновите данные сервера.','Refresh server data.');return;
   }
   let before,after;
   try{
    if(policySize(p.draft)>256*1024||policySize(p.policy)>256*1024)throw Error();
    before=accessModel(policyTree(p.policy).root.value);
    after=p.policy===p.draft?before:accessModel(policyTree(p.draft).root.value);
   }catch{
    el.textContent=t('Проверьте размер и синтаксис правил. Предпросмотр недоступен.','Check policy size and syntax. Preview unavailable.');return;
   }
   const pairs=state.devices.flatMap(device=>device.ips.map(ip=>({device,ip})));
   const config=p.preview||{address:'0',direction:'out',proto:'tcp',port:'443',filter:''};
   const names=pairs.map(({device,ip})=>deviceName(device)+' · '+ip);
   el.innerHTML=`<p>${t('Сравнение правил ACL и grants по адресам устройств. Совпадение не гарантирует соединение. Условия via, Device Posture, неизвестные селекторы и неявные права проверяйте на сервере.','Compare ACLs and grants for device addresses. A match does not guarantee connectivity. Verify via, Device Posture, unknown selectors and implicit access on the server.')}</p>
    <p class="muted small">${t('Снимок сети','Network snapshot')} · ${E(formatDate(snapshot))}</p>
    <div id="access-warnings">${accessWarnings(after)}</div>
    ${!pairs.length?`<p>${t('Нет устройств с адресами','No devices with addresses')}</p>`:`<form id="access-form" autocomplete="off">
    <label>${t('Устройство и адрес','Device and address')}<select id="access-device">${names.map((name,i)=>`<option value="${i}">${E(name)}</option>`).join('')}</select></label>
    <label>${t('Направление','Direction')}<select id="access-direction">
     <option value="out">${t('Куда может подключаться','Outgoing connections')}</option>
     <option value="in">${t('Кто может подключиться','Incoming connections')}</option></select></label>
    <label>${t('Протокол','Protocol')}<select id="access-proto"><option value="tcp">TCP</option><option value="udp">UDP</option><option value="sctp">SCTP</option></select></label>
    <label>${t('Порт назначения','Destination port')}<input type="number" id="access-port" required min="1" max="65535" step="1" inputmode="numeric"></label>
    <label>${t('Имя или адрес второго узла','Other device name or address')}<input type="search" id="access-filter" maxlength="128"></label>
    <button class="primary" type="submit">${t('Сравнить','Compare')}</button></form>
    <div id="access-results" aria-live="polite"></div>`}`;
   if(!pairs.length)return;
   const form=$('#access-form'),results=$('#access-results');
   const address=$('#access-device'),proto=$('#access-proto'),port=$('#access-port'),direction=$('#access-direction'),filter=$('#access-filter');
   address.value=config.address;direction.value=config.direction;proto.value=config.proto;port.value=config.port;filter.value=config.filter;
   decorateFields(el);
   const describe=({match,reason})=>`<strong>${match===true?t('Совпадение','Match'):match===false?t('Нет совпадения','No match'):t('Неизвестно','Unknown')}</strong>${reason?' <small>'+E(reason)+'</small>':''}`;
   function compare(offset=0){
    results.replaceChildren();
    if(!form.checkValidity()||stale||policy!==p||p.uncertain)return;
    const pivot=pairs[Number(address.value)],incoming=direction.value==='in';
    p.preview={address:address.value,direction:direction.value,proto:proto.value,port:port.value,filter:filter.value};
    const term=filter.value.trim().toLowerCase();
    const others=pairs.filter(({device,ip},i)=>device.id!==pivot.device.id&&ip.includes(':')===pivot.ip.includes(':')&&names[i].toLowerCase().includes(term));
    if(!others.length){
     results.textContent=t('Нет других устройств с подходящим адресом этой версии IP.','No other device has a matching address of this IP version.');return;
    }
    const current=accessQuery(before,proto.value,Number(port.value));
    const draft=before===after?current:accessQuery(after,proto.value,Number(port.value));
    const end=Math.min(offset+24,others.length);
    const drafts=[];
    let added=0,removed=0,unknown=0;
    const rows=others.slice(offset,end).map(other=>{
     const src=incoming?other:pivot,dst=incoming?pivot:other;
     const a=current(src,dst),b=draft===current?a:draft(src,dst);
     if(a.match===null||b.match===null)unknown++;
     else if(a.match!==b.match){if(b.match)added++;else removed++}
     const change=a.match===null||b.match===null?t('Нужна проверка','Check required'):
      a.match===b.match?t('Без изменений','Unchanged'):b.match?t('+ Новое совпадение','+ New match'):t('− Совпадение исчезнет','− Match removed');
     let detail=a.match!==b.match?`<strong>${change}</strong>`:change;
     if(b.match===false&&!p.draft.startsWith(roomHeader)&&!p.policy.startsWith(peerHeader)){
      const index=drafts.push({src:[src.ip],dst:[dst.ip],ip:[proto.value+':'+Number(port.value)]})-1;
      detail+=`<div><button type="button" class="text-link" data-access-grant="${index}">${t('Создать правило','Draft a grant')}</button></div>`;
     }
     return [E(deviceName(other.device))+`<small>${E(other.ip)}</small>`,describe(a),describe(b),detail];
    });
    results.innerHTML=`<p class="muted small">${t('На этой странице','This page')} · ${t('Новые','New')} +${added} · ${t('Исчезнут','Removed')} −${removed} · ${t('Нужна проверка','Check required')} ${unknown}</p>`+
     table([incoming?t('Откуда','Source'):t('Куда','Destination'),t('На сервере','Server'),t('В черновике','Draft'),t('Изменение','Change')],rows)+
     (others.length>24?`<div class="actions">${actionButton('access-prev',t('Назад','Back'))}<span>${offset+1}–${end} / ${others.length}</span>${actionButton('access-next',t('Далее','Next'))}</div>`:'');
    for(const button of $$('[data-access-grant]',results)){
     button.onclick=()=>{
      if(policyBusy()||p!==policy||p.draft.startsWith(roomHeader)||p.policy.startsWith(peerHeader))return;
      const picker=$('#policy-kind');
      picker.value='grants';picker.dispatchEvent(new Event('change',{bubbles:true}));
      if(p.doc&&!$('#policy-add').disabled)editPolicy(undefined,drafts[Number(button.dataset.accessGrant)]);
     };
    }
    if(others.length>24){
     $('#access-prev').disabled=!offset;$('#access-next').disabled=end===others.length;
     $('#access-prev').onclick=()=>compare(offset-24);$('#access-next').onclick=()=>compare(end);
    }
   }
   form.oninput=form.onchange=()=>results.replaceChildren();
   form.onsubmit=e=>{e.preventDefault();compare()};
   compare();
  }

  function showPolicy(){
   const p=policy,el=$('#admin-results'),file=p.mode==='file';
   el.innerHTML=`<section class="admin-policy">
    <div class="section-heading">
     <label>${t('Раздел правил','Rule section')}<select id="policy-kind">${Object.entries(policyKinds).map(([k,name])=>`<option value="${k}">${name}</option>`).join('')}</select></label>
     <button id="policy-add" type="button">${t('Добавить','Add')}</button>
     ${login.provider==='headscale'?actionButton('policy-rooms',roomTitle):''}
     ${login.provider==='headscale'&&!file&&owner.role==='owner'?actionButton('peer-window',peerTitle):''}
    </div>
    ${p.policy.startsWith(peerHeader)?`<p class="note warn">${t('Действует временное разрешение. Закройте его в «Обслуживании Headscale» до редактирования правил.','A temporary rule is active. Close it in Headscale maintenance before editing the policy.')}</p>`:''}
    ${file?`<p class="note warn">${t('Headscale читает правила из файла. Для сохранения через API администратору сервера нужно перенести правила в базу данных. Здесь можно проверить и скачать черновик.','Headscale reads the policy from a file. To save via API, the server administrator must move the policy to the database. You can check and download a draft here.')}</p>`:''}
    ${!file&&!p.policy.trim()?`<p class="note warn">${t('На сервере пока нет правил для резервной копии. Первую политику задайте на сервере.','There is no policy to back up yet. Set the first policy on the server.')}</p>`:''}
    <p id="policy-warning" class="note warn" hidden></p>
    <div id="policy-room-summary" hidden></div>
    <details id="policy-access"><summary>${t('Кто к кому может подключиться','Who can connect to whom')}</summary><div id="policy-access-body"></div></details>
    <p id="policy-hint" class="muted"></p><div id="policy-search-box" hidden><label>${t('Поиск по правилам','Find a rule')}<input type="search" autocomplete="off" id="policy-search"></label></div><div id="policy-list"></div>
    <details id="policy-code"><summary>${t('Редактор HuJSON','HuJSON editor')}</summary>
     <textarea id="policy-source" aria-label="HuJSON" dir="ltr" spellcheck="false" autocapitalize="off" autocomplete="off"></textarea>
    </details>
    <div class="actions">
     ${actionButton('policy-check',t('Проверить правила','Check policy'),'primary')}
     ${actionButton('policy-download',t('Скачать файл','Download file'))}
     ${login.provider==='tailscale'&&owner.role==='owner'?actionButton('policy-posture','Device Posture'):''}
     ${login.provider==='tailscale'&&owner.role==='owner'?actionButton('policy-recorder',t('Запись SSH','SSH recording')):''}
     ${!file&&p.canRestore?actionButton('policy-restore',t('Вернуть из копии','Restore backup')):''}
     ${actionButton('policy-revert',t('Сбросить черновик','Discard draft'),'text-link')}
    </div>
    <p class="muted small" id="policy-summary"></p>
    <div id="policy-feedback" role="status"></div>
   </section>`;
   const kind=$('#policy-kind'),source=$('#policy-source');
   kind.value=p.kind;
   decorateFields(el);source.value=p.draft;
   kind.onchange=()=>{p.kind=kind.value;policyRows()};
   $('#policy-access').ontoggle=()=>accessPanel(p);
   $('#policy-add').onclick=()=>editPolicy();
   if($('#policy-rooms'))$('#policy-rooms').onclick=()=>void editRooms();
   if($('#peer-window'))$('#peer-window').onclick=()=>schedulePeer(p);
   source.oninput=()=>{
    $('#policy-access').open=false;$('#policy-access-body').replaceChildren();
    p.draft=source.value;p.restore=false;
    // Discard the previous model before any more builder actions.
    p.doc=null;$('#policy-add').disabled=true;$('#policy-warning').hidden=true;
    $('#policy-room-summary').hidden=true;
    $('#policy-list').textContent=t('Сверните редактор, чтобы обновить список.','Close the editor to refresh the list.');
    policySummary();
   };
   $('#policy-code').addEventListener('toggle',()=>{if(!$('#policy-code',el)?.open&&policy===p)policyRows()});
   $('#policy-check').onclick=()=>void checkPolicy();
   if($('#policy-recorder'))$('#policy-recorder').onclick=()=>deploymentPanel.prepare(source.value);
   if($('#policy-posture'))$('#policy-posture').onclick=()=>editPosture(p);
   $('#policy-download').onclick=()=>{
    const url=URL.createObjectURL(new Blob([p.draft],{type:'text/plain;charset=utf-8'}));
    const link=document.createElement('a');
    link.href=url;link.download=login.provider+(p.draft===p.policy?'':'-draft')+'.hujson';link.click();
    setTimeout(()=>URL.revokeObjectURL(url),2000);
   };
   $('#policy-revert').onclick=()=>{
    if(!policyBusy()&&window.confirm(t('Сбросить черновик правил доступа?','Discard your access rule draft?')))setDraft(p.policy);
   };
   if($('#policy-restore'))$('#policy-restore').onclick=()=>void loadBackup();
   policyRows();policySummary();
  }
  function policySummary(){
   const p=policy,changed=p.draft!==p.policy,big=policySize(p.draft)>256*1024;
   accessPanel(p);
   $('#policy-revert').disabled=!changed||p.uncertain;
   if($('#policy-rooms'))$('#policy-rooms').disabled=p.uncertain||big||p.policy.startsWith(peerHeader);
   if($('#peer-window'))$('#peer-window').disabled=p.uncertain||big||changed||!p.policy.trim()||p.policy.startsWith(peerHeader);
   $('#policy-check').disabled=p.uncertain||big||!p.draft.trim();
   $('#policy-summary').textContent=[
    p.restore?t('Черновик из копии','Backup draft'):changed?t('Черновик не применён','Unapplied draft'):t('Правила сервера','Server policy'),
    p.updated&&formatDate(p.updated),p.canRestore&&p.backupAt&&t('Копия от ','Backup from ')+formatDate(p.backupAt)
   ].filter(Boolean).join(' · ');
   policyFeedback(big?t('Размер правил превышает 256 КиБ.','Policy size exceeds 256 KiB.'):p.uncertain?t('Обновите данные сервера перед повторной проверкой.','Refresh server data before checking again.'):'',big||p.uncertain);
  }
  function policyFeedback(message,bad=false){
   const row=$('#policy-feedback');
   row.textContent=message;row.classList.toggle('error',bad);
  }
  // Work on exact source ranges. Do not normalize other rules, append a new
  // grant, replace an existing srcPosture or override the network default.
  function editPosture(p){
   if(policyBusy()||p!==policy||owner.role!=='owner'||login.provider!=='tailscale')return;
   const source=p.draft;
   let doc;
   try{if(policySize(source)>256*1024)throw Error();doc=policyTree(source)}
   catch{return policyFeedback(t('Проверьте исходный HuJSON.','Check the HuJSON source.'),true)}
   const root=doc.root.value,checks=root.postures??{},grants=root.grants??[];
   const unsupported=t('Сложные условия и комментарии редактируйте в HuJSON.','Edit advanced assertions and comments in HuJSON.');
   if(Array.isArray(checks)||typeof checks!=='object'||!Array.isArray(grants))return policyFeedback(unsupported,true);
   const names=Object.keys(checks);
   const systems=['android','ios','linux','macos','windows','freebsd','openbsd','illumos','js'];
   const has=(v,k)=>Object.keys(v).some(name=>name.toLowerCase()===k.toLowerCase());
   const canAttach=g=>!has(root,'defaultSrcPosture')&&g&&Array.isArray(g.src)&&g.src.length&&Array.isArray(g.dst)&&g.dst.length&&!has(g,'srcPosture');
   const options=grants.map((g,i)=>canAttach(g)?`<option value="${i}">${i+1} · ${E(g.src.join(', ').slice(0,68))} → ${E(g.dst.join(', ').slice(0,68))}</option>`:'').join('');
   openEditor('Device Posture',`<form id="posture-form" autocomplete="off">
    <p>${t('Все условия должны выполняться одновременно. Изменение проверки затронет все правила, которые на неё ссылаются.','Every assertion must pass. Editing a posture affects every rule that uses it.')}</p>
    <label>${t('Проверка','Posture')}<select id="posture-select"><option value="">${t('Новая проверка','New posture')}</option>${names.map((key,i)=>`<option value="${i}">${E(key)}</option>`).join('')}</select></label>
    <label>${t('Имя после posture:','Name after posture:')}<input id="posture-name" required maxlength="64" pattern="[a-zA-Z][a-zA-Z0-9_\\-]{0,63}" placeholder="work"></label>
    <label>${t('Система','OS')}<select id="posture-os"><option value="">${t('Любая','Any')}</option>${systems.map(os=>`<option value="${os}">${os}</option>`).join('')}</select></label>
    <details id="posture-alternatives"><summary>${t('Другие разрешённые системы','Other allowed systems')}</summary>
     <small>${t('Подойдёт любая из отмеченных систем. Версия и канал проверяются для каждой.','Any selected OS can match. Version and channel apply to all.')}</small>
     ${systems.map(s=>`<label class="check-row"><input data-posture-os type="checkbox" value="${s}"><span>${s}</span></label>`).join('')}</details>
    <label>${t('Минимальная версия Tailscale','Minimum Tailscale version')}<input id="posture-version" maxlength="17" placeholder="1.98.0" dir="ltr"></label>
    <label class="check-row"><input id="posture-stable" type="checkbox"><span>${t('Только стабильный канал обновлений','Require stable release channel')}</span></label>
    <details id="posture-security"><summary>${t('Версия ОС и защита клиента','OS version and client security')}</summary>
     <label>${t('Точная версия ОС','Exact OS version')}<input id="posture-os-version" maxlength="23" placeholder="13.4.0" dir="ltr"></label>
     <label class="check-row"><input id="posture-autoupdate" type="checkbox"><span>${t('Требовать встроенное автообновление Tailscale','Require built-in Tailscale auto-updates')}</span></label>
     <small>${t('Обновления через App Store и Google Play этому условию не соответствуют.','Updates through the App Store and Google Play do not meet this condition.')}</small>
     <label class="check-row"><input id="posture-encrypted" type="checkbox"><span>${t('Требовать шифрование данных клиента на диске','Require encrypted Tailscale state at rest')}</span></label>
    </details>
    <details id="posture-advanced"><summary>${t('Дополнительные условия','Additional conditions')}</summary>
     <p class="muted small">${t('Все строки обязательны. Для IN и NOT IN разделяйте значения запятыми. Страна и внешний адрес зависят от тарифа. Устройства вне этой сети и за маршрутизаторами подсетей могут не проходить проверку атрибутов.','Every row must match. For IN and NOT IN separate values with commas. Geolocation depends on the plan. External and subnet-routed clients may not be subject to posture checks.')}</p>
     <div id="posture-extras"></div>${actionButton('posture-plus',t('Добавить условие','Add condition'))}
    </details>
    <label class="check-row"><input id="posture-alert" type="checkbox"><span>${t('Предупреждать в Tailscale, если устройство не прошло проверку','Show a Tailscale warning when the check fails')}</span></label>
    <label class="check-row"><input id="posture-badge" type="checkbox"><span>${t('Показывать отметку в консоли Tailscale','Show a badge in the Tailscale console')}</span></label>
    <label id="posture-notice" hidden>${t('Сообщение пользователю (необязательно)','Message to the user (optional)')}<input id="posture-message" maxlength="256"></label>
    <label>${t('Добавить условие к разрешению','Require posture on grant')}<select id="posture-grant"><option value="">${t('Только определение','Definition only')}</option>${options}</select></label>
    <small>${t('Доступны только grants без проверки и без общей defaultSrcPosture. Диагностика устройства доступна в разделе управления Tailscale.','Only grants without a check or a defaultSrcPosture are available. See Tailscale management for device diagnostics.')}</small>
    <output id="posture-preview" dir="ltr" aria-live="polite"></output>
    <div class="dialog-actions"><button type="submit" class="primary" id="posture-save">${t('В черновик','Update draft')}</button>${actionButton('posture-remove',uiText('Удалить'),'danger')}${actionButton('admin-cancel',uiText('Отмена'))}</div></form>`);
   const form=$('#posture-form'),pick=$('#posture-select'),name=$('#posture-name'),os=$('#posture-os'),version=$('#posture-version'),stable=$('#posture-stable'),grant=$('#posture-grant');
   const error=$('#admin-editor-error'),remove=$('#posture-remove'),preview=$('#posture-preview');
   const selected=()=>pick.value===''?'':names[Number(pick.value)];
   const ver=/^\d{1,5}\.\d{1,5}(?:\.\d{1,5})?$/;
   const osVersion=$('#posture-os-version'),updates=$('#posture-autoupdate'),encrypted=$('#posture-encrypted');
   const osVer=/^\d{1,5}(?:\.\d{1,5}){0,3}$/;
   const extras=$('#posture-extras'),plus=$('#posture-plus');
   const extraKinds=[
    ['ip:country',t('Страна','Country'),'US, GB'],
    ['ip:publicAddress',t('Внешний IP или сеть','Public IP or subnet'),'192.0.2.0/24, 2001:db8::/32'],
    ['node:osVersion',t('Версия ОС','OS version'),'14.4'],
    ['node:tsVersion',t('Версия Tailscale','Tailscale version'),'1.98.0'],
    ['text',t('Свой атрибут · текст','Custom · text'),'office'],
    ['number',t('Свой атрибут · число','Custom · number'),'80'],
    ['bool',t('Свой атрибут · да/нет','Custom · boolean'),'true']
   ];
   const operators=kind=>[
    ...(['ip:country','ip:publicAddress','text'].includes(kind)?['IN','NOT IN']:[]),
    '==','!=',...(['number','node:osVersion','node:tsVersion'].includes(kind)?['>=','>','<=','<']:[]),
    ...(!kind.startsWith('ip:')?['IS SET','NOT SET']:[])
   ];
   const address=value=>{
    const [ip,bits,extra]=value.split('/'),v6=ip.includes(':');
    if(extra!==undefined||bits!==undefined&&(!/^(0|[1-9]\d{0,2})$/.test(bits)||Number(bits)>(v6?128:32)))return false;
    if(v6){
     if(!/^[a-fA-F0-9:]+$/.test(ip))return false;
     try{new URL('http://['+ip+']/');return true}catch{return false}
    }
    const parts=ip.split('.');
    return parts.length===4&&parts.every(n=>/^(0|[1-9]\d{0,2})$/.test(n)&&Number(n)<=255);
   };
   function formatExtra(kind,key,op,value){
    const builtin=kind.includes(':'),attr=builtin?kind:'custom:'+key;
    if(!operators(kind).includes(op)||!builtin&&!/^[a-zA-Z][a-zA-Z0-9_-]{0,62}$/.test(key))return '';
    if(op.endsWith('SET'))return attr+' '+op;
    const multi=op.endsWith('IN'),list=value.split(',').map(s=>s.trim());
    if(!value||value.length>1024||list.length>(multi?64:1)||list.some(v=>!v)||new Set(list).size!==list.length)return '';
    const ok=list.every(v=>{
     switch(kind){
      case 'ip:country':return /^[A-Z]{2}$/.test(v);
      case 'ip:publicAddress':return address(v);
      case 'node:osVersion':return osVer.test(v);
      case 'node:tsVersion':return ver.test(v);
      case 'bool':return /^(true|false)$/.test(v);
      case 'number':return /^-?(?:0|[1-9]\d{0,11})(?:\.\d{1,6})?$/.test(v);
      case 'text':return /^[a-zA-Z0-9_@.+ -]{1,100}$/.test(v);
      default:return false;
     }
    });
    if(!ok)return '';
    const encoded=list.map(v=>['number','bool'].includes(kind)?v:"'"+v+"'");
    return attr+' '+op+' '+(multi?'['+encoded.join(', ')+']':encoded[0]);
   }
   function extraLine(row){
    const field=key=>$('[data-'+key+']',row).value;
    return formatExtra(field('attr'),field('key'),field('op'),field('val'));
   }
   function addExtra(expr=''){
    if(extras.children.length>=24)return false;
    let [kind,key,op,value]=['ip:country','','IN',''];
    if(expr){
     const m=expr.match(/^([a-z]+:[A-Za-z0-9_-]+) (NOT IN|IN|IS SET|NOT SET|==|!=|>=|<=|>|<)(?: (.+))?$/);
     if(!m)return false;
     kind=m[1];op=m[2];value=m[3]||'';
     if(kind.startsWith('custom:')){
      key=kind.slice(7);
      kind=/^(true|false)$/.test(value)?'bool':/^-?\d/.test(value)?'number':'text';
     }
     if(!extraKinds.some(([k])=>k===kind))return false;
     if(op.endsWith('IN'))value=value.slice(1,-1);
     value=value.replaceAll("'","");
     // Preserve arbitrary or differently quoted expressions in source mode.
     if(formatExtra(kind,key,op,value)!==expr)return false;
    }
    const row=document.createElement('div');row.className='admin-care';
    row.innerHTML=`<label>${t('Атрибут','Attribute')}<select data-attr>${extraKinds.map(([v,label])=>`<option value="${v}">${label}</option>`).join('')}</select></label>
     <label data-key-field>custom:<input data-key maxlength="63" placeholder="managed"></label>
     <label>${t('Условие','Operator')}<select data-op></select></label>
     <label data-val-field>${t('Значение','Value')}<input data-val maxlength="1024" dir="ltr"></label>
     <button type="button" class="text-link">${t('Убрать условие','Remove condition')}</button>`;
    const attr=$('[data-attr]',row),operator=$('[data-op]',row),input=$('[data-val]',row);
    const toggle=()=>{
     $('[data-val-field]',row).hidden=input.disabled=operator.value.endsWith('SET');
     input.required=!input.disabled;
    };
    const sync=()=>{
     $('[data-key-field]',row).hidden=attr.value.includes(':');
     input.placeholder=extraKinds.find(([v])=>v===attr.value)[2];
     operator.innerHTML=operators(attr.value).map(v=>`<option>${E(v)}</option>`).join('');
     toggle();
    };
    attr.value=kind;sync();operator.value=op;toggle();
    $('[data-key]',row).value=key;input.value=value;
    attr.onchange=()=>{input.value='';sync()};
    operator.onchange=toggle;
    $('button',row).onclick=()=>{row.remove();refresh()};
    extras.append(row);decorateFields(row);return true;
   }
   plus.onclick=()=>{if(!plus.disabled&&addExtra())refresh()};
   let encryptedCheck;
   const additional=$$('[data-posture-os]',form),alert=$('#posture-alert'),badge=$('#posture-badge'),message=$('#posture-message');
   const assertions=()=>{
    const allowed=[...new Set([os.value,...additional.filter(f=>f.checked).map(f=>f.value)].filter(Boolean))];
    const system=allowed.length>1?`node:os IN ['${allowed.join("', '")}']`:allowed.length?`node:os == '${allowed[0]}'`:'';
    return [system,version.value&&`node:tsVersion >= '${version.value}'`,stable.checked&&"node:tsReleaseTrack == 'stable'",
     osVersion.value&&`node:osVersion == '${osVersion.value}'`,updates.checked&&'node:tsAutoUpdate == true',
     encrypted.checked&&encryptedCheck].filter(Boolean).concat([...extras.children].map(extraLine));
   };
   const definition=()=>{
    const rows=assertions();
    if(alert.checked||badge.checked)return {assertions:rows,onFailure:{showAlerts:[badge.checked&&'badge-in-console',alert.checked&&'warn-in-client'].filter(Boolean),...(message.value?{endUserMessage:message.value}:{})}};
    return Array.isArray(checks[selected()])?rows:{assertions:rows};
   };
   const refresh=()=>{
    const blocked=$('#posture-save').disabled;
    for(const field of additional){
     if(field.value===os.value)field.checked=false;
     field.disabled=blocked||!os.value||field.value===os.value;
     if(!os.value)field.checked=false;
    }
    $('#posture-alternatives').hidden=!os.value;
    $('#posture-notice').hidden=!alert.checked&&!badge.checked;
    message.disabled=blocked||!alert.checked&&!badge.checked;
    extras.inert=blocked;
    plus.disabled=blocked||extras.children.length>=24;
    preview.textContent=blocked?'':assertions().includes('')?t('Заполните все дополнительные условия.','Complete every additional condition.'):JSON.stringify(definition(),null,2);
   };
   const referenced=(obj,key)=>typeof obj==='string'?obj.toLowerCase()===key.toLowerCase():!!obj&&typeof obj==='object'&&Object.values(obj).some(v=>referenced(v,key));
   const change=()=>{
    const k=selected();
    extras.replaceChildren();
    name.readOnly=!!k;name.value=k.slice(8);os.value='';version.value='';stable.checked=false;grant.value='';
    badge.checked=alert.checked=false;message.value='';for(const field of additional)field.checked=false;
    osVersion.value='';updates.checked=false;encrypted.checked=false;encryptedCheck="node:tsStateEncrypted == 'true'";
    let valid=true;
    if(k){
     const item=checks[k],rows=postureAssertions(item);
     valid=accessList(rows)&&/^posture:[a-zA-Z][a-zA-Z0-9_-]{0,63}$/.test(k);
     if(valid&&!Array.isArray(item)){
      valid=Object.keys(item).every(f=>['assertions','onFailure'].includes(f));
      if(valid&&Object.hasOwn(item,'onFailure')){
       const failure=item.onFailure,text=failure?.endUserMessage;
       valid=Array.isArray(failure?.showAlerts)&&failure.showAlerts.length>0&&new Set(failure.showAlerts).size===failure.showAlerts.length&&failure.showAlerts.every(a=>['warn-in-client','badge-in-console'].includes(a))&&
        Object.keys(failure).every(f=>['showAlerts','endUserMessage'].includes(f))&&
        (text===undefined||typeof text==='string'&&text.length<=256&&!/[\r\n]/.test(text));
       if(valid){alert.checked=failure.showAlerts.includes('warn-in-client');badge.checked=failure.showAlerts.includes('badge-in-console');message.value=text||''}
      }
     }
     if(valid)for(const assertion of rows){
      const m=typeof assertion==='string'&&assertion.match(/^node:(os ==|osVersion ==|tsVersion >=|tsReleaseTrack ==) '([a-z0-9.]+)'$/);
      const multi=assertion.match(/^node:os IN \[\s*('[a-z]+'(?:,\s*'[a-z]+')*)\s*\]$/);
      if(multi&&!os.value){
       const values=multi[1].match(/[a-z]+/g);
       if(values.some(v=>!systems.includes(v))||new Set(values).size!==values.length){valid=false;break}
       os.value=values[0];for(const field of additional)field.checked=values.slice(1).includes(field.value);
      }else if(m&&m[1]==='os =='&&systems.includes(m[2])&&!os.value)os.value=m[2];
      else if(m&&m[1]==='tsVersion >='&&ver.test(m[2])&&!version.value)version.value=m[2];
      else if(m&&m[1]==='tsReleaseTrack =='&&m[2]==='stable'&&!stable.checked)stable.checked=true;
      else if(m&&m[1]==='osVersion =='&&osVer.test(m[2])&&!osVersion.value)osVersion.value=m[2];
      else if(assertion==='node:tsAutoUpdate == true'&&!updates.checked)updates.checked=true;
      else if([encryptedCheck,'node:tsStateEncrypted == true'].includes(assertion)&&!encrypted.checked){encrypted.checked=true;encryptedCheck=assertion}
      else if(!addExtra(assertion)){valid=false;break}
     }
    }
    $('#posture-advanced').open=extras.children.length>0;
    error.textContent=valid?'':unsupported;
    for(const input of [os,version,stable,osVersion,updates,encrypted,alert,badge,grant,$('#posture-save')])input.disabled=!valid;
    $('#posture-alternatives').open=additional.some(f=>f.checked);
    $('#posture-security').open=Boolean(osVersion.value||updates.checked||encrypted.checked);
    remove.hidden=!k||!valid||referenced(root,k);
    refresh();
   };
   pick.onchange=change;change();form.oninput=refresh;form.onchange=refresh;
   $('#admin-cancel').onclick=()=>dialog.close();
   function patch(deleting){
    if(policyBusy()||policy!==p||source!==p.draft||$('#posture-save').disabled)return;
    const k=selected()||'posture:'+name.value;
    if(!selected()&&(deleting||has(checks,k))){error.textContent=t('Это имя уже занято.','This name is in use.');return}
    if(deleting&&(!selected()||referenced(root,k)))return;
    if(!deleting&&assertions().includes('')){error.textContent=t('Проверьте значения и типы дополнительных условий.','Verify the values and types of additional conditions.');$('#posture-advanced').open=true;return}
    if(!deleting&&osVersion.value&&!osVer.test(osVersion.value)){error.textContent=t('Введите версию ОС в числовом формате, например 13.4.0.','Enter a numeric OS version, such as 13.4.0.');return}
    if(!deleting&&(!assertions().length||version.value&&!ver.test(version.value))){error.textContent=t('Задайте хотя бы одно условие. Пример версии — 1.98.0.','Set at least one assertion. Use a version such as 1.98.0.');return}
    try{
     let text=policyPatch(doc,['postures',k],definition(),deleting);
     if(!deleting&&grant.value!==''){
      const index=Number(grant.value);
      if(!canAttach(grants[index]))throw Error(unsupported);
      text=policyPatch(policyTree(text),['grants',index,'srcPosture'],[k]);
     }
     if(policySize(text)>256*1024)throw Error(t('Превышен размер 256 КиБ.','Size exceeds 256 KiB.'));
     policyTree(text);setDraft(text);dialog.close();$('#policy-code').open=true;
    }catch(err){error.textContent=err.message}
   }
   form.onsubmit=e=>{e.preventDefault();patch(false)};
   remove.onclick=()=>patch(true);
  }

  function setDraft(text,restore=false){
   policy.draft=text;policy.restore=restore;
   $('#policy-source').value=text;policyRows();policySummary();
  }
  async function loadBackup(){
   if(policyBusy()||policy.mode!=='database'||!policy.canRestore)return;
   const p=policy;
   if(p.draft!==p.policy&&!window.confirm(t('Заменить черновик резервной копией?','Replace the draft with the backup?')))return;
   policyFeedback(uiText('Загрузка…'));
   const source=$('#policy-source');
   source.readOnly=true;
   try{
    const result=await send('getPolicyBackup',{revision:p.revision});
    if(!connected()||p!==policy)return;
    if(typeof result?.policy!=='string'||!result.policy.trim())throw Error(t('Копия недоступна.','Backup unavailable.'));
    setDraft(result.policy,true);
    policyFeedback(t('Копия загружена в черновик. Для восстановления проверьте правила.','Backup loaded into the draft. Check the policy to restore.'));
   }catch(error){if(connected()&&p===policy)policyFeedback(error.message,true)}
   finally{source.readOnly=false}
  }
  async function checkPolicy(){
   if(policyBusy())return;
   const p=policy,draft=p.draft;
   if(!draft.trim()||policySize(draft)>256*1024)return;
   policyFeedback(t('Проверка правил…','Checking the policy…'));
   try{
    if(draft.includes(roomHeader))roomPlan(draft,policyTree(draft));
    const result=await send('checkPolicy',{revision:p.revision,policy:draft});
    if(!connected()||p!==policy||draft!==p.draft)return;
    if(result?.valid!==true){
     const issues=Array.isArray(result?.issues)?result.issues:[];
     policyFeedback([t('Исправьте ошибки в правилах.','Fix the policy errors.'),...issues.map(i=>
      (i.line>0?t('Строка ','Line ')+i.line+(i.column>0?' · '+i.column:'')+' — ':'')+i.message)].join('\n'),true);
     return;
    }
    policyRows();
    if(p.mode==='file'||p.policy===draft||!p.policy.trim()){
     policyFeedback(p.policy===draft?t('Правила прошли проверку. Изменений нет.','Policy validated. No changes.'):
      t('Проверка пройдена. Скачайте файл для установки на сервер.','Policy validated. Download the file for installation on the server.'));
     return;
    }
    if(!result.ticket)throw Error(t('Сервер не подтвердил готовность к сохранению.','The server did not authorize saving.'));
    policyFeedback(t('Проверка пройдена. Изменения ещё не применены.','Policy validated. Changes have not been applied.'));
    confirmPolicy(p,draft,result.ticket);
   }catch(error){if(connected()&&p===policy)policyFeedback(error.message,true)}
  }
  function confirmPolicy(p,draft,ticket){
   const curr=dialog;
   const rooms=draft.includes(roomHeader)?roomPlan(draft,policyTree(draft)):null;
   openEditor(p.restore?t('Восстановить правила из копии?','Restore policy from backup?'):t('Применить правила доступа?','Apply access rules?'),
    `<div class="policy-review"><p>${E(login.server)}</p>
     <p class="note warn">${t('Изменения затронут всю сеть. Можно потерять связь с роутером или открыть доступ другим устройствам. Проверьте правила и запасной способ входа.','These changes affect the entire network. You may lose access to the router or grant access to other devices. Check the rules and your backup access method.')}</p>
     ${$('#policy-warning').hidden?'':'<p class="note warn">'+E($('#policy-warning').textContent)+'</p>'}
     ${p.doc?accessWarnings(accessModel(p.doc.root.value)):''}
     ${policyDiff(p.policy,draft)}
     ${rooms?`<p class="note warn">${roomWarning}</p>${roomSummary(rooms,true)}
      <label class="check-row"><input id="policy-room-ack" type="checkbox"><span>${t('Подтверждаю замену правил. Понимаю риск потери доступа к узлам и подсетям, а также передачи прав при повторном назначении IP.','I accept replacing the rules, losing access to devices and subnets, and the risk of transferring permissions if an IP is reassigned.')}</span></label>`:''}
     <label class="check-row"><input id="policy-ack" type="checkbox"><span>${t('Я проверил изменения для всей сети','I reviewed the changes for the whole network')}</span></label>
     <div class="dialog-actions">${actionButton('policy-apply',p.restore?t('Восстановить','Restore'):uiText('Применить'),'primary')}${actionButton('admin-cancel',uiText('Отмена'))}</div></div>`);
   for(const mark of $$('.policy-diff mark',dialog)){
    const pre=mark.parentNode;pre.scrollTop=mark.getBoundingClientRect().top-pre.getBoundingClientRect().top-50;
   }
   const ack=$('#policy-ack'),apply=$('#policy-apply');
   apply.disabled=true;
   const roomAck=$('#policy-room-ack');
   ack.onchange=()=>apply.disabled=!ack.checked||!!roomAck&&!roomAck.checked;
   if(roomAck)roomAck.onchange=ack.onchange;
   $('#admin-cancel').onclick=()=>curr.close();
   apply.onclick=async()=>{
    if(policyBusy()||!ack.checked||roomAck&&!roomAck.checked||p!==policy||p.draft!==draft||!curr.open||p.mode!=='database'||!p.policy.trim())return;
    lockEditor();
    try{
     const result=await send('applyPolicy',{policy:draft,revision:p.revision,ticket});
     if(!connected()||policy!==p||dialog!==curr)return;
     if(result?.ok!==true)throw Error(t('Результат сохранения неизвестен.','Save result unknown.'));
     curr.close();await readPolicy(true);
    }catch(error){
     if(!connected()||policy!==p||dialog!==curr)return;
     curr.close();p.uncertain=true;
     policySummary();policyRows();
     if($('#policy-restore'))$('#policy-restore').disabled=true;
     $('#policy-source').readOnly=true;
     status(error.message+' '+t('Скачайте черновик и обновите правила перед повтором.','Download your draft and refresh the policy before retrying.'),true);
    }
   };
  }

  // The builder only touches simple entries it can fully represent. Advanced
  // selectors, grants and comments remain editable in the same source draft.
  const policyHelp={
   acls:t('Укажите, кто и к каким адресам может подключаться. Правила разрешения суммируются.','Choose who can connect to which destinations. Allow rules are additive.'),
   grants:t('Сетевые разрешения суммируются. Проверьте совпадения перед применением.','Network grants are additive. Review matches before applying.'),
   groups:t('Группы объединяют пользователей. Ссылайтесь на группу в правилах доступа и автоодобрения.','Group users together and reference them in access and auto-approval rules.'),
   hosts:t('Задайте короткое имя для IP-адреса или подсети и используйте его в правилах доступа.','Name an IP address or subnet for use in access rules.'),
   tagOwners:t('Владельцы тега могут назначать его устройствам. Здесь тег не назначается. Устройства с одним тегом можно выбрать вместе в правиле доступа.','Tag owners can assign a tag. This setting does not assign the tag to devices. Use the tag to select devices together in a rule.'),
   routes:t('Подсеть и входящие в неё сети будут одобряться при объявлении указанными узлами. Доступ к ним задаётся отдельно.','Matching routes and narrower subnets are approved when advertised by the specified nodes. Configure access separately.'),
   exitNode:t('Узлы этих пользователей, групп и тегов смогут предлагать выход в интернет без ручного одобрения.','Nodes belonging to these users, groups and tags can offer an internet exit without manual approval.')
  };
  function policyRows(){
   const p=policy,kind=p.kind,box=$('#policy-list'),add=$('#policy-add'),warn=$('#policy-warning');
   const rules=kind==='acls'||kind==='grants',exit=kind==='exitNode';
   add.disabled=true;warn.hidden=true;box.replaceChildren();p.doc=null;
   const search=$('#policy-search');
   $('#policy-search-box').hidden=true;search.value='';search.oninput=null;
   const roomBox=$('#policy-room-summary');
   roomBox.hidden=true;
   $('#policy-hint').textContent=policyHelp[kind];
   try{
    if(policySize(p.draft)>256*1024)throw Error();
    p.doc=policyTree(p.draft);
    const all=p.doc.root.value;
    const managed=p.draft.startsWith(roomHeader);
    if(managed){
     try{
      const current=roomPlan(p.draft,p.doc);
      roomBox.innerHTML=`<details><summary>${roomTitle}</summary>${roomSummary(current,true)}<p class="note warn">${roomWarning}</p></details>`;
      const roster=new Map(state.devices.map(d=>[d.id,[...d.ips].sort().join(',')]));
      const changed=current.peers.filter(d=>roster.get(d.id)!==d.ips.join(','));
      for(const d of current.peers)roster.delete(d.id);
      if(changed.length||roster.size){
       const ids=[...changed.map(d=>d.id),...roster.keys()];
       roomBox.insertAdjacentHTML('afterbegin',`<p class="note warn" id="room-drift">${t('Изменились адреса или состав групп. Проверьте распределение перед сохранением.','Addresses or group membership changed. Review device assignments before saving.')} ID ${ids.map(E).join(', ')}</p>`);
      }else if(owner.role==='owner'&&p.mode==='database'&&p.draft===p.policy){
       roomBox.insertAdjacentHTML('beforeend',actionButton('room-window',t('Временный доступ','Temporary access')));
       $('#room-window').onclick=()=>scheduleRoom(current,p.revision);
      }
      roomBox.hidden=false;
     }catch{
      warn.hidden=false;warn.textContent=roomInvalid().message;
     }
    }
    if([all.acls,all.grants].some(r=>r!=null&&!Array.isArray(r)))throw Error();
    const matches=[];
    for(const [kind,list] of [['ACL',all.acls],['grants',all.grants]]){
     (list||[]).forEach((rule,i)=>{
      if(Array.isArray(rule?.src)&&rule.src.includes('*')&&Array.isArray(rule.dst)&&
       (kind==='ACL'?rule.dst.includes('*:*'):rule.dst.includes('*')&&Array.isArray(rule.ip)&&rule.ip.includes('*'))){
       matches.push(kind+' №'+(i+1));
      }
     });
    }
    if(!('acls' in all||'grants' in all)){
     warn.hidden=false;
     warn.textContent=t('Секции acls и grants отсутствуют. Проверьте поведение сервера по умолчанию. Первое ограниченное правило может отключить остальных участников.','Both acls and grants are absent. Review server defaults. A first restrictive rule may disconnect other members.');
    }else if(matches.length){
     warn.hidden=false;
     warn.textContent=t('Есть широкое разрешение. Проверьте его условия. Добавление более узкого правила не отменит его.','A broad rule exists. Review its conditions. Adding a narrower rule will not revoke it.')+' '+matches.slice(0,8).join(', ')+(matches.length>8?'…':'');
    }else if(!all.acls?.length&&!all.grants?.length){
     warn.hidden=false;
     warn.textContent=t('Списки разрешений пусты. Это может полностью закрыть связь в сети.','The allow lists are empty. This can block all traffic inside the network.');
    }
    const section=policySections(kind).reduce((v,k)=>v?.[k],all);
    if(section!==undefined&&(!section||typeof section!=='object'||Array.isArray(section)!==(rules||exit)))throw Error();
    const initial=exit?(section?.length?[[null,section]]:[]):Object.entries(section||{});
    let rows=initial;
    add.disabled=p.uncertain||managed&&rules||exit&&rows.length>0;
    if(managed&&rules)$('#policy-hint').textContent=t('Чтобы изменить состав групп и разрешённые направления, откройте «Изоляция устройств».','Open Device isolation to change membership and allowed connections.');
    if(!rows.length){box.textContent=t('Нет записей','No entries');return}
    const summary=v=>(Array.isArray(v)?v.join(', '):String(v??'')).slice(0,200);
    const columns=rules?[t('Откуда','Source'),t('Куда','Destination'),t('Протокол','Protocol')]:
     [t('Имя или сеть','Name or network'),t('Значение','Value')];
    columns.push(t('Действия','Actions'));
    let offset=0;
    const renderRows=()=>{
     if(!rows.length){box.textContent=t('Совпадений нет','No matches');return}
     const end=Math.min(offset+32,rows.length);
     box.innerHTML=table(columns,rows.slice(offset,end).map(([k,v],index)=>{
      const values=rules?[
       summary(v.src)==='*'?t('Все источники','All sources'):summary(v.src),
       summary(v.dst)==='*:*'?t('Все адреса и порты','All addresses and ports'):summary(v.dst),
       summary(v.ip||v.proto||t('По умолчанию','Default'))+(v.via?' · via '+summary(v.via):'')+(v.srcPosture?' · '+summary(v.srcPosture):'')
      ]:[exit?'Exit Node':k,summary(v)];
      const controls=`<div class="actions"><button type="button" class="text-link" data-policy-edit="${index}">${t('Изменить','Edit')}</button>
       ${rules&&policyRule(v,kind==='acls')?`<button type="button" class="text-link" data-policy-copy="${index}">${t('Дублировать','Duplicate')}</button>`:''}
       <button type="button" class="text-link" data-policy-remove="${index}">${t('Удалить','Delete')}</button></div>`;
      return [...values.map(E),p.uncertain||managed&&rules?'':controls];
     }))+(rows.length>32?`<div class="actions"><button type="button" id="policy-prev" ${offset?'':'disabled'}>${t('Назад','Back')}</button>
      <span>${offset+1}–${end} / ${rows.length}</span><button type="button" id="policy-next" ${end===rows.length?'disabled':''}>${t('Далее','Next')}</button></div>`:'');
     for(const btn of $$('[data-policy-edit],[data-policy-remove]',box)){
      const remove='policyRemove' in btn.dataset;
      const [k,value]=rows[offset+Number(btn.dataset.policyEdit??btn.dataset.policyRemove)];
      btn.onclick=()=>editPolicy(rules?Number(k):k,value,remove);
     }
     for(const button of $$('[data-policy-copy]',box)){
      const value=rows[offset+Number(button.dataset.policyCopy)][1];
      button.onclick=()=>editPolicy(undefined,value);
     }
     if($('#policy-next',box)){
      $('#policy-next').onclick=()=>{offset+=32;renderRows()};
      $('#policy-prev').onclick=()=>{offset-=32;renderRows()};
     }
    };
    if(initial.length>1){
     $('#policy-search-box').hidden=false;
     search.oninput=()=>{
      const term=search.value.trim().toLowerCase();
      rows=term?initial.filter(row=>JSON.stringify(row).toLowerCase().includes(term)):initial;
      offset=0;renderRows();
     };
    }
    renderRows();
   }catch{
    p.doc=null;add.disabled=true;
    box.textContent=t('Откройте редактор HuJSON или проверьте правила на сервере.','Open the HuJSON editor or check the policy on the server.');
   }
  }

  function policyOptions(all,type){
   const users=state.users.filter(u=>u.name).map(u=>[u.name.includes('@')?u.name:u.name+'@',userName(u)]);
   const named=names=>names.map(n=>[n,n]);
   if(type==='users')return users;
   const devices=state.devices.flatMap(d=>d.ips.map(ip=>[ip,deviceName(d)+' · '+ip]));
   if(type==='host')return devices;
   const owners=users.concat(named(Object.keys(all.groups||{})));
   if(type==='owners')return owners;
   const tags=new Set([...Object.keys(all.tagOwners||{}),...state.devices.flatMap(n=>n.tags)]);
   if(type==='via')return named([...tags]);
   const selectors=owners.concat(named([...tags]));
   return type==='approvers'?selectors:selectors.concat(named(Object.keys(all.hosts||{})),devices);
  }
  const policyInput=(key,label,placeholder,value='',fixed=false)=>`<label>${label}<input id="policy-${key}" required spellcheck="false" autocomplete="off"
   autocapitalize="off" maxlength="255" placeholder="${E(placeholder)}" value="${E(value)}" ${fixed?'readonly':''}></label>`;
  function policySelectors(name,label,type,placeholder,values,all){
   const options=policyOptions(all,type);
   const field=type==='host'?policyInput(name,label,placeholder,values[0]):`<label>${label}<textarea id="policy-${name}" ${type==='via'?'':'required'} spellcheck="false" dir="ltr"
    autocomplete="off" autocapitalize="off" placeholder="${E(placeholder)}">${E(values.join('\n'))}</textarea></label>`;
   return `<div class="policy-selectors">${field}${options.length?`<label>${t('Выбрать из сети','Choose from network')}
    <select data-policy-picker="${name}"><option value="">${t('Выберите запись','Select an entry')}</option>
    ${options.slice(0,512).map(([value,text])=>`<option value="${E(value)}">${E(text)}</option>`).join('')}</select></label>`:''}</div>`;
  }
  function policyRule(v,acl){
   if(!v)return {src:[],dst:[],proto:'tcp',ports:''};
   const fields=acl?['action','proto','src','dst']:['src','dst','ip','via','srcPosture'];
   const list=a=>Array.isArray(a)&&a.length&&a.every(x=>typeof x==='string'&&!/[\s,]/.test(x));
   if(!Object.keys(v).every(k=>fields.includes(k))||!list(v.src)||!Array.isArray(v.dst)||!v.dst.length)return;
   if(acl){
    if(v.action!=='accept'||v.dst.some(s=>typeof s!=='string'||!s.includes(':')))return;
    const ports=v.dst[0].slice(v.dst[0].lastIndexOf(':')+1);
    const dst=v.dst.map(s=>s.slice(0,s.lastIndexOf(':')));
    if(!list(dst)||!v.dst.every(s=>s.endsWith(':'+ports))||!['tcp','udp',undefined].includes(v.proto))return;
    return {src:v.src,dst,proto:v.proto||'',ports};
   }
   if(!list(v.dst)||!Array.isArray(v.ip)||!v.ip.length||v.ip.length>16)return;
   if('srcPosture' in v&&(login.provider!=='tailscale'||!list(v.srcPosture)||v.srcPosture.some(key=>!/^posture:[a-zA-Z][a-zA-Z0-9_-]*$/.test(key))))return;
   if('via' in v&&(!list(v.via)||v.via.some(x=>!/^tag:[a-zA-Z][a-zA-Z0-9-]*$/.test(x))))return;
   const ports=[];
   for(const selector of v.ip){
    const match=typeof selector==='string'&&/^(?:(tcp|udp|sctp):)?([*\d,-]+)$/.exec(selector);
    if(selector==='icmp:*'){ports.push({proto:'icmp',ports:'*'});continue}
    if(!match)return;
    ports.push({proto:match[1]||'',ports:match[2]});
   }
   return {src:v.src,dst:v.dst,via:v.via,srcPosture:v.srcPosture,...ports[0],extra:ports.slice(1)};
  }
  function protocolRow(proto,ports,id){
   const suffix=id?'-'+id:'';
   return `<section data-policy-service="${id}">
    <div class="policy-pair"><label>${t('Протокол','Protocol')}<select id="policy-proto${suffix}">
     ${(policy.kind==='grants'?['tcp','udp','sctp','icmp','']:['tcp','udp','']).map(v=>`<option value="${v}" ${v===proto?'selected':''}>${v.toUpperCase()||t('По умолчанию','Default')}</option>`).join('')}</select></label>
     ${policyInput('ports'+suffix,t('Порты или *','Ports or *'),'80,443,8000-8010',ports)}</div>
     <div class="policy-presets">${[['SSH','tcp','22'],['HTTPS','tcp','443'],['DNS','udp','53'],['RDP','tcp','3389']].map(([label,p,n])=>`<button type="button" class="text-link" data-preset-proto="${p}" data-preset-port="${n}">${label} · ${p.toUpperCase()} ${n}</button>`).join('')}
     ${id?`<button type="button" data-remove-service class="text-link">${uiText('Удалить')}</button>`:''}</div></section>`;
  }
  function bindProtocols(){
   const list=$('#policy-services'),add=$('#policy-service-add');
   function bindService(row){
    const select=$('select',row),ports=$('input[id^=policy-ports]',row);
    let previous=select.value==='icmp'?'':ports.value;
    const update=()=>{
     if(select.value==='icmp'){
      if(!ports.readOnly)previous=ports.value;
      ports.value='*';ports.readOnly=true;
     }else if(ports.readOnly){ports.readOnly=false;ports.value=previous}
    };
    select.addEventListener('change',update);update();
   }
   for(const row of $$('[data-policy-service]',list))bindService(row);
   let next=$$('[data-policy-service]',list).length;
   if(add){
    add.disabled=next>=16;
    add.onclick=()=>{
     if($$('[data-policy-service]',list).length>=16)return;
     list.insertAdjacentHTML('beforeend',protocolRow('tcp','',next++));
     const last=list.lastElementChild;decorateFields(last);bindService(last);
     add.disabled=$$('[data-policy-service]',list).length>=16;
     $('input[id^=policy-ports]',last).focus();
    };
   }
   list.onclick=e=>{
    const button=e.target.closest('button[data-preset-proto],button[data-remove-service]');
    if(!button)return;
    const row=button.closest('[data-policy-service]');
    if(button.hasAttribute('data-remove-service')){row.remove();add.disabled=false;return}
    const proto=$('select',row),ports=$('input[id^=policy-ports]',row);
    proto.value=button.dataset.presetProto;proto.dispatchEvent(new Event('change',{bubbles:true}));
    ports.value=button.dataset.presetPort;ports.dispatchEvent(new Event('input',{bubbles:true}));
   };
  }
  function editPolicy(key,value,remove=false){
   if(policyBusy()||!policy.doc)return;
   const p=policy,doc=p.doc,kind=p.kind,section=policySections(kind),existing=key!==undefined;
   const all=doc.root.value,acl=kind==='acls',rule=acl||kind==='grants',exit=kind==='exitNode',host=kind==='hosts';
   const prefix=kind==='groups'?'group:':kind==='tagOwners'?'tag:':'';
   const issue=t('Укажите значения по одному в строке или через запятую.','Enter one value per line or separate with commas.');
   let fields='';
   if(remove){
    fields='<p>'+t('Удалить запись из черновика?','Delete this draft entry?')+'</p><pre class="policy-diff">'+E(JSON.stringify({[exit?'Exit Node':key]:value},null,2))+'</pre>';
   }else if(rule){
    const r=existing&&(!value||typeof value!=='object')?null:policyRule(value,acl);
    if(!r){$('#policy-code').open=true;policyFeedback(t('Для этого правила используйте редактор HuJSON.','Edit this rule in the HuJSON editor.'),true);return}
    fields=policySelectors('src',t('Откуда','Source'),'devices','group:office',r.src,all)+
     policySelectors('dst',t('Куда','Destination'),'devices','tag:server',r.dst,all)+
     `<div id="policy-services">${[r,...(r.extra||[])].map((x,i)=>protocolRow(x.proto,x.ports,i)).join('')}</div>
     ${acl?'':actionButton('policy-service-add',t('Добавить протокол и порты','Add protocol and ports'))}`;
    if(!acl)fields+=`<details id="policy-via-block" ${r.via?'open':''}><summary>${t('Условия выбора маршрутизатора','Router conditions')}</summary>
      ${policySelectors('via',t('Через узлы с тегами (via)','Via tagged routers'),'via','tag:router',r.via||[],all)}
      <small>${t('Любой из указанных тегов. Пустое поле снимает ограничение этого правила. Другие разрешения продолжают действовать. Проверьте поддержку via на сервере.','Any listed tag matches. Leaving this blank removes the restriction on this rule. Other grants remain effective. Check via support on the server.')}</small></details>`;
    if(!acl&&login.provider==='tailscale'){
     const names=[...new Set([...(r.srcPosture||[]),...Object.keys(all.postures||{}).filter(key=>/^posture:[a-zA-Z][a-zA-Z0-9_-]*$/.test(key)&&accessList(postureAssertions(all.postures[key])))])];
     const inherited=Object.keys(all).some(key=>key.toLowerCase()==='defaultsrcposture');
     if(names.length&&(!inherited||r.srcPosture)){
      fields+=`<details id="policy-posture-options" ${r.srcPosture?'open':''}><summary>${t('Проверки источника','Source conditions')} · Device Posture</summary>
       <small>${t('Достаточно одной отмеченной проверки. Внутри неё должны выполняться все требования. Дополнительная проверка расширяет выбор.','The source needs to meet every requirement of any one selected posture. Another selection offers an additional way to match.')}</small>
       <div class="admin-diff">${names.map(key=>`<label class="check-row"><input type="checkbox" data-required-posture value="${E(key)}" ${r.srcPosture?.includes(key)?'checked':''}><span>${E(key)}</span></label>`).join('')}</div>
       ${inherited?`<small>${t('Снятие всех отметок вернёт общую проверку сети.','Clearing all selections restores the network default.')}</small>`:''}</details>`;
     }else if(inherited)fields+=`<p class="muted">${t('Действует общая проверка Device Posture.','The network default Device Posture applies.')}</p>`;
    }
   }else{
    if(existing&&(host?typeof value!=='string':!Array.isArray(value)||!value.every(s=>typeof s==='string'&&!/[\s,]/.test(s)))){
     $('#policy-code').open=true;policyFeedback(t('Используйте редактор HuJSON.','Use the HuJSON editor.'),true);return;
    }
    if(!exit){
     const label=kind==='routes'?t('Подсеть','Subnet'):t('Имя','Name');
     fields=policyInput('key',label,kind==='routes'?'192.168.10.0/24':prefix+'office',key,existing);
    }
    const configs={
     groups:['users',t('Участники','Members'),'alice@'],
     tagOwners:['owners',t('Владельцы тега','Tag owners'),'group:office'],
     hosts:['host',t('IP-адрес или подсеть','IP address or subnet'),'100.64.1.2/32']
    };
    const [type,label,hint]=configs[kind]||['approvers',t('Кому разрешить','Allow for'),'tag:router'];
    fields+=policySelectors('values',label,type,hint,existing?(host?[value]:value):[],all);
   }
   const apply=remove?t('Удалить из черновика','Delete from draft'):t('Сохранить в черновик','Save to draft');
   openEditor(policyKinds[kind],`<form id="policy-form"><p class="muted">${policyHelp[kind]}${remove||host?'':' '+issue}</p>${fields}
    <div class="dialog-actions"><button type="submit" class="${remove?'danger':'primary'}">${apply}</button>${actionButton('admin-cancel',uiText('Отмена'))}</div></form>`);
   $('#admin-cancel').onclick=()=>dialog.close();
   if(rule&&!remove)bindProtocols();
   const input=id=>$('#policy-'+id),get=id=>input(id).value.trim();
   const list=id=>[...new Set(get(id).split(/[\s,]+/).filter(Boolean))];
   for(const picker of $$('[data-policy-picker]',dialog)){
    picker.onchange=()=>{
     if(!picker.value)return;
     const name=picker.dataset.policyPicker;
     input(name).value=host?picker.value:[...new Set([...list(name),picker.value])].join('\n');
     picker.value='';picker.dispatchEvent(new Event('change',{bubbles:true}));
    };
   }
   $('#policy-form').onsubmit=e=>{
    e.preventDefault();
    if(policyBusy()||policy!==p||p.doc!==doc)return;
    const error=$('#admin-editor-error');
    let next,path=section.slice();
    if(existing){if(!exit)path.push(key)}
    if(!remove){
     if(rule){
      const src=list('src'),dst=list('dst'),services=[];
      if(!src.length||!dst.length){error.textContent=issue;return}
      for(const row of $$('[data-policy-service]',dialog)){
       const proto=$('select',row).value,ports=$('input[id^=policy-ports]',row).value.replace(/\s/g,'');
       if(ports!=='*'&&!ports.split(',').every(v=>{
        const [a,b=a]=v.split('-').map(Number);
        return /^\d{1,5}(-\d{1,5})?$/.test(v)&&a>0&&b<=65535&&a<=b;
       })){error.textContent=t('Укажите порты 1–65535, диапазоны или *.','Use ports 1–65535, ranges or *.');return}
       services.push({proto,ports});
      }
      const ip=services.map(({proto,ports})=>(proto?proto+':':'')+ports);
      if(!ip.length||ip.length>16||new Set(ip).size!==ip.length||ip.length>1&&ip.includes('*')){
       error.textContent=t('Проверьте повторяющиеся или неограниченные разрешения.','Check duplicate or unrestricted permissions.');return;
      }
      if(!existing)path.push(all[kind]?.length||0);
      const {ports,proto}=services[0];
      next=acl?{action:'accept',src,dst:dst.map(v=>v+':'+ports),...(proto?{proto}:{})}:{src,dst,ip};
      if(!acl){
       const via=list('via');
       if(via.length>64||via.some(tag=>!/^tag:[a-zA-Z][a-zA-Z0-9-]*$/.test(tag))){
        $('#policy-via-block').open=true;error.textContent=t('Укажите до 64 тегов вида tag:router.','Enter up to 64 tags such as tag:router.');return;
       }
       const checks=$$('[data-required-posture]:checked',dialog).map(box=>box.value);
       if(value?.srcPosture&&(!checks.length||checks.some(key=>!value.srcPosture.includes(key)))&&
        !window.confirm(t('Изменить проверки источника? Дополнительные устройства могут получить доступ.','Change source conditions? More devices may gain access.')))return;
       if(checks.length)next.srcPosture=checks;
       if(via.length)next.via=via;
       else if(value?.via&&!window.confirm(t('Снять условие via? Правило может разрешить дополнительные пути.','Remove the via condition? Additional paths may become available.')))return;
      }
     }else{
      if(!existing&&!exit){
       let name=get('key');
       if(prefix&&!name.startsWith(prefix))name=prefix+name;
       const current=section.reduce((v,k)=>v?.[k],all);
       if(!name||name===prefix||name==='__proto__'||/\s/.test(name)||Object.hasOwn(current||{},name)){
        error.textContent=t('Проверьте имя. Повторы недопустимы.','Check the name. Duplicate names are not allowed.');return;
       }
       path.push(name);
      }
      next=host?get('values'):list('values');
      if(!next.length){error.textContent=issue;return}
     }
    }
    try{
     const text=policyPatch(doc,path,next,remove);
     policyTree(text);
     if(policySize(text)>256*1024){error.textContent=t('Превышен размер 256 КиБ.','Size exceeds 256 KiB.');return}
     setDraft(text);dialog.close();
    }catch(err){error.textContent=err.message}
   };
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
   const ads=new Set(n.advertised),approved=new Set(n.approved),advertised=n.advertised.filter(r=>!exitRoute(r)),enabled=advertised.filter(r=>approved.has(r));
   const extra=n.approved.filter(r=>!exitRoute(r)&&!ads.has(r)).length+Number(!n.advertised.some(exitRoute)&&n.approved.some(exitRoute));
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
  // No network access on page load. Inspection and arming are separate,
  // and a task always displays its own controller, target and end time.
  const careTitle=t('Обслуживание Headscale','Headscale maintenance');
  const careTime=v=>new Date(v).toLocaleString(panelLanguage==='en'?'en-GB':'ru-RU');
  async function careRequest(action,fields,done){
   const curr=dialog;
   lockEditor();
   try{
    const result=await send(action,fields);
    if(connected()&&dialog===curr&&curr.open)done(result);
   }catch(e){
    if(!connected()||dialog!==curr||!curr.open)return;
    openEditor(careTitle,actionButton('care-refresh',uiText('Обновить')));
    $('#admin-editor-error').textContent=e.message;
    $('#care-refresh').onclick=showCare;
   }
  }
  function showCare(){
   openEditor(careTitle,'');
   void careRequest('careView',{},careStatus);
  }
  function careHome(payload){
   const jobs=payload.jobs;
   const name=j=>j.kind==='key-audit'?t('Проверка ключей','Key audit'):j.kind==='periodic'?t('Еженедельная очистка','Weekly cleanup'):j.kind==='window'?t('Временный доступ','Temporary access'):j.kind==='archive'?t('Копирование','Backups'):t('Очистка','Cleanup');
   const phases={waiting:t('По расписанию','Scheduled'),open:t('Доступ открыт','Access open'),closed:t('Закрыто','Closed'),closing:t('Закрытие','Closing'),review:t('Проверьте','Review'),retry:t('Повтор','Retry'),paused:t('Приостановлено','Paused'),cancelled:t('Отменено','Cancelled'),done:t('Завершено','Done')};
   openEditor(careTitle,`<div class="admin-care"><div class="actions">
    ${actionButton('care-keys',t('Сроки ключей','Key expiry'))}
    ${rotationProfile()?actionButton('care-rotation',rotationTitle):''}
    ${actionButton('care-history',t('История изменений','Change history'))}</div>
    ${payload.damaged?`<p class="note warn">${t('Не все задания читаются. Проверьте права на сервере. Новые задания заблокированы.','Some tasks could not be read. Verify server access. New tasks are blocked.')}</p>`:''}
    <h3>${t('Задания сервера','Server tasks')} · ${jobs.length}</h3>
    ${jobs.map((j,i)=>`<button type="button" class="care-job" data-care-slot="${i}"><strong>${name(j)}</strong> ${E(j.name)}
       <small>${E(phases[j.phase]||'—')} · ${E(careTime(j.last))}</small>
       ${j.audit?.soon||j.audit?.expired?`<small class="error">${E(deadlineLabel(j.audit.warningDays))} · ${E(j.audit.soon)} · ${t('Истекли','Expired')} · ${E(j.audit.expired)}</small>`:''}</button>`).join('')}
    <p class="muted small">${t('До 8 заданий на роутер. Одновременно можно проверять разные устройства. Временный доступ требует отдельной проверки правил без параллельной очистки на этом сервере.','Up to 8 tasks per router. Different devices may be checked in parallel. Temporary access requires exclusive policy checks without a cleanup on this server.')}</p>
    <div class="actions">${actionButton('care-new',t('Очистка одобрений','Approval cleanup'),'primary')}
    ${jobs.some(j=>j.kind==='key-audit')?'':actionButton('care-audit',t('Проверять ключи ежедневно','Check keys daily'))}
    ${jobs.some(j=>j.kind==='archive')?'':actionButton('care-archive',t('Резервные копии','Backups'))}</div>
    <p class="muted small">${t('В «Правилах доступа» можно запланировать подключение между двумя устройствами или между сохранёнными группами.','Schedule a connection between two devices or saved groups under Access rules.')}</p>
    </div>`);
   for(const b of $$('[data-care-slot]',dialog))b.onclick=()=>careStatus(jobs[Number(b.dataset.careSlot)]);
   $('#care-new').onclick=()=>careStatus({});
   $('#care-history').onclick=batchHistory;
   $('#care-keys').onclick=()=>void careRequest('keyExpiry',{},keysView);
   if($('#care-rotation'))$('#care-rotation').onclick=rotationForm;
   if($('#care-archive'))$('#care-archive').onclick=archiveOffer;
   if($('#care-audit'))$('#care-audit').onclick=()=>keyAuditDialog();
  }
  function keyAuditDialog(job){
   const audit=job?.audit,preview=audit&&!job.phase;
   const title=t('Ежедневная проверка ключей','Daily key audit');
   const states={waiting:t('Включено','Enabled'),review:t('Проверка остановлена. Проверьте доступ к обоим спискам ключей.','Check stopped. Verify access to both key lists.'),cancelled:t('Отменено','Cancelled'),done:t('Завершено','Done')};
   openEditor(title,`<div class="admin-care"><p>${E(login.server)}</p>
    <p>${t('Раз в сутки роутер проверяет сроки ключей API и регистрации. Результат виден в обслуживании Headscale. Ключи остаются без изменений.','The router checks API and enrollment key expiry daily. Headscale maintenance shows the result. Keys are never modified.')}</p>
    ${!audit?`<label>${t('Срок наблюдения, дней','Monitoring period in days')}<select id="audit-days"><option>7</option><option>30</option><option>90</option></select></label>
     <label>${t('За сколько дней предупреждать','Warn this many days before expiry')}<select id="audit-warning">${warningWindows.map(d=>`<option${d===7?' selected':''}>${d}</option>`).join('')}</select></label>
     ${actionButton('audit-preview',t('Проверить ключи','Check keys'),'primary')}`:
    `<p>API · ${E(audit.api)} · ${t('Регистрация','Enrollment')} · ${E(audit.enrollment)}</p>
     <p class="note ${audit.soon||audit.expired?'warn':''}">${E(deadlineLabel(audit.warningDays))} · ${E(audit.soon)}<br>
     ${t('Истекли','Expired')} · ${E(audit.expired)}<br>${t('Бессрочные','No expiry')} · ${E(audit.unlimited)}</p>
     ${preview?`<label class="check-row"><input type="checkbox" id="audit-confirm"><span>${t('Разрешаю проверки и хранение зашифрованного токена на роутере. Число дней','Allow checks and encrypted token storage on this router. Days')} · ${E(audit.days)}</span></label>
      ${actionButton('audit-enable',t('Включить','Enable'),'primary')}`:
     `<p>${E(states[job.phase])} · ${E(job.completed)}<br>${t('Последний результат','Last result')} · ${E(careTime(job.last))}<br>${t('Окончание','End')} · ${E(careTime(job.end))}</p>
      <div class="actions">${actionButton('audit-keys',t('Сроки ключей','Key expiry'))}${actionButton('audit-stop',job.phase==='waiting'?t('Остановить','Stop'):t('Удалить отчёт','Delete report'),'danger')}</div>`}`}
    ${actionButton('audit-back',careTitle,'text-link')}</div>`);
   $('#audit-back').onclick=showCare;
   if(!audit){
    $('#audit-preview').onclick=()=>void careRequest('keyAuditPreview',{days:Number($('#audit-days').value),warningDays:Number($('#audit-warning').value)},keyAuditDialog);
   }else if(preview){
    const confirm=$('#audit-confirm'),enable=$('#audit-enable');
    enable.disabled=true;confirm.onchange=()=>enable.disabled=!confirm.checked;
    enable.onclick=()=>confirm.checked&&void careRequest('keyAuditEnable',{days:audit.days,warningDays:audit.warningDays||7,careConsent:true,expect:job.expect},keyAuditDialog);
   }else{
    $('#audit-keys').onclick=()=>void careRequest('keyExpiry',{},keysView);
    $('#audit-stop').onclick=()=>{
     if(window.confirm(t('Удалить задание и сводку проверки ключей?','Remove this task and its key report?')))void careRequest('careStop',{slot:job.slot,expect:job.expect},showCare);
    };
   }
  }
  function keysView(info){
   const labels={soon:t('До 7 дней','Within 7 days'),expired:t('Истёк','Expired'),unlimited:t('Без срока','No expiry'),valid:t('Действует','Valid'),used:t('Использован','Used'),revoked:t('Отозван','Revoked')};
   const keys=info.keys,checked=Date.parse(info.checked)||Date.now();
   const active=k=>k.state==='soon'||k.state==='valid';
   const byExpiry=(a,b)=>Date.parse(a.expiry)-Date.parse(b.expiry);
   openEditor(t('Сроки ключей','Key expiry'),`<div class="admin-care">
    <p>${t('Истекают за 7 дней','Expiring within 7 days')} · <strong>${keys.filter(k=>k.state==='soon').length}</strong></p>
    ${info.apiUnavailable||info.authUnavailable?`<p class="note warn">${info.apiUnavailable?t('Ключи API недоступны','API keys unavailable'):t('Ключи регистрации недоступны','Enrollment keys unavailable')}</p>`:''}
    <p class="muted small">${t('Показаны только номера ключей и сроки. Срок приглашения относится к регистрации устройства.','Only IDs and validity are shown. Invitation expiry affects enrollment only.')}</p>
    <label>${t('Состояние','State')}<select id="care-key-filter"><option value="">${t('Все','All')} · ${keys.length}</option>${Object.entries(labels).map(([v,name])=>`<option value="${v}">${name} · ${keys.filter(k=>k.state===v).length}</option>`).join('')}</select></label>
    <label>${t('Назначение','Purpose')}<select id="care-key-kind"><option value="">${t('Все','All')}</option><option value="api">API</option><option value="auth">${t('Регистрация','Enrollment')}</option></select></label>
    <label>${t('Истекают в течение','Expires within')}<select id="care-key-days"><option value="">${t('Любой срок','Any date')}</option>${warningWindows.map(d=>`<option value="${d}">${d} ${t('дн.','d')}</option>`).join('')}</select></label>
    <label>${t('Поиск по ID','Find key ID')}<input type="search" dir="ltr" id="care-key-find" maxlength="64" autocomplete="off"></label>
    <p id="care-key-count" role="status" class="muted small"></p>
    <div id="care-key-list"></div><div class="actions">${actionButton('care-key-prev',t('Назад','Back'))}${actionButton('care-key-next',t('Далее','Next'))}${actionButton('care-home',careTitle,'text-link')}</div></div>`);
   let pos=0;
   const render=()=>{
    const filter=$('#care-key-filter').value,kind=$('#care-key-kind').value,days=Number($('#care-key-days').value);
    const query=$('#care-key-find').value.trim().toLowerCase();
    const list=keys.filter(k=>(!kind||k.kind===kind)&&(!filter||k.state===filter)&&String(k.id).toLowerCase().includes(query)&&
     (!days||active(k)&&expiryDays(k.expiry,checked)>0&&expiryDays(k.expiry,checked)<=days));
    if(days)list.sort(byExpiry);
    $('#care-key-count').textContent=t('Найдено','Matches')+' · '+list.length+' · '+t('На момент проверки','Checked at')+' '+careTime(checked);
    $('#care-key-list').innerHTML=list.slice(pos,pos+20).map(k=>`<p class="care-entry"><strong>${k.kind==='api'?'API':t('Регистрация','Enrollment')} · ${E(k.id)}</strong> · ${E(labels[k.state])}<br>${E(k.expiry?careTime(k.expiry):'—')}${active(k)?E(dueIn(k.expiry,checked)):''}</p>`).join('')||t('Нет ключей','No keys');
    $('#care-key-prev').disabled=!pos;$('#care-key-next').disabled=pos+20>=list.length;
   };
   const update=()=>{pos=0;render()};
   $('#care-key-kind').onchange=update;
   $('#care-key-filter').onchange=()=>{if($('#care-key-filter').value)$('#care-key-days').value='';update()};
   $('#care-key-days').onchange=()=>{if($('#care-key-days').value)$('#care-key-filter').value='';update()};
   $('#care-key-find').oninput=update;
   $('#care-key-prev').onclick=()=>{pos-=20;render()};
   $('#care-key-next').onclick=()=>{pos+=20;render()};
   $('#care-home').onclick=showCare;render();
  }

  const archiveTitle=t('Копии Headscale','Headscale snapshots');
  const archiveHint=t('На этом роутере сохраняются 3 последние зашифрованные копии правил, данных пользователей, устройств и маршрутов из API. В копию не входят база, config.yaml, ключи и сертификаты VPS.','This router stores 3 encrypted snapshots of the policy, users, devices and routes visible through the API. The database, config.yaml, keys and VPS certificates are excluded.');
  const archiveSize=s=>`${s.users} ${t('польз.','users')} · ${s.nodes} ${t('устр.','devices')} · ${E(bytes(s.bytes))}`;
  function archiveOffer(){
   openEditor(archiveTitle,`<div class="admin-care"><p>${archiveHint}</p>
    <p>${t('Первая копия создаётся при включении, следующие каждые 24 часа. Пока открыт временный доступ, копирование откладывается.','The first snapshot runs when enabled and then every 24 hours. Backups wait until temporary access is closed.')}</p>
    ${actionButton('archive-preview',t('Проверить состав','Review scope'),'primary')}</div>`);
   $('#archive-preview').onclick=()=>void careRequest('archivePreview',{},job=>{
    openEditor(archiveTitle,`<div class="admin-care"><strong>${E(login.server)}</strong>
     <p>${archiveSize(job.archives[0])}</p><p>${archiveHint}</p>
     <label class="check-row"><input id="archive-consent" type="checkbox"><span>${t('Разрешаю хранить зашифрованный токен API на роутере и создавать копии ежедневно, в том числе после выхода из панели.','Allow encrypted API token storage and daily snapshots on this router even after sign-out.')}</span></label>
     ${actionButton('archive-enable',t('Включить копирование','Enable backups'),'primary')}</div>`);
    const button=$('#archive-enable');button.disabled=true;
    $('#archive-consent').onchange=e=>button.disabled=!e.target.checked;
    button.onclick=()=>void careRequest('archiveEnable',{expect:job.expect},archiveStatus);
   });
  }
  function archiveStatus(job){
   const off=['paused','cancelled'].includes(job.phase);
   const fields={slot:job.slot,expect:job.expect};
   openEditor(archiveTitle,`<div class="admin-care"><p>${archiveHint}</p>
    <p class="${job.phase==='retry'?'note warn':''}">${off?t('Остановлено. Токен задания удалён.','Stopped. Task token cleared.'):
     (job.phase==='retry'?t('Копия не создана. Повтор','Snapshot postponed. Retry'):t('Следующая копия','Next snapshot'))+' · '+E(careTime(job.end))}</p>
    ${job.archives.map((s,i)=>`<div class="care-entry"><strong>${E(careTime(s.at))}</strong> · ${archiveSize(s)}
     <div class="actions"><button type="button" data-archive-export="${i}">${t('Скачать JSON','Download JSON')}</button>
      <button type="button" data-archive-draft="${i}">${t('Правила в черновик','Load policy draft')}</button></div></div>`).join('')}
    <p class="muted small">${t('Файл JSON содержит персональные данные без шифрования. Из панели можно восстановить только правила после проверки.','Downloaded JSON contains unencrypted personal data. Only the access policy can be restored in the panel, after review.')}</p>
    <div class="actions">${actionButton('archive-toggle',off?t('Возобновить','Resume'):t('Остановить','Stop'))}
     ${off?actionButton('archive-erase',t('Удалить копии','Erase backups'),'danger'):''}${actionButton('care-home',careTitle,'text-link')}</div></div>`);
   $('#care-home').onclick=showCare;
   $('#archive-toggle').onclick=()=>{
    if(!window.confirm(off?t('Сохранить текущий токен на роутере в зашифрованном виде и возобновить ежедневное копирование?','Store this token encrypted on the router and resume daily snapshots?'):t('Остановить задания копирования и удалить их токен? Копии сохранятся.','Stop backups and remove the task token? Snapshots will be kept.')))return;
    void careRequest(off?'archiveResume':'archivePause',fields,archiveStatus);
   };
   if(off)$('#archive-erase').onclick=()=>{
    if(window.confirm(t('Безвозвратно удалить эти копии?','Permanently delete these snapshots?')))void careRequest('archiveErase',fields,showCare);
   };
   for(const b of $$('[data-archive-export]',dialog))b.onclick=()=>{
    if(!window.confirm(t('Скачать персональные данные и правила без шифрования?','Download unencrypted user data and policy?')))return;
    void careRequest('archiveRead',{...fields,id:job.archives[+b.dataset.archiveExport].digest},({snapshot})=>{
     const url=URL.createObjectURL(new Blob([JSON.stringify(snapshot,null,2)],{type:'application/json'}));
     const link=document.createElement('a');link.href=url;link.download='headscale-'+new Date(snapshot.at).toISOString().slice(0,10)+'.json';link.click();
     setTimeout(()=>URL.revokeObjectURL(url),2000);archiveStatus(job);
    });
   };
   for(const b of $$('[data-archive-draft]',dialog))b.onclick=()=>{
    if(policy&&policy.draft!==policy.policy&&!window.confirm(t('Заменить текущий черновик?','Replace the current draft?')))return;
    void careRequest('archiveRead',{...fields,id:job.archives[+b.dataset.archiveDraft].digest},({snapshot})=>{
     if(snapshot.server!==login.server||!snapshot.policy)throw Error(t('Проверьте адрес сервера и правила.','Verify the controller address and policy.'));
     void careRequest('getPolicy',{},result=>{
      if(!result?.revision||typeof result?.policy!=='string')throw Error(t('Обновите правила.','Reload access rules.'));
      dialog.close();section='policy';policy=null;dashboard(result);
      setDraft(snapshot.policy,true);
      policyFeedback(t('Загружены только правила. Проверьте изменения перед применением.','Only the policy was loaded. Check changes before applying.'));
     });
    });
   };
  }
  function batchHistory(){
   void careRequest('batchHistory',{},result=>{
    const rows=result.history;
    openEditor(t('История изменений имён','Name change history'),`<div class="admin-care">
     <p class="muted small">${t('Последние 16 групповых операций на роутере. Здесь видны только изменения текущего сервера и токена.','The router retains 16 recent batches. Only changes for this controller and token are visible.')}</p>
     ${rows.map((entry,i)=>`<div class="care-entry"><strong>${E(careTime(entry.at))}</strong> · ${entry.undoOf?t('Возврат','Undo'):t('Изменение','Change')}
      <p>${t('Подтверждено','Verified')} · ${E(entry.done)} / ${entry.changes.length}</p>
      ${entry.status!=='done'?`<p class="note warn">${t('Сверьте состояние на сервере. Возврат касается только проверенных изменений.','Verify the controller. Undo covers verified changes only.')}</p>`:''}
      <details><summary>${t('Подробнее','Details')}</summary>${batchRows(entry.changes,entry.done)}</details>
      ${entry.undoable?`<button type="button" data-batch-undo="${i}">${t('Проверить возврат','Preview undo')}</button>`:''}</div>`).join('')||t('Групповых операций ещё нет.','No batches recorded.')}
     ${actionButton('care-home',careTitle,'text-link')}</div>`);
    $('#care-home').onclick=showCare;
    for(const b of $$('[data-batch-undo]',dialog))b.onclick=()=>{
     const args={id:rows[+b.dataset.batchUndo].id};
     void careRequest('batchUndoPreview',args,review=>reviewBatch(review,args,true));
    };
   });
  }
  function batchRows(changes,done=null){
   return changes.map((x,i)=>`<div class="care-entry">${x.kind==='user'?t('Профиль','Profile'):t('Устройство','Device')} · ID ${E(x.id)}
    ${done===null?'':i<done?' · '+t('Проверено','Verified'):' · '+t('Без подтверждения','Unverified')}<br>
    <bdi>${E(x.before||'—')}</bdi> → <strong><bdi>${E(x.after||'—')}</bdi></strong></div>`).join('');
  }
  function reviewBatch(review,args,undo=false){
   const users=review.changes.some(x=>x.kind==='user'),devices=review.changes.some(x=>x.kind==='node');
   openEditor(undo?t('Проверка возврата','Review undo'):t('Проверка изменений','Review changes'),`<div class="admin-care">
    <strong>${E(login.server)}</strong>
    ${devices?`<p class="note warn">${t('Изменятся имена устройств в MagicDNS. Проверьте подключения по имени.','Device names in MagicDNS will change. Check connections that use names.')}</p>`:''}
    ${users?`<p>${t('Меняются отображаемые имена. Логины и права доступа сохраняются.','Only display names will change. Sign-in names and privileges are preserved.')}</p>`:''}
    <p>${t('Запись выполняется по очереди до первой ошибки. Проверенные изменения можно вернуть из истории.','Changes run one by one until the first error. Verified changes can be undone from history.')}</p>
    ${batchRows(review.changes)}
    <label class="check-row"><input id="batch-ack" type="checkbox"><span>${t('Я проверил список','I checked the list')}</span></label>
    <div class="actions">${actionButton('batch-commit',undo?t('Вернуть имена','Undo names'):uiText('Применить'),'primary')}${actionButton('batch-stop',uiText('Отмена'))}</div></div>`);
   const commit=$('#batch-commit');commit.disabled=true;
   $('#batch-ack').onchange=e=>commit.disabled=!e.target.checked;
   $('#batch-stop').onclick=()=>dialog.close();
   commit.onclick=()=>void careRequest(undo?'batchUndo':'batchCommit',{...args,ticket:review.ticket},entry=>{
    const message=t('Подтверждено','Verified')+' · '+entry.done+' / '+entry.changes.length;
    openEditor(message,`<div class="admin-care">${entry.status==='done'?'':`<p class="note warn">${E(entry.warning||t('Проверьте данные на сервере.','Check controller state.'))}</p>`}
     ${batchRows(entry.changes,entry.done)}
     <p>${t('История и возврат доступны в «Обслуживании Headscale».','Open Headscale maintenance to review history or undo.')}</p>
     ${actionButton('batch-done',uiText('Обновить'),'primary')}</div>`);
    const curr=dialog;
    curr.addEventListener('close',()=>{if(connected()&&dialog===curr){policy=null;void refreshList()}},{once:true});
    $('#batch-done').onclick=()=>curr.close();
   });
  }
  function editBatch(){
   const users=section==='users';
   const list=(users?state.users.filter(u=>u.provider==='local'):state.devices).map(d=>({
    kind:users?'user':'node',id:d.id,before:(users?d.displayName:d.name)||'',label:users?d.name:deviceName(d),extra:users?d.email:d.ips.join(' ')
   }));
   const selected=new Map();
   openEditor(users?t('Имена в профилях','Display names'):t('Переименование устройств','Rename devices'),`<div class="admin-care">
    <p>${users?t('Выберите до 12 локальных пользователей и укажите новые отображаемые имена.','Choose up to 12 local users and enter their new display names.'):
     t('Выберите до 12 устройств. Используйте строчные латинские буквы, цифры и дефисы внутри имени.','Select up to 12 devices. Use lowercase letters, digits and interior hyphens.')}</p>
    <label>${t('Поиск','Search')}<input id="batch-search" type="search" autocomplete="off"></label>
    <div id="batch-list"></div>
    <div class="actions">${actionButton('batch-prev',t('Назад','Back'))}${actionButton('batch-next',t('Далее','Next'))}
     <span id="batch-count" role="status"></span>${actionButton('batch-preview',t('Проверить','Preview'),'primary')}</div></div>`);
   let pos=0;
   const box=$('#batch-list'),preview=$('#batch-preview');
   const count=()=>{
    $('#batch-count').textContent=selected.size+' / 12';
    preview.disabled=!selected.size||[...selected].some(([i,name])=>!name.trim()||list[i].before===name.trim());
    for(const el of $$('[data-batch-select]',box))el.disabled=selected.size>=12&&!el.checked;
   };
   const show=()=>{
    const match=$('#batch-search').value.toLowerCase();
    const ids=list.map((d,i)=>i).filter(i=>[list[i].label,list[i].id,list[i].before,list[i].extra].join(' ').toLowerCase().includes(match));
    box.innerHTML=ids.slice(pos,pos+12).map(i=>{
     const x=list[i];
     return `<div class="care-entry"><label class="check-row"><input type="checkbox" data-batch-select="${i}" ${selected.has(i)?'checked':''}>
      <span>${E(x.label)} · ID ${E(x.id)}<small>${E(x.extra||'')}</small></span></label>
      <input autocomplete="off" type="text" spellcheck="false" aria-label="${E(x.label)}" maxlength="${users?128:63}" data-batch-name="${i}" value="${E(selected.get(i)??x.before)}" ${selected.has(i)?'':'disabled'}></div>`;
    }).join('')||t('Ничего не найдено','No matches');
    for(const check of $$('[data-batch-select]',box)){
     const i=+check.dataset.batchSelect,input=$('[data-batch-name="'+i+'"]',box);
     check.onchange=()=>{
      input.disabled=!check.checked;
      if(check.checked){selected.set(i,input.value);input.focus();input.select()}else selected.delete(i);
      count();
     };
     input.oninput=()=>{if(check.checked){selected.set(i,input.value);count()}};
    }
    $('#batch-prev').disabled=!pos;$('#batch-next').disabled=pos+12>=ids.length;count();
   };
   $('#batch-search').oninput=()=>{pos=0;show()};
   $('#batch-prev').onclick=()=>{pos-=12;show()};
   $('#batch-next').onclick=()=>{pos+=12;show()};
   preview.onclick=()=>{
    const args={changes:[...selected].map(([i,name])=>({kind:list[i].kind,id:list[i].id,before:list[i].before,after:name.trim()}))};
    void careRequest('batchPreview',args,review=>reviewBatch(review,args));
   };
   show();
  }
  function careRoutes(job){
   if(job.kind!=='periodic'||job.phase&&job.phase!=='waiting')return job.removed.map(E).join('<br>');
   const boundary=i=>Math.ceil(i*job.removed.length/job.weeks);
   return Array.from({length:job.weeks},(_,i)=>{
    const entries=job.removed.slice(boundary(i),boundary(i+1));
    return `<strong>${t('Неделя','Week')} ${i+1}${i<job.completed?' ✓':''}</strong><br>${entries.map(E).join('<br>')}`;
   }).join('<br>');
  }
  function careSummary(job){
   const windowed=job.kind==='window';
   return `<p class="muted small">${E(login.server)}</p><h3>${E(job.name)}${windowed?'':' · ID '+E(job.id)}</h3>
    ${windowed?`<p>${E(careTime(job.start))} — ${E(careTime(job.end))}</p>`:
     `<details open><summary>${job.subnets?t('Публичные подсети','Public subnets'):t('Публичные адреса','Public addresses')} · ${job.removed.length}</summary><div class="care-routes" dir="ltr">${careRoutes(job)}</div></details>`}`;
  }
  function careStatus(job){
   if(Array.isArray(job.jobs))return careHome(job);
   if(job.kind==='archive')return archiveStatus(job);
   if(job.kind==='key-audit')return keyAuditDialog(job);
   if(!job.kind){
    const choices=state.devices.filter(d=>d.online&&d.authorized&&!d.expired&&!d.routesUnavailable&&
     d.approved?.some(s=>(s.endsWith('/32')||s.endsWith('/128'))&&!d.advertised?.includes(s)));
    const prefixDevices=state.devices.filter(d=>d.online&&d.authorized&&!d.expired&&!d.routesUnavailable&&
     d.approved?.some(s=>!d.advertised?.includes(s)&&!s.endsWith('/0')&&!s.endsWith(s.includes(':')?'/128':'/32')));
    openEditor(careTitle,`<div class="admin-care"><h3>${t('Очистка одобрений','Approval cleanup')}</h3>
     <p>${t('Панель проверяет выбранный узел каждый час. Через 7 дней она сохранит копию и снимет одобрения с выбранных адресов, если узел по-прежнему их не объявляет. Каждая следующая партия проверяется ещё 7 дней.','Checks run hourly for 7 days before each cleanup. The panel backs up and removes approvals for the selected public host addresses if the selected device never advertises them during checks.')}</p>
     <p class="muted small">${t('Подсети, Exit Node, адреса с автоодобрением и пересечения с другими узлами исключены. При изменениях или пропуске проверок задание отменяется.','Subnets, exit routes, automatic approvals and overlaps with other nodes are excluded. Changes or missed checks cancel this task.')}</p>
     ${choices.length?`<label>${t('Устройство','Device')}<select id="care-id">${choices.map(d=>`<option value="${E(d.id)}">${E(deviceName(d))} · ID ${E(d.id)}</option>`).join('')}</select></label>
       ${choices.length>1?`<details><summary>${t('Добавить устройства','Add devices')}</summary>
        <p class="muted small">${t('До 8 устройств с учётом основного. Для каждого нужен свободный слот. После проверки можно выбрать адреса для каждого узла.','Up to 8 devices including the first one. Each requires a free slot. Review first, then select addresses by device.')}</p>
        <div class="care-routes">${choices.map(d=>`<label class="check-row"><input type="checkbox" data-care-extra value="${E(d.id)}"><span>${E(deviceName(d))} · ID ${E(d.id)}</span></label>`).join('')}</div></details>`:''}
       <label class="check-row"><input id="care-v6" type="checkbox"><span>${t('Помимо IPv4 /32 проверить публичные IPv6 /128','Include public IPv6 /128 alongside IPv4 /32')}</span></label>
       <label>${t('Расписание','Schedule')}<select id="care-weeks"><option value="0">${t('Один раз через 7 дней','Once after 7 days')}</option>${[2,4,8].map(n=>`<option value="${n}">${t('Раз в неделю, число этапов','Weekly, total batches')} · ${n}</option>`).join('')}</select></label>
       ${actionButton('care-preview',t('Проверить адреса','Check addresses'),'primary')}`:`<p class="muted">${t('Нет подключённых устройств с лишними одобрениями /32 или /128.','No online devices with unused /32 or /128 approvals.')}</p>`}
     ${prefixDevices.length?`<details><summary>${t('Проверить целые подсети','Review whole subnets')}</summary>
      <p>${t('Выберите один узел и отметьте сети IPv4 /14–/31 вручную. Локальные сети, Exit Node, автоодобрения и пересечения защищены. Срок проверки — 7 дней. Возврат требует повторного объявления сети.','Select one device, then select IPv4 /14–/31 subnets individually. LAN, exit routes, automatic approvals and overlaps are protected. Checks take 7 days. Restore requires re-advertisement.')}</p>
      <label>${t('Устройство','Device')}<select id="care-subnet-id">${prefixDevices.map(d=>`<option value="${E(d.id)}">${E(deviceName(d))} · ID ${E(d.id)}</option>`).join('')}</select></label>
      <label class="check-row"><input id="care-subnet-v6" type="checkbox"><span>${t('Также проверить публичные IPv6 /32–/127','Include public IPv6 /32–/127')}</span></label>
      ${actionButton('care-subnet-preview',t('Проверить подсети','Check subnets'))}</details>`:''}
     <h3>${t('Временный доступ','Temporary access')}</h3>
     <p>${t('Откройте «Правила доступа». В сохранённых изолированных группах выберите направление и время доступа.','Open Access rules to schedule a one-way connection between saved, isolated groups.')}</p></div>`);
    if($('#care-id')){
     const primary=$('#care-id'),extras=$$('[data-care-extra]',dialog);
     const sync=()=>{
      for(const field of extras)if(field.value===primary.value)field.checked=false;
      const full=extras.filter(f=>f.checked).length>=7;
      for(const field of extras)field.disabled=field.value===primary.value||(!field.checked&&full);
     };
     primary.onchange=sync;for(const field of extras)field.onchange=sync;sync();
    }
    if($('#care-subnet-preview'))$('#care-subnet-preview').onclick=()=>{
     const args={id:$('#care-subnet-id').value,careSubnets:true,includeIPv6:$('#care-subnet-v6').checked};
     void careRequest('carePreview',args,j=>{
      if(!j.subnets||!j.removed?.length)throw Error(t('Не удалось проверить подсети.','Could not verify subnets.'));
      selectCareRoutes(j,args);
     });
    };
    if($('#care-preview'))$('#care-preview').onclick=()=>{
     const args={id:$('#care-id').value,...(Number($('#care-weeks').value)?{careWeeks:Number($('#care-weeks').value)}:{}),...($('#care-v6').checked?{includeIPv6:true}:{})};
     const extra=$$('[data-care-extra]:checked',dialog).map(f=>f.value);
     if(extra.length){
      args.careNodes=[args.id,...extra];delete args.id;
      void careRequest('carePreview',args,j=>reviewCareBatch(j,args));
     }else void careRequest('carePreview',args,j=>reviewCare(j,args));
    };
    return;
   }
   const windowed=job.kind==='window',restore=!windowed&&['done','review'].includes(job.phase);
   const closing=windowed&&!['waiting','closed','cancelled'].includes(job.phase);
   const phase={
    waiting:t('Запланировано','Scheduled'),open:t('Доступ открыт','Access open'),closed:t('Доступ закрыт','Access closed'),
    done:t('Одобрения сняты','Approvals removed'),review:t('Проверьте результат вручную','Check the result manually'),
    closing:t('Проверьте доступ. Панель повторит попытку закрытия.','Check access. The panel will retry closing.'),
    cancelled:t('Задание отменено из-за изменения условий или пропуска проверки.','Cancelled after a change or missed check.')
   };
   const endLabel=restore?t('Удалить копию','Delete backup'):closing?t('Закрыть доступ','Close access'):
    job.phase==='waiting'?t('Отменить задание','Cancel task'):t('Убрать запись','Clear record');
   openEditor(careTitle,`<div class="admin-care">${careSummary(job)}<p role="status"><strong>${E(phase[job.phase]||'—')}</strong></p>
    ${!windowed&&job.phase==='waiting'?`<p>${job.kind==='periodic'?t('Следующая партия','Next batch'):t('Срок проверки','Check deadline')} · ${E(careTime(job.end))}</p>`:''}
    ${job.kind==='periodic'&&job.completed>0&&job.phase==='waiting'?`<p>${t('При отмене оставшиеся партии не выполнятся. Копия для восстановления сохранится.','Cancelling stops the remaining batches and keeps the recovery copy.')}</p>`:''}
    <p class="muted small">${t('Последняя проверка','Last checked')} · ${E(careTime(job.last))}</p>
    ${restore?`<p>${t('Для восстановления узел должен снова объявить удалённые адреса. При других изменениях восстановление заблокировано.','The same device must re-advertise all removed addresses. Other changes block recovery.')}</p>`:''}
    ${closing?`<p class="note warn">${t('При ошибке или изменении правил проверьте доступ в Headscale и закройте его вручную.','If the policy changed or an error occurred, verify and close access manually in Headscale.')}</p>`:''}
    <div class="dialog-actions">${restore?actionButton('care-restore',t('Вернуть одобрения','Restore approvals'),'primary'):''}
     ${actionButton('care-stop',endLabel,'danger')}${windowed&&job.phase==='review'?actionButton('care-discard',t('Проверено вручную','Reviewed manually')):''}${actionButton('care-refresh',uiText('Обновить'))}</div></div>`);
   $('#care-refresh').onclick=showCare;
   const act=(action,label)=>{
    if(!window.confirm(label+' · '+job.name+'?'))return;
    void careRequest(action,{slot:job.slot,expect:job.expect},()=>{
     dialog.close();policy=null;void refreshList();
    });
   };
   $('#care-stop').onclick=()=>act('careStop',endLabel);
   if($('#care-discard'))$('#care-discard').onclick=()=>act('careDiscard',t('Права уже проверены и отозваны вручную. Удалить запись задания','Access was reviewed and revoked manually. Delete task record'));
   if(restore)$('#care-restore').onclick=()=>act('careRestore',t('Вернуть одобрения','Restore approvals'));
  }
  function selectCareRoutes(job,args,original){
   const minimum=args.careWeeks||1,rows=original?.jobs||[job];
   const groups=rows.map(row=>({row,selected:new Set(args.careSelection?.[row.id]||args.careRoutes||[])}));
   openEditor(t('Выбрать одобрения','Select approvals'),`<div class="admin-care">
    ${original?`<label>${t('Устройство','Device')}<select id="care-route-node">${rows.map((r,i)=>`<option value="${i}">${E(r.name)} · ID ${E(r.id)}</option>`).join('')}</select></label>`:`<strong>${E(job.name)}</strong>`}
    <p>${t('Выберите адреса для каждого устройства. На одно устройство','Select approvals on each device. Per device')} · ${minimum}–128</p>
    <label>${t('Поиск по адресу','Find an address')}<input id="care-route-filter" type="search" dir="ltr"></label>
    <div id="care-route-options" class="care-routes"></div>
    <div class="actions">${actionButton('care-route-prev',t('Назад','Back'))}${actionButton('care-route-next',t('Далее','Next'))}
    ${actionButton('care-route-page',t('Отметить страницу','Select page'))}${actionButton('care-route-none',t('Снять выбор на этом узле','Clear this device'))}</div>
    <p role="status" id="care-route-count"></p>
    <div class="actions">${actionButton('care-route-review',t('Перепроверить выбранные','Recheck selected'),'primary')}${actionButton('care-route-back',uiText('Отмена'))}</div></div>`);
   const run=$('#care-route-review'),filter=$('#care-route-filter'),prev=$('#care-route-prev'),next=$('#care-route-next');
   const node=$('#care-route-node'),pick=$('#care-route-page'),clear=$('#care-route-none');
   let offset=0,group=groups[0],page=[];
   const status=()=>{
    const ready=groups.filter(g=>g.selected.size>=minimum&&g.selected.size<=128).length;
    run.disabled=ready!==groups.length;
    const selected=group.selected;
    $('#care-route-count').textContent=t('Выбрано','Selected')+' · '+selected.size+
     (original?' · '+t('Устройств готово','Devices ready')+' '+ready+'/'+groups.length:'');
    for(const input of $$('[data-care-address]',dialog))input.disabled=!input.checked&&selected.size>=128;
    const extra=page.filter(s=>!selected.has(s)).length;
    pick.disabled=!extra||selected.size+extra>128;
    clear.disabled=!selected.size;
   };
   const show=()=>{
    const rows=group.row.removed.filter(s=>s.includes(filter.value.trim().toLowerCase()));
    const selected=group.selected;
    page=rows.slice(offset,offset+32);
    $('#care-route-options').innerHTML=page.map((s,i)=>`<label class="check-row"><input type="checkbox" data-care-address="${i}" ${selected.has(s)?'checked':''}><bdi>${E(s)}</bdi></label>`).join('')||t('Нет адресов','No addresses');
    for(const input of $$('[data-care-address]',dialog))input.onchange=()=>{
     const route=page[+input.dataset.careAddress];
     if(input.checked)selected.add(route);else selected.delete(route);
     status();
    };
    prev.disabled=!offset;next.disabled=offset+32>=rows.length;status();
   };
   if(node)node.onchange=()=>{group=groups[Number(node.value)];offset=0;filter.value='';show()};
   pick.onclick=()=>{if(!pick.disabled){for(const s of page)group.selected.add(s);show()}};
   clear.onclick=()=>{group.selected.clear();show()};
   prev.onclick=()=>{offset-=32;show()};next.onclick=()=>{offset+=32;show()};
   filter.oninput=()=>{offset=0;show()};show();
   $('#care-route-back').onclick=()=>original?reviewCareBatch(job,args,original):reviewCare(job,args);
   run.onclick=()=>{
    if(run.disabled)return;
    if(original){
     const narrow={...args,careSelection:Object.fromEntries(groups.map(g=>[g.row.id,[...g.selected]]))};
     void careRequest('carePreview',narrow,result=>reviewCareBatch(result,narrow,original));
    }else{
     const narrow={...args,careRoutes:[...group.selected]};
     void careRequest('carePreview',narrow,result=>reviewCare(result,narrow));
    }
   };
  }
  function reviewCareBatch(batch,args,original=batch){
   const jobs=batch.jobs;
   if(!batch.expect||!Array.isArray(jobs)||jobs.length!==args.careNodes.length||jobs.some((job,i)=>job.id!==args.careNodes[i]||!job.removed?.length))throw Error(t('Список изменился. Проверьте узлы ещё раз.','Device list changed. Check again.'));
   if(args.careSelection&&jobs.some(job=>{
    const chosen=new Set(args.careSelection[job.id]);
    return job.selected!==true||job.removed.length!==chosen.size||job.removed.some(route=>!chosen.delete(route));
   }))throw Error(t('Состав одобрений изменился. Проверьте узлы ещё раз.','Approval selection changed. Review the devices again.'));
   openEditor(t('Групповая очистка','Group cleanup'),`<div class="admin-care">
    <strong>${t('Устройств','Devices')} · ${jobs.length} · ${t('Одобрений к снятию','Approvals to remove')} · ${E(batch.total)}</strong>
    ${original.jobs.some(j=>j.removed.length>(args.careWeeks||1))?actionButton('care-batch-select',t('Выбрать адреса по устройствам','Select addresses by device')):''}
    ${jobs.map(j=>careSummary(j)+`<small>${t('Одобрения до и после','Approvals before and after')} · ${E(j.beforeCount)} → ${E(j.afterCount)}</small>`).join('')}
    <p class="note warn">${t('Перед сохранением панель перепроверит все узлы. Через 7 дней начнётся снятие перечисленных одобрений. Каждое задание можно отменить отдельно. Для восстановления нужно заново объявить адреса.','Every device is rechecked before scheduling. Removal starts in 7 days. Each task can be cancelled separately. Restoring requires re-advertisement.')}</p>
    <label class="check-row"><input id="care-batch-confirm" type="checkbox"><span>${t('Разрешаю все перечисленные этапы и хранение зашифрованного токена на роутере до завершения заданий. Выход из браузера их не отменит.','Allow all listed batches and storage of the encrypted token on the router until completion. Signing out will not cancel them.')}</span></label>
    <div class="dialog-actions">${actionButton('care-batch-apply',t('Запланировать','Schedule'),'primary')}${actionButton('care-cancel',uiText('Отмена'))}</div></div>`);
   if($('#care-batch-select'))$('#care-batch-select').onclick=()=>selectCareRoutes(batch,args,original);
   const agree=$('#care-batch-confirm'),apply=$('#care-batch-apply');
   apply.disabled=true;
   agree.onchange=()=>apply.disabled=!agree.checked;
   $('#care-cancel').onclick=()=>dialog.close();
   apply.onclick=()=>agree.checked&&void careRequest('careEnable',{...args,expect:batch.expect,careConsent:true},showCare);
  }
  function reviewCare(job,args){
   const windowed=job.kind==='window';
   const direct=windowed&&args.pair,periodic=job.kind==='periodic';
   openEditor(t('Проверьте задание','Review task'),`<div class="admin-care">${careSummary(job)}
    ${!windowed&&job.removed.length>1?actionButton('care-select',t('Выбрать часть адресов','Select specific addresses')):''}
    <p class="note warn">${windowed?(direct?t('Разрешение действует в одну сторону и только на указанный порт. После отзыва останется доступ по другим правилам. ','Access applies in one direction on the selected port only. Other rules remain in effect after revocation. '):t('Устройства первой группы получат доступ ко всем портам второй. ','The first group gains access to all ports in the second. '))+t('Закрытие выполняет этот роутер. Срок может сдвинуться из-за очереди заданий или задержки ответа сервера. Если роутер или сервер недоступен, изменились правила, адреса, пароль или токен, доступ может остаться открытым. Проверьте и закройте его вручную.','This router closes access. Queued tasks or server latency can delay revocation. Outages, policy, address, password or token changes can leave access open. Verify and revoke manually.'):
      periodic?t('Каждые 7 дней будет снята следующая партия одобрений. Новые адреса не добавятся. При изменении набора или политики следующие этапы отменятся. Для возврата потребуется повторное объявление адресов.','Every 7 days one batch of approvals will be removed. New addresses are excluded. A change to the set or policy stops later batches. Restoring requires re-advertisement.'):
      t('Через 7 дней панель автоматически снимет только перечисленные одобрения, если они всё ещё не используются. Для возврата понадобится повторное объявление адресов.','After 7 days the panel automatically removes only these approvals if still unused. To restore, the device must advertise these addresses again.')}</p>
    ${periodic?`<label class="check-row"><input type="checkbox" id="care-consent"><span>${t('Разрешаю каждую еженедельную партию из этого списка.','Authorize every weekly batch listed above.')}</span></label>`:''}
    <label class="check-row"><input type="checkbox" id="care-confirm"><span>${t('Разрешаю задание и хранение зашифрованного API-токена на этом роутере до завершения задания. Выход из браузера его не отменяет.','Allow this task and encrypted API token storage on this router until completion. Signing out will not cancel it.')}</span></label>
    <div class="dialog-actions">${actionButton('care-arm',t('Запланировать','Schedule'),'primary')}${actionButton('care-cancel',uiText('Отмена'))}</div></div>`);
   if($('#care-select'))$('#care-select').onclick=()=>selectCareRoutes(job,args);
   const arm=$('#care-arm');arm.disabled=true;
   const authorized=()=>$('#care-confirm').checked&&(!periodic||$('#care-consent').checked);
   $('#care-confirm').onchange=()=>arm.disabled=!authorized();
   if(periodic)$('#care-consent').onchange=$('#care-confirm').onchange;
   $('#care-cancel').onclick=()=>dialog.close();
   arm.onclick=()=>authorized()&&void careRequest(direct?'peerSchedule':windowed?'roomSchedule':'careEnable',{...args,expect:job.expect,...(periodic?{careConsent:true}:{}),...(direct?{clientTime:Math.floor(Date.now()/1000)}:{})},careStatus);
  }
  function schedulePeer(p){
   if(p!==policy||p.draft!==p.policy||policyBusy()||owner.role!=='owner'||p.mode!=='database')return;
   const devices=state.devices.filter(d=>d.authorized&&!d.expired&&d.ips.length);
   if(devices.length<2)return policyFeedback(t('Нужны два подтверждённых устройства.','Two approved devices are required.'),true);
   const name=d=>deviceName(d)+' · '+d.ips.join(', ');
   const start=new Date(Date.now()+10*60000);
   const local=new Date(start.getTime()-start.getTimezoneOffset()*60000).toISOString().slice(0,16);
   openEditor(peerTitle,`<div class="admin-care">
    <p>${t('Разрешите одному устройству подключаться к порту другого на заданное время. Остальные правила сохраняются.','Allow one device to connect to a port on another device for a limited time. Existing rules remain unchanged.')}</p>
    <label>${t('Откуда','From')}<select id="peer-from">${devices.map(d=>`<option value="${E(d.id)}">${E(name(d))}</option>`).join('')}</select></label>
    <label>${t('Куда','To')}<select id="peer-to"></select></label>
    <label>${t('Протокол','Protocol')}<select id="peer-protocol"><option value="tcp">TCP</option><option value="udp">UDP</option></select></label>
    <label>${t('Порт назначения','Destination port')}<input id="peer-port" type="number" inputmode="numeric" min="1" max="65535" required placeholder="443"></label>
    <label>${t('Начало по местному времени','Start in local time')}<input id="peer-at" type="datetime-local" value="${local}" required></label>
    <label>${t('Длительность, мин','Duration in minutes')}<input id="peer-duration" type="number" min="5" max="1440" value="60" required></label>
    <p class="muted small">${t('Начало через 1 минуту — 30 дней. Длительность от 5 минут до 24 часов. Если доступ уже открыт для всех, сначала ограничьте его в правилах.','Start 1 minute to 30 days from now. Duration from 5 minutes to 24 hours. If access is open to everyone, restrict it in the policy first.')}</p>
    ${actionButton('peer-preview',t('Проверить доступ','Check access'),'primary')}</div>`);
   const src=$('#peer-from'),dst=$('#peer-to');
   src.onchange=()=>{
    dst.replaceChildren(...devices.filter(d=>d.id!==src.value).map(d=>new Option(name(d),d.id)));
    dst.dispatchEvent(new Event('change',{bubbles:true}));
   };
   src.onchange();
   $('#peer-preview').onclick=()=>{
    const port=$('#peer-port'),at=$('#peer-at'),duration=$('#peer-duration');
    if(!port.reportValidity()||!at.reportValidity()||!duration.reportValidity()||p!==policy||p.draft!==p.policy)return;
    const ips=id=>[...devices.find(d=>d.id===id).ips].sort();
    const pair={from:src.value,to:dst.value,fromIPs:ips(src.value),toIPs:ips(dst.value),protocol:$('#peer-protocol').value,port:Number(port.value)};
    const args={pair,minutes:Number(duration.value),startAt:Math.floor(new Date(at.value).getTime()/1000),revision:p.revision,clientTime:Math.floor(Date.now()/1000)};
    void careRequest('peerPreview',args,j=>reviewCare(j,args));
   };
  }
  function scheduleRoom(plan,revision){
   const options=plan.groups.map((g,i)=>`<option value="${i}">${E(g)}</option>`).join('');
   const start=new Date(Date.now()+10*60000);
   const local=new Date(start.getTime()-start.getTimezoneOffset()*60000).toISOString().slice(0,16);
   openEditor(t('Временный доступ между группами','Temporary group access'),`<div class="admin-care">
    <label>${t('Откуда','From')}<select id="window-from">${options}</select></label>
    <label>${t('Куда','To')}<select id="window-to"></select></label>
    <label>${t('Начало по местному времени','Start in local time')}<input id="window-at" type="datetime-local" value="${local}"></label>
    <label>${t('Длительность, мин','Duration in minutes')}<input id="window-duration" type="number" min="5" max="1440" value="60"></label>
    <p class="muted small">${t('Начало через 1 минуту — 30 дней. Длительность от 5 минут до 24 часов.','Start 1 minute to 30 days from now. Duration from 5 minutes to 24 hours.')}</p>
    ${actionButton('window-preview',t('Проверить доступ','Check access'),'primary')}</div>`);
   const src=$('#window-from'),dst=$('#window-to'),button=$('#window-preview');
   src.onchange=()=>{
    const from=Number(src.value);
    dst.replaceChildren(...plan.groups.flatMap((name,i)=>i===from||plan.allow[from].includes(i)?[]:[new Option(name,String(i))]));
    button.disabled=dst.disabled=!dst.options.length;
    dst.dispatchEvent(new Event('change',{bubbles:true}));
   };
   src.onchange();
   button.onclick=()=>{
    const at=$('#window-at'),duration=$('#window-duration');
    at.required=duration.required=true;
    if(!at.reportValidity()||!duration.reportValidity()||!dst.value)return;
    const args={fromRoom:Number(src.value),toRoom:Number(dst.value),minutes:Number(duration.value),startAt:Math.floor(new Date(at.value).getTime()/1000),revision};
    void careRequest('roomPreview',args,j=>reviewCare(j,args));
   };
  }
  function inviteUser(user){
   const heading=t('Одноразовое приглашение','One-use invitation');
   openEditor(heading,`<div class="admin-care"><h3>${E(user.name)}</h3>
    <p>${t('Ключ позволит одному устройству войти от имени пользователя. Срок относится к регистрации, доступ зарегистрированного устройства продолжится. Настройки подтверждения устройств определяет Headscale.','One device may join as this user. Expiry applies to enrollment only. Joined devices stay enrolled. Headscale controls device approval.')}</p>
    <label>${t('Срок ключа, мин','Key lifetime in minutes')}<select id="invite-lifetime"><option>5</option><option selected>15</option><option>60</option></select></label>
    <label class="check-row"><input type="checkbox" id="invite-ephemeral"><span>${t('Временное устройство','Ephemeral device')}</span></label>
    <p class="muted small">${t('Если включено, Headscale удалит новый узел после периода без подключения. Время ожидания задаётся на сервере. Пока устройство в сети, оно не удаляется.','If selected, Headscale removes the new node after the offline period configured on the server. Connected nodes are not removed.')}</p>
    ${actionButton('invite-create',t('Создать ключ','Create key'),'primary')}</div>`);
   $('#invite-create').onclick=()=>void careRequest('invite',{userId:user.id,previousName:user.name,minutes:Number($('#invite-lifetime').value),ephemeral:$('#invite-ephemeral').checked},key=>{
    openEditor(heading,`<div class="admin-care">
     <p>${E(user.name)} · ${t('Действует до','Valid until')} ${E(careTime(key.expiry))}</p>
     ${key.ephemeral?`<p class="note warn">${t('Временное устройство. После автоматического удаления понадобится новый ключ.','Ephemeral device. A new key will be needed after automatic removal.')}</p>`:''}
     <p>${t('Ключ показан один раз. Передайте его только получателю. После регистрации отзыв ключа не отключит устройство.','Shown once. Share only with the recipient. Revoking the key after enrollment will not disconnect the device.')}</p>
     <label>${t('Ключ регистрации','Enrollment key')}<input id="invite-key" readonly autocomplete="off" spellcheck="false" dir="ltr"></label>
     <div class="dialog-actions">${actionButton('invite-copy',t('Скопировать','Copy'),'primary')}${actionButton('invite-revoke',t('Отозвать ключ','Revoke key'),'danger')}</div></div>`);
    const input=$('#invite-key'),copy=$('#invite-copy'),id=key.id,expect=key.expect;
    input.value=key.key;key.key='';
    copy.onclick=async()=>{
     input.select();
     try{
      if(window.isSecureContext&&navigator.clipboard?.writeText)await navigator.clipboard.writeText(input.value);
      else if(!document.execCommand('copy'))throw Error();
      copy.textContent=t('Скопировано','Copied');
     }catch{input.select();copy.textContent=t('Скопируйте вручную','Copy manually')}
    };
    $('#invite-revoke').onclick=()=>void careRequest('inviteRevoke',{id,userId:user.id,expect},()=>{
     openEditor(heading,`<p>${t('Ключ отозван.','Key revoked.')}</p>`);
    });
   });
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
    owner.role==='owner'?t('Для управления ролями и доступом откройте «Доступ и безопасность».','Manage roles and status under Access and security.'):t('Пользователи Tailscale доступны для просмотра. Изменяйте их в консоли Tailscale.','Tailscale accounts are read-only here. Manage them in the Tailscale console.');
   const info=!local?readOnly:count?t('Удаление недоступно, пока у пользователя есть устройства.','This user cannot be deleted while they own devices.'):
    state.users.length<2?t('Последнего пользователя удалить нельзя.','The last user cannot be deleted.'):'';
   openEditor(user.name||user.displayName||user.id,pairs(fields)+
    `<h3>${devicesLabel} <span class="pill">${E(count)}</span></h3>${list}
     ${info?`<p class="muted small">${info}</p>`:''}
     ${local?`<div class="dialog-actions">${actionButton('admin-user-edit',t('Изменить профиль','Edit profile'),'primary')}
       ${owner.role==='owner'?actionButton('admin-invite',t('Пригласить устройство','Invite device')):''}
       ${actionButton('admin-user-delete',t('Удалить пользователя','Delete user'),'danger')}</div>`:''}`);
   for(const button of $$('[data-owner-node]',dialog))button.onclick=()=>details(linked[Number(button.dataset.ownerNode)]);
   if(local){
    if($('#admin-invite'))$('#admin-invite').onclick=()=>inviteUser(user);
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
   const overlaps=new Set((node.overlapApprovals||[]).map(i=>node.approved[i]));
   const toggles=[];
   if(all.some(exitRoute))toggles.push({title:'Exit Node',items:exitRoutes,offered:exitRoutes.some(r=>advertised.has(r))});
   for(const cidr of all.filter(r=>!exitRoute(r)))toggles.push({title:cidr,items:[cidr],offered:advertised.has(cidr)});
   for(const row of toggles)row.active=row.items.every(r=>approved.has(r));
   const size=48;
   function bind(){
    const filter=$('#admin-route-filter'),box=$('#admin-choices'),back=$('#admin-route-back'),next=$('#admin-route-next');
    let rows=toggles,offset=0;
    function render(){
     const end=Math.min(offset+size,rows.length);
     box.innerHTML=rows.length?rows.slice(offset,end).map(({title,items,offered,active},i)=>{
      const hint=overlaps.has(title)?t('Маска отличается от объявления. Сверьте обе сети.','Different prefix length. Compare both networks.'):
       !offered?t('Сейчас не объявляется','Not advertised now'):items.length===2?t('Весь интернет через это устройство','All Internet traffic via this device'):'';
      return `<label class="check-row"><input type="checkbox" data-choice="${i}" ${active?'checked':''}><span>${E(title)}${hint?`<small>${hint}</small>`:''}</span></label>`;
     }).join(''):`<p class="muted">${t('Совпадений нет','No matches')}</p>`;
     box.scrollTop=0;
     for(const el of $$('input',box)){
      const row=rows[offset+Number(el.dataset.choice)];
      el.onchange=()=>{row.active=el.checked};
     }
     if(back){
      back.disabled=!offset;next.disabled=end>=rows.length;
      $('#admin-route-page').textContent=rows.length?`${offset+1}–${end} / ${rows.length}`:'0';
     }
    }
    if(filter)filter.oninput=()=>{
     const search=filter.value.trim().toLowerCase();
     rows=search?toggles.filter(row=>row.title.toLowerCase().includes(search)):toggles;
     offset=0;render();
    };
    if(back){
     back.onclick=()=>{offset-=size;render();if(back.disabled)next.focus()};
     next.onclick=()=>{offset+=size;render();if(next.disabled)back.focus()};
    }
    render();
   }
   return {
    html:`<p>${t('Отметьте разрешённые маршруты. Если отключить подсеть, доступ через этот узел может прерваться.','Select the routes to allow. Disabling a subnet may interrupt access through this device.')}</p>
     ${toggles.length>8?`<input type="search" id="admin-route-filter" autocomplete="off" placeholder="${t('Найти адрес','Find address')}" aria-label="${t('Найти адрес','Find address')}">`:''}
     <div id="admin-choices"></div>
     ${toggles.length>size?`<div class="actions">${actionButton('admin-route-back',t('Назад','Back'))}<span role="status" id="admin-route-page"></span>${actionButton('admin-route-next',t('Далее','Next'))}</div>`:''}`,
    bind,selected:()=>toggles.filter(row=>row.active).flatMap(row=>row.items)
   };
  }
  const moveTitle=t('Перенести устройство','Move device');
  function moveDevice(){
   if(!connected()||flight||stale||owner.role!=='owner'||login.provider!=='headscale')return;
   const targets=profiles().filter(v=>v.provider==='headscale'&&v.control===activeControl()&&v.server!==login.server);
   if(!targets.length){
    openEditor(moveTitle,`<p>${t('Сначала войдите на второй сервер Headscale в этой панели и сохраните его токен. Затем вернитесь к исходному серверу и откройте мастер.','First connect to a second Headscale server in this panel and save its token. Return to the source server and open the wizard.')}</p>`);
    return;
   }
   openEditor(moveTitle,`<form id="admin-move-form" autocomplete="off">
    <p>${t('Текущий сервер','Current server')} · <bdi>${E(login.server)}</bdi></p>
    <label>${t('Устройство','Device')}<select id="admin-move-node" required><option value="">${t('Выберите устройство','Select device')}</option>
     ${state.devices.map((d,i)=>`<option value="${i}">${E(deviceName(d))} · ${E(d.ips[0]||d.id)}</option>`).join('')}</select></label>
    <label>${t('Новый сервер Headscale','New Headscale server')}<select id="admin-move-target" required><option value="">${t('Выберите сервер','Select server')}</option>
     ${targets.map((v,i)=>`<option value="${i}">${E(v.server)}</option>`).join('')}</select></label>
    <p class="note warn">${t('Потребуется новый вход на самом устройстве. Сохраните независимый доступ к нему. Запись и права в прежней сети останутся без изменений. Теги, маршруты и разрешения не переносятся.','The device must sign in again. Keep an independent way to reach it. Its old registration and permissions remain intact. Tags, routes and permissions are not copied.')}</p>
    <label class="check-row"><input id="admin-move-check" type="checkbox" required><span>${t('Я сверил адрес нового сервера','I verified the new server address')}</span></label>
    <div class="dialog-actions"><button type="submit" class="primary">${t('Проверить сервер','Check server')}</button>${actionButton('admin-cancel',uiText('Отмена'))}</div></form>`);
   const form=$('#admin-move-form'),curr=dialog;
   for(const select of $$('select',form))select.onchange=()=>{$('#admin-move-check').checked=false};
   $('#admin-cancel').onclick=()=>curr.close();
   form.onsubmit=async e=>{
    e.preventDefault();
    if(flight||!connected()||stale||!form.checkValidity())return;
    const node=state.devices[Number($('#admin-move-node').value)],target=targets[Number($('#admin-move-target').value)];
    if(!node||!target)return;
    lockEditor();
    try{
     const result=await send('list',{},target);
     if(!connected()||dialog!==curr||!curr.open)return;
     if(!Array.isArray(result?.users)||!result.users.length||!Array.isArray(result.devices))throw Error(t('Проверьте список пользователей и устройств на новом сервере. Сначала нужен владелец устройства.','Check users and devices on the new server. Create a user there first.'));
     const move={node,target,users:result.users,before:new Set(result.devices.map(d=>d.id))};
     startAction('register',null,move);
    }catch(error){
     if(!connected()||dialog!==curr)return;
     moveDevice();$('#admin-editor-error').textContent=error.message;
    }
   };
  }
  function moveSummary(move){
   return pairs([[t('Устройство','Device'),E(deviceName(move.node))+' · '+E(move.node.ips[0]||move.node.id)],
    [t('Текущая сеть','Current network'),E(login.server)],[t('Новая сеть','New network'),E(move.target.server)]]);
  }
  async function checkMove(move,accepted){
   if(!connected()||flight||owner.role!=='owner')return;
   const curr=dialog;
   const result=text=>{
    openEditor(moveTitle,moveSummary(move)+`<p>${accepted?t('Новый сервер принял регистрацию.','The new server accepted registration.'):t('Ответ о регистрации не получен. Проверьте список до повторной попытки.','Registration was not confirmed. Check the list before trying again.')}</p>
     <div id="admin-move-result" role="status">${text}</div>
     <div class="dialog-actions">${actionButton('admin-move-recheck',t('Проверить ещё раз','Check again'),'primary')}${actionButton('admin-cancel',uiText('Закрыть'))}</div>`);
    $('#admin-move-recheck').onclick=()=>checkMove(move,accepted);
    $('#admin-cancel').onclick=()=>curr.close();
   };
   lockEditor();
   try{
    const next=await send('list',{},move.target);
    if(!connected()||dialog!==curr||!curr.open)return;
    if(!Array.isArray(next?.devices))throw Error();
    // Registration returns no node ID. Do not equate the selected source
    // with an existing namesake, an unrelated join or a repeated owner ID.
    const host=d=>(d.hostname||d.name||'').trim().toLowerCase();
    const candidates=next.devices.filter(d=>d.id&&!move.before.has(d.id)&&d.userId===move.userId&&host(d)&&host(d)===host(move.node));
    if(candidates.length!==1){
     result(`<p class="note warn">${t('Не удалось однозначно определить новую запись по имени хоста и владельцу. Вернитесь в клиент, затем сверьте устройство и адрес на новом сервере.','A unique new record could not be matched by hostname and owner. Return to the client and compare its device and address on the new server.')}</p>`);
     return;
    }
    const node=candidates[0],addresses=Array.isArray(node.ips)?node.ips:[];
    const allowed=node.authorized===true&&!node.expired&&!(Date.parse(node.expiry)>0&&Date.parse(node.expiry)<=Date.now());
    const present=allowed&&node.online===true&&addresses.length>0;
    result(pairs([[t('Новая запись','New record'),E(deviceName(node))+' · '+E(node.id)],
     [t('Адрес в новой сети','New address'),addresses.map(E).join('<br>')||'—'],
     [t('Владелец','Owner'),E(node.user||move.userId)],
     [t('Допуск к сети','Network admission'),allowed?t('Разрешено','Allowed'):t('Не подтверждён','Unconfirmed')],
     [t('Подключение','Connection'),node.online?t('В сети','Online'):t('Не в сети','Offline')]])+
     `<p class="${present?'':'note warn'}">${present?t('Сверьте новый IP на устройстве и откройте нужный ресурс. Доступ к отдельным сервисам зависит от правил новой сети.','Compare the new IP on the device and open the intended resource. Individual services depend on the new network policy.'):t('Вернитесь в клиент. Проверьте подключение, допуск и срок ключа на новом сервере.','Return to the client. Check its connection, admission and key expiry on the new server.')}</p>`);
   }catch{
    if(connected()&&dialog===curr&&curr.open)result(`<p class="note warn">${t('Не удалось проверить новый сервер. Сверьте сохранённый профиль и повторите проверку.','Unable to check the destination. Review the saved profile and check again.')}</p>`);
   }
  }
  function startAction(action,node,move=null){
   if(!connected()||flight||stale)return;
   const hs=login.provider==='headscale',user=action==='createUser';
   const request=node?{id:node.id,revision:node.revision,previousName:node.name}:{};
   const description=move?moveSummary(move):node?`<p><strong>${E(deviceName(node))}</strong> · ${E(node.ips[0]||node.id)}</p>`:'';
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
    heading=move?moveTitle:t('Зарегистрировать устройство','Register device');
    body=`${move?`<p>${t('На выбранном устройстве добавьте новый профиль или выберите другой сервер входа. Укажите адрес новой сети, начните вход и проверьте домен страницы регистрации. Используйте только свежий код с этого устройства.','On the selected device, add a profile or choose another login server. Enter the new network address, start sign-in and verify the registration page domain. Use only a fresh code from this device.')}</p>`:''}
     <p>${t('Введите код hskey-authreq-… со страницы регистрации и выберите владельца.','Enter the hskey-authreq-… code from the registration screen, then select the owner.')}</p>
     <label>${t('Владелец','Owner')}<select id="admin-owner" required><option value="">${t('Выберите пользователя','Select a user')}</option>${(move?move.users:state.users).map(u=>`<option value="${E(u.id)}">${E(userName(u))} · ${E(u.id)}</option>`).join('')}</select></label>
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
   routes?.bind();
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
    if(move)move.userId=request.userId;
    review(action,request,heading,body,false,move);
   };
  }
  function review(action,request,heading,body,danger=false,move=null){
   const submitLabel=danger?t('Подтвердить','Confirm'):uiText('Применить');
   openEditor(heading,`<p class="muted">${E(move?move.target.server:login.server)}</p>${body}
    <div class="dialog-actions">${actionButton('admin-apply',submitLabel,danger?'danger':'primary')}${actionButton('admin-cancel',uiText('Отмена'))}</div>`);
   $('#admin-cancel').onclick=()=>dialog.close();
   $('#admin-cancel').focus();
   $('#admin-apply').onclick=async()=>{
    if(!connected()||flight||stale)return;
    const curr=dialog;
    lockEditor();
    try{
     const result=await send(action,request,move?.target);
     if(!connected()||dialog!==curr)return;
     if(move){request.authId='';await checkMove(move,result?.ok===true);return}
     if(result?.ok!==true)throw Error(t('Результат операции неизвестен. Обновите список.','Operation result unknown. Refresh the list.'));
     curr.close();
     section=['createUser','updateUser','deleteUser'].includes(action)?'users':'devices';query='';
     await refreshList(true);
    }catch(error){
     if(!connected()||dialog!==curr)return;
     // A network failure can occur after a mutation succeeds. No automatic replay.
     if(move){request.authId='';await checkMove(move,false);return}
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
 return {view,bind,reset,accessNotice,watchNotice,policyTree,canCompare:()=>!!timelineProfile(),timelineNodes,knownServer:host=>profiles().some(p=>new URL(p.server).hostname===host)||activeControl()==='https://'+host};
})();

// Export remains local. The optional deployment endpoint accepts a typed plan only.
const deploymentPanel=(()=>{
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const hsImage='docker.io/headscale/headscale:0.29.9@sha256:283bc78297214ae91da36c90ac0ee71c81a98afc2d47e0f4bd1eecde049ae1c8';
 const betaImage='docker.io/headscale/headscale:0.30.0-beta.1@sha256:0262ab94c6fc367abbc71781f2c28258357ffb939ea1c9d028ef14a7a5738151';
 const sshImage='docker.io/tailscale/tsrecorder:stable@sha256:2d141b9088627d111bcae66c500d4e1afea46715f3dd40c007d1d8353a4afcc3';
 const authorized=()=>session.authenticated&&session.role==='owner'&&page==='admin';
 const node=()=>$('#deployment-panel');
 function view(){
  if(!authorized())return '';
  return `<details id="deployment-panel">
   <summary>${t('Подготовка сервера Headscale и записи SSH','Prepare a Headscale server or SSH recorder')}</summary>
   <p class="muted">${t('Мастер формирует файлы в браузере. Для запуска Headscale на VPS требуется отдельное подтверждение.','The wizard generates files locally. Starting Headscale on a VPS requires a separate confirmation.')}</p>
   <form id="deploy-form" autocomplete="off">
    <div class="deploy-fields"><label>${t('Сценарий','Deployment')}<select id="deploy-kind"><option value="headscale">${t('Отдельная сеть Headscale','Independent Headscale network')}</option><option value="manage">${t('Управление сервером Headscale','Manage Headscale server')}</option><option value="ssh">Tailscale SSH · tsrecorder</option></select></label>
    <label>${t('Имя проекта','Project name')}<input id="deploy-name" placeholder="office" maxlength="24" required autocapitalize="off" spellcheck="false"></label></div>
    <p class="muted small">${t('Начните с латинской буквы. Допускаются строчные буквы, цифры и дефисы. Выберите новое имя, чтобы не использовать чужие тома Docker.','Start with a letter. Use lowercase letters, digits and hyphens. Choose a new name to avoid reusing other Docker volumes.')}</p>
    <div id="deploy-headscale">
     <p id="deploy-quick-hint">${t('Для быстрого старта введите только домен и нажмите «Подготовить файлы». Если имя проекта пустое, панель предложит имя, порт и подсеть. Запуск на VPS подтверждается отдельно.','Enter just the domain and choose Prepare files. Leave the project name empty to suggest a name, port and subnet. Starting the VPS project requires separate confirmation.')}</p>
     <div class="deploy-fields">
      <label>${t('Версия Headscale','Headscale version')}<select id="deploy-version"><option value="beta">0.30.0-beta.1 · API v0</option><option value="stable">0.29.9 · API v1</option></select></label>
      <label>${t('Домен без https://','Domain without https://')}<input id="deploy-domain" placeholder="hs.example.org" maxlength="245" required autocapitalize="off" spellcheck="false"></label>
      <label>${t('Порт на 127.0.0.1','Port on 127.0.0.1')}<input id="deploy-port" type="number" min="1024" max="65535" step="1" value="18080" required></label>
      <label>${t('Номер подсети','Subnet number')}<input id="deploy-slot" type="number" min="1" max="8191" step="1" value="257" required></label>
      <output id="deploy-ranges" dir="ltr"></output>
     </div>
     <div class="actions">
      <button type="button" id="deploy-suggest">${t('Подобрать по домену','Suggest from domain')}</button>
      <button type="button" id="deploy-import">${t('Открыть файл плана','Open plan file')}</button>
      <input type="file" id="deploy-plan-file" accept=".json,application/json" hidden>
     </div>
     <small id="deploy-plan-note" role="status"></small>
     <p class="note warn">${t('Для управления из панели нужен API v0 в предварительной версии 0.30.0-beta.1. Стабильная 0.29.9 использует другой API. Мастер предназначен для нового проекта, исключите совпадения с действующей установкой.','Panel administration requires API v0 from preview release 0.30.0-beta.1. Stable 0.29.9 has a different API. This wizard is for new projects only. Avoid conflicts with existing installations.')}</p>
     <p>${t('Каждому серверу нужны свой домен, свободный порт, уникальный проект и отдельный план адресов. Доступ извне обеспечит действующий HTTPS-прокси на хосте.','Use a separate domain, free port, unique project and address plan for each server. A working HTTPS proxy on the host provides external access.')}</p>
    </div>
    <div id="deploy-ssh" hidden>
     <p class="note warn">${t('Tailscale оставил tsrecorder прежним пользователям до августа 2027 года. Для новых подключений предлагается Tailscale PAM. Проверьте доступность и предупредите участников о записи.','Tailscale has deprecated tsrecorder and plans to end support for existing customers in August 2027. New deployments should use Tailscale PAM. Verify eligibility and notify participants before recording.')}
      <a href="https://tailscale.com/docs/features/tailscale-ssh/tailscale-ssh-session-recording" target="_blank" rel="noopener noreferrer">${t('Документация','Documentation')}</a></p>
     <p>${t('Ключ с тегом регистратора задайте на хосте через TS_AUTHKEY при первом запуске. Вставлять его в панель не нужно.','Set TS_AUTHKEY on the host for the first start using a key tagged for your recorder. Keep it out of the panel.')}</p>
     <label class="check-row"><input type="checkbox" id="deploy-patch"><span>${t('Подготовить правку существующего правила SSH','Prepare a change to an existing SSH rule')}</span></label>
     <div id="deploy-patch-fields" hidden>
      <div class="deploy-fields"><label>${t('Тег регистратора','Recorder tag')}<input id="deploy-tag" value="tag:recorder" maxlength="67" autocapitalize="off" spellcheck="false" required></label>
       <label>${t('Номер правила, начиная с 1','Rule number, starting at 1')}<input id="deploy-index" type="number" value="1" min="1" max="4096" step="1" required></label></div>
      <label>${t('Правила сети HuJSON с разделами ssh и tagOwners','Tailnet HuJSON including ssh and tagOwners')}<textarea id="deploy-source" dir="ltr" spellcheck="false" autocapitalize="off" maxlength="262144" required></textarea></label>
      <label class="check-row"><input type="checkbox" id="deploy-enforce"><span>${t('При недоступности регистратора запрещать новые сеансы и прерывать текущие','Block new sessions and terminate active ones when recording is unavailable')}</span></label>
      <p class="muted">${t('По умолчанию сеанс продолжится без записи. Сохраните независимый способ входа до включения обязательной записи.','By default, sessions continue without recording. Keep an independent access method before enforcing recording.')}</p>
     </div>
    </div>
    <div class="actions"><button type="submit" class="primary" id="deploy-build">${t('Подготовить файлы','Prepare files')}</button>
      <button type="button" class="text-link" id="deploy-clear">${t('Очистить','Clear')}</button></div>
   </form>
   <p id="deploy-error" class="error" role="alert"></p>
   <div id="deploy-out" aria-live="polite"></div>
  </details>`;
 }
 function ranges(slot=Number($('#deploy-slot').value)){
  if(!Number.isInteger(slot)||slot<1||slot>8191)return null;
  return {slot,v4:`100.${64+Math.floor(slot/256)}.${slot%256}.0/24`,v6:`fd7a:115c:a1e0:${slot.toString(16)}::/64`};
 }
 function deployOnVPS(out,plan,save){
  const manage=$('#deploy-kind').value==='manage';
  const block=document.createElement('details');
  block.innerHTML=`<summary>${t('Запуск на VPS','Start on VPS')}</summary>
   <p>${t('Для нового проекта добавьте запись в plans.json службы tsk-deployer. Для управления укажите исходные параметры и нажмите «Проверить VPS». Нужен режим TSK_DEPLOY_MANAGE при первом запуске.','Allow new projects in the tsk-deployer plans.json. For management, enter the original project details and check the VPS. TSK_DEPLOY_MANAGE must be enabled at initial launch.')}</p>
   <div class="actions"><button type="button" id="deploy-plan">${t('Скачать запись для plans.json','Download plans.json entry')}</button></div>
   <form autocomplete="off">
    <div class="deploy-fields"><label>${t('Адрес службы HTTPS','Service HTTPS origin')}<input type="url" required name="base" maxlength="280" placeholder="https://deploy.example.org"></label>
    <label>${t('Пароль tsk-deployer','tsk-deployer password')}<input type="password" required name="secret" minlength="32" maxlength="128" autocomplete="new-password"></label></div>
    <p class="note warn">${t('Запуск создаст новый контейнер и том. Домен, HTTPS и права настраиваются отдельно.','Starting creates a new container and volume. Configure DNS, HTTPS and permissions separately.')}</p>
    <div class="actions"><button type="submit" id="deploy-check">${t('Проверить VPS','Check VPS')}</button>
    <button class="primary" type="button" id="deploy-launch" disabled>${t('Запустить сеть','Start network')}</button></div>
    <p role="status"></p><div id="deploy-controls" class="actions"></div>
   </form>`;
  out.prepend(block);
  const form=$('form',block),start=$('#deploy-launch',block),check=$('#deploy-check',block),status=$('[role=status]',block);
  const controls=$('#deploy-controls',block);
  if(manage){
   block.open=true;start.hidden=true;$('#deploy-plan',block).hidden=true;
   $('summary',block).textContent=t('Управление на VPS','VPS management');
   $('.note',form).textContent=t('Создание нового сервера отключено. Проверьте проект и сохраните независимый вход на VPS.','New server creation is disabled. Verify the project and keep independent VPS access.');
  }
  const captions={start:t('Включить сервер','Start server'),stop:t('Остановить сервер','Stop server'),restart:t('Перезапустить сервер','Restart server'),
   https:t('Подключить HTTPS','Enable HTTPS'),unpublish:t('Отключить сайт Caddy','Disable Caddy site')};
  let digest='',revision='',busy=false;
  const invalidate=()=>{digest=revision='';start.disabled=true;status.textContent='';controls.replaceChildren()};
  form.oninput=invalidate;
  $('#deploy-plan',block).onclick=()=>save(JSON.stringify([plan.spec],null,2)+'\n',plan.filename.replace('.yaml','.json'),'application/json');
  async function send(action){
   const launch=action==='launch',write=action!=='check';
   if(busy||!authorized()||!block.isConnected||!form.reportValidity()||launch&&manage)return;
   const base=form.elements.base.value.trim(),password=form.elements.secret.value;
   if(!/^https:\/\/[^/?#@\s]+\/?$/.test(base)){status.textContent=t('Укажите HTTPS-адрес службы без пути.','Enter an HTTPS origin without a path.');return}
   if(launch&&(!digest||!window.confirm(t('Создать отдельную сеть на VPS?','Create a separate network on this VPS?')+'\n'+base+'\n'+plan.summary)))return;
   if(write&&!launch){
    const warning=action==='https'?t('Домен станет доступен из интернета и попадёт в журнал прозрачности сертификатов. Проверьте DNS и порты 80/443.','The domain will be public and logged in certificate transparency. Verify DNS and ports 80/443.'):
     action==='start'?t('Будет использован существующий том.','Uses the existing volume.'):t('Возможно прерывание связи с сервером.','This may interrupt controller access.');
    if(!digest||!revision||!window.confirm(captions[action]+'?\n'+base+'\n'+plan.summary+'\n'+warning))return;
   }
   const q={base,password,plan:plan.spec,action,...(write?{digest,confirm:true}:{}),...(write&&!launch?{revision}:{})};
   invalidate();busy=true;check.disabled=true;form.inert=true;
   status.textContent=launch?t('Идёт запуск. Дождитесь проверки контейнера.','Starting and checking container health…'):t('Проверка…','Checking…');
   if(write)form.elements.secret.value='';
   try{
    const reply=await api('/api/headscale-deploy',q,AbortSignal.timeout(310000));
    if(!authorized()||!block.isConnected)return;
    if(!write&&reply.state==='ready'&&/^[a-f0-9]{64}$/.test(reply.digest)&&form.elements.base.value.trim()===base){
     if(manage){status.textContent=t('Управляемого проекта нет. Сверьте параметры.','No managed project found. Check the original plan.');return}
     digest=reply.digest;start.disabled=false;
     status.textContent=t('Проект разрешён. Имя и порт свободны.','Project approved. Name and port are available.');
    }else if(launch&&reply.state==='healthy'){
     status.textContent=t('Контейнер запущен. Подключите HTTPS и настройте права до регистрации устройств.','Container healthy. Set up HTTPS and permissions before enrolling devices.');
    }else if(['online','offline','pending'].includes(reply.state)&&/^[a-f0-9]{64}$/.test(reply.revision)&&/^[a-f0-9]{64}$/.test(reply.digest)){
     const online=reply.state==='online',off=reply.state==='offline',published=reply.proxy==='on';
     const message=online?t('Сервер работает','Server healthy'):off?t('Сервер остановлен','Server stopped'):t('Контейнер работает, готовность не подтверждена','Container running, health not confirmed');
     status.textContent=message+' · '+(published?(reply.verified?t('HTTPS проверен','HTTPS verified'):t('Сайт подключён. Проверьте HTTPS повторно после выпуска сертификата.','Site configured. Recheck HTTPS after certificate issuance.')):t('HTTPS через службу выключен','Managed HTTPS off'));
     if(write){status.textContent+=' '+t('Для следующего действия проверьте VPS ещё раз.','Check VPS again for the next action.');return}
     digest=reply.digest;revision=reply.revision;
     const actions=off?['start']:published?['restart']:['restart','stop'];
     if(published)actions.push('unpublish');else if(online&&reply.proxy==='off')actions.push('https');
     for(const name of actions){
      const b=document.createElement('button');b.type='button';b.id='deploy-'+name;b.textContent=captions[name];
      b.onclick=()=>send(name);controls.append(b);
     }
    }else if(reply.state==='changed'||reply.state==='proxy-error'){
     status.textContent=reply.state==='changed'?t('Состояние изменилось. Проверьте VPS ещё раз.','State changed. Check VPS again.'):t('Изменение сайта не подтверждено. Проверьте Caddy и каталог tsk-sites.','Site change not confirmed. Inspect Caddy and tsk-sites.');
    }else{
     status.textContent=reply.state==='occupied'?t('Проект, порт или том уже занят. Проверьте VPS.','Project, port or volume already in use. Inspect the VPS.'):t('Запуск не подтверждён. Проверьте Docker и каталог проекта на VPS.','Start was not confirmed. Inspect Docker and the project directory on the VPS.');
    }
   }catch{status.textContent=t('Проверьте службу, разрешение проекта и пароль. После обрыва проверьте состояние на VPS.','Check the service, approved plan and password. After interruption verify VPS state.')}
   finally{q.password='';busy=false;check.disabled=false;form.inert=false;if(!digest)form.elements.secret.value=''}
  }
  form.onsubmit=e=>{e.preventDefault();send('check')};
  start.onclick=()=>send('launch');
 }
 function projectPlan(){
  return {domain:$('#deploy-domain').value.trim().toLowerCase(),port:Number($('#deploy-port').value),slot:Number($('#deploy-slot').value),version:$('#deploy-version').value};
 }
 function headscale(name,spec=projectPlan()){
  const {domain:host,port,slot}=spec,subnet=ranges(slot);
  const labels=host.split('.');
  if(!subnet||!Number.isInteger(port)||port<1024||port>65535||host.length>245||labels.length<2||
    !labels.every(s=>/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(s))||!/[a-z]/.test(labels.at(-1))||
    /(?:^|\.)(?:localhost|local|internal|onion|invalid|ts\.net|tailscale\.com)$/.test(host)||/^(?:0x[a-f0-9]+|\d+)$/.test(labels.at(-1))||
    $('#deploy-kind').value!=='manage'&&networkAdmin.knownServer(host))throw Error(t('Укажите отдельный домен, свободный порт и номер подсети от 1 до 8191.','Use a separate domain, a free port, and a subnet number from 1 to 8191.'));
  const beta=spec.version==='beta',version=beta?'0.30.0-beta.1':'0.29.9';
  const project='tsk-hs-'+name+'-'+subnet.slot+(beta?'-v0':'-v1');
  const yaml=`name: ${project}
services:
  headscale:
    image: ${beta?betaImage:hsImage}
    restart: unless-stopped
    read_only: true
    security_opt: ["no-new-privileges:true"]
    tmpfs: ["/tmp", "/var/run/headscale"]
    ports: ["127.0.0.1:${port}:8080"]
    volumes: ["state:/var/lib/headscale"]
    networks: [control]
    configs:
      - source: instance
        target: /etc/headscale/config.yaml
    command: ["serve"]
    healthcheck:
      test: ${beta?'["CMD", "headscale", "debug", "health"]':'["CMD", "headscale", "health"]'}
      interval: 30s
      timeout: 5s
      retries: 3
networks:
  control: {}
volumes:
  state: {}
configs:
  instance:
    content: |
      server_url: "https://${host}"
      listen_addr: "0.0.0.0:8080"
      metrics_listen_addr: "127.0.0.1:9090"
      noise:
        private_key_path: /var/lib/headscale/noise_private.key
      prefixes:
        v4: "${subnet.v4}"
        v6: "${subnet.v6}"
        allocation: sequential
      derp:
        server:
          enabled: false
        urls: ["https://controlplane.tailscale.com/derpmap/default"]
      database:
        type: sqlite
        sqlite:
          path: /var/lib/headscale/db.sqlite
          write_ahead_log: true
      policy:
        mode: database
      dns:
        magic_dns: true
        base_domain: "nodes.${host}"
        override_local_dns: false
      unix_socket: /var/run/headscale/headscale.sock
      logtail:
        enabled: false
`;
  const filename=project+'.yaml',cmd='docker compose -f '+filename;
  return {filename,yaml,spec:{name,domain:host,slot:subnet.slot,port,version:beta?'beta':'stable'},summary:`Headscale ${version} · https://${host} → http://127.0.0.1:${port} · ${subnet.v4} · ${subnet.v6}`,
   steps:[
    t('Проверьте проект, том, порт и пересечения сетей на хосте. Каждый проект использует свою базу SQLite и ключи. Команды рассчитаны на Docker Compose 2.23.1 или новее.','Check project, volume, port and network conflicts on the host. Each project uses a separate SQLite database and keys. These commands require Docker Compose 2.23.1 or later.'),
    cmd+' config --quiet',cmd+' run --rm --no-deps headscale '+(beta?'check config':'configtest'),
    t('После успешной проверки настройте HTTPS на 443 с передачей Host, Connection и Upgrade для протокола Tailscale на указанный локальный адрес.','After validation, proxy HTTPS on port 443 to the indicated local address. Forward Host, Connection and Upgrade for the Tailscale protocol.'),
    cmd+' up -d','curl -fsS https://'+host+(beta?'/ready':'/health'),
    t('Настройте права до регистрации устройств. Для возврата остановите только новый проект и уберите его запись из прокси. Сохраните том с базой и ключами.','Set access rules before registering devices. For rollback, stop only this new project and remove its proxy entry. Retain the database and keys volume.'),
    cmd+' down'
   ]};
 }
 function recorderPatch(){
  const source=$('#deploy-source').value,index=Number($('#deploy-index').value)-1,tag=$('#deploy-tag').value.trim();
  if(source.length>262144||/(?:tskey-|hskey-|-----BEGIN [^-]+PRIVATE KEY)/i.test(source))throw Error(t('Уберите секреты и проверьте размер файла.','Remove secrets and check the file size.'));
  const doc=networkAdmin.policyTree(source).root.value;
  const r=doc.ssh?.[index];
  const unique=(obj,key)=>Object.keys(obj).filter(k=>k.toLowerCase()===key.toLowerCase()).length===1;
  if(!Number.isInteger(index)||index<0||index>=4096||!Array.isArray(doc.ssh)||!unique(doc,'ssh')||!r||!['accept','check'].includes(r.action)||
    !['src','dst','users'].every(k=>Array.isArray(r[k])&&r[k].length&&r[k].every(v=>typeof v==='string'&&v))||
    Object.keys(r).some(k=>!['src','dst','users','action','checkPeriod','acceptEnv'].includes(k))||
    ('checkPeriod' in r&&typeof r.checkPeriod!=='string')||('acceptEnv' in r&&(!Array.isArray(r.acceptEnv)||!r.acceptEnv.every(s=>typeof s==='string')))){
   throw Error(t('Нужно существующее правило SSH с действием accept или check, без ранее настроенной записи и нестандартных полей.','Select an existing accept or check rule with no recorder settings or custom fields.'));
  }
  if(!/^tag:[a-z][a-z0-9-]{0,62}$/.test(tag)||!unique(doc,'tagOwners')||!Array.isArray(doc.tagOwners?.[tag])||!doc.tagOwners[tag].length){
   throw Error(t('Выберите существующий тег с владельцем из tagOwners.','Choose an existing recorder tag with an owner in tagOwners.'));
  }
  const path='/ssh/'+index,changes=[{op:'test',path,value:r},{op:'add',path:path+'/recorder',value:[tag]}];
  if($('#deploy-enforce').checked)changes.push({op:'add',path:path+'/enforceRecorder',value:true});
  return JSON.stringify(changes,null,2)+'\n';
 }
 function recorder(name){
  const project='tsk-rec-'+name,filename=project+'.yaml',cmd='docker compose -f '+filename;
  const yaml=`name: ${project}
services:
  recorder:
    image: ${sshImage}
    restart: unless-stopped
    read_only: true
    security_opt: ["no-new-privileges:true"]
    tmpfs: ["/tmp"]
    environment:
      - TS_AUTHKEY
    volumes: ["archive:/data"]
    networks: [recording]
    command: ["/tsrecorder", "--hostname=${project}", "--dst=/data/recordings", "--statedir=/data/state"]
networks:
  recording: {}
volumes:
  archive: {}
`;
  const patch=$('#deploy-patch').checked?recorderPatch():'';
  return {filename,yaml,patch,summary:project+' · /data/recordings · /data/state',steps:[
   t('Проверьте, что имя проекта свободно. На Docker-хосте подготовьте одноразовый ключ с тегом регистратора через TS_AUTHKEY и ограничьте доступ к тому и службе Docker.','Check that the project name is free. On the Docker host supply a single-use tagged key via TS_AUTHKEY and restrict access to the volume and Docker daemon.'),
   cmd+' config --quiet',cmd+' up -d',
   t('После регистрации уберите ключ из окружения и пересоздайте контейнер с тем же томом. Убедитесь, что регистратор остаётся в сети.','After enrollment, clear the key from the environment, recreate the container with its original volume and check that the recorder stays online.'),
   'unset TS_AUTHKEY',cmd+' up -d --force-recreate',
   t('Проверяйте свободное место и доступ к записям. Чтобы отключить запись, сначала верните исходное правило SSH, затем остановите регистратор.','Monitor storage and access to recordings. To disable recording restore the original SSH rule before stopping the recorder.'),
   cmd+' down'
  ]};
 }
 // A standalone program for an operator at the Docker host. It cannot
 // access the admin API, install ACLs or send credentials to this panel.
 function localInstaller(plan){
  const recorder=!plan.spec,project=plan.filename.slice(0,-5);
  if(!/^tsk-(?:rec|hs)-[a-z0-9-]+$/.test(project))throw Error();
  // Never inherit a registration key on normal startups.
  const yaml=plan.yaml.replace('    environment:\n      - TS_AUTHKEY\n','');
  return String.raw`#!/usr/bin/env python3
# Generated by TailscaleKeen. Run on a trusted Linux Docker host with python3 -I.
# --check is read-only. Only --install creates a project. No ACL or firewall edits.
import getpass, os, re, secrets, signal, socket, stat, subprocess, sys, time, warnings
from pathlib import Path
PROJECT = ${JSON.stringify(project)}
SERVICE = ${recorder?'"recorder"':'"headscale"'}
CONFIG = ${JSON.stringify(yaml)}
PORT = ${plan.spec?.port||0}
HOME = Path('/opt') / PROJECT
FILE = HOME / 'compose.yaml'
BOOT = PROJECT+'-enroll'
ENV = {'PATH':'/usr/bin:/bin','HOME':'/root','COMPOSE_DISABLE_ENV_FILE':'1'}
DOCKER = ['/usr/bin/docker','--host=unix:///var/run/docker.sock']
COMPOSE = ['compose','--env-file','/dev/null','-p',PROJECT,'-f']
phase = 'preflight'

def require(ok):
    if not ok:
        raise ValueError()

def docker(*args, payload=b'', env=None, timeout=60):
    proc = subprocess.run(DOCKER+list(args), input=payload, cwd='/', timeout=timeout,
        env=env or ENV, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, check=True)
    return proc.stdout.decode().strip()

def compose(*args, **kwargs):
    return docker(*COMPOSE, str(FILE), *args, **kwargs)

def common():
    require(sys.platform=='linux' and os.geteuid()==0 and sys.version_info>=(3,9))
    os.umask(0o077)
    st = HOME.parent.lstat()
    require(stat.S_ISDIR(st.st_mode) and not st.st_mode & 0o022 and st.st_uid==0)
    docker('version','--format','{{.Server.Version}}')
    version = docker('compose','version','--short')
    m = re.match(r'^v?(\d+)\.(\d+)\.(\d+)', version)
    require(m and tuple(map(int,m.groups()))>=(2,23,1))
    docker(*COMPOSE, '-', 'config','--quiet',payload=CONFIG.encode())

def preflight():
    require(not os.path.lexists(HOME))
    require(not docker('ps','-aq','--filter','label=com.docker.compose.project='+PROJECT))
    require(not docker('ps','-aq','--filter','name=^/'+BOOT+'$'))
    for resource, suffix in (('volume',${recorder?'"archive"':'"state"'}),('network',${recorder?'"recording"':'"control"'})):
        require(not docker(resource,'ls','-q','--filter','name=^'+PROJECT+'_'+suffix+'$'))
    if PORT:
        with socket.socket() as sock:
            sock.bind(('127.0.0.1', PORT))

def existing():
    for path in (HOME,FILE):
        st = path.lstat()
        require(st.st_uid==0 and not st.st_mode & 0o077)
        require(stat.S_ISDIR(st.st_mode) if path==HOME else stat.S_ISREG(st.st_mode))
    require(FILE.read_bytes()==CONFIG.encode())

def running(cid):
    require(re.fullmatch('[a-f0-9]{64}',cid))
    require(docker('inspect','--format','{{.State.Running}} {{.RestartCount}}',cid)=='true 0')

def inspect_service():
    cid = compose('ps','-q',SERVICE)
    running(cid)
    if PORT:
        require(docker('inspect','--format','{{.State.Health.Status}}',cid)=='healthy')
    return cid

def confirm(message):
    require(sys.stdin.isatty() and sys.stderr.isatty())
    require(input(message+' Type '+PROJECT+' to confirm: ')==PROJECT)

${recorder?String.raw`def enroll():
    # The short-lived bootstrap container alone receives the one-time key.
    # Trusted Docker administrators can inspect its environment until removal.
    warnings.simplefilter('error',getpass.GetPassWarning)
    key = getpass.getpass('Single-use tagged recorder auth key (hidden): ')
    require(re.fullmatch(r'tskey-auth-[A-Za-z0-9_-]{10,512}',key))
    # Match the exact one-shot job even when interrupted before receiving
    # the container ID. Never stop an unrelated resource by project name.
    label = 'io.tailscalekeen.job='+secrets.token_hex(16)
    cid = ''
    try:
        cid = compose('run','--rm','--no-deps','-d','--name',BOOT,'--label',label,'-e','TS_AUTHKEY',
                      SERVICE,env=dict(ENV,TS_AUTHKEY=key))
        del key
        time.sleep(4)
        running(cid)
        confirm('Verify this device and its recorder tag are online in the Tailscale console.')
        running(cid)
    finally:
        if not re.fullmatch('[a-f0-9]{64}',cid):
            cid = docker('ps','-aq','--no-trunc','--filter','label='+label)
        if cid:
            require(re.fullmatch('[a-f0-9]{64}',cid))
            docker('stop','-t','10',cid)
            for _ in range(10):
                if not docker('ps','-aq','--filter','id='+cid):
                    break
                time.sleep(0.5)
            else:
                raise ValueError()
`:''}
def install():
    global phase
    preflight()
    confirm(${recorder?'"Existing eligible tailnet only. Notify participants before recording. Install recorder?"':'"Verify separate DNS, subnet, backups and port availability. Install new Headscale?"'})
    preflight()
    HOME.mkdir(mode=0o700)
    with FILE.open('x') as out:
        out.write(CONFIG)
    existing()
    phase = 'pulling pinned image'
    compose('pull',SERVICE,timeout=600)
    phase = '${recorder?'enrollment, verify the temporary container was removed':'Headscale configuration validation'}'
    ${recorder?'enroll()':"compose('run','--rm','--no-deps',SERVICE,"+(plan.spec.version==='beta'?"'check','config'":"'configtest'")+")"}
    phase = 'startup'
    try:
        compose('up','--no-build','--no-recreate','-d','--wait','--wait-timeout','90',SERVICE,timeout=120)
        first = inspect_service()
        time.sleep(5)
        require(first==inspect_service())
        ${recorder?"confirm('Verify the same recorder is online without a key after restart. Do not enable recording yet.')":"print('Local health check passed. Configure HTTPS and policy before adding users.')"}
    except BaseException:
        compose('stop',SERVICE)
        raise
    print('Running:',PROJECT,'in',HOME)

def main(mode):
    global phase
    common()
    if mode=='--check':
        preflight()
        print('Project available. Images and enrollment are checked only during installation.')
    elif mode=='--install':
        install()
    elif mode in ('--stop','--status'):
        phase = 'checking existing project'
        existing()
        if mode=='--status':
            inspect_service()
            print('Container running. Verify reachability separately.')
        else:
            confirm('Stop this project? Restore any SSH recording rules or proxy configuration first.')
            compose('stop',SERVICE)
            print('Stopped. Data retained.')
    else:
        raise ValueError()

if __name__=='__main__':
    signal.signal(signal.SIGTERM,lambda *_:sys.exit(1))
    try:
        main(sys.argv[1] if len(sys.argv)==2 else '--check')
    except (Exception, KeyboardInterrupt):
        sys.exit('Not confirmed during '+phase+'. Inspect '+PROJECT+' and its volumes locally. No automatic deletion.')
`;
 }
 function installerGuide(plan,out,save){
  const name=plan.filename.replace('.yaml','.py'),rec=!plan.spec;
  const guide=document.createElement('details');
  guide.id='deploy-local';
  guide.innerHTML=`<summary>${t('Готовый установщик для VPS','Standalone VPS installer')}</summary>
   <p>${t('Нужны Linux, root, Python 3.9+ и Docker Compose 2.23.1+. Манифест уже внутри файла. Используйте один способ установки. Мастер не включает внешние порты, HTTPS или правила доступа.','Requires Linux, root, Python 3.9+ and Docker Compose 2.23.1+. Compose is embedded. Choose one deployment method. The installer does not publish ports, HTTPS or access rules.')}</p>
   <p>${rec?t('Только для прежних пользователей tsrecorder. Введите одноразовый ключ с тегом только в терминале VPS. Пока работает временный контейнер, его окружение доступно администраторам Docker. Подтвердите узел и тег в Tailscale до и после запуска без ключа.','Existing tsrecorder customers only. Enter a tagged one-time key only in the VPS terminal. Docker administrators can inspect the temporary container environment. Verify the node and tag in Tailscale before and after the keyless restart.'):
    t('Проверьте порт и сеть, затем подключите домен через Caddy. Не используйте tsk-deployer для повторного создания того же проекта.','Verify the port and address plan, then connect the domain with Caddy. Do not recreate this project with tsk-deployer.')}</p>
   <button id="deploy-installer" type="button">${t('Скачать установщик','Download installer')}</button>
   <ol>${[['--check',t('Проверить без установки','Check without installing')],['--install',t('Установить с подтверждением имени проекта','Install and confirm project name')],['--status',t('Проверить контейнер','Check the container')],['--stop',t('Только для отката. Данные сохранятся','Rollback only. Data retained')]].map(([option,caption])=>`<li>${caption}<pre>python3 -I ${E(name)} ${option}</pre></li>`).join('')}</ol>
   <p>${rec?t('После проверки добавьте запись в одно правило SSH, проведите согласованный тест и проверьте файл в томе archive. Если установка прервалась, проверьте временный контейнер и отзовите неиспользованный ключ.','After verification, update one SSH rule, perform a consented test and verify the file in the archive volume. If interrupted check the bootstrap container and revoke any unused key.'):
    t('Файлы проекта находятся в /opt под именем проекта. Внешнее подключение проверьте отдельно.','The project is stored under its own name in /opt. Verify external connectivity separately.')}</p>`;
  out.prepend(guide);
  $('#deploy-installer',guide).onclick=()=>{if(authorized()&&guide.isConnected)save(localInstaller(plan),name,'text/plain')};
 }
 function clearOutput(){
  $('#deploy-error').textContent='';
  $('#deploy-out').replaceChildren();
 }
 function mode(){
  const ssh=$('#deploy-kind').value==='ssh',patch=ssh&&$('#deploy-patch').checked;
  $('#deploy-build').textContent=$('#deploy-kind').value==='manage'?t('Открыть управление','Open controls'):t('Подготовить файлы','Prepare files');
  for(const [selector,visible] of [['#deploy-headscale',!ssh],['#deploy-ssh',ssh],['#deploy-patch-fields',patch]]){
   const el=$(selector);
   el.hidden=!visible;
   for(const input of $$('input,textarea',el))input.disabled=!visible;
  }
  const subnet=ranges();
  $('#deploy-ranges').textContent=subnet?subnet.v4+' · '+subnet.v6:'—';
  const quick=$('#deploy-kind').value==='headscale';
  $('#deploy-suggest').hidden=$('#deploy-quick-hint').hidden=!quick;
  $('#deploy-name').required=!quick;
  $('#deploy-name').placeholder=quick?t('По домену','From domain'):'office';
  $('#deploy-plan-note').textContent='';
  clearOutput();
 }
 function reset(){
  if(!node())return;
  $('#deploy-form').reset();
  $('#deploy-source').value='';
  mode();
  node().open=false;
 }
 function prepare(text){
  if(!node()||!authorized())return;
  node().open=true;
  $('#deploy-kind').value='ssh';
  $('#deploy-patch').checked=true;
  $('#deploy-enforce').checked=false;
  mode();
  try{
   if(text.length>262144||/(?:tskey-|hskey-|-----BEGIN [^-]+PRIVATE KEY)/i.test(text))throw Error(t('Уберите секреты из черновика.','Remove secrets from the draft.'));
   const doc=networkAdmin.policyTree(text).root.value;
   if(!Array.isArray(doc.ssh)||!doc.ssh.length||Object.keys(doc).filter(k=>['ssh','tagowners'].includes(k.toLowerCase())).length!==2)throw Error(t('Нужны разделы ssh и tagOwners.','The ssh and tagOwners sections are required.'));
   $('#deploy-source').value=JSON.stringify({ssh:doc.ssh,tagOwners:doc.tagOwners},null,2);
  }catch(error){$('#deploy-source').value='';$('#deploy-error').textContent=error.message}
  $('#deploy-name').focus();
 }
 function bind(){
  const root=node();
  if(!authorized()||!root)return;
  decorateFields(root);mode();
  const form=$('#deploy-form'),file=$('#deploy-plan-file');
  let generation=0;
  form.oninput=form.onchange=ev=>{if(ev.target!==file){generation++;mode()}};
  function populate(spec){
   const {name,domain,slot,port,version}=spec;
   if(typeof domain!=='string'||domain!==domain.toLowerCase()||!Number.isInteger(slot)||!Number.isInteger(port))throw Error();
   if(!/^[a-z](?:[a-z0-9-]{0,22}[a-z0-9])?$/.test(name)||!['beta','stable'].includes(version))throw Error();
   headscale(name,spec); // validate first, then replace the form as a unit
   for(const [key,value] of Object.entries({name,domain,slot,port,version}))$('#deploy-'+key).value=value;
   generation++;mode();
   $('#deploy-plan-note').textContent=t('Проверьте порт, адреса и DNS на VPS. Подстановка не запускает сеть.','Check the port, addresses and DNS on the VPS. Filling the form does not start a network.');
  }
  function suggest(keepFields){
   if(!authorized()||root!==node()||$('#deploy-kind').value!=='headscale')return;
   const spec=projectPlan(),host=spec.domain;
   // Deterministic hints only. Exclude known Tailscale device addresses.
   let seed=0;
   for(const c of host)seed=(seed*31+c.charCodeAt(0))>>>0;
   const occupied=new Set();
   for(const device of [data.tailscale.self,...(data.tailscale.peers||[])])for(const ip of device?.TailscaleIPs||[]){
    const match=/^100\.(\d+)\.(\d+)\./.exec(ip);
    if(match)occupied.add((Number(match[1])-64)*256+Number(match[2]));
    const v6=/^fd7a:115c:a1e0:([0-9a-f]{1,4}):/i.exec(ip);
    if(v6)occupied.add(parseInt(v6[1],16));
   }
   spec.name='hs-'+host.split('.')[0].slice(0,21).replace(/-+$/,'');
   if(!keepFields||$('#deploy-slot').value===$('#deploy-slot').defaultValue){
    spec.slot=1+seed%8191;
    let left=8191;
    while(occupied.has(spec.slot)&&--left)spec.slot=spec.slot%8191+1;
   }
   if(!keepFields||$('#deploy-port').value===$('#deploy-port').defaultValue)spec.port=18080+spec.slot;
   if(occupied.has(spec.slot))throw Error(t('Подсеть занята одним из видимых устройств. Введите другой номер.','An existing device uses this subnet. Choose another number.'));
   populate(spec);
  }
  $('#deploy-suggest').onclick=()=>{
   clearOutput();
   try{suggest(false)}
   catch{$('#deploy-error').textContent=t('Укажите отдельный домен и проверьте доступность адресов.','Use a separate domain and verify available address space.')}
  };
  $('#deploy-import').onclick=()=>file.click();
  file.onchange=async()=>{
   const selected=file.files[0],ticket=++generation,kind=$('#deploy-kind').value;
   file.value='';
   if(!selected||!authorized()||kind==='ssh')return;
   clearOutput();
   const valid=()=>authorized()&&root===node()&&generation===ticket&&$('#deploy-kind').value===kind;
   try{
    if(selected.size>4096)throw Error();
    const text=await selected.text();if(!valid())return;
    // Require strict JSON and also reject ambiguous duplicate fields.
    const plans=JSON.parse(text);
    networkAdmin.policyTree('{"plans":'+text+'}');
    if(!Array.isArray(plans)||plans.length!==1||Object.keys(plans[0]).sort().join(',')!=='domain,name,port,slot,version'||
     !['name','domain','version'].every(k=>typeof plans[0][k]==='string')||/(?:tskey-|hskey-|PRIVATE KEY)/i.test(text))throw Error();
    populate(plans[0]);
   }catch{if(valid())$('#deploy-error').textContent=t('Выберите JSON с одним планом, выгруженным мастером. Пароли в файле не допускаются.','Select a JSON file with a single exported plan and no credentials.')}
  };
  $('#deploy-clear').onclick=()=>{generation++;reset();root.open=true;$('#deploy-name').focus()};
  form.onsubmit=e=>{
   e.preventDefault();clearOutput();
   if(!authorized()||root!==node())return;
   try{
    if($('#deploy-kind').value==='headscale'&&!$('#deploy-name').value.trim())suggest(true);
    const name=$('#deploy-name').value.trim();
    if(!/^[a-z](?:[a-z0-9-]{0,22}[a-z0-9])?$/.test(name))throw Error(t('Проверьте имя проекта.','Check the project name.'));
    const plan=$('#deploy-kind').value==='ssh'?recorder(name):headscale(name);
    const out=$('#deploy-out');
    out.innerHTML=`<h3>${E(plan.summary)}</h3>
     <div class="actions"><button id="deploy-download" type="button">${t('Скачать Compose','Download Compose')}</button>
      ${plan.spec?`<button type="button" id="deploy-caddy">${t('Скачать фрагмент Caddyfile','Download Caddyfile snippet')}</button>`:''}
      ${plan.patch?`<button type="button" id="deploy-download-patch">${t('Скачать JSON Patch','Download JSON Patch')}</button>`:''}</div>
     ${plan.patch?`<p>${t('Сверьте правило в test с текущей политикой. Внесите только поля из add, проверьте черновик в редакторе и отдельно подтвердите запись. Файл содержит выбранное правило, храните его приватно.','Compare the test rule with the current policy. Add only the fields listed in add, validate the draft and confirm separately. Keep the patch private as it contains the selected rule.')}</p><pre dir="ltr">${E(plan.patch)}</pre>`:''}
     <details><summary>${t('Просмотреть Compose','Preview Compose')}</summary><pre dir="ltr">${E(plan.yaml)}</pre></details>
     <h3>${t('Действия на хосте','Steps on the host')}</h3>
     <ol>${plan.steps.map(s=>`<li>${/^(docker compose |curl |unset )/.test(s)?`<code>${E(s)}</code>`:E(s)}</li>`).join('')}</ol>`;
    const save=(content,file,type)=>{
     if(!authorized()||root!==node())return;
     const link=document.createElement('a');
     link.href=URL.createObjectURL(new Blob([content],{type}));link.download=file;link.click();
     setTimeout(()=>URL.revokeObjectURL(link.href),2000);
    };
    if($('#deploy-kind').value==='manage'){
     out.innerHTML=`<h3>${E(plan.summary)}</h3>`;
     deployOnVPS(out,plan,save);return;
    }
    installerGuide(plan,out,save);
    if(plan.spec){
     $('#deploy-caddy').onclick=()=>save(`${plan.spec.domain} {
    reverse_proxy 127.0.0.1:${plan.spec.port} {
        header_up True-Client-IP {remote_host}
        header_up X-Real-IP {remote_host}
    }
}
`,plan.filename.replace('.yaml','.caddy'),'text/plain');
     deployOnVPS(out,plan,save);
     out.insertAdjacentHTML('afterbegin',`<section class="admin-care" id="deploy-connect">
      <h3>${t('План сети готов','Network plan ready')} · ${E(plan.spec.name)}</h3>
      <p class="muted small">${t('Адрес для входа после запуска сервера и проверки HTTPS. В новую сеть устройства добавляются заново.','Use this address after starting the server and verifying HTTPS. Devices must enroll in the new network.')}</p>
      <label>${t('Сервер управления','Control server')}<input id="deploy-address" readonly dir="ltr" value="https://${E(plan.spec.domain)}"></label>
      <div class="actions"><button type="button" id="deploy-copy">${t('Скопировать адрес','Copy address')}</button><span id="deploy-copied" role="status"></span></div>
     </section>`);
     const address=$('#deploy-address'),note=$('#deploy-copied');
     $('#deploy-copy').onclick=async()=>{
      if(!authorized()||!address.isConnected)return;
      try{
       if(!window.isSecureContext||!navigator.clipboard?.writeText)throw Error();
       await navigator.clipboard.writeText(address.value);
       note.textContent=t('Адрес скопирован','Address copied');
      }catch{
       if(!address.isConnected)return;
       address.focus();address.select();
       note.textContent=t('Адрес выделен. Выберите «Копировать».','Address selected. Choose Copy.');
      }
     };
    }
    $('#deploy-download').onclick=()=>save(plan.yaml,plan.filename,'application/yaml');
    if(plan.patch)$('#deploy-download-patch').onclick=()=>save(plan.patch,plan.filename.replace('.yaml','.patch.json'),'application/json-patch+json');
   }catch(error){$('#deploy-error').textContent=error.message}
  };
 }
 return {view,bind,prepare,reset};
})();
