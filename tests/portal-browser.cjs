'use strict';
const {before,after,test}=require('node:test');
const assert=require('node:assert/strict');
const {chromium}=require('playwright');
const path=require('node:path');
const web=path.resolve(__dirname,'../internal/cloudportal/static'), origin='https://cloud.example.test';
let browser;
before(async()=>{browser=await chromium.launch({channel:process.env.TSK_CHROMIUM_CHANNEL})});
after(async()=>{await browser?.close()});

async function fixture(t,{width=1280,lang='ru',dark=false,owner=true,signed=true}={}) {
  const page=await browser.newPage({viewport:{width,height:844},colorScheme:dark?'dark':'light',locale:lang});
  page.setDefaultTimeout(5000);
  const errors=[], calls=[], text='<img src=x onerror=alert(1)>', names=[
    'Архив','Договоры','Личное','Рабочие материалы','Фотографии',
    'План закупок.xlsx','Ремонт квартиры.pdf','Список.txt','Утром.mp4','Диктофон.mp3','Избранное.zip'
  ];
  const rows=names.map((name,i)=>({name,path:name,folder:i<5,size:i<5?0:100+i*140000,modified:1775811500-i*41000,favorite:i===2||i===6}));
  const state={authenticated:signed,canShare:owner,username:'owner',files:rows,trash:[],lang,csrf:'test_token',
    used:3*2**30,quota:16*2**30,shares:[],truncated:false};
  const link=origin+'/s/xK8Xz7585HLm';
  const contentPolicy="default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'self'; img-src 'self'; media-src 'self'; frame-src 'self'; frame-ancestors 'self'; base-uri 'none'; form-action 'self'";
  page.on('pageerror',e=>errors.push(e.message));
  page.on('console',e=>{if(/Content Security Policy/i.test(e.text()))errors.push(e.text())});
  t.after(async()=>{await page.context().close();assert.deepEqual(errors,[])});
  await page.route('**/*',async r=>{
    const req=r.request(),url=new URL(req.url()),p=url.pathname;
    if(url.origin!==origin){errors.push('unexpected origin');return r.abort()}
    if(p==='/'||['/static/app.js','/static/app.css'].includes(p)){
      return r.fulfill({path:path.join(web,p==='/'?'index.html':p.slice(8)),headers:{'Content-Security-Policy':contentPolicy}});
    }
    const json=(data,status=200)=>r.fulfill({json:data,status});
    const fail=(error,status)=>json({error},status);
    if(!p.startsWith('/drive-api/'))return fail('missing',404);
    const op=p.slice(11), q=url.searchParams;
    if(req.method()==='POST'&&req.headers()['x-csrf-token']!==state.csrf){errors.push('csrf');return fail('forbidden',403)}
    if(req.method()==='POST'&&req.headers().origin!==origin)errors.push('wrong origin '+req.headers().origin);
    const data=req.method()==='POST'&&op!=='upload'?req.postDataJSON():{};
    if(op==='session')return json({authenticated:state.authenticated,user:state.username,csrf:state.csrf,canShare:state.canShare,quota:state.quota,used:state.used,lang});
    if(op==='login'){
      if(data.username!==state.username||data.password!=='fake-session-value')return fail('auth',401);
      state.authenticated=true;state.csrf='next_token';
      return json({ok:true});
    }
    calls.push({op,data});
    if(!state.authenticated)return fail('auth',401);
    if(op==='logout')state.authenticated=false;
    const item=state.files.find(f=>f.path===data.path);
    if(op==='list'){
      if(state.error)return fail(state.error,403);
      return json({items:state.files.filter(f=>f.path.split('/').slice(0,-1).join('/')===q.get('path')),truncated:state.truncated});
    }
    if(op==='search')return json({items:state.files.filter(i=>i.name.includes(q.get('q')))});
    if(op==='favorites')return json({items:state.files.filter(f=>f.favorite)});
    if(op==='shares')return json({items:state.shares});
    if(op==='favorite')item.favorite=data.enabled;
    if(op==='mkdir'){
      if(data.path==='Forbidden')return fail('forbidden',403);
      state.files.push({path:data.path,name:data.path.split('/').pop(),folder:true,modified:1775811500});
    }
    if(op==='upload'){
      const name=q.get('path');
      assert.equal(req.postData(),'sample text');
      if(state.files.some(i=>i.path===name)){
        if(q.get('replace')!=='1')return fail('conflict',409);
      }else state.files.push({path:name,name:name.split('/').pop(),folder:false,size:11,modified:1775811500});
    }
    if(op==='move'){
      item.path=data.to;item.name=data.to.split('/').pop();
    }
    if(op==='trash'){
      if(req.method()==='GET')return json({items:state.trash});
      state.trash.push({...item,id:'deleted'});state.files=state.files.filter(f=>f!==item);
    }
    if(op==='restore'||op==='purge'){
      const found=state.trash.find(f=>f.id===data.id);
      if(op==='restore')state.files.push(found);
      state.trash=state.trash.filter(f=>f!==found);
    }
    if(op==='file'){
      assert.equal(q.get('preview'),'1');
      return r.fulfill({body:text,contentType:'text/plain'});
    }
    if(op==='versions')return json({items:[{id:'revision',path:q.get('path'),modified:1775811500,size:28}]});
    if(op==='share'){
      assert.equal(data.days,7);
      const entry={id:'shared',path:item.path,url:link,expires:1775811500};
      state.shares.push(entry);return json({ok:true,...entry});
    }
    if(op==='revoke')state.shares=state.shares.filter(s=>s.id!==data.id);
    return json({ok:true});
  });
  const a=id=>page.locator(`[data-do="${id}"]:visible`).first();
  const row=name=>page.locator('#listing li').filter({hasText:name}).first();
  const act=(name,id)=>row(name).locator(`[data-do="${id}"]`).click();
  const fit=async()=>{
    assert.equal(await page.evaluate(()=>[document.documentElement,document.querySelector('#workspace'),document.querySelector('dialog[open]')].filter(Boolean).every(el=>el.scrollWidth<=el.clientWidth+1)),true);
  };
  const submit=()=>page.locator('#modal [type=submit]').click();
  const snapshot=async name=>{if(process.env.TSK_REPORT)await page.screenshot({path:path.join(process.env.TSK_REPORT,'portal-'+lang+'-'+width+'-'+name+'.png'),animations:'disabled'})};
  await page.goto(origin+'/');
  await (signed?row('Список.txt'):page.locator('#login')).waitFor();
  return {page,state,text,calls,a,row,act,fit,submit,snapshot,link};
}

for(const variant of [
  {lang:'ru',width:1440,signed:false},{lang:'en',width:390,dark:true,owner:false},{lang:'ru',width:320,dark:true}
]) test('Cloud portal · '+variant.lang+' '+variant.width,async t=>{
  const {page,a,row,act,fit,submit,snapshot,state,calls}=await fixture(t,variant);
  const singleEntry=async()=>{
    assert.equal(await page.locator('a[href*="/web/client"]').count(),0);
    assert.equal(await page.getByText(/Классический вход|Classic sign-in/).count(),0);
    if(!state.authenticated)assert.equal(await page.locator('#login [type=password]').count(),1);
  };
  if(!state.authenticated){
    await singleEntry();
    await snapshot('login');
    await page.fill('[name=username]','owner');
    await page.fill('[name=password]','invalid');
    await page.locator('#login [type=submit]').click();
    await page.locator('#login .issue:visible').waitFor();
    assert.equal(await page.inputValue('[name=password]'),'');
    await page.fill('[name=password]','fake-session-value');
    await page.locator('#login [type=submit]').click();
    await row('Список.txt').waitFor();
    assert(!JSON.stringify(await page.context().storageState()).includes('fake-session-value'));
  }
  await fit();await snapshot('list');
  await a('grid').click();
  await fit();await snapshot('grid');
  await act('Список.txt','more');
  assert.equal(await a('share').count(),state.canShare?1:0);
  await a('versions').click();
  await a('version').click();await fit();
  await submit();
  await page.waitForSelector('dialog',{state:'hidden'});
  assert.deepEqual(calls.find(c=>c.op==='restore-version').data,{path:'Список.txt',id:'revision'});
  await a('list').click();
  await act('Список.txt','favorite');
  await row('Список.txt').locator('.star.on').waitFor();
  await a('favorites').click();
  await page.waitForURL(/#favorites/);
  // A hash change precedes the asynchronous render. The old 11 rows
  // include a third row too, so checking nth-child(3) races the new list.
  await page.waitForFunction(()=>document.querySelectorAll('#listing li').length===3);
  assert.equal(await page.locator('#listing li').count(),3);
  for(const name of ['Личное','Ремонт квартиры.pdf','Список.txt'])await row(name).waitFor();
  await act('Список.txt','open');
  await page.waitForSelector('#viewer pre');
  assert.equal(await page.textContent('#viewer pre'),'<img src=x onerror=alert(1)>');
  assert.equal(await page.locator('#viewer img').count(),0);
  await page.keyboard.press('Escape');
  await a('files').click();
  await act('Архив','open');
  await page.waitForSelector('.empty');
  await fit();
  await a('mkdir').click();await fit();
  await page.fill('input[name=filename]','Projects');
  await submit();await row('Projects').waitFor();
  assert(state.files.some(f=>f.path==='Архив/Projects'));
  await a('profile').click();
  await a('logout').waitFor();
  await singleEntry();
  await a('logout').click();
  await page.waitForSelector('#login');
  await singleEntry();
  await fit();
  assert.equal(await page.locator('#listing').count(),0);
});

test('Cloud portal · moves, uploads, trash, sharing and quota',async t=>{
  const {page,row,a,act,submit,state,calls,link}=await fixture(t,{width:1366});
  const file={name:'notes.txt',mimeType:'text/plain',buffer:Buffer.from('sample text')};
  await page.setInputFiles('#upload',file);
  await row('notes.txt').waitFor();
  page.once('dialog',d=>d.accept());
  await page.setInputFiles('#upload',file);
  await page.waitForFunction(()=>document.querySelector('#transfer').hidden);
  assert.equal(calls.filter(v=>v.op==='upload').length,3);
  await act('notes.txt','more');await a('rename').click();
  await page.fill('input[name=filename]','new name.txt');await submit();
  await act('new name.txt','more');await a('move').click();
  await page.locator('#target button').filter({hasText:'Архив'}).click();
  await submit();
  await page.waitForSelector('dialog',{state:'hidden'});
  await page.fill('#query','new name');await page.press('#query','Enter');
  await row('new name.txt').waitFor();
  await page.waitForFunction(()=>document.querySelectorAll('#listing li').length===1);
  assert.equal(await page.locator('#listing li').count(),1);
  assert(state.files.some(f=>f.path==='Архив/new name.txt'));
  await act('new name.txt','more');await a('share').click();await submit();
  await page.locator('dialog input[readonly]').waitFor();
  assert.equal(await page.locator('dialog input[readonly]').inputValue(),link);
  await a('cancel').click();await a('shares').click();
  await act('new name.txt','more');await a('revoke').click();await submit();
  await page.waitForSelector('.empty');
  assert.equal(state.shares.length,0);
  await a('files').click();
  for(const key of ['restore','purge']){
    await act('Список.txt','more');await a('remove').click();await submit();
    await page.waitForSelector('dialog',{state:'hidden'});
    await a('trash').click();await act('Список.txt','more');
    await page.locator(`#actions [data-do=${key}]`).click();
    if(key==='purge')await submit();
    await page.waitForSelector('.empty');await a('files').click();
  }
  await a('mkdir').click();await page.fill('input[name=filename]','Forbidden');await submit();
  await page.waitForSelector('dialog .issue:visible');
  await a('cancel').click();
  state.authenticated=false;
  await a('refresh').click();await page.waitForSelector('#login');
});
