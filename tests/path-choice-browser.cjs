const {before,after,test}=require('node:test');
const assert=require('node:assert/strict');
const path=require('node:path');
const {chromium}=require('playwright');
const web=path.resolve(__dirname,'../web'),origin='http://choice.test';
let browser;
before(async()=>{browser=await chromium.launch({channel:process.env.TSK_CHROMIUM_CHANNEL})});
after(async()=>{await browser?.close()});

async function fixture(t,width,lang,config={},dashboard={}){
 const p=await browser.newPage({viewport:{width,height:900},colorScheme:lang==='ru'?'dark':'light'});
 p.setDefaultTimeout(5000);
 const state={calls:[],errors:[]};
 const view={revision:'rev',self:'100.64.1.1',saved:0,limit:64,ipv6:true,rows:[{ts:'10.0.0.0/24',zt:'10.0.0.0/24',device:'zt0'},{ts:'10.0.1.0/24',zt:'10.0.1.0/25',device:'<img>',reason:'nested'}],...config};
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
    tailscale:{monitor_epoch:'one',online:true,backend_state:'Running',prefs:{},self:{ID:'self',HostName:'Test',TailscaleIPs:[view.self]},peers:[]},...dashboard});
   case '/api/update-notices':return send({client:{status:'ok'},panel:{status:'ok'}});
   case '/api/monitor':return send({epoch:'one',sample:{at:1,data:{metrics:{},routing:{routes:[],complete:true}}},history:{enabled:true,alerts:[]}});
   case '/api/path-choice':{
    assert.equal(q.headers()['x-csrf-token'],'test');
    const req=q.postDataJSON();
    state.calls.push(req.action);
    switch(req.action){
     case 'view':return send(view);
     case 'check_client':
      assert.deepEqual(Object.keys(req).sort(),['action','key','revision']);
      return send({key:req.key,ip:req.key.split('|')[1],bridge:'br0',device:'zt0',expected:'zt0',target:'10.0.0.25',monitor:{tcp:8443},ms:31,checked:1700000000});
     case 'preview_group':
      state.lan=req;
      return send({routes:[{ip:'192.168.22.1',bridge:'br0',before:'zt0',after:'opkgtun0'}],ticket:'test'});
     case 'preview_lan':
      state.lan=req;
      state.mode=req.mode;
      return send({primary_ms:21,backup_ms:42,routes:req.clients.map(key=>({ip:key.split('|')[1],bridge:'br0',before:'zt0',after:'opkgtun0'})),backup:'zt0',ticket:'test'});
     case 'preview':
      assert.equal(req.prefix,'10.0.0.0/24');
      if(req.target!=='10.0.0.1')return send({error:'path_target'},409);
      state.mode=req.mode;
      return send({before:'zt0',after:'opkgtun0',ticket:'test'});
     case 'try':
      assert.equal(req.ticket,'test');
      view.trial={prefix:'10.0.0.0/24',mode:state.mode,target:'10.0.0.1',id:'lease',mine:true,seconds:42};
      return send({ok:true});
     case 'confirm':
      assert.equal(req.id,'lease');view.rows[0].mode=state.mode;view.saved=1;view.rows[0].applied=true;
      delete view.trial;
      return send({ok:true});
     case 'cancel':
      assert.equal(req.id,'lease');delete view.trial;
      return send({ok:true});
     default:return send({},400);
    }
   }
   default:return send({},404);
  }
 });
 await p.goto(origin+'/?lang='+lang+'#path-choice');
 await p.locator('[data-path-refresh]').waitFor();
 return {p,state};
}
for(const [width,lang] of [[320,'ru'],[390,'en'],[1280,'ru']])test('Network preference trial, confirm and cancel '+width,async t=>{
 const {p,state}=await fixture(t,width,lang);
 const el=q=>p.locator(q);
 const button=action=>el('[data-path-'+action+']');
 const testHost=el('#path-edit input[name=target]');
 const submit=el('#path-edit button[type=submit]');
 assert.equal(await button('edit').count(),1);
 assert.equal(await el('#path-choices img').count(),0);
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 await button('edit').click();
 await testHost.fill('10.0.0.2');
 await submit.click();
 await button('error').waitFor();
 assert.equal(await button('try').count(),0);
 await testHost.fill('10.0.0.1');
 await submit.click();
 await button('try').waitFor();
 assert.deepEqual(state.calls,['view','preview','preview']);
 await button('try').click();
 await button('confirm').click();
 await button('edit').click();
 await testHost.fill('10.0.0.1');
 await submit.click();
 await button('try').click();
 await button('cancel').click();
 await button('edit').waitFor();
 assert.deepEqual(state.calls.slice(-9),['try','view','confirm','view','preview','try','view','cancel','view']);
 assert.match(await el('#path-choices tbody').textContent(),/Tailscale/);
});
test('Rule priority in use disables editing',async t=>{
 const {p,state}=await fixture(t,720,'en',{blocked:'path_busy'});
 assert.equal(await p.locator('[data-path-edit]').count(),0);
 assert.deepEqual(state.calls,['view']);
});

for(const [width,lang] of [[320,'ru'],[1050,'en']])test('LAN group preview picks only current eligible clients '+width,async t=>{
 const list=['192.168.22.1','192.168.22.2','192.168.22.3'].map((ip,i)=>({ip,mac:'02:00:00:00:00:0'+i,bridge:'br0',group:i===2?'':'Team A',key:'10.0.0.0/24|'+ip+'|br0'}));
 const {p,state}=await fixture(t,width,lang,{clients:{'10.0.0.0/24':list}});
 await p.locator('[data-path-lan]').click();
 await p.locator('[data-path-group="Team A"]').click();
 assert.equal(await p.locator('input[name=client]:checked').count(),2);
 await p.locator('input[name=failover]').check();
 await p.locator('input[name=target]').fill('10.0.0.9');
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 await p.locator('#path-edit button[type=submit]').click();
 await p.locator('[data-path-try]').waitFor();
 assert.deepEqual(state.lan.clients,list.slice(0,2).map(c=>c.key));
 assert.equal(state.lan.failover,true);
 assert.match(await p.locator('#path-choices .rec-pane').textContent(),/opkgtun0/);
 assert.deepEqual(state.calls,['view','preview_lan']);
});

test('A destination already reserved by the router leaves unrelated peers editable',async t=>{
 const {p,state}=await fixture(t,390,'en',{rows:[
  {ts:'10.0.0.0/24',zt:'10.0.0.0/24',device:'zt0',reason:'path_reserved'},
  {ts:'10.0.1.0/24',zt:'10.0.1.0/24',device:'zt0'}
 ]});
 assert.equal(await p.locator('[data-path-edit]').count(),1);
 assert.match(await p.locator('[data-path-edit]').getAttribute('aria-label'),/10\.0\.1\.0/);
 assert.match(await p.locator('#path-choices tbody').textContent(),/priority 6/);
 assert.deepEqual(state.calls,['view']);
});

test('Group inheritance previews the name rather than a fixed client snapshot',async t=>{
 const clients=[{ip:'192.168.22.1',mac:'02:00:00:00:00:01',bridge:'br0',group:'Team A',key:'10.0.0.0/24|192.168.22.1|br0'}];
 const {p,state}=await fixture(t,390,'en',{clients:{'10.0.0.0/24':clients}});
 await p.click('[data-path-lan]');
 await p.selectOption('[name=inherit]','Team A');
 assert.ok(await p.isDisabled('[name=client]'));
 await p.fill('[name=target]','10.0.0.9');
 await p.click('#path-edit button[type=submit]');
 await p.waitForSelector('[data-path-try]');
 assert.deepEqual(state.calls,['view','preview_group']);
 assert.equal(state.lan.group,'Team A');
 assert.equal(state.lan.clients,undefined);
 assert.match(await p.locator('#path-choices .rec-pane').innerText(),/future members/);
});

test('Nested LAN scope and IPv6 router are independent',async t=>{
 const key='10.1.1.0/24',client={ip:'192.168.22.1',mac:'02:00:00:00:00:01',bridge:'br0',group:'Team',key:key+'|192.168.22.1|br0'};
 const rows=[{ts:'10.1.0.0/16',zt:key,scope:key,device:'zt0'},{ts:'fd12:1234::/64',zt:'fd12:1234::/64',device:'zt0'}];
 const {p,state}=await fixture(t,390,'ru',{rows,clients:{[key]:[client]}});
 assert.equal(await p.locator('[data-path-lan]').count(),1);
 await p.locator('[data-path-edit="1"]').click();
 const target=p.locator('#path-edit [name=target]');
 assert.match(await p.locator('#path-edit').innerText(),/IPv6/);
 assert.equal(await target.getAttribute('maxlength'),'39');
 await p.reload();
 await p.click('[data-path-lan]');
 await p.fill('#path-edit [name=target]','10.1.1.4');
 await p.click('#path-edit button[type=submit]');
 await p.waitForSelector('[data-path-try]');
 assert.equal(state.lan.prefix,key);
 assert.deepEqual(state.lan.clients,[client.key]);
});

test('An IPv6 grant selects only an individual LAN client on a narrow phone',async t=>{
 const key='fd12:cafe:abcd:9876::/64',ip='fd12:1000:abcd:1234:5678:9abc:def0:abcd';
 const client={ip,mac:'02:00:00:00:00:01',bridge:'br0',key:key+'|'+ip+'|br0'};
 const rows=[{ts:'fd12:cafe:abcd::/48',zt:key,scope:key,device:'zt0'}];
 const {p,state}=await fixture(t,320,'ru',{rows,clients:{[key]:[client]}});
 await p.click('[data-path-lan]');
 assert.equal(await p.locator('#path-edit [name=target]').getAttribute('maxlength'),'39');
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 await p.fill('#path-edit [name=target]','fd12:cafe:abcd:9876::7');
 await p.click('#path-edit button[type=submit]');
 await p.waitForSelector('[data-path-try]');
 assert.deepEqual(state.lan.clients,[client.key]);
 assert.equal(state.lan.prefix,key);
 assert.equal(state.lan.target,'fd12:cafe:abcd:9876::7');
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
});

test('IPv6 inheritance previews only eligible group clients and honors an individual override',async t=>{
 const key='fd12:cafe:abcd:9876::/64';
 const clients=[1,2,3].map(i=>({ip:'fd12:1000::'+i,mac:'02:00:00:00:00:0'+i,bridge:'br0',group:i===3?'Visitors':'Team',key:key+'|fd12:1000::'+i+'|br0'}));
 const rows=[{ts:'fd12:cafe:abcd::/48',zt:key,scope:key,device:'zt0'}];
 const {p,state}=await fixture(t,320,'en',{rows,clients:{[key]:clients},client_rules:[{...clients[1],prefix:key,mode:'ts',inherited:false,target:'fd12:cafe:abcd:9876::9'}]});
 await p.click('[data-path-lan]');
 await p.click('[data-path-group="Team"]');
 assert.equal(await p.locator('[name=client]:checked').count(),2);
 await p.selectOption('[name=inherit]','Team');
 assert.equal(await p.locator('[name=client]:checked').count(),1);
 assert.equal(await p.locator('[name=client]:disabled').count(),3);
 await p.fill('#path-edit [name=target]','fd12:cafe:abcd:9876::7');
 await p.click('#path-edit button[type=submit]');
 await p.waitForSelector('[data-path-try]');
 assert.deepEqual(state.calls,['view','preview_group']);
 assert.equal(state.lan.group,'Team');
 assert.equal(state.lan.prefix,key);
 assert.equal(state.lan.clients,undefined);
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
});

test('Linux exit plan exports a client group and optional backup only after validating every member',async t=>{
 const {p,state}=await fixture(t,390,'ru');
 const form=p.locator('#exit-profiles');
 await form.locator('..').locator('summary').click();
 for(const [name,value] of Object.entries({parent:'eth0',lan:'192.168.10.0/24',router:'192.168.10.1'})){
  await form.locator('[name="'+name+'"]').fill(value);
 }
 const entries=form.locator('[name=profiles]'),submit=form.locator('button[type=submit]');
 const members=Array.from({length:32},(_,i)=>'192.168.10.'+(i+11));
 const exits=' 192.168.10.240 100.64.0.2';
 const valid=members.join(',')+exits+' 100.64.0.3';
 for(const [invalid,n] of [
  [members.concat('192.168.10.49').join(',')+exits,1],
  [members[0]+','+members[0]+exits,1],
  [members[0]+',192.168.10.240'+exits,1],
  [members[0]+',192.168.11.9'+exits,1],
  [members[0]+exits+' 100.64.0.2',1],
  [members[0]+exits+' 192.168.10.9',1],
  [valid+'\n'+members.at(-1)+' 192.168.10.241 100.64.0.4',2]
 ]){
  await entries.fill(invalid);
  await submit.click();
  assert.match(await form.locator('[data-profile-status]').textContent(),new RegExp('строке '+n));
 }
 await entries.fill(valid+'\n192.168.10.60 192.168.10.241 100.64.0.5');
 const download=p.waitForEvent('download');
 await submit.click();
 const file=await download;
 const plan=JSON.parse(await require('node:fs/promises').readFile(await file.path(),'utf8'));
 assert.deepEqual(plan.profiles,[
  {client:members[0],members:members.slice(1),gateway:'192.168.10.240',exit:'100.64.0.2',backup:'100.64.0.3'},
  {client:'192.168.10.60',gateway:'192.168.10.241',exit:'100.64.0.5'}
 ]);
 assert.deepEqual(state.calls,['view']);
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
});

test('Two gateway plan is local data only and rejects address collisions',async t=>{
 const {p,state}=await fixture(t,320,'en');
 const form=p.locator('#exit-profiles');
 await form.locator('..').locator('summary').click();
 for(const [name,value] of Object.entries({parent:'eth0',lan:'192.168.10.0/24',router:'192.168.10.1',server:'https://test.example',profiles:'192.168.10.5 192.168.10.240 100.64.0.2\n192.168.10.6 192.168.10.240 100.64.0.3'})){
  await form.locator('[name="'+name+'"]').fill(value);
 }
 const submit=form.locator('button[type=submit]');
 await submit.click();
 assert.match(await form.locator('[data-profile-status]').textContent(),/line 2/);
 await form.locator('[name=profiles]').fill('192.168.10.5 192.168.10.240 100.64.0.2\n192.168.10.6 192.168.10.241 100.64.0.3');
 const download=p.waitForEvent('download');
 await submit.click();
 const file=await download;
 assert.equal(file.suggestedFilename(),'exit-profiles.json');
 await form.locator('[data-dhcp-guide] summary').click();
 const macs=form.locator('[data-dhcp-client]');
 await macs.nth(0).fill('02:00:00:00:00:01');await macs.nth(1).fill('02:00:00:00:00:01');
 await form.locator('[data-dhcp-save]').click();
 assert.match(await form.locator('[data-dhcp-note]').innerText(),/duplicates/);
 await macs.nth(1).fill('02:00:00:00:00:02');
 const bindings=p.waitForEvent('download');await form.locator('[data-dhcp-save]').click();
 const out=await bindings;assert.equal(out.suggestedFilename(),'clients.txt');
 assert.equal(await require('node:fs/promises').readFile(await out.path(),'utf8'),'192.168.10.5 02:00:00:00:00:01\n192.168.10.6 02:00:00:00:00:02\n');
 await form.locator('[data-dhcp-guide] summary').click();
 const plan=JSON.parse(await require('node:fs/promises').readFile(await file.path(),'utf8'));
 assert.equal(plan.interface,'eth0');
 assert.equal(plan.server,'https://test.example');
 assert.equal(plan.profiles.length,2);
 assert.deepEqual(plan.profiles[1],{client:'192.168.10.6',gateway:'192.168.10.241',exit:'100.64.0.3'});
 assert.deepEqual(state.calls,['view']);
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
});

test('One service probe and latency preference need explicit selection and preview',async t=>{
 const key='10.0.0.0/24|192.168.22.1|br0';
 const {p,state}=await fixture(t,320,'en',{clients:{'10.0.0.0/24':[{key,ip:'192.168.22.1',bridge:'br0',mac:'02:00:00:00:00:01'}]}});
 await p.locator('[data-path-lan]').click();
 const form=p.locator('#path-edit');
 assert.equal(await form.locator('[name=quality]').isVisible(),false);
 await form.locator('[name=failover]').check();
 assert.equal(await form.locator('[name=quality]').isChecked(),false);
 await form.locator('[name=quality]').check();
 await form.locator('[name=failover]').uncheck();
 assert.equal(await form.locator('[name=quality]').isChecked(),false);
 await form.locator('[name=failover]').check();
 await form.locator('[name=quality]').check();
 await form.locator('[name=target]').fill('10.0.0.21');
 await form.locator('[name=tcp]').fill('65536');
 await form.locator('button[type=submit]').click();
 assert.deepEqual(state.calls,['view']);
 await form.locator('[name=tcp]').fill('443');
 await form.locator('button[type=submit]').click();
 await p.waitForSelector('[data-path-try]');
 assert.deepEqual(state.lan.monitor,{quality:true,tcp:443});
 assert.deepEqual(state.calls,['view','preview_lan']);
 assert.match(await p.locator('#path-choices .rec-pane').textContent(),/TCP 443.*21 ms.*42 ms/);
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
});

test('Client thresholds stay optional, enforce the safety floor and reach review',async t=>{
 const key='10.0.0.0/24|192.168.22.1|br0';
 const {p,state}=await fixture(t,320,'en',{clients:{'10.0.0.0/24':[{key,ip:'192.168.22.1',bridge:'br0',mac:'02:00:00:00:00:01'}]}});
 await p.locator('[data-path-lan]').click();
 const f=p.locator('#path-edit');
 await f.locator('[name=target]').fill('10.0.0.21');
 await f.locator('[name=failover]').check();
 assert.ok(await f.locator('[name=gap]').isDisabled());
 await f.locator('[name=quality]').check();
 await f.locator('[name=gap]').fill('14');
 await f.locator('[name=gain]').fill('35');
 await f.locator('button[type=submit]').click();
 assert.deepEqual(state.calls,['view']);
 await f.locator('[name=gap]').fill('42');
 await f.locator('button[type=submit]').click();
 await p.waitForSelector('[data-path-try]');
 assert.deepEqual(state.lan.monitor,{quality:true,gap_ms:42,gain_percent:35});
 assert.match(await p.locator('#path-choices .rec-pane').textContent(),/42 ms and 35%/);
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
});

test('Latency rule restores settings and the measured TCP path',async t=>{
 const client={key:'10.0.0.0/24|192.168.22.1|br0',ip:'192.168.22.1',bridge:'br0',mac:'02:00:00:00:00:01'};
 const {p}=await fixture(t,390,'ru',{clients:{'10.0.0.0/24':[client]},client_rules:[{
  ...client,mode:'ts',active:'zt',prefix:'10.0.0.0/24',target:'10.0.0.25',monitor:{quality:true,tcp:8443,gap_ms:35,gain_percent:40},
  failover:true,checked:1700000000,primary_up:true,backup_up:true,primary_ms:95,backup_ms:20,advantage:'zt',samples:2
 }]});
 const card=await p.locator('#path-choices tbody').last().textContent();
 assert.match(card,/TCP 8443.*95 мс.*20 мс.*2\/3/s);
 await p.locator('[data-path-check]').click();
 await p.waitForSelector('#path-choices tbody [role=status]');
 assert.match(await p.locator('#path-choices tbody [role=status]').textContent(),/br0 → zt0 → 10.0.0.25.*31 мс/s);
 await p.locator('[data-path-lan]').click();
 assert.equal(await p.locator('[name=tcp]').inputValue(),'8443');
 assert.equal(await p.locator('[name=gap]').inputValue(),'35');
 assert.equal(await p.locator('[name=gain]').inputValue(),'40');
 assert.equal(await p.locator('[name=quality]').isChecked(),true);
 assert.equal(await p.locator('[name=target]').inputValue(),'10.0.0.25');
});

test('Linux wizard picks approved clients and online exits, edits profiles and exports local steps',async t=>{
 const {p,state}=await fixture(t,320,'en',{},{
  lan_access:{devices:['192.168.10.11 aa','192.168.10.12 bb','192.168.10.13 cc'],device_modes:{'192.168.10.13 cc':'deny'}},
  tailscale:{monitor_epoch:'one',online:true,backend_state:'Running',prefs:{},self:{ID:'self',HostName:'Test',TailscaleIPs:['100.64.1.1']},peers:[1,2,3,4].map(n=>({ID:'p'+n,TailscaleIPs:['100.64.3.'+n],HostName:'Peer '+n,Online:n!==4,ExitNodeOption:n!==3}))}
 });
 const form=p.locator('#exit-profiles');
 await form.locator('..').locator('summary').click();
 for(const [name,value] of Object.entries({parent:'eth0',lan:'192.168.10.0/24',router:'192.168.10.1'})){
  await form.locator('[name="'+name+'"]').fill(value);
 }
 await form.locator('[data-profile-new]').click();
 assert.equal(await form.locator('[data-profile-pick=members] option').count(),3);
 assert.equal(await form.locator('[data-profile-pick=primary] option').count(),3);
 for(const [name,value] of [['members','192.168.10.11'],['members','192.168.10.12'],['primary','100.64.3.1'],['backup','100.64.3.2']]){
  await form.locator('[data-profile-pick='+name+']').selectOption(value,{force:true});
 }
 await form.locator('[name=gateway]').fill('192.168.10.11');
 await form.locator('[data-profile-save]').click();
 assert.match(await form.locator('[data-profile-status]').textContent(),/line 1/);
 await form.locator('[name=gateway]').fill('192.168.10.240');
 await form.locator('[data-profile-save]').click();
 assert.equal(await form.locator('[name=profiles]').inputValue(),'192.168.10.11,192.168.10.12 192.168.10.240 100.64.3.1 100.64.3.2');
 await form.locator('[data-profile-edit]').click();
 await form.locator('[name=gateway]').fill('192.168.10.241');
 await form.locator('[data-profile-save]').click();
 const download=p.waitForEvent('download');
 await form.locator('button[type=submit]').click();
 const file=await download;
 const plan=JSON.parse(await require('node:fs/promises').readFile(await file.path(),'utf8'));
 assert.equal(plan.profiles[0].gateway,'192.168.10.241');
 assert.match(await form.locator('[data-profile-next]').textContent(),/run exit-profiles.json 192\.168\.10\.241/);
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 await form.locator('[data-profile-drop]').click();
 assert.equal(await form.locator('[name=profiles]').inputValue(),'');
 assert.equal(await form.locator('[data-profile-next]').textContent(),'');
 assert.deepEqual(state.calls,['view']);
});

test('profile file import validates before replacing the draft and previews all clients',async t=>{
 const {p}=await fixture(t,370,'en',{exit_host:{netns:false,tun:true}});
 const form=p.locator('#exit-profiles');
 await form.locator('..').locator('summary').click();
 const plan={interface:'enp1s0',lan:'192.168.10.0/24',router:'192.168.10.1',profiles:[
  {client:'192.168.10.11',members:['192.168.10.12'],gateway:'192.168.10.240',exit:'100.64.3.1'},
  {client:'192.168.10.13',gateway:'192.168.10.241',exit:'100.64.3.2'}]};
 const file=obj=>form.locator('[data-profile-file]').setInputFiles({name:'exit-profiles.json',mimeType:'application/json',buffer:Buffer.from(JSON.stringify(obj))});
 await file(plan);
 const rows=form.locator('[data-profile-review] tbody tr');
 await rows.last().waitFor();
 assert.equal(await rows.count(),3);
 const original=await form.locator('[name=profiles]').inputValue();
 await file({...plan,unexpected:'x'});
 await form.locator('[data-profile-status]').filter({hasText:'16 KiB'}).waitFor();
 assert.equal(await form.locator('[name=profiles]').inputValue(),original);
 await file({...plan,profiles:[plan.profiles[0],plan.profiles[0]]});
 await form.locator('[data-profile-status]').filter({hasText:'line 2'}).waitFor();
 assert.equal(await form.locator('[name=profiles]').inputValue(),original);
 await form.locator('[data-profile-validate]').click();
 assert.equal(await rows.count(),3);
});
