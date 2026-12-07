// 和 fnOS 宿主打交道（@trimjs/web-app）。只在需要时才创建，独立浏览器或本地预览里拿不到宿主。
import { TrimApp } from '@trimjs/web-app'
import { isMock } from '../api'
import { T } from '../i18n'

let app: TrimApp | undefined
function host(): TrimApp {
  app ??= new TrimApp()
  return app
}

/**
  * 打开 fnOS 的目录选择器，选中的目录由系统授权给应用（只读）。
  * 取消返回 undefined；失败抛出错误（例如不是管理员）。
 */
export async function pickDir(): Promise<string | undefined> {
  if (isMock) return '/vol1/1000/www'
  const h = host()
  try {
    await h.ready()
  } catch (e) {
    app = undefined // 连不上宿主（例如窗口在应用升级前打开的），下次重新连
    throw e
  }
  if (h.isStandaloneWeb) throw new Error(T.host.needFnos)
  const res = await h.pickSharedFile({ title: T.host.pickTitle })
  if (!res) return undefined
  if (res.code !== 0) throw new Error(res.msg || T.host.pickFailed)
  return res.data?.[0]
}

/** 在 fnOS 文件管理里打开目录。不在 fnOS 窗口里或打开失败时抛出错误。 */
export async function openInFileManager(path: string): Promise<void> {
  if (isMock) return
  const h = host()
  try {
    await h.ready()
  } catch (e) {
    app = undefined
    throw e
  }
  if (h.isStandaloneWeb) throw new Error(T.host.needFnos)
  const res = (await h.openFileManager(path)) as { code?: number; msg?: string } | undefined
  if (typeof res?.code === 'number' && res.code !== 0) throw new Error(res.msg || T.host.openFailed)
}

/**
  * 跟随 fnOS 的亮色/暗色主题。在 fnOS 窗口里返回 true；
  * 独立浏览器、本地预览或连不上宿主时返回 false，由调用方改用系统设置。
 */
export async function followHostTheme(apply: (dark: boolean) => void): Promise<boolean> {
  if (isMock) return false
  try {
    const h = host()
    await h.ready()
    if (h.isStandaloneWeb) return false
    const sync = async () => apply((await h.getPlatformConfig()).theme === 'dark')
    await sync()
    const resync = () => void sync().catch(() => {})
    if (h.isWeb) {
      // 网页端的 fnOS 窗口有主题变化的通知，订阅失败不影响已读到的主题。
      // 事件参数的格式文档没写，收到后重新读一次配置
      await h.$on('os/theme', resync).catch(() => {})
    } else {
      // 手机 App 没有主题变化的通知（SDK 的 $on 只支持网页端），但每次读配置都是现问 App 的。
      // 页面的深浅色（prefers-color-scheme）变了、或者回到页面时，重读一次
      window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', resync)
      document.addEventListener('visibilitychange', () => document.visibilityState === 'visible' && resync())
    }
    return true
  } catch {
    app = undefined
    return false
  }
}
