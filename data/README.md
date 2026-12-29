# 具身录制样例

[embodied-caption-demo](input/embodied-caption-demo) 是合成的 LeRobot V3 录制，含一台正面相机和两条 6 秒、12 FPS 的 Episode。两条共享 MP4 分片，分别引用 [0, 6) 和 [6, 12) 秒；画面显示红色或蓝色积木。集成测试使用该录制校验目录、元数据和按 Episode 切片。

在仓库根目录运行 `uv run --no-project --with pyarrow python scripts/build-action-segments-demo.py` 可生成 `data/input/action-segments-demo/`。两条 Episode 各添加「接近、抓取、搬运、放下」四段标注，区间分别为 0–1.5、1.5–2、2–4.5、4.5–5 秒，最后一秒留白。视频文件与原样例一致，彩色分段来自 Episode 索引，点选可跳转到动作起点。

<a id="upload-to-kodo"></a>

把录制根下的 `meta/`、`data/`、`videos/` 原样上传到获准录制来源的新前缀；在「数据集 → 登记录制」选择该目录，保存后切换 Episode 点验。验证单段视频标注时，按[视频标注接入说明](../prd/developer.md#三个视频标注算子)另行准备一段获准的 HTTPS 视频。
