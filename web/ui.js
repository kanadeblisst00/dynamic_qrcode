export const $ = (s, el = document) => el.querySelector(s)
export const $$ = (s, el = document) => [...el.querySelectorAll(s)]
export const esc = (x) =>
  String(x ?? '').replace(
    /[&<>"']/g,
    (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c],
  )
export const names = {
  home: '工作台',
  group: '群活码',
  service: '客服码',
  channel: '渠道码',
  short: '短网址',
  share: '分享卡片',
  shop: '淘宝客',
  external: '微信外链',
  frame: '嵌入页面',
  collection: '图文合集',
  codes: '卡密管理',
  assets: '素材库',
  api: '开放 API',
  members: '成员权限',
  settings: '系统设置',
  account: '我的账号',
}
export const icon = (name, size = 19) =>
  `<svg aria-hidden="true" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><use href="/web/icons.svg#${name}"/></svg>`
export const brand = `<div class="brand"><img alt="" src="/web/mark.svg">引流宝</div>`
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
export const toggle = (name, label, checked) =>
  `<label class="check"><input type="checkbox" name="${name}" ${checked ? 'checked' : ''}>${label}</label>`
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
export function toast(text) {
  const t = $('#toast')
  const host = $('dialog[open]#picker') || $('dialog[open]') || document.body
  host.append(t)
  t.hidden = false
  t.textContent = text
  clearTimeout(timeout)
  timeout = setTimeout(() => (t.hidden = true), 3200)
}
export async function copy(text) {
  try {
    await navigator.clipboard.writeText(text)
    toast('已复制到剪贴板')
  } catch {
    prompt('请复制以下内容', text)
  }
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
  d.innerHTML = `<form><header><h2>${title}</h2><button type="button" class="icon" data-close aria-label="关闭">${icon('close')}</button></header><div class="dialog-body">${body}<div class="error" role="alert"></div></div>${submit ? `<footer><button type="button" data-close>取消</button><button class="primary" type="submit">${label}</button></footer>` : ''}</form>`
  $$('[data-close]', d).forEach((b) => (b.onclick = () => d.close()))
  d.onclose = () => {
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
window.addEventListener('unhandledrejection', (e) => {
  toast(e.reason.message || '操作失败')
})
