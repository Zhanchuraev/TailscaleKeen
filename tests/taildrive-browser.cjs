const {test}=require('node:test');
const assert=require('node:assert/strict');
const {fixture,capture}=require('./serve-browser.cjs');
const volume='a'.repeat(64);

async function panel(t,lang,overrides={}){
 const run=await fixture(t,lang),{page,lan}=run;
 page.setDefaultTimeout(7500);
 const state={revision:'dav1',ip:lan.ip,ready:true,suggest:{dav:18091},rules:[],peers:lan.peers,native:{reason:'permission'},...overrides};
 await page.route('**/api/taildrop',route=>route.fulfill({json:{revision:'b'.repeat(64),files:[],targets:[]}}));
 await page.route('**/api/taildrive',route=>route.fulfill({json:state}));
 await page.route('**/api/share-usb-list',route=>{
  assert.equal(route.request().headers()['x-csrf-token'],'test');
  const q=route.request().postDataJSON();
  return route.fulfill({json:{volumes:[{id:volume,name:'USB',base:''}],entries:q.volume&&!q.path?[{name:'Media',dir:true,size:0}]:[],path:q.path}});
 });
 await page.evaluate(()=>location.hash='files');
 await page.click('[data-file-tab=taildrive]');
 await page.waitForSelector('[data-drive=new]');
 return run;
}
async function selectFolder(page){
 await page.click('[data-usb-item="0"]');
 await page.click('[data-usb=choose]');
}
test('WebDAV explicitly grants selected devices access, starts off and requires review',async t=>{
 const {page,plans,applied}=await panel(t,'ru');
 assert.match(await page.textContent('#drive-content'),/drive:share/);
 assert.equal(await page.locator('[data-drive=native-add]').count(),0);
 await page.click('[data-drive=new]');
 await page.fill('input[name=title]','Фото');
 await selectFolder(page);
 const submit='#serve-form [type=submit]';
 assert.equal(await page.isDisabled(submit),true);
 assert.equal(await page.isChecked('[name=enabled]'),false);
 await page.selectOption('[data-right="0"]','ro');
 await page.selectOption('[data-right="1"]','add');
 await page.check('[name=enabled]');
 await capture(page,'drive');
 for(const width of [320,390,800,1024,1440]){
  await page.setViewportSize({width,height:900});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true,'overflow '+width);
  if(width===390)await capture(page,'drive-mobile');
 }
 await page.click(submit);
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'service-share',params:{operation:'save',revision:'dav1',rule:{id:'',name:'Фото',port:18091,kind:'webdav',volume,path:'Media',peers:['p1','p2'],writers:['p2'],enabled:true}}}]);
 assert.deepEqual(applied,[]);
 await page.click('#confirm-apply');
 await page.waitForSelector('#serve-form',{state:'detached'});
 assert.deepEqual(applied,[{plan_id:'review'}]);
});
test('Native Taildrive requires a separate confirmation and keeps other shares read-only',async t=>{
 const {page,plans,applied}=await panel(t,'en',{native:{ready:true,revision:'native1',shares:[{name:'<b>other</b>',owned:false},{name:'our',owned:true}]}});
 assert.equal(await page.locator('[data-drive=native-remove]').count(),1);
 assert.equal(await page.locator('.drive-native strong b').count(),0);
 await page.click('[data-drive=native-add]');
 await page.fill('input[name=title]','gallery');
 await selectFolder(page);
 const submit='#serve-form [type=submit]';
 assert.equal(await page.isDisabled(submit),true);
 await page.check('[name=consent]');
 await page.click(submit);
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'taildrive',params:{operation:'add',revision:'native1',name:'gallery',volume,path:'Media',confirm:true}}]);
 assert.deepEqual(applied,[]);
});
for(const lang of ['ru','en'])test('Orphaned Taildrive reservation can only be cleared through a review · '+lang,async t=>{
 const pending={name:'photos',path:'Docs/<img src=u>'+('a'.repeat(140)),mark:'b'.repeat(64)};
 const {page,plans,applied}=await panel(t,lang,{native:{ready:true,revision:'native1',shares:[],pending:[pending]}});
 await page.getByRole('heading',{name:lang==='ru'?'Требуется сверка':'Review required'}).waitFor();
 assert.equal(await page.locator('.drive-native img, [data-drive=native-remove]').count(),0);
 for(const width of [320,390,1024,1440]){
  await page.setViewportSize({width,height:800});
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 }
 await page.click('[data-drive=native-reconcile]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'taildrive',params:{operation:'reconcile',revision:'native1',name:'photos',mark:pending.mark}}]);
 await page.click('#confirm [value=cancel]');
 assert.deepEqual(applied,[]);
 await page.click('[data-drive=native-reconcile]');
 await page.click('#confirm-apply');
 await page.waitForSelector('#confirm[open]',{state:'hidden'});
 assert.deepEqual(applied,[{plan_id:'review'}]);
});
test('WebDAV removal and disable refer to the current revision and preserve files',async t=>{
 const rule={id:'r1',kind:'webdav',name:'Photos',port:18091,volume,path:'Media',peers:['p1','p2'],writers:['p2'],enabled:true};
 const {page,plans,applied}=await panel(t,'en',{rules:[{rule,active:true}]});
 await page.click('[data-drive=edit]');
 assert.equal(await page.inputValue('[data-right="0"]'),'ro');
 assert.equal(await page.inputValue('[data-right="1"]'),'add');
 await page.click('[data-drive=cancel]');
 for(const [op,operation] of [['toggle','disable'],['remove','remove']]){
  await page.click('[data-drive='+op+']');
  await page.waitForSelector('#confirm[open]');
  assert.deepEqual(plans.at(-1),{action:'service-share',params:{operation,revision:'dav1',id:'r1'}});
  await page.click('#confirm [value=cancel]');
 }
 assert.deepEqual(applied,[]);
});
