'use strict';

Object.assign(enMessages,{
 'Проверьте формат файла и выбранный профиль Tailscale.':'Check the file format and the selected Tailscale profile.',
 'Не удалось сохранить копию сервисов. Проверьте свободное место.':'Unable to back up services. Check free space.',
 'Все выбранные правила уже сохранены.':'All selected rules are already saved.',
 'Правила LAN можно восстановить только в исходном профиле роутера.':'LAN rules can only be restored to the original router profile.',
 'В этом разделе нет доступных для копирования правил.':'There are no rules available to copy in this section.',
 'В списке LAN может быть до 64 сервисов.':'The LAN list supports up to 64 services.',
 'Новые и изменённые правила LAN сохранятся выключенными. Остальные правила сохранят своё состояние.':'New and changed LAN rules will be saved disabled. Other rules will retain their current state.'
});

const serviceBackups=(()=>{
 const t=serveText;
 const section=k=>k==='serve'?t('Роутер и сервисы','Router and services'):k==='lan'?t('Устройства LAN','LAN devices'):t('Домены и nginx','Domains and nginx');
 const omitted=n=>n?t('Пропущено ','Skipped ')+n:'';
 function render(s){
  const rows=s.copies.map((r,i)=>`<tr><td>${E(date(r.created))}</td><td>${section(r.kind)}</td><td>${E(r.count)}<small>${E(omitted(r.omitted))}</small></td>
  <td><div class="actions"><button data-copy="review" data-index="${i}">${t('Посмотреть','Review')}</button>
  <button data-copy="download" data-index="${i}">${t('Скачать','Download')}</button></div></td></tr>`).join('');
  return `<div id="service-backups"><h2>${t('Копии правил','Rule backups')}</h2>
   <p class="serve-hint">${t('Перед изменением панель сохраняет до пяти непустых копий каждого раздела для текущего профиля. В копию входят только редактируемые правила. Funnel и права на каталог не копируются.','The panel keeps up to five non-empty copies per section and profile before changes. Only editable rules are included. Funnel and catalog permissions are excluded.')}</p>
   <div class="actions"><label class="field"><span>${t('Раздел','Section')}</span><select id="copy-kind">${['serve','lan','domains'].map(k=>`<option value="${k}">${section(k)}</option>`).join('')}</select></label>
   <button data-copy="create" class="primary">${t('Сохранить на роутере','Save on router')}</button>
   <button data-copy="export">${t('Скачать JSON','Export JSON')}</button>
   <button data-copy="import">${t('Загрузить JSON','Import JSON')}</button><input type="file" hidden accept=".json,application/json" id="copy-file"></div>
   <p class="serve-hint">${t('В файле есть имена и адреса устройств. Храните его в надёжном месте.','Files include device names and addresses. Keep them private.')}</p>
   <div id="serve-edit" tabindex="-1"></div><h2>${t('На роутере','On this router')}</h2>
   ${!rows?`<p class="serve-hint">${t('Пока нет сохранённых копий.','No backups yet.')}</p>`:
    `<div class="table-wrap"><table class="table serve-table"><thead><tr><th>${t('Создано','Created')}</th><th>${t('Раздел','Section')}</th><th>${t('Правил','Rules')}</th><th>${t('Действия','Actions')}</th></tr></thead><tbody>${rows}</tbody></table></div>`}</div>`;
 }
 function download(f){
  const a=document.createElement('a');
  a.href=URL.createObjectURL(new Blob([JSON.stringify(f)],{type:'application/json'}));
  a.download=`TailscaleKeen-${f.kind}-${f.created}.json`;
  a.click();
  setTimeout(()=>URL.revokeObjectURL(a.href),30000);
  if(f.omitted)toast(omitted(f.omitted));
 }
 function describe(r,k){
  if(k==='domains')return r.domain+' → 127.0.0.1:'+r.target_port;
  if(k==='lan')return r.name+' · '+r.protocol.toUpperCase()+' '+(r.domain||'')+':'+r.port+' → '+r.ip+':'+r.target_port+' · '+r.mac+' · '+r.peers.join(', ');
  return [r.service,serveProtocols[r.protocol],r.port+r.path,'→',r.target,r.proxy_protocol?'PROXY v'+r.proxy_protocol:''].filter(Boolean).join(' ');
 }
 function review(root,f,current,realm,close){
  const box=$('#serve-edit',root),k=f.kind,native=k==='serve',domains=k==='domains';
  const rules=domains?f.domains.rules:f[k],live=current.rules||[];
  let changes=0;
  const items=rules.map((r,i)=>{
   const prev=live.find(x=>domains?x.domain===r.domain:k==='lan'?x.id===r.id:
     x.service===r.service&&x.port===r.port&&x.path===r.path);
   const locked=native&&prev&&(!prev.editable||prev.public||prev.reason||prev.protocol!==r.protocol);
   const same=prev&&describe(prev,k)===describe(r,k)&&(k!=='lan'||prev.domain===r.domain);
   const status=locked?t('Недоступно','Unavailable'):same?t('Без изменений','Unchanged'):prev?t('Заменить','Replace'):t('Добавить','Add');
   if(!locked&&!same)changes++;
   const choice=locked||same?status:native?`<button data-restore="${i}">${status}</button>`:
    `<label><input type="checkbox" value="${i}"> ${status}</label>`;
   return `<tr><td>${choice}</td><td>${E(describe(r,k))}${prev&&!same?`<small>${t('Сейчас','Current')} · ${E(describe(prev,k))}</small>`:''}</td></tr>`;
  }).join('');
  box.innerHTML=`<h3>${section(k)} · ${E(date(f.created))}</h3>
   <p class="note">${native?t('Проверяйте правила по одному. Подтверждение опубликует выбранный порт.','Review one rule at a time. Confirming publishes the selected port.'):t('Отметьте нужные правила. Новые и изменённые правила будут выключены, остальные сохранятся.','Select rules to restore. New and changed rules will be disabled. Other rules are kept.') } ${E(omitted(f.omitted))}</p>
   <div class="table-wrap"><table class="table"><thead><tr><th>${t('Действие','Action')}</th><th>${t('Правило','Rule')}</th></tr></thead><tbody>${items}</tbody></table></div>
   <div class="actions">${native||!changes?'':`<button class="primary" data-review disabled>${t('Проверить выбранные','Review selected')}</button>`}
   <button data-close>${t('Закрыть','Close')}</button></div>`;
  $('[data-close]',box).onclick=close;
  box.onchange=null;
  box.focus();
  for(const b of $$('[data-restore]',box))b.onclick=()=>{
   const r=rules[+b.dataset.restore];
   const prev=live.find(x=>x.service===r.service&&x.port===r.port&&x.path===r.path);
   const params={...r,operation:prev?'update':'add',revision:current.revision};
   if(!r.proxy_protocol)delete params.proxy_protocol;
   if(!r.proxy_protocol&&prev?.proxy_protocol)params.proxy_protocol=0;
   void plan('serve',params);
  };
  const apply=$('[data-review]',box);
  if(!apply)return;
  const selected=()=>$$('input:checked',box).map(el=>rules[+el.value]);
  box.onchange=()=>{apply.disabled=!selected().length;};
  apply.onclick=()=>{
   if(!domains)return plan('service-lan-import',{rules:selected(),realm,revision:current.revision});
   const combined=new Map(live.map(r=>[r.domain,r]));
   for(const r of selected())combined.set(r.domain,{...r,enabled:false});
   const {engine,port}=live.length?current:f.domains;
   return plan('service-domains',{revision:current.revision,port,engine,rules:[...combined.values()]});
  };
 }
 function bind(root,s,reload,close){
  const area=$('#service-backups',root),file=$('#copy-file',area);
  const run=async(action,params,save=false)=>{
   if(area.hasAttribute('aria-busy'))return;
   area.setAttribute('aria-busy','true');
   try{
    const data=await api('/api/service-archive',{realm:s.realm,operation:action,...params});
    if(!area.isConnected)return;
    if(save)return download(data.file);
    if(action==='create'){
     toast([t('Копия сохранена','Backup saved'),omitted(data.omitted)].filter(Boolean).join(' · '));
     return reload();
    }
    const kind=data.file.kind;
    const current=await api(kind==='domains'?'/api/service-domains':kind==='lan'?'/api/lan-services':'/api/serve');
    if(area.isConnected)review(area,data.file,current,s.realm,close);
   }catch(e){if(area.isConnected)toast(e.message,true);}
   finally{area.removeAttribute('aria-busy');}
  };
  file.onchange=async()=>{
   const item=file.files[0]; file.value='';
   if(!item)return;
   try{
    if(item.size>s.limit)throw Error();
    const data=JSON.parse(await item.text());
    if(area.isConnected)await run('validate',{file:data});
   }catch{toast(t('Выберите корректный файл JSON до 768 КиБ.','Choose a valid JSON file up to 768 KiB.'),true);}
  };
  for(const b of $$('[data-copy]',area))b.onclick=()=>{
   const op=b.dataset.copy;
   if(op==='import')return file.click();
   if(op==='create'||op==='export')return run(op,{kind:$('#copy-kind',area).value},op==='export');
   return run('read',{id:s.copies[+b.dataset.index].id},op==='download');
  };
 }
 return {render,bind};
})();
