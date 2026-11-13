'use strict';
(()=>{
 const parts=location.pathname.split('/').filter(Boolean),slug=parts[1]==='store'?parts[2]:null;
 const supplier=!slug&&new URLSearchParams(location.search).get('workspace')==='supply';
 const root=slug?'/commerce/store/'+encodeURIComponent(slug):'/commerce';
 const P=window.marketPortal={provider:supplier?'supply':null,role:slug?null:supplier?'supplier:supply':'retail',assetRoot:'/commerce/assets/',storeAPI:root+'/api',entryUrl:'',merchant:null};
 P.decorate=content=>(!P.role&&P.merchant?.enabled===false?'<div class="statusrow">'+badge('暂停营业','warn')+'</div>':'')+content.replaceAll('模拟实物发货','登记发货').replaceAll('投递演示数字商品','投递数字商品').replaceAll('模拟签收完成','确认签收完成').replaceAll('已模拟发货','已发货').replaceAll('供应链 SUPPLY','供应后台');
 P.apiPath=route=>slug?root+'/api'+route.replace(/^\/shop/,''):'/commerce/api/business'+route;
 P.request=async(route,data)=>{
  const res=await fetch(root+'/api/'+route,{method:data===undefined?'GET':'POST',headers:data===undefined||data instanceof FormData?{}:{'Content-Type':'application/json'},body:data===undefined?undefined:data instanceof FormData?data:JSON.stringify(data)});
  const out=await res.json();if(!res.ok||out.error)throw Error(out.error||'请求失败');return out
 };
 P.login=(register=false)=>{
  shell('<div class="panel login"><div class="logo">Hi</div><h1>'+esc(slug?P.merchant?.name||'欢迎光临':register?'创建经营账号':'经营管理登录')+'</h1><form id="login-form" data-register="'+register+'">'+field('账号','login','','autocomplete="username" pattern="[a-zA-Z0-9][a-zA-Z0-9_.@+-]{2,79}" required')+(register?field(slug?'昵称':'经营名称','name','','required maxlength="80"'):'')+field('密码','password','','type="password" minlength="12" maxlength="128" autocomplete="'+(register?'new-password':'current-password')+'" required')+'<div id="login-error" class="problem" hidden></div><button class="primary" type="submit">'+(register?'注册并登录':'登录')+'</button></form><div class="actions">'+(slug&&P.merchant?.enabled===false?badge('暂停营业，可登录查询原订单','warn'):action(register?'login-view':'register-view',register?'已有账号，去登录':'没有账号，注册'))+'</div></div>');
 };
 P.submit=async f=>{
  if(f.id!=='login-form')return;
  try{const v=Object.fromEntries(new FormData(f));await P.request(f.dataset.register==='true'?'register':'login',v);await P.boot();await refresh()}
  catch(e){const el=document.querySelector('#login-error');el.hidden=false;el.textContent=e.message}
 };
 P.boot=async()=>{
  if(slug){const meta=await P.request('meta');P.merchant=meta.merchant;window.demoVersion=meta.version;window.marketEnvironment=meta.env;window.demoEnvironment=meta.env==='prod'?'生产环境':'开发环境';P.subject=(await P.request('me')).id;if(!P.merchant.enabled)tab='orders'}
  else{const me=await P.request('me');P.merchant=me.merchant;P.subject=me.account.id;P.entryUrl=me.entryUrl;window.demoVersion=me.version;window.marketEnvironment=me.env;window.demoEnvironment=me.env==='prod'?'生产环境':'开发环境'}
  document.querySelector('#environment').textContent=window.demoEnvironment;
  if(P.merchant?.logo)document.querySelector('.brand .logo').innerHTML='<img class="brand-logo" src="'+esc(P.merchant.logo)+'" alt="">';
  if(slug){document.querySelector('.brand-label').textContent=P.merchant.name;document.title=P.merchant.name;document.querySelector('#portal-nav').innerHTML=action('password','修改密码')+action('logout','退出登录');document.querySelector('.brand').href=root+'/'}
  else document.querySelector('#portal-nav').innerHTML='<a href="/commerce/" '+(!supplier?'class="active"':'')+'>承销后台</a><a href="/commerce/?workspace=supply" '+(supplier?'class="active"':'')+'>供应后台</a>'+action('shop-profile','终端应用')+action('password','修改密码');
 };
 let logoPreview=null;
 const clearLogoPreview=()=>{if(logoPreview){URL.revokeObjectURL(logoPreview);logoPreview=null}};
 document.querySelector('#dialog').addEventListener('close',clearLogoPreview);
 document.addEventListener('change',e=>{
  if(e.target.id!=='profile-logo')return;
  const file=e.target.files[0];if(!file)return;
  if(!['image/png','image/jpeg'].includes(file.type)||file.size>2*1024*1024){
   e.target.value='';clearLogoPreview();document.querySelector('#profile-logo-preview').src=P.merchant.logo||location.origin+P.assetRoot+'logo.png';document.querySelector('#form-error').textContent='请选择不超过2MB的PNG或JPG图片';return
  }
  clearLogoPreview();logoPreview=URL.createObjectURL(file);
  document.querySelector('#profile-logo-preview').src=logoPreview;
  document.querySelector('#form-error').textContent='';
 });
 const saveProfile=async()=>{
  const f=dc.querySelector('#portal-profile');if(!f.reportValidity())return false;
  const body=new FormData(f),file=body.get('logo');if(!file?.size)body.delete('logo');
  await P.request('profile',body);await P.boot();return true
 };
 P.action=async el=>{
  const a=el.dataset.action,id=el.dataset.id;
  if(a==='register-view'||a==='login-view'){P.login(a==='register-view');return true}
  if(a==='logout'){await P.request('logout',{});P.login();return true}
  if(a==='shop-profile'){
   modal('我的终端应用'+help('固定模板，每个经营账号有独立入口与消费者账户。发布后可登记到承销机器人，或在HiClub机器人“终端应用”配置。'),
    '<form id="portal-profile">'+field('应用名称','name',P.merchant.name,'required maxlength="80"')+'<div class="field"><label>应用 Logo '+help('支持PNG、JPG，最大2MB。保存后生效。')+'</label><div class="profile-logo"><img id="profile-logo-preview" src="'+esc(P.merchant.logo||location.origin+P.assetRoot+'logo.png')+'" alt="应用Logo预览"><input id="profile-logo" name="logo" type="file" accept="image/png,image/jpeg" hidden>'+action('choose-profile-logo','上传 / 更换 Logo')+'</div></div>'+'<label><input name="enabled" type="checkbox" '+(P.merchant.enabled?'checked':'')+'> 发布店铺</label><div class="field"><label>专属入口</label><a target="_blank" rel="noopener" href="'+esc(P.entryUrl)+'">'+esc(P.entryUrl)+'</a></div></form>',
    action('copy-entry','复制入口')+action('publish-entry','登记到承销机器人')+action('save-profile','保存','','primary'));return true
  }
  if(a==='choose-profile-logo'){dc.querySelector('#profile-logo').click();return true}
  if(a==='save-profile'||a==='publish-entry'){
   const buttons=[...dc.querySelectorAll('button')];buttons.forEach(b=>b.disabled=true);
   dlg.oncancel=e=>e.preventDefault();
   try{
    if(!await saveProfile())return true;
    if(a==='publish-entry')await P.request('publish-entry',{});
    dlg.close();toast(a==='publish-entry'?'已保存并登记到承销机器人':'终端应用已保存');return true
   }finally{buttons.forEach(b=>b.disabled=false);dlg.oncancel=null}
  }
  if(a==='copy-entry'){await navigator.clipboard.writeText(P.entryUrl);toast('已复制专属入口');return true}
  if(a==='password'){modal('修改密码','<form>'+field('当前密码','current','','type="password" required maxlength="128"')+field('新密码','password','','type="password" required minlength="12" maxlength="128"')+'</form>',action('save-password','保存并重新登录','','primary'));return true}
  if(a==='save-password'){const f=dc.querySelector('form');if(!f.reportValidity())return true;await P.request('password',Object.fromEntries(new FormData(f)));dlg.close();P.login();toast('密码已修改，请重新登录');return true}
  if(a==='ship'||a==='digital'){
   modal(a==='ship'?'登记发货':'投递数字商品','<form>'+(a==='ship'?field('物流公司','carrier','','required maxlength="100"')+field('物流单号','trackingNumber','','required maxlength="200"'):'<div class="field"><label>交付内容</label><textarea name="content" required rows="8" maxlength="1000000"></textarea></div>')+'</form>',
    action(a==='ship'?'actual-ship':'actual-digital','确认交付',id,'primary'));return true
  }
  if(a==='actual-ship'||a==='actual-digital'){const f=dc.querySelector('form');if(!f.reportValidity())return true;await api('/supplier/supply/delivery',{id,action:a==='actual-ship'?'ship':'digital',...Object.fromEntries(new FormData(f))});dlg.close();toast('交付已保存并报告市场');return true}
  return false
 };
})();