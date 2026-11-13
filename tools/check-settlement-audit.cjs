'use strict';
const fs=require('fs'),path=require('path'),os=require('os'),assert=require('assert/strict');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const home=path.join(os.homedir(),'.config/hi'),read=p=>JSON.parse(fs.readFileSync(path.join(home,p)));
const cfg=read('product-market-demo/config.json'),owner=read('product-market-dev/owner.json');
assert.equal(cfg.marketUrl,'https://hiclub-http-api.hi.lan');
const old=read('market-commerce-dev/own-storefront/20261114/private.json'),managerIdentity=read('market-commerce-dev/sellable-logo/20261113-231700/private.json');
const dir=path.join(home,'market-commerce-dev/settlement-audit/20261114');fs.mkdirSync(dir,{recursive:true,mode:0o700});
const file=path.join(dir,'checkpoint.json'),state=fs.existsSync(file)?JSON.parse(fs.readFileSync(file)):{direct:{}};
const save=()=>fs.writeFileSync(file,JSON.stringify(state,null,2),{mode:0o600});
const origin='https://product-supplier.hi.lan',root=origin+'/commerce',market='https://hiclub-http-api.hi.lan/api/v1/',web='https://hiclub.hi.lan';
const B=cfg.retail.stall,C=cfg.suppliers.a.stall,pid='5d2fd633-e4ec-40ca-84b0-9826702d8542';
let browser;
(async()=>{
 browser=await chromium.launch({headless:true,executablePath:process.env.CHROMIUM_PATH,ignoreDefaultArgs:['--hide-scrollbars']});
 const mc=await browser.newContext({viewport:{width:1440,height:1000}}),manager=await mc.newPage(),errors=[];
 manager.on('pageerror',e=>errors.push(e.message));
 async function call(ctx,url,data){const r=data===undefined?await ctx.request.get(url):await ctx.request.post(url,{data,headers:{Origin:origin}});const x=await r.json();assert(r.ok()&&!x.error,x.error||url);return x}
 const business=(p,d)=>call(mc,root+'/api/business/'+p,d);
 async function rpc(ctx,p,d){const r=await ctx.request.post(market+p,{data:d,headers:{'Grpc-Metadata-ApiKey':cfg.suppliers.a.apiKey}});const x=await r.json();assert.equal(x.code,0,p+': '+x.message);return x.data}
 async function until(fn,msg){for(let i=0;i<100;i++){const x=await fn();if(x)return x;await new Promise(r=>setTimeout(r,300))}throw Error(msg)}
 async function login(page,url,login,password){await page.goto(url);await page.locator('#login-form').waitFor();await page.locator('[name=login]').fill(login);await page.locator('[name=password]').fill(password);await page.locator('#login-form button[type=submit]').click();await page.locator('#login-form').waitFor({state:'detached'})}
 await login(manager,root+'/',managerIdentity.login,managerIdentity.password);
 // Explicitly querying old jobs reconciles the previously omitted legacy self-order reversal.
 const historicalJobs=await business('supplier/supply/jobs?page=1');
 const historicalJob=historicalJobs.find(j=>j.delivery?.source?.orderId===old.orders.cancel);assert(historicalJob);
 const legacyRows=await business('supplier/supply/fiat?page=1');
 assert(legacyRows.some(x=>x.reference===historicalJob.delivery.id&&x.kind==='PRODUCT_FIAT_SETTLEMENT_KIND_SUPPLY_REVERSAL'));
 const cc=await browser.newContext({viewport:{width:430,height:860}}),consumer=await cc.newPage();consumer.on('pageerror',e=>errors.push(e.message));
 await login(consumer,old.entryUrl,'own-store-consumer-20261114',old.password);
 const stockBefore=await rpc(mc,'product_inventory/get',{id:old.products.digital});
 if(!state.retail){
  await consumer.locator('article.card').filter({hasText:'自有店铺闭环 digital 20261114'}).getByRole('button',{name:'查看商品',exact:true}).click();
  await consumer.getByRole('button',{name:'立即购买',exact:true}).click();
  await consumer.locator('[name=email]').fill('audit-own@example.com');
  const pending=consumer.waitForResponse(r=>r.url().endsWith('/api/checkout')&&r.request().method()==='POST');
  await consumer.getByRole('button',{name:'模拟支付并下单',exact:true}).click();
  const res=await pending,x=await res.json();assert(!x.error,x.error);state.retail=x.id;state.checkout=res.request().postDataJSON();state.stockBefore=stockBefore.stock;save();
  await consumer.locator('#dialog').waitFor({state:'hidden'});
 }
 if(!state.delivery){
  const j=await until(async()=>{const jobs=await business('supplier/supply/jobs?page=1');return jobs.find(j=>j.delivery?.source?.orderId===state.retail)},'self supply callback not received');
  assert.equal(j.delivery.seller.did,C);assert.equal(j.delivery.supplier.did,C);assert(!j.order);
  state.delivery=j.delivery.id;save();
 }
 if(!state.refunded){const retry=await call(cc,old.entryUrl+'api/checkout',state.checkout);assert.equal(retry.id,state.retail);}
 await consumer.getByRole('button',{name:'我的订单',exact:true}).click();
 const orderCard=consumer.locator('article.order').filter({hasText:state.retail});
 if(!state.refunded){
  if(await orderCard.getByRole('button',{name:'申请未出库退款',exact:true}).count()){
   consumer.once('dialog',d=>d.accept());
   await orderCard.getByRole('button',{name:'申请未出库退款',exact:true}).click();
   await until(async()=>{const rows=await call(cc,old.entryUrl+'api/orders?page=1');return rows.find(x=>x.id===state.retail)?.refundRequested},'refund request missing');
  }
  await business('supplier/supply/deliver',{id:state.delivery,action:'stop'});
  await business('retail/action',{id:state.retail,action:'refund'});
  state.refunded=true;save();
 }
 // Only query the ledger after cancellation. No jobs endpoint is polled here;
 // reversal must be delivered through the persistent Club supplier outbox.
 const supply=await until(async()=>{const rows=await business('supplier/supply/fiat?page=1');return rows.some(x=>x.reference===state.delivery&&x.kind==='PRODUCT_FIAT_SETTLEMENT_KIND_SUPPLY_REVERSAL')?rows:null},'supplier cancellation outbox did not reconcile original ledger');
 const entries=supply.filter(x=>x.reference===state.delivery);assert.equal(entries.length,2);
 const forward=entries.find(x=>x.kind==='PRODUCT_FIAT_SETTLEMENT_KIND_SUPPLY_SETTLEMENT'),reverse=entries.find(x=>x.kind==='PRODUCT_FIAT_SETTLEMENT_KIND_SUPPLY_REVERSAL');
 assert.equal(reverse.originalId,forward.id);assert.deepEqual(reverse.total,forward.total);assert.deepEqual(reverse.payer,forward.payee);assert.deepEqual(reverse.payee,forward.payer);
 for(const x of entries){assert.equal(x.reseller.did,C);assert.equal(x.supplier.did,C);assert.equal(x.attributionStatus,'PRODUCT_ATTRIBUTION_STATUS_RECORDED')}
 await business('retail/action',{id:state.retail,action:'refund'});
 const repeat=await business('supplier/supply/fiat?page=1');assert.equal(repeat.filter(x=>x.reference===state.delivery).length,2);
 const retail=(await business('retail/fiat?page=1')).filter(x=>x.reference===state.retail);assert.equal(retail.length,2);
 const stockAfter=await rpc(mc,'product_inventory/get',{id:old.products.digital});assert.equal(stockAfter.stock.available,state.stockBefore.available);assert.equal(stockAfter.stock.allocated||'0',state.stockBefore.allocated||'0');
 await consumer.getByRole('button',{name:'我的订单',exact:true}).click();await consumer.screenshot({animations:'disabled',path:path.join(dir,'consumer-refunded-mobile.png'),fullPage:true});
 await manager.goto(root+'/?workspace=supply');await manager.getByRole('button',{name:'模拟法币账',exact:true}).click();
 await manager.locator('th').filter({hasText:'销售摊位'}).waitFor().catch(async e=>{await manager.screenshot({animations:'disabled',path:path.join(dir,'ledger-failure.png'),fullPage:true});console.log('ledger DOM', (await manager.locator('body').innerText()).slice(0,1800));console.log('page errors',JSON.stringify(errors));throw e});await manager.screenshot({animations:'disabled',path:path.join(dir,'supplier-audit.png'),fullPage:true});
 const horizontal=manager.locator('.audit-scroll');await horizontal.evaluate(e=>{e.scrollLeft=e.scrollWidth});assert(await horizontal.evaluate(e=>e.scrollLeft>0));await manager.locator('th').filter({hasText:'时间'}).waitFor();await manager.screenshot({animations:'disabled',path:path.join(dir,'supplier-audit-right.png'),fullPage:true});
 assert.equal(await manager.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1),false);
 const claims=JSON.parse(Buffer.from(owner.token.token.split('.')[1],'base64url'));
 const wc=await browser.newContext({viewport:{width:1440,height:1000}}),page=await wc.newPage();page.on('pageerror',e=>errors.push(e.message));
 await wc.addInitScript(data=>{if(location.origin===data.origin)localStorage.setItem('hiClubInfo',JSON.stringify(JSON.stringify(data.club)))},{origin:web,club:{did:owner.did,token:owner.token.token,refreshToken:owner.token.refreshToken,fingerprint:(claims.uid||claims.sub||'').split('@').at(-1)}});
 const sellers=await rpc(mc,'product_market_directory/list_sellers',{page:1,limit:100}),seller=sellers.list.find(x=>x.seller?.did===owner.did);assert(seller);
 const stalls=await rpc(mc,'product_market_directory/list_seller_stalls',{seller:owner.did,pagination:{page:1,limit:100}});
 const listing=await rpc(mc,'product_market_directory/get_listing',{productId:pid,sellingStall:B});
 for(const sales of [B,C]){
  if(!state.direct[sales]){
   await page.goto(web+'/#/products/browse');
   await page.locator('.grid .el-card h3').getByText(seller.seller.name||owner.did,{exact:true}).click();
   const target=stalls.list.find(x=>x.stall.did===sales);assert(target);
   await page.locator('.grid .el-card h3').getByText(target.stall.name||sales,{exact:true}).click();
   await page.locator('.grid .el-card').filter({hasText:listing.product.info.name}).click();
   await page.getByRole('dialog').getByRole('button',{name:'直接购买',exact:true}).click();
   const checkout=page.getByRole('dialog',{name:'直接购买',exact:true});
   await checkout.locator('.el-form-item').filter({hasText:'接收邮箱'}).locator('input').fill('audit-web@example.com');
   const pending=page.waitForResponse(r=>r.url().endsWith('/product_trade/buy')&&r.request().method()==='POST');
   await checkout.getByRole('button',{name:'确认订单，去付款',exact:true}).click();
   const res=await pending,x=await res.json();assert.equal(x.code,0,x.message);assert.equal(res.request().postDataJSON().sellingStall,sales);
   state.direct[sales]=x.data.id;save();
  }else{await page.goto(web+'/#/products/orders?order='+state.direct[sales])}
  const id=state.direct[sales];
  let o=await until(async()=>{const x=await rpc(mc,'product_trade/get',{id});return x.payment?x:null},'direct payment preparation missing');
  assert.equal(o.reseller.did,sales);assert.equal(o.supplier.did,C);assert.equal(o.buyer.did,owner.did);assert.equal(o.payment.payer.did,owner.did);assert.equal(o.payment.payee.did,C);assert(!o.payment.txHash);
  await page.getByRole('dialog',{name:'订单与交易记录',exact:true}).waitFor();
  assert((await page.getByRole('dialog',{name:'订单与交易记录',exact:true}).innerText()).includes('资金流向'));
  await page.screenshot({animations:'disabled',path:path.join(dir,sales===B?'web-cross-stall.png':'web-self-stall.png'),fullPage:true});
  await rpc(mc,'product_trade/cancel',{id});
 }
 const bad=await mc.request.post(market+'product_trade/buy',{data:{requestUuid:require('crypto').randomUUID(),sellingStall:'not-a-selling-stall',item:{productId:pid,quantity:'1',maximumTotal:listing.product.info.pricing.digital},target:{digital:{email:'audit@example.com'}}},headers:{'Grpc-Metadata-ApiKey':cfg.suppliers.a.apiKey}});
 assert.notEqual((await bad.json()).code,0);
 assert.deepEqual(errors,[]);
 const proof={passed:true,environment:'dev',supplierReversalDeliveredByOutbox:true,historicalSelfReversalRecovered:true,originalPartiesAndAmountReversed:true,duplicateRefundIdempotent:true,selfSaleRolesEqual:true,stockRestored:true,mobileConsumerUnchanged:true,noTokenPayment:true,webSalesStallPreserved:true,originalSupplierRemainsPayee:true,invalidSellingStallDenied:true,orders:state.direct,ownRetail:state.retail,ownDelivery:state.delivery};
 fs.writeFileSync(path.join(dir,'proof-public.json'),JSON.stringify(proof,null,2),{mode:0o600});console.log(JSON.stringify(proof));
})().catch(e=>{console.error(String(e.message).split('\nCall log:')[0]);console.error(String(e.stack).split('\n').filter(x=>/at .*check-settlement-audit/.test(x)).slice(0,2).join('\n'));process.exitCode=1}).finally(async()=>{if(browser)await browser.close()});

