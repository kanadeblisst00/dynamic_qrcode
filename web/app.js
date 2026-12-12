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
} from './ui.js'
import { edit, projectRows, projectList, descriptions } from './projects.js'
import { toolsPage } from './tools.js'

const app = $('#app')
const groups = [
  ['', ['home']],
  ['活码管理', ['group', 'service', 'channel', 'short']],
  ['推广内容', ['share', 'shop', 'external', 'frame', 'collection', 'codes']],
  ['工作空间', ['assets', 'api', 'members', 'settings']],
]
let generation = 0
function auth(state, page, token) {
  const modes = {
    setup: ['创建管理员账号', '首次使用，请设置工作台的登录信息。', '创建并进入工作台'],
    login: ['欢迎回来', '登录引流宝，管理你的推广项目。', '登录工作台'],
    register: ['加入工作台', '使用管理员发放的邀请码注册账号。', '注册账号'],
    forgot: ['找回密码', '请输入注册邮箱，重置链接有效期为 15 分钟。', '发送重置链接'],
    reset: ['设置新密码', '完成后，其他设备将退出登录。', '更新密码'],
  }
  const op = !state.Ready ? 'setup' : Object.hasOwn(modes, page) ? page : 'login'
  const [title, note, submit] = modes[op]
  const input = (n, text, i, type = 'text', placeholder = text) =>
    `<label>${text}<span class="input">${icon(i)}<input type="${type}" name="${n}" placeholder="${placeholder}" required autocomplete="${type === 'password' ? (op === 'login' ? 'current-password' : 'new-password') : n === 'Email' ? 'email' : 'username'}">${type === 'password' ? `<button type="button" class="icon" id="show" aria-label="显示或隐藏密码">${icon('eye')}</button>` : ''}</span></label>`
  app.innerHTML = `<main class="auth"><section class="intro">${brand}<div class="intro-body"><img class="orbit" src="/web/orbit.svg" alt=""><h1>一个入口，连接更多可能。</h1><p>活码分流、短链管理与访问洞察，尽在一个工作台。</p></div><div class="intro-foot"><i></i> 引流宝 &nbsp; / &nbsp; 私域运营工作台</div></section>
 <section class="entry">${brand}<form><div class="eyebrow"><i></i> ${op === 'setup' ? '初始化工作台' : '账号中心'}</div><h1>${title}</h1><p>${note}</p>
 ${['login', 'register', 'setup'].includes(op) ? input('Name', '账号', 'account', 'text', '请输入账号') : ''}
 ${['register', 'setup', 'forgot'].includes(op) ? input('Email', '邮箱', 'mail', 'email', '请输入邮箱地址') : ''}
 ${op !== 'forgot' ? input('Password', '密码', 'lock', 'password', op === 'login' ? '请输入密码' : '10 至 72 字节') : ''}
 ${op === 'register' || (op === 'setup' && state.SetupToken) ? input('Token', op === 'setup' ? '初始化口令' : '邀请码', 'codes') : ''}
 <div class="error" role="alert"></div><button class="primary" type="submit">${submit} ${icon('arrow')}</button>
 <div class="spread">${op === 'login' ? '<a href="#register">邀请码注册</a><a href="#forgot">忘记密码？</a>' : op === 'setup' ? '<small>此账号可管理成员、权限和系统配置。</small>' : '<a href="#login">返回登录</a>'}${op === 'register' && state.BuyURL ? `<a href="${esc(state.BuyURL)}" target="_blank" rel="noopener">购买邀请码 ↗</a>` : ''}</div></form></section></main>`
  if ($('#show'))
    $('#show').onclick = () => {
      const el = $('[name=Password]')
      el.type = el.type === 'text' ? 'password' : 'text'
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
function graph(stats, period) {
  const data =
    period === '24'
      ? stats.Hours.map((v, i) => ({ Date: i + '时', Hits: v }))
      : stats.Days.slice(-Number(period))
  const max = Math.max(4, ...data.map((d) => d.Hits)),
    top = Math.ceil(max / 4) * 4
  const label = (i) => data[i].Date.slice(-5).replace('-', '/')
  const points = data.map((d, i) => [(i * 600) / (data.length - 1), 150 - (d.Hits * 144) / top])
  const path = points.map(([x, y], i) => (i ? 'L' : 'M') + x + ',' + y).join(' ')
  const ticks = period === '7' ? 7 : 6
  return `<div class="graph"><div class="axis">${[4, 3, 2, 1, 0].map((v) => `<span>${(v * top) / 4}</span>`).join('')}</div><svg viewBox="-6 0 612 158" preserveAspectRatio="none"><defs><linearGradient x1="0" x2="0" y1="0" y2="1" id="fill"><stop stop-color="#455af3" stop-opacity=".23"/><stop offset="1" stop-color="#455af3" stop-opacity=".02"/></linearGradient></defs>
 ${[0, 1, 2, 3, 4].map((v) => `<path d="M0 ${6 + v * 36}h600" stroke="#dfe5f1" stroke-dasharray="4,5"/>`).join('')}
 <path fill="url(#fill)" d="${path} L600,150 H0Z"/><path d="${path}" fill="none" stroke="#465cf4" stroke-width="2.6" stroke-linejoin="round"/>
 ${points.map(([x, y], i) => `<circle cx="${x}" cy="${y}" r="4" stroke="#465cf4" stroke-width="2" fill="white"><title>${label(i)} · ${data[i].Hits} 次</title></circle>`).join('')}</svg></div>
 <div class="axis-x">${Array.from({ length: ticks }, (_, i) => `<span>${label(Math.round((i * (data.length - 1)) / (ticks - 1)))}</span>`).join('')}</div>`
}
function dashboard(c) {
  const { user, stats, projects, allowed } = c,
    today = stats.Days.at(-1)
  const modules = Object.keys(descriptions).filter(allowed)
  const live = projects.filter(
    (p) => !p.Disabled && (!p.Expires || p.Expires > Date.now() / 1000),
  ).length
  const totals = projects.reduce((n, p) => n + p.Hits, 0)
  const metrics = [
    ['今日访问', today.Hits, 'scan', '次'],
    ['今日独立 IP', today.Visitors, 'members', '个'],
    ['累计访问', totals, 'chart', '次'],
    ['运行中项目', live, 'group', '个'],
  ]
  const shortcuts = modules.slice(0, 4)
  c.main.innerHTML = `<section class="hero"><div><div class="eyebrow"><i></i> 运营概览</div><h1>你好，${esc(user.Name)}</h1><p>${projects.length ? `你有 ${projects.length} 个推广项目，今天已获得 ${today.Hits} 次访问。` : '从创建第一个活码或短链接开始。'}</p>
 ${modules.length ? `<button id="new">${icon('plus')} 新建项目</button>` : ''}</div><img src="/web/orbit.svg" alt=""></section>
 <div class="metrics">${metrics.map(([title, n, k, u], i) => `<section class="panel">${badge(k, i)}<div><small>${title}</small><strong>${n.toLocaleString()} <em>${u}</em></strong></div></section>`).join('')}</div>
 <div class="overview"><section class="panel trend"><div class="spread"><h2>访问趋势</h2><div class="segments"><button data-range="24">今天</button><button class="selected" data-range="7">7 天</button><button data-range="30">30 天</button></div></div><div class="legend"><i></i>访问次数</div><div id="chart">${graph(stats, '7')}</div></section>
 <section class="panel quick"><h2>快捷创建</h2>${shortcuts.map((k, i) => `<button data-create="${k}">${badge(k, i)}<span>${names[k]}<small>${descriptions[k]}</small></span>${icon('arrow', 17)}</button>`).join('') || empty('暂无创建权限')}</section></div>
 <section class="panel recent"><div class="spread"><h2>最近更新</h2><small>最近 5 个项目</small></div><div id="rows"></div></section>`
  projectRows(c, projects.slice(0, 5))
  if ($('#new'))
    $('#new').onclick = () => {
      const d = modal(
        '新建项目',
        `<div class="grid choices">${modules.map((k, i) => `<button type="button" data-create="${k}">${badge(k, i)}<span>${names[k]}<small>${descriptions[k]}</small></span></button>`).join('')}</div>`,
      )
      $$('[data-create]', d).forEach((el) => (el.onclick = () => edit(c, el.dataset.create)))
    }
  $$('[data-range]').forEach(
    (el) =>
      (el.onclick = () => {
        $('.segments .selected').classList.remove('selected')
        el.classList.add('selected')
        $('#chart').innerHTML = graph(stats, el.dataset.range)
      }),
  )
  $$('[data-create]', c.main).forEach((el) => (el.onclick = () => edit(c, el.dataset.create)))
}
async function render() {
  const id = ++generation
  let [page, token] = location.hash.slice(1).split('/')
  const state = await api('state')
  if (id !== generation) return
  const user = state.User
  if (!user || page === 'reset') return auth(state, page, token)
  const allowed = (k) =>
    user.Admin || ['home', 'account'].includes(k) || user.Modules.split(',').includes(k)
  if (!Object.hasOwn(names, page) || !allowed(page)) page = 'home'
  const [projects, stats] = await Promise.all([
    page === 'home' || Object.hasOwn(descriptions, page) ? api('projects') : [],
    page === 'home' ? api('stats') : null,
  ])
  if (id !== generation) return
  const nav = groups
    .map(([title, items]) => {
      const list = items.filter(allowed)
      if (!list.length) return ''
      return (
        (title ? `<small>${title}</small>` : '') +
        list
          .map(
            (k) =>
              `<a href="#${k}" class="${page === k ? 'active' : ''}">${icon(k)}${names[k]}</a>`,
          )
          .join('')
      )
    })
    .join('')
  document.title = names[page] + ' · 引流宝'
  app.innerHTML = `<div class="workspace"><div id="shade"></div><aside>${brand}<nav>${nav}</nav>
 <a class="profile" href="#account"><b>${esc(user.Name.slice(0, 1).toUpperCase())}</b><span>${esc(user.Name)}<small>${user.Admin ? '管理员' : '团队成员'}</small></span>${icon('settings', 16)}</a></aside>
 <div class="content"><div class="top"><button class="icon" id="menu" aria-label="菜单">${icon('menu')}</button><span>运营中心</span><em>/</em><b>${names[page]}</b>
 <div class="date">${icon('calendar', 16)}${new Date().toLocaleDateString('zh-CN', { year: 'numeric', month: 'long', day: 'numeric' })}</div>
 <button class="icon" id="refresh" title="刷新">${icon('refresh', 17)}</button><button class="icon" id="logout" title="退出登录">${icon('logout', 17)}</button></div>
 <main id="main"></main></div></div>`
  $('#logout').onclick = async () => {
    await post('auth/logout')
    history.replaceState(null, '', '/#login')
    render()
  }
  $('#menu').onclick = () => $('.workspace').classList.add('open')
  $('#shade').onclick = () => $('.workspace').classList.remove('open')
  $$('nav a,.profile').forEach((el) => (el.onclick = $('#shade').onclick))
  $('#refresh').onclick = render
  const c = { state, user, projects, stats, page, allowed, main: $('#main'), refresh: render }
  if (page === 'home') dashboard(c)
  else if (Object.hasOwn(descriptions, page)) projectList(c)
  else await toolsPage(c)
}
window.onhashchange = () => {
  $$('dialog[open]').forEach((d) => d.close())
  window.scrollTo(0, 0)
  render()
}
render().catch((e) => {
  app.innerHTML = `<div class="loading">${esc(e.message)} <button id="retry">重试</button></div>`
  $('#retry').onclick = () => location.reload()
})
