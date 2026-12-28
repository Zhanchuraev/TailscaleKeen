'use strict';

// The ordinary queue has one trial at a time. Site-to-Site holds both
// leases until the reviewed pair is explicitly confirmed or undone.
const fleetBatch=(()=>{
 const t=serveText;
 const fields=['accept_dns','accept_routes','snat','stateful'];
 const wireNames={accept_dns:'Принимать DNS',accept_routes:'Принимать маршруты',snat:'SNAT',stateful:'Фильтрация с учётом состояния'};
 const flag=v=>v?t('Включено','On'):t('Выключено','Off');
 const unchanged=t('Оставить как есть','Leave unchanged');
 const incomplete=t('Не удалось сверить настройки. Обновите список роутеров.','Could not verify settings. Refresh the router list.');
 const busy=t('На роутере уже идёт проверка изменений.','This router already has a trial in progress.');
 const uncertain=t('Проверьте результат в разделе «Роутеры → Управление» перед новой попыткой.','Check the outcome under Routers → Manage before trying again.');
 const waiting=t('В очереди','Queued');
 const id32=value=>typeof value==='string'&&/^[a-f0-9]{32}$/.test(value);
 const eligible=node=>node.online&&node.status==='ready'&&node.role==='admin';
 const same=(settings,expected)=>!!settings&&Object.keys(expected).every(k=>settings[k]===expected[k]);
 const trialOK=p=>p?.owner===true&&id32(p.id)&&p.action==='settings'&&p.failed===false&&
  Number.isInteger(p.seconds)&&p.seconds>0&&p.seconds<=120;
 const label=node=>[node.name||node.id,node.ip].join(' · ');
 // Only a named set of portable flags may persist. Never store peer responses.
 function portable(raw){
  return Object.fromEntries(fields.filter(k=>typeof raw?.[k]==='boolean').map(k=>[k,raw[k]]));
 }
 function templates(key){
  try{
   const list=JSON.parse(localStorage.getItem(key));
   return Array.isArray(list)?list.slice(0,40).filter(row=>typeof row?.name==='string'&&row.name.trim()&&row.name.length<=48&&
    Object.keys(portable(row.flags)).length).map(row=>({name:row.name,flags:portable(row.flags)})):[];
  }catch{return []}
 }
 const button=(key,title,primary=false)=>'<button type="button" data-batch="'+key+'"'+(primary?' class="primary"':'')+'>'+E(title)+'</button>';

 // A later peer can have changed since the group review. Bind the new
 // one-use plan to the reviewed router, revision and exact boolean deltas.
 function matches(plan,row){
  const keys=Object.keys(row.patch);
  const changes=plan?.changes;
  const wire=v=>v?'Включено':'Выключено';
  return id32(plan?.id)&&plan.action==='fleet-control'&&plan.message&&Array.isArray(changes)&&
   changes.length===keys.length+1&&changes[0]?.name==='Роутер'&&changes[0].after===row.node.ip&&
   keys.every(k=>changes.some(c=>c?.name===wireNames[k]&&c.before===wire(row.before[k])&&c.after===wire(row.patch[k])));
 }

 function mount(root,{state,alive,refresh,selectedIDs=null}){
  const abort=new AbortController(),realm=state.realm;
  // An explicit map selection is a closed set. Never widen it after a
  // revocation or a refresh. The local panel, if selected, goes last.
  const remote=state.peers.filter(node=>state.ready&&node.id!==state.self.id&&eligible(node));
  const nodes=selectedIDs?[...remote,state.self].filter(node=>selectedIDs.includes(node.id)):remote;
  if(selectedIDs&&(!state.ready||nodes.length!==selectedIDs.length||nodes.length<2)){
   root.textContent=incomplete;
   return {changed:()=>false,dispose:()=>abort.abort()};
  }
  let phase='edit',clock,current,rows=[],work=[],syncFrom=null;
  const selected=new Set(selectedIDs?nodes:[]),values={},excluded=new Map(nodes.map(node=>[node,new Set()]));
  const key='tsk-templates-v1:'+JSON.stringify([session.user,realm,state.self.id]);
  const sources=selectedIDs?nodes:[state.self,...nodes];
  const get=key=>root.querySelector('[data-batch="'+key+'"]');
  const active=()=>!abort.signal.aborted&&root.isConnected&&alive()&&state.realm===realm;
  const changed=()=>active()&&phase!=='end'&&(phase.startsWith('site')||selected.size>0||Object.keys(values).length>0);
  const dispose=()=>{clearInterval(clock);abort.abort()};
  const scope=row=>({realm,source:row.node.id});
  const ready=()=>active()&&state.ready&&current&&(eligible(current.node)||current.node===state.self&&state.self.online);
  async function request(url,body,timeout=45000){
   if(!ready())throw Error(incomplete);
   const response=await api(url,body,AbortSignal.any([abort.signal,AbortSignal.timeout(timeout)]));
   if(!active())throw Error(incomplete);
   return response;
  }
  async function read(row){
   const view=await request('/api/fleet-control',scope(row));
   if(view?.source!==row.node.id||!/^[a-f0-9]{64}$/.test(view.revision)||view.pending===undefined||
     !fields.every(k=>typeof view.network?.settings?.[k]==='boolean'))throw Error(incomplete);
   return view;
  }
  // A sync is a one-off, reviewed operation, never a background grant.
  // Re-read the source before planning each target. Do not copy a trial or
  // silently use values that have changed since the administrator's review.
  async function verifySource(){
   if(!syncFrom)return;
   const view=await read(syncFrom);
   if(view.pending!==null||!same(view.network.settings,syncFrom.flags)||!same(values,syncFrom.flags)){
    throw Error(t('Настройки источника изменились. Начните синхронизацию заново.','Source settings changed. Restart synchronization.'));
   }
  }
  // Pair previews issue no changes. Each target reconstructs its own plan;
  // apply the local side last so its lease does not block the remote job.
  let pair=null;
  function siteForm(){
   if(!active()||phase!=='edit')return;
   const picks=selectedIDs?nodes:sources;
   if(picks.length<2)return;
   phase='sites';
   const field=i=>`<fieldset><legend>${t('Площадка','Site')} ${i+1}</legend>
    <label>${t('Роутер','Router')}<select name="site${i}">${picks.map((n,j)=>`<option value="${j}" ${i===j?'selected':''}>${E(label(n))}</option>`).join('')}</select></label>
    <label>${t('Локальная подсеть IPv4','Local IPv4 subnet')}<input name="net${i}" maxlength="18" required spellcheck="false" placeholder="192.168.${10+i*10}.0/24"></label></fieldset>`;
   root.innerHTML=`<form class="fleet-control" data-site-form><h3>Site-to-Site</h3>
    <p>${t('Выберите два роутера с правом управления и разные частные подсети. Нужна версия панели 8.4.0 или новее с обеих сторон.','Select two managed routers and distinct private networks. Both panels require 8.4.0 or later.')}</p>
    ${field(0)}${field(1)}
    <p class="note warn">${t('Каждый роутер объявит свою подсеть. Приём маршрутов и отключение SNAT действуют на все его подсети. Разрешения устройств, одобрения Headscale и правила доступа проверяются отдельно.','Each router advertises its own subnet. Accepting routes and disabling SNAT affect all its subnets. Check device permissions, Headscale approvals and access rules separately.')}</p>
    <p role="alert"></p><div class="form-actions"><button type="submit" class="primary">${t('Проверить обе стороны','Review both sites')}</button>${button('sites-back',t('Назад','Back'))}</div></form>`;
   decorateFields(root);bind('sites-back',edit);
   const form=root.querySelector('[data-site-form]');
   form.onsubmit=e=>{
    e.preventDefault();if(phase!=='sites'||!active())return;
    const groups=[0,1].map(i=>({node:picks[Number(form.elements['site'+i].value)],local:form.elements['net'+i].value.trim()}));
    if(!groups[0].node||!groups[1].node||groups[0].node.id===groups[1].node.id||groups[0].local===groups[1].local){
     form.querySelector('[role=alert]').textContent=t('Выберите разные роутеры и подсети.','Select distinct routers and subnets.');return;
    }
    pair=groups.map((row,i)=>({...row,spec:{local:row.local,remote:groups[1-i].local,peer:groups[1-i].node.id}}));
    if(pair[0].node===state.self)pair.reverse();
    void pairPreview();
   };
  }
  function showSites(msg,controls='',warn=false){
   if(!active())return;
   root.innerHTML=`<section class="fleet-control"><h3>Site-to-Site</h3>${pair.map(r=>`<h4>${E(label(r.node))}</h4>
    <p>${E(r.local)} ↔ ${E(r.spec.remote)} · ${E(r.status||waiting)}</p>
    ${(r.changes||[]).map(d=>`<p>${E(d.name)} · ${E(d.before)} → ${E(d.after)}</p>`).join('')}`).join('')}
    <p class="${warn?'note warn':'muted'}" role="status">${E(msg)} <strong data-site-clock></strong></p><div class="form-actions">${controls}</div></section>`;
  }
  const routeSet=routes=>JSON.stringify([...routes].sort());
  function verifySite(row,view,original=false){
   const net=view.network;
   if(net?.routes_locked!==false||!Array.isArray(net.routes)||!same(net.settings,original?row.before:row.desired)||
    routeSet(net.routes)!==routeSet(original?row.prevRoutes:row.nextRoutes))throw Error(incomplete);
  }
  async function sitePlan(row,preview){
   current=row;
   const view=await read(row),net=view.network;
   if(view.pending||net?.routes_locked!==false||!Array.isArray(net.routes))throw Error(busy);
   if(preview){
    row.revision=view.revision;row.before=portable(net.settings);row.desired={...row.before,accept_routes:true,snat:false};
    row.prevRoutes=net.routes;row.nextRoutes=[...new Set([...net.routes,row.local])];
   }else{
    if(row.revision!==view.revision)throw Error(incomplete);
    verifySite(row,view,true);
   }
   const expected=[];
   if(!row.prevRoutes.includes(row.local))expected.push({name:'Опубликовать',before:'—',after:row.local});
   if(!row.before.accept_routes)expected.push({name:wireNames.accept_routes,before:'Выключено',after:'Включено'});
   if(row.before.snat)expected.push({name:wireNames.snat,before:'Включено',after:'Выключено'});
   const params={...scope(row),revision:row.revision,action:'site',values:row.spec};
   let plan;
   try{plan=await request('/api/actions/plan',{action:'fleet-control',params})}
   catch(e){
    if(!expected.length&&e.siteReady){row.status=t('Уже настроено','Already set');row.changes=[];return null}
    throw e;
   }
   const d=plan?.changes;
   const ok=id32(plan?.id)&&plan.action==='fleet-control'&&plan.message&&Array.isArray(d)&&expected.length>0&&
    d.length===expected.length+1&&d[0]?.name==='Роутер'&&d[0].after===row.node.ip&&expected.every(item=>d.slice(1).some(x=>same(x,item)));
   if((preview||!ok)&&id32(plan?.id))await request('/api/actions/cancel',{plan_id:plan.id});
   if(!ok)throw Error(incomplete);
   row.changes=expected.map(x=>panelLanguage==='en'?{name:({'Опубликовать':'Advertise','Принимать маршруты':'Accept routes'})[x.name]||x.name,before:x.before==='—'?'—':flag(x.before==='Включено'),after:x.after===row.local?x.after:flag(x.after==='Включено')}:x);
   row.status=t('Проверено','Reviewed');
   return plan.id;
  }
  function siteDone(msg,warn){
   if(!active())return;
   clearInterval(clock);phase='end';
   showSites(msg,button('refresh',t('Обновить','Refresh')),warn);
   bind('refresh',refresh);
  }
  async function pairPreview(){
   phase='site-preview';showSites(t('Проверяю обе стороны…','Checking both sites…'));
   try{
    for(const row of pair)await sitePlan(row,true);
    if(pair.every(row=>!row.changes.length))return siteDone(t('Оба роутера уже настроены. Проверьте одобрения подсетей и доступ пользователей.','Both routers are already set up. Verify subnet approvals and user access.'));
    showSites(t('Проверьте параметры обеих площадок. SNAT для всех подсетей будет выключен. Без подтверждения каждый роутер самостоятельно отменит пробные настройки в течение двух минут.','Check both sites. SNAT will be off for all subnets. Each router will roll back its own trial within two minutes unless confirmed.'),
     button('site-try',t('Пробное применение','Start trial'),true)+button('site-back',t('Назад','Back')),true);
    bind('site-try',applySites);bind('site-back',edit);
   }catch(e){if(active()){phase='sites';showSites(e.message,button('site-back',t('Назад','Back')),true);bind('site-back',edit)}}
  }
  async function checkSites(){
   for(const row of pair){
    current=row;const v=await read(row);
    verifySite(row,v);
    if(!row.trial){if(v.pending)throw Error(busy);continue}
    if(!trialOK(v.pending)||v.pending.id!==row.trial||Date.now()>=row.deadline)throw Error(uncertain);
    row.deadline=Math.min(row.deadline,Date.now()+v.pending.seconds*1000);
   }
  }
  async function applySites(){
   if(phase!=='site-preview')return;
   phase='site-apply';showSites(t('Повторная сверка и пробное применение…','Checking again and starting trials…'));
   try{
    for(const row of pair){
     const id=await sitePlan(row,false);
     if(!id)continue;
     row.status=t('Применение','Applying');
     const task=await request('/api/actions/apply',{plan_id:id});
     if(!/^[a-f0-9]{24}$/.test(task?.id))throw Error(incomplete);
     const start=Date.now();let job;
     do{
      if(job)await new Promise(r=>setTimeout(r,900));
      if(Date.now()-start>60000)throw Error(uncertain);
      job=await request('/api/jobs/'+task.id);
      if(job?.id!==task.id)throw Error(incomplete);
     }while(job.state==='running');
     const pending=job.result?.pending;
     if(job.state!=='done'||job.result?.ok!==true||!trialOK(pending))throw Error(uncertain);
     row.trial=pending.id;row.deadline=start+1000*pending.seconds;
     row.status=t('Пробный режим','Trial active');
    }
    await checkSites();
    phase='site-trial';
    showSites(t('Проверьте связь с обеих площадок. Подтвердите с запасом в 25 секунд. До автоматического возврата','Check both sites. Allow 25 seconds to confirm. Automatic rollback in'),
     button('site-keep',t('Подтвердить обе стороны','Confirm both sites'),true)+button('site-undo',t('Отменить','Undo')),true);
    const deadline=Math.min(...pair.filter(r=>r.trial).map(r=>r.deadline));
    const tick=()=>{
     if(!active())return clearInterval(clock);
     const left=Math.max(0,Math.ceil((deadline-Date.now())/1000));
     root.querySelector('[data-site-clock]').textContent=left+t(' с',' s');
     if(left<1)void finishSites(false);
    };
    bind('site-keep',()=>finishSites(true));bind('site-undo',()=>finishSites(false));
    clock=setInterval(tick,500);tick();
   }catch(e){if(active())await finishSites(false,e)}
  }
  async function finishSites(keep,error){
   if(!active()||!['site-trial','site-apply'].includes(phase))return;
   phase='site-finishing';clearInterval(clock);showSites(t('Сверяю результат…','Verifying result…'));
   if(keep)try{
    await checkSites();
    if(pair.some(r=>r.trial&&Date.now()+25000>=r.deadline)){
     throw Error(t('Мало времени на подтверждение обеих сторон. Запрошена отмена.','Insufficient time to confirm both sites. Requested rollback.'));
    }
   }catch(e){error=e;keep=false}
   let sent=false;
   for(const row of pair){
    if(!active()||!row.trial)continue;
    current=row;
    try{
     sent=sent||keep;
     const answer=await request('/api/fleet-decision',{...scope(row),id:row.trial,decision:keep?'confirm':'undo'},keep?11000:45000);
     if(answer?.ok!==true)throw Error(uncertain);
     row.confirmed=keep;
    }catch(e){row.status=uncertain;error=e;keep=false}
   }
   // Readback can be slow. Do not spend the other lease waiting for it.
   for(const row of pair){
    if(!active()||row.confirmed===undefined)continue;
    current=row;
    try{
     const v=await read(row);
     if(v.pending)throw Error(uncertain);
     verifySite(row,v,!row.confirmed);
     row.status=row.confirmed?t('Сохранено','Saved'):t('Возвращено','Reverted');
    }catch(e){row.status=uncertain;error=e}
   }
   if(error&&sent)return siteDone(t('Настройки могли сохраниться только на одной стороне. Проверьте оба роутера. Для возврата сохранённой стороны воспользуйтесь историей изменений.','Changes may have persisted at just one site. Check both routers and use change history to undo a confirmed site.'),true);
   siteDone(error?error.message+' '+uncertain:keep?t('Параметры сверены. Проверьте одобрения, доступ клиентов и обратный маршрут.','Settings verified. Check subnet approvals, client access and return routing.'):t('Пробные изменения отменены.','Trial changes reverted.'),!!error);
  }

  function syncLabel(){
   return syncFrom?'<p class="note" data-sync-source>'+t('Синхронизация с роутером','Synchronizing from')+' <bdi>'+E(label(syncFrom.node))+'</bdi>. '+
    t('Разовая синхронизация четырёх параметров. Перед каждым применением панель заново сверит источник.','One-time sync of four settings. The source will be checked again before each change.')+'</p>':'';
  }
  function bind(key,fn){
   const target=get(key);
   if(target)target.onclick=()=>{if(active()&&target.isConnected&&!target.disabled)fn()};
  }
  function edit(){
   phase='edit';
   const saved=templates(key);
   root.innerHTML='<section class="fleet-control"><h3>'+t('Выберите роутеры','Select routers')+'</h3>'+
    '<p class="muted">'+(selectedIDs?t('В списке только роутеры, выбранные на карте. Выберите источник и нажмите «Синхронизировать». Если текущая панель получит настройки, она применит их последней.','Only routers selected on the map are listed. Choose a source and click Synchronize. If this panel is a destination, it runs last.'):t('В списке только те роутеры, которые сейчас в сети и разрешают этой панели управлять настройками. Настройки этого роутера сохранятся.','Only online remote routers with administrator access are listed. This router keeps its own settings.'))+'</p>'+
    (nodes.length?nodes.map((node,i)=>'<label class="check-row"><input type="checkbox" data-batch-node="'+i+'"'+(selected.has(node)?' checked':'')+(syncFrom?.node===node?' disabled':'')+'><span>'+E(label(node))+(syncFrom?.node===node?' · '+t('Источник','Source'):'')+'</span></label>').join('')+
    '<div class="keyline"></div><h3>'+t('Источник настроек','Settings source')+'</h3>'+
    (syncFrom?syncLabel()+button('unsync',t('Вернуться к ручному выбору','Switch to manual selection')):
    '<div class="form-actions"><label>'+t('Роутер или шаблон','Router or template')+'<select data-template-source>'+
     sources.map((r,i)=>'<option value="'+i+'">'+E(label(r))+'</option>').join('')+
     saved.map((r,i)=>'<option value="t'+i+'">★ '+E(r.name)+'</option>').join('')+'</select></label>'+
     button('copy',t('Заполнить','Load settings'))+button('sync',t('Синхронизировать','Synchronize'))+button('remove',t('Удалить шаблон','Delete template'))+'</div>')+
    '<p role="status" data-template-note class="muted"></p><h3>'+t('Подсети и DNS','Subnets and DNS')+'</h3>'+
    fields.map(k=>'<label>'+E(labels[k])+'<select name="'+k+'"'+(syncFrom?' disabled':'')+'>'+
     [['',unchanged],['on',flag(true)],['off',flag(false)]].map(([value,title])=>
       '<option value="'+value+'"'+(value&&values[k]===(value==='on')?' selected':'')+'>'+E(title)+'</option>').join('')+'</select></label>').join('')+
    '<p class="muted">'+t('Изменятся только выбранные параметры. Опубликованные маршруты и Exit Node сохранятся.','Only selected settings will change. Published routes and Exit Node will stay as configured.')+'</p>'+
    '<details data-batch-exclusions><summary>'+t('Исключения по роутерам','Per-router exceptions')+'</summary><p class="muted">'+t('Отметьте параметры, которые нужно оставить без изменений на каждом роутере. Исключения действуют только для этой операции.','Check settings to preserve on each router. Exceptions apply only to this operation.')+'</p>'+
    nodes.map((node,i)=>'<div data-preserve="'+i+'"><strong>'+E(label(node))+'</strong>'+fields.map(k=>'<label class="check-row"><input type="checkbox" data-preserve-field="'+k+'" '+(excluded.get(node).has(k)?'checked':'')+'><span>'+E(labels[k])+'</span></label>').join('')+'</div>').join('')+'</details>'+
    (syncFrom?'':'<details data-batch-template><summary>'+t('Сохранить как шаблон','Save as template')+'</summary><div class="form-actions"><label>'+
     t('Название шаблона','Template name')+'<input data-template-name maxlength="48"></label>'+button('save',t('Сохранить в браузере','Save in browser'))+'</div></details>')+
    '<div class="form-actions">'+button('review',t('Проверить изменения','Review changes'),true)+'</div>':
    '<p class="note">'+t('Нет доступных роутеров. На нужном роутере откройте «Доступ к роутеру» и проверьте роль этой панели.','No eligible routers. Open Router access on the destination and check the role granted to this panel.')+'</p>')+'</section>';
   if(!nodes.length)return;
   if(sources.length>=2){
    root.querySelector('.fleet-control').insertAdjacentHTML('afterbegin','<div class="form-actions">'+button('sites',t('Связь двух сетей · Site-to-Site','Connect two sites · Site-to-Site'))+'</div>');
    bind('sites',siteForm);
   }
   decorateFields(root);
   const source=root.querySelector('[data-template-source]');
   const note=root.querySelector('[data-template-note]');
   const template=()=>source.value.startsWith('t')?saved[Number(source.value.slice(1))]:null;
   const rules=[...root.querySelectorAll('[data-preserve]')];
   rules.forEach((box,i)=>box.onchange=event=>{
    const key=event.target.dataset.preserveField;
    if(fields.includes(key)){const keys=excluded.get(nodes[i]);if(event.target.checked)keys.add(key);else keys.delete(key);update()}
   });
   function update(){
    root.querySelector('[data-batch-exclusions]').hidden=!selected.size;
    rules.forEach((box,i)=>{box.hidden=!selected.has(nodes[i])});
    get('review').disabled=!Array.from(selected).some(node=>Object.keys(values).some(k=>!excluded.get(node).has(k)));
    if(!syncFrom){
     get('remove').hidden=!template();
     get('sync').hidden=!!template();
     get('save').disabled=!Object.keys(values).length;
    }
   }
   if(source)source.onchange=update;
   bind('unsync',()=>{
    syncFrom=null;
    fields.forEach(k=>delete values[k]);
    edit();
   });
   function store(rows){
    try{localStorage.setItem(key,JSON.stringify(rows));edit();return true}
    catch{note.textContent=t('Браузер не сохранил шаблон.','Browser storage is unavailable.');return false}
   }
   bind('save',()=>{
    const name=root.querySelector('[data-template-name]').value.trim();
    if(!name||saved.some(r=>r.name===name)||saved.length>=40){
     note.textContent=t('Введите уникальное имя. Можно хранить до 40 шаблонов.','Enter a unique name. You can keep up to 40 templates.');return;
    }
    if(store([...saved,{name,flags:portable(values)}])){
     const select=root.querySelector('[data-template-source]');
     select.value='t'+saved.length;select.onchange();
     root.querySelector('[data-template-note]').textContent=t('Шаблон сохранён.','Template saved.');
    }
   });
   bind('remove',()=>{
    const item=template();
    if(item&&confirm(t('Удалить шаблон','Delete template')+' «'+item.name+'»?'))store(saved.filter(r=>r!==item));
   });
   async function load(sync){
    if(phase!=='edit'||!source||sync&&template())return;
    const item=template(),value=source.value,origin=item?.name||label(sources[Number(value)]);
    phase='copy';
    const controls=[...root.querySelectorAll('input,button,select')];
    controls.forEach(c=>c.disabled=true);
    note.textContent=t('Читаю настройки…','Reading settings…');
    try{
     let flags=item?.flags;
     if(!item){
      const node=sources[Number(value)];
      const view=await api('/api/fleet-control',{realm,source:node.id},AbortSignal.any([abort.signal,AbortSignal.timeout(45000)]));
      if(view?.source!==node.id||view.pending!==null||!/^[a-f0-9]{64}$/.test(view.revision))throw Error(incomplete);
      flags=portable(view.network?.settings);
      if(Object.keys(flags).length!==fields.length)throw Error(incomplete);
     }
     if(!active()||!source.isConnected)return;
     if(sync){
      syncFrom={node:sources[Number(value)],flags};
      selected.delete(syncFrom.node);
     }
     fields.forEach(k=>delete values[k]);Object.assign(values,flags);
     edit();
     if(sync)return;
     const select=root.querySelector('[data-template-source]');
     select.value=value;select.onchange();
     root.querySelector('[data-template-note]').textContent=origin+' · '+t('Загружено в форму. Выберите параметры и проверьте изменения.','Loaded into form. Select settings and review changes.');
    }catch(e){if(active()&&source.isConnected){phase='edit';controls.forEach(c=>c.disabled=false);update();note.textContent=e.message}}
   }
   bind('copy',()=>load(false));
   bind('sync',()=>load(true));
   for(const input of root.querySelectorAll('[data-batch-node]')){
    const node=nodes[Number(input.dataset.batchNode)];
    input.onchange=()=>{if(input.checked&&node!==syncFrom?.node)selected.add(node);else selected.delete(node);update()};
   }
   for(const select of root.querySelectorAll('select[name]')){
    select.onchange=()=>{
     if(syncFrom)return;
     if(select.value==='')delete values[select.name];
     else values[select.name]=select.value==='on';
     update();
    };
   }
   update();
   bind('review',review);
  }
  function draw(message,buttons='',warn=false){
   const list=rows.map(row=>{
    const delta=Object.entries(row.patch||{}).map(([k,v])=>'<div>'+E(labels[k])+' · '+flag(row.before[k])+' → '+flag(v)+'</div>').join('');
    return '<li><span><bdi>'+E(label(row.node))+'</bdi>'+delta+'</span><strong>'+E(row.status)+'</strong></li>';
   }).join('');
   root.innerHTML='<section class="fleet-control"><h3>'+t('Изменения по роутерам','Changes by router')+'</h3>'+syncLabel()+'<ul class="fleet-events">'+list+
    '</ul><div tabindex="-1" data-batch="status" role="status" class="fleet-trial '+(warn?'note warn':'muted')+'">'+E(message)+'</div>'+
    '<div class="form-actions">'+buttons+'</div></section>';
   get('status').focus({preventScroll:true});
  }
  function finish(message,warn=false){
   phase='end';
   clearInterval(clock);
   for(const row of rows)if(row.status===waiting)row.status=t('Пропущен','Skipped');
   draw(message,button('refresh',t('Обновить список','Refresh list')),warn);
   bind('refresh',refresh);
  }
  function stop(err){
   if(!active())return;
   const unknown=['apply','trial','decision'].includes(phase);
   current.status=unknown?t('Проверьте результат','Check status'):t('Не применено','Not applied');
   finish(label(current.node)+' · '+err.message+' '+t('Очередь остановлена.','Queue stopped.')+(unknown?' '+uncertain:''),true);
  }
  async function review(){
   if(phase!=='edit')return;
   phase='read';
   rows=nodes.filter(node=>selected.has(node)&&node!==syncFrom?.node).map(node=>({node,status:waiting}));
   if(!rows.length){edit();return}
   try{
    for(const row of rows){
     current=row;
     draw(t('Проверяю настройки','Checking settings')+' · '+label(row.node));
     if(syncFrom&&row===rows[0])await verifySource();
     const view=await read(row);
     if(view.pending)throw Error(busy);
     row.revision=view.revision;
     row.before=view.network.settings;
     row.patch=Object.fromEntries(Object.entries(values).filter(([k,v])=>!excluded.get(row.node).has(k)&&row.before[k]!==v));
     row.desired={...row.before,...row.patch};
     if(!Object.keys(row.patch).length)row.status=t('Без изменений','Unchanged');
    }
    work=rows.filter(row=>Object.keys(row.patch).length);
    phase='preview';
    draw(work.length?t('Проверьте связь на каждом роутере и подтвердите изменения в течение 2 минут. Иначе роутер вернёт прежние настройки, а очередь остановится. Подтверждённые изменения сохранятся.','Check connectivity and confirm each router within 2 minutes. Otherwise it will revert and the queue will stop. Previously confirmed changes will remain.'):
     t('Выбранные параметры уже совпадают.','Selected settings already match.'),
     (work.length?button('start',t('Применить по очереди','Apply in sequence')+' · '+work.length,true):'')+button('back',t('Назад','Back')),!!work.length);
    bind('back',edit);
    bind('start',next);
   }catch(e){stop(e)}
  }
  // Plan just in time. Fleet tickets expire after 180 seconds, while the
  // administrator may need two minutes to verify *each* previous router.
  async function next(){
   if(!work.length){finish(t('Изменения сохранены и проверены.','Changes saved and verified.'));return}
   const row=current=work.shift();
   phase='plan';
   try{
    row.status=t('Сверка','Verifying');
    draw(t('Проверяю перед применением','Checking before applying')+' · '+label(row.node));
    if(syncFrom)await verifySource();
    const params={...scope(row),action:'settings',revision:row.revision,values:row.patch};
    const plan=await request('/api/actions/plan',{action:'fleet-control',params},90000);
    if(!matches(plan,row)){
     if(id32(plan?.id))await request('/api/actions/cancel',{plan_id:plan.id});
     throw Error(incomplete);
    }
    phase='apply';
    row.status=t('Применение','Applying');
    draw(t('Пробное применение','Applying trial settings')+' · '+label(row.node));
    const task=await request('/api/actions/apply',{plan_id:plan.id});
    if(!/^[a-f0-9]{24}$/.test(task?.id))throw Error(incomplete);
    const started=Date.now();
    let job;
    do{
     if(job)await new Promise(resolve=>setTimeout(resolve,1100));
     if(Date.now()-started>=90000)throw Error(incomplete);
     job=await request('/api/jobs/'+task.id);
     if(job?.id!==task.id)throw Error(incomplete);
    }while(job.state==='running');
    if(job.state!=='done'||job.result?.ok!==true||!trialOK(job.result.pending))throw Error(incomplete);
    const sentAt=Date.now(),view=await read(row);
    if(!trialOK(view.pending)||job.result.pending.id!==view.pending.id||!same(view.network.settings,row.desired))throw Error(incomplete);
    trial(row,view.pending,sentAt+1000*view.pending.seconds);
   }catch(e){stop(e)}
  }
  function trial(row,pending,deadline){
   phase='trial';
   row.status=t('Проверьте связь','Check connection');
   const keep=work.length?t('Сохранить и продолжить','Save and continue'):t('Сохранить изменения','Keep changes');
   draw(label(row.node)+' · '+t('Проверьте доступ к сети. До возврата настроек','Check network access. Time to rollback'),
    button('keep',keep,true)+(work.length?button('halt',t('Сохранить и остановиться','Save and stop')):'')+
    button('undo',t('Вернуть и остановиться','Undo and stop')),true);
   const timer=document.createElement('strong');
   timer.setAttribute('role','timer');timer.dataset.trialTime='';
   get('status').append(' ',timer);
   const expire=()=>stop(Error(t('Время подтверждения истекло.','The confirmation period expired.')));
   function tick(){
    if(!active()||phase!=='trial'){clearInterval(clock);return}
    const left=Math.max(0,Math.ceil((deadline-Date.now())/1000));
    timer.textContent=Math.floor(left/60)+':'+String(left%60).padStart(2,'0');
    if(!left)expire();
   }
   async function decide(undo,halt){
    if(phase!=='trial'||!ready()||row!==current)return;
    if(Date.now()>=deadline){expire();return}
    phase='decision';
    clearInterval(clock);
    row.status=undo?t('Возврат','Reverting'):t('Сохранение','Saving');
    draw(t('Сверяю результат','Verifying result')+' · '+label(row.node));
    try{
     const answer=await request('/api/fleet-decision',{...scope(row),id:pending.id,decision:undo?'undo':'confirm'},90000);
     if(answer?.ok!==true)throw Error(incomplete);
     const view=await read(row);
     if(view.pending||!same(view.network.settings,undo?row.before:row.desired))throw Error(incomplete);
     row.status=undo?t('Настройки возвращены','Reverted'):t('Сохранено','Saved');
     if(halt)finish(t('Очередь остановлена. Сохранённые ранее изменения остались в силе.','Queue stopped. Previously saved changes remain in effect.'));
     else await next();
    }catch(e){stop(e)}
   }
   bind('keep',()=>decide(false,false));
   bind('halt',()=>decide(false,true));
   bind('undo',()=>decide(true,true));
   clock=setInterval(tick,500);tick();
  }
  edit();
  return {changed,dispose};
 }
 return {mount};
})();
