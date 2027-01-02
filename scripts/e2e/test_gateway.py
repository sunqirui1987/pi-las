"""模拟控制台 AuthKey 到期，核对重试次数、管理员身份和默认 Key 复用。"""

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

    def test_issue_and_register(self):
        """签发或登记遇到失效会话，重发时保持原始参数。"""
        self.send.side_effect = [
            self.admin,
            self.expired,
            self.admin,
            response(id="default"),
            self.expired,
            self.admin,
            response(dataset_id="d"),
            response(204),
        ]
        with self.api.login(self.credentials):
            self.api.call("/internal/tokens", {"name": "testdata"})
            result = self.api.call("/internal/captures/r/register", {"name": "sample"})
            self.assertEqual(result["dataset_id"], "d")
        calls = self.send.call_args_list
        self.assertEqual(len(calls), 8)
        for call in calls:
            headers = call.kwargs["headers"]
            if call.args[1].endswith("/internal/auth/login"):
                self.assertNotIn("Authorization", headers)
            else:
                self.assertEqual(
                    headers["Authorization"], "Bearer header.claims.signature"
                )
        self.assertIsNone(self.api._key)
        for index in (1, 4):
            self.assertEqual(calls[index], calls[index + 2])
            self.assertIn("Idempotency-Key", calls[index].kwargs["headers"])
            self.assertTrue(calls[index + 1].args[1].endswith("/internal/auth/login"))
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

    def test_identity_change_blocks_writes(self):
        for user, role in (("b", "platform_admin"), ("a", "user")):
            self.send.reset_mock()
            self.send.side_effect = [
                self.admin,
                self.expired,
                response(id=user, role=role, auth_key="header.other.signature"),
                response(204),
            ]
            with (
                self.subTest(user=user, role=role),
                self.assertRaisesRegex(Failure, "身份已变化"),
                self.api.login(self.credentials),
            ):
                self.api.call("/internal/captures/r/register", {})
            self.assertEqual(self.send.call_count, 4)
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


class DefaultKeyTest(unittest.TestCase):
    """采集与训练复用默认 Key，保留已有用户凭证。"""

    def test_create_once_and_reuse(self):
        api = Gateway()
        key = {"id": "default", "name": "testdata", "secret": "fixture"}
        other = {"id": "other", "name": "user"}
        api.call = Mock(
            side_effect=[
                [other],
                key,
                [other, {"id": "default", "name": "testdata"}],
                [{**key, "state": "visible"}],
            ]
        )
        self.assertEqual(api.default_token()["secret"], "fixture")
        self.assertEqual(api.default_token()["secret"], "fixture")
        self.assertEqual(
            api.call.call_args_list[1].args, ("/internal/tokens", {"name": "testdata"})
        )
        api.call.assert_called_with("/internal/tokens/default/display", {})
        self.assertEqual(api.call.call_count, 4)

    def test_unavailable_default(self):
        api = Gateway()
        api.call = Mock(
            side_effect=[
                [{"id": "old", "name": "testdata"}],
                [{"id": "old", "state": "unavailable"}],
                {"id": "new", "secret": "fixture"},
            ]
        )
        self.assertEqual(api.default_token()["id"], "new")
        api.call.assert_called_with("/internal/tokens", {"name": "testdata"})

    def test_lookup_error_stops_before_issue(self):
        api = Gateway()
        api.call = Mock(
            side_effect=[
                [{"id": "a", "name": "testdata"}],
                [{"id": "other", "state": "visible", "secret": "fixture"}],
            ]
        )
        with self.assertRaisesRegex(Failure, "编号不匹配"):
            api.default_token()
        self.assertEqual(api.call.call_count, 2)
