// 极简 API 客户端：所有请求走相对路径 api/v1/...（应用被网关挂在 /app/fnsite/ 下）
export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

async function request<T = any>(path: string, init: RequestInit = {}): Promise<T> {
  const res = await fetch('api/v1' + path, {
    ...init,
    headers: { 'Content-Type': 'application/json', ...(init.headers || {}) },
  })
  if (res.status === 204) return undefined as T
  const text = await res.text()
  let body: any = null
  try {
    body = text ? JSON.parse(text) : null
  } catch {
    body = { error: text }
  }
  if (!res.ok) {
    throw new ApiError(res.status, body?.error || `请求失败（HTTP ${res.status}）`)
  }
  return body as T
}

export const api = {
  ping: () => request('/ping'),
  overview: () => request('/overview'),
  state: () => request('/state'),
  providers: () => request('/providers'),

  sites: () => request('/sites'),
  createSite: (site: any) => request('/sites', { method: 'POST', body: JSON.stringify(site) }),
  updateSite: (id: string, site: any) => request(`/sites/${id}`, { method: 'PUT', body: JSON.stringify(site) }),
  deleteSite: (id: string) => request(`/sites/${id}`, { method: 'DELETE' }),
  toggleSite: (id: string, enabled: boolean) =>
    request(`/sites/${id}/toggle`, { method: 'POST', body: JSON.stringify({ enabled }) }),
  probeSite: (id: string) => request(`/sites/${id}/probe`, { method: 'POST' }),

  credentials: () => request('/credentials'),
  createCredential: (body: any) => request('/credentials', { method: 'POST', body: JSON.stringify(body) }),
  updateCredential: (id: string, body: any) =>
    request(`/credentials/${id}`, { method: 'PUT', body: JSON.stringify(body) }),
  deleteCredential: (id: string) => request(`/credentials/${id}`, { method: 'DELETE' }),
  testCredential: (id: string, domain?: string) =>
    request(`/credentials/${id}/test`, { method: 'POST', body: JSON.stringify({ domain: domain || '' }) }),

  certificates: () => request('/certificates'),
  issueCert: (body: any) => request('/certificates', { method: 'POST', body: JSON.stringify(body) }),
  importCert: (body: any) => request('/certificates/import', { method: 'POST', body: JSON.stringify(body) }),
  selfSign: (body: any) => request('/certificates/selfsigned', { method: 'POST', body: JSON.stringify(body) }),
  retryCert: (id: string) => request(`/certificates/${id}/retry`, { method: 'POST' }),
  deleteCert: (id: string) => request(`/certificates/${id}`, { method: 'DELETE' }),

  snapshots: () => request('/snapshots'),
  restoreSnapshot: (id: string) => request(`/snapshots/${id}/restore`, { method: 'POST' }),

  accessLog: (params: Record<string, string>) => {
    const q = new URLSearchParams(params).toString()
    return request(`/logs/access${q ? '?' + q : ''}`)
  },
  eventLog: (limit = 200) => request(`/logs/events?limit=${limit}`),
  clearLogs: (kind: 'access' | 'events' | 'all') =>
    request('/logs/clear', { method: 'POST', body: JSON.stringify({ kind }) }),

  saveSettings: (s: any) => request('/settings', { method: 'PUT', body: JSON.stringify(s) }),
  agentState: () => request('/agent'),
  rotateAgentToken: () => request('/agent/rotate', { method: 'POST' }),
  clientConfig: (nasIP: string) => request(`/clientconfig?nas_ip=${encodeURIComponent(nasIP)}`),
}

// 证书导出要带二次确认参数，走下载而不是 fetch
export function certExportURL(id: string, confirm: string) {
  return `api/v1/certificates/${id}/export?confirm=${encodeURIComponent(confirm)}`
}

export const selfCAURL = 'api/v1/selfca.pem'
