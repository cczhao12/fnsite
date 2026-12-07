<div align="center">

<img src="fpk/ICON_256.PNG" width="112" alt="站点管理">

# 站点管理 · Site Station

给 fnOS 用的证书和站点管理：DNS 验证申请泛域名证书，反向代理，静态目录。<br>
从 fnOS 桌面直接打开，不单独登录，不用 Docker。

[![版本](https://img.shields.io/github/v/release/mrxxaxx/sitestation?include_prereleases&label=%E7%89%88%E6%9C%AC&color=1677ff)](https://github.com/mrxxaxx/sitestation/releases)
[![许可证](https://img.shields.io/github/license/mrxxaxx/sitestation?label=%E8%AE%B8%E5%8F%AF%E8%AF%81&color=1677ff)](LICENSE)
![平台](https://img.shields.io/badge/fnOS-x86%20%7C%20arm%20%C2%B7%201.2.0401%2B-1677ff)
[![基于 Caddy](https://img.shields.io/badge/%E5%9F%BA%E4%BA%8E-Caddy-1677ff)](https://caddyserver.com/)

[下载](https://github.com/mrxxaxx/sitestation/releases) · [快速开始](#-快速开始) · [常见问题](#-常见问题) · [问题反馈](https://github.com/mrxxaxx/sitestation/issues)

</div>

![概览（左亮色、右暗色，跟随 fnOS 主题）](screenshots/home-split.png)

<table>
<tr>
<td width="33%" valign="top">

**泛域名证书**<br>
DNS 验证向 Let's Encrypt 申请，自动续期；支持阿里云、腾讯云、Cloudflare。

</td>
<td width="33%" valign="top">

**反向代理**<br>
把域名转发到 NAS 或局域网里的服务，证书按域名自动匹配。

</td>
<td width="33%" valign="top">

**静态目录**<br>
把 NAS 上的一个目录作为网站提供，适合下载站、软件源。

</td>
</tr>
</table>

## 💭 为什么做

想给 NAS 上的服务配上泛域名证书和反向代理时，现有的办法都不太顺手：fnOS 自带的证书管理申请不了泛域名；通用的反代工具要另外记一套账号密码，或者要先装 Docker；一些第三方应用要以 root 运行、修改系统证书，或者谁都能绕过登录直接管理它。用到最后，NAS 上往往同时开着好几个工具，哪个端口归谁管都记不清。

站点管理想做成像系统自带的那样：从 fnOS 桌面直接打开，不单独登录，证书、反向代理、静态目录都在一个地方。

## ✨ 能做什么

### 证书

- **申请（ACME）**：通过 DNS 验证向 Let's Encrypt 申请证书，支持泛域名（`*.example.com`），到期前自动续期。
- **DNS 服务商**：阿里云、腾讯云（DNSPod）、Cloudflare。DNS 凭据单独保存，一份凭据可以给多张证书用，保存时会测试连接。
- **导入**：上传 PEM 格式的证书链和私钥，到期前提醒。
- **自签**：给内网域名或 IP 用，由本机 CA 签发，可以下载根证书导入设备。
- **导出**：证书和私钥打包下载，需要确认，并记录在日志里。
- **客户端证书（mTLS）**：签发装在设备上的客户端证书（`.p12`，带导入密码；私钥不保存，只能在签发时下载一次），有效期 1 年到永久，可以吊销。
- **在文件管理里提供**：勾选后，证书和私钥写到 fnOS 文件管理的“应用文件 › sitestation › certs”下（`fullchain.pem`、`privkey.pem`，每个域名一个文件夹），签发和续期后自动更新，其他程序或 Docker 容器可以直接读取。

### 站点

- **反向代理**：把 `域名:端口` 转发到 NAS 或局域网里的 HTTP / HTTPS 服务。
- **静态目录**：把 NAS 上的一个目录作为网站提供（只读），可以显示目录列表，适合下载站、yum / apt 源。目录通过 fnOS 的目录选择器授权，站点删除后自动撤销授权。
- **HTTPS**：证书默认按域名自动匹配，也可以指定一张；可以打开 HTTP 跳转、HSTS 和 mTLS（只允许装了有效客户端证书的设备访问）。
- **端口**：每个站点自己选端口，80 / 443 也可以用；端口被别的程序占用时直接标出来。

### 和 fnOS 的集成

- 原生 `.fpk` 应用，界面嵌在 fnOS 窗口里，通过 fnOS 统一网关访问，不额外开管理端口。
- 没有自己的账号密码：谁能使用由 fnOS 的“应用访问权限”决定，默认只有管理员。
- 常驻进程不以 root 运行，只保留监听 80 / 443 所需的权限。
- 首页显示服务状态和需要处理的事项，日志页记录操作和证书事件。
- 手动安装的版本打开界面时检查新版本，有更新时在“关于”旁提示；商店安装的版本由应用中心负责更新。

## 🚫 不能做什么

- **DDNS**：fnOS 自带，用 fnOS 的 DDNS 更新域名解析，本应用负责证书和转发。
- **写入 fnOS 的证书管理**：不读写 fnOS 的证书管理（那是系统的私有文件）。想让 fnOS 界面用上这里的证书，就给它建一个反向代理站点（例如 `nas.example.com` 转到 `https://127.0.0.1:5667`）。其他程序需要证书文件时，用上面的“在文件管理里提供”。
- **HTTP 验证（HTTP-01）**：申请不了泛域名证书，还需要公网能访问 80 端口，只支持 DNS 验证。
- **其他签发机构**：只支持 Let's Encrypt。
- **PHP 等动态程序**：用它们各自的 Docker 镜像运行，再由这里转发过去。
- **TCP / UDP 转发、按路径转发、负载均衡、访问控制**。
- **UPnP、内网穿透、打开外部访问**。
- **同步目录内容**：例如定时同步官方 yum 源。这里只负责提供目录。

## 🖼️ 截图

<table>
<tr>
<td width="50%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/desktop/home.png">
  <img alt="概览" src="screenshots/desktop/home-light.png">
</picture>

</td>
<td width="50%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/desktop/sites.png">
  <img alt="站点" src="screenshots/desktop/sites-light.png">
</picture>

</td>
</tr>
<tr>
<td width="50%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/desktop/certs.png">
  <img alt="证书" src="screenshots/desktop/certs-light.png">
</picture>

</td>
<td width="50%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/desktop/logs.png">
  <img alt="日志" src="screenshots/desktop/logs-light.png">
</picture>

</td>
</tr>
<tr>
<td width="50%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/desktop/settings.png">
  <img alt="设置" src="screenshots/desktop/settings-light.png">
</picture>

</td>
<td width="50%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/desktop/clients.png">
  <img alt="客户端证书" src="screenshots/desktop/clients-light.png">
</picture>

</td>
</tr>
</table>

<details>
<summary>📱 手机上（fnOS App 或手机浏览器）自动换成手机布局，点击展开截图</summary>

<table>
<tr>
<td width="33%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/phone/home.png">
  <img alt="手机 · 概览" src="screenshots/phone/home-light.png">
</picture>

</td>
<td width="33%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/phone/sites.png">
  <img alt="手机 · 站点" src="screenshots/phone/sites-light.png">
</picture>

</td>
<td width="33%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/phone/certs.png">
  <img alt="手机 · 证书" src="screenshots/phone/certs-light.png">
</picture>

</td>
</tr>
<tr>
<td width="33%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/phone/logs.png">
  <img alt="手机 · 日志" src="screenshots/phone/logs-light.png">
</picture>

</td>
<td width="33%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/phone/settings.png">
  <img alt="手机 · 设置" src="screenshots/phone/settings-light.png">
</picture>

</td>
<td width="33%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/phone/clients.png">
  <img alt="手机 · 客户端证书" src="screenshots/phone/clients-light.png">
</picture>

</td>
</tr>
</table>

</details>

<details>
<summary>📱 平板在 fnOS App 里同样用手机布局，点击展开截图（iPad 横屏）</summary>

<table>
<tr>
<td width="50%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/pad/home.png">
  <img alt="平板 · 概览" src="screenshots/pad/home-light.png">
</picture>

</td>
<td width="50%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/pad/sites.png">
  <img alt="平板 · 站点" src="screenshots/pad/sites-light.png">
</picture>

</td>
</tr>
<tr>
<td width="50%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/pad/certs.png">
  <img alt="平板 · 证书" src="screenshots/pad/certs-light.png">
</picture>

</td>
<td width="50%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/pad/clients.png">
  <img alt="平板 · 客户端证书" src="screenshots/pad/clients-light.png">
</picture>

</td>
</tr>
<tr>
<td width="50%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/pad/logs.png">
  <img alt="平板 · 日志" src="screenshots/pad/logs-light.png">
</picture>

</td>
<td width="50%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/pad/settings.png">
  <img alt="平板 · 设置" src="screenshots/pad/settings-light.png">
</picture>

</td>
</tr>
</table>

</details>

## 📦 安装和升级

**从应用商店安装**：在 fnOS 应用中心搜索“站点管理”，安装和升级都在应用中心完成。

**手动安装**：

1. 从 [Releases](https://github.com/mrxxaxx/sitestation/releases) 下载对应架构的安装包：x86 设备用 `sitestation_<版本>_x86.fpk`，arm 设备用 `sitestation_<版本>_arm.fpk`。
2. 在 fnOS 应用中心选择“手动安装”，上传这个文件。

升级也是同样的步骤，站点、证书和凭据都会保留。

**关于手动安装时的“未经验证”提示**：Releases 里的安装包没有签名，手动安装时应用中心会提示“未经验证应用”，需要你同意后才会安装；商店里的版本经过飞牛审核。应用不收集任何数据，联网只有这几处：申请和续期证书时访问 Let's Encrypt 和你配置的 DNS 服务商；检查 DNS 验证记录时查询公网 DNS；手动安装的版本打开界面时由浏览器查询本项目的 GitHub Release 检查更新。代码完全开源，安装前请自行评估风险。

arm 版本没有在 fnOS 真机上测试过，只确认了程序能在 arm 上启动，遇到问题欢迎反馈。最低 fnOS 版本 1.2.0401（x86 已实测 1.2.1011、1.2.1102）。

## 🚀 快速开始

以把 `git.example.com` 转到 NAS 上 `3000` 端口的服务为例：

**1. 解析域名**

在 DNS 服务商那里把 `*.example.com` 解析到 NAS（内网 IP，或者用 fnOS 的 DDNS 更新公网 IP）。

**2. 添加 DNS 凭据**

证书 → DNS 凭据 → 新增，选服务商、填 API 密钥。保存时会测试连接。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/desktop/cred-dialog.png">
  <img alt="新建 DNS 凭据" src="screenshots/desktop/cred-dialog-light.png" width="720">
</picture>

**3. 申请证书**

证书 → 新增 → 申请免费证书，用“泛域名模板”填入 `*.example.com` 和 `example.com`，选择刚才的凭据。通常 1～3 分钟签发完成。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/desktop/cert-dialog.png">
  <img alt="申请证书" src="screenshots/desktop/cert-dialog-light.png" width="720">
</picture>

**4. 新建站点**

站点 → 新增站点，地址选 HTTPS、填 `git.example.com`，后端填 `127.0.0.1:3000`。证书会按域名自动匹配。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="screenshots/desktop/site-dialog.png">
  <img alt="新建站点" src="screenshots/desktop/site-dialog-light.png" width="720">
</picture>

之后再加站点只需要第 4 步，泛域名证书会自动续期。

## 💾 数据与备份

所有数据在应用的数据目录 `/vol<n>/@appdata/sitestation`（`<n>` 是安装时选的存储空间）：

| 路径 | 内容 |
| --- | --- |
| `state.json`、`state.json.bak` | 站点、证书、设置（`.bak` 是上一次修改前的版本） |
| `secrets/` | DNS 凭据的密钥、导入证书的私钥 |
| `caddy/` | 申请到的证书和私钥、本机 CA |
| `events.jsonl`、`info.log` | 操作记录和运行日志 |

升级时这些都会保留。卸载时可以选择保留或删除：保留的话，重新安装后站点、证书和凭据都还在。想备份就备份整个目录；`secrets/` 和 `caddy/` 里有密钥和私钥，备份文件请妥善保管。

## ❓ 常见问题

**证书签发失败？**
在证书列表里展开那张证书可以看到错误原因，日志页也有完整记录。常见原因是 DNS 凭据的权限不够（先在凭据里重新测试连接），或者验证记录迟迟没有在公网生效（可以在“设置 → DNS 检查服务器”里换一组公网 DNS）。处理好后点“立即重试”。

**站点显示“端口 xxx 被占用”？**
这个端口被别的程序占着，例如其他反向代理或 Docker 容器。停掉那个程序，或者给站点换一个端口。

**站点显示“目录无读权限”？**
静态目录需要通过目录选择器授权给应用。编辑站点，重新选择一次目录即可。

**自签证书浏览器提示不安全？**
在证书页点“下载根证书”，导入到要访问的设备并设为信任。本应用不会把根证书装进 NAS 的系统信任库。

**使用“应用文件”里证书的程序，证书更新后没有生效？**
有的程序只在启动时读一次证书，文件更新后要重启才会用上新证书。证书在到期前 30 天就会续期，这期间旧证书仍然有效，重启一下即可。想自动重启，可以用 Portainer 的 Webhook，或者用计划任务、监测文件变化的工具在 `fullchain.pem` 变化后重启对应的容器。

**内网能访问，外网不行？**
本应用只负责证书和转发，不负责打开外部访问。需要在路由器上把对应端口转发到 NAS，或者使用内网穿透。

## 🔧 构建

需要 Go、Node.js 和 Linux 版 [fnpack](https://developer.fnnas.com/docs/cli/fnpack/)（具体版本见 `.github/workflows/release.yml`）。

```bash
scripts/build.sh all 0.0.1          # 构建前端、程序，并打包到 build/
```

- `fpk/` 是安装包模板（manifest、启停脚本、图标等）。
- fnpack 1.3.3 的 Windows 版打包会失败（`sync ... Access is denied`），在 Windows 上请用 WSL 运行 Linux 版。
- 设置 `FNPACK_KEY`、`FNPACK_CERT`（开发者私钥和证书文件）时签名，否则生成未签名的包。

发布：推 `v<x>.<y>.<z>` 格式的 tag，GitHub Actions 构建 x86 和 arm 的 `.fpk` 并发布到 Release，更新日志由 `scripts/release-notes.sh` 根据提交记录生成。

## 🤝 二次开发

本项目以 Apache-2.0 开源，欢迎在它的基础上修改和再发布。如果你的作品用到了 Site Station，希望能在界面上（比如“关于”页）提一句，并附上项目地址 <https://github.com/mrxxaxx/sitestation>。这只是一个小小的请求，不是许可条件。

## ☕ 赞赏

如果它帮你省下了一些折腾的时间，欢迎请作者喝杯咖啡。用微信扫码赞赏，金额随意；赞赏时留言写上“Site Station”，你的名字会出现在感谢墙上。赞赏不会解锁任何功能，所有功能本来就都是你的。

<img src="frontend/src/assets/sponsor/wechat.png" alt="微信赞赏码" width="200">

## 🔒 安全问题

发现安全漏洞请不要公开提 Issue，见 [SECURITY.md](SECURITY.md)。

## 📄 许可证

Apache-2.0，见 [LICENSE](LICENSE) 和 [NOTICE](NOTICE)。
