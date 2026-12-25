'use strict';

enMessages['Публичные ссылки']='Public links';

const publicLinks=(()=>{

 const t=serveText, endpoint='/api/public-links';
 const errorText={
  link_invalid:t('Проверьте домен, порт, пароль и срок действия.','Check the domain, port, password and expiry.'),
  link_changed:t('Список изменился. Обновите его перед повтором.','Links changed. Refresh before trying again.'),
  link_busy:t('Домен или порт уже занят. Выберите сохранённый адрес или укажите другой.','Domain or port in use. Select a saved address or try another one.'),
  link_source:t('Адрес роутера или VPS недоступен. Проверьте подключения.','The router address or VPS is unavailable. Check your connections.'),
  link_store:t('Настройки ссылок недоступны. Проверьте накопитель.','Link settings unavailable. Check the drive.'),
  link_full:t('Достигнут предел в 64 ссылки или 8 доменов. Отзовите ненужные ссылки.','Limit of 64 links or 8 domains reached. Revoke unused links.')
 };
 const message=e=>Object.hasOwn(errorText,e.message)?errorText[e.message]:e.message;
 const button=(key,title,style='')=>`<button type="button" class="${style}" data-pl="${key}">${title}</button>`;
 const control=(root,key)=>$(`[data-pl="${key}"]`,root);
 const date=unix=>unix?new Date(unix*1000).toLocaleString(panelLanguages[panelLanguage],{dateStyle:'short',timeStyle:'short'}):t('Бессрочно','No expiry');
 const modeName=mode=>mode==='vps'?'VPS':'KeenDNS / CrazeDNS';
 const backend=(s,r)=>`${r.bind||s.ip}:${r.port}`;
 const access=enabled=>enabled?t('По ссылке и паролю','Link and password'):t('Всем по ссылке','Anyone with the link');
 let dispose;
 function reset(){
  dispose?.();
  dispose=null;
  settingsEditors.delete('files');
 }
 const render=()=>`<section class="surface" id="public-links" aria-labelledby="public-title">
  <h2 id="public-title">${t('Публичные ссылки','Public links')}</h2><p role="status">${t('Загружаю ссылки…','Loading links…')}</p></section>`;
 function help(){
  return `<details class="pl-help"><summary>${t('Как подключить домен','Connect a domain')}</summary>
   <p><strong>KeenDNS / CrazeDNS.</strong> ${t('В настройках доменного имени роутера добавьте веб-приложение. Выберите «Этот интернет-центр», отдельный поддомен, свободный доступ и внутренний порт ссылки. Если HTTPS работает на порту 8443, добавьте :8443 к имени поддомена.','Add a web application in your router’s Domain name settings. Select this router, a dedicated subdomain, unrestricted access and the internal link port. For HTTPS on port 8443, append :8443 to the subdomain.')}</p>
   <p><strong>VPS.</strong> ${t('Направьте домен на VPS в вашей сети Tailscale. Настройте там HTTPS-прокси на указанный HTTP-адрес. Сохраните путь /d/…, Host и Authorization.','Point the domain to your VPS on Tailscale. Configure an HTTPS proxy there to the indicated HTTP address. Preserve the /d/… path, Host and Authorization.')}
   <a href="https://github.com/Zhanchuraev/TailscaleKeen/blob/main/docs/public-links${t('.ru','')}.md" target="_blank" rel="noopener noreferrer">${t('Пример настройки nginx','nginx configuration example')}</a></p>
   <p>${t('Для каждого домена нужен отдельный порт. Через один домен можно раздать несколько файлов. Не открывайте порт управления панелью. Проверьте скачивание из внешней сети.','Use a separate port for each domain. One domain can serve multiple files. Keep the management port private. Test the download from an external network.')}</p></details>`;
 }
 function row(s,r,i){
  const expired=r.expires&&r.expires<=Date.now()/1000;
  const state=expired?t('Срок истёк','Expired'):!r.available?t('Файл недоступен','File unavailable'):r.active?t('Служба запущена','Service running'):t('Служба остановлена','Service stopped');
  return `<div class="pl-row" data-row="${i}">
   <div><strong><bdi>${E(r.name)}</bdi></strong>${r.path===r.name?'':`<div class="muted small"><bdi>${E(r.path)}</bdi></div>`}
    <div>${E(r.domain)} · ${modeName(r.mode)}</div>
    <div class="small muted">${E(backend(s,r))}${r.mode==='vps'?` ← ${E(r.peer)}`:''}</div></div>
   <div><span class="status-badge ${!expired&&r.available&&r.active?'good':'warn'}">${state}</span>
    <div>${access(r.protected)}${r.protected?t(' (логин file)',' (username file)'):''} · ${date(r.expires)}</div>
    <div class="muted small">${t('Полных скачиваний','Full downloads')} · ${E(r.downloads)}</div></div>
   <div class="actions">
    ${expired?'':button('copy',t('Скопировать ссылку','Copy link'))}
    ${expired?'':button('replace',t('Заменить файл','Replace file'),'text-link')}
    ${button('revoke',t('Отозвать','Revoke'),'text-link')}</div>
   <div class="pl-url" hidden></div></div>`;
 }
 function confirm(root,title,details,apply){
  const box=document.createElement('dialog');
  box.setAttribute('aria-labelledby','pl-review-title');
  box.innerHTML=`<div class="dialog-head"><h2 id="pl-review-title">${title}</h2></div>
   ${details}<div class="dialog-actions">${button('apply',title,'primary')}<button type="button" data-pl="back" autofocus>${t('Отмена','Cancel')}</button></div>`;
  root.append(box);
  box.onclose=()=>box.remove();
  control(box,'back').onclick=()=>box.close();
  control(box,'apply').onclick=()=>{
   if(!box.open||!root.isConnected)return;
   box.close();void apply();
  };
  box.showModal();
 }

 async function bind(parent){
  reset();
  const root=$('#public-links',parent);
  if(!root)return;
  const reload=()=>{parent.innerHTML=render();void bind(parent)};
  let s,working=false;
  function list(){
   reset();
   root.innerHTML=`<div class="section-heading"><h2 id="public-title">${t('Публичные ссылки','Public links')} <span class="pill">${s.links.length}</span></h2>
    <div class="actions">${button('new',t('Опубликовать файл','Publish file'),'primary')}${button('reload',t('Обновить','Refresh'))}</div></div>
    <p>${t('Получатель скачивает выбранный файл с USB без VPN. Внешний доступ зависит от настройки HTTPS на роутере или VPS.','Recipients can download the selected USB file without a VPN. External access depends on HTTPS setup on the router or VPS.')}</p>
    ${help()}<p class="note warn" role="alert" hidden data-pl="error"></p>
    ${s.links.length?s.links.map((r,i)=>row(s,r,i)).join(''):`<p class="empty">${t('Нет опубликованных файлов','No published files')}</p>`}`;
   const close=()=>{list();control(root,'new').focus()};
   control(root,'reload').onclick=reload;
   control(root,'new').onclick=()=>edit(root,s,null,close,submit);
   for(const node of $$('[data-row]',root)){
    const r=s.links[Number(node.dataset.row)];
    const copy=control(node,'copy');
    if(copy)copy.onclick=async()=>{
     const out=$('.pl-url',node);
     out.hidden=false;out.textContent=r.url;
     try{
      if(window.isSecureContext&&navigator.clipboard?.writeText)await navigator.clipboard.writeText(r.url);
      else copySelection(r.url,out);
      if(node.isConnected){out.hidden=true;out.textContent='';toast(uiText('Адрес скопирован'))}
     }catch{if(node.isConnected)toast(uiText('Не удалось скопировать. Выделите адрес и нажмите Ctrl+C.'),true)}
    };
    const replace=control(node,'replace');
    if(replace)replace.onclick=()=>edit(root,s,r,close,submit);
    control(node,'revoke').onclick=()=>confirm(root,t('Отозвать ссылку','Revoke link'),
     `<p><bdi>${E(r.name)}</bdi> · ${E(r.domain)}</p><p>${t('Новые скачивания по этой ссылке станут недоступны. Файл останется на USB.','New downloads using this link will stop. The file stays on USB.')}</p>`,
     ()=>submit({action:'revoke',id:r.id}));
   }
  }
  async function submit(data){
   if(working||!root.isConnected)return;
   working=true;root.inert=true;root.setAttribute('aria-busy','true');
   const err=control(root,'error');
   err.hidden=true;
   try{
    const next=await api(endpoint,{...data,revision:s.revision,confirm:true});
    if(!root.isConnected)return;
    s={...next,keendns:next.keendns||s.keendns};list();
    toast(data.action==='revoke'?t('Ссылка отозвана','Link revoked'):data.action==='replace'?t('Файл заменён. Ссылка сохранена.','File replaced. Link unchanged.'):t('Ссылка создана. Проверьте её извне.','Link created. Test it externally.'));
   }catch(e){
    if(!root.isConnected)return;
    err.hidden=false;err.textContent=message(e);
    err.scrollIntoView({block:'nearest'});
   }finally{root.inert=false;root.removeAttribute('aria-busy');control(root,'new')?.focus();working=false}
  }
  try{
   s=await api(endpoint);
   if(root.isConnected)list();
  }catch(e){
   if(!root.isConnected)return;
   root.innerHTML=`<h2 id="public-title">${t('Публичные ссылки','Public links')}</h2><p class="note warn" role="alert">${E(message(e))}</p>${button('reload',t('Повторить','Try again'))}`;
   control(root,'reload').onclick=reload;
  }
 }

 function edit(root,s,current,close,submit){
  const draft={kind:'file',volume:'',path:''};
  const hosts=[...new Map(s.links.map(r=>[r.domain,r])).values()];
  root.innerHTML=`<h2 id="public-title" tabindex="-1">${current?t('Заменить файл','Replace file'):t('Новая публичная ссылка','New public link')}</h2>
   <form autocomplete="off">
   ${current?`<p><bdi>${E(current.name)}</bdi> · ${E(current.domain)} · ${access(current.protected)}</p>
    <p>${t('Выберите новый файл или повторно выберите обновлённый файл. Ссылка, пароль и срок действия сохранятся.','Select a new file or reselect the updated file. The link, password and expiry will stay the same.')}</p>`:`
   <div class="serve-fields" ${hosts.length?'':'hidden'}>
   <label>${t('Адрес публикации','Publication address')}<select name="host">
    ${hosts.map((r,i)=>`<option value="${i}">${E(r.domain)} · ${modeName(r.mode)}</option>`).join('')}
    <option value="">${t('Новый адрес','New address')}</option></select></label></div>
   <fieldset data-pl="fields">
    <div class="serve-fields">
     <label>${t('Способ публикации','Publish via')}<select name="mode">
       <option value="keendns">KeenDNS / CrazeDNS</option><option value="vps">VPS</option>
     </select></label>
     <label data-pl="bind">${t('Адрес на роутере','Router address')}<select name="bind">
      ${[...new Set(['127.0.0.1',...s.lan])].map(ip=>`<option>${E(ip)}</option>`).join('')}</select></label>
     <label data-pl="peer">${t('Узел VPS','VPS node')}<select name="peer">
      <option value="">${t('Выберите VPS','Choose a VPS')}</option>
      ${s.peers.map(p=>`<option value="${E(p.ip)}">${E(p.name)} · ${E(p.ip)}</option>`).join('')}</select></label>
    </div>
    <div class="serve-fields">
     <label>${t('Домен HTTPS','HTTPS domain')}<input type="text" name="domain" inputmode="url" required maxlength="259" autocapitalize="off" spellcheck="false" placeholder="files.router.example:8443"></label>
     <label>${t('Внутренний порт','Internal port')}<input type="number" name="port" inputmode="numeric" min="1024" max="65535" required value="${E(s.suggest||'')}"></label>
    </div>
    ${s.keendns?`<div data-pl="suggest">${button('fill',t('Подставить домен роутера','Use router domain'),'text-link')}
     <p class="muted small">${t('Сначала настройте поддомен files в веб-конфигураторе роутера. Кнопка только заполняет поле.','Set up the files subdomain in the router’s web interface first. The button only fills in the field.')}</p></div>`:''}
   </fieldset>
   <p role="status" data-pl="service" class="muted small"></p>${help()}
   <div class="serve-fields">
    <label>${t('Пароль (необязательно)','Password (optional)')}<input type="password" autocomplete="new-password" name="password" maxlength="128" aria-describedby="pl-help"></label>
    <label>${t('Дата окончания (необязательно)','Expires (optional)')}<input type="datetime-local" name="expires" aria-describedby="pl-help"></label>
   </div>
   <p class="muted small" id="pl-help">${t('Если задаёте пароль, используйте от 8 до 128 байт. Имя пользователя для скачивания — file. Время местное. Пустая дата означает бессрочный доступ.','If you set a password, use 8 to 128 bytes. The download username is file. Time is local. Leave the date empty for no expiry.')}</p>`}
   <p class="muted small">${t('Если файл находится в папке с общим доступом, сначала сохраните его копию в отдельной папке на USB.','If the file is in a shared folder, first copy it to a separate folder on USB.')}</p>
   <div data-pl="picker"></div>
   <p class="note warn" role="alert" hidden data-pl="error"></p>
   <div class="actions"><button type="submit" class="primary" disabled>${t('Проверить','Review')}</button>
    ${button('cancel',t('Отмена','Cancel'))}</div></form>`;
  const form=$('form',root),f=form.elements;
  decorateFields(form);
  let dirty=false;
  settingsEditors.set('files',{changed:()=>form.isConnected&&dirty});
  const address=()=>{
   if(f.host.value!=='')return hosts[Number(f.host.value)];
   const mode=f.mode.value;
   return {mode,domain:f.domain.value.trim().toLowerCase(),port:Number(f.port.value),bind:mode==='vps'?'':f.bind.value,peer:mode==='vps'?f.peer.value:''};
  };
  function update(){
   let ok=!!draft.path;
   if(!current){
    const r=address(),vps=r.mode==='vps',saved=f.host.value!=='';
    const fields=control(root,'fields');
    fields.hidden=fields.disabled=saved;
    if(s.keendns)control(root,'suggest').hidden=vps||saved;
    control(root,'peer').hidden=f.peer.disabled=!vps;
    control(root,'bind').hidden=f.bind.disabled=vps;
    f.peer.required=vps;
    f.domain.placeholder=vps?'files.example.org':'files.router.example:8443';
    const missing=vps&&!s.ip;
    const used=r.port===8092||r.port===Number(data?.config?.port);
    control(root,'service').textContent=missing?t('Для VPS требуется подключение к Tailscale.','Connect to Tailscale to use a VPS.'):
     used?t('Порт панели занят. Укажите отдельный порт.','Management port in use. Choose a separate port.'):
     `${modeName(r.mode)} → http://${backend(s,r)}${vps&&r.peer?' · VPS '+r.peer:''}`;
    const size=new TextEncoder().encode(f.password.value).length;
    f.password.setCustomValidity(size&&(size<8||size>128)?t('Пароль должен занимать от 8 до 128 байт.','Password must be 8–128 bytes.'):'');
    f.domain.setCustomValidity(/[\s\/?#@]/.test(r.domain)||!r.domain.includes('.')?t('Укажите домен без https:// и пути.','Enter a domain without https:// or a path.'):'');
    ok=ok&&!missing&&!used;
   }
   $('[type=submit]',form).disabled=!ok;
  }
  function change(){dirty=true;update()}
  form.addEventListener('change',change);
  form.addEventListener('input',change);
  if(!current&&s.keendns)control(root,'fill').onclick=()=>{
   if(f.host.value!==''||f.mode.value!=='keendns')return;
   f.domain.value=s.keendns;change();f.domain.focus();
  };
  control(root,'cancel').onclick=close;
  dispose=shareUSB.bind(control(root,'picker'),draft,change);
  update();$('#public-title',root).focus();
  form.onsubmit=e=>{
   e.preventDefault();
   update();
   if($('[type=submit]',form).disabled||!form.reportValidity())return;
   const file={volume:draft.volume,path:draft.path};
   if(current){
    confirm(root,t('Заменить файл','Replace file'),`<p>${E(current.domain)} · ${access(current.protected)}</p><p><bdi>${E(current.path)}</bdi> → <bdi>${E(file.path)}</bdi></p>
     <p class="note warn">${t('Все, у кого есть действующая ссылка, получат доступ к новому файлу.','Everyone with access to the existing link will be able to download the new file.')}</p>`,
     ()=>submit({action:'replace',id:current.id,...file}));
    return;
   }
   const {mode,domain,port,bind,peer}=address();
   const expires=f.expires.value?Math.floor(Date.parse(f.expires.value)/1000):0;
   if(f.expires.value&&!(expires>Date.now()/1000)){
    f.expires.setCustomValidity(t('Укажите время в будущем.','Choose a future time.'));
    f.expires.reportValidity();f.expires.setCustomValidity('');return;
   }
   const payload={action:'create',...file,mode,domain,port,bind:mode==='vps'?'':bind,peer:mode==='vps'?peer:'',password:f.password.value,expires};
   confirm(root,t('Опубликовать','Publish'),`<p><bdi>${E(file.path)}</bdi></p>
    <p>${modeName(mode)} · ${E(domain)} → http://${E(backend(s,payload))}${mode==='vps'?` · VPS ${E(peer)}`:''}</p>
    <p>${access(payload.password)} · ${date(expires)}</p>
    <p class="note warn">${t('Файл будет доступен из интернета без VPN. Убедитесь, что настроили отдельный поддомен для скачивания.','The file will be available from the internet without a VPN. Check that you set up a dedicated download subdomain.')}</p>`,
    ()=>submit(payload));
  };
 }
 return {render,reset,bind};
})();
