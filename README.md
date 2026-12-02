<div align="center">

<img src="docs/logo.svg" width="116" height="116" alt="N2N 超级节点 Logo" />

# 🚀 N2N 超级节点 (N2N Supernode Pro)

**专为 Windows 10 / 11 打造的轻量、高稳定双内核 (`n2n v3.1.1` / `n2n6`) Supernode 桌面服务端管理工具**  
*Crafted by **[M_DaShu](https://github.com/DaShulsc)** · 推荐搭配姐妹项目 **[🌐 N2N 边缘节点客户端 (n2n-edge)](https://github.com/DaShulsc/n2n-edge)** 配套使用*

[![Version](https://img.shields.io/badge/Version-v2.2.1-5B8CFF?style=flat-square)](https://github.com/DaShulsc/n2n-supernode/releases)
[![Companion](https://img.shields.io/badge/配套客户端-N2N_边缘节点_v2.2.0-10B981?style=flat-square)](https://github.com/DaShulsc/n2n-edge)
[![Core v3](https://img.shields.io/badge/Core_A-ntop%2Fn2n_v3.1.1-3B82F6?style=flat-square)](https://github.com/ntop/n2n)
[![Core n2n6](https://img.shields.io/badge/Core_B-lucktu%2Fn2n6_v2.3__7.8-8B5CF6?style=flat-square)](https://github.com/lucktu/n2n6)
[![Platform](https://img.shields.io/badge/Platform-Windows_10%2F11_x64-0078D6?style=flat-square)](#)
[![License](https://img.shields.io/badge/License-MIT-F59E0B?style=flat-square)](LICENSE)

</div>

---

## 🔗 黄金搭档：服务端 + 客户端全套组网生态

| 角色 | 项目名称 | 图标配色 | 适用场景与传送门 |
| :--- | :--- | :--- | :--- |
| 🖥️ **服务端（本项目）** | **N2N 超级节点** `v2.2.1` | 🟪 **皇家靛蓝紫** | 部署于云服务器或公网主机，提供双核房间中枢、NAT 辅助打洞与中转服务<br/>👉 **[DaShulsc/n2n-supernode](https://github.com/DaShulsc/n2n-supernode)** |
| 🌐 **客户端（配套推荐）** | **N2N 边缘节点** `v2.2.0` | 🟩 **极光翡翠青** | 玩家与异地办公电脑使用，自带虚拟网卡傻瓜式安装修复与联机工具箱<br/>👉 **[DaShulsc/n2n-edge](https://github.com/DaShulsc/n2n-edge)** |

---

## 🖼️ 界面预览

<p align="center">
  <img src="docs/preview.png" width="900" alt="N2N 超级节点界面预览" />
</p>

> ✨ 支持 **深色 / 浅色** 双主题自动记忆，以及顶部 60 帧纯 GPU 硬件加速切换 **星河蓝紫 (`n2n v3`) ↔ 极光青翠 (`n2n6`)** 双核动效过渡。

---

## 📖 软件简介

**N2N 超级节点** 是基于 **Go + Wails v2 + Svelte 5** 打造的 Windows 桌面端 `supernode` 服务端管理器，内置双静态编译核心，兼顾 **官方全平台兼容** 与 **IPv4/IPv6 双栈增强**：

- 🔵 **标准核心 (`ntop/n2n v3.1.1`)**：官方稳定版源码静态编译，已合入 **CVE-2026-136404** 缓冲区溢出安全修复补丁 (`854fbbe`)，兼容所有官方 `n2n 3.x` 客户端（Windows / Linux / Android Hin2n / OpenWrt / EasyN2N）。
- 🟢 **增强核心 (`lucktu/n2n6 v2.3_7.8`)**：支持 **IPv4 / IPv6 双栈直连**、双端口 STUN/NAT 类型精准探测、**WebSocket 流量穿透 (`TCP+UDP`)**、实时速率与 `24h/30d` 流量统计、客户端接入令牌 (`-E`) 与兄弟节点互备 (`-b/-B`)。

---

## ✨ v2.2.1 核心特性

### ⚡ 1. 60FPS 双内核无缝热切换（零残留保障）
- **顶部居中弹性胶囊切换器**：任意页面一键切换 `n2n v3` 与 `n2n6`，纯 GPU 硬件加速过渡不掉帧。
- **双模式主端口自动互通**：在一套内核下修改主监听端口，切换至另一内核时自动同步一致，省去重复配置。
- **严格串行交接**：运行中切换时自动执行 `停止旧核心 → 等待精确 PID 完全退出 → 轮询确认旧 UDP 端口归零释放 → 启动新核心并绑定 Job Object`。

### 🛡️ 2. 端口占用「一键清除并启动」 & 进程内核托管
- **⚡ 警告窗一键清除端口占用**：当启动检测到主端口或管理端口（`5644`/`5646`）被旧进程、残留服务或第三方程序抢占时，红色警告窗直接提供 **「⚡ 一键清除占用并启动」** 按钮，客户无需懂命令行即可一键自动清理占用进程并拉起服务（同时智能保护同机运行的 `N2N边缘节点.exe`）。
- **Windows Job Object 内核托管**：子进程绑定 `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`，即使主程序被强制结束，系统内核也会自动回收 `supernode.exe`。
- **崩溃自动重启 + 单实例保护**：支持意外崩溃后自动拉起（1 分钟内最多 3 次防死循环）；重复双击自动唤醒已有窗口。

### 🌐 3. 实时流量大屏 & UDP+TCP 双协议一键防火墙
- **一键放行 UDP + TCP 防火墙**：点击「一键放行」自动为当前服务端口同时注册 **UDP 与 TCP** 入站规则，完美支持客户端开启 `n2n6` 的 **WebSocket 穿透模式 (`-w`)**，并完全兼容中文路径。
- **全方位实时监控仪表盘**：
  - `n2n v3`：在线节点、活跃社区、运行时长、60 秒转发/注册包速率曲线、可记忆的 **MAC/IP 防冒用保护开关 (`-M`)**。
  - `n2n6`：在线节点（含 IPv6 节点统计）、实时字节吞吐 (`KB/s`)、`24h / 30d` 累计流量 (`GB`)、NAT 类型分布、节点操作系统与版本展示。

### 🧰 4. 原生托盘、优雅退出与 100% 绿色便携
- **关闭窗口行为可配置**：支持「每次询问 / 最小化到托盘 / 直接退出」并记住选择。
- **异步低开销日志系统**：有界异步队列 + 批量写盘 + 按大小自动轮转清理（默认 `10 MB × 7 份`）。
- **100% 纯绿色免安装**：所有配置 (`config.json`) 与日志 (`logs/`) 均保存在程序同级目录，复制整个文件夹即可迁移到任意 Win10/11 服务器。

---

## 📁 绿色版目录结构

```text
N2N超级节点/
├── N2N超级节点.exe              # 服务端桌面管理主程序 (v2.2.1)
├── bin/
│   ├── n2n-v3/supernode.exe    # 官方 ntop/n2n v3.1.1（含 CVE-2026-136404 补丁）
│   └── n2n6/supernode.exe      # lucktu/n2n6 v2.3_7.8（IPv4/IPv6 双栈 + WS 穿透）
├── config.json                 # 首次运行自动生成，保存双核配置
└── logs/
    └── supernode.log           # 自动轮转的服务端运行日志
```

---

## 🚀 快速使用

1. 前往 [Releases](https://github.com/DaShulsc/n2n-supernode/releases) 下载最新压缩包 `N2N超级节点-v2.2.1-win64.zip` 并解压到任意目录。
2. 双击运行 **`N2N超级节点.exe`**。
3. 在顶部选择需要开启的内核（**`n2n v3 标准`** 或 **`n2n6 双栈增强`**），按需在 **设置** 中修改端口或接入令牌。
4. 在 **仪表盘 → 环境自检** 点击 **「一键放行」** 自动配置 Windows 防火墙（云服务器请同步在安全组放行对应端口）。
5. 点击 **「启动服务」**，然后打开配套客户端 **[🌐 N2N 边缘节点](https://github.com/DaShulsc/n2n-edge)** 即可一键组网联机！

---

## 🛠️ 从源码构建

```powershell
git clone https://github.com/DaShulsc/n2n-supernode.git
cd n2n-supernode

# 1. 运行双核切换与零残留测试
go test -v ./...
go vet ./...

# 2. 编译生产级可执行程序
wails build -clean -ldflags "-s -w"
```

---

## 🙏 致谢

感谢[小黄鸭](https://bugxia.com/357.html)及核心作者

- 🦆 **小黄鸭 (EasyN2N)**：<https://bugxia.com/357.html>
- ⚡ **n2n v3 官方核心 (ntop/n2n)**：<https://github.com/ntop/n2n>
- 🌐 **n2n6 双栈增强核心 (lucktu/n2n6)**：<https://github.com/lucktu/n2n6>

---

## 📄 开源协议

本桌面管理工具由 **[M_DaShu](https://github.com/DaShulsc)** 设计与制作，采用 [MIT License](LICENSE) 开源；底层核心分别遵循 [ntop/n2n](https://github.com/ntop/n2n) 与 [lucktu/n2n6](https://github.com/lucktu/n2n6) 的 GPL-3.0 协议。
