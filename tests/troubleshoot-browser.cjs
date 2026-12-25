const {test,before,after}=require('node:test');
const assert=require('node:assert/strict');
const path=require('node:path');
const {chromium}=require('playwright');
const web=path.resolve(__dirname,'../web'),origin='http://checks.test';
let browser;
before(async()=>{browser=await chromium.launch({channel:process.env.TSK_CHROMIUM_CHANNEL})});
after(async()=>{await browser?.close()});

async function fixture(t,lang){
 const width=lang==='ru'?360:1280;
 const page=await browser.newPage({viewport:{width,height:840},colorScheme:width<450?'dark':'light'});
 const errors=[],ctx={page,epoch:'r1',calls:[]};
 page.setDefaultTimeout(5000);
 page.on('pageerror',err=>errors.push(err.message));
 t.after(async()=>{await page.context().close();assert.deepEqual(errors,[])});
 await page.route('**/*',async r=>{
  const req=r.request(),url=new URL(req.url()),send=(json,status=200)=>r.fulfill({json,status});
  if(url.origin!==origin){errors.push('external request');return r.abort()}
  if(url.pathname==='/')return r.fulfill({path:path.join(web,'index.html')});
  if(url.pathname.startsWith('/static/'))return r.fulfill({path:path.join(web,url.pathname.slice(8))});
  if(req.method()==='POST'){
   assert.equal(req.headers()['x-csrf-token'],'fixture');
   ctx.calls.push([url.pathname,req.postDataJSON()]);
  }
  switch(url.pathname){
   case '/api/session':return send({configured:true,authenticated:true,user:'fixture',csrf:'fixture',version:'1.42.0'});
   case '/api/dashboard':return send({config:{tun:'opkgtun0'},devices:{},jobs:[],system:{},panel_version:'1.42.0',
    tailscale:{monitor_epoch:ctx.epoch,backend_state:'Running',online:true,version:'1.106.6',health:[],prefs:{},self:{ID:'self',HostName:'Router'},peers:[]},
    policy_hook:{state:'risk',can_fix:true,revision:'a'.repeat(64),wait_seconds:30}});
   case '/api/router-clients':
    return send(['.1','.2','.2'].map((suffix,i)=>({name:'<img onerror=alert()>',ip:'192.0.2'+suffix,mac:'02:00:00:00:00:0'+i,online:true,bridge:'br0'})));
   case '/api/coexistence':
    return send({epoch:'r1',sample:{at:1700000000,data:{components:{xray:['running'],zerotier:['interface']},findings:{'priority-69':2,proxy:1,'overlay-overlap':1},unread:['filter-6']}}});
   case '/api/traffic-path':
    if(ctx.wait)await ctx.wait;
    if(ctx.dns)return send({error:'dns'},400);
    return send({...req.postDataJSON(),epoch:'r1',checked_at:1700000000,resolved:1,paths:[{ip:'2001:db8::11',kind:'tailscale',lookup:'forward',dev:'opkgtun0',access:'denied',table:'52',prefix:'2001:db8::/64',peer:'<img src=x>',policy:'Lab',policy_dev:'eth0',policy_table:'111',notes:['port','multiple']}]});
   default:
    if(req.method()!=='GET')errors.push(url.pathname);
    return send({},404);
  }
 });
 await page.goto(origin+'/?lang='+lang+'#diagnostics');
 await page.waitForFunction(()=>document.querySelector('#traffic-source')?.options.length>1);
 return ctx;
}
for(const lang of ['ru','en']){
 test('traffic check uses selected client, port and protocol, '+lang,async t=>{
  const ctx=await fixture(t,lang),page=ctx.page;
  assert.equal(await page.locator('#traffic-source option').count(),2);
  await page.selectOption('#traffic-source','192.0.2.1');
  await page.fill('#traffic-destination','example.org');
  await page.selectOption('#traffic-form [name=protocol]','udp');
  await page.fill('#traffic-form [name=port]','53');
  await page.click('#traffic-run');
  await page.locator('.tr-result').waitFor();
  assert.deepEqual(ctx.calls,[['/api/traffic-path',{source:'192.0.2.1',destination:'example.org',protocol:'udp',port:53}]]);
  const text=await page.locator('#traffic-output').innerText();
  assert.match(text,/eth0/);assert.match(text,/opkgtun0/);
  assert.match(text,lang==='ru'?/Ограничено/:/Restricted/);
  assert.equal(await page.locator('#traffic-output img').count(),0);
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1),false);
  await page.fill('#traffic-destination','other.example.org');
  assert.equal(await page.locator('#traffic-output').innerText(),'');
  ctx.dns=true;
  await page.click('#traffic-run');
  await page.getByText(lang==='ru'?/DNS роутера не вернул/:/Router DNS returned/).waitFor();
 });
 test('compatibility explains incomplete results without applying repairs, '+lang,async t=>{
  const ctx=await fixture(t,lang),page=ctx.page;
  await page.click('#coexist-check');
  await page.locator('#coexist-output .tr-result').waitFor();
  const text=await page.locator('#coexist-output').innerText();
  assert.match(text,/69/);assert.match(text,/TPROXY/);assert.match(text,/filter IPv6/);
  assert.match(text,lang==='ru'?/процесс запущен/:/running process/);
  await page.click('[data-tr-fix]');
  assert.equal(await page.evaluate(()=>document.activeElement.id),'policy-hook-action');
  assert.deepEqual(ctx.calls,[['/api/coexistence',{}]]);
 });
}
test('discard late results on editing or network change',async t=>{
 const ctx=await fixture(t,'en'),page=ctx.page;
 let release;
 ctx.wait=new Promise(resolve=>{release=resolve});
 await page.fill('#traffic-destination','example.org');
 await page.click('#traffic-run');
 await page.locator('#traffic-run:disabled').waitFor();
 await page.fill('#traffic-destination','second.example.org');
 release();
 await page.waitForFunction(()=>!document.querySelector('#traffic-run').disabled);
 assert.equal(await page.locator('#traffic-output').innerText(),'');
 ctx.epoch='r2';
 await page.evaluate(()=>refresh(false));
 await page.getByText(/Settings changed. Run/).waitFor();
 assert.equal(await page.locator('#traffic-output article').count(),0);
});
