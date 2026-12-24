<div align="center">

<img src="images/panel-zh.png" alt="易开面板" width="820">

# 易开面板 · Yikai Panel

**Windows 上的本地 PHP 开发环境：装一次，双击就能跑多个网站。**

Nginx / Apache + PHP 8.4 / 8.5 / 8.6 + MySQL 5.7 / 8.0 + SQLite · 图形界面 · 中文 / English / 日本語

[官网](https://panel.yikai.cn) · [下载安装包](https://panel.yikai.cn) · [问题反馈](https://github.com/bluesailor/yikai-panel/issues)

当前版本 **0.9.6**（Go 原生桌面版）· 各版本改动见 [CHANGELOG](CHANGELOG.md)

</div>

---

## 这是什么

易开面板把「本地跑一个 PHP 网站」需要的整套东西收进一个 Windows 窗口：Web 服务器、多个 PHP 版本、
两套 MySQL、SQLite、数据库管理页面、HTTPS 本地证书、伪静态编辑、PHP 扩展勾选、局域网访问。
面向不熟悉服务器配置的人：不用命令行、不用 Docker、不用 WSL、不用自己配 Nginx 和 php.ini。

- **新建或导入项目**：可创建空白项目或登记已有目录。新项目默认 PHP 8.6 和 MySQL 8.0，也可禁用 PHP 运行纯 HTML。选中项目后，可通过「安装程序」部署 YikaiCMS 或 WordPress。
- **每个项目独立**：自己的域名、PHP 版本、数据库、HTTPS、伪静态规则，互不影响。
- **域名不用管 hosts**：名字不带后缀时默认补 `.localhost`（如 `demo.localhost`），浏览器直接解析到本机，不写 hosts、不弹管理员授权。
  需要 `.yikai` 这类域名时，勾选新建对话框里的“同步 hosts”，建完自动写入（Windows 会请求一次管理员授权）。
  注意 `.localhost` 只有浏览器认，命令行 curl 或 PHP 在 Windows 上解析不到这个域名。
- **检测更新**：YikaiCMS / WordPress 项目可一键查询官方最新版本，只显示结果，不改动站点文件。
- **桌面数据库客户端**：装有 HeidiSQL 便携版（`soft\heidisql`）时，点项目的“数据库”一行即可用它直接连上该项目的 MySQL 或 SQLite，连接信息自动填好。
- **下载 PostgreSQL**：在「工具 → 下载 PostgreSQL」打开 EDB 的 Windows 安装程序、ZIP 压缩包或安装指南页面。推荐使用安装程序，ZIP 版需手动初始化。PostgreSQL 由用户单独安装和管理。
- **端口自己会让路**：默认从 8081 / 8443 / 3308 这类开发端口起步，被占用时自动避开；
  需要生产式地址时可以把端口指定成 80 / 443 / 3306 并固定（被占用会直接告诉你占用者是谁）。
- **出问题能自查**：“工具 → 端口排查”列出每个端口现在被谁占着（进程名 + PID）并支持一键复制诊断信息；
  启动失败会指名端口占用者并附上服务日志。
- **文件传输**：按需开启 FTP、FTPS 或 SFTP，为项目配置独立目录、项目目录或自定义本地上传目录。
- **扫描目录快速导入**：已经在本机、从别处复制过来的站点目录，不用一个个接入——点“工具 → 扫描目录添加项目”，选个目录，面板列出里面的子目录让你勾选，一次登记成项目。
  名字带点的目录直接用目录名当域名（`demo.yikai`）；不带点的英文/数字/`-`/`_` 名字可以勾选“同时添加不带点的目录”自动补 `.localhost`（`yikaiflow` → `yikaiflow.localhost`），中文、空格、隐藏目录会跳过并逐条写明原因。登记只写面板配置：不复制文件、不覆盖目录里已有的 `index.php`。
- **三语界面**：中文 / English / 日本語，深浅主题、字号、编程字体都可调。

## 一键部署 YikaiCMS

在空白项目中选择「安装程序 → YikaiCMS」，面板会准备应用和数据库：

1. 从官方地址下载最新版 YikaiCMS（默认 `https://down.yikai.cn/soft/yikaicms/yikaicms-latest.zip`，可在 `config/panel.json` 的 `cmsPackageUrl` 改）并缓存到 `soft/cache`，同版本不重复下载；
2. 建目录、建数据库（MySQL 8.0 / 5.7 或 SQLite，可带项目专属数据库账号）；
3. 启动后调用 CMS 自带的安装接口写 `config/config.php`、建表并创建管理员；
4. 页面提示 `CMS 已安装 · 后台 admin / admin888`，直接点“打开后台”就能登录。

忘了后台密码、账号被锁或两步验证丢了：在项目上点右键 →“重置后台管理员”，一键恢复成安装时设置的账号密码（默认 admin / admin888）（启用账号、设为超级管理员、关闭它的两步验证、解除登录锁定；账号不存在时自动新建，其他管理员不动）。

后台账号可在 `panel.json` 里改（`cmsAdminUser` / `cmsAdminPassword`），关掉自动安装用 `autoInstallCms: false`。
下载失败时不再阻塞：会改写日志说明原因（含 HTTP 状态码），此时项目仍可在浏览器里用安装向导完成；本机已有缓存或随包模板时优先离线使用。

命令行同样支持：先用 `--create-site demo` 创建项目，再用 `--install-app demo --application yikaicms` 安装应用。

## 截图

| 主界面 | 深色主题 |
| --- | --- |
| ![主界面](images/panel-zh.png) | ![深色主题](images/panel-dark.png) |

| 端口排查（启动失败先看这里） |
| --- |
| ![端口排查](images/dialog-ports.png) |

## 安装

1. 到 [官网](https://panel.yikai.cn) 下载 `YikaiPanel-<版本>-setup-x64.exe`（完整离线环境）。
2. 运行安装程序。有 D 盘时默认安装到 `D:\yikai`，常规安装无需管理员权限。
3. 打开面板，新建或导入项目，启动所需的服务后打开网站。下载 YikaiCMS 或 WordPress 时需要联网。

**系统要求**：Windows 10 / 11 x64。正式版安装器要求 Windows 10 或 Windows Server 2016 及以上的系统版本。

## 0.9.4：Go 原生桌面版

从 0.9.4 起，面板本体是 **Go + 原生 Windows 桌面** 程序（入口 `cmd/yikai-panel`），不再需要 .NET、浏览器或 WebView。
沿用原有组件目录和 `panel.json`，项目管理、服务启停、PHP 进程池、配置编辑、HTTPS 等流程保持不变。

- 新安装自带官方 Windows x64 NTS 的 **PHP 8.4 / 8.5 / 8.6**，新项目默认 **8.6**；PHP 8.6 随组件带微软签名的 VC++ v14 x64 运行库，不升级系统运行库。
- **从 0.9.3 升级**：直接运行 0.9.4 安装包并选择原安装目录。安装程序会备份配置和数据库、短暂停止环境、切换到新面板并逐项核对；
  项目设置、网站文件、MySQL / SQLite 数据、证书和备份原地保留，项目正在使用的 PHP 8.0 / 8.2 / 8.5 不会被替换或升级。
  核对不通过时自动恢复到 0.9.3；原 `YikaiLocal.exe` 留在 `soft/panel` 供回退。详见 [0.9.4 升级与回退](docs/go-migration-0.9.4.md)。
- **卸载保留数据**：卸载只移除程序和随包组件，保留 `config`、`wwwroot`、`data`、`backups` 以及项目仍在使用的旧 PHP 分支。
- 与 0.9.3 的差异：不提供 PHPStudy 导入（“接入已有目录”和目录扫描登记保留）；新建项目只有“空白项目 / 导入项目”，
  YikaiCMS / WordPress 在项目内通过“安装程序”安装；安装向导不再询问默认网站信息；只有一个完整安装包，没有最简包；面板自更新尚未接入。
- **项目备份与恢复**：选中项目后点「备份此项目」，将网站目录、项目配置及数据库打成 ZIP。「工具 → 恢复为新项目」用新域名、目录、端口和数据库登记副本，恢复后先保持停用。可识别的 YikaiCMS / WordPress 数据库连接会在副本内重写。启动前检查应用的固定域名、外部服务和自定义连接，HTTPS 可在新项目中配置。
- 备份面向面板管理的 MySQL 5.7 / 8.0（InnoDB、无 SQL 定时事件）、SQLite（项目内的 **storage/database.sqlite**）和无数据库项目。备份 ZIP 可能包含网站配置里的密码，请存到网站目录之外。对同时写入网站文件和数据库的应用，备份前先暂停应用写入。

```powershell
# Go 1.26+，Windows x64；Windows PowerShell 5.1 或 PowerShell 7 均可
go test ./...
powershell -ExecutionPolicy Bypass -File preparation/go/build.ps1
# 组装完整目录（目标必须不存在；只复制组件，不复制已有站点、配置和数据库）
powershell -ExecutionPolicy Bypass -File preparation/go/assemble-bundle.ps1 -Destination ./artifacts/go/bundle
# 生成安装包 YikaiPanel-<版本>-setup-x64.exe、.sha256 和 artifact.json（只在本地，不上传）
powershell -ExecutionPolicy Bypass -File preparation/go/build-installer.ps1 -Bundle ./artifacts/go/bundle
```

版本号只在 `internal/version/version.go` 定义，构建脚本把它写入 EXE 的 Windows 版本资源和安装包，三者不一致时构建失败。
功能范围、验收命令和已知差异见 [Go 版说明](docs/go-rewrite.md)。

## 旧版 C# 源码（0.9.3，已停止构建和发布）

`src/*.cs` 是 0.9.3 及更早版本的面板源码，保留作为回退和迁移对照，不再参与 CI、安装包或发布流程。
下面的说明只用于需要重新编出 0.9.3 的情况。

需要 .NET 9 SDK（本项目在 9.0.317 上开发）：

```powershell
git clone https://github.com/bluesailor/yikai-panel.git
cd yikai-panel
dotnet publish src\YikaiPHP.csproj -c Release -r win-x64 --self-contained true `
  -p:PublishSingleFile=true -p:EnableCompressionInSingleFile=true -p:DebugType=None `
  -o <某个安装目录>\soft\panel
```

面板二进制是位置无关的：把它放在 `<根目录>\soft\panel\YikaiLocal.exe`，
它会用上两级目录作为根目录，其他目录按需创建：

```text
<根目录>\
├─ soft\panel\YikaiLocal.exe     面板本体（唯一必须的文件）
├─ soft\php\<版本>\              PHP 运行环境（把 php.ini 里的路径改成你的根目录）
├─ soft\mysql\<版本>\            MySQL 运行环境
├─ soft\nginx\  soft\apache\<版本>\  Web 服务器
├─ soft\db-manager\              数据库页面（首次启动时从 EXE 内嵌资源释放）
├─ config\  wwwroot\  data\  logs\  temp\  backups\
```

运行环境组件不随源码分发，按 `preparation/component-manifest.json` 记录的版本与来源自备。
自带测试与验收脚本（见下）可以只对着 `src/` 编出来的面板跑，用来核对改动。

## 代码结构

| 路径 | 内容 |
| --- | --- |
| `cmd/yikai-panel/`、`internal/` | Go 面板的入口、Windows 桌面界面、运行环境和迁移逻辑 |
| `src/` | 面板使用的 PHP 资源及历史 C# 源码 |
| `src/Assets/DatabaseTools/` | 数据库页面与迁移工具（PHP，编译进 EXE 后在首次启动时释放到 `soft/db-manager`） |
| `docs/` | 开发说明与配置格式；产品规格、发布流程等内部文档不在本仓库 |
| `design/` | 图标与品牌素材原图 |
| `preparation/` | 打包与验收脚本、组件清单、历次验证报告 |

面板的功能与变更记录见 [`CHANGELOG.md`](CHANGELOG.md)（原 README 的开发记录）。

## 验收脚本

项目里的每个功能都带可复跑的验证脚本（隔离根目录，不动本机开发环境），例如：

| 脚本 | 覆盖 |
| --- | --- |
| `preparation/release-0.7.0/acceptance.ps1` | 安装 / 启动 / 重复安装 / 卸载四段，67 项 |
| `preparation/port-settings/verify-ports.ps1` | 常用端口：被占用拒绝并指名占用者、指定端口生效、改库端口同步站点配置，29 项 |
| `preparation/port-qa/checks/`、`preparation/ui-project-badges/checks/` | 界面检查（三语 × 字号 × 十三个对话框的布局与裁切），765 项 |

```powershell
# 公开前检查：只扫描 Git 能看到、准备纳入仓库的文件
powershell -ExecutionPolicy Bypass -File preparation\github\check-publish.ps1
```

## 参与

- 问题与建议：GitHub Issues（带上“工具 → 端口排查”里复制的诊断信息和运行日志片段，通常一眼能定位）。
- 提交代码前请跑一遍受影响的验收脚本；界面改动请跑 `preparation/ui-project-badges/checks`。
- 邮件：support@yikay.com

## 授权

本仓库采用 [Apache License 2.0](LICENSE) 开源：允许使用、修改、再分发和商业使用，并提供明确的贡献者专利授权；分发时须遵守许可证中的保留声明、标注修改等条件。

- “易开面板 / Yikai Panel”名称、Logo 和应用图标不随代码许可授权。合理署名与描述性使用可以直接进行；第三方修改版应使用不同名称和图标，详见 [TRADEMARKS.md](TRADEMARKS.md)。
- 版权及署名信息见 [NOTICE](NOTICE)，第三方组件保留各自许可，详见 [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md)。
- **YikaiCMS 不包含在本仓库内**：它是独立产品，适用自己的许可协议（见
  [bluesailor/yikaicms](https://github.com/bluesailor/yikaicms)）；面板只是支持把它作为项目模板安装到本机。

---

## English

**Yikai Panel** is a local PHP development environment for Windows: one installer, one window, and you
can run multiple websites with Nginx or Apache, PHP 8.4 / 8.5 / 8.6, MySQL 5.7 / 8.0 and SQLite.

- Create a blank project or import an existing folder. Disable PHP for static HTML, or install YikaiCMS or WordPress from the project.
- Every project keeps its own domain, PHP version, database, HTTPS certificate and rewrite rules.
- Names without a suffix become `name.localhost`, which browsers resolve to this computer on their own: no hosts
  file and no admin prompt. For `.yikai`-style domains, keep “Sync hosts” checked and the entry is written after
  creation (one Windows admin prompt). `.localhost` works in browsers only; curl and PHP on Windows cannot resolve it.
- One-click update check for YikaiCMS / WordPress projects, and one-click HeidiSQL connection when the portable
  HeidiSQL is present in `soft\heidisql`.
- **Tools → Download PostgreSQL** opens EDB’s Windows installer, ZIP download or setup guide in your browser. You install and manage PostgreSQL separately.
- Development ports (8081 / 8443 / 3308) move out of the way automatically; you can pin standard ports
  (80 / 443 / 3306) instead, and the panel will tell you exactly which process holds a port if it is taken.
- A built-in port diagnostics window, LAN access for colleagues, SSL certificates from a local root CA,
  PHP extension toggles, and FTP, FTPS and SFTP with a configurable upload folder.
- UI in Chinese, English and Japanese; light and dark themes; adjustable font sizes.

Download the installer from <https://panel.yikai.cn> (Windows 10/11 x64, fully offline, no admin rights needed).
To build from source, use Go 1.26 or later and run `preparation/go/build.ps1`.

Open source under the [Apache License 2.0](LICENSE). The license permits use, modification,
redistribution, and commercial use, subject to its notice and attribution requirements. The “Yikai
Panel / 易开面板” names and logos are governed separately by the [trademark policy](TRADEMARKS.md).
Third-party components retain their own licenses; see [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md).
YikaiCMS is a separate product and is **not** part of this repository.

---

## 日本語

**Yikai Panel（易开面板）**は、Windows 向けのローカル PHP 開発環境です。1つのインストーラーと
1つの画面から、Nginx または Apache、PHP 8.4 / 8.5 / 8.6、MySQL 5.7 / 8.0、SQLite を使う
複数の Web サイトを実行できます。

- 空のプロジェクトを作成するか、既存のフォルダーを登録できます。PHP を無効にすると静的 HTML サイトになり、プロジェクトに YikaiCMS や WordPress をインストールすることもできます。
- プロジェクトごとにドメイン、PHP バージョン、データベース、HTTPS 証明書、リライトルールを個別に管理できます。
- 末尾なしの名前は `name.localhost` になり、ブラウザーが自動でこの PC に解決するため hosts も管理者権限も不要です。`.yikai` などのドメインは「hosts を同期」で作成後に登録します（管理者の確認が 1 回表示されます）。`.localhost` はブラウザー専用で、Windows 上の curl や PHP からは解決できません。
- YikaiCMS / WordPress の更新確認、`soft\heidisql` に HeidiSQL ポータブル版がある場合のワンクリック接続に対応しています。
- 「ツール → PostgreSQL をダウンロード」から、EDB の Windows インストーラー、ZIP 版、インストールガイドのページを開けます。PostgreSQL のインストールと管理は別途行ってください。
- 開発用ポート（8081 / 8443 / 3308）が使用中なら自動で空きポートを選びます。80 / 443 / 3306 に固定することもでき、競合時は使用中のプロセスを表示します。
- ポート診断、LAN 共有、ローカル認証局による SSL 証明書、PHP 拡張機能の切り替え、転送先を選べる FTP・FTPS・SFTP に対応しています。
- UI は中国語、英語、日本語に対応し、ライト／ダークテーマと文字サイズを変更できます。

インストーラーは [公式サイト](https://panel.yikai.cn/) からダウンロードできます（Windows 10 / 11 x64）。ソースからのビルドには Go 1.26 以降が必要です。

本プロジェクトは [Apache License 2.0](LICENSE) で公開されています。「Yikai Panel / 易开面板」の名称と
ロゴは [商標ポリシー](TRADEMARKS.md) の対象です。第三者コンポーネントのライセンスは
[THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md) を参照してください。YikaiCMS は別製品であり、
このリポジトリには含まれていません。
