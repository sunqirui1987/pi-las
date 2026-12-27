# 具身语义标注录制样例

[embodied-caption-demo](input/embodied-caption-demo) 是一份合成的 LeRobot V3 录制，含一台正面相机和两条 6 秒、12 FPS 的 Episode。第一条把红色积木放入右侧托盘，第二条把蓝色积木放入左侧托盘。两条共享同一个 MP4 分片，Episode 索引分别引用 [0, 6) 与 [6, 12) 秒。样例用于验证切片、模型协议和写回；[预期动作](fixtures/embodied-caption-demo.expected.json) 不参与模型提示或输出生成。

录制根包含 `meta/`、`data/` 与 `videos/`。集成测试和手动点验直接使用这里的文件。

<a id="upload-to-kodo"></a>

## 上传并点验

1. 将样例目录内容上传至已授权来源的新前缀，如 `input/embodied-caption-demo/`，保留 `meta/`、`data/`、`videos/` 相对路径。在「数据集 → 登记录制」选择该目录。
2. 管理员配置 API Base URL 和 API Key，从「算子广场 → 具身语义标注」运行独立测试。选择该录制和结果保存区，确认发送两条相机片段。
3. 测试通过后，在工作流画布连接数据集输入和具身语义标注，保存并运行。正式产物保留原始录制，在输出根追加 `pilas/annotations/embodied-caption-000001.v1.json`，包含两条 Episode 的标注。
