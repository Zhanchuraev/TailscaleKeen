// TSK_CHROMIUM_CHANNEL=chrome node --test tests/file-queue-browser.cjs
const {before,after,test}=require('node:test');
const assert=require('node:assert/strict');
const path=require('node:path');
const {chromium}=require('playwright');

const web=path.resolve(__dirname,'../web');
const origin='http://queue.test';
const usb='a'.repeat(64);
let browser;
before(async()=>{browser=await chromium.launch({channel:process.env.TSK_CHROMIUM_CHANNEL})});
after(async()=>{await browser?.close()});

async function fixture(t,width=1200){
 const page=await browser.newPage({viewport:{width,height:820}});
 const errors=[];
 page.setDefaultTimeout(6000);
 page.on('pageerror',error=>errors.push(error.message));
 const state={
  revision:'1'.repeat(64),authenticated:true,hold:false,calls:[],
  targets:[{id:'51',name:'iPhone',ip:'100.64.0.51'},{id:'52',name:'Laptop',ip:'100.64.0.52'}],
  file:{name:'Новый & #1.txt',size:10}
 };
 t.after(async()=>{
  for(const call of state.calls)call.release();
  await page.context().close();
  assert.deepEqual(errors,[]);
 });
 await page.route('**/*',async route=>{
  const req=route.request(),url=new URL(req.url());
  if(url.origin!==origin)return route.abort();
  if(url.pathname==='/')return route.fulfill({path:path.join(web,'index.html')});
  if(url.pathname.startsWith('/static/'))return route.fulfill({path:path.join(web,url.pathname.slice(8))});
  const reply=(json,status=200)=>route.fulfill({json,status});
  switch(url.pathname){
   case '/api/session':return reply({configured:true,authenticated:state.authenticated,version:'1.34.0',user:'router',csrf:'fixture'});
   case '/api/dashboard':return reply({panel_version:'1.34.0',config:{port:8092},system:{},tailscale:{backend_state:'Running',online:true,version:'1.106.4',health:[],prefs:{},self:{},peers:[]},devices:{},jobs:[]});
   case '/api/logout':state.authenticated=false;return reply({});
   case '/api/update-notices':return reply({});
   case '/api/taildrive':return reply({ready:true,revision:state.revision,peers:state.targets,rules:[],suggest:{dav:9000},native:{reason:'permission'}});
   case '/api/taildrop':return reply({revision:state.revision,targets:state.targets,files:state.files||[state.file],limit:2**31});
   case '/api/share-usb-list':{
    const {path:folder}=req.postDataJSON();
    return reply({volumes:[{id:usb,name:'USB',base:''}],entries:folder?[]:[{name:'Media',dir:true,size:0}],path:folder});
   }
   case '/api/taildrop/forward':
   case '/api/taildrop/send':
   case '/api/taildrop/save':{
    let resolve;
    const promise=new Promise(done=>{resolve=done});
    const save=url.pathname.endsWith('/save');
    state.calls.push({method:req.method(),csrf:req.headers()['x-csrf-token'],path:url.pathname,query:Object.fromEntries(url.searchParams),data:save?req.postDataJSON():req.postData(),release:resolve});
    const error=state.hold?await promise:null;
    if(error?.scope)return reply(error,error.scope==='unavailable'?503:409);
    return error?reply({error},409):reply({ok:true});
   }
   default:return reply({},404);
  }
 });
 await page.goto(origin+'/?lang=en#files');
 await page.locator('#drop-list .drop-row').waitFor();
 const send=async(names,id='51')=>{
  await page.locator('#drop-file').setInputFiles(names.map(name=>({name,mimeType:'text/plain',buffer:Buffer.from(name)})));
  await page.locator('#drop-target').selectOption(id);
  await page.locator('#drop-send [type=submit]').click();
 };
 async function received(count){
  const deadline=Date.now()+5000;
  while(state.calls.length<count&&Date.now()<deadline)await new Promise(r=>setTimeout(r,20));
  assert.equal(state.calls.length,count);
 }
 return {page,state,send,received};
}

test('Two transfers at a time, original recipient, manual retry and removal of completed jobs',async t=>{
 const {page,state,send,received}=await fixture(t);
 state.hold=true;
 await send(['first','second','third','fourth']);
 await received(2);
 assert.equal(state.calls.length,2);
 assert.equal(await page.locator('[data-state=active] progress').count(),2);
 assert.equal(await page.locator('[data-state=waiting]').count(),2);
 await page.locator('[data-drop-job="4"] [data-cancel]').click();
 await page.locator('#drop-target').selectOption('52');
 state.calls.find(c=>c.query.name==='first').release('Delivery failed');
 await received(3);
 await page.locator('[data-state=error]').waitFor();
 assert.equal(state.calls[2].query.name,'third');
 await page.locator('nav a[data-page=overview]').click();
 await page.locator('.page-overview').waitFor();
 await page.locator('nav a[data-page=files]').click();
 await page.locator('#drop-list .drop-row').waitFor();
 assert.equal(await page.locator('#drop-target').inputValue(),'52');
 assert.equal(await page.locator('[data-state=cancelled]').count(),1);
 assert.equal(await page.locator('[data-state=error]').count(),1);
 assert.equal(state.calls.length,3);
 state.hold=false;
 state.calls.forEach(c=>c.release());
 await page.locator('[data-state=done]').nth(1).waitFor();
 await page.locator('[data-state=error] [data-retry]').click();
 await page.locator('[data-state=done]').nth(2).waitFor();
 assert.equal(state.calls.length,4);
 assert.equal(state.calls[3].query.name,'first');
 for(const c of state.calls){
  assert.equal(c.method,'POST');
  assert.equal(c.csrf,'fixture');
  assert.equal(c.query.target,'51');
  assert.equal(c.query.revision,state.revision);
  assert.equal(c.data,c.query.name);
 }
 await page.locator('#drop-clean').click();
 assert.equal(await page.locator('[data-drop-job]').count(),1);
 await page.locator('[data-remove]').click();
 assert.equal(await page.locator('#drop-queue').isHidden(),true);
});

test('Cancellation releases a slot and names differing only in case are serialized',async t=>{
 const {page,state,send,received}=await fixture(t,320);
 state.hold=true;
 await send(['A','a','B']);
 await received(2);
 assert.deepEqual(state.calls.map(c=>c.query.name).sort(),['A','B']);
 await page.locator('[data-drop-job="1"] [data-cancel]').click();
 await received(3);
 assert.equal(state.calls[2].query.name,'a');
 await page.locator('[data-state=cancelled]').waitFor();
 assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 state.calls.forEach(c=>c.release());
 await page.locator('[data-state=done]').nth(1).waitFor();
 assert.equal(await page.locator('[data-state=cancelled]').count(),1);
});

test('A transient profile lookup failure keeps active transfers and pauses queued files until manual resume',async t=>{
 const {page,state,send,received}=await fixture(t,320);
 const rev=state.revision;
 state.hold=true;
 await send(['first','second','third']);
 await received(2);
 state.revision='';
 await page.locator('#drop-refresh').click();
 await page.getByText('Could not verify the Tailscale profile.',{exact:false}).waitFor();
 assert.equal(await page.locator('[data-state=active]').count(),2);
 assert.equal(await page.locator('[data-drop-job]').count(),3);
 const resume=page.locator('[data-state=paused] [data-retry]');
 assert.equal(await resume.isDisabled(),true);
 assert.equal(await page.locator('#drop-target').isDisabled(),true);
 assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 state.calls.forEach(c=>c.release());
 await page.locator('[data-state=done]').nth(1).waitFor();
 assert.equal(state.calls.length,2);
 state.revision=rev;
 state.hold=false;
 await page.locator('#drop-refresh').click();
 await page.getByText('Profile verified.',{exact:false}).waitFor();
 assert.equal(await resume.isEnabled(),true);
 assert.equal(state.calls.length,2);
 await page.locator('#drop-target').selectOption('52');
 await resume.click();
 await page.locator('[data-state=done]').nth(2).waitFor();
 await received(3);
 assert.equal(state.calls[2].query.target,'51');
 assert.equal(state.calls[2].query.revision,rev);
 assert.equal(state.calls[2].data,'third');
});

test('Unavailable scope during upload holds the original jobs until a verified profile change clears them',async t=>{
 const {page,state,send,received}=await fixture(t);
 state.hold=true;
 await send(['first','second','third']);
 await received(2);
 state.calls[0].release({scope:'unavailable',error:'Check the profile'});
 await page.locator('[data-state=paused]').nth(1).waitFor();
 state.calls[1].release();
 await page.locator('[data-state=done]').waitFor();
 assert.equal(state.calls.length,2);
 state.revision='broken';
 await page.locator('#drop-refresh').click();
 await page.getByText('Could not verify the Tailscale profile.',{exact:false}).waitFor();
 assert.equal(await page.locator('[data-state=paused]').count(),2);
 state.revision='2'.repeat(64);
 await page.locator('#drop-refresh').click();
 await page.locator('#drop-queue').waitFor({state:'hidden'});
 assert.equal(await page.locator('#drop-target').inputValue(),'');
 assert.equal(state.calls.length,2);
});

test('A delayed listing cannot override a newer failure or restart a paused transfer',async t=>{
 const {page,state,send,received}=await fixture(t);
 state.hold=true;
 await send(['first','second','third']);
 await received(2);
 let release;
 const delayed=new Promise(resolve=>{release=resolve});
 await page.route('**/api/taildrop',async route=>{
  await delayed;
  return route.fulfill({json:{revision:state.revision,targets:state.targets,files:[state.file]}});
 },{times:1});
 await Promise.all([page.waitForRequest('**/api/taildrop'),page.click('#drop-refresh')]);
 state.calls[0].release({scope:'unavailable',error:'Try later'});
 await page.locator('[data-state=paused]').nth(1).waitFor();
 release();
 await page.getByText('Could not verify the Tailscale profile.',{exact:false}).waitFor();
 assert.equal(await page.locator('[data-state=paused] [data-retry]:disabled').count(),2);
 assert.equal(state.calls.length,2);
 state.revision='8'.repeat(64);
 state.calls[1].release({scope:'changed',error:'Other network'});
 await page.locator('#drop-queue').waitFor({state:'hidden'});
 await page.getByText('The Tailscale profile changed.',{exact:false}).waitFor();
 assert.equal(state.calls.length,2);
});

test('Logout and a changed profile never carry over queued files',async t=>{
 const {page,state,send,received}=await fixture(t);
 state.hold=true;
 await send(['first','second','third']);
 await received(2);
 state.revision='2'.repeat(64);
 await page.locator('#drop-refresh').click();
 await page.locator('#drop-queue').waitFor({state:'hidden'});
 assert.equal(await page.locator('#drop-target').inputValue(),'');
 assert.equal(await page.locator('[data-drop-job]').count(),0);
 state.calls.forEach(c=>c.release());
 state.revision='';
 await page.locator('#drop-refresh').click();
 await page.getByText('Could not verify the Tailscale profile.',{exact:false}).waitFor();
 assert.equal(await page.locator('#drop-target').isDisabled(),true);
 state.revision='3'.repeat(64);
 await page.locator('#drop-refresh').click();
 await page.locator('[data-forward]').waitFor();
 await send(['fourth','fifth','sixth']);
 await received(4);
 await page.evaluate(()=>document.querySelector('#logout').onclick());
 await page.locator('#drop-send').waitFor({state:'detached'});
 state.calls.forEach(c=>c.release());
 state.authenticated=true;
 await page.evaluate(()=>boot());
 await page.locator('#drop-list .drop-row').waitFor();
 assert.equal(state.calls.length,4);
 assert.equal(await page.locator('[data-drop-job]').count(),0);
});

test('USB copies use an explicit folder, file size and profile without downloading the file',async t=>{
 const {page,state}=await fixture(t,320);
 await page.locator('[data-save-usb]').click();
 await page.locator('[data-usb-item="0"]').click();
 const choose=page.locator('[data-usb=choose]');
 await choose.waitFor();
 assert.equal(await page.locator('[data-save]').isDisabled(),true);
 assert.equal(state.calls.length,0);
 await choose.click();
 assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 await page.locator('#drop-usb [data-save]').click();
 await page.locator('[data-state=done]').waitFor();
 assert.equal(state.calls.length,1);
 const call=state.calls[0];
 assert.equal(call.path,'/api/taildrop/save');
 assert.equal(call.csrf,'fixture');
 assert.deepEqual(call.data,{...state.file,revision:state.revision,volume:usb,path:'Media'});
 assert.equal(await page.locator('#drop-list .drop-row').count(),1);
 await page.locator('[data-forward]').click();
 await page.locator('#drop-target').selectOption('52');
 await page.locator('#drop-send [type=submit]').click();
 await page.locator('[data-state=done]').nth(1).waitFor();
 assert.equal(state.calls[1].path,'/api/taildrop/forward');
 assert.equal(state.calls[1].query.revision,state.revision);
 assert.equal(state.calls[1].query.target,'52');
});

test('Upload progress is separate from recipient confirmation and a stale profile stops the queue',async t=>{
 const {page,state,send,received}=await fixture(t);
 state.hold=true;
 // Mock uploads are too short for a reliable intermediate progress event.
 await page.evaluate(()=>{
  const start=XMLHttpRequest.prototype.send;
  XMLHttpRequest.prototype.send=function(body){
   if(body instanceof File&&body.name==='one')window.firstUpload=this.upload;
   return start.call(this,body);
  };
 });
 await send(['one','two','three']);
 await received(2);
 await page.evaluate(()=>window.firstUpload.dispatchEvent(new ProgressEvent('progress',{lengthComputable:true,loaded:1,total:3})));
 const first=page.locator('[data-drop-job="1"]');
 assert.match(await first.locator('[data-progress]').textContent(),/33% · .*\/s/);
 await page.evaluate(()=>window.firstUpload.dispatchEvent(new ProgressEvent('load')));
 assert.equal(await first.locator('progress').getAttribute('value'),null);
 assert.match(await first.locator('[data-progress]').textContent(),/Waiting for the recipient/);
 assert.equal(await first.getAttribute('data-state'),'active');
 state.revision='4'.repeat(64);
 state.calls[0].release('Профиль Tailscale изменился. Обновите список файлов и заново выберите получателя.');
 await page.locator('#drop-queue').waitFor({state:'hidden'});
 await page.locator('#drop-result.error').waitFor();
 state.calls[1].release();
 assert.equal(await page.locator('#drop-target').inputValue(),'');
 assert.equal(state.calls.length,2);
});

test('USB writes run one by one while the other slot can send a file',async t=>{
 const {page,state,send,received}=await fixture(t);
 state.files=[state.file,{name:'another.txt',size:4}];
 state.hold=true;
 await page.locator('#drop-refresh').click();
 await page.locator('[data-save-usb]').nth(1).waitFor();
 for(let i=0;i<2;i++){
  await page.locator('[data-save-usb]').nth(i).click();
  await page.locator('[data-usb-item="0"]').click();
  await page.locator('[data-usb=choose]').click();
  await page.locator('#drop-usb [data-save]').click();
 }
 await received(1);
 assert.equal(await page.locator('[data-state=waiting]').count(),1);
 await send(['next']);
 await received(2);
 assert.equal(state.calls[1].path,'/api/taildrop/send');
 state.calls[0].release();
 await received(3);
 assert.equal(state.calls[2].data.name,'another.txt');
 state.calls.forEach(c=>c.release());
 await page.locator('[data-state=done]').nth(2).waitFor();
});

test('Leaving an edited drive rule asks before discarding and keeps the Taildrop queue',async t=>{
 const {page,state,send,received}=await fixture(t);
 state.hold=true;
 await send(['keep.txt']);
 await received(1);
 await page.getByRole('button',{name:'Network drive',exact:true}).click();
 await page.locator('[data-drive=new]').click();
 const title=page.locator('#drive-edit input[name=title]');
 await title.fill('Draft folder');
 const drop=page.locator('[data-file-tab=taildrop]');
 page.once('dialog',dialog=>dialog.dismiss());
 await drop.click();
 assert.equal(await title.inputValue(),'Draft folder');
 page.once('dialog',dialog=>dialog.accept());
 await drop.click();
 await page.locator('[data-state=active]').waitFor();
 assert.equal(await page.evaluate(()=>settingsEditors.has('files')),false);
 state.calls[0].release();
 await page.locator('[data-state=done]').waitFor();
 assert.equal(state.calls.length,1);
});
