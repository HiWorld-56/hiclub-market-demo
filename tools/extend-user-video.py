#!/usr/bin/env python3
"""Insert actual robot/phone entry recordings into the same completed user tutorial."""
import json,subprocess,sys,shutil
from pathlib import Path
root=Path(sys.argv[1]).resolve();source=root/"source";robot=root/"robot"
mobile=json.loads((source/"state-public.json").read_text()).get("mode")=="mobile-consumer"
def run(*a):subprocess.run(a,check=True,stdout=subprocess.DEVNULL,stderr=subprocess.PIPE)
robot_filter="scale=1440:810,pad=1440:900:0:45,setsar=1"
for prefix in ["robot_list","robot_qr"]:
 lines=[line.split("\t") for line in (robot/(prefix+"-frames.tsv")).read_text().splitlines()]
 frames=[(float(t),robot/Path(f).name) for t,f in lines]
 if prefix=="robot_list":
  # Cut the final idle wait to the actual list frame recorded just afterwards.
  visible=robot/"robot_qr-0001.png"
  frames[-2:]=[(t,visible) for t,_ in frames[-2:]]
 assert len(frames)>5 and all(f.exists() for _,f in frames)
 concat=root/(prefix+".ffconcat")
 text="ffconcat version 1.0\n"
 for i,(t,f) in enumerate(frames):
  duration=max(.04,frames[i+1][0]-t) if i+1<len(frames) else .25
  text+=f"file '{f}'\nduration {duration:.6f}\n"
 text+=f"file '{frames[-1][1]}'\n";concat.write_text(text)
 run("ffmpeg","-nostdin","-y","-f","concat","-safe","0","-i",str(concat),"-vf",robot_filter,"-r","25","-an","-c:v","libx264","-preset","fast","-crf","18","-pix_fmt","yuv420p",str(source/(prefix+".mp4")))
 run("ffmpeg","-nostdin","-y","-i",str(robot/"robot_qr-0001.png" if prefix=="robot_list" else robot/(prefix+"_freeze.png")),"-vf",robot_filter,"-frames:v","1",str(source/(prefix+"-freeze.png")))
if not mobile:
 entry=root/"browser-entry";proof=json.loads((entry/"proof-public.json").read_text())
 assert proof["passed"] and not proof["TLSException"] and not proof["ignoreHTTPSErrors"]
 assert proof["decodedURL"]==proof["expectedURL"]
 shutil.copyfile(entry/proof["raw"],source/"browser_entry.webm")
 shutil.copyfile(entry/proof["freeze"],source/"browser-entry-freeze.png")
old=json.loads((source/"scenes.json").read_text())
old=[s for s in old if "key" in s]
assert len(old)==(11 if mobile else 9),"Expected original completed sources"
extra=[
 {"role":"a","link":0,"surface":"承销机器人屏幕","title":"终端用户：在机器人上打开“终端应用”","body":["在承销机器人首页点击“终端应用”。","列表是这台机器人配置的外部应用入口。","选择承销商自己的“邻里优选 · 演示店”。"],"pauseSeconds":18,"raw":"robot_list.mp4","freeze":"robot_list-freeze.png","anchors":[{"x":459,"y":268,"width":520,"height":51,"label":"选择本次演示的承销商店铺"}]},
 {"role":"a","link":0,"surface":"承销机器人屏幕","title":"终端用户：选中店铺，显示专属入口二维码","body":["机器人用原有二维码界面展示该店铺入口。","二维码对应的是承销商自己的浏览器应用。","机器人只展示入口，消费者账号与订单由店铺管理。"],"pauseSeconds":18,"raw":"robot_qr.mp4","freeze":"robot_qr-freeze.png","anchors":[{"x":560,"y":320,"width":315,"height":315,"label":"此二维码指向同一家邻里优选店铺"}]},
 {"role":"a","link":0,"surface":"系统识码 · 浏览器店铺","title":"终端用户：识别实机二维码，进入承销商店铺","body":["本次远程演示采用 Mac 系统识码，按真实二维码网址打开店铺。","这是承销商自己的终端应用，不需要先进入 HiClub。","接下来展示同一家店铺的注册、购买与领取流程。"],"pauseSeconds":20,"raw":"browser_entry.webm","freeze":"browser-entry-freeze.png","anchors":[]}
]
if mobile:extra=extra[:2]
scenes=old[:3]+extra+old[3:]
for i,s in enumerate(scenes,1):s["index"]=i
(source/"scenes.json").write_text(json.dumps(scenes,ensure_ascii=False,indent=2))
state=json.loads((source/"state-public.json").read_text());state["entryFlow"]=("actual robot UI -> decoded original QR URL -> mobile browser layout" if mobile else "actual robot UI -> macOS Vision QR recognition -> same retailer browser store");(source/"state-public.json").write_text(json.dumps(state,ensure_ascii=False,indent=2))
print(json.dumps({"scenes":len(scenes),"newEntryScenes":len(extra),"newPurchases":1 if mobile else 0}))
