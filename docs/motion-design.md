# FreeFolio 动效设计守则

本守则统一编辑器和桌面界面的空间转场、浮层、列表、控件反馈与动效降级。动效用于说明操作结果、对象去向和状态连续性。布局、文案、交互入口与数据规则仍由各自的设计文档约定。

## 依据

本守则在 2026-12-31 核对以下资料。外部项目提供方法参考，运行时不增加动效库依赖。

- [Apple Human Interface Guidelines Motion](https://developer.apple.com/design/human-interface-guidelines/motion) 要求反馈短促、精确并服从用户手势，减少动态效果时提供服务替代方式。
- [Fluent 2 Motion](https://fluent2.microsoft.design/motion) 强调功能、自然和一致，让速度、惯量和收尾符合用户对运动的预期。
- [Material 3 Motion overview](https://m3.material.io/m3/pages/motion-overview/) 区分空间位移与颜色、透明度等效果变化，并使用基于物理的动效系统。
- [Android Compose animation customization](https://developer.android.com/develop/ui/compose/animation/customize) 指出弹簧动画在目标改变时可以保留速度，使打断和改向连续。
- [W3C CSS Easing Functions](https://www.w3.org/TR/css-easing-1/) 定义三次贝塞尔缓动，[SciPy CubicHermiteSpline](https://docs.scipy.org/doc/scipy/reference/generated/scipy.interpolate.CubicHermiteSpline.html) 说明由端点值和一阶导数构造 C1 连续的三次曲线。
- [Motion transitions](https://motion.dev/docs/react-transitions) 的弹簧参数包括初速度、停止速度和停止距离，布局动画使用位移变换。本次核对了 [Motion `50300ac`](https://github.com/motiondivision/motion/commit/50300ac431f071ce3cc063a16f4712bcbac0e99f)（MIT）。[FormKit AutoAnimate](https://auto-animate.formkit.com/) 使用稳定的节点身份和首末位置差值完成布局过渡，并遵循减少动态效果设置。本次核对了 [AutoAnimate `cdaef56`](https://github.com/formkit/auto-animate/commit/cdaef5660220f562770f84fec6733a13b97438e8)（MIT）。

## 设计目标

1. 用户能判断对象来自哪里、将到哪里去。
2. 用户改变目标、滚动或返回时，新操作立即接管。
3. 高频操作短促，连续点击不延长等待。
4. 动画首帧和末帧与静态界面一致，没有闪烁、重影或位移残留。
5. 减少动态效果时移除位移、尺寸、缩放、旋转和过冲。
6. 动效不表达网络请求、文件扫描或生成任务的进度。

## 全局动效令牌

令牌定义在 `internal/chrome/ui/motion_tokens.go`。界面代码优先复用令牌。只有内容本身的节奏需要独立参数时，才保留局部常量。

| 令牌 | 参数 | 使用范围 |
| --- | --- | --- |
| `ui.MotionFeedback` | 120ms，`EaseOut` | 悬停、选择和按压等紧凑反馈 |
| `ui.MotionFade` | 150ms，`EaseOut`，`NonMotion: true` | 透明度与颜色淡化 |
| `ui.MotionControl` | 180ms，`EaseOut` | 浮层、披露箭头、折叠行和小控件状态 |
| `ui.MotionLayout` | 220ms，`cubic-bezier(0.20, 0.90, 0.25, 1.00)` | 文件夹行、列表、看板和布局重排 |
| `ui.MotionSidebar` | 240ms，`cubic-bezier(0.32, 0.72, 0, 1.00)` | 停靠侧边栏、分屏面板和 OneBot 宽度 |
| `ui.MotionEnter` | 220ms，`cubic-bezier(0.16, 1, 0.30, 1.00)` | 卡片、浮层和面板进入 |
| `ui.MotionExit` | 150ms，`cubic-bezier(0.40, 0, 1.00, 1.00)` | 临时内容退出 |
| `ui.MotionJumpDuration` | 180–320ms | 编辑器目录跳转的完成期限 |

进入通常比退出缓慢，让用户看清出现的内容。退出较快释放空间。悬停等待、复制后的提示停留和阅读高亮属于操作间隔或状态时长，不计入过渡时长。

## 目录跳转

编辑器目录跳转使用有限时长的三次 Hermite 段。它从当前滚动位置和当前速度出发，在目标位置以零速度结束。连续操作因此保留方向感，长距离跳转也有确定的完成期限。

- 时长按距离在 `MotionControlDuration` 和 `MotionJumpDuration` 之间取值。三个视口以外的距离使用 320ms。
- 位移按 `s(t) = p₀ + Δ(3t² - 2t³) + Tt(1-t)²` 计算。`T` 是剩余时长与当前速度的乘积。
- 同向运动的切线速度限制在目标位移的三倍以内，防止越过目标。反向运动最多保留 20% 视口的制动冲程，防止局部回退过长。
- 每帧按当前位置、速度和剩余时长计算余段。目录折叠或排版改变标题位置时，更新同一目标，不重置已用时间，也不重置当前帧的位置。
- 再次点击同一目录项不延长原完成期限。点击另一项时从当前帧改向。
- 手动滚轮、滚动条、小地图、键盘翻页和拖动选区立即结束目录跳转，并保留用户当前的滚动位置。
- 目录选中项在点击时切换。正常模式用 `MotionFeedback` 淡化底色，减少动态效果时立即到位。

## 空间与层级

- 文件夹图标、文件行和插入位使用相同的 `MotionLayout`。MyGo 用稳定键匹配元素，以 `Position` 记录首末矩形并播放位置差值，形成 FLIP 过渡。
- 行的添加、删除和让位不重新演出交错入场。搜索刷新和后台列表更新保留已有行，避免重复闪动。
- 分屏、停靠侧边栏和 OneBot 使用 `MotionSidebar`。窗口缩放、分隔线拖动、OneBot 跟随拖动和响应式断点切换直接使用最终布局。
- 大面板和浮层只在自己的区域内过渡。整窗不缩放，背景内容不跟随装饰性位移。
- 进入内容的位置偏移不超过 8 DIP。高频按钮和列表行通过底色、边线或透明度变化反馈，不使用悬停上浮和按压缩放。
- 发布状态、暂停、错误和成功反馈通过文案、图标或颜色持续存在，不依赖短暂动效表达。

## 动效与减少动态效果

系统开启减少动态效果后，`MotionFeedback`、`MotionControl`、`MotionLayout`、`MotionSidebar`、`MotionEnter`、`MotionExit` 中的位置、尺寸、缩放和旋转立即到位，目录跳转直接到达目标。颜色、边线和透明度可以保留 `MotionFeedback` 或 `MotionFade` 的短反馈，数值式透明度动画使用带 `NonMotion: true` 的 `MotionFade`。单独绘制的手势和内容动画须检查 `ReduceMotion`，跳过位置、尺寸、缩放和旋转。

动效不能成为唯一反馈。选中项、焦点、错误和禁用状态都应在动效结束前可识别，结束后的静态界面应与关闭动效时一致。

## 专用动效

下列动效表达持续过程或内容本身，使用局部参数。它们遵循同一套减少动态效果、输入接管和布局稳定规则。

- OneBot 的矢量等待指示器、流式文字淡入和输出节奏来自固定版本的 LobeHub Streamdown 与 `svg-spinners`。等待指示器使用循环节奏，流式文字按到达量调节速率，二者不使用有限的浮层过渡时长。
- 白板 AI 的生成进度、批注绘制、图片载入缩放和动效预览由当前内容驱动，并按实际生成或加载状态开始与结束。
- 侧栏空间分页的跟手弹簧保留手势释放速度。拖动期间内容直接跟随指针，松手后使用无回弹的临界阻尼收尾。
- 拖动排序的首尾位置转换使用 `MotionLayout` 的同一曲线。拖动中的指针位置保持即时，松手后才进入令牌过渡。

新增专用动效时，先说明内容节奏为何不能使用现有令牌，再列出时长来源、打断方式与减少动态效果行为。

## 实现约束

- `Transition` 只启用实际变化的属性。颜色、位置、尺寸和宽度分别声明，避免空属性集合触发无关过渡。
- 目标会变化的数值使用 `AnimateTo`，即时跟随使用 `Jump`。需要保留速度并限制完成期限的滚动使用目录跳转的 Hermite 作法。
- `MotionFade` 是带 `NonMotion: true` 的透明度令牌。其他状态和空间过渡不得标记为 `NonMotion`。
- `ui.NewTester` 活动时钟控制动画测试。测试推进到实际截止时间，不依赖真实计时器或固定等待。
- 拖动、窗口调整和持续渲染属于交互路径。它们不得每帧调用文件解析、全量布局或额外目录扫描。

## 验收清单

- [ ] 慢放目录跳转时，首帧、改向帧和末帧没有突跳、重影或位移残留
- [ ] 中途点击另一目录项时，正文从当前帧改向，选中项立即对应新目标
- [ ] 中途点击同一目录项不会延长期限
- [ ] 滚轮、拖动滚动条、小地图和键盘翻页立即取消目录跳转
- [ ] 长文档重新排版后仍落在真实标题位置，排版补偿不会被误判为手动滚动
- [ ] 文件夹图标、文件行、列表重排和看板拖动使用一致曲线
- [ ] 窗口缩放和分隔线拖动没有追赶动画
- [ ] 开启减少动态效果后，位移、尺寸、缩放和旋转立即到位
- [ ] 浅色、深色、左右目录、窄窗浮动目录、长标题和大列表均完成检查
- [ ] 键盘、鼠标、重复点击和连续切换都能操作，不被动画锁住
