'use strict';

// Owner controls for SFTPGo. All identifiers come from the last verified
// response. The form never requests upstream paths, keys or account hashes.
const cloudAccountsUI=(()=>{
 const t=serveText;
 const rights={read:t('Только чтение','Read only'),write:t('Чтение и запись','Read and write'),full:t('Чтение, запись и удаление','Read, write and delete')};
 const edit=t('Права и квота','Access and quota'),activity=t('Входы и подключения','Login activity');
 const sharing=t('Общие папки','Shared folders'),make=t('Создать папку','Create folder');
 const remove=t('Удалить пользователя','Delete user'),cancel=t('Отмена','Cancel'),save=t('Сохранить','Save');
 const clock=ts=>Number.isFinite(ts)&&ts>0?new Date(ts).toLocaleString(document.documentElement.lang,{dateStyle:'short',timeStyle:'short'}):'—';
 const label=mode=>Object.hasOwn(rights,mode)?rights[mode]:t('Другие права','Custom access');
 const quota=amount=>`<label>${t('Квота, ГиБ','Quota, GiB')}<input type="number" min="0" max="1048576" step="1" name="quota" value="${Math.ceil((amount||0)/2**30)}" required></label>
   <small class="muted">${t('0 — без ограничения','0 for unlimited storage')}</small>`;
 const modeSelect=(mode,title=t('Личная папка','Personal folder'))=>`<label>${title}<select name="mode" required>
    ${!Object.hasOwn(rights,mode)?`<option value="">${t('Выберите права','Select permissions')}</option>`:''}
    ${Object.keys(rights).map(k=>`<option value="${k}" ${k===mode?'selected':''}>${label(k)}</option>`).join('')}</select></label>`;
 const options=u=>`${u.owner?'':modeSelect(u.access)}
    <label class="fm-resume"><input type="checkbox" name="dav" ${u.dav?'checked':''}>WebDAV</label>
    <label class="fm-resume"><input type="checkbox" name="links" ${u.shareLinks?'checked':''}>${t('Создавать публичные ссылки','Create public links')}</label>
    <small class="muted">${t('WebDAV требует включённой службы. Проверьте уже выданные ссылки отдельно.','WebDAV also requires the service to be enabled. Check existing links separately.')}</small>`;
 const formRights=f=>({quotaGiB:Number(f.quota.value),access:f.mode?.value||'full',dav:f.dav.checked,shareLinks:f.links.checked});
 const summary=u=>`<small class="muted">${u.owner?'':label(u.access)+' · '}${u.dav?t('WebDAV разрешён','WebDAV allowed'):t('WebDAV запрещён','WebDAV denied')}</small>
   <small class="muted">${t('Последний вход','Last login')} · ${E(clock(u.lastLogin))}</small>`;
 const mounts=users=>users.find(u=>u.owner)?.grants||[];
 const findGrant=(u,id)=>(u.grants||[]).find(g=>g.id===id);
 function shared(users){
  const shares=mounts(users);
  return `<div class="keyline"></div><div class="section-heading"><h2>${sharing} <span class="pill">${shares.length}</span></h2>
   <button type="button" data-cloud="make-share" ${shares.length>=16?'disabled':''}>${make}</button></div>
   <div class="fm-list">${shares.map((g,i)=>{
    const members=users.filter(u=>!u.owner&&findGrant(u,g.id));
    return `<div class="fm-row"><div class="fm-item"><div><strong><bdi>Shared-${E(g.name)}</bdi></strong>
    <small class="muted">${g.quota?bytes(g.quota):t('Без ограничения','No quota')} · ${members.length?members.map(u=>E(u.username)).join(', '):t('Только владелец','Owner only')}</small></div></div>
    <button class="text-link" type="button" data-grant="${i}">${t('Настроить доступ','Manage access')}</button></div>`;
   }).join('')||`<p class="muted">${t('Создайте папку, затем выберите пользователей и права каждого из них.','Create a folder, then choose its users and their permissions.')}</p>`}</div>`;
 }
 function bind(s,users,{find,apply,request,alive,message,clearDialog}){
  const d=$('dialog',s.body),owner=users.find(u=>u.owner);
  const close=()=>{if(!s.saving)clearDialog(s)};
  function modal(title,content,submit,handler){
   d.innerHTML=`<div class="dialog-head"><h2 id="cloud-modal-title">${title}</h2>
    <button type="button" aria-label="${cancel}" class="icon-button">${icon('close')}</button></div>
    <form class="cloud-connect" autocomplete="off">${content}
     <div class="error" role="alert"></div>
     <div class="dialog-actions">${submit?`<button type="submit" class="primary">${submit}</button>`:''}
      <button type="button" data-dismiss>${submit?cancel:t('Закрыть','Close')}</button></div>
    </form>`;
   decorateFields(d);
   const form=$('form',d),error=$('[role=alert]',d);
   form.onsubmit=e=>{e.preventDefault();if(!s.saving&&handler)handler(form.elements,error)};
   d.oncancel=e=>{e.preventDefault();close()};
   $('button',d).onclick=$('[data-dismiss]',d).onclick=close;
   if(!d.open)d.showModal();
   return form;
  }
  function change(u){
   const canRemove=!u.owner&&!u.enabled;
   const f=modal(edit,`<strong><bdi>${E(u.username)}</bdi></strong>
    ${quota(u.quota)}${options(u)}
    ${canRemove?`<button type="button" class="text-link" data-cloud="remove-user">${remove}</button>`:u.owner?'':`<small class="muted">${t('Чтобы удалить пользователя, сначала отключите доступ.','Disable access before deleting a user.')}</small>`}`,save,(fields,error)=>{
    if(!u.revision){error.textContent=t('Обновите список пользователей.','Refresh the user list.');return}
    const q=formRights(fields);
    if((!u.shareLinks&&q.shareLinks||!u.dav&&q.dav)&&!confirm(t('Разрешить выбранные способы доступа для ','Allow the selected access methods for ')+u.username+'?'))return;
    void apply(s,{action:'rights',username:u.username,revision:u.revision,...q},t('Настройки пользователя сохранены.','User settings saved.'));
   });
   if(canRemove)$('[data-cloud=remove-user]',f).onclick=()=>{
    modal(remove,`<p>${t('Вход будет удалён. Личная папка останется на USB. Повторное создание логина даст новую пустую папку.','The user will lose access. The personal folder remains on USB. Recreating the username creates a new empty folder.')}</p>
     <label>${t('Введите логин','Enter the username')} ${E(u.username)}<input name="confirmName" required autocapitalize="none" spellcheck="false"></label>`,remove,(fields,error)=>{
     if(fields.confirmName.value!==u.username){error.textContent=t('Логин не совпадает.','Username does not match.');return}
     void apply(s,{action:'remove-user',username:u.username,revision:u.revision,match:fields.confirmName.value},t('Пользователь удалён. Файлы сохранены.','User deleted. Files have been retained.'));
    });
   };
  }
  for(const row of $$('[data-account]',s.body)){
   $('[data-cloud=rights]',row).onclick=()=>change(users[Number(row.dataset.account)]);
  }
  find(s,'make-share').onclick=()=>{
   modal(make,`<label>${t('Имя папки','Folder name')}<input name="titleText" maxlength="48" placeholder="Documents" required></label>
    <small class="muted">${t('В облаке имя начинается с Shared-. Новую папку увидит только владелец.','The folder name starts with Shared-. Only the owner sees it initially.')}</small>
    ${quota(0)}<small class="muted">${t('Квота общая для всех участников и не входит в личную квоту.','The folder has a shared quota separate from each personal quota.')}</small>`,make,(f,error)=>{
    const name=f.titleText.value.trim();
    if(!/^[\p{L}\p{N}][\p{L}\p{N} _.-]{0,47}$/u.test(name)||name.endsWith('.')||name.includes('..')){
     error.textContent=t('Начните с буквы или цифры. Разрешены также пробелы, дефис, точка и подчёркивание.','Start with a letter or digit. Spaces, hyphens, periods and underscores are allowed.');return
    }
    if(mounts(users).some(g=>g.name.toLowerCase()===name.toLowerCase())){error.textContent=t('Такая общая папка уже есть.','This shared folder already exists.');return}
    void apply(s,{action:'share-create',username:owner.username,revision:owner.revision,name,quotaGiB:Number(f.quota.value)},t('Папка создана. Настройте доступ участников.','Folder created. Choose who can access it.'));
   });
  };
  for(const b of $$('[data-grant]',s.body))b.onclick=()=>{
   const g=mounts(users)[Number(b.dataset.grant)],guests=users.filter(u=>!u.owner);
   if(!guests.length){modal(sharing,`<p>${t('Сначала создайте ещё одного пользователя.','Create another user first.')}</p>`);return}
   const names=guests.map((u,i)=>`<option value="${i}">${E(u.username)} · ${findGrant(u,g.id)?label(findGrant(u,g.id).access):t('Нет доступа','No access')}</option>`).join('');
   const f=modal(sharing,`<strong><bdi>Shared-${E(g.name)}</bdi></strong>
    <label>${t('Пользователь','User')}<select name="person">${names}</select></label>
    <label>${t('Права на папку','Folder permissions')}<select name="scope"><option value="">${t('Нет доступа','No access')}</option>${Object.keys(rights).map(k=>`<option value="${k}">${label(k)}</option>`).join('')}</select></label>
    <small class="muted">${t('Сохраните права для одного пользователя. Для следующего снова откройте настройки папки.','Save permissions for one user. Reopen this screen to configure another user.')}</small>`,save,(fields,error)=>{
      const u=guests[Number(fields.person.value)],mode=fields.scope.value,prev=findGrant(u,g.id)?.access||'';
      if(mode===prev){error.textContent=t('Права уже установлены.','Already set.');return}
      if(!confirm((mode?t('Открыть доступ к папке для ','Grant folder access to '):t('Закрыть доступ к папке для ','Revoke folder access for '))+u.username+'?'))return;
      void apply(s,{action:mode?'share-grant':'share-revoke',username:u.username,revision:u.revision,id:g.id,...(mode?{access:mode}:{})},t('Права на папку сохранены.','Folder permissions saved.'));
    });
   const sync=()=>{f.elements.scope.value=findGrant(guests[Number(f.elements.person.value)],g.id)?.access||'';f.elements.scope.dispatchEvent(new Event('change',{bubbles:true}))};
   f.elements.person.addEventListener('change',sync);sync();
  };
  find(s,'activity').onclick=async()=>{
   const f=modal(activity,`<div data-history role="status">${t('Загрузка…','Loading…')}</div>`),out=$('[data-history]',f);
   try{
    const v=await request(s,{action:'activity'});
    if(!alive(s)||!d.open||!f.isConnected)return;
    const rows=v.users||[],connections=[],history=[];
    for(const u of rows){
     for(const c of u.connections||[])connections.push({...c,name:u.username});
     for(const e of u.recent||[])history.push({...e,name:u.username});
    }
    const show=list=>list.sort((a,b)=>b.at-a.at).map(item=>`<div class="fm-row"><div><strong><bdi>${E(item.name)}</bdi> · ${E(item.protocol)}</strong>
     <small class="muted">${E(clock(item.at))}${item.remote?' · '+E(item.remote):''}${item.transfers?' · '+t('Передач','Transfers')+' '+item.transfers:''}</small></div></div>`).join('');
    out.innerHTML=`<h3>${t('Сейчас подключены','Active connections')}</h3>
     <p class="muted small">${t('Показаны активные запросы службы. Между передачами браузер и WebDAV могут не отображаться.','Shows active service requests. Web and DAV clients may disappear between transfers.')}</p>
     <div class="fm-list">${show(connections)||t('Нет подключений','No active connections')}</div>
     <h3>${t('Последние успешные входы','Recent successful logins')}</h3>
     <div class="fm-list">${show(history)||(rows.some(u=>u.history)?t('Записей пока нет','No recent logins'):t('Журнал ещё не создан или недоступен.','Login log not yet created or unavailable.'))}</div>`;
   }catch(e){if(f.isConnected)out.textContent=message(e)}
  };
 }
 return {summary,shared,bind,options,formRights};
})();
