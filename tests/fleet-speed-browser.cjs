const {test}=require('node:test');
const assert=require('node:assert/strict');
const {fixture}=require('./serve-browser.cjs');
const realm='f'.repeat(64),source='remote1';
const result={source,realm,at:1750000000,upload_us:500000,download_us:250000,bytes:4194304,before:'derp',after:'direct'};
async function open(t,{lang='en',role='admin',version='1.49.0',reply}={}){
 const {page}=await fixture(t,lang);
 const report={client_version:'1.106.6',uptime:93411,load1:0.36,memory_total:1024**3,memory_available:434*1024**2,routes:[],route_count:0,clients:[],client_count:0};
 const self={id:'local1',ip:'100.64.1.1',name:'Home gateway',version:'1.49.0',online:true,role:'wake',port:8092,status:'ready',report};
 const peer={...self,id:source,ip:'100.64.1.2',name:'Office',version,role,extras:{}};
 const calls=[];
 page.setDefaultTimeout(5000);
 await page.route('**/api/fleet',route=>route.fulfill({json:{realm,revision:'r1',ready:true,self,peers:[peer],choices:[peer],access:[]}}));
 await page.route('**/api/fleet-read',route=>route.fulfill({json:route.request().postDataJSON().source===source?peer:self}));
 await page.route('**/api/fleet-speed',route=>{
  const r=route.request();
  calls.push({method:r.method(),csrf:r.headers()['x-csrf-token'],data:r.postDataJSON()});
  return reply?reply(route):route.fulfill({json:result});
 });
 await page.evaluate(()=>location.hash='fleet');
 await page.click('[data-fleet-open=remote1]');
 await page.waitForSelector('[data-fleet-view=clients]');
 if(role==='admin')await page.click('[data-fleet-view=speed]');
 return {page,calls};
}
for(const lang of ['ru','en'])test('speed is manual, confirmed and bound to the selected peer, '+lang,async t=>{
 const {page,calls}=await open(t,{lang});
 const check=page.locator('[data-speed-check]'),confirm=page.locator('[data-speed-confirm]');
 await check.click();
 assert.match(await confirm.innerText(),/4 (МиБ|MiB)/);
 await page.click('[data-speed-back]');
 assert.equal(await confirm.isVisible(),false);
 await check.click();
 assert.deepEqual(calls,[]);
 await page.click('[data-speed-start]');
 const stats=page.locator('[data-speed-result]');
 await stats.waitFor();
 assert.deepEqual(calls,[{method:'POST',csrf:'test',data:{realm,source,confirm:true}}]);
 assert.match(await stats.innerText(),/67[.,]11/);
 assert.match(await stats.innerText(),/134[.,]22/);
 assert.match(await stats.innerText(),/DERP/);
 assert.match(await stats.innerText(),lang==='ru'?/Напрямую/:/Direct/);
 for(const width of [320,390,900,1440]){
  await page.setViewportSize({width,height:820});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true,'overflow '+width);
 }
 await page.click('[data-fleet-view=clients]');
 await page.click('[data-fleet-view=speed]');
 assert.equal(await stats.count(),0);
 assert.equal(calls.length,1);
});
test('Speed shortcut navigates only and is hidden on local, older and restricted panels',async t=>{
 for(const [role,version,eligible] of [['admin','1.49.0',true],['manage','1.49.0',false],['admin','1.48.0',false]]){
  const {page,calls}=await open(t,{role,version});
  await page.click('[data-fleet-back]');
  for(const tab of ['routers','performance']){
   await page.click('[data-fleet-tab='+tab+']');
   await page.click('[data-router=remote1] summary');
   const button=page.locator('[data-fleet-quick=speed]');
   assert.equal(await button.count(),Number(eligible));
   assert.equal(await page.locator('[data-router=remote1] [data-fleet-quick=control]').count(),Number(role==='admin'));
   assert.equal(await page.locator('[data-router=local1] [data-fleet-quick=control]').count(),1);
   assert.equal(await page.locator('[data-router=local1] [data-fleet-quick=speed]').count(),0);
   if(eligible){
    await button.click();
    await page.waitForSelector('[data-speed-check]');
    await page.click('[data-speed-check]');
    await page.click('[data-speed-back]');
    await page.click('[data-fleet-back]');
   }
   assert.deepEqual(calls,[]);
  }
 }
});
test('speed transfer requires admin rights and compatible peer',async t=>{
 const limited=await open(t,{role:'manage'});
 assert.equal(await limited.page.locator('[data-fleet-view=speed]').count(),0);
 const old=await open(t,{version:'1.48.0'});
 assert.match(await old.page.locator('[data-speed-legacy]').innerText(),/1.49.0/);
 assert.equal(await old.page.locator('[data-speed-check]').count(),0);
 assert.deepEqual(old.calls,[]);
});
test('reject stale measurements and never auto-retry a busy peer',async t=>{
 let n=0;
 const {page,calls}=await open(t,{reply:route=>++n===1?route.fulfill({json:{...result,source:'unrelated'}}):route.fulfill({status:429,json:{error:'busy'}})});
 for(const msg of [/Test incomplete/,/less than a minute/]){
  await page.click('[data-speed-check]');
  await page.click('[data-speed-start]');
  await page.locator('[data-speed-status]').filter({hasText:msg}).waitFor();
  assert.equal(await page.locator('[data-speed-result]').count(),0);
 }
 assert.equal(calls.length,2);
});
test('cancel and leaving speed tab abort requests, late data cannot populate another view',async t=>{
 const pending=[];
 const {page,calls}=await open(t,{reply:route=>new Promise(done=>pending.push(()=>route.fulfill({json:result}).catch(()=>{}).finally(done)))});
 for(const selector of ['[data-speed-stop]','[data-fleet-view=routes]']){
  await page.click('[data-speed-check]');
  const req=page.waitForRequest('**/api/fleet-speed');
  await page.click('[data-speed-start]');
  await req;
  const abort=page.waitForEvent('requestfailed',{predicate:r=>r.url().endsWith('/api/fleet-speed')});
  await page.click(selector);
  await abort;
  await pending.shift()();
  assert.equal(await page.locator('[data-speed-result]').count(),0);
 }
 assert.equal(calls.length,2);
});
