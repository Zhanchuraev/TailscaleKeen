'use strict';
const automationPanel=(()=>{
 let active=null;
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const view=()=>`<section class="surface" id="automation-root"></section>`;
 function reset(){
  active?.abort.abort();
  active=null;
  settingsEditors.delete('automation-form');
 }
 const live=s=>active===s&&session.authenticated&&page==='automation'&&s.root.isConnected;
 const labels=()=>({
  schedule:t('Публикация по времени','Scheduled publication'),
  watch:t('Статус устройства','Device status'),
  switch:t('Резервная публикация','Standby publication'),
  published:t('Список опубликован','List published'),
  withdrawn:t('Публикация остановлена','List withdrawn'),
  offline:t('Устройство вне сети','Device offline'),
  online:t('Устройство снова в сети','Device back online'),
  reserve:t('Включён резервный список','Standby list enabled'),
  normal:t('Восстановлен обычный режим','Normal mode restored'),
  backup:t('Создана копия настроек','Settings backed up'),
  backup_failed:t('Ошибка резервного копирования. Проверьте место и список копий.','Backup failed. Check free space and existing backups.'),
  routes_failed:t('Ошибка публикации. Проверьте списки и журнал.','Publication failed. Check lists and logs.'),
  edited:t('Списки изменены или недоступны. Проверьте публикации и сохраните правила ещё раз.','Lists changed or unavailable. Check publications and save these rules again.'),
  missing:t('Устройство исчезло из сети. Переключение для него приостановлено.','Device missing from the peer list. Its switching rule is paused.'),
  recovered:t('Проверки возобновились','Checks resumed')
 });
 function choice(key,label,items,value,blank=t('Выберите','Select')){
  const option=(id,name)=>`<option value="${E(id)}" ${value===id?'selected':''}>${E(name)}</option>`;
  return `<label>${label}<select data-field="${key}">${key==='offset'?'':option('',blank)}
    ${value&&!items.some(([id])=>id===value)?option(value,t('Недоступно','Unavailable')):''}
    ${items.map(([id,name])=>option(id,name)).join('')}</select></label>`;
 }
 const clock=(key,label,value)=>`<label>${label}<input type="time" data-field="${key}" value="${E(value)}"></label>`;
 const offsetLabel=m=>`UTC${m<0?'−':'+'}${String(Math.floor(Math.abs(m)/60)).padStart(2,'0')}:${String(Math.abs(m)%60).padStart(2,'0')}`;
 function draw(s){
  const {v,cfg,root}=s, names=labels();
  const lists=v.lists.map(l=>[l.id,l.name+(l.enabled?' •':'')]);
  const peers=Object.entries(v.peers).map(([id,on])=>{
   const p=data.tailscale?.peers?.find(p=>p.ID===id);
   return [id,(p?.HostName||p?.DNSName||id)+' · '+(p?.TailscaleIPs?.[0]||id)+(on?' •':'')];
  });
  const weekdays=t('Вс Пн Вт Ср Чт Пт Сб','Sun Mon Tue Wed Thu Fri Sat').split(' ');
  const rule=(r,i)=>`<article data-rule="${i}">
   <div class="section-heading"><h3>${i+1}. ${names[r.kind]}</h3>
   <button class="text-link" data-remove="${i}">${t('Удалить','Remove')}</button></div>
   ${r.kind==='schedule'?`
    ${choice('list',t('Список','List'),lists,r.list)}
    <div class="mon-controls">${clock('start',t('С','Start'),r.start)}${clock('end',t('До','End'),r.end)}</div>
    <div class="mon-controls">${[1,2,3,4,5,6,0].map(d=>`<label class="check-row"><input type="checkbox" data-field="days" value="${1<<d}" ${r.days&(1<<d)?'checked':''}>${weekdays[d]}</label>`).join('')}</div>
    `:choice('peer',t('Устройство Tailscale','Tailscale device'),peers,r.peer)}
   ${r.kind==='switch'?`
    ${choice('list',t('В сети','Online'),lists,r.list,t('Только отключить резерв','Only disable standby'))}
    ${choice('alt',t('Вне сети','Offline'),lists,r.alt)}
    <p class="mon-note">${t('При смене статуса один список включается, другой отключается. Оба списка принадлежат этому роутеру.','A status change enables one list and disables the other. Both lists are on this router.')}</p>`:''}
   <div class="keyline"></div></article>`;
  const times=Array.from({length:105},(_,i)=>[String(i*15-720),offsetLabel(i*15-720)]);
  const events=(v.events||[]).map((e,i)=>{
   const date=new Date(e.at*1000+cfg.offset*60000).toISOString().slice(0,16).replace('T',' ');
   return `<p>${i<v.unread?'● ':''}${date} ${e.rule?' · №'+Number(e.rule):''} · ${E(names[e.kind]||'—')}</p>`;
  });
  root.innerHTML=`<div class="section-heading"><h2>${t('Правила','Rules')} · ${cfg.rules.length} / ${v.limit}</h2>
   <button class="secondary" data-act="refresh">${t('Обновить','Refresh')}</button></div>
   ${v.foreign?`<p role="alert">${t('Правила другой сети приостановлены. Сохранение заменит их и удалит прежние уведомления.','Rules for another network are paused. Saving replaces them and clears previous notifications.')}</p>`:''}
   ${v.problem?`<p role="alert">${E(names[v.problem])}</p>`:''}
   ${!v.ready?`<p role="alert">${t('Для запуска правил подключите Tailscale.','Connect Tailscale to start running rules.')}</p>`:''}
   <div id="automation-form">
    ${choice('offset',t('Часовой пояс без перевода часов','Fixed UTC offset'),times,String(cfg.offset))}
    <p class="mon-note">${t('Список включается только в выбранные часы. Для ночного интервала отметьте день начала. Статус устройства подтверждают три проверки Tailscale с интервалом 30 секунд.','A list is enabled only during scheduled hours. For overnight periods select the starting day. Device status requires three Tailscale checks 30 seconds apart.')}</p>
    ${!v.catalog_ok?`<p role="alert">${t('Списки недоступны. Проверьте подключения, объявления маршрутов и состояние App Connector.','Lists unavailable. Check connectivity, advertisements and App Connector status.')}</p>`:''}
    ${!lists.length?`<p><a href="#publish">${t('Проверьте публикации и создайте список с политикой выхода','Review publications and create a list with an egress policy')}</a></p>`:''}
    ${cfg.rules.map(rule).join('')}
    <div class="mon-controls">${['schedule','watch','switch'].map(k=>`<button class="secondary" data-add="${k}" ${cfg.rules.length>=v.limit||k!=='schedule'&&!peers.length||k!=='watch'&&!lists.length?'disabled':''}>+ ${names[k]}</button>`).join('')}</div>
    <div class="keyline"></div>
    <h2>${t('Резервное копирование','Backups')}</h2>
    <label class="check-row"><input type="checkbox" data-field="daily" ${s.daily?'checked':''}>${t('Ежедневно сохранять настройки Tailscale','Save Tailscale preferences daily')}</label>
    ${s.daily?clock('backup',t('Время копирования','Backup time'),cfg.backup):''}
    <p class="mon-note">${t('Старые копии остаются на роутере.','Previous copies stay on this router.')} <a href="#backups">${t('Резервные копии','Backups')}</a></p>
    <div class="mon-controls"><button data-act="save" ${s.dirty||v.problem==='edited'?'':'disabled'}>${t('Сохранить','Save')}</button>
    <button class="secondary" data-act="cancel" ${s.dirty?'':'disabled'}>${t('Отмена','Cancel')}</button></div>
   </div>
   <p role="status" id="auto-status"></p>
   <div class="keyline"></div><div class="section-heading"><h2>${t('Уведомления','Notifications')} · ${Number(v.unread)}</h2>
    <button class="text-link" data-act="read" ${v.unread&&!s.dirty?'':'disabled'}>${t('Отметить прочитанными','Mark as read')}</button></div>
    ${events.join('')||`<p class="mon-note">${t('Событий пока нет','No events yet')}</p>`}`;
  decorateFields(root);
 }
 function restore(s){
  s.cfg=JSON.parse(JSON.stringify(s.v.config));
  if(!s.v.configured)s.cfg.offset=-new Date().getTimezoneOffset();
  s.daily=!!s.cfg.backup;
  s.dirty=false;
  draw(s);
 }
 async function load(s,payload){
  if(s.saving)return;
  s.saving=true;
  s.root.inert=true;
  try{
   const v=await api('/api/automation',payload,s.abort.signal);
   if(!live(s))return;
   s.v=v;
   restore(s);
   data.automation_unread=v.unread;
   const link=$('.nav-group a[data-page="automation"]');
   if(link){if(v.unread)link.dataset.alerts=v.unread;else delete link.dataset.alerts}
   if(payload?.action==='save')$('#auto-status',s.root).textContent=t('Правила сохранены','Rules saved');
  }catch(e){
   if(!live(s))return;
   if(!s.v)s.root.innerHTML=`<p role="status" id="auto-status"></p><button class="secondary" data-act="refresh">${t('Повторить','Retry')}</button>`;
   $('#auto-status',s.root).textContent=t(e.message,'Could not complete the request. Check the rules and refresh.');
  }finally{s.saving=false;s.root.inert=false}
 }
 function save(s){
  const {cfg,v}=s,ids=new Set(),peers=new Set();
  const unique=(set,id)=>!!id&&!set.has(id)&&!!set.add(id);
  const list=id=>v.lists.some(l=>l.id===id)&&unique(ids,id);
  const valid=cfg.rules.every(r=>r.kind==='schedule'?list(r.list)&&r.start&&r.end&&r.start!==r.end&&r.days:
   Object.hasOwn(v.peers,r.peer)&&unique(peers,r.peer)&&(r.kind==='watch'||(!r.list||list(r.list))&&list(r.alt)));
  if(!valid||s.daily&&!cfg.backup){
   $('#auto-status',s.root).textContent=t('Проверьте время, дни и выбор устройств. Каждый список и устройство можно выбрать только один раз.','Check times, days and devices. Use each list and device only once.');
   return;
  }
  if(!confirm((v.foreign?t('Заменить правила другой сети и удалить её уведомления? ','Replace the other network’s rules and notifications? '):'')+
    t('Сохранить правила? Панель сможет менять выбранные публикации без подтверждения. Удаление правила оставляет список в текущем состоянии.','Save rules? The panel may change selected publications automatically. Removing a rule leaves the list in its current state.')))return;
  void load(s,{action:'save',revision:v.revision,replace:!!v.foreign,confirm:true,config:cfg});
 }
 function bind(){
  reset();
  const root=$('#automation-root');
  if(!root)return;
  const s=active={root,abort:new AbortController()};
  settingsEditors.set('automation-form',{changed:()=>!!s.dirty||!!s.saving});
  root.onchange=e=>{
   const el=e.target,k=el.dataset.field;
   if(!k||!live(s)||s.saving)return;
   const r=s.cfg.rules[el.closest('[data-rule]')?.dataset.rule];
   s.dirty=true;
   if(k==='daily'){s.daily=el.checked;s.cfg.backup=s.daily?'03:00':'';draw(s);return}
   if(k==='days')r.days=el.checked?r.days|Number(el.value):r.days&~Number(el.value);
   else if(k==='offset')s.cfg.offset=Number(el.value);
   else (r||s.cfg)[k]=el.value;
   $('[data-act=save]',root).disabled=$('[data-act=cancel]',root).disabled=false;
   $('[data-act=read]',root).disabled=true;
   $('#auto-status',root).textContent='';
  };
  root.onclick=e=>{
   const b=e.target.closest('button');
   if(!b||!live(s)||s.saving||b.disabled)return;
   const {act,add,remove}=b.dataset;
   if(act==='refresh'){if(!s.dirty||confirm(t('Отменить правки?','Discard edits?')))void load(s);return}
   if(act==='save'){save(s);return}
   if(act==='cancel'){restore(s);return}
   if(act==='read'){void load(s,{action:'read',revision:s.v.revision,receipt:s.v.receipt});return}
   if(add){
    const timed=add==='schedule';
    s.cfg.rules.push({kind:add,peer:'',list:'',alt:'',days:timed?127:0,start:timed?'09:00':'',end:timed?'18:00':''});
   }else if(remove!==undefined)s.cfg.rules.splice(Number(remove),1);
   else return;
   s.dirty=true;
   draw(s);
   if(add)$('article:last-of-type select',root)?.focus();
  };
  root.innerHTML=`<p role="status">${t('Загрузка…','Loading…')}</p>`;
  return load(s);
 }
 return {view,reset,bind};
})();
