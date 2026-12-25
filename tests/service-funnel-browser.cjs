const {test}=require('node:test');
const assert=require('node:assert/strict');
const {fixture,capture}=require('./serve-browser.cjs');

async function funnel(t,lang,data){
 const result=await fixture(t,lang),{page}=result;
 await page.route('**/api/service-funnel',route=>{
  assert.equal(route.request().method(),'GET');
  return route.fulfill({json:{rules:[],reason:'',ports:[443,10000],dns:'router.example.ts.net',revision:'f1',...data}});
 });
 await page.click('[data-serve-tab=funnel]');
 await page.waitForSelector('[data-funnel=reload]');
 return result;
}

test('Headscale and unverified clients never offer public access',async t=>{
 const state={reason:'headscale',ports:[]};
 const {page,plans,applied}=await funnel(t,'ru',state);
 assert.match(await page.textContent('#serve-content'),/Headscale/);
 assert.equal(await page.locator('[data-funnel=new]').count(),0);
 await capture(page,'funnel-headscale');
 state.reason='permission';
 await page.click('[data-funnel=reload]');
 await page.getByText('Для этого узла не подтверждено',{exact:false}).waitFor();
 assert.equal(await page.locator('[data-funnel=new]').count(),0);
 assert.deepEqual(plans,[]);
 assert.deepEqual(applied,[]);
});

test('public access is opt-in for one exact target, then reviewed before apply',async t=>{
 const {page,plans,applied}=await funnel(t,'en',{});
 await page.click('[data-funnel=new]');
 const submit=page.locator('#serve-form [type=submit]'), consent=page.locator('#serve-form [name=public]');
 assert.equal(await consent.isChecked(),false);
 await page.fill('#serve-form [name=target_port]','8080');
 assert.equal(await submit.isDisabled(),true);
 assert.match(await page.textContent('#serve-form'),/Anyone on the internet/);
 assert.equal(await page.textContent('#serve-form output'),'https://router.example.ts.net/ → http://127.0.0.1:8080');
 await consent.check();
 assert.equal(await submit.isDisabled(),false);
 await page.fill('#serve-form [name=target_port]','8880');
 assert.equal(await consent.isChecked(),false);
 await page.selectOption('#serve-form [name=port]','10000',{force:true});
 assert.equal(await page.textContent('#serve-form output'),'https://router.example.ts.net:10000/ → http://127.0.0.1:8880');
 await consent.check();
 await capture(page,'funnel-consent');
 await submit.click();
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'service-funnel',params:{operation:'publish',port:10000,target_port:8880,revision:'f1',public:true}}]);
 assert.deepEqual(applied,[]);
 await page.keyboard.press('Escape');
 await page.click('[data-funnel=cancel]');
 assert.deepEqual(applied,[]);
});

test('owned links can be revoked even after Funnel access is withdrawn',async t=>{
 const {page,plans,applied}=await funnel(t,'ru',{reason:'permission',ports:[],foreign:1,
  rules:[{port:443,address:'https://router.example.ts.net/',target_port:8000}]});
 await page.setViewportSize({width:390,height:844});
 assert.equal(await page.locator('[data-funnel=new]').count(),0);
 assert.equal(await page.locator('[data-funnel=remove]').count(),1);
 assert.match(await page.textContent('#serve-content'),/изменённые правила/);
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 await page.click('[data-funnel=remove]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'service-funnel',params:{operation:'remove',port:443,revision:'f1'}}]);
 assert.deepEqual(applied,[]);
});
