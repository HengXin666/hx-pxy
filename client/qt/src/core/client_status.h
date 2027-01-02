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
    Q_PROPERTY(QString switchClose READ switchClose NOTIFY changed)  // smart | all | off
    Q_PROPERTY(bool blockPCDN READ blockPCDN NOTIFY changed)
    Q_PROPERTY(bool serviceRole READ serviceRole NOTIFY changed)
    Q_PROPERTY(bool roleKnown READ roleKnown NOTIFY changed)
    Q_PROPERTY(QString roleSummary READ roleSummary NOTIFY changed)
    Q_PROPERTY(QStringList roleTakeoverText READ roleTakeoverText NOTIFY changed)
    Q_PROPERTY(bool tunActive READ tunActive NOTIFY changed)
    Q_PROPERTY(bool systemProxyApplied READ systemProxyApplied NOTIFY changed)
    Q_PROPERTY(QString modeNotice READ modeNotice NOTIFY changed)
    // 概览 top line (OverviewConnectionCard): is this computer online through hx-pxy, and if not, why
    Q_PROPERTY(QString connection READ connection NOTIFY changed)
    Q_PROPERTY(QString connectionTone READ connectionTone NOTIFY changed)
    Q_PROPERTY(QString connectionTitle READ connectionTitle NOTIFY changed)
    Q_PROPERTY(QString connectionText READ connectionText NOTIFY changed)
    Q_PROPERTY(QString connectionAction READ connectionAction NOTIFY changed)
public:
    /* Whether traffic of this computer goes through hx-pxy now, from the facts in /status (tun.active,
       systemProxy.applied), not the switches. code: connected | service_role | no_profile | apply_error |
       dataplane_down | direct_mode | tun_down | system_proxy_not_applied | not_taken_over.
       action: what the one button does: add_profile | checkup | rule | system_proxy, or empty.
       连没连上说人话: 已连接 / 未连接 + 原因 + 一个按钮 (issue #192) */
    struct Connection {
        QString code, tone, title, text, action;
    };
    static Connection connectionOf(const api::Status &s);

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
    QString switchClose() const { return m_s.switchClose; }
    bool blockPCDN() const { return m_s.blockPCDN; }
    bool serviceRole() const { return m_s.role == QLatin1String("service"); }
    bool roleKnown() const { return !m_s.role.isEmpty(); }  // false: a daemon from before roles
    QString roleSummary() const { return m_s.roleSummary; }
    QStringList roleTakeoverText() const;
    bool tunActive() const { return m_s.tunActive; }
    bool systemProxyApplied() const { return m_s.systemProxyApplied; }
    QString modeNotice() const { return m_s.modeNotice; }
    QString connection() const { return connectionOf(m_s).code; }
    QString connectionTone() const { return connectionOf(m_s).tone; }
    QString connectionTitle() const { return connectionOf(m_s).title; }
    QString connectionText() const { return connectionOf(m_s).text; }
    QString connectionAction() const { return connectionOf(m_s).action; }

    // Human text for tun.reason (the code is what logic looks at).
    static QString reasonText(const QString &reason, const QStringList &foreign);
    static QString desktopName(const QString &desktop);

signals:
    void changed();

private:
    api::Status m_s;
};
