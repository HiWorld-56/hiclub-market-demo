'use strict';
const app=document.querySelector('#app'),dlg=document.querySelector('#dialog'),dc=document.querySelector('#dialog-content');
const portal=window.marketPortal||null;
const base='/demo/api',path=location.pathname,assetRoot=portal?portal.assetRoot:'/demo/images/';
const provider=portal?portal.provider:path.startsWith('/demo/supplier/')?path.split('/').filter(Boolean)[2]:null;
const role=portal?portal.role:provider?'supplier:'+provider:path==='/demo/retail'?'retail':null;
const sessionKey=k=>portal?'commerce:'+portal.merchant.id+':'+portal.subject+':'+k:k;
const stateGet=k=>sessionStorage.getItem(sessionKey(k));
const stateSet=(k,v)=>sessionStorage.setItem(sessionKey(k),v);
const stateRemove=k=>sessionStorage.removeItem(sessionKey(k));
let tab=role?'products':'catalog',page=1,coins=[],data=[],catalog=[],busy=false,stall='',connection=null,connectionRobots=[],connectionPage=1,connectionHasMore=false;
const esc=v=>String(v??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const money=c=>'¥'+(Number(c)/100).toFixed(2);
const help=t=>'<span class="help" title="'+esc(t)+'" tabindex="0">!</span>';
const badge=(text,cl='')=>'<span class="badge '+cl+'">'+esc(text)+'</span>';
const image=(url,cls='')=>'<img class="'+cls+'" alt="" src="'+esc(/^https:\/\//.test(url||'')||String(url).startsWith('/demo/')||String(url).startsWith('/commerce/')?url:assetRoot+'digital.svg')+'" loading="lazy">';
const action=(a,label,id='',cl='')=>'<button type="button" '+(cl==='disabled'?'disabled ':'')+'class="'+cl+'" data-action="'+a+'" data-id="'+esc(id)+'">'+label+'</button>';
const labels={APPROVAL:'待确认采购',PAYMENT:'代币付款处理中',FULFILLMENT:'待交付',COMPLETE:'已完成',CANCELLED:'已取消',REVIEW:'待核查',REFUND_REQUESTED:'待供货方退款',REFUND_PAYMENT:'代币退款处理中',REFUNDED:'已退代币',PENDING:'等待接单',ACCEPTED:'已接单',SHIPPED:'已发货',FAILED:'交付失败'};
const short=s=>String(s||'').replace(/^PRODUCT_PURCHASE_STATUS_|^PRODUCT_DELIVERY_STATUS_|^PRODUCT_FULFILLMENT_STATUS_|^SETTLEMENT_PAYMENT_STATUS_/,'');
const label=s=>labels[short(s)]||short(s)||'尚未提交';
const type=t=>t==='PRODUCT_DELIVERY_TYPE_PHYSICAL'?'实物商品':'数字商品';
const idline=id=>'<div class="mono">'+esc(id)+'</div>';
function toast(t){const el=document.querySelector('#toast');el.textContent=t;el.classList.add('show');setTimeout(()=>el.classList.remove('show'),4200)}
async function api(p,body){const res=await fetch(portal?portal.apiPath(p):base+p,{method:body===undefined?'GET':'POST',headers:body===undefined?{}:{'Content-Type':'application/json'},body:body===undefined?undefined:JSON.stringify(body)});const x=await res.json();if(!res.ok||x.error)throw Error(x.error||'请求未完成');return x}
function heading(title,tools=''){return '<div class="pagehead"><div><div class="eyebrow">'+(provider?'SUPPLY WORKSPACE':role?'RETAIL WORKSPACE':'THE NEIGHBOURHOOD SHOP')+'</div><h1>'+title+'</h1></div><div class="actions">'+tools+'</div></div>'}
function shell(content){if(portal)content=portal.decorate(content);app.innerHTML='<main class="wrap">'+content+'<div class="footer">'+(portal?'Hi 供销空间':'HiClub Market Lab')+' · '+esc(window.demoVersion||'')+' · '+esc(window.demoEnvironment||'')+'</div></main>'}
function modal(title,body,footer=''){dc.innerHTML='<div class="dialog-head"><h2>'+title+'</h2>'+action('close','✕','','subtle')+'</div><div class="dialog-body">'+body+'</div><div id="form-error"></div><div class="dialog-foot">'+action('close','取消')+footer+'</div>';dlg.showModal()}
function field(label,name,value='',attrs=''){return '<div class="field"><label for="'+name+'">'+label+'</label><input id="'+name+'" name="'+name+'" value="'+esc(value)+'" '+attrs+'></div>'}
function formValues(){return Object.fromEntries(new FormData(dc.querySelector('form')).entries())}
function cents(s){if(!/^(0|[1-9][0-9]*)(\.[0-9]{1,2})?$/.test(s))throw Error('人民币金额最多两位小数');const [a,b='']=s.split('.');return Number(a)*100+Number(b.padEnd(2,'0'))}
function pager(count){return '<div class="pagination">'+action('prev','← 上一页','',page<=1?'disabled':'')+'<span>第 '+page+' 页</span>'+action('next','下一页 →','',count<20?'disabled':'')+'</div>'}
function tabs(items){if(portal&&!role&&portal.merchant?.enabled===false)items=items.filter(x=>x[0]==='orders');return '<div class="tabs">'+items.map(([k,t])=>'<button data-tab="'+k+'" class="'+(tab===k?'active':'')+'">'+t+'</button>').join('')+'</div>'}
function productCell(p){return '<div class="cell-product">'+image(p.info?.images?.[0]?.url)+'<div><strong>'+esc(p.info?.name||'商品暂不可用')+'</strong>'+idline(p.id)+'</div></div>'}
function login(){if(portal){portal.login();return}shell('<div class="panel login"><div class="logo">Hi</div><h1>'+(provider?'供应链 '+esc(provider.toUpperCase())+' 后台':'承销运营')+'</h1><form id="login-form">'+field('账号','username','', 'autocomplete="username" required')+field('密码','password','','type="password" autocomplete="current-password" required')+'<div id="login-error" class="problem" hidden></div><button class="primary" type="submit">登录</button></form></div>')}
async function refresh(){
 if(busy)return;const y=scrollY;
 try{
  if(!role){if(path==='/demo/'||path==='/demo'){landing();return}
   if(tab==='catalog'){catalog=await api('/shop/catalog'+(portal?'?page='+page:''));renderShop()}else{data=await api('/shop/orders?page='+page);renderOrders(false)}
  }else if(provider){
   const me=await api('/supplier/'+provider+'/me');connection=me;stall=me.stall?.name||me.stall?.did||me.stallRef||'';
 if(!me.configured||tab==='settings'){tab='settings';renderConnection();return}
   data=await api('/supplier/'+provider+'/'+(tab==='products'?'products':tab==='orders'?'jobs':'fiat')+'?page='+page);renderSupplier()
  }else{
   const me=await api('/retail/me');connection=me;stall=me.stall?.name||me.stall?.did||me.stallRef||'';
 if(!me.configured||tab==='settings'){tab='settings';renderConnection();return}
   if(tab==='products')data=await api('/retail/own-listings?page='+page);
   else if(tab==='distributions')data=await api('/retail/distributions?page='+page);
   else if(tab==='market')data=await api('/retail/search?page='+page+'&keyword='+encodeURIComponent(stateGet('demo-search')||''));
   else data=await api('/retail/'+(tab==='orders'?'orders':tab==='catalog'?'catalog':'fiat')+'?page='+page);
   renderRetail()
  }
  scrollTo(0,y)
 }catch(e){if(/请先登录|会话已过期/.test(e.message)){login()}else{toast(e.message);if(!app.querySelector('main'))shell('<div class="problem">'+esc(e.message)+'</div>')}}
}
const connectionBase=()=>provider?'/supplier/'+provider:'/retail';
function connectionOptions(list,current=''){
 return '<option value="">选择本人的硬件机器人</option>'+list.map(v=>'<option value="'+esc(v.did)+'" '+(v.did===current?'selected':'')+'>'+esc(v.name||v.did)+' · '+esc(v.did)+'</option>').join('')
}
function renderConnection(){
 const current=connection?.stall?.did||connection?.stallRef||'';
 connectionRobots=connection?.stall?[connection.stall]:[];
 const options=connectionRobots.length?connectionOptions(connectionRobots,current):'<option value="'+esc(current)+'">'+(current?esc(current):'先验证用户API Key')+'</option>';
 shell(heading('连接设置'+help('使用本人HiClub用户API Key，机器人只从本人名下选择。不会保存到浏览器；已保存的密钥不会回显。'+(provider?'更换供货机器人前会下架本供应后台在原机器人上的挂牌；切回不会自动重新挂牌。':'')),(connection?.configured?action('back-business','返回经营'):'')+action('logout','退出登录'))+
 '<div class="panel"><form id="connection-form" method="post"><div class="field"><label for="connection-key">HiClub 用户 API Key '+help('在HiClub左侧“API Key 管理”创建本人凭据。留空可继续使用已配置的密钥。')+'</label><input id="connection-key" name="apiKey" type="password" autocomplete="new-password" spellcheck="false" '+(connection?.keyConfigured?'placeholder="已配置，留空保持原密钥"':'required placeholder="粘贴本人用户API Key"')+'></div><div class="actions">'+action('load-robots','验证并加载我的机器人')+'<a target="_blank" rel="noopener" href="'+(window.marketEnvironment==='prod'?'https://hiclub.mados.net':'https://hiclub.hi.lan')+'">打开 HiClub ↗</a></div><div class="field"><label for="connection-stall">'+(provider?'供货机器人 c':'承销机器人 b')+'</label><select id="connection-stall" name="stall" required>'+options+'</select></div><div class="actions">'+action('more-robots','加载更多机器人','','disabled')+'</div><div id="connection-error" class="problem" role="status"></div><div class="actions">'+action('save-connection','保存配置','','primary')+badge(connection?.configured?'已配置':'待配置',connection?.configured?'good':'warn')+'</div></form></div>')
}
async function connectionAction(a){
 if(a==='settings'){tab='settings';await refresh();return true}
 if(a==='back-business'){tab='products';await refresh();return true}
 if(!['load-robots','more-robots','save-connection'].includes(a))return null;
 const f=document.querySelector('#connection-form'),v=Object.fromEntries(new FormData(f).entries());
 if(a==='save-connection'&&!f.reportValidity())return false;
 document.querySelector('#connection-error').textContent='';
 if(a==='save-connection'){
  await api(connectionBase()+'/connection',{apiKey:v.apiKey,stall:v.stall});
  f.reset();connectionRobots=[];tab='products';toast('连接配置已保存');return true
 }
 if(!f.elements.apiKey.checkValidity()){f.elements.apiKey.reportValidity();return false}
 const next=a==='more-robots'?connectionPage+1:1;
 const result=await api(connectionBase()+'/robots',{apiKey:v.apiKey,page:next});
 connectionPage=next;connectionHasMore=result.hasMore;
 connectionRobots=a==='more-robots'?connectionRobots.concat(result.robots):result.robots;
 f.elements.stall.innerHTML=connectionOptions(connectionRobots,v.stall);
 document.querySelector('[data-action=more-robots]').disabled=!result.hasMore;
 if(!connectionRobots.length)document.querySelector('#connection-error').textContent='没有查到本人名下的硬件机器人';
 return true
}

function landing(){shell('<div class="hero landing"><div><div class="eyebrow">HICLUB · PRODUCT MARKET DEMO</div><h1>一笔订单，连起整条供销链。</h1><div class="tagline">终端零售 · 机器人采购 · 供应链交付</div></div><div class="hero-mark">a → d</div></div><div class="grid">'+[['shop','01','终端零售店','浏览商品与下单'],['retail','02','承销运营','选品、定价与采购'],['supplier/a','03','供应链 A','商品、补货与交付'],['supplier/b','04','供应链 B','多供应链独立经营']].map(([url,n,title,sub])=>'<a class="card role-card" href="/demo/'+url+'"><span class="roleicon">'+n+'</span><div><h2>'+title+'</h2><div class="muted">'+sub+' →</div></div></a>').join('')+'</div>')}
function renderShop(){shell('<div class="hero"><div><div class="eyebrow">CURATED BY YOUR ROBOT</div><h1>'+esc(portal?portal.merchant?.name:'发现好物，让机器人安排好一切。')+'</h1>'+badge('人民币模拟支付 · 采购代币真实结算')+'</div><div class="hero-mark">Hi.</div></div>'+tabs([['catalog','逛一逛'],['orders','我的订单']])+(catalog.length?'<div class="grid">'+catalog.map((v,i)=>{const l=v.listing,p=l?.product;return '<article class="card">'+image(p?.info?.images?.[0]?.url,'product-image')+'<div class="card-body"><div class="statusrow">'+badge(type(l?.fulfillment?.type))+(l?.purchasable?badge('可售 '+l.availableQuantity,'good'):badge('暂不可售','warn'))+'</div><h3>'+esc(p?.info?.name||v.productId)+'</h3><div class="price">'+(v.unitCents>0?money(v.unitCents):'暂未定价')+' <small>/ 件</small></div>'+action('detail','查看商品',i,'primary')+'</div></article>'}).join('')+'</div>':'<div class="empty">店家暂无待售商品。</div>')+(portal?pager(catalog.length):''))}
function progress(p){const s=short(p.status),f=p.fulfillment;return '<div class="progress-panel"><div class="statusrow">'+badge(label(p.status),['COMPLETE','REFUNDED'].includes(s)?'good':'warn')+'</div>'+(f?'<div class="muted">'+esc(label(f.status))+'</div>':'')+(f?.shipment?'<div>'+esc(f.shipment.carrier)+' · '+esc(f.shipment.trackingNumber)+'</div>':'')+(f?.reason?'<div class="muted">'+esc(f.reason)+'</div>':'')+(p.payment?'<div class="muted">采购：'+esc(p.line?.total?.amount)+' '+esc(p.line?.total?.coin?.name)+'</div>'+idline(p.payment.txHash||p.payment.reason||''):'')+paymentFlow(p.payment)+paymentFlow(p.refund)+(p.refund?.txHash?'<div class="muted">退款链上记录</div>'+idline(p.refund.txHash):'')+'</div>'}
const orderFlow=o=>[...(o.purchases||[]),...(o.deliveries||[])];
function canRequestRefund(o){return !o.retailRefunded&&!o.refundRequested&&orderFlow(o).every(p=>!['SHIPPED','COMPLETE'].includes(short(p.fulfillment?.status))&&['APPROVAL','FULFILLMENT','REVIEW','CANCELLED','REFUNDED','REFUND_REQUESTED','REFUND_PAYMENT'].includes(short(p.status)))}
function renderOrders(operator){
 const list=Array.isArray(data)?data:[];
 const content=list.length?list.map(o=>'<article class="order"><div class="order-top"><div><strong>零售订单</strong>'+idline(o.id)+'</div><span class="muted">'+new Date(o.createdAt*1000).toLocaleString()+'</span></div><div class="order-grid"><div><h3>'+esc(orderFlow(o)[0]?.line?.product?.info?.name||orderFlow(o)[0]?.name||'商品订单')+'</h3><div class="muted">数量 '+o.quantity+' · 人民币模拟支付</div><div class="amount">'+money(o.totalCents)+'</div>'+badge(o.retailRefunded?'零售款已模拟退回':o.retailPaid?'零售款已模拟收取':'等待模拟收款',o.retailRefunded?'good':'')+(o.problem?'<div class="problem">'+esc(o.problem)+'</div>':'')+'</div><div>'+(orderFlow(o).map(progress).join('')||'<div class="muted">正在提交订单</div>')+'</div></div><div class="timeline"><span class="step done">零售成交</span><span class="step '+(orderFlow(o).length?'done':'')+'">订单受理</span><span class="step '+(orderFlow(o).some(p=>['FULFILLMENT','COMPLETE'].includes(short(p.status)))?'done':'')+'">发货与交付</span><span class="step '+(orderFlow(o).every(p=>short(p.status)==='COMPLETE')&&orderFlow(o).length?'done':'')+'">交付完成</span></div><div class="actions">'+(operator?(orderFlow(o).some(p=>short(p.status)==='APPROVAL')?action('confirm','确认采购 · 真实付币',o.id,'primary'):'')+(!orderFlow(o).length?action('retry','恢复原订单请求',o.id):'')+(o.refundRequested&&!o.retailRefunded?action('retail-refund','完成零售模拟退款',o.id):''):'')+(!operator&&canRequestRefund(o)?action('refund','申请未出库退款',o.id):'')+(!operator&&o.refundRequested?badge('退款申请已登记','warn'):'')+(!operator&&orderFlow(o).some(p=>p.fulfillment?.digital?.state==='delivered')?'<a class="digital-inbox" href="'+(portal?portal.storeAPI+'/download':'/demo/api/shop/download')+'?id='+encodeURIComponent(o.id)+'">↓ 领取数字商品</a>':'')+'</div>'+(operator?'<details><summary>平台订单与链上事实</summary><pre>'+esc(JSON.stringify({purchases:o.purchases,deliveries:o.deliveries},null,2))+'</pre></details>':'')+'</article>').join(''):'<div class="empty">还没有订单。</div>';
 if(operator)return content+pager(list.length);
 shell(heading('我的订单',action('refresh','刷新状态'))+tabs([['catalog','逛一逛'],['orders','我的订单']])+content+pager(list.length))
}
function auditEntity(e){return e?.did?esc((e.name?e.name+' · ':'')+e.did):'历史来源未知'}
function auditParty(p){return p?.entity?auditEntity(p.entity):p?.external?esc((p.external.name||'外部账户')+' · '+p.external.system+' / '+p.external.accountId):'历史账户未知'}
function paymentFlow(p){return p?'<div class="audit-flow">'+auditEntity(p.payer)+' → '+auditEntity(p.payee)+'<br>'+esc(p.total?.amount||'')+' '+esc(p.total?.coin?.name||'')+'<br>账户：'+esc(p.fromAccount||'未知')+' → '+esc(p.toAccount||'未知')+'</div>':''}
function fiatTable(rows){return '<div class="panel"><div class="table-wrap audit-scroll"><table class="audit-ledger"><thead><tr><th>业务引用 / 原流水</th><th>销售摊位</th><th>供货摊位</th><th>资金流向</th><th>类型</th><th>金额</th><th>结算方式</th><th>时间</th></tr></thead><tbody>'+rows.map(f=>'<tr><td>'+idline(f.reference)+idline(f.marketOrder?.purchaseId||f.marketOrder?.deliveryId||f.source?.orderId||'')+(f.originalId?'<small>原流水</small>'+idline(f.originalId):'')+'</td><td>'+auditEntity(f.reseller)+'</td><td>'+auditEntity(f.supplier)+'</td><td>'+auditParty(f.payer)+'<div>↓</div>'+auditParty(f.payee)+'</td><td>'+esc({'PRODUCT_FIAT_SETTLEMENT_KIND_RETAIL_RECEIPT':'终端零售收款','PRODUCT_FIAT_SETTLEMENT_KIND_RETAIL_REFUND':'终端零售退款','PRODUCT_FIAT_SETTLEMENT_KIND_SUPPLY_SETTLEMENT':'供应链结算','PRODUCT_FIAT_SETTLEMENT_KIND_SUPPLY_REVERSAL':'供应链结算冲销'}[f.kind]||'历史类型未知')+'</td><td class="money">'+esc(f.total?.currency)+' '+esc(f.total?.amount)+'</td><td>'+badge(f.simulated?'法币模拟成功':'需核对','warn')+(f.attributionStatus==='PRODUCT_ATTRIBUTION_STATUS_UNKNOWN_LEGACY'?badge('历史归属不完整','warn'):f.attributionStatus==='PRODUCT_ATTRIBUTION_STATUS_RECOVERED'?badge('按原单恢复'):'')+'</td><td>'+new Date(Number(f.createdAt)*1000).toLocaleString()+'</td></tr>').join('')+'</tbody></table></div>'+(!rows.length?'<div class="empty">还没有模拟结算记录。</div>':'')+'</div>'+pager(rows.length)}
function renderRetail(){
 let content='';
 if(tab==='products'){
  const rows=data.list||[];
  content='<div class="panel"><div class="table-wrap"><table><thead><tr><th>商品</th><th>挂牌状态</th><th>可售</th><th>操作</th></tr></thead><tbody>'+rows.map(l=>'<tr><td>'+productCell(l.product)+'</td><td>'+badge(({PRODUCT_LISTING_STATUS_LISTED:'已上架',PRODUCT_LISTING_STATUS_HIDDEN:'已隐藏',PRODUCT_LISTING_STATUS_DELISTED:'已下架'})[l.status]||'未知')+'</td><td>'+esc(l.availableQuantity??'未配置')+'</td><td>'+action('price','零售定价',l.product.id)+(l.status==='PRODUCT_LISTING_STATUS_LISTED'?action('hide-listing','隐藏',l.uuid):action('show-listing','上架',l.uuid))+'</td></tr>').join('')+'</tbody></table></div></div>'+pager(rows.length)
 }else if(tab==='distributions'){
  const rows=data.list||[];
  content='<div class="panel"><div class="table-wrap"><table><thead><tr><th>商品</th><th>供货摊位</th><th>承销状态</th><th>操作</th></tr></thead><tbody>'+rows.map(d=>'<tr><td>'+productCell(d.product)+'</td><td>'+esc(d.supplier?.name||d.supplier?.did)+'</td><td>'+badge(d.active?'已加盟':'已退出')+'</td><td>'+(d.active?action('price','零售定价',d.product.id):'')+'</td></tr>').join('')+'</tbody></table></div></div>'+pager(rows.length)
 }else if(tab==='market'){
  const rows=data.list||[];
  content='<div class="search"><input id="search" placeholder="搜索市场商品" value="'+esc(stateGet('demo-search')||'')+'">'+action('search','搜索')+'</div><div class="panel"><div class="table-wrap"><table><thead><tr><th>市场货源</th><th>供货摊位</th><th>采购价</th><th>可售</th><th>操作</th></tr></thead><tbody>'+rows.map(l=>'<tr><td>'+productCell(l.product)+'</td><td>'+esc(l.stall?.name)+idline(l.stall?.did)+'</td><td>'+esc(l.product.info?.pricing?.digital?.amount||'—')+' '+esc(l.product.info?.pricing?.digital?.coin?.name)+'</td><td>'+esc(l.availableQuantity??'未配置')+'</td><td>'+(l.stall?.did===(connection?.stall?.did||connection?.stallRef)?action('price','零售定价',l.product.id):action('join','加盟并定价',l.product.id))+'</td></tr>').join('')+'</tbody></table></div></div>'+pager(rows.length)
 }else if(tab==='orders'){content=renderOrders(true)}
 else if(tab==='fiat'){content=fiatTable(data)}
 else{content='<div class="panel"><div class="table-wrap"><table><thead><tr><th>平台商品ID</th><th>本店零售价</th><th>状态</th><th>操作</th></tr></thead><tbody>'+data.map(c=>'<tr><td>'+idline(c.productId)+'</td><td>'+money(c.unitCents)+'</td><td>'+badge(c.enabled?'在售':'停售',c.enabled?'good':'')+'</td><td>'+action('price','调整零售价',c.productId)+'</td></tr>').join('')+'</tbody></table></div></div>'+pager(data.length)}
 shell(heading('店铺经营'+help('自有挂牌与承销商品分别管理，终端店铺统一展示待售商品。'),action('settings','连接设置')+action('refresh','刷新')+action('logout','退出登录')+'<a href="'+esc(portal?portal.entryUrl:'/demo/shop')+'">打开零售店 ↗</a>')+'<div class="kpis"><span>采购摊位</span><span class="mono">'+esc(stall)+'</span>'+badge('采购使用真实代币','warn')+'</div>'+tabs([['products','自有挂牌'],['distributions','承销管理'],['market','市场找货'],['catalog','零售定价'],['orders','订单与记录'],['fiat','模拟法币账']])+content)
}
function renderSupplier(){
 let content='';
 if(tab==='products'){
  content='<div class="panel"><div class="table-wrap"><table><thead><tr><th>商品</th><th>供货报价</th><th>市场库存</th><th>模拟法币单价</th><th>操作</th></tr></thead><tbody>'+data.map(v=>{if(!v.item)return '<tr><td colspan="5" class="problem">'+esc(v.problem)+'</td></tr>';const p=v.item.product,s=v.item.stock;return '<tr><td>'+productCell(p)+'<div class="muted">Custom ID：'+esc(p.info?.customId||'—')+'</div></td><td>'+esc(p.info?.pricing?.digital?.amount)+' '+esc(p.info?.pricing?.digital?.coin?.name)+'<div class="muted">'+type(v.item.fulfillment?.type)+'</div></td><td><strong>可售 '+esc(s?.available??'未配置')+'</strong><div class="muted">预占 '+esc(s?.held||0)+' · 待发 '+esc(s?.allocated||0)+' · 出库 '+esc(s?.shipped||0)+'</div></td><td>'+money(v.supplyCents)+'</td><td><div class="actions">'+action('publish','挂牌',p.id)+action('restock','补货',p.id)+action('edit-detail','详情',p.id)+'</div></td></tr>'}).join('')+'</tbody></table></div>'+(!data.length?'<div class="empty">上传第一件供货商品。</div>':'')+'</div>'+pager(data.length)
 }else if(tab==='fiat'){content=fiatTable(data)}
 else{content=(data.length?data.map(j=>{if(!j.order&&!j.delivery)return '<div class="problem">'+esc(j.problem)+'</div>';const o=j.order||j.delivery,s=short(j.fulfillment?.status);return '<article class="order"><div class="order-top"><div><strong>'+esc(o.line?.product?.info?.name)+'</strong>'+idline(o.id)+'</div>'+badge(j.stopped?'交付已停止':label(j.fulfillment?.status),j.stopped?'red':'good')+'</div><div class="order-grid"><div><div>采购摊位：'+esc(o.buyer?.name||o.seller?.name)+'</div><div>数量：'+o.line?.quantity+(o.line?.total?' · 代币：'+esc(o.line.total.amount)+' '+esc(o.line.total.coin?.name):' · 本摊位终端履约')+'</div><div>模拟法币结算：'+money(j.supplyCents)+'</div>'+idline(o.payment?.txHash)+'</div><div><strong>收件信息</strong><div>'+esc(o.target?.digital?.email||[o.target?.physical?.name,o.target?.physical?.phone,o.target?.physical?.country,o.target?.physical?.region,o.target?.physical?.address].filter(Boolean).join(' · '))+'</div>'+progress({status:o.status,fulfillment:j.fulfillment})+'</div></div>'+(j.problem?'<div class="problem">'+esc(j.problem)+'</div>':'')+'<div class="actions">'+(!j.stopped&&s==='ACCEPTED'?(o.line?.fulfillment?.type==='PRODUCT_DELIVERY_TYPE_PHYSICAL'?action('ship','模拟实物发货',o.id,'primary'):action('digital','投递演示数字商品',o.id,'primary')):'')+(!j.stopped&&s==='SHIPPED'?action('complete','模拟签收完成',o.id,'primary'):'')+(j.delivery&&!j.stopped&&s==='ACCEPTED'?action('stop-delivery','停止履约',o.id,'danger'):'')+(short(o.status)==='REFUND_REQUESTED'?action('approve-refund','停止交付并同意退款',o.id,'danger'):'')+(j.problem?action('report','重试原交付报告',o.id):'')+'</div></article>'}).join(''):'<div class="empty">新订单受理后，交付任务会自动到达这里。</div>')+pager(data.length)}
 shell(heading('供应链 '+esc(provider.toUpperCase()),action('settings','连接设置')+(tab==='products'?action('upload','＋ 上传商品','','primary')+action('batch','批量上传')+action('logout','退出登录'):action('refresh','刷新状态')+action('logout','退出登录')))+'<div class="kpis"><span>供货摊位</span><span class="mono">'+esc(stall)+'</span>'+badge('法币模拟结算','warn')+'</div>'+tabs([['products','供货商品'],['orders','交付订单'],['fiat','模拟法币账']])+content)
}
async function detail(index){
 const v=catalog[index],l=v.listing;if(!l)return toast('商品暂不可用');
 let d,problem='';
 try{d=await api('/shop/detail?id='+encodeURIComponent(l.product.id))}catch(e){problem=e.message}
 modal(esc(l.product.info.name),image(l.product.info.images[0]?.url,'detail-image')+'<div>'+badge(type(l.fulfillment?.type))+'</div><h2>'+(v.unitCents>0?money(v.unitCents):'暂未定价')+'</h2><div class="muted">可售 '+esc(l.availableQuantity??'未配置')+'</div>'+(problem?'<div class="problem">'+esc(problem)+'</div>':(d.sections||[]).map(s=>'<section class="detail-section"><h3>'+esc(s.title)+'</h3>'+(s.text?'<p>'+esc(s.text)+'</p>':s.image?image(s.image.url):s.specification?'<p>'+esc(s.specification.label)+'：'+esc(s.specification.value)+'</p>':'')+'</section>').join('')),v.checkoutEnabled&&!problem?action('buy','立即购买',index,'primary'):'')

}
async function buy(index){
 const v=catalog[index],l=v.listing,isPhysical=l.fulfillment?.type==='PRODUCT_DELIVERY_TYPE_PHYSICAL';
 dlg.close();
 modal('确认零售订单','<div class="summary"><div>'+esc(l.product.info.name)+'<div class="muted">'+type(l.fulfillment?.type)+'</div></div><strong>'+money(v.unitCents)+' / 件</strong></div><form id="checkout-form" data-index="'+index+'">'+field('购买数量','quantity','1','type="number" min="1" max="'+Math.min(1000,Number(l.availableQuantity))+'" required')+(isPhysical?'<div class="form-grid">'+field('收件人','name','','required')+field('联系电话','phone','','required')+field('国家','country','中国','required')+field('省市区','region','','required')+'<div class="full">'+field('详细地址','address','','required')+'</div>'+field('邮编（选填）','postalCode')+'</div>':field('接收邮箱','email','','type="email" required'))+'</form><div>'+badge('人民币模拟支付，不会扣除真实法币','warn')+'</div>',action('checkout','模拟支付并下单',index,'primary'))
}
function uploadForm(batch=false){
 if(batch){const sample={products:[{upload:{info:{name:'闭环演示·数字凭证',customId:'000-DEMO',images:[{url:location.origin+assetRoot+'digital.svg'}],pricing:{cnyAmount:'1.00',digital:{coin:{name:'APT'},amount:'0.000001'}}},quantity:'10',fulfillment:{type:'PRODUCT_DELIVERY_TYPE_DIGITAL'}},detail:{version:'1',sections:[{title:'商品说明',text:'用于闭环演示的数字凭证。'}]},supplyCents:30}]};modal('批量上传商品'+help('同一批次共用本供应链回调，商品ID由HiClub逐件返回。'),'<form><div class="field"><label>商品清单（JSON）</label><textarea name="batch" rows="16">'+esc(JSON.stringify(sample,null,2))+'</textarea></div></form>',action('save-batch','上传入库','','primary'));return}
 modal('上传供货商品'+help('上传仅入库；详情与履约回调自动绑定本供应链，随后单独挂牌。'),'<form id="upload-form"><div class="form-grid">'+field('商品名称','name','','required maxlength="120"')+field('Custom ID（人工对照）','customId')+'<div class="field"><label>交付类型</label><select name="kind"><option value="PHYSICAL">实物商品</option><option value="DIGITAL">数字商品</option></select></div>'+field('初始供货数量','quantity','10','type="number" min="0" required')+'<div class="field"><label>供货代币</label><select name="coin">'+coins.map(c=>'<option value="'+esc(c.name)+'" '+(c.name==='APT'?'selected':'')+'>'+esc(c.name)+'</option>').join('')+'</select></div>'+field('代币单价','amount','0.000001','required inputmode="decimal"')+field('人民币参考价','cny','1.00','required inputmode="decimal"')+field('外部模拟法币供货单价','supply','0.30','required inputmode="decimal"')+'<div class="full">'+field('宣传图 HTTPS 地址','image',location.origin+assetRoot+'mug.svg','type="url" required')+'</div><div class="full field"><label>商品详情</label><textarea name="description" required>这是用于完整交易演示的示例商品。</textarea></div></div></form>',action('save-upload','上传入库','','primary'))
}
async function runAction(el){
 const a=el.dataset.action,id=el.dataset.id;
 if(portal&&await portal.action(el))return;
 const connectionResult=await connectionAction(a);
 if(connectionResult!==null)return connectionResult;
 if(a==='close'){dlg.close();return}
 if(a==='logout'){await api('/logout',{role});login();return}
 if(a==='refresh'){await refresh();return}
 if(a==='prev'||a==='next'){if(a==='prev'&&page>1)page--;if(a==='next')page++;await refresh();return}
 if(a==='search'){stateSet('demo-search',document.querySelector('#search').value);page=1;await refresh();return}
 if(a==='detail'){await detail(Number(id));return}
 if(a==='buy'){await buy(Number(id));return}
 if(a==='upload'||a==='batch'){if(!coins.length)coins=(await api('/coins')).list||[];uploadForm(a==='batch');return}
 if(a==='checkout'){
  const f=dc.querySelector('form');if(!f.reportValidity())return;const v=formValues(),entry=catalog[Number(id)],l=entry.listing;
  const target=l.fulfillment.type==='PRODUCT_DELIVERY_TYPE_PHYSICAL'?{physical:{name:v.name,phone:v.phone,country:v.country,region:v.region,address:v.address,...(v.postalCode?{postalCode:v.postalCode}:{})}}:{digital:{email:v.email}};
  const uuid=stateGet('demo-checkout')||crypto.randomUUID();stateSet('demo-checkout',uuid);
  if(!portal)await api('/shop/session',{});await api('/shop/checkout',{requestUuid:uuid,productId:l.product.id,quantity:Number(v.quantity),target});
  stateRemove('demo-checkout');dlg.close();tab='orders';page=1;await refresh();toast('订单已提交，可在我的订单查看进度');return
 }
 if(a==='save-upload'||a==='save-batch'){
  const f=dc.querySelector('form');if(!f.reportValidity())return;const v=formValues();let products;
  if(a==='save-batch'){products=JSON.parse(v.batch).products}else{
   const c=coins.find(c=>c.name===v.coin);products=[{upload:{info:{name:v.name,customId:v.customId,images:[{url:v.image}],pricing:{cnyAmount:v.cny,digital:{coin:c,amount:v.amount}}},quantity:v.quantity,fulfillment:{type:'PRODUCT_DELIVERY_TYPE_'+v.kind}},detail:{version:'1',sections:[{title:'商品说明',text:v.description}]},supplyCents:cents(v.supply)}]
  }
  const op='demo-upload-'+provider,uuid=stateGet(op)||crypto.randomUUID();stateSet(op,uuid);
  await api('/supplier/'+provider+'/upload',{requestUuid:uuid,products});stateRemove(op);dlg.close();await refresh();toast('商品已入库，平台ID已保存');return
 }
 if(a==='join'||a==='price'){
  if(a==='join')await api('/retail/join',{id});
  const c=(Array.isArray(data)?data:[]).find(x=>x.productId===id);
  modal('设置本店零售价','<form>'+field('零售单价（人民币）','price',c?(c.unitCents/100).toFixed(2):'1.00','required inputmode="decimal"')+'<label><input name="enabled" type="checkbox" '+(!c||c.enabled?'checked':'')+'> 允许在线下单</label></form>',action('save-price','保存',id,'primary'));return
 }
 if(a==='save-price'){const v=formValues();await api('/retail/catalog',{productId:id,unitCents:cents(v.price),enabled:v.enabled==='on'});dlg.close();toast('零售设置已保存');await refresh();return}
 if(a==='show-listing'||a==='hide-listing'){await api('/retail/listing-status',{uuid:id,status:a==='show-listing'?'PRODUCT_LISTING_STATUS_LISTED':'PRODUCT_LISTING_STATUS_HIDDEN'});toast('挂牌状态已更新');await refresh();return}
 if(a==='publish'){await api('/supplier/'+provider+'/product-action',{id,action:'publish'});toast('已挂牌到市场');await refresh();return}
 if(a==='restock'){modal('补充供货额度','<form>'+field('增加多少件','delta','10','type="number" min="1" required')+'</form>',action('save-restock','确认补货',id,'primary'));return}
 if(a==='save-restock'){
  const v=formValues(),k='demo-restock-'+id,uuid=stateGet(k)||crypto.randomUUID();stateSet(k,uuid);
  await api('/supplier/'+provider+'/product-action',{id,action:'restock',requestUuid:uuid,delta:Number(v.delta)});stateRemove(k);dlg.close();toast('已增加供货额度');await refresh();return
 }
 if(a==='edit-detail'){
  const p=data.find(v=>v.item?.product?.id===id);modal('商品详情','<form>'+field('详情版本','version',p.detail.version||'1')+'<div class="field"><label>详情正文</label><textarea name="text" rows="8">'+esc(p.detail.sections.filter(x=>x.text).map(x=>x.text).join('\n'))+'</textarea></div></form>',action('save-detail','保存详情',id,'primary'));return
 }
 if(a==='save-detail'){const v=formValues();await api('/supplier/'+provider+'/product-action',{id,action:'detail',detail:{version:v.version,sections:[{title:'商品说明',text:v.text}]}});dlg.close();await refresh();toast('详情已更新');return}
 if(['confirm','retry','retail-refund'].includes(a)){
  if(a==='confirm'&&!confirm('确认授权机器人按原采购单支付真实代币？金额以采购单为准。'))return;
  await api('/retail/action',{id,action:a==='retail-refund'?'refund':a});toast('操作已提交，以原订单实际状态为准');await refresh();return
 }
 if(a==='refund'){if(!confirm('申请未出库退款？代币退款与零售模拟退款分别处理。'))return;await api('/shop/refund',{id});toast('退款申请已登记');await refresh();return}
 if(['ship','complete','digital','approve-refund','report','stop-delivery'].includes(a)){
  if(a==='approve-refund'&&!confirm('确认停止此单交付，并授权供货机器人按原采购单退回真实代币？'))return;
  await api('/supplier/'+provider+'/deliver',{id,action:a==='approve-refund'?'refund':a==='report'?'retry':a==='stop-delivery'?'stop':a});toast('处理已保存');await refresh();return
 }
}
document.addEventListener('click',async e=>{
 const t=e.target.closest('[data-tab]');if(t){tab=t.dataset.tab;page=1;await refresh();return}
 const b=e.target.closest('[data-action]');if(!b||b.disabled||busy)return;
 busy=true;b.disabled=true;let succeeded=false;
 try{succeeded=await runAction(b)!==false}catch(err){if(dlg.open)document.querySelector('#form-error').textContent=err.message;else if(document.querySelector('#connection-error'))document.querySelector('#connection-error').textContent=err.message;else toast(err.message)}
 finally{busy=false;b.disabled=b.dataset.action==='more-robots'?!connectionHasMore:false}
 // refresh在操作锁释放后执行，保留用户当前滚动位置。
 if(succeeded&&!dlg.open&&!['close','detail','buy','upload','batch','restock','edit-detail','price','join','load-robots','more-robots','register-view','login-view','save-password'].includes(b.dataset.action))await refresh();
});
document.addEventListener('submit',async e=>{
 e.preventDefault();
 if(portal){await portal.submit(e.target);return}
 if(e.target.id!=='login-form')return;
 const f=new FormData(e.target);
 try{await api('/login',{role,username:f.get('username'),password:f.get('password')});await refresh()}catch(err){const el=document.querySelector('#login-error');el.hidden=false;el.textContent=err.message}
});
document.addEventListener('change',e=>{if(e.target.name==='kind'){const f=e.target.form;f.elements.image.value=location.origin+assetRoot+(e.target.value==='DIGITAL'?'digital':'mug')+'.svg'}});
document.querySelectorAll('nav a').forEach(a=>{if(a.getAttribute('href')===path)a.classList.add('active')});
(async()=>{try{if(portal){await portal.boot();await refresh();return}const m=await api('/meta');window.demoVersion=m.version;window.marketEnvironment=m.env;window.demoEnvironment=m.env==='prod'?'生产演示':'开发演示';document.querySelector('#environment').textContent=window.demoEnvironment;if(!role&&path==='/demo/shop')await api('/shop/session',{});await refresh()}catch(e){if(portal)login();else toast(e.message)}})();
setInterval(()=>{if(tab==='orders'&&!dlg.open&&!busy&&!document.hidden)refresh()},15000);

document.addEventListener('input',e=>{
 if(e.target.id==='connection-key'){
  connectionRobots=[];connectionPage=1;
  document.querySelector('#connection-stall').innerHTML=connectionOptions([]);
 }
});
