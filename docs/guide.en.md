# Using PI-LAS

[Home](../README.en.md) · [简体中文](guide.md) · [Development](development.en.md)

Deploy with [Qiniu LAS](../deploy/qiniu/README.md#first-login) or [self-host with Docker Compose](../README.en.md#self-host-with-docker-compose). You can explore the [example annotations](#example-annotations) without installing anything.

## Running a workflow

### Try two episodes without a model

This walkthrough requires a Qiniu Kodo recording source. You can skip the model and Volcengine LAS setup. To try a single public video instead, see [Operators](#operators).

1. Upload the entire [sample dataset](../api/router/testdata/embodied-caption-demo) to an authorized Kodo bucket. Preserve the relative paths under `meta/`, `data/`, and `videos/`. The sample has two simulated robot arm episodes with 144 frames in total at 12 FPS.
2. As administrator, configure the source in storage settings (存储管理). In Datasets (数据集), register the directory that directly contains `meta/info.json`. Check that you can preview the front camera in both episodes.
3. Create a workflow, select the dataset, and connect the input directly to the output. Choose Run all (运行全部). Open the new dataset from the output node and verify both episodes. A direct connection validates recordings and preserves existing annotations without generating new ones.

### Annotate a batch

Choose recordings that show the task. Connect **Input dataset → Object recognition → Action timeline → SOP timeline → Output dataset**.

![Illustrated action timeline showing reach, lift, and place](images/action-timeline.webp)

1. **Select the video.** Have the administrator configure a [video-capable model](../prd/developer.md#三个视频标注算子). Choose the camera on each node and set the view for object recognition.
2. **Pass context between steps.** In the action node, use the supplemental prompt source (补充提示来源) to select the object list for the same episode. Bind the action output to the SOP node and enter the [candidate steps](../api/service/operator/embodiedcaption/soptimeline/examples/input.json), one per line. No matches produce an empty list.
3. **Start small.** Each node processes 1–4 episodes concurrently. The workflow splits these three video tasks into windows of up to eight seconds. Each window can incur a separate model charge. Object IDs are local to a window.
4. **Check the result.** The shared dataset is published when every step succeeds. For a confirmed failure, locate the episode and window, then resume unfinished steps (继续未完成步骤) to reuse confirmed results. If you see `MODEL_RESULT_UNKNOWN`, check with the provider before starting a new run to avoid duplicate charges.

### Review and export

Inspect action segments, gaps, and empty outputs against the original video. Edit boundaries or labels and choose Save as new dataset (保存为新数据集). The recording and previous result remain available. You can use the reviewed version as input to another workflow.

The administrator configures a separate Kodo output directory, an official Qiniu regional HTTPS S3 endpoint, and read/write access. Choose Export to Qiniu (导出到七牛云) and open the returned directory.

| File                         | What to read                                                                                                               |
| ---------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| `_SUCCESS.json`              | Check file paths, sizes, and SHA-256 digests before downstream processing.                                                 |
| `meta/annotations.jsonl`     | Read annotations line by line for sampling or custom scripts.                                                              |
| `meta/episodes/**/*.parquet` | Decode `pi_las/action_segments` and `pi_las/annotations`. Timestamps are in seconds relative to the start of each episode. |

Repeat exports verify and reuse identical files. See [export examples and run limits](../api/service/dataset/README.md#使用导出文件).

## Example annotations

**Which gripper picked up the green bottle, and when?** Jump to 16 seconds in the [dual-arm cleanup video](https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_caption/v1/main_480p.mp4) and compare it with the two example outputs below. The descriptions are translated from the linked JSON.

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

Each operator runs independently. Follow the links for sample JSON or open Online test (在线测试) in the console to edit a prefilled input. **Running a test submits a real job.** The console asks for confirmation before each external call, which may incur charges.

| Operator                                                                                                                   | Question                                             | Output                                              |
| -------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------- | --------------------------------------------------- |
| [Recording precheck](../api/service/operator/las/precheck/examples/output.json)                                            | Where does the video go black or show other defects? | Checks, verdicts, and affected intervals            |
| [Object recognition](../api/service/operator/embodiedcaption/objectrecognition/examples/output.json)                       | Which arm interacts with which object?               | Instances, arm, timestamps, and visual evidence     |
| [Action timeline](../api/service/operator/embodiedcaption/actiontimeline/examples/output.json)                             | When does each grasp or transfer start and end?      | Task description, skill labels, and intervals       |
| [SOP timeline](../api/service/operator/embodiedcaption/soptimeline/examples/output.json)                                   | Which of the supplied steps occurred?                | Exact candidate text and matched intervals          |
| [Annotation quality check](../api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json) | Which segments need splitting or human review?       | Per-segment verdicts, evidence, and suggested edits |
| [Privacy masking](../api/service/operator/las/privacy/examples/output.json)                                                | How can I blur cards, screens, or license plates?    | Detection JSON and an optional masked MP4           |
| [Depth estimation](../api/service/operator/las/depth/examples/output.json)                                                 | How can I extract depth from mono or stereo video?   | Frame count, frame rate, and artifact manifest      |

### Data and external services

You can self-host the console, Go gateway, task queue, and PostgreSQL. Members share datasets and workflows. Each member sees their own task receipts. The administrator manages connections and service tokens. Confirm the selected provider may receive the relevant video or URL before running a job.

- **Object, action, and SOP labeling** use an [OpenAI-compatible Chat Completions endpoint](../prd/developer.md#三个视频标注算子) that supports video input.
- **Annotation quality checks** combine local rules with video review by [Seed 2.1 Pro](../prd/developer.md#annotation-quality).
- **Precheck, masking, and depth estimation** require a [Volcengine LAS Beijing](../prd/developer.md#las) connection with `LAS_DEFAULT_API_KEY`. Custom prechecks also require an Ark API key. Masking accepts a readable Kodo URL and **requires an authorized Volcengine TOS output directory**. Copy the results separately to store them in Kodo. See [masking and storage](../prd/developer.md#隐私信息打码).

## API

Try the [runnable Submit and Poll example](../prd/developer.md#quickstart) with a ten-second black-screen video. Use an administrator-issued PI-LAS service token in `Authorization: Bearer <token>`. The gateway supplies provider credentials.

| Request                     | Send                                                           | Response                                                                         |
| --------------------------- | -------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| `POST /v1/operators/submit` | `Idempotency-Key` header, `operator_id` and `data` in the body | HTTP 202 acknowledges acceptance. Save `metadata.task_id`.                       |
| `POST /v1/operators/poll`   | Original token, `operator_id`, and `task_id`                   | Poll every few seconds while `PENDING` or `RUNNING`. Read `data` on `COMPLETED`. |

If you lose the submission response, retry with the same key and body within 24 hours. A different body with the same key returns HTTP 409. In the [sample result](../api/service/operator/las/precheck/examples/output.json), `blackScreen` flags the full 0–10 s interval.
