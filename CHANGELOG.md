# Changelog

## FreeFolio 0.1.9

FreeFolio 0.1.9 新增 Sculta 参数化建模、白板 3D 建模、重拓扑和模型预览，并统一界面层次与交互细节。

- **Sculta 参数化建模**　新增独立的「Sculta 参数化建模」节点。输入建模说明，或连接参考图、文字和 3D 模型，生成网格、STEP、3MF、PNG 与 SVG。默认启用严格几何检查和装配工艺检查，可选择机械或打印规范、单位、场景和图纸输出。
- **白板 3D 建模**　新增 Bob 3D 建模和 Three.js 建模节点。可连接文字、图片和参考模型，也可在本机编辑并运行脚本。结果保存为新的 GLB、STL 或 OBJ 附件。Bob 还可生成 PNG 静图或 GIF 动画，并保留 `.pipe` 脚本供继续修改、重跑和下游复用。
- **四边面重拓扑**　新增 openclare，支持四边面、三角面和多边形输出、UV 展开与拓扑约束。AutoRemesher 补齐全部可调参数。结果另存为 OBJ 附件，不改原模型。
- **3D 预览**　白板模型支持旋转、平移和多种检查模式。下载 F3D 后，可使用环境光遮蔽、色调映射、光追、降噪及更多检查项，并导出当前画面或原文件。
- **可选资源**　新增 Bob、Sculta、Three.js、openclare 和 F3D 的按需下载。已下载的受管资源和模型可手动检查更新；核对官方大小与摘要后启用，旧文件移入回收站。
- **白板 AI**　文本生成、提示词优化、Bob、Three.js 和 Sculta 节点可独立选择推理强度。运行详情可查看模型、耗时、服务返回的思考内容、回复、工具结果、用量和输出文件。Gemini 流式请求改为连续 10 分钟没有有效更新才超时，等待超时不自动重发。
- **界面与交互**　移除全局投影，按主题统一菜单、弹层和边线，并统一日期时间控件。调整分栏明度、留白和数据库视图状态反馈，修复窄窗裁切、菜单压边、属性展开卡顿和顶底侧边栏状态保存问题。

**使用条件**

- 新工具和模型需在「设置 → 可选资源」手动下载，安装包不附带这些资源。资源更新只覆盖有官方版本和可核对摘要的受管条目；固定版本插件和外部 ComfyUI 由各自流程管理。
- Bob 在 Windows x64 需要 WSL 或 Docker，在 macOS 需要 Docker；F3D 离屏预览支持 Windows 和 Linux x64；AutoRemesher 暂不支持 macOS。
- 使用供应商模型建模或视觉自检可能产生调用费用。
- 新版未升级偏好或空间格式。已有白板节点沿用原设置，可在「全部设置」中恢复默认参数。

## FreeFolio 0.1.8

- **阅读与摘录**　选中文字可添加行内批注、回复或标记已解决。笔记选区和 PDF 框选内容可保存为 Markdown 知识卡片，并跳回来源。
- **文档编辑**　支持标题和列表编号、表格多格编辑、图片并排和行内计算。粘贴代码时默认自动格式化支持的语言，可在设置中关闭。
- **PDF**　支持高亮、下划线、手写和文字等批注。可移动或倒排所选页面，也可在选中页前后插入空白页。
- **空间导航**　侧边栏可放在窗口四边，也可悬浮固定。顶部和底部横栏可直接打开收藏、固定和最近访问的文件，修复了切回空间时可能崩溃的问题。
- **OneBot**　支持用 `/plan` 只读规划、用 `@` 引用文档或节点，回答时可排队追问。切换文档或空间后任务继续运行，中断后可接着生成。
- **文件管理**　使用支持工具调用的模型时，OneBot 可在空间内新建、修改、移动和删除文件，也可通过完整路径修改其他已登记空间的文件。默认先审阅，开启“直接修改”后可自动应用完整的单个方案。
- **白板 AI**　可并行运行不同节点、创建 A/B 分支，并批量更新受上游改动影响的节点。白板与 OneBot 分别记住所选模型。
- **本地 Agent**　支持预览文档修改、指定打开视图和管理行内批注。

**升级提示**　已移除资料库和插件功能，“最近删除”改为独立入口。新版保存的配置无法由 0.1.7 读取，如需回退，请在升级前备份 FreeFolio 配置目录。

Windows x64 安装器 `FreeFolio-0.1.8-Setup.exe`

## FreeFolio 0.1.7

- **启动与导航**：减少大型空间的启动等待，修复退出后重新打开仍需等待的问题。笔记列表按空间记住所选文件夹，支持返回原文件浏览标签和阅读位置，首页最近打开扩展为最多 10 个文件。
- **文档编辑**：Markdown 源码与富文本使用一致的文字列，分栏预览支持双向同步滚动。完善日期选择、属性标签、块间插行和代码折叠，独占一行的图片与视频默认居中，网址链接保持原有对齐。
- **OneBot 助手**：新增公开网页与 X 帖子阅读、自定义助手，以及可调整大小的提示词输入框。默认关联当前文档，并在首轮完成后自动命名任务，两项均可在设置中关闭。
- **长对话管理**：新增上下文占用显示、手动压缩和清除入口，自动压缩默认关闭，上下文溢出时仍会尝试压缩并继续。压缩前归档完整消息，保留原对话记录，并改善请求中断和切换模型后的恢复。
- **白板 AI**：重做“全部设置”和模型参数面板，新增图片宫格切分、批量铺开和完成后自动铺开。Nano Banana 3 支持 8K 与遮罩编辑，具体能力以所用账号和服务为准。
- **音色与导出**：MOSS 语音节点新增跨空间共用的音色库，使用时复制为白板附件。新增文字与图片导出水印，默认关闭，仅作用于支持的导出文件，剪贴板、文档内容和原图不加水印。
- **GitHub 同步**：新增统一的网络连接设置，新安装和升级默认使用系统连接，可选择直连、HTTP(S) 或 SOCKS5。冲突对照逐处标出不同字词，并提供中断后继续合并、推送和保留旧结果的入口。
- **界面与稳定性**：调整 OneBot、链接预览、白板节点和置顶笔记的布局，减少重复悬停提示。修复滚动条遮挡、属性与数据库视图重叠、自动保存循环及列表闪动等问题。
- **本地 Agent**：写操作支持请求编号，24 小时内使用相同编号和参数重试时返回首次结果，避免重复写入。

最近打开显示和白板结果自动铺开仍默认关闭。网页阅读需要支持工具调用的模型；X 帖子通过 FxEmbed 读取，动态网页可经 Jina Reader 渲染，相关服务会收到帖子编号或网页地址。在线请求可能计费。

GitHub 系统连接目前不解析 PAC/WPAD。升级会迁移应用配置，旧版无法直接读取升级后保存的新格式；如需保留降级能力，请在升级前备份 FreeFolio 配置目录。

下载：Windows x64 安装器 `FreeFolio-0.1.7-Setup.exe`

## FreeFolio 0.1.6

- **启动与编辑**：减少大型空间启动等待，直接打开外部文件时优先显示该文件。恢复文字颜色与背景入口，修复悬停预览滚动和退出后重新打开的问题。
- **浮窗与白板**：弹窗、白板面板和查看窗口支持拖动与图钉固定。统一界面间距与边框，修复部分图片无法显示及低缩放下历史操作不可用的问题。
- **3D 生成**：新增 TRELLIS.2 和 Pixal3D 本地带贴图生成，Pixal3D 支持多视图输入。混元云端多视图可直接连接白板图片，可选资源按用途分组。
- **3D 导入与处理**：支持导入 GLB、OBJ 和 STL，新增四边面重拓扑节点。结果另存为 OBJ，保留原模型，但不保留原有 UV、材质和贴图。
- **3D 预览**：Windows 支持 GPU 加速，无可用硬件时回退到 CPU。增加平移、线框和查看控制；预览限支持的静态网格，原文件完整保留。
- **白板字体**：字体改为按需下载并安装到当前用户的系统字体目录，其他软件也可使用。安装包不再内置白板字体，缺少时使用系统字体回退；旧缓存需手动点击安装。

本地 3D 生成需要兼容的 ComfyUI、模型和硬件，模型与重拓扑工具均按需下载，并须遵守各自许可。云端生成可能计费。

下载：Windows x64 安装器 `FreeFolio-0.1.6-Setup.exe`

## FreeFolio 0.1.5

FreeFolio 0.1.5 完善笔记收集、整理与导出，新增本地音频转写和 3D 工作流，并改进导航与编辑稳定性。

- **导航与编辑**：空间充足时使用三栏布局，笔记列表可调宽或收起。最近打开记录可跨重启保留；修复输入时列表刷新、输入法候选窗移动、笔记打开跳动和任务栏唤醒问题。
- **搜索与属性**：搜索结果按空间和文件夹分组，打开后定位笔记。支持标题、正文和范围筛选，以及七种笔记属性类型；标签、反向链接和搜索结果持续使用当前内容。
- **收集与整理**：新增浏览器剪藏、章节引用、任务汇总、每日回顾、附件素材库和 AI 对话归档。扩展笔记导入来源，导入先预览再确认，合并笔记创建副本并保留原文件。
- **导出与备份**：支持 Word、分片长图、带排版复制和分享海报。空间备份支持密码加密，恢复到新目录；新增按文件核实的同步状态，并修复 Windows 换行符引起的虚假 Git 改动。
- **附件与音频**：支持引用原位置附件、共享附件目录和手动转存网络图片。音频可用本地模型或 OneBot 在线模型转写，结果先预览再插入笔记。
- **白板 AI**：新增 MOSS 本地语音、图片转 SVG，以及混元云端与本地 3D 生成。GLB 可在原生窗口旋转、缩放和导出，交互预览不改写原始模型。
- **稳定性**：修复剪藏图片转存、重复网址检查及保存后分类的空间归属。修复合并笔记的图片路径、章节导出的代码示例、素材库遗漏 3D 文件和深色模式下的发布预览，并加强 SVG 外部资源校验。

### 使用条件

- 浏览器扩展需手动安装并连接，图片转存和 AI 整理由用户触发。
- 最近打开显示、任务提醒和自动备份默认关闭；提醒与自动备份需要 FreeFolio 保持运行，备份不包含应用配置或空间外的原位附件。
- 本地模型和运行库按需下载，不随安装器分发。音频转写和 MOSS 语音无需 ComfyUI；图片转 SVG 与本地 3D 需要兼容的 ComfyUI 和硬件，本地 3D 仅生成几何。
- 在线转写和云端 3D 可能计费。混元本地模型有地区和商业使用限制，请先查看完整许可；GLB 原生预览限于支持的静态网格，原文件可完整导出。

下载：Windows x64 安装器 `FreeFolio-0.1.5-Setup.exe`。

## FreeFolio 0.1.4

FreeFolio 0.1.4 新增本地设计生图与图层拆分，支持多种同步共存，并调整外观与编辑操作。

- **本地图片工作流**：新增 Ming 设计生图，以及 Ming、Qwen 图层拆分。拆层保留全部透明 PNG、顺序和历史，可逐层放到白板，原图不变。
- **多服务同步**：同一空间可同时启用 GitHub、WebDAV 和 S3，侧边栏可选择服务，只同步当前空间。云同步总开关立即保存，关闭后在重启时保持关闭。
- **界面与外观**：设置页改为分组卡片，并统一白板 AI 节点、参数面板和数据库视图的样式。新增“跟随系统 / 浅色 / 深色”，默认跟随系统，界面与纸面一同切换。
- **编辑与浏览**：改进中文等文字的双击选词、按词移动和删除，并调整撤销历史。文件浏览模式打开文档不再自动聚焦正文；图片尺寸手柄和查看入口只在点击或键盘聚焦图片后显示。
- **白板图片**：图片按画布上的显示尺寸解码，减少缩小画布时的图片内存占用，不改写原图。

### 升级与限制

- 升级保留已有同步开关、凭据和基线，不自动启用其他服务。新配置的自动同步默认关闭，开启时不立即执行，也不补跑旧任务。
- 新增模型按需下载，不随安装包分发，需要兼容的本机 ComfyUI 与硬件，不调用云端提示词增强。GPU 出图、速度和显存占用尚未完成实测；拆层输出是像素图层，不是可编辑文字或矢量对象。
- 撤销历史默认最多保留 200 条，并受 32 MiB 容量预算限制；单条操作超出预算时不保留该撤销条目。

下载：Windows x64 安装器 `FreeFolio-0.1.4-Setup.exe`。

## FreeFolio 0.1.3

FreeFolio 0.1.3 新增数据库、GitHub 同步和本地 Agent，并扩展分屏与白板 AI。

- **数据库**：提供九种视图，支持筛选、关联、公式及 CSV、Notion 导入。
- **分屏与编辑**：支持最多四屏、页面缩放、Markdown 源码分栏预览、Mermaid 状态图和 MDZip 文档包。文档包包含本地附件，只读打开，解包另存。
- **GitHub 同步**：支持浏览器登录、确认文件后创建私有仓库、计划同步、文件排除和 OneBot 提交说明。排除文件保留本地内容。
- **本地 Agent**：通过 MCP 或命令行操作文档、白板和数据库，保留撤销、只读和外部修改保护。
- **白板 AI**：支持组合拖动与重命名、多图对比、LoRA 连线及更多本地图片、音乐、语音和视频模型。新增 Qwen-Image 2.1 普通版及 Z-Image 普通版。
- **下载与界面**：资源支持并行下载、暂停和续传。统一界面样式，修复分屏闪烁、OneBot 开关卡顿、目录跳转、公式保存和表格粘贴问题。

自动同步默认关闭，开启时不立即执行，也不补跑旧任务。模型按需下载，使用前需满足硬件和许可要求。ComfyUI 仅在运行相关节点或手动启动时连接。旧 Detail Enhancer 预设需重新选择模型。

下载：Windows x64 安装器 `FreeFolio-0.1.3-Setup.exe`。

## FreeFolio 0.1.2

FreeFolio 0.1.2 重整工作区与白板布局，并加入本地抠图、图片放大和 ComfyUI GPU 模型，图片处理可以直接在本机完成。

- **工作区与设置**：侧边栏同一级的文件和文件夹名称对齐，每进入一层文件夹向内缩进；当前文档和文件标签使用空间的强调色。关闭文档后，空间主页提供新建、搜索和本次会话最近打开的三篇文档。命令栏保留全部匹配结果。窗口窄于 720 个逻辑像素时，设置分类移到顶部菜单，选项占用整行。
- **OneBot 输入区**：输入框固定在对话侧栏底部，从一行开始随文字换行增长，超过六行后在框内滚动，窗口较矮时也不跟着移动。新对话的标题、说明和示例问题在输入框上方居中，空白对话不再顶到窗口顶部。
- **白板界面**：画布变窄时，当前绘图工具保持可见，其余收进“更多工具”；图形样式面板按选区位置显示，AI 节点操作随选区出现并避开可见画布边缘。AI 节点放大后文字与图片仍然清晰，指针停在节点上方也能缩放画布。
- **本地抠图**：新增“本地抠图”节点，可选 BEN2 或 BiRefNet HR Matting，输出保留原尺寸和原透明度的 PNG，不覆盖原图。推理在本机独立进程内执行，可以停止。
- **图片放大**：新增“图片放大”节点，使用 Real-ESRGAN Vulkan 引擎，可选通用与动漫两款模型，输出 2× 或 4× 的无损 PNG，也可以选择 ComfyUI 的 SeedVR2 模型。
- **ComfyUI GPU 模型**：可连接本机 ComfyUI 的便携版、桌面版或源码环境，需要时在回环地址启动，退出时自动结束，不复制或改动原有模型目录。可选下载 BRIA RMBG-3.0、Sa2VA、SeedVR2 7B Sharp、Z-Image-Turbo 和 Qwen-Image 2.1 Turbo，支持续传与 SHA-256 校验。
- **白板节点**：新增“图片对比”节点，可连接两张图片，按卷帘、并排、叠化、差异或切换方式对比。图片输入节点可以替换图片，保留裁剪、翻转和已有连线。
- **可选资源**：重做“设置 → 可选资源”，可按模型下载、查看占用并单独移除。更改保存位置时，会把已下载的模型、运行库和 ComfyUI 模型包转移到新目录，不影响其他文件。
- **图片专用供应商**：可连接只开放图片接口的供应商，按有无参考图分别使用生成或编辑接口；服务明确要求格式时才重试指定格式，不自动切换协议或账号绕过限制。

升级后保留原有偏好。本地模型、运行库和 ComfyUI 模型包按需下载，安装或打开 FreeFolio 不会自动下载，也不需要 Python 或 OneBot Key。ComfyUI 模型需要本机已安装 ComfyUI 和支持的显卡；BRIA RMBG-3.0 为非商业许可，请按模型许可使用。下载内容保存在所选目录，删除时核对文件内容后移入回收站。

下载：Windows x64 安装器 `FreeFolio-0.1.2-Setup.exe`。发布后可用 GitHub 附件提供的 SHA-256 摘要核对文件。

## FreeFolio 0.1.1

FreeFolio 0.1.1 增加白板图片对比与标注、笔记导入和快速笔记，并完善同步恢复与文档编辑。

- **白板图片工作流**：导入的图片可转为图片输入节点，保留原附件、裁剪和翻转。生成节点保存图片历史，支持切换结果和 A/B 滑杆对比；对比预览不改变下游输入。
- **图片查看与标注**：可在独立窗口中缩放、查看和标注图片。保存标注会创建新的参考图，保留原图；选择“用于生图”后，仍需手动运行生成节点。
- **白板绘图与操作**：新增手绘图形和箭头样式、自动排列、大纲转思维导图及白板搜索。修正操作指针与节点布局，支持点击连线中点后删除连线。
- **笔记导入与快速记录**：可导入 Markdown 文件夹和思源笔记，保留原文件，并提供转换报告。快速笔记使用独立窗口，可从托盘打开，也可自行启用全局快捷键。
- **字体、历史与附件**：界面和正文可分别选择字体，支持搜索、预览及按需下载。历史版本可直接预览排版和改动。清理未使用附件前会重新核查引用并备份，再移入回收站。
- **云同步**：不同段落的修改可自动合并，无法合并时保留冲突副本。版本校验失败时可重新核对；反复失败时，可明确选择“以云端为准”或“以本地为准”恢复该空间，覆盖前保留备份。
- **Gemini 生图**：完善图像模型识别、参考图输入和分辨率设置。可选 1K、2K 或 4K，具体支持以所选模型为准。
- **表格与搜索**：可拖动表格边线调整宽度，并恢复自适应宽度；调整后保持阅读位置。文档搜索显示全部匹配结果，面板内可滚动浏览。
- **白板性能**：减少笔迹命中检查的重复计算，按可见区域加载普通图片和 AI 图片，并限制同时解码的数量。

升级后保留原有偏好。云同步仍默认关闭，开启后不立即同步；快速笔记的全局快捷键默认关闭，启用后需保持 FreeFolio 运行。

思源的动态查询等不能完整对应的内容会在导入报告中说明。新增白板图形在其他编辑器中可能显示为基础形状；需要保持外观时，请导出为 SVG、PNG 或 PDF。

下载：Windows x64 安装器 `FreeFolio-0.1.1-Setup.exe`。发布后可用 GitHub 附件提供的 SHA-256 摘要核对文件。

## FreeFolio 0.1.0

FreeFolio's first public release: a local-first native writing and knowledge studio built with Go and MyGo.

### Highlights

- **Documents** — Native Markdown and legacy `.arcmd` editing with full-width page mode, wide tables that can extend to the page margins (optional), drag-and-drop import, HTML export with syntax highlighting and Mermaid diagrams, vector PDF export, and document mind maps.
- **More formats** — Open source-code and plain-text files with a text tools menu, view converted formats read-only, and edit PDF pages. Loose files open in separate tabs and reopen at the position where you stopped reading.
- **Find and replace** — Match case, whole word, and regular expressions; PDF search supports the same options. The selection, table, and whiteboard toolbars have more office actions.
- **Whiteboards** — Native whiteboards with notes, shapes, arrows, and split panes. AI node workflows use a LiteGraph-based node graph, and node links stay separate from whiteboard lines.
- **OneBot AI assistant** — Conversation history, file and image attachments, multiple providers and API keys with key testing, ChatGPT sign-in, PDF full-text search with citations, and image and video generation through OpenAI-compatible connections.
- **Spaces** — Fast space creation from large folders, drag a folder onto + to create a space, pinned and collapsible spaces, and close a document to return to the home page.
- **Cloud sync (opt-in)** — WebDAV and S3 sync for selected spaces, with conflict copies, recovery backups, optional content encryption, system proxy detection, and sidebar alerts for sync failures and conflicts.
- **Updates and performance** — Verified Windows in-app updates from Settings → Update, faster startup, and idle memory release.

### Download

- Windows x64: `FreeFolio-0.1.0-Setup.exe` (verify it with the SHA-256 digest shown for this asset on GitHub)

## Upstream provenance

ArcMD's historical releases are not FreeFolio releases. See the [third-party credits](third_party/README.md) and [pinned source records](third_party/manifests/upstreams.json) for the upstream baseline, adaptations, and licenses.
