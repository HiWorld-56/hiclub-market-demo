'use strict';
const fs=require('fs'),path=require('path'),os=require('os'),crypto=require('crypto'),assert=require('assert/strict');
const{chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const base=path.join(os.homedir(),'.config/hi');
const cfg=JSON.parse(fs.readFileSync(path.join(base,'product-market-demo/config.json')));
assert.equal(cfg.marketUrl,'https://hiclub-http-api.hi.lan');
const identity=JSON.parse(fs.readFileSync(path.join(base,'market-commerce-dev/sellable-logo/20261113-231700/private.json')));
const dir=path.join(base,'market-commerce-dev/own-storefront/20261114');fs.mkdirSync(dir,{recursive:true,mode:0o700});
const file=path.join(dir,'private.json');
const state=fs.existsSync(file)?JSON.parse(fs.readFileSync(file)):{password:crypto.randomBytes(24).toString('base64url'),requests:{},products:{},orders:{},checkouts:{}};
const save=()=>fs.writeFileSync(file,JSON.stringify(state,null,2),{mode:0o600});save();
const origin='https://product-supplier.hi.lan',root=origin+'/commerce',market='https://hiclub-http-api.hi.lan/api/v1/';
(async()=>{const browser=await chromium.launch({headless:true,executablePath:process.env.CHROMIUM_PATH,ignoreDefaultArgs:['--hide-scrollbars']});
try{
 const mc=await browser.newContext({viewport:{width:1440,height:1000}}),manager=await mc.newPage(),errors=[];
 manager.on('pageerror',e=>errors.push(e.message));
 async function call(ctx,url,data){const r=data===undefined?await ctx.request.get(url):await ctx.request.post(url,{data,headers:{Origin:origin}});const x=await r.json();if(!r.ok()||x.error)throw Error(url.split('/').slice(-2).join('/')+': '+(x.error||r.status()));return x}
 const business=(p,d)=>call(mc,root+'/api/business/'+p,d);
 async function rpc(p,d,key=cfg.suppliers.a.apiKey){const r=await mc.request.post(market+p,{data:d,headers:{'Grpc-Metadata-ApiKey':key}});const x=await r.json();assert.equal(x.code,0,p+': '+x.message);return x.data}
 async function waitUntil(fn,msg){for(let i=0;i<100;i++){const v=await fn();if(v)return v;await new Promise(r=>setTimeout(r,300))}throw Error(msg)}
 async function login(page,url,kind,ctx){await page.goto(url);await page.locator('#login-form').waitFor();
  const registered=kind==='manager'||state[kind+'Registered'];
  if(!registered){await page.getByRole('button',{name:'没有账号，注册',exact:true}).click();await page.locator('[name=name]').fill('待售目录验收 '+kind)}
  await page.locator('[name=login]').fill(kind==='manager'?identity.login:'own-store-'+kind+'-20261114');
  await page.locator('[name=password]').fill(kind==='manager'?identity.password:state.password);
  await page.locator('#login-form button[type=submit]').click();await page.locator('#login-form').waitFor({state:'detached'});state[kind+'Registered']=true;save()
 }
 await login(manager,root+'/','manager',mc);
 await business('supplier/supply/connection',{apiKey:cfg.suppliers.a.apiKey,stall:cfg.suppliers.a.stall});
 await business('retail/connection',{apiKey:cfg.suppliers.a.apiKey,stall:cfg.suppliers.a.stall});
 const me=await call(mc,root+'/api/me');state.entryUrl=me.entryUrl;save();
 const coin=(await call(mc,root+'/api/business/coins')).list.find(c=>c.name==='APT');assert(coin);
 for(const kind of ['digital','physical']){
  if(!state.requests[kind]){state.requests[kind]=crypto.randomUUID();save()}
  if(!state.products[kind]){
   const x=await business('supplier/supply/upload',{requestUuid:state.requests[kind],products:[{upload:{info:{name:'自有店铺闭环 '+kind+' 20261114',images:[{url:root+'/assets/logo.png'}],pricing:{cnyAmount:'1.99',digital:{coin,amount:'0.000001'}}},quantity:'5',fulfillment:{type:'PRODUCT_DELIVERY_TYPE_'+kind.toUpperCase()}},detail:{version:'1',sections:[{title:'商品说明',text:'通过真实商品详情回调展示；订单由本摊位库存履约。'}]},supplyCents:30}]});
   state.products[kind]=x[0].product.id;save();
  }
  if(!state[kind+'Published']){await business('supplier/supply/product-action',{id:state.products[kind],action:'publish'});state[kind+'Published']=true;save()}
 }
 await business('supplier/supply/product-action',{id:state.products.physical,action:'publish'});
 const listed=await rpc('product_market_directory/list_stall_listings',{stall:cfg.suppliers.a.stall,pagination:{page:1,limit:100}});
 assert(listed.list.some(l=>l.product.id===identity.products.joined),'active distribution missing from public stall');
 for(const id of Object.values(state.products))assert(listed.list.some(l=>l.product.id===id),'own listed missing');
 assert(!listed.list.some(l=>l.product.id===identity.products.inventory),'inventory leaked');
 const own=await business('retail/own-listings?page=1'),dist=await business('retail/distributions?page=1');
 assert(own.list.some(l=>l.product.id===state.products.digital));assert(!own.list.some(l=>l.product.id===identity.products.joined));
 assert(dist.list.some(d=>d.product.id===identity.products.joined));assert(dist.list.every(d=>d.reseller.did===cfg.suppliers.a.stall&&d.product.id!==state.products.digital));
 await manager.reload();await manager.getByRole('button',{name:'自有挂牌',exact:true}).click();
 await manager.locator('tr').filter({hasText:state.products.digital}).waitFor();await manager.screenshot({path:path.join(dir,'manager-own-listings.png'),fullPage:true});
 await manager.getByRole('button',{name:'承销管理',exact:true}).click();await manager.locator('tr').filter({hasText:identity.products.joined}).waitFor();assert.equal(await manager.locator('tr').filter({hasText:state.products.digital}).count(),0);
 await manager.screenshot({path:path.join(dir,'manager-distributions.png'),fullPage:true});
 const cc=await browser.newContext({viewport:{width:430,height:860},acceptDownloads:true}),consumer=await cc.newPage();consumer.on('pageerror',e=>errors.push(e.message));
 await login(consumer,state.entryUrl,'consumer',cc);
 const all=[];for(let p=1;p<=10;p++){const rows=await call(cc,state.entryUrl+'api/catalog?page='+p);all.push(...rows);if(rows.length<20)break}
 assert(all.some(v=>v.listing?.product.id===state.products.digital));assert(all.some(v=>v.listing?.product.id===identity.products.joined));assert(!all.some(v=>v.listing?.product.id===identity.products.inventory));
 const digital=all.find(v=>v.listing?.product.id===state.products.digital);assert.equal(digital.unitCents,199);assert(digital.checkoutEnabled);
 assert.equal(await consumer.getByText(/由 .* 供货/).count(),0);
 assert(!(await consumer.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1)),'mobile horizontal overflow');
 await consumer.screenshot({path:path.join(dir,'consumer-unified-mobile.png'),fullPage:true});
 async function checkoutUI(kind,name){
  if(state.orders[name])return;
  await consumer.getByRole('button',{name:'逛一逛',exact:true}).click();
  await consumer.locator('article.card').filter({hasText:'自有店铺闭环 '+kind+' 20261114'}).getByRole('button',{name:'查看商品',exact:true}).click();
  await consumer.getByRole('button',{name:'立即购买',exact:true}).click();
  if(kind==='digital')await consumer.locator('[name=email]').fill('own-store@example.com');else{
   for(const[k,v]of Object.entries({name:'开发验收',phone:'13800000000',country:'中国',region:'浙江杭州',address:'测试地址，不实际寄件'}))await consumer.locator('[name='+k+']').fill(v)
  }
  const response=consumer.waitForResponse(r=>r.url().endsWith('/api/checkout')&&r.request().method()==='POST');
  await consumer.getByRole('button',{name:'模拟支付并下单',exact:true}).click();
  const res=await response,x=await res.json();assert(!x.error,x.error);state.orders[name]=x.id;state.checkouts[name]=res.request().postDataJSON();save();
  await consumer.locator('#dialog').waitFor({state:'hidden'});
 }
 async function jobFor(name){return waitUntil(async()=>{const rows=await business('supplier/supply/jobs?page=1');return rows.find(j=>j.delivery?.source?.orderId===state.orders[name])},'supplier own fulfillment not received')}
 await checkoutUI('digital','digital');
 let job=await jobFor('digital');assert(!job.order,'own delivery disguised as purchase');
 state.digitalDeliveryId=job.delivery.id;save();
 const retry=await call(cc,state.entryUrl+'api/checkout',state.checkouts.digital);assert.equal(retry.id,state.orders.digital);
 await business('supplier/supply/delivery',{id:job.delivery.id,action:'digital',content:'自有商品数字交付验收 20261114'});
 await consumer.getByRole('button',{name:'我的订单',exact:true}).click();
 const digitalOrder=consumer.locator('article.order').filter({hasText:state.orders.digital});await digitalOrder.locator('.digital-inbox').waitFor();
 const downloaded=await call(cc,state.entryUrl+'api/orders?page=1');const dOrder=downloaded.find(o=>o.id===state.orders.digital);assert.equal(dOrder.purchases.length,0);assert.equal(dOrder.deliveries[0].status,'PRODUCT_DELIVERY_STATUS_COMPLETE');
 const dl=await cc.request.get(state.entryUrl+'api/download?id='+state.orders.digital);assert(dl.ok());assert((await dl.text()).includes('20261114'));
 assert.equal(await digitalOrder.getByRole('button',{name:'申请未出库退款',exact:true}).count(),0);
 await consumer.screenshot({path:path.join(dir,'consumer-own-complete-mobile.png'),fullPage:true});
 await checkoutUI('physical','physical');job=await jobFor('physical');
 if(job.fulfillment.status!=='PRODUCT_FULFILLMENT_STATUS_COMPLETE'){await business('supplier/supply/delivery',{id:job.delivery.id,action:'ship',carrier:'开发验收模拟物流',trackingNumber:'DEV-OWN-20261114'});await business('supplier/supply/delivery',{id:job.delivery.id,action:'complete'})}
 await checkoutUI('physical','cancel');job=await jobFor('cancel');
 if(job.delivery.status!=='PRODUCT_DELIVERY_STATUS_CANCELLED'){
 await call(cc,state.entryUrl+'api/refund',{id:state.orders.cancel});
 let refused=false;try{await business('retail/action',{id:state.orders.cancel,action:'refund'})}catch(e){refused=true}assert(refused,'refund released stock before supplier stopped');
 await business('supplier/supply/deliver',{id:job.delivery.id,action:'stop'});
 await business('retail/action',{id:state.orders.cancel,action:'refund'});
 await business('retail/action',{id:state.orders.cancel,action:'refund'});
 }
 const cancelled=await rpc('product_delivery/get',{id:job.delivery.id});assert.equal(cancelled.status,'PRODUCT_DELIVERY_STATUS_CANCELLED');
 for(const kind of ['digital','physical']){const item=await rpc('product_inventory/get',{id:state.products[kind]});assert.equal(item.stock.available,'4');assert.equal(item.stock.allocated||'0','0');assert.equal(item.stock.shipped,'1')}
 const agreements=await rpc('product_distribution/list',{stall:cfg.suppliers.a.stall,pagination:{page:1,limit:100}});
 assert(!agreements.list.some(x=>Object.values(state.products).includes(x.product.id)),'self distribution created');
 const sc=await browser.newContext(),stranger=await sc.newPage();await login(stranger,state.entryUrl,'stranger',sc);
 const forbidden=await sc.request.get(state.entryUrl+'api/download?id='+state.orders.digital);assert(!forbidden.ok(),'another customer read private delivery');
 // Market and storefront must immediately reflect hiding, without deleting any inventory.
 const current=(await business('retail/own-listings?page=1')).list.find(x=>x.product.id===state.products.physical);
 await business('retail/listing-status',{uuid:current.uuid,status:'PRODUCT_LISTING_STATUS_HIDDEN'});
 const hidden=await call(cc,state.entryUrl+'api/catalog?page=1');assert(!hidden.some(x=>x.listing?.product.id===state.products.physical));
 await business('retail/listing-status',{uuid:current.uuid,status:'PRODUCT_LISTING_STATUS_LISTED'});
 await manager.goto(root+'/?workspace=supply');await manager.getByRole('button',{name:'交付订单',exact:true}).click();await manager.screenshot({path:path.join(dir,'supplier-own-orders.png'),fullPage:true});
 assert.deepEqual(errors,[]);
 const proof={passed:true,environment:'dev',entryUrl:state.entryUrl,products:state.products,orders:state.orders,publicStallUnified:true,consumerMobileUnified:true,managersSeparate:true,noSelfPurchaseOrPayment:true,digitalDeliveryVerified:true,physicalShipmentVerified:true,cancelRequiresStop:true,stockCountsVerified:true,duplicateRequestsIdempotent:true,strangerDownloadDenied:true};
 fs.writeFileSync(path.join(dir,'proof-public.json'),JSON.stringify(proof,null,2),{mode:0o600});console.log(JSON.stringify(proof));
}finally{await browser.close()}})().catch(e=>{console.error(String(e.message).split('\nCall log:')[0]);console.error(String(e.stack).split('\n').filter(x=>/^\s+at .*check-own-storefront/.test(x)).slice(0,2).join('\n'));process.exitCode=1});
