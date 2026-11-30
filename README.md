# JustNovel

JustNovel 是一个 macOS 桌面应用，用来把公开的网页小说抓取下来，整理成带目录的 EPUB，方便离线阅读。

它用 [Rune](https://github.com/anomalyco/rune) 写成：界面是 Rust 绘制的 GPU 原生 UI；需要站点验证时，窗口里嵌入一个真实的 WKWebView，把 Cookie 交给抓取器使用。

## 功能

- 支持 69 书吧、飘天文学、思兔 sto9 三个站点
- 一个输入框：输入书名回车搜索，粘贴书籍页/目录页/章节页地址回车直接打开。地址属于哪个站点就自动切过去
- 搜索先走普通 HTTP 请求；被 Cloudflare / Turnstile 拦截时才打开浏览器面板，让人工验证一次
- 自动把书页/章节页地址规范化为完整目录页
- 顺序下载章节，遇到限流自动等待重试，被拦截时回退到浏览器会话抓取
- 支持暂停、继续、跳过失败章节、从头重下、停止并保留历史
- 导出 EPUB 3：可选正文字体、首页说明、来源链接和封面（PNG/JPEG/WebP）
- 下载历史：保存已抓取的章节，可随时重新导出，无需再次访问站点
- 下载完成后自动保存到 Downloads；也可以手动导出部分 EPUB
- 下载进度按章节数与时间落盘，意外退出后仍可从历史记录导出已完成部分
- 检查更新：从应用菜单查 GitHub 的最新发布；有新版本时打开下载页

## 开发

需要 Rust 1.99.1（`rust-toolchain.toml` 已固定；Rust 会自动装好）。Rune 目前是 pre-release，`Cargo.toml` 里钉在 `dev` 的一个 rev 上。

```sh
cargo run                       # 启动开发版本
cargo test                      # 解析、抓取、EPUB、历史、状态机与无头 UI 测试
cargo test -- --ignored         # 需要联网的实时站点测试（目录 + 首章，三个站点）
```

无头渲染任意界面状态（不需要窗口，也不需要真的访问站点）：

```sh
cargo run -- --snap /tmp/justnovel.png --scene downloading
```

可用场景：`empty`、`results`、`catalog`、`downloading`、`paused`、`failed`、`finished`、`export`、`history`、`chapters`。

开发时可以直接打开一个地址或跑一次搜索：

```sh
cargo run -- --open "https://www.69shuba.com/book/90028/"
cargo run -- --search "极道天魔"
cargo run -- --open "<目录页地址>" --download 3   # 目录读完后自动下 3 章并暂停
```

### 打包成 .app

```sh
scripts/bundle.sh              # 输出 build/JustNovel.app
open build/JustNovel.app
```

脚本会生成 `Info.plist`、应用图标并做 ad-hoc 签名；发布前仍应使用正式 Developer ID 签名与公证。

## 使用

1. 在左侧栏选站点（69 书吧 / 飘天文学 / 思兔 sto9）。
2. 在顶部搜索框里输入书名回车，或者粘贴书籍页/目录页地址回车。站点要验证时，浏览器面板会自己出现，完成验证即可。
3. 在结果里点一本书，目录会自己读出来。
4. 点工具栏的「开始下载」，可随时暂停、停止或继续。
5. 下载完成后自动保存到 Downloads；也可以随时「导出当前内容」生成部分 EPUB。

弹窗打开时按 `Esc` 关闭；侧栏、搜索结果和历史记录行可用 Tab 聚焦、Enter 或空格打开。

## 代码结构

| 文件 | 职责 |
| --- | --- |
| `src/main.rs` | 应用启动、窗口尺寸、原生菜单、检查更新 |
| `src/app.rs` | 窗口状态、搜索/目录/下载/导出的动作、后台事件泵、无头场景 |
| `src/model.rs` | 数据模型与 `Phase`：应用唯一的状态真相 |
| `src/session.rs` | `Session`：站点、书、下载、阶段。所有状态迁移都在这里 |
| `src/crawler.rs` | HTTP 抓取、限流重试、编码识别、浏览器回退 |
| `src/adapters.rs` | 三个站点的目录/正文解析 |
| `src/parse.rs` | HTML 清洗与文本规范化，正则预编译 |
| `src/sources.rs` | 站点定义、目录页 URL 规范化、搜索入口 |
| `src/search.rs` | 三个站点的搜索结果解析（含新版卡片布局） |
| `src/direct.rs` | 不带浏览器的搜索请求（69 书吧/思兔用 POST） |
| `src/epub.rs` | EPUB 3 生成 |
| `src/history.rs` | 历史记录：`index.json` + 每本一个文件，兼容旧版格式 |
| `src/panel.rs` | 浏览器面板的 UI 状态与主线程/后台线程桥接 |
| `src/webview.rs` | 嵌入 WKWebView：页面读取、in-page fetch、表单提交、Cookie |
| `src/ui/mod.rs` | 侧栏、浮动工具栏、阅读区、下载日志、状态栏 |
| `src/ui/sheets.rs` | 导出设置、下载历史、已下载章节与确认框 |
| `src/theme.rs` | 颜色与排版 token |
| `src/update.rs` | GitHub 发布检查 |

### 状态机

`Phase` 是唯一真相。`busy()`、`can_pause()`、`can_resume()`、`can_start()`、`can_export()` 全部从它派生，没有任何可独立赋值的布尔。

### 浏览器面板

Rune 没有自己的 WebView。面板是一个原生 WKWebView，作为窗口内容视图的子视图放在 Rune 布局给它的位置上；隐藏时仍然挂载，所以目录和验证页面能在后台继续加载。后台线程通过 `PanelClient` 请 UI 线程读页面、提交表单或拿 Cookie，再带着会话 Cookie 走普通 HTTP 抓取；章节被拦截时优先用页面内 `fetch`（带浏览器指纹），失败才导航页面。Cloudflare 挑战页和 Turnstile 都算需要人工验证，面板会自动来到前面。

## 说明

本工具只用于抓取你有权访问的公开页面，方便个人离线阅读。抓取到的文字版权归原作者与发布站点所有，请勿用于分发或商业用途。
