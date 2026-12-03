// 复制文字。fnOS 走 HTTP（5666）时不是安全上下文，navigator.clipboard 不可用，退回 execCommand。
export async function copyText(text: string): Promise<boolean> {
  if (navigator.clipboard && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      /* 退回下面的办法 */
    }
  }
  const t = document.createElement('textarea')
  t.value = text
  t.style.position = 'fixed'
  t.style.opacity = '0'
  document.body.appendChild(t)
  t.select()
  try {
    return document.execCommand('copy')
  } finally {
    t.remove()
  }
}
