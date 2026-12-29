"""全量 20,675 窗 · 17 点归一化动力学舞蹈分类器训练与导出脚本。

特点：
- 与 Go 端 internal/pose/head_eval.go (HeadFeatures / HeadContext12 / HeadKpt12Features)
  逐维对齐（经 TestHeadKpt12PythonParity 1e-9 校验）；
- 内置冻结集 v3 三主播隔离断言，只写新建输出目录，不覆盖旧模型；
- 输出纯 Go HeadModel 兼容树 JSON（12d 纯动力学 / 30d 18+12 / 42d 全融合）及对账文件。
"""
import argparse
import hashlib
import json
import math
import pathlib
import re
import time
from datetime import datetime

import numpy as np
import sklearn
from sklearn.ensemble import GradientBoostingClassifier
from sklearn.metrics import f1_score, precision_score, recall_score, roc_auc_score
from sklearn.model_selection import GroupKFold

K_LSHO, K_RSHO, K_LELB, K_RELB = 5, 6, 7, 8
K_LWRI, K_RWRI, K_LHIP, K_RHIP = 9, 10, 11, 12
K_LKNEE, K_RKNEE, K_LANK, K_RANK = 13, 14, 15, 16

HEAD18_NAMES = [
    "det_rate", "vis_mean", "face_mean", "ext_mean", "aspect_mean",
    "vis_std", "vis_min", "vis_max", "face_std", "face_min", "face_max",
    "ext_std", "ext_min", "ext_max", "aspect_std", "aspect_min", "aspect_max", "has_det",
]
CTX12_NAMES = [
    "prev_det_rate", "prev_vis_mean", "prev_face_mean", "prev_ext_mean", "prev_aspect_mean", "prev_has_det",
    "next_det_rate", "next_vis_mean", "next_face_mean", "next_ext_mean", "next_aspect_mean", "next_has_det",
]
KPT12_NAMES = [
    "kpt_wri_rel_spd_mean", "kpt_elb_rel_spd_mean", "kpt_hip_std_y", "kpt_sho_std_y",
    "kpt_torso_len_cv", "kpt_hip_spd_mean", "kpt_knee_rel_spd_mean", "kpt_hip_std_x",
    "kpt_sho_rot_spd", "kpt_sho_w_over_torso", "kpt_leg_vis", "kpt_lower_vs_upper_ratio",
]

PARAMS = dict(
    random_state=42,
    n_estimators=200,
    learning_rate=0.04,
    max_depth=4,
    min_samples_leaf=50,
    subsample=0.8,
)
PARAMS_KPT12 = dict(
    random_state=42,
    n_estimators=180,
    learning_rate=0.04,
    max_depth=3,
    min_samples_leaf=50,
    subsample=0.8,
)


def read_json(path: pathlib.Path):
    return json.loads(path.read_text(encoding="utf-8-sig"))


def write_new(path: pathlib.Path, data):
    with path.open("x", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False, allow_nan=False, indent=1)


def streamer_of(clip: str) -> str:
    m = re.fullmatch(r"(.+)_(\d{4}-\d\d-\d\d_\d\d-\d\d-\d\d)_\d+", clip)
    if not m:
        raise ValueError(f"片名无法解析主播: {clip}")
    return m.group(1)


def features_18d(poses: dict, clip: str, sec: int) -> np.ndarray:
    entry = poses[clip]
    if entry.get("fps", 1) != 1 or sec < 0 or sec >= len(entry["feats"]):
        raise ValueError(f"时间轴或帧率异常: {clip}@{sec}")
    win = np.asarray(entry["feats"][sec:sec + 8], dtype=float)
    hit = win[win[:, 4] == 1, :4]
    if not len(hit):
        return np.zeros(18, dtype=float)
    stats = np.stack([hit.std(0), hit.min(0), hit.max(0)], axis=1)
    return np.r_[len(hit) / len(win), hit.mean(0), stats.ravel(), 1.0]


def features_ctx12(poses: dict, clip: str, sec: int) -> np.ndarray:
    F = poses[clip]["feats"]
    L = len(F)

    def brief(s: int) -> np.ndarray:
        if s < 0 or s >= L:
            return np.zeros(6, dtype=float)
        w = np.asarray(F[s:s + 8], dtype=float)
        h = w[w[:, 4] == 1, :4]
        if not len(h):
            return np.zeros(6, dtype=float)
        return np.array([len(h) / len(w), h[:, 0].mean(), h[:, 1].mean(), h[:, 2].mean(), h[:, 3].mean(), 1.0])

    return np.r_[brief(sec - 8), brief(sec + 8)]


def features_kpt12(sec_to_kpt: dict, sec: int, n_sec: int = 8) -> np.ndarray:
    """与 Go internal/pose.HeadKpt12Features 逐字对齐的 12 维躯干归一化动力学特征。"""
    vf = []
    leg_v = []
    for s in range(sec, sec + n_sec):
        kp = sec_to_kpt.get(s)
        if kp is None:
            continue
        c = kp[:, 2]
        if float(c.max()) < 0.25:
            continue
        leg_v.append(float((c[[K_LKNEE, K_RKNEE, K_LANK, K_RANK]] >= 0.3).mean()))
        if c[K_LSHO] >= 0.3 and c[K_RSHO] >= 0.3 and c[K_LHIP] >= 0.3 and c[K_RHIP] >= 0.3:
            msx = 0.5 * (float(kp[K_LSHO, 0]) + float(kp[K_RSHO, 0]))
            msy = 0.5 * (float(kp[K_LSHO, 1]) + float(kp[K_RSHO, 1]))
            mhx = 0.5 * (float(kp[K_LHIP, 0]) + float(kp[K_RHIP, 0]))
            mhy = 0.5 * (float(kp[K_LHIP, 1]) + float(kp[K_RHIP, 1]))
            tlen = math.hypot(msx - mhx, msy - mhy)
            if tlen >= 5.0:
                vf.append((s, kp, msx, msy, mhx, mhy, tlen))

    m = lambda a: float(np.mean(a)) if a else 0.0
    sd = lambda a: float(np.std(a)) if a else 0.0

    if not vf:
        out = np.zeros(12, dtype=float)
        out[10] = m(leg_v)
        return out

    hip_xs, hip_ys, sho_ys, tlens, sw_ratios = [], [], [], [], []
    for _, kp, _, msy, mhx, mhy, t in vf:
        tlens.append(t)
        hip_xs.append(mhx / t)
        hip_ys.append(mhy / t)
        sho_ys.append(msy / t)
        sw = math.hypot(float(kp[K_RSHO, 0] - kp[K_LSHO, 0]), float(kp[K_RSHO, 1] - kp[K_LSHO, 1]))
        sw_ratios.append(sw / t)

    hip_s, wri_s, elb_s, kn_s, ank_s, srot_s = [], [], [], [], [], []
    for i in range(1, len(vf)):
        s0, k0, msx0, msy0, mhx0, mhy0, t0 = vf[i - 1]
        s1, k1, msx1, msy1, mhx1, mhy1, t1 = vf[i]
        dt = s1 - s0
        if dt <= 0 or dt > 3:
            continue
        t = 0.5 * (t0 + t1)
        hip_s.append(math.hypot(mhx1 - mhx0, mhy1 - mhy0) / (t * dt))
        r0 = math.atan2(float(k0[K_RSHO, 1] - k0[K_LSHO, 1]), float(k0[K_RSHO, 0] - k0[K_LSHO, 0]))
        r1 = math.atan2(float(k1[K_RSHO, 1] - k1[K_LSHO, 1]), float(k1[K_RSHO, 0] - k1[K_LSHO, 0]))
        dr = abs(r1 - r0)
        if dr > math.pi:
            dr = 2 * math.pi - dr
        srot_s.append(dr / dt)

        def rel(idxs, rx0, ry0, rx1, ry1):
            vals = []
            for idx in idxs:
                if k0[idx, 2] >= 0.3 and k1[idx, 2] >= 0.3:
                    dx = (float(k1[idx, 0]) - rx1) / t1 - (float(k0[idx, 0]) - rx0) / t0
                    dy = (float(k1[idx, 1]) - ry1) / t1 - (float(k0[idx, 1]) - ry0) / t0
                    vals.append(math.hypot(dx, dy) / dt)
            return sum(vals) / len(vals) if vals else None

        for dst, idxs, rx0, ry0, rx1, ry1 in [
            (wri_s, (K_LWRI, K_RWRI), msx0, msy0, msx1, msy1),
            (elb_s, (K_LELB, K_RELB), msx0, msy0, msx1, msy1),
            (kn_s, (K_LKNEE, K_RKNEE), mhx0, mhy0, mhx1, mhy1),
            (ank_s, (K_LANK, K_RANK), mhx0, mhy0, mhx1, mhy1),
        ]:
            v = rel(idxs, rx0, ry0, rx1, ry1)
            if v is not None:
                dst.append(v)

    hm, wm, em, km, am = m(hip_s), m(wri_s), m(elb_s), m(kn_s), m(ank_s)
    return np.array([
        wm, em, sd(hip_ys), sd(sho_ys),
        sd(tlens) / (m(tlens) + 1e-6), hm, km, sd(hip_xs),
        m(srot_s), m(sw_ratios), m(leg_v),
        (hm + km + am) / (wm + em + 0.05),
    ], dtype=float)


def export_trees(clf, version: str, feat_names: list[str], train_set: str) -> dict:
    prior = clf.init_.class_prior_
    trees = []
    for est in clf.estimators_[:, 0]:
        t = est.tree_
        trees.append(dict(
            feature=t.feature.tolist(),
            threshold=t.threshold.tolist(),
            children_left=t.children_left.tolist(),
            children_right=t.children_right.tolist(),
            leaf_value=t.value.ravel().tolist(),
        ))
    return dict(
        version=version,
        features=feat_names,
        learning_rate=clf.learning_rate,
        init_logodds=float(np.log(prior[1] / prior[0])),
        trees=trees,
        train_set=train_set,
    )


def predict_trees(model: dict, x: np.ndarray) -> np.ndarray:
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
    return 1.0 / (1.0 + np.exp(-raw))


def eval_probs(y: np.ndarray, p: np.ndarray, labels: np.ndarray) -> dict:
    pred = p >= 0.5
    dg = np.isin(labels, ["dance", "gesture", "g"])
    gest = np.isin(labels, ["gesture", "g"])
    return dict(
        t1_auc=float(roc_auc_score(y, p)),
        t2_dg_auc=float(roc_auc_score(y[dg], p[dg])),
        f1_50=float(f1_score(y, pred)),
        precision_50=float(precision_score(y, pred)),
        recall_50=float(recall_score(y, pred)),
        tp=int((pred & y).sum()),
        fp=int((pred & ~y).sum()),
        fn=int((~pred & y).sum()),
        gesture_windows=int(gest.sum()),
        gesture_fp_50=int((p[gest] >= 0.5).sum()),
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=pathlib.Path, default=pathlib.Path("_diag/train"))
    parser.add_argument("--kpt-cache", type=pathlib.Path, default=pathlib.Path("_diag/train/_kpt17_cache"))
    parser.add_argument("--out", type=pathlib.Path, required=True)
    args = parser.parse_args()

    root, cache_dir, out = args.root.resolve(), args.kpt_cache.resolve(), args.out.resolve()
    out.mkdir(parents=True, exist_ok=False)

    t0 = time.perf_counter()
    goldpath = root / "_pose_pilot/gold_review.json"
    gold = read_json(goldpath)
    frozen = read_json(root / "audio_probe/freeze_v3_tolabel.json")["windows"]
    holdout = {streamer_of(w["clip"]) for w in frozen}
    if len(holdout) != 3 or holdout & {streamer_of(c) for c in gold}:
        raise ValueError("冻结集 v3 主播泄漏或数量不符")
    poses = read_json(root / "pose_features_go.json")

    kpt_cache = {}
    missing_clips = []
    for clip in sorted(gold):
        cp = cache_dir / f"{clip}.npz"
        if not cp.is_file():
            missing_clips.append(clip)
            continue
        with np.load(cp) as data:
            secs = data["secs"].tolist()
            kpts = data["kpts"].astype(np.float32)
            kpt_cache[clip] = {s: kpts[i] for i, s in enumerate(secs)}
    if missing_clips:
        raise RuntimeError(f"缺少 {len(missing_clips)} 个片段的 17 点缓存（首个: {missing_clips[0]}）")

    X18, Xctx, Xk12, ys, streamers, labels = [], [], [], [], [], []
    for clip in sorted(gold):
        st = streamer_of(clip)
        smap = kpt_cache[clip]
        for sec_s, lbl in sorted(gold[clip].items(), key=lambda kv: int(kv[0])):
            sec = int(sec_s)
            f18 = features_18d(poses, clip, sec)
            fc = features_ctx12(poses, clip, sec)
            fk = features_kpt12(smap, sec)
            X18.append(f18)
            Xctx.append(np.r_[f18, fc])
            Xk12.append(fk)
            ys.append(lbl == "dance")
            streamers.append(st)
            labels.append(lbl)

    X18 = np.asarray(X18)
    Xctx = np.asarray(Xctx)
    Xk12 = np.asarray(Xk12)
    X30k = np.hstack([X18, Xk12])
    X42k = np.hstack([Xctx, Xk12])
    y = np.asarray(ys, dtype=bool)
    g = np.asarray(streamers)
    rl = np.asarray(labels)
    uniq_s = sorted(set(streamers))
    print(
        f"Loaded ALL {len(y)} windows ({int(y.sum())} dance, {len(gold)} clips, {len(uniq_s)} streamers) in {time.perf_counter()-t0:.1f}s",
        flush=True,
    )

    # Deterministic 11-unseen-streamer OOS holdout (~20% of 55 streamers)
    ordered_s = sorted(uniq_s, key=lambda s: hashlib.sha256(("v12-full-oos-" + s).encode("utf-8")).hexdigest())
    oos_set = set(ordered_s[:11])
    oos_mask = np.array([s in oos_set for s in streamers])
    tr_mask = ~oos_mask

    arms = [
        ("18d_bal", X18, HEAD18_NAMES, PARAMS, False),
        ("ctx30_bal", Xctx, HEAD18_NAMES + CTX12_NAMES, PARAMS, False),
        ("kpt12_full", Xk12, KPT12_NAMES, PARAMS_KPT12, True),
        ("kpt30_full", X30k, HEAD18_NAMES + KPT12_NAMES, PARAMS, True),
        ("kpt42_full", X42k, HEAD18_NAMES + CTX12_NAMES + KPT12_NAMES, PARAMS, True),
    ]

    cv_results, oos_results, exports = {}, {}, {}
    print("\n=== 1) 55-Streamer 5-Fold GroupKFold CV (ALL 20,675 windows) ===", flush=True)
    for tag, X, fnames, kw, do_export in arms:
        t1 = time.perf_counter()
        p_cv = np.zeros(len(y))
        for tr, te in GroupKFold(5).split(X, y, g):
            sw = np.where(y[tr], (len(y[tr]) - y[tr].sum()) / y[tr].sum(), 1.0)
            clf = GradientBoostingClassifier(**kw).fit(X[tr], y[tr], sample_weight=sw)
            p_cv[te] = clf.predict_proba(X[te])[:, 1]
        cv_m = eval_probs(y, p_cv, rl)
        cv_results[tag] = cv_m
        print(
            f"  {tag:12s} | T1={cv_m['t1_auc']:.4f} | T2(dg)={cv_m['t2_dg_auc']:.4f} | "
            f"@.50 F1={cv_m['f1_50']:.4f} (P={cv_m['precision_50']:.3f} R={cv_m['recall_50']:.3f} gFP={cv_m['gesture_fp_50']}/{cv_m['gesture_windows']}) [{time.perf_counter()-t1:.1f}s]",
            flush=True,
        )

    print(f"\n=== 2) Strict 11-Unseen-Streamer OOS ({int(oos_mask.sum())} wins, {int(y[oos_mask].sum())} dance) ===", flush=True)
    for tag, X, fnames, kw, do_export in arms:
        sw_tr = np.where(y[tr_mask], (tr_mask.sum() - y[tr_mask].sum()) / y[tr_mask].sum(), 1.0)
        clf_oos = GradientBoostingClassifier(**kw).fit(X[tr_mask], y[tr_mask], sample_weight=sw_tr)
        p_oos = clf_oos.predict_proba(X[oos_mask])[:, 1]
        om = eval_probs(y[oos_mask], p_oos, rl[oos_mask])
        oos_results[tag] = om
        print(
            f"  {tag:12s} | OOS T1={om['t1_auc']:.4f} | OOS T2(dg)={om['t2_dg_auc']:.4f} | "
            f"@.50 F1={om['f1_50']:.4f} (P={om['precision_50']:.3f} R={om['recall_50']:.3f} gFP={om['gesture_fp_50']}/{om['gesture_windows']})",
            flush=True,
        )

    print("\n=== 3) Full-dataset Training & Go Model Export (ALL 20,675 windows) ===", flush=True)
    sw_all = np.where(y, (len(y) - y.sum()) / y.sum(), 1.0)
    rng = np.random.RandomState(42)
    parity_idx = sorted(rng.choice(len(y), size=1000, replace=False).tolist())
    ts = datetime.now().strftime("%Y%m%d_%H%M%S")
    for tag, X, fnames, kw, do_export in arms:
        if not do_export:
            continue
        clf = GradientBoostingClassifier(**kw).fit(X, y, sample_weight=sw_all)
        ver = f"v12-{tag}-{ts}"
        desc = f"gold_review {len(y)} windows ({len(gold)} clips, {len(uniq_s)} streamers), balanced, {tag}"
        model = export_trees(clf, ver, fnames, desc)
        p_tr = clf.predict_proba(X)[:, 1]
        err = float(np.max(np.abs(predict_trees(model, X) - p_tr)))
        if err > 1e-9:
            raise RuntimeError(f"{tag} 导出概率偏差过大: {err}")
        mpath = out / f"gate_head_v12_{tag}_trees.json"
        ppath = out / f"gate_head_v12_{tag}_parity.json"
        write_new(mpath, model)
        write_new(ppath, dict(X=X[parity_idx].tolist(), p1=p_tr[parity_idx].tolist()))
        exports[tag] = dict(version=ver, model_file=mpath.name, parity_file=ppath.name,
                            features_dim=len(fnames), export_max_prob_error=err)
        print(f"  Exported {mpath.name} ({mpath.stat().st_size//1024} KB) | max_err={err:.2e}", flush=True)

    meta = dict(
        generated_at=datetime.now().isoformat(timespec="seconds"),
        samples=int(len(y)),
        positives=int(y.sum()),
        clips=len(gold),
        streamers=len(uniq_s),
        sklearn=sklearn.__version__,
        gold_sha256=hashlib.sha256(goldpath.read_bytes()).hexdigest(),
        oos_streamers=sorted(oos_set),
        streamer_5f_cv=cv_results,
        oos_11streamers=oos_results,
        exports=exports,
    )
    write_new(out / "metadata_v12_full.json", meta)
    print(f"\nDONE -> {out}", flush=True)


if __name__ == "__main__":
    main()
