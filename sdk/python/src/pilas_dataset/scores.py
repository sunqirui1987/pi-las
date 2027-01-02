"""在独立导出时按原始示范、帧号和全局索引筛选稀疏评分。"""

import re

import pyarrow as pa
import pyarrow.parquet as pq


def write_scores(root, selections):
    """每个输入评分表只读一次，重排编号，禁止带出未选中的帧。"""
    tables = {}
    for rec, selected in selections.items():
        for name in rec.scores:
            if not re.fullmatch(r"[A-Za-z0-9_.-]+", name):
                raise ValueError("逐帧评分名称无效")
            with rec.open_score(name) as file:
                table = pq.ParquetFile(file).read()
            keys = ("episode_index", "frame_index", "index")
            if not all(
                key in table.column_names and pa.types.is_integer(table[key].type)
                for key in keys
            ):
                raise ValueError("评分表缺少帧索引")
            seen = set()
            keep = []
            targets = []
            for pos, row in enumerate(table.select(keys).to_pylist()):
                episode = row["episode_index"]
                if episode not in selected:
                    continue
                i, offset, start, length = selected[episode]
                frame = row["frame_index"]
                if (
                    frame is None
                    or not 0 <= frame < length
                    or row["index"] != start + frame
                    or (i, frame) in seen
                ):
                    raise ValueError("评分帧重复或与原始轨迹不一致")
                seen.add((i, frame))
                keep.append(pos)
                targets.append((i, offset + frame))
            if not keep:
                continue
            part = table.take(keep)
            for key, values in zip(
                ("episode_index", "index"), zip(*targets), strict=True
            ):
                field = part.schema.field(key)
                part = part.set_column(
                    part.schema.get_field_index(key),
                    field,
                    pa.array(values, type=field.type),
                )
            tables.setdefault(name, []).append(part)
    for name, parts in tables.items():
        (root / "scores").mkdir(exist_ok=True)
        result = pa.concat_tables(parts).sort_by("index")
        pq.write_table(result, root / "scores" / (name + ".parquet"))
