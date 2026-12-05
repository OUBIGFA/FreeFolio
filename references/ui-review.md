# 界面设计一致性核查记录

记录每次对照 [界面设计规范](../docs/ui-design.md) 对界面代码进行的核查终点与结论。后续新增功能或调整界面时，从本文件末行记录的提交之后增量对比，不重复核查已完成统一的部分。

## 增量核查方法

```sh
# 1. 从末行“核查终点提交”之后查看涉及界面的提交与改动文件
git log --format='%h %ad %s' --date=short <上次核查提交>..HEAD -- cmd/freefolio internal/app internal/editor internal/mindmap
git diff --stat <上次核查提交>..HEAD -- cmd/freefolio internal/app internal/editor internal/mindmap

# 2. 对新增或改动的界面逐项对照 docs/ui-design.md（令牌、圆角、阴影、间距、分层、交互、三点菜单与弹窗结构）
# 3. 修改完成后生成并查看受影响页面的浅色、深色、窄窗口快照，再在本文件末尾追加一行
```

## 标准界面原语（新增界面直接复用）

| 位置 | 原语 / 组件 | 用途 |
| --- | --- | --- |
| `internal/app/modal_chrome.go` | `styleModalPanel` | 弹窗统一面板底色（`t.Background`）、`panelRadius`、`Padding(20)`、`1px t.Border`、单层 `floatShadow` |
| `internal/app/modal_chrome.go` | `modalHeader` | 弹窗固定顶栏：24×24 透明图标区、16/600 标题、右侧操作、28×28 关闭按钮 |
| `internal/app/modal_chrome.go` | `modalCard` | 弹窗内分组白卡（`t.Surface`、圆角 12、`Padding(12, 16)`、无边框） |
| `internal/app/modal_chrome.go` | `modalBanner` | 弹窗状态条（`danger` / `success` / `accent` / `info`，无边框、`controlRadius`） |
| `internal/app/modal_chrome.go` | `quietTextButton`、`quietReorderButtons` | 弱化次要文字按钮与紧凑排序箭头按钮 |
| `internal/app/settings.go` | `settingsHeading`、`settingsSection`、`settingsGroup`、`settingsCard`、`settingsSeparator`、`settingsBanner`、`settingRow`、`settingDetailRow`、`toggleRow` | 设置页页面标题、分组标题、白卡、行间细线与状态条 |
| `internal/app/brand.go` | `quietButton`、`shellAction`、`iconButton` | 标题栏/侧边栏 30×30 静默图标按钮；标准三点菜单使用 `iconButton(..., iconEllipsis, ...).Role(ui.RoleMenuButton)` |
| `internal/editor/board_ai_view.go` | `aiField`、`aiPropSection` | 白板 AI 节点设置字段与分组标题 |

## 核查记录

| 核查日期 | 起点（不含） | 终点提交 | 核查与统一范围 | 结论 |
| --- | --- | --- | --- | --- |
| 2026-11-29 | — | `4305c49` | 确立 [界面设计规范](../docs/ui-design.md)，统一设置页分组卡片、空间栏、AI 节点与全部设置面板、图片点击控件与深浅外观模式 | 作为全部既有界面基线 |
| 2026-12-03 | `4305c49` | `a7ea486` | 文档同步状态弹窗（`document_sync_status.go`）、文档小地图（`minimap.go`）、首页最近打开间距与层级（`view.go`） | 局部界面已对齐；其余工作流待全量核查 |
| 2026-12-04 | `4305c49` | `8710a60` | 补齐 `4305c49` 之后全部新增/调整界面：抽取 `modal_chrome.go`；统一 11 个新增弹窗（`audio_transcription`、`asset_library`、`chat_archive`、`custom_toolbar`、`workflow_entries`、`note_tasks`、`note_merge`、`publishing`、`space_backup`、`export_documents`、`startup_recovery`、`noteimport`）；弱化首页「清空最近打开」；笔记列表最大宽度扩至 960 DIP 并支持点击收起/展开图标或拖过阈值收起为两栏；三栏模式下隐藏侧边栏与笔记列表分界处的悬停拖动指示条（保留拖动调整宽度）；统一笔记列表右上角三点菜单（30×30 `RoleMenuButton`）、筛选按钮、标签行与父目录按钮；合并「新空间的默认位置」设置行并补齐写作/导航/剪藏/外观/ASR 设置页分隔线与分组标题；统一命令栏搜索筛选胶囊；优化编辑器章节引用卡片、MOSS/SVG 节点字段与属性弹出面板 | 全部既有界面已对齐 `docs/ui-design.md`；后续只需从 `8710a60`（及本次交付提交）之后增量核查 |
| 2026-12-04 | `9808db6` | `8a98fb1` | 隐藏侧边栏、笔记列表与正文分界处的拖动指示条，保留调宽、双击、键盘和收起操作；已置顶笔记在日期前显示 Solar `pin` 图标，摘要与紧凑列表一致 | 深浅色、左右侧栏、宽窄窗口快照已核对；取消置顶后图钉消失；既有交互回归通过，无新增设计例外 |
| 2026-12-04 | `8a98fb1` | `1e3b6fa` | 移除普通文档与分屏标题栏的重复展开入口，统一由窄导航栏恢复侧边栏；笔记列表展开按钮固定 30×30 DIP 并保留侧栏 20 DIP 内边距，窄宽度下缩短相邻菜单文字 | 左右侧栏、宽窄窗口、深浅色和中英文已核对；展开、快捷键与笔记列表恢复回归通过，无新增设计例外 |
| 2026-12-04 | `1e3b6fa` | `076403a` | 打开笔记时先测量属性区，再一起显示属性与正文，避免估算高度回填触发正文滑动；新文档独立测量并在显示后接收焦点 | 普通属性、多行标签、只读、折叠、无属性及切换不同属性高度共 7 种场景逐帧回归通过；深浅色与窄窗口快照已核对，无新增设计例外 |
| 2026-12-04 | `076403a` | `0e4915d` | 首页最近打开列表由 3 个增至最多 6 个文件，保留当前空间筛选、最近打开顺序和原有滚动布局 | 深浅色均显示最近 6 项，窄窗口可滚动至第 6 项；记录持久保存、隐藏、清空和打开交互回归通过，无新增设计例外 |
| 2026-12-04 | `0e4915d` | `bea1af3` | 当前空间最近打开文件超过 6 个时，在 6 个文件下追加一行居中的省略号，仅作提示；补充中英文无障碍说明 | 超过 6 个、恰好 6 个和不足 6 个的快照已核对；深浅色及窄窗口滚动显示正常，沿用列表行高、内缩分隔线和次要文字色，无新增设计例外 |
| 2026-12-05 | `bea1af3` | `f8d87f3` | 侧边栏重命名输入框改用主题文字色；代码块右上角在“复制”右侧增加仅图标的“剪切”；文档目录收起/展开改用 Solar `alt-arrow-left/right`，笔记列表改用 Lucide `chevron-first/last`；笔记列表刷新时保留现有行，仅首次加载显示加载状态；按下未拖动时保留代码块、表格等悬停控件 | 深浅色代码块悬停快照与左右侧栏图标方向已核对；重命名文字色、列表静默刷新、搜索定位、剪切与撤销、悬停控件回归通过；输入法候选窗锚点仅有无窗口回归，未在真机 FreeType 输入法上验证；已登记到 `docs/ui-design.md`，无新增设计例外 |
| 2026-12-05 | `f8d87f3` | `f6061b5` | 笔记列表摘要行调至 88 DIP（标题 15.5/600 主色、摘要 12/400 柔化）、支持列表内右键重命名与按侧栏目录筛选；收起侧栏在设置上方保留竖排空间切换与新建条；代码块剪切改为仅剪正文；白板 AI 新增 7 类节点、侧栏与卡片按 9 类功能着色并同步到右键菜单，提示词节点在低缩放下展开 1:1 清晰编辑框 | 浅色、深色与 900 窄窗快照（`navigation`、`collapsed`、`whiteboard-ai`、`ai-sidebar`）已核对；无截断、无重叠、无多余装饰；全量 Go 测试与仓库边界检查通过；白板 AI 9 类功能色已登记到 `docs/ui-design.md` 已知例外 |
| 2026-12-05 | `f6061b5` | `9aeca80` | 笔记列表非紧凑模式的标题字重由 600 改为 400，字号、颜色、摘要与紧凑模式保持原样 | 浅色、深色及窄窗口笔记列表快照已核对；导航回归、全量 Go 测试、静态检查与 Windows/Linux 构建通过，无新增设计例外 |
| 2026-12-05 | `9aeca80` | `8a22c26` | 笔记列表相邻行增加 8 DIP 留白，选中、悬停与重命名背景保留间隔，摘要与紧凑模式一致 | 新增深浅色和两种密度的多选回归，修复前测得间距为 0，修复后通过间距、背景像素及空隙点击检查；宽窄窗口快照、导航回归、全量 Go 测试、静态检查与 Windows/Linux 构建通过 |
| 2026-12-05 | `8a22c26` | `0210abc` | 混元 3D 节点、云端和本地完整参数、可选资源状态、GLB 原生查看窗口；短窗口三列表单保留八视图网址，任务清除放标题栏，预览与导出保留节点操作栏入口 | 中英文、深浅色、1400×900 / 900×700 / 640×420 快照和字段可达检查通过；原生旋转、滚轮缩放、关闭与原文件保留回归通过；全量 Go 测试、静态检查、Windows/Linux 构建与 31 项仓库检查通过；本地权重实际生成 GLB 并完成原生渲染，云端使用隔离服务验证，未执行付费调用或用户桌面验收 |
