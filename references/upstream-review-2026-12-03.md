# ArcMD 增量核查：v0.5.2–v0.5.7 与发布后主分支

核查日期：2026-12-03。结论：本轮有值得优先采用的可靠性修复，也有适合 FreeFolio 的原生功能。先处理已复现问题，再按用途选择功能；本报告不代表已批准实施。

## 范围与证据等级

- 起点（不含）：`e62e05a30d8b58512a2b5a41973d38fb0637e8e0`，上次已核查的 v0.5.1
- 最新正式版：[v0.5.7](https://github.com/Ciao1019/ArcMD/releases/tag/v0.5.7)，发布于 2026-12-03，标签指向 `d1d96091be5e30c9bd02910f628d3b28bff975e9`
- 本轮主分支终点：[`ebc4d5bb5b19a6b6547c72d3ee7e8805bddfe5bb`](https://github.com/Ciao1019/ArcMD/commit/ebc4d5bb5b19a6b6547c72d3ee7e8805bddfe5bb)
- 范围含 86 个可达新增提交，其中第一父链 46 个提交；主分支与起点有 374 个变更路径。合并提交和功能分支内容不重复计为独立功能
- v0.5.7 之后主分支新增两组内容：换行格式修复及设置（#147），界面强调色与弹窗一致性（#148）；这两组尚不在 v0.5.7 标签内
- FreeFolio 对照基准：`7cd1b2a23559afee40e3545c57d36f13b5912667`，同时读取当前工作区实现。开始时已有 11 个修改/新增文件，涉及文件打开归属、版本与架构说明；未覆盖这些改动
- 方法：固定上游提交、核对发布和分支、逐主题对照实现，再通过 Go overlay 加入临时无窗口探针；没有修改生产源码
- 本次只运行下列 6 个对照场景，没有跑全量测试、性能基准、真实供应商请求或桌面安装验收

“复现”表示当前 FreeFolio 在对应小样本失败且上游同样本通过；“源码确认”表示已找到实现差异，但没有量化性能收益或实机验收。不能把上游发布说明中的速度、内存或“彻底修复”表述直接当作本项目结论。

## 一、建议优先跟进的修复

| 编号 | 问题与用户影响 | 当前 FreeFolio 证据 | 上游来源与建议 |
| --- | --- | --- | --- |
| F1 | 大表格文档打开时崩溃 | 含提示块内表格及 76 个普通表格的文档在首帧发生空指针；堆栈定位 `internal/editor/view.go:1303`，访问空的 `leaf.Block` | v0.5.6 的表格虚拟化修复，优先采用。连同缺失单元格、空布局与缓存清理边界一起核对，不能只在崩溃点吞掉异常 |
| F2 | 编辑 CRLF 文件后出现混合换行 | 只修改第二个列表项，普通行变成 LF，代码块仍带 CRLF，输出不再保持源文件换行风格 | #147，已合入主分支、未包含在 v0.5.7。优先修复默认保留原换行；显式转换设置另保留用户选择，不在未编辑时悄悄重写文件 |
| F3 | 网页富文本粘贴把图片变成文字链接 | 粘贴包含无扩展名 CDN 图片地址的 HTML，最后一个块变为 `paragraph`，没有图片 URL | v0.5.6 / #117，优先采用图片识别修复。保留我们网络图片仅手动转存的规则 |
| F4 | 文档首个 H2 被显示成页面大标题 | `## Heading two` 首行布局字号为 34，而普通 H2 应为 22 | v0.5.2 / #92，采用首块 H2–H6 与页面 H1 的区分；自定义标题快捷键属于功能增量 |
| F5 | 公式标签缺少嵌套深度限制 | 80 层嵌套的 `\tag{...}` 被接受；上游拒绝并返回深度错误 | v0.5.7 的深度限制。采用统一解析深度保护。本次未运行破坏性深度输入，不声称已复现栈溢出 |

上述 5 项在固定上游主分支中使用相同场景全部通过。普通空行插入到 `<br>` 之前的对照场景，两边均通过，未列为待修复问题。

具体来源：

- F1、F3：[v0.5.6 实现提交](https://github.com/Ciao1019/ArcMD/commit/8b5569d97358641b45fe23820c6feb0a92bd7055)，[上游表格虚拟化](https://github.com/Ciao1019/ArcMD/blob/ebc4d5bb5b19a6b6547c72d3ee7e8805bddfe5bb/internal/editor/virtualize.go)；本地 [view.go](../internal/editor/view.go)、[virtualize.go](../internal/editor/virtualize.go)、[clipboard.go](../internal/editor/clipboard.go)
- F2：[换行修复](https://github.com/Ciao1019/ArcMD/commit/2f9ca9fa3a6f0381b43da37e7c9f464317839893)；本地 [Markdown 读写](../internal/editor/markdown.go)
- F4：[标题与工具栏变更](https://github.com/Ciao1019/ArcMD/commit/f7e52e8)；本地 [布局](../internal/editor/view.go)、[快捷键](../internal/app/keymap.go)
- F5：[公式深度及相关修复](https://github.com/Ciao1019/ArcMD/commit/8fb8ecdf3b80e9a980f1d6bd0439468c240f5657)；本地 [TeX 解析](../internal/tex/tex.go)

## 二、建议跟进的性能与可靠性改进

### F6. 大工作区搜索和后台文档释放

上游将大索引正文放到磁盘缓存，预先提取双链/标签，活动文档通过小覆盖层参与查询，避免复制整份索引。后续修复用版本号替代页脚和搜索结果持有旧索引指针，并让短字符串独立持有内存，避免图标或摘要拖住整份原文。

FreeFolio 当前仍在内存保留索引正文，`WithLive` 复制全索引映射和顺序表，搜索命中及页脚保存 `*search.Index`。这些有实际差异，适合大空间用户，但本次没有测量 MB 或速度改善。

采用时必须保留三项本地约定：

1. 搜索返回全部结果。上游 `searchLimit = 5` 不采用；也不沿用按该上限裁切结果的实现。
2. 未保存正文、页尾标签和反向链接持续一致，不能因缓存改造重新出现自动保存后闪回。
3. 当前搜索缓存已经是版本 3，用于保存属性标签来源；不能机械覆盖为上游版本 2，须保留 `tag/tags` 属性与正文标签的区别。

来源：[主要性能实现](https://github.com/Ciao1019/ArcMD/commit/1bd5325c4baf58833b0a2b7b45b39a07b1dac39d)、[v0.5.6 索引调整](https://github.com/Ciao1019/ArcMD/commit/8b5569d97358641b45fe23820c6feb0a92bd7055)、[后续释放修复 #142](https://github.com/Ciao1019/ArcMD/commit/be67e3d)。本地：[search.go](../internal/search/search.go)、[cache.go](../internal/search/cache.go)、[搜索入口](../internal/app/search.go)、[页脚](../internal/app/links.go)。

### F7. 长文档解析、图片与侧边栏的按需工作

可按控制点拆开采用：

- 减少 Markdown 重复内联解析、避免长列表导入时反复复制前面全部块
- 首次布局预留行数组空间，跳过非悬停列表编号和静止表格的重复几何计算
- 图片先读取尺寸，接近可见区域才解码；显示图按需缩小，裁剪仍读取原图
- 后台驻留文档释放位图，保留光标、滚动与撤销；大量展开的侧栏只构建可见行

我们已有文档关闭资源释放、位图像素回收、编辑器虚拟化和后台目录扫描，不能把这整组称为“从无到有”。应对照现有图片缓存和文件树逐项接入；上游新代码卡片专用缓存、章节嵌入专用遍历优化，只有采用相应功能后才需要。

来源：[长文打开](https://github.com/Ciao1019/ArcMD/commit/5b25c551f33b095ad78f410b17a8692884c74b94)、[内联解析](https://github.com/Ciao1019/ArcMD/commit/ce0914ae287b06cf5b4c441e4216061ec12a8434)、[列表与表格](https://github.com/Ciao1019/ArcMD/commit/1c59b4ed626f72991d909a2d2b8953e4a4dff43e)、[图片与侧栏](https://github.com/Ciao1019/ArcMD/commit/1bd5325c4baf58833b0a2b7b45b39a07b1dac39d)。本地：[文档资源](../internal/app/document.go)、[侧栏](../internal/app/sidebar.go)、[现有位图缓存测试](../internal/app/document_cache_test.go)。

### F8. 启动恢复与内置控件语言

- 上游新增崩溃日志与启动恢复保护：如果上次在恢复文档期间崩溃，下次可以跳过该恢复，避免反复启动即崩溃。FreeFolio 已有首帧后恢复和后台加载，但没有发现对应的恢复失败保护。值得配合 F1 增加明确的恢复入口；不得默默抹去用户的分屏记录。来源：[v0.5.6](https://github.com/Ciao1019/ArcMD/commit/8b5569d97358641b45fe23820c6feb0a92bd7055)、[Windows 日志句柄修复](https://github.com/Ciao1019/ArcMD/commit/85e8826)
- 上游在应用就绪时同步 MyGo 内置控件语言，并在“跟随系统”时清除固定语言覆盖。FreeFolio 当前仍在窗口已存在时调用固定语言设置；可跟进，需测重启和系统语言变化。本次仅作源码确认。来源：[语言修复](https://github.com/Ciao1019/ArcMD/commit/92f36f54b2b98adef623f3430e89c05a9efbab29)、本地 [applyLanguage](../internal/app/app.go)

### F9. MDZip 的兼容性取舍

当前 FreeFolio 遇到符号链接或特殊文件条目会拒绝整个包。上游改为先核查路径，再跳过该条目并展示警告，正常文档仍可阅读。值得考虑，能减少一个不可用条目阻断整个包的情况。

这是拒绝策略的变化，不是当前存在越界漏洞。若采用，保持绝不解引用、不释放到磁盘、危险路径仍报错，并保留警告。不要把这项放宽套到插件安装或普通 ZIP 导入。

来源：[MDZip 修复](https://github.com/Ciao1019/ArcMD/commit/f92419d)、本地 [reader.go](../internal/mdz/reader.go)。

## 三、最值得考虑的功能

| 编号 | 功能 | 对 FreeFolio 的增量与建议 |
| --- | --- | --- |
| N1 | 浏览器剪藏 | 优先候选。同栈纯 Go 接收端，支持新笔记、追加、今日笔记和数据库记录，包含来源 URL 查重、图片及可选 AI 整理。比重新移植 Nowen 的服务端更贴近现有架构 |
| N2 | Word 与长图片导出 | 优先候选。把笔记导出为 `.docx`，包含表格、图片和原生 Word 公式；长图片支持 PNG/JPEG、复制及长文分片。我们已有 PDF/HTML、白板 PNG/SVG，真正新增是笔记 Word/长图片 |
| N3 | Markdown 章节嵌入 | `![[笔记#标题]]` 在当前笔记只读展示源章节；源内容变化后更新，能跳回原文。比现有双向链接多出“直接复用章节内容” |
| N4 | 可配置快捷工具栏与标题快捷键 | 我们已有通用快捷键重绑；增量是常用编辑按钮的增删/排序、正文与 H1–H6 单独绑定，以及新文档是否默认使用 H1。优先减少常用操作步骤 |
| N5 | 目录可调与可选文档小地图 | 我们已有目录和文档结构图，但没有这组目录宽度/密度/左右位置设置，也未发现文档小地图。小地图能点击或拖动跳转，默认关闭；二者均要继续避让正文和滚动条 |
| N6 | 源码精确定位与双向分栏编辑 | 我们已有源码编辑和只读分栏预览。可先采用解析器提供的行列映射，减少切换模式的定位偏差；预览侧可编辑会改变现有契约，应单独确认。输入法、撤销、冲突与未编辑源码保留是验收重点 |
| N7 | 公式排版与导出增强 | 增加常见 AMS 符号、上下括号/标注、伸缩箭头、substack、array 列规则等，并完善 PDF/OMML。我们已有基础 TeX，不应整套重复建设；适合与 N2 的数学导出一起采用 |
| N8 | 代码块折叠、纯文本复制、块背景 | 代码块可折叠，复制为纯文本可直接去掉 Markdown 标记，段落/列表等块可加背景。功能有用，卡片外观和动画继续按本项目设计规范，不照搬 Ray.so 或液态玻璃 |

### 功能来源与采用边界

**N1 浏览器剪藏**：主提交 [#95](https://github.com/Ciao1019/ArcMD/commit/5fe127bc4b79e4283ddcd10d10996559a4b22834)，实现位于 `internal/clipper`、`internal/app/clipper.go`、CLI 控制入口。配套扩展 [arcmd-clipper](https://github.com/Ciao1019/arcmd-clipper/tree/0649b830b65470c0016ed06299eb394524f65f31) 已核对为 MIT，固定修订 `0649b830b65470c0016ed06299eb394524f65f31`。桌面端和扩展都有 ArcMD 宿主名、扩展 ID 与命令约定，必须一起改成 FreeFolio 标识并实际测试配对，不能只复制桌面端便宣称可用。保持现有鉴权、无窗口串行写入、撤销、输入法与外部修改保护。没有注册本机浏览器扩展或连接，也没有对真实网页做剪藏验收。

**N2 导出**：[v0.5.6 实现](https://github.com/Ciao1019/ArcMD/commit/8b5569d97358641b45fe23820c6feb0a92bd7055)，核心为 `internal/docx`、`internal/editor/docxbridge.go`、`internal/editor/imageexport.go`。这是从笔记生成新文件，不是编辑任意 Office 原文件，也不替代本项目仍待审阅的 [Office 原格式写回设计](../docs/office-editing-design.md)。需要对 FreeFolio 的属性、白板 AI 附件、数据库视图和特殊块逐项明确导出行为，不丢内容、不覆盖同名原文件。

**N3 章节嵌入**：[实现](https://github.com/Ciao1019/ArcMD/commit/fa8b211bbb818f0b7c6e15422f75368d033771c2)，核心为 `internal/app/note_section.go`、`internal/editor/note_section.go` 和 `internal/document/section.go`。上游已经处理标题补全、未保存源内容、相对资源与重命名联动。采用时复用本地窄 host 接口与后台读入路径，不把其 App 方法直接全部搬入。先保持只读引用，限制递归并明确循环引用错误。

**N4 工具栏与标题键**：[实现](https://github.com/Ciao1019/ArcMD/commit/f7e52e8)，核心为 `internal/app/custom_toolbar.go`、`internal/editor/quickactions.go`、`internal/app/keymap.go`。保留现有空间/分屏快捷键冲突处理及只读隐藏规则；不能默认抢占用户已设置的组合键。

**N5 目录与小地图**：目录在 [v0.5.6](https://github.com/Ciao1019/ArcMD/commit/8b5569d97358641b45fe23820c6feb0a92bd7055)，小地图 [#133](https://github.com/Ciao1019/ArcMD/commit/74ff8bb)，后续修复 [命中与滚动](https://github.com/Ciao1019/ArcMD/commit/ffb7503)、[高度变化与独立窗口](https://github.com/Ciao1019/ArcMD/commit/8fb8ecdf3b80e9a980f1d6bd0439468c240f5657)。若采用必须带上后续修复；本地已有 [可见内容布局约定](../docs/ui-design.md)，不可恢复上游会遮挡宽表、正文或滚动条的旧布局。

**N6 源码模式**：[精确定位](https://github.com/Ciao1019/ArcMD/commit/1bd5325c4baf58833b0a2b7b45b39a07b1dac39d)、[双向编辑](https://github.com/Ciao1019/ArcMD/commit/8b5569d97358641b45fe23820c6feb0a92bd7055)。本地 [source.go](../internal/app/source.go) 明确把预览编辑器设为只读。建议分成定位修复与交互升级两项，不机械替换整个模块。

**N7 公式**：[#107](https://github.com/Ciao1019/ArcMD/commit/6c544cf)、[OMML 适配](https://github.com/Ciao1019/ArcMD/commit/5664e7c)、[关系运算符边界](https://github.com/Ciao1019/ArcMD/commit/8c25b00)、[深度与负间距](https://github.com/Ciao1019/ArcMD/commit/8fb8ecdf3b80e9a980f1d6bd0439468c240f5657)。新增字体需补第三方与二进制例外登记；不能只取最初大提交而遗漏后续修复。

**N8 写作细节**：[代码块折叠](https://github.com/Ciao1019/ArcMD/commit/3a0643a)、[纯文本复制](https://github.com/Ciao1019/ArcMD/commit/e5771bf)、[块背景](https://github.com/Ciao1019/ArcMD/commit/d519c62)、[跨功能修复](https://github.com/Ciao1019/ArcMD/commit/d0c0284ad09ffec7adf5f900924cc3ccab26e7f4)。当前 [剪贴板实现](../internal/editor/clipboard.go) 已对代码、表格单元格等提供字面纯文本，缺的是通用显式入口与偏好。普通 Markdown 行内图片和部分 HTML 图片也已有支持，不应称全部缺失；`<picture>`、独立 SVG、尺寸和复杂混排应使用样本逐项核对后增补。

## 四、按需考虑与不直接跟进

| 上游内容 | 本地对照与处理 |
| --- | --- |
| 文件夹直接导入、新空间默认父目录 | 我们已有拖文件导入、拖文件夹建空间和笔记库迁移；侧栏/正文递归导入文件夹及父目录偏好仍有增量。可作为 N1 之后的收集体验补充；保留“挂载已有目录”与“复制导入”的区别 |
| 每文档同名 `.assets` 目录 | 我们已有笔记同目录、空间统一目录、共享目录和原位引用。上游“随笔记名维护一个独立资源目录”是可选新增模式，不替换现有默认值；改名/移动/撤销必须同步验证 |
| OpenCode Go 会话请求头 | 上游为 `opencode.ai` 域名的 Chat/Responses 请求添加稳定会话 ID，本地没有对应实现。使用该服务时值得跟进；不向无关供应商发送，客户端名称改为 FreeFolio |
| 公式首次点击只选中、再次激活源码 | 可减少误触，属于交互选择；与块左侧加号是否弹出菜单一起评估，不默认删除现有插入入口 |
| 纸面预设与 style.json | 可选个性化能力。需保持本地样式令牌与规范，面向普通用户优先可理解的设置；便携配置和自动热重载不是首批必需项 |
| Markdown 显式空行 | 我们已有额外空行保留，且本次 `<br>` 相邻空行样本通过。可参考其连续空行上限、复杂嵌套和撤销测试，不重复移植整个功能 |
| #144 白板打开卡死 | 上游根因是每帧调用关联文档扫描。本地没有该调用，且白板打开/恢复已有后台解析。因此不列为当前已知缺陷；未来增加“关联文档”时借鉴按需后台查询 |
| 白板箭头绑定重构 | 本地已有 dim0/canvas-harness 路线及 FixedPoint/orbit 等模型。只有逐场景验证后才考虑个别差异，不用上游实现覆盖现有 AI 连线、组合、锁定与撤销规则 |
| 嵌入 PDF/电子书/白板同帧切全屏修复 | 当前 fork 的 PDF 打开方式和白板编辑路径与上游不同，没有发现同样的内联与全屏控件重复构建路径；不列为已复现问题。EPUB 独立阅读器排除约定不因本次审查改变 |
| 外部空间“清空并隐藏” | 我们已有独立文件浏览模式，且本轮已有另一组文件归属改动。不能把上游内置外部空间的交互直接套入 |
| PDF 导出时路径快照 | 本地已经创建独立空间根和文档内容快照，并在原文件目录生成输出，不需要重复照搬上游该项修复；更复杂的附件样本仍可补覆盖 |
| 更多菜单自适应宽度、液态玻璃与全站风格统一 | 上游部分宽度/高亮修复依赖其新增菜单组件。我们使用自己的组件与规范，按实际问题选择行为，不整体迁移视觉风格，也未在本次做视觉验收 |

按需项来源：[目录与章节综合提交](https://github.com/Ciao1019/ArcMD/commit/fa8b211bbb818f0b7c6e15422f75368d033771c2)、[OpenCode 请求头](https://github.com/Ciao1019/ArcMD/commit/ef805a4)、[公式点击](https://github.com/Ciao1019/ArcMD/commit/6d37a3e)、[白板修复](https://github.com/Ciao1019/ArcMD/commit/113047b74001631c7f020bd5d94ab109fd7e439d)、[菜单一致性](https://github.com/Ciao1019/ArcMD/commit/0b7dde8599acc1ba7260916db02b5e6e0507d090)。本地依据：[白板入口](../internal/app/whiteboard.go)、[dim0 箭头](../internal/whiteboard/dim0_arrow.go)、[附件位置](../docs/attachment-locations.md)、[文件拖入](../internal/app/filedrop.go)、[PDF 导出](../internal/app/pdfexport.go)。

## 五、分支去重与下次起点

| 分支 | 本次核查终点 | 处理 |
| --- | --- | --- |
| main | `ebc4d5bb5b19a6b6547c72d3ee7e8805bddfe5bb` | 下次主分支增量起点 |
| codex/125-workspace-memory | `0b6effe292e9b5b541da0ec89719394194d2228b` | 与主分支 `be67e3d` 的源码树完全相同，不重复计入 |
| codex/140-ui-consistency | `0b7dde8599acc1ba7260916db02b5e6e0507d090` | 已由 #148 合入 main，没有独有提交 |
| codex/141-whiteboard-freeze | `c07d666fc102ab876ad2f9949033fd954c305572` | 补丁 ID 与 main 的 `113047b` 相同，已由 #144 采用，不重复计入 |
| 0.2.8 | `f8fe7b23981f669377c79d14539670728e803676` | 未变，沿用上次结论 |
| feat/database-engine | `1aa21aedfee621c23d205136954ef16a419c390f` | 未变，沿用上次结论 |

## 六、验证记录与交付边界

首次对照使用 Go 1.27.4、MyGo 0.10.0、`CGO_ENABLED=0`，隔离应用目录，运行原生组件的无窗口测试。核查期间工作区的 MyGo 更新到 v0.11.1，因此在该版本下重跑本地全部 6 个场景，结果不变。上游固定快照仍使用 v0.10.0。本次只在临时 overlay 中添加测试文件，没有编辑生产源码；不覆盖工作区其他进行中的改动。

| 对照探针 | FreeFolio | 上游 ebc4d5b |
| --- | --- | --- |
| TestUpstreamReviewCalloutTablesColdOpen | 失败：首帧空指针 | 通过 |
| TestUpstreamReviewCRLFEdit | 失败：输出混合换行 | 通过 |
| TestUpstreamReviewRichPasteRemoteImage | 失败：图片变成段落链接 | 通过 |
| TestUpstreamReviewFirstHeadingH2 | 失败：字号 34，期望 22 | 通过 |
| TestUpstreamReviewTagDepth | 失败：未拒绝 80 层标签 | 通过 |
| TestUpstreamReviewBlankBeforeBR | 通过 | 通过 |

大表格场景在依赖更新前额外重复一次，仅用于取得堆栈；不重复计算为第二项问题。之后因 MyGo 更新而重跑全部场景，也不重复计数。公式测试只证明存在输入边界差异，没有以极端数据尝试令应用崩溃。其余性能和功能建议是源码核查，没有运行完整功能验收。

核对时 MyGo 最新正式版为 v0.11.1。核查开始时上游和本地均锁定 v0.10.0；收尾时本地已由进行中的工作更新为 v0.11.1。本次未执行依赖升级，升级后的补充验证仍复现相同 5 项差异，说明这些问题不能仅靠升级 MyGo 解决。

建议顺序：F1–F5 → F6/F7 → N1/N2/N3/N4 → 目录与小地图、公式和写作细节。F8/F9 可按使用场景穿插。N6 的双向编辑、全局视觉变化和外部空间行为单独决定。

本次更新核查记录与本报告，未采用功能，`adoptedUpdates` 不变；未安装、打包、提交、推送或发布。临时源码回收，探针、日志与基准信息保存在本地忽略的 `output/validation/upstream-review-20261203/` 供后续复核。
