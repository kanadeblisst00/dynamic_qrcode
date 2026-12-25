import {
  $,
  $$,
  esc,
  api,
  post,
  icon,
  names,
  badge,
  fmt,
  iso,
  unix,
  field,
  area,
  select,
  switchRow,
  switchInline,
  segmented,
  radioCards,
  chipSelect,
  unitField,
  timeRange,
  lines,
  empty,
  heading,
  modal,
  confirmModal,
  copy,
  toast,
  batchBar,
  bindBatch,
  formatRegion,
  platformLabel,
  deviceLabel,
  showLightBox,
  setHiddenDisabled,
  onPageResume,
} from './ui.js'
import { pickAsset } from './tools.js'

export const descriptions = {
  group: '按群人数或访问次数自动切换群二维码',
  service: '为访客分配在线客服',
  channel: '追踪来源渠道与访问设备',
  short: '缩短网址并分流访问',
}
const audiences = [
  { value: '', label: '不限' },
  { value: 'wechat', label: '微信内' },
  { value: 'qq', label: 'QQ 内' },
  { value: 'douyin', label: '抖音内' },
  { value: 'mobile', label: '仅手机' },
  { value: 'desktop', label: '仅电脑' },
  { value: 'ios', label: 'iOS' },
  { value: 'android', label: 'Android' },
]
const modeCards = [
  { value: 'sequence', title: '顺序分配', desc: '满额自动切下一个' },
  { value: 'round', title: '轮询均分', desc: '依次均分访问流量' },
  { value: 'random', title: '随机分配', desc: '随机分配可用目标' },
  { value: 'device', title: '按设备匹配', desc: '按设备类型定向分流' },
]
const devices = {
  '': '通用（所有设备）',
  iOS: 'iOS',
  Android: 'Android',
  Windows: 'Windows',
  Mac: 'macOS',
  Linux: 'Linux',
  Other: '其他设备',
}
const modeShort = {
  sequence: '顺序',
  round: '轮询',
  random: '随机',
  device: '分设备',
}
const qrStyles = [
  { id: 'wechat', name: '微信经典黑', desc: '圆角方框 · 黑色图标' },
  { id: 'emerald', name: '翡翠新韵', desc: '翠叶流纹 · 双环绿标' },
  { id: 'dots', name: '科技圆点风', desc: '液态圆点 · 靛青渐变' },
  { id: 'amber', name: '鎏金黑爵', desc: '琥珀方砖 · 黑金徽标' },
  { id: 'coral', name: '霞光律动', desc: '竖条胶囊 · 霞红圆标' },
]
function qrStylePickerHTML(current) {
  const active = qrStyles.some((s) => s.id === current) ? current : 'wechat'
  return `<div class="qr-style-field"><span class="field-title">二维码样式</span><div class="qr-style-picker">${qrStyles
    .map(
      (s) =>
        `<label class="qr-style-card${s.id === active ? ' selected' : ''}"><input type="radio" name="QRStyle" value="${s.id}" ${s.id === active ? 'checked' : ''}><span class="qr-style-check" aria-hidden="true">${icon('check', 12)}</span><img src="/api/qr-preview/${s.id}" alt="${esc(s.name)}" loading="lazy"><b>${esc(s.name)}</b><small>${esc(s.desc)}</small></label>`,
    )
    .join('')}</div><small class="field-hint">作用于同步插件生成的群二维码，同时匹配落地页扫码外框配色；切换保存后将立即重绘已有同步码，不影响手动上传的图片。</small></div>`
}
function imageField(name, label, v, placeholder = '粘贴图片链接或从素材库选择', dataAttr = '') {
  const safeSrc = v ? esc(v) : ''
  return `<div class="asset-input"><img class="asset-preview" ${safeSrc ? `src="${safeSrc}"` : 'hidden'} alt="预览"><label>${label}<input ${name ? `name="${esc(name)}"` : ''} ${dataAttr} type="text" value="${safeSrc}" placeholder="${esc(placeholder)}"></label><button type="button" class="pick">选图</button></div>`
}
function syncAssetPreview(input) {
  const img = input?.closest('.asset-input')?.querySelector('.asset-preview')
  if (!img) return
  const v = input.value.trim()
  if (/^(https?:\/\/|\/media\/|data:image\/)/i.test(v)) {
    img.src = v
    img.hidden = false
  } else {
    img.hidden = true
    img.removeAttribute('src')
  }
}
const isPendingSyncTarget = (t) => !!(t?.AutoManaged && !t?.Image && !t?.URL)
const hasSyncTelemetry = (t) =>
  !!(t?.ExternalKey || t?.SyncedBy || t?.MemberUpdatedAt || t?.QRUpdatedAt)

function detectSourceMode(k, t) {
  if (k === 'group') {
    if (t?.AutoManaged || hasSyncTelemetry(t)) return 'sync'
    if (t?.Image || t?.URL) return 'image'
    return 'sync'
  }
  if (k === 'service') {
    if (!t?.Image && t?.URL) return 'url'
    return 'image'
  }
  return 'url'
}

function targetStatusPills(k, t) {
  const parts = []
  if (t.Disabled) parts.push('<span class="pill off">已停用</span>')
  if (k === 'group') {
    if (isPendingSyncTarget(t)) parts.push('<span class="pill pending">待同步</span>')
    else if (t.AutoManaged || hasSyncTelemetry(t)) parts.push('<span class="pill info">自动同步</span>')
    if (t.MemberUpdatedAt) {
      const full = t.MemberLimit > 0 && t.MemberCount >= t.MemberLimit
      parts.push(
        `<span class="pill ${full ? 'warn' : 'ok'}">群人数 ${t.MemberCount}${t.MemberLimit > 0 ? '/' + t.MemberLimit : ''}${full ? ' 已满' : ''}</span>`,
      )
    }
    if (t.QRExpiresAt > 0) {
      const remain = t.QRExpiresAt - Math.floor(Date.now() / 1000)
      if (remain <= 0) parts.push('<span class="pill off">二维码已过期</span>')
      else if (remain <= 86400) parts.push('<span class="pill warn">24h 内过期</span>')
    }
  }
  return parts.join('')
}

function syncBadgeHTML(st) {
  if (!st || !st.TotalWorkers) return ''
  const pills = []
  if (st.OnlineWorkers >= 2) {
    pills.push(`<span class="pill ok">多机容灾 ${st.OnlineWorkers}/${st.TotalWorkers}</span>`)
  } else if (st.OnlineWorkers === 1 && st.TotalWorkers >= 2) {
    pills.push(`<span class="pill warn">单点降级 1/${st.TotalWorkers}</span>`)
  } else if (st.OnlineWorkers === 1) {
    pills.push(`<span class="pill info">单节点在线</span>`)
  } else {
    pills.push(`<span class="pill off">节点离线 0/${st.TotalWorkers}</span>`)
  }
  if (st.ConfigDrift) pills.push('<span class="pill warn">规则不一致</span>')
  return pills.join('')
}
async function openSyncNodesModal(c, onChanged) {
  const d = modal('群活码协同同步节点', '<div class="loading">正在加载节点状态…</div>', null, '', 'dialog', {
    size: 'wide',
  })
  const form = $('form', d)
  const reqSeq = ++dialogRequestSeq
  async function loadNodes() {
    let data
    try {
      data = await api('sync/status')
    } catch (error) {
      if (reqSeq !== dialogRequestSeq || !form?.isConnected || !d.open) return
      d.close()
      toast(error.message)
      return
    }
    if (reqSeq !== dialogRequestSeq || !form?.isConnected || !d.open) return
    const workers = data.Workers || []
    const projects = data.Projects || {}
    const onlineCount = workers.filter((w) => w.Online).length
    const driftSlugs = Object.values(projects)
      .filter((pr) => pr.ConfigDrift)
      .map((pr) => pr.Slug)
    const body = $('.dialog-body', d)
    body.innerHTML = `
      <div class="sync-summary">
        <span class="pill ${onlineCount >= 2 ? 'ok' : onlineCount === 1 ? 'info' : 'off'}">在线 ${onlineCount} / 共 ${workers.length} 个同级节点</span>
        <small>心跳周期 ${data.PollInterval || 25} 秒 · 租约超时 ${data.LeaseTTL || 75} 秒 · 离线阈值 ${data.OfflineThreshold || 180} 秒</small>
      </div>
      ${driftSlugs.length ? `<div class="sync-warn">检测到项目 <b>${esc(driftSlugs.join('、'))}</b> 存在同级节点规则不一致，请核对各插件配置。</div>` : ''}
      ${
        workers.length
          ? `<div class="sync-worker-grid">${workers
              .map(
                (w) => `<div class="sync-worker-card">
                  <div class="spread">
                    <div class="actions"><b>${esc(w.Name || w.WorkerID)}</b><span class="pill ${w.Online ? 'ok' : 'off'}">${w.Online ? '在线' : '离线'}</span>${w.ActiveLeases > 0 ? `<span class="pill info">负责 ${w.ActiveLeases} 个目标</span>` : w.Online ? '<span class="pill">热备待命</span>' : ''}</div>
                    <button type="button" class="link danger" data-del-worker="${esc(w.WorkerID)}" data-del-name="${esc(w.Name || w.WorkerID)}">移除</button>
                  </div>
                  <small>${[w.AccountHint ? '账号 ' + w.AccountHint : '', w.Version ? '版本 ' + w.Version : '', w.IP ? 'IP ' + w.IP : '', '最后心跳 ' + fmt(w.LastSeenAt)].filter(Boolean).map(esc).join(' · ')}</small>
                  ${w.Slugs?.length ? `<small>托管项目：${esc(w.Slugs.join('、'))}</small>` : ''}
                  ${w.LastError ? `<small class="danger">最近异常：${esc(w.LastError)}</small>` : ''}
                </div>`,
              )
              .join('')}</div>`
          : empty('暂无已注册的同步节点', '在多个 rswxrobot 插件中配置相同的群活码同步规则后，节点将自动注册并在此显示。')
      }`
    for (const btn of $$('[data-del-worker]', body)) {
      bindAction(btn, async () => {
        const wid = btn.dataset.delWorker
        const wname = btn.dataset.delName || wid
        if (!(await confirmModal('移除同步节点', `确认移除节点「${wname}」及其当前租约记录？如插件仍在运行，下次心跳会重新注册。`, '确认移除'))) return
        await api('sync/workers/' + encodeURIComponent(wid), 'DELETE')
        toast('同步节点已移除', 'ok')
        if (onChanged) await onChanged()
        if (reqSeq === dialogRequestSeq && form.isConnected && d.open) await loadNodes()
      })
    }
  }
  await loadNodes()
}
function targetHTML(k, t) {
  const scan = ['group', 'service'].includes(k)
  const synced = k === 'group' && hasSyncTelemetry(t)
  const srcMode = detectSourceMode(k, t)
  const hasImg = !!t.Image
  const hasExtraUrl = srcMode === 'image' && !!t.URL
  const hasSyncOverride = srcMode === 'sync' && (!!t.Image || !!t.URL) && !synced
  const hasLimit = Number(t.Limit || 0) > 0
  const syncDetails = []
  if (t.QRNote) syncDetails.push(esc(t.QRNote))
  else if (t.MemberUpdatedAt) syncDetails.push(`同步于 ${fmt(t.MemberUpdatedAt)}`)
  if (t.SyncedBy) syncDetails.push(`节点 ${esc(t.SyncedBy)}`)

  let sourceSection = ''
  if (scan) {
    const srcOpts =
      k === 'group'
        ? [
            { value: 'sync', label: '插件自动同步', icon: 'refresh' },
            { value: 'image', label: '上传 / 选图', icon: 'assets' },
          ]
        : [
            { value: 'image', label: '上传 / 选图', icon: 'assets' },
            { value: 'url', label: '链接自动生码', icon: 'short' },
          ]
    const syncPanel =
      k === 'group'
        ? `<div class="src-pane" data-src-pane="sync"${srcMode === 'sync' ? '' : ' hidden'}>
            ${
              hasImg || t.URL || synced
                ? `<div class="sync-state-card">
                    ${hasImg ? `<img class="sync-qr-thumb" src="${esc(t.Image)}" alt="已同步二维码" data-zoom-src="${esc(t.Image)}">` : ''}
                    <div class="sync-state-copy">
                      <b>${synced ? '已接入插件自动同步' : '已配置自动同步目标'}</b>
                      <small>${syncDetails.length ? syncDetails.join(' · ') : '插件运行后将自动更新此目标的群二维码与真实群人数。'}</small>
                      <button type="button" class="link toggle-sync-override" data-toggle-override>${hasSyncOverride ? '收起手动配置' : '手动覆盖图片或链接'}</button>
                    </div>
                  </div>`
                : `<div class="inline-notice pending">
                    ${icon('refresh', 16)}
                    <span>保存为待同步占位目标后，在 <b>rswxrobot</b> 群活码插件中绑定即可自动上传二维码；上传完成前不会向访客展示。</span>
                  </div>`
            }
            <div class="sync-override-box"${hasSyncOverride ? '' : ' hidden'}>
              ${imageField('', '覆盖二维码图片（留空保持自动同步）', srcMode === 'sync' ? t.Image : '', '留空等待插件同步，或粘贴/选图覆盖', 'data-src-field="sync-image"')}
              <label>覆盖跳转链接（可选）<input type="text" data-src-field="sync-url" value="${esc(srcMode === 'sync' ? t.URL : '')}" placeholder="留空或填写 https://"></label>
            </div>
          </div>`
        : ''
    sourceSection = `<div class="target-source">
      <div class="target-source-head">
        ${segmented('', '二维码来源', srcOpts, srcMode, { compact: true, roleAttr: 'source-mode', disabled: synced })}
        ${synced ? '<small class="field-hint">已绑定同步节点，不可切为纯手动模式</small>' : ''}
      </div>
      ${syncPanel}
      <div class="src-pane" data-src-pane="image"${srcMode === 'image' ? '' : ' hidden'}>
        ${imageField('', '二维码图片', srcMode === 'image' ? t.Image : '', '粘贴图片链接或点击右侧选图', 'data-src-field="image-image"')}
        <div class="extra-link-wrap">
          <button type="button" class="link toggle-extra-link" data-toggle-extra-url>${hasExtraUrl ? '移除附加跳转链接' : '+ 附加落地页跳转按钮链接'}</button>
          <div class="extra-url-box"${hasExtraUrl ? '' : ' hidden'}>
            <label>按钮跳转链接<input type="text" data-src-field="image-url" value="${esc(srcMode === 'image' ? t.URL : '')}" placeholder="https://example.com"></label>
          </div>
        </div>
      </div>
      ${
        k === 'service'
          ? `<div class="src-pane" data-src-pane="url"${srcMode === 'url' ? '' : ' hidden'}>
              <label>目标链接（自动生成二维码）<input type="text" data-src-field="url-url" value="${esc(srcMode === 'url' ? t.URL : '')}" placeholder="https://example.com"></label>
              <small class="field-hint">访客访问时自动生成二维码，并附带跳转按钮。</small>
            </div>`
          : ''
      }
    </div>`
  } else {
    sourceSection = `<label>目标网址<input type="url" data-src-field="direct-url" value="${esc(t.URL)}" placeholder="https://example.com" required></label>`
  }

  const limitsSection =
    k === 'group'
      ? `<div class="target-limit-box" data-src-pane="image"${srcMode === 'image' ? '' : ' hidden'}>
          ${unitField('TargetLimit', '访问次数上限', srcMode === 'image' ? t.Limit || 0 : 0, '次')}
        </div>`
      : `<div class="target-limit-toggle">
          <div class="target-limit-box"${hasLimit ? '' : ' hidden'}>
            ${unitField('TargetLimit', '访问次数上限', t.Limit || 0, '次')}
          </div>
          <button type="button" class="link" data-toggle-limit>${hasLimit ? '收起访问上限（清空为不限）' : '+ 设置此目标的访问次数上限'}</button>
        </div>`

  return `<fieldset class="target-card${t.Disabled ? ' is-disabled' : ''}" data-id="${esc(t.ID)}" data-src-mode="${srcMode}" data-synced="${synced ? '1' : '0'}">
    <div class="target-head">
      <div class="target-head-left">
        <span class="target-index">#<span class="number"></span></span>
        <span class="target-pills">${targetStatusPills(k, t)}</span>
        ${t.ID ? `<small class="target-stat">访问 ${t.Hits} · 互动 ${t.Actions}</small>` : ''}
      </div>
      <div class="target-head-right">
        ${switchInline('Enabled', t.Disabled ? '已停用' : '启用', !t.Disabled)}
        <button type="button" class="icon up" title="上移" aria-label="上移">${icon('chevron-up', 16)}</button>
        <button type="button" class="icon down" title="下移" aria-label="下移">${icon('chevron-down', 16)}</button>
        <button type="button" class="icon danger remove" title="移除目标" aria-label="移除目标">${icon('trash', 15)}</button>
      </div>
    </div>
    <div class="target-meta-grid">
      ${field('Label', k === 'service' ? '客服微信号' : '目标名称', t.Label, 'text', k === 'service' ? 'placeholder="用于展示及一键复制微信号"' : 'placeholder="例如：华东 1 群（选填）"')}
      ${
        scan
          ? `<div class="target-group-row" hidden>
              ${field('Group', '分组标签', t.Group, 'text', 'maxlength="40" placeholder="如：微信、支付宝"')}
              <div class="preset-chips"><button type="button" class="preset-chip" data-group-fill="微信">微信</button><button type="button" class="preset-chip" data-group-fill="支付宝">支付宝</button></div>
            </div>`
          : ''
      }
      <div class="target-device-row" hidden>${select('Device', '匹配设备', devices, t.Device)}</div>
    </div>
    ${sourceSection}
    ${limitsSection}
  </fieldset>`
}
let dialogRequestSeq = 0

export function syncNavCounts(projects) {
  if (!Array.isArray(projects)) return
  const counts = Object.create(null)
  for (const p of projects) counts[p.Kind] = (counts[p.Kind] || 0) + 1
  for (const k of Object.keys(descriptions)) {
    const link = $(`aside nav a[href="#${k}"]`)
    if (!link) continue
    const n = counts[k] || 0
    let em = $('.nav-count', link)
    if (n > 0) {
      if (!em) {
        em = document.createElement('em')
        em.className = 'nav-count'
        link.append(em)
      }
      em.textContent = String(n)
    } else if (em) {
      em.remove()
    }
  }
}

function syncCachedProject(c, fresh) {
  if (!fresh?.Slug || !Array.isArray(c.projects)) return
  const idx = c.projects.findIndex((item) => item.Slug === fresh.Slug)
  if (idx >= 0) {
    if (JSON.stringify(c.projects[idx]) === JSON.stringify(fresh)) return
    c.projects[idx] = fresh
  } else {
    c.projects.unshift(fresh)
  }
  c.onProjectsChange?.()
}

export function edit(c, k, p = {}) {
  dialogRequestSeq++
  const rawDomains = [...(c.state.Settings.Domains || [])]
  for (const dm of [p.Domain, p.Entry, p.Landing, ...(p.Pool || [])]) {
    if (dm && !rawDomains.includes(dm)) rawDomains.push(dm)
  }
  const hasCustomDomains = rawDomains.length > 0
  const domains = {
    '': '默认域名',
    ...Object.fromEntries(rawDomains.map((d) => [d, d])),
  }
  const customOnlyDomains = Object.fromEntries(rawDomains.map((d) => [d, d]))
  const mergeCandidates = Object.fromEntries(
    (c.projects || [])
      .filter((x) => x.Kind === 'group' && p.Slug !== x.Slug && !x.Merge)
      .map((x) => [x.Slug, `${x.Title} / ${x.Slug}`]),
  )
  if (p.Merge && !Object.hasOwn(mergeCandidates, p.Merge)) mergeCandidates[p.Merge] = p.Merge
  const mergeCandidateKeys = Object.keys(mergeCandidates)
  const mergedBy =
    k === 'group' && p.Slug
      ? (c.projects || []).filter((x) => x.Kind === 'group' && x.Merge === p.Slug)
      : []
  const canMerge = k === 'group' && (mergeCandidateKeys.length > 0 || !!p.Merge) && !(mergedBy.length > 0 && !p.Merge)
  const savedTargets = Array.isArray(p.Targets) ? p.Targets : []
  let clearSavedTargets = false
  const scan = ['group', 'service'].includes(k)
  const maxVisits = !c.user.Admin && c.user.MaxVisits > 0 ? c.user.MaxVisits : 0
  const isEdit = !!p.Slug
  const landingModeInit = (p.Pool || []).length ? 'pool' : p.Landing ? 'fixed' : 'default'

  const tabs = [
    { id: 'basic', label: '基础与分流', icon: 'sliders' },
    { id: 'targets', label: '分流目标', icon: 'layers', badge: String(savedTargets.length || 1), hidden: k === 'group' && !!p.Merge },
    ...(scan ? [{ id: 'appearance', label: '外观与落地页', icon: 'palette', hidden: k === 'group' && !!p.Merge }] : []),
    { id: 'rules', label: '访问与域名', icon: 'shield' },
  ]

  const basicPane = `<section class="tab-pane" data-tab-pane="basic">
    <div class="form-section">
      <div class="grid">
        ${field('Title', '项目标题', p.Title, 'text', 'required maxlength="100" placeholder="为项目起个易识别的名字"')}
        ${
          isEdit
            ? `<div class="field-group"><span class="field-title">项目短码</span><input type="hidden" name="Slug" value="${esc(p.Slug)}"><div class="slug-readonly"><code>/s/${esc(p.Slug)}</code><button type="button" class="link" id="copy-slug-url">${icon('copy', 14)}复制链接</button></div></div>`
            : field('Slug', '自定义短码', '', 'text', 'placeholder="留空自动生成，支持字母/数字/-/_"')
        }
      </div>
      ${
        k === 'group' && mergedBy.length > 0 && !p.Merge
          ? `<div class="inline-notice info">${icon('info', 16)}<span>已有 <b>${mergedBy.length}</b> 个群活码并流至本项目（${mergedBy.slice(0, 3).map((x) => esc(x.Title)).join('、')}${mergedBy.length > 3 ? ' 等' : ''}），不能再并流到其他群活码。</span></div>`
          : ''
      }
      ${
        canMerge
          ? `${segmented('MergeMode', '运行方式', [{ value: 'standalone', label: '独立群活码' }, { value: 'merge', label: '并流至其他群活码' }], p.Merge ? 'merge' : 'standalone')}
             <div class="conditional-panel" id="merge-box"${p.Merge ? '' : ' hidden'}>
               ${select('Merge', '并流目标群活码', mergeCandidates, p.Merge || mergeCandidateKeys[0] || '')}
               <div class="merge-hint" id="merge-hint" hidden></div>
             </div>`
          : ''
      }
      ${
        k === 'service'
          ? `${segmented('HoursMode', '客服在线时段', [{ value: 'always', label: '全天候展示' }, { value: 'custom', label: '指定在线时段' }], p.Hours ? 'custom' : 'always')}
             <div class="conditional-panel" id="hours-box"${p.Hours ? '' : ' hidden'}>
               ${timeRange('Hours', '在线时间（北京时间）', p.Hours || '09:00-18:00')}
             </div>`
          : ''
      }
      ${
        !scan
          ? `<div class="switch-stack compact-stack">
               ${switchRow('HasNote', '添加内部备注', '仅用于工作台内部记录，短链/渠道码直接跳转，不会向访客展示', !!p.Note)}
               <div class="conditional-panel" id="memo-box"${p.Note ? '' : ' hidden'}>
                 ${area('Note', '', p.Note, '记录投放计划、用途或对接人…', 'rows="2"')}
               </div>
             </div>`
          : ''
      }
    </div>
    <div class="form-section merge-managed">
      ${radioCards('Mode', '分流模式', modeCards, p.Mode || 'sequence', 4)}
      <div class="switch-stack">
        ${switchRow(
          'Sticky',
          '7 天内同一浏览器固定目标',
          k === 'group'
            ? '重复访问不计次，目标停用或群满员后自动重新分配'
            : '重复访问不计次，目标停用后自动重新分配',
          p.Sticky,
        )}
        ${
          scan
            ? switchRow(
                'Tabs',
                '开启分组标签页',
                '在落地页按分组标签（如微信、支付宝）切换展示，组内仍按上方模式分流',
                p.Tabs,
              )
            : ''
        }
        ${
          k === 'group'
            ? switchRow(
                'ShowMemberCount',
                '在公开落地页显示当前群人数',
                '开启后向访客展示插件同步的实时群人数（默认关闭）',
                p.ShowMemberCount,
              )
            : ''
        }
      </div>
    </div>
    <div class="tab-jump-bar merge-managed">
      <span id="basic-target-summary"></span>
      <button type="button" class="soft" id="jump-targets">配置分流目标 ${icon('arrow', 15)}</button>
    </div>
  </section>`

  const targetsPane = `<section class="tab-pane" data-tab-pane="targets" hidden>
    <div class="targets-bar">
      <div class="targets-bar-info">
        <span class="pill info" id="targets-mode-pill">顺序分配</span>
        ${k === 'group' ? '<small>默认插件自动同步；上传/选图目标可设置访问次数上限。</small>' : '<small>按列表顺序与分流模式向访客分配目标。</small>'}
      </div>
      <button type="button" class="primary" id="add">${icon('plus', 15)}添加目标</button>
    </div>
    <div id="targets"></div>
  </section>`

  const appearancePane = scan
    ? `<section class="tab-pane" data-tab-pane="appearance" hidden>
        <div class="form-section">
          ${area('Note', '页面说明文字', p.Note, '展示在公开落地页标题下方，用于介绍入群福利、活动信息或联系须知', 'rows="3"')}
        </div>
        ${
          k === 'group'
            ? `<div class="form-section">
                ${switchRow('HasCover', '自定义顶部封面图', '展示在落地页标题上方，同时作为社交分享链接缩略图', !!p.Cover)}
                <div class="conditional-panel" id="cover-box"${p.Cover ? '' : ' hidden'}>
                  ${imageField('Cover', '封面图片地址', p.Cover, '粘贴图片链接或从素材库选择')}
                </div>
              </div>
              <div class="form-section">
                ${qrStylePickerHTML(p.QRStyle)}
              </div>`
            : ''
        }
      </section>`
    : ''

  const rulesPane = `<section class="tab-pane" data-tab-pane="rules" hidden>
    <div class="form-section">
      ${chipSelect('Audience', '允许访问环境', audiences, p.Audience || '')}
      <div class="grid rules-grid">
        <div class="rule-block">
          ${segmented('ExpiresMode', '项目有效期', [{ value: 'forever', label: '长期有效' }, { value: 'timed', label: '指定到期时间' }], p.Expires ? 'timed' : 'forever', { compact: true })}
          <div class="conditional-panel" id="expires-box"${p.Expires ? '' : ' hidden'}>
            ${field('Expires', '', iso(p.Expires), 'datetime-local')}
            <div class="preset-chips">
              <button type="button" class="preset-chip" data-exp-days="7">+7 天</button>
              <button type="button" class="preset-chip" data-exp-days="30">+30 天</button>
              <button type="button" class="preset-chip" data-exp-days="90">+90 天</button>
              <button type="button" class="preset-chip" data-exp-days="365">+1 年</button>
            </div>
          </div>
        </div>
        <div class="rule-block">
          ${
            maxVisits > 0
              ? unitField('Limit', `总访问上限（组限 ${maxVisits}）`, p.Limit || maxVisits, '次', {
                  min: 1,
                  max: maxVisits,
                  required: true,
                  placeholder: String(maxVisits),
                })
              : `${segmented('LimitMode', '总访问上限', [{ value: 'unlimited', label: '不限次数' }, { value: 'limited', label: '自定义上限' }], p.Limit > 0 ? 'limited' : 'unlimited', { compact: true })}
                 <div class="conditional-panel" id="limit-box"${p.Limit > 0 ? '' : ' hidden'}>
                   ${unitField('Limit', '', p.Limit || 0, '次', { min: 1, placeholder: '请输入访问次数上限' })}
                 </div>`
          }
        </div>
      </div>
      <div class="switch-stack">
        ${switchRow('HasFallback', '无法访问时跳转备用链接', '项目过期、满额或不符合访问环境时自动跳转至备用页', !!p.Fallback)}
        <div class="conditional-panel" id="fallback-box"${p.Fallback ? '' : ' hidden'}>
          ${field('Fallback', '', p.Fallback, 'url', 'placeholder="https://example.com/fallback"')}
        </div>
        ${switchRow('HasBlocked', 'IP 访问黑名单', '拦截指定 IPv4 / IPv6 地址访问本项目', (p.Blocked || []).length > 0)}
        <div class="conditional-panel" id="blocked-box"${(p.Blocked || []).length > 0 ? '' : ' hidden'}>
          ${area('Blocked', '', (p.Blocked || []).join('\n'), '每行输入一条 IP 地址，如 203.0.113.10', 'rows="3"')}
          <small class="field-hint" id="blocked-count"></small>
        </div>
        ${switchRow(
          'Notify',
          k === 'group' ? '上限与同步节点异常通知' : '达到访问上限时通知',
          k === 'group'
            ? '达到访问/群人数上限或同步节点离线时发送提醒（需服务端配置通知）'
            : '达到访问上限时发送提醒（需服务端配置通知）',
          p.Notify,
        )}
      </div>
    </div>
    <div class="form-section">
      <div class="section-head"><h3>${icon('globe', 15)}多域路由</h3>${hasCustomDomains ? `<small>已授权 ${rawDomains.length} 个自定义域名</small>` : ''}</div>
      ${
        hasCustomDomains
          ? `<div class="grid">
               ${select('Domain', '短链展示域名', domains, p.Domain)}
               ${select('Entry', '入口跳转域名', domains, p.Entry)}
             </div>
             ${
               k === 'short'
                 ? `${segmented('LandingMode', '落地域名方式', [{ value: 'default', label: '默认域名' }, { value: 'fixed', label: '固定落地域名' }, { value: 'pool', label: '多域名轮询池' }], landingModeInit, { compact: true })}
                    <div class="conditional-panel" id="landing-fixed-box"${landingModeInit === 'fixed' ? '' : ' hidden'}>
                      ${select('Landing', '固定落地域名', customOnlyDomains, p.Landing || rawDomains[0] || '')}
                    </div>
                    <div class="conditional-panel" id="landing-pool-box"${landingModeInit === 'pool' ? '' : ' hidden'}>
                      <span class="field-title">勾选参与轮询的落地域名</span>
                      <div class="chip-multi">${rawDomains
                        .map(
                          (dm) =>
                            `<label class="chip-opt"><input type="checkbox" name="PoolDomain" value="${esc(dm)}" ${(p.Pool || []).includes(dm) ? 'checked' : ''}><span>${esc(dm)}</span></label>`,
                        )
                        .join('')}</div>
                    </div>`
                 : select('Landing', '落地域名', domains, p.Landing)
             }`
          : `<div class="inline-notice muted">${icon('info', 16)}<span>当前使用系统默认域名；如需启用多域短链、入口跳板或域名轮询，请先在「系统设置」中配置授权域名。</span></div>`
      }
    </div>
  </section>`

  const d = modal(
    (isEdit ? '编辑' : '新建') + names[k],
    basicPane + targetsPane + appearancePane + rulesPane,
    async (v, form) => {
      const mergeMode = k === 'group' && canMerge ? v.MergeMode || 'standalone' : 'standalone'
      const mergeSlug = k === 'group' && mergeMode === 'merge' ? (v.Merge ?? p.Merge ?? '').trim() : ''
      const merged = k === 'group' && !!mergeSlug
      const activeMode = merged ? (p.Mode || 'sequence').trim() : (v.Mode || p.Mode || 'sequence').trim()
      const tabsOn = merged ? !!p.Tabs : !!v.Tabs
      const hoursVal =
        k === 'service' ? (v.HoursMode === 'custom' ? (v.Hours || '').trim() : '') : ''
      const noteVal = merged
        ? (p.Note || '').trim()
        : scan
          ? (v.Note || '').trim()
          : v.HasNote
            ? (v.Note || '').trim()
            : ''
      const coverVal =
        k === 'group'
          ? merged
            ? (p.Cover || '').trim()
            : v.HasCover
              ? (v.Cover || '').trim()
              : ''
          : ''
      const expiresVal = v.ExpiresMode === 'timed' ? unix(v.Expires) : 0
      const limitVal =
        maxVisits > 0
          ? Number(v.Limit || maxVisits)
          : v.LimitMode === 'limited'
            ? Number(v.Limit || 0)
            : 0
      const fallbackVal = v.HasFallback ? (v.Fallback || '').trim() : ''
      const blockedVal = v.HasBlocked ? lines(v.Blocked || '') : []
      let domainVal = ''
      let entryVal = ''
      let landingVal = ''
      let poolVal = []
      if (hasCustomDomains) {
        domainVal = (v.Domain || '').trim()
        entryVal = (v.Entry || '').trim()
        if (k === 'short') {
          if (v.LandingMode === 'fixed') landingVal = (v.Landing || '').trim()
          else if (v.LandingMode === 'pool') {
            poolVal = $$('input[name="PoolDomain"]:checked', form).map((el) => el.value)
            if (!poolVal.length) throw Error('请至少勾选一个轮询落地域名，或切换落地方式')
          }
        } else {
          landingVal = (v.Landing || '').trim()
        }
      }

      const project = {
        Kind: k,
        ProjectID: p.ProjectID,
        Version: p.Version,
        Title: (v.Title || '').trim(),
        Slug: (v.Slug ?? p.Slug ?? '').trim(),
        Merge: mergeSlug,
        Mode: activeMode,
        Note: noteVal,
        Cover: coverVal,
        Hours: hoursVal,
        Audience: (v.Audience || '').trim(),
        Domain: domainVal,
        Entry: entryVal,
        Landing: landingVal,
        Fallback: fallbackVal,
        Targets: [],
        Sticky: merged ? !!p.Sticky : !!v.Sticky,
        Notify: !!v.Notify,
        Tabs: tabsOn,
        ShowMemberCount: k === 'group' ? (merged ? !!p.ShowMemberCount : !!v.ShowMemberCount) : false,
        QRStyle:
          k === 'group'
            ? merged
              ? (p.QRStyle || '').trim()
              : (v.QRStyle || p.QRStyle || 'wechat').trim()
            : '',
        Disabled: !!p.Disabled,
        Expires: expiresVal,
        Limit: limitVal,
        Pool: poolVal,
        Blocked: blockedVal,
      }

      if (merged) {
        project.Targets = clearSavedTargets ? [] : savedTargets.map((item) => ({ ...item }))
      } else {
        const cards = $$('#targets fieldset.target-card', d)
        if (!cards.length) {
          d.switchTab?.('targets')
          throw Error('请至少添加一个目标')
        }
        for (const f of cards) {
          const orig = p.Targets?.find((item) => item.ID === f.dataset.id)
          const t = { ...orig, ID: f.dataset.id || '' }
          t.Label = ($('input[name="Label"]', f)?.value || '').trim()
          t.Group = scan ? ($('input[name="Group"]', f)?.value || '').trim() : ''
          t.Device = $('select[name="Device"]', f)?.value || ''
          t.Disabled = !$('input[name="Enabled"]', f)?.checked
          t.Limit = Number($('input[name="TargetLimit"]', f)?.value || 0)
          t.MemberLimit = 0
          if (scan) {
            const sm = f.dataset.srcMode || (k === 'group' ? 'sync' : 'image')
            if (k === 'group' && sm === 'sync') {
              t.AutoManaged = true
              t.Limit = 0
              t.MemberLimit = orig?.MemberLimit || 0
              t.Image = ($('[data-src-field="sync-image"]', f)?.value || '').trim()
              t.URL = ($('[data-src-field="sync-url"]', f)?.value || '').trim()
            } else if (sm === 'image' || k === 'group') {
              t.AutoManaged = false
              t.Image = ($('[data-src-field="image-image"]', f)?.value || '').trim()
              const extraBox = $('.extra-url-box', f)
              t.URL = extraBox && !extraBox.hidden ? ($('[data-src-field="image-url"]', f)?.value || '').trim() : ''
              if (!t.Image) {
                d.switchTab?.('targets')
                $('[data-src-field="image-image"]', f)?.focus()
                throw Error('请为「上传/选图」目标提供二维码图片或切换其他来源')
              }
            } else {
              t.AutoManaged = false
              t.Image = ''
              t.URL = ($('[data-src-field="url-url"]', f)?.value || '').trim()
              if (!t.URL) {
                d.switchTab?.('targets')
                $('[data-src-field="url-url"]', f)?.focus()
                throw Error('请为「链接自动生码」目标填写有效链接')
              }
            }
          } else {
            t.AutoManaged = false
            t.Image = ''
            t.URL = ($('[data-src-field="direct-url"]', f)?.value || '').trim()
          }
          project.Targets.push(t)
        }
      }
      const result = await api(
        'projects' + (p.Slug ? '/' + p.Slug : ''),
        p.Slug ? 'PUT' : 'POST',
        project,
      )
      await c.refresh()
      if (!p.Slug) share(result)
      else toast('已保存', 'ok')
    },
    isEdit ? '保存修改' : '创建项目',
    'dialog',
    {
      size: 'wide',
      subtitle: descriptions[k],
      tabs,
    },
  )

  const form = $('form', d)
  const getMode = () => $('input[name="Mode"]:checked', d)?.value || 'sequence'
  const isMerged = () => k === 'group' && canMerge && $('input[name="MergeMode"]', d)?.value === 'merge'

  const updateBadges = () => {
    const count = $$('#targets fieldset.target-card', d).length
    d.setTabBadge?.('targets', String(count))
    const summaryEl = $('#basic-target-summary', d)
    if (summaryEl) {
      const enabledCount = $$('#targets fieldset.target-card:not(.is-disabled)', d).length
      const pendingCount =
        k === 'group'
          ? $$('#targets fieldset.target-card', d).filter(
              (f) =>
                f.dataset.srcMode === 'sync' &&
                !($('[data-src-field="sync-image"]', f)?.value || '').trim() &&
                !($('[data-src-field="sync-url"]', f)?.value || '').trim(),
            ).length
          : 0
      summaryEl.innerHTML = `已配置 <b>${count}</b> 个目标（启用 ${enabledCount} 个${pendingCount ? ` · 待同步 ${pendingCount} 个` : ''}）`
    }
    const modeLabel = modeCards.find((m) => m.value === getMode())?.title || '顺序分配'
    const modePill = $('#targets-mode-pill', d)
    if (modePill) modePill.textContent = `当前模式：${modeLabel}`

    let rulesCount = 0
    if ($('input[name="Audience"]', d)?.value) rulesCount++
    if ($('input[name="ExpiresMode"]', d)?.value === 'timed' && $('input[name="Expires"]', d)?.value) rulesCount++
    if (maxVisits > 0 ? Number($('input[name="Limit"]', d)?.value || 0) > 0 : $('input[name="LimitMode"]', d)?.value === 'limited') rulesCount++
    if ($('input[name="HasFallback"]', d)?.checked) rulesCount++
    if ($('input[name="HasBlocked"]', d)?.checked && lines($('textarea[name="Blocked"]', d)?.value || '').length) rulesCount++
    if ($('input[name="Notify"]', d)?.checked) rulesCount++
    if (hasCustomDomains) {
      if ($('select[name="Domain"]', d)?.value) rulesCount++
      if ($('select[name="Entry"]', d)?.value) rulesCount++
      if (k === 'short') {
        const lm = $('input[name="LandingMode"]', d)?.value
        if (lm === 'fixed' || (lm === 'pool' && $$('input[name="PoolDomain"]:checked', d).length)) rulesCount++
      } else if ($('select[name="Landing"]', d)?.value) {
        rulesCount++
      }
    }
    d.setTabBadge?.('rules', rulesCount ? String(rulesCount) : '')

    const blockedCountEl = $('#blocked-count', d)
    if (blockedCountEl) {
      const n = lines($('textarea[name="Blocked"]', d)?.value || '').length
      blockedCountEl.textContent = n ? `已填写 ${n} 条 IP 规则` : '留空不限制 IP'
    }
  }

  const renumber = () => {
    const cards = $$('#targets fieldset.target-card', d)
    cards.forEach((f, i) => {
      $('.number', f).textContent = i + 1
      $('.up', f).disabled = i === 0
      $('.down', f).disabled = i === cards.length - 1
    })
    updateBadges()
  }

  const syncTargetConditionals = () => {
    const tabsOn = !!$('input[name="Tabs"]', d)?.checked
    const devOn = getMode() === 'device'
    for (const row of $$('.target-group-row', d)) {
      row.hidden = !tabsOn
      const inp = $('input[name="Group"]', row)
      if (inp) inp.required = tabsOn && !isMerged()
    }
    for (const row of $$('.target-device-row', d)) {
      row.hidden = !devOn
    }
    updateBadges()
  }

  const syncCardSource = (f, mode) => {
    if (!f) return
    f.dataset.srcMode = mode
    for (const pane of $$('[data-src-pane]', f)) {
      setHiddenDisabled(pane, pane.dataset.srcPane !== mode)
    }
    updateBadges()
  }

  const add = (t) => {
    $('#targets', d).insertAdjacentHTML('beforeend', targetHTML(k, t))
    const card = $('#targets', d).lastElementChild
    if (scan && card) syncCardSource(card, card.dataset.srcMode)
    renumber()
    syncTargetConditionals()
  }

  const defaultNewTarget = k === 'group' ? { AutoManaged: true } : {}
  const initialTargets = savedTargets.length ? savedTargets : k === 'group' && p.Merge ? [] : [defaultNewTarget]
  for (const t of initialTargets) add(t)

  const setSectionDisabled = (root, off) => {
    if (!root) return
    for (const el of $$('input, select, textarea, button', root)) {
      if (off) {
        if (!el.disabled) {
          el.dataset.mergeDisabled = '1'
          el.disabled = true
        }
      } else if (el.dataset.mergeDisabled) {
        delete el.dataset.mergeDisabled
        el.disabled = false
      }
    }
  }

  const renderMergeHint = () => {
    const mergeHint = $('#merge-hint', d)
    if (!mergeHint) return
    if (!isMerged()) {
      mergeHint.hidden = true
      mergeHint.innerHTML = ''
      return
    }
    const targetSlug = $('select[name="Merge"]', d)?.value || ''
    const targetLabel = mergeCandidates[targetSlug] || targetSlug
    const savedRow =
      savedTargets.length > 0
        ? `<div class="merge-hint-row"><small>${
            clearSavedTargets
              ? `已标记清空原有的 ${savedTargets.length} 个目标（保存修改后生效，可释放关联素材）。`
              : `本项目原有 ${savedTargets.length} 个目标已保留（并流期间不生效，取消并流后自动恢复）。`
          }</small><button type="button" class="link ${clearSavedTargets ? '' : 'danger'}" id="toggle-clear-saved-targets">${clearSavedTargets ? '撤销清空' : '清空保留目标'}</button></div>`
        : ''
    mergeHint.hidden = false
    mergeHint.innerHTML = `<p>已并流至 <b>${esc(targetLabel)}</b>：落地页外观、分流策略、分组标签页、群人数展示、7 天去重与子群目标均由目标活码接管。</p><small>顶部「访问与域名」中的访问环境、有效期、总上限、备用链接、域名与通知仍对本入口独立生效。</small>${savedRow}`
    const toggleBtn = $('#toggle-clear-saved-targets', mergeHint)
    if (toggleBtn) {
      toggleBtn.onclick = () => {
        clearSavedTargets = !clearSavedTargets
        renderMergeHint()
      }
    }
  }

  const syncMerge = () => {
    if (k !== 'group' || !canMerge) return
    const merged = isMerged()
    const mergeBox = $('#merge-box', d)
    if (mergeBox) mergeBox.hidden = !merged
    if (!merged) clearSavedTargets = false
    for (const el of $$('.merge-managed', d)) {
      el.hidden = merged
      setSectionDisabled(el, merged)
    }
    d.setTabHidden?.('targets', merged)
    d.setTabHidden?.('appearance', merged)
    if (!merged) {
      if (!$$('#targets fieldset.target-card', d).length) add({ AutoManaged: true })
      renumber()
    }
    syncTargetConditionals()
    renderMergeHint()
  }

  const syncRulePanels = () => {
    setHiddenDisabled($('#hours-box', d), $('input[name="HoursMode"]', d)?.value !== 'custom')
    setHiddenDisabled($('#memo-box', d), !$('input[name="HasNote"]', d)?.checked)
    setHiddenDisabled($('#cover-box', d), !$('input[name="HasCover"]', d)?.checked)
    setHiddenDisabled($('#expires-box', d), $('input[name="ExpiresMode"]', d)?.value !== 'timed')
    const limBox = $('#limit-box', d)
    if (limBox) {
      const on = $('input[name="LimitMode"]', d)?.value === 'limited'
      setHiddenDisabled(limBox, !on)
      const limInp = $('input[name="Limit"]', limBox)
      if (limInp) limInp.required = on
    }
    setHiddenDisabled($('#fallback-box', d), !$('input[name="HasFallback"]', d)?.checked)
    setHiddenDisabled($('#blocked-box', d), !$('input[name="HasBlocked"]', d)?.checked)
    const lfBox = $('#landing-fixed-box', d)
    const lpBox = $('#landing-pool-box', d)
    if (lfBox || lpBox) {
      const lm = $('input[name="LandingMode"]', d)?.value || 'default'
      setHiddenDisabled(lfBox, lm !== 'fixed')
      setHiddenDisabled(lpBox, lm !== 'pool')
    }
    updateBadges()
  }

  if (canMerge) syncMerge()
  syncTargetConditionals()
  syncRulePanels()

  $('#copy-slug-url', d)?.addEventListener('click', () => copy(p.URL))
  $('#jump-targets', d)?.addEventListener('click', () => d.switchTab?.('targets'))
  $('#add', d)?.addEventListener('click', () => {
    add(k === 'group' ? { AutoManaged: true } : {})
    const body = $('.dialog-body', d)
    if (body) body.scrollTop = body.scrollHeight
  })

  form.addEventListener('segchange', (e) => {
    const group = e.target.closest('[data-seg-role="source-mode"]')
    if (group) {
      syncCardSource(group.closest('fieldset.target-card'), e.detail.value)
    }
  })

  form.addEventListener('input', (e) => {
    if (e.target.matches('.asset-input input')) syncAssetPreview(e.target)
    if (e.target.matches('textarea[name="Blocked"], input[name="Limit"], input[name="Expires"], [data-src-field="sync-image"], [data-src-field="sync-url"]')) {
      updateBadges()
    }
  })

  form.addEventListener('change', (e) => {
    const t = e.target
    if (t.matches('input[name="MergeMode"], select[name="Merge"]')) syncMerge()
    if (t.matches('input[name="Mode"], input[name="Tabs"]')) syncTargetConditionals()
    if (
      t.matches(
        'input[name="HoursMode"], input[name="HasNote"], input[name="HasCover"], input[name="ExpiresMode"], input[name="LimitMode"], input[name="HasFallback"], input[name="HasBlocked"], input[name="Notify"], input[name="Audience"], input[name="LandingMode"], select[name="Domain"], select[name="Entry"], select[name="Landing"], input[name="PoolDomain"]',
      )
    ) {
      syncRulePanels()
    }
    if (t.matches('input[name="QRStyle"]')) {
      for (const card of $$('.qr-style-card', d)) {
        card.classList.toggle('selected', $('input', card)?.checked)
      }
    }
    if (t.matches('fieldset.target-card input[name="Enabled"]')) {
      const card = t.closest('fieldset.target-card')
      if (card) {
        card.classList.toggle('is-disabled', !t.checked)
        const lbl = t.closest('.switch-inline')?.querySelector('.switch-label')
        if (lbl) lbl.textContent = t.checked ? '启用' : '已停用'
        updateBadges()
      }
    }
  })

  $('.dialog-body', d).addEventListener('click', async (e) => {
    const zoomImg = e.target.closest('[data-zoom-src]')
    if (zoomImg) {
      showLightBox(zoomImg.dataset.zoomSrc, '已同步二维码预览')
      return
    }
    const el = e.target.closest('button')
    if (!el) return
    if (el.dataset.expDays) {
      const days = Number(el.dataset.expDays)
      const inp = $('input[name="Expires"]', d)
      if (inp) {
        inp.value = iso(Math.floor(Date.now() / 1000) + days * 86400)
        updateBadges()
      }
      return
    }
    const f = el.closest('fieldset.target-card')
    if (el.dataset.groupFill && f) {
      const inp = $('input[name="Group"]', f)
      if (inp) {
        inp.value = el.dataset.groupFill
        inp.focus()
      }
      return
    }
    if (el.matches('[data-toggle-extra-url]') && f) {
      const box = $('.extra-url-box', f)
      if (box) {
        box.hidden = !box.hidden
        el.textContent = box.hidden ? '+ 附加落地页跳转按钮链接' : '移除附加跳转链接'
        if (!box.hidden) $('input', box)?.focus()
      }
      return
    }
    if (el.matches('[data-toggle-override]') && f) {
      const box = $('.sync-override-box', f)
      if (box) {
        box.hidden = !box.hidden
        el.textContent = box.hidden ? '手动覆盖图片或链接' : '收起手动配置'
      }
      return
    }
    if (el.matches('[data-toggle-limit]') && f) {
      const box = $('.target-limit-box', f)
      if (box) {
        const opening = box.hidden
        box.hidden = !opening
        if (!opening) {
          const inp = $('input[name="TargetLimit"]', box)
          if (inp) inp.value = ''
        }
        el.textContent = opening ? '收起访问上限（清空为不限）' : '+ 设置此目标的访问次数上限'
        if (opening) $('input', box)?.focus()
      }
      return
    }
    if (el.matches('.up, .down') && f) {
      if (el.matches('.up')) f.previousElementSibling?.before(f)
      else f.nextElementSibling?.after(f)
      renumber()
      return
    }
    if (el.matches('.remove') && f) {
      f.remove()
      renumber()
      return
    }
    if (el.matches('.pick')) {
      const inp = $('input', el.closest('.asset-input'))
      if (inp) {
        await pickAsset(c, inp)
        syncAssetPreview(inp)
        updateBadges()
      }
    }
  })
}
function share(p) {
  dialogRequestSeq++
  const qrSrc = `/qr/${encodeURIComponent(p.Slug)}${p.Version ? '?v=' + p.Version : ''}`
  const d = modal(
    '分享' + names[p.Kind],
    `<div class="qr"><h3>${esc(p.Title)}</h3><div class="qr-share-box"><img alt="分享二维码" src="${qrSrc}"></div><div class="share-url-bar"><code>${esc(p.URL)}</code><button type="button" class="link" id="copy-share-url">${icon('copy', 14)}复制</button></div>
 <div class="actions"><button type="button" class="primary" id="copy-share-btn">${icon('copy', 16)}复制链接</button><a class="btn" download="${esc(p.Slug)}.png" href="${qrSrc}">${icon('download', 16)}下载二维码</a><a class="btn" target="_blank" rel="noopener" href="${esc(p.URL)}">打开预览 ↗</a></div></div>`,
    null,
    '',
    'dialog',
    { size: 'share' },
  )
  $('#copy-share-btn', d).onclick = () => copy(p.URL)
  $('#copy-share-url', d).onclick = () => copy(p.URL)
}
const projectPath = (p, action = '') =>
  `projects/${encodeURIComponent(p.Slug)}${action}?project=${p.ProjectID}&version=${p.Version}`
const projectReadPath = (p, view = '') =>
  `projects/${encodeURIComponent(p.Slug)}?project=${p.ProjectID}${view ? '&view=' + view : ''}`

async function openEdit(c, p) {
  const d = modal('编辑' + names[p.Kind], '<div class="loading">正在加载最新配置…</div>', null, '', 'dialog', {
    size: 'wide',
  })
  const form = $('form', d)
  const reqSeq = ++dialogRequestSeq
  try {
    const { Project: fresh } = await api(projectReadPath(p, 'project'))
    if (reqSeq !== dialogRequestSeq || !form?.isConnected || !d.open) return
    syncCachedProject(c, fresh)
    edit(c, fresh.Kind, fresh)
  } catch (error) {
    if (reqSeq !== dialogRequestSeq || !form?.isConnected || !d.open) return
    d.close()
    toast(error.message)
    if (/不存在|已变更|已更新/.test(error.message)) c.refresh().catch(() => {})
  }
}

async function openShare(c, p) {
  const d = modal('分享' + names[p.Kind], '<div class="loading">正在加载分享信息…</div>', null, '', 'dialog', {
    size: 'share',
  })
  const form = $('form', d)
  const reqSeq = ++dialogRequestSeq
  try {
    const { Project: fresh } = await api(projectReadPath(p, 'project'))
    if (reqSeq !== dialogRequestSeq || !form?.isConnected || !d.open) return
    syncCachedProject(c, fresh)
    share(fresh)
  } catch (error) {
    if (reqSeq !== dialogRequestSeq || !form?.isConnected || !d.open) return
    d.close()
    toast(error.message)
    if (/不存在|已变更|已更新/.test(error.message)) c.refresh().catch(() => {})
  }
}

async function openMore(c, p) {
  const d = modal(esc(p.Title), '<div class="loading">正在加载最新状态…</div>', null, '', 'dialog', {
    size: 'compact',
  })
  const loadingForm = $('form', d)
  const reqSeq = ++dialogRequestSeq
  try {
    const { Project: fresh } = await api(projectReadPath(p, 'project'))
    if (reqSeq !== dialogRequestSeq || !loadingForm?.isConnected || !d.open) return
    syncCachedProject(c, fresh)
    const menu = modal(
      esc(fresh.Title),
      `<div class="action-sheet">
        <button type="button" class="action-sheet-item" id="info">${icon('analytics', 18)}<span><b>访问详情</b><small>查看目标分流、同步状态与最近访客来源</small></span></button>
        <button type="button" class="action-sheet-item" id="direct">${icon('copy', 18)}<span><b>复制推广链接</b><small>${esc(fresh.URL)}</small></span></button>
        <button type="button" class="action-sheet-item" id="status">${icon('power', 18)}<span><b>${fresh.Disabled ? '启用项目' : '停用项目'}</b><small>${fresh.Disabled ? '恢复对外访问与正常分流' : '暂停访问，访客将看到提示或跳转备用链接'}</small></span></button>
        <div class="action-sheet-sep"></div>
        <button type="button" class="action-sheet-item danger" id="delete">${icon('trash', 18)}<span><b>删除项目</b><small>永久删除本项目及其全部访问统计数据</small></span></button>
      </div>`,
      null,
      '',
      'dialog',
      { size: 'compact', subtitle: `${names[fresh.Kind]} · /s/${fresh.Slug}` },
    )
    const form = $('form', menu)
    bindAction($('#info', menu), () => detail(c, fresh))
    $('#direct', menu).onclick = () => copy(fresh.URL)
    bindAction($('#status', menu), async () => {
      await post(projectPath(fresh, '/status'), { Disabled: !fresh.Disabled })
      toast(fresh.Disabled ? '项目已启用' : '项目已停用', 'ok')
      if (form.isConnected && menu.open) menu.close()
      await c.refresh()
    })
    bindAction($('#delete', menu), async () => {
      if (!(await confirmModal('删除项目', `确认永久删除「${fresh.Title}」及其全部访问数据？`, '确认删除'))) return
      await api(projectPath(fresh), 'DELETE')
      toast('项目已删除', 'ok')
      if (form.isConnected && menu.open) menu.close()
      await c.refresh()
    })
  } catch (error) {
    if (reqSeq !== dialogRequestSeq || !loadingForm?.isConnected || !d.open) return
    d.close()
    toast(error.message)
    if (/不存在|已变更|已更新/.test(error.message)) c.refresh().catch(() => {})
  }
}

async function openDetail(c, p) {
  const d = modal('访问详情', '<div class="loading">正在加载访问明细…</div>', null, '', 'dialog', {
    size: 'wide',
  })
  const form = $('form', d)
  try {
    await detail(c, p)
  } catch (error) {
    if (!form?.isConnected || !d.open) return
    d.close()
    toast(error.message)
    if (/不存在|已变更|已更新/.test(error.message)) c.refresh().catch(() => {})
  }
}

function bindAction(button, action) {
  button.onclick = async () => {
    if (button.disabled) return
    button.disabled = true
    try {
      await action()
    } catch (error) {
      toast(error.message)
    } finally {
      button.disabled = false
    }
  }
}

async function detail(c, p) {
  const previous = $('#dialog form')
  const reqSeq = ++dialogRequestSeq
  const [{ Visits, Project: x }, syncData] = await Promise.all([
    api(projectReadPath(p, 'visits')),
    p.Kind === 'group' ? api('sync/status?slug=' + encodeURIComponent(p.Slug)).catch(() => null) : null,
  ])
  if (reqSeq !== dialogRequestSeq || !previous?.isConnected || !$('#dialog').open) return
  syncCachedProject(c, x)
  const syncProj = syncData?.Projects?.[x.Slug]
  const syncWorkers = syncData?.Workers || []
  const leaseByKey = new Map()
  for (const lv of syncProj?.Leases || []) {
    if (lv.ScopeKind === 'target' && lv.Active) leaseByKey.set(lv.ScopeKey, lv.HolderName || lv.HolderID)
  }
  const acStates = syncProj?.AutoCreateStates || []
  const expired = x.Expires && x.Expires <= Date.now() / 1000
  const syncSection =
    x.Kind === 'group' && (syncWorkers.length || acStates.length)
      ? `<div class="sync-section">
          <div class="spread"><h3>协同同步节点</h3>${syncBadgeHTML(syncProj)}</div>
          ${syncProj?.ConfigDrift ? '<div class="sync-warn">检测到多个在线节点的同步规则摘要不一致，请确认各插件配置一致。</div>' : ''}
          <div class="sync-worker-grid">${syncWorkers
            .map(
              (w) => `<div class="sync-worker-card"><div class="actions"><b>${esc(w.Name || w.WorkerID)}</b><span class="pill ${w.Online ? 'ok' : 'off'}">${w.Online ? '在线' : '离线'}</span>${w.ActiveLeases > 0 ? `<span class="pill info">负责 ${w.ActiveLeases} 个目标</span>` : w.Online ? '<span class="pill">热备待命</span>' : ''}</div><small>${[w.AccountHint ? '账号 ' + w.AccountHint : '', '心跳 ' + fmt(w.LastSeenAt)].filter(Boolean).map(esc).join(' · ')}</small>${w.LastError ? `<small class="danger">异常：${esc(w.LastError)}</small>` : ''}</div>`,
            )
            .join('')}</div>
          ${acStates
            .map(
              (ac) => `<small class="sync-ac-line">自动建群${ac.GroupName ? `（${esc(ac.GroupName)}）` : ''}：已建 ${ac.CreatedCount} 群 · 下一编号 ${ac.NextIndex}${ac.InFlightWorker ? ` · 建群中（${esc(ac.InFlightWorker)}）` : ''}${ac.LastCreatedAt ? ` · 最近建群 ${fmt(ac.LastCreatedAt)}` : ''}</small>`,
            )
            .join('')}
        </div>`
      : ''
  const mergeTarget =
    x.Kind === 'group' && x.Merge
      ? (c.projects || []).find((item) => item.Kind === 'group' && item.Slug === x.Merge)
      : null
  const mergeSection =
    x.Kind === 'group' && x.Merge
      ? `<div class="merge-hint"><p>当前已并流至 <b>${esc(mergeTarget ? `${mergeTarget.Title} / ${x.Merge}` : x.Merge)}</b>，子群分流与长按互动均统计在目标活码中；此处仅记录本入口带来的访问。</p>${
          (x.Targets || []).length
            ? '<small>下方列表为开启并流前保留的历史目标，并流期间不会参与分流。</small>'
            : ''
        }</div>`
      : ''
  const d = modal(
    '访问详情',
    `<div class="inspect-kpis cols-4">
      <div class="inspect-kpi"><small>累计访问</small><b>${x.Hits.toLocaleString()}</b></div>
      <div class="inspect-kpi"><small>今日访问</small><b>${x.Today.toLocaleString()}</b></div>
      <div class="inspect-kpi"><small>累计互动</small><b>${x.Actions.toLocaleString()}</b></div>
      <div class="inspect-kpi"><small>运行状态</small><b><span class="status ${x.Disabled || expired ? 'off' : ''}">${x.Disabled ? '已停用' : expired ? '已过期' : '运行中'}</span></b></div>
    </div>
    ${mergeSection}
    ${
      (x.Targets || []).length
        ? `<div class="detail-block"><h3>分流目标明细 (${x.Targets.length})</h3><div class="detail-targets">${x.Targets.map((t, i) => {
            const leaseHolder = leaseByKey.get(t.ExternalKey) || t.SyncedBy
            const pending = x.Kind === 'group' && isPendingSyncTarget(t)
            const syncPill = pending
              ? '<span class="pill pending">待同步</span>'
              : t.AutoManaged
                ? '<span class="pill info">自动同步</span>'
                : ''
            const hitPct = t.Limit > 0 ? Math.min(100, Math.round((t.Hits * 100) / t.Limit)) : 0
            const memPct = t.MemberLimit > 0 && t.MemberUpdatedAt ? Math.min(100, Math.round((t.MemberCount * 100) / t.MemberLimit)) : 0
            return `<div class="detail-target-row">
              <div class="detail-target-main">
                <div class="actions">${t.Group ? `<span class="pill info">${esc(t.Group)}</span>` : ''}${syncPill}<b>${esc(t.Label || '目标 ' + (i + 1))}</b>${t.Disabled ? '<span class="pill off">已停用</span>' : ''}</div>
                <small>${pending ? '等待上传二维码' : `访问 ${t.Hits} / ${t.Limit || '不限'}`} · 互动 ${t.Actions}${x.Kind === 'group' && (t.MemberUpdatedAt || t.MemberLimit) ? ` · 群人数 ${t.MemberUpdatedAt ? t.MemberCount : '未同步'}${t.MemberLimit ? '/' + t.MemberLimit : ''}` : ''}${leaseHolder ? ` · 节点 ${esc(leaseHolder)}` : ''}</small>
                ${t.Limit > 0 ? `<div class="usage-bar" title="访问配额 ${hitPct}%"><span style="width:${hitPct}%"></span></div>` : memPct > 0 ? `<div class="usage-bar" title="群人数 ${memPct}%"><span style="width:${memPct}%"></span></div>` : ''}
              </div>
              <button type="button" data-reset="${t.ID}">清零</button>
            </div>`
          }).join('')}</div></div>`
        : ''
    }
    ${syncSection}
    <div class="detail-block">
      <div class="spread"><h3>最近来源 (${Visits.length})</h3><button type="button" data-reset="" class="danger">清空访问数据</button></div>
      <div class="table-wrap">${
        Visits.length
          ? `<table class="data-table"><thead><tr><th>IP 地址</th><th>归属省市</th><th>设备 / 平台</th><th>来源渠道</th><th>最近访问</th><th>次数</th></tr></thead><tbody>${Visits.map(
              (v) =>
                `<tr><td><code>${esc(v.IP)}</code></td><td>${v.Province ? esc(formatRegion(v.Province, v.City, ' ')) : '未知'}</td><td>${esc(deviceLabel(v.Device))} / ${esc(platformLabel(v.App))}</td><td>${esc(v.Campaign || '直接访问')}</td><td>${fmt(v.Last)}</td><td><b>${v.Count}</b></td></tr>`,
            ).join('')}</tbody></table>`
          : empty('暂无访问记录')
      }</div>
    </div>`,
    null,
    '',
    'dialog',
    { size: 'wide', subtitle: `${esc(x.Title)} · /s/${esc(x.Slug)}` },
  )
  for (const el of $$('[data-reset]', d)) {
    bindAction(el, async () => {
      const targetName = el.dataset.reset
        ? x.Kind === 'group'
          ? '该目标的访问次数与去重记录（不影响项目总访问和已同步群人数）'
          : '该目标的访问次数与去重记录（保留项目总访问）'
        : x.Kind === 'group'
          ? '整个项目的全部访问统计与去重记录（不影响已同步群人数）'
          : '整个项目的全部访问统计与去重记录'
      if (!(await confirmModal('确认清零统计', `确定清除${targetName}？此操作不可撤销。`, '确认清零'))) return
      await post(projectPath(x, '/reset'), { Target: el.dataset.reset })
      toast('统计数据已清零', 'ok')
      await c.refresh()
      if (el.isConnected && d.open) await detail(c, x)
    })
  }
}
export function projectRows(c, list, selectable = false, syncProjects = null) {
  const rows = $('#rows', c.main)
  const allProjects = c.projects || []
  const groupBySlug = new Map()
  const incomingMergeCounts = new Map()
  for (const item of allProjects) {
    if (item.Kind !== 'group') continue
    groupBySlug.set(item.Slug, item)
    if (item.Merge) {
      incomingMergeCounts.set(item.Merge, (incomingMergeCounts.get(item.Merge) || 0) + 1)
    }
  }
  rows.innerHTML =
    list
      .map((p, i) => {
        const expired = p.Expires && p.Expires <= Date.now() / 1000
        const targetCount = (p.Targets || []).length
        const modeText = modeShort[p.Mode] || '顺序'
        const limitPct = p.Limit > 0 ? Math.min(100, Math.round((p.Hits * 100) / p.Limit)) : 0
        const isMergedGroup = p.Kind === 'group' && !!p.Merge
        const mergeTarget = isMergedGroup ? groupBySlug.get(p.Merge) : null
        const incomingCount = p.Kind === 'group' ? incomingMergeCounts.get(p.Slug) || 0 : 0
        const hasAutoSync = p.Kind === 'group' && (p.Targets || []).some((t) => t.AutoManaged)
        const pendingSyncCount =
          p.Kind === 'group' ? (p.Targets || []).filter(isPendingSyncTarget).length : 0
        const syncPills = p.Kind === 'group' ? syncBadgeHTML(syncProjects?.[p.Slug]) : ''
        const metaHTML = isMergedGroup
          ? `<span class="pill info">并流 → ${esc(mergeTarget ? mergeTarget.Title : p.Merge)}</span>${p.Limit > 0 ? `<span>访问上限 ${p.Hits}/${p.Limit}</span>` : ''}`
          : `<span>${targetCount} 个目标</span><span>${modeText}</span>${hasAutoSync ? '<span>自动同步</span>' : ''}${pendingSyncCount > 0 ? `<span class="pill pending">${pendingSyncCount} 个待同步</span>` : ''}${syncPills}${incomingCount > 0 ? `<span class="pill info">接收 ${incomingCount} 个并流</span>` : ''}${p.Tabs ? '<span>分组标签</span>' : ''}${p.Sticky ? '<span>7天去重</span>' : ''}${p.Limit > 0 ? `<span>访问上限 ${p.Hits}/${p.Limit}</span>` : ''}`
        return `<div class="project ${selectable ? 'selectable' : ''}" data-row="${i}">${selectable ? `<input type="checkbox" data-batch-item value="${esc(p.Slug)}" aria-label="选择项目">` : ''}${badge(p.Kind, Object.keys(descriptions).indexOf(p.Kind))}
 <div class="title"><b>${esc(p.Title)}</b><a target="_blank" rel="noopener" href="${esc(p.URL)}">${names[p.Kind]} · /s/${esc(p.Slug)}</a><div class="meta-row">${metaHTML}</div>${p.Limit > 0 ? `<div class="usage-bar" title="访问配额已用 ${limitPct}%"><span style="width:${limitPct}%"></span></div>` : ''}</div>
 <span class="status ${p.Disabled || expired ? 'off' : ''}">${p.Disabled ? '已停用' : expired ? '已过期' : '运行中'}</span>
 <div class="count" data-act="detail" role="button" tabindex="0" title="点击查看访问详情"><b>${p.Hits.toLocaleString()}</b><small>今日 ${p.Today}</small></div>
 <div class="actions"><button type="button" class="icon" data-act="copy" title="复制推广链接" aria-label="复制推广链接">${icon('copy', 15)}</button><button data-act="share">分享</button><button data-act="edit">编辑</button><button data-act="more" aria-label="更多操作">${icon('more')}</button></div></div>`
      })
      .join('') || empty('暂无项目', '新建项目后，可在这里管理和分享。')
  rows.onclick = (e) => {
    const el = e.target.closest('[data-act]')
    if (!el) return
    const p = list[el.closest('[data-row]').dataset.row]
    switch (el.dataset.act) {
      case 'copy':
        return copy(p.URL)
      case 'edit':
        return openEdit(c, p)
      case 'share':
        return openShare(c, p)
      case 'detail':
        return openDetail(c, p)
    }
    return openMore(c, p)
  }
}
export function projectList(c) {
  const { page, main } = c
  const getList = () => (c.projects || []).filter((p) => p.Kind === page)
  let statusFilter = 'all'
  let sortBy = 'updated'
  let keyword = ''
  let syncProjects = null
  let listMutationSeq = 0
  const computeSnapshot = (items, syncMap) => JSON.stringify([items || [], syncMap || null])
  let lastSnapshot = computeSnapshot(c.projects, syncProjects)

  const getFiltered = () => {
    const nowSec = Date.now() / 1000
    const q = keyword.trim().toLowerCase()
    const out = getList().filter((p) => {
      const expired = !!(p.Expires && p.Expires <= nowSec)
      const active = !p.Disabled && !expired
      if (statusFilter === 'active' && !active) return false
      if (statusFilter === 'disabled' && !p.Disabled) return false
      if (statusFilter === 'expired' && !expired) return false
      if (q && !(p.Title + p.Slug).toLowerCase().includes(q)) return false
      return true
    })
    if (sortBy === 'hits') out.sort((a, b) => b.Hits - a.Hits)
    else if (sortBy === 'today') out.sort((a, b) => b.Today - a.Today || b.Hits - a.Hits)
    return out
  }

  const initialList = getList()
  main.innerHTML =
    heading(
      names[page],
      descriptions[page],
      `${page === 'short' ? '<button id="batch">批量创建</button>' : ''}${page === 'group' ? '<button id="sync-nodes">同步节点</button>' : ''}<button id="new" class="primary">${icon('plus')}新建${names[page]}</button>`,
    ) +
    `<section class="panel" id="proj-panel">
      <div class="spread toolbar">
        <h2>全部项目 <small id="proj-count">${initialList.length}</small></h2>
        <div class="actions list-tools">
          <div class="segments" id="proj-status">
            <button type="button" class="selected" data-st="all">全部</button>
            <button type="button" data-st="active">运行中</button>
            <button type="button" data-st="disabled">已停用</button>
            <button type="button" data-st="expired">已过期</button>
          </div>
          <select id="proj-sort" aria-label="排序方式">
            <option value="updated">最近更新</option>
            <option value="hits">累计访问</option>
            <option value="today">今日访问</option>
          </select>
          <span class="input search">${icon('search', 16)}<input type="search" placeholder="搜索标题或短码"></span>
        </div>
      </div>
    ${batchBar()}
    <div id="rows"></div></section>`
  $('#new').onclick = () => edit(c, page)
  const syncBatch = bindBatch($('#proj-panel', c.main), async (slugs) => {
    if (!(await confirmModal('批量删除项目', `确认永久删除所选 ${slugs.length} 个项目及其全部访问数据？`, '确认删除'))) return
    await post('projects/batch-delete', { Slugs: slugs })
    toast(`已删除 ${slugs.length} 个项目`, 'ok')
    await c.refresh()
  })
  const redrawRows = () => {
    const panel = $('#proj-panel', c.main)
    if (!panel?.isConnected) return
    const checkedSlugs = new Set($$('[data-batch-item]:checked', panel).map((el) => el.value))
    const list = getList()
    const filtered = getFiltered()
    $('#proj-count', c.main).textContent =
      filtered.length === list.length ? `${list.length}` : `${filtered.length} / ${list.length}`
    projectRows(c, filtered, true, syncProjects)
    if (checkedSlugs.size) {
      for (const el of $$('[data-batch-item]', panel)) {
        if (checkedSlugs.has(el.value)) el.checked = true
      }
    }
    syncBatch()
  }
  c.onProjectsChange = () => {
    listMutationSeq++
    lastSnapshot = computeSnapshot(c.projects, syncProjects)
    syncNavCounts(c.projects)
    redrawRows()
  }
  redrawRows()
  const loadSyncSummary = async () => {
    if (page !== 'group') return
    const data = await api('sync/status').catch(() => null)
    if (!data || !$('#proj-panel', c.main)?.isConnected) return
    syncProjects = data.Projects || {}
    lastSnapshot = computeSnapshot(c.projects, syncProjects)
    redrawRows()
  }
  if (page === 'group') {
    loadSyncSummary()
    $('#sync-nodes', c.main).onclick = () => openSyncNodesModal(c, loadSyncSummary)
  }
  const panel = $('#proj-panel', c.main)
  onPageResume(panel, async () => {
    const seq = listMutationSeq
    const [nextProjects, syncData] = await Promise.all([
      api('projects'),
      page === 'group' ? api('sync/status').catch(() => null) : null,
    ])
    if (!panel.isConnected || seq !== listMutationSeq || $('dialog[open]')) return
    const nextSync = page === 'group' && syncData ? syncData.Projects || {} : syncProjects
    const nextSnap = computeSnapshot(nextProjects, nextSync)
    c.projects = nextProjects
    syncProjects = nextSync
    if (nextSnap !== lastSnapshot) {
      lastSnapshot = nextSnap
      syncNavCounts(c.projects)
      redrawRows()
    }
  })
  $('.search input', c.main).oninput = (e) => {
    keyword = e.target.value
    redrawRows()
  }
  $$('#proj-status button', c.main).forEach((btn) => {
    btn.onclick = () => {
      statusFilter = btn.dataset.st
      $$('#proj-status .selected', c.main).forEach((x) => x.classList.remove('selected'))
      btn.classList.add('selected')
      redrawRows()
    }
  })
  $('#proj-sort', c.main).onchange = (e) => {
    sortBy = e.target.value
    redrawRows()
  }
  if ($('#batch'))
    $('#batch').onclick = () => {
      const d = modal(
        '批量创建短网址',
        `${area('URLs', '每行输入一个完整网址（最多 100 条）', '', 'https://example.com/a\nhttps://example.com/b', 'rows="7"')}<div class="spread"><small id="batch-url-count">已识别 0 条 / 上限 100 条</small><small>默认使用网址域名作为项目标题</small></div>`,
        async (v) => {
          const urls = lines(v.URLs)
          if (!urls.length) throw Error('请输入至少一个网址')
          const items = urls.map((link) => {
            try {
              return {
                Kind: 'short',
                Title: new URL(link).hostname,
                Targets: [{ URL: link }],
              }
            } catch {
              throw Error('网址格式无效：' + link)
            }
          })
          await post('batch', items)
          toast(`成功创建 ${items.length} 条短网址`, 'ok')
          await c.refresh()
        },
        '批量创建',
        'dialog',
        { size: 'medium' },
      )
      const ta = $('textarea[name="URLs"]', d)
      const counter = $('#batch-url-count', d)
      if (ta && counter) {
        ta.oninput = () => {
          const n = lines(ta.value).length
          counter.textContent = `已识别 ${n} 条 / 上限 100 条`
          counter.classList.toggle('danger', n > 100)
        }
      }
    }
}
