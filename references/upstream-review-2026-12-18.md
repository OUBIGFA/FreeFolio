# ArcMD 增量核查 · 2026-12-18

**优先处理 Markdown 重开后段落被并入公式、HTML 代码高亮卡住这两个问题。** 两项均在 FreeFolio 复现。日常编辑还可优先跟进空任务框、引用列表、公式层级、折叠块和表格粘贴。

从上次的 [ebc4d5b](https://github.com/Ciao1019/ArcMD/commit/ebc4d5bb5b19a6b6547c72d3ee7e8805bddfe5bb) 之后查到 [a25af9b4](https://github.com/Ciao1019/ArcMD/commit/a25af9b4f7e6d3f566fccf9183ed83a2a599e3ed)。主线新增 205 个可达提交，第一父链 167 个，涉及 796 个变更路径。期间发布 13 个正式版，范围为 v0.6.0 至 [v0.9.4](https://github.com/Ciao1019/ArcMD/releases/tag/v0.9.4)。v0.9.4 指向 [c2ee0fb0](https://github.com/Ciao1019/ArcMD/commit/c2ee0fb014cca3797ae8ba02c3393c680e652bd2)，之后还有 11 个主线提交。[完整差异](https://github.com/Ciao1019/ArcMD/compare/ebc4d5bb5b19a6b6547c72d3ee7e8805bddfe5bb...a25af9b4f7e6d3f566fccf9183ed83a2a599e3ed) · [上游更新日志](https://github.com/Ciao1019/ArcMD/blob/a25af9b4f7e6d3f566fccf9183ed83a2a599e3ed/CHANGELOG.md)

## 已复现的差异

在 Windows x64 用 Go 1.27.5、`CGO_ENABLED=0`，通过临时 Go overlay 对照 FreeFolio 和 ArcMD 主线。使用相同的 15 个输入，ArcMD 通过全部检查。FreeFolio 有 6 个输入通过，另 9 个输入出现下表所列差异。优先级按影响判断。

| 优先级 | 操作与输入 | FreeFolio 实测 | 上游结果与来源 |
| --- | --- | --- | --- |
| 高 | F1　从普通段落生成 Markdown 再重开，第一段为 `[重要]`，第二段为“收尾” | 两段合成一个公式块。另一例的字面文字 `\[a\]` 被改成 `\$a\$` | 两段和字面文字均保留。v0.9.4 [7d20e451](https://github.com/Ciao1019/ArcMD/commit/7d20e451c399a2d0ad347427ab85642dbf99978d)，发布后补充修复 [472fe875](https://github.com/Ciao1019/ArcMD/commit/472fe8753a1aca8ac46a09f95569da97400e33e3) |
| 高 | F2　给 HTML 代码块 `<p>1 < 2</p>` 着色 | 3 秒超时，栈停在 `highlight.go:801`。当小于号后面跟空格时，扫描位置一直不变 | 正常返回，拼接后的文字与原文一致。v0.8.4 [41507d29](https://github.com/Ciao1019/ArcMD/commit/41507d299c4d89d73292ab725c9bcedb5cb3f4e2) |
| 高 | F3　重开空任务 `- [ ]`（末尾有空格）及 `- [x]` | 两项均变成普通列表，第二项丢失勾选状态 | 保留任务类型与勾选状态。v0.9.4 发布后 [37da931a](https://github.com/Ciao1019/ArcMD/commit/37da931af487b914bf635a85d80cdf23b6edbef7) |
| 高 | F4　导入三行引用，依次为 `> 方案`、`> 1. 甲`、`> 2. 乙`，再接普通标题 | 只有“方案”属于引用，甲、乙变成顶层列表 | 一个引用内保留说明和两条可编辑列表项，标题在引用外。v0.8.4 [bdf28c0c](https://github.com/Ciao1019/ArcMD/commit/bdf28c0c747ff202346aa88b185ee823696528c6) |
| 中 | F5　有序列表中嵌套子项，在子项下放 `$$x=3$$`，再接第二项 | 公式与子项同为第 1 层，无法随子项折叠 | 公式位于第 2 层，可随子项折叠。v0.8.4 [37d8d709](https://github.com/Ciao1019/ArcMD/commit/37d8d709dfb7f375b199f0c8b922fbe1b3f2b986) |
| 中 | F6　阅读时收起 `<details open>`，再让导出器重建该块 | 输出变为 `<details>`，丢失作者设置的默认展开状态 | 仅折叠当前视图，导出仍含 `open`。v0.8.2 [0eb25b1f](https://github.com/Ciao1019/ArcMD/commit/0eb25b1f627e54215519a408d1ab6b4a38323f11) |
| 中 | F7　在 3×3 表格第 2 行第 2 列粘贴 2×2 表格片段 | A、B、C、D 以换行连接，全部进入一格 | 从落点起写入四格。上游还可在空间不足时扩展行列。v0.9.3 [166b244e](https://github.com/Ciao1019/ArcMD/commit/166b244e3521a0f856e0e72a62829bba7591ccac) |

对照通过的输入为普通正文、字面 `# 计划`、`- 字面`、`1. 字面`、四个空格开头的正文和带文字的已完成任务。F1、F6 测试的是重新生成 Markdown 的路径。F7 调用编辑引擎的 `Paste`，自动扩表只核对了源码。

本地复查入口为 [Markdown 读写](../internal/editor/markdown.go)、[代码高亮](../internal/editor/highlight.go)、[折叠状态](../internal/document/fold.go) 和 [表格粘贴](../internal/document/engine.go)。上游另跑过空任务、行首语法、字面方括号与前导空白、分语言高亮四组原有回归测试，均通过。

## 值得跟进的新功能

以下判断来自源码对照。按与 FreeFolio 现有工作流的关系排序。

| 功能 | 上游新增能力 | FreeFolio 对照与建议 | 来源 |
| --- | --- | --- | --- |
| 按文档记住阅读设置 | 分别记住缩放、阅读位置和手动只读状态，重启后恢复 | 已有[全局缩放](../internal/app/pagezoom.go)、[文件浏览标签内的锁定](../internal/app/filemode.go)和阅读位置。可补单篇持久化，覆盖重命名、移动和分屏 | [b7f5e679](https://github.com/Ciao1019/ArcMD/commit/b7f5e679afe9fd1bd4b57951b8d1158b7cef94aa) [63986e27](https://github.com/Ciao1019/ArcMD/commit/63986e27543c5d0bcf872ce8d646fe3d7e3b740a) [aba64757](https://github.com/Ciao1019/ArcMD/commit/aba647577d1fc63f5c0f53d34a89f95d1a4948be) |
| 标题和列表编号 | 可按文档开启多级标题和多级有序列表编号，目录和 PDF 可显示编号 | 适合长文档。保留原始标题、搜索文本和章节引用目标 | [4e7ab300](https://github.com/Ciao1019/ArcMD/commit/4e7ab300d028ff3be80664121321d387b5d2b78a) [67fdcd34](https://github.com/Ciao1019/ArcMD/commit/67fdcd342fd75a9a6eccca07425d28dc31c2d8d8) |
| 正文行内批注 | 选中文字讨论、回复、标记解决。独立文件保存批注，正文改动后按上下文重新定位，MCP 可访问 | 现有 [PDF 批注](../internal/app/pdfpages.go) 和 [Markdown 中的 HTML 注释](../internal/document/model.go)用途不同。需处理移动、复制、同步和无法定位的批注 | [7f449a86](https://github.com/Ciao1019/ArcMD/commit/7f449a869a16ab037136e0ee17f3b915a5303fc2) [aaa14b18](https://github.com/Ciao1019/ArcMD/commit/aaa14b188c8816602944db272470dbc88ac85612) |
| 知识卡片和阅读摘录 | 从正文选区、PDF 框选等入口生成 Markdown 卡片，记录来源，可检索、跨空间引用和显示公式 | 现有[摘录卡片](../internal/app/publishing.go)用于分享图片。可优先复用 Markdown、PDF 和章节引用入口 | [781d9e19](https://github.com/Ciao1019/ArcMD/commit/781d9e19622f0d397968bb00dbb5d9dc2fa519b9) [ce99022d](https://github.com/Ciao1019/ArcMD/commit/ce99022d044ab03f56ffb2d7f352d9b32e37acbf) |
| 表格与图片排版 | 表格垂直对齐、矩形选区批量样式、多格粘贴，多图同行拖排 | 已有[单元格选区、合并和水平对齐](../internal/document/cells.go)，也可恢复自适应宽度。先补 F7，再评估同行图片在其他 Markdown 阅读器中的表现 | [166b244e](https://github.com/Ciao1019/ArcMD/commit/166b244e3521a0f856e0e72a62829bba7591ccac) [fcaa4412](https://github.com/Ciao1019/ArcMD/commit/fcaa44122440bde58a39da962dd7b5777e6c150c) |
| 代码块与图表 | 搜索语言、手动格式化、粘贴时按语言格式化，Mermaid 时间线、跨层连线和子图布局，新增 Verilog 系列高亮 | 可沿用现有代码块和 [Mermaid](../internal/mermaid/) 入口。上游粘贴格式化默认开启，移植时需保留用户控制 | [acdf381e](https://github.com/Ciao1019/ArcMD/commit/acdf381edc68f370ac022f589bafd5722698741d) [cf02a887](https://github.com/Ciao1019/ArcMD/commit/cf02a887a43090568bfc52ba5559a91ceaabce1f) [a24948ef](https://github.com/Ciao1019/ArcMD/commit/a24948ef1096c23ea135d885b9904c5840ff3de0) [bfb78ac6](https://github.com/Ciao1019/ArcMD/commit/bfb78ac68a9f6cc1ffd9a5614a7d201a3bc36b5c) |
| 快速编辑 | 全角任务括号、跨块改样式、在成对标记内输入后套用格式、行内计算、Alt+↑/↓ 移动选区或块 | 已有[内容块和章节移动](../internal/app/palette.go)及 `==高亮==` 解析。可补源码移动、多块选区和中文输入，核对 Tab 与输入法行为 | [597749f9](https://github.com/Ciao1019/ArcMD/commit/597749f9799a04bf1da73318dbdbe4a569a63290) [d7a0dc86](https://github.com/Ciao1019/ArcMD/commit/d7a0dc864299948fa63eb0f66bd99e974b6c6723) [9b0c6102](https://github.com/Ciao1019/ArcMD/commit/9b0c610287865b354396e74096f201faeb45341f) [54f654f5](https://github.com/Ciao1019/ArcMD/commit/54f654f58d61d43f0f15085856d8056bc005a8f0) |
| 附件与链接 | 把普通文件复制到附件目录后插入可打开的链接，混合拖放按原顺序插入。网址可只解码显示文字，默认关闭 | 已有[引用原位置、共享目录与笔记同名目录](../internal/app/attachment_locations.go)。可为[混合拖入](../internal/app/filedrop.go)补齐普通文件的复制路径 | [69c1b7cb](https://github.com/Ciao1019/ArcMD/commit/69c1b7cb82eca2cb031aca04b8717bcb5f84ae4d) [b0e9c68c](https://github.com/Ciao1019/ArcMD/commit/b0e9c68ca813b9f83b2bf56abd3547574906a76a) [822e5899](https://github.com/Ciao1019/ArcMD/commit/822e5899d16d3a844ac933455261b2ab74ac6e88) |
| 导航与排版 | 文件名数字自然排序、收起侧栏和分栏状态记忆、隐藏页尾反向链接、单独设置西文字体并用于 PDF 和 DOCX | [文件树](../internal/vault/tree.go)按小写字符串排序，数字顺序值得补齐。已有[独立界面字体和正文设置](../internal/prefs/prefs.go)、分栏左右换位及可调宽侧栏 | [452521da](https://github.com/Ciao1019/ArcMD/commit/452521dad72a86f6fe21d0a403f2eae6ef4d8413) [d55a4b6e](https://github.com/Ciao1019/ArcMD/commit/d55a4b6e919187f9a8c049a059f33047ade3d306) [37d2df1b](https://github.com/Ciao1019/ArcMD/commit/37d2df1b6d653db69594f381d5dfcc77f6f17e0a) [e296c39a](https://github.com/Ciao1019/ArcMD/commit/e296c39a9ac32c36da1f26d242d9dd9b58626cdb) [847e7c9d](https://github.com/Ciao1019/ArcMD/commit/847e7c9da0632619c8d7ae337c009fff4955d47a) |
| OneBot 与本地工具 | 助手可调回答字号、滚动方式和发送键，支持对话内 Mermaid 预览。命令行可预演、查询参数和指定打开视图 | 已有[历史会话、排队和可审阅编辑](../docs/onebot.md)及本地 CLI/MCP。可单独补发送偏好、图表预览和一次性指定富文本、源码或分栏模式 | [3ea60dae](https://github.com/Ciao1019/ArcMD/commit/3ea60dae9669347ca97ec1cf17d9771479c74838) [d21f0a64](https://github.com/Ciao1019/ArcMD/commit/d21f0a64d1ba1d36978d2ff17d9d5cc22d285599) [e8c765cb](https://github.com/Ciao1019/ArcMD/commit/e8c765cba571cd27fd039a1ba056aba7bb68abc5) [8277127f](https://github.com/Ciao1019/ArcMD/commit/8277127f24ed47d7003c4695ba0a9f05bb3c7782) [58cf4c4f](https://github.com/Ciao1019/ArcMD/commit/58cf4c4f1fe92fce93dcbdab39965187a66bb422) |

## 其他修复与性能优化

| 场景 | 上游变化 | FreeFolio 核查结论 |
| --- | --- | --- |
| 长文滚动与切换视图 | 缓存行位置与排版，减少纯滚动时的布局工作，源码换行后按可见内容对齐，跨模式保留位置。[acdf381e](https://github.com/Ciao1019/ArcMD/commit/acdf381edc68f370ac022f589bafd5722698741d) [93cd0b91](https://github.com/Ciao1019/ArcMD/commit/93cd0b910f9919ad88dd48c101334ff0dd2842ce) [c791a65e](https://github.com/Ciao1019/ArcMD/commit/c791a65eee14a1bfdc08db91ef9863690083223f) [a25af9b4](https://github.com/Ciao1019/ArcMD/commit/a25af9b4f7e6d3f566fccf9183ed83a2a599e3ed) | 已有[长文虚拟化](../internal/editor/virtualize.go)、[可见行高亮与分栏同步](../internal/app/source.go)。可优先对照长行换行、快速滚动和切换视图后的落点 |
| 多文档内存与空闲功耗 | 视图卸载后释放后台排版与图片缓存，保留光标、滚动和撤销。单文档超过 16 张图片或 32 MiB 位图时，按需回收视口外的缓存，避开预加载和加载中的图片，空闲时减少动画唤醒。[6c0e8fb5](https://github.com/Ciao1019/ArcMD/commit/6c0e8fb525dc67e2dbd1e3adbd0aef0ee42955ae) | 已有[图片像素释放](../internal/app/document.go)和部分排版缓存上限。值得实测连续切换图文笔记的内存、切回延迟及空闲 CPU |
| 数据库 | 修复预览切换重影、属性与正文过期、标题改名未同步、焦点被抢、链接悬停换行、弹出编辑器归属错误。[93cd0b91](https://github.com/Ciao1019/ArcMD/commit/93cd0b910f9919ad88dd48c101334ff0dd2842ce) [b484d68c](https://github.com/Ciao1019/ArcMD/commit/b484d68c11140bc941079d127cc9339792073423) [de53fff7](https://github.com/Ciao1019/ArcMD/commit/de53fff777a7358bdc1b23733e7620a95a17c7f5) [59c5e509](https://github.com/Ciao1019/ArcMD/commit/59c5e50991a1069301445d30cb96f6c73b7564db) [0cb870e7](https://github.com/Ciao1019/ArcMD/commit/0cb870e7b2b71f3afadfe6240b5fc43b10b77a55) | 本地[数据库视图](../internal/editor/dbview/)已独立演进。优先复查多视图同时打开同一记录时的编辑与焦点 |
| 输入、拖放与导航 | 修复中文引号重复、悬浮菜单提前关闭、书签点击、拖动折叠章节丢子块、选区移动错位和切模式丢焦点。[89ff46ff](https://github.com/Ciao1019/ArcMD/commit/89ff46ff40f94ed4554f451cc88fe3732118fd2a) [e1d756a1](https://github.com/Ciao1019/ArcMD/commit/e1d756a107329546221e6bd23718259bb4265045) [bdf28c0c](https://github.com/Ciao1019/ArcMD/commit/bdf28c0c747ff202346aa88b185ee823696528c6) [f3a7c7b3](https://github.com/Ciao1019/ArcMD/commit/f3a7c7b3a0fd64789073a586e6e4931610649942) [eb5d6e74](https://github.com/Ciao1019/ArcMD/commit/eb5d6e74faed65dc7e3013f8c6902163dda8a0ea) [9c6797d0](https://github.com/Ciao1019/ArcMD/commit/9c6797d0e5fe1ebdb73db64f5b224424f1c4c146) | 可对照本地输入法、撤销、分屏和折叠状态。上述问题尚未在本地逐项复现 |
| 公式与媒体 | 修复 TeX 撇号、区间、罗马体作用域及 PDF 间距，补充因果符号。支持动态 WebP 预览。[d4a08d92](https://github.com/Ciao1019/ArcMD/commit/d4a08d927b23316892ec9de8e777a56093e8baf5) [46aeeaec](https://github.com/Ciao1019/ArcMD/commit/46aeeaec6f63e78ddeeb8cacf525a6ae940bf33d) [2a264721](https://github.com/Ciao1019/ArcMD/commit/2a2647210e9c274697e9669f14dd5509cec7fc51) [9516731f](https://github.com/Ciao1019/ArcMD/commit/9516731fb5f25e99d8be411d174c101b3e3b3362) [f6d6c1e2](https://github.com/Ciao1019/ArcMD/commit/f6d6c1e2165b3f2b1963b65f3cb57d66c6470dea) [3a039c10](https://github.com/Ciao1019/ArcMD/commit/3a039c1092979591d5adf48d268e16328b8becee) | 已有 [GIF 动图](../internal/app/gif.go)。新增价值在动态 WebP 和公式排版、导出一致性 |

性能项仅核对实现。ArcMD 当前使用 MyGo `v1.0.0-beta.14`，FreeFolio 锁定最新正式版 `v0.11.1`。滚动、重绘与缓存释放依赖不同版本的界面 API。本次未测帧率、内存节省或真机桌面体验。[上游依赖](https://github.com/Ciao1019/ArcMD/blob/a25af9b4f7e6d3f566fccf9183ed83a2a599e3ed/go.mod) · [本地依赖](../go.mod)

## v0.9.4 发布后的 11 个提交

| 范围 | 主线新增内容 | 对应提交 |
| --- | --- | --- |
| 编辑与保存 | 成对标记内输入自动套用格式，保留字面括号与前导空白，空任务重开仍为复选框 | [d7a0dc86](https://github.com/Ciao1019/ArcMD/commit/d7a0dc864299948fa63eb0f66bd99e974b6c6723) [472fe875](https://github.com/Ciao1019/ArcMD/commit/472fe8753a1aca8ac46a09f95569da97400e33e3) [37da931a](https://github.com/Ciao1019/ArcMD/commit/37da931af487b914bf635a85d80cdf23b6edbef7) |
| 阅读与导航 | 每篇文档记住只读状态，源码滚动更平滑，切换视图保留阅读位置 | [aba64757](https://github.com/Ciao1019/ArcMD/commit/aba647577d1fc63f5c0f53d34a89f95d1a4948be) [a25af9b4](https://github.com/Ciao1019/ArcMD/commit/a25af9b4f7e6d3f566fccf9183ed83a2a599e3ed) |
| 附件和图片 | 普通文件可作为附件链接插入，独占一行的图片及图注改为默认左对齐 | [69c1b7cb](https://github.com/Ciao1019/ArcMD/commit/69c1b7cb82eca2cb031aca04b8717bcb5f84ae4d) [961f15b9](https://github.com/Ciao1019/ArcMD/commit/961f15b97d212e369d0a2be3c6dd7fa1d05e4dc0) |
| 图表与代码 | Mermaid 流程图可连到子图，支持 Verilog、SystemVerilog 和 UVM 高亮 | [a24948ef](https://github.com/Ciao1019/ArcMD/commit/a24948ef1096c23ea135d885b9904c5840ff3de0) [bfb78ac6](https://github.com/Ciao1019/ArcMD/commit/bfb78ac68a9f6cc1ffd9a5614a7d201a3bc36b5c) |
| 数据库与 PDF | 属性编辑浮层归属打开它的视图，macOS 离线搜索 PDF 时避开 PDFKit | [0cb870e7](https://github.com/Ciao1019/ArcMD/commit/0cb870e7b2b71f3afadfe6240b5fc43b10b77a55) [026b6423](https://github.com/Ciao1019/ArcMD/commit/026b6423d2e62028c8a9ad20beac1f64f6eef8f2) |

## 已有能力和项目边界

- FreeFolio 已提供托盘驻留、可调侧栏、自定义工具栏、查找替换、文件浏览、按最深空间打开、浏览器剪藏和附件清理。上游还提供工具栏拖排、同目录临时树和直接输入网址剪藏，可以单独评估。[设置](../internal/app/settings.go) · [导航与剪藏](../docs/navigation-and-workflows.md) · [ba046ee7](https://github.com/Ciao1019/ArcMD/commit/ba046ee75acb55632d8eabc42c6186678bc89b43) [e296c39a](https://github.com/Ciao1019/ArcMD/commit/e296c39a9ac32c36da1f26d242d9dd9b58626cdb) [3ea60dae](https://github.com/Ciao1019/ArcMD/commit/3ea60dae9669347ca97ec1cf17d9771479c74838)
- 上游的空间书桌、日夜主题、彩色标签、桌面伙伴、繁体中文、插件更新和云端空间发现均有增量。云端空间列举与拉取依赖上游插件协议，FreeFolio 的 GitHub、WebDAV、S3 各有绑定和同步基线。[云端同步](../docs/cloud-sync.md) · [b1dc28ad](https://github.com/Ciao1019/ArcMD/commit/b1dc28ad4404ad8431280a856917ea2dba08ce78) [3ea60dae](https://github.com/Ciao1019/ArcMD/commit/3ea60dae9669347ca97ec1cf17d9771479c74838) [c85ea9a8](https://github.com/Ciao1019/ArcMD/commit/c85ea9a810327965e8c4dcfdace01cc8afe686ce) [ac2610be](https://github.com/Ciao1019/ArcMD/commit/ac2610bede5447d6a93e2e69bf259be46af5227c) [3a05b222](https://github.com/Ciao1019/ArcMD/commit/3a05b22212b2828743732d29006a31436d93a85b)
- 上游图片默认左对齐与 FreeFolio 的独行媒体默认居中冲突。分栏双向编辑修复以两侧可写为前提，FreeFolio 的预览侧只读。内置剪藏浏览器、EPUB、外部空间、更新提示和自动写入策略也受已有项目约定限制。[上轮采用范围](../docs/upstream-nowen-adoption.md) · [961f15b9](https://github.com/Ciao1019/ArcMD/commit/961f15b97d212e369d0a2be3c6dd7fa1d05e4dc0) [89ff46ff](https://github.com/Ciao1019/ArcMD/commit/89ff46ff40f94ed4554f451cc88fe3732118fd2a) [b30179db](https://github.com/Ciao1019/ArcMD/commit/b30179db9b130465aeedb492bf4881c3fc8161a5)
- 平台增量包括 Android 构建、Linux AppImage、macOS 公证和 Homebrew。匿名统计合入后已撤回，撤回后的源码树与合入前一致。[fcaa4412](https://github.com/Ciao1019/ArcMD/commit/fcaa44122440bde58a39da962dd7b5777e6c150c) [92dcf130](https://github.com/Ciao1019/ArcMD/commit/92dcf1301fd12e770c54f597212308289e9fc71d) [5efa0e0e](https://github.com/Ciao1019/ArcMD/commit/5efa0e0e3d67df3aefa7fd7453e9ed288443b622) [7545df30](https://github.com/Ciao1019/ArcMD/commit/7545df30b4351416fe5edf9c460263b8f4f53aaf) [62c1a052](https://github.com/Ciao1019/ArcMD/commit/62c1a0527a22d1cc845e8ed0068dd689825fcb72)

## 核查依据

FreeFolio 对照提交为 `f7930eeecf35da157d1ed622c912bc3ff4873417`。本次只更新核查记录，功能采用范围仍以 [第三方清单](../third_party/manifests/upstreams.json) 为准。

`upstream/main` 终点为 `a25af9b4f7e6d3f566fccf9183ed83a2a599e3ed`。远端共 51 个分支，除主线外，5 个分支与上次相同，5 个新增分支的末次提交已进入主线历史，21 个与主线对应提交的完整源码树相同，14 个分支与对应主线提交的变更文件及其前后内容相同。余下 5 个分支逐文件对照增删行，其中 4 个与主线的增删行及次数相同，Mermaid 分支改动包含在主线更大的合并中。本轮没有额外的分支独有功能。

<details>
<summary>其他 50 个分支的末次核查提交</summary>

| 分支 | 末次提交 | 主线对应关系 |
| --- | --- | --- |
| `0.2.8` | `f8fe7b23981f669377c79d14539670728e803676` | 与上次相同 |
| `codex/125-workspace-memory` | `0b6effe292e9b5b541da0ec89719394194d2228b` | 与上次相同 |
| `codex/140-ui-consistency` | `0b7dde8599acc1ba7260916db02b5e6e0507d090` | 与上次相同 |
| `codex/141-whiteboard-freeze` | `c07d666fc102ab876ad2f9949033fd954c305572` | 与上次相同 |
| `codex/212-preserve-details-open` | `c1ff5a917e4d0114192f0168643b48ab0b4cfd0c` | 变更文件对象相同 `0eb25b1f` |
| `codex/document-replace` | `606a591912579dc91470a8e71754ef7d43868d58` | 增删行相同 `dabd292f` |
| `codex/fix-html-fence-text` | `6bd4c732978d6c4557b045c56ab2d9c8c5fedfa3` | 源码树相同 `41507d29` |
| `codex/fix-long-markdown-source` | `a02c494a8976cbacc6e146da9be1c7bb715e4bcd` | 变更文件对象相同 `c791a65e` |
| `codex/fix-math-and-image-parsing` | `a1be3a173d526af63fb7198d62dbd801d8c23857` | 源码树相同 `46aeeaec` |
| `codex/fix-mermaid-tab-indent` | `cb63e946890066d6037d468987647a2b6a575216` | 变更文件对象相同 `1c2a7731` |
| `codex/fix-mode-shortcut-followup` | `5d2cd8ebd5460b3a186011b99dea436389049e6a` | 变更文件对象相同 `9c6797d0` |
| `codex/fix-nested-list-math` | `6eacc1665ec572042a19e3ab89f5ebb03c1c159d` | 源码树相同 `37d8d709` |
| `codex/fix-outline-flicker` | `00074d3fd0b0910f730c5562ea0e7816b0313949` | 源码树相同 `c6a40d9b` |
| `codex/fix-plugin-update-confirmation` | `4cae69c6694101c0812e517211a10d01f0d5e130` | 源码树相同 `69f483a1` |
| `codex/fix-quoted-lists-and-bookmark-clicks` | `ddb2533163582574f567fd127ffff2570c02c0cc` | 变更文件对象相同 `bdf28c0c` |
| `codex/fix-sidebar-drag` | `b76fc8ff34bc590c35201cf098a1edaf247488e0` | 变更文件对象相同 `7aafe529` |
| `codex/fix-source-split-reflow` | `a8bc7ee955a8ea4ec419d12f736018d68ce4494d` | 源码树相同 `3e4ccfa3` |
| `codex/fix-sync-ui-review` | `ed24ee88d43f3b69dd092bb2f99d832284f670d2` | 源码树相同 `4fbb1cd6` |
| `codex/fix-tex-prime` | `9884b9c3d8eae1f8de031da082c91e84ac86a9b3` | 变更文件对象相同 `d4a08d92` |
| `codex/fix-webp-preview` | `70d34347f624c4cd1e72a494354c39da66360549` | 变更文件对象相同 `3a039c10` |
| `codex/fix-wheel-scroll-at-edges` | `5f97257f34c0f71c0e328bf551b0494b0876c7d6` | 变更文件对象相同 `b7df1d38` |
| `codex/heading-font-weight` | `b33d694c9a782effffe3fdbf69aa7923e5639df0` | 已合入 |
| `codex/heading-start-paragraph` | `b7b5a0d5336cdce56cdebf92e6e3b7f5b986756d` | 已合入 |
| `codex/mermaid-subgraph-layout` | `b190e469fa7f2b00b658714a70d4660a77404ba7` | 包含在 `48ac8e3f` |
| `codex/pin-project-gofmt` | `d6d6455633629ce28d90de2419790700feabc788` | 变更文件对象相同 `573b006e` |
| `codex/sidebar-zh-hant-followup` | `18ac568b252db82e8e422f3c313e7ade33c4cbe2` | 源码树相同 `bb61b22d` |
| `codex/test-sidebar-folder-time-order` | `b2c075c14198b40e00757abda56fea893ea3e4f8` | 变更文件对象相同 `376efd85` |
| `codex/tex-because-therefore` | `d03191164d9df368e1fd33401a2befed67713a3b` | 源码树相同 `f6d6c1e2` |
| `codex/upgrade-mygo-0.11.1` | `526b96811109045d5abd3001ff2b9e381b45bf07` | 已合入 |
| `docs/branch-naming` | `8de21d88176b11843a438f460ca9bdcaba1cbb44` | 源码树相同 `8bf9ea8d` |
| `feat/database-engine` | `1aa21aedfee621c23d205136954ef16a419c390f` | 与上次相同 |
| `feat/linux-appimage` | `06c1818b7a0bd976c1ef1947c91e5c78aec2a3f1` | 源码树相同 `92dcf130` |
| `feat/paired-inline-markdown` | `1e7dedd384d01d0c13148968022b804537021d32` | 增删行相同 `d7a0dc86` |
| `feat/persist-document-locks` | `8d026faefa5c29543b36823c46a28078edb054a0` | 源码树相同 `aba64757` |
| `feat/toolbar-drag-preview` | `690891b9e0282da0f98dcea6b5ce0863f61cec84` | 源码树相同 `ba046ee7` |
| `fix/database-property-popovers` | `fd1c878b37ea737243550e92ebe49e8c2de0b28f` | 增删行相同 `0cb870e7` |
| `fix/drop-order-and-move-line-selection` | `8bc73904efaab7a69d5978b06128a07e1b9837c7` | 源码树相同 `b0e9c68c` |
| `fix/editor-space-input` | `9dd2a8f8aec48f928141c2c48fed6261205f74f4` | 已合入 |
| `fix/empty-markdown-tasks` | `82ceec37239dfc569091d8a1036a7862b6e308a0` | 增删行相同 `37da931a` |
| `fix/inline-code-backticks` | `21b476e487525aa5c429097d8dabfad59aa9e37f` | 变更文件对象相同 `20652df6` |
| `fix/inline-comments` | `18c043565688d107f248f4c24eef251d61c3701e` | 源码树相同 `7f449a86` |
| `fix/natural-name-sort` | `f81f8f01abda05489434a40730a464537074530c` | 源码树相同 `452521da` |
| `fix/offline-pdf-search` | `4e09c3533ca7d45deaa00f3451e22652013e741f` | 变更文件对象相同 `026b6423` |
| `fix/pdf-zoom-and-window-reload` | `7dd4e76a26c08212eb953583cb83d708f653a315` | 源码树相同 `63986e27` |
| `fix/plugin-edits-and-folded-drops` | `5b75afd91972c705dee3f4c6fd143915baa8b8d4` | 源码树相同 `f3a7c7b3` |
| `fix/reduce-document-memory` | `e0237d0e2dd404f84b46f0e85b76a5ce133b35c8` | 已合入 |
| `fix/release-regressions` | `cd7bba6ae207ffd06653603ea2eb005b156fb9a6` | 源码树相同 `469c198b` |
| `fix/tex-roman-scope-pdf-spacing` | `5c2ad7a2c66d309f450c6c1ce139560eef657aba` | 变更文件对象相同 `2a264721` |
| `fix/wiki-preview-click` | `0451de6bde982a400936f02c0f289f356207d70e` | 源码树相同 `1aac9511` |
| `release/v0.9.1` | `b9e1b1eaaa8f8eb08649e5405d87f518f24fcafe` | 源码树相同 `3ca1bca8` |

</details>

## 实施与核对

本次采用范围截至 `a25af9b4`，保留 FreeFolio 的 Go 原生界面和 MyGo 正式版 `v0.11.1`。前面的复现结果来自实施前的版本。F1–F7 的对照用例已纳入 [编辑器回归](../internal/editor/upstream_december_test.go)。

| 原清单 | 操作与实现位置 |
| --- | --- |
| N1、N2 | 按文档恢复阅读设置，标题和列表编号可分别开启。见 [阅读位置](../internal/app/pagezoom.go) 与 [编号](../internal/editor/heading_numbering.go) |
| N3、N4 | 选区批注、回复、解决、原文定位和 MCP，Markdown 卡片、PDF 框选、来源跳转及跨空间引用。见 [知识卡片和批注](../internal/app/knowledge.go) |
| N5、N6 | 矩形表格操作、垂直对齐、批量样式、图片同行与重排。见 [单元格](../internal/document/cells.go) 和 [图片排版](../internal/document/imagerow.go) |
| N7、N8、N9 | 代码语言搜索、格式化、普通文件附件与混合拖放、Mermaid 时间线和子图。见 [代码格式化](../internal/editor/codeformat.go)、[附件](../internal/app/filedrop.go) 和 [图表](../internal/mermaid/) |
| N10、N11、N12 | 行内计算、全角任务、跨块样式、成对标记内输入和 Alt 方向键移动。见 [行内输入](../internal/editor/liveinline.go)、[移动选区](../internal/document/moveline.go) 与 [源码](../internal/app/source.go) |
| N13、N14、N15 | 数字自然排序、西文字体、PDF 与 DOCX 字体、侧栏收起和源码分栏偏好、隐藏反向链接。见 [设置](../internal/app/settings.go) |
| N16、N17、N18 | OneBot 字号、滚动、发送键和 Mermaid 预览，文档编辑预演、打开模式与参数查询，按需解码网址显示文字。见 [OneBot](../docs/onebot.md) 与 [导航](../docs/navigation-and-workflows.md) |

长文复用可见行排版和行位置索引。源码回到正文时按换行后的可见行定位。后台文档释放排版和位图。单文档图片缓存目标为 16 张、32 MiB，可见、预加载和加载中的资源优先保留。减少选区内的光标唤醒。数据库刷新按存储对象去重，预览按文档和记录标识维护，URL 操作预留宽度。侧栏复用路径索引，图片预览共用后台解码。输入、折叠拖动、导航、公式与动态 WebP 纳入回归范围。

Windows x64、Go 1.27.5、Core i7-12700K、MyGo 离屏测试，以下数据各取 15 次操作的平均值。20 万字符、900×650 窗口每次向下滚动 32 像素为 2.64 ms，释放排版后重新布局为 17.13 ms。1 万个文件和 2 千个文件夹两组侧栏分别为 1.20 ms 和 0.58 ms。可用 `BenchmarkDocumentViewport` 和 `BenchmarkLargeSidebar` 复核。测试未测整机空闲功耗和改动前后差值。
