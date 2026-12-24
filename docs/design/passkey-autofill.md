# macOS Passkey AutoFill 接线设计（VANG-18 验收）

> 状态：阶段 A–C 已实现（阶段 D 等 Apple Developer 账号与证书）。
> 目标：把 `internal/passkey/autofill/macos` 的 Swift 包做成真正的 `PasskeyAutoFill.appex`，嵌进 `vanguard.app`，并让主应用通过 XPC 回答系统派发的 passkey 注册 / 断言请求。范围内的 Go 侧 WebAuthn 引擎、passkey 加密存储、保险库 UI 管理、`internal/passkey/autofill` 策略层和 `internal/app/passkey_autofill.go` 的 Environment 已实现，本设计只补「构建 / 嵌入 / XPC 接线」这三块。

## 1. 现状与缺口

| 项 | 现状 |
|---|---|
| Swift 包 | `internal/passkey/autofill/macos`，只有一个 library product，没有 app-extension target；用当前 swiftc 编译不过（6 个错误，见 §3.1） |
| appex 产物 | 无。仓库里没有 `.appex`，也没有构建脚本 |
| 嵌入配置 | `mygo.json` 没有 `macos.extensions` |
| XPC host | Go 侧没有任何 XPC 代码；`PasskeyAutoFillXPCListener` 只存在于 Swift 包里且从未被构造 |
| 签名 | 项目当前是 ad-hoc 签名（`mygo.json` 无 `macos.signingIdentity`），无 Apple Developer 账号 / 证书 / provisioning profile |

MyGo v1.0.0-beta.15 已支持 `macos.extensions`：构建时把预构建的 `.appex` 拷进 `Contents/PlugIns`、校验其 bundle id 以 app id 加点开头、先按扩展自带 entitlements 签名再用 app 身份签 app 本身（`cmd/mygo/macos_extensions.go`、`resources.go:nestedCodesignArgs`）。`mygo dev` 按设计不嵌入 extensions。

## 2. 目标与非目标

**目标**
- 一条命令产出已签名的 `PasskeyAutoFill.appex`，本地和 CI 共用。
- `go tool mygo build -platform darwin/arm64` / `darwin/amd64` / `darwin/universal` 产出的 `.app` 含 `Contents/PlugIns/PasskeyAutoFill.appex`。
- 主应用启动并运行 XPC Mach service `com.ryuyb.vanguard.passkey-autofill`，把 `listIdentities` / `register` / `assert` 转发到 `autofill.Service`。
- 扩展经 XPC 向主应用请求时，主应用只接受已签名扩展的连接。
- 锁定且未授权的会话、错误依赖方拿不到断言（由既有 `autofill.Service` 策略保证，本设计只保证接线不绕过它）。

**非目标**
- 不做 iOS 端；不做密码（非 passkey）自动填充。
- 不引入 CGO 或新的 Go 依赖（沿用 MyGo native module 机制，像 `internal/biounlock`、`internal/autopaste`）。
- 不处理 Apple Developer 证书申请本身；没有证书时「系统设置里启用 Vanguard」这一项无法完成，留作手工验收项（§7）。

## 3. 详细设计

### 3.1 先修 Swift 包

当前 `swift build --package-path internal/passkey/autofill/macos` 失败：

| 位置 | 错误 | 修法 |
|---|---|---|
| `Models.swift:26-37` | `ASExtensionError(...)` 不能当 `NSError` 返回 | `asExtensionError` 返回 `NSError(domain: ASExtensionErrorDomain, code: ...)`，按 `ASExtensionError.Code` 映射 |
| `CredentialProviderViewController.swift:34` | `allowedCredentials` 是 `[Data]`，不是带 `.credentialID` 的对象 | 直接用 `[Data]` |
| 同文件 `:100` | `catch` 里 `cancel(.failed)` 的类型推导失败 | 显式 `cancel(PasskeyAutoFillError.failed)` |
| 同文件 `:148` | `excludedCredentials` 仅 macOS 15+ | 用 `if #available(macOS 15.0, *)` 取，否则空数组 |
| 同文件 `:154` | `completeRegistrationRequest` 是 async，缺 `await` | 加 `await`；`completeAssertionRequest` 同样核对 |

同时把 `Package.swift` 的 `platforms` 与 Info.plist 的最低版本对齐（macOS 14）。

### 3.2 appex 构建脚本

新增 `scripts/build-autofill-extension.sh`（POSIX sh，兼容本地 CLT 与 CI 的 Xcode）：

1. **编译**：`swiftc -O -whole-module-optimization` 把 `internal/passkey/autofill/macos/Sources/PasskeyAutoFill/*.swift` 编成可执行文件，目标 `arm64-apple-macos14.0` 与 `x86_64-apple-macos14.0` 各一份，`lipo -create` 成通用二进制。入口是 `NSExtensionMain`（在 `@main` 不可用的 extension 里用 `@_silgen_name("NSExtensionMain")` 调用；已在 CLT 下用 PoC 验证可链接）。**保留通用二进制**：`mygo build -platform darwin/arm64,darwin/amd64` 一次加载配置、两个 app 包共用同一份 `macos.extensions`，不能按架构分别提供 appex；通用二进制的体积开销约 30KB（PoC：arm64 54KB + x86_64 21KB → 合并 87KB），换掉分架构构建的时序复杂度很划算。
   - 也可以把 Swift 包改成含 executable target，用 `swift build` 出二进制；两种都只依赖 swiftc/SwiftPM，不依赖 xcodebuild（当前机器只有 CLT）。
2. **拼 bundle**：`PasskeyAutoFill.appex/Contents/{Info.plist,MacOS/PasskeyAutoFill,_CodeSignature}`。
   - `Info.plist` 在现有 `internal/passkey/autofill/macos/Info.plist` 基础上补 `CFBundleIdentifier=com.ryuyb.vanguard.passkey-autofill`、`CFBundleExecutable=PasskeyAutoFill`、`CFBundlePackageType=XPC!`、`CFBundleShortVersionString` / `CFBundleVersion`（取自 `mygo.json`）、`LSMinimumSystemVersion=14.0`、`CFBundleSupportedPlatforms=[MacOSX]`。
3. **签名**：`codesign --force --sign "${MACOS_SIGNING_IDENTITY:--}" --entitlements internal/passkey/autofill/macos/PasskeyAutoFill.entitlements PasskeyAutoFill.appex`。无证书用 ad-hoc（`-`），有证书时用 `$MACOS_SIGNING_IDENTITY`（§6）。
4. **输出**：`build/PasskeyAutoFill.appex`（放进已被 `.gitignore` 排除的 `build/`，不进仓库）。

### 3.3 mygo.json 嵌入

```json
"macos": {
  "extensions": [{ "path": "build/PasskeyAutoFill.appex" }]
}
```

路径相对仓库根（mygo config 的 `c.path`）。配置存在时 `mygo build` 若找不到 appex 会直接失败——因此 CI release job 和本地 build 命令都先跑构建脚本，或在文档/脚本里封装成 `scripts/build-macos.sh`（顺序：build-autofill-extension → `go tool mygo build`）。

`mygo dev` 不带 extensions，本地要测嵌入必须用 `mygo build` 的产物。

### 3.4 XPC host：MyGo native module

新增 native module（建议 `internal/passkey/autofill/xpc` 或并入 `internal/passkey/autofill` 的 `native.go`，单独包更干净，避免 Go 包循环依赖）：Go 声明 `//mygo:native` 接口，Swift 在 `swift/` 下实现，由 `mygo generate` 产出胶水代码。

Go 侧合同（示意）：

```go
// Host runs the AutoFill XPC listener in the main app.
//
//mygo:native
type Host interface {
    // Start listens on the Mach service and forwards each request to handle.
    // handle returns the JSON-encoded response, or an error code string
    // from autofill.SystemErrorCode on failure.
    Start(handle func(op string, payload []byte) ([]byte, string)) error
    Stop() error
}
```

- Swift 侧 `NativeHost`：`NSXPCListener(machServiceName: "com.ryuyb.vanguard.passkey-autofill")`，沿用 `XPCLink.swift` 的 `PasskeyAutoFillXPCListener`（`setCodeSigningRequirement`、`exportedInterface`、`exportedObject`）。handler 回调是「带结果的回调」：在调用线程同步等待 Go 的返回。XPC 请求线程不是主线程，所以可以在那里阻塞等待 Touch ID 授权完成。
- 注意 `PasskeyAutoFillXPCListener` 的 `respond` 现在用 `Task { try await handler(...) }`，需要改为把 `Data`/`NSError` 结果交回 Go 回调（native module 回调带返回值时同步等待；实现方须在非主线程调用）。若回调机制同步等待会阻塞 XPC 队列，改为每个请求 `DispatchQueue.global` 上调用。
- Go 侧 handler：构建 `autofill.NewService(a.passkeyAutoFillEnv())`（已有，`internal/app/passkey_autofill.go`），按 `op` 反序列化 JSON → 调 `Service.ListCandidates/Register/Assert`（`listIdentities` 用 `ListCandidates`，`assert` 用 `Assert`，错误码用 `autofill.SystemErrorCode(err)`）→ 序列化响应。
- JSON 合同直接复用 Swift 侧 `PasskeyIdentity` / `PasskeyRegistrationRequest` / `PasskeyAssertionRequest` 等结构（`Models.swift` 字段名与 Go 结构体一一对应，需核对字段名 camelCase 与 bytes 的 base64 编码——Swift `JSONEncoder` 默认编码 `Data` 为 base64，Go `[]byte` 的 `encoding/json` 同样 base64，可直接对接）。
- **线程**：`ensureAuthorized` 会调用 `Authorize`（Touch ID），Go 侧在调用期间阻塞；`unlockLocked` 会改 UI 信号，必须经 `a.post` 回窗口线程（现有 `passkey_autofill.go` 注释已假设调用在窗口线程；走 XPC 后调用在 XPC 线程，需在 `Authorize`/`unlockLocked` 涉及 signal 写入的路径改用 `a.post` 或在 Go handler 里整体 `mygo.RunOnMain` 只做 UI 写入、Touch ID 放后台）。具体：`Service` 方法本身不应在窗口线程被阻塞整个 Touch ID 时长；建议 `handle` 在 XPC 线程执行，内部把 `a.activeSlot()`/signal 读取加锁或用 `mygo.RunOnMain` 同步取快照。
- 启动/停止：`a.ready()` 里 `Start`，`OnWillQuit` 里 `Stop`（对照 `startSSHAgent`/`stopSSHAgent` 的挂点）；platform 非 darwin 时 native 构造返回 `errors.ErrUnsupported`，跳过。

### 3.5 签名与 XPC 校验

`PasskeyAutoFillXPCListener.defaultCodeSigningRequirement` 现在是：

```
anchor apple generic and identifier "com.ryuyb.vanguard.passkey-autofill"
```

- **有 Developer ID / Apple 开发者证书时**：保留该 requirement（或换成含 team id 的版本），由 Apple 锚点校验。
- **ad-hoc（当前无证书阶段）**：`anchor apple generic` 一定失败，扩展连不上主应用。本地自测改为按扩展的 designated requirement 校验：对 ad-hoc 签名，`codesign -d -r - PasskeyAutoFill.appex` 得到 `identifier "com.ryuyb.vanguard.passkey-autofill" and anchor apple generic ...`（adhoc 的 requirement 是 cdhash 形式）。实现上让 `defaultCodeSigningRequirement` 在 ad-hoc 构建时改用 `identifier "..." and cdhash H"..."`（构建时把产物的 cdhash 写进主应用 Info.plist 或编译期常量），或退化为 `identifier "..."`。**只在 ad-hoc 构建里放宽**，正式构建保持严格校验。
- 另外，`com.apple.developer.authentication-services.autofill-credential-provider` 是受限 entitlement，需要 provisioning profile 才被系统接受。无证书时 appex 可以构建、嵌入、签名（ad-hoc），但系统设置里不会出现 Vanguard 的开关——这是预期，属 §7 手工验收的阻塞项。
- 主应用本身也需要该 entitlement 才能被系统当作 AutoFill provider 的宿主？按 Bitwarden 实测：主 app 和扩展都带 `autofill-credential-provider` + `application-groups`。本地 ad-hoc 阶段把 `macos.entitlements` 加上（即便无 profile 不生效，也给后续铺路）。

### 3.6 可选：ASCredentialIdentityStore

在 macOS 14.4+，主应用可用 `ASCredentialIdentityStore.shared.replaceCredentialIdentities` 发布 `ASPasskeyCredentialIdentity`，让系统 picker 直接列出 passkey（需在解锁时、passkey 增删改时刷新；锁定/登出时清空或保留公开元数据——身份不含私钥，可保留）。列为后续项，不阻塞 VANG-18 验收。

### 3.7 CI

- `release.yml` 的 macOS matrix job：在 `go tool mygo build` 之前加一步 `scripts/build-autofill-extension.sh`（runner 是 `macos-latest`，自带 Xcode 与 swiftc）。无签名证书时脚本用 ad-hoc；有证书后从 secrets 读 `MACOS_SIGNING_IDENTITY` / `MACOS_CERTIFICATE` 等。
- 普通 `ci.yml`（ubuntu）不变；可加一个 macOS lint job 跑 `swift build --package-path internal/passkey/autofill/macos` 与 `swift test` 防止 Swift 包再次编译不过。成本是新增 macOS runner，可选。

## 4. 代码结构变化一览

| 文件 | 动作 |
|---|---|
| `internal/passkey/autofill/macos/Sources/.../*.swift` | 修 6 个编译错误；补 `NSExtensionMain` 入口 |
| `internal/passkey/autofill/macos/Info.plist` | 补 bundle 元数据 |
| `scripts/build-autofill-extension.sh` | 新增：编 + 拼 + 签 appex |
| `mygo.json` | 加 `macos.extensions` |
| `internal/passkey/autofill/xpc/*.go` + `swift/` | 新增 native module：XPC listener |
| `internal/app/passkey_autofill.go` | 加桥接 handler（JSON 编解码 + 调 Service）与线程处理 |
| `internal/app/window.go` | `ready()` 启动 listener，quit 时停止 |
| `.github/workflows/release.yml` | macOS job 加 appex 构建步 |

## 5. 测试

- **Swift**：`swift test --package-path internal/passkey/autofill/macos` 通过（现有测试已覆盖策略与错误映射，修编译错误后应能跑）。
- **Go**：新增 `internal/app/passkey_autofill_host_test.go`，对 JSON handler 做纯 Go 单测（listIdentities / register / assert 往返、错误码映射、锁定态 `userInteractionRequired`），不依赖 XPC 进程。
- **XPC 集成（无界面）**：macOS 上启动主应用 listener（或 test host），用 `NSXPCConnection` 连 Mach service，用 `autofill.Service` 的真实环境验证：注册、发现式登录、错误依赖方、锁定且未授权会话拒绝。可作为 `go test -tags e2e` 或独立脚本，由人工在 macOS 跑。
- **手工验收**（需要证书）：`mygo build` 产物含 `Contents/PlugIns/PasskeyAutoFill.appex` 且 `codesign --verify --deep --strict` 通过；系统设置里可启用 Vanguard；Safari 能列举并用 passkey 登录。

## 6. 分阶段

1. **阶段 A（无证书也能做）**：修 Swift 包 → 构建脚本产出 appex → `mygo.json` 嵌入 → 验证 `.app` 内含 appex 且签名有效。
2. **阶段 B**：native module XPC host + Go handler + 启动/停止挂点 + 单元测试。
3. **阶段 C**：XPC 集成测试；ad-hoc 签名下按 cdhash/identifier 校验的本地方案。
4. **阶段 D（等证书）**：正式 provisioning + Developer ID 签名；`ASCredentialIdentityStore`；手工验收。

## 7. 待用户确认 / 风险

- **证书**：当前无 Apple Developer 账号。阶段 A–C 不受阻；「系统设置里启用 Vanguard」需证书，属阶段 D。
- **线程模型**：XPC 线程上调用 `Authorize` 时涉及 UI 信号写入，需在实现时把 `passkey_autofill.go` 里的 `a.post` 路径核对一遍（现有代码假设窗口线程）。
- **appex 入口**：Xcode 的 App Extension target 由链接器自动加 `-e _NSExtensionMain`；手写 swiftc 用 `@_silgen_name` 已验证可行，但需在真机 bundle 里实测系统能加载（阶段 A 后用 `pluginkit -a` / `pluginkit -m` 观察注册情况）。
