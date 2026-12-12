const root = document.querySelector('#landing')
const message = (text) => (document.querySelector('#message').textContent = text)
async function send(path, data) {
  const response = await fetch(path, {
    method: 'POST',
    headers: { 'X-YLB': '1', 'Content-Type': 'application/json' },
    body: JSON.stringify(data),
    keepalive: true,
  })
  if (response.status === 401) {
    location.href = '/#login/' + root.dataset.slug
    return
  }
  const result = await response.json()
  if (!response.ok) throw Error(result.error)
  return result
}
function track(Action, el) {
  const Target = el?.closest('article')?.dataset.id || ''
  if (root.dataset.receipt)
    send('/event/' + root.dataset.receipt, { Action, Target }).catch(() => {})
}
async function copy(s) {
  try {
    await navigator.clipboard.writeText(s)
    message('已复制到剪贴板')
  } catch {
    prompt('请手动复制', s)
  }
}
async function init() {
  let timer
  for (const img of document.querySelectorAll('.scan')) {
    img.onpointerdown = () => {
      timer = setTimeout(() => track('press', img), 600)
    }
    img.onpointerup = img.onpointermove = img.onpointercancel = () => clearTimeout(timer)
  }
  document.querySelectorAll('[data-copy]').forEach(
    (b) =>
      (b.onclick = () => {
        copy(b.dataset.copy)
        track('copy', b)
      }),
  )
  document.querySelectorAll('a').forEach((b) => (b.onclick = () => track('click', b)))
  const claim = document.querySelector('#claim')
  if (claim)
    claim.onclick = async () => {
      if (claim.disabled) return
      claim.disabled = true
      try {
        const x = await send('/claim/' + root.dataset.slug, {})
        if (x) {
          message((x.Existing ? '已领取 · ' : '领取成功 · ') + x.Value)
          track('click')
        }
      } catch (e) {
        message(e.message)
      } finally {
        claim.disabled = false
      }
    }
  const slides = document.querySelector('.carousel')
  if (slides) {
    let index = 0
    function show(n) {
      index = (n + slides.children.length) % slides.children.length
      ;[...slides.children].forEach((el, i) => (el.hidden = i !== index))
    }
    show(0)
    document.querySelector('#prev').onclick = () => show(index - 1)
    document.querySelector('#next').onclick = () => show(index + 1)
  }
  const share = document.querySelector('#share')
  if (!share) return
  const title = document.querySelector('h1').textContent,
    link = location.href.split('#')[0]
  const meta = (name) => document.querySelector('meta[property="og:' + name + '"]').content
  share.onclick = async () => {
    try {
      if (navigator.share) await navigator.share({ title, text: meta('description'), url: link })
      else await copy(link)
    } catch {}
  }
  if (root.dataset.wx !== 'true' || !navigator.userAgent.includes('MicroMessenger')) return
  const script = document.createElement('script')
  script.src = 'https://res.wx.qq.com/open/js/jweixin-1.6.0.js'
  script.onerror = () => message('微信组件未加载，可复制链接分享')
  script.onload = async () => {
    try {
      const res = await fetch('/api/wx/' + root.dataset.slug + '?url=' + encodeURIComponent(link))
      const config = await res.json()
      if (!res.ok) throw Error(config.error)
      wx.error(() => message('微信签名失败，请核对 JS 接口安全域名'))
      wx.ready(() => {
        const card = { title, desc: meta('description'), link, imgUrl: meta('image') }
        wx.updateAppMessageShareData(card)
        wx.updateTimelineShareData(card)
        share.onclick = () => message('请点击微信右上角菜单分享')
      })
      wx.config({
        ...config,
        debug: false,
        jsApiList: ['updateAppMessageShareData', 'updateTimelineShareData'],
      })
    } catch (e) {
      message(e.message)
    }
  }
  document.head.append(script)
}
if (root) init()
