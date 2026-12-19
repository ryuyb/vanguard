# vanguard 自动更新 + GitHub Actions 发布方案

> 依据（mygo 1.0.0-beta.14 文档）：
> - <https://mygo.run/zh/docs/updates>
> - <https://mygo.run/zh/docs/github-actions>
>
> 标注「文档依据」处均指上述两页；实现细节（如 `-upload` 的 `--clobber`、`MaxArchiveSize`）对照了本机 `go.mod` 锁定的 mygo v1.0.0-beta.14 源码。

## 1. 文档要点提取

### 1.1 自动更新（updates）

| 项 | 内容 |
|---|---|
| 密钥生成 | `mygo keygen` 生成 `mygo-update.key`（私钥）+ `mygo-update.pub`（公钥），默认写到 mygo 配置目录的 `mygo/update-keys`，`-o` 可改目录 |
| 私钥保管 | 私钥**不能进仓库**，放密码管理器 + CI secret；丢了 = 已安装应用永远无法更新；泄露 = 任何人都能给你的用户推代码 |
| 配置 | `updates.publicKey`（`.pub` 内容）必填；`updates.github: "owner/name"` 或 `updates.url: "https://…"` 二选一必填 |
| GitHub 通道 | 公开仓库的 Release 存更新；tag 为 `v1.2.0` 等；应用读最新 Release 的清单（`releases/latest/download/`） |
| tagPrefix | 同仓库发多产品时用独立前缀（如 `desktop-v`），应用/`install.sh`/增量构建按前缀找最新**正式** Release，跳过 draft 与 prerelease；每次检查 1 个 API 请求，受限 **60 次/小时/IP** |
| 自定义 URL | `updates.url` 为目录的 HTTPS 地址；`updates.s3` 可让 `-upload` 直传 S3/R2（`bucket`、`prefix`、`region`、`endpoint`、`pathStyle`；凭据 `AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY`/`AWS_SESSION_TOKEN`） |
| 签名私钥传入 | 环境变量 `MYGO_UPDATER_PRIVATE_KEY`（优先）或 `updates.privateKey` 文件路径（可 `~/` 开头） |
| 构建产物 | 安装包 + 归档 `<slug>-<version>-<target>.tar.gz` + 增量 `<slug>-<from>-to-<to>-<target>.delta` + 每平台清单 `update-<target>.json`（版本、发布说明、日期、归档/增量的 url/size/signature） |
| 无密钥时 | 不写更新文件（Linux 归档例外，`install.sh` 要用）；`-upload` 需要密钥，缺密钥时**构建前就停** |
| 发布说明 | 取自 `CHANGELOG.md`（`updates.changelog` 可改）中 `## 1.2.0` 或 `## [1.2.0] - 2026-09-19` 章节；文件存在则必须包含该版本章节，否则构建失败 |
| `-upload` 到 GitHub | 上传到该版本的**草稿** Release（`gh` CLI，`GH_TOKEN`/`GITHUB_TOKEN`）；正式发布后应用才看到；有 tagPrefix 时需 `--latest=false` |
| 预发布 | 标为 prerelease 的 GitHub Release 不会成为 latest，应用默认跳过；beta 通道调用 `mygo.Updater.SetPrereleases(true)`（仅本次运行有效，需应用自己持久化并在启动时恢复）；关闭预发布不会降级；预发布应用下载的是**完整归档**（增量只基于正式版）；`url` 通道不受此开关影响 |
| 增量更新 | 构建时读取已发布的该平台清单，下载最近 `updates.deltas`（默认 3，0 关闭）个版本的归档并验签，按文件做 copy / bsdiff patch / 全量包含；macOS 的 `Contents/CodeResources`（公证票据）总是全量；增量不小于归档则省略；无法下载（如首个版本）则不生成 |
| 增量续命 | 最新 GitHub Release 没有当前平台清单时，按 tagPrefix 往回找（跳过 draft/prerelease），平台分开发布也能保留增量历史 |
| 应用端安装 | 下载并验签 → 以已安装文件为底生成新版本 → 逐文件校验大小和 SHA-256 → 任一步失败**自动退回完整归档**；macOS 退出后替换 app 包；Linux/Windows 按 `.mygo-files` 替换并清理旧文件 |
| 更新窗口 | `github.com/egoist/mygo/plugins/updater`，`mygo.Use(updater.Plugin)`；后台检查（默认每天）、发布说明、安装/跳过/稍后；菜单项 `updater.MenuItem()`（"Check for Updates…"）；偏好存 `updater.json` |
| 自建 UI | `mygo.Updater.Enabled()`、`Check(ctx)` → `Update{Version, Notes, Date}`、`Install(ctx, progress)`、`mygo.App.Relaunch()`；开发构建返回 `ErrUpdatesDisabled` |
| 其他 API | `SetHTTPClient`（公司代理/自签 CA）、`SetSource`（自定义更新服务/带凭据的接口），签名校验不受影响 |
| 网络与安全限制 | 仅 HTTPS（环回除外）、只跟随 HTTPS 重定向且最多 10 次；走系统代理或 `HTTPS_PROXY`；归档只解到应用目录内、最大 8 GB；清单最大 1 MiB；归档上限 1 GiB（源码 `MaxArchiveSize`） |
| 可更新位置 | macOS：`/Applications` 或 `~/Applications` 的 app 包；Windows：`%LOCALAPPDATA%\Programs` 当前用户安装；Linux：`~/.local/xxx.app` 或解压的构建目录；包管理器安装的（如 `/opt` 的 deb）`Enabled()==false` |

### 1.2 GitHub Actions 发布

| 项 | 内容 |
|---|---|
| 触发 | `on: push: tags: ["v*"]`（带前缀则 `["desktop-v*"]`） |
| 权限 | `permissions: contents: write`（创建草稿、上传资产） |
| 首 job | 先建草稿 Release（`gh release create "$GITHUB_REF_NAME" --draft --verify-tag …`，已存在则跳过），这样所有矩阵构建都往同一个草稿上传，重跑不会各建各的 |
| 矩阵 | macOS 必须 `macos-latest`（签名/公证/dmg 需要 macOS）；Windows 与 Linux 都可用 `ubuntu-latest`（无 cgo；Windows 安装包需 `nsis`，签名需 `osslsigncode`）；`fail-fast: false` 让单平台失败不拖垮其它平台；重跑失败 job 只重建该平台并覆盖同一草稿的文件 |
| 原生 UI 项目 | 无 Bun/前端：省略 `setup-bun`、`bun install`，用 `go tool mygo build -platform "…" -upload`；版本检查读 `jq -r .version mygo.json` |
| 版本一致 | 标签必须等于 `v` + 配置版本，否则会用另一个版本号发布；应在建草稿之前检查，不一致就什么都不建 |
| Secret（更新签名） | `gh secret set MYGO_UPDATER_PRIVATE_KEY < path/to/mygo-update.key` |
| macOS 签名/公证 | secrets：`MACOS_CERTIFICATE`（base64 `.p12`）、`MACOS_CERTIFICATE_PASSWORD`、`APPLE_ID`、`APPLE_TEAM_ID`、`APPLE_APP_PASSWORD`（App 专用密码）；临时 keychain + `notarytool store-credentials notary`；配置 `macos.signingIdentity` 与 `macos.notarize: { keychainProfile: "notary", keychain: process.env.NOTARY_KEYCHAIN }` |
| Windows 签名 | secrets：`WINDOWS_CERTIFICATE`（base64 `.pfx`）、`WINDOWS_CERTIFICATE_PASSWORD`；配置 `windows.certificate: process.env.WINDOWS_CERTIFICATE_FILE`；Linux runner 装 `nsis osslsigncode`；`hardware token/Azure` 用 `windows.signCommand` 时改 `windows-latest`（自带 `signtool`） |
| NSIS 缓存 | `actions/cache` 缓存 `~\AppData\Local\mygo\nsis-*`，key 用 `hashFiles('go.sum')`（原生 UI） |
| 发布 | 可选 `publish` job `needs: build`：`gh release edit "$GITHUB_REF_NAME" --draft=false`；预发布标签加 `--prerelease`；带 tagPrefix 加 `--latest=false` |
| 未签名构建 | macOS ad hoc 签名在其他 Mac 会被 Gatekeeper 拦；Windows 未签名会触发 SmartScreen |
| S3 通道 | 无草稿 job、无 `needs`，各平台上传即发布；不需要 `contents: write` |
| 无 updates 配置 | 不加 `-upload`，用 `actions/upload-artifact` 保留安装包做构建检查 |

## 2. 总体方案（针对 vanguard）

### 2.1 选型

- **通道**：GitHub Releases（`updates.github`），要求仓库 **public**。vanguard 是单一产品，tag 用默认前缀 `v`。
- **签名算法**：Ed25519（`mygo keygen` 默认）。可选后量子双签（`updates.publicKeys: ml-dsa-65`），但会加大清单；v1 先只用 Ed25519。
- **增量**：保持默认 `deltas: 3`。构建时必须能访问并按 tag 前缀查到已发布 Release（需要 `GH_TOKEN`，文档说 `mygo build` 优先用环境里的 `GH_TOKEN`/`GITHUB_TOKEN`）。
- **平台**：
  - `darwin/arm64` + `darwin/amd64`（或 `darwin/universal`）
  - `windows/amd64`（可选 `windows/arm64`）
  - `linux/amd64`（可选 `linux/arm64`）
  - 注：`internal/biounlock` 的 Swift 实现仅 macOS，其它平台由 mygo native 按平台跳过；`GOOS=windows/linux go build ./...` 已验证通过。
- **签名起步**：先 ad hoc 签名 + 未签名 Windows（可跑通全链路，用户首次手动绕过 Gatekeeper/SmartScreen），再补 Apple Developer ID 公证与 Windows 证书。
- **发布方式**：先手动审草稿再点发布（默认）。待稳定后可把 `publish` job 打开自动发布；预发布用它跑 beta 通道。

### 2.2 一次性初始化（本地，不进 CI）

```sh
# 1) 建公开仓库并关联（当前无 remote）
gh repo create <OWNER>/vanguard --public --source=. --remote=origin --push

# 2) 生成更新签名密钥对（默认写到 mygo 配置目录的 mygo/update-keys）
go tool mygo keygen
# 输出：~/Library/Application Support/mygo/update-keys/mygo-update.{key,pub}

# 3) 公钥写进 mygo.json 的 updates.publicKey；私钥备份到密码管理器
cat ~/Library/Application\ Support/mygo/update-keys/mygo-update.pub

# 4) 私钥进 GitHub 仓库 secret
gh secret set MYGO_UPDATER_PRIVATE_KEY < ~/Library/Application\ Support/mygo/update-keys/mygo-update.key

# 5) 首次发布
git tag v0.1.0 && git push origin v0.1.0
```

密钥备份是硬约束：私钥丢失无法补救（公钥编进已装应用，无法远程换钥）；要轮换只能发新版内置新公钥，旧版用户仍只认旧钥。建议把 `mygo-update.key` 存两份离线备份（如 1Password + 加密 U 盘）。

### 2.3 `mygo.json` 配置

```json
{
  "name": "vanguard",
  "identifier": "com.example.vanguard",
  "version": "0.1.0",
  "out": "build",
  "i18n": { "dir": "locales", "source": "en" },
  "ios": { "minimumSystemVersion": "17.0" },
  "android": { "minSdk": 26 },
  "updates": {
    "publicKey": "<mygo-update.pub 的内容>",
    "github": "<OWNER>/vanguard",
    "deltas": 3,
    "changelog": "CHANGELOG.md"
  },
  "macos": {
    "signingIdentity": "-"
  }
}
```

补签名时改为（文档依据：GitHub Actions → 给 macOS 应用签名和公证 / 给 Windows 应用签名）：

```json
"macos": {
  "signingIdentity": "Developer ID Application: Your Name (TEAMID)",
  "notarize": { "keychainProfile": "notary", "keychain": "${NOTARY_KEYCHAIN}" }
}
```

> `mygo.json` 是纯 JSON，不支持 `${ENV}` 插值；需要读环境变量时改用 `mygo.config.ts`（`macos.notarize.keychain: process.env.NOTARY_KEYCHAIN`，`windows.certificate: process.env.WINDOWS_CERTIFICATE_FILE`）。两文件只能留一个。

### 2.4 `CHANGELOG.md`（必须）

文档：文件存在时，构建要求有对应版本章节。首个版本：

```markdown
# Changelog

## [0.1.0] - 2026-12-19

- Initial release.
```

每次发版追加 `## [x.y.z] - YYYY-MM-DD`，该段即更新窗口里显示的发布说明，也会写进 `update-*.json` 的 `notes`（历史版本会作为 `changelog` 截断到 64 KiB 内）。

### 2.5 版本管理

- **单一事实来源**：`mygo.json` 的 `version`；tag = `v` + version。
- **语义化版本**：`MAJOR.MINOR.PATCH`；预发布 `1.3.0-beta.1`（文档按 semver 比较：`beta.2 < beta.10 < 1.3.0`），tag 同 `v1.3.0-beta.1`。
- **改动流程**：改 `mygo.json` version → 写 `CHANGELOG.md` 对应章节 → 提交 → `git tag vX.Y.Z && git push origin vX.Y.Z` → CI 跑完 → 审草稿 → 发布。
- **风险点**：`internal/app/window.go` 里 `const appVersion = "0.1.0"` 是硬编码，会与 `mygo.json` 版本漂移（About/偏好页显示用它）。建议：
  - 换成构建期注入的变量（如 `var appVersion = "dev"`，`-ldflags "-X vanguard/internal/app.appVersion=$(jq -r .version mygo.json)"`），或
  - 加一个单测读 `../../mygo.json` 断言二者相等，CI 里 `go test ./...` 就会拦住。

### 2.6 Workflow 设计（`.github/workflows/release.yml`）

Jobs：

1. **`verify`**（也可以并进 `draft-release`）：checkout + 版本一致性检查 + `go vet` / `go test ./...` / `go tool mygo i18n check`（可选质量门）。
2. **`draft-release`**：`verify` 通过后建草稿（已存在则跳过）。
3. **`build`**（matrix，`needs: draft-release`，`fail-fast: false`）：
   - macOS：`macos-latest`，`darwin/arm64,darwin/amd64`
   - Windows：`ubuntu-latest`，`windows/amd64`
   - Linux：`ubuntu-latest`，`linux/amd64`
   - 原生 UI：`actions/checkout@v7` → `actions/setup-go@v7 (go-version-file: go.mod)` → `go tool mygo build -platform "${{ matrix.platform }}" -upload`
   - env：`GH_TOKEN: ${{ github.token }}`、`MYGO_UPDATER_PRIVATE_KEY: ${{ secrets.MYGO_UPDATER_PRIVATE_KEY }}`（矩阵里 Windows 行额外 `MYGO_WINDOWS_CERTIFICATE_PASSWORD`，macOS 行额外导入证书步骤）。
4. **`publish`**（`needs: build`，可选手动开关）：`gh release edit … --draft=false`，预发布标签加 `--prerelease`。
5. **`release-check`**（`needs: publish` 或手动）：`curl` 拉 `releases/latest/download/update-<target>.json`，确认 `version` 等于标签并三个平台清单齐全。

另有独立的 `ci.yml`（push/PR）：`go vet ./...`、`go test ./...`、`go tool mygo i18n check`，不碰密钥。

### 2.7 产物校验

| 层 | 手段 |
|---|---|
| 构建前 | 标签 = `v`+`mygo.json.version`；`CHANGELOG.md` 含该章节（否则 `mygo build` 自己会失败） |
| 构建产物 | `SHA256SUMS`（`mygo build` 自动生成并随 `-upload` 上传；`sha256sum -c --ignore-missing SHA256SUMS`）；清单内每个归档/增量有 Ed25519 签名、`size`；增量逐文件 SHA-256 |
| CI 后 | `release-check` job 用 `curl -fsSL https://github.com/<OWNER>/vanguard/releases/latest/download/update-darwin-arm64.json` 检查 `version` 与预期一致、三个平台 `update-*.json` 都在 |
| 安装时 | 应用用编进二进制的 `publicKey` 验签，验不过拒绝安装；增量应用失败自动改用完整归档 |
| 发布前人工 | 下载 dmg / exe / tar.gz 在干净机器上装一次（macOS 关 Gatekeeper 前先看 `spctl -a -vv vanguard.app`；Linux 用 `install.sh`） |

### 2.8 回滚策略

mygo 更新器只装**更高**版本（不会降级），所以"回滚"分两种：

1. **坏版本还没点发布**：草稿阶段发现即丢弃 —— `gh release delete v0.2.0 --yes --cleanup-tag`，或在 Actions 里不跑 `publish`。
2. **已发布的坏版本**：
   - **止血（阻止还没更新的用户）**：`gh release edit v0.2.0 --draft=true`（或 `--prerelease`），该 Release 不再算 latest，应用检查回到上一个正式版。或直接 `gh release delete v0.2.0 --yes --cleanup-tag`。
   - **已升级用户**：只能**回退提交 + 发更高补丁版**（如 `0.2.1`，内容 = 0.2.0 的回滚），tag `v0.2.1`，走正常流水线。
   - 别对已发布 Release 覆盖同名资产（资产内容变了但版本号没变，增量基线和缓存会错乱）；要修就升版本号，草稿阶段重跑 job 的 `--clobber` 没问题。
3. **风险控制**：重大改动先打预发布 tag `v0.3.0-beta.1`（`--prerelease`），beta 用户通过 `SetPrereleases(true)` 先验证，再发 `v0.3.0`。
4. **密钥泄露应急**：立刻在仓库撤销 secret、生成新密钥对、把新公钥写进 `mygo.json` 发一版（旧版用户需手动下载安装）；文档说明 Ed25519 单密钥无法远程吊销，所以私钥隔离（密码管理器 + 不进仓库）是第一道防线。

> 注意：删除/下架旧 Release 会让后续增量构建找不到它们的归档，`mygo build` 会跳过生成增量（有提示）——不是错误，但会退化成全量下载；同时保留 3 个正式版的 Release 即可。

### 2.9 Secrets 与权限清单

| 名称 | 必需 | 用途 |
|---|---|---|
| `MYGO_UPDATER_PRIVATE_KEY` | 是 | 给清单/归档/增量签名（`mygo keygen` 私钥内容） |
| `GITHUB_TOKEN`（`github.token`，非 secret） | 是 | 建草稿、上传资产、查旧 Release 做增量 |
| `MACOS_CERTIFICATE` / `MACOS_CERTIFICATE_PASSWORD` | 否（正式分发 macOS 建议） | Developer ID 证书 `.p12` base64 + 密码 |
| `APPLE_ID` / `APPLE_TEAM_ID` / `APPLE_APP_PASSWORD` | 否（同上） | notarytool 公证；也可换 App Store Connect API key |
| `WINDOWS_CERTIFICATE` / `WINDOWS_CERTIFICATE_PASSWORD` | 否（正式分发 Windows 建议） | `.pfx` base64 + 密码（`osslsigncode`/`signtool`） |

Workflow 权限：顶层 `permissions: contents: read`，在 `draft-release`、`build`、`publish` 上 `contents: write`（最小权限）。触发仅 `push: tags`，fork PR 拿不到 secrets；如需再加保护，给 `publish` job 绑定 GitHub Environment + required reviewers。

### 2.10 应用内接入更新 UI（可选，非发布链路必需）

原生 UI 项目无前端，两行就够（文档依据：自动更新 → 更新窗口）：

```go
// internal/app/window.go 的 Run() 里，mygo.App.Run() 之前：
mygo.Use(updater.Plugin)

// 托盘菜单（setUpMenu）里加一项：
updater.MenuItem() // "Check for Updates…"
```

插件为英文/中文等 15 种语言，`updater.Plugin` 默认每天后台检查一次、启动后不久首检；`mygo dev`/开发构建 `Enabled()==false`，不会检查。

## 3. 关键示例

### 3.1 `.github/workflows/release.yml`（完整可落地版）

```yaml
name: Release

on:
  push:
    tags: ["v*"]

permissions:
  contents: read

jobs:
  verify:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version-file: go.mod
      - name: Check tag matches mygo.json version
        run: |
          expected="v$(jq -r .version mygo.json)"
          test "$GITHUB_REF_NAME" = "$expected" || {
            echo "tag $GITHUB_REF_NAME != mygo.json version $expected" >&2
            exit 1
          }
      - name: Vet and test
        run: |
          go tool mygo vet
          go vet ./...
          go test ./...
          go tool mygo i18n check

  draft-release:
    needs: verify
    runs-on: ubuntu-latest
    permissions:
      contents: write
    steps:
      - name: Create the draft release
        env:
          GH_TOKEN: ${{ github.token }}
        run: |
          if ! gh release view "$GITHUB_REF_NAME" --repo "$GITHUB_REPOSITORY" > /dev/null 2>&1; then
            gh release create "$GITHUB_REF_NAME" --repo "$GITHUB_REPOSITORY" \
              --draft --verify-tag --title "$GITHUB_REF_NAME" --generate-notes
          fi

  build:
    needs: draft-release
    name: ${{ matrix.name }}
    runs-on: ${{ matrix.os }}
    permissions:
      contents: write
    strategy:
      fail-fast: false
      matrix:
        include:
          - { name: macOS,   os: macos-latest, platform: "darwin/arm64,darwin/amd64" }
          - { name: Windows, os: ubuntu-latest, platform: "windows/amd64" }
          - { name: Linux,   os: ubuntu-latest, platform: "linux/amd64" }
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version-file: go.mod
      - name: Install NSIS, for the Windows installers
        if: matrix.name == 'Windows'
        run: sudo apt-get update && sudo apt-get install -y nsis
      - name: Cache NSIS
        if: runner.os == 'Windows'
        uses: actions/cache@v6
        with:
          path: ~\AppData\Local\mygo\nsis-*
          key: nsis-${{ hashFiles('go.sum') }}
      # —— 以下两个步骤启用 macOS 公证后再打开 ——
      # - name: Import the certificate and the notary credentials
      #   if: runner.os == 'macOS'
      #   env:
      #     MACOS_CERTIFICATE: ${{ secrets.MACOS_CERTIFICATE }}
      #     MACOS_CERTIFICATE_PASSWORD: ${{ secrets.MACOS_CERTIFICATE_PASSWORD }}
      #     APPLE_ID: ${{ secrets.APPLE_ID }}
      #     APPLE_TEAM_ID: ${{ secrets.APPLE_TEAM_ID }}
      #     APPLE_APP_PASSWORD: ${{ secrets.APPLE_APP_PASSWORD }}
      #   run: |
      #     keychain="$RUNNER_TEMP/signing.keychain-db"
      #     password="$(openssl rand -base64 24)"
      #     security create-keychain -p "$password" "$keychain"
      #     security set-keychain-settings -lut 21600 "$keychain"
      #     security unlock-keychain -p "$password" "$keychain"
      #     echo "$MACOS_CERTIFICATE" | base64 --decode > "$RUNNER_TEMP/certificate.p12"
      #     security import "$RUNNER_TEMP/certificate.p12" -k "$keychain" \
      #       -P "$MACOS_CERTIFICATE_PASSWORD" -T /usr/bin/codesign
      #     rm "$RUNNER_TEMP/certificate.p12"
      #     security set-key-partition-list -S apple-tool:,apple: -s -k "$password" "$keychain"
      #     security list-keychains -d user -s "$keychain" login.keychain
      #     xcrun notarytool store-credentials notary --keychain "$keychain" \
      #       --apple-id "$APPLE_ID" --team-id "$APPLE_TEAM_ID" --password "$APPLE_APP_PASSWORD"
      #     echo "NOTARY_KEYCHAIN=$keychain" >> "$GITHUB_ENV"
      - name: Build and upload
        env:
          GH_TOKEN: ${{ github.token }}
          MYGO_UPDATER_PRIVATE_KEY: ${{ secrets.MYGO_UPDATER_PRIVATE_KEY }}
        run: go tool mygo build -platform "${{ matrix.platform }}" -upload

  publish:
    needs: build
    runs-on: ubuntu-latest
    permissions:
      contents: write
    steps:
      - env:
          GH_TOKEN: ${{ github.token }}
        run: |
          extra=""
          case "$GITHUB_REF_NAME" in
            *-*) extra="--prerelease" ;;
          esac
          gh release edit "$GITHUB_REF_NAME" --repo "$GITHUB_REPOSITORY" --draft=false $extra

  release-check:
    needs: publish
    runs-on: ubuntu-latest
    steps:
      - name: Verify the published feed
        run: |
          for t in darwin-arm64 darwin-amd64 windows-amd64 linux-amd64; do
            url="https://github.com/${{ github.repository }}/releases/latest/download/update-$t.json"
            curl -fsSL "$url" -o "update-$t.json"
            got="$(jq -r .version "update-$t.json")"
            test "v$got" = "$GITHUB_REF_NAME" || { echo "feed $t says $got" >&2; exit 1; }
          done
```

### 3.2 预发布 / beta 通道

- 发标签 `v0.2.0-beta.1`（`v*` 自动匹配）→ 上面的 `publish` 自动加 `--prerelease` → 不会成为 latest，普通用户收不到。
- 应用端 opt-in（`SetPrereleases(true)` → 走 GitHub API 找最高版本；恢复设置时调用）：

```go
mygo.Updater.SetPrereleases(settings.Beta)
```

- 后续发 `v0.2.0` 正式版后，beta 用户也能收到（比 `beta.1` 高，semver 比较）；关掉 beta 不会降级，等下一个正式版。

### 3.3 手动发布（默认推荐）与自动发布切换

- 默认：`publish` job 留着当参考、手动停用（注释掉或加 `if: false`），审完草稿后本地执行：

```sh
gh release edit v0.2.0 --repo <OWNER>/vanguard --draft=false
# 预发布：
gh release edit v0.2.0-beta.1 --repo <OWNER>/vanguard --draft=false --prerelease
```

- 稳定后可恢复自动 `publish`。

### 3.4 本地复用同一流程构建（排查用）

```sh
# 不进 CI，本地出安装包和更新文件（需密钥；不传 -upload 不会上传）
MYGO_UPDATER_PRIVATE_KEY="$(cat ~/Library/Application\ Support/mygo/update-keys/mygo-update.key)" \
  go tool mygo build -platform darwin/arm64

# 上传到该版本草稿（需 gh 登录，GH_TOKEN 或 gh auth login）
MYGO_UPDATER_PRIVATE_KEY="$(cat …/mygo-update.key)" go tool mygo build -platform darwin/arm64 -upload
```

### 3.5 回滚命令速查

```sh
# 撤下最新发布，让检查回落到上一个正式版
gh release edit v0.2.0 --repo <OWNER>/vanguard --draft=true

# 删除草稿/坏版本（连同 tag）
gh release delete v0.2.0 --repo <OWNER>/vanguard --yes --cleanup-tag

# 真正的回滚：revert 提交 + 升补丁号，重新走 tag 流程
git revert <bad-commit> && git commit -m "revert: ..."
# 改 mygo.json version -> 0.2.1，CHANGELOG 追加 ## [0.2.1]
git tag v0.2.1 && git push origin v0.2.1
```

## 4. 遗留事项 / 需要确认

1. GitHub 仓库 owner 未定（当前无 remote），把 `<OWNER>` 换成实际账号；仓库必须 public，否则只能改走 `updates.url` + S3/自建服务器。
2. `internal/app/window.go` 的 `const appVersion = "0.1.0"` 与 `mygo.json` 版本是两处，发版前需同步（见 2.5 建议）。
3. Apple Developer ID 与 Windows 代码签名证书是否已有？没有就先用未签名/adhoc 流程，用户首次安装需手动放行。
4. `go.mod` 是 `go 1.27.4`，CI 用 `go-version-file: go.mod` 让 `setup-go` 自动装对应版本（需确认该版本 toolchain 已发布；如未发布，本地降低 `go` 指令或在 CI 用 `GOTOOLCHAIN=auto` 拉取）。
5. 是否要把 `updater.Plugin` 和托盘菜单接进应用（2.10）——这是应用内改动，确认后可作为单独任务实现。
