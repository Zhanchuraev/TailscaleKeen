'use strict';

// The home service has its own file login. Only the panel owner can manage
// cloud users, local service state and the private VPS copy plan.
const cloudPanel=(()=>{
 const t=serveText;
 const tabs={home:t('Домашнее облако','Home cloud'),vps:t('Облако VPS','VPS drive'),sync:t('Синхронизация','Sync')};
 const errors={
  cloud_login_invalid:t('Логин должен начинаться с буквы или цифры. Используйте от 3 до 32 символов a–z, 0–9, «_» и «-».','Start with a letter or digit. Use 3–32 characters from a–z, 0–9, _ and -.'),
  cloud_password_invalid:t('Минимум 10 символов, максимум 72 байта. Пароль не должен совпадать с логином, начинаться с $ или содержать пробелы по краям.','Use at least 10 characters and up to 72 bytes. Avoid the username, a leading $ and outer spaces.'),
  cloud_user_conflict:t('Такой логин уже занят или изменение запрещено. Обновите список пользователей.','This username is taken or cannot be changed. Refresh users.'),
  cloud_folder_busy:t('В этой папке уже есть файл или каталог с таким именем. Переименуйте его перед подключением.','A file or folder already has that name. Rename it before connecting.'),
  cloud_users_unavailable:t('Управление пользователями недоступно. Проверьте подключение к локальной службе.','Account management unavailable. Check the local service.'),
  cloud_storage_invalid:t('Проверьте подключение накопителя и доступ к папке облака.','Check the drive and cloud folder access.'),
  cloud_users_invalid:t('Проверьте логин, пароль и квоту.','Check the username, password and quota.'),
  cloud_install:t('Служба домашнего облака не установлена.','The home cloud service is not installed.'),
  cloud_unavailable:t('Служба облака недоступна. Проверьте её состояние и подключение USB.','Cloud service unavailable. Check its status and USB drive.'),
  cloud_busy:t('Операция уже выполняется. Обновите состояние чуть позже.','An operation is in progress. Refresh the status shortly.'),
  cloud_changed:t('Настройки изменились. Обновите данные перед повтором.','Settings changed. Refresh before trying again.'),
  cloud_invalid:t('Проверьте введённые данные.','Check your input.')
 };
 const message=e=>Object.hasOwn(errors,e.message)?errors[e.message]:e.message;
 const button=(key,title,cls='')=>`<button type="button" class="${cls}" data-cloud="${key}">${title}</button>`;
 const badge=(active,label)=>`<span class="status-badge ${active?'good':'warn'}">${label}</span>`;
 const open=t('Открыть облако','Open cloud'),save=t('Сохранить','Save'),cancel=t('Отмена','Cancel');
 const add=t('Создать пользователя','Create user'),pwd=t('Сменить пароль','Change password');
 const refresh=()=>button('reload',icon('refresh')+t('Обновить','Refresh'));
 const request=(s,params)=>api('/api/home-cloud',params,AbortSignal.any([s.abort.signal,AbortSignal.timeout(45000)]));
 const alive=s=>current===s&&s.body.isConnected;
 const find=(s,key)=>$('[data-cloud="'+key+'"]',s.body);
 let current;
 function reset(){
  const s=current;
  if(!s)return;
  current=null;
  s.abort.abort();
  clearTimeout(s.timer);
  clearDialog(s);
  settingsEditors.delete('cloud');
  if(s.tab==='vps')usbManager.reset();
 }
 function clearDialog(s){
  const dialog=$('dialog',s.body);
  if(!dialog||s.tab==='vps')return;
  if(dialog.open)dialog.close();
  dialog.replaceChildren();
 }
 function render(){
  if(session.role!=='owner')return '';
  return intro(t('Облако','Cloud'),'')+`<div class="serve-tabs" role="group" aria-label="${t('Облако','Cloud')}">
   ${Object.entries(tabs).map(([id,title])=>`<button type="button" data-cloud-tab="${id}">${title}</button>`).join('')}
   </div><div id="cloud-content"></div>`;
 }
 function bind(){
  reset();
  if(session.role!=='owner')return;
  const body=$('#cloud-content'),buttons=$$('[data-cloud-tab]');
  if(!body)return;
  function show(tab){
   if(current?.tab===tab||current?.saving)return;
   if(current?.tab==='vps'&&settingsEditors.get('files')?.changed()&&!confirm(t('Прервать передачу на VPS? Проверьте результат перед повтором.','Stop the VPS transfer? Check its result before retrying.')))return;
   if(current?.dirty&&!confirm(discard))return;
   reset();
   for(const b of buttons)b.setAttribute('aria-pressed',String(b.dataset.cloudTab===tab));
   const s=current={tab,body,show,abort:new AbortController()};
   if(tab==='vps'){
    body.innerHTML=usbManager.render(true);
    usbManager.bind(body,null,true);
    return;
   }
   settingsEditors.set('cloud',{changed:()=>alive(s)&&(!!s.dirty||!!s.saving||!!$('dialog[open]',body))});
   body.innerHTML=`<section class="surface" id="usb-manager" aria-labelledby="cloud-heading">
    <div class="section-heading"><h2 id="cloud-heading">${tabs[tab]}</h2>${refresh()}</div>
    <div data-cloud="notice" role="status" hidden></div><div data-cloud="content"></div>
    <dialog aria-labelledby="cloud-modal-title"></dialog></section>`;
   find(s,'reload').onclick=()=>{if(!s.dirty||confirm(discard))void read(s)};
   void read(s);
  }
  for(const b of buttons)b.onclick=()=>show(b.dataset.cloudTab);
  show('home');
 }
 const discard=t('Сбросить несохранённые изменения?','Discard unsaved changes?');
 function notice(s,text='',bad=false){
  const el=find(s,'notice');
  el.className=bad?'note warn':'note';
  el.textContent=text;
  el.hidden=!text;
 }
 function lock(s,on){
  find(s,'content').inert=on;
  find(s,'reload').disabled=on;
 }
 async function read(s,path='',offset=0,preserve=false){
  if(s.pending||s.saving)return;
  clearTimeout(s.timer);
  s.pending=true;
  lock(s,true);
  notice(s,t('Обновление…','Refreshing…'));
  try{
   const v=await request(s,s.tab==='sync'?{action:'sync-view',path,offset}:{action:'view'});
   if(!alive(s))return;
   notice(s);
   if(s.tab==='sync'){
    if(preserve&&s.dirty&&s.view.rev!==v.rev){notice(s,errors.cloud_changed,true);return}
    sync(s,v,offset,preserve);
   }else home(s,v);
  }catch(e){if(alive(s))notice(s,message(e),true)}
  finally{s.pending=false;if(alive(s))lock(s,false)}
 }
 async function apply(s,params,success){
  if(s.saving||s.pending||!alive(s))return;
  s.saving=true;
  clearTimeout(s.timer);
  lock(s,true);
  notice(s,t('Выполнение…','Working…'));
  const dialog=$('dialog',s.body);
  if(dialog.open)dialog.inert=true;
  try{
   const v=await request(s,{...params,confirm:true});
   if(!alive(s))return;
   clearDialog(s);
   if(s.tab==='sync')sync(s,v,0,false);
   else home(s,v);
   notice(s,success);
  }catch(e){
   if(!alive(s))return;
   if(dialog.open){
    notice(s);
    $('[role=alert]',dialog).textContent=message(e);
   }else notice(s,message(e),true);
  }finally{
   s.saving=false;
   if(alive(s)){dialog.inert=false;lock(s,false)}
  }
 }
 function externalURL(raw){
  try{
   const url=new URL(raw);
   if(url.protocol==='https:'&&!url.username&&!url.password&&!url.search&&!url.hash&&url.pathname==='/')return url;
  }catch{}
 }
 function home(s,v){
  const out=find(s,'content');
  if(!v.installed){
   out.innerHTML=`<p>${t('Домашнее облако на этом роутере не настроено.','Home cloud is not configured on this router.')}</p>
    <p class="muted small">${t('Служба SFTPGo устанавливается отдельно. Для хранения файлов выберите отдельную папку на USB.','Install the SFTPGo service separately and select a dedicated USB folder for your files.')}</p>
    <a target="_blank" rel="noopener noreferrer" href="https://github.com/Zhanchuraev/TailscaleKeen/blob/main/docs/home-cloud${t('.ru','')}.md">${t('Как подключить домашнее облако','How to connect the home cloud')}</a>`;
   return;
  }
  const link=externalURL(v.url),dav=externalURL(v.davURL),users=v.users||[];
  const online=v.running&&(v.ready||v.managed);
  const state=v.running?(online?t('Работает','Running'):t('Не отвечает','Not responding')):t('Остановлена','Stopped');
  const volume=Number.isFinite(v.total)&&v.total>0&&Number.isFinite(v.free);
  const canEdit=v.managed&&v.running;
  out.innerHTML=`<div class="fm-toolbar"><div class="cloud-space">
    ${link?`<strong><bdi>${E(link.host)}</bdi></strong>`:''}
    <div>${badge(online,state)}</div>
   </div><div class="actions">
    ${link&&v.ready?`<a class="button primary" href="${E(link.href)}" target="_blank" rel="noopener noreferrer">${open}</a>`:''}
    ${button('service',v.running?t('Остановить','Stop'):t('Запустить','Start'),link&&v.running?'text-link':'')}
   </div></div>
   ${pairs([['KeenDNS / CrazeDNS',link&&(v.domain??v.ready)?badge(true,t('Домен настроен','Domain configured')):badge(false,t('Проверьте домен','Check domain'))],
     [t('Папка на USB','USB folder'),E(v.path||'—')],
     [t('Свободно на диске','Free disk space'),volume?`<div class="cloud-space">${bytes(v.free)} ${t('из','of')} ${bytes(v.total)}<progress aria-label="${t('Занято','Used')}" max="${v.total}" value="${Math.max(0,v.total-v.free)}"></progress></div>`:'—']])}
   ${v.storage===false?`<p class="note warn">${errors.cloud_storage_invalid}</p>`:''}
   <div class="keyline"></div>
   <div class="section-heading"><h2>WebDAV</h2>
   ${v.davAvailable||v.davEnabled?button('dav',v.davEnabled?t('Выключить WebDAV','Disable WebDAV'):t('Включить WebDAV','Enable WebDAV'),v.davEnabled?'':'primary'):''}</div>
   ${v.davEnabled&&dav?`<div class="fm-toolbar"><div>${badge(v.davReady,v.davReady?t('Работает','Running'):t('Проверьте службу и домен','Check service and domain'))}</div>
     <div class="actions"><bdi style="overflow-wrap:anywhere">${E(dav.href)}</bdi>${button('copy-dav',t('Скопировать адрес','Copy address'))}</div></div>`:''}
   <p class="muted small">${v.davAvailable?t('Для подключения сетевого диска используйте логин и пароль облака. Разрешите WebDAV отдельно в правах нужных пользователей.','Use the cloud login and password to mount a network drive. Grant WebDAV access separately for each account.'):t('Подключите службу WebDAV и настройте домен для сетевого диска.','Install the WebDAV gateway and configure its domain.')}</p>
   <div class="keyline"></div>
   <div class="section-heading"><h2>${t('Пользователи','Users')}${canEdit?` <span class="pill">${users.length}</span>`:''}</h2>
   ${canEdit?`<div class="actions">${button('create',add,'primary')}${button('activity',t('Входы и подключения','Login activity'))}</div>`:''}</div>
   ${canEdit?`<div class="fm-list">${users.map((u,i)=>`<div class="fm-row" data-account="${i}">
    <div class="fm-item"><div><strong><bdi>${E(u.username)}</bdi></strong> ${u.owner?badge(true,t('Владелец','Owner')):''}
    ${!u.enabled?badge(false,t('Доступ закрыт','Disabled')):''}
    <small class="muted">${t('Занято','Used')} · ${bytes(u.used)}${u.quota?' / '+bytes(u.quota):''}</small>
    ${cloudAccountsUI.summary(u)}</div></div>
    <div class="actions">${button('rights',t('Права и квота','Access and quota'),'text-link')}${button('password',pwd,'text-link')}${u.owner?'':button('access',u.enabled?t('Отключить','Disable'):t('Включить','Enable'),'text-link')}</div>
    </div>`).join('')}</div>${cloudAccountsUI.shared(users)}`:`<p class="muted">${v.running?errors.cloud_users_unavailable:t('Запустите службу, чтобы управлять пользователями.','Start the service to manage users.')}</p>`}`;
  const toggle=find(s,'dav'),copy=find(s,'copy-dav');
  if(copy)copy.onclick=()=>copyAddress(dav.href,copy);
  if(toggle)toggle.onclick=()=>{
   if(!confirm(v.davEnabled?t('Закрыть доступ по WebDAV для всех пользователей?','Close WebDAV access for everyone?'):t('Открыть доступ по WebDAV для пользователей с этим правом?','Allow WebDAV for accounts with this permission?')))return;
   void apply(s,{action:'dav',enabled:!v.davEnabled},t('Настройки WebDAV сохранены.','WebDAV settings saved.'));
  };
  find(s,'service').onclick=()=>{
   const ask=v.running?t('Остановить облако? Активные передачи файлов могут прерваться.','Stop the cloud service? Active file transfers may be interrupted.'):t('Запустить службу домашнего облака?','Start the home cloud service?');
   if(confirm(ask))void apply(s,{action:v.running?'stop':'start'},t('Состояние службы обновлено.','Service status updated.'));
  };
  if(!canEdit)return;
  cloudAccountsUI.bind(s,users,{find,apply,request,alive,message,clearDialog});
  find(s,'create').onclick=()=>userDialog(s);
  for(const row of $$('[data-account]',out)){
   const u=users[Number(row.dataset.account)];
   $('[data-cloud=password]',row).onclick=()=>userDialog(s,u);
   if(!u.owner)$('[data-cloud=access]',row).onclick=()=>{
    const ask=u.enabled?t('Закрыть доступ для пользователя','Disable access for'):t('Включить доступ для пользователя','Enable access for');
    if(confirm(ask+' '+u.username+'?'))void apply(s,{action:u.enabled?'disable':'enable',username:u.username},t('Доступ обновлён.','Access updated.'));
   };
  }
 }
 function userDialog(s,user){
  const dialog=$('dialog',s.body);
  const show=t('Показать пароль','Show password'),hide=t('Скрыть пароль','Hide password');
  dialog.innerHTML=`<div class="dialog-head"><h2 id="cloud-modal-title">${user?pwd:add}</h2>
   <button type="button" class="icon-button" aria-label="${cancel}">${icon('close')}</button></div>
   <form class="cloud-connect" autocomplete="off">
    ${user?`<strong><bdi>${E(user.username)}</bdi></strong>`:`<p class="muted small">${t('Для пользователя будет создана отдельная папка на USB.','A separate USB folder will be created for this user.')}</p>
    <label>${t('Логин','Username')}<input name="username" required autocapitalize="none" spellcheck="false" maxlength="32" autocomplete="off" placeholder="user_01"></label>`}
    <label>${t('Новый пароль','New password')}<input name="password" type="password" minlength="10" maxlength="72" required autocomplete="new-password"></label>
    <label>${t('Повторите пароль','Repeat password')}<input name="repeat" type="password" minlength="10" maxlength="72" required autocomplete="new-password"></label>
    ${button('reveal',show,'text-link')}
    <small class="muted">${t('Не менее 10 символов. Используйте отдельный пароль для облака.','Use a separate cloud password with at least 10 characters.')}</small>
    ${user?'':`<label>${t('Квота, ГиБ','Quota, GiB')}<input type="number" min="0" max="1048576" step="1" name="quota" value="0" required></label>
    <small class="muted">${t('0 — без ограничения','0 for unlimited storage')}</small>
    <details><summary>${t('Права пользователя','Account access')}</summary>${cloudAccountsUI.options({access:'full'})}</details>`}
    <div class="error" role="alert"></div><div class="dialog-actions"><button type="submit" class="primary">${user?save:t('Создать','Create')}</button>${button('cancel',cancel)}</div>
   </form>`;
  decorateFields(dialog);
  const form=$('form',dialog),f=form.elements,alert=$('[role=alert]',form);
  const reveal=find(s,'reveal');
  function toggle(visible){
   f.password.type=f.repeat.type=visible?'text':'password';
   reveal.textContent=visible?hide:show;
   reveal.setAttribute('aria-pressed',String(visible));
  }
  reveal.onclick=()=>toggle(f.password.type==='password');
  const close=()=>{if(!s.saving)clearDialog(s)};
  dialog.oncancel=e=>{e.preventDefault();close()};
  $('button',dialog).onclick=find(s,'cancel').onclick=close;
  form.onsubmit=e=>{
   e.preventDefault();
   const username=user?.username||f.username?.value||'',password=f.password.value;
   if(!user&&!/^[a-z0-9][a-z0-9_-]{2,31}$/.test(username)){
    alert.textContent=errors.cloud_login_invalid;f.username.focus();return;
   }
   if([...password].length<10||new TextEncoder().encode(password).length>72||password.toLowerCase()===username||password.startsWith('$')||password.trim()!==password||/\p{Cc}/u.test(password)){
    alert.textContent=errors.cloud_password_invalid;f.password.focus();return;
   }
   if(password!==f.repeat.value){
    alert.textContent=t('Пароли не совпадают.','Passwords do not match.');f.repeat.focus();return;
   }
   f.password.value=f.repeat.value='';
   toggle(false);
   alert.textContent=t('Сохранение…','Saving…');
   void apply(s,{action:user?'password':'create',username,password,...(user?{}:cloudAccountsUI.formRights(f))},
     user?t('Пароль облака изменён.','Cloud password changed.'):t('Пользователь создан.','User created.'));
  };
  dialog.showModal();
  (user?f.password:f.username).focus();
 }
 const syncStates={
  ok:t('Копирование завершено','Copy complete'),
  unchanged:t('Изменений нет','No changes'),
  source:t('Проверьте выбранные файлы на USB.','Check the selected USB files.'),
  vps:t('Проверьте подключение к VPS и свободное место.','Check the VPS connection and free space.'),
  conflict:t('Источник или VPS изменился. Проверьте файлы и назначение, затем сохраните настройки заново.','Source or VPS changed. Check the files and destination, then save again.'),
  space:t('Недостаточно места на VPS.','Not enough space on the VPS.'),
  partial:t('Перенесены не все файлы. Проверьте копии на VPS.','Some files were not copied. Check the VPS copies.'),
  offline:t('Домашнее хранилище недоступно.','Home storage unavailable.')
 };
 function sync(s,v,offset,preserve){
  s.view=v;
  if(!preserve||!s.dirty){
   s.draft={paths:new Set(v.paths||[]),minutes:v.minutes||60,enabled:!!v.enabled};
   s.dirty=false;
  }
  const draft=s.draft,folder=v.path||'',items=v.items||[],out=find(s,'content');
  const ready=v.ready&&!!v.base,editable=ready&&!v.busy;
  const state=v.busy?t('Копирование…','Copying…'):v.state==='conflict'&&!v.rebind?
    t('Конфликт версий на VPS. Сохраните настройки заново для копирования в новую папку.','VPS version conflict. Save settings again to copy into a new folder.'):
    Object.hasOwn(syncStates,v.state)?syncStates[v.state]:t('Копий пока нет','No copies yet');
  const issues=v.state&&!['ok','unchanged'].includes(v.state);
  out.innerHTML=`<p>${t('Выберите файлы владельца на USB. На VPS сохраняются новые версии изменённых файлов. Ранее созданные копии остаются на VPS.','Select the owner’s USB files. Changed files are saved as new versions on the VPS. Earlier copies are kept.')}</p>
   <div class="fm-toolbar"><div class="cloud-space"><strong>${tabs.home} → ${tabs.vps}</strong>
    ${v.base?`<bdi>${E(v.base)}${v.folder?' / '+E(v.folder):''}</bdi>`:`<span class="muted">${t('Подключите хранилище VPS.','Connect your VPS drive.')}</span>`}
   </div>${button('vps',v.base?t('Открыть VPS','Open VPS drive'):t('Подключить VPS','Connect VPS'),v.base?'':'primary')}</div>
   ${pairs([[t('Состояние','Status'),v.busy||!v.state?state:badge(!issues,state)],
    [t('Последний запуск','Last run'),date(v.last)],[t('Следующий запуск','Next run'),v.enabled?date(v.next):t('Вручную','Manual')]])}
   ${!v.ready?`<p class="note warn">${errors.cloud_storage_invalid}</p>`:''}
   <div class="keyline"></div>
   <div class="section-heading"><h3>${t('Файлы на USB','USB files')} <span class="pill" data-cloud="count"></span></h3>
   ${button('clear',t('Снять выбор','Clear selection'),'text-link')}</div>
   <div class="fm-path">${folder?button('up',t('Вверх','Up')):''}<bdi dir="ltr">/${E(folder)}</bdi></div>
   <div class="fm-list">${items.map((f,i)=>`<div class="fm-row" data-item="${i}">${f.folder?
     button('folder',`<bdi>${E(f.name)}</bdi> ›`,'text-link'):
     `<label class="fm-resume"><input type="checkbox" data-file="${i}" ${draft.paths.has(f.path)?'checked':''}><bdi>${E(f.name)}</bdi></label><small class="muted">${bytes(f.size)}</small>`}
    </div>`).join('')||(!v.ready?'':`<p class="muted">${t('В папке нет файлов.','This folder is empty.')}</p>`)}</div>
   <div class="fm-pager">${offset>0?button('prev',t('Назад','Previous')):''}${v.truncated?button('next',t('Далее','Next')):''}</div>
   <details data-cloud="chosen"><summary>${t('Выбранные файлы','Selected files')}</summary><div class="fm-folders"></div></details>
   ${check('auto',t('Копировать по расписанию','Copy on a schedule'),t('Вручную можно запускать и без расписания.','You can run a manual copy at any time.'),draft.enabled)}
   <div class="fm-plans">
    <div class="cloud-connect"><label>${t('Проверять изменения','Check for changes')}
     <select name="minutes">${[[15,t('Каждые 15 минут','Every 15 minutes')],[60,t('Каждый час','Hourly')],[360,t('Каждые 6 часов','Every 6 hours')],[1440,t('Раз в сутки','Daily')]].map(([n,label])=>`<option value="${n}" ${n===draft.minutes?'selected':''}>${label}</option>`).join('')}</select>
    </label></div>
    <div class="actions">${button('save',save,'primary')}${button('run',t('Копировать сейчас','Copy now'))}</div>
    <p class="small muted" role="status" data-cloud="hint"></p>
   </div>`;
  out.insertAdjacentHTML('afterbegin',`<div class="section-heading">
    <h3>${t('Двусторонний обмен между роутерами','Two-way router sync')}</h3>
    ${button('exchange',t('Выбрать папку USB','Choose USB folder'))}</div>
   <p class="small muted">${t('Укажите обычную папку USB на каждом роутере. Нужны взаимный доступ к USB и встречное задание. Удаления не переносятся. Личные папки облака в этом режиме закрыты.','Choose a regular USB folder on each router. Both routers need USB access to each other and matching plans. Deletions do not propagate. Private cloud folders are excluded.')}</p>
   <div class="keyline"></div>`);
  find(s,'exchange').onclick=()=>{if(alive(s)&&!s.saving)fileQueue.openExchange()};
  decorateFields(out);
  const auto=$('[name=auto]',out),minutes=$('[name=minutes]',out),chosen=find(s,'chosen');
  const checks=$$('[data-file]',out);
  function update(){
   const paths=[...draft.paths],saved=v.paths||[],n=paths.length;
   const same=n===saved.length&&saved.every((p,i)=>p===paths[i]);
   s.dirty=!same||draft.enabled!==!!v.enabled||draft.minutes!==(v.minutes||60);
   find(s,'count').textContent=n+' / 32';
   find(s,'clear').disabled=v.busy||!n;
   const pausing=!draft.enabled&&(same||!n);
   const rebind=v.state==='conflict'&&ready;
   find(s,'save').disabled=v.busy||(!s.dirty&&!rebind)||(!ready&&!pausing)||(draft.enabled&&!n);
   find(s,'run').disabled=!editable||s.dirty||!n||v.state==='conflict';
   auto.checked=draft.enabled;
   auto.disabled=v.busy||(!ready&&!v.enabled);
   minutes.disabled=!editable||!draft.enabled;
   for(const c of checks){
    c.checked=draft.paths.has(items[Number(c.dataset.file)].path);
    c.disabled=!editable||(!c.checked&&n>=32);
   }
   find(s,'hint').textContent=!n?t('Выберите до 32 файлов.','Select up to 32 files.'):s.dirty?t('Сохраните изменения перед запуском.','Save changes before running.'):n>=32?t('Выбрано 32 файла. Снимите отметку, чтобы добавить другой.','32 selected. Clear a file to add another.'):'';
   if(new TextEncoder().encode(paths.join('')).length>16384){
    find(s,'hint').textContent=t('Суммарная длина путей превышает 16 КиБ. Уберите часть файлов.','The selected paths exceed 16 KiB in total. Remove some files.');
    find(s,'save').disabled=true;
   }
   chosen.hidden=!n;
   const list=$('.fm-folders',chosen);
   list.innerHTML=paths.map(p=>`<div class="fm-row"><bdi>${E(p)}</bdi>${button('remove',t('Убрать','Remove'),'text-link')}</div>`).join('');
   for(const [i,b] of $$('button',list).entries()){
    b.disabled=!editable;
    b.onclick=()=>{draft.paths.delete(paths[i]);update()};
   }
  }
  update();
  auto.onchange=()=>{draft.enabled=auto.checked;update()};
  minutes.onchange=()=>{draft.minutes=Number(minutes.value);update()};
  find(s,'clear').onclick=()=>{draft.paths.clear();draft.enabled=false;update()};
  find(s,'vps').onclick=()=>s.show('vps');
  for(const row of $$('[data-item]',out)){
   const f=items[Number(row.dataset.item)];
   if(f.folder)$('button',row).onclick=()=>void read(s,f.path,0,true);
   else $('input',row).onchange=e=>{
    if(e.currentTarget.checked)draft.paths.add(f.path);else draft.paths.delete(f.path);
    update();
   };
  }
  if(folder)find(s,'up').onclick=()=>void read(s,folder.split('/').slice(0,-1).join('/'),0,true);
  if(offset>0)find(s,'prev').onclick=()=>void read(s,folder,Math.max(0,offset-128),true);
  if(v.truncated)find(s,'next').onclick=()=>void read(s,folder,offset+128,true);
  find(s,'save').onclick=()=>{
   if(v.state==='conflict'&&!draft.enabled&&draft.paths.size&&!confirm(t('Использовать новое назначение для выбранных файлов? ','Use the new destination for selected files? ')+v.base))return;
   if(draft.enabled&&!confirm(t('Копировать выбранные файлы автоматически на ','Automatically copy selected files to ')+v.base+'?'))return;
   void apply(s,{action:'sync-save',rev:v.rev,paths:[...draft.paths],minutes:draft.minutes,enabled:draft.enabled},t('Настройки сохранены.','Settings saved.'));
  };
  find(s,'run').onclick=()=>{
   if(confirm(t('Скопировать выбранные файлы на ','Copy selected files to ')+v.base+'?'))
    void apply(s,{action:'sync-run',rev:v.rev},t('Копирование запущено.','Copy started.'));
  };
  if(v.busy)s.timer=setTimeout(()=>{if(alive(s))void read(s,folder,offset,true)},3500);
 }
 return {render,bind,reset};
})();
