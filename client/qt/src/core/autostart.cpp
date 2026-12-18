#include "core/autostart.h"

#include <QCoreApplication>
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QSaveFile>
#include <QStandardPaths>

namespace autostart {

QString desktopFilePath() {
    QString base = qEnvironmentVariable("XDG_CONFIG_HOME");
    if (base.isEmpty()) base = QDir::homePath() + "/.config";
    return base + "/autostart/hx-pxy-client.desktop";
}

bool enabled() { return QFile::exists(desktopFilePath()); }

QString desktopEntry(const QString &exec) {
    QString quoted = exec;
    if (quoted.contains(' ')) quoted = '"' + quoted + '"';
    return QStringLiteral(
               "[Desktop Entry]\n"
               "Type=Application\n"
               "Name=HX-Pxy\n"
               "Comment=hx-pxy 桌面客户端 (托盘)\n"
               "Exec=%1 --hidden\n"
               "Icon=network-vpn\n"
               "Terminal=false\n"
               "Categories=Network;\n"
               "X-GNOME-Autostart-enabled=true\n")
        .arg(quoted);
}

bool setEnabled(bool on, QString *error) {
    const QString path = desktopFilePath();
    if (!on) {
        if (QFile::exists(path) && !QFile::remove(path)) {
            *error = QStringLiteral("无法删除 %1").arg(path);
            return false;
        }
        return true;
    }
    QDir().mkpath(QFileInfo(path).absolutePath());
    QSaveFile f(path);
    if (!f.open(QIODevice::WriteOnly)) {
        *error = QStringLiteral("无法写入 %1: %2").arg(path, f.errorString());
        return false;
    }
    // An AppImage runs from a temporary mount; its stable path is $APPIMAGE.
    QString exec = qEnvironmentVariable("APPIMAGE");
    if (exec.isEmpty()) exec = QCoreApplication::applicationFilePath();
    f.write(desktopEntry(exec).toUtf8());
    if (!f.commit()) {
        *error = QStringLiteral("无法写入 %1").arg(path);
        return false;
    }
    return true;
}

}  // namespace autostart
