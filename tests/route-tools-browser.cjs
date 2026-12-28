// All upstream calls are intercepted. No real DNS query, publication or peer check.
const {test,assert,fixture,fits,revision,review,submit}=require('./route-fixture.cjs');
const key='a'.repeat(32),lan='192.168.10.5 02:00:00:00:00:05';

async function open(t,width,lang,role='owner'){
 const out=await fixture(t,{width,lang,publish:true,catalog:true,version:'6.0.0',overrides:{catalog:[]}}),{page}=out;
 const dashboard=await page.evaluate(()=>data);
 dashboard.route_groups=true;
 await page.route('**/api/dashboard',r=>r.fulfill({json:dashboard}));
 await page.route('**/api/session',r=>r.fulfill({json:{configured:true,authenticated:true,user:'fixture',csrf:'fixture',version:'6.0.0',role}}));
 const calls=[],uploads=[],sync=[];
 const view={revision,settings:{enabled:false,journal:false,rules:[],clients:[],checks:[]},
  clients:[lan,'192.168.10.6 02:00:00:00:00:06'],ports:[],primary:{[key]:'home'},pairs:{[key]:['office','office2','office3']},
  peers:{home:'Home <x>',office:'Office'},health:{[key]:{main:'failed',backup:'ok',switched:true}},
  totals:{'Video <x>':18},recent:[{at:1711111111,device:lan,host:'video.example.org',via:'home',list:'Video <x>',ok:true}]};
 await page.route('**/api/list-tools',r=>{
  const req=r.request(),q=req.postDataJSON();
  assert.equal(req.method(),'POST');assert.equal(req.headers()['x-csrf-token'],'fixture');
  assert.equal(q.realm,revision);calls.push(q);
  if(q.op==='view')return r.fulfill({json:view});
  assert.equal(q.revision,view.revision);
  if(q.op==='compare'&&q.speed)return r.fulfill({json:{times:{home:{state:'ok',ms:222}},measurements:{home:[{state:'ok',bps:8192,ms:222},{state:'ok',ms:34}]}}});
  if(q.op==='compare')return r.fulfill({json:{primary:{state:'ok',ms:222},backup:{state:'ok',ms:111}}});
  if(q.op==='traffic')return r.fulfill({json:{available:true,ambiguous:2,rows:[{name:key,via:'office <img>',down:123,up:60,flows:3,metered:2}]}});
  if(q.op==='traffic_history'){
   const hours={day:24,week:168,month:720}[q.period],start=1711112400;
   assert.ok(hours);
   return r.fulfill({json:{start,end:start+(hours-1)*3600+60,samples:2,expected:(hours-1)*60+2,
    unavailable:1,unmetered:3,ambiguous:4,resets:5,skipped:6,baselines:7,archive:hours===720,
    rows:[{name:key,selector:'d'.repeat(64),via:'office <img>',down:456,up:123}],points:[{at:start,down:456,up:123}]}});
  }
  if(q.op==='test')return r.fulfill({json:{stage:'HTTPS',status:200,ip:'8.8.8.8',route:'wan',provider:'ISP',lists:['Video <x>'],resolver:'tls://dns.google'}});
  if(q.op==='save'&&q.confirm===true){
   view.settings=q.settings;view.revision='2'.repeat(64);view.ports=['127.0.0.1:42587'];
   return r.fulfill({json:{saved:true}});
  }
  if(q.op==='clear'&&q.confirm===true){
   view.totals={};view.recent=[];return r.fulfill({json:{ok:true}});
  }
  return r.fulfill({status:403,json:{error:'denied'}});
 });
 await page.route('**/api/route-sync',r=>{
  const q=r.request().postDataJSON();sync.push(q);
  return r.fulfill({json:{revision,realm:revision,peers:[],allow:[],managers:[],drafts:{}}});
 });
 await page.route('**/api/geo-import',r=>{
  const req=r.request();uploads.push({method:req.method(),headers:req.headers(),payload:req.postDataBuffer()});
  return r.fulfill({json:{entries:['video.example.org','cdn.example.org']}});
 });
 await page.reload();await page.waitForSelector('#public-routes-form');
 return {...out,calls,uploads,sync};
}

test('secondary administrators cannot open list DNS controls or Geo import',async t=>{
 const {page,calls,uploads,sync}=await open(t,390,'ru','admin');
 assert.equal(await page.locator('#route-tools,#route-sync').count(),0);
 assert.deepEqual([...calls,...uploads,...sync],[]);
});

for(const [width,lang] of [[320,'ru'],[1024,'en']])test('list tools are lazy, check one site and fit '+width,async t=>{
 const {page,calls,state}=await open(t,width,lang);
 assert.deepEqual(calls,[]);
 await page.click('#route-tools>summary');
 await page.waitForSelector('[data-rt-test]');
 assert.equal(await page.isChecked('[data-rt-enable]'),false);
 assert.equal(await page.isChecked('[data-rt-log]'),false);
 await page.click('[data-rt-labels]');
 await page.waitForFunction(()=>document.querySelector('[data-rt-title-0]')?.textContent==='Video <home>');
 await page.fill('[data-rt-host]','  ViDeO.Example.Org  ');
 await page.click('[data-rt-test]');
 await page.waitForFunction(()=>document.querySelector('[data-rt-result]')?.textContent.includes('HTTP 200'));
 assert.match(await page.innerText('[data-rt-result]'),/8\.8\.8\.8.*wan.*ISP.*Video <x>.*tls:\/\/dns\.google/);
 assert.equal(await page.locator('#route-tools x,#route-tools home').count(),0);
 assert.deepEqual(calls,[{op:'view',realm:revision},{op:'test',realm:revision,revision,host:'video.example.org'}]);
 assert.equal(state.plans.length,0);
 if(lang==='en')assert.doesNotMatch(await page.innerText('#route-tools'),/[а-яё]/i);
 await page.selectOption('[data-rt-alt-0]','office');
 await page.fill('[data-rt-site-0]',' Example.Org ');
 await page.click('[data-rt-compare-0]');
 await page.waitForFunction(()=>document.querySelector('[data-rt-times-0]').textContent.includes('222'));
 assert.deepEqual(calls.at(-1),{op:'compare',realm:revision,revision,key,backup:'office',host:'example.org'});
 await page.click('[data-rt-traffic]');
 await page.waitForFunction(()=>document.querySelector('[data-rt-meter]').textContent.includes('123'));
 assert.equal(await page.locator('[data-rt-meter] img').count(),0);
 assert.match(await page.innerText('[data-rt-meter]'),/Video <home>/);
 for(const period of ['day','week','month']){
  await page.click('[data-rt-period="'+period+'"]');
  await page.waitForSelector('[data-rt-period="'+period+'"][aria-pressed=true]');
  assert.deepEqual(calls.at(-1),{op:'traffic_history',period,realm:revision,revision});
  const history=await page.innerText('[data-rt-history]');
  assert.match(history,/Video <home>/);assert.match(history,/456/);
  assert.match(history,/Сбросы и скачки счётчиков · 5|Counter resets or jumps · 5/);
  assert.match(history,/Минут без замера|minutes without a scan/);
  if(lang==='en')assert.doesNotMatch(history,/[а-яё]/i);
  assert.equal(await page.locator('[data-rt-history] img').count(),0);
  assert.equal(await page.locator('[data-rt-history] rect').count(),1);
  await page.click('[data-rt-single]');await page.waitForSelector('[data-rt-all]');
  assert.deepEqual(calls.at(-1),{op:'traffic_history',selector:'d'.repeat(64),period,realm:revision,revision});
  await page.click('[data-rt-all]');await page.waitForSelector('[data-rt-single]');
 }
 assert.equal(state.plans.length,0);
 await page.click('[data-rt-add]');
 for(const theme of ['light','dark']){
  await page.evaluate(theme=>applyTheme(theme),theme);
  await fits(page);
  assert.ok(await page.locator('#route-tools').evaluate(el=>el.scrollWidth-el.clientWidth<2));
 }
});

test('speed comparison checks up to three sites and requires separate sample consent',async t=>{
 const {page,calls}=await open(t,320,'en');
 await page.click('#route-tools>summary');
 await page.selectOption('[data-rt-alt-0]','office');
 assert.equal(await page.isChecked('[data-rt-sample]'),false);
 await page.check('[data-rt-smart-0]');
 await page.check('[data-rt-speed-0]');
 assert.equal(await page.isChecked('[data-rt-smart-0]'),false);
 await page.fill('[data-rt-site-0]','a.example.com,b.example.com,c.example.com,d.example.com');
 await page.click('[data-rt-compare-0]');
 assert.equal(calls.length,1);
 await page.fill('[data-rt-site-0]','a.example.com, b.example.com');
 await page.click('[data-rt-compare-0]');
 await page.waitForFunction(()=>document.querySelector('[data-rt-times-0]').textContent.includes('KiB/s'));
 assert.deepEqual(calls.at(-1),{op:'compare',realm:revision,revision,key,backup:'office',host:'a.example.com',sites:['b.example.com'],speed:true});
 await page.check('[data-rt-sample]');
 page.once('dialog',d=>d.accept());
 await page.click('[data-rt-save]');
 await page.waitForFunction(()=>document.querySelector('[data-tools-status]')?.textContent.includes('Saved'));
 const saved=calls.find(x=>x.op==='save').settings;
 assert.equal(saved.allowSample,true);
 assert.equal(saved.checks[0].speed,true);
 assert.deepEqual(saved.checks[0].sites,['b.example.com']);
 await fits(page);
});

test('DNS and standby settings require confirmation, retain only selected clients and refresh revision',async t=>{
 const {page,calls,state}=await open(t,390,'en');
 await page.click('#route-tools>summary');
 await page.check('[data-rt-enable]');await page.check('[data-rt-log]');await page.check('[data-rt-client-0]');
 await page.click('[data-rt-add]');await page.fill('[data-domain]',' Video.Example.Org ');
 await page.fill('[data-server]',' tls://dns.google ');await page.fill('[data-ip]',' 8.8.8.8 ');
 await page.click('[data-rt-add]');await page.locator('[data-rt-rules] button').last().click();
 await page.selectOption('[data-rt-alt-0]','office');await page.fill('[data-rt-site-0]',' Example.Org ');
 await page.check('[data-rt-smart-0]');
 page.once('dialog',d=>d.dismiss());await page.click('[data-rt-save]');
 assert.deepEqual(calls.map(q=>q.op),['view']);
 page.once('dialog',d=>d.accept());await page.click('[data-rt-save]');
 await page.waitForFunction(()=>document.querySelector('[data-tools-status]')?.textContent.includes('Saved'));
 assert.deepEqual(calls.map(q=>q.op),['view','save','view']);
 assert.deepEqual(calls[1].settings,{enabled:true,journal:true,clients:[lan],
  rules:[{domain:'video.example.org',server:'tls://dns.google',ip:'8.8.8.8'}],
  checks:[{key,primary:'home',backup:'office',host:'example.org',smart:true}]});
 assert.equal(await page.inputValue('[data-rt-alt-0]'),'office');
 assert.match(await page.innerText('#route-tools'),/127\.0\.0\.1:42587/);
 page.once('dialog',d=>d.accept());await page.click('[data-rt-clear]');
 await page.waitForFunction(()=>!document.querySelector('#route-tools').textContent.includes('Video <x>'));
 assert.deepEqual(calls.map(q=>q.op),['view','save','view','clear','view']);
 assert.equal(calls[3].revision,'2'.repeat(64));
 assert.equal(state.plans.length,0);
});

test('Geo import rejects mixed inputs, stages local binary as a disabled list and never subscribes',async t=>{
 const {page,state,uploads,sync}=await open(t,320,'en');
 await page.click('#route-sync>summary');
 await page.fill('[data-sync-name]','Video');await page.selectOption('[data-sync-hours]','6');
 await page.selectOption('[data-sync-format]','geosite');await page.fill('[data-sync-group]',' video ');
 await page.fill('[data-sync-url]','https://example.org/geosite.dat');
 const buffer=Buffer.from([10,4,0,255,1,2]);
 await page.setInputFiles('[data-sync-file]',{name:'geosite.dat',mimeType:'application/octet-stream',buffer});
 assert.ok(await page.isDisabled('[data-sync-hours]'));assert.equal(await page.inputValue('[data-sync-hours]'),'0');
 await page.click('[data-sync-preview]');await page.waitForSelector('[data-sync-status].error');
 assert.equal(uploads.length,0);
 await page.fill('[data-sync-url]','');await page.click('[data-sync-preview]');
 await page.waitForSelector('[data-sync-local]');
 assert.equal(uploads.length,1);
 const [{method,headers,payload}]=uploads;
 assert.equal(method,'POST');assert.equal(headers['x-csrf-token'],'fixture');
 assert.equal(headers['x-geo-format'],'geosite');assert.equal(headers['x-geo-group'],'VIDEO');
 assert.equal(headers['content-type'],'application/octet-stream');assert.deepEqual(payload,buffer);
 await fits(page);await page.click('[data-sync-local]');await page.waitForSelector('[data-edit="0"]');
 assert.deepEqual(sync.map(q=>q.op),['view']);
 assert.equal(state.plans.length,0);
 await page.click(submit);await review(page);
 const {params}=state.plans.at(-1);
 assert.equal(params.enabled,false);
 assert.deepEqual(params.catalog,[{kind:'list',enabled:false,policy:'',name:'Video',entries:['video.example.org','cdn.example.org']}]);
 assert.equal(state.applies.length,0);
});

test('extra list sources are opt-in and survive saving',async t=>{
 const {page,calls}=await open(t,390,'en');
 await page.click('#route-tools>summary');
 await page.selectOption('[data-rt-alt-0]','office');
 await page.fill('[data-rt-site-0]','example.org');
 await page.check('[data-rt-peer-0-1]');
 await page.check('[data-rt-peer-0-2]');
 await page.click('[data-rt-compare-0]');
 await page.waitForFunction(()=>document.querySelector('[data-rt-times-0]').textContent.includes('222'));
 assert.deepEqual(calls.at(-1).others,['office2','office3']);
 page.once('dialog',d=>d.accept());await page.click('[data-rt-save]');
 await page.waitForFunction(()=>document.querySelector('[data-tools-status]').textContent.includes('Saved'));
 assert.deepEqual(calls.find(c=>c.op==='save').settings.checks[0].others,['office2','office3']);
 assert.ok(await page.isChecked('[data-rt-peer-0-1]'));
});
