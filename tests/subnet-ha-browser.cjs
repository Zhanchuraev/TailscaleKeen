const {test,before,after}=require('node:test');
const assert=require('node:assert/strict');
const path=require('node:path');
const {chromium}=require('playwright');
const web=path.resolve(__dirname,'../web'),origin='http://ha.test';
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
   case '/api/monitor/subnet-ha':{
    if(q.method()==='POST'){
     assert.equal(q.headers()['x-csrf-token'],'test');
     const b=q.postDataJSON();state.calls.push(b);
     if(state.fail)return send({error:'busy'},409);
     if(b.action==='set')state.rule={...b,state:'primary',active:b.primary,primary_visible:true,issues:[]};
     if(b.action==='test')Object.assign(state.rule,{state:'backup',active:'p1',last:{at:17000,state:'echo',owner:'p1'}});
     if(b.action==='remove')state.rule=null;
    }
    return send({epoch:'one',revision:'rev',rules:state.rule?[state.rule]:[],limit:16,complete:true,choices:[{prefix:state.prefix||'10.0.0.0/24',via:'p0',primary:true}]});
   }
   default:return send({},404);
  }
 });
 await p.goto(origin+'/?lang='+lang+'#monitor');
 await p.locator('[data-mon=ha]').click();
 await p.locator('[data-ha-add]').waitFor();
 return {p,state};
}
async function prepare(p){
 await p.click('[data-ha-add]');
 const form=p.locator('#ha-form');
 await form.locator('select[name=prefix]').selectOption('10.0.0.0/24',{force:true});
 assert.equal(await form.locator('select[name=primary]').inputValue(),'p0');
 await form.locator('select[name=backup]').selectOption('p1',{force:true});
 await form.locator('input[name=target]').fill('10.0.0.15');
 await form.locator('input[name=same]').check();
 assert.equal(await form.locator('input[name=auto]').isChecked(),false);
 return form;
}
for(const [width,lang] of [[320,'ru'],[390,'en'],[1280,'ru']])test('subnet HA monitoring, test and withdrawal '+width,async t=>{
 const {p,state}=await fixture(t,width,lang);
 const form=await prepare(p);
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 assert.equal(state.calls.length,0);
 await form.locator('button[type=submit]').click();
 const row=p.locator('.ha-row');
 await row.waitFor();
 assert.deepEqual(state.calls,[{epoch:'one',revision:'rev',action:'set',primary:'p0',backup:'p1',prefix:'10.0.0.0/24',target:'10.0.0.15',auto:false,same_site:true}]);
 assert.ok(await p.locator('[data-ha-add]').isDisabled());
 assert.equal(await row.locator('img').count(),0);
 assert.match(await row.innerText(),/не подтверждён|unconfirmed/i);
 p.once('dialog',d=>d.dismiss());
 await row.locator('[data-ha-test]').click();
 assert.equal(state.calls.length,1);
 p.once('dialog',d=>d.accept());
 await row.locator('[data-ha-test]').click();
 await row.getByText(/Получен ответ|Echo reply/).waitFor();
 assert.match(await row.innerText(),/На резервном|On standby/);
 assert.equal(state.calls[1].action,'test');
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 p.once('dialog',d=>d.accept());
 await row.locator('[data-ha-remove]').click();
 await row.waitFor({state:'detached'});
 assert.deepEqual(state.calls[2],{epoch:'one',revision:'rev',prefix:'10.0.0.0/24',action:'remove'});
});
test('IPv6 TCP probes require an explicit port and preserve manual operation',async t=>{
 const {p,state}=await fixture(t,390,'en');
 state.prefix='fd00:1::/64';
 await p.click('[data-ha-refresh]');
 await p.waitForSelector('#ha-msg:empty',{state:'attached'});
 await p.click('[data-ha-add]');
 const form=p.locator('#ha-form');
 await form.locator('[name=prefix]').selectOption(state.prefix,{force:true});
 await form.locator('[name=backup]').selectOption('p1',{force:true});
 await form.locator('[name=target]').fill('fd00:1::2');
 await form.locator('[name=protocol]').selectOption('tcp',{force:true});
 await form.locator('[name=same]').check();
 await form.locator('button[type=submit]').click();
 assert.equal(state.calls.length,0);
 await form.locator('[name=port]').fill('443');
 await form.locator('button[type=submit]').click();
 await p.locator('.ha-row').waitFor();
 assert.match(await p.innerText('.ha-row'),/\[fd00:1::2\]:443 · TCP/);
 assert.equal(state.calls[0].auto,false);
 assert.equal(state.calls[0].port,'443');
 Object.assign(state.rule,{watch:{switched:1100,observed:1220,from:'p1',to:'p0',checked:1220,result:'connected',route:{since:940,recovered:1100}}});
 await p.click('[data-ha-refresh]');
 await p.getByText(/After failover.*TCP connected/).waitFor();
 assert.match(await p.innerText('.ha-row'),/2 min 40 s/);
 assert.equal(state.calls.length,1);
});
test('failed save preserves subnet HA draft without replay',async t=>{
 const {p,state}=await fixture(t,990,'en');
 const form=await prepare(p);
 state.fail=true;
 await form.locator('button[type=submit]').click();
 await p.locator('#ha-msg').filter({hasText:'Unable to refresh'}).waitFor();
 assert.equal(await form.locator('input[name=target]').inputValue(),'10.0.0.15');
 await form.locator('[data-ha-cancel]').click();
 assert.equal(state.calls.length,1);
});
