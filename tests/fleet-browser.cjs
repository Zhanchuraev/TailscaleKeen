const {test}=require('node:test');
const assert=require('node:assert/strict');
const {fixture,capture}=require('./serve-browser.cjs');

const report={client_version:'1.106.6',uptime:93411,load1:0.36,memory_total:1024**3,memory_available:434*1024**2,accept_routes:true,accept_dns:true,exit_advertised:false,exit_selected:false,allow_lan:false,shields_up:false,no_snat:false,routes:['192.168.10.0/24'],route_count:1};
const base={ip:'100.64.1.1',name:'Home gateway',id:'self1',version:'1.35.0',online:true,role:'wake',port:8092,status:'ready',report};
const office={...base,id:'peer1',ip:'100.64.1.2',name:'Office',report:{...report,accept_dns:false,load1:1.75},compare:{differences:['accept_dns'],overlaps:[{local:'192.168.10.0/24',remote:'192.168.10.0/24',duplicate:true}]}};
const locked={...base,id:'peer2',ip:'100.64.1.3',name:'Warehouse',status:'locked',role:'none',report:undefined};
const target='5'.repeat(64);
const clients=[{name:'PC',mac:'00:11:22:33:44:55',online:false,ip:'192.168.10.55',wake:target,segment:'LAN'},
 {name:'Test <a> laptop',mac:'00:11:22:33:44:56',online:true,ip:'192.168.10.56',wake:'0'.repeat(64),segment:'Ethernet'}];
async function start(t,lang,custom={}){
 const run=await fixture(t,lang),{page}=run;
 const state={realm:'scope1',revision:'rev1',ready:true,self:base,peers:[office,locked,{...locked,id:'peer3',name:'Temporary',ip:'100.64.1.4',online:false,status:'offline'}],choices:[office,locked],access:[],...custom};
 const reads=[];
 page.setDefaultTimeout(7500);
 await page.route('**/api/fleet',route=>route.fulfill({json:state}));
 await page.route('**/api/fleet-read',route=>{
  assert.equal(route.request().headers()['x-csrf-token'],'test');
  const q=route.request().postDataJSON(),r=[state.self,...state.peers].find(x=>x.id===q.source);
  reads.push(q);
  return route.fulfill({json:{...r,report:{...r.report,clients,client_count:clients.length}}});
 });
 await page.evaluate(()=>location.hash='fleet');
 await page.waitForSelector('[data-fleet-open]');
 return {...run,state,reads};
}
const wake='[data-fleet-wake]';
const openOffice='[data-fleet-open=peer1]';
const select='[data-fleet-select]';
const review='#fleet-access [type=submit]';
async function fits(page,shot){
 for(const width of [320,390,800,1024,1440]){
  await page.setViewportSize({width,height:900});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true,'overflow '+width);
  assert.equal(await page.evaluate(()=>Array.from(document.querySelectorAll('#fleet-content .table-wrap')).every(x=>x.scrollWidth<=x.clientWidth+1)),true,'table overflow '+width);
  if(shot&&width===390){
   await page.emulateMedia({colorScheme:'dark'});
   await capture(page,shot+'-mobile');
   await page.emulateMedia({colorScheme:'light'});
  }
 }
}
for(const lang of ['ru','en'])test('Quick actions respect access, support keyboard and return to the comparison '+lang,async t=>{
 const metrics=ms=>({at:1750000000,slots:Array.from({length:12},()=>({samples:1,up:1,attempts:1,answers:1,rtt:ms}))});
 const self={...base,report:{...report,performance:metrics(20)}};
 const remote={...office,name:'LongRouter'.repeat(7),report:{...report,performance:metrics(80)}};
 const {page,reads,plans}=await start(t,lang,{self,peers:[remote,locked]});
 const menu=page.locator('.fleet-quick[data-router=peer1]'),summary=menu.locator('summary');
 assert.equal(await page.locator('.fleet-quick').count(),2);
 assert.deepEqual(await menu.locator('button').evaluateAll(nodes=>nodes.map(b=>b.dataset.fleetQuick)),['clients','routes']);
 await summary.press('Enter');
 await fits(page,'quick-'+lang);
 await summary.press('Tab');
 await page.keyboard.press('Escape');
 assert.equal(await menu.evaluate(m=>m.open),false);
 assert.equal(await summary.evaluate(b=>b===document.activeElement),true);
 assert.deepEqual(reads,[]);
 await page.click('[data-fleet-tab=performance]');
 await page.locator('[data-latency-scale]').waitFor();
 assert.match(await page.innerText('[data-latency-scale]'),/0–80 (мс|ms)/);
 const latency=page.locator('.perf-compare td:nth-child(3) .traffic-line');
 assert.match(await latency.first().getAttribute('d'),/^M0\.00 42\.50/);
 assert.match(await latency.last().getAttribute('d'),/^M0\.00 5\.00/);
 await summary.press('Space');
 await fits(page);
 await menu.locator('[data-fleet-quick=routes]').press('Enter');
 await page.waitForSelector('[data-fleet-view=routes][aria-pressed=true]:focus');
 assert.deepEqual(reads,[{realm:'scope1',source:'peer1'}]);
 await page.click('[data-fleet-back]');
 await page.waitForSelector('.perf-compare [data-router=peer1] summary:focus');
 assert.deepEqual(plans,[]);
});
test('Fleet opens a router without a new login. Remote Wake uses its target and requires explicit review',async t=>{
 const {page,plans,applied,reads}=await start(t,'ru');
 assert.match(await page.textContent('#fleet-content'),/Нужен доступ/);
 assert.equal(await page.locator('[data-fleet-open=peer2]').count(),0);
 assert.equal(await page.locator('[data-fleet-hidden] table').isVisible(),false);
 await fits(page,'fleet');
 await capture(page,'fleet');
 await page.click(openOffice);
 await page.waitForSelector(wake);
 assert.deepEqual(reads,[{realm:'scope1',source:'peer1'}]);
 assert.equal(await page.locator(wake).count(),1);
 assert.equal(await page.locator('.fleet-clients a').count(),0);
 await page.fill('[data-fleet-query]','laptop');
 assert.equal(await page.isVisible(wake),false);
 await page.fill('[data-fleet-query]','');
 await fits(page,'fleet-details');
 await capture(page,'fleet-details');
 await page.click(wake);
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'fleet-wake',params:{realm:'scope1',source:office.id,target}}]);
 assert.deepEqual(applied,[]);
});
test('Switch between panels, compare routes and settings, then review local Wake',async t=>{
 const {page,plans}=await start(t,'en');
 await page.click(openOffice);
 await page.click('[data-fleet-view=routes]');
 assert.match(await page.textContent('.fleet-overlaps tbody'),/Exact/);
 await page.click('[data-fleet-view=settings]');
 assert.match(await page.textContent('.fleet-diff'),/Accept DNS/);
 await fits(page);
 await page.selectOption(select,'self1');
 await page.click('[data-fleet-view=clients]');
 await page.route('**/api/actions/plan',route=>{
  assert.equal(route.request().headers()['x-csrf-token'],'test');
  plans.push(route.request().postDataJSON());
  return route.fulfill({json:{id:'local-wake',action:'wake',message:'Wake',changes:[],commands:[],device:{...clients[0],id:target,state:'offline'}}});
 });
 await page.click(wake);
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'wake',params:{target}}]);
});
test('Incoming permissions are explicit, preserve disconnected grants and remain editable in both layouts',async t=>{
 const {page,plans,applied}=await start(t,'en',{access:[{id:'gone',role:'view'}]});
 await page.click('[data-fleet-tab=access]');
 assert.equal(await page.isDisabled(review),true);
 await page.selectOption('select[aria-label="Office"]','wake');
 await page.selectOption('select[aria-label="Warehouse"]','view');
 await page.fill('[data-fleet-query]','office');
 assert.equal(await page.isVisible('select[aria-label="Warehouse"]'),false);
 await page.fill('[data-fleet-query]','');
 await fits(page,'fleet-access');
 await capture(page,'fleet-access');
 await page.click(review);
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'fleet-access',params:{revision:'rev1',grants:[{id:'gone',role:'view'},{id:'peer1',role:'wake'},{id:'peer2',role:'view'}]}}]);
 assert.deepEqual(applied,[]);
});
test('Read-only access never offers a Wake action. Untrusted peer names and addresses cannot create links',async t=>{
 const {page,plans}=await start(t,'en',{peers:[{...office,role:'view'},{...locked,ip:'127.0.0.1',name:'<a href="/">oops</a>'},{...locked,id:'rogue',ip:'100.64.0.1@invalid.test'}]});
 assert.equal(await page.locator('#fleet-content a').count(),1);
 assert.equal(await page.getAttribute('.fleet-link','href'),'http://100.64.1.2:8092/');
 await page.click(openOffice);
 await page.waitForSelector('.fleet-clients');
 assert.equal(await page.locator(wake).count(),0);
 assert.deepEqual(plans,[]);
});
test('A late or mismatched response cannot open a different router',async t=>{
 const {page,plans}=await start(t,'ru');
 await page.route('**/api/fleet-read',route=>route.fulfill({json:{...office,id:'other',report:{...report,clients}}}));
 await page.click(openOffice);
 await page.waitForFunction(()=>document.querySelector('[data-fleet-status]').textContent.includes('недоступен'));
 assert.equal(await page.locator(wake).count(),0);
 assert.deepEqual(plans,[]);
});
test('Realm or account changes discard permissions and never submit the old editor',async t=>{
 const {page,plans}=await start(t,'en');
 await page.click('[data-fleet-tab=access]');
 await page.selectOption('select[aria-label="Office"]','wake');
 assert.equal(await page.isDisabled(review),false);
 await page.evaluate(()=>{
  data.list_realm='other';
  document.querySelector('#fleet-access').requestSubmit();
  clearNetworkView();
 });
 assert.equal(await page.locator('#fleet-access').count(),0);
 assert.deepEqual(plans,[]);
});
test('Disconnected panels allow revoking permissions but cannot add or escalate them',async t=>{
 const {page,plans}=await start(t,'ru',{ready:false,access:[{id:'peer1',role:'view'}]});
 await page.click('[data-fleet-tab=access]');
 assert.equal(await page.locator('select[aria-label="Office"] option[value=wake]').count(),0);
 assert.equal(await page.isDisabled('select[aria-label="Warehouse"]'),true);
 await page.selectOption('select[aria-label="Office"]','none');
 await page.click(review);
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'fleet-access',params:{revision:'rev1',grants:[]}}]);
});
test('Tabs share one in-flight fleet refresh and use its new permissions',async t=>{
 const {page,state}=await start(t,'en');
 let finish,count=0;
 const hold=new Promise(resolve=>{finish=resolve});
 await page.route('**/api/fleet',async route=>{
  count++;
  await hold;
  await route.fulfill({json:{...state,peers:[{...office,status:'locked',role:'none'}]}}).catch(()=>{});
 });
 const refresh=page.waitForRequest('**/api/fleet');
 await poll(page);
 await refresh;
 await page.click('[data-fleet-tab=performance]');
 await page.locator('.perf-compare').waitFor();
 await page.click('[data-fleet-tab=access]');
 assert.equal(await page.locator('#fleet-access').count(),0);
 await page.click('[data-fleet-tab=routers]');
 await page.locator(openOffice).waitFor();
 await page.evaluate(()=>document.activeElement.blur());
 await poll(page);
 finish();
 await page.waitForSelector('[data-fleet-refresh]:enabled');
 assert.equal(await page.locator(openOffice).count(),0);
 assert.equal(count,1);
});
test('A shared summary is cancelled on realm change and cannot populate a new session',async t=>{
 const {page,state}=await start(t,'en');
 let finish;
 const hold=new Promise(resolve=>{finish=resolve});
 await page.route('**/api/fleet',async route=>{
  await hold;
  await route.fulfill({json:state}).catch(()=>{});
 },{times:1});
 const started=page.waitForRequest('**/api/fleet');
 await poll(page);
 const stale=await started;
 await page.click('[data-fleet-tab=performance]');
 const aborted=page.waitForEvent('requestfailed',{predicate:r=>r===stale});
 await page.evaluate(()=>clearNetworkView());
 await aborted;
 await page.route('**/api/fleet',r=>r.fulfill({json:{...state,realm:'new',peers:[],choices:[]}}));
 await page.evaluate(()=>refresh());
 await page.waitForSelector('[data-fleet-open=self1]');
 finish();
 assert.equal(await page.locator(openOffice).count(),0);
 assert.equal(await page.locator('.perf-compare').count(),0);
});
test('Changing the copy source or topic aborts reads without applying anything',async t=>{
 const {page,plans}=await start(t,'en',{peers:[{...office,role:'admin'}]});
 const settings={accept_dns:false,accept_routes:true,snat:true,stateful:false};
 const waiting=[];
 await page.route('**/api/fleet-control',route=>{
  const {source}=route.request().postDataJSON();
  const answer=()=>route.fulfill({json:{source,revision:'r1',network:{settings},maintenance:{}}}).catch(()=>{});
  if(source===office.id)return answer();
  return new Promise(resolve=>waiting.push(()=>answer().finally(resolve)));
 });
 await page.click('[data-fleet-admin=peer1]');
 const topic='[data-control-content] [name=topic]',source='[data-control-section] [name=source]';
 await page.selectOption(topic,'copy');
 for(const [selector,value] of [[source,''],[topic,'settings']]){
  const started=page.waitForRequest('**/api/fleet-control');
  await page.selectOption(source,base.id);
  const request=await started;
  const aborted=page.waitForEvent('requestfailed',{predicate:r=>r===request});
  await page.selectOption(selector,value);
  await aborted;
  await waiting.shift()();
 }
 assert.equal(await page.locator('[data-copy-status]').count(),0);
 assert.deepEqual(plans,[]);
});
test('Background refresh preserves the chosen router and does not interrupt filtering',async t=>{
 const {page,reads}=await start(t,'ru');
 await page.click(openOffice);
 await page.waitForSelector(wake);
 await page.fill('[data-fleet-query]','laptop');
 await page.evaluate(()=>{
  const now=Date.now();
  Date.now=()=>now+65000;
  document.activeElement.blur();
  fleetPanel.tick();
 });
 assert.equal(await page.inputValue('[data-fleet-query]'),'laptop');
 await page.fill('[data-fleet-query]','');
 await page.evaluate(()=>{document.activeElement.blur();fleetPanel.tick()});
 await page.waitForSelector(wake);
 assert.equal(await page.inputValue(select),'peer1');
 assert.deepEqual(reads,[{realm:'scope1',source:'peer1'},{realm:'scope1',source:'peer1'}]);
});
const selfUpdate={...base,version:'1.36.0',updates:true,official:true};
const allowed={...office,version:'1.36.0',role:'manage',updates:true,official:true};
const allowed2={...allowed,id:'peer4',ip:'100.64.1.5',name:'Shop',role:'update'};
const activeSchedule={enabled:true,kind:'panel',time:'01:50',days:[1,5],ids:['peer1']};
const updatesTab='[data-fleet-tab=updates]';
const checkButton='[data-fleet-check]';
const reviewUpdates='#fleet-updates [type=submit]';
const pick=id=>'[data-fleet-target][value="'+id+'"]';
for(const lang of ['ru','en'])test('Fleet temperatures change per router without leaking offline readings '+lang,async t=>{
 const self={...selfUpdate,report:{...report,recovery:{enabled:false},thermal:{sensor:'SoC',milli_c:73201}}};
 const remote={...allowed,report:{...report,recovery:{enabled:true,thermal:{state:'hot',alert:true,consecutive:3}},thermal:{sensor:'CPU',milli_c:57999}}};
 const restricted={...locked,report:{...report,recovery:{enabled:true,routes:{state:'missing',alert:true}},thermal:{sensor:'CPU',milli_c:99200}}};
 const down={...restricted,id:'off',online:false,status:'offline'};
 const {page}=await start(t,lang,{self,peers:[remote,restricted,down,allowed2]});
 const ru=lang==='ru',label=ru?'Температура':'Temperature';
 const hot=ru?'Высокая температура':'High temperature';
 const summaries=await page.locator('.fleet-routers [data-recovery-summary]').allTextContents();
 assert.deepEqual(summaries,ru?['Восстановление · Выкл.','Восстановление · '+hot]:['Recovery · Off','Recovery · '+hot]);
 const expectedSelf=ru?'73,2 °C · SoC':'73.2 °C · SoC',expectedPeer=ru?'58,0 °C · CPU':'58.0 °C · CPU';
 const text=async selector=>(await page.locator(selector).first().textContent()).replace(/\s+/g,' ');
 const cells=await page.locator(`.fleet-routers td[data-label="${label}"]`).allTextContents();
 assert.deepEqual(cells.map(x=>x.replace(/\s+/g,' ')),[expectedSelf,expectedPeer,'—',ru?'Нет данных':'No data','—']);
 await fits(page);
 await page.click(openOffice);
 await page.waitForSelector('.fleet-stats');
 assert.ok((await text('.fleet-stats')).includes(expectedPeer));
 await page.click('[data-fleet-view=settings]');
 assert.ok((await text('.fleet-settings')).includes(expectedPeer));
 assert.ok((await text('.fleet-settings')).includes(expectedSelf));
 assert.ok((await text('[data-recovery-summary]')).includes(hot));
 await fits(page);
 remote.report.thermal=null;
 await page.click('[data-fleet-refresh]');
 await page.waitForSelector('.fleet-stats');
 assert.ok(!(await text('.fleet-stats')).includes(expectedPeer));
 assert.ok((await text('.fleet-stats')).includes(ru?'Нет данных':'No data'));
 await page.click('[data-fleet-back]');
 assert.ok(!(await text('.fleet-routers')).includes(expectedPeer));
 await page.route('**/api/fleet-updates',route=>route.fulfill({json:{realm:'scope1',revision:'journal1',busy:false,paused:false,schedule:{enabled:false},history:[]}}));
 await page.click(updatesTab);
 await page.waitForSelector(checkButton);
 assert.ok((await text('.fleet-targets')).includes(expectedSelf));
 assert.ok(!(await text('.fleet-targets')).includes(expectedPeer));
 assert.ok(!(await text('.fleet-targets')).includes('99,2'));
});
async function updates(t,lang='ru',custom={},overrides={}){
 const run=await start(t,lang,{self:selfUpdate,peers:[allowed,allowed2,locked,{...locked,id:'node3',ip:'100.64.1.4',online:false,name:'West',status:'offline'}],...custom});
 const {page}=run;
 const queue={realm:'scope1',revision:'journal1',busy:false,paused:false,schedule:{enabled:false},history:[],...overrides};
 const checks=[];
 await page.route('**/api/fleet-updates',route=>route.fulfill({json:queue}));
 await page.route('**/api/fleet-check',route=>{
  assert.equal(route.request().headers()['x-csrf-token'],'test');
  const q=route.request().postDataJSON();
  checks.push(q);
  return route.fulfill({json:{...q,latest:q.kind==='panel'?'1.36.1':'1.107.0'}});
 });
 await page.click(updatesTab);
 await page.waitForSelector(checkButton);
 return {...run,queue,checks};
}
test('Review a batch of panel updates with the current router last and every selected target explicit',async t=>{
 const {page,checks,plans,applied}=await updates(t);
 assert.equal(await page.isDisabled(pick('peer2')),true);
 assert.equal(await page.isDisabled(pick('node3')),true);
 assert.equal(await page.locator('[data-fleet-target]:checked').count(),0);
 assert.equal(await page.isDisabled(reviewUpdates),true);
 await page.click('[data-fleet-all]');
 assert.equal(await page.isDisabled(reviewUpdates),true);
 await page.click(checkButton);
 await page.waitForSelector(reviewUpdates+':enabled');
 assert.deepEqual(checks,[{realm:'scope1',kind:'panel'}]);
 assert.equal(await page.locator('[data-fleet-target]:checked').count(),3);
 await fits(page,'fleet-update');
 await capture(page,'fleet-update');
 await page.click(reviewUpdates);
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'fleet-run',params:{realm:'scope1',kind:'panel',version:'1.36.1',ids:['peer1','peer4','self1']}}]);
 assert.deepEqual(applied,[]);
});
test('Only official clients, capable nodes and older installations qualify for manual updates',async t=>{
 const {page,plans,checks}=await updates(t,'en',{self:base,peers:[allowed,{...allowed2,official:false},{...allowed,id:'old',version:'1.35.0'}, {...allowed,id:'none',updates:undefined},{...allowed,id:'modern',report:{...report,client_version:'1.110.0'}},{...allowed,id:'view',role:'view'}]});
 assert.equal(await page.locator(pick('self1')).count(),0);
 await page.click(checkButton);
 await page.waitForFunction(()=>document.querySelector('[data-fleet-latest]').textContent.includes('1.36.1'));
 await page.selectOption('[data-fleet-kind]','client');
 assert.equal(await page.textContent('[data-fleet-latest]'),'');
 for(const id of ['old','peer4','none','view'])assert.equal(await page.isDisabled(pick(id)),true);
 await page.click('[data-fleet-all]');
 await page.click(checkButton);
 await page.waitForSelector(reviewUpdates+':enabled');
 assert.deepEqual(checks.at(-1),{realm:'scope1',kind:'client'});
 assert.equal(await page.isDisabled(pick('modern')),true);
 assert.equal(await page.isChecked(pick('modern')),false);
 await page.click(reviewUpdates);
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'fleet-run',params:{realm:'scope1',kind:'client',version:'1.107.0',ids:['peer1']}}]);
});
test('A weekly UTC schedule uses reviewed days and selected nodes without performing an update',async t=>{
 const {page,plans,applied,checks}=await updates(t,'en');
 await page.selectOption('[data-fleet-mode]','schedule');
 await page.selectOption('[data-fleet-kind]','client');
 await page.fill('[data-fleet-time]','21:55');
 await page.check(pick('peer4'));
 await page.check(pick('peer1'));
 assert.equal(await page.isDisabled(reviewUpdates),true);
 await page.check('[data-fleet-day][value="7"]');
 await page.check('[data-fleet-day][value="1"]');
 assert.match(await page.textContent('[data-fleet-local]'),/Next run in browser time/);
 await fits(page,'fleet-clock');
 await capture(page,'fleet-clock');
 await page.click(reviewUpdates);
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'fleet-schedule',params:{realm:'scope1',revision:'journal1',schedule:{enabled:true,kind:'client',time:'21:55',days:[1,7],ids:['peer1','peer4']}}}]);
 assert.deepEqual(applied,[]);
 assert.deepEqual(checks,[]);
});
test('Removing a schedule stays possible when a target is gone or access has been revoked',async t=>{
 const {page,plans}=await updates(t,'ru',{ready:false},{schedule:{...activeSchedule,ids:['peer2','missing']}});
 await page.click('[data-fleet-edit]');
 assert.equal(await page.isChecked(pick('missing')),true);
 assert.equal(await page.isDisabled(reviewUpdates),true);
 assert.equal(await page.inputValue('[data-fleet-time]'),'01:50');
 await page.click('[data-fleet-stop]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'fleet-schedule',params:{realm:'scope1',revision:'journal1',schedule:{enabled:false}}}]);
});
test('An old or mismatched release check cannot submit a fleet update',async t=>{
 const {page,plans}=await updates(t);
 await page.route('**/api/fleet-check',route=>route.fulfill({json:{realm:'scope2',kind:'panel',latest:'1.36.2'}}));
 await page.check(pick('peer1'));
 await page.click(checkButton);
 await page.waitForFunction(()=>document.querySelector('[data-fleet-latest]').textContent.includes('Не удалось'));
 assert.equal(await page.isDisabled(reviewUpdates),true);
 assert.deepEqual(plans,[]);
});
test('Only the manage role can combine updates and remote Wake. Incoming update grants require a warning',async t=>{
 const {page,plans}=await start(t,'ru',{peers:[allowed,allowed2]});
 await page.click(openOffice);
 await page.waitForSelector(wake);
 await page.selectOption(select,'peer4');
 await page.waitForFunction(()=>document.querySelector('[data-fleet-select]')?.value==='peer4'&&document.querySelector('#fleet-content .muted').textContent.includes('Просмотр и обновления'));
 assert.equal(await page.locator(wake).count(),0);
 await page.click('[data-fleet-tab=access]');
 assert.equal(await page.isVisible('[data-fleet-grant-warning]'),false);
 await page.selectOption('select[aria-label="Office"]','update');
 await page.selectOption('select[aria-label="Warehouse"]','manage');
 assert.equal(await page.isVisible('[data-fleet-grant-warning]'),true);
 await page.click(review);
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'fleet-access',params:{revision:'rev1',grants:[{id:'peer1',role:'update'},{id:'peer2',role:'manage'}]}}]);
});
const historyItem={kind:'panel',version:'1.36.1',started:1716966810,scheduled:true,status:'running',items:[{id:'peer1',status:'done'},{id:'peer4',status:'running'},{id:'missing',status:'queued'}]};
test('A paused plan retains the schedule and resumes only through confirmation',async t=>{
 const {page,plans,applied}=await updates(t,'en',{},{paused:true,schedule:{...activeSchedule,enabled:false}});
 assert.match(await page.textContent('#fleet-content'),/Schedule paused/);
 assert.match(await page.textContent('.fleet-schedule'),/01:50 UTC · Mon, Fri/);
 assert.match(await page.textContent('.fleet-schedule'),/Office/);
 assert.equal(await page.textContent('[data-fleet-next]'),'');
 assert.equal(await page.textContent('[data-fleet-stop]'),'Delete schedule');
 await fits(page,'fleet-paused');
 await page.click('[data-fleet-resume]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'fleet-schedule',params:{realm:'scope1',revision:'journal1',schedule:activeSchedule}}]);
 assert.deepEqual(applied,[]);
});
test('Editing a paused schedule keeps saved fields and disables stale resume',async t=>{
 const {page,plans}=await updates(t,'ru',{},{paused:true,schedule:{...activeSchedule,enabled:false}});
 await page.click('[data-fleet-edit]');
 assert.equal(await page.isChecked(pick('peer1')),true);
 assert.equal(await page.inputValue('[data-fleet-time]'),'01:50');
 assert.equal(await page.isDisabled('[data-fleet-resume]'),false);
 await page.fill('[data-fleet-time]','02:55');
 assert.equal(await page.isDisabled('[data-fleet-resume]'),true);
 assert.equal(await page.isDisabled(reviewUpdates),false);
 assert.deepEqual(plans,[]);
});
test('Unchanged progress keeps history focus, changed progress is painted even at the same revision',async t=>{
 const {page,queue}=await updates(t,'en',{},{busy:true,history:[structuredClone(historyItem)]});
 const summary=page.locator('[data-fleet-history] summary');
 await summary.focus();
 const reply=page.waitForResponse('**/api/fleet-updates');
 await poll(page);
 await (await reply).finished();
 await page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))));
 assert.ok(await summary.evaluate(el=>document.activeElement===el));
 queue.history[0].items[2].status='failed';
 await poll(page);
 await page.locator('[data-fleet-history] li').filter({hasText:'Failed'}).waitFor();
});
test('The cooldown shows a wait instead of a permission error only on the current target',async t=>{
 const {page,plans,queue}=await updates(t,'en',{},{busy:true,history:[historyItem],waiting_id:'peer4',retry_after:98});
 assert.match(await page.textContent('[data-fleet-wait]'),/Waiting · 98 s/);
 assert.equal(await page.locator('[data-fleet-wait]').count(),1);
 assert.equal(await page.isDisabled(checkButton),true);
 queue.retry_after=91;
 await poll(page);
 await page.waitForFunction(()=>document.querySelector('[data-fleet-wait]')?.textContent.includes('91 s'));
 queue.retry_after=0;
 await poll(page);
 await page.waitForSelector('[data-fleet-wait]',{state:'detached'});
 assert.deepEqual(plans,[]);
});
async function poll(page){
 await page.evaluate(()=>{
  const before=Date.now;
  Date.now=()=>before()+65000;
  try{fleetPanel.tick()}finally{Date.now=before}
 });
}
test('Queue progress, failure and rollback are read-only. Automatic scheduling stays off after failure',async t=>{
 const {page,queue,plans}=await updates(t,'ru',{},{busy:true,schedule:activeSchedule,history:[structuredClone(historyItem)]});
 assert.equal(await page.isVisible('[data-fleet-progress]'),true);
 assert.equal(await page.isDisabled('[data-fleet-stop]'),true);
 assert.equal(await page.isDisabled(checkButton),true);
 assert.match(await page.textContent('[data-fleet-history]'),/В очереди/);
 await fits(page,'fleet-running');
 await capture(page,'fleet-running');
 Object.assign(queue,{busy:false,paused:true,revision:'rev2',schedule:{enabled:false}});
 queue.history[0].status='failed';
 queue.history[0].items[1].status='rolled_back';
 queue.history[0].items[2]={id:'<a>unknown',status:'skipped'};
 await poll(page);
 await page.waitForFunction(()=>document.querySelector('[data-fleet-history]')?.textContent.includes('восстановлена'));
 assert.match(await page.textContent('#fleet-content'),/Расписание отключено/);
 assert.equal(await page.locator('[data-fleet-history] a').count(),0);
 assert.equal(await page.locator('[data-fleet-stop]').count(),0);
 assert.equal(await page.isDisabled(checkButton),false);
 assert.deepEqual(plans,[]);
});
test('Rejected stale schedule never overwrites the new one and retains edits until explicitly refreshed',async t=>{
 const {page,queue,plans}=await updates(t,'en',{},{schedule:activeSchedule});
 await page.click('[data-fleet-edit]');
 await page.fill('[data-fleet-time]','05:20');
 assert.equal(await page.isDisabled(reviewUpdates),false);
 queue.revision='rev2';
 await poll(page);
 await page.waitForSelector('[data-fleet-stale]:visible');
 assert.equal(await page.isDisabled(reviewUpdates),true);
 assert.equal(await page.isDisabled('[data-fleet-stop]'),true);
 assert.equal(await page.inputValue('[data-fleet-time]'),'05:20');
 assert.deepEqual(plans,[]);
});
test('Applying an approved update returns to the Updates tab with its history',async t=>{
 const {page,applied,queue}=await updates(t,'en');
 await page.check(pick('peer1'));
 await page.click(checkButton);
 await page.click(reviewUpdates);
 await page.waitForSelector('#confirm[open]');
 queue.busy=true;queue.history=[historyItem];
 await page.click('#confirm-apply');
 await page.waitForSelector('[data-fleet-progress]:visible');
 assert.deepEqual(applied,[{plan_id:'review'}]);
 assert.equal(await page.getAttribute(updatesTab,'aria-pressed'),'true');
 assert.match(await page.textContent('[data-fleet-history]'),/Queued/);
});
test('A late response to a release check after leaving Updates cannot re-enable an editor',async t=>{
 const {page,plans}=await updates(t,'en');
 let finish;
 const hold=new Promise(resolve=>{finish=resolve});
 await page.route('**/api/fleet-check',async route=>{
  await hold;
  return route.fulfill({json:{realm:'scope1',kind:'panel',latest:'1.37.0'}});
 });
 await page.check(pick('peer1'));
 await page.click(checkButton);
 await page.waitForSelector('[data-fleet-check]:disabled');
 page.once('dialog',dialog=>dialog.accept());
 await page.click('[data-fleet-tab=routers]');
 finish();
 await page.waitForSelector(openOffice);
 await page.click(updatesTab);
 await page.waitForSelector(checkButton);
 assert.equal(await page.isDisabled(reviewUpdates),true);
 assert.equal(await page.textContent('[data-fleet-latest]'),'');
 assert.deepEqual(plans,[]);
});

require('./fleet-control.cjs');

test('Additional permissions are independent of admin, require USB for links and are included in the review',async t=>{
 const {page,plans}=await start(t,'ru',{access:[{id:'peer1',role:'admin'}]});
 await page.click('[data-fleet-tab=access]');
 const row=page.locator('tr').filter({has:page.locator('select[aria-label="Office"]')});
 const box=name=>row.locator('[data-extra-grant='+name+']');
 assert.equal(await row.locator('input:checked').count(),0);
 assert.equal(await box('publish').isDisabled(),true);
 await box('files').check();
 await box('publish').check();
 await box('files').uncheck();
 assert.equal(await box('publish').isChecked(),false);
 await box('services').check();
 await fits(page);
 await page.click(review);
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'fleet-access',params:{revision:'rev1',grants:[{id:'peer1',role:'admin',extras:{services:true}}]}}]);
});
test('Router journal collects only compatible admin sources, filters events and contains no live markup',async t=>{
 const remote={...office,role:'admin',extras:{}};
 const {page}=await start(t,'ru',{peers:[remote,locked,{...office,id:'peer3',name:'View',extras:{files:true}},{...office,id:'peer4',name:'Legacy',role:'admin'},{...remote,id:'peer5',name:'Missing'}]});
 const requests=[];
 await page.route('**/api/fleet-extra',route=>{
  const q=route.request().postDataJSON();requests.push(q.source);
  assert.equal(q.realm,'scope1');assert.equal(q.kind,'journal');
  assert.deepEqual(q.params,{action:'recent'});
  const notice={at:1700000200,kind:'dns',subject:'<b>outside</b>'};
  if(q.source==='peer5')return route.fulfill({status:403,json:{error:'Denied'}});
  return route.fulfill({json:q.source==='self1'?{events:[notice],alerts:[notice],logs:[]}:{alerts:[],events:[],logs:[{at:1700000300,event:'fleet_control_confirm'}]}});
 });
 await page.click('[data-fleet-tab=journal]');
 await page.waitForSelector('.fleet-journal tbody');
 assert.deepEqual(requests.sort(),['peer1','peer5','self1']);
 const rows=page.locator('.fleet-journal tbody tr');
 assert.equal(await rows.count(),2);
 assert.match(await rows.first().textContent(),/Office/);
 assert.equal(await page.locator('.fleet-journal b').count(),0);
 assert.match(await page.textContent('#fleet-content'),/Missing/);
 await fits(page);
 await page.selectOption('[data-journal-type]','alerts');
 assert.equal(await rows.count(),1);
 await page.selectOption('[data-journal-router]','peer1');
 assert.equal(await rows.count(),0);
 await page.click('[data-fleet-tab=routers]');
 await page.click('[data-fleet-open=peer1]');
 await page.waitForSelector('[data-fleet-view=clients]');
 assert.equal(await page.locator('[data-fleet-view=files],[data-fleet-view=services]').count(),0);
});
test('A filtered journal refresh fetches just that router and widening reads fresh entries',async t=>{
 const peers=['one','two','three'].map((id,i)=>({...office,id,name:id,role:'admin',extras:{},ip:'100.64.1.'+(i+2)}));
 const {page}=await start(t,'en',{peers});
 const calls=[];
 await page.route('**/api/fleet-extra',route=>{
  calls.push(route.request().postDataJSON().source);
  return route.fulfill({json:{logs:[],alerts:[],events:[{kind:'dns',at:1700000200,subject:'sample '+calls.length}]}});
 });
 await page.click('[data-fleet-tab=journal]');
 const selector='[data-journal-router]';
 await page.selectOption(selector,'two');
 assert.equal(calls.length,4);
 await page.evaluate(()=>document.activeElement.blur());
 await poll(page);
 await page.locator('[data-journal-rows]').filter({hasText:'sample 5'}).waitFor();
 assert.deepEqual(calls.slice(4),['two']);
 await page.selectOption(selector,'');
 await page.locator('[data-journal-rows]').filter({hasText:'sample 9'}).waitFor();
 assert.deepEqual(calls.slice(5).sort(),['one','self1','three','two']);
 assert.equal(await page.locator('.fleet-journal tbody tr').count(),4);
});
test('Leaving the journal discards late replies',async t=>{
 const {page}=await start(t,'en');
 let release;const delay=new Promise(r=>release=r);
 await page.route('**/api/fleet-extra',async r=>{await delay;await r.fulfill({json:{events:[],alerts:[],logs:[]}}).catch(()=>{})});
 const req=page.waitForRequest('**/api/fleet-extra');
 await page.click('[data-fleet-tab=journal]');await req;
 await page.click('[data-fleet-tab=routers]');release();
 await page.waitForSelector('[data-fleet-open]');
 await page.waitForTimeout(100);
 assert.equal(await page.locator('[data-journal-rows]').count(),0);
});
