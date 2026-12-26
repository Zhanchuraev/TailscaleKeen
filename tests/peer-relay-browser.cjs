const {before,after,test}=require('node:test');
const assert=require('node:assert/strict');
const path=require('node:path');
const {chromium}=require('playwright');
const web=path.resolve(__dirname,'../web'),origin='http://relay.test';
let browser;
before(async()=>{browser=await chromium.launch({channel:process.env.TSK_CHROMIUM_CHANNEL})});
after(async()=>{await browser?.close()});

async function fixture(t,width,lang,config={}){
 const p=await browser.newPage({viewport:{width,height:900},colorScheme:lang==='ru'?'dark':'light'});
 p.setDefaultTimeout(5000);
 const state={calls:[],errors:[],allowed:['a','b'],fail:false};
 const view={epoch:'one',revision:'rev',self:'100.64.1.1',supported:true,complete:true,online:true,port:-1,sessions:0,
  peers:[{name:'Phone <img>',ip:'100.64.1.2',id:'a'},{name:'Laptop',ip:'100.64.1.3',id:'b'}],...config};
 t.after(async()=>{await p.context().close();assert.deepEqual(state.errors,[])});
 p.on('pageerror',err=>state.errors.push(err.message));
 await p.route('**/*',async r=>{
  const q=r.request(),url=new URL(q.url()),send=(json,status=200)=>r.fulfill({json,status});
  if(url.origin!==origin)return r.abort();
  if(url.pathname==='/')return r.fulfill({path:path.join(web,'index.html'),headers:{'Content-Security-Policy':"default-src 'self'; style-src 'self'; script-src 'self'; img-src 'self' data:"}});
  if(url.pathname.startsWith('/static/'))return r.fulfill({path:path.join(web,url.pathname.slice(8))});
  switch(url.pathname){
   case '/api/session':return send({version:'1.55.0',authenticated:true,configured:true,user:'fixture',csrf:'test'});
   case '/api/dashboard':return send({panel_version:'1.55.0',config:{port:8092,tun:'opkgtun0'},system:{},devices:{},jobs:[],
    tailscale:{monitor_epoch:'one',online:true,backend_state:'Running',prefs:{},self:{ID:'self',HostName:'Test',TailscaleIPs:[view.self]},peers:[]}});
   case '/api/update-notices':return send({client:{status:'ok'},panel:{status:'ok'}});
   case '/api/monitor':return send({epoch:'one',sample:{at:1,data:{metrics:{},routing:{routes:[],complete:true}}},history:{enabled:true,alerts:[]}});
   case '/api/monitor/relay':{
    if(q.method()==='GET')return send(view);
    assert.equal(q.headers()['x-csrf-token'],'test');
    const req=q.postDataJSON();
    state.calls.push(req);
    if(req.action==='inspect')return state.inspectFailed?send({error:'WhoIs unavailable'},409):send({...view,allowed:state.allowed});
    if(state.fail)return send({error:'Conflict'},409);
    view.revision='next';view.active=req.port>0;view.port=req.port;
    view.traffic={bytes:6100,packets:312};view.metrics={bytes:16100,packets:512};
    return send(view);
   }
   default:return send({},404);
  }
 });
 await p.goto(origin+'/?lang='+lang+'#monitor');
 await p.locator('[data-mon=relay]').click();
 await p.locator('[data-relay-refresh]').waitFor();
 return {p,state};
}

for(const [width,lang] of [[320,'ru'],[390,'en'],[1024,'ru'],[1440,'en']])test('Peer Relay draft, mismatch, enable and disable '+width,async t=>{
 const {p,state}=await fixture(t,width,lang);
 assert.equal(state.calls.length,0);
 assert.equal(await p.locator('#peer-relay img').count(),0);
 const choose=i=>p.locator('#peer-relay .check-row').nth(i).click();
 const start=p.locator('[data-relay-start]');
 await choose(0);
 assert.deepEqual(JSON.parse(await p.locator('[data-relay-json]').textContent()),{src:['100.64.1.2'],dst:['100.64.1.1'],app:{'tailscale.com/cap/relay':[]}});
 assert.ok(await start.isDisabled());
 await p.locator('[data-relay-inspect]').click();
 await p.locator('[data-relay-summary]').filter({hasText:lang==='ru'?'различаются':'differ'}).waitFor();
 assert.deepEqual(state.calls,[{epoch:'one',revision:'rev',action:'inspect'}]);
 assert.ok(await start.isDisabled());
 await choose(1);
 await p.locator('#peer-relay input[name=port]').fill('40123');
 await start.click();
 await p.locator('[data-relay-back]').click();
 assert.equal(state.calls.length,1);
 await start.click();
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 await p.locator('[data-relay-apply]').click();
 await p.locator('[data-relay-stop]').waitFor();
 assert.deepEqual(state.calls[1],{epoch:'one',revision:'rev',action:'apply',port:40123,ids:['a','b'],confirm:true});
 assert.match(await p.locator('#mon-content').innerText(),/312/);
 await p.locator('[data-relay-stop]').click();
 await p.locator('[data-relay-apply]').click();
 await start.waitFor();
 assert.deepEqual(state.calls[2],{epoch:'one',revision:'next',action:'apply',port:-1,ids:[],confirm:true});
});

test('Peer Relay unsupported or disabled by policy',async t=>{
 const {p,state}=await fixture(t,390,'en',{blocked:true,port:0});
 assert.equal(await p.locator('[data-relay-start]').count(),0);
 assert.equal(await p.locator('[data-relay-inspect]').count(),0);
 assert.ok(await p.locator('[data-relay-stop]').isVisible());
 assert.equal(state.calls.length,0);
});

test('Peer Relay rejects stale revision without retrying',async t=>{
 const {p,state}=await fixture(t,390,'en');
 state.fail=true;
 await p.locator('[data-relay-inspect]').click();
 await p.locator('[data-relay-start]').click();
 await p.locator('[data-relay-apply]').click();
 await p.locator('#mon-content [role=alert]').waitFor();
 await p.locator('[data-relay-refresh]').click();
 await p.locator('[data-relay-start]').waitFor();
 assert.equal(state.calls.length,2);
});

test('Peer Relay can stop after an unavailable grant check',async t=>{
 const {p,state}=await fixture(t,390,'en',{active:true,port:40000});
 state.inspectFailed=true;
 await p.locator('[data-relay-inspect]').click();
 await p.locator('[data-relay-summary]').filter({hasText:'Grant check failed'}).waitFor();
 await p.locator('[data-relay-stop]').click();
 await p.locator('[data-relay-apply]').click();
 await p.locator('[data-relay-start]').waitFor();
 assert.equal(state.calls.length,2);
 assert.equal(state.calls[1].port,-1);
});
