# Shuku Kindle Paperwhite 1 原生客户端

专为 **Kindle Paperwhite 1（5th Gen / 5.6.1.1，i.MX508，Linux 2.6.31，256MB RAM）** 打造的极简原生书库客户端：

- **纯 Go 静态编译（Go 1.17.13，`CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7`）**：零外部依赖，兼容 Kindle 2.6.31 老内核，内置现代 TLS 支持 Tailscale HTTPS。
- **墨水屏直驱**：直接映射 `/dev/fb0` 并调用 i.MX508 EPDC `MXCFB_SEND_UPDATE` 硬件局部/全局刷新，自动处理 8-bit 灰度极性；直接读取 `/dev/input/event*` 触摸屏手势（点击 / 左右滑动）。
- **全格式支持**：
  - **EPUB / TXT / MOBI / AZW3 / FB2**：直连书库 `/api/books/{id}/chapters` 正文接口，高清中文字体排版、字号调节、目录跳转、本地离线缓存。
  - **PDF**：直连书库 16 级灰度墨水屏渲染接口 `/api/files/{fid}/pdf/page/{n}?w=758&g=1`。
  - **漫画（CBZ/CBR/ZIP/RAR）**：直连书库 `/api/files/{fid}/pages/{n}?w=758`。
- **多端同步**：支持 8 位配对码一键配对、内网 / Tailscale 自动切换，阅读进度与时长和手机、网页、手表双向同步。
- **独占模式（Kiosk）**：启动时自动暂停亚马逊原生 Java 框架释放内存，退出后自动恢复；支持通过 KUAL 一键开启/关闭开机自动进入书库。

## 编译

必须使用 **Go 1.17.x**（Go 1.18+ 要求 Linux 内核 >= 2.6.32，KPW1 为 2.6.31）：

```powershell
$env:CGO_ENABLED="0"
$env:GOOS="linux"
$env:GOARCH="arm"
$env:GOARM="7"
go build -ldflags="-s -w" -o package\extensions\shuku\bin\shuku-kindle .
```

## 安装到已越狱的 Kindle

1. 将 `package/extensions/shuku` 复制到 Kindle 根目录的 `extensions/shuku`。
2. 在 Kindle 打开 **KUAL → 书库 Shuku → 启动书库 (独占模式)**。
3. 首次打开会显示 8 位配对码输入界面，在书库网页「设置 → 设备 → 添加设备」生成配对码输入即可（或直接编辑 Kindle 中的 `/mnt/us/shuku/config.json`）。
