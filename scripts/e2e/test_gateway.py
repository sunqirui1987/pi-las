"""模拟控制台 AuthKey 到期，核对重试次数、管理员身份和临时授权清理。"""

import unittest
from unittest.mock import Mock, patch

import requests

from gateway import Failure, Gateway


def response(status=200, **data):
    result = Mock(status_code=status, content=bool(data))
    result.json.side_effect = data.copy
    return result


class SessionTest(unittest.TestCase):
    def setUp(self):
        self.api = Gateway()
        self.send = Mock()
        self.api.console.request = self.send
        self.credentials = dict(email="admin@example.test", password="fixture")
        self.admin = response(
            id="a", role="platform_admin", auth_key="header.claims.signature"
        )
        self.expired = response(401, code="UNAUTHENTICATED")
        self.warn = self.enterContext(patch("builtins.print"))

    def test_register_and_revoke(self):
        """设备上传后登记或清理遇到失效会话，重发时保持原始参数。"""
        self.send.side_effect = [
            self.admin,
            response(id="temporary"),
            self.expired,
            self.admin,
            response(dataset_id="d"),
            self.expired,
            self.admin,
            response(204),
            response(204),
        ]
        with self.api.login(self.credentials), self.api.token("capture"):
            result = self.api.call("/internal/captures/r/register", {"name": "sample"})
            self.assertEqual(result["dataset_id"], "d")
        calls = self.send.call_args_list
        self.assertEqual(len(calls), 9)
        for call in calls:
            headers = call.kwargs["headers"]
            if call.args[1].endswith("/internal/auth/login"):
                self.assertNotIn("Authorization", headers)
            else:
                self.assertEqual(
                    headers["Authorization"], "Bearer header.claims.signature"
                )
        self.assertIsNone(self.api._key)
        for index in (2, 5):
            self.assertEqual(calls[index], calls[index + 2])
            self.assertIn("Idempotency-Key", calls[index].kwargs["headers"])
            self.assertTrue(calls[index + 1].args[1].endswith("/internal/auth/login"))
        self.assertEqual(
            calls[5].args, ("DELETE", self.api.url + "/internal/admin/tokens/temporary")
        )
        self.assertNotIn("fixture", str(self.warn.call_args_list))
        self.assertIsNone(self.api._admin)

    def test_poll_retry_limit(self):
        self.send.side_effect = [
            self.admin,
            self.expired,
            self.admin,
            self.expired,
            response(204),
        ]
        with (
            self.assertRaisesRegex(Failure, "GET .*401"),
            self.api.login(self.credentials),
        ):
            self.api.call("/internal/captures")
        self.assertEqual(self.send.call_count, 5)
        self.assertEqual(self.send.call_args_list[1], self.send.call_args_list[3])

    def test_identity_change_blocks_writes_and_cleanup(self):
        for user, role in (("b", "platform_admin"), ("a", "user")):
            self.send.reset_mock()
            self.send.side_effect = [
                self.admin,
                response(id="temporary"),
                self.expired,
                response(id=user, role=role, auth_key="header.other.signature"),
                response(204),
            ]
            with (
                self.subTest(user=user, role=role),
                self.assertRaisesRegex(Failure, "身份已变化"),
                self.api.login(self.credentials),
                self.api.token("capture"),
            ):
                self.api.call("/internal/captures/r/register", {})
            self.assertEqual(self.send.call_count, 5)
            self.assertTrue(
                self.send.call_args.args[1].endswith("/internal/auth/logout")
            )

    def test_no_retry(self):
        self.api.device.request = Mock(return_value=self.expired)
        self.send.side_effect = [
            self.admin,
            response(403, code="FORBIDDEN"),
            response(401, code="OTHER"),
            requests.Timeout(),
            self.expired,
        ]
        with (
            self.assertRaisesRegex(Failure, "logout .*401"),
            self.api.login(self.credentials),
        ):
            with self.assertRaisesRegex(Failure, "401"):
                self.api.call("/v1/captures/r", {}, secret="device")
            for error in ("403", "OTHER"):
                with self.assertRaisesRegex(Failure, error):
                    self.api.call("/internal/captures", {})
            with self.assertRaises(requests.Timeout):
                self.api.call("/internal/captures", {})
        self.assertEqual(self.send.call_count, 5)
        self.api.device.request.assert_called_once()

    def test_failed_renewal_does_not_recurse(self):
        self.send.side_effect = [self.admin, self.expired, self.expired, response(204)]
        with (
            self.assertRaisesRegex(Failure, "login .*401"),
            self.api.login(self.credentials),
        ):
            self.api.call("/internal/captures")
        self.assertEqual(self.send.call_count, 4)


class CaptureKeyTest(unittest.TestCase):
    """设备上传优先使用可读 Key，且只撤销当前脚本签发的临时项。"""

    def test_reuse_preferred(self):
        api = Gateway()
        api.call = Mock(
            side_effect=[
                [
                    {"id": "other", "name": "existing"},
                    {"id": "preferred", "name": "testdata"},
                ],
                [{"id": "preferred", "state": "visible", "secret": "fixture"}],
            ]
        )
        with (
            self.assertRaisesRegex(Failure, "上传中断"),
            api.capture_token("batch-capture") as token,
        ):
            self.assertEqual(token["id"], "preferred")
            raise Failure("上传中断")
        self.assertEqual(api.call.call_count, 2)
        api.call.assert_called_with("/internal/tokens/preferred/display", {})

    def test_reuse_another_readable_key(self):
        api = Gateway()
        api.call = Mock(
            side_effect=[
                [{"id": "old", "name": "testdata"}, {"id": "new", "name": "user key"}],
                [{"id": "old", "state": "missing"}],
                [{"id": "new", "state": "visible", "secret": "fixture"}],
            ]
        )
        with api.capture_token("batch-capture") as token:
            self.assertEqual(token["id"], "new")
        self.assertEqual(api.call.call_count, 3)

    def test_temporary_when_empty(self):
        api = Gateway()
        api.call = Mock(
            side_effect=[[], {"id": "temporary", "secret": "fixture"}, None]
        )
        with (
            self.assertRaisesRegex(Failure, "上传中断"),
            api.capture_token("batch-capture"),
        ):
            raise Failure("上传中断")
        self.assertEqual(
            api.call.call_args_list[1].args,
            ("/internal/tokens", {"name": "batch-capture"}),
        )
        api.call.assert_called_with("/internal/admin/tokens/temporary", method="DELETE")

    def test_lookup_error_stops_before_issue(self):
        api = Gateway()
        api.call = Mock(
            side_effect=[
                [{"id": "a", "name": "testdata"}],
                [{"id": "other", "state": "visible", "secret": "fixture"}],
            ]
        )
        with (
            self.assertRaisesRegex(Failure, "编号不匹配"),
            api.capture_token("batch-capture"),
        ):
            self.fail("错误的 Key 被接受")
        self.assertEqual(api.call.call_count, 2)
