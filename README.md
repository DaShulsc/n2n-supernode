<p align="center">
  <img src="docs/logo.svg" width="124" height="124" alt="N2N 超级节点 Logo" />
</p>

<h1 align="center">🚀 N2N 超级节点</h1>

<p align="center">
  专为 Windows 10 / 11 打造的轻量、高稳定 <strong>双内核（n2n v3.1.1 / n2n6）</strong> Supernode 桌面管理工具<br/>
  制作人：<strong>M_DaShu</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Version-v2.1.0-5B8CFF?style=flat-square" alt="Version" />
  <img src="https://img.shields.io/badge/Platform-Windows%2010%2F11%20x64-0078D6?style=flat-square" alt="Platform" />
  <img src="https://img.shields.io/badge/Dual%20Core-n2n%20v3.1.1%20%7C%20n2n6-10B981?style=flat-square" alt="Dual Core" />
  <img src="https://img.shields.io/badge/Built%20With-Go%20%2B%20Wails%20%2B%20Svelte-8B5CF6?style=flat-square" alt="Stack" />
  <img src="https://img.shields.io/badge/License-MIT-F59E0B?style=flat-square" alt="License" />
</p>

---

## 🖼️ 界面预览

<p align="center">
  <img src="docs/preview.png" width="900" alt="N2N 超级节点界面预览" />
</p>

> ✨ 支持 **深色 / 浅色** 双主题自动记忆，以及顶部一键切换 **星河蓝紫（n2n v3）↔ 极光青翠（n2n6）** 双核动效过渡。

---

## 📖 软件简介

**N2N 超级节点** 是基于 **Go + Wails v2 + Svelte 5** 打造的 Windows 桌面端 `supernode` 管理工具，内置双静态编译核心，兼顾 **官方全平台兼容** 与 **IPv4/IPv6 双栈增强**：

- 🔵 **标准核心（ntop/n2n v3.1.1）**：官方稳定版源码静态编译，已合入 **CVE-2026-136404** 高危缓冲区溢出修复补丁（`854fbbe`），兼容所有官方 n2n 3.x 客户端（Windows / Linux / Android Hin2n / OpenWrt）。
- 🟢 **增强核心（lucktu/n2n6 v2.3_7.8）**：支持 **IPv4 / IPv6 双栈**、STUN/NAT 类型探测、WebSocket 穿透、节点实时速率与 24h/30d 流量统计、客户端接入令牌与兄弟节点互备（需搭配 `n2n6` 客户端）。

---

## ✨ 核心特性

### ⚡ 1. 双内核无缝热切换（零残留保障）
- **顶部居中弹性胶囊切换器**：任意页面一键切换 `n2n v3` 与 `n2n6`，伴随径向光波涟漪与全局 Mica 氛围光色彩渐变。
- **严格串行交接**：运行中切换时自动执行 `停止旧核心 → 等待精确 PID 完全退出 → 轮询确认旧 UDP 端口归零释放 → 启动新核心并绑定 Job Object`，并以居中交接进度卡片平滑过渡，彻底杜绝双进程抢端口。
- **双核独立配置记忆**：两个内核的端口、参数分开保存在 `config.json`，切换互不覆盖。

### 🛡️ 2. 高可靠进程托管（根治重复连接不分配 IP）
- **状态机串行控制**：启停与重启严格按 `stopped → starting → running → stopping` 串行化，操作期间锁定按钮，杜绝并发竞态。
- **自动清理残留与端口独占检测**：启动前自动扫描清理孤儿 `supernode.exe`，并通过 Windows `GetExtendedUdpTable` 校验主端口（及 `n2n6` 的 `port+1` NAT 探测端口）独占。
- **Windows Job Object 内核托管**：子进程绑定 `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`，即使主程序异常退出，系统也会自动强制结束子进程。
- **崩溃自动重启 + 单实例保护**：支持崩溃后自动拉起（1 分钟内最多 3 次防死循环）；重复双击自动唤起已有窗口。

### 🌐 3. 实用网络管理与一键防火墙
- **环境自检与 UAC 一键放行**：平时无需管理员权限运行；检测到缺少规则或路径/端口变更时，点**一键放行**触发单次 UAC 自动配置 Windows 防火墙入站规则（完美兼容中文目录路径，且自动为 `n2n6` 同时放行 `port` 和 `port+1`）。
- **实时监控仪表盘**：
  - `n2n v3`：在线节点、活跃社区、运行时长、60 秒转发/注册包速率曲线、可记忆的 **MAC/IP 防冒用开关（`-M`）**。
  - `n2n6`：在线节点（含 IPv6 统计）、实时字节吞吐（`KB/s`）、24h/30d 累计流量（`GB`）、NAT 类型分布、节点操作系统与客户端版本展示。

### 🧰 4. 托盘、退出控制与低开销日志
- **关闭窗口行为可配置**：支持「每次询问 / 最小化到托盘 / 直接退出」并记住选择。
- **原生系统托盘 + 一键「全部退出」**：无论当前处于何种状态，按序停止服务、等待退出、关闭 Job Object、回收轮询线程、移除托盘并刷新日志后干净退出。
- **异步低性能消耗日志**：有界异步队列（绝不阻塞主流程）+ 独立批量写盘 + 按大小自动轮转清理（默认 10 MB × 7 份，不会无限增长）+ 内存环形缓冲（默认 2000 条）。

### 📦 5. 绿色便携
- 所有配置（原子写入 `config.json`）与日志（`logs/`）均保存在程序同级目录，**直接复制整个文件夹到其他 Win10/11 电脑即可使用**。
- 复用系统自带 WebView2，免打包百兆浏览器内核，主程序体积仅约 **11 MB**，两个核心均为静态编译、零第三方 DLL 依赖。

---

## 📁 绿色版目录结构

```text
N2N超级节点/
├── N2N超级节点.exe              # 主程序
├── bin/
│   ├── n2n-v3/supernode.exe    # 官方 n2n v3.1.1（含 CVE-2026-136404 补丁）
│   └── n2n6/supernode.exe      # lucktu/n2n6 v2.3_7.8（IPv4/IPv6 双栈）
├── config.json                 # 首次运行自动生成，保存双核独立配置
└── logs/
    └── supernode.log           # 首次运行自动生成，自动轮转清理
```

---

## 🚀 快速使用

1. 前往 [Releases](../../releases) 下载最新压缩包（`N2N超级节点-v2.1.0-win64.zip`）并解压到任意目录。
2. 双击运行 `N2N超级节点.exe`。
3. 在顶部选择需要使用的内核（**n2n v3** 或 **n2n6**），按需在 **设置** 中修改端口或参数（自动保存）。
4. 在 **仪表盘 → 环境自检** 点击 **一键放行** 添加 Windows 防火墙入站规则（如在路由器后使用，请在路由器转发对应 UDP 端口）。
5. 点击 **启动服务** 即可接入客户端。

---

## ❓ 常见问题

**Q：两个内核的客户端可以混用吗？**  
A：不可以。`n2n v3` 与 `n2n6` 协议不互通——服务器使用 `n2n v3` 时需搭配官方 3.x 客户端；切到 `n2n6` 时所有客户端需使用 `lucktu/n2n6` 的 `edge`。

**Q：节点列表里的「上次心跳」为什么一直在 0s ~ 20s 之间循环？**  
A：这是正常现象。该值表示距离上次收到心跳包过去了多少秒，客户端默认每 20 秒发一次心跳，循环归零说明连接健康稳定。

**Q：防火墙只需要入站规则吗？**  
A：是的。Windows 防火墙默认放行全部出站流量，仅需放行入站 UDP 端口即可（`n2n6` 会自动同时放行 `port` 和 `port+1`）。

---

## 🛠️ 从源码构建

### 环境要求
- Go 1.22+
- Node.js 20+
- [Wails v2 CLI](https://wails.io/) (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`)
- Windows 10 / 11（已安装 WebView2 Runtime）

### 编译与测试

```powershell
# 1. 运行双核切换与零残留稳定性测试（需在 bin/n2n-v3 与 bin/n2n6 放置对应 supernode.exe）
go test -v ./...

# 2. 编译生产版本
wails build -clean -ldflags "-s -w"
```

---

## 🙏 致谢与协议

- 标准核心基于 [ntop/n2n v3.1.1](https://github.com/ntop/n2n)（GPLv3）并合入安全补丁 [`854fbbe`](https://github.com/ntop/n2n/commit/854fbbe01bbf131bf4cb88f8450d7084267668e1)。
- 增强核心基于 [lucktu/n2n6](https://github.com/lucktu/n2n6)（GPLv3）。
- 本桌面管理工具由 **M_DaShu** 制作，源码采用 **MIT License** 开源。
