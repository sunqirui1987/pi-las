"""将一个动作窗口整理为训练器预处理前的输入，保留原始量纲与有效步掩码。"""

from .windows import Sample


def pi07_input(sample: Sample) -> dict:
    """PI-LAS 的 π0.7 数据准备约定。相机名称、归一化和分词由实际训练器配置。"""
    if not sample.images or not sample.instruction.strip():
        raise ValueError("需要图像和非空任务指令")
    return {
        "images": {key: frames[-1] for key, frames in sample.images.items()},
        "state": sample.state[-1],
        "prompt": sample.instruction,
        "actions": sample.actions,
        "action_mask": sample.valid,
    }


def lingbot_input(sample: Sample) -> dict:
    """适用于已通过灵波模板预检的 SO-101，前五轴为手臂，末轴为夹爪。"""
    if sample.state.shape[-1] != 6 or sample.actions.shape[-1] != 6:
        raise ValueError("SO-101 需要六维关节状态与绝对位置动作")
    if not sample.instruction.strip():
        raise ValueError("缺少任务指令")
    record = {"task": sample.instruction, "action_mask": sample.valid}
    for camera, name in [("front", "camera_top"), ("wrist", "camera_wrist_left")]:
        key = "observation.images." + camera
        frames = sample.images.get(key, sample.images.get(camera))
        if frames is None:
            raise ValueError("缺少机位 " + key)
        record["observation.images." + name] = frames[-1]
    for key, values in [
        ("observation.state", sample.state[-1]),
        ("action", sample.actions),
    ]:
        record[key + ".arm.position"] = values[..., :5]
        record[key + ".effector.position"] = values[..., 5:6]
    return record
