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
    SwitchCore,
    CleanupOrphans,
    ClearPortOccupation,
    AllowFirewall,
    GetRecentLogs,
    ClearLogs,
    OpenLogDir,
    OpenAuthorGitHub,
    MinimizeWindow,
    ToggleMaximise,
    RequestClose,
    HideToTray,
    ExitAll,
  } from '../wailsjs/go/main/App.js'
  import { EventsOn } from '../wailsjs/runtime/runtime.js'

  const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
  const nextFrame = () => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))

  let page = $state('dash')
  let appInfo = $state({
    name: 'N2N 超级节点',
    version: '2.2.1',
    author: 'M_DaShu',
    github_url: 'https://github.com/DaShulsc/n2n-supernode',
    v3_version: '3.1.1',
    n2n6_version: '2.3_7.8',
    base_dir: '',
  })
  let cfg = $state({
    active_core: 'v3',
    udp_port: 7654,
    management_port: 5644,
    federation: '',
    auto_ip_range: '10.128.255.0-10.255.255.0/24',
    spoof_protection: true,
    n2n6: {
      udp_port: 7654,
      ip_mode: 'dual',
      peer_token: '',
      relay_advert: true,
      stats_limit: true,
      brother_addr: '',
      brother_token: '',
    },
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
    core: 'v3',
    pid: 0,
    uptime_sec: 0,
    udp_port: 7654,
    ports: [7654],
    management_port: 5644,
    spoof_enabled: true,
    job_bound: false,
    version: '3.1.1',
    last_error: '',
    spoof_hint: '',
  })
  let metrics = $state({
    core: 'v3',
    nodes: [],
    node_count: 0,
    comm_count: 0,
    ipv6_count: 0,
    fwd_rate: 0,
    reg_rate: 0,
    total_fwd: 0,
    total_reg: 0,
    total_kbps: 0,
    total_24h_gb: 0,
    total_30d_gb: 0,
    nat_counts: {},
    errors: 0,
    uptime_sec: 0,
    pid: 0,
    log_dropped: 0,
  })
  let env = $state({
    core: 'v3',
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

  // Visual core state (themeCore drives top pill & pre-composited aura; visualCore drives page DOM)
  let themeCore = $state('v3')
  let visualCore = $state('v3')
  let switching = $state(false)
  let stageOut = $state(false)
  let stageAnim = $state('')
  let showHandoff = $state(false)
  let handoffStep = $state(0)
  let handoffFrom = $state('')
  let handoffTo = $state('')
  let waveKey = $state(0)
  let waveActive = $state(false)

  // Separate cached chart history per core
  let v3FwdHist = $state(Array(60).fill(0))
  let v3RegHist = $state(Array(60).fill(0))
  let n6KbpsHist = $state(Array(60).fill(0))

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
  let portClearBusy = $state(false)

  // Modals
  let showCloseModal = $state(false)
  let rememberClose = $state(false)
  let exitStep = $state(-1)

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
      themeCore = c.active_core || 'v3'
      visualCore = c.active_core || 'v3'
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
        if (!switching && st.core) {
          themeCore = st.core
          visualCore = st.core
        }
        if (st.state === 'running' || st.state === 'stopped') {
          if (st.state === 'running') needRestart = false
          if (!switching) refreshEnv()
        }
      }),
      EventsOn('metrics:update', (snap) => {
        metrics = snap
        if (snap.core === 'n2n6') {
          n6KbpsHist = [...n6KbpsHist.slice(1), snap.total_kbps || 0]
        } else {
          v3FwdHist = [...v3FwdHist.slice(1), snap.fwd_rate || 0]
          v3RegHist = [...v3RegHist.slice(1), snap.reg_rate || 0]
        }
      }),
      EventsOn('core:switch-step', (step) => {
        handoffStep = step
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

  // 60FPS Pure-GPU Choreographed Dual-Core Switch
  async function handleSwitchCore(targetCore) {
    if (switching || targetCore === themeCore) return
    switching = true
    needRestart = false
    const wasRunning = status.state === 'running' || status.state === 'starting'
    const dir = targetCore === 'n2n6' ? 'right' : 'left'

    // Phase 1: Slide top pill & crossfade pre-composited aura immediately while fading out current stage
    themeCore = targetCore
    stageAnim = ''
    stageOut = true
    waveActive = false
    waveKey += 1
    await tick()
    waveActive = true

    if (!wasRunning) {
      // Fast path when stopped: persist asynchronously and swap DOM at trough of fade-out
      const bgSwitch = SwitchCore(targetCore).catch(() => {})
      await sleep(130)

      cfg.active_core = targetCore
      visualCore = targetCore
      status.core = targetCore
      await nextFrame()

      stageOut = false
      stageAnim = dir === 'right' ? 'stage-in-right' : 'stage-in-left'
      switching = false
      setTimeout(async () => {
        stageAnim = ''
        await bgSwitch
        refreshEnv()
      }, 240)
      return
    }

    // Running path: show 3-step live handoff card while backend stops old & starts new
    handoffFrom = visualCore === 'n2n6' ? 'n2n6 双栈增强' : 'n2n v3.1.1'
    handoffTo = targetCore === 'n2n6' ? 'n2n6 双栈增强' : 'n2n v3.1.1 标准'
    handoffStep = 0
    await sleep(140)
    showHandoff = true

    const tStart = Date.now()
    let switchErr = ''
    try {
      await SwitchCore(targetCore)
    } catch (e) {
      switchErr = typeof e === 'string' ? e : (e && e.message) ? e.message : ''
      console.error('SwitchCore error:', e)
    }

    const elapsed = Date.now() - tStart
    if (elapsed < 600) {
      await sleep(600 - elapsed)
    }
    handoffStep = 3
    await sleep(150)
    showHandoff = false
    await sleep(150)

    // Refresh authoritative state from Go backend
    try {
      const [c, st, m, ec] = await Promise.all([GetConfig(), GetStatus(), GetMetrics(), CheckEnv()])
      cfg = c
      themeCore = c.active_core
      visualCore = c.active_core
      if (switchErr && !st.last_error) {
        st.last_error = switchErr
      }
      status = st
      if (m) metrics = m
      env = ec
    } catch {}

    // Phase 3: Reveal new core interface with directional glide
    await nextFrame()
    stageOut = false
    stageAnim = dir === 'right' ? 'stage-in-right' : 'stage-in-left'
    switching = false
    setTimeout(() => {
      stageAnim = ''
    }, 240)
  }

  async function toggleService() {
    if (switching) return
    if (status.state === 'stopped') {
      try {
        await StartService()
      } catch {
        status = await GetStatus()
      }
    } else if (status.state === 'running') {
      await StopService()
    }
  }

  async function doRestart() {
    if (switching) return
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
      try {
        cfg = await GetConfig()
      } catch {}
    }
  }

  function updateField(key, val, restartRequired = false) {
    cfg[key] = val
    persistConfig(restartRequired)
  }

  function updateN6Field(key, val, restartRequired = true) {
    cfg.n2n6[key] = val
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

  async function handleClearPortAndStart(autoStart = true) {
    if (portClearBusy) return
    portClearBusy = true
    try {
      env = await ClearPortOccupation()
      status = await GetStatus()
      if (autoStart && status.state === 'stopped') {
        await StartService()
        status = await GetStatus()
        await refreshEnv()
      }
    } catch (e) {
      const errMsg = typeof e === 'string' ? e : (e && e.message) ? e.message : ''
      status = await GetStatus()
      if (errMsg && !status.last_error) {
        status.last_error = errMsg
      }
      await refreshEnv()
    } finally {
      portClearBusy = false
    }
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

  let isN6 = $derived(visualCore === 'n2n6')
  let isThemeN6 = $derived(themeCore === 'n2n6')
  let v3ChartMax = $derived(Math.max(20, ...v3FwdHist, ...v3RegHist))
  let v3FwdLine = $derived(buildLine(v3FwdHist, v3ChartMax))
  let v3RegLine = $derived(buildLine(v3RegHist, v3ChartMax))
  let n6ChartMax = $derived(Math.max(50, ...n6KbpsHist))
  let n6KbpsLine = $derived(buildLine(n6KbpsHist, n6ChartMax))

  let natSummary = $derived(() => {
    const entries = Object.entries(metrics.nat_counts || {})
    if (!entries.length) return '等待节点上报 NAT 类型'
    return entries.map(([k, v]) => `${k} ${v}`).join(' · ')
  })

  let filteredNodes = $derived(
    (metrics.nodes || []).filter((n) => {
      if (!nodeQuery.trim()) return true
      const q = nodeQuery.toLowerCase()
      return (
        (n.ip4addr || '').toLowerCase().includes(q) ||
        (n.macaddr || '').toLowerCase().includes(q) ||
        (n.sockaddr || '').toLowerCase().includes(q) ||
        (n.community || '').toLowerCase().includes(q) ||
        (n.os || '').toLowerCase().includes(q) ||
        (n.nat_type || '').toLowerCase().includes(q)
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

  let isBusy = $derived(switching || status.state === 'starting' || status.state === 'stopping')

  const stateMeta = {
    stopped: { title: '服务已停止', side: '已停止', color: 'var(--mute)', btn: '启动服务' },
    starting: { title: '正在启动…', side: '启动中', color: 'var(--warn)', btn: '启动中' },
    running: { title: '服务运行中', side: '运行中', color: 'var(--acc)', btn: '停止服务' },
    stopping: { title: '正在停止…', side: '停止中', color: 'var(--warn)', btn: '停止中' },
  }
  let curMeta = $derived(stateMeta[status.state] || stateMeta.stopped)
  let activePortLabel = $derived(isN6 ? `UDP ${cfg.n2n6.udp_port} & ${cfg.n2n6.udp_port + 1}` : `UDP ${cfg.udp_port}`)
</script>

<div class="app-shell {isThemeN6 ? 'core-n2n6' : ''}">
  <!-- Dual ambient Mica layers -->
  <div class="aura aura-v3"></div>
  <div class="aura aura-n2n6"></div>

  <!-- Radial light wave layer -->
  <div class="wave-layer">
    {#key waveKey}
      <div class="wave-ring {waveActive ? 'fire' : ''}"></div>
    {/key}
  </div>

  <!-- 顶部标题栏（居中醒目双核切换器） -->
  <header class="titlebar">
    <div class="tb-side">
      <div class="logo-badge">
        <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2.4">
          <circle cx="12" cy="5" r="2.2" />
          <circle cx="5" cy="19" r="2.2" />
          <circle cx="19" cy="19" r="2.2" />
          <path d="M12 7.2V12M12 12L6.4 17.3M12 12L17.6 17.3" />
        </svg>
      </div>
      <span class="title-text">{appInfo.name}</span>
      <span class="pill-badge" style="margin-left:8px;">{isThemeN6 ? `n2n6 v${appInfo.n2n6_version}` : `v${appInfo.v3_version}`}</span>
    </div>

    <!-- 居中醒目双核切换胶囊 -->
    <div class="core-switch-wrap">
      <div class="core-switch no-drag {switching ? 'locked' : ''}" role="tablist" aria-label="切换超级节点内核">
        <div class="core-thumb"></div>
        <button class="core-opt {!isThemeN6 ? 'active' : ''}" onclick={() => handleSwitchCore('v3')}>
          <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2">
            <circle cx="12" cy="12" r="9" /><path d="M12 7v5l3 3" />
          </svg>
          <span>n2n v3</span>
          <span class="tag">标准</span>
        </button>
        <button class="core-opt {isThemeN6 ? 'active' : ''}" onclick={() => handleSwitchCore('n2n6')}>
          <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2">
            <path d="M13 2L3 14h9l-1 8 10-12h-9l1-8z" />
          </svg>
          <span>n2n6</span>
          <span class="tag">双栈增强</span>
        </button>
      </div>
    </div>

    <div class="tb-side" style="justify-content:flex-end;">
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
    </div>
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
          <span>{isN6 ? 'n2n6' : 'n2n v3'} · {curMeta.side}</span>
        </div>
        <div class="mute mono" style="font-size:11.5px;margin-top:6px;">{activePortLabel}</div>
        <button class="btn btn-sm" style="width:100%;margin-top:10px;color:var(--err);" onclick={() => { exitStep = 0; ExitAll() }}>
          全部退出
        </button>
      </div>
      <button
        style="border:none;background:none;padding:6px 4px 2px;color:var(--mute);font-size:11px;cursor:pointer;font-family:inherit;display:flex;align-items:center;justify-content:center;gap:5px;width:100%;"
        onclick={() => OpenAuthorGitHub()}
        title="访问 GitHub: DaShulsc/n2n-supernode"
      >
        <span>Crafted by</span>
        <span style="font-weight:600;color:var(--fg);">{appInfo.author}</span>
        <span style="opacity:0.65;">· v{appInfo.version}</span>
      </button>
    </aside>

    <!-- 主内容区 -->
    <main class="main-area">
      <!-- 运行中切换内核的中央交接过渡层 -->
      <div class="handoff {showHandoff ? 'show' : ''}">
        <div class="handoff-card">
          <div class="handoff-orb">
            <svg class="spin" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2.4">
              <path d="M21 12a9 9 0 11-6.22-8.56" stroke-linecap="round" />
            </svg>
          </div>
          <div style="font-size:15.5px;font-weight:600;">正在切换至 {handoffTo}</div>
          <div class="mute" style="font-size:12px;margin-top:4px;">严格等待旧进程完全退出并释放端口</div>
          <div style="margin-top:18px;display:flex;flex-direction:column;gap:10px;text-align:left;font-size:12.5px;">
            {#each [
              `停止旧内核 (${handoffFrom})`,
              '确认旧进程完全退出并释放 UDP 端口',
              `启动 ${handoffTo} 并绑定 Job Object`,
            ] as stepText, i}
              <div style="display:flex;align-items:center;gap:10px;color:{i <= handoffStep ? 'var(--fg)' : 'var(--mute)'};">
                <span style="width:16px;text-align:center;">
                  {#if i < handoffStep}
                    <span style="color:var(--ok);font-weight:700;">✓</span>
                  {:else if i === handoffStep}
                    <svg class="spin" width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="var(--acc)" stroke-width="3">
                      <path d="M12 3a9 9 0 019 9" />
                    </svg>
                  {:else}
                    ○
                  {/if}
                </span>
                <span>{stepText}</span>
              </div>
            {/each}
          </div>
        </div>
      </div>

      <div class="stage-wrap {stageOut ? 'stage-out' : ''} {stageAnim}">
        {#if page === 'dash'}
          <div class="stack fade-in">
            <!-- Hero 状态卡片 -->
            <div class="card" style="padding:18px 20px;display:flex;align-items:center;gap:18px;position:relative;overflow:hidden;">
              <div class="hero-glow"></div>
              <div style="width:52px;height:52px;border-radius:14px;background:rgba(var(--acc-rgb),0.12);display:flex;align-items:center;justify-content:center;position:relative;flex-shrink:0;">
                <span class="dot {status.state === 'running' ? 'pulse' : ''}" style="width:13px;height:13px;background:{curMeta.color}"></span>
              </div>
              <div style="position:relative;min-width:0;">
                <div style="display:flex;align-items:center;gap:10px;">
                  <span style="font-size:19px;font-weight:600;">
                    {#if status.state === 'running'}
                      {isN6 ? 'n2n6 双栈增强内核运行中' : 'n2n v3.1.1 标准内核运行中'}
                    {:else}
                      {curMeta.title}
                    {/if}
                  </span>
                  <span class="pill-badge">
                    {#if isN6}
                      {cfg.n2n6.ip_mode === 'dual' ? 'IPv4 + IPv6 双栈' : cfg.n2n6.ip_mode === '4' ? '仅 IPv4' : '仅 IPv6'}
                    {:else}
                      官方兼容 · CVE 已修复
                    {/if}
                  </span>
                </div>
                <div class="mute" style="margin-top:4px;font-size:12.5px;">
                  {#if status.state === 'running'}
                    {#if isN6}
                      监听 UDP {status.udp_port} & {status.udp_port + 1} (NAT探测) · 管理端口 127.0.0.1:5646 · 接入令牌{cfg.n2n6.peer_token ? '已启用' : '未设'}
                    {:else}
                      监听 UDP {status.udp_port} · 管理端口 127.0.0.1:{status.management_port} · 防冒用保护{status.spoof_enabled ? '开启' : '关闭'}
                    {/if}
                  {:else if status.state === 'starting'}
                    清理残留进程 → 检查端口占用 → 启动 supernode.exe
                  {:else if status.state === 'stopping'}
                    停止服务并等待进程与端口完全释放…
                  {:else}
                    点击右侧按钮启动 {isN6 ? 'n2n6 双栈增强内核' : 'n2n v3.1.1 标准内核'}
                  {/if}
                </div>
              </div>
              <div style="flex:1"></div>
              {#if status.state === 'running'}
                <button class="btn btn-md" style="position:relative;" disabled={isBusy} onclick={doRestart}>重启</button>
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
                {#if status.last_error.includes('占用') || status.last_error.toLowerCase().includes('bind') || !env.port_ok}
                  <button
                    class="btn btn-sm btn-primary"
                    disabled={portClearBusy || isBusy}
                    onclick={() => handleClearPortAndStart(true)}
                  >
                    {portClearBusy ? '正在清除占用…' : '⚡ 一键清除占用并启动'}
                  </button>
                {/if}
              </div>
            {/if}

            {#if !isN6 && status.spoof_hint}
              <div class="banner banner-warn">
                <span style="color:var(--warn);font-weight:700;">⚠</span>
                <span style="flex:1">{status.spoof_hint}</span>
                <button class="btn btn-sm" onclick={() => (page = 'settings')}>前往设置</button>
              </div>
            {/if}

            <!-- 4 个指标卡片（按内核差异展示） -->
            <div class="grid-4">
              <div class="card" style="padding:15px 16px;">
                <div class="mute" style="font-size:12px;">在线节点</div>
                <div class="tabular" style="font-size:24px;font-weight:600;margin-top:6px;">{metrics.node_count}</div>
                <div class="mute" style="font-size:12px;margin-top:4px;">
                  {#if isN6}
                    {metrics.comm_count} 个社区 · {metrics.ipv6_count} 台含 IPv6
                  {:else}
                    {metrics.comm_count} 个活跃社区
                  {/if}
                </div>
              </div>
              <div class="card" style="padding:15px 16px;">
                <div class="mute" style="font-size:12px;">运行时长</div>
                <div class="mono tabular" style="font-size:22px;font-weight:600;margin-top:7px;">{fmtUptime(metrics.uptime_sec)}</div>
                <div class="mute" style="font-size:12px;margin-top:4px;">PID {status.pid || '-'}</div>
              </div>
              {#if isN6}
                <div class="card" style="padding:15px 16px;">
                  <div class="mute" style="font-size:12px;">实时总吞吐</div>
                  <div class="tabular" style="font-size:24px;font-weight:600;margin-top:6px;">
                    {(metrics.total_kbps || 0).toFixed(1)} <span class="mute" style="font-size:12px;font-weight:400;">KB/s</span>
                  </div>
                  <div class="mute" style="font-size:12px;margin-top:4px;">{cfg.n2n6.stats_limit ? '管理端口实时字节统计' : '开启统计(-c)后显示'}</div>
                </div>
                <div class="card" style="padding:15px 16px;">
                  <div class="mute" style="font-size:12px;">24h / 30d 流量</div>
                  <div class="tabular" style="font-size:24px;font-weight:600;margin-top:6px;">
                    {(metrics.total_24h_gb || 0).toFixed(2)} <span class="mute" style="font-size:12px;font-weight:400;">GB</span>
                  </div>
                  <div class="mute" style="font-size:12px;margin-top:4px;">近 30 天 {(metrics.total_30d_gb || 0).toFixed(2)} GB · 错误 {metrics.errors}</div>
                </div>
              {:else}
                <div class="card" style="padding:15px 16px;">
                  <div class="mute" style="font-size:12px;">↑ 转发 / 广播</div>
                  <div class="tabular" style="font-size:24px;font-weight:600;margin-top:6px;">
                    {(metrics.fwd_rate || 0).toFixed(0)} <span class="mute" style="font-size:12px;font-weight:400;">包/秒</span>
                  </div>
                  <div class="mute" style="font-size:12px;margin-top:4px;">累计 {fmtCount(metrics.total_fwd)} 包</div>
                </div>
                <div class="card" style="padding:15px 16px;">
                  <div class="mute" style="font-size:12px;">↓ 注册心跳</div>
                  <div class="tabular" style="font-size:24px;font-weight:600;margin-top:6px;">
                    {(metrics.reg_rate || 0).toFixed(0)} <span class="mute" style="font-size:12px;font-weight:400;">包/秒</span>
                  </div>
                  <div class="mute" style="font-size:12px;margin-top:4px;">累计 {fmtCount(metrics.total_reg)} 包 · 错误 {metrics.errors}</div>
                </div>
              {/if}
            </div>

            <!-- 图表 + 环境自检 -->
            <div class="grid-3">
              <div class="card" style="padding:16px;">
                <div style="display:flex;align-items:center;font-weight:500;">
                  {isN6 ? '实时字节吞吐曲线 (KB/s · 60s)' : '实时包速率曲线 (包/秒 · 60s)'}
                  <span style="flex:1"></span>
                  <span class="mute" style="font-size:12px;display:flex;align-items:center;gap:12px;">
                    {#if isN6}
                      <span style="display:flex;align-items:center;gap:5px;"><i class="dot" style="background:var(--acc)"></i>总吞吐</span>
                    {:else}
                      <span style="display:flex;align-items:center;gap:5px;"><i class="dot" style="background:var(--acc)"></i>转发</span>
                      <span style="display:flex;align-items:center;gap:5px;"><i class="dot" style="background:var(--acc2)"></i>注册</span>
                    {/if}
                  </span>
                </div>
                <svg style="width:100%;height:165px;margin-top:12px;display:block;" viewBox="0 0 600 150" preserveAspectRatio="none">
                  <defs>
                    <linearGradient id="g1" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="0" stop-color={isN6 ? '#10b981' : '#5b8cff'} stop-opacity="0.34" />
                      <stop offset="1" stop-color={isN6 ? '#10b981' : '#5b8cff'} stop-opacity="0" />
                    </linearGradient>
                    <linearGradient id="g2" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="0" stop-color={isN6 ? '#06b6d4' : '#8b5cf6'} stop-opacity="0.25" />
                      <stop offset="1" stop-color={isN6 ? '#06b6d4' : '#8b5cf6'} stop-opacity="0" />
                    </linearGradient>
                  </defs>
                  {#if isN6}
                    <path d="{n6KbpsLine}L600,150L0,150Z" fill="url(#g1)" />
                    <path d={n6KbpsLine} fill="none" stroke="#10b981" stroke-width="2.2" />
                  {:else}
                    <path d="{v3FwdLine}L600,150L0,150Z" fill="url(#g1)" />
                    <path d={v3FwdLine} fill="none" stroke="#5b8cff" stroke-width="2" />
                    <path d="{v3RegLine}L600,150L0,150Z" fill="url(#g2)" />
                    <path d={v3RegLine} fill="none" stroke="#8b5cf6" stroke-width="2" />
                  {/if}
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
                    <div>{isN6 ? `双端口 ${cfg.n2n6.udp_port} & ${cfg.n2n6.udp_port + 1}` : `端口 ${cfg.udp_port}`}</div>
                    <div class="mute" style="font-size:11.5px;margin-top:1px;">{env.port_detail}</div>
                  </div>
                  {#if !env.port_ok}
                    <button class="btn btn-sm btn-primary" disabled={portClearBusy} onclick={() => handleClearPortAndStart(false)}>
                      {portClearBusy ? '清除中…' : '一键清除'}
                    </button>
                  {/if}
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

                {#if isN6}
                  <div style="display:flex;gap:9px;align-items:flex-start;">
                    <span style="color:var(--acc);font-weight:700;">★</span>
                    <div style="flex:1;min-width:0;">
                      <div>NAT 类型分布</div>
                      <div class="mute" style="font-size:11.5px;margin-top:1px;">{natSummary()}</div>
                    </div>
                  </div>
                {:else}
                  <div style="display:flex;gap:9px;align-items:flex-start;">
                    <span style="color:{cfg.spoof_protection ? 'var(--ok)' : 'var(--warn)'};font-weight:700;">{cfg.spoof_protection ? '✓' : '!'}</span>
                    <div style="flex:1;min-width:0;">
                      <div>MAC / IP 防冒用</div>
                      <div class="mute" style="font-size:11.5px;margin-top:1px;">{cfg.spoof_protection ? '已开启（默认安全）' : '已关闭（断线可立即重连）'}</div>
                    </div>
                  </div>
                {/if}
              </div>
            </div>
          </div>

        {:else if page === 'nodes'}
          <div class="stack fade-in">
            <div style="display:flex;align-items:center;gap:12px;">
              <div>
                <div style="font-size:17px;font-weight:600;display:flex;align-items:center;gap:10px;">
                  {isN6 ? 'n2n6 在线节点' : 'n2n v3 在线节点'}
                  {#if isN6}
                    <span class="pill-badge">流量 · 系统 · NAT 类型</span>
                  {/if}
                </div>
                <div class="mute" style="font-size:12px;margin-top:2px;">
                  {isN6 ? '实时解析本机管理端口 (UDP 5646)，展示每台设备的系统版本与 NAT 类型' : '实时读取管理端口，每 2 秒自动刷新（仅展示）'}
                </div>
              </div>
              <div style="flex:1"></div>
              <input class="inp" style="width:230px;" placeholder={isN6 ? '搜索 IP / MAC / 系统 / NAT…' : '搜索虚拟 IP / MAC / 社区…'} bind:value={nodeQuery} />
            </div>

            <div class="card" style="overflow:hidden;">
              {#if isN6}
                <table class="tbl">
                  <thead>
                    <tr>
                      <th>虚拟 IP</th>
                      <th>公网地址 (IPv4/v6)</th>
                      <th>社区</th>
                      <th style="text-align:right;">社区 KB/s</th>
                      <th style="text-align:right;">24h / 30d</th>
                      <th>系统 / 版本</th>
                      <th style="text-align:right;">NAT 类型</th>
                    </tr>
                  </thead>
                  <tbody>
                    {#each filteredNodes as n (`n6-${n.macaddr || ''}-${n.ip4addr || ''}-${n.community || ''}`)}
                      <tr>
                        <td class="mono">
                          {#if n.is_relay}
                            <span class="pill-badge" style="margin-right:5px;padding:0 5px;">中继</span>
                          {/if}
                          {n.ip4addr || '-'}
                        </td>
                        <td class="mono mute" style="font-size:11.5px;">{n.sockaddr || '-'}</td>
                        <td><span style="font-size:12px;padding:2px 8px;border-radius:6px;background:var(--hover);">{n.community || '-'}</span></td>
                        <td class="mono tabular" style="text-align:right;color:var(--acc);font-weight:500;">{(n.comm_kbps || 0).toFixed(1)}</td>
                        <td class="mono mute tabular" style="text-align:right;font-size:11.5px;">{(n.comm_24h_gb || 0).toFixed(2)}G / {(n.comm_30d_gb || 0).toFixed(2)}G</td>
                        <td style="font-size:12px;"><span>{n.os || '-'}</span> <span class="mute mono">{n.version || ''}</span></td>
                        <td style="text-align:right;">
                          <span style="font-size:11.5px;padding:2px 8px;border-radius:6px;background:{(n.nat_type || '').toLowerCase().includes('sym') ? 'rgba(251,191,36,0.14)' : 'rgba(16,185,129,0.14)'};color:{(n.nat_type || '').toLowerCase().includes('sym') ? 'var(--warn)' : '#10b981'};">
                            {n.nat_type || '-'}
                          </span>
                        </td>
                      </tr>
                    {/each}
                  </tbody>
                </table>
              {:else}
                <table class="tbl">
                  <thead>
                    <tr>
                      <th style="width:42px;">状态</th>
                      <th>虚拟 IP</th>
                      <th>MAC 地址</th>
                      <th>公网地址</th>
                      <th>社区</th>
                      <th>协议</th>
                      <th style="text-align:right;">上次心跳</th>
                    </tr>
                  </thead>
                  <tbody>
                    {#each filteredNodes as n (`v3-${n.macaddr || ''}-${n.ip4addr || ''}-${n.community || ''}`)}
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
              {/if}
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
                <div style="font-size:17px;font-weight:600;display:flex;align-items:center;gap:10px;">
                  设置
                  <span class="pill-badge">{isN6 ? '当前：n2n6 专属配置' : '当前：n2n v3.1.1 配置'}</span>
                </div>
                <div class="mute" style="font-size:12px;margin-top:2px;">两个内核的参数独立保存至程序目录 config.json，切换互不覆盖</div>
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

            {#if isN6}
              <!-- n2n6 专属设置 -->
              <div>
                <div class="mute" style="font-size:12px;margin:0 0 8px 4px;">n2n6 双栈增强核心（需搭配 lucktu/n2n6 客户端）</div>
                <div class="card set-list">
                  <div class="set-row">
                    <div style="flex:1">
                      <div>主监听端口 (-l) <span class="ver-pill">重启生效</span></div>
                      <div class="mute" style="font-size:12px;margin-top:2px;">同时自动打开 {cfg.n2n6.udp_port + 1} 作为 NAT 类型探测端口，修改后建议一键放行防火墙</div>
                    </div>
                    <input class="inp mono" style="width:120px;text-align:right;" type="number" min="1" max="65534" value={cfg.n2n6.udp_port} onchange={(e) => updateN6Field('udp_port', +e.currentTarget.value, true)} />
                  </div>
                  <div class="set-row">
                    <div style="flex:1">
                      <div>IP 协议栈模式 (-4 / -6) <span class="ver-pill">重启生效</span></div>
                      <div class="mute" style="font-size:12px;margin-top:2px;">国内宽带推荐双栈，有公网 IPv6 时直连打洞成功率更高</div>
                    </div>
                    <div class="seg">
                      {#each [['dual', 'IPv4 + IPv6 双栈'], ['4', '仅 IPv4'], ['6', '仅 IPv6']] as [v, label]}
                        <button class={cfg.n2n6.ip_mode === v ? 'on' : ''} onclick={() => updateN6Field('ip_mode', v, true)}>{label}</button>
                      {/each}
                    </div>
                  </div>
                  <div class="set-row">
                    <div style="flex:1">
                      <div>客户端接入令牌 (-E) <span class="ver-pill">重启生效</span></div>
                      <div class="mute" style="font-size:12px;margin-top:2px;">设置后仅携带匹配令牌的客户端可接入，防止陌生人白嫖（留空不限制）</div>
                    </div>
                    <input class="inp mono" style="width:200px;text-align:right;" placeholder="留空不限制" value={cfg.n2n6.peer_token} onchange={(e) => updateN6Field('peer_token', e.currentTarget.value, true)} />
                  </div>
                  <div class="set-row">
                    <div style="flex:1">
                      <div>社区中继广播支持 (-Z) <span class="ver-pill">重启生效</span></div>
                      <div class="mute" style="font-size:12px;margin-top:2px;">允许社区内优质节点协助其他成员中继转发（默认开启）</div>
                    </div>
                    <button class="tg {cfg.n2n6.relay_advert ? 'on' : ''}" aria-label="中继广播" onclick={() => updateN6Field('relay_advert', !cfg.n2n6.relay_advert, true)}></button>
                  </div>
                  <div class="set-row">
                    <div style="flex:1">
                      <div>启用流量统计与限速配置 (-c) <span class="ver-pill">重启生效</span></div>
                      <div class="mute" style="font-size:12px;margin-top:2px;">在程序目录保存 n2n6_stats.dat，开启实时 KB/s 与 24h / 30d 流量统计</div>
                    </div>
                    <button class="tg {cfg.n2n6.stats_limit ? 'on' : ''}" aria-label="流量统计" onclick={() => updateN6Field('stats_limit', !cfg.n2n6.stats_limit, true)}></button>
                  </div>
                  <div class="set-row">
                    <div style="flex:1">
                      <div>兄弟超级节点互备 (-b / -B) <span class="ver-pill">重启生效</span></div>
                      <div class="mute" style="font-size:12px;margin-top:2px;">可选：填写另一台 n2n6 超级节点地址 (host:port) 与互备令牌</div>
                    </div>
                    <div style="display:flex;gap:8px;">
                      <input class="inp mono" style="width:150px;" placeholder="host:port" value={cfg.n2n6.brother_addr} onchange={(e) => updateN6Field('brother_addr', e.currentTarget.value, true)} />
                      <input class="inp mono" style="width:110px;" placeholder="互备令牌" value={cfg.n2n6.brother_token} onchange={(e) => updateN6Field('brother_token', e.currentTarget.value, true)} />
                    </div>
                  </div>
                </div>
              </div>
            {:else}
              <!-- v3 专属设置 -->
              <div>
                <div class="mute" style="font-size:12px;margin:0 0 8px 4px;">n2n v3.1.1 标准核心（兼容所有官方 n2n 3.x 客户端）</div>
                <div class="card set-list">
                  <div class="set-row">
                    <div style="flex:1">
                      <div>主端口 (UDP -p) <span class="ver-pill">重启生效</span></div>
                      <div class="mute" style="font-size:12px;margin-top:2px;">客户端 edge 连接此端口，修改后建议点击仪表盘“一键放行”更新防火墙</div>
                    </div>
                    <input class="inp mono" style="width:120px;text-align:right;" type="number" min="1" max="65535" value={cfg.udp_port} onchange={(e) => updateField('udp_port', +e.currentTarget.value, true)} />
                  </div>
                  <div class="set-row">
                    <div style="flex:1">
                      <div>管理端口 (-t) <span class="ver-pill">重启生效</span></div>
                      <div class="mute" style="font-size:12px;margin-top:2px;">仅监听本机 127.0.0.1，用于读取节点和状态（自动生成随机密码）</div>
                    </div>
                    <input class="inp mono" style="width:120px;text-align:right;" type="number" min="1024" max="65535" value={cfg.management_port} onchange={(e) => updateField('management_port', +e.currentTarget.value, true)} />
                  </div>
                  <div class="set-row">
                    <div style="flex:1">
                      <div>联邦名称 (-F) <span class="ver-pill">重启生效</span></div>
                      <div class="mute" style="font-size:12px;margin-top:2px;">留空使用默认值；多台超级节点互联时需保持一致</div>
                    </div>
                    <input class="inp mono" style="width:180px;text-align:right;" placeholder="*Federation" value={cfg.federation} onchange={(e) => updateField('federation', e.currentTarget.value, true)} />
                  </div>
                  <div class="set-row">
                    <div style="flex:1">
                      <div>自动分配 IP 范围 (-a) <span class="ver-pill">重启生效</span></div>
                      <div class="mute" style="font-size:12px;margin-top:2px;">客户端未指定固定 IP 时从此范围自动分配子网</div>
                    </div>
                    <input class="inp mono" style="width:240px;text-align:right;" value={cfg.auto_ip_range} onchange={(e) => updateField('auto_ip_range', e.currentTarget.value, true)} />
                  </div>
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
            {/if}

            <!-- 通用运行设置 -->
            <div>
              <div class="mute" style="font-size:12px;margin:0 0 8px 4px;">运行与退出</div>
              <div class="card set-list">
                <div class="set-row">
                  <div style="flex:1">
                    <div>打开软件时自动启动服务</div>
                    <div class="mute" style="font-size:12px;margin-top:2px;">手动打开软件后自动拉起当前选中的超级节点内核</div>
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
                    <div class="mute" style="font-size:12px;margin-top:2px;">记录内核的标准输出，便于排查客户端连接问题</div>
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
                <div style="font-size:14px;font-weight:600;">{appInfo.name} v{appInfo.version}（双核版）</div>
                <div class="mute" style="display:flex;align-items:center;gap:6px;">
                  <span>制作人：</span>
                  <button
                    style="border:none;background:none;padding:0;color:var(--acc);font-weight:600;cursor:pointer;font-family:inherit;font-size:12.5px;"
                    onclick={() => OpenAuthorGitHub()}
                    title="点击访问 GitHub 主页"
                  >{appInfo.author} (GitHub ↗)</button>
                </div>
                <div class="mute">标准核心：ntop n2n v{appInfo.v3_version}（静态编译，已合入 CVE-2026-136404 补丁）</div>
                <div class="mute">增强核心：lucktu n2n6 v{appInfo.n2n6_version}（IPv4/IPv6 双栈 · NAT 探测 · 流量统计）</div>
                <div class="mute mono" style="font-size:11.5px;user-select:text;">绿色目录：{appInfo.base_dir}</div>
              </div>
            </div>
          </div>
        {/if}
      </div>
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
