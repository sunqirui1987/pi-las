"""只在网关创建的临时目录内运行，按 Go 固定的分片范围导出训练字段。"""

import base64
import io
import json
import sys
import tarfile
from importlib.metadata import version
from pathlib import Path

import av
import numpy as np
import pyarrow.parquet as pq
from PIL import Image
from lerobot.datasets.lerobot_dataset import LeRobotDataset

SOURCE = Path('source')
OUTPUT = Path('dataset').resolve()
VECTORS = ('observation.state', 'action')
REPO = 'pilas/release'


def require(condition):
    """显式检查，不能因优化模式跳过必检项。"""
    if not condition:
        raise ValueError('交付检查失败')


def shard(obj):
    """只使用已经由网关验证并写入的本地分片。"""
    parts = Path(obj['key']).parts
    size = 3 if parts[-1].endswith('.parquet') else 4
    return SOURCE.joinpath(*parts[-size:])


def table(path):
    """读取物理列，不执行源文件中的 pandas 元数据转换。"""
    file = pq.ParquetFile(path, arrow_extensions_enabled=False)
    require(file.metadata.num_rows <= 20000)
    require(sum(file.metadata.row_group(i).total_byte_size for i in range(file.num_row_groups)) <= 128 << 20)
    return file.read().replace_schema_metadata(None)


def normalize(members, info):
    """恢复任务文本和轨迹，校验时间基准并投影为训练用 float32。"""
    tasks = {row['task_index']: row['__index_level_0__'] for row in table(SOURCE / 'meta/tasks.parquet').to_pylist()}
    result = []
    for member in members:
        ep = member['episode']
        src = member['source']
        rows = table(shard(src['data'])).slice(src['file_offset'], ep['length']).to_pylist()
        require(len(rows) == ep['length'])
        frames = []
        for i, row in enumerate(rows):
            require(row['episode_index'] == ep['episode_index'] and row['frame_index'] == i)
            require(row.get('index', src['global_start'] + i) == src['global_start'] + i)
            require(abs(row['timestamp'] - i / ep['fps']) <= 0.001)
            task = tasks[row['task_index']]
            if isinstance(task, bytes):
                task = task.decode('utf8')
            require(isinstance(task, str) and task.strip())
            frame = {'task': task}
            for key in VECTORS:
                value = np.asarray(row[key], dtype=np.float32)
                require(list(value.shape) == info['features'][key]['shape'] and np.isfinite(value).all())
                frame[key] = value
            frames.append(frame)
        result.append(frames)
    return result


def decode(member, index, check_brightness=True):
    """按相机独立的半开时间窗解码，交付质检额外拒绝全黑或全白画面。"""
    ep = member['episode']
    window = ep['cameras'][index]
    obj = member['source']['cameras'][index]['object']
    start = window['from_seconds']
    end = window['to_seconds']
    require(abs(end - start - ep['length'] / ep['fps']) <= 0.001)
    count = 0
    with av.open(shard(obj), format='mp4', options={'protocol_whitelist': 'file'}) as video:
        stream = video.streams.video[0]
        require(stream.width * stream.height <= 4096 * 2160)
        for frame in video.decode(stream):
            if frame.time < start - 0.0001:
                continue
            if frame.time >= end - 0.0001:
                break
            require(abs(frame.time - start - count / ep['fps']) < 0.25 / ep['fps'])
            image = frame.to_ndarray(format='rgb24')
            if check_brightness:
                require(3 < image.mean() < 252)
            count += 1
            yield image
    require(count == ep['length'])


def pixelate(image):
    """全帧降采样后最近邻还原，无音频、无原始像素旁路。"""
    h, w = image.shape[:2]
    grid = (max(1, min(24, w // 16)), max(1, min(24, h // 16)))
    small = Image.fromarray(image).resize(grid, Image.Resampling.BOX)
    return np.array(small.resize((w, h), Image.Resampling.NEAREST))


def masker(faces):
    """默认整帧打码。选择局部人脸模式时检测器必须可用。"""
    if not faces:
        return pixelate
    import cv2
    detector = cv2.CascadeClassifier(cv2.data.haarcascades + 'haarcascade_frontalface_default.xml')
    require(not detector.empty())

    def mask_faces(image):
        """对正脸检测框扩大遮盖范围，不把未检测到解释为无敏感内容。"""
        gray = cv2.cvtColor(image, cv2.COLOR_RGB2GRAY)
        for x, y, w, h in detector.detectMultiScale(gray, 1.1, 4):
            image[max(0, y-h//4):y+h+h//4, max(0, x-w//4):x+w+w//4] = 0
        return image

    return mask_faces


def evidence(member, mask):
    """从首相机取最多四个本地帧，模型与复核界面共享相同 JPEG。"""
    count = member['episode']['length']
    positions = set(np.linspace(0, count - 1, min(4, count), dtype=int))
    images = []
    for index, image in enumerate(decode(member, 0)):
        if index not in positions:
            continue
        preview = Image.fromarray(mask(image))
        preview.thumbnail((256, 192))
        buffer = io.BytesIO()
        preview.save(buffer, format='JPEG', quality=75)
        images.append(dict(frame=index, jpeg=base64.b64encode(buffer.getvalue()).decode('ascii')))
    return images


def inspect_video(members, check_brightness=True):
    """逐相机逐帧验收并限制解码工作量，保留每条录制的平均亮度。"""
    dimensions = {}
    brightness = []
    pixels = 0
    for member in members:
        values = []
        for index, camera in enumerate(member['episode']['cameras']):
            key = camera['camera_key']
            for image in decode(member, index, check_brightness):
                pixels += image.size // 3
                require(pixels <= 1_000_000_000)
                require(dimensions.setdefault(key, image.shape) == image.shape)
                values.append(float(image.mean()))
        brightness.append(round(float(np.mean(values)), 3))
    return dimensions, brightness


def rebuild(info, members, rows, dimensions, mask, check_brightness=True):
    """以官方写入器重建视频、任务、索引和统计；只写入按本批策略处理后的画面。"""
    features = {}
    for key in VECTORS:
        source = info['features'][key]
        features[key] = dict(dtype='float32', shape=tuple(source['shape']), names=source.get('names'))
    for key, shape in dimensions.items():
        features[key] = dict(dtype='video', shape=shape, names=['height', 'width', 'channels'])
    fps = int(info['fps'])
    require(fps == info['fps'])
    writer = LeRobotDataset.create(REPO, fps=fps, root=OUTPUT, features=features,
                                   robot_type=info.get('robot_type'), video_backend='pyav',
                                   vcodec='h264', encoder_threads=1)
    # 每条录制独立视频分片，规避 SDK 拼接短片时移动首帧 PTS。
    writer.meta.update_chunk_settings(video_files_size_in_mb=1 / (1 << 20))
    for member, episode in zip(members, rows, strict=True):
        cameras = [decode(member, i, check_brightness) for i in range(len(dimensions))]
        for row, *images in zip(episode, *cameras, strict=True):
            frame = row.copy()
            for key, image in zip(dimensions, images, strict=True):
                frame[key] = mask(image)
            writer.add_frame(frame)
        writer.save_episode(parallel_encoding=False)
    writer.meta.update_chunk_settings(video_files_size_in_mb=128)
    writer.finalize()
    path = OUTPUT / 'meta/info.json'
    meta = json.loads(path.read_text())
    if len(rows) > 1:
        split = min(len(rows) - 1, round(len(rows) * 0.9))
        meta['splits'] = {'train': f'0:{split}', 'validation': f'{split}:{len(rows)}'}
        path.write_text(json.dumps(meta, ensure_ascii=False))
    require(meta['codebase_version'] == 'v3.0' and (OUTPUT / 'meta/stats.json').is_file())


def verify(rows, dimensions, packaged=True):
    """以新的 SDK 实例交叉验证各条任务、动作、状态与多相机首尾帧。"""
    unpacked = OUTPUT
    if packaged:
        unpacked = Path('verified').resolve()
        with tarfile.open('release.tar') as package:
            package.extractall(unpacked, filter='data')
    loaded = LeRobotDataset(REPO, root=unpacked, video_backend='pyav', download_videos=False)
    require(len(loaded) == sum(map(len, rows)) and loaded.num_episodes == len(rows))
    offset = 0
    for index, episode in enumerate(rows):
        for i in {0, len(episode) - 1}:
            frame = loaded[offset + i]
            require(int(frame['episode_index']) == index and int(frame['frame_index']) == i)
            require(frame['task'] == episode[i]['task'])
            for key in VECTORS:
                require(np.allclose(frame[key].numpy(), episode[i][key]))
            for key, (h, w, _) in dimensions.items():
                require(tuple(frame[key].shape) == (3, h, w) and np.isfinite(frame[key].numpy()).all())
        offset += len(episode)


def main():
    """全部检查成功后才向网关发送完成信号，禁止缓存或原件进入归档。"""
    require(version('lerobot') == '0.4.4')
    info = json.loads((SOURCE / 'meta/info.json').read_text())
    members = json.loads(Path('members.json').read_text())
    print('NORMALIZE', flush=True)
    rows = normalize(members, info)
    print('QUALITY', flush=True)
    dimensions, brightness = inspect_video(members)
    print('MASK', flush=True)
    plan = json.loads(Path('plan.json').read_text())
    mask = masker(plan['faces'])
    reviewed = Path('decisions.json').exists()
    previews = [evidence(m, mask) if plan['human'] and not reviewed else [] for m in members]
    print('FEATURES', flush=True)
    features = []
    for i, episode in enumerate(rows):
        action = np.stack([row['action'] for row in episode]).astype(float)
        rms = float(np.sqrt(np.mean(action ** 2)))
        ep = members[i]['episode']
        features.append(dict(index=ep['episode_index'], frames=len(episode), brightness=brightness[i],
                             action_rms=rms, camera=ep['cameras'][0]['camera_key'], images=previews[i]))
    print('ACCEPT', flush=True)
    for item in features:
        item['eligible'] = (item['frames'] >= plan['min_frames'] and
                            item['brightness'] >= plan['min_brightness'] and
                            (plan.get('max_rms') is None or item['action_rms'] <= plan['max_rms']))
    selected = [i for i, f in enumerate(features) if f['eligible']]
    if reviewed:
        decisions = json.loads(Path('decisions.json').read_text())
        candidates = json.loads(Path('review.json').read_text())
        require(plan['human'] and len(candidates) == len(features) == len(decisions))
        selected = [i for i, choice in enumerate(decisions) if choice == 'ACCEPT']
        require(selected)
        for i in selected:
            item = features[i]
            require(item['eligible'] and candidates[i]['eligible'])
            require(all(item[k] == candidates[i][k] for k in ('index', 'frames', 'camera', 'brightness', 'action_rms')))
    elif plan['human'] or not selected:
        Path('candidate.json').write_text(json.dumps(features, allow_nan=False))
        print('ASSESSED', flush=True)
        return
    members = [members[i] for i in selected]
    rows = [rows[i] for i in selected]
    export = []
    for i in selected:
        item = features[i]
        item.pop('images')
        item['source_index'] = item['index']
        item['index'] = len(export)
        item['decision'] = 'HUMAN' if reviewed else 'AUTO'
        export.append(item)
    rebuild(info, members, rows, dimensions, mask)
    report = dict(recipe='delivery-v1', plan=plan, sdk=version('lerobot'), episodes=export,
                  excluded=len(features)-len(export), cameras=len(dimensions))
    print('VERIFY', flush=True)
    Path('report.json').write_text(json.dumps(report, allow_nan=False))
    with tarfile.open('release.tar', 'w') as package:
        for path in sorted(OUTPUT.rglob('*')):
            relative = path.relative_to(OUTPUT)
            if relative.parts[0] in ('meta', 'data', 'videos') and path.suffix in ('.mp4', '.parquet', '.json'):
                require(path.is_file() and not path.is_symlink())
                package.add(path, arcname=str(relative), recursive=False)
        package.add('report.json', arcname='pilas/features.json')
    verify(rows, dimensions)
    print('VERIFIED', flush=True)


def write_test_episode():
    """复制单条 Episode 的完整受支持字段，不套用交付筛选或遮罩。"""
    require(version('lerobot') == '0.4.4')
    info = json.loads((SOURCE / 'meta/info.json').read_text())
    members = json.loads(Path('members.json').read_text())
    require(len(members) == 1)
    print('NORMALIZE', flush=True)
    standard = {'timestamp', 'frame_index', 'episode_index', 'index', 'task_index', *VECTORS}
    cameras = {camera['camera_key'] for camera in members[0]['episode']['cameras']}
    require(set(info['features']) == standard | cameras)
    rows = normalize(members, info)
    dimensions, _ = inspect_video(members, check_brightness=False)
    rebuild(info, members, rows, dimensions, lambda image: image, check_brightness=False)
    print('VERIFY', flush=True)
    verify(rows, dimensions, packaged=False)
    print('VERIFIED', flush=True)


if __name__ == '__main__':
    if sys.argv[1:] == ['operator-test']:
        write_test_episode()
    else:
        require(len(sys.argv) == 1)
        main()
