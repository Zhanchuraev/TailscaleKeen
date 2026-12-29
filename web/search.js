'use strict';

// Index only fixed destinations. Never send queries or index user / network data.
function initSettingsSearch(){
 const dialog=$('#settings-search'),input=$('#settings-search-input'),list=$('#settings-search-results');
 const open=$('#settings-search-open'),close=$('#settings-search-close'),status=$('#settings-search-status');
 const normalize=text=>text.toLowerCase().replace(/ё/g,'е').replace(/[^\p{L}\p{N}]+/gu,' ').trim();
 // First six are shortcuts when the query is empty. Optional controls may be
 // unavailable in the current client; the page heading is always a safe fallback.
 const entries=[
  ['routes','#dns-form','DNS и доступ','magicdns accept dns днс'],
  ['exit','#exit-chooser','Выход через другое устройство','vpn выбрать',['exit node','выходной узел']],
  ['lan-access','#lan-access-form','Доступ устройств','lan сегменты клиенты правила политики access policies'],
  ['serve','[data-serve-tab="router"]','Порты и сервисы','tailscale serve services проброс портов http https tcp nginx'],
  ['system','#account-form','Учётная запись панели','пароль пароля смена логин пользователь password user login reset'],
  ['system','#panel-update-heading-card','Обновление панели','версия webui update version tailscalekeen'],
  ['serve','[data-serve-tab="lan"]','Устройства LAN','нас nas synology plex camera home assistant камера регистратор локальные сервисы проброс порта lan devices port forwarding'],
  ['serve','[data-serve-tab="domains"]','Домены и nginx','nginx reverse proxy виртуальный хост доменное имя сертификат vhost'],
  ['serve','[data-serve-tab="shares"]','Файлы и сайты','папки usb публикация файлов сайт index html files folders'],
  ['serve','[data-serve-tab="proxies"]','Прокси','socks5 proxy http connect прокси'],
  ['serve','[data-serve-tab="funnel"]','Публичная ссылка Funnel','funnel публикация интернет https публичная ссылка'],
  ['serve','[data-serve-tab="catalog"]','Каталог сети','сетевые приложения список служб сервисы каталог network services'],
  ['serve','[data-serve-tab="backups"]','Копии правил','serve services backup export import резервная копия импорт экспорт конфигураций сервисов'],
  ['system','#client-updates','Обновление клиента','версия tailscale version update клиент'],
  ['system','#panel-port-form','Порт панели','смена порт доступа webui port'],
  ['system','#connect-form','Подключение к сети','login server headscale сервер управления подключить авторизация регистрация ключ'],
  ['system','[name=hostname]','Имя устройства','hostname rename имя роутера'],
  ['system','[name=netfilter]','Интеграция firewall','netfilter iptables брандмауэр межсетевой экран'],
  ['system','[name=ssh]','Tailscale SSH','терминал'],
  ['system','[name=webclient]','Встроенный веб-клиент','web client webclient'],
  ['system','#purge-plan','Полное удаление','purge uninstall удалить клиент панель'],
  ['admin','h1','Управление сетью','headscale tailscale сохранить запомнить забыть токен save remember forget сервер api токен ключ администратора регистрация устройства пользователи удалить пользователя изменить имя почту теги срок действия одобрение маршрутов token admin edit delete users devices tags expire approve routes exit node'],
  ['profiles','h1','Профили подключения','headscale переключение сети profile switch account'],
  ['routes','#routes-form','Маршруты подсетей','advertise routes subnet опубликовать раздача подсети маршрутов'],
  ['routes','[name=accept_routes]','Принимать маршруты','accept routes приём маршрутов других устройств'],
  ['publish','h1','Публикация маршрутов','advertise routes публикация публичные домены список ipv4 опубликовать'],
  ['publish','#pub-dns','Маршруты DNS','списки доменов domains lists правила политика dns fqdn адреса'],
  ['publish','#public-routes','Раздавать маршруты','точные домены ip sites domains manually внешние адреса подсети'],
  ['publish','#route-receive','Принимать внешние маршруты','источник приём группы устройств исключения source receive external routes groups exceptions', ['прием маршрутов','прием','receive']],
  ['publish','#egress-section','Выход для внешних адресов','провайдер policy выход публичных маршрутов'],
  ['routes','[name=snat]','SNAT для маршрутов подсетей','masquerade nat подмена адреса'],
  ['routes','[name=stateful]','Фильтрация перенаправленных соединений','stateful filtering'],
  ['routes','[name=shields_up]','Блокировать входящие подключения','shields up блокировка'],
  ['routing','h1','Карта маршрутов','подсети конфликты пересечения routes subnets conflicts'],
  ['exit','#exit-failover','Резервный выход','exit node backup failover интернет проверка переключение резервный узел check internet'],
  ['exit','#device-egress-toggle','Выход для устройств','exit node lan устройства клиенты политика подключений через tailscale policies router clients mac'],
  ['exit','#site-routes-toggle','Маршруты сайтов','app connector dns fqdn domains sites exit node домены сайты маршрутизация по именам'],
  ['exit','#advertise-form','Этот роутер — Exit node','раздача раздавать интернет выходной узел advertise'],
  ['exit','[name=allow_lan]','Доступ к своей LAN при использовании внешнего Exit node','allow lan локальная сеть'],
  ['exit','#egress-section','Через что раздавать интернет','egress политика провайдер rules правила'],
  ['peers','#router-clients-tab','Клиенты роутера','пробуждение по сети wake on lan wake-on-lan wol разбудить компьютер включить пк lan mac локальные устройства router clients'],
  ['peers','#peer-search','Клиенты','устройства peers devices ip адреса'],
  ['fleet','[data-fleet-tab="routers"]','Мои роутеры','другие роутеры все панели сравнение маршрутов конфликты нагрузка температура temperature routers fleet'],
  ['fleet','[data-fleet-tab="routers"]','Скорость между роутерами','проверка замер измерить speed test throughput iperf',['скорость между роутерами','speed test']],
  ['fleet','[data-fleet-tab="access"]','Доступ к роутеру','разрешения роутеры управление пробуждение права файлы usb сервисы порты wake router access'],
  ['fleet','[data-fleet-tab="journal"]','Журнал роутеров','события доступность предупреждения управление router journal events'],
  ['fleet','[data-fleet-tab="batch"]','Групповая настройка','роутеры dns snat маршруты фильтрация group settings batch'],
  ['fleet','[data-fleet-tab="updates"]','Обновление роутеров','расписание очередь автоматическое обновление откат история обновлений fleet updates schedule history'],
  ['cloud','h1','Облако','личное домашнее облако пользователи логин пароль квота синхронизация файлы usb vps sftpgo cloud sync users password'],
  ['files','[data-file-tab="usb"]','Файловый менеджер','usb накопитель создать папку загрузить скачать переместить переименовать file manager upload download move rename folder'],
  ['files','[data-file-tab="taildrive"]','Сетевой диск','taildrive webdav общие папки usb network drive'],
  ['files','[data-file-tab="public"]','Публичные ссылки','keendns crazedns vps usb скачивание файла по ссылке download link'],
  ['files','#drop-title','Входящие','taildrop папка файлы получить download inbox'],
  ['files','#drop-send-title','Отправить файл','taildrop передача файлов send upload'],
  ['native','h1','Подключение Keenetic','opkgtun opkgtun0 туннель tunnel интерфейс netcraze'],
  ['awg','h1','AmneziaWG','awg 3.1 wireguard профиль'],
  ['fleet','[data-fleet-tab="performance"]','Производительность','сравнение доступность загрузка температура роутеры cpu ram performance задержка latency'],
  ['monitor','[data-mon="history"]','История ресурсов','графики график память процессор температура измерения задержка джиттер потери архив history charts cpu ram archive performance'],
  ['monitor','[data-mon="checks"]','Проверки доступности','тесты проверка хостов серверов ping probes servers'],
  ['monitor','[data-mon="ha"]','Резерв подсетей','резервные маршрутизаторы переключение основной router ha subnet failover redundancy'],
  ['monitor','[data-mon="path"]','Диагностика пути','mtu dns проверка потерь скорость фильтрация adguard packet loss throughput'],
  ['monitor','[data-mon="relay"]','Peer Relay','ретранслятор порт udp разрешения транзит relay server'],
  ['monitor','[data-mon="events"]','События сети','журнал сбои оповещения предупреждения alerts failures'],
  ['monitor','[data-mon="recovery"]','Восстановление','автовосстановление перезапуск маршрутов dns температура automatic recovery restart alerts'],
  ['monitor','h1','Состояние сети','мониторинг задержка потери доступность latency loss'],
  ['overview','#dashboard-edit','Настройка монитора','блоки виджеты плитки переместить порядок скрыть перетащить dashboard layout customize tiles widgets reorder'],
  ['overview','h1','Системный монитор','обзор статус трафик скорость температура датчик cpu soc temperature traffic status dashboard'],
  ['topology','#page-title','Карта сети','устройства связь скорость задержка топология network topology map connections devices speed ping direct derp peer relay'],
  ['path-choice','#page-title','Приоритет сетей','конфликты подсетей пути приоритеты zerotier overlaps network priority'],
  ['automation','#page-title','Автоматизация','расписание уведомления сценарии автоматизация резервирование schedule backup automation notification'],
  ['publish','#route-sync > summary','Обмен списками и импорт по ссылке','синхронизация маршруты синхронизировать импорт url import sync lists'],
  ['backups','[data-scheduled] summary','Копирование на VPS по расписанию','webdav автоматическая копия backup vps schedule'],
  ['diagnostics','#insight-site','Ответ сайта HTTPS','сайт скорость задержка соединение DNS TLS https site latency website'],
  ['diagnostics','#insight-refresh','История сетевых правил','изменение конфликты журнал температура график netfilter history temperature firewall'],
  ['diagnostics','#traffic-destination','Проверка маршрута','адрес устройство интернет выход политика tcp udp traffic path route destination'],
  ['diagnostics','#coexist-check','Центр устранения проблем','конфликты службы проверка совместимость diagnostics conflicts xkeen xray zerotier hydraroute neofit adguard dns netfilter'],
  ['diagnostics','#ping-form','Проверка устройства','ping пинг связь'],
  ['diagnostics','[data-diag=netcheck]','Соединение и DERP','netcheck nat udp relay ретранслятор'],
  ['diagnostics','[data-diag=routes]','Правила маршрутизации','таблица маршрутов rules routing'],
  ['diagnostics','#client-dns','Проверка DNS','magicdns resolver диагностика'],
  ['diagnostics','#check-health','Состояние панели и клиента','отчёт диагностика health report'],
  ['diagnostics','#policy-hook','Обновление правил сети','обработчик 95 исправить восстановить откат задержки netfilter s07 restart exit node policy hook repair restore'],
  ['logs','#log-kind','Журналы','лог логи события ошибки audit logs events'],
  ['backups','h1','Резервные копии','импорт экспорт восстановить восстановление бэкап backup restore import export'],
  ['appearance','#theme-mode','Настройки интерфейса','цвет оформление тема тёмная светлая язык перезагрузка роутера консоль журнал dark light theme language reboot restart rci cli']
 ].map(([page,selector,ru,keywords,aliases=[]])=>{
  const label=uiText(ru),section=pages[page]||uiText('Настройки интерфейса');
  const title=normalize([ru,label,enMessages[ru],...aliases].join(' '));
  return {page,selector,label,section,title,aliases,terms:normalize(title+' '+section+' '+keywords)};
 });
 // Retry an empty result with the other keyboard layout, locally only.
 const latin="qwertyuiop[]asdfghjkl;'zxcvbnm,.",cyrillic="йцукенгшщзхъфывапролджэячсмитьбю";
 function switchLayout(text){
  return Array.from(text.toLowerCase(),ch=>cyrillic[latin.indexOf(ch)]||latin[cyrillic.indexOf(ch)]||ch).join('');
 }
 function ranked(query){
  const words=query.split(' ');
  function score(item){
   if(normalize(item.label)===query||item.aliases.includes(query))return 0;
   if(item.title.includes(query))return 1;
   if(words.every(w=>item.title.includes(w)))return 2;
   if((' '+item.terms+' ').includes(' '+query+' '))return 3;
   return 4;
  }
  return entries.filter(item=>(item.page!=='cloud'||session?.role==='owner')&&(session?.role==='owner'||!['#route-sync > summary','[data-scheduled] summary'].includes(item.selector))&&words.every(w=>item.terms.includes(w))).sort((a,b)=>score(a)-score(b));
 }
 let matches=[],active=-1,pending=null;
 function select(i){
  if(!matches.length)return;
  if(active>=0)list.children[active].setAttribute('aria-selected','false');
  active=(i+matches.length)%matches.length;
  const row=list.children[active];
  row.setAttribute('aria-selected','true');
  input.setAttribute('aria-activedescendant',row.id);
  row.scrollIntoView({block:'nearest'});
 }
 function update(){
  const q=normalize(input.value);
  matches=q?ranked(q):entries.slice(0,6);
  const retry=!matches.length&&q.length>=3?normalize(switchLayout(input.value)):'';
  if(retry&&retry!==q)matches=ranked(retry);
  active=-1;
  input.removeAttribute('aria-activedescendant');
  status.textContent=!q?uiText("Популярные настройки"):matches.length?uiText("Найдено настроек")+' · '+matches.length:uiText("Ничего не найдено. Попробуйте другое название.");
  if(retry&&matches.length)status.textContent+=(panelLanguage==='en'?' · Other keyboard layout':' · В другой раскладке');
  list.replaceChildren(...matches.map((item,i)=>{
   const row=document.createElement('button');
   row.id='search-item-'+i;
   row.type='button';
   row.tabIndex=-1;
   row.setAttribute('role','option');
   row.setAttribute('aria-selected','false');
   row.dataset.page=item.page;
   row.innerHTML='<span>'+E(item.label)+'</span>'+(item.section===item.label?'':'<small>'+E(item.section)+'</small>')+icon('arrow');
   row.onclick=()=>choose(item);
   return row;
  }));
  list.scrollTop=0;
  select(0);
 }
 function focusTarget(item){
  if(item.page==='publish')publicationPanel.focus(item.selector);
  if(item.page==='files')$(item.selector.startsWith('[data-file-tab=')?item.selector:'[data-file-tab="taildrop"]')?.click();
  if(item.page==='monitor'&&item.selector.startsWith('[data-mon='))$(item.selector)?.click();
  if(item.page==='fleet')$(item.selector)?.click();
  if(item.page==='serve')$(item.selector)?.click();
  if(item.page==='peers'&&item.selector==='#router-clients-tab')$('#router-clients-tab')?.click();
  if(item.page==='peers'&&item.selector==='#peer-search')$('#tailscale-clients-tab')?.click();
  const main=$('#main'),target=$(item.selector,main)||$('h1',main)||main;
  if(target.matches('#route-sync > summary,[data-scheduled] summary'))target.parentElement.open=true;
  const block=target.closest('label,.node-choice')||target;
  if(!block.matches('button,input,select,textarea,a[href],[tabindex]'))block.tabIndex=-1;
  block.focus({preventScroll:true});
  block.scrollIntoView({block:'center'});
  block.classList.add('search-target');
  setTimeout(()=>block.classList.remove('search-target'),2000);
 }
 function choose(item){
  if(!item||!session.authenticated||!data)return;
  dialog.close();
  if(item.page==='appearance'){$('#theme').click();return}
  if(item.page===page){focusTarget(item);return}
  // Use the ordinary hashchange handler, including its unsaved changes prompt.
  pending=item;
  location.hash=item.page;
 }
 function show(){
  if(!session.authenticated||!data||$('#app').hidden||$('dialog[open]'))return;
  mobileMenu(false);
  input.value='';
  dialog.showModal();
  update();
  input.focus();
 }
 open.innerHTML=icon('search');
 close.innerHTML=icon('close');
 open.onclick=show;
 close.onclick=()=>dialog.close();
 dialog.onclose=()=>{
  if(dialog.open)return;
  input.value='';
  input.removeAttribute('aria-activedescendant');
  list.replaceChildren();
  status.textContent='';
 };
 input.oninput=update;
 input.onkeydown=e=>{
  if(e.isComposing)return;
  if(e.key==='ArrowDown'||e.key==='ArrowUp'){
   e.preventDefault();select(active+(e.key==='ArrowDown'?1:-1));
  }else if(e.key==='PageUp'||e.key==='PageDown'){
   e.preventDefault();
   const step=Math.max(1,Math.floor(list.clientHeight/(list.firstElementChild?.offsetHeight||48)));
   select(Math.max(0,Math.min(matches.length-1,active+(e.key==='PageUp'?-step:step))));
  }else if(e.key==='Enter'){e.preventDefault();choose(matches[active])}
 };
 document.addEventListener('keydown',e=>{
  if(!(e.ctrlKey||e.metaKey)||e.altKey||e.shiftKey||e.repeat||e.code!=='KeyK')return;
  if(e.target.isContentEditable||e.target.closest('input,textarea,select')||$('dialog[open]')||!session.authenticated||!data)return;
  e.preventDefault();show();
 });
 return {focusTarget,choose,takeTarget(){const item=pending;pending=null;return item}};
}
