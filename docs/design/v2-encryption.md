# Bitwarden / Vaultwarden V2 账户加密适配设计

> 状态：设计草案（基于 Vaultwarden `1.38.0` 源码与 `bitwarden/sdk-internal` `main` 源码核实，尚未实现）。
> 目标：在不破坏现有 V1 账号、旧服务端（`1.30.5`）及本地持久化文件（`state.json`、`touchid.json`、`pin.json`、`vault-cache.json`、`generator-history.json`、`device-trust.json`）的前提下，分阶段完成对 Bitwarden/Vaultwarden V2 账户加密与 Blob Cipher 的兼容与完整适配。

## 1. 核实后的协议全貌

本节所有字节布局、常量、字段与校验规则均已对照以下上游源码核实，避免基于二手资料猜测：

- Vaultwarden `1.38.0`：`src/api/core/accounts.rs`、`src/api/core/ciphers.rs`、`src/api/identity.rs`、`src/api/user_decryption.rs`、`src/db/models/user.rs`、`src/db/models/cipher.rs`、`src/db/models/user_signature_key_pair.rs`
- Bitwarden SDK (`bitwarden/sdk-internal`)：`bitwarden-crypto`（`enc_string/`、`cose/`、`keys/`、`signing/`、`safe/`、`hazmat/`、`store/context.rs`）、`bitwarden-core`（`key_management/`）、`bitwarden-vault`（`cipher/blob/`、`cipher/cipher.rs`）

### 1.1 服务端如何判定与约束 V2 账号

- **V2 状态判定**（`User::is_v2` / `User::has_v2_encryption`）：
  - 账户同时具备 `signed_public_key`、`security_state`、`security_version` 即为 V2；当 `security_version == 2` 且 `private_key` 以 `"7."` 开头时触发 V2 客户端版本校验。
  - 登录时要求请求头 `Bitwarden-Client-Version` 桌面端 ≥ `2026.10.2`（非桌面端 ≥ `2026.10.1`）。vanguard 当前发送 `2026.12.0`（[api.go](../../internal/bitwarden/api.go)），已满足。
- **版本探测规则**：
  - `1.38.0` 的 `GET /api/config` 仍返回 `version: "2026.6.0"`，不能靠 API 版本号判断是否支持 V2。
  - 新注册是否启用 V2 由 `/api/config` 的 `featureStates["pm-27278-v2-password-registration"]` 控制；登录、解锁、同步与解密**完全按响应体和密文前缀自描述分派**（兼容 `1.30.5`、`1.38.0` V1、`1.38.0` V2 及 Bitwarden 云端）。
- **`AccountKeys` 完整结构**（登录响应 `AccountKeys`、同步响应 `profile.accountKeys`）：

```json
{
  "publicKeyEncryptionKeyPair": {
    "wrappedPrivateKey": "7.<StdBase64(COSE_Encrypt0)>",
    "publicKey": "<StdBase64(SPKI DER)>",
    "signedPublicKey": "<StdBase64(COSE_Sign1)>"
  },
  "signatureKeyPair": {
    "wrappedSigningKey": "7.<StdBase64(COSE_Encrypt0)>",
    "verifyingKey": "<StdBase64(COSE_Key)>"
  },
  "securityState": {
    "securityState": "<StdBase64(COSE_Sign1)>",
    "securityVersion": 2
  }
}
```

- **服务端强校验（all-or-none）**：
  - 注册/轮换时 `signedPublicKey`、`signatureKeyPair`、`securityState` 必须全有或全无；其中 `signatureKeyPair` 请求体还需带 `signatureAlgorithm`（Vaultwarden 1.38.0 接受 `"mldsa44"` 与 `"ed25519"`，Bitwarden SDK 当前只生成 `"mldsa44"`）。
  - 注册 V2 账号必须提交 `accountKeys` 与新版 `masterPasswordAuthentication` + `masterPasswordUnlock`（可带 `containedKeyId`），不能只提交旧的 `keys`。
  - 密钥轮换（`rotate-user-keys`）禁止 V2 降级为 V1，禁止更换 `publicKey` 或 `verifyingKey`，且要求 V2 的 `wrappedPrivateKey` 与 `wrappedSigningKey` 均为 Type `7.`。
- **`UserDecryptionOptions` / `userDecryption` 新增字段**：
  - `masterPasswordUnlock.containedKeyId`（16 字节 `KeyId` 的 32 位小写 hex）
  - `userKeyId`（同上）
  - `v2UpgradeToken`（可选 JSON 对象，用于 V1→V2 升级与恢复）

---

### 1.2 密钥体系：V2 UserKey 如何包装与表示

一个容易踩坑的关键事实：**主密码到 UserKey 的外层包装在 V2 中依然是 EncString Type `2.`（`AES-256-CBC + HMAC-SHA256`，使用 `StretchMasterKey(mk)`）**，变化发生在 Type `2.` 解开后的明文字节格式（`BitwardenLegacyKeyBytes`）：

| 解密后的字节长度 | 密钥类型 | 说明 |
| --- | --- | --- |
| `32` 字节 | `Aes256CbcKey` | 极早期无 MAC 密钥（只读兼容） |
| `64` 字节 | `Aes256CbcHmacKey` | V1 密钥：`encKey[32] \|\| macKey[32]` |
| `> 64` 字节 | **填充后的 `COSE_Key`** | 先按 Bitwarden 填充规则去填充（至少填至 65 字节），再按无 tag CBOR 解析为 `COSE_Key` |

- **Bitwarden 通用填充规则（`pad_bytes` / `unpad_bytes`）**：
  - 类似 PKCS#7：末尾追加 `N` 个值为 `byte(N)` 的字节（`1 ≤ N ≤ 255`），使总长 `max(minLength, len+1)`。
  - `COSE_Key` 序列化为 `BitwardenLegacyKeyBytes` 时使用 `minLength = 65`，以通过长度严格区分 32/64 字节旧密钥。
  - UTF-8 密文（Type `7.`）使用 32 字节块边界 `minLength = 32 * (1 + len/32)`；`DataEnvelope` CBOR 使用 `minLength = 64`。
- **V2 UserKey 算法与 `COSE_Key` 结构**：
  - Bitwarden SDK 为新 V2 账号生成的 UserKey 是 **`XAES-256-GCM`**（非早期文档常提的 XChaCha20-Poly1305；但解密侧需同时支持 XChaCha20-Poly1305 以兼容过渡期账号与旧信封）。
  - `COSE_Key` 为无 tag CBOR map：

| CBOR Label | 含义 | 值 |
| --- | --- | --- |
| `1` (`kty`) | Key Type | `4` (`Symmetric`) |
| `2` (`kid`) | Key ID | 16 字节 `bstr`（随机 `KeyId`；V1 `Aes256CbcHmacKey` 转 COSE 时取 RFC 9679 SHA-256 thumbprint 前 16 字节） |
| `3` (`alg`) | 算法 | `-70010` (`XAES-256-GCM`) / `-70000` (`XChaCha20-Poly1305`) / `3` (`A256GCM`) / `-70011` (`AES-256-CBC-HMAC-SHA256-AEAD`) |
| `4` (`key_ops`) | 允许操作 | 整数数组，如 `[1, 2, 5, 6]`（`Encrypt=1`, `Decrypt=2`, `WrapKey=5`, `UnwrapKey=6`） |
| `-1` (`k`) | 原始密钥材料 | 32 字节 `bstr`（XAES/XChaCha20/A256GCM）或 64 字节 `bstr`（AES-CBC-HMAC） |

---

### 1.3 EncString Type `7.`（`COSE_Encrypt0`）规范

- **外层编码**：
  - 字符串形式：`7.<StdBase64(coseBytes)>`（**标准 Base64，带 `=` 填充**，不是 Base64URL）。
  - 二进制形式（附件 / `EncArrayBuffer`）：`0x07 || coseBytes`。
- **CBOR 结构**：
  - **无 CBOR Tag** 的 3 元组数组 `[protected_bstr, unprotected_map, ciphertext_bstr]`（对应 `coset::CoseEncrypt0::to_vec()`，**不带** RFC 9052 Tag 16）。
- **Protected Header**（经 CBOR 编码为 `protected_bstr` 并参与 AEAD AAD 认证）：
  - `1` (`alg`)：`-70010` / `-70000` / `3` / `-70011`
  - `3` (`content_type`)：决定内容解析与填充行为：
    - `"application/x.bitwarden.utf8-padded"` → UTF-8 文本，加密前按 32 字节块 `pad_bytes`，解密后 `unpad_bytes`
    - `"application/x.bitwarden.cbor-padded"` → `DataEnvelope` 专用，按 64 字节 `pad_bytes` / `unpad_bytes`
    - `"application/x.bitwarden.legacy-key"` → 32/64/>64 字节 `BitwardenLegacyKeyBytes`
    - `"application/x.bitwarden.spki-public-key"` → SPKI DER 公钥
    - CoAP 整数内容格式：`42` (`OctetStream`)、`60` (`Cbor`)、`104` (`CoseKey`)、`18` (`CoseSign1`)、`16` (`CoseEncrypt0`)、`284` (`Pkcs8` 私钥 DER)
  - `4` (`kid`)：16 字节 `KeyId`，解密前必须与所持密钥的 `key_id` 一致。
- **Unprotected Header**：
  - `5` (`iv`)：Nonce（`XAES-256-GCM` 与 `XChaCha20-Poly1305` 为 **24 字节**；`A256GCM` 为 **12 字节**；`AES-256-CBC-HMAC-AEAD` 为 **16 字节**）。
- **RFC 9052 `Enc_structure` AAD**：
  - `CBOR(["Encrypt0", protected_bstr, b""])`（`external_aad` 始终为空字节串 `b""`）。
- **四种内容加密原语**：
  1. **`XAES-256-GCM` (`-70010`)**：按 [C2SP XAES-256-GCM](https://c2sp.org/XAES-256-GCM) 规范，用 AES-256-CMAC 从 32B key + nonce 前 12B 派生 32B 子密钥，再用 nonce 后 12B 执行标准 AES-256-GCM（仅依赖标准库 `crypto/aes` + `crypto/cipher`，约 50 行纯 Go）。
  2. **`XChaCha20-Poly1305` (`-70000`)**：使用 `go.mod` 中已有的 `golang.org/x/crypto/chacha20poly1305.NewX`。
  3. **`A256GCM` (`3`)**：标准库 AES-256-GCM（12B nonce）。
  4. **`AES-256-CBC-HMAC-SHA256-AEAD` (`-70011`)**：`ct || HMAC-SHA256(macKey, "bitwarden.aes256-cbc-hmac-sha256-aead.v1" || iv[16] || be64(len(ct)) || ct || be64(len(aad)) || aad)`，用于 V1 密钥封装 COSE 对象。
- **密钥包装规则（`wrap_symmetric_key` / `unwrap_symmetric_key`）**：
  - 用 V1 `Aes256CbcHmacKey` 包装任意对称密钥：发 Type `2.`，内容为 `to_encoded()`（COSE 密钥填充至 ≥65B）。
  - 用 V2 `XAes256GcmKey` / `XChaCha20Poly1305Key` 包装：发 Type `7.`，内容为**未填充**的 `to_encoded_raw()`，通过 protected header `content_type` 区分 `BitwardenLegacyKey` 与 `CoseKey`。

---

### 1.4 签名体系（`COSE_Sign1`、`SignedPublicKey`、`SignedSecurityState`）

- **签名算法**：Bitwarden SDK 当前仅使用 **ML-DSA-44**（NIST FIPS 204 后量子签名）：
  - `COSE_Key`：`kty = 7` (`AKP`)、`alg = -48` (`ML-DSA-44`)、`kid = bstr(16)`、`key_ops = [1]` (`Sign`) 或 `[2]` (`Verify`)、`-1` (`Pub`) = 1312B 公钥、`-2` (`Priv`) = 32B 种子（仅私钥包含）。
  - Go 实现：`go.mod` 间接依赖中已有纯 Go 的 `github.com/cloudflare/circl v1.6.2`（`circl/sign/mldsa/mldsa44`，符合 FIPS 204，零 CGO）。
- **`COSE_Sign1`（`SignedObject`）**：
  - **无 CBOR Tag** 的 4 元组数组 `[protected_bstr, unprotected_map, payload_bstr, signature_bstr]`。
  - Protected Header：`1` (`alg = -48`)、`3` (`content_type = 60` CBOR)、`4` (`kid` 16B)、`-80000` (`SIGNING_NAMESPACE`：`1` = `SignedPublicKey`，`2` = `SecurityState`)。
  - 签名输入为标准 RFC 9052 `Sig_structure`：`CBOR(["Signature1", protected_bstr, b"", payload_bstr])`。
- **验签对象**：
  - `SignedSecurityState`：payload 为 CBOR map `{"version": 2}`（uint64）。
  - `SignedPublicKey`：payload 为 CBOR map `{"algorithm": <PublicKeyEncryptionAlgorithm>, "contentFormat": 0 (Spki) | 1 (CoseKey), "publicKey": bstr}`。
- **登录解锁时的强制验证（V2 账号）**：
  1. 用 UserKey 解包 `wrappedPrivateKey`（Type `7.`，默认仍是 RSA-2048 PKCS#8 DER；未来 PQ 开关启用时为复合 ML-KEM-1024+P384 COSE Key）和 `wrappedSigningKey`（Type `7.`，ML-DSA-44 `COSE_Key`）；
  2. 从签名私钥派生 `verifyingKey`，用其验证 `signedPublicKey`（namespace `1`）与 `securityState`（namespace `2`）；
  3. 验签失败即视为篡改，拒绝进入已解锁状态。

---

### 1.5 Blob-Encrypted Cipher（`SealedCipherBlob` + `DataEnvelope` + `CipherBlobV1`）

- **服务端识别与返回**：
  - Vaultwarden `1.38.0` 通过解析 `cipher.data` JSON 字符串中是否含顶层键 `"format_version"` 判定是否为 blob cipher（`is_data_blob_encrypted`）。
  - 返回给客户端时：`"data"` 为序列化后的 JSON 字符串（上限 `500_000` 字节），`"name"`、`"notes"`、`"fields"`、`"passwordHistory"` 及所有类型对象（`"login"` / `"card"` 等）均为 `null`。
  - 写入校验：`POST/PUT /api/ciphers` 若传 `encryptedFor` 必须等于当前 `userId`；个人条目若同时存在 `encryptedByKeyId` 与服务端 `user.key_id` 也必须一致。
- **`SealedCipherBlob` JSON 结构**（存放在 `cipher.data` 字符串中）：

```json
{
  "format_version": 1,
  "wrapped_cek": "2.<...> 或 7.<...>",
  "envelope": "<StdBase64(untagged COSE_Encrypt0)>"
}
```

- **两级信封解密链**：
  1. **条目密钥 `cipherKey`**：优先用 `userKey`（个人条目）或 `orgKey`（组织条目）解开 `cipher.key`；若 `cipher.key` 为空则回退到 `userKey`/`orgKey`。
  2. **内容加密密钥 `CEK`**：用 `cipherKey` 解开 `sealed.wrapped_cek`（可为 Type `2.` 或 Type `7.`）得到一次性 `CEK`（新写入固定为 `A256GCM`，读取同时兼容旧 `XChaCha20Poly1305` 与 `XAes256Gcm`）。
  3. **`DataEnvelope` 解密**：将 `sealed.envelope` 做标准 Base64 解码得到无 tag `COSE_Encrypt0`：
     - Protected Header 校验：
       - `4` (`kid`) == `cek.key_id`
       - `3` (`content_type`) == `"application/x.bitwarden.cbor-padded"`
       - `1` (`alg`) 必须严格等于 `CEK` 自身算法（禁止跨算法降级）
       - `-80002` (`SAFE_OBJECT_NAMESPACE`) == `2` (`DataEnvelope`)（缺省时向后兼容，存在但值不符则拒绝）
       - `-80001` (`SAFE_CONTENT_NAMESPACE`) == `1` (`VaultItem`)（同上）
     - 解密后按 `unpad_bytes` 去填充，得到 CBOR 编码的 `CipherBlob` 外层包装：
       `{"version": "1", "content": <CipherBlobV1>}`。
- **`CipherBlobV1` CBOR 字段映射**（camelCase 键名）：
  - 顶层：`name`、`notes`、`typeData`、`fields`、`passwordHistory`
  - `typeData`：内部标签 `"type"` 取值 `"login"` / `"card"` / `"identity"` / `"secureNote"` / `"sshKey"` / `"bankAccount"` / `"passport"` / `"driversLicense"`；注意 `secureNote` 内字段名为 `secureNoteType`（整数 `0`）
  - 枚举字段（`FieldType`、`UriMatchType`、`SecureNoteType`、`LinkedIdType`）均为整数编码；`DateTime<Utc>` 为 RFC 3339 字符串；`attachments` 与 `localData` 仍留在 `Cipher` 顶层、继续使用 `cipherKey` 独立加密。

---

## 2. vanguard 代码库影响面盘点

| 模块 | 现有 V1 假设 / 冲突点 | 改造方向 |
| --- | --- | --- |
| [internal/crypto/crypto.go](../../internal/crypto/crypto.go) | `DecryptBytes` 只认 `"0"` / `"2"`；无 `SymmetricKey` 类型；`NewAccountKeys` 只写 Type `2.` | 引入 `SymmetricKey` 值对象、CBOR/COSE 编解码、`XAES-256-GCM`、`XChaCha20-Poly1305`、`A256GCM`、`AES-CBC-HMAC-AEAD`、Type `7.` 编解码、`DataEnvelope` 与 `ML-DSA-44` `COSE_Sign1` |
| [internal/crypto/account.go](../../internal/crypto/account.go) | `WrapUserKey` / `UnwrapUserKey` 写死 `len(uk) != 64` | 改为收发 `SymmetricKey`（内部按 `BitwardenLegacyKeyBytes` 编码：V1 为 64B，V2 为 ≥65B 填充 `COSE_Key`） |
| [internal/crypto/pin.go](../../internal/crypto/pin.go)、[generator_history.go](../../internal/crypto/generator_history.go)、[fingerprint.go](../../internal/crypto/fingerprint.go)、[internal/app/touchid.go](../../internal/app/touchid.go) | 均校验 `len(userKey) != 64`；`EncryptPINWithUserKey` 直接切片 `userKey[:32], userKey[32:]` | 统一接受 `SymmetricKey` 字节表示（`to_encoded()`）：V1 仍是原 64B（**零迁移、兼容所有旧本地文件**），V2 为 ≥65B 填充 `COSE_Key`；`EncryptPINWithUserKey` 改走 `SymmetricKey.Encrypt/Decrypt`；**Swift 侧 [Biounlock.swift](../../internal/biounlock/swift/Sources/Biounlock/Biounlock.swift) 已支持任意非空 `Data`，无需改原生代码** |
| [internal/bitwarden/session.go](../../internal/bitwarden/session.go) | `Locked()` 检查 `len(s.userKey) != 64`；`ensurePrivateKey()` 调 `DecryptBytes`；`cipherKeyPair` 假设 64B | `Session` 持有 `userKey *crypto.SymmetricKey`、可选 `signingKey` 与 `securityVersion`；`keyPair` 升级为 `*crypto.SymmetricKey`（或兼容包装），支持 Type `2.` 与 Type `7.` |
| [internal/bitwarden/sso.go](../../internal/bitwarden/sso.go)、[auth_request.go](../../internal/bitwarden/auth_request.go) | 登录完成阶段直接调 `crypto.DecryptBytes(encPrivKey, userKey[:32], userKey[32:])` 校验私钥 | 改用统一 `unwrapPrivateKey(encPrivKey, userKey)`，避免 V2 私钥阻断 SSO 与设备登录；设备登录 `ApproveAuthRequest` 发送 `userKey.ToEncoded()` |
| [internal/bitwarden/api.go](../../internal/bitwarden/api.go) | `tokenResponse` / `syncResponse` / `RegisterRequest` 未建模 `AccountKeys`、`userKeyId`、`containedKeyId` | 补充结构定义；解析私钥优先取 `accountKeys.publicKeyEncryptionKeyPair.wrappedPrivateKey` 并回退旧 `privateKey` |
| [internal/bitwarden/wire.go](../../internal/bitwarden/wire.go)、[wire_cipher.go](../../internal/bitwarden/wire_cipher.go) | `WireCipher` 未建模 `Data`；`encryptCipher` 无条件 `delete(body, "data")` 会破坏 blob-only 条目 | `WireCipher` 增加 `Data *string`；识别 `format_version` blob 并在读取/写入路径显式分流；同步支持发送 `encryptedByKeyId` |
| [internal/bitwarden/snapshot.go](../../internal/bitwarden/snapshot.go)、[internal/app/persist.go](../../internal/app/persist.go)、[persist_store.go](../../internal/app/persist_store.go) | 未持久化 `AccountKeys` 与 `userKeyId` | 以向后兼容的可选字段保存 `AccountKeys` / `UserKeyID`，保证 V2 账号离线解锁完整验签 |
| [internal/bitwarden/attachments.go](../../internal/bitwarden/attachments.go)、[sends.go](../../internal/bitwarden/sends.go) | `attachments.go:280` 校验 `len(attKey) != 64`；`sends.go` 直接切片 userKey | 通过 `SymmetricKey` 统一解包/加密附件密钥与 Send 密钥，同时支持 `0x07` 二进制附件（如需） |

---

## 3. 依赖与架构决策

1. **包边界保持不变**（遵守 `AGENTS.md`）：
   - `internal/crypto` 不引入任何内部包（不复用 `internal/webauthn/cbor.go`）。
2. **新增外部依赖评估**：
   - **XAES-256-GCM / A256GCM / AES-CBC-HMAC-AEAD**：零新依赖（Go 标准库 `crypto/aes`、`crypto/cipher`、`crypto/hmac`、`crypto/sha256`）。
   - **XChaCha20-Poly1305**：零新依赖（`golang.org/x/crypto/chacha20poly1305` 已在 `go.mod`）。
   - **CBOR 编解码**：建议在 Phase 1 引入 `github.com/fxamacker/cbor/v2`（纯 Go、严格 RFC 8949 + 确定性编码支持、`CipherBlobV1` struct tag 直接映射，比手写通用 CBOR struct 编解码器更安全）。
   - **ML-DSA-44**：将 `go.mod` 中已存在的间接依赖 `github.com/cloudflare/circl`（`circl/sign/mldsa/mldsa44`）提升为直接依赖（纯 Go、零 CGO、支持 FIPS 204 种子展开/签名/验签）。
3. **跨版本与向后兼容策略**：
   - `ExportUserKey()` / `UnlockWithUserKey()` 统一使用 `BitwardenLegacyKeyBytes`：V1 账号仍是 64 字节裸字节，已有用户的 `touchid.json` / `pin.json` / `generator-history.json` / `device-trust.json` 无需任何格式迁移。
   - **不实现主动 V1→V2 账户升级（`rotate-user-keys`）**：该操作不可逆且涉及全库条目/Send/设备/紧急访问重加密，初期交给官方 Web Vault 触发；vanguard 专注把“已存在 V2 账号的日常使用”和“新注册 V2 账号”做到无缺陷。
   - **后量子加密密钥对（ML-KEM-1024 + ECDH-P384，`-72000`）暂不纳入首期**：当前默认 V2 注册仍使用 RSA-2048，后续若遇到 `contentFormat == 1` (`CoseKey`) 的复合 KEM 公私钥，返回清晰的不支持提示。

---

## 4. 分阶段实施路线与验收标准

### Phase 0：安全护栏与明确报错（优先级最高，独立 PR）

- **范围**：
  - `WireCipher` 增加 `Data *string` 并实现 `isBlobCipher(w)`（解析 JSON 检查顶层 `"format_version"`）。
  - 在 `decryptCipher` 中遇到 blob-only 条目时，标记为只读（复用 `vault.Cipher.ReadOnly` 机制，参考未知条目类型设计），UI 显示清晰占位名与只读提示；`encryptCipher` 拒绝写回 blob-only 条目，避免 `delete(body, "data")` 造成静默数据丢失。
  - `internal/crypto` 识别 EncString Type `"7"` 并返回具名哨兵错误 `ErrUnsupportedV2Encryption`，避免登录/解锁误报“主密码错误”；新增 `en.json` / `zh-Hans.json` 对应文案。
- **验收**：单测覆盖 blob-only 条目只读拦截、`7.` 错误分类及传统含 `data` 镜像的 V1 条目不受影响；全套 lint/vet/test 通过。

### Phase 1：V2 账户完整登录、解锁、同步与解密（核心 PR）

- **范围**：
  - `internal/crypto`：
    - `SymmetricKey`（V1 `Aes256CbcHmac` + V2 `XAes256Gcm` / `XChaCha20Poly1305` / `Aes256Gcm`）、`KeyId`（含 RFC 9679 thumbprint 派生）、`BitwardenLegacyKeyBytes` 填充编解码。
    - `XAES-256-GCM`、`AES-256-CBC-HMAC-SHA256-AEAD`、无 tag `COSE_Encrypt0`（Type `7.`）编解码与加解密。
    - `ML-DSA-44` `COSE_Key` 解析与 `COSE_Sign1` 验签（`SignedPublicKey`、`SignedSecurityState`）。
    - `DataEnvelope` 解密（含 `SAFE_OBJECT_NAMESPACE` / `SAFE_CONTENT_NAMESPACE` 校验与 64B 去填充）。
  - `internal/bitwarden` & `internal/app`：
    - 登录/同步/持久化支持 `AccountKeys`、`userKeyId`、`containedKeyId` 与 V2 解锁验签。
    - 全仓库解除 `len(userKey) == 64` 限制（Session、Touch ID、PIN、生成器历史、SSO、设备登录、附件、Send）。
    - `wire_cipher.go` 实现 `SealedCipherBlob` + `CipherBlobV1`（全部 8 种条目类型 + Passkey + 自定义字段 + 密码历史）的读取解密；写回方面若尚未做 blob 写入则保持只读保护或同步在 Phase 2 开放。
- **验收**：
  - `internal/crypto` 必须通过从 `bitwarden/sdk-internal` 提取的全部官方冻结测试向量：
    - C2SP `XAES-256-GCM` 双分支向量
    - Type `7.` `AES-256-CBC-HMAC-AEAD` 向量
    - `SymmetricKeyEnvelope`（XAES-256-GCM & AES-CBC-HMAC）向量
    - `DataEnvelope`（AES-256-GCM & legacy XChaCha20-Poly1305）向量
    - `SealedCipherBlob` + 全部 8 种 `CipherBlobV1` 向量
    - `ML-DSA-44` `SigningKey` / `VerifyingKey` / `SignedObject` / `SignedSecurityState` 向量
  - 单元测试覆盖 V1 本地文件（`touchid.json`、`pin.json`、`generator-history.json`）向后兼容与 V2 新建/重开。

### Phase 2：V2 写入、Blob 编辑、V2 注册与双容器 e2e（完善 PR）

- **范围**：
  - `SealedCipherBlob` + `CipherBlobV1` 完整封装与写回（生成单次 `A256GCM` CEK、填充 CBOR、封装 `DataEnvelope`、设置 `cipher.key`、`data`、`encryptedByKeyId`、`encryptedFor`，置空旧结构化字段）。
  - 写入格式分流：原条目为 blob 或账户 `securityVersion >= 2` 的新建个人条目走 blob；V1 账号、组织 V1 条目与旧服（`1.30.5`）保持结构化字段。
  - V2 账号注册：当 `/api/config` 返回 `featureStates["pm-27278-v2-password-registration"] == true` 时，生成 `XAes256Gcm` UserKey + RSA-2048 + `ML-DSA-44` 签名键 + `SignedPublicKey` + `SignedSecurityState`（version 2），走新版 `masterPasswordAuthentication` / `masterPasswordUnlock` + `accountKeys` 完成注册。
  - V2 账号改密与改 KDF：继续复用现有 `authenticationData` / `unlockData`，并补齐 `containedKeyId`。
  - 端到端集成测试 `internal/bitwarden/remote_v2_test.go`：
    - 在 CI/本地针对开启 `EXPERIMENTAL_CLIENT_FEATURE_FLAGS=pm-27278-v2-password-registration` 的 `vaultwarden/server:1.38.0` 容器跑通：V2 注册 → 登录 → 同步 → Blob Cipher CRUD（8 种类型 + 附件 + 回收站/归档）→ 组织共享 → 改密/改 KDF → 离线快照恢复。
    - 同时确认普通 `1.38.0`（V1）与 `1.30.5` 矩阵零回归。

---

## 5. 已知边界与不做的事

- **不实现 V1→V2 密钥轮换升级（`POST /api/accounts/rotate-user-keys`）**：风险高且不可逆，保持只由官方客户端触发。
- **暂不实现复合后量子非对称加密（`ML-KEM-1024 + ECDH-P384`）**：Vaultwarden `1.38.0` 默认 V2 仍使用 RSA-2048；遇复合 KEM 时报错提示而不静默损坏。
- **不修改 `internal/biounlock` 原生 Swift 代码**：已核实 [Biounlock.swift](../../internal/biounlock/swift/Sources/Biounlock/Biounlock.swift) 按任意非空 `Data` 封包/解包。
- **不主动升级本地已有 V1 缓存/信封格式**：V1 账号保持原有 64 字节语义，确保版本升级无缝平滑。
