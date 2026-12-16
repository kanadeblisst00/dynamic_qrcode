export const $ = (s, el = document) => el.querySelector(s)
export const $$ = (s, el = document) => [...el.querySelectorAll(s)]
export const esc = (x) =>
  String(x ?? '').replace(
    /[&<>"']/g,
    (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c],
  )
export const names = {
  home: '工作台',
  analytics: '访问统计',
  screen: '数据大屏',
  group: '群活码',
  service: '客服码',
  channel: '渠道码',
  short: '短网址',
  assets: '素材库',
  api: '开放 API',
  members: '成员权限',
  settings: '系统设置',
  account: '我的账号',
}
export const platformNames = {
  wechat: '微信',
  douyin: '抖音',
  qq: 'QQ',
  weibo: '微博',
  alipay: '支付宝',
  dingtalk: '钉钉',
  kuaishou: '快手',
  xiaohongshu: '小红书',
  zhihu: '知乎',
  baidu: '百度',
  Browser: '其他浏览器',
  Edge: 'Edge',
  Chrome: 'Chrome',
  Safari: 'Safari',
  Firefox: 'Firefox',
  UC: 'UC 浏览器',
  QQBrowser: 'QQ 浏览器',
}
export const platformLabel = (app) => platformNames[app] || app || '未知'
export const deviceLabel = (dev) =>
  dev === 'Mac' ? 'macOS' : dev === 'Other' ? '其他设备' : dev || '未知'
export const icon = (name, size = 19) =>
  `<svg aria-hidden="true" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><use href="/web/icons.svg#${name}"/></svg>`
export const brand = `<div class="brand"><img alt="" src="/web/mark.svg"><span class="brand-text"><b>码枢</b><small>MASHU</small></span></div>`
export const badge = (k, i = 0) => `<span class="badge c${i % 5}">${icon(k, 21)}</span>`
export const fmt = (ts) =>
  ts ? new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false }) : '长期有效'
export const iso = (ts) =>
  ts
    ? new Date((ts - new Date(ts * 1000).getTimezoneOffset() * 60) * 1000)
        .toISOString()
        .slice(0, 16)
    : ''
export const unix = (s) => (s ? Math.floor(new Date(s).getTime() / 1000) : 0)
export const field = (name, label, v = '', type = 'text', extra = '') =>
  `<label>${label}<input name="${name}" type="${type}" value="${esc(v)}" ${extra}></label>`
export const area = (name, label, v = '', placeholder = '') =>
  `<label>${label}<textarea name="${name}" placeholder="${esc(placeholder)}">${esc(v)}</textarea></label>`
export function toggle(name, label, checked, extra = '') {
  return `<label class="check"><input type="checkbox" name="${name}" ${checked ? 'checked' : ''} ${extra}>${label}</label>`
}
export const select = (name, label, opts, v) =>
  `<label>${label}<select name="${name}">${Object.entries(opts)
    .map(
      ([k, text]) => `<option value="${esc(k)}" ${k == v ? 'selected' : ''}>${esc(text)}</option>`,
    )
    .join('')}</select></label>`
export const lines = (s) =>
  s
    .split(/\r?\n/)
    .map((x) => x.trim())
    .filter(Boolean)
export const values = (form) => Object.fromEntries(new FormData(form))
export const empty = (s, desc = '') =>
  `<div class="empty">${badge('collection')}<b>${s}</b><span>${desc}</span></div>`
export const heading = (title, desc, actions = '') =>
  `<div class="heading"><div><h1>${title}</h1><p>${desc}</p></div><div class="actions">${actions}</div></div>`
let timeout
function getTopHost() {
  return $('dialog[open]#confirm') || $('dialog[open]#picker') || $('dialog[open]') || document.body
}
export function toast(text, type = 'info') {
  const t = $('#toast')
  const host = getTopHost()
  host.append(t)
  t.className = `toast-${type}`
  t.hidden = false
  t.textContent = text
  clearTimeout(timeout)
  timeout = setTimeout(() => (t.hidden = true), 3200)
}
export async function copy(text) {
  try {
    await navigator.clipboard.writeText(text)
    toast('已复制到剪贴板', 'ok')
    return true
  } catch {
    try {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.setAttribute('readonly', '')
      ta.style.cssText = 'position:fixed;left:-9999px;top:0;opacity:0'
      getTopHost().append(ta)
      ta.select()
      const ok = document.execCommand('copy')
      ta.remove()
      if (ok) {
        toast('已复制到剪贴板', 'ok')
        return true
      }
    } catch {}
    prompt('请复制以下内容', text)
    return false
  }
}
export function confirmModal(title, message, confirmLabel = '确认', danger = true) {
  const d = $('#confirm')
  if (!d) return Promise.resolve(confirm(message))
  d.className = 'confirm-dialog'
  d.innerHTML = `<form method="dialog"><header><h2>${esc(title)}</h2><button type="button" class="icon" data-cancel aria-label="关闭">${icon('close')}</button></header><div class="dialog-body"><p class="confirm-msg">${esc(message)}</p></div><footer><button type="button" data-cancel>取消</button><button type="submit" class="${danger ? 'danger-btn' : 'primary'}">${esc(confirmLabel)}</button></footer></form>`
  return new Promise((resolve) => {
    let settled = false
    const finish = (val) => {
      if (settled) return
      settled = true
      d.onclose = null
      if (d.open) d.close()
      resolve(val)
    }
    $$('[data-cancel]', d).forEach((b) => (b.onclick = () => finish(false)))
    $('form', d).onsubmit = (e) => {
      e.preventDefault()
      finish(true)
    }
    d.onclose = () => finish(false)
    if (!d.open) d.showModal()
  })
}
export function formatBytes(bytes) {
  const n = Number(bytes || 0)
  if (n < 1024) return n + ' B'
  if (n < 1024 * 1024) return (n / 1024).toFixed(1).replace(/\.0$/, '') + ' KB'
  return (n / (1024 * 1024)).toFixed(2).replace(/\.?0+$/, '') + ' MB'
}
export function deltaBadge(curr, prev) {
  const c = Number(curr || 0)
  const p = Number(prev || 0)
  if (p === 0 && c === 0) return '<small class="metric-delta flat">与昨日持平</small>'
  if (p === 0) return `<small class="metric-delta up">昨日 0 · 新增 ${c}</small>`
  const diff = c - p
  if (diff === 0) return `<small class="metric-delta flat">昨日 ${p} · 持平</small>`
  const pct = Math.round((Math.abs(diff) * 100) / p)
  const cls = diff > 0 ? 'up' : 'down'
  const sign = diff > 0 ? '+' : '-'
  return `<small class="metric-delta ${cls}">昨日 ${p} · ${sign}${pct}%</small>`
}
export function bindCodeCopy(root = document) {
  for (const btn of $$('[data-copy-code]', root)) {
    btn.onclick = async () => {
      const pre = btn.closest('.code-block')?.querySelector('pre')
      if (!pre) return
      const ok = await copy(pre.textContent)
      if (!ok) return
      const orig = btn.innerHTML
      btn.textContent = '已复制'
      btn.disabled = true
      setTimeout(() => {
        if (btn.isConnected) {
          btn.innerHTML = orig
          btn.disabled = false
        }
      }, 1500)
    }
  }
}
export function showLightBox(src, title = '') {
  const d = modal(
    esc(title || '图片预览'),
    `<div class="lightbox"><img src="${esc(src)}" alt="${esc(title)}"></div>`,
  )
  d.classList.add('lightbox-dialog')
}
export async function api(path, method = 'GET', data) {
  const upload = data instanceof FormData
  const res = await fetch('/api/' + path, {
    method,
    headers: { 'X-YLB': '1', ...(upload ? {} : { 'Content-Type': 'application/json' }) },
    body: upload ? data : JSON.stringify(data),
  })
  const json = await res.json().catch(() => null)
  if (res.status === 401 && !path.startsWith('auth/') && document.querySelector('.workspace')) {
    location.replace('/#login')
    location.reload()
  }
  if (!res.ok || json === null) throw Error(json?.error || '服务响应异常，请刷新后核对操作结果')
  return json
}
export const post = (path, data = {}) => api(path, 'POST', data)
export function bindForm(form, fn) {
  form.onsubmit = async (e) => {
    e.preventDefault()
    const button = $('[type=submit]', form),
      error = $('.error', form)
    if (button.disabled) return
    button.disabled = true
    error.textContent = ''
    try {
      await fn(values(form), form)
    } catch (e) {
      error.textContent = e.message
      error.scrollIntoView({ block: 'nearest' })
    } finally {
      button.disabled = false
    }
  }
}
export function modal(title, body, submit, label = '保存', id = 'dialog') {
  const d = $('#' + id)
  document.body.append($('#toast'))
  d.className = ''
  d.innerHTML = `<form><header><h2>${title}</h2><button type="button" class="icon" data-close aria-label="关闭">${icon('close')}</button></header><div class="dialog-body">${body}<div class="error" role="alert"></div></div>${submit ? `<footer><button type="button" data-close>取消</button><button class="primary" type="submit">${label}</button></footer>` : ''}</form>`
  $$('[data-close]', d).forEach((b) => (b.onclick = () => d.close()))
  d.onclick = (e) => {
    if (e.target === d) d.close()
  }
  d.onclose = () => {
    d.className = ''
    if (d.contains($('#toast'))) document.body.append($('#toast'))
  }
  if (!d.open) d.showModal()
  if (!submit) $('form', d).onsubmit = (e) => e.preventDefault()
  else
    bindForm($('form', d), async (v, f) => {
      await submit(v, f)
      if (d.contains(f)) d.close()
    })
  return d
}
export function secret(title, text) {
  const d = modal(
    title,
    `<p>请立即保存，关闭后无法再次查看完整内容。</p><pre>${esc(text)}</pre><button type="button" class="primary" id="save-token">复制</button>`,
  )
  $('#save-token', d).onclick = () => copy(text)
}
export function bindBatch(container, onDelete) {
  const all = $('[data-batch-all]', container)
  const del = $('[data-batch-del]', container)
  const count = $('[data-batch-count]', container)
  const items = () => $$('[data-batch-item]', container)
  const sync = () => {
    const list = items()
    const checked = list.filter((el) => el.checked)
    if (count) count.textContent = checked.length ? `已选 ${checked.length} 项` : '可勾选批量操作'
    if (del) del.disabled = checked.length === 0
    if (all) {
      all.disabled = list.length === 0
      all.checked = list.length > 0 && checked.length === list.length
      all.indeterminate = checked.length > 0 && checked.length < list.length
    }
  }
  container.onchange = (e) => {
    if (e.target === all) items().forEach((el) => (el.checked = all.checked))
    if (e.target === all || e.target.matches('[data-batch-item]')) sync()
  }
  if (del)
    del.onclick = async () => {
      const selected = items()
        .filter((el) => el.checked)
        .map((el) => el.value)
      if (!selected.length) return
      del.disabled = true
      try {
        await onDelete(selected)
      } catch (e) {
        toast(e.message)
      } finally {
        sync()
      }
    }
  sync()
  return sync
}
export const formatRegion = (province, city, sep = ' · ') => {
  const p = province || '未知'
  return city && city !== p ? p + sep + city : p
}
export const batchBar = (allLabel = '全选', delLabel = '批量删除') =>
  `<div class="batch-bar"><label class="check"><input type="checkbox" data-batch-all>${allLabel}</label><small data-batch-count></small><button type="button" class="danger" data-batch-del disabled>${icon('trash', 15)}${delLabel}</button></div>`
export function csvCell(v) {
  const s = String(v ?? '')
  const safe = /^[=+\-@\t\r]/.test(s) ? "'" + s : s
  return '"' + safe.replace(/"/g, '""') + '"'
}
const THEME_KEY = 'mashu-theme'
export function getTheme() {
  if (document.documentElement.dataset.theme === 'dark') return 'dark'
  try {
    return localStorage.getItem(THEME_KEY) === 'dark' ? 'dark' : 'light'
  } catch {
    return 'light'
  }
}
export function syncThemeButtons(root = document) {
  const dark = getTheme() === 'dark'
  for (const btn of $$('[data-theme-toggle]', root)) {
    btn.setAttribute('aria-pressed', String(dark))
    const label = dark ? '切换为浅色主题' : '切换为深色主题'
    btn.setAttribute('title', label)
    btn.setAttribute('aria-label', label)
    btn.innerHTML = `${icon(dark ? 'sun' : 'moon', 15)}<span>${dark ? '浅色' : '深色'}</span>`
  }
}
export function applyTheme(theme, persist = true) {
  const next = theme === 'dark' ? 'dark' : 'light'
  document.documentElement.dataset.theme = next
  const meta = $('meta[name="theme-color"]')
  if (meta) meta.content = next === 'dark' ? '#0b1017' : '#f4f2ed'
  if (persist) {
    try {
      localStorage.setItem(THEME_KEY, next)
    } catch {}
  }
  syncThemeButtons()
  return next
}
export function toggleTheme() {
  return applyTheme(getTheme() === 'dark' ? 'light' : 'dark')
}
export function themeButtonHTML(extraClass = '') {
  const dark = getTheme() === 'dark'
  const label = dark ? '切换为浅色主题' : '切换为深色主题'
  const cls = extraClass ? `theme-toggle ${extraClass}` : 'theme-toggle'
  return `<button type="button" class="${cls}" data-theme-toggle title="${label}" aria-label="${label}" aria-pressed="${dark}">${icon(dark ? 'sun' : 'moon', 15)}<span>${dark ? '浅色' : '深色'}</span></button>`
}
export function bindThemeToggles(root = document) {
  syncThemeButtons(root)
  for (const btn of $$('[data-theme-toggle]', root)) {
    btn.onclick = () => toggleTheme()
  }
}
window.addEventListener('storage', (e) => {
  if (e.key === THEME_KEY && (e.newValue === 'dark' || e.newValue === 'light')) {
    applyTheme(e.newValue, false)
  }
})
window.addEventListener('unhandledrejection', (e) => {
  toast(e.reason?.message || '操作失败')
})
