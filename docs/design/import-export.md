# 导入与导出设计（跨格式迁移与 Argon2id 加密备份）

> 状态：已实现（V1 覆盖 Cipher 附件管理、Bitwarden 加密/明文 JSON、Bitwarden ZIP 含附件、Bitwarden CSV、1Password `.1pux` 含附件/CSV、Apple 密码/Safari CSV、Chrome/Edge/Brave/Firefox CSV，以及三处统一入口、空态引导与递进式弹窗 UI）。
> 目标：为 Vanguard 提供零外部重依赖、安全可控的保险库备份导出、多来源迁移导入与 Cipher 附件端到端加解密能力，完整保留全部 8 种项目类型（登录、安全笔记、卡片、身份信息、SSH 密钥、银行账户、驾照、护照）、文件附件与嵌套文件夹结构，并与现有 Vaultwarden / Bitwarden 协议及离线缓存机制无缝协作。

## 1. 入口规划（三处协同 + 空态引导）

所有入口统一唤起主窗口上的导入 / 导出模态弹窗；若当前主窗口处于隐藏状态则先显示并聚焦主窗口；未登录或锁定时禁用或拒绝触发：

1. **系统菜单栏「文件」菜单（`internal/app/update.go`）**：
   - 在 `RoleFileMenu` 子菜单中提供 `新建项目`、`导入数据…`、`导出保险库…`、`关闭窗口`。
   - 仅在已登录且已解锁时启用（`SetEnabled`），语言切换时同步更新标签。
2. **偏好设置 → 账号页（`internal/app/prefs_view.go`）**：
   - 在 `prefsAccountTab` 新增「保险库数据」分组卡片，放置「导入数据…」与「导出保险库…」按钮。
3. **右上角用户下拉菜单 + 空保险库引导（`internal/app/shell.go`、`internal/app/detail.go`）**：
   - `userMenu` 在「立即同步」下方新增 `导入数据…`、`导出保险库…` 分组；
   - 当保险库未删除项目数为 0 时，详情空态展示「新建项目」与「从其他工具导入…」双引导按钮。

## 2. 支持格式（V1）

### 导出格式（4 种，默认排除回收站项目）

| 格式 | 扩展名 | 说明 |
|---|---|---|
| **Bitwarden 加密 JSON（密码保护，默认推荐）** | `.json` | `encrypted: true, passwordProtected: true`，默认使用 **Argon2id**（`iterations=3, memory=64 MiB, parallelism=4`）+ HKDF-SHA256 + `AES-256-CBC/HMAC-SHA256` 独立密码加密，无损保留全部 8 种类型与文件夹（不含文件附件），可跨账号、跨服务器导入。 |
| **Bitwarden 明文 JSON** | `.json` | `encrypted: false`，无损保留全部 8 种类型、多 URI/匹配规则、自定义字段、TOTP、收藏、二次验证与文件夹层级。UI 明确提示明文风险。 |
| **Bitwarden ZIP（含附件）** | `.zip` | 将明文 `data.json` 与 `attachments/<cipherId>/<fileName>` 打包为标准 ZIP 压缩包，按需下载并解密全部附件后写入。UI 明确提示明文风险。 |
| **Bitwarden CSV** | `.csv` | 标准 11 列 CSV（含文件夹、多 URI、自定义字段与 TOTP）。按官方格式仅导出登录与安全笔记，其余类型计入跳过数量并在 UI 明确提示限制与明文风险。 |

### 导入格式（自动识别 + 手动指定，6 大来源）

1. **Bitwarden JSON（`.json`）**：自动识别明文 JSON、密码保护加密 JSON（同时支持 PBKDF2-SHA256 与 Argon2id）以及账号绑定加密 JSON（尝试用当前已登录会话 `userKey` 解密，不匹配则给出明确提示）。
2. **Bitwarden ZIP（`.zip`）**：自动识别包含 `data.json` 与 `attachments/` 的 Bitwarden 导出包，无损恢复全部项目及文件附件。
3. **Bitwarden CSV（`.csv`）**：完整解析标准 11 列，兼容 UTF-8 BOM、多 URI 换行/逗号分隔及 `name: value` 自定义字段。
4. **1Password（`.1pux` 与 `.csv`）**：
   - `.1pux`：使用 Go 标准库 `archive/zip` + `encoding/json` 解析 `export.data`，无损映射登录（含多 URL、TOTP、自定义字段）、安全笔记、信用卡、身份信息（含结构化地址）、SSH 密钥、银行账户（101）、驾照（103）、护照（106）、收藏、Vault/标签路径，并自动提取 `files/` 目录下的文档与字段附件。新类型中未映射的源字段会保留为自定义字段并在导入警告中列出。
   - Bitwarden JSON / ZIP 导入新类型时，未识别的载荷字段会产生明确的导入警告，不会静默丢弃来源信息。
   - `.csv`：解析 1Password 标准导出 CSV（`Title,Url,Username,Password,OTPAuth,Favorite,Archived,Tags,Notes` 等）。
5. **Apple 密码 / Safari CSV（`.csv`）**：解析 `Title,URL,Username,Password,Notes,OTPAuth`，完整保留 TOTP。
6. **主流浏览器 CSV（`.csv`）**：
   - Chrome / Edge / Brave / Arc（`name,url,username,password,note`）；
   - Firefox（`url,username,password,...`）。

## 2.5 Cipher 附件协议与加密（对齐 Bitwarden 客户端）

- **端到端二进制加密（`EncArrayBuffer`）**：
  - 每个附件生成独立的 64 字节随机对称密钥（`attEncKey[32] || attMacKey[32]`），使用账号 `userKey` 封装为 `attachment.key`（Type 2 `EncString`）；文件名以 `userKey` 加密为 `fileName`。
  - 文件二进制载荷按 Bitwarden `EncArrayBuffer` 格式封装：`[0x02] || IV(16B) || MAC(32B) || AES-256-CBC(PKCS#7)`，其中 `MAC = HMAC-SHA256(attMacKey, IV || Ciphertext)`；解密侧同时兼容旧版无独立 `key` 与 Type `0x00` 附件。
- **Bitwarden v2 上传/下载/删除协议（兼容 Vaultwarden 与 Bitwarden 云端）**：
  - 上传：`POST /api/ciphers/{id}/attachment/v2` 注册加密元数据与密文长度 → 按 `fileUploadType` 执行 Direct multipart 上传（`type=0`，Vaultwarden/自托管）或 Azure Blob `PUT`（`type=1`，`x-ms-blob-type: BlockBlob`）。
  - 下载：`GET /api/ciphers/{id}/attachment/{attachmentId}` 获取临时签名 URL → 下载密文并本地解密保存（`0600`）。
  - 删除：`DELETE /api/ciphers/{id}/attachment/{attachmentId}` 并同步更新本地快照。
- **带附件项目的导入策略**：不含附件的项目继续走高效的 `POST /api/ciphers/import` 500 条分批提交；携带附件的项目逐条调用 `CreateCipher` 获取服务端 ID 后顺序调用 `UploadAttachment` 上传附件，确保附件与项目准确绑定。

## 3. 安全模型与密码学规范

- **导出主密码复验**：无论当前是通过主密码、Touch ID 还是 PIN 解锁，导出前均通过 `Session.VerifyMasterPassword`（后台 goroutine 派生主密钥并尝试解封 `EncryptedUserKey`，用毕立即 `clear()`）强制复验身份，绝不改变当前会话状态。
- **Bitwarden 密码保护加密 JSON 兼容**：
  - 生成 16 字节随机盐并 Base64 编码存入 `salt`；KDF 盐输入按 Bitwarden 规范使用该 Base64 字符串的 UTF-8 字节；
  - 经 Argon2id（导出默认）或 PBKDF2-SHA256（导入兼容）派生 32 字节密钥，再经 HKDF-SHA256（info `"enc"` / `"mac"`）展开为 64 字节密钥；
  - 使用 Type 2 `EncString` 加密随机 UUID 写入 `encKeyValidation_DO_NOT_EDIT`，加密完整明文 JSON 写入 `data`。
- **落盘权限与原子写**：导出文件以 `0600` 权限先写同目录临时文件再原子重命名；明文序列化缓冲与密码切片用完立即清零。
- **输入上限与锁屏清理**：导入文件大小上限 50 MiB；触发锁屏或退出登录时立即关闭导入/导出弹窗并清空临时密码状态。

## 4. 文件夹合并、去重与服务端批量导入

- **文件夹路径复用与层级补全**：导入前规范化全部文件夹路径（支持可选“导入到目标文件夹”前缀），与当前保险库已有文件夹按路径精确匹配；缺失的文件夹按父级优先顺序通过 `CreateFolder` 创建一次，避免跨批次或重复导入产生同名重复文件夹。
- **重复项识别**：基于内容指纹（类型、名称、核心凭据字段与主网址等）与现有未删除项目比对，在预览阶段汇报重复数量并默认勾选「跳过已存在的重复项」。
- **批量提交与离线边界**：
  - 在线会话通过 Bitwarden / Vaultwarden 官方接口 `POST /api/ciphers/import` 按每批最多 500 条分片提交（携带已解析的 `folderId` 与 `encryptedFor`），UI 展示实时批次进度；全部完成后自动触发 `Session.Sync` 刷新内存保险库与本地加密缓存。
  - 导出完全支持离线；在线账号离线或会话过期时禁止导入并明确提示需先联网/重新登录。
  - 本地无会话模式（自动化测试）直接合并写入内存 `vault.Vault`。

## 5. 代码结构

- `internal/portability/`：格式嗅探、各格式编解码器（Bitwarden JSON/加密 JSON/CSV、1Password `.1pux`/CSV、Apple CSV、Chrome/Firefox CSV）、去重指纹与文件夹合并规划。
- `internal/bitwarden/import.go` & `internal/bitwarden/session.go`：`VerifyMasterPassword`、`ImportCiphersBatch`（`POST /api/ciphers/import`）。
- `internal/app/portability.go` & `internal/app/portability_view.go`：导入/导出弹窗 UI、后台验证与分批导入状态机、原生文件对话框（`mygo.Dialog.Open` / `Save`）封装与可注入测试钩子。
- `internal/app/update.go`、`shell.go`、`prefs_view.go`、`detail.go`、`auth.go`：三处入口、空态引导与锁屏清理联动。
- `locales/en.json`、`locales/zh-Hans.json`、`locales/catalog_gen.go`：全套中英文国际化文案。
