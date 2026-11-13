const fs=require('fs'),path=require('path'),os=require('os');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const run=process.argv[2];if(!/^\d{8}-\d{6}$/.test(run||''))throw Error('需要固定录制ID');
const dir=path.join(os.homedir(),'.config/hi/market-commerce-dev/recordings-users',run);
(async()=>{
 const state=JSON.parse(fs.readFileSync(path.join(dir,'state.json')));
 if(!state.complete||!state.downloadVerified||!state.historyVerified)throw Error('原录制未完成');
 const b=await chromium.launch({headless:true,executablePath:process.env.CHROMIUM_PATH});
 try{
 const c=await b.newContext({storageState:path.join(dir,'retail-cookies.json')});
 const p=await c.newPage();await p.goto('https://product-supplier.hi.lan/commerce/?workspace=retail');
 const orders=await p.evaluate(async()=>{const r=await fetch('/commerce/api/business/retail/orders?page=1');if(!r.ok)throw Error('不能读取原单');return r.json()});
 const order=orders.find(x=>x.id===state.retailOrderId),purchase=order?.purchases?.[0];
 if(purchase?.id!==state.purchaseId||purchase?.line?.product?.id!==state.productId||purchase?.status!=='PRODUCT_PURCHASE_STATUS_COMPLETE'||purchase.payment?.status!=='SETTLEMENT_PAYMENT_STATUS_PAID')throw Error('原单事实不匹配');
 fs.writeFileSync(path.join(dir,'chain-refs-public.json'),JSON.stringify([{kind:'mobile-purchase',orderId:purchase.id,payment:purchase.payment}],null,2),{mode:0o600});
 console.log(JSON.stringify({passed:true,orderId:order.id,purchaseId:purchase.id,txHash:purchase.payment.txHash}));
 }finally{await b.close()}
})().catch(e=>{console.error(e.message);process.exitCode=1});
