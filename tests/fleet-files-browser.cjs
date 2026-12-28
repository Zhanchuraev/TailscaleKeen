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
