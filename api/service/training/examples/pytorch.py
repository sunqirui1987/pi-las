"""使用本地 PyTorch 模型演示一次监督更新，不会连接机器人或下载权重。"""

import torch
from check_data import connect
from pilas_dataset import collate_samples
from torch.utils.data import DataLoader, IterableDataset, get_worker_info


class Demonstrations(IterableDataset):
    """按进程和 DataLoader 工作线程划分完整示范，避免各进程重复训练。"""

    def __init__(self, plan, rank=0, world_size=1):
        """分布式训练应传入实际进程编号和进程总数。"""
        self.plan = plan
        self.rank = rank
        self.world_size = world_size

    def __iter__(self):
        """每个工作进程只加载分配给自己的连续动作窗口。"""
        worker = get_worker_info()
        workers = worker.num_workers if worker else 1
        position = worker.id if worker else 0
        return self.plan.windows(
            rank=self.rank * workers + position, world_size=self.world_size * workers
        )


def main():
    """以首批实际状态、双机位等图像的均值和任务字节特征验证数据、梯度与掩码。"""
    samples = Demonstrations(connect())
    loader = DataLoader(samples, batch_size=2, collate_fn=collate_samples)
    batch = next(iter(loader))
    inputs = [batch["state"].flatten(1)]
    for image in batch["images"].values():
        inputs.append(image.float().mean(dim=(1, 2, 3)) / 255)
    tokens = torch.zeros(len(batch["instruction"]), 256)
    for i, text in enumerate(batch["instruction"]):
        tokens[i] = torch.bincount(torch.tensor(list(text.encode())), minlength=256)
    features = torch.cat([*inputs, tokens], dim=1)
    target = batch["actions"]
    model = torch.nn.Linear(features.shape[1], target.shape[1] * target.shape[2])
    optimizer = torch.optim.AdamW(model.parameters(), lr=1e-4)
    predicted = model(features).reshape_as(target)
    loss = (predicted - target).square()[batch["valid"]].mean()
    if not torch.isfinite(loss):
        raise ValueError("损失异常，请核对轨迹量纲")
    optimizer.zero_grad()
    loss.backward()
    optimizer.step()
    print("本地线性层试跑通过，动作形状", tuple(target.shape), "损失", loss.item())


if __name__ == "__main__":
    main()
