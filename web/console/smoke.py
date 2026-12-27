"""本地控制台回归与完整交互验收。只读构建产物，HTTP 与 WebSocket 全部在浏览器内拦截。"""
import json
import os
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

from playwright.sync_api import expect, sync_playwright

WEB = Path(__file__).resolve().parent.parent
ORIGIN = "http://uploader.test"
PAGES = [
    "总览",
    "上传队列",
    "上传历史",
    "直播任务",
    "外部引擎",
    "引擎凭证",
    "姿态训练",
    "AI 接口",
    "运行日志",
    "上传与引擎",
]


def write_gallery(shot_path: Path, items: list[tuple[str, str]]):
    gallery = f"""<!doctype html>
<html lang="zh-CN"><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Uploader · Radix UI 精修实拍画廊</title>
<style>
*{{box-sizing:border-box}}body{{background:#f3f5f8;color:#161f33;font:14px/1.5 "MiSans","Microsoft YaHei",sans-serif;margin:0 auto;max-width:1480px;padding:22px clamp(12px,3vw,32px)}}
header,nav,footer{{display:flex;align-items:center;gap:8px;flex-wrap:wrap}}header,footer{{justify-content:space-between}}
h1{{font-size:21px;margin:0 0 3px;letter-spacing:-.015em}}p{{margin:0;color:#66758c;font-size:13px}}
nav{{border:1px solid #e6ebf2;border-radius:14px;background:#fff;padding:5px;gap:3px;margin:16px 0}}
button{{cursor:pointer;color:#4c5a6e;background:none;border:0;font:inherit;font-size:13px;border-radius:9px;padding:7px 12px;white-space:nowrap}}
button:hover{{color:#126ff1;background:#eef5ff}}button[aria-pressed=true]{{background:#126ff1;color:#fff;font-weight:600}}
main{{display:flex;justify-content:center}}main a{{display:block;cursor:zoom-in}}
img{{display:block;max-width:100%;max-height:calc(100dvh - 220px);border-radius:14px;border:1px solid #e6ebf2;box-shadow:0 10px 28px rgb(15 23 42/.10);object-fit:contain}}
footer{{margin-top:12px;color:#66758c;font-size:13px}}
</style></head>
<body><header><div><h1>Uploader 控制台 · Radix UI 精修实拍</h1><p>基于 Codex 原版样式原地升级 · 统一全部弹窗、抽屉、菜单、开关、下拉与 AI 接口页（点击可看原图）</p></div></header>
<nav id="nav"></nav>
<main><a id="link" target="_blank" rel="noopener"><img id="img" alt=""></a></main>
<footer><button id="prev">‹ 上一张</button><span id="cap"></span><button id="next">下一张 ›</button></footer>
<script>
const items={json.dumps(items, ensure_ascii=False)};
let idx=0;const nav=document.getElementById('nav'),img=document.getElementById('img'),link=document.getElementById('link'),cap=document.getElementById('cap');
const btns=items.map(([f,t],i)=>{{const b=document.createElement('button');b.textContent=t;b.onclick=()=>show(i);nav.append(b);return b;}});
function show(i){{idx=(i+items.length)%items.length;btns.forEach((b,j)=>b.setAttribute('aria-pressed',j===idx));img.src=link.href=items[idx][0];img.alt=items[idx][1];cap.textContent=(idx+1)+' / '+items.length+'　'+items[idx][1]+'　·　支持左右方向键';}}
document.getElementById('prev').onclick=()=>show(idx-1);document.getElementById('next').onclick=()=>show(idx+1);
document.onkeydown=e=>{{if(e.key==='ArrowRight')show(idx+1);if(e.key==='ArrowLeft')show(idx-1);}};
show(0);
</script></body></html>"""
    (shot_path / "index.html").write_text(gallery, encoding="utf-8")


def check(browser):
    shot_dir = os.environ.get("SHOT_DIR", "").strip()
    shot_path = Path(shot_dir) if shot_dir else None
    if shot_path:
        shot_path.mkdir(parents=True, exist_ok=True)
    gallery_items: list[tuple[str, str]] = []

    def snap(filename: str, title: str):
        if shot_path:
            page.screenshot(path=shot_path / filename)
            gallery_items.append((filename, title))

    page = browser.new_page(viewport={"width": 1440, "height": 900}, reduced_motion="reduce")
    errors = []
    page.on("pageerror", lambda exc: errors.append(str(exc)))
    ws_clients = []
    page.set_default_timeout(7000)
    fail_read = False
    queries = []

    ai_config = {
        "mcp_enable": True,
        "rest_enable": True,
        "enable_bpublish": False,
        "confirm_ttl_seconds": 180,
        "audit_retention_days": 30,
        "key_count": 2,
        "action_count": 50,
    }
    ai_keys = [
        {
            "id": "key_01",
            "name": "Claude Desktop",
            "key_prefix": "uai_8f91c2…",
            "scope": "operate",
            "require_confirm_for_destructive": True,
            "rate_limit_per_min": 120,
            "enabled": True,
            "created_at": "2026-12-26T10:15:00+08:00",
            "last_used_at": "2026-12-26T20:55:00+08:00",
        },
        {
            "id": "key_02",
            "name": "只读巡检脚本",
            "key_prefix": "uai_3b40e7…",
            "scope": "read",
            "require_confirm_for_destructive": True,
            "rate_limit_per_min": 60,
            "enabled": True,
            "created_at": "2026-12-25T09:00:00+08:00",
            "last_used_at": "2026-12-26T18:30:00+08:00",
        },
    ]
    ai_actions = [
        {
            "name": "system_status",
            "domain": "system",
            "title": "系统运行状态总览",
            "description": "获取上传调度、录制引擎、磁盘与连接状态摘要",
            "scope": "read",
            "risk": "read",
            "input_schema": {"type": "object", "properties": {}},
        },
        {
            "name": "recorder_add_anchor",
            "domain": "recorder",
            "title": "新增内置录制主播",
            "description": "按平台与链接/房间号追加监控并立即探测开播状态",
            "scope": "operate",
            "risk": "write",
            "input_schema": {
                "type": "object",
                "required": ["url"],
                "properties": {"url": {"type": "string"}, "anchor_name": {"type": "string"}},
            },
        },
        {
            "name": "recorder_delete_anchor",
            "domain": "recorder",
            "title": "删除内置录制主播",
            "description": "停止监控并从配置移除指定主播（支持模糊名消歧与二次确认）",
            "scope": "operate",
            "risk": "destructive",
            "input_schema": {
                "type": "object",
                "required": ["anchor"],
                "properties": {"anchor": {"type": "string"}, "confirm_token": {"type": "string"}},
            },
        },
    ]
    ai_audit = {
        "entries": [
            {
                "id": "aud_1",
                "time": "2026-12-26T20:55:12+08:00",
                "source": "mcp",
                "key_id": "key_01",
                "key_name": "Claude Desktop",
                "scope": "operate",
                "action": "recorder_control",
                "ok": True,
                "summary": "已暂停主播「小鹿酱」监控",
                "duration_ms": 14,
                "undoable": True,
            },
            {
                "id": "aud_2",
                "time": "2026-12-26T20:54:01+08:00",
                "source": "mcp",
                "key_id": "key_01",
                "key_name": "Claude Desktop",
                "scope": "operate",
                "action": "recorder_delete_anchor",
                "ok": False,
                "error_code": "CONFIRMATION_REQUIRED",
                "summary": "已生成一次性确认口令，等待 AI 复述确认",
                "duration_ms": 3,
            },
        ],
        "undo_snapshots": [
            {
                "audit_id": "aud_1",
                "time": "2026-12-26T20:55:12+08:00",
                "action": "recorder_control",
                "summary": "修改内置录制名单前快照",
                "kind": "builtin_urls",
            }
        ],
    }

    sample_rooms = [
        {
            "platform": "Douyin",
            "room_id": "9527",
            "anchor_name": "小鹿酱",
            "status": "录制中",
            "is_paused": False,
            "record": True,
            "screenshot": True,
            "shot_interval": 20,
            "quality": "uhd",
            "quality_override": "uhd",
            "duration": 8077,
            "bitrate": "14.5 Mbps",
            "file_size": "2.31 GB",
            "live_title": "晚间随舞直播 · 欢迎点歌",
            "danmaku_count": 1286,
            "update_time": "21:38:10",
        },
        {
            "platform": "Kuaishou",
            "room_id": "akaige",
            "anchor_name": "阿凯哥",
            "status": "录制中",
            "is_paused": False,
            "record": True,
            "screenshot": True,
            "shot_interval": 20,
            "quality": "uhd",
            "duration": 2832,
            "bitrate": "13.5 Mbps",
            "file_size": "842 MB",
            "live_title": "户外夜跑直播",
            "update_time": "21:38:08",
        },
        {
            "platform": "Bilibili",
            "room_id": "23058",
            "anchor_name": "星野",
            "status": "未开播",
            "is_paused": False,
            "record": True,
            "screenshot": True,
            "quality": "hd",
            "file_size": "0 B",
            "update_time": "21:37:55",
        },
        {
            "platform": "Twitch",
            "room_id": "nightowl_live",
            "anchor_name": "nightowl",
            "status": "已暂停",
            "is_paused": True,
            "record": True,
            "screenshot": False,
            "quality": "uhd",
            "file_size": "0 B",
            "update_time": "20:32:00",
        },
    ]

    sample_stats = {
        "total_size": "142.8 GB",
        "total_files": 328,
        "generated_at": "2026-12-26 21:38:00",
        "daily": [
            {"date": "2026-12-21", "bytes": 16_200_000_000, "files": 38},
            {"date": "2026-12-22", "bytes": 24_800_000_000, "files": 52},
            {"date": "2026-12-23", "bytes": 19_400_000_000, "files": 41},
            {"date": "2026-12-24", "bytes": 31_100_000_000, "files": 69},
            {"date": "2026-12-25", "bytes": 28_600_000_000, "files": 64},
            {"date": "2026-12-26", "bytes": 22_700_000_000, "files": 48},
        ],
        "anchors": [
            {"anchor": "小鹿酱", "size": "54.2 GB", "size_bytes": 58_196_000_000, "files": 118},
            {"anchor": "阿凯哥", "size": "41.6 GB", "size_bytes": 44_667_000_000, "files": 92},
            {"anchor": "星野", "size": "28.9 GB", "size_bytes": 31_031_000_000, "files": 67},
            {"anchor": "nightowl", "size": "18.1 GB", "size_bytes": 19_434_000_000, "files": 51},
        ],
    }

    def respond(route):
        req = route.request
        path = urlsplit(req.url).path
        if not req.url.startswith(ORIGIN + "/"):
            return route.abort()
        if path == "/":
            return route.fulfill(path=WEB / "index.html", content_type="text/html; charset=utf-8")
        if path.startswith("/vendor/"):
            asset = (WEB / path[1:]).resolve()
            if (WEB / "vendor") in asset.parents and asset.is_file():
                return route.fulfill(path=asset)
            return route.abort()
        if path == "/api/v1/cookies" and fail_read:
            return route.fulfill(status=500, json={"code": 500})
        if path == "/api/v1/tasks/history":
            query = parse_qs(urlsplit(req.url).query)
            index = int(query["page"][0])
            queries.append(index)
            filtered = bool(query.get("filename"))
            filename = "result.mp4" if filtered else f"page-{index}.mp4"
            data = {
                "items": [{"filename": filename, "status": "success", "size": 64}],
                "total": 1 if filtered else 20,
            }
            return route.fulfill(json={"code": 200, "data": data})
        if path == "/api/v1/ai/config":
            return route.fulfill(json={"code": 200, "data": ai_config})
        if path == "/api/v1/ai/keys" and req.method == "GET":
            return route.fulfill(json={"code": 200, "data": ai_keys})
        if path == "/api/v1/ai/keys" and req.method == "POST":
            new_item = {
                "id": "key_99",
                "name": "测试客户端",
                "key_prefix": "uai_99aa11…",
                "scope": "operate",
                "require_confirm_for_destructive": True,
                "rate_limit_per_min": 120,
                "enabled": True,
                "created_at": "2026-12-26T21:15:00+08:00",
            }
            ai_keys.insert(0, new_item)
            return route.fulfill(
                json={
                    "code": 200,
                    "data": {"key": new_item, "plaintext_key": "uai_99aa11223344556677889900aabbcc"},
                }
            )
        if path.startswith("/api/v1/ai/keys/"):
            return route.fulfill(json={"code": 200, "data": ai_keys[0]})
        if path == "/api/v1/ai/actions":
            return route.fulfill(json={"ok": True, "scope": "admin", "count": len(ai_actions), "actions": ai_actions})
        if path == "/api/v1/ai/audit":
            return route.fulfill(json={"code": 200, "data": ai_audit})
        if path == "/api/v1/builtin_recorder/tasks":
            return route.fulfill(json={"code": 200, "data": sample_rooms})
        if path == "/api/v1/builtin_recorder/stats":
            return route.fulfill(json={"code": 200, "data": sample_stats})
        if path == "/api/v1/builtin_recorder/control":
            return route.fulfill(json={"code": 200, "data": {"ok": True}})
        if path == "/api/v1/recorder/logs":
            return route.fulfill(
                json={
                    "code": 200,
                    "data": "[21:35:01] INFO  recorder engine ready\n[21:36:12] WARN  slow probe response from Douyin 9527 (1.8s)\n[21:37:00] ERROR stream reset by peer, retrying in 5s\n[21:37:06] INFO  reconnected successfully, recording 14.5 Mbps",
                }
            )

        data = {
            "/api/v1/auth/login": {"token": "test-only"},
            "/api/v1/sec/pubkey": {"enabled": False},
            "/api/v1/config": {
                "recorderConfigPath": "/test/config.ini",
                "liveConfigPath": "/app/URL_config.ini",
                "remoteBase": "/home",
                "workers": 4,
                "enableUpload": True,
                "dirs": ["/data/rec"],
            },
            "/api/v1/builtin_recorder/config": {
                "settings": {
                    "quality": "uhd",
                    "segment_time": 60,
                    "screenshot_interval": 20,
                    "save_path": "D:\\LiveRecord",
                    "highlight_enable": True,
                    "highlight_only_upload": False,
                    "highlight_exit_ratio": 0.6,
                    "highlight_min_ac1": 0.45,
                },
                "cookies": {},
                "cookie_health": {},
            },
            "/api/v1/tasks/live": [
                {
                    "id": "1",
                    "filename": "20261226_小鹿酱_原画.mp4",
                    "status": "uploading",
                    "path": "D:\\LiveRecord\\抖音\\2026-12-26",
                    "size": 2480343613,
                    "uploaded": 1537813040,
                    "speed": 12980200,
                },
                {
                    "id": "2",
                    "filename": "clip.mp4",
                    "status": "waiting",
                    "path": "/test",
                    "size": 128,
                    "uploaded": 64,
                },
            ],
            "/api/v1/logs": {"items": [], "total": 0},
            "/api/v1/streamers": [
                {"url": "https://live.douyin.com/9527", "name": "小鹿酱", "active": True},
                {"url": "https://live.kuaishou.com/u/akaige", "name": "阿凯哥", "active": True},
            ],
            "/api/v1/streamers/active": ["小鹿酱"],
            "/api/v1/recorder/status": "running",
        }.get(path, {})
        route.fulfill(json={"code": 200, "data": data})

    def push_ws(ws):
        ws_clients.append(ws)
        ws.send(json.dumps({"type": "systemStatus", "payload": {"running": True, "activeWorkers": 2, "poolWorkers": 4, "freeDiskBytes": 1_288_490_188_800}}))
        ws.send(json.dumps({"type": "queueStatus", "payload": {"uploading": 2, "waiting": 1, "success": 128, "failed": 1, "retrying": 1}}))
        ws.send(json.dumps({"type": "trafficMetrics", "payload": {"speed": 12_980_200, "ffmpegMem": 312 * 1024 * 1024}}))
        ws.send(json.dumps({"type": "builtinTasks", "payload": sample_rooms}))

    page.route_web_socket("**/*", push_ws)
    page.route("**/*", respond)
    page.goto(ORIGIN)
    expect(page.locator(".ux-login")).to_have_css("display", "grid")
    expect(page.locator("#login-user")).to_have_css("border-top-style", "solid")
    expect(page.locator(".login-btn")).to_have_css("display", "inline-flex")
    snap("01-login-light.png", "登录页 · 浅色")

    page.locator("#login-user").fill("test")
    page.locator("#login-password").fill("test")
    page.locator("#login-password").press("Enter")

    def tab(key):
        page.locator(f'.ux-nav [data-tab="{key}"]').click()

    def go(name):
        tab("more")
        expect(page.locator(".ux-tile")).to_have_count(len(PAGES))
        page.get_by_role("button", name=name, exact=True).and_(page.locator(".ux-tile")).click()
        expect(page.locator(".xmod-mask")).to_have_count(0)
        expect(page.locator(".page > section:visible")).to_have_count(1)
        expect(page.locator(".page > section:visible h1").first).to_contain_text(name)

    expect(page.locator(".ux-nav")).to_have_css("display", "flex")
    expect(page.locator(".ux-ov")).to_have_css("display", "grid")
    expect(page.locator(".ux-figures")).to_have_css("display", "grid")
    page.wait_for_timeout(200)
    snap("02-overview-light.png", "总览 · 浅色")

    # 校验全部 10 页在 1440 / 390 / 320 与浅深色下均无横向溢出
    for width in [1440, 390, 320]:
        page.set_viewport_size({"width": width, "height": 850})
        for name in PAGES:
            go(name)
            assert page.locator(".mn").evaluate("el => el.scrollWidth <= el.clientWidth + 1"), (width, name)
        page.locator('.ux-actions [aria-label^="切换到"]').click()

    # 回到 1440 浅色，测试所有精修页面与每一个 Radix 弹窗 / 抽屉 / 菜单
    page.set_viewport_size({"width": 1440, "height": 900})
    # 3 次切主题后当前为 dark，先截深色总览、深色直播任务、深色 AI 接口、390 移动深色
    go("总览")
    page.wait_for_timeout(150)
    snap("03-overview-dark.png", "总览 · 深色")
    go("AI 接口")
    page.wait_for_timeout(150)
    snap("04-ai-dark.png", "AI 接口与密钥 · 深色")
    page.set_viewport_size({"width": 390, "height": 844})
    go("总览")
    page.wait_for_timeout(150)
    snap("05-mobile-dark.png", "手机端 390px · 深色")
    page.set_viewport_size({"width": 1440, "height": 900})
    page.locator('.ux-actions [aria-label^="切换到"]').click()

    # 浅色：总览 Radix DropdownMenu
    go("总览")
    page.locator('.pg-tools .rx-menu-trigger').first.click()
    expect(page.locator(".rx-menu-content")).to_be_visible()
    snap("06-overview-radix-menu.png", "总览 · Radix 下拉菜单")
    page.keyboard.press("Escape")

    # 浅色：直播任务（由真实 WS 推送渲染 4 列卡片）+ Radix DropdownMenu + Side-Sheet 抽屉 + 统计弹窗 + 引擎设置弹窗 + 批量添加弹窗
    go("直播任务")
    expect(page.locator(".studio-library .rec-card")).to_have_count(len(sample_rooms))
    page.wait_for_timeout(120)
    snap("07-recorder-cards-light.png", "直播任务 · 4列卡片")

    # 1) 卡片 Radix DropdownMenu
    page.locator(".studio-library .rec-card .rx-menu-trigger").first.click()
    expect(page.locator(".rx-menu-content")).to_be_visible()
    snap("08-card-radix-menu.png", "直播卡片 · Radix 菜单")
    # 点击「查看详情」打开 Radix Side-Sheet 主播抽屉
    page.locator(".rx-menu-item", has_text="查看详情").click()
    expect(page.locator(".rx-sheet-content")).to_be_visible()
    snap("09-room-drawer-status.png", "主播详情抽屉 · 运行与控制")
    page.locator(".rx-sheet-content").get_by_role("tab", name="单主播策略").click()
    snap("10-room-drawer-policy.png", "主播详情抽屉 · 单主播策略")
    page.keyboard.press("Escape")
    expect(page.locator(".rx-sheet-content")).to_have_count(0)

    # 2) 录制统计 Radix Dialog
    page.get_by_role("button", name="统计").click()
    expect(page.locator(".rx-dialog-content")).to_be_visible()
    expect(page.locator(".rx-stat-strip")).to_contain_text("142.8 GB")
    snap("11-builtin-stats-dialog.png", "录制统计 · Radix Dialog")
    page.keyboard.press("Escape")
    expect(page.locator(".rx-dialog-content")).to_have_count(0)

    # 3) 内置引擎全局设置弹窗（精修版）
    page.get_by_role("button", name="引擎设置").click()
    expect(page.locator(".xmod-card")).to_be_visible()
    snap("12-builtin-settings-modal.png", "内置引擎全局设置弹窗")
    page.keyboard.press("Escape")
    expect(page.locator(".xmod-mask")).to_have_count(0)

    # 4) 批量添加 Radix Dialog
    page.get_by_role("button", name="批量添加").click()
    expect(page.locator(".rx-dialog-content")).to_be_visible()
    snap("13-batch-add-dialog.png", "批量添加 · Radix Dialog")
    page.keyboard.press("Escape")
    expect(page.locator(".rx-dialog-content")).to_have_count(0)

    # 5) 外部引擎容器日志 Radix Dialog
    go("外部引擎")
    page.get_by_role("button", name="容器日志").click()
    expect(page.locator(".rx-dialog-content")).to_be_visible()
    expect(page.locator(".rx-log-term")).to_contain_text("recorder engine ready")
    snap("14-docker-logs-dialog.png", "容器日志 · Radix Dialog")
    page.keyboard.press("Escape")
    expect(page.locator(".rx-dialog-content")).to_have_count(0)

    # 6) AI 接口与密钥 + 创建密钥 Dialog + 吊销 AlertDialog + 动作目录 + 审计
    go("AI 接口")
    page.wait_for_timeout(120)
    snap("15-ai-light.png", "AI 接口与密钥 · 浅色")
    page.get_by_role("button", name="创建密钥").click()
    expect(page.locator(".rx-dialog-content")).to_be_visible()
    snap("16-ai-create-key-dialog.png", "创建密钥 · Radix Dialog")
    page.locator('.rx-dialog-content input[placeholder*="Claude"]').fill("测试客户端")
    page.get_by_role("button", name="立即创建").click()
    expect(page.locator(".ai-secret-banner")).to_contain_text("uai_99aa1122")
    page.locator('button[aria-label="吊销密钥 测试客户端"]').click()
    expect(page.locator(".rx-alert-content")).to_be_visible()
    snap("17-radix-alert-dialog.png", "高危确认 · Radix AlertDialog")
    page.locator(".rx-alert-content").get_by_role("button", name="取消").click()
    page.get_by_role("tab", name="动作目录").click()
    expect(page.locator(".ai-actions-tbl")).to_contain_text("recorder_delete_anchor")
    page.get_by_role("button", name="Schema").first.click()
    expect(page.locator(".rx-dialog-content")).to_contain_text("ucli ai run")
    page.keyboard.press("Escape")
    page.get_by_role("tab", name="审计与撤销").click()
    expect(page.locator(".ai-audit-list")).to_contain_text("recorder_control")

    # 7) 队列与详情弹窗
    tab("live")
    search = page.get_by_label("筛选文件名或路径")
    search.fill("not-found")
    tab("overview")
    page.locator(".ux-upload .linkish").first.click()
    expect(search).to_have_value("")
    tab("overview")
    page.locator(".ux-file").first.click()
    expect(page.locator(".tr-detail")).to_contain_text("20261226_小鹿酱_原画.mp4")
    page.keyboard.press("Escape")
    expect(page.locator(".tr-detail")).to_be_hidden()

    # 8) 分页检索回第一页
    tab("history")
    page.locator('.transfer-page:visible [title="下一页"]').click()
    expect(page.locator(".tr-history")).to_contain_text("page-2.mp4")
    queries.clear()
    term = page.get_by_label("搜索文件名", exact=True)
    term.fill("result")
    term.press("Enter")
    expect(page.locator(".tr-history")).to_contain_text("result.mp4")
    assert queries == [1], queries

    # 9) 引擎凭证故障降级 & 恢复
    go("引擎凭证")
    save = page.locator(".ext-edit button.primary")
    refresh = page.locator(".ext-edit .ext-link")
    expect(save).to_be_enabled()
    fail_read = True
    refresh.click()
    expect(page.locator(".ext-edit [role=alert]")).to_be_visible()
    expect(save).to_be_disabled()
    expect(page.locator(".ext-edit fieldset input")).to_be_disabled()
    fail_read = False
    refresh.click()
    expect(save).to_be_enabled()

    # 10) cmdk + Radix Dialog 命令面板
    page.keyboard.press("Control+k")
    expect(page.locator(".rx-cmdk-dialog")).to_be_visible()
    snap("18-cmdk-dialog.png", "全局命令面板 · cmdk")
    page.locator(".cmdk-input").fill("运行日志")
    page.keyboard.press("Enter")
    expect(page.locator("#log-heading")).to_be_visible()

    # 退出登录
    tab("more")
    page.locator(".ux-user-row button").click()
    expect(page.locator("#login-password")).to_have_value("")
    page.close()
    assert not errors, errors

    if shot_path and gallery_items:
        write_gallery(shot_path, gallery_items)


if __name__ == "__main__":
    with sync_playwright() as pw:
        chromium = pw.chromium.launch()
        try:
            check(chromium)
            print("Uploader console full Radix UI smoke test passed (10 pages + all dialogs/drawer/menus)")
        finally:
            chromium.close()
