"""本机入池与清理回归。仅操作临时样本，不启动服务、ffmpeg 或训练进程。"""
import json
import os
import subprocess
import tempfile
import time
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

import pose_local_worker as local


STAMP = "样本_2026-12-28_09-13-00_000"


def probe_output(data, code=0, stderr=b""):
    return subprocess.CompletedProcess([], code, json.dumps(data).encode(), stderr)


class TestLocalWorker(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.base = Path(tmp.name).resolve()
        root = self.base / "runtime"
        root.mkdir()
        # 任何未预期的进程调用也被拦截，测试不会访问现有运行目录。
        self.start_patch(local.sp, "CREATE_NO_WINDOW", 0, create=True)
        self.run = self.start_patch(local.sp, "run", side_effect=AssertionError("未预期的子进程"))
        self.start_patch(local.shutil, "which", return_value=str(self.base / "ffmpeg.exe"))
        self.start_patch(local.shutil, "disk_usage", return_value=SimpleNamespace(free=20 * 1024**3))
        self.worker = w = local.Worker(root, self.base / "train", self.base / "baseline.json")
        w.repo = self.base / "repo"
        for folder in (w.frames, w.train / "audio_probe", w.dl / "imports", root / "tail", w.repo / "scripts"):
            folder.mkdir(parents=True, exist_ok=True)
        for path, value in ((w.pool, []), (w.gold, {}), (w.features, {}), (w.baseline, {"version": 1})):
            local.publish(path, value)
        (w.repo / "scripts/learn_pose.py").write_text("# fixture", encoding="utf-8")

    def start_patch(self, obj, attr, *args, **kwargs):
        p = patch.object(obj, attr, *args, **kwargs)
        self.addCleanup(p.stop)
        return p.start()

    def test_follow_local_release_without_restarting(self):
        w = self.worker
        model = w.train / "gate_head" / "v13.json"
        model.parent.mkdir()
        local.publish(model, {"version": "v13"})
        gate = {"head_model": str(model)}
        cfg = dict(enableUpload=False, builtin=dict(save_path=str(w.dl), highlight_pose_gate=gate))
        local.publish(w.root / "config.json", cfg)
        with patch.dict(os.environ, {}, clear=True):
            initial = w.key()
            self.assertEqual(local.active_baseline(w.train, w.work, w.baseline), w.baseline)
            os.environ.update(POSE_TRAIN_ROOT=str(w.train), POSE_LEARN_ROOT=str(w.work),
                              DOWNLOADS_ROOT=str(w.dl))
            self.assertEqual(local.active_baseline(w.train, w.work, w.baseline), model)
            self.assertNotEqual(w.key(), initial)
            gate["head_model"] = str(w.baseline)
            local.publish(w.root / "config.json", cfg)
            with self.assertRaises(ValueError):
                w.key()

    def sample(self, name=STAMP + ".ts", parent=None, age=360):
        path = (parent or self.worker.dl) / name
        path.write_bytes(b"test")
        stamp = time.time() - age
        os.utime(path, (stamp, stamp))
        return path

    def assert_protected(self, path, stamp=None):
        self.assertFalse(self.worker.remove_short(path, stamp or local.signature(path)))
        self.assertTrue(path.is_file())
        self.run.assert_not_called()

    def test_short_requires_both_duration_and_video_frame_count(self):
        file = self.sample()
        for duration, count, allowed in [
            (0, 1, False), (0.54, 0, False), (0.54, 19, True),
            (0.54, 20, False), (1, 30, False), (19.5, 19, False), (30, 10, False),
        ]:
            with self.subTest(duration=duration, count=count):
                self.run.side_effect = [
                    probe_output({"format": {"duration": str(duration)}}),
                    probe_output({"streams": [{"nb_read_frames": str(count)}]}),
                ]
                self.assertEqual(local.short_recording(file, "probe"), allowed)
        self.assertTrue(file.exists())

    def test_invalid_probe_never_removes_video(self):
        file = self.sample()
        for error in (probe_output({}, code=1), probe_output({}, stderr=b"invalid video"),
                      probe_output({"format": {"duration": "N/A"}}),
                      subprocess.TimeoutExpired("probe", timeout=30)):
            with self.subTest(error=type(error).__name__):
                self.run.side_effect = [error]
                with self.assertRaises((ValueError, subprocess.TimeoutExpired)):
                    self.worker.remove_short(file, local.signature(file))
                self.assertTrue(file.exists())

    def test_keep_and_existing_frames(self):
        w = self.worker
        file = self.sample()
        for marker in (file.parent / ".keep", file.with_suffix(".keep"), file.with_suffix(".ts.keep")):
            with self.subTest(marker=marker.name):
                marker.touch()
                self.assert_protected(file)
                marker.unlink()
        (w.frames / file.stem).mkdir()
        self.assert_protected(file)

    def test_manifests_and_reviewed_clips_are_protected(self):
        w = self.worker
        file = self.sample()
        labels = {STAMP: {"0": "dance"}}
        pending = [{"clip": STAMP, "sec": 0, "label": "none", "prob": 0.3}]
        cases = [
            (w.pool, [{"clip": STAMP}], []), (w.gold, labels, {}),
            (w.work / "reviews.json", labels, {}), (w.work / "inbox.json", [STAMP], []),
            (w.work / "history.json", [STAMP], []), (w.work / "queue.json", pending, []),
            (w.work / "auto.json", pending, []),
            (w.train / "_pose_pilot/freeze_v2.json", {"windows": pending}, {}),
            (w.train / "audio_probe/freeze_v3_tolabel.json", {"windows": pending}, {}),
            (w.train / "_pose_pilot/pilot_clips.json", pending, []),
            (w.train / "_pose_pilot/gold_labels_all.jsonl", pending[0], {}),
            (w.train / "_pose_pilot/pilot_labels.jsonl", pending[0], {}),
        ]
        for path, data, empty in cases:
            with self.subTest(manifest=path.name):
                local.publish(path, data)
                self.assert_protected(file)
                local.publish(path, empty)

    def test_imports_and_unstable_files_never_removed(self):
        w = self.worker
        for file in [self.sample("user.ts"), self.sample(STAMP + ".mp4"),
                     self.sample(parent=w.dl / "imports"), self.sample(parent=self.base), self.sample(age=2)]:
            with self.subTest(file=file):
                self.assert_protected(file)
        file = self.sample()
        stamp = local.signature(file)
        file.write_bytes(b"changed")
        os.utime(file, (time.time() - 360,) * 2)
        self.assert_protected(file, stamp)
        (self.base / "other.ts").hardlink_to(file)
        self.assert_protected(file)

    def test_unicode_escaped_freeze_and_label_manifests(self):
        w = self.worker
        file = self.sample()
        for path in (w.train / "audio_probe/freeze_v3_tolabel.json",
                     w.train / "_pose_pilot/pilot_labels.jsonl"):
            with self.subTest(path=path.name):
                row = {"clip": STAMP}
                raw = ('{"clip": "other"}\n' + json.dumps(row) + "\n"
                       if path.suffix == ".jsonl" else json.dumps({"windows": [row]}))
                self.assertNotIn(STAMP, raw)
                path.write_text(raw, encoding="utf-8-sig")
                self.assert_protected(file)
                path.unlink()

    def test_changed_while_probing(self):
        w = self.worker
        file = self.sample()
        for change in (lambda: file.write_bytes(b"recording again"),
                       lambda: local.publish(w.pool, [{"clip": STAMP}])):
            with self.subTest(change=change):
                file = self.sample()
                stamp = local.signature(file)
                with patch.object(local, "short_recording", side_effect=lambda *_: change() or True) as probe:
                    self.assertFalse(w.remove_short(file, stamp))
                    self.assertTrue(file.exists())
                    probe.assert_called_once()

    def test_protection_added_during_probe_wins(self):
        w = self.worker
        file = self.sample()
        for marker in (file.parent / ".keep", file.with_suffix(".ts.keep"),
                       w.gold, w.work / "reviews.json", w.work / "inbox.json", self.base / "new-link.ts"):
            with self.subTest(marker=marker.name):
                def protect(*_):
                    if marker.suffix == ".ts":
                        marker.hardlink_to(file)
                    elif marker.suffix == ".json":
                        data = [STAMP] if marker.name == "inbox.json" else {STAMP: {"0": "other"}}
                        local.publish(marker, data)
                    else:
                        marker.touch()
                    return True

                with patch.object(local, "short_recording", side_effect=protect) as probe:
                    self.assertFalse(w.remove_short(file, local.signature(file)))
                    probe.assert_called_once()
                self.assertTrue(file.is_file())
                marker.unlink()
                if marker == w.gold:
                    local.publish(marker, {})

    def test_only_eligible_recording_removed_and_logged(self):
        w = self.worker
        for parent in (w.dl, w.root / "tail"):
            with self.subTest(parent=parent.name):
                file = self.sample(parent=parent)
                self.run.side_effect = [probe_output({"format": {"duration": "0.54"}}),
                                        probe_output({"streams": [{"nb_read_frames": "16"}]})]
                self.assertTrue(w.remove_short(file, local.signature(file)))
                self.assertFalse(file.exists())
                self.assertIn(file.name, (w.work/"cleanup.log").read_text(encoding="utf-8"))
                self.assertFalse(w.log.exists())

    def test_discover_only_stable_or_published_imports(self):
        w = self.worker
        rec = self.sample()
        fresh = self.sample("fresh.ts", age=0)
        imported = self.sample("upload.mp4", parent=w.dl / "imports", age=0)
        self.sample("pending.part", parent=w.dl / "imports")
        self.sample("not-imported.mp4")
        self.sample("高光.ts")
        jobs = []

        def tool(command, *args):
            jobs.append(command)
            if command == "review-ingest":
                file = args[args.index("-downloads") + 1]
                self.assertIn(file, (rec, imported))
                self.assertEqual(args[args.index("-stable-age") + 1], "0" if file == imported else "180")
                local.publish(w.pool, local.read(w.pool) + [{"clip": file.stem}])

        with patch.object(w, "run_tool", side_effect=tool), patch.object(local, "short_recording", return_value=False) as probe:
            progress = []
            w.discover(lambda: progress.append(len(w.known)))
            self.assertEqual(progress, [0, 1, 2])
            w.discover()
            probe.assert_called_once()
        self.assertEqual(jobs, ["review-ingest", "review-ingest", "autogold-sweep"])
        self.assertEqual(local.read(w.work / "inbox.json"), sorted([rec.stem, imported.stem]))
        self.assertTrue(all(f.exists() for f in [rec, fresh, imported]))

    def test_low_space_retains_import_and_retries_after_change(self):
        w = self.worker
        item = self.sample("upload.ts", parent=w.dl / "imports", age=0)
        with patch.object(w, "run_tool") as tool, patch.object(local.traceback, "print_exc"):
            with patch.object(local.shutil, "disk_usage", return_value=SimpleNamespace(free=1024)):
                w.discover()
            w.discover()
            tool.assert_not_called()
            self.assertTrue(item.exists())
            item.write_bytes(b"replacement")
            w.discover()
            self.assertEqual(tool.call_count, 1)
        self.assertFalse((w.work / "inbox.json").exists())

    def test_failed_sweep_retries_without_reingesting(self):
        w = self.worker
        file = self.sample("upload.ts", parent=w.dl / "imports", age=0)
        jobs = []

        def tool(command, *args):
            jobs.append(command)
            if command == "review-ingest":
                local.publish(w.pool, [{"clip": file.stem}])
            elif jobs.count("autogold-sweep") == 1:
                raise subprocess.CalledProcessError(1, "simulated sweep failure")

        with patch.object(w, "run_tool", side_effect=tool):
            with self.assertRaises(subprocess.CalledProcessError):
                w.discover()
            self.assertNotIn(file.stem, local.read(w.work / "inbox.json", []))
            w.discover()
            w.discover()
        self.assertEqual(jobs, ["review-ingest", "autogold-sweep", "autogold-sweep"])
        self.assertEqual(local.read(w.work / "inbox.json"), [file.stem])

    def test_digest_and_training_are_idempotent(self):
        w = self.worker
        for path in (w.work / "inbox.json", w.work / "history.json", w.work / "reviews.json",
                     w.gold, w.baseline, w.repo / "scripts/learn_pose.py",
                     w.repo / "scripts/train_pose_head.py", w.repo / "scripts/train_pose_kpt17.py",
                     w.train / "audio_probe/freeze_v3_tolabel.json", w.train / "audio_probe/freeze_v3_eval.json"):
            with self.subTest(path=path.name):
                before = w.key()
                path.write_text('{"fixture": true}', encoding="utf-8")
                self.assertNotEqual(w.key(), before)
        before = w.key()
        # 大特征文件按文件签名检查，同内容原子替换也需要重新筛选。
        local.publish(w.features, {})
        self.assertNotEqual(w.key(), before)
        original = w.key()
        local.publish(w.work / "status.json", {"state": "idle"})
        self.assertEqual(w.key(), original)
        self.run.side_effect = None
        w.learn()
        w.learn()
        self.assertEqual(self.run.call_count, 1)
        local.publish(w.work / "reviews.json", {STAMP: {"0": "dance"}})
        self.run.side_effect = subprocess.CalledProcessError(1, "fixture")
        with self.assertRaises(subprocess.CalledProcessError):
            w.learn()
        self.assertEqual(local.read(w.work / "consumed.json")["key"], original)
        self.run.side_effect = None
        w.learn()
        self.assertEqual(local.read(w.work / "consumed.json")["key"], w.key())

    def test_parity_rejects_skip_and_paths_outside_candidates(self):
        w = self.worker
        folder = w.work / "candidates"
        folder.mkdir()
        (folder / "model.json").touch()
        (folder / "test.json").touch()
        status = dict(state="done", model_file="candidates/model.json", parity_file="candidates/test.json")
        local.publish(w.work / "status.json", dict(status, model_file=str(w.baseline)))
        with self.assertRaises(ValueError):
            w.parity()
        self.run.assert_not_called()
        local.publish(w.work / "status.json", status)
        self.run.side_effect = [
            subprocess.CompletedProcess([], 0, b"--- SKIP: TestHeadParitySklearn"),
            subprocess.CompletedProcess([], 0, b"--- PASS: TestHeadParitySklearn (0.13s)"),
        ]
        with self.assertRaises(ValueError):
            w.parity()
        self.assertFalse(local.read(w.work / "parity.json")["passed"])
        w.parity()
        w.parity()
        self.assertTrue(local.read(w.work / "parity.json")["passed"])
        self.assertEqual(self.run.call_count, 2)


if __name__ == "__main__":
    unittest.main()
