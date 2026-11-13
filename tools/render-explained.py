#!/usr/bin/env python3
"""Native 1920x1080 explanatory edit. Captured pixels remain 1:1; pauses are explicit still frames."""
from pathlib import Path
from PIL import Image,ImageDraw,ImageFont
import json,subprocess,math,sys,html,hashlib
source=Path(sys.argv[1]).resolve();out=Path(sys.argv[2]).resolve();fontfile=Path(sys.argv[3]).resolve()
out.mkdir(parents=True,exist_ok=True)
USER_FACING='--user-facing' in sys.argv
state=json.loads((source/'state-public.json').read_text());scenes=json.loads((source/'scenes.json').read_text())
W,H,TOP,MAIN=1920,1080,180,1440
MOBILE_LAYOUT=state.get('mode')=='mobile-consumer'
PHONE_X,PHONE_Y=505,20
colors={'a':'#087F73','b':'#2563EB','c':'#7C3AED','d':'#C65316','all':'#203651'}
bg='#F2F5FA';ink='#172A43';muted='#687B93'
names={'a':'终端用户 a','b':'承销机器人 b','c':'供应机器人 c','d':'供应链 d'}
if USER_FACING:
 names={'a':'终端用户','d':'供应链人员','all':'两类使用者'}
 sub={'a':('手机终端 · 扫码、购买、领取' if MOBILE_LAYOUT else '浏览器店铺 · 注册、购买、领取'),'d':'供应后台 · 上传、补货、交付'}
else:
 sub={'a':'消费者 · 零售店','b':state['roles']['b'].get('name','b')+' · 机器人 .66','c':state['roles']['c'].get('name','c')+' · 机器人 .175','d':'演示供应链 B · 供货后台'}
font=lambda n:ImageFont.truetype(str(fontfile),n)
def wrap(draw,text,n,width):
 lines=[];line=''
 for ch in text:
  if ch=='\n':lines.append(line);line='';continue
  if line and ch not in '，。；：、！？）」』' and draw.textlength(line+ch,font=font(n))>width:lines.append(line);line=ch
  else:line+=ch
 if line:lines.append(line)
 return lines
def text(draw,xy,t,n=26,fill=ink,width=None,gap=10):
 x,y=xy
 for line in (wrap(draw,t,n,width) if width else t.split('\n')):
  draw.text((x,y),line,font=font(n),fill=fill);y+=n+gap
 return y
def arrow(d,a,b,color,width=4):
 d.line([a,b],fill=color,width=width)
 angle=math.atan2(b[1]-a[1],b[0]-a[0]);length=14
 p1=(b[0]-length*math.cos(angle-.48),b[1]-length*math.sin(angle-.48))
 p2=(b[0]-length*math.cos(angle+.48),b[1]-length*math.sin(angle+.48))
 d.polygon([b,p1,p2],fill=color)
def base(scene,paused=False):
 im=Image.new('RGBA',(W,H),(0,0,0,0));d=ImageDraw.Draw(im)
 d.rectangle((0,0,W,TOP),fill='#11263D')
 role=scene['role'];link=scene['link'];col=colors[role]
 if USER_FACING:
  text(d,(26,26),'HiClub 供销空间 · 使用演示',30,fill='white')
  text(d,(26,90),'开发示例数据 / 正式同版本 v0.1.2',23,fill='#BBCDE0')
  for r,x in [('d',700),('a',1320)]:
   c=colors[r];on=r==role or role=='all'
   d.rounded_rectangle((x,20,x+570,157),radius=18,fill='white',outline=c if on else '#CDD5E2',width=6 if on else 2)
   text(d,(x+24,36),names[r],33,fill=c if on else muted)
   text(d,(x+24,102),sub[r],22)
 else:
  xs=[20,540,1060,1580]
  for r,x in zip('abcd',xs):
   active=r==role or role=='all';c=colors[r]
   d.rounded_rectangle((x,18,x+320,158),radius=18,fill='#FFFFFF',outline=c if active else '#CDD5E2',width=6 if active else 2)
   d.ellipse((x+16,34,x+64,82),fill=c)
   d.text((x+30,36),r,font=font(31),fill='white')
   text(d,(x+80,33),names[r],29)
   text(d,(x+18,99),sub[r],22)
   if r in ('b','c'):text(d,(x+18,130),state['roles'][r]['did'][-13:],15,fill=muted)
  for i,(left,right) in enumerate([(360,520),(880,1040),(1400,1560)],1):
   active=link==i or role=='all';c=['#087F73','#2563EB','#C65316'][i-1] if active else '#718399'
   arrow(d,(left,83),(right,83),c,6);arrow(d,(right,83),(left,83),c,6)
   d.ellipse(((left+right)//2-21,20,(left+right)//2+21,62),fill=c)
   d.text(((left+right)//2-8,23),str(i),font=font(26),fill='white')
   label=['零售 · 法币模拟','采购 · 真实代币','履约 · 供货交付'][i-1]
   width=d.textlength(label,font=font(18));d.text(((left+right-width)/2,117),label,font=font(18),fill='white')
 d.rectangle((MAIN,TOP,W,H),fill=bg)
 d.rectangle((0,TOP,MAIN-1,H-1),outline=col,width=4)
 if scene.get('mobileView'):
  d.rounded_rectangle((PHONE_X-12,TOP+PHONE_Y-12,PHONE_X+442,TOP+PHONE_Y+872),radius=30,outline='#142239',width=12)
  d.rounded_rectangle((PHONE_X+170,TOP+6,PHONE_X+260,TOP+12),radius=3,fill='#142239')
  text(d,(70,390),'终端用户',36,fill=col)
  text(d,(70,454),'手机浏览器',32)
  text(d,(70,516),'竖屏 430 × 860',25,fill=muted)
  text(d,(70,570),'真实响应式页面',25,fill=muted)
  text(d,(70,624),'设备视图录制',23,fill=muted)

 x=1474;y=210
 text(d,(x,y),'当前屏幕对应',21,fill=muted);y+=40
 text(d,(x,y),names.get(role,'四个角色'),35,fill=col);y+=58
 y=text(d,(x,y),scene['title'],27,width=410,gap=8)+22
 d.rounded_rectangle((x,y,x+410,y+50),radius=10,fill=col if paused else '#DCE5F4')
 text(d,(x+16,y+8),'画面已暂停 · 阅读讲解' if paused else '正在实际操作',25,fill='white' if paused else ink)
 y+=82
 if paused:
  for line in scene['body']:
   d.ellipse((x,y+10,x+8,y+18),fill=col)
   y=text(d,(x+22,y),line,25,width=388,gap=12)+15
  text(d,(x,1010),'读完后可继续下一步',21,fill=muted)
 else:
  if USER_FACING:
   text(d,(x,y),'本段操作',24,fill=muted);y+=48
   text(d,(x,y),scene.get('surface', '供应后台' if role=='d' else '消费者店铺'),35,fill=col);y+=70
   text(d,(x,y),'只展示这两类使用者的实际界面',24,width=410)
  else:
   labels={1:('1','a ↔ b','零售下单 / 模拟人民币'),2:('2','b ↔ c','机器人采购 / 真实代币'),3:('3','c ↔ d','供应链供货 / 履约')}
   n,pair,label=labels.get(link,('','a ↔ b ↔ c ↔ d','先看角色与三个环节'))
   text(d,(x,y),'当前环节 '+n,24,fill=muted);y+=48
   text(d,(x,y),pair,42,fill=col);y+=70
   text(d,(x,y),label,24,width=410)
  text(d,(x,920),'操作后会定格讲解',23,fill=muted)
  text(d,(x,1009),'演示指引 / 非产品界面',18,fill=muted)
 return im
def frozen(scene):
 shot=Image.open(source/scene['freeze']).convert('RGBA')
 expected=(430,860) if scene.get('mobileView') else (1440,900);assert shot.size==expected,shot.size
 im=Image.new('RGBA',(W,H),'#F2F5FA');im.alpha_composite(shot,(PHONE_X,TOP+PHONE_Y) if scene.get('mobileView') else (0,TOP));im.alpha_composite(base(scene,True))
 d=ImageDraw.Draw(im);col=colors[scene['role']]
 anchors=[dict(a,x=a['x']+(PHONE_X if scene.get('mobileView') else 0),y=a['y']+(PHONE_Y if scene.get('mobileView') else 0)) for a in scene.get('anchors',[]) if a['width']>0 and a['height']>0]
 anchors=[a for a in anchors if 0<=a['x']<1440 and 0<=a['y']<900]
 for i,a in enumerate(anchors[:2]):
  x=max(6,a['x']-7);y=max(TOP+6,a['y']+TOP-6);x2=min(1434,x+a['width']+14);y2=min(1074,y+a['height']+12)
  ac=colors[a['label'][0]] if a['label'][0] in colors else col
  d.rounded_rectangle((x,y,x2,y2),radius=6,outline=ac,width=4)
  sy=912+i*53
  arrow(d,(1440,sy+16),((x+x2)/2,(y+y2)/2),ac,3)
  d.rounded_rectangle((1474,sy,1884,sy+42),radius=7,fill=ac)
  text(d,(1485,sy+6),a['label'],21,fill='white')
 return im.convert('RGB')
def intro():
 if USER_FACING:
  s={'role':'all','link':0,'title':'两类使用者，各自如何操作','body':['供应人员：上传、挂牌、补货、交付。','终端用户：注册、购买、领取、查单。','讲解时画面暂停，读完再继续。']}
  im=Image.new('RGBA',(W,H),'white');im.alpha_composite(base(s,True));d=ImageDraw.Draw(im)
  text(d,(55,235),'从供货到领取，完整走一遍',46)
  rows=[('1','供应链人员使用供应后台','注册登录 → 上传商品 → 挂牌 → 补货 → 交付','#C65316'),('2','终端用户使用手机店铺' if MOBILE_LAYOUT else '终端用户使用浏览器店铺','机器人二维码 → 手机竖屏店铺 → 注册与购买' if MOBILE_LAYOUT else '机器人展示店铺二维码 → 扫码进店 → 注册与购买','#087F73'),('3','演示范围与付款说明','开发示例 / 法币模拟成功 / 采购代币真实支付','#203651')]
  for i,(n,title,desc,c) in enumerate(rows):
   y=335+i*205
   d.rounded_rectangle((55,y,1385,y+170),radius=20,fill='#F2F5FA',outline=c,width=3)
   d.ellipse((80,y+40,155,y+115),fill=c);text(d,(105,y+47),n,44,fill='white')
   text(d,(195,y+27),title,37,fill=c);text(d,(195,y+95),desc,27)
  text(d,(60,1000),'本片不展开 HiClub 内部操作。交互版会自动暂停，读完点击继续。',25,fill=muted)
 else:
  s={'role':'all','link':0,'title':'先看清角色，再看操作','body':['a：消费者，从零售店下单。','b：承销机器人，负责采购付币。','c：供应机器人，负责供货收币。','d：供应链系统，负责实际交付。']}
  im=Image.new('RGBA',(W,H),'white');im.alpha_composite(base(s,True));d=ImageDraw.Draw(im)
  text(d,(55,235),'四个角色，三个明确环节',46)
  rows=[('1','a ↔ b  终端零售','人民币 0.99 元：Demo 模拟成功','#087F73'),('2','b ↔ c  机器人采购','b 向 c 支付 0.000001 APT：真实链上结算','#2563EB'),('3','c ↔ d  供应链履约','认款后由 d 发货；外部法币结算为模拟','#C65316')]
  for i,(n,title,desc,c) in enumerate(rows):
   y=335+i*205
   d.rounded_rectangle((55,y,1385,y+170),radius=20,fill='#F2F5FA',outline=c,width=3)
   d.ellipse((80,y+40,155,y+115),fill=c);text(d,(105,y+47),n,44,fill='white')
   text(d,(195,y+27),title,37,fill=c);text(d,(195,y+95),desc,27)
  text(d,(60,1000),'说明时画面定格；交互版会自动暂停，读完再点击“继续”。',26,fill=muted)

 return im.convert('RGB')
def run(cmd,log):
 with (out/log).open('w') as f:
  p=subprocess.run(cmd,stdout=f,stderr=f)
 if p.returncode:raise RuntimeError(log+': '+(out/log).read_text()[-1500:])
def probe(p):return json.loads(subprocess.check_output(['ffprobe','-v','error','-show_format','-show_streams','-of','json',str(p)]))
enc=['-c:v','libx264','-preset','fast','-crf','18','-threads','2','-pix_fmt','yuv420p','-r','25']
intro().save(out/'intro.png')
run(['ffmpeg','-nostdin','-y','-loop','1','-framerate','25','-i',str(out/'intro.png'),'-t','18',*enc,str(out/'intro.mp4')],'encode-intro.log')
playlist=[out/'intro.mp4'];timeline=[{'at':0,'end':18,'type':'pause','role':'all','link':0,'title':'四个角色与三个环节','body':['a：终端消费者；b：承销机器人；c：供应机器人；d：供应链后台。','1是零售，2是真实代币采购，3是供应链履约。'],'continueAt':18}]
if USER_FACING:
 timeline[0].update(title='供应人员与终端用户的使用演示',body=['供应人员：上传、补货和交付。终端用户：注册、购买和领取。','开发示例与正式同版本；法币模拟成功，采购使用真实代币。'])
clock=18.0
for scene in scenes:
 idx=f"{scene['index']:02d}";overlay=out/(idx+'-overlay.png');base(scene).save(overlay)
 native=probe(source/scene['raw'])['streams'][0];assert (native['width'],native['height'])==((430,860) if scene.get('mobileView') else (1440,900)),native
 rawout=out/(idx+'-play.mp4')
 filt='[0:v]setpts=PTS-STARTPTS,'+('pad=1440:900:505:20:color=0xF2F5FA,' if scene.get('mobileView') else '')+'pad=1920:1080:0:180:color=white[page];[page][1:v]overlay=0:0:shortest=1,setsar=1[v]'
 if '--reuse-play' not in sys.argv or not rawout.exists():
  run(['ffmpeg','-nostdin','-y','-threads','2',*(['-ss',str(scene['rawOffset'])] if 'rawOffset' in scene else []),'-i',str(source/scene['raw']),'-loop','1','-i',str(overlay),'-filter_complex_threads','1','-filter_complex',filt,'-map','[v]','-an',*(['-t',str(scene['rawDuration'])] if 'rawDuration' in scene else []),*enc,str(rawout)],idx+'-play.log')
 duration=float(probe(rawout)['format']['duration'])
 timeline.append({'at':clock,'end':clock+duration,'type':'play','role':scene['role'],'link':scene['link'],'title':scene['title']});clock+=duration;playlist.append(rawout)
 pause=max(scene.get('pauseSeconds',10),min(24,max(14,math.ceil(sum(map(len,scene['body']))/5)+4)))
 png=out/(idx+'-pause.png');frozen(scene).save(png);pauseout=out/(idx+'-pause.mp4')
 if '--reuse-pauses' not in sys.argv or not pauseout.exists():
  run(['ffmpeg','-nostdin','-y','-loop','1','-framerate','25','-i',str(png),'-t',str(pause),*enc,str(pauseout)],idx+'-pause.log')
 timeline.append({'at':clock,'end':clock+pause,'type':'pause','role':scene['role'],'link':scene['link'],'title':scene['title'],'body':scene['body'],'continueAt':clock+pause});clock+=pause;playlist.append(pauseout)
 print('rendered scene',scene['index'],scene['role'],scene['link'],flush=True)
(out/'concat.txt').write_text(''.join("file '"+str(p)+"'\n" for p in playlist))
meta=[';FFMETADATA1','title=HiClub '+('供销空间 两类用户使用演示' if USER_FACING else '商品市场 四角色三环节')+' 1080P']
for s in timeline:
 if s['type']=='play' or s['role']=='all':meta+=['[CHAPTER]','TIMEBASE=1/1000','START='+str(round(s['at']*1000)),'END='+str(round(s['end']*1000)),'title='+s['title']]
(out/'chapters.ffmeta').write_text('\n'.join(meta)+'\n')
final=out/'market-demo-1080p.mp4'
run(['ffmpeg','-nostdin','-y','-f','concat','-safe','0','-i',str(out/'concat.txt'),'-f','ffmetadata','-i',str(out/'chapters.ffmeta'),'-map','0:v:0','-map_metadata','1','-map_chapters','1','-c','copy','-movflags','+faststart',str(final)],'concat.log')
info=probe(final);assert (info['streams'][0]['width'],info['streams'][0]['height'])==(1920,1080)
(out/'timeline.json').write_text(json.dumps(timeline,ensure_ascii=False,indent=2));(out/'video-info.json').write_text(json.dumps(info,ensure_ascii=False,indent=2))
run(['ffmpeg','-nostdin','-v','error','-threads','2','-i',str(final),'-f','null','-'],'decode.log')
webm=out/'market-demo-1080p.webm'
run(['ffmpeg','-nostdin','-y','-i',str(final),'-an','-c:v','libvpx-vp9','-deadline','realtime','-cpu-used','8','-row-mt','1','-threads','4','-crf','30','-b:v','0',str(webm)],'webm.log')
run(['ffmpeg','-nostdin','-v','error','-threads','2','-i',str(webm),'-f','null','-'],'webm-decode.log')
manifest={'resolution':[1920,1080],'duration':info['format']['duration'],'bytes':final.stat().st_size,'sha256':hashlib.sha256(final.read_bytes()).hexdigest(),'explanationPauses':sum(s['type']=='pause' for s in timeline),'rawUpscaled':False}
manifest['browserFallback']={'file':webm.name,'bytes':webm.stat().st_size,'sha256':hashlib.sha256(webm.read_bytes()).hexdigest()}
(out/'manifest.json').write_text(json.dumps(manifest,ensure_ascii=False,indent=2));print(json.dumps(manifest),flush=True)

template=Path(__file__).with_name('explained-player.html').read_text()
if USER_FACING:
 template=template.replace('HiClub 商品市场 · 四角色三环节','HiClub 供销空间 · 两类用户使用演示').replace('商品市场 · a / b / c / d 全链路演示','供销空间 · 供应人员与终端用户使用演示')
(out/'watch.html').write_text(template.replace('__TIMELINE_JSON__',json.dumps(timeline,ensure_ascii=False).replace('<','\\u003c')))
