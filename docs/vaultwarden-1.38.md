# Vaultwarden 1.38.0 变化与 vanguard 的影响

> 基线：CI 矩阵的最新服务端从 `vaultwarden/server:1.37.5` 升到 `vaultwarden/server:1.38.0`
> （旧端仍是 `1.30.5`）。本文记录 1.38.0 相对 1.37.5 的变化，哪些已经适配、哪些
> 需要留意、哪些与客户端无关。来源为 1.38.0 的 Release Notes 与源码
> （`src/api/core/sends.rs`、`src/api/core/accounts.rs`、`src/api/core/ciphers.rs`、
> `src/db/models/*`、`src/api/user_decryption.rs`）。

## 1. 必须处理：Send 写入现在要求 `authType`

1.38.0 的 `SendData`（`POST /api/sends`、`POST /api/sends/file/v2`、
`PUT /api/sends/{id}` 共用）新增了一个**必填**字段 `authType`，由
1.38.0 的「Add Sends email verification support」（PR #7363）引入，按上游
Bitwarden 服务端的同一套语义编号：

| 值 | 含义 | 请求体附带 |
| --- | --- | --- |
| `0` | 邮件验证码（`Emails` 名单） | `emails` 必有，否则服务端报错 |
| `1` | 密码保护 | `password` 可选（已有密码时可省略，保留原密码） |
| `2` | 无验证 | — |

不带 `authType` 时 Rocket 直接返回 **422**（`Unprocessable Entity`）。
1.37.5 及更早的 `SendData` 没有这个字段，但 serde 默认忽略未知字段，所以同一个
请求体对两个版本都有效。

另外两个会让数据"变沉默"的坑：

- 1.38.0 收到 `authType = 2` 会清掉已存的 `password_hash` 和 `emails`。所以改
  一个已有密码的 Send 时必须继续发 `authType = 1`，否则密码被删。
- 服务端拒绝一个 `authType = 0` 却没有任何地址的 Send，所以编辑一个邮件验证码
  Send 时必须把原 `emails` 一并带上。

### vanguard 的实现

`internal/bitwarden/sends.go` 的 `buildSendPayload` 每次都写 `authType`：

- `password != "" || send.HasPassword` → `1`（并在有新密码时带 `password` 哈希）
- 否则如果快照里该 Send 的 `authType` 是 `0` → `0`，并原样带回 `emails`
- 其余 → `2`

`WireSend` 增加了 `AuthType *int` 与 `Emails *string`。1.37.5 已发送 `authType`
（由密码有无推导），1.30.5 不发、快照里为 `nil`，退回 `HasPassword` 推导，行为不变。

单测：`internal/bitwarden/sends_authtype_test.go` 覆盖新建有/无密码、编辑保留密码、
编辑换新密码、编辑邮件验证码 Send 五种路径。e2e：`TestRemoteSends` 在
1.38.0 与 1.30.5 两个容器上跑完整 Send 生命周期。

## 2. 需要注意：V2 账户加密（目前不破坏，但别踩坑）

1.38.0 合入了 Bitwarden 的 V2 账户加密（`user_crypto_v2` 迁移、`accountKeys`
注册/登录字段、密钥轮换 `rotate-user-keys`、`key-rotation-data` 等）。当前默认
容器**不会**给新账号开 V2，但服务端开了
`EXPERIMENTAL_CLIENT_FEATURE_FLAGS=pm-27278-v2-password-registration` 之后
新注册账号就是 V2，而且**不可逆**。

V2 对客户端的影响：

- 登录/同步响应带 `AccountKeys`、`userKeyId`、`containedKeyId`、
  `v2UpgradeToken`。vanguard 的结构体会忽略这些字段，不报错。
- V2 账户的私钥用 EncString 类型 `7`（COSE Encrypt0）包装；vanguard
  `internal/crypto` 目前只认识 EncString 类型 `0` 和 `2`，遇到 `7` 会返回
  `unsupported encryption type`，表现为解锁/解密失败。
- V2 账户的 cipher 可以是整块 blob 存在 `data` 里（带 `format_version`），
  `name`/`login` 等结构化字段直接是 `null`。vanguard 现在只看结构化字段，
  碰到 blob 会解出空名字/空内容。
- V2 账户登录要求 `Bitwarden-Client-Version` 头存在且 ≥ `2026.10.1`
  （桌面端 ≥ `2026.10.2`）。vanguard 的 `clientVersion = "2026.12.0"`，符合。

### 需要记住的版本探测坑

1.38.0 的 `GET /api/config` 里 `version` 仍是 **`2026.6.0`**，与 1.37.5 完全
一样。所以不要靠 API 版本号判断 1.38 新特性；只能靠试错/回退、或读
`/api/config` 的 `featureStates`。

## 3. 可以忽略的变化

| 变化 | vanguard 影响 |
| --- | --- |
| `/sync` 新增 `policies`、`policiesNew`、`profile.organizationsNew` | 不读这些字段；旧的 `organizations` 还在 |
| 设备响应加 `lastActivityDate`、auth-request 加 `requestDeviceIdentifier` / `requestDeviceTypeValue` | 不读，无影响 |
| 自定义角色（`EXPERIMENTAL_CUSTOM_ROLES=true` 才会出现） | `vault.OrgRoleCustom = 4` 已有；只解析 5 个权限键，新键忽略；1.38 会把旧 Manager(3) 在 JSON 里改写成 4，界面仍显示"自定义" |
| 政策枚举扩展（`Send controls` 等） | 不读 policy |
| 登录/2FA/SSO 的安全修复（userinfo subject 校验、SSO 不可达不回 `invalid_grant`、PKCE 校验） | 客户端走浏览器 + PKCE，兼容 |
| `ENFORCE_SINGLE_ORG_WITH_RESET_PW_POLICY` 默认 `true` | 影响 account recovery，vanguard 不做 |
| 1.37.4 那批移除的旧端点（`POST /identity/accounts/register`、`/api/accounts/prelogin`） | 1.38.0 仍有 `/identity/accounts/prelogin`，我们的注册走两步端点，无影响 |
| 依赖升级（Rocket 0.5.2、rustls aws-lc-rs 等） | 服务端内部实现，无影响 |

## 4. 验证矩阵

CI 的 `integration` job 现在是 `1.38.0` + `1.30.5`。本地复现：

```sh
docker run -d --name vw1380 -p 18080:80 \
  -e I_REALLY_WANT_VOLATILE_STORAGE=true -e DOMAIN=http://localhost:18080 \
  -e SIGNUPS_ALLOWED=true -e SIGNUPS_VERIFY=false -e ENABLE_WEBSOCKET=true \
  -e ORG_GROUPS_ENABLED=true -e LOGIN_RATELIMIT_MAX_BURST=100 \
  vaultwarden/server:1.38.0

VANGUARD_E2E_SERVER=http://localhost:18080 go test ./internal/bitwarden/ -run 'TestRemote' -count=1
```

注意：默认 1.38.0 容器的登录限流是每 IP 10 次/分钟，跑全量 `TestRemote` 容易撞到
`Too many login requests`，所以上面的命令带了 `LOGIN_RATELIMIT_MAX_BURST=100`。

## 5. 后续待办

- V2 账户加密：现在只做到"缺字段报清晰错误"，尚未实现 COSE(EncString 7) 解密与
  blob cipher 解析。等到服务端默认开 V2，或用户报告需要，再排期。
- 邮箱验证码 Send：vanguard 能保留已存在的邮箱验证码保护，但还不能**新建**一个
  （需要 SMTP 和 `emails` 输入，且要验证码流程）。
- 自定义角色权限：如要完整展示/编辑自定义角色，需要把 `parseOrgPermissions` 扩到
  1.38 的全部权限键。
