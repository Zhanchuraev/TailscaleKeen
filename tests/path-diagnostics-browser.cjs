const {test,before,after}=require('node:test');
const assert=require('node:assert/strict');
const path=require('node:path');
const {chromium}=require('playwright');
const web=path.resolve(__dirname,'../web'),origin='http://path.test';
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
 await p.route('**/*',async r=>{
  const q=r.request(),url=new URL(q.url()),send=(json,status=200)=>r.fulfill({json,status});
  if(url.origin!==origin)return r.abort();
  if(url.pathname==='/')return r.fulfill({path:path.join(web,'index.html')});
  if(url.pathname.startsWith('/static/'))return r.fulfill({path:path.join(web,url.pathname.slice(8))});
  switch(url.pathname){
   case '/api/session':return send({version:'1.55.0',authenticated:true,configured:true,user:'fixture',csrf:'test'});
   case '/api/dashboard':return send({panel_version:'1.55.0',config:{port:8092,tun:'opkgtun0'},system:{},devices:{},jobs:[],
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
 await p.goto(origin+'/?lang='+lang+'#monitor');
 await p.locator('[data-mon=path]').click();
 return {p,state};
}

for(const [width,lang] of [[320,'ru'],[390,'en'],[1024,'ru'],[1440,'en']])test('on-demand path diagnostics and control DNS '+width,async t=>{
 const {p,state}=await fixture(t,width,lang);
 assert.equal(state.calls.length,0);
 assert.equal(await p.locator('#diag-peer option').count(),3);
 assert.ok(await p.locator('#diag-go').isDisabled());
 await p.locator('#diag-peer').selectOption('p1');
 await p.locator('#diag-go').click();
 await p.locator('#diag-route-out > dl').waitFor();
 const route=await p.locator('#diag-route-out').innerText();
 assert.match(route,/25%/);assert.match(route,/DERP/);
 await p.locator('#diag-route-out summary').click();
 await p.locator('#diag-dns').click();
 await p.locator('#diag-dns-out dl').waitFor();
 assert.match(await p.locator('#diag-dns-out').innerText(),/192\.0\.2\.123/);
 assert.deepEqual(state.calls,[{epoch:'one',kind:'path',id:'p1'},{epoch:'one',kind:'dns'}]);
 await p.locator('#mon-content details').last().locator('summary').click();
 assert.equal(await p.evaluate(()=>document.documentElement.scrollWidth),width);
 assert.equal(await p.locator('#mon-content img').count(),0);
 await p.locator('#diag-peer').selectOption('p0');
 assert.equal(await p.locator('#diag-route-out').innerText(),'');
 state.mode='unsupported';
 await p.locator('#diag-go').click();
 await p.locator('#diag-route-out > dl').waitFor();
 assert.match(await p.locator('#diag-route-out').innerText(),/ICMP/);
 assert.doesNotMatch(await p.locator('#diag-route-out').innerText(),/100%/);
});

test('cancel, empty response, retry and stale result on profile switch',async t=>{
 const {p,state}=await fixture(t,390,'en');
 const testURL='**/api/monitor/path-diagnostics';
 let release;
 state.wait=new Promise(resolve=>release=resolve);
 await p.locator('#diag-peer').selectOption('p0');
 const first=p.waitForRequest(testURL);
 await p.locator('#diag-go').click();await first;
 assert.ok(await p.locator('#diag-go').isDisabled());
 await p.locator('#diag-cancel').click();release();state.wait=null;
 assert.match(await p.locator('#diag-status').innerText(),/cancelled/);
 for(const [mode,pattern] of [['busy',/busy/],['empty',/incomplete/]]){
  state.mode=mode;
  await p.locator('#diag-go').click();
  await p.locator('#diag-status').filter({hasText:pattern}).waitFor();
 }
 state.mode='ok';
 state.wait=new Promise(resolve=>release=resolve);
 const request=p.waitForRequest(testURL);
 await p.locator('#diag-go').click();await request;
 state.epoch='new';await p.evaluate(()=>refresh(false));release();
 await p.locator('[data-mon=path]').click();
 assert.equal(await p.locator('#diag-route-out').innerText(),'');
 assert.equal(await p.locator('#diag-peer').inputValue(),'');
 assert.equal(state.calls.length,4);
});
