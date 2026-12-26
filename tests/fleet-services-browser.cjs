const {test}=require('node:test');
const assert=require('node:assert/strict');
const {fixture}=require('./serve-browser.cjs');

async function start(t,lang,custom={}){
 const {page,state}=await fixture(t,lang,{custom_controller:true,proxy_protocol_supported:true,...custom});
 await page.waitForSelector('[data-serve=new]');
 await page.evaluate(snapshot=>{
  const root=document.createElement('main');
  root.id='fleet-content';
  document.querySelector('#serve-content').replaceChildren(root);
  window.requests=[];
  window.live=true;
  const call=async p=>{
   requests.push(p);
   if(p.action==='list')return snapshot;
   if(p.action==='plan'){
    if(window.waitPlan)await new Promise(resolve=>window.resume=resolve);
    if(p.rule.target==='8092')return {problem:'Это правило доступно только для просмотра.'};
    return {ticket:'a'.repeat(32),name:'svc:docs <img src=x>',before:'',after:'http://127.0.0.1:8000'};
   }
   if(window.rejectApply)throw Error('Timeout');
   return {ok:true};
  };
  window.leave=fleetServices.mount(root,{node:{id:'r1',ip:'100.64.1.1',name:'Office <svg>'},call,alive:()=>live});
 },state);
 await page.waitForSelector('#fleet-content [data-add]');
 return {page,pane:page.locator('#fleet-content'),requests:()=>page.evaluate(()=>requests)};
}

test('remote Serve reviews a single local target, confirms once and re-reads the router',async t=>{
 const {page,pane,requests}=await start(t,'ru');
 await page.setViewportSize({width:390,height:844});
 assert.equal(await pane.locator('[data-remove]').count(),1);
 assert.equal(await pane.locator('tr').filter({hasText:'Funnel'}).locator('button').count(),0);
 assert.equal(await pane.evaluate(r=>r.scrollWidth<=r.clientWidth+1),true);
 await pane.locator('[data-add]').click();
 await pane.locator('[name=target]').fill('8092');
 await pane.locator('[type=submit]').click();
 await pane.getByText('Это правило доступно только для просмотра.').waitFor();
 assert.equal(await pane.locator('[data-apply]').count(),0);
 await pane.locator('[name=target]').fill('8000');
 await pane.locator('[name=path]').fill('/docs/');
 await pane.locator('[type=submit]').click();
 await pane.locator('[data-apply]').waitFor();
 assert.equal(await pane.locator('img,svg').count(),0);
 assert.deepEqual((await requests()).at(-1),{action:'plan',rule:{operation:'add',revision:'v1',service:'',protocol:'http',port:80,path:'/docs/',target:'8000'}});
 await pane.locator('[data-apply]').evaluate(b=>{b.click();b.click()});
 await pane.locator('[data-add]').waitFor();
 assert.deepEqual((await requests()).slice(3),[{action:'apply',ticket:'a'.repeat(32),confirm:true},{action:'list'}]);
 await pane.locator('[data-edit]').click();
 assert.equal(await pane.locator('input[name=port]').isDisabled(),true);
 await pane.locator('[data-cancel]').click();
 await pane.locator('[data-remove]').click();
 assert.equal((await requests()).at(-1).rule.operation,'remove');
 await pane.locator('[data-cancel]').click();
 assert.equal((await requests()).filter(p=>p.action==='apply').length,1);
});

test('named Services review requires a tag and pauses a service before deleting its last rule',async t=>{
 const {page,pane,requests}=await start(t,'en');
 await pane.locator('[data-tab=services]').click();
 await pane.getByText(/custom control server/).waitFor();
 assert.equal(await pane.locator('[data-remove]').count(),0);
 await pane.locator('[data-service]').click();
 assert.deepEqual((await requests()).at(-1).rule,{operation:'drain',revision:'v1',service:'svc:docs'});
 await pane.locator('[data-cancel]').click();
 await pane.locator('[data-add]').click();
 await pane.locator('[name=service]').fill('svc:stream');
 await pane.locator('select[name=protocol]').selectOption('tcp',{force:true});
 await pane.locator('select[name=proxy_protocol]').selectOption('2',{force:true});
 await pane.locator('[name=target]').fill('8000');
 await pane.locator('[type=submit]').click();
 assert.deepEqual((await requests()).at(-1).rule,{operation:'add',service:'svc:stream',revision:'v1',protocol:'tcp',proxy_protocol:2,port:80,target:'8000',path:''});
 await page.evaluate(()=>window.rejectApply=true);
 await pane.locator('[data-apply]').click();
 await pane.getByText(/Result unconfirmed/).waitFor();
 assert.equal(await pane.locator('[data-apply]').count(),0);
 await pane.locator('[data-refresh]').click();
 await pane.locator('[data-add]').waitFor();
 assert.equal((await requests()).filter(p=>p.action==='apply').length,1);
});

test('untagged, unsupported Services cannot create rules and stale remote results are ignored',async t=>{
 const {page,pane}=await start(t,'en',{tagged:false,services_supported:false,https_supported:false});
 await pane.locator('[data-tab=services]').click();
 assert.equal(await pane.locator('[data-add]').isDisabled(),true);
 await pane.locator('[data-tab=serve]').click();
 await page.evaluate(()=>window.waitPlan=true);
 await pane.locator('[data-remove]').click();
 await page.evaluate(()=>{window.live=false;leave();resume()});
 assert.equal(await pane.locator('[data-apply]').count(),0);
});
