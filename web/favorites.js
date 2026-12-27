'use strict';

// Keep shortcuts separate from the canonical data-page links used by search,
// menu focus and alerts. Hash navigation still checks unsaved editor changes.
const panelFavorites = (() => {
    const text = (ru, en) => panelLanguage === 'en' ? en : ru;
    const star = '<svg class="icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2.5 15 9l7 .8-5.2 4.9 1.4 7L12 18.1l-6.2 3.6 1.4-7L2 9.8 9 9Z"/></svg>';
    let key = '', items = new Set(), folded = false, toggle, group;

    function reset() {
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
        if (!key || (event.key !== key && event.key !== null)) return;
        const active = group?.contains(document.activeElement);
        read();
        redraw();
        if (active) (group ? $('.rail-group', group) : currentNavLink()).focus();
    });
    return {sync, reset};
})();
