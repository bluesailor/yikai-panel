# 第三方组件说明 / Third-party notices

本仓库（易开面板源码）包含或引用下列第三方内容。安装包会另外分发 Adminer、PHP、MySQL、
Nginx、Apache HTTP Server 等运行组件；这些组件的上游源码或二进制通常不在本仓库内，
其许可证、来源和校验信息见安装包中的说明文件与 `preparation/component-manifest.json`。

## 本仓库内包含的第三方文件

### Inno Setup 简体中文语言文件

- 文件：`preparation/release-0.7.0/installer/ChineseSimplified.isl`
- 来源：Inno Setup 源码仓库（<https://github.com/jrsoftware/issrc>，`Files/Languages/ChineseSimplified.isl`）
- 许可：随 Inno Setup 分发（Inno Setup License）；仅用于编译安装器界面，未修改内容。

## 安装包分发、但不在本仓库内的组件

Release 里的安装包（`YikaiPanel-<版本>-setup-x64.exe`）会把这些组件装到用户机器上。
它们的许可证原文随组件一起安装（例如 `soft/mysql/8.0/LICENSE`、`soft/mysql/5.7/COPYING`、
`soft/apache/2.4.39/LICENSE`、`soft/apache/2.4.39/NOTICE`），来源与校验值记录在
`preparation/component-manifest.json`。

| 组件 | 版本 | 许可 |
| --- | --- | --- |
| Adminer | 6.1.0 | Apache License 2.0 或 GPL 2（二选一；本项目按 Apache License 2.0 使用） |
| PHP | 8.0.2 / 8.2.33 / 8.5.9 | PHP License 3.01 |
| PHP（Go 新包，官方 Windows x64 NTS） | 8.4.28 / 8.5.13 / 8.6.0 | PHP License 3.01（随各 PHP 目录的 LICENSE 分发） |
| Microsoft Visual C++ v14 x64 runtime（PHP 8.6 本地运行库） | 14.52.37029.0 | Microsoft Software License Terms，<https://aka.ms/VCRedistLicense>；微软官方再分发包提取，来源和 SHA-256 见 `preparation/go/vc-runtime.json` |
| MySQL Community Server | 5.7.26 / 8.0.12 | GPL v2 |
| Nginx | 1.30.4 | BSD 2-Clause |
| Apache HTTP Server（Apache Haus 构建） | 2.4.39 | Apache License 2.0 |
| HeidiSQL（便携版，桌面数据库客户端） | 12.21 | GPL v2（`soft/heidisql/gpl.txt`、`license.txt`；源码 <https://github.com/HeidiSQL/HeidiSQL>） |
| SFTPGo（官方开源 Windows x64 便携版） | 2.7.6 | AGPL-3.0-only 及附加条款（`soft/sftpgo/LICENSE.txt`、`NOTICE.txt`；对应源码 <https://github.com/drakkan/sftpgo/tree/v2.7.6>） |
| Visual C++ 运行库安装器 | 14.44.x | Microsoft 可再分发条款 |
| YikaiCMS 安装模板 | 1.20.0 | 《YikaiCMS 软件许可协议》（商业许可，非本仓库内容） |

Adminer 的未修改上游文件随安装包放在 `soft/db-manager/vendor/adminer.php`，来源为
<https://github.com/vrana/adminer/releases/download/v6.1.0/adminer-6.1.0.php>，SHA-256 为
`95bf24b510b41904446f720f4f1212c9e28b1d523f3df44259480d7a12ea181e`。
仓库里的 `src/Assets/DatabaseTools/adminer.php` 与 `src/db-manager/adminer.php` 是易开面板编写的
集成包装脚本，并不是该上游 Adminer 文件。

文件传输由 Nicola Murino 和贡献者开发的 SFTPGo 提供。易开面板独立运行未修改的官方
SFTPGo x64 可执行文件。安装包中的 `soft/sftpgo` 同时包含对应的上游源码归档、许可证
和通知。下载来源与校验值记录在 `preparation/go/sftpgo-component.json`。

## Go 桌面实现依赖

启动、停止、刷新与新建按钮使用 Lucide 1.78.0 官方 SVG（`internal/desktop/icons`）。
Lucide 的 ISC 许可与源自 Feather 的图标所适用的 MIT 许可见 `docs/licenses/go/lucide.txt`。
上游来源 <https://github.com/lucide-icons/lucide/tree/1.78.0/icons>。

Go EXE 使用以下依赖，确切版本与完整性信息见 `go.mod` / `go.sum`：

| 依赖 | 许可 | 上游 |
| --- | --- | --- |
| Walk | BSD 3-Clause，Copyright The Walk Authors | <https://github.com/lxn/walk> |
| lxn/win | BSD 3-Clause，Copyright The win Authors | <https://github.com/lxn/win> |
| golang.org/x/sys | BSD 3-Clause，Copyright The Go Authors | <https://go.googlesource.com/sys> |
| govaluate v3 | MIT，Copyright George Lester | <https://github.com/Knetic/govaluate> |
| oksvg、rasterx | BSD 3-Clause | <https://github.com/srwiley/oksvg>、<https://github.com/srwiley/rasterx> |
| golang.org/x/image、x/net、x/text | BSD 3-Clause，Copyright The Go Authors | <https://go.googlesource.com/image>、<https://go.googlesource.com/net>、<https://go.googlesource.com/text> |

构建时使用 `josephspurrier/goversioninfo`（MIT，<https://github.com/josephspurrier/goversioninfo>）生成 Windows 资源（manifest、图标、版本信息）；该编译工具不随面板 EXE 分发。
Go SDK/标准库使用其 BSD 3-Clause 许可。发布 Go 二进制时应同时保留这些依赖的完整许可文本；现有 PHP / 数据库 / Web 组件的许可义务继续适用。

## 品牌与商标

“易开面板 / Yikai Panel”“YikaiCMS”名称与图标属于 Yikai。Apache License 2.0 不授予这些
名称与标识的商标使用权；合理署名和第三方修改版的品牌规则见 `TRADEMARKS.md`。
