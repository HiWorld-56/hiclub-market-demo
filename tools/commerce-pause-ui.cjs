const fs=require('fs'),path=require('path'),os=require('os');const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const dir=path.join(os.homedir(),'.config/hi/market-commerce-dev/acceptance'),state=JSON.parse(fs.readFileSync(path.join(dir,'private.json')));
(async()=>{let browser,manager,consumer,original,restored=false;try{
 browser=await chromium.launch({headless:true,executablePath:process.env.CHROMIUM_PATH,ignoreDefaultArgs:['--hide-scrollbars']});manager=await(await browser.newContext({viewport:{width:1440,height:1000}})).newPage();consumer=await(await browser.newContext({viewport:{width:390,height:844}})).newPage();
 await manager.goto('https://product-supplier.hi.lan/commerce/');await manager.locator('[name=login]').fill('accept-retail-'+state.run);await manager.locator('[name=password]').fill(state.password);await manager.getByRole('button',{name:'登录',exact:true}).click();await manager.locator('#login-form').waitFor({state:'detached'});
 original=await manager.evaluate(()=>fetch('/commerce/api/me').then(r=>r.json()));if(original.error)throw Error(original.error);
 await manager.getByRole('button',{name:'终端应用',exact:true}).click();await manager.locator('[name=enabled]').uncheck();const saved=manager.waitForResponse(r=>r.url().endsWith('/api/profile'));await manager.getByRole('button',{name:'保存',exact:true}).click();if(!(await(await saved).json()).ok)throw Error('Pause rejected');
 await consumer.goto(state.entryUrl);await consumer.locator('#login-form').waitFor();if(await consumer.getByRole('button',{name:'没有账号，注册',exact:true}).count())throw Error('Paused shop still registers');
 await consumer.locator('[name=login]').fill('accept-consumer-'+state.run);await consumer.locator('[name=password]').fill(state.password);await consumer.getByRole('button',{name:'登录',exact:true}).click();await consumer.locator('article.order').filter({hasText:state.retailOrderId}).waitFor();
 if(await consumer.locator('[data-tab=catalog]').count())throw Error('Paused shop still offers browse tab');
 const denied=await consumer.evaluate(()=>fetch(new URL('api/catalog',location.href)).then(r=>r.json()));if(!denied.error)throw Error('Paused shop sells');
 const d=consumer.waitForEvent('download');await consumer.locator('.digital-inbox').click();const file=await(await d).path();if(!fs.readFileSync(file,'utf8').includes(state.run))throw Error('Paused shop lost delivery');
 await consumer.screenshot({path:path.join(dir,'consumer-paused.png'),fullPage:true});
 const r=await manager.evaluate(async m=>(await fetch('/commerce/api/profile',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({name:m.name,logo:m.logo,enabled:m.enabled})})).json(),original.merchant);if(!r.ok)throw Error('Restore store failed');restored=true;
 fs.writeFileSync(path.join(dir,'paused-public.json'),JSON.stringify({passed:true,version:original.version,pausedShopRejectsNewSalesAndRegistration:true,existingConsumerLoginAndOrder:true,existingDigitalDownload:true,storeRestored:true},null,2),{mode:0o600});console.log('Paused storefront: new sales closed; existing consumer order and delivery retained; store restored')
}finally{
 if(manager&&original&&!restored)await manager.evaluate(async m=>(await fetch('/commerce/api/profile',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({name:m.name,logo:m.logo,enabled:m.enabled})})).json(),original.merchant);
 if(manager)await manager.evaluate(()=>fetch('/commerce/api/logout',{method:'POST',headers:{'Content-Type':'application/json'},body:'{}'})).catch(()=>{});
 if(consumer)await consumer.evaluate(()=>fetch(new URL('api/logout',location.href),{method:'POST',headers:{'Content-Type':'application/json'},body:'{}'})).catch(()=>{});
 if(browser)await browser.close()
}})().catch(e=>{console.error(String(e.stack).replaceAll(state.password,'[redacted]'));process.exit(1)});
