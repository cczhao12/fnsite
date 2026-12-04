// 页面挂在统一网关的 /app/sitestation/ 下，一律用相对路径。
import type { Api } from './types'

async function req<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(`./api/${path}`, {
    method,
    headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
    credentials: 'same-origin',
  })
  if (!res.ok) throw await apiError(res)
  if (res.status === 204) return undefined as T
  return res.json()
}

async function apiError(res: Response): Promise<ApiError> {
  let msg = `${res.status} ${res.statusText}`
  let port = 0
  try {
    const j = await res.json()
    msg = j.error ?? msg
    port = j.port ?? 0
  } catch {
    /* 不是 JSON */
  }
  return new ApiError(msg, port)
}

/** port：保存时被别的程序占用的端口。 */
export class ApiError extends Error {
  constructor(
    msg: string,
    readonly port = 0,
  ) {
    super(msg)
  }
}

const enc = encodeURIComponent

export const httpApi: Api = {
  status: () => req('GET', 'status'),
  version: () => req('GET', 'version'),

  listSites: () => req('GET', 'sites'),
  saveSite: (s) => (s.id ? req('PUT', `sites/${enc(s.id)}`, s) : req('POST', 'sites', s)),
  setSiteEnabled: (id, enabled) => req('PUT', `sites/${enc(id)}/enabled`, { enabled }),
  deleteSite: (id) => req('DELETE', `sites/${enc(id)}`),

  listCerts: () => req('GET', 'certs'),
  createCert: (c) => req('POST', 'certs', c),
  renewCert: (id) => req('POST', `certs/${enc(id)}/renew`),
  deleteCert: (id) => req('DELETE', `certs/${enc(id)}`),
  setCertShare: (id, share) => req('PUT', `certs/${enc(id)}/share`, { share }),
  exportCert: async (id) => {
    const res = await fetch(`./api/certs/${enc(id)}/export`, { method: 'POST', credentials: 'same-origin' })
    if (!res.ok) throw await apiError(res)
    return res.blob()
  },
  rootCAUrl: () => './api/root-ca.crt',

  listClients: () => req('GET', 'clients'),
  issueClient: (name, years, sites) => req('POST', 'clients', { name, years, sites }),
  setClientSites: (id, sites) => req('PUT', `clients/${enc(id)}/sites`, { sites }),
  revokeClient: (id) => req('PUT', `clients/${enc(id)}/revoke`),
  deleteClient: (id) => req('DELETE', `clients/${enc(id)}`),

  listProviders: () => req('GET', 'providers'),
  listCredentials: () => req('GET', 'credentials'),
  saveCredential: (c) => (c.id ? req('PUT', `credentials/${enc(c.id)}`, c) : req('POST', 'credentials', c)),
  testCredential: (c) => req('POST', 'credentials/test', c),
  deleteCredential: (id) => req('DELETE', `credentials/${enc(id)}`),

  getSettings: () => req('GET', 'settings'),
  saveSettings: (s) => req('PUT', 'settings', s),

  logs: () => req('GET', 'logs'),
  clearLogs: () => req('DELETE', 'logs'),
}
