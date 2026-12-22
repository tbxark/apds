# HarmonyOS 指定设备分发 SPEC

> 状态：独立实现规范草案
>
> 版本：v1.0
>
> 最后更新：2026-12-22
>
> 适用对象：独立仓库、独立静态站点或独立服务

## 1. 决策

APDS 项目不适合在现有产品中加入纯血 HarmonyOS（HarmonyOS Stage 应用）分发支持。

原因不是单纯增加一种安装包格式，而是鸿蒙指定设备发布包含一套独立的发布模型：

- HAP/HSP 必须由开发者在 CI 中使用 AGC 发布证书和指定设备 Profile 签名。
- 测试设备必须加入 Profile，增加或更换设备后需要重新签发 Profile 并重签安装包。
- 安装入口不是安装包 URL，而是需要另行生成和签名的 `manifest.json5`、华为浏览器以及 `store://enterprise/manifest` DeepLink。
- manifest 必须使用与 HAP 相同的私钥签名，但工具链、签名过程和字段规则与 iOS/Android 完全不同。
- 安装器独立下载 manifest、图标和包，不携带平台的浏览器 cookie；包地址不能带查询参数。
- 发布 URL、manifest 内容、最终签名包哈希和设备 Profile 相互依赖，无法无损映射到 APDS 现有的 `Project` / `Build` 模型。

把这些差异塞入 APDS 会引入一个完整的新分发域；抽象成通用插件或组件协议也会扩大 APDS 的维护面。因此：

- APDS 只支持原有 iOS 和 Android，不增加鸿蒙 `Platform`、数据表、路由、安装页或插件加载机制。
- 鸿蒙分发需要时，应使用独立仓库和独立部署实现本规范。
- 独立实现不得依赖 APDS 的内部数据库、存储、鉴权、cookie、Proto 或 Go 包。
- APDS 代码保持不变；需要统一入口时，外部链接应放在文档、部署门户或反向代理配置中。

本规范定义独立实现必须满足的最小外部行为。实现语言、框架、数据库和目录结构可以自行选择。

## 2. 规范用语

本文使用以下限定词：

- **必须 / MUST**：实现必须满足，否则不视为符合本规范。
- **应该 / SHOULD**：除非有明确理由，否则应当满足。
- **可以 / MAY**：可选能力。

协议发生不兼容变化时必须提升主版本号。v1 实现不得要求 APDS 同步修改。

## 3. 范围

### 3.1 支持范围

v1 只覆盖 AGC“指定设备发布”（原“内部测试”）：

- HarmonyOS Stage 应用。
- 使用发布证书和指定设备发布 Profile 签名的 HAP。
- 一个主 `entry` HAP。
- 数据模型应该允许同一发布关联多个 feature HAP 和应用内 HSP。
- 一个规范 HTTPS 域名。
- CI 预先生成并签名 manifest，分发端不持有应用签名私钥。
- 公开安装页、二维码和只读下载。

### 3.2 非目标

v1 不包含：

- iOS、Android 或 APDS 数据模型兼容。
- APDS 插件、Go `plugin`、组件协议或共享运行库。
- 服务端保存 `.p12`、密码、别名并代为签名。
- 自动生成 AGC 发布证书、Profile 或管理设备 UDID。
- 密码登录、cookie 授权或按用户授权下载。
- 元服务、`.app`、`.har` 或调试包分发。
- In-house 企业分发、华为应用市场、邀请测试。
- 多域名、多租户、付费、灰度发布和设备管理。

系统安装器负责最终证书、Device Profile 和设备绑定校验。分发端只负责保证发布的是一个来源可信、内容未改写且 URL/hash 一致的发行集合。

## 4. 角色和信任边界

| 角色 | 责任 |
| --- | --- |
| AGC | 管理应用、发布证书、指定设备 Profile 和允许安装的设备 |
| CI / 发布者 | 构建并签名 HAP/HSP，计算最终包哈希，生成并签名 manifest |
| 分发端 | 保存最终文件，原样提供 HTTPS、`HEAD`、Range 和安装页 |
| 系统安装器 | 下载 manifest、图标和包，校验签名、哈希、版本、Profile 和设备 |

信任规则：

- 分发端必须把安装包视为不可修改的最终字节，不得重签、重新打包、压缩或改写。
- 分发端不得持有用于签 HAP 或 manifest 的私钥。
- 修改 Profile 或重新签名 HAP 后，必须产生新的发布版本，不得覆盖已有版本。
- 包和设备是否合法最终由系统安装器判断；分发端的校验不能替代真机验证。

## 5. 合规模式

### 5.1 静态发布模式（最低要求）

静态发布模式不需要数据库或管理服务：

1. CI 生成签名包、图标和签名 manifest。
2. CI 将同一个发布的所有文件写入独立目录。
3. 发布过程使用临时前缀上传，完整后原子切换。
4. HTTPS 静态服务器按第 8 节要求提供文件。

静态发布模式适合小范围指定设备测试。随机发布路径降低被枚举和被搜索到的概率，设备限制仍由 AGC Profile 完成。

### 5.2 管理服务模式（可选）

管理服务在静态发布行为之上增加草稿、上传、校验、发布、撤销和清理能力。它可以拥有自己的数据库、存储、管理员鉴权和备份，但必须与 APDS 完全独立。

管理 API、CLI 和界面不属于跨系统兼容协议。实现可以自主设计这些接口，但必须保证第 7 节的不变量和第 8 节的公共 HTTP 行为。

## 6. 发布模型

### 6.1 发布标识

每次发布必须获得不可复用的 `release_id`：

- 至少包含 128 位随机熵，或由不可预测的等价标识构成。
- 只能包含 URL 安全字符，建议使用小写十六进制或 base64url。
- 发布后不可修改，也不能复用于另一个版本。
- 修改任何 HAP、HSP、图标、Profile、签名或 manifest 字段后，必须创建新的 `release_id`。

### 6.2 公共 URL

v1 实现必须使用一个固定的规范 origin 和以下公共路径：

| 用途 | 方法 | 路径 |
| --- | --- | --- |
| 安装页 | `GET` | `/r/<release_id>/` |
| manifest | `GET`、`HEAD` | `/r/<release_id>/manifest.json5` |
| HAP/HSP | `GET`、`HEAD` | `/r/<release_id>/packages/<filename>.hap` 或 `.hsp` |
| 普通图标 | `GET`、`HEAD` | `/r/<release_id>/icons/normal.png` |
| 大图标 | `GET`、`HEAD` | `/r/<release_id>/icons/large.png` |

物理存储可以不同，但上述 URL 在发布后必须永久稳定，直到主动撤销或清理。

规范 origin `PUBLIC_BASE_URL` 必须：

- 以 `https://` 开头。
- 使用域名，不使用 IP 地址。
- 使用默认 HTTPS 端口，不在 URL 中显式写端口。
- 没有查询参数、片段和路径前缀；例如 `https://harmony.example.com`。
- 与 manifest 中 `deployDomain` 完全一致。

实现不得根据请求的 `Host` 动态生成 manifest 或安装链接。

### 6.3 推荐目录

静态发布可以使用如下布局：

```text
releases/<release_id>/
  index.html
  manifest.json5
  packages/
    entry.hap
    feature.hap
    shared.hsp
  icons/
    normal.png
    large.png
```

文件权限应只读。公共服务器必须关闭目录索引，并拒绝符号链接、`..` 路径穿越和未登记文件。

一个发布目录只有在全部文件通过校验后才能对外可见。禁止先公开 manifest，再逐个补传其引用的包。

## 7. 构建、签名和发布

### 7.1 前置材料

发布者必须准备：

- 与目标应用包名匹配的 AGC 发布证书 `.cer`。
- 申请发布证书时使用的 `.p12`、别名、keystore 密码和 key 密码。
- 只为指定测试设备签发的 Profile `.p7b`，分发类型是 `internaltesting`。
- 已加入该 Profile 的真实设备 UDID。
- 与 `.p12` 同源的 `manifest-sign-tool-1.0.0.jar` 或华为当前提供的兼容版本。

配置 HAP 构建时，`signingConfigs` 必须使用同一组 `.p12`、证书和 Profile。调试证书、普通发布 Profile 或本地测试证书都不能用于正式指定设备发布。

### 7.2 构建最终签名包

发布者必须：

1. 清理旧产物并构建目标 HAP/HSP。
2. 确认产物文件名以 `signed.hap` 或 `.hsp` 表示最终签名结果。
3. 使用官方 `hap-sign-tool.jar verify-app` 验证每个 HAP。
4. 确认所有 HAP/HSP 的包名、版本、API、Profile 和签名证书一致。
5. 对最终文件计算 SHA-256。签名、重签或任何字节变化后都必须重新计算。

示例验签命令：

```powershell
java -jar hap-sign-tool.jar verify-app `
  -inFile .\entry-signed.hap `
  -outCertChain .\verify\cert-chain.cer `
  -outProfile .\verify\profile.p7b
```

验签工具会验证签名和代码签名。不能仅通过搜索“签名块”或观察文件扩展名判断包已签名。

### 7.3 生成 manifest

manifest 正文必须根据同一批最终签名包生成：

- 从 `module.json` 读取 `bundleName`、`bundleType`、`versionCode`、`versionName`、模块信息、`deviceTypes` 和 API 版本。
- 每一项 `packageHash` 必须等于该 HAP/HSP 最终文件字节的 SHA-256。
- 每一项 `packageUrl` 必须是第 6.2 节规定的永久 HTTPS 地址。
- `icons` 和 manifest 自身 URL 必须与 `packageUrl` 使用同一个域名。
- manifest 正文先以标准 JSON 保存为临时文件，再交给官方工具签名生成 `sign`。

API 版本必须转换成系统要求的字符串。例如：

- `module.json` 中的 `260000026` 对应 `"26.0.0"`。
- `module.json` 中的 `50000012` 对应 `"5.0.0(12)"`。

不能直接使用整数除法转换。实现必须以当前 SDK/AGC 版本映射为准，并为映射编写测试。

### 7.4 Manifest 签名

manifest 必须使用与 HAP 相同的私钥签名。官方流程示例：

```powershell
java -jar manifest-sign-tool-1.0.0.jar `
  -operation sign `
  -mode localjks `
  -inputFile .\manifest.unsigned.json5 `
  -outputFile .\manifest.json5 `
  -keystore .\release.p12 `
  -keystorepasswd '<keystore password>' `
  -keyaliaspasswd '<key password>' `
  -privatekey '<key alias>'
```

上面的密码参数只用于说明参数含义。自动化流程应该优先使用工具支持的交互输入或其他不暴露密码的方式，避免密码出现在进程命令行和 shell 历史中。

签名后必须运行官方 `-operation verify`。发布流程必须保证：

- 临时 manifest、密码和私钥不进入版本库。
- 命令行日志、构建日志和错误信息不输出密码。
- 未通过官方验签的 manifest 不得发布。
- 使用与 HAP 不同的私钥、别名或证书会导致系统报 `10019`。

### 7.5 设备变更

指定设备发布 Profile 绑定设备。增加、删除或替换设备时，发布者必须：

1. 更新 AGC 设备列表并申请新的 Profile。
2. 下载新 Profile。
3. 使用新 Profile 重新签名全部 HAP/HSP。
4. 重新计算包哈希。
5. 重新生成并签名 manifest。
6. 使用新的 `release_id` 发布。

manifest 的 `deviceTypes` 仅表示设备类别，不代表具体设备授权。设备授权属于 Profile。

删除新 Profile 中的设备，不能假定已经下载的旧 HAP 会立即失效。需要撤回旧发布、删除旧下载文件，并结合 Profile 到期或吊销处理残留副本。

## 8. Manifest 规范

manifest 文件名可以不同，但公共 URL 必须以 `.json5` 结尾，内容必须是标准 JSON，不使用 JSON5 注释、尾逗号或非标准字面量。

完整示例：

```json
{
  "app": {
    "bundleName": "com.example.demo",
    "bundleType": "app",
    "versionCode": 1000000,
    "versionName": "1.0.0",
    "label": "Demo",
    "deployDomain": "harmony.example.com",
    "icons": {
      "normal": "https://harmony.example.com/r/4H8y5bGzQmP2kA9x/icons/normal.png",
      "large": "https://harmony.example.com/r/4H8y5bGzQmP2kA9x/icons/large.png"
    },
    "minAPIVersion": "26.0.0",
    "targetAPIVersion": "26.0.0",
    "modules": [
      {
        "name": "entry",
        "type": "entry",
        "deviceTypes": ["phone", "tablet", "2in1"],
        "packageUrl": "https://harmony.example.com/r/4H8y5bGzQmP2kA9x/packages/entry.hap",
        "packageHash": "<64 hexadecimal SHA-256 characters>"
      }
    ]
  },
  "sign": "<generated by manifest-sign-tool>"
}
```

必须满足：

| 字段或规则 | 要求 |
| --- | --- |
| 文件大小 | 不超过 1 MB |
| 空值 | 所有必选字段不能为空 |
| `bundleName` | 与 HAP 内 `module.json` 一致 |
| `bundleType` | 固定为 `app` |
| `versionCode` | 与安装包一致，数值类型 |
| `versionName` | 与安装包一致，字符串类型 |
| `deployDomain` | 只有域名，不含协议、端口和路径；与 manifest 自身、图标和全部包 URL 的域名一致 |
| `icons` | 同时提供 `normal` 和 `large`；HTTPS；无查询参数；以图片后缀结尾 |
| `minAPIVersion` | 字符串，语义上与包内最小 API 版本一致 |
| `targetAPIVersion` | 字符串，语义上与包内目标 API 版本一致 |
| `modules[].name` | 整个 manifest 内唯一 |
| `modules[].type` | `entry`、`feature`、`shared` 之一 |
| `modules[].deviceTypes` | 只使用 `phone`、`tablet`、`2in1` |
| `packageUrl` | HTTPS，无查询参数，域名等于 `deployDomain`，后缀为 `.hap` 或 `.hsp` |
| `packageHash` | 最终下载文件字节的 SHA-256 |
| 模块完整性 | 至少有一个 entry；按设备类型过滤后至少有一个可安装 HAP |
| 单个包大小 | 不超过系统限制，当前为 4 GB |
| `sign` | 由官方工具生成，签名私钥与 HAP 相同 |

多个 HAP 的 app 配置和签名配置必须一致。feature HAP 和应用内 HSP 的全部依赖都必须出现在 `modules` 中。

## 9. HTTP 行为

### 9.1 通用要求

公共文件路由必须：

- 使用配置的 `PUBLIC_BASE_URL` 生成链接。
- 不依赖 cookie、Authorization、Referer 或查询参数。
- 不把 HTML 登录页、错误页或重定向内容冒充 manifest、图标或安装包。
- 不将 `.hap`、`.hsp` 或 manifest 再压缩或转码。
- 不记录可能包含私钥、密码或上传凭据的请求体。
- 对不存在的发布返回 `404`；对已经明确撤销的发布应该返回 `410`。
- 启用 HTTPS，证书必须能被目标 HarmonyOS 设备信任。

### 9.2 安装页

`GET /r/<release_id>/` 返回安装页。安装页必须：

- 显示应用名、版本、包大小和必要的浏览器提示。
- 在明确的用户点击事件中打开：

  ```text
  store://enterprise/manifest?url=<encodeURIComponent(manifest absolute URL)>
  ```

- 不得自动跳转、在加载时调用、通过 meta refresh 或地址栏直接触发 DeepLink。
- 提示用户使用华为浏览器。
- 设置 `Cache-Control: no-store`、`Referrer-Policy: no-referrer` 和 `X-Content-Type-Options: nosniff`。
- 不向 manifest URL 附加平台 cookie 或不必要的查询参数。

### 9.3 Manifest

`GET` 和 `HEAD /r/<release_id>/manifest.json5` 必须返回发布时签名后的原始字节：

- 成功状态为 `200`。
- `Content-Type` 为 `application/json; charset=utf-8`。
- `Content-Length` 等于实际字节数。
- `Cache-Control` 使用 `no-cache` 或 `no-store`。
- 不得重新序列化 JSON，不得改变字段顺序、空白或 `sign`。

### 9.4 安装包和图标

HAP、HSP 和图标路由必须正确实现 `GET` 与 `HEAD`：

- `HEAD` 返回与 `GET` 相同的 `Content-Length` 和类型，不发送正文。
- HAP/HSP 使用 `application/octet-stream`，图标的类型必须准确。
- 返回 `Accept-Ranges: bytes`。
- 支持标准单段字节范围；有效范围返回 `206`、`Content-Range` 和正确的 `Content-Length`。
- 无效范围返回 `416` 和 `Content-Range: bytes */<size>`。
- 对 `If-Range`、下载断点和完整下载保持标准 HTTP 语义。
- 版本化文件可以使用长期缓存；包内容发布后不得改变。
- 不得进行内容压缩，也不得在返回前重新计算、重写或修改文件。

## 10. 静态发布实现要求

静态实现必须至少提供：

- 配置项 `PUBLIC_BASE_URL`，修改后禁止继续复用旧 manifest。
- 临时上传前缀或临时目录，完整上传后再原子移动到公共路径。
- 关闭目录列表。
- 正确的 MIME、`HEAD` 和 Range 支持。
- 禁止对 manifest、HAP 和 HSP 自动压缩或格式转换。
- 每个发布目录对应的 manifest URL、包 URL 与哈希校验。
- 保留或删除旧版本的人工/自动化策略。

CI 在发布前必须完成：

1. `hap-sign-tool verify-app`。
2. 包元数据一致性校验。
3. 最终包 SHA-256 校验。
4. manifest 结构和同域校验。
5. `manifest-sign-tool -operation verify`。

静态模式不需要数据库、登录系统或管理后台。

## 11. 可选管理服务实现要求

管理服务必须使用自己的数据库、存储和鉴权，不能复用 APDS 数据。最低数据模型必须包含：

- 发布：`release_id`、状态、创建时间、发布时间、撤销时间、公开域名。
- 制品：模块名、类型、设备类型、文件名、存储 key、大小、SHA-256。
- manifest：原始已签名字节的存储 key、哈希和验签结果。
- 图标：大小类型、存储 key、哈希。
- 审计记录：创建者、发布、撤销和删除操作。

发布状态至少包括：

```text
draft -> ready -> published -> revoked
```

规则：

- `draft` 和 `ready` 不对公众可见。
- `published` 必须原子地同时公开安装页、manifest、图标和包。
- 上传必须流式写入临时存储，并限制大小、路径和并发。
- 服务必须对收到的文件重新计算 SHA-256，与 manifest 中的值比较。
- 服务必须确认 manifest 的 URL、文件名、模块名、版本和包内元数据一致。
- 服务可以调用官方验签工具验证 HAP 和 manifest；若提供“已验签”状态，必须保存工具版本和结果。
- 重新上传同名文件不能修改已发布发布；必须创建新草稿。
- 管理员鉴权由管理服务自己实现，不能依赖 APDS 的 cookie 或 session。
- 删除草稿可以物理删除；撤销发布应该保留不可变审计记录。

## 12. 安全与限制

- 服务端必须禁止上传、读取和保存发布私钥及 CLI 密码。
- 上传请求和 JSON 请求必须有独立的大小上限；安装包下载不得受短请求超时影响。
- 所有文件 key 必须由服务端生成或严格校验，不能直接拼接到磁盘路径。
- 发布标识和路径 token 必须不可预测并支持撤销。
- 随机 URL 只能降低枚举风险，不能替代设备级访问控制。
- 指定设备 Profile 是主要设备限制来源，但链接仍可能被日志、代理和聊天工具记录。
- 不得通过浏览器密码页保护安装器资源，因为系统安装器不会复用该登录状态。
- 如果业务要求比 Profile 更强的限制，应在网络、VPN、零信任代理或对象存储签名能力层完成，同时验证该层能与系统安装器兼容。
- 日志不得输出 keystore 密码、key 密码、私钥内容、上传管理员凭据或完整 Authorization。
- 备份必须覆盖数据库和文件的一致性快照；不能只复制处于 WAL 模式的活动 SQLite 文件。
- 公共站点应该设置合理 CSP、HSTS、`X-Content-Type-Options` 和默认拒绝的框架策略。

## 13. 备份、撤销和生命周期

静态实现的每个发布目录都是独立交付物，可以通过对象存储版本控制、只读备份或文件系统快照保存。

管理服务必须定义并测试：

- 数据库与制品文件的备份恢复顺序。
- 恢复后 manifest、包哈希和下载行为保持一致。
- 删除草稿不会影响已经发布的内容。
- 撤销发布后，公共路由不再返回包和 manifest。
- 已经下载到设备的旧安装包无法由服务端远程删除；旧 Profile 和已安装应用的信任状态需要单独处理。
- Profile 到期、证书变化、设备列表变化或 manifest 工具升级时，必须创建新发布并执行真机回归。

## 14. 验收测试

实现至少必须覆盖以下测试：

### 14.1 构建和签名

- 每个 HAP/HSP 通过官方 `verify-app`。
- manifest 通过官方 `-operation verify`。
- manifest 与全部 HAP/HSP 使用同一签名证书。
- manifest 的版本、包名和 API 版本与 `module.json` 一致。
- `packageHash` 与最终签名文件字节一致。
- 发布后重新序列化 JSON、重写 zip 或重新签名会被测试识别为非法。

### 14.2 HTTP

- manifest 的 GET 和 HEAD 返回相同字节数和原始内容。
- 安装包的 HEAD 返回准确大小。
- `Range: bytes=0-1023` 返回 1024 字节和正确的 `Content-Range`。
- 中间范围和尾部范围返回正确内容。
- 无效范围返回 `416`。
- 响应不包含内容压缩，也不把错误页当安装包返回。
- 不携带 cookie 的情况下可以完成 manifest、图标和包的下载。
- 错误或已撤销的 `release_id` 返回 `404` 或 `410`。

### 14.3 真机

必须准备真实 HarmonyOS 设备、AGC 发布证书、有效的指定设备发布 Profile、华为浏览器和公网 HTTPS 环境，验证：

- 用户点击安装页按钮可以拉起系统安装器。
- Profile 内的设备可以完成安装。
- 不在 Profile 内的设备安装失败并返回预期错误。
- 篡改 manifest 被拒绝，对应 `10019`。
- 篡改安装包被拒绝，对应 `10020`。
- 错误证书、Profile 或设备被拒绝，对应 `10021`。
- manifest 与包信息不一致被拒绝，对应 `10024`。
- 如果实现声明支持多个 HAP/HSP，它们的依赖和配置必须一致。
- 更新、撤销、Profile 更新和包重签后的流程符合预期。

不能只依赖模拟器验收。模拟器可能接受未签名 HAP 或使用不同的信任策略，不代表指定设备发布可以接受。

## 15. 本机验证记录

2026-12-22 在 HarmonyOS 26 环境验证了独立实现需要依赖的基础行为：

| 组件 | 验证版本 |
| --- | --- |
| DevEco Studio | 26.0.1.450，build `261.23567.138.36.2601450` |
| HarmonyOS SDK | HarmonyOS 26.0.1，API 26，SDK `26.0.1.130` |
| Hvigor | `6.26.22` |
| Ohpm | `26.0.1.220` |
| HDC | `3.2.0f` |
| 模拟器 | API 26，`OpenHarmony-7.0.0.130`，x86_64 |

观察到：

- Hvigor 命令行构建要求 `DEVECO_SDK_HOME` 指向 DevEco Studio 的 `sdk` 根目录，否则报 `00303217`。
- 未配置 `signingConfigs` 时，Hvigor 会跳过签名并生成 unsigned HAP。
- Stage HAP 是 ZIP，包含 `module.json`、`pack.info`、资源和 `ets/modules.abc`。
- API 26 包的 `module.json` 使用整数 `260000026` 表示 API 26.0.0，manifest 需要字符串 `"26.0.0"`。
- 使用 SDK 公共测试材料签出的 HAP 增加签名数据和 `.pages.info`；`module.json` 未变，但整包大小和 SHA-256 变化。
- `hap-sign-tool verify-app` 能验证 HAP Signing Block 版本 3、代码签名和权限签名，并提取证书链与 Profile。
- API 26 模拟器可以安装未签名 HAP；这只说明模拟器宽松，不能用于正式指定设备发布验收。
- 当前 DevEco Studio SDK 不包含 `manifest-sign-tool-1.0.0.jar`，独立实现需要从华为指定渠道取得并固定版本。
- 本次没有 AGC 发布证书、指定设备 Profile、真机华为浏览器和公网 HTTPS 环境，因此未完成 manifest 验签、DeepLink 和安装器端到端验证。

## 16. 推荐的最小落地路线

如果确实需要实现，建议按以下顺序：

1. 先完成一个只读 CI 发布器：输入已签名的 HAP/HSP、图标和发布配置，输出第 6 节目录及签名 manifest。
2. 使用 Nginx、对象存储或 CDN 静态托管，完成真实设备安装和更新。
3. 只有静态文件管理影响到使用时，再实现独立管理服务。
4. 管理服务继续使用自己的数据库、存储和管理员账号，不接入 APDS。
5. 需要统一入口时，在文档、部署门户或反向代理中增加外部链接，不改 APDS 代码。

不建议为鸿蒙引入 APDS 插件接口、通用组件框架或 Go `.so` 加载器。当前只有一个鸿蒙实现，提前设计通用协议只会增加维护成本。

## 17. 参考链接

- [华为：构建 DeepLink 实现下载应用（指定设备发布）](https://developer.huawei.com/consumer/cn/doc/App/agc-help-internal-test-release-app-0000002260691994)
- [华为：指定设备发布错误码](https://developer.huawei.com/consumer/cn/doc/doccenter-submission/agc-help-internal-test-errorcode-0000002295325157)
- [华为 FAQ：描述文件 sign 字段如何生成](https://developer.huawei.com/consumer/cn/doc/doccenter-dev-faq/faqs-appgallery-9)
- [华为：申请指定设备发布 Profile](https://developer.huawei.com/consumer/cn/doc/App/agc-help-internaltest-profile-0000002283260129)
- [华为：准备打包所需配置文件](https://developer.huawei.com/consumer/cn/doc/App/agc-help-internal-test-prepare-0000002262046566)
- [华为：编译打包应用](https://developer.huawei.com/consumer/cn/doc/App/agc-help-internal-test-build-app-0000002295372093)
- [华为：发布 In-house 应用](https://developer.huawei.com/consumer/cn/doc/doccenter-submission/agc-help-inhouse-0000002281532696)
- [华为：Stage 模型应用程序包结构](https://developer.huawei.com/consumer/cn/doc/HarmonyOS-Guides/application-package-structure-stage)
- [hpack：鸿蒙内测分发工具](https://github.com/iHongRen/hpack)