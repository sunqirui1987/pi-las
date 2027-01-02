"""离线验证执行边界、失败路径、数据核验和计费保护，不访问工作台。"""

import hashlib
import json
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import Mock, patch

import numpy as np

from capture import record, upload
from confirm import confirm
from gateway import Failure, Gateway, poll
from training import check_capture, check_language, publish
from workflows import EPISODES, SUBMISSIONS, collect, prepare, submit, verify_all


class AcceptanceTest(unittest.TestCase):
    """验证任何缺失环节都不能被当作一次成功实跑。"""

    def test_noninteractive(self):
        """无交互终端时拒绝启动。"""
        with (
            patch("sys.stdin.isatty", return_value=False),
            patch("builtins.print"),
            self.assertRaises(SystemExit),
        ):
            confirm()

    def test_catalog(self):
        """平台画布变动时校验外发清单和上限需要同步更新。"""
        flows = json.loads(Path("api/cmd/load-test-data/workflows.json").read_bytes())[
            "workflows"
        ]
        counts = []
        las = 0
        for flow in flows:
            operators = [
                n["ref"]["node_id"] for n in flow["graph"]["nodes"] if "ref" in n
            ]
            counts.append(len(operators))
            las += sum(x.startswith("system:las_") for x in operators)
        self.assertEqual(tuple(counts), SUBMISSIONS)
        self.assertEqual((sum(counts) - las, las), (10, 4))
        self.assertEqual(len(EPISODES), len(flows))

    def test_rejection_before_submit(self):
        """已完成所有预检但未确认费用时，不能提交任何工作流。"""
        bindings = [
            {"workflow_id": str(i), "revision": 1, "dataset_id": "a", "inputs": {}}
            for i in range(11)
        ]
        api = Mock()
        api.call.side_effect = [
            dict(
                runnable=True,
                max_submissions=limit,
                reused_steps=0,
                episodes=count,
                basis="b",
            )
            for count, limit in zip((*EPISODES, 2), (*SUBMISSIONS, 0), strict=True)
        ]
        with (
            patch("sys.stdin.isatty", return_value=True),
            patch("builtins.input", return_value=""),
            patch("builtins.print"),
            self.assertRaises(Failure),
        ):
            verify_all(api, bindings, ["a", "b"], Mock())
        self.assertEqual(len(api.call.call_args_list), 12)
        self.assertTrue(
            all(x.args[0].endswith("/preflight") for x in api.call.call_args_list)
        )

    def test_independent_submissions(self):
        """确认后独立画布先受理，首条失败不阻断其他回执，追加等待第九条结束。"""
        bindings = [
            dict(workflow_id=str(i), revision=1, dataset_id=str(i), inputs={})
            for i in range(1, 12)
        ]
        events = []

        def respond(path, body=None):
            """用本地响应记录受理和轮询顺序，不执行任何外发。"""
            if path.startswith("/internal/datasets/"):
                n = int(path.split("/")[-1])
                return dict(
                    is_result=True,
                    result_directory="test",
                    episodes=EPISODES[n - 1] if n else 2,
                )
            if body is not None:
                n = int(body["dataset_id"])
                if path.endswith("preflight"):
                    total = SUBMISSIONS[n - 1] if n else 0
                    return dict(
                        runnable=True,
                        basis="ok",
                        episodes=EPISODES[n - 1] if n else 2,
                        max_submissions=total,
                        expanded_steps=total,
                        reused_steps=0,
                    )
                events.append(("submit", n))
                return {"run_id": str(n)}
            n = int(path.split("/")[-1])
            events.append(("poll", n))
            if n == 1:
                return dict(status="FAILED", code="MODEL_RESULT_UNKNOWN")
            return dict(
                run_id=str(n),
                revision=1,
                input_dataset_id=str(n),
                result_dataset_id=str(n),
                status="COMPLETED",
                steps=[dict(status="COMPLETED")] * (SUBMISSIONS[n - 1] if n else 0),
            )

        api = Mock()
        api.call.side_effect = respond
        report = Mock()
        with (
            patch("sys.stdin.isatty", return_value=True),
            patch("builtins.input", return_value="RUN"),
            patch("builtins.print"),
            self.assertRaisesRegex(Failure, "部分工作流"),
        ):
            verify_all(api, bindings, ["0", "other"], report)
        self.assertEqual(events[:11], [("submit", i) for i in range(1, 12)])
        self.assertEqual(events[11:13], [("poll", 9), ("submit", 0)])
        self.assertEqual(events.count(("submit", 1)), 1)
        report.assert_called_with("工作流汇总", submitted=12, completed=11, failed=[1])

    def test_cleanup_keeps_primary_error(self):
        """撤销失败不能掩盖原始任务错误，也不能泄露凭证。"""
        api = Gateway()
        api.call = Mock(side_effect=[{"id": "test"}, Failure("cleanup")])
        with (
            patch("builtins.print") as warn,
            self.assertRaisesRegex(Failure, "原始错误"),
        ):
            with api.token("demo"):
                raise Failure("原始错误")
        warn.assert_called_once()

    def test_unexpected_cost(self):
        """预检外发超出已审阅的画布范围直接中止。"""
        api = Mock()
        api.call.return_value = dict(
            runnable=True, episodes=1, max_submissions=2, reused_steps=0
        )
        with self.assertRaises(Failure):
            prepare(api, {"workflow_id": "w"}, 1, 1)

    def test_no_false_completion(self):
        """完成状态仍需验证真实步骤和结果，失败及超时不重发。"""
        api = Mock()
        prepared = (
            "/internal/workflows/w",
            dict(dataset_id="a", revision=2, basis="fixed"),
            dict(expanded_steps=1, episodes=1, max_submissions=1),
        )
        for step in (
            [],
            [dict(status="COMPLETED", reused=True)],
            [dict(status="COMPLETED")],
        ):
            api.call.side_effect = [
                dict(run_id="r"),
                dict(
                    run_id="r",
                    status="COMPLETED",
                    revision=2,
                    input_dataset_id="a",
                    steps=step,
                ),
            ]
            with self.assertRaises(Failure):
                collect(api, prepared, submit(api, prepared, Mock()), Mock())
        self.assertEqual(api.call.call_count, 6)
        read = Mock(return_value=dict(state="FAILED", failure="private detail"))
        with self.assertRaisesRegex(Failure, "UNKNOWN"):
            poll(read, "state", {"RUNNING"}, "SEALED", 1)
        with self.assertRaisesRegex(Failure, "超时"):
            poll(read, "state", {"RUNNING"}, "SEALED", 0)
        read.assert_called_once()

    def test_temporary_key(self):
        """发生异常也仅撤销本轮新建凭证。"""
        api = Gateway()
        api.call = Mock(return_value={"id": "test"})
        with self.assertRaises(Failure):
            with api.token("demo"):
                raise Failure("中断")
        api.call.assert_called_with("/internal/admin/tokens/test", method="DELETE")

    def test_upload_checksums(self):
        """跨分片边界核对每路摘要、序号和完结计数。"""
        keys = ["joints", "target", "front", "wrist"]
        raw = b"\n".join(
            json.dumps({k: dict(t_ns=str(i)) for k in keys}).encode() for i in range(31)
        )
        api = Mock()

        def response(path, body=None, **kwargs):
            """只模拟本地回执，分片序号和摘要原样返回。"""
            if body and body.get("op") == "part":
                return body
            return dict(
                streams=[
                    dict(key=key, confirmed_ranges=[[0, 2]], samples=31) for key in keys
                ],
                id="r",
                state="SEALED",
                dataset_id="d",
                format="LEROBOT_V3",
                episodes=1,
                source="CAPTURE",
            )

        api.call.side_effect = response
        with patch("capture.docker_replay", return_value=raw):
            result = upload(
                api,
                dict(id="test", secret="dummy"),
                "e2e",
                dict(rows=range(31), task="test"),
                Mock(),
            )
        self.assertEqual(result, "d")
        bodies = [c.args[1] for c in api.call.call_args_list if c.kwargs.get("secret")]
        self.assertEqual(
            [b["op"] for b in bodies], ["begin"] + ["part"] * 8 + ["finish", "status"]
        )
        for item in bodies[1:-2]:
            self.assertEqual(
                item["sha256"], hashlib.sha256(item["jsonl"].encode()).hexdigest()
            )
        for stream in bodies[-2]["streams"]:
            self.assertEqual((stream["samples"], stream["parts"]), (31, 2))

    def test_ros_receiver_lifecycle(self):
        """网关领取录制后进入启动中，订阅就绪后才能发布并请求封存。"""
        api = Mock()
        api.call.side_effect = [
            {"domain_id": 17},
            {"id": "r"},
            [{"id": "r", "state": "LAUNCHING"}],
            [{"id": "r", "state": "RECEIVING"}],
            [{"id": "r", "state": "RECEIVING"}],
            {},
            [{"id": "r", "state": "STOPPING"}],
            [{"id": "r", "state": "SEALED", "parts": 4, "bytes": 10}],
            {"dataset_id": "d"},
            {"source": "CAPTURE", "format": "LEROBOT_V3", "episodes": 1},
        ]
        data = {"task": "test"}
        with patch("capture.docker_replay") as publisher, patch("gateway.time.sleep"):
            self.assertEqual(record(api, "e2e", data, Mock()), "d")
        publisher.assert_called_once_with(data, "e2e", 17)
        api.call.assert_any_call("/internal/captures/r/receiver", {"action": "stop"})

    def test_run_follows_pinned_input(self):
        """只有通过预检的输入才能提交，等待期间只读取已受理编号。"""
        api = Mock()
        binding = dict(workflow_id="w", revision=2, dataset_id="a", inputs={})
        api.call.side_effect = [
            dict(
                runnable=True,
                max_submissions=1,
                expanded_steps=1,
                reused_steps=0,
                episodes=1,
                basis="fixed",
            ),
            {"run_id": "r"},
            {"status": "RUNNING"},
            dict(
                status="COMPLETED",
                run_id="r",
                revision=2,
                input_dataset_id="a",
                steps=[{"status": "COMPLETED"}],
                result_dataset_id="b",
            ),
            dict(is_result=True, result_directory="folder", episodes=1),
        ]
        prepared = prepare(api, binding, 1, 1)
        with patch("gateway.time.sleep"):
            self.assertEqual(
                collect(api, prepared, submit(api, prepared, Mock()), Mock()), "b"
            )
        calls = api.call.call_args_list
        self.assertEqual(calls[1].args[1]["basis"], "fixed")
        self.assertEqual(calls[2].args, calls[3].args)
        self.assertEqual(calls[4].args, ("/internal/datasets/b",))

    def test_bad_training_data(self):
        """空子任务、错轴、缺帧和发布预检失败都不得继续。"""
        with self.assertRaises(Failure):
            check_language(SimpleNamespace(segments=[dict(subtask=" ")]))
        episode = Mock()
        episode.trajectory.return_value = (np.zeros((1, 6)), np.ones((1, 6)), None)
        original = dict(rows=[dict(joints=[0] * 6, target=[0] * 6)] * 2)
        for exact in (True, False):
            with self.assertRaises(Failure):
                check_capture(episode, original, exact)
        api = Mock()
        api.call.return_value = {"issues": ["blocked"]}
        with self.assertRaises(Failure):
            publish(api, {}, "plan", ["d"], 1, Mock(), None)
        api.call.assert_called_once()
