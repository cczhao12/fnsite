// 设置项的校验：桌面的设置页和手机设置页里的单项编辑共用。
import { T } from '../i18n'
import { isIP } from './validate'

const S = T.settings

export const portErr = (v: string) => (!/^\d+$/.test(v) || Number(v) < 1 || Number(v) > 65535 ? S.errPort : '')

// DNS 检查服务器一项一项填：每项是 IP 或 IP:端口，至少一项
export const resolverErr = (x: string) => (isIP(x.replace(/:\d+$/, '')) ? '' : S.errResolver(x))
export const resolversErr = (r: string[]) => (r.length ? '' : S.errResolvers)

export const emailErr = (v: string) => (v.trim() && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(v.trim()) ? S.errEmail : '')
