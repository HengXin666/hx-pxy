// 下载好的 AppImage 装到旧文件旁边, 并让稳定入口 (HX-Pxy.AppImage 软链, .desktop) 指向新文件.
// TO BE MOVED to HX-UI-Qt together with updater.h.
#pragma once

#include <QString>
#include <QStringList>

namespace hxpxy::update {

// install-local.sh 建的稳定入口, 与 AppImage 同目录
inline constexpr char kStableLinkName[] = "HX-Pxy.AppImage";

struct InstallResult {
    QString newPath;
    QString backupPath; // 旧版本留一份 (同目录, 隐藏文件), 只留最近一份
    QString error;      // 非空表示失败, 旧文件原样不动
};

// part 已校验; oldPath 是 $APPIMAGE (已解析软链).
// 旧文件名带版本号 (HX-Pxy-<cur>-x86_64.AppImage) 时新文件按新版本命名, 否则原地替换同名文件.
InstallResult installAppImage(const QString &part, const QString &oldPath, const QString &currentVersion,
                              const QString &newVersion);
// 同目录的 HX-Pxy.AppImage 软链原本指向 oldPath 时改指 newPath; 返回是否改了
bool repointStableLink(const QString &oldPath, const QString &newPath);
// 把每个 .desktop 里出现的 oldPath 换成 newPath (Exec, TryExec); 不存在的文件跳过
void repointDesktopFiles(const QStringList &files, const QString &oldPath, const QString &newPath);
// 默认要改的 .desktop: 自启动项与 install-local.sh 写的菜单项
QStringList defaultDesktopFiles();

} // namespace hxpxy::update
