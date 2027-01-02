/** 训练机代码仅引用已安装 SDK 的公开方法，仅在已授权的调用页按字符串字面量写入关联 Key。 */
import type { Plan, Template } from "../../adapters/training-api/training";

export const templates = {
  pi07: "π0.7",
  lingbot: "灵波 LingBot-VLA",
  python: "通用 Python",
};

/** 接入文案对应 SDK 实际返回的字段和随版本提供的示例。 */
export const models = {
  pi07: {
    instructionField: "prompt",
    adapter: "pi07_input",
    script: "pi07.py",
    title: "准备 π0.7 训练样本",
    inputs:
      "需要同步图像、任务指令、关节状态和控制动作。每条样本保留当前画面与后续动作序列。",
    fields: [
      ["多机位画面", "images", "按原机位名取当前 RGB 帧"],
      ["指令与状态", "prompt · state", "交给分词器和状态归一化模块"],
      ["动作监督", "actions · action_mask", "只对有效时间步计算损失"],
    ],
    training:
      "将样本流送入训练器的预处理层，按模型配置重命名机位、缩放图像并分词。只用训练集拟合状态和动作归一化参数。",
    boundary:
      "示例输出 PI-LAS 中间字段。π0.7 训练器和权重需自备，尚未验证官方微调流程。",
    inspect:
      'print(list(item["images"]), item["state"].shape)\nprint(item["actions"].shape, item["action_mask"].sum())',
  },
  lingbot: {
    instructionField: "task",
    adapter: "lingbot_input",
    script: "lingbot.py",
    title: "映射灵波 SO-101 双机位数据",
    inputs:
      "适用于 SO-101、front 和 wrist 两路相机、六维绝对位置。请核对相机安装位置、关节顺序和单位。",
    fields: [
      [
        "前置 / 腕部",
        "camera_top · camera_wrist_left",
        "对应 front 和 wrist 两路 RGB 画面",
      ],
      [
        "机械臂 / 夹爪",
        "arm.position · effector.position",
        "状态和动作均按前五轴与末轴拆分",
      ],
      ["指令与掩码", "task · action_mask", "不对绝对位置动作做差分"],
    ],
    training:
      "将样本流接到灵波的数据加载层，在机器人配置中匹配两路机位、5 维机械臂和 1 维夹爪。按训练集统计量归一化，保留验证集做评估。",
    boundary:
      "示例验证字段映射。灵波训练器和权重需自备。仅在训练器要求本地目录时才运行完整转换。",
    inspect:
      'print(item["observation.images.camera_top"].shape)\nprint(item["action.arm.position"].shape, item["action.effector.position"].shape)',
  },
  python: {
    instructionField: "instruction",
    adapter: "",
    script: "check_data.py",
    title: "用 Python 读取 LeRobot V3",
    inputs:
      "逐帧读取图像和指令。具备真实关节状态与控制动作时，可按连续窗口组批，交给 PyTorch 或自定义训练器。",
    fields: [
      [
        "画面与语言",
        "frame.images · frame.instruction",
        "省略机位参数读取所有相机",
      ],
      [
        "状态与动作",
        "frame.state · frame.action",
        "缺失字段为 None，不能作为监督目标",
      ],
      ["训练窗口", "actions · valid", "每个窗口只含同一示范内同一任务的动作"],
    ],
    training:
      "通过 collate_samples 组批，使用 valid 屏蔽补齐步。多机使用 rank 和 world_size 按示范分工，确保各进程训练步数一致。",
    boundary:
      "PyTorch 示例需要额外安装 torch，并要求图像尺寸、机位和轴定义一致。",
    inspect:
      'print(list(frame.images), frame.timestamp)\nprint("有控制动作", frame.action is not None)',
  },
};

/** 固定版本可独立打开，地址中不含任何凭证。 */
export function releaseURL(id: string) {
  return "/training-api?release=" + encodeURIComponent(id);
}

/** 所有入口按实际固化的示范编号计数，不从比例推算。 */
export function splitCounts(plan: Plan) {
  return {
    train: plan.sources.reduce((n, s) => n + s.train.length, 0),
    validation: plan.sources.reduce((n, s) => n + s.validation.length, 0),
  };
}

/** 安装命令和远程代码都允许训练机用环境变量替换开发机的回环地址。 */
export function remoteExample(
  plan: Plan,
  origin: string,
  batch: boolean,
  secret?: string,
  useSubtasks = false,
) {
  const model = models[plan.template];
  const names = ["StreamingPlan", model.adapter];
  if (batch && !model.adapter) {
    names.push("collate_samples");
  }
  const lines = [
    "import os",
    "from pilas_dataset import " + names.filter(Boolean).join(", "),
    "",
    'url = os.getenv("PILAS_BASE_URL") or ' + JSON.stringify(origin),
    secret
      ? "api_key = " + JSON.stringify(secret)
      : 'api_key = os.environ["PILAS_API_KEY"]',
    "plan = StreamingPlan(url, " +
      JSON.stringify(plan.plan_id) +
      ", api_key=api_key)",
    "",
  ];
  if (batch) {
    lines.push(
      "from torch.utils.data import DataLoader, IterableDataset",
      "",
      "class TrainingData(IterableDataset):",
      '    """按整条示范分配数据，使用单进程 DataLoader。"""',
      "    def __iter__(self):",
      '        """每轮训练重新打开数据流。"""',
      '        windows = plan.windows(split="train", tail="pad",',
      ...(useSubtasks ? ["            use_subtasks=True,"] : []),
      ...(plan.sources.some((source) => source.groups)
        ? ["            group=1,"]
        : []),
      '            rank=int(os.getenv("RANK", "0")),',
      '            world_size=int(os.getenv("WORLD_SIZE", "1")))',
      model.adapter
        ? "        return map(" + model.adapter + ", windows)"
        : "        return windows",
      "",
      "loader = DataLoader(TrainingData(), batch_size=2, num_workers=0" +
        (model.adapter ? "" : ", collate_fn=collate_samples") +
        ")",
      "batch = next(iter(loader), None)",
      "if batch is None:",
      '    raise ValueError("当前进程没有可用窗口，请核对分组和训练进程数")',
      ...(useSubtasks
        ? [
            "# 在本地调试器查看第一条实际训练指令，避免把样本写入日志",
            'preview_instruction = batch["' + model.instructionField + '"][0]',
          ]
        : []),
      model.adapter
        ? 'print(batch["action_mask"].shape)'
        : 'print(batch["actions"].shape, batch["valid"].shape)',
    );
  } else {
    if (model.adapter) {
      lines.push(
        "samples = map(" + model.adapter + ', plan.windows(split="train"))',
        "item = next(samples)",
      );
    } else {
      lines.push('frame = next(plan.episodes("train")).frame(0)');
    }
    lines.push(model.inspect);
  }
  return lines.join("\n");
}

/** 本地示例从实际的 V3 根目录读取，不展示虚构的工作台版本号。 */
export function localExample(template: Template) {
  const model = models[template];
  const lines = [
    "from pilas_dataset import Dataset" +
      (model.adapter ? ", " + model.adapter : ""),
    "",
    'with Dataset.open_lerobot("recording") as data:',
  ];
  if (model.adapter) {
    lines.push(
      "    window = data.windows(episodes=[0], horizon=16)[0]",
      "    item = " + model.adapter + "(window)",
    );
  } else {
    lines.push("    frame = data.episode(0).frame(0)");
  }
  return [
    ...lines,
    ...model.inspect.split("\n").map((line) => "    " + line),
  ].join("\n");
}
