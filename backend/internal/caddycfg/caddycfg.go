// Package caddycfg 把 fnSite 的 state 翻译成 Caddy 的 JSON 配置。
//
// 这一层是纯函数：输入 model.State，输出 []byte（Caddy config），不碰磁盘、不碰网络，
// 因此可以完整单测——Caddy 配置写错在生产上表现为“站点全挂”，必须靠单测兜住。
package caddycfg

// EventHandlerName 是注册到 Caddy events 的证书事件处理器名，
// 与 engine 里的模块 ID 必须一致（events.handlers.<name>）。
const EventHandlerName = "fnsite_cert_events"
