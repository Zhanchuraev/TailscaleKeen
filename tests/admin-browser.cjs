const {before,after,test}=require('node:test');
const assert=require('node:assert/strict');
const path=require('node:path');
const {chromium}=require('playwright');

const web=path.resolve(__dirname,'../web');
const secret='fixture-only-entered-token';
const wrapped='test_only-saved-credential_'.repeat(4);
const sample={id:'42',name:'test-router',hostname:'<input autofocus>',ips:['100.64.1.1','fd7a:115c:a1e0::abcd'],
 online:true,authorized:true,revision:'etag-4',user:'User 1',advertised:['0.0.0.0/0','::/0','192.0.2.0/24'],approved:['198.51.100.0/24'],tags:[]};
let browser;
before(async()=>{browser=await chromium.launch({channel:process.env.TSK_CHROMIUM_CHANNEL})});
after(async()=>{await browser?.close()});

async function fixture(t,{width=1280,origin='http://127.0.0.1:18092',lang='en',server='https://hs.example.org',saving=false,role}={}){
 const page=await browser.newPage({viewport:{width,height:840},colorScheme:width<480?'dark':'light'});
 const data={devices:[{...sample}],users:[{id:'7',name:'user-7',email:'owner@example.org'}]};
 const app={page,data,calls:[],signedIn:true,origin,server};
 const errors=[];
 page.setDefaultTimeout(4800);
 page.on('pageerror',err=>errors.push(err.message));
 t.after(async()=>{await page.context().close();assert.deepEqual(errors,[])});
 await page.route('**/*',async r=>{
  const req=r.request(),url=new URL(req.url()),p=url.pathname;
  if(url.origin!==origin||[secret,wrapped].some(key=>url.href.includes(key)||JSON.stringify(req.headers()).includes(key)||
     (p!=='/api/admin'&&req.postData()?.includes(key)))){
   errors.push('unexpected external request or credential leak');return r.abort();
  }
  if(p==='/')return r.fulfill({path:path.join(web,'index.html')});
  if(p.startsWith('/static/'))return r.fulfill({path:path.join(web,p.slice(8))});
  const send=(json,status=200)=>r.fulfill({json,status});
  if(p==='/api/session')return send({authenticated:app.signedIn,role,configured:true,version:'1.26.0',csrf:'csrf-fixture'});
  if(p==='/api/dashboard')return send({admin_access_warning:app.warning,panel_version:'1.26.0',config:{},system:{},jobs:[],devices:{},tailscale:{online:true,
   backend_state:'Running',prefs:{ControlURL:app.server},version:'1.106.6',self:{ID:'42',HostName:'local-router'},health:[],peers:[]}});
  if(p==='/api/logout'){app.signedIn=false;return send({})}
  if(p==='/api/admin'){
   const body=req.postDataJSON();
   assert.equal(req.method(),'POST');
   assert.equal(req.headers()['x-csrf-token'],'csrf-fixture');
   if(['tailLockView','tailLockSign'].includes(body.action)){
    assert.equal(role,'owner');
    assert.deepEqual(Object.keys(body).sort(),body.action==='tailLockSign'?['action','expect','node','revision','rotation']:['action']);
    app.calls.push(body);
    return send({router:'local-node',revision:'lock-rev',canSign:true,enabled:true,signed:true,trusted:1,visible:1,signers:[{suffix:'f'.repeat(12),votes:1,local:true}],changes:['add-key','checkpoint'],pending:[{name:'joining',suffix:'0123456789ab'}]});
   }
   if(['certView','certIssue','controllerJournal'].includes(body.action)){
    assert.equal(role,'owner');
    assert.deepEqual(Object.keys(body).sort(),body.action==='certIssue'?['action','expect','revision']:['action']);
    app.calls.push(body);
    if(body.action==='controllerJournal')return send({events:[{at:1700000000,provider:'headscale',action:'applyPolicy',target:'a123',user:'owner',status:200}]});
    return send({domain:'demo.example.ts.net',revision:'fixture-revision',installed:body.action==='certIssue',expires:'2030-01-01T10:00:00Z',path:'/opt/state/current'});
   }
   if(Object.hasOwn(body,'savedToken')){
    assert.equal(saving,true);
    assert.equal(body.savedToken,app.tokens?.get(body.server)||wrapped);
    assert.ok(!Object.hasOwn(body,'token')&&!Object.hasOwn(body,'remember'));
   }else assert.equal(body.token,secret);
   app.calls.push(body);
   if(app.guard&&await app.guard(body,r,send))return;
   if(saving&&body.action==='list'&&body.remember===true){
    return send({...app.data,...(saving==='failed'?{saveFailed:true}:{savedToken:wrapped})});
   }
   if(body.action==='list')return send(app.data);
   if(body.action==='getRoutes')return send({advertised:sample.advertised,approved:[]});
   if(body.action==='rename')app.data.devices[0].name=body.name;
   if(body.action==='routes')app.data.devices[0].approved=body.approved;
   return send({ok:true});
  }
  return send({});
 });
 await page.goto(origin+'/?lang='+lang+'#admin');
 await page.locator('#admin-shell').waitFor();
 return app;
}
async function connect(app,cloud=false){
 const {page}=app;
 if(cloud)await page.selectOption('#admin-provider','tailscale');
 else if(await page.isVisible('#admin-trusted'))await page.check('#admin-trusted');
 await page.fill('#admin-token',secret);
 await page.click('#admin-connect');
 await page.locator('#admin-refresh').waitFor();
}
async function fits(page){
 assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth&&
  [...document.querySelectorAll('#admin-shell, #admin-editor[open]')].every(el=>el.scrollWidth<=el.clientWidth+1)));
}
async function inspect(page){
 await page.locator('[data-admin-device]').first().click();
 await page.locator('#admin-editor').waitFor();
}
async function clean(page){
 assert.ok(!await page.evaluate(([key,record])=>{
  const surfaces=[location.href,document.cookie,document.documentElement.outerHTML,JSON.stringify(sessionStorage),
   ...[...document.querySelectorAll('input')].map(e=>e.value)];
  return JSON.stringify(localStorage).includes(key)||surfaces.some(v=>v.includes(key)||v.includes(record));
 },[secret,wrapped]));
}

const policyFixture='{\n // keep this note\n "groups":{"group:a":["user-7@"]},\n "acls":[{"action":"accept","src":["*"],"dst":["*:*"]}],\n "ssh":[],\n}';
async function policyPage(t,settings={},opts={}){
 const app=await fixture(t,{saving:true,...opts});
 const {page}=app;
 const config=app.policy={policy:policyFixture,mode:'database',revision:'f'.repeat(32),canRestore:true,backupAt:'2026-10-20T11:45:00Z',...settings};
 app.guard=async(body,r,send)=>{
  if(app.policyGuard&&await app.policyGuard(body,r,send))return true;
  if(body.action==='getPolicy'){await send(config);return true}
  if(body.action==='checkPolicy'){
   assert.equal(body.revision,config.revision);
   await send({valid:true,ticket:config.mode==='database'?'review-ticket':''});return true;
  }
  if(body.action==='applyPolicy'){
   assert.equal(body.ticket,'review-ticket');
   assert.equal(body.revision,config.revision);
   config.policy=body.policy;config.revision='1'.repeat(32);
   await send({ok:true});return true;
  }
  if(body.action==='getPolicyBackup'){await send({policy:'{"acls":[]}',backupAt:config.backupAt});return true}
 };
 await connect(app);
 await page.click('#admin-policy');await page.locator('#policy-check').waitFor();
 return app;
}
test('Access policy is scoped to Headscale. Official login never queries the policy endpoint',async t=>{
 const app=await fixture(t);await connect(app,true);
 assert.equal(await app.page.locator('#admin-policy,#admin-health').count(),0);
 assert.deepEqual(app.calls.map(c=>c.action),['list']);
});
for(const [lang,width] of [['ru',320],['en',1200]]){
 test('Headscale checks group exit pairs, keep overlapping approvals separate and identify backup candidates at '+width,async t=>{
  const app=await fixture(t,{width,lang,saving:true});
  const {data,page,calls}=app;
  const soon=new Date(Date.now()+4*86400000).toISOString();
  const approvals=['192.0.2.0/24','192.0.0.0/16','0.0.0.0/0','::/0'];
  data.devices=[
   {...sample,online:false,approved:approvals,overlapApprovals:[1],expiry:soon},
   {...sample,id:'43',name:'backup-1',expired:true,approved:[],advertised:['192.0.2.0/24']},
   {...sample,id:'44',name:'inactive',approved:approvals.slice(2),advertised:[],expiry:'0001-01-01T00:00:00Z'},
   {...sample,id:'45',name:'<svg onload=alert(1)>',routesUnavailable:true,advertised:[],approved:approvals,expiry:'2020-02-01T00:00:00Z'},
   {...sample,id:'46',name:'another-exit',approved:[],advertised:['::/0','0.0.0.0/0']}
  ];
  await connect(app);
  await page.click('#admin-health');
  await fits(page);
  assert.deepEqual(await page.locator('[data-health-type]').evaluateAll(list=>list.map(b=>Number(b.innerText.split('·').pop()))),[2,3,1,2]);
  assert.match(await page.innerText('#admin-health-rows'),/Exit Node/);
  await page.click('[data-health-type="expiry"]');
  assert.match(await page.innerText('#admin-health-rows'),/<svg/);
  assert.equal(await page.locator('#admin-health-rows svg').count(),0);
  await page.click('[data-health-type="shared"]');
  assert.match(await page.innerText('#admin-health-rows'),/backup-1/);
  assert.match(await page.innerText('#admin-health-rows'),/резерв|failover/);
  assert.doesNotMatch(await page.innerText('#admin-health-rows'),/another-exit/);
  await page.click('[data-health-type="unused"]');
  assert.match(await page.innerText('#admin-health-rows'),/пересечение|Overlaps/);
  assert.equal(await page.locator('#admin-health-rows tr').count(),3);
  await page.fill('#admin-health-filter','192.0.0.0/16');
  await page.click('[data-health-action]');
  assert.equal(await page.locator('#admin-choices :checked').count(),3);
  await page.click('#admin-cancel');
  await fits(page);
  assert.deepEqual(calls.map(c=>c.action),['list']);
  await clean(page);
 });
}
test('Headscale checks page large approvals and keep all off-screen choices until confirmed',async t=>{
 const app=await fixture(t,{width:360,saving:true});
 const {data,page,calls}=app;
 const approvals=Array.from({length:2048},(_,i)=>'10.10.'+Math.floor(i/256)+'.'+i%256+'/32');
 data.devices=[{...sample,approved:approvals,advertised:[]}];
 await connect(app);
 await page.click('#admin-health');
 await page.click('#admin-health-next');
 assert.equal(await page.locator('#admin-health-rows tbody tr').count(),24);
 await page.fill('#admin-health-filter',approvals.at(-1));
 await page.click('[data-health-action]');
 assert.equal(await page.inputValue('#admin-route-filter'),approvals.at(-1));
 await page.uncheck('#admin-choices input');
 await page.fill('#admin-route-filter','');
 assert.equal(await page.locator('#admin-choices input').count(),48);
 await page.click('#admin-route-next');
 await page.locator('#admin-choices input').first().uncheck();
 await page.click('#admin-route-back');
 await fits(page);
 await page.click('#admin-change [type=submit]');
 assert.equal(calls.length,1);
 await page.click('#admin-apply');await page.locator('#admin-status').filter({hasText:'Changes applied'}).waitFor();
 assert.deepEqual(calls[1].approved,approvals.filter((_,i)=>i!==2047&&i!==48));
});
test('A shared prefix keeps its advertisers paged and search reveals the matching device',async t=>{
 const app=await fixture(t,{saving:true});
 const {data,page}=app;
 data.devices=Array.from({length:18},(_,i)=>({...sample,id:String(i+1),name:'node-'+i,approved:[]}));
 await connect(app);
 await page.click('#admin-health');
 assert.equal(await page.locator('[data-health-action]').count(),6);
 await page.click('[data-health-group]');
 assert.match(await page.innerText('#admin-health-rows'),/node-6\b/);
 await page.fill('#admin-health-filter','node-17');
 await page.getByRole('button',{name:'node-17'}).click();
 assert.equal(await page.innerText('#admin-title'),'node-17');
 assert.equal(app.calls.length,1);
});
test('Headscale checks keep stale findings read-only and identify broad policy entries on demand',async t=>{
 const app=await policyPage(t,{policy:'{"acls":[{"src":["*"],"dst":["*:*"]}],"grants":[{"src":["*"],"dst":["*"],"ip":["*"]}]}'});
 const {page,calls}=app;
 assert.match(await page.innerText('#policy-warning'),/ACL №1, grants №1/);
 await page.click('#admin-health');
 assert.equal(calls.length,2);
 await page.click('#admin-health-policy');
 await page.locator('#policy-check').waitFor();
 await page.click('#admin-health');
 app.policyGuard=async(body,r,send)=>{if(body.action==='list'){await send({error:'fixture offline'},502);return true}};
 await page.click('#admin-refresh');
 await page.locator('#admin-status').filter({hasText:'Showing previous data'}).waitFor();
 assert.equal(await page.locator('[data-health-action]').count(),0);
 assert.ok(await page.isDisabled('#admin-health-policy'));
 assert.deepEqual(calls.map(c=>c.action),['list','getPolicy','getPolicy','list']);
});
for(const [lang,width] of [['ru',320],['en',1280]]){
 test('Headscale policy builder keeps comments, reviews and explicitly applies on '+width,async t=>{
  const {page,calls,policy}=await policyPage(t,{},{lang,width});
  assert.ok(await page.isVisible('#policy-warning'));await fits(page);
  await page.click('#policy-add');
  await fits(page);
  await page.selectOption('[data-policy-picker=src]','group:a');
  await page.fill('#policy-dst','100.64.1.1');
  await page.fill('#policy-ports','65536');
  await page.click('#policy-form [type=submit]');
  assert.ok(await page.isVisible('#admin-editor-error'));
  await page.fill('#policy-ports','80,443,8000-8009');
  await page.click('#policy-form [type=submit]');await fits(page);
  const text=await page.inputValue('#policy-source');
  assert.match(text,/\/\/ keep this note/);
  assert.match(text,/"ssh":\[\],/);
  assert.match(text,/"proto":"tcp"/);
  assert.match(text,/100\.64\.1\.1:80,443,8000-8009/);
  assert.deepEqual(calls.map(c=>c.action),['list','getPolicy']);
  await page.click('#policy-check');
  await page.locator('#policy-ack').waitFor();await fits(page);
  assert.ok(await page.isDisabled('#policy-apply'));
  assert.match(await page.innerText('#admin-editor'),/hs\.example\.org/);
  await page.click('#admin-cancel');
  assert.equal(calls.at(-1).action,'checkPolicy');
  await page.click('#policy-check');await page.check('#policy-ack');
  await page.click('#policy-apply');
  await page.waitForFunction(()=>document.querySelector('#policy-revert')?.disabled===true);
  assert.equal(policy.policy,text);
  assert.deepEqual(calls.slice(-3).map(c=>c.action),['checkPolicy','applyPolicy','getPolicy']);
  await clean(page);
  assert.ok(!await page.evaluate(()=>JSON.stringify(localStorage).includes('keep this note')));
  await page.click('#admin-disconnect');
  assert.equal(await page.locator('#policy-source').count(),0);
 });
}
test('Groups, hosts, tags, grants and both automatic approvals share one draft and need independent approval',async t=>{
 const {page,calls}=await policyPage(t,{policy:'{}'},{width:390});
 for(const [kind,key,values] of [
  ['groups','staff','user-7@'],['hosts','pc','100.64.1.1/32'],['tagOwners','office','group:staff'],
  ['routes','192.168.10.0/24','tag:office'],['exitNode',null,'tag:office'],['grants',null,null]
 ]){
  await page.selectOption('#policy-kind',kind);await page.click('#policy-add');await fits(page);
  if(key)await page.fill('#policy-key',key);
  if(values)await page.fill('#policy-values',values);
  else{
   await page.fill('#policy-src','group:staff');
   await page.fill('#policy-dst','pc');
   await page.selectOption('#policy-proto','udp');
   await page.fill('#policy-ports','53');
  }
  await page.click('#policy-form [type=submit]');
  await page.locator('#policy-form').waitFor({state:'hidden'});await fits(page);
 }
 const policy=JSON.parse(await page.inputValue('#policy-source'));
 assert.deepEqual(policy,{
  groups:{'group:staff':['user-7@']},hosts:{pc:'100.64.1.1/32'},tagOwners:{'tag:office':['group:staff']},
  autoApprovers:{routes:{'192.168.10.0/24':['tag:office']},exitNode:['tag:office']},
  grants:[{src:['group:staff'],dst:['pc'],ip:['udp:53']}]
 });
 await page.click('[data-policy-edit]');await page.fill('#policy-ports','54');await page.click('#policy-form [type=submit]');
 assert.match(await page.inputValue('#policy-source'),/udp:54/);
 await page.click('[data-policy-remove]');await page.click('#policy-form [type=submit]');
 assert.deepEqual(JSON.parse(await page.inputValue('#policy-source')).grants,[]);
 assert.equal(calls.length,2);
});
test('File mode validates and downloads only. Empty initial database also blocks application',async t=>{
 for(const settings of [{mode:'file',canRestore:false},{policy:''}]){
  const {page,calls}=await policyPage(t,settings);
  await page.click('#policy-code summary');await page.fill('#policy-source','{"ssh":[]}');
  await page.click('#policy-check');await page.waitForFunction(()=>document.querySelector('#policy-feedback').textContent.includes('validated'));
  assert.equal(await page.locator('#policy-apply').count(),0);
  const download=page.waitForEvent('download');await page.click('#policy-download');
  assert.equal((await download).suggestedFilename(),'headscale-draft.hujson');
  assert.deepEqual(calls.map(c=>c.action),['list','getPolicy','checkPolicy']);
 }
});
test('File mode explains database migration and keeps route comments and advanced fields in a download-only draft',async t=>{
 const original='{\n /* permissions */ "grants":[{"src":["*"],"dst":["*"],"ip":["*"]}],\n'+
  ' "autoApprovers":{"routes":{"10.0.0.0/8":["tag:lab"] /* owner */}},\n "other":{"x":1e9}\n}';
 const {page,calls}=await policyPage(t,{mode:'file',canRestore:false,policy:original},{lang:'ru'});
 assert.match(await page.innerText('.admin-policy'),/в базу данных/);
 assert.match(await page.innerText('#policy-warning'),/широкое разрешение/);
 await page.selectOption('#policy-kind','routes');await page.click('#policy-add');
 await page.fill('#policy-key','192.168.10.0/24');await page.fill('#policy-values','group:office');
 await page.click('#policy-form [type=submit]');
 const text=await page.inputValue('#policy-source');
 for(const part of ['/* permissions */','/* owner */','"other":{"x":1e9}','"10.0.0.0/8":["tag:lab"]','"192.168.10.0/24": ["group:office"]'])assert.ok(text.includes(part),part);
 await page.click('#policy-check');
 await page.waitForFunction(()=>document.querySelector('#policy-feedback').textContent.includes('Скачайте файл'));
 assert.equal(await page.locator('#policy-restore,#policy-apply').count(),0);
 assert.equal(calls.at(-1).policy,text);
});
test('Backup is only a draft. No action is replayed when saving has an unknown outcome',async t=>{
 const app=await policyPage(t);
 const {page,calls}=app;
 app.policyGuard=async(body,r)=>{if(body.action==='applyPolicy'){await r.abort();return true}};
 await page.click('#policy-restore');
 await page.waitForFunction(()=>document.querySelector('#policy-source').value==='{"acls":[]}');
 assert.equal(calls.at(-1).action,'getPolicyBackup');
 await page.click('#policy-check');await page.check('#policy-ack');
 await page.click('#policy-apply');await page.locator('#admin-status.error').waitFor();
 assert.ok(await page.isDisabled('#policy-check'));
 assert.equal(calls.filter(c=>c.action==='applyPolicy').length,1);
 assert.ok(await page.locator('#policy-source').evaluate(el=>el.readOnly));
});
test('Untrusted diagnostics, HuJSON comments, duplicate keys and advanced entries cannot change the draft silently',async t=>{
 const app=await policyPage(t,{policy:'{"groups":{"group:a":[/* <img src=x> */"user-7@"]}}'});
 const {page}=app;
 await page.selectOption('#policy-kind','groups');await page.click('[data-policy-edit]');
 await page.fill('#policy-values','other@');await page.click('#policy-form [type=submit]');
 await page.locator('#admin-editor-error').waitFor();await page.click('#admin-cancel');
 assert.match(await page.inputValue('#policy-source'),/img src=x/);
 await page.click('#policy-code summary');await page.fill('#policy-source','{"groups":{},"groups":{}}');
 app.policyGuard=async(body,r,send)=>{
  if(body.action==='checkPolicy'){
   await send({valid:false,issues:[{line:1,column:2,message:'<img src=x>'}]});return true;
  }
 };
 await page.click('#policy-check');await page.locator('#policy-feedback.error').waitFor();
 assert.match(await page.innerText('#policy-feedback'),/Line 1.*<img src=x>/);
 assert.ok(await page.isDisabled('#policy-add'));
 assert.equal(await page.locator('#admin-shell img,#policy-apply').count(),0);
});

test('private LAN HTTP connects with a single pasted token, with no SSH or confirmation step',async t=>{
 const app=await fixture(t,{origin:'http://192.168.9.1:8092',width:320,lang:'ru'});
 const {page}=app;
 assert.equal(await page.locator('#admin-ssh').count(),0);
 assert.ok(await page.isVisible('#admin-http-note'));
 assert.ok(!await page.isVisible('#admin-trusted'));
 assert.equal(await page.inputValue('#admin-server'),'https://hs.example.org');
 assert.ok(await page.isEnabled('#admin-token'));
 await fits(page);
 await page.fill('#admin-token',secret);
 await page.press('#admin-token','Enter');
 await page.locator('#admin-refresh').waitFor();
 assert.deepEqual(app.calls.map(c=>c.action),['list']);
 assert.equal(app.calls[0].server,'https://hs.example.org');
 await clean(page);await fits(page);
});
test('public HTTP never collects credentials',async t=>{
 const {page,calls}=await fixture(t,{origin:'http://192.0.2.1:8092',lang:'ru'});
 assert.equal(await page.locator('#admin-token').count(),0);
 assert.match(await page.innerText('#admin-shell'),/HTTPS/);
 assert.deepEqual(calls,[]);
});
test('tailnet and private IPv6 addresses offer the same direct form',async t=>{
 for(const origin of ['http://100.64.0.8:8092','http://[fd01::1]:8092','http://10.23.7.1:8092','http://172.31.1.1:8092']){
  const {page}=await fixture(t,{origin});
  assert.ok(await page.isEnabled('#admin-token'),origin);
 }
});
test('trust is tied to a validated origin, separate cloud credentials, refresh does not persist keys',async t=>{
 const app=await fixture(t,{origin:'https://router.example.org',server:'https://bad.example.org/path?key=omit',width:320});
 const {page}=app;
 assert.equal(await page.inputValue('#admin-server'),'');
 assert.ok(await page.isDisabled('#admin-token'));
 for(const address of ['https://user@fake.invalid','http://site.example.org','https://site.example.org:8092',
  'https://127.0.0.1','https://100.64.1.2','https://192.168.10.1','https://[::1]','https://api.tailscale.com','https://site.example.org/api']){
  await page.fill('#admin-server',address);
  assert.ok(await page.isDisabled('#admin-trusted'),address);
 }
 for(const address of ['https://hs.example.org:8443','https://hs.example.org:443/','https://1.1.1.1']){
  await page.fill('#admin-server',address);
  assert.ok(await page.isEnabled('#admin-trusted'),address);
 }
 await page.fill('#admin-server','https://s1.example.org');
 await page.check('#admin-trusted');
 await page.fill('#admin-token',secret);
 await page.fill('#admin-server','https://s2.example.org');
 assert.ok(await page.isDisabled('#admin-token'));await clean(page);
 await page.check('#admin-trusted');await page.fill('#admin-token',secret);
 await page.selectOption('#admin-provider','tailscale');
 assert.equal(await page.inputValue('#admin-token'),'');
 assert.ok(await page.locator('#admin-server').evaluate(e=>e.readOnly));
 app.data.devices[0].routesUnavailable=true;
 await connect(app,true);await clean(page);await fits(page);
 assert.equal(app.calls[0].server,'https://api.tailscale.com');
 assert.equal(await page.locator('#admin-register').count(),0);
 assert.equal(await page.locator('#admin-results input').count(),0);
 await inspect(page);await fits(page);
 await page.click('#admin-getRoutes');await page.locator('#admin-choices').waitFor();
 assert.equal(app.calls[1].action,'getRoutes');
 await page.keyboard.press('Escape');
 await page.click('#admin-disconnect');
 await page.locator('#admin-token').waitFor();
 await clean(page);
});
test('routes require confirmation, keep previous stale approvals, pair Exit Node, reload after apply',async t=>{
 const app=await fixture(t,{width:370,lang:'ru'});
 const {page}=app;
 await fits(page);await connect(app);await fits(page);
 await inspect(page);await page.click('#admin-routes');
 await page.locator('#admin-choices input').first().check();
 await page.locator('#admin-change [type=submit]').click();
 await fits(page);await page.click('#admin-cancel');
 assert.equal(app.calls.length,1);
 await inspect(page);await page.click('#admin-routes');
 await page.locator('#admin-choices input').first().check();
 await page.locator('#admin-change [type=submit]').click();
 await page.click('#admin-apply');await page.locator('#admin-status').filter({hasText:'Изменения применены'}).waitFor();
 assert.deepEqual(app.calls.map(c=>c.action),['list','routes','list']);
 assert.deepEqual(app.calls[1].approved,['0.0.0.0/0','::/0','198.51.100.0/24']);
 assert.deepEqual(app.calls[1].previous,['198.51.100.0/24']);
 assert.equal(app.calls[1].revision,sample.revision);
 await page.click('#admin-users');await fits(page);
 await page.fill('#admin-filter','missing');assert.equal(await page.locator('#admin-results tbody tr').count(),0);
 await page.fill('#admin-filter','owner@example.org');assert.equal(await page.locator('#admin-results tbody tr').count(),1);
});
test('registration, user creation, rename, authorization and delete send only confirmed changes',async t=>{
 const app=await fixture(t);
 const {page}=app;
 await connect(app);
 async function submit(){
  await page.locator('#admin-change [type=submit]').click();
  await apply();
 }
 async function apply(){
  const editor=await page.locator('#admin-editor').elementHandle();
  await page.click('#admin-apply');await editor.waitForElementState('hidden');
  await page.locator('#admin-shell:not([aria-busy]) #admin-status').waitFor();
  return app.calls.at(-2);
 }
 await page.click('#admin-register');
 await page.selectOption('#admin-owner','7');
 const code='hskey-authreq-somefixtureid';
 await page.fill('#admin-auth-id',code);
 await submit();
 assert.equal(app.calls.at(-2).userId,'7');assert.equal(app.calls.at(-2).authId,code);
 assert.ok(!(await page.content()).includes(code));
 await page.click('#admin-new-user');await page.fill('#admin-name','testing');await submit();
 assert.equal(app.calls.at(-2).action,'createUser');await page.click('#admin-devices');
 await inspect(page);await page.click('#admin-rename');await page.fill('#admin-name','new-name');await submit();
 assert.equal(app.calls.at(-2).previousName,'test-router');
 assert.equal(await page.innerText('[data-admin-device]'),'new-name');
 await inspect(page);await page.click('#admin-authorize');assert.equal((await apply()).authorized,false);
 await inspect(page);await page.click('#admin-delete');await page.click('#admin-cancel');
 assert.equal(app.calls.at(-2).action,'authorize');
 await inspect(page);await page.click('#admin-delete');assert.equal((await apply()).action,'delete');
 await clean(page);
});
test('errors and late replies never restore secrets or replay changes after navigation',async t=>{
 const app=await fixture(t);
 const {page}=app;
 await connect(app);
 app.guard=async(body,r,send)=>{
  if(body.action!=='delete')return false;
  await send({error:'Conflict'},400);return true;
 };
 await inspect(page);await page.click('#admin-delete');await page.click('#admin-apply');
 await page.locator('#admin-status.error').waitFor();
 assert.equal(await page.locator('[data-admin-device]').count(),0);
 assert.equal(app.calls.length,2);
 let release;
 const held=new Promise(resolve=>{release=resolve});
 app.guard=async()=>{await held;return false};
 const pending=page.waitForRequest('**/api/admin');
 await page.click('#admin-refresh');await pending;
 await page.evaluate(()=>{location.hash='overview'});
 await page.locator('#main.page-overview').waitFor();release();
 await page.evaluate(()=>{location.hash='admin'});
 await page.locator('#admin-token').waitFor();
 assert.equal(await page.locator('#admin-refresh').count(),0);
 await clean(page);
});
test('expiry and pagehide discard a connected session',async t=>{
 const app=await fixture(t);
 const {page}=app;
 await connect(app);
 await page.evaluate(()=>{const old=Date.now();Date.now=()=>old+11*60*1000;document.dispatchEvent(new Event('visibilitychange'))});
 await page.locator('#admin-token').waitFor();
 await clean(page);
 await connect(app);
 await page.evaluate(()=>window.dispatchEvent(new Event('pagehide')));
 await clean(page);
 assert.equal(await page.locator('#admin-refresh').count(),0);
});
test('rejects credentials for a different service locally, handles expired token and read-only access',async t=>{
 const app=await fixture(t);
 const {page}=app;
 if(await page.isVisible('#admin-trusted'))await page.check('#admin-trusted');
 for(const key of ['tskey-api-wrong-provider','hskey-auth-fixture','hskey-authreq-do-not-send']){
  await page.fill('#admin-token',key);
  await page.click('#admin-connect');
  assert.equal(await page.inputValue('#admin-token'),'');
  assert.match(await page.innerText('#admin-sign-error'),/key type/);
 }
 assert.equal(app.calls.length,0);
 await page.selectOption('#admin-provider','tailscale');
 app.guard=async(body,r,send)=>{await send({error:'Токен недействителен или срок его действия истёк.'},400);return true};
 await page.fill('#admin-token',secret);await page.click('#admin-connect');
 await page.locator('#admin-sign-error').filter({hasText:'expired'}).waitFor();
 assert.equal(await page.inputValue('#admin-provider'),'tailscale');
 assert.equal(await page.inputValue('#admin-token'),'');
 app.guard=null;
 app.data.warning='Список пользователей недоступен. У токена недостаточно прав для этой операции.';
 app.data.users=[];
 await connect(app,true);
 assert.match(await page.innerText('#admin-shell .warn'),/User list unavailable.*permission/);
 await page.click('#theme');await page.click('#logout');
 await page.locator('#login-screen').waitFor();
 await clean(page);
});
test('search finds administration and modal never drops hidden selections in a long route list',async t=>{
 const app=await fixture(t,{width:320});
 const {page}=app;
 await page.evaluate(()=>{location.hash='overview'});
 await page.locator('#main.page-overview').waitFor();
 await page.click('#settings-search-open');
 await page.fill('#settings-search-input','headscale api');
 await page.getByRole('option',{name:/Network administration/}).first().click();
 await page.locator('#admin-shell').waitFor();
 const cidrs=Array.from({length:256},(_,index)=>'192.0.2.'+index+'/32');
 app.data.devices[0].advertised=cidrs;app.data.devices[0].approved=cidrs.slice(1);
 await connect(app);await inspect(page);await page.click('#admin-routes');
 await page.fill('#admin-route-filter','192.0.2.0/');
 assert.equal(await page.locator('#admin-choices label:visible').count(),1);
 await page.locator('#admin-choices input').first().check();
 await page.locator('#admin-change [type=submit]').click();
 await page.click('#admin-apply');await page.locator('#admin-status').filter({hasText:'Changes applied'}).waitFor();
 assert.equal(app.calls[1].approved.length,256);
});
test('configured HTTPS target is ready immediately, changing it resets the token and trust',async t=>{
 const app=await fixture(t,{origin:'https://router.example.org',server:'https://hs.example.org/'});
 const {page}=app;
 assert.ok(await page.isHidden('#admin-trust'));
 assert.ok(await page.isEnabled('#admin-token'));
 await page.fill('#admin-token',secret);
 await page.fill('#admin-server','https://other.example.org');
 assert.ok(await page.isVisible('#admin-trust'));
 assert.ok(await page.isDisabled('#admin-token'));
 await clean(page);
 await page.fill('#admin-server','https://hs.example.org:443/');
 assert.ok(await page.isEnabled('#admin-token'));
 assert.ok(await page.isHidden('#admin-trust'));
 assert.deepEqual(app.calls,[]);
});
test('local user details link to devices, protect their owner and review all edited fields on mobile',async t=>{
 const app=await fixture(t,{width:320,lang:'ru'});
 const {page,data}=app;
 Object.assign(data.users[0],{provider:'local',deviceCount:1,displayName:'<b>Owner</b>'});
 data.users.push({id:'8',name:'other',deviceCount:0,provider:'oidc'});
 data.devices[0].userId='7';
 await connect(app);
 await page.click('#admin-users');await fits(page);
 const first=page.locator('[data-admin-user]').first();
 await first.click();await fits(page);
 assert.ok(await page.isDisabled('#admin-user-delete'));
 assert.equal(await page.locator('#admin-editor b').count(),0);
 await page.click('[data-owner-node]');
 assert.equal(await page.innerText('#admin-title'),sample.name);
 await page.keyboard.press('Escape');
 await first.click();await page.click('#admin-user-edit');
 await fits(page);
 await page.fill('#admin-user-name','owner-2');
 await page.fill('#admin-user-displayName','');
 await page.fill('#admin-user-email','new@example.org');
 await page.click('#admin-edit-user [type=submit]');
 assert.match(await page.innerText('#admin-editor'),/owner-2/);
 assert.equal(app.calls.length,1);
 await page.click('#admin-apply');await page.locator('#admin-shell:not([aria-busy]) #admin-status').waitFor();
 assert.deepEqual(app.calls.map(c=>c.action),['list','updateUser','list']);
 const edit=app.calls[1];
 assert.equal(edit.userId,'7');
 assert.equal(edit.name,'owner-2');assert.equal(edit.previousName,'user-7');
 assert.equal(edit.displayName,'');assert.equal(edit.previousDisplayName,'<b>Owner</b>');
 assert.equal(edit.email,'new@example.org');assert.equal(edit.previousEmail,'owner@example.org');
 await page.locator('[data-admin-user]').last().click();
 assert.equal(await page.locator('#admin-user-delete,#admin-user-edit').count(),0);
 await clean(page);
});
test('delete requires a fresh dependency check, no linked keys and the exact local username',async t=>{
 const app=await fixture(t,{width:360});
 const {page,data}=app;
 Object.assign(data.users[0],{provider:'local',deviceCount:0});
 data.users.push({id:'8',name:'other',provider:'local',deviceCount:1});
 const preview={expect:'',deviceCount:0,authKeyCount:1,apiKeyCount:0};
 app.guard=async(body,r,send)=>{
  if(body.action!=='reviewUserDelete')return false;
  assert.equal(body.userId,'7');assert.equal(body.previousName,'user-7');
  await send(preview);return true;
 };
 await connect(app);await page.click('#admin-users');
 const first=page.locator('[data-admin-user]').first();
 await first.click();await page.click('#admin-user-delete');await page.locator('#admin-cancel').waitFor();
 assert.equal(await page.locator('#admin-apply').count(),0);
 await page.click('#admin-cancel');
 preview.authKeyCount=0;
 await first.click();await page.click('#admin-user-delete');
 await page.locator('#admin-user-edit:enabled').waitFor();
 assert.equal(await page.locator('#admin-apply').count(),0);
 preview.expect='0123456789abcdef';
 await page.click('#admin-user-delete');
 await page.fill('#admin-confirm-user','other');await fits(page);
 assert.ok(await page.isDisabled('#admin-apply'));
 await page.fill('#admin-confirm-user','user-7');
 await page.click('#admin-apply');await page.locator('#admin-shell:not([aria-busy]) #admin-status').waitFor();
 assert.deepEqual(app.calls.map(c=>c.action),['list','reviewUserDelete','reviewUserDelete','reviewUserDelete','deleteUser','list']);
 assert.equal(app.calls[4].expect,preview.expect);
 assert.equal(app.calls[4].userId,'7');
});
test('last user protected, cloud accounts read-only, tags restricted and expiry confirmed separately',async t=>{
 const app=await fixture(t,{width:360});const {page,data}=app;
 Object.assign(data.users[0],{provider:'local',deviceCount:0});
 await connect(app);await page.click('#admin-users');
 await page.click('[data-admin-user]');
 assert.ok(await page.isDisabled('#admin-user-delete'));
 await page.keyboard.press('Escape');await page.click('#admin-devices');await inspect(page);
 assert.equal(await page.locator('#admin-tags').count(),0);
 await page.click('#admin-expire');await page.click('#admin-cancel');
 assert.equal(app.calls.length,1);
 await page.click('#admin-disconnect');
 Object.assign(data.users[0],{provider:'tailscale',role:'owner'});
 data.devices[0].tags=['tag:office'];
 await connect(app,true);await page.click('#admin-users');await page.click('[data-admin-user]');
 assert.match(await page.innerText('#admin-editor'),/owner/);
 assert.equal(await page.locator('#admin-user-delete,#admin-user-edit').count(),0);
 await page.keyboard.press('Escape');await page.click('#admin-devices');await inspect(page);await page.click('#admin-tags');
 for(const tags of ['  ','tag:x,tag:x','broken','tag:office']){
  await page.fill('#admin-tags-input',tags);await page.click('#admin-tags-form [type=submit]');
  assert.ok(await page.innerText('#admin-editor-error'));
 }
 await page.fill('#admin-tags-input','tag:new, tag:router');await page.click('#admin-tags-form [type=submit]');await fits(page);
 await page.click('#admin-apply');await page.locator('#admin-shell:not([aria-busy]) #admin-status').waitFor();
 assert.deepEqual(app.calls[2].tags,['tag:new','tag:router']);
 assert.deepEqual(app.calls[2].previousTags,['tag:office']);
 await inspect(page);await page.click('#admin-expire');
 assert.match(await page.innerText('#admin-editor'),/sign in again/);
 await page.click('#admin-apply');await page.locator('#admin-shell:not([aria-busy]) #admin-status').waitFor();
 assert.deepEqual(app.calls.map(c=>c.action),['list','list','tags','list','expire','list']);
 assert.equal(app.calls[4].previousName,sample.name);assert.equal(app.calls[4].id,sample.id);
 await clean(page);
});

async function checkSaved(page,expected){
 await clean(page);
 assert.equal(await page.evaluate(key=>JSON.stringify(localStorage).includes(key),wrapped),expected);
}
async function revisit(page){
 await page.evaluate(()=>{location.hash='overview'});
 await page.locator('#main.page-overview').waitFor();
 await page.evaluate(()=>{location.hash='admin'});
 await page.locator('#admin-shell').waitFor();
}
test('remember once, then use only the saved credential across actions, navigation and reload',async t=>{
 const app=await fixture(t,{saving:true,origin:'http://192.168.9.1:8092',width:320,lang:'ru'});
 const {page,calls}=app;
 assert.ok(await page.isChecked('#admin-remember'));
 await connect(app);
 assert.equal(calls.length,1);
 assert.equal(calls[0].remember,true);
 assert.equal(calls[0].token,secret);
 assert.equal(calls[0].action,'list');
 await checkSaved(page,true);await fits(page);
 await page.click('#admin-refresh');
 await page.locator('#admin-shell:not([aria-busy]) #admin-refresh:enabled').waitFor();
 await revisit(page);
 await page.locator('#admin-forget').waitFor();
 await page.reload();
 await page.locator('#admin-forget').waitFor();
 await inspect(page);await page.click('#admin-rename');
 await page.fill('#admin-name','renamed-router');
 await page.click('#admin-change [type=submit]');await page.click('#admin-apply');
 await page.locator('[data-admin-device]').filter({hasText:'renamed-router'}).waitFor();
 assert.deepEqual(calls.map(c=>c.action),['list','list','list','list','rename','list']);
 for(const c of calls.slice(1)){
  assert.equal(c.savedToken,wrapped);
  assert.equal(c.server,app.server);
  assert.equal(c.provider,'headscale');
 }
 await checkSaved(page,true);
 await page.click('#admin-forget');
 await page.locator('#admin-token').waitFor();
 await checkSaved(page,false);
 await page.reload();await page.locator('#admin-token').waitFor();
 assert.equal(calls.length,6);
 assert.equal(await page.inputValue('#admin-token'),'');
});
test('disconnect pauses automatic sign-in, resume uses the saved token and forget also works on the form',async t=>{
 const app=await fixture(t,{saving:true,server:'https://controlplane.tailscale.com',width:360});
 const {page,calls}=app;
 await connect(app,true);await page.click('#admin-disconnect');
 await page.locator('#admin-resume').waitFor();
 await checkSaved(page,true);await fits(page);
 await revisit(page);await page.locator('#admin-resume').waitFor();
 assert.equal(calls.length,1);
 assert.equal(await page.inputValue('#admin-token'),'');
 await page.click('#admin-resume');
 await page.locator('#admin-refresh').waitFor();
 assert.equal(calls.length,2);
 assert.equal(calls[1].savedToken,wrapped);
 assert.equal(calls[1].provider,'tailscale');
 assert.equal(calls[1].server,'https://api.tailscale.com');
 await page.click('#admin-disconnect');await page.click('#admin-forget');
 await checkSaved(page,false);
 assert.ok(await page.isHidden('#admin-resume'));
 await revisit(page);await page.locator('#admin-token').waitFor();
 assert.equal(calls.length,2);
});
test('opting out sends no remember field and leaves no credential for the next visit',async t=>{
 const app=await fixture(t,{saving:true});
 const {page,calls}=app;
 await page.uncheck('#admin-remember');
 await connect(app);await checkSaved(page,false);
 assert.ok(!Object.hasOwn(calls[0],'remember'));
 assert.ok(await page.isHidden('#admin-forget'));
 await revisit(page);await page.locator('#admin-token').waitFor();
 assert.equal(calls.length,1);
});
test('a different control server never receives a previously saved credential',async t=>{
 const app=await fixture(t,{saving:true});
 const {page,calls}=app;
 await connect(app);await checkSaved(page,true);
 app.server='https://other.example.org';
 await page.reload();await page.locator('#admin-token').waitFor();
 assert.equal(await page.inputValue('#admin-server'),app.server);
 assert.equal(await page.inputValue('#admin-token'),'');
 assert.equal(calls.length,1);
 assert.ok(await page.isHidden('#admin-resume'));
 await page.click('#admin-forget');
 await checkSaved(page,false);
 assert.equal(calls.length,1);
 await clean(page);
});
test('invalid saved credentials and expired tokens stop automatic sign-in without a retry loop',async t=>{
 for(const error of ['Сохранённый токен недоступен. Введите API-токен заново.','Токен недействителен или срок его действия истёк.']){
  const app=await fixture(t,{saving:true});
  const {page,calls}=app;
  await connect(app);
  app.guard=async(body,r,send)=>{await send({error},400);return true};
  await page.reload();
  await page.locator('#admin-sign-error').filter({hasText:/unavailable|expired/i}).waitFor();
  assert.equal(calls.length,2);
  assert.equal(calls[1].savedToken,wrapped);
  assert.equal(await page.inputValue('#admin-token'),'');
  await clean(page);
  await revisit(page);await page.locator('#admin-token').waitFor();
  await page.reload();await page.locator('#admin-token').waitFor();
  assert.equal(calls.length,2);
 }
});
test('failed saving on router or in browser leaves access usable without storing a plain token',async t=>{
 for(const saving of ['failed',true]){
  const app=await fixture(t,{saving});
  const {page,calls}=app;
  if(saving===true)await page.evaluate(()=>{
   const set=Storage.prototype.setItem;
   Storage.prototype.setItem=function(name,value){
    if(this===localStorage)throw new DOMException('Storage full','QuotaExceededError');
    return set.call(this,name,value);
   };
  });
  await connect(app);
  assert.equal(calls[0].remember,true);
  assert.match(await page.innerText('#toasts'),/could not be saved/i);
  await checkSaved(page,false);
  await page.click('#admin-refresh');
  await page.locator('#admin-shell:not([aria-busy]) #admin-refresh:enabled').waitFor();
  assert.equal(calls.length,2);
  assert.ok(!Object.hasOwn(calls[1],'remember'));
  await checkSaved(page,false);
  await page.reload();await page.locator('#admin-token').waitFor();
  assert.equal(calls.length,2);
 }
});

for(const [lang,width] of [['ru',320],['en',1200]]){
 test('Rooms replace allow-all with host-only grants and require a second review '+lang,async t=>{
  const original='{"acls":[{"action":"accept","src":["*"],"dst":["*:*"]}],"groups":{"group:staff":["user-7@"]}}';
  const {page,calls,data,policy}=await policyPage(t,{policy:original},{lang,width});
  data.devices.push({...sample,id:'43',name:'second',ips:['100.64.1.2']},{...sample,id:'44',name:'third',ips:['100.64.1.3']});
  await fits(page);
  await page.click('#policy-rooms');
  await page.waitForSelector('#rooms-build');
  await fits(page);
  await page.fill('#rooms-name','A <img>');
  await page.check('[data-room-member="0"]');
  await page.check('[data-room-to="1"]');
  await page.click('#rooms-new');
  await page.check('[data-room-member="2"]');
  page.once('dialog',d=>d.accept());
  await page.click('#rooms-remove');
  await page.selectOption('#rooms-group','1');
  await page.fill('#rooms-name','B');
  await page.fill('#rooms-filter','second');
  await page.check('[data-room-member="1"]');
  await page.click('#rooms-build');
  const draft=await page.inputValue('#policy-source');
  assert.match(draft,/^\/\/ TailscaleKeen rooms v1 /);
  const a=['100.64.1.1/32','fd7a:115c:a1e0::abcd/128'],b=['100.64.1.2/32'];
  assert.deepEqual(JSON.parse(draft.slice(draft.indexOf('\n'))),{
   groups:{'group:staff':['user-7@']},grants:[{src:a,dst:[...a,...b],ip:['*']},{src:b,dst:b,ip:['*']}]
  });
  assert.equal(policy.policy,original);
  await page.click('#policy-check');
  await page.check('#policy-ack');
  assert.equal(await page.isDisabled('#policy-apply'),true);
  assert.match(await page.locator('#admin-editor .room-hosts').last().textContent(),/100\.64\.1\.3/);
  await fits(page);
  assert.equal(await page.locator('.room-summary img').count(),0);
  await page.check('#policy-room-ack');
  assert.equal(await page.isDisabled('#policy-apply'),false);
  assert.ok(!calls.some(c=>c.action==='applyPolicy'));
  await page.click('#policy-apply');
  await page.waitForSelector('#policy-apply',{state:'detached'});
  assert.equal(policy.policy,draft);
  data.devices[1].ips=['100.64.1.4'];
  await page.click('#policy-rooms');
  await page.waitForSelector('#rooms-changed');
  assert.equal(await page.isChecked('[data-room-member="0"]'),true);
  await page.selectOption('#rooms-group','1');
  assert.equal(await page.isChecked('[data-room-member="1"]'),false);
  await page.click('#rooms-build');
  assert.ok(await page.textContent('#admin-editor-error'));
  await page.click('#admin-cancel');
  assert.equal(await page.inputValue('#policy-source'),draft);
 });
}
test('Rooms refuse to replace application permissions or unsupported fields',async t=>{
 const policy='{"grants":[{"src":["*"],"dst":["*"],"ip":["*"],"app":{}}]}';
 const {page,calls}=await policyPage(t,{policy});
 await page.click('#policy-rooms');
 assert.match(await page.textContent('#policy-feedback'),/HuJSON/);
 assert.equal(await page.inputValue('#policy-source'),policy);
 assert.equal(calls.filter(c=>c.action==='list').length,1);
});

test('Bulk cleanup only submits a reviewed subset for one Headscale device',async t=>{
 const app=await fixture(t,{width:360,saving:true});
 const {page,calls,data}=app;
 const spare=Array.from({length:462},(_,i)=>'10.'+Math.floor(i/256)+'.'+i%256+'.0/24');
 const keep=['0.0.0.0/0','::/0','192.0.2.0/24','192.0.0.0/16'];
 data.devices=[{...sample,approved:keep.concat(spare),overlapApprovals:[3]},{...sample,id:'87',name:'router2'}];
 await connect(app);
 await page.click('#admin-health');
 await page.click('[data-health-type="unused"]');
 await page.click('#admin-prune-all');
 await fits(page);
 await page.click('#admin-prune-review');
 assert.match(await page.innerText('.prune-list'),/10\.1\.205\.0/);
 await page.click('#admin-cancel');
 assert.equal(calls.length,1);
 await page.click('#admin-prune-review');await page.click('#admin-apply');
 await page.locator('#admin-status').filter({hasText:'Changes applied'}).waitFor();
 assert.equal(calls[1].action,'revokeUnused');
 assert.deepEqual(calls[1].approved,keep);
 assert.deepEqual(calls[1].previous,keep.concat(spare));
});

test('Owner reviews exact addresses, explicitly arms and can cancel the one-shot cleanup',async t=>{
 const app=await fixture(t,{width:320,lang:'ru',role:'owner'}),{page,data,calls}=app;
 data.devices[0].approved=['8.8.8.8/32'];
 const task={kind:'cleanup',name:'router <img>',removed:['8.8.8.8/32'],id:'42',expect:'batch-1'};
 app.guard=async(body,r,send)=>{
  if(body.action==='list')return false;
  await send(body.action==='carePreview'?task:body.action==='careEnable'?{...task,phase:'waiting',expect:'job-2',last:new Date(),end:new Date()}:{kind:''});
  return true;
 };
 await connect(app);
 assert.deepEqual(calls.map(c=>c.action),['list']);
 await page.click('#admin-care');await page.click('#care-preview');
 assert.equal(await page.isDisabled('#care-arm'),true);
 assert.equal(await page.locator('#admin-editor img').count(),0);
 await fits(page);await page.check('#care-confirm');await page.click('#care-arm');await page.waitForSelector('#care-stop');
 assert.equal(calls.at(-1).expect,'batch-1');
 await fits(page);page.once('dialog',d=>d.accept());await page.click('#care-stop');
 await page.waitForSelector('#admin-editor[open]',{state:'detached'});
 assert.equal(calls.find(c=>c.action==='careStop').expect,'job-2');
});
test('Invitation is explicit, revoke refers to its proof, secret is absent from storage and DOM after closing',async t=>{
 const app=await fixture(t,{width:360,role:'owner'}),{page,data,calls}=app;
 data.users[0].provider='local';const key='hskey-auth-placeholder-test';
 app.guard=async(body,r,send)=>{
  if(body.action!=='invite')return false;
  await send({key,id:'62',expect:'permit',expiry:new Date()});return true;
 };
 await connect(app);await page.click('#admin-users');await page.click('[data-admin-user]');await page.click('#admin-invite');
 await page.selectOption('#invite-lifetime','5');await page.click('#invite-create');
 assert.equal(await page.inputValue('#invite-key'),key);
 assert.equal(calls.at(-1).minutes,5);await fits(page);
 assert.equal(await page.evaluate(k=>JSON.stringify([localStorage,sessionStorage]).includes(k),key),false);
 await page.click('#invite-revoke');await page.waitForSelector('#invite-key',{state:'detached'});
 assert.equal(calls.at(-1).expect,'permit');
 assert.ok(!JSON.stringify(calls).includes(key));
});
test('Scheduled access is one-way, previewed, and blocked on room drift',async t=>{
 const app=await fixture(t,{role:'owner',width:360}),{page,data,calls}=app;
 data.devices[0].ips=['100.64.1.1'];data.devices.push({...sample,id:'88',ips:['100.64.1.2']});
 const peers=data.devices.map((d,i)=>({id:d.id,ips:d.ips,room:i}));
 const policy='// TailscaleKeen rooms v1 '+JSON.stringify({peers,groups:['A','B'],allow:[[],[]]})+'\n'+JSON.stringify({grants:peers.map(p=>({src:[p.ips[0]+'/32'],dst:[p.ips[0]+'/32'],ip:['*']}))});
 app.guard=async(body,r,send)=>{
  if(body.action==='getPolicy')await send({mode:'database',revision:'rev',policy});
  else if(body.action==='roomPreview')await send({kind:'window',name:'A → B',start:new Date(),end:new Date(),expect:'proof'});
  else return false;
  return true;
 };
 await connect(app);await page.click('#admin-policy');await page.click('#room-window');await fits(page);
 await page.click('#window-preview');await page.waitForSelector('#care-confirm');await fits(page);
 assert.equal(calls.at(-1).fromRoom,0);assert.equal(calls.at(-1).toRoom,1);assert.equal(await page.isDisabled('#care-arm'),true);
 await page.click('#care-cancel');data.devices[1].ips=['100.64.1.6'];await page.click('#admin-refresh');
 await page.waitForSelector('#room-drift');assert.equal(await page.locator('#room-window').count(),0);
 assert.ok(!calls.some(c=>c.action==='roomSchedule'));
});

test('Owner creates an explicit ephemeral invitation and sees the offline condition',async t=>{
 const app=await fixture(t,{width:320,role:'owner'}),{page,data,calls}=app;
 data.users[0].provider='local';
 app.guard=async(body,r,send)=>{
  if(body.action!=='invite')return false;
  await send({key:'fixture-one-time',id:'62',expect:'permit',expiry:new Date(),ephemeral:body.ephemeral});return true;
 };
 await connect(app);await page.click('#admin-users');await page.click('[data-admin-user]');await page.click('#admin-invite');
 assert.equal(await page.isChecked('#invite-ephemeral'),false);
 await page.check('#invite-ephemeral');await fits(page);
 assert.match(await page.textContent('#admin-editor'),/offline period/);
 await page.click('#invite-create');await page.waitForSelector('#invite-key');
 assert.equal(calls.at(-1).ephemeral,true);
 assert.match(await page.textContent('#admin-editor'),/automatic removal/);
});
test('Directional matrix updates independent source rows without saving on edit',async t=>{
 const app=await fixture(t,{width:320,role:'owner'}),{page,data,calls}=app;
 data.devices.push({...sample,id:'88',ips:['100.64.1.2']});
 app.guard=async(body,r,send)=>{
  if(body.action!=='getPolicy')return false;
  await send({mode:'database',revision:'rev',policy:'{"grants":[]}'});return true;
 };
 await connect(app);await page.click('#admin-policy');await page.click('#policy-rooms');
 await page.check('[data-room-member="0"]');await page.selectOption('#rooms-group','1');
 await page.check('[data-room-member="1"]');
 const cell=(i,j)=>`[data-room-origin="${i}"][data-room-target="${j}"]`;
 assert.ok(await page.isDisabled(cell(1,1)));
 await page.check(cell(0,1));assert.equal(await page.isChecked(cell(1,0)),false);
 await page.check(cell(1,0));await page.uncheck(cell(0,1));await fits(page);
 await page.click('#rooms-build');
 assert.deepEqual(JSON.parse((await page.inputValue('#policy-source')).split('\n')[0].split('rooms v1 ')[1]).allow,[[],[0]]);
 assert.ok(!calls.some(c=>c.action==='applyPolicy'));
});
test('Single-device window sends only the selected host pair and one port after confirmation',async t=>{
 const app=await fixture(t,{width:320,role:'owner'}),{page,data,calls}=app;
 data.devices.push({...sample,id:'88',name:'<img>',ips:['100.64.1.2']});
 data.devices.push({...sample,id:'89',authorized:false,ips:['100.64.1.3']});
 app.guard=async(body,r,send)=>{
  if(body.action==='getPolicy')await send({mode:'database',revision:'rev',policy:'{"acls":[]}'});
  else if(['peerPreview','peerSchedule'].includes(body.action))await send({kind:'window',name:'A → B · udp:53',start:new Date(),end:new Date(),expect:'proof',phase:'waiting'});
  else return false;
  return true;
 };
 await connect(app);await page.click('#admin-policy');await page.click('#peer-window');await fits(page);
 assert.equal(await page.locator('#peer-to option').count(),1);
 assert.equal(await page.locator('#admin-editor img').count(),0);
 await page.fill('#peer-port','0');await page.click('#peer-preview');
 assert.equal(calls.at(-1).action,'getPolicy');
 await page.selectOption('#peer-from','88');await page.selectOption('#peer-protocol','udp');
 await page.fill('#peer-port','53');await page.click('#peer-preview');await page.waitForSelector('#care-arm');await fits(page);
 assert.equal(calls.at(-1).action,'peerPreview');
 assert.ok(await page.isDisabled('#care-arm'));
 assert.deepEqual(calls.at(-1).pair,{from:'88',to:'42',fromIPs:['100.64.1.2'],toIPs:sample.ips,protocol:'udp',port:53});
 await page.check('#care-confirm');await page.click('#care-arm');await page.waitForSelector('#care-stop');
 assert.equal(calls.at(-1).action,'peerSchedule');assert.equal(calls.at(-1).expect,'proof');
 assert.deepEqual(calls.at(-1).pair,calls.at(-2).pair);
});
test('Persistent temporary access warning on both screens only for the owner',async t=>{
 for(const role of ['owner','admin']){
  const app=await fixture(t,{role,width:360}),{page}=app;
  app.warning=true;
  await page.reload();await page.waitForSelector('#admin-shell');
  assert.equal(await page.isVisible('#admin-access-warning'),role==='owner');
  await page.evaluate(()=>location.hash='overview');await page.waitForSelector('#dashboard-edit');
  assert.equal(await page.isVisible('#admin-access-warning'),role==='owner');
  if(role==='owner'){
   await page.click('#admin-access-warning a');await page.waitForSelector('#admin-shell');
   assert.ok(await page.isVisible('#admin-access-warning'));
  }
  assert.equal(app.calls.length,0);
 }
});

test('Multiple tasks appear together and cancellation is bound to the selected slot',async t=>{
 const app=await fixture(t,{width:320,lang:'ru',role:'owner'}),{page,calls}=app;
 app.guard=async(body,r,send)=>{
  if(body.action==='list')return false;
  await send(body.action==='careView'?{jobs:[0,4].map(slot=>({slot,kind:'cleanup',phase:'waiting',name:'router-'+slot,expect:'job-'+slot,id:String(slot+1),last:new Date(),end:new Date(),removed:['8.8.8.8/32']}))}:{ok:true});return true;
 };
 await connect(app);await page.click('#admin-care');await page.waitForSelector('[data-care-slot="1"]');await fits(page);
 await page.click('[data-care-slot="1"]');
 assert.match(await page.textContent('#admin-editor'),/router-4/);
 page.once('dialog',d=>d.accept());await page.click('#care-stop');
 await page.waitForSelector('#admin-editor[open]',{state:'detached'});
 assert.equal(calls.find(c=>c.action==='careStop')?.slot,4);
 assert.equal(calls.find(c=>c.action==='careStop')?.expect,'job-4');
});
test('Key expiry and daily policy snapshots remain opt-in and restore to a draft only',async t=>{
 const app=await fixture(t,{width:320,role:'owner'}),{page,calls}=app;
 const archive={kind:'archive',archives:[{nodes:2,users:1,bytes:1024,digest:'file',at:new Date()}],expect:'preflight',last:new Date(),end:new Date()};
 let enabled=false;
 app.guard=async(body,r,send)=>{
  if(body.action==='list')return false;
  if(body.action==='careView')await send({jobs:enabled?[archive]:[]});
  else if(body.action==='keyExpiry')await send({keys:[{id:'4',kind:'api',state:'soon',expiry:new Date()}]});
  else if(body.action==='archivePreview')await send(archive);
  else if(body.action==='archiveEnable'){enabled=true;await send({...archive,slot:3,expect:'active'})}
  else if(body.action==='archiveRead')await send({snapshot:{server:app.server,policy:'{"grants":[]}'}});
  else if(body.action==='getPolicy')await send({mode:'database',revision:'rev',policy:'{"acls":[]}'});
  else return false;
  return true;
 };
 await connect(app);assert.deepEqual(calls.map(c=>c.action),['list']);
 await page.click('#admin-care');await page.click('#care-keys');await page.waitForSelector('#care-key-list');await fits(page);
 assert.match(await page.textContent('#care-key-list'),/Within 7 days/);
 await page.click('#care-home');await page.click('#care-archive');await page.click('#archive-preview');
 assert.equal(await page.isDisabled('#archive-enable'),true);await fits(page);assert.equal(enabled,false);
 await page.check('#archive-consent');await page.click('#archive-enable');await page.waitForSelector('[data-archive-draft]');await fits(page);
 assert.equal(calls.at(-1).expect,'preflight');
 await page.click('[data-archive-draft]');await page.waitForSelector('#policy-source',{state:'attached'});
 assert.equal(await page.inputValue('#policy-source'),'{"grants":[]}');
 assert.equal(calls.find(c=>c.action==='archiveRead').slot,3);
 assert.equal(calls.some(c=>c.action==='applyPolicy'),false);
});
for(const users of [true,false])test('Batch name edits require review and a separate undo ticket '+(users?'users':'devices'),async t=>{
 const app=await fixture(t,{role:'owner',width:320}),{page,data,calls}=app;
 data.users[0].provider='local';data.users[0].displayName='old name';
 let changed;
 app.guard=async(body,r,send)=>{
  if(body.action==='list')return false;
  if(body.action==='batchPreview'){changed=body.changes;await send({changes:changed,ticket:'one'})}
  else if(body.action==='batchCommit'||body.action==='batchUndo')await send({status:'done',changes:changed,done:1});
  else if(body.action==='careView')await send({jobs:[]});
  else if(body.action==='batchHistory')await send({history:[{status:'done',changes:changed,done:1,undoable:true,id:'entry',at:new Date()}]});
  else if(body.action==='batchUndoPreview')await send({changes:changed.map(x=>({...x,before:x.after,after:x.before})),ticket:'two'});
  else return false;
  return true;
 };
 await connect(app);if(users)await page.click('#admin-users');
 await page.click('#admin-batch');await page.check('[data-batch-select]');await page.fill('[data-batch-name]','new-name');await fits(page);
 await page.click('#batch-preview');assert.equal(await page.isDisabled('#batch-commit'),true);await fits(page);
 assert.equal(changed[0].kind,users?'user':'node');assert.equal(calls.at(-1).action,'batchPreview');
 await page.check('#batch-ack');await page.click('#batch-commit');await page.waitForSelector('#batch-done');
 assert.equal(calls.at(-1).ticket,'one');
 await page.click('#batch-done');await page.waitForSelector('#admin-refresh:enabled');
 await page.click('#admin-care');await page.click('#care-history');await page.click('[data-batch-undo]');
 assert.equal(await page.isDisabled('#batch-commit'),true);await page.check('#batch-ack');await page.click('#batch-commit');
 await page.waitForSelector('#batch-done');assert.equal(calls.at(-1).ticket,'two');assert.equal(calls.at(-1).id,'entry');
});

test('Move device only registers at the selected saved Headscale, verifies a new record and retains the source',async t=>{
 const app=await fixture(t,{saving:true,width:320,role:'owner'}),{page,calls}=app;
 await connect(app);
 await page.click('#admin-move');
 assert.match(await page.innerText('#admin-editor'),/save its token/);
 await page.click('#admin-close');
 const server='https://target.example.org',token='test_saved_destination_'.repeat(4);
 app.tokens=new Map([[server,token]]);
 await page.evaluate(([server,savedToken])=>{
  const key='ts-panel-admin-v1',entry=JSON.parse(localStorage.getItem(key));
  entry.others=[{provider:'headscale',control:entry.control,server,savedToken},
   {provider:'headscale',control:'https://different.example.org',server:'https://another.example.org',savedToken}];
  localStorage.setItem(key,JSON.stringify(entry));
 },[server,token]);
 const target={users:[{id:'17',name:'new-owner'}],devices:[{...sample,id:'700',userId:'17'}]};
 app.guard=async(body,r,send)=>{
  if(body.server!==server)return false;
  assert.equal(body.savedToken,token);assert.ok(!body.token);
  if(body.action==='list')await send(target);
  else if(body.action==='register')await send({ok:true});
  else throw Error('unapproved move command');
  return true;
 };
 const before=calls.length;
 await page.click('#admin-move');
 assert.equal(await page.locator('#admin-move-target option').count(),2);
 await page.selectOption('#admin-move-node','0');
 await page.check('#admin-move-check');
 await page.selectOption('#admin-move-target','0');
 assert.equal(await page.isChecked('#admin-move-check'),false);
 await page.click('#admin-move-form [type=submit]');assert.equal(calls.length,before);
 await page.check('#admin-move-check');
 await page.click('#admin-move-form [type=submit]');
 await page.waitForSelector('#admin-owner');
 assert.equal(await page.locator('#admin-owner option[value="7"]').count(),0);
 await page.selectOption('#admin-owner','17');
 assert.match(await page.innerText('#admin-editor'),/target\.example\.org/);
 const authId='hskey-authreq-device-move-test';
 await page.fill('#admin-auth-id',authId);await page.click('#admin-change [type=submit]');
 assert.ok(!(await page.content()).includes(authId));assert.ok(!(await page.content()).includes(token));
 assert.equal(calls.length,before+1);
 await page.click('#admin-apply');await page.waitForSelector('#admin-move-result');
 assert.match(await page.innerText('#admin-move-result'),/could not be matched/);
 target.devices.push({...sample,id:'701',userId:'17',user:'new-owner',online:false,authorized:false,ips:['100.64.2.2']});
 await page.click('#admin-move-recheck');await page.getByText('Unconfirmed',{exact:true}).waitFor();
 target.devices[1].authorized=target.devices[1].online=true;
 await page.click('#admin-move-recheck');await page.getByText(/Compare the new IP/).waitFor();
 assert.match(await page.innerText('#admin-move-result'),/100\.64\.2\.2/);
 assert.equal(await page.locator('#admin-editor input[autofocus]').count(),0);
 assert.ok(await page.locator('#admin-editor').evaluate(el=>el.scrollWidth<=el.clientWidth));
 assert.deepEqual(calls.slice(before).map(q=>q.action),['list','register','list','list','list']);
 assert.deepEqual(calls[before+1],{action:'register',provider:'headscale',server,savedToken:token,userId:'17',authId});
 await page.click('#admin-cancel');
 await page.click('#admin-refresh');await page.waitForSelector('#admin-shell:not([aria-busy]) #admin-refresh');
 assert.equal(calls.at(-1).server,app.server);
 assert.equal(calls.at(-1).savedToken,wrapped);
 await clean(page);await fits(page);
});
test('Move device revalidates the saved destination and never retries registration on an uncertain answer',async t=>{
 const app=await fixture(t,{saving:true,width:390,role:'owner'}),{page,calls}=app;
 await connect(app);
 const server='https://target.example.org',token='test_saved_destination_'.repeat(4);
 app.tokens=new Map([[server,token]]);
 const replace=key=>page.evaluate(([server,savedToken])=>{
  const k='ts-panel-admin-v1',entry=JSON.parse(localStorage.getItem(k));
  entry.others=[{provider:'headscale',control:entry.control,server,savedToken}];
  localStorage.setItem(k,JSON.stringify(entry));
 },[server,key]);
 app.guard=async(body,r,send)=>{
  if(body.action==='register'){await send({error:'uncertain'},502);return true}
  return false;
 };
 async function prepare(){
  await replace(token);
  await page.click('#admin-move');
  await page.selectOption('#admin-move-node','0');await page.selectOption('#admin-move-target','0');
  await page.check('#admin-move-check');await page.click('#admin-move-form [type=submit]');
  await page.selectOption('#admin-owner','7');await page.fill('#admin-auth-id','hskey-authreq-uncertain');
  await page.click('#admin-change [type=submit]');
 }
 await prepare();await replace(token+'x');await page.click('#admin-apply');
 await page.getByText(/Unable to check the destination/).waitFor();
 assert.equal(calls.filter(v=>v.action==='register').length,0);
 await page.click('#admin-cancel');
 await prepare();await page.click('#admin-apply');
 await page.getByText(/Registration was not confirmed/).waitFor();
 await page.click('#admin-move-recheck');await page.waitForSelector('#admin-move-recheck:enabled');
 assert.equal(calls.filter(v=>v.action==='register').length,1);
 assert.deepEqual(calls.slice(-3).map(v=>v.action),['register','list','list']);
 assert.ok(!(await page.content()).includes('hskey-authreq-uncertain'));
});
test('Move device is unavailable on Tailscale and to non-owners',async t=>{
 const app=await fixture(t,{role:'admin'});await connect(app);
 assert.equal(await app.page.locator('#admin-move').count(),0);
 const owner=await fixture(t,{role:'owner'});await connect(owner,true);
 assert.equal(await owner.page.locator('#admin-move').count(),0);
});
test('Saved controllers switch explicitly and are forgotten independently without sending credentials to another server',async t=>{
 const app=await fixture(t,{saving:true,width:320,role:'owner'}),{page,calls}=app;
 await connect(app);
 await page.click('#admin-disconnect');
 await page.fill('#admin-server','https://second.example.org');
 await page.check('#admin-trusted');
 await page.fill('#admin-token',secret);
 await page.click('#admin-connect');
 await page.locator('#admin-refresh').waitFor();
 await page.click('#admin-disconnect');
 assert.equal(await page.locator('.admin-saved').count(),2);
 await fits(page);
 await page.click('#admin-resume-1');await page.locator('#admin-refresh').waitFor();
 assert.equal(calls.at(-1).server,app.server);
 assert.equal(calls.at(-1).savedToken,wrapped);
 await fits(page);
 await page.selectOption('#admin-switch','0');await page.locator('.admin-header').filter({hasText:'second.example.org'}).waitFor();
 assert.equal(calls.at(-1).server,'https://second.example.org');
 await page.selectOption('#admin-switch','0');await page.locator('#admin-refresh').waitFor();
 assert.equal(calls.at(-1).server,app.server);
 await page.click('#admin-forget');
 assert.equal(await page.locator('.admin-saved').count(),1);
 assert.match(await page.innerText('.admin-saved'),/second\.example\.org/);
 await page.click('#admin-forget');await checkSaved(page,false);
});
for(const [lang,width] of [['ru',320],['en',1200]])test('Tailscale owner uses explicit guarded cloud ACL and masked webhook routes '+lang,async t=>{
 const app=await fixture(t,{saving:true,width,lang,role:'owner'}),{page,calls}=app;
 let draft=policyFixture;
 app.guard=async(body,r,send)=>{
  if(body.action==='cloudRead'){await send({mode:'database',policy:draft,revision:'a'.repeat(32)});return true}
  if(body.action==='cloudCheck'){await send({valid:true,issues:[],ticket:'b'.repeat(32)});return true}
  if(body.action==='cloudApply'){draft=body.policy;await send({ok:true});return true}
  if(body.action==='cloudHooks'){await send({hooks:[{id:'one',host:'endpoint.example.org',events:['nodeCreated'],revision:'a'.repeat(32)}],events:['nodeCreated','policyUpdate']});return true}
  if(body.action==='cloudCreate'){await send({ok:true,id:'two',signing:'secret-only-once'});return true}
  if(body.action==='cloudAudit'){await send({rows:[{time:'2024-06-11T00:00:00Z',actor:'alice',origin:'admin',target:'node',action:'Edit'}]});return true}
  if(body.action==='cloudTraffic'){await send({rows:[{time:'2024-06-11T00:00:00Z',node:'abc',type:'LAN',proto:'tcp',src:'host',dst:'router',rx:0,tx:22}]});return true}
  return false;
 };
 await connect(app,true);assert.equal(calls.length,1);
 await page.click('#admin-cloud-policy');await page.locator('#policy-check').waitFor();
 assert.equal(await page.locator('#policy-rooms,#peer-window').count(),0);
 await page.click('#policy-code summary');
 const changed=policyFixture.replace('group:a','group:b');
 await page.fill('#policy-source',changed);await page.click('#policy-check');
 await page.locator('#policy-ack').waitFor();await fits(page);
 assert.ok(await page.isDisabled('#policy-apply'));await page.check('#policy-ack');await page.click('#policy-apply');
 await page.waitForFunction(()=>document.querySelector('#policy-revert')?.disabled===true);
 assert.equal(draft,changed);assert.deepEqual(calls.map(x=>x.action),['list','cloudRead','cloudCheck','cloudApply','cloudRead']);
 await page.click('#admin-cloud');
 await page.click('#cloud-read');await page.locator('#cloud-table').filter({hasText:'alice'}).waitFor();await fits(page);
 await page.selectOption('#cloud-kind','cloudTraffic');await page.click('#cloud-read');
 await page.locator('#cloud-table').filter({hasText:'tcp'}).waitFor();
 await page.selectOption('#cloud-kind','cloudHooks');await page.click('#cloud-read');
 await page.locator('#cloud-table').filter({hasText:'endpoint.example.org'}).waitFor();await fits(page);
 await page.click('#cloud-create');await page.fill('#admin-endpoint','https://sample.example.org/hook');
 await page.check('[data-event="1"]');await page.check('#cloud-ack');await fits(page);
 await page.click('#cloud-hook-form button[type=submit]');
 await page.locator('#cloud-secret').waitFor();
 assert.equal(await page.inputValue('#cloud-secret'),'secret-only-once');
 await page.click('#admin-cancel');
 assert.equal(await page.evaluate(()=>JSON.stringify(localStorage).includes('secret-only-once')),false);
 assert.equal(calls.find(v=>v.action==='cloudCreate').expect,'cloudCreate');
 await clean(page);
});

test('The certificate action and consolidated journal never forward a controller token',async t=>{
 const app=await fixture(t,{width:320,saving:true,role:'owner'}),{page,calls}=app;
 await connect(app);
 await page.click('#admin-journal');await page.locator('#admin-results').filter({hasText:'a123'}).waitFor();
 await page.click('.admin-local-cert summary');await page.click('#cert-view');
 await page.locator('#cert-issue').waitFor();
 assert.equal(calls.filter(v=>v.action==='certIssue').length,0);
 page.once('dialog',d=>d.dismiss());await page.click('#cert-issue');
 assert.equal(calls.filter(v=>v.action==='certIssue').length,0);
 page.once('dialog',d=>d.accept());await page.click('#cert-issue');
 await page.locator('#cert-info').filter({hasText:'cert.pem'}).waitFor();
 assert.deepEqual(calls.at(-1),{action:'certIssue',expect:'certIssue',revision:'fixture-revision'});
 await fits(page);await clean(page);
});

test('Tenant console checks roles, invitations, keys and posture on mobile',async t=>{
 const app=await fixture(t,{role:'owner',width:320,saving:true,lang:'ru'});
 const {page}=app;
 app.guard=async(body,r,send)=>{
  const reply={
   memberView:{member:{id:'7',loginName:'owner@example.org',type:'member',role:'member',status:'active',deviceCount:1}},
   shareList:{entries:[]},memberInvites:{entries:[{id:'one',email:'lab@example.org'}]},
   authKeys:{keys:[{id:'id01',keyType:'auth'},{id:'protected',keyType:'api'}]},
   authDetails:{id:'id01',ephemeral:false,preauthorized:false,reusable:true,tagCount:3},
   authIssue:{issued:'tskey-auth-one-time',id:'id02'},
   postureView:{rows:[{attribute:'custom:ready',value:true,expired:false}]}
  }[body.action];
  if(reply){await send({...reply,revision:'abc'});return true}
  return false;
 };
 await connect(app,true);await page.click('#admin-tenant');
 const show=async(action,selector)=>{
  await page.selectOption('#tenant-kind',action);await page.click('#tenant-load');await page.locator(selector).waitFor();await fits(page);
 };
 const submit=async()=>{
  await page.check('#tenant-ack');await page.click('#tenant-form button[type=submit]');
 };
 await show('memberView','#tenant-role');
 await page.click('#tenant-role');await page.selectOption('#tenant-role-value','auditor');await fits(page);await submit();
 await page.locator('#admin-editor').waitFor({state:'hidden'});
 assert.equal(app.calls.at(-1).action,'memberRole');assert.equal(app.calls.at(-1).name,'auditor');
 await show('shareList','#tenant-invite');await page.click('#tenant-invite');
 await page.fill('#admin-recipient','external@example.org');await submit();
 await page.locator('#admin-editor').waitFor({state:'hidden'});
 assert.equal(app.calls.at(-1).action,'shareInvite');assert.equal(app.calls.at(-1).id,sample.id);
 await show('memberInvites','#tenant-cancel-0');await page.click('#tenant-cancel-0');await page.click('#admin-cancel');
 assert.equal(app.calls.at(-1).action,'memberInvites');
 await show('authKeys','#tenant-rotate-0');assert.equal(await page.locator('#tenant-revoke-1').count(),0);
 await page.fill('#tenant-key-find','protected');assert.equal(await page.locator('#tenant-rotate-0').count(),0);
 await page.fill('#tenant-key-find','');await page.selectOption('#tenant-key-scope','auth');
 await page.click('#tenant-detail-0');await page.locator('#admin-editor .definition').waitFor();
 assert.equal(app.calls.at(-1).action,'authDetails');assert.equal(app.calls.at(-1).id,'id01');
 assert.equal(app.calls.at(-1).revision,'abc');await fits(page);await page.click('#admin-close');
 await page.click('#tenant-rotate-0');await page.fill('#admin-days','3');await page.fill('#tenant-description','Work 12');await submit();
 assert.equal(await page.inputValue('#tenant-key'),'tskey-auth-one-time');await fits(page);
 await page.click('#admin-cancel');assert.equal(app.calls.at(-1).days,3);
 assert.equal(app.calls.some(c=>c.action==='authRevoke'),false);
 await show('postureView','#tenant-compare');
 await page.fill('#admin-expected','true');await page.click('#tenant-compare button[type=submit]');
 assert.equal(await page.textContent('#tenant-compare output'),'Совпадает');await clean(page);
});
test('Tenant console keeps lock local and destination password out of persistent UI',async t=>{
 const app=await fixture(t,{role:'owner',width:360,saving:true});
 const {page}=app;
 app.guard=async(body,r,send)=>{
  if(body.action==='streamView'){await send({destination:'elastic',host:'logs.example.org',revision:'r1'});return true}return false;
 };
 await connect(app,true);await page.click('#admin-tenant');
 await page.selectOption('#tenant-kind','tailLockView');await page.click('#tenant-load');await page.click('#tenant-lock-log summary');
 assert.equal(await page.locator('#tenant-lock-log li').count(),2);await fits(page);await page.click('#tenant-sign');
 await page.fill('#admin-node-key','nodekey:'+'c'.repeat(64));await page.fill('#admin-rotation','tlpub:'+'b'.repeat(64));await fits(page);
 await page.check('#tenant-ack');await page.click('#tenant-form button[type=submit]');await page.locator('#admin-editor').waitFor({state:'hidden'});
 assert.equal(app.calls.at(-1).action,'tailLockSign');
 await page.selectOption('#tenant-kind','streamView');await page.click('#tenant-load');await page.click('#tenant-setup');
 await page.fill('#admin-stream-url','https://example.org/logs');await page.fill('#admin-stream-token','test-destination-password');
 await fits(page);await page.check('#tenant-ack');await page.click('#tenant-form button[type=submit]');
 await page.locator('#admin-editor').waitFor({state:'hidden'});
 assert.equal(app.calls.at(-1).action,'streamSet');assert.equal(app.calls.at(-1).stream.token,'test-destination-password');
 assert.equal(await page.evaluate(()=>JSON.stringify([localStorage,sessionStorage,document.body.innerHTML]).includes('test-destination-password')),false);
 await clean(page);
});

test('Multi-device cleanup binds preview to all devices, defers writes and confirms once',async t=>{
 const app=await fixture(t,{width:320,lang:'ru',role:'owner'}),{page,data,calls}=app;
 data.devices[0].approved=['8.8.8.8/32'];
 data.devices.push({...sample,id:'43',name:'router <img>',ips:['100.64.1.2'],approved:['1.1.1.1/32']});
 const jobs=data.devices.map(d=>({kind:'cleanup',name:d.name,id:d.id,beforeCount:2,afterCount:1,removed:d.approved}));
 app.guard=async(body,r,send)=>{
  if(body.action==='list')return false;
  await send(body.action==='carePreview'?{jobs,total:2,expect:'proof'}:body.action==='careEnable'?{scheduled:2}:{kind:''});
  return true;
 };
 await connect(app);
 await page.click('#admin-care');await page.click('.admin-care details summary');
 await page.check('[data-care-extra]:enabled');await page.click('#care-preview');
 await page.waitForSelector('#care-batch-apply');
 assert.equal(await page.isDisabled('#care-batch-apply'),true);await fits(page);
 assert.equal(await page.locator('#admin-editor img').count(),0);
 assert.equal(calls.at(-1).action,'carePreview');assert.deepEqual([...calls.at(-1).careNodes].sort(),['42','43']);
 assert.equal(calls.at(-1).id,undefined);
 await page.check('#care-batch-confirm');await page.click('#care-batch-apply');
 await page.waitForSelector('#care-preview');
 const apply=calls.find(c=>c.action==='careEnable');
 assert.equal(apply.careConsent,true);assert.equal(apply.expect,'proof');assert.deepEqual(apply.careNodes,calls[2].careNodes);
});
test('Auth replacement confirms old key after saving the secret and rereads metadata',async t=>{
 const app=await fixture(t,{role:'owner',width:320,saving:true}),{page,calls}=app;
 let issued=false;
 app.guard=async(body,r,send)=>{
  if(body.action==='authKeys'){await send({keys:[{id:'one',keyType:'auth'},...(issued?[{id:'two',keyType:'auth'}]:[])],revision:issued?'after':'before'});return true}
  if(body.action==='authIssue'){issued=true;await send({issued:'tskey-auth-one-time',id:'two',rotationProof:'binding'});return true}
  if(body.action==='authRevoke'){await send({ok:true});return true}
  return false;
 };
 await connect(app,true);await page.click('#admin-tenant');await page.selectOption('#tenant-kind','authKeys');
 await page.click('#tenant-load');await page.click('#tenant-rotate-0');await page.check('#tenant-ack');
 await page.click('#tenant-form button[type=submit]');await page.waitForSelector('#tenant-replacement-finish');await fits(page);
 assert.ok(await page.isDisabled('#tenant-replacement-finish'));await page.check('#tenant-replacement-saved');
 page.once('dialog',d=>d.dismiss());await page.click('#tenant-replacement-finish');assert.equal(calls.at(-1).action,'authIssue');
 page.once('dialog',d=>d.accept());await page.click('#tenant-replacement-finish');await page.getByText('Old key revoked.').waitFor();
 const revoke=calls.at(-1);assert.equal(revoke.action,'authRevoke');assert.equal(revoke.revision,'after');
 assert.equal(revoke.id,'one');assert.equal(revoke.replacementId,'two');assert.equal(revoke.rotationProof,'binding');
 assert.ok(!JSON.stringify(calls).includes('tskey-auth-one-time'));
});
test('Posture object supports multiple systems and client alerts in draft only',async t=>{
 const app=await fixture(t,{width:320,role:'owner',saving:true}),{page,calls}=app;
 const policy=JSON.stringify({grants:[],postures:{'posture:managed':{assertions:["node:os IN ['ios', 'linux']"],onFailure:{showAlerts:['warn-in-client'],endUserMessage:'Update'}}}});
 app.guard=async(body,r,send)=>{
  if(body.action==='cloudRead'){await send({mode:'database',policy,revision:'a'.repeat(32)});return true}
  return false;
 };
 await connect(app,true);await page.click('#admin-cloud-policy');await page.click('#policy-posture');
 await page.selectOption('#posture-select','0');assert.ok(await page.isChecked('[data-posture-os][value=linux]'));
 assert.ok(await page.isChecked('#posture-alert'));await page.check('[data-posture-os][value=macos]');
 await page.fill('#posture-message','Please update');await fits(page);await page.click('#posture-save');
 const draft=JSON.parse(await page.inputValue('#policy-source')).postures['posture:managed'];
 assert.deepEqual(draft.assertions,["node:os IN ['ios', 'linux', 'macos']"]);
 assert.deepEqual(draft.onFailure,{showAlerts:['warn-in-client'],endUserMessage:'Please update'});
 assert.deepEqual(calls.map(c=>c.action),['list','cloudRead']);
});
test('Deployment suggestions and local plan round trip never start a network',async t=>{
 const app=await fixture(t,{role:'owner',width:320}),{page}=app;
 await page.click('#deployment-panel > summary');await page.fill('#deploy-domain','office.example.org');
 await page.click('#deploy-suggest');assert.equal(await page.inputValue('#deploy-name'),'hs-office');await fits(page);
 await page.click('#deploy-build');await page.click('#deploy-out details:has(#deploy-check) > summary');
 const file=await deploymentFile(page,'deploy-plan'),[plan]=JSON.parse(file);
 assert.ok((await deploymentFile(page,'deploy-caddy')).includes('127.0.0.1:'+plan.port));
 await page.click('#deploy-clear');
 const upload=body=>page.setInputFiles('#deploy-plan-file',{name:'plan.json',mimeType:'application/json',buffer:Buffer.from(body)});
 await upload(JSON.stringify([{...plan,password:'invalid'}]));await page.locator('#deploy-error:not(:empty)').waitFor();
 assert.equal(await page.inputValue('#deploy-domain'),'');await upload(file);await page.locator('#deploy-plan-note:not(:empty)').waitFor();
 assert.equal(await page.inputValue('#deploy-domain'),plan.domain);assert.equal(await page.inputValue('#deploy-slot'),String(plan.slot));
 assert.deepEqual(app.calls,[]);await fits(page);
});

async function deploymentFile(page,id){
 const pending=page.waitForEvent('download');
 await page.click('#'+id);
 const file=await pending;
 const text=await require('node:fs/promises').readFile(await file.path(),'utf8');
 assert.ok(!text.includes(secret)&&!text.includes(wrapped));
 return text;
}
test('Deployment wizard exports isolated Headscale with no API calls',async t=>{
 const app=await fixture(t,{role:'owner',width:320,lang:'ru'});
 const {page}=app;
 await page.click('#deployment-panel > summary');
 await page.fill('#deploy-name','office');await page.fill('#deploy-domain','hs.example.org');
 await page.click('#deploy-build');assert.equal(await page.locator('#deploy-download').count(),0);
 await page.fill('#deploy-domain','second.example.org');await page.fill('#deploy-slot','257');
 await page.fill('#deploy-port','19191');await page.click('#deploy-build');
 await fits(page);
 const beta=await deploymentFile(page,'deploy-download');
 assert.match(beta,/headscale:0\.30\.0-beta\.1@sha256:[a-f0-9]{64}/);
 assert.match(beta,/"debug", "health"/);assert.match(await page.textContent('#deploy-out'),/check config/);
 await page.selectOption('#deploy-version','stable');await page.click('#deploy-build');
 const yaml=await deploymentFile(page,'deploy-download');
 assert.match(yaml,/name: tsk-hs-office-257/);assert.match(yaml,/127\.0\.0\.1:19191:8080/);
 assert.match(yaml,/100\.65\.1\.0\/24/);assert.match(yaml,/fd7a:115c:a1e0:101::\/64/);
 assert.match(yaml,/headscale:0\.29\.9@sha256:[a-f0-9]{64}/);
 assert.match(yaml,/https:\/\/second\.example\.org/);assert.match(yaml,/sqlite/);
 assert.ok(!yaml.includes('TS_AUTHKEY')&&!yaml.includes('external:'));
 assert.match(await page.textContent('#deploy-out'),/configtest/);
 await page.fill('#deploy-name','oops$bad');assert.equal(await page.locator('#deploy-download').count(),0);
 await page.click('#deploy-build');assert.ok(await page.textContent('#deploy-error'));
 assert.deepEqual(app.calls,[]);await clean(page);
});
test('Deployment wizard allows a tested recorder patch without changing grants',async t=>{
 const app=await fixture(t,{role:'owner',width:360});
 const {page}=app;
 const rule={action:'check',src:['group:staff'],dst:['tag:server'],users:['ops']};
 const cfg={tagOwners:{'tag:recorder':['autogroup:admin']},ssh:[rule]};
 await page.click('#deployment-panel > summary');await page.selectOption('#deploy-kind','ssh');
 await page.fill('#deploy-name','logs');await page.check('#deploy-patch');
 await page.fill('#deploy-source','// Original policy\n'+JSON.stringify(cfg));await page.click('#deploy-build');
 const patch=JSON.parse(await deploymentFile(page,'deploy-download-patch'));
 assert.deepEqual(patch,[{op:'test',path:'/ssh/0',value:rule},{op:'add',path:'/ssh/0/recorder',value:['tag:recorder']}]);
 const compose=await deploymentFile(page,'deploy-download');
 assert.match(compose,/tailscale\/tsrecorder:stable@sha256:[a-f0-9]{64}/);
 assert.match(compose,/- TS_AUTHKEY\n/);assert.doesNotMatch(compose,/--ui|ports:|tskey-/);
 await fits(page);await page.check('#deploy-enforce');await page.click('#deploy-build');
 assert.deepEqual(JSON.parse(await deploymentFile(page,'deploy-download-patch'))[2],{op:'add',path:'/ssh/0/enforceRecorder',value:true});
 cfg.ssh[0].recorder=['tag:other'];await page.fill('#deploy-source',JSON.stringify(cfg));await page.click('#deploy-build');
 assert.ok(await page.textContent('#deploy-error'));assert.equal(await page.locator('#deploy-download').count(),0);
 await page.click('#deploy-clear');assert.equal(await page.inputValue('#deploy-source'),'');
 assert.deepEqual(app.calls,[]);await clean(page);
});
test('Deployment wizard is unavailable to nonowners',async t=>{
 const app=await fixture(t,{role:'operator'});
 assert.equal(await app.page.locator('#deployment-panel').count(),0);
});

test('Deployment wizard imports only current SSH rules, then clears on sign-out',async t=>{
 const app=await fixture(t,{role:'owner',saving:true}),{page}=app;
 app.guard=async(body,r,send)=>{
  if(body.action==='cloudRead'){
   await send({mode:'database',revision:'a'.repeat(32),policy:'{"groups":{"group:private":["owner@example.org"]},"tagOwners":{"tag:recorder":["autogroup:admin"]},"ssh":[{"action":"accept","src":["group:ops"],"dst":["tag:lab"],"users":["ops"]}]}'});
   return true;
  }
  return false;
 };
 await connect(app,true);await page.click('#admin-cloud-policy');await page.click('#policy-recorder');
 assert.doesNotMatch(await page.inputValue('#deploy-source'),/group:private|owner@example/);
 await page.fill('#deploy-name','audit');await page.click('#deploy-build');await page.locator('#deploy-download-patch').waitFor();
 await page.click('#admin-disconnect');
 assert.equal(await page.inputValue('#deploy-source'),'');
 assert.equal(await page.locator('#deploy-download-patch').count(),0);
 assert.deepEqual(app.calls.map(c=>c.action),['list','cloudRead']);
 await clean(page);
});

test('Periodic cleanup binds a reviewed series and needs an independent opt-in',async t=>{
 const app=await fixture(t,{width:320,lang:'ru',role:'owner'}),{page,data,calls}=app;
 data.devices[0].approved=['8.8.8.8/32','9.9.9.9/32'];
 const task={kind:'periodic',name:'router',removed:data.devices[0].approved,id:'42',weeks:2,expect:'scope'};
 app.guard=async(body,r,send)=>{
  if(body.action==='list')return false;
  await send(body.action==='carePreview'?task:body.action==='careEnable'?{...task,phase:'waiting',last:new Date(),end:new Date()}:{kind:''});
  return true;
 };
 await connect(app);
 await page.click('#admin-care');assert.equal(await page.inputValue('#care-weeks'),'0');
 await page.selectOption('#care-weeks','2');await page.click('#care-preview');
 await page.check('#care-confirm');assert.equal(await page.isDisabled('#care-arm'),true);
 assert.equal(await page.locator('.care-routes strong').count(),2);await fits(page);
 await page.check('#care-consent');await page.click('#care-arm');await page.waitForSelector('#care-stop');
 assert.equal(calls.at(-1).expect,'scope');assert.equal(calls.at(-1).careConsent,true);assert.equal(calls.at(-1).careWeeks,2);
});
for(const inherited of [false,true])test('Device Posture edits a draft only and preserves other grants and defaults '+inherited,async t=>{
 const app=await fixture(t,{width:320,lang:'ru',role:'owner',saving:true}),{page,calls}=app;
 const policy='{/* keep */"grants":[{"src":["alice@example.org"],"dst":["tag:lab"],"ip":["*"]},{"src":["*"],"dst":["tag:server"],"ip":["*"],"srcPosture":["posture:test"]}],'+
  (inherited?'"defaultSrcPosture":["posture:test"],':'')+'"postures":{"posture:test":["node:os == \'ios\'"]},}';
 app.guard=async(body,r,send)=>{
  if(body.action==='cloudRead'){await send({mode:'database',policy,revision:'a'.repeat(32)});return true}
  return false;
 };
 await connect(app,true);await page.click('#admin-cloud-policy');await page.click('#policy-posture');
 await page.selectOption('#posture-select','0');assert.ok(await page.isHidden('#posture-remove'));assert.equal(await page.inputValue('#posture-os'),'ios');
 await page.selectOption('#posture-select','');await page.fill('#posture-name','work');await page.selectOption('#posture-os','linux');
 await page.fill('#posture-version','1.98.0');await page.check('#posture-stable');
 assert.equal(await page.locator('#posture-grant option').count(),inherited?1:2);
 if(!inherited)await page.selectOption('#posture-grant','0');
 await fits(page);await page.click('#posture-save');await page.locator('#policy-source').waitFor();
 const draft=await page.inputValue('#policy-source');
 assert.ok(draft.includes('/* keep */'));assert.ok(draft.includes("node:tsVersion >= '1.98.0'"));
 assert.ok(draft.includes('"srcPosture":["posture:test"]'));
 assert.equal(draft.includes('"srcPosture": ["posture:work"]'),!inherited);
 assert.equal(draft.includes('"defaultSrcPosture":["posture:test"]'),inherited);
 assert.deepEqual(calls.map(c=>c.action),['list','cloudRead']);
});

test('Headscale · grant search, duplication and service presets never edit the original rule',async t=>{
 const first={src:['group:ops'],dst:['tag:server'],ip:['tcp:22','udp:53']};
 const second={src:['group:test'],dst:['tag:web'],ip:['tcp:443']};
 const {page,calls}=await policyPage(t,{policy:JSON.stringify({grants:[first,second]})},{width:320});
 await page.selectOption('#policy-kind','grants');
 await page.fill('#policy-search','tag:server');
 assert.equal(await page.locator('[data-policy-copy]').count(),1);
 await page.click('[data-policy-copy]');await fits(page);
 assert.equal(await page.inputValue('#policy-proto-1'),'udp');
 await page.click('[data-remove-service]');
 await page.click('#policy-service-add');
 await page.click('[data-policy-service="2"] [data-preset-port="22"]');
 await page.click('#policy-form [type=submit]');
 assert.match(await page.textContent('#admin-editor-error'),/duplicate/i);
 await page.click('[data-policy-service="2"] [data-preset-port="443"]');
 await page.fill('#policy-dst','tag:extra');
 await page.click('#policy-form [type=submit]');
 await page.locator('#policy-form').waitFor({state:'hidden'});await fits(page);
 assert.deepEqual(JSON.parse(await page.inputValue('#policy-source')).grants,[first,second,{src:first.src,dst:['tag:extra'],ip:['tcp:22','tcp:443']}]);
 assert.equal(calls.length,2);
});
test('Headscale · key checks require separate consent and narrowed approvals need a second preview',async t=>{
 const app=await fixture(t,{width:320,lang:'ru',role:'owner'}),{page,data,calls}=app;
 data.devices[0].approved=['8.8.8.8/32','9.9.9.9/32'];
 const task={kind:'cleanup',name:'router',removed:data.devices[0].approved,id:'42',expect:'scope'};
 const audit={kind:'key-audit',audit:{days:30,api:1,enrollment:2,soon:1,expired:2,unlimited:0},expect:'review'};
 let enabled=false;
 app.guard=async(body,r,send)=>{
  if(body.action==='list')return false;
  if(body.action==='careView')await send({jobs:enabled?[{...audit,phase:'waiting',last:new Date()}]:[]});
  else if(body.action==='keyAuditPreview')await send(audit);
  else if(body.action==='keyAuditEnable'){enabled=true;await send({...audit,phase:'waiting',last:new Date(),end:new Date()})}
  else if(body.action==='carePreview')await send({...task,removed:body.careRoutes||task.removed});
  else throw Error(body.action);
  return true;
 };
 await connect(app);
 await page.click('#admin-care');await page.click('#care-audit');
 await page.selectOption('#audit-days','30');await page.click('#audit-preview');
 assert.ok(await page.isDisabled('#audit-enable'));await fits(page);
 await page.check('#audit-confirm');await page.click('#audit-enable');await page.waitForSelector('#audit-stop');
 assert.equal(calls.at(-1).expect,'review');assert.equal(calls.at(-1).careConsent,true);
 await page.click('#audit-back');await page.click('#care-new');await page.click('#care-preview');
 await page.click('#care-select');
 assert.ok(await page.isDisabled('#care-route-review'));
 await page.check('[data-care-address="1"]');await page.click('#care-route-review');
 await page.waitForSelector('#care-arm');await fits(page);
 assert.deepEqual(calls.at(-1).careRoutes,['9.9.9.9/32']);
 assert.equal(calls.at(-1).action,'carePreview');
 assert.ok(await page.isDisabled('#care-arm'));
});

test('Headscale · via restrictions survive editing and require deliberate removal',async t=>{
 const grant={src:['group:ops'],dst:['autogroup:internet'],ip:['tcp:443'],via:['tag:west']};
 const {page,calls}=await policyPage(t,{policy:JSON.stringify({grants:[grant]})},{width:320});
 await page.selectOption('#policy-kind','grants');
 await page.click('[data-policy-edit]');
 await fits(page);assert.equal(await page.inputValue('#policy-via'),'tag:west');
 await page.fill('#policy-via','invalid');
 await page.click('#policy-form [type=submit]');
 assert.match(await page.textContent('#admin-editor-error'),/tag:router/);
 await page.fill('#policy-via','');
 page.once('dialog',d=>d.dismiss());
 await page.click('#policy-form [type=submit]');
 assert.ok(await page.isVisible('#policy-via'));
 await page.fill('#policy-via','tag:east\ntag:west');
 await page.selectOption('#policy-proto','sctp');
 await page.click('#policy-form [type=submit]');
 await page.locator('#policy-form').waitFor({state:'hidden'});
 assert.deepEqual(JSON.parse(await page.inputValue('#policy-source')).grants,[{...grant,ip:['sctp:443'],via:['tag:east','tag:west']}]);
 assert.equal(calls.length,2);
});

test('Headscale · scheduled rotation probes again and keeps the original on failure',async t=>{
 const app=await fixture(t,{width:320,saving:true,role:'owner'}),{page}=app;
 app.guard=async(body,r,send)=>{if(body.action==='careView'){await send({jobs:[]});return true}};
 const replacement='different-token-fixture',candidate='encrypted-new-token_'.repeat(4);
 let probes=0;
 await page.route('**/api/admin',async r=>{
  const b=r.request().postDataJSON();
  if(!(b.replaces||b.savedToken===candidate))return r.fallback();
  assert.equal(b.action,'list');assert.equal(b.server,app.server);
  if(b.replaces){
   assert.equal(b.token,replacement);assert.equal(b.replaces,wrapped);assert.equal(b.remember,true);
   return r.fulfill({json:{...app.data,savedToken:candidate}});
  }
  assert.ok(!b.token);
  if(++probes===1)return r.fulfill({status:400,json:{error:'Rejected'}});
  return r.fulfill({json:app.data});
 });
 await connect(app);
 await page.click('#admin-care');await page.click('#care-rotation');await fits(page);
 await page.fill('#admin-replacement',replacement);
 await page.fill('#rotation-at','2099-12-01T10:00');
 await page.click('#rotation-form [type=submit]');
 await page.locator('#rotation-form').waitFor({state:'hidden'});
 const profile=()=>page.evaluate(()=>JSON.parse(localStorage.getItem('ts-panel-admin-v1')));
 const old=await profile();assert.equal(old.savedToken,wrapped);assert.equal(old.rotation.sealed,candidate);
 assert.ok(!JSON.stringify(old).includes(replacement));
 await page.evaluate(()=>{const key='ts-panel-admin-v1',p=JSON.parse(localStorage.getItem(key));p.rotation.at=1;localStorage.setItem(key,JSON.stringify(p))});
 await page.click('#admin-refresh');
 await page.waitForFunction(()=>!document.querySelector('#admin-refresh')?.disabled&&!!document.querySelector('#admin-refresh'));
 assert.equal(probes,1);assert.equal((await profile()).savedToken,wrapped);
 await page.click('#admin-refresh');
 await page.waitForFunction(()=>!JSON.parse(localStorage.getItem('ts-panel-admin-v1')).rotation);
 assert.equal((await profile()).savedToken,candidate);assert.equal(probes,2);
});

test('Headscale · manage mode permits a saved origin but never creates a new project',async t=>{
 const {page}=await fixture(t,{role:'owner',width:320});
 await page.route('**/api/headscale-deploy',async route=>{
  assert.equal(route.request().postDataJSON().action,'check');
  return route.fulfill({json:{digest:'d'.repeat(64),state:'ready'}});
 });
 await page.click('#deployment-panel > summary');await page.selectOption('#deploy-kind','manage');
 await page.fill('#deploy-name','office');await page.fill('#deploy-domain','hs.example.org');
 await page.click('#deploy-build');
 const form=page.locator('#deploy-out form');
 await form.locator('[name=base]').fill('https://worker.example.org');
 await form.locator('[name=secret]').fill('z'.repeat(40));
 await page.click('#deploy-check');await form.getByText('No managed project',{exact:false}).waitFor();await fits(page);
 assert.ok(await page.isHidden('#deploy-launch'));assert.ok(await page.isDisabled('#deploy-launch'));
 assert.equal(await page.locator('#deploy-download').count(),0);
});

test('Headscale · HTTPS activation is distinct from launch and an unverified endpoint is not reported healthy',async t=>{
 const {page}=await fixture(t,{role:'owner',width:320});
 const requests=[];
 await page.route('**/api/headscale-deploy',async route=>{
  const q=route.request().postDataJSON();requests.push(q);
  return route.fulfill({json:{digest:'d'.repeat(64),state:'online',revision:'a'.repeat(64),proxy:q.action==='check'?'off':'on',verified:false}});
 });
 await page.click('#deployment-panel > summary');
 await page.fill('#deploy-name','office');await page.fill('#deploy-domain','second.example.org');
 await page.click('#deploy-build');
 await page.click('#deploy-out details:has(#deploy-check) > summary');
 const form=page.locator('#deploy-out form');
 await form.locator('[name=base]').fill('https://worker.example.org');
 await form.locator('[name=secret]').fill('z'.repeat(40));
 await page.click('#deploy-check');await page.waitForSelector('#deploy-https');await fits(page);
 assert.ok(await page.isDisabled('#deploy-launch'));
 page.once('dialog',d=>d.accept());await page.click('#deploy-https');
 await form.getByText('Recheck HTTPS',{exact:false}).waitFor();
 assert.equal(requests[1].revision,'a'.repeat(64));assert.equal(requests[1].action,'https');assert.equal(requests[1].confirm,true);
 assert.equal(await page.locator('#deploy-stop').count(),0);
 assert.equal(await form.locator('[name=secret]').inputValue(),'');
});

test('Starting a new network requires a fresh approved plan and a separate confirmation',async t=>{
 const app=await fixture(t,{role:'owner',width:320,lang:'en'}),{page}=app;
 const calls=[];
 await page.route('**/api/headscale-deploy',async route=>{
  const q=route.request().postDataJSON();calls.push(q);
  assert.equal(q.plan.domain,'second.example.org');
  assert.equal(q.password,'z'.repeat(40));
  assert.equal(route.request().headers()['x-csrf-token'],'csrf-fixture');
  await route.fulfill({json:{digest:'d'.repeat(64),state:q.action==='check'?'ready':'healthy'}});
 });
 await page.click('#deployment-panel > summary');
 await page.fill('#deploy-name','office');await page.fill('#deploy-domain','second.example.org');
 await page.click('#deploy-build');
 await page.click('#deploy-out details:has(#deploy-check) > summary');
 const form=page.locator('#deploy-out form');
 await form.locator('[name=base]').fill('https://worker.example.org');
 await form.locator('[name=secret]').fill('z'.repeat(40));
 assert.equal(await page.isDisabled('#deploy-launch'),true);
 await page.click('#deploy-check');
 await page.waitForSelector('#deploy-launch:enabled');
 await fits(page);
 page.once('dialog',d=>d.dismiss());
 await page.click('#deploy-launch');assert.equal(calls.length,1);
 page.once('dialog',d=>d.accept());
 await page.click('#deploy-launch');
 await form.getByText('Container healthy',{exact:false}).waitFor();
 assert.equal(calls[1].confirm,true);
 assert.equal(calls[1].digest,'d'.repeat(64));
 assert.equal(await form.locator('[name=secret]').inputValue(),'');
 assert.equal(await page.isDisabled('#deploy-launch'),true);
 await clean(page);
});

async function accessFixture(t,policy,{cloud=false,width=320,devices,lang='en'}={}){
 const app=await fixture(t,{width,lang,role:'owner'}),{page}=app;
 app.data.devices=devices||[
  {...sample,userId:'7',user:'user-7'},
  {...sample,id:'88',name:'test-nas <img src=x>',ips:['100.64.2.5','fd7a:115c:a1e0::abcd:100'],tags:['tag:nas']},
  {...sample,id:'89',name:'other',ips:['100.64.2.6'],tags:['tag:tablet']}
 ];
 app.guard=async(body,r,send)=>{
  if(body.action===(cloud?'cloudRead':'getPolicy')){
   await send({mode:'database',policy:JSON.stringify(policy),revision:'a'.repeat(32)});return true;
  }
  if(body.action==='checkPolicy'){await send({valid:true,ticket:'review-ticket'});return true}
 };
 await connect(app,cloud);await page.click(cloud?'#admin-cloud-policy':'#admin-policy');
 await page.click('#policy-access > summary');await page.locator('#access-results').waitFor();
 return app;
}
test('Access preview compares matching ACL destinations and grants for a single address family without requests',async t=>{
 const policy={groups:{'group:office':['user-7@']},hosts:{nas:'100.64.2.5/32'},
  acls:[{action:'accept',proto:'tcp',src:['group:office'],dst:['nas:440-443','tag:tablet:80']}]};
 const {page,calls}=await accessFixture(t,policy);
 await fits(page);
 const count=calls.length;
 const rows=page.locator('#access-results tbody tr');
 assert.equal(await rows.count(),2);
 assert.match(await rows.first().innerText(),/ACL №1/);
 assert.match(await rows.last().innerText(),/No match/i);
 await page.click('#policy-code summary');
 const draft={grants:[{src:['100.64.1.0/24'],dst:['tag:tablet'],ip:['udp:5','tcp:443']},
  {src:['fd7a:115c:a1e0::/48'],dst:['fd7a:115c:a1e0::abcd:0100'],ip:['*']}]};
 await page.fill('#policy-source',JSON.stringify(draft));
 await page.click('#policy-access > summary');
 await page.locator('#access-results').waitFor();
 assert.match(await rows.first().innerText(),/Match removed/);
 assert.match(await rows.last().innerText(),/New match/);
 await page.selectOption('#access-device','1');
 assert.equal(await rows.count(),0);
 await page.click('#access-form button[type=submit]');
 assert.equal(await rows.count(),1);
 assert.match(await rows.first().innerText(),/grants №2/);
 await page.selectOption('#access-direction','in');
 await page.click('#access-form button[type=submit]');
 assert.match(await rows.first().innerText(),/No match/i);
 assert.equal(await page.locator('#policy-access img').count(),0);
 assert.equal(calls.length,count);await fits(page);
});
test('Access preview warns on stale, duplicate, contradictory and conditional rules without certifying a connection',async t=>{
 const grant={src:['*'],dst:['tag:nas'],ip:['tcp:443']};
 const policy={postures:{'posture:both':["node:os == 'ios'","node:os == 'linux'"]},grants:[
  grant,grant,{...grant,via:['tag:missing']},
  {...grant,src:['group:absent'],dst:['100.64.2.9']},
  {...grant,dst:['tag:tablet'],srcPosture:['posture:missing']}
 ]};
 const {page,calls}=await accessFixture(t,policy,{width:1100});
 const warnings=await page.innerText('#access-warnings');
 for(const expected of ['Conflicting operating','Duplicates','Condition does not restrict','tag:missing','group:absent','100.64.2.9','posture:missing'])assert.ok(warnings.includes(expected),expected);
 assert.match(await page.locator('#access-results tbody tr').last().innerText(),/Unknown/);
 await page.click('#policy-code summary');
 await page.fill('#policy-source',JSON.stringify({...policy,grants:policy.grants.slice(1)}));
 await page.click('#policy-check');
 await page.locator('#policy-ack').waitFor();
 assert.match(await page.innerText('.policy-review'),/tag:missing/);
 assert.equal(await page.isDisabled('#policy-apply'),true);
 assert.equal(calls.at(-1).action,'checkPolicy');
 await fits(page);
});
test('Access preview paginates safely, rejects invalid ports, avoids expired and incomplete permissions',async t=>{
 const devices=Array.from({length:29},(_,i)=>({...sample,id:String(i),name:'host-'+i,ips:['100.64.3.'+(i+1)],expired:i===1,authorized:i!==2}));
 const {page,calls}=await accessFixture(t,{grants:[{src:['*'],dst:['*'],ip:['tcp:443']}]},{devices,lang:'ru'});
 const count=calls.length;
 assert.equal(await page.locator('#access-results tbody tr').count(),24);
 assert.equal(await page.locator('#access-results tbody tr').filter({hasText:'Неизвестно'}).count(),2);
 await page.click('#access-next');
 assert.equal(await page.locator('#access-results tbody tr').count(),4);
 await page.fill('#access-port','65536');await page.click('#access-form button[type=submit]');
 assert.equal(await page.locator('#access-results tbody tr').count(),0);
 await page.fill('#access-port','80');await page.fill('#access-filter','host-15');await page.click('#access-form button[type=submit]');
 assert.equal(await page.locator('#access-results tbody tr').count(),1);
 assert.match(await page.innerText('#access-results'),/Нет совпадения/);
 assert.equal(calls.length,count);await fits(page);
});
test('Access conditions allow multiple existing Tailscale postures and require confirmation before relaxing a grant',async t=>{
 const grant={src:['*'],dst:['tag:nas'],ip:['tcp:443'],srcPosture:['posture:ios']};
 const policy={postures:{'posture:ios':["node:os == 'ios'"],'posture:linux':["node:os == 'linux'"]},grants:[grant]};
 const {page,calls}=await accessFixture(t,policy,{cloud:true});
 const count=calls.length;
 assert.match(await page.locator('#access-results tbody tr').first().innerText(),/Unknown/);
 await page.selectOption('#policy-kind','grants');
 await page.click('[data-policy-edit]');
 await page.check('[data-required-posture][value="posture:linux"]');
 await fits(page);
 page.once('dialog',d=>d.dismiss());
 await page.click('#policy-form [type=submit]');
 assert.ok(await page.isVisible('#policy-form'));
 assert.deepEqual(JSON.parse(await page.inputValue('#policy-source')),policy);
 page.once('dialog',d=>d.accept());
 await page.click('#policy-form [type=submit]');
 assert.deepEqual(JSON.parse(await page.inputValue('#policy-source')).grants,[{...grant,srcPosture:['posture:ios','posture:linux']}]);
 await page.click('[data-policy-edit]');
 await page.selectOption('#policy-proto','icmp');assert.equal(await page.inputValue('#policy-ports'),'*');
 await page.click('#policy-form [type=submit]');
 assert.deepEqual(JSON.parse(await page.inputValue('#policy-source')).grants[0].ip,['icmp:*']);
 assert.equal(calls.length,count);
});

test('Access preview drafts one exact directional grant and compares again without applying it',async t=>{
 const {page,calls}=await accessFixture(t,{acls:[]});
 const count=calls.length;
 await page.selectOption('#access-direction','in');
 await page.selectOption('#access-proto','udp');await page.fill('#access-port','53');
 await page.fill('#access-filter','test-nas');await page.click('#access-form button[type=submit]');
 await page.click('[data-access-grant]');await fits(page);
 assert.equal(await page.inputValue('#policy-src'),'100.64.2.5');
 assert.equal(await page.inputValue('#policy-dst'),'100.64.1.1');
 assert.equal(await page.inputValue('#policy-proto'),'udp');
 assert.equal(await page.inputValue('#policy-ports'),'53');
 await page.click('#policy-form [type=submit]');
 assert.deepEqual(JSON.parse(await page.inputValue('#policy-source')),{acls:[],grants:[{src:['100.64.2.5'],dst:['100.64.1.1'],ip:['udp:53']}]});
 assert.match(await page.innerText('#access-results'),/New match/);
 assert.equal(await page.locator('[data-access-grant]').count(),0);
 assert.equal(calls.length,count);await fits(page);
});
test('Access preview keeps implicit, noncanonical and conditional rules unknown and text inert',async t=>{
 const {page,calls}=await accessFixture(t,{groups:{'group:office':['user-7@']}});
 const count=calls.length;
 assert.match(await page.innerText('#access-results'),/Unknown/);
 await page.click('#policy-code summary');
 const policy={grants:[
  {src:['*'],dst:['tag:nas'],ip:['tcp:443'],via:['tag:bad<img src=x>']},
  {src:['*'],dst:['tag:tablet'],ip:['tcp:9000-10']}
 ]};
 await page.fill('#policy-source',JSON.stringify(policy));
 await page.click('#policy-access > summary');
 await page.locator('#access-results').waitFor();
 assert.match(await page.innerText('#access-warnings'),/tag:bad<img src=x>/);
 assert.match(await page.innerText('#access-warnings'),/Check port range/);
 assert.match(await page.innerText('#access-results'),/via/);
 assert.equal(await page.locator('#policy-access img,[data-access-grant]').count(),0);
 assert.equal(calls.length,count);
});

test('14.0 selective batch keeps choices on each node and reconfirms the narrowed plan',async t=>{
 const app=await fixture(t,{width:320,lang:'ru',role:'owner'}),{page,data,calls}=app;
 data.devices[0].approved=['8.8.8.8/32','9.9.9.9/32'];
 data.devices.push({...sample,id:'43',name:'office',ips:['100.64.1.2'],approved:['1.1.1.1/32','1.0.0.1/32']});
 app.guard=async(body,r,send)=>{
  if(body.action==='list')return false;
  if(body.action==='carePreview'){
   const jobs=body.careNodes.map(id=>{
    const d=data.devices.find(v=>v.id===id),removed=body.careSelection?.[id]||d.approved;
    return {kind:'cleanup',name:d.name,id,beforeCount:2,afterCount:2-removed.length,removed,selected:!!body.careSelection};
   });
   await send({jobs,total:body.careSelection?2:4,expect:body.careSelection?'second':'first'});
  }else await send(body.action==='careEnable'?{scheduled:2}:{kind:''});
  return true;
 };
 await connect(app);
 await page.click('#admin-care');await page.click('.admin-care details summary');
 await page.check('[data-care-extra]:enabled');await page.click('#care-preview');
 await page.click('#care-batch-select');
 const first=calls.at(-1).careNodes[0],choices={'42':['9.9.9.9/32'],'43':['1.0.0.1/32']};
 await page.check('[data-care-address="1"]');assert.ok(await page.isDisabled('#care-route-review'));
 await page.selectOption('#care-route-node','1');await page.click('#care-route-page');
 await page.uncheck('[data-care-address="0"]');await page.selectOption('#care-route-node','0');
 assert.equal(await page.locator('#care-route-options input:checked + bdi').textContent(),choices[first][0]);
 await fits(page);await page.click('#care-route-review');await page.waitForSelector('#care-batch-confirm');
 assert.equal(calls.at(-1).action,'carePreview');assert.deepEqual(calls.at(-1).careSelection,choices);
 assert.ok(await page.isDisabled('#care-batch-apply'));
 await page.click('#care-batch-select');assert.ok(await page.isChecked('[data-care-address="1"]'));
 assert.equal(await page.locator('[data-care-address]').count(),2);await page.click('#care-route-back');
 await page.check('#care-batch-confirm');await page.click('#care-batch-apply');await page.waitForSelector('#care-preview');
 const apply=calls.find(b=>b.action==='careEnable');
 assert.deepEqual(apply.careSelection,choices);assert.equal(apply.expect,'second');
});

test('14.0 Headscale owner reviews key deadlines and chooses a separate warning window',async t=>{
 const app=await fixture(t,{width:320,role:'owner'}),{page,calls}=app;
 const now=Date.now(),date=d=>new Date(now+d*86400000);
 app.guard=async(body,r,send)=>{
  if(body.action==='list')return false;
  if(body.action==='careView')await send({jobs:[]});
  else if(body.action==='keyExpiry')await send({checked:date(0),keys:[
   {id:'131',kind:'api',state:'valid',expiry:date(10)},{id:'3',kind:'api',state:'soon',expiry:date(2)},
   {id:'9',kind:'auth',state:'unlimited'},{id:'11',kind:'auth',state:'used',expiry:date(2)}
  ]});
  else if(body.action==='keyAuditPreview'||body.action==='keyAuditEnable'){
   await send({kind:'key-audit',audit:{days:30,warningDays:14,api:2,enrollment:2,soon:2,expired:0,unlimited:1},
    expect:'proof',...(body.action==='keyAuditEnable'?{phase:'waiting',last:date(0),end:date(30)}:{})});
  }else throw Error(body.action);
  return true;
 };
 await connect(app);await page.click('#admin-care');await page.click('#care-keys');
 await page.selectOption('#care-key-days','14');await page.selectOption('#care-key-kind','api');
 assert.equal(await page.locator('#care-key-list p').count(),2);
 assert.match(await page.locator('#care-key-list p').first().textContent(),/API · 3 /);
 await page.fill('#care-key-find','13');assert.equal(await page.locator('#care-key-list p').count(),1);
 assert.match(await page.textContent('#care-key-list'),/days left 10/);await fits(page);
 await page.click('#care-home');await page.click('#care-audit');
 await page.selectOption('#audit-days','30');await page.selectOption('#audit-warning','14');
 await page.click('#audit-preview');await page.locator('#audit-confirm').waitFor();
 assert.equal(calls.at(-1).warningDays,14);assert.ok(await page.isDisabled('#audit-enable'));
 await page.check('#audit-confirm');await page.click('#audit-enable');await page.waitForSelector('#audit-stop');
 assert.equal(calls.at(-1).warningDays,14);assert.equal(calls.at(-1).days,30);
});
test('14.0 Tailscale expiry filters include only active auth keys in the requested interval',async t=>{
 const app=await fixture(t,{width:320,role:'owner'}),{page}=app;
 app.guard=async(body,r,send)=>{
  if(body.action!=='authKeys')return false;
  const auth={keyType:'auth',expires:new Date(Date.now()+20*86400000)};
  await send({revision:'keys',keys:[{...auth,id:'auth1'},{...auth,id:'protected',keyType:'api'},{...auth,id:'revoked',revoked:true}]});return true;
 };
 await connect(app,true);await page.click('#admin-tenant');await page.selectOption('#tenant-kind','authKeys');
 await page.click('#tenant-load');await page.selectOption('#tenant-key-scope','30');
 assert.match(await page.textContent('#tenant-key-table'),/auth1/);assert.doesNotMatch(await page.textContent('#tenant-key-table'),/revoked|protected/);
 await fits(page);await page.selectOption('#tenant-key-scope','soon');
 assert.doesNotMatch(await page.textContent('#tenant-key-table'),/auth1/);
});
test('14.0 device posture supports OS version and encrypted client state without weakening unknown assertions',async t=>{
 const app=await fixture(t,{width:320,role:'owner'}),{page,calls}=app;
 const policy=JSON.stringify({grants:[],postures:{'posture:managed':{assertions:["node:os == 'freebsd'","node:osVersion == '14.2'","node:tsStateEncrypted == 'true'"]},'posture:complex':['node:tsAutoUpdate == false']}});
 app.guard=async(body,r,send)=>{
  if(body.action==='cloudRead'){await send({mode:'database',policy,revision:'a'.repeat(32)});return true}
  return false;
 };
 await connect(app,true);await page.click('#admin-cloud-policy');await page.click('#policy-posture');
 await page.selectOption('#posture-select','1');assert.ok(await page.isDisabled('#posture-save'));
 await page.selectOption('#posture-select','0');assert.ok(await page.isChecked('#posture-encrypted'));
 assert.equal(await page.inputValue('#posture-os-version'),'14.2');await page.check('#posture-autoupdate');
 await page.fill('#posture-os-version',"1'");await page.click('#posture-save');assert.ok(await page.isVisible('#posture-form'));
 await page.fill('#posture-os-version','14.3');await fits(page);await page.click('#posture-save');
 const parsed=JSON.parse(await page.inputValue('#policy-source')).postures;
 assert.deepEqual(parsed['posture:managed'].assertions,["node:os == 'freebsd'","node:osVersion == '14.3'","node:tsAutoUpdate == true","node:tsStateEncrypted == 'true'"]);
 assert.deepEqual(parsed['posture:complex'],['node:tsAutoUpdate == false']);
 assert.deepEqual(calls.map(c=>c.action),['list','cloudRead']);
});
// Run downloaded host programs against local fakes only. No Docker socket,
// account, file-system changes, command execution or network is needed.
function localProgram(program,scenario){
 const code=`import sys, types, subprocess
def blocked(*args,**kw):
    raise AssertionError("unexpected external process")
subprocess.run=blocked
sys.modules['fcntl']=types.SimpleNamespace(flock=lambda *_:None,LOCK_EX=1,LOCK_NB=2)
scope={'__name__':'fixture'}
exec(compile(sys.stdin.read(),'<installer>','exec'),scope)
exec(compile(${JSON.stringify(scenario)},'<test>','exec'),scope)`;
 const result=require('node:child_process').spawnSync(process.platform==='win32'?'python':'python3',['-I','-c',code],{input:program,encoding:'utf8',timeout:9000});
 assert.equal(result.status,0,result.stderr||String(result.error));
}
test('14.6 tagged Linux renewal exports only public parameters and checks identity and expiry',async t=>{
 const app=await fixture(t,{width:320,role:'owner'}),{page,data,calls}=app;
 data.devices.push({...sample,id:'n-safe',tags:['tag:worker'],expiry:new Date(Date.now()+86400000).toISOString(),renewCheck:true});
 app.guard=async(body,r,send)=>{if(body.action==='authKeys'){await send({keys:[]});return true}return false};
 await connect(app,true);await page.click('#admin-tenant');await page.selectOption('#tenant-kind','authKeys');
 await page.click('#tenant-load');await page.click('#tenant-auto summary');
 assert.equal(await page.locator('#renew-node option').count(),1);assert.ok(await page.isDisabled('#renew-download'));
 await page.check('#renew-ack');await page.selectOption('#renew-days','3');assert.ok(await page.isDisabled('#renew-download'));
 await page.check('#renew-ack');await fits(page);
 const script=await deploymentFile(page,'renew-download');
 assert.match(script,/--auth-key=file:/);assert.doesNotMatch(script,/--reset|--accept-risk|sample\.example/);
 localProgram(script,`
import io
assert NODE=='n-safe' and TAGS==['tag:worker'] and DAYS==3
class Secret:
    def open(self,*_):
        return io.BytesIO(b'tskey-client-unit?ephemeral=false&preauthorized=false')
    def __str__(self):
        return '/tmp/mock-file'
class Marker:
    on = False
    def exists(self): return self.on
    def touch(self,exist_ok=False): self.on=True
    def unlink(self): self.on=False
FILE=Secret()
MARK=Marker()
secure=lambda *_:None
sys.platform='linux'
os.geteuid=lambda:0
times=[]
ident=NODE
def call(*args,**kwargs):
    if args[0]=='status':
        expiry=datetime.datetime.now(datetime.timezone.utc)+datetime.timedelta(days=60 if times else 1)
        return {'BackendState':'Running','Self':{'ID':ident,'OS':'linux','Tags':TAGS,'KeyExpiry':expiry.isoformat(),'TailscaleIPs':['100.64.1.1']}}
    if args[0]=='lock':return {'Enabled':False}
    if args[0]=='debug':return {'ControlURL':'https://controlplane.tailscale.com',**prefs}
    assert args[0]=='up' and '--reset' not in args and '--force-reauth' in args
    assert not any('tskey-client-' in value for value in args)
    times.append(True)
for prefs in ({},{'AdvertiseRoutes':['192.168.10.0/24'],'ExitNodeID':'','RunSSH':False,'ExitNodeIP':''}):
    try:
        run('--run')
        assert False
    except (ValueError, KeyError):pass
    assert not times
prefs={'AdvertiseRoutes':None,'ExitNodeID':'','RunSSH':False,'ExitNodeIP':''}
run('--check')
assert not times
ident='other'
try:
    run('--run')
    assert False
except ValueError: pass
assert not times
ident=NODE
run('--run')
assert len(times)==1 and not MARK.on
run('--run')
assert len(times)==1
# A failed apply cannot be repeated without manual review.
times.clear()
previous=call
def call(*args,**kwargs):
    if args[0]=='up':
        times.append(True)
        raise ValueError()
    return previous(*args,**kwargs)
for _ in range(2):
    try:
        run('--run')
        assert False
    except ValueError:pass
assert MARK.on and len(times)==1
`);
 assert.deepEqual(calls.map(c=>c.action),['list','authKeys']);await clean(page);
});
test('14.6 Tailnet Lock guide requires independent access and verifies only router status',async t=>{
 const app=await fixture(t,{width:320,role:'owner'}),{page,calls}=app;
 await connect(app,true);await page.click('#admin-tenant');await page.selectOption('#tenant-kind','tailLockView');await page.click('#tenant-load');
 await page.click('#lock-guide summary');await page.selectOption('#lock-operation','disable');
 assert.equal(await page.locator('#lock-steps input:visible').count(),1);
 assert.ok(await page.isDisabled('#lock-verify'));assert.equal(await page.locator('#lock-guide input:not([type=checkbox])').count(),0);
 for(const box of await page.locator('#lock-steps input').all())await box.check();
 await fits(page);await page.click('#lock-verify');
 await page.waitForFunction(()=>document.querySelector('#lock-guide [role=status]').textContent.includes('not confirmed'));
 assert.deepEqual(calls.map(c=>c.action),['list','tailLockView','tailLockView']);
 await page.selectOption('#lock-operation','recover');assert.ok(await page.isDisabled('#lock-verify'));
});
test('14.6 posture edits typed geographic, custom and version assertions without changing unknown rows',async t=>{
 const app=await fixture(t,{width:320,role:'owner'}),{page,calls}=app;
 const initial=["ip:country IN ['GB', 'US']","custom:score >= 70","custom:mdm == true","node:osVersion < '16.2'"];
 const policy=JSON.stringify({grants:[],postures:{'posture:managed':{assertions:initial},'posture:unknown':["partner:status == 'ignored'"]}});
 app.guard=async(body,r,send)=>{if(body.action==='cloudRead'){await send({mode:'database',policy,revision:'a'.repeat(32)});return true}return false};
 await connect(app,true);await page.click('#admin-cloud-policy');await page.click('#policy-posture');
 await page.selectOption('#posture-select','1');assert.ok(await page.isDisabled('#posture-plus'));
 await page.selectOption('#posture-select','0');assert.equal(await page.locator('#posture-extras [data-op]').count(),4);
 await page.click('#posture-plus');const created=page.locator('#posture-extras [data-attr]').last();
 await created.selectOption('ip:publicAddress');await page.locator('#posture-extras [data-op]').last().selectOption('NOT IN');
 const ip=page.locator('#posture-extras [data-val]').last();
 await ip.fill('192.0.2.0/33');await page.click('#posture-save');assert.ok(await page.isVisible('#posture-form'));
 await ip.fill('192.0.2.0/24, 2001:db8::/32');await page.check('#posture-badge');await fits(page);
 await page.click('#posture-save');await page.locator('#policy-source').waitFor();
 const parsed=JSON.parse(await page.inputValue('#policy-source')).postures;
 assert.deepEqual(parsed['posture:managed'].assertions,[...initial,"ip:publicAddress NOT IN ['192.0.2.0/24', '2001:db8::/32']"]);
 assert.deepEqual(parsed['posture:managed'].onFailure.showAlerts,['badge-in-console']);
 assert.deepEqual(parsed['posture:unknown'],["partner:status == 'ignored'"]);
 assert.deepEqual(calls.map(c=>c.action),['list','cloudRead']);
});
for(const rec of [true,false])test('14.6 local VPS installer checks collisions and keeps credentials out of host command · '+(rec?'recorder':'headscale'),async t=>{
 const app=await fixture(t,{width:320,role:'owner'}),{page,calls}=app;
 await page.click('#deployment-panel > summary');
 if(rec){await page.selectOption('#deploy-kind','ssh');await page.fill('#deploy-name','logs')}
 else await page.fill('#deploy-domain','customer.example.org');
 await page.click('#deploy-build');await page.click('#deploy-local summary');await fits(page);
 const program=await deploymentFile(page,'deploy-installer');
 assert.match(program,/sha256:[a-f0-9]{64}/);assert.doesNotMatch(program,/--privileged|\.rmtree|--reset|--remove-orphans/);
 localProgram(program,`
from unittest.mock import MagicMock
assert 'TS_AUTHKEY' not in CONFIG
assert SERVICE==${rec?'"recorder"':'"headscale"'}
calls=[]
occupied=True
def docker(*args,**kwargs):
    calls.append(args)
    if 'ps' in args:
        return 'existing' if occupied else ''
    return ''
os.path.lexists=lambda _:False
socket.socket=MagicMock()
try:
    preflight()
    assert False
except ValueError:pass
occupied=False
preflight()
assert all('up' not in args and 'stop' not in args for args in calls)
if SERVICE=='recorder':
    assert 'ports:' not in CONFIG
    getpass.getpass=lambda _:'tskey-auth-demotestonly'
    time.sleep=lambda _:None
    running=lambda _:None
    def confirm(*_):
        raise KeyboardInterrupt()
    def compose(*args,**kwargs):
        assert kwargs['env']['TS_AUTHKEY']==getpass.getpass('')
        assert not any('demotestonly' in arg for arg in args)
        return 'a'*64
    try:
        enroll()
        assert False
    except KeyboardInterrupt:pass
    assert ('stop','-t','10','a'*64) in calls
    assert 'TS_AUTHKEY' not in ENV
    # Loss of terminal while Compose is returning its one-shot ID.
    docker0=docker
    def docker(*args,**kwargs):
        if '--no-trunc' in args:
            assert args[-1].startswith('label=io.tailscalekeen.job=')
            return 'b'*64
        return docker0(*args,**kwargs)
    def compose(*args,**kwargs):
        assert '--label' in args
        raise KeyboardInterrupt()
    try:
        enroll()
        assert False
    except KeyboardInterrupt:pass
    assert ('stop','-t','10','b'*64) in calls
else:
    assert '127.0.0.1:' in CONFIG and 'customer.example.org' in CONFIG
    assert ('127.0.0.1', PORT) == socket.socket.return_value.__enter__.return_value.bind.call_args.args[0]
# Both installation paths must use the generated file, pull the pinned image,
# start only this service, check it twice and stop it if verification fails.
HOME=MagicMock()
FILE=MagicMock()
existing=MagicMock()
preflight=MagicMock()
confirm=MagicMock()
enroll=MagicMock()
compose=MagicMock()
inspect_service=MagicMock(return_value='f'*64)
time.sleep=lambda _: None
install()
assert preflight.call_count==2 and inspect_service.call_count==2
assert FILE.open.return_value.__enter__.return_value.write.call_args.args==(CONFIG,)
assert compose.call_args_list[0].args==('pull',SERVICE)
assert compose.call_args_list[-1].args[0]=='up' and '--wait' in compose.call_args_list[-1].args
assert enroll.call_count==int(SERVICE=='recorder')
inspect_service.side_effect=ValueError()
try:
    install()
    assert False
except ValueError:pass
assert compose.call_args_list[-1].args==('stop',SERVICE)
`);
 assert.deepEqual(calls,[]);await clean(page);
});
test('14.0 domain-only plan is local, rejects the current control server and leaves management explicit',async t=>{
 const app=await fixture(t,{role:'owner',width:320}),{page}=app;
 await page.click('#deployment-panel > summary');await page.fill('#deploy-domain','hs.example.org');
 await page.click('#deploy-build');assert.equal(await page.locator('#deploy-connect').count(),0);
 await page.fill('#deploy-domain','separate.example.org');await page.click('#deploy-build');
 assert.equal(await page.inputValue('#deploy-name'),'hs-separate');
 assert.equal(await page.inputValue('#deploy-address'),'https://separate.example.org');
 assert.ok(await page.isDisabled('#deploy-launch'));await fits(page);
 await page.click('#deploy-clear');await page.selectOption('#deploy-kind','manage');await page.fill('#deploy-domain','other.example.org');
 await page.click('#deploy-build');assert.equal(await page.locator('#deploy-check').count(),0);
 assert.equal(await page.inputValue('#deploy-name'),'');assert.deepEqual(app.calls,[]);
});

test('Subnet cleanup requires individual selection and a fresh review',async t=>{
 const app=await fixture(t,{width:320,lang:'ru',role:'owner'}),{page,data,calls}=app;
 data.devices[0].approved=['4.4.4.0/24','0.0.0.0/0'];
 app.guard=async(body,r,send)=>{
  if(body.action==='list')return false;
  if(body.action==='careView')await send({jobs:[]});
  else if(body.action==='carePreview')await send({kind:'cleanup',subnets:true,removed:['4.4.4.0/24'],id:'42',name:'router',expect:'checked'});
  else throw Error(body.action);
  return true;
 };
 await connect(app);
 await page.click('#admin-care');await page.click('#care-new');
 await page.locator('details:has(#care-subnet-id) > summary').last().click();
 await page.click('#care-subnet-preview');
 await page.waitForSelector('#care-route-review');
 assert.equal(calls.at(-1).careSubnets,true);assert.ok(await page.isDisabled('#care-route-review'));
 await page.check('[data-care-address="0"]');await page.click('#care-route-review');
 await page.waitForSelector('#care-arm');await fits(page);
 assert.deepEqual(calls.at(-1).careRoutes,['4.4.4.0/24']);
 assert.ok(await page.isDisabled('#care-arm'));
});
