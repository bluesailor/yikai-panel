# Go 原生桌面版（0.9.4 起的产品）

## 范围

Go 版是独立的 Windows x64 程序，使用 Walk / Win32 原生桌面控件。运行时不调用 C# 或 .NET，也不启动管理用 HTTP 服务、浏览器或 WebView。
PHP、Nginx、Apache 和 MySQL 继续作为独立组件运行；数据库管理页面和少量配置处理脚本继续使用 PHP。

本次按用户确认的范围移除 **PHPStudy 导入**：没有导入菜单、扫描/迁移命令、Go 迁移逻辑或打包的 PHPStudy 迁移脚本。
已有目录接入只登记配置；目录扫描不会复制文件、导入数据库或覆盖站点文件。原 `src/*.cs` 是已停止构建和发布的 0.9.3 源码，只作回退与迁移对照，其功能说明不代表 Go 版范围。

## 代码

| 路径 | 职责 |
| --- | --- |
| `cmd/yikai-panel` | GUI / CLI 入口、Windows manifest |
| `internal/desktop` | 原生窗口、项目列表、搜索星标、管理对话框、托盘 |
| `internal/settings` | schema 2 配置、默认值、验证、未知字段保留、原子保存 |
| `internal/engine` | 组件启停、PHP 池、站点、Web 配置、SSL、数据库管理 |
| `internal/platform` | 进程身份、监听端口归属、Windows 锁、MySQL 正常关闭事件 |
| `src/resources.go` | 复用现有数据库页面资源；明确排除迁移工具 |
| `src/go-assets/db-config-parser.php` | 仅供 MySQL 端口/密码同步的文本解析，不执行站点 PHP |
| `preparation/go` | 构建与隔离验收脚本 |

## 构建与运行

需要 Windows x64、Go 1.26+；依赖版本固定在 `go.mod` 和 `go.sum`。

```powershell
go test -count=1 ./...
go vet ./...
powershell -ExecutionPolicy Bypass -File preparation/go/build.ps1
# 验收脚本和终端调试可使用 Console 版本
powershell -ExecutionPolicy Bypass -File preparation/go/build.ps1 -Console
```

构建脚本生成带 Common Controls v6、DPI manifest、图标和 **Windows 版本资源** 的单文件 EXE。版本号只来自 `internal/version/version.go`。脚本核对 manifest 与生成 EXE 的文件版本，不一致即失败。资源编译器固定为 `github.com/josephspurrier/goversioninfo@v1.4.1`，只在构建时使用。
生成文件位于 `artifacts/go/YikaiPanel-Go.exe`。不要把缺少 manifest 的裸 `go build` 当成桌面发布构建。

标准部署位置仍为 `<根目录>/soft/panel/YikaiPanel-Go.exe`。组件按现有 `soft/php`、`soft/nginx`、`soft/apache`、`soft/mysql` 布局提供；Adminer 上游文件仍须随组件放在 `soft/db-manager/vendor/adminer.php`，不写进源码仓库。
Go 自带 PHP 调整为最新三个稳定分支：8.4、8.5、8.6；新项目默认 8.6，数据库工具优先 8.4。“三个”是本项目的打包选择，不是官方支持分支数量。已保存的默认版本与项目 PHP 版本不会因新增分支被强制升级。
版本、官方来源和 SHA-256 固定于 `preparation/go/php-components.json`（2026-11-20：8.4.28 / 8.5.13 / 8.6.0）。Nginx 与 Apache 都走 FastCGI，因此使用 x64 NTS。执行 `prepare-php.ps1 -Root <隔离目录>` 可验证并准备三个组件；不会删除旧版本。旧配置的 8.0 / 8.2 / 8.3 仍可在已经安装这些组件的环境里运行，但不放进新包。
`assemble-bundle.ps1` 只向新目标组装 Go EXE、官方 PHP 和选定组件，不复制原环境的配置、站点或 MySQL 数据。PHP 8.6 使用 VS18 构建，要求 VC++ v14.51 或更新运行库；`prepare-vc-runtime.ps1` 从微软官方包提取 x64 运行库 14.52.37029.0，并验证包与 DLL 的 SHA-256 和微软数字签名，在 PHP 8.6 目录内部署，不运行安装器或升级系统运行库。来源及许可链接随组件的 `VC-RUNTIME-MANIFEST.json`、`VC-RUNTIME-NOTICE.txt` 分发；PHP 8.4 / 8.5 仍使用系统现有 VC++ v14 x64 运行库。

`build-installer.ps1 -Bundle <新组装目录>` 用 Inno Setup 6 生成正式安装包 `YikaiPanel-<版本>-setup-x64.exe`。它沿用 0.9.3 的 AppId，因此在原安装目录上就是升级：已存在的组件（Nginx、Apache、MySQL、PHP 8.0/8.2/8.3 及已有的 8.5）不覆盖，只补缺少的组件；新装的 PHP 配置中的便携根目录标记改为实际安装路径。发现已有安装时，安装器先用包内 EXE 执行 `--migrate-legacy --phase prepare`（备份、停止、确认无文件占用），铺完文件后执行 `--phase finish`（启动并核对，失败自动回退），过程写入 `logs/panel-migration.log`。卸载先执行 `--shutdown` 正常停止环境，保留 `config`、`wwwroot`、`data`、`backups` 和非随包的旧 PHP 分支；交互卸载可选择全部删除，静默卸载一律保留。升级与回退细节见 [go-migration-0.9.4.md](go-migration-0.9.4.md)。
安装包输出目录同时生成 `.sha256` 和 `artifact.json`（`runtime=go`、版本、大小、安装包与面板 EXE 的 SHA-256、三个 PHP 的实际版本、`published=false`），用于发布前核对。脚本不上传、不写入 `D:/yikai/packages`；发布仍需按 OSS 流程单独授权执行。`-Fast` 只用于验收迭代。
后续可把这些原始组件包放 OSS：清单已预留 `mirrorBaseUrl` 和按组件/分支/版本固定的 `objectKey`，也可向 `prepare-php.ps1` 传 `-MirrorBaseUrl`。切换镜像只改变下载位置，仍核对官方 SHA-256。当前未上传 OSS，准备脚本默认从官方地址下载；面板内按需下载组件的产品入口、OSS 发布清单与发布流程仍属后续工作。
所有常用命令见 `YikaiPanel-Go.exe --help`。

新 EXE 放在别处时，显式指定 `--root`；`--no-autostart` 仅影响本次启动。预览环境与实际开发环境分开，原版无需卸载或替换。

## 行为与兼容

- 沿用 camelCase 的 `panel.json`、schema 2、项目字段和进程记录。未知 JSON 字段保留；诊断命令不改写配置。更高 schema 明确拒绝，避免无意降级。
- 修改操作与 C# 版使用同一个 `temp/panel-operation.lock`，持锁后重新读取配置。进程接管同时核对 PID、创建时间和 EXE 路径，只接管当前根目录内的组件。
- 同一根目录使用与 C# 版相同的单实例互斥量和显示事件；再次启动会唤回已有窗口。窗口关闭到托盘及正常退出时保存大小和最大化状态，重新打开时恢复。
- 安装器的 `config/setup-site.txt` 在用户启动环境时接力：先持久保存站点名/有效管理员信息，再消费文件；默认 YikaiCMS 只自动尝试安装一次，失败可从项目内重试。诊断和仅打开界面不会消费安装信息。已有同名项目或未识别的站点文件受保护。
- PHP 池按版本及项目扩展设置分组；关闭 OPcache，设置 `PHP_FCGI_MAX_REQUESTS=0`。Nginx 重载后等待旧 worker 退出，再停止不再需要的 PHP 池。
- MySQL 绑定本机，使用独立数据目录。初始化不完整时保留数据并报错；正常停止走 MySQL 关闭流程，不按进程名批量结束。
- 固定端口冲突会报占用者；数据库初始化后不自动改变连接端口。站点可以单独启停，共享池中仍被使用的 PHP 不停止。
- Nginx 与 Apache 均生成站点配置；数据库页面和 FastCGI 只绑定本机。自定义 PHP / Web / MySQL 配置有验证、备份及失败恢复。
- CMS 使用已部署安全规则；没有全局规则时，从站点自身 `deploy/nginx-server.conf` 提取并检查保护规则，避免用通用 PHP 规则代替。
- HTTPS 支持本地 CA 签发、CLI 自定义证书导入和显式信任根证书。验收不会自动信任根证书。
- 包下载限制大小、核对发布源提供的校验值、在临时目录解压，拒绝路径穿越、链接和 Windows 保留路径。配置的 CMS 镜像若无校验值，只进行结构与版本校验，不称为密码学验证。
- Go 的数据库同步使用独立 `go-root-config-sync.php` 和中性解析器，保留原版辅助脚本供回退。早期 Go 预览写入旧文件名的已知精确版本会先备份再恢复为原版资源；用户修改过的内容不会覆盖。
- MySQL 端口和 root 密码改动后尝试同步识别到的站点；识别不了的站点列为需要人工检查。HeidiSQL 可用时，使用便携配置传递连接信息，密码不放到进程参数中。

## 验收

```powershell
# 必须使用全新的隔离目录；从组件安装目录只复制程序，重新初始化测试数据库
powershell -ExecutionPolicy Bypass -File preparation/go/acceptance.ps1 -Components D:/yikai -Root ./artifacts/go/my-test
powershell -ExecutionPolicy Bypass -File preparation/go/extended-acceptance.ps1 -Root ./artifacts/go/my-test
# 可选：本机已准备未安装的 CMS 包和 Apache 组件时；三个 PHP 来自官方校验包
powershell -ExecutionPolicy Bypass -File preparation/go/product-acceptance.ps1 -Root ./artifacts/go/my-test -Cms D:/yikai/soft/cache/yikaicms-2.1.2
```

验收报告留在隔离根目录的 `acceptance.json`、`extended-acceptance.json`、`product-acceptance.json`；它们以及组件、证书、站点和数据库都被 Git 忽略。
脚本在 Windows PowerShell 5.1 和 PowerShell 7 下均可运行。全新安装验收用 `installer-acceptance.ps1`，0.9.3 升级、回退与故障注入用 `upgrade-acceptance.ps1`（先用已发布的 0.9.3 安装包在隔离目录装出真实环境）。

原版配置可以只读检查并在新目录中验证 Go 保存的兼容性：

```powershell
go run ./preparation/go/compatibility-check -source D:/yikai -target ./artifacts/go/compatibility-new
```

目标必须是新建且独立的目录。报告只列字段名与计数，不打印密码；目标内的配置仍保留原项目路径，只用于配置往返检查，不可用来启动服务。

## 当前交付边界

Go 版的正式安装包在[官网下载](https://panel.yikai.cn/)。
主窗口沿用左侧项目、右侧详情的桌面操作方式；没有宣称像素级复刻。语言切换立即更新菜单、按钮和提示，不重启服务；主题和字号变更需重新打开窗口。系统原生列表、按钮等控件仍使用 Windows 自身样式。配色为中性灰白，底部状态栏保留内边距。
新建入口只有空白项目与已有目录导入。项目内的“安装程序”提供 YikaiCMS / WordPress；已有文件或数据表不会被覆盖，空白脚手架在安装时保留备份。YikaiCMS 可自动完成安装，WordPress 准备文件、配置和数据库后打开浏览器安装向导，管理员设置由用户完成。
GUI 的 HTTPS 对话框目前提供自动签发开关，自定义证书通过 CLI 配置；PHP 扩展对话框使用启用/禁用列表。hosts 同步需有 Windows 写入权限，Go 界面尚未提供自动提权流程。
面板自更新尚未接入 Go 版：0.9.3 的在线更新只会替换 `YikaiLocal.exe`，不能用来分发 0.9.4，更新清单应继续停在 0.9.3，升级走安装包。完整三语/缩放/深色视觉对齐、最简安装包、安装向导的默认网站页，以及未列为通过的组件组合，仍需后续迁移或独立验收。
