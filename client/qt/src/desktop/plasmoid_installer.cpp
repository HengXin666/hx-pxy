#include "desktop/plasmoid_installer.h"

#include <QCoreApplication>
#include <QDir>
#include <QFileInfo>
#include <QProcess>
#include <QStandardPaths>

namespace {
void runProcess(const QString &program, const QStringList &args, QObject *ctx, std::function<void(int, QString)> done) {
    auto *p = new QProcess(ctx);
    p->setProcessChannelMode(QProcess::MergedChannels);
    QObject::connect(p, &QProcess::finished, ctx, [p, done](int code, QProcess::ExitStatus st) {
        done(st == QProcess::NormalExit ? code : -1, QString::fromUtf8(p->readAll()).trimmed());
        p->deleteLater();
    });
    QObject::connect(p, &QProcess::errorOccurred, ctx, [p, done](QProcess::ProcessError e) {
        if (e != QProcess::FailedToStart) return;
        done(-1, p->errorString());
        p->deleteLater();
    });
    p->start(program, args);
}
}  // namespace

PlasmoidInstaller::PlasmoidInstaller(QObject *parent, QString packageDir, QString tool, Runner run)
    : QObject(parent),
      m_dir(packageDir.isNull() ? findPackage() : std::move(packageDir)),
      m_tool(tool.isNull() ? QStandardPaths::findExecutable(QStringLiteral("kpackagetool6")) : std::move(tool)),
      m_run(run ? std::move(run) : Runner(runProcess)) {}

QString PlasmoidInstaller::findPackage() {
    const QString bin = QCoreApplication::applicationDirPath();
    for (const QString &rel : {QStringLiteral("/../share/hx-pxy-client/plasmoid"), QStringLiteral("/plasmoid")}) {
        const QString d = QDir::cleanPath(bin + rel);
        if (QFileInfo::exists(d + QStringLiteral("/metadata.json"))) return d;
    }
#ifdef HXPXY_SOURCE_PLASMOID
    if (QFileInfo::exists(QStringLiteral(HXPXY_SOURCE_PLASMOID "/metadata.json"))) return QStringLiteral(HXPXY_SOURCE_PLASMOID);
#endif
    return {};
}

void PlasmoidInstaller::set(bool busy, const QString &message) {
    m_busy = busy;
    m_message = message;
    emit changed();
}

void PlasmoidInstaller::install() {
    if (m_busy) return;
    if (!available()) {
        set(false, m_tool.isEmpty() ? QStringLiteral("没有找到 kpackagetool6 (KDE Plasma 6)") : QStringLiteral("没有找到小部件包"));
        return;
    }
    set(true, QStringLiteral("正在安装…"));
    // --upgrade fails when it is not installed yet; then --install
    m_run(m_tool, {QStringLiteral("--type"), QStringLiteral("Plasma/Applet"), QStringLiteral("--upgrade"), m_dir}, this,
          [this](int code, const QString &out) {
              if (code == 0) return set(false, QStringLiteral("已更新; 在面板上 添加小部件 → 搜索 HX-Pxy 网速"));
              m_run(m_tool, {QStringLiteral("--type"), QStringLiteral("Plasma/Applet"), QStringLiteral("--install"), m_dir},
                    this, [this, out](int code2, const QString &out2) {
                        if (code2 == 0) set(false, QStringLiteral("已安装; 在面板上 添加小部件 → 搜索 HX-Pxy 网速"));
                        else set(false, QStringLiteral("安装失败: ") + (out2.isEmpty() ? out : out2));
                    });
          });
}
