const fs=require('fs'),path=require('path'),os=require('os');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const dir=process.argv[2];if(!dir)throw Error('需要本地公开成片目录');
(async()=>{
 const b=await chromium.launch({headless:true,executablePath:process.env.CHROMIUM_PATH});
 try{
 const p=await b.newPage({viewport:{width:1920,height:1080}}),errors=[];
 p.on('pageerror',e=>errors.push(e.message));
 await p.goto('file://'+path.resolve(dir,'watch.html'));
 await p.waitForFunction(()=>document.querySelector('video').readyState>=1,null,{timeout:15000});
 const info=await p.locator('video').evaluate(v=>({width:v.videoWidth,height:v.videoHeight,duration:v.duration}));
 if(info.width!==1920||info.height!==1080)throw Error('非1080P成片');
 const timeline=JSON.parse(fs.readFileSync(path.join(dir,'timeline.json')));
 for(const s of timeline.filter(x=>x.type==='pause')){
  console.log('CHECK PAUSE',s.role,s.link,s.at);
  await p.locator('video').evaluate(async(v,t)=>{v.currentTime=t;await new Promise((r,j)=>{v.addEventListener('seeked',r,{once:true});setTimeout(()=>j(Error('seek timeout')),12000)});await v.play()},s.at+.02);
  await p.waitForFunction(()=>!document.querySelector('#prompt').hidden&&document.querySelector('video').paused);
  const t=await p.locator('video').evaluate(v=>v.currentTime);
  if(t<s.at||t>s.end)throw Error('没有停在原讲解节点');
  await p.waitForTimeout(850);
  if(Math.abs(await p.locator('video').evaluate(v=>v.currentTime)-t)>.02)throw Error('讲解未真正暂停');
  if((s.role==='b'&&s.link===2)||s.role==='d')await p.screenshot({path:path.join(dir,'player-verified.png')});
  await p.locator('#continue').click();
  await p.waitForFunction(t=>document.querySelector('#prompt').hidden&&document.querySelector('video').currentTime>=t-.08,s.continueAt);
  const ended=s.continueAt>=info.duration-.1;
  if(!ended&&await p.locator('video').evaluate(v=>v.paused))throw Error('点击继续未恢复播放');
  if(ended&&!await p.locator('video').evaluate(v=>v.paused))throw Error('末章完成后应停在结尾');
 }
 if(errors.length)throw Error(errors.join(';'));
 const proof={passed:true,media:info,source:await p.locator('video').evaluate(v=>v.currentSrc.split('/').pop()),autoPausePoints:timeline.filter(x=>x.type==='pause').length,realPauseVerified:true,continueVerified:true,finalChapterCompletesWithoutRestart:true};
 fs.writeFileSync(path.join(dir,'player-proof.json'),JSON.stringify(proof,null,2));console.log(JSON.stringify(proof));
 }finally{await b.close()}
})().catch(e=>{console.error(e.message);process.exitCode=1});
