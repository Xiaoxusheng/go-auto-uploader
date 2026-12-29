"""训练 Uploader 的 8 秒舞蹈分类器。输入均为现有文件，只写新的候选目录。"""
import argparse
import hashlib
import json
import re
from datetime import datetime
from pathlib import Path

import numpy as np
import sklearn
from sklearn.ensemble import GradientBoostingClassifier
from sklearn.metrics import f1_score, precision_score, recall_score, roc_auc_score
from sklearn.model_selection import GroupKFold

NAMES = ["det_rate", "vis_mean", "face_mean", "ext_mean", "aspect_mean",
         "vis_std", "vis_min", "vis_max", "face_std", "face_min", "face_max",
         "ext_std", "ext_min", "ext_max", "aspect_std", "aspect_min", "aspect_max", "has_det"]
# 在查看冻结集之前固定训练参数，沿用 v10 的配置。
PARAMS = dict(random_state=42, n_estimators=300, learning_rate=0.05, max_leaf_nodes=31)


def read(path):
    return json.loads(path.read_text(encoding="utf-8-sig"))


def write(path, data):
    with path.open("x", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False, allow_nan=False, indent=1)


def identity(clip):
    match = re.fullmatch(r"(.+)_(\d{4}-\d\d-\d\d_\d\d-\d\d-\d\d)_\d+", clip)
    if not match:
        raise ValueError("片名无法解析直播场次")
    return match[1], match[2]


def features(poses, clip, sec):
    # 与 internal/pose.HeadFeatures 一致，仅汇总检出帧，保留不足 8 秒的尾窗。
    entry = poses[clip]
    if entry.get("fps", 1) != 1 or sec < 0 or sec >= len(entry["feats"]):
        raise ValueError("时间轴或帧率不匹配")
    win = np.asarray(entry["feats"][sec:sec+8], dtype=float)
    if win.shape[1] != 5 or not np.isfinite(win).all() or not np.isin(win[:, 4], [0, 1]).all():
        raise ValueError("姿态帧数据异常")
    hit = win[win[:, 4] == 1, :4]
    if not len(hit):
        return np.zeros(18)
    stats = np.stack([hit.std(0), hit.min(0), hit.max(0)], axis=1)
    return np.r_[len(hit)/len(win), hit.mean(0), stats.ravel(), 1.0]


def scores(y, p, gate=True):
    pred = (p >= 0.5) & gate
    return dict(f1=float(f1_score(y, pred)), precision=float(precision_score(y, pred)),
                recall=float(recall_score(y, pred)), auc=float(roc_auc_score(y, p)),
                tp=int((pred & y).sum()), fp=int((pred & ~y).sum()), fn=int((~pred & y).sum()))


def train(x, y, groups, labels):
    p = np.zeros(len(y))
    for fold, (tr, te) in enumerate(GroupKFold(5).split(x, y, groups), 1):
        model = GradientBoostingClassifier(**PARAMS).fit(x[tr], y[tr])
        p[te] = model.predict_proba(x[te])[:, 1]
        print(f"五折验证 {fold}/5，验证窗 {len(te)}，F1={f1_score(y[te],p[te]>=0.5):.4f}", flush=True)
    metrics = scores(y, p)
    gesture = np.isin(labels, ["gesture", "g"])
    metrics["gesture_windows"] = int(gesture.sum())
    metrics["gesture_false_dance"] = int((p[gesture] >= 0.5).sum())
    return GradientBoostingClassifier(**PARAMS).fit(x, y), metrics


def export(clf, version, count):
    prior = clf.init_.class_prior_
    trees = []
    for est in clf.estimators_[:, 0]:
        t = est.tree_
        trees.append(dict(feature=t.feature.tolist(), threshold=t.threshold.tolist(),
                          children_left=t.children_left.tolist(), children_right=t.children_right.tolist(),
                          leaf_value=t.value.ravel().tolist()))
    return dict(version=version, features=NAMES, learning_rate=clf.learning_rate,
                init_logodds=float(np.log(prior[1]/prior[0])), trees=trees,
                train_set=f"gold_review: {count} windows, dance only")


def predict(model, x):
    if model["features"] != NAMES:
        raise ValueError("特征顺序不同")
    raw = np.full(len(x), model["init_logodds"], dtype=float)
    for t in model["trees"]:
        nodes = np.zeros(len(x), dtype=int)
        left, right = np.array(t["children_left"]), np.array(t["children_right"])
        feature, threshold = np.array(t["feature"]), np.array(t["threshold"])
        while True:
            idx = np.flatnonzero(left[nodes] != -1)
            if not len(idx):
                break
            n = nodes[idx]
            nodes[idx] = np.where(x[idx, feature[n]] <= threshold[n], left[n], right[n])
        raw += model["learning_rate"] * np.array(t["leaf_value"])[nodes]
    return 1 / (1 + np.exp(-raw))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, default=Path("_diag/train"))
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    root, out = args.root.resolve(), args.out.resolve()
    out.mkdir(parents=True, exist_ok=False)
    index = root / "audio_probe"
    goldpath = root / "_pose_pilot/gold_review.json"
    gold = read(goldpath)
    frozen = read(index / "freeze_v3_tolabel.json")["windows"]
    holdout = {identity(w["clip"])[0] for w in frozen}
    if len(holdout) != 3 or len(frozen) != 360 or holdout & {identity(c)[0] for c in gold}:
        raise ValueError("冻结集数量不符或主播泄漏")
    poses = read(root / "pose_features_go.json")
    # 同一场次的相邻片和跨场次的重复片不能落在不同折。
    sessions = {c: c.rsplit("_", 1)[0] for c in gold}
    merges = {s:s for s in sessions.values()}
    def group(s):
        while merges[s] != s:
            s = merges[s]
        return s
    def fingerprint(clip):
        return hashlib.sha256(np.asarray(poses[clip]["feats"], dtype="<f8").tobytes()).digest()
    duplicates = {}
    for clip, session in sessions.items():
        old = duplicates.setdefault(fingerprint(clip), session)
        merges[group(session)] = group(old)
    if any(fingerprint(w["clip"]) in duplicates for w in frozen):
        raise ValueError("冻结集包含训练集的重复片")
    rows, groups, labels = [], [], []
    for clip in sorted(gold):
        for sec, label in sorted(gold[clip].items(), key=lambda pair: int(pair[0])):
            if label not in {"dance","gesture","closeup","chat","none","other","g","gift"}:
                raise ValueError("出现未定义的标注类别")
            rows.append(features(poses, clip, int(sec)))
            groups.append(group(sessions[clip]))
            labels.append(label)
    x, labels = np.asarray(rows), np.asarray(labels)
    y = labels == "dance"
    print(f"训练 {len(x)} 窗，正例 {y.sum()}，{len(gold)} 片、{len(set(sessions.values()))} 场、{len(set(groups))} 组", flush=True)
    clf, oof = train(x, y, groups, labels)
    version = "v11-def2-b9-" + datetime.now().strftime("%Y%m%d_%H%M%S")
    model = export(clf, version, len(x))
    p = clf.predict_proba(x)[:, 1]
    error = float(np.abs(predict(model, x)-p).max())
    if error > 1e-9:
        raise ValueError(f"树导出概率偏差 {error}")
    # 固定模型后才开启历史冻结集。保留旧门的 gate_ok，使结果可和 v5/v10 对比。
    ev = read(index / "freeze_v3_eval.json")
    ytest, gate = np.array(ev["y"], dtype=bool), np.array(ev["gate_ok"], dtype=bool)
    xtest = np.array([features(poses, w["clip"], int(w["sec"])) for w in frozen])
    probs = {k: predict(read(root / f"gate_head/gate_head_{k}_trees.json"), xtest)
             for k in ("v5", "v10")}
    if np.max(np.abs(probs["v5"] - ev["p5"])) > 1e-6:
        raise ValueError("冻结集顺序与历史基线不一致")
    probs["v11"] = predict(model, xtest)
    frozen_scores = {k: scores(ytest, p1, gate) for k,p1 in probs.items()}
    rejected = gate & (probs["v5"] >= 0.5) & (probs["v11"] < 0.5)
    lost = int(ytest[rejected].sum())
    new = frozen_scores["v11"]
    passed = new["f1"] > 0.8737 and new["recall"] >= 0.8728 and 3*lost <= int(rejected.sum())
    metadata = dict(version=version, samples=len(x), positives=int(y.sum()), clips=len(gold),
                    sessions=len(set(sessions.values())), groups=len(set(groups)), sklearn=sklearn.__version__, params=PARAMS,
                    gold_sha256=hashlib.sha256(goldpath.read_bytes()).hexdigest(),
                    session_oof=oof, frozen_v3=frozen_scores, new_rejections=int(rejected.sum()),
                    lost_dance=lost, accepted=passed, export_max_prob_error=error)
    write(out / "gate_head_v11_trees.json", model)
    write(out / "gate_head_v11_parity.json", dict(X=x.tolist(), p1=p.tolist()))
    write(out / "metadata_v11.json", metadata)
    print(json.dumps(metadata, ensure_ascii=False, indent=1), flush=True)


if __name__ == "__main__":
    main()
