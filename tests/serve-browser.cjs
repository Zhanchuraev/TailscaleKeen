const {before,after,test}=require('node:test');
const assert=require('node:assert/strict');
const {chromium}=require('playwright');
const path=require('node:path');
const web=path.resolve(__dirname,'../web'),origin='http://router.test';
let browser;
before(async()=>{browser=await chromium.launch({channel:process.env.TSK_CHROMIUM_CHANNEL});});
after(async()=>{await browser?.close();});

async function fixture(t,lang='en',options={},sessionRole){
 const page=await browser.newPage({viewport:{width:1440,height:910}});
 page.setDefaultTimeout(5000);
 const errors=[],plans=[],applied=[];
 const lan={ip:'100.64.1.1',dns_name:'edge.test',revision:'lan1',warnings:[],
  clients:[{name:'Synology',ip:'192.168.1.10',mac:'00:11:22:33:44:55',online:true,segment:'Home'},{name:'No MAC',ip:'192.168.1.14'}],
  peers:[{id:'p1',name:'Phone',ip:'100.64.1.5',online:true},{id:'p2',name:'Laptop',ip:'100.64.1.6',online:false}],
  rules:[{id:'r1',name:'Home assistant',ip:'192.168.1.10',mac:'00:11:22:33:44:55',port:8123,target_port:8123,protocol:'http',domain:'ha.home.test',
   peers:['p1'],enabled:true,active:true,address:'http://ha.home.test:8123',issue:''}]};
 const checks=[],reads=[];
 const router={service:'',protocol:'http',port:8081,path:'/files/',address:'http://router.example.test:8081/files/',target:'http://127.0.0.1:8000',editable:true};
 const named={...router,service:'svc:docs',port:80,address:'http://docs.example.test/files/'};
 const state={supported:true,services_supported:true,https_supported:true,tagged:true,dns_name:'router.example.test',magic_dns_suffix:'example.test',
  revision:'v1',warnings:[],rules:[router,{...router,port:8443,protocol:'https',address:'https://router.example.test:8443/',editable:false,public:true,reason:'Funnel'},named],
  services:[{service:'svc:docs',advertised:true,approved:false,editable:true}],...options};
 page.on('pageerror',e=>errors.push(e.message));
 t.after(async()=>{await page.context().close();assert.deepEqual(errors,[]);});
 await page.route('**/*',async route=>{
  const r=route.request(),url=new URL(r.url()),p=url.pathname;
  if(url.origin!==origin)return route.abort();
  if(p==='/')return route.fulfill({path:path.join(web,'index.html')});
  if(p.startsWith('/static/'))return route.fulfill({path:path.join(web,p.slice(8))});
  const json=obj=>route.fulfill({json:obj});
  if(p==='/api/session')return json({configured:true,authenticated:true,role:sessionRole,csrf:'test',version:'1.10.0'});
  if(p==='/api/update-notices')return json({client:{status:'ok'},panel:{status:'ok'}});
  if(p==='/api/dashboard')return json({panel_version:'1.10.0',config:{port:8092,tun:'opkgtun0'},system:{architecture:'aarch64',uptime:3662},jobs:[],
   tailscale:{online:true,backend_state:'Running',version:'1.106.6',health:[],self:{HostName:'Router',TailscaleIPs:['100.64.1.1']},prefs:{ControlURL:'https://controlplane.tailscale.com'},peers:[]}});
  if(p==='/api/serve'){
   reads.push(p);
   if(state.fail){state.fail=false;return route.fulfill({status:503,json:{error:'No response'}});}
   return json(state);
  }
  if(p==='/api/lan-services'){
   reads.push(p);
   assert.equal(r.method(),'GET');
   return json(lan);
  }
  if(p==='/api/lan-service-check'){
   assert.equal(r.method(),'POST');
   assert.equal(r.headers()['x-csrf-token'],'test');
   checks.push(r.postDataJSON());
   return json({active:false,reachable:true,dns:'mismatch',latency_ms:4});
  }
  if(p==='/api/actions/plan'){
   assert.equal(r.headers()['x-csrf-token'],'test');
   plans.push(r.postDataJSON());
   return json({id:'review',changes:[{name:'HTTP',before:'',after:'8080'}],commands:[['tailscale','serve','--bg']],message:'Review'});
  }
  if(p==='/api/actions/apply'){
   applied.push(r.postDataJSON());
   state.revision='v2';
   lan.revision='lan2';
   return json({id:'result'});
  }
  if(p==='/api/jobs/result')return json({label:'Serve',state:'done',log:[],result:{}});
  return json({});
 });
 await page.goto(origin+'/?lang='+lang+'#serve');
 return {page,state,plans,applied,lan,reads,checks};
}
async function capture(page,file){
 if(process.env.TSK_REPORT)await page.screenshot({path:path.join(process.env.TSK_REPORT,file+'.png'),fullPage:true,animations:'disabled'});
}
// Other Serve suites can share the browser hooks and isolated API responses
// without registering the tests in this file a second time.
if(require.main!==module){
 module.exports={fixture,capture};
 return;
}
test('router HTTP rule requires review, applies once and reloads the daemon revision',async t=>{
 const {page,plans,applied}=await fixture(t,'ru');
 await page.click('[data-serve=new]');
 await page.fill('[name=target]','8080');
 await page.fill('[name=path]','/docs/');
 assert.equal(await page.textContent('#serve-form output'),'http://router.example.test/docs/ → 127.0.0.1:8080');
 await capture(page,'serve');
 await page.click('#serve-form [type=submit]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'serve',params:{operation:'add',revision:'v1',service:'',port:80,protocol:'http',path:'/docs/',target:'8080'}}]);
 assert.deepEqual(applied,[]);
 await page.click('#confirm-apply');
 await page.waitForSelector('#serve-form',{state:'detached'});
 assert.deepEqual(applied,[{plan_id:'review'}]);
 await page.click('#job-close');
 assert.equal(await page.locator('[data-serve=edit]').count(),1);
 await page.click('[data-serve=edit]');
 assert.equal(await page.isDisabled('[name=port]'),true);
 await page.fill('[name=target]','9080');
 await page.click('#serve-form [type=submit]');
 await page.waitForSelector('#confirm[open]');
 assert.equal(plans[1].params.operation,'update');
 assert.equal(plans[1].params.revision,'v2');
 await page.keyboard.press('Escape');
 await page.click('[data-serve=cancel]');
 await page.click('[data-serve=remove]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans[2].params,{operation:'remove',revision:'v2',service:'',port:8081,protocol:'http',path:'/files/'});
 assert.equal(applied.length,1);
});
test('named services preserve scope and require drain before deleting the last path',async t=>{
 const {page,plans,applied}=await fixture(t);
 await page.click('[data-serve-tab=services]');
 await page.waitForSelector('[data-serve=drain]');
 assert.equal(await page.isDisabled('[data-serve=remove]'),true);
 await page.click('[data-serve=drain]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans[0].params,{operation:'drain',revision:'v1',service:'svc:docs'});
 await page.keyboard.press('Escape');
 await page.click('[data-serve=new]');
 await page.fill('[name=service]','photos');
 await page.selectOption('[name=protocol]','tcp');
 await page.fill('[name=port]','5000');
 await page.fill('[name=target]','5900');
 assert.equal(await page.isVisible('[name=path]'),false);
 for(const width of [320,390,800,1024,1440]){
  await page.setViewportSize({width,height:900});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true,'overflow '+width);
  if(width===390)await capture(page,'serve-mobile');
 }
 await page.click('#serve-form [type=submit]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans[1].params,{operation:'add',revision:'v1',service:'svc:photos',protocol:'tcp',port:5000,path:'',target:'5900'});
 assert.equal(applied.length,0);
});
test('retry, untagged node, unavailable TLS, empty and read-only views',async t=>{
 const {page,state}=await fixture(t,'en',{fail:true,tagged:false,https_supported:false,rules:[],services:[]});
 await page.click('[data-serve=reload]');
 await page.waitForSelector('.serve-empty');
 await page.click('[data-serve=new]');
 assert.equal(await page.isDisabled('[value=https]'),true);
 await page.click('[data-serve-tab=services]');
 assert.equal(await page.isDisabled('[data-serve=new]'),true);
 state.supported=false;
 state.warnings=['Serve unavailable'];
 await page.click('[data-serve=reload]');
 await page.waitForSelector('text=Serve unavailable');
 await page.click('[data-serve-tab=router]');
 assert.equal(await page.isDisabled('[data-serve=new]'),true);
 await page.click('#nav [data-page=overview]');
 await page.waitForSelector('#overview-state');
 await capture(page,'monitor');
});
test('LAN rules are private by default, select the exact device, review and refetch after apply',async t=>{
 const {page,plans,applied,reads}=await fixture(t,'ru',{supported:false});
 await page.waitForSelector('[data-serve=new]');
 assert.deepEqual(reads,['/api/serve']);
 await page.click('[data-serve-tab=lan]');
 await page.click('[data-serve=new]:enabled');
 assert.equal(await page.locator('[name=client] option').count(),2);
 assert.equal(await page.inputValue('[name=client]'),'');
 assert.equal(await page.isChecked('[name=enabled]'),false);
 assert.equal(await page.locator('[name=peers]:checked').count(),0);
 assert.equal(await page.isDisabled('#serve-form [type=submit]'),true);
 await page.selectOption('[name=client]','0');
 await page.selectOption('[name=preset]',{label:'Synology DSM · HTTPS · 5001'});
 await page.fill('[name=name]','Архив');
 await page.fill('[name=port]','9443');
 await page.fill('[name=domain]','NAS.home.test');
 await page.check('[name=peers][value=p2]');
 assert.equal(await page.textContent('#serve-form output'),'https://nas.home.test:9443 → 192.168.1.10:5001');
 assert.equal(await page.isVisible('[data-tls]'),true);
 await capture(page,'lan-serve');
 for(const width of [320,390,800,1024,1440]){
  await page.setViewportSize({width,height:900});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true,'overflow '+width);
  if(width===390)await capture(page,'lan-serve-mobile');
 }
 await page.click('#serve-form [type=submit]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'lan-service',params:{operation:'save',revision:'lan1',id:'',name:'Архив',mac:'00:11:22:33:44:55',ip:'192.168.1.10',protocol:'https',port:9443,target_port:5001,domain:'nas.home.test',peers:['p2'],enabled:false}}]);
 assert.deepEqual(applied,[]);
 await page.click('#confirm-apply');
 await page.waitForSelector('#serve-form',{state:'detached'});
 await page.click('#job-close');
 await page.click('[data-serve=edit]');
 assert.equal(await page.inputValue('[name=client]'),'0');
 assert.equal(await page.isChecked('[name=peers][value=p1]'),true);
 await page.fill('[name=target_port]','9999');
 await page.click('#serve-form [type=submit]');
 await page.waitForSelector('#confirm[open]');
 assert.equal(plans[1].params.id,'r1');
 assert.equal(plans[1].params.revision,'lan2');
 assert.deepEqual(reads,['/api/serve','/api/lan-services','/api/lan-services']);
 assert.deepEqual(applied,[{plan_id:'review'}]);
});
test('LAN checks and copy preserve edits. Reserved ports, missing peers and invalid domains stop review',async t=>{
 const {page,plans,checks,lan}=await fixture(t);
 lan.peers.push(...Array.from({length:6},(_,i)=>({id:'extra'+i,name:'Spare '+i,ip:'100.64.2.'+(i+1),online:true})));
 await page.click('[data-serve-tab=lan]');
 await page.click('[data-serve=edit]');
 await page.fill('[name=name]','Keep me');
 await page.fill('[name=filter]','Laptop');
 assert.equal(await page.locator('[name=peers]:visible').count(),1);
 await page.check('[name=peers][value=p2]');
 assert.equal(await page.locator('[name=peers]:checked').count(),2);
 await page.click('[data-serve=check]');
 await page.waitForSelector('text=TCP reachable (4 ms) · rule inactive · DNS mismatch');
 assert.equal(await page.textContent('.lan-service-table .status-badge'),'Inactive');
 assert.deepEqual(checks,[{revision:'lan1',id:'r1'}]);
 await page.evaluate(()=>{document.execCommand=cmd=>{if(cmd==='copy')window.copied=window.getSelection().toString();return true;};});
 await page.click('[data-serve=copy]');
 assert.equal(await page.evaluate(()=>window.copied),lan.rules[0].address);
 page.once('dialog',d=>d.dismiss());
 await page.click('[data-serve-tab=services]');
 assert.equal(await page.inputValue('[name=name]'),'Keep me');
 for(const port of [0,22,53,222,8092,42587,5252,65536]){
  await page.fill('[name=port]',String(port));
  assert.equal(await page.locator('#serve-form').evaluate(f=>f.checkValidity()),false);
 }
 await page.fill('[name=port]','65535');
 await page.fill('[name=domain]','https://bad.example/app');
 assert.equal(await page.locator('#serve-form').evaluate(f=>f.checkValidity()),false);
 await page.fill('[name=domain]','');
 assert.equal(await page.locator('#serve-form').evaluate(f=>f.checkValidity()),true);
 assert.deepEqual(plans,[]);
});
test('orphaned LAN rules can still be disabled or removed after review',async t=>{
 const {page,lan,plans,applied}=await fixture(t);
 lan.clients=[];lan.peers=[];lan.rules[0].active=false;
 lan.rules[0].issue='<img src=x onerror=alert(1)>';
 await page.click('[data-serve-tab=lan]');
 await page.waitForSelector('[data-serve=toggle]');
 assert.equal(await page.locator('#serve-content img').count(),0);
 assert.equal(await page.isDisabled('[data-serve=new]'),true);
 await page.click('[data-serve=toggle]');
 await page.waitForSelector('#confirm[open]');
 assert.equal(await page.isChecked('[data-serve=toggle]'),true);
 await page.keyboard.press('Escape');
 await page.click('[data-serve=remove]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[
  {action:'lan-service',params:{revision:'lan1',id:'r1',operation:'toggle',enabled:false}},
  {action:'lan-service',params:{revision:'lan1',id:'r1',operation:'remove'}}
 ]);
 assert.deepEqual(applied,[]);
});
test('delayed LAN failures cannot overwrite the router editor and native presets stay local',async t=>{
 const {page}=await fixture(t);
 // Model a response already past the transport's cancellation point. This
 // race is distinct from the pending request abort in language-browser.cjs.
 await page.evaluate(()=>{
  const original=window.fetch;
  window.fetch=(url,options)=>original(url,url==='/api/lan-services'?{...options,signal:undefined}:options);
 });
 let release;
 const gate=new Promise(resolve=>{release=resolve;});
 await page.route('**/api/lan-services',async route=>{
  await gate;
  await route.fulfill({status:503,json:{error:'No LAN data'}});
 });
 const request=page.waitForRequest('**/api/lan-services');
 await page.click('[data-serve-tab=lan]');
 await request;
 await page.click('[data-serve-tab=router]');
 await page.click('[data-serve=new]');
 const response=page.waitForResponse('**/api/lan-services');
 release();
 await response;
 await page.selectOption('[name=preset]',{label:'Home Assistant · 8123'});
 assert.equal(await page.textContent('#serve-form output'),'http://router.example.test:8123/ → 127.0.0.1:8123');
});
test('LAN edit never follows a changed IP silently or selects a replacement Tailscale peer by name',async t=>{
 const {page,lan,plans}=await fixture(t);
 lan.clients[0].ip='192.168.1.101';
 lan.peers[0].id='another-phone';
 lan.dns_name='';
 await page.click('[data-serve-tab=lan]');
 await page.click('[data-serve=edit]');
 assert.equal(await page.inputValue('[name=client]'),'');
 assert.equal(await page.locator('[name=peers]:checked').count(),0);
 assert.equal(await page.isDisabled('#serve-form [type=submit]'),true);
 assert.equal(await page.locator('.lan-service-form .note.warn').count(),2);
 await page.selectOption('[name=client]','0');
 await page.selectOption('[name=preset]',{label:'Camera · RTSP · 554'});
 await page.fill('[name=domain]','');
 assert.equal(await page.textContent('#serve-form output'),'100.64.1.1:554 → 192.168.1.101:554');
 await page.check('[name=peers][value=another-phone]');
 await page.click('#serve-form [type=submit]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans[0].params.peers,['another-phone']);
 assert.equal(plans[0].params.ip,'192.168.1.101');
 assert.equal(plans[0].params.protocol,'tcp');
});
test('LAN tab retries its own endpoint, limits recipients and reviews enabling before applying',async t=>{
 const {page,lan,plans,applied}=await fixture(t);
 lan.rules[0].active=lan.rules[0].enabled=false;
 lan.peers.push(...Array.from({length:63},(_,i)=>({id:'extra'+i,name:'Spare '+i,ip:'100.64.2.'+(i+1),online:true})));
 await page.route('**/api/lan-services',route=>route.fulfill({status:503,json:{error:'No LAN data'}}),{times:1});
 await page.click('[data-serve-tab=lan]');
 await page.waitForSelector('text=No LAN data');
 await page.click('[data-serve=reload]');
 await page.click('[data-serve=edit]');
 await page.locator('[name=peers]').evaluateAll(inputs=>inputs.forEach(input=>{if(!input.checked)input.click();}));
 assert.equal(await page.isDisabled('#serve-form [type=submit]'),true);
 await page.uncheck('[name=peers][value=p1]');
 assert.equal(await page.isEnabled('#serve-form [type=submit]'),true);
 await page.click('[data-serve=cancel]');
 await page.click('[data-serve=toggle]');
 await page.waitForSelector('#confirm[open]');
 assert.equal(await page.isChecked('[data-serve=toggle]'),false);
 assert.deepEqual(plans,[{action:'lan-service',params:{operation:'toggle',id:'r1',revision:'lan1',enabled:true}}]);
 assert.deepEqual(applied,[]);
});
test('native ranges validate both ends and preview the first and last local ports',async t=>{
 const {page,plans,applied}=await fixture(t,'en',{range_limit:8,proxy_protocol_supported:true});
 await page.click('[data-serve=new]');
 assert.equal(await page.isVisible('[name=proxy_protocol]'),false);
 await page.fill('[name=port]','8080');
 await page.fill('[name=port_end]','8087');
 await page.fill('[name=target]','https://[::1]:8800/files/');
 assert.equal(await page.textContent('#serve-form output'),'http://router.example.test:8080–8087/ → https://[::1]:8800–8807/files/');
 const valid=()=>page.locator('#serve-form').evaluate(f=>f.checkValidity());
 assert.equal(await valid(),true);
 for(const end of ['8079','8080','8088','65536']){
  await page.fill('[name=port_end]',end);
  assert.equal(await valid(),false,end);
 }
 await page.fill('[name=port]','42586');
 await page.fill('[name=port_end]','42590');
 assert.equal(await valid(),false);
 await page.fill('[name=port]','8080');
 await page.fill('[name=port_end]','8087');
 await page.fill('[name=target]','65529');
 assert.equal(await valid(),false);
 await page.fill('[name=target]','65528');
 assert.equal(await valid(),true);
 await page.click('#serve-form [type=submit]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans[0].params,{operation:'add',revision:'v1',service:'',protocol:'http',port:8080,port_end:8087,path:'/',target:'65528'});
 assert.deepEqual(applied,[]);
});
test('named TLS TCP range reviews PROXY v2 and keeps the VIP port namespace separate',async t=>{
 const {page,plans}=await fixture(t,'ru',{range_limit:8,proxy_protocol_supported:true});
 await page.click('[data-serve-tab=services]');
 await page.click('[data-serve=new]');
 await page.fill('[name=service]','app');
 await page.selectOption('[name=protocol]','tls-terminated-tcp');
 await page.fill('[name=port]','42587');
 await page.fill('[name=port_end]','42589');
 await page.fill('[name=target]','8000');
 await page.selectOption('[name=proxy_protocol]','2');
 assert.equal(await page.textContent('#serve-form output'),'app.example.test:42587–42589 → 127.0.0.1:8000–8002 · PROXY v2');
 for(const width of [320,390,800,1024,1440]){
  await page.setViewportSize({width,height:900});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true,'overflow '+width);
  if(width===390)await capture(page,'serve-range-mobile');
 }
 await capture(page,'serve-range');
 await page.click('#serve-form [type=submit]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans[0].params,{operation:'add',revision:'v1',service:'svc:app',protocol:'tls-terminated-tcp',proxy_protocol:2,port:42587,port_end:42589,path:'',target:'8000'});
});
test('PROXY is visible in existing TCP rows, explicit off is reviewed, missing capabilities hide controls',async t=>{
 const {page,plans,state}=await fixture(t,'en',{range_limit:8,proxy_protocol_supported:true,rules:[
  {service:'',protocol:'tcp',proxy_protocol:1,port:8081,path:'',address:'router.example.test:8081',target:'tcp://localhost:8000',editable:true}
 ]});
 await page.waitForSelector('.serve-table small:text("PROXY v1")');
 await page.click('[data-serve=edit]');
 assert.equal(await page.inputValue('[name=proxy_protocol]'),'1');
 assert.equal(await page.locator('[name=port_end]').count(),0);
 await page.selectOption('[name=proxy_protocol]','0');
 await page.click('#serve-form [type=submit]');
 await page.waitForSelector('#confirm[open]');
 assert.equal(plans[0].params.proxy_protocol,0);
 await page.keyboard.press('Escape');
 await page.click('[data-serve=cancel]');
 state.proxy_protocol_supported=false;
 state.tls_tcp_supported=false;
 state.rules=[];
 await page.click('[data-serve=reload]');
 await page.waitForSelector('.serve-empty');
 await page.click('[data-serve=new]');
 assert.equal(await page.isDisabled('[value=tls-terminated-tcp]'),true);
 await page.selectOption('[name=protocol]','tcp');
 assert.equal(await page.locator('[name=proxy_protocol]').count(),0);
 assert.equal(await page.isVisible('#serve-proxy-help'),true);
});
