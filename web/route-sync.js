'use strict';

// Synchronized lists are kept in a separate inbox. Loading one into the
// publication editor is local; review, policy and apply remain explicit.
const routeSyncPanel=(()=>{
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const esc=x=>E(String(x??''));
 function blocks(value){
  const [addr,len]=value.split('/');
  if(!len)return null;
  let digits;
  if(addr.includes(':')){
   const [l,r]=addr.split('::').map(v=>v?v.split(':'):[]);
   const nums=r?[...l,...Array(8-l.length-r.length).fill('0'),...r]:l;
   digits=nums.map(n=>n.padStart(4,'0')).join('');
  }else digits=addr.split('.').map(v=>Number(v).toString(16).padStart(2,'0')).join('');
  const start=BigInt('0x'+digits),size=1n<<BigInt(4*digits.length-Number(len));
  return {start,end:start+size,family:digits.length};
 }
 // An ordered interval sweep finds a containing network without comparing
 // every pair. Report parent domains with a real label boundary.
 function conflicts(rows){
  const entries=new Map(),nets=[],issues=[];
  let count=0;
  function found(a,b){if(++count<=25)issues.push([a,b])}
  for(const row of rows)for(const value of row.entries){
   const item={value,name:row.name||value};
   if(entries.has(value)){found(item,entries.get(value));continue}
   entries.set(value,item);
   const p=blocks(value);
   if(p)nets.push({...p,...item});
  }
  for(const [v,entry] of entries){
   if(v.includes('/'))continue;
   for(let dot=v.indexOf('.');dot>=0;dot=v.indexOf('.',dot+1)){
    const parent=entries.get(v.slice(dot+1));
    if(parent){found(entry,parent);break}
   }
  }
  nets.sort((a,b)=>a.family-b.family|| (a.start===b.start?a.end>b.end?-1:1:a.start<b.start?-1:1));
  let cover;
  for(const net of nets){
   if(!cover||net.family!==cover.family||net.start>=cover.end)cover=net;
   else found(net,cover);
  }
  return `<p>${t('Повторы и вложенные сети','Duplicate entries and overlapping networks')} · ${count}</p>`+
   issues.map(([x,y])=>`<p class="muted small">${esc(x.name)} · ${esc(x.value)} ↔ ${esc(y.name)} · ${esc(y.value)}</p>`).join('')+
   (count>issues.length?`<p>${t('Показаны первые 25','Showing first 25')}</p>`:'');
 }
 const labels=()=>({url:t('Загрузить с сайта','Import from URL'),push:t('Отправить на роутер','Send to router'),
   pull:t('Получить с роутера','Get from router'),inbox:t('Получено','Received')});
 const hours=h=>h?`${h} ${t('ч','h')}`:t('Однократно','Once');
 const listsHTML=rows=>rows.map(r=>`<details><summary>${esc(r.name)} · ${r.entries.length}</summary>
  <textarea readonly rows="5" aria-label="${esc(r.name)}">${esc(r.entries.join('\n'))}</textarea></details>`).join('');
 function mount(root,local,replace,realm){
  root.className='route-sync';
  root.innerHTML=`<summary>${t('Обмен списками и импорт по ссылке','List exchange and import from URL')}</summary>
   <div class="pub-tools"><button type="button" data-sync-check>${t('Найти пересечения','Check overlaps')}</button>
   <button type="button" data-sync-refresh>${t('Обновить','Refresh')}</button></div><div data-sync-conflicts></div>
   <div data-sync-body></div><p data-sync-status role="status" aria-live="polite"></p>`;
  const get=key=>root.querySelector('[data-sync-'+key+']');
  const body=get('body'),note=get('status');
  let active=false,state;
  const stale=()=>new Error(t('Обновите страницу и повторите проверку.','Refresh this page and try again.'));
  function message(value,error=false){note.className=error?'error':'muted small';note.textContent=value}
  const call=(op,q={})=>api('/api/route-sync',{op,...(op==='view'?{}:{revision:state.revision}),...q},AbortSignal.timeout(28000));
  async function run(fn){
   if(active||!root.isConnected)return;
   active=true;body.inert=true;
   message(t('Проверка…','Checking…'));
   try{const msg=await fn();if(root.isConnected)message(msg||'')}
   catch(e){if(root.isConnected)message(e.message||stale().message,true)}
   finally{active=false;body.inert=false}
  }
  const reload=async()=>{
   const v=await call('view');
   if(!root.isConnected)return;
   if(!v||realm&&v.realm!==realm||!v.drafts||!Array.isArray(v.managers)||!Array.isArray(v.peers)||!Array.isArray(v.allow))throw stale();
   state=v;draw();
  };
  root.ontoggle=()=>{if(root.open&&!state)run(reload)};
  get('refresh').onclick=()=>run(reload);
  get('check').onclick=()=>{get('conflicts').innerHTML=conflicts(local())};
  function draw(){
   const peers=state.peers,items=Object.entries(state.drafts);
   const peerName=id=>peers.find(p=>p.id===id)?.name||id;
   const option=(id,title)=>`<option value="${esc(id)}">${esc(title)}</option>`;
   body.innerHTML=`<p class="muted small">${t('По умолчанию обновляются черновики. Для опубликованного списка TXT, GeoSite или GeoIP можно отдельно включить автозамену.','Drafts sync by default. Published TXT, GeoSite or GeoIP lists can opt into automatic replacement.')}</p>
   <details data-sync-versions><summary>${t('Предыдущие публикации с запуска панели','Previous publications since startup')}</summary><div data-sync-archive></div></details>
   <div class="route-sync-grid"><label>${t('Действие','Action')}<select data-sync-kind>
    ${['url','push','pull'].map(k=>option(k,labels()[k])).join('')}</select></label>
   <label>${t('Обновление','Refresh interval')}<select data-sync-hours>${[0,1,6,24].map(h=>option(h,hours(h))).join('')}</select></label></div>
   <div data-sync-web><label>${t('Имя списка','List name')}<input data-sync-name maxlength="64" autocomplete="off"></label>
   <div class="route-sync-grid"><label>${t('Формат','Format')}<select data-sync-format><option value="">TXT</option><option value="geosite">GeoSite · .dat</option><option value="geoip">GeoIP · .dat</option></select></label>
   <label data-sync-code hidden>${t('Код группы','Group code')}<input data-sync-group autocomplete="off" maxlength="80" placeholder="youtube / DE"></label></div>
   <div data-sync-file-box hidden><label>${t('Файл на устройстве или ссылка ниже','Local file or URL below')}<input type="file" data-sync-file accept=".dat"></label>
   <p class="muted small">${t('База V2Fly до 48 МиБ. Импортируются домены RootDomain и Full, публичные сети IPv4 /14–/32 и IPv6 для хранения. Шаблоны и неподходящие сети пропускаются. DNS списков учитывает поддомены даже у Full. Проверьте результат перед публикацией.','V2Fly up to 48 MiB. Imports RootDomain and Full names, public IPv4 /14–/32 and stored IPv6. Patterns and unsupported networks are skipped. List DNS includes subdomains even for Full entries. Review before publishing.')}</p></div>
   <label>HTTPS<input data-sync-url type="url" autocomplete="off" placeholder="https://example.org/list.txt"></label>
   <p class="muted small">${t('Публичный HTTPS без паролей, параметров и переадресации. Списки TXT до 512 КиБ, по одной записи в строке.','Public HTTPS without credentials, query strings or redirects. TXT up to 512 KiB, one entry per line.')}</p>
   <details class="sync-merge"><summary>${t('Объединить подписки и задать исключения','Merge subscriptions and exclude entries')}</summary>
    <p class="muted small">${t('До трёх дополнительных адресов. Укажите по одному на строку. Для базы слева добавьте формат и код группы.','Up to three more URLs, one per line. Prefix a database URL with format and group code.')}</p>
    <label>${t('Другие источники','Additional feeds')}<textarea rows="3" data-sync-extra spellcheck="false" placeholder="https://example.org/a.txt&#10;geosite VIDEO https://example.org/site.dat"></textarea></label>
    <label>${t('Исключить из записей','Exclude entries')}<textarea data-sync-exclude rows="3" spellcheck="false" placeholder="example.org&#10;8.8.8.8"></textarea></label>
    <p class="muted small">${t('Исключения действуют на записи подписки. Домен включает поддомены. Адрес может снова появиться при разрешении DNS другого имени.','Exclusions apply to feed entries. Domains include subdomains. DNS for another name may still return an excluded IP.')}</p>
   </details></div>
   <div data-sync-network hidden>
    <label>${t('Роутер','Router')}<select data-sync-peer ${peers.length?'':'disabled'}>${peers.map(p=>option(p.id,p.name+' · '+p.ip)).join('')}</select></label>
    <p class="muted small">${t('На другом роутере разрешите управление и обмен списками для этого узла. Копируются сохранённые записи до 56 КиБ за раз, без правил и политик.','Grant this node management and list exchange on the other router. Up to 56 KiB of saved entries per transfer, without rules or policies.')}</p>
    <button type="button" data-sync-load>${t('Показать списки','Show lists')}</button>
    <div data-sync-names></div></div>
   <div class="pub-tools"><button type="button" data-sync-preview>${t('Предпросмотр','Preview')}</button></div>
   <div data-sync-output></div>
   ${items.length?`<h3>${t('Черновики и задания','Drafts and jobs')}</h3>`:''}
   ${items.map(([id,d],i)=>{
    const f=d.spec;
    return `<details data-sync-draft="${i}"><summary>${esc(f.names.join(', '))} · ${labels()[f.kind]} · ${esc(f.peer?peerName(f.peer):'HTTPS')}
     ${d.failed?' · '+t('Ошибка обновления','Refresh failed'):''}</summary>
     <p class="muted small">${hours(f.hours)} · ${esc(new Date(d.changed*1000).toLocaleString())} ${esc(f.url)}</p>
     ${f.format?`<p>${esc(f.format)} · ${esc(f.group)}</p>`:''}
     ${f.extra?.length?`<p>${f.extra.map(p=>esc([p.format,p.group,p.url].filter(Boolean).join(' '))).join('<br>')}</p>`:''}
     ${f.exclude?.length?`<p>${t('Исключения','Exclusions')} · ${esc(f.exclude.join(', '))}</p>`:''}
     ${listsHTML(d.lists)}
     ${(d.history||[]).map((v,n)=>`<details><summary>${t('Версия','Version')} · ${esc(new Date(v.changed*1000).toLocaleString())} · ${v.entries.length}</summary>${listsHTML([{name:f.names[0],entries:v.entries}])}<button type="button" data-sync-restore="${n}">${t('Восстановить черновик','Restore draft')}</button></details>`).join('')}
     ${d.bound?`<p class="${d.paused?'error':'muted'}">${d.paused?t('Автозамена приостановлена. Проверьте список, политику и DNS.','Replacement paused. Check entries, policy and DNS.'):t('Автозамена включена','Automatic replacement enabled')}</p>`:''}
     ${f.kind==='url'&&f.hours?`<button type="button" data-follow>${d.bound?t('Отключить автозамену','Disable replacement'):t('Обновлять опубликованный список','Follow this feed on the live list')}</button>`:''}
     <div class="pub-tools">
      ${f.kind==='push'?'':`<button type="button" data-use>${t('В редактор','Load in editor')}</button>`}
      ${f.hours?`<button type="button" data-pause>${t('Остановить обновление','Stop syncing')}</button>`:''}
      <button type="button" data-delete>${t('Удалить','Delete')}</button>
     </div></details>`;
   }).join('')}
   <details><summary>${t('Кому разрешён обмен','Exchange permissions')}</summary>
    <p class="muted small">${t('Отмеченный узел сможет читать все сохранённые именованные списки, включая выключенные, и передавать черновики. После изменения прав «Мои роутеры» разрешение нужно проверить снова.','Checked nodes may read all saved named lists, including disabled lists, and submit drafts. Check permissions again after changing My routers access.')}</p>
    ${state.managers.length||state.allow.length?`<div class="pub-options">${state.managers.map(p=>`<label><input type="checkbox" data-sync-allow value="${esc(p.id)}" ${state.allow.includes(p.id)?'checked':''}>${esc(p.name)} · ${esc(p.ip)}</label>`).join('')}</div>
    <button type="button" data-sync-grant>${t('Сохранить доступ','Save access')}</button>`:`<p>${t('Сначала разрешите управление в «Мои роутеры».','First grant management in My routers.')}</p>`}
   </details>`;
   get('versions').ontoggle=()=>{
    if(!get('versions').open)return;
    run(async()=>{
     const {realm:scope,versions}=await call('versions');
     if(scope!==state.realm||!root.isConnected)throw stale();
     const panel=get('archive');
     panel.innerHTML=versions.map((v,i)=>`<details><summary>${esc(new Date(v.changed*1000).toLocaleString())} · ${v.catalog.length}</summary>${listsHTML(v.catalog)}
      <button type="button" data-undo="${i}">${t('Загрузить в редактор','Load in editor')}</button></details>`).join('')||t('Нет сохранённых версий','No previous versions');
     panel.querySelectorAll('[data-undo]').forEach(button=>button.onclick=()=>run(()=>{
      if(!confirm(t('Заменить содержимое редактора, включая правила? Для публикации потребуется проверка.','Replace the editor contents including rules? Publishing requires review.')))return;
      const next=structuredClone(versions[button.dataset.undo].catalog);
      const problem=replace(next);
      if(problem)throw Error(uiText(problem));
      get('conflicts').innerHTML=conflicts(next);
      return t('Версия загружена. Проверьте политики и примените изменения.','Loaded. Review policies before applying.');
     }));
    });
   };
   const kind=get('kind'),peer=get('peer'),names=get('names'),out=get('output');
   const clear=()=>{out.replaceChildren();message('')};
   const options=values=>{
    names.innerHTML=values.length?`<div class="pub-options">${values.map(name=>`<label><input type="checkbox" value="${esc(name)}">${esc(name)}</label>`).join('')}</div>`:`<p>${t('Нет сохранённых списков','No saved lists')}</p>`;
   };
   const adjust=()=>{
    clear();names.replaceChildren();
    get('web').hidden=kind.value!=='url';get('network').hidden=kind.value==='url';
    get('load').hidden=kind.value!=='pull';
    const missing=kind.value!=='url'&&!peer.value;
    get('load').disabled=get('preview').disabled=missing;
    if(missing)names.textContent=t('Нет доступных роутеров. Проверьте подключение и обновите список.','No routers available. Check the connection and refresh the list.');
    else if(kind.value==='push')options(local().filter(r=>r.kind!=='ipv4').map(r=>r.name));
   };
   body.oninput=clear;
   get('format').onchange=()=>{
    clear();const geo=!!get('format').value;
    get('code').hidden=get('file-box').hidden=!geo;
    get('file').value='';get('hours').disabled=false;
   };
   get('file').onchange=()=>{clear();get('hours').disabled=!!get('file').files.length;if(get('hours').disabled)get('hours').value='0'};
   kind.addEventListener('change',()=>{get('file').value='';get('hours').disabled=false});
   kind.onchange=peer.onchange=adjust;
   get('load').onclick=()=>run(async()=>{
    const r=await call('index',{peer:peer.value});
    if(root.isConnected)options(r.names);
   });
   get('preview').onclick=()=>run(async()=>{
    out.replaceChildren();
    const url=kind.value==='url';
    const spec={kind:kind.value,hours:Number(get('hours').value),...(url?{url:get('url').value.trim(),names:[get('name').value.trim()]}:
     {peer:peer.value,names:[...names.querySelectorAll('input:checked')].map(e=>e.value)})};
    if(!spec.names.length||!spec.names[0])throw Error(t('Укажите имя или выберите списки.','Enter a name or select lists.'));
    if(url){
     const lines=k=>get(k).value.split(/\r?\n/).map(x=>x.trim()).filter(Boolean);
     const extra=lines('extra'),exclude=lines('exclude');
     if(extra.length>3||exclude.length>128)throw Error(t('До трёх дополнительных подписок и 128 исключений.','Up to three extra feeds and 128 exclusions.'));
     if(extra.length)spec.extra=extra.map(line=>{
      const v=line.split(/\s+/);
      if(v.length===1)return {url:v[0]};
      if(v.length===3&&/^geo(site|ip)$/i.test(v[0]))return {format:v[0].toLowerCase(),group:v[1].toUpperCase(),url:v[2]};
      throw Error(t('Проверьте дополнительную подписку.','Check the additional feed.'))
     });
     if(exclude.length)spec.exclude=exclude;
     if((exclude.length||extra.length)&&get('file').files.length)throw Error(t('Для объединения и исключений укажите ссылку вместо файла.','Use a URL for merging and exclusions.'));
    }
    if(url&&get('format').value){
     spec.format=get('format').value;spec.group=get('group').value.trim().toUpperCase();
     if(!/^[A-Z0-9_!.-]{1,80}$/.test(spec.group))throw Error(t('Укажите код группы.','Enter a group code.'));
     const file=get('file').files[0];
     if(file){
      if(file.size>48*1024*1024||!file.size||spec.url)throw Error(t('Выберите один файл до 48 МиБ и оставьте адрес пустым.','Choose one file up to 48 MiB and clear the URL.'));
      const res=await fetch('/api/geo-import',{method:'POST',mode:'same-origin',redirect:'error',headers:{'X-CSRF-Token':session.csrf,'Content-Type':'application/octet-stream','X-Geo-Format':spec.format,'X-Geo-Group':spec.group},body:file,signal:AbortSignal.timeout(60000)});
      const reply=await res.json();
      if(!res.ok||!Array.isArray(reply.entries)||!reply.entries.length)throw Error(reply.error||t('Группа не найдена.','Group not found.'));
      if(!root.isConnected)return;
      const name=spec.names[0],entries=reply.entries;
      out.innerHTML=listsHTML([{name,entries}])+conflicts([...local(),{name,entries}])+`<button type="button" data-sync-local>${t('В редактор','Load in editor')}</button>`;
      get('local').onclick=()=>run(async()=>{
       if(local().some(x=>x.name.toLowerCase()===name.toLowerCase()))throw Error(t('Выберите новое имя списка.','Choose a different list name.'));
       const problem=replace([...local(),{kind:'list',enabled:false,policy:'',name,entries}]);if(problem)throw Error(uiText(problem));
       out.replaceChildren();return t('В редактор добавлен выключенный список.','Added a disabled list to the editor.');
      });
      return;
     }
    }
    const q=await call('preview',{spec});
    if(!root.isConnected)return;
    const dest=spec.kind==='push'?peerName(spec.peer):t('Этот роутер','This router');
    const selected=new Set(spec.names.map(n=>n.toLowerCase()));
    const unchanged=spec.kind==='push'?[]:local().filter(r=>!selected.has(r.name.toLowerCase()));
    out.innerHTML=`<h3>${esc(dest)} · ${hours(spec.hours)}</h3>${listsHTML(q.lists)}
      ${conflicts([...unchanged,...q.lists])}
      <p class="muted small">${t('Та же подписка заменит свой черновик и отключит автозамену. Изменение источников или исключений создаёт отдельный черновик. Правила сохранятся.','Saving the same feed replaces its draft and stops auto-replacement. Changing sources or exclusions creates a separate draft. Active rules stay unchanged.')}</p>
      <button type="button" class="primary" data-sync-save>${spec.kind==='push'?t('Отправить черновик','Send draft'):t('Сохранить черновик','Save draft')}</button>`;
    get('save').onclick=()=>run(async()=>{
     out.replaceChildren();
     await call('save',{confirm:true,receipt:q.receipt,spec});
     await reload();return t('Черновик сохранён.','Draft saved.');
    });
   });
   get('grant')?.addEventListener('click',()=>run(async()=>{
    const allow=[...root.querySelectorAll('[data-sync-allow]:checked')].map(el=>el.value);
    if(!confirm(t('Изменить доступ к спискам для выбранных узлов?','Change list permissions for these nodes?')))return;
    await call('access',{allow,confirm:true});await reload();
   }));
   items.forEach(([id,d],i)=>{
    const row=body.querySelector('[data-sync-draft="'+i+'"]');
    row.querySelectorAll('[data-sync-restore]').forEach(button=>button.onclick=()=>run(async()=>{
     if(!confirm(t('Восстановить эту версию в черновик и остановить обновление? Публикация останется прежней.','Restore the draft and stop updates? The live list will stay unchanged.')))return;
     await call('restore',{id,version:button.dataset.syncRestore,confirm:true});await reload()
    }));
    row.querySelector('[data-follow]')?.addEventListener('click',()=>run(async()=>{
     if(!d.bound&&!confirm(t('Доверять всем источникам? Будущие изменения заменят содержимое опубликованного списка без дополнительного запроса. Для начала опубликуйте точную копию черновика. Ручная правка приостановит замену.','Trust all sources? Future updates will replace the active entries without another prompt. First publish an identical copy. Manual edits pause replacement.')+'\n'+d.spec.names[0]+' · '+[d.spec.url,...(d.spec.extra||[]).map(x=>x.url)].join('\n')))return;
     await call(d.bound?'unfollow':'follow',{id,confirm:true});await reload();
    }));
    for(const action of ['delete','pause'])row.querySelector('[data-'+action+']')?.addEventListener('click',()=>run(async()=>{
     if(action==='delete'&&!confirm(t('Удалить локальное задание и его черновик? Опубликованные маршруты сохранятся.','Delete this local job and draft? Published routes stay unchanged.')))return;
     await call(action,{id,confirm:true});await reload();
    }));
    row.querySelector('[data-use]')?.addEventListener('click',()=>run(async()=>{
     const current=await call('view');
     if(!root.isConnected)return;
     if(current.revision!==state.revision)throw stale();
     const next=[...local()],updates=[];
     for(const r of d.lists){
      const index=next.findIndex(x=>x.kind!=='ipv4'&&x.name.toLowerCase()===r.name.toLowerCase());
      const item={kind:'list',enabled:false,policy:'',name:r.name,entries:r.entries};
      if(index===-1)next.push(item);
      else{
       if(next[index].enabled)throw Error(t('Уже опубликован список','List already live')+' · '+r.name);
       updates.push(r.name);item.policy=next[index].policy||'';next[index]=item;
      }
     }
     if(updates.length&&!confirm(t('Заменить выключенные списки в редакторе?','Replace inactive lists in editor?')+'\n'+updates.join(', ')))return;
     const problem=replace(next);
     if(problem)throw Error(uiText(problem));
     get('conflicts').innerHTML=conflicts(next);
     return t('Списки добавлены в редактор. Проверьте и примените изменения.','Loaded into editor. Review and apply the changes.');
    }));
   });
  }
 }
 return {mount,conflicts};
})();

// Owner only. No listener or polling starts from opening the editor.
function mountRouteTools(root,realm){
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const esc=x=>E(String(x??''));
 const opts=(v,x)=>`<option value="${esc(v)}">${esc(x)}</option>`;
 root.innerHTML=`<summary>${t('DNS, доступность сайтов и статистика','DNS, site health and statistics')}</summary>
 <p class="muted small">${t('Расписание для каждого списка доступно в разделе','Schedule each list in')} <a href="#automation">${t('Автоматизация','Automation')}</a></p>
 <div data-tools></div><p data-tools-status role="status" aria-live="polite"></p>`;
 const main=$('[data-tools]',root),status=$('[data-tools-status]',root);
 const call=(op,q={})=>api('/api/list-tools',{op,realm,...(op==='view'?{}:{revision:state.revision}),...q});
 let busy=false,state,dirty=false;
 const run=async fn=>{
  if(busy||!root.isConnected)return;
  busy=true;main.inert=true;status.textContent=t('Проверка…','Checking…');status.className='muted';
  try{const msg=await fn();if(root.isConnected)status.textContent=msg||''}
  catch(e){status.className='error';status.textContent=e.message}
  finally{busy=false;main.inert=false}
 };
 const refresh=async()=>{
  const v=await call('view');if(!root.isConnected)return;
  if(!v?.settings||!v.revision)throw Error(t('Обновите панель.','Update the panel.'));
  state=v;dirty=false;render();
 };
 root.ontoggle=()=>{if(root.open&&!state)run(refresh)};
 function render(){
  const cfg=state.settings,clients=state.clients||[],ports=state.ports||[],pairs=Object.entries(state.pairs||{});
  const label=id=>state.peers[id]||id;
  const check=(id,title,value)=>`<label><input type="checkbox" data-rt-${id} ${value?'checked':''}>${esc(title)}</label>`;
  const get=id=>main.querySelector('[data-rt-'+id+']');
  const probes=new Map(cfg.checks.map(r=>[r.key,r]));
  const ms=v=>v?' · '+Number(v)+t(' мс',' ms'):'';
  const timing=v=>health(v?.state)+ms(v?.ms);
  const rates=values=>values?.length?values.map((v,j)=>'#'+(j+1)+' '+timing(v)+(v.bps?' · '+(v.bps/1024).toFixed(1)+t(' КиБ/с',' KiB/s'):'')).join(' / '):'';
  const health=x=>({ok:t('Доступен','Available'),failed:t('Ошибка','Failed'),unknown:t('Нет проверки','Unavailable')})[x]||'—';
  main.innerHTML=`<div class="pub-tools"><strong>${esc(!cfg.enabled?t('DNS выключен','DNS off'):ports.length?ports.join(' · '):t('Ожидание запуска или порт занят','Starting or port busy'))}</strong>
   <button type="button" data-rt-refresh>${t('Обновить','Refresh')}</button></div>
   <div class="route-sync-grid"><label>${t('Проверить сайт с роутера','Check site from this router')}<input data-rt-host placeholder="example.org" autocomplete="off"></label>
   <div class="form-actions"><button type="button" data-rt-test>${t('Проверить HTTPS','Check HTTPS')}</button></div></div>
   <p role="status" data-rt-result></p>
   <h3>DNS over HTTPS / DNS over TLS</h3>
   <div class="pub-options">${check('enable',t('Включить DNS на порту 42587','Enable DNS on port 42587'),cfg.enabled)}
   ${check('log',t('Хранить последние 128 запросов в памяти','Keep the last 128 requests in memory'),cfg.journal)}</div>
   <p class="muted small">${t('Для AdGuard Home на роутере укажите 127.0.0.1:42587. Порт 53 и текущие настройки DNS не меняются. Точка означает все публичные домены. Для остальных правил приоритет имеет самое длинное совпадение.','For local AdGuard Home use 127.0.0.1:42587. Existing DNS and port 53 stay unchanged. A dot matches public domains. The longest suffix wins.')}</p>
   <div data-rt-rules></div>
   <button type="button" data-rt-add>${t('Добавить DNS-сервер','Add DNS server')}</button>
   <h3>${t('Разрешить запросы из локальной сети','Allow LAN requests')}</h3>
   ${clients.length?`<div class="pub-options">${clients.map((row,i)=>check('client-'+i,row,cfg.clients.includes(row))).join('')}</div>`:`<p>${t('Устройства не выбраны. Доступен только сам роутер.','No devices selected. Router only.')}</p>`}
   <h3>${t('Выбор источника по доступности сайта','Choose source by site availability')}</h3>
   <div class="pub-options">${check('sample',t('Разрешить проверки скорости с этого роутера','Allow download samples from this router'),cfg.allowSample)}</div>
   <p class="muted small">${t('Только для панелей с правом проверки сайтов. До 8 запросов в минуту, до 128 КиБ с корня сайта. Учитывайте расход трафика.','For panels with website check permission only. Up to 8 requests per minute, up to 128 KiB from the site root. Consider metered traffic.')}</p>
   <p class="muted small">${t('Во вкладке «Приём» задайте основной источник одноимённых списков. Разрешите HTTPS-проверки на выбранных роутерах. При отказе основного резерв выбирается после двух проверок. Можно сравнить до 8 источников. Проверяется корень сайта с самого роутера каждые 90 секунд.','Choose a preferred source for matching lists in Receive. Allow HTTPS checks on the selected routers. Two failed primary checks can select a healthy backup. Compare up to 8 sources. Each router checks the site root every 90 seconds.')}</p>
   ${pairs.length?`<button type="button" data-rt-labels>${t('Загрузить названия списков','Load list names')}</button>`:''}
   ${pairs.map(([key,ids],i)=>{
    const h=state.health?.[key],r=probes.get(key),primary=state.primary[key];
    return `<section><h4 data-rt-title-${i}>${esc(key)}</h4><p>${t('Основной','Primary')} · ${esc(label(primary))} · ${health(h?.main)}${ms(h?.primary_ms)}</p>
     <div class="route-sync-grid"><label>${t('Резерв','Standby')}<select data-rt-alt-${i}>${opts('',t('Выключено','Off'))}${ids.map(id=>opts(id,label(id))).join('')}</select></label>
     <label>${t('До 3 доменов через запятую','Up to 3 domains, comma separated')}<input data-rt-site-${i} placeholder="example.org, cdn.example.org" value="${esc([r?.host,...(r?.sites||[])].join(', '))}"></label></div>
     ${ids.length>1?`<div data-rt-more-${i} hidden><p>${t('Другие резервы','Additional backups')}</p><div class="pub-options">${ids.map((id,j)=>check('peer-'+i+'-'+j,label(id),r?.others?.includes(id))).join('')}</div></div>`:''}
     <p>${t('Резерв','Standby')} · ${health(h?.backup)}${ms(h?.backup_ms)} ${h?.switched&&Math.abs(Date.now()/1000-h.last)<240?t('· Предпочтителен резерв','· Standby preferred')+' · '+esc(label(h.selected||r?.backup)):''} ${h?.last?esc(date(h.last)):''}</p>
     ${(r?.others||[]).map(id=>`<p>${esc(label(id))} · ${health(h?.times?.[id]?.state)}${ms(h?.times?.[id]?.ms)}</p>`).join('')}
     ${check('smart-'+i,t('Выбирать по времени ответа','Select by response time'),r?.smart)}
     <p class="muted small">${t('Два замера подряд быстрее на 20% и минимум на 50 мс. Время включает связь с роутером и ответ сайта.','Two consecutive wins of at least 20% and 50 ms. Times include the peer round trip and site response.')}</p>
     ${check('speed-'+i,t('Выбирать по скорости скачивания','Select by download speed'),r?.speed)}
     <p class="muted small">${t('Все сайты должны отвечать. Для скорости дважды сравнивается загрузка первой страницы первого домена с разницей от 20%. На каждом источнике разрешите замер. Ответы меньше 4 КиБ и перенаправления не дают оценки скорости.','All sites must respond. Speed uses the first domain’s home page. A lead of at least 20% twice is required. Allow sampling on each source. Redirects and responses under 4 KiB give no speed estimate.')}</p>
     ${Object.entries(h?.measurements||{}).map(([id,v])=>`<p class="muted small">${esc(label(id))} · ${esc(rates(v))}</p>`).join('')}
     <button type="button" data-rt-compare-${i}>${t('Сравнить сейчас','Compare now')}</button>
     <p data-rt-times-${i} role="status"></p></section>`
   }).join('')}
   <div class="form-actions"><button class="primary" data-rt-save type="button">${t('Сохранить настройки','Save settings')}</button></div>
   <h3>${t('Трафик по спискам','Traffic by list')}</h3>
   <p class="muted small">${t('Учитываются открытые соединения с адресами списков. Сайт и фактический выход по одному IP определить нельзя.','Open connections to list addresses. IP alone does not identify a site or its actual exit.')}</p>
   <button type="button" data-rt-traffic>${t('Показать трафик','Show traffic')}</button>
   <div data-rt-meter role="status"></div>
   <h4>${t('История трафика списков','List traffic history')}</h4>
   <div class="pub-tools" role="group" aria-label="${t('Период истории','History period')}">
    ${[['day',t('Сутки','Day')],['week',t('Неделя','Week')],['month',t('30 дней','30 days')]].map(([id,title])=>`<button type="button" aria-pressed="false" data-rt-period="${id}">${title}</button>`).join('')}
   </div>
   <p class="muted small">${t('Опрос раз в минуту. Короткие соединения и часть байтов до первого и после последнего замера могут не попасть в итог. Показаны действующие списки с текущим составом.','Sampled every minute. Short flows and bytes before the first or after the last sample may be missed. Only current versions of active lists are shown.')}</p>
   <div data-rt-history role="status"></div>
   <h3>${t('Запросы DNS по спискам','List DNS queries')}</h3>
   <p>${Object.entries(state.totals||{}).map(([name,n])=>{
    const v=state.usage?.[name];
    return esc(name)+' · '+esc(n)+(v?' · '+t('за 24 часовых интервала ','in 24 hourly buckets ')+esc(v.recent)+' · '+t('ошибок всего ','total errors ')+esc(v.failed)+' · '+esc(date(v.last)):'');
   }).join('<br>')||'—'}</p>
   <p class="muted small">${t('Учитываются запросы имён списков через TailscaleKeen за текущий сеанс. Смена настроек сбрасывает статистику.','Counts list lookups through this panel in the current session. Changing settings resets counters.')}</p>
   <div class="pub-options">${(state.recent||[]).slice().reverse().map(x=>`<p>${esc(date(x.at))} · ${esc(x.device)} · ${esc(x.host)} → ${esc(x.via)} ${esc(x.list)} · ${health(x.ok?'ok':'failed')}</p>`).join('')}</div>
   <button type="button" data-rt-clear>${t('Очистить статистику и журнал DNS','Clear DNS counters and log')}</button>`;
  main.oninput=e=>{if(e.target!==get('host'))dirty=true};
  const add=r=>{
   const box=document.createElement('div');box.className='route-sync-grid';
   box.innerHTML=`<label>${t('Домен','Domain')}<input data-domain value="${esc(r.domain)}" placeholder="example.org"></label>
     <label>${t('Сервер','Resolver')}<input data-server value="${esc(r.server)}" placeholder="https://dns.google/dns-query"></label>
     <label>${t('Публичный IP сервера','Public resolver IP')}<input data-ip value="${esc(r.ip)}" placeholder="8.8.8.8"></label>
     <div class="form-actions"><button type="button">${t('Удалить','Remove')}</button></div>`;
   $('button',box).onclick=()=>{box.remove();dirty=true};get('rules').append(box);
  };
  cfg.rules.forEach(add);
  get('add').onclick=()=>{dirty=true;add({domain:'',server:'',ip:''});get('rules').lastElementChild.querySelector('input').focus()};
  get('rules').insertAdjacentHTML('beforebegin',`<p class="muted small">${t('Пример DoT','DoT example')} · tls://dns.google · 8.8.8.8</p>`);
  const selectedExtras=(i,ids,backup)=>{
   const others=ids.filter((id,j)=>id!==backup&&get('peer-'+i+'-'+j)?.checked);
   if(others.length>6)throw Error(t('Выберите максимум 7 резервов.','Select at most 7 backups.'));
   return others.length?{others}:{};
  };
  pairs.forEach(([key,ids],i)=>{
   const r=probes.get(key),alt=get('alt-'+i),more=get('more-'+i);
   const smart=get('smart-'+i),speed=get('speed-'+i);
   smart.onchange=()=>{if(smart.checked)speed.checked=false};
   speed.onchange=()=>{if(speed.checked)smart.checked=false};
   if(r?.primary===state.primary[key]&&ids.includes(r.backup))alt.value=r.backup;
   if(!more)return;
   const update=()=>{
    more.hidden=!alt.value;
    ids.forEach((id,j)=>{const c=get('peer-'+i+'-'+j);c.closest('label').hidden=alt.value===id;if(alt.value===id)c.checked=false});
    get('times-'+i).textContent='';
   };
   alt.addEventListener('change',update);update();
  });
  function siteOptions(i){
   const [host,...sites]=get('site-'+i).value.trim().toLowerCase().split(/[\s,]+/).filter(Boolean);
   if(!host||sites.length>2||new Set([host,...sites]).size!==sites.length+1)throw Error(t('Укажите от одного до трёх разных доменов.','Enter one to three distinct domains.'));
   return {host,...(sites.length?{sites}:{}),...(get('speed-'+i).checked?{speed:true}:{})};
  }
  pairs.forEach(([key,ids],i)=>{get('compare-'+i).onclick=()=>run(async()=>{
   const dest=get('times-'+i),backup=get('alt-'+i).value,options=siteOptions(i),host=options.host;
   dest.textContent='';
   if(!ids.includes(backup)||!host)return t('Выберите резерв и укажите домен.','Select a standby and enter a domain.');
   const v=await call('compare',{key,backup,...options,...selectedExtras(i,ids,backup)});
   if(v.times){
    const rank=([id,x])=>x.state==='ok'?(options.speed?-(v.measurements?.[id]?.[0]?.bps||0):x.ms):Infinity;
    const rows=Object.entries(v.times).sort((a,b)=>rank(a)-rank(b));
    dest.replaceChildren(...rows.map(([id,res])=>{const el=document.createElement('span');el.style.display='block';el.textContent=label(id)+' · '+(rates(v.measurements?.[id])||timing(res));return el}));
    return;
   }
   dest.textContent=label(state.primary[key])+' · '+timing(v.primary)+' / '+label(backup)+' · '+timing(v.backup);
  })});
  get('traffic').onclick=()=>run(async()=>{
   const dest=get('meter');dest.textContent='';
   const v=await call('traffic');
   if(!v.available){dest.textContent=t('Нет полного списка адресов или доступа к соединениям.','Address list or connection table unavailable.');return}
   const size=n=>Number(n).toLocaleString(panelLanguage)+t(' Б',' B');
   dest.innerHTML=(v.rows||[]).map(row=>{
    const i=pairs.findIndex(([k])=>k===row.name),title=i>=0?get('title-'+i).textContent:row.name;
    return `<p><b>${esc(title)}</b> · ${row.via?esc(row.via):t('Этот роутер','This router')} · ${t('соединений','flows')} ${Number(row.flows)}${row.metered?' · ↓ '+size(row.down)+' ↑ '+size(row.up):''}${row.metered<row.flows?' · '+t('без счётчиков','unmetered')+' '+(row.flows-row.metered):''}</p>`;
   }).join('')||t('Нет действующих списков.','No active lists.');
   if(v.ambiguous)dest.append(t('Исключены пересечения · ','Ambiguous matches excluded · ')+Number(v.ambiguous));
   if(v.partial)dest.append(t(' Показана часть соединений.',' Partial connection table.'));
  });
  const periods=[...main.querySelectorAll('[data-rt-period]')];
  const loadHistory=(button,selector='')=>run(async()=>{
   const period=button.dataset.rtPeriod,dest=get('history');
   const report=await call('traffic_history',selector?{period,selector}:{period});
   if(!root.isConnected)return;
   for(const option of periods){
    option.classList.toggle('primary',option===button);
    option.setAttribute('aria-pressed',String(option===button));
   }
   const size=n=>Number(n).toLocaleString(panelLanguage)+t(' Б',' B');
   const names=key=>{
    const i=pairs.findIndex(([k])=>k===key);
    return esc(i>=0?get('title-'+i).textContent:key);
   };
   const rows=report.rows||[],points=report.points||[];
   const counts=[
    ['unavailable',t('Неполные или недоступные замеры','Incomplete or unavailable scans')],
    ['ambiguous',t('Совпадения с несколькими списками','Matches across multiple lists')],
    ['unmetered',t('Без счётчиков','Missing byte counters')],
    ['resets',t('Сбросы и скачки счётчиков','Counter resets or jumps')],
    ['skipped',t('Лимит, повторы или неподдерживаемые соединения','Limit, duplicate or unsupported flows')],
    ['baselines',t('Начальные замеры','Initial readings')]
   ].filter(([key])=>report[key]>0).map(([key,title])=>title+' · '+Number(report[key]));
   const gaps=Math.max(0,Number(report.expected)-Number(report.samples));
   const hours={day:24,week:168,month:720}[period];
   const byHour=new Map(points.map(p=>[Number(p.at),p]));
   const peak=Math.max(1,...points.map(p=>Number(p.up)+Number(p.down)));
   const bars=Array.from({length:hours},(_,i)=>{
    const p=byHour.get(Number(report.start)+i*3600);
    if(!p)return '';
    const height=Math.max(2,Math.round((Number(p.up)+Number(p.down))*54/peak));
    return `<rect x="${i}" width=".9" y="${55-height}" height="${height}"><title>${esc(date(p.at))} · ↓ ${size(p.down)} ↑ ${size(p.up)}</title></rect>`;
   }).join('');
   dest.innerHTML=`<p><b>${esc(date(report.start))} — ${esc(date(report.end))}</b><br>
    ${t('Часовых интервалов с учётом текущего','Hourly intervals including this hour')} · ${hours}
    <br>${t('Успешных замеров профиля','Successful profile scans')} · ${Number(report.samples)} · ${t('Минут без замера, примерно','Approx. minutes without a scan')} · ${gaps}</p>
    ${gaps?`<p class="muted small">${t('В пропуски входит время до начала наблюдения и периоды без активных списков.','Gaps include time before sampling started and periods with no active lists.')}</p>`:''}
    ${selector?`<button type="button" data-rt-all>${t('Все списки','All lists')}</button>`:''}
    ${report.partial?`<p class="note warn">${t('Не удалось получить полный каталог списков.','Full list catalogue unavailable.')}</p>`:''}
    ${rows.length?`<p><strong>↓ ${size(rows.reduce((n,x)=>n+Number(x.down),0))} ↑ ${size(rows.reduce((n,x)=>n+Number(x.up),0))}</strong></p>
     <svg width="100%" height="56" viewBox="0 0 ${hours} 56" preserveAspectRatio="none" fill="currentColor" role="img" aria-label="${t('Измеренные байты по часам','Measured bytes by hour')}">${bars}</svg>
     <p class="muted small">${t('Сумма по часам. Пустое место означает отсутствие измеренного трафика или пропуск.','Hourly totals. Blanks indicate no measured traffic or a missing sample.')}</p>
     <div class="pub-options">${rows.map(r=>`<p><b>${names(r.name)}</b> · ${r.via?esc(r.via):t('Этот роутер','This router')}<br>↓ ${size(r.down)} ↑ ${size(r.up)}
     ${!selector&&r.selector?`<button type="button" class="quiet" data-rt-single="${esc(r.selector)}">${t('График списка','List chart')}</button>`:''}</p>`).join('')}</div>`:
     `<p>${t('Нет измеренного прироста. Для расчёта нужны два последовательных замера соединения со счётчиками.','No measured increase. Two consecutive samples of a metered flow are needed.')}</p>`}
    ${counts.length?`<p class="muted small">${t('Исключено из подсчёта по всему профилю','Excluded across the profile')}<br>${counts.join('<br>')}</p>`:''}
    <p class="muted small">${t('До 4096 соединений за замер и 64 версий списков за сутки UTC.','Up to 4,096 flows per sample and 64 list versions per UTC day.')}
    ${report.archive?t('Сохранение на накопитель включено.','Storage archive enabled.'):t('В памяти до смены профиля или перезапуска. Сохранение доступно в архиве мониторинга.','Held in memory until a profile switch or restart. Enable storage in the monitoring archive.')}</p>
    ${report.archive_error?`<p class="note warn">${t('Архив содержит пропуски или ошибку записи.','Archive has gaps or a write error.')}</p>`:''}`;
   for(const item of dest.querySelectorAll('[data-rt-single]'))item.onclick=()=>loadHistory(button,item.dataset.rtSingle);
   if(selector)get('all').onclick=()=>loadHistory(button);
  });
  for(const button of periods)button.onclick=()=>loadHistory(button);
  if(pairs.length)get('labels').onclick=()=>run(async()=>{
   for(const id of new Set(pairs.map(([k])=>state.primary[k]))){
    const res=await api('/api/peer-lists',{source:id,realm});
    if(!root.isConnected)return;
    for(const entry of res.lists||[]){const i=pairs.findIndex(([k])=>k===entry.key);if(i>=0)get('title-'+i).textContent=entry.name}
   }
  });
  const discard=()=>!dirty||confirm(t('Отменить несохранённые изменения?','Discard unsaved changes?'));
  get('refresh').onclick=()=>{if(discard())run(refresh)};
  get('test').onclick=()=>run(async()=>{
    const dest=get('result');dest.textContent='';
    const r=await call('test',{host:get('host').value.trim().toLowerCase()});
    dest.textContent=[r.stage,r.status?'HTTP '+r.status:'',r.ip,r.route,r.provider,...r.lists||[],r.resolver?t('Правило DNS','DNS rule')+' · '+r.resolver:''].filter(Boolean).join(' · ');
  });
  get('save').onclick=()=>run(async()=>{
   const rules=[...get('rules').children].map(el=>({domain:$('[data-domain]',el).value.trim().toLowerCase(),server:$('[data-server]',el).value.trim(),ip:$('[data-ip]',el).value.trim()}));
   const checks=pairs.flatMap(([key,ids],i)=>{const backup=get('alt-'+i).value;return backup?[{key,primary:state.primary[key],backup,...selectedExtras(i,ids,backup),...siteOptions(i),...(get('smart-'+i).checked?{smart:true}:{})}]:[]});
   const settings={enabled:get('enable').checked,journal:get('log').checked,...(get('sample').checked?{allowSample:true}:{}),rules,clients:clients.filter((row,i)=>get('client-'+i).checked),checks};
   if(!confirm(t('Применить настройки DNS и проверки сайтов? Выбранные домены будут отправляться указанным серверам и узлам.','Apply DNS and site checks? Selected domains will be sent to the configured resolvers and routers.')))return;
   await call('save',{confirm:true,settings});await refresh();return t('Сохранено. Обновите состояние через 20 секунд.','Saved. Refresh in 20 seconds.');
  });
  get('clear').onclick=()=>run(async()=>{if(discard()&&confirm(t('Удалить журнал и счётчики этого профиля?','Clear log and counters for this profile?'))){await call('clear',{confirm:true});await refresh()}});
 }
}
