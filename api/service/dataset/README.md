# 数据集服务

这个包把工作台的数据集登记关联到共享录制目录。它保存目录引用和必要的索引；录制对象由网关注入的存储适配器读取。

| 想看什么 | 从哪里开始 |
| --- | --- |
| 新建数据集，可选择只登记名称 | [import.go](import.go) |
| 查列表、详情，修改名称或删除 | [registration.go](registration.go) |
| 给已有登记绑定目录，或更换原目录 | [binding.go](binding.go) |
| 浏览目录、预检并生成目录修订 | [directory.go](directory.go) |
| 读取录制索引，生成 Episode 标识和修订 | [recording.go](recording.go)、[LeRobot 解析](internal/lerobot/index.go) |
| 浏览 Episode 或播放一个机位 | [preview.go](preview.go)、[preview_video.go](preview_video.go)；FFmpeg 裁剪见 [episode_clip.go](episode_clip.go) |
| 固定工作流输入或发布结果数据集 | [workflow_result.go](workflow_result.go) |
| 查看注入的仓储和存储能力 | [service.go](service.go) |

登记、绑定和换绑都有三步：先校验请求与目录授权，再查回执；没有回执时，在事务外读取录制并对比预检修订；最后在回执事务内确认授权并写入。绑定只接受已复核的目录，换绑还要求数据库中的目录与编辑时记录的原目录一致。

目录修订覆盖预检时列举的全部对象。Episode 修订只覆盖该 Episode 引用的对象，用于核对视频和工作流输入。工作流结果的概览按保存的索引与标注分页；读取视频或将结果用作工作流输入时，还需要核对实际录制。
