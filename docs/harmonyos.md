# HarmonyOS 支持分析与设计草案

> 状态：仅分析，暂不实现。  
> 最后更新：2026-12-22

## 1. 背景与目标

评估 APDS 支持 HarmonyOS（纯血 HarmonyOS NEXT）内测分发的可行性，并确定一个**不改造现有 iOS/Android 代码结构和设计**的接入方式。

本文记录分析结论和待确认的设计项，后续可继续修改。

## 2. 设计原则

- 不把 HarmonyOS 作为第三种 `Platform` 接入现有 `Project` / `Build` 流程。
- 不修改现有 Proto、Ent 表、`internal/biz/distribution`、`internal/service/distribution`、`internal/pkg/apppackage`、`internal/pkg/installpage`、`/updates` 以及现有 Web 控制台。
- 不提前抽象通用 `Platform` 接口；等真的出现更多平台需求时再考虑。
- 鸿蒙相关能力做成自包含模块，自己管理自己的表、路由、解析、签名、证书和页面。
- 服务端只托管已签名 HAP，并生成、签名 `manifest.json5`，不重签 HAP。
- 优先保持 APDS 单二进制、单进程部署；只有要求现有文件零改动时才考虑独立 sidecar 进程。

## 3. 鸿蒙分发链路

### 3.1 谁负责什么

| 对象 | 完成方 | APDS 的角色 |
| --- | --- | --- |
| HAP 本体签名 | 开发者或 CI，使用发布证书 `.p12` + `.cer` + 指定设备发布 Profile `.p7b` | 只接收已签名 `.hap`，不修改、不重签 |
| Profile（`.p7b`） | 华为 AppGallery Connect 签发，包含测试设备 UDID | 可选：解析并展示信息，不生成 |
| `manifest.json5` | 分发平台用与 HAP 同源的 `.p12` 私钥签名 | 生成并签名 |
| 安装动作 | 华为浏览器点击 DeepLink，拉起系统安装器 | 安装页提供 DeepLink 按钮 |

蒲公英当前也是这个模式：开发者本地上传已签名 HAP，再上传 `.p12`（证书密码、密钥别名），由平台完成 `manifest.json5` 签名。

### 3.2 安装流程

1. 用户在 HarmonyOS NEXT 设备的华为浏览器中打开 APDS 安装页。
2. 用户点击安装按钮，页面打开：

   `store://enterprise/manifest?url=<URL 编码后的 manifest.json5 地址>`

3. 系统安装器下载 `manifest.json5`，校验 manifest 签名、版本信息等。
4. 安装器按照 `manifest.json5` 中的 `modules` 列表下载图标、HAP、HSP，并校验 `packageHash`。
5. 安装器校验 HAP 签名、Profile 类型、设备 UDID 是否在 Profile 名单中，全部通过后安装。

注意：系统安装器拉取 manifest、HAP、图标时**不会携带 APDS 的浏览器 cookie**，因此密码保护不能复用当前基于 `?grant=` 和 unlock cookie 的方案。

### 3.3 关键约束

- 仅支持纯血 HarmonyOS NEXT，建议在华为浏览器中操作。
- 安装按钮必须由用户点击触发，不能自动跳转；DeepLink 不能直接输入地址栏打开。
- 全链路必须 HTTPS，证书需被系统信任（自签证书不可用）。
- `deployDomain` 只能是域名，不能包含协议头和端口号。
- manifest、图标、HAP、HSP 的 URL 域名必须与 `deployDomain` 一致。
- `packageUrl` 不能带查询参数，且路径以 `.hap` 或 `.hsp` 结尾。
- manifest 文件 URL 必须以 `.json5` 结尾，内容要求为严格 JSON（扩展名是 `.json5`，但不需要 JSON5 语法）。
- `.p12` 必须是发布证书，不能是调试证书；Profile 必须是“指定设备发布”类型（`app-distribution-type: internaltesting`）。
- 测试设备需先加入 Profile，增加或更换设备通常需要重新生成 Profile 并重新签名 HAP。
- 只支持 `.hap` 作为主安装包；`.har`、`.app` 不能作为主安装包；内部 HSP 依赖需要单独处理。

### 3.4 参考实现的行为

蒲公英的已知限制（平台自身限制，不一定是鸿蒙限制）：

- 同一应用暂不支持上传多个 `.hap`。
- 支持在 HAP 之外单独上传内部 `.hsp` 依赖。
- 不支持 `.app`、`.har` 作为主包，不支持元服务。

hpack 的做法：

- 自动收集多个 HAP/HSP，生成 `modules` 数组。
- 调用官方 `hap-sign-tool.jar` 签 HAP。
- 调用官方 `manifest-sign-tool-1.0.0.jar` 签 manifest。
- 生成安装页，页面通过 `store://enterprise/manifest?url=...` 拉起安装。

## 4. 总体方案：独立鸿蒙模块

### 4.1 方案比较

| 方案 | 现有代码改动 | 部署 | 控制台 | 结论 |
| --- | --- | --- | --- | --- |
| 接入现有 `Platform` 枚举 | 涉及 Proto、Ent、Service、Web、CLI、安装页、解析器等 | 不变 | 统一 | 不采用，侵入性太强 |
| 进程内独立模块 | 只增加配置、启动挂载和新增表 | 单进程单二进制 | 独立 `/harmony` 页面，可选加入口 | **推荐** |
| 独立 sidecar 服务 | 理论为零 | 多进程、多配置、独立数据库 | 独立 | 仅在要求现有文件零改动时采用 |

### 4.2 推荐形态：进程内独立模块

建议新增一个自包含包（例如 `internal/harmony` 或 `internal/extension/harmony`），由 `cmd/server` 按配置启用。

模块内部拥有：

- HAP 解析器
- `manifest.json5` 生成与签名器
- `.p12` 证书管理
- 鸿蒙项目、版本、制品、签名配置等数据表
- 上传、下载、安装页、更新检查等路由
- 独立管理页面或独立前端入口
- 自己的测试和测试数据

### 4.3 不与现有核心共享的内容

- 不复用 `Project` / `Build` 表。
- 不复用 `build.Platform`、`project.Platform` 枚举。
- 不复用 `apppackage.ParseReader` 的平台分支。
- 不复用 `installpage.Renderer` 的 iOS/Android 分支。
- 不复用现有 `/updates` 和密码下载授权逻辑。

### 4.4 与现有 APDS 的接触点

同进程运行时，预计只需要：

1. 配置结构增加可选 `harmony` 配置段。
2. 服务启动时挂载鸿蒙模块路由。
3. 数据库新增鸿蒙模块自己的表（现有表结构不变）。
4. 管理后台登录方式需要单独确认，见“开放问题”。

如果这几点也不能接受，则改用独立 sidecar。

### 4.5 建议路由草案

以下路径仅为草案，后续可调整；重点是避免与现有路由冲突。

- 公开安装页：`/harmony/get/<release-id>`
- manifest：`/harmony/get/<release-id>/manifest.json5`
- 包下载：`/harmony/d/<path-token>/<filename>.hap`（不带查询参数）
- 图标：`/harmony/icons/<release-id>.png`
- 更新检查：`/harmony/updates`
- 管理入口：`/harmony/` 或 `/harmony/admin/...`

现有 Web 控制台只占用了 `/` 和 `/assets`，`/harmony` 前缀不会冲突。

## 5. 模块内部设计草案

### 5.1 数据模型

建议从第一天就按“一个版本对应多个制品”设计，避免后续支持多 HAP/HSP 时改表。此改动只发生在新模块内部。

暂定实体：

- `HarmonyApp`：应用信息（`bundleName`、名称、slug、访问控制配置等）。
- `HarmonyRelease`：一次发布（`versionCode`、`versionName`、更新日志、状态、发布时间等）。
- `HarmonyArtifact`：产物列表（主 HAP、feature HAP、HSP；模块名、模块类型、`deviceTypes`、文件名、存储 key、SHA256、大小、签名状态等）。
- `HarmonySigningConfig`：应用级签名配置（加密保存的 `.p12`、别名、证书指纹、创建/轮换时间等；私钥和密码永不通过 API 返回）。

### 5.2 HAP 解析

- HAP 是 ZIP，Stage 模型下包内包含 `module.json`（明文 JSON）、`pack.info`、资源目录等。
- 使用 Go 标准库 `archive/zip` + `encoding/json` 自写解析器。
- 需要读取：
  - `app.bundleName`
  - `app.versionCode` / `app.versionName`
  - 应用名称、图标引用（`$string:...` / `$media:...` 需要做简单资源解析）
  - `module.name` / `module.type` / `module.deviceTypes`
  - API 版本信息（`minAPIVersion` / `targetAPIVersion` 等，具体字段和格式化规则需用真实包确认）
- 需要检查 HAP 是否已签名（至少识别签名块，拒绝未签名包）。
- 如需展示 Profile / UDID 信息，需要解析 HAP 签名块中的 Profile；一期可以先不做。

### 5.3 `manifest.json5` 生成与签名

已知官方工具行为（来自 `manifest-sign-tool-1.0.0.jar` 逆向分析，非公开规范）：

- 使用随包私钥对 `app` 对象重新序列化后的 JSON 做 `SHA256withECDSA`。
- 签名结果做 Base64 后写入 `sign` 字段。
- 不是对原文件字节直接签名，也不是 CMS/PKCS#7 签名。
- 1.0.0 版本实际参与签名的字段只有：
  `bundleName`、`bundleType`、`label`、`minAPIVersion`、`modules`、`targetAPIVersion`、`versionCode`、`versionName`。
- `deployDomain`、`icons` 不在该版本的签名对象内。
- 字段顺序、类型、空值处理都会影响签名结果。

风险：

- 官方没有公开签名规范，签名内容依赖闭源工具的内部序列化行为。
- 华为工具升级或新 API 版本可能导致签名对象变化。
- 因此实现时应提供签名器接口：
  - 主实现：纯 Go，使用标准库 `crypto/ecdsa`、`crypto/sha256`、`encoding/base64`，保持单二进制。
  - 兜底：可配置调用官方 `manifest-sign-tool-1.0.0.jar`。
  - 验证：用官方工具的 `-operation verify` 对 Go 生成的签名做兼容性回归测试。
  - 上线前必须做真实 HarmonyOS NEXT 设备安装测试。

### 5.4 `.p12` 与密钥管理

- `.p12` 必须和签名 HAP 使用的是同一张发布证书。
- 需要支持上传、替换、删除，记录别名和证书指纹。
- 上传时应校验密码、私钥类型（ECC P-256）以及能否解析出私钥。
- 可选校验：`.p12` 公钥是否与 HAP 签名证书公钥一致。
- 私钥和密码需要加密存储，日志中不能出现密码，备份时一并考虑。
- 读取 `.p12` 优先使用 `software.sslmate.com/src/go-pkcs12`；需用真实华为证书验证是否支持分开的 keystore 密码 / 密钥密码以及多密钥别名。如不支持，再评估支持多密码/别名的实现或调用外部工具。

另一种可选方向（待评估）：

- 由开发者的 CI 直接生成并签名 `manifest.json5`，连同 HAP 一起上传；APDS 完全不保存私钥。
- 代价是上传流程更复杂，manifest 中的 URL 和域名必须在签名前确定。

### 5.5 URL、密码保护与同域约束

- 公开项目：`packageUrl` 使用无查询参数的路径即可满足要求。
- 受密码保护的项目：
  - 不能使用 `?grant=`。
  - 系统安装器不会携带 cookie。
  - 需要路径式能力 token，例如 `/harmony/d/<token>/<filename>.hap`。
  - token 可以是长期有效的 HMAC 路径签名，也可在修改密码时失效；有效期需覆盖系统安装器拉取资源的时间。
- `deployDomain` 按请求的域名生成时，需要保证 manifest、图标、包地址使用同一个 base host。
- 非 HTTPS、带非默认端口、多下载域名等场景需要明确拒绝或降级。

### 5.6 安装页

- 平台标识显示 HarmonyOS。
- 安装按钮必须由用户点击后打开 `store://enterprise/manifest?url=<encoded manifest URL>`。
- 提示用户使用华为浏览器，并说明仅支持纯血 HarmonyOS NEXT。
- 不使用 iOS 的 `.plist` 和 UDID 获取入口。
- 二维码仍然指向安装页，不直接编码 `store://`。

### 5.7 更新检查

- 使用模块自己的 `/harmony/updates`，不改现有 `/updates`。
- 版本比较以 `versionCode` 为主（与 Android 的 versionCode 语义类似），`versionName` 作为辅助展示。
- 返回字段可参考现有 `/updates`，但路径和实现保持模块独立。

### 5.8 管理后台

- 鸿蒙模块需要管理：应用、版本上传、制品列表、更新日志、`.p12` 配置、安装链接和二维码。
- 为了不修改现有 React 控制台，可以先提供模块自己的页面。
- 是否需要与现有控制台统一登录待确认。

## 6. 依赖与库结论

| 能力 | 现成库情况 | 计划 |
| --- | --- | --- |
| HAP 元数据解析 | 没有官方或成熟的 Go HAP 解析库 | 自己用标准库解析 ZIP + `module.json` |
| HAP 图标提取 | 无成熟专用库 | 自己解析资源引用并提取 |
| HAP 签名校验 / 签名块解析 | 无 Go 库 | 一期只检查签名块；完整解析后续自研或调用 `hap-sign-tool` |
| `.p12` 读取 | 有成熟库，但多密码/多别名支持需验证 | `go-pkcs12`，必要时换实现 |
| `manifest.json5` 签名 | 没有公开规范、没有 Go 库 | 自研纯 Go 签名器，保留官方 jar 兜底 |
| JSON5 解析 | 不需要 | 输出严格 JSON 即可 |
| CMS / PKCS#7 | 不需要 | manifest 签名不是 CMS |
| 系统安装器 | 不需要实现 | 只负责生成 DeepLink 和托管资源 |

结论：没有“引入一个 Go SDK 就完成”的方案；核心部分需要自己实现，但实现量集中在独立模块中，不污染现有代码。

## 7. 风险与限制

1. **签名规范不公开**：manifest 签名依赖闭源工具行为，必须持续做兼容测试和真机回归。
2. **多 HAP / HSP**：真实鸿蒙工程可能包含 feature HAP 和内部 HSP；单 HAP 只能覆盖简单应用。新模块表结构应从第一天支持多制品。
3. **证书和 Profile 生命周期**：设备 UDID 要先在 AGC 注册，Profile 会过期，增删设备需重签；APDS 不能替代 AGC。
4. **私钥托管风险**：服务端保存 `.p12` 是高敏感能力，需要加密、权限控制、脱敏和备份策略。
5. **真机依赖**：模拟器不足以验证安装链路，需要 HarmonyOS NEXT 真机和华为浏览器；测试矩阵至少覆盖不同 API 版本。
6. **API 版本格式差异**：不同 SDK 版本下 `minAPIVersion` / `targetAPIVersion` 的写法存在差异，需要从真实 HAP 中核对。

## 8. 分阶段范围（暂定）

### 一期 MVP

- 纯血 HarmonyOS NEXT。
- 公开下载的应用。
- 单个已签名 entry HAP（数据模型预留多制品）。
- 应用级 `.p12` 上传与校验。
- 生成并签名 `manifest.json5`。
- 安装页 DeepLink + 华为浏览器提示。
- `/harmony/updates` 更新检查。
- 独立管理页面。

### 二期

- 多 HAP / HSP 上传与 `modules` 生成。
- Profile / UDID 信息解析展示。
- 密码保护的路径能力 token。
- `.p12` 轮换与更细的权限控制。
- 调用 `hap-sign-tool` 做上传校验。
- CLI 上传支持。

粗略工作量估计：MVP 约 1–2 周，完整方案约 2–3 周以上；实际取决于真机调试和签名兼容测试情况。

## 9. 开放问题

- 鸿蒙模块是否真的要与现有控制台统一入口，还是独立 `/harmony` 页面即可？
- 管理后台是复用现有管理员 session，还是模块自己实现登录？现有管理员鉴权在 `mount` 包内私有，需要确定薄适配方式。
- 是否接受在 APDS 服务端保存 `.p12` 私钥，还是采用 CI 预签名 manifest 的方案？
- 一期是否必须支持 HSP / 多 HAP？
- 受密码保护的项目是一期支持还是暂不支持？
- 域名规划：是否固定单一 HTTPS 域名？`download_base_urls` 多域名是否需要支持鸿蒙？
- 官方 `.p12` 实际使用的密码、别名格式是否与 `go-pkcs12` 完全兼容？
- 不同 API 版本下 manifest 字段和签名对象的差异，需要哪些真机/工具版本做兼容测试？

## 10. 参考链接

- [蒲公英：鸿蒙 HarmonyOS 应用内测分发](https://www.pgyer.com/doc/view/harmonyos)
- [华为：构建 Deeplink 实现下载应用（指定设备发布）](https://developer.huawei.com/consumer/cn/doc/App/agc-help-internal-test-release-app-0000002260691994)
- [华为 FAQ：描述文件 sign 字段如何生成](https://developer.huawei.com/consumer/cn/doc/doccenter-dev-faq/faqs-appgallery-9)
- [华为 FAQ：指定设备发布常见错误码](https://developer.huawei.com/consumer/cn/doc/doccenter-dev-faq/faqs-appgallery-93)
- [华为：Stage 模型应用程序包结构](https://developer.huawei.com/consumer/cn/doc/HarmonyOS-Guides/application-package-structure-stage)
- [hpack：鸿蒙内测分发工具](https://github.com/iHongRen/hpack)
- [SSLMate go-pkcs12](https://pkg.go.dev/software.sslmate.com/src/go-pkcs12)
- [ggpslop/go-pkcs12（支持别名和多密码）](https://github.com/ggpslop/go-pkcs12)
