const {test,before,after}=require('node:test');
const assert=require('node:assert/strict');
const path=require('node:path');
const {chromium}=require('playwright');
const web=path.resolve(__dirname,'../web'),origin='http://automation.test';
let browser;
before(async()=>{browser=await chromium.launch({channel:process.env.TSK_CHROMIUM_CHANNEL})});
after(async()=>{await browser?.close()});

for(const [width,lang] of [[390,'ru'],[1440,'en']])test('automation '+lang,async t=>{
 const p=await browser.newPage({viewport:{width,height:900},colorScheme:lang==='ru'?'dark':'light'});
 p.setDefaultTimeout(4500);
 const errors=[],posts=[];
 t.after(async()=>{await p.context().close();assert.deepEqual(errors,[])});
 p.on('pageerror',err=>errors.push(err.message));
 const peers=[{ID:'p1',HostName:'Device <img>',Online:true,TailscaleIPs:['100.64.1.1']}];
 const v={revision:'first',configured:true,config:{offset:180,backup:'',rules:[]},lists:['a','b','c'].map(id=>({id,name:'List <img> '+id,enabled:false})),
  epoch:'one',catalog_ok:true,ready:true,peers:{p1:true},limit:8,receipt:'old',unread:1,events:[{at:17000,kind:'backup'}]};
 let failure=false;
 await p.route('**/*',async r=>{
  const q=r.request(),url=new URL(q.url()),send=(json,status=200)=>r.fulfill({json,status});
  if(url.origin!==origin)return r.abort();
  if(url.pathname==='/')return r.fulfill({path:path.join(web,'index.html')});
  if(url.pathname.startsWith('/static/'))return r.fulfill({path:path.join(web,url.pathname.slice(8))});
  switch(url.pathname){
   case '/api/session':return send({version:'2.0.0',authenticated:true,configured:true,user:'fixture',csrf:'test'});
   case '/api/dashboard':return send({panel_version:'2.0.0',automation_unread:v.unread,config:{port:8092,tun:'opkgtun0'},system:{},devices:{},jobs:[],
    tailscale:{monitor_epoch:'one',online:true,backend_state:'Running',prefs:{},self:{ID:'self',HostName:'Test',TailscaleIPs:['100.64.1.6']},peers}});
   case '/api/update-notices':return send({client:{status:'ok'},panel:{status:'ok'}});
   case '/api/automation':{
    if(q.method()==='POST'){
     assert.equal(q.headers()['x-csrf-token'],'test');
     const b=q.postDataJSON();posts.push(b);
     if(failure)return send({error:'busy'},409);
     if(b.action==='save'){v.config=b.config;v.revision='next'}
     if(b.action==='read')v.unread=0;
    }
    return send(v);
   }
   default:return send({},404);
  }
 });
 p.on('dialog',d=>d.accept());
 await p.goto(origin+'/?lang='+lang+'#automation');
 await p.click('[data-act=read]');
 await p.locator('[data-act=read]:disabled').waitFor();
 assert.deepEqual(posts,[{action:'read',receipt:'old',revision:'first'}]);
 await p.click('[data-add=schedule]');
 await p.selectOption('[data-rule="0"] [data-field=list]','a');
 await p.click('[data-add=switch]');
 await p.selectOption('[data-field=peer]','p1');
 await p.selectOption('[data-rule="1"] [data-field=list]','b');
 await p.selectOption('[data-field=alt]','a');
 await p.click('[data-act=save]');
 assert.equal(posts.length,1);
 await p.selectOption('[data-field=alt]','c');
 await p.click('[data-field=daily]');
 assert.equal(await p.locator('#automation-root img').count(),0);
 assert.equal(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),true);
 failure=true;
 await p.click('[data-act=save]');
 await p.locator('#auto-status:not(:empty)').waitFor();
 assert.equal(posts.length,2);
 assert.equal(await p.inputValue('[data-field=backup]'),'03:00');
 failure=false;
 await p.click('[data-act=save]');
 await p.locator('[data-act=save]:disabled').waitFor();
 assert.equal(posts[2].confirm,true);
 assert.equal(posts[2].revision,'first');
 assert.deepEqual(posts[2].config,{offset:180,backup:'03:00',rules:[
  {kind:'schedule',list:'a',alt:'',peer:'',days:127,start:'09:00',end:'18:00'},
  {kind:'switch',list:'b',alt:'c',peer:'p1',days:0,start:'',end:''}]});
 await p.click('[data-remove="1"]');
 await p.click('[data-act=cancel]');
 assert.equal(await p.locator('[data-rule]').count(),2);
});
