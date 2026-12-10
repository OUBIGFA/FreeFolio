# OneBot 自定义助手

拖动提示词输入框右下角可调整宽度和高度。也可以用 Tab 选中调节柄，用方向键微调。双击调节柄或按 Enter 可恢复默认大小。内置图标、本地图片和网络图片均显示为圆形头像。

在“设置 → OneBot → 自定义助手”点击“添加助手”。填写名称和提示词，选择头像，再点击“保存助手”。内置头像可直接使用。本地图片会复制到应用配置目录，移动原图后仍可显示。图片网址支持 HTTP 和 HTTPS，下载成功后可复用本地缓存。

点击聊天顶部的助手名称，为当前对话选择角色。下次提问或编辑文档时，OneBot 会一起发送该助手的提示词。切换到“默认助手”即可使用原来的 OneBot。历史回复保留当时的助手，模型、关联文档和编辑权限仍由各自的设置决定。

助手配置采用 NextChat 将角色名称、头像、预设提示与会话关联的做法。FreeFolio 使用自己的偏好存储、图片缓存和 Go 原生界面。[NextChat 角色定义](https://github.com/ChatGPTNextWeb/NextChat/blob/557a2cce357749c6fb3176d42e03ff6f7de4d355/app/store/mask.ts) · [NextChat 会话上下文](https://github.com/ChatGPTNextWeb/NextChat/blob/557a2cce357749c6fb3176d42e03ff6f7de4d355/app/store/chat.ts#L550) · [MIT 许可证](https://github.com/ChatGPTNextWeb/NextChat/blob/557a2cce357749c6fb3176d42e03ff6f7de4d355/LICENSE)
