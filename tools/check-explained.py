"""Read-only original-order verification for the explained recording; no payment calls."""
from scenario import *
import hashlib
run=sys.argv[1]
root=ROOT/'recordings-1080p'/run
state=json.loads((root/'state.json').read_text())
r=client('retail');d=client('supplier:b')
try:
 orders=r('/retail/orders')
 order=next(o for o in orders if o['id']==state['retailOrderId'])
 assert order['retailPaid'] and order['unitCents']==99 and order['quantity']==1
 assert len(order['purchases'])==1
 p=order['purchases'][0]
 assert p['id']==state['purchaseOrderId'] and p['status']=='PRODUCT_PURCHASE_STATUS_COMPLETE'
 assert p['buyer']['did']==state['roles']['b']['did'] and p['supplier']['did']==state['roles']['c']['did']
 assert p['line']['product']['id']==state['productId'] and p['line']['quantity']=='1'
 assert p['payment']['txHash']==state['payment']['txHash']
 jobs=d('/supplier/b/jobs')
 job=next(j for j in jobs if j.get('order',{}).get('id')==p['id'])
 assert job['fulfillment']['status']=='PRODUCT_FULFILLMENT_STATUS_COMPLETE'
 retail=[f for f in r('/retail/fiat') if f['reference']==order['id']]
 supply=[f for f in d('/supplier/b/fiat') if f['reference']==p['id']]
 assert len(retail)==1 and retail[0]['amountCents']==99 and retail[0]['simulated']
 assert len(supply)==1 and supply[0]['amountCents']==30 and supply[0]['simulated']
 stock=None
 for page in range(1,11):
  rows=d('/supplier/b/products?page='+str(page))
  stock=next((x['item']['stock'] for x in rows if x['item']['product']['id']==state['productId']),None)
  if stock or len(rows)<20:break
 assert stock and stock.get('available')=='2' and stock.get('shipped')=='1',stock
 storage=json.loads((root/'consumer-state.json').read_text())
 cookie=next(c for c in storage['cookies'] if c['name']=='market_demo_consumer')
 req=urllib.request.Request(BASE+'/shop/download?id='+order['id'],headers={'Cookie':cookie['name']+'='+cookie['value']})
 with urllib.request.urlopen(req,context=TLS,timeout=30) as response:data=response.read()
 digest=hashlib.sha256(data).hexdigest()
 assert digest==state['artifactSHA256'] and p['id'].encode() in data
 public={'passed':True,'run':run,'roles':state['roles'],'productId':state['productId'],'retailOrderId':order['id'],'purchaseOrderId':p['id'],'purchaseStatus':p['status'],'payment':p['payment'],'stock':stock,'retailFiat':retail,'supplyFiat':supply,'artifactSHA256':digest,'checks':['single-original-purchase','buyer-b-supplier-c','retail-99cents-simulated','supply-30cents-simulated','complete-digital-delivery','stock-2-remaining-1-shipped','same-consumer-download-sha256']}
 (root/'business-public.json').write_text(json.dumps(public,ensure_ascii=False,indent=2))
 print('PASS',json.dumps(public,ensure_ascii=False))
finally:
 r('/logout',{'role':'retail'});d('/logout',{'role':'supplier:b'})
 for name in ['retail','supplier-b']:
  p=ROOT/('cookies-'+name+'.txt')
  if p.exists():p.unlink()
