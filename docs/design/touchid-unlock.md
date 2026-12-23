# Touch ID 解锁设计（macOS 无证书 ad-hoc 签名方案）

> 状态：已实现（含路线 A 硬件持久化 + 路线 B 纯内存自动降级 + 冷启动自动弹出）。
> 目标：在 macOS **无 Apple Developer 证书（仅默认 ad-hoc `-` 签名）**、**不依赖 Keychain (`SecItem`)** 的前提下实现安全、稳定的 Touch ID 解锁，并支持冷启动。

## 1. 真机 PoC 实测结论

在带 Touch ID 的 Apple Silicon Mac 上，使用独立打包并 `codesign --force --deep --sign -` 的 `.app` 验证（模拟 `mygo dev` / `mygo build` 默认产物）：

- `SecureEnclave.isAvailable = true`，`LAContext.canEvaluatePolicy(.deviceOwnerAuthenticationWithBiometrics) = true`
- `SecAccessControlCreateWithFlags(..., kSecAttrAccessibleWhenUnlockedThisDeviceOnly, [.privateKeyUsage, .biometryCurrentSet])` 在 ad-hoc 签名下生成 SE P-256 密钥成功（569B）
- 显式 `LAContext` 预认证后，将同一个已认证 `LAContext` 传入 `SecureEnclave.P256.KeyAgreement.PrivateKey(dataRepresentation:authenticationContext:)` 执行 ECDH 一次解锁成功（仅弹一次 Touch ID，无 `-34018`）
- **改动源码重新编译并重新 ad-hoc 签名（CDHash 改变）后，仍可直接用旧的本地密文解锁成功**，彻底避免 Login Keychain ACL 随编译哈希失效的问题

## 2. 双路线架构（路线 A 主方案 + 路线 B 自动降级）

### 路线 A（首选，支持冷启动）：Secure Enclave ECDH + 本地密文信封
1. **开启（Enroll）**：
   - 要求当前保险库处于已解锁状态，从 `bitwarden.Session.ExportUserKey()` 拷贝 64 字节 `userKey`（用完立即 `clear`）。
   - `LAContext.evaluatePolicy(.deviceOwnerAuthenticationWithBiometrics)` 预认证（`localizedFallbackTitle = ""` 隐藏系统密码回落）。
   - 生成绑定 `[.privateKeyUsage, .biometryCurrentSet]` 的 SE P-256 密钥 `sePriv`，导出不透明句柄 `seBlob = sePriv.dataRepresentation`。
   - 生成一次性软件临时密钥对 `ephPriv / ephPub`，做单向 `ECDH(ephPriv, sePub)` 后立刻丢弃 `ephPriv`。
   - `HKDF-SHA256(shared, salt=32B random, info="vanguard.touchid.v1|userId|server")` 派生 32B `wrapKey`。
   - `AES-256-GCM(wrapKey, nonce=12B, plaintext=userKey, aad="v1|userId|server|sha256(encryptedUserKey)")` 封装，原子写入（`0600`）`PathUserData/touchid.json`。
2. **解锁（Unlock）**：
   - 校验 `touchid.json` 与当前账户的 `userId`、`server`、`sha256(encryptedUserKey)` 一致。
   - 显式 `LAContext` 认证通过后，将其作为 `authenticationContext` 重建 `sePriv`，与 `ephPub` 做 ECDH 派生同一 `wrapKey`，AES-GCM 解出 64 字节 `userKey`。
   - 调用 `bitwarden.Session.UnlockWithUserKey(userKey)` 恢复加密密钥并解封 `EncryptedTokens`，加载本地缓存 `vault-cache.json`。
3. **锁屏与重启**：
   - `lock()` 照常彻底 `DropKeys()`，锁定态内存中零密钥残留；退出重启 App 后仍可直接冷启动 Touch ID 解锁。

### 路线 B（自动降级，纯内存会话级）
- 当本机有 Touch ID 但无 Secure Enclave（或运行时 SE 密钥创建返回 `ErrHardwareFailed`）时自动降级，**不落盘任何密钥**。
- `lock()` 前先用进程内随机 AES-256-GCM 密钥把 `userKey` 封入 `sessionKeyVault`（内存中），再执行 `DropKeys()`。
- 解锁时通过 `biounlock.Authenticate` 走纯 `LAContext` 门禁还原 `userKey`；App 完全退出重启后内存清零，需重新输一次主密码。
- 偏好设置页明确提示“仅限当前会话模式：退出重启后需输入主密码”。

## 3. 代码结构

- `internal/biounlock/`：MyGo Swift 原生模块（`Unlocker` 接口：`Status` / `Enroll` / `Unlock` / `Authenticate`），支持 `context.Context` 取消联动 `LAContext.invalidate()`。
- `internal/bitwarden/session.go`：`ExportUserKey()` 与 `UnlockWithUserKey()`，并在 `DropKeys()` 中清零内存切片。
- `internal/app/persist.go`：`touchid.json` 的 `0600` 原子读写与登出清理。
- `internal/app/touchid.go`：路线 A/B 状态机、`sessionKeyVault`、冷启动自动弹出（仅冷启动进入锁定页时自动触发一次，隐藏启动时延迟到主窗口可见时触发；手动锁定和自动锁定只显示解锁按钮、不自动弹窗）、`ErrBiometryChanged` / `ErrInvalidEnrollment` 自动清理。
- `internal/app/auth.go` & `internal/app/prefs_view.go`：锁定页「使用触控 ID 解锁」按钮与偏好设置页开关及降级说明。

## 4. 安全边界（无签名模式）

- **可防御**：物理离开电脑后的旁人访问、离线拷贝 `touchid.json` 到其他机器破解、系统指纹集被篡改（`.biometryCurrentSet` 自动作废旧密钥）、服务端密钥轮换（AAD 绑定 `sha256(encryptedUserKey)` 自动作废）。
- **无签名理论上限**：同 macOS 登录用户下的恶意进程在无 Hardened Runtime / App Sandbox 隔离时，理论上仍可读取应用数据或附加调试解锁态进程；未来启用 Developer ID + Hardened Runtime 签名时本架构可直接复用，无需重构。
