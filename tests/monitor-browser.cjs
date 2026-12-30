const {before,after,test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs/promises');
const path=require('node:path');
const {chromium}=require('playwright');
const web=path.resolve(__dirname,'../web'),origin='http://network.test';
let browser;
before(async()=>{browser=await chromium.launch({channel:process.env.TSK_CHROMIUM_CHANNEL})});
after(async()=>{await browser?.close()});

async function fixture(t,width,lang){
 const page=await browser.newPage({viewport:{width,height:960},colorScheme:width===1490?'dark':'light'});
 page.setDefaultTimeout(6000);
 const errors=[],calls=[],fixture={epoch:'first',delay:null,age:0,control6:'warn',snap:null};
 page.on('pageerror',e=>errors.push(e.message));
 t.after(async()=>{await page.context().close();assert.deepEqual(errors,[])});
 const peers=['Notebook','Gateway','Files','Phone','Tablet','Branch'].map((HostName,i)=>({
  ID:'device'+i,HostName,Online:i!==4,Active:i<3,OS:'Linux',TailscaleIPs:['100.64.10.'+(i+2)],
  CurAddr:i===0?'192.0.2.1:1234':'',Relay:'ams',PeerRelay:i===2?'peer':null
 }));
 const now=Math.floor(Date.now()/1000);
 const snap={at:now,data:{
  metrics:{state:'ok',paths:['direct','derp','relay'].map((path,i)=>({path,rx:26010000/(i+1),tx:7893000/(i+1)}))},
  routing:{complete:true,truncated:false,routes:[
   {prefix:'192.168.10.0/24',via:'br0',source:'local',online:true,issues:['local-overlap']},
   {prefix:'192.168.10.0/24',via:'device1',source:'peer',online:true,primary:true,installed:false,issues:['local-overlap']},
   {prefix:'10.0.0.0/16',via:'device2',source:'peer',online:true,primary:true,installed:true,issues:[]},
   {prefix:'10.77.88.0/24',source:'advertised',issues:[]}
  ],integrations:['zerotier','hydraroute','neofit'].map((id,i)=>({id,state:i<1?'detected':'unknown',evidence:i===0?['interface','route']:[]}))}
 }};
 fixture.snap=snap;
 fixture.recovery={
  reads:0,writes:[],revision:'initial',config:{client:false,routes:true,dns:true,thermal:false,threshold:85},
  status:{enabled:true,at:now,action:'limited',next:now+900,routes:{state:'missing',alert:true,consecutive:2},dns:{state:'ok'}},
  thermal:{sensor:'SoC',milli_c:69500},
  events:[{event:'recovery_routes_alert',at:now},{event:'exit_return_selected',at:now-120},
   {event:'<img src=broken>',at:now},{event:'recovery_client_done',at:'invalid'}]
 };
 await page.route('**/*',async route=>{
  const request=route.request(),u=new URL(request.url()),send=(data,status=200)=>route.fulfill({json:data,status});
  if(u.origin!==origin){errors.push(u.origin);return route.abort()}
  if(u.pathname==='/')return route.fulfill({path:path.join(web,'index.html'),headers:{'Content-Security-Policy':"default-src 'self'; style-src 'self'; script-src 'self'; img-src 'self' data:"}});
  if(u.pathname.startsWith('/static/'))return route.fulfill({path:path.join(web,u.pathname.slice(8))});
  const epoch=fixture.epoch;
  if(request.method()==='POST')assert.equal(request.headers()['x-csrf-token'],'fixture');
  switch(u.pathname){
   case '/api/session':return send({configured:true,authenticated:true,version:'1.11.1',user:'fixture',csrf:'fixture'});
   case '/api/dashboard':return send({panel_version:'1.11.1',config:{auth_source:'Local',tun:'opkgtun0',port:8092},system:{uptime:300},metrics:{rx_bytes:12000,tx_bytes:3000},
    tailscale:{monitor_epoch:epoch,backend_state:'Running',online:true,version:'1.106.6',health:[],prefs:{RouteAll:true,ControlURL:'https://private.invalid'},self:{ID:'self',HostName:'Keenetic Ultra',TailscaleIPs:['100.64.10.1'],KeyExpiry:new Date(Date.now()+86400000).toISOString()},peers},
    devices:{},jobs:[]});
   case '/api/monitor':calls.push('passive');return send({epoch,sample:snap,checks:null,history:{enabled:true,alerts:fixture.alerts||[]}});
   case '/api/monitor/recovery':{
    const r=fixture.recovery;
    if(request.method()==='POST'){
     const body=request.postDataJSON();
     r.writes.push(body);
     if(r.error===409)return send({error:'Conflict'},409);
     r.config=body.config;r.revision='updated';
     if(r.error==='lost')return route.abort('connectionreset');
    }else r.reads++;
    const {revision,config,status,events,thermal}=r;
    await r.hold;
    return send({epoch,revision,config,status,events,thermal});
   }
   case '/api/monitor/devices':{
    const period=u.searchParams.get('period'),selected=u.searchParams.get('device')||'a'.repeat(64);
    assert.equal(u.searchParams.get('epoch'),epoch);
    const step={hour:60,day:3600,week:86400,month:86400}[period];
    await fixture.hold?.[period];
    return send({period,epoch,at:now,server_time:now,online:true,lan_ok:true,selected,devices:[
     {name:'Computer',source:'lan',address:'192.0.2.1',id:'a'.repeat(64),online:true},
     {name:'<img src=broken> '+('long '.repeat(16)),source:'tailscale',address:'100.64.10.2',id:'b'.repeat(64),online:false}
    ],window:{step,start:now-step*5,points:[5,4,1].map(n=>({at:now-n*step,rx:25000*n,tx:12000})),
     rx:123456,tx:654321,seconds:step*3,breaks:[{start:now-120,end:now-60}]}
    });
   }
   case '/api/monitor/history':{
    const period=u.searchParams.get('period');
    assert.ok(['hour','day','week'].includes(period));
    const step={hour:60,day:300,week:1800}[period];
    const points=fixture.preview?Array.from({length:60},(_,i)=>({
     at:now-(60-i)*60,online:i>35?5:4,total:6,
     rx:1100000+370000*Math.sin(i/6)+120000*Math.cos(i*2)+(i>24&&i<32?1200000:0),
     tx:250000+90000*Math.cos(i/4)+50000*Math.sin(i*3)+(i>38&&i<44?500000:0),
     latency:i===21?null:12+Math.sin(i/4)*4+Math.cos(i*2)+(i===24?13:0),loss:i===21?100:0
    })):[8,7,3,2,1].map((n,i)=>({
     at:now-step*n,rx:i===3?null:1200000+n*1000,tx:12000+i*500,online:5,total:6,
     latency:fixture.target&&i!==1?12+i:null,loss:fixture.target?(i===1?100:0):null
    }));
    await fixture.hold?.[period];
    return send({period,epoch,server_time:now,step,points:fixture.empty?[]:points,
     target:fixture.target||'',...fixture.multi,alerts:fixture.alerts||[],events:fixture.events||[],presence:fixture.presence,availability:fixture.availability,archive:fixture.archive,
     paths:fixture.preview?[{path:'direct',rx:3960000000,tx:800000000},{path:'derp',rx:214000000,tx:52000000},{path:'relay',rx:28300000,tx:6100000}]:
      [{path:'direct',rx:1250000,tx:300000},{path:'derp',rx:null,tx:null}],token_enabled:!!fixture.token});
   }
   case '/api/monitor/token':{
    const {action}=request.postDataJSON();
    assert.ok(['create','revoke'].includes(action));
    fixture.token=action==='create';
    return send(fixture.token?{token_enabled:true,token:'sample-test-token'}:{token_enabled:false});
   }
   case '/api/monitor/peer-path':{
    assert.deepEqual(request.postDataJSON(),{epoch});
    calls.push('peer-path');
    return send({epoch,check:{at:now,data:{udp:true,mapping_varies:true}}});
   }
   case '/api/monitor/target':{
    const req=request.postDataJSON();
    if(fixture.multi){
     assert.deepEqual(req,{targets:req.targets,epoch,revision:fixture.multi.target_revision});
     assert.ok(req.targets.length<=4&&new Set(req.targets).size===req.targets.length);
     calls.push('targets');
     fixture.multi.targets=req.targets;
     fixture.multi.target_revision+='x';
     fixture.multi.peer_quality=req.targets.map((id,i)=>({
      id,attempts:3,answers:2,loss:100/3,jitter:5,latency:12+i,
      path:i===1?'derp':'direct',derp_since:i===1?now-90:undefined,
      points:[{at:now-120,latency:9+i,jitter:null,loss:0},{at:now-60,latency:14+i,jitter:5,loss:0},{at:now,latency:null,jitter:null,loss:100}]
     }));
     return send(fixture.multi);
    }
    assert.deepEqual(req,{target:req.target,epoch});
    assert.ok(!req.target||peers.some(p=>p.ID===req.target));
    if(fixture.reject)return send({},409);
    fixture.target=req.target;
    return send({target:req.target});
   }
   case '/api/monitor/check':
    assert.deepEqual(request.postDataJSON(),{});calls.push('active');
    await fixture.delay;
    return send({epoch,sample:snap,server_time:now+600,history:{enabled:true,alerts:fixture.alerts||[]},checks:{at:now+600-fixture.age,data:{dns:'ok',control4:'ok',control6:fixture.control6,magic:'ok',derp:'ok',adguard:'unknown',adguard_configured:true,mtu_state:'ok',mtu:1280,regions:[{code:'901',ms:14.25}],notes:'never-in-report',...fixture.checks}}});
   case '/api/client-tools':{
    const req=request.postDataJSON();
    assert.deepEqual(req,{kind:'icmp',id:'device0',target:'100.64.10.2'});
    calls.push('ping');
    const i=calls.filter(k=>k==='ping').length;
    return send({state:'ok',target:req.target,ICMP:i===2?{state:'no-reply'}:i===6?{state:'unsupported'}:{state:'ok',ms:6*i}});
   }
   case '/api/update-notices':return send({client:{status:'ok'},panel:{status:'ok'}});
   default:errors.push(u.pathname);return send({},404);
  }
 });
 await page.goto(origin+'/?lang='+lang+'#overview');
 await page.locator('#mon-summary .mon-attention').waitFor();
  if(process.env.TSK_PREVIEWS&&width===1440)await page.screenshot({path:path.join(process.env.TSK_PREVIEWS,'overview-'+width+'.png')});
 await page.locator('#mon-summary').click();
 await page.locator('.mon-root').waitFor();
 return {page,calls,fixture};
}

for(const [width,lang] of [[320,'ru'],[390,'en'],[1024,'ru'],[1440,'en']]){
 test('inspect the live traffic chart by keyboard and touch at '+width,async t=>{
  const {page}=await fixture(t,width,lang);
  await page.evaluate(()=>location.hash='overview');
  await page.locator('#traffic-chart').waitFor();
  await page.evaluate(()=>{
   document.documentElement.dataset.theme=innerWidth>=1024?'dark':'light';
   let time=0;
   Object.defineProperty(performance,'now',{value:()=>time,configurable:true});
   resetTraffic();
   const state={tailscale:{self:{ID:'router'},backend_state:'Running'},metrics:{rx_bytes:0,tx_bytes:0}};
   window.testTraffic=()=>{
    time+=5000;
    state.metrics.rx_bytes+=time;
    sampleTraffic(state);
   };
   testTraffic();testTraffic();testTraffic();
  });
  const chart=page.locator('#traffic-chart'),slider=chart.locator('[role=slider]');
  assert.match(await slider.getAttribute('aria-valuetext'),/24 (кбит|kbit)/);
  await slider.press('Home');
  assert.match(await slider.getAttribute('aria-valuetext'),/16 (кбит|kbit)/);
  await page.evaluate(()=>testTraffic());
  assert.equal(await slider.evaluate(el=>document.activeElement===el),true);
  assert.match(await chart.locator('.traffic-rx b').innerText(),/16 (кбит|kbit)/);
  await slider.press('PageUp');
  assert.equal(await slider.getAttribute('aria-valuenow'),'3');
  await slider.evaluate(el=>el.dispatchEvent(new PointerEvent('pointerdown',{bubbles:true,pointerType:'touch',clientX:el.getBoundingClientRect().left})));
  assert.equal(await slider.getAttribute('aria-valuenow'),'1');
  assert.ok(await chart.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
 });
}

async function visual(page,width,name){
 const overflow=await page.evaluate(()=>[document.documentElement.scrollWidth-innerWidth,
   ...[...document.querySelectorAll('#mon-content,.mon-tabs,.mon-row,.mon-check,.mon-controls,.mon-peer,.rec-pane,.rec-row,.rec-log,#recovery-form,[data-rec-plan]')].map(e=>e.scrollWidth-e.clientWidth)]);
 assert.ok(overflow.every(n=>n<2),JSON.stringify(overflow));
 if(process.env.TSK_PREVIEWS){
  await page.evaluate(()=>document.fonts.ready);
  await page.screenshot({path:path.join(process.env.TSK_PREVIEWS,name+'-'+width+'.png'),fullPage:true});
 }
}
for(const [width,lang] of [[320,'ru'],[1440,'en']]){
 test('LAN and Tailscale device traffic at '+width,async t=>{
  const {page,fixture:mock}=await fixture(t,width,lang);
  await page.click('[data-mon=devices]');
  const svg=page.locator('#mon-device-speed svg');
  await svg.waitFor();
  await svg.press('Home');
  assert.equal(await svg.getAttribute('aria-valuenow'),'1');
  assert.equal(await page.locator('#mon-device-report .mon-event').count(),1);
  assert.match(await page.locator('#mon-device-status').innerText(),/В сети|Online/);
  await page.selectOption('#mon-device','b'.repeat(64));
  await page.locator('#mon-device-status .state-dot:not(.online)').waitFor();
  assert.equal(await page.locator('#mon-content img').count(),0);
  let release;
  mock.hold={day:new Promise(resolve=>{release=resolve})};
  const pending=page.waitForRequest(/monitor\/devices.*period=day/);
  await page.click('[data-device-span=day]');
  await pending;
  await page.click('[data-device-span=month]');
  await svg.waitFor();
  release();
  assert.match(await page.locator('#mon-device-report h2').first().innerText(),/1 д|1 d/);
  await visual(page,width,'devices');
  await page.click('[data-mon=events]');
  await page.click('[data-thermal]');
  await page.locator('#recovery-form').waitFor();
 });
}

for(const [width,lang] of [[320,'ru'],[390,'en'],[1490,'ru']]){
 test('recovery settings, confirmation and event history at '+width,async t=>{
  const {page,fixture:state}=await fixture(t,width,lang),r=state.recovery;
  assert.equal(r.reads,0);
  const tab=page.locator('[data-mon="recovery"]');
  assert.equal(await tab.innerText(),lang==='ru'?'Восстановление':'Recovery');
  await tab.click();
  const form=page.locator('#recovery-form'),review=form.locator('[data-rec-review]'),limit=form.locator('[name=threshold]');
  await form.waitFor();
  assert.equal(await review.isDisabled(),true);
  assert.equal(await limit.isDisabled(),true);
  assert.match(await form.innerText(),lang==='ru'?/Не хватает маршрутов · 2\/3/:/Missing routes · 2\/3/);
  assert.match(await form.innerText(),lang==='ru'?/Следующая попытка возможна после/:/Next attempt after/);
  assert.match(await form.innerText(),/69[.,]5\s*°C · SoC/);
  const history=page.locator('.rec-log');
  assert.equal(await history.count(),2);
  assert.match(await history.first().innerText(),lang==='ru'?/Нарушена публикация маршрутов/:/Route publication issue/);
  assert.match(await history.last().innerText(),lang==='ru'?/Возврат на основной Exit Node/:/Primary exit node restored/);
  assert.equal(await page.locator('#mon-content img').count(),0);
  await visual(page,width,'recovery');
  await form.locator('[name=thermal]').check();
  await limit.fill('111');
  await review.click();
  assert.equal(await page.locator('[data-rec-save]').count(),0);
  await limit.fill('92');
  await form.locator('[name=client]').check();
  await review.click();
  assert.equal(await form.locator('[data-rec-plan] li').count(),3);
  assert.match(await form.locator('[data-rec-plan]').innerText(),/92 °C/);
  await visual(page,width,'recovery-review');
  await form.locator('[data-rec-cancel]').click();
  await review.click();
  await limit.fill('91');
  assert.equal(await form.locator('[data-rec-save]').count(),0);
  await page.evaluate(()=>panelMonitor.tick());
  assert.equal(await limit.inputValue(),'91');
  assert.equal(r.writes.length,0);
  await review.click();
  await form.locator('[data-rec-save]').click();
  await page.locator('.toast').filter({hasText:lang==='ru'?'Настройки восстановления сохранены':'Recovery settings saved'}).waitFor();
  assert.deepEqual(r.writes,[{epoch:'first',revision:'initial',confirm:true,config:{client:true,routes:true,dns:true,thermal:true,threshold:91}}]);
  assert.equal(await review.isDisabled(),true);
  assert.equal(await limit.inputValue(),'91');
 });
}

for(const error of [409,'lost']){
 test('recovery never replays a save after '+error,async t=>{
  const {page,fixture:state}=await fixture(t,390,'en'),r=state.recovery;
  r.error=error;
  await page.click('[data-mon=recovery]');
  await page.check('#recovery-form [name=client]');
  await page.click('[data-rec-review]');
  await page.click('[data-rec-save]');
  const alert=page.locator('#mon-content [role=alert]');
  await alert.waitFor();
  assert.match(await alert.innerText(),/Save unconfirmed/);
  assert.equal(await page.locator('[data-rec-save]').count(),0);
  await page.evaluate(()=>panelMonitor.tick());
  assert.equal(r.reads,1);
  await page.click('[data-rec-refresh]');
  await page.waitForSelector('#recovery-form');
  assert.equal(r.reads,2);
  assert.equal(r.writes.length,1);
  assert.equal(await page.isChecked('#recovery-form [name=client]'),error==='lost');
 });
}

test('recovery drops unsaved edits across network changes',async t=>{
 const {page,fixture:state}=await fixture(t,1024,'en'),r=state.recovery;
 await page.click('[data-mon=recovery]');
 await page.check('#recovery-form [name=client]');
 await page.click('[data-rec-review]');
 page.once('dialog',d=>d.dismiss());
 await page.click('[data-mon=routes]');
 assert.equal(await page.locator('[data-rec-save]').isVisible(),true);
 r.config={...r.config,threshold:75};r.events=[];r.revision='second-revision';
 state.epoch='second';
 await page.evaluate(()=>refresh());
 assert.equal(await page.locator('[data-rec-save]').count(),0);
 await page.click('[data-mon=recovery]');
 await page.waitForSelector('#recovery-form');
 assert.equal(await page.isChecked('#recovery-form [name=client]'),false);
 assert.equal(await page.locator('#recovery-form [name=threshold]').inputValue(),'75');
 assert.equal(await page.locator('.rec-log').count(),0);
 assert.match(await page.locator('#mon-content').innerText(),/No events yet/);
 assert.deepEqual(r.writes,[]);
});

test('recovery cancels a pending save on profile switch and never replays it',async t=>{
 const {page,fixture:state}=await fixture(t,390,'ru'),r=state.recovery;
 await page.click('[data-mon=recovery]');
 await page.check('#recovery-form [name=client]');
 await page.click('[data-rec-review]');
 let release;
 r.hold=new Promise(resolve=>release=resolve);
 try{
  const pending=page.waitForRequest(req=>req.url().endsWith('/monitor/recovery')&&req.method()==='POST');
  await page.click('[data-rec-save]');
  const req=await pending;
  assert.equal(await page.locator('[data-rec-save]').isDisabled(),true);
  assert.equal(await page.locator('#recovery-form input:enabled').count(),0);
  const cancelled=page.waitForEvent('requestfailed',{predicate:item=>item===req});
  state.epoch='second';
  await page.evaluate(()=>refresh());
  await cancelled;
  assert.equal(await page.locator('[data-rec-save]').count(),0);
 }finally{release();r.hold=null}
 r.revision='other';r.config={client:false,routes:false,dns:false,thermal:true,threshold:71};
 await page.click('[data-mon=recovery]');
 await page.waitForSelector('#recovery-form');
 assert.equal(await page.isChecked('#recovery-form [name=client]'),false);
 assert.equal(await page.locator('#recovery-form [name=threshold]').inputValue(),'71');
 assert.equal(await page.locator('.toast').count(),0);
 assert.equal(r.writes.length,1);
 assert.equal(r.writes[0].epoch,'first');
});

for(const [width,lang] of [[320,'ru'],[390,'en'],[1024,'en'],[1440,'ru'],[1490,'ru']]){
 test('network map, routes, checks and export at '+width,async t=>{
  const {page,calls}=await fixture(t,width,lang);
  await page.locator('.mon-group small').first().waitFor();
  assert.deepEqual(calls,['passive']);
  assert.match(await page.locator('#mon-notice').innerText(),/истекает|expires/);
  const groups=page.locator('.mon-branch');
  assert.equal(await groups.count(),5);
  for(const [i,n] of ['Notebook','Gateway','Files','Phone','Tablet'].entries())assert.match(await groups.nth(i).innerText(),new RegExp(n));
  assert.equal(await page.evaluate(()=>panelMonitor.pathLabel({Active:false,Online:true,Relay:'ams',CurAddr:'old'})),lang==='ru'?'Без обмена':'Idle');
  await visual(page,width,'map');
  await page.click('[data-mon="routes"]');
  assert.equal(await page.locator('.mon-check').count(),3);
  assert.match(await page.locator('#mon-body').innerText(),/Есть в таблице 52|In table 52/);
  assert.match(await page.locator('#mon-body').innerText(),/Нет в таблице 52|Absent in table 52/);
  await visual(page,width,'routes');
  await page.check('#mon-overlap');
  assert.equal(await page.locator('.mon-row:not(.mon-heading)').count(),2);
  await page.fill('#mon-filter','gateway');
  assert.equal(await page.locator('.mon-row:not(.mon-heading)').count(),1);
  await page.evaluate(()=>panelMonitor.tick());
  assert.equal(await page.locator('#mon-filter').inputValue(),'gateway');
  assert.deepEqual(calls,['passive']);
  await page.click('#mon-run');
  await page.locator('.mon-regions').waitFor();
  assert.match(await page.locator('#mon-notice').innerText(),/IPv6/);
  assert.deepEqual(calls,['passive','active']);
  await visual(page,width,'checks');
  const get=page.waitForEvent('download');
  await page.click('#mon-save');
  const s=await fs.readFile(await (await get).path(),'utf8');
  assert.doesNotMatch(s,/100\.64|192\.|10\.77|invalid|Notebook|Gateway|device[0-9]|never-in-report|private|ams|901|Keenetic/);
  assert.equal(JSON.parse(s).routes.flagged,2);
  assert.equal(JSON.parse(s).routes.installed_entries,1);
  assert.equal(JSON.parse(s).checks.control4,'ok');
  await page.click('[data-mon="history"]');
  await visual(page,width,'history');
 });
}

test('ICMP sample history, unsupported probe, reset and cancellation',async t=>{
 const {page,calls}=await fixture(t,390,'ru');
 await page.click('[data-mon="history"]');
 await page.click('#mon-measure');
 await page.waitForFunction(()=>document.querySelectorAll('.mon-plot>div').length===5);
 assert.match(await page.locator('#mon-body').innerText(),/20%/);
 await visual(page,390,'latency');
 await page.click('#mon-measure');
 await page.locator('#mon-body .mon-attention').waitFor();
 assert.equal(await page.locator('.mon-plot>div').count(),5);
 await page.click('#mon-measure');
 await page.locator('.mon-plot>div').nth(5).waitFor();
 await page.click('[data-mon="routes"]');
 await page.waitForTimeout(1250);
 assert.equal(calls.filter(v=>v==='ping').length,7);
 await page.click('[data-mon="history"]');
 await page.selectOption('#mon-target','device1');
 assert.equal(await page.locator('.mon-plot').count(),0);
});

for(const [width,lang] of [[320,'ru'],[390,'en'],[1490,'ru']]){
 test('background history, target, accessible traces and events at '+width,async t=>{
  const {page,fixture:state}=await fixture(t,width,lang);
  const subject='<img src=broken> router';
  const at=Math.floor(Date.now()/1000)-245;
  state.alerts=[{at,kind:'peer',subject,state:'problem',duration:245}];
  state.events=[{at,kind:'route',subject:'192.0.2.0/24',state:'recovered',duration:121}];
  await page.click('[data-mon="history"]');
  const slider=page.locator('#mon-speed svg[role="slider"]');
  await slider.waitFor();
  assert.equal(await slider.getAttribute('aria-valuenow'),'5');
  await slider.press('Home');
  assert.equal(await slider.getAttribute('aria-valuenow'),'1');
  assert.match(await slider.getAttribute('aria-valuetext'),/5 \/ 6/);
  const trace=await page.locator('#mon-speed .traffic-line.traffic-rx').getAttribute('d');
  assert.equal(trace.split('M').length,4,'missing bucket and null rates must break the line');
  assert.match(await page.locator('#mon-paths').innerText(),/DERP.+—/s);
  assert.equal(await page.locator('#mon-watch').inputValue(),'');
  assert.equal(await page.locator('#mon-apply').isDisabled(),true);
  await page.selectOption('#mon-watch','device1');
  await page.evaluate(()=>panelMonitor.tick());
  assert.equal(state.target,undefined);
  assert.equal(await page.locator('#mon-watch').inputValue(),'device1');
  await page.click('#mon-apply');
  await page.locator('#mon-latency svg').waitFor();
  assert.equal(state.target,'device1');
  assert.match(await page.locator('#mon-watch-note').innerText(),/Gateway/);
  assert.equal(await page.locator('#mon-export a').getAttribute('href'),'/api/monitor/metrics');
  assert.equal(await page.locator('#mon-alert-count').innerText(),'1');
  assert.match(await page.locator('#mon-notice').innerText(),/img src=broken/);
  await visual(page,width,'history-active');
  await page.click('[data-mon="events"]');
  assert.equal(await page.locator('.mon-event').count(),2);
  assert.match(await page.locator('.mon-event').last().innerText(),/2 (мин|min)/);
  assert.equal(await page.locator('#mon-content img, #mon-notice img').count(),0);
  await visual(page,width,'history-events');
  await page.click('[data-mon="history"]');
  await page.selectOption('#mon-watch','');
  await page.click('#mon-apply');
  await page.locator('#mon-latency svg').waitFor({state:'detached'});
  assert.equal(state.target,'');
 });
}

test('Subnet and device interruptions distinguish interrupted and recovered observations',async t=>{
 const {page,fixture:state}=await fixture(t,390,'en');
 const at=Math.floor(Date.now()/1000)-245;
 state.events=[{at,kind:'peer_unstable',subject:'PC',state:'problem',duration:245}];
 state.presence={state:'ready',last:at+180,rows:[{at,node:'abc',name:'PC',kind:'offline',before:'online',after:'offline'}]};
 state.availability={tracking:true,losses:[{node:'abc',at,recovered:at+120}],subnets:[
  {prefix:'10.0.0.0/24',at,recovered:at+180,reason:'offline'},
  {prefix:'fd00:1::/64',at,interrupted:true,reason:'hidden'}]};
 await page.click('[data-mon=events]');
 await page.click('#availability-subnets summary');
 assert.match(await page.innerText('#presence-list'),/Restored.*2 min/);
 assert.match(await page.innerText('#availability-subnets'),/Observation interrupted/);
 assert.match(await page.innerText('#availability-subnets'),/3 min/);
 assert.match(await page.innerText('#mon-body'),/Unstable connection/);
});
for(const [width,lang] of [[320,'ru'],[390,'en']])test('Visibility log separates disappearance from offline, filters by node '+lang,async t=>{
 const {page,fixture:state}=await fixture(t,width,lang);
 const at=Math.floor(Date.now()/1000)-245;
 state.events=[{at,kind:'rss_growth',subject:'tailscaled',state:'problem',duration:245}];
 state.archive={enabled:true,events:true};
 state.availability={losses:[{node:'abc-2',at:at-120,open:true,recovered:0}],subnets:[]};
 state.presence={state:'incomplete',start:at-3600,last:at,gaps:1,omitted:2,rows:Array.from({length:24},(_,i)=>({
  at:i===4?at-10*86400:at-60*i,kind:i===1?'hidden':'offline',node:'abc-'+i,name:i===4?'':'Node <img> '+i,before:'online',after:i===1?'absent':'offline',seconds:120
 }))};
 await page.click('[data-mon=events]');
 await page.waitForSelector('#presence-list .mon-event');
 assert.equal(await page.locator('#presence-list .mon-event').count(),20);
 assert.match(await page.innerText('#presence-coverage'),lang==='ru'?/Неполный список/:/Incomplete peer list/);
 assert.match(await page.innerText('#mon-body'),lang==='ru'?/рост памяти/:/memory growth/);
 assert.equal(await page.locator('#presence-list img').count(),0);
 await page.click('#presence-stats summary');
 assert.equal(await page.locator('#presence-summary .mon-event').count(),20);
 assert.equal(await page.locator('#presence-summary img').count(),0);
 assert.match(await page.innerText('#presence-summary'),lang==='ru'?/Текущий простой/:/Current downtime/);
 await page.click('#presence-summary-next');
 assert.equal(await page.locator('#presence-summary .mon-event').count(),4);
 assert.match(await page.innerText('#presence-summary-range'),/21–24 \/ 24/);
 await page.click('#presence-summary-prev');
 const [file]=await Promise.all([page.waitForEvent('download'),page.click('#presence-export')]);
 const summary=JSON.parse(require('node:fs').readFileSync(await file.path()));
 assert.equal(summary.totals.length,24);
 assert.equal(summary.totals.find(t=>t.node==='abc-2').current_offline_seconds,120);
 assert.equal(summary.totals.find(t=>t.node==='abc-1').offline,0);
 await page.locator('[data-presence-focus]').first().click();
 assert.ok(await page.inputValue('#presence-node'));
 assert.equal(await page.locator('#presence-list .mon-event').count(),1);
 await page.selectOption('#presence-node','');
 assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 await page.click('#presence-next');
 assert.equal(await page.locator('#presence-list .mon-event').count(),4);
 await page.selectOption('#presence-kind','hidden');
 assert.equal(await page.locator('#presence-list .mon-event').count(),1);
 assert.match(await page.innerText('#presence-list'),lang==='ru'?/Исчезло из списка/:/Left peer list/);
 await page.fill('#presence-query','abc-4');
 assert.equal(await page.locator('#presence-list .mon-event').count(),0);
 await page.selectOption('#presence-kind','offline');
 assert.match(await page.innerText('#presence-list'),/abc-4/);
 assert.match(await page.innerText('#presence-coverage'),/30/);
 await page.selectOption('#presence-range','7');
 assert.equal(await page.locator('#presence-list .mon-event').count(),0);
 await page.selectOption('#presence-range','');
 assert.match(await page.innerText('#presence-list'),/abc-4/);
});

test('history rejects old period and network, preserves failed selection',async t=>{
 const {page,fixture:state}=await fixture(t,1024,'en');
 let finish;
 state.hold={day:new Promise(r=>finish=r)};
 await page.click('[data-mon="history"]');
 await page.locator('#mon-speed svg').waitFor();
 const day=page.waitForRequest('**/api/monitor/history?period=day');
 await page.click('[data-period="day"]');
 await day;
 await page.click('[data-period="week"]');
 await page.locator('#mon-speed svg').waitFor();
 const slowReply=page.waitForResponse('**/api/monitor/history?period=day');
 finish();
 await slowReply;
 assert.match(await page.locator('#mon-history-state').innerText(),/30 min/);
 state.reject=true;
 await page.selectOption('#mon-watch','device4');
 await page.click('#mon-apply');
 await page.locator('.toast.bad').waitFor();
 assert.equal(await page.locator('#mon-watch').inputValue(),'device4');
 assert.equal(state.target,undefined);
 state.epoch='new';
 state.empty=true;
 await page.evaluate(()=>refresh());
 await page.click('[data-mon="history"]');
 await page.locator('#mon-speed .mon-note').waitFor();
 assert.equal(await page.locator('#mon-watch').inputValue(),'');
 assert.equal(await page.locator('#mon-speed svg').count(),0);
});

test('Prometheus token is shown once, stays enabled on tab switch and can be revoked',async t=>{
 const {page,fixture:state}=await fixture(t,390,'ru');
 await page.click('[data-mon="history"]');
 await page.click('[data-export-op=create]');
 await page.locator('#mon-token-title').waitFor();
 assert.equal(await page.locator('dialog[aria-labelledby=mon-token-title] input').inputValue(),'sample-test-token');
 await page.locator('[data-token-close]').last().click();
 assert.equal(await page.locator('#mon-token-title').count(),0);
 await page.click('[data-mon="events"]');
 await page.click('[data-mon="history"]');
 page.once('dialog',d=>d.accept());
 await page.click('[data-export-op=revoke]');
 await page.locator('[data-export-op=create]').waitFor();
 assert.equal(state.token,false);
});

if(process.env.TSK_PREVIEWS)for(const width of [390,1490]){
 test('network history preview '+width,async t=>{
  const {page,fixture:state}=await fixture(t,width,'ru');
  state.preview=true;
  state.target='device1';
  state.alerts=[{at:Math.floor(Date.now()/1000)-245,kind:'peer',subject:'Tablet',state:'problem',duration:245}];
  state.snap.data.routing.routes=[];
  state.epoch='preview';
  await page.evaluate(()=>refresh());
  await page.locator('#mon-alert-count:not(:empty)').waitFor();
  await page.evaluate(()=>{delete data.tailscale.self.KeyExpiry});
  await page.click('[data-mon="history"]');
  await page.locator('#mon-latency svg').waitFor();
  await page.evaluate(()=>window.scrollTo(0,0));
  await visual(page,width,'history-preview');
 });
}

test('expired checks, untrusted names, absent fields and offline clients',async t=>{
 const {page,fixture:state}=await fixture(t,390,'en');
 state.age=301;
 await page.click('#mon-run');
 await page.getByText('Results expired.',{exact:false}).waitFor();
 assert.equal(await page.locator('.mon-regions').count(),0);
 await page.click('[data-mon="map"]');
 await page.evaluate(()=>{
  data.tailscale.peers[0].HostName='<img src=broken>';
  data.tailscale.peers[0].Active=null;
  panelMonitor.tick();
 });
 assert.equal(await page.locator('#mon-body img').count(),0);
 assert.match(await page.locator('#mon-body').innerText(),/Unknown path/);
 await page.evaluate(()=>showUnavailable('offline'));
 assert.ok(await page.locator('#mon-run').isDisabled());
 assert.ok(await page.locator('#mon-save').isDisabled());
});

test('reject stale network reply after account switch',async t=>{
 const {page,fixture:state}=await fixture(t,1200,'en');
 let release;
 state.delay=new Promise(r=>release=r);
 const wait=page.waitForRequest(r=>r.url().endsWith('/monitor/check'));
 await page.click('#mon-run');await wait;
 state.epoch='second';
 await page.evaluate(()=>refresh());
 const reply=page.waitForResponse(r=>r.url().endsWith('/monitor/check'));
 release();await reply;
 await page.click('[data-mon="checks"]');
 assert.equal(await page.locator('.mon-regions').count(),0);
 assert.doesNotMatch(await page.locator('#mon-notice').innerText(),/IPv6/);
});

test('IPv6 inside the tunnel remains independent of an IPv4-only uplink',async t=>{
 const {page,fixture:state}=await fixture(t,320,'ru');
 state.checks={tunnel6:'ok',netcheck6:'unconfirmed',default6:'absent',control6:'warn',https6:false,dns4:'ok',dns6:'ok',ip6:'fd7a::abc'};
 await page.click('#mon-run');
 await page.locator('.mon-regions').waitFor();
 assert.doesNotMatch(await page.locator('#mon-notice').innerText(),/IPv6/);
 assert.match(await page.locator('[data-check=tunnel6]').innerText(),/Адрес назначен/);
 assert.match(await page.locator('[data-check=control6]').innerText(),/Сервер доступен по IPv4/);
 assert.match(await page.locator('[data-check=netcheck6]').innerText(),/нет общего маршрута/);
 assert.match(await page.locator('[data-check=dns]').innerText(),/AAAA · есть/);
 await visual(page,320,'ipv6');
 const get=page.waitForEvent('download');
 await page.click('#mon-save');
 const report=await fs.readFile(await (await get).path(),'utf8');
 assert.doesNotMatch(report,/fd7a|never-in-report/);
 const observed=JSON.parse(report).checks;
 for(const key of ['tunnel6','netcheck6','default6','dns4','dns6','control6'])assert.equal(observed[key],state.checks[key]);
});

test('an IPv6 HTTPS error is not hidden by a missing default route',async t=>{
 const {page,fixture:state}=await fixture(t,390,'en');
 state.checks={tunnel6:'absent',netcheck6:'unconfirmed',default6:'absent',control6:'warn',https6:true,dns4:'ok',dns6:'ok'};
 await page.click('#mon-run');
 await page.locator('.mon-regions').waitFor();
 assert.match(await page.locator('#mon-notice').innerText(),/IPv6/);
 assert.match(await page.locator('[data-check=control6]').innerText(),/HTTPS responded/);
 assert.match(await page.locator('[data-check=tunnel6]').innerText(),/only lists IPv4/);
 await visual(page,390,'ipv6-error');
});

test('missing AAAA differs from missing netcheck output',async t=>{
 const {page,fixture:state}=await fixture(t,390,'en');
 state.checks={control6:'na',dns4:'ok',dns6:'absent',default6:'present'};
 await page.click('#mon-run');
 await page.locator('.mon-regions').waitFor();
 assert.doesNotMatch(await page.locator('#mon-notice').innerText(),/IPv6/);
 assert.match(await page.locator('[data-check=control6]').innerText(),/no AAAA/);
 assert.match(await page.locator('[data-check=netcheck6]').innerText(),/No IPv6 result.*contains a default route/);
 assert.match(await page.locator('[data-check=tunnel6]').innerText(),/Unknown/);
});

test('duplicate ZeroTier paths are informational and IPv4 success stays visible',async t=>{
 const {page,fixture:state}=await fixture(t,390,'ru');
 state.control6='unreachable';
 for(const r of state.snap.data.routing.routes){
  if(r.issues.length)r.issues=['overlay-overlap'];
  if(r.source==='peer')r.installed=true;
 }
 await page.click('#mon-run');
 await page.locator('.mon-regions').waitFor();
 assert.doesNotMatch(await page.locator('#mon-notice').innerText(),/IPv6|пересечен|LAN/i);
 assert.match(await page.locator('#mon-body').innerText(),/Нет пути/);
 await page.click('[data-mon="routes"]');
 assert.match(await page.locator('#mon-body').innerText(),/в ZeroTier — 1/);
 await page.check('#mon-overlap');
 assert.equal(await page.locator('.mon-row:not(.mon-heading)').count(),2);
});


for(const [width,lang] of [[320,'ru'],[390,'en'],[1490,'ru']]){
 test('multi-peer background probes, jitter, explicit path check at '+width,async t=>{
  const {page,calls,fixture:state}=await fixture(t,width,lang);
  state.multi={targets:[],target_revision:'initial',peer_quality:[]};
  await page.click('[data-mon="history"]');
  await page.click('#mon-peer-picker summary');
  assert.equal(await page.locator('#mon-watch').isVisible(),false);
  const choice=i=>page.locator('#mon-peer-options input[value=device'+i+']');
  for(const i of [0,1,2,4])await choice(i).check();
  assert.equal(await choice(3).isDisabled(),true);
  await page.evaluate(()=>panelMonitor.tick());
  assert.equal(await choice(4).isChecked(),true);
  assert.deepEqual(state.multi.targets,[]);
  await visual(page,width,'multi-select');
  await page.click('#mon-apply');
  await page.locator('[data-quality=device0]').waitFor();
  assert.deepEqual(state.multi.targets,['device0','device1','device2','device4']);
  assert.equal(await page.locator('#mon-latency .traffic-line.traffic-jitter').count(),1);
  const plot=page.locator('#mon-latency svg');
  assert.match(await plot.getAttribute('aria-valuetext'),/(Jitter|Джиттер) —/);
  await plot.press('ArrowLeft');
  assert.match(await plot.getAttribute('aria-valuetext'),/(Jitter|Джиттер) 5/);
  await page.click('[data-quality=device1]');
  assert.match(await page.locator('.mon-peer-stats').innerText(),/13/);
  assert.match(await page.locator('.mon-path-detail').innerText(),/DERP/);
  assert.ok(!calls.includes('peer-path')&&!calls.includes('ping'));
  await page.click('#mon-peer-check');
  await page.locator('.mon-path-detail time').waitFor();
  assert.match(await page.locator('.mon-path-detail').innerText(),/(зависимости от назначения|varies by destination)/);
  await visual(page,width,'multi-quality');
  await page.click('[data-quality=device2]');
  assert.equal(await page.locator('.mon-path-detail').count(),0);
  assert.equal(calls.filter(v=>v==='peer-path').length,1);
  await page.click('#mon-peer-picker summary');
  await choice(1).uncheck();
  state.multi.target_revision='another-tab';
  await page.click('[data-period=week]');
  await page.locator('#mon-peer-reload').waitFor();
  assert.equal(await page.locator('#mon-apply').isDisabled(),true);
  await page.click('#mon-peer-reload');
  assert.equal(await choice(1).isChecked(),true);
  for(const i of [0,1,2,4])await choice(i).uncheck();
  await page.click('#mon-apply');
  await page.locator('#mon-latency svg').waitFor({state:'detached'});
  assert.deepEqual(state.multi.targets,[]);
  assert.equal(calls.filter(v=>v==='targets').length,2);
 });
}
