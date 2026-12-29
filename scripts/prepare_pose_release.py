"""离线选拔下一版本机姿态头。仅产生版本目录，不改变运行配置。"""
import argparse
import hashlib
import os
import re
import subprocess
from datetime import datetime
from pathlib import Path

import numpy as np

import learn_pose as lp
from pose_local_worker import read


def info(path, version):
    return dict(path=str(path), version=version, sha256=hashlib.sha256(path.read_bytes()).hexdigest())


def contenders(work, baseline, current, test):
    eligible = []
    for file in sorted((work / "candidates").glob("ctx30-*/metrics.json")):
        meta = read(file)
        if not meta["accepted"] or meta["baseline_version"] != baseline["version"]:
            continue
        candidate = read(file.parent / "model.json")
        if (candidate["features"] != lp.NAMES or candidate["version"] != file.parent.name
                or len(candidate["trees"]) != meta["trees_total"]):
            raise ValueError("候选头信息与训练记录不一致")
        measured = lp.evaluate(candidate, test)
        if lp.passes(measured, current):
            eligible.append((file.parent, meta, measured))
    if not eligible:
        raise ValueError("没有候选通过当前基线的冻结集验收")
    best = max(metrics["f1"] for _, _, metrics in eligible)
    return len(eligible), [row for row in eligible if row[2]["f1"] == best]


def parity_data(folder, meta):
    golden = read(folder / "parity.json")
    x, prob = np.asarray(golden["X"]), np.asarray(golden["p1"])
    added = meta["manual_count"] + meta["auto_count"]
    if (len(x) < added + min(1000, meta["trained_samples"] - added)
            or x.shape != (len(x), len(lp.NAMES)) or prob.shape != (len(x),)
            or not np.isfinite(x).all() or not np.isfinite(prob).all()
            or not np.allclose(lp.ctx.predict_trees(read(folder / "model.json"), x),
                               prob, atol=1e-9, rtol=0)):
        raise ValueError("训练对账样本不足或导出概率不一致")
    return x, prob


def reviewed_after(local, root, poses, selected, reviews, top):
    # 录制和首次抽帧时间都须晚于所有入围者。对账文件覆盖全部新增人工窗和自动窗。
    cutoff = max((folder / "metrics.json").stat().st_mtime_ns for folder, _, _ in top)
    files = {p.stem for p in (local / "downloads").rglob("*.ts") if p.stat().st_mtime_ns > cutoff}
    used = set()
    for folder, meta, _ in top:
        x, _ = parity_data(folder, meta)
        used.update(map(tuple, x))
    rows, labels, clips, excluded = [], [], 0, 0
    for clip in selected:
        if clip not in files or not reviews.get(clip):
            continue
        frame = root / "_pose_pilot/frames" / clip / "f_0001.jpg"
        if not frame.is_file() or frame.stat().st_mtime_ns <= cutoff:
            continue
        # 包括未复核的窗口。只要有一窗重合就剔除整片，所有候选使用同一批数据。
        windows = {str(s): lp.features(poses, clip, s) for s in range(0, len(poses[clip]["feats"]), 8)}
        if any(tuple(row) in used for row in windows.values()):
            excluded += 1
            continue
        for sec, label in reviews[clip].items():
            if sec not in windows or label not in lp.LABELS:
                raise ValueError("复核窗口或标签不合法")
            rows.append(windows[sec])
            labels.append(label == "dance")
        clips += 1
    if len(set(labels)) != 2:
        raise ValueError("候选训练完成后的复核样本不足，暂不切换")
    return np.asarray(rows), np.asarray(labels), dict(cutoff_ns=cutoff, clips=clips,
            excluded_clips=excluded, windows=len(labels), dance=sum(labels))


def select_winner(top, baseline, x, y):
    # 此处比较单窗分类器。整片门控另有检测、近景、跨片等规则。
    current = lp.head.scores(y, lp.ctx.predict_trees(baseline, x))
    ranked = []
    scores = {}
    for folder, meta, metrics in top:
        result = lp.head.scores(y, lp.ctx.predict_trees(read(folder / "model.json"), x))
        scores[folder.name] = result
        if (result["fn"] <= current["fn"] and result["fp"] <= current["fp"]
                and result["f1"] > current["f1"]):
            ranked.append(((result["f1"], -result["fp"], metrics["auc"]), folder, meta, metrics))
    if not ranked:
        raise ValueError("新复核窗未改善或误判、漏判增加，保留现用版本")
    _, folder, meta, metrics = max(ranked)
    return folder, meta, metrics, dict(previous=current, candidates=scores, target=scores[folder.name])


def go_check(local, model, golden):
    env = dict(os.environ, HEAD_PARITY_MODEL=str(model), HEAD_PARITY_GOLDEN=str(golden))
    result = subprocess.run([local / "build/posecheck.exe", "-test.v", "-test.run", "^TestHeadParitySklearn$"],
                            cwd=local, env=env, capture_output=True, timeout=90,
                            creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0))
    if result.returncode or b"--- PASS: TestHeadParitySklearn" not in result.stdout:
        raise ValueError("Go 模型对账未通过或被跳过")


def prepare(local):
    local = local.resolve(strict=True)
    root, work = local.parent / "train", local / "learning"
    cfg = read(local / "config.json")
    builtin = cfg["builtin"]
    previous = Path(builtin["highlight_pose_gate"]["head_model"]).resolve(strict=True)
    if (cfg.get("enableUpload") or cfg.get("dirs") or Path(builtin["save_path"]).resolve() != local / "downloads"
            or not previous.is_relative_to(root / "gate_head")):
        raise ValueError("仅支持本机训练实例")
    baseline = read(previous)
    match = re.fullmatch(r"v(\d+)-ctx30-bal-\d{8}_\d{6}", baseline["version"])
    if not match or baseline["features"] != lp.NAMES:
        raise ValueError("基线版本或特征不匹配")
    frozen = read(root / "audio_probe/freeze_v3_tolabel.json")["windows"]
    gold = read(root / "_pose_pilot/gold_review.json")
    reviews, inbox = read(work / "reviews.json"), read(work / "inbox.json")
    poses = lp.read_pose_features(root / "pose_features_go.json")
    selected, _ = lp.isolate(poses, gold, frozen, inbox)
    test = lp.test_set(root, poses, frozen)
    current = lp.evaluate(baseline, test)
    count, top = contenders(work, baseline, current, test)
    x, y, cohort = reviewed_after(local, root, poses, selected, reviews, top)
    winner, meta, measured, compared = select_winner(top, baseline, x, y)
    _, date, clock, _ = winner.name.split("-")
    tag = f"v{int(match[1]) + 1}-ctx30-bal"
    version = f"{tag}-{date}_{clock}"
    release = root / "gate_head/releases" / version
    release.mkdir(parents=True, exist_ok=False)
    target = release / f"gate_head_{tag}_trees.json"
    model = dict(read(winner / "model.json"), version=version)
    lp.save(target, model)
    # 在最终文件上验证原 sklearn 概率，再覆盖本次实际用于评估和选择的全部特征向量。
    go_check(local, target, winner / "parity.json")
    probes = np.concatenate((test[0], x))
    lp.save(release / "probes.json", dict(X=probes.tolist(), p1=lp.ctx.predict_trees(model, probes).tolist(),
            frozen_y=test[1].tolist(), frozen_gate=test[2].tolist(), reviewed_y=y.tolist()))
    go_check(local, target, release / "probes.json")
    report = dict(previous=info(previous, baseline["version"]), target=info(target, version),
                  source=info(winner / "model.json", winner.name),
                  prepared_at=datetime.now().astimezone().isoformat(timespec="seconds"),
                  trained_samples=meta["trained_samples"], manual_count=meta["manual_count"],
                  auto_count=meta["auto_count"], eligible=count, finalists=len(top),
                  frozen=dict(windows=len(test[0]), previous=current, target=measured),
                  reviewed=dict(**cohort, **compared), go_parity=True,
                  parity_rows=len(read(winner / "parity.json")["X"]), probe_rows=len(probes), accepted=True)
    lp.save(release / "report.json", report)
    return release / "report.json"


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--local", type=Path, required=True)
    print(prepare(parser.parse_args().local))
