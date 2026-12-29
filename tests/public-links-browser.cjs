'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {fixture,capture}=require('./serve-browser.cjs');
const volume='a'.repeat(64),token='dummy-only-token';
const sample={id:'a',mode:'keendns',domain:'files.router.example:8443',port:18100,bind:'127.0.0.1',peer:'',volume,path:'doc.pdf',name:'doc.pdf',expires:0,protected:false,downloads:3,url:'https://files.router.example:8443/d/'+token,active:true,available:true};
async function panel(t,lang,links=[],dnsAccess,externalCheck,owner=false){
 // Navigation can finish before the asynchronous session request. Supply
 // the expected role in that response instead of modifying a stale object.
 const {page,lan}=await fixture(t,lang,{},owner?'owner':undefined);
 const s={revision:'first',ip:lan.ip,lan:['192.168.1.1'],peers:lan.peers,suggest:18101,keendns:sample.domain,links,dnsAccess,externalCheck};
 const writes=[];
 await page.route('**/api/taildrop',route=>route.fulfill({json:{revision:'b'.repeat(64),files:[],targets:[]}}));
 await page.route('**/api/public-links',route=>{
  const r=route.request();
  if(r.method()==='POST'){
   assert.equal(r.headers()['x-csrf-token'],'test');
   const b=r.postDataJSON();
   if(b.action==='view')return route.fulfill({json:{transfers:s.links.find(v=>v.id===b.id).transfers||[]}});
   writes.push(b);
   if(b.action==='cancel-transfer'){
    const row=s.links.find(v=>v.id===b.id);
    row.transfers=row.transfers.filter(entry=>entry.id!==b.transfer);
    return route.fulfill({json:{stopped:true}});
   }
   if(b.action==='style')s.links.find(v=>v.id===b.id).style=b.style;
   if(b.action==='presentation')s.links.find(v=>v.id===b.id).presentation=b.presentation;
   if(b.domain==='used.example')return route.fulfill({status:409,json:{error:'link_busy'}});
   if(s.cloudPortUnsupported&&b.domain===s.keendns)return route.fulfill({status:409,json:{error:'link_cloud_port'}});
   assert.equal(b.revision,s.revision);
   if(b.action==='check')return route.fulfill({json:{result:s.result||'ok'}});
   if(b.action==='external-check'){
    if(s.failure)return route.fulfill({status:409,json:{error:s.failure}});
    return route.fulfill({json:{result:s.result}});
   }
   if(b.action==='setup'){
    if(s.failure)return route.fulfill({status:409,json:{error:s.failure}});
    const domain=s.links.find(v=>v.id===b.id).domain;
    s.links=s.links.map(v=>v.domain===domain?{...v,setup:'configured'}:v);
   }
   s.revision+='-2';
   if(b.action==='domain'){
    const old=s.links.find(v=>v.id===b.id).domain;
    s.links=s.links.map(v=>v.domain===old?{...v,domain:b.domain,url:v.url.replace('https://'+old+'/','https://'+b.domain+'/')}:v);
   }
   if(b.action==='request')s.links.push({...sample,id:'i'+writes.length,name:b.path,path:b.path,mode:b.mode,domain:b.domain,port:b.port,peer:b.peer,bind:b.bind||s.ip,protected:!!b.password,expires:b.expires,downloads:0,folder:true,limit:1,uploadMiB:b.uploadMiB,uploadName:'incoming-example.bin',url:sample.url.replace('/d/','/u/')});
   if(b.action==='create')s.links.push({...sample,id:'i'+writes.length,name:b.path,path:b.path,mode:b.mode,domain:b.domain,port:b.port,peer:b.peer,bind:b.bind||s.ip,protected:!!b.password,expires:b.expires,downloads:0,folder:b.folder,autoCheck:b.autoCheck,limit:b.limit,bytes:0});
   if(b.action==='request'||b.action==='create')s.links.at(-1).username=b.username;
   if(b.action==='delivery')s.links=s.links.map(v=>v.id===b.id?{...v,...b.delivery,active:!b.delivery.paused}:v);
   if(b.action==='recipient'){
    const r=s.links.find(v=>v.id===b.id),a=b.recipient;
    if(a.mode==='add')r.recipients.push({name:a.name,limit:a.limit,used:0});
    if(a.mode==='remove')r.recipients=r.recipients.filter(u=>u.name!==a.name);
    if(a.mode==='quota')r.recipients.find(u=>u.name===a.name).limit=a.limit;
   }
   if(b.action==='options')s.links=s.links.map(v=>{
    if(v.id!==b.id)return v;
    const exhausted=b.limit>0&&b.limit<=v.downloads;
    const credentials=b.access?{protected:b.access.mode!=='remove',username:b.access.username}:{};
    return {...v,...credentials,limit:b.limit,autoCheck:b.autoCheck,exhausted,active:!exhausted};
   });
   if(b.action==='replace')s.links=s.links.map(v=>v.id===b.id?{...v,path:b.path,name:b.path}:v);
   if(b.action==='revoke')s.links=s.links.filter(v=>v.id!==b.id);
  }
  return route.fulfill({json:s});
 });
 await page.route('**/api/share-usb-list',route=>{
  const q=route.request().postDataJSON();
  return route.fulfill({json:{volumes:[{id:volume,name:'USB',base:''}],entries:q.volume&&!q.path?[{name:'a<em>1.pdf',size:23000},{name:'edit.zip',size:47},{name:'Docs<em>',dir:true}]:[],path:q.path}});
 });
 await page.evaluate(async()=>{await booting;location.hash='files'});
 await page.click('[data-file-tab=public]');
 await page.waitForSelector('[data-pl=new]');
 return {page,s,writes};
}
const cmd=a=>`#public-links [data-pl=${a}]`;
const field=n=>`#public-links [name=${n}]`;
const submit='#public-links [type=submit]';
test('Owner creates an independent VPS copy, closes the dialog and sees no download password in history',async t=>{
 const {page,writes}=await panel(t,'en',[{...sample}],null,null,true);
 const requests=[];
 await page.route('**/api/usb-replica',route=>{
  const body=route.request().postDataJSON();requests.push(body.action);
  if(body.action==='create'){
   assert.equal(body.confirm,true);assert.equal(body.revision,'first');assert.equal(body.days,7);
   return route.fulfill({json:{url:'https://files.example.org/test',login:'file',password:'only-shown-once',until:1900000000}});
  }
  return route.fulfill({json:{copies:[{id:'d'.repeat(48),until:1900000000,file:'doc.pdf',base:'https://files.example.org',verified:true}]}});
 });
 const dialog=page.locator('dialog.replica-dialog');
 await page.click('[data-mirror-id]',{timeout:4000});
 await dialog.locator('[name=base]').fill('https://files.example.org',{timeout:3000});
 await dialog.locator('[name=password]').fill('x'.repeat(32));
 page.once('dialog',d=>d.accept());
 await dialog.locator('[type=submit]').click();
 assert.match(await dialog.locator('textarea').inputValue({timeout:3000}),/only-shown-once/);
 await dialog.locator('[data-close]').click();
 await dialog.waitFor({state:'detached'});
 await page.click('[data-replica-manager]');
 await dialog.locator('[data-info]').waitFor({timeout:3000});
 assert.doesNotMatch(await dialog.innerText(),/only-shown-once/);
 await page.keyboard.press('Escape');
 await dialog.waitFor({state:'detached'});
 assert.deepEqual(requests,['view','create','view']);assert.equal(writes.length,0);
});
async function responsive(page){
 for(const width of [320,390,780,1024,1160,1440]){
  await page.setViewportSize({width,height:845});
  await page.evaluate(w=>document.documentElement.dataset.theme=w<420?'dark':'light',width);
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true,'overflow '+width);
  if(width===390)await capture(page,await page.isVisible(submit)?'links-mobile-form':'links-mobile-list');
 }
}
test('KeenDNS uses a dedicated port, requires explicit consent and keeps links private in the UI',async t=>{
 const {page,writes}=await panel(t,'ru');
 assert.equal(await page.locator(cmd('dns-access')).count(),0);
 await page.click(cmd('new'));
 assert.ok(await page.isDisabled(submit));
 assert.equal(await page.inputValue(field('domain')),sample.domain);
 await page.fill(field('domain'),'router.example');
 assert.match(await page.textContent('#pl-validation'),/поддомен/);
 await page.click(cmd('fill'));
 assert.equal(await page.inputValue(field('domain')),sample.domain);
 assert.match(await page.getAttribute('.pl-help a[href*="github.com"]','href'),/public-links\.ru\.md$/);
 await page.click('[data-usb-item="0"]');
 await page.fill(field('port'),'8092');
 assert.ok(await page.isDisabled(submit));
 await page.fill(field('port'),'18100');
 await page.selectOption(field('bind'),'192.168.1.1');
 await responsive(page);
 await capture(page,'links-form');
 await page.click(submit);
 assert.match(await page.textContent('#public-links dialog'),/без VPN/);
 assert.equal(await page.locator('#public-links em').count(),0);
 await page.click(cmd('back'));
 assert.deepEqual(writes,[]);
 await page.click(submit);
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('copy'));
 assert.deepEqual(writes,[{action:'create',mode:'keendns',domain:sample.domain,bind:'192.168.1.1',port:18100,peer:'',password:'',expires:0,confirm:true,revision:'first',volume,path:'a<em>1.pdf',folder:false,limit:0,autoCheck:false}]);
 assert.equal(await page.locator('#public-links em').count(),0);
 assert.ok(!(await page.innerHTML('#public-links')).includes(token));
 await page.evaluate(()=>{document.execCommand=()=>{window.copied=window.getSelection().toString();return true}});
 await page.click(cmd('copy'));
 assert.equal(await page.evaluate(()=>window.copied),sample.url);
 await responsive(page);
 await capture(page,'links-list');
});
test('Router DNS mode and HTTPS port stay separate from the VPS and internal proxy settings',async t=>{
 const {page,s,writes}=await panel(t,'ru',[{...sample}],'cloud');
 const hint=page.locator(cmd('dns-access'));
 assert.match(await hint.textContent(),/Через облако.*IPv4 не требуется.*HTTPS 8443/);
 s.result='local';
 await page.click(cmd('check'));
 await page.waitForSelector(cmd('check')+':enabled');
 assert.match(await page.textContent(cmd('result')),/Доступ извне не проверен.*мобильный интернет/);
 await responsive(page);
 await page.click(cmd('new'));
 assert.ok(await hint.isVisible());
 await page.selectOption(field('host'),'');
 await page.fill(field('port'),'18110');
 assert.match(await hint.textContent(),/Через облако.*HTTPS 8443/);
 await page.selectOption(field('mode'),'vps');
 assert.ok(await hint.isHidden());
 await page.selectOption(field('mode'),'keendns');
 assert.ok(await hint.isVisible());
 await responsive(page);
 assert.deepEqual(writes.map(r=>r.action),['check']);
});
test('Direct mode uses the default HTTPS port when the suggested domain has no explicit port',async t=>{
 const {page,s,writes}=await panel(t,'en',[],'direct');
 const hint=page.locator(cmd('dns-access'));
 assert.match(await hint.textContent(),/Direct access.*HTTPS port 8443/);
 s.keendns='files.router.example';
 await page.click(cmd('reload'));
 await page.waitForSelector(cmd('new'));
 assert.match(await hint.textContent(),/Direct access.*HTTPS port 443/);
 await page.click(cmd('new'));
 assert.match(await hint.textContent(),/Direct access.*HTTPS port 443/);
 assert.equal(await page.inputValue(field('domain')),s.keendns);
 assert.deepEqual(writes,[]);
});
test('Unsupported cloud HTTPS port warns without suggesting an unusable URL or blocking VPS',async t=>{
 const {page,s,writes}=await panel(t,'en',[],'cloud');
 s.keendns='files.router.example:9443';
 s.cloudPortUnsupported=true;
 await page.click(cmd('reload'));
 await page.waitForSelector(cmd('new'));
 assert.match(await page.textContent(cmd('dns-access')),/9443.*cloud does not support.*VPS/);
 await page.click(cmd('new'));
 assert.ok(await page.isVisible(cmd('dns-access')));
 assert.ok(await page.isHidden(cmd('fill')));
 assert.equal(await page.inputValue(field('domain')),'');
 await page.fill(field('domain'),s.keendns);
 await page.click('[data-usb-item="1"]');
 await page.click(submit);
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('error'));
 assert.match(await page.textContent(cmd('error')),/cloud does not support.*VPS/);
 await page.selectOption(field('mode'),'vps');
 assert.ok(await page.isHidden(cmd('error')));
 assert.ok(await page.isHidden(cmd('dns-access')));
 await page.fill(field('domain'),'edge.example');
 await page.selectOption(field('peer'),'100.64.1.5');
 await page.click(submit);
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('copy'));
 assert.deepEqual(writes.map(r=>r.mode),['keendns','vps']);
});
test('VPS requires a source and accepts a password and future local date; errors keep the draft',async t=>{
 const {page,writes}=await panel(t,'en');
 await page.click(cmd('new'));
 await page.selectOption(field('mode'),'vps');
 assert.equal(await page.inputValue(field('domain')),'');
 assert.ok(await page.isHidden(cmd('fill')));
 assert.match(await page.getAttribute('.pl-help a[href*="github.com"]','href'),/public-links\.md$/);
 await page.fill(field('domain'),'used.example');
 await page.selectOption(field('mode'),'keendns');
 assert.equal(await page.inputValue(field('domain')),sample.domain);
 await page.selectOption(field('mode'),'vps');
 assert.equal(await page.inputValue(field('domain')),'used.example');
 await page.click('[data-usb-item="1"]');
 await page.click(submit);
 assert.equal(await page.locator('#public-links dialog').count(),0);
 await page.selectOption(field('peer'),'100.64.1.5');
 await page.fill(field('password'),'a');
 await page.click(submit);
 assert.equal(await page.locator('#public-links dialog').count(),0);
 await page.fill(field('password'),'sample-test-only');
 await page.fill(field('expires'),'2000-01-01T12:00');
 await page.click(submit);
 assert.equal(await page.locator('#public-links dialog').count(),0);
 await page.fill(field('expires'),'2035-01-01T12:00');
 await page.click(submit);
 assert.ok(!(await page.textContent('#public-links dialog')).includes('sample-test-only'));
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('error'));
 assert.match(await page.textContent(cmd('error')),/Domain or port/);
 await page.fill(field('domain'),'edge.example');
 await page.click(submit);
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('copy'));
 assert.equal(writes.length,2);
 assert.deepEqual(writes[1],{action:'create',mode:'vps',domain:'edge.example',port:18101,bind:'',peer:'100.64.1.5',password:'sample-test-only',expires:await page.evaluate(()=>Date.parse('2035-01-01T12:00')/1000),path:'edit.zip',volume,confirm:true,revision:'first',folder:false,limit:0,autoCheck:false});
 assert.ok(!(await page.innerHTML('#public-links')).includes('sample-test-only'));
});
test('Saved domains share a port; replacing and revoking a file require a separate confirmation',async t=>{
 const {page,writes}=await panel(t,'en',[{...sample}]);
 await page.click(cmd('new'));
 assert.ok(await page.isHidden(field('domain')));
 assert.ok(await page.isHidden(cmd('fill')));
 await page.click('[data-usb-item="1"]');
 await page.click(submit);
 await page.click(cmd('apply'));
 await page.waitForSelector('#public-links [data-row="1"]');
 assert.equal(writes[0].domain,sample.domain);
 assert.equal(writes[0].port,sample.port);
 await page.locator(cmd('replace')).first().click();
 await page.click('[data-usb-item="0"]');
 await page.click(submit);
 assert.equal(writes.length,1);
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('copy'));
 assert.deepEqual(writes[1],{action:'replace',revision:'first-2',confirm:true,id:'a',volume,path:'a<em>1.pdf'});
 await page.locator(cmd('replace')).first().click();
 await page.click('[data-usb-item="0"]');
 assert.equal(await page.isDisabled(submit),false);
 await page.click(cmd('cancel'));
 await page.locator(cmd('revoke')).first().click();
 assert.equal(writes.length,2);
 await page.click(cmd('apply'));
 await page.waitForSelector('#public-links [data-row="1"]',{state:'detached'});
 assert.deepEqual(writes[2],{action:'revoke',id:'a',revision:'first-2-2',confirm:true});
});
test('Expired links can be revoked, not copied. Leaving the tab asks before discarding a draft',async t=>{
 const {page,writes}=await panel(t,'en',[{...sample,expires:1}]);
 assert.equal(await page.locator(cmd('copy')).count(),0);
 assert.ok(await page.isVisible(cmd('revoke')));
 await page.click(cmd('new'));
 await page.click('[data-usb-item="0"]');
 page.once('dialog',d=>d.dismiss());
 await page.click('[data-file-tab=taildrop]');
 assert.ok(await page.isVisible(submit));
 page.once('dialog',d=>d.accept());
 await page.click('[data-file-tab=taildrop]');
 assert.equal(await page.locator('#public-links').count(),0);
 assert.deepEqual(writes,[]);
});
test('A saved router management URL is corrected for all files after confirmation and preserves the secret path',async t=>{
 const domain='router.example',bad={...sample,domain,url:'https://'+domain+'/d/'+token};
 const {page,s,writes}=await panel(t,'ru',[bad,{...bad,id:'b',name:'other.zip'}]);
 assert.equal(await page.locator(cmd('copy')).count(),0);
 assert.match(await page.textContent('#public-links'),/Изменить домен/);
 await page.locator(cmd('domain')).first().click();
 assert.equal(await page.inputValue(field('domain')),sample.domain);
 assert.match(await page.textContent('#public-links dialog'),/Ссылок на этом адресе · 2/);
 await page.fill(field('domain'),'files.router.example');
 assert.ok(await page.isDisabled(cmd('apply')));
 assert.match(await page.textContent('#pl-validation'),/8443/);
 await page.fill(field('domain'),'Router.EXAMPLE:8443');
 assert.ok(await page.isDisabled(cmd('apply')));
 await page.click(cmd('back'));
 assert.deepEqual(writes,[]);
 await page.locator(cmd('domain')).first().click();
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('copy'));
 assert.equal(await page.locator(cmd('copy')).count(),2);
 assert.ok(!((await page.innerHTML('#public-links')).includes(token)));
 assert.deepEqual(writes,[{action:'domain',id:'a',domain:sample.domain,revision:'first',confirm:true}]);
 assert.equal(s.links[0].url,sample.url);
});
test('HTTPS check is local to the panel, isolated to a row, and clearly distinguished from external verification',async t=>{
 const {page,s,writes}=await panel(t,'en',[{...sample,protected:true},{...sample,id:'b',available:false}]);
 assert.equal(await page.locator(cmd('external-check')).count(),0);
 assert.doesNotMatch(await page.textContent('.pl-help'),/Check from the internet/);
 assert.equal(await page.locator(cmd('check')).count(),1);
 const out=page.locator(cmd('result')).first();
 const requests=[];
 page.on('request',req=>requests.push(req.url()));
 for(const [code,expected] of Object.entries({ok:/mobile data/,local:/locally over HTTPS.*unverified.*mobile data/,other:/internal proxy port/,tls:/certificate/,dns:/DNS/,connect:/Connection failed/,timeout:/No response/,busy:/5 seconds/,private:/non-public/,file:/File unavailable/,inactive:/expired/})){
  s.result=code;
  await page.click(cmd('check'));
  await page.waitForSelector(cmd('check')+':enabled');
  assert.match(await out.textContent(),expected);
  assert.equal(await out.evaluate(e=>e.classList.contains('warn')),code!=='ok'&&code!=='local');
  assert.deepEqual(writes.at(-1),{action:'check',id:'a',revision:'first'});
 }
 assert.equal(s.links[0].downloads,3);
 assert.ok(requests.every(url=>url.startsWith('http://router.test/')&&!url.includes(token)));
 assert.ok(!(await page.innerHTML('#public-links')).includes(token));
 assert.equal(await page.locator(cmd('result')).last().isHidden(),true);
 await responsive(page);
});
test('Internet check requires a configured verifier and an active file and only submits its ID and revision',async t=>{
 const {page,s,writes}=await panel(t,'ru',[{...sample,protected:true},{...sample,id:'b',expires:1},{...sample,id:'c',active:false},{...sample,id:'d',available:false}],'cloud',false);
 const check=cmd('external-check');
 assert.equal(await page.locator(check).count(),0);
 assert.match(await page.textContent('.pl-help'),/отдельном VPS в сети Tailscale/);
 s.externalCheck=true;
 await page.click(cmd('reload'));
 await page.waitForSelector(check);
 assert.equal(await page.getByRole('button',{name:'Проверить из интернета'}).count(),1);
 assert.equal(await page.getByRole('button',{name:'Проверить с роутера'}).count(),1);
 assert.match(await page.textContent('#public-links'),/только домен и одноразовый код/);
 assert.deepEqual(writes,[]);
 s.result='ok';
 const requests=[];
 page.on('request',req=>requests.push(req.url()));
 await page.click(check);
 await page.waitForSelector(check+':enabled');
 const out=page.locator(cmd('result')).first();
 assert.match(await out.textContent(),/Из интернета.*DNS и HTTPS.*контрольный фрагмент/);
 assert.deepEqual(writes,[{action:'external-check',id:'a',revision:'first'}]);
 assert.ok(requests.every(url=>url.startsWith('http://router.test/')&&!url.includes(token)));
 assert.ok(!(await page.innerHTML('#public-links')).includes(token));
 assert.equal(await page.locator(cmd('result')+':visible').count(),1);
 assert.match(await page.textContent(cmd('stats')),/Скачиваний · 3/);
 await responsive(page);
 s.result='local';
 await page.click(cmd('check'));
 await page.waitForSelector(cmd('check')+':enabled');
 assert.match(await out.textContent(),/внутри роутера/);
 assert.deepEqual(writes.at(-1),{action:'check',id:'a',revision:'first'});
});
test('External check distinguishes a successful sample from a local check and reports only known results',async t=>{
 const {page,s,writes}=await panel(t,'en',[{...sample,mode:'vps',domain:'edge.example',peer:'100.64.1.5'}],'direct',true);
 const check=cmd('external-check'),out=page.locator(cmd('result'));
 assert.equal(await page.getByRole('button',{name:'Check from the internet'}).count(),1);
 for(const [result,expected] of [
  ['ok',/verified DNS and HTTPS.*test sample/],['local',/unreachable/],['range',/Range support/],['same',/different VPS/],
  ['denied',/does not allow/],['unavailable',/unreachable/],['timeout',/timed out/],['busy',/5 seconds/],
  ['dns',/DNS/],['tls',/certificate/],['private',/public DNS/],['other',/proxy port/],['connect',/Connection failed/],
  ['file',/File unavailable/],['inactive',/expired/],[undefined,/unreachable/],[['ok'],/unreachable/],['constructor',/unreachable/]
 ]){
  s.result=result;
  await page.click(check);
  await page.waitForSelector(check+':enabled');
  assert.match(await out.textContent(),/^From the internet/);
  assert.match(await out.textContent(),expected);
  assert.equal(await out.evaluate(e=>e.classList.contains('warn')),result!=='ok');
  assert.deepEqual(writes.at(-1),{action:'external-check',id:'a',revision:'first'});
 }
 s.failure='link_changed';
 await page.click(check);
 await page.waitForSelector(check+':enabled');
 assert.match(await out.textContent(),/Links changed/);
 s.failure=token;
 await page.click(check);
 await page.waitForSelector(check+':enabled');
 assert.match(await out.textContent(),/unreachable/);
 assert.ok(!(await page.innerHTML('#public-links')).includes(token));
 await responsive(page);
});
test('A pending internet check blocks repeated clicks and late results stay with the original row',async t=>{
 const {page,s}=await panel(t,'en',[{...sample}],'cloud',true);
 const check=cmd('external-check'),pending=[];
 let received;
 const started=new Promise(resolve=>{received=resolve});
 await page.route('**/api/public-links',route=>{
  if(route.request().method()!=='POST')return route.fallback();
  pending.push(route);
  received();
 });
 await page.evaluate(sel=>{
  const b=document.querySelector(sel);
  b.click();b.click();
  document.querySelector('[data-pl=check]').click();
 },check);
 await started;
 assert.ok(await page.isDisabled(check));
 assert.ok(await page.isDisabled(cmd('check')));
 assert.equal(pending.length,1);
 assert.deepEqual(pending[0].request().postDataJSON(),{action:'external-check',id:'a',revision:'first'});
 await page.click('[data-file-tab=taildrop]');
 s.revision='next';
 await page.click('[data-file-tab=public]');
 await page.waitForSelector(check+':enabled');
 const response=page.waitForResponse(r=>r.request().method()==='POST'&&r.url().endsWith('/api/public-links'));
 await pending[0].fulfill({json:{result:'ok'}});
 await (await response).finished();
 assert.ok(await page.isHidden(cmd('result')));
 assert.ok(await page.isEnabled(cmd('check')));
 assert.ok(await page.isEnabled(check));
 assert.equal(pending.length,1);
});
test('Native setup requires independent consent, shows all affected links and reports pending router changes',async t=>{
 const ready={...sample,setup:'ready'};
 const {page,s,writes}=await panel(t,'ru',[ready,{...ready,id:'b',protected:true},{...ready,id:'c',active:false,expires:1}]);
 const setup=page.locator(cmd('setup'));
 assert.equal(await setup.count(),2);
 await setup.first().click();
 const review=page.locator('#public-links dialog');
 assert.match(await review.textContent(),/Активных ссылок на этом адресе · 2/);
 assert.match(await review.textContent(),/без входа в роутер/);
 assert.match(await review.textContent(),/127\.0\.0\.1:18100/);
 assert.equal(await review.locator('a').getAttribute('href'),'http://router.test/remoteAccess/NDNS');
 assert.ok(!(await review.innerHTML()).includes(token));
 await page.click(cmd('back'));
 assert.deepEqual(writes,[]);
 s.failure='link_native_dirty';
 await setup.first().click();
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('error'));
 assert.match(await page.textContent(cmd('error')),/несохранённые изменения/);
 s.failure='';
 await setup.first().click();
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('setup'),{state:'detached'});
 assert.deepEqual(writes[1],{action:'setup',id:'a',confirm:true,revision:'first'});
 assert.match(await page.textContent('#public-links'),/Веб-приложение настроено/);
 assert.equal(await page.locator(cmd('check')).count(),2);
});
test('Native setup remains hidden for VPS, unsupported and conflicting domains',async t=>{
 const {page,writes}=await panel(t,'en',[{...sample,mode:'vps',domain:'edge.example',setup:'ready'},{...sample,id:'b'},{...sample,id:'c',setup:'conflict'}]);
 assert.equal(await page.locator(cmd('setup')).count(),0);
 assert.match(await page.textContent('#public-links'),/Name or port in use/);
 await responsive(page);
 assert.deepEqual(writes,[]);
});
test('Switching from file to folder clears the old selection, requires explicit review and includes future files',async t=>{
 const {page,writes}=await panel(t,'ru',[],'direct',true);
 await page.click(cmd('new'));
 await page.click('[data-usb-item="1"]');
 assert.ok(await page.isEnabled(submit));
 assert.equal(await page.isChecked(field('autoCheck')),false);
 await page.selectOption(field('kind'),'folder');
 assert.ok(await page.isDisabled(submit));
 assert.match(await page.textContent(cmd('folder-warning')),/вложенным папкам.*позже/);
 await page.getByRole('button',{name:'Docs<em>/'}).click();
 assert.ok(await page.isDisabled(submit));
 await page.click('[data-usb=choose]');
 await page.fill(field('limit'),'1000001');
 assert.ok(await page.isDisabled(submit));
 await page.fill(field('limit'),'5');
 await page.check(field('autoCheck'));
 await responsive(page);
 await page.click(submit);
 assert.match(await page.textContent('#public-links dialog'),/вложенным папкам.*позже.*Лимит|Лимит.*вложенным папкам.*позже/s);
 await page.click(cmd('back'));
 assert.deepEqual(writes,[]);
 await page.click(submit);
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('copy'));
 assert.deepEqual(writes,[{action:'create',mode:'keendns',domain:sample.domain,bind:'127.0.0.1',port:18101,peer:'',password:'',expires:0,volume,path:'Docs<em>',folder:true,limit:5,autoCheck:true,revision:'first',confirm:true}]);
 assert.equal(await page.locator('#public-links em').count(),0);
 assert.equal(await page.locator(cmd('replace')).count(),0);
 assert.match(await page.textContent('#public-links'),/Ожидается первая проверка/);
 assert.match(await page.textContent(cmd('stats')),/0 \/ 5.*Передано/s);
});
test('Link options report downloaded bytes, warn before closure, and allow access to be restored after exhaustion',async t=>{
 const {page,writes,s}=await panel(t,'en',[{...sample,bytes:4800,limit:4,autoCheck:true,lastCheck:1700000000,lastResult:'tls'}],'direct',true);
 assert.match(await page.textContent(cmd('stats')),/3 \/ 4.*Sent 4.8/s);
 await page.click(cmd('auto')+' summary');
 assert.match(await page.textContent(cmd('auto')),/Failed.*certificate/s);
 await page.click(cmd('options'));
 assert.ok(await page.isDisabled(cmd('apply')));
 for(const v of ['-1','1.5','1000001']){
  await page.fill(field('limit'),v);
  assert.ok(await page.isDisabled(cmd('apply')));
 }
 await page.fill(field('limit'),'3');
 assert.match(await page.textContent(cmd('impact')),/close access/);
 await page.click(cmd('back'));
 assert.deepEqual(writes,[]);
 await page.click(cmd('options'));
 await page.fill(field('limit'),'3');
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('copy'),{state:'detached'});
 assert.equal(await page.locator(cmd('qr')).count(),0);
 assert.match(await page.textContent('#public-links'),/Limit reached/);
 assert.deepEqual(writes,[{action:'options',id:'a',confirm:true,revision:'first',limit:3,autoCheck:true}]);
 s.externalCheck=false;
 await page.click(cmd('reload'));
 await page.click(cmd('options'));
 await page.fill(field('limit'),'');
 assert.match(await page.textContent(cmd('impact')),/downloads again/);
 await page.uncheck(field('autoCheck'));
 await responsive(page);
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('copy'));
 assert.deepEqual(writes[1],{action:'options',id:'a',confirm:true,revision:'first-2',limit:0,autoCheck:false});
 assert.match(await page.textContent(cmd('stats')),/Downloads.*3.*Sent 4.8/s);
 await page.click(cmd('options'));
 assert.equal(await page.locator(field('autoCheck')).count(),0);
});
test('New links validate username and password together and show only the login in review',async t=>{
 const {page,writes}=await panel(t,'ru');
 await page.click(cmd('new'));
 await page.click('[data-usb-item="1"]');
 await page.fill(field('username'),'Почта+1');
 await page.click(submit);
 assert.equal(await page.locator('#public-links dialog').count(),0);
 await page.fill(field('password'),'test-only-example');
 for(const name of ['bad:name','bad name','ю'.repeat(33),'<b>']){
  await page.fill(field('username'),name);
  assert.match(await page.textContent('#pl-credentials-error'),/логине/);
  await page.click(submit);
  assert.equal(await page.locator('#public-links dialog').count(),0);
 }
 await page.fill(field('username'),'Почта+1');
 await page.click(submit);
 assert.match(await page.innerText('#public-links dialog'),/логин Почта\+1/);
 assert.ok(!(await page.innerHTML('#public-links dialog')).includes('test-only-example'));
 assert.deepEqual(writes,[]);
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('copy'));
 assert.equal(writes[0].username,'Почта+1');
 assert.equal(writes[0].password,'test-only-example');
 assert.match(await page.innerText('#public-links'),/логин Почта\+1/);
 assert.ok(!(await page.innerHTML('#public-links')).includes('test-only-example'));
});
test('Named recipients, individual quotas, one-time clipboard and safe access removal',async t=>{
 const {page,writes}=await panel(t,'ru',[{...sample,protected:true,recipients:[{name:'file',used:0,limit:0}]}]);
 await page.evaluate(()=>{document.execCommand=command=>{if(command!=='copy')return false;window.savedText=document.activeElement.value;return true}});
 await page.click(cmd('people'));
 await page.click(cmd('apply'));
 await page.fill(field('username'),'file');
 await page.click(cmd('generate'));
 const secret=await page.inputValue(field('password'));
 assert.match(secret,/^[A-Za-z0-9_-]{20}$/);
 assert.ok(await page.isDisabled(cmd('apply')));
 await page.fill(field('username'),'Ольга');
 await page.fill(field('quota'),'2');
 await responsive(page);
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('bundle'));
 assert.deepEqual(writes[0].recipient,{mode:'add',name:'Ольга',limit:2,password:secret});
 assert.equal((await page.innerHTML('#public-links')).includes(secret),false);
 assert.equal(await page.evaluate(()=>window.savedText),undefined);
 await page.click(cmd('bundle'));
 await page.waitForSelector(cmd('bundle'),{state:'detached'});
 assert.equal(await page.locator('#public-links textarea').count(),0);
 assert.equal(await page.evaluate(()=>window.savedText),[sample.url,'Логин · Ольга','Пароль · '+secret].join('\n'));
 await page.click(cmd('options'));
 assert.ok(await page.isDisabled(field('accessMode')+' option[value=remove]'));
 await page.click(cmd('back'));
 await page.click(cmd('people'));
 await page.click(cmd('user-0'));
 await page.fill(field('quota'),'3');
 await page.click(cmd('apply'));
 await page.waitForSelector('#public-links:not([inert]) [data-pl=people]');
 assert.deepEqual(writes[1].recipient,{mode:'quota',name:'file',limit:3});
 await page.click(cmd('people'));
 await page.click(cmd('drop-1'));
 await page.click(cmd('apply'));
 await page.waitForSelector('#public-links:not([inert]) [data-pl=people]');
 assert.deepEqual(writes[2].recipient,{mode:'remove',name:'Ольга'});
});
test('A download link can pause, renew and resume with its own speed and history',async t=>{
 const {page,writes}=await panel(t,'en',[{...sample,journal:[{login:'Test<em>',peer:'127.0.0.1',bytes:5,time:123456,complete:true}]}]);
 await page.click(cmd('delivery'));
 assert.ok(await page.isDisabled(cmd('apply')));
 await page.check(field('paused'));
 await page.fill(field('speedKiB'),'2048');
 await page.fill(field('until'),'2020-01-01T10:30');
 assert.ok(await page.isDisabled(cmd('apply')));
 await page.fill(field('until'),'2090-10-10T18:00');
 const end=await page.evaluate(()=>Date.parse('2090-10-10T18:00')/1000);
 await responsive(page);
 await page.click(cmd('apply'));
 await page.getByText('Paused',{exact:true}).waitFor();
 assert.deepEqual(writes[0].delivery,{paused:true,speedKiB:2048,expires:end});
 await page.click(cmd('delivery'));
 assert.equal(await page.isChecked(field('paused')),true);
 await page.uncheck(field('paused'));
 await page.fill(field('until'),'');
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('qr'));
 assert.deepEqual(writes[1].delivery,{paused:false,speedKiB:2048,expires:0});
 await page.click(cmd('journal'));
 assert.match(await page.innerText('#public-links dialog'),/Test<em>/);
 assert.equal(await page.locator('#public-links dialog em').count(),0);
 await page.click(cmd('back'));
 assert.equal(writes.length,2);
});
test('File settings add protection, rename only, rotate the password or explicitly remove protection',async t=>{
 const {page,writes,s}=await panel(t,'en',[{...sample,limit:10}]);
 const mode=field('accessMode'),name=field('username'),secret=field('password');
 const open=async value=>{await page.click(cmd('options'));await page.selectOption(mode,value)};
 const save=async()=>{await page.click(cmd('apply'));await page.waitForSelector('#public-links:not([inert]) [data-pl=options]')};
 await open('edit');
 assert.ok(await page.isDisabled(cmd('apply')));
 await page.fill(secret,'a');
 assert.ok(await page.isDisabled(cmd('apply')));
 await page.fill(secret,'fixture-password');
 assert.ok(await page.isEnabled(cmd('apply')));
 await save();
 assert.deepEqual(writes[0],{action:'options',revision:'first',confirm:true,id:'a',autoCheck:false,limit:10,access:{mode:'set',username:'file',password:'fixture-password'}});
 await open('edit');
 assert.equal(await page.inputValue(name),'file');
 assert.equal(await page.inputValue(secret),'');
 assert.ok(await page.isDisabled(cmd('apply')));
 await page.fill(name,'invalid:name');
 assert.ok(await page.isDisabled(cmd('apply')));
 await page.fill(name,'new.name');
 await save();
 assert.deepEqual(writes[1].access,{mode:'rename',username:'new.name'});
 await open('edit');
 assert.equal(await page.inputValue(name),'new.name');
 await page.fill(secret,'new-fixture');
 await page.fill(field('limit'),'15');
 await responsive(page);
 assert.ok(await page.locator('#public-links dialog').evaluate(el=>el.scrollWidth<=el.clientWidth));
 await save();
 assert.equal(writes[2].limit,15);
 assert.deepEqual(writes[2].access,{mode:'set',username:'new.name',password:'new-fixture'});
 await open('remove');
 assert.match(await page.innerText(cmd('remove-warning')),/without a username or password/);
 assert.ok(await page.isDisabled(cmd('apply')));
 await page.check(field('confirmRemoval'));
 await page.click(cmd('back'));
 assert.equal(writes.length,3);
 await open('remove');
 assert.ok(await page.isDisabled(cmd('apply')));
 await page.check(field('confirmRemoval'));
 await save();
 assert.deepEqual(writes[3].access,{mode:'remove'});
 assert.equal(s.links[0].url,sample.url);
 assert.equal(s.links[0].downloads,sample.downloads);
 assert.match(await page.innerText('#public-links'),/Anyone with the link/);
});
test('Legacy folder protection keeps file by default and discards abandoned credential edits',async t=>{
 const {page,writes}=await panel(t,'ru',[{...sample,folder:true,protected:true}]);
 assert.match(await page.innerText('#public-links'),/логин file/);
 await page.click(cmd('options'));
 await page.selectOption(field('accessMode'),'edit');
 await page.fill(field('password'),'discard-fixture');
 await page.selectOption(field('accessMode'),'remove');
 assert.equal(await page.inputValue(field('password')),'');
 assert.match(await page.innerText(cmd('remove-warning')),/папку и новые файлы/);
 await page.check(field('confirmRemoval'));
 await page.selectOption(field('accessMode'),'keep');
 await page.fill(field('limit'),'9');
 await page.click(cmd('apply'));
 await page.waitForSelector('#public-links:not([inert]) [data-pl=options]');
 assert.deepEqual(writes,[{action:'options',limit:9,autoCheck:false,confirm:true,id:'a',revision:'first'}]);
 assert.match(await page.innerText('#public-links'),/логин file/);
});
test('QR uses a local authenticated request and an isolated SVG image, never an external URL',async t=>{
 const {page,writes}=await panel(t,'ru',[{...sample,protected:true}]);
 const calls=[],urls=[];
 page.on('request',req=>urls.push(req.url()));
 await page.route('**/api/public-link-qr',r=>{
  const q=r.request();
  assert.equal(q.method(),'POST');
  assert.equal(q.headers()['x-csrf-token'],'test');
  calls.push(q.postDataJSON());
  return r.fulfill({json:{svg:'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 23 23"><rect x="1" width="21" height="21"/><script>window.injected=true</script></svg>'}});
 });
 await page.click(cmd('qr'));
 await page.waitForSelector('dialog .pl-qr:visible');
 assert.match(await page.textContent('#public-links dialog'),/Передайте пароль отдельно/);
 assert.ok((await page.getAttribute('.pl-qr','src')).startsWith('data:image/svg+xml'));
 assert.equal(await page.locator('#public-links dialog svg, #public-links dialog script').count(),0);
 assert.deepEqual(calls,[{id:'a',revision:'first'}]);
 assert.ok(urls.every(u=>u.startsWith('http://router.test/')&&!u.includes(token)));
 await responsive(page);
 await page.click(cmd('close'));
 await page.waitForSelector('.pl-qr',{state:'detached'});
 assert.deepEqual(writes,[]);
});
test('Closing a QR dialog prevents late results from reopening it, errors do not show broken codes',async t=>{
 const {page}=await panel(t,'en',[{...sample}]);
 let release;
 const received=new Promise(resolve=>{
  void page.route('**/api/public-link-qr',route=>{
   release=()=>route.fulfill({json:{svg:'<svg xmlns="http://www.w3.org/2000/svg"/>'}});
   resolve();
  });
 });
 await page.click(cmd('qr'));
 await received;
 await page.keyboard.press('Escape');
 await release();
 await page.waitForSelector('#public-links dialog',{state:'detached'});
 await page.route('**/api/public-link-qr',route=>route.fulfill({status:409,json:{error:'link_changed'}}));
 await page.click(cmd('qr'));
 await page.waitForSelector(cmd('qr-status')+'.warn');
 assert.match(await page.textContent(cmd('qr-status')),/Links changed/);
 assert.ok(await page.isHidden('.pl-qr'));
});
test('USB manager selection prefills the draft exactly once and never publishes on navigation',async t=>{
 const {page,writes}=await panel(t,'en');
 await page.evaluate(async volume=>{
  const root=document.querySelector('#file-content');
  root.innerHTML=publicLinks.render();
  await publicLinks.bind(root,{volume,path:'Reports/Annual',folder:true});
 },volume);
 assert.equal(await page.inputValue(field('kind')),'folder');
 await page.waitForSelector('[data-usb=selected]');
 assert.match(await page.textContent('[data-usb=selected]'),/Reports\/Annual/);
 await page.click(submit);
 assert.match(await page.textContent('dialog[open]'),/including those you add later/);
 await page.click(cmd('back'));
 await page.click(cmd('cancel'));
 await page.click(cmd('new'));
 assert.equal(await page.inputValue(field('kind')),'file');
 assert.ok(await page.isDisabled(submit));
 assert.deepEqual(writes,[]);
});

test('File requests require a password, a limited lifetime and separate review',async t=>{
 const {page,writes}=await panel(t,'en');
 await page.click(cmd('request'));
 await page.getByRole('button',{name:'Docs<em>/'}).click();
 await page.click('[data-usb=choose]');
 assert.ok(await page.isDisabled(submit));
 await page.fill(field('password'),'unit-test-fixture');
 await page.fill(field('uploadMiB'),'2049');
 assert.ok(await page.isDisabled(submit));
 await page.fill(field('uploadMiB'),'17');
 await responsive(page);
 await page.click(submit);
 assert.match(await page.textContent('#public-links dialog'),/One file up to 17 MiB/);
 assert.deepEqual(writes,[]);
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('copy'));
 assert.equal(writes.length,1);
 assert.equal(writes[0].action,'request');
 assert.equal(writes[0].uploadMiB,17);
 assert.equal(writes[0].path,'Docs<em>');
 assert.equal(Object.keys(writes[0]).length,13);
 assert.equal(writes[0].confirm,true);
 assert.ok(writes[0].expires*1000>Date.now());
 assert.equal(await page.locator(cmd('qr')).count(),1);
 assert.equal(await page.locator(cmd('replace')+','+cmd('options')).count(),0);
 assert.ok(!(await page.textContent('#public-links')).includes(token));
 assert.match(await page.textContent('#public-links'),/Upload only/);
});

test('A file request can use a separate login without exposing the password',async t=>{
 const {page,writes}=await panel(t,'en');
 await page.click(cmd('request'));
 await page.getByRole('button',{name:'Docs<em>/'}).click();
 await page.click('[data-usb=choose]');
 await page.fill(field('username'),'partner@example.com');
 assert.ok(await page.isDisabled(submit));
 await page.fill(field('password'),'fixture-test-only');
 await page.click(submit);
 const review=await page.innerText('#public-links dialog');
 assert.match(review,/username partner@example\.com/);
 assert.doesNotMatch(review,/fixture-test-only/);
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('copy'));
 assert.equal(writes[0].username,'partner@example.com');
 assert.equal(writes[0].action,'request');
 assert.equal(await page.locator(cmd('options')).count(),0);
});
test('Standalone recipient page sends one raw file only on explicit click',async t=>{
 const {page}=await fixture(t,'en');
 const src=require('node:fs').readFileSync(require('node:path').join(__dirname,'../public_link_upload.go'),'utf8');
 const body=src.split('const linkUploadPage = `')[1].split('`')[0].replaceAll('@limit','1').replaceAll('@nonce','ZW50cm9weQ==');
 const target='https://files.router.example:8443/u/fake-for-test-only';
 const sent=[];
 await page.route(target,async r=>{
  const q=r.request();
  if(q.method()==='GET')return r.fulfill({contentType:'text/html; charset=utf-8',headers:{'Content-Security-Policy':"default-src 'none'; script-src 'nonce-ZW50cm9weQ=='; style-src 'nonce-ZW50cm9weQ=='; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"},body});
  sent.push({method:q.method(),url:q.url(),h:await q.allHeaders()});
  return r.fulfill({status:201,body:''});
 });
 await page.goto(target);
 await page.setViewportSize({width:320,height:680});
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 await page.setInputFiles('#file',{name:'larger.txt',mimeType:'text/plain',buffer:Buffer.alloc(1048577)});
 assert.ok(await page.isDisabled('#send'));
 await page.setInputFiles('#file',{name:'document.txt',mimeType:'text/plain',buffer:Buffer.from('test')});
 assert.ok(await page.isEnabled('#send'));
 assert.equal(sent.length,0);
 await page.click('#send');
 await page.waitForFunction(()=>/File sent|Файл передан/.test(document.querySelector('#status').textContent));
 assert.equal(sent.length,1);
 assert.equal(sent[0].method,'POST');
 assert.equal(sent[0].url,target);
 assert.equal(sent[0].h['content-type'],'application/octet-stream');
 assert.equal(sent[0].h['x-tsk-upload'],'1');
 assert.equal(sent[0].h.origin,new URL(target).origin);
 assert.equal(sent[0].h['content-disposition'],undefined);
 assert.ok(await page.isDisabled('#send'));
});

test('Download landing page uses its own QR and keeps the direct URL unchanged',async t=>{
 const {page,writes}=await panel(t,'en',[{...sample}]);
 const calls=[];
 await page.route('**/api/public-link-qr',r=>{
  calls.push(r.request().postDataJSON());
  return r.fulfill({json:{svg:'<svg xmlns="http://www.w3.org/2000/svg"/>'}});
 });
 await page.evaluate(()=>{window.copySelection=text=>{window.lastCopied=text}});
 await page.check(cmd('page'));
 await page.click(cmd('copy'));
 assert.equal(await page.evaluate(()=>window.lastCopied),sample.url+'/page');
 await page.click(cmd('qr'));
 await page.waitForSelector('.pl-qr:visible');
 assert.deepEqual(calls,[{id:'a',revision:'first',page:true}]);
 await page.click(cmd('close'));
 await page.uncheck(cmd('page'));await page.click(cmd('copy'));
 assert.equal(await page.evaluate(()=>window.lastCopied),sample.url);
 assert.deepEqual(writes,[]);
 assert.ok(!(await page.content()).includes(token));
});

test('Link page appearance, bounded PNG, preview, timed resume and opt-in history',async t=>{
 const {page,writes}=await panel(t,'ru',[{...sample}]);
 const png='iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=';
 await page.click(cmd('presentation'));
 assert.ok(await page.isDisabled(cmd('apply')));
 await page.fill(field('pageTitle'),'Test <mark>');
 assert.ok(!await page.locator('#public-links dialog mark').count());
 for(const key of ['preview','resume','archive'])await page.check(field(key));
 await page.setInputFiles(field('pageLogo'),{name:'bad.png',mimeType:'image/png',buffer:Buffer.from('bad')});
 assert.ok(await page.isDisabled(cmd('apply')));
 await page.setInputFiles(field('pageLogo'),{name:'good.png',mimeType:'image/png',buffer:Buffer.from(png,'base64')});
 await page.waitForSelector(cmd('logo'));
 await responsive(page);
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('presentation'));
 assert.deepEqual(writes,[{action:'presentation',id:'a',confirm:true,revision:'first',presentation:{archive:true,resume:true,preview:true,title:'Test <mark>',logo:png}}]);
 await page.click(cmd('presentation'));
 await page.click(cmd('clear-logo'));
 assert.ok(await page.isHidden(cmd('logo')));
 await page.click(cmd('back'));
 assert.equal(writes.length,1);
});
test('Live downloads show speed, confirm stopping only the selected request',async t=>{
 const {page,writes}=await panel(t,'en',[{...sample,transfers:[{id:'one',login:'a<em>',bytes:200,size:500,started:1234,speed:30},{id:'two',login:'b',bytes:100,size:300,started:1235,speed:42}]}]);
 await page.click(cmd('transfers'));
 await page.waitForSelector('#public-links dialog progress');
 assert.equal(await page.locator('#public-links dialog progress').count(),2);
 assert.match(await page.innerText(cmd('streams')),/a<em>/);
 assert.equal(await page.locator('#public-links dialog em').count(),0);
 await page.click(cmd('stop-0'));
 assert.equal(writes.length,0);
 await page.click(cmd('apply'));
 await page.waitForSelector('#public-links dialog progress');
 assert.equal(await page.locator('#public-links dialog progress').count(),1);
 assert.deepEqual(writes,[{action:'cancel-transfer',revision:'first',id:'a',transfer:'one',confirm:true}]);
});
test('Limit an extra folder user to a subfolder and cap their bandwidth',async t=>{
 const {page,writes}=await panel(t,'en',[{...sample,folder:true,protected:true,recipients:[{name:'file',limit:0,used:0},{name:'guest',limit:3,used:1}]}]);
 await page.click(cmd('people'));
 await page.click(cmd('user-1'));
 await page.fill(field('personalSpeed'),'1200');
 await page.fill(field('subfolder'),'../notes');
 assert.ok(await page.isDisabled(cmd('apply')));
 await page.fill(field('subfolder'),'Contracts/2027');
 await page.click(cmd('apply'));
 await page.waitForSelector(cmd('people'));
 assert.deepEqual(writes[0].recipient,{mode:'quota',name:'guest',speedKiB:1200,subfolder:'Contracts/2027',limit:3});
});
test('Multi-file requests set a cap and recipient sends each file in sequence',async t=>{
 const {page,writes}=await panel(t,'en');
 await page.click(cmd('request'));
 await page.getByRole('button',{name:'Docs<em>/'}).click();
 await page.click('[data-usb=choose]');
 await page.fill(field('password'),'unit-test-fixture');
 await page.fill(field('uploadCount'),'17');
 assert.ok(await page.isDisabled(submit));
 await page.fill(field('uploadCount'),'2');
 await page.click(submit);
 assert.match(await page.innerText('#public-links dialog'),/2 files, each up to/);
 await page.click(cmd('apply'));await page.waitForSelector(cmd('copy'));
 assert.equal(writes[0].uploadCount,2);
 const src=require('node:fs').readFileSync(require('node:path').join(__dirname,'../public_link_upload.go'),'utf8');
 const body=src.split('const linkUploadPage = `')[1].split('`')[0].replaceAll('@limit','1').replaceAll('@remaining','2').replaceAll('@nonce','ZW50cm9weQ==');
 const target='https://files.router.example:8443/u/fake-for-test-only';
 const sent=[];
 await page.route(target,async r=>{
  const q=r.request();
  if(q.method()==='GET')return r.fulfill({contentType:'text/html; charset=utf-8',body});
  sent.push(q.postData());return r.fulfill({status:201,body:''});
 });
 await page.goto(target);
 const items=['first','second','extra'].map(data=>({name:data+'.txt',mimeType:'text/plain',buffer:Buffer.from(data)}));
 await page.setInputFiles('#file',items);
 assert.ok(await page.isDisabled('#send'));
 await page.setInputFiles('#file',items.slice(0,2));
 await page.click('#send');
 await page.waitForFunction(()=>/Files sent · 2|Передано файлов · 2/.test(document.querySelector('#status').textContent));
 assert.deepEqual(sent,['first','second']);
 assert.ok(await page.isDisabled('#file'));
});

test('Folder ZIP copy uses the same grant and leaves the regular link intact',async t=>{
 const {page,writes}=await panel(t,'ru',[{...sample,folder:true,protected:true}]);
 await page.setViewportSize({width:320,height:820});
 await page.evaluate(()=>{document.execCommand=()=>{window.copied=window.getSelection().toString();return true}});
 await page.click(cmd('copy-zip'));
 assert.equal(await page.evaluate(()=>window.copied),sample.url+'/zip');
 await page.click(cmd('copy'));
 assert.equal(await page.evaluate(()=>window.copied),sample.url);
 assert.deepEqual(writes,[]);
 await responsive(page);
});


test('Public folder picker works offline under its script hash from 320 px',async t=>{
 const fs=require('node:fs'),path=require('node:path');
 const {createHash}=require('node:crypto');
 const {page}=await fixture(t,'ru'),errors=[];
 const code=['public_link_picker.go','public_link_design.go'].map(file=>
  fs.readFileSync(path.resolve(__dirname,'..',file),'utf8').replace(/\r\n/g,'\n')).join('\n');
 const take=key=>code.split('const '+key+' = `')[1].split('`')[0];
 const js=take('publicPickerJS');
 const digest=createHash('sha256').update(js).digest('base64');
 const url='/d/'+token,zip=url+'/pick/-/'+'b'.repeat(64)+'/';
 const model={url,zip,prefix:'Документы',items:[
  {name:'Альбом',dir:true,size:4096,modified:3000},
  {name:'Альбом/Кадр.webp',size:1024,preview:true,modified:2000},
  {name:'Альбом/План.pdf',size:1024,preview:true,modified:2010},
  {name:'Бюджет.zip',size:3072,modified:5000},
  {name:'Ярлык <img onerror=alert()> '+'я'.repeat(60),size:5,modified:4000},
 ]};
 const html='<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><style>'+
  take('publicSheet')+take('publicPickerCSS')+'</style><main><section class="picker"><div class="lead">'+take('publicFolderIcon')+
  '<div class="head"><h1>Мои документы</h1></div><a href="#" class="action">Скачать всю папку</a></div>'+
  take('publicPickerBody')+'<script type="application/json" id="catalog">'+JSON.stringify(model).replaceAll('<','\\u003c')+
  '</script><script>'+js+'</script></section></main>';
 page.on('pageerror',e=>errors.push(e.message));
 const target='http://downloads.test'+url+'/browse';
 await page.route(target,route=>route.fulfill({contentType:'text/html; charset=utf-8',headers:{
  'Content-Security-Policy':"default-src 'none'; script-src 'sha256-"+digest+"'; img-src data:; base-uri 'none'; frame-ancestors 'none'; form-action 'none'; style-src 'unsafe-inline'; sandbox allow-downloads allow-scripts"
 },body:html}));
 for(const width of [320,390,1440]){
  await page.setViewportSize({width,height:730});
  await page.emulateMedia({colorScheme:width===320?'dark':'light'});
  await page.goto(target);
  await page.locator('#browser').waitFor();
  const names=()=>page.locator('#rows bdi').allTextContents();
  assert.equal((await names())[0],'Альбом');
  assert.equal(await page.locator('#rows img').count(),0);
  await page.selectOption('#order','size');
  assert.match((await names())[0],/^Ярлык/);
  await page.click('#direction');
  assert.equal((await names())[0],'Бюджет.zip');
  await page.selectOption('#order','modified');
  assert.equal((await names()).at(-1),'Альбом');
  await page.getByRole('checkbox',{name:'Выбрать Бюджет.zip'}).check();
  await page.fill('#search','ПЛАН');
  await page.getByText('Альбом/План.pdf',{exact:true}).waitFor();
  assert.equal(await page.locator('a[rel=noreferrer]').getAttribute('href'),
   url+'/preview/0/'+Buffer.from('Документы/Альбом/План.pdf').toString('base64url'));
  await page.click('#all');
  assert.equal(await page.getAttribute('#download','href'),zip+'18');
  await page.click('#up');
  await page.getByRole('checkbox',{name:'Выбрать Альбом',exact:true}).check();
  assert.equal(await page.getAttribute('#download','href'),zip+'12');
  assert.match(await page.textContent('#summary'),/5 КиБ/);
  await page.getByRole('button',{name:'Альбом',exact:true}).click();
  assert.equal(await page.locator('#rows input:disabled:checked').count(),2);
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth),width);
  assert.deepEqual(await page.locator('#browser').evaluate(el=>Array.from(el.querySelectorAll('button,a,input,select'))
   .filter(n=>n.getBoundingClientRect().right>innerWidth+1).map(n=>n.id||n.textContent)),[]);
  await page.click('#clear');
  assert.equal(await page.isVisible('#download'),false);
 }
 assert.deepEqual(errors,[]);
});

test('Folder style editor validates short links, exclusion paths and mobile sizes',async t=>{
 const {page,writes}=await panel(t,'ru',[{...sample,folder:true,protected:true}],null,null,true);
 await page.click(cmd('style'));
 const d=page.locator('dialog:visible');
 await d.locator('[name=alias]').fill('no/slash');
 assert.equal(await d.locator('[data-pl=apply]').isDisabled(),true);
 await d.locator('[name=alias]').fill('Distrib');
 await d.locator('[name=hidden]').fill('Secret\n../etc');
 assert.equal(await d.locator('[data-pl=apply]').isDisabled(),true);
 await d.locator('[name=hidden]').fill('Secret/\nPhotos/private.jpg\nSecret');
 await responsive(page);
 assert.match(await d.locator('[data-pl=sample]').textContent(),/\/d\/distrib$/);
 await d.locator('[data-pl=apply]').click();
 await page.locator(cmd('copy-short')).waitFor({timeout:4000});
 assert.deepEqual(writes[0].style,{alias:'distrib',theme:'',hidden:'Secret\nPhotos/private.jpg'});
 assert.equal(writes.length,1);
});
test('VPS folder sync is opt-in and can be stopped without deletion',async t=>{
 const {page}=await panel(t,'en',[{...sample,folder:true}],null,null,true);
 const calls=[];
 await page.route('**/api/usb-replica',route=>{
  const data=route.request().postDataJSON();calls.push(data.action);
  if(data.action==='folder'){
   assert.equal(data.sync,true); assert.equal(data.revision,'first');
   return route.fulfill({json:{url:'https://files.example.org/test?browse=1',login:'file',password:'only-once',until:1900000000}});
  }
  return route.fulfill({json:{copies:[{id:'d'.repeat(48),until:1900000000,file:'docs.zip',folder:true,base:'https://files.example.org',verified:true,next:1800000000}]}});
 });
 const d=page.locator('dialog.replica-dialog');
 await page.click('[data-mirror-id]',{timeout:4000});
 const sync=d.locator('[name=syncFolder]');
 assert.equal(await sync.isChecked({timeout:3000}),false);
 await sync.check();
 await d.locator('[name=base]').fill('https://files.example.org');
 await d.locator('[name=password]').fill('x'.repeat(32));
 page.once('dialog',x=>x.accept());await d.locator('[type=submit]').click();
 assert.match(await d.locator('textarea').inputValue({timeout:3000}),/browse=1/);
 await d.locator('[data-close]').click();
 await d.waitFor({state:'detached'});
 await page.click('[data-replica-manager]');
 page.once('dialog',x=>x.accept());await d.locator('[data-unsync]').click({timeout:4000});
 await d.locator('[data-unsync]').waitFor({state:'hidden',timeout:3000});
 assert.deepEqual(calls,['view','folder','view','unsync']);
});

async function vpsOwner(t,copies,lang='en'){
 const {page,writes}=await panel(t,lang,[{...sample,folder:true}],null,null,true);
 const calls=[],d=page.locator('dialog.replica-dialog');
 await page.route('**/api/usb-replica',route=>{
  const request=route.request(),q=request.postDataJSON();
  assert.equal(request.headers()['x-csrf-token'],'test');calls.push(q);
  if(q.action==='view')return route.fulfill({json:{copies}});
  assert.equal(q.confirm,true);
  if(q.action==='health')return route.fulfill({json:{version:'11.5',files:3,folders:5,catalogs:2,bytes:1024,maxBytes:68719476736}});
  if(q.action==='sync-now'){copies[0].last=1800000001;copies[0].state='ok'}
  if(['catalog','folder'].includes(q.action))return route.fulfill({json:{url:'https://files.example.org/test?browse=1',login:'file',password:'show-once',until:0}});
  return route.fulfill({json:{ok:true,until:0}});
 });
 const confirm=()=>page.once('dialog',x=>x.accept());
 const open=async()=>{await page.click('[data-replica-manager]');await d.locator('[data-tab=copies][aria-pressed=true]').waitFor({timeout:3000})};
 return {page,calls,d,open,confirm,writes};
}
const vpsFolder=(n,overrides={})=>({id:n.toString(16).padStart(48,'0'),verified:true,file:'docs'+n+'.zip',base:'https://files.example.org',folder:true,until:0,...overrides});
test('VPS service status works with no prior copies and stays owner-only',async t=>{
 const {page,calls,d,open,confirm}=await vpsOwner(t,[]);
 await open();await d.locator('[data-tab=health]').click();
 await d.locator('[name=base]').fill('https://files.example.org');
 const pw=d.locator('[name=password]');
 await pw.fill('b'.repeat(32));confirm();await d.locator('button[type=submit]').click();
 await d.locator('[data-health] dl').waitFor({timeout:3000});
 assert.deepEqual(calls,[{action:'view'},{action:'health',base:'https://files.example.org',password:'b'.repeat(32),confirm:true}]);
 assert.equal(await pw.inputValue(),'');
 assert.deepEqual((await d.locator('[data-health] dd').allTextContents()).slice(0,4),['11.5','3','5','2']);
 await d.locator('[data-close]').click();
 await page.click(cmd('reload'));await page.waitForSelector('[data-replica-manager]');
 await page.evaluate(()=>{session.role='viewer'});
 await page.click('[data-replica-manager]');assert.equal(await d.count(),0);
 await page.click(cmd('reload'));await page.waitForSelector(cmd('new'));
 assert.equal(await page.locator('[data-replica-manager],[data-mirror-id]').count(),0);
 assert.equal(calls.length,2);
});
test('VPS catalog limits selection to verified folders on a single server and warns on no expiry',async t=>{
 const copies=Array.from({length:17},(_,i)=>vpsFolder(i+1));
 copies[0].file='<em>Inbox</em>';
 copies.push(vpsFolder(18,{folder:false}),vpsFolder(19,{verified:false}),vpsFolder(20,{catalog:true}),vpsFolder(21,{until:1}));
 for(const i of [22,23])copies.push(vpsFolder(i,{base:'https://other.example.org'}));
 const {page,calls,d,open,writes}=await vpsOwner(t,copies,'ru');
 await page.setViewportSize({width:320,height:680});await open();await d.locator('[data-tab=catalog]').click();
 const pw=d.locator('[name=password]'),checks=d.locator('[data-folders] input'),submit=d.locator('button[type=submit]');
 assert.equal(await checks.count(),17);assert.equal(await d.locator('[data-folders] em').count(),0);
 assert.ok(await d.evaluate(x=>x.scrollWidth<=x.clientWidth));
 await d.locator('[name=catalogName]').fill('Папки');
 await checks.first().check();assert.ok(await submit.isDisabled());
 await checks.nth(1).check();assert.ok(await submit.isEnabled());
 await d.locator('[data-folders]').evaluate(x=>{for(const b of [...x.querySelectorAll('input')].slice(2,16))b.click()});
 assert.ok(await checks.last().isDisabled());assert.equal(await d.locator('[data-count]').innerText(),'16 / 16');
 await pw.fill('x'.repeat(32));await d.locator('[name=base]').selectOption('https://other.example.org');
 assert.equal(await pw.inputValue(),'');assert.equal(await checks.count(),2);assert.ok(await submit.isDisabled());
 await checks.first().check();await checks.last().check();
 await d.locator('[name=forever]').check();assert.ok(await d.locator('[name=days]').isDisabled());
 await pw.fill('y'.repeat(32));
 let warning='';
 page.once('dialog',dialog=>{warning=dialog.message();return dialog.dismiss()});
 await submit.click();assert.match(warning,/бессрочный доступ/);assert.equal(calls.length,1);
 page.once('dialog',dialog=>dialog.accept());await submit.click();
 assert.match(await d.locator('textarea').inputValue({timeout:3000}),/show-once\nБессрочно/);
 assert.deepEqual(calls[1],{action:'catalog',base:'https://other.example.org',name:'Папки',ids:copies.slice(-2).map(r=>r.id),days:0,password:'y'.repeat(32),confirm:true});
 assert.equal(writes.length,0);
});
test('VPS sync now refreshes state without sending secrets and renewal or catalog revocation targets the selected copy',async t=>{
 const copies=[vpsFolder(1,{next:1900000000,delta:true,state:'retry'}),vpsFolder(2,{catalog:true,folder:false})];
 const {calls,d,open,confirm}=await vpsOwner(t,copies);
 await open();
 assert.match(await d.locator('[data-sync-info]').innerText(),/Update failed.*Changes only/);
 confirm();await d.locator('[data-sync-now]').click();
 await d.getByText(/Last successful check/).waitFor({timeout:3000});
 assert.deepEqual(calls.slice(1),[{action:'sync-now',id:copies[0].id,confirm:true},{action:'view'}]);
 await d.locator('[name=copyIndex]').selectOption('1');assert.ok(await d.locator('[data-sync-now]').isHidden());
 assert.match(await d.locator('[data-info]').innerText(),/browse=1/);
 await d.locator('[data-renew]').click();await d.locator('[name=forever]').check();await d.locator('[name=password]').fill('w'.repeat(32));
 confirm();await d.locator('button[type=submit]').click();await d.getByText(/New expiry/).waitFor({timeout:3000});
 assert.deepEqual(calls[3],{action:'renew',id:copies[1].id,days:0,password:'w'.repeat(32),confirm:true});
 await d.locator('[data-delete]').click();const pw=d.locator('[name=password]');assert.equal(await pw.inputValue(),'');
 await pw.fill('x'.repeat(32));confirm();await d.locator('button[type=submit]').click();
 await d.getByText('Deleted from VPS.').waitFor({timeout:3000});
 assert.deepEqual(calls[4],{action:'delete',id:copies[1].id,password:'x'.repeat(32),confirm:true});
 assert.equal(await d.locator('[name=copyIndex] option').count(),1);
});

test('Advanced upload is a separate choice and caps 256 files of 64 GiB',async t=>{
 const {page,writes}=await panel(t,'en');
 await page.click(cmd('request'));
 await page.getByRole('button',{name:'Docs<em>/'}).click();
 await page.click('[data-usb=choose]');
 await page.fill(field('password'),'unit-test-fixture');
 assert.equal(await page.isChecked(field('uploadBatch')),false);
 await page.check(field('uploadBatch'));
 await page.fill(field('uploadMiB'),'65537');assert.ok(await page.isDisabled(submit));
 await page.fill(field('uploadMiB'),'65536');
 await page.fill(field('uploadCount'),'257');assert.ok(await page.isDisabled(submit));
 await page.fill(field('uploadCount'),'256');
 await page.click(submit);
 assert.match(await page.innerText('#public-links dialog'),/dedicated folder/);
 await page.click(cmd('apply'));await page.waitForSelector(cmd('copy'));
 assert.equal(writes[0].uploadBatch,true);
 assert.equal(writes[0].uploadMiB,65536);
 assert.equal(writes[0].uploadCount,256);
});

test('Advanced upload preserves nested names, sends two files in parallel and verifies the prefix after reload',async t=>{
 const {page}=await fixture(t,'en');
 const src=require('node:fs').readFileSync(require('node:path').join(__dirname,'../public_link_upload_page.go'),'utf8');
 const body=src.split('const linkUploadBatchPage = `')[1].split('`')[0].replaceAll('@limit','1').replaceAll('@remaining','2').replaceAll('@maxFiles','2').replaceAll('@chunk','4').replaceAll('@nonce','ZW50cm9weQ==');
 const target='https://files.router.example:8443/u/fake-for-test-only';
 const names=['Category/Папка/Фото 1.txt','Category/ABC.txt'];
 const calls=[],keys=new Map(),origins=new Set(),errors=[];
 page.on('pageerror',e=>errors.push(String(e)));
 const hash=data=>require('node:crypto').createHash('sha256').update(data).digest();
 const proof=hash(Buffer.concat([Buffer.alloc(32),hash('abcd')])).toString('hex');
 let active=0,peak=0,broken=false;
 await page.route(target,async r=>{
  const q=r.request();
  if(q.method()==='GET')return r.fulfill({contentType:'text/html; charset=utf-8',body,headers:{
   'Referrer-Policy':'no-referrer',
   'Content-Security-Policy':"default-src 'none'; script-src 'nonce-ZW50cm9weQ=='; style-src 'nonce-ZW50cm9weQ=='; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
  }});
  const h=await q.allHeaders();
  const op=h['x-tsk-upload'],key=h['x-tsk-key'],name=Buffer.from(h['x-tsk-name'],'base64url').toString('utf8');
  origins.add(h.origin);
  if(keys.has(name)&&keys.get(name)!==key)errors.push('Key changed');
  keys.set(name,key);
  if(op==='status')return r.fulfill({json:broken?{offset:4,done:name===names[1],remaining:1,proof}:{offset:0,done:false,remaining:2}});
  const offset=Number(h['x-tsk-offset']);
  calls.push([name,offset]);active++;peak=Math.max(active,peak);
  await new Promise(resolve=>setTimeout(resolve,80));active--;
  if(name===names[0]&&offset===0)return r.fulfill({status:204});
  if(name===names[0]&&!broken){broken=true;return r.fulfill({status:409})}
  return r.fulfill({status:201});
 });
 const select=()=>page.evaluate(names=>{
  const dt=new DataTransfer();
  for(const [i,name] of names.entries()){
   const file=new File([i?'abcd':'abcdefgh'],name.split('/').pop(),{lastModified:1});
   Object.defineProperty(file,'webkitRelativePath',{value:name});dt.items.add(file);
  }
  const input=document.querySelector('#folder');input.files=dt.files;input.dispatchEvent(new Event('change'));
 },names);
 await page.setViewportSize({width:320,height:680});await page.goto(target);
 await select();assert.equal(calls.length,0);
 assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 await page.click('#send');await page.waitForSelector('#stop:visible',{timeout:5000});
 assert.equal(peak,2);assert.equal(calls.length,3);
 await page.reload();await select();await page.click('#send');
 await page.waitForFunction(()=>/All files confirmed|Получатель подтвердил/.test(document.querySelector('#status').textContent),null,{timeout:5000});
 assert.deepEqual(calls.slice(2),[[names[0],4],[names[0],4]]);
 assert.ok(await page.isDisabled('#files'));
 assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 assert.deepEqual([...origins],['https://files.router.example:8443']);
 assert.deepEqual(errors,[]);
});

test('Advanced upload confirms arrivals once and refuses a changed prefix on the sender side',async t=>{
 const {page}=await panel(t,'en');
 const notice={id:'receipt-a',count:3,at:1};
 await page.evaluate(notice=>{publicLinks.incoming(notice);publicLinks.incoming(notice)},notice);
 assert.equal(await page.locator('#toasts .toast').filter({hasText:'Files received · 3'}).count(),1);
 await page.evaluate(notice=>publicLinks.incoming(notice),{...notice,id:'receipt-b',count:5});
 assert.equal(await page.locator('#toasts .toast').filter({hasText:'Files received · 2'}).count(),1);
 const src=require('node:fs').readFileSync(require('node:path').join(__dirname,'../public_link_upload_page.go'),'utf8');
 const body=src.split('const linkUploadBatchPage = `')[1].split('`')[0].replaceAll('@limit','1').replaceAll('@remaining','2').replaceAll('@maxFiles','2').replaceAll('@chunk','4').replaceAll('@nonce','ZW50cm9weQ==');
 const target='https://files.router.example:8443/u/fake-for-test-only';
 const actions=[];
 await page.route(target,async r=>{
  const q=r.request();
  if(q.method()==='GET')return r.fulfill({contentType:'text/html; charset=utf-8',body});
  const op=q.headers()['x-tsk-upload'];actions.push(op);
  if(op==='status')return r.fulfill({json:{offset:4,done:false,remaining:2,proof:'0'.repeat(64)}});
  return r.fulfill({status:204});
 });
 await page.goto(target);
 const file={name:'changed.txt',mimeType:'text/plain',buffer:Buffer.from('abcdefgh')};
 await page.setInputFiles('#files',{...file,name:'.hidden'});assert.ok(await page.isDisabled('#send'));
 await page.setInputFiles('#files',file);await page.click('#send');
 await page.waitForSelector('#stop:visible');
 assert.match(await page.innerText('#status'),/File changed|Файл изменился/);
 await page.click('#stop');await page.waitForSelector('#stop',{state:'hidden'});
 assert.deepEqual(actions,['status','cancel']);assert.ok(await page.isEnabled('#files'));
});

test('Guest editor owns the only confirmation synchronously before the queued close event',async t=>{
 const {page,writes}=await panel(t,'en',[{...sample,folder:true,protected:true,recipients:[{name:'file',limit:0,used:0},{name:'guest',limit:3,used:1}]}]);
 await page.click(cmd('people'));
 const result=await page.locator(cmd('user-1')).evaluate(button=>{
  button.click();
  const root=document.querySelector('#public-links');
  const scope=root.querySelector('dialog[open] [name=subfolder]');
  scope.value='../notes';
  scope.dispatchEvent(new Event('input',{bubbles:true}));
  return [root.querySelectorAll('#pl-review-title').length,root.querySelectorAll('[data-pl=apply]').length,root.querySelector('[data-pl=apply]').disabled];
 });
 assert.deepEqual(result,[1,1,true]);
 assert.equal(writes.length,0);
});

test('Cloud controls scope schedules, users and trash to a verified receipt', async t=>{
 const info=vpsFolder(1,{next:1900000000}),calls=[];
 const {page,d,open,confirm}=await vpsOwner(t,[info]);
 await page.setViewportSize({width:320,height:680});await open();
 await page.route('**/api/usb-replica',route=>{
  const q=route.request().postDataJSON();calls.push(q);
  return route.fulfill({json:{ok:true,next:1900000300,users:[{name:'reader',limit:1048576}],trashUntil:q.op==='trash'?1900000000:0}});
 });
 const cloud=d.locator('[data-cloud]');
 await cloud.click();await d.locator('[name=minutes]').selectOption('360');confirm();await d.locator('[data-interval]').click();
 await d.locator('[data-interval]').waitFor({state:'detached',timeout:3000});
 assert.deepEqual(calls.shift(),{action:'schedule',id:info.id,minutes:360,confirm:true});
 await cloud.click();
 for(const op of ['status','limit','trash']){
  if(op==='limit'){
   await d.locator('[name=account]').selectOption('reader');await d.locator('[name=mib]').fill('8');
  }
  assert.ok(await d.evaluate(x=>x.scrollWidth<=x.clientWidth+1));
  await d.locator('[name=password]').fill('p'.repeat(32));confirm();await d.locator('[data-op='+op+']').click();
  await page.waitForFunction(()=>!document.querySelector('.replica-dialog [data-content]').inert,null,{timeout:3000});
  assert.equal(calls.at(-1).op,op);
 }
 assert.equal(calls[1].mib,8);assert.equal(calls[1].name,'reader');
 assert.ok(await d.locator('[data-info]').innerText().then(s=>s.includes('trash')));
 assert.ok(await d.locator('[data-sync-now]').isHidden());
});

test('Cloud library filters copies and identifies trash without exposing a link',async t=>{
 const {page,d,open}=await vpsOwner(t,[vpsFolder(1),vpsFolder(2,{trashUntil:1900000000})]);
 await page.setViewportSize({width:320,height:640});await open();await d.locator('[data-tab=library]').click();
 const entries=d.locator('[data-copy-index]');
 assert.equal(await entries.count(),2);
 await d.locator('[name=findCopy]').fill('docs1');
 assert.equal(await entries.count(),1);
 await d.locator('[name=findCopy]').fill('');
 await d.locator('[name=copyOrder]').selectOption('trash');
 assert.equal(await entries.count(),1);
 assert.ok(await d.evaluate(x=>x.scrollWidth<=x.clientWidth+1));
 await entries.click();assert.ok((await d.locator('[data-info]').innerText()).includes('trash'));
 assert.ok(await d.locator('[data-renew]').isHidden());
});
