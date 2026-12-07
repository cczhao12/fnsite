// 后端只返回状态码和原始错误信息，展示文字由前端（i18n）决定。

export type Proto = 'http' | 'https'

export type SiteKind = 'proxy' | 'dir'

/** 站点当前的问题，由后端计算。 */
export type SiteIssue =
  | { code: 'no_cert' } // HTTPS 没有证书覆盖
  | { code: 'cert_pending' } // 覆盖它的证书还在申请
  | { code: 'cert_failed' } // 覆盖它的证书签发失败
  | { code: 'cert_expired' } // 证书已过期
  | { code: 'cert_expiring'; days: number } // 导入的证书快到期
  | { code: 'dir_denied' } // 静态目录没有读权限
  | { code: 'port_busy'; port: number } // 端口被别的程序占用

export interface Site {
  id: string
  name: string
  host: string
  proto: Proto
  port: number
  // HTTPS 站点的 HTTP 跳转：443 的站点从 80 跳；其他端口从同一端口的 http:// 跳
  redirect: boolean
  kind: SiteKind
  upstream: string // 反向代理：http://host:port
  dir: string // 静态目录：绝对路径
  browse: boolean // 静态目录：显示目录列表
  no_readme?: boolean // 静态目录：不渲染 README.md（反着存，默认渲染）
  hsts: boolean
  mtls?: boolean // 只允许带有效客户端证书的设备访问
  cert_id: string // 空 = 自动
  enabled: boolean
  issues: SiteIssue[]
}

export type SiteInput = Omit<Site, 'id' | 'issues'> & { id?: string }

export type CertSource = 'acme' | 'upload' | 'self'
export type CertState = 'ok' | 'pending' | 'failed' | 'expiring' | 'expired'
export type CA = 'letsencrypt'

export interface Certificate {
  id: string
  source: CertSource
  names: string[]
  state: CertState
  not_before?: string // 生效时间，和 not_after 来自同一张证书
  not_after?: string // ISO 时间；还没签发时为空
  issuer?: string // 上传的证书：签发机构
  credential_id?: string // ACME
  ca?: CA // ACME
  error?: string // 最近一次签发失败的原始信息
  next_retry_at?: string // 失败后下次自动重试的时间
  progress?: { step: 1 | 2 | 3 | 4; since: string } // 申请中：1 检查凭据 2 添加记录 3 等待生效 4 签发
  sites: string[] // 实际用到这张证书的站点 ID
  share?: boolean // 在 fnOS 文件管理的“应用文件”里提供证书文件
  share_dirs?: string[] // 已写入的文件夹（相对共享目录），一个域名一个
  share_root?: string // 共享目录的实际路径
  share_error?: string
}

/** 客户端证书（mTLS）。私钥不保存，只在签发时返回一次 .p12。 */
export interface ClientCert {
  id: string
  name: string
  state: 'ok' | 'revoked' | 'expired'
  issued_at: string
  not_after: string
  forever: boolean
  revoked_at?: string
  sites: string[] // 能访问的站点 ID；空表示所有开启了 mTLS 的站点
}

export interface IssuedClient {
  client: ClientCert
  p12: string // base64
  password: string
}

export type CertInput =
  | { source: 'acme'; names: string[]; credential_id: string }
  | { source: 'upload'; cert_pem: string; key_pem: string }
  | { source: 'self'; names: string[] }

export interface ProviderField {
  key: string
  label: string
  secret: boolean // 界面上默认显示成圆点，可以点小眼睛查看
  required: boolean
}

export interface Provider {
  id: string
  name: string
  fields: ProviderField[]
}

export interface Credential {
  id: string
  name: string
  provider: string
  values: Record<string, string> // 所有字段，包括密钥（本地应用，有权限的人可以查看）
  last_test?: { ok: boolean; message: string; at: string }
  used_by: string[] // 证书 ID
}

export interface CredentialInput {
  id?: string
  name: string
  provider: string
  values: Record<string, string>
}

export interface Settings {
  default_http_port: number
  default_https_port: number
  resolvers: string[]
  acme_email: string
}

export type LogLevel = 'info' | 'warn' | 'error'
export type LogCategory = 'cert' | 'config' | 'export' | 'service'

export interface LogEntry {
  time: string
  level: LogLevel
  category: LogCategory
  message: string
}

/** 版本号和构建时间（UTC，RFC 3339；本地开发时为空）。 */
export interface VersionInfo {
  version: string
  built?: string
  arch?: string // Go 的 GOARCH：amd64、arm64
  channel?: string // 发布渠道：商店版为 store，由商店负责更新
}

export interface ServiceStatus {
  running: boolean
  ports: number[]
  error?: string // 当前配置没有加载成功的原因（例如端口被别的程序占用）
}

export interface Api {
  status(): Promise<ServiceStatus>
  version(): Promise<VersionInfo>

  listSites(): Promise<Site[]>
  saveSite(s: SiteInput): Promise<Site>
  setSiteEnabled(id: string, enabled: boolean): Promise<Site>
  deleteSite(id: string): Promise<void>

  listCerts(): Promise<Certificate[]>
  createCert(c: CertInput): Promise<Certificate>
  renewCert(id: string): Promise<Certificate>
  deleteCert(id: string): Promise<void>
  /** 导出证书和私钥（ZIP）。后端记日志。 */
  exportCert(id: string): Promise<Blob>
  setCertShare(id: string, share: boolean): Promise<Certificate>
  rootCAUrl(): string

  listClients(): Promise<ClientCert[]>
  /** years 为 0 表示永久。 */
  issueClient(name: string, years: number, sites: string[]): Promise<IssuedClient>
  setClientSites(id: string, sites: string[]): Promise<ClientCert>
  revokeClient(id: string): Promise<ClientCert>
  deleteClient(id: string): Promise<void>

  listProviders(): Promise<Provider[]>
  listCredentials(): Promise<Credential[]>
  saveCredential(c: CredentialInput): Promise<Credential>
  /** 只读探测；可以测还没保存的凭据。 */
  testCredential(c: CredentialInput): Promise<{ ok: boolean; message: string }>
  deleteCredential(id: string): Promise<void>

  getSettings(): Promise<Settings>
  saveSettings(s: Settings): Promise<Settings>

  logs(): Promise<LogEntry[]>
  clearLogs(): Promise<void>
}
