const root = document.querySelector('#landing')
const message = (text) => (document.querySelector('#message').textContent = text)
async function send(path, data) {
  const response = await fetch(path, {
    method: 'POST',
    headers: { 'X-YLB': '1', 'Content-Type': 'application/json' },
    body: JSON.stringify(data),
    keepalive: true,
  })
  const result = await response.json()
  if (!response.ok) throw Error(result.error)
  return result
}
let tracked = false
function track(Action, el) {
  if (tracked) return
  tracked = true
  const Target = el?.closest('article')?.dataset.id || ''
  if (root.dataset.receipt)
    send('/event/' + root.dataset.receipt, { Action, Target }).catch(() => {})
}
async function copy(s, btn) {
  let ok = false
  try {
    await navigator.clipboard.writeText(s)
    ok = true
  } catch {
    try {
      const ta = document.createElement('textarea')
      ta.value = s
      ta.setAttribute('readonly', '')
      ta.style.cssText = 'position:fixed;left:-9999px;top:0;opacity:0'
      document.body.append(ta)
      ta.select()
      ok = document.execCommand('copy')
      ta.remove()
    } catch {}
  }
  if (ok) {
    message('已复制到剪贴板')
    if (btn) {
      const orig = btn.textContent
      btn.textContent = '已复制 ✓'
      setTimeout(() => {
        btn.textContent = orig
      }, 1500)
    }
  } else {
    prompt('请手动复制', s)
  }
}
async function init() {
  const tabs = [...document.querySelectorAll('.tab-bar [role="tab"]')]
  const panels = [...document.querySelectorAll('#slides article[data-id]')]
  if (tabs.length) {
    const activate = (id, focus = false) => {
      for (const tab of tabs) {
        const on = tab.dataset.tab === id
        tab.classList.toggle('active', on)
        tab.setAttribute('aria-selected', on ? 'true' : 'false')
        tab.tabIndex = on ? 0 : -1
        if (on && focus) tab.focus()
      }
      for (const panel of panels) {
        panel.hidden = panel.dataset.id !== id
      }
    }
    tabs.forEach((tab, idx) => {
      tab.onclick = () => activate(tab.dataset.tab)
      tab.onkeydown = (e) => {
        if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return
        e.preventDefault()
        const next = tabs[(idx + (e.key === 'ArrowRight' ? 1 : -1) + tabs.length) % tabs.length]
        activate(next.dataset.tab, true)
      }
    })
  }
  let timer
  for (const img of document.querySelectorAll('.scan')) {
    img.onpointerdown = () => {
      clearTimeout(timer)
      timer = setTimeout(() => track('press', img), 500)
    }
    img.oncontextmenu = () => track('press', img)
    img.onpointerup = img.onpointermove = img.onpointercancel = () => clearTimeout(timer)
  }
  document.querySelectorAll('[data-copy]').forEach(
    (b) =>
      (b.onclick = () => {
        copy(b.dataset.copy, b)
        track('copy', b)
      }),
  )
  document.querySelectorAll('a').forEach((b) => (b.onclick = () => track('click', b)))
}
if (root) init()
