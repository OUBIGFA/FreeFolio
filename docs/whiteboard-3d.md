# 白板建模与预览

在「设置 → 可选资源 → 本地模型」下载所需的工具。建模、重拓扑和预览都在白板中完成，不需要浏览器、Blender 或 ComfyUI。

| 任务 | 工具 | 输入和输出 |
| --- | --- | --- |
| 用 JavaScript 建模 | [Three.js](https://github.com/mrdoob/three.js) | 脚本、文本、图片或参考模型 → GLB、OBJ、STL |
| 参数化建模和路径追踪 | [Bob](bob-3d.md) | `.pipe` 脚本或建模说明 → 模型、可选 PNG 或 GIF |
| 参数化 CAD 建模 | Sculta | 建模要求、参考图或 3D 模型 → 网格、STEP、3MF、PNG 和 SVG |
| 重排模型网格 | [openclare 或 AutoRemesher](retopology.md) | 连接 3D 模型 → 新 OBJ |
| 查看模型 | 原生预览、可选 [F3D](https://github.com/f3d-app/f3d) | 旋转、平移、检查拓扑、导出当前画面或原文件 |

## 用 Three.js 建模

1. 在白板空白处右击，选择「添加 AI 节点 → 3D → Three.js 建模」。也可以把 3D 输出拖到空白处，松开后选择新节点。
2. 在「模型」中选择本地或供应商的对话模型。新节点默认沿用上次 3D 建模使用的供应商模型。
3. 输入建模说明，可连接文字、图片或参考模型，选择格式和缩放倍数后点击「运行」。模型生成或修改脚本，Three.js 在本机执行。只运行可信脚本。使用 GLB 保存材质和贴图，OBJ 和 STL 主要保留几何。
4. 点击模型预览。需要继续编辑时，修改说明或打开「全部设置」编辑、插入示例或导入脚本后再运行。每次输出新附件，支持导出脚本、切换历史结果和撤销。导入 UTF-8 的 `.js` 文件，最大 1 MiB。

已有脚本默认参与修改。可以设置最大尝试次数。模型会收到说明、所连文字和图片、参考模型统计、参与修改的脚本及修正所需的错误信息，可能产生费用。建模仍由本机执行。

脚本是异步函数体，已提供 `THREE`、空场景 `scene`、上游模型 `input`、文字 `text`、图片数据网址 `images` 和贴图函数 `texture`。没有连接模型时 `input` 为 `null`。可用 `await import('three/addons/...')` 加载官方模块。示例：

```js
const { RoundedBoxGeometry } = await import('three/addons/geometries/RoundedBoxGeometry.js')
const material = new THREE.MeshStandardMaterial({ color: 0x4977ac, roughness: 0.4 })
if (images.length) material.map = await texture(images[0])
const model = input ?? new THREE.Mesh(new RoundedBoxGeometry(1, 2, 3, 3, 0.1), material)
model.rotation.y = Math.PI / 4
scene.add(model)
```

脚本必须生成可见网格。单次执行上限 30 秒。只允许读取随包解压的模块，不开放网络、写文件、系统命令和本机库调用。依赖网页 DOM、浏览器渲染上下文、外部图片或额外解码器的示例不能直接运行。

## 用 Sculta 直接建模

1. 在白板空白处右击，选择「添加 AI 节点 → 3D → Sculta 参数化建模」，或从左侧节点栏的「3D」分组添加。
2. 选择一个已启用的对话模型，输入尺寸、材料、零件关系和用途。可以连接参考图、文字或已有 3D 模型。
3. 点击「运行」。FreeFolio 将 Sculta 官方语言规范和输入交给对话模型，再以官方 Sculta CLI 执行结果。CLI 在独立临时目录运行，并将导入文件限制在该目录。
4. Sculta 默认使用严格几何检查和装配工艺检查。可以选择机械或打印规范、模型单位、完整场景、CAD 输出、渲染视角和工程图。
5. 网格结果可在白板预览，并连接到下游节点。STEP、3MF、PNG 与 SVG 作为本次运行的其他结果保存，可从运行结果导出。

Sculta 支持 Sculta-Pipe 与紧凑语法、布尔和参数化建模、网格导入、单位、场景、几何特征、间隙和截面查询、装配检查、STEP 与 3MF、静态渲染和 SVG 工程图。FreeFolio 从官方发布版按 SHA-256 校验并下载 Windows x64、Linux x64/ARM64 与 macOS x64/ARM64 程序。Sculta 0.6.0 使用 MIT 许可。0.5.1 及更早版本仍使用 GPL-3.0-or-later 许可。

## 检查 3D 模型

- 白板节点缩略图默认显示「材质」。点击缩略图打开预览窗口，默认显示「白模+线条」。可切换白模、材质、材质+线条、线框、法线、原色、UV 棋盘格。切换模式不改缩略图或原文件。四边面 OBJ 的线条不画用于填充的对角线。
- 左键拖动旋转，右键拖动平移，滚轮缩放。「视角」可选择前后、左右、顶底、等轴测或正交投影。复位只调整相机。
- 下载 F3D 后，在同一预览窗口打开「F3D」。选择环境光、环境光遮蔽、色调映射、光追采样和降噪，或显示坐标轴、网格、点云、骨骼、法线和深度。可指定动画时间。效果取决于模型数据和硬件。
- 拖动时使用原生预览，停止后再生成 F3D 图像。线框和法线模式始终使用原生渲染。导出 PNG 保存当前显示的帧；导出 3D 文件保留原始附件。

Three.js 与 openclare 共用 Deno。Three.js 支持 Windows、Linux、macOS 的 x64 和 arm64。openclare 支持 Windows x64、Linux x64 和 macOS x64、arm64。F3D 离屏资源支持 Windows 和 Linux x64。可选程序不随安装器分发，更新方式见[可选资源](optional-resources.md)。
