import {
  $,
  $$,
  esc,
  api,
  icon,
  names,
  badge,
  fmt,
  empty,
  heading,
  toast,
  formatRegion,
  platformLabel,
  deviceLabel,
  actionLabel,
  csvCell,
  themeButtonHTML,
  bindThemeToggles,
  onPageResume,
} from './ui.js'

let gradSeq = 0

function smoothPath(pts) {
  if (!pts.length) return ''
  if (pts.length === 1) return `M${pts[0][0]},${pts[0][1]}`
  let d = `M${pts[0][0].toFixed(2)},${pts[0][1].toFixed(2)}`
  for (let i = 0; i < pts.length - 1; i++) {
    const p0 = pts[i - 1] || pts[i]
    const p1 = pts[i]
    const p2 = pts[i + 1]
    const p3 = pts[i + 2] || p2
    const cx1 = p1[0] + (p2[0] - p0[0]) / 6
    const cx2 = p2[0] - (p3[0] - p1[0]) / 6
    let cy1 = p1[1] + (p2[1] - p0[1]) / 6
    let cy2 = p2[1] - (p3[1] - p1[1]) / 6
    const minY = Math.min(p1[1], p2[1])
    const maxY = Math.max(p1[1], p2[1])
    cy1 = Math.max(minY, Math.min(maxY, cy1))
    cy2 = Math.max(minY, Math.min(maxY, cy2))
    d += ` C${cx1.toFixed(2)},${cy1.toFixed(2)} ${cx2.toFixed(2)},${cy2.toFixed(2)} ${p2[0].toFixed(2)},${p2[1].toFixed(2)}`
  }
  return d
}

export function renderTrendSVG(stats, period, metric = 'Hits') {
  const is24 = period === '24'
  const data = is24
    ? (stats.Hours || []).map((v, i) => ({ Date: i + '时', Hits: v, Visitors: v, Actions: 0 }))
    : (stats.Days || []).slice(-Number(period || 30))
  if (!data.length) return empty('暂无趋势数据')
  const dual = metric === 'Dual' && !is24
  const val = (d) => (dual ? Math.max(d.Hits || 0, d.Visitors || 0) : d[metric] || 0)
  const max = Math.max(4, ...data.map(val))
  const top = Math.ceil(max / 4) * 4
  const label = (i) => (is24 ? data[i].Date : data[i].Date.slice(-5).replace('-', '/'))
  const pts = (key) =>
    data.map((d, i) => [(i * 600) / Math.max(1, data.length - 1), 150 - ((d[key] || 0) * 144) / top])
  const mainKey = dual ? 'Hits' : metric
  const mainPts = pts(mainKey)
  const mainPath = smoothPath(mainPts)
  const secPts = dual ? pts('Visitors') : []
  const secPath = smoothPath(secPts)
  const ticks = period === '7' ? 7 : 6
  const gradId = `fill-${++gradSeq}`
  const metricClass = `trend-${String(metric).toLowerCase()}`
  const metaPoints = data.map((d, i) => ({
    l: label(i),
    h: d.Hits || 0,
    v: d.Visitors || 0,
    a: d.Actions || 0,
    x: +(mainPts[i][0] / 600).toFixed(4),
    y: +(mainPts[i][1] / 158).toFixed(4),
    sy: dual ? +(secPts[i][1] / 158).toFixed(4) : null,
  }))

  return `<div class="graph ${metricClass}" data-dual="${dual ? '1' : '0'}" data-is24="${is24 ? '1' : '0'}" data-metric="${esc(mainKey)}" data-points='${esc(JSON.stringify(metaPoints))}'><div class="axis">${[4, 3, 2, 1, 0].map((v) => `<span>${(v * top) / 4}</span>`).join('')}</div><div class="chart-stage"><svg viewBox="0 0 600 158" preserveAspectRatio="none"><defs><linearGradient x1="0" x2="0" y1="0" y2="1" id="${gradId}"><stop offset="0%" style="stop-color:var(--chart-line);stop-opacity:var(--chart-fill-start)"/><stop offset="100%" style="stop-color:var(--chart-line);stop-opacity:var(--chart-fill-end)"/></linearGradient></defs>
  ${[0, 1, 2, 3, 4].map((v) => `<path class="chart-grid" vector-effect="non-scaling-stroke" d="M0 ${6 + v * 36}h600" stroke-dasharray="4,5"/>`).join('')}
  <path fill="url(#${gradId})" d="${mainPath} L600,150 H0Z"/><path class="chart-line" vector-effect="non-scaling-stroke" d="${mainPath}" fill="none" stroke-width="2.4" stroke-linejoin="round" stroke-linecap="round"/>
  ${dual ? `<path class="chart-sec" vector-effect="non-scaling-stroke" d="${secPath}" fill="none" stroke-width="2" stroke-dasharray="5,4" stroke-linejoin="round" stroke-linecap="round"/>` : ''}</svg><div class="chart-guide" hidden></div><div class="chart-dot-live" hidden></div>${dual ? '<div class="chart-dot-live sec" hidden></div>' : ''}<div class="chart-tip" hidden></div></div></div>
  <div class="axis-x">${Array.from({ length: ticks }, (_, i) => `<span>${label(Math.round((i * (data.length - 1)) / (ticks - 1)))}</span>`).join('')}</div>`
}

export function bindTrendTooltips(root = document) {
  for (const graph of $$('.graph[data-points]', root)) {
    const stage = $('.chart-stage', graph)
    const guide = $('.chart-guide', stage)
    const dotMain = $('.chart-dot-live:not(.sec)', stage)
    const dotSec = $('.chart-dot-live.sec', stage)
    const tip = $('.chart-tip', stage)
    if (!stage || !guide || !dotMain || !tip) continue
    let pts = []
    try {
      pts = JSON.parse(graph.dataset.points || '[]')
    } catch {}
    if (!pts.length) continue
    const dual = graph.dataset.dual === '1'
    const is24 = graph.dataset.is24 === '1'
    const metric = graph.dataset.metric || 'Hits'

    const hide = () => {
      guide.hidden = true
      dotMain.hidden = true
      if (dotSec) dotSec.hidden = true
      tip.hidden = true
    }

    const showAt = (clientX) => {
      const rect = stage.getBoundingClientRect()
      if (!rect.width) return
      const ratio = Math.max(0, Math.min(1, (clientX - rect.left) / rect.width))
      const idx = Math.min(pts.length - 1, Math.max(0, Math.round(ratio * (pts.length - 1))))
      const p = pts[idx]
      const leftPct = p.x * 100
      guide.hidden = false
      guide.style.left = leftPct + '%'
      dotMain.hidden = false
      dotMain.style.left = leftPct + '%'
      dotMain.style.top = p.y * 100 + '%'
      if (dotSec && p.sy !== null) {
        dotSec.hidden = false
        dotSec.style.left = leftPct + '%'
        dotSec.style.top = p.sy * 100 + '%'
      }
      tip.hidden = false
      if (dual) {
        tip.innerHTML = `<b>${esc(p.l)}</b><span>访问 ${p.h.toLocaleString()}</span><span>独立 IP ${p.v.toLocaleString()}</span><span>互动 ${p.a.toLocaleString()}</span>`
      } else if (is24) {
        tip.innerHTML = `<b>${esc(p.l)}</b><span>访问 ${p.h.toLocaleString()} 次</span>`
      } else if (metric === 'Visitors') {
        tip.innerHTML = `<b>${esc(p.l)}</b><span>独立 IP ${p.v.toLocaleString()}</span><span>总访问 ${p.h.toLocaleString()}</span>`
      } else if (metric === 'Actions') {
        tip.innerHTML = `<b>${esc(p.l)}</b><span>互动 ${p.a.toLocaleString()} 次</span><span>访问 ${p.h.toLocaleString()}</span>`
      } else {
        tip.innerHTML = `<b>${esc(p.l)}</b><span>访问 ${p.h.toLocaleString()}</span><span>独立 IP ${p.v.toLocaleString()}</span>`
      }
      tip.classList.toggle('align-right', p.x > 0.68)
      tip.classList.toggle('align-left', p.x < 0.25)
      tip.style.left = leftPct + '%'
    }

    stage.onpointermove = (e) => showAt(e.clientX)
    stage.onclick = (e) => showAt(e.clientX)
    stage.onpointerleave = hide
  }
}

export function renderDonutSVG(items, labelFn = (x) => x, filterKey = '') {
  const list = (items || []).filter((x) => x.Count > 0)
  const total = list.reduce((n, x) => n + x.Count, 0)
  if (!total) return empty('暂无分布数据')
  const top = list.slice(0, 6)
  if (list.length > 6) {
    const rest = list.slice(6).reduce((n, x) => n + x.Count, 0)
    const restVis = list.slice(6).reduce((n, x) => n + (x.Visitors || 0), 0)
    top.push({ Name: '其他', Count: rest, Visitors: restVis, _rest: true })
  }
  const r = 44
  const c = 2 * Math.PI * r
  let offset = 0
  const arcs = top
    .map((item, i) => {
      const pct = item.Count / total
      const dash = pct * c
      const seg = `<circle data-idx="${i}" cx="60" cy="60" r="${r}" fill="none" style="stroke:var(--chart-${i % 7})" stroke-width="18" stroke-dasharray="${dash} ${c}" stroke-dashoffset="${-offset}" transform="rotate(-90 60 60)"><title>${esc(labelFn(item.Name))} · ${item.Count} 次 (${Math.round(pct * 100)}%)</title></circle>`
      offset += dash
      return seg
    })
    .join('')
  return `<div class="donut-wrap"><svg class="donut" viewBox="0 0 120 120"><circle class="donut-track" cx="60" cy="60" r="${r}" fill="none" stroke-width="18"/>${arcs}<text x="60" y="57" text-anchor="middle" class="donut-val">${total.toLocaleString()}</text><text x="60" y="73" text-anchor="middle" class="donut-sub">总访问</text></svg>
  <div class="donut-legend">${top
    .map(
      (item, i) =>
        `<div class="legend-row ${filterKey && !item._rest ? 'clickable' : ''}" data-idx="${i}" ${filterKey && !item._rest ? `data-filter-key="${esc(filterKey)}" data-filter-val="${esc(item.Name)}" title="点击筛选 ${esc(labelFn(item.Name))}"` : ''}><i style="background:var(--chart-${i % 7})"></i><span>${esc(labelFn(item.Name))}</span><b>${item.Count} <small>${Math.round((item.Count * 100) / total)}%</small></b></div>`,
    )
    .join('')}</div></div>`
}

export function renderBarsHTML(items, labelFn = (x) => x, limit = 10, filterKey = '') {
  const list = (items || []).slice(0, limit)
  if (!list.length) return empty('暂无统计数据')
  const total = (items || []).reduce((n, x) => n + x.Count, 0) || 1
  const max = Math.max(1, ...list.map((x) => x.Count))
  return `<div class="bars">${list
    .map((item, i) => {
      const pct = Math.round((item.Count * 100) / total)
      const width = Math.max(4, Math.round((item.Count * 100) / max))
      const rawVal = item.FilterVal ?? item.Name ?? ''
      const clickable = filterKey && rawVal && rawVal !== '未知'
      return `<div class="bar-item ${clickable ? 'clickable' : ''}" ${clickable ? `data-filter-key="${esc(filterKey)}" data-filter-val="${esc(rawVal)}" title="点击筛选 ${esc(labelFn(item))}"` : ''}><div class="spread"><span>${esc(labelFn(item))}</span><b>${item.Count.toLocaleString()} <small>${pct}% · ${item.Visitors || 0} IP</small></b></div><div class="bar-track"><div class="bar-fill" style="width:${width}%;background:var(--chart-${i % 7})"></div></div></div>`
    })
    .join('')}</div>`
}

function buildQuery(params) {
  const q = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v !== '' && v !== undefined && v !== null) q.set(k, String(v))
  }
  const s = q.toString()
  return s ? '?' + s : ''
}

async function loadMembers(c) {
  if (!c.user.Admin) return []
  try {
    const adminData = await api('manage')
    return adminData.Users || []
  } catch {
    return []
  }
}

const scopeParams = (state) =>
  state.scope === 'all' ? { scope: 'all' } : state.user ? { user: state.user } : {}

function scopeSelectHTML(id, state, members, allLabel, mineLabel, prefix = '') {
  return `<select id="${id}" aria-label="统计范围">
    <option value="all" ${state.scope === 'all' ? 'selected' : ''}>${allLabel}</option>
    <option value="mine" ${!state.scope && !state.user ? 'selected' : ''}>${mineLabel}</option>
    ${members.map((u) => `<option value="u:${u.ID}" ${state.user == u.ID ? 'selected' : ''}>${prefix}${esc(u.Name)}</option>`).join('')}
  </select>`
}

function bindScopeSelect(el, state, onChange) {
  if (!el) return
  el.onchange = (e) => {
    const val = e.target.value
    if (val === 'all') {
      state.scope = 'all'
      state.user = ''
    } else if (val === 'mine') {
      state.scope = ''
      state.user = ''
    } else {
      state.scope = ''
      state.user = val.slice(2)
    }
    onChange()
  }
}

function regionItemsFor(stats, tab, sep = ' · ') {
  if (tab !== 'cities') return stats.Provinces || []
  return (stats.Cities || []).map((x) => ({
    Name: formatRegion(x.Province, x.City, sep),
    FilterVal: x.City || x.Province || '',
    Count: x.Count,
    Visitors: x.Visitors,
  }))
}

export async function analyticsPage(c) {
  const state = {
    days: 30,
    period: '30',
    metric: 'Hits',
    scope: c.user.Admin ? 'all' : '',
    user: '',
    regionTab: 'provinces',
    page: 1,
    filters: { slug: '', ip: '', device: '', app: '', province: '' },
  }
  let reqSeq = 0
  let visitSeq = 0
  let lastStatsJson = ''
  let lastVisitsJson = ''
  const members = await loadMembers(c)
  if (!c.main.isConnected) return

  const hasPendingFilterDraft = () => {
    const form = $('#visit-filters', c.main)
    if (!form) return false
    if (document.activeElement?.closest('#visit-filters')) return true
    const fd = new FormData(form)
    return ['ip', 'slug', 'province', 'device', 'app'].some(
      (k) => String(fd.get(k) || '').trim() !== state.filters[k],
    )
  }

  const activeFilterCount = () => Object.values(state.filters).filter((v) => String(v || '').trim() !== '').length

  const activeFilterChips = () => {
    const labels = {
      ip: ['IP', (v) => v],
      slug: ['短码', (v) => v],
      province: ['地区', (v) => v],
      device: ['设备', deviceLabel],
      app: ['平台', platformLabel],
    }
    const items = Object.entries(state.filters)
      .filter(([, v]) => String(v || '').trim() !== '')
      .map(
        ([k, v]) =>
          `<button type="button" class="filter-chip" data-clear-filter="${esc(k)}" title="移除筛选">${labels[k][0]}: <b>${esc(labels[k][1](v))}</b> ${icon('close', 12)}</button>`,
      )
    return items.length ? `<div class="active-filters">${items.join('')}<button type="button" class="link" id="reset-filters-inline">清空全部</button></div>` : ''
  }

  function renderVisitsPanel(visits) {
    const fCount = activeFilterCount()
    return `<div class="spread toolbar"><h2>IP 地址访问记录 <small>共 ${visits.Total} 条${fCount ? ` · 已启用 ${fCount} 项筛选` : ''}</small></h2></div>
      <form class="filter-bar" id="visit-filters">
        <input name="ip" placeholder="IP 地址" value="${esc(state.filters.ip)}">
        <input name="slug" placeholder="项目短码" value="${esc(state.filters.slug)}">
        <input name="province" placeholder="省份或城市" value="${esc(state.filters.province)}">
        <select name="device">
          <option value="">全部设备</option>
          ${['iOS', 'Android', 'Windows', 'Mac', 'Linux', 'Other']
            .map((d) => `<option value="${d}" ${state.filters.device === d ? 'selected' : ''}>${deviceLabel(d)}</option>`)
            .join('')}
        </select>
        <select name="app">
          <option value="">全部平台</option>
          ${['wechat', 'douyin', 'qq', 'kuaishou', 'xiaohongshu', 'zhihu', 'weibo', 'alipay', 'dingtalk', 'baidu', 'Chrome', 'Safari', 'Edge', 'Firefox', 'UC', 'QQBrowser', 'Browser']
            .map((a) => `<option value="${a}" ${state.filters.app === a ? 'selected' : ''}>${platformLabel(a)}</option>`)
            .join('')}
        </select>
        <button type="submit" class="primary">筛选</button>
        ${fCount ? '<button type="button" id="reset-filters">重置</button>' : ''}
      </form>
      ${activeFilterChips()}
      <div class="table-wrap">${
        visits.Items.length
          ? `<table class="data-table"><thead><tr><th>时间</th><th>IP 地址</th><th>归属省市</th><th>设备</th><th>访问平台</th><th>项目</th><th>渠道 / 互动</th></tr></thead><tbody>
            ${visits.Items.map(
              (v) => `<tr>
              <td>${fmt(v.At)}</td>
              <td><code>${esc(v.IP)}</code></td>
              <td>${esc(formatRegion(v.Province, v.City))}</td>
              <td>${esc(deviceLabel(v.Device))}</td>
              <td>${esc(platformLabel(v.App))}</td>
              <td><b>${esc(v.Title || v.Slug)}</b><small>${names[v.Kind] || v.Kind}${v.OwnerName && state.scope === 'all' ? ' · ' + esc(v.OwnerName) : ''}</small></td>
              <td>${esc(v.Campaign || '直接访问')}${v.Action ? ` · <span class="pill ok">${esc(actionLabel(v.Action))}</span>` : ''}</td>
            </tr>`,
            ).join('')}
          </tbody></table>`
          : empty('暂无符合条件的访问记录')
      }</div>
      <div class="spread pager">
        <small>第 ${visits.Page} / ${visits.Pages} 页（共 ${visits.Total} 条）</small>
        <div class="actions">
          <button type="button" id="prev-page" ${visits.Page <= 1 ? 'disabled' : ''}>上一页</button>
          <button type="button" id="next-page" ${visits.Page >= visits.Pages ? 'disabled' : ''}>下一页</button>
        </div>
      </div>`
  }

  function bindVisitsPanel(visits) {
    const panel = $('#visits-panel', c.main)
    if (!panel) return
    $('#visit-filters', panel).onsubmit = (e) => {
      e.preventDefault()
      const fd = new FormData(e.target)
      for (const k of ['ip', 'slug', 'province', 'device', 'app']) {
        state.filters[k] = String(fd.get(k) || '').trim()
      }
      state.page = 1
      drawVisits()
    }
    const resetAll = () => {
      state.filters = { slug: '', ip: '', device: '', app: '', province: '' }
      state.page = 1
      drawVisits()
    }
    $('#reset-filters', panel)?.addEventListener('click', resetAll)
    $('#reset-filters-inline', panel)?.addEventListener('click', resetAll)
    for (const chip of $$('[data-clear-filter]', panel)) {
      chip.onclick = () => {
        state.filters[chip.dataset.clearFilter] = ''
        state.page = 1
        drawVisits()
      }
    }
    $('#prev-page', panel).onclick = () => {
      if (state.page > 1) {
        state.page--
        drawVisits()
      }
    }
    $('#next-page', panel).onclick = () => {
      if (state.page < visits.Pages) {
        state.page++
        drawVisits()
      }
    }
  }

  async function drawVisits() {
    const seq = ++visitSeq
    const visits = await api(
      'visits' +
        buildQuery({
          days: state.days,
          page: state.page,
          limit: 20,
          ...scopeParams(state),
          ...state.filters,
        }),
    )
    const panel = $('#visits-panel', c.main)
    if (seq !== visitSeq || !panel?.isConnected) return
    lastVisitsJson = JSON.stringify(visits)
    panel.innerHTML = renderVisitsPanel(visits)
    bindVisitsPanel(visits)
  }

  function bindInteractiveStats() {
    for (const el of $$('[data-filter-key]', c.main)) {
      el.onclick = () => {
        const key = el.dataset.filterKey
        const val = el.dataset.filterVal
        if (!key || !val) return
        state.filters[key] = val
        state.page = 1
        drawVisits()
        const vp = $('#visits-panel', c.main)
        if (vp) window.scrollTo({ top: Math.max(0, vp.getBoundingClientRect().top + window.scrollY - 76), behavior: 'smooth' })
      }
    }
    for (const wrap of $$('.donut-wrap', c.main)) {
      const arcs = $$('circle[data-idx]', wrap)
      const rows = $$('.legend-row[data-idx]', wrap)
      const highlight = (idx) => {
        arcs.forEach((a) => a.classList.toggle('dim', idx !== null && a.dataset.idx !== idx))
        rows.forEach((r) => r.classList.toggle('active', idx !== null && r.dataset.idx === idx))
      }
      rows.forEach((r) => {
        r.onpointerenter = () => highlight(r.dataset.idx)
        r.onpointerleave = () => highlight(null)
      })
      arcs.forEach((a) => {
        a.onpointerenter = () => highlight(a.dataset.idx)
        a.onpointerleave = () => highlight(null)
      })
    }
  }

  async function drawAll(silent = false) {
    const seq = ++reqSeq
    if (!silent) visitSeq++
    const vSeq = visitSeq
    const [stats, visits] = await Promise.all([
      api('stats' + buildQuery({ days: state.days, ...scopeParams(state) })),
      api(
        'visits' +
          buildQuery({
            days: state.days,
            page: state.page,
            limit: 20,
            ...scopeParams(state),
            ...state.filters,
          }),
      ),
    ])
    if (seq !== reqSeq || vSeq !== visitSeq || !c.main.isConnected) return
    const nextStatsJson = JSON.stringify(stats)
    const nextVisitsJson = JSON.stringify(visits)
    if (silent) {
      if (hasPendingFilterDraft() || $('dialog[open]')) return
      if (nextStatsJson === lastStatsJson && nextVisitsJson === lastVisitsJson) return
    }
    lastStatsJson = nextStatsJson
    lastVisitsJson = nextVisitsJson
    const sum = stats.Summary || {}
    const regionItems = regionItemsFor(stats, state.regionTab)
    const legendText = (p, m) =>
      p === '24' || m === 'Hits' ? '访问次数' : m === 'Visitors' ? '独立 IP' : '互动次数'

    const metrics = [
      ['所选时段访问', sum.RangeHits || 0, 'scan', '次'],
      ['所选时段独立 IP', sum.RangeVisitors || 0, 'members', '个'],
      ['今日访问', sum.TodayHits || 0, 'chart', '次'],
      ['累计互动', sum.TotalActions || 0, 'click', '次'],
    ]

    const scopeSelect = c.user.Admin
      ? scopeSelectHTML('scope-select', state, members, '全站汇总（全部成员）', '仅看我的项目', '成员 · ')
      : ''

    c.main.innerHTML =
      heading(
        '访问统计',
        '近 30 天访问趋势、访客设备、访问平台、省市分布与 IP 访问记录。点击分布条目可联动筛选下方日志。',
        `<button type="button" id="export-csv">${icon('download', 16)}导出记录</button><a class="btn primary" href="#screen">${icon('screen', 16)}打开数据大屏</a>`,
      ) +
      `<section class="panel toolbar-panel"><div class="spread toolbar">
        <div class="segments" id="days-seg">
          ${[
            [1, '今天'],
            [7, '近 7 天'],
            [30, '近 30 天'],
            [0, '全部记录'],
          ]
            .map(
              ([d, label]) =>
                `<button type="button" class="${state.days === d ? 'selected' : ''}" data-days="${d}">${label}</button>`,
            )
            .join('')}
        </div>
        ${scopeSelect}
      </div></section>
      <div class="metrics">${metrics.map(([t, n, k, u], i) => `<section class="panel metric-c${i % 4}"><div class="metric-head"><small>${t}</small>${badge(k, i)}</div><strong>${n.toLocaleString()} <em>${u}</em></strong></section>`).join('')}</div>
      <section class="panel trend">
        <div class="spread toolbar">
          <h2>访问趋势</h2>
          <div class="actions">
            <div class="segments" id="metric-seg">
              ${[
                ['Hits', '访问次数'],
                ['Visitors', '独立 IP'],
                ['Actions', '互动次数'],
              ]
                .map(
                  ([m, label]) =>
                    `<button type="button" class="${state.metric === m ? 'selected' : ''}" data-metric="${m}">${label}</button>`,
                )
                .join('')}
            </div>
            <div class="segments" id="period-seg">
              ${[
                ['24', '24 小时'],
                ['7', '7 天'],
                ['30', '30 天'],
              ]
                .map(
                  ([p, label]) =>
                    `<button type="button" class="${state.period === p ? 'selected' : ''}" data-period="${p}">${label}</button>`,
                )
                .join('')}
            </div>
          </div>
        </div>
        <div class="legend"><i></i><span id="analytics-legend">${legendText(state.period, state.metric)}</span></div>
        <div id="analytics-chart">${renderTrendSVG(stats, state.period, state.period === '24' ? 'Hits' : state.metric)}</div>
      </section>
      <div class="analytics-grid">
        <section class="panel"><h2>访客设备统计</h2>${renderDonutSVG(stats.Devices, deviceLabel, 'device')}</section>
        <section class="panel"><h2>访问平台统计</h2>${renderBarsHTML(stats.Platforms, (x) => platformLabel(x.Name), 10, 'app')}</section>
        <section class="panel">
          <div class="spread"><h2>访客省市统计</h2><div class="segments" id="region-seg"><button type="button" class="${state.regionTab === 'provinces' ? 'selected' : ''}" data-region="provinces">按省份</button><button type="button" class="${state.regionTab === 'cities' ? 'selected' : ''}" data-region="cities">按城市</button></div></div>
          <div id="region-bars">${renderBarsHTML(regionItems, (x) => x.Name, 12, 'province')}</div>
        </section>
      </div>
      <section class="panel" id="visits-panel">${renderVisitsPanel(visits)}</section>`

    bindTrendTooltips(c.main)
    bindInteractiveStats()

    $$('#days-seg button', c.main).forEach((el) => {
      el.onclick = () => {
        state.days = +el.dataset.days
        state.page = 1
        drawAll()
      }
    })
    bindScopeSelect($('#scope-select', c.main), state, () => {
      state.page = 1
      drawAll()
    })
    const redrawChart = () => {
      $('#analytics-legend', c.main).textContent = legendText(state.period, state.metric)
      $('#analytics-chart', c.main).innerHTML = renderTrendSVG(
        stats,
        state.period,
        state.period === '24' ? 'Hits' : state.metric,
      )
      bindTrendTooltips($('#analytics-chart', c.main))
    }
    $$('#metric-seg button', c.main).forEach((el) => {
      el.onclick = () => {
        state.metric = el.dataset.metric
        if (state.period === '24') state.period = '30'
        $$('#metric-seg .selected', c.main).forEach((x) => x.classList.remove('selected'))
        el.classList.add('selected')
        $$('#period-seg .selected', c.main).forEach((x) => x.classList.remove('selected'))
        $(`#period-seg [data-period="${state.period}"]`, c.main)?.classList.add('selected')
        redrawChart()
      }
    })
    $$('#period-seg button', c.main).forEach((el) => {
      el.onclick = () => {
        state.period = el.dataset.period
        $$('#period-seg .selected', c.main).forEach((x) => x.classList.remove('selected'))
        el.classList.add('selected')
        redrawChart()
      }
    })
    $$('#region-seg button', c.main).forEach((el) => {
      el.onclick = () => {
        state.regionTab = el.dataset.region
        $$('#region-seg .selected', c.main).forEach((x) => x.classList.remove('selected'))
        el.classList.add('selected')
        $('#region-bars', c.main).innerHTML = renderBarsHTML(
          regionItemsFor(stats, state.regionTab),
          (x) => x.Name,
          12,
          'province',
        )
        bindInteractiveStats()
      }
    })
    bindVisitsPanel(visits)
    const exportBtn = $('#export-csv', c.main)
    exportBtn.onclick = async () => {
      if (exportBtn.disabled) return
      exportBtn.disabled = true
      try {
        const res = await api(
          'visits' +
            buildQuery({
              days: state.days,
              page: 1,
              limit: 100,
              ...scopeParams(state),
              ...state.filters,
            }),
        )
        const list = res.Items || []
        if (!list.length) return toast('暂无可导出的记录')
        const header = ['时间', 'IP', '省份', '城市', '设备', '平台', '项目短码', '项目标题', '来源渠道', '互动']
        const rows = list.map((v) =>
          [
            fmt(v.At),
            v.IP,
            v.Province || '未知',
            v.City || '未知',
            deviceLabel(v.Device),
            platformLabel(v.App),
            v.Slug,
            v.Title,
            v.Campaign || '直接访问',
            actionLabel(v.Action),
          ]
            .map(csvCell)
            .join(','),
        )
        const blob = new Blob(['\ufeff' + [header.map(csvCell).join(','), ...rows].join('\n')], {
          type: 'text/csv;charset=utf-8',
        })
        const a = document.createElement('a')
        a.href = URL.createObjectURL(blob)
        a.download = `visits-${new Date().toISOString().slice(0, 10)}.csv`
        a.click()
        URL.revokeObjectURL(a.href)
        toast(
          res.Total > rows.length
            ? `已导出最新 ${rows.length} 条（筛选结果共 ${res.Total} 条）`
            : `已导出 ${rows.length} 条筛选记录`,
          'ok',
        )
      } catch (err) {
        toast(err.message, 'error')
      } finally {
        exportBtn.disabled = false
      }
    }
  }
  await drawAll()
  onPageResume(c.main, async () => {
    if (hasPendingFilterDraft()) return
    await drawAll(true)
  })
}

let clockTimer = null
let refreshTimer = null
let fullscreenHandler = null

export function stopBigScreen() {
  clearInterval(clockTimer)
  clearInterval(refreshTimer)
  clockTimer = null
  refreshTimer = null
  if (fullscreenHandler) {
    document.removeEventListener('fullscreenchange', fullscreenHandler)
    fullscreenHandler = null
  }
}

export async function bigScreenPage(c) {
  stopBigScreen()
  const state = {
    days: 30,
    period: '30',
    regionTab: 'provinces',
    scope: c.user.Admin ? 'all' : '',
    user: '',
    auto: true,
  }
  const members = await loadMembers(c)

  c.main.innerHTML = `<div class="bigscreen" id="bigscreen"><div class="loading">正在加载数据大屏…</div></div>`
  const screen = $('#bigscreen', c.main)
  let drawSeq = 0

  function syncFullscreenButton() {
    const btn = $('#bs-full', screen)
    if (!btn) return
    const active = !!document.fullscreenElement
    btn.innerHTML = `${icon(active ? 'minimize' : 'maximize', 15)}${active ? '退出全屏' : '全屏'}`
  }

  const trendTitleFor = (p) =>
    p === '24' ? '今日 24 小时访问趋势' : p === '7' ? '近 7 天访问与独立 IP 趋势' : '近 30 天访问与独立 IP 趋势'

  async function draw() {
    if (!screen?.isConnected) {
      stopBigScreen()
      return
    }
    const seq = ++drawSeq
    const [stats, visits] = await Promise.all([
      api('stats' + buildQuery({ days: state.days, ...scopeParams(state) })),
      api('visits' + buildQuery({ days: state.days, page: 1, limit: 15, ...scopeParams(state) })),
    ])
    if (seq !== drawSeq || !screen?.isConnected) return
    const sum = stats.Summary || {}
    const regionItems = regionItemsFor(stats, state.regionTab, '·')

    const kpis = [
      ['累计访问', sum.TotalHits || 0, '次'],
      ['今日访问', sum.TodayHits || 0, '次'],
      ['今日独立 IP', sum.TodayVisitors || 0, '个'],
      ['累计互动', sum.TotalActions || 0, '次'],
      ['运行项目', sum.ActiveProjects || 0, '个'],
      state.scope === 'all'
        ? ['团队成员', sum.TotalUsers || 0, '人']
        : ['全部项目', sum.TotalProjects || 0, '个'],
    ]

    const scopeSelect = c.user.Admin
      ? scopeSelectHTML('bs-scope', state, members, '全站大屏', '我的项目')
      : ''

    screen.innerHTML = `
      <header class="bs-head">
        <div class="bs-title">
          <span class="bs-dot"></span>
          <div><h1>码枢 · 实时流量指挥大屏</h1><small id="bs-clock">${new Date().toLocaleString('zh-CN', { hour12: false })}</small></div>
        </div>
        <div class="bs-controls">
          <div class="segments bs-seg" id="bs-days">
            ${[
              [1, '今日'],
              [7, '7天'],
              [30, '30天'],
              [0, '全部'],
            ]
              .map(([d, l]) => `<button type="button" class="${state.days === d ? 'selected' : ''}" data-days="${d}">${l}</button>`)
              .join('')}
          </div>
          ${scopeSelect}
          ${themeButtonHTML('bs-theme')}
          <button type="button" id="bs-auto" class="${state.auto ? 'active' : ''}">${state.auto ? '自动刷新 30s' : '已暂停刷新'}</button>
          <button type="button" id="bs-refresh">${icon('refresh', 15)}刷新</button>
          <button type="button" id="bs-full"></button>
          <a class="btn" href="#home">返回工作台</a>
        </div>
      </header>
      <div class="bs-kpis">
        ${kpis.map(([label, val, unit]) => `<div class="bs-card bs-kpi"><small>${label}</small><strong>${val.toLocaleString()} <em>${unit}</em></strong></div>`).join('')}
      </div>
      <div class="bs-row1">
        <section class="bs-card">
          <div class="spread"><h2 id="bs-trend-title">${trendTitleFor(state.period)}</h2><div class="segments bs-seg" id="bs-period"><button type="button" class="${state.period === '24' ? 'selected' : ''}" data-p="24">今日24h</button><button type="button" class="${state.period === '7' ? 'selected' : ''}" data-p="7">7天</button><button type="button" class="${state.period === '30' ? 'selected' : ''}" data-p="30">30天</button></div></div>
          <div class="bs-legend"><span><i class="legend-main"></i>访问次数</span>${state.period === '24' ? '' : '<span id="bs-legend-sec"><i class="legend-sec"></i>独立 IP</span>'}</div>
          <div id="bs-chart">${renderTrendSVG(stats, state.period, state.period === '24' ? 'Hits' : 'Dual')}</div>
        </section>
        <section class="bs-card">
          <div class="spread"><h2>访客省市分布</h2><div class="segments bs-seg" id="bs-region"><button type="button" class="${state.regionTab === 'provinces' ? 'selected' : ''}" data-r="provinces">省份</button><button type="button" class="${state.regionTab === 'cities' ? 'selected' : ''}" data-r="cities">城市</button></div></div>
          <div id="bs-region-bars">${renderBarsHTML(regionItems, (x) => x.Name, 10)}</div>
        </section>
      </div>
      <div class="bs-row2">
        <section class="bs-card"><h2>访客设备统计</h2>${renderDonutSVG(stats.Devices, deviceLabel)}</section>
        <section class="bs-card"><h2>访问平台统计</h2>${renderBarsHTML(stats.Platforms, (x) => platformLabel(x.Name), 8)}</section>
        <section class="bs-card"><h2>热门推广项目 Top 8（累计）</h2>${
          (stats.TopProjects || []).length
            ? `<div class="bs-top">${stats.TopProjects.slice(0, 8)
                .map(
                  (p, i) => `<div class="bs-top-row"><span class="rank ${i < 3 ? 'top' + (i + 1) : ''}">${i + 1}</span><div><b>${esc(p.Title || p.Slug)}</b><small>${names[p.Kind] || p.Kind} · 今日 ${p.Today}</small></div><strong>${p.Hits.toLocaleString()}</strong></div>`,
                )
                .join('')}</div>`
            : empty('暂无项目访问')
        }</section>
      </div>
      <section class="bs-card">
        <div class="spread"><h2>实时 IP 地址访问记录</h2><a href="#analytics">查看完整筛选记录 ↗</a></div>
        <div class="table-wrap">${
          visits.Items.length
            ? `<table class="data-table"><thead><tr><th>时间</th><th>IP</th><th>省市</th><th>设备</th><th>平台</th><th>项目</th><th>渠道</th></tr></thead><tbody>
              ${visits.Items.map(
                (v) => `<tr><td>${fmt(v.At)}</td><td><code>${esc(v.IP)}</code></td><td>${esc(formatRegion(v.Province, v.City, '·'))}</td><td>${esc(deviceLabel(v.Device))}</td><td>${esc(platformLabel(v.App))}</td><td>${esc(v.Title || v.Slug)}</td><td>${esc(v.Campaign || '-')}</td></tr>`,
              ).join('')}
            </tbody></table>`
            : empty('暂无实时访问记录')
        }</div>
      </section>`

    bindThemeToggles(screen)
    bindTrendTooltips(screen)
    syncFullscreenButton()
    $$('#bs-days button', screen).forEach((el) => {
      el.onclick = () => {
        state.days = +el.dataset.days
        draw()
      }
    })
    bindScopeSelect($('#bs-scope', screen), state, draw)
    $$('#bs-period button', screen).forEach((el) => {
      el.onclick = () => {
        state.period = el.dataset.p
        $$('#bs-period .selected', screen).forEach((x) => x.classList.remove('selected'))
        el.classList.add('selected')
        const titleEl = $('#bs-trend-title', screen)
        if (titleEl) titleEl.textContent = trendTitleFor(state.period)
        const legendEl = $('.bs-legend', screen)
        if (legendEl) {
          legendEl.innerHTML = `<span><i class="legend-main"></i>访问次数</span>${state.period === '24' ? '' : '<span id="bs-legend-sec"><i class="legend-sec"></i>独立 IP</span>'}`
        }
        $('#bs-chart', screen).innerHTML = renderTrendSVG(
          stats,
          state.period,
          state.period === '24' ? 'Hits' : 'Dual',
        )
        bindTrendTooltips($('#bs-chart', screen))
      }
    })
    $$('#bs-region button', screen).forEach((el) => {
      el.onclick = () => {
        state.regionTab = el.dataset.r
        $$('#bs-region .selected', screen).forEach((x) => x.classList.remove('selected'))
        el.classList.add('selected')
        $('#bs-region-bars', screen).innerHTML = renderBarsHTML(
          regionItemsFor(stats, state.regionTab, '·'),
          (x) => x.Name,
          10,
        )
      }
    })
    $('#bs-auto', screen).onclick = () => {
      state.auto = !state.auto
      const btn = $('#bs-auto', screen)
      btn.classList.toggle('active', state.auto)
      btn.textContent = state.auto ? '自动刷新 30s' : '已暂停刷新'
    }
    $('#bs-refresh', screen).onclick = () => draw()
    $('#bs-full', screen).onclick = async () => {
      try {
        if (document.fullscreenElement) await document.exitFullscreen()
        else await screen.requestFullscreen()
      } catch (e) {
        toast('当前浏览器不支持全屏切换')
      }
    }
  }

  await draw()
  if (!screen.isConnected) return
  stopBigScreen()
  fullscreenHandler = syncFullscreenButton
  document.addEventListener('fullscreenchange', fullscreenHandler)
  clockTimer = setInterval(() => {
    const el = $('#bs-clock', screen)
    if (!screen?.isConnected) return stopBigScreen()
    if (el) el.textContent = new Date().toLocaleString('zh-CN', { hour12: false })
  }, 1000)
  refreshTimer = setInterval(() => {
    if (!screen?.isConnected) return stopBigScreen()
    if (state.auto) draw().catch(() => {})
  }, 30000)
}
