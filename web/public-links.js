'use strict';

enMessages['Публичные ссылки']='Public links';

const publicLinks=(()=>{

 const t=serveText, endpoint='/api/public-links';
 const errorText={
  link_request:t('Выберите отдельную папку без общего доступа. Укажите пароль и срок до 7 дней. Для папок и файлов больше 2048 МиБ включите расширенный приём.','Choose a separate private folder. Set a password and an expiry within seven days. Enable advanced uploads for folders and files over 2048 MiB.'),
  link_invalid:t('Проверьте адрес, логин, пароль, срок действия и лимит скачиваний.','Check the address, username, password, expiry and download limit.'),
  link_changed:t('Список изменился. Обновите его перед повтором.','Links changed. Refresh before trying again.'),
  link_overlap:t('Путь пересекается с публичной папкой. Выберите отдельную папку или отзовите прежнюю ссылку.','This path overlaps a public folder. Choose a separate folder or revoke the existing link.'),
  link_probe:t('Для автопроверки нужен отдельный доступный VPS в Tailscale. Проверьте подключение или отключите автопроверку.','Automatic checks require a separate VPS reachable via Tailscale. Check the connection or turn off automatic checks.'),
  link_busy:t('Домен или порт уже занят. Выберите сохранённый адрес или укажите другой.','Domain or port in use. Select a saved address or try another one.'),
  link_source:t('Адрес роутера или VPS недоступен. Проверьте подключения.','The router address or VPS is unavailable. Check your connections.'),
  link_router_domain:t('Проверьте поддомен и внешний HTTPS-порт роутера. Обновите список, если параметры роутера изменились.','Check the subdomain and the router’s external HTTPS port. Refresh if the router’s settings have changed.'),
  link_cloud_port:t('Облако не поддерживает этот HTTPS-порт. Выберите VPS или настройте поддерживаемый порт HTTPS на роутере и обновите список.','The cloud does not support this HTTPS port. Choose VPS or configure a supported HTTPS port on the router and refresh the list.'),
  link_native_dirty:t('На роутере есть несохранённые изменения. Проверьте их в веб-конфигураторе перед настройкой.','The router has pending changes. Review them in the router’s web interface before setup.'),
  link_native_conflict:t('Имя или порт заняты в правилах роутера. Проверьте веб-приложения в разделе «Доменное имя».','Name or port in use on this router. Check web applications under Domain name.'),
  link_native_failed:t('Не удалось настроить веб-приложение. Проверьте раздел «Доменное имя» на роутере.','Could not configure the web application. Check the router’s Domain name settings.'),
  link_native_unknown:t('Результат настройки неизвестен. Проверьте раздел «Доменное имя» на роутере и обновите список перед повтором.','Setup outcome unknown. Check the router’s Domain name settings and refresh before retrying.'),
  link_store:t('Настройки ссылок недоступны. Проверьте накопитель.','Link settings unavailable. Check the drive.'),
  link_full:t('Достигнут предел в 64 ссылки или 8 доменов. Отзовите ненужные ссылки.','Limit of 64 links or 8 domains reached. Revoke unused links.')
 };
 const message=e=>Object.hasOwn(errorText,e.message)?errorText[e.message]:e.message;
 const button=(key,title,style='')=>`<button type="button" class="${style}" data-pl="${key}">${title}</button>`;
 const control=(root,key)=>$(`[data-pl="${key}"]`,root);
 const date=unix=>unix?new Date(unix*1000).toLocaleString(panelLanguages[panelLanguage],{dateStyle:'short',timeStyle:'short'}):t('Бессрочно','No expiry');
 const modeName=mode=>mode==='vps'?'VPS':'KeenDNS / CrazeDNS';
 const unsupportedPort=s=>s.dnsAccess==='cloud'&&s.cloudPortUnsupported===true;
 function dnsHint(s){
  if(!s.keendns||!['cloud','direct'].includes(s.dnsAccess))return '';
  const https=s.keendns.split(':')[1]||'443';
  if(unsupportedPort(s))return `<p class="note warn" data-pl="dns-access">KeenDNS / CrazeDNS · HTTPS ${E(https)}. ${errorText.link_cloud_port}</p>`;
  const mode=s.dnsAccess==='cloud'?t('Через облако. Публичный IPv4 не требуется.','Via cloud. No public IPv4 address required.'):
   t('Прямой доступ. Для подключения по IPv4 нужен публичный адрес.','Direct access. IPv4 connections require a public address.');
  return `<p class="muted small" data-pl="dns-access">KeenDNS / CrazeDNS · ${mode} ${t('Внешний порт HTTPS','External HTTPS port')} ${E(https)}. ${t('Внутренний порт нужен только для настройки веб-приложения.','Use the internal port only to configure the web application.')}</p>`;
 }
 const backend=(s,r)=>`${r.bind||s.ip}:${r.port}`;
 const access=enabled=>enabled?t('По ссылке и паролю','Link and password'):t('Всем по ссылке','Anyone with the link');
 const loginName=r=>r.username||'file';
 const accessSummary=r=>access(r.protected)+(r.protected?` (${t('логин','username')} <bdi>${E(loginName(r))}</bdi>)`:'');
 const loginField=`<label>${t('Логин','Username')}<input name="username" type="text" autocomplete="off" autocapitalize="none" spellcheck="false" maxlength="64" placeholder="file" aria-describedby="pl-login-hint pl-credentials-error"></label>`;
 const loginHint=`<p id="pl-login-hint" class="muted small">${t('Логин по умолчанию — file. Для нового пароля используйте от 8 до 128 байт.','The default username is file. Use 8–128 bytes for a new password.')}</p>
   <div id="pl-credentials-error" class="dialog-error" role="status"></div>`;
 function validateCredentials(root,user,password,editing=false){
  const size=value=>new TextEncoder().encode(value).length;
  const name=user.value,bytes=size(password.value);
  const badName=name&&(size(name)>64||/[^\p{L}\p{Nd}._@+\-]/u.test(name));
  user.setCustomValidity(badName?t('В логине допустимы буквы, цифры и . _ @ + - без пробелов, до 64 байт.','Use letters, digits or . _ @ + - without spaces, up to 64 bytes.'):editing&&!name?t('Укажите логин.','Enter a username.'):'');
  password.setCustomValidity(bytes&&(bytes<8||bytes>128||password.value.includes('\0'))?t('Пароль должен занимать от 8 до 128 байт.','Password must be 8–128 bytes.'):
   !editing&&name&&!bytes?t('Для этого логина задайте пароль.','Enter a password for this username.'):'');
  $('#pl-credentials-error',root).textContent=user.validationMessage||(bytes||name?password.validationMessage:'');
  return user.validity.valid&&password.validity.valid;
 }
 const normalDomain=value=>value.trim().toLowerCase().replace(/^([^:]+):443$/,'$1');
 const nativeLink=()=>`<a href="${E(routerWebURL('/remoteAccess/NDNS'))}" target="_blank" rel="noopener noreferrer">${t('Доменное имя','Domain name')}</a>`;
 function domainError(s,r){
  const [host,port]=r.domain.split(':');
  if(!/^(?:[a-z0-9-]+\.)+[a-z0-9-]+(?::[1-9]\d{0,4})?$/.test(r.domain)||Number(port)>65535){
   return t('Укажите домен без https:// и пути. Если нужен порт, добавьте его через двоеточие.','Enter the domain without https:// or a path. Include the port after a colon if needed.');
  }
  if(!s.keendns)return '';
  const [router,https='443']=s.keendns.replace(/^files\./,'').split(':');
  if(host===router)return t('Это адрес самого роутера. Для скачивания нужен отдельный поддомен.','This is the router’s own address. Use a separate download subdomain.');
  if(host.endsWith('.'+router)&&(port||'443')!==https)return t('Для этого поддомена укажите HTTPS-порт ','Use the router’s HTTPS port ')+https+'.';
  return '';
 }
 const checkText={
  ok:t('Роутер достиг службы скачивания по HTTPS. Для проверки извне откройте ссылку через мобильный интернет без Wi-Fi и VPN.','The router reached the download service over HTTPS. For an external test, open the link on mobile data with Wi-Fi and VPN off.'),
  local:t('Служба отвечает по HTTPS внутри роутера. Доступ извне не проверен. Откройте ссылку через мобильный интернет без Wi-Fi и VPN.','The service responds locally over HTTPS. External access is unverified. Open the link on mobile data with Wi-Fi and VPN off.'),
  inactive:t('Служба остановлена или срок ссылки истёк. Обновите список.','The service is stopped or the link has expired. Refresh the list.'),
  file:t('Нет доступа к файлу или папке. Проверьте USB-накопитель и путь.','File unavailable. Check the USB drive and the file or folder path.'),
  dns:t('Имя не разрешается. Проверьте написание домена и настройки DNS.','Name not resolved. Check the domain spelling and DNS records.'),
  private:t('Домен указывает на непубличный адрес. Проверьте DNS роутера.','The domain resolves to a non-public address. Check the router’s DNS settings.'),
  tls:t('Не удалось установить защищённое соединение. Проверьте сертификат и порт HTTPS.','Secure connection failed. Check the certificate and HTTPS port.'),
  connect:t('Нет соединения. Проверьте адрес и внешний порт HTTPS.','Connection failed. Check the address and external HTTPS port.'),
  timeout:t('Ответа нет. Проверьте доступ через мобильный интернет. Роутер может не поддерживать подключение к собственному внешнему адресу.','No response. Test from mobile data. This router may not support connections to its own public address.'),
  other:t('Адрес отвечает, но служба скачивания не подтверждена. Проверьте поддомен и внутренний порт прокси.','The address responds, but the download service could not be verified. Check the subdomain and internal proxy port.'),
  busy:t('Повторите проверку через 5 секунд.','Try again in 5 seconds.')
 };
 const externalText={
  ok:t('VPS подтвердил работу DNS и HTTPS и скачал контрольный фрагмент. Файл и его пароль остались на роутере.','The VPS verified DNS and HTTPS and downloaded a test sample. The file and its password stayed on the router.'),
  range:t('Служба ответила, но VPS не смог скачать контрольный фрагмент. Проверьте поддержку запросов Range на прокси.','The service responded, but the VPS could not download a test sample. Check Range support on the proxy.'),
  same:t('Этот VPS обслуживает ссылку. Для независимой проверки нужен другой VPS.','This VPS serves the link. Use a different VPS for an independent check.'),
  denied:t('VPS не разрешает проверять этот домен или принимать запросы от этого роутера.','The VPS does not allow this domain or requests from this router.'),
  unavailable:t('Служба проверки на VPS не настроена или недоступна.','The VPS check service is not configured or is unreachable.'),
  private:t('Для VPS домен указывает на непубличный адрес. Проверьте публичные записи DNS.','The domain resolves to a non-public address from the VPS. Check public DNS records.'),
  timeout:t('VPS не получил ответ вовремя. Повторите проверку позже.','The external check timed out. Try again later.'),
  dns:checkText.dns,tls:checkText.tls,connect:checkText.connect,other:checkText.other,
  file:checkText.file,inactive:checkText.inactive,busy:checkText.busy
 };
 let dispose;
 function reset(){
  dispose?.();
  dispose=null;
  settingsEditors.delete('files');
 }
 const render=()=>`<section class="surface" id="public-links" aria-labelledby="public-title">
  <h2 id="public-title">${t('Публичные ссылки','Public links')}</h2><p role="status">${t('Загружаю ссылки…','Loading links…')}</p></section>`;
 function help(s){
  return `<details class="pl-help"><summary>${t('Как подключить домен','Connect a domain')}</summary>
   <p><strong>KeenDNS / CrazeDNS.</strong> ${t('После создания ссылки нажмите «Настроить на роутере». Если кнопки нет, добавьте веб-приложение вручную в разделе','After creating a link, select “Set up on router”. If unavailable, manually add a web application under')} ${nativeLink()}. ${t('Укажите этот роутер, отдельный поддомен, свободный доступ, HTTP и внутренний порт ссылки. Для HTTPS на порту 8443 добавьте :8443 к имени поддомена.','Select this router, a dedicated subdomain, unrestricted access, HTTP and the internal link port. For HTTPS on port 8443, append :8443 to the subdomain.')}</p>
   <p><strong>VPS.</strong> ${t('Направьте домен на VPS в вашей сети Tailscale. Настройте там HTTPS-прокси на указанный HTTP-адрес. Сохраните путь /d/…, Host и Authorization.','Point the domain to your VPS on Tailscale. Configure an HTTPS proxy there to the indicated HTTP address. Preserve the /d/… path, Host and Authorization.')}
   <a href="https://github.com/Zhanchuraev/TailscaleKeen/blob/main/docs/public-links${t('.ru','')}.md" target="_blank" rel="noopener noreferrer">${t('Пример настройки nginx','nginx configuration example')}</a></p>
   <p>${t('Для каждого домена нужен отдельный порт. Через один домен можно раздать несколько файлов. Не открывайте порт управления панелью. Проверьте скачивание из внешней сети.','Use a separate port for each domain. One domain can serve multiple files. Keep the management port private. Test the download from an external network.')}</p>
   ${s.externalCheck===false?`<p>${t('Чтобы появилась кнопка «Проверить из интернета», настройте службу проверки на отдельном VPS в сети Tailscale и подключите её к панели.','To enable “Check from the internet”, set up the check service on a separate VPS in your Tailscale network and connect it to this panel.')}</p>`:''}</details>`;
 }
 const limitReached=r=>r.exhausted||r.limit>0&&r.downloads>=r.limit;
 const receiveWarning=t('Отправитель сможет добавлять файлы без доступа к содержимому папки.','The sender can upload files without listing or downloading folder contents.');
 const folderWarning=t('Ссылка откроет доступ ко всем файлам и вложенным папкам, включая те, которые вы добавите позже.','The link will give access to all files and subfolders, including those you add later.');
 function autoStatus(s,r,ready){
  if(!r.autoCheck)return '';
  const label=t('Автопроверка','Auto-check');
  if(!ready||!s.externalCheck)return `<div class="small muted">${label} · ${t('На паузе','Paused')}</div>`;
  if(!r.lastCheck)return `<div class="small muted">${label} · ${t('Ожидается первая проверка','Waiting for first check')}</div>`;
  const good=r.lastResult==='ok';
  return `<details data-pl="auto" class="small ${good?'muted':'warn'}"><summary>${label} · ${good?t('Доступно','Available'):t('Ошибка','Failed')} · ${E(date(r.lastCheck))}</summary>
    ${Object.hasOwn(externalText,r.lastResult)?externalText[r.lastResult]:externalText.unavailable}</details>`;
 }
 function row(s,r,i){
  const expired=r.expires&&r.expires<=Date.now()/1000;
  const exhausted=limitReached(r),receive=r.uploadMiB>0;
  const state=expired?t('Срок истёк','Expired'):exhausted?(receive?t('Ссылка использована','Link used'):t('Лимит исчерпан','Limit reached')):!r.available?(r.folder?t('Папка недоступна','Folder unavailable'):t('Файл недоступен','File unavailable')):r.active?t('Локальная служба работает','Local service running'):t('Служба остановлена','Service stopped');
  const ready=!expired&&!exhausted&&r.available&&r.active;
  const warning=domainError(s,r);
  return `<div class="pl-row" data-row="${i}">
   <div><strong><bdi>${E(r.name)}</bdi></strong>${receive?` <span class="pill">${t('Только приём','Upload only')}</span>`:r.folder?` <span class="pill">${t('Папка','Folder')}</span>`:''}${r.path===r.name?'':`<div class="muted small"><bdi>${E(r.path)}</bdi></div>`}
    <div>${E(r.domain)} · ${modeName(r.mode)}</div>
    <div class="small muted">${E(backend(s,r))}${r.mode==='vps'?` ← ${E(r.peer)}`:''}</div>
    ${expired?'':`<div class="pl-domain-actions">${button('domain',t('Изменить домен','Change domain'),'text-link')}
     ${r.mode==='keendns'&&!warning&&ready&&r.setup==='ready'?button('setup',t('Настроить на роутере','Set up on router'),'text-link'):''}</div>`}</div>
   <div><span class="status-badge ${ready?'good':'warn'}">${r.paused?t('Приостановлено','Paused'):state}</span>
    ${!expired&&r.mode==='keendns'&&r.setup==='configured'?`<div class="small muted">${t('Веб-приложение настроено','Web application configured')}</div>`:''}
    <div>${accessSummary(r)} · ${date(r.expires)}</div>
    <div class="muted small" data-pl="stats">${receive?t('Использовано','Used'):t('Скачиваний','Downloads')} · ${E(r.downloads)}${r.limit?' / '+E(r.limit):''}
     ${r.bytes!=null?` · ${receive?t('Принято','Received'):t('Передано','Sent')} ${E(bytes(r.bytes))}`:''}</div>
    ${receive?`<div class="muted small">${r.limit>1?t('Каждый файл до','Each file up to'):t('До','Up to')} ${E(r.uploadMiB)} ${t('МиБ','MiB')} · <bdi>${E(r.uploadName)}</bdi></div>
     ${r.uploadBatch?`<div class="muted small">${t('Папки и файлы · Докачка · Уведомления в панели','Files and folders · Resume · Panel notifications')}</div>`:''}
     ${exhausted?`<div class="muted small">${t('Проверьте файл на USB, затем отзовите ссылку для работы с папкой.','Check the file on USB, then revoke this link to manage the folder.')}</div>`:''}`:''}
    ${r.speedKiB?`<div class="muted small">${E(r.speedKiB)} ${t('КиБ/с','KiB/s')}</div>`:''}
    ${autoStatus(s,r,ready)}
    ${receive?'':`<div class="pl-domain-actions">
     ${button('delivery',t('Срок, скорость и пауза','Expiry, speed and pause'),'text-link')}
     ${r.protected&&!expired?button('people',t('Пользователи','Users')+' · '+(r.recipients?.length||1),'text-link'):''}
     ${button('style',t('Оформление и адрес','Appearance and address'),'text-link')}
     ${r.style?.alias&&!expired&&!exhausted&&!warning?button('copy-short',t('Короткая ссылка','Short link')+' · '+E(r.style.alias),'text-link'):''}
     ${button('presentation',t('Страница и докачка','Page and resume'),'text-link')}
     ${button('transfers',t('Активные скачивания','Active downloads')+' · '+(r.transfers?.length||0),'text-link')}
     ${button('journal',t('Журнал скачиваний','Download history'),'text-link')}</div>`}</div>
   <div class="actions">
    ${ready&&!warning&&!r.folder&&!receive?`<label class="check-row pl-page-choice"><input type="checkbox" data-pl="page"><span>${t('Страница с кнопкой скачивания','Page with a download button')}</span></label>`:''}
    ${expired||exhausted||warning?'':button('copy',t('Скопировать ссылку','Copy link'))+(r.folder&&!receive?button('copy-zip',t('Скопировать ссылку на ZIP','Copy ZIP link')):'')+(ready?button('qr',t('QR-код','QR code')):'')}
    ${receive?'':ready&&s.externalCheck===true?`<div class="pl-actions-secondary">
     ${button('check',t('Проверить с роутера','Check from router'),'text-link')}
     ${button('external-check',t('Проверить из интернета','Check from the internet'),'text-link')}</div>`:
     ready?button('check',t('Проверить ссылку','Check link')):''}
    <div class="pl-actions-secondary">${expired||receive?'':button('options',t('Параметры','Settings'),'text-link')}
     ${expired||r.folder||receive?'':button('replace',t('Заменить файл','Replace file'),'text-link')}
     ${session.role==='owner'&&!r.limit&&!r.paused&&!receive&&!r.expires&&!r.speedKiB&&!(r.recipients?.length>1)&&!r.recipients?.[0]?.speedKiB&&!r.recipients?.[0]?.limit&&ready&&!warning?`<button type="button" class="text-link" data-mirror-id="${E(r.id)}" data-folder="${r.folder?1:0}" data-mirror-revision="${E(s.revision)}">${t('Копия на VPS','VPS copy')}</button>`:''}
     ${button('revoke',t('Отозвать','Revoke'),'text-link')}</div></div>
   ${!expired&&warning?`<div class="pl-result note warn">${E(warning)} ${t('Нажмите «Изменить домен».','Select “Change domain”.')}</div>`:''}
   ${!expired&&r.mode==='keendns'&&!warning&&r.setup==='conflict'?`<div class="pl-result note warn">${t('Имя или порт заняты. Проверьте веб-приложения в разделе','Name or port in use. Review web applications under')} ${nativeLink()}.</div>`:''}
   <div role="status" data-pl="result" class="pl-result note" hidden></div>
   <div class="pl-url" hidden></div></div>`;
 }
 function confirm(root,title,details,apply,prepare){
  // close() queues its event. A replacement must own the review title and
  // controls immediately, even before the previous close handler runs.
  root.querySelectorAll('dialog[aria-labelledby="pl-review-title"]:not([open])').forEach(old=>old.remove());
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
  prepare?.(box);
  box.showModal();
 }
 function generator(root,field){
  const button=control(root,'generate');
  button.disabled=!window.crypto?.getRandomValues;
  button.onclick=()=>{
   const alphabet='ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_';
   field.value=Array.from(crypto.getRandomValues(new Uint8Array(20)),b=>alphabet[b&63]).join('');
   field.dispatchEvent(new Event('input',{bubbles:true}));
   field.focus();
  };
  const show=control(root,'visible');
  show.onclick=()=>{
   const reveal=field.type==='password';
   field.type=reveal?'text':'password';
   show.textContent=reveal?t('Скрыть','Hide'):t('Показать','Show');
  };
 }
 function secretButtons(){
  return `<div class="pl-secret">${button('generate',t('Сгенерировать пароль','Generate password'),'text-link')}
   ${button('visible',t('Показать','Show'),'text-link')}</div>`;
 }
 // Only offer the secret just entered, after the server acknowledged that change.
 // No web storage, URL parameters or password text in the rendered page.
 function offerCopy(root,r,name,secret){
  const area=document.createElement('div');
  area.className='note pl-copy-once';
  area.innerHTML=`<bdi>${E(r.name)} · ${E(name)}</bdi>
   <div class="actions">${button('bundle',t('Скопировать ссылку, логин и пароль','Copy link, username and password'))}
   ${button('dismiss',t('Закрыть','Close'),'text-link')}</div>
   <small>${t('Доступно две минуты. В буфер попадёт и пароль.','Available for two minutes. This copies the password too.')}</small>`;
  root.querySelector('.pl-row')?.before(area);
  const close=()=>{secret='';area.remove();clearTimeout(timer);observer.disconnect()};
  const observer=new MutationObserver(()=>{if(!area.isConnected)close()});
  observer.observe(document.body,{subtree:true,childList:true});
  const timer=setTimeout(close,120000);
  control(area,'dismiss').onclick=close;
  control(area,'bundle').onclick=async()=>{
   if(!secret||!area.isConnected)return;
   const value=[r.url,t('Логин','Username')+' · '+name,t('Пароль','Password')+' · '+secret].join('\n');
   try{
    if(window.isSecureContext&&navigator.clipboard?.writeText)await navigator.clipboard.writeText(value);
    else{
     const tmp=document.createElement('textarea');
     tmp.readOnly=true;tmp.value=value;area.append(tmp);
     try{tmp.select();if(!document.execCommand('copy'))throw Error()}finally{tmp.value='';tmp.remove()}
    }
    close();toast(t('Данные скопированы','Details copied'));
   }catch{toast(t('Браузер запретил копирование. Проверьте разрешение.','Allow clipboard access in this browser.'),true)}
  };
 }
 function linkStyle(root,r,submit){
  const old=r.style||{};
  let style;
  confirm(root,t('Сохранить','Save'),`<h3>${t('Оформление и адрес','Appearance and address')} · <bdi>${E(r.name)}</bdi></h3>
   <label>${t('Фон страницы','Page background')}<select name="theme">${[['',t('Системный','System')],['lagoon',t('Лагуна','Lagoon')],['night',t('Сумерки','Dusk')],['sand',t('Песок','Sand')]].map(([key,title])=>`<option value="${key}" ${key===old.theme?'selected':''}>${title}</option>`).join('')}</select></label>
   <div class="muted small">${t('Заголовок и логотип можно изменить в разделе «Страница и докачка».','Edit heading and logo under Page and resume.')}</div>
   ${r.protected?`<label>${t('Короткое имя','Short name')}<input type="text" name="alias" maxlength="32" placeholder="distrib" value="${E(old.alias||'')}" autocapitalize="off" spellcheck="false"></label>
   <div class="muted small">${t('От 3 до 32 символов a–z, цифр, дефисов и подчёркиваний. Первый символ — буква или цифра. Очистите поле, чтобы убрать короткий адрес.','Use 3–32 lowercase letters, digits, hyphens or underscores. Start with a letter or digit. Clear to remove.')}</div>
   <bdi data-pl="sample" class="pl-url"></bdi>`:`<p>${t('Для короткого адреса сначала задайте пароль в параметрах ссылки.','Set a password in link settings to use a short address.')}</p>`}
   ${r.folder?`<label>${t('Исключить из папки и ZIP','Exclude from folder and ZIP')}<textarea name="hidden" rows="5" spellcheck="false" placeholder="Private&#10;Photos/original.png">${E(old.hidden||'')}</textarea></label>
   <div class="muted small">${t('До 64 путей от корня этой папки по одному в строке. Без масок. Исключения действуют для всех получателей. Уже созданные копии на VPS независимы.','Up to 64 relative paths, one per line. No wildcards. Applies to all users. Existing VPS copies are independent.')}</div>`:''}
   <p class="note warn" data-pl="warning" hidden>${t('Проверьте короткое имя и список исключений.','Check the short name and exclusions.')}</p>
   <p class="muted small">${t('Применение остановит текущие передачи этой ссылки.','Saving stops current transfers on this link.')}</p>`,()=>submit({action:'style',id:r.id,style}),box=>{
    const fld=name=>$('[name='+name+']',box);
    function update(){
     const alias=(fld('alias')?.value||'').trim().toLowerCase(),theme=fld('theme').value;
     const paths=[...new Set((fld('hidden')?.value||'').split('\n').map(s=>s.trim().replace(/\/$/,'')).filter(Boolean))];
     const hidden=paths.join('\n');
     style={theme,alias,hidden};
     const invalid=!!(alias&&!/^[a-z0-9][a-z0-9_-]{2,31}$/.test(alias))||paths.length>64||new TextEncoder().encode(hidden).length>4096||paths.some(p=>p.split('/').some(s=>!s||s.startsWith('.')||/[\\:*?]/.test(s)));
     control(box,'warning').hidden=!invalid;
     if(r.protected)control(box,'sample').textContent=invalid||!alias?'':shortAddress(r,alias);
     control(box,'apply').disabled=invalid||Object.keys(style).every(k=>style[k]===(old[k]||''));
    }
    box.oninput=box.onchange=update;update();decorateFields(box);
   });
 }
 function shortAddress(r,alias){return r.url.slice(0,r.url.lastIndexOf('/')+1)+alias}
 function presentation(root,r,submit){
  const old=r.presentation||{};
  let patch,logo=old.logo||'',pending=false,invalid=false;
  confirm(root,t('Сохранить','Save'),`<h3>${t('Страница скачивания','Download page')} · <bdi>${E(r.name)}</bdi></h3>
   <label>${t('Заголовок над именем файла','Page heading')}<input type="text" name="pageTitle" value="${E(old.title||'')}" maxlength="90"></label>
   <div class="pl-logo-controls"><label>${t('Логотип PNG','PNG logo')}<input type="file" name="pageLogo" accept="image/png"></label>
    ${button('clear-logo',t('Убрать логотип','Remove logo'),'text-link')}</div>
   <div class="pl-person"><img data-pl="logo" width="56" height="56" alt="" hidden><bdi data-pl="sample"></bdi></div>
   <div class="muted small">${t('PNG до 6 КиБ и 256 × 256 пикселей. Для файла передайте адрес страницы, для папки — обычную ссылку.','PNG up to 6 KiB and 256 × 256 pixels. Share the page URL for a file or the usual link for a folder.')}</div>
   ${check('preview',t('Открывать в браузере','Allow browser preview'),t('PDF, фото, аудио и видео. Только для получателей без лимита скачиваний. Поддержка зависит от браузера.','PDF, images, audio and video on unlimited downloads only. Format support varies by browser.'),old.preview)}
   ${check('resume',t('Докачка файлов с лимитом и ZIP','Resume limited files and ZIPs'),t('В течение часа по If-Range. Повтор с начала расходует новую попытку. Для ZIP состав и содержимое папки должны остаться прежними. Изменение ссылки или перезапуск сбрасывает докачку.','Resume with If-Range for one hour. Restarting from the beginning uses another slot. ZIP requires an unchanged folder. Link changes and panel restarts invalidate checkpoints.'),old.resume)}
   ${check('archive',t('Сохранять журнал скачиваний','Save download history'),t('До 128 передач на накопителе Entware, включая логины и IP. Отключение удаляет архив этой ссылки.','Keep up to 128 transfers on the Entware drive, including usernames and IPs. Disabling clears this link’s archive.'),old.archive)}
   <p class="small muted">${t('Изменения остановят текущие передачи.','Saving changes stops current transfers.')}</p>
   <p class="note warn" role="alert" data-pl="warning" hidden></p>`,()=>submit({action:'presentation',id:r.id,presentation:patch}),box=>{
    const fld=name=>$('[name='+name+']',box),field=fld('pageLogo'),img=control(box,'logo'),note=control(box,'warning');
    let seq=0;
    decorateFields(box);
    function update(){
     const title=fld('pageTitle').value;
     patch={title,logo,preview:fld('preview').checked,resume:fld('resume').checked,archive:fld('archive').checked};
     const long=new TextEncoder().encode(title).length>180;
     note.hidden=!(invalid||long);
     note.textContent=long?t('Сократите заголовок до 180 байт.','Shorten the heading to 180 bytes.'):t('Выберите PNG до 6 КиБ и 256 × 256 пикселей.','Choose a PNG up to 6 KiB and 256 × 256 pixels.');
     const unchanged=Object.keys(patch).every(k=>patch[k]===(old[k]??(typeof patch[k]==='boolean'?false:'')));
     control(box,'apply').disabled=long||invalid||pending||unchanged;
     img.hidden=!logo;
     if(logo)img.src='data:image/png;base64,'+logo;else img.removeAttribute('src');
     control(box,'sample').textContent=title||r.name;
     control(box,'clear-logo').disabled=!logo&&!invalid&&!pending;
    }
    control(box,'clear-logo').onclick=()=>{seq++;logo='';pending=false;invalid=false;field.value='';update()};
    field.onchange=async()=>{
     const file=field.files[0];if(!file)return;
     const id=++seq;pending=true;invalid=false;update();
     try{
      if(file.type!=='image/png'||file.size>6144)throw Error();
      const raw=new Uint8Array(await file.arrayBuffer());
      if(raw.length<24||raw[0]!==137||String.fromCharCode(...raw.slice(1,4))!=='PNG')throw Error();
      const size=new DataView(raw.buffer);if(size.getUint32(16)>256||size.getUint32(20)>256)throw Error();
      const value=btoa(String.fromCharCode(...raw));
      const probe=new Image();probe.src='data:image/png;base64,'+value;await probe.decode();
      if(id===seq)logo=value;
     }catch{if(id===seq)invalid=true}
     finally{if(id===seq){pending=false;update()}}
    };
    box.oninput=box.onchange=update;update();
   });
 }
 function transfers(root,r,revision){
  const title=t('Активные скачивания','Active downloads');
  confirm(root,t('Закрыть','Close'),`<h3>${title} · <bdi>${E(r.name)}</bdi></h3>
   <p class="small muted">${t('Средняя скорость с начала запроса. Для фрагмента показан объём этого ответа.','Average speed since the request started. A partial response shows only that segment.')}</p>
   <div data-pl="streams"></div><p data-pl="stream-error" class="note warn" hidden></p>`,()=>{},box=>{
    const stream=control(box,'streams'),warning=control(box,'stream-error');
    control(box,'back').hidden=true;
    let timer,sequence=0;
    const valid=()=>box.open&&root.isConnected&&box.isConnected;
    const render=rows=>{
     stream.innerHTML=rows.length?rows.map((entry,i)=>`<div class="pl-person">
      <div><strong><bdi>${E(entry.login||t('Без пароля','Anonymous'))}</bdi></strong> · ${E(date(entry.started))}<div>
       ${E(bytes(entry.bytes))} / ${E(bytes(entry.size))} · ${E(bytes(entry.speed))}${t('/с','/s')}</div>
       <progress max="${E(entry.size||1)}" value="${E(entry.bytes)}" aria-label="${t('Передано','Sent')}"></progress></div>
      ${button('stop-'+i,t('Остановить','Stop'),'text-link')}</div>`).join(''):`<p>${t('Сейчас никто не скачивает файлы.','No downloads in progress.')}</p>`;
     rows.forEach((entry,i)=>{
      control(box,'stop-'+i).onclick=()=>{
       box.close();
       confirm(root,t('Остановить скачивание','Stop download'),`<p>${E(entry.login||t('Без пароля','Anonymous'))} · ${E(r.name)}</p><p>${t('Остановка не возвращает потраченную попытку. Остальные скачивания продолжатся.','This does not restore a charged attempt. Other downloads will continue.')}</p>`,async()=>{
        try{await api(endpoint,{action:'cancel-transfer',id:r.id,transfer:entry.id,revision,confirm:true});toast(t('Остановка запрошена.','Stop requested.'))}
        catch(e){toast(message(e),true)}
        if(root.isConnected&&$('#public-links')===root&&!$('dialog[open]',root))transfers(root,{...r,transfers:[]},revision);
       });
      };
     });
    };
    async function poll(){
     if(!valid())return;
     const req=++sequence;
     try{
      if(!document.hidden){
       const result=await api(endpoint,{action:'view',id:r.id});
       if(valid()&&req===sequence){
        const focus=document.activeElement?.dataset?.pl;
        render(result.transfers||[]);
        if(focus?.startsWith('stop-'))control(box,'apply').focus();
        warning.hidden=true;
       }
      }
     }catch(e){if(valid()){warning.textContent=message(e);warning.hidden=false;return}}
     if(valid())timer=setTimeout(poll,2500);
    }
    render(r.transfers||[]);
    timer=setTimeout(poll,50);box.addEventListener('close',()=>{clearTimeout(timer);sequence++});
   });
 }
 function delivery(root,r,submit){
  const local=unix=>{
   if(!unix)return '';
   const d=new Date(unix*1000);
   return new Date(d.getTime()-d.getTimezoneOffset()*60000).toISOString().slice(0,19);
  };
  let patch;
  confirm(root,t('Сохранить','Save'),`<h3>${t('Срок и скорость','Expiry and speed')} · <bdi>${E(r.name)}</bdi></h3>
   ${check('paused',t('Приостановить публикацию','Pause this link'),t('Текущие скачивания прервутся. Адрес сохранится.','Stops active transfers and preserves the URL.'),!!r.paused)}
   <label>${t('Действует до','Expires')}<input type="datetime-local" name="until" step="1" value="${E(local(r.expires))}"></label>
   <p class="muted small">${t('Местное время. Очистите поле для бессрочного доступа.','Local time. Clear the date for unlimited access.')}</p>
   <label>${t('Общая скорость, КиБ/с','Total speed, KiB/s')}<input type="number" min="0" max="1048576" step="1" name="speedKiB" value="${E(r.speedKiB||0)}" required></label>
   <p class="muted small">${t('0 — без ограничения. Лимит делится между скачиваниями по этой ссылке.','0 means unlimited. All downloads on this link share the rate.')}</p>
   ${r.mode==='vps'?check('proxyAddress',t('Показывать IP клиента от VPS','Show the client IP reported by the VPS'),t('Включайте только если ваш прокси заменяет X-TSK-Viewer адресом подключения.','Only enable if your proxy overwrites X-TSK-Viewer with the connecting address.'),!!r.proxyAddress):''}
   <p data-pl="impact" class="note warn" hidden></p>`,()=>submit({action:'delivery',id:r.id,delivery:patch}),box=>{
   decorateFields(box);
   const end=$('[name=until]',box),speed=$('[name=speedKiB]',box),pause=$('[name=paused]',box),note=control(box,'impact');
   function update(){
    const expires=end.value===local(r.expires)?r.expires||0:end.value?Date.parse(end.value)/1000:0;
    patch={expires,paused:pause.checked,speedKiB:Number(speed.value)};
    if(r.mode==='vps')patch.proxyAddress=$('[name=proxyAddress]',box).checked;
    const bad=!end.validity.valid||!Number.isInteger(expires)||expires!==0&&expires*1000<=Date.now();
    const resuming=!patch.paused&&(r.paused||r.expires&&r.expires*1000<=Date.now());
    note.hidden=!bad&&!resuming;
    note.textContent=bad?t('Укажите будущее время или очистите дату.','Choose a future time or clear the date.'):t('Прежняя ссылка снова станет доступна при наличии остатка скачиваний.','The same URL will resume if there is remaining quota.');
    control(box,'apply').disabled=bad||!speed.validity.valid||(patch.expires===(r.expires||0)&&patch.paused===!!r.paused&&patch.speedKiB===(r.speedKiB||0)&&!!patch.proxyAddress===!!r.proxyAddress);
   }
   box.oninput=box.onchange=update;update();
  });
 }
 function journal(root,r){
  const rows=r.journal||[];
  confirm(root,t('Обновить','Refresh'),`<h3>${t('Журнал скачиваний','Download history')} · <bdi>${E(r.name)}</bdi></h3>
   <p class="small muted">${t('Последние 128 передач по всем ссылкам, отфильтрованные для этой публикации.','Last 128 transfers across all links, filtered for this publication.')} ${r.presentation?.archive?t('Архив на накопителе Entware.','Saved on the Entware drive.'):t('В памяти до перезапуска.','In memory until restart.')}</p>
   ${r.archiveError?`<p class="note warn">${t('Ошибка архива. Проверьте накопитель Entware.','Archive error. Check the Entware drive.')}</p>`:''}
   ${rows.length?rows.map(e=>`<div class="pl-person"><div><strong>${E(e.login||t('Без пароля','Anonymous'))}</strong> · ${E(date(e.time))}
     ${e.client?`<div>${t('Клиент по данным VPS','Client reported by VPS')} · ${E(e.client)}</div>`:''}<div class="small muted">${t('IP прокси','Proxy IP')} · ${E(e.peer||'—')}</div></div><div>${E(bytes(e.bytes))} · ${e.partial?t('Фрагмент','Partial'):e.complete?t('Завершено','Complete'):t('Прервано','Interrupted')}</div></div>`).join(''):`<p>${t('Скачиваний пока нет','No transfers yet')}</p>`}`,async()=>{
    try{const item=(await api(endpoint)).links.find(link=>link.id===r.id);if(root.isConnected&&item)journal(root,item)}
    catch(e){toast(message(e),true)}
   });
 }
 function people(root,r,submit){
  const users=r.recipients||[];
  const row=(user,i)=>`<div class="pl-person"><div><strong><bdi>${E(user.name)}</bdi></strong> ${i?'':t('· Основной','· Primary')}
   <div class="muted small">${t('По лимиту','Charged')} · ${E(user.used)} / ${user.limit||'∞'}</div>
    ${user.speedKiB?`<div>${E(user.speedKiB)} ${t('КиБ/с','KiB/s')}</div>`:''}
    ${r.folder?`<div><bdi>${E(user.subfolder||t('Вся папка','Entire folder'))}</bdi></div>`:''}</div>
   <div class="actions">${button('user-'+i,t('Изменить','Edit'),'text-link')}
    ${i?button('drop-'+i,t('Удалить','Remove'),'text-link'):''}</div></div>`;
  confirm(root,t('Добавить пользователя','Add user'),`<p><bdi>${E(r.name)}</bdi></p>
    ${users.map(row).join('')}
    <p class="muted small">${t('До 8 дополнительных логинов. Общий лимит действует для всех. Основной логин и пароль меняются в параметрах ссылки.','Up to 8 extra users. The shared limit still applies. Change the primary login and password in link settings.')}</p>`,()=>person(root,r,submit),box=>{
     control(box,'apply').disabled=users.length>=9;
     users.forEach((u,i)=>{
      control(box,'user-'+i).onclick=()=>{box.close();person(root,r,submit,u,i===0)};
      if(i)control(box,'drop-'+i).onclick=()=>{
       box.close();
       confirm(root,t('Удалить пользователя','Remove user'),`<bdi>${E(u.name)}</bdi> · ${E(r.name)}<p>${t('Этот логин перестанет работать.','This login will stop working.')}</p>`,
         ()=>submit({action:'recipient',id:r.id,recipient:{mode:'remove',name:u.name}}));
      };
     });
   });
 }
 function person(root,r,submit,user,primary=false){
  let recipient;
  confirm(root,t('Сохранить','Save'),`<h3>${E(r.name)}</h3>
   ${loginField}
   ${primary?'':`<label>${user?t('Новый пароль','New password'):t('Пароль','Password')}<input type="password" maxlength="128" name="password" autocomplete="new-password" ${user?'':'required'}></label>
    ${secretButtons()}<div id="pl-login-hint" class="muted small">${user?t('Если оставить поле пустым, пароль сохранится.','Leave blank to keep the current password.'):t('Укажите уникальный логин и пароль от 8 до 128 байт.','Choose a unique username and an 8–128 byte password.')}</div>`}
   <p role="status" id="pl-credentials-error" class="dialog-error"></p>
   <label>${t('Личный лимит скачиваний','Personal download limit')}<input type="number" name="quota" min="0" max="1000000" required value="${E(user?.limit||0)}"></label>
   <label>${t('Личная скорость, КиБ/с','Personal speed, KiB/s')}<input type="number" name="personalSpeed" min="0" max="1048576" step="1" required value="${E(user?.speedKiB||0)}"></label>
   ${r.folder&&!primary?`<label>${t('Только подпапка','Restrict to subfolder')}<input type="text" name="subfolder" maxlength="512" placeholder="${t('Вся папка','Entire folder')}" value="${E(user?.subfolder||'')}"></label><p class="small muted">${t('Путь внутри публикации, например Docs/2026. Оставив поле пустым, вы открываете весь каталог.','Relative path such as Docs/2026. A blank field gives access to the entire shared folder.')}</p>`:''}
   <p class="small muted">${t('0 — без личного лимита. Попытка учитывается с начала передачи. Докачка включается в настройках страницы. Уже учтено','0 disables the individual limit. Transfers count from the start. Enable resume in page settings. Already charged')} · ${E(user?.used||0)}</p>
   <p data-pl="impact" hidden class="note warn">${t('Личный лимит уже исчерпан.','The personal limit has already been reached.')}</p>`,
    ()=>submit({action:'recipient',id:r.id,recipient}),box=>{
     const name=$('[name=username]',box),pass=$('[name=password]',box),quota=$('[name=quota]',box);
     name.value=user?.name||'';name.required=true;name.readOnly=!!user;name.placeholder='';
     decorateFields(box);if(pass)generator(box,pass);
     function update(){
      let valid=primary||validateCredentials(box,name,pass,!!user);
      if(!user&&r.recipients.some(v=>v.name===name.value)){
       valid=false;$('#pl-credentials-error',box).textContent=t('Этот логин уже используется.','Username already exists.');
      }
      const limit=Number(quota.value);
      recipient={mode:user?(pass?.value?'update':'quota'):'add',name:name.value,limit};
      const speed=$('[name=personalSpeed]',box),sub=$('[name=subfolder]',box);
      const personal=Number(speed.value),scope=sub?.value||'';
      const changedSpeed=personal!==(user?.speedKiB||0),changedScope=scope!==(user?.subfolder||'');
      if(changedSpeed)recipient.speedKiB=personal;
      if(changedScope)recipient.subfolder=scope;
      valid=valid&&speed.validity.valid&&(!scope||new TextEncoder().encode(scope).length<=512&&scope.split('/').every(part=>part&&part[0]!=='.'&&!part.includes('\\')));
      if(pass?.value)recipient.password=pass.value;
      control(box,'impact').hidden=!limit||limit>(user?.used||0);
      control(box,'apply').disabled=!valid||!name.value||!quota.validity.valid||!!user&&!pass?.value&&limit===user.limit&&!changedSpeed&&!changedScope;
     }
     box.oninput=box.onchange=update;update();
     box.addEventListener('close',()=>{if(pass)pass.value='';recipient=null});
   });
 }

 function accessFields(s,r={}){
  return `<div class="serve-fields">
   <label>${t('Лимит скачиваний','Download limit')}<input type="number" name="limit" inputmode="numeric" min="0" max="1000000" step="1" value="${E(r.limit||'')}" placeholder="${t('Без ограничений','Unlimited')}" aria-describedby="pl-limit-hint"></label>
  </div>
  <p id="pl-limit-hint" class="muted small">${t('Оставьте поле пустым или укажите 0 для неограниченного доступа. При лимите учитывается каждое начатое скачивание. Докачка настраивается отдельно. Для папки лимит общий.','Leave blank or enter 0 for unlimited downloads. With a limit, each started download counts. Resume is a separate option. A folder shares one limit across all files.')}</p>
  ${s.externalCheck||r.autoCheck?check('autoCheck',t('Проверять из интернета каждый час','Check from the internet every hour'),s.externalCheck?
   t('VPS получит только домен и одноразовый код. Проверка не расходует лимит.','The VPS receives only the domain and a one-time code. Checks do not count as downloads.'):
   t('Служба недоступна. Проверки возобновятся после подключения VPS.','Checks will resume when the VPS is available.'),r.autoCheck):''}`;
 }
 function settings(root,s,r,submit){
  let options;
  confirm(root,t('Сохранить параметры','Save settings'),
   `<p><bdi>${E(r.path)}</bdi> · ${E(r.domain)}</p>
    <label>${t('Доступ по ссылке','Link access')}<select name="accessMode">
     <option value="keep">${r.protected?E(t('С паролем · ','Password protected · ')+loginName(r)):access(false)}</option>
     <option value="edit">${r.protected?t('Изменить логин или пароль','Change username or password'):t('Добавить пароль','Add password')}</option>
     ${r.protected?`<option value="remove" ${r.recipients?.length>1?'disabled':''}>${t('Удалить пароль','Remove password')}</option>`:''}
    </select></label>
    ${r.recipients?.length>1?`<p class="muted small">${t('Чтобы снять защиту, сначала удалите дополнительные логины в разделе «Пользователи».','Remove other users first to make this link public.')}</p>`:''}
    <fieldset data-pl="credentials" hidden disabled>
     ${loginField}
     <label>${t('Новый пароль','New password')}<input name="password" type="password" autocomplete="new-password" maxlength="128" aria-describedby="pl-login-hint pl-credentials-error${r.protected?' pl-edit-hint':''}" ${r.protected?'':'required'}></label>
     ${r.protected?`<p class="muted small" id="pl-edit-hint">${t('Чтобы изменить только логин, оставьте новый пароль пустым.','To change only the username, leave the new password blank.')}</p>`:''}
     ${secretButtons()}${loginHint}
    </fieldset>
    ${r.protected?`<div data-pl="remove-warning" hidden>
     <p class="note warn">${r.folder?t('Все, у кого есть прежняя ссылка, смогут открывать папку и новые файлы без логина и пароля.','Anyone with the existing link will be able to access the folder and new files without a username or password.'):
      t('Все, у кого есть прежняя ссылка, смогут скачивать файл без логина и пароля.','Anyone with the existing link will be able to download the file without a username or password.')}</p>
     ${check('confirmRemoval',t('Разрешить доступ без пароля','Allow access without a password'),'',false)}
    </div>`:''}
    ${accessFields(s,r)}
    <p>${t('Скачиваний','Downloads')} · ${E(r.downloads)}. ${t('Счётчик сохранится.','The counter will be preserved.')}</p>
    <p role="status" hidden class="note warn" data-pl="impact"></p>`,
   ()=>submit({action:'options',id:r.id,...options}),box=>{
    decorateFields(box);
    const field=$('[name=limit]',box),auto=$('[name=autoCheck]',box),note=control(box,'impact');
    const mode=$('[name=accessMode]',box),editor=control(box,'credentials'),warning=control(box,'remove-warning');
    const user=$('[name=username]',box),password=$('[name=password]',box),remove=$('[name=confirmRemoval]',box);
    generator(editor,password);
    function update(){
     const limit=Number(field.value),autoCheck=!!auto?.checked;
     options={limit,autoCheck};
     const edit=mode.value==='edit',dropping=mode.value==='remove';
     let valid=true;
     if(edit){
      valid=validateCredentials(box,user,password,r.protected);
      if(r.recipients?.slice(1).some(v=>v.name===user.value)){
       valid=false;$('#pl-credentials-error',box).textContent=t('Этот логин уже используется.','Username already exists.');
      }
      if(valid&&password.value)options.access={mode:'set',username:user.value||'file',password:password.value};
      else if(valid&&r.protected&&user.value!==loginName(r))options.access={mode:'rename',username:user.value};
     }else if(dropping){
      valid=!!remove?.checked;
      if(valid)options.access={mode:'remove'};
     }
     const reached=limit>0&&limit<=r.downloads;
     const changed=limit!==(r.limit||0)||autoCheck!==!!r.autoCheck||!!options.access;
     control(box,'apply').disabled=!changed||!field.validity.valid||!valid;
     note.hidden=!changed||!field.validity.valid||reached===!!limitReached(r);
     note.textContent=reached?t('Доступ закроется сразу, так как лимит уже исчерпан.','The limit has already been reached. Saving will close access immediately.'):
      t('По этой ссылке снова можно будет скачивать файлы.','This link will allow downloads again.');
    }
    mode.onchange=()=>{
     editor.disabled=editor.hidden=mode.value!=='edit';
     user.value=r.protected?loginName(r):'';
     password.value='';
     if(warning){warning.hidden=mode.value!=='remove';remove.checked=false}
     update();
    };
    editor.oninput=editor.onchange=update;
    if(remove)remove.onchange=update;
    box.addEventListener('close',()=>{password.value='';options=null});
    field.oninput=update;
    if(auto)auto.onchange=update;
    update();
   });
 }
 async function qr(root,s,r,page=false){
  const box=document.createElement('dialog');
  box.setAttribute('aria-labelledby','pl-qr-title');
  box.innerHTML=`<div class="dialog-head"><h2 id="pl-qr-title">${page?t('QR-код страницы','Page QR code'):t('QR-код ссылки','Link QR code')}</h2></div>
   <p><bdi>${E(r.name)}</bdi> · ${E(r.domain)}</p>
   <p data-pl="qr-status" role="status">${t('Создаю QR-код на роутере…','Generating QR code on the router…')}</p>
   <img class="pl-qr" width="216" alt="${t('QR-код публичной ссылки','Public link QR code')}" hidden>
   <p class="muted small">${r.protected?t('Передайте пароль отдельно. Он не включён в QR-код.','Share the password separately. It is not included in the QR code.'):
    t('Любой, кто отсканирует код, получит доступ по ссылке.','Anyone who scans the code can open this link.')}</p>
   <div class="dialog-actions">${button('close',t('Закрыть','Close'))}</div>`;
  root.append(box);
  const image=$('img',box),status=control(box,'qr-status');
  control(box,'close').onclick=()=>box.close();
  box.onclose=()=>{image.removeAttribute('src');box.remove()};
  box.showModal();
  try{
   const reply=await api('/api/public-link-qr',{id:r.id,revision:s.revision,...(page?{page:true}:{})});
   if(!box.open||!box.isConnected)return;
   if(typeof reply?.svg!=='string'||!reply.svg)throw Error();
   image.src='data:image/svg+xml;charset=utf-8,'+encodeURIComponent(reply.svg);
   await image.decode();
   if(!box.open||!box.isConnected)return;
   status.hidden=true;image.hidden=false;
  }catch(e){
   if(!box.open||!box.isConnected)return;
   status.className='note warn';
   status.textContent=Object.hasOwn(errorText,e.message)?message(e):t('Не удалось создать QR-код. Обновите список ссылок и повторите попытку.','Unable to generate a QR code. Refresh the links and try again.');
  }
 }
 function changeDomain(root,s,r,submit){
  const count=s.links.filter(link=>link.domain===r.domain).length;
  const hint=r.mode==='keendns'&&!unsupportedPort(s)?s.keendns:'';
  const suggested=hint&&domainError(s,r)?hint:r.domain;
  let domain;
  confirm(root,t('Изменить домен','Change domain'),`<p>${t('Текущий адрес','Current address')} · <bdi>${E(r.domain)}</bdi></p>
   <label>${t('Домен HTTPS','HTTPS domain')}<input name="domain" required inputmode="url" maxlength="259" autocapitalize="off" spellcheck="false" aria-describedby="pl-validation" value="${E(suggested)}"></label>
   <div id="pl-validation" role="status" class="dialog-error"></div>
   ${hint?button('fill',t('Подставить домен роутера','Use router domain'),'text-link'):''}
   <p class="note warn"><strong>${t('Ссылок на этом адресе','Links at this address')} · ${count}</strong><br>${t('Домен изменится у всех ссылок на этом адресе. Секретная часть сохранится. Отправьте получателям новые адреса.','The domain will change for all these links. Their secret paths will stay the same. Send recipients the updated links.')}</p>
   <p>${t('Правила прокси останутся без изменений. Проверьте настройку нового домена.','Proxy rules will stay unchanged. Check the new domain’s configuration.')}</p>`,
   ()=>submit({action:'domain',id:r.id,domain}),box=>{
    decorateFields(box);
    const field=$('input',box);
    function validate(){
     domain=normalDomain(field.value);
     const error=domainError(s,{...r,domain});
     $('#pl-validation',box).textContent=error;
     field.setCustomValidity(error);
     control(box,'apply').disabled=!!error||domain===r.domain;
    }
    field.oninput=validate;
    if(hint)control(box,'fill').onclick=()=>{field.value=hint;validate();field.focus()};
    validate();
   });
 }
 async function checkLink(node,s,r,external=false){
  const out=control(node,'result'),check=control(node,'check'),remote=control(node,'external-check');
  if(!node.isConnected||check.disabled||external&&s.externalCheck!==true)return;
  check.disabled=true;if(remote)remote.disabled=true;
  const labels=external?externalText:checkText;
  const prefix=external?t('Из интернета · ','From the internet · '):'';
  out.classList.remove('warn');
  out.hidden=false;out.textContent=external?t('Проверяю через внешний VPS…','Checking from the external VPS…'):t('Проверяю HTTPS с роутера…','Checking HTTPS from the router…');
  try{
   const reply=await api(endpoint,{action:external?'external-check':'check',id:r.id,revision:s.revision});
   if(!node.isConnected)return;
   const result=typeof reply?.result==='string'&&Object.hasOwn(labels,reply.result)?reply.result:external?'unavailable':'other';
   out.classList.toggle('warn',result!=='ok'&&result!=='local');
   out.textContent=prefix+labels[result];
  }catch(e){
   if(!node.isConnected)return;
   out.classList.add('warn');
   out.textContent=prefix+(external&&!Object.hasOwn(errorText,e.message)?externalText.unavailable:message(e));
  }finally{check.disabled=false;if(remote)remote.disabled=false}
 }
 function setupRouter(root,s,r,submit){
  const active=s.links.filter(link=>link.domain===r.domain&&link.active&&(!link.expires||link.expires>Date.now()/1000));
  confirm(root,t('Настроить на роутере','Set up on router'),`<p><bdi>${E(r.domain)}</bdi> → http://${E(backend(s,r))}</p>
    <p class="note warn"><strong>${t('Активных ссылок на этом адресе','Active links at this address')} · ${active.length}</strong><br>${t('Все активные ссылки станут доступны по HTTPS без входа в роутер. Пароли самих ссылок сохранятся.','All active links will be accessible over HTTPS without signing in to the router. Individual link passwords will still apply.')}</p>
    <p>${t('На роутере будет создано постоянное веб-приложение files. Даже после отзыва всех ссылок правило останется. Удалить его можно отдельно в разделе','A permanent files web application will be created on the router. The rule remains after all links are revoked. You can remove it separately under')} ${nativeLink()}.</p>`,
    ()=>submit({action:'setup',id:r.id}));
 }

 async function bind(parent,selection){
  reset();
  const root=$('#public-links',parent);
  if(!root)return;
  const reload=()=>{parent.innerHTML=render();void bind(parent)};
  const replicaManager=()=>session.role==='owner'?`<button type="button" data-replica-manager>${t('Копии на VPS','VPS copies')}</button>`:'';
  let s,working=false;
  function list(){
   reset();
   root.innerHTML=`<div class="section-heading"><h2 id="public-title">${t('Публичные ссылки','Public links')} <span class="pill">${s.links.length}</span></h2>
    <div class="actions">${button('new',t('Создать ссылку','Create link'),'primary')}${button('request',t('Запросить файл','Request file'))}${replicaManager()}${button('reload',t('Обновить','Refresh'))}</div></div>
    <p>${t('Поделитесь файлом или папкой с USB либо запросите до 16 файлов. Нужен HTTPS на роутере или VPS.','Share a USB file or folder, or request up to 16 files. HTTPS is required on the router or VPS.')}</p>
    ${s.externalCheck===true?`<p class="muted small">${t('Для проверки из интернета роутер отправляет на VPS только домен и одноразовый код. Ссылка, пароль и содержимое файла не передаются.','For an internet check, the router sends only the domain and a one-time code to the VPS. The link, password and file contents stay private.')}</p>`:''}
    ${dnsHint(s)}${help(s)}<p class="note warn" role="alert" hidden data-pl="error"></p>
    ${s.links.length?s.links.map((r,i)=>row(s,r,i)).join(''):`<p class="empty">${t('Нет публичных ссылок','No public links')}</p>`}`;
   const close=()=>{list();control(root,'new').focus()};
   control(root,'reload').onclick=reload;
   control(root,'new').onclick=()=>edit(root,s,null,close,submit);
   control(root,'request').onclick=()=>edit(root,s,null,close,submit,{request:true,folder:true});
   for(const node of $$('[data-row]',root)){
    const r=s.links[Number(node.dataset.row)];
    const check=control(node,'check'),domain=control(node,'domain');
    if(check)check.onclick=()=>checkLink(node,s,r);
    const remote=control(node,'external-check');
    if(remote)remote.onclick=()=>checkLink(node,s,r,true);
    const showQR=control(node,'qr'),options=control(node,'options');
    const page=control(node,'page');
    if(page)page.onchange=()=>{
     const out=$('.pl-url',node);out.hidden=true;out.textContent='';
     control(node,'copy').textContent=page.checked?t('Скопировать адрес страницы','Copy page address'):t('Скопировать ссылку','Copy link');
    };
    if(showQR)showQR.onclick=()=>qr(root,s,r,!!page?.checked);
    if(options)options.onclick=()=>settings(root,s,r,submit);
    if(!r.uploadMiB){
     control(node,'delivery').onclick=()=>delivery(root,r,submit);
     control(node,'style').onclick=()=>linkStyle(root,r,submit);
     control(node,'presentation').onclick=()=>presentation(root,r,submit);
     control(node,'transfers').onclick=()=>transfers(root,r,s.revision);
     control(node,'journal').onclick=()=>journal(root,r);
     if(control(node,'people'))control(node,'people').onclick=()=>people(root,r,submit);
    }
    if(domain)domain.onclick=()=>changeDomain(root,s,r,submit);
    const setup=control(node,'setup');
    if(setup)setup.onclick=()=>setupRouter(root,s,r,submit);
    for(const action of ['copy','copy-zip','copy-short']){
     const copy=control(node,action);
     if(!copy)continue;
     copy.onclick=async()=>{
     const out=$('.pl-url',node);
     const address=action==='copy-short'?shortAddress(r,r.style.alias)+(page?.checked?'/page':''):action==='copy-zip'?r.url+'/zip':page?.checked?r.url+'/page':r.url;
     out.hidden=false;out.textContent=address;
     try{
      if(window.isSecureContext&&navigator.clipboard?.writeText)await navigator.clipboard.writeText(address);
      else copySelection(address,out);
      if(node.isConnected){out.hidden=true;out.textContent='';toast(uiText('Адрес скопирован'))}
     }catch{if(node.isConnected)toast(uiText('Не удалось скопировать. Выделите адрес и нажмите Ctrl+C.'),true)}
     };
    }
    const replace=control(node,'replace');
    if(replace)replace.onclick=()=>edit(root,s,r,close,submit);
    control(node,'revoke').onclick=()=>confirm(root,t('Отозвать ссылку','Revoke link'),
     `<p><bdi>${E(r.name)}</bdi> · ${E(r.domain)}</p><p>${r.uploadMiB?t('Приём остановится. Сохранённые файлы останутся на USB.','Uploads will stop. Saved files stay on USB.'):t('Новые скачивания по этой ссылке станут недоступны. Данные останутся на USB.','New downloads using this link will stop. Data stays on USB.')}</p>`,
     ()=>submit({action:'revoke',id:r.id}));
   }
   if(selection?.volume&&selection.path){
    const chosen=selection;
    selection=null;
    edit(root,s,null,close,submit,chosen);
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
    const updated=data.id?next.links.find(v=>v.id===data.id):next.links.find(v=>!s.links.some(old=>old.id===v.id));
    s={...next,keendns:next.keendns||s.keendns};list();
    const secret=data.password||data.access?.password||data.recipient?.password;
    if(secret&&updated?.protected)offerCopy(root,updated,data.recipient?.name||loginName(updated),secret);
    toast({
     recipient:t('Доступ пользователя обновлён.','User access updated.'),
     style:t('Оформление и адрес сохранены.','Appearance and address saved.'),
     presentation:t('Параметры страницы сохранены.','Page settings saved.'),
     delivery:t('Условия публикации сохранены.','Delivery settings saved.'),
     revoke:t('Ссылка отозвана','Link revoked'),
     options:t('Параметры ссылки сохранены.','Link settings saved.'),
     replace:t('Файл заменён. Ссылка сохранена.','File replaced. Link unchanged.'),
     domain:t('Домен изменён. Проверьте новые ссылки.','Domain changed. Check the updated links.'),
     setup:s.externalCheck===true?t('Веб-приложение настроено. Нажмите «Проверить из интернета».','Web application configured. Select “Check from the internet”.'):t('Веб-приложение настроено. Нажмите «Проверить ссылку».','Web application configured. Select “Check link”.'),
     request:t('Запрос создан. Передайте ссылку и пароль отдельно.','Request created. Send the link and password separately.'),
     create:t('Ссылка создана. Проверьте доступ по HTTPS.','Link created. Check HTTPS access.')
    }[data.action]);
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
   root.innerHTML=`<h2 id="public-title">${t('Публичные ссылки','Public links')}</h2><p class="note warn" role="alert">${E(message(e))}</p><div class="actions">${button('reload',t('Повторить','Try again'))}${replicaManager()}</div>`;
   control(root,'reload').onclick=reload;
  }
 }

 function edit(root,s,current,close,submit,selection){
  const request=!!selection?.request;
  const draft={kind:selection?.folder?'folder':'file',volume:selection?.volume||'',path:selection?.path||'',purpose:request?'save':'public'};
  const hosts=[...new Map(s.links.map(r=>[r.domain,r])).values()];
  root.innerHTML=`<h2 id="public-title" tabindex="-1">${request?t('Запросить файл','Request file'):current?t('Заменить файл','Replace file'):t('Новая публичная ссылка','New public link')}</h2>
   <form autocomplete="off">
   ${current?`<p><bdi>${E(current.name)}</bdi> · ${E(current.domain)} · ${accessSummary(current)}</p>
    <p>${t('Выберите новый файл или повторно выберите обновлённый файл. Ссылка, пароль и срок действия сохранятся.','Select a new file or reselect the updated file. The link, password and expiry will stay the same.')}</p>`:`
   ${request?`<p>${receiveWarning}</p><p class="muted small">${t('Используйте отдельную вложенную папку. Роутер сохранит файл со случайным именем и расширением .bin. Проверьте отправителя и содержимое перед открытием.','Select a dedicated subfolder. The router will save the file with a random name and .bin extension. Verify sender and contents before opening.')}</p>`:''}
   <div class="serve-fields" ${request?'hidden':''}>
    <label>${t('Что опубликовать','Share')}<select name="kind">
     <option value="file">${t('Файл','File')}</option>
     <option value="folder" ${selection?.folder?'selected':''}>${t('Папка и её содержимое','Folder and contents')}</option>
    </select></label>
   </div>
   <p class="note warn" data-pl="folder-warning" hidden>${folderWarning} ${t('Выберите отдельную вложенную папку.','Choose a dedicated subfolder.')}</p>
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
     <p class="muted small">${t('Используйте отдельный поддомен и внешний HTTPS-порт роутера, например ','Use a dedicated subdomain and the router’s external HTTPS port, for example ')}<bdi>${E(s.keendns)}</bdi>. ${t('Для скачивания потребуется правило веб-приложения.','Downloads require a web application rule.')}</p></div>`:''}
   </fieldset>
   ${dnsHint(s)}
   <div id="pl-validation" class="dialog-error" role="status"></div>
   <p role="status" data-pl="service" class="muted small"></p>${help(s)}
   <div class="serve-fields">
    ${loginField}
    <label>${request?t('Пароль','Password'):t('Пароль (необязательно)','Password (optional)')}<input type="password" autocomplete="new-password" name="password" maxlength="128" aria-describedby="pl-login-hint pl-credentials-error"></label>
   </div>
   ${secretButtons()}${loginHint}
   <div class="serve-fields">
    <label>${request?t('Дата окончания','Expires'):t('Дата окончания (необязательно)','Expires (optional)')}<input type="datetime-local" name="expires" aria-describedby="pl-help"></label>
   </div>
   <p class="muted small" id="pl-help">${request?t('Передайте логин и пароль отдельно от ссылки. Ссылка действует не более 7 дней. Через VPS нужен HTTPS-прокси с POST на /u/.','Send the username and password separately from the link. The link can last up to 7 days. VPS requires HTTPS proxy support for POST to /u/.'):t('Время местное. Пустая дата означает бессрочный доступ.','Time is local. Leave the date empty for no expiry.')}</p>
   ${request?`${check('uploadBatch',t('Расширенный приём файлов и папок','Advanced file and folder uploads'),t('До 256 файлов по 64 ГиБ. Имена и структура папок сохраняются. Две загрузки одновременно, докачка и уведомления в панели.','Up to 256 files of 64 GiB each. Preserve names and folders, resume two parallel uploads and get panel notifications.'),false)}
   <div class="serve-fields"><label>${t('Максимальный размер, МиБ','Maximum size, MiB')}<input type="number" min="1" max="2048" step="1" name="uploadMiB" value="128" required></label><label>${t('Количество файлов','Number of files')}<input type="number" min="1" max="16" step="1" name="uploadCount" value="1" required></label></div>`:accessFields(s)}`}
   <p class="muted small" data-pl="file-hint">${t('Если файл находится в папке с общим доступом, сначала сохраните его копию в отдельной папке на USB.','If the file is in a shared folder, first copy it to a separate folder on USB.')}</p>
   <div data-pl="picker"></div>
   <p class="note warn" role="alert" hidden data-pl="error"></p>
   <div class="actions"><button type="submit" class="primary" disabled>${t('Проверить','Review')}</button>
    ${button('cancel',t('Отмена','Cancel'))}</div></form>`;
  const form=$('form',root),f=form.elements;
  if(!current)generator(form,f.password);
  decorateFields(form);
  if(!current){
   if(request){
    const localDate=d=>new Date(d.getTime()-d.getTimezoneOffset()*60000).toISOString().slice(0,16);
    f.kind.disabled=true;
    f.expires.required=f.password.required=true;
    f.expires.value=localDate(new Date(Date.now()+86400000));
    f.expires.max=localDate(new Date(Date.now()+7*86400000));
   }
   f.kind.onchange=()=>{
    draft.kind=f.kind.value;draft.path='';draft.volume='';
    dispose=shareUSB.bind(control(root,'picker'),draft,change);
    change();
   };
   const drafts={keendns:unsupportedPort(s)?'':s.keendns||'',vps:''};
   f.domain.value=drafts.keendns;
   f.domain.setAttribute('aria-describedby','pl-validation');
   f.domain.addEventListener('input',()=>{drafts[f.mode.value]=f.domain.value});
   f.mode.onchange=()=>{f.domain.value=drafts[f.mode.value];control(root,'error').hidden=true};
   if(s.keendns)control(root,'fill').onclick=()=>{
    if(f.host.value!==''||f.mode.value!=='keendns')return;
    f.domain.value=drafts.keendns=s.keendns;change();f.domain.focus();
   };
  }
  let dirty=!!selection;
  settingsEditors.set('files',{changed:()=>form.isConnected&&dirty});
  const address=()=>{
   if(f.host.value!=='')return hosts[Number(f.host.value)];
   const mode=f.mode.value;
   return {mode,domain:normalDomain(f.domain.value),port:Number(f.port.value),bind:mode==='vps'?'':f.bind.value,peer:mode==='vps'?f.peer.value:''};
  };
  function update(){
   let ok=!!draft.path;
   if(!current){
    control(root,'folder-warning').hidden=request||draft.kind!=='folder';
    control(root,'file-hint').hidden=draft.kind==='folder';
    const r=address(),vps=r.mode==='vps',saved=f.host.value!=='';
    const fields=control(root,'fields');
    fields.hidden=fields.disabled=saved;
    if(s.keendns)control(root,'suggest').hidden=vps||saved||unsupportedPort(s);
    const hint=control(root,'dns-access');
    if(hint)hint.hidden=vps;
    control(root,'peer').hidden=f.peer.disabled=!vps;
    control(root,'bind').hidden=f.bind.disabled=vps;
    f.peer.required=vps;
    f.domain.placeholder=vps?'files.example.org':'files.router.example:8443';
    const missing=vps&&!s.ip;
    const used=r.port===8092||r.port===Number(data?.config?.port);
    control(root,'service').textContent=missing?t('Для VPS требуется подключение к Tailscale.','Connect to Tailscale to use a VPS.'):
     used?t('Порт панели занят. Укажите отдельный порт.','Management port in use. Choose a separate port.'):
     `${modeName(r.mode)} → http://${backend(s,r)}${vps&&r.peer?' · VPS '+r.peer:''}`;
    validateCredentials(form,f.username,f.password);
    const invalid=domainError(s,r);
    f.domain.setCustomValidity(saved?'':invalid);
    $('#pl-validation',form).textContent=r.domain&&invalid?saved?invalid+' '+t('Измените домен в списке ссылок или выберите новый адрес.','Change the domain in the links list or choose a new address.'):invalid:'';
    if(request){
     f.uploadMiB.max=f.uploadBatch.checked?'65536':'2048';
     f.uploadCount.max=f.uploadBatch.checked?'256':'16';
    }
    ok=ok&&!missing&&!used&&!invalid&&(request?f.password.validity.valid&&f.expires.validity.valid&&f.uploadMiB.validity.valid&&f.uploadCount.validity.valid:f.limit.validity.valid);
   }
   $('[type=submit]',form).disabled=!ok;
  }
  function change(){dirty=true;update()}
  form.addEventListener('change',change);
  form.addEventListener('input',change);
  control(root,'cancel').onclick=close;
  dispose=shareUSB.bind(control(root,'picker'),draft,change);
  update();$('#public-title',root).focus();
  form.onsubmit=e=>{
   e.preventDefault();
   update();
   if($('[type=submit]',form).disabled||!form.reportValidity())return;
   const file={volume:draft.volume,path:draft.path};
   if(current){
    confirm(root,t('Заменить файл','Replace file'),`<p>${E(current.domain)} · ${accessSummary(current)}</p><p><bdi>${E(current.path)}</bdi> → <bdi>${E(file.path)}</bdi></p>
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
   const credentials={password:f.password.value};
   if(credentials.password&&f.username.value)credentials.username=f.username.value;
   const summary=accessSummary({protected:!!credentials.password,username:credentials.username});
   if(request){
    const uploadMiB=Number(f.uploadMiB.value),count=Number(f.uploadCount.value);
    const payload={action:'request',...file,mode,domain,port,bind:mode==='vps'?'':bind,peer:mode==='vps'?peer:'',...credentials,expires,uploadMiB};
    if(count>1)payload.uploadCount=count;
    if(f.uploadBatch.checked)payload.uploadBatch=true;
    confirm(root,t('Разрешить приём','Allow upload'),`<p><bdi>${E(file.path)}</bdi> · ${E(domain)} · ${modeName(mode)}</p>
     <p>${count===1?t('Один файл до','One file up to'):count+t(' файлов, каждый до',' files, each up to')} ${E(uploadMiB)} ${t('МиБ','MiB')} · ${date(expires)}</p><p>${summary}</p>
     ${payload.uploadBatch?`<p>${t('Имена файлов и папок выбирает отправитель. Панель сохранит их в новой папке и уведомит о поступлении. Существующие файлы останутся на месте.','The sender chooses the names. The panel saves them in a dedicated folder and notifies you. Existing files are never replaced.')}</p>`:''}
     <p class="note warn">${receiveWarning} ${t('Доступ откроется через интернет по ссылке и паролю.','Anyone on the internet with the link and password can upload.')}</p>`,()=>submit(payload));
    return;
   }
   const folder=draft.kind==='folder',limit=Number(f.limit.value),autoCheck=!!f.autoCheck?.checked;
   const payload={action:'create',...file,mode,domain,port,bind:mode==='vps'?'':bind,peer:mode==='vps'?peer:'',...credentials,expires,folder,limit,autoCheck};
   confirm(root,t('Опубликовать','Publish'),`<p><bdi>${E(file.path)}</bdi></p>
    <p>${modeName(mode)} · ${E(domain)} → http://${E(backend(s,payload))}${mode==='vps'?` · VPS ${E(peer)}`:''}</p>
    <p>${summary} · ${date(expires)}</p>
    <p>${limit?t('Лимит скачиваний','Download limit')+' · '+limit:t('Без лимита скачиваний','Unlimited downloads')}${autoCheck?' · '+t('Автопроверка каждый час','Hourly checks'):''}</p>
    <p class="note warn">${folder?`<strong>${folderWarning}</strong><br>`:''}${t('При настроенном прокси доступ по ссылке откроется сразу, без VPN. Проверьте адрес и условия доступа.','If the proxy is configured, the link will work immediately without a VPN. Check the address and access settings.')}</p>`,
    ()=>submit(payload));
  };
 }
 let seenInbox=null;
 function incoming(value){
  if(session.role==='viewer'||!value?.id||!Number.isSafeInteger(value.count)||value.count<1)return;
  if(seenInbox===null){
   try{seenInbox=JSON.parse(sessionStorage.getItem('tsk-last-inbox'))}catch{}
  }
  if(seenInbox?.id===value.id)return;
  const count=seenInbox&&seenInbox.count<value.count?value.count-seenInbox.count:value.count;
  seenInbox={id:value.id,count:value.count};
  try{sessionStorage.setItem('tsk-last-inbox',JSON.stringify(seenInbox))}catch{}
  toast(t('Файлы → Публичные ссылки. Получено файлов · ','Files → Public links. Files received · ')+count);
 }
 return {render,reset,bind,incoming,editors:{settings,presentation,people,delivery}};
})();
