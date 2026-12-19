#include "update/installer.h"

#include "update/version.h"

#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QSaveFile>
#include <cstdio>

namespace hxpxy::update {

InstallResult installAppImage(const QString &part, const QString &oldPath, const QString &currentVersion,
                              const QString &newVersion) {
    InstallResult res;
    const QFileInfo old(oldPath);
    const QString dir = old.absolutePath();
    const bool versioned = old.fileName() == appImageAssetName(currentVersion);
    res.newPath = versioned ? QDir(dir).filePath(appImageAssetName(newVersion)) : old.absoluteFilePath();
    res.backupPath = QDir(dir).filePath(QStringLiteral(".") + old.fileName() + QStringLiteral(".bak"));

    if (!QFile::setPermissions(part, QFile::permissions(part) | QFile::ExeOwner | QFile::ExeGroup | QFile::ExeOther |
                                         QFile::ReadOwner | QFile::ReadGroup | QFile::ReadOther)) {
        res.error = QStringLiteral("无法设为可执行: ") + part;
        return res;
    }
    // 只留最近一份备份; 运行中的旧文件改名不影响当前进程 (已挂载)
    for (const QString &stale : QDir(dir).entryList({QStringLiteral(".HX-Pxy*.bak")}, QDir::Files | QDir::Hidden))
        QFile::remove(QDir(dir).filePath(stale));
    if (!QFile::rename(old.absoluteFilePath(), res.backupPath)) {
        res.error = QStringLiteral("无法备份旧版本: ") + old.absoluteFilePath();
        return res;
    }
    if (QFile::exists(res.newPath))
        QFile::remove(res.newPath);
    if (!QFile::rename(part, res.newPath)) {
        QFile::rename(res.backupPath, old.absoluteFilePath());
        res.error = QStringLiteral("无法写入新版本: ") + res.newPath;
        return res;
    }
    repointStableLink(old.absoluteFilePath(), res.newPath);
    return res;
}

bool repointStableLink(const QString &oldPath, const QString &newPath) {
    const QFileInfo target(newPath);
    const QString link = QDir(target.absolutePath()).filePath(QLatin1String(kStableLinkName));
    // symLinkTarget resolves relative targets against the link's directory
    if (!QFileInfo(link).isSymLink() || link == target.absoluteFilePath() ||
        QFileInfo(link).symLinkTarget() != QFileInfo(oldPath).absoluteFilePath())
        return false;
    // 先建临时软链再 rename, 入口任何时刻都可用
    const QString tmp = link + QStringLiteral(".new");
    QFile::remove(tmp);
    if (!QFile::link(target.fileName(), tmp))
        return false;
    if (::rename(QFile::encodeName(tmp).constData(), QFile::encodeName(link).constData()) != 0) {
        QFile::remove(tmp);
        return false;
    }
    return true;
}

void repointDesktopFiles(const QStringList &files, const QString &oldPath, const QString &newPath) {
    if (oldPath.isEmpty() || oldPath == newPath)
        return;
    for (const QString &path : files) {
        QFile in(path);
        if (!in.open(QIODevice::ReadOnly))
            continue;
        const QString text = QString::fromUtf8(in.readAll());
        in.close();
        if (!text.contains(oldPath))
            continue;
        QSaveFile out(path);
        if (!out.open(QIODevice::WriteOnly))
            continue;
        out.write(QString(text).replace(oldPath, newPath).toUtf8());
        if (!out.commit())
            qWarning("[update] could not rewrite %s", qPrintable(path));
    }
}

QStringList defaultDesktopFiles() {
    QString config = qEnvironmentVariable("XDG_CONFIG_HOME");
    if (config.isEmpty())
        config = QDir::homePath() + QStringLiteral("/.config");
    QString data = qEnvironmentVariable("XDG_DATA_HOME");
    if (data.isEmpty())
        data = QDir::homePath() + QStringLiteral("/.local/share");
    return {config + QStringLiteral("/autostart/hx-pxy-client.desktop"),
            data + QStringLiteral("/applications/hx-pxy.desktop")};
}

} // namespace hxpxy::update
