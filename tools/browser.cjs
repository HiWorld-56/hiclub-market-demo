// Run on Mac mini, configured browser + private dev accounts. Never logs credentials.
const fs=require('fs'),path=require('path'),os=require('os');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const profile=process.env.DEMO_PROFILE||'dev';if(!['dev','prod'].includes(profile))throw Error('环境无效');
const root=path.join(os.homedir(),'.config/hi/product-market-demo'+(profile==='prod'?'-prod':''));
const cfg=JSON.parse(fs.readFileSync(path.join(root,'config.json')));
const publicURL=cfg.publicUrl;if(publicURL!==(profile==='prod'?'https://market-demo.mados.net/demo':'https://product-supplier.hi.lan/demo'))throw Error('入口与环境不符');
const dest=path.join(root,'screenshots');fs.mkdirSync(dest,{recursive:true,mode:0o700});
let browser;
(async()=>{
 browser=await chromium.launch({headless:true,ignoreDefaultArgs:['--hide-scrollbars'],executablePath:process.env.CHROMIUM_PATH});
 const ctx=await browser.newContext({viewport:{width:1440,height:1000}});
 const page=await ctx.newPage();const errors=[];
 page.on('pageerror',e=>errors.push(e.message));
 async function shot(name){await page.screenshot({path:path.join(dest,name+'.png'),fullPage:true,animations:'disabled'})}
 async function login(role,url){
  await page.goto(publicURL+'/'+url);await page.waitForLoadState('networkidle');
  const c=role==='retail'?cfg.retail:cfg.suppliers[role.split(':')[1]];
  if(await page.locator('#login-form').count()){
   await page.locator('[name=username]').fill(c.username);await page.locator('[name=password]').fill(c.password);
   await page.getByRole('button',{name:'登录',exact:true}).click();
   await page.locator('#login-form').waitFor({state:'detached'});
  }
  await page.waitForLoadState('networkidle');
 }
 await page.goto(publicURL+'/shop');await page.waitForLoadState('networkidle');
 await page.getByText('闭环演示·陶瓷杯',{exact:true}).waitFor();await shot('retail-shop');
 await page.getByRole('button',{name:'查看商品',exact:true}).first().click();await page.getByRole('dialog').waitFor();await shot('consumer-detail');
 await page.getByRole('button',{name:'立即购买',exact:true}).click();await page.getByRole('dialog').waitFor();await shot('consumer-checkout');
 await page.getByRole('button',{name:'取消',exact:true}).click();
 await login('retail','retail');await shot('reseller-selection');
 await page.getByRole('button',{name:'零售与采购订单',exact:true}).click();await page.locator('.tabs button.active').filter({hasText:'零售与采购订单'}).waitFor();await shot('reseller-orders');
 await login('supplier:a','supplier/a');await shot('supplier-products');
 await page.getByRole('button',{name:'＋ 上传商品',exact:true}).click();await page.getByRole('dialog').waitFor();await shot('supplier-upload');
 await page.setViewportSize({width:1024,height:600});
 await page.getByRole('dialog').evaluate(e=>e.scrollTop=e.scrollHeight);
 const footer=page.getByRole('button',{name:'上传入库',exact:true});await footer.scrollIntoViewIfNeeded();
 const box=await footer.boundingBox();if(!box||box.y+box.height>601)throw Error('upload confirm clipped');
 await shot('supplier-upload-short');
 await page.getByRole('button',{name:'取消',exact:true}).click();
 await page.setViewportSize({width:1440,height:1000});
 await page.getByRole('button',{name:'交付订单',exact:true}).click();await page.locator('.tabs button.active').filter({hasText:'交付订单'}).waitFor();await shot('supplier-orders');
 await page.getByRole('button',{name:'模拟法币账',exact:true}).click();await page.locator('.tabs button.active').filter({hasText:'模拟法币账'}).waitFor();await shot('supplier-fiat');
 await page.setViewportSize({width:390,height:844});await page.goto(publicURL+'/shop');await page.waitForLoadState('networkidle');await shot('retail-mobile');
 if(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1))throw Error('mobile page horizontal overflow');
 if(errors.length)throw Error(errors.join(';'));
 console.log('PASS real deployed role pages, detail/checkout, short upload dialog, mobile width; screenshots',dest);
 await browser.close();
})().catch(e=>{console.error(e.message.split('Call log:')[0]);process.exitCode=1}).finally(async()=>{if(browser)await browser.close()});
