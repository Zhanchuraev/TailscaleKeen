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
