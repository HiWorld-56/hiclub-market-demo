#!/usr/bin/env python3
"""Run on .64: independently query HiDID gRPC facts, no private key or backend account."""
import json,subprocess,sys,os
from pathlib import Path
root=Path(__file__).resolve().parents[1]
profile=os.environ.get("DEMO_PROFILE","dev")
if profile not in ["dev","prod"]:raise ValueError("环境无效")
refs=json.load(sys.stdin)
facts=[]
for ref in refs:
 payment=ref["payment"]
 cmd=[str(Path.home()/"go/bin/grpcurl"),*(["-cacert",str(root/"certs/hi-lan-ca.crt")] if profile=="dev" else []),"-protoset",sys.argv[1],"-d",json.dumps({"coin":payment["total"]["coin"]["name"],"hash":payment["txHash"]}),("hidid-grpc-api.mados.net:443" if profile=="prod" else "hidid-grpc-api.hi.lan:443"),"hi.did.Transfer/TxDetail"]
 result=subprocess.run(cmd,check=True,capture_output=True,text=True)
 fact=json.loads(result.stdout)
 assert fact["state"]=="success" and fact["amount"]==payment["total"]["amount"],fact
 assert fact["from"]==payment["fromAddress"] and fact["to"]==payment["toAddress"],fact
 facts.append({"kind":ref["kind"],"orderId":ref["orderId"],"hash":payment["txHash"],"fact":fact})
print(json.dumps({"passed":True,"count":len(facts),"facts":facts},ensure_ascii=False,indent=2))
