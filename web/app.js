import {
  $,
  $$,
  esc,
  api,
  post,
  icon,
  brand,
  names,
  badge,
  bindForm,
  toast,
  empty,
  modal,
  deltaBadge,
  themeButtonHTML,
  bindThemeToggles,
  onPageResume,
  stopPageResume,
} from './ui.js'
import { edit, projectRows, projectList, descriptions, syncNavCounts } from './projects.js'
import { toolsPage } from './tools.js'
import { analyticsPage, bigScreenPage, stopBigScreen, renderTrendSVG, bindTrendTooltips } from './analytics.js'

const app = $('#app')
const groups = [
  ['', ['home', 'analytics', 'screen']],
  ['活码管理', ['group', 'service', 'channel', 'short']],
  ['运营服务', ['assets', 'api']],
  ['系统管理', ['members', 'settings']],
]
let generation = 0
function setDrawer(open) {
  $('.workspace')?.classList.toggle('open', open)
  document.body.classList.toggle('drawer-open', open)
}
window.addEventListener('keydown', (e) => {
  if (e.key === 'Escape') setDrawer(false)
})
function auth(state, page, token) {
  setDrawer(false)
  const modes = {
    setup: ['创建管理员账号', '首次使用，请设置工作台的登录信息。', '创建并进入工作台'],
    login: ['欢迎回来', '登录码枢，统一调度你的活码与短链流量。', '登录工作台'],
    register: ['加入工作台', '填写账号与邮箱，注册后即可登录工作台。', '注册账号'],
    forgot: ['找回密码', '请输入注册邮箱，重置链接有效期为 15 分钟。', '发送重置链接'],
    reset: ['设置新密码', '完成后，其他设备将退出登录。', '更新密码'],
  }
  const op = !state.Ready ? 'setup' : Object.hasOwn(modes, page) && (page !== 'register' || state.AllowRegister) ? page : 'login'
  const [title, note, submit] = modes[op]
  document.title = title + ' · 码枢'
  const input = (n, text, i, type = 'text', placeholder = text) =>
    `<label>${text}<span class="input">${icon(i)}<input type="${type}" name="${n}" placeholder="${placeholder}" required autocomplete="${type === 'password' ? (op === 'login' ? 'current-password' : 'new-password') : n === 'Email' ? 'email' : 'username'}">${type === 'password' ? `<button type="button" class="icon" id="show" aria-label="显示或隐藏密码">${icon('eye')}</button>` : ''}</span></label>`
  app.innerHTML = `<main class="auth"><section class="intro">${brand}<div class="intro-body"><img class="orbit" src="/web/orbit.svg" alt=""><h1>一码为枢，智联万千流量。</h1><p>动态活码分流、多域短链路由与实时访问洞察，尽在一个精工工作台。</p><div class="intro-pillars"><span>动态活码分流</span><span>智能短链路由</span><span>实时地域洞察</span></div></div><div class="intro-foot"><i></i> 码枢 Mashu &nbsp;·&nbsp; 智能活码与流量路由中枢</div></section>
 <section class="entry"><div class="auth-tools">${themeButtonHTML('top-theme')}</div><div class="auth-card"><form><div class="eyebrow"><i></i> ${op === 'setup' ? '初始化工作台' : '账号中心'}</div><h1>${title}</h1><p>${note}</p>
 ${['login', 'register', 'setup'].includes(op) ? input('Name', '账号', 'account', 'text', '请输入账号') : ''}
 ${['register', 'setup', 'forgot'].includes(op) ? input('Email', '邮箱', 'mail', 'email', '请输入邮箱地址') : ''}
 ${op !== 'forgot' ? input('Password', '密码', 'lock', 'password', op === 'login' ? '请输入密码' : '10 至 72 字节') : ''}
 ${op === 'setup' && state.SetupToken ? input('Token', '初始化口令', 'codes') : ''}
 <div class="error" role="alert"></div><button class="primary" type="submit">${submit} ${icon('arrow')}</button>
 <div class="spread">${op === 'login' ? `${state.AllowRegister ? '<a href="#register">注册账号</a>' : ''}<a href="#forgot">忘记密码？</a>` : op === 'setup' ? '<small>此账号可管理成员、权限和系统配置。</small>' : '<a href="#login">返回登录</a>'}</div></form></div></section></main>`
  bindThemeToggles(app)
  const showBtn = $('#show')
  if (showBtn) {
    showBtn.setAttribute('aria-pressed', 'false')
    showBtn.onclick = () => {
      const el = $('[name=Password]')
      const showing = el.type === 'password'
      el.type = showing ? 'text' : 'password'
      showBtn.setAttribute('aria-pressed', String(showing))
      showBtn.classList.toggle('active', showing)
    }
  }
  bindForm($('form'), async (v) => {
    if (op === 'reset') v.Token = token
    const result = await post('auth/' + op, v)
    if (op === 'forgot') {
      toast(result.Message)
      return
    }
    if (op === 'login' && token && /^[\w-]+$/.test(token)) {
      location.replace('/s/' + token)
      return
    }
    history.replaceState(null, '', '/#home')
    await render()
  })
}
function dashboard(c) {
  const { user, allowed } = c
  const modules = Object.keys(descriptions).filter(allowed)
  const shortcuts = modules.slice(0, 4)
  let period = '7'
  let metric = 'Hits'
  let homeMutationSeq = 0
  let lastSnapshot = JSON.stringify([c.projects || [], c.stats || null])

  const openCreator = () => {
    const d = modal(
      '新建项目',
      `<div class="grid choices">${modules.map((k, i) => `<button type="button" data-create="${k}">${badge(k, i)}<span>${names[k]}<small>${descriptions[k]}</small></span></button>`).join('')}</div>`,
      null,
      '',
      'dialog',
      { size: 'medium', subtitle: '选择要创建的项目类型' },
    )
    $$('[data-create]', d).forEach((el) => (el.onclick = () => edit(c, el.dataset.create)))
  }

  const drawDashboard = () => {
    if (!c.main.isConnected) return
    const { stats, projects } = c
    const today = stats.Days.at(-1) || { Hits: 0, Visitors: 0, Actions: 0 }
    const yesterday = stats.Days.at(-2) || { Hits: 0, Visitors: 0, Actions: 0 }
    const live = projects.filter(
      (p) => !p.Disabled && (!p.Expires || p.Expires > Date.now() / 1000),
    ).length
    const totals = projects.reduce((n, p) => n + p.Hits, 0)
    const metrics = [
      ['今日访问', today.Hits, 'scan', '次', deltaBadge(today.Hits, yesterday.Hits)],
      ['今日独立 IP', today.Visitors, 'members', '个', deltaBadge(today.Visitors, yesterday.Visitors)],
      ['累计访问', totals, 'chart', '次', `<small class="metric-delta flat">共 ${projects.length} 个项目</small>`],
      ['运行中项目', live, 'group', '个', `<small class="metric-delta flat">停用/过期 ${Math.max(0, projects.length - live)} 个</small>`],
    ]
    const quotaHint =
      !user.Admin && (user.LinkQuota > 0 || user.MaxVisits > 0 || user.Quota > 0)
        ? ` · 配额：${user.LinkQuota ? `总项目 ${projects.length}/${user.LinkQuota}` : '总项目不限'}${user.MaxVisits ? ` · 单项目上限 ${user.MaxVisits} 次` : ''}${user.Quota ? ` · 群活码上限 ${user.Quota} 个` : ''}`
        : ''
    const legendText =
      period === '24' || metric === 'Hits' ? '访问次数' : metric === 'Visitors' ? '独立 IP' : '互动次数'

    c.main.innerHTML = `<section class="hero"><div><div class="eyebrow"><i></i> 实时运行中 · 调度概览</div><h1>你好，${esc(user.Name)}</h1><p>${projects.length ? `当前托管 ${projects.length} 个路由项目，今日已调度 ${today.Hits} 次访问${quotaHint}。` : '从创建第一个活码或短链接开始' + quotaHint + '。'}</p>
 <div class="hero-actions">${modules.length ? `<button id="new">${icon('plus')} 新建项目</button>` : ''}<a class="btn ghost-btn" href="#screen">${icon('screen', 16)} 数据大屏</a><a class="btn ghost-btn" href="#analytics">${icon('analytics', 16)} 访问统计</a></div></div><img src="/web/orbit.svg" alt=""></section>
 <div class="metrics">${metrics.map(([title, n, k, u, sub], i) => `<section class="panel metric-c${i % 4}"><div class="metric-head"><small>${title}</small>${badge(k, i)}</div><strong>${n.toLocaleString()} <em>${u}</em></strong>${sub}</section>`).join('')}</div>
 <div class="overview"><section class="panel trend"><div class="spread toolbar"><h2>访问趋势</h2><div class="actions"><div class="segments" id="home-metric"><button data-metric="Hits" class="${metric === 'Hits' ? 'selected' : ''}">访问</button><button data-metric="Visitors" class="${metric === 'Visitors' ? 'selected' : ''}">独立 IP</button><button data-metric="Actions" class="${metric === 'Actions' ? 'selected' : ''}">互动</button></div><div class="segments" id="home-range"><button data-range="24" class="${period === '24' ? 'selected' : ''}">今天</button><button class="${period === '7' ? 'selected' : ''}" data-range="7">7 天</button><button data-range="30" class="${period === '30' ? 'selected' : ''}">30 天</button></div></div></div><div class="legend"><i></i><span id="home-legend">${legendText}</span></div><div id="chart">${renderTrendSVG(stats, period, period === '24' ? 'Hits' : metric)}</div></section>
 <section class="panel quick"><h2>快捷创建</h2>${shortcuts.map((k, i) => `<button data-create="${k}">${badge(k, i)}<span>${names[k]}<small>${descriptions[k]}</small></span>${icon('arrow', 17)}</button>`).join('') || empty('暂无创建权限')}</section></div>
 <section class="panel recent"><div class="spread"><h2>最近更新</h2><small>最近 5 个项目</small></div><div id="rows"></div></section>`
    projectRows(c, projects.slice(0, 5))
    bindTrendTooltips(c.main)
    if ($('#new')) $('#new').onclick = openCreator
    if (!projects.length && modules.length) {
      $('#rows', c.main).innerHTML = `${empty('还没有托管项目', '点击上方「新建项目」或右侧快捷创建，一分钟完成路由配置。')}<div class="empty-actions"><button type="button" class="primary" id="empty-create">${icon('plus', 16)}立即创建第一个项目</button></div>`
      $('#empty-create', c.main).onclick = openCreator
    }
    const redrawTrend = () => {
      $('#home-legend').textContent =
        period === '24' || metric === 'Hits' ? '访问次数' : metric === 'Visitors' ? '独立 IP' : '互动次数'
      $('#chart').innerHTML = renderTrendSVG(c.stats, period, period === '24' ? 'Hits' : metric)
      bindTrendTooltips($('#chart', c.main))
    }
    $$('#home-range [data-range]').forEach(
      (el) =>
        (el.onclick = () => {
          $('#home-range .selected').classList.remove('selected')
          el.classList.add('selected')
          period = el.dataset.range
          redrawTrend()
        }),
    )
    $$('#home-metric [data-metric]').forEach(
      (el) =>
        (el.onclick = () => {
          $('#home-metric .selected').classList.remove('selected')
          el.classList.add('selected')
          metric = el.dataset.metric
          if (period === '24') {
            period = '7'
            $('#home-range .selected').classList.remove('selected')
            $('#home-range [data-range="7"]').classList.add('selected')
          }
          redrawTrend()
        }),
    )
    $$('[data-create]', c.main).forEach((el) => (el.onclick = () => edit(c, el.dataset.create)))
  }

  c.onProjectsChange = () => {
    homeMutationSeq++
    lastSnapshot = JSON.stringify([c.projects || [], c.stats || null])
    syncNavCounts(c.projects)
    if (!$('#rows', c.main)?.isConnected || !c.projects.length) return
    projectRows(c, c.projects.slice(0, 5))
  }

  drawDashboard()

  onPageResume(c.main, async () => {
    const seq = homeMutationSeq
    const [nextProjects, nextStats] = await Promise.all([api('projects'), api('stats?lite=1')])
    if (!c.main.isConnected || seq !== homeMutationSeq || $('dialog[open]')) return
    const nextSnap = JSON.stringify([nextProjects || [], nextStats || null])
    c.projects = nextProjects
    c.stats = nextStats
    if (nextSnap !== lastSnapshot) {
      lastSnapshot = nextSnap
      syncNavCounts(c.projects)
      drawDashboard()
    }
  })
}
async function render() {
  stopBigScreen()
  stopPageResume()
  setDrawer(false)
  const id = ++generation
  let [page, token] = location.hash.slice(1).split('/')
  const state = await api('state')
  if (id !== generation) return
  const user = state.User
  if (!user || page === 'reset') return auth(state, page, token)
  const allowed = (k) =>
    user.Admin ||
    ['home', 'analytics', 'screen', 'account'].includes(k) ||
    user.Modules.split(',').includes(k)
  if (!Object.hasOwn(names, page) || !allowed(page)) page = 'home'
  const [projects, stats] = await Promise.all([
    page === 'home' || Object.hasOwn(descriptions, page) ? api('projects') : [],
    page === 'home' ? api('stats?lite=1') : null,
  ])
  if (id !== generation) return
  const kindCounts = Object.create(null)
  if (Array.isArray(projects)) {
    for (const p of projects) kindCounts[p.Kind] = (kindCounts[p.Kind] || 0) + 1
  }
  const nav = groups
    .map(([title, items]) => {
      const list = items.filter(allowed)
      if (!list.length) return ''
      return (
        (title ? `<small>${title}</small>` : '') +
        list
          .map((k) => {
            const count = Object.hasOwn(descriptions, k) && projects?.length ? kindCounts[k] || 0 : 0
            return `<a href="#${k}" class="${page === k ? 'active' : ''}">${icon(k)}<span>${names[k]}</span>${count ? `<em class="nav-count">${count}</em>` : ''}</a>`
          })
          .join('')
      )
    })
    .join('')
  document.title = names[page] + ' · 码枢'
  const mobileGroups = [
    ['活码', 'group', groups[1][1]],
    ['服务', 'analytics', ['analytics', 'screen', ...groups[2][1], ...groups[3][1], 'account']],
  ]
  const currentGroup =
    page === 'home'
      ? []
      : (mobileGroups.find(([, , items]) => items.includes(page))?.[2] || []).filter(allowed)
  const subnav =
    currentGroup.length >= 2
      ? `<div class="subnav" aria-label="模块切换">${currentGroup
          .map((k) => `<a href="#${k}" class="${page === k ? 'active' : ''}">${names[k]}</a>`)
          .join('')}</div>`
      : ''
  const tabbar = [
    `<a href="#home" class="${page === 'home' ? 'active' : ''}">${icon('home', 20)}<span>工作台</span></a>`,
    ...mobileGroups.map(([label, ic, items]) => {
      const list = items.filter(allowed)
      if (!list.length) return ''
      const active = list.includes(page)
      const href = active ? page : list[0]
      return `<a href="#${href}" class="${active ? 'active' : ''}">${icon(ic, 20)}<span>${label}</span></a>`
    }),
    `<button type="button" id="tab-menu">${icon('menu', 20)}<span>菜单</span></button>`,
  ].join('')
  app.innerHTML = `<div class="workspace"><div id="shade"></div><aside><div class="aside-head">${brand}<button type="button" class="icon" id="menu-close" aria-label="关闭菜单">${icon('close')}</button></div><nav>${nav}</nav>
 <a class="profile" href="#account"><b>${esc(user.Name.slice(0, 1).toUpperCase())}</b><span>${esc(user.Name)}<small>${user.Admin ? '管理员' : '团队成员'}</small></span>${icon('settings', 16)}</a></aside>
 <div class="content"><div class="top"><button class="icon" id="menu" aria-label="菜单">${icon('menu')}</button><span class="crumb-root">码枢工作台</span><em>/</em><b>${names[page]}</b>
 <div class="date">${icon('calendar', 16)}${new Date().toLocaleDateString('zh-CN', { year: 'numeric', month: 'long', day: 'numeric' })}</div>
 <div class="top-actions">${themeButtonHTML('top-theme')}${page !== 'screen' ? `<a class="btn top-screen" href="#screen">${icon('screen', 15)}<span>数据大屏</span></a>` : ''}<button class="icon" id="refresh" title="刷新">${icon('refresh', 17)}</button><button class="icon" id="logout" title="退出登录">${icon('logout', 17)}</button></div></div>${subnav}
 <main id="main"></main></div><nav class="tabbar" aria-label="底部导航">${tabbar}</nav></div>`
  bindThemeToggles(app)
  $('.subnav .active')?.scrollIntoView({ inline: 'center', block: 'nearest' })
  $('#logout').onclick = async () => {
    await post('auth/logout')
    history.replaceState(null, '', '/#login')
    render()
  }
  $('#menu').onclick = () => setDrawer(true)
  $('#tab-menu').onclick = () => setDrawer(true)
  $('#menu-close').onclick = () => setDrawer(false)
  $('#shade').onclick = () => setDrawer(false)
  $$('aside nav a,.profile').forEach((el) => (el.onclick = () => setDrawer(false)))
  $('#refresh').onclick = async () => {
    const btn = $('#refresh')
    btn.classList.add('spinning')
    try {
      await render()
    } finally {
      btn.classList.remove('spinning')
    }
  }
  const c = { state, user, projects, stats, page, allowed, main: $('#main'), refresh: render }
  if (page === 'home') dashboard(c)
  else if (page === 'analytics') await analyticsPage(c)
  else if (page === 'screen') await bigScreenPage(c)
  else if (Object.hasOwn(descriptions, page)) projectList(c)
  else await toolsPage(c)
}
window.onhashchange = () => {
  stopBigScreen()
  stopPageResume()
  $$('dialog[open]').forEach((d) => d.close())
  window.scrollTo(0, 0)
  render()
}
render().catch((e) => {
  app.innerHTML = `<div class="loading">${esc(e.message)} <button id="retry">重试</button></div>`
  $('#retry').onclick = () => location.reload()
})
