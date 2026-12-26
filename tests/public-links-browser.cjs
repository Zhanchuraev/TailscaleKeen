'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {fixture,capture}=require('./serve-browser.cjs');
const volume='a'.repeat(64),token='dummy-only-token';
const sample={id:'a',mode:'keendns',domain:'files.router.example:8443',port:18100,bind:'127.0.0.1',peer:'',volume,path:'doc.pdf',name:'doc.pdf',expires:0,protected:false,downloads:3,url:'https://files.router.example:8443/d/'+token,active:true,available:true};
async function panel(t,lang,links=[],dnsAccess,externalCheck){
 const {page,lan}=await fixture(t,lang);
 const s={revision:'first',ip:lan.ip,lan:['192.168.1.1'],peers:lan.peers,suggest:18101,keendns:sample.domain,links,dnsAccess,externalCheck};
 const writes=[];
 await page.route('**/api/taildrop',route=>route.fulfill({json:{revision:'b'.repeat(64),files:[],targets:[]}}));
 await page.route('**/api/public-links',route=>{
  const r=route.request();
  if(r.method()==='POST'){
   assert.equal(r.headers()['x-csrf-token'],'test');
   const b=r.postDataJSON();
   writes.push(b);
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
   if(b.action==='create')s.links.push({...sample,id:'i'+writes.length,name:b.path,path:b.path,mode:b.mode,domain:b.domain,port:b.port,peer:b.peer,bind:b.bind||s.ip,protected:!!b.password,expires:b.expires});
   if(b.action==='replace')s.links=s.links.map(v=>v.id===b.id?{...v,path:b.path,name:b.path}:v);
   if(b.action==='revoke')s.links=s.links.filter(v=>v.id!==b.id);
  }
  return route.fulfill({json:s});
 });
 await page.route('**/api/share-usb-list',route=>{
  const q=route.request().postDataJSON();
  return route.fulfill({json:{volumes:[{id:volume,name:'USB',base:''}],entries:q.volume?[{name:'a<em>1.pdf',size:23000},{name:'edit.zip',size:47}]:[],path:q.path}});
 });
 await page.evaluate(()=>location.hash='files');
 await page.click('[data-file-tab=public]');
 await page.waitForSelector('[data-pl=new]');
 return {page,s,writes};
}
const cmd=a=>`#public-links [data-pl=${a}]`;
const field=n=>`#public-links [name=${n}]`;
const submit='#public-links [type=submit]';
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
 assert.deepEqual(writes,[{action:'create',mode:'keendns',domain:sample.domain,bind:'192.168.1.1',port:18100,peer:'',password:'',expires:0,confirm:true,revision:'first',volume,path:'a<em>1.pdf'}]);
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
 assert.deepEqual(writes[1],{action:'create',mode:'vps',domain:'edge.example',port:18101,bind:'',peer:'100.64.1.5',password:'sample-test-only',expires:await page.evaluate(()=>Date.parse('2035-01-01T12:00')/1000),path:'edit.zip',volume,confirm:true,revision:'first'});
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
 assert.match(await page.textContent('#public-links'),/Полных скачиваний · 3/);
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
