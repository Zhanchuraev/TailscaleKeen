'use strict';
const pathChoicePanel=(()=>{
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const refresh=t('Обновить','Refresh'),cancel=t('Отменить','Cancel'),auto=t('Как на роутере','Router default');
 const label=mode=>mode==='ts'?'Tailscale':mode==='zt'?'ZeroTier':auto;
 const reason=code=>({
  nested:t('Вложенные сети','Nested prefixes'),scope:t('Только просмотр','Read only'),ambiguous:t('Есть другие маршруты','Other routes present'),
  local:t('Пересечение с локальной сетью','Overlaps a local network'),device:t('Интерфейс изменился','Interface changed'),
  path_reserved:t('В этой сети есть отдельное правило роутера с приоритетом 6.','An existing router rule at priority 6 uses this network.'),
  path_busy:t('Приоритет 6 занят другим правилом.','Another rule uses priority 6.'),
  path_limit:t('Достигнут предел проверки или числа правил.','Inspection or preference limit reached.'),
  path_offline:t('Подключите Tailscale и разрешите приём маршрутов.','Connect Tailscale and enable route acceptance.'),
  path_read:t('Не удалось проверить маршруты и профиль.','Could not check the routing tables and profile.'),
  path_rule:t('Роутер не подтвердил правило. Проверьте поддержку ip rule.','Rule not verified. Check ip rule support.'),
  path_record:t('Проверьте файл настроек приоритета и свободное место.','Check the priority state file and free space.'),
  path_realm:t('Правила относятся к другому профилю. Вернитесь в него для управления.','Preferences belong to a different profile. Switch back to manage them.'),
  path_target:t('Узел не ответил на ping. Выберите доступный адрес в этой подсети.','No ping reply. Choose a reachable address in this subnet.'),
  path_changed:t('Данные изменились. Обновите таблицу.','State changed. Refresh the table.'),
  path_rollback:t('Проверка не прошла. Пробное правило отменено.','Check failed. Trial rolled back.'),
  invalid_request:t('Проверьте адрес узла и выбранную сеть.','Check the test address and network.'),
  busy:t('Идёт проверка. Повторите через несколько секунд.','Check in progress. Try again in a few seconds.')
 })[code]||code;
 let current=null;
 function reset(){
  if(!current)return;
  clearInterval(current.clock);
  current.request?.abort();current=null;
  settingsEditors.delete('path-choice');
 }
 function view(){
  return `<section id="path-choices"><p class="muted">${t('Выберите путь для подключений самого роутера к одной подсети через Tailscale или ZeroTier. Пересылка трафика клиентов и соединения с меткой останутся без изменений.','Choose a network for connections from this router to the same subnet over Tailscale or ZeroTier. Forwarded traffic and marked connections stay unchanged.')}</p><div data-path-stage></div></section>`;
 }
 async function bind(){
  reset();
  const s=current={root:$('#path-choices [data-path-stage]'),offset:0};
  settingsEditors.set('path-choice',{changed:()=>!!(s.edit||s.value?.trial||s.request)});
  return send(s);
 }
 const valid=s=>current===s&&s.root.isConnected&&session.authenticated&&page==='path-choice';
 async function send(s,body={action:'view'}){
  if(!valid(s)||s.request)return;
  const req=s.request=new AbortController(),timer=setTimeout(()=>req.abort(),20000);
  const post=b=>api('/api/path-choice',b,req.signal);
  s.root.setAttribute('aria-busy','true');
  if(!s.value)s.root.textContent=t('Проверяем маршруты…','Checking routes…');
  $$('button,input,select',s.root).forEach(b=>b.disabled=true);
  try{
   const res=await post(body);
   if(!valid(s))return;
   if(body.action==='preview')s.preview={...res,...body};
   else{
    s.edit=s.preview=null;
    s.value=body.action==='view'?res:await post({action:'view'});
    if(!valid(s))return;
    if(s.value.trial)s.deadline=performance.now()+s.value.trial.seconds*1000;
   }
   render(s);
  }catch(err){
   if(!valid(s))return;
   if(body.action==='preview'&&s.edit){render(s);$('[data-path-error]',s.root).textContent=reason(err.message)}
   else{
    clearInterval(s.clock);
    s.root.innerHTML=`<p role="alert">${E(reason(err.message))}</p><button class="secondary" data-path-retry>${refresh}</button>`;
    $('[data-path-retry]',s.root).onclick=()=>void send(s);
   }
  }finally{clearTimeout(timer);s.request=null;s.root.removeAttribute('aria-busy')}
 }
 function editor(s){
  const row=s.edit,v=s.value,p=s.preview,x=v.trial;
  if(x)return `<div class="rec-pane"><h2>${t('Проверка маршрута','Route trial')} · ${E(x.prefix)} · ${label(x.mode)}</h2>
   <p>${t('Узел проверки','Test host')} · ${E(x.target)}. ${t('До отмены','Rollback in')} <strong data-path-time>${E(x.seconds)}</strong> ${t('с','s')}</p>
   <div class="actions">${x.mine?`<button data-path-confirm>${t('Оставить маршрут','Keep route')}</button>`:''}<button data-path-cancel class="secondary">${cancel}</button></div></div>`;
  if(!row)return '';
  const back=`<button class="secondary" type="button" data-path-back>${cancel}</button>`;
  if(p)return `<div class="rec-pane"><h2>${E(p.prefix)} · ${label(p.mode)}</h2>
    <p>${E(p.target)} · ${E(p.before)} → ${E(p.after||auto)}</p>
    <p>${t('Правило затронет всю подсеть. Если узел перестанет отвечать или вы не подтвердите выбор за 45 секунд, панель вернёт прежний приоритет.','This affects the whole subnet. The panel restores the previous preference if the host stops replying or you do not confirm within 45 seconds.')}</p>
    <div class="actions"><button data-path-try>${t('Проверить на роутере','Try on router')}</button>${back}</div></div>`;
  const opts=['ts','zt','auto'].filter(m=>m!==(row.mode||'auto'));
  return `<form id="path-edit" class="rec-pane"><h2>${E(row.ts)}</h2>
   <label>${t('Приоритет','Preference')}<select name="mode">${opts.map(m=>`<option value="${m}" ${m===s.mode?'selected':''}>${label(m)}</option>`).join('')}</select></label>
   <label>${t('IPv4 узла для ping','IPv4 host to ping')}<input name="target" required maxlength="15" autocomplete="off" value="${E(s.ip)}"></label>
   <p class="muted">${t('Укажите узел из этой подсети, который отвечает на ping по обоим путям.','Enter an address in this subnet that answers ping over both networks.')}</p>
   <p role="alert" data-path-error></p>
   <div class="actions"><button type="submit">${t('Предпросмотр','Preview')}</button>${back}</div></form>`;
 }
 function render(s){
  clearInterval(s.clock);
  const {root,value:v}=s,rows=v.rows||[],x=v.trial,busy=x||s.edit;
  if(s.offset>=rows.length)s.offset=0;
  const size=20;
  const items=rows.slice(s.offset,s.offset+size).map((r,i)=>{
   const status=r.reason?reason(r.reason):label(r.mode)+(r.mode&&!r.applied?' · '+t('Приостановлен','Suspended'):'');
   return `<tr><td>${E(r.ts)}</td><td>${E(r.zt)}<div class="small muted">${E(r.device)}</div></td><td>${E(status)}</td>
    <td>${busy||r.reason||v.blocked?'':`<button class="text-link" data-path-edit="${i+s.offset}" aria-label="${t('Изменить','Edit')} ${E(r.ts)}">${t('Изменить','Edit')}</button>`}</td></tr>`;
  }).join('');
  root.innerHTML=`<div class="section-heading"><h2>${t('Пересечения маршрутов','Route overlaps')} · ${rows.length}</h2>${s.edit?'':`<button class="secondary" data-path-refresh>${refresh}</button>`}</div>
   ${v.blocked?`<p class="fleet-warning" role="status">${E(reason(v.blocked))}</p>`:''}
   ${editor(s)}
   ${items?`<div class="table-wrap"><table class="table"><thead><tr><th>Tailscale</th><th>ZeroTier</th><th>${t('Приоритет','Preference')}</th><th></th></tr></thead><tbody>${items}</tbody></table></div>`:`<p class="empty">${t('Пересечений не найдено','No overlapping routes found')}</p>`}
   ${!busy&&rows.length>size?`<div class="actions"><button class="secondary" data-path-prev ${!s.offset?'disabled':''}>${t('Назад','Previous')}</button> ${s.offset+1}–${Math.min(rows.length,s.offset+size)} <button class="secondary" data-path-next ${s.offset+size>=rows.length?'disabled':''}>${t('Далее','Next')}</button></div>`:''}
   <p class="muted">${t('Для выбора нужны одинаковые частные IPv4-подсети от /16 до /32 без пересечений с локальной сетью. Сохранено','Choose identical private IPv4 prefixes from /16 to /32 without local network overlap. Saved')} ${E(v.saved)} / ${E(v.limit)}. ${v.ipv6?'':t('IPv6 не проверен.','IPv6 was not checked.')}</p>
   ${Object.entries(v.inactive||{}).map(([key,m])=>`<div class="actions">${E(key)} · ${label(m)} · ${t('Путь недоступен','Path unavailable')} ${busy?'':`<button class="text-link" data-path-forget="${E(key)}">${t('Удалить приоритет','Forget preference')}</button>`}</div>`).join('')}`;
  decorateFields(root);
  const click=(key,fn)=>$$('[data-path-'+key+']',root).forEach(b=>b.onclick=()=>fn(b));
  click('refresh',()=>send(s));
  click('prev',()=>{s.offset-=size;render(s)});
  click('next',()=>{s.offset+=size;render(s)});
  click('forget',b=>{
   const prefix=b.dataset.pathForget;
   if(window.confirm(t('Удалить сохранённый приоритет для ','Forget saved preference for ')+prefix+'?'))void send(s,{action:'forget',prefix,revision:v.revision});
  });
  click('edit',b=>{
   s.edit=rows[Number(b.dataset.pathEdit)];s.ip='';s.mode='';render(s);
   $('#path-edit input',root).focus();
  });
  click('back',()=>{s.preview=s.edit=null;render(s)});
  click('try',()=>send(s,{action:'try',ticket:s.preview.ticket}));
  if(x){
   for(const action of ['confirm','cancel'])click(action,()=>send(s,{action,id:x.id}));
   s.clock=setInterval(()=>{
    if(!valid(s))return clearInterval(s.clock);
    const left=Math.max(0,Math.ceil((s.deadline-performance.now())/1000));
    $('[data-path-time]',root).textContent=left;
    if(!left&&!s.request){clearInterval(s.clock);const b=$('[data-path-confirm]',root);if(b)b.disabled=true;s.clock=setTimeout(()=>send(s),4500)}
   },1000);
  }
  const f=$('#path-edit',root);
  if(f)f.onsubmit=e=>{
   e.preventDefault();s.ip=f.elements.target.value.trim();s.mode=f.elements.mode.value;
   void send(s,{action:'preview',prefix:s.edit.ts,mode:s.mode,target:s.ip,revision:v.revision});
  };
 }
 return {view,bind,reset};
})();
