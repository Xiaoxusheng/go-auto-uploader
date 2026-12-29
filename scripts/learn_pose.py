"""从本机已入池片段选取高置信窗，合并复核标签，重训并独立验收 ctx30 候选。"""
import argparse
import hashlib
import json
import os
import tempfile
from collections import Counter
from datetime import datetime
from pathlib import Path

import numpy as np
from sklearn.ensemble import GradientBoostingClassifier

import train_pose_head as head
import train_pose_kpt17 as ctx
from pose_local_worker import active_baseline


NAMES = ctx.HEAD18_NAMES + ctx.CTX12_NAMES
LABELS = {"dance", "gesture", "closeup", "none", "other"}
AUTO_WEIGHT = 0.2


def save(path, data):
    # 先写同目录临时文件，UI 轮询不应看到半个 JSON。
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as f:
        tmp = Path(f.name)
    try:
        tmp.write_text(json.dumps(data, ensure_ascii=False, allow_nan=False), encoding="utf-8")
        os.replace(tmp, path)
    finally:
        tmp.unlink(missing_ok=True)


def digest(obj):
    raw = json.dumps(obj, sort_keys=True, allow_nan=False, separators=(",", ":")).encode()
    return hashlib.sha256(raw).hexdigest()


def read_pose_features(path, chunk_size=256 * 1024):
    """逐片解码顶层对象，避免同时保留整份 JSON 和几百万个 Python 浮点数。"""
    decoder = json.JSONDecoder()
    poses = {}
    buf = ""
    with path.open(encoding="utf-8-sig") as source:
        def peek():
            nonlocal buf
            buf = buf.lstrip()
            while not buf:
                chunk = source.read(chunk_size)
                if not chunk:
                    return ""
                buf = chunk.lstrip()
            return buf[0]

        def expect(token):
            nonlocal buf
            if peek() != token:
                raise ValueError("姿态特征文件格式错误或不完整")
            buf = buf[1:]

        def decode(token):
            nonlocal buf
            if peek() != token:
                raise ValueError("姿态特征条目格式错误")
            while True:
                try:
                    obj, end = decoder.raw_decode(buf)
                    buf = buf[end:]
                    return obj
                except json.JSONDecodeError:
                    more = source.read(chunk_size)
                    if not more:
                        raise
                    buf += more

        expect("{")
        while peek() != "}":
            if poses:
                expect(",")
            clip = decode('"')
            if clip in poses:
                raise ValueError("姿态特征文件含重复片名")
            expect(":")
            entry = decode("{")
            entry["feats"] = np.asarray(entry["feats"], dtype=np.float64)
            poses[clip] = entry
        expect("}")
        if peek():
            raise ValueError("姿态特征文件末尾有多余数据")
    return poses


def fingerprint(poses, clip):
    entry = poses[clip]
    x = np.asarray(entry["feats"], dtype="<f8")
    if (entry.get("fps", 1) != 1 or x.ndim != 2 or x.shape[1] != 5
            or not np.isfinite(x).all() or not np.isin(x[:, 4], [0, 1]).all()):
        raise ValueError("姿态帧数据异常")
    return hashlib.sha256(x.tobytes()).hexdigest()


def isolate(poses, gold, frozen, inbox):
    holdout = {w["clip"] for w in frozen}
    excluded = {head.identity(c)[0] for c in holdout}
    if len(frozen) != 360 or len(excluded) != 3 or any(head.identity(c)[0] in excluded for c in gold):
        raise ValueError("冻结集数量不符或主播泄漏")
    frozen_ids = {fingerprint(poses, c) for c in holdout}
    original = {c: fingerprint(poses, c) for c in gold}
    if frozen_ids.intersection(original.values()):
        raise ValueError("原始训练片与冻结集重复")
    seen = frozen_ids | set(original.values())
    selected = {}
    # 保持导入顺序，后导入的重复片不会顶掉此前已复核的片段。
    for clip in dict.fromkeys(inbox):
        if not clip or Path(clip).name != clip or clip in (".", "..") or "/" in clip or "\\" in clip:
            raise ValueError("片名不合法")
        if clip not in poses or clip in gold or clip in holdout:
            continue
        if any(clip.startswith(name + "_") for name in excluded):
            continue
        key = fingerprint(poses, clip)
        if key in seen:
            continue
        seen.add(key)
        selected[clip] = key
    return selected, original


def features(poses, clip, sec):
    return np.r_[ctx.features_18d(poses, clip, sec), ctx.features_ctx12(poses, clip, sec)]


def select(poses, clips, reviews, baseline, history=frozenset()):
    keys = [(c, s) for c in clips for s in range(0, len(poses[c]["feats"]), 8)]
    manual, auto, queue = [], [], []
    if not keys:
        return manual, auto, queue
    x = np.array([features(poses, *k) for k in keys])
    p = ctx.predict_trees(baseline, x)
    if not np.isfinite(p).all():
        raise ValueError("现用模型输出无效")
    counts = Counter()
    for (clip, sec), row, prob in zip(keys, x, p):
        label = None if clip in history else reviews.get(clip, {}).get(str(sec))
        if label is not None:
            if label not in LABELS:
                raise ValueError("复核标签不合法")
            manual.append(dict(clip=clip, sec=sec, label=label))
            continue
        det, vis, face = row[:3]
        if det == 0:
            suggestion = "none"
        elif face > 0.12:
            suggestion = "closeup"
        else:
            suggestion = "dance" if prob >= 0.5 else "other"
        item = dict(clip=clip, sec=sec, label=suggestion, prob=float(prob))
        # 低检出、残窗以及判舞与近景规则冲突的窗口均交给人工。每片每类最多四窗。
        full = sec + 8 <= len(poses[clip]["feats"])
        confident = prob <= 0.03 or (prob >= 0.97 and face <= 0.12)
        key = (clip, prob >= 0.5)
        if full and confident and det >= 0.75 and vis >= 0.70 and counts[key] < 4:
            counts[key] += 1
            auto.append(dict(item, source="history" if clip in history else "inbox"))
        elif clip not in history:
            queue.append(item)
    queue.sort(key=lambda item: abs(item["prob"] - 0.5))
    return manual, auto, queue


def test_set(root, poses, frozen):
    ev = head.read(root / "audio_probe/freeze_v3_eval.json")
    x = np.array([features(poses, w["clip"], int(w["sec"])) for w in frozen])
    y, gate = np.asarray(ev["y"], dtype=bool), np.asarray(ev["gate_ok"], dtype=bool)
    v5 = head.predict(head.read(root / "gate_head/gate_head_v5_trees.json"), x[:, :18])
    p5 = np.asarray(ev["p5"])
    if (any(v.shape != (360,) for v in (p5, y, gate)) or len(np.unique(y)) != 2
            or not np.allclose(v5, p5, atol=1e-6, rtol=0)):
        raise ValueError("冻结集顺序或基线不一致")
    return x, y, gate, v5


def evaluate(model, test):
    x, y, gate, v5 = test
    p = ctx.predict_trees(model, x)
    metrics = head.scores(y, p, gate)
    metrics["accuracy"] = 1 - (metrics["fp"] + metrics["fn"]) / len(y)
    rejected = gate & (v5 >= 0.5) & (p < 0.5)
    metrics.update(new_rejections=int(rejected.sum()), lost_dance=int(y[rejected].sum()))
    return metrics


def passes(metrics, baseline):
    # 同时满足历史 v5 三项约束、与当前基线同口径比较。相同性能不触发替换。
    return (metrics["f1"] > 0.8737 and metrics["recall"] >= 0.8728
            and 3 * metrics["lost_dance"] <= metrics["new_rejections"]
            and all(metrics[k] >= baseline[k] for k in ("f1", "recall", "precision", "accuracy"))
            and metrics["f1"] > baseline["f1"])


def go_split_threshold(value):
    """sklearn 先把输入转为 float32，Go 直接用 float64 比较，导出等效的分界点。"""
    lo = np.float32(value)
    if float(lo) > value:
        lo = np.nextafter(lo, np.float32(-np.inf))
    hi = np.nextafter(lo, np.float32(np.inf))
    middle = (float(lo) + float(hi)) / 2
    # 中点按偶数舍入，恰好归右侧的中点要从左侧闭区间排除。
    return middle if np.float32(middle) == lo else float(np.nextafter(middle, -np.inf))


def train(poses, gold, manual, auto, out, progress=None):
    samples = []
    for clip in sorted(gold):
        for sec, label in sorted(gold[clip].items(), key=lambda pair: int(pair[0])):
            if label not in LABELS | {"g", "chat", "gift"}:
                raise ValueError("未识别的金标")
            samples.append((clip, int(sec), label == "dance"))
    for item in manual + auto:
        samples.append((item["clip"], item["sec"], item["label"] == "dance"))
    x = np.array([features(poses, c, s) for c, s, _ in samples])
    y = np.array([label for _, _, label in samples], dtype=bool)
    human_count = len(y) - len(auto)
    weights = np.ones(len(y))
    # 自动标签不能通过海量重复素材支配类别平衡。每类自动总权重不超过人工的 20%。
    for positive in (True, False):
        known = int((y[:human_count] == positive).sum())
        if not known:
            raise ValueError("人工样本缺少类别")
        mask = y[human_count:] == positive
        weights[human_count:][mask] = AUTO_WEIGHT * min(1, known / max(1, mask.sum()))
    weights[y] *= weights[~y].sum() / weights[y].sum()
    def monitor(step, estimator, _):
        done, total = step + 1, estimator.n_estimators
        if progress and (done == total or done % max(total // 20, 1) == 0):
            progress(done, total)
        return False

    clf = GradientBoostingClassifier(**ctx.PARAMS).fit(x, y, sample_weight=weights, monitor=monitor)
    desc = f"ctx30 balanced, {human_count} reviewed, {len(auto)} downweighted"
    model = ctx.export_trees(clf, out.name, NAMES, desc)
    p = clf.predict_proba(x)[:, 1]
    before = np.abs(ctx.predict_trees(model, x) - p)
    for tree in model["trees"]:
        for i, child in enumerate(tree["children_left"]):
            if child != -1:
                tree["threshold"][i] = go_split_threshold(tree["threshold"][i])
    after = np.abs(ctx.predict_trees(model, x) - p)
    print(f"export checked={len(y)} original_mismatches={(before>1e-9).sum()} "
          f"float32_splits_max_error={after.max():.3g}", flush=True)
    if not np.all(after <= 1e-9):
        raise ValueError("导出模型概率误差超限")
    # 覆盖新增窗口和旧样本，保留 sklearn 原始概率用于 Go 侧对账。
    old = human_count - len(manual)
    idx = np.unique(np.r_[np.random.RandomState(42).choice(old, min(old, 1000), replace=False),
                           np.arange(old, len(y)), np.flatnonzero(before > 1e-9)])
    save(out / "model.json", model)
    save(out / "parity.json", dict(X=x[idx].tolist(), p1=p[idx].tolist()))
    return model


def learn(root, work, baseline_path):
    work.mkdir(parents=True, exist_ok=True)
    path = work / "status.json"
    last = head.read(path) if path.exists() else {}
    status = dict(auto_count=0, review_count=0, trained_samples=0, accepted=False)

    def report(state, stage, message=""):
        status.update(state=state, stage=stage, message=message,
                      updated_at=datetime.now().astimezone().isoformat(timespec="seconds"))
        save(path, status)

    report("selecting", "筛选高置信窗口")
    baseline = head.read(baseline_path)
    if baseline["features"] != NAMES:
        raise ValueError("要求 ctx30 模型")
    inbox = head.read(work / "inbox.json") if (work / "inbox.json").exists() else []
    history = head.read(work / "history.json") if (work / "history.json").exists() else []
    reviews = head.read(work / "reviews.json") if (work / "reviews.json").exists() else {}
    if not isinstance(inbox, list) or not isinstance(history, list) or not isinstance(reviews, dict):
        raise ValueError("输入格式错误")
    frozen = head.read(root / "audio_probe/freeze_v3_tolabel.json")["windows"]
    gold = head.read(root / "_pose_pilot/gold_review.json")
    poses = read_pose_features(root / "pose_features_go.json")
    # 历史补样只接受显式列出的原训练主播非金标片。先排新片，避免历史副本挤掉复核。
    streamers = {head.identity(c)[0] for c in gold}
    current_clips = set(inbox)
    extra = [c for c in history if c not in current_clips and c not in gold
             and head.identity(c)[0] in streamers]
    selected, original = isolate(poses, gold, frozen, inbox + extra)
    old_clips = selected.keys() - current_clips
    manual, auto, queue = select(poses, selected, reviews, baseline, old_clips)
    old_count = sum(item["source"] == "history" for item in auto)
    sources = dict(history_auto_count=old_count, inbox_auto_count=len(auto) - old_count,
                   history_clips=len(old_clips), inbox_clips=len(selected) - len(old_clips),
                   excluded_clips=len(set(inbox + history)) - len(selected))
    save(work / "auto.json", auto)
    save(work / "queue.json", queue)
    original_count = sum(map(len, gold.values()))
    status.update(auto_count=len(auto), auto_dance=sum(i["label"] == "dance" for i in auto),
                  baseline_version=baseline.get("version", ""), review_count=len(queue), trained_samples=original_count,
                  manual_count=len(manual), **sources)
    test = test_set(root, poses, frozen)
    current = evaluate(baseline, test)
    status.update(baseline=current)
    if not manual and not auto:
        status.update(current)
        message = "显示当前基线在冻结集上的指标。"
        if queue:
            message += "复核后将自动训练。"
        if status["excluded_clips"]:
            message += "已排除冻结集、重复或无特征片段。"
        report("idle", "等待人工复核" if queue else "等待新样本", message)
        return

    # 仅有待复核窗变化时不重复拟合，保留之前已完成的 Go 校验。
    changed = {i["clip"]: selected[i["clip"]] for i in manual + auto}
    versions = [hashlib.sha256(Path(p).read_bytes()).hexdigest() for p in (__file__, head.__file__, ctx.__file__)]
    key = digest([versions, original, gold, changed, manual, auto, baseline, ctx.PARAMS, AUTO_WEIGHT,
                  hashlib.sha256(test[0].tobytes()).hexdigest(), test[1].tolist(), test[2].tolist()])
    if (last.get("state") == "done" and last.get("train_key") == key
            and all((work / last.get(k, "")).is_file() for k in ("model_file", "parity_file"))):
        last.update(review_count=len(queue), **sources)
        save(path, last)
        return
    origin = f"高置信补样来自历史片 {old_count} 窗、新片 {len(auto) - old_count} 窗。"
    def progress(done, total):
        status.update(trees_done=done, trees_total=total)
        report("training", "训练 30 维姿态分类器", origin + "自动标签降权，人工复核优先。")

    status["trained_samples"] += len(manual) + len(auto)
    progress(0, ctx.PARAMS["n_estimators"])
    out = work / "candidates" / datetime.now().strftime("ctx30-%Y%m%d-%H%M%S-%f")
    out.mkdir(parents=True)
    model = train(poses, gold, manual, auto, out, progress)
    report("evaluating", "冻结集独立评估", "对比现用基线与候选模型，共 360 个窗口。")
    metrics = evaluate(model, test)
    passed = passes(metrics, current)
    status.update(metrics, train_key=key, accepted=passed,
                  model_file=(out / "model.json").relative_to(work).as_posix(),
                  parity_file=(out / "parity.json").relative_to(work).as_posix())
    save(out / "metrics.json", dict(status, params=ctx.PARAMS, pseudo_weight=AUTO_WEIGHT,
                                    baseline_version=baseline.get("version")))
    report("done", "候选评估完成", origin + ("冻结集达标。" if passed else "候选未通过改进要求，保留现用模型。"))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for opt in ("root", "work", "baseline"):
        parser.add_argument("--" + opt, required=True, type=Path)
    args = parser.parse_args()
    try:
        learn(args.root, args.work, active_baseline(args.root, args.work, args.baseline))
    except Exception as exc:
        if args.work.is_dir():
            save(args.work / "status.json", dict(state="error", stage="训练中断", accepted=False,
                 updated_at=datetime.now().astimezone().isoformat(timespec="seconds"),
                 message=f"未更换模型，请检查本机训练日志（{type(exc).__name__}）。"))
        raise


if __name__ == "__main__":
    main()
