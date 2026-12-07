// 站点的证书下拉选项：站点弹窗和“证书分配”表共用。
import type { Certificate } from '../api/types'
import { T } from '../i18n'
import { covering, pickAuto, usable } from './cert'
import { caName, fmtDate } from './view'

export interface CertChoice {
  value: string // 'auto' 或证书 ID（el-select 把空字符串当成“没选”，所以自动用 auto）
  label: string
  // 手机的选项面板里分两行：title 是证书域名（或“自动”），sub 是签发方和到期日
  title: string
  sub?: string
}

export function certDesc(c: Certificate): string {
  const D = T.siteDlg
  return D.certOption(c.names.join(', '), caName(c), c.not_after && usable(c) ? fmtDate(c.not_after) : D.certNotReady)
}

/** 能覆盖这个域名的证书 + “自动”一项；已指定但现在不覆盖的（例如改了域名）也列出来，方便用户改掉。 */
function certSub(c: Certificate): string {
  return `${caName(c)} · ${c.not_after && usable(c) ? fmtDate(c.not_after) : T.siteDlg.certNotReady}`
}

export function certChoices(host: string, hostOk: boolean, certs: Certificate[], currentId: string): CertChoice[] {
  const D = T.siteDlg
  const cover = hostOk ? covering(certs, host) : []
  const auto = hostOk ? pickAuto(certs, host) : undefined
  const opts: CertChoice[] = [
    {
      value: 'auto',
      label: !hostOk ? D.certAutoEmpty : auto ? D.certAuto(certDesc(auto)) : D.certAutoNone,
      title: D.certAutoEmpty,
      sub: !hostOk ? undefined : auto ? D.certAutoCur(certDesc(auto)) : D.certAutoNoneSub,
    },
  ]
  const one = (c: Certificate): CertChoice => ({ value: c.id, label: certDesc(c), title: c.names.join(', '), sub: certSub(c) })
  for (const c of cover) opts.push(one(c))
  const cur = certs.find((c) => c.id === currentId)
  if (cur && !cover.includes(cur)) opts.push(one(cur))
  return opts
}
