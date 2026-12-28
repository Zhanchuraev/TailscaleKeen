const {test}=require('node:test');
const assert=require('node:assert/strict');
const {fixture,capture}=require('./serve-browser.cjs');
const admin='[data-fleet-admin=office]';
const topic='[data-control-content] [name=topic]';
const review='[data-control-section] button[type=submit]';
const control='[data-control-section]';
const pick=name=>'[data-control-section] [name='+name+']';
const trial={id:'a'.repeat(32),owner:true,seconds:116,action:'settings',failed:false};
async function setup(t,lang='en',role='admin'){
 const run=await fixture(t,lang),{page,plans}=run;
 const self={id:'self1',name:'Home gateway',ip:'100.64.1.1',port:8092,status:'ready',role:'wake',version:'1.40.0',online:true,
  report:{memory_total:10000,memory_available:3700,load1:0.21,route_count:3,client_version:'1.106.6',uptime:158911,alerts:0}};
 const office={...self,id:'office',ip:'100.64.1.2',name:'Office',role,report:{...self.report,alerts:2}};
 const guest={...self,id:'guest',ip:'100.64.1.3',name:'Guest',role:'manage'};
 const fleet={realm:'scope1',revision:'grants1',ready:true,self,peers:[office,guest],choices:[office,guest],access:[]};
 const network={settings:{accept_dns:false,accept_routes:true,snat:true,stateful:false,allow_lan:false,advertise_exit:false,exit_node:''},exits:[{id:'p1',name:'Remote',online:true},{id:'p2',name:'Offline',online:false}],
  routes:['192.168.10.0/24'],routes_locked:false,failover:false,
  devices:[{id:'192.168.10.1 00:11:22:33:44:55',name:'PC',mode:'manual',grouped:false,filtered:false,external:false},
   {id:'192.168.10.2 00:11:22:33:44:66',name:'TV',mode:'all',external:true,grouped:true,limited:true}],
  lists:[{id:'list1',name:'List <b>test</b>',policy:'Provider',enabled:false,available:true},{id:'list2',name:'Wait',available:false,enabled:false}]};
 const maintenance={backups:[{id:'1'.repeat(24),created_at:1701110110}],health_count:0,mtu:1280,alerts:[{kind:'peer',subject:'PC <i>offline</i>',state:'active',at:1701110131}],
  events:[{kind:'dns',subject:'router',state:'recovered',at:1701110132,duration:154}],logs:[{event:'backup_created',at:1701110110}],
  monitor:{at:1701110240,rx:305000,tx:42000,loss:3,latency:24,online:9,total:12}};
 const reply={revision:'123',source:office.id,network,maintenance,pending:null};
 const views=[],decisions=[];
 const payload=route=>{
  assert.equal(route.request().headers()['x-csrf-token'],'test');return route.request().postDataJSON();
 };
 await page.route('**/api/fleet',route=>route.fulfill({json:fleet}));
 await page.route('**/api/fleet-read',route=>{
  const q=payload(route);
  return route.fulfill({json:[self,office,guest].find(x=>x.id===q.source)});
 });
 await page.route('**/api/fleet-control',route=>{
  const q=payload(route);views.push(q);
  if(q.source===self.id)return route.fulfill({json:{...reply,source:self.id,network:{...network,settings:{...network.settings,accept_dns:true,snat:false}}}});
  return route.fulfill({json:reply});
 });
 await page.route('**/api/fleet-decision',route=>{
  decisions.push(payload(route));reply.pending=null;return route.fulfill({json:{ok:true}});
 });
 await page.route('**/api/actions/plan',route=>{
  const action=payload(route);plans.push(action);
  return route.fulfill({json:{action:action.action,id:'review',message:'Review',commands:[],changes:[{name:'Router',before:'Office',after:'100.64.1.2'}]}});
 });
 await page.route('**/api/jobs/result',route=>{
  reply.pending=trial;return route.fulfill({json:{state:'done',label:'Settings',result:{pending:trial,ok:true},log:[]}});
 });
 await page.evaluate(()=>location.hash='fleet');
 await page.waitForSelector('[data-fleet-open=office]');
 return {...run,reply,network,views,decisions};
}
async function fits(page){
 for(const width of [320,390,800,1024,1440]){
  await page.setViewportSize({width,height:890});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true,'overflow '+width);
 }
}
async function switchTo(page,value){
 await page.selectOption(topic,value);
}
test('Local control uses a guarded ticket, survives reload and never exposes maintenance commands',async t=>{
 const {page,plans,decisions}=await setup(t);
 await page.click('[data-fleet-open=self1]');
 await page.click('[data-fleet-view=control]');
 await page.waitForSelector(topic);
 assert.equal(await page.locator(topic+' option[value=restart], '+topic+' option[value=backups]').count(),0);
 await page.uncheck(pick('accept_dns'));await page.click(review);
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans[0].params,{source:'self1',realm:'scope1',revision:'123',action:'settings',values:{accept_dns:false}});
 await page.click('#confirm-apply');await page.waitForSelector('[data-decision=undo]');
 await page.click('[data-control-refresh]');await page.waitForSelector('[data-decision=undo]');
 assert.deepEqual(decisions,[]);
 await page.click('[data-decision=undo]');await page.waitForSelector(topic);
 assert.deepEqual(decisions,[{realm:'scope1',source:'self1',id:trial.id,decision:'undo'}]);
});
test('Batch access, DNS and copying a group submit only selected local clients for a review',async t=>{
 const ctx=await setup(t,'ru'),{page,network,applied}=ctx;
 page.on('dialog',d=>d.accept());
 const ids=network.devices.map(d=>d.id);
 network.devices[1].limited=false;
 network.access={dns:{[ids[0]]:false},policies:[{name:'Home',sources:['gw3'],lists:{},dns:false}],members:{Home:[ids[1]]}};
 await page.click('[data-fleet-tab=dns]');
 await page.click('[data-dns-router="1"]');
 await page.waitForSelector(pick('dns'));
 await page.selectOption(pick('dns'),'on');
 await page.check(pick('client0'));
 await preview(ctx,'devices',{ids:[ids[0]],dns:true});
 await switchTo(page,'devices');
 await page.selectOption(pick('operation'),'deny');
 await page.check(pick('client0'));await page.check(pick('client1'));
 await preview(ctx,'devices',{ids,mode:'deny'});
 await switchTo(page,'policy');await page.selectOption(pick('source'),'self1');
 await page.selectOption(pick('group'),'0');
 assert.equal(await page.isDisabled(pick('client0')),true);
 await preview(ctx,'policy',{from:'self1',revision:'123',name:'Home',ids:[ids[1]]});
 await fits(page);
 assert.deepEqual(applied,[]);
});
test('Editing existing group sources and reversing history both require a fresh reviewed plan',async t=>{
 const ctx=await setup(t),{page,reply,network,applied}=ctx;
 page.on('dialog',d=>d.accept());
 const id='d'.repeat(64);
 network.access={dns:{},policies:[{name:'Home',sources:['gw3'],lists:{},dns:false}],members:{Home:[network.devices[0].id]}};
 reply.history={items:[{id,at:1750000000,kind:'settings',reverted:false,count:1,first:{name:'DNS',before:'On',after:'Off'}}],unavailable:false};
 await page.click(admin);await switchTo(page,'group');
 await page.uncheck(pick('source0'));
 await preview(ctx,'group',{name:'Home',sources:[],dns:false});
 await switchTo(page,'history');await fits(page);
 await preview(ctx,'revert',{id},'[data-revert="0"]');
 assert.deepEqual(applied,[]);
});
test('List exchange binds the reviewed peer and receipt and verifies the draft without publishing',async t=>{
 const {page,plans,applied}=await setup(t);
 await page.route('**/api/session',route=>route.fulfill({json:{configured:true,authenticated:true,csrf:'test',version:'7.0.0',role:'owner'}}));
 await page.reload();
 const calls=[],drafts={},lists=[{name:'Office',entries:['example.org']}];
 await page.route('**/api/route-sync',route=>{
  const q=route.request().postDataJSON();calls.push(q);
  if(q.op==='save')drafts.one={lists,spec:q.spec};
  return route.fulfill({json:q.op==='view'?{realm:'scope1',revision:'rev',drafts,peers:[{id:'office',ip:'100.64.1.2',online:true}]}:
   q.op==='index'?{names:['Office']}:q.op==='preview'?{lists,receipt:'reviewed'}:{saved:true}});
 });
 await page.click(admin);await switchTo(page,'sync');
 await page.selectOption(pick('direction'),'pull');
 await page.click('[data-sync-load]');await page.check(pick('list0'));
 await page.click('[data-sync-preview]');await page.waitForSelector('[data-sync-save]:enabled');
 assert.equal(calls.some(q=>q.op==='save'),false);
 await page.selectOption(pick('hours'),'6');assert.equal(await page.locator('[data-sync-save]').count(),0);
 await page.click('[data-sync-preview]');await page.click('[data-sync-save]');
 await page.getByText('Draft saved and verified.').waitFor();
 assert.deepEqual(calls.filter(q=>q.op==='save'),[{op:'save',revision:'rev',spec:{kind:'pull',peer:'office',names:['Office'],hours:6},receipt:'reviewed',confirm:true}]);
 assert.equal(calls.at(-1).op,'view');
 await fits(page);
 assert.deepEqual(plans,[]);assert.deepEqual(applied,[]);
});
async function preview(ctx,action,values,button=review){
 const {page,plans}=ctx;
 await page.click(button);await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans.at(-1),{action:'fleet-control',params:{realm:'scope1',source:'office',revision:'123',action,values}});
 await page.keyboard.press('Escape');
 await page.waitForSelector('#confirm[open]',{state:'hidden'});
}
test('Fleet publication limits reads to admins, refreshes the selected list by ID and asks for review',async t=>{
 const ctx=await setup(t),{page,views,reply,plans,applied}=ctx;
 await page.click('[data-fleet-tab=publications]');
 const selectList=page.locator('[data-aggregate-rows] tbody tr').filter({hasText:'Office'}).filter({hasText:'List <b>test</b>'});
 await selectList.waitFor();
 assert.deepEqual(views.map(v=>v.source).sort(),['office','self1']);
 assert.equal(await page.locator('[data-aggregate-rows] b').count(),0);
 assert.equal(await page.locator('[data-publication-edit]').count(),2);
 await fits(page);
 await page.selectOption('[name=aggregate-mode]','lists');
 await page.fill('[data-aggregate-search]','provider');
 assert.equal(await page.locator('[data-aggregate-rows] tbody tr').count(),2);
 reply.network.lists.reverse();
 await selectList.locator('button').click();
 await page.waitForSelector(pick('enabled'));
 assert.equal(await page.inputValue(pick('item')),'1');
 assert.deepEqual(views.at(-1),{realm:'scope1',source:'office'});
 assert.deepEqual(plans,[]);
 await page.check(pick('enabled'));
 await preview(ctx,'list',{id:'list1',enabled:true});
 assert.deepEqual(applied,[]);
});
test('Fleet publication never edits a different list when the selected one disappears',async t=>{
 const {page,reply,plans}=await setup(t);
 await page.click('[data-fleet-tab=publications]');
 const list=page.locator('[data-aggregate-rows] tbody tr').filter({hasText:'Office'}).filter({hasText:'List <b>test</b>'});
 await list.waitFor();
 reply.network.lists.shift();
 await list.locator('button').click();
 await page.waitForSelector('[data-control-section] .warn');
 assert.equal(await page.locator(pick('item')).count(),0);
 assert.deepEqual(plans,[]);
 await page.click('[data-fleet-back]');
 await page.selectOption('[name=aggregate-mode]','lan');
 await page.click('[data-publication-edit]');
 await page.waitForSelector(pick('routes'));
 assert.equal(await page.inputValue(pick('routes')),'192.168.10.0/24');
});
test('Existing grants cannot open control. New admin permission explicitly warns before review',async t=>{
 const {page,views,plans}=await setup(t,'ru','manage');
 assert.equal(await page.locator(admin).count(),0);
 await page.click('[data-fleet-open=office]');
 await page.waitForSelector('[data-fleet-view=clients]');
 assert.equal(await page.locator('[data-fleet-view=control]').count(),0);
 assert.deepEqual(views,[]);
 await page.click('[data-fleet-tab=access]');
 assert.equal(await page.isVisible('[data-fleet-admin-warning]'),false);
 await page.selectOption('select[aria-label=Office]','admin');
 assert.equal(await page.isVisible('[data-fleet-admin-warning]'),true);
 await page.click('#fleet-access [type=submit]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans[0].params.grants,[{id:'office',role:'admin'}]);
});
test('Remote edits are reviewed individually. Only an explicit decision can keep settings',async t=>{
 const ctx=await setup(t),{page,views,decisions,plans}=ctx;
 await page.click(admin);await page.waitForSelector(topic);
 assert.deepEqual(views,[{source:'office',realm:'scope1'}]);
 await fits(page);
 await page.check(pick('accept_dns'));await page.click(review);
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans[0].params.values,{accept_dns:true});
 await page.click('#confirm-apply');
 await page.waitForSelector('[data-decision=confirm]');
 assert.deepEqual(decisions,[]);
 assert.match(await page.textContent('[data-trial-time]'),/^1:/);
 assert.equal(await page.isVisible('#job-dialog'),false);
 await fits(page);
 await page.click('[data-decision=confirm]');
 await page.waitForSelector(topic);
 assert.deepEqual(decisions,[{realm:'scope1',source:'office',id:trial.id,decision:'confirm'}]);
});
test('A lost apply response can recover the trial without replaying or confirming the change',async t=>{
 const {page,reply,decisions}=await setup(t);
 let attempts=0;
 await page.route('**/api/actions/apply',route=>{
  attempts++;reply.pending=trial;return route.fulfill({status:502,json:{error:'No response'}});
 });
 await page.click(admin);await page.check(pick('accept_dns'));await page.click(review);
 await page.click('#confirm-apply');await page.waitForSelector('#confirm-apply',{state:'hidden'});
 await page.keyboard.press('Escape');
 await page.waitForSelector('[data-decision=undo]');await page.click('[data-control-refresh]');
 await page.waitForSelector('[data-decision=undo]');
 assert.equal(attempts,1);assert.deepEqual(decisions,[]);
});
test('Other owners, expired trials and failed rollback never allow keeping settings',async t=>{
 const {page,reply,decisions}=await setup(t);
 reply.pending={...trial,owner:false,id:''};await page.click(admin);await page.waitForSelector('[data-trial-time]');
 assert.equal(await page.locator('[data-decision]').count(),0);
 reply.pending={...trial,seconds:0};await page.click('[data-control-refresh]');await page.waitForSelector('[data-decision=confirm]:disabled');
 reply.pending={...trial,failed:true};await page.click('[data-control-refresh]');await page.waitForSelector('[data-decision=undo]:enabled');
 assert.equal(await page.locator('[data-decision=confirm]').count(),0);
 await page.click('[data-decision=undo]');await page.waitForSelector(topic);
 assert.equal(decisions.length,1);assert.equal(decisions[0].decision,'undo');
});
test('Route, device, selected settings and exit controls send only scoped values',async t=>{
 const ctx=await setup(t,'ru'),{page,network}=ctx;
 page.on('dialog',d=>d.accept());
 await page.click(admin);await page.waitForSelector(topic);
 await switchTo(page,'routes');
 await page.fill(pick('routes'),'192.168.1.0/24\n192.168.11.0/24');
 await preview(ctx,'routes',{routes:['192.168.1.0/24','192.168.11.0/24']});
 await switchTo(page,'list');
 assert.equal(await page.locator('[name=item] b').count(),0);
 await page.check(pick('enabled'));await preview(ctx,'list',{id:'list1',enabled:true});
 await page.selectOption(pick('item'),'1');
 await page.waitForSelector(review+':disabled');
 await switchTo(page,'exit');await page.selectOption(pick('mode'),'via');
 assert.equal(await page.isDisabled(review),true);
 await page.selectOption(pick('exit_node'),'p1');await preview(ctx,'settings',{exit_node:'p1',allow_lan:true});
 await switchTo(page,'device');await page.check(pick('external'));await preview(ctx,'device',{id:network.devices[0].id,external:true});
 await page.selectOption(pick('item'),'1');
 assert.equal(await page.locator(pick('external')).count(),0);
 assert.equal(await page.locator(pick('mode')+' option[value=deny]').evaluate(opt=>opt.disabled),true);
 await switchTo(page,'copy');
 assert.equal(await page.locator('[name=source] option').count(),2);
 await page.selectOption(pick('source'),'self1');await page.check(pick('accept_dns'));
 await preview(ctx,'settings',{accept_dns:true});
 await fits(page);
});
test('Admin diagnostics escape remote content, backups and restarts open confirmation only',async t=>{
 const ctx=await setup(t,'ru'),{page,applied}=ctx;
 await page.click(admin);await page.waitForSelector(topic);
 await capture(page,'fleet-control');
 await page.setViewportSize({width:390,height:850});await capture(page,'fleet-control-mobile');
 await switchTo(page,'health');await fits(page);
 assert.match(await page.textContent(control),/Создана копия/);
 assert.equal(await page.locator('.fleet-events i').count(),0);
 await capture(page,'fleet-health');
 await switchTo(page,'backups');await preview(ctx,'backup',{},'[data-backup]');
 const id='1'.repeat(24);await page.selectOption(pick('backup'),id);await preview(ctx,'restore',{backup:id},'[data-restore]');
 await switchTo(page,'restart');
 await preview(ctx,'restart-panel',{},'[data-run=restart-panel]');
 await preview(ctx,'restart-client',{},'[data-run=restart-client]');
 assert.deepEqual(applied,[]);
});
test('A delayed control response cannot expose a previous peer or enable edits after a router switch',async t=>{
 const {page}=await setup(t);
 let release;const delay=new Promise(resolve=>{release=resolve});
 await page.route('**/api/fleet-control',async route=>{await delay;await route.fallback()});
 await page.click(admin);await page.waitForSelector('[data-control-refresh]');
 await page.selectOption('[data-fleet-select]','guest');
 await page.waitForSelector('[data-fleet-view=clients]');
 release();
 await page.waitForTimeout(100);
 assert.equal(await page.locator('[data-control-section]').count(),0);
 assert.equal(await page.locator('[data-fleet-view=control]').count(),0);
});
