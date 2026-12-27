const {test,before,after}=require('node:test');
const assert=require('node:assert/strict');
const path=require('node:path');
const {chromium}=require('playwright');

const root='http://dashboard.test', web=path.resolve(__dirname,'../web');
const all=['traffic','router','connection','jobs','clients'];
const storage='ts-panel-dashboard-v1:tester';
let browser;
before(async()=>{browser=await chromium.launch({channel:process.env.TSK_CHROMIUM_CHANNEL})});
after(async()=>browser?.close());

async function fixture(t, width=1440, lang='ru', options={}) {
 const p=await browser.newPage({viewport:{width,height:900},hasTouch:width<600,isMobile:width<600,colorScheme:lang==='ru'?'dark':'light'});
 const errors=[],state={user:'tester'};
 p.setDefaultTimeout(5000);
 p.on('pageerror',err=>errors.push(err.message));
 t.after(async()=>{await p.context().close();assert.deepEqual(errors,[])});
 await p.route('**/*',route=>{
  const r=route.request(), url=new URL(r.url()), file=url.pathname;
  if(url.origin!==root || r.method()!=='GET') { errors.push(r.method()+' '+file); return route.abort() }
  if(file==='/')return route.fulfill({path:path.join(web,'index.html')});
  if(file.startsWith('/static/'))return route.fulfill({path:path.join(web,file.slice(8))});
  const json=body=>route.fulfill({json:body});
  if(file==='/api/session')return json({user:state.user,configured:true,authenticated:true,csrf:'test',version:'2.6.0'});
  if(file==='/api/dashboard')return json({panel_version:'2.6.0',config:{port:8092,tun:'opkgtun0'},
   system:{architecture:'aarch64',uptime:3662,thermal:{sensor:'SoC',milli_c:68000}},jobs:[],
   tailscale:{online:true,backend_state:'Running',version:'1.106.6',health:['Test warning'],
    self:{HostName:'Router'.repeat(14),TailscaleIPs:['100.64.1.1','fd7a:115c:a1e0:ab12:ecbe:8f58:a626:4c01']},
    prefs:{ControlURL:'https://controlplane.tailscale.com'},peers:[]}});
  if(file==='/api/update-notices')return json({client:{status:'ok'},panel:{status:'ok'}});
  return json({});
 });
 if(options.seed)await p.addInitScript(({key,value})=>localStorage.setItem(key,value),{key:storage,value:options.seed});
 await p.goto(root+'/?lang='+lang+'#overview');
 await ready(p);
 return {p,state};
}
const ready=p=>p.locator('#dashboard-edit').waitFor();
const order=p=>p.locator('.dash-card').evaluateAll(cards=>cards.map(c=>c.dataset.card));
const block=(p,name)=>p.locator('[data-card="'+name+'"]');
const handle=(p,name)=>block(p,name).locator('.dash-grip');
const saved=p=>p.evaluate(k=>JSON.parse(localStorage.getItem(k)),storage);
const setting=(p,name)=>p.locator('[data-tile="'+name+'"]');
const dialog=p=>p.locator('#dashboard-layout');
const apply=p=>dialog(p).locator('[data-save]').click();

test('edit is local, with cancel, visibility, default order and account separation',async t=>{
 const {p,state}=await fixture(t);
 assert.deepEqual(await order(p),all);
 await p.click('#dashboard-edit');
 await setting(p,'traffic').locator('input').uncheck();
 await setting(p,'router').locator('[data-step="-1"]').click();
 await p.keyboard.press('Escape');
 assert.equal(await saved(p),null);
 assert.ok(await p.locator('#dashboard-edit').evaluate(n=>n===document.activeElement));
 await handle(p,'router').click();
 assert.ok(await setting(p,'router').locator('input').evaluate(n=>n===document.activeElement));
 await setting(p,'traffic').locator('input').uncheck();
 await setting(p,'jobs').locator('[data-step="-1"]').click();
 await apply(p);
 const expected=['router','jobs','connection','clients'];
 assert.deepEqual(await order(p),expected);
 await p.click('#refresh');
 await p.getByText('Данные обновлены',{exact:true}).waitFor();
 assert.deepEqual(await order(p),expected);
 assert.deepEqual(await saved(p),{order:['traffic','router','jobs','connection','clients'],hidden:['traffic']});
 state.user='other';
 await p.reload();await ready(p);
 assert.deepEqual(await order(p),all);
 state.user='tester';
 await p.goto(root+'/?lang=en#overview');await ready(p);
 assert.deepEqual(await order(p),expected);
 await p.click('#dashboard-edit');
 await dialog(p).locator('[data-defaults]').click();
 await apply(p);
 assert.deepEqual(await order(p),all);
});

test('reject hiding all tiles, retain warnings, actions and a way to restore',async t=>{
 const {p}=await fixture(t,390);
 await p.tap('#dashboard-edit');
 for(const name of all)await setting(p,name).locator('input').uncheck();
 assert.equal(await dialog(p).locator('[data-save]').isDisabled(),true);
 assert.match(await dialog(p).locator('[role=status]').innerText(),/хотя бы один/);
 await setting(p,'jobs').locator('input').check();
 await apply(p);
 assert.deepEqual(await order(p),['jobs']);
 for(const sel of ['.alert','#mon-summary','#dashboard-edit','#refresh','[data-action=disconnect]'])
  assert.ok(await p.locator(sel).first().isVisible(),sel);
 await p.click('#dashboard-edit');
 await dialog(p).locator('[data-defaults]').click();
 await dialog(p).locator('[data-dismiss]').last().click();
 assert.deepEqual(await order(p),['jobs']);
});

test('drag, cancel with Escape, keyboard move, retain order across navigation',async t=>{
 const {p}=await fixture(t);
 const start=await handle(p,'traffic').boundingBox();
 const end=await block(p,'router').boundingBox();
 async function drag() {
  await p.mouse.move(start.x+16,start.y+16);
  await p.mouse.down();
  await p.mouse.move(end.x+90,end.y+100,{steps:5});
  await p.locator('.dash-drop[data-card=router]').waitFor();
 }
 await drag();
 await p.keyboard.press('Escape');await p.mouse.up();
 assert.deepEqual(await order(p),all);
 assert.equal(await saved(p),null);
 await drag();await p.mouse.up();
 assert.equal(await dialog(p).isVisible(),false);
 assert.equal(await p.locator('.dash-marker').count(),0);
 assert.deepEqual(await order(p),['router','traffic','connection','jobs','clients']);
 await handle(p,'traffic').press('Alt+ArrowDown');
 assert.ok(await handle(p,'traffic').evaluate(n=>n===document.activeElement));
 await p.evaluate(()=>location.hash='peers');await p.locator('#main.page-peers').waitFor();
 await p.goBack();await ready(p);
 assert.deepEqual(await order(p),['router','connection','traffic','jobs','clients']);
});

test('touch dragging uses the handle, keeps hidden cards hidden and releases capture',async t=>{
 const {p}=await fixture(t,390,'en');
 await p.tap('#dashboard-edit');
 await setting(p,'router').locator('input').uncheck();await apply(p);
 await handle(p,'traffic').evaluate(n=>n.scrollIntoView({block:'start',behavior:'instant'}));
 const cdp=await p.context().newCDPSession(p);
 const a=await handle(p,'traffic').boundingBox(), b=await block(p,'connection').boundingBox();
 const touch=(type,x,y)=>cdp.send('Input.dispatchTouchEvent',{type,touchPoints:x===undefined?[]:[{x,y}]});
 await touch('touchStart',a.x+20,a.y+20);
 await touch('touchMove',b.x+90,b.y+30);
 await p.locator('.dash-drop[data-card=connection]').waitFor();
 await touch('touchEnd');
 await p.locator('.dash-marker').waitFor({state:'detached'});
 assert.deepEqual(await order(p),['connection','traffic','jobs','clients']);
 assert.deepEqual((await saved(p)).hidden,['router']);
 assert.equal(await dialog(p).isVisible(),false);
});

test('invalid saved data cannot inject tiles or blank the dashboard', async t=>{
 const {p}=await fixture(t,1024,'en',{seed:JSON.stringify({order:['<img>','toString','jobs','jobs'],hidden:all})});
 assert.deepEqual(await order(p),all);
 assert.equal(await p.locator('.dash-grid img').count(),0);
});

test('blocked storage keeps edits in memory and shows a notice',async t=>{
 const {p}=await fixture(t,1440,'en');
 await p.evaluate(()=>{Storage.prototype.setItem=()=>{throw new Error('test')}});
 await handle(p,'router').press('Alt+ArrowUp');
 assert.match(await p.locator('#toasts').innerText(),/until you reload/);
 await p.evaluate(()=>location.hash='peers');await p.locator('.page-peers').waitFor();
 await p.goBack();await ready(p);
 assert.equal((await order(p))[0],'router');
});

for (const lang of ['ru','en'])test('dashboard and dialog fit on phone and desktop in '+lang,async t=>{
 const {p}=await fixture(t,1440,lang);
 for (const width of [1440,1024,760,390,320]) {
  await p.setViewportSize({width,height:width===320?480:900});
  await p.evaluate(()=>document.fonts.ready);
  const clipped=await p.evaluate(()=>[document.documentElement,...document.querySelectorAll('.dash-card,.section-heading,.page-intro')].filter(n=>n.scrollWidth>n.clientWidth+1).map(n=>n.className||n.tagName));
  assert.deepEqual(clipped,[],String(width));
  assert.equal((await block(p,'traffic').boundingBox()).y===(await block(p,'router').boundingBox()).y,width===1440);
  await p.click('#dashboard-edit');
  assert.ok(await dialog(p).evaluate(n=>n.scrollWidth<=n.clientWidth+1));
  assert.equal(await dialog(p).locator('li').count(),5);
  await dialog(p).locator('[data-save]').click();
 }
});
