// Actual development commerce UI. Stable private checkpoint prevents duplicate uploads/payments.
const fs=require('fs'),path=require('path'),os=require('os'),crypto=require('crypto');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const dir=path.join(os.homedir(),'.config/hi/market-commerce-dev/acceptance');fs.mkdirSync(dir,{recursive:true,mode:0o700});
const file=path.join(dir,'private.json'),origin='https://product-supplier.hi.lan',root=origin+'/commerce';
let state=fs.existsSync(file)?JSON.parse(fs.readFileSync(file)):{run:new Date().toISOString().replace(/\D/g,'').slice(0,14),password:crypto.randomBytes(24).toString('base64url')};
const save=()=>fs.writeFileSync(file,JSON.stringify(state,null,2),{mode:0o600});save();
const cfg=JSON.parse(fs.readFileSync(path.join(os.homedir(),'.config/hi/product-market-demo/config.json')));
if(cfg.marketUrl!=='https://hiclub-http-api.hi.lan')throw Error('Controlled dev config required');
(async()=>{let browser;const errors=[];try{
 browser=await chromium.launch({headless:true,executablePath:process.env.CHROMIUM_PATH,ignoreDefaultArgs:['--hide-scrollbars']});
 const contexts=[],pages={};for(const role of ['supply','retail','consumer','stranger']){const c=await browser.newContext({viewport:{width:1440,height:1000},acceptDownloads:true});contexts.push(c);pages[role]=await c.newPage();pages[role].on('pageerror',e=>errors.push(e.message))}
 async function snap(page,name){await page.screenshot({path:path.join(dir,name+'.png'),fullPage:true})}
 async function post(page,suffix,fn){const wait=page.waitForResponse(r=>r.url().split('?')[0].endsWith(suffix)&&r.request().method()==='POST');await fn();const response=await wait;const data=await response.json();if(!response.ok()||data.error)throw Error(suffix+': '+(data.error||response.status()));return data}
 async function login(page,kind,url){
  await page.goto(url);await page.locator('#login-form').waitFor();
  if(!state[kind+'Registered']){await page.getByRole('button',{name:'没有账号，注册',exact:true}).click();await page.locator('[name=name]').waitFor();await page.locator('[name=name]').fill('供销验收 '+kind+' '+state.run)}
  await page.locator('[name=login]').fill('accept-'+kind+'-'+state.run);await page.locator('[name=password]').fill(state.password);
  await post(page,'/api/'+(state[kind+'Registered']?'login':'register'),()=>page.getByRole('button',{name:state[kind+'Registered']?'登录':'注册并登录',exact:true}).click());
  state[kind+'Registered']=true;save();await page.locator('#login-form').waitFor({state:'detached'});console.log('Authenticated',kind)
 }
 async function connect(page,op){
  if(await page.locator('[data-action=settings]').count())await page.locator('[data-action=settings]').click();
  await page.locator('#connection-form').waitFor();await page.locator('#connection-key').fill(op.apiKey);
  await page.getByRole('button',{name:'验证并加载我的机器人',exact:true}).click();
  await page.locator('option[value="'+op.stall+'"]').waitFor({state:'attached'});await page.locator('#connection-stall').selectOption(op.stall);
  await page.getByRole('button',{name:'保存配置',exact:true}).click();await page.locator('#connection-form').waitFor({state:'detached'});
 }
 const supply=pages.supply,retail=pages.retail,consumer=pages.consumer;
 await login(supply,'supply',root+'/?workspace=supply');await connect(supply,cfg.suppliers.a);
 await snap(supply,'supply-workspace');
 await login(retail,'retail',root+'/');await connect(retail,cfg.retail);
 const me=await retail.evaluate(async()=>fetch('/commerce/api/me').then(r=>r.json()));if(me.error)throw Error(me.error);state.entryUrl=me.entryUrl;save();
 await retail.getByRole('button',{name:'终端应用',exact:true}).click();
 await retail.locator('[name=name]').fill('邻里好物 '+state.run);await retail.locator('[name=logo]').fill(origin+'/commerce/assets/logo.png');await retail.locator('[name=enabled]').check();
 await post(retail,'/api/profile',()=>retail.getByRole('button',{name:'保存',exact:true}).click());await retail.locator('#dialog').waitFor({state:'hidden'});
 await retail.getByRole('button',{name:'终端应用',exact:true}).click();
 if(!state.terminalEntry){const x=await post(retail,'/api/publish-entry',()=>retail.getByRole('button',{name:'登记到承销机器人',exact:true}).click());state.terminalEntry=x.id;save()}
 await snap(retail,'application-settings');await retail.getByRole('button',{name:'取消',exact:true}).click();
 if(!state.productId){
  await supply.getByRole('button',{name:'＋ 上传商品',exact:true}).click();await supply.locator('[name=name]').fill('独立供销数字商品 '+state.run);
  await supply.locator('[name=customId]').fill('ACCEPT-'+state.run);await supply.locator('[name=kind]').selectOption('DIGITAL');await supply.locator('[name=quantity]').fill('5');await supply.locator('[name=coin]').selectOption('APT');await supply.locator('[name=amount]').fill('0.000001');await supply.locator('[name=description]').fill('独立供应后台提供详情，消费者在自己的注册账号中领取数字内容。');
  const x=await post(supply,'/supplier/supply/upload',()=>supply.getByRole('button',{name:'上传入库',exact:true}).click());state.productId=x[0].product.id;save()
 }
 await supply.reload();await supply.locator('[data-action=publish][data-id="'+state.productId+'"]').waitFor();
 if(!state.published){await post(supply,'/supplier/supply/product-action',()=>supply.locator('[data-action=publish][data-id="'+state.productId+'"]').click());state.published=true;save()}
 await snap(supply,'supplier-product');
 if(!state.cataloged){
  await retail.locator('#search').fill(state.run);await retail.getByRole('button',{name:'搜索',exact:true}).click();
  await retail.locator('[data-action=join][data-id="'+state.productId+'"]').waitFor();
  await retail.locator('[data-action=join][data-id="'+state.productId+'"]').click();await retail.locator('[name=price]').fill('1.00');
  await post(retail,'/retail/catalog',()=>retail.getByRole('button',{name:'保存',exact:true}).click());state.cataloged=true;save()
 }
 await retail.getByRole('button',{name:'零售在售',exact:true}).click();await snap(retail,'retailer-catalog');
 await login(consumer,'consumer',state.entryUrl);if(!await consumer.evaluate(()=>{const k=sessionKey('controlled-checkpoint');stateSet('controlled-checkpoint','request');const ok=typeof portal.subject==='string'&&portal.subject.length>0&&k.includes(portal.merchant.id)&&k.includes(portal.subject)&&sessionStorage.getItem(k)==='request';stateRemove('controlled-checkpoint');return ok}))throw Error('Account request checkpoints not scoped');await consumer.getByRole('button',{name:'查看商品',exact:true}).first().waitFor();await snap(consumer,'consumer-store');
 if(!state.retailOrderId){
  await consumer.getByRole('button',{name:'查看商品',exact:true}).first().click();await consumer.getByRole('button',{name:'立即购买',exact:true}).click();
  await consumer.locator('[name=email]').fill('acceptance@example.com');
  const x=await post(consumer,'/api/checkout',()=>consumer.getByRole('button',{name:'模拟支付并下单',exact:true}).click());state.retailOrderId=x.id;save()
 }
 if(process.env.COMMERCE_CONFIRM_REAL!=='1'){console.log('Setup complete; real token confirmation not requested');return}
 await retail.getByRole('button',{name:'零售与采购订单',exact:true}).click();
 const row=retail.locator('article.order').filter({hasText:state.retailOrderId});await row.waitFor();
 if(!state.confirmed){
  const button=row.getByRole('button',{name:'确认采购 · 真实付币',exact:true});
  if(await button.count()){retail.once('dialog',d=>d.accept());await post(retail,'/retail/action',()=>button.click())}
  state.confirmed=true;save()
 }
 await supply.getByRole('button',{name:'交付订单',exact:true}).click();
 const job=supply.locator('article.order').filter({hasText:'独立供销数字商品 '+state.run});
 for(let i=0;i<30&&!await job.count();i++){await supply.waitForTimeout(2000);await supply.getByRole('button',{name:'刷新状态',exact:true}).click()}
 await job.waitFor({timeout:10000});
 if(!state.delivered){
  await job.getByRole('button',{name:'投递数字商品',exact:true}).click();await supply.locator('[name=content]').fill('独立供销数字交付验收 '+state.run);
  await post(supply,'/supplier/supply/delivery',()=>supply.getByRole('button',{name:'确认交付',exact:true}).click());state.delivered=true;save()
 }
 await snap(supply,'supplier-delivery');
 await consumer.getByRole('button',{name:'我的订单',exact:true}).click();
 const order=consumer.locator('article.order').filter({hasText:state.retailOrderId});
 for(let i=0;i<15&&!await order.locator('.digital-inbox').count();i++){await consumer.waitForTimeout(1500);await consumer.reload();await consumer.getByRole('button',{name:'我的订单',exact:true}).click()}
 const downloadWait=consumer.waitForEvent('download');await order.locator('.digital-inbox').click();const download=await downloadWait;const downloaded=await download.path();if(!fs.readFileSync(downloaded,'utf8').includes(state.run))throw Error('Cross merchant delivery content mismatch');
 if(await order.locator('[data-action=refund]').count())throw Error('Completed order exposes pre-shipment refund');await snap(consumer,'consumer-complete');await consumer.getByRole('button',{name:'退出登录',exact:true}).click();await login(consumer,'consumer',state.entryUrl);await consumer.getByRole('button',{name:'我的订单',exact:true}).click();await consumer.locator('article.order').filter({hasText:state.retailOrderId}).waitFor();
 await consumer.setViewportSize({width:390,height:844});await snap(consumer,'consumer-mobile');if(await consumer.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1))throw Error('Mobile storefront overflow');
 await retail.setViewportSize({width:1024,height:600});await retail.getByRole('button',{name:'终端应用',exact:true}).click();await retail.getByRole('button',{name:'保存',exact:true}).scrollIntoViewIfNeeded();await snap(retail,'manager-short');
 if(errors.length)throw Error(errors.join(';'));
 const proof={passed:true,env:'dev',version:me.version,run:state.run,independentManagers:true,registeredConsumer:true,productId:state.productId,retailOrderId:state.retailOrderId,entryUrl:state.entryUrl,terminalEntryId:state.terminalEntry,realTokenConfirmed:state.confirmed,digitalDeliveredAcrossMerchants:state.delivered,consumerDownloadVerified:true,consumerOrderAfterRelogin:true,completedRefundHidden:true,accountRequestCheckpointsScoped:true,mobileNoOverflow:true};
 fs.writeFileSync(path.join(dir,'proof-public.json'),JSON.stringify(proof,null,2),{mode:0o600});console.log(JSON.stringify(proof))
}finally{if(browser)await browser.close()}})().catch(e=>{console.error(e.stack);process.exit(1)});
