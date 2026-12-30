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

for(const [lang,width] of [['ru',320],['en',1440]])test('selective router replacement and route differences · '+lang,async t=>{
 const {page,plans,applied}=await fixture(t,lang);
 await page.setViewportSize({width,height:820});
 const archive='tsk-20261201T120000Z-000000000001-0123456789abcdef01234567.tskb';
 const other=archive.replace('120000','130000');
 const calls=[];
 await page.route('**/api/backups?*',r=>r.fulfill({json:{items:[]}}));
 await page.route('**/api/fleet',async r=>{
  // The dialog is already visible while its router list is still in flight.
  await new Promise(resolve=>setTimeout(resolve,120));
  return r.fulfill({json:{ready:true,realm:'home',peers:[
   {id:'edge',name:'Edge',ip:'100.64.0.2',role:'admin',online:true,status:'ready'},
   {id:'guest',name:'Guest',ip:'100.64.0.3',role:'view',online:true,status:'ready'}]}});
 });
 await page.route('**/api/backup-store',async r=>{
  const q=r.request().postDataJSON();calls.push(q);
  const responses={options:{volumes:[{id:'disk',name:'USB'}]},list:{files:[archive,other]},
   save:{verified:true,file:archive,fields:['accept_dns','webclient','ssh','hostname','routes']},
   compare:{verified:true,changes:[{name:'routes',before:['10.0.0.0/24','10.2.0.0/24'],after:['10.0.0.0/24','10.3.0.0/24']}]},
   transfer:{verified:true,revision:'view1',skipped:2,changes:[
    {name:'hostname',before:'Router',after:'New-router'},
    {name:'routes',before:[],after:['192.168.9.0/24']}]},
   prepare:{verified:true,backup:'a'.repeat(24),safety:'b'.repeat(24)}};
  await r.fulfill({json:responses[q.op]});
 });
 await page.evaluate(()=>location.hash='backups');
 const root=page.locator('#backup-storage'),action=k=>root.locator('[data-store='+k+']');
 await root.locator('[data-external] summary').click();
 await root.locator('[name=volume] option').waitFor({state:'attached'});
 await root.locator('[name=passphrase]').fill('testing only passphrase');
 await action('fleet').click();
 await root.locator('[name=source] option[value="peer:edge"]').waitFor({state:'attached'});
 const options=await root.locator('[name=source] option').evaluateAll(nodes=>nodes.map(n=>n.value));
 assert.deepEqual(options,['','peer:edge']);
 await root.locator('[name=source]').selectOption('peer:edge');
 await action('save').click();
 await root.locator('[data-store-diff]').getByText(/Tailscale SSH/).waitFor();
 assert.equal(calls.at(-1).source,'edge');
 await action('list').click();
 await root.locator('[name=other] option').nth(1).waitFor({state:'attached'});
 await root.locator('[name=other_passphrase]').fill('second test passphrase');
 await action('compare').click();
 await root.getByText(/10\.3\.0\.0/).waitFor();
 assert.equal(calls.at(-1).other_passphrase,'second test passphrase');
 assert.equal(await root.locator('[name=other_passphrase]').inputValue(),'');
 const diff=await root.locator('[data-store-diff]').innerText();
 assert.ok(!diff.includes('10.0.0.0')&&diff.includes('10.2.0.0'));
 await action('transfer').click();
 await action('prepare').waitFor();
 assert.ok(await action('prepare').isDisabled());
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),true);
 assert.deepEqual(plans,[]);
 await root.locator('[data-transfer-field][value=hostname]').check();
 await action('prepare').click();
 await page.locator('#confirm[open]').waitFor();
 assert.deepEqual(calls.at(-1).fields,['hostname']);
 assert.equal('other_passphrase' in calls.at(-1),false);
 assert.equal(calls.at(-1).revision,'view1');
 assert.equal(calls.at(-1).confirmed,true);
 assert.deepEqual(plans,[{action:'restore',params:{backup:'a'.repeat(24)}}]);
 assert.deepEqual(applied,[]);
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
 await page.click('#rescue-guide summary');
 await page.fill('[data-rescue-ip]','192.0.2.3');
 await page.fill('[data-rescue-drive]','USB2');
 assert.equal(await page.locator('#rescue-guide code').count(),3);
 assert.match(await page.innerText('#rescue-guide'),/restore \/tmp\/mnt\/USB2/);
 await page.fill('[data-rescue-drive]','bad;echo');
 assert.equal(await page.locator('#rescue-guide code').count(),2);
 await page.fill('[data-rescue-ip]','not an ip');
 assert.equal(await page.locator('#rescue-guide code').count(),0);
 await page.click('#rescue-guide summary');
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

for(const lang of ['ru','en'])test('owner recovery on a separate disk · '+lang,async t=>{
 const {page,plans}=await fixture(t,lang);
 await page.setViewportSize({width:320,height:840});
 const calls=[],vol='d'.repeat(64),file='tsk-20261201001200-1234567890123456.tgz';
 await page.route('**/api/session',r=>r.fulfill({json:{configured:true,authenticated:true,user:'owner',role:'owner',csrf:'test',version:'10.5.0'}}));
 await page.route('**/api/backups?*',r=>r.fulfill({json:{items:[]}}));
 await page.route('**/api/backup-store',r=>r.fulfill({json:{volumes:[{id:vol,name:'USB'}],files:['first.tskb','second.tskb']}}));
 await page.route('**/api/rescue',async r=>{
  const q=r.request().postDataJSON();calls.push(q);
  const responses={options:{volumes:[{id:vol,name:'USB'}],status:{state:'idle'}},list:{files:[file]},verify:{state:'running',job:'abc'},
   view:{state:'verified',job:'abc',volume:vol,file,revision:'ready1',bytes:12345,items:55,free:2e8,needed:1e8,model:'Testing',arch:'arm64',firmware:'5'},
   restore:{state:'restored',file,volume:vol,destination:'.tsk-recovery/.tsk-rescue-0123'}};
  await r.fulfill({json:responses[q.op]});
 });
 await page.goto('http://router.test/?lang='+lang+'&backup=recovery#backups');
 await page.click('[data-migration]');
 await page.waitForSelector('[data-wizard]');
 assert.match(await page.innerText('[data-wizard]'),/1 \/ 4/);
 await page.click('[data-store=list]');
 await page.waitForSelector('[data-store=transfer]');
 assert.match(await page.innerText('[data-wizard]'),/2 \/ 4/);
 assert.equal(await page.locator('[data-store=import]').isVisible(),false);
 await page.click('[data-migration]');
 assert.deepEqual(calls,[]);
 await page.click('#rescue-usb > details > summary');
 await page.click('[data-r-action=verify]');
 await page.waitForSelector('[data-r-check]');
 assert.match(await page.innerText('[data-r-check]'),/Testing.*arm64/);
 assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 page.once('dialog',d=>d.dismiss());
 await page.click('[data-r-action=restore]');
 assert.deepEqual(calls.map(x=>x.op),['options','list','verify','view','list']);
 page.once('dialog',d=>d.accept());
 await page.click('[data-r-action=restore]');
 await page.waitForFunction(()=>document.querySelector('[data-r-note]').textContent.includes('.tsk-rescue-0123'));
 assert.deepEqual(calls.at(-1),{op:'restore',file,volume:vol,revision:'ready1',confirmed:true});
 assert.deepEqual(plans,[]);
});

for(const lang of ['ru','en'])test('different router · Entware migration is configuration-only · '+lang,async t=>{
 const {page,plans}=await fixture(t,lang);
 await page.setViewportSize({width:320,height:840});
 const calls=[],vol='b'.repeat(64),file='tsk-20261201001200-1234567890123456.tgz';
 const preview={state:'verified',volume:vol,file,revision:'ready2',bytes:12000,items:55,free:2e8,needed:1e8,model:'Testing',arch:'arm64',firmware:'5',
  catalog:[1,2,3].map(id=>({id,name:'opt/etc/'+'app'.repeat(48)+id+'.conf',bytes:120})),digest:'a'.repeat(64),
  source:{model:'Old device',arch:'mips',firmware:'4'},compatible:false,portable:true,portableNeeded:8e7,settings:3,programs:10,
  packages:{count:2,compared:true,missing:1,changed:1,rows:[{name:'nano',archive:'8.1',local:'7.8'},{name:'htop',archive:'3.2'}]}};
 await page.route('**/api/session',r=>r.fulfill({json:{configured:true,authenticated:true,user:'owner',role:'owner',csrf:'test',version:'12.4.0'}}));
 await page.route('**/api/backups?*',r=>r.fulfill({json:{items:[]}}));
 await page.route('**/api/rescue',async r=>{
  const q=r.request().postDataJSON();calls.push(q);
  const responses={options:{volumes:[{id:vol,name:'USB'}],status:{state:'idle'},image:{bytes:2**30,targets:{[vol]:{state:'same',free:2**33}}}},list:{files:[file,file.replace('1200','1300')]},verify:preview,
   migrate:{...preview,state:'restored',configsOnly:true,readback:true,destination:'.tsk-recovery/.tsk-rescue-0123'}};
  await r.fulfill({json:responses[q.op]});
 });
 await page.goto('http://router.test/?lang='+lang+'&backup=portable#backups');
 await page.click('#rescue-usb > details > summary');
 await page.click('[data-r-action=verify]');
 await page.waitForSelector('[data-r-source]');
 assert.match(await page.innerText('[data-r-source]'),/Old device.*mips/);
 assert.ok(await page.locator('[data-r-action=restore]').isDisabled());
 assert.ok(await page.locator('[data-r-action=migrate]').isEnabled());
 assert.match(await page.textContent('[data-r-image]'),/того же диска|source disk/);
 await page.locator('[data-usb-offline] summary').click();
 await page.fill('[data-usb-device]','/dev/sdb1');assert.equal(await page.locator('[data-usb-commands] code').count(),0);
 await page.fill('[data-usb-device]','/dev/sdb');assert.match(await page.textContent('[data-usb-commands]'),/create \/dev\/sdb router.img/);
 await page.selectOption('[data-usb-mode]','plan');
 assert.doesNotMatch(await page.textContent('[data-usb-commands]'),/restore router.img/);
 await page.check('[data-usb-commands] input');
 assert.match(await page.textContent('[data-usb-commands]'),/restore router.img \/dev\/sdb ERASE-/);
 await page.fill('[data-usb-device]','/dev/sdc');assert.equal(await page.isChecked('[data-usb-commands] input'),false);
 await page.click('[data-r-packages] summary');
 assert.match(await page.innerText('[data-r-rows]'),/nano.*8.1.*7.8/);
 assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 await page.selectOption('[data-r-file]',{index:1});
 assert.ok(await page.locator('[data-r-action=migrate]').isDisabled());
 await page.selectOption('[data-r-file]',{index:0});
 await page.click('[data-r-action=verify]');
 await page.click('[data-r-selection] summary');
 await page.click('[data-r-none]');
 assert.ok(await page.locator('[data-r-action=migrate]').isDisabled());
 await page.locator('[data-r-files] input').nth(1).check();
 assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 page.once('dialog',d=>d.dismiss());
 await page.click('[data-r-action=migrate]');
 assert.deepEqual(calls.map(x=>x.op),['options','list','verify','verify']);
 page.once('dialog',d=>d.accept());
 await page.click('[data-r-action=migrate]');
 await page.waitForSelector('[data-r-readback]');
 assert.match(await page.innerText('[data-r-readback]'),/entware-packages.tsv/);
 assert.deepEqual(calls.at(-1),{op:'migrate',file,volume:vol,revision:'ready2',confirmed:true,selection:['2']});
 assert.deepEqual(plans,[]);
});
