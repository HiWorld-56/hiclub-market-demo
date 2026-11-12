"""Real dev permission, stock idempotence, deliverable and chain checks. No new payments."""
from scenario import *
import http.cookiejar,concurrent.futures
def run():
 r=client("retail");a=client("supplier:a");b=client("supplier:b");c=client("consumer")
 pid=STATE["products"]["physical"]["id"]
 # Different role cookies cannot access the other supplier, including same-stall products.
 assert "error" in b("/supplier/a/products",expect=False)
 assert "error" in b("/supplier/b/product-action",{"id":pid,"action":"restock","requestUuid":str(uuid.uuid4()),"delta":1},expect=False)
 before=next(p["item"]["stock"]["available"] for p in a("/supplier/a/products") if p["item"]["product"]["id"]==pid)
 op=STATE.setdefault("restock",{"requestUuid":str(uuid.uuid4()),"id":pid,"action":"restock","delta":2});save()
 sendop={k:v for k,v in op.items() if k!="after"}
 first=a("/supplier/a/product-action",sendop)
 second=a("/supplier/a/product-action",sendop)
 assert first["stock"]["available"]==second["stock"]["available"]
 # At first execution only, record the exact expected increment.
 if "after" not in STATE["restock"]:
  assert int(first["stock"]["available"])==int(before)+2
  STATE["restock"]["after"]=first["stock"]["available"];save()
 orders=r("/retail/orders")
 proof={"checks":["same-stall-supplier-isolation","restock-idempotence"],"chain":[]}
 for slot in ["digital","physical","refund"]:
  local=next(o for o in orders if o["id"]==STATE["orders"][slot]["id"])
  assert len(local["purchases"])==1
  p=local["purchases"][0]
  assert p["buyer"]["did"]==CONFIG["retail"]["stall"]
  assert p["supplier"]["did"]==CONFIG["suppliers"]["a"]["stall"]
  expected="PRODUCT_PURCHASE_STATUS_REFUNDED" if slot=="refund" else "PRODUCT_PURCHASE_STATUS_COMPLETE"
  assert p["status"]==expected
  for name in ["payment"]+(["refund"] if slot=="refund" else []):
   payment=p[name]
   req=urllib.request.Request("https://hidid-http-api.hi.lan/hi.did.Transfer/TxDetail",json.dumps({"coin":"APT","hash":payment["txHash"]}).encode(),{"Content-Type":"application/json"})
   with urllib.request.urlopen(req,context=TLS,timeout=30) as response:result=json.load(response)
   assert not result.get("code",0),result
   fact=result.get("data",result)
   assert fact["state"]=="success",fact
   proof["chain"].append({"kind":slot+"-"+name,"orderId":p["id"],"payment":payment,"fact":fact})
 jar=http.cookiejar.MozillaCookieJar(str(ROOT/"cookies-consumer.txt"));jar.load(ignore_discard=True,ignore_expires=True)
 opener=urllib.request.build_opener(urllib.request.HTTPSHandler(context=TLS),urllib.request.HTTPCookieProcessor(jar))
 url=BASE+"/shop/download?id="+STATE["orders"]["digital"]["id"]
 with opener.open(url,timeout=30) as response:artifact=response.read().decode()
 assert "演示兑换码" in artifact and "未发送外部邮件" in artifact
 try:
  with urllib.request.urlopen(url,context=TLS,timeout=30) as response:raise AssertionError("anonymous artifact access")
 except urllib.error.HTTPError as e:assert e.code==400
 # Signed/authorized callback query retries preserve the original delivery result and ledger.
 p=next(o for o in orders if o["id"]==STATE["orders"]["digital"]["id"])["purchases"][0]
 payload={"requestId":"demo-check-retry","createdAt":str(int(time.time())),"getFulfillment":{"id":p["id"]}}
 def callback():
  req=urllib.request.Request(CONFIG["publicUrl"]+"/callback/b/fulfillment",json.dumps(payload).encode(),{"Content-Type":"application/json","Authorization":"Bearer "+CONFIG["suppliers"]["b"]["callbackToken"]})
  with urllib.request.urlopen(req,context=TLS,timeout=30) as response:return json.load(response)
 assert callback()==callback()
 consumer=c("/shop/orders")
 assert all("payment" not in p and "line" not in p for o in consumer for p in o["purchases"])
 assert next(o for o in consumer if o["id"]==STATE["orders"]["refund"]["id"])["retailRefunded"]
 proof["checks"]+=["three-original-market-outcomes","four-independent-chain-successes","authorized-digital-download","anonymous-download-denied","callback-query-idempotence","consumer-price-privacy","retail-refund-separate"]
 for provider in ["a","b"]:
  s=client("supplier:"+provider);jobs=s("/supplier/"+provider+"/jobs");ledger=s("/supplier/"+provider+"/fiat")
  assert len([f for f in ledger if f["direction"]=="supply-settlement"])==len(jobs)
  proof["supplier"+provider]={"jobs":len(jobs),"fiatEntries":len(ledger)}
 proof["retailFiat"]=r("/retail/fiat")
 (ROOT/"checks.json").write_text(json.dumps(proof,ensure_ascii=False,indent=2));(ROOT/"checks.json").chmod(0o600)
 print("PASS",", ".join(proof["checks"]))
if __name__=="__main__":run()
