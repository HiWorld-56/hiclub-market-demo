'use strict';
const fs=require('fs'),path=require('path'),os=require('os'),crypto=require('crypto'),assert=require('assert/strict');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const base=path.join(os.homedir(),'.config/hi'),cfg=JSON.parse(fs.readFileSync(path.join(base,'product-market-demo/config.json')));
const run=process.env.COMMERCE_CHECK_RUN;if(!/^[0-9-]+$/.test(run||''))throw Error('Set a fixed COMMERCE_CHECK_RUN');
const dir=path.join(base,'market-commerce-dev','sellable-logo',run);fs.mkdirSync(dir,{recursive:true,mode:0o700});
const checkpoint=path.join(dir,'private.json'),s=fs.existsSync(checkpoint)?JSON.parse(fs.readFileSync(checkpoint)):{run,login:'catalog-'+run.replaceAll('-',''),password:crypto.randomBytes(24).toString('base64url'),requests:{},products:{},listings:{}};
const save=()=>fs.writeFileSync(checkpoint,JSON.stringify(s,null,2),{mode:0o600});
const origin='https://product-supplier.hi.lan',root=origin+'/commerce/',market='https://hiclub-http-api.hi.lan/api/v1/';
const own=cfg.suppliers.a,other=cfg.retail;assert.notEqual(own.stall,other.stall);save();
(async()=>{const browser=await chromium.launch({headless:true,executablePath:process.env.CHROMIUM_PATH,ignoreDefaultArgs:['--hide-scrollbars']});
try{
 const ctx=await browser.newContext({viewport:{width:1440,height:1000}}),page=await ctx.newPage(),errors=[];
 page.on('pageerror',e=>errors.push(e.message));
 async function observe(predicate,arg){for(let i=0;i<100;i++){if(await page.evaluate(predicate,arg))return;await new Promise(r=>setTimeout(r,100))}throw Error('UI observation timed out')}
 async function rpc(method,data,key=''){
  const headers=key?{'Grpc-Metadata-ApiKey':key}:{};
  const res=method==='base/list_coins'?await ctx.request.get(market+method,{headers}):await ctx.request.post(market+method,{data,headers});
  const out=await res.json();if(out.code!==0)throw Error(method+': '+out.message);return out.data;
 }
 async function manager(route,data){
  const res=data===undefined?await ctx.request.get(root+'api/'+route):await ctx.request.post(root+'api/'+route,{data,headers:{Origin:origin}});
  const out=await res.json();if(!res.ok()||out.error)throw Error(route+': '+out.error);return out;
 }
 await page.goto(root);await page.locator('#login-form').waitFor();
 if(s.registered){
  await page.locator('[name=login]').fill(s.login);await page.locator('[name=password]').fill(s.password);
 }else{
  await page.getByRole('button',{name:'没有账号，注册',exact:true}).click();
  await page.locator('[name=login]').fill(s.login);await page.locator('[name=password]').fill(s.password);await page.locator('[name=name]').fill('双角色目录验收');
 }
 await page.locator('#login-form button[type=submit]').click();await page.getByRole('button',{name:'终端应用',exact:true}).waitFor();s.registered=true;save();
 // A single robot is valid in both workspaces. Credentials stay on the Mini.
 await manager('business/supplier/supply/connection',{apiKey:own.apiKey,stall:own.stall});
 await manager('business/retail/connection',{apiKey:own.apiKey,stall:own.stall});
 const coin=(await rpc('base/list_coins',{})).list.find(c=>c.name==='APT');assert(coin,'existing coin directory must provide APT');
 for(const [key,operator,publish]of [['own',own,true],['inventory',own,false],['joined',other,true]]){
  if(!s.requests[key]){s.requests[key]=crypto.randomUUID();save()}
  if(!s.products[key]){
   const item=await rpc('product_inventory/create',{requestUuid:s.requests[key],stall:operator.stall,info:{name:'目录验收 '+run+' '+{own:'自有挂牌',inventory:'未挂牌库存',joined:'承销货源'}[key],images:[{url:root+'assets/logo.png'}],pricing:{cnyAmount:'1.00',digital:{coin,amount:'0.000001'}}},quantity:'2',fulfillment:{type:'PRODUCT_DELIVERY_TYPE_DIGITAL'}},operator.apiKey);
   s.products[key]=item.product.id;save();
  }
  if(publish&&!s.listings[key]){s.listings[key]=await rpc('product_market/publish',{id:s.products[key]},operator.apiKey);save()}
 }
 if(!s.agreement){s.agreement=await rpc('product_distribution/join',{reseller:own.stall,productId:s.products.joined},own.apiKey);save()}
 async function all(stall){
  const list=[];let total=0;
  for(let page=1;page<=10;page++){
   const out=await rpc('product_market_directory/list_sellable_listings',{stall,pagination:{page,limit:20}});
   total=Number(out.total||0);list.push(...out.list||[]);if(list.length>=total)break;
  }
  assert.equal(list.length,total,'bounded directory pagination incomplete');assert.equal(new Set(list.map(x=>x.product.id)).size,total,'duplicate product');return{list,total};
 }
 let out=await all(own.stall);assert(out.list.some(x=>x.product.id===s.products.own&&x.stall.did===own.stall));assert(out.list.some(x=>x.product.id===s.products.joined&&x.stall.did===other.stall));assert(!out.list.some(x=>x.product.id===s.products.inventory));
 const supplierOnly=await rpc('product_market_directory/list_stall_listings',{stall:own.stall,pagination:{page:1,limit:100}});
 assert(!supplierOnly.list.some(x=>x.product.id===s.products.joined),'supply-only directory semantics changed');
 const agreements=await rpc('product_distribution/list',{stall:own.stall,pagination:{page:1,limit:100}},own.apiKey);
 assert(!agreements.list.some(x=>x.product.id===s.products.own),'self distribution invented');
 await rpc('product_market/set_listing_status',{uuid:s.listings.own.uuid,status:'PRODUCT_LISTING_STATUS_HIDDEN'},own.apiKey);
 assert(!(await all(own.stall)).list.some(x=>x.product.id===s.products.own),'hidden own product still shown');
 s.listings.own=await rpc('product_market/publish',{id:s.products.own},own.apiKey);save();
 await rpc('product_distribution/leave',{id:s.agreement.id},own.apiKey);
 assert(!(await all(own.stall)).list.some(x=>x.product.id===s.products.joined),'left distribution still shown');
 s.agreement=await rpc('product_distribution/join',{reseller:own.stall,productId:s.products.joined},own.apiKey);save();
 const feed=await manager('business/retail/sellable?page=1');assert(feed.list.some(x=>x.product.id===s.products.own));assert(feed.list.some(x=>x.product.id===s.products.joined));assert(!feed.list.some(x=>x.product.id===s.products.inventory));
 await page.reload();await page.getByRole('button',{name:'可销售商品',exact:true}).waitFor();
 for(const id of [s.products.own,s.products.joined])await page.locator('tr').filter({hasText:id}).waitFor();
 assert.equal(await page.locator('tr').filter({hasText:s.products.inventory}).count(),0);
 const row=page.locator('tr').filter({hasText:s.products.own});assert.equal(await row.getByRole('button',{name:/加盟/}).count(),0);assert(await row.getByText('自有挂牌',{exact:true}).isVisible());
 await page.screenshot({path:path.join(dir,'robot-sellable-desktop.png'),fullPage:true});
 await page.setViewportSize({width:1024,height:600});await page.locator('.pagination').scrollIntoViewIfNeeded();await page.screenshot({path:path.join(dir,'robot-sellable-short.png')});
 const png=path.join(dir,'logo.png'),download=await ctx.request.get(root+'assets/logo.png');assert(download.ok());fs.writeFileSync(png,await download.body());
 await page.getByRole('button',{name:'终端应用',exact:true}).click();
 assert.equal(await page.locator('input[name=logo][type=url]').count(),0);
 await page.locator('#profile-logo').setInputFiles(png);await observe(()=>document.querySelector('#profile-logo-preview').complete&&document.querySelector('#profile-logo-preview').naturalWidth>0);
 await page.locator('#portal-profile [name=name]').fill('双角色目录验收应用');
 await page.locator('#portal-profile [name=enabled]').check();
 await page.screenshot({path:path.join(dir,'logo-upload-short.png')});
 await page.setViewportSize({width:430,height:860});await page.locator('[data-action=publish-entry]').scrollIntoViewIfNeeded();await page.screenshot({path:path.join(dir,'logo-upload-mobile.png')});
 await page.route('**/commerce/api/profile',async route=>{await new Promise(r=>setTimeout(r,400));await route.continue()});
 const saved=page.waitForResponse(r=>r.url()===root+'api/profile'&&r.request().method()==='POST');
 await page.getByRole('button',{name:'登记到承销机器人',exact:true}).click();
 await saved;await observe(()=>!document.querySelector('#dialog').open);
 const me=await manager('me');assert(me.merchant.logo.includes('/assets/logos/'+me.merchant.id+'/'));assert.equal(me.merchant.name,'双角色目录验收应用');
 const bytes=await ctx.request.get(me.merchant.logo);assert(bytes.ok());assert.deepEqual(await bytes.body(),fs.readFileSync(png));
 const entries=await rpc('terminal_application_manage/list',{robot:own.stall,pagination:{page:1,limit:100}},own.apiKey);
 const entry=entries.list.find(x=>x.application.entryUrl===me.entryUrl);assert(entry);assert.equal(entry.application.logo,me.merchant.logo);assert.equal(entry.application.name,me.merchant.name);
 s.entryUrl=me.entryUrl;s.logo=me.merchant.logo;s.terminalApplicationId=entry.id;save();
 // Entry was temporary; remove only the entry created by this acceptance run.
 await rpc('terminal_application_manage/delete',{id:entry.id},own.apiKey);s.terminalApplicationId=null;save();
 await page.reload();await page.getByRole('button',{name:'终端应用',exact:true}).click();
 await observe(()=>document.querySelector('#profile-logo-preview').complete&&document.querySelector('#profile-logo-preview').naturalWidth>0);
 assert.equal(await page.locator('#profile-logo-preview').getAttribute('src'),me.merchant.logo);
 await page.getByRole('button',{name:'取消',exact:true}).click();
 await page.setViewportSize({width:1440,height:1000});await page.getByRole('button',{name:'终端应用',exact:true}).click();await page.screenshot({path:path.join(dir,'logo-upload-desktop.png')});await page.getByRole('button',{name:'取消',exact:true}).click();
 assert.deepEqual(errors,[]);
 fs.writeFileSync(path.join(dir,'proof-public.json'),JSON.stringify({passed:true,run,robot:own.stall,source:other.stall,products:s.products,directoryTotal:feed.total,sameRobotBothRoles:true,unlistedExcluded:true,hiddenExcluded:true,leftExcluded:true,deduplicated:true,unifiedPagination:true,originalSupplierPreserved:true,noSelfJoin:true,webFeedBoth:true,logoFileUpload:true,logoReload:true,registrationUsesCurrentFile:true,temporaryRobotEntryDeleted:entry.id,entryUrl:me.entryUrl,logo:me.merchant.logo},null,2));
 await ctx.storageState({path:path.join(dir,'manager-cookies.json')});
 console.log(JSON.stringify({passed:true,dir,products:s.products,robot:own.stall,entryUrl:me.entryUrl}));
}catch(e){
 const page=browser.contexts()[0]?.pages()[0];if(page){
  await page.screenshot({path:path.join(dir,'commerce-last.png'),fullPage:true}).catch(()=>{});
  console.log(JSON.stringify(await page.evaluate(()=>({dialogOpen:document.querySelector('#dialog')?.open,formError:document.querySelector('#form-error')?.textContent,buttons:[...document.querySelectorAll('#dialog button')].map(x=>({text:x.textContent.trim(),disabled:x.disabled})),heading:document.querySelector('h1')?.textContent}))));
 }
 console.error(e.stack.split('\n').filter(x=>/at .*check-sellable-logo.cjs/.test(x)).join('\n'));
 throw e
}finally{await browser.close()}
})().catch(e=>{console.error(e.name+': '+e.message.split('\nCall log:')[0]);process.exitCode=1});

