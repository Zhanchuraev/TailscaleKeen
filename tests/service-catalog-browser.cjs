const {before,after,test}=require('node:test');
const assert=require('node:assert/strict');
const {chromium}=require('playwright');
const path=require('node:path');
const web=path.resolve(__dirname,'../web'),origin='http://router.test';
let browser;
before(async()=>{browser=await chromium.launch({channel:process.env.TSK_CHROMIUM_CHANNEL});});
after(async()=>{await browser?.close();});

async function fixture(t,lang='en',overrides={}){
 const page=await browser.newPage({viewport:{width:1440,height:910}});
 page.setDefaultTimeout(5000);
 const errors=[],plans=[],reads=[],applied=[];
 const state={revision:'r1',realm:'first',online:true,ready:true,listening:false,readers:[],
  peers:[{id:'peer1',name:'Cabinet',ip:'100.64.1.5',online:true},{id:'peer2',name:'Laptop',ip:'100.64.1.6',online:false}],...overrides};
 page.on('pageerror',e=>errors.push(e.message));
 t.after(async()=>{await page.context().close();assert.deepEqual(errors,[]);});
 await page.route('**/*',async route=>{
  const r=route.request(),url=new URL(r.url()),p=url.pathname;
  if(url.origin!==origin)return route.abort();
  if(p==='/')return route.fulfill({path:path.join(web,'index.html')});
  if(p.startsWith('/static/'))return route.fulfill({path:path.join(web,p.slice(8))});
  const json=obj=>route.fulfill({json:obj});
  if(p==='/api/session')return json({configured:true,authenticated:true,csrf:'test',version:'1.32.0'});
  if(p==='/api/update-notices')return json({client:{status:'ok'},panel:{status:'ok'}});
  if(p==='/api/dashboard')return json({panel_version:'1.32.0',config:{port:8092,tun:'opkgtun0'},system:{architecture:'aarch64',uptime:3662},jobs:[],
   tailscale:{online:true,backend_state:'Running',version:'1.106.6',health:[],self:{HostName:'Router',TailscaleIPs:['100.64.1.1']},prefs:{ControlURL:'https://controlplane.tailscale.com'},peers:[]}});
  if(p==='/api/serve')return json({supported:true,rules:[],services:[],warnings:[]});
  if(p==='/api/service-catalog')return json(state);
  if(r.method()==='POST')assert.equal(r.headers()['x-csrf-token'],'test');
  if(p==='/api/service-catalog-read'){
   reads.push(r.postDataJSON());
   if(state.fail)return route.fulfill({status:409,json:{error:'Denied'}});
   return json({services:[{name:'Cabinet <img src=x>',kind:'lan',protocol:'https',port:9443,address:'https://cabinet.example.test:9443'}]});
  }
  if(p==='/api/actions/plan'){
   plans.push(r.postDataJSON());
   return json({id:'review',changes:[{name:'Чтение каталога',before:'',after:'Cabinet'}],commands:[],message:'Review'});
  }
  if(p==='/api/actions/apply'){
   applied.push(r.postDataJSON());
   state.readers=plans.at(-1).params.readers;
   state.listening=!!state.readers.length;
   state.revision='r2';
   return json({id:'result'});
  }
  if(p==='/api/jobs/result')return json({label:'Catalog',state:'done',log:[],result:{}});
  return json({});
 });
 await page.goto(origin+'/?lang='+lang+'#serve');
 await page.click('[data-serve-tab=catalog]');
 await page.waitForSelector('[data-catalog=source]');
 return {page,state,plans,applied,reads};
}
test('explicit catalog read, copy, offline peer and refusal',async t=>{
 const {page,state,reads,plans}=await fixture(t);
 assert.equal(await page.isDisabled('[data-catalog=read]'),true);
 assert.equal(await page.isDisabled('option[value=peer2]'),true);
 await page.selectOption('[data-catalog=source]','peer1');
 assert.deepEqual(reads,[]);
 await page.click('[data-catalog=read]');
 await page.waitForSelector('[data-catalog=copy]');
 assert.deepEqual(reads,[{realm:'first',source:'peer1'}]);
 assert.equal(await page.locator('[data-catalog=result] img').count(),0);
 assert.equal(await page.textContent('[data-catalog=result] .serve-endpoint span'),'https://cabinet.example.test:9443');
 await page.evaluate(()=>{document.execCommand=()=>{window.copied=window.getSelection().toString();return true;};});
 await page.click('[data-catalog=copy]');
 assert.equal(await page.evaluate(()=>window.copied),'https://cabinet.example.test:9443');
 for(const width of [320,390,800,1440]){
  await page.setViewportSize({width,height:910});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true,'overflow '+width);
 }
 state.fail=true;
 await page.click('[data-catalog=read]');
 await page.waitForSelector('[data-catalog=result] [role=alert]');
 assert.equal(await page.locator('[data-catalog=copy]').count(),0);
 assert.deepEqual(plans,[]);
});
test('catalog sharing requires a reviewed plan and supports removing the last reader',async t=>{
 const {page,reads,plans,applied}=await fixture(t,'ru');
 await page.click('[data-catalog=edit]');
 assert.equal(await page.isDisabled('#serve-form [type=submit]'),true);
 await page.check('[name=reader][value=peer1]');
 await page.click('#serve-form [type=submit]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'service-catalog',params:{revision:'r1',readers:['peer1']}}]);
 assert.deepEqual(applied,[]);
 await page.click('#confirm-apply');
 await page.waitForSelector('#serve-form',{state:'detached'});
 assert.deepEqual(applied,[{plan_id:'review'}]);
 await page.click('#job-close');
 await page.click('[data-catalog=edit]');
 await page.uncheck('[name=reader][value=peer1]');
 await page.click('#serve-form [type=submit]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans[1],{action:'service-catalog',params:{revision:'r2',readers:[]}});
 assert.deepEqual(reads,[]);
});
test('an absent reader can be revoked while publication is blocked',async t=>{
 const {page,plans}=await fixture(t,'en',{ready:false,readers:['missing']});
 await page.click('[data-catalog=edit]');
 assert.equal(await page.isDisabled('[name=reader][value=peer1]'),true);
 await page.uncheck('[name=reader][value=missing]');
 await page.click('#serve-form [type=submit]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans[0].params.readers,[]);
});
