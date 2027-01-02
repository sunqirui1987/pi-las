# Using PI-LAS

[Home](../README.en.md) · [简体中文](guide.md) · [Development](development.en.md)

[Self-host with Docker Compose](../README.en.md#quick-start). You can explore the [example annotations](#example-annotations) without installing anything.

[Run a workflow](#running-a-workflow) · [Publish for training](#publish-for-training) · [Operators](#operators) · [Read locally](#read-a-sample-locally)

## Running a workflow

### Register a dataset and preview recordings

1. Upload your LeRobot V3 recording directory to an authorized Qiniu Kodo bucket. Preserve the relative paths under `meta/`, `data/`, and `videos/`. Skip this step if your recordings are already in Kodo.
2. As administrator, configure the source in storage settings (存储管理). In Datasets (数据集), register the directory that directly contains `meta/info.json`. Select an episode and a camera to check playback.
3. Create a workflow, select the dataset, and connect the input directly to the output. Choose Run all (运行全部). Open the new dataset from the output node and check the recordings and existing annotations. This direct connection requires no model or Volcengine LAS configuration and adds no annotations.

To process a single public video, go straight to [Operators](#operators).

### Connect multiple inputs

![Available input, merge, append, output and preview nodes](images/workflow-input-menu.png)

Drag another connection from a dataset to run several operators on the same recordings. Connect the branches directly to the output to save their annotations. If a downstream operator needs both branches, drag a second connection onto its input and choose a merge operation.

- **Merge annotations (合并标注)** matches the same recordings and revisions. Two episodes with object and action annotations stay two episodes. Choose the fields the next operator needs. Select a primary action timeline if two branches changed it independently.
- **Append datasets (追加数据集)** combines disjoint batches. Add a second input under **＋ → 输入与输出**, choose a dataset for each input, and use **上移** to change their order. A batch of two followed by a batch of three produces five episodes. Duplicate recordings block the run.

![Two episodes from Kitchen A and three from Kitchen B feed one operator](images/workflow-append.png)

The screenshot uses sample data. Click **上移** to place Kitchen B first. Use **数据集预览** to switch between inputs and the published result. Multi-source results show the original episode number and play the corresponding clip.

### Annotate a batch

Choose recordings that show the task. Connect **Input dataset → Object recognition → Action timeline → SOP timeline → Output dataset**.

![Illustrated action timeline showing reach, lift, and place](images/action-timeline.webp)

1. **Select the video.** Have the administrator configure a [video-capable model](operators.md#三个视频标注算子). Choose the camera on each node and set the view for object recognition.
2. **Pass context between steps.** In the action node, use the supplemental prompt source (补充提示来源) to select the object list for the same episode. Bind the action output to the SOP node and enter the [candidate steps](../api/service/operator/embodiedcaption/soptimeline/examples/input.json), one per line. No matches produce an empty list.
3. **Start small.** Each node processes 1–4 episodes concurrently. The workflow splits these three video tasks into windows of up to eight seconds. Each window can incur a separate model charge. Object IDs are local to a window.
4. **Check the result.** The shared dataset is published when every step succeeds. For a confirmed failure, locate the episode and window, then resume unfinished steps (继续未完成步骤) to reuse confirmed results. If you see `MODEL_RESULT_UNKNOWN`, check with the provider before starting a new run to avoid duplicate charges.

### Review and export

Configure one enabled Kodo result directory before running a full workflow or saving edits. The action timeline operator generates subtask instructions from the video. To correct a segment, select Edit (编辑), adjust its boundaries or instruction in the dialog, then choose Save to cloud (保存到云端). The dataset keeps its URL. Reloading reads the updated annotations from Kodo. Published training versions retain their original annotations.

The administrator configures a separate Kodo output directory, an official Qiniu regional HTTPS S3 endpoint, and read/write access. For standalone files, choose 存储与读取 → 导出 LeRobot 文件 and open the returned directory.

| File                         | What to read                                                                                                               |
| ---------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| `_SUCCESS.json`              | Check file paths, sizes, and SHA-256 digests before downstream processing.                                                 |
| `meta/annotations.jsonl`     | Read annotations line by line for sampling or custom scripts.                                                              |
| `meta/episodes/**/*.parquet` | Decode `pi_las/action_segments` and `pi_las/annotations`. Timestamps are in seconds relative to the start of each episode. |

Multi-source exports keep recordings and annotations in separate source directories. The top-level `_SUCCESS.json` records the output order and original episode locations. Repeat exports verify and reuse identical files. See [export examples and run limits](../api/service/dataset/README.md#使用导出文件).

### Publish for training

In **Publish training (发布训练)**, select the reviewed datasets and choose the model, action window, and validation split. Check the [deduplication and quality report](training.md) before publishing. Set `PILAS_API_KEY` to any valid key from the workspace and follow the [SDK example](../sdk/python/README.md) to read the published version.

## Example annotations

Compare the action labels and matched SOP steps for the [dual-arm cleanup video](https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_caption/v1/main_480p.mp4) below. The descriptions are translated from the linked JSON.

| Video time | [Action timeline](../api/service/operator/embodiedcaption/actiontimeline/examples/output.json) | [Matched standard operating procedure (SOP) step](../api/service/operator/embodiedcaption/soptimeline/examples/output.json) |
| ---------- | ---------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| 2–6 s      | `Move` · The gripper on the right moves a light-colored cylindrical bin.                       | Reposition the bin on the table.                                                                                            |
| 16–18 s    | `Pick` · The gripper on the left lifts a green plastic bottle off the table.                   | Pick up the green plastic bottle.                                                                                           |

**Annotators** can jump to an action, compare camera views, and refine its boundaries. **Data engineers** can run the same workflow across episodes and retain each step’s output. **Robotics researchers** can read action segments from Parquet or use individual operators in an existing pipeline.

For a quality check, compare the [circuit board recording](../frontend/public/operators/embodied_annotation_quality_check/before.mp4) with its [review report](../api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json). Four of five segments pass. The third (7.70–21.93 s) contains several stages and needs to be split at the action boundaries. You can inspect these examples without a deployment or a model call.

Run this local query with `jq` from the repository root to list flagged segments, their start and end times in seconds, and the issue type.

```sh
jq -r '.result.segment_results[] | select(.verdict != "PASS") |
  [.segment_id, .start, .end, .issues[].issue_type] | @tsv' \
  api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json
# board-03    7.7    21.933333    missing_split
```

## Operators

[![The built-in quality example pairs circuit board footage with per-segment evidence and a recommendation to split segment 3](images/operators.png)](images/operators.png)

If the model or LAS connection is missing, affected operators appear dimmed. Their API documentation and examples remain available. Administrators can open the relevant settings from the banner. Other members can ask the administrator for help. After saving the connection, return to Operators or select Recheck connection (重新检查连接).

Each operator runs independently. Follow the links for sample JSON or open Online test (在线测试) in the console to edit a prefilled input. **Running a test submits a real job.** The console asks for confirmation before each external call, which may incur charges.

| Operator                                                                                                                   | Question                                             | Output                                              |
| -------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------- | --------------------------------------------------- |
| [Recording precheck](../api/service/operator/las/precheck/examples/output.json)                                            | Where does the video go black or show other defects? | Checks, verdicts, and affected intervals            |
| [Object recognition](../api/service/operator/embodiedcaption/objectrecognition/examples/output.json)                       | Which arm interacts with which object?               | Instances, arm, timestamps, and visual evidence     |
| [Action timeline](../api/service/operator/embodiedcaption/actiontimeline/examples/output.json)                             | When does each grasp or transfer start and end?      | Task description, skill labels, and intervals       |
| [SOP timeline](../api/service/operator/embodiedcaption/soptimeline/examples/output.json)                                   | Which of the supplied steps occurred?                | Exact candidate text and matched intervals          |
| [Annotation quality check](../api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json) | Which segments need splitting or human review?       | Per-segment verdicts, evidence, and suggested edits |
| [Depth estimation](../api/service/operator/las/depth/examples/output.json)                                                 | How can I extract depth from mono or stereo video?   | Frame count, frame rate, and artifact manifest      |

### Data and external services

You can self-host the console, Go gateway, task queue, and PostgreSQL. Members share datasets and workflows. Each member sees their own task receipts. Members can view and copy the full workspace API keys. Only platform administrators can create and revoke keys or manage connections. Confirm the selected provider may receive the relevant video or URL before running a job.

- **Object, action, and SOP labeling** use an [OpenAI-compatible Chat Completions endpoint](operators.md#三个视频标注算子) that supports video input.
- **[Annotation quality checks](operators.md#annotation-quality)** require `model_name` for all five templates. Use the prefilled model or enter a different ID supported by your connection.
- **Precheck and depth estimation** require a [Volcengine LAS Beijing](operators.md#las) connection with `LAS_DEFAULT_API_KEY`. Use a public HTTPS link or upload a file to shared recording storage from the online test page.

## API

Try the [runnable Submit and Poll example](../prd/developer.md#quickstart) with a ten-second black-screen video. Ask a platform administrator to create a program API key (valid for 90 days by default, with a configurable lifetime) under **General (通用) → API Keys**. All workspace members can return to this page to view and copy the full key. Use it in `Authorization: Bearer <token>`. The gateway supplies provider credentials.

| Request                     | Send                                                           | Response                                                                         |
| --------------------------- | -------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| `POST /v1/operators/submit` | `Idempotency-Key` header, `operator_id` and `data` in the body | HTTP 202 acknowledges acceptance. Save `metadata.task_id`.                       |
| `POST /v1/operators/poll`   | Original token, `operator_id`, and `task_id`                   | Poll every few seconds while `PENDING` or `RUNNING`. Read `data` on `COMPLETED`. |

If you lose the submission response, retry with the same key and body within 24 hours. A different body with the same key returns HTTP 409. In the [sample result](../api/service/operator/las/precheck/examples/output.json), `blackScreen` flags the full 0–10 s interval.

## Read a sample locally

[![Four SO-101 recordings of placing a cube, opening a case, putting a pen into a cup, and pushing a box](images/so101-tasks.webp)](../deploy/README.md#公开测试数据)

[SO-101 recordings](../deploy/README.md#公开测试数据) by lsalomme, cropped and arranged under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).

Run from the repository root with Python 3.10+, uv and Make. The first download is about 244 MiB.

```sh
make testdata
python -m pip install "./frontend/public/sdk/pilas_dataset-0.7.0-py3-none-any.whl[video]"
```

```python
from pilas_dataset import Dataset

with Dataset.open_lerobot("test_data/clips/so101-d1v2-cube-pick-place-clip") as data:
    frame = data.episode(0).frame(0, cameras=["front", "wrist"])
    print(frame.instruction)
    print("state", frame.state.shape, "action", frame.action.shape)
    print("front", frame.images["front"].shape, "wrist", frame.images["wrist"].shape)
```

```text
Place the blue cube in the box
state (6,) action (6,)
front (480, 854, 3) wrist (480, 640, 3)
```
