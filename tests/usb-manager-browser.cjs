'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {fixture,capture}=require('./serve-browser.cjs');
const volume='a'.repeat(64), revision='b'.repeat(64);
const drive={id:volume,name:'Archive & Co.',base:''};
const folder={name:'Документы',dir:true,size:0,stamp:'c'.repeat(64)};
const file={name:'Notes #1 <em>&.txt',dir:false,size:12,modified:1777777777,stamp:'d'.repeat(64)};
const fm=key=>'#usb-manager [data-fm='+key+']';
const submit='#usb-manager dialog button[type=submit]';

test('USB upload · reselect the same file after reopening and upload only verified suffix',async t=>{
 const {page}=await open(t);
 const sent=[],offset=2**20,buffer=Buffer.alloc(offset+59,27);
 const original={name:'one.bin',mimeType:'application/octet-stream',buffer};
 const token=require('node:crypto').createHash('sha256').update(buffer).digest('hex');
 await page.route('**/api/usb-upload?*',r=>{
  const req=r.request(),hdr=req.headers();
  assert.ok(!req.url().includes(token));
  assert.equal(hdr['x-usb-transfer'],token);
  assert.equal(hdr['x-usb-persist'],'sha256');
  sent.push([hdr['x-usb-offset'],req.postDataBuffer()?.length]);
  if(sent.length===1)return r.abort();
  return r.fulfill({json:{ok:true}});
 });
 await page.route('**/api/usb-manager',r=>{
  const q=r.request().postDataJSON();
  if(q.action==='trash-list')return r.fulfill({json:{entries:[],partials:[{id:'cp',stamp:revision,name:original.name,size:offset,total:buffer.length,offset,kind:'browser',partial:true}]}});
  if(q.action!=='upload-state')return r.fallback();
  assert.equal(q.persist,true);
  assert.equal(q.id,'cp');
  assert.equal(q.stamp,revision);
  if(q.token!==token)return r.fulfill({status:409,json:{error:'usb_upload_mismatch'}});
  return r.fulfill({json:{offset}});
 });
 await page.setInputFiles(fm('file'),original);
 await page.check(fm('upload-keep'));
 await page.check(fm('upload-persist'));
 assert(!await page.isChecked(fm('upload-keep')));
 await page.click(submit);
 await page.waitForSelector(fm('status'));
 assert.deepEqual(sent,[['0',buffer.length]]);
 assert(!JSON.stringify(await page.context().storageState()).includes(token));
 await page.reload();
 await page.click('[data-file-tab=usb]');
 await page.click(fm('bin'));
 await page.setInputFiles(fm('resume-file'),{...original,buffer:Buffer.alloc(buffer.length,26)});
 await page.click(fm('resume-partial'));
 await page.locator('#usb-manager dialog [role=alert]').filter({hasText:'SHA-256'}).waitFor();
 assert.equal(sent.length,1);
 await page.setInputFiles(fm('resume-file'),original);
 await page.click(fm('resume-partial'));
 await page.waitForSelector(fm('status'));
 assert.deepEqual(sent,[['0',buffer.length],[String(offset),59]]);
});

test('USB saved queue · opt in, inspect missing destinations, confirm original URL, forget selected only',async t=>{
 const {page,s}=await open(t);
 const url='https://example.net/data.zip?key=example';
 const items=[{id:'item',kind:'https',path:'',volume,label:drive.name,name:'data.zip',restart:true},
  {id:'missing',kind:'archive',volume,path:'old',name:'old.zip',blocked:'disk'}];
 await page.route('**/api/usb-manager',r=>{
  const q=r.request().postDataJSON();
  if(q.action==='queue-list')return r.fulfill({json:{revision,items}});
  if(q.action==='list')return r.fallback();
  s.writes.push(q);
  if(q.action==='queue-forget'){items.pop();return r.fulfill({json:{ok:true}})}
  return r.fulfill({json:{id:'result',kind:'https',phase:'done',total:12,received:12}});
 });
 await page.click(fm('fetch-url'));
 await page.fill(fm('url'),url);
 await page.check(fm('save-queue'));
 await page.check(fm('restart'));
 await page.click(submit);
 await page.waitForSelector(fm('clear'));
 assert.deepEqual(s.writes,[{action:'fetch',volume,path:'',name:'data.zip',confirm:true,url,restart:true,save_queue:true}]);
 await page.click(fm('queue-recover'));
 await page.locator(fm('queue-select')).last().check();
 assert(await page.isDisabled(fm('queue-run')));
 assert.match(await page.textContent('#usb-manager dialog'),/Reconnect/);
 page.once('dialog',d=>d.accept());
 await page.click(fm('queue-forget'));
 await page.waitForFunction(sel=>document.querySelectorAll(sel).length===1,fm('queue-select'));
 assert.deepEqual(s.writes[1],{action:'queue-forget',ids:['missing'],revision,confirm:true});
 await page.check(fm('queue-select'));
 assert(await page.isDisabled(fm('queue-run')));
 await page.fill(fm('queue-url'),url);
 page.once('dialog',d=>d.dismiss());
 await page.click(fm('queue-run'));
 assert.equal(s.writes.length,2);
 page.once('dialog',d=>d.accept());
 await page.click(fm('queue-run'));
 await page.waitForSelector('#usb-manager dialog',{state:'hidden'});
 assert.deepEqual(s.writes[2],{action:'queue-run',ids:['item'],revision,confirm:true,urls:{item:url}});
 assert(!JSON.stringify(await page.context().storageState()).includes(url));
});

test('USB зеркало · только вложенная папка, полный просмотр и подтверждение удаления',async t=>{
 const {page,s}=await open(t,'ru');
 const source='router1',realm='b'.repeat(64);
 await page.route('**/api/fleet',r=>r.fulfill({json:{ready:true,realm,self:{id:'self'},peers:[{id:source,name:'Remote',status:'ready',online:true,extras:{files:true}}]}}));
 await page.route('**/api/fleet-extra',r=>{
  const q=r.request().postDataJSON();
  return r.fulfill({json:{volumes:[drive],path:q.params.path,directory_stamp:folder.stamp,entries:q.params.path?[]:[folder]}});
 });
 await page.route('**/api/usb-manager',r=>{
  const q=r.request().postDataJSON();
  if(q.action==='mirror-preview'){
   assert.deepEqual(q,{action:'mirror-preview',path:folder.name,volume,stamp:folder.stamp,source:{realm,peer:source,path:folder.name,volume}});
   return r.fulfill({json:{id:'review',bytes:8,changes:[{op:'add',name:'<em>new',size:4},{op:'delete',name:'extra',old:1},{op:'replace',name:'changed',size:4,old:6}],removed:1}});
  }
  if(q.action!=='mirror-apply')return r.fallback();
  s.writes.push(q);
  return r.fulfill({json:{id:'run',kind:'mirror',phase:'done',total:8,received:8}});
 });
 const browse=async()=>{
  await page.click(fm('fetch-peer'));await page.selectOption(fm('router'),source);
  await page.click(fm('peer-drive'));await page.click(fm('peer-file'));
  await page.waitForSelector(fm('plan-source'));
 };
 await browse();
 assert(!await page.isVisible(fm('mirror-preview')));
 await page.click(fm('cancel'));
 await page.click(fm('open'));await page.waitForSelector(fm('up'));
 await browse();
 await page.click(fm('mirror-preview'));
 await page.waitForSelector(fm('mirror-deletions'));
 const review=await page.textContent(fm('review-rows'));
 for(const text of ['<em>new','extra','changed','Удалить','Заменить','Добавить'])assert(review.includes(text));
 assert.equal(await page.locator('#usb-manager dialog em').count(),0);
 assert(await page.isDisabled(fm('mirror-apply')));
 await page.check(fm('mirror-deletions'));
 page.once('dialog',d=>d.dismiss());
 await page.click(fm('mirror-apply'));
 assert.deepEqual(s.writes,[]);
 page.once('dialog',d=>d.accept());
 await page.click(fm('mirror-apply'));
 await page.waitForSelector(fm('clear'));
 assert.deepEqual(s.writes,[{action:'mirror-apply',path:folder.name,volume,id:'review',removed:1,confirm:true}]);
});

test('USB encrypted archive can be restored locally without a schedule',async t=>{
 const name='tsk-usb-'+'a'.repeat(32)+'.tskf';
 const {page,s}=await open(t,'ru',{files:[{...file,name}]});
 await page.route('**/api/usb-manager',async r=>{
  const q=r.request().postDataJSON();
  if(q.action!=='restore-tskf')return r.fallback();
  assert.equal(r.request().headers()['x-csrf-token'],'test');
  s.writes.push(q);
  return r.fulfill({json:{id:'import',kind:q.action,phase:'done',queued:0,total:-1}});
 });
 await page.click(fm('more'));await page.click(fm('restore-tskf'));
 assert.equal(await page.inputValue(fm('name')),'Restore-aaaaaaaa');
 await page.fill(fm('archive-pass'),'test only passphrase');
 await page.click(submit);await page.waitForSelector(fm('clear'));
 assert.deepEqual(s.writes,[{action:'restore-tskf',volume,path:name,stamp:file.stamp,name:'Restore-aaaaaaaa',passphrase:'test only passphrase',confirm:true}]);
 assert(!JSON.stringify(await page.context().storageState()).includes('test only passphrase'));
});
async function open(t,lang='en',options={}){
 const {page}=await fixture(t,lang,{},options.role);
 const s={volumes:[drive],files:[folder,file],reads:[],writes:[],targets:[{name:'Phone',ip:'100.64.1.5',id:'p1'}],...options};
 await page.route('**/api/taildrop',route=>route.fulfill({json:{revision,targets:s.targets,files:[]}}));
 await page.route('**/api/usb-manager',async route=>{
  const req=route.request(),q=req.postDataJSON();
  assert.equal(req.method(),'POST');
  assert.equal(req.headers()['x-csrf-token'],'test');
  if(q.action==='list'){
   s.reads.push(q);
   if(s.hold){const wait=s.hold;s.hold=null;await wait}
   if(s.fail)return route.fulfill({status:409,json:{error:'usb_changed'}});
   const path=q.path||s.volumes.find(v=>v.id===q.volume)?.base||'';
   return route.fulfill({json:{volumes:s.volumes,path,entries:!q.volume?[]:q.offset?[file]:path?[]:s.files,
    offset:q.offset||0,setup:!!s.setup,truncated:!!s.more&&!q.offset,free:2**30,next:128}});
  }
  s.writes.push(q);
  if(s.unknown)return route.abort();
  if(s.error)return route.fulfill({status:409,json:{error:s.error}});
  if(q.action==='mkdir')s.files.push({name:q.name,dir:true,stamp:'z'.repeat(64)});
  if(q.action==='move')s.files=s.files.flatMap(r=>r.name!==q.path?[r]:q.destination.includes('/')?[]:[{...r,name:q.destination}]);
  return route.fulfill({json:{ok:true}});
 });
 if(options.deepLink)await page.goto(new URL('/?lang='+lang+'&tab=usb#files',page.url()).href);
 else{
  await page.evaluate(()=>location.hash='files');
  await page.click('[data-file-tab=usb]');
 }
 if(!options.hold)await page.waitForSelector(fm('volume'));
 return {page,s};
}
for(const lang of ['ru','en'])test('USB manager · '+lang+' · drive, safe names, navigation and narrow widths',async t=>{
 const {page,s}=await open(t,lang);
 assert.equal(await page.textContent('#fm-title'),lang==='ru'?'Файловый менеджер':'File manager');
 assert.equal(await page.locator('#usb-manager em').count(),0);
 assert.match(await page.textContent('#usb-manager'),/Notes #1 <em>&.txt/);
 const url=new URL(await page.getAttribute(fm('download'),'href'),page.url());
 assert.equal(url.pathname,'/api/usb-download');
 assert.deepEqual(Object.fromEntries(url.searchParams),{volume,path:file.name,stamp:file.stamp});
 const fits=async()=>assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth&&!Array.from(document.querySelectorAll('#usb-manager dialog[open]')).some(e=>e.scrollWidth>e.clientWidth)),true);
 for(const width of [320,390,1024,1440]){
  await page.setViewportSize({width,height:820});
  await page.evaluate(w=>document.documentElement.dataset.theme=w<420?'dark':'light',width);
  await fits();
  if(width===390||width===1440)await capture(page,'usb-'+lang+'-'+width);
  await page.locator(fm('more')).last().click();
  await fits();
  await page.click(fm('rename'));
  await fits();
  await page.keyboard.press('Escape');
 }
 await page.click(fm('open'));
 await page.waitForSelector(fm('up'));
 assert.equal(s.reads.at(-1).path,folder.name);
 await page.click(fm('up'));
 await page.waitForSelector(fm('download'));
 assert.equal(s.reads.at(-1).path,'');
 assert.deepEqual(s.writes,[]);
});

test('USB manager creates a folder, moves a stamped item and never writes when cancelled',async t=>{
 const {page,s}=await open(t);
 await page.click(fm('mkdir'));
 await page.fill(fm('name'),'../bad');
 await page.click(submit);
 assert.match(await page.textContent('#usb-manager [role=alert]'),/Check the name/);
 await page.click(fm('cancel'));
 assert.equal(s.writes.length,0);
 await page.click(fm('mkdir'));
 await page.fill(fm('name'),'Work');
 await page.locator(submit).evaluate(b=>{b.click();b.click()});
 await page.getByRole('button',{name:'Work',exact:true}).waitFor();
 assert.deepEqual(s.writes,[{action:'mkdir',volume,path:'',name:'Work'}]);
 await page.locator(fm('more')).nth(1).click();
 await page.click(fm('move'));
 await page.locator(fm('folder')).first().waitFor();
 assert.ok(await page.isDisabled(submit));
 await page.locator(fm('folder')).first().click();
 await page.click(submit);
 await page.waitForSelector(fm('download'),{state:'detached'});
 assert.deepEqual(s.writes[1],{action:'move',volume,path:file.name,stamp:file.stamp,destination:folder.name+'/'+file.name});
 assert.equal(s.writes.length,2);
});
test('USB manager prevents overwrite, preserves the rename and requires a fresh listing after stale metadata',async t=>{
 const {page,s}=await open(t,'en',{error:'usb_exists'});
 await page.locator(fm('more')).last().click();
 await page.click(fm('rename'));
 await page.fill(fm('name'),'draft.txt');
 await page.click(submit);
 await page.waitForSelector('#usb-manager [role=alert]:not(:empty)');
 assert.match(await page.textContent('#usb-manager [role=alert]'),/name is in use/);
 assert.equal(await page.inputValue(fm('name')),'draft.txt');
 s.error='usb_changed';
 await page.click(submit);
 await page.waitForSelector(fm('status'));
 assert.match(await page.textContent(fm('status')),/folder changed/);
 assert.equal(s.writes.length,2);
 await page.waitForSelector(fm('download'));
 assert.deepEqual(s.writes[0],{action:'move',volume,path:file.name,stamp:file.stamp,destination:'draft.txt'});
});
test('USB manager sends the selected USB file directly to the chosen Taildrop peer',async t=>{
 const {page,s}=await open(t);
 await page.locator(fm('more')).last().click();
 await page.click(fm('send'));
 assert.ok(await page.isDisabled(submit));
 await page.selectOption(fm('target'),'p1');
 await page.click(submit);
 await page.waitForSelector(fm('status'));
 assert.match(await page.textContent(fm('status')),/File sent via Taildrop/);
 assert.deepEqual(s.writes,[{action:'send',volume,path:file.name,stamp:file.stamp,target:'p1',revision}]);
});
test('USB manager streams raw upload with CSRF only after confirmation',async t=>{
 const {page}=await open(t);
 const sent=[];
 let release;
 const uploading=new Promise(resolve=>{release=resolve});
 await page.route('**/api/usb-upload?*',async route=>{
  const req=route.request();
  sent.push({fields:Object.fromEntries(new URL(req.url()).searchParams),csrf:req.headers()['x-csrf-token'],type:req.headers()['content-type'],bytes:req.postDataBuffer()?.toString()});
  await uploading;
  return route.fulfill({json:{ok:true}});
 });
 const upload={name:'test # 1.txt',mimeType:'text/plain',buffer:Buffer.from('abc')};
 await page.setInputFiles(fm('file'),upload);
 await page.click(fm('cancel'));
 assert.deepEqual(sent,[]);
 await page.setInputFiles(fm('file'),upload);
 const req=page.waitForRequest(r=>r.url().includes('/api/usb-upload?'));
 await page.click(submit);
 await req;
 await page.waitForSelector(fm('pending'));
 assert.ok(await page.isDisabled(submit));
 release();
 await page.waitForSelector(fm('status'));
 assert.deepEqual(sent,[{fields:{volume,path:'',name:upload.name,size:'3'},csrf:'test',type:'application/octet-stream',bytes:'abc'}]);
});
for(const isFolder of [false,true])test('USB manager opens a public '+(isFolder?'folder':'file')+' draft without posting it',async t=>{
 const {page,s}=await open(t);
 const methods=[];
 await page.route('**/api/public-links',route=>{
  methods.push(route.request().method());
  return route.fulfill({json:{links:[],peers:[],lan:[],revision:'r',suggest:18100}});
 });
 await page.route('**/api/share-usb-list',route=>{
  const data=route.request().postDataJSON();
  return route.fulfill({json:{volumes:[drive],path:data.path,entries:data.path?[]:[file,folder]}});
 });
 await page.locator(fm('publish')).nth(isFolder?0:1).click();
 await page.waitForSelector('#public-links [data-usb=selected]');
 assert.equal(await page.inputValue('#public-links [name=kind]'),isFolder?'folder':'file');
 assert.ok((await page.textContent('#public-links [data-usb=selected]')).endsWith(isFolder?folder.name:file.name));
 assert.deepEqual(methods,['GET']);
 assert.deepEqual(s.writes,[]);
});
test('USB manager empty list, paginated results, disconnected drive and lost acknowledgement',async t=>{
 const {page,s}=await open(t,'en',{volumes:[]});
 assert.ok(await page.isDisabled(fm('volume')));
 assert.equal(await page.locator(fm('upload')).count(),0);
 s.volumes=[drive];s.more=true;
 await page.click(fm('reload'));
 await page.click(fm('next'));
 await page.waitForSelector(fm('previous'));
 assert.equal(s.reads.at(-1).offset,128);
 s.fail=true;
 await page.click(fm('reload'));
 await page.waitForSelector(fm('drives'));
 assert.equal(await page.locator(fm('download')).count(),0);
 s.fail=false;s.unknown=true;
 await page.click(fm('drives'));
 await page.click(fm('mkdir'));
 await page.fill(fm('name'),'Folder');
 await page.click(submit);
 await page.waitForSelector(fm('status'));
 assert.match(await page.textContent(fm('status')),/Result unknown/);
 await page.waitForSelector(fm('volume'));
 assert.equal(s.writes.length,1);
});
test('USB manager discards late results after changing file tabs',async t=>{
 let release;
 const hold=new Promise(resolve=>{release=resolve});
 const {page,s}=await open(t,'en',{hold});
 await page.click('[data-file-tab=taildrop]');
 release();
 await page.waitForSelector('#drop-refresh');
 assert.equal(await page.locator('#usb-manager').count(),0);
 assert.deepEqual(s.writes,[]);
});

test('USB manager prepares a restricted Entware folder only after confirmation',async t=>{
 const {page,s}=await open(t,'en',{volumes:[{...drive,base:'share/tsk-public'}],setup:true});
 const calls=[];
 await page.route('**/api/share-usb-prepare',route=>{
  s.setup=false;
  calls.push(route.request().postDataJSON());
  return route.fulfill({json:{ok:true}});
 });
 await page.click(fm('prepare'));
 await page.click(fm('cancel'));
 assert.deepEqual(calls,[]);
 await page.click(fm('prepare'));
 await page.click(submit);
 await page.waitForSelector(fm('upload'));
 assert.deepEqual(calls,[{volume,confirm:true}]);
 assert.equal(await page.locator(fm('up')).count(),0);
 assert.equal(s.writes.length,0);
});
test('USB manager no eligible recipient means no Taildrop request can be submitted',async t=>{
 const {page,s}=await open(t,'en',{targets:[]});
 await page.locator(fm('more')).last().click();
 await page.click(fm('send'));
 await page.waitForSelector('#usb-manager [role=alert]:not(:empty)');
 assert.ok(await page.isDisabled(fm('target')));
 assert.ok(await page.isDisabled(submit));
 assert.equal(s.writes.length,0);
});
for(const lang of ['ru','en'])test('USB HTTPS and peer pull · '+lang,async t=>{
 const {page,s}=await open(t,lang);
 await page.setViewportSize({width:320,height:780});
 await page.click(fm('fetch-url'));
 const raw='https://example.org/export.zip?ticket=only-once';
 await page.fill(fm('url'),raw);
 assert.equal(await page.inputValue(fm('name')),'export.zip');
 const fits=async()=>assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth&&document.querySelector('#usb-manager dialog').scrollWidth<=document.querySelector('#usb-manager dialog').clientWidth));
 await fits();
 await page.click(fm('cancel'));
 assert.deepEqual(s.writes,[]);
 const job={id:'a'.repeat(32),phase:'running',received:32,total:50,resumable:true};
 await page.route('**/api/usb-manager',async r=>{
  const q=r.request().postDataJSON();
  if(!q.action.startsWith('fetch'))return r.fallback();
  assert.equal(r.request().headers()['x-csrf-token'],'test');
  s.writes.push(q);
  if(q.action==='fetch-pause')job.phase='paused';
  if(q.action==='fetch-resume')job.phase='running';
  if(q.action==='fetch-stop')job.phase='stopped';
  return r.fulfill({json:job});
 });
 await page.click(fm('fetch-url'));await page.fill(fm('url'),raw);
 await page.locator(submit).evaluate(b=>{b.click();b.click()});
 await page.waitForSelector(fm('pause'));
 assert.deepEqual(s.writes,[{action:'fetch',confirm:true,name:'export.zip',url:raw,volume,path:''}]);
 await page.click(fm('pause')); await page.click(fm('resume'));
 page.once('dialog',d=>d.accept());
 await page.click(fm('stop'));await page.click(fm('clear'));
 assert.equal(s.writes.filter(q=>q.url).length,1);
 assert.ok(!await page.evaluate(()=>JSON.stringify(localStorage).includes('only-once')||document.body.innerText.includes('only-once')));
 const realm='e'.repeat(64),source='remote1';
 await page.route('**/api/fleet',r=>r.fulfill({json:{realm,ready:true,self:{id:'local'},peers:[
  {id:source,name:'NAS',ip:'100.64.0.2',status:'ready',online:true,extras:{files:true}},
  {id:'hidden',name:'Private',status:'ready',online:true,extras:{}}
 ]}}));
 await page.route('**/api/fleet-extra',r=>{
  const q=r.request().postDataJSON();
  assert.equal(q.realm,realm);assert.equal(q.kind,'files');assert.equal(q.source,source);
  assert.equal(q.params.action,'list');
  return r.fulfill({json:{volumes:[drive],path:'',entries:q.params.volume?[file]:[]}});
 });
 await page.click(fm('fetch-peer'));
 await page.waitForFunction(()=>document.querySelector('[data-fm=router]').options.length===2);
 await page.selectOption(fm('router'),source);
 await page.click(fm('peer-drive'));await page.click(fm('peer-file'));
 await fits();
 assert.equal(await page.inputValue(fm('name')),file.name);
 await page.click(submit);
 await page.waitForSelector('#usb-manager dialog',{state:'hidden'});
 assert.deepEqual(s.writes.at(-1),{action:'fetch',confirm:true,name:file.name,volume,path:'',peer:{source,realm,volume,path:file.name,stamp:file.stamp,size:file.size}});
});

test('USB manager · ZIP, local trash and explicit purge confirmation',async t=>{
 const {page,s}=await open(t,'ru',{files:[folder,{...file,name:'Данные.zip'}]});
 await page.setViewportSize({width:320,height:780});
 await page.route('**/api/usb-manager',async r=>{
  const q=r.request().postDataJSON();
  if(!['archive','extract','trash-list','restore','purge','trash'].includes(q.action))return r.fallback();
  assert.equal(r.request().headers()['x-csrf-token'],'test');
  s.writes.push(q);
  if(q.action==='trash-list')return r.fulfill({json:{entries:[{...file,id:'trash-id'}]}});
  if(['archive','extract'].includes(q.action))return r.fulfill({json:{id:'job',phase:'done',queued:0,total:-1}});
  return r.fulfill({json:{ok:true}});
 });
 for(const action of ['archive','extract']){
  await page.locator(fm('more')).nth(action==='archive'?0:1).click();
  await page.click(fm(action));
  assert.equal(await page.inputValue(fm('name')),action==='archive'?'Документы.zip':'Данные');
  await page.click(submit);
  await page.waitForSelector(fm('clear'));
  assert.equal(s.writes.at(-1).action,action);
  assert.equal(s.writes.at(-1).confirm,true);
 }
 await page.locator(fm('more')).first().click();
 await page.click(fm('trash'));await page.click(submit);
 await page.waitForSelector('#usb-manager dialog',{state:'hidden'});
 assert.deepEqual(s.writes.at(-1),{action:'trash',path:folder.name,stamp:folder.stamp,volume,confirm:true});
 await page.click(fm('bin'));await page.waitForSelector(fm('purge'));
 assert.equal(await page.locator('#usb-manager dialog em').count(),0);
 page.once('dialog',d=>d.dismiss());
 await page.click(fm('purge'));
 assert.equal(s.writes.at(-1).action,'trash-list');
 await page.click(fm('restore'));await page.waitForSelector('#usb-manager dialog',{state:'hidden'});
 assert.deepEqual(s.writes.at(-1),{action:'restore',id:'trash-id',volume,path:'',stamp:file.stamp,confirm:true});
 await page.click(fm('bin'));
 page.once('dialog',d=>d.accept());
 await page.click(fm('purge'));await page.waitForSelector('#usb-manager dialog',{state:'hidden'});
 assert.equal(s.writes.at(-1).action,'purge');
});

test('USB manager · folder pull, opt-in checkpoints and clear waiting jobs',async t=>{
 const {page,s}=await open(t,'en');
 const realm='d'.repeat(64), source='peer';
 await page.route('**/api/fleet',r=>r.fulfill({json:{realm,ready:true,self:{id:'local'},peers:[
  {id:source,name:'NAS',ip:'100.64.0.2',status:'ready',online:true,extras:{files:true}}
 ]}}));
 await page.route('**/api/fleet-extra',r=>r.fulfill({json:{volumes:[drive],path:'',entries:[folder]}}));
 await page.route('**/api/usb-manager',r=>{
  const q=r.request().postDataJSON();
  if(!q.action.startsWith('fetch'))return r.fallback();
  s.writes.push(q);
  return r.fulfill({json:{id:'m',phase:'running',total:-1,queued:q.action==='fetch-empty'?0:1}});
 });
 await page.click(fm('fetch-peer'));
 await page.waitForFunction(()=>document.querySelector('[data-fm=router]').options.length===2);
 await page.selectOption(fm('router'),source);
 await page.click(fm('peer-drive'));await page.click(fm('peer-directory'));
 assert.equal(await page.isVisible(fm('restart')),true);
 await page.check(fm('restart'));
 await page.click(submit);await page.waitForSelector(fm('empty'));
 assert.deepEqual(s.writes[0],{action:'fetch',volume,path:'',name:folder.name,confirm:true,restart:true,peer:{realm,source,volume,path:folder.name,stamp:folder.stamp,directory:true}});
 await page.click(fm('fetch-url'));
 await page.fill(fm('url'),'https://example.org/export.zip?ticket=tmp');
 await page.check(fm('restart'));await page.click(submit);
 await page.waitForSelector('#usb-manager dialog',{state:'hidden'});
 assert.equal(s.writes.find(q=>q.url).restart,true);
 page.once('dialog',d=>d.accept());
 await page.click(fm('empty'));await page.waitForSelector(fm('empty'),{state:'detached'});
 assert.ok(s.writes.some(q=>q.action==='fetch-empty'&&q.id==='m'));
});

test('USB manager · queue ordering, cancellation, discard partial download',async t=>{
 const {page,s}=await open(t,'en');
 const queue=[{id:'one',kind:'https'},{id:'two',kind:'folder'}];
 await page.route('**/api/usb-manager',r=>{
  const q=r.request().postDataJSON();
  if(q.action==='list')return r.fallback();
  s.writes.push(q);
  if(q.action==='trash-list')return r.fulfill({json:{entries:[],partials:[{id:'unfinished',stamp:'version',partial:true,size:300}]}})
  if(q.action==='discard-partial')return r.fulfill({json:{ok:true}});
  if(q.action==='fetch-first')queue.reverse();
  if(q.action==='fetch-remove')queue.shift();
  return r.fulfill({json:{id:'m',kind:'https',phase:'running',total:-1,queued:queue.length,queue}});
 });
 await page.click(fm('fetch-url'));
 await page.fill(fm('url'),'https://example.org/export.zip?ticket=tmp');
 await page.click(submit);
 await page.click(fm('jobs')+' summary');
 await page.click(fm('first'));
 await page.waitForFunction(()=>document.querySelector('[data-fm=jobs] div').textContent.includes('two'));
 page.once('dialog',d=>d.accept());
 await page.locator(fm('remove')).first().click();
 await page.waitForFunction(()=>document.querySelectorAll('[data-fm=remove]').length===1);
 assert.deepEqual(s.writes.find(q=>q.action==='fetch-first'),{action:'fetch-first',id:'m',pending:'two'});
 assert.deepEqual(s.writes.find(q=>q.action==='fetch-remove'),{action:'fetch-remove',id:'m',pending:'two'});
 await page.click(fm('bin'));await page.waitForSelector(fm('purge'));
 assert.equal(await page.locator(fm('restore')).count(),0);
 page.once('dialog',d=>d.accept());
 await page.click(fm('purge'));
 await page.waitForSelector('#usb-manager dialog',{state:'hidden'});
 assert.deepEqual(s.writes.find(q=>q.action==='discard-partial'),{action:'discard-partial',id:'unfinished',stamp:'version',path:'',volume,confirm:true});
});

test('USB preview uses current file stamp and no active document rendering or public grants',async t=>{
 const {page,s}=await open(t,'en',{files:[file,...['x.svg','x.mp4','x.docx','x.jpg','x.html'].map(name=>({...file,name}))]});
 const text='<script>neverExecute()</script><img src=x>';
 await page.route('**/api/usb-download?**',route=>{
  const u=new URL(route.request().url());
  assert.equal(u.searchParams.get('preview'),'1');
  assert.equal(u.searchParams.get('stamp'),file.stamp);
  return route.fulfill({contentType:'text/plain; charset=utf-8',body:text});
 });
 await page.waitForSelector(fm('preview'));
 assert.equal(await page.locator(fm('preview')).count(),4);
 await page.locator(fm('preview')).first().click();
 await page.waitForSelector('.fm-preview pre:not(:empty)');
 assert.equal(await page.textContent('.fm-preview pre'),text);
 assert.equal(await page.locator('.fm-preview pre *').count(),0);
 await page.keyboard.press('Escape');
 await page.locator(fm('preview')).nth(2).click();
 await page.waitForSelector('.fm-preview pre:not(:empty)');
 assert.match(await page.textContent('.fm-preview'),/Document text only/);
 await page.click(fm('close'));
 assert.equal(await page.locator('.fm-preview').count(),0);
 assert.deepEqual(s.writes,[]);
});
test('mobile deep link opens USB once, without starting a file operation',async t=>{
 const {page,s}=await open(t,'ru',{deepLink:true});
 assert.equal(await page.locator('[data-file-tab=usb]').getAttribute('aria-pressed'),'true');
 assert.equal(new URL(page.url()).searchParams.has('tab'),false);
 assert.equal(new URL(page.url()).searchParams.get('lang'),'ru');
 await page.click('[data-file-tab=taildrop]');
 assert.equal(await page.locator('[data-file-tab=taildrop]').getAttribute('aria-pressed'),'true');
 assert.deepEqual(s.writes,[]);
});

test('USB manager · batch copy takes files and folders from one peer and respects the selection limit',async t=>{
 const {page,s}=await open(t,'ru');
 const realm='d'.repeat(64),source='peer',safe={...file,name:'Report & notes.txt'};
 await page.route('**/api/fleet',r=>r.fulfill({json:{realm,ready:true,self:{id:'local'},peers:[
  {id:source,name:'NAS',ip:'100.64.0.2',status:'ready',online:true,extras:{files:true}}
 ]}}));
 await page.route('**/api/fleet-extra',r=>r.fulfill({json:{volumes:[drive],path:'',entries:[folder,safe,...Array.from({length:7},(_,i)=>({...file,name:'extra-'+i}))]}}));
 await page.route('**/api/usb-manager',r=>{
  const q=r.request().postDataJSON();
  if(q.action!=='copy-batch')return r.fallback();
  s.writes.push(q);return r.fulfill({json:{id:'x',kind:'folder',phase:'done',total:-1,position:1}});
 });
 await page.click(fm('fetch-peer'));
 await page.waitForFunction(()=>document.querySelector('[data-fm=router]').options.length===2);
 await page.selectOption(fm('router'),source);
 await page.click(fm('peer-drive'));await page.check(fm('multi'));
 const choices=page.locator(fm('peer-check'));
 await choices.first().check();
 assert.equal(await page.isDisabled(submit),true);
 assert.equal(await page.isVisible(fm('restart')),true);
 for(let i=1;i<8;i++)await choices.nth(i).check();
 assert.ok(await choices.last().isDisabled());
 for(let i=7;i>1;i--)await choices.nth(i).uncheck();
 await page.check(fm('restart'));
 assert.equal(await page.isVisible(fm('name')),false);
 assert.equal(await page.locator('#usb-manager em').count(),0);
 await page.click(submit);
 await page.waitForSelector('#usb-manager dialog',{state:'hidden'});
 assert.deepEqual(s.writes,[{action:'copy-batch',confirm:true,path:'',volume,restart:true,items:[
  {source,realm,volume,path:folder.name,directory:true,stamp:folder.stamp},
  {source,realm,volume,path:safe.name,size:safe.size,stamp:safe.stamp}
 ]}]);
});

test('USB manager · disk report opens containing folder without deleting files',async t=>{
 const {page,s}=await open(t);
 await page.route('**/api/usb-manager',r=>{
  const q=r.request().postDataJSON();
  if(q.action!=='space')return r.fallback();
  return r.fulfill({json:{total:1e9,free:5e8,available:4e8,reserve:1e8,used:5e8,partial:true,files:10,folders:3,largest:[{path:folder.name+'/'+file.name,size:256,offset:128}]}});
 });
 await page.click(fm('space'));await page.waitForSelector(fm('locate'));
 assert.equal(await page.locator('#usb-manager em').count(),0);
 assert.match(await page.textContent(fm('usage')),/Partial result/);
 await page.click(fm('locate'));await page.waitForSelector(fm('up'));
 assert.equal(s.reads.at(-1).path,folder.name);
 assert.equal(s.reads.at(-1).offset,128);
 assert.deepEqual(s.writes,[]);
});

for(const kind of ['https','peer'])test('USB manager · resume a saved '+kind+' checkpoint after login',async t=>{
 const {page,s}=await open(t);
 await page.route('**/api/usb-manager',r=>{
  const q=r.request().postDataJSON();
  if(q.action==='trash-list')return r.fulfill({json:{entries:[],partials:[{id:'p',stamp:'s',kind,partial:true,name:file.name,size:500,total:1000,offset:480}]}});
  if(q.action!=='resume-partial')return r.fallback();
  s.writes.push(q);return r.fulfill({json:{id:'x',kind,phase:'done',total:1000,received:1000}});
 });
 await page.click(fm('bin'));await page.waitForSelector(fm('resume-partial'));
 const url='https://example.org/export.zip?ticket=tmp';
 assert.equal(await page.isVisible(fm('resume-url')),kind==='https');
 if(kind==='https')await page.fill(fm('resume-url'),url);
 await page.click(fm('resume-partial'));
 await page.waitForSelector('#usb-manager dialog',{state:'hidden'});
 assert.deepEqual(s.writes,[{action:'resume-partial',confirm:true,path:'',volume,id:'p',stamp:'s',...(kind==='https'?{url}:{})}]);
 assert.ok(!(await page.content()).includes('ticket=tmp'));
});

test('USB manager · individual WebDAV permissions open in an uncommitted draft',async t=>{
 const {page,s}=await open(t);
 await page.route('**/api/taildrive',r=>r.fulfill({json:{revision:'dav1',ip:'100.64.0.2',ready:true,suggest:{dav:18091},rules:[],peers:[{id:'p1',name:'test',ip:'100.64.0.5'}],native:{reason:'permission'}}}));
 await page.route('**/api/share-usb-list',r=>r.fulfill({json:{volumes:[drive],path:folder.name,entries:[]}}));
 await page.locator(fm('more')).first().click();
 await page.click(fm('permissions'));
 await page.waitForSelector('#drive-edit form');
 assert.equal(await page.inputValue('#drive-edit [name=title]'),folder.name);
 assert.equal(await page.inputValue('[data-right="0"]'),'');
 assert.equal(await page.isChecked('#drive-edit [name=enabled]'),false);
 assert.equal(await page.isDisabled('#drive-edit [type=submit]'),true);
 assert.deepEqual(s.writes,[]);
});

test('USB manager · optional browser recovery retries only the uncommitted suffix',async t=>{
 const {page}=await open(t);
 const sent=[],total=2**20+3;
 await page.route('**/api/usb-upload?*',r=>{
  const req=r.request(),hdr=req.headers();
  assert.ok(!req.url().includes(hdr['x-usb-transfer']));
  sent.push({nonce:hdr['x-usb-transfer'],offset:hdr['x-usb-offset'],n:req.postDataBuffer()?.length});
  if(sent.length===1)return r.abort();
  return r.fulfill({json:{ok:true}});
 });
 await page.route('**/api/usb-manager',r=>{
  const q=r.request().postDataJSON();
  if(q.action!=='upload-state')return r.fallback();
  assert.equal(q.token,sent[0].nonce);
  return r.fulfill({json:{offset:2**20}});
 });
 await page.setInputFiles(fm('file'),{name:'example.bin',mimeType:'application/octet-stream',buffer:Buffer.alloc(total,10)});
 await page.check(fm('upload-keep'));await page.click(submit);
 await page.locator(submit).filter({hasText:'Resume upload'}).click();
 await page.waitForSelector(fm('status'));
 const nonce=sent[0].nonce;
 assert.match(nonce,/^[a-f0-9]{64}$/);
 assert.deepEqual(sent,[{nonce,offset:'0',n:total},{nonce,offset:String(2**20),n:3}]);
});

test('USB manager · folder action edits the matching WebDAV rule and filtering does not change rights',async t=>{
 const {page,s}=await open(t);
 const peers=[{id:'p1',name:'First',ip:'100.64.0.5'},{id:'p2',name:'Second',ip:'100.64.0.6'}];
 const rule={volume,path:folder.name,name:'Shared documents',peers:['p1'],writers:['p1'],id:'x',port:18091,enabled:true};
 await page.route('**/api/taildrive',r=>r.fulfill({json:{revision:'dav1',ip:'100.64.0.2',ready:true,suggest:{dav:18092},rules:[{rule,active:true}],peers,native:{reason:'permission'}}}));
 await page.route('**/api/share-usb-list',r=>r.fulfill({json:{volumes:[drive],path:folder.name,entries:[]}}));
 await page.locator(fm('more')).first().click();await page.click(fm('permissions'));
 await page.waitForSelector('#drive-edit form');
 assert.equal(await page.inputValue('#drive-edit [name=title]'),rule.name);
 await page.check('[name=grantedOnly]');
 assert.equal(await page.locator('[data-drive-peer]:visible').count(),1);
 assert.equal(await page.inputValue('[data-right="0"]'),'add');
 await page.uncheck('[name=grantedOnly]');
 assert.equal(await page.inputValue('[data-right="1"]'),'');
 assert.equal(await page.locator('[data-drive-peer]:visible').count(),2);
 assert.deepEqual(s.writes,[]);
});

for(const lang of ['en','ru'])test('USB plans · '+lang+' · preview, revision, version recovery, trash scope and narrow widths',async t=>{
 const {page,s}=await open(t,lang);
 const plans=[];
 let revision='v1';
 await page.route('**/api/usb-manager',route=>{
  const q=route.request().postDataJSON();
  if(!q.action.startsWith('plan-'))return route.fallback();
  assert.equal(route.request().headers()['x-csrf-token'],'test');
  if(q.action==='plan-list')return route.fulfill({json:{revision,plans}});
  assert.equal(q.revision,revision);
  if(q.action==='plan-preview')return route.fulfill({json:{proof:'review',count:2,bytes:9}});
  s.writes.push(q);
  if(q.action==='plan-save'){
   assert.equal(q.proof,'review');
   plans.push({...q.spec,id:'job1',status:'done',versions:[{name:'first <em>',at:1788000000,bytes:9}]});
   revision='v2';
   return route.fulfill({json:{revision,plans}});
  }
  return route.fulfill({json:{id:'saved',phase:'done',kind:'snapshot'}});
 });
 await page.locator(fm('more')).first().click();await page.click(fm('plan-new'));
 await page.waitForSelector(fm('preview-plan'));
 assert.equal(await page.inputValue(fm('plan-hours')),'0');
 await page.selectOption(fm('plan-hours'),'24');
 await page.click(fm('preview-plan'));await page.waitForSelector(fm('save-plan'));
 await page.fill(fm('plan-label'),'Archive');
 assert.equal(await page.isVisible(fm('save-plan')),false);
 assert.deepEqual(s.writes,[]);
 await page.click(fm('preview-plan'));await page.waitForSelector(fm('save-plan'));
 const fits=async()=>assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth&&document.querySelector('#usb-manager dialog').scrollWidth<=document.querySelector('#usb-manager dialog').clientWidth),true);
 for(const width of [320,390,1024,1440]){
  await page.setViewportSize({width,height:820});
  await page.evaluate(w=>document.documentElement.dataset.theme=w<420?'dark':'light',width);
  await fits();
 }
 await page.locator(fm('save-plan')).evaluate(b=>{b.click();b.click()});
 await page.waitForSelector(fm('plan-run'));
 assert.deepEqual(s.writes,[{action:'plan-save',revision:'v1',proof:'review',confirm:true,spec:{kind:'backup',label:'Archive',volume,path:'',hours:24,days:0,source:{volume,path:folder.name,directory:true}}}]);
 await page.keyboard.press('Escape');
 await page.click(fm('plans'));await page.click('.fm-plan-card summary');
 await page.setViewportSize({width:320,height:780});await fits();
 assert.equal(await page.locator('#usb-manager em').count(),0);
 page.once('dialog',d=>d.dismiss());
 await page.click(fm('plan-remove'));
 await page.click(fm('plan-clean'));
 assert.equal(await page.inputValue(fm('plan-days')),'30');
 await page.click(fm('preview-plan'));await page.waitForSelector(fm('save-plan'));await page.click(fm('cancel'));
 assert.equal(s.writes.length,1);
 await page.click('.fm-plan-card summary');
 page.once('dialog',d=>d.accept());
 await page.click(fm('version-restore'));await page.waitForSelector('#usb-manager dialog',{state:'hidden'});
 assert.deepEqual(s.writes[1],{action:'plan-restore',id:'job1',revision:'v2',version:'first <em>',confirm:true});
});

test('USB plans · WebDAV permissions draft uses the exact saved version without granting access',async t=>{
 const {page,s}=await open(t);
 const name='Version-20261227';
 await page.route('**/api/usb-manager',route=>{
  if(route.request().postDataJSON().action!=='plan-list')return route.fallback();
  return route.fulfill({json:{revision:'v',plans:[{id:'p',label:'Archive',kind:'backup',volume,path:'',source:{volume,path:'Photos'},versions:[{name,at:1788000000,bytes:42}]}]}});
 });
 await page.route('**/api/taildrive',r=>r.fulfill({json:{revision:'dav1',ip:'100.64.0.2',ready:true,suggest:{dav:18091},rules:[],peers:[{id:'p1',name:'test',ip:'100.64.0.5'}],native:{reason:'permission'}}}));
 await page.route('**/api/share-usb-list',r=>r.fulfill({json:{volumes:[drive],path:name,entries:[]}}));
 await page.click(fm('plans'));await page.click('.fm-plan-card summary');await page.click(fm('version-dav'));
 await page.waitForSelector('#drive-edit form');
 assert.equal(await page.inputValue('#drive-edit [name=title]'),name);
 assert.equal(await page.isChecked('#drive-edit [name=enabled]'),false);
 assert.equal(await page.inputValue('[data-right="0"]'),'');
 assert.deepEqual(s.writes,[]);
});

test('USB plans · saved peer folders stay bound to the exact router and realm',async t=>{
 const {page,s}=await open(t);
 const source='router1',realm='b'.repeat(64),requests=[];
 await page.route('**/api/fleet',r=>r.fulfill({json:{ready:true,realm,self:{id:'self'},peers:[{id:source,name:'Remote',status:'ready',online:true,extras:{files:true}}]}}));
 await page.route('**/api/fleet-extra',r=>{
  const q=r.request().postDataJSON();requests.push(q);
  return r.fulfill({json:{volumes:[drive],path:q.params.path,directory_stamp:folder.stamp,entries:q.params.path?[]:[folder]}});
 });
 let plans=[];
 await page.route('**/api/usb-manager',r=>{
  const q=r.request().postDataJSON();
  if(!q.action.startsWith('plan-'))return r.fallback();
  if(q.action==='plan-preview')return r.fulfill({json:{proof:'review',count:1,bytes:0}});
  if(q.action==='plan-save'){plans=[{...q.spec,id:'job1'}];s.writes.push(q)}
  return r.fulfill({json:{revision:'v1',plans}});
 });
 await page.click(fm('fetch-peer'));await page.selectOption(fm('router'),source);
 await page.click(fm('peer-drive'));await page.click(fm('peer-file'));
 await page.click(fm('plan-source'));await page.selectOption(fm('plan-kind'),'shared');
 assert.equal(await page.isVisible(fm('plan-hours')),false);
 await page.click(fm('preview-plan'));await page.click(fm('save-plan'));await page.click(fm('plan-open'));
 await page.waitForSelector(fm('plan-source'));
 assert.deepEqual(s.writes[0].spec.source,{peer:source,realm,volume,path:folder.name,directory:true});
 assert.equal(s.writes[0].spec.kind,'shared');
 assert.equal(s.writes.length,1);
 assert.deepEqual(requests.at(-1),{source,realm,kind:'files',params:{action:'list',volume,path:folder.name}});
});

test('USB plans · configurable version quota and encrypted VPS archive confirmation',async t=>{
 const {page,s}=await open(t);
 let saved;
 await page.route('**/api/usb-manager',r=>{
  const q=r.request().postDataJSON();
  if(!q.action.startsWith('plan-'))return r.fallback();
  if(q.action==='plan-preview')return r.fulfill({json:{proof:'review',count:1,bytes:1024,storage:'dav.example.org'}});
  if(q.action==='plan-save'){saved={...q.spec,id:'job1',versions:[{name:'first',remote:'archive',at:1788000000,bytes:1024}]};s.writes.push(q)}
  if(q.action==='plan-vps-restore'){s.writes.push(q);return r.fulfill({json:{id:'r',kind:'snapshot',phase:'done'}})}
  return r.fulfill({json:{revision:'v1',plans:saved?[saved]:[]}});
 });
 await page.setViewportSize({width:320,height:820});
 await page.locator(fm('more')).first().click();await page.click(fm('plan-new'));
 await page.click(fm('retention')+' summary');
 await page.fill(fm('quota'),'128');await page.fill(fm('keep'),'3');
 await page.check(fm('plan-resume'));
 await page.selectOption(fm('expire'),'7');
 await page.click(fm('preview-plan'));await page.waitForSelector(fm('save-plan'));
 assert.match(await page.textContent(fm('plan-review')),/7 days/);
 await page.check(fm('vps'));
 assert.equal(await page.isVisible(fm('save-plan')),false);
 assert.equal(await page.isDisabled(fm('expire')),true);
 assert.equal(await page.inputValue(fm('expire')),'0');
 await page.click(fm('preview-plan'));await page.waitForSelector(fm('save-plan'));
 assert.match(await page.textContent(fm('plan-review')),/dav.example.org/);
 assert.equal(await page.evaluate(()=>document.querySelector('#usb-manager dialog').scrollWidth<=document.querySelector('#usb-manager dialog').clientWidth),true);
 assert.deepEqual(s.writes,[]);
 await page.click(fm('save-plan'));await page.click('.fm-plan-card summary');
 assert.equal(saved.keep,3);assert.equal(saved.quota_mib,128);assert.equal(saved.vps,true);
 assert.equal(saved.resume,true);
 assert.equal('expire_days' in saved,false);
 page.once('dialog',d=>d.accept());
 await page.click(fm('vps-restore'));await page.waitForSelector('#usb-manager dialog',{state:'hidden'});
 assert.deepEqual(s.writes[1],{action:'plan-vps-restore',id:'job1',revision:'v1',version:'first',confirm:true});
});

for(const lang of ['ru','en'])test('USB plans · optional VPS resume, upload rate, fallback and receipts · '+lang,async t=>{
 const {page,s}=await open(t,lang);
 let saved;
 await page.route('**/api/usb-manager',r=>{
  const q=r.request().postDataJSON();
  if(!q.action.startsWith('plan-'))return r.fallback();
  if(q.action==='plan-preview')return r.fulfill({json:{proof:'review',count:1,bytes:1024**3,storage:'dav.example.org'}});
  if(q.action==='plan-save'){
   s.writes.push(q);
   saved={...q.spec,id:'job1',last:1788000000,versions:[
    {name:'unfinished',upload:'patch',at:1788000000,bytes:1024},
    {name:'uploaded',remote:'file',upload:'put',at:1788000001,bytes:1024}
   ]};
  }
  return r.fulfill({json:{revision:'v1',plans:saved?[saved]:[]}});
 });
 await page.setViewportSize({width:320,height:820});
 await page.locator(fm('more')).first().click();await page.click(fm('plan-new'));
 await page.click(fm('retention')+' summary');
 assert.equal(await page.isDisabled(fm('vps-rate')),true);
 await page.check(fm('vps'));
 assert.equal(await page.isChecked(fm('vps-resume')),false);
 assert.match(await page.textContent(fm('vps-method')),/PUT/);
 await page.check(fm('vps-resume'));
 assert.match(await page.textContent(fm('vps-method')),/sabredav-partialupdate/);
 await page.fill(fm('vps-rate'),'-1');
 await page.click(fm('preview-plan'));
 assert.equal(await page.isVisible(fm('save-plan')),false);
 await page.fill(fm('vps-rate'),'128');
 await page.click(fm('preview-plan'));await page.waitForSelector(fm('save-plan'));
 const text=await page.textContent(fm('plan-review'));
 assert.match(text,/128 (КиБ|KiB)/);assert.match(text,/PATCH.*PUT/);
 assert.match(text,/повысьте скорость|Raise the limit/);
 await page.uncheck(fm('vps'));
 assert.equal(await page.isVisible(fm('save-plan')),false);
 assert.equal(await page.isDisabled(fm('vps-rate')),true);
 await page.check(fm('vps'));
 await page.click(fm('preview-plan'));await page.waitForSelector(fm('save-plan'));
 assert.equal(await page.evaluate(()=>document.querySelector('#usb-manager dialog').scrollWidth<=document.querySelector('#usb-manager dialog').clientWidth),true);
 assert.deepEqual(s.writes,[]);
 await page.click(fm('save-plan'));await page.click('.fm-plan-card summary');
 assert.equal(saved.vps_resume,true);assert.equal(saved.vps_rate_kib,128);
 assert.equal('resume' in saved,false);
 assert.equal(await page.locator(fm('vps-restore')).count(),1);
 assert.match(await page.locator('.fm-version').first().textContent(),/PUT/);
 assert.match(await page.locator('.fm-version').last().textContent(),/не подтверждён|unverified/);
});

for(const policy of ['both','peer'])test('USB plans · two-way nested folders require a subfolder and explicit conflict review '+policy,async t=>{
 const {page,s}=await open(t,'ru');
 const source='router1',realm='b'.repeat(64);
 await page.route('**/api/fleet',r=>r.fulfill({json:{ready:true,realm,self:{id:'self'},peers:[{id:source,name:'Remote',status:'ready',online:true,extras:{files:true}}]}}));
 await page.route('**/api/fleet-extra',r=>{
  const q=r.request().postDataJSON();
  return r.fulfill({json:{volumes:[drive],path:q.params.path,directory_stamp:folder.stamp,entries:q.params.path?[]:[folder]}});
 });
 let plans=[];
 await page.route('**/api/usb-manager',r=>{
  const q=r.request().postDataJSON();
  if(!q.action.startsWith('plan-'))return r.fallback();
  if(q.action==='plan-preview')return r.fulfill({json:{proof:'review',count:1,bytes:50,outgoing:3,comparison:{same:1,differences:[{name:'team <br>.xls',kind:'different',remote:30,local:30}]}}});
  if(q.action==='plan-save'){plans=[{...q.spec,id:'sync-job',copied:1,conflicts:1,last:1788000000}];s.writes.push(q)}
  return r.fulfill({json:{revision:'v1',plans}});
 });
 await page.click(fm('fetch-peer'));await page.selectOption(fm('router'),source);
 await page.click(fm('peer-drive'));await page.click(fm('peer-file'));
 await page.click(fm('plan-source'));await page.selectOption(fm('plan-kind'),'exchange');
 await page.click(fm('preview-plan'));await page.waitForSelector('#usb-manager [role=alert]:not(:empty)');
 assert.equal(await page.isVisible(fm('save-plan')),false);
 await page.fill(fm('plan-dir'),'local/team');
 if(policy==='peer'){
  await page.selectOption(fm('plan-hours'),'0.25');
  await page.selectOption(fm('plan-kind'),'sync');
  assert.equal(await page.inputValue(fm('plan-hours')),'0');
  await page.selectOption(fm('plan-kind'),'exchange');
  await page.selectOption(fm('plan-hours'),'0.25');
 }
 await page.selectOption(fm('plan-conflict'),policy);await page.click(fm('preview-plan'));
 await page.waitForSelector(fm('save-plan'));
 assert.match(await page.textContent('.fm-differences'),/team <br>.xls.*Разное содержимое/);
 assert.match(await page.textContent(fm('plan-review')),policy==='peer'?/Каждые 15 минут.*заменены на этом роутере/:/Сохранить обе версии/);
 assert.equal(await page.isVisible(fm('retention')),false);
 assert.deepEqual(s.writes,[]);
 await page.click(fm('save-plan'));await page.waitForSelector(fm('plan-pause'));
 assert.equal(s.writes.length,1);
 assert.equal(plans[0].kind,'exchange');assert.equal(plans[0].conflict,policy);assert.equal(plans[0].hours,0);assert.equal(plans[0].minutes,policy==='peer'?15:undefined);assert.equal(plans[0].path,'local/team');
 assert.match(await page.textContent('.fm-plan-card'),/Конфликтов 1/);
});

test('USB manager · large peer archives require explicit automatic recovery consent',async t=>{
 const {page,s}=await open(t,'ru');
 const realm='d'.repeat(64),source='peer';
 const zip={...file,name:'archive.zip',size:2**40};
 await page.route('**/api/fleet',r=>r.fulfill({json:{realm,ready:true,self:{id:'local'},peers:[
  {id:source,name:'NAS',ip:'100.64.0.2',status:'ready',online:true,extras:{files:true}}
 ]}}));
 await page.route('**/api/fleet-extra',r=>r.fulfill({json:{volumes:[drive],path:'',entries:[zip,{...file,name:'too-large',size:zip.size+1},folder]}}));
 await page.route('**/api/usb-manager',r=>{
  const q=r.request().postDataJSON();
  if(q.action!=='fetch')return r.fallback();
  s.writes.push(q);return r.fulfill({json:{id:'x',kind:'peer',phase:'done',total:zip.size,received:zip.size}});
 });
 await page.click(fm('fetch-peer'));
 await page.waitForFunction(()=>document.querySelector('[data-fm=router]').options.length===2);
 await page.selectOption(fm('router'),source);
 await page.click(fm('peer-drive'));
 const files=page.locator(fm('peer-file'));
 await files.first().click();
 assert.ok(await files.nth(1).isDisabled());
 assert.ok(!await page.isChecked(fm('auto-resume')));
 await page.check(fm('auto-resume'));
 for(const key of ['restart','save-queue']){
  assert.ok(await page.isChecked(fm(key)));
  assert.ok(await page.isDisabled(fm(key)));
 }
 await page.click(fm('peer-directory'));
 assert.ok(await page.isVisible(fm('auto-resume')));
 assert.ok(!await page.isChecked(fm('auto-resume')));
 await files.first().click();
 assert.ok(!await page.isChecked(fm('auto-resume')));
 await page.check(fm('auto-resume'));
 await page.click(submit);
 await page.waitForSelector('#usb-manager dialog',{state:'hidden'});
 assert.deepEqual(s.writes,[{action:'fetch',confirm:true,path:'',volume,name:zip.name,restart:true,auto_resume:true,save_queue:true,
  peer:{source,realm,volume,path:zip.name,size:zip.size,stamp:zip.stamp}
 }]);
});
test('Private VPS drive · verify connection, upload, download, manage folder and forget',async t=>{
 const {page}=await open(t,'ru',{role:'owner'}),secret='z'.repeat(44);
 page.setDefaultTimeout(5000);
 let base='',items=[],step=0;
 const host='https://cloud.example.org';
 await page.route('**/api/usb-replica',route=>{
  const req=route.request(),h=req.headers();
  assert.equal(h['x-csrf-token'],'test');
  if(h['x-drive-rev']){
   assert.equal(h['x-drive-origin'],host);
   assert.equal(req.postDataBuffer().toString(),'abc');
   items.push({id:'c'.repeat(48),name:decodeURIComponent(h['x-drive-name']),parent:h['x-drive-parent']||'',size:3,folder:false});
  }else{
   const p=req.postDataJSON();
   if(p.action==='view')return route.fulfill({json:{base,copies:[]}});
   assert.equal(p.confirm,true);
   if(p.action==='remember'){assert.equal(p.password,secret);base=p.base}
   else assert(!p.password);
   if(p.action==='forget'){base='';return route.fulfill({json:{ok:true}})}
   if(p.op==='mkdir')items.push({id:'a'.repeat(48),name:p.name,folder:true,parent:'',size:0});
   if(p.op==='edit')Object.assign(items.find(i=>i.id===p.id),{name:p.name,parent:p.parent});
   if(p.op==='remove')items=items.filter(i=>i.id!==p.id);
  }
  return route.fulfill({json:{base,drive:{revision:String(++step).padStart(48,'0'),used:3,quota:500,items}}});
 });
 await page.setViewportSize({width:320,height:700});
 await page.click('[data-storage="vps"]');
 await page.fill('.cloud-connect input[name=base]',host);
 await page.fill('.cloud-connect input[name=secret]',secret);
 await page.click('.cloud-connect [type=submit]');
 await page.click(fm('folder-vps'));await page.fill('#usb-manager dialog input','Дом');await page.click(submit);
 await page.click(fm('enter'));
 await page.setInputFiles(fm('vps-file'),{name:'Демо.txt',mimeType:'text/plain',buffer:Buffer.from('abc')});
 await page.waitForSelector(fm('change'));
 assert.match(await page.getAttribute('.fm-row a[download]','href'),/drive=c{48}&rev=/);
 await page.click(fm('change'));await page.fill('#usb-manager dialog input','Moved.txt');
 await page.selectOption('#usb-manager dialog select','');await page.click(submit);
 await page.waitForSelector(fm('change'),{state:'detached'});
 await page.click(fm('up-vps'));
 await page.waitForSelector('text=Moved.txt');
 assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 page.once('dialog',d=>d.accept());await page.locator(fm('remove')).last().click();
 await page.waitForSelector('text=Moved.txt',{state:'detached'});
 await page.click('[data-storage=usb]');await page.waitForSelector(fm('volume'));
 await page.click('[data-storage=vps]');await page.waitForSelector(fm('enter'));
 await page.click(fm('setup'));page.once('dialog',d=>d.accept());await page.click(fm('unlink'));
 await page.waitForSelector(fm('unlink'),{state:'detached'});
 assert(!JSON.stringify(await page.context().storageState()).includes(secret));
 assert.equal(items.length,1);assert.equal(base,'');
});
