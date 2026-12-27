# Uploader 控制台

入口位于 `web/index.html`。Vue 3 负责登录、九个业务页面、表单、请求和 WebSocket 连接。`x-console` 组件把当前视图数据传给 React 19，操作通过 `action` 事件交回 Vue。接入新操作时沿用现有接口和权限判断。

- `src/main.tsx` 管理顶部导航、手机底栏和组件的挂载、卸载。
- `src/traffic.tsx` 按服务器每两秒一次的推送间隔汇总上传速度与录制码率。历史最多保留 15 分钟，断线和未采样的区间留空。
- `src/flow.js` 使用 Three.js 绘制录制、切片、高光、上传四种状态。根据可见性和系统减少动态效果偏好调整动画。无法确认封面来源时显示默认图案。
- `src/mobile-glass.tsx` 仅在手机导航按需加载 Liquid Glass。上游和授权说明见 `src/glass/README.md` 和 `src/glass/LICENSE`。
- `src/console.css` 导入 Tailwind CSS 4、共享组件及录制、传输和设置样式。通过 `@source` 扫描 Vue 模板和 React 入口，工具类使用 `tw:` 前缀。原页面保留全局重置规则。
- `src/components.css` 通过 `@theme inline` 映射深浅色变量，通过 `@layer components` 和 `@apply` 统一按钮、开关、下拉菜单、输入框、卡片、标签、表格页脚和对话框。Vue 保留现有组件行为。页面专用布局、绘图和动效仍有独立的样式与脚本。

## 构建

在仓库根目录执行。此版本已用 Node.js 22 验证。

```sh
cd web/console
npm ci
npm run build
cd ../..
go test -mod=readonly ./web
go build -mod=readonly ./cmd/uploader
```

构建会做 TypeScript 检查，重新生成 `web/vendor/console/` 中的本地依赖、分包与许可，并同步 `web/index.html` 中的入口文件名。源码、锁文件、入口和产物应一起提交。Go 通过 embed 读取资源，直接构建 Go 和运行服务均无需 Node 或外网。

## 浏览器回归

可选测试依赖为 Python 3 和 Playwright 1.48 以上版本。安装过 Chromium 后可离线运行。脚本在内存中处理所有 HTTP 与 WebSocket 请求，覆盖登录、九页导航、移动布局、队列详情、历史搜索重置页码、凭证读取失败和恢复、快捷键与登出。

```sh
python -m pip install "playwright>=1.48"
python -m playwright install chromium
python web/console/smoke.py
```

真实录制、云端写入、外部容器和模型推理需要在单独的测试环境验收。
