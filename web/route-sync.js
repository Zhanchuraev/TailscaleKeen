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
 // every pair. Exact hostnames only, no speculative expansion of DNS suffixes.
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
   body.innerHTML=`<p class="muted small">${t('Обновляются только черновики. Публикация и политики остаются под вашим контролем.','Only drafts sync. You control publication and routing policies.')}</p>
   <div class="route-sync-grid"><label>${t('Действие','Action')}<select data-sync-kind>
    ${['url','push','pull'].map(k=>option(k,labels()[k])).join('')}</select></label>
   <label>${t('Обновление','Refresh interval')}<select data-sync-hours>${[0,1,6,24].map(h=>option(h,hours(h))).join('')}</select></label></div>
   <div data-sync-web><label>${t('Имя списка','List name')}<input data-sync-name maxlength="64" autocomplete="off"></label>
   <label>HTTPS · TXT<input data-sync-url type="url" autocomplete="off" placeholder="https://example.org/list.txt"></label>
   <p class="muted small">${t('Публичный HTTPS без паролей, параметров и переадресации. По одной записи в строке, до 512 КиБ.','Public HTTPS without credentials, query strings or redirects. One entry per line, up to 512 KiB.')}</p></div>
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
     ${listsHTML(d.lists)}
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
    const q=await call('preview',{spec});
    if(!root.isConnected)return;
    const dest=spec.kind==='push'?peerName(spec.peer):t('Этот роутер','This router');
    const selected=new Set(spec.names.map(n=>n.toLowerCase()));
    const unchanged=spec.kind==='push'?[]:local().filter(r=>!selected.has(r.name.toLowerCase()));
    out.innerHTML=`<h3>${esc(dest)} · ${hours(spec.hours)}</h3>${listsHTML(q.lists)}
      ${conflicts([...unchanged,...q.lists])}
      <p class="muted small">${t('Заменит одноимённый черновик этого источника. Действующие правила сохранятся.','Replaces a matching draft from this source. Active rules stay unchanged.')}</p>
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
