const {test}=require('node:test');
const assert=require('node:assert/strict');
const {fixture,capture}=require('./serve-browser.cjs');

const realm='a'.repeat(64),id='b'.repeat(32);
const rule={service:'svc:docs',protocol:'tcp',port:9080,path:'',target:'tcp://127.0.0.1:9000',proxy_protocol:2};
const archive={format:'TailscaleKeen/services/1',realm,kind:'serve',created:1797259500,omitted:1,serve:[rule]};
const upload=(page,file)=>page.setInputFiles('#copy-file',{name:'copy.json',mimeType:'application/json',buffer:Buffer.from(JSON.stringify(file))});

async function backups(t,lang='en'){
 const client=await fixture(t,lang,{proxy_protocol_supported:true});
 const {page}=client,requests=[];
 const state={realm,limit:768*1024,copies:[{id,kind:'serve',created:archive.created,count:1,omitted:1}]};
 await page.route('**/api/service-backups',route=>{
  assert.equal(route.request().method(),'GET');
  return route.fulfill({json:state});
 });
 await page.route('**/api/service-archive',route=>{
  const request=route.request(),params=request.postDataJSON();
  assert.equal(request.method(),'POST');
  assert.equal(request.headers()['x-csrf-token'],'test');
  assert.equal(params.realm,realm);
  requests.push(params);
  switch(params.operation){
   case 'create':return route.fulfill({json:{id,omitted:1}});
   case 'read':
    assert.equal(params.id,id);
    return route.fulfill({json:{file:archive}});
   case 'export':return route.fulfill({json:{file:archive}});
   case 'validate':
    if(params.file.realm!==realm)return route.fulfill({status:409,json:{error:'Wrong profile'}});
    return route.fulfill({json:{file:params.file}});
   default:return route.fulfill({status:400,json:{error:'Unexpected operation'}});
  }
 });
 await page.click('[data-serve-tab=backups]');
 await page.waitForSelector('#copy-kind');
 return {...client,requests};
}

test('local copy review keeps the VIP and PROXY version and opens a single Serve plan',async t=>{
 const {page,requests,plans,applied}=await backups(t,'ru');
 assert.deepEqual(requests,[]);
 await page.click('[data-copy=review]');
 await page.waitForSelector('[data-restore]');
 assert.deepEqual(requests,[{realm,operation:'read',id}]);
 assert.deepEqual(plans,[]);
 for(const width of [320,390,800,1440]){
  await page.setViewportSize({width,height:910});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true,'overflow '+width);
  assert.equal(await page.locator('[data-copy=review]').evaluate(b=>b.scrollWidth<=b.clientWidth+1&&b.clientHeight<48),true,'wrapped action '+width);
  if(width===390)await capture(page,'service-backups-mobile');
 }
 await capture(page,'service-backups');
 await page.click('[data-restore]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'serve',params:{...rule,operation:'add',revision:'v1'}}]);
 await page.keyboard.press('Escape');
 assert.deepEqual(applied,[]);
});

test('creating and exporting a selected section never applies a service plan',async t=>{
 const {page,requests,plans,applied}=await backups(t);
 assert.deepEqual(await page.locator('#copy-kind option').evaluateAll(rows=>rows.map(row=>row.value).sort()),['domains','lan','serve']);
 await page.selectOption('#copy-kind','domains');
 const reload=page.waitForResponse('**/api/service-backups');
 await page.click('[data-copy=create]');
 await reload;
 assert.deepEqual(requests,[{realm,operation:'create',kind:'domains'}]);
 await page.selectOption('#copy-kind','serve');
 const downloaded=page.waitForEvent('download');
 await page.click('[data-copy=export]');
 const download=await downloaded;
 const chunks=[];
 for await(const chunk of await download.createReadStream())chunks.push(chunk);
 assert.match(download.suggestedFilename(),/\.json$/);
 assert.deepEqual(JSON.parse(Buffer.concat(chunks).toString('utf8')),archive);
 assert.deepEqual(requests[1],{realm,operation:'export',kind:'serve'});
 assert.deepEqual(plans,[]);
 assert.deepEqual(applied,[]);
});

test('import validates the file before a review, rejects wrong profiles, and never auto-applies',async t=>{
 const {page,requests,plans,applied}=await backups(t);
 const other={...archive,realm:'f'.repeat(64),kind:'lan',lan:[]};
 delete other.serve;
 await upload(page,other);
 await page.waitForSelector('text=Wrong profile');
 assert.equal(await page.locator('[data-restore]').count(),0);
 await upload(page,archive);
 await page.waitForSelector('[data-restore]');
 assert.deepEqual(requests,[{realm,operation:'validate',file:other},{realm,operation:'validate',file:archive}]);
 assert.deepEqual(plans,[]);
 assert.deepEqual(applied,[]);
});

test('restoring TCP without a PROXY header explicitly clears a live header, leaving Funnel locked',async t=>{
 const {page,state,plans,applied}=await backups(t);
 state.rules.push({...rule,editable:true});
 const plain={...rule};
 delete plain.proxy_protocol;
 const funnel={service:'',protocol:'https',port:8443,path:'/files/',target:'http://127.0.0.1:8001'};
 await upload(page,{...archive,serve:[plain,funnel]});
 await page.waitForSelector('[data-restore]');
 assert.equal(await page.locator('[data-restore]').count(),1);
 assert.match(await page.textContent('#serve-edit'),/PROXY v2/);
 await page.click('[data-restore]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'serve',params:{...plain,proxy_protocol:0,operation:'update',revision:'v1'}}]);
 assert.deepEqual(applied,[]);
});

test('LAN import selects only checked entries for review and treats names as text',async t=>{
 const {page,plans,applied}=await backups(t);
 const lan={id:'c'.repeat(32),name:'Office <img src=x>',protocol:'tcp',ip:'192.168.1.10',mac:'00:11:22:33:44:55',port:9000,target_port:8080,peers:['p1'],domain:'',enabled:true};
 const file={format:archive.format,realm,kind:'lan',created:archive.created,omitted:0,lan:[lan,{...lan,id:'d'.repeat(32),name:'Other',port:9001}]};
 await upload(page,file);
 await page.waitForSelector('[data-review]');
 assert.equal(await page.isDisabled('[data-review]'),true);
 assert.equal(await page.locator('#serve-edit img').count(),0);
 await page.check('#serve-edit input[value="0"]');
 await page.click('[data-review]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'service-lan-import',params:{rules:[lan],realm,revision:'lan1'}}]);
 assert.deepEqual(applied,[]);
});

test('domain import keeps the current engine, listening port and unrelated rules, disabling additions',async t=>{
 const {page,plans,applied}=await backups(t);
 const original={domain:'office.test',target_port:8081,enabled:true},added={domain:'files.test',target_port:8082,enabled:true};
 const current={revision:'d1',engine:'builtin',port:18081,rules:[original]};
 await page.route('**/api/service-domains',route=>route.fulfill({json:current}));
 const file={format:archive.format,realm,kind:'domains',created:archive.created,omitted:0,domains:{realm,engine:'nginx',port:19081,rules:[added]}};
 await upload(page,file);
 await page.waitForSelector('[data-review]');
 await page.check('#serve-edit input[value="0"]');
 await page.click('[data-review]');
 await page.waitForSelector('#confirm[open]');
 assert.deepEqual(plans,[{action:'service-domains',params:{...current,rules:[original,{...added,enabled:false}]}}]);
 assert.deepEqual(applied,[]);
});
