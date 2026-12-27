// The shared route fixture supplies publications, peers, list feeds and the
// plan/confirm API. Only the group-capable dashboard is different here.
const {test,assert,fixture,fits,revision,review,apply}=require('./route-fixture.cjs');
const catalog={version:'1.37.0',publish:true,catalog:true};
const dialog='.pub-dialog[open]',save=dialog+' [type=submit]',submit='#receiver-form [type=submit]';
const groupName=dialog+' [name=groupName]',scope=dialog+' [name=scope]',source=dialog+' [name=source]';
const mac=row=>row.split(' ')[1].toLowerCase();
const block=name=>({name,scope:'all',members:[],sources:[],lists:{}});
const row=i=>'[data-group="'+i+'"]';
async function open(t,options={},setup=()=>{}){
 const result=await fixture(t,{...catalog,...options});
 const {page,state}=result;
 const dashboard=await page.evaluate(()=>data),lan=dashboard.lan_access;
 dashboard.route_groups=true;
 setup(lan);
 let applied=0;
 await page.route('**/api/dashboard',r=>{
  if(state.applies.length>applied){
   Object.assign(lan,state.plans.at(-1).params);
   applied=state.applies.length;
  }
  return r.fulfill({json:dashboard});
 });
 await page.reload();
 await page.click('#pub-receive');
 await page.waitForSelector('#pub-add-group');
 return {...result,lan};
}
async function add(page,name,which='all',mode='off'){
 await page.click('#pub-add-group');
 await page.fill(groupName,name);
 await page.selectOption(scope,which);
 await page.selectOption(source,mode);
}
async function checkLayout(page,lang){
 for(const theme of ['light','dark']){
  await page.evaluate(theme=>applyTheme(theme),theme);
  await fits(page);
  const clipped=await page.locator('#pub-groups,#receiver-form,#pub-sources,#pub-clients').evaluateAll(nodes=>
   nodes.filter(n=>n.scrollWidth>n.clientWidth+1).map(n=>n.id||n.tagName));
  assert.deepEqual(clipped,[]);
 }
 if(lang==='en')assert.doesNotMatch(await page.innerText('#panel-receive')+await page.locator(dialog).allInnerTexts(),/[а-яё]/i);
}

for(const [width,lang] of [[320,'ru'],[390,'en'],[1024,'ru'],[1440,'en']]){
 test('multi-source group keeps individual choices and disabled devices at '+width,async t=>{
  const {page,state,lan}=await open(t,{width,lang},lan=>{
   const [a]=lan.devices,denied='192.168.10.7 02:00:00:00:00:07';
   lan.public_sources={[a]:['office']};
   lan.public_lists={[a]:{office:['c'.repeat(32)]}};
   lan.public_dns=[a];
   lan.devices.push(denied);
   lan.device_modes[denied]='deny';
   lan.grants[denied]=[];
  });
  const name='<Video> & '+('x'.repeat(38));
  assert.equal(await page.isDisabled(submit),true);
  assert.equal(await page.locator('#pub-receivers tbody tr').count(),2);
  await add(page,name,'except','peers');
  assert.match(await page.innerText('#pub-source-summary'),lang==='en'?/one or more/:/один или несколько/);
  assert.equal(await page.locator('#pub-clients input').count(),2);
  await page.locator('#pub-clients input').last().check();
  for(const [i,id] of ['home','office'].entries()){
   await page.check('[name=peer][value="'+id+'"]');
   const box=page.locator('[data-named="'+i+'"]');
   await box.locator('[name=allRoutes]').uncheck();
   await box.locator('[data-choices] input').check();
  }
  await page.check('[name=listDNS]');
  assert.match(await page.innerText('#pub-source-summary'),/2 \/ 64/);
  assert.match(await page.innerText('#pub-budget'),/2 \/ 8.*2 \/ 2048/);
  assert.match(await page.innerText('#pub-count'),/1 \/ 2/);
  await checkLayout(page,lang);
  await page.click(save);
  assert.ok((await page.innerText('#pub-group-rows')).includes(name));
  assert.equal(await page.locator('#pub-group-rows video').count(),0);
  assert.match(await page.locator('#pub-receivers tbody tr').first().innerText(),/home.*office.*DNS 42588/);
  assert.doesNotMatch(await page.locator('#pub-receivers tbody tr').last().innerText(),/Video/);
  await checkLayout(page,lang);
  assert.equal(state.plans.length,0);
  await page.locator(submit).evaluate(b=>{b.click();b.click()});
  await review(page);
  assert.equal(state.plans.length,1);
  const [{action,lan_revision,params}]=state.plans;
  assert.equal(action,'lan_access');
  assert.equal(lan_revision,revision);
  assert.deepEqual(params,{...lan,public_groups:[{name,scope:'except',members:[mac(lan.devices[1])],
   sources:['home','office'],lists:{home:['a'.repeat(32)],office:['b'.repeat(32)]},dns:true}]});
  await page.keyboard.press('Escape');
  await page.click('#receiver-reset');
  assert.equal(await page.locator('[data-group]').count(),0);
  assert.equal(await page.isDisabled(submit),true);
  assert.equal(state.applies.length,0);
 });
}

test('order, exceptions and reloaded rules track the same MAC after an address change',async t=>{
 const {page,state,lan}=await open(t);
 const [a,b]=lan.devices;
 await add(page,'Default');
 assert.equal(await page.isVisible('#pub-clients'),false);
 await page.click(save);
 await add(page,'Work','selected','peers');
 await page.locator('#pub-clients input').first().check();
 await page.check('[name=peer][value=home]');
 assert.match(await page.innerText('#pub-count'),/0 \/ 2/);
 await page.click(save);
 assert.equal(await page.isDisabled(row(0)+' [data-move="-1"]'),true);
 assert.equal(await page.isDisabled(row(1)+' [data-move="1"]'),true);
 assert.match(await page.innerText(row(1)),/0 \/ 2/);
 await page.getByRole('button',{name:'Move up · Work'}).click();
 assert.match(await page.innerText(row(0)),/1 \/ 2/);
 await page.getByRole('button',{name:'Move down · Work'}).click();
 assert.match(await page.innerText(row(0)),/2 \/ 2/);
 await page.getByRole('button',{name:'Move up · Work'}).click();
 await page.click(submit);
 await review(page);
 const work={name:'Work',scope:'selected',members:[mac(a)],sources:['home'],lists:{}};
 assert.deepEqual(state.plans.at(-1).params.public_groups,[work,block('Default')]);
 lan.group_matches={[a]:'Work',[b]:'Default'};
 await apply(page);
 assert.equal(state.applies.length,1);
 const moved='192.168.10.45 '+mac(a);
 lan.devices[0]=moved;
 for(const field of ['device_modes','grants','group_matches']){
  lan[field][moved]=lan[field][a];delete lan[field][a];
 }
 await page.reload();
 await page.click('#pub-receive');
 assert.equal(await page.isDisabled(submit),true);
 const first=page.locator('#pub-receivers tbody tr').first();
 assert.match(await first.innerText(),/192\.168\.10\.45[\s\S]*Group · Work.*home/);
 await page.click(row(0)+' [data-edit-group]');
 assert.equal(await page.locator('#pub-clients input').first().isChecked(),true);
 await page.fill(groupName,'Renamed');
 await page.click(save);
 await page.click(row(0)+' [data-delete-group]');
 await page.keyboard.press('Escape');
 assert.match(await first.innerText(),/Renamed/);
 await page.click(row(0)+' [data-delete-group]');
 await page.click(save);
 assert.match(await first.innerText(),/Default.*Do not accept/);
 await page.click(row(0)+' [data-delete-group]');
 await page.click(save);
 await page.click(submit);
 await review(page);
 assert.deepEqual(state.plans.at(-1).params.public_groups,[]);
 assert.equal(state.applies.length,1);
});

test('invalid names, empty selections and an unavailable list feed cannot broaden access',async t=>{
 const {page,state}=await open(t,{},lan=>{lan.public_groups=[block('Existing')]});
 await add(page,' existing ','selected','peers');
 const error=page.locator(dialog+' .dialog-error');
 await page.click(save);
 assert.match(await error.innerText(),/already exists/);
 for(const name of ['  ','x'.repeat(49)]){
  await page.fill(groupName,name);
  await page.click(save);
  assert.match(await error.innerText(),/48/);
 }
 await page.fill(groupName,'New');
 for(const kind of ['selected','except']){
  await page.selectOption(scope,kind);
  await page.click(save);
  assert.match(await error.innerText(),/64 devices/);
 }
 await page.locator('#pub-clients input').first().check();
 await page.click(save);
 assert.match(await error.innerText(),/64 sources/);
 await page.check('[name=peer][value=home]');
 await page.route('**/api/peer-lists',r=>r.fulfill({status:503,json:{error:'Unavailable'}}));
 await page.uncheck('[data-named="0"] [name=allRoutes]');
 await page.locator('[data-choices]').getByText('Unavailable').waitFor();
 await page.click(save);
 assert.match(await error.innerText(),/one list/);
 await page.keyboard.press('Escape');
 assert.equal(await page.isDisabled(submit),true);
 assert.equal(state.plans.length,0);
});

test('group limit and absent members survive renaming with every listed device blocked',async t=>{
 const absent='02:00:00:00:00:ab';
 const {page,state,lan}=await open(t,{},lan=>{
  for(const key of lan.devices){lan.device_modes[key]='deny';lan.grants[key]=[]}
  lan.public_groups=Array.from({length:16},(_,i)=>block('Group '+i));
  Object.assign(lan.public_groups[0],{scope:'except',members:[absent]});
 });
 assert.equal(await page.isDisabled('#pub-add-group'),true);
 assert.equal(await page.isVisible('#pub-assign'),false);
 await page.click(row(0)+' [data-edit-group]');
 assert.match(await page.innerText('#pub-clients'),/02:00:00:00:00:ab/);
 await page.fill(groupName,'Exclude');
 await page.click(save);
 await page.click(submit);
 await review(page);
 const [first,...rest]=state.plans.at(-1).params.public_groups;
 assert.deepEqual(first,{...lan.public_groups[0],name:'Exclude'});
 assert.deepEqual(rest,lan.public_groups.slice(1));
});

test('Device access opens reception and adds an eligible client without granting LAN or peer subnets',async t=>{
 const group={...block('Phones'),sources:['home']};
 const {page,state,lan}=await open(t,{},lan=>{
  lan.public_groups=[group];
  lan.group_matches=Object.fromEntries(lan.devices.map(row=>[row,group.name]));
  lan.device_bridges=Object.fromEntries(lan.devices.map(row=>[row,'br0']));
 });
 await page.route('**/api/lan-segments',r=>r.fulfill({json:[{id:'br0',name:'Home',networks:['192.168.10.0/24']}]}));
 await page.route('**/api/lan-devices?*',r=>r.fulfill({json:[]}));
 const access='#route-receive a[href="#lan-access"]';
 await page.click(access);
 await page.click('[data-receive-group]');
 await page.waitForSelector('#pub-receive[aria-selected=true]');
 assert.equal(new URL(page.url()).hash,'#publish');
 await page.click(access);
 await page.click('[data-lan-open]');
 await page.click('.lan-picker details summary');
 await page.fill('[name=manual_ip]','192.168.10.20');
 await page.fill('[name=manual_mac]','02-00-00-00-00-AB');
 await page.click('[data-lan-manual]');
 assert.match(await page.innerText('[data-lan-editor]'),/Phones[\s\S]*home/);
 assert.equal(await page.locator('[data-lan-editor] [name=external]').count(),0);
 await page.click('#lan-access-form [type=submit]');
 await review(page);
 const key='192.168.10.20 02:00:00:00:00:ab';
 const {params}=state.plans.at(-1);
 assert.deepEqual(params.public_groups,[group]);
 assert.deepEqual(params.devices,[...lan.devices,key].sort());
 assert.deepEqual(params.public_sources,{[key]:[]});
 assert.deepEqual(params.grants,{...lan.grants,[key]:[]});
 assert.deepEqual(params.device_modes,{...lan.device_modes,[key]:'manual'});
 assert.equal(params.peer_grants,undefined);
 assert.equal(state.applies.length,0);
});

test('reordering cannot exceed the effective list budget or alter a saved filter',async t=>{
 const keys=Array.from({length:1025},(_,i)=>i.toString(16).padStart(32,'0'));
 const {page,state}=await open(t,{},lan=>{
  lan.public_groups=[{...block('Block one'),scope:'selected',members:[mac(lan.devices[0])]},
   {...block('Large'),sources:['home'],lists:{home:keys}}];
 });
 await page.click(row(1)+' [data-move="-1"]');
 assert.match(await page.innerText('#pub-group-error'),/2048/);
 assert.equal(await page.isDisabled(submit),true);
 assert.match(await page.innerText(row(0)),/1025/);
 await page.click(row(0)+' [data-move="1"]');
 assert.equal(await page.innerText('#pub-group-error'),'');
 assert.equal(await page.isDisabled(submit),true);
 assert.equal(state.plans.length,0);
});

test('older dashboards keep the one-time bulk editor and omit groups',async t=>{
 const {page,state}=await fixture(t,{...catalog,version:'1.36.2'});
 await page.click('#pub-receive');
 assert.equal(await page.locator('#pub-groups').count(),0);
 await page.click('#pub-assign');
 await page.selectOption(scope,'all');
 await page.selectOption(source,'off');
 await page.click(save);
 await page.click(submit);
 await review(page);
 const {params}=state.plans.at(-1);
 assert.equal('public_groups' in params,false);
 assert.deepEqual(params.public_sources,Object.fromEntries(params.devices.map(key=>[key,[]])));
});
test('same list on two peers has an optional preferred source and a clean reset',async t=>{
 const key='a'.repeat(32);
 const {page,state}=await open(t,{width:360},lan=>{
  lan.public_groups=[{...block('Studio'),sources:['home','office'],lists:{home:[key],office:[key]}}];
 });
 const selection=page.locator('#pub-reserve select');
 await selection.selectOption('office');
 await page.click('#receiver-reset');
 assert.equal(await selection.inputValue(),'');
 await selection.selectOption('home');
 await page.click(submit);
 await review(page);
 assert.deepEqual(state.plans.at(-1).params.public_primary,{[key]:'home'});
 assert.deepEqual(state.plans.at(-1).params.public_groups[0].sources,['home','office']);
 assert.equal(state.applies.length,0);
});
