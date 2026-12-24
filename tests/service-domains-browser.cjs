const {before,after,test}=require('node:test');
const assert=require('node:assert/strict');
const {chromium}=require('playwright');
const path=require('node:path');
const web=path.resolve(__dirname,'../web'),origin='http://router.test';
let browser;
before(async()=>{browser=await chromium.launch({channel:process.env.TSK_CHROMIUM_CHANNEL});});
after(async()=>{await browser?.close();});

async function fixture(t,lang,width){
 const page=await browser.newPage({viewport:{width,height:900}});
 page.setDefaultTimeout(5000);
 const errors=[],plans=[],applied=[];
 const state={revision:'v1',port:18081,free_port:18090,engine:'builtin',rules:[],ip:'100.64.1.1',ready:true,nginx:false,active:false};
 page.on('pageerror',e=>errors.push(e.message));
 t.after(async()=>{await page.context().close();assert.deepEqual(errors,[]);});
 await page.route('**/*',async route=>{
  const request=route.request(),url=new URL(request.url()),p=url.pathname;
  if(url.origin!==origin)return route.abort();
  if(p==='/')return route.fulfill({path:path.join(web,'index.html')});
  if(p.startsWith('/static/'))return route.fulfill({path:path.join(web,p.slice(8))});
  const json=obj=>route.fulfill({json:obj});
  if(p==='/api/session')return json({configured:true,authenticated:true,csrf:'test',version:'1.32.0'});
  if(p==='/api/update-notices')return json({client:{status:'ok'},panel:{status:'ok'}});
  if(p==='/api/dashboard')return json({panel_version:'1.32.0',config:{port:8092,tun:'opkgtun0'},system:{architecture:'aarch64',uptime:3662},jobs:[],
   tailscale:{online:true,backend_state:'Running',version:'1.106.6',health:[],self:{HostName:'Router',TailscaleIPs:['100.64.1.1']},prefs:{ControlURL:'https://controlplane.tailscale.com'},peers:[]}});
  if(p==='/api/serve')return json({rules:[],warnings:[],supported:true,services:[],revision:'router'});
  if(p==='/api/service-domains'){
   assert.equal(request.method(),'GET');
   return json(state);
  }
  if(p==='/api/actions/plan'){
   assert.equal(request.headers()['x-csrf-token'],'test');
   plans.push(request.postDataJSON());
   return json({id:'review',changes:[{name:'HTTP',before:'',after:'18081'}],commands:[],message:'Review'});
  }
  if(p==='/api/actions/apply'){
   applied.push(request.postDataJSON());
   Object.assign(state,plans.at(-1).params,{revision:'v2',active:true});
   return json({id:'result'});
  }
  if(p==='/api/jobs/result')return json({label:'HTTP',state:'done',log:[],result:{}});
  return json({});
 });
 await page.goto(origin+'/?lang='+lang+'#serve');
 await page.click('[data-serve-tab=domains]');
 await page.waitForSelector('[data-domain=new]');
 return {page,state,plans,applied};
}

for(const [lang,width] of [['ru',320],['en',1280]]){
 test('domain editor validates, reviews, switches and removes at '+width+' '+lang,async t=>{
  const {page,state,plans,applied}=await fixture(t,lang,width);
  const action=op=>page.click('[data-domain='+op+']');
  const review=async()=>{await page.click('#serve-form [type=submit]');await page.waitForSelector('#confirm[open]');};
  const invalid=()=>page.locator('#serve-form').evaluate(f=>!f.checkValidity());
  await action('new');
  assert.equal(await page.isDisabled('option[value=nginx]'),true);
  assert.match(await page.innerText('#serve-content'),/100\.64\.1\.1/);
  if(lang==='en')assert.doesNotMatch(await page.innerText('#serve-content'),/[а-яё]/i);
  await page.fill('[name=domain]','*.test');
  assert.equal(await invalid(),true);
  await page.fill('[name=domain]','App.Example.Test.');
  for(const p of ['80','8092','42589','18081']){
   await page.fill('[name=target_port]',p);
   assert.equal(await invalid(),true);
  }
  await page.fill('[name=target_port]','8123');
  await page.check('[name=enabled]');
  assert.equal(await invalid(),false);
  assert.equal(await page.textContent('#serve-form output'),'http://app.example.test → 127.0.0.1:18081 → 127.0.0.1:8123');
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),true);
  if(process.env.TSK_REPORT)await page.screenshot({path:path.join(process.env.TSK_REPORT,'service-domains-'+lang+'.png'),fullPage:true,animations:'disabled'});
  await review();
  const first={domain:'app.example.test',target_port:8123,enabled:true};
  assert.deepEqual(plans,[{action:'service-domains',params:{revision:'v1',port:18081,engine:'builtin',rules:[first]}}]);
  assert.equal(applied.length,0);
  await page.click('#confirm-apply');
  await page.waitForSelector('[data-domain=edit]');
  await page.click('#job-close');
  assert.equal(applied.length,1);
  await action('new');
  await page.fill('[name=domain]',first.domain);
  assert.equal(await invalid(),true);
  await action('cancel');
  await action('edit');
  await page.fill('[name=target_port]','8124');
  await review();
  assert.equal(plans.at(-1).params.rules[0].target_port,8124);
  assert.equal(plans.at(-1).params.revision,state.revision);
  await page.keyboard.press('Escape');
  await action('cancel');
  await action('toggle');
  await page.waitForSelector('#confirm[open]');
  assert.equal(plans.at(-1).params.rules[0].enabled,false);
  assert.equal(await page.isChecked('[data-domain=toggle]'),true);
  await page.keyboard.press('Escape');
  await action('remove');
  await page.waitForSelector('#confirm[open]');
  assert.deepEqual(plans.at(-1).params.rules,[]);
  await page.keyboard.press('Escape');
  await action('settings');
  await action('suggest');
  await review();
  assert.equal(plans.at(-1).params.port,18090);
  assert.deepEqual(plans.at(-1).params.rules,[first]);
  assert.equal(applied.length,1);
 });
}
