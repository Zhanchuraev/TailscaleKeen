'use strict';

// Only the order and visibility of the tiles belong to the browser. Session,
// client and router data always come from the normal dashboard response.
const systemDashboard = (() => {
 const t = (ru, en) => panelLanguage === 'en' ? en : ru;
 const titles = {
  traffic: t('Трафик Tailscale', 'Tailscale traffic'),
  router: uiText('Состояние роутера'),
  connection: t('Подключение Tailscale', 'Tailscale connection'),
  jobs: uiText('Последние операции'),
  clients: uiText('Клиенты в сети')
 };
 const ids = Object.keys(titles);
 const defaults = () => ({order: ids.slice(), hidden: []});
 const grip = '<svg aria-hidden="true" width="12" height="18" viewBox="0 0 12 18" fill="currentColor">' +
  [3,9,15].map(y => `<circle cx="3" cy="${y}" r="1.8"/><circle cx="9" cy="${y}" r="1.8"/>`).join('') + '</svg>';
 const sliders = '<svg aria-hidden="true" class="icon" viewBox="0 0 24 24"><path d="M3 7h3m5 0h10M3 17h10m5 0h3"/><circle cx="8.5" cy="7" r="2.5"/><circle cx="15.5" cy="17" r="2.5"/></svg>';
 let key = '', layout, drag;

 function readLayout() {
  let obj;
  try { obj = JSON.parse(localStorage.getItem(key)); } catch {}
  if (!Array.isArray(obj?.order) || !Array.isArray(obj.hidden)) return defaults();
  const order = [...new Set(obj.order.filter(id => ids.includes(id)).concat(ids))];
  const hidden = ids.filter(id => obj.hidden.includes(id));
  return hidden.length === ids.length ? defaults() : {order, hidden};
 }
 function save(next) {
  layout = next;
  try { localStorage.setItem(key, JSON.stringify(next)); }
  catch {
   toast(t('Раскладка сохранена только до перезагрузки страницы.',
           'Layout saved only until you reload this page.'), true);
  }
 }
 function visible() { return layout.order.filter(id => !layout.hidden.includes(id)); }
 function gripButton(id) {
  const hint = t('Перетащить или настроить', 'Drag or customize') + ' · ' + titles[id];
  return `<button type="button" class="icon-button dash-grip" title="${E(hint)}" aria-label="${E(hint)}"
   aria-haspopup="dialog" aria-keyshortcuts="Alt+ArrowUp Alt+ArrowDown">${grip}</button>`;
 }
 function tile(id, body, link = '') {
  return `<section class="surface dash-card" data-card="${id}" aria-labelledby="dash-title-${id}">
   <div class="section-heading"><h2 id="dash-title-${id}">${E(titles[id])}</h2>${link}${gripButton(id)}</div>
   ${body}</section>`;
 }
 function cards() {
  const s = data.tailscale, p = s.prefs, own = s.self, exit = selectedExit();
  const online = s.peers.filter(n => n.Online);
  return {
   traffic: () => tile('traffic', `<div class="network-head">
    <div class="identity">${E(own.HostName || p.Hostname || uiText('Роутер'))}
     <small>${E(own.DNSName || uiText('Узел Keenetic / Netcraze'))}</small></div>
    <span id="overview-state" class="status-badge ${s.backend_state === 'Running' && s.online ? 'good' : 'warn'}">${E(connectionLabel(s))}</span>
    </div>${trafficView()}
    <div class="stat-row"><a href="#peers"><strong>${online.length}<span> / ${s.peers.length}</span></strong><span>${uiText('Устройств в сети')}</span></a>
    <div><strong>${bytes(data.metrics?.rx_bytes)}</strong><span>${uiText('Получено')}</span></div>
    <div><strong>${bytes(data.metrics?.tx_bytes)}</strong><span>${uiText('Отправлено')}</span></div></div>`),
   router: () => tile('router', pairs([
    [uiText('Работает'), E(duration(data.system.uptime))],
    [t('Температура','Temperature'), `<span id="overview-thermal">${E(thermalReading(data.system.thermal))}</span>`],
    [uiText('Интерфейс'), E(data.config.tun)],
    [uiText('Архитектура'), E(data.system.architecture)],
    [uiText('Подсети'), `<a href="#routing">${(p.AdvertiseRoutes || []).filter(x => !x.endsWith('/0')).length} · ${uiText('Карта маршрутов')}</a>`],
    [uiText('Выход через роутер'), s.exit_advertised ? uiText('Объявлен в сети') : uiText('Выключен')]
   ]) + `<p class="muted small">${uiText('Одобрение маршрутов и Exit node задаётся на сервере вашей сети.')}</p>
     <a href="#native">${uiText('Подключение в Keenetic')}</a>`, `<a href="#fleet">${uiText('Мои роутеры')}</a>`),
   connection: () => tile('connection', pairs([
    [uiText('Сервер управления'), E(p.ControlURL || '—')],
    [uiText('Выходной узел'), `<a href="#exit">${exit ? E(exit.HostName) : uiText('Не используется')}</a>`],
    [t('Адрес IPv4', 'IPv4 address'), E((own.TailscaleIPs || []).find(x => !x.includes(':')) || '—')],
    [uiText('Адрес IPv6'), E((own.TailscaleIPs || []).find(x => x.includes(':')) || '—')],
    [uiText('Версия клиента'), E(data.client_channel === 'awg' ? 'Tailscale-AWG ' + (data.client_release || uiText('Не проверен')) : s.version.split('-')[0] || uiText('Не установлен'))]
   ]), `<a href="#profiles">${pages.profiles}</a>`),
   jobs: () => tile('jobs', `<ul class="job-list">${jobRows()}</ul>`, `<a href="#logs">${uiText('Журналы')}</a>`),
   clients: () => tile('clients', peerTable(online.slice(0, 5), true), `<a href="#peers">${uiText('Все клиенты')}</a>`)
  };
 }

 function view() {
  const current = 'ts-panel-dashboard-v1:' + (session.user || '');
  if (key !== current) { key = current; layout = readLayout(); }
  const running = data.tailscale.backend_state === 'Running';
  const actions = `<button type="button" id="dashboard-edit" aria-haspopup="dialog">${sliders}${t('Настроить', 'Customize')}</button>
   <button data-action="${running ? 'disconnect' : 'resume'}">${running ? uiText('Отключить') : uiText('Подключить')}</button>
   <button data-action="restart" class="quiet">${uiText('Перезапустить')}</button>`;
  const refresh = uiText('Обновить данные');
  const blocks = cards();
  return intro(uiText('Системный монитор'), '', actions,
   `<button type="button" id="refresh" class="icon-button" aria-label="${refresh}" title="${refresh}">${icon('refresh')}</button>`) +
   networkAdmin.accessNotice(true) + health() + authLink() + policyHook.notice() +
   `<div id="update-notices" aria-live="polite">${updateNoticeRows()}</div>${panelMonitor.summary()}
    <nav class="dash-shortcuts" aria-label="${t('Быстрые действия','Quick actions')}">${['fleet','publish','diagnostics','backups'].map(id=>'<a href="#'+id+'">'+E(pages[id])+'</a>').join('')}</nav>
    <div class="dash-grid">${visible().map(id => blocks[id]()).join('')}</div>
    <dialog id="dashboard-layout" aria-labelledby="dashboard-layout-title"></dialog>`;
 }

 function move(array, id, target) {
  const result = array.slice();
  result.splice(target, 0, ...result.splice(array.indexOf(id), 1));
  return result;
 }
 function position(order, id) {
  return titles[id] + ' · ' + (order.indexOf(id) + 1) + t(' из ', ' of ') + order.length;
 }
 function reorder(id, target, focus) {
  const order = visible();
  if (target < 0 || target >= order.length || target === order.indexOf(id)) return;
  const updated = move(order, id, target);
  // Hidden tiles retain their positions when the user drags a visible tile.
  let index = 0;
  save({...layout, order: layout.order.map(k => layout.hidden.includes(k) ? k : updated[index++])});
  const grid = $('.dash-grid');
  const card = $(`[data-card="${id}"]`, grid);
  if (target === 0) grid.prepend(card);
  else $(`[data-card="${updated[target - 1]}"]`, grid).after(card);
  sizeCards(grid);
  if (focus) $('.dash-grip', card).focus();
  toast(position(updated, id));
 }

 function customize(id) {
  const dialog = $('#dashboard-layout');
  let draft = {order: layout.order.slice(), hidden: layout.hidden.slice()};
  dialog.innerHTML = `<div class="dialog-head"><h2 id="dashboard-layout-title">${uiText('Настройка монитора')}</h2>
   <button type="button" class="icon-button" data-dismiss aria-label="${uiText('Закрыть')}">×</button></div>
   <p>${t('Выберите блоки и задайте их порядок. На мониторе блоки можно перетаскивать за точки.',
          'Choose which tiles to show and in what order. Drag the dotted handles on the monitor to move tiles.')}</p>
   <ol class="dash-list"></ol>
   <p class="dash-info muted small">${t('Раскладка сохраняется в этом браузере.', 'Your layout is saved in this browser.')}</p>
   <p role="status" class="dash-message"></p>
   <div class="dialog-actions">
    <button type="button" class="primary" data-save>${uiText('Сохранить')}</button>
    <button type="button" data-dismiss>${uiText('Отмена')}</button>
    <button type="button" class="quiet" data-defaults>${t('По умолчанию','Restore defaults')}</button>
   </div>`;
  const list = $('.dash-list', dialog), submit = $('[data-save]', dialog), message = $('.dash-message', dialog);
  function update(text = '') {
   submit.disabled = draft.hidden.length === ids.length;
   message.textContent = submit.disabled ? t('Оставьте хотя бы один блок.', 'Keep at least one tile visible.') : text;
   message.classList.toggle('error', submit.disabled);
  }
  function draw() {
   list.innerHTML = draft.order.map((name, i) => {
    const arrow = (step, label, path, disabled) => `<button type="button" class="icon-button" data-step="${step}"
      aria-label="${E(label + ' · ' + titles[name])}" ${disabled ? 'disabled' : ''}>
      <svg class="icon" viewBox="0 0 24 24" aria-hidden="true"><path d="${path}"/></svg></button>`;
    return `<li data-tile="${name}"><label><input type="checkbox" ${draft.hidden.includes(name) ? '' : 'checked'}>${E(titles[name])}</label>
      ${arrow(-1, t('Выше','Move up'), 'm6 15 6-6 6 6', i === 0)}
      ${arrow(1, t('Ниже','Move down'), 'm6 9 6 6 6-6', i === ids.length - 1)}</li>`;
   }).join('');
  }
  list.onchange = event => {
   const input = event.target, tile = input.closest('li').dataset.tile;
   draft.hidden = draft.hidden.filter(item => item !== tile);
   if (!input.checked) draft.hidden.push(tile);
   update();
  };
  list.onclick = event => {
   const button = event.target.closest('button');
   if (!button || button.disabled) return;
   const name = button.closest('li').dataset.tile, step = Number(button.dataset.step);
   draft.order = move(draft.order, name, draft.order.indexOf(name) + step);
   draw();
   const row = $(`[data-tile="${name}"]`, list);
   ($(`[data-step="${step}"]:enabled`, row) || $('input', row)).focus();
   update(position(draft.order, name));
  };
  $('[data-defaults]', dialog).onclick = () => {
   draft = defaults();
   draw();
   update(t('Исходная раскладка. Нажмите «Сохранить», чтобы применить.', 'Default layout. Select Save to apply.'));
  };
  for (const button of $$('[data-dismiss]', dialog)) button.onclick = () => dialog.close();
  submit.onclick = () => {
   if (submit.disabled || !dialog.open) return;
   save(draft);
   dialog.close();
   render();
   $('#dashboard-edit')?.focus({preventScroll:true});
  };
  draw();
  dialog.showModal();
  $(`[data-tile="${id || draft.order[0]}"] input`, list).focus();
 }

 // Lay out consecutive pairs in reading order. A table always has a full
 // row, and an unpaired tile before the table or the end fills its row.
 function sizeCards(grid) {
  let pending;
  for (const card of grid.children) {
   const wide = card.dataset.card === 'clients';
   card.classList.toggle('dash-wide', wide);
   if (wide && pending) pending.classList.add('dash-wide');
   pending = wide || pending ? null : card;
  }
  pending?.classList.add('dash-wide');
 }

 // Capture only the dotted handle. A touch elsewhere scrolls the page.
 function frame() {
  const d = drag;
  if (!d || !d.marker) return;
  if (!d.card.isConnected) { cancel(); return; }
  const {x, y} = d;
  d.marker.style.transform = `translate(${Math.min(Math.max(8, x + 12), innerWidth - d.marker.offsetWidth - 8)}px,${Math.max(66, y - 46)}px)`;
  const target = document.elementFromPoint(x, y)?.closest('.dash-card');
  if (target !== d.target) {
   d.target?.classList.remove('dash-drop');
   d.target = target;
   if (target !== d.card) target?.classList.add('dash-drop');
  }
  const delta = y < 112 ? -10 : y > innerHeight - 55 ? 10 : 0;
  d.frame = null;
  if (delta && y >= 0 && y <= innerHeight) {
   const before = window.scrollY;
   window.scrollBy(0, delta);
   if (window.scrollY !== before) d.frame = requestAnimationFrame(frame);
  }
 }
 function cancel() {
  if (!drag) return;
  const d = drag;
  drag = null;
  cancelAnimationFrame(d.frame);
  d.marker?.remove();
  d.card.classList.remove('dash-source');
  d.target?.classList.remove('dash-drop');
  if (d.button.hasPointerCapture(d.pointer)) d.button.releasePointerCapture(d.pointer);
 }
 function bindHandle(button) {
  const card = button.closest('[data-card]'), id = card.dataset.card;
  let ignoreClick = false;
  button.onkeydown = event => {
   if (!event.altKey || !['ArrowUp','ArrowDown'].includes(event.key)) return;
   event.preventDefault();
   reorder(id, visible().indexOf(id) + (event.key === 'ArrowUp' ? -1 : 1), true);
  };
  button.onclick = event => {
   if (ignoreClick && event.detail) return;
   customize(id);
  };
  button.onpointerdown = event => {
   if (drag || !event.isPrimary || event.button !== 0) return;
   ignoreClick = false;
   button.setPointerCapture(event.pointerId);
   drag = {button, card, pointer: event.pointerId, startX: event.clientX, startY: event.clientY};
  };
  button.onpointermove = event => {
   if (!drag || drag.pointer !== event.pointerId) return;
   drag.x = event.clientX;
   drag.y = event.clientY;
   if (drag.marker) {
    drag.frame ??= requestAnimationFrame(frame);
    return;
   }
   if (Math.hypot(drag.x - drag.startX, drag.y - drag.startY) < 6) return;
   ignoreClick = true;
   card.classList.add('dash-source');
   drag.marker = document.createElement('span');
   drag.marker.className = 'dash-marker';
   drag.marker.setAttribute('aria-hidden', 'true');
   drag.marker.textContent = titles[id];
   document.body.append(drag.marker);
   frame();
  };
  button.onpointerup = event => {
   if (!drag || drag.pointer !== event.pointerId) return;
   const dest = drag.marker && document.elementFromPoint(event.clientX, event.clientY)?.closest('.dash-card');
   cancel();
   if (dest && dest !== card) reorder(id, visible().indexOf(dest.dataset.card), false);
  };
  button.onlostpointercapture = button.onpointercancel = event => {
   if (drag?.pointer === event.pointerId) cancel();
  };
 }
 function bind() {
  const grid = $('.dash-grid');
  networkAdmin.watchNotice();
  sizeCards(grid);
  $('#dashboard-edit').onclick = () => customize();
  for (const button of $$('.dash-grip', grid)) bindHandle(button);
 }
 window.addEventListener('blur', cancel);
 document.addEventListener('keydown', event => {
  if (drag && event.key === 'Escape') { event.preventDefault(); cancel(); }
 });
 function reset() { cancel(); key = ''; layout = null; }
 return {view, bind, cancel, reset, busy: () => !!drag};
})();
