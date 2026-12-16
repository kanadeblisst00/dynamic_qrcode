(() => {
  let theme = 'light'
  try {
    const saved = localStorage.getItem('mashu-theme')
    if (saved === 'dark' || saved === 'light') theme = saved
  } catch {}
  document.documentElement.dataset.theme = theme
  const meta = document.querySelector('meta[name="theme-color"]')
  if (meta) meta.content = theme === 'dark' ? '#0b1017' : '#f4f2ed'
})()
