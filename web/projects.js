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
  copy,
  toast,
} from './ui.js'
import { pickAsset } from './tools.js'

export const descriptions = {
  group: '按扫码次数切换群二维码',
  service: '为访客分配在线客服',
  channel: '追踪来源渠道与访问设备',
  short: '缩短网址并分流访问',
  share: '设置封面与分享内容',
  shop: '展示商品、优惠价与淘口令',
  external: '微信、抖音链接与小程序码',
  frame: '内嵌网站，或引导访客打开原站',
  collection: '组合图片、文案与跳转链接',
  codes: '导入卡密，管理领取记录',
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
const number = (k, label, v = 0) => field(k, label, v, 'number', 'min="0" required')
const image = (k, label, v) =>
  `<div class="asset-input">${field(k, label, v, 'text', 'placeholder="粘贴图片链接或选择素材"')}<button type="button" class="pick">选图</button></div>`
function targetHTML(k, t, canGenerateScheme) {
  const scan = ['group', 'service'].includes(k),
    shop = k === 'shop'
  return `<fieldset data-id="${esc(t.ID)}"><div class="spread"><b>目标 <span class="number"></span></b><div class="actions">
 <button type="button" class="link up">上移</button><button type="button" class="link down">下移</button>
 <button type="button" class="link danger remove">移除</button></div></div>
 ${shop ? '<button type="button" class="link parse">从推广文案提取</button>' : ''}
 ${field('Label', k === 'service' ? '客服微信号' : shop ? '商品名称' : '目标名称', t.Label)}
 ${!['short', 'channel', 'frame'].includes(k) ? image('Image', scan ? '二维码图片' : k === 'external' ? '微信 / 抖音小程序码' : '展示图片', t.Image) : ''}
 ${field('URL', scan ? '或填写链接，自动生成二维码' : k === 'external' ? '目标链接或应用 Scheme' : '目标网址', t.URL, 'text', 'placeholder="https://"')}
 ${k === 'external' && canGenerateScheme ? `<details class="scheme"><summary>生成微信小程序链接</summary>
 <label>已发布的页面路径<input class="mini-path" placeholder="pages/home/index"></label>
 <label>页面参数（选填）<input class="mini-query" placeholder="id=123&from=card"></label>
 <button type="button" class="soft generate">生成并填入目标链接</button></details>` : ''}
 ${k === 'collection' ? area('Body', '图文正文', t.Body, '可写多行说明，留空则只显示图片或链接') : ''}
 ${shop ? `<div class="grid">${field('Original', '原价', t.Original)}${field('Price', '优惠价', t.Price)}</div>` : ''}
 ${shop || k === 'collection' ? area('Copy', shop ? '淘口令' : '复制内容', t.Copy) : ''}
 <div class="grid">${number('TargetLimit', '阈值 · 0 不限', t.Limit)}${select('Device', '设备分流规则', devices, t.Device)}</div>
 <div class="spread">${toggle('Disabled', '停用此目标', t.Disabled)}${t.ID ? `<small>访问 ${t.Hits} 次 · 互动 ${t.Actions} 次</small>` : ''}</div></fieldset>`
}
export function edit(c, k, p = {}) {
  const codes = k === 'codes',
    multi = ['shop', 'collection'].includes(k)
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
  const choices = multi ? { list: '按列表展示', carousel: '轮播展示', ...modes } : modes
  const d = modal(
    (p.Slug ? '编辑' : '新建') + names[k],
    `<div class="grid">${field('Title', '项目标题', p.Title, 'text', 'required maxlength="100" placeholder="为项目起个名字"')}
 ${field('Slug', '短码', p.Slug, 'text', p.Slug ? 'readonly' : 'placeholder="留空自动生成"')}</div>
 ${area('Note', '页面说明', p.Note, '展示给访客的文字')}
 ${['share', 'external', 'shop', 'collection', 'codes', 'group'].includes(k) ? image('Cover', '封面图片', p.Cover) : ''}
 ${k === 'frame' ? select('FrameMode', '打开方式', { embed: '嵌入网页 · 同时提供原站入口', guide: '引导访问 · 展示说明和原站链接' }, p.FrameMode) : ''}
 ${k === 'service' ? field('Hours', '在线时间（北京时间）', p.Hours, 'text', 'placeholder="09:00-18:00"') : ''}
 ${k === 'group' ? select('Merge', '并流到其他群活码', groups, p.Merge) : ''}
 ${
   codes
     ? `<p>保存后进入「库存」批量添加卡密。访客登录后可领取。</p>${toggle('Repeat', '允许同一账号多次领取', p.Repeat)}${number('Interval', '重复领取间隔（秒）', p.Interval)}`
     : `${select('Mode', '展示与分流', choices, p.Mode)}<div id="targets"></div><button type="button" class="soft" id="add">${icon('plus', 16)} 添加目标</button>`
 }
 <details><summary>访问规则与域名</summary>
 <div class="grid">${select('Audience', '允许访问', audiences, p.Audience)}${field('Expires', '到期时间', iso(p.Expires), 'datetime-local')}
 ${number('Limit', '总访问上限 · 0 不限', p.Limit)}${field('Fallback', '无法访问时的备用链接', p.Fallback, 'url')}</div>
 ${select('Domain', '短链域名', domains, p.Domain)}<div class="grid">${select('Entry', '入口域名', domains, p.Entry)}${select('Landing', '落地域名', domains, p.Landing)}</div>
 ${k === 'short' ? area('Pool', '轮询落地域名 · 每行一个已授权域名，使用时留空固定落地域名', (p.Pool || []).join('\n')) : ''}
 ${area('Blocked', codes ? '禁止领取的账号或 IP，每行一条' : '禁止访问的 IP，每行一条', (p.Blocked || []).join('\n'))}
 ${!codes && !multi ? toggle('Sticky', '7 天内同一浏览器固定目标，重复访问不计数', p.Sticky) : ''}
 ${toggle('Notify', '达到阈值时通知（需服务端配置）', p.Notify)}</details>`,
    async (v) => {
      const project = {
        Kind: k,
        ProjectID: p.ProjectID,
        Version: p.Version,
        Targets: [],
        Repeat: !!v.Repeat,
        Sticky: multi ? !['list', 'carousel'].includes(v.Mode) && !!p.Sticky : !!v.Sticky,
        Notify: !!v.Notify,
        Disabled: !!p.Disabled,
        Expires: unix(v.Expires),
        Interval: Number(v.Interval || 0),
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
        'FrameMode',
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
      if (!p.Slug && !codes) share(result)
      else if (codes && !p.Slug) await stock(c, result)
      else toast('已保存')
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
  const add = (t) => {
    $('#targets', d).insertAdjacentHTML('beforeend', targetHTML(k, t, c.state.CanGenerateScheme))
    renumber()
  }
  if (!codes) {
    for (const t of p.Targets || [{}]) add(t)
    $('#add', d).onclick = () => {
      add({})
      $('fieldset:last-child', d).scrollIntoView({ block: 'center' })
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
    if (el.matches('.generate')) {
      const target = $('[name=URL]', f)
      if (target.value && !confirm('用生成的小程序链接替换现有地址？')) return
      el.disabled = true
      try {
        const result = await post('external/scheme', {
          Path: $('.mini-path', f).value.trim(),
          Query: $('.mini-query', f).value.trim(),
        })
        if (f.isConnected) {
          target.value = result.URL
          $('.scheme', f).open = false
          toast('已填入小程序链接，请保存项目')
        }
      } catch (error) {
        toast(error.message)
      } finally {
        el.disabled = false
      }
    }
    if (el.matches('.remove')) {
      f.remove()
      renumber()
    }
    if (el.matches('.pick')) pickAsset(c, $('input', el.parentNode))
    if (el.matches('.parse')) {
      const text = prompt('粘贴淘宝联盟推广文案，提取后请核对字段')
      if (!text) return
      const fields = {
        Label: text.split('\n')[0],
        URL: text.match(/https?:\/\/[^\s，。]+/)?.[0],
        Copy: text.match(/[￥¥$€][A-Za-z0-9]+[￥¥$€]/)?.[0],
        Price: text.match(/(?:券后|到手)[^\d]*([\d.]+)/)?.[1],
        Original: text.match(/原价[^\d]*([\d.]+)/)?.[1],
      }
      for (const [name, value] of Object.entries(fields))
        if (value) $(`[name=${name}]`, f).value = value
    }
  }
}
function share(p) {
  const d = modal(
    '分享' + names[p.Kind],
    `<div class="qr"><h3>${esc(p.Title)}</h3><img alt="分享二维码" src="/qr/${p.Slug}"><pre>${esc(p.URL)}</pre>
 <div class="actions"><button type="button" class="primary">${icon('copy', 16)}复制链接</button><a class="btn" download="${p.Slug}.png" href="/qr/${p.Slug}">${icon('download', 16)}下载二维码</a></div></div>`,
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
  const { Visits, Project: x } = await api(projectPath(p) + '&view=visits')
  if (!previous?.isConnected || !$('#dialog').open) return
  const d = modal(
    '访问详情',
    `<h3>${esc(x.Title)}</h3><p>累计 ${x.Hits} 次 · 今日 ${x.Today} 次 · 互动 ${x.Actions} 次</p>
 ${(x.Targets || []).map((t, i) => `<div class="line"><b>${esc(t.Label || '目标 ' + (i + 1))}</b><small>${t.Disabled ? '已关闭' : t.Hits + ' / ' + (t.Limit || '不限')} · 互动 ${t.Actions}</small><button type="button" data-reset="${t.ID}">清零</button></div>`).join('')}
 <div class="spread"><h3>最近来源</h3><button type="button" data-reset="" class="danger">清空访问数据</button></div>
 ${Visits.map((v) => `<div class="line"><span>${esc(v.IP)} · ${esc(v.Device)} / ${esc(v.App)}<small>${fmt(v.Last)} ${esc(v.Campaign)}</small></span><b>${v.Count} 次</b></div>`).join('') || empty('暂无访问记录')}`,
  )
  for (const el of $$('[data-reset]', d)) {
    bindAction(el, async () => {
      if (!confirm('清除相应访问数据及分配记录？')) return
      await post(projectPath(p, '/reset'), { Target: el.dataset.reset })
      await c.refresh()
      if (el.isConnected && d.open) await detail(c, p)
    })
  }
}
async function stock(c, p) {
  const d = modal(
    '卡密库存',
    `<h3 id="stock-title">${esc(p.Title)}</h3>
 ${area('CSV', '批量导入', '', '每行一条，支持 CSV 第一列')}
 <input id="csv" type="file" accept=".csv,.txt"><div class="spread"><button type="button" class="primary" id="import">导入库存</button><button type="button" class="danger" id="clear">清空未领取</button></div>
 <div id="stock-page" aria-live="polite">正在读取库存…</div>`,
  )
  const page = $('#stock-page', d)
  const input = $('textarea', d)
  const csv = $('#csv', d)
  const cursors = [0]
  let busy = false
  async function load(index, op, data) {
    if (busy) return
    busy = true
    const controls = $$('button:not([data-close]), textarea, input', d).filter((el) => !el.disabled)
    controls.forEach((el) => (el.disabled = true))
    try {
      if (op) {
        await post(projectPath(p, '/' + op), data)
        if (op === 'import') {
          input.value = ''
          csv.value = ''
        }
        await c.refresh()
      }
      if (!page.isConnected || !d.open) return
      const { Stock, Remaining, Next } = await api(projectPath(p) + '&view=stock&after=' + cursors[index])
      if (!page.isConnected || !d.open) return
      if (Next) cursors[index + 1] = Next
      $('#stock-title', d).textContent = p.Title + ' · 剩余 ' + Remaining + ' 份'
      page.innerHTML = `<div class="spread"><button type="button" id="previous" ${index ? '' : 'disabled'}>上一页</button>
        <small>第 ${index + 1} 页</small><button type="button" id="next" ${Next ? '' : 'disabled'}>下一页</button></div>
        ${Stock.map((t) => `<div class="line"><span>${esc(t.Value)}<small>${t.Claimant ? esc(t.Claimant) + ' · ' + fmt(t.Claimed) : '待领取'}</small></span>${!t.Claimant ? `<button type="button" data-code="${t.ID}">编辑</button><button type="button" data-discard="${t.ID}">删除</button>` : ''}</div>`).join('') || empty('尚未导入卡密')}`
      $('#previous', page).onclick = () => load(index - 1)
      $('#next', page).onclick = () => load(index + 1)
      page.onclick = (e) => {
        const el = e.target.closest('[data-discard], [data-code]')
        if (!el) return
        if (el.dataset.discard) {
          if (confirm('删除这条卡密？'))
            load(index && Stock.length === 1 && !Next ? index - 1 : index, 'discard', { ID: +el.dataset.discard })
        } else {
          const ID = +el.dataset.code
          const Value = prompt('修改卡密', Stock.find((item) => item.ID === ID).Value)
          if (Value) load(index, 'edit-code', { ID, Value })
        }
      }
    } catch (error) {
      if (page.isConnected && d.open) {
        if (!page.children.length) page.textContent = '库存读取失败，请关闭后重试'
        toast(error.message)
      }
    } finally {
      controls.forEach((el) => (el.disabled = false))
      busy = false
    }
  }
  csv.onchange = async (e) => {
    const file = e.target.files[0]
    if (!file) return
    const text = await file.text()
    if (csv.files[0] === file) input.value = text
  }
  $('#import', d).onclick = () => load(0, 'import', { CSV: input.value })
  $('#clear', d).onclick = () => confirm('清空所有未领库存？') && load(0, 'clear-stock', {})
  await load(0)
}
export function projectRows(c, list) {
  const rows = $('#rows', c.main)
  rows.innerHTML =
    list
      .map((p, i) => {
        const expired = p.Expires && p.Expires <= Date.now() / 1000
        return `<div class="project" data-row="${i}">${badge(p.Kind, Object.keys(descriptions).indexOf(p.Kind))}
 <div class="title"><b>${esc(p.Title)}</b><a target="_blank" rel="noopener" href="${esc(p.URL)}">${names[p.Kind]} · /s/${esc(p.Slug)}</a></div>
 <span class="status ${p.Disabled || expired ? 'off' : ''}">${p.Disabled ? '已停用' : expired ? '已过期' : '运行中'}</span>
 <div class="count"><b>${p.Hits}</b><small>今日 ${p.Today}</small></div>
 <div class="actions"><button data-act="share">分享</button><button data-act="edit">编辑</button>${p.Kind === 'codes' ? '<button data-act="stock">库存</button>' : ''}<button data-act="more" aria-label="更多操作">${icon('more')}</button></div></div>`
      })
      .join('') || empty('暂无项目', '新建项目后，可在这里管理和分享。')
  rows.onclick = (e) => {
    const el = e.target.closest('[data-act]')
    if (!el) return
    const p = list[el.closest('[data-row]').dataset.row]
    switch (el.dataset.act) {
      case 'edit':
        return edit(c, p.Kind, p)
      case 'share':
        return share(p)
      case 'stock':
        return stock(c, p)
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
      if (form.isConnected && d.open) d.close()
      await c.refresh()
    })
    bindAction($('#delete', d), async () => {
      if (!confirm('永久删除项目、访问数据及相关库存？')) return
      await api(projectPath(p), 'DELETE')
      if (form.isConnected && d.open) d.close()
      await c.refresh()
    })
  }
}
export function projectList(c) {
  const { page, projects, main } = c,
    list = projects.filter((p) => p.Kind === page)
  main.innerHTML =
    heading(
      names[page],
      descriptions[page],
      `${page === 'short' ? '<button id="batch">批量创建</button>' : ''}<button id="new" class="primary">${icon('plus')}新建${names[page]}</button>`,
    ) +
    `<section class="panel"><div class="spread"><h2>全部项目 <small>${list.length}</small></h2><span class="input search">${icon('search', 16)}<input type="search" placeholder="搜索标题或短码"></span></div><div id="rows"></div></section>`
  $('#new').onclick = () => edit(c, page)
  $('.search input').oninput = (e) =>
    projectRows(
      c,
      list.filter((p) => (p.Title + p.Slug).toLowerCase().includes(e.target.value.toLowerCase())),
    )
  if ($('#batch'))
    $('#batch').onclick = () =>
      modal(
        '批量创建短网址',
        area('URLs', '每行一个网址，最多 100 条', '', 'https://example.com'),
        async (v) => {
          await post(
            'batch',
            lines(v.URLs).map((link) => ({
              Kind: 'short',
              Title: new URL(link).hostname,
              Targets: [{ URL: link }],
            })),
          )
          await c.refresh()
        },
      )
  projectRows(c, list)
}
