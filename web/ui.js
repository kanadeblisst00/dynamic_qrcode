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
export const actionNames = {
  press: '长按二维码',
  copy: '复制微信号',
  click: '点击链接',
}
export const actionLabel = (act) => actionNames[act] || act || ''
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
export const area = (name, label, v = '', placeholder = '', extra = '') =>
  `<label>${label}<textarea name="${name}" placeholder="${esc(placeholder)}" ${extra}>${esc(v)}</textarea></label>`
export function toggle(name, label, checked, extra = '') {
  return `<label class="check"><input type="checkbox" name="${name}" ${checked ? 'checked' : ''} ${extra}>${label}</label>`
}
export function switchRow(name, title, desc = '', checked = false, extra = '', tone = '') {
  return `<label class="switch-row${tone ? ' tone-' + tone : ''}"><span class="switch-copy"><b>${title}</b>${desc ? `<small>${desc}</small>` : ''}</span><span class="switch-control"><input type="checkbox" role="switch" name="${esc(name)}" ${checked ? 'checked' : ''} ${extra}><span class="switch-track" aria-hidden="true"></span></span></label>`
}
export function switchInline(name, label, checked = false, extra = '') {
  return `<label class="switch-inline"><span class="switch-control compact"><input type="checkbox" role="switch" name="${esc(name)}" ${checked ? 'checked' : ''} ${extra}><span class="switch-track" aria-hidden="true"></span></span><span class="switch-label">${label}</span></label>`
}
export function segmented(name, label, opts, v, cfg = {}) {
  const items = Array.isArray(opts)
    ? opts
    : Object.entries(opts).map(([value, text]) => ({ value, label: text }))
  const current = String(v ?? '')
  const { compact = false, className = '', roleAttr = '', disabled = false } = cfg
  return `<div class="field-group${className ? ' ' + className : ''}">${label ? `<span class="field-title">${label}</span>` : ''}<div class="seg-control${compact ? ' compact' : ''}" role="radiogroup"${name ? ` data-seg-for="${esc(name)}"` : ''}${roleAttr ? ` data-seg-role="${esc(roleAttr)}"` : ''}>${name ? `<input type="hidden" name="${esc(name)}" value="${esc(current)}"${disabled ? ' disabled' : ''}>` : ''}${items
    .map((it) => {
      const val = String(it.value ?? '')
      const on = val === current
      return `<button type="button" role="radio" class="seg-btn${on ? ' active' : ''}" aria-checked="${on ? 'true' : 'false'}" data-seg-val="${esc(val)}"${it.disabled || disabled ? ' disabled' : ''}>${it.icon ? icon(it.icon, 14) : ''}<span>${esc(it.label)}</span></button>`
    })
    .join('')}</div></div>`
}
export function radioCards(name, label, items, v, cols = 4) {
  const current = String(v ?? '')
  return `<div class="field-group">${label ? `<span class="field-title">${label}</span>` : ''}<div class="radio-cards cols-${cols}">${items
    .map((it) => {
      const val = String(it.value ?? '')
      const on = val === current
      return `<label class="radio-card${on ? ' selected' : ''}"><input type="radio" name="${esc(name)}" value="${esc(val)}" ${on ? 'checked' : ''}>${it.icon ? `<span class="rc-icon">${icon(it.icon, 16)}</span>` : ''}<span class="rc-copy"><b>${esc(it.title)}</b>${it.desc ? `<small>${esc(it.desc)}</small>` : ''}</span><span class="rc-check" aria-hidden="true">${icon('check', 13)}</span></label>`
    })
    .join('')}</div></div>`
}
export function chipSelect(name, label, opts, v, cfg = {}) {
  const items = Array.isArray(opts)
    ? opts
    : Object.entries(opts).map(([value, text]) => ({ value, label: text }))
  const current = String(v ?? '')
  const { className = '', roleAttr = '', disabled = false } = cfg
  return `<div class="field-group${className ? ' ' + className : ''}">${label ? `<span class="field-title">${label}</span>` : ''}<div class="chip-group" role="radiogroup"${name ? ` data-seg-for="${esc(name)}"` : ''}${roleAttr ? ` data-seg-role="${esc(roleAttr)}"` : ''}>${name ? `<input type="hidden" name="${esc(name)}" value="${esc(current)}"${disabled ? ' disabled' : ''}>` : ''}${items
    .map((it) => {
      const val = String(it.value ?? '')
      const on = val === current
      return `<button type="button" role="radio" class="chip-btn${on ? ' active' : ''}" aria-checked="${on ? 'true' : 'false'}" data-seg-val="${esc(val)}"${it.disabled || disabled ? ' disabled' : ''}>${it.icon ? icon(it.icon, 14) : ''}<span>${esc(it.label)}</span></button>`
    })
    .join('')}</div></div>`
}
export function unitField(name, label, v = 0, unit = '', cfg = {}) {
  const {
    min = 0,
    max = '',
    placeholder = '不限',
    presets = [],
    required = false,
    extra = '',
    hint = '',
  } = cfg
  const num = Number(v || 0)
  const displayVal = num > 0 ? String(num) : ''
  return `<div class="field-group unit-group"><label>${label}<span class="unit-input"><input name="${esc(name)}" type="number" min="${min}"${max !== '' ? ` max="${max}"` : ''} value="${esc(displayVal)}" placeholder="${esc(placeholder)}"${required ? ' required' : ''} ${extra}>${unit ? `<span class="unit-suffix">${esc(unit)}</span>` : ''}</span></label>${
    presets.length
      ? `<div class="preset-chips">${presets
          .map((p) => {
            const pVal = typeof p === 'object' ? p.value : p
            const pLbl = typeof p === 'object' ? p.label : p === 0 ? '不限' : String(p)
            const active = num === Number(pVal)
            return `<button type="button" class="preset-chip${active ? ' active' : ''}" data-preset-for="${esc(name)}" data-preset-val="${esc(pVal)}">${esc(pLbl)}</button>`
          })
          .join('')}</div>`
      : ''
  }${hint ? `<small class="field-hint">${hint}</small>` : ''}</div>`
}
export function timeRange(name, label, v = '', presets = ['09:00-18:00', '09:00-21:00', '08:30-22:00']) {
  const [start = '09:00', end = '18:00'] = /^\d{2}:\d{2}-\d{2}:\d{2}$/.test(v || '')
    ? v.split('-')
    : ['09:00', '18:00']
  return `<div class="field-group time-range-group" data-time-range="${esc(name)}">${label ? `<span class="field-title">${label}</span>` : ''}<input type="hidden" name="${esc(name)}" value="${esc(v || `${start}-${end}`)}"><div class="time-range-inputs"><input type="time" data-tr-start value="${esc(start)}" aria-label="开始时间"><span class="time-sep">至</span><input type="time" data-tr-end value="${esc(end)}" aria-label="结束时间"></div>${
    presets.length
      ? `<div class="preset-chips">${presets
          .map(
            (pr) =>
              `<button type="button" class="preset-chip${v === pr ? ' active' : ''}" data-tr-preset="${esc(pr)}">${esc(pr)}</button>`,
          )
          .join('')}</div>`
      : ''
  }</div>`
}
export function bindSmartControls(root) {
  if (!root || root.dataset.smartBound) return
  root.dataset.smartBound = '1'
  root.addEventListener('click', (e) => {
    const segBtn = e.target.closest('[data-seg-val]')
    if (segBtn && !segBtn.disabled) {
      const group = segBtn.closest('[role="radiogroup"]')
      if (group) {
        const val = segBtn.dataset.segVal ?? ''
        for (const b of $$('[data-seg-val]', group)) {
          const on = b === segBtn
          b.classList.toggle('active', on)
          b.setAttribute('aria-checked', on ? 'true' : 'false')
        }
        const hidden = $('input[type="hidden"]', group)
        if (hidden) {
          hidden.value = val
          hidden.dispatchEvent(new Event('change', { bubbles: true }))
        } else {
          group.dispatchEvent(new CustomEvent('segchange', { bubbles: true, detail: { value: val } }))
        }
      }
      return
    }
    const preset = e.target.closest('[data-preset-for]')
    if (preset && !preset.disabled) {
      const box = preset.closest('.unit-group')
      const inp = box && $(`input[name="${CSS.escape(preset.dataset.presetFor)}"]`, box)
      if (inp) {
        const pv = Number(preset.dataset.presetVal || 0)
        inp.value = pv > 0 ? String(pv) : ''
        for (const c of $$('[data-preset-for]', box)) {
          c.classList.toggle('active', c === preset)
        }
        inp.dispatchEvent(new Event('input', { bubbles: true }))
        inp.dispatchEvent(new Event('change', { bubbles: true }))
      }
      return
    }
    const trPreset = e.target.closest('[data-tr-preset]')
    if (trPreset && !trPreset.disabled) {
      const wrap = trPreset.closest('[data-time-range]')
      const [s, en] = trPreset.dataset.trPreset.split('-')
      if (wrap && s && en) {
        $('[data-tr-start]', wrap).value = s
        $('[data-tr-end]', wrap).value = en
        const hidden = $('input[type="hidden"]', wrap)
        if (hidden) {
          hidden.value = `${s}-${en}`
          hidden.dispatchEvent(new Event('change', { bubbles: true }))
        }
        for (const c of $$('[data-tr-preset]', wrap)) c.classList.toggle('active', c === trPreset)
      }
    }
  })
  root.addEventListener('input', (e) => {
    const unitGroup = e.target.closest('.unit-group')
    if (unitGroup && e.target.matches('input[type="number"]')) {
      const cur = Number(e.target.value || 0)
      for (const c of $$('[data-preset-for]', unitGroup)) {
        c.classList.toggle('active', Number(c.dataset.presetVal || 0) === cur)
      }
    }
    const trWrap = e.target.closest('[data-time-range]')
    if (trWrap && (e.target.matches('[data-tr-start]') || e.target.matches('[data-tr-end]'))) {
      const s = $('[data-tr-start]', trWrap)?.value || ''
      const en = $('[data-tr-end]', trWrap)?.value || ''
      const hidden = $('input[type="hidden"]', trWrap)
      const joined = s && en ? `${s}-${en}` : ''
      if (hidden) {
        hidden.value = joined
        hidden.dispatchEvent(new Event('change', { bubbles: true }))
      }
      for (const c of $$('[data-tr-preset]', trWrap)) {
        c.classList.toggle('active', c.dataset.trPreset === joined)
      }
    }
  })
  root.addEventListener('change', (e) => {
    if (e.target.matches('.radio-card input[type="radio"]')) {
      const wrap = e.target.closest('.radio-cards')
      if (wrap) {
        for (const card of $$('.radio-card', wrap)) {
          card.classList.toggle('selected', $('input', card)?.checked)
        }
      }
    }
  })
}
export const select = (name, label, opts, v, extra = '') =>
  `<label>${label}<select name="${name}" ${extra}>${Object.entries(opts)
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
  const id = $('#dialog')?.open ? 'picker' : 'dialog'
  const d = modal(
    esc(title || '图片预览'),
    `<div class="lightbox"><img src="${esc(src)}" alt="${esc(title)}"></div>`,
    null,
    '',
    id,
  )
  d.classList.add('lightbox-dialog')
}
export function setHiddenDisabled(el, hide) {
  if (!el) return
  el.hidden = !!hide
  for (const ctrl of $$('input, select, textarea, button', el)) {
    if (hide) {
      if (!ctrl.disabled) {
        ctrl.dataset.condDisabled = '1'
        ctrl.disabled = true
      }
    } else if (ctrl.dataset.condDisabled) {
      delete ctrl.dataset.condDisabled
      ctrl.disabled = false
    }
  }
}
export async function api(path, method = 'GET', data) {
  const upload = data instanceof FormData
  const res = await fetch('/api/' + path, {
    method,
    cache: 'no-store',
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
    if (form.hasAttribute('novalidate')) {
      const invalid = $(':invalid', form)
      if (invalid) {
        const pane = invalid.closest('[data-tab-pane]')
        if (pane && pane.hidden) {
          const dialog = form.closest('dialog')
          dialog?.switchTab?.(pane.dataset.tabPane)
        }
        invalid.focus()
        invalid.reportValidity()
        return
      }
    }
    const button = $('[type=submit]', form),
      error = $('.error', form)
    if (button.disabled) return
    button.disabled = true
    error.textContent = ''
    try {
      await fn(values(form), form)
    } catch (e) {
      error.textContent = e.message
      const body = $('.dialog-body', form)
      if (body) body.scrollTop = body.scrollHeight
    } finally {
      button.disabled = false
    }
  }
}
export function modal(title, body, submit, label = '保存', id = 'dialog', opts = {}) {
  const d = $('#' + id)
  document.body.append($('#toast'))
  const { size = '', subtitle = '', tabs = null, footerLeft = '' } = opts || {}
  d.className = size ? `dialog-${size}` : ''
  const hasTabs = Array.isArray(tabs) && tabs.length > 0
  const tabsHTML = hasTabs
    ? `<nav class="dialog-tabs" role="tablist">${tabs
        .map(
          (t, i) =>
            `<button type="button" role="tab" class="dialog-tab${i === 0 ? ' active' : ''}" aria-selected="${i === 0 ? 'true' : 'false'}" data-tab-btn="${esc(t.id)}"${t.hidden ? ' hidden' : ''}>${t.icon ? icon(t.icon, 15) : ''}<span>${esc(t.label)}</span><em class="tab-badge" data-tab-badge="${esc(t.id)}"${t.badge ? '' : ' hidden'}>${esc(t.badge || '')}</em></button>`,
        )
        .join('')}</nav>`
    : ''
  d.innerHTML = `<form${hasTabs ? ' novalidate' : ''}><header><div class="dialog-title"><h2>${title}</h2>${subtitle ? `<small>${subtitle}</small>` : ''}</div><button type="button" class="icon" data-close aria-label="关闭">${icon('close')}</button></header>${tabsHTML}<div class="dialog-body">${body}<div class="error" role="alert"></div></div>${submit ? `<footer><div class="footer-left">${footerLeft}</div><div class="footer-actions"><button type="button" data-close>取消</button><button class="primary" type="submit">${label}</button></div></footer>` : ''}</form>`
  $$('[data-close]', d).forEach((b) => (b.onclick = () => d.close()))
  d.onclick = (e) => {
    if (e.target === d) d.close()
  }
  d.onclose = () => {
    d.className = ''
    delete d.switchTab
    delete d.setTabBadge
    delete d.setTabHidden
    if (d.contains($('#toast'))) document.body.append($('#toast'))
  }
  if (hasTabs) {
    const switchTab = (tabId) => {
      const btn = $(`[data-tab-btn="${CSS.escape(tabId)}"]`, d)
      if (!btn || btn.hidden) return
      for (const b of $$('[data-tab-btn]', d)) {
        const on = b === btn
        b.classList.toggle('active', on)
        b.setAttribute('aria-selected', on ? 'true' : 'false')
      }
      for (const pane of $$('[data-tab-pane]', d)) {
        pane.hidden = pane.dataset.tabPane !== tabId
      }
      const bodyEl = $('.dialog-body', d)
      if (bodyEl) bodyEl.scrollTop = 0
      d.dispatchEvent(new CustomEvent('tabchange', { detail: { id: tabId } }))
    }
    d.switchTab = switchTab
    d.setTabBadge = (tabId, text) => {
      const el = $(`[data-tab-badge="${CSS.escape(tabId)}"]`, d)
      if (!el) return
      const s = String(text ?? '')
      el.textContent = s
      el.hidden = !s
    }
    d.setTabHidden = (tabId, isHidden) => {
      const btn = $(`[data-tab-btn="${CSS.escape(tabId)}"]`, d)
      const pane = $(`[data-tab-pane="${CSS.escape(tabId)}"]`, d)
      if (btn) btn.hidden = !!isHidden
      if (pane && isHidden) pane.hidden = true
      if (isHidden && btn?.classList.contains('active')) {
        const firstVisible = $('[data-tab-btn]:not([hidden])', d)
        if (firstVisible) switchTab(firstVisible.dataset.tabBtn)
      }
    }
    for (const b of $$('[data-tab-btn]', d)) {
      b.onclick = () => switchTab(b.dataset.tabBtn)
    }
  }
  bindSmartControls($('.dialog-body', d))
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
  const bar = $('.batch-bar', container)
  const all = $('[data-batch-all]', container)
  const del = $('[data-batch-del]', container)
  const clear = $('[data-batch-clear]', container)
  const count = $('[data-batch-count]', container)
  const items = () => $$('[data-batch-item]', container)
  const sync = () => {
    const list = items()
    const checked = list.filter((el) => el.checked)
    const hasSel = checked.length > 0
    if (bar) bar.classList.toggle('active', hasSel)
    if (count) count.textContent = hasSel ? `已选 ${checked.length} 项` : ''
    if (del) {
      del.disabled = !hasSel
      del.hidden = !hasSel
    }
    if (clear) clear.hidden = !hasSel
    if (all) {
      all.disabled = list.length === 0
      all.checked = list.length > 0 && checked.length === list.length
      all.indeterminate = hasSel && checked.length < list.length
    }
  }
  container.onchange = (e) => {
    if (e.target === all) items().forEach((el) => (el.checked = all.checked))
    if (e.target === all || e.target.matches('[data-batch-item]')) sync()
  }
  if (clear)
    clear.onclick = () => {
      items().forEach((el) => (el.checked = false))
      sync()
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
  `<div class="batch-bar"><label class="check"><input type="checkbox" data-batch-all>${allLabel}</label><small data-batch-count></small><div class="batch-actions"><button type="button" class="link" data-batch-clear hidden>取消选择</button><button type="button" class="danger" data-batch-del disabled hidden>${icon('trash', 15)}${delLabel}</button></div></div>`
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
let resumeCleanup = null
export function stopPageResume() {
  if (resumeCleanup) {
    resumeCleanup()
    resumeCleanup = null
  }
}
export function onPageResume(anchorEl, fn, minIntervalMs = 5000) {
  stopPageResume()
  if (!anchorEl) return
  let lastRunAt = Date.now()
  let running = false
  const trigger = async () => {
    if (!anchorEl.isConnected) return stopPageResume()
    if (document.hidden || $('dialog[open]') || running) return
    if (Date.now() - lastRunAt < minIntervalMs) return
    running = true
    lastRunAt = Date.now()
    try {
      await fn()
      if (anchorEl.isConnected) lastRunAt = Date.now()
    } catch {
      // Background resume refresh stays silent on transient errors.
    } finally {
      running = false
    }
  }
  const onVisible = () => {
    if (document.visibilityState === 'visible') trigger()
  }
  const onFocus = () => {
    trigger()
  }
  document.addEventListener('visibilitychange', onVisible)
  window.addEventListener('focus', onFocus)
  resumeCleanup = () => {
    document.removeEventListener('visibilitychange', onVisible)
    window.removeEventListener('focus', onFocus)
  }
}
window.addEventListener('unhandledrejection', (e) => {
  toast(e.reason?.message || '操作失败')
})
