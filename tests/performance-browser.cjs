const {test}=require('node:test');
const assert=require('node:assert/strict');
const {fixture}=require('./serve-browser.cjs');

const epoch='fixture-epoch';
const now=Math.floor(Date.now()/1000);
const resources={CPU:9750,RAM:4520,Temp:635,ClientCPU:250,ClientRSS:12288};
const cases=[[360,'ru'],[1280,'en'],[360,'en'],[1280,'ru']];

async function setup(t,width,lang){
 const {page}=await fixture(t,lang);
 await page.setViewportSize({width,height:820});
 page.setDefaultTimeout(5000);
 const state={writes:[],speed:[],archive:{revision:'initial',enabled:false},reads:0};
 await page.route('**/api/fleet-speed',route=>{
  state.speed.push(route.request().method());
  return route.fulfill({status:403,json:{}});
 });
 t.after(()=>assert.deepEqual(state.speed,[],'comparison must never start a speed test'));
 return {page,state};
}
async function fit(page,selector){
 const overflow=await page.evaluate(sel=>[document.documentElement.scrollWidth-innerWidth,
  ...[...document.querySelectorAll(sel)].map(e=>e.scrollWidth-e.clientWidth)],selector);
 assert.ok(overflow.every(n=>n<2),'overflow '+JSON.stringify(overflow));
}
async function monitor(t,width,lang){
 const {page,state}=await setup(t,width,lang);
 await page.route('**/api/dashboard',r=>r.fulfill({json:{
  panel_version:'1.49.0',system:{uptime:300},metrics:{rx_bytes:12000,tx_bytes:3000},config:{port:8092,tun:'opkgtun0'},devices:{},jobs:[],
  tailscale:{monitor_epoch:epoch,backend_state:'Running',online:true,version:'1.106.6',health:[],prefs:{ControlURL:'https://test.invalid'},self:{ID:'self',HostName:'Router',TailscaleIPs:['100.64.10.1']},peers:[]}
 }}));
 await page.route('**/api/monitor',r=>r.fulfill({json:{epoch,history:{enabled:true,alerts:[]},
  sample:{at:now,data:{metrics:{paths:[]},routing:{complete:true,routes:[],integrations:[]}}}}}));
 await page.route('**/api/monitor/history*',route=>{
  const period=new URL(route.request().url()).searchParams.get('period');
  const step={hour:60,day:300,week:1800}[period];
  const points=(period==='hour'?[8,7,6,5,2,1]:period==='day'?[4]:[]).map((back,i)=>({
   at:now-step*back,rx:i===5?25:120,tx:1,
   resources:{...resources,CPU:i===2?-1:resources.CPU,Temp:i===0?-25:635,ClientCPU:-1}
  }));
  state.reads++;
  const memory_watch=period==='day'?{state:'load',field:'traffic',at:now}:{state:'compared',at:now,processes:[
   {process:'panel',medians:[10240,14336,19456,22528],suspect:true},{process:'client',medians:[12288,12288,12288,12288],suspect:false}
  ]};
  return route.fulfill({json:{period,epoch,server_time:now,step,points,archive:state.archive,paths:[],alerts:[],events:[],target:'',memory_watch}});
 });
 await page.route('**/api/monitor/archive',async route=>{
  const r=route.request(),body=r.postDataJSON();
  state.writes.push({method:r.method(),csrf:r.headers()['x-csrf-token'],body});
  if(state.failure==='lost')return route.abort('connectionreset');
  if(state.failure)return route.fulfill({status:409,json:{error:'Conflict'}});
  state.archive={enabled:body.enabled,revision:'next',saved:now,restored:3,lists:!!body.lists,devices:false,events:!!body.events,restored_events:6,paths:!!body.paths,restored_paths:7};
  return route.fulfill({json:state.archive});
 });
 await page.goto('http://router.test/?lang='+lang+'&perf=1#monitor');
 await page.click('[data-mon=history]');
 await page.waitForSelector('#mon-archive');
 return {page,state};
}
async function confirm(page,accept){
 let prompt;
 page.once('dialog',async dialog=>{
  prompt=dialog.message();
  if(accept)await dialog.accept();else await dialog.dismiss();
 });
 await page.locator('#mon-archive').click();
 assert.ok(prompt,'storage change requires confirmation');
 return prompt;
}

for(const [width,lang] of cases){
 test('resource charts, gaps and opt-in archive '+lang+' '+width,async t=>{
  const {page,state}=await monitor(t,width,lang);
  const charts=page.locator('.perf-charts figure'),toggle=page.locator('#mon-archive');
  assert.match(await page.innerText('[data-memory-watch] .mon-attention'),/TailscaleKeen.*10 → 14 → 19 → 22/);
  assert.match(await page.innerText('[data-memory-watch]'),lang==='ru'?/Порог роста не достигнут/:/Below the growth threshold/);
  assert.equal(await charts.count(),5);
  assert.match(await charts.nth(0).innerText(),/97[.,]5%/);
  assert.match(await charts.nth(2).innerText(),/-2[.,]5 °C/);
  assert.match(await charts.nth(4).innerText(),/12 (МиБ|MiB)/);
  assert.equal(await charts.nth(3).locator('svg').count(),0);
  assert.match(await charts.nth(3).innerText(),lang==='ru'?/Пока нет замеров/:/No samples yet/);
  const path=await charts.first().locator('.traffic-line').getAttribute('d');
  assert.equal(path.match(/M/g).length,3,'invalid reading and missing intervals break the curve');
  const cpu=charts.first().locator('[role=slider]'),temperature=charts.nth(2).locator('[role=slider]');
  assert.deepEqual(await page.evaluate(()=>{
   const points=[{at:10},{at:20},{at:90}];
   return [-1,10,15,16,20,55,56,90,110].map(at=>nearestHistoryPoint(points,at));
  }),[0,0,0,1,1,1,2,2,2],'follow the nearest real sample across gaps');
  assert.equal(await cpu.getAttribute('aria-valuenow'),'6');
  await cpu.press('Home');
  assert.match(await temperature.getAttribute('aria-valuetext'),/-2[.,]5 °C/);
  assert.equal(await charts.first().locator('time').innerText(),await charts.nth(2).locator('time').innerText());
  await cpu.press('ArrowRight');
  await cpu.press('ArrowRight');
  assert.equal(await charts.first().locator('b').innerText(),'—');
  assert.match(await cpu.getAttribute('aria-valuetext'),/Нет замера|No sample/);
  await temperature.press('End');
  assert.equal(await cpu.getAttribute('aria-valuenow'),'6');
  await cpu.hover({position:{x:1,y:5}});
  assert.equal(await temperature.getAttribute('aria-valuenow'),'1');
  await cpu.evaluate(el=>el.dispatchEvent(new PointerEvent('pointerdown',{pointerType:'touch',clientX:el.getBoundingClientRect().right})));
  assert.equal(await temperature.getAttribute('aria-valuenow'),'6');
  assert.match(await page.locator('[data-perf-note]').innerText(),lang==='ru'?/загрузка процессора/:/High CPU/);
  await fit(page,'#mon-performance,.perf-charts,figure,.perf-save');
  await page.click('[data-period=day]');
  const single=charts.first().locator('.traffic-line');
  await single.waitFor({state:'attached'});
  assert.equal(await single.evaluate(el=>getComputedStyle(el).strokeLinecap),'round','an isolated zero-length path needs round caps');
  assert.match(await single.getAttribute('d'),/^M[0-9. ]+h0$/);
  assert.equal(await page.locator('[data-perf-note]').count(),0,'stale CPU must not raise a current alarm');
  assert.match(await page.innerText('[data-memory-watch]'),lang==='ru'?/Нагрузка различается.*скорость трафика/:/Load differs.*traffic rate/);
  assert.equal(await page.locator('[data-memory-watch] .mon-attention').count(),0,'changed load must suspend memory warnings');
  await page.click('[data-period=week]');
  await toggle.waitFor();
  assert.equal(await charts.locator('svg').count(),0);
  assert.equal(await toggle.isChecked(),false);
  assert.match(await confirm(page,false),/Entware/);
  assert.equal(await toggle.isChecked(),false);
  assert.deepEqual(state.writes,[]);
  await confirm(page,true);
  await page.waitForSelector('#mon-archive:checked:enabled');
  assert.match(await page.locator('#mon-performance').innerText(),/(Восстановлено|Restored) 3/);
  assert.match(await confirm(page,false),/Удалить|Delete/);
  assert.equal(await toggle.isChecked(),true);
  assert.equal(state.writes.length,1);
  await confirm(page,true);
  await page.waitForSelector('#mon-archive:not(:checked):enabled');
  assert.deepEqual(state.writes,[true,false].map(enabled=>({method:'POST',csrf:'test',body:{enabled,confirm:true,epoch,revision:enabled?'initial':'next'}})));
 });
}

test('list archives need separate consent and do not change device archives',async t=>{
 const {page,state}=await monitor(t,360,'ru');
 assert.equal(await page.locator('#mon-list-archive').count(),0);
 await confirm(page,true);
 await page.waitForSelector('#mon-list-archive:not(:checked)');
 page.once('dialog',d=>d.dismiss());await page.click('#mon-list-archive');
 assert.equal(state.writes.length,1);
 for(const lists of [true,false]){
  page.once('dialog',d=>d.accept());await page.click('#mon-list-archive');
  await page.waitForSelector('#mon-list-archive:enabled'+(lists?':checked':':not(:checked)'));
  assert.deepEqual(state.writes.at(-1).body,{enabled:true,lists,confirm:true,revision:'next',epoch});
  assert.equal(await page.isChecked('#mon-device-archive'),false);
  await fit(page,'#mon-performance');
 }
});
for(const lang of ['ru','en'])test('visibility and disconnect archive explicitly enabled and removable '+lang,async t=>{
 const {page,state}=await monitor(t,320,lang);
 assert.equal(await page.locator('#mon-event-archive').count(),0);
 await confirm(page,true);
 await page.waitForSelector('#mon-event-archive:not(:checked)');
 page.once('dialog',d=>d.dismiss());await page.click('#mon-event-archive');
 assert.equal(state.writes.length,1);
 for(const events of [true,false]){
  let prompt='';
  page.once('dialog',d=>{prompt=d.message();return d.accept()});
  await page.click('#mon-event-archive');
  await page.waitForSelector('#mon-event-archive:enabled'+(events?':checked':':not(:checked)'));
  assert.match(prompt,events?/IP/:/Удалить|Delete/);
  if(events)assert.match(await page.innerText('#mon-performance'),/событий · 6|events · 6/);
  assert.deepEqual(state.writes.at(-1).body,{enabled:true,events,confirm:true,revision:'next',epoch});
  assert.equal(await page.isChecked('#mon-list-archive'),false);
  await fit(page,'#mon-performance');
 }
});
for(const lang of ['ru','en'])test('map journal uses independent consent '+lang,async t=>{
 const {page,state}=await monitor(t,320,lang);
 assert.equal(await page.locator('#mon-path-archive').count(),0);
 await confirm(page,true);
 const el='#mon-path-archive';
 await page.waitForSelector(el+':not(:checked)');
 page.once('dialog',d=>d.dismiss());await page.click(el);
 assert.equal(state.writes.length,1);
 for(const paths of [true,false]){
  let prompt='';
  page.once('dialog',d=>{prompt=d.message();return d.accept()});
  await page.click(el);
  await page.waitForSelector(el+':enabled'+(paths?':checked':':not(:checked)'));
  assert.match(prompt,paths?/256.*128.*IP/:/Удалить|Delete/);
  if(paths)assert.match(await page.innerText('#mon-performance'),/карте · 7|events · 7/);
  assert.deepEqual(state.writes.at(-1).body,{enabled:true,paths,confirm:true,revision:'next',epoch});
  assert.equal(await page.isChecked('#mon-event-archive'),false);
  await fit(page,'#mon-performance');
 }
});
for(const failure of ['lost',409])test('archive error never replays a POST '+failure,async t=>{
 const {page,state}=await monitor(t,360,'ru');
 state.failure=failure;
 const reads=state.reads;
 state.archive.error=true;state.archive.skipped=2;
 await confirm(page,true);
 await page.locator('#mon-performance [role=alert]').waitFor();
 assert.equal(await page.locator('#mon-archive').isChecked(),false);
 assert.ok(state.reads>reads,'reread server after failed save');
 await page.click('[data-period=day]');
 await page.locator('#mon-archive').waitFor();
 assert.match(await page.locator('#mon-performance').innerText(),/блоков · 2/);
 assert.equal(state.writes.length,1);
});

function report(){
 const slots=Array.from({length:12},()=>({samples:0,up:0,attempts:0,answers:0}));
 slots[6]={samples:1,up:1,attempts:1,answers:1,rtt:20};
 slots[11]={samples:4,up:3,attempts:4,answers:3,rtt:40,metrics:resources};
 return {performance:{at:now,slots},client_version:'1.106.6',uptime:93411,load1:0.36,memory_total:1024**3,memory_available:434*1024**2,routes:[],route_count:0,clients:[],client_count:0};
}
for(const [width,lang] of cases)test('fleet compares four routers without active probes '+lang+' '+width,async t=>{
 const {page}=await setup(t,width,lang);
 const [self,...peers]=['Home','Peer <img src=broken>','Office','Branch'].map((name,i)=>({
  name,id:'router'+i,ip:'100.64.1.'+(i+1),version:'1.49.0',online:true,role:'view',port:8092,status:'ready',report:report()
 }));
 const fleet={realm:'a'.repeat(64),revision:'first',ready:true,self,peers,choices:peers,access:[]};
 await page.route('**/api/fleet',route=>route.fulfill({json:fleet}));
 await page.evaluate(()=>location.hash='fleet');
 await page.click('[data-fleet-tab=performance]');
 const rows=page.locator('.perf-compare tbody tr');
 await rows.first().waitFor();
 assert.equal(await rows.count(),4);
 assert.equal(await rows.locator('svg').count(),8);
 assert.equal(await page.locator('.fleet-trace svg').count(),4);
 assert.equal(await page.locator('.fleet-trace img').count(),0);
 const [file]=await Promise.all([page.waitForEvent('download'),page.click('[data-report]')]);
 assert.match(file.suggestedFilename(),/^TailscaleKeen-.*\.txt$/);
 const body=await require('node:fs/promises').readFile(await file.path(),'utf8');
 assert.match(body,/Home/);assert.match(body,/63[.,]5 °C/);assert.doesNotMatch(body,/100\.64\./);
 assert.equal(await rows.locator('img').count(),0);
 const cells=rows.first().locator('td');
 assert.match(await cells.nth(0).innerText(),/80%/);
 assert.match(await cells.nth(1).innerText(),/35 (мс|ms)/,'weighted latency over replies');
 assert.match(await cells.nth(2).innerText(),/20%/);
 assert.match(await cells.nth(6).innerText(),/12 (МиБ|MiB)/);
 assert.equal((await cells.nth(1).locator('.traffic-line').getAttribute('d')).match(/M/g).length,2);
 await fit(page,'.perf-compare,.perf-compare tr');
 Object.assign(peers[0],{status:'locked',role:'none'});
 Object.assign(peers[1],{status:'legacy',version:'1.39.0'});
 Object.assign(peers[2],{version:'1.48.0',report:{...report(),performance:undefined}});
 await page.click('[data-fleet-refresh]');
 await page.locator('.perf-compare td[colspan]').first().waitFor();
 assert.equal(await rows.locator('svg').count(),2);
 assert.match(await rows.nth(1).innerText(),lang==='ru'?/Нужен доступ/:/Access required/);
 assert.match(await rows.nth(2).innerText(),lang==='ru'?/Нужно обновление/:/Update required/);
 assert.match(await rows.nth(3).innerText(),/1\.49/);
 assert.equal(await rows.locator('img').count(),0);
 await fit(page,'.perf-compare,.perf-compare tr');
});
