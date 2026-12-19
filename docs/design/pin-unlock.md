# PIN 解锁设计（跨平台会话级 + 可选持久化双模式）

> 状态：已实现（含模式 A 会话级 + 自动水合、模式 B 持久化冷启动、5 次失败销毁回退主密码与全平台 UI）。
> 目标：在 macOS / Windows / Linux 全平台支持使用自定义 PIN（允许任意字符、至少 4 位）快速解锁保险库，同时最大限度降低低熵 PIN 的离线暴力破解风险，并与现有主密码解锁、Touch ID 解锁无缝共存。

## 1. 安全模型与双模式架构

PIN 相比主密码通常熵值较低，设计重点是**防止本地磁盘密文被离线暴力破解**。系统提供两种模式，复用现有的 64 字节 `userKey` 与 `bitwarden.Session.ExportUserKey()` / `UnlockWithUserKey()` 链路：

### 模式 A（默认推荐）：重启应用时要求输入主密码（`mode = "session"`）
- **内存封装（`pinSessionVault`）**：启用或水合（hydrate）时，使用随机 32B 盐值 + **Argon2id** 从 PIN 派生 32B `wrapKey`，通过 **AES-256-GCM** 封装 64B `userKey`，**仅保留密文信封在内存中**，随即清零明文 PIN、`wrapKey` 与 `userKey`。
- **磁盘存储（`PathUserData/pin.json`，`0600`）**：不落盘任何可被 PIN 解开的 `userKey` 密文；仅存由 `userKey` 加密的 PIN（`userKeyEncryptedPin`）及账户绑定元数据。
- **冷启动恢复**：应用完全退出重启后，锁屏要求先用主密码（或 Touch ID）解锁一次；解锁拿到 `userKey` 后在后台异步解出 `userKeyEncryptedPin`、重建内存 `pinSessionVault` 并立即清零明文 PIN。此后本次运行期间所有锁屏均可直接使用 PIN 解锁，**无需每次重启重新配置 PIN**。
- **安全边界**：即使攻击者完整窃取 `PathUserData/` 目录，由于缺少 `userKey`（由高强度主密码或 Secure Enclave 保护），无法对 PIN 进行任何离线暴力破解。

### 模式 B（可选开关）：支持冷启动直接 PIN 解锁（`mode = "persistent"`）
- 用户在偏好设置中关闭「重启应用时要求输入主密码」后启用。
- **磁盘存储（`PathUserData/pin.json`，`0600`）**：落盘 `Argon2id + AES-256-GCM(userKey)` 的完整 `pinEnvelope` 与持久化失败次数 `failedAttempts`。
- **风险与缓解**：
  - 使用强 Argon2id 参数（`time=3, memory=64MiB, threads=4`）拖慢离线破解；
  - 持久化失败次数防重启绕过尝试上限；
  - 偏好设置与弹窗显式提示离线防护权衡，建议设置 6 位以上或包含字母数字的 PIN。

## 2. 密码学细节

- **KDF**：Argon2id（`golang.org/x/crypto/argon2`），默认 `time=3, memoryKiB=65536, threads=4`，盐值 32 字节随机；参数随信封持久化以便未来平滑升级。
- **AEAD**：AES-256-GCM，12 字节随机 Nonce。
- **AAD 绑定**：`vanguard.pin.v1|<userId>|<server>|<sha256(encryptedUserKey)>`，与 `touchIDAAD` 保持一致——账号切换、服务器变更或服务端轮换 `EncryptedUserKey` 后，旧 PIN 凭证自动失效。
- **`userKeyEncryptedPin`**：使用 Bitwarden 现有 `crypto.EncryptBytes`（`AES-256-CBC + HMAC-SHA256`，密钥为 64B `userKey` 拆分出的 `encKey`/`macKey`）加密 UTF-8 PIN 字节。
- **内存零残留**：锁定（`lock()`）时 `Session.DropKeys()` 照常清空 `masterKey` / `userKey` / 明文 Token；PIN 临时缓冲区、派生密钥及明文 PIN 切片用完立即 `clear()`。

## 3. 防暴力破解与失败处置

- 最大连续错误次数：`maxPINAttempts = 5`。
- 每次验证失败：
  - 递增 `failedAttempts`（模式 B 同步原子写回 `pin.json`，防止通过重启重置次数）；
  - 提示剩余尝试次数。
- 连续失败达到 5 次：
  - 销毁内存 `pinSessionVault`；
  - 删除 `pin.json` 并关闭 `prefs.PINUnlock` 开关（防止继续试探）；
  - 锁屏自动切回主密码模式，提示用户使用主密码解锁（不强制退出登录，保留离线主密码解锁能力）。
- 任意方式（PIN / 主密码 / Touch ID）解锁成功均重置 `failedAttempts = 0`。

## 4. UI / UX 与 Touch ID 共存

- **偏好设置 → 安全 → 解锁方式**：
  - 取消「解锁方式」分组整体对 Touch ID 可用性的依赖（仅 Touch ID 行按 `bioAvailable` 显示），全平台展示 PIN 解锁设置。
  - 提供「使用 PIN 解锁」总开关、PIN 设置/更改弹窗（允许任意字符、至少 4 位、二次确认、默认勾选「重启时要求输入主密码」）、启用后的模式切换开关与状态说明。
- **锁屏界面**：
  - 当 `pinCanUnlock` 为真时默认进入 PIN 输入模式（自动聚焦、支持回车提交、隐藏主密码提示），底部提供「使用主密码解锁」/「使用 PIN 解锁」切换链接。
  - 同时开启 Touch ID 与 PIN 时，锁屏仍按既有策略自动弹一次 Touch ID；取消弹窗后可直接输入 PIN；提交 PIN 时自动取消挂起的 Touch ID 弹窗。

## 5. 代码结构

- `internal/crypto/pin.go`：PIN 规则校验、Argon2id + AES-256-GCM 信封封装/解封及 `userKey` 加密 PIN 辅助函数。
- `internal/app/pin.go`：`pinSessionVault`、PIN 状态机、启用/禁用/改 PIN/切换模式/会话水合/异步 PIN 解锁与失败锁定逻辑。
- `internal/app/persist.go`：`pinEnrollment` 结构与 `PathUserData/pin.json` 的 `0600` 原子读写及登出清理。
- `internal/app/prefs.go` & `internal/app/prefs_view.go`：`Preferences` 新增字段、信号同步与安全设置页 UI / PIN 设置弹窗。
- `internal/app/auth.go` & `internal/app/session.go` & `internal/app/window.go`：锁屏双模式切换、主密码/Touch ID 解锁后的会话 PIN 水合与退出清零。
