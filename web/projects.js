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
  toggle,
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
} from './ui.js'
import { pickAsset } from './tools.js'

export const descriptions = {
  group: '按扫码次数切换群二维码',
  service: '为访客分配在线客服',
  channel: '追踪来源渠道与访问设备',
  short: '缩短网址并分流访问',
}
const audiences = {
  '': '不限设备',
  wechat: '微信内',
  qq: 'QQ 内',
  douyin: '抖音内',
  mobile: '手机',
  desktop: '电脑',
  ios: 'iOS',
  android: 'Android',
}
const modes = {
  sequence: '顺序分配 · 达到阈值后切换',
  round: '轮询 · 依次均分流量',
  random: '随机分配',
  device: '按访问设备',
}
const devices = {
  '': '通用',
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
const number = (k, label, v = 0) => field(k, label, v, 'number', 'min="0" required')
const image = (k, label, v) => {
  const safeSrc = v ? esc(v) : ''
  return `<div class="asset-input">${field(k, label, v, 'text', 'placeholder="粘贴图片链接或选择素材"')}<img class="asset-preview" ${safeSrc ? `src="${safeSrc}"` : 'hidden'} alt="预览"><button type="button" class="pick">选图</button></div>`
}
function syncAssetPreview(input) {
  const img = input.closest('.asset-input')?.querySelector('.asset-preview')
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

function targetSyncMeta(k, t) {
  if (k !== 'group' || (!t.MemberUpdatedAt && !t.QRUpdatedAt && !t.AutoManaged)) return ''
  const parts = []
  if (isPendingSyncTarget(t)) {
    parts.push('<span class="pill pending">待同步</span>')
  } else if (t.AutoManaged) {
    parts.push('<span class="pill info">自动同步</span>')
  }
  if (t.MemberUpdatedAt) {
    const full = t.MemberLimit > 0 && t.MemberCount >= t.MemberLimit
    parts.push(
      `<span class="pill ${full ? 'warn' : 'ok'}">群人数 ${t.MemberCount}${t.MemberLimit > 0 ? ' / ' + t.MemberLimit : ''}${full ? '（已满）' : ''}</span>`,
    )
  }
  if (t.QRExpiresAt > 0) {
    const remain = t.QRExpiresAt - Math.floor(Date.now() / 1000)
    if (remain <= 0) parts.push('<span class="pill off">二维码已过期</span>')
    else if (remain <= 86400) parts.push('<span class="pill warn">24小时内过期</span>')
  }
  if (t.QRNote) parts.push(`<small>${esc(t.QRNote)}</small>`)
  else if (t.MemberUpdatedAt) parts.push(`<small>同步于 ${fmt(t.MemberUpdatedAt)}</small>`)
  if (t.SyncedBy) parts.push(`<small>节点：${esc(t.SyncedBy)}</small>`)
  return `<div class="meta-row">${parts.join('')}</div>`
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
  const d = modal('群活码协同同步节点', '<div class="loading">正在加载节点状态…</div>')
  d.classList.add('wide')
  async function loadNodes() {
    const data = await api('sync/status')
    if (!d.isConnected || !d.open) return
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
          ? workers
              .map(
                (w) => `<div class="line">
                  <span>
                    <b>${esc(w.Name || w.WorkerID)}</b>
                    <span class="pill ${w.Online ? 'ok' : 'off'}">${w.Online ? '在线' : '离线'}</span>
                    ${w.ActiveLeases > 0 ? `<span class="pill info">负责 ${w.ActiveLeases} 个目标</span>` : w.Online ? '<span class="pill">热备待命</span>' : ''}
                    <small>${[w.AccountHint ? '账号 ' + w.AccountHint : '', w.Version ? '版本 ' + w.Version : '', w.IP ? 'IP ' + w.IP : '', '最后心跳 ' + fmt(w.LastSeenAt)].filter(Boolean).map(esc).join(' · ')}</small>
                    ${w.Slugs?.length ? `<small>托管项目：${esc(w.Slugs.join('、'))}</small>` : ''}
                    ${w.LastError ? `<small class="off">最近异常：${esc(w.LastError)}</small>` : ''}
                  </span>
                  <button type="button" class="danger" data-del-worker="${esc(w.WorkerID)}" data-del-name="${esc(w.Name || w.WorkerID)}">移除</button>
                </div>`,
              )
              .join('')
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
        if (d.isConnected && d.open) await loadNodes()
      })
    }
  }
  await loadNodes()
}
function targetHTML(k, t) {
  const scan = ['group', 'service'].includes(k)
  const synced = k === 'group' && hasSyncTelemetry(t)
  const autoChecked = k === 'group' && (t.AutoManaged || synced)
  return `<fieldset data-id="${esc(t.ID)}"><div class="spread"><b>目标 <span class="number"></span></b><div class="actions">
 <button type="button" class="link up">上移</button><button type="button" class="link down">下移</button>
 <button type="button" class="link danger remove">移除</button></div></div>
 ${field('Label', k === 'service' ? '客服微信号' : '目标名称', t.Label)}
 ${scan ? `<div class="target-group-row">${field('Group', '分组标签（如：微信、支付宝）', t.Group, 'text', 'maxlength="40" list="tab-group-presets" placeholder="例如：微信、支付宝"')}</div>` : ''}
 ${k === 'group' ? `${toggle('AutoManaged', synced ? '由插件自动同步二维码（已接入自动同步）' : '由插件自动同步二维码（暂不上传，上传前不参与分流）', autoChecked, synced ? 'disabled' : '')}<small class="sync-pending-hint" hidden>保存为待同步占位目标后，可在 rswxrobot 群活码插件中绑定此目标自动上传二维码；上传前不会向访客展示。</small>` : ''}
 ${scan ? image('Image', '二维码图片', t.Image) : ''}
 ${field('URL', scan ? '或填写链接，自动生成二维码' : '目标网址', t.URL, 'text', 'placeholder="https://"')}
 <div class="grid">${number('TargetLimit', '访问阈值 · 0 不限', t.Limit)}${k === 'group' ? number('MemberLimit', '群人数上限 · 0 不限（扫码上限200）', t.MemberLimit || 0) : ''}${select('Device', '设备分流规则', devices, t.Device)}</div>
 ${targetSyncMeta(k, t)}
 <div class="spread">${toggle('Disabled', '停用此目标', t.Disabled)}${t.ID ? `<small>访问 ${t.Hits} 次 · 互动 ${t.Actions} 次</small>` : ''}</div></fieldset>`
}
export function edit(c, k, p = {}) {
  const domains = {
    '': '默认域名',
    ...Object.fromEntries((c.state.Settings.Domains || []).map((d) => [d, d])),
  }
  const groups = {
    '': '不并流',
    ...Object.fromEntries(
      c.projects
        .filter((x) => x.Kind === 'group' && p.Slug !== x.Slug && !x.Merge)
        .map((x) => [x.Slug, x.Title + ' / ' + x.Slug]),
    ),
  }
  const scan = ['group', 'service'].includes(k)
  const maxVisits = !c.user.Admin && c.user.MaxVisits > 0 ? c.user.MaxVisits : 0
  const limitLabel = maxVisits ? `总访问上限 · 组限制 ${maxVisits}` : '总访问上限 · 0 不限'
  const limitExtra = maxVisits ? `min="1" max="${maxVisits}" required` : 'min="0" required'
  const limitDefault = p.Limit || maxVisits
  const d = modal(
    (p.Slug ? '编辑' : '新建') + names[k],
    `<div class="grid">${field('Title', '项目标题', p.Title, 'text', 'required maxlength="100" placeholder="为项目起个名字"')}
 ${field('Slug', '短码', p.Slug, 'text', p.Slug ? 'readonly' : 'placeholder="留空自动生成"')}</div>
 ${area('Note', '页面说明', p.Note, '展示给访客的文字')}
 ${k === 'group' ? image('Cover', '封面图片', p.Cover) : ''}
 ${k === 'service' ? field('Hours', '在线时间（北京时间）', p.Hours, 'text', 'placeholder="09:00-18:00"') : ''}
 ${k === 'group' ? select('Merge', '并流到其他群活码', groups, p.Merge) : ''}
 ${select('Mode', '展示与分流', modes, p.Mode)}
 ${scan ? `${toggle('Tabs', '开启分组标签页（按分组切换展示，组内仍按上方规则分流）', p.Tabs)}<datalist id="tab-group-presets"><option value="微信"><option value="支付宝"></datalist>` : ''}
 ${k === 'group' ? toggle('ShowMemberCount', '在公开落地页显示当前群人数（默认关闭）', p.ShowMemberCount) : ''}
 <div id="targets"></div><button type="button" class="soft" id="add">${icon('plus', 16)} 添加目标</button>
 <details><summary>访问规则与域名</summary>
 <div class="grid">${select('Audience', '允许访问', audiences, p.Audience)}${field('Expires', '到期时间', iso(p.Expires), 'datetime-local')}
 ${field('Limit', limitLabel, limitDefault, 'number', limitExtra)}${field('Fallback', '无法访问时的备用链接', p.Fallback, 'url')}</div>
 ${select('Domain', '短链域名', domains, p.Domain)}<div class="grid">${select('Entry', '入口域名', domains, p.Entry)}${select('Landing', '落地域名', domains, p.Landing)}</div>
 ${k === 'short' ? area('Pool', '轮询落地域名 · 每行一个已授权域名，使用时留空固定落地域名', (p.Pool || []).join('\n')) : ''}
 ${area('Blocked', '禁止访问的 IP，每行一条', (p.Blocked || []).join('\n'))}
 ${toggle('Sticky', '7 天内同一浏览器固定目标，重复访问不计数', p.Sticky)}
 ${toggle('Notify', '达到阈值时通知（需服务端配置）', p.Notify)}</details>`,
    async (v) => {
      const project = {
        Kind: k,
        ProjectID: p.ProjectID,
        Version: p.Version,
        Targets: [],
        Sticky: !!v.Sticky,
        Notify: !!v.Notify,
        Tabs: !!v.Tabs,
        ShowMemberCount: k === 'group' ? !!v.ShowMemberCount : false,
        Disabled: !!p.Disabled,
        Expires: unix(v.Expires),
        Limit: Number(v.Limit),
        Pool: lines(v.Pool || ''),
        Blocked: lines(v.Blocked),
      }
      for (const key of [
        'Title',
        'Slug',
        'Mode',
        'Audience',
        'Note',
        'Cover',
        'Merge',
        'Hours',
        'Domain',
        'Entry',
        'Landing',
        'Fallback',
      ])
        project[key] = (v[key] ?? p[key] ?? '').trim()
      for (const f of $$('fieldset', d)) {
        const t = { ...p.Targets?.find((item) => item.ID === f.dataset.id), ID: f.dataset.id }
        for (const el of $$('[name]', f))
          t[el.name === 'TargetLimit' ? 'Limit' : el.name] =
            el.type === 'checkbox'
              ? el.checked
              : el.type === 'number'
                ? Number(el.value)
                : el.value.trim()
        project.Targets.push(t)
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
    p.Slug ? '保存修改' : '创建项目',
  )
  const renumber = () => {
    const targets = $$('fieldset', d)
    targets.forEach((f, i) => {
      $('.number', f).textContent = i + 1
      $('.up', f).disabled = i === 0
      $('.down', f).disabled = i === targets.length - 1
    })
  }
  const tabsToggle = $('input[name="Tabs"]', d)
  const syncTabs = () => {
    const on = !!tabsToggle?.checked
    for (const row of $$('.target-group-row', d)) {
      row.hidden = !on
      const inp = $('input[name="Group"]', row)
      if (inp) inp.required = on
    }
  }
  if (tabsToggle) tabsToggle.onchange = syncTabs
  const syncTargetAutoMode = (f) => {
    if (k !== 'group' || !f) return
    const auto = !!$('input[name="AutoManaged"]', f)?.checked
    const imgInput = $('input[name="Image"]', f)
    const urlInput = $('input[name="URL"]', f)
    const hint = $('.sync-pending-hint', f)
    const pending = auto && !imgInput?.value.trim() && !urlInput?.value.trim()
    if (hint) hint.hidden = !pending
    if (imgInput) {
      imgInput.placeholder = auto
        ? '留空等待插件自动上传，也可粘贴图片链接或选图'
        : '粘贴图片链接或选择素材'
    }
    if (urlInput) {
      urlInput.placeholder = auto ? '留空等待插件自动上传，或填写 https://' : 'https://'
    }
  }
  const add = (t) => {
    $('#targets', d).insertAdjacentHTML('beforeend', targetHTML(k, t))
    renumber()
    syncTabs()
    syncTargetAutoMode($('#targets fieldset:last-child', d))
  }
  for (const t of p.Targets || [{}]) add(t)
  $('#add', d).onclick = () => {
    const defaultAuto =
      k === 'group' && $$('fieldset input[name="AutoManaged"]', d).some((el) => el.checked)
    add(defaultAuto ? { AutoManaged: true } : {})
    $('fieldset:last-child', d).scrollIntoView({ block: 'center' })
  }
  $('.dialog-body', d).oninput = (e) => {
    if (e.target.matches('.asset-input input')) syncAssetPreview(e.target)
    if (e.target.matches('input[name="Image"], input[name="URL"]')) {
      syncTargetAutoMode(e.target.closest('fieldset'))
    }
  }
  $('.dialog-body', d).onchange = (e) => {
    if (e.target.matches('input[name="AutoManaged"]')) {
      syncTargetAutoMode(e.target.closest('fieldset'))
    }
  }
  $('.dialog-body', d).onclick = async (e) => {
    const el = e.target.closest('button')
    if (!el) return
    const f = el.closest('fieldset')
    if (el.matches('.up, .down')) {
      if (el.matches('.up')) f.previousElementSibling?.before(f)
      else f.nextElementSibling?.after(f)
      renumber()
      f.scrollIntoView({ block: 'nearest' })
    }
    if (el.matches('.remove')) {
      f.remove()
      renumber()
    }
    if (el.matches('.pick')) {
      const inp = $('input', el.parentNode)
      await pickAsset(c, inp)
      syncAssetPreview(inp)
      syncTargetAutoMode(f)
    }
  }
}
function share(p) {
  const d = modal(
    '分享' + names[p.Kind],
    `<div class="qr"><h3>${esc(p.Title)}</h3><img alt="分享二维码" src="/qr/${p.Slug}"><pre>${esc(p.URL)}</pre>
 <div class="actions"><button type="button" class="primary">${icon('copy', 16)}复制链接</button><a class="btn" download="${p.Slug}.png" href="/qr/${p.Slug}">${icon('download', 16)}下载二维码</a><a class="btn" target="_blank" rel="noopener" href="${esc(p.URL)}">新窗口打开 ↗</a></div></div>`,
  )
  $('.qr button', d).onclick = () => copy(p.URL)
}
const projectPath = (p, action = '') =>
  `projects/${p.Slug}${action}?project=${p.ProjectID}&version=${p.Version}`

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
  const [{ Visits, Project: x }, syncData] = await Promise.all([
    api(projectPath(p) + '&view=visits'),
    p.Kind === 'group' ? api('sync/status?slug=' + encodeURIComponent(p.Slug)).catch(() => null) : null,
  ])
  if (!previous?.isConnected || !$('#dialog').open) return
  const syncProj = syncData?.Projects?.[x.Slug]
  const syncWorkers = syncData?.Workers || []
  const leaseByKey = new Map()
  for (const lv of syncProj?.Leases || []) {
    if (lv.ScopeKind === 'target' && lv.Active) leaseByKey.set(lv.ScopeKey, lv.HolderName || lv.HolderID)
  }
  const acStates = syncProj?.AutoCreateStates || []
  const syncSection =
    x.Kind === 'group' && (syncWorkers.length || acStates.length)
      ? `<div class="sync-section">
          <div class="spread"><h3>协同同步节点</h3>${syncBadgeHTML(syncProj)}</div>
          ${syncProj?.ConfigDrift ? '<div class="sync-warn">检测到多个在线节点的同步规则摘要不一致，请确认各插件配置一致。</div>' : ''}
          ${syncWorkers
            .map(
              (w) => `<div class="line"><span><b>${esc(w.Name || w.WorkerID)}</b> <span class="pill ${w.Online ? 'ok' : 'off'}">${w.Online ? '在线' : '离线'}</span>${w.ActiveLeases > 0 ? ` <span class="pill info">负责 ${w.ActiveLeases} 个目标</span>` : w.Online ? ' <span class="pill">热备待命</span>' : ''}<small>${[w.AccountHint ? '账号 ' + w.AccountHint : '', '心跳 ' + fmt(w.LastSeenAt)].filter(Boolean).map(esc).join(' · ')}</small>${w.LastError ? `<small class="off">异常：${esc(w.LastError)}</small>` : ''}</span></div>`,
            )
            .join('')}
          ${acStates
            .map(
              (ac) => `<small class="sync-ac-line">自动建群${ac.GroupName ? `（${esc(ac.GroupName)}）` : ''}：已建 ${ac.CreatedCount} 群 · 下一编号 ${ac.NextIndex}${ac.InFlightWorker ? ` · 建群中（${esc(ac.InFlightWorker)}）` : ''}${ac.LastCreatedAt ? ` · 最近建群 ${fmt(ac.LastCreatedAt)}` : ''}</small>`,
            )
            .join('')}
        </div>`
      : ''
  const d = modal(
    '访问详情',
    `<h3>${esc(x.Title)}</h3><p>累计 ${x.Hits} 次 · 今日 ${x.Today} 次 · 互动 ${x.Actions} 次</p>
 ${(x.Targets || [])
   .map((t, i) => {
     const leaseHolder = leaseByKey.get(t.ExternalKey) || t.SyncedBy
     const pending = x.Kind === 'group' && isPendingSyncTarget(t)
     const syncPill = pending
       ? '<span class="pill pending">待同步</span> '
       : t.AutoManaged
         ? '<span class="pill info">自动同步</span> '
         : ''
     return `<div class="line"><b>${t.Group ? `<span class="pill info">${esc(t.Group)}</span> ` : ''}${syncPill}${esc(t.Label || '目标 ' + (i + 1))}</b><small>${t.Disabled ? '已关闭' : pending ? '等待上传二维码' : t.Hits + ' / ' + (t.Limit || '不限')} · 互动 ${t.Actions}${x.Kind === 'group' && (t.MemberUpdatedAt || t.MemberLimit) ? ` · 群人数 ${t.MemberCount}${t.MemberLimit ? '/' + t.MemberLimit : ''}` : ''}${leaseHolder ? ` · 节点 ${esc(leaseHolder)}` : ''}</small><button type="button" data-reset="${t.ID}">清零</button></div>`
   })
   .join('')}
 ${syncSection}
 <div class="spread"><h3>最近来源</h3><button type="button" data-reset="" class="danger">清空访问数据</button></div>
 ${Visits.map((v) => `<div class="line"><span>${esc(v.IP)}${v.Province ? ` · ${esc(formatRegion(v.Province, v.City, ' '))}` : ''} · ${esc(deviceLabel(v.Device))} / ${esc(platformLabel(v.App))}<small>${fmt(v.Last)} ${esc(v.Campaign)}</small></span><b>${v.Count} 次</b></div>`).join('') || empty('暂无访问记录')}`,
  )
  for (const el of $$('[data-reset]', d)) {
    bindAction(el, async () => {
      const targetName = el.dataset.reset ? '该目标的展示与去重记录' : '整个项目的全部访问统计与去重记录'
      if (!(await confirmModal('确认清零统计', `确定清除${targetName}？此操作不可撤销。`, '确认清零'))) return
      await post(projectPath(p, '/reset'), { Target: el.dataset.reset })
      toast('统计数据已清零', 'ok')
      await c.refresh()
      if (el.isConnected && d.open) await detail(c, p)
    })
  }
}
export function projectRows(c, list, selectable = false, syncProjects = null) {
  const rows = $('#rows', c.main)
  rows.innerHTML =
    list
      .map((p, i) => {
        const expired = p.Expires && p.Expires <= Date.now() / 1000
        const targetCount = (p.Targets || []).length
        const modeText = modeShort[p.Mode] || '顺序'
        const limitPct = p.Limit > 0 ? Math.min(100, Math.round((p.Hits * 100) / p.Limit)) : 0
        const hasAutoSync = p.Kind === 'group' && (p.Targets || []).some((t) => t.AutoManaged)
        const pendingSyncCount =
          p.Kind === 'group' ? (p.Targets || []).filter(isPendingSyncTarget).length : 0
        const syncPills = p.Kind === 'group' ? syncBadgeHTML(syncProjects?.[p.Slug]) : ''
        return `<div class="project ${selectable ? 'selectable' : ''}" data-row="${i}">${selectable ? `<input type="checkbox" data-batch-item value="${esc(p.Slug)}" aria-label="选择项目">` : ''}${badge(p.Kind, Object.keys(descriptions).indexOf(p.Kind))}
 <div class="title"><b>${esc(p.Title)}</b><a target="_blank" rel="noopener" href="${esc(p.URL)}">${names[p.Kind]} · /s/${esc(p.Slug)}</a><div class="meta-row"><span>${targetCount} 个目标</span><span>${modeText}</span>${hasAutoSync ? '<span>自动同步</span>' : ''}${pendingSyncCount > 0 ? `<span class="pill pending">${pendingSyncCount} 个待同步</span>` : ''}${syncPills}${p.Tabs ? '<span>分组标签</span>' : ''}${p.Sticky ? '<span>7天去重</span>' : ''}${p.Limit > 0 ? `<span>上限 ${p.Hits}/${p.Limit}</span>` : ''}</div>${p.Limit > 0 ? `<div class="usage-bar" title="访问配额已用 ${limitPct}%"><span style="width:${limitPct}%"></span></div>` : ''}</div>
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
        return edit(c, p.Kind, p)
      case 'share':
        return share(p)
      case 'detail': {
        modal('访问详情', '<div class="loading">正在加载访问明细…</div>')
        return detail(c, p)
      }
    }
    const d = modal(
      esc(p.Title),
      `<div class="grid"><button type="button" id="info">访问详情</button><button type="button" id="direct">复制链接</button><button type="button" id="status">${p.Disabled ? '启用' : '停用'}项目</button><button type="button" class="danger" id="delete">删除项目</button></div>`,
    )
    const form = $('form', d)
    bindAction($('#info', d), () => detail(c, p))
    $('#direct', d).onclick = () => copy(p.URL)
    bindAction($('#status', d), async () => {
      await post(projectPath(p, '/status'), { Disabled: !p.Disabled })
      toast(p.Disabled ? '项目已启用' : '项目已停用', 'ok')
      if (form.isConnected && d.open) d.close()
      await c.refresh()
    })
    bindAction($('#delete', d), async () => {
      if (!(await confirmModal('删除项目', `确认永久删除「${p.Title}」及其全部访问数据？`, '确认删除'))) return
      await api(projectPath(p), 'DELETE')
      toast('项目已删除', 'ok')
      if (form.isConnected && d.open) d.close()
      await c.refresh()
    })
  }
}
export function projectList(c) {
  const { page, projects, main } = c,
    list = projects.filter((p) => p.Kind === page)
  let statusFilter = 'all'
  let sortBy = 'updated'
  let keyword = ''
  let syncProjects = null

  const getFiltered = () => {
    const nowSec = Date.now() / 1000
    const q = keyword.trim().toLowerCase()
    const out = list.filter((p) => {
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

  main.innerHTML =
    heading(
      names[page],
      descriptions[page],
      `${page === 'short' ? '<button id="batch">批量创建</button>' : ''}${page === 'group' ? '<button id="sync-nodes">同步节点</button>' : ''}<button id="new" class="primary">${icon('plus')}新建${names[page]}</button>`,
    ) +
    `<section class="panel" id="proj-panel">
      <div class="spread toolbar">
        <h2>全部项目 <small id="proj-count">${list.length}</small></h2>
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
    const filtered = getFiltered()
    $('#proj-count', c.main).textContent =
      filtered.length === list.length ? `${list.length}` : `${filtered.length} / ${list.length}`
    projectRows(c, filtered, true, syncProjects)
    syncBatch()
  }
  redrawRows()
  const loadSyncSummary = async () => {
    if (page !== 'group') return
    const data = await api('sync/status').catch(() => null)
    if (!data || !$('#proj-panel', c.main)?.isConnected) return
    syncProjects = data.Projects || {}
    redrawRows()
  }
  if (page === 'group') {
    loadSyncSummary()
    $('#sync-nodes', c.main).onclick = () => openSyncNodesModal(c, loadSyncSummary)
  }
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
        `${area('URLs', '每行一个网址，最多 100 条', '', 'https://example.com')}<small id="batch-url-count">已识别 0 条 / 上限 100 条</small>`,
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
