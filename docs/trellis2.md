# TRELLIS.2 与 Pixal3D 本地 3D 生成

白板“3D 生成”节点可在本机用 TRELLIS.2 或 Pixal3D，把一张图片生成带 PBR 贴图的 GLB 模型。两者都只使用 ComfyUI 内置节点，不安装第三方插件。结果保存为附件，可原生预览和导出，见 [GLB 处理与预览](hunyuan3d.md#glb-处理与预览)。

## 使用

1. 在“设置 → 可选资源 → ComfyUI 模型”下载 TRELLIS.2 或 Pixal3D
2. 配置 ComfyUI 目录或服务地址，ComfyUI 需为 0.34 或更高版本
3. 在白板添加“3D 生成”节点，选择本地模型 TRELLIS.2 或 Pixal3D
4. 连接一张图片，点击运行

| 模型 | 特点 |
| --- | --- |
| TRELLIS.2 | 微软 4B 模型，图片生成带 PBR 贴图的模型；仅支持单图输入 |
| Pixal3D | 腾讯 ARC 基于 TRELLIS.2 的模型，按像素对齐图片，形状更贴近原图；单图时用 MoGe 估计拍摄视角，接入多张正/左/后/右视图时自动切换 ComfyUI 内置 `Pixal3DMultiViewConditioning` 多视图工作流 |

## 多视图支持

在白板侧栏的“3D”分组可直接添加“多视图 3D”节点，或在已有 3D 节点选择本地 Pixal3D / 云端 Hy3D 3.6（多视图模式），节点显示“正视图 / 左视图 / 后视图 / 右视图”四个图片接口：

- **Pixal3D（本地）**：支持单图或多视图；仅接正视图时走单图 `Pixal3DConditioning`，接 2–4 张视角图时走 ComfyUI 内置 `Pixal3DMultiViewConditioning`（各视角各自经 BiRefNet 抠图并裁剪）
- **Hy3D 3.6（云端）**：支持多视图；白板接口图片直接以 Base64 提交，也支持在设置中填写最多八个视角的 HTTPS 网址
- **TRELLIS.2（本地）**：ComfyUI 内置 `Trellis2Conditioning` 仅支持单图，无内置多视图节点
- **Hunyuan3D 2.1（本地）**：已接入权重为单图几何模型，不支持多视图

## 参数

只显示工作流实际读取的参数。各阶段步数、CFG 和贴图烘焙设置沿用 ComfyUI 官方模板，不提供无效控件。

| 参数 | 范围 | 默认 |
| --- | --- | --- |
| 生成内容 | 几何与纹理，或仅几何 | 几何与纹理 |
| 体素分辨率 | 1024、1536、2048 | 1536 |
| 目标面数 | 10,000–2,000,000 | 700,000 |
| 纹理分辨率 | 1K、2K、4K；仅几何时隐藏 | 4K |
| 种子 | -1 为随机 | -1 |

纹理上限为 4K，目标面数上限为 200 万：原生预览最多显示 200 万个三角面和 64 兆像素贴图。提高体素分辨率会增加显存和运行时间。

工作流依次执行：BiRefNet 抠出主体，裁剪为 1024×1024，生成结构、512 形状、上采样形状和纹理，再重建网格、减面、展开 UV，烘焙基础色、金属度、粗糙度、法线和环境遮蔽贴图。仅几何时跳过纹理阶段，直接保存网格。

## 资源

| 资源 | 文件 | 大小 |
| --- | --- | --- |
| TRELLIS.2 | `diffusion_models/trellis_2_int8_convrot.safetensors` | 5.25 GB |
| Pixal3D | `diffusion_models/pixal3d_int8_convrot.safetensors` | 5.58 GB |
| 共用 | 形状 VAE、纹理 VAE、DINOv3 编码器、BiRefNet | 3.70 GB |
| 仅 Pixal3D | `geometry_estimation/moge_2_vitl_normal_fp16.safetensors` | 0.66 GB |

所有文件固定来源修订，下载后核对大小和 SHA-256，记录见 [trellis2.json](../third_party/manifests/trellis2.json)。两个模型共用的文件只下载一次；删除其中一个模型时，另一个已下载模型仍在使用的共用文件会保留。资源目录新增 `clip_vision`、`geometry_estimation` 和 `background_removal`，由 FreeFolio 启动的 ComfyUI 自动挂载。连接外部 ComfyUI 服务时，需自行放置这些文件。

## 许可

TRELLIS.2、Pixal3D、MoGe 和 BiRefNet 为 MIT 许可。共用图像编码器包含 Meta 的 DINOv3，使用 DINOv3 许可：允许商用，但须遵守贸易管制，禁止军事、核、间谍及武器用途。资源页的“查看模型许可”打开[完整清单](../third_party/trellis2/README.md)。微软官方流程使用非商用的 RMBG-2.0 抠图，FreeFolio 改用 MIT 许可的 BiRefNet。

## 未接入的开源模型

以下模型没有 ComfyUI 内置节点。它们需要本机编译 CUDA 扩展，或固定旧版 Python 库，会破坏已有 ComfyUI 环境，因此本轮不接入（2026-12-06 按官方 requirements 核查）：

| 模型 | 阻碍 |
| --- | --- |
| TripoSG | `diso` 只有源码包，需要编译 CUDA；固定 `numpy==1.22.3` |
| Step1X-3D | nvdiffrast、pytorch3d、cupy；固定旧版 diffusers 和 transformers |
| Direct3D-S2 | flash-attn 源码包、`triton==3.1.0`、自带 voxelize 编译扩展 |
| UltraShape | diso、flash_attn；固定旧版 transformers 和 numpy |
| SAM 3D Objects | pytorch3d、kaolin、gsplat 等；权重需向 Meta 申请 |
| Stable Fast 3D、SPAR3D | 自带 texture_baker、uv_unwrapper 编译扩展；Stability 社区许可 |

TRELLIS v1 已由 TRELLIS.2 取代。ComfyUI 内置的 TripoSplat 生成高斯点云、SAM 3D Body 生成人体网格，原生预览暂不支持或需申请权重，本轮未接入。

## 核查与验证

- [TRELLIS.2 项目](https://github.com/microsoft/TRELLIS.2)、[ComfyUI 原生支持说明](https://blog.comfy.org/p/trellis2-and-pixal3d-are-now-native)、[ComfyUI TRELLIS.2 教程](https://docs.comfy.org/tutorials/3d/trellis2)
- 节点输入按 ComfyUI v0.46.2 源码核对；工作流按官方模板 `3d_pixal3d_trellis2_image_to_model` 复现

本机验证使用 ComfyUI 0.46.2、PyTorch 2.10.0、RTX 3080 Ti 12 GB，输入为 ComfyUI 官方模板的示例图，种子 42。时间包含启动 ComfyUI 和加载模型；此样本只验证流程，不代表其他图片的质量或耗时。

| 模型与参数 | 耗时 | 三角面 | GLB |
| --- | --- | --- | --- |
| TRELLIS.2，默认参数 | 约 2 分 47 秒 | 699,834 | 58,670,396 字节 |
| TRELLIS.2，体素 2048、4K 纹理 | 约 3 分 34 秒 | 699,778 | 61,960,704 字节 |
| TRELLIS.2，体素 1024、仅几何 | 约 50 秒 | 699,844 | 16,801,116 字节 |
| Pixal3D，默认参数 | 约 3 分 33 秒 | 699,836 | 61,310,628 字节 |

Pixal3D 默认参数运行期间，整卡显存占用峰值为 11,736 MiB，含其他程序约 1.9 GB。结果均通过 GLB 校验并完成原生渲染。资源下载使用应用自身的断点续传，中断后续传并通过 SHA-256 校验。

自动测试覆盖两种模型的工作流、参数校验、仅几何分支、节点缺失报错、共用依赖和 GLB 返回。
