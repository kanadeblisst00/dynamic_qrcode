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
  toggle,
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
} from './ui.js'
import { renderTrendSVG, bindTrendTooltips } from './analytics.js'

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
  const d = modal(
    '选择素材',
    `<div class="dropzone">${uploader}<span>或将 JPG / PNG / GIF 图片拖拽到此上传</span></div>${items.length ? grid(items, true) : empty('暂无素材', '请先上传图片')}`,
    null,
    '',
    'picker',
  )
  const choose = (a) => {
    input.value = a.Path
    d.close()
  }
  $$('[data-use]', d).forEach((el) => (el.onclick = () => choose(items[el.dataset.use])))
  files(d, (arr) => choose(arr[0]))
}
async function assets(c) {
  const items = await api('assets')
  let keyword = ''
  c.main.innerHTML =
    heading('素材库', 'JPG、PNG、GIF，每张至多 5 MB，单次至多 20 张。支持拖拽上传与点击预览。', uploader) +
    `<section class="panel" id="assets-panel">
      <div class="dropzone">${icon('upload', 18)}<span>将图片拖拽到此区域即可快速上传</span></div>
      ${
        items.length
          ? `<div class="spread toolbar assets-bar"><h2>全部素材 <small id="assets-count">${items.length}</small></h2><span class="input search">${icon('search', 16)}<input type="search" id="asset-search" placeholder="搜索素材文件名"></span></div>` +
            batchBar() +
            '<div id="assets-grid"></div>'
          : empty('素材库还是空的', '拖拽图片到上方区域，或点击右上角「批量上传」。')
      }
    </section>`

  const bindGallery = (visible) => {
    const container = $('#assets-grid', c.main)
    if (!container) return
    container.innerHTML = visible.length ? grid(visible) : empty('未找到匹配的素材')
    $$('[data-preview]', container).forEach((el) => {
      el.onclick = () => {
        const a = visible[el.dataset.preview]
        showLightBox(a.URL, `${a.Name} (${formatBytes(a.Size)})`)
      }
    })
    $$('[data-use]', container).forEach((el) => (el.onclick = () => copy(visible[el.dataset.use].URL)))
    $$('[data-del]', container).forEach((el) => {
      el.onclick = async () => {
        const a = visible[el.dataset.del]
        if (!(await confirmModal('删除素材', `确认删除「${a.Name}」？正在被项目引用的素材无法删除。`, '确认删除'))) return
        await api('assets/' + a.ID, 'DELETE')
        toast('素材已删除', 'ok')
        await c.refresh()
      }
    })
  }

  files(c.main, c.refresh)
  if (items.length) {
    bindGallery(items)
    const syncBatch = bindBatch($('#assets-panel', c.main), async (ids) => {
      if (!(await confirmModal('批量删除素材', `确认永久删除所选 ${ids.length} 张素材？`, '确认删除'))) return
      await post('assets/batch-delete', { IDs: ids })
      toast(`已删除 ${ids.length} 张素材`, 'ok')
      await c.refresh()
    })
    $('#asset-search', c.main).oninput = (e) => {
      keyword = e.target.value.trim().toLowerCase()
      const filtered = keyword ? items.filter((a) => a.Name.toLowerCase().includes(keyword)) : items
      $('#assets-count', c.main).textContent =
        filtered.length === items.length ? `${items.length}` : `${filtered.length} / ${items.length}`
      bindGallery(filtered)
      syncBatch()
    }
  }
}
const scopeModules = {
  ...names,
  keys: '密钥管理',
  users: '成员',
  groups: '用户组',
}
const scopeActions = {
  read: '查看', create: '创建', update: '编辑', status: '启停', reset: '清零',
  delete: '删除', stats: '工作台统计', upload: '上传',
  revoke: '撤销', audit: '查看审计', write: '保存', password: '修改密码',
}
function codeBlock(title, code) {
  return `<div class="code-block"><div class="code-head"><span>${esc(title)}</span><button type="button" class="link" data-copy-code>${icon('copy', 14)}复制</button></div><pre>${code}</pre></div>`
}
function apiKeys(c) {
  const { Keys = [], Grants = [] } = c.state
  const modules = (k) => [...new Set((k.Scopes || []).map((s) => scopeModules[s.split(':')[0]]))]
  const children = (k) => k.ID && Keys.some((child) => child.Parent === k.ID)
  const nowSec = Date.now() / 1000
  c.main.innerHTML =
    heading('开放 API', '按模块和操作授权。密钥权限始终受所属账号限制。',
      '<button id="audit">操作记录</button><button id="new" class="primary">创建密钥</button>') +
    `<section class="panel"><h2>访问密钥</h2>${Keys.map((k, i) => {
      const expired = k.Expires > 0 && k.Expires <= nowSec
      const exhausted = k.Quota > 0 && k.Used >= k.Quota
      const pct = k.Quota > 0 ? Math.min(100, Math.round((k.Used * 100) / k.Quota)) : 0
      const pill = exhausted
        ? '<span class="pill warn">额度已满</span>'
        : expired
          ? '<span class="pill off">已过期</span>'
          : '<span class="pill ok">有效</span>'
      return `<div class="line"><span><b>${esc(k.Name)}</b> ${pill}<small>${k.ID} · ${esc(k.IP || '不限 IP')} · ${fmt(k.Expires)}</small>
      <small>${esc(modules(k).join('、') || '暂无可用模块')}${k.Parent ? ' · 上级 ' + k.Parent : ''}</small>${k.Quota > 0 ? `<div class="usage-bar key-usage"><span style="width:${pct}%"></span></div>` : ''}</span>
      <b>${k.Used} / ${k.Quota || '不限'}</b><button data-edit-key="${i}">编辑权限</button>
      <button class="danger" data-revoke="${i}">撤销</button></div>`
    }).join('') || empty('还没有密钥')}</section>
    <section class="panel"><h2>调用示例</h2><p>请求头使用 <code>Authorization: Bearer &lt;密钥&gt;</code>。以下示例需要短网址的创建权限。</p>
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
    <section class="panel"><h2>MCP 服务接入</h2><p>系统内置 MCP（Model Context Protocol）服务，支持 Streamable HTTP 与 Stdio 两种方式，与开放 API 共用同一套密钥权限、IP 白名单、请求额度及操作审计。</p>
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
    ${codeBlock('Stdio 启动命令', `DATABASE_URL="postgresql://..." MCP_API_KEY="&lt;你的 API 密钥&gt;" ./ylb mcp`)}</section>`
  bindCodeCopy(c.main)
  function edit(k = {}) {
    const parent = Keys.find((p) => p.ID === k.Parent)
    const grants = Grants.filter((s) => !k.Parent || (!s.startsWith('keys:') && parent?.Scopes?.includes(s)))
    const sections = new Map()
    for (const s of grants) {
      const [mod, op] = s.split(':')
      if (!sections.has(mod)) sections.set(mod, [])
      sections.get(mod).push(toggle(s, scopeActions[op], k.Scopes?.includes(s)))
    }
    const d = modal(
      k.ID ? '编辑密钥权限' : '创建密钥',
      field('Name', '名称', k.Name, 'text', 'required maxlength="100"') +
      `<div class="grid">${field('Quota', '请求额度 · 0 不限', k.Quota || 0, 'number', 'min="0"')}${field('IP', '仅允许此 IP · 可留空', k.IP)}</div>` +
      field('Expires', '到期时间', iso(k.Expires), 'datetime-local') +
      '<div class="spread scope-bar"><small>仅勾选必要操作。项目查看包含访问明细，删除会清除关联数据。</small><div class="actions"><button type="button" class="link" id="preset-readonly">仅勾选只读</button><button type="button" class="link" id="preset-clear">清空</button></div></div>' +
      [...sections].map(([mod, fields]) =>
        `<fieldset data-mod="${esc(mod)}"><legend class="spread"><span>${scopeModules[mod]}</span><span class="actions"><button type="button" class="link" data-mod-all="${esc(mod)}">全选</button><button type="button" class="link" data-mod-none="${esc(mod)}">清空</button></span></legend><div class="scope-options">${fields.join('')}</div></fieldset>`,
      ).join(''),
      async (v) => {
        const Scopes = grants.filter((s) => v[s])
        if (!Scopes.length) throw Error('请至少选择一项权限')
        if (children(k) && !(await confirmModal('变更上级密钥权限', '保存后将撤销该密钥签发的全部子密钥，确定继续？', '确认保存'))) {
          throw Error('未保存，子密钥保持有效')
        }
        const Expires = v.Expires === iso(k.Expires) ? (k.Expires || 0) : unix(v.Expires)
        const result = await api('keys', k.ID ? 'PUT' : 'POST', {
          ID: k.ID, Name: v.Name, IP: v.IP, Quota: +v.Quota, Expires, Scopes,
        })
        if (result.Token) secret('新的 API 密钥', result.Token)
        else toast('权限已更新', 'ok')
        await c.refresh()
      },
    )
    const submit = $('[type=submit]', d)
    const count = () => { submit.textContent = `保存（${$$('input:checked', d).length} 项）` }
    $('form', d).onchange = count
    $('#preset-readonly', d).onclick = () => {
      for (const box of $$('.scope-options input[type=checkbox]', d)) {
        box.checked = box.name.endsWith(':read') || box.name.endsWith(':stats') || box.name.endsWith(':audit')
      }
      count()
    }
    $('#preset-clear', d).onclick = () => {
      for (const box of $$('.scope-options input[type=checkbox]', d)) box.checked = false
      count()
    }
    $$('[data-mod-all]', d).forEach((btn) => {
      btn.onclick = () => {
        $$('input[type=checkbox]', btn.closest('fieldset')).forEach((b) => (b.checked = true))
        count()
      }
    })
    $$('[data-mod-none]', d).forEach((btn) => {
      btn.onclick = () => {
        $$('input[type=checkbox]', btn.closest('fieldset')).forEach((b) => (b.checked = false))
        count()
      }
    })
    count()
  }
  $('#new').onclick = () => edit()
  $$('[data-edit-key]', c.main).forEach((el) => (el.onclick = () => edit(Keys[el.dataset.editKey])))
  $$('[data-revoke]', c.main).forEach((el) => {
    el.onclick = async () => {
      const k = Keys[el.dataset.revoke]
      const msg = children(k) ? `立即撤销「${k.Name}」及其全部子密钥？` : `立即撤销密钥「${k.Name}」？`
      if (await confirmModal('撤销密钥', msg, '确认撤销')) {
        await post('keys', { ID: k.ID })
        toast('密钥已撤销', 'ok')
        await c.refresh()
      }
    }
  })
  $('#audit').onclick = async () => {
    const logs = await api('audit')
    modal('最近 100 条成功操作', logs.map((e) =>
      `<div class="line"><span>${esc(e.Operation)} · ${esc(e.Target)}
      <small>${fmt(e.At)} · ${esc(e.KeyID)} · ${esc(e.IP)}</small></span></div>`,
    ).join('') || empty('暂无操作记录'))
  }
}
async function inspectMember(c, u) {
  const d = modal(`成员数据 · ${esc(u.Name)}`, '<div class="loading">正在读取成员数据…</div>')
  d.classList.add('wide')
  async function loadInspect() {
    const data = await api('manage/user/' + u.ID)
    if (!d.isConnected || !d.open) return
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
            ? visits
                .slice(0, 20)
                .map(
                  (v) => `<div class="line"><span><code>${esc(v.IP)}</code> · ${esc(formatRegion(v.Province, v.City, ' '))} · ${esc(deviceLabel(v.Device))} / ${esc(platformLabel(v.App))}<small>${esc(v.Title || v.Slug)} · ${fmt(v.At)}</small></span></div>`,
                )
                .join('')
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
        await loadInspect()
      })
    }
  }
  await loadInspect()
}

async function members(c) {
  const { Users, Teams, UserStats = {} } = await api('manage')
  const opts = Object.fromEntries(Teams.map((t) => [t.ID, t.Name]))
  const manage = async (op, data) => {
    await post('manage/' + op, data)
    await c.refresh()
  }
  const nowSec = Date.now() / 1000
  const renderUserRows = (list) =>
    list
      .map((u) => {
        const st = UserStats[String(u.ID)] || {}
        const expired = u.Expires > 0 && u.Expires <= nowSec
        const statusPill = u.Admin
          ? '<span class="pill info">管理员</span>'
          : u.Disabled
            ? '<span class="pill warn">已停用</span>'
            : expired
              ? '<span class="pill off">已过期</span>'
              : '<span class="pill ok">正常</span>'
        return `<div class="line">
          ${u.Admin ? '' : `<input type="checkbox" data-batch-item value="${u.ID}" aria-label="选择成员">`}
          <span><b>${esc(u.Name)}</b> ${statusPill}<small>${esc(u.Email)} · ${fmt(u.Expires)}</small><small>项目 ${st.Projects || 0}（运行 ${st.ActiveProjects || 0}） · 累计访问 ${st.Hits || 0} · 今日 ${st.Today || 0} · 素材 ${st.Assets || 0}</small></span>
          <b>${u.Admin ? '系统管理' : esc(opts[u.Team])}</b>
          <button type="button" data-inspect="${u.ID}">查看数据</button>
          ${u.Admin ? '' : `<button data-member="${u.ID}">编辑</button><button class="danger" aria-label="删除成员" data-rm="${u.ID}">${icon('trash', 16)}</button>`}
        </div>`
      })
      .join('') || empty('未找到匹配的成员')

  c.main.innerHTML =
    heading(
      '成员权限',
      '用户组控制模块访问、链接创建上限、单链最大访问次数与域名授权；管理员可查看各成员数据。',
      '<button class="primary" id="new">添加成员</button>',
    ) +
    `<section class="panel" id="members-panel">
      <div class="spread toolbar"><h2>团队成员 <small id="members-count">${Users.length}</small></h2><span class="input search">${icon('search', 16)}<input type="search" id="member-search" placeholder="搜索账号或邮箱"></span></div>
      ${batchBar('全选成员', '批量删除成员')}
      <div id="members-list">${renderUserRows(Users)}</div>
    </section>
 <section class="panel"><div class="spread"><h2>用户组</h2><button id="team">新建用户组</button></div>${Teams.map((t, i) => {
   const mods = (t.Modules || '').split(',').filter(Boolean)
   return `<div class="line"><span><b>${esc(t.Name)}</b><small>群活码上限 ${t.Quota || '不限'} · 总链接上限 ${t.LinkQuota || '不限'} · 单链最大访问 ${t.MaxVisits || '不限'}</small><div class="tag-list">${mods.length ? mods.map((m) => `<span class="pill">${esc(names[m] || m)}</span>`).join('') : '<span class="pill off">无可用模块</span>'}</div></span><button data-team="${i}">编辑权限</button>${t.ID === 1 ? '' : `<button class="danger" data-del="${i}">删除</button>`}</div>`
 }).join('')}</section>`
  const user = (u = {}) =>
    modal(
      u.ID ? '编辑成员' : '添加成员',
      field('Name', '账号', u.Name, 'text', u.ID ? 'readonly' : 'required') +
        field('Email', '邮箱', u.Email, 'email', 'required') +
        field(
          'Password',
          u.ID ? '重置密码 · 留空保持不变' : '密码',
          '',
          'password',
          'autocomplete="new-password" ' + (u.ID ? '' : 'required'),
        ) +
        select('Team', '所在用户组', opts, u.Team) +
        field('Expires', '到期时间', iso(u.Expires), 'datetime-local') +
        toggle('Disabled', '停用账号', u.Disabled) +
        (u.ID ? '<small>修改后会撤销此成员现有的会话和密钥。</small>' : ''),
      (v) =>
        manage('user', {
          User: {
            ID: u.ID,
            Name: v.Name,
            Email: v.Email,
            Team: +v.Team,
            Disabled: !!v.Disabled,
            Expires: unix(v.Expires),
          },
          Password: v.Password,
        }),
    )
  const domainSelector = (t) =>
    toggle('Restricted', '限定可用域名（不勾选时可用所有域名）', Array.isArray(t.Domains)) +
    (c.state.Settings.Domains || [])
      .map((name, i) => toggle('domain' + i, esc(name), t.Domains?.includes(name)))
      .join('')
  const teamModules = ['group', 'service', 'channel', 'short', 'assets', 'api']
  const team = (t = {}) =>
    modal(
      '用户组权限',
      field('Name', '名称', t.Name, 'text', 'required') +
        `<div class="grid">${field('Quota', '群活码上限 · 0 不限', t.Quota || 0, 'number', 'min="0"')}${field('LinkQuota', '创建链接总数上限 · 0 不限', t.LinkQuota || 0, 'number', 'min="0"')}</div>` +
        field('MaxVisits', '单链接最大访问次数 · 0 不限', t.MaxVisits || 0, 'number', 'min="0"') +
        `<div class="grid checks">${teamModules
          .map((k) => toggle(k, names[k], t.Modules?.split(',').includes(k)))
          .join('')}</div>` +
        domainSelector(t),
      (v) =>
        manage('team', {
          Team: {
            Domains: v.Restricted
              ? (c.state.Settings.Domains || []).filter((name, i) => v['domain' + i])
              : null,
            ID: t.ID,
            Name: v.Name,
            Quota: +v.Quota,
            LinkQuota: +v.LinkQuota,
            MaxVisits: +v.MaxVisits,
            Modules: teamModules.filter((k) => v[k]).join(','),
          },
        }),
    )
  const bindMemberRowEvents = () => {
    const byId = (id) => Users.find((x) => x.ID === +id)
    $$('[data-inspect]', c.main).forEach((el) => (el.onclick = () => inspectMember(c, byId(el.dataset.inspect))))
    $$('[data-member]', c.main).forEach((el) => (el.onclick = () => user(byId(el.dataset.member))))
    $$('[data-rm]', c.main).forEach((el) => {
      el.onclick = async () => {
        const target = byId(el.dataset.rm)
        if (await confirmModal('删除成员', `确认永久删除成员「${target.Name}」及其全部项目与素材？`, '确认删除')) {
          await manage('delete-user', { User: { ID: target.ID } })
          toast('成员已删除', 'ok')
        }
      }
    })
  }
  bindMemberRowEvents()
  $('#new', c.main).onclick = () => user()
  $('#team', c.main).onclick = () => team()
  $$('[data-team]', c.main).forEach((el) => (el.onclick = () => team(Teams[el.dataset.team])))
  $$('[data-del]', c.main).forEach((el) => {
    el.onclick = async () => {
      const target = Teams[el.dataset.del]
      if (await confirmModal('删除用户组', `确认删除用户组「${target.Name}」？`, '确认删除')) {
        await manage('delete-team', { Team: { ID: target.ID } })
        toast('用户组已删除', 'ok')
      }
    }
  })
  const syncBatch = bindBatch($('#members-panel', c.main), async (ids) => {
    if (!(await confirmModal('批量删除成员', `确认永久删除所选 ${ids.length} 位成员及其名下所有项目和素材？`, '确认删除'))) return
    await post('manage/users/batch-delete', { IDs: ids.map(Number) })
    toast(`已删除 ${ids.length} 位成员`, 'ok')
    await c.refresh()
  })
  $('#member-search', c.main).oninput = (e) => {
    const q = e.target.value.trim().toLowerCase()
    const filtered = q ? Users.filter((u) => (u.Name + ' ' + u.Email).toLowerCase().includes(q)) : Users
    $('#members-count', c.main).textContent =
      filtered.length === Users.length ? `${Users.length}` : `${filtered.length} / ${Users.length}`
    $('#members-list', c.main).innerHTML = renderUserRows(filtered)
    bindMemberRowEvents()
    syncBatch()
  }
}
function settings(c) {
  const { Settings: s, Base, SMTP, GeoDB } = c.state
  c.main.innerHTML =
    heading('系统设置', '管理公开地址、图片域名与注册入口。') +
    `<form class="panel narrow"><h2>域名与注册</h2><p>当前服务地址为 ${esc(Base)}。域名需包含协议并指向本服务，不带末尾斜线。</p>
 ${area('Domains', '可选域名 · 每行一条', (s.Domains || []).join('\n'), 'https://go.example.com')}
 ${field('ImageBase', '素材图片域名', s.ImageBase, 'url', 'placeholder="https://img.example.com"')}
 ${toggle('AllowRegister', '允许新用户自助注册', s.AllowRegister)}
 <div class="error"></div><button type="submit" class="primary">保存设置</button></form>
 <section class="panel narrow"><h2>外部服务与数据能力</h2>
 <div class="line"><span><b>SMTP 邮件服务</b><small>用于密码重置链接与阈值邮件通知</small></span><span class="pill ${SMTP ? 'ok' : 'off'}">${SMTP ? '已配置' : '未配置'}</span></div>
 <div class="line"><span><b>IP 归属地库</b><small>可通过 IP2REGION_XDB 加载完整版 v2 数据库</small></span><span class="pill ${GeoDB ? 'ok' : 'info'}">${GeoDB ? '已加载完整库' : '内置基础库'}</span></div>
 <small>凭据通过服务端环境变量管理，配置状态仅表示参数已提供。</small></section>`
  bindForm($('form', c.main), async (v) => {
    await post('manage/settings', {
      Settings: {
        ImageBase: v.ImageBase,
        AllowRegister: !!v.AllowRegister,
        Domains: lines(v.Domains),
      },
    })
    await c.refresh()
    toast('配置已保存', 'ok')
  })
}
function account(c) {
  const pwInput = (name, label) =>
    `<label>${label}<span class="input">${icon('lock')}<input type="password" name="${name}" required autocomplete="${name === 'Current' ? 'current-password' : 'new-password'}" placeholder="${name === 'Current' ? '请输入当前密码' : '10 至 72 字节'}"><button type="button" class="icon toggle-pw" aria-label="显示或隐藏密码" aria-pressed="false">${icon('eye')}</button></span></label>`
  c.main.innerHTML =
    heading('我的账号', esc(c.user.Name) + ' · ' + esc(c.user.Email)) +
    `<form class="panel narrow"><h2>更改密码</h2>${pwInput('Current', '当前密码') + pwInput('Password', '新密码')}<small>更新密码后会撤销旧会话与 API 密钥。</small><div class="error"></div><button type="submit" class="primary">更新密码</button></form>`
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
