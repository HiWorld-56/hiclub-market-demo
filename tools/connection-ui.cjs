// Real role settings: existing controlled dev keys only; production remains unconfigured.
const fs=require('fs'),path=require('path'),os=require('os');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const profile=process.env.DEMO_PROFILE||'dev';if(!['dev','prod'].includes(profile))throw Error('环境无效');
const root=path.join(os.homedir(),'.config/hi/product-market-demo'+(profile==='prod'?'-prod':''));
const cfg=JSON.parse(fs.readFileSync(path.join(root,'config.json')));
const expected=profile==='prod'?'https://market-demo.mados.net/demo':'https://product-supplier.hi.lan/demo';
if(cfg.publicUrl!==expected)throw Error('入口与测试环境不符');
const dest=path.join(root,'connection-acceptance');fs.mkdirSync(dest,{recursive:true,mode:0o700});
(async()=>{let browser,context;try{
 browser=await chromium.launch({headless:true,executablePath:process.env.CHROMIUM_PATH,ignoreDefaultArgs:['--hide-scrollbars']});
 context=await browser.newContext({viewport:{width:1440,height:1000}});const page=await context.newPage(),errors=[],proof=[];
 page.on('pageerror',e=>errors.push(e.message));
 page.on('framenavigated',f=>{if(new URL(f.url()).searchParams.has('apiKey'))errors.push('敏感设置被原生表单提交到URL')});
 async function settings(){
  await page.locator('#connection-form,[data-action=settings]').first().waitFor();
  if(await page.getByRole('button',{name:'连接设置',exact:true}).count())await page.getByRole('button',{name:'连接设置',exact:true}).click();
  await page.locator('#connection-form').waitFor();
 }

 for(const [role,url,op] of [['retail','retail',cfg.retail],...Object.entries(cfg.suppliers).map(([k,v])=>['supplier:'+k,'supplier/'+k,v])]){
  console.log('VERIFY ROLE',role);
  await page.goto(cfg.publicUrl+'/'+url);await page.locator('#login-form').waitFor();
  await page.locator('[name=username]').fill(op.username);await page.locator('[name=password]').fill(op.password);
  await page.getByRole('button',{name:'登录',exact:true}).click();await page.locator('#login-form').waitFor({state:'detached'});console.log('LOGIN accepted',role);
  await settings();
  console.log('SETTINGS opened',role);
  const key=page.locator('#connection-key'),select=page.locator('#connection-stall');
  if(await key.inputValue()!=='')throw Error('保存密钥回显');
  if(await key.getAttribute('type')!=='password')throw Error('输入未遮罩');
  const endpoint='/api/'+(role==='retail'?'retail':'supplier/'+role.split(':')[1]);
  if(profile==='dev'){
   await key.fill(op.apiKey);await key.press('Enter');await page.waitForTimeout(200);if(new URL(page.url()).searchParams.has('apiKey'))throw Error('Enter将密钥提交到URL');await page.getByRole('button',{name:'验证并加载我的机器人',exact:true}).click();
   await select.locator('option[value="'+op.stall+'"]').waitFor({state:'attached'});
   const ids=await select.locator('option').evaluateAll(xs=>xs.map(x=>x.value).filter(Boolean));
   console.log('OWNED robots loaded',role,ids.length);
   if(!ids.length||!ids.includes(op.stall))throw Error('缺少本人的实际机器人');
   await select.selectOption(op.stall);await page.getByRole('button',{name:'保存配置',exact:true}).click();
   await page.locator('#connection-form').waitFor({state:'detached'});
   const view=await page.evaluate(async endpoint=>{const r=await fetch('/demo'+endpoint+'/connection');return r.json()},endpoint);
   console.log('SAVE accepted',role);
   if(!view.configured||view.stall.did!==op.stall||view.stall.type!=='robot'||!view.stall.update)throw Error('真实连接未正确保存');
   if(JSON.stringify(view).includes(op.apiKey))throw Error('API回显密钥');
   const forged=await page.evaluate(async({endpoint,key})=>{const r=await fetch('/demo'+endpoint+'/connection',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({apiKey:key,stall:'zUnownedControlledProbeRobot'})});return r.status},{endpoint,key:op.apiKey});
   if(forged===200)throw Error('任填他人机器人被接受');
   await page.getByRole('button',{name:'连接设置',exact:true}).click();await page.locator('#connection-form').waitFor();
   if(await key.inputValue()!=='')throw Error('再次打开回显密钥');
   // Blank input reuses the saved server-side key, rather than exposing it to this browser.
   await page.getByRole('button',{name:'验证并加载我的机器人',exact:true}).click();await select.locator('option[value="'+op.stall+'"]').waitFor({state:'attached'});
   proof.push({role,configured:true,stall:view.stall,ownedDirectory:true,forgedStallRejected:true,blankKeyRetained:true,secretNeverReturned:true});
  }else{
   const view=await page.evaluate(async endpoint=>{const r=await fetch('/demo'+endpoint+'/connection');return r.json()},endpoint);
   if(view.configured||view.keyConfigured)throw Error('生产预填了演示身份');
   await key.fill('invalid-controlled-production-api-key');await page.getByRole('button',{name:'验证并加载我的机器人',exact:true}).click();
   await page.locator('#connection-error').filter({hasText:'无法查询本人机器人'}).waitFor();
   await key.fill('');
   const denied=await page.evaluate(async endpoint=>{const r=await fetch('/demo'+endpoint+(endpoint.includes('supplier')?'/products':'/search'));return r.status},endpoint);
   if(denied===200)throw Error('未配置即可操作经营');
   proof.push({role,configured:false,setupAvailable:true,invalidKeyRejected:true,tradingDenied:true,secretNeverReturned:true});
  }
  await page.setViewportSize({width:1024,height:600});await page.getByRole('button',{name:'保存配置',exact:true}).scrollIntoViewIfNeeded();
  const b=await page.getByRole('button',{name:'保存配置',exact:true}).boundingBox();if(!b||b.y+b.height>601)throw Error('矮窗保存按钮不可达');
  await page.screenshot({path:path.join(dest,role.replace(':','-')+'-short.png'),fullPage:false});
  await page.setViewportSize({width:390,height:844});await page.goto(cfg.publicUrl+'/'+url);await settings();
  if(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1))throw Error('手机设置页横向溢出');
  await page.screenshot({path:path.join(dest,role.replace(':','-')+'-mobile.png'),fullPage:true});
  await page.setViewportSize({width:1440,height:1000});
  await page.goto(cfg.publicUrl+'/'+url);await settings();
  await page.screenshot({path:path.join(dest,role.replace(':','-')+'.png')});
  await page.getByRole('button',{name:'退出登录',exact:true}).click();await page.locator('#login-form').waitFor();
 }
 if(errors.length)throw Error(errors.join(';'));
 const result={passed:true,env:profile,roles:proof,shortWindowSaveReachable:true,mobileNoOverflow:true};
 fs.writeFileSync(path.join(dest,'proof-public.json'),JSON.stringify(result,null,2),{mode:0o600});console.log(JSON.stringify(result));
 await context.close();
 }catch(e){console.error(e.message.split('Call log:')[0]);process.exitCode=1}finally{if(context)for(const role of ['retail',...Object.keys(cfg.suppliers).map(k=>'supplier:'+k)])try{await context.request.post(cfg.publicUrl+'/api/logout',{data:{role},headers:{Origin:new URL(cfg.publicUrl).origin}})}catch{}if(browser)await browser.close()}})();
