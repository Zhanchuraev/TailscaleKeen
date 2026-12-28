'use strict';

// Keep shortcuts separate from the canonical data-page links used by search,
// menu focus and alerts. Hash navigation still checks unsaved editor changes.
const panelFavorites = (() => {
    const text = (ru, en) => panelLanguage === 'en' ? en : ru;
    const star = '<svg class="icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2.5 15 9l7 .8-5.2 4.9 1.4 7L12 18.1l-6.2 3.6 1.4-7L2 9.8 9 9Z"/></svg>';
    let key = '', items = new Set(), folded = false, toggle, group;

    let hidden = new Set(), menuButton, menuDialog, filter, compact = false;
    let quick, mode, basic = false;
    const common = ['overview','monitor','exit','peers','files','routes','publish','fleet','system','diagnostics'];
    function installModes() {
        const label=document.createElement('label');
        label.id='navigation-mode';
        label.append(text('Режим меню','Navigation mode'));
        mode=document.createElement('select');
        mode.innerHTML='<option value="basic">'+text('Основные разделы','Essentials')+'</option><option value="expert">'+text('Экспертный','Expert')+'</option>';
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
    const available = id => Object.hasOwn(pages, id) && id !== 'overview';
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
        items = new Set(ids.filter(id => typeof id === 'string' && Object.hasOwn(pages, id)));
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
    return {sync, reset};
})();
