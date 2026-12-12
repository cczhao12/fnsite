// 视口高度与滚动锁
// 飞牛 App 内嵌 WKWebView 里 100vh / 100dvh 不一定等于真正看得见的高度（底部工具栏、
// 键盘都会让可视区变小），所以把 visualViewport 的真实高度写进 --appvh，弹窗高度只认它。

let lockedY = 0

export function syncViewport() {
  const vv = window.visualViewport
  const h = Math.round(vv ? vv.height : window.innerHeight)
  document.documentElement.style.setProperty('--appvh', h + 'px')
}

export function lockPageScroll() {
  if (document.body.classList.contains('page-locked')) return
  // 桌面宽度下没有滚动条会让内容横向抖一下，只在手机宽度锁
  if (window.innerWidth > 767) return
  lockedY = window.pageYOffset || document.documentElement.scrollTop || 0
  document.body.style.top = -lockedY + 'px'
  document.body.classList.add('page-locked')
}

export function unlockPageScroll() {
  if (!document.body.classList.contains('page-locked')) return
  document.body.classList.remove('page-locked')
  document.body.style.top = ''
  window.scrollTo(0, lockedY)
}

export function watchViewport() {
  syncViewport()
  const soon = () => requestAnimationFrame(syncViewport)
  window.visualViewport?.addEventListener('resize', soon)
  window.visualViewport?.addEventListener('scroll', soon)
  window.addEventListener('resize', soon)
  window.addEventListener('orientationchange', () => window.setTimeout(syncViewport, 150))
}
