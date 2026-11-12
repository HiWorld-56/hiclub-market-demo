// Actual Mac mini browser scenes for a 1920x1080 role-directed explanation.
// No business UI is replaced: explanation graphics are composed from captured pages afterward.
const fs=require('fs'),path=require('path'),os=require('os'),https=require('https'),crypto=require('crypto');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const root=path.join(os.homedir(),'.config/hi/product-market-demo'),cfg=JSON.parse(fs.readFileSync(path.join(root,'config.json')));
const run=process.env.DEMO_RECORD_RUN;if(!/^\d{8}-\d{6}$/.test(run||'')||process.env.DEMO_RECORD_CONFIRM!=='1')throw Error('需要固定运行ID与明确的最小金额采购确认');
const dir=path.join(root,'recordings-1080p',run);fs.mkdirSync(dir,{recursive:true,mode:0o700});
const stateFile=path.join(dir,'state.json'),state=fs.existsSync(stateFile)?JSON.parse(fs.readFileSync(stateFile)):{run,uploadUUID:crypto.randomUUID(),checkoutUUID:crypto.randomUUID(),name:'分环节演示·数字凭证 '+run.slice(-4)};
if(state.complete)throw Error('该录制已完成，不重新执行交易');
const save=()=>fs.writeFileSync(stateFile,JSON.stringify(state,null,2),{mode:0o600});save();
const base='https://product-supplier.hi.lan/demo',ca=fs.readFileSync(path.join(__dirname,'../certs/hi-lan-ca.crt'));
const cookies={},scenes=fs.existsSync(path.join(dir,'scenes.json'))?JSON.parse(fs.readFileSync(path.join(dir,'scenes.json'))):[];let browser,context,page,active;
 delete state.error;save();
function req(url,body,headers={}){
 return new Promise((resolve,reject)=>{const data=body===undefined?null:Buffer.from(JSON.stringify(body));const r=https.request(url,{method:data?'POST':'GET',ca,headers:{...(data?{'Content-Type':'application/json','Content-Length':data.length}:{}),...headers}},res=>{let s='';res.setEncoding('utf8');res.on('data',x=>s+=x);res.on('end',()=>{try{const x=JSON.parse(s);if(res.statusCode!==200||x.error||x.code)throw Error(x.error||x.message||'接口未完成');resolve({data:x.data===undefined?x:x.data,cookies:res.headers['set-cookie']||[]})}catch(e){reject(e)}})});r.setTimeout(30000,()=>r.destroy(Error('请求超时')));r.on('error',reject);if(data)r.write(data);r.end()});
}
const api=(p,body,role)=>req(base+'/api'+p,body,role?{Cookie:cookies[role]}:{});
const hold=ms=>page.waitForTimeout(ms||1800);
async function click(loc){
 for(let attempt=0;attempt<4;attempt++){
  try{await loc.waitFor({state:'visible'});await loc.scrollIntoViewIfNeeded();const b=await loc.boundingBox();if(b)await page.mouse.move(b.x+b.width/2,b.y+b.height/2,{steps:12});await loc.click();return}
  catch(e){if(attempt===3||!e.message.includes('not attached'))throw e;await hold(200)}
 }
}
async function post(p,action,isClub=false){const url=isClub?'https://hiclub.hi.lan/api/v1/'+p:base+'/api'+p;const pending=page.waitForResponse(r=>{const u=new URL(r.url()),expected=new URL(url);return u.pathname===expected.pathname&&r.request().method()==='POST'&&(isClub?['hiclub.hi.lan','hiclub-http-api.hi.lan'].includes(u.hostname):u.hostname===expected.hostname)});await action();const x=await (await pending).json();if(x.error||x.code)throw Error(x.error||x.message);return x.data===undefined?x:x.data}
async function tab(name){await click(page.getByRole('button',{name,exact:true}));await page.locator('.tabs button.active').filter({hasText:name}).waitFor();await hold()}
async function start(role,link,title,body,url,options={}){
 if(page)throw Error('上一段尚未结束');
 active={index:scenes.length+1,role,link,title,body,pauseSeconds:options.pauseSeconds||10,anchors:[]};
 console.log('SCENE',active.index,role,link,title);
 page=await context.newPage();page.on('dialog',d=>d.type()==='confirm'?d.accept():d.dismiss());
 page.on('pageerror',e=>{state.browserError=e.message;save()});
 await page.goto(url.startsWith('https:')||url.startsWith('file:')?url:base+url);
 await page.waitForLoadState('networkidle');await hold(1200);
}
async function anchor(loc,label){const b=await loc.boundingBox();if(b)active.anchors.push({...b,label})}
async function textAnchor(loc,text,label){
 const b=await loc.evaluate((el,needle)=>{const w=document.createTreeWalker(el,NodeFilter.SHOW_TEXT);let n;while(n=w.nextNode()){const i=n.nodeValue.indexOf(needle);if(i>=0){const r=document.createRange();r.setStart(n,i);r.setEnd(n,i+needle.length);const b=r.getBoundingClientRect();return {x:b.x,y:b.y,width:b.width,height:b.height}}}return null},text);
 if(b)active.anchors.push({...b,label});
}
async function finish(){
 await hold(1800);
 active.freeze=String(active.index).padStart(2,'0')+'-freeze.png';await page.screenshot({path:path.join(dir,active.freeze)});
 const v=page.video();await page.close();page=null;active.raw=path.basename(await v.path());scenes.push(active);
 fs.writeFileSync(path.join(dir,'scenes.json'),JSON.stringify(scenes,null,2),{mode:0o600});active=null;
}
async function purchase(){
 const all=(await api('/retail/orders',undefined,'retail')).data;
 const o=all.find(o=>o.id===state.retailOrderId);if(!o||o.purchases.length!==1)throw Error('原采购单数量不匹配');return o.purchases[0];
}
(async()=>{
 const agents=(await req(cfg.marketUrl+'/api/v1/agent/list',{agents:[],pagination:{page:1,limit:50}},{'Grpc-Metadata-ApiKey':cfg.retail.apiKey})).data.agents;
 const b=agents.find(a=>a.base.did===cfg.retail.stall)?.base,c=agents.find(a=>a.base.did===cfg.suppliers.b.stall)?.base;
 if(!b||!c)throw Error('当前用户不再持有录制用b/c');
 state.roles={b,c};save();
 for(const role of ['retail','supplier:b']){const a=role==='retail'?cfg.retail:cfg.suppliers.b;const r=await api('/login',{role,username:a.username,password:a.password});cookies[role]=r.cookies.map(c=>c.split(';')[0]).join('; ')}
 const owner=JSON.parse(fs.readFileSync(path.join(os.homedir(),'.config/hi/product-market-dev/owner.json'))),claims=JSON.parse(Buffer.from(owner.token.token.split('.')[1],'base64url'));
 const club={did:owner.did,token:owner.token.token,refreshToken:owner.token.refreshToken,fingerprint:(claims.jti||'').split('@').at(-1)};
 browser=await chromium.launch({headless:false,executablePath:process.env.CHROMIUM_PATH,ignoreDefaultArgs:['--hide-scrollbars'],args:['--window-size=1500,1000'],slowMo:100});
 context=await browser.newContext({viewport:{width:1440,height:900},recordVideo:{dir,size:{width:1440,height:900}},acceptDownloads:true,...(fs.existsSync(path.join(dir,'consumer-state.json'))?{storageState:path.join(dir,'consumer-state.json')}:{})});
 for(const value of Object.values(cookies))for(const part of value.split('; ')){const i=part.indexOf('=');await context.addCookies([{name:part.slice(0,i),value:part.slice(i+1),domain:'product-supplier.hi.lan',path:'/demo',secure:true,httpOnly:true,sameSite:'Strict'}])}
 await context.addInitScript(({club,u,c})=>{if(location.origin==='https://hiclub.hi.lan')localStorage.setItem('hiClubInfo',JSON.stringify(JSON.stringify(club)));if(location.origin==='https://product-supplier.hi.lan'){sessionStorage.setItem('demo-upload-b',u);sessionStorage.setItem('demo-checkout',c)}},{club,u:state.uploadUUID,c:state.checkoutUUID});

 let row;
 if(!scenes.some(s=>s.index===1)){
 await start('d',3,'d 把商品交给 c 经营',[
  '当前是供应链 d 自己的后台。',
  '商品上传到 c「'+c.name+'」的商品库，',
  '并非上传给承销机器人 b。',
  '库存 3 件；采购单价 0.000001 APT。'
 ],'/supplier/b');
 if(!state.productId){
  await click(page.getByRole('button',{name:'＋ 上传商品',exact:true}));const d=page.getByRole('dialog');
  await d.locator('[name=name]').pressSequentially(state.name,{delay:40});await d.locator('[name=customId]').fill('000-HD-'+run);await d.locator('[name=kind]').selectOption('DIGITAL');await d.locator('[name=quantity]').fill('3');await d.locator('[name=coin]').selectOption('APT');await d.locator('[name=supply]').fill('0.30');await d.locator('[name=description]').fill('按a、b、c、d三个环节演示。数字凭证放入Demo收件箱，不发送外部邮件。');
  await hold(2400);const x=await post('/supplier/b/upload',()=>click(page.getByRole('button',{name:'上传入库',exact:true})));state.productId=x[0].product.id;save();await d.waitFor({state:'hidden'});
 }
 row=page.locator('tbody tr').filter({hasText:state.productId});await row.waitFor();await anchor(page.locator('h1'),'d：供应链自己的后台');await finish();
 }

 if(!scenes.some(s=>s.index===2)){
 await start('c',3,'c 的商品库：确认入库并挂牌',[
  '切换到 HiClub 中 c 的商品库。',
  '右上机器人ID、摊主名称都指向 c。',
  'c 是实际供货与收币的机器人。',
  '点击上架后，b 才能在市场选到此货。'
 ],'https://hiclub.hi.lan/#/robot/products/'+cfg.suppliers.b.stall+'/robot');
 row=page.locator('.el-table__body tr').filter({hasText:state.productId});await row.waitFor();
 await post('product_market/publish',()=>click(row.getByRole('button',{name:'上架',exact:true})),true);
 await anchor(page.locator('.tab_right'),'c：本页机器人ID');await anchor(row.locator('td').nth(3),'c：供货摊主 '+c.name);await finish();
 }

 await start('b',2,'b 从 c 找货并加入零售店',[
  '当前由经营者管理机器人 b「'+b.name+'」。',
  'b 加盟的是 c 的这件商品。',
  '此时仅选品，还没有采购或付代币。',
  '本店对 a 的零售价另设为 0.99 元。'
 ],'/retail');
 await page.locator('#search').fill(state.name);await click(page.getByRole('button',{name:'搜索',exact:true}));
 row=page.locator('tbody tr').filter({hasText:state.productId});await row.waitFor();await click(row.getByRole('button',{name:'加盟并选入零售店',exact:true}));await page.getByRole('dialog').locator('[name=price]').fill('0.99');await post('/retail/catalog',()=>click(page.getByRole('button',{name:'保存',exact:true})));await page.getByRole('dialog').waitFor({state:'hidden'});await tab('零售在售');
 await anchor(page.locator('h1'),'b：承销经营入口');await finish();

 await start('a',1,'① a 向 b 下零售订单',[
  '这一段是消费者 a 与承销方 b 的买卖。',
  'a 支付 0.99 元人民币：演示模拟成功。',
  'a 不直接向 c 付代币，也不需要机器人。',
  '此刻 b→c 的采购仍待确认。'
 ],'/shop',{pauseSeconds:12});
 const card=page.locator('.card').filter({hasText:state.name});await card.waitFor();await click(card.getByRole('button',{name:'查看商品',exact:true}));await hold(1800);await click(page.getByRole('button',{name:'立即购买',exact:true}));await page.getByRole('dialog').locator('[name=email]').pressSequentially('hd-demo@example.com',{delay:50});await hold(2000);
 if(!state.retailOrderId){const x=await post('/shop/checkout',()=>click(page.getByRole('button',{name:'模拟支付并下单',exact:true})));state.retailOrderId=x.id;save();const s=await context.storageState();s.cookies=s.cookies.filter(c=>c.name==='market_demo_consumer');fs.writeFileSync(path.join(dir,'consumer-state.json'),JSON.stringify(s),{mode:0o600})}else{await click(page.getByRole('button',{name:'取消',exact:true}));await tab('我的订单')}
 await page.locator('.order').filter({hasText:state.retailOrderId}).waitFor();await anchor(page.locator('.order .amount'),'① a→b：模拟人民币 0.99 元');await finish();

 await start('b',1,'① b 收到 a 的零售订单',[
  '这张零售单归零售渠道管理。',
  'b 同时获得一张待确认的采购单。',
  '零售收款成功不代表采购已付款。',
  '接下来才进入机器人之间的环节②。'
 ],'/retail');
 await tab('零售与采购订单');row=page.locator('.order').filter({hasText:state.retailOrderId});await row.waitFor();await row.scrollIntoViewIfNeeded();
 await anchor(row.locator('.amount'),'① a 支付给 b 的人民币');await finish();

 let p=await purchase();
 if(p.line.product.id!==state.productId||p.line.quantity!=='1'||p.line.total.amount!=='0.000001'||p.line.total.coin.name!=='APT'||p.buyer.did!==b.did||p.supplier.did!==c.did)throw Error('真实付款前，原订单核对失败');
 state.purchaseOrderId=p.id;save();
 await start('b',2,'② b 向 c 真实支付采购代币',[
  'HiClub 原采购单：买方 b「'+b.name+'」。',
  '供货方 c「'+c.name+'」是本笔收款方。',
  '本次真实采购 0.000001 APT。',
  '这与 a→b 的模拟人民币收款是两笔账。'
 ],'https://hiclub.hi.lan/#/products/orders?order='+p.id,{pauseSeconds:12});
 let dialog=page.getByRole('dialog',{name:'订单与交易记录',exact:true});await dialog.waitFor();
 if(p.status==='PRODUCT_PURCHASE_STATUS_APPROVAL'){
  await click(dialog.getByRole('button',{name:'确认订单',exact:true}));
  const box=page.locator('.el-message-box');await box.waitFor();await hold(2000);
  await post('product_trade/confirm',()=>click(box.locator('button.el-button--primary')),true);state.confirmed=true;save();
 }
 const limit=Date.now()+180000;
 while(Date.now()<limit){p=await purchase();if(p.status==='PRODUCT_PURCHASE_STATUS_FULFILLMENT'||p.status==='PRODUCT_PURCHASE_STATUS_COMPLETE')break;if(p.status==='PRODUCT_PURCHASE_STATUS_REVIEW')throw Error('付款需核对，停止不重签');await hold(3500)}
 if(!p.payment?.txHash)throw Error('本次原付款尚未认款，停止不重新付款');
 state.payment=p.payment;save();
 await click(dialog.getByRole('button',{name:'刷新订单状态',exact:true}));await dialog.getByText('已认款',{exact:true}).first().waitFor();await textAnchor(dialog,'买方：'+b.name,'b：实际付款买方');await textAnchor(dialog,'供货方：'+c.name,'c：实际收款供货方');await finish();

 await start('c',2,'② c 的供货记录：确认收到代币',[
  '这里仍是同一张 HiClub 采购单。',
  'c「'+c.name+'」是供货方，不是供应链后台。',
  '已认款及链上交易来自原结算记录。',
  '认款后才开始 c→d 的履约环节③。'
 ],'https://hiclub.hi.lan/#/products/orders?order='+state.purchaseOrderId,{pauseSeconds:12});
 dialog=page.getByRole('dialog',{name:'订单与交易记录',exact:true});await dialog.waitFor();
 await textAnchor(dialog,'供货方：'+c.name,'c：机器人供货方');await textAnchor(dialog,'已认款','② c 已认款');await finish();

 await start('d',3,'③ 供应链 d 接收履约任务',[
  '市场认款后，按商品回调通知 d。',
  'd 看到原采购单、商品及收件邮箱。',
  'c↔d 外部法币结算 0.30 元：模拟成功。',
  '此处没有新增 c→d 的代币付款。'
 ],'/supplier/b',{pauseSeconds:12});
 await tab('交付订单');row=page.locator('.order').filter({hasText:state.purchaseOrderId});await row.waitFor();await row.scrollIntoViewIfNeeded();await hold(2200);await tab('模拟法币账');row=page.locator('tbody tr').filter({hasText:state.purchaseOrderId});await row.waitFor();await anchor(row,'③ c↔d：模拟供货结算 0.30 元');await finish();

 await start('d',3,'③ d 执行数字商品交付',[
  '实际交付由供应链 d 执行。',
  '本 Demo 生成一份本单数字凭证。',
  '凭证投递到 Demo 收件箱。',
  '没有发送外部邮件。'
 ],'/supplier/b');
 await tab('交付订单');row=page.locator('.order').filter({hasText:state.purchaseOrderId});await row.waitFor();
 if(await row.getByRole('button',{name:'投递演示数字商品',exact:true}).count())await post('/supplier/b/deliver',()=>click(row.getByRole('button',{name:'投递演示数字商品',exact:true})));
 state.delivered=true;save();await anchor(row,'d：本单实际交付结果');await finish();

 await start('a',1,'① 回到 a：订单完成并领取商品',[
  '回到最初下单的消费者 a。',
  '同一零售单已完成，a 可领取数字凭证。',
  '这证明交付结果已回到终端。',
  '①零售、②采购、③履约全部闭环。'
 ],'/shop',{pauseSeconds:12});
 await tab('我的订单');row=page.locator('.order').filter({hasText:state.retailOrderId});await row.getByText('已完成',{exact:true}).first().waitFor();await anchor(row.getByRole('link',{name:'↓ 领取演示数字商品（Demo收件箱）',exact:true}),'a：领取本单实际数字商品');await hold(1800);
 const wait=page.waitForEvent('download');await click(row.getByRole('link',{name:'↓ 领取演示数字商品（Demo收件箱）',exact:true}));const download=await wait,artifact=path.join(dir,'demo-delivery.txt');await download.saveAs(artifact);
 const content=fs.readFileSync(artifact,'utf8');if(!content.includes(state.purchaseOrderId))throw Error('下载内容不属于本单');state.artifactSHA256=crypto.createHash('sha256').update(content).digest('hex');save();await finish();
 await start('a',1,'a 已拿到实际数字凭证',[
  '这是刚刚下载的实际文件。',
  '文件包含本次采购单ID与演示兑换码。',
  '不是另一张示例截图或预置结果。',
  '本次真实交易及交付记录全部保留。'
 ],'file://'+artifact);await hold(2500);await finish();
 if(state.browserError)throw Error(state.browserError);
 state.complete=true;state.scenes=scenes.length;save();
 const storage=await context.storageState();storage.cookies=storage.cookies.filter(c=>c.name==='market_demo_consumer');fs.writeFileSync(path.join(dir,'consumer-state.json'),JSON.stringify(storage),{mode:0o600});
 console.log('COMPLETE',JSON.stringify({run,scenes:scenes.length,productId:state.productId,retailOrderId:state.retailOrderId,purchaseOrderId:state.purchaseOrderId,hash:state.payment.txHash}));
})().catch(async e=>{state.error=e.message.split('Call log:')[0];save();console.error('STOPPED',state.error);process.exitCode=1;if(page)try{await page.screenshot({path:path.join(dir,'failure.png')})}catch{}}).finally(async()=>{if(context)await context.close();if(browser)await browser.close();for(const [role,cookie]of Object.entries(cookies))try{await req(base+'/api/logout',{role},{Cookie:cookie})}catch{}});
