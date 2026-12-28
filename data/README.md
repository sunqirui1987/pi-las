# 具身录制样例

[embodied-caption-demo](input/embodied-caption-demo) 是合成的 LeRobot V3 录制，含一台正面相机和两条 6 秒、12 FPS 的 Episode。两条共享 MP4 分片，分别引用 [0, 6) 和 [6, 12) 秒；画面显示红色或蓝色积木。集成测试使用该录制校验目录、元数据和按 Episode 切片。

<a id="upload-to-kodo"></a>

把录制根下的 `meta/`、`data/`、`videos/` 原样上传到获准录制来源的新前缀；在「数据集 → 登记录制」选择该目录，保存后切换 Episode 点验。验证单段视频标注时，按[视频标注接入说明](../prd/developer.md#三个视频标注算子)另行准备一段获准的 HTTPS 视频。
