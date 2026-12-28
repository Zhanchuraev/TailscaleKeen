const {test,assert,fixture,fits,revision,review,submit}=require('./route-fixture.cjs');
async function open(t,width,lang,role='owner'){
 const result=await fixture(t,{width,lang,publish:true,catalog:true,version:'3.0.0',overrides:{catalog:[
  {kind:'list',name:'DNS',enabled:false,policy:'',entries:['docs.example.org','8.8.8.0/24','2606:4700::/32']},
  {kind:'list',name:'Test',enabled:false,policy:'',entries:['docs.example.org','8.8.8.8/32','2606:4700:1::/48']}
 ]}});
 const {page}=result;
 await page.route('**/api/session',r=>r.fulfill({json:{configured:true,authenticated:true,user:'fixture',csrf:'fixture',version:'3.0.0',role}}));
 const dashboard=await page.evaluate(()=>data);
 dashboard.route_groups=true;
 await page.route('**/api/dashboard',r=>r.fulfill({json:dashboard}));
 const calls=[],view={revision,realm:revision,peers:[{id:'home',name:'Keen',ip:'100.64.0.2'}],managers:[],allow:[],drafts:{}};
 const lists=[{name:'Video <x>',entries:['video.example.org','1.1.1.1/32']}];
 await page.route('**/api/route-sync',r=>{
  const q=r.request().postDataJSON();calls.push(q);
  assert.equal(r.request().headers()['x-csrf-token'],'fixture');
  const respond=json=>r.fulfill({json});
  if(q.op==='view')return respond(view);
  if(q.op==='preview')return respond({receipt:revision,lists});
  if(q.op==='save'){
   assert.equal(q.receipt,revision);assert.equal(q.confirm,true);
   view.drafts[revision]={lists,spec:q.spec,changed:1711111111};
   return respond({saved:true});
  }
  if(q.op==='pause'){view.drafts[revision].spec.hours=0;return respond({saved:true})}
  return r.fulfill({status:403,json:{error:'denied'}});
 });
 await page.reload();await page.waitForSelector('#public-routes-form');
 return {...result,calls,view};
}
test('no peer available blocks both exchange actions but allows HTTPS',async t=>{
 const {page,view,calls}=await open(t,320,'ru');
 view.peers=[];
 await page.click('#route-sync>summary');
 await page.waitForSelector('[data-sync-kind]');
 for(const mode of ['pull','push']){
  await page.selectOption('[data-sync-kind]',mode);
  assert.match(await page.innerText('[data-sync-names]'),/Нет доступных роутеров/);
  assert.ok(await page.isDisabled('[data-sync-load]'));
  assert.ok(await page.isDisabled('[data-sync-preview]'));
 }
 await page.selectOption('[data-sync-kind]','url');
 assert.ok(await page.isEnabled('[data-sync-preview]'));
 assert.deepEqual(calls.map(q=>q.op),['view']);
});
for(const [width,lang] of [[320,'ru'],[390,'en'],[1024,'ru'],[1440,'en']])test('list inbox only stages after preview at '+width,async t=>{
 const {page,calls,state}=await open(t,width,lang);
 assert.equal(calls.length,0);
 await page.click('#route-sync>summary');
 await page.click('[data-sync-check]');
 assert.match(await page.innerText('[data-sync-conflicts]'),/· 3/);
 await page.fill('[data-sync-name]','Video <x>');
 await page.fill('[data-sync-url]','https://example.org/list.txt');
 await page.selectOption('[data-sync-hours]','6');
 await page.click('[data-sync-preview]');
 await page.waitForSelector('[data-sync-save]');
 assert.deepEqual(calls.map(q=>q.op),['view','preview']);
 await page.fill('[data-sync-name]','Changed');
 assert.equal(await page.locator('[data-sync-save]').count(),0);
 await page.fill('[data-sync-name]','Video <x>');
 await page.click('[data-sync-preview]');
 await page.locator('[data-sync-save]').evaluate(b=>{b.click();b.click()});
 await page.click('[data-sync-draft] summary');
 assert.equal(calls.filter(q=>q.op==='save').length,1);
 assert.equal(await page.locator('#route-sync x').count(),0);
 await page.click('[data-use]');
 await page.waitForSelector('[data-edit="2"]');
 assert.equal(state.plans.length,0);
 assert.equal(await page.locator('[data-enable]').count(),0);
 if(lang==='en')assert.doesNotMatch(await page.innerText('#route-sync'),/[а-яё]/i);
 for(const theme of ['light','dark']){
  await page.evaluate(theme=>applyTheme(theme),theme);
  await fits(page);
 }
 await page.click(submit);await review(page);
 const {params}=state.plans.at(-1);
 assert.equal(params.catalog.length,3);assert.equal(params.enabled,false);assert.deepEqual(params.entries,[]);
});
test('route exchange unavailable to secondary panel administrators',async t=>{
 const {page,calls}=await open(t,1024,'en','admin');
 assert.equal(await page.locator('#route-sync').count(),0);
 assert.equal(calls.length,0);
});
test('dynamic subnet groups only include matching allowed rows',async t=>{
 const {page,state}=await open(t,390,'en');
 await page.click('#pub-receive');
 await page.click('#pub-add-group');
 await page.fill('[name=groupName]','Office');
 await page.selectOption('[name=scope]','subnet');
 await page.selectOption('[name=source]','off');
 await page.fill('[name=lanPrefix]','1.1.1.0/24');
 await page.click('.pub-dialog [type=submit]');
 assert.match(await page.innerText('.pub-dialog .dialog-error'),/private/);
 await page.fill('[name=lanPrefix]','192.168.10.5/32');
 assert.match(await page.innerText('#pub-count'),/1 \/ 2/);
 await page.click('.pub-dialog [type=submit]');
 await page.click('#receiver-form [type=submit]');
 await review(page);
 const [group]=state.plans.at(-1).params.public_groups;
 assert.equal(group.scope,'subnet');
 assert.deepEqual(group.members,['192.168.10.5/32']);
});

test('combined web subscription remains a preview, with exclusions and a separate undo',async t=>{
 const {page,calls,state}=await open(t,390,'ru');
 await page.click('#route-sync>summary');
 await page.fill('[data-sync-name]','Video');
 await page.fill('[data-sync-url]','https://example.org/list.txt');
 await page.click('.sync-merge>summary');
 await page.fill('[data-sync-extra]','geosite video https://example.org/site.dat\nhttps://example.org/second.txt');
 await page.fill('[data-sync-exclude]','example.com\n8.8.8.8');
 await page.click('[data-sync-preview]');
 await page.waitForSelector('[data-sync-save]');
 assert.deepEqual(calls.at(-1).spec.extra,[{format:'geosite',group:'VIDEO',url:'https://example.org/site.dat'},{url:'https://example.org/second.txt'}]);
 assert.deepEqual(calls.at(-1).spec.exclude,['example.com','8.8.8.8']);
 await page.route('**/api/route-sync',r=>r.fulfill({json:{realm:revision,versions:[{changed:1740000000,catalog:[{name:'Previous',kind:'list',enabled:false,policy:'',entries:['example.org']}]}]}}));
 await page.click('[data-sync-versions]>summary');
 await page.click('[data-sync-archive]>details>summary');
 page.once('dialog',d=>d.accept());
 await page.click('[data-undo]');
 await page.waitForFunction(()=>document.querySelector('[data-sync-status]').textContent.includes('Версия загружена'));
 assert.equal(state.plans.length,0);
 assert.equal(calls.length,2);
});
