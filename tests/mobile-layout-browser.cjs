const {before, after, test} = require('node:test');
const assert = require('node:assert/strict');
const path = require('node:path');
const {chromium} = require('playwright');

const web = path.resolve(__dirname, '../web');
const origin = 'http://phone.test';
const ipv6 = 'fd7a:115c:a1e0:ab12:ecbe:8f58:a626:4c01';
let browser;
before(async () => { browser = await chromium.launch({channel: process.env.TSK_CHROMIUM_CHANNEL}); });
after(async () => { if (browser) await browser.close(); });

async function phone(t, width, lang, colorScheme) {
    const p = await browser.newPage({viewport:{width,height:720}, hasTouch:true, isMobile:true, colorScheme});
    t.after(() => p.context().close());
    p.setDefaultTimeout(5000);
    const issues = [];
    p.on('pageerror', err => issues.push(err.message));
    t.after(() => assert.deepEqual(issues, []));
    await p.route('**/*', route => {
        const url = new URL(route.request().url());
        if (url.origin !== origin) return route.abort();
        if (url.pathname === '/') return route.fulfill({path:path.join(web,'index.html')});
        if (url.pathname.startsWith('/static/')) return route.fulfill({path:path.join(web,url.pathname.slice(8))});
        if (route.request().method() !== 'GET') issues.push(url.pathname);
        if (url.pathname === '/api/session') return route.fulfill({json:{
            configured:true, authenticated:true, version:'2.0.1', user:'mobile', csrf:'fixture'
        }});
        if (url.pathname === '/api/dashboard') return route.fulfill({json:{
            panel_version:'2.0.1', config:{port:8092}, system:{}, jobs:[], devices:{phone:{revision:1}},
            tailscale:{backend_state:'Running', online:true, health:[], prefs:{}, self:{}, version:'1.0',
                peers:[{ID:'phone',HostName:'Device'.repeat(10),Online:true,OS:'Linux',TailscaleIPs:['192.0.2.2',ipv6]}]}
        }});
        return route.fulfill({json:{}, status:404});
    });
    await p.goto(origin+'/?lang='+lang+'#peers');
    await p.locator('#peer-search').waitFor();
    await p.evaluate(()=>document.fonts.ready);
    return p;
}

async function touchTargets(p, selector) {
    const targets = await p.locator(selector).evaluateAll(list => list.map(el => {
        const {width,height,left,right} = el.getBoundingClientRect();
        return {id:el.id || el.className,width,height,left,right,screen:innerWidth};
    }));
    assert.ok(targets.length,selector);
    for (const t of targets) {
        assert.ok(t.width >= 44 && t.height >= 44 && t.left >= 0 && t.right <= t.screen+1,JSON.stringify(t));
    }
}

for(const [width,lang,theme] of [[320,'ru','dark'],[1440,'en','light']]){
 test('client search keeps the keyboard, rows, column settings and tab controls at '+width,async t=>{
  const p=await phone(t,width,lang,theme);
  const field=p.locator('#peer-search');
  await field.focus();
  await p.evaluate(()=>{
   window.originalField=document.activeElement;
   window.originalRow=document.querySelector('[data-device="phone"]').closest('tr');
   window.originalTab=document.querySelector('#router-clients-tab');
   window.blurCount=0;
   originalField.addEventListener('blur',()=>window.blurCount++);
   originalRow.cells[1].setAttribute('data-tsk-hidden','');
  });
  await field.pressSequentially('DEVICE');
  assert.deepEqual(await p.evaluate(()=>[
   document.activeElement===originalField,originalRow.isConnected,originalTab.isConnected,blurCount,
   originalRow.cells[1].hasAttribute('data-tsk-hidden')
  ]),[true,true,true,0,true]);
  assert.equal(await p.locator('.peer-table tbody tr:visible').count(),1);
  assert.equal(await p.innerText('#peer-count'),'1 / 2');
  await field.fill('No such device');
  assert.equal(await p.locator('.peer-table tbody tr:visible').count(),0);
  assert.match(await p.innerText('#peer-none'),/Нет подходящих устройств|No matching devices/);
  await field.fill(ipv6.toUpperCase());
  assert.equal(await p.locator('.peer-table tbody tr:visible').count(),1);
  await field.clear();
  assert.equal(await p.locator('.peer-table tbody tr:visible').count(),2);
  assert.equal(await p.innerText('#peer-count'),'2');
  assert.ok(await p.isHidden('#peer-none'));
  await p.evaluate(()=>{
   data.tailscale.peers=[{...data.tailscale.peers[0],HostName:'Updated <img>'}];
   data.devices.phone.notes='x'.repeat(90)+' Find This';
  });
  await field.fill('find this');
  assert.equal(await p.innerText('#peer-count'),'1 / 2');
  assert.match(await p.innerText('#peer-results'),/Updated <img>/);
  assert.equal(await p.locator('#peer-results img').count(),0);
  assert.ok(await p.evaluate(()=>document.activeElement===originalField&&originalTab.isConnected&&!blurCount));
  await p.locator('[data-device="phone"]').click();
  await p.locator('#device-dialog[open]').waitFor();
 });
}

for (const [width,lang,theme] of [[320,'ru','dark'],[390,'en','light']]) {
    test('touch controls, IPv6 and device details fit at '+width, async t => {
        const p = await phone(t,width,lang,theme);
        await touchTargets(p,'.topbar .icon-button');
        assert.ok(await p.locator('.brand').evaluate(b =>
            b.getBoundingClientRect().right <= document.querySelector('.top-actions').getBoundingClientRect().left));
        await touchTargets(p,'.peer-table .copy-address');
        assert.equal(await p.locator('[data-copy-address="'+ipv6+'"]').count(),1);
        assert.ok(await p.locator('.device-table-region').evaluate(el=>el.scrollWidth <= el.clientWidth+1));
        await p.locator('[data-device="phone"]').tap();
        await touchTargets(p,'#device-close, #device-form button[type=submit]');
        assert.ok(await p.locator('#device-dialog').evaluate(el=>el.scrollWidth <= el.clientWidth+1));
        await p.locator('#device-close').tap();
        await p.locator('#menu').tap();
        await p.locator('.sidebar.open').waitFor();
        const link = p.locator('#nav a[data-page="diagnostics"]');
        await link.tap();
        await p.locator('#traffic-destination').waitFor();
        await touchTargets(p,'#traffic-form > button, #ping-form > button');
        await p.locator('#traffic-destination').tap();
        assert.ok(await p.locator('#traffic-destination').evaluate(e =>
            e === document.activeElement && parseFloat(getComputedStyle(e).fontSize)>=16));
    });

    test('drawer stays usable in a short mobile viewport at '+width, async t => {
        const p = await phone(t,width,lang,theme);
        await p.setViewportSize({width,height:340});
        await p.locator('#theme').tap();
        await p.locator('#appearance[open]').waitFor();
        await touchTargets(p,'#appearance .drawer-tools button, #appearance .drawer-links a, #appearance .settings-bottom button');
        await p.locator('#logout').scrollIntoViewIfNeeded();
        assert.ok(await p.locator('#appearance').evaluate(el=>{
            const close = el.querySelector('#appearance-close').getBoundingClientRect();
            const logout = el.querySelector('#logout').getBoundingClientRect();
            return el.scrollTop > 0 && el.scrollWidth <= el.clientWidth+1 && close.top >= 0 &&
                close.bottom < logout.top && logout.bottom <= innerHeight+1;
        }));
        await p.locator('#appearance-close').tap();
        await p.locator('#appearance').waitFor({state:'hidden'});
    });
}

for(const [width,lang,theme] of [[320,'ru','dark'],[1440,'en','light']]){
 test('table columns survive a refresh and reset at '+width,async t=>{
  const p=await phone(t,width,lang,theme);
  await p.click('#theme');
  const box=p.locator('.drawer-columns');
  await box.locator('summary').click();
  const control=box.locator('label').first();
  const label=await control.innerText();
  await control.click();
  const cells=p.locator('#main .peer-table thead th[data-tsk-hidden]');
  assert.equal((await cells.first().textContent()).trim(),label.trim());
  await p.reload();
  await p.locator('#peer-search').waitFor();
  await cells.first().waitFor({state:'attached'});
  assert.equal(await cells.first().isVisible(),false);
  await p.click('#theme');
  await box.locator('summary').click();
  await box.locator('button').first().click();
  assert.equal(await cells.count(),0);
 });
}
