#!/usr/bin/env python3
"""Only controlled dev fixtures; explicit confirm commands can spend real minimum tokens."""
import http.cookiejar,json,ssl,urllib.request,urllib.error,uuid,time,sys,os
from pathlib import Path
PROFILE=os.environ.get("DEMO_PROFILE","dev")
if PROFILE not in ["dev","prod"]:raise ValueError("环境无效")
ROOT=Path.home()/(".config/hi/product-market-demo"+("-prod" if PROFILE=="prod" else ""))
CONFIG=json.loads((ROOT/"config.json").read_text())
BASE=CONFIG["publicUrl"]+"/api"
assert CONFIG["marketUrl"]==("https://hiclub-http-api.mados.net" if PROFILE=="prod" else "https://hiclub-http-api.hi.lan")
TLS=ssl.create_default_context(cafile=str(Path(__file__).resolve().parents[1]/"certs/hi-lan-ca.crt"))
STATEFILE=ROOT/"scenario.json"
STATE=json.loads(STATEFILE.read_text()) if STATEFILE.exists() else {}
def save():
 STATEFILE.write_text(json.dumps(STATE,ensure_ascii=False,indent=2));STATEFILE.chmod(0o600)
def client(role):
 jar=http.cookiejar.MozillaCookieJar(str(ROOT/("cookies-"+role.replace(":","-")+".txt")))
 if Path(jar.filename).exists():jar.load(ignore_discard=True,ignore_expires=True)
 opener=urllib.request.build_opener(urllib.request.HTTPSHandler(context=TLS),urllib.request.HTTPCookieProcessor(jar))
 def call(path,body=None,expect=True):
  data=None if body is None else json.dumps(body).encode()
  req=urllib.request.Request(BASE+path,data,{"Content-Type":"application/json"})
  try:
   with opener.open(req,timeout=90) as r:out=json.load(r)
  except urllib.error.HTTPError as e:out=json.loads(e.read())
  jar.save(ignore_discard=True,ignore_expires=True);Path(jar.filename).chmod(0o600)
  if expect and "error" in out:raise RuntimeError(path+": "+out["error"])
  return out
 if role=="consumer":call("/shop/session",{})
 else:
  o=CONFIG["retail"] if role=="retail" else CONFIG["suppliers"][role.split(":")[1]]
  call("/login",{"role":role,"username":o["username"],"password":o["password"]})
 return call
def slot_product(kind):
 return STATE["products"][kind]
def setup():
 retail=client("retail")
 coin=next(c for c in retail("/coins")["list"] if c["name"]=="APT")
 products=STATE.setdefault("products",{})
 for kind,provider in [("physical","a"),("digital","b")]:
  supply=client("supplier:"+provider);state=products.setdefault(kind,{})
  state.setdefault("requestUuid",str(uuid.uuid4()));save()
  upload={"info":{"name":"闭环演示·"+("陶瓷杯" if kind=="physical" else "数字凭证"),"customId":"DEMO-000-"+kind.upper(),"images":[{"url":"https://product-supplier.hi.lan/demo/images/"+("mug" if kind=="physical" else "digital")+".svg"}],"pricing":{"cnyAmount":"1.00","digital":{"coin":coin,"amount":"0.000001"}}},"quantity":"10","fulfillment":{"type":"PRODUCT_DELIVERY_TYPE_"+kind.upper()}}
  detail={"version":"1","sections":[{"title":"商品介绍","text":"由独立供应链 "+provider.upper()+" 提供的闭环演示商品。"},{"title":"交付方式","text":"演示实物物流，不寄送真实货物。" if kind=="physical" else "生成数字兑换凭证，投递至Demo收件箱，不发送外部邮件。"}]}
  req={"requestUuid":state["requestUuid"],"products":[{"upload":upload,"detail":detail,"supplyCents":30}]}
  if "id" not in state:
   a=supply("/supplier/"+provider+"/upload",req);state["id"]=a[0]["product"]["id"];state["provider"]=provider;save()
  supply("/supplier/"+provider+"/product-action",{"id":state["id"],"action":"publish"})
  retail("/retail/join",{"id":state["id"]})
  retail("/retail/catalog",{"productId":state["id"],"unitCents":199 if kind=="physical" else 99,"enabled":True})
  print(kind,state["id"],"ready")
 print("SETUP PASSED")
def buy(slot):
 consumer=client("consumer");kind="digital" if slot=="digital" else "physical"
 row=STATE.setdefault("orders",{}).setdefault(slot,{})
 row.setdefault("requestUuid",str(uuid.uuid4()));save()
 target={"digital":{"email":"demo-consumer@example.com"}} if kind=="digital" else {"physical":{"name":"演示收件人","phone":"13800000000","country":"中国","region":"浙江省杭州市","address":"演示地址，无真实寄件"}}
 req={"requestUuid":row["requestUuid"],"productId":slot_product(kind)["id"],"quantity":1,"target":target}
 first=consumer("/shop/checkout",req);again=consumer("/shop/checkout",req)
 assert first["id"]==again["id"]
 row["id"]=first["id"];save()
 print(slot,row["id"],"retail simulated paid, duplicate returns original")
def orders():
 retail=client("retail")
 data=retail("/retail/orders")
 for o in data:
  print(o["id"],[(p.get("id"),p.get("status"),p.get("payment",{}).get("txHash"),p.get("refund",{}).get("txHash")) for p in o.get("purchases",[])])
 return data
def confirm(slot):
 row=STATE["orders"][slot]
 retail=client("retail")
 data=retail("/retail/orders")
 original=next(o for o in data if o["id"]==row["id"])
 assert original["purchases"] and all(p["line"]["total"]["amount"]=="0.000001" and p["line"]["total"]["coin"]["name"]=="APT" for p in original["purchases"])
 # User-authorized development acceptance: only the frozen existing minimum-amount orders.
 retail("/retail/action",{"id":row["id"],"action":"confirm"})
 print(slot,"existing minimum-token purchase explicitly confirmed")
def deliver(slot,action):
 kind="digital" if slot=="digital" else "physical";provider=slot_product(kind)["provider"]
 retail=client("retail");o=next(o for o in retail("/retail/orders") if o["id"]==STATE["orders"][slot]["id"])
 assert len(o["purchases"])==1
 p=o["purchases"][0]
 client("supplier:"+provider)("/supplier/"+provider+"/deliver",{"id":p["id"],"action":action})
 print(slot,action,"saved")
def refund(slot):
 consumer=client("consumer")
 consumer("/shop/refund",{"id":STATE["orders"][slot]["id"]})
 print(slot,"refund requested")
def proof():
 r=client("retail");c=client("consumer")
 out={"orders":r("/retail/orders"),"retailFiat":r("/retail/fiat"),"consumerOrders":c("/shop/orders")}
 for p in ["a","b"]:
  s=client("supplier:"+p);out["supplier"+p]={"products":s("/supplier/"+p+"/products"),"jobs":s("/supplier/"+p+"/jobs"),"fiat":s("/supplier/"+p+"/fiat")}
 (ROOT/"proof.json").write_text(json.dumps(out,ensure_ascii=False,indent=2));(ROOT/"proof.json").chmod(0o600)
 print("proof saved privately; orders",len(out["orders"]))
if __name__=="__main__":
 command=sys.argv[1]
 if command=="setup":setup()
 elif command=="buy":buy(sys.argv[2])
 elif command=="confirm":confirm(sys.argv[2])
 elif command=="orders":orders()
 elif command=="deliver":deliver(sys.argv[2],sys.argv[3])
 elif command=="refund":refund(sys.argv[2])
 elif command=="finish-refund":client("retail")("/retail/action",{"id":STATE["orders"][sys.argv[2]]["id"],"action":"refund"});print("retail refund recorded")
 elif command=="proof":proof()
 else:raise SystemExit("unknown command")
