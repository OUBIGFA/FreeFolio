---
version: alpha
name: FreeFolio
description: Quiet, neutral desktop writing and knowledge-workspace design system for pure Go + MyGo.
---

# FreeFolio 界面设计规范

## Overview

FreeFolio 是一套克制、安静的中性桌面写作工作台与纸面系统，基于纯 Go 与 MyGo 构建。界面约 90% 的面积使用中性灰阶与纸面底色，让用户的笔记、白板和知识内容始终处于视觉前景；层级依靠色调层次和留白建立，不靠边框、阴影或装饰。

- **适用范围**：`internal/app`、`cmd/freefolio`、编辑器（`internal/editor`，含白板与 AI 节点）、数据库视图（`internal/editor/dbview`）和思维导图（`internal/mindmap`）。
- **纸面与语义色**：纸面主题（`documentTheme`、`pageStyle`）独立保留阅读用灰阶与文字颜色；文字颜色、高亮、标注块、单元格底色等文档语义色属于用户内容，保留各自色相，深色纸面另有一套对应值。
- **代码基准与核查**：所有界面令牌集中在 `internal/app/theme.go`，界面代码不直接写颜色值；需要新颜色时先在 `theme.go` 添加令牌。通用原则来自 `visual-design` 技能，冲突时以本文件与 `AGENTS.md` 为准；增量核查记录在 [界面核查记录](../references/ui-review.md)。

## Colors

工作区采用略带冷色的中性灰阶。文件树、笔记列表和正文依次提亮。界面强调色取自当前空间，文档保留原纸色和内容配色。系统根据当前空间色经 `spaceAccent` 在 OKLCH 空间统一明度（浅色 `L=0.46`、深色 `L=0.66`；接近灰阶时回退为 `{colors.primary}`），保证所有空间在浅色与深色窗口底色上都满足可读对比度。

```yaml
colors:
  primary: "#2563EB"
  light:
    background: "#F2F2F5"
    sidebar-surface: "#F0F0F3"
    note-list-surface: "#F7F7F9"
    panel: "#FFFFFF"
    well: "#F4F4F6"
    settings-rule: "#E6E6EB"
    surface: "#FFFFFF"
    surface-hover: "#E7E7EC"
    surface-pressed: "#DBDBE2"
    border: "#DCDCE3"
    text: "#141418"
    text-muted: "#666671"
    chrome-text-muted: "#60606B"
    paper: "#FFFFFF"
    primary: "#2563EB"
    on-primary: "#FFFFFF"
    danger: "#DC2626"
    warning: "#D97706"
    success: "#16A34A"
  dark:
    background: "#161618"
    sidebar-surface: "#0F0F11"
    note-list-surface: "#161618"
    panel: "#161618"
    well: "#1E1E22"
    settings-rule: "#333338"
    surface: "#232326"
    surface-hover: "#2D2D31"
    surface-pressed: "#38383D"
    border: "#38383E"
    text: "#F2F2F3"
    text-muted: "#A5A5AE"
    paper: "#1E1E1E"
    primary: "#5B93FF"
    on-primary: "#0B0B0C"
    danger: "#EF4444"
    warning: "#F59E0B"
    success: "#22C55E"
```

| 令牌（`neutralTheme`） | 浅色 | 深色 | 用途 |
| --- | --- | --- | --- |
| `Background` | `{colors.light.background}` | `{colors.dark.background}` | 窗口底色（chrome） |
| `sidebarSurface` | `{colors.light.sidebar-surface}` | `{colors.dark.sidebar-surface}` | 侧边栏底色（不透明） |
| `noteListSurface` | `{colors.light.note-list-surface}` | `{colors.dark.note-list-surface}` | 笔记列表中间栏底色（不透明） |
| `Surface` | `{colors.light.surface}` | `{colors.dark.surface}` | 菜单、弹窗内的卡片和表单控件 |
| `SurfaceHover` | `{colors.light.surface-hover}` | `{colors.dark.surface-hover}` | 悬停、选中的中性底色 |
| `SurfacePressed` | `{colors.light.surface-pressed}` | `{colors.dark.surface-pressed}` | 按下 |
| `Border` | `{colors.light.border}` | `{colors.dark.border}` | 输入框、浮层的细边 |
| `chrome.Panel` | `{colors.light.panel}` | `{colors.dark.panel}` | 设置和 OneBot 的连续底面 |
| `chrome.Well` | `{colors.light.well}` | `{colors.dark.well}` | 设置分组、命令栏和新建窗口的输入区 |
| `settingsRule` | `{colors.light.settings-rule}` | `{colors.dark.settings-rule}` | 设置导航与内容之间的细线、组内分隔线 |
| `paneDivider` | `#E5E5EA` | `#060607` | 工作区相邻板块共用的 3 DIP 分隔带 |
| `Text` | `{colors.light.text}` | `{colors.dark.text}` | 主文字 |
| `TextMuted` | `{colors.light.text-muted}` | `{colors.dark.text-muted}` | 次要文字 |

- **强调色克制**：强调色只用于核心操作（主按钮、开关）、当前选中项和关键数据；选中行的强调色底色在浅色下不超过 10% 不透明度（`t.Accent.Alpha(0.10)`）。
- **三栏明度递进**。浅色按 `#F0F0F3 → #F7F7F9 → #FFFFFF` 递进。深色按 `#0F0F11 → #161618 → #1E1E1E` 递进。窗口和预览共用不透明的分隔带，按显示比例对齐到整像素。
- **浅色窗口次要文字**：浅色窗口底色上的次要文字使用 `{colors.light.chrome-text-muted}`（`lookOf`），因为 `{colors.light.text-muted}` 在灰底叠加选中色时对比度低于 4.5:1（由 `TestSpaceChromeContrast` 检查）。
- **语义状态色与外观模式**：`Danger`、`Warning`、`Success` 只用于表示状态，不作装饰；设置 → 外观提供“跟随系统 / 浅色 / 深色”，默认跟随系统（`prefs.Appearance` 为空），界面与纸面均由 `appearanceTheme` 统一决定深浅。

## Typography

默认界面字体使用应用私有的静态字形。数字使用 Google Sans Code，西文使用 Google Sans，简体中文使用 Noto Sans SC。三者均提供 Regular 400、Medium 500 和 SemiBold 600。缺字时保留 `system-ui` 回退。用户仍可在外观设置中选择已安装的字体。

- 生成子集时，`tools/prepare_ui_fonts.py` 先核对静态字形名称，再校正 `OS/2.usWeightClass` 和 `STAT.wght`。不得把 Regular 改名充当 SemiBold，也不得用算法合成加粗。Windows 测试逐像素对照默认字体组合与单独加载的九份字形。
- 界面使用实色底时，在根层或容器上声明不透明背景。文字减弱时调整文字颜色。固定列与可拖动面板用布局定位。框架负责定位的浮层需要额外平移时，让文字在最终位置直接绘制，或与自身的实色背景一起缓存。在 Windows 开启 ClearType 时，核对浅色和深色下静止文字的字形边缘，避开强调色、图标与勾选标记。

字阶采用清晰的字号与字重对比：标题加粗加深使用 `{colors.light.text}` / `{colors.dark.text}`，正文保持常规字重，次要信息使用 `TextMuted`。最大字重不超过 600，不使用小于 11 的字号。

```yaml
typography:
  page-title:
    fontFamily: "FreeFolio Digits, FreeFolio Latin, FreeFolio CJK, system-ui"
    fontSize: 16px
    fontWeight: 600
    lineHeight: 1.35
  modal-title:
    fontFamily: "FreeFolio Digits, FreeFolio Latin, FreeFolio CJK, system-ui"
    fontSize: 16px
    fontWeight: 600
    lineHeight: 1.35
  section-title:
    fontFamily: "FreeFolio Digits, FreeFolio Latin, FreeFolio CJK, system-ui"
    fontSize: 13px
    fontWeight: 600
    lineHeight: 1.4
  note-list-title:
    fontFamily: "FreeFolio Digits, FreeFolio Latin, FreeFolio CJK, system-ui"
    fontSize: 13.5px
    fontWeight: 500
    lineHeight: 1.35
  card-title:
    fontFamily: "FreeFolio Digits, FreeFolio Latin, FreeFolio CJK, system-ui"
    fontSize: 13px
    fontWeight: 600
    lineHeight: 1.35
  body:
    fontFamily: "FreeFolio Digits, FreeFolio Latin, FreeFolio CJK, system-ui"
    fontSize: 13px
    fontWeight: 400
    lineHeight: 1.45
  caption:
    fontFamily: "FreeFolio Digits, FreeFolio Latin, FreeFolio CJK, system-ui"
    fontSize: 13px
    fontWeight: 400
    lineHeight: 1.45
  badge:
    fontFamily: "FreeFolio Digits, FreeFolio Latin, FreeFolio CJK, system-ui"
    fontSize: 11.5px
    fontWeight: 500
    lineHeight: 1.2
  meta:
    fontFamily: "FreeFolio Digits, FreeFolio Latin, FreeFolio CJK, system-ui"
    fontSize: 11.5px
    fontWeight: 400
    lineHeight: 1.2
```

| 层级 | 字号 / 字重 | 颜色 | 对应角色 |
| --- | --- | --- | --- |
| 页面标题（`settingsHeading`） | 16 / 600 | `Text` | 设置页主标题 |
| 弹窗标题（`modalHeader`） | 16 / 600 | `Text` | 弹窗与 AI 全部设置标题 |
| 分组标题（`settingsSection`） | 13 / 600 | `Text` | 设置分组标题、搜索空间分组标题 |
| 摘要列表标题 | 13.5 / 500 | `Text` | 笔记列表摘要模式标题 |
| 卡片标题 | 13 / 600 | `Text` | AI 节点卡片标题、参数分组标题 |
| 行标签、列表项 | 13 / 400 | `Text` | 设置行、列表项、搜索文件标题 |
| 行内数据、说明 | 13 / 400 | `TextMuted` | 辅助说明、字段标签、搜索正文摘要 |
| 徽标、计数 | 11.5 / 500 | 对应色 | 状态徽标、摘要模式正文摘录 |
| 日期与标签 | 11.5 / 400 | `TextMuted` | 笔记列表日期与标签 |

- **字体粗细选择**：展示真实可用字重，预览与已保存选择分开；命名样式不同但 OS/2 字重相同的旧式中文字体分别选择实际字形。

## Layout

FreeFolio 以 4px 为基本网格单位，采用常规界面 1.5 倍的宽松留白节奏；通过自适应分栏为写作正文保留充裕的阅读空间。

```yaml
spacing:
  unit: 4px
  xs: 4px
  sm: 8px
  md: 12px
  lg: 16px
  card-x: 20px
  xl: 24px
  2xl: 32px
  3xl: 48px
```

### 网格与间距

- 所有字面间距（`Padding*`、`Margin*`、`Gap`）取 `{spacing.unit}`（4）的整数倍；按窗口尺寸计算的间距用 `grid4(...)` 向下取整到 4 的倍数。
- FreeFolio 常用留白档位为 4、8、12、16、20、24、32、48。
- MyGo 的 `Theme.Spacing` 保持默认值 4（`chromeSpacing`）；MyGo 用同一单位决定复选框、滑块、取色器和表格行的尺寸，调大会放大控件本身而非控件周围留白。

### 空间导航与笔记列表

- 空间导航在可用宽度足够时采用分类、笔记列表、正文三栏，否则列表与文件树共用侧栏保持两栏；三栏下点击笔记列表右上角收起图标或向侧边栏方向拖过阈值（160 DIP）主动收起列表回到两栏，保留偏好宽度，展开按钮在侧栏工具栏恢复三栏。OneBot 与分屏先预留宽度，正文不得被固定三栏挤压。普通收起保留 48 DIP 窄导航，完整专注模式隐藏导航。
- **防挤压与防裁切布局纪律**：
  - 全部可折行工具栏与二级操作栏（如数据库视图栏、排期表、日历、看板与图表工具栏）采用 `MinHeight` + `Wrap().Justify(ui.SpaceBetween)` 左右分组，不在 `.Wrap()` 行内放 `Grow(1)` 的 `ui.Spacer`，避免宽窗提前折行、窄窗右端溢出或挤压控件；文本主槽必须 `MinWidth(0)` + `SingleLine()`，图标与动作组固定 `Shrink(0)`。
  - 浮动弹窗设定 `MaxHeight` 时须扣除 `styleModalPanel` 垂直内边距与窗口上下留白，并为内部 `ui.Scroll` 显式给定扣除头尾后的 `MaxHeight` 及底部留白，禁止窄/矮窗口将最后一行按钮裁切在弹窗边线上。
  - 日历月视图等网格行最小高度公式必须计入单元格上下内边距、子项 `Gap`、跨天条轨道与单日事件行高，避免底行事件被半截裁切；排期表项目块底色须合成到不透明纸面底色（`barBg.Over(pal.Paper)`），使“今天”参考竖线干净穿过项目块背后而非贯穿标题文字。
- **工作区分隔线与弹层留白**
  - 相邻的工作区板块直接贴合，共用一条 3 DIP 分隔带。此规则适用于侧边栏、窄导航栏、笔记列表、编辑器、OneBot、左右与上下分屏、源码预览、思维导图和数据库侧边预览。拖动区域覆盖分隔线，不占用排版空间。纸面延伸到窗口外缘，按钮与正文保留内边距。
  - 侧边栏、笔记列表和底栏各自绘制与正文相邻的分隔线。正文和 OneBot 只画自己负责的边。分屏线止于相邻分隔带内沿，交点只上色一次。悬停与拖动只改变原线颜色。验收时同时检查线宽和同底色各段的颜色，覆盖非整数缩放、外观预览与新手导航。
  - 空间和文件浏览中的分屏都不加板块间距。左右停靠的 OneBot 与整组分屏的顶边和底边对齐。当前分屏的标题栏下方显示强调色细线。
  - 文档标题按所在编辑器的水平中心对齐。主标题栏右侧按钮占用中心时，如果左侧有足够空间，将文档工具移到左侧。两侧空间都不足时，标题在按钮间居中并按需截短。保存状态显示在路径所在行。
  - 全部下拉菜单、选项列表、日期面板与附着弹层必须与触发控件及外层带框悬浮工具栏（选区格式条、表格工具栏、白板工具栏、横向胶囊栏）外边缘保持至少 `6px` 净空；由于 MyGo `AttachTo` 按 `marginTop - marginBottom` 计算垂直偏移并在翻转时自动取反，附着弹层只能设置单侧外边距（向下仅设上边距，向上仅设下边距），禁止对称 `MarginY` 抵消为零。
  - 笔记属性与数据库的日期/时间选择器统一复用 `internal/editor/dateinput`（单层 `< 年/月 >` 导航、等宽数字日历网格与紧凑时分秒下拉选段），移除框架默认日历/时间旋转框及重复年月栏；「设置 → 外观」预览与「新手导航」随主界面结构与表面令牌同步维护。
- 笔记列表默认宽 300 DIP，可调 240–960 DIP；空间侧栏最大 800 DIP，并为正文保留至少 400 DIP。摘要行 88 DIP（标题 13.5/500，摘要 12/400 次要色，日期与标签 11.5），紧凑行 36 DIP（标题 13/500，选中时两种行高均使用 600 字重）；列表右键重命名在列表行内直接编辑；默认仅显示侧栏当前选中文件夹，顶部选择“全部文件夹”时显示全部文件。
- 笔记列表相邻行保留 `{spacing.sm}`（8 DIP）间距，使选中和悬停背景彼此分开；摘要与紧凑模式一致，行内点击区域不缩小。
- 首页和横栏菜单的“最近打开”列表沿用所在页面或菜单的底色。文件图标与“最近打开”左对齐，文件夹路径与“清空最近打开”右对齐。分隔线两端与内容对齐。悬停或按下时只高亮当前行，隐藏相邻分隔线。
- 所有可滚动列表、侧栏、目录、弹窗与下拉面板必须为滚动条轨道预留独立留白（默认至少 12 DIP，优先将外层水平内边距收敛到滚动容器自身），不得遮挡文字、图标、行尾操作按钮或条目/卡片底色色块（含选中与悬停底色），并与上方标题栏、搜索框保持左右对齐。
- 工作区分隔线悬停时显示主题强调色，拖动或键盘聚焦时加深。只有指针沿调整方向移动后才开始拖动。按下未拖动时保留悬停样式，不显示尺寸提示。双击没有可执行的操作时，保持画面和已保存的尺寸不变。拖动时分隔线跟随指针，松开或取消后按指针位置恢复。分隔线不占用额外布局宽度。
- 摘要和紧凑列表中的置顶笔记沿用普通笔记的背景、行间细线和交互高亮，不加置顶底色。置顶后按当前筛选和排序显示新置顶的笔记。日期前显示 14 DIP 的 Solar `pin` 图标，使用 `t.TextMuted`。置顶组与普通笔记之间保留 `pinnedDivider` 全宽分隔线，上下各留 14 DIP。
- 列表顶部的文件夹范围不使用底色，依次显示文件夹图标、次要色“文件夹”、600 字重的文件夹名（全部文件夹显示“全部”）和紧随名称的下拉箭头。下方保留细线，悬停时名称和箭头变为强调色。
- 侧边栏收起后，由窄导航栏的“展开导航栏”按钮恢复，普通文档与分屏标题栏不重复放置展开按钮；侧栏导航工具栏保留左右 `{spacing.card-x}`（20 DIP）内边距，“展开笔记列表”按钮固定 28×28 DIP；空间不足时“常用入口”文字缩短，完整名称保留悬停提示。
- 笔记列表刷新时保留现有行和滚动位置，只在首次加载、尚无结果时显示加载状态；加载完成前不显示“没有符合搜索的项目”。
- 同一文档或空间重新核对数据时，同步状态、任务和附件弹窗保留原列表或空状态。进度提示使用已有的按钮或操作区，避免加载提示改变弹窗高度。
- OneBot 默认在正文右侧，也可切换到左侧、上方或下方。分隔条始终位于 OneBot 和正文之间。左右布局调整宽度，上下布局调整高度。拖动或按方向键时，分隔条向操作方向移动。外观预览按 OneBot 的开关和位置显示面板。
- 左右悬浮侧边栏底部的空间栏使用独立底板：`t.Surface` 底色、`t.Border` 细边、`{rounded.panel}`，与侧边栏灰底区分；侧边栏收起为窄导航栏时，同一底板改为竖排空间切换与新建条，放在设置按钮上方。
- 顶部和底部模式只在主横栏显示空间栏。侧边栏面板底部左侧显示字数，右侧将立即同步、云端同步、打开文件、最近删除和设置五个图标排成一组。固定面板或隐藏字数时，图标组保持右对齐。
- 侧边栏停靠左侧或右侧时，导航与操作入口（后退/前进/重载、搜索、新建便签、新建文档/白板、排序）、空间栏（含“+”新建空间）与五个全局功能图标统一固定在窗口底栏，与底部横栏共享同一套底栏框架（顶部使用通栏 3 DIP 分隔带，正文与 OneBot 卡片底部紧贴底栏且无底边距）、空间栏底板与右侧操作区样式（左端为历史导航与字数统计，正中为整窗居中空间栏，右端为搜索、新建便签、新建、排序与五个功能图标），左右停靠侧边栏顶部与底部不再重复显示这些控件；品牌标识在所有模式下均保持在窗口左上角（右侧边栏配左侧 OneBot 时由左侧 OneBot 顶栏承接）。
- 收藏网格最多占窗口高度的 30%，超出时在网格内滚动，不挤占空间标题、文件树和空间栏。
- 普通空间的“新建便签”紧邻搜索框右侧。侧边栏收起后，入口位于窄导航栏的“新建文档”下方。便签窗口的标题栏高 38 DIP。空白便签在输入行下方保留一排 28 × 24 DIP 的快捷插入按钮，图标为 14 DIP。首行不叠加页头操作，两侧不显示放不下的拖动手柄和书签按钮。

### 设置页

- 自定义助手头像统一圆形裁切。提示词输入框默认高 192 DIP、宽度随设置区，右下角支持双向拖动，调节柄支持方向键和 Enter 恢复默认。

- 设置导航和内容共用连续底面，以一条 1 DIP 细线分隔。内容列居中，最大宽度 840 DIP。窗口宽度小于 720 DIP 时，顶部菜单取代左侧导航。页面标题用 16/600，分组标题用 13/600。每组设置共用一张卡片（`settingsCard`，`{rounded.panel}`，`Padding(4, 16)`），行间使用 `settingsSeparator` 内缩细线。
- 导航栏按选中时最长的页名预留宽度。分段选择器先为每项文字和左右内边距留足空间，再分配剩余宽度。切换选项时保持位置不变。GitHub 同步页的操作按钮放不下时换行，保留空间名称。
- 外观预览显示《自由美好》。按预览中纸面的可用宽度缩放示例，保留所选字体、字重、字号、行距和页宽的变化。预览缩放不改变文档阅读设置。
- 长设置页（云端同步、GitHub 同步）顶部用 `settingsOverview` 状态卡（大号标题、状态说明、主开关和主要操作），不常用选项放在卡片末尾的 `settingsDisclosure`（“更多选项”）后面。
- 设置页的行与页面标题左对齐，不加左右内边距：
  - `settingRow(c, key, label, note, control)`：常规行；`note` 只作为悬停提示和无障碍描述，不在页面上显示。
  - `settingDetailRow(c, key, label, detail, control)`：标签下方常显一行，只用于数据（路径、账号、状态）、警示和控件不可用的原因。
  - `toggleRow` 把开关和文字放在同一行，间隔 8 DIP。整行可点击，键盘聚焦后可按空格切换。`note` 规则同 `settingRow`。
- 有底色的提示条（`settingsBanner` 或带色条）使用 `{rounded.control}`，内边距为 `Padding(12, 16)`。

### 弹窗与文件浏览

- 版本历史左侧按日期分组，右侧显示预览或文字差异。版本行最小高度为 56 DIP，行间距为 4 DIP。筛选区固定在滚动列表上方。行尾为改名按钮预留位置。打开里程碑输入框时，顶栏按钮保持原位。

- 弹窗统一使用 `internal/app/floating_modal.go` 与 `internal/app/modal_chrome.go` 的 `floatingModal` / `styledFloatingModal`（`t.Background`、`{rounded.dialog}`、`Padding(16)`、`1px t.Border`、无投影）、固定顶栏 `modalHeader`、无边框白卡 `modalCard`（`t.Surface`、`{rounded.card}`）与状态条 `modalBanner`；全部弹窗与编辑器内浮动面板均支持拖动标题栏自由移动，并在关闭按钮左侧提供 Solar `pin` 置顶按钮：未置顶时点击外部自动关闭，置顶后保持显示、允许操作后方内容且仍可自由拖动。中间内容可滚动，底部操作右对齐且主按钮在末位，确保 640×420 窄窗下按钮可达。
- 文件浏览模式的标签在可用空间足够时完整显示标题，宽度计算须包含选中字重、内边距、间距和关闭按钮；空间不足时保留横向滚动，打开文件按钮始终可见。
- 左右模式悬浮侧边栏、固定悬浮侧边栏与顶部/底部横栏下拉侧边栏共用同一套浮层模板（`internal/app/floatsidebar.go` 的 `floatingSidebarPanel`，无投影、`1px t.Border`）；搜索框与笔记列表按空间预算预先排版，点击固定或取消固定时不切换子树、不跳动位置或尺寸。
- 编辑器、分屏和文件浏览共用 40 DIP 顶栏基准。系统标题栏更高时，按系统高度排版。工作区不另加外框。
- 文件浏览的标签栏下方共用一条贯穿窗口的 3 DIP 分隔带。单页、分屏、空白页和四个停靠位置的 OneBot 都从分隔带下方开始。OneBot 只绘制与相邻板块共用的边。

### 表面分层规则

- 一个区域只有一层表面，不嵌套卡片；弹窗内的分组用底色深浅区分，不再加边框。
- 有底色的元素不同时加边框；浮层和输入框除外。
- 分组之间不加分割线，用留白和卡片区分；分割线只用于卡片内的行之间。
- 不用“底色方块 + 图标”的装饰图标块；图标直接放在 24×24 的透明区域中。

## Elevation & Depth

界面统一依靠色调分层、留白与 `1px` 细边线建立深度，全局移除投影。

- **下拉菜单**。面板使用当前主题的表面色。浅色模式用纯白（`#FFFFFF`），深色模式用深灰（`#232326`）。文字、图标和细边线跟随主题。下拉菜单、子菜单、搜索候选和选择框均无投影。选中、悬停和键盘焦点保留各自反馈。按钮菜单使用 `chrome.Menu` 或 `chrome.MenuButton`，自绘菜单复用 `chrome.DropdownPanel`。
- **全部浮层、弹窗、悬浮侧边栏、工具栏、拖动卡片与数据视图**。统一使用背景明度差与 `1px` 细边线区分边界，不使用投影。

## Shapes

圆角按控件、卡片与面板、对话框紧凑分级递增，胶囊形使用 `999px`。面板与工具栏的折叠方向图标统一指向面板移动的目标方向。

```yaml
rounded:
  control: 6px
  card: 8px
  panel: 8px
  dialog: 10px
  full: 999px
```

| 常量 / 用途 | 令牌 | 值 | 适用对象 |
| --- | --- | --- | --- |
| `controlRadius` | `{rounded.control}` | 6px | 按钮、输入框、侧栏与设置导航项、提示条 |
| `panelRadius` | `{rounded.panel}` | 8px | 设置卡片、空间栏底板、`modalCard`、白板浮动面板、笔记列表行 |
| `dialogRadius` | `{rounded.dialog}` | 10px | 弹窗面板、AI 节点卡片与属性浮层、命令栏与新建栏 |
| 胶囊圆角 | `{rounded.full}` | 999px | 胶囊标签、状态圆点 |

- **封面上的目录**：文档有封面时，停靠目录的列表放在页面底色（`t.Background`，浅色为白色）的 12 DIP 圆角底板上，底板高度随目录内容，避开滚动条轨道；收起后的“展开目录”按钮同样使用页面底色。离开封面后底板与页面同色，不形成额外卡片。
- **方向性图标**：侧边栏收起/展开使用成对的 Lucide `panel-left-close/open` 或 `panel-right-close/open`；笔记列表收起/展开使用 Lucide `chevron-first/last`；文档目录收起/展开使用 Solar `alt-arrow-left/right`。箭头始终指向面板去向（收起指向停靠边，展开指向正文）。

## Motion & Micro-interaction

全局动效规则见 [动效设计守则](motion-design.md)。动效只用于表达状态连续性、空间关系和操作反馈。界面代码优先复用 `internal/chrome/ui/motion_tokens.go` 的令牌。

| 动效令牌 | 代码位置 | 参数 | 用途 |
| --- | --- | --- | --- |
| `MotionFeedback` | `internal/chrome/ui/motion_tokens.go` | 120ms，`EaseOut` | 悬停、选择和按压反馈 |
| `MotionFade` | `internal/chrome/ui/motion_tokens.go` | 150ms，`NonMotion` | 透明度和颜色淡化 |
| `MotionControl` | `internal/chrome/ui/motion_tokens.go` | 180ms，`EaseOut` | 浮层、展开收拢和控件状态 |
| `MotionLayout` | `internal/chrome/ui/motion_tokens.go` | 220ms，无回弹空间曲线 | 文件夹行、列表重排和插入位 |
| `MotionSidebar` | `internal/chrome/ui/motion_tokens.go` | 240ms，快起慢收 | 侧边栏和停靠面板 |
| `MotionEnter` / `MotionExit` | `internal/chrome/ui/motion_tokens.go` | 220ms / 150ms | 内容进入和退出 |

- **克制与无障碍**：空间移动使用无回弹曲线，连续方向变化保留当前速度，效果动效不应过冲。禁止放大弹出、悬停纵向位移上浮和高密度桌面界面的按压缩放。数据库排期表、看板、画廊、动态流、表格及日历的悬停与按压仅通过底色、边框与透明度反馈，保留非对称边线宽度（只改 `BorderColor`，不以 `Border(1, ...)` 重置 `BorderWidth(1,1,1,3)`），并让视图和分段标签的激活背景与文字同帧同步切换。严格遵守系统的“减弱动态效果”设置。
- **拖动与缩放即时跟随**：拖动分隔线、侧边栏边缘或缩放窗口期间，面板宽度和随之重排的内容（对话气泡、画廊卡片、窗口尺寸的弹窗与遮罩）在同一帧到位，不做位置或尺寸过渡；`ElementTransition` 只需入场、退场时显式限定 `Colors` 等属性，不留空（留空即全部属性过渡）。打开、关闭与重新排序仍按上表过渡。
- **控件占位**。参数滑块使用主题固有高度，刻度、手柄、焦点环和下方说明分别留出空间。紧凑布局切换前后核对相邻项的实际绘制边界
- **操作反馈不做动效**：复制、勾选任务、查找跳转、新建和关闭文档等操作只切换图标、文案或颜色（如“复制”变为“已复制”1.5 秒），不做缩放弹出、脉冲光圈或回弹。
- **按意图显露操作**：次要操作使用 `revealOnIntent(row, actions)`，指针悬停在行上或键盘焦点进入行内时才显示，控件仍保留在 Tab 焦点顺序中（例如空间列表的编辑、显示、移除按钮，空间库卡片的拖动和菜单，OneBot 历史中的删除按钮）。
- **文档图片交互**：打开文档或指针悬停时不显示任何控件；用户点击图片或键盘聚焦到图片后，才显示尺寸手柄和“放大查看”；光标离开图片即收起（`imageChosen`）。
- **代码块悬停控件**：悬停时右上角依次为“自动换行”“复制”和仅图标的“剪切”（Solar `scissors`，24×22 DIP，悬停使用 `e.page.Hover` 底色）；剪切仅剪走代码正文并保留代码块结构与语言，只读页面不显示剪切。按下鼠标但未拖动时，代码块、表格、分栏等悬停控件保持显示，拖出选区后才隐藏。
- **工具栏按钮**。常规工具、编辑器格式与只读按钮占 28×28 DIP，自绘窗口按钮保留 30×30 DIP。14 DIP 图标和底色共用按钮中心，纯图标按钮不保留空文字间距。主工具栏和分屏文档工具组的相邻按钮留 4 DIP。列表栏和侧边栏的紧凑按钮保留原有占位。客户端窗口按钮间距为 8 DIP（`windowButtonsWidth`）。
- **正文与源码切换**。源码按钮放在工具栏的固定区域。切换模式时，正文工具可以收起，源码按钮的位置保持不变。工具组换边后，标题仍以所在编辑器为准居中。
- **选中和悬停**。直接在对应行绘制底色。相邻底色间留出 `chrome.ChoiceGap`（4 DIP）。滚动列表在滚动条通道之外再留出该间距。编辑器块菜单和斜杠菜单的文字行保留 32 DIP 点击高度，`chrome.ChoiceFill` 只将底色上下各收进 2 DIP。
- **多级菜单**。三点菜单使用 `iconButton(..., iconEllipsis, ...).Role(ui.RoleMenuButton)`。子菜单使用 MyGo 的 `Menu.Submenu`，沿用安全三角区与 300 ms 的 `menuAimGrace`。

## Voice & Content Strategy

界面文案采用 ASD-STE100 受控表达原则，写清当前结论与可执行动作，不堆砌解释性背景。

- **精简原则**：不写标语、副标题、页面说明、次级标签和键盘提示条；对理解有帮助的解释改为悬停提示，并用 `.Description(...)` 提供给辅助技术。
- **悬停提示（Tooltip）零重复**：已完整可见的名称、标题、按钮文字与列表项不得再添加重复显示相同文字的悬停提示；Tooltip 仅用于纯图标控件、快捷键、禁用原因、额外元信息，或文本发生实际截断（`Truncated()`）时按需展示完整内容。
- **必须保留的内容**：风险、限制、不可逆后果、错误原因、费用提示、隐私提示、控件不可用的原因，以及可选资源的用途、大小、依赖和限制（见 `AGENTS.md`）。
- **空状态与标点**：空状态只显示一行状态文字和对应操作，不写引导段落。UI 文案（按钮、菜单、提示、说明、状态）中英文均不用句号：去掉句末标点，句内句号按语义改为逗号、分号或换行（网址、路径、版本号、小数中的点及用户文档内容不改写）。
- **国际化与测试**：界面文字使用 `i18n.T("中文")`，英文补在所属领域的 `internal/i18n/en_<领域>.go`（共用放 `en_common.go`）；删除界面文字后同步删除译文，并运行 `gofmt` 与 `go test ./internal/i18n`。

## Components

```yaml
components:
  button-primary:
    backgroundColor: "{colors.light.primary}"
    textColor: "{colors.light.on-primary}"
    typography: "{typography.body}"
    rounded: "{rounded.control}"
    padding: "0 12px"
    height: 28px
  button-primary-dark:
    backgroundColor: "{colors.dark.primary}"
    textColor: "{colors.dark.on-primary}"
    typography: "{typography.body}"
    rounded: "{rounded.control}"
    padding: "0 12px"
    height: 28px
  button-quiet:
    backgroundColor: "{colors.light.surface-hover}"
    textColor: "{colors.light.text}"
    typography: "{typography.badge}"
    rounded: "{rounded.control}"
    padding: "{spacing.sm}"
    height: 28px
  button-quiet-pressed:
    backgroundColor: "{colors.light.surface-pressed}"
    textColor: "{colors.light.text}"
    rounded: "{rounded.control}"
    height: 28px
  button-quiet-dark:
    backgroundColor: "{colors.dark.surface-hover}"
    textColor: "{colors.dark.text}"
    typography: "{typography.badge}"
    rounded: "{rounded.control}"
    height: 28px
  button-quiet-pressed-dark:
    backgroundColor: "{colors.dark.surface-pressed}"
    textColor: "{colors.dark.text}"
    rounded: "{rounded.control}"
    height: 28px
  button-icon:
    size: 28px
    rounded: "{rounded.control}"
  button-window:
    size: 30px
    rounded: "{rounded.control}"
  sidebar-chrome:
    backgroundColor: "{colors.light.background}"
    textColor: "{colors.light.chrome-text-muted}"
    typography: "{typography.body}"
    padding: "{spacing.card-x}"
  sidebar-chrome-dark:
    backgroundColor: "{colors.dark.background}"
    textColor: "{colors.dark.primary}"
    typography: "{typography.body}"
    padding: "{spacing.card-x}"
  settings-panel:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.text}"
  settings-panel-dark:
    backgroundColor: "{colors.dark.panel}"
    textColor: "{colors.dark.text}"
  settings-card:
    backgroundColor: "{colors.light.well}"
    textColor: "{colors.light.text}"
    typography: "{typography.body}"
    rounded: "{rounded.panel}"
    padding: "4px 16px"
  settings-card-dark:
    backgroundColor: "{colors.dark.well}"
    textColor: "{colors.dark.text}"
    typography: "{typography.body}"
    rounded: "{rounded.panel}"
    padding: "4px 16px"
  settings-separator:
    backgroundColor: "{colors.light.settings-rule}"
    height: 1px
  settings-separator-dark:
    backgroundColor: "{colors.dark.settings-rule}"
    height: 1px
  modal-outline:
    backgroundColor: "{colors.light.border}"
    width: 1px
  modal-outline-dark:
    backgroundColor: "{colors.dark.border}"
    width: 1px
  modal-panel:
    backgroundColor: "{colors.light.background}"
    textColor: "{colors.light.text}"
    typography: "{typography.modal-title}"
    rounded: "{rounded.dialog}"
    padding: "{spacing.lg}"
  modal-panel-dark:
    backgroundColor: "{colors.dark.background}"
    textColor: "{colors.dark.text}"
    typography: "{typography.modal-title}"
    rounded: "{rounded.dialog}"
    padding: "{spacing.lg}"
  modal-card:
    backgroundColor: "{colors.light.surface}"
    textColor: "{colors.light.text-muted}"
    typography: "{typography.caption}"
    rounded: "{rounded.card}"
    padding: "{spacing.lg}"
  modal-card-dark:
    backgroundColor: "{colors.dark.surface}"
    textColor: "{colors.dark.text-muted}"
    typography: "{typography.caption}"
    rounded: "{rounded.card}"
    padding: "{spacing.lg}"
  banner-info:
    backgroundColor: "{colors.light.surface-hover}"
    textColor: "{colors.light.text-muted}"
    typography: "{typography.caption}"
    rounded: "{rounded.control}"
    padding: "{spacing.md}"
  banner-danger:
    backgroundColor: "{colors.light.surface}"
    textColor: "{colors.light.danger}"
    typography: "{typography.caption}"
    rounded: "{rounded.control}"
    padding: "{spacing.md}"
  banner-danger-dark:
    backgroundColor: "{colors.dark.background}"
    textColor: "{colors.dark.danger}"
    typography: "{typography.caption}"
    rounded: "{rounded.control}"
    padding: "{spacing.md}"
  status-warning:
    backgroundColor: "{colors.light.warning}"
    rounded: "{rounded.full}"
    size: 8px
  status-warning-dark:
    backgroundColor: "{colors.dark.warning}"
    rounded: "{rounded.full}"
    size: 8px
  status-success:
    backgroundColor: "{colors.light.success}"
    rounded: "{rounded.full}"
    size: 8px
  status-success-dark:
    backgroundColor: "{colors.dark.success}"
    rounded: "{rounded.full}"
    size: 8px
  editor-paper:
    backgroundColor: "{colors.light.paper}"
    textColor: "{colors.light.text}"
    typography: "{typography.body}"
  editor-paper-dark:
    backgroundColor: "{colors.dark.paper}"
    textColor: "{colors.dark.text}"
    typography: "{typography.body}"
  ai-node-card:
    backgroundColor: "{colors.light.surface}"
    textColor: "{colors.light.text}"
    typography: "{typography.card-title}"
    rounded: "{rounded.card}"
    padding: "{spacing.lg}"
  ai-node-card-dark:
    backgroundColor: "{colors.dark.surface}"
    textColor: "{colors.dark.text}"
    typography: "{typography.card-title}"
    rounded: "{rounded.card}"
    padding: "{spacing.lg}"
  workspace-sidebar:
    backgroundColor: "{colors.light.sidebar-surface}"
    textColor: "{colors.light.text}"
    typography: "{typography.body}"
  workspace-sidebar-dark:
    backgroundColor: "{colors.dark.sidebar-surface}"
    textColor: "{colors.dark.text}"
    typography: "{typography.body}"
  workspace-note-list:
    backgroundColor: "{colors.light.note-list-surface}"
    textColor: "{colors.light.text}"
    typography: "{typography.body}"
  workspace-note-list-dark:
    backgroundColor: "{colors.dark.note-list-surface}"
    textColor: "{colors.dark.text}"
    typography: "{typography.body}"
  board-style-panel:
    backgroundColor: "{colors.light.surface}"
    textColor: "{colors.light.text}"
    rounded: "{rounded.card}"
    padding: "{spacing.lg}"
    width: 248px
```

新增或调整界面时直接复用下列标准原语，不重新拼接样式：

| 文件 | 原语 / 组件 | 用途 |
| --- | --- | --- |
| `internal/chrome/controls.go` | `Button`、`PrimaryButton`、`Select`、`TextInput`、`MenuButton`、`PopoverMenuButton`、`InlineSwitch` | 全应用统一的 28 DIP / 6px 圆角紧凑控件与行内开关 |
| `internal/app/modal_chrome.go` | `styleModalPanel`、`modalHeader`、`modalCard`、`modalBanner` | 弹窗面板、固定顶栏、无边框分组白卡与状态条 |
| `internal/app/modal_chrome.go` | `quietTextButton`、`quietReorderButtons` | 弱化次要文字按钮与紧凑排序箭头按钮 |
| `internal/app/settings.go` | `settingsHeading`、`settingsSection`、`settingsGroup`、`settingsCard`、`settingsSeparator`、`settingsOverview`、`settingsBanner`、`settingRow`、`settingDetailRow`、`toggleRow` | 设置页标题、分组底色、内缩分隔线与开关行 |
| `internal/app/brand.go` | `quietButton`、`shellAction`、`iconButton` | 标题栏/侧边栏 28×28 静默图标按钮与标准三点菜单 |
| `internal/editor/board_style.go` | `boardSurface`、`boardStylePanelW`、`boardSegmented`、`aiNodePalette` | 白板浮动面板、分段开关与单层 AI 节点。交互画布用 `#F4F4F7` / `#111114`，节点用 `#FFFFFF` / `#1A1A1F`。导出沿用文档背景色 |
| `internal/editor/board_ai_view.go` | `aiField`、`aiPropSection`、`aiFieldHeight` | 白板 AI 节点表单字段、分组标题与固定控件高度（28） |

## Do's and Don'ts

- **Do** 让 90% 的界面保持中性灰阶与纸面底色，仅将空间强调色用于核心操作、选中项与关键数据。
- **Do** 在代码中使用 `internal/app/theme.go` 的设计令牌与现有 UI 原语，并保持全界面 ≥ 4.5:1 的对比度。
- **Do** 用 4 的整数倍间距与色调层级组织画面，保留风险、限制、费用、隐私与不可用原因说明。
- **Do** 遵守系统的“减弱动态效果”设置（`motionReduced`），并在悬停或键盘聚焦时才显露次要行操作。
- **Don't** 使用渐变、毛玻璃、高饱和色、霓虹色或在界面代码中硬编码原始色值。
- **Don't** 嵌套卡片、给原位卡片或悬停态加阴影，或给有底色的分组再加边框（浮层与输入框除外）。
- **Don't** 在分组之间画分割线，或使用“底色方块 + 图标”的装饰图标块。
- **Don't** 使用超过 600 的字重或小于 11 的字号，也不使用弹簧回弹、放大弹出或悬停上浮动画。
- **Don't** 在 UI 文案中写宣传副标题、引导废话或在按钮、菜单、状态与说明末尾加句号。

## Editor & Whiteboard

- 文字区块的底色从第一行铺到最后一行，段前、段后间距留在底色外。高亮块图标、列表标记和折叠按钮按首行实际行高居中。图标的点击区域和菜单锚点跟随图标。
- 嵌入章节的来源标题占一行。预览正文使用紧凑页边距。首个标题与卡片顶栏之间只留一份间距，后续标题保留段前距。
- 应用内的 Mermaid 和 ECharts 图表使用默认界面字体。缩放图形时，按最终位置和字号直接绘制文字。原字号或显示字号小于 14 DIP 的标签使用 400 字重。横排和竖排图例的色块与文字按实测行高中线对齐。

### 笔记属性与搜索

- **笔记属性**：使用紧凑的三列布局（类型图标、属性名、属性值）。名称和值左对齐，悬停时保留文字和位置。悬停或聚焦属性行时显示删除按钮。点击日期值打开日历，点击标签区域打开候选列表。属性浮层宽 272 DIP，按窗口限制缩小，使用 12 DIP 内边距和 `{rounded.panel}`（16 DIP）圆角。
- **标签和列表项**：文字在底框内水平、垂直居中，左右各留 8 DIP。悬停标签或键盘聚焦移除按钮时，右上角显示直径 10 DIP 的圆形底框，减号居中。按钮不占排版宽度，12 × 12 DIP 的点击区域避开文字和相邻标签。只读时保留相同排版，不显示移除按钮。
- 打开或切换笔记时，先测量属性区的实际高度，再一起显示属性与正文，随后将焦点交给文档。正文首次显示后不因高度校准而跳动。
- 提交属性时，每一帧都保留完整的属性区。只有属性区实际高度变化时，正文才随之移动。选择标签时，其他匹配项保持可见。
- **搜索结果**：按空间、文件夹组织，空间用 15/600、文件夹用 13/400、文件标题用 14/400、正文摘要用 13/400。分组用留白不套卡片；结果行不重复路径，完整路径保留悬停提示；选中底色直接落在结果行，键盘导航不选择分组标题。
- **底部脚注与纸面对比度**：正文脚注统一置于文档最底部、反向链接之前（`1px` 分割线、`notes` 图标与「脚注 · N」，与反向链接共用底栏区域）；纸面正文、标记与标注底色在浅/深主题下保持 WCAG ≥ 4.5:1 与自适应 APCA 对比度。

### 白板与 AI 节点

- **白板搜索**。固定标题和搜索框，只滚动结果列表。选中行避开滚动条和面板边线。面板高度不足 180 DIP 时收紧上下间距，保留一行完整结果。
- **过期节点**。工具栏「更新过期 (N)」展开列表。顶部固定批量操作，列表独立滚动。行左侧显示节点名称及指令摘要，点击后将视图定位到节点原处。行右侧提供「清除」，锁定节点显示「已锁定」。清除只移除过期标记。
- **白板菜单**：画布、图片标注、分组、连线和组件库的右键菜单及各级子菜单使用 `chrome.ContextMenu`。按钮菜单、参数选择器和拉线菜单使用同一表面、细边和无投影规则。浅色纯白，深色深灰。白板下拉列表按选项文字、标记和滚动条计算宽度，受窗口边距约束。缩放画布时，按钮的原始宽度不参与列表最小宽度计算。菜单避让或翻转时不改画布落点。
- **级联菜单净空**：`chrome.Menu` 与 `chrome.ContextMenu` 从父面板外沿到子面板外沿保留 5 DIP。按标题、副标题、快捷键、标记和宽度上限计算位置。连续展开时沿上一级实际方向展开。检查左右翻转、三级菜单、跨间隙移动和键盘选择。验收以面板外框实测为准，同时核对普通行与悬停行的文字清晰度。
- **白板工具栏**。左下的缩放与撤销条和底部绘图工具栏共用可用宽度。放得下时绘图工具栏居中。窄窗保留选择、当前工具和更多工具。右上角的运行状态避开节点操作栏。多任务按行显示进度，超过 4 行后内部滚动。空间不足时显示摘要或状态图标，点击打开运行详情，可切换任务或单独停止。
- **浮动面板**：白板工具栏和面板共用 `boardSurface`，使用全局菜单表面色、`t.Border` 细边、8 DIP 圆角，不使用投影。样式面板宽 248 DIP，内边距 16 DIP。
- **AI 节点卡片**。卡片使用中性底面和 1 DIP 细边。单选或运行时用 1.5 DIP 强调色替换原描边。鼠标靠近角落时显示缩放手柄。多选时只显示一条整体选区。标题图标使用低饱和分类色，端口和连线保留类型色。
- **AI 节点布局**。标题栏高 38，端口行高 22，内边距 12，圆角 14。文字节点和图片对比节点省去 24 DIP 状态栏。新卡片尺寸见 `whiteboard.AINodeSize`。媒体预览与文字编辑优先占用空间，矮卡片可左右排列。单选多结果节点时，操作栏常显结果切换按钮，图标和点击区域按窗口坐标布局。
- **文字节点编辑**。拖动标题栏移动原卡片。小尺寸文字节点在点击输入框或选中后按 Enter 时就地展开。展开的编辑框在节点控件、分组标题和连线上方，整块区域接收鼠标操作。按 Esc 收起并保持节点选中。卡片覆盖连线中点时，点击和拖动优先作用于卡片。
- **“全部设置”面板**：
  - 在面板内滚动或按住 Ctrl 滚动时，底层画布保持原位和缩放比例。面板置顶后，仍可在面板外滚动画布。
  - 首帧按本次布局在窗口内居中。面板四周至少留 12 DIP。使用单层中性表面和 1 DIP 细边。优先扩展正文、媒体和结果列，参数列靠右。
  - 拖动标题栏可移动面板。标题使用 16/600，旁边可编辑节点名称。右侧保留置顶和关闭按钮。置顶后可操作画布。按需显示模型参数、附加参数、输入和结果。窄窗把页面选择器移到标题下方。
  - 组标题用 `aiCardHeader`（13/600），右侧可放重置或翻页操作。短选项可用分段选择器。窗口窄、窗口矮或整组选项放不下时，改用下拉菜单。下拉框按最长选项预留宽度，空间不足时移到标签下方，长选项可显示两行。节点与面板共用按内容定宽的选项列表，滚动条独占空间。开关的文字也可点击。数值支持键盘调整，种子支持随机与复位。
  - 云端 3D 的模型风格放在提示词下方，格式限制与费用提示放在模型栏。Bob 选择 GIF 动画后，在建模策略下方显示帧数和帧率。
  - 高度低于 800 DIP 时，语音节点将音色库移到指令下方。低于 760 DIP 时收紧留白。低于 600 DIP 时改用紧凑字段，将生图结果放置开关移到指令和附加参数下方，隐藏底部操作栏。弹窗内的输入框只临时限高。空间不足时将输入与结果放在单独页面，长列表翻页，不滚动整个面板。
- **3D 节点与原生预览**：本地 3D 与重拓扑节点把提示说明整合进顶部模型卡片，省去空内容列；云端多视图 3D 在标准与短窗下用两列八视图网址网格保持全部视角可达，费用警示条位于模型卡片内，高度低于 600 时任务清除位于标题栏；结果查看与导出沿用节点卡片和节点操作栏，不在短面板内重复展开历史。原生 3D 预览沿用窗口主题、`{rounded.panel}` 和 12/16 DIP 留白，工具栏可换行，画布支持鼠标与键盘操作；加载、失败和模型面数单独显示，解析失败时仍允许导出原文件。
- **执行流与状态抽屉**：AI 节点连线采用无箭头语义三次贝塞尔曲线，运行中、选中节点/连线及拖线期间显示平滑移动脉冲（遵循 `ReduceMotion`），悬停或选中连线时在中点上方显示带通道色点的目标槽位胶囊；上游变更后下游已完成节点显示琥珀色过期边框与「重新生成」入口；多选 AI 节点浮出对齐/分布/自动整理/批量运行栏，AI 节点面板提供「画布节点」列表定位。点击运行状态可展开含多任务切换条（运行中置前、历史保留最新 20 个任务）的步骤瀑布（点击定焦节点）、运行日志与步级详情抽屉；生成中节点展示平静占位格并在顶部工具栏提供失败快捷「重试」与图片「设为参考图」。

### OneBot 与链接悬停预览

- **OneBot 输入框把手**。顶边的直线部分可拖动，操作区域高 12 DIP，沿顶边上下各占 6 DIP。鼠标悬停、按住或键盘聚焦时，在顶边中央显示 36 × 3 DIP 的圆角短条，使用主题强调色，按 85% 不透明度绘制。短条不占布局空间。拖动时即使指针移出输入框，短条也保持可见。
- **行内来源**。来源标签内左右各留 8 DIP。与前后的高亮文字之间至少留出 4 DIP，间距计入换行宽度。
- **OneBot 界面与动效**：空态直接显示提问范围和可执行的示例，模型未配置时显示原因与设置入口。输入框使用不透明底色，聚焦时只改变边线色。用户引用与附件合并在同一右对齐紧凑行内展示，气泡使用中性微染底色，超过 4 行的长提问默认折叠并提供展开切换，时间戳、复制与编辑操作按意图显现；思考过程使用可折叠实时耗时行（完成后默认收起，带 `1px` 细线正文与持久化耗时），工具调用使用单行可折叠披露行配左侧 `1px` 细线缩进、等宽耗时（≥ 100ms）、白板节点「定位」快捷入口与参数/结果/错误详情展开；输入区支持运行中「待发送队列」折叠面板（行内编辑/立即发送/移除）、`/` 快捷指令面板（含只读规划模式 `/plan`）、`@` 上下文引用面板（文档/白板节点/其他空间）。白板选区只在手动添加后显示为引用或附件，切换选区时输入框保持原高度；历史记录支持图钉置顶与「本空间 / 全部」范围切换；输入栏上下文胶囊可点击展开构成明细分段浮层（对话正文/工具结果/附件内容/缓存与压缩清除），模型选择器（≥ 6 个模型）使用分组可搜索浮层并展示能力徽章与内联推理强度；修改审阅支持词元级行内高亮与逐行 Diff 切换；加载动效采用纯 Go 矢量移植的 `n3r4zzurr0/svg-spinners`（`Ring Resize`、`Bars Scale Fade`、`3 Dots Fade`，MIT），遵循系统减弱动态效果设置。
- **双向与单向链接悬停卡片**：双链 `[[...]]` 与单向链接 `[文字](地址)` 悬停卡片、链接编辑弹层及脚注预览共用一套单层细边浮层（`12px` 圆角、`1px` 细线分区、自动上下翻转不遮挡链接）。双链卡片与 OneBot 引文摘录均展示带左侧 `2px` 强调细线的正文摘录（OneBot 折叠来源栏附去重标题摘要），并保留空间路径与修改时间、标签/反链元信息及快捷打开或创建操作；单向链接卡片展示目标域名或文件名、完整地址及打开、复制（带瞬时确认）、编辑快捷入口。

## Known Exceptions

| 位置 | 例外 | 原因 |
| --- | --- | --- |
| 白板 AI 模型选择器 | 绿、紫、蓝圆点 | `AGENTS.md` 规定用来区分本地、ComfyUI 和供应商 |
| 侧边栏未保存文档 | 行尾圆点 | 沿用系统惯例；关闭自动保存或保存失败时显示，标题栏同时显示“已修改”或“保存失败”文字 |
| 首次引导 | 快捷键提示块 | 教学内容本身 |
| 侧边栏横向溢出 | 同色透明渐隐 | 提示内容可滚动，不是装饰性渐变 |
| 源码分栏、侧边详情、冻结列 | 分隔线 | 可拖动或表示滚动边界，有实际功能 |
| 笔记列表行间 | 极浅分隔线（`listDivider`） | 用户要求区分相邻笔记；线比 `separator` 更浅，与选中或悬停行相邻时隐藏 |
| AI 节点端口与连线 | 多种类型色 | 区分数据类型，沿用 LiteGraph 的类型色约定 |
| 白板 AI 节点图标 | 9 类低饱和区分色 | 用于节点目录和卡片标题，帮助识别节点类型 |
| 文档封面 | 渐变 | 用户选择的文档内容 |
| 带排版复制的内容预览 | 固定浅色纸面 | 与发布副本的文字颜色一致，弹窗外观仍跟随应用 |

## Verification

1. **生成快照**：把 `FREEFOLIO_SNAPSHOT` 设为仓库内 `_temp/shots` 的绝对路径，运行 `CGO_ENABLED=0 go test ./internal/app -run Snapshot`。
2. **目检核对**：至少查看受影响界面的浅色、深色和窄窗口快照，逐项核对：
   - 与页面标题左对齐，没有残留的旧内边距；
   - 没有文字被截断、换行异常或遮挡；
   - 没有套框、分割线或装饰图标块；
   - 强调色只出现在核心操作和选中项上。
3. **几何断言测试**：标题栏、设置页和 OneBot 面板有几何断言测试（如 `titlebar_test.go`、`TestFixedSettingsFitMinimumWindow`、`TestOneBotCardMatchesEditorCardHeight`）。调整间距导致失败时，先判断是否违反了可达、居中或最小窗口可用约束；仅当确认是本次有意调整时，才更新测试取值。
4. **设计文档校验**：修改本文件的令牌或章节结构后，运行 `bunx @google/design.md lint docs/ui-design.md`（或 `npx --package=@google/design.md designmd lint docs/ui-design.md`）确认 `errors: 0` 且 `warnings: 0`。
