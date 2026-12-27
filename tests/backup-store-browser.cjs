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

for(const [lang,width] of [['ru',320],['en',390],['ru',1024],['en',1440]])test('off-site schedule · '+lang+' '+width,async t=>{
 const {page,plans}=await fixture(t,lang);
 await page.setViewportSize({width,height:820});
 await page.emulateMedia({colorScheme:lang==='ru'?'dark':'light'});
 const data={enabled:false,revision:'off',realm:'network',broken:false};
 let fail=false;
 const calls=[];
 await page.route('**/api/session',r=>r.fulfill({json:{configured:true,authenticated:true,user:'owner',role:'owner',csrf:'test',version:'3.0.0'}}));
 await page.route('**/api/backups?*',r=>r.fulfill({json:{items:[]}}));
 await page.route('**/api/backup-schedule',async r=>{
  const q=r.request().postDataJSON();calls.push(q);
  if(q.op==='save'){
   Object.assign(data,{enabled:true,revision:'r1',same_profile:true,utc:q.utc,days:q.days,verified:1800000000,next:1800086400,file:'tsk-20261201T120000Z-000000000001-0123456789abcdef01234567.tskb'});
  }else if(q.op==='run'&&fail)return r.fulfill({status:409,json:{error:'changed'}});
  else if(q.op==='stop')Object.assign(data,{enabled:false,revision:'off'});
  await r.fulfill({json:data});
 });
 await page.goto('http://router.test/?lang='+lang+'&backup=scheduled#backups');
 const root=page.locator('[data-scheduled]'),field=k=>root.locator('[name=daily_'+k+']'),action=k=>root.locator('[data-remote='+k+']');
 await root.locator('summary').click();
 await field('url').fill('https://dav.example.org/store/');
 await field('user').fill('tester');
 await field('password').fill('fake WebDAV password');
 await field('passphrase').fill('archive testing password');
 await field('utc').fill('08:15');
 await field('days').fill('14');
 await action('save').click();
 assert.deepEqual(calls.map(x=>x.op),['view']);
 page.on('dialog',d=>d.accept());
 await action('save').click();
 await action('run').waitFor();
 assert.equal(calls[1].utc,'08:15');
 assert.equal(calls[1].days,14);
 assert.equal(calls[1].confirmed,true);
 assert.equal(await field('password').inputValue(),'');
 assert.equal(await field('passphrase').inputValue(),'');
 assert.ok(await root.locator('[data-schedule-info]').textContent().then(x=>x.includes('08:15')));
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),true);
 assert.equal(await page.evaluate(()=>JSON.stringify([localStorage,sessionStorage]).includes('archive testing password')),false);
 fail=true;
 await action('run').click();
 await action('run').waitFor({state:'hidden'});
 assert.deepEqual(calls.map(x=>x.op),['view','save','run']);
 await action('view').click();
 await action('stop').click();
 await action('stop').waitFor({state:'hidden'});
 assert.deepEqual(calls.map(x=>x.op),['view','save','run','view','stop']);
 assert.equal(calls[4].revision,'r1');
 assert.equal('password' in calls[4],false);
 assert.deepEqual(plans,[]);
});
