"""仅在已启动的独立本机训练实例上检查、切换或回退已验收的姿态模型。"""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path

import requests

from pose_local_worker import publish


class ReleaseError(RuntimeError):
    """错误消息不得包含请求、响应、配置值或凭据。"""


def read(path):
    return json.loads(path.read_bytes())


def validate_report(path, train):
    heads = train.resolve() / "gate_head"
    if not path.is_absolute() or path.resolve(strict=True).parent.parent != heads / "releases":
        raise ReleaseError("只接受本机模型发布目录中的验收报告。")
    report = read(path)
    if report["accepted"] is not True or report["go_parity"] is not True:
        raise ReleaseError("模型验收或 Go 对账未通过。")
    paths = []
    for key in ("previous", "target"):
        spec = report[key]
        model = Path(spec["path"])
        if not model.is_absolute() or not model.resolve(strict=True).is_relative_to(heads):
            raise ReleaseError("模型不在本机训练目录内。")
        raw = model.read_bytes()
        if (hashlib.sha256(raw).hexdigest() != spec["sha256"]
                or not spec["version"] or json.loads(raw)["version"] != spec["version"]):
            raise ReleaseError("模型内容或版本与验收报告不一致。")
        paths.append(model.resolve())
    if paths[0] == paths[1] or paths[1].parent != path.resolve().parent:
        raise ReleaseError("模型发布路径异常。")
    return paths


def gate(cfg):
    return cfg["builtin"]["highlight_pose_gate"]


def call(session, method, endpoint, data=None):
    response = session.request(method, "http://127.0.0.1:8080/api/v1/" + endpoint,
                               json=data, allow_redirects=False, timeout=20)
    if response.status_code != 200:
        raise ReleaseError(f"本机接口 {endpoint} 请求失败，HTTP {response.status_code}。")
    result = response.json()
    if result["code"] != 200:
        raise ReleaseError(f"本机接口 {endpoint} 返回错误。")
    return result.get("data")


def switch(runtime, report, action, session):
    previous, target = validate_report(report, runtime.train)
    config = runtime.root / "config.json"
    cfg = read(config)
    if (cfg.get("enableUpload") is not False or cfg.get("dirs") or cfg.get("enableEncryption")
            or Path(cfg["builtin"]["save_path"]).resolve() != runtime.root / "downloads"
            or gate(cfg).get("enable") is not True or gate(cfg).get("head_filter_enable") is not True):
        raise ReleaseError("仅支持已开启姿态门和分类头、关闭上传的独立本机实例。")
    current = Path(gate(cfg)["head_model"]).resolve(strict=True)
    allowed = {"check": (previous, target), "activate": (previous,), "rollback": (target,)}
    if current not in allowed[action]:
        raise ReleaseError("当前模型与本次操作预期不符，已停止。")

    session.trust_env = False
    pid = runtime.verify_local()
    login = call(session, "POST", "auth/login", {"username": cfg["dashboardUser"],
                                                "password": cfg["dashboardPass"]})
    session.headers["Authorization"] = "Bearer " + login["token"]

    def verify():
        summary = call(session, "GET", "pose_training/summary")
        live = call(session, "GET", "config")
        # GET 仅屏蔽面板账号密码。与启动目录配置逐项核对，避免覆盖其他设置。
        if (summary["gate"]["head_model"] != gate(cfg)["head_model"]
                or live != dict(cfg, dashboardUser="", dashboardPass="")
                or runtime.verify_local() != pid or read(config) != cfg):
            raise ReleaseError("本机进程、配置或姿态门核对失败，请检查实际生效的模型。")
        return live

    body = verify()
    if action != "check":
        current = target if action == "activate" else previous
        gate(body)["head_model"] = str(current)
        call(session, "PUT", "config", body)
        gate(cfg)["head_model"] = str(current)
        verify()
        # 兼容热更新前已启动的旧监视器，其输入摘要只包含启动时的模型。
        stamp = runtime.root / "learning/consumed.json"
        if stamp.is_file():
            publish(stamp, {"key": ""})
    return "target" if current == target else "previous"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("activate", "rollback", "check"))
    parser.add_argument("--local", type=Path, required=True)
    parser.add_argument("--report", type=Path, required=True)
    args = parser.parse_args()
    try:
        local = args.local.resolve(strict=True)
        launcher = (local / "local_runtime.py").resolve(strict=True)
        if local.parent != Path(__file__).resolve().parents[1] / "_diag" or launcher.parent != local:
            raise ReleaseError("请选择仓库 _diag 下的本机训练实例。")
        spec = importlib.util.spec_from_file_location("local_runtime", launcher)
        runtime = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(runtime)
        with requests.Session() as session:
            role = switch(runtime, args.report, args.action, session)
        print(f"{args.action} OK ({role})")
    except ReleaseError as exc:
        parser.exit(1, f"{exc}\n")
    except Exception as exc:
        parser.exit(1, f"本机模型操作未确认完成，请核对配置（{type(exc).__name__}）。\n")


if __name__ == "__main__":
    main()
