// 设置 → 桌面 → KDE 面板小部件: installs (or upgrades) client/plasmoid with kpackagetool6 into the user's
// ~/.local/share/plasma/plasmoids. The package ships next to the binary (share/hx-pxy-client/plasmoid, also inside
// the AppImage) and in a source build is taken from the checkout. Nothing here needs root.
#pragma once

#include <QObject>
#include <functional>

class PlasmoidInstaller : public QObject {
    Q_OBJECT
    Q_PROPERTY(bool available READ available CONSTANT)  // kpackagetool6 found and a package to install
    Q_PROPERTY(bool busy READ busy NOTIFY changed)
    Q_PROPERTY(QString message READ message NOTIFY changed)
    Q_PROPERTY(QString pluginId READ pluginId CONSTANT)
public:
    // runs program+args, then calls done(exitCode, combined output); injected by tests
    using Runner = std::function<void(const QString &, const QStringList &, QObject *, std::function<void(int, QString)>)>;

    explicit PlasmoidInstaller(QObject *parent = nullptr, QString packageDir = {}, QString tool = {}, Runner run = {});

    bool available() const { return !m_tool.isEmpty() && !m_dir.isEmpty(); }
    bool busy() const { return m_busy; }
    QString message() const { return m_message; }
    QString pluginId() const { return QStringLiteral("io.github.hengxin666.hxpxy.speed"); }
    QString packageDir() const { return m_dir; }

    Q_INVOKABLE void install();

    // share/hx-pxy-client/plasmoid next to the binary, else the source checkout's client/plasmoid
    static QString findPackage();

signals:
    void changed();

private:
    void set(bool busy, const QString &message);

    QString m_dir, m_tool;
    Runner m_run;
    bool m_busy = false;
    QString m_message;
};
