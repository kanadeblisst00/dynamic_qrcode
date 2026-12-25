import {
  $,
  $$,
  esc,
  api,
  post,
  icon,
  names,
  fmt,
  iso,
  unix,
  field,
  area,
  select,
  switchRow,
  segmented,
  unitField,
  setHiddenDisabled,
  lines,
  empty,
  heading,
  modal,
  confirmModal,
  copy,
  toast,
  secret,
  bindForm,
  batchBar,
  bindBatch,
  formatRegion,
  platformLabel,
  deviceLabel,
  formatBytes,
  bindCodeCopy,
  showLightBox,
  onPageResume,
} from './ui.js'
import { renderTrendSVG, bindTrendTooltips } from './analytics.js'

let toolsDialogSeq = 0

function grid(items, choose = false) {
  return `<div class="gallery">${items.map((a, i) => `<div class="asset">${choose ? '' : `<input type="checkbox" class="asset-check" data-batch-item value="${esc(a.ID)}" aria-label="选择素材">`}<img class="asset-thumb" data-preview="${i}" src="${esc(a.URL)}" alt="${esc(a.Name)}" loading="lazy"><div class="asset-meta"><b>${esc(a.Name)}</b><small>${formatBytes(a.Size)}</small></div><div class="actions"><button type="button" data-use="${i}">${choose ? '选择' : '复制地址'}</button>${choose ? '' : `<button type="button" data-del="${i}" aria-label="删除">${icon('trash', 15)}</button>`}</div></div>`).join('')}</div>`
}
const uploader = `<label class="primary btn">${icon('upload', 17)}批量上传<input type="file" hidden multiple accept="image/jpeg,image/png,image/gif"></label>`
async function uploadFiles(fileList, done, dropEl) {
  const arr = [...(fileList || [])]
  if (!arr.length) return
  const data = new FormData()
  for (const f of arr) data.append('image', f)
  if (dropEl) dropEl.classList.add('uploading')
  try {
    const items = await post('assets', data)
    toast(`已上传 ${items.length} 张图片`, 'ok')
    await done(items)
  } finally {
    if (dropEl) dropEl.classList.remove('uploading')
  }
}
function files(el, done) {
  const input = $('input[type=file]', el)
  if (!input) return
  input.onchange = async (e) => {
    const list = e.target.files
    if (!list.length) return
    await uploadFiles(list, done, $('.dropzone', el))
    e.target.value = ''
  }
  const drop = $('.dropzone', el)
  if (drop) {
    drop.ondragover = (e) => {
      e.preventDefault()
      drop.classList.add('dragover')
    }
    drop.ondragleave = () => drop.classList.remove('dragover')
    drop.ondrop = async (e) => {
      e.preventDefault()
      drop.classList.remove('dragover')
      await uploadFiles(e.dataTransfer?.files, done, drop)
    }
  }
}
export async function pickAsset(c, input) {
  if (!c.allowed('assets')) return toast('没有素材库权限，可粘贴图片地址')
  const items = await api('assets')
  if (!input?.isConnected) return
  let keyword = ''
  const d = modal(
    '选择素材',
    `<div class="picker-top">
      <div class="dropzone compact-drop">${uploader}<span>或将 JPG / PNG / GIF 拖拽到此上传</span></div>
      ${items.length ? `<span class="input search picker-search">${icon('search', 16)}<input type="search" id="picker-search" placeholder="搜索素材文件名"></span>` : ''}
    </div>
    <div id="picker-grid"></div>`,
    null,
    '',
    'picker',
    { size: 'wide', subtitle: items.length ? `共 ${items.length} 张可用素材` : '' },
  )
  const choose = (a) => {
    input.value = a.Path
    input.dispatchEvent(new Event('input', { bubbles: true }))
    d.close()
  }
  const drawPicker = () => {
    const filtered = keyword ? items.filter((a) => a.Name.toLowerCase().includes(keyword)) : items
    const box = $('#picker-grid', d)
    box.innerHTML = filtered.length
      ? grid(filtered, true)
      : empty(items.length ? '未找到匹配的素材' : '暂无素材', items.length ? '尝试更换关键词' : '请先上传图片')
    $$('[data-use]', box).forEach((el) => (el.onclick = () => choose(filtered[el.dataset.use])))
    $$('[data-preview]', box).forEach((el) => (el.onclick = () => choose(filtered[el.dataset.preview])))
  }
  drawPicker()
  $('#picker-search', d)?.addEventListener('input', (e) => {
    keyword = e.target.value.trim().toLowerCase()
    drawPicker()
  })
  files(d, (arr) => choose(arr[0]))
}
async function assets(c) {
  let items = await api('assets')
  if (!c.main.isConnected) return
  let keyword = ''
  let lastSnapshot = JSON.stringify(items || [])
  c.main.innerHTML =
    heading('素材库', 'JPG、PNG、GIF，每张至多 5 MB，单次至多 20 张。支持拖拽上传与点击预览。', uploader) +
    `<section class="panel" id="assets-panel">
      <div class="dropzone">${icon('upload', 18)}<span>将图片拖拽到此区域即可快速上传</span></div>
      <div class="spread toolbar assets-bar" id="assets-bar" ${items.length ? '' : 'hidden'}><h2>全部素材 <small id="assets-count">${items.length}</small></h2><span class="input search">${icon('search', 16)}<input type="search" id="asset-search" placeholder="搜索素材文件名"></span></div>
      <div id="assets-batch" ${items.length ? '' : 'hidden'}>${batchBar()}</div>
      <div id="assets-grid"></div>
    </section>`

  const panel = $('#assets-panel', c.main)
  const syncBatch = bindBatch(panel, async (ids) => {
    if (!(await confirmModal('批量删除素材', `确认永久删除所选 ${ids.length} 张素材？正在被项目引用的素材无法删除。`, '确认删除'))) return
    await post('assets/batch-delete', { IDs: ids })
    toast(`已删除 ${ids.length} 张素材`, 'ok')
    await c.refresh()
  })

  const renderAssets = () => {
    if (!panel.isConnected) return
    const checkedIds = new Set($$('[data-batch-item]:checked', panel).map((el) => el.value))
    const bar = $('#assets-bar', panel)
    const batchWrap = $('#assets-batch', panel)
    const container = $('#assets-grid', panel)
    bar.hidden = items.length === 0
    batchWrap.hidden = items.length === 0
    if (!items.length) {
      container.innerHTML = empty('素材库还是空的', '拖拽图片到上方区域，或点击右上角「批量上传」。')
      syncBatch()
      return
    }
    const filtered = keyword ? items.filter((a) => a.Name.toLowerCase().includes(keyword)) : items
    $('#assets-count', panel).textContent =
      filtered.length === items.length ? `${items.length}` : `${filtered.length} / ${items.length}`
    container.innerHTML = filtered.length ? grid(filtered) : empty('未找到匹配的素材')
    if (checkedIds.size) {
      for (const el of $$('[data-batch-item]', container)) {
        if (checkedIds.has(el.value)) el.checked = true
      }
    }
    $$('[data-preview]', container).forEach((el) => {
      el.onclick = () => {
        const a = filtered[el.dataset.preview]
        showLightBox(a.URL, `${a.Name} (${formatBytes(a.Size)})`)
      }
    })
    $$('[data-use]', container).forEach((el) => (el.onclick = () => copy(filtered[el.dataset.use].URL)))
    $$('[data-del]', container).forEach((el) => {
      el.onclick = async () => {
        const a = filtered[el.dataset.del]
        if (!(await confirmModal('删除素材', `确认删除「${a.Name}」？正在被项目引用的素材无法删除。`, '确认删除'))) return
        await api('assets/' + a.ID, 'DELETE')
        toast('素材已删除', 'ok')
        await c.refresh()
      }
    })
    syncBatch()
  }

  files(c.main, c.refresh)
  $('#asset-search', panel).oninput = (e) => {
    keyword = e.target.value.trim().toLowerCase()
    renderAssets()
  }
  renderAssets()

  onPageResume(panel, async () => {
    const nextItems = await api('assets')
    if (!panel.isConnected || $('dialog[open]')) return
    const nextSnap = JSON.stringify(nextItems || [])
    if (nextSnap !== lastSnapshot) {
      items = nextItems
      lastSnapshot = nextSnap
      renderAssets()
    }
  })
}
const scopeModules = {
  ...names,
  keys: '密钥管理',
  users: '成员',
  groups: '用户组',
}
const scopeIcons = {
  group: 'group',
  service: 'service',
  channel: 'channel',
  short: 'short',
  assets: 'assets',
  keys: 'api',
  users: 'members',
  groups: 'layers',
  settings: 'settings',
  account: 'account',
}
const scopeActions = {
  read: '查看',
  create: '创建',
  update: '编辑',
  status: '启停',
  reset: '清零',
  delete: '删除',
  stats: '工作台统计',
  upload: '上传',
  revoke: '撤销',
  audit: '查看审计',
  write: '保存',
  password: '修改密码',
}
function codeBlock(title, code) {
  return `<div class="code-block"><div class="code-head"><span>${esc(title)}</span><button type="button" class="link" data-copy-code>${icon('copy', 14)}复制</button></div><pre>${code}</pre></div>`
}
function apiKeys(c) {
  let keys = c.state.Keys || []
  const { Grants = [] } = c.state
  let lastSnapshot = JSON.stringify(keys)
  const modules = (k) => [...new Set((k.Scopes || []).map((s) => scopeModules[s.split(':')[0]]))]
  const children = (k) => k.ID && keys.some((child) => child.Parent === k.ID)
  c.main.innerHTML =
    heading(
      '开放 API',
      '按模块和操作授权。密钥权限始终受所属账号限制。',
      '<button id="audit">操作记录</button><button id="new" class="primary">创建密钥</button>',
    ) +
    `<section class="panel" id="keys-panel"><h2>访问密钥</h2><div id="keys-list"></div></section>
    <div class="docs-grid">
      <section class="panel"><h2>REST API 调用示例</h2><p>请求头使用 <code>Authorization: Bearer &lt;密钥&gt;</code>。以下示例需要短网址的创建权限。</p>
      ${codeBlock('创建短网址示例', `POST ${esc(c.state.Base)}/api/projects
Content-Type: application/json

{"Kind":"short","Title":"活动","Targets":[{"URL":"https://example.org"}]}`)}
      <p>项目列表仅包含可查看的模块。编辑时保留 ProjectID、Version 和已有目标的 ID。</p>
      ${codeBlock('常用 REST 接口端点', `GET /api/projects
GET /api/projects/{短码}
PUT /api/projects/{短码}
POST /api/projects/batch-delete
GET /api/stats
GET /api/visits
GET /api/assets
POST /api/assets/batch-delete`)}</section>
      <section class="panel"><h2>MCP 服务接入</h2><p>内置 MCP（Model Context Protocol）服务，支持 Streamable HTTP 与 Stdio 两种方式，与开放 API 共用同一套密钥权限、IP 白名单、请求额度与审计日志。</p>
      <p>Streamable HTTP 端点（需携带请求头 <code>Authorization: Bearer &lt;密钥&gt;</code>）：</p>
      ${codeBlock('Streamable HTTP 配置', `{
  "mcpServers": {
    "mashu": {
      "url": "${esc(c.state.Base)}/mcp",
      "headers": {
        "Authorization": "Bearer &lt;你的 API 密钥&gt;"
      }
    }
  }
}`)}
      <p>本地 Stdio 模式（与主服务共用数据库配置）：</p>
      ${codeBlock('Stdio 启动命令', `DATABASE_URL="postgresql://..." MCP_API_KEY="&lt;你的 API 密钥&gt;" ./ylb mcp`)}</section>
    </div>`
  bindCodeCopy(c.main)
  const panel = $('#keys-panel', c.main)
  const updateKeysCache = (nextKeys) => {
    keys = nextKeys || []
    c.state.Keys = keys
    const nextSnap = JSON.stringify(keys)
    if (nextSnap !== lastSnapshot) {
      lastSnapshot = nextSnap
      renderKeysList()
    }
  }
  function edit(k = {}) {
    toolsDialogSeq++
    const parent = keys.find((p) => p.ID === k.Parent)
    const grants = Grants.filter((s) => !k.Parent || (!s.startsWith('keys:') && parent?.Scopes?.includes(s)))
    const sections = new Map()
    for (const s of grants) {
      const [mod, op] = s.split(':')
      if (!sections.has(mod)) sections.set(mod, [])
      sections
        .get(mod)
        .push(
          `<label class="chip-opt"><input type="checkbox" data-scope-box name="${esc(s)}" ${k.Scopes?.includes(s) ? 'checked' : ''}><span>${esc(scopeActions[op] || op)}</span></label>`,
        )
    }
    const d = modal(
      k.ID ? '编辑密钥权限' : '创建密钥',
      `<div class="form-section">
        ${field('Name', '密钥名称', k.Name, 'text', 'required maxlength="100" placeholder="例如：群活码同步插件 / 监控脚本"')}
        <div class="grid cols-3 key-limits-grid">
          <div class="rule-block">
            ${segmented('QuotaMode', '请求额度', { unlimited: '不限', limited: '自定义' }, k.Quota > 0 ? 'limited' : 'unlimited', { compact: true })}
            <div class="conditional-panel" id="key-quota-box"${k.Quota > 0 ? '' : ' hidden'}>
              ${unitField('Quota', '', k.Quota || 0, '次', { min: 1, placeholder: '请求次数上限' })}
            </div>
          </div>
          <div class="rule-block">
            ${segmented('IPMode', '来源 IP 限制', { any: '不限', fixed: '指定 IP' }, k.IP ? 'fixed' : 'any', { compact: true })}
            <div class="conditional-panel" id="key-ip-box"${k.IP ? '' : ' hidden'}>
              ${field('IP', '', k.IP, 'text', 'placeholder="如 203.0.113.10"')}
            </div>
          </div>
          <div class="rule-block">
            ${segmented('ExpiresMode', '有效期', { forever: '长期有效', timed: '指定到期' }, k.Expires ? 'timed' : 'forever', { compact: true })}
            <div class="conditional-panel" id="key-exp-box"${k.Expires ? '' : ' hidden'}>
              ${field('Expires', '', iso(k.Expires), 'datetime-local')}
            </div>
          </div>
        </div>
      </div>
      <div class="form-section">
        <div class="spread scope-bar">
          <div><h3>模块操作授权</h3><small>仅勾选必要操作；项目查看包含访问明细，删除将清除关联数据。</small></div>
          <div class="actions">
            <button type="button" class="link" id="preset-readonly">仅只读</button>
            <button type="button" class="link" id="preset-all">全选</button>
            <button type="button" class="link" id="preset-clear">清空</button>
          </div>
        </div>
        <div class="scope-grid">${[...sections]
          .map(
            ([mod, fields]) =>
              `<div class="scope-card" data-mod="${esc(mod)}">
                <div class="scope-card-head">
                  <span class="scope-card-title">${scopeIcons[mod] ? icon(scopeIcons[mod], 15) : ''}<b>${esc(scopeModules[mod] || mod)}</b></span>
                  <span class="actions"><button type="button" class="link" data-mod-all="${esc(mod)}">全选</button><button type="button" class="link" data-mod-none="${esc(mod)}">清空</button></span>
                </div>
                <div class="chip-multi">${fields.join('')}</div>
              </div>`,
          )
          .join('')}</div>
      </div>`,
      async (v) => {
        const Scopes = grants.filter((s) => v[s])
        if (!Scopes.length) throw Error('请至少选择一项权限')
        if (children(k) && !(await confirmModal('变更上级密钥权限', '保存后将撤销该密钥签发的全部子密钥，确定继续？', '确认保存'))) {
          throw Error('未保存，子密钥保持有效')
        }
        const Quota = v.QuotaMode === 'limited' ? Number(v.Quota || 0) : 0
        const IP = v.IPMode === 'fixed' ? (v.IP || '').trim() : ''
        const Expires =
          v.ExpiresMode === 'timed'
            ? v.Expires === iso(k.Expires)
              ? k.Expires || 0
              : unix(v.Expires)
            : 0
        const result = await api('keys', k.ID ? 'PUT' : 'POST', {
          ID: k.ID,
          Name: v.Name,
          IP,
          Quota,
          Expires,
          Scopes,
        })
        if (result.Token) secret('新的 API 密钥', result.Token)
        else toast('权限已更新', 'ok')
        await c.refresh()
      },
      '保存',
      'dialog',
      { size: 'wide', subtitle: k.ID ? `密钥标识 ${k.ID}` : '按最小权限原则勾选所需接口' },
    )
    const submit = $('[type=submit]', d)
    const syncConds = () => {
      const qOn = $('input[name="QuotaMode"]', d)?.value === 'limited'
      const qBox = $('#key-quota-box', d)
      setHiddenDisabled(qBox, !qOn)
      const qInp = $('input[name="Quota"]', qBox)
      if (qInp) qInp.required = qOn

      const ipOn = $('input[name="IPMode"]', d)?.value === 'fixed'
      setHiddenDisabled($('#key-ip-box', d), !ipOn)

      const expOn = $('input[name="ExpiresMode"]', d)?.value === 'timed'
      setHiddenDisabled($('#key-exp-box', d), !expOn)
    }
    const count = () => {
      submit.textContent = `保存（${$$('[data-scope-box]:checked', d).length} 项权限）`
    }
    $('form', d).addEventListener('change', (e) => {
      if (e.target.matches('input[name="QuotaMode"], input[name="IPMode"], input[name="ExpiresMode"]')) {
        syncConds()
      }
      count()
    })
    $('#preset-readonly', d).onclick = () => {
      for (const box of $$('[data-scope-box]', d)) {
        box.checked = box.name.endsWith(':read') || box.name.endsWith(':stats') || box.name.endsWith(':audit')
      }
      count()
    }
    $('#preset-all', d).onclick = () => {
      for (const box of $$('[data-scope-box]', d)) box.checked = true
      count()
    }
    $('#preset-clear', d).onclick = () => {
      for (const box of $$('[data-scope-box]', d)) box.checked = false
      count()
    }
    $$('[data-mod-all]', d).forEach((btn) => {
      btn.onclick = () => {
        $$('[data-scope-box]', btn.closest('.scope-card')).forEach((b) => (b.checked = true))
        count()
      }
    })
    $$('[data-mod-none]', d).forEach((btn) => {
      btn.onclick = () => {
        $$('[data-scope-box]', btn.closest('.scope-card')).forEach((b) => (b.checked = false))
        count()
      }
    })
    syncConds()
    count()
  }
  async function openEditKey(id) {
    const d = modal('编辑密钥权限', '<div class="loading">正在加载最新密钥配置…</div>', null, '', 'dialog', {
      size: 'wide',
    })
    const form = $('form', d)
    const reqSeq = ++toolsDialogSeq
    try {
      const freshKeys = await api('keys')
      if (reqSeq !== toolsDialogSeq || !form?.isConnected || !d.open) return
      updateKeysCache(freshKeys)
      const fresh = keys.find((x) => x.ID === id)
      if (!fresh) {
        d.close()
        toast('密钥不存在或已被撤销')
        return
      }
      edit(fresh)
    } catch (error) {
      if (reqSeq !== toolsDialogSeq || !form?.isConnected || !d.open) return
      d.close()
      toast(error.message)
    }
  }
  async function revokeKey(id, btn) {
    if (btn?.disabled) return
    if (btn) btn.disabled = true
    try {
      try {
        const freshKeys = await api('keys')
        if (!panel.isConnected) return
        updateKeysCache(freshKeys)
      } catch {}
      const k = keys.find((x) => x.ID === id)
      if (!k) return toast('密钥不存在或已被撤销')
      const msg = children(k) ? `立即撤销「${k.Name}」及其全部子密钥？` : `立即撤销密钥「${k.Name}」？`
      if (await confirmModal('撤销密钥', msg, '确认撤销')) {
        await post('keys', { ID: k.ID })
        toast('密钥已撤销', 'ok')
        await c.refresh()
      }
    } finally {
      if (btn?.isConnected) btn.disabled = false
    }
  }
  function renderKeysList() {
    const container = $('#keys-list', panel)
    if (!container?.isConnected) return
    const nowSec = Date.now() / 1000
    container.innerHTML =
      keys
        .map((k) => {
          const expired = k.Expires > 0 && k.Expires <= nowSec
          const exhausted = k.Quota > 0 && k.Used >= k.Quota
          const pct = k.Quota > 0 ? Math.min(100, Math.round((k.Used * 100) / k.Quota)) : 0
          const pill = exhausted
            ? '<span class="pill warn">额度已满</span>'
            : expired
              ? '<span class="pill off">已过期</span>'
              : '<span class="pill ok">有效</span>'
          const mods = modules(k)
          return `<div class="line"><span><b>${esc(k.Name)}</b> ${pill}<small><code>${esc(k.ID)}</code> · ${esc(k.IP || '不限 IP')} · ${fmt(k.Expires)}${k.Parent ? ' · 上级 ' + esc(k.Parent) : ''}</small>
      <div class="tag-list">${mods.length ? mods.map((m) => `<span class="pill">${esc(m)}</span>`).join('') : '<span class="pill off">暂无可用模块</span>'}</div>${k.Quota > 0 ? `<div class="usage-bar key-usage"><span style="width:${pct}%"></span></div>` : ''}</span>
      <b>${k.Used} / ${k.Quota || '不限'}</b><button data-edit-key="${esc(k.ID)}">编辑权限</button>
      <button class="danger" data-revoke="${esc(k.ID)}">撤销</button></div>`
        })
        .join('') || empty('还没有密钥')
    $$('[data-edit-key]', container).forEach((el) => (el.onclick = () => openEditKey(el.dataset.editKey)))
    $$('[data-revoke]', container).forEach((el) => (el.onclick = () => revokeKey(el.dataset.revoke, el)))
  }
  renderKeysList()
  $('#new').onclick = () => edit()
  $('#audit').onclick = async () => {
    const d = modal('最近 100 条成功操作', '<div class="loading">正在加载操作记录…</div>', null, '', 'dialog', {
      size: 'wide',
    })
    const form = $('form', d)
    const reqSeq = ++toolsDialogSeq
    try {
      const logs = await api('audit')
      if (reqSeq !== toolsDialogSeq || !form?.isConnected || !d.open) return
      let q = ''
      const view = modal(
        '最近 100 条成功操作',
        `${logs.length ? `<div class="spread toolbar"><small id="audit-count">共 ${logs.length} 条记录</small><span class="input search">${icon('search', 16)}<input type="search" id="audit-search" placeholder="筛选操作、目标、密钥或 IP"></span></div>` : ''}<div id="audit-table"></div>`,
        null,
        '',
        'dialog',
        { size: 'wide' },
      )
      const drawAudit = () => {
        const list = q
          ? logs.filter((e) => `${e.Operation} ${e.Target} ${e.KeyID} ${e.IP}`.toLowerCase().includes(q))
          : logs
        const cnt = $('#audit-count', view)
        if (cnt) cnt.textContent = list.length === logs.length ? `共 ${logs.length} 条记录` : `匹配 ${list.length} / ${logs.length} 条`
        $('#audit-table', view).innerHTML = list.length
          ? `<div class="table-wrap"><table class="data-table"><thead><tr><th>时间</th><th>操作</th><th>目标</th><th>密钥标识</th><th>来源 IP</th></tr></thead><tbody>${list
              .map(
                (e) =>
                  `<tr><td>${fmt(e.At)}</td><td><span class="pill info">${esc(e.Operation)}</span></td><td><b>${esc(e.Target || '-')}</b></td><td><code>${esc(e.KeyID)}</code></td><td><code>${esc(e.IP)}</code></td></tr>`,
              )
              .join('')}</tbody></table></div>`
          : empty('暂无操作记录')
      }
      drawAudit()
      $('#audit-search', view)?.addEventListener('input', (e) => {
        q = e.target.value.trim().toLowerCase()
        drawAudit()
      })
    } catch (error) {
      if (reqSeq !== toolsDialogSeq || !form?.isConnected || !d.open) return
      d.close()
      toast(error.message)
    }
  }
  onPageResume(panel, async () => {
    const freshKeys = await api('keys')
    if (!panel.isConnected || $('dialog[open]')) return
    updateKeysCache(freshKeys)
  })
}
async function inspectMember(c, u, onMissing) {
  const d = modal(`成员数据 · ${esc(u.Name)}`, '<div class="loading">正在读取成员数据…</div>', null, '', 'dialog', {
    size: 'wide',
  })
  const form = $('form', d)
  const reqSeq = ++toolsDialogSeq
  async function loadInspect() {
    let data
    try {
      data = await api('manage/user/' + u.ID)
    } catch (error) {
      if (reqSeq !== toolsDialogSeq || !form?.isConnected || !d.open) return
      d.close()
      toast(error.message)
      if (/不存在/.test(error.message) && onMissing) await onMissing()
      return
    }
    if (reqSeq !== toolsDialogSeq || !form?.isConnected || !d.open) return
    const sum = data.Stats?.Summary || {}
    const projs = data.Projects || []
    const visits = data.Visits || []
    const devText = (data.Stats?.Devices || []).slice(0, 4).map((x) => `${deviceLabel(x.Name)} ${x.Count}`).join(' · ') || '暂无'
    const appText = (data.Stats?.Platforms || []).slice(0, 4).map((x) => `${platformLabel(x.Name)} ${x.Count}`).join(' · ') || '暂无'
    const provText = (data.Stats?.Provinces || []).slice(0, 5).map((x) => `${x.Name} ${x.Count}`).join(' · ') || '暂无'
    $('.dialog-body', d).innerHTML = `
      <div class="inspect-kpis">
        <div class="inspect-kpi"><small>所属用户组</small><b>${data.User.Admin ? '管理员' : esc(data.TeamName)}</b></div>
        <div class="inspect-kpi"><small>推广项目</small><b>${sum.TotalProjects || 0} <small>运行 ${sum.ActiveProjects || 0}</small></b></div>
        <div class="inspect-kpi"><small>累计访问</small><b>${(sum.TotalHits || 0).toLocaleString()}</b></div>
        <div class="inspect-kpi"><small>今日访问 / IP</small><b>${sum.TodayHits || 0} / ${sum.TodayVisitors || 0}</b></div>
        <div class="inspect-kpi"><small>素材数量</small><b>${data.Assets || 0}</b></div>
      </div>
      <div class="inspect-block"><h3>近 30 天访问趋势</h3>${renderTrendSVG(data.Stats || { Days: [], Hours: [] }, '30', 'Hits')}</div>
      <div class="inspect-tags">
        <div><small>设备分布：</small>${esc(devText)}</div>
        <div><small>访问平台：</small>${esc(appText)}</div>
        <div><small>省市 Top5：</small>${esc(provText)}</div>
      </div>
      <div class="inspect-block" id="inspect-projs">
        <div class="spread"><h3>名下项目 (${projs.length})</h3></div>
        ${
          projs.length
            ? batchBar('全选', '批量删除所选项目') +
              projs
                .map((p) => {
                  const expired = p.Expires && p.Expires <= Date.now() / 1000
                  return `<div class="line">
                    <input type="checkbox" data-batch-item value="${esc(p.Slug)}" aria-label="选择项目">
                    <span><b>${esc(p.Title)}</b><small>${names[p.Kind] || p.Kind} · /s/${esc(p.Slug)} · ${p.Disabled ? '已停用' : expired ? '已过期' : '运行中'}</small></span>
                    <b>${p.Hits} 次 <small>今日 ${p.Today}</small></b>
                  </div>`
                })
                .join('')
            : empty('该成员暂无推广项目')
        }
      </div>
      <div class="inspect-block">
        <h3>最近 IP 访问记录 (${visits.length})</h3>
        ${
          visits.length
            ? `<div class="table-wrap"><table class="data-table"><thead><tr><th>时间</th><th>IP</th><th>归属省市</th><th>设备 / 平台</th><th>项目</th></tr></thead><tbody>${visits
                .slice(0, 20)
                .map(
                  (v) =>
                    `<tr><td>${fmt(v.At)}</td><td><code>${esc(v.IP)}</code></td><td>${esc(formatRegion(v.Province, v.City, ' '))}</td><td>${esc(deviceLabel(v.Device))} / ${esc(platformLabel(v.App))}</td><td>${esc(v.Title || v.Slug)}</td></tr>`,
                )
                .join('')}</tbody></table></div>`
            : empty('暂无访问记录')
        }
      </div>`
    bindTrendTooltips($('.dialog-body', d))
    if (projs.length) {
      bindBatch($('#inspect-projs', d), async (slugs) => {
        if (!(await confirmModal('管理员批量删除项目', `确认永久删除该成员的 ${slugs.length} 个项目？`, '确认删除'))) return
        await post('manage/projects/batch-delete', { Slugs: slugs })
        toast(`已删除 ${slugs.length} 个项目`, 'ok')
        await c.refresh()
        if (reqSeq === toolsDialogSeq && form.isConnected && d.open) await loadInspect()
      })
    }
  }
  await loadInspect()
}

async function members(c) {
  const initial = await api('manage')
  if (!c.main.isConnected) return
  let users = initial.Users || []
  let teams = initial.Teams || []
  let userStats = initial.UserStats || {}
  let keyword = ''
  let lastSnapshot = JSON.stringify([users, teams, userStats])
  const manage = async (op, data) => {
    await post('manage/' + op, data)
    await c.refresh()
  }
  const teamOpts = () => Object.fromEntries(teams.map((t) => [t.ID, t.Name]))
  const renderUserRows = (list) => {
    const opts = teamOpts()
    const nowSec = Date.now() / 1000
    return (
      list
        .map((u) => {
          const st = userStats[String(u.ID)] || {}
          const expired = u.Expires > 0 && u.Expires <= nowSec
          const statusPill = u.Admin
            ? '<span class="pill info">管理员</span>'
            : u.Disabled
              ? '<span class="pill warn">已停用</span>'
              : expired
                ? '<span class="pill off">已过期</span>'
                : '<span class="pill ok">正常</span>'
          return `<div class="member-row">
          <div class="member-check">${u.Admin ? '' : `<input type="checkbox" data-batch-item value="${u.ID}" aria-label="选择成员">`}</div>
          <div class="member-info">
            <div class="actions"><b>${esc(u.Name)}</b>${statusPill}</div>
            <small>${esc(u.Email)} · ${fmt(u.Expires)}</small>
          </div>
          <div class="member-team"><span class="pill">${u.Admin ? '系统管理' : esc(opts[u.Team] || '默认')}</span></div>
          <div class="member-stats"><small>项目 <b>${st.Projects || 0}</b>（运行 ${st.ActiveProjects || 0}） · 访问 <b>${(st.Hits || 0).toLocaleString()}</b>（今日 ${st.Today || 0}） · 素材 ${st.Assets || 0}</small></div>
          <div class="actions member-actions">
            <button type="button" data-inspect="${u.ID}">查看数据</button>
            ${u.Admin ? '' : `<button data-member="${u.ID}">编辑</button><button class="icon danger" aria-label="删除成员" title="删除成员" data-rm="${u.ID}">${icon('trash', 15)}</button>`}
          </div>
        </div>`
        })
        .join('') || empty('未找到匹配的成员')
    )
  }

  c.main.innerHTML =
    heading(
      '成员权限',
      '用户组控制模块访问、项目创建上限、单项目最大访问次数与域名授权；管理员可查看各成员数据。',
      '<button class="primary" id="new">添加成员</button>',
    ) +
    `<section class="panel" id="members-panel">
      <div class="spread toolbar"><h2>团队成员 <small id="members-count">${users.length}</small></h2><span class="input search">${icon('search', 16)}<input type="search" id="member-search" placeholder="搜索账号或邮箱"></span></div>
      ${batchBar('全选成员', '批量删除成员')}
      <div id="members-list"></div>
    </section>
 <section class="panel" id="teams-panel"><div class="spread"><h2>用户组</h2><button id="team">${icon('plus', 15)}新建用户组</button></div><div class="team-cards" id="teams-list"></div></section>`
  const membersPanel = $('#members-panel', c.main)
  const teamsPanel = $('#teams-panel', c.main)
  const user = (u = {}) => {
    toolsDialogSeq++
    const isEdit = !!u.ID
    const pwControl = (req) =>
      `<label>${isEdit ? '新密码' : '登录密码'}<span class="input">${icon('lock', 16)}<input type="password" name="Password" autocomplete="new-password" placeholder="10 至 72 字节"${req ? ' required' : ''}><button type="button" class="icon toggle-pw" aria-label="显示或隐藏密码" aria-pressed="false">${icon('eye', 16)}</button></span></label>`
    const d = modal(
      isEdit ? '编辑成员' : '添加成员',
      `<div class="form-section">
        <div class="grid">
          ${field('Name', '账号', u.Name, 'text', isEdit ? 'readonly' : 'required placeholder="登录用户名"')}
          ${field('Email', '邮箱', u.Email, 'email', 'required placeholder="member@example.com"')}
        </div>
        <div class="grid">
          ${select('Team', '所在用户组', teamOpts(), u.Team)}
          ${!isEdit ? pwControl(true) : '<div class="field-group"><span class="field-title">账号状态</span><small class="field-hint">修改权限或密码后将自动撤销此成员的旧会话与 API 密钥。</small></div>'}
        </div>
        ${
          isEdit
            ? `${switchRow('ResetPassword', '重置登录密码', '开启后可为此成员设置新的登录密码', false)}
               <div class="conditional-panel" id="member-pw-box" hidden>${pwControl(false)}</div>`
            : ''
        }
      </div>
      <div class="form-section">
        ${segmented('ExpiresMode', '账号有效期', { forever: '长期有效', timed: '指定到期时间' }, u.Expires ? 'timed' : 'forever', { compact: true })}
        <div class="conditional-panel" id="member-exp-box"${u.Expires ? '' : ' hidden'}>
          ${field('Expires', '', iso(u.Expires), 'datetime-local')}
        </div>
        ${switchRow('Disabled', '停用此账号', '停用后该成员无法登录，其名下所有项目将停止对外访问', u.Disabled, '', 'danger')}
      </div>`,
      (v) =>
        manage('user', {
          User: {
            ID: u.ID,
            Name: v.Name,
            Email: v.Email,
            Team: +v.Team,
            Disabled: !!v.Disabled,
            Expires: v.ExpiresMode === 'timed' ? unix(v.Expires) : 0,
          },
          Password: !isEdit || v.ResetPassword ? v.Password || '' : '',
        }),
      isEdit ? '保存修改' : '添加成员',
      'dialog',
      { size: 'medium' },
    )
    const syncMemberModal = () => {
      const pwOn = !!$('input[name="ResetPassword"]', d)?.checked
      const pwBox = $('#member-pw-box', d)
      if (pwBox) {
        setHiddenDisabled(pwBox, !pwOn)
        const inp = $('input[name="Password"]', pwBox)
        if (inp) inp.required = pwOn
      }
      setHiddenDisabled($('#member-exp-box', d), $('input[name="ExpiresMode"]', d)?.value !== 'timed')
    }
    $('form', d).addEventListener('change', (e) => {
      if (e.target.matches('input[name="ResetPassword"], input[name="ExpiresMode"]')) syncMemberModal()
    })
    for (const btn of $$('.toggle-pw', d)) {
      btn.onclick = () => {
        const inp = btn.parentNode.querySelector('input')
        const show = inp.type === 'password'
        inp.type = show ? 'text' : 'password'
        btn.setAttribute('aria-pressed', String(show))
        btn.classList.toggle('active', show)
      }
    }
    syncMemberModal()
    return d
  }
  const teamModules = [
    { key: 'group', desc: '动态群二维码分流' },
    { key: 'service', desc: '客服码与在线时段' },
    { key: 'channel', desc: '渠道追踪与跳转' },
    { key: 'short', desc: '短网址与批量建链' },
    { key: 'assets', desc: '上传与管理图片' },
    { key: 'api', desc: '签发 API 与 MCP 密钥' },
  ]
  const team = (t = {}) => {
    toolsDialogSeq++
    const sysDomains = c.state.Settings.Domains || []
    const isRestricted = Array.isArray(t.Domains)
    const activeMods = (t.Modules || '').split(',').filter(Boolean)
    const d = modal(
      t.ID ? '编辑用户组权限' : '新建用户组',
      `<div class="form-section">
        ${field('Name', '用户组名称', t.Name, 'text', 'required placeholder="例如：运营团队 / 渠道代理"')}
        <div class="grid cols-3">
          ${unitField('Quota', '群活码数量上限', t.Quota || 0, '个')}
          ${unitField('LinkQuota', '项目总数上限', t.LinkQuota || 0, '个')}
          ${unitField('MaxVisits', '单项目访问上限', t.MaxVisits || 0, '次')}
        </div>
      </div>
      <div class="form-section">
        <span class="field-title">模块访问权限</span>
        <div class="module-cards">${teamModules
          .map(
            (m) =>
              `<label class="module-card"><input type="checkbox" name="${m.key}" ${activeMods.includes(m.key) ? 'checked' : ''}><span class="mc-icon">${icon(m.key, 17)}</span><span class="mc-copy"><b>${names[m.key]}</b><small>${m.desc}</small></span><span class="mc-check" aria-hidden="true">${icon('check', 13)}</span></label>`,
          )
          .join('')}</div>
      </div>
      <div class="form-section">
        ${
          sysDomains.length || isRestricted
            ? `${switchRow(
                'Restricted',
                '限定可用域名',
                '开启后该用户组仅能使用下方勾选的授权域名；关闭时可使用系统全部域名',
                isRestricted,
              )}
              <div class="conditional-panel" id="team-domains-box"${isRestricted ? '' : ' hidden'}>
                ${
                  sysDomains.length
                    ? `<div class="chip-multi">${sysDomains
                        .map(
                          (name, i) =>
                            `<label class="chip-opt"><input type="checkbox" name="domain${i}" ${t.Domains?.includes(name) ? 'checked' : ''}><span>${esc(name)}</span></label>`,
                        )
                        .join('')}</div>`
                    : '<small class="field-hint">系统暂未配置自定义域名；保持开启状态将不允许该组使用任何自定义域名。</small>'
                }
              </div>`
            : `<div class="inline-notice muted">${icon('globe', 16)}<span>系统尚未配置自定义域名；前往「系统设置」添加域名后，可在此按用户组细粒度授权。</span></div>`
        }
      </div>`,
      (v) =>
        manage('team', {
          Team: {
            Domains: v.Restricted ? sysDomains.filter((name, i) => v['domain' + i]) : null,
            ID: t.ID,
            Name: v.Name,
            Quota: Number(v.Quota || 0),
            LinkQuota: Number(v.LinkQuota || 0),
            MaxVisits: Number(v.MaxVisits || 0),
            Modules: teamModules.map((m) => m.key).filter((k) => v[k]).join(','),
          },
        }),
      t.ID ? '保存权限' : '创建用户组',
      'dialog',
      { size: 'wide' },
    )
    const syncDomains = () => {
      setHiddenDisabled($('#team-domains-box', d), !$('input[name="Restricted"]', d)?.checked)
    }
    $('form', d).addEventListener('change', (e) => {
      if (e.target.matches('input[name="Restricted"]')) syncDomains()
    })
    syncDomains()
    return d
  }
  const syncBatch = bindBatch(membersPanel, async (ids) => {
    if (!(await confirmModal('批量删除成员', `确认永久删除所选 ${ids.length} 位成员及其名下所有项目和素材？`, '确认删除'))) return
    await post('manage/users/batch-delete', { IDs: ids.map(Number) })
    toast(`已删除 ${ids.length} 位成员`, 'ok')
    await c.refresh()
  })
  const applyManageData = (data) => {
    const nextUsers = data?.Users || []
    const nextTeams = data?.Teams || []
    const nextStats = data?.UserStats || {}
    const nextSnap = JSON.stringify([nextUsers, nextTeams, nextStats])
    users = nextUsers
    teams = nextTeams
    userStats = nextStats
    if (nextSnap !== lastSnapshot) {
      lastSnapshot = nextSnap
      renderMembersAndTeams()
    }
  }
  const syncManageNow = async () => {
    const data = await api('manage')
    if (membersPanel.isConnected) applyManageData(data)
    return data
  }
  const openEditMember = async (uid) => {
    const d = modal('编辑成员', '<div class="loading">正在加载最新成员信息…</div>', null, '', 'dialog', {
      size: 'medium',
    })
    const form = $('form', d)
    const reqSeq = ++toolsDialogSeq
    try {
      await syncManageNow()
      if (reqSeq !== toolsDialogSeq || !form?.isConnected || !d.open) return
      const fresh = users.find((x) => x.ID === uid && !x.Admin)
      if (!fresh) {
        d.close()
        toast('成员不存在或不可修改')
        return
      }
      user(fresh)
    } catch (error) {
      if (reqSeq !== toolsDialogSeq || !form?.isConnected || !d.open) return
      d.close()
      toast(error.message)
    }
  }
  const openNewMember = async () => {
    const d = modal('添加成员', '<div class="loading">正在加载最新用户组…</div>', null, '', 'dialog', {
      size: 'medium',
    })
    const form = $('form', d)
    const reqSeq = ++toolsDialogSeq
    try {
      await syncManageNow()
      if (reqSeq !== toolsDialogSeq || !form?.isConnected || !d.open) return
      user()
    } catch (error) {
      if (reqSeq !== toolsDialogSeq || !form?.isConnected || !d.open) return
      d.close()
      toast(error.message)
    }
  }
  const openEditTeam = async (tid) => {
    const d = modal('用户组权限', '<div class="loading">正在加载最新用户组信息…</div>', null, '', 'dialog', {
      size: 'wide',
    })
    const form = $('form', d)
    const reqSeq = ++toolsDialogSeq
    try {
      const [manageData, freshSettings] = await Promise.all([api('manage'), api('settings')])
      if (reqSeq !== toolsDialogSeq || !form?.isConnected || !d.open) return
      c.state.Settings = freshSettings
      applyManageData(manageData)
      const fresh = teams.find((x) => x.ID === tid)
      if (!fresh) {
        d.close()
        toast('用户组不存在')
        return
      }
      team(fresh)
    } catch (error) {
      if (reqSeq !== toolsDialogSeq || !form?.isConnected || !d.open) return
      d.close()
      toast(error.message)
    }
  }
  const openNewTeam = async () => {
    const d = modal('用户组权限', '<div class="loading">正在加载可用域名…</div>', null, '', 'dialog', {
      size: 'wide',
    })
    const form = $('form', d)
    const reqSeq = ++toolsDialogSeq
    try {
      const freshSettings = await api('settings')
      if (reqSeq !== toolsDialogSeq || !form?.isConnected || !d.open) return
      c.state.Settings = freshSettings
      team()
    } catch (error) {
      if (reqSeq !== toolsDialogSeq || !form?.isConnected || !d.open) return
      d.close()
      toast(error.message)
    }
  }
  const renderMembersAndTeams = () => {
    if (!membersPanel.isConnected || !teamsPanel.isConnected) return
    const checkedIds = new Set($$('[data-batch-item]:checked', membersPanel).map((el) => el.value))
    const filtered = keyword
      ? users.filter((u) => (u.Name + ' ' + u.Email).toLowerCase().includes(keyword))
      : users
    $('#members-count', membersPanel).textContent =
      filtered.length === users.length ? `${users.length}` : `${filtered.length} / ${users.length}`
    const listEl = $('#members-list', membersPanel)
    listEl.innerHTML = renderUserRows(filtered)
    if (checkedIds.size) {
      for (const el of $$('[data-batch-item]', listEl)) {
        if (checkedIds.has(el.value)) el.checked = true
      }
    }
    const byId = (id) => users.find((x) => x.ID === +id)
    $$('[data-inspect]', listEl).forEach((el) => {
      el.onclick = () => {
        const target = byId(el.dataset.inspect)
        if (target) inspectMember(c, target, syncManageNow)
      }
    })
    $$('[data-member]', listEl).forEach((el) => (el.onclick = () => openEditMember(+el.dataset.member)))
    $$('[data-rm]', listEl).forEach((el) => {
      el.onclick = async () => {
        const target = byId(el.dataset.rm)
        if (!target) return
        if (await confirmModal('删除成员', `确认永久删除成员「${target.Name}」及其全部项目与素材？`, '确认删除')) {
          await manage('delete-user', { User: { ID: target.ID } })
          toast('成员已删除', 'ok')
        }
      }
    })
    syncBatch()

    const teamsEl = $('#teams-list', teamsPanel)
    teamsEl.innerHTML = teams
      .map((t) => {
        const mods = (t.Modules || '').split(',').filter(Boolean)
        const domainBadge = Array.isArray(t.Domains)
          ? `<span class="pill info">限 ${t.Domains.length} 个域名</span>`
          : '<span class="pill">全部域名</span>'
        return `<div class="team-card">
          <div class="spread">
            <b>${esc(t.Name)}</b>
            <div class="actions"><button data-team="${t.ID}">编辑权限</button>${t.ID === 1 ? '' : `<button class="icon danger" title="删除用户组" aria-label="删除用户组" data-del="${t.ID}">${icon('trash', 15)}</button>`}</div>
          </div>
          <div class="team-quotas">
            <span>群活码 <b>${t.Quota || '不限'}</b></span>
            <span>总项目 <b>${t.LinkQuota || '不限'}</b></span>
            <span>单项目访问 <b>${t.MaxVisits || '不限'}</b></span>
            ${domainBadge}
          </div>
          <div class="tag-list">${mods.length ? mods.map((m) => `<span class="pill">${esc(names[m] || m)}</span>`).join('') : '<span class="pill off">无可用模块</span>'}</div>
        </div>`
      })
      .join('')
    $$('[data-team]', teamsEl).forEach((el) => (el.onclick = () => openEditTeam(+el.dataset.team)))
    $$('[data-del]', teamsEl).forEach((el) => {
      el.onclick = async () => {
        const target = teams.find((x) => x.ID === +el.dataset.del)
        if (!target) return
        if (await confirmModal('删除用户组', `确认删除用户组「${target.Name}」？`, '确认删除')) {
          await manage('delete-team', { Team: { ID: target.ID } })
          toast('用户组已删除', 'ok')
        }
      }
    })
  }
  renderMembersAndTeams()
  $('#new', c.main).onclick = () => openNewMember()
  $('#team', c.main).onclick = () => openNewTeam()
  $('#member-search', membersPanel).oninput = (e) => {
    keyword = e.target.value.trim().toLowerCase()
    renderMembersAndTeams()
  }
  onPageResume(membersPanel, async () => {
    const data = await api('manage')
    if (!membersPanel.isConnected || $('dialog[open]')) return
    applyManageData(data)
  })
}
function settings(c) {
  const { Settings: s, Base, SMTP, GeoDB } = c.state
  let dirty = false
  let lastSnapshot = JSON.stringify({
    Domains: s.Domains || [],
    ImageBase: s.ImageBase || '',
    AllowRegister: !!s.AllowRegister,
  })
  const renderDomainPreview = (list) =>
    list.length
      ? list.map((d) => `<span class="pill info">${esc(d)}</span>`).join('')
      : '<small>未添加自定义域名时，项目默认使用当前服务地址。</small>'
  c.main.innerHTML =
    heading('系统设置', '管理公开地址、授权路由域名、素材图片域名与自助注册入口。') +
    `<div class="settings-grid">
      <form class="panel settings-form" id="settings-form">
        <h2>域名与注册</h2>
        <p>域名需包含完整协议（如 <code>https://go.example.com</code>）并指向本服务，不带末尾斜线。</p>
        ${area('Domains', '授权路由域名（每行一条）', (s.Domains || []).join('\n'), 'https://go.example.com', 'rows="4"')}
        <div class="tag-list" id="settings-domain-chips">${renderDomainPreview(s.Domains || [])}</div>
        ${field('ImageBase', '素材图片独立域名（可选）', s.ImageBase, 'url', 'placeholder="https://img.example.com"')}
        ${switchRow('AllowRegister', '允许新用户自助注册', '开启后登录页将显示注册入口，新注册用户默认归属基础用户组', s.AllowRegister)}
        <div class="error"></div>
        <div class="actions"><button type="submit" class="primary">保存设置</button></div>
      </form>
      <div class="settings-side">
        <section class="panel">
          <h2>当前服务地址</h2>
          <p>默认短链入口、二维码生成与找回密码链接均基于此公开地址。</p>
          <div class="share-url-bar"><code>${esc(Base)}</code><button type="button" class="link" id="copy-base-url">${icon('copy', 14)}复制</button></div>
        </section>
        <section class="panel">
          <h2>外部服务与数据能力</h2>
          <div class="line"><span><b>SMTP 邮件服务</b><small>用于密码重置链接与上限/告警邮件通知</small></span><span class="pill ${SMTP ? 'ok' : 'off'}">${SMTP ? '已配置' : '未配置'}</span></div>
          <div class="line"><span><b>IP 归属地库</b><small>可通过 IP2REGION_XDB 加载完整版 v2 数据库</small></span><span class="pill ${GeoDB ? 'ok' : 'info'}">${GeoDB ? '已加载完整库' : '内置基础库'}</span></div>
          <small>凭据通过服务端环境变量管理，配置状态仅表示参数已提供。</small>
        </section>
      </div>
    </div>`
  const form = $('#settings-form', c.main)
  const syncDomainChips = () => {
    const el = $('#settings-domain-chips', form)
    if (el) el.innerHTML = renderDomainPreview(lines($('textarea[name="Domains"]', form).value))
  }
  $('#copy-base-url', c.main).onclick = () => copy(Base)
  form.oninput = (e) => {
    dirty = true
    if (e.target.matches('textarea[name="Domains"]')) syncDomainChips()
  }
  form.onchange = () => (dirty = true)
  bindForm(form, async (v) => {
    await post('manage/settings', {
      Settings: {
        ImageBase: v.ImageBase,
        AllowRegister: !!v.AllowRegister,
        Domains: lines(v.Domains),
      },
    })
    dirty = false
    await c.refresh()
    toast('配置已保存', 'ok')
  })
  onPageResume(form, async () => {
    if (dirty || document.activeElement?.closest('#settings-form')) return
    const fresh = await api('settings')
    if (!form.isConnected || dirty || document.activeElement?.closest('#settings-form')) return
    const nextSnap = JSON.stringify({
      Domains: fresh.Domains || [],
      ImageBase: fresh.ImageBase || '',
      AllowRegister: !!fresh.AllowRegister,
    })
    c.state.Settings = fresh
    if (nextSnap !== lastSnapshot) {
      lastSnapshot = nextSnap
      $('textarea[name="Domains"]', form).value = (fresh.Domains || []).join('\n')
      $('input[name="ImageBase"]', form).value = fresh.ImageBase || ''
      $('input[name="AllowRegister"]', form).checked = !!fresh.AllowRegister
      syncDomainChips()
    }
  })
}
function account(c) {
  const u = c.user
  const allowedMods = u.Admin
    ? ['group', 'service', 'channel', 'short', 'assets', 'api', 'members', 'settings']
    : (u.Modules || '').split(',').filter(Boolean)
  const pwInput = (name, label) =>
    `<label>${label}<span class="input">${icon('lock')}<input type="password" name="${name}" required autocomplete="${name === 'Current' ? 'current-password' : 'new-password'}" placeholder="${name === 'Current' ? '请输入当前密码' : '10 至 72 字节'}"><button type="button" class="icon toggle-pw" aria-label="显示或隐藏密码" aria-pressed="false">${icon('eye')}</button></span></label>`
  c.main.innerHTML =
    heading('我的账号', '管理个人资料概览与登录安全设置。') +
    `<div class="account-grid">
      <section class="panel account-card">
        <div class="account-hero">
          <span class="account-avatar">${esc(u.Name.slice(0, 1).toUpperCase())}</span>
          <div>
            <h2>${esc(u.Name)}</h2>
            <small>${esc(u.Email)}</small>
            <div class="tag-list"><span class="pill ${u.Admin ? 'info' : 'ok'}">${u.Admin ? '系统管理员' : '团队成员'}</span>${u.Expires ? `<span class="pill">有效期至 ${fmt(u.Expires)}</span>` : '<span class="pill">长期有效</span>'}</div>
          </div>
        </div>
        ${
          !u.Admin
            ? `<div class="account-quotas">
                <div><small>群活码上限</small><b>${u.Quota || '不限'}</b></div>
                <div><small>总项目上限</small><b>${u.LinkQuota || '不限'}</b></div>
                <div><small>单项目访问上限</small><b>${u.MaxVisits || '不限'}</b></div>
              </div>`
            : ''
        }
        <div class="account-mods">
          <small>已授权模块</small>
          <div class="tag-list">${allowedMods.map((m) => `<span class="pill">${esc(names[m] || m)}</span>`).join('') || '<span class="pill off">暂无模块</span>'}</div>
        </div>
      </section>
      <form class="panel account-pw-form">
        <h2>更改密码</h2>
        <p>定期更新高强度密码可提升工作台与开放 API 安全性。</p>
        ${pwInput('Current', '当前密码')}
        ${pwInput('Password', '新密码')}
        <small>更新密码后将自动撤销所有其他设备的旧会话与已签发 API 密钥。</small>
        <div class="error"></div>
        <div class="actions"><button type="submit" class="primary">更新密码</button></div>
      </form>
    </div>`
  $$('.toggle-pw', c.main).forEach((btn) => {
    btn.onclick = () => {
      const inp = btn.parentNode.querySelector('input')
      const show = inp.type === 'password'
      inp.type = show ? 'text' : 'password'
      btn.setAttribute('aria-pressed', String(show))
      btn.classList.toggle('active', show)
    }
  })
  bindForm($('form', c.main), async (v) => {
    await post('auth/password', v)
    await c.refresh()
    toast('密码已更新', 'ok')
  })
}
export function toolsPage(c) {
  return { assets, api: apiKeys, members, settings, account }[c.page](c)
}
