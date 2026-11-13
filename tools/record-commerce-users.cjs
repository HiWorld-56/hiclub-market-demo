// Two-audience recording of real independent commerce UI. Run only on Mac mini.
const fs=require('fs'),path=require('path'),os=require('os'),crypto=require('crypto');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const run=process.env.COMMERCE_VIDEO_RUN;
const mobile=process.env.COMMERCE_CONSUMER_MOBILE==='1',reuse=process.env.COMMERCE_REUSE_STORE_RUN;
if(mobile&&!/^\d{8}-\d{6}$/.test(reuse||''))throw Error('手机布局录制必须明确复用已登记的店铺');
if(!/^\d{8}-\d{6}$/.test(run||'')||process.env.COMMERCE_VIDEO_CONFIRM!=='1')throw Error('需要固定录制ID及一次最小金额真实采购确认');
const home=os.homedir(),dir=path.join(home,'.config/hi/market-commerce-dev/recordings-users',run);fs.mkdirSync(dir,{recursive:true,mode:0o700});
const file=path.join(dir,'state.json'),cfg=JSON.parse(fs.readFileSync(path.join(home,'.config/hi/product-market-demo/config.json')));
if(cfg.marketUrl!=='https://hiclub-http-api.hi.lan')throw Error('只用受控开发身份录制，同一正式版，不配置生产钱包');
let state=fs.existsSync(file)?JSON.parse(fs.readFileSync(file)):{run,password:crypto.randomBytes(22).toString('base64url'),accounts:{supply:{login:'supply-demo-'+run.replace(/\D/g,'').slice(4),name:'青禾数字供应链'},retail:{login:'shop-demo-'+run.replace(/\D/g,'').slice(4),name:'邻里优选 · 演示店'},consumer:{login:'buyer-demo-'+run.replace(/\D/g,'').slice(4),name:'体验用户小林'}},scenes:[]};
if(mobile&&!state.existingStore){
 const priorDir=path.join(home,'.config/hi/market-commerce-dev/recordings-users',reuse),prior=JSON.parse(fs.readFileSync(path.join(priorDir,'state.json')));
 if(!prior.complete)throw Error('原店铺尚未验收');
 state.password=prior.password;state.accounts.supply={...prior.accounts.supply};state.accounts.retail={...prior.accounts.retail};state.entryUrl=prior.entryUrl;state.existingStore=prior.entryUrl;
 for(const role of ['supply','retail'])fs.copyFileSync(path.join(priorDir,role+'-cookies.json'),path.join(dir,role+'-cookies.json'));
}
const productName=mobile?'数字体验券 · 手机演示 '+run.slice(-6):'数字体验券 · 使用演示';
if(state.complete)throw Error('录制已完成，拒绝重复下单或付款');
const save=()=>fs.writeFileSync(file,JSON.stringify(state,null,2),{mode:0o600});save();
const origin='https://product-supplier.hi.lan',root=origin+'/commerce',pages={},contexts={},sessions={},errors=[];let browser,active;
function accountUrl(role){return role==='consumer'?state.entryUrl:root+'/?workspace='+(role==='supply'?'supply':'retail')}
async function hold(p,ms=1000){await p.waitForTimeout(ms)}
async function click(p,loc){await loc.waitFor({state:'visible'});await loc.scrollIntoViewIfNeeded();if(mobile&&pages.consumer===p){await loc.tap();return}const b=await loc.boundingBox();if(b)await p.mouse.move(b.x+b.width/2,b.y+b.height/2,{steps:12});await loc.click()}
async function post(p,suffix,action){const pending=p.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname.endsWith(suffix));await action();const response=await pending,x=await response.json();if(!response.ok()||x.error)throw Error(suffix+': '+(x.error||response.status()));return x}
async function api(p,url,data){const x=await p.evaluate(async({url,data})=>{const r=await fetch(url,{method:data===undefined?'GET':'POST',headers:data===undefined?{}:{'Content-Type':'application/json'},body:data===undefined?undefined:JSON.stringify(data)});return {status:r.status,data:await r.json()}},{url,data});if(x.status!==200||x.data.error)throw Error(url+': '+(x.data.error||x.status));return x.data}
async function page(role,record=true){
 if(pages[role])return pages[role];
 const storage=path.join(dir,role+'-cookies.json');const view=mobile&&role==='consumer'?{width:430,height:860}:{width:1440,height:900};const options={viewport:view,...(mobile&&role==='consumer'?{isMobile:true,hasTouch:true,deviceScaleFactor:1,userAgent:'Mozilla/5.0 (Linux; Android 13) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Mobile Safari/537.36'}:{}),acceptDownloads:true,...(fs.existsSync(storage)?{storageState:storage}:{}),...(record?{recordVideo:{dir:path.join(dir,'raw'),size:view}}:{})};
 const c=await browser.newContext(options);contexts[role]=c;const started=Date.now();const p=await c.newPage();pages[role]=p;sessions[role]={started,page:p,record};p.on('pageerror',e=>errors.push(e.message));
 p.on('request',r=>{if(r.method()!=='POST')return;const u=new URL(r.url());if(!u.pathname.startsWith('/commerce/'))return;let v;try{v=r.postDataJSON()}catch{return}if(u.pathname.endsWith('/upload'))state.uploadRequest=v;if(u.pathname.endsWith('/checkout'))state.checkoutRequest=v;if(u.pathname.endsWith('/product-action')&&v.action==='restock')state.restockRequest=v;save()});
 return p;
}
async function auth(role,record=true){const p=await page(role,record),a=state.accounts[role];await p.goto(accountUrl(role));await p.locator('#login-form, [data-action=logout], #connection-form').first().waitFor();if(!await p.locator('#login-form').count())return p;
 if(!a.registered){await click(p,p.getByRole('button',{name:'没有账号，注册',exact:true}));await p.locator('[name=name]').fill(a.name)}
 await p.locator('[name=login]').pressSequentially(a.login,{delay:30});await p.locator('[name=password]').fill(state.password);
 await post(p,'/api/'+(a.registered?'login':'register'),()=>click(p,p.getByRole('button',{name:a.registered?'登录':'注册并登录',exact:true})));a.registered=true;save();await p.locator('#login-form').waitFor({state:'detached'});await contexts[role].storageState({path:path.join(dir,role+'-cookies.json')});return p;
}
async function configure(role,op){const p=await auth(role,role!=='retail'),base='/commerce/api/business/'+(role==='supply'?'supplier/supply':'retail');if(mobile&&state.existingStore){const x=await api(p,base+'/me');if(!x.configured||x.stall?.did!==op.stall)throw Error('原店铺机器人已变化');state[role+'Robot']=x.stall;save();return}await api(p,base+'/robots',{apiKey:op.apiKey,page:1});await api(p,base+'/connection',{apiKey:op.apiKey,stall:op.stall});const connection=await api(p,base+'/me');if(connection.stall?.did!==op.stall||connection.stall.type!=='robot')throw Error('未取得当前用户的硬件机器人');state[role+'Robot']=connection.stall;save()}
async function scene(key,role,title,body,fn){if(state.scenes.some(s=>s.key===key))return;const p=await page(role),s=sessions[role];active={key,index:state.scenes.length+1,role:role==='supply'?'d':'a',link:0,title,body,pauseSeconds:16,anchors:[],pageRole:role,rawOffset:(Date.now()-s.started)/1000,...(mobile&&role==='consumer'?{mobileView:true,viewport:{width:430,height:860},surface:'手机端 · 浏览器视图'}:{})};console.log('SCENE',active.index,role,title);await hold(p,750);await fn(p);if(mobile&&role==='consumer'&&await p.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1))throw Error('手机页面出现横向溢出');await hold(p,1000);active.freeze=String(active.index).padStart(2,'0')+'-freeze.png';await p.screenshot({path:path.join(dir,active.freeze)});await hold(p,350);active.rawDuration=(Date.now()-s.started)/1000-active.rawOffset;state.scenes.push(active);save();active=null;await hold(p,900)}
async function anchor(loc,label){const b=await loc.boundingBox();if(b&&active)active.anchors.push({...b,label})}
async function row(p){const r=p.locator('tbody tr').filter({hasText:state.productId});await r.waitFor();return r}
async function tab(p,label){await click(p,p.getByRole('button',{name:label,exact:true}));await p.locator('.tabs button.active').filter({hasText:label}).waitFor();await hold(p,600)}
async function supplierProducts(p){return api(p,'/commerce/api/business/supplier/supply/products?page=1')}
async function closePages(){for(const [role,s] of Object.entries(sessions)){if(s.page.isClosed())continue;const v=s.record?s.page.video():null;await s.page.close();if(v){const raw=path.relative(dir,await v.path());for(const x of state.scenes.filter(x=>x.pageRole===role&&!x.raw))x.raw=raw}}save();fs.writeFileSync(path.join(dir,'scenes.json'),JSON.stringify(state.scenes,null,2),{mode:0o600})}
(async()=>{try{
 browser=await chromium.launch({headless:mobile,executablePath:process.env.CHROMIUM_PATH,ignoreDefaultArgs:['--hide-scrollbars'],args:['--window-position=20,20','--window-size=1488,1010']});
 await scene('supplier-login','supply',mobile?'供应链人员：登录供应后台':'供应链人员：注册并登录供应后台',[
 '每个供应商使用自己的经营账号，数据独立。',
 '首次使用先注册；已有账号直接登录。',
 '随后配置本人用户 API Key 和自有供货机器人，密钥输入不录制。'
 ],async()=>{await auth('supply');await anchor(pages.supply.locator('h1'),'供应后台：本人经营账号')});
 await configure('supply',cfg.suppliers.a);
 const r=await auth('retail',false);await configure('retail',cfg.retail);
 const me=await api(r,'/commerce/api/me');if(mobile&&me.entryUrl!==state.existingStore)throw Error('不是原已登记店铺');state.entryUrl=me.entryUrl;state.merchantId=me.merchant.id;save();
 if(!mobile)await api(r,'/commerce/api/profile',{name:'邻里优选 · 演示店',logo:origin+'/commerce/assets/logo.png',enabled:true});
 const s=pages.supply;await s.reload();await s.locator('.table-wrap').waitFor();
 await scene('supplier-upload','supply','供应链人员：上传商品并登记库存',[
 '填写商品名称、交付类型、数量和供货报价。',
 '商品详情在自己的供应后台填写，回调自动绑定。',
 '上传后先入库，系统返回唯一商品 ID；还要挂牌才能对外供货。'
 ],async p=>{
  if(!state.productId){
   if(state.uploadRequest){const x=await api(p,'/commerce/api/business/supplier/supply/upload',state.uploadRequest);state.productId=x[0].product.id;save()}
   else{await click(p,p.getByRole('button',{name:'＋ 上传商品',exact:true}));await p.locator('[name=name]').pressSequentially(productName,{delay:120});await p.locator('[name=customId]').fill('TICKET-'+run);await p.locator('[name=kind]').selectOption('DIGITAL');await p.locator('[name=quantity]').fill('3');await p.locator('[name=coin]').selectOption('APT');await p.locator('[name=amount]').fill('0.000001');await p.locator('[name=cny]').fill('1.00');await p.locator('[name=description]').fill('数字体验券，仅用于本次功能演示。完成购买后，请到本店“我的订单”领取交付内容。');await hold(p,1800);const x=await post(p,'/supplier/supply/upload',()=>click(p,p.getByRole('button',{name:'上传入库',exact:true})));state.productId=x[0].product.id;save()}
  }await p.reload();const a=await row(p);await anchor(a,'新商品：平台 ID 与初始库存 3')
 });
 await scene('supplier-publish','supply','供应链人员：挂牌，随后按增加量补货',[
 '挂牌后商品进入市场，承销店铺可以选入。',
 '补货填写“增加多少件”，不是覆盖总库存。',
 '这里增加 2 件，原 3 件变为可售 5 件，商品 ID 保持不变。'
 ],async p=>{
  let a=await row(p);
  if(!state.published){const old=await a.elementHandle();await post(p,'/supplier/supply/product-action',()=>click(p,a.getByRole('button',{name:'挂牌',exact:true})));state.published=true;save();await old.waitForElementState('hidden')}
  a=await row(p);if(!state.restocked){await click(p,a.getByRole('button',{name:'补货',exact:true}));await p.locator('[name=delta]').fill('2');await hold(p,1500);await post(p,'/supplier/supply/product-action',()=>click(p,p.getByRole('button',{name:'确认补货',exact:true})));state.restocked=true;save()}
  await p.locator('tbody tr').filter({hasText:state.productId}).getByText('可售 5',{exact:true}).waitFor();await anchor(await row(p),'同一商品：可售库存已增加到 5')
 });
 if(!state.cataloged){await api(r,'/commerce/api/business/retail/join',{id:state.productId});await api(r,'/commerce/api/business/retail/catalog',{productId:state.productId,unitCents:100,enabled:true});state.cataloged=true;save()}
 if(mobile)await scene('consumer-entry','consumer','终端用户：扫码入口打开手机店铺',[
 '机器人展示承销商自己的店铺二维码。','入口来自同一实机二维码，本片采用手机浏览器设备视图录制。','扫码后进入独立店铺，新用户可直接注册。'
 ],async p=>{
 const app=JSON.parse(fs.readFileSync(path.join(home,'.config/hi/market-commerce-dev/robot-entry-20261113/application-public.json')));
 const decoded=require('child_process').execFileSync('swift',[home+'/Documents/Projects/prjHiNinja/hinj-face/tests/device-terminal-applications/decode_qr.swift',home+'/.config/hi/market-commerce-dev/robot-entry-20261113/robot-qr.png'],{encoding:'utf8'}).trim();
 if(decoded!==state.entryUrl||decoded!==app.entryUrl)throw Error('二维码不是原店铺');
 await p.goto(decoded);await p.locator('#login-form').waitFor();await anchor(p.locator('h1'),'扫码入口：同一家店铺的手机登录页');state.qrVerified=true;save()
 });
 await scene('consumer-register','consumer','终端用户：打开店铺，注册自己的账号',[
 '扫码或打开店铺专属链接，在浏览器里使用。',
 '消费者账号属于这家店铺，注册后可浏览商品和查询自己的订单。',
 '演示店铺已完成选品；本片不展开 HiClub 内部操作。'
 ],async()=>{const p=await auth('consumer');await p.locator('article.card').filter({hasText:productName}).getByRole('button',{name:'查看商品',exact:true}).waitFor();await anchor(p.locator('h1'),'终端店铺：邻里优选')});
 await auth('consumer');
 if(mobile){
 await scene('consumer-detail','consumer','终端用户：在手机上查看商品详情',[
 '商品按手机竖屏排列，可上下滑动浏览。','点击“查看商品”，查看本店价格、商品说明和可售数量。','点击“立即购买”进入订单填写页。'
 ],async p=>{
 await click(p,p.locator('article.card').filter({hasText:productName}).getByRole('button',{name:'查看商品',exact:true}));
 await p.locator('#dialog').waitFor({state:'visible'});await anchor(p.locator('#dialog h2').first(),'手机商品详情')
 });
 const p=pages.consumer;if(await p.locator('#dialog').isVisible()){await click(p,p.getByRole('button',{name:'取消',exact:true}));await p.locator('#dialog').waitFor({state:'hidden'})}
 }
 await scene('consumer-checkout','consumer','终端用户：查看详情、填写邮箱并下单',[
 '选择商品后点击“立即购买”，填写数量与接收邮箱。',
 '数字商品填写邮箱；实物商品则填写收件地址。',
 '本 Demo 的人民币支付模拟成功，不会扣除真实法币。'
 ],async p=>{
  if(!state.retailOrderId){
   if(state.checkoutRequest){const x=await api(p,new URL(state.entryUrl).pathname.replace(/\/$/,'')+'/api/checkout',state.checkoutRequest);state.retailOrderId=x.id;save();await p.reload();await tab(p,'我的订单')}
   else{await click(p,p.locator('article.card').filter({hasText:productName}).getByRole('button',{name:'查看商品',exact:true}));await hold(p,1800);await click(p,p.getByRole('button',{name:'立即购买',exact:true}));await p.locator('[name=email]').pressSequentially('demo-buyer@example.com',{delay:70});await hold(p,2000);const x=await post(p,'/api/checkout',()=>click(p,p.getByRole('button',{name:'模拟支付并下单',exact:true})));state.retailOrderId=x.id;save()}
  }else{await tab(p,'我的订单')}
  const a=p.locator('article.order').filter({hasText:state.retailOrderId});await a.waitFor();await anchor(a.locator('.amount'),'本次人民币订单：1.00 元，模拟付款')
 });
 const orders=await api(r,'/commerce/api/business/retail/orders?page=1');let purchase=orders.find(o=>o.id===state.retailOrderId)?.purchases?.[0];if(!purchase)throw Error('找不到原零售单对应的采购');
 if(purchase.line.product.id!==state.productId||purchase.line.quantity!=='1'||purchase.line.total.amount!=='0.000001'||purchase.line.total.coin.name!=='APT'||purchase.buyer.did!==cfg.retail.stall||purchase.supplier.did!==cfg.suppliers.a.stall)throw Error('真实采购前原单核对失败');
 state.purchaseId=purchase.id;save();
 if(!state.confirmed){if(purchase.status==='PRODUCT_PURCHASE_STATUS_APPROVAL')await api(r,'/commerce/api/business/retail/action',{id:state.retailOrderId,action:'confirm'});state.confirmed=true;save()}
 await scene('supplier-orders','supply','供应链人员：查看已认款的交付订单',[
 '店铺运营确认采购后，机器人之间完成真实代币结算。',
 '供应后台收到已认款的原订单，才开始交付。',
 '这里只操作供应后台；机器人内部确认与结算界面不展开。'
 ],async p=>{
  await tab(p,'交付订单');const a=p.locator('article.order').filter({hasText:productName});
  for(let i=0;i<40&&!await a.count();i++){await hold(p,1500);await click(p,p.getByRole('button',{name:'刷新状态',exact:true}))}
  await a.waitFor({timeout:10000});await hold(p,1200);await anchor(a,'原订单已认款，等待供应人员交付')
 });
 await scene('supplier-deliver','supply','供应链人员：填写并投递数字商品',[
 '打开该订单，填写本次实际交付内容，确认交付。',
 '内容投递到这笔订单的受保护收件箱。',
 '本 Demo 不发送外部邮件，消费者从自己的订单领取。'
 ],async p=>{
  const a=p.locator('article.order').filter({hasText:productName});await a.waitFor();
  if(!state.delivered){await click(p,a.getByRole('button',{name:'投递数字商品',exact:true}));state.deliveryContent='数字体验券（功能演示）\n订单专属凭证：'+state.retailOrderId+'\n仅用于演示，请勿作为实际商业权益使用。';save();await p.locator('[name=content]').pressSequentially(state.deliveryContent,{delay:45});await hold(p,2000);await post(p,'/supplier/supply/delivery',()=>click(p,p.getByRole('button',{name:'确认交付',exact:true})));state.delivered=true;save()}
  await hold(p,1500);await anchor(a,'数字商品已交付到原订单')
 });
 await scene('consumer-receive','consumer','终端用户：查单并领取自己的数字商品',[
 '回到原店铺，进入“我的订单”查看最新进度。',
 '订单完成后，点击领取按钮下载交付文件。',
 '需要稍后领取时，重新登录原账号，订单与交付内容仍在。'
 ],async p=>{
  await tab(p,'我的订单');const a=p.locator('article.order').filter({hasText:state.retailOrderId});
  for(let i=0;i<25&&!await a.locator('.digital-inbox').count();i++){await hold(p,1200);await p.reload();await tab(p,'我的订单')}
  await a.locator('.digital-inbox').waitFor();await a.scrollIntoViewIfNeeded();const download=p.waitForEvent('download');await click(p,a.locator('.digital-inbox'));const d=await download;await d.saveAs(path.join(dir,'delivery.txt'));if(fs.readFileSync(path.join(dir,'delivery.txt'),'utf8')!==state.deliveryContent)throw Error('领取内容与原供应交付不一致');state.downloadVerified=true;save();await anchor(a.locator('.digital-inbox'),'从这笔订单领取：内容已核对一致')
 });
 await scene('consumer-history','consumer','终端用户：再次登录，历史订单继续保留',[
 '退出后重新登录同一个店铺账号。',
 '在“我的订单”仍能找到原单和已交付内容。',
 '完成：供应人员供货交付，终端用户购买并领取。'
 ],async p=>{
  await click(p,p.getByRole('button',{name:'退出登录',exact:true}));await p.locator('#login-form').waitFor();await auth('consumer');await tab(p,'我的订单');const a=p.locator('article.order').filter({hasText:state.retailOrderId});await a.locator('.digital-inbox').waitFor();state.historyVerified=true;save();await a.locator('.digital-inbox').scrollIntoViewIfNeeded();await anchor(a.locator('.digital-inbox'),'重新登录后仍可领取原单')
 });
 const finalOrders=await api(r,'/commerce/api/business/retail/orders?page=1');const retail=finalOrders.find(o=>o.id===state.retailOrderId);purchase=retail?.purchases?.[0];if(purchase?.status!=='PRODUCT_PURCHASE_STATUS_COMPLETE'||purchase?.payment?.status!=='SETTLEMENT_PAYMENT_STATUS_PAID'||!purchase.payment.txHash)throw Error('原市场订单尚未完成/认款');
 const products=await supplierProducts(s),product=products.find(x=>x.item?.product?.id===state.productId);if(!product||product.item.stock.available!=='4'||product.item.stock.shipped!=='1')throw Error('交付后原库存不匹配');
 const proof={passed:true,env:'dev',version:'v0.1.2',run,mode:mobile?'mobile-consumer':'user-facing',mobileViewport:mobile?[430,860]:null,physicalPhone:false,qrVerified:state.qrVerified===true,supplierAccount:state.accounts.supply.login,consumerAccount:state.accounts.consumer.login,productId:state.productId,retailOrderId:state.retailOrderId,purchaseOrderId:state.purchaseId,txHash:purchase.payment.txHash,amount:'0.000001',coin:'APT',fiatSimulated:true,tokenPaymentReal:true,digitalDownloaded:state.downloadVerified,historyAfterRelogin:state.historyVerified,stock:product.item.stock,entryUrl:state.entryUrl,sceneCount:state.scenes.length,noHiClubInternalScreen:true};
 if(errors.length)throw Error(errors.join(';'));state.complete=true;save();fs.writeFileSync(path.join(dir,'proof-public.json'),JSON.stringify(proof,null,2),{mode:0o600});fs.writeFileSync(path.join(dir,'state-public.json'),JSON.stringify({env:'dev',version:'v0.1.2',mode:mobile?'mobile-consumer':'user-facing'},null,2),{mode:0o600});console.log(JSON.stringify(proof));
}finally{await closePages();if(browser)await browser.close()}})().catch(e=>{state.error=e.message;save();console.error(e.stack);process.exitCode=1});
