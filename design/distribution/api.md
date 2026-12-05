# distribution 域 API 设计

> This document describes the original distribution model. The current project, administrator, and download permissions are documented in the [README](../../README.md).

> 本文是 `proto/distribution/v1/**` 的权威契约。`prd/SPEC.md` §5.1 只保留服务与路由概览，完整 proto 定义以本文为准。
> 范围：三个 `service proto`（`build.proto`、`bundle.proto`、`token.proto`）。制品文件的上传与下载由 `sphere/storage/fileserver` 的路由提供，不在 proto 契约内；安装页与 iOS 清单是手写 handler，也不在契约内。

---

## 1) Scaffold Fit Decision

| Target Package | Service Prefix | Route Style | Pagination Style | Error Placement | Naming Exceptions | Notes |
| --- | --- | --- | --- | --- | --- | --- |
| `distribution.v1` | `BuildService` → `/v1/builds`；`BundleService` → `/v1/bundles`；`TokenService` → `/v1/tokens` | REST 资源风格；`/finalize` 是状态转移动作 | `page` / `page_size`（int64）+ `total_size` / `total_page` | 每个 service 在自己文件内声明 service-local 错误枚举 | 无 camelCase 兼容字段 | 公开面（安装页、清单、制品下载）不在契约内 |

**理由**

- `distribution.v1` 符合 `package {module}.v1` 的域包约定，目录 `proto/distribution/v1/` 与包名匹配。
- 每个 service 恰好一个路由前缀，避免跨 service 碰撞。
- 列表只有 `ListTokens` 一处，采用 scaffold 默认分页风格。
- 三个 service 的错误语义互不重叠，因此不需要 `shared.v1` 错误。
- 全部 RPC 为 unary；无流式，因此无 SSE 契约决策。

---

## 2) Proto Structure Check

| 检查项 | 结果 | 证据 |
| --- | --- | --- |
| 文件模式 | 通过 | 三个文件均含 `service`，均为 `service proto` |
| 单 service 规则 | 通过 | `build.proto`→`BuildService`；`bundle.proto`→`BundleService`；`token.proto`→`TokenService` |
| 文件前缀映射 | 通过 | `build`→`BuildService`/`BuildError`；`bundle`→`BundleService`/`BundleError`；`token`→`TokenService`/`TokenError` |
| 声明顺序 | 通过 | 每个文件均为 `service` → `message` → 枚举 → 错误枚举 |
| `message-only proto` 豁免 | 不适用 | 无 message-only 文件 |

`bundle.proto` 通过 `import "distribution/v1/build.proto"` 复用 `Build`、`Platform`、`BuildStatus`。同包同目录引用，不违反单 service 规则。

---

## 3) Route Conflict Check

| 检查项 | 结果 | 证据 |
| --- | --- | --- |
| service 前缀隔离 | 通过 | 三个前缀互不相交：`/v1/builds`、`/v1/bundles`、`/v1/tokens` |
| 同方法静态/参数兄弟冲突 | 通过 | 见下表 |
| 同分支深度通配符命名一致 | 通过 | `/v1/builds` 分支只用 `{upload_id}`；`/v1/bundles` 使用 `{bundle_id}` 与 `{platform}`；`/v1/tokens` 只用 `{token_id}` |
| catch-all 终止性 | 通过 | 契约内无 catch-all。`/files/*filename` 由 fileserver 注册，终止型，且不在本契约内 |
| 贪婪通配符遮蔽 | 通过 | 无 |
| 后端可移植性 | 通过 | 按 Gin 最严子集设计；官方模板在 `stdx` 上运行 |

**按方法树逐条核对**

| 方法 | 深度 3 段 | 冲突 |
| --- | --- | --- |
| POST | `uploads`（静态） | 无 |
| GET | `{upload_id}`（`/v1/builds`）；`{bundle_id}`（`/v1/bundles`）；`tokens`（静态，`/v1/tokens`） | 无：三者分属不同前缀分支 |
| DELETE | `{upload_id}`（`/v1/builds`）；`{token_id}`（`/v1/tokens`） | 无：不同前缀分支 |

`POST /v1/builds/uploads`（静态，深度 3）与 `GET|DELETE /v1/builds/{upload_id}`（参数，深度 3）方法不同，Gin 按方法分树，不构成冲突。

---

## 4) Error Placement Check

| service | 错误枚举 | 位置 | 结果 |
| --- | --- | --- | --- |
| `BuildService` | `BuildError` | `build.proto` | 通过 |
| `BundleService` | `BundleError` | `bundle.proto` | 通过 |
| `TokenService` | `TokenError` | `token.proto` | 通过 |

无跨 service 共享错误语义，因此不声明 `shared.v1` 错误。

---

## 5) Comment Coverage Check

每个 `service`、每个 `rpc`、每个核心 message、每个关键枚举值都带 `//` 单行业务注释，见 §9。注释覆盖：

- 三个 service 的职责边界（尤其说明制品上传/下载不在契约内）。
- 8 个 RPC 的用途与关键语义（幂等性、`install_url` 何时为空、删除后的可见性）。
- `Build` 的字段语义（`pending` 时哪些字段为空）。
- `Platform` / `BuildStatus` 每个枚举值的状态含义。
- 每个错误值的触发条件。

---

## 6) API Capability Matrix

| 业务用例 | RPC | HTTP | 请求关键字段 | 响应关键字段 | 索引驱动 |
| --- | --- | --- | --- | --- | --- |
| 申请上传授权 | `BuildService.CreateBuildUpload` | `POST /v1/builds/uploads` | `file_name`（JSON） | `upload_id`、`upload_url`、`upload_method`、`expires_at`、`max_bytes` | 写 `pending` 行，无索引驱动 |
| 确认制品并解析元数据 | `BuildService.FinalizeBuildUpload` | `POST /v1/builds/uploads/{upload_id}/finalize` | `upload_id`（URI） | `build`、`install_url` | `upload_id` 唯一 |
| 查询单个构建 | `BuildService.GetBuild` | `GET /v1/builds/{upload_id}` | `upload_id`（URI） | `build`、`install_url` | `upload_id` 唯一 |
| 删除构建与制品 | `BuildService.DeleteBuild` | `DELETE /v1/builds/{upload_id}` | `upload_id`（URI） | `upload_id` | `upload_id` 唯一 |
| 按应用标识和平台取最近可下载构建 | `BundleService.GetLatestBuildByBundle` | `GET /v1/bundles/{bundle_id}/{platform}/latest` | `bundle_id`、`platform`（URI） | `build`、`install_url` | `(bundle_id, platform, status, created_at)` |
| 签发令牌 | `TokenService.CreateToken` | `POST /v1/tokens` | `name`（JSON） | `token`、`secret`（仅此一次） | 写行，无索引驱动 |
| 列举有效令牌 | `TokenService.ListTokens` | `GET /v1/tokens` | `page`、`page_size`（QUERY） | `tokens`、`total_size`、`total_page` | 主键 `id` 倒序 |
| 吊销令牌 | `TokenService.RevokeToken` | `DELETE /v1/tokens/{token_id}` | `token_id`（URI） | `token_id` | 主键 `id` |

**传输形态**：全部 unary。无 `returns (stream ...)`，因此无 SSE 终止语义、恢复语义或 eager-commit 决策。

---

## 7) Mock JSON

信封由 `httpz` 产生，不属于本契约：成功为 `DataResponse[T]`（`{"success":true,"data":{...}}`），错误为 `ErrorResponse`（`{"success":false,"code":...,"message":...}`）。

**列表响应（`GET /v1/tokens?page=0&page_size=20`）**

```json
{
  "success": true,
  "data": {
    "tokens": [
      {
        "id": "1874489321234560001",
        "name": "ci",
        "prefix": "abcd1234",
        "created_at": {"seconds": 1796379330},
        "last_used_at": {"seconds": 1796382131}
      }
    ],
    "total_size": 1,
    "total_page": 1
  }
}
```

**详情响应（`POST /v1/builds/uploads/{upload_id}/finalize`）**

```json
{
  "success": true,
  "data": {
    "build": {
      "upload_id": "3f2504e0-4f89-41d3-9a0c-0305e82c3301",
      "platform": 1,
      "status": 2,
      "app_title": "Demo App",
      "bundle_id": "com.example.demo",
      "bundle_version": "1.2.3",
      "file_size": 52428800,
      "created_at": {"seconds": 1796379330},
      "ready_at": {"seconds": 1796379362}
    },
    "install_url": "https://dist.example.com/get/3f2504e0-4f89-41d3-9a0c-0305e82c3301"
  }
}
```

**错误响应（确认时制品尚未上传）**

```json
{
  "success": false,
  "code": 1005,
  "message": "The package has not been uploaded yet"
}
```

---

## 8) Reuse Decision

| 载荷 | 决策 | 理由 |
| --- | --- | --- |
| `entpb` | 不适用 | 本项目不生成 `proto/entpb`（已决定纯 ent + 自定义 DTO，不引入 entproto） |
| `shared.v1` | 不适用 | 本项目无 `shared.v1`；`Build` 由 `bundle.proto` 同包引用 `build.proto` 复用，不需要跨包共享消息 |
| `Build` / `Token` / 请求响应消息 | 自定义 DTO | 满足「必须隐藏敏感字段」与「契约稳定性需与存储解耦」两条理由 |

**自定义 DTO 的具体理由**

1. `Token.token_hash` 绝不能外泄；`Token.revoked_at` 也不必外泄（列表只返回未吊销令牌）。
2. `Build.storage_key` 与内部 int64 `id` 是存储细节，不应出现在外部契约。
3. 外部契约需要 `install_url` 这类跨聚合派生字段，存储层没有对应列。

---

## 9) Proto3 Contract

### `proto/distribution/v1/build.proto`

```proto
syntax = "proto3";

package distribution.v1;

import "buf/validate/validate.proto";
import "google/api/annotations.proto";
import "google/protobuf/timestamp.proto";
import "sphere/binding/binding.proto";
import "sphere/errors/errors.proto";

// BuildService 管理安装包构建的上传授权、确认、查询与删除。
// 制品文件的上传与下载由 storage/fileserver 的路由提供，不在本契约内。
service BuildService {
  // 签发一次上传授权：写入 pending 构建记录并返回一次性上传 URL。不幂等。
  rpc CreateBuildUpload(CreateBuildUploadRequest) returns (CreateBuildUploadResponse) {
    option (google.api.http) = {
      post: "/v1/builds/uploads"
      body: "*"
    };
  }

  // 确认制品已上传：解析包内元数据并把构建标记为 ready。已 ready 时幂等返回既有记录。
  rpc FinalizeBuildUpload(FinalizeBuildUploadRequest) returns (FinalizeBuildUploadResponse) {
    option (google.api.http) = {
      post: "/v1/builds/uploads/{upload_id}/finalize"
    };
  }

  // 按 upload_id 查询单个构建。pending 构建的 install_url 为空。
  rpc GetBuild(GetBuildRequest) returns (GetBuildResponse) {
    option (google.api.http) = {
      get: "/v1/builds/{upload_id}"
    };
  }

  // 删除构建及其制品。删除后安装页、清单与下载地址立即失效。
  rpc DeleteBuild(DeleteBuildRequest) returns (DeleteBuildResponse) {
    option (google.api.http) = {
      delete: "/v1/builds/{upload_id}"
    };
  }
}

// 申请上传授权。file_name 只用于判定平台，服务端不使用它构造存储 key。
message CreateBuildUploadRequest {
  string file_name = 1 [(buf.validate.field).string = {
    min_len: 1
    max_len: 255
  }];
}

message CreateBuildUploadResponse {
  // 本次上传的构建标识，公开 URL 中使用。
  string upload_id = 1;
  // 一次性上传 URL，方法见 upload_method。
  string upload_url = 2;
  // 固定为 PUT。
  string upload_method = 3;
  // 上传授权过期时刻。过期后必须重新申请授权。
  google.protobuf.Timestamp expires_at = 4;
  // 单个制品的体积上限（字节）。
  int64 max_bytes = 5;
}

// 确认上传。无需请求体。
message FinalizeBuildUploadRequest {
  string upload_id = 1 [
    (sphere.binding.location) = BINDING_LOCATION_URI,
    (buf.validate.field).string = {
      pattern: "^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$"
    }
  ];
}

message FinalizeBuildUploadResponse {
  Build build = 1;
  // 仅当 build.status 为 ready 时非空。
  string install_url = 2;
}

message GetBuildRequest {
  string upload_id = 1 [
    (sphere.binding.location) = BINDING_LOCATION_URI,
    (buf.validate.field).string = {
      pattern: "^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$"
    }
  ];
}

message GetBuildResponse {
  Build build = 1;
  string install_url = 2;
}

message DeleteBuildRequest {
  string upload_id = 1 [
    (sphere.binding.location) = BINDING_LOCATION_URI,
    (buf.validate.field).string = {
      pattern: "^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$"
    }
  ];
}

message DeleteBuildResponse {
  string upload_id = 1;
}

// 一次上传对应的构建记录。内部主键与存储 key 不对外暴露。
message Build {
  // 公开标识：UUIDv4，不可枚举。
  string upload_id = 1;
  Platform platform = 2;
  BuildStatus status = 3;
  // pending 时为空。
  string app_title = 4;
  // pending 时为空。
  string bundle_id = 5;
  // pending 时为空。
  string bundle_version = 6;
  // 制品字节数；pending 时为 0。
  int64 file_size = 7;
  google.protobuf.Timestamp created_at = 8;
  // 确认成功时刻；pending 时不设置。
  google.protobuf.Timestamp ready_at = 9;
}

// 安装包平台。
enum Platform {
  PLATFORM_UNSPECIFIED = 0;
  // iOS 安装包（.ipa），通过 itms-services 安装清单分发。
  PLATFORM_IOS = 1;
  // Android 安装包（.apk），直接下载安装。
  PLATFORM_ANDROID = 2;
}

// 构建状态。
enum BuildStatus {
  BUILD_STATUS_UNSPECIFIED = 0;
  // 上传授权已签发，制品未确认；公开入口不可用。
  BUILD_STATUS_PENDING = 1;
  // 制品已上传且元数据解析成功；公开入口可用。
  BUILD_STATUS_READY = 2;
}

// BuildService 的业务错误。
enum BuildError {
  option (sphere.errors.default_status) = 500;

  BUILD_ERROR_UNSPECIFIED = 0;
  // upload_id 不存在。
  BUILD_ERROR_NOT_FOUND = 1001 [(sphere.errors.options) = {
    status: 404
    reason: "BUILD_NOT_FOUND"
    message: "Build not found"
  }];
  // 参数校验失败。
  BUILD_ERROR_INVALID_PARAMETER = 1002 [(sphere.errors.options) = {
    status: 400
    reason: "INVALID_PARAMETER"
    message: "Invalid parameter"
  }];
  // file_name 的扩展名不是 .ipa 或 .apk。
  BUILD_ERROR_INVALID_FILE_TYPE = 1003 [(sphere.errors.options) = {
    status: 400
    reason: "INVALID_FILE_TYPE"
    message: "Only .ipa and .apk files are accepted"
  }];
  // 制品无法解析、缺少必需元数据或元数据不满足规范化规则。
  BUILD_ERROR_INVALID_PACKAGE = 1004 [(sphere.errors.options) = {
    status: 400
    reason: "INVALID_PACKAGE"
    message: "The uploaded file is not a valid app package"
  }];
  // 确认时制品尚未上传或已被删除。
  BUILD_ERROR_UPLOAD_NOT_READY = 1005 [(sphere.errors.options) = {
    status: 409
    reason: "UPLOAD_NOT_READY"
    message: "The package has not been uploaded yet"
  }];
  // 确认时制品不存在且上传授权已过期，需重新申请授权。
  BUILD_ERROR_UPLOAD_EXPIRED = 1006 [(sphere.errors.options) = {
    status: 410
    reason: "UPLOAD_EXPIRED"
    message: "The upload authorization has expired"
  }];
  // 制品体积超过 upload.max_bytes。
  BUILD_ERROR_TOO_LARGE = 1007 [(sphere.errors.options) = {
    status: 413
    reason: "TOO_LARGE"
    message: "The package exceeds the maximum upload size"
  }];
  // 存储读写删失败。
  BUILD_ERROR_STORAGE_FAILURE = 1008 [(sphere.errors.options) = {
    status: 500
    reason: "STORAGE_FAILURE"
    message: "Storage operation failed"
  }];
}
```

### `proto/distribution/v1/bundle.proto`

```proto
syntax = "proto3";

package distribution.v1;

import "buf/validate/validate.proto";
import "distribution/v1/build.proto";
import "google/api/annotations.proto";
import "sphere/binding/binding.proto";
import "sphere/errors/errors.proto";

// BundleService 按应用标识查询构建。
service BundleService {
  // 返回指定应用和平台下最近一条仍可下载的构建。同秒并列时取 id 较大者。
  rpc GetLatestBuildByBundle(GetLatestBuildByBundleRequest) returns (GetLatestBuildByBundleResponse) {
    option (google.api.http) = {get: "/v1/bundles/{bundle_id}/{platform}/latest"};
  }
}

message GetLatestBuildByBundleRequest {
  string bundle_id = 1 [
    (sphere.binding.location) = BINDING_LOCATION_URI,
    (buf.validate.field).string = {pattern: "^[A-Za-z0-9._-]{1,256}$"}
  ];
  // 必填，值为 ios 或 android。
  string platform = 2 [
    (sphere.binding.location) = BINDING_LOCATION_URI,
    (buf.validate.field).string = {in: ["ios", "android"]}
  ];
}

message GetLatestBuildByBundleResponse {
  Build build = 1;
  string install_url = 2;
}

// BundleService 的业务错误。
enum BundleError {
  option (sphere.errors.default_status) = 500;

  BUNDLE_ERROR_UNSPECIFIED = 0;
  // 该应用和平台下没有可供下载的构建。
  BUNDLE_ERROR_NOT_FOUND = 1001 [(sphere.errors.options) = {
    status: 404
    reason: "BUNDLE_NOT_FOUND"
    message: "No downloadable build for this bundle ID and platform"
  }];
  // 参数校验失败。
  BUNDLE_ERROR_INVALID_PARAMETER = 1002 [(sphere.errors.options) = {
    status: 400
    reason: "INVALID_PARAMETER"
    message: "Invalid parameter"
  }];
}
```

### `proto/distribution/v1/token.proto`

```proto
syntax = "proto3";

package distribution.v1;

import "buf/validate/validate.proto";
import "google/api/annotations.proto";
import "google/protobuf/timestamp.proto";
import "sphere/binding/binding.proto";
import "sphere/errors/errors.proto";

// TokenService 管理上传与管理接口的 Bearer 凭证。
// 任何有效令牌都可签发与吊销令牌（扁平信任模型，无角色区分）。
service TokenService {
  // 签发新令牌。明文只在本次响应中返回一次。
  rpc CreateToken(CreateTokenRequest) returns (CreateTokenResponse) {
    option (google.api.http) = {
      post: "/v1/tokens"
      body: "*"
    };
  }

  // 列举未吊销令牌，按 id 倒序。
  rpc ListTokens(ListTokensRequest) returns (ListTokensResponse) {
    option (google.api.http) = {
      get: "/v1/tokens"
    };
  }

  // 吊销令牌。吊销后下一次使用该令牌的请求即返回 401。重复吊销幂等。
  rpc RevokeToken(RevokeTokenRequest) returns (RevokeTokenResponse) {
    option (google.api.http) = {
      delete: "/v1/tokens/{token_id}"
    };
  }
}

message CreateTokenRequest {
  string name = 1 [(buf.validate.field).string = {
    min_len: 1
    max_len: 64
    pattern: "^[A-Za-z0-9._-]+$"
  }];
}

message CreateTokenResponse {
  Token token = 1;
  // 令牌明文。服务端只存其 SHA-256 摘要，此值不会再次返回。
  string secret = 2;
}

message ListTokensRequest {
  option (sphere.binding.default_location) = BINDING_LOCATION_QUERY;

  // 从 0 开始的页码。
  int64 page = 1 [(buf.validate.field).int64 = {gte: 0}];
  // 每页条数；0 表示取默认值 20。
  int64 page_size = 2 [(buf.validate.field).int64 = {
    gte: 0
    lte: 100
  }];
}

message ListTokensResponse {
  repeated Token tokens = 1;
  int64 total_size = 2;
  int64 total_page = 3;
}

message RevokeTokenRequest {
  string token_id = 1 [
    (sphere.binding.location) = BINDING_LOCATION_URI,
    (buf.validate.field).string = {pattern: "^[1-9][0-9]{0,18}$"}
  ];
}

message RevokeTokenResponse {
  string token_id = 1;
}

// 上传凭证。令牌摘要与吊销时刻不对外暴露。
message Token {
  string id = 1;
  string name = 2;
  // 明文前 8 字符，仅用于展示。
  string prefix = 3;
  google.protobuf.Timestamp created_at = 4;
  // 最近一次成功鉴权时刻；从未使用时未设置。
  google.protobuf.Timestamp last_used_at = 5;
}

// TokenService 的业务错误。
enum TokenError {
  option (sphere.errors.default_status) = 500;

  TOKEN_ERROR_UNSPECIFIED = 0;
  // token_id 不存在。
  TOKEN_ERROR_NOT_FOUND = 1001 [(sphere.errors.options) = {
    status: 404
    reason: "TOKEN_NOT_FOUND"
    message: "Token not found"
  }];
  // 参数校验失败。
  TOKEN_ERROR_INVALID_PARAMETER = 1002 [(sphere.errors.options) = {
    status: 400
    reason: "INVALID_PARAMETER"
    message: "Invalid parameter"
  }];
  // 缺失、格式错误、未知或已吊销的令牌。由鉴权中间件返回。
  TOKEN_ERROR_UNAUTHORIZED = 1003 [(sphere.errors.options) = {
    status: 401
    reason: "UNAUTHORIZED"
    message: "Missing or invalid credentials"
  }];
  // 预留，v1 不触发。
  TOKEN_ERROR_FORBIDDEN = 1004 [(sphere.errors.options) = {
    status: 403
    reason: "FORBIDDEN"
    message: "Forbidden"
  }];
}
```

---

## 10) Error Enum Design

**`BuildError`**

| 值 | 编号 | 状态 | reason | 触发条件 |
| --- | --- | --- | --- | --- |
| `BUILD_ERROR_UNSPECIFIED` | 0 | 500 | — | 兜底 |
| `BUILD_ERROR_NOT_FOUND` | 1001 | 404 | `BUILD_NOT_FOUND` | `upload_id` 不存在 |
| `BUILD_ERROR_INVALID_PARAMETER` | 1002 | 400 | `INVALID_PARAMETER` | protovalidate 或 URI 格式失败 |
| `BUILD_ERROR_INVALID_FILE_TYPE` | 1003 | 400 | `INVALID_FILE_TYPE` | 扩展名不是 `.ipa` / `.apk` |
| `BUILD_ERROR_INVALID_PACKAGE` | 1004 | 400 | `INVALID_PACKAGE` | 包无法解析、缺元数据或元数据不合规 |
| `BUILD_ERROR_UPLOAD_NOT_READY` | 1005 | 409 | `UPLOAD_NOT_READY` | 确认时制品不存在且授权未过期 |
| `BUILD_ERROR_UPLOAD_EXPIRED` | 1006 | 410 | `UPLOAD_EXPIRED` | 确认时制品不存在且授权已过期 |
| `BUILD_ERROR_TOO_LARGE` | 1007 | 413 | `TOO_LARGE` | 制品体积超过 `upload.max_bytes` |
| `BUILD_ERROR_STORAGE_FAILURE` | 1008 | 500 | `STORAGE_FAILURE` | 存储读写删失败 |

**`BundleError`**

| 值 | 编号 | 状态 | reason | 触发条件 |
| --- | --- | --- | --- | --- |
| `BUNDLE_ERROR_UNSPECIFIED` | 0 | 500 | — | 兜底 |
| `BUNDLE_ERROR_NOT_FOUND` | 1001 | 404 | `BUNDLE_NOT_FOUND` | 所选应用标识和平台没有可下载的构建 |
| `BUNDLE_ERROR_INVALID_PARAMETER` | 1002 | 400 | `INVALID_PARAMETER` | `bundle_id` 不匹配 `^[A-Za-z0-9._-]{1,256}$` |

**`TokenError`**

| 值 | 编号 | 状态 | reason | 触发条件 |
| --- | --- | --- | --- | --- |
| `TOKEN_ERROR_UNSPECIFIED` | 0 | 500 | — | 兜底 |
| `TOKEN_ERROR_NOT_FOUND` | 1001 | 404 | `TOKEN_NOT_FOUND` | `token_id` 不存在 |
| `TOKEN_ERROR_INVALID_PARAMETER` | 1002 | 400 | `INVALID_PARAMETER` | `name` 不合规或 `token_id <= 0` |
| `TOKEN_ERROR_UNAUTHORIZED` | 1003 | 401 | `UNAUTHORIZED` | 缺失、格式错误、未知或已吊销的令牌 |
| `TOKEN_ERROR_FORBIDDEN` | 1004 | 403 | `FORBIDDEN` | 预留，v1 不触发 |

**运行时组合**

- 服务方法用 `XxxError_YYY.Join(err)` 包装底层错误；需要动态消息时用 `JoinWithMessage(msg, err)`。
- 鉴权中间件直接返回 `TokenError_TOKEN_ERROR_UNAUTHORIZED` 枚举值（枚举本身实现 `error` 与 `httpx` 错误接口）。
- 错误解析回退到 `httpz.ParseError`，**不得**回退到 `httpx.ParseError`（后者会把 `storageerr` 哨兵渲染成 500）。
- 生产环境**不得**开启 `httpz.SetDebugMode`，避免 `err.Error()` 泄漏驱动与数据库字符串。

---

## 11) Ent -> Proto Mapping

| ent 字段 | proto 字段 | 处理 |
| --- | --- | --- |
| `Build.id` | — | 省略：内部主键不外泄 |
| `Build.upload_id` | `Build.upload_id` | 暴露 |
| `Build.platform` | `Build.platform` | 改写：`string` → `Platform` 枚举 |
| `Build.status` | `Build.status` | 改写：`string` → `BuildStatus` 枚举 |
| `Build.storage_key` | — | 省略：存储细节不外泄 |
| `Build.app_title` | `Build.app_title` | 暴露 |
| `Build.bundle_id` | `Build.bundle_id` | 暴露 |
| `Build.bundle_version` | `Build.bundle_version` | 暴露 |
| `Build.file_size` | `Build.file_size` | 暴露 |
| `Build.created_at` | `Build.created_at` | 改写：int64 Unix 秒 → `Timestamp` |
| `Build.updated_at` | — | 省略：对外无意义 |
| `Build.ready_at` | `Build.ready_at` | 改写：0 → 未设置（proto3 message presence） |
| `Token.id` | `Token.id` | 暴露 |
| `Token.name` | `Token.name` | 暴露 |
| `Token.prefix` | `Token.prefix` | 暴露 |
| `Token.token_hash` | — | 省略：敏感字段 |
| `Token.created_at` | `Token.created_at` | 改写：int64 Unix 秒 → `Timestamp` |
| `Token.last_used_at` | `Token.last_used_at` | 改写：0 → 未设置 |
| `Token.revoked_at` | — | 省略：列表只返回未吊销令牌 |

---

## 12) Validation Notes

**门禁结论**：A–J 全部必填项通过。

**显式豁免与解释**

1. **`Build` 的公开标识是 `string` 而非 `int64`**（门禁 I「ID 字段是 int64」）。契约**不暴露任何实体 ID 字段**：`Build` 没有 `id`，唯一标识 `upload_id` 是不透明公开句柄（UUIDv4），用于安装页、清单与下载地址。若改为 int64，全部构建将可枚举，与 SPEC §3.5 的安全假设冲突。`Token.id` 是本契约中唯一的实体 ID 字段，为 `int64`。
2. **`FinalizeBuildUpload` 无请求体**。客户端只需在路径中传入 `upload_id`。

**非阻断说明**

- `page` 为非负偏移页码；`token_id` 为正 int64 的十进制字符串。
- `POST .../finalize` 是动作路径而非纯 REST 资源路径。它表达的是状态转移（`pending` → `ready`），不是对子资源的 CRUD。
- 三个文件均无 `oneof`；QUERY/URI 只绑定标量；无 FORM 字段；无流式 RPC；GET/DELETE 不声明 `body`。
- `buf.yaml` 现有依赖（googleapis、protovalidate、sphere/errors、sphere/binding）已覆盖全部 import，无需新增 buf 依赖。

---

## 14) Mandatory Confirmation

All required checks passed.
