// Publish only an already verified public video, through the Mini's normal Outline session.
const fs=require('fs'),path=require('path'),os=require('os'),crypto=require('crypto');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const dir=path.resolve(process.argv[2]||'');
const id='57f31247-ca54-440a-a92b-9a3b8a5fc1c5',parent='d3809939-e416-4979-a3a6-1951c4ae885c';
const base='https://docs.mados.net',docURL=base+'/doc/hiclub-NbBnp31upQ';
const run=JSON.parse(fs.readFileSync(path.join(dir,'proof-public.json'))).run;
if(!/^\d{8}-\d{6}$/.test(run||''))throw Error('缺少原录制ID');
const privateDir=path.join(os.homedir(),'.config/hi/market-commerce-dev/recordings-users',run);
const checkpoint=path.join(privateDir,'outline-upload-private.json');
const markdown=d=>d.textMarkdown||d.text;
const sum=b=>crypto.createHash('sha256').update(b).digest('hex');
(async()=>{
 const manifest=JSON.parse(fs.readFileSync(path.join(dir,'manifest.json'))),proof=JSON.parse(fs.readFileSync(path.join(dir,'player-proof.json')));
 const file=path.join(dir,'market-demo-1080p.mp4'),bytes=fs.readFileSync(file);
 if(!proof.passed||proof.autoPausePoints!==14||sum(bytes)!==manifest.sha256)throw Error('视频或播放器未通过');
 const duration=Math.round(Number(manifest.duration)),minutes=Math.floor(duration/60),seconds=String(duration%60).padStart(2,'0');
 const textLine='约'+minutes+'分'+seconds+'秒，包含机器人首页 → 终端应用列表 → 承销商自己的店铺二维码 → 手机竖屏店铺 → 注册、浏览商品、下单、查单和领取，以及供应人员的上传、补货和交付。终端全程采用 430×860 手机浏览器设备视图录制，供应后台保持桌面布局；说明时画面定格，不展开 HiClub 后台内部操作。画面使用开发示例数据，与正式同版本 v0.1.2；人民币支付模拟成功，本次采购实际支付 0.000001 APT。';
 const method='录制方式：机器人片段来自实际硬件机器人；系统读取同一个实机二维码并在手机浏览器设备视图打开原店铺。终端片段展示真实响应式页面与触屏操作，不是实体手机摄像头扫码录像。';
 const b=await chromium.launch({headless:true,executablePath:process.env.CHROMIUM_PATH});
 try{
 const context=await b.newContext({storageState:path.join(os.homedir(),'.config/hi/product-market-demo-prod/outline-browser-state.json'),viewport:{width:1440,height:1000}});
 const p=await context.newPage();await p.goto(docURL);await p.locator('body').waitFor();await p.waitForTimeout(1500);
 async function csrf(){return p.evaluate(()=>{const c=document.cookie.split('; ').find(c=>/^(?:__Host-)?csrfToken=/.test(c));if(!c)throw Error('没有正常 CSRF 会话');return decodeURIComponent(c.slice(c.indexOf('=')+1))})}
 async function api(route,data){const token=await csrf();return p.evaluate(async({route,data,token})=>{const r=await fetch('/api/'+route,{method:'POST',headers:{'Content-Type':'application/json','x-csrf-token':token},body:JSON.stringify(data)}),x=await r.json();if(!r.ok||!x.ok)throw Error(route+': '+r.status);return route==='documents.info'?(x.data.document||x.data):x.data},{route,data,token})}
 let doc=await api('documents.info',{id});
 if(doc.parentDocumentId!==parent||!markdown(doc).includes('使用演示视频'))throw Error('目标文档不匹配');
 let cp=fs.existsSync(checkpoint)?JSON.parse(fs.readFileSync(checkpoint)):{attachmentId:crypto.randomUUID(),sha256:manifest.sha256};
 if(cp.sha256!==manifest.sha256)throw Error('检查点属于另一成片');
 const save=()=>fs.writeFileSync(checkpoint,JSON.stringify(cp),{mode:0o600});save();
 if(!cp.created){cp.created=await api('attachments.create',{id:cp.attachmentId,documentId:id,name:'供销空间-手机端完整流程-1080P.mp4',contentType:'video/mp4',size:bytes.length});save()}
 const u=cp.created;
 if(!cp.uploaded){
  const r=await context.request.post(new URL(u.uploadUrl,base).href,{headers:{'x-csrf-token':await csrf()},multipart:{...u.form,file:{name:'供销空间-手机端完整流程-1080P.mp4',mimeType:'video/mp4',buffer:bytes}}});
  if(!r.ok())throw Error('附件上传失败 '+r.status());cp.uploaded=true;save();
 }
 const url=new URL(u.attachment.url,base).href;
 doc=await api('documents.info',{id});let text=markdown(doc);
 const old='https://docs.mados.net/api/attachments.redirect?id=5929ad84-7111-47d8-a9b9-10477e00cd21';
 if(!text.includes(old)&&!text.includes(url))throw Error('旧视频入口已变化，请核对再发布');
 text=text.replaceAll(old,url);
 const lines=text.split('\n');let updated=false;
 for(let i=0;i<lines.length;i++){
  if(/^约\d+分\d+秒，包含机器人首页/.test(lines[i])){lines[i]=textLine;updated=true}
  else if(/^(录制方式：|入口片段采用Mac系统|本片入口采用Mac系统)/.test(lines[i]))lines[i]=method;
 }
 if(!updated)throw Error('视频说明段落未匹配');
 text=lines.join('\n');if(!text.includes(method))text=text.replace(textLine,textLine+'\n\n'+method);
 await api('documents.update',{id,text,publish:true});
 const check=await api('documents.info',{id});if(!markdown(check).includes(url)||!markdown(check).includes(textLine)||check.parentDocumentId!==parent)throw Error('文档回读不一致');
 const downloaded=await context.request.get(url);if(!downloaded.ok()||sum(await downloaded.body())!==manifest.sha256)throw Error('在线附件回读不一致');
 await p.reload();const heading=p.getByRole('heading',{name:/使用演示视频/});await heading.waitFor();await heading.scrollIntoViewIfNeeded();await p.waitForTimeout(1000);
 if(!await p.getByText(textLine,{exact:true}).isVisible())await p.getByText(textLine,{exact:true}).scrollIntoViewIfNeeded();
 if(!await p.locator('a').filter({hasText:/1080|视频|演示/}).count())throw Error('缺少视频链接');
 await p.screenshot({path:path.join(dir,'outline-visible.png')});
 const receipt={passed:true,documentId:id,documentURL:docURL,attachmentId:cp.attachmentId,attachmentURL:url,bytes:bytes.length,sha256:manifest.sha256,actualPageVisible:true,mode:'mobile-consumer',mobileViewport:[430,860],physicalPhone:false,duration:Number(manifest.duration),description:textLine,method};
 fs.writeFileSync(path.join(dir,'outline-public.json'),JSON.stringify(receipt,null,2));
 fs.unlinkSync(checkpoint);console.log(JSON.stringify(receipt));
 }finally{await b.close()}
})().catch(e=>{console.error(e.message);process.exitCode=1});
