const {test,before,after}=require('node:test');
const assert=require('node:assert/strict');
const path=require('node:path');
const {chromium}=require('playwright');
const web=path.resolve(__dirname,'../web'),origin='https://map.test';
let browser;
before(async()=>{browser=await chromium.launch({channel:process.env.TSK_CHROMIUM_CHANNEL})});
after(async()=>{await browser?.close()});

async function fixture(t,width,lang,owner=false){
 const p=await browser.newPage({viewport:{width,height:900},colorScheme:lang==='ru'?'dark':'light'});
 p.setDefaultTimeout(5000);
 const state={epoch:'one',calls:[],remote:[],errors:[],mode:'ok',controller:0};
 const server='https://control.example.org';
 if(owner)await p.addInitScript(server=>localStorage.setItem('ts-panel-admin-v1',JSON.stringify({provider:'headscale',savedToken:'a'.repeat(48),control:server,server})),server);
 t.after(async()=>{await p.context().close();assert.deepEqual(state.errors,[])});
 p.on('pageerror',err=>state.errors.push(err.message));
 const peers=['100.64.1.1','100.64.1.2','127.0.0.1','100.64.1.4','100.64.1.5'].map((ip,i)=>({ID:'p'+i,HostName:'Device <img> '+i,Online:i!==3,Expired:i===4,TailscaleIPs:[ip]}));
 Object.assign(peers[0],{Active:true,CurAddr:'direct',RxBytes:44,TxBytes:0});
 Object.assign(peers[1],{Active:true,Relay:'lab'});
 Object.assign(peers[2],{Active:true,PeerRelay:'relay'});
 for(let i=5;i<30;i++)peers.push({ID:'p'+i,HostName:'Router '+i,Online:true,TailscaleIPs:['100.64.1.'+i]});
 await p.route('**/*',async r=>{
  const q=r.request(),url=new URL(q.url()),send=(json,status=200)=>r.fulfill({json,status});
  if(url.origin!==origin)return r.abort();
  if(url.pathname==='/')return r.fulfill({path:path.join(web,'index.html')});
  if(url.pathname.startsWith('/static/'))return r.fulfill({path:path.join(web,url.pathname.slice(8))});
  switch(url.pathname){
   case '/api/session':return send({version:'1.55.0',authenticated:true,configured:true,user:'fixture',role:owner?'owner':undefined,csrf:'test'});
   case '/api/admin':{
    assert.ok(owner);
    state.controller++;
    assert.deepEqual(q.postDataJSON(),{action:'list',provider:'headscale',server,savedToken:'a'.repeat(48)});
    return send({devices:[{ips:['100.64.1.1'],online:false,lastSeen:'2023-11-14T20:00:00Z'},{name:'controller-only',ips:['100.64.250.3'],online:true}]});
   }
   case '/api/dashboard':return send({panel_version:'1.55.0',config:{port:8092,tun:'opkgtun0'},system:{},devices:{p0:{revision:"test"}},jobs:[],
    tailscale:{monitor_epoch:state.epoch,online:true,backend_state:'Running',prefs:owner?{ControlURL:server}:{},self:{ID:'self',HostName:'Test',TailscaleIPs:['100.64.1.6']},peers}});
   case '/api/update-notices':return send({client:{status:'ok'},panel:{status:'ok'}});
   case '/api/monitor/history':{
    assert.equal(url.searchParams.get('period'),'paths');
    return send({epoch:'one',from:'self',at:1700000000,partial:true,rows:state.localHistory||[],subnets:state.subnets,sites:state.sites,saved:state.saved,restored:state.saved?3:0});
   }
   case '/api/fleet':{
    state.remote.push('find');
    const row={online:true,status:'ready',role:'admin',version:state.version,extras:{topology:true,activePath:true}};
    return send({self:{id:'self'},ready:true,realm:'network',peers:[{...row,id:'p0'},{...row,id:'p1',role:'view'},{...row,id:'p2',extras:undefined},{...row,id:'p3'},{...row,id:'p4'},{...row,id:'p5',status:'locked'},{...row,id:'p6',extras:{probe:true}},...(state.extra||[]).map(id=>({...row,id}))]});
   }
   case '/api/fleet-extra':{
    assert.equal(q.method(),'POST');assert.equal(q.headers()['x-csrf-token'],'test');
    state.remote.push(q.postDataJSON());
    if(state.denied)return send({error:'denied'},403);
    const {source,params}=q.postDataJSON();
    if(['history','history-v2'].includes(params.action))return send({epoch:state.historyEpoch||'one',from:source,at:1700000000,rows:state.remoteHistory||[]});
    if(params.action==='ping')return send({epoch:'one',from:source,to:params.target,at:1700000000,ping:{state:'ok',ms:8.5,path:'derp'}});
    const rows=[{id:'p1',state:'direct'},{id:'p2',state:'idle'},{id:'secret',state:'direct'},{id:'p6',state:'bad'}];
    for(let i=7;i<=17;i++)rows.push({id:'p'+i,state:'derp'});
    return send({epoch:'one',from:'p0',at:1700000000,partial:true,rows});
   }
   case '/api/monitor':return send({epoch:state.epoch,sample:{at:1,data:{metrics:{},routing:{routes:[],complete:true}}},history:{enabled:true,alerts:[]}});
   case '/api/monitor/path-diagnostics':{
    assert.equal(q.method(),'POST');assert.equal(q.headers()['x-csrf-token'],'test');
    const req=q.postDataJSON();
    state.calls.push(req);
    if(state.wait)await state.wait;
    if(state.mode==='empty')return send({});
    if(state.mode==='busy')return send({error:'busy'},503);
    if(req.kind==='dns')return send({...req,at:1,dns:{control:'public',advert:'sink',marker:'matched',process:true}});
    return send({...req,at:1,after:'derp',before:'unknown',tsmp_ms:12,cpu:88,client_cpu:5,
      icmp:state.mode==='ok'?{state:'ok',mtu:1280,confirmed:1240,limit:1280,sent:8,received:6,mean_ms:160,variation_ms:18,checks:[{size:1280,state:'timeout'}]}:{state:'unsupported'}});
   }
   default:return send({},404);
  }
 });

 await p.goto(origin+'/?lang='+lang+'#topology');
 await p.waitForSelector('[data-topo-id]');
 return {p,state};
}
test('Owner explicitly includes Headscale contacts for shared devices only',async t=>{
 const {p,state}=await fixture(t,390,'en',true);
 assert.equal(await p.isChecked('#topo-headscale'),false);
 await p.click('#topo-history');
 await p.getByText('No changes recorded in the available period.').waitFor();
 assert.equal(state.controller,0);
 await p.check('#topo-headscale');
 await p.click('#topo-history');
 await p.getByText(/Last contact with Headscale/).waitFor();
 assert.match(await p.innerText('[data-log]'),/Router and controller disagree/);
 assert.equal(state.controller,1);
 assert.doesNotMatch(await p.innerText('#topo-history-body'),/controller-only|a{48}/);
});
test('Timeline merges confirmed remote recoveries and local prefix changes',async t=>{
 const {p,state}=await fixture(t,390,'en');
 state.version='13.8.0';
 assert.equal(await p.locator('#topo-headscale').count(),0);
 state.remoteHistory=[{at:1699999100,id:'p1',before:'online',after:'offline',recovered:1699999220}];
 state.subnets=[{prefix:'10.3.0.0/24',at:1699999700,recovered:1699999820}];
 await p.click('#topo-history');
 await p.getByText('Subnet returned',{exact:false}).waitFor();
 assert.equal(state.remote[1].params.action,'history-v2');
 assert.match(await p.innerText('#topo-history-body'),/Reconnected/);
 await p.selectOption('[data-kind]','recovered',{force:true});
 assert.equal(await p.locator('.topo-event').count(),1);
 assert.match(await p.innerText('[data-log]'),/2 min 0 s/);
});
test('Topology history groups duplicate losses, compares routers and signs out stale observers',async t=>{
 const {p,state}=await fixture(t,320,'en');
 const loss=(id,at)=>({id,at,before:'online',after:'offline'});
 state.localHistory=[loss('p1',1699999750),loss('self',1699999500),
  {id:'p2',at:1699999650,before:'direct',after:'derp'},{id:'p2',at:1699999710,before:'derp',after:'relay'},
  {id:'p2',at:1699999770,before:'relay',after:'direct'}];
 state.remoteHistory=[loss('p0',1699999560),loss('p1',1699999810),loss('secret',1699999900)];
 assert.deepEqual(state.remote,[]);
 await p.click('#topo-history');
 await p.waitForSelector('.topo-match');
 assert.deepEqual(state.remote,['find',{source:'p0',kind:'topology',params:{action:'history'},realm:'network'}]);
 assert.match(await p.innerText('#topo-history-status'),/Reports · 2.*Incomplete/);
 assert.match(await p.innerText('#topo-history-body'),/Seen by multiple routers/);
 assert.match(await p.innerText('#topo-history-body'),/Another router disconnected/);
 assert.match(await p.innerText('#topo-history-body'),/Peer Relay → Direct/);
 assert.equal(await p.locator('.topo-event').count(),7);
 assert.equal(await p.locator('.topo-flags>div').count(),1);
 assert.match(await p.innerText('.topo-flags'),/Device <img> 2.*Path changes · 3/);
 assert.equal(await p.locator('#topo-history-body img').count(),0);
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 state.historyEpoch='other';
 await p.click('#topo-history');
 await p.getByText(/Reports · 1/).waitFor();
 assert.equal(await p.locator('.topo-match').count(),0);
 assert.match(await p.innerText('#topo-history-status'),/Some panels unavailable/);
});
for(const [width,lang] of [[320,'ru'],[1440,'en']])test('Combined timeline includes sites beyond eight, narrows events and shows measured local traffic '+lang,async t=>{
 const {p,state}=await fixture(t,width,lang);
 state.extra=Array.from({length:9},(_,i)=>'p'+(i+8));
 state.saved=true;
 state.sites=[{id:'p0',rx:1250000,tx:625000,seconds:960,attempts:5,loss:20,latency:17},
  {id:'p1',rx:0,tx:0,seconds:180},{id:'p5',rx:7777777,tx:111111,seconds:300}];
 state.localHistory=[{id:'self',at:1699999900,before:'online',after:'offline',hint:'uplink'}];
 state.remoteHistory=[{id:'p1',at:1699999890,before:'online',after:'offline'},{id:'p2',at:1699999870,before:'derp',after:'direct'}];
 await p.click('#topo-history');
 await p.waitForSelector('#topo-history-body table');
 assert.equal(state.remote.length,11);
 assert.ok(state.remote.slice(1).every(req=>req.params.action==='history'));
 assert.match(await p.innerText('#topo-history-status'),/Восстановлено на этом роутере · 3|Restored locally · 3/);
 const table=p.locator('#topo-history-body table');
 assert.equal(await table.locator('tbody tr').count(),13);
 assert.match(await table.innerText(),/10 (Мбит\/с|Mbps)/);
 assert.match(await table.innerText(),/20% \/ 5/);
 assert.doesNotMatch(await table.innerText(),/Device <img> 5/);
 assert.match(await p.innerText('[data-log]'),/Внешнее подключение|internet uplink/);
 assert.match(await p.innerText('[data-log]'),/Сам узел|The device/);
 await p.selectOption('[data-observer]','p16');
 await p.selectOption('[data-kind]','switch');
 assert.equal(await p.locator('.topo-event').count(),1);
 assert.match(await p.innerText('[data-log]'),/DERP → Direct/);
 await p.selectOption('[data-observer]','self');
 assert.equal(await p.locator('.topo-event').count(),0);
 assert.equal(await p.locator('#topo-history-body img').count(),0);
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 await p.evaluate(()=>{data.tailscale.monitor_epoch='other';topologyPanel.tick()});
 assert.equal(await p.locator('#topo-history-body table').count(),0);
});
for(const [width,lang] of [[320,'ru'],[390,'en']])test('Map only loads shared paths from an authorized observer '+lang,async t=>{
 const {p,state}=await fixture(t,width,lang);
 assert.deepEqual(state.remote,[]);
 await p.click('#topo-find');
 await p.waitForSelector('#topo-read');
 assert.equal(await p.locator('#topo-source option').count(),1);
 assert.equal(await p.inputValue('#topo-source'),'p0');
 assert.deepEqual(state.remote,['find']);
 await p.click('#topo-pair summary');
 await p.selectOption('#topo-b','p1');
 await p.click('#topo-check');
 await p.waitForFunction(()=>document.querySelector('#topo-both').textContent.includes('→'));
 assert.match(await p.innerText('#topo-both'),lang==='ru'?/Напрямую.*\n.*Нет данных/:/Direct.*\n.*No observer/);
 assert.equal(await p.locator('#topo-both img').count(),0);
 assert.equal(state.remote.pop().source,'p0');
 await p.click('#topo-test-pair');
 await p.waitForFunction(()=>document.querySelector('#topo-both').textContent.includes('8.5'));
 assert.match(await p.innerText('#topo-both'),/DERP.*\n.*(Нет разрешения|Test permission)/);
 assert.deepEqual(state.remote.pop(),{source:'p0',realm:'network',kind:'topology',params:{action:'ping',target:'p1'}});
 await p.click('#topo-pair summary');
 await p.click('#topo-read');
 await p.waitForSelector('#topo-links .topo-idle');
 assert.deepEqual(state.remote,['find',{source:'p0',realm:'network',kind:'topology',params:{action:'paths'}}]);
 assert.match(await p.innerText('#topo-feedback'),lang==='ru'?/Неполный/:/Partial/);
 assert.equal(await p.locator('#topo-links img').count(),0);
 assert.equal(await p.locator('#topo-links .topo-direct').count(),1);
 assert.equal(await p.locator('#topo-links .topo-observation').count(),8);
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 await p.click('#topo-after');
 assert.equal(await p.locator('#topo-links .topo-observation').count(),5);
 await p.fill('#topo-query','100.64.1.2');
 assert.equal(await p.locator('#topo-links .topo-direct').count(),1);
 state.denied=true;
 await p.click('#topo-read');
 await p.locator('#topo-read').waitFor({state:'hidden'});
 assert.equal(await p.locator('#topo-links .topo-observation').count(),0);
 state.denied=false;
 await p.click('#topo-find');
 await p.click('#topo-read');
 await p.waitForSelector('#topo-links .topo-idle');
 await p.evaluate(()=>{data.tailscale.monitor_epoch='other';topologyPanel.tick()});
 assert.equal(await p.locator('#topo-source option').count(),0);
 assert.equal(await p.locator('#topo-links .topo-observation').count(),0);
});
for(const [width,lang] of [[320,'ru'],[390,'en'],[1440,'en']])test('Interactive network map '+width,async t=>{
 const {p,state}=await fixture(t,width,lang);
 assert.equal(state.calls.length,0);
 assert.equal(await p.locator('#main.page-topology h1').innerText(),lang==='ru'?'Карта сети':'Network map');
 assert.equal(await p.locator('[data-topo-id]').count(),8);
 assert.equal(await p.locator('#topo img').count(),0);
 for(const type of ['derp','direct','relay','offline'])assert.ok(await p.locator('.topo-'+type).count());
 await p.click('#topo-next');
 assert.ok(await p.locator('[data-topo-id="p8"]').isVisible());
 await p.fill('#topo-search','100.64.1.1');
 await p.selectOption('#topo-filter','direct');
 await p.click('[data-topo-id="p0"]');
 await p.click('#topo-ping');
 await p.waitForFunction(()=>document.querySelector('#topo-result').textContent.includes('160'));
 assert.deepEqual(state.calls,[{id:'p0',kind:'path',epoch:'one'}]);
 await p.waitForTimeout(300);
 await p.evaluate(()=>{data.tailscale.peers[0].RxBytes+=500;topologyPanel.tick()});
 assert.equal(await p.locator('.topo-rx').count(),1);
 assert.equal(await p.locator('.topo-tx').count(),0);
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 await p.click('#topo-manage');
 await p.waitForSelector('#device-dialog[open]');
 await p.keyboard.press('Escape');
 await p.evaluate(()=>{data.tailscale.monitor_epoch='other';topologyPanel.tick()});
 assert.ok(await p.locator('#topo-detail').isHidden());
 assert.equal(await p.locator('.topo-rx').count(),0);
});
