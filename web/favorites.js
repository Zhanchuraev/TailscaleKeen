'use strict';

// Keep shortcuts separate from the canonical data-page links used by search,
// menu focus and alerts. Hash navigation still checks unsaved editor changes.
const panelFavorites = (() => {
    const text = (ru, en) => panelLanguage === 'en' ? en : ru;
    const star = '<svg class="icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2.5 15 9l7 .8-5.2 4.9 1.4 7L12 18.1l-6.2 3.6 1.4-7L2 9.8 9 9Z"/></svg>';
    let key = '', items = new Set(), folded = false, toggle, group;

    let hidden = new Set(), menuButton, menuDialog, filter, compact = false;
    let quick, mode, basic = false;
    const common = ['overview','monitor','exit','peers','files','cloud','routes','publish','fleet','system','diagnostics'];
    let guide, journey, stage=0, pending='';
    function installGuide(){
        if(session.role==='viewer')return;
        const t=text;
        const flows=[
         {name:t('Личные файлы на VPS','Private VPS files'),owner:true,steps:[
          ['files','drive',t('Подключите службу tsk-replica 12.5. Введите HTTPS-адрес и пароль загрузки. Нажмите «Проверить и сохранить».','Connect tsk-replica 12.5 with its HTTPS address and publisher password. Choose Verify and save.')],
          ['files','drive',t('Проверьте свободное место. Создайте папку, откройте её и нажмите «Загрузить».','Check free space. Create and open a folder, then choose Upload.')],
          ['files','drive',t('Скачайте пробный файл и проверьте содержимое. Ссылки на личные файлы доступны только владельцу панели.','Download your test file and check its contents. Only the panel owner can access private files.')]]},
         {name:t('Выход для устройств LAN','Exit for LAN devices'),steps:[
          ['lan-access','',t('Выберите клиентов локальной сети. Проверьте их адреса и доступ к сети Tailscale.','Review local clients, their addresses and Tailscale access.')],
          ['path-choice','profiles',t('Укажите отдельный компьютер Linux и назначьте группам шлюзы и Exit Node. Скачайте план и выполните проверку на Linux.','Choose a separate Linux host. Assign gateways and exit nodes, export the plan and run preflight on Linux.')],
          ['path-choice','profiles',t('Дождитесь Ready. Укажите шлюз на одном клиенте и проверьте внешний адрес до изменения остальных клиентов.','Wait for Ready. Configure one client gateway and verify its external address before changing other clients.')]]},
         {name:t('Резервный путь к сервису','Backup service path'),steps:[
          ['routing','',t('Проверьте, что через обе сети доступен один и тот же узел нужной подсети.','Check that the same device is reachable via both networks.')],
          ['path-choice','',t('Откройте подсеть и выберите клиентов. Укажите IP устройства и TCP-порт сервиса. Проверьте оба пути в предпросмотре.','Select the subnet and clients. Enter the service IP and TCP port. Preview both paths.')],
          ['path-choice','',t('Во время пробного переключения откройте сервис с клиента. Подтвердите рабочий маршрут за 45 секунд или дождитесь возврата.','Try the service from the client. Keep the route within 45 seconds or let the trial revert.')]]},
         {name:t('Перенос Entware','Entware migration'),owner:true,steps:[
          ['backups','rescue',t('Подключите USB с копией и отдельный диск для распаковки. Откройте мастер переноса.','Attach the USB backup and a separate staging disk. Open the migration wizard.')],
          ['backups','rescue',t('Выберите копию и сверьте модель, версию системы и архитектуру. Для другой модели выбирайте перенос настроек.','Compare model, system version and architecture. Use settings only for another model.')],
          ['backups','rescue',t('Проверьте результат распаковки. Сравните список пакетов до ручного переноса в рабочую систему.','Verify the staged files. Compare packages before moving anything to the running system.')]]}
        ].filter(f=>!f.owner||session.role==='owner');
        guide=document.createElement('section');
        guide.id='task-guide';
        guide.hidden=true;
        $('#main').before(guide);
        function show(){
            pending='';
            const step=journey?.steps[stage];
            guide.innerHTML=step?`<div class="task-summary"><strong>${journey.name}</strong><span>${stage+1} / ${journey.steps.length}</span>
             <button type="button" class="text-link" data-end>${t('Закрыть','Close')}</button></div>
             <p aria-live="polite">${step[2]}</p><div class="actions">
             ${stage?`<button type="button" data-prev>${t('Назад','Back')}</button>`:''}
             <button type="button" data-open>${t('Открыть','Open')} · ${E(pages[step[0]])}</button>
             <button class="primary" type="button" data-next>${stage+1===journey.steps.length?t('Завершить','Finish'):t('Далее','Next')}</button></div>`:
             `<details><summary>${t('Настроить по шагам','Guided setup')}</summary><div class="actions">${flows.map((flow,i)=>`<button type="button" data-flow="${i}">${flow.name}</button>`).join('')}</div></details>`;
        }
        show();
        guide.onclick=e=>{
            const b=e.target.closest('button');
            if(!b)return;
            if(b.hasAttribute('data-flow')){journey=flows[Number(b.dataset.flow)];stage=0}
            else if(b.hasAttribute('data-open')){
                const [target,focus]=journey.steps[stage];
                if(page===target)focusGuide(focus);
                else{pending=target;location.hash=target;setTimeout(()=>{if(pending===target)pending=''},2000)}
                return;
            }
            else if(b.hasAttribute('data-prev'))stage--;
            else if(b.hasAttribute('data-end')||++stage===journey.steps.length){journey=null;stage=0}
            show();
            $('button[data-open],summary',guide)?.focus({preventScroll:true});
        };
    }
    function focusGuide(focus){
        let el=$('#main');
        if(focus==='drive'){
            const usb=$('[data-file-tab="usb"]');
            if(usb&&usb.getAttribute('aria-pressed')!=='true')usb.click();
            const cloud=$('#usb-manager [data-storage="vps"]');
            if(cloud&&cloud.getAttribute('aria-pressed')!=='true')cloud.click();
            el=cloud||el;
        }else if(focus){
            const details=focus==='profiles'?$('#exit-profiles')?.closest('details'):$('#rescue-usb details');
            if(details){details.open=true;el=$('summary',details)}
        }
        el?.focus({preventScroll:true});
        el?.scrollIntoView({block:'nearest'});
    }
    function focusPending(){
        if(pending&&pending===page&&journey&&basic){
            pending='';
            focusGuide(journey.steps[stage][1]);
        }
    }
    function installModes() {
        installGuide();
        const label=document.createElement('label');
        label.id='navigation-mode';
        label.append(text('Режим панели','Panel mode'));
        mode=document.createElement('select');
        mode.innerHTML='<option value="basic">'+text('Простой','Simple')+'</option><option value="expert">'+text('Расширенный','Advanced')+'</option>';
        mode.onchange=()=>{
            basic=mode.value==='basic';
            try {localStorage.setItem(menuKey()+':mode',mode.value)} catch {}
            applyMenu();
        };
        label.append(mode);
        $('#appearance .drawer-links').before(label);
        quick=document.createElement('nav');
        quick.id='phone-pages';
        quick.setAttribute('aria-label',text('Быстрый переход','Shortcuts'));
        quick.innerHTML=[['overview','monitor',text('Обзор','Overview')],['peers','devices',text('Клиенты','Clients')],['files','folder',text('Файлы','Files')],['fleet','lan',text('Роутеры','Routers')]].map(([id,symbol,name])=>
            '<a href="#'+id+'">'+(symbol==='folder'?'<svg aria-hidden="true" class="icon" viewBox="0 0 24 24"><path d="M2 5h8l2 3h10v12H2z"/></svg>':icon(symbol))+'<span>'+name+'</span></a>').join('');
        $('#app').append(quick);
    }
    function filterMenu() {
        const query = filter?.value.trim().toLocaleLowerCase() || '';
        let count = 0;
        for (const section of $$('#nav .nav-group')) {
            let matched = false;
            const title = $('.nav-group-title', section)?.textContent || '';
            for (const a of $$('a', section)) {
                const show = !query || (title+' '+a.textContent).toLocaleLowerCase().includes(query);
                a.classList.toggle('nav-expert', basic&&!query&&a.dataset.page!==page&&!!a.dataset.page&&!common.includes(a.dataset.page));
                a.classList.toggle('nav-miss', !show);
                if (show && !a.matches('.nav-hidden,.nav-expert,[hidden]')) { matched = true; count++; }
            }
            section.classList.toggle('nav-miss', !!query && !matched);
        }
        if (filter) {
            filter.parentElement.querySelector('small').hidden = !query || !!count;
            $('#nav').classList.toggle('nav-filtered', !!query);
        }
    }
    function clearFilter() {
        if (filter?.value) { filter.value = ''; filterMenu(); }
    }
    function addFilter() {
        const box = document.createElement('div'), label = text('Фильтр разделов','Filter sections');
        box.className = 'nav-find';
        box.innerHTML = '<input type="search" autocomplete="off" aria-controls="nav" placeholder="'+label+'" aria-label="'+label+'"><small role="status" hidden>'+text('Нет совпадений','No matches')+'</small>';
        filter = $('input', box);
        filter.oninput = filterMenu;
        filter.onkeydown = e => {
            if (e.key === 'Escape' && filter.value) {
                e.preventDefault(); e.stopPropagation(); filter.value = ''; filterMenu();
            } else if (e.key === 'Enter' && filter.value.trim()) {
                const first = $('#nav a[data-page]:not(.nav-hidden):not(.nav-miss):not([hidden])');
                if (first) { e.preventDefault(); first.click(); }
            }
        };
        // A collapsed icon rail must not inherit a hidden search filter.
        $('#collapse-menu').addEventListener('click', clearFilter);
        $('#nav').before(box);
    }
    const navLinks = () => $$('#nav a[data-page]');
    const menuKey = () => key + ':menu';
    const available = id => Object.hasOwn(pages, id) && id !== 'overview' && (id!=='cloud'||session.role==='owner');
    function readMenu() {
        let ids;
        compact = false;
        basic = false;
        try {basic=localStorage.getItem(menuKey()+':mode')==='basic'} catch {}
        try { compact = localStorage.getItem(menuKey()+':compact') === '1'; } catch {}
        try { ids = JSON.parse(localStorage.getItem(menuKey())); } catch {}
        hidden = new Set(Array.isArray(ids) ? ids.filter(id => typeof id === 'string' && available(id)) : []);
    }
    function applyMenu() {
        if(mode)mode.value=basic?'basic':'expert';
        if(guide)guide.hidden=!basic||session.role==='viewer';
        document.documentElement.classList.toggle('nav-basic',basic);
        if(quick) {
            quick.hidden=!basic||session.role==='viewer';
            for(const a of $$('a',quick)){
                const id=a.hash.substring(1);
                a.hidden=hidden.has(id);
                if(id===page)a.setAttribute('aria-current','page');
                else a.removeAttribute('aria-current');
            }
        }
        $('#nav').classList.toggle('nav-compact', compact);
        for (const link of navLinks()) {
            link.classList.toggle('nav-hidden', hidden.has(link.dataset.page) && link.dataset.page !== page);
        }
        for (const section of $$('#nav .nav-group:not(#nav-favorites)')) {
            section.classList.toggle('nav-hidden', !section.querySelector('a[data-page]:not(.nav-hidden)'));
        }
        filterMenu();
    }
    function openMenu() {
        if (!key || !session.authenticated || menuDialog?.open) return;
        $('#appearance').close();
        const dialog = menuDialog = document.createElement('dialog');
        dialog.id = 'menu-layout';
        dialog.setAttribute('aria-labelledby','menu-layout-title');
        const options = navLinks().map(a => a.dataset.page).filter(available);
        dialog.innerHTML = '<div class="dialog-head"><h2 id="menu-layout-title">'+E(menuButton.textContent)+'</h2></div>'+
          '<p class="muted">'+text('Скрытые разделы остаются доступны через поиск. Текущий раздел виден до перехода на другую страницу.',
             'Hidden pages remain searchable. The current page stays visible until you leave it.')+'</p>'+
          '<label class="check-row"><input type="checkbox" data-compact '+(compact?'checked':'')+'><span>'+text('Компактное меню на компьютере','Compact desktop menu')+'</span></label>'+
          '<div class="menu-choices">'+options.map(id => '<label class="check-row"><input type="checkbox" data-show-page="'+id+'" '+(hidden.has(id)?'':'checked')+'><span>'+E(pages[id])+'</span></label>').join('')+'</div>'+
          '<div class="dialog-actions"><button type="button" class="primary" data-save>'+uiText('Сохранить')+'</button>'+
          '<button type="button" data-cancel>'+uiText('Отмена')+'</button>'+
          '<button type="button" class="quiet" data-reset>'+text('Показать все','Show all')+'</button></div>';
        document.body.append(dialog);
        const boxes = $$('[data-show-page]', dialog);
        $('[data-cancel]',dialog).onclick = () => dialog.close();
        $('[data-reset]',dialog).onclick = () => boxes.forEach(b => b.checked = true);
        $('[data-save]',dialog).onclick = () => {
            if (dialog !== menuDialog || !key || !session.authenticated) return;
            compact = $('[data-compact]', dialog).checked;
            hidden = new Set(boxes.filter(b => !b.checked).map(b => b.dataset.showPage));
            try {
                if (compact) localStorage.setItem(menuKey()+':compact','1');
                else localStorage.removeItem(menuKey()+':compact');
                if (hidden.size) localStorage.setItem(menuKey(), JSON.stringify([...hidden]));
                else localStorage.removeItem(menuKey());
            } catch { toast(text('Меню изменено до перезагрузки страницы.','Menu changed until reload.'),true); }
            applyMenu();
            dialog.close();
        };
        dialog.onclose = () => {
            dialog.remove();
            if (dialog === menuDialog) { menuDialog = null; $('#theme').focus(); }
        };
        dialog.showModal();
    }
    function reset() {
        quick?.remove();mode?.closest('#navigation-mode')?.remove();
        mode=quick=null;basic=false;
        guide?.remove();guide=journey=null;pending='';stage=0;
        document.documentElement.classList.remove('nav-basic');
        $$('#nav .nav-expert').forEach(el=>el.classList.remove('nav-expert'));
        menuDialog?.remove();
        menuButton?.remove();
        menuDialog = menuButton = null;
        hidden.clear();
        $('#collapse-menu').removeEventListener('click', clearFilter);
        filter?.parentElement.remove(); filter = null; compact = false;
        $('#nav').classList.remove('nav-compact','nav-filtered');
        $$('#nav .nav-miss').forEach(el => el.classList.remove('nav-miss'));
        $$('#nav .nav-hidden').forEach(el => el.classList.remove('nav-hidden'));
        group?.remove();
        toggle?.remove();
        group = toggle = null;
        key = '';
        items.clear();
        folded = false;
    }

    function read() {
        let saved;
        try { saved = JSON.parse(localStorage.getItem(key)); } catch {}
        const ids = Array.isArray(saved?.items) ? saved.items : [];
        items = new Set(ids.filter(id => typeof id === 'string' && Object.hasOwn(pages, id) && (id!=='cloud'||session.role==='owner')));
        folded = saved?.folded === true;
    }

    function save() {
        try {
            if (items.size) localStorage.setItem(key, JSON.stringify({items:[...items], folded}));
            else localStorage.removeItem(key);
        } catch {
            toast(text('Избранное доступно только до перезагрузки страницы.',
                'Favourites will only last until you reload the page.'), true);
        }
    }

    function markCurrent() {
        if (filter && filter.dataset.current !== page) { filter.value = ''; filter.dataset.current = page; }
        applyMenu();
        const selected = items.has(page);
        toggle.setAttribute('aria-pressed', String(selected));
        toggle.setAttribute('aria-label', text('Избранное', 'Favourites') + ' — ' + pages[page]);
        toggle.title = selected ? text('Убрать из избранного', 'Remove from favourites')
            : text('Добавить в избранное', 'Add to favourites');
        if (group) for (const link of $$('a', group)) {
            link.classList.toggle('favorite-current', link.dataset.favorite === page);
        }
    }

    function redraw() {
        group?.remove();
        group = null;
        if (items.size) {
            const title = text('Избранное', 'Favourites');
            group = document.createElement('div');
            group.className = 'nav-group';
            group.id = 'nav-favorites';
            group.innerHTML = `<div class="nav-group-title">${star}${title}<button type="button" class="rail-group"
                aria-controls="favorite-links" aria-label="${title}" title="${title}"></button></div>
                <div id="favorite-links">${[...items].map(id =>
                    `<a href="#${id}" data-favorite="${id}">${E(pages[id])}</a>`).join('')}</div>`;
            $('.rail-group', group).onclick = () => {
                const rail = isNavRail();
                if (rail) collapseMenu(false);
                folded = !rail && !folded;
                setNavFold(group, folded);
                if (rail) ($('.favorite-current', group) || $('a', group)).focus();
                save();
            };
            group.addEventListener('click', event => {
                if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
                if (event.target.closest('a')?.dataset.favorite === page && sidebar.classList.contains('open')) {
                    event.preventDefault();
                    mobileMenu(false);
                    $('#main').focus();
                }
            });
            $('#nav').prepend(group);
            setNavFold(group, folded);
        }
        markCurrent();
    }

    function sync() {
        if (!session.authenticated) return reset();
        const account = 'ts-panel-favorites-v1:' + session.user;
        if (key === account) return markCurrent();
        reset();
        key = account;
        addFilter();
        readMenu();
        installModes();
        menuButton = document.createElement('button');
        menuButton.id = 'menu-customize';
        menuButton.className = 'text-link';
        menuButton.type = 'button';
        menuButton.setAttribute('aria-haspopup','dialog');
        menuButton.textContent = text('Настроить меню','Customize menu');
        menuButton.onclick = openMenu;
        $('#appearance .drawer-links').append(menuButton);
        read();
        toggle = document.createElement('button');
        toggle.type = 'button';
        toggle.id = 'favorite-toggle';
        toggle.className = 'icon-button';
        toggle.innerHTML = star;
        toggle.onclick = () => {
            if (!items.delete(page)) {
                items.add(page);
                folded = false;
            }
            save();
            redraw();
        };
        $('#settings-search-open').before(toggle);
        redraw();
    }

    window.addEventListener('storage', event => {
        if (key && (event.key === menuKey() || event.key === menuKey()+':mode' || event.key === menuKey()+':compact' || event.key === null)) { readMenu(); applyMenu(); }
        if (!key || (event.key !== key && event.key !== null)) return;
        const active = group?.contains(document.activeElement);
        read();
        redraw();
        if (active) (group ? $('.rail-group', group) : currentNavLink()).focus();
    });
    return {sync, reset, focusPending};
})();
