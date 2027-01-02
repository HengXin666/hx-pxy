// 智能选配 (docs/CLIENT_API.md §3.15, #254): the purpose × region slots of GET /smart-pick, each with its current
// pick, the score breakdown (延迟 / 网速 / 纯净), the reason of the last round, a pending challenger, the last switch
// and whether the user's hand pick pins the group. A slot is switched on or off (PUT /smart-pick/slots/{id}; turning
// one on turns off the other regions of the same purpose, so the list is read again after every write) and a pinned
// group is released with POST .../unpin. Parsing is static and unit-tested (tests/test_smart_pick.cpp).
#pragma once

#include <QDateTime>
#include <QJsonObject>
#include <QObject>
#include <QPointer>
#include <QVariantList>
#include <QVariantMap>

namespace api {
class ApiClient;
}

class SmartPick : public QObject {
    Q_OBJECT
    // [{purpose, purposeLabel, group, enabledRegion, pinned, slots: [<row>]}], in the daemon's order
    Q_PROPERTY(QVariantList purposes READ purposes NOTIFY changed)
    Q_PROPERTY(int slotCount READ slotCount NOTIFY changed)
    Q_PROPERTY(int enabledCount READ enabledCount NOTIFY changed)
    // "延迟 35% · 网速 40% · 纯净 25% · 高 20% 且连续 2 轮才换 · 每轮 4 个槽"
    Q_PROPERTY(QString rulesText READ rulesText NOTIFY changed)
    Q_PROPERTY(QString nextText READ nextText NOTIFY changed)  // "下一轮约 12 分钟后" or ""
    Q_PROPERTY(bool loading READ loading NOTIFY stateChanged)
    Q_PROPERTY(QString busy READ busy NOTIFY stateChanged)  // the slot id being written, "" none
    Q_PROPERTY(QString error READ error NOTIFY stateChanged)
    Q_PROPERTY(bool loaded READ loaded NOTIFY changed)
public:
    explicit SmartPick(api::ApiClient *api, QObject *parent = nullptr);

    QVariantList purposes() const { return m_purposes; }
    int slotCount() const { return m_slotCount; }
    int enabledCount() const { return m_enabledCount; }
    QString rulesText() const { return m_rules; }
    QString nextText() const;
    bool loading() const { return m_loading; }
    QString busy() const { return m_busy; }
    QString error() const { return m_error; }
    bool loaded() const { return m_loaded; }

    Q_INVOKABLE void refresh();
    Q_INVOKABLE void setEnabled(const QString &id, bool on);
    Q_INVOKABLE void unpin(const QString &id);

    // One slot as the page shows it: the daemon's fields plus reasonText, scoreRows, pendingText, lastSwitchText.
    static QVariantMap slotRow(const QJsonObject &slot, const QDateTime &now);
    // A §3.15 breakdown: {node, total (0..100), delayText, speedText, bandText, parts: [{label, weight, value}]}
    static QVariantMap breakdown(const QJsonObject &b, const QJsonObject &weights);
    static QString reasonText(const QString &reason);
    static QString bandText(const QString &band);
    static QString agoText(const QDateTime &at, const QDateTime &now);
    // Shows a GET /smart-pick answer; public for tests.
    void apply(const QJsonObject &view, const QDateTime &now = QDateTime::currentDateTimeUtc());

signals:
    void changed();
    void stateChanged();
    // a write finished: what it did, for a toast
    void done(const QString &message, bool error);

private:
    void write(const QString &id, const QByteArray &method, const QString &path, const QJsonObject &body,
               const QString &okText);
    void setError(const QString &e);

    QPointer<api::ApiClient> m_api;
    QVariantList m_purposes;
    int m_slotCount = 0, m_enabledCount = 0;
    QString m_rules;
    QDateTime m_nextAt;
    bool m_loading = false, m_loaded = false;
    QString m_busy, m_error;
};
