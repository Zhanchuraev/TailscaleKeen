const {before,after,test}=require('node:test');
const assert=require('node:assert/strict');
const path=require('node:path');
const {chromium}=require('playwright');
const web=path.resolve(__dirname,'../web');
let browser;
before(async()=>{browser=await chromium.launch({channel:process.env.TSK_CHROMIUM_CHANNEL})});
after(async()=>{await browser?.close()});

async function fixture(t,role){
 const page=await browser.newPage({viewport:{width:390,height:844}});
 const errors=[],posted=[];
 page.setDefaultTimeout(5000);
 page.on('pageerror',e=>errors.push(e.message));
 t.after(async()=>{await page.context().close();assert.deepEqual(errors,[])});
 let logged=role!=='viewer';
 await page.route('**/*',route=>{
  const req=route.request(),p=new URL(req.url()).pathname;
  const send=(json,status=200)=>route.fulfill({json,status});
  if(p==='/')return route.fulfill({path:path.join(web,'index.html')});
  if(p.startsWith('/static/'))return route.fulfill({path:path.join(web,p.slice(8))});
  if(p==='/api/session')return send({authenticated:logged,configured:true,user:'Demo',role,csrf:'test',version:'2.11.0'});
  if(p==='/api/login'){
   const data=req.postDataJSON();
   if(!data.otp)return send({error:'Enter code',otp_required:true},401);
   logged=data.otp==='123456';
   return send({authenticated:logged,role,csrf:'test'});
  }
  if(p==='/api/dashboard')return send({panel_version:'2.11.0',system:{},config:{port:8092},devices:{},jobs:[],
   tailscale:{self:{HostName:'Demo'},backend_state:'Running',online:true,health:[],version:'1.0',prefs:{},peers:[]}});
  if(p==='/api/access'){
   if(req.method()==='POST'){
    const data=req.postDataJSON();posted.push(data);
    if(data.op==='begin')return send({secret:'DEMO-SAMPLE',qr:''});
    return send({ok:true});
   }
   return send({users:[{username:'Demo',role,otp:false}],sessions:[{user:'Demo',current:true}],events:[]});
  }
  return send({});
 });
 await page.goto('http://access.test/#system');
 return {page,posted};
}

test('Additional user role defaults to viewer. Pending two-factor enrolment is cleared on cancel',async t=>{
 const {page,posted}=await fixture(t,'owner');
 await page.click('#accounts-open');
 await page.click('#panel-accounts [data-op=add]');
 const form=page.locator('#access-form');
 assert.equal(await form.locator('select').inputValue(),'viewer');
 for(const [name,value] of Object.entries({username:'Test',password:'ExamplePass1',password_confirm:'ExamplePass1',current_password:'demo-owner'}))await form.locator('input[name='+name+']').fill(value);
 await form.locator('[type=submit]').click();
 await form.waitFor({state:'detached'});
 assert.equal(posted[0].role,'viewer');
 await page.click('#panel-accounts [data-op=begin]');
 await form.locator('[name=current_password]').fill('demo-owner');
 await form.locator('[type=submit]').click();
 await form.locator('input[name=otp]').waitFor();
 await form.locator('[data-op=cancel]').click();
 await form.waitFor({state:'detached'});
 assert.ok(!await page.evaluate(()=>JSON.stringify([localStorage,sessionStorage,document.body.innerHTML]).includes('DEMO-SAMPLE')));
});

test('Two-step viewer login cannot open owner settings and can still see their sessions',async t=>{
 const {page}=await fixture(t,'viewer');
 await page.fill('#login-form [name=username]','Demo');
 await page.fill('#login-password','demo');
 assert.ok(await page.locator('#login-otp').isHidden());
 await page.click('#login-form [type=submit]');
 await page.fill('#login-otp','123456');
 await page.click('#login-form [type=submit]');
 await page.click('#accounts-open');
 await page.locator('#accounts-content table').waitFor();
 assert.equal(await page.locator('#panel-accounts [data-op=add],#account-form,#panel-port-form').count(),0);
 await page.evaluate(()=>location.hash='backups');
 await page.locator('#refresh').waitFor();
 assert.equal(await page.locator('#create-backup').count(),0);
});
