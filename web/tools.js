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
  copy,
  toast,
  secret,
  bindForm,
} from './ui.js'

function grid(items, choose = false) {
  return `<div class="gallery">${items.map((a, i) => `<div class="asset"><img src="${esc(a.URL)}" alt="${esc(a.Name)}"><b>${esc(a.Name)}</b><div class="actions"><button type="button" data-use="${i}">${choose ? '选择' : '复制地址'}</button>${choose ? '' : `<button type="button" data-del="${i}" aria-label="删除">${icon('trash', 15)}</button>`}</div></div>`).join('')}</div>`
}
const uploader = `<label class="primary btn">${icon('upload', 17)}批量上传<input type="file" hidden multiple accept="image/jpeg,image/png,image/gif"></label>`
function files(el, done) {
  $('input[type=file]', el).onchange = async (e) => {
    const data = new FormData()
    for (const f of e.target.files) data.append('image', f)
    if (!e.target.files.length) return
    e.target.value = ''
    const items = await post('assets', data)
    await done(items)
  }
}
export async function pickAsset(c, input) {
  if (!c.allowed('assets')) return toast('没有素材库权限，可粘贴图片地址')
  const items = await api('assets')
  const d = modal('选择素材', uploader + grid(items, true), null, '', 'picker')
  const choose = (a) => {
    input.value = a.Path
    d.close()
  }
  $$('[data-use]', d).forEach((el) => (el.onclick = () => choose(items[el.dataset.use])))
  files(d, (arr) => choose(arr[0]))
}
async function assets(c) {
  const items = await api('assets')
  c.main.innerHTML =
    heading('素材库', 'JPG、PNG、GIF，每张至多 5 MB，单次至多 20 张。', uploader) +
    `<section class="panel">${items.length ? grid(items) : empty('素材库还是空的', '可在项目编辑器中直接上传图片。')}</section>`
  files(c.main, c.refresh)
  $$('[data-use]', c.main).forEach((el) => (el.onclick = () => copy(items[el.dataset.use].URL)))
  $$('[data-del]', c.main).forEach(
    (el) =>
      (el.onclick = async () => {
        if (confirm('确认删除素材？')) {
          await api('assets/' + items[el.dataset.del].ID, 'DELETE')
          c.refresh()
        }
      }),
  )
}
const scopeModules = {
  ...names, stock: '卡密库存', keys: '密钥管理', users: '成员', groups: '用户组',
}
const scopeActions = {
  read: '查看', create: '创建', update: '编辑', status: '启停', reset: '清零',
  delete: '删除', stats: '工作台统计', scheme: '生成小程序链接', import: '导入',
  edit: '修改', discard: '删除单条', clear: '清空未领', claim: '领取', upload: '上传',
  revoke: '撤销', audit: '查看审计', invite: '邀请', write: '保存', password: '修改密码',
}
function apiKeys(c) {
  const { Keys, Grants } = c.state
  const modules = (k) => [...new Set((k.Scopes || []).map((s) => scopeModules[s.split(':')[0]]))]
  const children = (k) => k.ID && Keys.some((child) => child.Parent === k.ID)
  c.main.innerHTML =
    heading('开放 API', '按模块和操作授权。密钥权限始终受所属账号限制。',
      '<button id="audit">操作记录</button><button id="new" class="primary">创建密钥</button>') +
    `<section class="panel"><h2>访问密钥</h2>${Keys.map((k, i) =>
      `<div class="line"><span>${esc(k.Name)}<small>${k.ID} · ${esc(k.IP || '不限 IP')} · ${fmt(k.Expires)}</small>
      <small>${esc(modules(k).join('、') || '暂无可用模块')}${k.Parent ? ' · 上级 ' + k.Parent : ''}</small></span>
      <b>${k.Used} / ${k.Quota || '不限'}</b><button data-edit-key="${i}">编辑权限</button>
      <button class="danger" data-revoke="${i}">撤销</button></div>`).join('') || empty('还没有密钥')}</section>
    <section class="panel"><h2>调用示例</h2><p>请求头使用 Authorization: Bearer &lt;密钥&gt;。以下示例需要短网址的创建权限。</p>
    <pre>POST ${esc(c.state.Base)}/api/projects
Content-Type: application/json

{"Kind":"short","Title":"活动","Targets":[{"URL":"https://example.org"}]}</pre>
    <p>项目列表仅包含可查看的模块。编辑时保留 ProjectID、Version 和已有目标的 ID。卡密明文需另授库存查看权限。</p>
    <pre>GET /api/projects
GET /api/projects/{短码}
PUT /api/projects/{短码}
GET /api/projects/{短码}?view=stock
GET /api/stats
GET /api/assets</pre></section>`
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
      field('Quota', '请求额度 · 0 不限', k.Quota || 0, 'number', 'min="0"') +
      field('IP', '仅允许此 IP · 可留空', k.IP) +
      field('Expires', '到期时间', iso(k.Expires), 'datetime-local') +
      '<small>仅勾选必要操作。项目查看包含访问明细，删除项目会同时删除关联数据。密钥管理仅允许委派已有业务权限。</small>' +
      [...sections].map(([mod, fields]) =>
        `<fieldset><legend>${scopeModules[mod]}</legend><div class="scope-options">${fields.join('')}</div></fieldset>`,
      ).join(''),
      async (v) => {
        const Scopes = grants.filter((s) => v[s])
        if (!Scopes.length) throw Error('请至少选择一项权限')
        if (children(k) && !confirm('保存后将撤销该密钥签发的全部子密钥，确定继续？')) throw Error('未保存，子密钥保持有效')
        const Expires = v.Expires === iso(k.Expires) ? (k.Expires || 0) : unix(v.Expires)
        const result = await api('keys', k.ID ? 'PUT' : 'POST', {
          ID: k.ID, Name: v.Name, IP: v.IP, Quota: +v.Quota, Expires, Scopes,
        })
        if (result.Token) secret('新的 API 密钥', result.Token)
        else toast('权限已更新')
        await c.refresh()
      },
    )
    const submit = $('[type=submit]', d)
    const count = () => { submit.textContent = `保存（${$$('input:checked', d).length} 项）` }
    $('form', d).onchange = count
    count()
  }
  $('#new').onclick = () => edit()
  $$('[data-edit-key]', c.main).forEach((el) => (el.onclick = () => edit(Keys[el.dataset.editKey])))
  $$('[data-revoke]', c.main).forEach((el) => {
    el.onclick = async () => {
      const k = Keys[el.dataset.revoke]
      if (confirm(children(k) ? '立即撤销此密钥及其全部子密钥？' : '立即撤销此密钥？')) {
        await post('keys', { ID: k.ID })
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
async function members(c) {
  const { Users, Teams } = await api('manage')
  const opts = Object.fromEntries(Teams.map((t) => [t.ID, t.Name]))
  const manage = async (op, data) => {
    await post('manage/' + op, data)
    await c.refresh()
  }
  c.main.innerHTML =
    heading(
      '成员权限',
      '用户组控制模块访问和群活码创建数量。',
      '<button id="invite">生成邀请码</button><button class="primary" id="new">添加成员</button>',
    ) +
    `<section class="panel"><h2>团队成员</h2>${Users.map((u, i) => `<div class="line"><span>${esc(u.Name)}<small>${esc(u.Email)} · ${fmt(u.Expires)}</small></span><b>${u.Admin ? '管理员' : esc(opts[u.Team])}</b>${u.Admin ? '' : `<small>${u.Disabled ? '停用' : '正常'}</small><button data-member="${i}">编辑</button><button class="danger" aria-label="删除成员" data-rm="${i}">${icon('trash', 16)}</button>`}</div>`).join('')}</section>
 <section class="panel"><div class="spread"><h2>用户组</h2><button id="team">新建用户组</button></div>${Teams.map((t, i) => `<div class="line"><span>${esc(t.Name)}<small>群活码上限 · ${t.Quota || '不限'}</small></span><button data-team="${i}">编辑权限</button>${t.ID === 1 ? '' : `<button class="danger" data-del="${i}">删除</button>`}</div>`).join('')}</section>`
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
  const team = (t = {}) =>
    modal(
      '用户组权限',
      field('Name', '名称', t.Name, 'text', 'required') +
        field('Quota', '群活码额度 · 0 不限', t.Quota || 0, 'number', 'min="0"') +
        `<div class="grid">${Object.entries(names)
          .filter(([k]) => !['home', 'members', 'settings', 'account'].includes(k))
          .map(([k, v]) => toggle(k, v, t.Modules?.split(',').includes(k)))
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
            Modules: Object.keys(v)
              .filter((k) => Object.hasOwn(names, k))
              .join(','),
          },
        }),
    )
  $('#new', c.main).onclick = () => user()
  $('#team', c.main).onclick = () => team()
  $('#invite', c.main).onclick = async () =>
    secret('一次性邀请码 · 7 天有效', (await post('manage/invite')).Token)
  $$('[data-member]', c.main).forEach((el) => (el.onclick = () => user(Users[el.dataset.member])))
  $$('[data-team]', c.main).forEach((el) => (el.onclick = () => team(Teams[el.dataset.team])))
  $$('[data-rm]', c.main).forEach(
    (el) =>
      (el.onclick = () =>
        confirm('永久删除该成员及其所有项目、素材与库存？') &&
        manage('delete-user', { User: { ID: Users[el.dataset.rm].ID } })),
  )
  $$('[data-del]', c.main).forEach(
    (el) =>
      (el.onclick = () =>
        confirm('删除这个用户组？') &&
        manage('delete-team', { Team: { ID: Teams[el.dataset.del].ID } })),
  )
}
function settings(c) {
  const { Settings: s, Base, SMTP, WeChat } = c.state
  c.main.innerHTML =
    heading('系统设置', '管理公开地址、图片域名和注册入口。') +
    `<form class="panel narrow"><h2>域名与注册</h2><p>当前服务地址为 ${esc(Base)}。域名需包含协议并指向本服务，不带末尾斜线。</p>
 ${area('Domains', '可选域名 · 每行一条', (s.Domains || []).join('\n'), 'https://go.example.com')}
 ${field('ImageBase', '素材图片域名', s.ImageBase, 'url', 'placeholder="https://img.example.com"')}
 ${field('BuyURL', '邀请码购买链接 · 留空隐藏入口', s.BuyURL, 'url')}
 <div class="error"></div><button type="submit" class="primary">保存设置</button></form>
 <section class="panel narrow"><h2>外部服务</h2><p>SMTP 邮件 · ${SMTP ? '已配置' : '未配置'}　 微信公众号 · ${WeChat ? '已配置' : '未配置'}</p><small>在服务端环境变量中管理凭据。配置状态仅表示参数已提供。</small></section>`
  bindForm($('form', c.main), async (v) => {
    await post('manage/settings', { Settings: { ...v, Domains: lines(v.Domains) } })
    await c.refresh()
    toast('配置已保存')
  })
}
function account(c) {
  c.main.innerHTML =
    heading('我的账号', esc(c.user.Name) + ' · ' + esc(c.user.Email)) +
    `<form class="panel narrow"><h2>更改密码</h2>${field('Current', '当前密码', '', 'password', 'required') + field('Password', '新密码', '', 'password', 'required')}<small>更新密码后会撤销旧会话与 API 密钥。</small><div class="error"></div><button type="submit" class="primary">更新密码</button></form>`
  bindForm($('form', c.main), async (v) => {
    await post('auth/password', v)
    await c.refresh()
    toast('密码已更新')
  })
}
export function toolsPage(c) {
  return { assets, api: apiKeys, members, settings, account }[c.page](c)
}
