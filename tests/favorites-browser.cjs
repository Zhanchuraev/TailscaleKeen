const {before, after, test} = require('node:test');
const assert = require('node:assert/strict');
const path = require('node:path');
const {chromium} = require('playwright');

const web = path.resolve(__dirname, '../web');
const origin = 'http://favorites.test';
let browser;
before(async () => { browser = await chromium.launch({channel:process.env.TSK_CHROMIUM_CHANNEL}); });
after(async () => { await browser?.close(); });

async function fixture(t, width = 1280, lang = 'ru') {
    const context = await browser.newContext({viewport:{width,height:720}, colorScheme:lang === 'ru' ? 'dark' : 'light'});
    const page = await context.newPage();
    const errors = [];
    const state = {user:'one'};
    page.setDefaultTimeout(5000);
    context.on('weberror', err => errors.push(err.error().message));
    t.after(async () => {
        await context.close();
        assert.deepEqual(errors, []);
    });
    await context.route('**/*', route => {
        const request = route.request(), url = new URL(request.url());
        if (url.origin !== origin || request.method() !== 'GET') {
            errors.push(request.url());
            return route.abort();
        }
        if (url.pathname === '/') return route.fulfill({path:path.join(web, 'index.html')});
        if (url.pathname.startsWith('/static/')) return route.fulfill({path:path.join(web,url.pathname.slice(8))});
        const send = json => route.fulfill({json});
        switch (url.pathname) {
            case '/api/session': return send({configured:true, authenticated:true, user:state.user, csrf:'sample', version:'2.6.0'});
            case '/api/dashboard': return send({
                panel_version:'2.6.0', config:{auth_source:'Local', port:8092}, system:{},
                tailscale:{backend_state:'Running', online:true, version:'1.106.6', health:[], prefs:{},
                    self:{ID:'self', HostName:'Router'}, peers:[]},
                devices:{}, jobs:[],
            });
            case '/api/update-notices': return send({client:{status:'ok'}, panel:{status:'ok'}});
            case '/api/awg': return send({installed:false,install_version:'v1.106.7'});
            case '/api/egress': return send({choices:[],current:{target:'system',label:'System'}});
            case '/api/public-routes': return send({lists:[],rules:[],active:[]});
            case '/api/panel-update-status': return send({});
            default: errors.push(url.pathname); return route.fulfill({status:404,json:{}});
        }
    });
    await page.goto(origin + '/?lang=' + lang + '#overview');
    const toggle = page.locator('#favorite-toggle');
    await toggle.waitFor();
    assert.equal(await page.locator('.topbar #favorite-toggle,.sidebar input[type="search"]').count(),0);
    assert.equal(await page.locator('#main .page-intro h1 + #favorite-toggle').count(),1);
    assert.equal(await page.locator('#settings-search-open').isVisible(),true);
    return {page, state, toggle, shortcuts:page.locator('#favorite-links a')};
}

for (const [width, lang] of [[320,'ru'], [390,'en']]) {
    test('mobile favourites sit beside the title and preserve menu focus at ' + width, async t => {
        const {page, toggle, shortcuts} = await fixture(t,width,lang);
        assert.match(await toggle.getAttribute('aria-label'), lang === 'ru' ? /Избранное/ : /Favourites/);
        await page.evaluate(() => document.fonts.ready);
        const rects = await page.locator('.brand,.top-actions button').evaluateAll(nodes =>
            nodes.map(el => el.getBoundingClientRect()));
        for (let i=1;i<rects.length;i++) {
            assert.ok(rects[i-1].right <= rects[i].left && rects[i].right <= width);
        }
        const [title,star,refresh] = await page.locator('.page-intro .title-row > *').evaluateAll(nodes =>
            nodes.map(el=>el.getBoundingClientRect()));
        assert.ok(title.right<=star.left && star.right<=refresh.left && refresh.right<=width);
        assert.ok(star.width>=44 && star.height>=44);
        await toggle.press('Enter');
        assert.equal(await page.evaluate(()=>document.activeElement.id),'favorite-toggle');
        assert.equal(await toggle.getAttribute('aria-pressed'),'true');
        await page.locator('#menu').click();
        await shortcuts.click();
        assert.equal(await page.locator('#menu').getAttribute('aria-expanded'), 'false');
        assert.equal(await page.evaluate(() => document.activeElement.id), 'main');
        await page.locator('#menu').click();
        await page.locator('#nav a[data-page=routes]').click();
        await page.locator('#dns-form').waitFor();
        assert.equal(await page.locator('.title-row h1 + #favorite-toggle').count(),1);
        assert.equal(await toggle.getAttribute('aria-pressed'),'false');
        await page.locator('#menu').click();
        await shortcuts.click();
        await page.locator('#overview-state').waitFor();
        assert.equal(await page.locator('#menu').getAttribute('aria-expanded'), 'false');
        assert.equal(await page.locator('#nav [aria-current=page]').count(),1);
        await toggle.press('Space');
        assert.equal(await page.locator('#nav-favorites').count(),0);
    });
}

test('favourites survive reload, user and language changes, and collapsed navigation', async t => {
    const {page, state, toggle, shortcuts} = await fixture(t);
    await toggle.click();
    await page.locator('#nav a[data-page=routes]').click();
    await page.locator('#dns-form').waitFor();
    await toggle.click();
    assert.deepEqual(await shortcuts.allTextContents(), ['Системный монитор','Подсети и DNS']);
    const fold = page.locator('#nav-favorites .rail-group');
    await fold.click();
    await page.reload();
    await fold.waitFor();
    assert.equal(await fold.getAttribute('aria-expanded'),'false');
    await page.locator('#collapse-menu').click();
    await fold.press('Enter');
    assert.equal(await shortcuts.last().evaluate(a => document.activeElement === a),true);
    assert.equal(await fold.getAttribute('aria-expanded'),'true');
    state.user = 'two';
    await page.reload();
    await toggle.waitFor();
    assert.equal(await shortcuts.count(),0);
    state.user = 'one';
    await page.goto(origin+'/?lang=en#routes');
    await fold.waitFor();
    assert.equal(await fold.getAttribute('aria-expanded'),'false');
    assert.equal(await shortcuts.first().isVisible(),false);
    await page.locator('#collapse-menu').click();
    await shortcuts.first().waitFor();
    assert.equal(await shortcuts.last().innerText(),'Subnets and DNS');
    await toggle.click();
    assert.equal(await shortcuts.count(),1);
    assert.equal(await shortcuts.getAttribute('href'),'#overview');
});

test('navigation through favourites respects unsaved DNS settings', async t => {
    const {page, toggle, shortcuts} = await fixture(t);
    await toggle.click();
    await page.locator('#nav a[data-page=routes]').click();
    const dns = page.locator('#dns-form [name=accept_dns]');
    await dns.check();
    await page.locator('#dns-form .draft-actions').waitFor();
    const dismissed = new Promise(resolve => page.once('dialog', async d => {
        await d.dismiss();
        resolve(d.type());
    }));
    await shortcuts.click();
    assert.equal(await dismissed,'confirm');
    await page.waitForURL(/#routes$/);
    assert.equal(await dns.isChecked(),true);
    page.once('dialog', d => d.accept());
    await shortcuts.click();
    await page.locator('#overview-state').waitFor();
});

test('only known section names can create links in favourites', async t => {
    const {page, toggle, shortcuts} = await fixture(t);
    await page.evaluate(() => localStorage.setItem('ts-panel-favorites-v1:one', JSON.stringify({
        items:['overview', 'overview', ['routes'], '__proto__', '"><img src=x>', 'removed', null],
    })));
    await page.reload();
    await toggle.waitFor();
    assert.equal(await shortcuts.count(),1);
    assert.equal(await shortcuts.getAttribute('href'),'#overview');
    await page.evaluate(() => localStorage.setItem('ts-panel-favorites-v1:one','{'));
    await page.reload();
    await toggle.waitFor();
    assert.equal(await shortcuts.count(),0);
    await toggle.click();
    assert.equal(await shortcuts.count(),1);
});

test('favourites sync across tabs without discarding the active editor', async t => {
    const {page, toggle, shortcuts} = await fixture(t);
    const editor = await page.context().newPage();
    editor.setDefaultTimeout(5000);
    await editor.goto(origin+'/?lang=en#routes');
    const dns = editor.locator('#dns-form [name=accept_dns]');
    await dns.check();
    await toggle.click();
    await editor.locator('#favorite-links a[href="#overview"]').waitFor();
    await editor.locator('#favorite-toggle').click();
    await shortcuts.nth(1).waitFor();
    assert.deepEqual(await shortcuts.allTextContents(),['Системный монитор','Подсети и DNS']);
    await toggle.click();
    await editor.locator('#favorite-links a[href="#overview"]').waitFor({state:'detached'});
    assert.equal(await dns.isChecked(),true);
    assert.equal(await editor.locator('#dns-form .draft-actions').isVisible(),true);
});

for (const width of [320,1280]) test('custom menu, recovery, shortcuts and profile isolation '+width,async t=>{
 const {page,state}=await fixture(t,width,width===320?'ru':'en');
 const open=async()=>{await page.click('#theme');await page.click('#menu-customize')};
 assert.equal(await page.locator('.dash-shortcuts a').count(),4);
 await open();
 await page.check('[data-compact]');
 await page.uncheck('[data-show-page=routes]');
 await page.click('#menu-layout [data-save]');
 const hidden=page.locator('#nav a.nav-hidden[data-page=routes]');
 assert.equal(await hidden.count(),1);
 await page.reload();await hidden.waitFor({state:'attached'});
 assert.equal(await page.locator('#nav.nav-compact').count(),1);
 await page.click('#settings-search-open');
 await page.fill('#settings-search-input',width===320?'Подсети и DNS':'Subnets and DNS');
 await page.locator('#settings-search-results button[data-page=routes]').first().click();
 await page.waitForSelector('#nav a[data-page=routes]:not(.nav-hidden)[aria-current=page]',{state:'attached'});
 await page.evaluate(()=>location.hash='overview');
 await hidden.waitFor({state:'attached'});
 state.user='two';await page.reload();await page.waitForSelector('#favorite-toggle');
 assert.equal(await hidden.count(),0);
 state.user='one';await page.reload();await hidden.waitFor({state:'attached'});
 await open();await page.click('#menu-layout [data-reset]');await page.click('#menu-layout [data-save]');
 assert.equal(await hidden.count(),0);
});

test('Essentials remembers the menu, mobile shortcuts respect visibility and search reveals advanced sections',async t=>{
 const {page:p}=await fixture(t,320);
 await p.click('#theme');
 await p.selectOption('#navigation-mode select','basic');
 await p.click('#appearance-close');
 await p.waitForSelector('#phone-pages a[href="#fleet"]');
 assert.equal(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 await p.reload();
 await p.waitForSelector('#phone-pages a[href="#fleet"]');
 await p.click('#menu');
 const entry=p.locator('#nav a[data-page="awg"]');
 assert.equal(await entry.isVisible(),false);
 await p.keyboard.press('Escape');
 await p.click('#settings-search-open');
 await p.fill('#settings-search-input','AmneziaWG');
 await p.locator('#settings-search-results button[data-page=awg]').click();
 await p.waitForSelector('#awg-section');
 assert.equal(await p.locator('.title-row h1 + #favorite-toggle').count(),1);
 await p.click('#menu');
 assert.equal(await entry.isVisible(),true);
 await p.keyboard.press('Escape');
 await p.click('#theme');
 await p.selectOption('#navigation-mode select','expert');
 assert.equal(await p.locator('#phone-pages').isVisible(),false);
});
for(const lang of ['ru','en'])test('Simple panel guide · '+lang+' · phone steps and no automatic changes',async t=>{
 const {page:p}=await fixture(t,320,lang);
 const guide=p.locator('#task-guide');
 assert.equal(await guide.isVisible(),false);
 await p.click('#theme');await p.selectOption('#navigation-mode select','basic');await p.click('#appearance-close');
 await p.waitForSelector('#phone-pages:not([hidden])');
 const nav=p.locator('#phone-pages');
 assert(await nav.evaluate(el=>el.scrollWidth<=el.clientWidth+1&&[...el.querySelectorAll('a:not([hidden]) span')].every(label=>{
  const r=label.getBoundingClientRect();
  return r.left>=0&&r.right<=innerWidth+1&&r.height<=18&&label.scrollWidth<=label.clientWidth+1;
 })));
 await guide.locator('summary').click();await guide.locator('[data-flow]').first().click();
 await guide.locator('[data-next]').click();
 assert.match(await guide.innerText(),/2 \/ 3/);
 await guide.locator('[data-prev]').click();
 assert.match(await guide.innerText(),/1 \/ 3/);
 assert.equal(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 await guide.locator('[data-end]').click();
 await p.click('#theme');await p.selectOption('#navigation-mode select','expert');await p.click('#appearance-close');
 assert.equal(await guide.isVisible(),false);
});
