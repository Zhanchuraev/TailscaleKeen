const {test}=require('node:test');
const assert=require('node:assert/strict');
const {fixture,capture}=require('./serve-browser.cjs');

const names={accept_dns:'Принимать DNS',accept_routes:'Принимать маршруты',snat:'SNAT',stateful:'Фильтрация с учётом состояния'};
const flag=v=>v?'Включено':'Выключено';
const control=key=>'[data-batch='+key+']';
const checkbox=i=>'[data-batch-node="'+i+'"]';
const setting=k=>'.fleet-control select[name='+k+']';
const click=(page,key)=>page.click(control(key));
const twice=(page,key)=>page.locator(control(key)).evaluate(el=>{el.click();el.click()});
const finished=page=>page.waitForSelector(control('refresh'));

async function setup(t,opts={}){
 const run=await fixture(t,opts.lang||'en'),{page,plans,applied}=run;
 const self={id:'self1',name:'Home gateway',ip:'100.64.1.1',port:8092,status:'ready',role:'admin',version:'1.47.0',online:true,
  report:{memory_total:10000,memory_available:3700,load1:0.21,route_count:3,client_version:'1.106.6',uptime:158911,alerts:0}};
 const office={...self,id:'office',ip:'100.64.1.2',name:'Office <i>owner</i>'};
 const shop={...self,id:'shop',ip:'100.64.1.3',name:'Shop'};
 const peers=[office,shop,{...shop,id:'guest',ip:'100.64.1.4',name:'Guest',role:'manage'},
  {...shop,id:'old',name:'Offline',ip:'100.64.1.5',online:false,status:'offline'}];
 const fleet={realm:'scope1',revision:'grants1',ready:true,self,peers,choices:peers,access:[]};
 const initial={accept_dns:false,accept_routes:true,snat:true,stateful:false,allow_lan:true,advertise_exit:false,exit_node:'p2'};
 const make=(node,c,settings)=>({revision:c.repeat(64),source:node.id,network:{settings:{...initial,...settings}},pending:null});
 const views={office:make(office,'c',opts.office),shop:make(shop,'d',{...opts.shop,allow_lan:false,exit_node:''})};
 const reads=[],decisions=[],cancelled=[];
 let current,previous;
 const body=route=>{
  assert.equal(route.request().headers()['x-csrf-token'],'test');
  return route.request().postDataJSON();
 };
 await page.route('**/api/fleet',route=>route.fulfill({json:fleet}));
 await page.route('**/api/fleet-control',route=>{
  const q=body(route);
  reads.push(q);
  const view=views[q.source];
  if(opts.drift&&decisions.length)view.network.settings.accept_routes=false;
  if(opts.mismatch&&view.pending)view.pending.id='9'.repeat(32);
  return route.fulfill({json:view});
 });
 await page.route('**/api/actions/plan',route=>{
  const p=body(route);plans.push(p);
  const {source,values}=p.params,peer=peers.find(v=>v.id===source),settings=views[source].network.settings;
  const changes=[{name:'Роутер',before:peer.name,after:peer.ip}];
  for(const [k,v] of Object.entries(values))changes.push({name:names[k],before:flag(settings[k]),after:flag(v)});
  if(opts.badPlan)changes[1].after=changes[1].before;
  current={source,values,id:String(plans.length).repeat(32),job:String(plans.length).repeat(24)};
  return route.fulfill({json:{action:p.action,id:current.id,message:'Review',commands:[],changes}});
 });
 await page.route('**/api/actions/cancel',route=>{
  cancelled.push(body(route));
  return route.fulfill({json:{ok:true}});
 });
 await page.route('**/api/actions/apply',route=>{
  const q=body(route);applied.push(q);
  assert.equal(q.plan_id,current.id);
  const view=views[current.source];
  previous=view.network.settings;
  view.network.settings={...previous,...current.values};
  view.pending={owner:true,failed:false,action:'settings',id:'a'.repeat(32),seconds:opts.seconds||116};
  if(opts.lost)return route.abort();
  return route.fulfill({json:{id:current.job}});
 });
 await page.route('**/api/jobs/*',route=>{
  const result={ok:true,pending:views[current.source].pending};
  return route.fulfill({json:{id:current.job,state:'done',result}});
 });
 await page.route('**/api/fleet-decision',route=>{
  const q=body(route);decisions.push(q);
  const view=views[q.source];
  if(q.decision==='undo')view.network.settings=previous;
  view.pending=null;
  return route.fulfill({json:{ok:true}});
 });
 await page.evaluate(()=>location.hash='fleet');
 await page.click('[data-fleet-tab=batch]');
 await page.waitForSelector(control('review'));
 async function review(){
  await page.check(checkbox(0));
  await page.check(checkbox(1));
  await page.selectOption(setting('accept_dns'),'on');
  await click(page,'review');
 }
 return {...run,views,reads,decisions,cancelled,review};
}

test('admin peers only, group review, exact per-router deltas, no implicit commit or double submit',async t=>{
 const {page,views,plans,applied,reads,decisions,review}=await setup(t,{shop:{accept_dns:true}});
 assert.equal(await page.locator('[data-batch-node]').count(),2);
 assert.equal(await page.locator('.fleet-control span i').count(),0);
 assert.equal(await page.isDisabled(control('review')),true);
 await page.selectOption(setting('snat'),'off');
 await review();
 await page.waitForSelector(control('start'));
 assert.deepEqual(plans,[]);
 assert.deepEqual(reads,[{source:'office',realm:'scope1'},{source:'shop',realm:'scope1'}]);
 await click(page,'back');
 assert.equal(await page.isChecked(checkbox(1)),true);
 assert.equal(await page.inputValue(setting('snat')),'off');
 await click(page,'review');
 await twice(page,'start');
 await page.waitForSelector(control('keep'));
 assert.deepEqual(applied,[{plan_id:'1'.repeat(32)}]);
 assert.deepEqual(plans,[{action:'fleet-control',params:{realm:'scope1',source:'office',action:'settings',revision:'c'.repeat(64),values:{snat:false,accept_dns:true}}}]);
 assert.deepEqual(decisions,[]);
 await twice(page,'keep');
 await page.waitForSelector(control('keep'));
 assert.deepEqual(decisions,[{realm:'scope1',source:'office',id:'a'.repeat(32),decision:'confirm'}]);
 assert.deepEqual(plans[1].params,{realm:'scope1',source:'shop',action:'settings',revision:'d'.repeat(64),values:{snat:false}});
 await click(page,'keep');
 await finished(page);
 assert.match(await page.textContent(control('status')),/saved and verified/);
 assert.equal(applied.length,2);
 assert.equal(decisions.length,2);
 assert.equal(reads.at(-1).source,'shop');
 assert.equal(views.office.network.settings.exit_node,'p2');
 assert.equal(views.shop.network.settings.exit_node,'');
});

test('unchanged routers get no trial, Russian UI fits phone and desktop',async t=>{
 const {page,plans,review}=await setup(t,{lang:'ru',office:{accept_dns:true}});
 for(const width of [320,390,1440]){
  await page.setViewportSize({width,height:900});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 }
 await review();
 await page.waitForSelector(control('start'));
 assert.match(await page.textContent('.fleet-control'),/Без изменений/);
 await click(page,'start');
 await page.waitForSelector(control('undo'));
 await capture(page,'fleet-batch');
 assert.equal(plans.length,1);
 assert.equal(plans[0].params.source,'shop');
 await click(page,'undo');
 await finished(page);
 assert.match(await page.textContent('.fleet-control'),/Настройки возвращены/);
});

for(const decision of ['halt','undo'])test(decision+' stops before the next peer',async t=>{
 const {page,plans,views,review,decisions}=await setup(t);
 await review();
 await click(page,'start');
 await click(page,decision);
 await finished(page);
 assert.equal(plans.length,1);
 assert.equal(views.office.network.settings.accept_dns,decision==='halt');
 assert.equal(decisions[0].decision,decision==='halt'?'confirm':'undo');
 assert.match(await page.textContent('.fleet-control'),/Skipped/);
});

test('an existing trial on the last router blocks the entire group before any plan',async t=>{
 const {page,views,review,plans}=await setup(t);
 views.shop.pending={owner:false,seconds:113};
 await review();
 await finished(page);
 assert.match(await page.textContent(control('status')),/already has a trial/);
 assert.deepEqual(plans,[]);
});

test('all unchanged settings disable start and create no plans',async t=>{
 const {page,review,plans}=await setup(t,{office:{accept_dns:true},shop:{accept_dns:true}});
 await review();
 await page.waitForSelector(control('back'));
 assert.equal(await page.locator(control('start')).count(),0);
 assert.match(await page.textContent(control('status')),/already match/);
 assert.deepEqual(plans,[]);
});

test('leaving the tab invalidates trial buttons without deciding or starting a second router',async t=>{
 const {page,plans,review,decisions}=await setup(t);
 await review();
 await click(page,'start');
 await page.waitForSelector(control('keep'));
 const keep=await page.locator(control('keep')).elementHandle();
 page.once('dialog',d=>d.accept());
 await page.click('[data-fleet-tab=routers]');
 await page.waitForSelector('[data-fleet-admin=office]');
 await keep.evaluate(button=>button.click());
 assert.equal(await page.locator(control('keep')).count(),0);
 assert.equal(plans.length,1);
 assert.deepEqual(decisions,[]);
});

test('polling preserves the draft and active trial, refresh can be declined, a profile switch stops the queue',async t=>{
 const {page,plans,review,decisions,reads}=await setup(t);
 await review();
 await page.waitForSelector(control('start'));
 await page.evaluate(()=>refresh(false));
 assert.equal(await page.evaluate(()=>hasDrafts()),true);
 assert.equal(reads.length,2);
 await click(page,'start');
 await page.waitForSelector(control('keep'));
 await page.evaluate(()=>refresh(false));
 page.once('dialog',d=>d.dismiss());
 await page.click('[data-fleet-refresh]');
 assert.equal(await page.isVisible(control('keep')),true);
 assert.equal(reads.length,3);
 const dashboard=await page.evaluate(()=>data);
 dashboard.tailscale.self.ID='another-profile';
 await page.route('**/api/dashboard',route=>route.fulfill({json:dashboard}));
 await page.evaluate(()=>refresh(false));
 await page.waitForSelector(control('keep'),{state:'detached'});
 assert.equal(plans.length,1);
 assert.deepEqual(decisions,[]);
 assert.equal(await page.evaluate(()=>hasDrafts()),false);
});

for(const failure of ['badPlan','lost','mismatch','seconds','drift'])test(failure+' halts without retrying or touching the next router',async t=>{
 const {page,applied,plans,review,cancelled,decisions}=await setup(t,{[failure]:failure==='seconds'?1:true});
 await review();
 await click(page,'start');
 if(failure==='drift')await click(page,'keep');
 await finished(page);
 assert.match(await page.textContent(control('status')),/Queue stopped/);
 assert.equal(plans.length,1);
 assert.equal(applied.length,failure==='badPlan'?0:1);
 assert.deepEqual(cancelled,failure==='badPlan'?[{plan_id:'1'.repeat(32)}]:[]);
 assert.equal(decisions.length,failure==='drift'?1:0);
});
test('synchronization checks its source, preserves per-router exceptions and never applies to itself',async t=>{
 const {page,plans,applied,reads,views}=await setup(t,{office:{accept_dns:true,stateful:true}});
 for(const i of [0,1])await page.check(checkbox(i));
 await page.selectOption('[data-template-source]','1');
 await click(page,'sync');
 await page.waitForSelector('[data-sync-source]');
 assert.equal(await page.isDisabled(checkbox(0)),true);
 assert.equal(await page.isChecked(checkbox(0)),false);
 assert.equal(await page.isDisabled(setting('stateful')),true);
 await page.click('[data-batch-exclusions] summary');
 await page.check('[data-preserve="1"] [data-preserve-field=stateful]');
 await click(page,'review');
 await page.waitForSelector(control('start'));
 assert.deepEqual(applied,[]);
 await click(page,'start');
 await page.waitForSelector(control('keep'));
 assert.equal(reads.filter(r=>r.source==='office').length,3);
 assert.deepEqual(plans.map(p=>[p.params.source,p.params.values]),[['shop',{accept_dns:true}]]);
 await click(page,'keep');
 await finished(page);
 assert.equal(views.shop.network.settings.exit_node,'');
 assert.equal(views.shop.network.settings.stateful,false);
});
test('synchronization stops before the next plan on source drift, without reverting a confirmed router',async t=>{
 const {page,plans,applied,views,decisions}=await setup(t);
 views.self1={...views.office,source:'self1',network:{settings:{...views.office.network.settings,accept_dns:true}}};
 await click(page,'sync');
 await page.waitForSelector('[data-sync-source]');
 for(const i of [0,1])await page.check(checkbox(i));
 await click(page,'review');await click(page,'start');
 await page.waitForSelector(control('keep'));
 views.self1.network.settings.accept_dns=false;
 await click(page,'keep');
 await finished(page);
 assert.match(await page.innerText(control('status')),/Source settings changed/);
 assert.deepEqual(plans.map(p=>p.params.source),['office']);
 assert.equal(applied.length,1);
 assert.equal(decisions.length,1);
 assert.equal(views.office.network.settings.accept_dns,true);
 assert.equal(views.shop.network.settings.accept_dns,false);
});
test('copy and template · copies only the four portable flags before group review',async t=>{
 const {page,plans,reads}=await setup(t);
 await page.selectOption('[data-template-source]','1');
 await click(page,'copy');
 await page.waitForFunction(()=>document.querySelector('[data-template-note]').textContent.includes('Loaded'));
 assert.equal(await page.inputValue(setting('accept_routes')),'on');
 await page.selectOption(setting('accept_dns'),'');
 await page.click('[data-batch-template] summary');
 await page.fill('[data-template-name]','Office template');
 await click(page,'save');
 const saved=await page.evaluate(()=>JSON.parse(localStorage.getItem(Object.keys(localStorage).find(k=>k.startsWith('tsk-templates-v1:')))));
 assert.deepEqual(saved,[{name:'Office template',flags:{accept_routes:true,snat:true,stateful:false}}]);
 await page.selectOption(setting('snat'),'off');
 await click(page,'copy');
 assert.equal(await page.inputValue(setting('snat')),'on');
 assert.equal(await page.inputValue(setting('accept_dns')),'');
 assert.deepEqual(plans,[]);
 assert.equal(reads.length,1);
});

test('per-router exclusions survive preview and never enter a ticket',async t=>{
 const {page,plans}=await setup(t);
 for(const i of [0,1])await page.check(checkbox(i));
 await page.selectOption(setting('accept_dns'),'on');
 await page.click('[data-batch-exclusions] summary');
 await page.check('[data-preserve="0"] [data-preserve-field=accept_dns]');
 await click(page,'review');await page.waitForSelector(control('start'));await click(page,'back');
 assert.equal(await page.isChecked('[data-preserve="0"] [data-preserve-field=accept_dns]'),true);
 await click(page,'review');await click(page,'start');await page.waitForSelector(control('keep'));
 assert.deepEqual(plans.map(p=>p.params.source),['shop']);
});
test('network checks use only explicit permission and never save settings',async t=>{
 const {page,plans,views}=await setup(t,{shop:{accept_dns:true}});
 views.self1={...views.office,source:'self1'};
 const calls=[];
 await page.route('**/api/fleet-extra',r=>{calls.push(r.request().postDataJSON());return r.fulfill({json:{stage:'done',route:'tun0',source_dev:'eth0',status:200,tls_ms:9}})});
 await page.click('[data-fleet-tab=review]');
 await page.waitForSelector('[data-different=accept_dns]');
 assert.equal(await page.locator('[data-probe-node]').count(),1);
 assert.deepEqual(calls,[]);
 await page.fill('[data-review-site] [name=host]','www.example.org');
 await page.click('[data-review-site] [type=submit]');
 await page.waitForSelector('[data-site-results] tbody');
 assert.match(await page.innerText('[data-site-results]'),/Source interface differs/);
 assert.deepEqual(calls,[{realm:'scope1',source:'self1',kind:'probe',params:{action:'head',host:'www.example.org'}}]);
 await page.setViewportSize({width:320,height:780});
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),true);
 assert.deepEqual(plans,[]);
});

for (const mode of ['confirm','undo','peer failure','incorrect plan','short lease','second confirm fails']) test('Site-to-Site paired leases '+mode,async t=>{
 const {page,views}=await setup(t);
 views.self1=structuredClone(views.office);views.self1.source='self1';
 const ips={office:'100.64.1.2',self1:'100.64.1.1'};
 const nets={office:'192.168.12.0/24',self1:'192.168.10.0/24'};
 const original={};
 for(const id of Object.keys(ips)){
  const net=views[id].network;
  net.routes=['10.0.0.0/24'];net.routes_locked=false;net.settings.accept_routes=false;
  original[id]=structuredClone(net);
 }
 let current,n=0;
 const actions=[],declined=[];
 await page.route('**/api/actions/plan',route=>{
  const {params:q}=route.request().postDataJSON();current=q.source;
  assert.equal(q.action,'site');assert.equal(q.values.local,nets[current]);assert.equal(q.values.remote,nets[q.values.peer]);
  const changes=[{name:'Роутер',before:current,after:ips[current]},
   {name:'Опубликовать',before:'—',after:mode==='incorrect plan'?'10.1.0.0/16':q.values.local},
   {name:'Принимать маршруты',before:'Выключено',after:'Включено'},{name:'SNAT',before:'Включено',after:'Выключено'}];
  return route.fulfill({json:{action:'fleet-control',id:String(++n).repeat(32),message:'preview',changes}});
 });
 await page.route('**/api/actions/apply',route=>{
  if(mode==='peer failure'&&current==='self1')return route.fulfill({status:409,json:{error:'changed'}});
  const v=views[current];actions.push(current);
  v.network.routes.push(nets[current]);Object.assign(v.network.settings,{accept_routes:true,snat:false});
  v.pending={id:String(n).repeat(32),owner:true,failed:false,action:'settings',seconds:mode==='short lease'&&current==='self1'?20:120};
  return route.fulfill({json:{id:String(n).repeat(24)}});
 });
 await page.route('**/api/jobs/*',r=>r.fulfill({json:{id:String(n).repeat(24),state:'done',result:{ok:true,pending:views[current].pending}}}));
 await page.route('**/api/fleet-decision',r=>{
  const q=r.request().postDataJSON(),v=views[q.source];
  assert.equal(q.id,v.pending.id);
  if(mode==='second confirm fails'&&q.source==='self1')return r.fulfill({status:409,json:{error:'changed'}});
  if(q.decision==='undo'){v.network=original[q.source];declined.push(q.source)}
  v.pending=null;return r.fulfill({json:{ok:true}});
 });
 await click(page,'sites');await page.fill('[name=net0]',nets.self1);await page.fill('[name=net1]',nets.office);
 await page.click('[data-site-form] [type=submit]');
 if(mode==='incorrect plan'){
  await page.waitForSelector(control('site-back'));assert.equal(await page.locator(control('site-try')).count(),0);
  assert.deepEqual(actions,[]);return;
 }
 await page.waitForSelector(control('site-try'));assert.deepEqual(actions,[]);
 await click(page,'site-try');
 if(mode!=='peer failure')await click(page,mode==='undo'?'site-undo':'site-keep');
 await finished(page);
 assert.deepEqual(actions,mode==='peer failure'?['office']:['office','self1']);
 if(mode==='second confirm fails'){
  assert.match(await page.innerText('body'),/just one site/);
  assert.equal(views.office.pending,null);
  assert.ok(views.self1.pending);
  return;
 }
 assert.deepEqual(declined,mode==='confirm'?[]:actions);
 for(const id of Object.keys(ips)){
  assert.equal(views[id].pending,null);
  assert.deepEqual(views[id].network.routes,mode==='confirm'?[...original[id].routes,nets[id]]:original[id].routes);
 }
});
