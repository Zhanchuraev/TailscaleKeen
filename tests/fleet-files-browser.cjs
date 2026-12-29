'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {fixture}=require('./serve-browser.cjs');

async function browser(t,publish=false,advanced=false){
 const {page}=await fixture(t,publish?'ru':'en');
 await page.waitForSelector('[data-serve=new]');
 await page.evaluate(({publish,advanced})=>{
  window.ff={active:true,log:[],copied:false};
  const root=document.createElement('section');
  root.className='surface';
  document.querySelector('#main').replaceChildren(root);
  const node={id:'server1',name:'USB router',extras:{files:true,publish,requests:advanced,linkOptions:advanced,replicas:advanced}};
  const peers=[node,{id:'home1',name:'Home'}];
  const call=async (p,kind)=>{
   if(kind){
    ff.log.push({...p,kind});
    if(kind==='file-requests'&&p.action==='links')return {linkAccess:true,origins:[{domain:'files.example.test',port:18100,mode:'keendns'}],links:[{domain:'files.example.test',name:'Sent',id:'upload',active:true,protected:true,available:true,uploadMiB:8,limit:2,downloads:1}],revision:'linkrev'};
    if(kind==='link-options'&&p.action==='view')return {presentation:{},transfers:[],recipients:[],paused:false};
    if(kind==='replicas'&&p.action==='view')return {copies:ff.replicas||[]};
    if(kind==='replicas'&&p.action==='create')return {job:'a'.repeat(32)};
    if(kind==='replicas'&&p.action==='status')return {url:'https://files.example.test/tsk-download/'+'a'.repeat(48),login:'file',password:'e'.repeat(48),until:1855000000};
    return {ok:true};
   }
   ff.log.push({...p});
   switch(p.action){
   case 'list':return {volumes:[{id:'drive1',name:'Drive 1',base:''}],entries:[
    {name:'doc <br>.pdf',size:1024,dir:false,stamp:'stamp'},
    {name:'Photos',dir:true,stamp:'folderstamp'}
   ],path:p.path};
   case 'targets':return {targets:[{id:'home1',name:'Home',ip:'100.64.0.2'}],revision:'rev'};
   case 'send':return {id:'job',status:'sending'};
   case 'status':return {id:'job',status:'sent'};
   case 'links':return {linkAccess:ff.linkAccess,origins:[{domain:'files.example.test',port:18100,mode:'keendns'}],links:[{
    domain:'files.example.test',name:'Photos',id:'file1',active:true,available:true,downloads:1,...ff.link
   }],revision:'linkrev'};
   case 'copy':return {url:'https://files.example.test/d/'+'x'.repeat(43)};
   default:return {ok:true};
   }
  };
  copyAddress=async text=>{ff.copied=text.endsWith('x'.repeat(43))};
  fleetFiles.mount(root,{node,peers,call,advanced,alive:()=>ff.active});
 },{publish,advanced});
 await page.waitForSelector('[data-ff=send]');
 return page;
}

const submit='#usb-manager dialog [type=submit]';
test('USB-only grant, review, source-to-peer transfer and status',async t=>{
 const p=await browser(t);
 assert.equal(await p.locator('[data-ff=create],[data-ff=tab],[data-ff-row] br').count(),0);
 await p.click('[data-ff=send]');
 await p.waitForSelector('select[data-ff=target]',{state:'attached'});
 assert.ok(await p.isDisabled(submit));
 await p.click('[data-ff=cancel]');
 assert.equal(await p.evaluate(()=>ff.log.some(x=>x.confirm)),false);
 await p.click('[data-ff=send]');
 await p.selectOption('[data-ff=target]','0',{force:true});
 await p.click(submit);
 await p.getByText('The recipient confirmed the Taildrop transfer.').waitFor();
 assert.deepEqual(await p.evaluate(()=>ff.log.filter(x=>x.confirm)),[
  {action:'send',volume:'drive1',path:'doc <br>.pdf',stamp:'stamp',target:'home1',revision:'rev',confirm:true}
 ]);
});

test('USB folder management validates names and does not apply stale actions',async t=>{
 const p=await browser(t);
 await p.click('[data-ff=mkdir]');
 await p.fill('[data-ff=new-name]','../bad');
 assert.ok(await p.isDisabled(submit));
 await p.fill('[data-ff=new-name]','New');
 await p.click(submit);
 await p.click('[data-ff-row="0"] [data-ff=edit]');
 await p.click('[data-ff=rename]');
 await p.fill('[data-ff=new-name]','Better.pdf');
 await p.click(submit);
 await p.click('[data-ff=mkdir]');
 await p.fill('[data-ff=new-name]','Stale');
 await p.evaluate(()=>ff.active=false);
 await p.click(submit);
 assert.deepEqual(await p.evaluate(()=>ff.log.filter(x=>x.confirm)),[
  {action:'mkdir',volume:'drive1',path:'',name:'New',confirm:true},
  {action:'move',volume:'drive1',path:'doc <br>.pdf',destination:'Better.pdf',stamp:'stamp',confirm:true}
 ]);
});

test('Public links are explicit, domain bound and independently revocable on mobile',async t=>{
 const p=await browser(t,true);
 await p.setViewportSize({width:390,height:840});
 await p.click('[data-ff-row="1"] [data-ff=create]');
 await p.waitForSelector('[data-ff=password]');
 assert.equal(await p.locator('[data-ff=username]').count(),0);
 assert.match(await p.textContent('#usb-manager dialog'),/включая новые файлы/);
 assert.equal(await p.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false);
 await p.fill('[data-ff=password]','example1');
 await p.fill('[data-ff=limit]','5');
 await p.click(submit);
 await p.waitForSelector('[data-ff=copy]');
 assert.equal(await p.locator('[data-ff=access]').count(),0);
 assert.equal(await p.locator('[data-ff=password]').count(),0);
 assert.equal(await p.evaluate(()=>ff.log.some(x=>x.action==='copy')),false);
 await p.click('[data-ff=copy]');
 await p.waitForFunction(()=>ff.copied);
 assert.equal(await p.evaluate(()=>document.body.textContent.includes('x'.repeat(43))),false);
 await p.click('[data-ff=revoke]');
 await p.click('[data-ff=cancel]');
 await p.click('[data-ff=revoke]');
 await p.click(submit);
 assert.deepEqual(await p.evaluate(()=>ff.log.filter(x=>x.confirm)),[
  {action:'create',volume:'drive1',path:'Photos',stamp:'folderstamp',folder:true,domain:'files.example.test',
   port:18100,password:'example1',limit:5,expires:0,revision:'linkrev',confirm:true},
  {action:'revoke',id:'file1',revision:'linkrev',confirm:true}
 ]);
});

test('Named download access works remotely without putting the password in the link list',async t=>{
 const p=await browser(t,true);
 await p.setViewportSize({width:320,height:780});
 await p.evaluate(()=>{ff.linkAccess=true;ff.link={protected:true,username:'Мария.2'}});
 await p.click('[data-ff-row="0"] [data-ff=create]');
 await p.fill('[data-ff=username]','Мария.2');
 await p.click(submit);
 await p.waitForSelector('dialog [role=alert]:not(:empty)');
 assert.equal(await p.evaluate(()=>ff.log.some(x=>x.confirm)),false);
 await p.fill('[data-ff=password]','файл-1234');
 assert.equal(await p.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false);
 await p.click(submit);
 await p.waitForSelector('[data-ff=access]');
 assert.match(await p.textContent('[data-ff-link]'),/Мария\.2/);
 assert.doesNotMatch(await p.textContent('body'),/файл-1234/);
 await p.click('[data-ff=access]');
 assert.equal(await p.inputValue('[data-ff=username]'),'Мария.2');
 assert.equal(await p.inputValue('[data-ff=password]'),'');
 assert.ok(await p.isDisabled(submit));
 await p.fill('[data-ff=username]','bad:name');
 await p.click(submit);
 await p.waitForSelector('dialog [role=alert]:not(:empty)');
 assert.equal(await p.evaluate(()=>ff.log.filter(x=>x.confirm).length),1);
 await p.fill('[data-ff=username]','new.user');
 await p.click(submit);
 await p.click('[data-ff=access]');
 await p.fill('[data-ff=password]','changed1234');
 await p.click(submit);
 await p.click('[data-ff=access]');
 await p.click('[data-ff=remove-password]');
 await p.waitForSelector('dialog .note.warn');
 await p.click('[data-ff=cancel]');
 assert.equal(await p.evaluate(()=>ff.log.some(x=>x.access?.mode==='remove')),false);
 await p.click('[data-ff=access]');
 await p.click('[data-ff=remove-password]');
 await p.click(submit);
 await p.waitForSelector('[data-ff=access]');
 const actions=await p.evaluate(()=>ff.log.filter(x=>x.confirm));
 assert.equal(actions[0].username,'Мария.2');
 assert.equal(actions[0].password,'файл-1234');
 const update=access=>({action:'access',id:'file1',revision:'linkrev',confirm:true,access});
 assert.deepEqual(actions.slice(1),[
  update({mode:'rename',username:'new.user'}),
  update({mode:'set',username:'Мария.2',password:'changed1234'}),
  update({mode:'remove'})
 ]);
});

test('Unprotected remote download requires explicit password to set access',async t=>{
 const p=await browser(t,true);
 await p.evaluate(()=>{ff.linkAccess=true});
 await p.click('[data-ff=tab]');
 await p.click('[data-ff=access]');
 assert.equal(await p.locator('[data-ff=remove-password]').count(),0);
 await p.fill('[data-ff=password]','1');
 await p.click(submit);
 await p.waitForSelector('dialog [role=alert]:not(:empty)');
 assert.equal(await p.evaluate(()=>ff.log.some(x=>x.confirm)),false);
 await p.fill('[data-ff=password]','example1');
 await p.click(submit);
 await p.waitForSelector('[data-ff=access]');
 assert.deepEqual(await p.evaluate(()=>ff.log.find(x=>x.confirm).access),{mode:'set',username:'file',password:'example1'});
});

test('Remote request confirms a folder, credentials and per-file limits only with permission',async t=>{
 const p=await browser(t,true,true);
 await p.setViewportSize({width:390,height:850});
 assert.equal(await p.locator('[data-ff=request]').count(),1);
 await p.click('[data-ff=request]');
 await p.fill('[data-ff=count]','2');
 await p.fill('[data-ff=size]','40');
 await p.click(submit);
 assert.equal(await p.evaluate(()=>ff.log.some(x=>x.confirm)),false);
 await p.fill('[data-ff=password]','upload-pass');
 await p.click(submit);
 await p.waitForSelector('[data-ff-link="1"]');
 const action=await p.evaluate(()=>ff.log.find(x=>x.confirm));
 assert.equal(action.kind,'file-requests');assert.equal(action.action,'request');
 assert.equal(action.path,'Photos');assert.equal(action.stamp,'folderstamp');
 assert.equal(action.uploadMiB,40);assert.equal(action.uploadCount,2);
 assert.equal(await p.locator('[data-ff-link="1"] [data-ff=options]').count(),0);
 await p.click('[data-ff-link="1"] [data-ff=revoke]');
 await p.click(submit);
 assert.equal(await p.evaluate(()=>ff.log.filter(x=>x.confirm).at(-1).kind),'file-requests');
});
test('Remote link settings share local editors and route writes only to the reviewed peer',async t=>{
 const p=await browser(t,true,true);
 await p.click('[data-ff=tab]');
 for(const [name,field,value] of [['delivery','paused',true],['settings','limit','7'],['presentation','pageTitle','Files']]){
  await p.click('[data-ff=options]');
  await p.click('#usb-manager dialog[open] [data-ff='+name+']');
  const selector='dialog[open] [name='+field+']';
  if(value===true)await p.check(selector);else await p.fill(selector,value);
  await p.click('dialog[open] [data-pl=apply]');
  await p.waitForSelector('[data-ff=options]');
 }
 const changes=await p.evaluate(()=>ff.log.filter(x=>x.confirm));
 assert.deepEqual(changes.map(r=>r.kind),['link-options','link-options','link-options']);
 assert.equal(changes[0].delivery.paused,true);assert.equal(changes[1].limit,7);assert.equal(changes[2].presentation.title,'Files');
 assert.ok(changes.every(x=>x.revision==='linkrev'&&x.id==='file1'));
});
test('Remote replica submits once and returns a one-time result after polling',async t=>{
 const p=await browser(t,true,true);
 await p.click('[data-ff=tab]');
 await p.click('[data-ff=replica]');
 await p.fill('dialog [name=base]','https://files.example.test');
 await p.fill('dialog [name=password]','example-'.repeat(5));
 await p.check('dialog [name=confirmed]');
 await p.click(submit);
 await p.waitForSelector('#usb-manager dialog textarea');
 assert.ok((await p.inputValue('#usb-manager dialog textarea')).endsWith('e'.repeat(48)));
 await p.click('[data-ff=cancel]');
 assert.equal(await p.locator('#usb-manager dialog textarea').count(),0);
 assert.deepEqual(await p.evaluate(()=>ff.log.filter(x=>x.kind==='replicas').map(x=>x.action)),['create','status']);
});

async function fleetFileCenter(t,owner=false,usbTest=false){
 const {page}=await fixture(t,owner?'ru':'en');
 page.setDefaultTimeout(7500);
 await page.waitForSelector('[data-serve=new]');
 await page.evaluate(owner=>{
  session.role=owner?'owner':'admin';
  window.copied=false;
  copyAddress=async text=>{window.copied=text.endsWith('x'.repeat(43))};
 },owner);
 const report={client_version:'1.106.6',uptime:93411,load1:0.36,memory_total:1024**3,memory_available:434*1024**2,accept_routes:true,accept_dns:true,exit_advertised:false,exit_selected:false,allow_lan:false,shields_up:false,no_snat:false,routes:['192.168.10.0/24'],route_count:1};
 const home={ip:'100.64.1.1',name:'Home gateway',id:'self1',version:'11.0.0',online:true,role:'wake',port:8092,status:'ready',report,extras:{files:true,publish:true}};
 const office={...home,id:'peer1',ip:'100.64.1.2',name:'Office',extras:{files:true},compare:{differences:[],overlaps:[]}};
 const locked={...home,id:'peer2',ip:'100.64.1.3',name:'Warehouse',status:'locked',role:'none',report:undefined};
 const state={realm:'scope1',revision:'rev1',ready:true,self:home,peers:[office,locked,{...locked,id:'peer3',name:'Temporary',ip:'100.64.1.4',online:false,status:'offline'}],choices:[office,locked],access:[]};
 await page.route('**/api/fleet',route=>route.fulfill({json:state}));
 const calls=[];
 await page.route('**/api/fleet-extra',async route=>{
  const q=route.request().postDataJSON();calls.push(q);
  assert.equal(route.request().headers()['x-csrf-token'],'test');
  const p=q.params,send=json=>route.fulfill({json});
  const volume={id:'drive1',name:'Drive 1',base:''};
  const item={name:'doc <br>.pdf',size:1024,dir:false,stamp:'stamp'};
  const upload=q.kind==='file-requests';
  const link={id:'docid',name:'doc.pdf',active:true,protected:true,available:true,domain:'files.example.test'};
  const inbound={...link,id:'upload-id',name:'Incoming',uploadMiB:65536,uploadBatch:true};
  switch(p.action){
  case 'list':{
   const entries=[item,{name:'Photos',dir:true,stamp:'folderstamp'}];
   if(usbTest&&q.source==='self1')entries.push({name:'movie.bin',size:4*1024**3,dir:false,stamp:'movieStamp'});
   if(usbTest&&q.source==='peer1')entries.splice(0,entries.length,...(p.path?[]:[{name:'Backup',dir:true,stamp:'backupStamp'}]));
   return send({volumes:[volume],entries,path:p.path,directory_stamp:'dir-'+p.path});
  }
  case 'usb-copy-batch':return send({id:'group',status:'copying',received:0,total:p.items.reduce((sum,x)=>sum+x.size,0)});
  case 'usb-copy-queue':
  case 'usb-copy-first':
  case 'usb-copy-skip':return send(q.source==='self1'?{status:'idle'}:{id:'group',status:'copying',received:512,total:2048,items:[{position:1,status:'copying'},{position:2,status:p.action==='usb-copy-skip'?'skipped':'waiting'}]});
  case 'usb-copy':return send({id:'job-usb',status:'copying',received:0,total:p.item.size});
  case 'usb-copy-status':return send({id:'job-usb',status:'copied'});
  case 'usb-copy-stop':return send({id:'job-usb',status:'stopped'});
  case 'targets':return send({targets:[{...office},{...locked}],revision:'rev'});
  case 'send':return send({id:'job',status:'sending'});
  case 'status':return send({id:'job',status:'sent'});
  case 'storage':return send({volumes:[{...volume,readable:true,used:1000,total:2000,free:900}]});
  case 'search':return send({matches:[{path:'nested/'+item.name,stamp:item.stamp,size:item.size,offset:128}]});
  case 'links':return send({revision:'lrev',links:upload?[inbound]:[link]});
  case 'copy':return send({url:'https://files.example.test/'+(upload?'u':'d')+'/'+'x'.repeat(43)});
  default:throw Error(p.action);
  }
 });
 await page.evaluate(()=>location.hash='fleet');
 await page.waitForSelector('[data-fleet-open]');
 await page.click('[data-fleet-tab=files]');
 await page.waitForSelector('.ff-all [data-ff=send]');
 return {page,calls};
}

test('Fleet files workspace copies only after a confirmed drop to an authorized Taildrop recipient',async t=>{
 const {page,calls}=await fleetFileCenter(t);
 assert.equal(await page.locator('.ff-router').count(),4);
 assert.equal(await page.locator('.ff-router:disabled').count(),2);
 assert.equal(await page.locator('[data-ff-row][draggable=true]').count(),2);
 const drop=()=>page.locator('[data-ff-row="0"] .fm-item').dragTo(page.locator('[data-ff-router="1"]'));
 await drop();
 await page.locator('#usb-manager dialog').getByText(/Office/).first().waitFor();
 assert.equal(calls.some(q=>q.params.confirm),false);
 await page.click('[data-ff=cancel]');
 await drop();
 await page.click(submit);
 await page.getByText('The recipient confirmed the Taildrop transfer.').waitFor();
 assert.deepEqual(calls.filter(q=>q.params.confirm),[
  {realm:'scope1',source:'self1',kind:'files',params:{action:'send',volume:'drive1',path:'doc <br>.pdf',stamp:'stamp',target:'peer1',revision:'rev',confirm:true}}
 ]);
 await page.click('[data-ff-router="1"]');
 await page.waitForSelector('.ff-all [data-ff=send]');
 assert.equal(calls.at(-1).source,'peer1');
 assert.equal(await page.locator('[data-ff=create]').count(),0);
});

test('USB folder drag pins a reviewed remote folder and leaves Taildrop untouched',async t=>{
 const {page,calls}=await fleetFileCenter(t,false,true);
 const drag=()=>page.locator('[data-ff-row="1"] .fm-item').dragTo(page.locator('[data-ff-router="1"]'));
 await drag();
 await page.locator('dialog [data-ff=dir0]').waitFor();
 await page.click('dialog [data-ff=cancel]');
 assert.equal(calls.some(q=>q.params.confirm),false);
 await drag();
 await page.click('dialog [data-ff=dir0]');
 await page.locator('dialog [data-ff=copy-summary]').getByText('/Backup/Photos').waitFor();
 assert.equal(calls.some(q=>q.params.confirm),false);
 await page.click('dialog [data-ff=confirm-copy]');
 await page.waitForSelector('[data-ff=show-copy]');
 assert.deepEqual(calls.filter(q=>q.params.confirm),[{
  source:'peer1',realm:'scope1',kind:'files',params:{action:'usb-copy',source:'self1',
   item:{volume:'drive1',path:'Photos',stamp:'folderstamp',directory:true,size:0},
   volume:'drive1',path:'Backup',stamp:'dir-Backup',confirm:true}
 }]);
 assert.equal(calls.some(q=>q.params.action==='targets'),false);
 await page.click('[data-ff=show-copy]');
 await page.waitForSelector('[data-ff-router="1"][aria-pressed=true]');
 await page.locator('.ff-all .fm-path').getByText('/Backup',{exact:true}).waitFor();
 assert.equal(calls.at(-1).params.path,'Backup');
});

test('USB large file drag and mobile button exclude inaccessible nodes and only submit after review',async t=>{
 const {page,calls}=await fleetFileCenter(t,true,true);
 const row=page.locator('[data-ff-row="2"]');
 assert.equal(await row.locator('[data-ff=send]').count(),0);
 await row.locator('.fm-item').dragTo(page.locator('[data-ff-router="1"]'));
 await page.waitForSelector('dialog [data-ff=confirm-copy]:enabled');
 await page.click('dialog [data-ff=cancel]');
 await page.setViewportSize({width:320,height:780});
 await row.locator('[data-ff=copy-usb]').click();
 assert.equal(await page.locator('dialog [data-ff=receiver] option').count(),2);
 assert.ok(await page.isDisabled('dialog [data-ff=confirm-copy]'));
 await page.selectOption('dialog [data-ff=receiver]','0',{force:true});
 await page.waitForSelector('dialog [data-ff=confirm-copy]:enabled');
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false);
 assert.equal(calls.some(q=>q.params.confirm),false);
 await page.click('dialog [data-ff=confirm-copy]');
 await page.click('[data-ff=stop-copy]');
 await page.getByText('Копирование остановлено.').waitFor();
 const changes=calls.filter(q=>q.params.confirm);
 assert.equal(changes[0].params.item.size,4*1024**3);
 assert.deepEqual(changes[1].params,{action:'usb-copy-stop',id:'job-usb',confirm:true});
});

test('Fleet files workspace sums readable disks and finds files across granted sources',async t=>{
 const {page,calls}=await fleetFileCenter(t);
 await page.click('[data-ff-tab=storage]');
 await page.waitForSelector('[data-ff=totals] dd');
 assert.equal(await page.locator('.ff-volume progress[value="50"]').count(),2);
 assert.match(await page.textContent('[data-ff=totals]'),/· 2/);
 await page.click('[data-ff-tab=search]');
 await page.fill('[data-ff=term]','doc');
 await page.click('form.ff-tools button[type=submit]');
 await page.waitForSelector('[data-ff-line="1"]');
 assert.equal(await page.locator('[data-ff=rows] br').count(),0);
 assert.deepEqual(calls.filter(q=>q.params.action==='search').map(q=>q.source),['self1','peer1']);
 assert.ok(calls.every(q=>q.kind==='files'&&['self1','peer1'].includes(q.source)));
 await page.locator('[data-ff-line="1"] [data-ff=open]').click();
 await page.waitForSelector('.ff-highlight');
 assert.equal(calls.at(-1).source,'peer1');
 assert.equal(calls.at(-1).params.path,'nested');
 assert.equal(calls.at(-1).params.offset,128);
});

test('Fleet files workspace hides unauthorized publications and resolves URLs only on demand',async t=>{
 const {page,calls}=await fleetFileCenter(t);
 await page.click('[data-ff-tab=links]');
 await page.waitForSelector('[data-ff-line="0"]');
 assert.equal(calls.filter(q=>q.params.action==='links').length,1);
 assert.ok(calls.every(q=>q.kind==='files'&&q.source==='self1'&&q.params.action!=='copy'));
 await page.fill('[data-ff=find]','different');
 assert.equal(await page.locator('[data-ff-line]').count(),0);
 await page.fill('[data-ff=find]','Doc');
 await page.click('.ff-all [data-ff=copy]');
 await page.waitForFunction(()=>window.copied);
 assert.deepEqual(calls.at(-1).params,{action:'copy',id:'docid',revision:'lrev'});
 assert.ok(!(await page.innerHTML('.ff-all')).includes('x'.repeat(43)));
 await page.click('[data-ff=manage]');
 await page.waitForSelector('[data-ff-link].ff-highlight');
});

test('Fleet files workspace keeps large uploads separate and mobile views within the screen',async t=>{
 const {page,calls}=await fleetFileCenter(t,true);
 await page.setViewportSize({width:360,height:780});
 for(const view of ['manager','storage','search','links']){
  if(view!=='manager')await page.click('[data-ff-tab='+view+']');
  await page.waitForSelector({manager:'[data-ff=send]',storage:'[data-ff=totals] dd',search:'[data-ff=term]',links:'[data-ff-line="1"]'}[view]);
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),view);
 }
 await page.fill('[data-ff=find]','Incoming');
 await page.click('.ff-all [data-ff=copy]');
 await page.waitForFunction(()=>window.copied);
 assert.equal(calls.at(-1).kind,'file-requests');
 assert.equal(calls.at(-1).params.id,'upload-id');
});

test('Fleet files workspace refuses a changed drop target without losing the source',async t=>{
 const {page,calls}=await fleetFileCenter(t);
 await page.route('**/api/fleet-extra',route=>{
  const q=route.request().postDataJSON();
  if(q.params.action!=='targets')return route.fallback();
  return route.fulfill({json:{targets:[{id:'peer1',ip:'100.64.1.20',name:'Office'}],revision:'rev'}});
 });
 await page.locator('[data-ff-row="0"] .fm-item').dragTo(page.locator('[data-ff-router="1"]'));
 await page.locator('#usb-manager dialog').getByText(/not a Taildrop recipient/).waitFor();
 assert.equal(await page.isVisible(submit),false);
 await page.click('[data-ff=cancel]');
 assert.equal(await page.locator('[data-ff-router="0"]').getAttribute('aria-pressed'),'true');
 assert.ok(calls.every(q=>!q.params.confirm));
});

test('Fleet files workspace continues bounded scans with separate cursors and cancels stale lookups',async t=>{
 const {page}=await fleetFileCenter(t);
 const seen={self1:0,peer1:0};
 await page.route('**/api/fleet-extra',route=>{
  const {params:p,source}=route.request().postDataJSON();
  if(p.action!=='search')return route.fallback();
  const index=seen[source]++;
  assert.equal(p.cursor,index?source+'_'+index:undefined);
  return route.fulfill({json:{matches:[{path:source+'/doc-'+index,stamp:'stamp',size:1024,offset:0}],cursor:index<4?source+'_'+(index+1):undefined}});
 });
 await page.click('[data-ff-tab=search]');
 await page.fill('[data-ff=term]','doc');
 await page.click('form.ff-tools button[type=submit]');
 await page.waitForSelector('[data-ff=more]');
 assert.deepEqual(seen,{self1:4,peer1:4});
 await page.click('[data-ff=more]');
 await page.waitForSelector('[data-ff-line="9"]');
 assert.equal(await page.locator('[data-ff=more]').isVisible(),false);
 assert.deepEqual(seen,{self1:5,peer1:5});
 await page.fill('[data-ff=term]','updated');
 assert.equal(await page.locator('[data-ff-line]').count(),0);
 await page.fill('[data-ff=term]','/etc/');
 await page.click('form.ff-tools button[type=submit]');
 await page.getByText(/without its path/).waitFor();
 assert.deepEqual(seen,{self1:5,peer1:5});
});

test('Batch USB copy and queue controls pin device, operation and original file position',async t=>{
 const {page,calls}=await fleetFileCenter(t,false,true);
 await page.setViewportSize({width:360,height:740});
 const key=x=>'.ff-all [data-ff="'+x+'"]';
 await page.check(key('select-batch'));
 const entries=page.locator(key('batch-file'));
 assert.equal(await entries.count(),2);
 await entries.nth(1).check();
 assert.equal(await page.isDisabled(key('batch-copy')),true);
 await entries.first().check();
 await page.click(key('batch-copy'));
 await page.selectOption(key('receiver'),'0');
 await page.waitForSelector(key('confirm-copy')+':enabled');
 assert.match(await page.textContent(key('copy-summary')),/movie.bin/);
 assert.equal(calls.some(q=>q.params.confirm),false);
 await page.click(key('confirm-copy'));
 await page.waitForSelector(key('progress'));
 const sent=calls.find(q=>q.params.action==='usb-copy-batch');
 assert.equal(sent.source,'peer1');
 assert.equal(sent.params.source,'self1');
 assert.deepEqual(sent.params.items.map(x=>x.path),['doc <br>.pdf','movie.bin']);
 await page.click('[data-ff-tab=queues]');
 await page.waitForSelector(key('first1'));
 assert.deepEqual(calls.filter(q=>q.params.action==='usb-copy-queue').map(q=>q.source),['self1','peer1']);
 await page.click(key('first1'));
 await page.click(key('skip1'));
 await page.locator('.ff-all').getByText(/Skipped/).waitFor();
 assert.deepEqual(calls.at(-1).params,{action:'usb-copy-skip',id:'group',position:2,confirm:true});
 assert.equal(calls.at(-1).source,'peer1');
 assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
});

test('Remote copy URLs reflect expiry, trash and pending states, folders use browse links',async t=>{
 const p=await browser(t,true,true);
 await p.evaluate(()=>{
  const base={file:'archive',id:'a'.repeat(48),base:'https://files.example.test',verified:true,until:0};
  ff.replicas=[{},{folder:true},{catalog:true,until:Math.ceil(Date.now()/1000)+3600},{pending:true},{cloudPending:true},{trashUntil:99},{until:12},{verified:false}]
   .map((x,i)=>({...base,...x,file:'archive-'+i}));
 });
 await p.click('[data-ff=replicas]');
 const url='https://files.example.test/tsk-download/'+'a'.repeat(48);
 const value=()=>p.textContent('[data-ff=replica-url]');
 assert.equal(await value(),url);
 for(let i=1;i<8;i++){
  await p.selectOption('dialog select[name=item]',String(i));
  if(i<3)assert.equal(await value(),url+'?browse=1');
  else assert.ok(!(await value()).includes('tsk-download'));
 }
 assert.ok(!await p.isChecked('dialog [name=confirmed]'));
 assert.deepEqual(await p.evaluate(()=>ff.log.filter(x=>x.kind==='replicas').map(x=>x.action)),['view']);
});
