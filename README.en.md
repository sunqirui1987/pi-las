<p align="center">
  <img src="docs/images/pi-las.svg" width="232" alt="PI-LAS">
</p>

<h2 align="center">Open-source robotics data pipeline</h2>

<p align="center">
  Turn multi-camera recordings, joint states, and control commands into labeled robot demonstrations.<br>
  Automate annotation and review in a self-hosted workspace. Export LeRobot V3 or load data on demand with Python.
</p>

<p align="center">
  <a href="#quick-start"><strong>Quick start</strong></a> ·
  <a href="docs/guide.en.md">User guide</a> ·
  <a href="sdk/python/README.md">Python SDK</a> ·
  <a href="prd/developer.md">REST API</a> ·
  <a href="README.md">简体中文</a>
</p>

[![Front and wrist views of an SO-101 moving a blue cube into a box, synchronized with four action labels and the gripper position trace](docs/images/so101-replay.webp)](docs/images/so101-replay.webp)

## From capture to training

**Bring recordings from different robots into one pipeline.** Capture through [ROS 2 or the device API](prd/hardware-api.md), or register LeRobot V3, MCAP, DB3, ROS 1 bag, and HDF5 recordings in object storage. Process directories in batches. Each partition delivers its results independently, so a failed recording won’t block the rest.

### Build reusable annotation workflows

Connect object recognition, action segmentation, and standard operating procedure (SOP) matching on a visual canvas. Analyze front and wrist views in parallel and merge annotations by episode. Test a node on a single recording, inspect its output, and reuse the workflow across batches.

[![The workflow canvas connects the input dataset to object recognition, action labeling, SOP matching, and a published output dataset](docs/images/workflow-canvas.png)](docs/images/workflow-canvas.png)

### Review every signal on one timeline

Automated checks flag segments for review with visual evidence and suggested edits. Select an action, switch cameras, and compare joint trajectories with control commands frame by frame. Save corrections as a separate dataset for the team to compare and reuse.

[![The annotation workspace shows camera footage, the joint position plot, action intervals, and descriptions together](docs/images/annotation-review.webp)](docs/images/annotation-review.webp)

### Publish reproducible training datasets

Deduplicate demonstrations across datasets while keeping annotations from each source. Each episode belongs to just one split. Publish a fixed set of source revisions, splits, and action windows. The [Python SDK](sdk/python/README.md) downloads and caches shards on demand. You can also [export LeRobot V3](docs/guide.en.md#review-and-export) for your own trainer.

<p align="center">
  <a href="docs/images/training-setup.webp"><img src="docs/images/training-setup.webp" width="62%" alt="LingBot-VLA configuration with two SO-101 cameras, 16 action steps, and 25% validation"></a>
  <a href="docs/images/training-dedup.webp"><img src="docs/images/training-dedup.webp" width="36%" alt="The duplicate check finds 8 shared demonstrations among 40 inputs, leaving 32 after merging"></a>
</p>

## Quick start

On Linux AMD64 with Docker, Docker Compose v2.30+, Bash, and wget, run the installer.

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash
```

Create an administrator when prompted and [sign in locally](http://127.0.0.1:13000/login). Configure a Qiniu Kodo recording source and [connect an input directly to an output](docs/guide.en.md#register-a-dataset-and-preview-recordings) to run your first pipeline without a model. See the [deployment guide](deploy/README.md#远程访问) for remote access.

To inspect the data without running a server, [read a two-camera sample locally with Python](docs/guide.en.md#read-a-sample-locally).

[Development](docs/development.en.md) · [Build an operator](api/service/worknode/README.md) · [System design](prd/README.md) · [MIT license](LICENSE)

<sub>Demo footage adapted from lsalomme’s <a href="deploy/README.md#公开测试数据">SO-101 recordings</a> under <a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a>. Clips were trimmed, resized, and arranged with measured trajectories and action labels.</sub>
