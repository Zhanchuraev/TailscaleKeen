'use strict';

const backupStorePanel=(()=>{
 const t=serveText;
 const button=(op,caption,primary=false)=>'<button type="button" data-store="'+op+'" '+(primary?'class="primary"':'')+'>'+caption+'</button>';
 function scheduleView(){
  if(session?.role!=='owner')return '';
  const action=(key,title,primary=false)=>'<button type="button" data-remote="'+key+'" '+(primary?'class="primary"':'')+'>'+title+'</button>';
  return `<details data-scheduled><summary>${t('Копирование на VPS по расписанию','Scheduled VPS backups')}</summary>
   <p role="status" data-schedule-state class="muted"></p>
   <div data-schedule-info class="muted small"></div>
   <div class="form-actions">${action('view',t('Обновить','Refresh'))}${action('run',t('Создать сейчас','Back up now'))}${action('stop',t('Отключить и забыть пароли','Disable and forget passwords'))}</div>
   <div data-schedule-fields hidden>
    <p class="muted small">${t('Раз в сутки этот роутер сохранит настройки клиента и подсети своего профиля. У каждого роутера своё расписание. Для изменения заполните реквизиты заново.','This router will back up its client settings and subnets daily for the current profile. Each router has its own schedule. Re-enter credentials to make changes.')}</p>
    <div class="split">
     <label>${t('Время в UTC','Time in UTC')}<input type="time" name="daily_utc" value="00:00" required></label>
     <label>${t('Срок хранения, дней (1–90)','Retention in days (1–90)')}<input type="number" name="daily_days" min="1" max="90" value="30" required></label>
    </div>
    <label>${t('Папка WebDAV на VPS','WebDAV folder on VPS')}<input type="url" name="daily_url" placeholder="https://files.example.org/backups/" autocomplete="off" maxlength="800" required></label>
    <div class="split">
     <label>${t('Логин WebDAV','WebDAV user')}<input name="daily_user" autocomplete="off" maxlength="128" required></label>
     <label>${t('Пароль WebDAV','WebDAV password')}<input type="password" name="daily_password" autocomplete="new-password" maxlength="512" required></label>
    </div>
    <label>${t('Пароль архива, от 12 символов','Archive password, 12 or more characters')}<input type="password" name="daily_passphrase" autocomplete="new-password" maxlength="128" minlength="12" required></label>
    <p class="muted small">${t('Пароли хранятся на роутере в зашифрованном виде. Сохраните их и отдельно. Удаление старых копий затронет только файлы этого расписания и только после проверки новой копии.','The router stores encrypted credentials. Keep a separate copy of the passwords. Expired files from this schedule are removed only after verifying a new backup.')}</p>
    ${action('save',t('Создать копию и включить','Back up and enable'),true)}
   </div>
  </details>`;
 }
 function view(){return `<section class="surface" id="backup-storage">
  <details data-local hidden><summary>${t('Сравнить локальные копии','Compare local backups')}</summary>
   <div class="split"><label>${t('Исходная копия','Original backup')}<select name="first"></select></label>
   <label>${t('Вторая копия','Second backup')}<select name="second"></select></label></div>
   ${button('local-diff',t('Сравнить','Compare'))}</details>
  <h2>${t('Внешнее хранилище','External storage')}</h2>
  <p class="muted small">${t('Копии зашифрованы. Сохраните пароль отдельно. Для восстановления на другом роутере откройте то же хранилище и импортируйте копию.','Backups are encrypted. Keep the password separately. Open this storage on another router to import a backup.')}</p>
  ${scheduleView()}
  <details data-external><summary>${t('USB или VPS по HTTPS','USB or HTTPS VPS')}</summary>
   <div class="split"><label>${t('Хранилище','Storage')}<select name="kind"><option value="usb">USB</option><option value="dav">VPS · WebDAV</option></select></label>
   <label data-usb>${t('Накопитель','Drive')}<select name="volume"></select></label></div>
   <div data-dav hidden><label>${t('Папка WebDAV на VPS','WebDAV folder on VPS')}<input type="url" name="url" placeholder="https://files.example.org/backups/" autocomplete="off"></label>
    <div class="split"><label>${t('Логин WebDAV','WebDAV user')}<input name="user" autocomplete="off"></label>
    <label>${t('Пароль WebDAV','WebDAV password')}<input type="password" name="password" autocomplete="new-password"></label></div>
   </div>
   <label>${t('Пароль архива, от 12 символов','Archive password, 12 or more characters')}<input type="password" name="passphrase" autocomplete="new-password" maxlength="128"></label>
   <p class="muted small">${t('При ручном копировании пароли не сохраняются. Используйте доверенную сеть или HTTPS для входа в панель.','Manual backups do not save passwords. Use a trusted network or HTTPS to access this panel.')}</p>
   <h3>${t('Создать копию','Create backup')}</h3>
   <label>${t('Источник','Source')}<select name="source"></select></label>
   <div class="form-actions">${button('save',t('Записать и проверить','Save and verify'),true)}${button('fleet',t('Выбрать другой роутер','Choose another router'))}</div>
   <p data-scope class="muted small"></p>
   <h3>${t('Архивы в хранилище','Stored backups')}</h3>
   ${button('list',t('Показать копии','List backups'))}
   <div data-files hidden>
    <label>${t('Копия','Backup')}<select name="file"></select></label>
    <div class="form-actions">${button('verify',t('Проверить и сравнить с роутером','Verify and compare with router'))}${button('import',t('Импортировать','Import'))}</div>
    <div data-pair><label>${t('Сравнить с копией','Compare with backup')}<select name="other"></select></label>
    ${button('compare',t('Сравнить копии','Compare backups'))}</div>
   </div>
  </details>
  <p role="status" class="muted" data-store-status></p><div data-store-diff></div>
 </section>`}
 function local(items){
  const root=document.querySelector('#backup-storage');
  if(!root)return;
  const rows=items.filter(x=>x&&!x.damaged&&/^[a-f0-9]{24}$/.test(x.id));
  const options=()=>rows.map(r=>new Option([date(r.created_at),r.settings?.hostname,r.id.slice(-6)].filter(Boolean).join(' · '),r.id));
  root.querySelector('[data-local]').hidden=rows.length<2;
  for(const name of ['first','second']){
   const select=root.querySelector('[name="'+name+'"]');
   select.replaceChildren(...options());select.selectedIndex=name==='first'?0:1;
  }
  const src=root.querySelector('[name=source]');
  for(const el of [...src.options])if(el.value.startsWith('local:'))el.remove();
  for(const option of options()){option.value='local:'+option.value;src.add(option)}
 }
 function scheduleBind(box){
  if(!box)return;
  const input=k=>box.querySelector('[name="daily_'+k+'"]');
  const action=k=>box.querySelector('[data-remote="'+k+'"]');
  const note=box.querySelector('[data-schedule-state]'),info=box.querySelector('[data-schedule-info]'),fields=box.querySelector('[data-schedule-fields]');
  let state=null,started=0;
  function clear(){for(const key of ['url','user','password','passphrase'])input(key).value=''}
  function controls(){
   const on=!!state?.enabled,ready=!!state?.realm&&!state?.broken&&(!on||state.same_profile);
   action('run').hidden=!on||!ready;
   action('stop').hidden=!on&&!state?.broken;
   action('save').textContent=on?t('Создать копию и изменить','Back up and update'):t('Создать копию и включить','Back up and enable');
   fields.hidden=!ready;
  }
  function render(s){
   if(typeof s?.enabled!=='boolean'||!s.revision)throw Error(t('Не удалось прочитать расписание.','Cannot read the schedule.'));
   state=s;
   controls();
   if(s.broken){note.textContent=t('Файл расписания повреждён или недоступен. Отключите расписание и настройте его заново.','Schedule unavailable or damaged. Disable it and configure it again.');return}
   if(!s.enabled){note.textContent=s.realm?t('Расписание выключено.','Schedule disabled.'):t('Для настройки подключите Tailscale.','Connect Tailscale before setup.');return}
   input('utc').value=s.utc;input('days').value=String(s.days);
   const infoText=[t('Ежедневно в ','Daily at ')+s.utc+' UTC',t('Срок хранения в днях — ','Retention in days — ')+s.days,t('Последняя проверенная копия — ','Last verified backup — ')+date(s.verified)];
   if(s.file)infoText.push(s.file);
   if(s.same_profile)infoText.push(t('Следующий запуск — ','Next run — ')+date(s.next));
   info.textContent=infoText.join(' · ');info.style.overflowWrap='anywhere';
   note.textContent=!s.same_profile?t('Нет исходного профиля. Задание приостановлено.','Original profile unavailable. Backups paused.'):
    s.issue==='cleanup'?t('Копия проверена. Некоторые старые архивы сохранены. Проверьте ETag и право DELETE на VPS.','Backup verified. Some expired files remain. Check ETags and DELETE permission on the VPS.'):
    s.issue==='full'?t('Журнал хранения заполнен. Проверьте оставшиеся файлы и настройте расписание заново.','Retention log full. Review remaining files and reconfigure the schedule.'):
    s.issue?t('Последняя попытка не подтверждена. Проверьте папку и доступ к VPS.','Last attempt unconfirmed. Check the VPS folder and access.'):
     t('Копия проверена. Расписание включено.','Backup verified. Schedule enabled.');
  }
  async function send(op){
   if(!box.open||!box.isConnected||session?.role!=='owner'||started)return;
   const body={op};
   if(op!=='view'){
    if(!state)return;
    Object.assign(body,{revision:state.revision,realm:state.realm,confirmed:true});
    if(op==='save'){
     for(const field of fields.querySelectorAll('input'))if(!field.reportValidity())return;
     if([...input('passphrase').value].length<12){note.textContent=t('Введите пароль архива от 12 символов.','Enter an archive password of at least 12 characters.');return}
     Object.assign(body,{utc:input('utc').value,days:Number(input('days').value),url:input('url').value.trim(),user:input('user').value,password:input('password').value,passphrase:input('passphrase').value});
    }
    const prompt=op==='stop'?t('Отключить расписание и удалить сохранённые реквизиты? Файлы на VPS останутся.','Disable the schedule and forget saved credentials? Existing files will remain on the VPS.'):
     op==='run'?t('Создать проверенную копию сейчас и применить срок хранения?','Create and verify a backup now and apply retention?'):
     t('Записать копию на VPS, сохранить пароли на роутере и включить ежедневное копирование с указанным сроком хранения?','Back up to the VPS now, save credentials on this router and enable daily backups with the selected retention period?');
    if(!confirm(prompt))return;
   }
   const request=new AbortController();started=request;
   note.textContent=t('Проверяю…','Checking…');info.textContent='';
   for(const c of box.querySelectorAll('button,input'))c.disabled=true;
   try{
    const s=await api('/api/backup-schedule',body,AbortSignal.any([request.signal,AbortSignal.timeout(60000)]));
    if(box.isConnected&&box.open&&started===request&&session?.role==='owner')render(s);
   }catch(e){
    if(started===request){state=null;controls();note.textContent=e.message+' '+t('Нажмите «Обновить» для сверки.','Press Refresh to check the status.')}
   }finally{
    if(started===request){
     started=null;clear();
     for(const c of box.querySelectorAll('button,input'))c.disabled=false;
    }
   }
  }
  for(const b of box.querySelectorAll('[data-remote]'))b.onclick=()=>send(b.dataset.remote);
  controls();
  box.ontoggle=()=>{
   if(box.open){void send('view');return}
   if(started)started.abort();
   started=null;state=null;clear();controls();info.textContent='';note.textContent='';
  }
 }
 function bind(){
  const root=document.querySelector('#backup-storage');
  if(!root)return;
  const el=k=>root.querySelector('[data-'+k+']'),input=k=>root.querySelector('[name="'+k+'"]');
  const val=k=>input(k).value,note=el('store-status'),diff=el('store-diff');
  const active=()=>root.isConnected&&session.authenticated;
  const call=q=>api('/api/backup-store',q,AbortSignal.timeout(60000));
  let realm='',busy=false;
  input('source').add(new Option(t('Текущие настройки роутера','Current router settings'),''));
  function scope(){
   el('scope').textContent=val('source').startsWith('peer:')?
    t('Удалённо копируются только приём DNS и маршрутов, SNAT и фильтрация соединений.','Remote copies include only DNS and route acceptance, SNAT and stateful filtering.'):
    t('Настройки клиента и подсети без учётных данных и выбора Exit Node.','Client settings and subnets without credentials or Exit Node selection.');
  }
  function show(files){
   el('files').hidden=!files.length;el('pair').hidden=files.length<2;
   for(const name of ['file','other']){
    input(name).replaceChildren(...files.map(f=>new Option(f,f)));
    input(name).selectedIndex=name==='file'?0:1;
   }
  }
  function showDiff(rows){
   const value=x=>typeof x==='boolean'?(x?t('Включено','On'):t('Выключено','Off')):Array.isArray(x)?x.join(', '):x??'—';
   const titles={...labels,hostname:t('Имя устройства','Hostname'),routes:t('Подсети','Subnets'),netfilter:'Netfilter'};
   diff.innerHTML=rows.length?rows.map(r=>`<p><b>${E(titles[r.name]||r.name)}</b><br>${E(value(r.before))} → ${E(value(r.after))}</p>`).join(''):
    '<p>'+t('Параметры совпадают.','Settings match.')+'</p>';
  }
  async function run(op){
   if(busy||!active())return;
   if(op==='import'&&!confirm(t('Добавить копию в локальный список? Применение настроек потребует отдельного подтверждения.','Import to local backups? Applying settings requires a separate confirmation.')))return;
   busy=true;
   const controls=[...root.querySelectorAll('input,button,select')].filter(c=>!c.closest('[data-scheduled]'));
   controls.forEach(c=>c.disabled=true);
   note.textContent=t('Проверяю…','Checking…');diff.replaceChildren();
   try{
    if(op==='options'){
     const res=await call({op});
     if(!active()||!el('external').open)return;
     input('volume').replaceChildren(...res.volumes.map(v=>new Option(v.name,v.id)));
     note.textContent=res.volumes.length?'':t('USB-накопители не найдены.','No USB drives found.');return;
    }
    if(op==='fleet'){
     const fleet=await api('/api/fleet');
     if(!active())return;
     realm=fleet.realm;
     const src=input('source');
     for(const opt of [...src.options])if(opt.value.startsWith('peer:'))opt.remove();
     const peers=fleet.peers.filter(p=>fleet.ready&&p.online&&p.role==='admin'&&p.status==='ready');
     for(const r of peers)src.add(new Option(r.name+' · '+r.ip,'peer:'+r.id));
     note.textContent=peers.length?t('Выберите источник в списке.','Select a source above.'):t('Нет доступных роутеров с правами администратора.','No routers with administrator access available.');
     scope();src.focus();return;
    }
    if(op==='local-diff'){
     const res=await call({op,first:val('first'),second:val('second')});
     if(active()){note.textContent='';showDiff(res.changes)}return;
    }
    const kind=val('kind');
    const req=kind==='usb'?{op,kind,volume:val('volume')}:{op,kind,url:val('url').trim(),user:val('user'),password:val('password')};
    if(op!=='list'){
     req.passphrase=val('passphrase');
     if([...req.passphrase].length<12)throw Error(t('Введите пароль архива от 12 символов.','Enter an archive password of at least 12 characters.'));
     if(op==='save'){
      const source=val('source');
      if(source.startsWith('peer:'))Object.assign(req,{source:source.slice(5),realm});
      if(source.startsWith('local:'))req.backup=source.slice(6);
     }else req.file=val('file');
     if(op==='compare')req.other=val('other');
     if(op==='import')req.confirmed=true;
    }
    const res=await call(req);
    if(!active())return;
    if(op==='list'){
     show(res.files);note.textContent=res.files.length?'':t('Копий пока нет.','No backups yet.');return;
    }
    if(res.verified!==true)throw Error(t('Проверка не пройдена.','Verification failed.'));
    if(op==='save'){
     show([res.file,...Array.from(input('file').options,x=>x.value).filter(x=>x!==res.file)]);
     note.textContent=t('Копия записана и проверена.','Backup saved and verified.');
    }else if(op==='import'){
     note.textContent=t('Копия добавлена. Для применения нажмите «Восстановить» в списке выше.','Backup imported. Select Restore in the list above to apply it.');
     await loadBackups();
    }else{note.textContent=t('Целостность подтверждена.','Integrity verified.');showDiff(res.changes)}
   }catch(e){if(active())note.textContent=e.message}
   finally{busy=false;controls.forEach(c=>c.disabled=false)}
  }
  el('external').ontoggle=()=>{
   if(el('external').open){if(val('kind')==='usb')void run('options')}
   else{input('password').value='';input('passphrase').value='';show([]);diff.replaceChildren();note.textContent=''}
  };
  root.onchange=e=>{
   if(e.target.closest('[data-scheduled]'))return;
   diff.replaceChildren();note.textContent='';
   if(['kind','volume','url','user'].includes(e.target.name))show([]);
   if(e.target.name==='kind'){el('dav').hidden=val('kind')!=='dav';el('usb').hidden=!el('dav').hidden}
   scope();
  };
  for(const b of root.querySelectorAll('[data-store]'))b.onclick=()=>run(b.dataset.store);
  scheduleBind(el('scheduled'));decorateFields(root);scope();
 }
 return {view,bind,local};
})();
