'use strict';

// Publication is a draft until the normal server-side plan is confirmed.
// No calls to the native router configuration API are made on this page.
const publicationPanel=(()=>{
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const tabs=[['dns','Публикация','Publish'],['receive','Приём','Receive']];
 const tr=uiText;
 const catalogBytes=512*1024;
 const invalid='Проверьте названия списков, адреса и повторы.';
 const tooLarge='Каталог занимает больше 512 КиБ. Уменьшите объём списков.';
 // Match encoding/json with HTML escaping off, including the two line separators.
 const byteSize=json=>new TextEncoder().encode(json.replace(/\u2028/g,'\\u2028').replace(/\u2029/g,'\\u2029')).length;
 const incomplete='Роутер вернул неполный ответ. Проверьте соединение.';
 const headers=keys=>'<thead><tr>'+keys.map(k=>'<th scope="col">'+tr(k)+'</th>').join('')+'</tr></thead>';
 const table=(labels,rows,empty)=>rows?`<table class="pub-table">${headers(labels)}<tbody>${rows}</tbody></table>`:
  `<p class="pub-empty muted">${tr(empty)}</p>`;
 function view(){
  return intro(tr('Публикация маршрутов'),tr('Направляйте трафик к выбранным адресам через нужный роутер или телефон без Exit Node.'))+
   `<div id="route-directions" class="publication">
   <div class="pub-tabs" role="tablist" aria-label="${tr('Публикация маршрутов')}">
   ${tabs.map(([id,ru,en],i)=>`<button type="button" role="tab" id="pub-${id}" aria-selected="${!i}" aria-controls="panel-${id}" tabindex="${i?-1:0}">${t(ru,en)}</button>`).join('')}
   </div>
   <div role="tabpanel" id="panel-dns" aria-labelledby="pub-dns">
   <div id="public-routes">
    <div id="public-status" role="status"></div>
    <div id="public-error" class="error" role="alert"></div>
    <div id="public-content"></div>
    <div class="section-heading pub-live-heading"><h2>${t('Действующие маршруты','Active routes')}</h2>
    <button type="button" class="icon-button" id="public-refresh" title="${tr('Обновить')}" aria-label="${tr('Обновить')}">${icon('refresh')}</button></div>
    <div id="pub-live"></div>
   </div>
   </div>
   <div role="tabpanel" aria-labelledby="pub-receive" id="panel-receive" hidden>
    <section id="route-receive"><h2>${tr('Через другие устройства')}</h2>
     <div id="pub-ipv6-sources"></div>
     ${lanCapacityNotice()}<div id="receiver-editor"></div>
     <a href="#lan-access">${tr('Настроить доступ устройств')}</a>
    </section>
   </div>
   </div><p class="muted small">${tr('Локальные сети публикуются отдельно.')} <a href="#routes">${tr('Подсети и DNS')}</a></p>`;
 }
 function select(id){
  const root=$('.publication');
  if(!root)return;
  for(const [key] of tabs){
   const tab=$('#pub-'+key,root),panel=$('#panel-'+key,root);
   tab.setAttribute('aria-selected',String(key===id));
   tab.tabIndex=key===id?0:-1;
   if(panel)panel.hidden=key!==id;
  }
  $('#public-routes',root).hidden=id==='receive';
 }
 function bind(){
  const controls=$$('.pub-tabs button');
  controls.forEach((b,i)=>{
   b.onclick=()=>select(tabs[i][0]);
   b.onkeydown=e=>{
    const j={ArrowLeft:1-i,ArrowRight:1-i,Home:0,End:1}[e.key];
    if(typeof j!=='number')return;
    e.preventDefault();controls[j].click();controls[j].focus();
   };
  });
 }
 function focus(selector){
  if(!$('.publication'))return;
  if(['#route-receive','#pub-groups','#pub-receive','#pub-assign'].includes(selector))select('receive');
  if(['#route-sync > summary','#public-routes','#egress-section','#pub-dns','#share-lists','#pub-live'].includes(selector))select('dns');
 }
 function modal(title,content,submit,accept='Сохранить'){
  const opener=document.activeElement;
  const dialog=document.createElement('dialog');
  dialog.className='pub-dialog';
  dialog.setAttribute('aria-labelledby','publication-title');
  dialog.innerHTML=`<form>
   <div class="dialog-head"><h2 id="publication-title">${tr(title)}</h2>
    <button type="button" class="icon-button" data-cancel aria-label="${tr('Закрыть')}">×</button></div>
   ${content}
   <p role="alert" class="dialog-error error"></p>
   <div class="dialog-actions"><button type="submit" class="primary">${tr(accept)}</button>
   <button type="button" data-cancel>${tr('Отмена')}</button></div>
   </form>`;
  $('.publication').append(dialog);
  const form=$('form',dialog);
  decorateFields(form);
  $$('[data-cancel]',form).forEach(b=>b.onclick=()=>dialog.close());
  form.onsubmit=async e=>{
   e.preventDefault();
   const btn=$('[type=submit]',form);
   if(btn.disabled)return;
   btn.disabled=true;
   let problem;
   try{problem=await submit(form)}
   catch(error){$('.dialog-error',form).textContent=error.message;return}
   finally{btn.disabled=false}
   if(problem){$('.error',form).textContent=tr(problem);return}
   dialog.close();
  };
  dialog.onclose=()=>{
   dialog.remove();
   // The draft tables are redrawn on save, replacing the original button.
   if(opener?.isConnected||document.activeElement!==document.body)return;
   const root=$('.publication [role=tabpanel]:not([hidden])');
   if(!root)return;
   const attrs=[...opener.attributes].filter(a=>a.name.startsWith('data-')||a.name==='aria-label');
   const replacement=attrs.length&&$$('button:enabled',root).find(b=>attrs.every(a=>b.getAttribute(a.name)===a.value));
   (replacement||$('button:enabled',root))?.focus();
  };
  dialog.showModal();
  return form;
 }
 function matches(actual,expected){
  return Array.isArray(actual)&&actual.length===expected.length&&actual.every((r,i)=>{
   const a=expected[i];
   return r&&Object.keys(r).length===Object.keys(a).length&&r.name===a.name&&r.kind===a.kind&&r.enabled===a.enabled&&
    r.compact===a.compact&&r.ipv6===a.ipv6&&r.aaaa===a.aaaa&&r.policy===a.policy&&JSON.stringify(r.entries)===JSON.stringify(a.entries);
  });
 }
 function active(list){
  const entries=new Set();
  for(const row of list)if(row.enabled)for(const value of row.entries)if(!value.includes(':')||row.ipv6===true)entries.add(value);
  return [...entries];
 }
 const size=list=>list.reduce((n,r)=>n+r.entries.length,0);
 const v6only='Включите публикацию IPv6 в редакторе списка или добавьте домен либо IPv4.';
 const v6policy='Для IPv6 выберите «Как настроено в роутере» и укажите публичную сеть /32–/128.';
 const policyOf=r=>r.kind==='list'?r.policy:'system';
 const titleOf=r=>r.kind==='ipv4'?r.entries[0]:r.name;
 function entry(text,parse){
  let s=text.trim().toLowerCase().replaceAll('\\.','.');
  if(!s)return null;
  if(s.includes(':')){
   if(!/^[a-f0-9:]+(?:\/\d{1,3})?$/.test(s))return null;
   const [ip,bits='128']=s.split('/'),n=Number(bits);
   if(n<24||n>128||!ip.includes(':'))return null;
   try{
    const host=new URL('http://['+ip+']/').hostname.slice(1,-1);
    const [left,right]=host.split('::').map(v=>v?v.split(':'):[]);
    const nums=right?[...left,...Array(8-left.length-right.length).fill('0'),...right]:left;
    if(!/^[23]/.test(host)||nums.some((x,i)=>parseInt(x,16)%2**Math.max(0,Math.min(16,(i+1)*16-n))))return null;
    return host+'/'+n;
   }catch{return null}
  }
  const ip=/^(\d+(?:\.\d+){3})(?:\/(\d{1,2}))?$/.exec(s);
  if(ip){
   const parts=ip[1].split('.').map(Number),bits=Number(ip[2]||32);
   if(bits<14||bits>32||parts.some(v=>v>255)||parts.join('.')!==ip[1]||parts.reduce((n,v)=>n*256+v,0)%2**(32-bits))return null;
   const [a,b]=parts;
   if(a===0||a===10||a===127||a>=224||a===100&&b>=64&&b<128||a===169&&b===254||
    a===172&&b>=16&&b<=31||a===192&&b===168||a===198&&(b===18||b===19))return null;
   return ip[1]+'/'+bits;
  }
  if(!/^[\p{L}\p{M}\p{N}.-]+$/u.test(s))return null;
  if(/\P{ASCII}/u.test(s))try{s=new URL('https://'+s).hostname}catch{return null}
  const parsed=parse(s,1);
  return parsed?.length===1&&!parsed[0].includes('/')?parsed[0]:null;
 }
 function parseMixed(text,parse){
  const values=new Set();
  for(const [i,raw] of text.split(/[\n,]/).entries()){
   if(!raw.trim())continue;
   const v=entry(raw,parse);
   if(!v)return {error:tr('Проверьте строку')+' '+(i+1)+' · '+raw.slice(0,60)};
   values.add(v);
  }
  return {values:[...values]};
 }
 function validate(list,parse,bytes,previous){
  if(!Array.isArray(list))return invalid;
  if(bytes>catalogBytes)return tooLarge;
  const keys=new Set();
  for(const [index,r] of list.entries()){
   if(!r||Object.keys(r).length!==(r.kind==='list'?(5+Number(r.compact===true)+Number(r.ipv6===true)+Number(r.aaaa===true)):4)||typeof r.enabled!=='boolean'||typeof r.name!=='string'||
    r.name!==r.name.trim()||[...r.name].length>64||/[\p{Cc}\p{Cf}]/u.test(r.name)||
    !Array.isArray(r.entries)||!r.entries.length||!r.entries.every(s=>typeof s==='string'))return invalid;
   if(r.kind==='ipv4'){
    if(r.entries.length!==1||!r.entries[0].includes('/'))return invalid;
   }else if(r.kind==='list'){
    if(!r.name||typeof r.policy!=='string'||(!r.policy&&r.enabled)||r.policy&&!/^(system|policy:[a-zA-Z0-9_-]{1,32})$/.test(r.policy))return invalid;
    if(r.aaaa===true&&(!r.entries.some(v=>!v.includes('/'))||r.policy&&r.policy!=='system'))return tr('Для AAAA добавьте домен и выберите «Как настроено в роутере».');
    if(r.ipv6===true){
     const networks=r.entries.filter(v=>v.includes(':'));
     if(!networks.length||networks.some(v=>Number(v.split('/')[1])<32)||r.policy&&r.policy!=='system')return v6policy;
    }else if(r.enabled&&r.entries.every(v=>v.includes(':')))return v6only;
   }else if(r.kind!=='dns'||!r.name||r.entries.some(s=>s.includes('/')))return invalid;
   // Edits replace entire entry arrays. Policy/toggle changes keep the
   // validated array, but still need metadata, IPv6 and size checks.
   const old=previous?.[index];
   if(old?.kind!==r.kind||old.entries!==r.entries){
    const values=r.kind==='list'?parseMixed(r.entries.join('\n'),parse).values:parse(r.entries.join('\n'),r.entries.length);
    if(!values||values.length!==r.entries.length||values.some((v,i)=>v!==r.entries[i]))return invalid;
   }
   const key=r.kind==='ipv4'?'ip:'+r.entries[0]:'list:'+r.name.toLowerCase();
   if(keys.has(key))return tr('Список с таким именем уже есть.');
   keys.add(key);
  }
  return '';
 }
 function migrate(state){
  if(state.catalog!==null)return state.catalog;
  const rows=state.entries.filter(v=>v.includes('/')).map(v=>({kind:'ipv4',name:'',enabled:state.enabled,entries:[v]}));
  const names=state.entries.filter(v=>!v.includes('/'));
  if(names.length)rows.push({kind:'dns',name:tr('Сохранённые домены'),enabled:state.enabled,entries:names});
  return rows;
 }
 function download(filename,text){
  const a=document.createElement('a');
  a.download=filename;
  a.href=URL.createObjectURL(new Blob([text+'\n'],{type:'text/plain;charset=utf-8'}));
  a.click();setTimeout(()=>URL.revokeObjectURL(a.href),3000);
 }
 // Keyboard focus stays on the combobox while the listbox is open.
 function combo(form,id,title,items,initial){
  const wrap=$('#'+id,form);
  wrap.className='pub-select';
  wrap.innerHTML=`<span id="${id}-label">${tr(title)}</span>
   <button type="button" role="combobox" aria-labelledby="${id}-label" aria-controls="${id}-options" aria-expanded="false" aria-haspopup="listbox"></button>
   <div id="${id}-options" role="listbox" aria-labelledby="${id}-label" hidden></div>`;
  const btn=$('button',wrap),box=$('[role=listbox]',wrap);
  let index=items.findIndex(v=>v.id===initial),cursor=-1;
  const options=items.map((item,k)=>{
   const el=document.createElement('div');
   el.setAttribute('role','option');el.id=id+'-opt-'+k;
   el.textContent=item.label;
   if(item.disabled)el.setAttribute('aria-disabled','true');
   el.onmousedown=e=>e.preventDefault();
   el.onclick=()=>choose(k);
   box.append(el);
   return el;
  });
  function close(){
   box.hidden=true;btn.setAttribute('aria-expanded','false');
   btn.removeAttribute('aria-activedescendant');
  }
  function show(){
   btn.textContent=items[index]?.label||tr('Выберите из списка');
   options.forEach((v,k)=>v.setAttribute('aria-selected',String(k===index)));
  }
  function choose(k){
   if(k<0||items[k].disabled)return;
   index=k;close();show();btn.focus();
  }
  function move(k){
   cursor=k;
   options.forEach((v,i)=>v.classList.toggle('current',i===k));
   if(k>=0){
    btn.setAttribute('aria-activedescendant',options[k].id);
    const el=options[k];
    if(el.offsetTop<box.scrollTop)box.scrollTop=el.offsetTop;
    if(el.offsetTop+el.offsetHeight>box.scrollTop+box.clientHeight)box.scrollTop=el.offsetTop+el.offsetHeight-box.clientHeight;
   }
  }
  function open(){
   const rect=btn.getBoundingClientRect(),below=innerHeight-rect.bottom-12,above=rect.top-22,up=below<270&&above>below;
   const height=Math.max(50,Math.min(270,up?above:below));
   Object.assign(box.style,{left:rect.left+'px',width:rect.width+'px',maxHeight:height+'px',
    top:up?'auto':rect.bottom+'px',bottom:up?(innerHeight-rect.top+10)+'px':'auto'});
   box.hidden=false;btn.setAttribute('aria-expanded','true');
   move(index<0?items.findIndex(v=>!v.disabled):index);
  }
  btn.onclick=()=>box.hidden?open():close();
  btn.onblur=close;
  btn.onkeydown=e=>{
   if(e.key==='Escape'&&!box.hidden){e.preventDefault();e.stopPropagation();close();return}
   if(['Enter',' '].includes(e.key)&&!box.hidden){e.preventDefault();choose(cursor);return}
   if(!['ArrowDown','ArrowUp','Home','End'].includes(e.key))return;
   e.preventDefault();
   if(box.hidden){open();return}
   const step=['ArrowDown','Home'].includes(e.key)?1:-1;
   let k=e.key==='Home'?-1:e.key==='End'?items.length:cursor;
   do{k+=step}while(items[k]?.disabled);
   if(items[k])move(k);
  };
  const dialog=form.closest('dialog');
  dialog.addEventListener('scroll',close);
  window.addEventListener('resize',close);
  dialog.addEventListener('close',()=>window.removeEventListener('resize',close),{once:true});
  show();
  return ()=>items[index]?.disabled?undefined:items[index]?.id;
 }

 function shareAccess(root,state){
  if(!state.reader_revision)return;
  const btn=$('#share-lists',root),status=$('#share-status',root);
  function paint(){
   const count=state.readers.length;
   status.textContent=count?tr('Разрешено устройств')+' · '+count+(state.reader_ready?' · '+tr('Доступ открыт'):' · '+tr('Ожидание запуска или публикации')):tr('Доступ закрыт');
  }
  paint();
  btn.onclick=()=>{
   const peers=new Map(data.tailscale.peers.filter(p=>p.ID&&p.ID!==data.tailscale.self.ID&&!p.Expired).map(p=>[String(p.ID),p]));
   const name=id=>peers.get(id)?.HostName||'#'+id;
   const available=[...new Set([...peers.keys(),...state.readers])].sort((a,b)=>name(a).localeCompare(name(b)));
   modal('Доступ к спискам',`<p>${tr('Отмеченные устройства увидят имена, домены и IPv4 всех включённых списков и смогут запрашивать их поддомены через этот роутер.')}</p>
    <div class="pub-options">${available.map((id,i)=>`<label>
    <input type="checkbox" name="reader" value="${i}" ${state.readers.includes(id)?'checked':''}>
    <span>${E(name(id))}<small>${E(address(peers.get(id)))}${peers.get(id)?.Online?'':' · '+tr('Не в сети')}</small></span></label>`).join('')||tr('Нет доступных устройств')}</div>
    <p class="muted small">${tr('Снимите все отметки, чтобы закрыть доступ. Это не меняет обычные IP-маршруты. Разрешение сохраняется отдельно для этой сети.')}</p>`,async form=>{
     const readers=$$('[name=reader]:checked',form).map(c=>available[c.value]);
     await api('/api/list-access',{readers,revision:state.reader_revision});
     const fresh=await api('/api/public-routes');
     if(root.isConnected&&fresh.list_realm===state.list_realm){
      for(const k of ['readers','reader_revision','reader_ready'])state[k]=fresh[k];
      paint();
     }
     return '';
    });
  };
 }
 function widePublic(prefix){
  return typeof prefix==='string'&&/^[\d.]+\/(1[4-9]|2[0-3])$/.test(prefix)&&!!entry(prefix);
 }
 function sourceMenus(form,available,chosen,labels){
  function activate(el){
   const id=available[Number(el.dataset.named)],box=$('[data-choices]',el);
   const all=$('[name=allRoutes]',el),refresh=$('button',el);
   let rows=[],loading=false,error='';
   function show(){
    const keys=chosen.get(id)||[];
    all.checked=!chosen.has(id);
    box.hidden=all.checked;
    refresh.hidden=all.checked;
    $('[data-skipped]',el).hidden=all.checked;
    $('[data-wide]',el).hidden=!all.checked;
    if(all.checked)return;
    const indexed=new Map(rows.map(x=>[x.key,x]));
    const selected=new Set(keys);
    for(const key of keys)if(!indexed.has(key))indexed.set(key,null);
    const names=new Map([...indexed].map(([key,x])=>[key,x?.name||tr('Сохранённый список')]));
    const skipped=new Set();
    for(const x of rows)for(const prefix of x.routes)if(widePublic(prefix))skipped.add(prefix);
    const note=$('[data-skipped]',el);
    note.hidden=!skipped.size;
    note.textContent=tr('Сетей /14–/23 в каталоге')+' · '+skipped.size;
    box.innerHTML=`<div data-list-pages></div><p role="status" class="muted small">${E(loading?tr('Загрузка…'):error||(!rows.length?tr('Нет доступных списков') : ''))}</p>`;
    routePages($('[data-list-pages]',box),[...indexed.keys()],(out,pageKeys)=>{
     out.innerHTML=pageKeys.map(key=>{
      const x=indexed.get(key);
      return `<div><label><input type="checkbox" value="${E(key)}" ${selected.has(key)?'checked':''}>
       <span>${E(names.get(key))}<small>${E(key.slice(0,6))}${x?' · '+tr('Домены')+' · '+x.domains.length+' · IPv4 · '+x.routes.length:''}</small></span></label>
       ${x?`<details data-addresses="${E(key)}"><summary>${tr('Домены и сети')}</summary><div class="pub-addresses"></div></details>`:''}</div>`;
     }).join('');
     // Large catalogues can contain thousands of addresses in one row.
     // Build a row's details once, when someone actually opens it.
     for(const details of $$('[data-addresses]',out))details.ontoggle=()=>{
      if(!details.open)return;
      const x=indexed.get(details.dataset.addresses);
      $('.pub-addresses',details).innerHTML=[...x.domains,...x.routes].map(E).join('<br>');
      details.ontoggle=null;
     };
     $$('input[type=checkbox]',out).forEach(item=>item.onchange=()=>{
      if(item.checked)selected.add(item.value);else selected.delete(item.value);
      chosen.set(id,[...selected].sort());
     });
    },names);
   }
   async function load(){
    if(loading||all.checked)return;
    loading=true;refresh.disabled=true;error='';show();
    try{
     const reply=await api('/api/peer-lists',{source:id,realm:data.list_realm});
     rows=reply.lists||[];
     for(const r of rows)labels.set(r.key,r.name);
    }catch(e){error=e.message;rows=[]}
    finally{loading=false;refresh.disabled=false;if(el.isConnected)show()}
   }
   all.onchange=()=>{
    if(all.checked)chosen.delete(id);else chosen.set(id,[]);
    if(!all.checked&&!rows.length&&!loading)load();else show();
   };
   refresh.onclick=load;
   all.checked=!chosen.has(id);
   if(all.checked)show();else load();
  }
  $$('[data-named]',form).forEach(activate);
 }
 // Only window the visible rows. The LAN editor keeps grants in its own
 // sets, including selections on other pages and outside the current search.
 function routePages(root,routes,drawRows,sources){
  const pageSize=50,paged=routes.length>pageSize;
  const label=sources?tr('Поиск по имени или адресу'):tr('Поиск по адресу или сети');
  root.innerHTML=`${paged?`<div class="pub-tools pub-pager">
   <input type="search" class="search" aria-label="${label}" placeholder="${label}">
   <button type="button" class="quiet" data-prev>${tr('Назад')}</button>
   <span class="muted small" role="status"></span>
   <button type="button" class="quiet" data-next>${tr('Далее')}</button>
   </div>`:''}
   <div data-results></div>`;
  const results=$('[data-results]',root);
  let matches=routes,offset=0;
  function display(){
   const end=Math.min(offset+pageSize,matches.length);
   drawRows(results,matches.slice(offset,end),matches);
   if(!paged)return;
   $('[data-prev]',root).disabled=offset===0;
   $('[data-next]',root).disabled=end===matches.length;
   $('[role=status]',root).textContent=(end?`${offset+1}–${end}`:'0')+' / '+matches.length;
  }
  if(paged){
   const search=$('input',root);
   search.onkeydown=e=>{if(e.key==='Enter')e.preventDefault()};
   search.oninput=e=>{
    const filter=e.target.value.trim().toLowerCase();
    matches=filter?routes.filter(v=>v.includes(filter)||sources?.get(v)?.toLowerCase().includes(filter)):routes;
    offset=0;display();
   };
   $('[data-prev]',root).onclick=()=>{offset-=pageSize;display()};
   $('[data-next]',root).onclick=()=>{offset+=pageSize;display()};
  }
  display();
 }
 function showLive(state){
  const live=new Set(state.live),routes=state.owned.filter(v=>live.has(v));
  const incoming=$('#pub-ipv6-sources');
  incoming.replaceChildren();
  if(state.received_ipv6?.length){
   const sources=state.received_ipv6;
   incoming.innerHTML=`<details><summary>IPv6 · ${t('Маршруты от узлов сети','Routes from network peers')} · ${sources.length}</summary>
    <p>${state.accept?t('Приём маршрутов в клиенте включён.','The client accepts routes.'):t('Приём маршрутов в клиенте выключен.','The client does not accept routes.')}</p>
    <p class="muted small">${t('Группы ниже относятся к IPv4. Настройте IPv6 и 4via6 в разделе','Groups below apply to IPv4. Set up IPv6 and 4via6 in')} <a href="#lan-access">${t('Доступ устройств','Device access')}</a>.</p><div></div></details>`;
   const labels=new Map(sources.map(v=>[v.route,v.name]));
   routePages($('div',incoming),[...labels.keys()],(el,rows)=>{
    el.innerHTML=rows.map(k=>`<p>${E(k)} · ${E(labels.get(k))}</p>`).join('');
   },labels);
  }
  const root=$('#pub-live');
  const byIP=new Map(),index=new Map(),groups=new Map(),sources=new Map();
  // Attribute each DNS answer to the most specific published network.
  // Never label unrelated addresses in the same subnet as shared hosting.
  const bits=ip=>ip.split('.').reduce((n,v)=>(n<<8)|Number(v),0)>>>0;
  for(const key of routes){
   if(key.includes(':'))continue;
   const [ip,len]=key.split('/');
   if(!index.has(+len))index.set(+len,new Map());
   index.get(+len).set(bits(ip),key);
  }
  for(const [name,ips] of Object.entries(state.dns_addresses||{})){
   if(!Array.isArray(ips))continue;
   for(const ip of ips){
    if(!byIP.has(ip))byIP.set(ip,new Set());
    byIP.get(ip).add(name);
   }
  }
  const masks=[...index.keys()].sort((a,b)=>b-a);
  let shared=0;
  for(const [ip,names] of byIP){
   const n=bits(ip);
   for(const len of masks){
    const key=index.get(len).get((n&(-1<<(32-len)))>>>0);
    if(!key)continue;
    if(names.size>1)shared++;
    if(!groups.has(key))groups.set(key,[]);
    groups.get(key).push({ip,names:[...names].sort()});
    break;
   }
  }
  const six=new Map();
  for(const [name,ips] of Object.entries(state.dns_aaaa||{})){
   if(!Array.isArray(ips))continue;
   for(const ip of ips){
    if(!live.has(ip+'/128'))continue;
    if(!six.has(ip))six.set(ip,new Set());
    six.get(ip).add(name);
   }
  }
  for(const [ip,names] of six){
   groups.set(ip+'/128',[{ip,names:[...names].sort()}]);
   if(names.size>1)shared++;
  }
  for(const [k,g] of groups)sources.set(k,g.map(x=>x.ip+' '+x.names.join(' ')).join(' '));
  function describe(v){
   const g=groups.get(v);
   if(!g)return '—';
   const cells=g.map(x=>`<div>${v===x.ip+'/32'?'':'<strong>'+E(x.ip)+'</strong> '}${x.names.length>1?'<span class="note warn">'+t('Общий IP','Shared IP')+'</span> ':''}${x.names.map(E).join(', ')}</div>`).join('');
   return g.length>3||sources.get(v).length>160?`<details><summary>${t('Показать имена','Show names')} · ${g.reduce((n,x)=>n+x.names.length,0)}</summary>${cells}</details>`:cells;
  }
  routePages(root,routes,(results,rows)=>{
   results.innerHTML=table(['Сеть назначения','Интерфейс',t('Домены по DNS','DNS names')],rows.map(v=>
    `<tr><td>${E(v)}</td><td>Tailscale</td><td class="pub-origin">${describe(v)}</td></tr>`).join(''),routes.length?'Совпадений нет. Попробуйте другое имя или адрес.':'Нет действующих маршрутов');
  },sources);
  if(shared){
   const p=document.createElement('p');p.className='note warn';p.dataset.sharedCount=String(shared);
   p.textContent=t('Адресов с несколькими доменами','Addresses shared by multiple domains')+' · '+shared+'. '+t('Правило действует для всех сайтов на таком IP.','A route affects all sites on the same address.');
   root.prepend(p);
  }
  if(!routes.length)return;
  const note=document.createElement('p');
  note.className='muted small';
  note.textContent=tr('Показаны объявления этой панели. Одобрение и доступ проверяйте в Headscale или Tailscale.');
  root.append(note);
 }
 function draw(root,state,warnings,parse){
  let list=migrate(state);
  if(!Array.isArray(list))throw Error(tr(incomplete));
  let encoded=JSON.stringify(list),bytes=byteSize(encoded);
  if(validate(list,parse,bytes)||state.catalog!==null&&(JSON.stringify(active(list))!==JSON.stringify(state.entries)||state.enabled!==!!state.entries.length)||
    !Array.isArray(state.live)||!state.live.every(x=>typeof x==='string'))throw Error(tr(incomplete));
  root.innerHTML=`<form id="public-routes-form">
   <section class="pub-editor"></section>
   <p class="pub-count muted small" role="status"></p>
   <p id="pub-share-size" class="muted small" role="status" hidden></p>
   ${warnings.length?`<div class="note warn">${warnings.join(' ')}</div>`:''}
   <div class="form-actions"><button type="submit" class="primary">${tr('Проверить и применить')}</button>
   <button type="button" class="text-link" id="pub-reset">${tr('Отменить изменения')}</button></div>
  </form>
  ${state.reader_revision?`<div class="pub-share"><button type="button" id="share-lists">${tr('Доступ к спискам')}</button><span class="muted small" id="share-status" role="status"></span></div>`:''}`;
  shareAccess(root,state);
  const form=$('#public-routes-form',root),error=$('#public-error');
  const snapshot=()=>encoded;
  let initial=snapshot();
  const changed=()=>form.isConnected&&initial!==snapshot();
  const editor={snapshot,changed,saved(value){initial=value;if(form.isConnected)paint()}};
  settingsEditors.set(form.id,editor);
  form.refreshPolicy=async()=>{
   try{
    const next=await api('/api/public-routes');
    if(form.isConnected&&state.input_revision&&state.input_revision===next.input_revision&&/^[a-f0-9]{64}$/.test(next.revision)){
     state.revision=next.revision;return;
    }
   }catch{}
   if(form.isConnected)error.textContent=tr('Настройки или профиль изменились. Обновите список маршрутов.');
  };
  showLive(state);
  const replace=(next,toggled)=>{
   const json=JSON.stringify(next),length=byteSize(json);
   const problem=validate(next,parse,length,list);
   if(problem)return problem;
   list=next;encoded=json;bytes=length;error.textContent='';paint(toggled);return '';
  };
  if(typeof routeSyncPanel!=='undefined'&&session?.role==='owner'){
   const pane=document.createElement('details');
   pane.id='route-sync';pane.className='section';
   root.prepend(pane);
   routeSyncPanel.mount(pane,()=>list,replace,state.list_realm);
   if(typeof mountRouteTools==='function'&&state.list_realm){
    const tools=document.createElement('details');
    tools.id='route-tools';tools.className='route-sync';pane.after(tools);mountRouteTools(tools,state.list_realm);
   }
  }
  const targets=(state.policy_choices||[]).filter(v=>v&&v.id&&v.label);
  const targetName=id=>egressLabel(id,targets.find(v=>v.id===id)?.label||id);
  editor.showConflict=rows=>{
   const validAddress=a=>/^\d{1,3}(?:\.\d{1,3}){3}(?:\/\d{1,2})?$/.test(a);
   let iterator;
   if(Array.isArray(rows?.groups)){
    const names=active(list),positions=new Map();
    list.forEach((v,row)=>{if(v.enabled)v.entries.forEach((key,entry)=>{
     if(!positions.has(key))positions.set(key,[]);
     positions.get(key).push({row,entry,policy:policyOf(v)});
    })});
    const groups=rows.groups;
    if(!groups.length||!groups.every(g=>g&&validAddress(g.address)&&Array.isArray(g.values)&&g.values.length&&
       g.values.every(k=>Number.isInteger(k)&&positions.has(names[k]))))return false;
    iterator=(function*(){
     for(const g of groups)for(const k of g.values)for(const loc of positions.get(names[k]))yield {...loc,address:g.address};
    })();
    const label=document.createElement('strong');
    label.textContent=t('Пересечений по адресам','Overlapping destinations')+' · '+groups.length;
    error.append(label);
   }else{
    if(!Array.isArray(rows)||rows.length!==2||!rows.every(r=>r&&Number.isInteger(r.row)&&Number.isInteger(r.entry)&&
       list[r.row]?.enabled&&list[r.row].entries[r.entry]&&r.policy===policyOf(list[r.row])&&validAddress(r.address))||
       rows[0].address!==rows[1].address||rows[0].policy===rows[1].policy)return false;
    iterator=rows.values();
   }
   const addLine=r=>{
    const item=list[r.row],entry=item.entries[r.entry];
    const box=document.createElement('div'),jump=document.createElement('button');
    jump.type='button';jump.className='text-link';
    jump.textContent=titleOf(item)+' · '+t('строка ','line ')+(r.entry+1);
    jump.onclick=()=>{
     const text=edit(r.row);
     if(!text)return;
     let start=0;
     for(let i=0;i<r.entry;i++)start+=item.entries[i].length+1;
     text.focus();text.setSelectionRange(start,start+entry.length);
    };
    box.append(jump,document.createTextNode(' · '+entry+' → '+r.address+' · '+targetName(r.policy)));
    error.append(box);
   };
   const more=document.createElement('button');
   more.type='button';more.textContent=t('Показать ещё','Show more');
   let next=iterator.next();
   const showMore=()=>{
    more.remove();
    for(let i=0;i<40&&!next.done;i++){addLine(next.value);next=iterator.next()}
    if(!next.done)error.append(more);
   };
   more.onclick=showMore;showMore();
   error.scrollIntoView({block:'nearest'});
   return true;
  };
  function edit(i,upload=false){
   const row=list[i];
   const f=modal('Список доменных имен',`
    <p class="pub-hint">${tr('Введите доменные имена, адреса или подсети, по одному в строке. Поддомены указывайте отдельно.')}</p>
    <label>${tr('Имя списка')}<input name="labelText" maxlength="64" required value="${E(row?.name||'')}" autocomplete="off" placeholder="YouTube" autofocus></label>
    ${upload?`<input type="file" name="file" accept=".txt,text/plain" aria-label="${tr('Загрузить')}">`:''}
    <div class="pub-box-title"><strong id="list-contents">${tr('Доменные имена, IPv4/IPv6-адреса')}</strong>
    <button type="button" class="pub-clear">${tr('Очистить')}</button></div>
    <textarea aria-labelledby="list-contents" name="domains" rows="12" autocapitalize="off" spellcheck="false" required placeholder="example.org&#10;video.example.org&#10;1.1.1.1&#10;8.8.8.0/24&#10;2001:4860::/32">${E(row?.entries.join('\n')||'')}</textarea>
    <label class="check-row"><input type="checkbox" name="compact" ${row?.compact?'checked':''}><span>${t('Объединять соседние IPv4 без добавления адресов','Merge adjacent IPv4 routes without adding addresses')}</span></label>
    <p class="muted small">${t('Включает ответы DNS. Для новых подсетей может потребоваться одобрение на сервере.','Includes DNS answers. New subnets may require server approval.')}</p>
    <label class="check-row"><input type="checkbox" name="ipv6" ${row?.ipv6?'checked':''}><span>${t('Публиковать указанные IPv6-адреса и сети','Advertise listed IPv6 addresses and networks')}</span></label>
    <label class="check-row"><input type="checkbox" name="aaaa" ${row?.aaaa?'checked':''}><span>${t('Добавлять IPv6-адреса доменов по DNS (AAAA)','Include domain IPv6 addresses from DNS (AAAA)')}</span></label>
    <p class="muted small">${t('Для IPv6 нужен обычный выход роутера с внешним IPv6. Указанные сети /32–/128 и адреса доменов /128 включаются независимо.','IPv6 requires a public IPv6 address on the default router uplink. Enable explicit /32–/128 prefixes and DNS /128 hosts separately.')}</p>
    <div class="pub-line-count muted small"></div>`,form=>{
     const {values,error}=parseMixed(form.elements.domains.value,parse);
     if(error)return error;
     const item={kind:'list',name:form.elements.labelText.value.trim(),entries:values,enabled:row?.enabled||false,policy:row?policyOf(row):''};
     if(form.elements.compact.checked)item.compact=true;
     if(form.elements.ipv6.checked)item.ipv6=true;
     if(form.elements.aaaa.checked)item.aaaa=true;
     const next=list.slice();
     next[i<0?list.length:i]=item;
     return replace(next);
   });
   const text=f.elements.domains;
   const existing=new Map();
   list.forEach((v,n)=>{if(n!==i)for(const e of v.entries)existing.set(e,titleOf(v))});
   const update=()=>{
    const entries=text.value.split(/[\n,]/).map(s=>s.trim().toLowerCase().replaceAll('\\.','.')).filter(Boolean);
    const repeated=entries.length-new Set(entries).size;
    const overlaps=[...new Set(entries.map(s=>existing.get(s)||existing.get(s+'/32')).filter(Boolean))];
    $('.pub-line-count',f).textContent=[tr('Записей')+' · '+entries.length,repeated?t('Повторов','Repeated')+' · '+repeated:'',overlaps.length?t('Также в списках','Also listed in')+' · '+overlaps.slice(0,5).join(', ')+(overlaps.length>5?'…':''):''].filter(Boolean).join(' · ');
   };
   text.oninput=update;update();
   $('.pub-clear',f).onclick=()=>{text.value='';update();text.focus()};
   if(!upload)return text;
   const file=f.elements.file;
   file.onchange=async()=>{
    if(!file.files[0])return;
    const btn=$('[type=submit]',f);
    file.disabled=btn.disabled=true;text.readOnly=true;
    try{
     if(file.files[0].size>catalogBytes)throw Error();
     text.value=new TextDecoder('utf-8',{fatal:true}).decode(await file.files[0].arrayBuffer());
     if(!f.elements.labelText.value)f.elements.labelText.value=file.files[0].name.replace(/\.txt$/i,'').slice(0,64);
     $('.error',f).textContent='';update();
    }catch{$('.error',f).textContent=tr('Нужен текстовый файл UTF-8 до 512 КиБ.')}
    finally{file.disabled=btn.disabled=false;text.readOnly=false}
   };
  }
  function rule(i,preset){
   const row=list[i];
   const eligible=list.map((r,j)=>({id:String(j),label:titleOf(r)})).filter(({id})=>Number(id)===i||!policyOf(list[id]));
   const policies=targets.map(v=>({id:v.id,label:targetName(v.id)+(v.available?'':' '+tr('— нет подключения')),disabled:!v.available}));
   const f=modal('Параметры DNS-маршрута',`<div id="pub-list"></div><div id="pub-policy"></div>
    ${check('enable',tr('Включено'),'',row?.enabled??true)}
    <p class="muted small" id="pub-policy-hint">${t('Политика определяет, через какое подключение роутера пойдёт трафик из Tailscale к адресам списка. Чтобы сохранить обычный выход, оставьте «Как настроено в роутере».','The policy selects the router connection for traffic from Tailscale to this list. Keep the router default to use the usual connection.')}</p>`,form=>{
     const key=selected(),id=target();
     if(!key||!id)return tr('Выберите список и доступную политику.');
     const next=list.slice();
     if(i!==-1&&String(i)!==key)next[i]=withoutRule(row);
     const r=next[key];
     next[key]={...r,kind:'list',name:r.name||titleOf(r),enabled:form.elements.enable.checked,policy:id};
     return replace(next);
   });
   const selected=combo(f,'pub-list','Имя списка',eligible,row?String(i):preset??(eligible.length===1?eligible[0].id:''));
   const target=combo(f,'pub-policy','Политика',policies,row?policyOf(row):'system');
   $('#pub-policy [role=combobox]',f).setAttribute('aria-describedby','pub-policy-hint');
   $(selected()?'#pub-policy button':'#pub-list button',f).focus();
  }
  const withoutRule=r=>({...r,kind:'list',name:r.name||titleOf(r),enabled:false,policy:''});
  function paint(toggled){
   $('.pub-count',form).textContent=tr('Записей')+' · '+size(list)+' · '+tr('В активных правилах')+' · '+active(list).length+
    ' · '+tr('Размер каталога')+' · '+Math.ceil(bytes/1024)+' / '+(catalogBytes/1024)+' '+tr('КиБ')+
    (changed()?' · '+tr('Изменения не сохранены'):'');
   $('#pub-reset').hidden=!changed();
   $('[type=submit]',form).disabled=!changed()&&!state.drift&&!state.degraded&&!state.pending;
   const empty=!list.length&&$('[type=submit]',form).disabled;
   $('.pub-count',form).hidden=empty;
   $('.form-actions',form).hidden=empty;
   const section=$('.pub-editor',form);
   const count=list.filter(r=>r.kind==='list'&&r.enabled).length;
   const limit=state.reader_list_limit,legacy=state.reader_page_size;
   const notice=count>limit?tr('Слишком много списков для обмена. Приём каталога будет недоступен.'):
    count>legacy?tr('Для получения такого каталога нужна панель 1.36.2 или новее. Старые клиенты не смогут загрузить списки.'):'';
   const share=$('#pub-share-size',form);
   share.hidden=!limit||empty;
   if(limit)share.textContent=tr('Активных списков для обмена')+' · '+count+' / '+limit+' · '+tr('Размер ответа до')+' '+Math.floor(state.reader_byte_limit/1024)+' '+tr('КиБ')+(notice?' · '+notice:'');
   share.classList.toggle('warn',!!notice);
   // The checkbox already reflects this change. Preserve both tables,
   // keyboard focus and the user's position in long lists.
   if(toggled!==undefined){
    const row=list[toggled],label=$('[data-edit="'+toggled+'"] + small',section);
    if(label){
     label.textContent=row.enabled?targetName(policyOf(row)):t('Правило выключено','Rule off');
     return;
    }
   }
   let rules='';
   const rows=list.map((r,i)=>{
    const title=E(titleOf(r)),policy=policyOf(r);
    let v6=0,v4=0;
    for(const entry of r.entries)if(entry.includes(':'))v6++;else if(entry.includes('/'))v4++;
    if(policy){
     const choice=targets.find(v=>v.id===policy);
     rules+=`<tr><td><label class="check-row"><input type="checkbox" aria-label="${tr('Включено')} · ${title}" data-enable="${i}" ${r.enabled?'checked':''}></label></td>
      <td><button type="button" class="text-link" data-rule="${i}">${title}</button></td>
      <td data-label="${tr('Политика')}">${E(targetName(policy))} ${choice?.available?'':tr('— нет подключения')}</td>
      <td><button type="button" class="text-link" data-unlink="${i}" aria-label="${tr('Удалить правило')} · ${title}">${tr('Удалить')}</button></td></tr>`;
    }
    return `<tr>
     <td><button type="button" class="text-link" data-edit="${i}">${title}</button>
      ${policy?`<small>${r.enabled?E(targetName(policy)):t('Правило выключено','Rule off')}</small>`:
       targets.length?`<button type="button" class="text-link pub-shortcut" data-link="${i}" aria-label="${t('Выбрать политику','Choose policy')} · ${title}">${t('Выбрать политику','Choose policy')}</button>`:''}</td>
     <td data-label="${tr('Доменные имена')}">${r.entries.length-v4-v6}</td>
     <td data-label="IPv4">${v4}</td><td data-label="IPv6">${v6}${v6&&!r.ipv6?' · '+t('Хранение','Stored only'):''}${r.aaaa?' · AAAA':''}</td>
     <td><div class="pub-tools"><button type="button" class="text-link" data-export="${i}" aria-label="${tr('Сохранить в файл')} · ${title}">${tr('Скачать')}</button>
      <button type="button" class="text-link" data-remove="${i}" aria-label="${tr('Удалить')} · ${title}">${tr('Удалить')}</button></div></td></tr>`;
   }).join('');
   const free=list.some(r=>!policyOf(r));
   section.innerHTML=`<div class="pub-tools pub-heading"><h2>${t('Списки доменов и IP','Domain and IP lists')} <span class="pill">${list.length}</span></h2>
    <button type="button" class="primary" data-add="dns"><span aria-hidden="true">＋</span> ${t('Добавить список','Add list')}</button>
    <button type="button" data-import>${tr('Загрузить')} TXT</button></div>
    ${rows?table(['Имя','Доменные имена','IPv4-адреса','IPv6-адреса','Управление'],rows):
     `<p class="pub-tip">${t('Объедините домены, IP-адреса и подсети одного сервиса в список. Затем выберите политику и проверьте изменения перед публикацией.','Group domains, IP addresses and subnets for one service into a list. Then choose a policy and review your changes before publishing.')}</p>`}
    <div id="egress-section">
    <div class="pub-tools pub-heading" ${rows?'':'hidden'}><h2>${tr('Правила маршрутизации')}</h2>
    <button type="button" data-add="rule" ${free?'':'hidden'} ${free&&targets.length?'':'disabled'}><span aria-hidden="true">＋</span> ${t('Добавить правило','Add rule')}</button></div>
    ${rules?table(['Включено','Имя списка','Политика','Управление'],rules):rows?`<p class="pub-tip">${t('Список сам по себе не публикуется. В правиле выберите список и политику выхода через этот роутер.','To publish a list, add a rule and choose which router policy to use for these destinations.')}</p>`:''}
    ${targets.length?'':`<p class="error">${tr('Не удалось получить политики роутера. Обновите страницу.')}</p>`}
    <p class="muted small">${t('IPv6 включается в редакторе списка. Сайты с общим IP тоже могут сменить маршрут.','Enable IPv6 in the list editor. Sites with a shared IP may also change route.')}</p></div>`;
   $('[data-add=dns]',section).onclick=()=>edit(-1);
   $('[data-import]',section).onclick=()=>edit(-1,true);
   $('[data-add=rule]',section).onclick=()=>rule(-1);
   for(const b of $$('[data-link]',section))b.onclick=()=>rule(-1,b.dataset.link);
   for(const b of $$('[data-rule]',section))b.onclick=()=>rule(Number(b.dataset.rule));
   for(const b of $$('[data-unlink]',section))b.onclick=()=>{
    const i=Number(b.dataset.unlink);
    modal('Удалить правило?',`<p>${E(titleOf(list[i]))} · ${tr('Список сохранится.')}</p>`,()=>replace(list.map((r,j)=>i===j?withoutRule(r):r)),'Удалить');
   };
   $$('[data-edit]',form).forEach(b=>b.onclick=()=>edit(Number(b.dataset.edit)));
   $$('[data-export]',form).forEach(b=>b.onclick=()=>download(titleOf(list[b.dataset.export]).replace(/[^\p{L}\p{N}.-]+/gu,'-')+'.txt',list[b.dataset.export].entries.join('\n')));
   $$('[data-remove]',form).forEach(b=>b.onclick=()=>{
    const i=Number(b.dataset.remove),row=list[i];
    modal('Удалить список?',`<p>${E(titleOf(row))}</p>${policyOf(row)?`<p>${tr('Связанное правило также будет удалено.')}</p>`:''}`,()=>replace(list.filter((_,idx)=>idx!==i)),'Удалить');
   });

   $$('[data-enable]',form).forEach(box=>box.onchange=()=>{
    const i=Number(box.dataset.enable),next=list.slice();
    next[i]={...next[i],enabled:box.checked};
    const problem=replace(next,i);
    if(problem){box.checked=!box.checked;error.textContent=tr(problem);toast(tr(problem),true)}
    else $('[data-enable="'+i+'"]',form).focus({preventScroll:true});
   });
  }
  $('#pub-reset').onclick=()=>replace(JSON.parse(initial));
  form.onsubmit=e=>{
   e.preventDefault();
   const problem=validate(list,parse,bytes);
   if(problem){error.textContent=tr(problem);return}
   const entries=active(list);
   plan('public_routes',{enabled:!!entries.length,entries,catalog:list,revision:state.revision},undefined,editor);
  };
  paint();
  select($('.pub-tabs [aria-selected=true]').id.slice(4));
 }
 // Keep individual choices intact, even when a higher-priority group wins.
 // Only pre-authorized rows are eligible, including future additions to a subnet.
 function matchLANSubnet(cidr,ip){
  const m=/^(\d+\.\d+\.\d+\.\d+)\/(1[6-9]|2\d|3[0-2])$/.exec(cidr||'');
  if(!m)return false;
  const octets=m[1].split('.').map(Number),[a,b]=octets;
  if(octets.join('.')!==m[1]||octets.some(x=>x>255)||!(a===10||a===172&&b>=16&&b<32||a===192&&b===168))return false;
  const value=xs=>xs.reduce((n,x)=>n*256+Number(x),0);
  const subnet=value(octets),size=2**(32-Number(m[2]));
  if(subnet%size)return false;
  if(!ip)return true;
  const address=value(ip.split('.'));
  return address>=subnet&&address<subnet+size;
 }
 const clientMAC=row=>row.split(' ')[1].toLowerCase().replace(/-/g,':');
 const scopes={subnet:t('По подсети LAN','By LAN subnet'),selected:'Выбранные устройства',all:'Все устройства',except:'Все, кроме выбранных'};
 function groupAssignments(devices,groups=[]){
  const result=new Map();
  for(const group of groups){
   const members=new Set(group.members);
   for(const row of devices)if(!result.has(row)){
    const included=members.has(clientMAC(row));
    if(group.scope==='subnet'&&matchLANSubnet(group.members[0],row.split(' ')[0])||group.scope==='all'||group.scope==='selected'&&included||group.scope==='except'&&!included)result.set(row,group);
   }
  }
  return result;
 }
 function receive(root,state,revision,devices,peers,name,groups,matches){
  const supported=Array.isArray(groups);
  let rules=supported?groups.map(({name,scope,members,sources,lists,dns})=>({name,scope,members,sources,lists,...(dns?{dns}:{})})):[];
  const draft=new Map(Object.entries(state.public_sources||{}));
  const filters=new Map(Object.entries(state.public_lists||{})),dns=new Set(state.public_dns||[]);
  const order=map=>[...map].sort(([a],[b])=>a.localeCompare(b));
  const priorities=new Map(Object.entries(state.public_primary||{})),labels=new Map();
  const snapshot=()=>JSON.stringify([order(draft),order(filters),[...dns].sort(),rules,order(priorities)]);
  let initial=snapshot();
  root.innerHTML=`<form id="receiver-form">
   ${supported?`<div id="pub-groups" role="region" aria-labelledby="pub-groups-title">
    <div class="pub-tools"><h3 id="pub-groups-title">${tr('Группы приёма')} <span id="pub-group-count" class="pill"></span></h3>
     <button type="button" class="primary" id="pub-add-group">${tr('Добавить группу')}</button></div>
    <p class="muted small">${t('Действует первая подходящая группа. «Все» и «Все, кроме» учитывают новые устройства с разрешённым доступом.','The first matching group takes priority. All and All except include newly allowed devices.')}</p>
    <div id="pub-group-rows"></div>
   </div>`:''}
   <div ${devices.length?'':'hidden'}>
   <div class="pub-tools">${supported?`<h3>${tr('Индивидуальные настройки')}</h3>`:''}
    <button type="button" class="${supported?'':'primary'}" id="pub-assign">${tr('Выбрать устройства')}</button></div>
   <p class="muted small">${supported?t('Настройки действуют вне групп. Выберите одно или несколько устройств из текущего списка.','Settings apply outside groups. Select one or more devices from the current list.'):tr('Выбор применяется к устройствам из «Доступа устройств» на момент сохранения. Публикация и доступ к локальным сетям сохраняются.')}</p>
   <div id="pub-receivers"></div>
   </div><section id="pub-reserve" hidden></section><p role="alert" id="pub-group-error" class="error"></p>
   <div class="form-actions"><button type="submit" class="primary">${tr('Сохранить приём')}</button>
   <button type="button" class="text-link" id="receiver-reset">${tr('Отменить изменения')}</button></div></form>`;
  const form=$('#receiver-form');
  const changed=()=>form.isConnected&&initial!==snapshot();
  const editor={snapshot,changed,saved(value){initial=value;if(form.isConnected)paint()}};
  settingsEditors.set(form.id,editor);
  const sourceText=(ids,lists,useDNS)=>(ids===undefined?tr('Как в режиме доступа'):ids.length?
   ids.map(id=>name(id)+(lists?.[id]?' · '+tr('Списков')+' '+lists[id].length:'')).join(', '):tr('Не принимать'))+(useDNS?' · DNS 42588':'');
  function budget(assignments,base,groups){
   function count(rows){
    const ids=new Set();
    let keys=0;
    for(const lists of rows)for(const [id,list] of Object.entries(lists)){ids.add(id);keys+=list.length}
    return {sources:ids.size,keys};
   }
   const {sources,keys}=count(devices.map(row=>assignments.get(row)?.lists||base.get(row)||{}));
   const manual=count(base.values()),grouped=count(groups.map(g=>g.lists));
   const error=sources>8?'Можно выбрать списки не более чем у 8 источников для всех устройств вместе.':
    keys>2048?'Сократите выбор до 2048 назначений списков с учётом всех устройств.':
    grouped.sources>8||grouped.keys>2048?'Во всех группах можно выбрать до 2048 списков от 8 источников.':
    manual.sources>8||manual.keys>2048?'В индивидуальных настройках можно выбрать до 2048 списков от 8 источников.':'';
   return {sources,keys,error};
  }
  function paintGroups(assignments){
   $('#pub-add-group',form).disabled=rules.length>=16;
   $('#pub-group-count',form).textContent=rules.length+' / 16';
   const counts=new Map();
   for(const group of assignments.values())counts.set(group,(counts.get(group)||0)+1);
   const rows=rules.map((group,i)=>{
    const label=E(group.name);
    const move=(delta,title)=>`<button type="button" class="icon-button" data-move="${delta}"
     aria-label="${tr(title)} · ${label}" title="${tr(title)}" ${rules[i+delta]?'':'disabled'}>${icon('arrow')}</button>`;
    return `<tr data-group="${i}"><td><strong>${i+1}. ${label}</strong>
     <small>${tr(scopes[group.scope])}${group.scope==='subnet'?' · '+E(group.members[0]):''}</small><small>${tr('Применяется к устройствам')} · ${counts.get(group)||0} / ${devices.length}</small></td>
     <td>${E(sourceText(group.sources,group.lists,group.dns))}</td>
     <td><div class="pub-tools"><span>${move(-1,'Переместить вверх')}${move(1,'Переместить вниз')}</span>
      <button type="button" class="text-link" data-edit-group aria-label="${tr('Изменить')} · ${label}">${tr('Изменить')}</button>
      <button type="button" class="text-link" data-delete-group aria-label="${tr('Удалить')} · ${label}">${tr('Удалить')}</button></div></td></tr>`;
   }).join('');
   $('#pub-group-rows',form).innerHTML=rows?table(['Группа','Источники маршрутов','Управление'],rows):'';
   $$('[data-group]',form).forEach((row,i)=>{
    $('[data-edit-group]',row).onclick=()=>assign(null,i);
    $('[data-delete-group]',row).onclick=()=>modal('Удалить группу?',`<p class="pub-group-name">${E(rules[i].name)}</p>
     <p>${tr('Устройства перейдут в следующую подходящую группу или вернутся к индивидуальным настройкам.')}</p>`,
     ()=>{rules.splice(i,1);paint()},'Удалить');
    $$('[data-move]',row).forEach(b=>b.onclick=()=>{
     const next=i+Number(b.dataset.move);
     [rules[i],rules[next]]=[rules[next],rules[i]];
     paint();
     const moved=$('[data-group="'+next+'"]',form);
     ($('[data-move="'+b.dataset.move+'"]:enabled',moved)||$('[data-edit-group]',moved)).focus();
    });
   });
  }
  function paintReserve(){
   const sets=new Map();
   for(const filtersForRow of [...filters.values(),...rules.map(g=>g.lists)]){
    const peersFor=new Map();
    for(const [id,keys] of Object.entries(filtersForRow||{}))for(const k of keys){
     if(!peersFor.has(k))peersFor.set(k,new Set());
     peersFor.get(k).add(id);
    }
    for(const [k,ids] of peersFor)if(ids.size>1){
     if(!sets.has(k))sets.set(k,new Set());
     for(const id of ids)sets.get(k).add(id);
    }
   }
   for(const [k,id] of priorities)if(!sets.get(k)?.has(id))priorities.delete(k);
   const area=$('#pub-reserve',form);
   area.hidden=!sets.size;
   if(!sets.size){area.replaceChildren();return}
   area.innerHTML='<h3>'+t('Резервирование списков','List failover')+'</h3><p class="muted small">'+t('Выберите основной источник для одинаковых имён. Если его маршруты исчезнут, включится один из остальных выбранных источников. Настройка общая для групп и устройств, где выбран этот источник.','Choose a preferred source for matching names. If its routes disappear, one other selected source takes over. Applies to devices and groups that selected this source.')+'</p><div data-reserve-rows></div>';
   const keys=[...sets.keys()];
   const missing=keys.filter(k=>!labels.has(k));
   if(missing.length&&data.list_realm){
    const fetchNames=document.createElement('button');
    fetchNames.type='button';
    fetchNames.textContent=t('Загрузить названия списков','Load list names');
    fetchNames.onclick=async()=>{
     fetchNames.disabled=true;
     for(const id of new Set(missing.flatMap(k=>[...sets.get(k)]))){
      if(!fetchNames.isConnected)break;
      try{
       const reply=await api('/api/peer-lists',{source:id,realm:data.list_realm});
       if(!fetchNames.isConnected)return;
       for(const entry of reply.lists||[])if(sets.has(entry.key))labels.set(entry.key,entry.name);
      }catch{}
     }
     if(!fetchNames.isConnected)return;
     if(missing.some(k=>labels.has(k)))paintReserve();
     else{fetchNames.textContent=t('Списки недоступны. Повторить','Lists unavailable. Retry');fetchNames.disabled=false}
    };
    area.insertBefore(fetchNames,$('[data-reserve-rows]',area));
   }
   routePages($('[data-reserve-rows]',area),keys,(out,pageKeys)=>{
    out.replaceChildren();
    for(const k of pageKeys){
     const label=document.createElement('label'),select=document.createElement('select');
     label.textContent=(labels.get(k)||t('Список','List'))+' · '+k.slice(0,8);
     select.add(new Option(t('Все выбранные источники','All selected sources'),''));
     for(const id of [...sets.get(k)].sort())select.add(new Option(name(id),id));
     select.value=priorities.get(k)||'';
     select.onchange=()=>{
      if(select.value)priorities.set(k,select.value);else priorities.delete(k);
      $('[type=submit]',form).disabled=!changed()||!!budget(groupAssignments(devices,rules),filters,rules).error;
      $('#receiver-reset').hidden=!changed();
     };
     label.append(select);out.append(label);
    }
    decorateFields(out);
   },labels);
  }
  function paint(){
   paintReserve();
   const assignments=groupAssignments(devices,rules);
   if(supported)paintGroups(assignments);
   const rows=devices.map((row,i)=>{
    const [ip,mac]=row.split(' '),group=assignments.get(row);
    const sources=E(sourceText(draft.get(row),filters.get(row),dns.has(row)));
    const prior=matches?.[row];
    const current=prior&&prior!==group?.name?`<small>${tr('Текущая группа')} · ${E(prior)}</small>`:'';
    const choice=group?`<strong>${tr(prior===group.name?'Группа':'Группа после сохранения')} · ${E(group.name)}</strong> · ${E(sourceText(group.sources,group.lists,group.dns))}
     <small>${tr('Индивидуально')} · ${sources}</small>`:sources;
    return `<tr><td><button type="button" data-client="${i}" class="text-link">${E(ip)}</button><small>${E(mac)}</small></td>
     <td>${choice}${current}</td><td><button type="button" class="text-link" data-client="${i}" aria-label="${tr('Изменить')} · ${E(ip)}">${tr('Изменить')}</button></td></tr>`;
   }).join('');
   $('#pub-receivers',form).innerHTML=table(['Устройство в локальной сети','Источники маршрутов','Управление'],rows,'');
   $$('[data-client]',form).forEach(b=>b.onclick=()=>assign(devices[b.dataset.client]));
   const problem=budget(assignments,filters,rules).error;
   $('#pub-group-error',form).textContent=tr(problem);
   $('[type=submit]',form).disabled=!changed()||!!problem;
   $('#receiver-reset').hidden=!changed();
  }
  function assign(single,index){
   const grouped=index!==undefined,original=rules[index];
   const ids=original?.sources||draft.get(single)||[],chosen=new Map(Object.entries(original?.lists||filters.get(single)||{}));
   const selected=original||draft.has(single)?ids.length?'peers':'off':single?'follow':'';
   const available=[...new Set([...peers.keys(),...ids])].sort((a,b)=>name(a).localeCompare(name(b)));
   const members=new Set(original?.scope==='subnet'?[]:original?.members||[]);
   const clients=devices.map(row=>({row,ip:row.split(' ')[0],mac:clientMAC(row)}));
   // A MAC can temporarily disappear from the allowed LAN rows. Preserve
   // that choice when renaming the group, or let its owner remove it.
   for(const mac of members)if(!clients.some(c=>c.mac===mac))clients.push({mac,ip:tr('Нет в списке разрешённых')});
   const title=grouped?original?'Изменить группу':'Добавить группу':'Приём маршрутов';
   const f=modal(title,`
    ${grouped?`<label>${tr('Название группы')}<input name="groupName" autocomplete="off" value="${E(original?.name)}" autofocus></label>`:''}
    <label>${tr('Устройства')}<select name="scope">
     <option value="selected">${tr('Выбранные устройства')}</option>
     <option value="all">${tr(grouped?scopes.all:'Все из списка')}</option>
     <option value="except">${tr(grouped?scopes.except:'Все из списка, кроме выбранных')}</option>
     ${grouped?`<option value="subnet">${scopes.subnet}</option>`:''}
    </select></label>
    ${grouped?`<div id="pub-subnet" hidden><label>${t('Частная подсеть LAN /16–/32','Private LAN subnet /16–/32')}<input name="lanPrefix" autocomplete="off" placeholder="192.168.1.0/24" value="${E(original?.scope==='subnet'?original.members[0]:'')}"></label></div>`:''}
    ${grouped?`<p id="pub-members-hint" class="muted small"></p>`:
     `<p id="pub-static-group" class="muted small" hidden>${tr('Только устройства из текущего списка. Новые устройства автоматически не добавляются.')}</p>`}
    <div class="pub-options" id="pub-clients">${clients.map(({row,ip,mac},i)=>
     `<label><input type="checkbox" name="client" value="${i}" ${members.has(mac)||single===row?'checked':''}><span>${E(ip)}<small>${E(mac)}</small></span></label>`).join('')||tr('Нет доступных устройств')}</div>
    <label>${tr('Принимать внешние маршруты')}<select name="source">
     <option value="" disabled>${tr('Выберите режим')}</option>
     <option value="peers">${tr('От выбранных источников')}</option>
     <option value="off">${tr('Не принимать')}</option>
     ${grouped?'':`<option value="follow">${tr('Как в режиме доступа')}</option>`}
    </select></label>
    <p class="pub-source-summary" role="status" id="pub-source-summary" hidden></p>
    <div id="pub-limits" hidden>
     <p class="muted small">${tr('Без выбора списков принимаются внешние сети /24–/32. В выбранных списках доступны /14–/32.')}</p>
     <p class="muted small" role="status" id="pub-budget"></p>
    </div>
    <div class="pub-options" id="pub-sources">${available.map((id,i)=>`<div><label>
      <input type="checkbox" name="peer" value="${E(id)}" ${ids.includes(id)?'checked':''}>
      <span>${E(name(id))}<small>${E(address(peers.get(id)))}${peers.get(id)?.Online?'':' · '+tr('Не в сети')}</small></span></label>
      ${data.list_realm?`<div class="pub-named" data-named="${i}" hidden><label><input type="checkbox" name="allRoutes" checked>${tr('Все маршруты источника')}</label>
      <small data-wide>${tr('Сетей /14–/23, пропущенных без выбора списков')} · ${new Set((peers.get(id)?.PrimaryRoutes||[]).filter(widePublic)).size}</small>
      <small data-skipped hidden></small>
      <div data-choices hidden></div><button type="button" class="text-link">${tr('Обновить списки')}</button></div>`:''}</div>`).join('')||tr('Нет доступных устройств')}</div>
    <div id="pub-extra-dns" hidden>
    <label><input type="checkbox" name="listDNS" ${original?.dns||dns.has(single)?'checked':''}> ${tr('Отвечать на DNS-запросы для выбранных списков')}</label>
    <p class="muted small">${tr('Дополнительно для клиентов LAN с отдельным DNS. Настройте пересылку только выбранных доменов на локальный адрес этого роутера, порт 42588 (UDP или TCP). Обычный DNS не изменится.')}</p>
    </div>
    <p class="muted small" role="status" id="pub-count"></p>`,form=>{
    const {targets,rule,used}=selection();
    if(grouped){
     if(!rule.name||[...rule.name].length>48||/\p{Cc}/u.test(rule.name))return 'Введите название группы от 1 до 48 символов без управляющих знаков.';
     if(rules.some((g,i)=>i!==index&&g.name.toLowerCase()===rule.name.toLowerCase()))return 'Группа с таким названием уже есть.';
     if(scope.value==='subnet'&&!matchLANSubnet(rule.members[0]))return t('Укажите адрес частной сети /16–/32, например 192.168.1.0/24.','Enter a private /16–/32 network, such as 192.168.1.0/24.');
     if(scope.value!=='all'&&(!rule.members.length||rule.members.length>64))return 'Отметьте от 1 до 64 устройств.';
    }
    if(!mode.value||(!grouped&&!targets.length))return 'Выберите устройства и режим приёма.';
    if(mode.value==='peers'&&(!rule.sources.length||rule.sources.length>64))return 'Выберите от 1 до 64 источников.';
    if(used.error)return used.error;
    if(Object.values(rule.lists).some(list=>!list.length))return 'Отметьте хотя бы один список для каждого выбранного источника.';
    if(grouped)rules[index]=rule;
    else for(const row of targets){
     if(Object.keys(rule.lists).length)filters.set(row,rule.lists);else filters.delete(row);
     if(rule.dns)dns.add(row);else dns.delete(row);
     if(mode.value==='follow')draft.delete(row);
     else draft.set(row,rule.sources);
    }
    paint();return '';
   });
   sourceMenus(f,available,chosen,labels);
   const mode=f.elements.source,scope=f.elements.scope;
   if(original)scope.value=original.scope;
   if(single)scope.onchange=()=>{mode.value=''};
   mode.value=selected;
   function selection(){
    const marked=scope.value==='all'?[]:$$('[name=client]:checked',f).map(c=>clients[c.value]);
    const sources=mode.value==='peers'?$$('[name=peer]:checked',f).map(c=>c.value).sort():[];
    const lists=Object.fromEntries(sources.filter(id=>chosen.has(id)).map(id=>[id,chosen.get(id)]));
    const rule={name:f.elements.groupName?.value.trim(),scope:scope.value,members:scope.value==='subnet'?[f.elements.lanPrefix.value.trim()]:marked.map(c=>c.mac).sort(),sources,lists};
    if(Object.keys(lists).length&&f.elements.listDNS.checked)rule.dns=true;
    const groups=rules.slice(),base=new Map(filters);
    if(grouped)groups[index]=rule;
    const assigned=groupAssignments(devices,groups);
    const markedRows=grouped?null:new Set(marked.map(c=>c.row));
    const targets=grouped?devices.filter(row=>assigned.get(row)===rule):
     devices.filter(row=>scope.value==='all'||markedRows.has(row)===(scope.value==='selected'));
    if(!grouped)for(const row of targets)base.set(row,lists);
    return {targets,rule,used:budget(assigned,base,groups)};
   }
   function update(){
    if(grouped)$('#pub-members-hint',f).textContent=tr({
     subnet:t('Группа учитывает только устройства, добавленные в «Доступ устройств».','Only devices enrolled in Device access can match.'),
     selected:'Отметьте устройства для группы. Выбор сохраняется по MAC-адресу.',
     all:'Включая новые устройства с разрешённым доступом.',
     except:'Отметьте исключения. Новые устройства с разрешённым доступом войдут в группу автоматически.'
    }[scope.value]);
    else $('#pub-static-group',f).hidden=scope.value==='selected';
    $('#pub-limits',f).hidden=mode.value!=='peers'||!data.list_realm;
    const {used,targets,rule}=selection(),line=$('#pub-budget',f);
    const summary=$('#pub-source-summary',f);
    summary.hidden=mode.value!=='peers';
    const sourceInfo=rule.sources.length?t('Выбрано источников','Sources selected')+' · '+rule.sources.length+' / 64':
     t('Отметьте один или несколько источников маршрутов.','Select one or more route sources.');
    if(summary.textContent!==sourceInfo)summary.textContent=sourceInfo;
    line.textContent=tr('Источники с выбором списков во всей конфигурации')+' · '+used.sources+' / 8 · '+tr('Назначений списков')+' · '+used.keys+' / 2048';
    line.classList.toggle('warn',!!used.error);
    if(grouped)$('#pub-subnet',f).hidden=scope.value!=='subnet';
    $('#pub-clients',f).hidden=scope.value==='all'||scope.value==='subnet';
    $('#pub-sources',f).hidden=mode.value!=='peers';
    $$('[data-named]',f).forEach(el=>{el.hidden=!$('[name=peer]',el.parentElement).checked});
    $('#pub-extra-dns',f).hidden=!Object.keys(rule.lists).length;
    $('#pub-count',f).textContent=tr(grouped?'С учётом приоритета групп':'Устройств в группе')+' · '+targets.length+' / '+devices.length;
   }
   if(grouped)f.elements.lanPrefix.oninput=update;
   f.onchange=update;update();
  }
  $('#pub-assign').onclick=()=>assign(null);
  if(supported)$('#pub-add-group',form).onclick=()=>assign(null,rules.length);
  $('#receiver-reset').onclick=()=>{
   draft.clear();filters.clear();
   const [original,selections,clients,savedRules,savedPriorities]=JSON.parse(initial);
   priorities.clear();for(const [k,id] of savedPriorities)priorities.set(k,id);
   rules=savedRules;
   dns.clear();for(const row of clients)dns.add(row);
   for(const [row,ids] of original)draft.set(row,ids);
   for(const [row,selection] of selections)filters.set(row,selection);
   paint();
  };
  form.onsubmit=e=>{
   e.preventDefault();
   const params={};
   for(const k of ['mode','bridges','devices','grants','device_modes','subnets','peer_grants','ipv6_grants','limits'])if(state[k]!=null)params[k]=state[k];
   params.public_sources=Object.fromEntries(draft);
   if(filters.size||state.public_lists)params.public_lists=Object.fromEntries(filters);
   if(dns.size||state.public_dns)params.public_dns=[...dns].sort();
   if(supported)params.public_groups=rules;
   if(priorities.size||state.public_primary)params.public_primary=Object.fromEntries(priorities);
   if(changed()&&!$('[type=submit]',form).disabled)plan('lan_access',params,revision,editor);
  };
  paint();
 }
 return {view,bind,draw,receive,matches,focus,routePages,groupAssignments};
})();

// Persist only explicit selections. Switching device tabs must not transfer
// the address or grant a subnet to another device.
function lanV6Editor(state){
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const draft=new Map(Object.entries(state.ipv6_grants||{}).map(([row,[source,...routes]])=>[row,{source,routes:new Set(routes)}]));
 function mount(editor,row){
  if(!draft.has(row))draft.set(row,{source:'',routes:new Set()});
  const entry=draft.get(row),available=new Set();
  for(const p of data.tailscale?.peers||[])if(p.Online&&!p.Expired){
   for(const cidr of p.PrimaryRoutes||[])if(/^(?:[23][a-f0-9]{3}|f[cd][a-f0-9]{2}):.*\/(?!0$)\d+$/i.test(cidr))available.add(cidr);
  }
  const section=document.createElement('details');
  section.className='lan-mode-info';
  const add=(parent,tag,text)=>{
   const el=document.createElement(tag);if(text)el.textContent=text;parent.append(el);return el;
  };
  add(section,'summary','IPv6 / 4via6 · '+entry.routes.size);
  add(section,'p',t('Укажите постоянный IPv6 этого устройства и отметьте до 16 сетей. Порты и расписание действуют и здесь. К отмеченным сетям через Tailscale смогут обращаться только разрешённые адреса LAN.','Enter this device’s stable IPv6 address and select up to 16 networks. Ports and schedules apply here too. Only permitted LAN addresses may use Tailscale to reach selected networks.'));
  const label=add(section,'label',t('Адрес устройства','Device address'));
  const input=add(label,'input');
  input.type='text';input.dataset.ipv6Source='';input.maxLength=45;input.autocomplete='off';input.placeholder='fd00:1::10';input.value=entry.source;
  input.oninput=()=>{entry.source=input.value.trim();};
  if(!available.size)add(section,'p',t('Нет активных маршрутов IPv6 или 4via6.','No active IPv6 or 4via6 routes.'));
  const list=add(section,'div');
  list.className='check-list';
  for(const net of [...new Set([...entry.routes,...available])]){
   const l=add(list,'label'),cb=add(l,'input');
   l.className='lan-combine';
   cb.type='checkbox';cb.dataset.ipv6Route=net;cb.checked=entry.routes.has(net);
   cb.onchange=()=>{
    if(cb.checked)entry.routes.add(net);else entry.routes.delete(net);
    section.querySelector('summary').textContent='IPv6 / 4via6 · '+entry.routes.size;
   };
   add(l,'span',(/^fd7a:115c:a1e0:b1a:/i.test(net)?'4via6 · ':'')+net+(available.has(net)?'':t(' · недоступно',' · unavailable')));
  }
  editor.append(section);
 }
 return {mount,remove:row=>draft.delete(row),save(params){
  const grants={};
  for(const row of params.devices||[]){
   const entry=draft.get(row);
   if(entry?.routes.size&&params.device_modes?.[row]!=='deny')grants[row]=[entry.source,...[...entry.routes].sort()];
  }
  if(state.ipv6_grants||Object.keys(grants).length)params.ipv6_grants=grants;
 }};
}
