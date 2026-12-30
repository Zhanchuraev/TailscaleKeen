// Run with Playwright installed, e.g. TSK_CHROMIUM_CHANNEL=chrome node --test tests/lan-peer-browser.cjs.
const {before,after,test}=require('node:test');
const {chromium}=require('playwright');
const path=require('node:path');
const assert=require('node:assert/strict');
const web=path.resolve(__dirname,'../web'), origin='http://lan.test';
const a='192.0.2.4 02:00:00:00:00:04', b='192.0.2.5 02:00:00:00:00:05';
const peer={ID:'client-1',HostName:'Phone <demo>',Online:true,TailscaleIPs:['100.64.5.32'],PrimaryRoutes:['198.51.100.0/24','0.0.0.0/0','::/0']};
const extra={ID:'client-2',HostName:'Backup',Online:false,TailscaleIPs:['100.64.5.74']};
const saved={mode:'selected',bridges:['br0'],devices:[a],device_bridges:{[a]:'br0'},grants:{[a]:[]},subnets:[],peer_grants:{[a]:[peer.ID]},peer_routes:{[peer.ID]:['198.51.100.0/24']}};
let browser;
before(async()=>{browser=await chromium.launch({channel:process.env.TSK_CHROMIUM_CHANNEL});});
after(async()=>{await browser?.close();});
async function fixture(t,lan,lang='ru',scan={}){
 const page=await browser.newPage();
 t.after(()=>page.context().close());
 page.setDefaultTimeout(5500);
 const errors=[],plans=[];
 page.on('pageerror',e=>errors.push(e.message));
 t.after(()=>assert.deepEqual(errors,[]));
 await page.route('**/*',async route=>{
  const url=new URL(route.request().url());
  if(url.origin!==origin)return route.abort();
  if(url.pathname==='/')return route.fulfill({path:path.join(web,'index.html')});
  if(url.pathname.startsWith('/static/'))return route.fulfill({path:path.join(web,url.pathname.slice(8))});
  const json=(json,status=200)=>route.fulfill({json,status});
  switch(url.pathname){
  case '/api/session':return json({configured:true,authenticated:true,version:'1.0',user:'test',csrf:'fixture'});
  case '/api/dashboard':return json({panel_version:'1.0',system:{},config:{},devices:{},jobs:[],lan_access:lan,lan_access_revision:'test',tailscale:{online:true,backend_state:'Running',version:'1',health:[],prefs:{},self:{},peers:[peer,extra]}});
  case '/api/lan-segments':return json([{id:'br0',name:'Home',networks:['192.0.2.0/24']}]);
  case '/api/lan-auto':return json(scan);
  case '/api/lan-devices':return json([a,b].map((d,i)=>({ip:d.split(' ')[0],mac:d.split(' ')[1],bridge:'br0',name:'Laptop '+i})));
  case '/api/actions/plan':{
   const body=route.request().postDataJSON();
   plans.push(body);
   const changes=[{name:'Источники подсетей · '+a,before:[],after:['Phone']}];
   if(body.params.subnets.length>64)changes.push({name:a,before:lan.grants[a],after:body.params.grants[a]});
   return json({id:'test',changes,message:'Проверьте выбранные сегменты и разрешённые подсети.',commands:[]});
  }
  default:return json({});
  }
 });
 await page.goto(origin+'/?lang='+lang+'#lan-access');
 await page.locator('#lan-access-form').waitFor();
 return {page, async plan(){
  await page.locator('#lan-access-form [type=submit]').click();
  await page.locator('#confirm[open]').waitFor();
  assert.equal(plans[0].lan_revision,'test');
  assert.equal(plans[0].action,'lan_access');
  return plans[0].params;
 }};
}
test('segment subscriptions opt in, inspect conflicts and send only trusted node IDs',async t=>{
 const scan={rows:[{id:peer.ID,prefix:'192.168.10.0/24',reason:'zerotier'}]};
 const {page,plan}=await fixture(t,{mode:'off',bridge:'br0',subnets:[],devices:[]},'en',scan);
 await page.locator('[data-lan-autostart]').click();
 assert.ok(await page.locator('#lan-access-form [type=submit]').isDisabled());
 await page.locator('[data-lan-source-list] input[value="client-1"]').check();
 await page.locator('[data-lan-scan] summary').click();
 await page.locator('[data-lan-find]').fill('192.168.10');
 await page.locator('[data-lan-candidates]').getByText('Overlaps ZeroTier').waitFor();
 const got=await plan();
 assert.deepEqual(got,{mode:'all',bridges:['br0'],devices:[],subnets:[],segment_sources:[peer.ID]});
});
test('the external adapter disables the segment toggle and reports active routes',async t=>{
 const {page}=await fixture(t,{mode:'all',bridges:['br0'],subnets:['10.1.1.0/24'],devices:[]},'ru',{block:'adapter',active:['192.168.10.0/24']});
 await page.locator('[data-lan-scan] summary').click();
 await page.locator('[data-lan-adapter]').filter({hasText:'192.168.10.0/24'}).waitFor();
 assert.ok(await page.locator('[name=segment_auto]').isDisabled());
});
test('automatic only from a clean policy with explicit selection',async t=>{
 const {page,plan}=await fixture(t,{mode:'off',bridge:'br0',subnets:[],devices:[]},'en');
 await page.locator('[data-lan-off] [data-lan-enable]').click();
 await page.locator('[data-lan-open]').click();
 await page.locator('[data-lan-choice]').first().click();
 await page.locator('[data-lan-peer]').selectOption(peer.ID);
 await page.locator('[data-lan-peer-add]').click();
 assert.deepEqual(await plan(), {mode:'selected',bridges:['br0'],subnets:[],devices:[a],grants:{[a]:[]},peer_grants:{[a]:[peer.ID]},device_modes:{[a]:'peers'}});
 assert.match(await page.locator('#confirm-changes').innerText(),/Subnet sources/);
});
test('existing source, pending source and missing source remain editable without granting a manual route',async t=>{
 const lan={...saved,devices:[a,b],device_bridges:{[a]:'br0',[b]:'br0'},grants:{[a]:[],[b]:['203.0.113.0/24']},subnets:['203.0.113.0/24'],peer_grants:{[a]:[peer.ID,'gone']}};
 const {page,plan}=await fixture(t,lan,'en');
 assert.match(await page.locator('[data-lan-peer-rows]').innerText(),/198\.51\.100\.0\/24/);
 assert.match(await page.locator('[data-lan-peer-rows]').innerText(),/Unavailable device/);
 assert.doesNotMatch(await page.locator('[data-lan-peer-rows]').innerText(),/0\.0\.0\.0\/0/);
 await page.locator('[data-lan-peer-remove="gone"]').click();
 await page.locator('[data-lan-peer]').selectOption(extra.ID);
 await page.locator('[data-lan-peer-add]').click();
 await page.locator('[data-lan-index="1"]').click();
 const params=await plan();
 assert.deepEqual(params.peer_grants,{[a]:[peer.ID,extra.ID],[b]:[]});
 assert.deepEqual(params.grants,lan.grants);
 assert.deepEqual(params.subnets,lan.subnets);
 assert.equal(params.peer_routes,undefined);
});
test('remove last rule requires confirmation and prepares off',async t=>{
 const {page,plan}=await fixture(t,saved);
 page.once('dialog',d=>d.dismiss());
 await page.locator('[data-lan-remove]').click();
 assert.equal(await page.locator('[data-lan-peer-remove]').count(),1);
 page.once('dialog',d=>d.accept());
 await page.locator('[data-lan-remove]').click();
 assert.equal((await plan()).mode,'off');
});
test('legacy policy remains manual until a source is explicitly chosen',async t=>{
 const {page,plan}=await fixture(t,{mode:'selected',bridges:['br0'],devices:[a],device_bridges:{[a]:'br0'},subnets:['203.0.113.0/24']});
 assert.equal(await page.locator('[data-lan-fixed]').isChecked(),true);
 const params=await plan();
 assert.equal(params.peer_grants,undefined);
 assert.deepEqual(params.grants,{[a]:['203.0.113.0/24']});
});
test('paging and filtering 300 manual LAN subnets preserve the complete draft and review',async t=>{
 const subnets=Array.from({length:300},(_,i)=>`10.${Math.floor(i/256)}.${i%256}.0/24`);
 const {page,plan}=await fixture(t,{...saved,peer_grants:{},subnets,grants:{[a]:[subnets[0]]}},'en');
 await page.setViewportSize({width:320,height:820});
 const pager=page.locator('[data-lan-routes]'),search=pager.locator('input.search');
 assert.equal(await pager.locator('[data-lan-fixed]').count(),50);
 await pager.locator('[data-next]').click();
 await pager.locator('[data-lan-fixed]').last().check();
 await search.fill('10.1.');
 await search.press('Enter');
 assert.equal(await page.locator('#confirm[open]').count(),0);
 assert.equal(await pager.locator('[data-lan-fixed]').count(),44);
 await page.locator('[data-lan-select]').click();
 await search.fill('10.1.2.0/24');
 await page.locator('[data-lan-clear]').click();
 await search.fill('10.0.');
 await page.locator('[data-lan-select]').click();
 await search.fill('');
 await pager.locator('[data-lan-fixed]').first().uncheck();
 assert.equal(await page.locator('[data-lan-chosen]').innerText(),'298 of 300');
 assert.ok(await pager.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
 const params=await plan();
 assert.deepEqual(params.subnets,subnets);
 const expected=subnets.filter((_,i)=>i!==0&&i!==258);
 assert.deepEqual(params.grants[a],expected);
 const after=page.locator('#confirm-changes .pub-expanded').last();
 await after.locator('summary').click();
 assert.deepEqual((await after.locator('div').textContent()).split('\n'),expected);
});
test('automatic LAN warnings clear on refresh and large lists stay expanded without changing grants',async t=>{
 const routes=Array.from({length:150},(_,i)=>`10.9.${i}.0/24`);
 const lan={...saved,capacity_warning:true,peer_routes:{[peer.ID]:routes}};
 const {page,plan}=await fixture(t,lan,'en');
 const warning=page.locator('[data-lan-capacity]'),list=page.locator('[data-lan-peer-info] details');
 assert.match(await warning.innerText(),/No new routes were added/);
 await list.locator('summary').click();
 await list.locator('div').focus();
 await list.locator('div').evaluate(el=>el.scrollTop=100);
 routes.push('10.9.150.0/24');
 delete lan.capacity_warning;
 await page.evaluate(()=>refresh(false));
 assert.ok(await warning.isHidden());
 assert.ok(await list.locator('div').isVisible());
 assert.ok(await list.locator('div').evaluate(el=>el===document.activeElement&&el.scrollTop===100));
 assert.deepEqual((await list.locator('div').textContent()).split('\n'),routes);
 const params=await plan();
 assert.equal(params.capacity_warning,undefined);
 assert.deepEqual(params.peer_grants,lan.peer_grants);
});
test('responsive rules in both languages',async t=>{
 for(const lang of ['ru','en']){
  const {page}=await fixture(t,saved,lang);
  await page.locator('.lan-peer').waitFor();
  for(const width of [320,390,750,768,1024,1440]){
   await page.setViewportSize({width,height:820});
   const overflow=await page.evaluate(()=>[...document.querySelectorAll('.lan-device-area, .lan-device-editor, .lan-device-list, .lan-peer, .lan-peer-picker')].filter(el=>el.scrollWidth>el.clientWidth+1).map(el=>el.className));
   assert.deepEqual(overflow,[],lang+' '+width);
  }
 }
});
test('removing the last automatic source without manual subnets offers to disable rules',async t=>{
 const {page,plan}=await fixture(t,saved,'en');
 page.once('dialog',d=>d.dismiss());
 await page.locator('[data-lan-peer-remove]').click();
 assert.equal(await page.locator('[data-lan-peer-remove]').count(),1);
 page.once('dialog',d=>d.accept());
 await page.locator('[data-lan-peer-remove]').click();
 assert.equal((await plan()).mode,'off');
});
test('a route change refreshes the active prefixes and preserves unsaved edits and focus',async t=>{
 const lan={...saved,peer_routes:{[peer.ID]:[]},subnets:['203.0.113.0/24']};
 const {page,plan}=await fixture(t,lan,'en');
 assert.match(await page.locator('[data-lan-peer-rows]').innerText(),/No active subnets/);
 await page.locator('[data-lan-combine]').check();
 await page.locator('[data-lan-fixed]').check();
 const select=page.locator('[data-lan-peer]');
 await select.selectOption(extra.ID);
 await select.focus();
 lan.peer_routes[peer.ID]=['198.51.100.0/24'];
 await page.evaluate(()=>refresh(false));
 await page.getByText('198.51.100.0/24',{exact:true}).waitFor();
 assert.equal(await select.inputValue(),extra.ID);
 assert.equal(await select.evaluate(el=>document.activeElement===el),true);
 assert.equal(await page.locator('[data-lan-fixed]').isChecked(),true);
 const params=await plan();
 assert.deepEqual(params.grants,{[a]:['203.0.113.0/24']});
 assert.deepEqual(params.peer_grants,{[a]:[peer.ID]});
 assert.equal(params.peer_routes,undefined);
});
test('revoking a source on a mixed rule explicitly clears automatic grants',async t=>{
 const {page,plan}=await fixture(t,{...saved,grants:{[a]:['203.0.113.0/24']},subnets:['203.0.113.0/24']});
 await page.locator('[data-lan-peer-remove]').click();
 const params=await plan();
 assert.deepEqual(params.grants,{[a]:['203.0.113.0/24']});
 assert.deepEqual(params.peer_grants,{[a]:[]});
 assert.equal(params.mode,'selected');
});
test('a concurrent edit leaves the open draft and its original revision intact',async t=>{
 const {page,plan}=await fixture(t,saved,'en');
 await page.locator('[data-lan-peer]').selectOption(extra.ID);
 await page.locator('[data-lan-peer-add]').click();
 await page.route('**/api/dashboard',route=>route.fulfill({json:{
  panel_version:'1.0',system:{},config:{},devices:{},jobs:[],
  lan_access:{mode:'off',bridge:'br0',devices:[],subnets:[]},lan_access_revision:'different',
  tailscale:{online:true,backend_state:'Running',version:'1',health:[],prefs:{},self:{},peers:[peer,extra]},
 }}));
 await page.evaluate(()=>refresh(false));
 assert.equal(await page.locator('[data-lan-peer-remove]').count(),2);
 assert.deepEqual((await plan()).peer_grants,{[a]:[peer.ID,extra.ID]});
});
test('one card can switch to all while another keeps its static grants',async t=>{
 const fixed=['203.0.113.0/24'];
 const {page,plan}=await fixture(t,{...saved,devices:[a,b],device_bridges:{[a]:'br0',[b]:'br0'},subnets:fixed,grants:{[a]:fixed,[b]:fixed}},'en');
 const mode=page.locator('[data-lan-mode]');
 assert.equal(await mode.inputValue(),'peers');
 assert.equal(await page.locator('[data-lan-combine]').isChecked(),true);
 assert.deepEqual(await mode.locator('option').allTextContents(),['All Tailscale subnets','Selected Tailscale devices','Manual subnets','Block access']);
 await mode.selectOption('all');
 assert.match(await page.locator('[data-lan-automatic]').innerText(),/before applying/);
 assert.equal(await page.locator('[data-lan-peer], [data-lan-fixed]').count(),0);
 await page.locator('[data-lan-index="1"]').click();
 assert.equal(await mode.inputValue(),'manual');
 assert.equal(await page.locator('[data-lan-fixed]').isChecked(),true);
 const params=await plan();
 assert.deepEqual(params.device_modes,{[a]:'all',[b]:'manual'});
 assert.deepEqual(params.grants,{[a]:[],[b]:fixed});
 assert.deepEqual(params.peer_grants,{[a]:[],[b]:[]});
 assert.deepEqual(params.subnets,fixed);
});
test('active automatic routes refresh without rewriting an open draft',async t=>{
 const lan={...saved,peer_grants:{},device_modes:{[a]:'all'},peer_routes:{'*':['198.51.100.0/24']}};
 const {page,plan}=await fixture(t,lan);
 const live=page.locator('[data-lan-automatic]');
 assert.equal(await live.innerText(),'198.51.100.0/24');
 lan.peer_routes['*']=['203.0.113.9/32'];
 await page.evaluate(()=>refresh(false));
 assert.equal(await live.innerText(),'203.0.113.9/32');
 await page.locator('[data-lan-mode]').selectOption('deny');
 await page.evaluate(()=>refresh(false));
 assert.match(await page.locator('.lan-mode-info').innerText(),/заблокирует IPv4/);
 const params=await plan();
 assert.deepEqual(params.device_modes,{[a]:'deny'});
 assert.deepEqual(params.grants,{[a]:[]});
 assert.equal(params.peer_routes,undefined);
 assert.deepEqual(params.subnets,[]);
});
test('switching off the duplicate fixed grant keeps only the selected source',async t=>{
 const fixed=['198.51.100.0/24'];
 const {page,plan}=await fixture(t,{...saved,grants:{[a]:fixed},subnets:fixed});
 await page.locator('[data-lan-combine]').uncheck();
 assert.equal(await page.locator('[data-lan-fixed]').count(),0);
 const params=await plan();
 assert.deepEqual(params.device_modes,{[a]:'peers'});
 assert.deepEqual(params.grants,{[a]:[]});
 assert.deepEqual(params.peer_grants,saved.peer_grants);
});
test('blocked device remains blocked when manually selecting another device',async t=>{
 const lan={...saved,device_modes:{[a]:'deny'},peer_grants:{},peer_routes:{},subnets:['203.0.113.0/24']};
 const {page,plan}=await fixture(t,lan,'en');
 assert.equal(await page.locator('[data-lan-mode]').inputValue(),'deny');
 await page.locator('[data-lan-open]').click();
 await page.locator('[data-lan-choice]').nth(1).click();
 await page.locator('[data-lan-fixed]').check();
 const params=await plan();
 assert.deepEqual(params.device_modes,{[a]:'deny',[b]:'manual'});
 assert.deepEqual(params.grants,{[a]:[],[b]:lan.subnets});
});

test('IP lookup finds the containing subnet and explains why an offline route is waiting',async t=>{
 const scan={rows:[{id:peer.ID,prefix:'192.168.10.0/24',reason:'peer-offline'},{id:extra.ID,prefix:'192.168.100.0/24',reason:'manual'}]};
 const {page}=await fixture(t,{mode:'off',bridge:'br0',subnets:[],devices:[]},'en',scan);
 await page.locator('[data-lan-scan] summary').click();
 await page.locator('[data-lan-find]').fill('192.168.10.23');
 await page.locator('[data-lan-candidates]').getByText('Source offline').waitFor();
 assert.equal(await page.locator('[data-lan-candidates] .route-line').count(),1);
 await page.locator('[data-lan-find]').fill('192.168.110.12');
 assert.match(await page.locator('[data-lan-candidates]').innerText(),/Subnet not found/);
});
test('migration requires explicit trust and a parked launcher before the panel preview',async t=>{
 const rows=[{id:peer.ID,prefix:'192.168.10.0/24',reason:''},{id:extra.ID,prefix:'192.168.100.0/24',reason:'peer-offline'}];
 const {page,plan}=await fixture(t,{mode:'off',bridge:'br0',subnets:[],devices:[]},'ru',{block:'adapter',active:['192.168.10.0/24'],transition:'ready',rows});
 await page.setViewportSize({width:320,height:780});
 await page.locator('[data-lan-scan] summary').click();
 await page.locator('[data-lan-handover] summary').click();
 await page.locator('[data-lan-prepare]').click();
 assert.ok(await page.locator('[data-lan-ssh]').isHidden());
 await page.locator('[data-lan-source-list] input[value="client-1"]').check();
 await page.locator('[data-lan-trusted]').check();
 assert.match(await page.locator('[data-lan-shell]').inputValue(),/stop; mv/);
 assert.equal(await page.locator('#lan-access-form [type="submit"]').isDisabled(),true);
 assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 await page.locator('[data-lan-source-options] summary').click();
 await page.locator('[data-lan-exclusions]').fill('8.8.8.8/32');
 assert.ok(await page.locator('[data-lan-ssh]').isHidden());
 await page.locator('[data-lan-exclusions]').fill('10.0.0.0/8');
 await page.route('**/api/lan-auto',route=>route.fulfill({json:{transition:'parked',rows,block:''}}));
 await page.locator('[data-lan-recheck]').click();
 const got=await plan();
 assert.deepEqual(got,{mode:'all',bridges:['br0'],devices:[],subnets:[],segment_sources:[peer.ID],segment_exclusions:['10.0.0.0/8']});
});
test('local trust pins reserves, preview needs a separate confirmation and edits invalidate it',async t=>{
 const scan={transition:'ready',block:'adapter',active:[],trust:'verified',reserves:['10.0.0.0/8'],rows:[{id:peer.ID,prefix:'192.168.10.0/24',reason:'peer-offline'}]};
 const {page}=await fixture(t,{mode:'off',bridge:'br0',subnets:[],devices:[]},'ru',scan);
 const requests=[];
 await page.route('**/api/lan-handover',route=>{
  requests.push(route.request().postDataJSON());
  return route.fulfill({json:{ticket:'abc',routes:{}}});
 });
 await page.locator('[data-lan-scan] summary').click();
 await page.locator('[data-lan-handover] summary').click();
 await page.locator('[data-lan-prepare]').click();
 const x=page.locator('[data-lan-exclusions]');
 assert.equal(await x.inputValue(),'10.0.0.0/8');
 await page.locator('[data-lan-source-list] input[value="client-1"]').check();
 await page.locator('[data-lan-trusted]').check();
 assert.ok(await page.locator('[data-lan-ssh]').isHidden());
 await page.locator('[data-lan-transfer]').click();
 await page.locator('[data-lan-commit]').waitFor();
 assert.deepEqual(requests,[{action:'preview',direction:'migrate',sources:[peer.ID],exclusions:['10.0.0.0/8']}]);
 await x.fill('');
 assert.ok(await page.locator('[data-lan-trust]').isHidden());
 assert.ok(await page.locator('[data-lan-commit]').isHidden());
 await x.fill('10.0.0.0/8');
 await page.locator('[data-lan-trusted]').check();
 await page.locator('[data-lan-transfer]').click();
 await Promise.all([page.waitForResponse('**/api/dashboard'),page.locator('[data-lan-commit]').click()]);
 assert.deepEqual(requests[2],{action:'apply',ticket:'abc',confirm:true});
});
test('a verified parked launcher restores only after an explicit review',async t=>{
 const {page}=await fixture(t,{mode:'off',bridge:'br0',subnets:[],devices:[]},'en',{transition:'parked',trust:'verified',rows:[]});
 const requests=[];
 await page.route('**/api/lan-handover',route=>{
  requests.push(route.request().postDataJSON());
  return route.fulfill({json:{ticket:'abc'}});
 });
 await page.locator('[data-lan-scan] summary').click();
 await page.locator('[data-lan-handover] summary').click();
 await page.locator('[data-lan-trusted]').check();
 await page.locator('[data-lan-transfer]').click();
 await page.locator('[data-lan-commit]').waitFor();
 assert.match(await page.locator('[data-lan-commit]').innerText(),/Restore and start/);
 await page.locator('[data-lan-discard]').click();
 assert.ok(await page.locator('[data-lan-commit]').isHidden());
 assert.deepEqual(requests,[{action:'preview',direction:'restore'}]);
});
test('a saved launcher only offers restoration with panel access off',async t=>{
 const {page}=await fixture(t,{mode:'off',bridge:'br0',subnets:[],devices:[]},'en',{transition:'parked',rows:[]});
 await page.locator('[data-lan-scan] summary').click();
 await page.locator('[data-lan-handover] summary').click();
 await page.locator('[data-lan-trusted]').check();
 assert.match(await page.locator('[data-lan-shell]').inputValue(),/before-panel.+mode=="off".+start/);
 await page.locator('[data-lan-prepare]').click();
 assert.equal(await page.locator('[data-lan-shell]').inputValue(),'');
});

test('migration blocks partial adapter priorities and unsafe launchers', async t=>{
 for(const scan of [{transition:'manual'},{transition:'ready',previewBlock:'busy'},{transition:'manual',trust:'blocked'}]){
  const {page}=await fixture(t,{mode:'off',bridge:'br0',subnets:[],devices:[]},'en',{block:'adapter',...scan});
  await page.locator('[data-lan-scan] summary').click();
  await page.locator('[data-lan-handover] summary').click();
  assert.ok(await page.locator('[data-lan-prepare]').isHidden());
  assert.equal(await page.locator('[data-lan-shell]').inputValue(),'');
  assert.match(await page.locator('[data-lan-step]').innerText(),/in use|Inspect/);
 }
});
test('retained exclusions are explicit and a cleared draft is not silently discarded',async t=>{
 const state={mode:'all',bridges:['br0'],devices:[],subnets:[],segment_sources:[peer.ID],segment_exclusions:['10.0.0.0/8']};
 const {page,plan}=await fixture(t,state,'en',{rows:[]});
 const field=page.locator('[data-lan-exclusions]');
 assert.equal(await field.inputValue(),'10.0.0.0/8');
 const submit=page.locator('#lan-access-form [type="submit"]');
 for(const invalid of ['10.0.0.1/8','192.0.2.0/24','0.0.0.0/0','10.0.0.0/33']){
  await field.fill(invalid);
  assert.ok(await submit.isDisabled());
 }
 await field.fill('');
 const got=await plan();
 assert.deepEqual(got.segment_exclusions,[]);
 assert.deepEqual(got.segment_sources,[peer.ID]);
});
