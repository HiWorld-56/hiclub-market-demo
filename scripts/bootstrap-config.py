#!/usr/bin/env python3
"""Run on Mac mini; create private operator logins, leaving Club credentials and robots for users."""
from pathlib import Path
import json,secrets,os,shutil
root=Path.home()/".config/hi/product-market-demo-prod"
root.mkdir(parents=True,exist_ok=True);root.chmod(0o700)
p=root/"config.json"
if p.exists():
 c=json.loads(p.read_text())
 assert c["marketUrl"]=="https://hiclub-http-api.mados.net" and c["publicUrl"]=="https://market-demo.mados.net/demo"
else:
 def operator(name,supplier=False):
  x={"username":name,"password":secrets.token_urlsafe(24),"apiKey":"","stall":""}
  if supplier:x["callbackToken"]=secrets.token_urlsafe(32)
  return x
 c={"listen":":19580","publicUrl":"https://market-demo.mados.net/demo","marketUrl":"https://hiclub-http-api.mados.net","database":"/data/demo.db","caFile":"","retail":operator("retail"),"suppliers":{"a":operator("supply-a",True),"b":operator("supply-b",True)}}
 p.write_text(json.dumps(c,ensure_ascii=False,indent=2));p.chmod(0o600)
lines=["HiClub 商品市场生产Demo经营账号","只交给参与本轮演示的测试团队，不放到公开文档。",""]
for label,url,x in [("承销运营","retail",c["retail"])]+[("供应链"+k.upper(),"supplier/"+k,v) for k,v in c["suppliers"].items()]:
 lines.extend([label,c["publicUrl"]+"/"+url,"账号："+x["username"],"密码："+x["password"],""])
lines.append("登录后点击连接设置，填写自己的HiClub用户API Key并选择本人硬件机器人。")
a=root/"access.txt";a.write_text("\n".join(lines)+"\n");a.chmod(0o600)
dest=Path.home()/"Downloads/HiClub商品市场演示"
dest.mkdir(parents=True,exist_ok=True)
out=dest/"生产测试账号.txt";shutil.copyfile(a,out);out.chmod(0o600)
print("Private production operator logins prepared; no Club key or robot preconfigured.")
