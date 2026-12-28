const {test}=require('node:test');
const assert=require('node:assert/strict');
const {fixture}=require('./troubleshoot-browser.cjs');
for(const [lang,width] of [['ru',320],['en',390],['ru',1440]])test('connection timing and history '+width,async t=>{
 const {page}=await fixture(t,lang);
 const calls=[];
 await page.setViewportSize({width,height:820});
 await page.route('**/api/network-insights',async r=>{
  const q=r.request().postDataJSON();calls.push(q);
  assert.equal(q.epoch,'r1');
  return r.fulfill({json:{epoch:q.site==='old.example.org'?'another':q.epoch,period:q.period,
   test:{stage:'done',ip:'203.0.113.1',status:302,dns_ms:44,tcp_ms:503,tls_ms:123,reply_ms:10,route:'<img src=x>',source_dev:'eth0'},
   resources:{start:1700000000,step:60,trend:{state:"rising",count:14,minutes:12,rate:0.93},hints:['cpu','delay'],peak:750,mean:700,latest:740,samples:4,attempts:5,answers:5,points:[700,750,null,740]},
   continuity:{providers:[{name:'WAN <img>',connected:1,samples:2,drops:1,rate:{rx:1e6,tx:50000,at:1700000000,hours:[{at:1699999200,rx:1e6,tx:50000,seconds:60,peak:1050000,drops:1,cpu:1,ram:0,hot:0}]}}],changes:[{at:1700000001,name:'Test',from:'direct',to:'derp'}]},
   outages:{samples:2,offline:1,drops:1,gaps:0,invalid:0},
   archive:{enabled:true,events:true,restored:2,skipped:0},older_disconnects:[{at:1699000000,interrupted:true,signs:['login']}],
   disconnects:[{at:1700000000,recovered:1700000120,signs:['uplink','cpu','temperature','dns'],wan_lost:1,wan_known:2,wan_up:1,cpu:9170,temperature:871,before:{samples:4,probes:7,missed:4,loaded:2}},{at:1699999900,interrupted:true,signs:['dns']},{at:1699999000,interrupted:true,signs:['unknown']}],
   daily:[{day:1699920000,samples:17,temp:420,peak:520,cpu:250,busy:3100,ram:5400,memory:5710}],
   rules:{at:1700000010,check:{findings:{dns:1},effects:{hydraroute:['mark']},partial:true},events:[{at:1700000001,table:'mangle-4',from:15,to:16,components:{hydraroute:1}},{at:1700000005,table:'filter-6',from:8,to:8}]}
  }});
 });
 assert.equal(calls.length,0);
 await page.fill('#insight-site','example.org');
 await page.click('#insight-run');
 await page.locator('#insight-result h3').waitFor();
 assert.match(await page.innerText('#insight-result'),/HTTP 302/);
 assert.equal(await page.locator('#insight-result img').count(),0);
 assert.equal(await page.locator('#insight-result [data-site-advice] li').count(),2);
 await page.click('#insight-refresh');
 await page.waitForSelector('#insight-log table:visible');
 assert.equal(await page.locator('.thermal-bars rect').count(),3);
 assert.match(await page.innerText('[data-heat-trend]'),/12 .*85 °C|85 °C .*12 /);
 assert.match(await page.innerText('#insight-log'),/mangle IPv4/);
 assert.match(await page.innerText('#insight-log'),/hydraroute \+1/);
 await page.click('#insight-log details:has(table) > summary');
 assert.match(await page.innerText('#insight-log'),/42 °C \/ 52 °C/);
 assert.match(await page.innerText('[data-continuity]'),/Direct → DERP/);
 assert.match(await page.innerText('[data-disconnects]'),/WAN/);
 assert.match(await page.innerText('[data-outage-summary]'),/120 .*1\/3.*1$/);
 assert.match(await page.innerText('[data-disconnects]'),/91[.,]7 %/);
 assert.match(await page.innerText('[data-disconnects]'),/87[.,]1 °C/);
 assert.match(await page.innerText('[data-disconnects]'),/4 \/ 7/);
 assert.match(await page.innerText('[data-disconnects]'),/Direct \/ DERP/);
 assert.match(await page.innerText('[data-repeated]'),/2 \/ 3.*DNS/);
 await page.locator('[data-disconnects] > details > summary').nth(2).click();
 assert.match(await page.innerText('[data-disconnects]'),lang==='ru'?/Причина неизвестна/:/Cause unknown/);
 await page.locator('[data-earlier] > summary').click();
 assert.match(await page.innerText('[data-earlier]'),lang==='ru'?/Нужны вход/:/Sign-in/);
 assert.equal(await page.locator('[data-continuity] img').count(),0);
 await page.click('.wan-history summary');
 assert.match(await page.innerText('.wan-history'),/CPU ≥90% × 1/);
 assert.equal(await page.locator('.wan-history meter').count(),1);
 await page.selectOption('#insight-period','week');
 await page.waitForSelector('#insight-refresh:enabled');
 assert.deepEqual(calls.map(x=>x.period),['hour','hour','week']);
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1),false);
 await page.fill('#insight-site','old.example.org');await page.click('#insight-run');
 await page.waitForSelector('#insight-run:enabled');
 assert.equal(await page.locator('#insight-result h3').count(),0);
});
for(const events of [null,[]])test('first thermal samples before any rule change · '+JSON.stringify(events),async t=>{
 const {page}=await fixture(t,'ru');
 await page.route('**/api/network-insights',r=>r.fulfill({json:{epoch:'r1',period:'hour',
  resources:{start:1700000000,step:60,hints:[],peak:775,mean:774,latest:773,samples:2,attempts:0,answers:0,points:[null,775,773]},
  rules:{at:1700000010,tables:8,events}
 }}));
 await page.click('#insight-refresh');
 await page.locator('#insight-log .thermal-bars').waitFor();
 assert.equal(await page.locator('#insight-log rect').count(),2);
 assert.match(await page.innerText('#insight-log'),/77,5 °C/);
 assert.equal(await page.locator('#insight-log table').count(),0);
});
test('jump to history and back keeps a route draft and current page',async t=>{
 const {page,calls}=await fixture(t,'ru');
 await page.setViewportSize({width:320,height:714});
 await page.fill('#traffic-destination','example.org');
 await page.selectOption('.page-index',{label:'Нагрузка и сетевые правила'});
 assert.equal(await page.evaluate(()=>document.activeElement.id),'insight-history-heading');
 assert.equal(await page.evaluate(()=>location.hash),'#diagnostics');
 await page.selectOption('.page-index',{label:'Проверка маршрута'});
 assert.equal(await page.inputValue('#traffic-destination'),'example.org');
 assert.deepEqual(calls,[]);
});
