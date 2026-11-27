<p align="center">
  <img src="docs/logo.svg" width="128" height="128" alt="N2N 超级节点 Logo" />
</p>

<h1 align="center">N2N 超级节点</h1>

<p align="center">
  专为 Windows 10 / 11 打造的轻量、高稳定 <strong>n2n v3.x Supernode</strong> 桌面管理工具<br/>
  制作人：<strong>M_DaShu</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Platform-Windows%2010%2F11%20x64-0078D6?style=flat-square" alt="Platform" />
  <img src="https://img.shields.io/badge/n2n%20Core-v3.1.1%20Patched-34D399?style=flat-square" alt="Core" />
  <img src="https://img.shields.io/badge/Built%20With-Go%20%2B%20Wails%20%2B%20Svelte-5B8CFF?style=flat-square" alt="Stack" />
</p>

---

## 软件简介

**N2N 超级节点** 是基于 Go + Wails + Svelte 开发的桌面端 `supernode` 管理工具，界面采用 Win11 Fluent 深/浅双主题无边框设计，内核基于官方 **ntop/n2n v3.1.1** 静态编译并合入 **CVE-2026-136404** 高危缓冲区溢出修复补丁（`854fbbe`）。

软件主打**绿色便携、极致稳定、低性能消耗**，重点解决了 Windows 环境下管理 `supernode.exe` 常见的“重复连接不分配 IP / 端口双进程残留 / 退出清理不彻底”等问题。

---

## 核心特性

### 1. 高可靠进程管理（根治重连不分配 IP 问题）
- **严格状态机与操作互斥**：启停 / 重启按 `stopped → starting → running → stopping` 串行化，操作期间自动锁定按钮，杜绝并发竞态。
- **启动前自动清理孤儿进程**：利用 Windows `GetExtendedUdpTable` 与进程快照扫描，在启动前自动清理残留的 `supernode.exe` 并校验 UDP 端口独占，彻底避免 Windows `SO_REUSEADDR` 导致两个进程同时抢占同一端口。
- **Windows Job Object 托管**：子进程绑定 `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`，即使主程序异常崩溃，系统内核也会自动强制回收子进程。
- **优雅退出与超时兜底**：停止服务时优先通过本机管理端口（自动生成随机密码）发送 `stop` 指令，等待进程完全退出，超过 5 秒按精确 PID 强杀。
- **崩溃自动重启**：可选开启，支持频率保护（1 分钟内最多自动拉起 3 次，防止死循环）。
- **单实例运行**：重复双击图标会自动唤起已有窗口，不会多开。

### 2. 实用管理与一键网络配置
- **实时仪表盘**：运行状态、在线节点数、活跃社区数、运行时长、PID、60 秒实时转发/注册包速率曲线。
- **环境自检与一键放行防火墙**：自动检测端口占用、残留进程、Job Object 绑定及 Windows 防火墙状态；平时无需管理员权限，点击**一键放行**时单独触发一次 UAC 自动配置/更新 `netsh` UDP 入站规则。
- **在线节点只读监控**：实时通过官方管理端口读取虚拟 IP、MAC 地址、公网地址、所属社区、协议（UDP/TCP）及最后心跳时间，支持关键字过滤。
- **可记忆的 MAC / IP 防冒用开关（`-M`）**：支持在界面直接切换并持久化保存；当日志检测到 `already in use` 冲突时会在仪表盘给出提示。

### 3. 灵活的窗口行为与「全部退出」
- **关闭窗口行为可配置**：支持「每次询问 / 最小化到托盘 / 直接退出」，并支持“记住我的选择”。
- **原生 Windows 系统托盘**：左键恢复主窗口，右键查看状态、快速启停/重启服务或执行**全部退出**。
- **一键全部退出**：无论当前处于何种状态，按序完成「停止服务 → 等待进程退出 → 关闭 Job Object → 停止轮询线程 → 移除托盘并刷盘日志 → 退出程序」，不留任何残留线程与进程。

### 4. 低性能消耗异步日志系统
- **非阻塞异步队列**：写日志不阻塞主流程，突发极端流量下满载丢弃并计数，绝不卡顿。
- **独立批量写盘与自动轮转**：默认单文件上限 10 MB、最多保留 7 份历史归档，自动清理最旧日志，不会无限占满硬盘。
- **内存环形缓冲 + 200ms 批量推送**：界面只保留最近若干条（默认 2000 条），支持按级别过滤、关键字搜索和一键打开日志目录。

### 5. 绿色便携
- 所有配置（`config.json`，采用临时文件原子替换写入）与日志（`logs/`）均保存在程序同级目录，**直接复制整个文件夹到其他电脑即可使用**。
- 使用 Windows 系统自带的 WebView2 运行环境，无需额外打包百兆浏览器内核，主程序体积仅约 11 MB。

---

## 绿色版目录结构

```text
N2N超级节点/
├── N2N超级节点.exe      # 主程序
├── bin/
│   └── supernode.exe    # n2n v3.1.1 静态编译核心（含 CVE-2026-136404 补丁）
├── config.json          # 首次运行自动生成，保存所有用户设置
└── logs/
    └── supernode.log    # 首次运行自动生成，自动轮转清理
```

---

## 快速使用

1. 前往 [Releases](../../releases) 下载最新压缩包并解压到任意目录。
2. 双击运行 `N2N超级节点.exe`。
3. 如需更改主端口（默认 `UDP 7654`），进入 **设置 → 网络** 修改（自动保存）。
4. 在 **仪表盘 → 环境自检** 中点击 **一键放行** 添加 Windows 防火墙入站规则（如在路由器后使用，请在路由器额外配置 UDP 端口转发）。
5. 点击 **启动服务**，即可让 n2n 3.x 的 `edge` 客户端接入。

---

## 常见问题

**Q：节点列表里的「最后活跃」为什么一直在 0s ~ 20s 之间循环？**  
A：这是正常的。该数值表示**距离上次收到该节点心跳包过去了多少秒**，n2n 3.x 客户端默认每 20 秒发一次心跳，归零说明连接健康稳定。

**Q：客户端异常掉线后立刻重连失败怎么办？**  
A：n2n 3.x 默认开启 MAC/IP 防冒用保护，客户端非正常退出后需等待 1~2 分钟旧记录过期才能重连。如需允许断线立即重连，可在 **设置 → 安全与重连** 中关闭「MAC / IP 防冒用保护」（`-M`）并重启服务。

**Q：支持 n2n v2 客户端吗？**  
A：不支持。n2n v2 与 v3 协议互不兼容，本软件内置 v3.1.1 核心，请搭配 n2n **3.x** 版本的 `edge` 客户端使用。

---

## 从源码构建

### 环境要求
- Go 1.22+
- Node.js 20+
- [Wails v2 CLI](https://wails.io/) (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`)
- Windows 10 / 11（已安装 WebView2 Runtime）

### 编译步骤

```powershell
# 1. 进入项目目录
cd n2n-supernode

# 2. 运行单元测试（需先将 supernode.exe 放入 bin/ 目录）
go test -v ./...

# 3. 编译生产版本
wails build -clean -ldflags "-s -w"
```

编译产物位于 `build/bin/N2N超级节点.exe`，搭配 `bin/supernode.exe` 即可运行。

### 关于 `supernode.exe` 核心
本软件发行包附带的 `bin/supernode.exe` 基于官方 [ntop/n2n v3.1.1](https://github.com/ntop/n2n/releases/tag/3.1.1) 源码，合入官方安全修复补丁 [`854fbbe`](https://github.com/ntop/n2n/commit/854fbbe01bbf131bf4cb88f8450d7084267668e1)（修复 CVE-2026-136404）后通过 MinGW-w64 静态编译而成，不依赖任何第三方 DLL。

---

## 致谢与协议

- 核心程序来自开源项目 [ntop/n2n](https://github.com/ntop/n2n)（GPLv3 License）。
- 本管理工具由 **M_DaShu** 制作。
