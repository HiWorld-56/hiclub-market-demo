// Actual form submission, batch upload, real pagination and retail cancellation. No token payments.
const fs=require('fs'),path=require('path'),os=require('os');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const root=path.join(os.homedir(),'.config/hi/product-market-demo');
const cfg=JSON.parse(fs.readFileSync(path.join(root,'config.json')));
const stateFile=path.join(root,'ui-flow.json');
const state=fs.existsSync(stateFile)?JSON.parse(fs.readFileSync(stateFile)):{};
const save=()=>fs.writeFileSync(stateFile,JSON.stringify(state),{mode:0o600});
const browserState=path.join(root,'ui-browser-state.json');
 const shots=path.join(root,'screenshots');fs.mkdirSync(shots,{recursive:true,mode:0o700});
const base='https://product-supplier.hi.lan/demo';
let browser;
(async()=>{
 browser=await chromium.launch({headless:true,ignoreDefaultArgs:['--hide-scrollbars'],executablePath:process.env.CHROMIUM_PATH});
 const hasBrowserState=fs.existsSync(browserState);
 if(!hasBrowserState&&state.retailOrderId){state.previousRetailOrderId=state.retailOrderId;delete state.retailOrderId;save()}
 const ctx=await browser.newContext({viewport:{width:1440,height:1000},...(hasBrowserState?{storageState:browserState}:{})});
 const p=await ctx.newPage();const errors=[];p.on('pageerror',e=>errors.push(e.message));p.on('dialog',d=>d.accept());
 async function login(role,url){
  await p.goto(base+url);await p.waitForLoadState('networkidle');
  if(await p.locator('#login-form').count()){const c=role==='retail'?cfg.retail:cfg.suppliers.a;
   await p.locator('[name=username]').fill(c.username);await p.locator('[name=password]').fill(c.password);
   await p.getByRole('button',{name:'登录',exact:true}).click();await p.locator('#login-form').waitFor({state:'detached'});
  }
  await p.locator('h1').waitFor();
 }
 async function postResponse(suffix,action){
  const pending=p.waitForResponse(r=>r.url()===base+'/api'+suffix&&r.request().method()==='POST');
  await action();const response=await pending;const data=await response.json();if(data.error)throw Error(data.error);return data;
 }
 async function shot(name,fullPage=false){await p.screenshot({path:path.join(shots,name+'.png'),fullPage,animations:'disabled'})}
 await login('supplier:a','/supplier/a');
 if(!state.singleId){
  state.singleUUID=state.singleUUID||require('crypto').randomUUID();save();
  await p.evaluate(uuid=>sessionStorage.setItem('demo-upload-a',uuid),state.singleUUID);
  await p.getByRole('button',{name:'＋ 上传商品',exact:true}).click();
  const d=p.getByRole('dialog');
  await d.locator('[name=name]').fill('闭环演示·Web上传小物');
  await d.locator('[name=customId]').fill('000-WEB-UPLOAD');
  await d.locator('[name=quantity]').fill('4');
  await d.locator('[name=description]').fill('通过供应链后台真实表单上传，商品尚未挂牌。');
  const data=await postResponse('/supplier/a/upload',()=>p.getByRole('button',{name:'上传入库',exact:true}).click());
  state.singleId=data[0].product.id;save();await d.waitFor({state:'hidden'});
 }
 if(!state.batchIds){
  state.batchUUID=state.batchUUID||require('crypto').randomUUID();save();
  await p.evaluate(uuid=>sessionStorage.setItem('demo-upload-a',uuid),state.batchUUID);
  const coinData=await p.evaluate(async()=>{const r=await fetch('/demo/api/coins');return r.json()});const coin=coinData.list.find(c=>c.name==='APT');
  const products=Array.from({length:21},(_,i)=>({upload:{info:{name:'批量演示·样品 '+String(i+1).padStart(2,'0'),customId:'000-BATCH-'+String(i+1).padStart(2,'0'),images:[{url:base+'/images/mug.svg'}],pricing:{cnyAmount:'1.00',digital:{coin,amount:'0.000001'}}},quantity:'1',fulfillment:{type:'PRODUCT_DELIVERY_TYPE_PHYSICAL'}},detail:{version:'1',sections:[{title:'商品说明',text:'批量上传与库存管理演示样品，尚未挂牌。'}]},supplyCents:30}));
  await p.getByRole('button',{name:'批量上传',exact:true}).click();
  await p.getByRole('dialog').locator('textarea').fill(JSON.stringify({products}));
  const result=await postResponse('/supplier/a/upload',()=>p.getByRole('button',{name:'上传入库',exact:true}).click());
  state.batchIds=result.map(x=>x.product.id);save();await p.getByRole('dialog').waitFor({state:'hidden'});
 }
 // Refresh and assert real API data, not DOM fixture rows.
 await p.goto(base+'/supplier/a');await p.waitForLoadState('networkidle');
 await p.locator('tbody tr').nth(19).waitFor();
 await p.setViewportSize({width:1024,height:600});
 const next=p.getByRole('button',{name:'下一页 →',exact:true});await next.scrollIntoViewIfNeeded();
 const viewport=await p.evaluate(()=>({height:innerHeight,scrollHeight:document.documentElement.scrollHeight,scrollY}));
 if(viewport.scrollHeight<=viewport.height||viewport.scrollY<=0)throw Error('long inventory did not scroll');
 const box=await next.boundingBox();if(!box||box.y<0||box.y+box.height>600)throw Error('pagination clipped');
 await shot('supplier-long-list-bottom');
 const nextResponse=p.waitForResponse(r=>r.url().endsWith('/supplier/a/products?page=2'));
 await next.click();await nextResponse;await p.locator('tbody tr').nth(2).waitFor();
 if(await p.locator('tbody tr').count()!==3)throw Error('wrong inventory second page size');
 await shot('supplier-page-two');
 await p.setViewportSize({width:1440,height:1000});
 if(!state.retailOrderId){
  await p.goto(base+'/shop');await p.waitForLoadState('networkidle');
  await p.locator('.card').filter({hasText:'闭环演示·数字凭证'}).getByRole('button',{name:'查看商品',exact:true}).click();
  await p.getByRole('button',{name:'立即购买',exact:true}).click();
  await p.getByRole('dialog').locator('[name=email]').fill('ui-demo@example.com');
  const order=await postResponse('/shop/checkout',()=>p.getByRole('button',{name:'模拟支付并下单',exact:true}).click());
  state.retailOrderId=order.id;save();
  await p.locator('.tabs button.active').filter({hasText:'我的订单'}).waitFor();
  const row=p.locator('.order').filter({hasText:order.id});
  await postResponse('/shop/refund',()=>row.getByRole('button',{name:'申请未出库退款',exact:true}).click());
 }
 await login('retail','/retail');
 await p.getByRole('button',{name:'零售与采购订单',exact:true}).click();await p.locator('.tabs button.active').filter({hasText:'零售与采购订单'}).waitFor();
 const row=p.locator('.order').filter({hasText:state.retailOrderId});
 const finish=row.getByRole('button',{name:'完成零售模拟退款',exact:true});
 if(await finish.count())await postResponse('/retail/action',()=>finish.click());
 await p.goto(base+'/shop');await p.waitForLoadState('networkidle');await p.getByRole('button',{name:'我的订单',exact:true}).click();
 await p.locator('.tabs button.active').filter({hasText:'我的订单'}).waitFor();
 await p.locator('.order').filter({hasText:state.retailOrderId}).getByText('零售款已模拟退回',{exact:true}).waitFor();
 await shot('consumer-cancelled-refunded',true);
 await ctx.storageState({path:browserState});fs.chmodSync(browserState,0o600);
 await p.goto(base+'/retail');await p.waitForLoadState('networkidle');await p.getByRole('button',{name:'退出登录',exact:true}).click();await p.locator('#login-form').waitFor();
 if(errors.length)throw Error(errors.join(';'));
 console.log('PASS actual single/batch upload (21 items), 20+3 pagination with visible-scrollbar browser, consumer form checkout and cancelled-order simulated refund');
 await browser.close();
})().catch(e=>{console.error(e.message.split('Call log:')[0]);process.exitCode=1}).finally(async()=>{if(browser)await browser.close()});
