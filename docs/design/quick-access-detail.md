# 快速访问 · 条目详情页设计说明（简化版）

> 状态：已实现（`internal/launcher/detail.go`、`view.go`、`launcher.go`）。
> 触发方式：在列表里选中条目后按键盘 **→（右箭头键）** 进入详情页，不是鼠标右键菜单。

参考 1Password Quick Access：选中条目 → 按 → 在同一个小窗里展开该条目的字段；按 ← 或 esc 回到列表。

## 1. 页面模型（一个信号）

```
列表页  ──(→)──▶  详情页
        ◀─(←/esc)─
```

- `Launcher` 只加一个状态：`detailID *ui.Signal[string]`，空 = 列表页，有值 = 详情页。
- 进入时保留 `query` 和 `chosen`；返回时原样恢复。
- 面板隐藏 / 失焦 / 条目被删或锁定 → 自动清空 `detailID` 回到列表页，并把已显示的秘密重新遮罩。

## 2. 列表页改动（只有两处）

- 「→」键进入详情：`detailID.Set(被选中条目的 ID)`。
- footer 右侧提示加一段：`↑↓ Choose   → Details   ↵ Open   esc Clear`。
- 选中行不动、不加图标、不加菜单。

## 3. 详情页布局

宽度仍是 680，两段式：**固定头部 + 可滚动字段区 + 固定 footer**，没有第二层卡片。

```
┌───────────────────────────────────────────────────────────────┐
│  ‹   [🌐]  GitHub                                            │  头部 56
│            Login · Work                                       │
├───────────────────────────────────────────────────────────────┤
│  username                                              [ ⧉ ]  │
│  avery@example.com                                            │
│  ───────────────────────────────────────────────────────────  │
│  password                                      [👁]   [ ⧉ ]  │
│  ••••••••••••••                                               │
│  ───────────────────────────────────────────────────────────  │
│  otp                                                  [ ⧉ ]  │
│  482 913                                                      │
│  ───────────────────────────────────────────────────────────  │
│  website                                      [↗]     [ ⧉ ]  │
│  https://github.com                                           │
│  ───────────────────────────────────────────────────────────  │
│  notes                                                [ ⧉ ]  │
│  recovery codes are in the safe…                              │
├───────────────────────────────────────────────────────────────┤
│  ← Back                              ↵ Copy password         │  底栏 42
└───────────────────────────────────────────────────────────────┘
```

### 3.1 头部（56px）

| 元素 | 规格（沿用现有样式变量） |
| --- | --- |
| 返回 | 28×28 按钮，`‹` chevron 16px，`TextMuted`，hover `SurfaceHover` + `Text`；点击等同 ← |
| 图块 | 32×32 圆角 9，`TypeColor(c.Type).Alpha(0.13)` 底 + `TypeIcon`（列表行是 26×26，大一号） |
| 名称 | 18px Semibold，单行省略 |
| 副标题 | `vault.Describe(c, vault)`（如 "Login · Work"），11.5px `TextMuted` |
| 右端 | 不放东西（没有收藏、没有 Open 按钮、没有 ⋯ 菜单） |

底部一条 `ui.Divider()`，和列表页搜索行下的分隔线同款。

### 3.2 字段区（可滚动）

- `ScrollView`，左右 padding 20，内边距上下 10。
- **一张卡片装全部字段**：0.5px `Border` 边框、圆角 10、`Overflow(Clip)`，行与行之间 0.5px 分隔线（直接复用主窗口 `fieldCard` / `cardRow` 的数值）。不分多卡——字段按固定顺序排下去就够。
- 字段顺序沿用主窗口 `detail_rows.go`：
  - Login：username → password → passkey（仅文字 "依赖方 · Created 创建时间"）→ otp → website×N → custom fields → notes
  - Card：cardholder → number → expiry → security code → custom fields → notes
  - Identity：name → username → company → ssn → passport → license → email → phone → address → custom fields → notes
  - SSH key：private key → public key → fingerprint → custom fields → notes
  - Bank account：bank name → name on account → account type → account number（遮罩）→ routing number → branch number → PIN（遮罩）→ SWIFT code（遮罩）→ IBAN（遮罩）→ bank phone → custom fields → notes
  - Driver's license：first name → middle name → last name → license number（遮罩）→ date of birth → issuing country → issuing state → issuing authority → issue date → expiration date → license class → custom fields → notes
  - Passport：given name → surname → date of birth → sex → place of birth → nationality → passport number（遮罩）→ passport type → national ID number（遮罩）→ issuing country → issuing authority → issue date → expiration date → custom fields → notes
  - Note：notes → custom fields
- 空字段不渲染；完全没字段时字段区显示一行 muted 文案 "No fields to show."。

**一行字段**

- label：11px Semibold `TextMuted`（`username`、`password`、`website`… 小写，同主窗口）。
- value：普通 15px；秘密 / 卡号用 SF Mono 14.5px；notes / address 自动换行 14px。普通值过长单行省略。
- 右侧动作（26×26 图标按钮，`TextMuted`，hover `SurfacePressed` 底）：
  - 普通字段：`⧉` 复制
  - 秘密字段：`👁` 显示/隐藏 + `⧉` 复制
  - 网址：`↗` 打开浏览器 + `⧉` 复制
  - otp：`⧉` 复制当前 6 位码
  - passkey / expiry：无按钮
- 秘密默认遮罩：文本类 `•` 等长；卡号保留末四位；私钥显示占位行 `-----BEGIN OPENSSH PRIVATE KEY-----`。
- 不做 adorn（密码强度环、OTP 倒计时圈、Match 胶囊都去掉）——TOTP 数字靠每秒刷新就够。

### 3.3 footer（42px）

- 左：`← Back`
- 右：`↵ Copy <字段名>`（跟随 ↑↓ 选中的字段；进入详情时默认选中第一个字段）

## 4. 交互状态

| 状态 | 表现 |
| --- | --- |
| 列表选中行 | 现样（Accent 底） |
| 按 → | 进详情，`sizer` 把窗口高度平滑长到详情高度（顶边不动） |
| 按 ← / esc | 回列表，选中行 / 滚动 / 搜索词不变 |
| 按 ↑ / ↓ | 选择字段（Accent 0.12 底高亮，循环，滚入视野）；进入时默认选中第一个字段；Enter 复制选中字段 |
| 详情行 hover | 行底 `SurfaceHover`，按钮图标变 `Text` |
| 复制成功 | 图标变对勾（`Success`）约 1.2s，footer 右侧闪现 `✓ Copied` 后恢复 |
| 点眼睛 | 明文 / 掩码切换，图标 eye ↔ eye-off |
| TOTP | 数字每秒刷新（30s 周期） |
| 条目失效 / 锁定 | 自动回列表，走现有空态 / 锁定提示 |
| 失焦隐藏 | 清 `detailID`，重置已显示的秘密 |

## 5. 高度计算

```go
const (
    detailHeaderH = 56
    detailFooterH = 42
    detailPad     = 20
    detailRowH    = 54  // 10+10 padding + label 14 + gap 1 + value 20
    detailMaxH    = 560 // 超出滚动
)
```

`DetailHeightFor(c)` = 头部 + 底栏 + 上下 padding + 字段行数 × 行高（换行的 notes/address 按估算行数每行 +20），夹在 `minHeight` 和 `detailMaxH` 之间。进入时 `sizer.Want(...)`，返回时 `l.Fit()`。

## 6. 被砍掉的东西（相比上一版）

- 鼠标右键菜单、按类型的复制菜单
- 收藏星、Open 按钮、Move to trash —— 详情页只看 + 复制
- 多张卡片分组（改用一张卡）
- 行内 adorn（强度、倒计时圈、Match 徽标）
- 头部下方的时间行（Edited/Created）
- Tab 焦点态、额外快捷键（除 → / ← / ↵ / esc / ⌘⇧Space）

## 7. 需要改动的文件

| 文件 | 改动 |
| --- | --- |
| `internal/launcher/launcher.go` | 加 `detailID *ui.Signal[string]`；`Show()` / 隐藏时清空；加高度常量和 `DetailHeightFor` |
| `internal/launcher/view.go` | 按 `detailID` 切列表 / 详情主体；`bindKeys` 加 → / ←；footer 文案按页切换；列表选中时按 → 设 `detailID` |
| `internal/launcher/detail.go`（新） | 头部、单卡字段行、reveal 状态、复制反馈、主复制字段、TOTP 行 |
| `internal/launcher/view_test.go` + `detail_test.go`（新） | → 进详情、← / esc 返回、复制选中字段、秘密显示隐藏、锁定/条目消失回列表、高度函数 |
| `internal/app/icons.go` → 共享图标（可选 `internal/icons`） | copy / eye / eyeOff / open / chevron-left / passkey 从 app 导出给 launcher 用（或 launcher 内放同款 SVG，最省事） |
| `internal/app/otp.go` → `internal/otp`（可选） | 只需 TOTP 每秒 tick；先复制一小段 ticker 也行 |
| `README.md` | 快速访问小节补一句「选中后按 → 看详情，← 返回」 |

不变：`internal/app/window.go` 不用传新回调（没有收藏/删除/编辑动作）；`launcher.New` 签名不变。

## 8. 一个小确认

- SSH key 的主复制字段：public key（直觉上更常复制）还是 private key？
