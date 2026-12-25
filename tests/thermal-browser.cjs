const {test, before, after} = require('node:test');
const assert = require('node:assert/strict');
const path = require('node:path');
const {chromium} = require('playwright');

const web = path.resolve(__dirname, '../web');
const origin = 'http://thermal.test';
let browser;
before(async () => { browser = await chromium.launch({channel: process.env.TSK_CHROMIUM_CHANNEL}); });
after(async () => { if (browser) await browser.close(); });

for (const language of ['ru', 'en']) {
    test('overview uses the current dashboard for temperature in ' + language, async t => {
        const page = await browser.newPage({viewport: {width: 375, height: 812}});
        t.after(() => page.context().close());
        page.setDefaultTimeout(5000);
        const errors = [];
        page.on('pageerror', e => errors.push(e.message));
        let thermal = {sensor: 'SoC', milli_c: 74042};
        await page.route('**/*', route => {
            const request = route.request();
            const url = new URL(request.url());
            if (request.method() !== 'GET' || url.origin !== origin || url.pathname.includes('/api/thermal')) {
                errors.push(request.url());
                return route.abort();
            }
            if (url.pathname === '/') return route.fulfill({path: path.join(web, 'index.html')});
            if (url.pathname.startsWith('/static/')) return route.fulfill({path: path.join(web, url.pathname.slice(8))});
            if (url.pathname === '/api/session') return route.fulfill({json: {
                configured: true, authenticated: true, version: '1.42.0', user: 'router', csrf: 'fixture'
            }});
            if (url.pathname === '/api/dashboard') return route.fulfill({json: {
                panel_version: '1.42.0', config: {port: 8092}, system: {thermal},
                tailscale: {backend_state: 'Running', online: true, version: '1.0', health: [], prefs: {}, self: {}, peers: []},
                devices: {}, jobs: []
            }});
            return route.fulfill({json: {}, status: 404});
        });
        await page.goto(origin + '/?lang=' + language + '#overview');
        const label = page.locator('#overview-thermal');
        await label.waitFor();
        const ru = language === 'ru';
        assert.equal(await label.evaluate(el => el.parentElement.previousElementSibling.textContent), ru ? 'Температура' : 'Temperature');
        const read = async () => (await label.textContent()).replace(/\s+/g,' ');
        assert.equal(await read(), ru ? '74,0 °C · SoC' : '74.0 °C · SoC');
        const refresh = page.locator('#refresh');
        await refresh.focus();
        thermal = {sensor: 'CPU', milli_c: 57784};
        await page.evaluate(() => refresh(false));
        assert.equal(await read(), ru ? '57,8 °C · CPU' : '57.8 °C · CPU');
        assert.ok(await refresh.evaluate(el => el === document.activeElement));
        for (const unavailable of [null, undefined, {sensor: 'Wi-Fi', milli_c: 52000}, {sensor: 'CPU', milli_c: null}, {sensor:'SoC',milli_c:-273151}, {sensor:'CPU',milli_c:2147483647}]) {
            thermal = unavailable;
            await page.evaluate(() => refresh(false));
            assert.equal(await read(), ru ? 'Нет данных' : 'No data');
        }
        assert.deepEqual(errors, []);
    });
}
