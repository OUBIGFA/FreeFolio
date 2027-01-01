# ArcMD 增量核查 · 2027-01-01

**后续实施已覆盖 F1–F8 和 N1–N6。** 操作和限制见[使用说明](../docs/upstream-2027-01-01.md)。下文保留实施前的复现结果和建议。

[主线差异](https://github.com/Ciao1019/ArcMD/compare/247ca71e92be4200ff4fce86f9f69617b38e5811...17d2754fcf5559218dbf295e5e3a89dd41fb9bef)覆盖 41 个提交、382 个变更路径。其中 10 个提交到 [v1.0.3](https://github.com/Ciao1019/ArcMD/releases/tag/v1.0.3)（`091aac6e`），另外 31 个在该标签之后。

## 优先修复

### F1　回收操作中断后保留恢复副本

**实测**　在隔离目录建立含两个文件的文件夹，先创建应用内副本。用移动其中一个文件再返回错误的方式模拟部分回收。调用 [Bin.Recycle](../internal/trashbin/trashbin.go#L182) 后，应用内可列出的副本从 1 份变成 0 份。当前路径在回收失败、批注移回成功后调用 `Forget`，没有确认原件是否仍然完整。测试未操作真实共享盘或用户文件。

**建议**　参考 [#624](https://github.com/Ciao1019/ArcMD/commit/e0e957f59933df381addefec0e565820f0aabb5a)，优先保留并验证可恢复副本。回收失败时核对原文件、子目录和配套附件，部分完成时保留恢复入口。系统没有回收站、备份失败或文件过大时保留原件并提示。沿用 [FreeFolio 的删除约定](../internal/app/trash.go#L301)，不自动永久删除。

### F2　改名时尊重锁定，移动后能读到原章节

- **关闭且锁定的引用笔记被改写。** 确认 `Host.md` 的锁定设置已保存，关闭状态下把它引用的 `A.md` 改名为 `Longer.md`，磁盘内容从 `[[A]]` 变为 `[[Longer]]`。[自动更新引用](../internal/app/follow_move.go#L50)会临时打开关闭的笔记，未恢复[保存的锁定状态](../internal/app/pagezoom.go#L152)。建议复用锁定检查，保留原文并列出跳过的笔记。这与本地 Agent 直接编辑的检查是两条路径。
- **跨空间移动后章节失效。** 移动 `Bundle/Trip.md` 所在文件夹前，能读取 `Details` 下的 `Inside`。移动后，普通双链和嵌入都写入了 `//目标空间ID/Bundle/Trip#Details`。实际调用[双链解析](../internal/app/links.go#L168)命中目标文件，[章节加载](../internal/app/note_section.go#L60)却报“无法读取引用章节”。建议两处对明确指定的空间和路径使用同一解析规则，回归时核对章节正文、导出结果、别名、重名编号与未保存草稿。参考 [#673](https://github.com/Ciao1019/ArcMD/commit/583fa86b56d5f82f82793aa56a51e4d4608cac96)。
- **同名短链存在策略差异。** 同时有 `Trip.md` 和 `Journal/Trip.md` 时，把后者改名为 `New.md`，本地会把 `[[Trip]]` 和 `[[Journal/Trip]]` 都改名。上游 [#616](https://github.com/Ciao1019/ArcMD/commit/141fd35a96492414df9584e472a483dd3299cda9)保留有歧义的短链。FreeFolio [已按空间和路径排序选定目标](../internal/wiki/resolve.go#L23)，直接照搬可能改变短链打开的文件。建议保留本地解析顺序，验收时比较改名前后实际指向。

### F3　外部重载后在原位置继续输入

**实测**　在“编辑处”后输入 `ABC` 并保存，正文保持焦点，光标为 12。外部程序改标题并在前面插入一段，重载后原位置应为 20，实测为 0，正文失去焦点。紧接着输入 `XYZ` 没有进入正文。另一次在 `pinyin` 组字期间重载，组字状态从进行中变为结束。已有未保存编辑的冲突保护与源码分栏滚动回归均通过。

**建议**　参考 [#681](https://github.com/Ciao1019/ArcMD/commit/5b1da3e4d590577834635768ff5244a5beb1071b)，从[文件监听](../internal/app/watch.go#L312)和[替换文档](../internal/app/split.go#L615)入手，保留焦点、选区、组字与阅读位置。按实际文本变化重新定位，在撤销时保护外部写入。覆盖手动重载、合并、历史恢复与源码编辑，保留分栏预览只读。上述扩展场景未逐项复现。

### F4　点击禁用的发送按钮时保留组字

**实测**　在 OneBot 空输入框中开始拼写 `zhao`，确认“发送”处于禁用状态。点击后输入框失焦，草稿从空变为原始拼音 `zhao`。没有发起模型请求。

**建议**　参考 [#619](https://github.com/Ciao1019/ArcMD/commit/69e0e5e16033889dc59ca2338c304e08ddf720c7)，在[圆形按钮](../internal/app/qaview.go#L344)禁用时保留输入焦点，核对[发送、排队和插入](../internal/app/onebotconversation.go#L497)在组字期间都不会提交未选定的候选词。

### F5　保留 Markdown 字面符号，避免误收标签

**实测**　键入 `\#abc` 后导出得到 `#abc`。对 `\#abc #real` 走[搜索正文提取](../internal/app/search.go#L136)和[标签提取](../internal/search/search.go#L123)，得到 `abc` 和 `real` 两个标签。普通粘贴 `\#` 时，正文仍显示反斜杠，导出时变成两个反斜杠。将 `A` 改名后，`[[A|\#one]] [[B|\#two]] and \#note` 中三处反斜杠全部丢失。普通 Windows 路径样例保持原样。

**建议**　一起核对输入、复制粘贴、导出、双链改名和搜索索引。纯文本粘贴、路径、代码与公式保持原语义。参考 [#537](https://github.com/Ciao1019/ArcMD/commit/224e03f587d97378ffa5117935462ffa5b53c8bf)、[#659](https://github.com/Ciao1019/ArcMD/commit/a465109a7c0fee535072a9ca5d38718d80917a9a)、[#670](https://github.com/Ciao1019/ArcMD/commit/6cb57c11086f774b27e123af271dd23adbb503e1) 和 [#674](https://github.com/Ciao1019/ArcMD/commit/16689d515e08a10552e0861c8f94bde535bdd2a5)。

### F6　减少长段落重复排版，保持组合表情完整

对单段中交替出现的按键样式 `test` 和普通文本 ` text `，调用[按键与标注间距计算](../internal/editor/annotate.go#L303)。以下是两次独立运行的耗时，单位为毫秒，均取近似值。仅测该函数，不能据此推算整篇文档打开耗时。

| 单段按键数 | 100 | 200 | 400 | 800 |
| --- | ---: | ---: | ---: | ---: |
| 第一次 | 15 | 53 | 224 | 1,102 |
| 第二次 | 30 | 84 | 428 | 3,514 |

当前实现对每个间距反复切分整段，末尾按单个 Unicode 码点切分。样例中 `1️⃣`、家庭表情和国旗都被拆为两段，拼接后字符仍完整。建议一次计算并复用间距，按用户看到的完整字符划分边界。优先核对按键和手绘标注，再检查公式、PDF、图表与回答中的同类边界。未验证各处最终绘制效果。参考 [#680](https://github.com/Ciao1019/ArcMD/commit/d89799bf90e90d81fc884627787680514ea7e5e2)、[#690](https://github.com/Ciao1019/ArcMD/commit/8e68196e5319b867f945fa1925dab7bda1c79eeb)、[#692](https://github.com/Ciao1019/ArcMD/commit/3faacd0622f78a9c0e718a72699bb3552c10e209)。

## 两项范围较小的修复

| 编号 | FreeFolio 实测 | 建议 |
| --- | --- | --- |
| F7　普通表格排序 | 对 `12 / 1,5 / 3,25 / -0,5 / 0,125` 升序排列，得到 `-0,5 / 12 / 1,5 / 0,125 / 3,25`。[排序逻辑](../internal/document/sort.go#L63)直接去掉逗号。千分位对照样例正确 | 参考 [#535](https://github.com/Ciao1019/ArcMD/commit/28926a67c3a597f27e6117d650ba457d2d28c8cc)，按整列判断小数逗号与千分位。该例应为 `-0,5 / 0,125 / 1,5 / 3,25 / 12`。上次处理的是数据库 CSV 导入 |
| F8　标题自动编号 | 开启自动编号后，[编号计算](../internal/editor/heading_numbering.go#L11)仍给“1. 介绍”和“2. 配置”分别添加 1 和 2 | 参考 [#626](https://github.com/Ciao1019/ArcMD/commit/50dcde84f8a5d3f7a3bed0d0ea92d8d1941502b7)，手写编号不重复显示，后续无编号标题连续计数，年份和版本号保留 |

## 值得跟进的新功能

| 顺序 | 用户能做什么 | 实现范围与边界 |
| --- | --- | --- |
| N1 | 复制单张 Mermaid 图，另存 PNG 或 SVG | 复用现有 [PNG 绘制](../internal/editor/docxbridge.go#L148)和 [SVG 生成](../internal/editor/htmlexport.go#L335)。导出整图，支持 1–3 倍 PNG、主题背景、白底和透明背景，超大图提示改用 SVG。滚动后菜单仍对准图表。[#614](https://github.com/Ciao1019/ArcMD/commit/959312299c24acfcfd370853e1db930b441f7b50) · [菜单定位](https://github.com/Ciao1019/ArcMD/commit/8f0557645698c964d237ca59a352cbea35ed5561) |
| N2 | 输入三个反引号和语言前缀时补全代码块语言 | [现有补全](../internal/editor/complete.go)支持表情和提及。复用代码块语言清单，支持方向键、Tab、回车和 Esc。排除普通行内代码、转义和没有前缀的情况。[#611](https://github.com/Ciao1019/ArcMD/commit/9f8a74b3c8347a3376c994413f348b0d91e4d335) |
| N3 | 原生绘制 Mermaid 雷达图、看板和数据包位图 | [本地解析器](../internal/mermaid/mermaid.go#L173)已支持上一轮的类图、旅程图、C4 等。补齐 `radar`、`kanban`、`packet`，同步预览、语法高亮和导出。这里的看板是图表，与数据库看板分开。[#646](https://github.com/Ciao1019/ArcMD/commit/2e1604037da04142954682c6bbd0a7859494c588) |
| N4 | 手动拉取时保留未提交的同文件草稿 | 隔离 Git 仓库中，远端改第 1 行，本地改第 4 行。[当前拉取](../internal/gitsync/merge.go#L302)提示“合并会覆盖本地改动”，本地末行仍在。建议允许手动合并不重叠的草稿，冲突时保留编辑、取消、恢复和原分支校验。继续保护暂存区，保持[自动同步暂停规则](../docs/github-sync.md#L67)。改动范围较大，单独实施。[#617](https://github.com/Ciao1019/ArcMD/commit/2ed32b9f371d95506c0e22cfe871085564b24f96) · [#620](https://github.com/Ciao1019/ArcMD/commit/d3d192ff636f2a6df75526d765f50c29238bb5eb) |
| N5 | 给单个文件夹设置图标和颜色 | 保留默认配色和浅灰图标偏好，样式随文件夹改名和移动。建议只取自定义能力，避免改变现有侧栏、横栏布局与动效。[#683](https://github.com/Ciao1019/ArcMD/commit/87b606356e2afd75199b90c7270396ba6ebbc5de) |
| N6 | 在写作工具栏自选文档操作，给新表格指定默认样式 | [当前工具栏](../internal/app/custom_toolbar.go#L28)以插入、格式为主。可补只读、批注、历史、目录、缩放等操作和窄窗溢出菜单。默认表格样式只影响新建表格，不改已有文档与全局圆角。[#687](https://github.com/Ciao1019/ArcMD/commit/f5710b2c9d664562d1fc054f578987c846b39130) · [#679](https://github.com/Ciao1019/ArcMD/commit/984d67dfdd69ca551d402d89c8cee5ec7fdd2efd) |

## 可复用的测试和暂缓项

- **白板与剪藏已有对应保护。** 在 [白板保存入口](../internal/app/whiteboard.go#L288)移动图片并分别保存 `.excalidraw` 和 `.excalidraw.svg`，独立解读结果，图片引用、内嵌数据、翻转、扩展字段和新坐标均保留。[剪藏](../internal/app/clipper.go#L179)调用 `clip.save` 向普通笔记和每日笔记顶部插入内容，属性分隔线、标签、自定义字段、标题、链接中的 `%26` 与 `%23` 均保留。仅测本机接收与写入，未测试浏览器网页提取。[#672](https://github.com/Ciao1019/ArcMD/commit/6d5180dd996351fea94280ea52cf642059c08f25) · [#660](https://github.com/Ciao1019/ArcMD/commit/17d2754fcf5559218dbf295e5e3a89dd41fb9bef)
- **本地 Agent 直写。** [关闭文档锁定、只读与外部变更测试](../internal/app/agentctl_safety_test.go#L54)通过。可借用 [#644](https://github.com/Ciao1019/ArcMD/commit/840c9985c9cf87bda657eac689c78b00a6126579)的历史恢复、属性和嵌入写入场景补充回归。尚未覆盖所有编辑入口。
- **Windows 滚动与窗口变化。** FreeFolio 锁定的 MyGo 已高于上游的 beta.15。无窗口样例中滚轮反向立即生效，上下边缘均到位。真实设备空闲后首滚、全屏查看器缩放、对话框切换主题后焦点和滚动位置仍需实机核对。上游目录拖柄和多段提示框配色的实现与本地不同，[本地正文](../internal/editor/view.go#L2367)及[矢量 PDF](../internal/editor/vectorpdf.go#L970)已经使用正文色。[#619](https://github.com/Ciao1019/ArcMD/commit/69e0e5e16033889dc59ca2338c304e08ddf720c7) · [#693](https://github.com/Ciao1019/ArcMD/commit/5735edcf0ba0d9734be92d9ccaf102113fd72fff) · [#694](https://github.com/Ciao1019/ArcMD/commit/9581202ff8073b21474c7aef3d753b0643519a5f) · [#590](https://github.com/Ciao1019/ArcMD/commit/43734dd113a7176522c39730793b030f8af8df46)
- **Linux PDF 字体。** [本地搜索](../internal/pdf/fonts.go#L131)依赖固定目录。若跟进 Linux 导出，建议补充 Fontconfig、XDG 路径和链接目录去重。仅作源码核对。[#542](https://github.com/Ciao1019/ArcMD/commit/473df07d16ec9841c8697cc7699f3bab712da40e)
- **不建议引入**上游[使用统计和崩溃上报](https://github.com/Ciao1019/ArcMD/commit/c9ee279baf44d876217810903eca3ed100b15eb1)、手机专用回收逻辑、发布流程和外观整体替换。上次已核查的功能不因本轮发布说明再次列入。

## 核查依据

- 对照 FreeFolio `e6be289a9c23bc428450706225e43216d06a5ee3`。上游从 `247ca71e92be4200ff4fce86f9f69617b38e5811` 之后到 `17d2754fcf5559218dbf295e5e3a89dd41fb9bef`，第一父链同为 41 个提交。[上游许可](https://github.com/Ciao1019/ArcMD/blob/17d2754fcf5559218dbf295e5e3a89dd41fb9bef/LICENSE)仍为 MIT。未改动[采用清单](../third_party/manifests/upstreams.json)。
- Windows x64、Go 1.27.5、`CGO_ENABLED=0`。用临时 Go overlay 调用本地实现，检查文件、解析结果、无窗口输入状态与耗时，按上文样例对照上游源码和测试。共享依赖目录缺少部分生成文件，改从本机模块压缩包按项目锁定版本解出隔离副本。未运行上游程序、真实桌面或全量测试。
- 远端 73 个分支含主线。原 65 个分支与 [12 月 18 日](upstream-review-2026-12-18.md#核查依据)和 [12 月 29 日](upstream-review-2026-12-29.md#核查依据)记录一致。以下 7 个新增分支逐一按共同祖先比较。5 个分支与主线对应提交的变更文件及其前后内容完全相同，另外 2 个分支逐文件增删行及次数相同，没有额外的独有功能。

| 新增分支 | 末次核查提交 | 主线对应关系 |
| --- | --- | --- |
| `docs/roadmap-684` | `4d7e38239fa55fd977f1aeb204b01368489e1693` | 增删行相同 `00e36dff` |
| `feat/mermaid-radar-kanban-packet` | `9bc3206b1d3bbc9514f6cf72c2bb48b0729ba4c9` | 变更文件对象相同 `2e160403` |
| `fix/cross-space-wikilink-targets` | `6a63c8cdacd1a26e2866395de5fb7ebeb3b626c4` | 变更文件对象相同 `583fa86b` |
| `fix/preserve-drafts-and-branch-on-pull` | `62eaa784ba8a2ad2cc5bb44e0b33065b3a86bf2d` | 变更文件对象相同 `d3d192ff` |
| `fix/preserve-excalidraw-images` | `0c920a7268f4860ee8bb3f08689749ce09249c0a` | 变更文件对象相同 `6d5180dd` |
| `fix/wikilink-escape-offsets` | `c855a0ecb46a517385c5bfe2128317f3575e4b92` | 变更文件对象相同 `16689d51` |
| `fix/windows-document-scroll` | `da4f96c4114eded5622e58846f6e2b5bc05d4db4` | 增删行相同 `69e0e5e1` |
