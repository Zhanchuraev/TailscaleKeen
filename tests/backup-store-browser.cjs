const {test}=require('node:test');
const assert=require('node:assert/strict');
const {fixture}=require('./serve-browser.cjs');

for(const lang of ['en','ru'])test('portable storage · '+lang,async t=>{
 const {page,plans}=await fixture(t,lang);
 await page.setViewportSize({width:lang==='ru'?320:1440,height:800});
 const file='tsk-20261201T120000Z-000000000001-0123456789abcdef01234567.tskb';
 const calls=[];
 await page.route('**/api/backups?*',r=>r.fulfill({json:{items:['a','b'].map(id=>({id:id.repeat(24),settings:{hostname:id},created_at:1700000000}))}}));
 await page.route('**/api/backup-store',async r=>{
  const q=r.request().postDataJSON();calls.push(q);
  const responses={options:{volumes:[{id:'disk',name:'USB'}]},save:{verified:true,file},
   verify:{verified:true,changes:[{name:'hostname',before:'Router',after:'New-router'}]},
   'local-diff':{changes:[{name:'snat',before:true,after:false}]}};
  await r.fulfill({json:responses[q.op]});
 });
 await page.evaluate(()=>location.hash='backups');
 const root=page.locator('#backup-storage');
 await root.locator('[data-local] summary').click();
 await root.locator('[data-store=local-diff]').click();
 await root.locator('[data-store-diff] p').waitFor();
 await root.locator('[data-external] summary').click();
 await root.locator('[name=volume] option').waitFor({state:'attached'});
 await root.locator('[name=passphrase]').fill('testing only passphrase');
 await root.locator('[data-store=save]').click();
 await root.locator('[data-store=verify]').click();
 await root.getByText(/New-router/).waitFor();
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),true);
 await root.locator('[data-store=import]').click();
 assert.deepEqual(calls.map(x=>x.op),['local-diff','options','save','verify']);
 assert.equal(calls[3].file,file);
 assert.deepEqual(plans,[]);
 await root.locator('[data-external] summary').click();
 await page.waitForFunction(()=>!document.querySelector('[name=passphrase]').value);
});
