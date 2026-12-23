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

async function fixture(t,{width=1280,origin='http://127.0.0.1:18092',lang='en',server='https://hs.example.org',saving=false}={}){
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
  if(p==='/api/session')return send({authenticated:app.signedIn,configured:true,version:'1.26.0',csrf:'csrf-fixture'});
  if(p==='/api/dashboard')return send({panel_version:'1.26.0',config:{},system:{},jobs:[],devices:{},tailscale:{online:true,
   backend_state:'Running',prefs:{ControlURL:app.server},version:'1.106.6',self:{ID:'42',HostName:'local-router'},health:[],peers:[]}});
  if(p==='/api/logout'){app.signedIn=false;return send({})}
  if(p==='/api/admin'){
   const body=req.postDataJSON();
   assert.equal(req.method(),'POST');
   assert.equal(req.headers()['x-csrf-token'],'csrf-fixture');
   if(Object.hasOwn(body,'savedToken')){
    assert.equal(saving,true);
    assert.equal(body.savedToken,wrapped);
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
