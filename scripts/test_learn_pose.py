"""运行 python -B -m unittest discover -s scripts -p test_learn_pose.py。只使用合成数据。"""
import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import numpy as np
from sklearn.tree import DecisionTreeClassifier

import learn_pose as lp


def entry(value, n=8):
    return {"fps": 1, "feats": [[value, 0.06, 0.6, 0.5, 1]] * n}


def name(i):
    return f"person{i}_2026-12-28_07-15-00_000"


def simple_model(names):
    return dict(features=names, init_logodds=0.0, learning_rate=1.0, version="fixture",
                trees=[dict(feature=[1, -2, -2], threshold=[0.7, -2, -2],
                            children_left=[1, -1, -1], children_right=[2, -1, -1],
                            leaf_value=[0, -1, 1])])


class PoseLearningTest(unittest.TestCase):
    def test_read_pose_features_matches_lists(self):
        clip = '片段 "一" 🎬'
        poses = {clip: entry(0.9), "片段二": entry(0.3, 2)}
        poses[clip]["feats"] += [[0, 0, 0, 0, 0]] + entry(0.123456789012345, 7)["feats"] + entry(0.2, 3)["feats"]
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "features.json"
            path.write_text(json.dumps(poses, ensure_ascii=False, indent=2) + "\n", encoding="utf-8-sig")
            for size in (1, 17, 256 * 1024):
                with self.subTest(chunk_size=size):
                    compact = lp.read_pose_features(path, chunk_size=size)
                    self.assertEqual(list(compact), list(poses))
                    for key, data in poses.items():
                        self.assertEqual(compact[key]["feats"].dtype, np.float64)
                        self.assertEqual(lp.fingerprint(compact, key), lp.fingerprint(poses, key))
                        for sec in range(0, len(data["feats"]), 8):
                            actual = lp.features(compact, key, sec)
                            self.assertEqual(actual.shape, (30,))
                            np.testing.assert_array_equal(actual, lp.features(poses, key, sec))

    def test_read_pose_features_rejects_invalid_json_and_duplicates(self):
        item = '"a": {"fps": 1, "feats": [[0, 0, 0, 0, 0]]}'
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "features.json"
            for text in ("", "[]", "{" + item[:-1], "{" + item, "{" + item + ",}",
                         "{" + item + item + "}", "{" + item + "," + item + "}", "{} extra"):
                with self.subTest(text=text):
                    path.write_text(text, encoding="utf-8")
                    with self.assertRaises(ValueError):
                        lp.read_pose_features(path, chunk_size=3)

    def test_select(self):
        data = entry(0.9, 8 * 6 + 2)
        data["feats"][24:32] = entry(0.3)["feats"]
        data["feats"][32:40] = [[0, 0, 0, 0, 0]] * 8
        with patch.object(lp.ctx, "predict_trees", return_value=[0.99, 0.01, 0.8, 0.99, 0.01, 0.2, 0.99]):
            manual, auto, queue = lp.select({"c": data}, ["c"], {"c": {"40": "gesture"}}, {})
        self.assertEqual([v["sec"] for v in auto], [0, 8])
        self.assertEqual(manual, [{"clip": "c", "sec": 40, "label": "gesture"}])
        self.assertEqual(sorted(v["sec"] for v in queue), [16, 24, 32, 48])
        self.assertEqual(queue[0]["sec"], 16)

    def test_history_only_supplements_confident_windows(self):
        poses = {"new": entry(0.9, 16), "archive": entry(0.8, 24)}
        with patch.object(lp.ctx, "predict_trees", return_value=[0.5, 0.99, 0.02, 0.7, 0.8]):
            manual, auto, queue = lp.select(poses, poses, {"archive": {"8": "dance"}}, {}, {"archive"})
        self.assertEqual(manual, [])
        self.assertEqual([(v["source"], v["sec"]) for v in auto], [("inbox", 8), ("history", 0)])
        self.assertEqual([(v["clip"], v["sec"]) for v in queue], [("new", 0)])

    def test_freeze_and_duplicates(self):
        poses = {name(i): entry(i / 10) for i in range(7)}
        poses["copy"] = poses[name(1)]
        poses["other_copy"] = poses[name(4)]
        poses["person0_later"] = entry(0.71)
        frozen = [{"clip": name(i % 3)} for i in range(360)]
        clips, _ = lp.isolate(poses, {name(3): {}}, frozen,
                              [name(3), "copy", "person0_later", name(4), "other_copy"])
        self.assertEqual(list(clips), [name(4)])
        with self.assertRaises(ValueError):
            lp.isolate(poses, {name(0): {}}, frozen, [])
        poses[name(3)] = poses[name(1)]
        with self.assertRaises(ValueError):
            lp.isolate(poses, {name(3): {}}, frozen, [])

    def test_acceptance(self):
        base = dict(f1=0.89, recall=0.9, precision=0.88, accuracy=0.91, new_rejections=6, lost_dance=1)
        better = dict(base, f1=0.90, precision=0.90)
        self.assertTrue(lp.passes(better, base))
        self.assertFalse(lp.passes(base, base))
        self.assertFalse(lp.passes(dict(better, lost_dance=3), base))
        for metric in ("accuracy", "precision", "recall"):
            self.assertFalse(lp.passes(dict(better, **{metric: base[metric] - 0.01}), base))

    def test_go_split_threshold_at_float32_midpoints(self):
        # 在 ±1.5 附近相邻 float32 间隔均为 2^-23。用真实 sklearn 树区分两种中点舍入。
        step = 2.0 ** -23
        for anchor in (1.5, -1.5):
            for offset in (0, 1):
                with self.subTest(anchor=anchor, offset=offset):
                    lo = anchor + offset * step
                    hi = lo + step
                    middle = lo + step / 2
                    left = np.nextafter(middle, -np.inf)
                    right = np.nextafter(middle, np.inf)
                    # 训练点间隔三格，避开 sklearn 的极小特征差过滤，同时保持同一中点。
                    clf = DecisionTreeClassifier(max_depth=1, random_state=42)
                    clf.fit([[lo - step], [hi + step]], [0, 1])
                    split = clf.tree_.threshold[0]
                    self.assertEqual(split, middle)
                    probe = np.array([lo, left, middle, right, hi])
                    expected = clf.predict(probe[:, None]) == 0
                    np.testing.assert_array_equal(expected, [True, True, offset == 0, False, False])
                    # 这些双精度切点都落在同一对 float32 之间，含会向上取整的切点。
                    for threshold in (lo, left, split, right, lo + 0.75 * step):
                        exported = lp.go_split_threshold(threshold)
                        self.assertEqual(exported, middle if offset == 0 else left)
                        np.testing.assert_array_equal(probe <= exported, expected)

    def test_export_retains_upper_tie_after_json_roundtrip(self):
        # 即使两端训练样本预测都正确，未经修正的导出树仍可能把中点分到错误的叶子。
        step = 2.0 ** -24
        low = 0.75
        middle = low + 1.5 * step
        poses = {name(0): entry(low), name(1): entry(low + 3 * step)}
        gold = {name(0): {"0": "other"}, name(1): {"0": "dance"}}
        with tempfile.TemporaryDirectory() as tmp, patch.dict(
                lp.ctx.PARAMS, n_estimators=1, min_samples_leaf=1, max_depth=1, subsample=1.0):
            out = Path(tmp)
            lp.train(poses, gold, [], [], out)
            model = lp.head.read(out / "model.json")
            split = model["trees"][0]["threshold"][0]
            self.assertEqual(split, np.nextafter(middle, -np.inf))
            x = np.zeros((2, len(lp.NAMES)))
            x[:, model["trees"][0]["feature"][0]] = [split, middle]
            np.testing.assert_array_equal(lp.ctx.predict_trees(model, x) > 0.5, [False, True])

    def test_synthetic_training(self):
        poses = {name(i): entry(i / 100) for i in range(42)}
        gold = {name(i): {"0": "dance" if i > 20 else "other"} for i in range(40)}
        manual = [dict(clip=name(40), sec=0, label="dance")]
        auto = [dict(clip=name(41), sec=0, label="other")]
        with tempfile.TemporaryDirectory() as tmp, patch.dict(lp.ctx.PARAMS, n_estimators=3, min_samples_leaf=2):
            out = Path(tmp)
            ticks = []
            model = lp.train(poses, gold, manual, auto, out, lambda *t: ticks.append(t))
            self.assertEqual(ticks, [(1, 3), (2, 3), (3, 3)])
            check = lp.head.read(out / "parity.json")
            self.assertEqual(len(check["X"]), 42)
            np.testing.assert_allclose(lp.ctx.predict_trees(model, np.asarray(check["X"])), check["p1"], atol=1e-9)

    def test_workflow(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            work = root / "work"
            for sub in ("work", "_pose_pilot", "audio_probe", "gate_head"):
                (root / sub).mkdir()
            frozen = [{"clip": name(i % 3), "sec": 0} for i in range(360)]
            poses = {name(i): entry(x) for i, x in enumerate([0.1, 0.2, 0.8, 0.4, 0.96, 0.88])}
            gold = {name(3): {"0": "other"}, name(4): {"0": "dance"}}
            baseline = root / "baseline.json"
            lp.save(baseline, simple_model(lp.NAMES))
            lp.save(root / "pose_features_go.json", poses)
            lp.save(root / "_pose_pilot/gold_review.json", gold)
            lp.save(root / "gate_head/gate_head_v5_trees.json", simple_model(lp.head.NAMES))
            lp.save(root / "audio_probe/freeze_v3_tolabel.json", dict(windows=frozen))
            y = np.array([0, 0, 1] * 120)
            lp.save(root / "audio_probe/freeze_v3_eval.json", dict(
                y=y.tolist(), gate_ok=[True] * 360, p5=(1 / (1 + np.exp(1 - 2 * y))).tolist()))
            lp.save(work / "inbox.json", [name(5)])
            lp.learn(root, work, baseline)
            idle = lp.head.read(work / "status.json")
            self.assertEqual((idle["state"], idle["accuracy"], idle["review_count"]), ("idle", 1.0, 1))
            self.assertFalse((work / "candidates").exists())
            # 历史低置信片不进入新片队列，金标、冻结、历史重复片及非原训练主播不计入。
            archived = name(4).replace("_000", "_001")
            copy = name(3).replace("_000", "_001")
            poses.update({archived: entry(0.78), copy: poses[name(5)], name(6): entry(0.66)})
            lp.save(root / "pose_features_go.json", poses)
            lp.save(work / "history.json", [name(0), name(3), archived, copy, name(5), name(6)])
            lp.learn(root, work, baseline)
            status = lp.head.read(work / "status.json")
            self.assertEqual((status["history_clips"], status["inbox_clips"], status["excluded_clips"]), (1, 1, 4))
            self.assertEqual(status["history_auto_count"], 0)
            self.assertEqual([w["clip"] for w in lp.head.read(work / "queue.json")], [name(5)])
            lp.save(work / "reviews.json", {name(5): {"0": "dance"}})
            with patch.dict(lp.ctx.PARAMS, n_estimators=2, min_samples_leaf=1):
                lp.learn(root, work, baseline)
                result = lp.head.read(work / "status.json")
                self.assertEqual((result["state"], result["review_count"], result["trained_samples"]), ("done", 0, 3))
                self.assertEqual((result["trees_done"], result["trees_total"]), (2, 2))
                self.assertFalse(result["accepted"])
                self.assertTrue((work / result["model_file"]).is_file())
                self.assertEqual(lp.head.read(work / "queue.json"), [])
                with patch.object(lp, "train", side_effect=AssertionError("重复拟合")):
                    lp.learn(root, work, baseline)
            self.assertEqual(lp.head.read(root / "_pose_pilot/gold_review.json"), gold)
            self.assertEqual(lp.head.read(baseline), simple_model(lp.NAMES))
            self.assertEqual(lp.head.read(work / "status.json"), result)


if __name__ == "__main__":
    unittest.main()
