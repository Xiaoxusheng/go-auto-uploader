"""本机 Uploader 会话的录制入池、复核和候选训练。只消费独立实例的素材。"""
import argparse
import ctypes
import hashlib
import json
import os
import re
import shutil
import subprocess as sp
import sys
import tempfile
import time
import traceback
from datetime import datetime
from pathlib import Path


def read(path, default=None):
    try:
        return json.loads(path.read_bytes())
    except FileNotFoundError:
        return default


def publish(path, data):
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as stream:
        stream.write(json.dumps(data, ensure_ascii=False, allow_nan=False).encode())
    try:
        os.replace(stream.name, path)
    finally:
        Path(stream.name).unlink(missing_ok=True)


def signature(path):
    st = path.stat()
    return st.st_size, st.st_mtime_ns, st.st_ino


def active_baseline(train, work, fallback):
    """只有独立本机实例跟随网页的热切换，离线评测仍使用显式传入的权重。"""
    if not all(os.environ.get(key) and Path(os.environ[key]).resolve() == path.resolve()
               for key, path in (("POSE_TRAIN_ROOT", train), ("POSE_LEARN_ROOT", work),
                                 ("DOWNLOADS_ROOT", work.parent / "downloads"))):
        return fallback
    cfg = read(work.parent / "config.json")
    builtin = cfg["builtin"]
    model = Path(builtin["highlight_pose_gate"]["head_model"]).resolve(strict=True)
    if (cfg.get("enableUpload") or cfg.get("dirs")
            or Path(builtin["save_path"]).resolve() != work.parent.resolve() / "downloads"
            or not model.is_relative_to(train.resolve() / "gate_head") or not model.is_file()):
        raise ValueError("本机训练实例或模型路径不匹配")
    return model


def safe_child(file, root):
    return file.is_file() and file.resolve() == file.absolute() and file.is_relative_to(root)


def short_recording(file, probe):
    # 碎片必须同时满足不足 20 个视频帧和不足 20 个 1 fps 样本。
    # 先读取时长，长视频不必遍历解码。探测出错、无视频或损坏均保留。
    args = [probe, "-v", "error", "-protocol_whitelist", "file", "-format_whitelist",
            "mpegts", "-select_streams", "v:0", "-of", "json"]
    def inspect(*options):
        p = sp.run([*args, *options, "-i", file], capture_output=True, timeout=30,
                   creationflags=getattr(sp, "CREATE_NO_WINDOW", 0))
        if p.returncode or p.stderr:
            raise ValueError("无法确认视频完整性")
        return json.loads(p.stdout)
    result = inspect("-show_entries", "format=duration")
    if not 0 < float(result["format"]["duration"]) < 19.5:
        return False
    streams = inspect("-show_entries", "stream=nb_read_frames", "-count_frames")["streams"]
    return len(streams) == 1 and 0 < int(streams[0]["nb_read_frames"]) < 20


class Worker:
    def __init__(self, root, train, baseline):
        self.root = root.resolve()
        self.train = train.resolve()
        self.baseline = baseline.resolve()
        self.work = self.root / "learning"
        self.dl = self.root / "downloads"
        self.frames = self.train / "_pose_pilot/frames"
        self.pool = self.train / "_pose_pilot/clips_config.json"
        self.gold = self.train / "_pose_pilot/gold_review.json"
        self.features = self.train / "pose_features_go.json"
        self.work.mkdir(exist_ok=True)
        self.log = self.train / "ingest_local_learning.log"
        self.tool = self.root / "hleval.exe"
        self.ffmpeg = Path(shutil.which("ffmpeg") or "ffmpeg")
        self.repo = Path(__file__).resolve().parents[1]
        self.last_pool = None
        self.known = set()
        self.retry = {}

    def note(self, text, *, audit=False):
        # 实时入池页只读取最新的 ingest 日志，清理审计不能覆盖真实入池状态。
        path = self.work / "cleanup.log" if audit else self.log
        with path.open("a", encoding="utf-8") as f:
            f.write(datetime.now().strftime("%Y-%m-%d %H:%M:%S ") + text + "\n")

    def load_pool(self):
        stamp = signature(self.pool)
        if stamp != self.last_pool:
            self.known = {row["clip"] for row in read(self.pool)}
            self.last_pool = stamp

    def can_remove(self, file, stamp):
        # 不处理导入视频、用户自定义文件、被保护片和已入池片。只清理本地录制器的分片。
        if (file.suffix != ".ts" or not re.fullmatch(r".+_\d{4}-\d\d-\d\d_\d\d-\d\d-\d\d_\d+", file.stem)
                or not (safe_child(file, self.dl) or safe_child(file, self.root / "tail"))
                or file.is_relative_to(self.dl / "imports") or time.time()-file.stat().st_mtime < 180
                or signature(file) != stamp or file.stat().st_nlink != 1):
            return False
        clip = file.stem
        folder = self.frames / clip
        if (folder.exists() or (file.parent / ".keep").exists() or file.with_suffix(".keep").exists()
                or file.with_name(file.name + ".keep").exists()):
            return False
        self.load_pool()
        if clip in self.known or clip in read(self.gold):
            return False
        for name in ("inbox", "history", "reviews"):
            if clip in read(self.work / (name + ".json"), []):
                return False
        for name in ("queue", "auto"):
            if any(x["clip"] == clip for x in read(self.work / (name + ".json"), [])):
                return False
        for name in ("_pose_pilot/freeze_v2.json", "audio_probe/freeze_v3_tolabel.json",
                     "_pose_pilot/pilot_clips.json", "_pose_pilot/gold_labels_all.jsonl",
                     "_pose_pilot/pilot_labels.jsonl"):
            path = self.train / name
            if path.exists():
                raw = path.read_text(encoding="utf-8-sig")
                if clip in raw:
                    return False
                if "\\u" in raw or "\\\\" in raw:
                    rows = raw.splitlines() if path.suffix == ".jsonl" else [raw]
                    if any(clip in json.dumps(json.loads(row), ensure_ascii=False) for row in rows if row.strip()):
                        return False
        return True

    def remove_short(self, file, stamp):
        if not self.can_remove(file, stamp) or not short_recording(file, self.ffmpeg.with_name("ffprobe.exe")):
            return False
        # 逐帧探测期间用户可能刚添加保护标记、复核或替换原片。
        if not self.can_remove(file, stamp) or self.last_pool != signature(self.pool) or signature(file) != stamp:
            return False
        file.unlink()
        self.note(f"已清理不足 20 帧的录制碎片 {file.name}（{stamp[0]} 字节）", audit=True)
        return True

    def run_tool(self, *args):
        with self.log.open("ab", buffering=0) as log:
            sp.run([self.tool, *args], cwd=self.root, stdout=log, stderr=sp.STDOUT,
                   creationflags=sp.CREATE_NO_WINDOW, timeout=3600, check=True)

    def ingest(self, file, stamp, imported):
        if signature(file) != stamp:
            return
        self.note("正在提取姿态并预标 " + file.stem)
        self.run_tool("review-ingest", "-downloads", file, "-stable-age", "0" if imported else "180",
                      "-frames", self.frames, "-config", self.pool, "-pose-out", self.features,
                      "-dll", self.repo / "onnxruntime.dll", "-model", self.repo / "yolov8n-pose.onnx",
                      "-ffmpeg", self.ffmpeg)
        self.load_pool()
        if file.stem not in self.known:
            self.retry[file] = (stamp, time.time()+3600)
            self.note("抽帧不足，未加入训练，已保留原片")

    def discover(self, on_progress=None):
        self.load_pool()
        # 服务升级后先报告接手的 PID。多路录制积压时不必等整批入池才更新网页。
        if on_progress:
            on_progress()
        existing = read(self.work / "inbox.json", [])
        new = set()
        for file in sorted(self.dl.rglob("*")):
            imported = file.parent == self.dl / "imports"
            if (file.suffix.lower() not in ((".mp4", ".ts") if imported else (".ts",))
                    or "高光" in str(file) or not safe_child(file, self.dl)):
                continue
            if file.stem not in self.known:
                stamp = signature(file)
                if not imported and time.time()-file.stat().st_mtime < 180:
                    continue
                prev, later = self.retry.get(file, (None, 0))
                if prev == stamp and later > time.time():
                    continue
                try:
                    if not imported and self.remove_short(file, stamp):
                        continue
                    if shutil.disk_usage(self.root).free < 10 * 1024**3:
                        raise OSError("磁盘可用空间不足 10 GiB")
                    self.ingest(file, stamp, imported)
                    if on_progress:
                        on_progress()
                except (OSError, ValueError, KeyError, sp.SubprocessError) as exc:
                    self.retry[file] = (stamp, time.time()+180)
                    self.note(f"入池未完成，稍后重试 {file.stem}（{type(exc).__name__}）")
                    traceback.print_exc()
            if file.stem in self.known:
                new.add(file.stem)
        extra = sorted(new.difference(existing))
        if extra:
            self.note("新增片段已入池，使用原人工标注更新重定标结果")
            self.run_tool("autogold-sweep", "-gold", self.gold, "-pose", self.features,
                          "-config", self.root/"config.json", "-out", self.train/"autogold_result.json")
            publish(self.work / "inbox.json", existing + extra)
            self.note("本轮入池结束")

    def key(self):
        fingerprint = hashlib.sha256()
        baseline = active_baseline(self.train, self.work, self.baseline)
        for path in (self.work/"inbox.json", self.work/"reviews.json", self.work/"history.json",
                     self.gold, baseline, self.repo/"scripts/learn_pose.py",
                     self.repo/"scripts/train_pose_head.py", self.repo/"scripts/train_pose_kpt17.py",
                     self.train/"audio_probe/freeze_v3_tolabel.json", self.train/"audio_probe/freeze_v3_eval.json"):
            fingerprint.update(path.name.encode())
            if path.exists():
                fingerprint.update(path.read_bytes())
        if self.features.is_file():
            fingerprint.update(str(signature(self.features)).encode())
        return fingerprint.hexdigest()

    def parity(self):
        status = read(self.work/"status.json", {})
        if status.get("state") != "done":
            return
        model = status["model_file"]
        previous = read(self.work/"parity.json", {})
        if previous.get("model_file") == model and previous.get("passed"):
            return
        env = os.environ.copy()
        for k, name in [("HEAD_PARITY_MODEL", model), ("HEAD_PARITY_GOLDEN", status["parity_file"])]:
            path = (self.work / name).resolve(strict=True)
            if not path.is_relative_to(self.work / "candidates"):
                raise ValueError("候选文件必须在独立目录")
            env[k] = str(path)
        r = sp.run([self.root/"build/posecheck.exe", "-test.v", "-test.run", "^TestHeadParitySklearn$"],
                   cwd=self.root, env=env, capture_output=True, timeout=90, creationflags=sp.CREATE_NO_WINDOW)
        passed = r.returncode == 0 and b"--- PASS: TestHeadParitySklearn" in r.stdout
        publish(self.work/"parity.json", dict(model_file=model, passed=passed))
        if not passed:
            raise ValueError("候选未通过 Go 一致性校验")
        print("Go parity passed",model,flush=True)

    def learn(self):
        key = self.key()
        stamp = self.work/"consumed.json"
        if key != read(stamp, {}).get("key") or not (self.work/"status.json").is_file():
            sp.run([sys.executable, "-B", self.repo/"scripts/learn_pose.py", "--root", self.train,
                    "--work", self.work, "--baseline", self.baseline], cwd=self.repo, check=True,
                   timeout=5400, creationflags=sp.CREATE_NO_WINDOW)
            publish(stamp, {"key":key})
        self.parity()

    def watch(self,pid):
        import msvcrt
        from ctypes import wintypes
        kernel = ctypes.WinDLL("kernel32", use_last_error=True)
        kernel.OpenProcess.restype = wintypes.HANDLE
        kernel.WaitForSingleObject.argtypes = [wintypes.HANDLE,wintypes.DWORD]
        kernel.CloseHandle.argtypes = [wintypes.HANDLE]
        proc = kernel.OpenProcess(0x00100000,False,pid)
        if not proc:
            raise OSError("Uploader unavailable")

        def report(state="watching"):
            publish(self.work/"worker.json", {"state":state,"pid":pid,"pool":len(self.known),
                                             "updated_at":datetime.now().isoformat(timespec="seconds")})

        with (self.work/"worker.lock").open("a+b") as lock:
            lock.seek(0)
            msvcrt.locking(lock.fileno(),msvcrt.LK_NBLCK,1)
            try:
                while kernel.WaitForSingleObject(proc,0)==258:
                    pause=5000
                    try:
                        self.discover(report)
                        self.learn()
                        state = "watching"
                    except Exception as exc:
                        traceback.print_exc()
                        state = "retry "+type(exc).__name__
                        pause=60000
                    report(state)
                    if kernel.WaitForSingleObject(proc,pause)!=258:
                        break
            finally:
                kernel.CloseHandle(proc)
                publish(self.work/"worker.json", {"state":"stopped","pid":pid})


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--pid",type=int,required=True)
    parser.add_argument("--baseline",type=Path,required=True)
    args = parser.parse_args()
    worker=Worker(Path.cwd(),Path(os.environ["POSE_TRAIN_ROOT"]),args.baseline)
    if (worker.work!=Path(os.environ["POSE_LEARN_ROOT"]).resolve()
            or worker.dl!=Path(os.environ["DOWNLOADS_ROOT"]).resolve()):
        raise ValueError("训练或下载目录不匹配")
    worker.watch(args.pid)
