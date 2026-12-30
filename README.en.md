<p align="center">
  <img src="docs/images/pi-las.svg" width="232" alt="PI-LAS">
</p>

<p align="center">
  <strong>Open-source annotation workspace for robotics</strong><br>
  Identify objects and actions across camera views, review each segment, and export LeRobot V3 datasets.
</p>

<p align="center">
  <a href="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml"><img src="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml/badge.svg?branch=main" alt="CI · Docker"></a>
  <a href="https://app.codecov.io/gh/sunqirui1987/pi-las"><img src="https://codecov.io/gh/sunqirui1987/pi-las/branch/main/graph/badge.svg" alt="Codecov"></a>
  <a href="api/service/dataset/README.md"><img src="https://img.shields.io/badge/LeRobot-v3-087F8C" alt="LeRobot V3"></a>
  <a href="deploy/README.md"><img src="https://img.shields.io/badge/Self--hosted-Docker%20Compose-2186db?logo=docker&amp;logoColor=white" alt="Docker Compose"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-1676b6" alt="MIT"></a>
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#running-a-workflow">Workflows</a> ·
  <a href="#operators">Operators</a> ·
  <a href="prd/developer.md#quickstart">API</a> ·
  <a href="README.md">简体中文</a>
</p>

[![PI-LAS canvas connecting the input dataset to object recognition, action labeling, SOP matching, and the output dataset](docs/images/workflow-canvas.png)](docs/images/workflow-canvas.png)

**Which gripper picked up the green bottle, and when?** At **16–18 seconds** in the [tabletop cleanup video](https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_caption/v1/main_480p.mp4#t=16,18), the gripper on the left lifts the bottle. Compare the [action timeline](api/service/operator/embodiedcaption/actiontimeline/examples/output.json) with the [SOP result](api/service/operator/embodiedcaption/soptimeline/examples/output.json) to see which instruction matches this `Pick` action.

## Quick start

### Deploy on Qiniu

<a href="https://portal.qiniu.com/las/deployments/new?repo=sunqirui1987%2Fpi-las&amp;source=branch&amp;ref=main" target="_blank" rel="noopener noreferrer" title="Open Qiniu in a new tab · On GitHub, hold ⌘ or Ctrl while clicking"><img src="https://raw.githubusercontent.com/qiniu/deployment/main/assets/button.svg" width="172" alt="Deploy on Qiniu"></a>

Qiniu LAS runs the console, Go gateway, background workers, and PostgreSQL together. Use it for short trials billed by runtime. Follow the [first login guide](deploy/qiniu/README.md#first-login) to create an administrator account. Export important data before the instance expires.

### Self-host with Docker Compose

To deploy from source, install Docker Compose v2 and Python 3.9+. Start in the repository root and replace the example email with the administrator’s address.

```sh
cd deploy
python3 init.py --email admin@example.com --port 13000
docker compose -f compose.yaml -f compose.build.yaml build api web
docker compose up -d --wait postgres
docker compose run --rm migrate
docker compose up -d --wait api web
```

Sign in to the [console](http://127.0.0.1:13000/login) with that address and the initial password in `deploy/private/config.yaml`. Store the password securely and remove the entire `admin` section. Back up `deploy/private/` and `deploy/.env` alongside the database.

[Prebuilt images, HTTPS, backups, and recovery](deploy/README.md)

## Running a workflow

1. **Connect recordings.** Configure Qiniu Kodo and select a LeRobot V3 directory containing `meta/info.json`. Try the [two sample episodes](docs/guide.en.md#try-two-episodes-without-a-model) to check import and playback.
2. **Connect nodes.** Between the input and output datasets, add object recognition, action labeling, and SOP matching. Choose a camera and pass each step’s output to the next step for the same episode.
3. **Run a batch.** Configure a [video model](prd/developer.md#三个视频标注算子), then select **Run all**. Track progress on each node and locate the episode and segment behind a failure.
4. **Review and export.** Adjust action boundaries against the video and save a new dataset. Keep the originals and [export the reviewed version to Kodo](docs/guide.en.md#review-and-export) or use it in another workflow.

[![Shared workflows with node connections and the current member’s latest run status](docs/images/workflows.png)](docs/images/workflows.png)

## Operators

Run any of the seven built-in operators on its own or combine them into workflow nodes. The links below open sample results without calling a model.

[![Catalog of seven operators with sample media, online tests, and API instructions](docs/images/operators.png)](docs/images/operators.png)

- **Prepare recordings** · [Recording precheck](api/service/operator/las/precheck/examples/output.json) · [Privacy masking](api/service/operator/las/privacy/examples/output.json) · [Depth estimation](api/service/operator/las/depth/examples/output.json)
- **Label video** · [Object recognition](api/service/operator/embodiedcaption/objectrecognition/examples/output.json) · [Action timeline](api/service/operator/embodiedcaption/actiontimeline/examples/output.json) · [SOP timeline](api/service/operator/embodiedcaption/soptimeline/examples/output.json)
- **Review labels** · [Annotation quality check](api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json)

## Documentation

[User guide](docs/guide.en.md) · [API](prd/developer.md) · [Custom operators and workflow nodes](api/service/worknode/README.md) · [Local development](docs/development.en.md) · [MIT License](LICENSE)
