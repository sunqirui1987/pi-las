"""离线验证执行边界、失败路径、数据核验和回执一致性，不访问工作台。"""

import hashlib
import json
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import Mock, patch

import numpy as np

from capture import record, upload
from gateway import Failure, poll
from settings import login_fields
from training import check_capture, check_language, publish
from workflows import (
    EPISODES,
    STEPS,
    collect,
    prepare,
    submit,
    verify_all,
    verify_annotations,
)


def sample_result(run_id, steps, track=None):
    """构造与回执一一对应的结果标注。"""
    return {
        "samples": [
            {
                "primary_action": f"{run_id}/n/actions",
                "episode": {"episode_index": 0, "action_segments": track or []},
                "annotations": [
                    dict(
                        id=f"{run_id}/{step['node_id']}/{step['output']['field']}",
                        operator_id=step["operator_id"],
                        **step["output"],
                    )
                    for step in steps
                ],
            }
        ]
    }


def object_step(index):
    """同一算子的不同节点输出不同物品。"""
    return {
        "operator_id": "embodied_object_recognition",
        "episode": 0,
        "node_id": f"objects{index}",
        "status": "COMPLETED",
        "output": {
            "field": "objects",
            "text": json.dumps({"objects": [{"category": str(index)}]}),
        },
    }


class AcceptanceTest(unittest.TestCase):
    """验证任何缺失环节都不能被当作一次成功实跑。"""

    def test_noninteractive(self):
        """配置凭证后可直接运行，无凭证时只在交互终端读取。"""
        with patch("sys.stdin.isatty", return_value=False):
            with self.assertRaises(Failure):
                login_fields({})
            self.assertEqual(
                login_fields(
                    {"ADMIN_EMAIL": "admin@example.test", "ADMIN_PASSWORD": "dummy"}
                ),
                {"email": "admin@example.test", "password": "dummy"},
            )

    def test_catalog(self):
        """平台画布变动时校验实际算子步骤数。"""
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
        self.assertEqual(tuple(counts), STEPS)
        self.assertEqual((sum(counts) - las, las), (10, 4))
        self.assertEqual(len(EPISODES), len(flows))

    def test_no_submission_when_all_preflights_fail(self):
        """全部预检失败时停止，不提交工作流。"""
        bindings = [
            {"workflow_id": str(i), "revision": 1, "dataset_id": "a", "inputs": {}}
            for i in range(11)
        ]
        api = Mock()
        api.call.return_value = {
            "runnable": False,
            "issues": [{"code": "NO_ALLOWED_ROUTE"}],
        }
        with self.assertRaisesRegex(Failure, "没有通过预检"):
            verify_all(api, bindings, Mock())
        self.assertEqual(len(api.call.call_args_list), 11)
        self.assertTrue(
            all(x.args[0].endswith("/preflight") for x in api.call.call_args_list)
        )

    def test_independent_submissions(self):
        """预检后自动受理独立画布，首条失败不阻断其他回执。"""
        bindings = [
            {"workflow_id": str(i), "revision": 1, "dataset_id": str(i), "inputs": {}}
            for i in range(1, 12)
        ]
        events = []

        def respond(path, body=None):
            """用本地响应记录受理和轮询顺序，不执行任何外发。"""
            if path.endswith("/preview"):
                n = int(path.split("/")[-2])
                return sample_result(
                    str(n), [object_step(i) for i in range(STEPS[n - 1])]
                )
            if path.startswith("/internal/datasets/"):
                n = int(path.split("/")[-1])
                return {
                    "is_result": True,
                    "result_directory": "test",
                    "episodes": EPISODES[n - 1],
                }
            if body is not None:
                n = int(body["dataset_id"])
                if path.endswith("preflight"):
                    total = STEPS[n - 1]
                    return {
                        "runnable": True,
                        "basis": "ok",
                        "episodes": EPISODES[n - 1],
                        "max_submissions": total,
                        "expanded_steps": total,
                        "reused_steps": 0,
                    }
                events.append(("submit", n))
                return {"run_id": str(n)}
            n = int(path.split("/")[-1])
            events.append(("poll", n))
            if n == 1:
                return {"status": "FAILED", "code": "MODEL_RESULT_UNKNOWN"}
            return {
                "run_id": str(n),
                "revision": 1,
                "input_dataset_id": str(n),
                "result_dataset_id": str(n),
                "status": "COMPLETED",
                "steps": [object_step(i) for i in range(STEPS[n - 1])],
            }

        api = Mock()
        api.call.side_effect = respond
        report = Mock()
        with (
            patch("builtins.input") as prompt,
            patch("builtins.print"),
            self.assertRaisesRegex(Failure, "部分工作流"),
        ):
            verify_all(api, bindings, report)
        prompt.assert_not_called()
        self.assertTrue(
            all(x.args[0].endswith("/preflight") for x in api.call.call_args_list[:11])
        )
        active = set()
        for action, n in events:
            if n <= 5:
                if action == "submit":
                    active.add(n)
                else:
                    active.remove(n)
                self.assertLessEqual(len(active), 2)
        self.assertFalse(active)
        for action in ("submit", "poll"):
            self.assertCountEqual(
                [i for event, i in events if action == event], range(1, 12)
            )
        self.assertEqual(events.count(("submit", 1)), 1)
        report.assert_called_with("工作流汇总", submitted=11, completed=10, failed=[1])

    def test_distinct_node_results(self):
        """同一算子实例的输出不可相互顶替。"""
        steps = [object_step(1), object_step(2)]
        sample = sample_result("run", steps)["samples"][0]
        verify_annotations("run", steps, sample)
        sample["annotations"].append(sample["annotations"][0])
        with self.assertRaisesRegex(Failure, "重复写入"):
            verify_annotations("run", steps, sample)
        sample["annotations"].pop()
        sample["annotations"][0]["text"] = steps[1]["output"]["text"]
        with self.assertRaisesRegex(Failure, "算子输出不一致"):
            verify_annotations("run", steps, sample)

    def test_output_timeline(self):
        """原始接触片段不能代替动作节点输出，主轨和子任务必须逐段对应。"""
        prepared = (
            "/internal/workflows/w",
            {"dataset_id": "a", "revision": 1},
            {"episodes": 1, "expanded_steps": 1},
        )
        segment = {"start": 0, "end": 1, "subtask": "移动夹爪"}
        step = {
            "operator_id": "embodied_action_timeline",
            "episode": 0,
            "node_id": "n",
            "status": "COMPLETED",
            "output": {"field": "actions", "text": json.dumps({"segments": [segment]})},
        }
        receipt = {
            "run_id": "r",
            "revision": 1,
            "input_dataset_id": "a",
            "result_dataset_id": "result",
            "status": "COMPLETED",
            "steps": [step],
        }
        for track in ([segment], [{"start": 0, "end": 1, "skill": "接触"}], []):
            api = Mock()
            api.call.side_effect = [
                receipt,
                {"is_result": True, "result_directory": "result", "episodes": 1},
                sample_result("r", [step], track),
            ]
            if track == [segment]:
                self.assertEqual(collect(api, prepared, "r", Mock()), "result")
            else:
                with self.assertRaisesRegex(Failure, "缺少子任务"):
                    collect(api, prepared, "r", Mock())

    def test_unexpected_step_count(self):
        """预检展开的步骤与已登记画布不一致时中止。"""
        api = Mock()
        api.call.return_value = {
            "runnable": True,
            "episodes": 1,
            "expanded_steps": 2,
            "reused_steps": 0,
            "basis": "fixed",
        }
        with self.assertRaises(Failure):
            prepare(api, {"workflow_id": "w"}, 1, 1)

    def test_no_false_completion(self):
        """完成状态仍需验证真实步骤和结果，失败及超时不重发。"""
        api = Mock()
        prepared = (
            "/internal/workflows/w",
            {"dataset_id": "a", "revision": 2, "basis": "fixed"},
            {"expanded_steps": 1, "episodes": 1, "max_submissions": 1},
        )
        for step in (
            [],
            [{"status": "COMPLETED", "reused": True}],
            [{"status": "COMPLETED"}],
        ):
            api.call.side_effect = [
                {"run_id": "r"},
                {
                    "run_id": "r",
                    "status": "COMPLETED",
                    "revision": 2,
                    "input_dataset_id": "a",
                    "steps": step,
                },
            ]
            with self.assertRaises(Failure):
                collect(api, prepared, submit(api, prepared, Mock()), Mock())
        self.assertEqual(api.call.call_count, 6)
        read = Mock(return_value={"state": "FAILED", "failure": "private detail"})
        with self.assertRaisesRegex(Failure, "UNKNOWN"):
            poll(read, "state", {"RUNNING"}, "SEALED", 1)
        with self.assertRaisesRegex(Failure, "超时"):
            poll(read, "state", {"RUNNING"}, "SEALED", 0)
        read.assert_called_once()

    def test_default_key_for_both_commands(self):
        """即使双路采集已封存，也准备默认 Key，训练沿用同一把。"""
        from contextlib import nullcontext
        from verify import execute

        for testdata in (True, False):
            api = Mock(installed=True)
            api.login.return_value = nullcontext()
            api.default_token.return_value = {"id": "test", "secret": "private"}
            report = Mock()
            with (
                patch("verify.cloud_inputs", return_value=({}, [], [], [])),
                patch("verify.prepare_captures", return_value="dataset") as capture,
                patch("verify.verify_all", return_value=[]) as workflows,
                patch("verify.verify_training") as training,
            ):
                execute(api, "run", Path("."), report, testdata=testdata)
            api.default_token.assert_called_once()
            capture.assert_called_once_with(
                api, api.default_token.return_value, [], [], report
            )
            self.assertNotIn("private", str(report.call_args_list))
            if testdata:
                workflows.assert_not_called()
                training.assert_not_called()
            else:
                self.assertIs(
                    training.call_args.args[1], api.default_token.return_value
                )

    def test_upload_checksums(self):
        """跨分片边界核对每路摘要、序号和完结计数。"""
        keys = ["joints", "target", "front", "wrist"]
        raw = b"\n".join(
            json.dumps({k: {"t_ns": str(i)} for k in keys}).encode() for i in range(31)
        )
        api = Mock()

        def response(path, body=None, **kwargs):
            """只模拟本地回执，分片序号和摘要原样返回。"""
            if body and body.get("op") == "part":
                return body
            return {
                "streams": [
                    {"key": key, "confirmed_ranges": [[0, 2]], "samples": 31}
                    for key in keys
                ],
                "id": "r",
                "state": "SEALED",
                "dataset_id": "d",
                "format": "LEROBOT_V3",
                "episodes": 1,
                "source": "CAPTURE",
            }

        api.call.side_effect = response
        with patch("capture.docker_replay", return_value=raw):
            result = upload(
                api,
                {"id": "test", "secret": "dummy"},
                "e2e",
                {"rows": range(31), "task": "test"},
                Mock(),
            )
        self.assertEqual(result, "d")
        self.assertEqual(set(api.call.call_args_list[0].args[1]), {"name"})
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
        api = Mock(installed=False)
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
        publisher.assert_called_once_with(data, "e2e", 17, installed=False)
        api.call.assert_any_call("/internal/captures/r/receiver", {"action": "stop"})

    def test_run_follows_pinned_input(self):
        """只有通过预检的输入才能提交，等待期间只读取已受理编号。"""
        api = Mock()
        binding = {"workflow_id": "w", "revision": 2, "dataset_id": "a", "inputs": {}}
        api.call.side_effect = [
            {
                "runnable": True,
                "max_submissions": 1,
                "expanded_steps": 1,
                "reused_steps": 0,
                "episodes": 1,
                "basis": "fixed",
            },
            {"run_id": "r"},
            {"status": "RUNNING"},
            {
                "status": "COMPLETED",
                "run_id": "r",
                "revision": 2,
                "input_dataset_id": "a",
                "steps": [object_step(1)],
                "result_dataset_id": "b",
            },
            {"is_result": True, "result_directory": "folder", "episodes": 1},
            sample_result("r", [object_step(1)]),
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
            check_language(SimpleNamespace(segments=[{"subtask": " "}]))
        episode = Mock()
        episode.trajectory.return_value = (np.zeros((1, 6)), np.ones((1, 6)), None)
        original = {"rows": [{"joints": [0] * 6, "target": [0] * 6}] * 2}
        for exact in (True, False):
            with self.assertRaises(Failure):
                check_capture(episode, original, exact)
        api = Mock()
        api.call.return_value = {"issues": ["blocked"]}
        with self.assertRaises(Failure):
            publish(api, {}, "plan", ["d"], 1, Mock(), None)
        api.call.assert_called_once()
