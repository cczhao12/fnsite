# 变更记录

格式参考 Keep a Changelog，版本号遵循语义化版本。

## [Unreleased]

### Added
- M0 方案设计（`docs/M0-方案设计.md`）：选型、架构、第 5 章取舍、验收映射。
- 上游溯源与继承边界（`docs/UPSTREAM.md`）。
- `internal/model`：状态结构 + 校验（host:port 唯一、证书绑定、CIDR、域名规则）。
- `internal/secret`：AES-256-GCM 凭据加密，AAD 绑定 ID，密文与主密钥分离。
- `internal/store`：原子写 + 20 版本快照 + 一键回滚，读坏文件自动退回最近快照。
- 单测：model / secret / store 全绿。

### Changed
- 从 Site Station 继承 fnOS 平台层、打包脚本与 CI，应用标识改为 `fnsite`。
