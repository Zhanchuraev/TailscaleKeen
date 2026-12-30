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
  path_service:t('Не удалось подключиться к TCP-порту через выбранные сети. Проверьте адрес, службу и доступ.','Could not connect to the TCP port via the selected networks. Check the host, service and permissions.'),
  path_target:t('Узел не ответил на ping. Выберите доступный адрес в этой подсети.','No ping reply. Choose a reachable address in this subnet.'),
  path_changed:t('Данные изменились. Обновите таблицу.','State changed. Refresh the table.'),
  path_rollback:t('Проверка не прошла. Пробное правило отменено.','Check failed. Trial rolled back.'),
  invalid_request:t('Проверьте адрес узла и выбранную сеть.','Check the test address and network.'),
  busy:t('Идёт проверка. Повторите через несколько секунд.','Check in progress. Try again in a few seconds.')
 })[code]||code;
 // Produce a data-only plan in the browser. The panel never executes it.
 function exitProfiles(){
  const url='https://github.com/Zhanchuraev/TailscaleKeen/blob/main/docs/routing-125'+t('.ru','')+'.md';
  const clients=[...new Set((data?.lan_access?.devices||[]).filter(row=>data.lan_access.device_modes?.[row]!=='deny').map(row=>row.split(' ')[0]))];
  const exits=(data?.tailscale?.peers||[]).filter(p=>p.Online&&p.ExitNodeOption&&!p.Expired&&!p.is_self&&p.ID!==data.tailscale.self?.ID&&address(p).startsWith('100.'));
  const exitField=(field,caption)=>`<label>${caption}<input name="${field}" placeholder="100.64.0.2" maxlength="15"></label>
   ${exits.length?`<label>${t('Выбрать из сети','Select from network')}<select data-profile-pick="${field}">
   <option value="">${t('Доступные Exit Node','Available Exit Nodes')}</option>
   ${exits.map(p=>`<option value="${E(address(p))}">${E(p.HostName||p.DNSName||'')} · ${E(address(p))}</option>`).join('')}</select></label>`:''}`;
  return `<details><summary>${t('Разные Exit Node для клиентов LAN','Multiple Exit Nodes for LAN clients')}</summary>
   <p>${t('Для отдельного компьютера с Linux в вашей сети. Каждый профиль получит свой шлюз и отдельную регистрацию Tailscale.','For a separate Linux computer on your LAN. Each profile gets a gateway and a separate Tailscale identity.')}</p>
   <p data-profile-host class="muted small" hidden></p>
   <form id="exit-profiles">
    <div class="actions">
     <button type="button" class="secondary" data-profile-open>${t('Открыть план JSON','Open JSON plan')}</button>
     <input type="file" accept=".json,application/json" hidden data-profile-file>
     <button type="button" class="secondary" data-profile-validate>${t('Проверить назначения','Review assignments')}</button>
    </div>
    <h2>1. ${t('Подключение Linux','Linux connection')}</h2>
    <div class="form-grid">
    <label>${t('Проводной интерфейс Linux','Wired Linux interface')}<input name="parent" required maxlength="15" placeholder="enp2s0"></label>
    <label>${t('Сеть LAN','LAN subnet')}<input name="lan" required maxlength="18" placeholder="192.168.10.0/24"></label>
    <label>${t('Роутер и DNS','Router and DNS')}<input name="router" required maxlength="15" placeholder="192.168.10.1"></label>
    <label>${t('Сервер Headscale','Headscale server')}<input name="server" type="url" maxlength="255" placeholder="${t('Для Tailscale оставьте пустым','Leave blank for Tailscale')}"></label>
    </div>
    <h2>2. ${t('Клиенты и выходы','Clients and exits')}</h2>
    <p class="muted">${t('До 16 профилей по 32 клиента. Закрепите адреса клиентов и выберите для каждого профиля свободный шлюз вне пула DHCP.','Up to 16 profiles with 32 clients each. Reserve client IPs and choose an unused gateway outside the DHCP pool for each profile.')}</p>
    <div data-profile-list></div>
    <button type="button" class="secondary" data-profile-new>${t('Добавить профиль','Add profile')}</button>
    <div data-profile-editor hidden>
     <label>${t('IPv4 клиентов через запятую','Client IPv4s, comma-separated')}<input name="members" maxlength="550" placeholder="192.168.10.20,192.168.10.25"></label>
     ${clients.length?`<label>${t('Добавить из «Доступа устройств»','Add from Device access')}<select data-profile-pick="members"><option value="">${t('Выберите клиента','Choose a client')}</option>${clients.map(ip=>`<option value="${E(ip)}">${E(ip)}</option>`).join('')}</select></label>`:''}
     <label>${t('Новый шлюз для группы','New gateway for group')}<input name="gateway" maxlength="15" placeholder="192.168.10.240"></label>
     <div class="form-grid">${exitField('primary',t('Основной Exit Node','Primary Exit Node'))}</div>
     <div class="form-grid">${exitField('backup',t('Резервный выход по желанию','Optional backup exit'))}</div>
     <div class="actions">
      <button type="button" data-profile-save>${t('Сохранить в плане','Save to plan')}</button>
      <button type="button" class="secondary" data-profile-cancel>${cancel}</button>
     </div>
    </div>
    <p role="status" data-profile-status></p>
    <div data-profile-review hidden></div>
    <label>${t('Строки плана','Plan rows')}<textarea name="profiles" required rows="3" maxlength="12288" placeholder="192.168.10.20,192.168.10.25 192.168.10.240 100.64.0.2 100.64.0.3&#10;192.168.10.21 192.168.10.241 100.64.0.3"></textarea></label>
    <p class="muted small">${t('Можно вставить строки вручную. В каждой строке через пробел укажите клиентов, шлюз, основной и резервный выход. Адреса клиентов разделяйте запятыми.','You can paste rows manually. Separate clients, gateway, primary and backup exits with spaces. Separate client addresses with commas.')}</p>
    <h2>3. ${t('Проверка и запуск','Check and start')}</h2>
    <div class="actions"><button type="submit" class="secondary">${t('Скачать план JSON','Download JSON plan')}</button>
      <a href="${url}" target="_blank" rel="noopener noreferrer">${t('Запуск и возврат настроек','Setup and rollback')}</a></div>
    <div data-profile-next></div>
   </form></details>`;
 }
 function bindProfiles(){
  const f=$('#exit-profiles');
  if(!f)return;
  const status=$('[data-profile-status]',f),entries=f.elements.profiles;
  const editor=$('[data-profile-editor]',f),next=$('[data-profile-next]',f),add=$('[data-profile-new]',f);
  const fields=['members','gateway','primary','backup'];
  const lines=()=>entries.value.trim()?entries.value.trim().split(/\r?\n/):[];
  let editing=-1;
  const loadBtn=$('[data-profile-open]',f),picker=$('[data-profile-file]',f),review=$('[data-profile-review]',f),checkBtn=$('[data-profile-validate]',f);
  const knownExits=new Set((data?.tailscale?.peers||[]).filter(p=>p.Online&&p.ExitNodeOption&&!p.Expired&&!p.is_self&&p.ID!==data.tailscale.self?.ID).map(address));
  function resetReview(){review.hidden=true;review.replaceChildren()}
  function reviewPlan(plan){
   const rows=[],missing=new Set();
   for(const p of plan.profiles){
    for(const exit of [p.exit,p.backup].filter(Boolean))if(!knownExits.has(exit))missing.add(exit);
    for(const ip of [p.client,...(p.members||[])])rows.push([ip,p.gateway,p.exit,p.backup||'—']);
   }
   const head=[t('Клиент','Client'),t('Шлюз','Gateway'),'Exit Node',t('Резерв','Backup')];
   review.innerHTML=`<p>${t('Профилей','Profiles')} · ${plan.profiles.length} &nbsp; ${t('Клиентов','Clients')} · ${rows.length}</p>
   ${missing.size?`<p class="note warn">${t('Сейчас не видны среди доступных выходов','Not listed as available exits')} · ${E([...missing].join(', '))}</p>`:''}
   <div class="table-wrap"><table class="table"><thead><tr>${head.map(x=>`<th>${x}</th>`).join('')}</tr></thead><tbody>${rows.map(row=>`<tr>${row.map(v=>`<td>${E(v)}</td>`).join('')}</tr>`).join('')}</tbody></table></div>`;
   review.hidden=false;
  }
  checkBtn.onclick=()=>{
   resetReview();next.replaceChildren();status.textContent='';
   const plan=buildPlan(entries.value.trim());if(plan)reviewPlan(plan);
  };
  loadBtn.onclick=()=>picker.click();
  picker.onchange=async()=>{
   const file=picker.files?.[0];picker.value='';if(!file)return;
   const before=JSON.stringify([...new FormData(f).entries()]);
   try{
    if(file.size>16384)throw Error();
    const raw=JSON.parse(await file.text());
    if(!f.isConnected||!editor.hidden||before!==JSON.stringify([...new FormData(f).entries()]))return;
    const valid=(o,keys)=>o&&o.constructor===Object&&Object.keys(o).every(k=>keys.includes(k));
    const token=v=>typeof v==='string'&&v.length>0&&!/\s/.test(v);
    if(!valid(raw,['interface','lan','router','server','profiles'])||![raw.interface,raw.lan,raw.router].every(token)||
       (raw.server!==undefined&&(typeof raw.server!=='string'||raw.server.length>255))||!Array.isArray(raw.profiles)||!raw.profiles.length||raw.profiles.length>16)throw Error();
    const rows=raw.profiles.map(p=>{
     if(!valid(p,['client','gateway','exit','members','backup'])||('members' in p&&(!Array.isArray(p.members)||p.members.length>31))||
        ![p.client,...(p.members||[]),p.gateway,p.exit,...('backup' in p?[p.backup]:[])].every(v=>token(v)&&!v.includes(',')))throw Error();
     return [[p.client,...(p.members||[])].join(','),p.gateway,p.exit,p.backup].join(' ').trim();
    }).join('\n');
    const plan=buildPlan(rows,{parent:raw.interface,lan:raw.lan,router:raw.router,server:raw.server||''});
    if(!plan)return;
    if((entries.value.trim()||['parent','lan','router','server'].some(k=>f.elements[k].value))&&!confirm(t('Заменить введённый план данными из файла?','Replace the current plan with the file?')))return;
    f.elements.parent.value=plan.interface;f.elements.lan.value=plan.lan;f.elements.router.value=plan.router;f.elements.server.value=plan.server;
    entries.value=rows;preview();reviewPlan(plan);
    status.textContent=t('План загружен только в браузер. Сверьте сервер и шлюзы перед запуском.','Loaded in this browser only. Verify the server and gateways before starting.');
   }catch{status.textContent=t('Нужен план exit-profiles.json до 16 КиБ без посторонних полей.','Choose an exit-profiles.json plan up to 16 KiB with no extra fields.')}
  };
  function showEditor(index){
   const open=index!==-1;
   editing=index;editor.hidden=!open;add.hidden=open;
   entries.readOnly=open;loadBtn.disabled=checkBtn.disabled=open;resetReview();
   $$('[data-profile-list] button,button[type=submit]',f).forEach(btn=>btn.disabled=open);
   status.textContent='';
   const values=lines()[index]?.trim().split(/\s+/)||[];
   fields.forEach((v,i)=>f.elements[v].value=values[i]||'');
   if(open){next.replaceChildren();f.elements.members.focus()}
  }
  function preview(){
   resetReview();
   const list=$('[data-profile-list]',f);
   const rows=lines();
   list.innerHTML=rows.slice(0,16).map((text,index)=>{
    const [members,gateway,exit,backup]=text.trim().split(/\s+/);
    return `<div class="change-row"><strong>${E(members)} → ${E(gateway||'…')} → ${E(exit||'…')}${backup?' / '+E(backup):''}</strong>
     <div class="actions"><button type="button" class="text-link" data-profile-edit="${index}">${t('Изменить','Edit')}</button>
     <button type="button" class="text-link" data-profile-drop="${index}">${t('Убрать из плана','Remove from plan')}</button></div></div>`;
   }).join('');
   $$('[data-profile-edit]',list).forEach(btn=>btn.onclick=()=>showEditor(+btn.dataset.profileEdit));
   $$('[data-profile-drop]',list).forEach(btn=>btn.onclick=()=>{
    rows.splice(+btn.dataset.profileDrop,1);entries.value=rows.join('\n');preview();
   });
   status.textContent='';next.replaceChildren();add.disabled=rows.length>=16;
  }
  f.oninput=e=>{
   if(next.contains(e.target))return;
   resetReview();
   status.textContent='';
   if(e.target===entries)preview();
   else if(!editor.contains(e.target))next.replaceChildren();
  };
  $$('[data-profile-pick]',f).forEach(select=>select.addEventListener('change',()=>{
   if(!select.value)return;
   const field=f.elements[select.dataset.profilePick];
   field.value=field.name==='members'&&field.value.trim()?field.value.trim()+','+select.value:select.value;
   select.value='';
  }));
  add.onclick=()=>showEditor(lines().length);
  $('[data-profile-cancel]',f).onclick=()=>showEditor(-1);
  $('[data-profile-save]',f).onclick=()=>{
   const candidate=fields.map(name=>f.elements[name].value.trim());
   candidate[0]=candidate[0].replace(/\s*,\s*/g,',');
   if(candidate.some((v,i)=>(i<3&&!v)||/\s/.test(v))){
    status.textContent=t('Укажите клиентов, шлюз и основной выход.','Enter clients, gateway and primary exit.');return;
   }
   const rows=lines();rows[editing]=candidate.join(' ').trim();
   if(!buildPlan(rows.join('\n')))return;
   entries.value=rows.join('\n');showEditor(-1);preview();
  };
  preview();
  function buildPlan(text,fromFile){
   const field=name=>fromFile?fromFile[name]:f.elements.namedItem(name).value.trim();
   const plan={interface:field('parent'),lan:field('lan'),router:field('router'),server:field('server'),profiles:[]};
   const ip=raw=>{
    const parts=raw?.split('.');
    if(parts?.length!==4||!parts.every(x=>/^(0|[1-9]\d{0,2})$/.test(x)&&+x<=255))return NaN;
    return parts.reduce((v,n)=>v*256+Number(n),0);
   };
   const [network,bits]=plan.lan.split('/'),base=ip(network),size=2**(32-Number(bits));
   const taken=new Set();
   function unique(address){
    const value=ip(address);
    if(!(value>base&&value<base+size-1)||taken.has(value))return false;
    taken.add(value);return true;
   }
   if(!/^[a-zA-Z][a-zA-Z0-9._-]{0,14}$/.test(plan.interface)||plan.interface==='lo'||!/^[0-9.]+\/(1[6-9]|2\d)$/.test(plan.lan)||!Number.isFinite(base)||base%size!==0||!/^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(network)||!unique(plan.router)){
    status.textContent=t('Проверьте интерфейс, частную сеть /16–/29 и адрес роутера.','Check the interface, private /16–/29 network and router address.');return;
   }
   if(plan.server){
    try{
     const u=new URL(plan.server);
     if(u.protocol!=='https:'||u.username||u.password||u.pathname!=='/'||/[?#\\\s]/.test(plan.server))throw Error();
     plan.server=u.origin;
    }catch{status.textContent=t('Укажите HTTPS-адрес сервера без пути и ключей.','Use an HTTPS origin without a path or credentials.');return}
   }
   for(const line of text.split(/\r?\n/)){
    const [group,gateway,exit,backup,...extra]=line.trim().split(/\s+/);
    const [client,...members]=group.split(',');
    const validExit=x=>ip(x)>=ip('100.64.0.0')&&ip(x)<=ip('100.127.255.255');
    if(plan.profiles.length>=16||extra.length||members.length>31||!unique(client)||!members.every(unique)||!unique(gateway)||!validExit(exit)||(backup&&(!validExit(backup)||backup===exit))){
     status.textContent=t('До 16 профилей. Проверьте адреса и повторы в строке ','Up to 16 profiles. Check addresses and duplicates on line ')+(plan.profiles.length+1);return;
    }
    plan.profiles.push({client,gateway,exit,...(members.length?{members}:{}),...(backup?{backup}:{})});
   }
   if(JSON.stringify(plan,null,2).length>16383){status.textContent=t('Разделите этот план на несколько файлов до 16 КиБ.','Split this plan into files up to 16 KiB.');return}
   return plan;
  }
  f.onsubmit=e=>{
   e.preventDefault();
   if(!editor.hidden)return;
   const plan=buildPlan(entries.value.trim());
   if(!plan)return;
   reviewPlan(plan);
   const a=document.createElement('a');
   const href=URL.createObjectURL(new Blob([JSON.stringify(plan,null,2)+'\n'],{type:'application/json'}));
   a.href=href;a.download='exit-profiles.json';a.click();setTimeout(()=>URL.revokeObjectURL(href),30000);
   next.innerHTML=`<p>${t('План сформирован. Сеть не изменена. Скопируйте JSON на Linux рядом с программой и проверьте его.','Plan generated. Network unchanged. Copy the JSON next to the Linux helper and check it.')}</p>
    <code>./exit-profiles check exit-profiles.json</code><br>
    <code>./exit-profiles preflight exit-profiles.json</code>
    <p>${t('После проверки запустите все профили одной командой. Для каждого пройдите регистрацию и дождитесь Ready перед сменой шлюза.','After preflight, start all profiles together. Enroll each one and wait for its Ready message before changing its gateway.')}</p>
    <code>sudo ./exit-profiles run-all exit-profiles.json</code>
    <p>${t('Или запустите только нужный профиль','Or start an individual profile')}</p>
    ${plan.profiles.map(p=>`<div class="change-row"><strong>${E([p.client,...(p.members||[])].join(', '))} → ${E(p.gateway)}</strong><code>sudo ./exit-profiles run exit-profiles.json ${E(p.gateway)}</code></div>`).join('')}
    <details data-dhcp-guide><summary>${t('Назначить шлюзы через dnsmasq','Assign gateways with dnsmasq')}</summary>
     <p>${t('Только для Linux со штатным DHCP-сервером dnsmasq в этой LAN. Второй сервер запускать нельзя. Сверьте постоянные MAC и свободные адреса.','Only for Linux already serving this LAN via dnsmasq DHCP. Do not start a second server. Verify stable MAC and available IP addresses.')}</p>
     ${plan.profiles.flatMap(p=>[p.client,...(p.members||[])].map(client=>`<label>${E(client)} → ${E(p.gateway)}<input data-dhcp-client="${E(client)}" autocomplete="off" maxlength="17" placeholder="02:00:00:00:00:01" dir="ltr"></label>`)).join('')}
     <button class="secondary" type="button" data-dhcp-save>${t('Скачать привязки MAC','Download MAC bindings')}</button>
     <p data-dhcp-note role="status"></p>
     <code>./exit-profiles dhcp-plan exit-profiles.json clients.txt</code>
     <p>${t('Проверьте план. После Ready для всех профилей применение перезапустит dnsmasq. Обновите аренды DHCP и проверьте шлюзы на клиентах.','Review the plan. Apply after every profile is Ready. This restarts dnsmasq. Renew DHCP leases and check client gateways.')}</p>
     <code>sudo ./exit-profiles dhcp-apply exit-profiles.json clients.txt</code>
     <p>${t('Для отмены используйте исходные файлы и обновите аренды перед остановкой шлюзов.','Undo with the original files and renew leases before stopping the gateways.')}</p>
     <code>sudo ./exit-profiles dhcp-undo exit-profiles.json clients.txt</code>
    </details>
    <p class="muted">${t('DNS и IPv6 остаются прежними. Для отмены сначала верните прежние шлюзы на клиентах, затем остановите процессы с помощью Ctrl+C.','DNS and IPv6 stay unchanged. Restore original client gateways before stopping the processes with Ctrl+C.')}</p>`;
   $('[data-dhcp-save]',next).onclick=()=>{
    const seen=new Set(),pairs=[],note=$('[data-dhcp-note]',next);
    if(JSON.stringify(buildPlan(entries.value.trim()))!==JSON.stringify(plan)){
     note.textContent=t('Сначала скачайте обновлённый план.','Download the updated plan first.');return;
    }
    for(const input of next.querySelectorAll('[data-dhcp-client]')){
     const mac=input.value.toLowerCase().replaceAll('-',':');
     if(!/^[a-f0-9][02468ace](:[a-f0-9]{2}){5}$/.test(mac)||mac==='00:00:00:00:00:00'||seen.has(mac)){
      note.textContent=t('Проверьте MAC и повторы.','Check MAC addresses and duplicates.');input.focus();return;
     }
     seen.add(mac);pairs.push(input.dataset.dhcpClient+' '+mac);
    }
    const a=document.createElement('a'),url=URL.createObjectURL(new Blob([pairs.join('\n')+'\n'],{type:'text/plain'}));
    a.href=url;a.download='clients.txt';a.click();setTimeout(()=>URL.revokeObjectURL(url),30000);
    note.textContent=t('Перенесите оба файла на Linux.','Copy both files to Linux.');
   };
   status.textContent=t('План сформирован. Сеть не изменена.','Plan generated. Network unchanged.');
  };
 }
 let current=null;
 function reset(){
  if(!current)return;
  clearInterval(current.clock);
  current.request?.abort();current=null;
  settingsEditors.delete('path-choice');
 }
 function view(){
  return `<section id="path-choices"><p class="muted">${t('Выберите приоритет для роутера или клиентов LAN. Соединения с меткой сохранят назначенную политику.','Set a preference for this router or LAN clients. Marked connections keep their existing policy.')}</p><div data-path-stage></div>${exitProfiles()}</section>`;
 }
 async function bind(){
  reset();
  const s=current={root:$('#path-choices [data-path-stage]'),offset:0};
  settingsEditors.set('path-choice',{changed:()=>!!(s.edit||s.value?.trial||s.request)});
  bindProfiles();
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
   s.measured=body.action==='check_client'?res:null;
   if(s.measured){render(s);return}
   if(['preview','preview_lan','preview_group'].includes(body.action))s.preview={...res,...body};
   else{
    s.edit=s.preview=null;
    s.value=body.action==='view'?res:await post({action:'view'});
    if(!valid(s))return;
    const info=$('[data-profile-host]');
    if(info&&s.value.exit_host){
     info.hidden=false;
     info.textContent=!s.value.exit_host.netns?t('На роутере не обнаружена поддержка сетевых пространств имён. Для одновременных выходов нужен отдельный Linux.','No network namespace support detected on the router. Concurrent exits require a separate Linux host.'):
      !s.value.exit_host.tun?t('Не найдено устройство TUN. Для нескольких выходов нужен отдельный Linux.','No TUN device detected. Use a separate Linux host for multiple exits.'):
      t('Обнаружены TUN и сетевые пространства имён. Помощник запускается на отдельном Linux, на роутере остаётся один активный выход.','TUN and network namespaces detected. The helper runs on a separate Linux host. The router keeps one active exit.');
    }
    if(s.value.trial)s.deadline=performance.now()+s.value.trial.seconds*1000;
   }
   render(s);
  }catch(err){
   if(!valid(s))return;
   if(['preview','preview_lan','preview_group'].includes(body.action)&&s.edit){render(s);$('[data-path-error]',s.root).textContent=reason(err.message)}
   else{
    clearInterval(s.clock);
    s.root.innerHTML=`<p role="alert">${E(reason(err.message))}</p><button class="secondary" data-path-retry>${refresh}</button>`;
    $('[data-path-retry]',s.root).onclick=()=>void send(s);
   }
  }finally{clearTimeout(timer);s.request=null;s.root.removeAttribute('aria-busy')}
 }
 const measure=(value,ok)=>value>0?E(value)+t(' мс',' ms'):ok?t('доступен','up'):t('нет ответа','no reply');
 const probeName=m=>m?.tcp?'TCP '+E(m.tcp):'ICMP';
 function editor(s){
  const row=s.edit,v=s.value,p=s.preview,x=v.trial;
  if(x)return `<div class="rec-pane"><h2>${t('Проверка маршрута','Route trial')} · ${E(x.prefix)} · ${label(x.mode)}</h2>
   ${x.clients?`<p>LAN · ${E(x.clients)} · ${t('Проверьте приложение на выбранных устройствах перед подтверждением.','Check the application on the selected devices before confirming.')}</p>`:''}
   <p>${t('Узел проверки','Test host')} · ${E(x.target)} · ${probeName(x.monitor)}. ${t('До отмены','Rollback in')} <strong data-path-time>${E(x.seconds)}</strong> ${t('с','s')}</p>
   <div class="actions">${x.mine?`<button data-path-confirm>${t('Оставить маршрут','Keep route')}</button>`:''}<button data-path-cancel class="secondary">${cancel}</button></div></div>`;
  if(!row)return '';
  const back=`<button class="secondary" type="button" data-path-back>${cancel}</button>`;
  if(p)return `<div class="rec-pane"><h2>${E(p.prefix)} · ${label(p.mode)}</h2>
    ${p.group?`<p>${p.mode==='auto'?t('Отключить наследование','Stop inheritance'):t('Наследование для текущих и будущих участников','Inherit for current and future members')} · <strong>${E(p.group)}</strong></p>`:''}
   ${p.routes?p.routes.map(r=>`<p>${E(r.ip)} (${E(r.bridge)}) → <strong>${E(r.after||auto)}</strong> → ${E(p.target)}<br><span class="small muted">${t('Сейчас','Currently')} · ${E(r.before)}${p.failover?' · '+t('Резерв','Standby')+' · '+E(p.backup):''}</span></p>`).join(''):`<p>${E(p.target)} · ${E(p.before)} → ${E(p.after||auto)}</p>`}
    ${p.primary_ms?`<p><strong>${probeName(p.monitor)}</strong> · ${label(p.mode)} ${measure(p.primary_ms)}${p.backup_ms?' · '+label(p.mode==='ts'?'zt':'ts')+' '+measure(p.backup_ms):''}</p>`:''}
    ${p.monitor?.quality?`<p>${t('Для смены пути нужны три выигрыша подряд как минимум на','Three consecutive wins required by at least')} ${E(p.monitor.gap_ms||15)} ${t('мс и','ms and')} ${E(p.monitor.gain_percent||20)}%.</p>`:''}
    ${p.routes?`<p class="muted">${t('Проверка идёт с роутера. Для ZeroTier нужны работающий доступ из LAN и обратный маршрут или NAT.','Checks run on the router. ZeroTier needs working LAN forwarding and a return route or NAT.')}</p>`:''}
    <p>${t('Если узел перестанет отвечать или вы не подтвердите выбор за 45 секунд, панель вернёт прежний приоритет.','The panel restores the previous preference if the host stops replying or you do not confirm within 45 seconds.')}</p>
    <div class="actions"><button data-path-try>${t('Проверить на роутере','Try on router')}</button>${back}</div></div>`;
  const opts=['ts','zt','auto'].filter(m=>s.lan?m!=='auto'||s.clients.some(c=>s.saved[c.key])||(s.value.groups||[]).some(g=>g.prefix===row.ts):m!==(row.mode||'auto'));
  return `<form id="path-edit" class="rec-pane"><h2>${E(row.ts)}</h2>
   ${s.lan?clientPicker(s):''}
   <label>${t('Приоритет','Preference')}<select name="mode">${opts.map(m=>`<option value="${m}" ${m===s.mode?'selected':''}>${label(m)}</option>`).join('')}</select></label>
   ${s.lan?`<label class="check-row"><input type="checkbox" name="failover" ${s.failover?'checked':''}>${t('Переключаться на вторую сеть при сбое','Switch to the other network on failure')}</label>
   <div data-path-quality ${s.failover?'':'hidden'}>
    <label class="check-row"><input type="checkbox" name="quality" ${s.quality?'checked':''}>${t('Выбирать сеть с меньшей задержкой','Prefer the faster network')}</label>
    <div data-path-thresholds class="form-grid" hidden>
     <label>${t('Минимальная разница, мс','Minimum difference, ms')}<input name="gap" type="number" min="15" max="1000" required inputmode="numeric" value="${E(s.gap||15)}"></label>
     <label>${t('Минимальный выигрыш, %','Minimum improvement, %')}<input name="gain" type="number" min="20" max="90" required inputmode="numeric" value="${E(s.gain||20)}"></label>
    </div>
    <p class="muted small" data-path-margin hidden>${t('Оба порога должны выполняться три проверки подряд с интервалом 30 с. После смены пути действует пауза 2 минуты. Два сбоя подряд отменяют паузу.','Both thresholds must be met three times in a row at 30-second intervals. Two consecutive failures override the two-minute hold after switching.')}</p>
   </div>`:''}
   <label>${row.ts.includes(':')?t('IPv6 узла проверки','Test host IPv6'):t('IPv4 узла проверки','Test host IPv4')}<input name="target" required maxlength="39" autocomplete="off" value="${E(s.ip)}"></label>
   ${s.lan?`<div data-path-port><label>${t('Порт службы TCP','TCP service port')}<input name="tcp" type="number" min="1" max="65535" step="1" inputmode="numeric" placeholder="${t('Без порта — ping','Leave empty for ping')}" value="${E(s.tcp||'')}"></label>
   <p class="muted">${t('Укажите адрес внутри этой подсети. Для проверки службы укажите порт, например 443. Роутер проверит TCP-соединение без передачи данных. Доступ с самого клиента проверьте отдельно.','Choose an address in this subnet. Enter a port such as 443 to test a TCP connection without sending data. Verify access from the actual client separately.')}</p></div>`:
   `<p class="muted">${t('Укажите узел из этой подсети, который отвечает на ping по обоим путям.','Enter an address in this subnet that answers ping over both networks.')}</p>`}
   <p role="alert" data-path-error></p>
   <div class="actions"><button type="submit">${t('Предпросмотр','Preview')}</button>${back}</div></form>`;
 }
 function clientPicker(s){
  const groups=[...new Set(s.clients.map(c=>c.group).filter(Boolean))];
  return `<h3>${t('Клиенты LAN','LAN clients')}</h3>
   ${s.edit.ts.includes(':')?`<p class="muted">${t('Для каждого участника нужен постоянный IPv6 и доступ к этой подсети. Панель сверяет MAC и сегмент. Правила IPv4 сохраняются.','Each member needs a stable IPv6 address and access to this subnet. The panel checks the MAC and LAN segment. IPv4 preferences stay unchanged.')}</p>`:''}
   <div class="actions"><button type="button" class="text-link" data-path-group="">${t('Выбрать всех','Select all')}</button>
   ${groups.map(g=>`<button type="button" class="text-link" data-path-group="${E(g)}">${E(g)}</button>`).join('')}</div>
   ${s.clients.map(c=>`<label class="check-row"><input type="checkbox" name="client" value="${E(c.key)}" ${s.selected.includes(c.key)?'checked':''}><span>${E(c.ip)} · ${E(c.bridge)} · ${label(s.saved[c.key]?.mode)}<br><span class="small muted">${E(c.mac)} ${E(c.group||'')}</span></span></label>`).join('')}
   ${groups.length?`<label>${t('Применять правило','Apply preference')}<select name="inherit"><option value="">${t('Только отмеченным клиентам','Selected clients only')}</option>${groups.map(g=>`<option value="${E(g)}" ${g===s.group?'selected':''}>${t('Группа','Group')} · ${E(g)}</option>`).join('')}</select></label>
   <p class="muted">${t('Группа включает и будущих участников с доступом к подсети. Индивидуальные правила важнее. Привязка по имени группы.','Includes future members with subnet access. Individual preferences take priority. Groups match by name.')}</p>`:''}`;
 }
 function clientRules(v,measured){
  const report=r=>{
   const m=measured;
   if(!m||m.key!==r.key)return '';
   const state=m.device===m.expected?measure(m.ms):t('Ожидался ','Expected ')+E(m.expected)+t('. Проверка службы пропущена.','. Service check skipped.');
   return `<div class="small" role="status">${t('Путь по таблице','Kernel path')} · ${E(m.ip)} → ${E(m.bridge)} → ${E(m.device)} → ${E(m.target)}
    <br>${probeName(m.monitor)} · ${state} · ${E(new Date(m.checked*1000).toLocaleTimeString(panelLocale))}
    ${m.alternate?`<br>${t('Другой путь с роутера','Other path from router')} · ${label(m.alternate.mode)} (${E(m.alternate.device)}) · ${measure(m.alternate.ms)}`:''}</div>`;
  };
  const rules=v.client_rules||[];
  const timing=(r,primary)=>{
   if(!r.failover&&!primary)return '—';
   const mode=primary?r.mode:r.mode==='ts'?'zt':'ts';
   const dev=primary?r.primary_device:r.backup_device;
   const value=primary?r.primary_ms:r.backup_ms;
   const ok=primary?r.primary_up:r.backup_up;
   const sample=r.failover&&r.checked?' · '+measure(value,ok):'';
   return `${label(mode)}${sample}<div class="small muted">${E(dev||'')}${r.advantage===mode&&r.samples?' · '+E(r.samples)+'/3':''}</div>`;
  };
  return `<h2>${t('Клиенты LAN','LAN clients')} · ${rules.length}</h2>
   ${rules.length?`<div class="table-wrap"><table class="table"><thead><tr><th>${t('Клиент','Client')}</th><th>${t('Текущий путь','Current path')}</th><th>${t('Основной путь','Primary path')}</th><th>${t('Резерв','Standby')}</th></tr></thead><tbody>
   ${rules.map(r=>`<tr><td>${E(r.ip)} · ${E(r.bridge)}<div class="small muted">${E(r.mac)} ${r.inherited?t('· Группа','· Group'):''}</div></td>
   <td>${r.active?label(r.active):t('Приостановлен','Suspended')} → ${E(r.prefix)}
    <div class="small muted">${E(r.target)} · ${probeName(r.monitor)}${r.monitor?.quality?' · '+t('По задержке','Latency'):''}</div>
    ${r.failover&&r.checked?`<div class="small muted">${E(new Date(r.checked*1000).toLocaleString(panelLocale))}</div>`:''}
   ${r.active&&!v.blocked?`<button type="button" class="text-link" data-path-check="${E(r.key)}">${t('Проверить путь','Check path')}</button>${report(r)}`:''}
   </td><td>${timing(r,true)}</td><td>${timing(r,false)}</td></tr>`).join('')}
   </tbody></table></div>`:''}
   <p class="muted">${t('Для выбора клиентов разрешите им эту подсеть в разделе','Grant clients access to this subnet under')} <a href="#lan-access">${t('Доступ устройств','Device access')}</a>.</p>`;
 }
 function render(s){
  clearInterval(s.clock);
  const {root,value:v}=s,rows=v.rows||[],x=v.trial,busy=x||s.edit;
  if(s.offset>=rows.length)s.offset=0;
  const size=20;
  const items=rows.slice(s.offset,s.offset+size).map((r,i)=>{
   const status=r.reason?reason(r.reason):label(r.mode)+(r.mode&&!r.applied?' · '+t('Приостановлен','Suspended'):'');
   return `<tr><td>${E(r.ts)}</td><td>${E(r.zt)}<div class="small muted">${E(r.device)}</div></td><td>${E(status)}${r.scope?`<div class="small muted">${t('Только','Only')} ${E(r.scope)}</div>`:''}</td>
    <td>${busy||r.reason||v.blocked?'':`<button class="text-link" data-path-edit="${i+s.offset}" aria-label="${t('Изменить','Edit')} ${E(r.scope||r.ts)}">${t('Роутер','Router')}</button> ${v.clients?.[r.scope||r.ts]?.length?`<button class="text-link" data-path-lan="${i+s.offset}">${t('Клиенты LAN','LAN clients')}</button>`:''}`}</td></tr>`;
  }).join('');
  root.innerHTML=`<div class="section-heading"><h2>${t('Пересечения маршрутов','Route overlaps')} · ${rows.length}</h2>${s.edit?'':`<button class="secondary" data-path-refresh>${refresh}</button>`}</div>
   ${v.blocked?`<p class="fleet-warning" role="status">${E(reason(v.blocked))}</p>`:''}
   ${editor(s)}
   ${items?`<div class="table-wrap"><table class="table"><thead><tr><th>Tailscale</th><th>ZeroTier</th><th>${t('Приоритет роутера','Router preference')}</th><th></th></tr></thead><tbody>${items}</tbody></table></div>`:`<p class="empty">${t('Пересечений не найдено','No overlapping routes found')}</p>`}
   ${!busy&&rows.length>size?`<div class="actions"><button class="secondary" data-path-prev ${!s.offset?'disabled':''}>${t('Назад','Previous')}</button> ${s.offset+1}–${Math.min(rows.length,s.offset+size)} <button class="secondary" data-path-next ${s.offset+size>=rows.length?'disabled':''}>${t('Далее','Next')}</button></div>`:''}
   <p class="muted">${t('Частные IPv4-сети /16–/32 для роутера и разрешённых клиентов. Для IPv6 ULA fd00::/8 с префиксом /48–/128 укажите постоянный IPv6 клиента в разделе «Доступ устройств». При пересечении выбор действует только в меньшей сети. Сохранено','Private IPv4 /16–/32 for router and authorized clients. For IPv6 ULA fd00::/8 with /48–/128, register a stable client IPv6 under Device access. Only the narrower subnet is affected. Saved')} ${E(v.saved)} / ${E(v.limit)}. ${v.ipv6?'':t('IPv6 не проверен.','IPv6 was not checked.')}</p>
   ${!busy?(v.groups||[]).map(g=>`<div class="actions"><strong>${E(g.group)}</strong> · ${E(g.prefix)} · ${label(g.mode)} · ${E(g.members)} ${g.held?t('Правило ещё используется. Проверьте активный путь клиента.','Rule still in use. Check the active client path.'):g.inactive?`<button class="text-link" data-path-drop="${E(g.key)}">${t('Удалить неактивное правило','Remove inactive rule')}</button>`:`<button class="text-link" data-path-modify="${E(g.key)}">${t('Изменить правило группы','Edit group rule')}</button>`}</div>`).join(''):''}
   ${!busy?clientRules(v,s.measured):''}
   ${Object.entries(v.inactive||{}).map(([key,m])=>`<div class="actions">${E(key)} · ${label(m)} · ${t('Путь недоступен','Path unavailable')} ${busy?'':`<button class="text-link" data-path-forget="${E(key)}">${t('Удалить приоритет','Forget preference')}</button>`}</div>`).join('')}`;
  decorateFields(root);
  const click=(key,fn)=>$$('[data-path-'+key+']',root).forEach(b=>b.onclick=()=>fn(b));
  click('refresh',()=>send(s));
  click('check',b=>send(s,{action:'check_client',key:b.dataset.pathCheck,revision:v.revision}));
  click('prev',()=>{s.offset-=size;render(s)});
  click('next',()=>{s.offset+=size;render(s)});
  click('forget',b=>{
   const prefix=b.dataset.pathForget;
   if(window.confirm(t('Удалить сохранённый приоритет для ','Forget saved preference for ')+prefix+'?'))void send(s,{action:'forget',prefix,revision:v.revision});
  });
  click('edit',b=>{
   const row=rows[Number(b.dataset.pathEdit)];
   s.lan=false;s.edit=row.scope?{...row,ts:row.scope}:row;s.ip='';s.mode='';render(s);
   $('#path-edit input',root).focus();
  });
  click('lan',b=>{
   const row=rows[Number(b.dataset.pathLan)];
   s.edit=row.scope?{...row,ts:row.scope}:row;s.lan=true;s.group='';
   s.clients=v.clients[s.edit.ts];s.saved=Object.fromEntries((v.client_rules||[]).map(r=>[r.key,r]));
   s.selected=s.clients.length===1?[s.clients[0].key]:[];
   const current=s.saved[s.selected[0]];
   s.ip=current?.target||'';s.mode=current?.mode||'ts';s.failover=current?.failover||false;s.quality=!!current?.monitor?.quality;s.tcp=current?.monitor?.tcp;
   s.gap=current?.monitor?.gap_ms;s.gain=current?.monitor?.gain_percent;
   render(s);$('#path-edit input',root).focus();
  });
  click('drop',b=>{
   const key=b.dataset.pathDrop;
   if(window.confirm(t('Удалить привязку группы?','Remove group preference?')))void send(s,{action:'forget_group',key,revision:v.revision});
  });
  click('modify',b=>{
   const g=v.groups.find(g=>g.key===b.dataset.pathModify);
   const row=rows.find(row=>!row.reason&&(row.scope===g.prefix||row.ts===g.prefix&&row.zt===g.prefix));
   if(!row||!v.clients?.[g.prefix]?.length)return;
   s.edit=row.scope?{...row,ts:row.scope}:row;
   s.group=g.group;s.selected=[];s.lan=true;s.clients=v.clients[g.prefix];s.saved=Object.fromEntries((v.client_rules||[]).map(r=>[r.key,r]));
   s.gap=g.monitor?.gap_ms;s.gain=g.monitor?.gain_percent;
   s.ip=g.target;s.mode=g.mode;s.failover=g.failover;s.quality=!!g.monitor?.quality;s.tcp=g.monitor?.tcp;render(s);$('#path-edit',root).scrollIntoView();
  });
  click('group',b=>{
   const name=b.dataset.pathGroup;
   const inherit=$('[name=inherit]',root);if(inherit){inherit.value='';inherit.dispatchEvent(new Event('change',{bubbles:true}))}
   $$('input[name=client]',root).forEach((el,i)=>el.checked=!name||s.clients[i].group===name);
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
  if(f&&s.lan){
   const sync=()=>{
    const auto=f.elements.mode.value==='auto';
    f.elements.failover.disabled=auto;
    if(auto)f.elements.failover.checked=false;
    const fallback=f.elements.failover.checked;
    f.elements.quality.disabled=!fallback;
    if(!fallback)f.elements.quality.checked=false;
    const disabled=!f.elements.quality.checked;
    f.elements.gap.disabled=f.elements.gain.disabled=disabled;
    $('[data-path-thresholds]',f).hidden=$('[data-path-margin]',f).hidden=disabled;
    $('[data-path-quality]',f).hidden=!fallback;
    f.elements.tcp.disabled=auto;
    $('[data-path-port]',f).hidden=auto;
   };
   const inherit=f.elements.inherit;
   if(inherit){
    const select=()=>{
     s.group=inherit.value;
     $$('input[name=client]',root).forEach((el,i)=>{
      el.disabled=!!s.group;
      if(s.group)el.checked=s.clients[i].group===s.group&&(!s.saved[el.value]||s.saved[el.value].inherited);
     });
    };
    inherit.addEventListener('change',select);select();
   }
   f.elements.failover.addEventListener('change',sync);
   f.elements.quality.addEventListener('change',sync);
   f.elements.mode.addEventListener('change',sync);sync();
  }
  if(f)f.onsubmit=e=>{
   e.preventDefault();s.ip=f.elements.target.value.trim();s.mode=f.elements.mode.value;
   const body={action:'preview',prefix:s.edit.ts,mode:s.mode,target:s.ip,revision:v.revision};
   if(s.lan){
    s.selected=$$('input[name=client]:checked',root).map(el=>el.value);s.failover=f.elements.failover.checked;
    s.quality=s.failover&&f.elements.quality.checked;
    s.tcp=s.mode==='auto'?0:Number(f.elements.tcp.value);
    if(s.quality||s.tcp)body.monitor={quality:s.quality,...(s.tcp?{tcp:s.tcp}:{})};
    s.gap=Number(f.elements.gap.value);s.gain=Number(f.elements.gain.value);
    if(s.quality&&s.gap!==15)body.monitor.gap_ms=s.gap;
    if(s.quality&&s.gain!==20)body.monitor.gain_percent=s.gain;
    if(s.group){
     if(!s.selected.length||s.mode==='auto'&&!(v.groups||[]).some(g=>g.prefix===body.prefix&&g.group===s.group)){
      $('[data-path-error]',root).textContent=t('Нет подходящих участников или группового правила для сброса.','No eligible members or group rule to reset.');return;
     }
     Object.assign(body,{action:'preview_group',group:s.group,failover:s.failover});
    }else if(!s.selected.length||s.mode==='auto'&&s.selected.some(k=>!s.saved[k]||s.saved[k].inherited)){
     $('[data-path-error]',root).textContent=t('Выберите клиентов. Для сброса отметьте только клиентов с сохранённым приоритетом.','Select clients. To reset, select only clients with saved preferences.');return;
    }
    if(!s.group)Object.assign(body,{action:'preview_lan',clients:s.selected,failover:s.failover});
   }
   void send(s,body);
  };
 }
 return {view,bind,reset};
})();
