"""按 LeRobot 的 12 位量化参数读取物理深度，禁止按 RGB 转码。"""

import math

import numpy as np


def depth_info(feature):
    """原生深度须声明单通道、物理单位和可逆映射。"""
    info = feature.get("info") or {}
    if not info.get("is_depth_map"):
        return None
    if (
        feature["shape"][-1] != 1
        or info.get("depth_unit") not in ("m", "mm")
        or info.get("video.pix_fmt") != "gray12le"
    ):
        raise ValueError("深度图须声明单通道 gray12le 及物理单位")
    return info


def decode_depth(frame, info):
    """还原单通道 HWC，毫米使用 uint16，米使用 float32。"""
    lo = float(info["video.depth_min"])
    hi = float(info["video.depth_max"])
    shift = float(info["video.shift"])
    if not 0 <= lo < hi or not math.isfinite(hi) or not math.isfinite(shift):
        raise ValueError("深度范围无效")
    values = frame.to_ndarray(format="gray12le").astype(np.float32)
    if info["video.use_log"]:
        if lo + shift <= 0:
            raise ValueError("深度偏移无效")
        a = math.log(lo + shift)
        values = np.exp(values * ((math.log(hi + shift) - a) / 4095) + a) - shift
    else:
        values = values * ((hi - lo) / 4095) + lo
    values = np.clip(values, lo, hi)[..., None]
    if info["depth_unit"] == "m":
        return values
    return np.rint(values * 1000).clip(0, 65535).astype(np.uint16)
