'use strict';

const panelAccounts = (() => {
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const roles=()=>({owner:t('Владелец','Owner'),admin:t('Администратор','Administrator'),viewer:t('Наблюдатель','Viewer')});
 const pwd=()=>`<label>${uiText('Текущий пароль')}<input name="current_password" type="password" maxlength="256" autocomplete="current-password" required></label>`;
 const fresh=()=>`<label>${t('Новый пароль, от 12 знаков','New password, at least 12 characters')}<input name="password" type="password" autocomplete="new-password" minlength="12" maxlength="256" required></label>
  <label>${uiText('Повторите новый пароль')}<input name="password_confirm" type="password" autocomplete="new-password" maxlength="256" required></label>`;
 const otp=()=>`<label>${t('Код из приложения','Authenticator code')}<input name="otp" type="text" inputmode="numeric" pattern="[0-9]{6}" maxlength="6" autocomplete="one-time-code" required></label>`;
 const table=(head,body)=>`<div class="table-wrap"><table class="table"><thead><tr>${head.map(h=>`<th>${E(h)}</th>`).join('')}</tr></thead><tbody>${body}</tbody></table></div>`;
 const roleSelect=role=>`<label>${t('Роль','Role')}<select name="role">${['viewer','admin'].map(id=>`<option value="${id}" ${role===id?'selected':''}>${roles()[id]}</option>`).join('')}</select></label>`;
 const permissionHelp=()=>`<p class="muted small">${t('Наблюдатель видит сводку и трафик узлов. Администратор управляет сетью, файлами и обновлениями. Только владелец назначает роли и меняет порт панели.','Viewers see the overview and peer traffic. Administrators manage the network, files and updates. Only the owner assigns roles and changes the panel port.')}</p>`;
 const button=(op,label,index='')=>`<button type="button" data-op="${op}" data-index="${index}">${label}</button>`;

 function viewer() {
  const net=data.tailscale;
  return intro(pages.overview,t('Наблюдатель · Только просмотр','Viewer · Read only'),'<button id="refresh">'+uiText('Обновить')+'</button>')+
   pairs([[t('Роутер','Router'),E(net.self?.HostName||'—')],['Tailscale',E(net.version||'—')],['WebUI',E(data.panel_version)], [t('Температура','Temperature'),E(thermalReading(data.system?.thermal))]])+
   table([t('Узел','Peer'),t('Адрес','Address'),t('Состояние','Status'),'↓','↑'],net.peers.map(p=>`<tr><td>${E(p.HostName)}</td><td>${E(address(p))}</td><td>${goodBadge(p.Online)}</td><td>${bytes(p.RxBytes)}</td><td>${bytes(p.TxBytes)}</td></tr>`).join(''));
 }

 function navigation(){
  const view=session.role==='viewer';
  if(page==='cloud'&&session.role!=='owner')page='overview';
  if(view&&!['overview','system'].includes(page))page='overview';
  for(const a of $$('#nav a[data-page]'))a.hidden=(a.dataset.page==='cloud'&&session.role!=='owner')||(view&&!['overview','system'].includes(a.dataset.page));
  for(const group of $$('#nav .nav-group:not(#nav-favorites)'))group.hidden=view&&!$('a[data-page]:not([hidden])',group);
  for(const b of $$('#router-reboot,#settings-search-open,#appearance-search'))b.hidden=view;
 }

 function view(){
  if(!session.role)return '';
  return `<section class="surface" id="panel-accounts">
   <div class="section-heading"><h2>${t('Пользователи и безопасность','Users and security')}</h2><button id="accounts-open" type="button" aria-expanded="false" aria-controls="accounts-content">${t('Открыть','Open')}</button></div>
   <p class="muted small">${E(session.user)} · ${E(roles()[session.role])} · ${t('Двухфакторный вход и активные сеансы','Two-factor sign-in and active sessions')}</p>
   <div id="accounts-content" hidden></div></section>`;
 }

 function bind(){
  const root=$('#accounts-content'),open=$('#accounts-open'),owner=session;
  if(!root)return;
  const current=()=>owner===session&&root.isConnected&&session.authenticated;
  const isOwner=session.role==='owner';
  let state,busy=false;
  async function run(fn){
   if(busy||!current())return;
   busy=true;open.disabled=true;
   try{await fn()}catch(err){if(current())toast(err.message,true)}
   finally{busy=false;open.disabled=false}
  }
  async function reload(){
   state=await api('/api/access');
   if(!current())return;
   const self=state.users[0];
   const members=isOwner?`<div class="actions">${button('add',t('Добавить пользователя','Add user'))}</div>${permissionHelp()}
    ${table([t('Пользователь','User'),t('Роль','Role'),'2FA',''], state.users.map((m,i)=>`<tr><td>${E(m.username)}</td><td>${E(roles()[m.role])}</td><td>${m.otp?t('Вкл.','On'):t('Выкл.','Off')}</td><td>${i?`<div class="actions">${button('role',t('Изменить роль','Change role'),i)}${button('remove',t('Удалить','Delete'),i)}</div>`:''}</td></tr>`).join(''))}`:'';
   const events=isOwner?`<details><summary>${t('Журнал действий','Activity log')}</summary>${table([t('Время','Time'),t('Пользователь','User'),'IP',t('Действие','Action'),'HTTP'],state.events.map(ev=>`<tr><td>${E(date(ev.at))}</td><td>${E(ev.user)}</td><td>${E(ev.ip)}</td><td>${E(ev.operation)} ${E(ev.target)}</td><td>${E(ev.status)}</td></tr>`).join(''))}</details>`:'';
   root.innerHTML=`<div class="stack">
    <div class="actions">${button(self.otp?'disable':'begin',self.otp?t('Отключить 2FA','Disable 2FA'):t('Подключить 2FA','Enable 2FA'))}
     ${!isOwner?button('password',t('Сменить пароль','Change password')):''}${button('reload',uiText('Обновить'))}</div>
    <div id="access-editor"></div>${members}
    <h3>${t('Активные сеансы','Active sessions')}</h3>
    ${table([t('Пользователь','User'),'IP',t('Вход','Signed in'),t('Истекает','Expires'),''],state.sessions.map((s,i)=>`<tr><td>${E(s.user)}</td><td>${E(s.ip)}</td><td>${E(date(s.created))}</td><td>${E(date(s.expires))}</td><td>${s.current?t('Этот сеанс','Current session'):button('revoke',t('Завершить','Revoke'),i)}</td></tr>`).join(''))}${events}</div>`;
   root.hidden=false;
   open.setAttribute('aria-expanded','true');
   open.textContent=t('Скрыть','Hide');
  }
  open.onclick=()=>run(async()=>{
   if(root.hidden)return reload();
   root.replaceChildren();
   root.hidden=true;
   open.setAttribute('aria-expanded','false');
   open.textContent=t('Открыть','Open');
  });
  const post=payload=>api('/api/access',payload);
  function edit(op,title,target,qr){
   const el=$('#access-editor',root);
   const item=state.users[target];
   let info='';
   if(op==='confirm')info=`<p>${t('Отсканируйте QR-код приложением для двухфакторного входа и введите код в течение пяти минут.','Scan the QR code in your authenticator and enter the code within five minutes.')}</p>
    <img alt="QR" width="210" height="210" src="data:image/png;base64,${E(qr.qr)}">
    <details><summary>${t('Ключ для ручного ввода','Manual key')}</summary><code dir="ltr">${E(qr.secret)}</code></details>${otp()}`;
   if(op==='add')info=`<label>${uiText('Логин')}<input name="username" required maxlength="64" autocomplete="off"></label>${roleSelect('viewer')}${fresh()}`;
   if(op==='role'||op==='remove')info=`<p>${E(item.username)} · ${t('Все сеансы этого пользователя будут завершены.','All sessions of this user will end.')}</p>`+(op==='role'?roleSelect(item.role):'');
   if(op==='password')info=fresh();
   if(op==='disable')info=otp();
   if(op==='begin')info=`<p class="muted small">${t('Убедитесь, что часы роутера синхронизированы. Вход по коду включится после подтверждения.','Make sure the router clock is synchronized. Sign-in codes will be required only after confirmation.')}</p>`;
   el.innerHTML=`<form id="access-form"><h3>${E(title)}</h3>${info}${op==='confirm'?'':pwd()}<div class="form-actions"><button type="submit" class="${op==='remove'?'danger':'primary'}">${op==='begin'?t('Получить QR-код','Get QR code'):op==='remove'?t('Удалить','Delete'):t('Подтвердить','Confirm')}</button>${button('cancel',uiText('Отмена'))}</div></form>`;
   decorateFields(el);
   const form=$('form',el);
   $('input',form)?.focus();
   form.onsubmit=event=>{
    event.preventDefault();
    void run(async()=>{
     const payload={...Object.fromEntries(new FormData(form)),op};
     if(op==='role'||op==='remove')payload.username=item.username;
     const reply=await post(payload);
     if(!current())return;
     form.reset();
     if(op==='begin')return edit('confirm',t('Подтверждение 2FA','Confirm 2FA'),null,reply);
     el.replaceChildren();
     if(reply.csrf)session.csrf=reply.csrf;
     toast(t('Изменения сохранены','Changes saved'));
     await reload();
    });
   };
  }
  root.onclick=event=>{
   const b=event.target.closest('button[data-op]');
   if(!b||!state)return;
   const op=b.dataset.op,i=b.dataset.index;
   void run(async()=>{
    if(op==='cancel'){
     const editor=$('#access-editor',root),pending=!!$('img',editor);
     editor.replaceChildren();
     if(pending)await post({op:'cancel'});
     return;
    }
    if(op==='reload')return reload();
    if(op==='revoke'){
     if(!confirm(t('Завершить этот сеанс?','Revoke this session?')))return;
     await post({op,id:state.sessions[i].id});
     return reload();
    }
    edit(op,b.textContent,i);
   });
  };
 }
 return {view,bind,navigation,viewer};
})();
