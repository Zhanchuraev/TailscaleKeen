'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {fixture}=require('./troubleshoot-browser.cjs');

for(const lang of ['ru','en'])test('On-demand private route checks, exit cycles and HTTPS causes '+lang,async t=>{
 const {page}=await fixture(t,lang);
 let epoch='r1';
 const calls=[],checks=[],target='peer3',prefix='10.1.0.0/16';
 const self={id:'self',ip:'100.64.0.1',name:'A'},peers=['peer2',target,'peer4'].map((id,i)=>({
  id,name:i===0?'B <img src=x>':i===1?'C':'D',ip:'100.64.0.'+(i+2),online:true,status:'ready',role:'admin',extras:{topology:true,activePath:i<2,probe:i===1}
 }));
 const exit={self:'peer2',peer2:'peer3',peer3:'self',peer4:''};
 await page.route('**/api/session',r=>r.fulfill({json:{configured:true,authenticated:true,user:'owner',role:'owner',csrf:'fixture',version:'11.0.0'}}));
 await page.route('**/api/dashboard',r=>r.fulfill({json:{config:{tun:'opkgtun0'},devices:{},jobs:[],system:{},panel_version:'11.0.0',tailscale:{
  monitor_epoch:epoch,backend_state:'Running',online:true,health:[],prefs:{},self:{ID:'self',HostName:'Router'},peers:[{ID:target,HostName:'C',Online:true,PrimaryRoutes:[prefix,'1.1.1.1/32','0.0.0.0/0','fd12:3456::/64','fd7a:115c:a1e0:b1a::/64']}]}}}));
 await page.route('**/api/fleet',r=>r.fulfill({json:{realm:'local',ready:true,self,peers}}));
 await page.route('**/api/fleet-control',async r=>{
  const q=r.request().postDataJSON();checks.push(q.source);
  assert.deepEqual(Object.keys(q).sort(),['realm','source']);
  // Exercise both response orders without changing the displayed cycle.
  if(q.source===(lang==='ru'?'self':'peer2'))await new Promise(resolve=>setTimeout(resolve,150));
  return r.fulfill({json:{source:q.source,pending:null,network:{settings:{exit_node:exit[q.source]}}}});
 });
 await page.route('**/api/fleet-extra',r=>{
  const q=r.request().postDataJSON();calls.push(q);
  assert.equal(q.realm,'local');assert.equal(r.request().headers()['x-csrf-token'],'fixture');
  assert.notEqual(q.source,'peer4');
  if(q.kind==='probe')return r.fulfill({json:{stage:'done',status:429,cause:'rate_limit',ip:'1.1.1.1',route:'<img src=x>'}});
  assert.deepEqual(q.params,{action:'route',target,prefix});
  return r.fulfill({json:{from:q.source,to:target,epoch:'r1',prefix,at:1,witness:'10.1.0.1',ping:{state:'ok',ms:4.7,path:'direct'},lookup:q.source===target?'hairpin':'tunnel'}});
 });
 await page.route('**/api/network-insights',r=>r.fulfill({json:{epoch:'r1',test:{stage:'tcp',cause:'refused',first_cause:'timeout',attempts:2,first_stage:'tcp'}}}));
 await page.reload();
 await page.locator('#route-discover').waitFor();
 assert.equal(checks.length,0);
 await page.click('#route-discover');
 await page.locator('#route-compare:visible').waitFor();
 assert.equal(calls.length,0);assert.equal(checks.length,4);
 assert.match(await page.innerText('#route-cycles'),/A → B <img src=x> → C → A/);
 assert.equal(await page.locator('#route-check-fleet img').count(),0);
 assert.equal(await page.locator('#route-target option').count(),2);
 const form=page.locator('#route-compare');
 assert.equal(await form.locator(':checked[type=checkbox]').count(),1);
 assert.equal(await form.locator('[type=checkbox]').count(),3);
 await form.locator('[type=checkbox]').nth(2).check();
 await form.locator('[type=submit]').click();
 await page.locator('#route-proofs table').waitFor();
 assert.match(await page.innerText('#route-proofs'),/4\.7/);
 assert.match(await page.innerText('#route-proofs'),/Возможная петля|Possible loop/);
 assert.equal(calls.length,2);
 await page.selectOption('#route-method','site');
 assert.equal(await page.locator('#route-proofs table').count(),0);
 assert.equal(await form.locator('[type=checkbox]').count(),2);
 await form.locator('[type=checkbox]').nth(1).check();
 await page.fill('#route-host','example.org');
 await form.locator('[type=submit]').click();
 await page.locator('#route-proofs table').waitFor();
 assert.equal(calls.length,4);
 assert.match(await page.innerText('#route-proofs'),/HTTP 429/);
 assert.match(await page.innerText('#route-proofs'),/частоту запросов|rate-limited/);
 assert.equal(await page.locator('#route-proofs img').count(),0);
 assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 await page.fill('#insight-site','example.org');await page.click('#insight-run');
 await page.waitForSelector('#insight-result h3');
 assert.match(await page.innerText('#insight-result'),/отклонено|refused/);
 assert.match(await page.innerText('#insight-result'),/Истекло|timed out/);
 exit.peer3='';
 await page.click('#route-discover');
 await page.waitForSelector('#route-compare:visible');
 assert.doesNotMatch(await page.innerText('#route-cycles'),/→/);
 epoch='r2';
 await page.evaluate(()=>refresh(false));
 await page.waitForSelector('#route-compare',{state:'hidden'});
 assert.equal(await page.locator('#route-host').inputValue(),'');
 assert.equal(await page.locator('#route-sources input').count(),0);
 assert.equal(await page.locator('#route-target option').count(),0);
 assert.equal(await page.locator('#route-cycles').innerText(),'');
 assert.equal(await page.locator('#route-discover').isEnabled(),true);
});
test('Non-owner diagnostics do not request fleet control',async t=>{
 const {page}=await fixture(t,'ru');
 assert.equal(await page.locator('#route-discover').count(),0);
});
