const {test}=require('node:test');
const assert=require('node:assert/strict');
const {fixture,capture}=require('./serve-browser.cjs');

const usb='a'.repeat(64);
async function shares(t,proxy=false,lang='en',overrides={}){
 const run=await fixture(t,lang),{page,lan}=run,tab=proxy?'proxies':'shares';
 page.setDefaultTimeout(7500);
 const state={revision:'abc',proxies:proxy,ready:true,full:false,ip:lan.ip,peers:lan.peers,rules:[],suggest:{usb:18090,socks5:11080,'http-proxy':13128},...overrides};
 await page.route('**/api/service-'+tab,route=>route.fulfill({json:state}));
 await page.route('**/api/share-usb-list',route=>{
  const r=route.request();
  assert.equal(r.method(),'POST');
  assert.equal(r.headers()['x-csrf-token'],'test');
  const {volume,path}=r.postDataJSON();
  const entries=!volume?[]:path?[{name:'index.html',dir:false,size:26}]:[{name:'Media',dir:true,size:0},{name:'sample <a>.txt',dir:false,size:15}];
  return route.fulfill({json:{volumes:[{id:usb,name:'USB · 123ABC',base:''}],entries,path}});
 });
 await page.click('[data-serve-tab='+tab+']');
 await page.waitForSelector('[data-share=new]');
 return run;
}

test('USB file is opt-in and needs explicit peers and confirmation',async t=>{
 const {page,plans,applied}=await shares(t,false,'ru');
 await page.click('[data-share=new]');
 await page.fill('input[name=title]','Документ');
 await page.click('[data-usb-item="1"]');
 assert.equal(await page.locator('[data-usb-item="1"] a').count(),0);
 assert.equal(await page.isDisabled('#serve-form [type=submit]'),true);
 assert.equal(await page.isChecked('[name=enabled]'),false);
 await page.check('[name=peers][value=p1]');
 await page.check('[name=enabled]');
 assert.match(await page.textContent('.serve-preview output'),/100\.64\.1\.1:18090/);
 await capture(page,'shares');
 for(const width of [320,390,800,1024,1440]){
  await page.setViewportSize({width,height:900});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true,'overflow '+width);
  if(width===390)await capture(page,'shares-mobile');
 }
 await page.click('#serve-form [type=submit]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'service-share',params:{operation:'save',revision:'abc',rule:{id:'',name:'Документ',port:18090,kind:'file',volume:usb,path:'sample <a>.txt',peers:['p1'],enabled:true}}}]);
 assert.deepEqual(applied,[]);
 await page.click('#confirm-apply');
 await page.waitForSelector('#serve-form',{state:'detached'});
 assert.deepEqual(applied,[{plan_id:'review'}]);
});

test('Switching to a site clears the file and only accepts a directory',async t=>{
 const {page,plans}=await shares(t);
 await page.click('[data-share=new]');
 await page.fill('[name=title]','Site');
 await page.check('[name=peers][value=p2]');
 await page.click('[data-usb-item="1"]');
 await page.selectOption('[name=kind]','site');
 await page.waitForSelector('[data-usb-item="0"]');
 assert.equal(await page.isDisabled('#serve-form [type=submit]'),true);
 assert.equal(await page.locator('[data-usb-item="1"]').count(),0);
 await page.click('[data-usb-item="0"]');
 await page.click('[data-usb=choose]');
 await page.click('#serve-form [type=submit]');
 await page.waitForSelector('#confirm[open]');
 assert.equal(plans[0].params.rule.path,'Media');
 assert.equal(plans[0].params.rule.kind,'site');
 assert.equal(plans[0].params.rule.enabled,false);
});

test('SOCKS and HTTP suggestions follow type and preserve a custom port',async t=>{
 const {page,plans}=await shares(t,true);
 await page.click('[data-share=new]');
 assert.equal(await page.inputValue('[name=port]'),'11080');
 await page.selectOption('[name=kind]','http-proxy');
 assert.equal(await page.inputValue('[name=port]'),'13128');
 await page.fill('[name=port]','12001');
 await page.selectOption('[name=kind]','socks5');
 assert.equal(await page.inputValue('[name=port]'),'12001');
 await page.fill('[name=title]','Home');
 await page.check('[name=peers][value=p2]');
 await page.check('[name=peers][value=p1]');
 await page.check('[name=enabled]');
 assert.equal(await page.locator('[data-usb=volume]').count(),0);
 await capture(page,'http-proxy');
 await page.click('#serve-form [type=submit]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans[0].params.rule,{id:'',name:'Home',port:12001,kind:'socks5',volume:'',path:'',peers:['p1','p2'],enabled:true});
});

test('Entware only creates its dedicated folder after confirmation and preserves the draft',async t=>{
 const {page,plans}=await shares(t);
 let calls=0;
 await page.route('**/api/share-usb-list',route=>route.fulfill({json:{volumes:[{id:usb,name:'USB',base:'share/tsk-public'}],setup:!calls,path:'share/tsk-public',entries:[]}}));
 await page.route('**/api/share-usb-prepare',route=>{
  assert.equal(route.request().headers()['x-csrf-token'],'test');
  assert.deepEqual(route.request().postDataJSON(),{volume:usb,confirm:true});
  calls++;
  return route.fulfill({json:{ok:true}});
 });
 await page.click('[data-share=new]');
 await page.fill('[name=title]','Draft');
 page.once('dialog',d=>d.dismiss());
 await page.click('[data-usb=prepare]');
 assert.equal(calls,0);
 page.once('dialog',d=>d.accept());
 await page.click('[data-usb=prepare]');
 await page.waitForSelector('[data-usb=prepare]',{state:'detached'});
 assert.equal(calls,1);
 assert.deepEqual(plans,[]);
 assert.equal(await page.inputValue('[name=title]'),'Draft');
 assert.equal(await page.isChecked('[name=enabled]'),false);
});

test('Inactive USB rule can be revoked while the drive is missing',async t=>{
 const rule={id:'u1',name:'Drive',port:18090,kind:'folder',volume:usb,path:'Media',peers:['p1'],enabled:true};
 const {page,plans}=await shares(t,false,'en',{ready:false,rules:[{rule,active:false}]});
 assert.equal(await page.locator('[data-share=copy]').count(),0);
 await page.click('[data-share=toggle]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans[0].params,{operation:'disable',id:'u1',revision:'abc'});
});
