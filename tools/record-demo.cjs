// Mac mini headed Chromium recording of one real, bounded development purchase.
// Credentials are read locally, authenticated before capture, and never printed.
const fs=require('fs'),path=require('path'),os=require('os'),https=require('https'),crypto=require('crypto');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const root=path.join(os.homedir(),'.config/hi/product-market-demo');
const cfg=JSON.parse(fs.readFileSync(path.join(root,'config.json')));
const run=process.env.DEMO_RECORD_RUN;
if(!/^\d{8}-\d{6}$/.test(run||'')||process.env.DEMO_RECORD_CONFIRM!=='1')throw Error('需要固定DEMO_RECORD_RUN及明确DEMO_RECORD_CONFIRM=1');
const dir=path.join(root,'recordings',run);fs.mkdirSync(dir,{recursive:true,mode:0o700});
const stateFile=path.join(dir,'state.json');
const state=fs.existsSync(stateFile)?JSON.parse(fs.readFileSync(stateFile)):{run,uploadUUID:crypto.randomUUID(),checkoutUUID:crypto.randomUUID(),name:'闭环录屏·数字凭证 '+run.slice(-6)};
const save=()=>fs.writeFileSync(stateFile,JSON.stringify(state,null,2),{mode:0o600});
save();
const origin='https://product-supplier.hi.lan',base=origin+'/demo';
const ca=fs.readFileSync(path.join(__dirname,'../certs/hi-lan-ca.crt'));
const privateCookies={};
function request(p,body,cookie=''){
 return new Promise((resolve,reject)=>{
  const content=body===undefined?null:Buffer.from(JSON.stringify(body));
  const req=https.request(base+'/api'+p,{method:content?'POST':'GET',ca,headers:{...(content?{'Content-Type':'application/json','Content-Length':content.length}:{}),...(cookie?{Cookie:cookie}:{})}},res=>{
   let b='';res.setEncoding('utf8');res.on('data',s=>b+=s);res.on('end',()=>{try{const data=JSON.parse(b);if(res.statusCode!==200||data.error)throw Error(data.error||'请求未完成');resolve({data,cookies:res.headers['set-cookie']||[]})}catch(e){reject(e)}});
  });req.on('error',reject);req.setTimeout(30000,()=>req.destroy(Error('API请求超时')));if(content)req.write(content);req.end();
 });
}
let browser,context,page,t0;
const stages=[],errors=[];
const now=()=>Number(process.hrtime.bigint()-t0)/1e9;
function stage(text){stages.push({at:now(),text});console.log(text);fs.writeFileSync(path.join(dir,'stages.json'),JSON.stringify(stages,null,2),{mode:0o600})}
const hold=ms=>page.waitForTimeout(ms||2400);
async function click(locator){await locator.scrollIntoViewIfNeeded();const box=await locator.boundingBox();if(box)await page.mouse.move(box.x+box.width*.5,box.y+box.height*.5,{steps:14});await hold(400);await locator.click()}
async function postResponse(suffix,action){
 const pending=page.waitForResponse(r=>r.url()===base+'/api'+suffix&&r.request().method()==='POST');
 await action();const response=await pending;const data=await response.json();if(data.error)throw Error(data.error);return data;
}
async function go(p){await page.goto(base+p);await page.waitForLoadState('networkidle');await hold(1300)}
async function tab(name){await click(page.getByRole('button',{name,exact:true}));await page.locator('.tabs button.active').filter({hasText:name}).waitFor();await hold(1200)}
function srtTime(s){const ms=Math.round(s*1000);return String(Math.floor(ms/3600000)).padStart(2,'0')+':'+String(Math.floor(ms/60000)%60).padStart(2,'0')+':'+String(Math.floor(ms/1000)%60).padStart(2,'0')+','+String(ms%1000).padStart(3,'0')}
(async()=>{
 // Login uses the ordinary demo account API, before the recorded page exists.
 for(const role of ['retail','supplier:b']){
  const c=role==='retail'?cfg.retail:cfg.suppliers.b;
  const result=await request('/login',{role,username:c.username,password:c.password});
  privateCookies[role]=result.cookies.map(c=>c.split(';')[0]).join('; ');
 }
 browser=await chromium.launch({headless:false,executablePath:process.env.CHROMIUM_PATH,ignoreDefaultArgs:['--hide-scrollbars'],args:['--window-size=1360,1000','--window-position=0,25'],slowMo:90});
 context=await browser.newContext({...((fs.existsSync(path.join(dir,'consumer-state.json')))?{storageState:path.join(dir,'consumer-state.json')}:{}),viewport:{width:1280,height:900},recordVideo:{dir,size:{width:1280,height:900}},acceptDownloads:true});
 for(const value of Object.values(privateCookies)){
  for(const part of value.split('; ')){const i=part.indexOf('=');if(i>0)await context.addCookies([{name:part.slice(0,i),value:part.slice(i+1),domain:'product-supplier.hi.lan',path:'/demo',httpOnly:true,secure:true,sameSite:'Strict'}])}
 }
 await context.addInitScript(({u,c})=>{if(location.origin==='https://product-supplier.hi.lan'){sessionStorage.setItem('demo-upload-b',u);sessionStorage.setItem('demo-checkout',c)}},{u:state.uploadUUID,c:state.checkoutUUID});
 page=await context.newPage();t0=process.hrtime.bigint();
 page.on('pageerror',e=>errors.push(e.message));
 page.on('dialog',async d=>{if(d.type()==='confirm')await d.accept();else await d.dismiss()});
 stage('全链路演示：d上传 → c挂牌 → b选品 → a下单 → 代币结算 → d交付 → a领取');
 await go('/');await hold(2500);
 stage('供应链 d：上传数字商品到供货机器人 c；供货3件，单价0.000001 APT');
 await go('/supplier/b');
 if(!state.productId){
  await click(page.getByRole('button',{name:'＋ 上传商品',exact:true}));
  const d=page.getByRole('dialog');await d.locator('[name=name]').pressSequentially(state.name,{delay:45});
  await d.locator('[name=customId]').fill('000-VIDEO-'+run);
  await d.locator('[name=kind]').selectOption('DIGITAL');
  await d.locator('[name=quantity]').fill('3');
  await d.locator('[name=description]').fill('本件用于消费者到供应链的完整录屏演示。付款认款后生成数字兑换凭证，保存到Demo收件箱。');
  await d.locator('[name=coin]').selectOption('APT');
  await d.locator('[name=supply]').fill('0.30');
  await hold(3000);
  const created=await postResponse('/supplier/b/upload',()=>click(page.getByRole('button',{name:'上传入库',exact:true})));
  state.productId=created[0].product.id;save();await d.waitFor({state:'hidden'});
 }
 let productRow=page.locator('tbody tr').filter({hasText:state.productId});await productRow.waitFor();await hold(3000);
 stage('供货机器人 c：商品先入库，再挂牌到HiClub市场；平台生成唯一商品ID');
 await postResponse('/supplier/b/product-action',()=>click(productRow.getByRole('button',{name:'挂牌',exact:true})));await hold(3500);
 stage('承销机器人 b：在市场找货、加盟，设置消费者零售价0.99元');
 await go('/retail');
 await page.locator('#search').pressSequentially(state.name,{delay:45});
 await click(page.getByRole('button',{name:'搜索',exact:true}));
 productRow=page.locator('tbody tr').filter({hasText:state.productId});await productRow.waitFor();await hold(2500);
 await click(productRow.getByRole('button',{name:'加盟并选入零售店',exact:true}));
 await page.getByRole('dialog').locator('[name=price]').fill('0.99');await hold(2500);
 await postResponse('/retail/catalog',()=>click(page.getByRole('button',{name:'保存',exact:true})));await page.getByRole('dialog').waitFor({state:'hidden'});
 await tab('零售在售');await hold(2000);
 stage('消费者 a：从零售店购买1件，填写邮箱；人民币0.99元模拟支付成功');
 await go('/shop');
 const card=page.locator('.card').filter({hasText:state.name});await card.waitFor();await hold(2500);
 await click(card.getByRole('button',{name:'查看商品',exact:true}));await hold(3000);
 await click(page.getByRole('button',{name:'立即购买',exact:true}));
 await page.getByRole('dialog').locator('[name=email]').pressSequentially('record-demo@example.com',{delay:55});await hold(3000);
 if(!state.retailOrderId){
  const order=await postResponse('/shop/checkout',()=>click(page.getByRole('button',{name:'模拟支付并下单',exact:true})));state.retailOrderId=order.id;save();const resumed=await context.storageState();resumed.cookies=resumed.cookies.filter(c=>c.name==='market_demo_consumer');fs.writeFileSync(path.join(dir,'consumer-state.json'),JSON.stringify(resumed),{mode:0o600});
 }else{
  await click(page.getByRole('button',{name:'取消',exact:true}));await tab('我的订单');
 }
 await page.locator('.tabs button.active').filter({hasText:'我的订单'}).waitFor();await page.locator('.order').filter({hasText:state.retailOrderId}).waitFor();await hold(4000);
 stage('承销机器人 b：确认原采购单，真实支付0.000001 APT给供货机器人 c');
 await go('/retail');await tab('零售与采购订单');
 let orderRow=page.locator('.order').filter({hasText:state.retailOrderId});await orderRow.waitFor();await orderRow.scrollIntoViewIfNeeded();await hold(3500);
 let original=(await request('/retail/orders',undefined,privateCookies.retail)).data.find(o=>o.id===state.retailOrderId);
 if(!original||original.purchases.length!==1)throw Error('原采购单数量不匹配');
 let purchase=original.purchases[0];
 if(purchase.line.product.id!==state.productId||purchase.line.quantity!=='1'||purchase.line.total.amount!=='0.000001'||purchase.line.total.coin.name!=='APT'||purchase.buyer.did!==cfg.retail.stall||purchase.supplier.did!==cfg.suppliers.b.stall)throw Error('真实付款前的原单核对不通过');
 state.purchaseOrderId=purchase.id;save();
 if(purchase.status==='PRODUCT_PURCHASE_STATUS_APPROVAL'){
  await postResponse('/retail/action',()=>click(orderRow.getByRole('button',{name:'确认采购 · 真实付币',exact:true})));
  state.confirmed=true;save();
 }
 await hold(2000);
 stage('等待机器人钱包付款与HiDID链上认款，期间保持原订单，不重复采购');
 const deadline=Date.now()+180000;
 while(Date.now()<deadline){
  original=(await request('/retail/orders',undefined,privateCookies.retail)).data.find(o=>o.id===state.retailOrderId);purchase=original.purchases[0];
  if(['PRODUCT_PURCHASE_STATUS_FULFILLMENT','PRODUCT_PURCHASE_STATUS_COMPLETE'].includes(purchase.status))break;
  if(['PRODUCT_PURCHASE_STATUS_REVIEW','PRODUCT_PURCHASE_STATUS_CANCELLED'].includes(purchase.status))throw Error('采购进入需人工处理状态: '+purchase.status);
  await hold(4000);await click(page.getByRole('button',{name:'刷新',exact:true}));
 }
 if(!purchase.payment?.txHash||!['PRODUCT_PURCHASE_STATUS_FULFILLMENT','PRODUCT_PURCHASE_STATUS_COMPLETE'].includes(purchase.status))throw Error('原付款尚未确认，停止，不重新付款');
 state.payment=purchase.payment;save();
 await click(page.getByRole('button',{name:'刷新',exact:true}));
 await page.locator('.order').filter({hasText:state.retailOrderId}).getByText('供应链待交付',{exact:true}).waitFor();await hold(4000);
 stage('供应链 d：收到已认款订单和收件邮箱，登记独立的模拟供货结算0.30元');
 await go('/supplier/b');await tab('交付订单');
 orderRow=page.locator('.order').filter({hasText:state.purchaseOrderId});
 await orderRow.waitFor();await orderRow.scrollIntoViewIfNeeded();await hold(4000);
 await tab('模拟法币账');await page.locator('tbody tr').filter({hasText:state.purchaseOrderId}).waitFor();await hold(4000);
 stage('供应链 d：投递实际生成的数字凭证到Demo收件箱；未发送外部邮件');
 await tab('交付订单');orderRow=page.locator('.order').filter({hasText:state.purchaseOrderId});
 if(await orderRow.getByRole('button',{name:'投递演示数字商品',exact:true}).count()){
  await postResponse('/supplier/b/deliver',()=>click(orderRow.getByRole('button',{name:'投递演示数字商品',exact:true})));
 }
 state.delivered=true;save();await hold(3000);
 stage('消费者 a：原订单显示已完成，点击领取演示数字商品');
 await go('/shop');await tab('我的订单');orderRow=page.locator('.order').filter({hasText:state.retailOrderId});
 await orderRow.getByText('已完成',{exact:true}).first().waitFor();await hold(4000);
 const waiting=page.waitForEvent('download');
 await click(orderRow.getByRole('link',{name:'↓ 领取演示数字商品（Demo收件箱）',exact:true}));
 const download=await waiting,artifact=path.join(dir,'demo-delivery.txt');await download.saveAs(artifact);
 const content=fs.readFileSync(artifact,'utf8');if(!content.includes(state.purchaseOrderId)||!content.includes('演示兑换码'))throw Error('领取内容不是本次采购的交付物');
 state.artifactSHA256=crypto.createHash('sha256').update(content).digest('hex');save();
 stage('已领取本单实际数字凭证：终端零售、机器人采购、供应链交付闭环完成');
 await page.goto('file://'+artifact);await hold(6000);
 await go('/shop');await tab('我的订单');await hold(4000);
 if(errors.length)throw Error(errors.join(';'));
 const end=now();stages.push({at:end,text:''});
 const captions=stages.slice(0,-1).map((s,i)=>(i+1)+'\n'+srtTime(s.at)+' --> '+srtTime(stages[i+1].at)+'\n'+s.text+'\n').join('\n');
 fs.writeFileSync(path.join(dir,'chapters.srt'),captions,{mode:0o600});
 fs.writeFileSync(path.join(dir,'stages.json'),JSON.stringify(stages,null,2),{mode:0o600});
 const storage=await context.storageState();storage.cookies=storage.cookies.filter(c=>c.name==='market_demo_consumer');fs.writeFileSync(path.join(dir,'consumer-state.json'),JSON.stringify(storage),{mode:0o600});
 const video=page.video();await context.close();context=null;
 state.rawVideo=path.basename(await video.path());state.duration=end;state.complete=true;save();
 console.log('COMPLETE',JSON.stringify({run,retailOrderId:state.retailOrderId,purchaseOrderId:state.purchaseOrderId,hash:state.payment.txHash,duration:end,video:state.rawVideo}));
})().catch(async e=>{
 console.error('RECORDING STOPPED:',e.message.split('Call log:')[0]);state.error=e.message.split('Call log:')[0];save();process.exitCode=1;
 if(page)try{await page.screenshot({path:path.join(dir,'failure.png')})}catch{}
}).finally(async()=>{
 if(context)await context.close();
 if(browser)await browser.close();
 for(const [role,cookie]of Object.entries(privateCookies))try{await request('/logout',{role},cookie)}catch{}
});
