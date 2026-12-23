# Homebrew 安装设计（Cask + 仓库内 tap）

> 状态：已实现（`Casks/vanguard.rb`、`scripts/update-homebrew-cask.sh`、`.github/workflows/homebrew.yml`）。
> 目标：让 macOS 用户可以用 Homebrew 安装并跟随最新正式版升级 Vanguard。

## 选型

- Vanguard 是桌面 `.app`，对应 Homebrew 的 **Cask**（不是 `Formula`）。Homebrew 的 Cask 只在
  macOS 生效，Linux 继续用 `.deb` / `.rpm` / `install.sh`。
- 常规做法是独立的 `ryuyb/homebrew-tap` 仓库，安装命令为
  `brew install --cask ryuyb/tap/vanguard`。当前用于发布的 GitHub token 没有建仓权限
  （`createRepository` 被拒），因此 Cask 放在主仓库根目录 `Casks/vanguard.rb`，用 Homebrew
  `brew tap <tap> <URL>` 的显式 URL 形式安装：

  ```sh
  brew tap ryuyb/tap https://github.com/ryuyb/vanguard
  brew install --cask ryuyb/tap/vanguard
  ```

  首参 `ryuyb/tap` 就是本地 tap 名，URL 可指向任意仓库，所以命令与独立 tap 仓库完全一致。
- 后续若由管理员创建公开仓库 `ryuyb/homebrew-tap`，把 `Casks/vanguard.rb`、
  `scripts/update-homebrew-cask.sh` 和 `.github/workflows/homebrew.yml` 复制过去即可
  （workflow 默认 `REPO=ryuyb/vanguard`，`contents: write` 推到自己仓库）；然后把 README
  里 `brew tap` 命令的 URL 去掉即可无痛切换。

## Cask 要点

- 资源来自每个 release 的 macOS DMG：`vanguard-<version>-arm64.dmg`（Apple Silicon）和
  `vanguard-<version>-amd64.dmg`（Intel）；哈希取自同 release 的 `SHA256SUMS` 资产。
  Cask 用 `arch arm: "arm64", intel: "amd64"` 与 `sha256 arm: …, intel: …` 区分两种架构。
- `auto_updates true`：应用自带签名更新器（见 `docs/design/auto-update-release.md`），
  不依赖 `brew upgrade` 替换应用。
- 应用包名为 `vanguard.app`（bundle id `com.ryuyb.vanguard`）。
- **Gatekeeper**：目前 macOS 构建只有 ad hoc 签名、尚未公证，Homebrew 下载后同样带
  quarantine 属性。Cask 的 `caveats` 给出
  `xattr -dr com.apple.quarantine "<appdir>/vanguard.app"` 提示，README 同时给出
  `--no-quarantine` 用法。等接入 Developer ID 签名与公证后，应删除 `caveats`、
  去掉 README 中的绕过说明，届时也可考虑提交到 `homebrew/cask`。

## 自动更新

`.github/workflows/homebrew.yml` 在以下时机运行：

- `release: published`（跳过 prerelease）：草稿发布后立即更新；
- `workflow_dispatch`（可选 `tag` 输入，默认取最新正式版）；
- 每 6 小时一次 cron，作为发布事件或推送失败时的兜底。

步骤：取目标 tag（默认 `releases/latest`，天然排除 draft 与 prerelease）→
`gh release download --pattern SHA256SUMS` → `scripts/update-homebrew-cask.sh` 校验两个
DMG 哈希存在并重新生成 `Casks/vanguard.rb` → 有 diff 时以 `github-actions[bot]` 提交并推送
到 `main`。只使用默认 `github.token`（`contents: write`），不需要额外 secret/PAT。
若发布草稿时 macOS 资产尚未上传完，本次运行会因缺少 DMG 哈希而失败，下一次定时运行会补上。

注意：workflow 直接向 `main` 推送；若以后给 `main` 开启分支保护，需允许该 workflow 推送
或改为开 PR。`release.yml` 仍只负责创建草稿与上传资产，不会在发布前把 Cask 指向未发布的
版本。

## 验证

- 本地已用已发布的 `v0.3.0` 运行脚本生成 `Casks/vanguard.rb`，并下载两份 DMG 核对
  SHA-256 与 `SHA256SUMS` 一致。
- 在 macOS 上可进一步执行：
  `brew style Casks/vanguard.rb`、`brew audit --cask --online Casks/vanguard.rb`、
  `brew install --cask ryuyb/tap/vanguard`（以及 `--no-quarantine`）、`brew upgrade --cask`，
  并确认应用内自动更新不受影响。
