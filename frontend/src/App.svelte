<script>
  import { onMount, onDestroy, tick } from 'svelte'
  import {
    GetAppInfo,
    GetConfig,
    SaveConfig,
    GetStatus,
    GetMetrics,
    CheckEnv,
    StartService,
    StopService,
    RestartService,
    CleanupOrphans,
    AllowFirewall,
    GetRecentLogs,
    ClearLogs,
    OpenLogDir,
    MinimizeWindow,
    ToggleMaximise,
    RequestClose,
    HideToTray,
    ExitAll,
  } from '../wailsjs/go/main/App.js'
  import { EventsOn } from '../wailsjs/runtime/runtime.js'

  let page = $state('dash')
  let appInfo = $state({ name: 'N2N 超级节点', version: '2.0.0', author: 'M_DaShu', supernode_version: '3.1.1', base_dir: '' })
  let cfg = $state({
    udp_port: 7654,
    management_port: 5644,
    federation: '',
    auto_ip_range: '10.128.255.0-10.255.255.0/24',
    spoof_protection: true,
    auto_start_svc: false,
    auto_restart: true,
    close_action: 'ask',
    theme: 'dark',
    log_level: 'INFO',
    record_raw_log: true,
    verbose: false,
    log_max_size_mb: 10,
    log_max_backups: 7,
    log_ui_buffer: 2000,
  })
  let status = $state({
    state: 'stopped',
    pid: 0,
    uptime_sec: 0,
    udp_port: 7654,
    management_port: 5644,
    spoof_enabled: true,
    job_bound: false,
    version: '3.1.1',
    last_error: '',
    spoof_hint: '',
  })
  let metrics = $state({
    nodes: [],
    node_count: 0,
    comm_count: 0,
    fwd_rate: 0,
    reg_rate: 0,
    total_fwd: 0,
    total_reg: 0,
    errors: 0,
    uptime_sec: 0,
    pid: 0,
    log_dropped: 0,
  })
  let env = $state({
    port_ok: true,
    port_detail: '检测中...',
    orphan_ok: true,
    orphan_detail: '检测中...',
    job_bound: false,
    firewall_ok: false,
    firewall_msg: '检测中...',
    binary_ok: true,
    binary_path: '',
  })

  // Chart history (60 points)
  let fwdHist = $state(Array(60).fill(0))
  let regHist = $state(Array(60).fill(0))

  // Nodes filter
  let nodeQuery = $state('')

  // Logs
  let logs = $state([])
  let logFilter = $state('ALL')
  let logSearch = $state('')
  let logBoxEl = $state(null)
  let autoScroll = $state(true)

  // Settings feedback
  let savedFlag = $state(false)
  let saveTimer = null
  let needRestart = $state(false)
  let saveErr = $state('')
  let fwBusy = $state(false)

  // Modals
  let showCloseModal = $state(false)
  let rememberClose = $state(false)
  let exitStep = $state(-1) // -1 = hidden, 0..5 = exiting

  const exitSteps = [
    '停止 supernode 服务',
    '等待进程完全退出（超时 5 秒强制结束）',
    '关闭 Job Object，清理所有子进程',
    '停止管理端口轮询与后台线程',
    '移除托盘图标，刷新日志并关闭文件',
    '退出程序',
  ]

  const unsubs = []

  function applyTheme(t) {
    document.documentElement.classList.toggle('light', t === 'light')
  }

  async function refreshEnv() {
    try {
      env = await CheckEnv()
    } catch {}
  }

  onMount(async () => {
    try {
      const [info, c, st, m, ec, recent] = await Promise.all([
        GetAppInfo(),
        GetConfig(),
        GetStatus(),
        GetMetrics(),
        CheckEnv(),
        GetRecentLogs(),
      ])
      appInfo = info
      cfg = c
      applyTheme(c.theme)
      status = st
      if (m) metrics = m
      env = ec
      logs = recent || []
    } catch (e) {
      console.error(e)
    }

    unsubs.push(
      EventsOn('service:state', (st) => {
        status = st
        if (st.state === 'running' || st.state === 'stopped') {
          if (st.state === 'running') needRestart = false
          refreshEnv()
        }
      }),
      EventsOn('metrics:update', (snap) => {
        metrics = snap
        fwdHist = [...fwdHist.slice(1), snap.fwd_rate || 0]
        regHist = [...regHist.slice(1), snap.reg_rate || 0]
      }),
      EventsOn('logs:batch', async (batch) => {
        if (!batch || !batch.length) return
        const maxBuf = cfg.log_ui_buffer || 2000
        const seen = new Set(logs.map((x) => x.id))
        const fresh = batch.filter((x) => x && !seen.has(x.id))
        if (!fresh.length) return
        const next = logs.concat(fresh)
        logs = next.length > maxBuf ? next.slice(next.length - maxBuf) : next
        if (page === 'logs' && autoScroll && logBoxEl) {
          await tick()
          if (logBoxEl) logBoxEl.scrollTop = logBoxEl.scrollHeight
        }
      }),
      EventsOn('app:close-requested', () => {
        rememberClose = false
        showCloseModal = true
      }),
      EventsOn('app:exit-step', (step) => {
        showCloseModal = false
        exitStep = step
      })
    )
  })

  onDestroy(() => {
    unsubs.forEach((fn) => fn && fn())
  })

  async function toggleService() {
    if (status.state === 'stopped') {
      try {
        await StartService()
      } catch (e) {
        status = await GetStatus()
      }
    } else if (status.state === 'running') {
      await StopService()
    }
  }

  async function doRestart() {
    needRestart = false
    try {
      await RestartService()
    } catch {
      status = await GetStatus()
    }
  }

  async function persistConfig(restartRequired = false) {
    saveErr = ''
    try {
      const saved = await SaveConfig(cfg)
      cfg = saved
      applyTheme(saved.theme)
      savedFlag = true
      clearTimeout(saveTimer)
      saveTimer = setTimeout(() => (savedFlag = false), 1400)
      if (restartRequired && status.state === 'running') {
        needRestart = true
      }
      refreshEnv()
    } catch (e) {
      saveErr = String(e)
    }
  }

  function updateField(key, val, restartRequired = false) {
    cfg[key] = val
    persistConfig(restartRequired)
  }

  function toggleTheme() {
    updateField('theme', cfg.theme === 'light' ? 'dark' : 'light', false)
  }

  async function handleAllowFirewall() {
    fwBusy = true
    try {
      env = await AllowFirewall()
    } catch {
      await refreshEnv()
    } finally {
      fwBusy = false
    }
  }

  async function handleCleanupOrphans() {
    await CleanupOrphans()
    await refreshEnv()
  }

  async function handleClearLogs() {
    await ClearLogs()
    logs = []
  }

  async function pickClose(action) {
    showCloseModal = false
    if (rememberClose) {
      cfg.close_action = action
      await persistConfig(false)
    }
    if (action === 'tray') {
      await HideToTray()
    } else {
      exitStep = 0
      await ExitAll()
    }
  }

  function fmtUptime(sec) {
    if (!sec || status.state !== 'running') return '--:--:--'
    const h = Math.floor(sec / 3600)
    const m = Math.floor((sec % 3600) / 60)
    const s = Math.floor(sec % 60)
    return [h, m, s].map((x) => String(x).padStart(2, '0')).join(':')
  }

  function fmtCount(n) {
    if (!n) return '0'
    if (n >= 1000000) return (n / 1000000).toFixed(2) + 'M'
    if (n >= 1000) return (n / 1000).toFixed(1) + 'K'
    return String(n)
  }

  function buildLine(arr, maxVal) {
    return arr
      .map((v, i) => `${i === 0 ? 'M' : 'L'}${((i / (arr.length - 1)) * 600).toFixed(1)},${(142 - (v / maxVal) * 126).toFixed(1)}`)
      .join('')
  }

  let chartMax = $derived(Math.max(20, ...fwdHist, ...regHist))
  let fwdLine = $derived(buildLine(fwdHist, chartMax))
  let regLine = $derived(buildLine(regHist, chartMax))

  let filteredNodes = $derived(
    (metrics.nodes || []).filter((n) => {
      if (!nodeQuery.trim()) return true
      const q = nodeQuery.toLowerCase()
      return (
        (n.ip4addr || '').toLowerCase().includes(q) ||
        (n.macaddr || '').toLowerCase().includes(q) ||
        (n.sockaddr || '').toLowerCase().includes(q) ||
        (n.community || '').toLowerCase().includes(q) ||
        (n.desc || '').toLowerCase().includes(q)
      )
    })
  )

  let filteredLogs = $derived(
    logs.filter((x) => {
      if (logFilter !== 'ALL' && x.level !== logFilter) return false
      if (logSearch.trim() && !(x.message || '').toLowerCase().includes(logSearch.toLowerCase())) return false
      return true
    })
  )

  let isBusy = $derived(status.state === 'starting' || status.state === 'stopping')

  const stateMeta = {
    stopped: { title: '服务已停止', side: '已停止', color: 'var(--mute)', btn: '启动服务' },
    starting: { title: '正在启动…', side: '启动中', color: 'var(--warn)', btn: '启动中' },
    running: { title: '服务运行中', side: '运行中', color: 'var(--ok)', btn: '停止服务' },
    stopping: { title: '正在停止…', side: '停止中', color: 'var(--warn)', btn: '停止中' },
  }
  let curMeta = $derived(stateMeta[status.state] || stateMeta.stopped)
</script>

<div class="app-shell">
  <!-- 标题栏 -->
  <header class="titlebar">
    <div class="logo-badge">
      <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2.4">
        <circle cx="12" cy="5" r="2.2" />
        <circle cx="5" cy="19" r="2.2" />
        <circle cx="19" cy="19" r="2.2" />
        <path d="M12 7.2V12M12 12L6.4 17.3M12 12L17.6 17.3" />
      </svg>
    </div>
    <span class="title-text">{appInfo.name}</span>
    <span class="ver-pill">core v{appInfo.supernode_version}</span>
    <span class="mute" style="font-size:11px;margin-left:10px;">制作人：{appInfo.author}</span>
    <div style="flex:1"></div>
    <button class="tb-btn no-drag" onclick={toggleTheme} title="切换深浅主题">
      {#if cfg.theme === 'light'}
        <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
          <circle cx="12" cy="12" r="4" /><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41" />
        </svg>
      {:else}
        <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
          <path d="M21 12.8A9 9 0 1111.2 3a7 7 0 009.8 9.8z" />
        </svg>
      {/if}
    </button>
    <button class="tb-btn no-drag" onclick={() => MinimizeWindow()} title="最小化">
      <svg width="10" height="10"><path d="M0 5h10" stroke="currentColor" /></svg>
    </button>
    <button class="tb-btn no-drag" onclick={() => ToggleMaximise()} title="最大化 / 还原">
      <svg width="10" height="10"><rect x="0.5" y="0.5" width="9" height="9" fill="none" stroke="currentColor" /></svg>
    </button>
    <button class="tb-btn close no-drag" onclick={() => RequestClose()} title="关闭">
      <svg width="10" height="10"><path d="M0 0l10 10M10 0L0 10" stroke="currentColor" /></svg>
    </button>
  </header>

  <div class="body-wrap">
    <!-- 侧边栏 -->
    <aside class="sidebar">
      <button class="nav-btn {page === 'dash' ? 'on' : ''}" onclick={() => (page = 'dash')}>
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
          <rect x="3" y="3" width="7" height="9" rx="1.5" /><rect x="14" y="3" width="7" height="5" rx="1.5" />
          <rect x="14" y="12" width="7" height="9" rx="1.5" /><rect x="3" y="16" width="7" height="5" rx="1.5" />
        </svg>
        仪表盘
      </button>
      <button class="nav-btn {page === 'nodes' ? 'on' : ''}" onclick={() => (page = 'nodes')}>
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
          <rect x="2" y="4" width="20" height="13" rx="2" /><path d="M8 21h8M12 17v4" />
        </svg>
        节点
        <span class="badge">{metrics.node_count}</span>
      </button>
      <button class="nav-btn {page === 'logs' ? 'on' : ''}" onclick={() => { page = 'logs'; requestAnimationFrame(() => { if (logBoxEl) logBoxEl.scrollTop = logBoxEl.scrollHeight }) }}>
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
          <path d="M4 6h16M4 12h16M4 18h10" />
        </svg>
        日志
      </button>
      <button class="nav-btn {page === 'settings' ? 'on' : ''}" onclick={() => (page = 'settings')}>
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
          <circle cx="12" cy="12" r="3" />
          <path d="M19.4 15a1.7 1.7 0 00.3 1.8l.1.1a2 2 0 11-2.8 2.8l-.1-.1a1.7 1.7 0 00-1.8-.3 1.7 1.7 0 00-1 1.5V21a2 2 0 11-4 0v-.1a1.7 1.7 0 00-1.1-1.5 1.7 1.7 0 00-1.8.3l-.1.1a2 2 0 11-2.8-2.8l.1-.1a1.7 1.7 0 00.3-1.8 1.7 1.7 0 00-1.5-1H3a2 2 0 110-4h.1a1.7 1.7 0 001.5-1.1 1.7 1.7 0 00-.3-1.8l-.1-.1a2 2 0 112.8-2.8l.1.1a1.7 1.7 0 001.8.3H9a1.7 1.7 0 001-1.5V3a2 2 0 114 0v.1a1.7 1.7 0 001 1.5 1.7 1.7 0 001.8-.3l.1-.1a2 2 0 112.8 2.8l-.1.1a1.7 1.7 0 00-.3 1.8V9a1.7 1.7 0 001.5 1H21a2 2 0 110 4h-.1a1.7 1.7 0 00-1.5 1z" />
        </svg>
        设置
      </button>

      <div style="flex:1"></div>

      <div class="card" style="padding:12px;">
        <div style="display:flex;align-items:center;gap:8px;font-size:12px;">
          <span class="dot {status.state === 'running' ? 'pulse' : ''}" style="background:{curMeta.color}"></span>
          <span>{curMeta.side}</span>
        </div>
        <div class="mute mono" style="font-size:12px;margin-top:6px;">UDP {cfg.udp_port}</div>
        <button class="btn btn-sm" style="width:100%;margin-top:10px;color:var(--err);" onclick={() => { exitStep = 0; ExitAll() }}>
          全部退出
        </button>
      </div>
      <div class="mute" style="font-size:11px;text-align:center;margin-top:4px;">
        {appInfo.author} 制作 · v{appInfo.version}
      </div>
    </aside>

    <!-- 主内容 -->
    <main class="main-area">
      {#if page === 'dash'}
        <div class="stack fade-in">
          <!-- Hero 状态卡片 -->
          <div class="card" style="padding:18px 20px;display:flex;align-items:center;gap:18px;position:relative;overflow:hidden;">
            <div style="position:absolute;inset:0;pointer-events:none;background:radial-gradient(480px 150px at 0% 0%,rgba(91,140,255,0.12),transparent);"></div>
            <div style="width:52px;height:52px;border-radius:14px;background:var(--hover);display:flex;align-items:center;justify-content:center;position:relative;flex-shrink:0;">
              <span class="dot {status.state === 'running' ? 'pulse' : ''}" style="width:13px;height:13px;background:{curMeta.color}"></span>
            </div>
            <div style="position:relative;min-width:0;">
              <div style="font-size:19px;font-weight:600;">{curMeta.title}</div>
              <div class="mute" style="margin-top:3px;font-size:12.5px;">
                {#if status.state === 'running'}
                  监听 UDP {status.udp_port} · 管理端口 127.0.0.1:{status.management_port} · 防冒用保护{status.spoof_enabled ? '开启' : '关闭'}
                {:else if status.state === 'starting'}
                  清理残留进程 → 检查端口占用 → 启动 supernode.exe
                {:else if status.state === 'stopping'}
                  发送优雅停止指令并等待进程完全退出…
                {:else}
                  点击右侧按钮启动 N2N 超级节点
                {/if}
              </div>
            </div>
            <div style="flex:1"></div>
            {#if status.state === 'running'}
              <button class="btn btn-md" style="position:relative;" onclick={doRestart}>重启</button>
            {/if}
            <button
              class="btn btn-md {status.state === 'running' ? 'btn-danger-soft' : 'btn-primary'}"
              style="position:relative;min-width:112px;"
              disabled={isBusy}
              onclick={toggleService}
            >
              {#if isBusy}
                <svg class="spin" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3">
                  <path d="M12 3a9 9 0 019 9" />
                </svg>
              {:else if status.state === 'running'}
                <svg width="13" height="13" viewBox="0 0 24 24" fill="currentColor"><rect x="5" y="5" width="14" height="14" rx="2" /></svg>
              {:else}
                <svg width="13" height="13" viewBox="0 0 24 24" fill="currentColor"><path d="M7 4v16l13-8z" /></svg>
              {/if}
              {curMeta.btn}
            </button>
          </div>

          {#if status.last_error}
            <div class="banner banner-err">
              <span style="color:var(--err);font-weight:700;">!</span>
              <span style="flex:1">{status.last_error}</span>
            </div>
          {/if}

          {#if status.spoof_hint}
            <div class="banner banner-warn">
              <span style="color:var(--warn);font-weight:700;">⚠</span>
              <span style="flex:1">{status.spoof_hint}</span>
              <button class="btn btn-sm" onclick={() => (page = 'settings')}>前往设置</button>
            </div>
          {/if}

          <!-- 4 个指标卡片 -->
          <div class="grid-4">
            <div class="card" style="padding:15px 16px;">
              <div class="mute" style="font-size:12px;">在线节点</div>
              <div class="tabular" style="font-size:24px;font-weight:600;margin-top:6px;">{metrics.node_count}</div>
              <div class="mute" style="font-size:12px;margin-top:4px;">{metrics.comm_count} 个活跃社区</div>
            </div>
            <div class="card" style="padding:15px 16px;">
              <div class="mute" style="font-size:12px;">运行时长</div>
              <div class="mono tabular" style="font-size:22px;font-weight:600;margin-top:7px;">{fmtUptime(metrics.uptime_sec)}</div>
              <div class="mute" style="font-size:12px;margin-top:4px;">PID {status.pid || '-'}</div>
            </div>
            <div class="card" style="padding:15px 16px;">
              <div class="mute" style="font-size:12px;">↑ 转发 / 广播</div>
              <div class="tabular" style="font-size:24px;font-weight:600;margin-top:6px;">
                {metrics.fwd_rate.toFixed(0)} <span class="mute" style="font-size:12px;font-weight:400;">包/秒</span>
              </div>
              <div class="mute" style="font-size:12px;margin-top:4px;">累计 {fmtCount(metrics.total_fwd)} 包</div>
            </div>
            <div class="card" style="padding:15px 16px;">
              <div class="mute" style="font-size:12px;">↓ 注册心跳</div>
              <div class="tabular" style="font-size:24px;font-weight:600;margin-top:6px;">
                {metrics.reg_rate.toFixed(0)} <span class="mute" style="font-size:12px;font-weight:400;">包/秒</span>
              </div>
              <div class="mute" style="font-size:12px;margin-top:4px;">累计 {fmtCount(metrics.total_reg)} 包 · 错误 {metrics.errors}</div>
            </div>
          </div>

          <!-- 图表 + 环境自检 -->
          <div class="grid-3">
            <div class="card" style="padding:16px;">
              <div style="display:flex;align-items:center;font-weight:500;">
                实时包速率 (60s)
                <span style="flex:1"></span>
                <span class="mute" style="font-size:12px;display:flex;align-items:center;gap:12px;">
                  <span style="display:flex;align-items:center;gap:5px;"><i class="dot" style="background:var(--acc)"></i>转发</span>
                  <span style="display:flex;align-items:center;gap:5px;"><i class="dot" style="background:var(--acc2)"></i>注册</span>
                </span>
              </div>
              <svg style="width:100%;height:165px;margin-top:12px;display:block;" viewBox="0 0 600 150" preserveAspectRatio="none">
                <defs>
                  <linearGradient id="g1" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0" stop-color="#5b8cff" stop-opacity="0.34" />
                    <stop offset="1" stop-color="#5b8cff" stop-opacity="0" />
                  </linearGradient>
                  <linearGradient id="g2" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0" stop-color="#8b5cf6" stop-opacity="0.25" />
                    <stop offset="1" stop-color="#8b5cf6" stop-opacity="0" />
                  </linearGradient>
                </defs>
                <path d="{fwdLine}L600,150L0,150Z" fill="url(#g1)" />
                <path d={fwdLine} fill="none" stroke="#5b8cff" stroke-width="2" />
                <path d="{regLine}L600,150L0,150Z" fill="url(#g2)" />
                <path d={regLine} fill="none" stroke="#8b5cf6" stroke-width="2" />
              </svg>
            </div>

            <div class="card" style="padding:16px;display:flex;flex-direction:column;gap:11px;">
              <div style="display:flex;align-items:center;font-weight:500;">
                环境自检
                <span style="flex:1"></span>
                <button class="btn btn-sm" onclick={refreshEnv} style="height:24px;padding:0 8px;font-size:11px;">刷新</button>
              </div>

              <div style="display:flex;gap:9px;align-items:flex-start;">
                <span style="color:{env.port_ok ? 'var(--ok)' : 'var(--err)'};font-weight:700;">{env.port_ok ? '✓' : '✕'}</span>
                <div style="flex:1;min-width:0;">
                  <div>端口 {cfg.udp_port}</div>
                  <div class="mute" style="font-size:11.5px;margin-top:1px;">{env.port_detail}</div>
                </div>
              </div>

              <div style="display:flex;gap:9px;align-items:flex-start;">
                <span style="color:{env.orphan_ok ? 'var(--ok)' : 'var(--warn)'};font-weight:700;">{env.orphan_ok ? '✓' : '!'}</span>
                <div style="flex:1;min-width:0;">
                  <div>残留进程检测</div>
                  <div class="mute" style="font-size:11.5px;margin-top:1px;">{env.orphan_detail}</div>
                </div>
                {#if !env.orphan_ok}
                  <button class="btn btn-sm" onclick={handleCleanupOrphans}>清理</button>
                {/if}
              </div>

              <div style="display:flex;gap:9px;align-items:flex-start;">
                <span style="color:{env.job_bound ? 'var(--ok)' : 'var(--mute)'};font-weight:700;">{env.job_bound ? '✓' : '○'}</span>
                <div style="flex:1;min-width:0;">
                  <div>进程托管</div>
                  <div class="mute" style="font-size:11.5px;margin-top:1px;">{env.job_bound ? 'Windows Job Object 已绑定' : '服务未运行'}</div>
                </div>
              </div>

              <div style="display:flex;gap:9px;align-items:flex-start;">
                <span style="color:{env.firewall_ok ? 'var(--ok)' : 'var(--warn)'};font-weight:700;">{env.firewall_ok ? '✓' : '!'}</span>
                <div style="flex:1;min-width:0;">
                  <div>Windows 防火墙</div>
                  <div class="mute" style="font-size:11.5px;margin-top:1px;">{env.firewall_msg}</div>
                </div>
                {#if !env.firewall_ok}
                  <button class="btn btn-sm btn-primary" disabled={fwBusy} onclick={handleAllowFirewall}>
                    {fwBusy ? '授权中…' : '一键放行'}
                  </button>
                {/if}
              </div>

              <div style="display:flex;gap:9px;align-items:flex-start;">
                <span style="color:{cfg.spoof_protection ? 'var(--ok)' : 'var(--warn)'};font-weight:700;">{cfg.spoof_protection ? '✓' : '!'}</span>
                <div style="flex:1;min-width:0;">
                  <div>MAC / IP 防冒用</div>
                  <div class="mute" style="font-size:11.5px;margin-top:1px;">{cfg.spoof_protection ? '已开启（默认安全）' : '已关闭（断线可立即重连）'}</div>
                </div>
              </div>
            </div>
          </div>
        </div>

      {:else if page === 'nodes'}
        <div class="stack fade-in">
          <div style="display:flex;align-items:center;gap:12px;">
            <div>
              <div style="font-size:17px;font-weight:600;">在线节点</div>
              <div class="mute" style="font-size:12px;margin-top:2px;">实时读取管理端口，每 2 秒自动刷新（仅展示）</div>
            </div>
            <div style="flex:1"></div>
            <input class="inp" style="width:230px;" placeholder="搜索虚拟 IP / MAC / 社区…" bind:value={nodeQuery} />
          </div>

          <div class="card" style="overflow:hidden;">
            <table class="tbl">
              <thead>
                <tr>
                  <th style="width:42px;">状态</th>
                  <th>虚拟 IP</th>
                  <th>MAC 地址</th>
                  <th>公网地址</th>
                  <th>社区</th>
                  <th>协议</th>
                  <th style="text-align:right;">最后活跃</th>
                </tr>
              </thead>
              <tbody>
                {#each filteredNodes as n}
                  <tr>
                    <td><span class="dot" style="background:var(--ok)"></span></td>
                    <td class="mono">{n.ip4addr || '-'}</td>
                    <td class="mono mute">{n.macaddr || '-'}</td>
                    <td class="mono mute">{n.sockaddr || '-'}</td>
                    <td><span style="font-size:12px;padding:2px 8px;border-radius:6px;background:var(--hover);">{n.community || '-'}</span></td>
                    <td style="font-size:12px;color:{n.proto === 'TCP' ? 'var(--warn)' : 'var(--ok)'};">{n.proto || 'UDP'}</td>
                    <td class="mute tabular" style="text-align:right;">{n.last_ago}s 前</td>
                  </tr>
                {/each}
              </tbody>
            </table>
            {#if filteredNodes.length === 0}
              <div class="mute" style="padding:52px 0;text-align:center;">
                {status.state === 'running' ? '当前暂无在线节点' : '服务未运行，暂无节点'}
              </div>
            {/if}
          </div>
        </div>

      {:else if page === 'logs'}
        <div class="fade-in" style="display:flex;flex-direction:column;height:100%;gap:12px;">
          <div style="display:flex;align-items:center;gap:8px;flex-shrink:0;">
            <div style="font-size:17px;font-weight:600;">运行日志</div>
            {#if metrics.log_dropped > 0}
              <span class="ver-pill" style="color:var(--warn);">已丢弃溢出 {metrics.log_dropped} 条</span>
            {/if}
            <div style="flex:1"></div>
            <input class="inp" style="width:180px;height:30px;font-size:12px;" placeholder="过滤关键字…" bind:value={logSearch} />
            <div class="seg">
              {#each [['ALL', '全部'], ['WARN', '警告'], ['ERROR', '错误']] as [v, label]}
                <button class={logFilter === v ? 'on' : ''} onclick={() => (logFilter = v)}>{label}</button>
              {/each}
            </div>
            <button class="btn btn-sm" onclick={handleClearLogs}>清空</button>
            <button class="btn btn-sm" onclick={() => OpenLogDir()}>打开日志目录</button>
          </div>

          <div
            class="card log-box mono"
            bind:this={logBoxEl}
            onscroll={() => {
              if (!logBoxEl) return
              autoScroll = logBoxEl.scrollHeight - logBoxEl.scrollTop - logBoxEl.clientHeight < 40
            }}
          >
            {#if filteredLogs.length === 0}
              <div class="mute">暂无日志</div>
            {:else}
              {#each filteredLogs as entry, idx (`${entry.id}-${idx}`)}
                <div style="word-break:break-all;">
                  <span class="mute">{entry.time}</span>
                  <span style="display:inline-block;width:46px;margin-left:8px;color:{entry.level === 'ERROR' ? 'var(--err)' : entry.level === 'WARN' ? 'var(--warn)' : entry.level === 'DEBUG' ? 'var(--mute)' : 'var(--acc)'};">
                    {entry.level}
                  </span>
                  <span class="mute" style="margin-right:8px;">[{entry.source === 'supernode' ? 'SN' : 'APP'}]</span>
                  <span>{entry.message}</span>
                </div>
              {/each}
            {/if}
          </div>
        </div>

      {:else if page === 'settings'}
        <div class="stack fade-in" style="max-width:780px;padding-bottom:24px;">
          <div style="display:flex;align-items:flex-end;">
            <div>
              <div style="font-size:17px;font-weight:600;">设置</div>
              <div class="mute" style="font-size:12px;margin-top:2px;">绿色便携模式 · 所有修改自动写入程序目录 config.json</div>
            </div>
            <div style="flex:1"></div>
            {#if savedFlag}
              <span style="font-size:12px;color:var(--ok);">✓ 已保存</span>
            {/if}
          </div>

          {#if saveErr}
            <div class="banner banner-err">
              <span style="color:var(--err);font-weight:700;">!</span>
              <span>{saveErr}</span>
            </div>
          {/if}

          {#if needRestart && status.state === 'running'}
            <div class="banner banner-warn">
              <span style="color:var(--warn);">●</span>
              <span style="flex:1">部分设置需重启服务后生效</span>
              <button class="btn btn-sm btn-primary" onclick={doRestart}>立即重启服务</button>
            </div>
          {/if}

          <!-- 网络 -->
          <div>
            <div class="mute" style="font-size:12px;margin:0 0 8px 4px;">网络</div>
            <div class="card set-list">
              <div class="set-row">
                <div style="flex:1">
                  <div>主端口 (UDP) <span class="ver-pill">重启生效</span></div>
                  <div class="mute" style="font-size:12px;margin-top:2px;">客户端 edge 连接此端口，修改后建议点击仪表盘“一键放行”更新防火墙</div>
                </div>
                <input class="inp mono" style="width:120px;text-align:right;" type="number" min="1" max="65535" value={cfg.udp_port} onchange={(e) => updateField('udp_port', +e.currentTarget.value, true)} />
              </div>
              <div class="set-row">
                <div style="flex:1">
                  <div>管理端口 <span class="ver-pill">重启生效</span></div>
                  <div class="mute" style="font-size:12px;margin-top:2px;">仅监听本机 127.0.0.1，用于读取节点和状态（自动生成随机密码）</div>
                </div>
                <input class="inp mono" style="width:120px;text-align:right;" type="number" min="1024" max="65535" value={cfg.management_port} onchange={(e) => updateField('management_port', +e.currentTarget.value, true)} />
              </div>
              <div class="set-row">
                <div style="flex:1">
                  <div>联邦名称 <span class="ver-pill">重启生效</span></div>
                  <div class="mute" style="font-size:12px;margin-top:2px;">留空使用默认值；多台超级节点互联时需保持一致</div>
                </div>
                <input class="inp mono" style="width:180px;text-align:right;" placeholder="*Federation" value={cfg.federation} onchange={(e) => updateField('federation', e.currentTarget.value, true)} />
              </div>
              <div class="set-row">
                <div style="flex:1">
                  <div>自动分配 IP 范围 <span class="ver-pill">重启生效</span></div>
                  <div class="mute" style="font-size:12px;margin-top:2px;">客户端未指定固定 IP 时从此范围自动分配子网</div>
                </div>
                <input class="inp mono" style="width:240px;text-align:right;" value={cfg.auto_ip_range} onchange={(e) => updateField('auto_ip_range', e.currentTarget.value, true)} />
              </div>
            </div>
          </div>

          <!-- 安全 -->
          <div>
            <div class="mute" style="font-size:12px;margin:0 0 8px 4px;">安全与重连</div>
            <div class="card set-list">
              <div class="set-row">
                <div style="flex:1">
                  <div>MAC / IP 防冒用保护 <span class="ver-pill">重启生效</span></div>
                  <div class="mute" style="font-size:12px;margin-top:2px;">开启时同一 MAC 或 IP 被占用会拒绝新连接；关闭 (-M) 后客户端异常掉线可立即重连</div>
                  {#if !cfg.spoof_protection}
                    <div style="font-size:12px;color:var(--warn);margin-top:5px;">⚠ 已关闭防冒用保护：客户端断线可立即重连，请确保社区密钥不外泄</div>
                  {/if}
                </div>
                <button class="tg {cfg.spoof_protection ? 'on' : ''}" aria-label="防冒用保护" onclick={() => updateField('spoof_protection', !cfg.spoof_protection, true)}></button>
              </div>
            </div>
          </div>

          <!-- 运行 -->
          <div>
            <div class="mute" style="font-size:12px;margin:0 0 8px 4px;">运行与退出</div>
            <div class="card set-list">
              <div class="set-row">
                <div style="flex:1">
                  <div>打开软件时自动启动服务</div>
                  <div class="mute" style="font-size:12px;margin-top:2px;">手动打开软件后自动拉起超级节点，省去再点一次启动</div>
                </div>
                <button class="tg {cfg.auto_start_svc ? 'on' : ''}" aria-label="自动启动服务" onclick={() => updateField('auto_start_svc', !cfg.auto_start_svc, false)}></button>
              </div>
              <div class="set-row">
                <div style="flex:1">
                  <div>崩溃后自动重启</div>
                  <div class="mute" style="font-size:12px;margin-top:2px;">supernode 意外退出时自动拉起（1 分钟内最多 3 次）</div>
                </div>
                <button class="tg {cfg.auto_restart ? 'on' : ''}" aria-label="崩溃自动重启" onclick={() => updateField('auto_restart', !cfg.auto_restart, false)}></button>
              </div>
              <div class="set-row">
                <div style="flex:1">
                  <div>点击关闭按钮时</div>
                  <div class="mute" style="font-size:12px;margin-top:2px;">最小化到托盘：服务继续后台运行；直接退出：停止服务并结束所有线程</div>
                </div>
                <div class="seg">
                  {#each [['ask', '每次询问'], ['tray', '最小化到托盘'], ['exit', '直接退出']] as [v, label]}
                    <button class={cfg.close_action === v ? 'on' : ''} onclick={() => updateField('close_action', v, false)}>{label}</button>
                  {/each}
                </div>
              </div>
            </div>
          </div>

          <!-- 日志 -->
          <div>
            <div class="mute" style="font-size:12px;margin:0 0 8px 4px;">低开销日志系统</div>
            <div class="card set-list">
              <div class="set-row">
                <div style="flex:1">
                  <div>日志级别</div>
                  <div class="mute" style="font-size:12px;margin-top:2px;">异步队列批量写盘，不阻塞主流程；级别越高磁盘开销越小</div>
                </div>
                <div class="seg">
                  {#each [['DEBUG', '调试'], ['INFO', '信息'], ['WARN', '警告'], ['ERROR', '仅错误']] as [v, label]}
                    <button class={cfg.log_level === v ? 'on' : ''} onclick={() => updateField('log_level', v, false)}>{label}</button>
                  {/each}
                </div>
              </div>
              <div class="set-row">
                <div style="flex:1">
                  <div>记录 supernode 原始输出</div>
                  <div class="mute" style="font-size:12px;margin-top:2px;">记录官方核心的标准输出，便于排查客户端连接问题</div>
                </div>
                <button class="tg {cfg.record_raw_log ? 'on' : ''}" aria-label="原始日志" onclick={() => updateField('record_raw_log', !cfg.record_raw_log, false)}></button>
              </div>
              <div class="set-row">
                <div style="flex:1">
                  <div>supernode 详细模式 (-v) <span class="ver-pill">重启生效</span></div>
                  <div class="mute" style="font-size:12px;margin-top:2px;">仅排查问题时开启，平时关闭以降低性能消耗</div>
                </div>
                <button class="tg {cfg.verbose ? 'on' : ''}" aria-label="详细日志" onclick={() => updateField('verbose', !cfg.verbose, true)}></button>
              </div>
              <div class="set-row">
                <div style="flex:1">
                  <div>单个文件上限 (MB) / 保留文件数</div>
                  <div class="mute" style="font-size:12px;margin-top:2px;">超出后自动切分归档并清理最旧日志文件</div>
                </div>
                <div style="display:flex;align-items:center;gap:8px;">
                  <input class="inp mono" style="width:72px;text-align:right;" type="number" min="1" max="200" value={cfg.log_max_size_mb} onchange={(e) => updateField('log_max_size_mb', +e.currentTarget.value, false)} />
                  <span class="mute">MB /</span>
                  <input class="inp mono" style="width:66px;text-align:right;" type="number" min="1" max="50" value={cfg.log_max_backups} onchange={(e) => updateField('log_max_backups', +e.currentTarget.value, false)} />
                  <span class="mute">份</span>
                </div>
              </div>
              <div class="set-row">
                <div style="flex:1">
                  <div>界面显示条数</div>
                  <div class="mute" style="font-size:12px;margin-top:2px;">内存环形缓冲上限，超出后自动淘汰最旧条目</div>
                </div>
                <input class="inp mono" style="width:100px;text-align:right;" type="number" min="200" max="10000" step="200" value={cfg.log_ui_buffer} onchange={(e) => updateField('log_ui_buffer', +e.currentTarget.value, false)} />
              </div>
            </div>
          </div>

          <!-- 关于 -->
          <div>
            <div class="mute" style="font-size:12px;margin:0 0 8px 4px;">关于</div>
            <div class="card" style="padding:16px;display:flex;flex-direction:column;gap:6px;font-size:12.5px;">
              <div style="font-size:14px;font-weight:600;">{appInfo.name} v{appInfo.version}</div>
              <div class="mute">制作人：<span style="color:var(--fg);">{appInfo.author}</span></div>
              <div class="mute">内置核心：ntop n2n supernode v{appInfo.supernode_version}（静态编译，已合入 CVE-2026-136404 安全补丁）</div>
              <div class="mute mono" style="font-size:11.5px;user-select:text;">绿色目录：{appInfo.base_dir}</div>
            </div>
          </div>
        </div>
      {/if}
    </main>
  </div>
</div>

<!-- 关闭窗口询问弹窗 -->
{#if showCloseModal}
  <div class="modal-mask">
    <div class="modal-box fade-in">
      <div style="font-size:16px;font-weight:600;">关闭窗口</div>
      <div class="mute" style="margin-top:6px;">
        {#if status.state !== 'stopped'}
          服务当前<b style="color:var(--fg);"> {curMeta.side}</b>，你希望：
        {:else}
          你希望：
        {/if}
      </div>
      <div style="margin-top:16px;display:flex;flex-direction:column;gap:8px;">
        <button class="card btn" style="width:100%;padding:12px 14px;justify-content:flex-start;text-align:left;" onclick={() => pickClose('tray')}>
          <div>
            <div style="font-weight:500;">最小化到托盘</div>
            <div class="mute" style="font-size:12px;margin-top:2px;">{status.state !== 'stopped' ? '服务继续在后台运行，' : ''}可从任务栏托盘图标随时恢复</div>
          </div>
        </button>
        <button class="card btn" style="width:100%;padding:12px 14px;justify-content:flex-start;text-align:left;" onclick={() => pickClose('exit')}>
          <div>
            <div style="font-weight:500;color:var(--err);">全部退出</div>
            <div class="mute" style="font-size:12px;margin-top:2px;">停止服务，结束所有子进程和后台线程，完全退出程序</div>
          </div>
        </button>
      </div>
      <label style="display:flex;align-items:center;gap:8px;margin-top:14px;font-size:12px;cursor:pointer;" class="mute">
        <input type="checkbox" bind:checked={rememberClose} style="accent-color:var(--acc);" />
        记住我的选择（可随时在 设置 → 运行与退出 中修改）
      </label>
      <div style="display:flex;justify-content:flex-end;margin-top:16px;">
        <button class="btn btn-sm" onclick={() => (showCloseModal = false)}>取消</button>
      </div>
    </div>
  </div>
{/if}

<!-- 全部退出进度弹窗 -->
{#if exitStep >= 0}
  <div class="modal-mask">
    <div class="modal-box fade-in">
      <div style="font-size:16px;font-weight:600;">正在全部退出…</div>
      <div style="margin-top:16px;display:flex;flex-direction:column;gap:10px;">
        {#each exitSteps as label, i}
          <div style="display:flex;align-items:center;gap:10px;color:{i <= exitStep ? 'var(--fg)' : 'var(--mute)'};">
            <span style="width:16px;text-align:center;">
              {#if i < exitStep}
                <span style="color:var(--ok);font-weight:700;">✓</span>
              {:else if i === exitStep}
                <svg class="spin" width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="var(--acc)" stroke-width="3">
                  <path d="M12 3a9 9 0 019 9" />
                </svg>
              {:else}
                ○
              {/if}
            </span>
            <span>{label}</span>
          </div>
        {/each}
      </div>
    </div>
  </div>
{/if}
