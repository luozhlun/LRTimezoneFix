# LRTimezoneFix

Windows 桌面工具，用于修复 Lightroom 调整拍摄时间后，照片中的时间已经平移、时区却仍留在原地的问题。支持 JPG、JPEG 和 XMP 侧车文件，不改动 RAW 或 Lightroom 目录。当前版本为 **3.0.0**。

[下载 Windows x64 版](https://github.com/luozhlun/LRTimezoneFix/releases/download/v3.0.0/LRTimezoneFix-v3.0.0.exe) · [更新日志](CHANGELOG.md) · [全部版本](https://github.com/luozhlun/LRTimezoneFix/releases)

## 快速开始

在 Windows 10/11 x64 上安装 WebView2 Runtime 和 [ExifTool](https://exiftool.org/)，将 ExifTool 所在目录加入系统 `PATH`。正式版只需运行 `LRTimezoneFix.exe`，界面、插图、历史时区规则和地理边界数据均已内嵌，无需 Node.js 或网络。

1. 将文件夹或文件拖入窗口，或点击“选择文件夹”“选择文件”。选择后立即开始只读扫描。可以拖入多个目录和文件，程序递归检查子目录、合并重复路径并跳过自动备份目录。停止扫描不会修改文件。
2. 点击文件查看拍摄时间、创建时间、预计写入值和 UTC 对照。左右方向键可切换文件。支持按状态、类型、判断依据筛选，也能搜索文件名、路径、IANA 时区或目标偏移。
3. 核对勾选范围，点击“修复所选文件”。Windows 确认框会列出 JPG 和 XMP 数量，并提示会改变 UTC 或无法确定原 UTC 的文件数。确认后逐个备份、写入并验证。
4. 如需中途停止，点击“处理完当前文件后停止”。修复中关闭窗口也会先请求停止并暂时保留窗口。已完成的结果按写后读到的数据更新，未处理的文件保留原勾选。修复失败的文件可点击查看原因，重新扫描后再判断是否继续。
5. **如果处理 XMP**，请在扫描前先把 Lightroom 的最新编辑保存到 XMP。修复后在 Lightroom 选中相应照片，执行“元数据 → 从文件读取元数据”，再检查一次导出结果。

### 怎么判断该选哪些文件

| 界面提示 | 建议操作 |
| --- | --- |
| 待修复，UTC 保持不变 | 默认勾选。保留拍摄钟面时间，更新时区和关联字段。 |
| 待修复，UTC 时刻将改变或原时刻未知 | 默认不勾选。点“核对 UTC”集中查看，核实 GPS 位置和拍摄日期后手动选择。 |
| 摘要维护 | 只刷新本工具曾处理过的 JPG 的 IPTC 摘要，不重写日期或备注。 |
| 时间一致 | 无需修改。 |
| 需人工检查 | 日期无效、证据不够或时区规则存在冲突，不能自动修复。 |
| 读取失败或修复失败 | 点击文件查看具体原因。确认文件可访问且内容正确后再扫描。 |

UTC 对照以原 `CreateDate` 及其时区表示的时刻为基准，精确到秒。GPS 修复可能会改变这个时刻。

**筛选不会清除勾选。** 每页最多 100 个文件，表头复选框只控制本页。使用“仅选匹配的 N 项”可将全部勾选替换为当前筛选中的可修复文件，包含其他页，也包含匹配到的待核对 UTC 项。修复前可切到“仅看已选”，并留意底栏的页外数量。

“新扫描”可返回导入页。在下一次扫描成功前，可以返回上次结果。修复后从“本次已修复”进入文件详情，可在资源管理器中定位该文件的备份。如果在外部改过照片或需要发现新增文件，请点“重新扫描”。

## 典型问题

Lightroom 调整时区后，导出的 JPG 可能出现：

```text
DateTimeOriginal       2025:10:01 13:39:15  +08:00
CreateDate             2025:10:01 12:39:15  +08:00
```

时间已经增加一小时，但两个时区标签仍残留旧的 `+08:00`。程序会推断并统一为：

```text
DateTimeOriginal       2025:10:01 13:39:15  +09:00
CreateDate             2025:10:01 13:39:15  +09:00
```

这样 UTC 时刻保持不变：`12:39 +08:00` 与 `13:39 +09:00` 都是 `04:39 UTC`。

## 通用推断规则

有可用 GPS 时优先采用下文的 GPS 时区规则；没有可用 GPS 时使用以下计算：

```text
墙上时间变化 = DateTimeOriginal - CreateDate
目标 UTC 偏移 = OffsetTimeDigitized + 墙上时间变化
```

支持例如：

- 中国 `+08:00` → 日本 `+09:00`：墙上时间 `+1` 小时。
- 美国中部 `-06:00` → 巴黎 `+01:00`：墙上时间 `+7` 小时。
- 中国 `+08:00` → 巴黎 `+01:00`：墙上时间 `-7` 小时。
- 跨午夜、跨月和跨年：使用完整年月日计算，不只比较小时数。

只有以下证据同时成立时才会自动列为修复候选：

1. JPG 中存在 Lightroom 或 RAW 来源证据。
2. `DateTimeOriginal` 与 `CreateDate` 存在整分钟差值。
3. `OffsetTimeOriginal` 与 `OffsetTimeDigitized` 相同，表明二者共同残留旧偏移；或拍摄时区缺失、原创建时区明确为 UTC+0，符合 Lightroom 调整时间后丢失 UTC 后缀的情况。
4. 推断结果位于合法的 `-14:00` 到 `+14:00` 范围。

没有可用 GPS 时，两个明确的时区字段已经不一致、证据不足或差值无法唯一解释，程序会标记为“需人工检查”并拒绝自动修改。拍摄时区缺失时，仅在创建时区明确为 `Z` / `+00:00` 且存在非零时间平移时适用上述例外；不会将所有缺失时区视为 UTC。

## 修复字段

程序通过 ExifTool 的 MWG 写法同步：

- EXIF `DateTimeOriginal`、`OffsetTimeOriginal`
- EXIF `CreateDate`、`OffsetTimeDigitized`
- XMP Photoshop `DateCreated`
- XMP `CreateDate`
- IPTC `DateCreated`、`TimeCreated`
- IPTC `DigitalCreationDate`、`DigitalCreationTime`
- Photoshop `IPTCDigest`

`ModifyDate`、`MetadataDate`、`HistoryWhen` 和普通 `OffsetTime` 不会改成拍摄地时区，因为它们记录的是 Lightroom 导出或后续处理时间。GPS 日期时间也不会修改。

## XMP 侧车修正

XMP 可独立分析和修正，不需要 NEF 或其他 RAW 文件。程序读取 XMP `exif:DateTimeOriginal`、`xmp:CreateDate` 和 `photoshop:DateCreated`，优先采用 GPS 地理时区，否则从时间差推断目标偏移。需要 Lightroom/RAW 来源证据，且 `DateCreated` 与拍摄钟面时间一致；没有可用 GPS 时还要求三个字段偏移一致，或拍摄时间和 `DateCreated` 均缺失偏移、`CreateDate` 明确为 UTC+0 且存在非零时间平移。缺失拍摄/创建日期或钟面时间冲突时列为人工检查。`Z` 与 `+00:00` 等价。

例如，`CreateDate=2026-10-07T07:11:14.23Z`，调整后的 `DateTimeOriginal` 和 `DateCreated` 为 `2026-10-07T10:11:14.230`（无偏移），可推断并统一为 `2026-10-07T10:11:14.230+03:00`。JPG 的 `OffsetTimeDigitized=+00:00` 提供同样的原创建时区依据；无需读取同名 RAW。

推断沿用整秒时间的整分钟差，忽略 Lightroom 小数秒表示的微小舍入差异；写入保留 `DateTimeOriginal` 的原始小数秒精度。例如：

```text
修复前
exif:DateTimeOriginal   2025-10-01T13:39:15.809+08:00
xmp:CreateDate          2025-10-01T12:39:15.81+08:00
photoshop:DateCreated   2025-10-01T13:39:15.809+08:00

修复后：三个字段统一为 2025-10-01T13:39:15.809+09:00
```

XMP 只写入以上三个时间字段，保留修图参数、评级、历史、修改时间等信息；不执行 JPG 的 MWG、IPTC 摘要或图像数据校验。沿用现有原文件备份、备份日志、写后验证与失败恢复。XMP 在列表中显示类型标识，不请求 JPG 缩略图。

**Lightroom 目录需要同步：**先将最新修图结果保存到 XMP，再用本工具扫描修复；修复后执行“从文件读取元数据”，让目录读取修正值。在这之前让 Lightroom 写回元数据，可能会用旧目录值覆盖修正。后续导出是否持续继承正确偏移，需要实际重新导出确认；工具不会直接修改 Lightroom 目录或 RAW 本体。

## GPS 时区优先

程序会读取照片中的 GPS 经纬度，并通过内嵌的离线时区边界查找 IANA 时区，再结合 GPS UTC 时间（优先）或拍摄当地时间判断当时的 UTC 偏移和夏令时状态。结果显示在照片的“元数据详情”中。

有可用 GPS 时，目标偏移以地理时区为准，即使原时间差推断得到不同结果，或相机偏移缺失、两个旧偏移不同，也优先采用 GPS。保留 `DateTimeOriginal` 的钟面时间和小数秒，同步创建时间和相关偏移；GPS UTC 时间用于判断当时的时区规则，不用于替换拍摄钟面时间。仍需 Lightroom/RAW 来源证据、可解析的拍摄/创建时间及不超过 14 小时的整分钟差。GPS 不可用时沿用原推断。

程序分别检查 GPS UTC 和拍摄当地时间。任一时间距离时区切换不超过 24 小时、当地时间重复或不存在、两个时间对应不同的季节偏移，都会标记为“需人工检查”并暂停自动修复。偏移依据照片拍摄日期的历史规则计算，不使用电脑当前日期或当前偏移。

GPS 优先可能改变原创建时间表示的 UTC 时刻，因此 JPG 审计标记中的 `utc-preserved` 会按实际结果记录为 `yes`、`no` 或 `unknown`。

GPS 边界查询使用 [tzf](https://github.com/ringsaturn/tzf)；其边界数据来自 [timezone-boundary-builder](https://github.com/evansiroky/timezone-boundary-builder) 和 OpenStreetMap 贡献者，数据依 [ODbL 1.0](https://opendatacommons.org/licenses/odbl/1-0/) 提供。默认简化边界在时区交界附近可能存在约百米级误差，交界处的照片请核对地理时区。

## 备份与验证

写入前会重新读取选中的 JPG 和 XMP。若时间、GPS、备注或其他参与检查的元数据与扫描时不同，程序会跳过文件，提示重新扫描。请避免在修复过程中用其他应用同时编辑这些文件。

JPG 时区修复按以下顺序进行，XMP 的写入和验证范围见上文。

1. 在照片所在目录创建 `ExifTool_Backup_YYYYMMDD_HHMMSS`。若同名备份已存在，拒绝覆盖。
2. 复制原文件并用 SHA-256 验证备份一致，同时写入 `LRTimezoneFix_Backup.log`。
3. 同步 EXIF、XMP、IPTC 和 `IPTCDigest`。
4. 写入 `LRTimezoneFix/1;` 审计标记；已有 `UserComment` 会保留。
5. 比较 ExifTool `ImageDataHash`，确认 JPEG 图像数据没有变化。
6. 核对 EXIF、XMP、IPTC 的日期、时间和偏移，确认原备注、处理时间、XMP 历史和 GPS 时间保留。
7. 写入或写后验证失败时，自动从备份恢复并再次校验 SHA-256。若自动恢复失败，错误详情会给出手动恢复所需的备份路径。

审计标记示例：

```text
LRTimezoneFix/1; action=timezone-normalize; from=+08:00; to=+09:00; wall-shift=+01:00; utc-preserved=yes; normalized=DateTimeOriginal,CreateDate; version=1.5.0; repaired-at=2026-01-01T12:00:00+08:00
```

## 恢复照片

备份文件保存在原照片同目录下的：

```text
ExifTool_Backup_YYYYMMDD_HHMMSS
```

需要恢复时，关闭 Lightroom 或其他可能占用照片的软件，把备份 JPG 或 XMP 复制回上一级目录并覆盖当前文件。

## 开发依赖与编译

开发环境：

- Windows 10/11 x64。
- Go 1.26 或与 `go.mod` 兼容的更新版本。
- Wails v2.13 由 `go.mod` 管理，不需要全局安装 Wails CLI。
- 修改前端需要 Node.js 20.19+ 或 22.12+ 与 pnpm（本版使用 pnpm 12 构建）；仅从仓库编译已提交的前端产物无需 Node.js，也不需要 GCC。
- `go-winres` 仅在修改应用图标、Windows 版本信息或清单时需要，普通编译不需要。

在项目目录下载 Go 依赖：

```powershell
go mod download
```

运行测试：

```powershell
go test -tags "desktop,production" ./...
go vet -tags "desktop,production" ./...
```

前端开发与构建（修改界面后先构建，再编译 Go）：

```powershell
pnpm --dir frontend install --frozen-lockfile
pnpm --dir frontend dev
pnpm --dir frontend build
```

`dev` 用于界面开发；文件选择、扫描、修复等原生操作需要编译后的 Wails 程序。

前端逻辑回归测试（需要 Node.js）：

```powershell
node frontend/tests/app.test.cjs
```

可选浏览器交互测试：在安装 Playwright 和 Microsoft Edge 的环境执行 `node build/ui-smoke.cjs`。该测试使用模拟桥接与 10,000 条结果，覆盖分页、跨页勾选、UTC 核对、筛选、搜索、详情导航、取消、部分修复和拖放回调，不读写实际照片。可设置 `PLAYWRIGHT_MODULE` 使用已有 Playwright 安装路径。

编译无控制台的正式 GUI：

```powershell
go build -tags "desktop,production" -trimpath -ldflags "-s -w -H windowsgui" -o LRTimezoneFix.exe .
```

需要进行命令行调试时，可以构建带控制台版本：

```powershell
go build -tags "desktop,production" -trimpath -o LRTimezoneFix-cli.exe .
LRTimezoneFix-cli.exe -root "D:\照片目录" -analyze-only -no-pause
```

命令行会逐项显示目标偏移和修复前后的 UTC 时刻。`-analyze-only` 只读。交互确认或传入 `-yes` 时会修复全部可修复候选，包括 UTC 改变或原时刻未知的文件。桌面端的默认勾选规则不适用于命令行。

前端源文件位于 `frontend/src`，图标位于 `frontend/public`；Vite 构建产物位于 `frontend/dist`，由 Go 嵌入。构建产物随源码提交，避免运行时依赖 Node.js 或网络。

Windows 图标、版本信息和高 DPI 清单已经保存在 `rsrc_windows_amd64.syso`。因此从仓库直接编译时不需要安装 `go-winres`。

修改图标或升级版本信息时，先安装固定版本的 [go-winres](https://github.com/tc-hib/go-winres)：

```powershell
go install github.com/tc-hib/go-winres@v0.3.3
```

修改 `build/appicon.png` 或 `winres/winres.json` 后，重新生成 Windows 资源：

```powershell
go-winres make --arch amd64 --out rsrc
```

图标的矢量源文件为 `frontend/public/appicon.svg`，界面直接使用该文件。
如需修改图标，在安装了 `sharp` 的 Node.js 环境执行 `node build/render-icon.cjs`，生成 `build/appicon.png` 后再运行上述资源生成命令。普通应用编译无需 Node.js 或 sharp。

生成的 `rsrc_windows_amd64.syso` 应随源码提交。升级版本时同步修改 `main.go`、`frontend/package.json` 和 `winres/winres.json`，重新构建前端、资源与 EXE。

## GitHub 仓库说明

`.gitignore` 已排除：

- 本地照片测试目录和所有 JPG/JPEG/RAW 样本。
- 本地测试、构建缓存和模块缓存目录。
- `ExifTool_Backup_*` 备份目录。
- EXE、日志、覆盖率和编辑器临时文件。

源码、`go.mod`、`go.sum`、README 和内嵌前端应提交到仓库；正式 EXE 建议作为 GitHub Release 附件发布，而不是直接提交进 Git。
