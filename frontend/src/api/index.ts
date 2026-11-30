import { httpApi } from './http'
import { mockApi } from './mock'
import type { Api } from './types'

// 本地开发（npm run dev）没有后端，.env.development 里设了 VITE_API=mock。
export const api: Api = import.meta.env.VITE_API === 'mock' ? mockApi : httpApi
export const isMock = api === mockApi

export * from './types'
