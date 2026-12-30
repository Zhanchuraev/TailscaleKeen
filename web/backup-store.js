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
  <p class="muted small">${t('Копии зашифрованы. Сохраните пароль отдельно. На новом роутере откройте то же хранилище, выберите копию и нажмите «Перенести на этот роутер».','Backups are encrypted. Keep the password separately. On a replacement router open this storage, select the backup and choose “Transfer to this router”.')}</p>
  ${scheduleView()}
  <div class="form-actions"><button type="button" data-migration>${t('Перенос на новый роутер','New router wizard')}</button></div>
  <details data-external><summary>${t('USB или VPS по HTTPS','USB or HTTPS VPS')}</summary>
   <p data-wizard role="status" hidden></p>
   <div class="split"><label>${t('Хранилище','Storage')}<select name="kind"><option value="usb">USB</option><option value="dav">VPS · WebDAV</option></select></label>
   <label data-usb>${t('Накопитель','Drive')}<select name="volume"></select></label></div>
   <div data-dav hidden><label>${t('Папка WebDAV на VPS','WebDAV folder on VPS')}<input type="url" name="url" placeholder="https://files.example.org/backups/" autocomplete="off"></label>
    <div class="split"><label>${t('Логин WebDAV','WebDAV user')}<input name="user" autocomplete="off"></label>
    <label>${t('Пароль WebDAV','WebDAV password')}<input type="password" name="password" autocomplete="new-password"></label></div>
   </div>
   <label>${t('Пароль архива, от 12 символов','Archive password, 12 or more characters')}<input type="password" name="passphrase" autocomplete="new-password" maxlength="128"></label>
   <p class="muted small">${t('При ручном копировании пароли не сохраняются. Используйте доверенную сеть или HTTPS для входа в панель.','Manual backups do not save passwords. Use a trusted network or HTTPS to access this panel.')}</p>
   <div data-original><h3>${t('Создать копию','Create backup')}</h3>
   <label>${t('Источник','Source')}<select name="source"></select></label>
   <div class="form-actions">${button('save',t('Записать и проверить','Save and verify'),true)}${button('fleet',t('Выбрать другой роутер','Choose another router'))}</div>
   <p data-scope class="muted small"></p></div>
   <h3>${t('Архивы в хранилище','Stored backups')}</h3>
   ${button('list',t('Показать копии','List backups'))}
   <div data-files hidden>
    <label>${t('Копия','Backup')}<select name="file"></select></label>
    <div class="form-actions">${button('verify',t('Проверить и сравнить с роутером','Verify and compare with router'))}${button('transfer',t('Перенести на этот роутер','Transfer to this router'))}${button('import',t('Импортировать','Import'))}</div>
    <div data-pair><label>${t('Сравнить с копией','Compare with backup')}<select name="other"></select></label>
    <label>${t('Пароль второй копии, если отличается','Second backup password, if different')}<input type="password" name="other_passphrase" autocomplete="new-password" maxlength="128"></label>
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
  let realm='',busy=false,transfer='',wizard=false;
  function step(index){
   const lines=[
    t('На новом роутере откройте USB или WebDAV с зашифрованной копией .tskb. Нажмите «Показать копии».','Open the USB or WebDAV location of your .tskb archive on the new router. Choose List backups.'),
    t('Введите пароль архива. Выберите копию и нажмите «Перенести на этот роутер». Проверка не меняет сеть.','Enter the archive password. Pick a backup and choose Transfer to this router. Verification leaves the network unchanged.'),
    t('Сравните настройки и отметьте только нужные изменения. Имя пользователя и ключи устройства останутся прежними.','Compare settings and select the changes. The login and device keys are kept.'),
    t('Проверьте план и подтвердите применение отдельно. Если доступ пропадёт, используйте локальный вход и сохранённую копию.','Review the plan before confirming. If access drops, use local login and the safety backup.')];
   el('wizard').hidden=!wizard;
   el('wizard').textContent=wizard?(index+1)+' / 4 · '+lines[index]:'';
   el('original').hidden=wizard;
   for(const k of ['verify','import','compare'])root.querySelector('[data-store='+k+']').hidden=wizard;
   if(wizard)el('pair').hidden=true;
   else el('pair').hidden=input('file').options.length<2;
   el('migration').textContent=wizard?t('Выйти из мастера','Leave wizard'):t('Перенос на новый роутер','New router wizard');
  }
  el('migration').onclick=()=>{
   if(busy)return;
   wizard=!wizard;transfer='';show([]);diff.replaceChildren();note.textContent='';step(0);
   if(wizard){el('external').open=true;el('wizard').scrollIntoView({block:'nearest'})}
  };
  input('source').add(new Option(t('Текущие настройки роутера','Current router settings'),''));
  function scope(){
   el('scope').textContent=val('source').startsWith('peer:')?
    t('С соседнего роутера можно сохранить настройки клиента и частные подсети. Точный состав зависит от версии панели и доступности маршрутов. После записи он появится ниже.','Remote backups include client settings and private subnets. The fields depend on the panel version and route availability. The saved fields appear below.'):
    t('Настройки клиента и подсети без учётных данных и выбора Exit Node.','Client settings and subnets without credentials or Exit Node selection.');
  }
  function show(files){
   input('other_passphrase').value='';
   el('files').hidden=!files.length;el('pair').hidden=files.length<2;
   for(const name of ['file','other']){
    input(name).replaceChildren(...files.map(f=>new Option(f,f)));
    input(name).selectedIndex=name==='file'?0:1;
   }
  }
  const titles={...labels,hostname:t('Имя устройства','Hostname'),routes:t('Подсети','Subnets'),netfilter:'Netfilter'};
  const title=name=>Object.hasOwn(titles,name)?titles[name]:name;
  function diffValue(r){
   const value=x=>typeof x==='boolean'?(x?t('Включено','On'):t('Выключено','Off')):Array.isArray(x)?x.join(', '):x??'—';
   if(r.name!=='routes'||!Array.isArray(r.before)||!Array.isArray(r.after))return E(value(r.before))+' → '+E(value(r.after));
   const a=new Set(r.before),b=new Set(r.after);
   const delta=(x,y,label)=>{
    const items=[...x].filter(k=>!y.has(k));
    if(!items.length)return '';
    const text=E(label)+' · '+items.length;
    return items.length>12?`<details><summary>${text}</summary>${E(items.join(', '))}</details>`:`<span>${text} · ${E(items.join(', '))}</span>`;
   };
   return [delta(b,a,t('Добавлено','Added')),delta(a,b,t('Удалено','Removed'))].filter(Boolean).join('<br>');
  }
  function showDiff(rows,caption){
   diff.innerHTML='<h3>'+E(caption)+'</h3>'+(rows.length?rows.map(r=>`<p><b>${E(title(r.name))}</b><br>${diffValue(r)}</p>`).join(''):
    '<p>'+t('Параметры совпадают.','Settings match.')+'</p>');
  }
  function showTransfer(s){
   transfer=s.revision;
   diff.innerHTML=`<h3>${t('Перенос на этот роутер','Transfer to this router')}</h3>
    <p>${t('Выберите изменения. Имя устройства, SSH и Netfilter могут повлиять на доступ. Убедитесь, что подсети доступны на новом роутере. Его действующие маршруты сохранятся.','Select the changes. The hostname, SSH and Netfilter can affect access. Check that the new router can reach the subnets. Its existing routes will be kept.')}</p>
    ${s.conflict?'<p class="note warn">'+t('Подсети пропущены из-за пересечения, блокировки или лимита. Проверьте раздел маршрутов.','Subnets skipped due to overlap, a lock or a limit. Review your routes.')+'</p>':''}
    ${s.skipped?'<p>'+t('Внешние и служебные маршруты пропущены','External and special routes skipped')+' · '+E(s.skipped)+'</p>':''}
    ${s.changes.length?s.changes.map(r=>`<div><label class="check-row"><input type="checkbox" data-transfer-field value="${E(r.name)}">${E(title(r.name))}</label><div class="muted small">${diffValue(r)}</div></div>`).join(''):'<p>'+t('Нет изменений для переноса.','No changes available to transfer.')+'</p>'}
    ${s.changes.length?`<p class="muted small">${t('Перед применением панель сохранит копию текущих настроек и покажет итоговый план. Ключи, учётные записи и выбор Exit Node не переносятся.','The panel will save your current settings and show a final plan before applying. Keys, accounts and Exit Node selections stay on the original device.')}</p>
    <button type="button" class="primary" data-store="prepare" disabled>${t('Сохранить копию и проверить перенос','Back up and review transfer')}</button>`:''}`;
   const next=diff.querySelector('[data-store=prepare]');
   if(!next)return;
   for(const field of diff.querySelectorAll('[data-transfer-field]'))field.onchange=()=>next.disabled=!diff.querySelector('[data-transfer-field]:checked');
   next.onclick=()=>run('prepare');
  }
  async function run(op){
   if(busy||!active())return;
   if(op==='import'&&!confirm(t('Добавить копию в локальный список? Применение настроек потребует отдельного подтверждения.','Import to local backups? Applying settings requires a separate confirmation.')))return;
   const keys=Array.from(diff.querySelectorAll('[data-transfer-field]:checked'),x=>x.value);
   if(op==='prepare'&&(!transfer||!keys.length))return;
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
     if(active()){note.textContent='';showDiff(res.changes,t('Исходная копия → вторая копия','Original backup → second backup'))}return;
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
     if(op==='compare'){
      req.other=val('other');
      if(req.other===req.file)throw Error(t('Выберите две разные копии.','Select two different backups.'));
      if(val('other_passphrase'))req.other_passphrase=val('other_passphrase');
      input('other_passphrase').value='';
     }
     if(op==='prepare')Object.assign(req,{revision:transfer,fields:keys,confirmed:true});
     if(op==='import')req.confirmed=true;
    }
    const res=await call(req);
    if(!active()||!el('external').open)return;
    if(op==='list'){
     show(res.files);step(res.files.length?1:0);note.textContent=res.files.length?'':t('Копий пока нет.','No backups yet.');return;
    }
    if(res.verified!==true)throw Error(t('Проверка не пройдена.','Verification failed.'));
    if(op==='save'){
     show([res.file,...Array.from(input('file').options,x=>x.value).filter(x=>x!==res.file)]);
     note.textContent=t('Копия записана и проверена.','Backup saved and verified.');
     if(Array.isArray(res.fields))diff.textContent=res.fields.map(title).join(' · ');
    }else if(op==='transfer'){
     note.textContent=t('Целостность подтверждена.','Integrity verified.');showTransfer(res);step(2);
    }else if(op==='prepare'){
     note.textContent=t('Исходные настройки сохранены. Копия','Original settings saved. Backup')+' · '+res.safety.slice(-6);
     step(3);
     await loadBackups();
     if(active()&&el('external').open)await plan('restore',{backup:res.backup});
    }else if(op==='import'){
     note.textContent=t('Копия добавлена. Для применения нажмите «Восстановить» в списке выше.','Backup imported. Select Restore in the list above to apply it.');
     await loadBackups();
    }else{
     note.textContent=t('Целостность подтверждена.','Integrity verified.');
     showDiff(res.changes,op==='compare'?t('Сравниваемая копия → выбранная копия','Compared backup → selected backup'):t('Этот роутер → архив','This router → backup'));
     if(Array.isArray(res.fields)){const p=document.createElement('p');p.className='muted small';p.textContent=t('В архиве','Archived')+' · '+res.fields.map(title).join(' · ');diff.prepend(p)}
    }
   }catch(e){if(active())note.textContent=e.message==='Для этой копии выберите «Перенести на этот роутер», чтобы сохранить его действующие маршруты.'?t(e.message,'Choose “Transfer to this router” for this archive to keep existing routes.'):e.message}
   finally{busy=false;controls.forEach(c=>c.disabled=false)}
  }
  el('external').ontoggle=()=>{
   if(el('external').open){if(val('kind')==='usb')void run('options')}
   else{input('password').value='';input('passphrase').value='';wizard=false;show([]);step(0);diff.replaceChildren();note.textContent=''}
  };
  root.onchange=e=>{
   if(e.target.closest('[data-scheduled]')||e.target.matches('[data-transfer-field]'))return;
   if(['file','other'].includes(e.target.name))input('other_passphrase').value='';
   transfer='';
   diff.replaceChildren();note.textContent='';
   if(['kind','volume','url','user'].includes(e.target.name))show([]);
   if(wizard)step(input('file').options.length?1:0);
   if(e.target.name==='kind'){el('dav').hidden=val('kind')!=='dav';el('usb').hidden=!el('dav').hidden}
   scope();
  };
  for(const b of root.querySelectorAll('[data-store]'))b.onclick=()=>run(b.dataset.store);
  scheduleBind(el('scheduled'));decorateFields(root);scope();
 }
 return {view,bind,local};
})();
const rescueGuide=(()=>{
 const t=serveText;
 function view(){
  if(session.role!=='owner')return '';
  return rescuePanelView()+`<section class="surface" id="rescue-guide"><details><summary>${t('Аварийная копия Entware и startup-config','Emergency Entware and startup-config backup')}</summary>
   <p>${t('Команды для Bash на доверенном ПК с SSH и age. Архив содержит ключи и пароли. Перед копированием остановите запись в файлы. Сохраните пароль age отдельно.','Run in Bash on a trusted PC with SSH and age. The archive contains keys and passwords. Pause file changes first. Keep the age password separately.')}</p>
   <div class="split"><label>IPv4<input data-rescue-ip maxlength="15" placeholder="192.168.1.1"></label>
   <label>${t('Порт SSH','SSH port')}<input data-rescue-port type="number" min="1" max="65535" value="222"></label></div>
   <label>${t('Имя второго накопителя в /tmp/mnt','Second drive name under /tmp/mnt')}<input data-rescue-drive maxlength="64" placeholder="USB2"></label>
   <p class="muted small">${t('Проверка сверяет модель, версию ОС и архитектуру. Распаковка в новую закрытую папку на отдельном диске не меняет роутер. Прошивка, содержимое общих папок и внешние службы в копию не входят.','Verification checks model, OS version and architecture. Extraction to a new private directory on another drive leaves the router unchanged. Firmware, shared data and external services are excluded.')}</p>
   <p data-rescue-error role="status"></p><div data-rescue-list></div>
  </details></section>`;
 }
 function bind(){
  const root=$('#rescue-guide');if(!root)return;
  const ip=root.querySelector('[data-rescue-ip]'),port=root.querySelector('[data-rescue-port]'),drive=root.querySelector('[data-rescue-drive]'),list=root.querySelector('[data-rescue-list]'),error=root.querySelector('[data-rescue-error]');
  const valid=s=>s.split('.').length===4&&s.split('.').every(x=>/^(0|[1-9]\d{0,2})$/.test(x)&&Number(x)<=255);
  if(valid(location.hostname))ip.value=location.hostname;
  const file='tsk-'+new Date().toISOString().replace(/\D/g,'').slice(0,14)+'.tar.gz.age';
  function paint(){
   list.replaceChildren();error.textContent='';
   if(!valid(ip.value)||!/^\d{1,5}$/.test(port.value)||Number(port.value)<1||Number(port.value)>65535){
    error.textContent=t('Укажите IPv4 и порт SSH.','Enter an IPv4 address and SSH port.');return;
   }
   const cmd=`ssh -T -p ${port.value} root@${ip.value} /opt/bin/tailscalekeen rescue`;
   const commands=[[t('Создать зашифрованную копию','Create encrypted archive'),`(set -eo pipefail; set -C; umask 077; ${cmd} create --stdout | age -p > ${file})`],
    [t('Проверить копию','Verify the archive'),`(set -o pipefail; age -d ${file} | ${cmd} verify)`]];
   if(/^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$/.test(drive.value))commands.push([t('Распаковать на второй накопитель','Extract to second drive'),`(set -o pipefail; age -d ${file} | ${cmd} restore /tmp/mnt/${drive.value})`]);
   else if(drive.value)error.textContent=t('Для диска допустимы латинские буквы, цифры, дефис, точка и подчёркивание.','Use a drive name with letters, digits, dot, underscore or hyphen.');
   for(const [caption,line] of commands){
    const row=document.createElement('p'),label=document.createElement('strong'),code=document.createElement('code'),copy=document.createElement('button');
    label.textContent=caption;code.textContent=line;copy.type='button';copy.textContent=t('Скопировать','Copy');
    copy.onclick=async()=>{try{if(window.isSecureContext&&navigator.clipboard?.writeText)await navigator.clipboard.writeText(line);else copySelection(line,code);toast(t('Команда скопирована','Command copied'))}catch{toast(t('Выделите команду и скопируйте вручную.','Select and copy the command manually.'),true)}};
    row.append(label,code,copy);list.append(row);
   }
  }
  root.oninput=paint;paint();rescuePanelBind();
 }
 return {view,bind};
})();
function rescuePanelView(){
 const t=serveText;
 if(session.role!=='owner')return '';
 return `<section class="surface" id="rescue-usb"><details><summary>${t('Перенос и восстановление Entware с USB','Migrate or recover Entware from USB')}</summary>
  <h3>${t('1. Подготовьте накопитель','1. Prepare the drive')}</h3>
  <p>${t('На исходном роутере создайте копию на отдельном диске с правами Linux. Подключите его к новому роутеру с работающей панелью. Диск рабочей Entware исключён.','Create a backup on a separate Linux-compatible drive on the source router. Connect it to the replacement router with the panel already running. The active Entware drive is excluded.')}</p>
  <p class="note warn">${t('Локальные копии и распакованные файлы содержат ключи и пароли без шифрования. Используйте личный диск без сетевого доступа. Для хранения с паролем выберите инструкцию по SSH ниже.','The local archive and restored files contain unencrypted keys and passwords. Use a private drive without network shares. For encrypted storage, follow the SSH guide below.')}</p>
  <label>${t('Накопитель','Drive')}<select data-r-volume></select></label>
  <div class="form-actions"><button type="button" data-r-action="reload">${t('Обновить','Refresh')}</button><button type="button" data-r-action="create" disabled>${t('Создать локальную копию','Create local backup')}</button></div>
  <p data-r-space class="muted small"></p>
  <details><summary>${t('Поместится ли полный образ USB?','Will a full USB disk image fit?')}</summary>
   <p data-r-image aria-live="polite"></p>
   <p class="muted small">${t('Это оценка места для всех разделов, включая свободное пространство. Для точной копии подключите отключённый диск к компьютеру и снимайте образ без записи на исходный диск. Панель не читает секторы и не отключает USB.','The estimate covers all partitions and unused sectors. Create the image offline on a computer with the source unmounted and read-only. This check neither reads raw sectors nor unmounts USB devices.')}</p>
  </details>
  <details data-usb-offline><summary>${t('Образ USB и замена диска','USB image and disk replacement')}</summary>
   <p>${t('На отдельном компьютере Linux соберите tsk-usb-image. Остановите службы и безопасно извлеките диск. Все его разделы на компьютере должны быть отключены. Образ включает ключи и свободные секторы, храните его на защищённом диске.','Build tsk-usb-image on a separate Linux computer. Stop services and safely eject the drive. Unmount every partition. Store the image securely, including keys and unused sectors.')}</p>
   <a href="https://github.com/Zhanchuraev/TailscaleKeen/blob/v14.6.0/docs/usb-146.ru.md" target="_blank" rel="noopener noreferrer">${t('Подготовка Linux','Prepare Linux')}</a>
   <p><code>lsblk -o NAME,TRAN,SERIAL,SIZE,LOG-SEC,MOUNTPOINTS</code></p>
   <label>${t('Операция','Operation')}<select data-usb-mode><option value="create">${t('Создать образ','Create image')}</option><option value="plan">${t('Проверить замену диска','Plan disk replacement')}</option></select></label>
   <label>${t('Путь к целому USB-диску на Linux','Whole USB disk path on Linux')}<input data-usb-device placeholder="/dev/sdb" autocomplete="off" dir="ltr" maxlength="10"></label>
   <div data-usb-commands aria-live="polite"></div>
  </details>
  <div data-r-input hidden>
   <h3>${t('2. Проверьте копию на целевом роутере','2. Check the backup on the destination router')}</h3>
   <details><summary>${t('Перенести файл .age с компьютера','Stage an .age file from a computer')}</summary>
    <p>${t('Укажите адрес и порт SSH в инструкции ниже. В Bash замените backup.age на имя своего файла. После переноса обновите список.','Set the SSH address and port in the guide below. In Bash replace backup.age with your filename. Refresh after staging.')}</p>
    <code data-r-stage></code></details>
   <label>${t('Архив в .tsk-recovery','Archive in .tsk-recovery')}<select data-r-file></select></label>
   <div class="form-actions"><button type="button" data-r-action="verify" disabled>${t('Проверить готовность','Check readiness')}</button></div>
  </div>
  <p role="status" data-r-note></p>
  <div data-r-output hidden>
   <div class="split">
    <div><strong>${t('В архиве','Backup')}</strong><p data-r-source></p></div>
    <div><strong>${t('Этот роутер','This router')}</strong><p data-r-check></p></div>
   </div>
   <p data-r-match></p><p data-r-totals class="muted small"></p>
   <p data-r-inventory></p>
   <details data-r-packages hidden><summary>${t('Сравнить пакеты Entware','Compare Entware packages')}</summary>
    <div class="table-wrap"><table class="table"><thead><tr><th>${t('Пакет','Package')}</th><th>${t('В архиве','Backup')}</th><th>${t('На роутере','Router')}</th></tr></thead><tbody data-r-rows></tbody></table></div>
    <p data-r-limit class="muted small"></p>
   </details>
   <p data-r-digest class="muted small" hidden></p>
   <div data-r-choose>
    <h3>${t('3. Подготовьте файлы на USB','3. Stage the files on USB')}</h3>
    <p>${t('Рабочая /opt и настройки роутера сохранятся. Полная распаковка включает программы и startup-config. Для переноса настроек будут отобраны только обычные файлы конфигурации и список пакетов, если он доступен.','Live /opt and router settings stay unchanged. Full extraction includes programs and startup-config. Migration selects ordinary configuration files and the package list when available.')}</p>
    <details data-r-selection hidden><summary>${t('Выбрать файлы для переноса','Choose settings to migrate')}</summary>
     <p class="muted small">${t('Выбор действует только для переноса настроек. Список пакетов включается отдельно. При полной распаковке будут извлечены все файлы.','Selection applies only to settings migration. A package list is included when available. Full extraction always restores every file.')}</p>
     <div class="form-actions"><button data-r-all type="button">${t('Выбрать все','Select all')}</button><button data-r-none type="button">${t('Снять выбор','Clear selection')}</button></div>
     <div data-r-files></div>
    </details>
    <p data-r-count class="muted small"></p>
    <div class="form-actions"><button type="button" data-r-action="restore" class="primary" disabled>${t('Распаковать полностью','Extract all')}</button>
    <button type="button" data-r-action="migrate" disabled>${t('Подготовить перенос настроек','Stage settings')}</button></div>
    <p data-r-advice class="muted small"></p>
   </div>
   <div data-r-finish hidden>
    <h3>${t('4. Завершите перенос вручную','4. Finish the migration manually')}</h3>
    <p data-r-readback></p>
    <p>${t('Установите недостающие пакеты из репозитория нового роутера. Сравните конфигурации в opt/etc и переносите их по одной после резервирования текущих настроек. Сохраните собственные ключи нового устройства. Проверьте службы и доступ до отключения старого роутера.','Install missing packages from the new router’s repository. Back up current settings and compare files in opt/etc one at a time. Keep the new device’s own keys. Check services and connectivity before taking the old router offline.')}</p>
   </div>
  </div>
 </details></section>`;
}
function rescuePanelBind(){
 const root=$('#rescue-usb');if(!root)return;
 const mode=root.querySelector('[data-usb-mode]'),disk=root.querySelector('[data-usb-device]'),cmds=root.querySelector('[data-usb-commands]');
 const guide=()=>{
  const path=disk.value.trim(),create=mode.value==='create';
  cmds.replaceChildren();
  if(!/^\/dev\/sd[a-z]{1,3}$/.test(path)){
   cmds.textContent=serveText('Укажите весь диск, без номера раздела.','Specify a whole disk without a partition number.');return;
  }
  const lines=create?[`sudo ./tsk-usb-image create ${path} router.img`,'sudo ./tsk-usb-image verify router.img']:['sudo ./tsk-usb-image verify router.img',`sudo ./tsk-usb-image plan router.img ${path}`];
  for(const line of lines){const row=document.createElement('p'),code=document.createElement('code');code.textContent=line;row.append(code);cmds.append(row)}
  const hint=document.createElement('p');hint.textContent=create?serveText('Сохраните router.img и router.img.json вместе. Сверьте SHA-256.','Keep router.img with router.img.json. Check SHA-256.'):serveText('Проверка ничего не записывает. Сверьте серийный номер и размер нового диска. Восстановление уничтожит все его данные.','Planning writes nothing. Check replacement serial number and capacity. Restoring will erase all data on that drive.');
  cmds.append(hint);
  if(!create){
   const consent=document.createElement('label'),check=document.createElement('input'),line=document.createElement('code');
   check.type='checkbox';consent.className='check-row';consent.append(check,serveText('Новый диск проверен. Показать команду стирания и восстановления','Replacement verified. Show erase and restore command'));
   check.onchange=()=>{line.textContent=check.checked?`sudo ./tsk-usb-image restore router.img ${path} ERASE-…`:''};
   cmds.append(consent,line);
   const p=document.createElement('p');p.textContent=serveText('Вместо ERASE-… вставьте код из результата plan.','Replace ERASE-… with the code printed by plan.');cmds.append(p);
  }
 };
 mode.onchange=disk.oninput=guide;guide();
 const t=serveText,pick=k=>root.querySelector('[data-r-'+k+']'),box=root.querySelector('details'),drive=pick('volume'),file=pick('file'),note=pick('note');
 const action=k=>root.querySelector('[data-r-action="'+k+'"]');
 const call=params=>api('/api/rescue',params,AbortSignal.timeout(15000));
 let rev='',busy=false,request=0,timer,full=false,portable=false,image=null,selection=null;
 function showImage(){
  const target=image?.targets?.[drive.value];
  const hints={same:t('Это другой раздел того же диска. Нужен отдельный диск.','This partition is on the source disk. Use a separate disk.'),
   space:t('Недостаточно места с запасом 64 МиБ.','Not enough space including the 64 MiB reserve.'),
   capacity:t('Места с запасом 64 МиБ достаточно. Проверьте предельный размер файла перед копированием.','Enough space including a 64 MiB reserve. Check file size limits before copying.'),
   fat:t('FAT не примет единый файл такого размера.','FAT cannot store a single file of this size.')};
  pick('image').textContent=image?.bytes?
   [t('Диск Entware','Entware disk')+' · '+size(image.bytes),target?t('Свободно','Available')+' · '+size(target.free):'',hints[target?.state]||t('Подключите независимый диск для оценки места.','Connect a separate disk to estimate available space.')].filter(Boolean).join(' · '):
   t('Не удалось определить физический USB-диск Entware.','Could not identify the Entware USB disk.');
 }
 function refreshSelection(){
  if(!selection)return;
  const rows=[...pick('files').querySelectorAll('input:checked')];
  const bytes=rows.reduce((n,x)=>n+Number(x.dataset.bytes),0);
  selection.ids=rows.map(x=>x.value);
  const needed=selection.overhead+bytes;
  portable=rows.length>0&&needed<=selection.free;
  pick('count').textContent=t('Выбрано','Selected')+' '+rows.length+' / '+selection.total+' · '+t('Нужно с запасом','Required with reserve')+' '+size(needed)+
    (rows.length&&needed>selection.free?t(' · Недостаточно места',' · Insufficient space'):'');
  controls();
 }
 function choose(r){
  selection=null;pick('selection').hidden=true;pick('selection').open=false;pick('files').replaceChildren();pick('count').textContent='';
  const digest=pick('digest');digest.hidden=!r.digest;
  digest.replaceChildren();
  if(/^[0-9a-f]{64}$/.test(r.digest||'')){
   digest.append(t('Контрольная сумма содержимого SHA-256','Content SHA-256')+' · ');
   for(const chunk of r.digest.match(/.{8}/g))digest.append(chunk,document.createElement('wbr'));
  }
  if(!r.settings||r.state==='restored')return;
  if(!Array.isArray(r.catalog)||r.catalog.length!==r.settings){
   pick('count').textContent=t('По отдельности можно выбрать до 256 конфигураций с короткими именами. Сейчас доступен перенос всего набора.','Selection requires up to 256 configurations with short names. The full set can still be migrated.');return;
  }
  const bytes=r.catalog.reduce((n,k)=>n+k.bytes,0);
  selection={total:r.settings,overhead:r.portableNeeded-bytes,free:r.free,ids:[]};
  for(const entry of r.catalog){
   const label=document.createElement('label'),x=document.createElement('input'),name=document.createElement('bdi');
   name.textContent=entry.name;label.className='check';x.type='checkbox';x.checked=true;
   x.value=String(entry.id);x.dataset.bytes=String(entry.bytes);label.append(x,name);
   pick('files').append(label);
  }
  pick('selection').hidden=false;refreshSelection();
 }
 pick('files').onchange=refreshSelection;
 for(const id of ['all','none'])pick(id).onclick=()=>{
  for(const el of pick('files').querySelectorAll('input'))el.checked=id==='all';
  refreshSelection();
 };
 const size=n=>Number.isFinite(n)?Math.ceil(n/1048576).toLocaleString(panelLanguage)+t(' МиБ',' MiB'):'—';
 const open=k=>k===request&&box.open&&root.isConnected&&session.role==='owner';
 function commands(){
  const ip=$('[data-rescue-ip]').value,port=$('[data-rescue-port]').value;
  const valid=ip.split('.').length===4&&ip.split('.').every(x=>/^(0|[1-9]\d{0,2})$/.test(x)&&Number(x)<=255)&&/^\d{1,5}$/.test(port)&&Number(port)>0&&Number(port)<=65535&&/^[a-f0-9]{64}$/.test(drive.value);
  pick('stage').textContent=valid?`(set -o pipefail; age -d backup.age | ssh -T -p ${port} root@${ip} /opt/bin/tailscalekeen rescue stage ${drive.value})`:t('Проверьте адрес и порт SSH ниже.','Check the SSH host and port below.');
 }
 function controls(){
  drive.disabled=busy||!drive.options.length;file.disabled=busy||!file.options.length;
  action('create').disabled=busy||!drive.value;
  action('verify').disabled=busy||!file.value;
  action('restore').disabled=busy||!rev||!full;
  action('migrate').disabled=busy||!rev||!portable;
  action('reload').disabled=busy;
  pick('input').hidden=!drive.value;commands();
 }
 function packageReport(p){
  pick('packages').open=false;
  pick('packages').hidden=!p?.count;
  pick('rows').replaceChildren();
  pick('limit').textContent='';
  if(!p?.count){
   pick('inventory').textContent=t('Нет читаемого списка пакетов opkg. Версии не проверены.','No readable opkg inventory. Versions were not checked.');
   return;
  }
  const comparison=p.compared?t('Отсутствуют','Missing')+' '+p.missing+' · '+t('Другие версии','Different versions')+' '+p.changed:t('Версии на роутере неизвестны','Local versions unknown');
  pick('inventory').textContent=t('Пакетов в копии','Packages in backup')+' '+p.count+' · '+comparison;
  for(const item of p.rows){
   const row=document.createElement('tr');
   for(const v of [item.name,item.archive,item.local||(p.compared?t('Нет','Missing'):'—')]){
    const c=document.createElement('td');c.textContent=v;row.append(c);
   }
   pick('rows').append(row);
  }
  if(p.rows.length<p.count)pick('limit').textContent=t('Показаны первые 256 записей. Полный список будет на USB.','First 256 entries shown. The full inventory will be on USB.');
 }
 function display(r){
  const messages={running:t('Выполняется. Не отключайте диск.','Working. Keep the drive connected.'),space:t('Недостаточно места с учётом резерва.','Insufficient free space including reserve.'),failed:t('Проверка не пройдена. Проверьте архив, доступность накопителя и права Linux.','Operation failed. Check the archive, drive and Linux permissions.'),incompatible:t('Модель, архитектура или прошивка отличаются. Используйте мастер переноса настроек.','Model, architecture or firmware mismatch. Use the settings migration wizard.'),saved:t('Архив создан и прочитан повторно. Проверьте готовность к распаковке.','Backup saved and read back. Check readiness before extraction.'),restored:t('Файлы восстановлены в ','Restored files to ')+(r.destination||''),verified:t('Целостность и совместимость подтверждены.','Integrity and compatibility verified.')};
  note.textContent=messages[r.state]||'';
  if(['verified','saved','restored'].includes(r.state)&&r.revision&&file.value===r.file&&r.volume===drive.value){
   const done=r.state==='restored',hw=m=>[m.model,m.arch,m.firmware].join(' · ');
   const allowed=r.compatible!==false;
   full=allowed&&r.free>=r.needed;
   portable=!!r.portable&&r.free>=r.portableNeeded;
   pick('output').hidden=false;
   pick('source').textContent=hw(r.source||r);
   pick('check').textContent=hw(r);
   pick('match').textContent=allowed?t('Модель, архитектура и прошивка совпадают.','Model, architecture and firmware match.'):t('Модель, архитектура или прошивка отличаются. Полная распаковка заблокирована.','Model, architecture or firmware differ. Full extraction is blocked.');
   if(!done)note.textContent=r.state==='saved'?t('Копия сохранена и проверена.','Backup saved and checked.'):t('Целостность архива подтверждена.','Archive integrity verified.');
   pick('totals').textContent=[r.items+t(' записей',' entries'),size(r.bytes),t('Программ','Programs')+' '+(r.programs??'—'),t('Конфигураций для переноса','Portable settings')+' '+(r.settings??'—')].join(' · ');
   packageReport(r.packages);choose(r);
   pick('choose').hidden=done;
   pick('finish').hidden=!done;
   if(done){
    pick('readback').textContent=[r.configsOnly?t('Подготовлены настройки.','Settings staged.'):t('Выполнена полная распаковка.','Full archive staged.'),r.readback?t('Записанные файлы прочитаны и сверены.','Written files read back and verified.'):'',r.selected?t('Конфигураций','Configurations')+' · '+r.selected:'',r.packages?.count?'entware-packages.tsv':''].join(' ');
    return;
   }
   const hints=[t('Свободно','Free')+' '+size(r.free)];
   if(allowed)hints.push(t('Полная распаковка','Full extraction')+' '+size(r.needed));
   if(r.portable)hints.push(t('Перенос настроек','Settings migration')+' '+size(r.portableNeeded));
   else hints.push(t('Нет конфигураций или списка пакетов для переноса.','No eligible configuration files or package inventory to migrate.'));
   if((allowed&&!full)||(r.portable&&!portable&&!selection))hints.push(messages.space);
   pick('advice').textContent=hints.join(' · ');
   if(full||portable||selection)rev=r.revision;
  }
 }
 async function run(op,job){
  if(busy||!box.open)return;
  if(op==='restore'&&(!rev||!full||!confirm(t('Повторно проверить копию и распаковать её в новую закрытую папку?','Reverify and extract this archive into a new private folder?'))))return;
  if(op==='migrate'&&(!rev||!portable||!confirm(t('Проверить копию и подготовить перенос настроек в новой закрытой папке USB? Содержимое может включать пароли.','Verify the archive and stage settings in a new private USB folder? Files may contain passwords.'))))return;
  if(op==='create'&&!confirm(t('Сохранить незашифрованную системную копию на личном накопителе? Убедитесь, что к диску нет сетевого доступа.','Save a plaintext system backup to your private drive? Make sure it is not shared.')))return;
  const k=++request,previous=rev;
  clearTimeout(timer);timer=null;busy=true;rev='';pick('output').hidden=true;note.textContent=t('Проверяю…','Checking…');controls();
  try{
   let r;
   if(op==='reload'){
    const v=await call({op:'options'});if(!open(k))return;
    const prev=v.status.volume||drive.value;
    drive.replaceChildren(...v.volumes.map(x=>new Option(x.name,x.id)));
    if(v.volumes.some(x=>x.id===prev))drive.value=prev;
    r=v.status;image=v.image;showImage();
   }else if(op==='view')r=await call({op});
   else if(op!=='list'){
    const payload={op,volume:drive.value};
    if(op!=='create')payload.file=file.value;
    if(op!=='verify')payload.confirmed=true;
    if(op==='restore'||op==='migrate')payload.revision=previous;
    if(op==='migrate'&&selection&&selection.ids.length<selection.total)payload.selection=selection.ids;
    r=await call(payload);
   }
   if(!open(k))return;
   if(job&&r?.job!==job)throw Error();
   if(r?.state==='running'){
    display(r);timer=setTimeout(()=>{if(open(k)){busy=false;void run('view',r.job)}},1800);return;
   }
   if(!drive.value){
    pick('space').textContent='';note.textContent=t('Отдельный USB-накопитель не найден.','No separate USB drive found.');return;
   }
   if(['reload','list','view'].includes(op)||r?.state==='saved'){
    const list=await call({op:'list',volume:drive.value});if(!open(k))return;
    file.replaceChildren(...list.files.map(n=>new Option(n,n)));
    if(r?.volume===drive.value&&list.files.includes(r.file))file.value=r.file;
    pick('space').textContent=list.storage==='limit'?t('Слишком много объектов в папке копий.','Too many entries in the backup directory.'):list.files.length?t('Архивов','Archives')+' · '+list.files.length:t('Нет доступных системных копий.','No accessible system backups.');
   }
   if(r&&r.volume===drive.value)display(r);else note.textContent='';
  }catch{if(open(k))note.textContent=t('Не удалось получить состояние. Обновите список перед повтором.','Status unavailable. Refresh before retrying.')}
  finally{if(open(k)&&!timer){busy=false;controls()}}
 }
 for(const b of root.querySelectorAll('[data-r-action]'))b.onclick=()=>run(b.dataset.rAction);
 box.ontoggle=()=>{
  if(box.open){void run('reload');return}
  clearTimeout(timer);request++;timer=null;busy=false;rev='';file.replaceChildren();pick('output').hidden=true;
 };
 drive.onchange=()=>{showImage();file.replaceChildren();void run('list')};
 file.onchange=()=>{rev='';note.textContent='';pick('output').hidden=true;controls()};
 for(const field of ['ip','port'])$('[data-rescue-'+field+']').addEventListener('input',commands);
}
