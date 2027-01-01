# 上游 ArcMD 核查记录

记录每次核查 `upstream`（[Ciao1019/ArcMD](https://github.com/Ciao1019/ArcMD)）时已看过的最后提交。下次核查从这里记录的提交之后开始，不重复对比已核查范围。已决定跟进的内容按实际落地范围登记到 [upstreams.json](../third_party/manifests/upstreams.json) 的 `adoptedUpdates`；本文件只记录“看到哪里”和结论。

## 增量核查方法

```sh
git fetch upstream --no-tags
# 主分支：从上次记录的 main 提交之后开始
git log --format='%h %ad %s' --date=short <上次 main 提交>..upstream/main
# 记录中列出的其他分支（分支可能已被上游删除或合并）
git log --format='%h %ad %s' --date=short <上次分支提交>..upstream/<分支>
# 新出现的分支
git branch -r --list 'upstream/*'
```

- 不运行 `git fetch upstream --tags`，版本号以上游提交信息与 `CHANGELOG.md` 为准。
- 上游 squash 发布时，发布提交可能与分支上的实现提交内容重复，按分支提交逐条核对，发布提交只看差异部分（`git diff <分支提交> <发布提交>`）。
- 核查完成后在下表末尾追加一行；未跟进的条目不必重复评估，除非上游后续又改动了相同文件。

## 记录

| 核查日期 | 起点（不含） | `upstream/main` 末次核查提交 | 其他分支末次核查提交 | 结论 |
| --- | --- | --- | --- | --- |
| 2026-11-18 | — | `27322d387268751932624ef83a7c580cb0b068d5`（v0.2.1） | — | 作为 FreeFolio 基线 |
| — | — | `5b2a59ae6ac5bc06009a70ab2a26a1c625593d08`（v0.2.4） | — | 选择性跟进，见 `adoptedUpdates` |
| — | — | `3bb4a3342b3f5ffe8cf65898b6bbd2a8f3f85376`（v0.2.5） | — | 选择性跟进，见 `adoptedUpdates` |
| 2026-11-24 | `3bb4a3342b3f5ffe8cf65898b6bbd2a8f3f85376` | `3c94584def6aaa5e6406ae2e30dd76c2990cb165`（v0.2.8 发布，squash） | `0.2.8`：`f8fe7b23981f669377c79d14539670728e803676` | 已核查 v0.2.6–v0.2.8 共 17 + 4 个提交。维护者决定：修复类与功能类全量跟进（以 FreeFolio 约定为准），PDF 阅读器在空间与文件浏览模式均支持；EPUB 阅读器（N6、F10 `f8fe7b2`）暂不跟进；HTML 阅读器不引入 WebView。落地范围见 `adoptedUpdates` |
| 2026-11-28 | `3c94584def6aaa5e6406ae2e30dd76c2990cb165` | `e62e05a30d8b58512a2b5a41973d38fb0637e8e0`（v0.5.1） | `0.2.8`：`f8fe7b23981f669377c79d14539670728e803676`（未变）；`feat/database-engine`：`1aa21aedfee621c23d205136954ef16a419c390f` | 核查 v0.3.0–v0.5.1 主分支 13 个提交；数据库分支 4 个独有历史提交的末次源码树与 v0.3.0 发布提交相同，不重复计算。核查时复现长文档跳转崩溃、行内公式显示和电子表格粘贴问题。原建议见[详细报告](upstream-review-2026-11-28.md)。后续采用范围见下方记录 |
| 2026-12-03 | `e62e05a30d8b58512a2b5a41973d38fb0637e8e0` | `ebc4d5bb5b19a6b6547c72d3ee7e8805bddfe5bb`（v0.5.7 后 main，含 #147/#148） | `codex/125-workspace-memory`：`0b6effe292e9b5b541da0ec89719394194d2228b`；`codex/140-ui-consistency`：`0b7dde8599acc1ba7260916db02b5e6e0507d090`；`codex/141-whiteboard-freeze`：`c07d666fc102ab876ad2f9949033fd954c305572`；`0.2.8`：`f8fe7b23981f669377c79d14539670728e803676`；`feat/database-engine`：`1aa21aedfee621c23d205136954ef16a419c390f` | 核查 86 个可达新增提交（第一父链 46 个），三条新分支内容均已合入或等价采用。6 个无窗口对照场景中，本地 5 项失败、1 项通过，上游全部通过；发现大表格打开崩溃、混合换行、粘贴图片退化、首块 H2 样式及公式深度保护差异。性能与功能候选见[详细报告](upstream-review-2026-12-03.md)。仅核查，未实施 |
| 2026-12-18 | `ebc4d5bb5b19a6b6547c72d3ee7e8805bddfe5bb` | `a25af9b4f7e6d3f566fccf9183ed83a2a599e3ed`（v0.9.4 后 11 个提交） | [50 个分支的末次提交与主线对应关系](upstream-review-2026-12-18.md#核查依据) | 核查 v0.6.0 至 v0.9.4 及发布后主线，共 205 个新增提交。15 个无窗口对照样本中有 9 个出现差异，涉及 7 组场景，优先关注 Markdown 段落误转公式和 HTML 代码高亮卡住。见[详细报告](upstream-review-2026-12-18.md) |
| 2026-12-29 | `a25af9b4f7e6d3f566fccf9183ed83a2a599e3ed` | `247ca71e92be4200ff4fce86f9f69617b38e5811`（v1.0.2 后 15 个提交） | [新增 15 个分支的末次提交（原 50 个未变）](upstream-review-2026-12-29.md#核查依据) | 核查 v0.9.5 至 v1.0.2 及发布后主线，共 119 个新增提交（第一父链 109 个）。在 FreeFolio 复现或定位 F1–F9 共 9 组缺陷（优先关注表格跨行编辑/对角粘贴、数据库 `dateBetween` 与 CSV 欧洲小数逗号、PDF 字体识别、路径双链与粘贴表格公式）；功能优先关注 Mermaid 9 类新图表与公式、文件改名全局跟随、表格增强、中西文光学排版和图片路径原地编辑。仅核查，未实施，见[详细报告](upstream-review-2026-12-29.md) |
| 2027-01-01 | `247ca71e92be4200ff4fce86f9f69617b38e5811` | `17d2754fcf5559218dbf295e5e3a89dd41fb9bef`（v1.0.3 后 31 个提交） | [新增 7 个分支的末次提交（原 65 个未变）](upstream-review-2027-01-01.md#核查依据) | 核查主线 41 个新增提交，优先处理回收中断、锁定笔记与跨空间章节引用、重载和输入法组字。建议新增 Mermaid 单图导出、代码块语言补全和三类图表。仅核查，见[详细报告](upstream-review-2027-01-01.md) |

2026-11-28：用户确认实施本次报告 F1–F10、N1–N6 全部项目，并要求在空间与文件浏览标题栏增加分屏按钮；实施范围登记至 `adoptedUpdates`，入口说明见 [本轮能力](../docs/upstream-2026-11.md)。核查终点仍为上表 v0.5.1，后续增量从该提交之后开始。

2026-12-03：本次仅核查，未变更 `adoptedUpdates`。最新核查起点更新为上表 `ebc4d5b`；尚未批准的修复与功能保留在本次详细报告，后续实施不因核查终点前移而丢失候选范围。

2026-12-03 后续实施：用户授权按优先级全量跟进明确建议，语义检索、本地笔记加密与退出后提醒仅做设计评估。适用修复、原生写作、搜索、章节引用、导出与剪藏已按 FreeFolio 约定适配；其余资料整理能力按 Nowen 行为独立实现。实际采用范围登记到 `adoptedUpdates`，功能和边界见 [实施说明](../docs/upstream-nowen-adoption.md)。源码双向分栏编辑、EPUB/WebView、上游外观和外部空间交互保持排除。下次主分支核查起点仍为 `ebc4d5bb5b19a6b6547c72d3ee7e8805bddfe5bb`。

2026-12-18：本次仅核查。下次主分支从 `a25af9b4f7e6d3f566fccf9183ed83a2a599e3ed` 之后开始，其他分支从[本次记录](upstream-review-2026-12-18.md#核查依据)的对应提交之后开始。

2026-12-18 后续实施。已按 [原清单及对照记录](upstream-review-2026-12-18.md#实施与核对) 跟进 F1–F7、N1–N18、性能与修复项。下次从 `upstream/main` 的 `a25af9b4f7e6d3f566fccf9183ed83a2a599e3ed` 及[其他分支对应提交](upstream-review-2026-12-18.md#核查依据)之后开始。

2026-12-29：本次仅核查，未变更 `adoptedUpdates`。下次主分支从 `247ca71e92be4200ff4fce86f9f69617b38e5811` 之后开始，新增 15 个分支从[本次记录](upstream-review-2026-12-29.md#核查依据)的对应提交之后开始，原 50 个分支同 2026-12-18 记录。

2026-12-30 后续实施。已跟进 F1–F9 和九组新功能，详见[使用说明和核对结果](../docs/upstream-2026-12-29.md)。下次主线从 `247ca71e92be4200ff4fce86f9f69617b38e5811` 之后开始，其他分支沿用[12 月 29 日的核查终点](upstream-review-2026-12-29.md#核查依据)。

2027-01-01 已跟进 F1–F8 和 N1–N6，见[使用说明](../docs/upstream-2027-01-01.md)和[采用清单](../third_party/manifests/upstreams.json)。下次主线从 `17d2754fcf5559218dbf295e5e3a89dd41fb9bef` 之后开始，其他分支沿用[本次核查终点](upstream-review-2027-01-01.md#核查依据)。
