// 手机布局：飞牛 App 里（User-Agent 带 FNAppType/）一律用手机布局；其他情况按浏览器给的标记，
// User-Agent 里有 Mobile 就用手机布局，否则用桌面布局，不看屏幕宽度。电脑窗口拖窄了出滚动条。
// 不跟飞牛 App 的“请求桌面模式”：iPad 上它接反了（关着发 Mac 的 User-Agent，打开反而发 iPad 的，已实测）。
// 只在启动时判断一次。结果同时写到 <html class="m">，样式里用 html.m 区分，和脚本用同一个判断。
import { ref } from 'vue'

const ua = navigator.userAgent
const nav = navigator as Navigator & { userAgentData?: { mobile?: boolean } }
export const mobile = ref(/FNAppType\//.test(ua) || (nav.userAgentData?.mobile ?? /Mobile/.test(ua)))
document.documentElement.classList.toggle('m', mobile.value)

// 返回键关闭弹出面板：打开时压一条历史记录，按返回（安卓返回键、飞牛 App 左上角返回）时关掉最上面的面板。
// 面板被界面关闭（点 ✕、保存后）时把那条记录退掉，历史里不留多余的记录。
const stack: (() => void)[] = []
let selfBack = 0 // 自己调用 history.back() 引起的 popstate，不当作用户按了返回

/** 打开面板时调用，返回值在面板被界面关闭时调用。 */
export function backClosable(close: () => void): () => void {
  history.pushState({ ...history.state, sheet: stack.length + 1 }, '')
  stack.push(close)
  return () => {
    const i = stack.indexOf(close)
    if (i < 0) return // 已经被返回键关掉了
    stack.splice(i, 1)
    selfBack++
    history.back()
  }
}

window.addEventListener('popstate', () => {
  if (selfBack > 0) {
    selfBack--
    return
  }
  const depth = Number(history.state?.sheet) || 0
  while (stack.length > depth) stack.pop()!()
})
