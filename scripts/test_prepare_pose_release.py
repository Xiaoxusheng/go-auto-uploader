"""只用合成记录测试候选选拔及发布限制。"""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import numpy as np

import prepare_pose_release as release


class PrepareReleaseTest(unittest.TestCase):
    def test_winner_must_improve_and_not_increase_false_positives(self):
        x, y = np.zeros((5, 30)), np.array([True, True, True, False, False])
        baseline = [.8, .3, .4, .1, .2]
        preds = {"more_fp": [.8, .9, .7, .6, .2], "safe": [.8, .9, .4, .1, .2],
                 "same": baseline}
        top = [(Path(name), {}, {"auc": .7}) for name in preds]
        with patch.object(release, "read", side_effect=lambda p: preds[p.parent.name]), \
                patch.object(release.lp.ctx, "predict_trees", side_effect=lambda m, rows: np.array(m)):
            self.assertEqual(release.select_winner(top, baseline, x, y)[0].name, "safe")
            with self.assertRaises(ValueError):
                release.select_winner(top[::2], baseline, x, y)

    def test_overlap_in_unlabelled_window_excludes_entire_clip(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "downloads").mkdir()
            meta = root / "metrics.json"
            meta.touch()
            os.utime(meta, (1000, 1000))
            keys = ["old", "duplicate", "kept"]
            reviews = {key: {"0": "dance"} for key in keys}
            reviews["kept"]["8"] = "gesture"
            poses = {key: {"feats": [0] * 16} for key in keys}
            for key in keys:
                (root / "downloads" / (key + ".ts")).touch()
                frame = root / "_pose_pilot/frames" / key / "f_0001.jpg"
                frame.parent.mkdir(parents=True)
                frame.touch()
                if key == "old":
                    os.utime(frame, (999, 999))
            def features(_, clip, sec):
                return np.full(30, 10 * keys.index(clip) + sec)
            used = features(None, "duplicate", 8)
            with patch.object(release, "parity_data", return_value=([used], None)), \
                    patch.object(release.lp, "features", side_effect=features):
                x, y, stats = release.reviewed_after(root, root, poses, keys, reviews, [(root, {}, {})])
            self.assertEqual(stats["excluded_clips"], 1)
            self.assertEqual(stats["clips"], 1)
            self.assertEqual(x[:, 0].tolist(), [20, 28])
            self.assertEqual(y.tolist(), [True, False])

    def test_skipped_go_test_is_not_a_pass(self):
        skip = subprocess.CompletedProcess([], 0, b"--- SKIP: TestHeadParitySklearn\nPASS")
        with patch.object(release.subprocess, "run", return_value=skip):
            with self.assertRaises(ValueError):
                release.go_check(Path.cwd(), "model", "golden")
