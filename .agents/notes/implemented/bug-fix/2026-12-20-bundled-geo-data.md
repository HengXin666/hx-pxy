# Agent Note: AppImage 内置 geo 数据库, 守护进程启动时补进 Mihomo 运行目录

Status: implemented

Decision-ID: bundled-geo-data

## Code

- `internal/clientprofile/geodata_bundle.go`

## Problem

#51 R6. geo 数据库只在从 Verge 导入时复制; 全新安装的运行目录里没有 `Country.mmdb`, `geoip.dat`, `geosite.dat`,
`ASN.mmdb`, profile 里一条 `GEOIP,CN,DIRECT` 就让 `mihomo -t` 当场去 GitHub 下载, 而下载要经过还没起来的代理,
国内网络下整份配置校验失败 (实测 `unshare -n` 下报 `can't download MMDB ... dns resolve failed`).

## Decision

- `client/qt/packaging/build-appimage.sh` 把四个文件装进 AppImage 的 `usr/share/hx-pxy/geo/`. 来源与
  `geox-url` / `geo-auto-update` 相同 (MetaCubeX/meta-rules-dat), 但那边只有每天重建的 `latest` release,
  所以 `bundle.lock` 钉 release 分支的提交 (`GEODATA_COMMIT`) 与每个文件的 sha256, 先从
  `raw.githubusercontent.com/<commit>/` 取, 不行再从 jsDelivr 的同一提交取, 落盘的文件必须匹配 sha256, 否则构建失败.
- `clientprofile.SeedBundledGeoData(executable, runtimeDir)` 在 `cmd/hx-pxyd/client.go` 的 `newClientProfile`
  (第一次 Apply 之前) 调用: 从 `<hx-pxyd 所在目录>/../share/hx-pxy/geo` 把运行目录缺的文件复制过去, 已有的
  (之后由 `geo-auto-update` 经 `hx-fastest` 更新) 一律不覆盖. 没有这个目录 (普通构建, 服务端) 时什么都不做.
  复用 Verge 导入的 `seedGeoData`.

## Alternatives considered

- **什么都不做.** 最强理由: 从 Verge 迁移的用户已经有这些文件, `geo-auto-update` 之后也会补. 否决: 全新安装,
  或订阅本身被墙的用户第一次 Apply 就失败, 一个监听都没有, `geo-auto-update` 根本没机会跑.
- **复用现有: 钉 `releases/download/latest/` 的 sha256.** 最强理由: 与运行时 `geox-url` 同一个 URL. 否决: `latest`
  每天被替换, 钉住的 sha256 第二天就对不上, 发版构建随机失败.
- **把文件嵌进 hx-pxyd (`go:embed`).** 最强理由: 不依赖目录布局, 客户端复制二进制时自然带上. 否决: 服务端形态也会多
  背近 40 MB 常驻文件与下载体积, 而服务端用不上.
- **换成有日期标签的 Loyalsoldier 发布.** 最强理由: 标签不可变. 否决: MetaCubeX 的 `geosite.dat` 是自己构建的
  (与 Loyalsoldier 的大小与分类都不同), 种子与之后自动更新的内容不一致, profile 用到的分类可能在种子里不存在.

## Consequences

- AppImage 大约多 38 MB (未压缩). `bundle.txt` 记下 `geodata meta-rules-dat@<commit>`.
- 钉住的提交在 release 分支上会被强推覆盖, 依赖 GitHub 与 jsDelivr 保留不可达提交; 取不到时构建失败, 按
  `bundle.lock` 的注释换新提交与 sha256 即可.
- **未完成**: 桌面客户端的内置守护进程是从 AppImage 复制到 `$XDG_DATA_HOME/hx-pxy-client/bin/` 再运行的
  (`client/qt/src/daemon/daemon_launcher.cpp` 只复制 `hx-pxyd` 与 `mihomo`), 那时 `<exe>/../share/hx-pxy/geo`
  是 `$XDG_DATA_HOME/hx-pxy-client/share/hx-pxy/geo`. 启动器需要把 `$APPDIR/usr/share/hx-pxy/geo/*` 一起复制到
  那里, 守护进程这一侧才会生效; 直接从挂载点或解包目录运行的 hx-pxyd 现在就会补齐.

## Testing

`internal/clientprofile/geodata_test.go` `TestSeedBundledGeoData`: 缺的文件从包内目录补齐, 运行目录已有的
`geosite.dat` 保持原样, 第二次启动不复制, 没有包内目录时不复制. 手动: 用补齐的四个文件,
`unshare -rn mihomo -t` 校验含 `GEOIP,CN` / `GEOSITE,cn` / `IP-ASN` 的配置通过; 不补时同一配置失败.
`fetch_geodata` 单独运行: 四个文件 sha256 与上游 `.sha256sum` 一致, 主地址 404 时从 jsDelivr 取到.
