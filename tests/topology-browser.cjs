const {test,before,after}=require('node:test');
const assert=require('node:assert/strict');
const path=require('node:path');
const {chromium}=require('playwright');
const web=path.resolve(__dirname,'../web'),origin='http://map.test';
let browser;
before(async()=>{browser=await chromium.launch({channel:process.env.TSK_CHROMIUM_CHANNEL})});
after(async()=>{await browser?.close()});

async function fixture(t,width,lang){
 const p=await browser.newPage({viewport:{width,height:900},colorScheme:lang==='ru'?'dark':'light'});
 p.setDefaultTimeout(5000);
 const state={epoch:'one',calls:[],errors:[],mode:'ok'};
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
   case '/api/session':return send({version:'1.55.0',authenticated:true,configured:true,user:'fixture',csrf:'test'});
   case '/api/dashboard':return send({panel_version:'1.55.0',config:{port:8092,tun:'opkgtun0'},system:{},devices:{p0:{revision:"test"}},jobs:[],
    tailscale:{monitor_epoch:state.epoch,online:true,backend_state:'Running',prefs:{},self:{ID:'self',HostName:'Test',TailscaleIPs:['100.64.1.6']},peers}});
   case '/api/update-notices':return send({client:{status:'ok'},panel:{status:'ok'}});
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
