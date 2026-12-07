# 抓包第五期可靠性验收矩阵

## 2026-12-04 · 产品证书二维码四维回归

仅使用临时文件、合成Repository/HTTP请求和合成浏览器API。没有安装手机证书、控制iOS界面或连接业务数据库。纯UI图案不供扫码，不能当成二维码解码/真机安装证据。

| 用例ID | 场景类型 | 用例标题 | 前置条件 | 测试步骤 | 测试数据 | 预期结果 | 优先级 | 对应/状态 |
|---|---|---|---|---|---|---|---|---|
| TC-CAPCERT-P-001 | POSITIVE | 新建与运行状态分离 | 实际组件、合成API | 1. 新建draft；2. 切换running；3. 返回公钥元数据 | 合成会话/PNG数据 | draft不启动/不请求；运行后自动显示证书二维码 | P0 | mobileCertificate.test.mjs、Chrome通过 |
| TC-CAPCERT-P-002 | POSITIVE | 实际证书有效期与指纹 | 临时有效CA文件 | 1. 读取；2. 对比DER摘要/NotAfter；3. 查看卡片 | 合成十年CA | 元数据准确，不暴露DER于JSON或含私钥 | P0 | TestPublicCertificateExactMetadataAndPublicOnly通过 |
| TC-CAPCERT-P-003 | POSITIVE | 指定设备直接下载 | 活跃合成worker/running会话 | 1. 用声明peer请求；2. 验响应头/公钥/审计 | 合成IPv4、DER | 无需登录，仅.cer/no-store/公钥；原控制鉴权仍有效 | P0 | TestDeviceCertificateOnlyLiveDeclaredPeerAndAudit / TestCaptureCertificateHTTPOnlyPublicBytesAndActualPeer通过 |
| TC-CAPCERT-N-001 | NEGATIVE | 其他设备/伪造转发头 | 合成handler | 1. 换peer；2. 填X-Forwarded-For/X-Real-IP | 非声明地址 | 拒绝，不返回证书 | P0 | 核心及HTTP测试通过 |
| TC-CAPCERT-N-002 | NEGATIVE | loopback代理绕过 | 同上 | 1. 从loopback请求目标手机会话 | 本机代理peer | 拒绝，不因转发头放行 | P0 | 同上通过 |
| TC-CAPCERT-N-003 | NEGATIVE | 私钥/混合PEM/超限 | 临时公钥文件 | 1. 替换为各非法内容；2. 读取 | PRIVATE KEY、混合PEM、16385字节 | 全部拒绝，不删除/改写原文件 | P0 | TestPublicCertificateRejectsUnsafeContentsAndPaths通过 |
| TC-CAPCERT-N-004 | NEGATIVE | 链接与无效证书 | 临时目录 | 1. 替换文件或conf为链接；2. 填非CA/过期/未来日期 | 合成文件/证书 | 不跟随链接，不分发无效CA | P0 | 同上通过 |
| TC-CAPCERT-N-005 | NEGATIVE | 停止/失联/回收/未知会话 | 合成worker和状态 | 1. 遍历非running；2. 移除worker；3. 撤销runtime | draft/starting/stopping/stopped等 | 下载拒绝；页面清除旧二维码 | P0 | 核心、Node与Chrome通过 |
| TC-CAPCERT-N-006 | NEGATIVE | 任意方法/路径/query | 合成router | 1. POST；2. 换私钥路径；3. 加query | 非法HTTP请求 | 404，无公钥内容 | P1 | HTTP测试通过 |
| TC-CAPCERT-E-001 | EXCEPTION | 正文/审计读取中取消或失败 | 合成context/Repository | 1. 取消context；2. 注入审计失败 | context.Canceled/合成故障 | 不返回下载成功、不泄漏底层错误 | P0 | TestDeviceCertificateFailureCancellationAndParallelReads通过 |
| TC-CAPCERT-E-002 | EXCEPTION | 后端未加载/网络失败 | 实际组件与可控Promise | 1. 无能力标识；2. reject请求；3. 点击重试 | 旧后端、合成故障 | 清晰提示，不冒充二维码成功；可重试恢复 | P1 | Node与Chrome通过 |
| TC-CAPCERT-C-001 | CONCURRENCY | 并发公钥读取/会话切换迟到 | 合成worker/组件 | 1. 16并发读取；2. 切会话后返回旧请求；3. 卸载 | 16请求、先后两会话 | 字节一致、16审计；旧请求取消且不恢复旧二维码 | P0 | 核心race与Node通过 |

核心race 1.387秒、HTTP及原鉴权race 2.064秒、52项Node与Go全量/前端构建通过。Chrome以真实iframe视口390/900/1440验证无横向溢出（clientWidth=scrollWidth），步骤弹窗Esc关闭/焦点返回及错误/停止/旧后端状态通过；不等于iOS扫码。固定域名与真实手机链路本轮仍未完成，不声称证书已安装。

## 2026-12-04 · 单台 iOS 合成入口验收

本批为服务端夹具和人工Safari配合，不是手机UI自动化；Android ARTEMIS不能用于本次iOS设备，未转用其他设备或安装自动化框架。用户只打开测试页，HTTPS另需手动信任唯一短期测试CA；不设置系统代理、不采集个人内容。临时入口全部本地mock、只允许声明设备和loopback；结束只清理本次随机合成数据。真实设备标识/地址/证书摘要不写入仓库。

| 用例ID | 场景类型 | 用例标题 | 前置条件 | 测试步骤 | 测试数据 | 预期结果 | 优先级 | 执行状态/对应 |
|---|---|---|---|---|---|---|---|---|
| TC-CAP5PHONE-P-001 | POSITIVE | 单台Safari真实HTTP进入代理 | 声明私有设备IP/现有Bonjour名称、显式集成开关 | 1. 启动夹具；2. Safari无痕打开临时URL；3. 核对SQL来源/UA/路径 | 随机路径、固定合成JSON | 设备peer和iPhone UA准确，HTTP200 | P0 | 已通过，TestPhoneHTTPAcceptanceHelper |
| TC-CAP5PHONE-P-002 | POSITIVE | 手机响应全文完整 | 同上且已到达 | 1. 按flow读取正文；2. 验全文SHA和预期字节 | 本次JSON | 无截断/错正文冒充成功 | P0 | 已通过，同上 |
| TC-CAP5PHONE-P-003 | POSITIVE | 停止后归档完整 | 手机HTTP已校验 | 1. 停止自身worker；2. 解析原生归档 | 本轮合成会话 | stopped且无warning，health完整、记录包含手机和本机自检 | P0 | 已通过，3记录不等于3次手机请求 |
| TC-CAP5PHONE-P-004 | POSITIVE | iOS信任后HTTPS入口 | Mac端自检通过，用户手动安装/信任短期测试CA | 1. Safari打开测试HTTPS；2. 核对TLS=true/SNI/peer/UA/正文；3. 验归档 | 独有名称CA、一次性路径 | TLS及字节和归档均完整；结束后提示移除仅本次证书 | P0 | Mac预检通过；手机步骤待确认 |
| TC-CAP5PHONE-N-001 | NEGATIVE | 其他设备或伪造转发头 | 合成证书handler | 1. 设置其他peer；2. 伪造X-Forwarded-For | RFC5737合成地址 | 404且无证书内容 | P0 | 已通过，TestPhoneAcceptanceCertificateGuards |
| TC-CAP5PHONE-N-002 | NEGATIVE | 非GET拒绝 | 同上 | 1. 对准确路径发送POST | POST | 404且无正文 | P0 | 已通过，同上 |
| TC-CAP5PHONE-N-003 | NEGATIVE | 私钥路径拒绝 | 同上 | 1. 请求mitmproxy-ca.pem | 非公开下载路径 | 404，无私钥/文件读取 | P0 | 已通过，同上 |
| TC-CAP5PHONE-N-004 | NEGATIVE | 查询参数拒绝 | 同上 | 1. 加任意query | download=1 | 404，无证书正文 | P1 | 已通过，同上 |
| TC-CAP5PHONE-N-005 | NEGATIVE | 非法peer拒绝 | 同上 | 1. 缺失端口；2. 无效IP | 非法RemoteAddr | 404且不panic | P1 | 已通过，同上 |
| TC-CAP5PHONE-N-006 | NEGATIVE | 未信任根不能握手 | 本机独立TLS fixture | 1. 空信任池访问；2. 仅加入公钥CA后重试 | 两个独立TLS transport | 未信任失败，信任后准确主机名校验和正文通过 | P0 | Mac预检通过，非手机证据 |
| TC-CAP5PHONE-E-001 | EXCEPTION | 人工等待超过期限 | 独立临时fixture，无手机请求 | 1. 不打开手机测试页；2. 等待10分钟 | 无请求 | 明确超时失败，不报真机通过；清理自身SQL和临时worker/目录 | P1 | 待独立结果核对 |
| TC-CAP5PHONE-E-002 | EXCEPTION | 手机断网未完成 | 单独允许的网络验收窗口 | 1. 人工断开测试设备网络；2. 观察超时/不完整状态 | 合成请求 | 不将缺失TLS/正文/结束标记当作通过，不动其他会话 | P1 | 未执行，不自动中断用户网络 |
| TC-CAP5PHONE-C-001 | CONCURRENCY | 公钥并发读取稳定 | 合成handler，无真实手机 | 1. 16并发请求准确路径；2. 核对每次字节 | 固定合成公钥字节 | 每次200且相同，仅公钥；无竞态 | P1 | 竞态通过，非多真机并发 |

运行方式：在server目录显式设置TESTCENTER_CAPTURE_INTEGRATION=1、TESTCENTER_CAPTURE_PHONE_HTTP_IP（本次设备）、TESTCENTER_CAPTURE_PHONE_HTTP_HOST（现有可解析Bonjour名称）执行限定TestPhoneHTTPAcceptanceHelper；HTTPS另加TESTCENTER_CAPTURE_PHONE_HTTPS=1。仅本机人工窗口运行，10分钟期限；默认go test不会启动真机夹具。私钥只在Go临时目录且0600，公钥下载限定一次性路径；删除证书需用户在手机手动操作，不要求发送设备密码。

真实HTTP：119.62秒通过，status200、来源/UA/路径、全文SHA与原生归档health均已确认；3归档记录含自检。HTTPS当前仅本机双向信任预检，不宣称手机HTTPS/系统代理/完整平台UI通过。后端全量与新增证书防护定向race通过，未修改产品代码、部署配置、现有CA/证书信任、依赖或schema。无前端修改，未重跑前端构建。

## 2026-12-04 · 受控持续采集补充

新增60秒真实本机代理链路验证，非真机或长时压力验收。K6 → 专用loopback relay → 本次独立mitmdump → 本机合成上游；relay核对完整响应摘要，停止后逐条核对SQL正文、原生归档数量和采集结束标记。2VU、每轮间隔1秒、硬性最多128个128KiB响应（正文上限16MiB）；空K6配置、最小环境、遥测关闭，无业务地址、账号或凭据。

| 用例ID | 场景类型 | 用例标题 | 前置条件 | 测试步骤 | 测试数据 | 预期结果 | 优先级 | 自动化对应 |
|---|---|---|---|---|---|---|---|---|
| TC-CAP5-P-005 | POSITIVE | 持续代理字节正确 | 显式SOAK开关、合成SQL会话/上游 | 1. K6运行60秒；2. 逐响应核对SHA | 2VU、128KiB/次 | 每次状态/长度/摘要正确，全部检查通过 | P0 | TestCaptureSoak60SecondsDataArchiveAndMemory |
| TC-CAP5-P-006 | POSITIVE | 结束后持久化一致 | 同上 | 1. 停止临时worker；2. 遍历SQL；3. 检查原生归档 | 本轮所有成功请求 | 每条正文SHA一致、64KiB预览标截断；SQL/归档/请求数量一致且health完整 | P0 | 同上 |
| TC-CAP5-P-007 | POSITIVE | 自身进程峰值受控 | 已结束的本轮注册子进程 | 1. 读取其ProcessState Rusage；2. 按系统单位归一化 | 轻量合成负载 | 峰值RSS大于0且不超512MiB测试预算；不采样/终止其他PID | P1 | 同上 |
| TC-CAP5-N-008 | NEGATIVE | 独立流量硬上限 | 合成relay、计数器 | 1. 置计数128；2. 再请求一次 | 第129次请求 | 返回429，不再触达上游 | P0 | TestSoakRelayGuardsTrafficAndRejectsCorruption |
| TC-CAP5-N-009 | NEGATIVE | 非法路径/方法/查询 | 合成relay | 1. 逐项发送非法请求；2. 检查上游计数 | POST、其他路径、带URL查询 | 全部拒绝，外部URL不能进入转发目标 | P0 | 同上 |
| TC-CAP5-N-010 | NEGATIVE | 错误正文不能算成功 | 合成返回错误字节的上游 | 1. 请求；2. 核对计数 | 与期望不同的字节 | 返回502，成功计数不增加 | P0 | 同上 |
| TC-CAP5-E-004 | EXCEPTION | 上游错误响应/短读 | 合成上游 | 1. 返回错误状态或少字节；2. 检查relay | 503或短正文 | 返回502，不伪造成功 | P1 | 同上 |
| TC-CAP5-E-005 | EXCEPTION | 客户端取消 | 已取消context的请求 | 1. 发送取消请求；2. 检查成功计数 | context.Canceled | 请求不计成功；无异常逃逸 | P1 | 同上 |
| TC-CAP5-C-004 | CONCURRENCY | 两并发持续采集 | 同SOAK夹具 | 1. 同时2VU运行；2. 停止后核对全部flow | 60秒独立请求 | 无丢失/交叉正文，归档和SQL均完整 | P0 | TestCaptureSoak60SecondsDataArchiveAndMemory |
| TC-CAP5-C-005 | CONCURRENCY | 并发不能冲破剩余预算 | 合成relay剩余32次 | 1. 同时发送64次；2. 检查上游计数 | 64个本机请求 | 恰好32成功/32拒绝，上游仅32次 | P0 | TestSoakRelayConcurrentBudgetCannotOverrun |

首次实测：120请求、15728640字节、120归档记录，峰值RSS103.48MiB，完整性一致。发现K6 gracefulStop不能放在顶层options，已移至constant-vus场景并安排重跑；最终复测值见Plan本批收尾。RSS门槛只约束本次已结束的临时worker，不是宿主/容器新增硬限额，也不证明小时/天级无泄漏或大规模大正文安全。

显式复测（实际server目录；约1分钟，不自动安装K6）：

```sh
TESTCENTER_CAPTURE_INTEGRATION=1 TESTCENTER_CAPTURE_SOAK_INTEGRATION=1 go test -race ./internal/capture -run 'TestCaptureSoak60SecondsDataArchiveAndMemory|TestSoakRelayGuardsTrafficAndRejectsCorruption' -count=1 -v -timeout=3m
```

最终复测：63.049秒通过，120请求、15728640字节、120归档记录，峰值RSS104.09MiB；K6场景配置未再出现未知字段告警。relay请求p95=5.95ms仅是本机合成观测值，不代表实际移动网络/完整平台性能。并发预算、503/短读/取消等另行竞态复测通过，未对现有服务施加流量。

只清理本次生成的合成会话/临时文件；不改平台进程、依赖、表结构、TC弱网、代理设置或证书。首台拟验设备为iOS设备，尚未进行操作，不能标记多设备通过；真实设备标识与资产信息不写入仓库。

## 2026-12-03 · 原有四维矩阵

2026-12-03。按 testcase-generator 的正向、逆向、异常、并发四维整理。下列是后端/本机HTTP合成测试，不是移动端UI用例，不控制任何真实设备。只创建并清理本次随机UUID、capture-test-*所有人的合成capture记录及临时目录；不重启真实平台、MySQL或主机，不修改现有历史。所有步骤中的文件/记录均为夹具。

| 用例ID | 场景类型 | 用例标题 | 前置条件 | 测试步骤 | 测试数据 | 预期结果 | 优先级 | 自动化对应 |
|---|---|---|---|---|---|---|---|---|
| TC-CAP5-P-001 | POSITIVE | 大正文完整校验后只预览前缀 | 临时正文目录 | 1. 写文件和SHA引用；2. 读取预览 | 70000字节 | SHA验证通过，返回65536字节且truncated=true，raw_bytes=70000 | P0 | TestBodyPreviewVerifiesBeyondVisiblePrefix |
| TC-CAP5-P-002 | POSITIVE | 空正文/二进制/中文 | 临时正文目录 | 1. 写三种内容；2. 读取预览 | 空、00ff01、中文 | 空内容不是缺失；二进制保留Base64；中文原样 | P1 | TestBodyPreviewEmptyBinaryAndParallelReads |
| TC-CAP5-P-003 | POSITIVE | 单会话最大容量分页 | 显式启用SQL容量夹具 | 1. 导入5000条；2. 遍历100页；3. 更新已有流 | 5000条、每页50 | 全部ID唯一覆盖；仍能更新已有流；完整详情保留 | P0 | TestCapacity5000PagingK6AndFlowQuota |
| TC-CAP5-P-004 | POSITIVE | 正常完成及重复完成 | 合成SQL活跃会话 | 1. 完成；2. 重复完成 | stopped/不同迟到warning | 首次状态保留，结束审计仅一条 | P0 | TestCompletionSQLCannotResurrectReclaimOrDuplicateAudit |
| TC-CAP5-N-001 | NEGATIVE | 预览范围之外损坏 | 已写入70000字节夹具 | 1. 只改最后一字节；2. 读取 | 前65536字节完全不变 | 拒绝完整性，不删除原文件 | P0 | TestBodyPreviewVerifiesBeyondVisiblePrefix |
| TC-CAP5-N-002 | NEGATIVE | 长度/摘要/状态非法 | 临时完整文件 | 1. 修改引用；2. 逐项读取 | 错长度、错SHA、streamed状态 | 全部拒绝，不用预览前缀推断完整 | P0 | TestBodyPreviewRejectsInvalidLegacyChangedAndLinkedFiles |
| TC-CAP5-N-003 | NEGATIVE | 旧正文缺摘要 | 临时旧格式引用 | 1. 清空SHA；2. 读取 | SHA缺失 | 明确提示无法确认，保留归档核对途径；不假称完整 | P1 | 同上 |
| TC-CAP5-N-004 | NEGATIVE | 路径/归属隔离 | 合成所有人及目录 | 1. 换其他所有人；2. 替换文件或祖先为链接 | 非本人、符号链接 | 拒绝读取/跟随链接 | P0 | TestBodyReadOwnershipAndAncestorSafety |
| TC-CAP5-N-005 | NEGATIVE | 配额+1 | 合成最大容量会话 | 1. 添加第5001个流；2. 检查计数/游标 | 5001个新ID、事件游标MaxEvents+1 | 返回ErrQuota，计数/游标不推进 | P0 | TestCapacity5000PagingK6AndFlowQuota / TestConcurrentDurableAckAndRollback |
| TC-CAP5-N-006 | NEGATIVE | 未知大字段不能进入列表 | 有界合成JSON | 1. 加大URL/错误/扩展；2. 连续投影两次 | 中文/HTML字符、未知扩展 | 每条不超过8KiB，截断有标志/省略号，投影稳定且原详情不变 | P1 | TestFlowSummaryProjectionBoundedAndPreservesDetail |
| TC-CAP5-N-007 | NEGATIVE | 未核实升级不能启动/解析 | 临时源码/配置、归档 | 1. 改源码；2. 用新合同/引擎/归档版本验证 | 未来版本、摘要漂移 | 拒绝且不改原配置/归档；不调用升级安装器或启新worker | P0 | TestUpgrade* / ArchiveChecks.test_newer_archive_format_is_rejected_without_modifying_source |
| TC-CAP5-E-001 | EXCEPTION | 取消及数据库短暂失败 | 取消context、脚本化失败adapter | 1. 取消读取/事务；2. 令重试前两次失败 | 已取消请求、0延迟测试计划 | 不推进游标；第三次恢复；次数/每次时限有界 | P0 | TestCompletionRetry* / TestConcurrentDurableAckAndRollback |
| TC-CAP5-E-002 | EXCEPTION | 故障超过重试预算 | 合成失败adapter | 1. 每次返回故障；2. 耗尽预算 | 永久故障 | 停止重试，保留未确认语义；生产最多6次，后台45秒预算，需恢复时明确日志 | P1 | TestCompletionRetryRecoversAndIsBounded |
| TC-CAP5-E-003 | EXCEPTION | 失联/暂停/磁盘/队列 | 临时控制进程、合成故障注入 | 1. 中断临时进程或暂停；2. 注入写盘失败/队列满；3. 检查health | 真实60秒看门狗、SIGSTOP、OSError、128队列 | 退出/告警明确；不把过程结束当作数据完整 | P0 | reliability_integration_test / backend_crash_integration_test / test_bridge.py |
| TC-CAP5-C-001 | CONCURRENCY | 同一事件并发ACK幂等 | 合成SQL活跃会话 | 1. 16线程发送相同序号/字节；2. 读取游标/计数 | 16份相同事件 | 仅一条流量和一次序号推进，ACK均成功 | P0 | TestConcurrentDurableAckAndRollback |
| TC-CAP5-C-002 | CONCURRENCY | 多所有人并发分页 | 本机专用fixture HTTP监听 | 1. K6 6VU/120轮；2. 每轮本人/跨所有人读取 | 2个合成所有人、240次HTTP | 本人页面有界且不含私有详情；跨所有人404 | P0 | capture_paging_fixture.js |
| TC-CAP5-C-003 | CONCURRENCY | 并发读与迟到完成 | 临时文件、合成SQL | 1. 16线程读；2. 回收中收到迟到完成 | 不可变正文、deleting状态 | 字节一致；完成重试不复活回收会话 | P0 | TestBodyPreviewEmptyBinaryAndParallelReads / TestCompletionSQLCannotResurrectReclaimOrDuplicateAudit |

## 本轮执行证据

- 5000条真实合成SQL数据、100页完整遍历，K6 6VU/120轮/240次HTTP，360个断言100%通过；本机混合请求（含预期404）p95=8.87ms。夹具直接调用实际Store.Session/Flows，不是平台登录/Gin接口端到端性能，也不是6台真机或生产SLA。容量用例总计1.837秒，数据仅为合成元信息，不代表5000个大正文流同时驻留内存。
- 抓包竞态集成115.140秒通过；本轮明确跳过TestPhase4ScriptAndNetworkSameMaster和TestPhase4WeakNetworkRateLossAndCleanup，不重配tc。覆盖临时控制后端崩溃、真实生产60秒失联看门狗、单独临时worker暂停、本人恢复隔离、容器原生编辑/正文摘要和规则/HAR/回收等。
- Python34项及Node47项通过；完整Go回归与前端构建按最终Plan收尾记录。测试中4GiB配额采用稀疏文件逻辑长度，写盘失败用合成OSError，均未实际填满物理磁盘。
- 原生引擎/合同/配置/归档兼容门禁使用固定当前版本和合成未来版本/源码副本；没有安装新mitmproxy或执行真实跨版本升级/回滚。

## 安全复测

默认Go测试不创建SQL夹具。容量测试需显式设置：

```sh
TESTCENTER_CAPTURE_INTEGRATION=1 TESTCENTER_CAPTURE_LOAD_INTEGRATION=1 go test -race ./internal/capture -run 'TestCapacity5000PagingK6AndFlowQuota|TestConcurrentDurableAckAndRollback' -count=1 -v -timeout=3m
```

在实际项目server目录执行。K6脚本只接受Go夹具提供的127.0.0.1临时端口和capture-test-*标识；无写接口，不使用真实Cookie/Token。Go启动K6时给空配置和最小环境，禁用遥测，不加载用户默认输出/云配置。不要将它改为平台或外部地址压测。

## 仍未验收的真实边界

- 多台真实设备/实际Wi-Fi、真机扫码和证书链路，平台固定域名端到端。
- 整台Mac/VM休眠、拔盘、实际物理磁盘耗尽、持续内存压力/OOM及长时大正文负载；不会为了验收破坏当前机器/服务。
- 真正的新版本依赖安装、数据迁移、升级/回滚；门禁测试不是这些操作的等价物。
- 完成状态落库持续失败超过预算时，日志明确要求恢复；控制租约失效仍按原设计停用抓包模块，不能承诺数据库永久不可用时自动恢复全部状态。
- Safari/Firefox/辅助技术和用户暂缓的LAN HTTPS。因本轮仅改后端和合成测试，没有声称新增页面验收。
