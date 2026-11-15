# HiClub 商品交易闭环 Demo

版本以页面、health与Git tag为准。两个第三方系统：终端零售店（含承销渠道服务端）、供应链后台/标准回调。
独立仓库：`gitea@git.hi.lan:HiWorld-56/hiclub-market-demo.git`。

## 开发入口

- 零售店： https://product-supplier.hi.lan/demo/shop
- 承销运营： https://product-supplier.hi.lan/demo/retail
- 供应链 A： https://product-supplier.hi.lan/demo/supplier/a
- 供应链 B： https://product-supplier.hi.lan/demo/supplier/b

经营账号仅保存在 Mac mini 的 `~/.config/hi/product-market-demo/access.txt`，不入仓。消费者会话自动创建并隔离，使用原浏览器查看自己的订单。服务端配置在该私有目录及开发部署机的专用 secrets 挂载目录；浏览器不会获得用户 API Key、回调凭据或钱包私钥。

## 演示顺序

1. 供应链后台上传商品：设置详情、供货数量、代币报价、模拟法币供货单价。服务端为本批自动填写逐商品回调，市场返回唯一商品ID。
2. 在商品行挂牌；按增加量补货。批量上传支持1–100件，详情与履约回调共用一次输入、逐商品绑定。
3. 承销运营搜索商品，加盟并设置零售价，选入零售店。
4. 消费者在零售店下单并模拟支付人民币，选择实物地址或数字邮箱。
5. 承销运营查看采购单，明确确认真实代币采购；也可从现有HiClub/Face确认。b的钱包执行、市场核链后才向供应链发送履约请求。
6. 供应链看到认款订单后执行模拟实物发货/签收，或投递数字交付物至Demo收件箱。消费者从自己的订单领取数字演示凭证；不发送外部邮件。
7. 未出库退款：消费者申请，供应链停止交付并批准真实原路退币，市场核验完成后，承销运营完成零售模拟退款。法币原账与反向流水均保留。

## 领域边界

- 市场商品/库存/采购/结算/退款是Club事实，使用 hi-proto v1.5.55生成Go对象和protojson；没有Demo版市场状态机。
- 零售订单、零售价、模拟法币账、供应链详情和交付任务是外部系统自己的事实。
- a→b人民币模拟收款与c↔d人民币模拟结算分别登记。后者在供应链接单时模拟成功；不隐式汇兑或计算跨币种利润。
- 采购走Submit渠道，买方是b，供货方是c；不能以消费者Buy替代。API凭据认证用户，摊位权限由Club复验；交易记录仍随机器人摊位。
- 所有商品流转用平台商品ID，name/Custom ID仅供展示排查。固定requestUuid、原采购来源引用、履约eventId/revision随重试保留。
- API调用超时保存原请求，零售订单显示待处理；恢复原请求，不另建采购或重付代币。未知付款不能简单撤单。
- 实物物流是显式模拟；数字交付物真实保存在本Demo受权限控制的收件箱，明确未发送外部邮件。HTTP接单不是已发货。
- Cookie为Secure/HttpOnly/SameSiteStrict；供应链回调专用Bearer。不同供应链/消费者禁止互查私有订单与地址；公网商品详情不含密钥或收件信息。
- 一套独立Demo服务，两个经营角色独立授权；数据库保存协议二进制快照及本地业务对象，不复制市场对象结构。开发使用同一c绑定A/B两种供应链以验证逐商品路由。

## 源码与运行

本仓在开发机.64维护/构建，部署.65；浏览器验收在Mac mini.169。与hiclub-app现有product-market-probe参考服务独立，旧回调路径不受影响。

配置字段见 `config.go`；支持精确匹配的开发/生产API与入口，启动同时核对宿主whoami，跨环境或探测失败不启动。测试不使用私钥；真实资金联调仅受控账号、最小金额，并核对链事实。

```sh
go test -race ./...
go vet ./...
make build
# 发布开发镜像前先提交并打开发tag
make image
./scripts/deploy-dev.sh v0.1.0-dev4
```

Go版本1.25.8，CGO SQLite，网页为内嵌静态HTML/CSS/JS，无额外前端构建/远程CDN依赖。部署挂私有config.json与/data，镜像和源码不含账号或业务数据库。SQLite WAL持久化；操作日志和财务历史不随服务更新清空。标准后台和链支付服务不由本工程改写或替代。

## 首轮验收夹具（11-12开发交付快照）

已保留A侧23件商品（含一件单件表单样品、21件未挂牌批量样品），B侧1件数字商品；仅两件主商品挂牌和零售。20+3实际分页、长列表底部滚动、矮窗口弹窗、移动宽度已验。原既有product-market-probe商品、回调和插件未动。

测试工具：scenario.py需显式confirm才支付真实代币；checks.py只查权限/原订单及幂等补货；chain-proof.py在.64使用既有grpcurl和协议描述符核链；browser.cjs/ui-flow.cjs在Mini用实际浏览器验证。所有测试账号/凭据只从工作机私有目录读取。

## Mac mini全链路录屏

后续已用有界面Chromium连续实际操作并录制：新商品上传、挂牌、加盟选品、消费者模拟人民币付款、机器人真实0.000001 APT采购、供应链认款接单/模拟法币结算、数字交付及消费者下载。主程序仍为v0.1.0-dev4，仅增加tools/record-demo.cjs，不重造订单或付款状态。

录制需在Mini设置固定DEMO_RECORD_RUN及明确DEMO_RECORD_CONFIRM=1；失败后保留原订单与隔离消费者上下文，不重新付币。凭据仅本机私有读取，登录发生在视频页面创建之前。执行命令应由caffeinate -u -d -i包裹，录制范围为浏览器页面；桌面锁屏策略不变。

MP4在Mini Downloads/HiClub商品市场演示/；原始WebM、消费者私有状态及对应运行事实在~/.config/hi/product-market-demo/recordings/。录制后共保留25件商品、3零售选品、6零售单、4交付任务及14模拟法币流水，本次新增单已COMPLETE，真实链账保留。

## 1080P 四角色分环节讲解版

优先观看 Mini Downloads/HiClub商品市场演示/1080P讲解版/watch.html。
同目录 market-demo-1080p.mp4 为1920×1080成片；watch.html在每次定格讲解处真正暂停，读完点击继续。单独发送MP4时保留14–24秒定格，但播放器不会自行等待点击。

四角色图与1/2/3箭头全程保留，当前角色和环节高亮；定格才显示长说明及指向原页面字段的标记。场景包含HiClub原c商品库及b/c同一原采购单，不用外部供货后台冒充机器人c。外部后台的“供应链B”是d，与承销机器人b不是同一个角色。

录制入口 tools/record-explained.cjs；在Mini运行，固定DEMO_RECORD_RUN且DEMO_RECORD_CONFIRM=1，一次真实最小金额采购。tools/check-explained.py仅查询原订单、独立法币流水、库存及原消费者下载。源画面1440×900，无插值放大，在.64用tools/render-explained.py合成为1920×1080，需Pillow、中文字体及ffmpeg。渲染只改变视频讲解图层，不改变产品页面或业务状态。源文件按scenes.json白名单转送，消费者会话与凭据留Mini。

本轮录制标识20261112-204951，真实采购/领取完成。开发运行仍v0.1.0-dev4，Go及web与tag一致；本节及工具不构成一次产品服务发版。

## 合作伙伴生产部署

生产入口为 https://market-demo.mados.net/demo/ ，经营账号首次登录后在“连接设置”填写本人USER_API并选择自己有权管理的承销/供货硬件机器人。部署时可保持两项同时为空，配置成功前不执行交易。不会搬运开发商品、订单、会话或密钥，数据库及备份独立保存。生产上线进度以实际health及总控发布回执为准，此处给出部署方法。

同一提交、镜像支持两环境，发行版本由tag注入。开发执行scripts/deploy-dev.sh，生产执行scripts/deploy-prod.sh；生产脚本仅接收正式tag，现查宿主prod、校验配置、先完整pull再运行。deploy/nginx-prod.conf提供独立TLS虚拟主机与登录请求限流。生产宿主到本机Club的HTTPS域名经容器add-host走本地TLS入口，仍使用正式主机名校验证书。

生产秘密位于s20的~/deploy/product-market-demo/secrets/config.json，0600；持久数据为同目录data/，0700。配置schema与开发相同，市场URL精确为https://hiclub-http-api.mados.net，publicUrl为https://market-demo.mados.net/demo，database为/data/demo.db，CAFile可空以使用系统CA。scripts/backup.sh使用SQLite一致性backup，包含WAL中的已提交数据，备份0600且不自动删除历史。

法币继续模拟成功；机器人代币采购/退款仍为真实钱包动作，明确逐笔确认。实物模拟物流，数字商品为Demo收件箱；面向合作伙伴的说明必须写明这两点。多个独立合作伙伴使用独立实例/账号/数据；当前不是自助多租户开户平台。

## 用户自行配置机器人

首次部署只需要经营登录账号与回调凭据，可将HiClub apiKey、stall同时留空；服务仍能正常启动，交易入口在配置前拒绝执行。Mac mini执行scripts/bootstrap-config.py可生成独立生产登录账号，文件只保存在Mini私有目录与Downloads/HiClub商品市场演示/生产测试账号.txt，不输出密码。

承销运营、供应链A/B登录后均有“连接设置”。用户输入本人USER_API，点击“验证并加载我的机器人”，选择本人硬件摊位并保存；列表和保存分别复用既有Agent.List，任填他人DID、软件机器人或跨角色设置均不能通过。密钥只保存在服务端0600数据库connections表和私有备份，不回显、不进入浏览器存储。按需更新同一摊位的凭据。供货端仅在原机器人存在未完成采购、退款或履约订单时禁止更换；商品、挂牌及已完成/已取消/已退款的历史订单不阻止。换机前由供应链Demo使用原连接下架本供应后台在原机器人上的商品挂牌，不处理该机器人上其他供应链的商品。下架或订单复查失败则保留原连接；已下架部分不会自动重新上架，重试只处理尚未下架部分。原商品、库存和历史订单保留原机器人归属；切回后可管理，需要继续销售时手动挂牌。卸货由Demo编排，HiClub仅执行既有下架和采购资格检查。原连接仍保留用于已有任务和迟到回调，由HiClub重新验权。承销后台沿用原零售历史保护，本次不改变其店铺与消费者订单归属。连接保存失败时保留输入、所选机器人与可见错误。

既有私有config中的连接继续有效；页面保存的连接按角色覆盖它，重启从数据库恢复。账户登录口令及供应链回调授权仍由独立私有部署配置管理。后台每次市场操作继续复验当前用户/机器人关系；Demo不是另一套身份或交易授权来源。

## 独立供销空间（开发）

`-portal-config /run/commerce/config.json`启动独立服务，不读取教学角色账号。
开发入口 https://product-supplier.hi.lan/commerce/ ，运行容器market-commerce-dev、端口19581，与原/demo教学数据分开。
当前为一套固定店铺模板：每注册经营者有独立店铺入口及数据库，可分别接入供应和承销机器人。
消费者在具体店铺注册，订单跟随其稳定账号，换浏览器重新登录仍可访问。

1. 注册经营账号，在供应/承销后台“连接设置”使用本人HiClub USER_API并选择自有硬件机器人。
2. 供应后台上传、挂牌、补货；详情/履约回调逐商品自动绑定该经营者专属服务。
3. 承销后台找货加盟、设置本店零售价；“终端应用”配置名称和Logo，发布并生成专属URL。
4. 点击“登记到承销机器人”创建或更新同URL入口；也可在HiClub机器人“终端应用”管理外部入口。
5. 硬件点击“终端应用”，通过brain获取自身公开列表，点击条目显示原URL二维码；硬件不登录消费者账户。
6. 消费者扫码注册登录、浏览本店商品、下单。法币仍明确模拟；经营者按原采购单明确确认真实代币采购。
7. 供应方收到市场认款后的原单，登记物流及单号，或填写数字交付内容投递本店订单收件箱；不声称已发外部邮件。
8. 消费者在原账号查询进度和领取数字商品。未出库退款继续走原市场退币与独立零售模拟冲销。

凭据和用户隔离：经营者会话与店铺消费者会话分开；不接受请求中指定其他tenant或身份。
消费账号按店铺隔离，相同登录名在不同店铺是不同账户。密码PBKDF2-SHA256/随机盐600000轮；
API Key由AES-GCM保存，主密钥只在私有配置；浏览器不回显或持久保存它。
有限登录尝试、哈希并发、运行时数据库缓存和分页；修改密码撤销旧会话。
已有业务的角色不能改挂另一机器人，同摊位可轮换当前获授权用户的Key。

私有portal配置：listen、publicUrl、marketUrl、dataDir、caFile、masterKey（随机32字节Base64，必须固定保存）。
URL与宿主环境严格匹配；开发路径/commerce，生产部署需另获发版授权，不能把开发数据库/Key搬过去。
脚本scripts/deploy-commerce-dev.sh独立部署；deploy/nginx-commerce-dev.conf提供网关片段和登录注册限流。

备份：在部署宿主运行
`python3 backup-commerce.py <宿主data目录> <私有config.json> <私有backup目录>`。
脚本备份portal.db及每个merchants/<id>/business.db，SQLite backup包括WAL提交数据，并核integrity_check；
配置及主密钥只复制到700/600私有备份中。备份是逐数据库一致，不伪称全平台同一时点快照。
恢复须在独立副本验证，保留原主密钥、账号/店铺ID及原请求UUID；未知采购只查/恢复原请求，不重新付款。
不自动删除业务或备份历史。测试工具private.json和浏览器会话只存Mini私有目录，公开proof与截图另存白名单。

原教学服务继续用原配置。新入口复用其业务函数和标准协议，不调用匿名/shop/session，不复制订单/结算状态机。

店铺取消发布后停止新注册与新销售；已有消费者仍可登录查询原订单、领取交付物或申请符合市场状态的退款，不将隐藏入口当删除历史。

## 独立供销生产发布

正式入口 https://market-demo.mados.net/commerce/ ，供应后台带 ?workspace=supply。
scripts/deploy-commerce-prod.sh 只接受正式 tag，在 s20 独立 market-commerce 容器运行19581。
配置/主密钥位于 ~/deploy/market-commerce/secrets/config.json；数据为同目录 data/。
部署前从 Mini 生成独立随机主密钥，publicUrl/marketUrl 指向生产，不迁入开发账号或商品。
在既有 market-demo 虚拟主机添加 deploy/nginx-commerce-prod.conf 片段，保留 /demo 与旧数据。
登录/注册限流 zone 与备份按独立开发版相同判据执行；备份包含配置和逐库 SQLite WAL 提交数据。
用户自行注册、配置本人 HiClub USER_API 与自己的机器人，生产默认没有连接。

## 机器人可销售目录与应用Logo（v0.1.3 起）

经营后台将“自有挂牌”和“承销管理”分别展示；自有挂牌可上/下架与设置零售价，承销管理只列本机器人主动加盟的商品。

扫码店铺和HiClub公开摊位均采用Club的统一待售目录 ProductMarketDirectory.ListStallListings：自己的已上架商品 + 有效承销且仍上架的商品。未上架库存、隐藏/下架及已退出承销商品不进入目录。消费者不按来源分组。本地catalog只保存人民币零售价及在线下单开关，不作为商品展示白名单；未单独设价时沿用商品明确的人民币参考价，不做代币兑换。未定价或暂停下单的商品仍可浏览。

自有商品下单调用 ProductDelivery.Submit，使用明确的ProductDeliveryOrder，库存与记录归销售机器人。外部零售模拟收款不冒充链上Payment；不创建自加盟关系、采购单或机器人自付款。跨机器人承销仍走ProductTrade和真实代币结算。
自有订单提交即占用可售库存并计入待发货；供货回调复用SupplierRequest，操作分别为fulfill_delivery/get_delivery，返回既有ProductFulfillmentReport。供应方查询ProductDelivery.Get验证原单。实际出库/数字投递后更新库存；数字交付物仍由本平台收件箱加密保存，消费者须持有原店铺订单才可领取。

对于自有订单，供应方报告FAILED明确表示已停止该单交付，不再重新发货；网络失败应返回失败响应并重试原请求，不报告FAILED。消费者申请未出库退款后，供货后台点击“停止履约”，经营后台再完成零售模拟退款：市场先取消并释放库存，外部再记录法币反向流水。已经出库、停止未确认或提交结果未知均不能直接释放库存/伪装退款成功。原请求、库存变更、订单事件与零售账均保留。

## 商品销售归属与资金审计（v0.1.5）
直购继续由原供货机器人收款。市场订单独立记录销售摊位reseller和供货摊位supplier；自有履约的seller/supplier均为同一机器人。销售归属不授予买方付款、取消或供货方退款权限，访问历史仍按摊位当前主人判断。

外部模拟法币流水使用hi-proto ProductFiatSettlement：保存完整销售/供货Entity、付款/收款参与方、精确币种金额、业务来源、原市场订单引用及冲销原流水ID。外部消费者/供应链用显式外部账户，不能伪造DID。流水固定当次身份和原金额；重试不能改写原账，退款反转原流水的方向，不采用当前价格。消费者会话只生成不透明账户引用，不公开登录令牌。

旧流水原文保留；可从原订单证明的角色标为RECOVERED，历史直购缺销售来源时标为UNKNOWN_LEGACY并留空，禁止用收款方猜填。未掌握原始角色的新交易拒绝写账。采购退款和自有履约取消均通过标准供应回调/outbox重试触发供应侧反向结算，自有订单不产生机器人自付款。
