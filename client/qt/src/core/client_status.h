// GET /status as QML properties. Replaced whole on every `state` event; QML binds, never caches.
#pragma once

#include <QObject>
#include <QStringList>

#include "api/types.h"

class ClientStatus : public QObject {
    Q_OBJECT
    Q_PROPERTY(bool valid READ valid NOTIFY changed)
    Q_PROPERTY(quint64 revision READ revision NOTIFY changed)
    Q_PROPERTY(QString mode READ mode NOTIFY changed)
    Q_PROPERTY(bool tunEnabled READ tunEnabled NOTIFY changed)
    Q_PROPERTY(bool tunAvailable READ tunAvailable NOTIFY changed)
    Q_PROPERTY(QString tunReason READ tunReason NOTIFY changed)
    Q_PROPERTY(QString tunReasonText READ tunReasonText NOTIFY changed)
    Q_PROPERTY(QString tunBypassReason READ tunBypassReason NOTIFY changed)
    Q_PROPERTY(bool systemProxyEnabled READ systemProxyEnabled NOTIFY changed)
    Q_PROPERTY(QString desktop READ desktop NOTIFY changed)
    Q_PROPERTY(QString desktopText READ desktopText NOTIFY changed)
    Q_PROPERTY(QStringList bypass READ bypass NOTIFY changed)
    Q_PROPERTY(int mixedPort READ mixedPort NOTIFY changed)
    Q_PROPERTY(int socksPort READ socksPort NOTIFY changed)
    Q_PROPERTY(int httpPort READ httpPort NOTIFY changed)
    Q_PROPERTY(int sharedInboundPort READ sharedInboundPort NOTIFY changed)
    Q_PROPERTY(int entryPort READ entryPort NOTIFY changed)
    Q_PROPERTY(QString activeProfile READ activeProfile NOTIFY changed)
    Q_PROPERTY(bool dataplaneRunning READ dataplaneRunning NOTIFY changed)
    Q_PROPERTY(QString dataplaneVersion READ dataplaneVersion NOTIFY changed)
    Q_PROPERTY(QString lastApplyError READ lastApplyError NOTIFY changed)
    Q_PROPERTY(QStringList foreignTun READ foreignTun NOTIFY changed)
    Q_PROPERTY(bool closeOnSwitch READ closeOnSwitch NOTIFY changed)
    Q_PROPERTY(bool serviceRole READ serviceRole NOTIFY changed)
    Q_PROPERTY(bool roleKnown READ roleKnown NOTIFY changed)
    Q_PROPERTY(QString roleSummary READ roleSummary NOTIFY changed)
    Q_PROPERTY(QStringList roleTakeoverText READ roleTakeoverText NOTIFY changed)
public:
    explicit ClientStatus(QObject *parent = nullptr) : QObject(parent) {}

    void set(const api::Status &s);
    void invalidate();
    const api::Status &value() const { return m_s; }

    bool valid() const { return m_s.valid; }
    quint64 revision() const { return m_s.revision; }
    QString mode() const { return m_s.mode; }
    bool tunEnabled() const { return m_s.tunEnabled; }
    bool tunAvailable() const { return m_s.tunAvailable; }
    QString tunReason() const { return m_s.tunReason; }
    QString tunReasonText() const { return reasonText(m_s.tunReason, m_s.foreignTun); }
    QString tunBypassReason() const { return m_s.tunBypassReason; }
    bool systemProxyEnabled() const { return m_s.systemProxyEnabled; }
    QString desktop() const { return m_s.desktop; }
    QString desktopText() const;
    QStringList bypass() const { return m_s.bypass; }
    int mixedPort() const { return m_s.mixedPort; }
    int socksPort() const { return m_s.socksPort; }
    int httpPort() const { return m_s.httpPort; }
    int sharedInboundPort() const { return m_s.sharedInboundPort; }
    int entryPort() const { return m_s.entryPort; }
    QString activeProfile() const { return m_s.activeProfile; }
    bool dataplaneRunning() const { return m_s.dataplaneRunning; }
    QString dataplaneVersion() const { return m_s.dataplaneVersion; }
    QString lastApplyError() const { return m_s.lastApplyError; }
    QStringList foreignTun() const { return m_s.foreignTun; }
    bool closeOnSwitch() const { return m_s.closeOnSwitch; }
    bool serviceRole() const { return m_s.role == QLatin1String("service"); }
    bool roleKnown() const { return !m_s.role.isEmpty(); }  // false: a daemon from before roles
    QString roleSummary() const { return m_s.roleSummary; }
    QStringList roleTakeoverText() const;

    // Human text for tun.reason (the code is what logic looks at).
    static QString reasonText(const QString &reason, const QStringList &foreign);

signals:
    void changed();

private:
    api::Status m_s;
};
