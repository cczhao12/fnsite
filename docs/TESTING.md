# 怎么测这个成品

分三层，从「不装也能看」到「装上验证验收」。**建议按 A → C 顺序走**，每层都有明确的失败信号。

---

## A. 不装应用，先在 NAS 上裸跑二进制（最快，5 分钟）

用途：验证 UI、证书签发、反代是否能在**你的真实网络**里工作，而不用碰 .fpk 安装机制。

```bash
# 1) 从 GitHub Actions 的 package 产物里取 fnsite-linux-amd64（或自行 scp build/bin 里的二进制）
scp fnsite-linux-amd64 nas:/tmp/fnsite
ssh nas
chmod +x /tmp/fnsite

# 2) 起控制面（监听本机 18787，只用于这次测试）
mkdir -p /vol1/@appdata/fnsite-dev
/tmp/fnsite admin --data /vol1/@appdata/fnsite-dev --addr 0.0.0.0:18787
```

浏览器打开 `http://192.168.6.4:18787` → 应该看到「概览」页。

> 这一层不含数据面（core），所以**站点不会真的生效**；这里是验证「凭据 → 证书」这条链。
> 想连数据面一起验，见下面 C 的完整跑法。

**失败信号**：
- 页面白屏 → 检查是否取到了带前端资源的二进制（`fnsite version` 正常但 `/` 404 说明 dist 没打进去）
- 点「测试」凭据报 `写入测试记录失败` → Token 没有 DNS 写权限

---

## B. 装 .fpk（验证安装、权限、网关集成）

```bash
# 从 Actions → 最新一次 package 运行 → Artifacts → fpk 下载
# 得到 fnsite_0.1.N_x86.fpk，传到 NAS 后：
# 飞牛桌面 → 应用中心 → 手动安装 → 选择该文件
```

装完桌面出现「HTTPS 网关」图标，点开应直接进 UI（不需要登录，用 fnOS 登录态）。

**这一步要重点看三件事**（也是委托书验收 1、2）：

```bash
# 1) 进程是不是非 root（应为专用应用用户，不是 root）
ps -o uid,user,cmd -C fnsite

# 2) 443 是否被我们监听（若 443 已被别的服务占用，UI 建站时会明确提示占用者）
ss -ltnp | grep -E ':443\b'

# 3) 管理 socket 是否只允许网关（root）连接
ls -l /vol1/@appcenter/fnsite/app.sock     # 应为 srw-rw-rw-，但只接受 uid=0 的对端
```

**失败信号**：
- 应用中心装不上 → 大概率是**未签名包被拒**（见 §D）
- 图标点开 502/空白 → 看 `/vol1/@appdata/fnsite/logs/` 与 `TRIM_TEMP_LOGFILE` 里的启动错误
- 启动脚本报「系统缺少 setpriv」→ 该机型不支持降权（本方案不退回 root），需要告诉我

---

## C. 完整功能验证（真域名 + 真实站点）

在 UI 里走三步：

1. **证书 → 新增凭据**：Cloudflare Token（Zone:DNS:Edit），测试用域名填 `cczhao12.cc.cd`
2. **证书 → 申请**：域名填两行
   ```
   cczhao12.cc.cd
   *.cczhao12.cc.cd
   ```
   等 30–60 秒，卡片应变为「有效」，且「实际 SAN」一行同时包含两者（这条是重点，settstation 在这里会缺裸域）
3. **站点 → 新建**：`vv.cczhao12.cc.cd:443 → http://127.0.0.1:8000`

然后用 NAS 自己验（注意：**NAS 上自测内网域名必须指定 192.168.6.4 或 --resolve**，委托书 3.5-3 的坑）：

```bash
curl -sv --resolve vv.cczhao12.cc.cd:443:192.168.6.4 https://vv.cczhao12.cc.cd/alive
# 期望：200 + 证书 CN/SAN 匹配 + 无 TLS 告警
```

**失败信号**：
- `502` → 先看是不是走了代理（`--noproxy '*'`），再看「站点 → 测上游」
- 证书不匹配 → 看证书卡片「实际 SAN」是否真的包含该域名
- 浏览器告警 → 若用自签证书，需先装根证书（证书页有下载）

最后在真实客户端上验（委托书验收 6，只能你做）：Bitwarden 扩展/App 同步、`/admin` 登录、无证书告警。

---

## D. 已知限制（会影响安装成功率的那条）

**未签名包可能被应用中心拒绝。** GitHub 构建的包是 `fnpack --nosign`，仅供测试。
要让包可被接受，需要在 [developer.fnnas.com](https://developer.fnnas.com) 申请开发者证书，然后在仓库 Secrets 里设：

| Secret | 内容 |
|---|---|
| `FNPACK_KEY` | 开发者私钥 |
| `FNPACK_CERT` | 开发者证书 |

设好后，`package.yml` 与 `release.yml` 会自动改为签名打包（工作流里已写好分支）。

---

## E. 我已经验证过 / 需要你验证的

| 验收项（委托书第 8 章） | 我这边 | 你这边 |
|---|---|---|
| 1 安装/升级/卸载 | ✗ 无 fnOS 环境 | 装 .fpk、升级后看数据是否保留 |
| 2 权限（非 root / socket / 无独立管理端口） | 部分（代码路径 + 本地跑通） | `ps`/`ss` 两条命令确认 |
| 3 证书（≤5 分钟、SAN 含裸域+通配符、续期、导入、自签、导出审计） | ✅ 真实签发 27–33s，SAN 含两者，签发后域名 0 残留 | 用你的 Token 再签一次 |
| 4 站点（反代、WS、body、端口占用、跳转、HSTS） | ✅ 本地 e2e 全绿（TLS 反代 / HSTS / 日志 / 回滚） | 真实 Bitwarden 场景 |
| 5 日志与快照回滚 | ✅ 本地 e2e（快照回滚后站点仍可访问） | 看一眼 UI |
| 6 真实场景回归 | ✗ 需要你的客户端 | 必做 |
| 7 CI 自动构建 | ✅ ci / package / release 三个工作流 | 看 Actions 是否变绿 |
