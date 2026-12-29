"""只使用临时训练目录和模拟请求，不接触运行中的录制进程。"""
import hashlib
import json
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import Mock

import pose_local_release as release


def write(path, data):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(data), encoding="utf-8")


class LocalReleaseTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = Path(tmp.name).resolve()
        self.runtime = SimpleNamespace(root=root, train=root / "train", verify_local=Mock(return_value=7))
        heads = self.runtime.train / "gate_head"
        self.report = heads / "releases/v13/report.json"
        self.old, self.new = heads / "v12.json", self.report.parent / "v13.json"
        info = dict(accepted=True, go_parity=True)
        for key, path in (("previous", self.old), ("target", self.new)):
            write(path, dict(version=path.stem))
            info[key] = dict(path=str(path), version=path.stem,
                             sha256=hashlib.sha256(path.read_bytes()).hexdigest())
        write(self.report, info)
        self.config = root / "config.json"
        gate = dict(enable=True, head_filter_enable=True, head_model=str(self.old))
        self.original = dict(enableUpload=False, dirs=[], dashboardUser="sample", dashboardPass="sample",
                             builtin=dict(save_path=str(root / "downloads"), highlight_pose_gate=gate),
                             other={"preserve": [3]})
        write(self.config, self.original)
        self.session = SimpleNamespace(headers={}, request=Mock(side_effect=self.reply))

    def reply(self, method, url, *, json, allow_redirects, timeout):
        self.assertFalse(self.session.trust_env)
        self.assertFalse(allow_redirects)
        self.assertTrue(url.startswith("http://127.0.0.1:8080/api/v1/"))
        cfg = release.read(self.config)
        if method == "POST":
            data = dict(token="fixture")
        elif method == "PUT":
            self.assertEqual((json["dashboardUser"], json["dashboardPass"]), ("", ""))
            write(self.config, dict(json, dashboardUser=cfg["dashboardUser"], dashboardPass=cfg["dashboardPass"]))
            data = None
        elif url.endswith("/summary"):
            data = dict(gate=release.gate(cfg))
        else:
            data = dict(cfg, dashboardUser="", dashboardPass="")
        return SimpleNamespace(status_code=200, json=lambda: dict(code=200, data=data))

    def switch(self, action):
        return release.switch(self.runtime, self.report, action, self.session)

    def test_check_activate_rollback(self):
        stamp = self.runtime.root / "learning/consumed.json"
        write(stamp, {"key": "cached"})
        self.assertEqual(self.switch("check"), "previous")
        self.assertEqual(release.read(stamp)["key"], "cached")
        self.assertNotIn("PUT", [c.args[0] for c in self.session.request.call_args_list])
        self.assertEqual(self.switch("activate"), "target")
        self.assertEqual(release.read(stamp)["key"], "")
        active = release.read(self.config)
        self.assertEqual(release.gate(active)["head_model"], str(self.new))
        release.gate(active)["head_model"] = str(self.old)
        self.assertEqual(active, self.original)
        self.assertEqual(self.switch("rollback"), "previous")
        self.assertEqual(release.read(self.config), self.original)

    def test_unexpected_model_and_invalid_hash_stop_before_login(self):
        with self.assertRaises(release.ReleaseError):
            self.switch("rollback")
        write(self.new, dict(version="modified"))
        with self.assertRaises(release.ReleaseError):
            self.switch("activate")
        self.session.request.assert_not_called()

    def test_reject_failed_parity_and_upload(self):
        report = release.read(self.report)
        write(self.report, dict(report, go_parity=False))
        with self.assertRaises(release.ReleaseError):
            self.switch("activate")
        write(self.report, report)
        write(self.config, dict(self.original, enableUpload=True))
        with self.assertRaises(release.ReleaseError):
            self.switch("activate")
        self.session.request.assert_not_called()

    def test_pid_change_stops_before_put(self):
        self.runtime.verify_local.side_effect = [7, 8]
        with self.assertRaises(release.ReleaseError):
            self.switch("activate")
        self.assertNotIn("PUT", [c.args[0] for c in self.session.request.call_args_list])


if __name__ == "__main__":
    unittest.main()
