// 中转 / 入口 page, proxy services and shared inbound (docs/CLIENT_UNIFY.md §7): the daemon's listeners
// (/api/v1/listeners) with their group, protocol, port, auth and a loopback / LAN switch; the shared inbound of
// /api/v1/settings (username -> group on one port); and per service the copied `export http_proxy=…`, Clash
// subscription, Docker address (/listeners/{id}/docker-access) and share-token reset. Clipboard writes go out as
// copy() so QML hands them to backend.copyText and tests read them from a spy.
#pragma once

#include <functional>

#include <QHash>
#include <QJsonArray>
#include <QJsonObject>
#include <QObject>
#include <QUrl>

#include "models/keyed_row_model.h"

namespace api { class ApiClient; }

class ServerRelay : public QObject {
    Q_OBJECT
    Q_PROPERTY(KeyedRowModel *services READ services CONSTANT)
    Q_PROPERTY(bool sharedOn READ sharedOn NOTIFY stateChanged)
    Q_PROPERTY(QString sharedAddress READ sharedAddress NOTIFY stateChanged)
    Q_PROPERTY(bool sharedLan READ sharedLan NOTIFY stateChanged)
    Q_PROPERTY(int lanCount READ lanCount NOTIFY stateChanged)  // dedicated services open to the LAN
    Q_PROPERTY(bool loading READ loading NOTIFY loadingChanged)
    Q_PROPERTY(QString error READ error NOTIFY errorChanged)
public:
    explicit ServerRelay(api::ApiClient *main, QObject *parent = nullptr);

    KeyedRowModel *services() const { return m_services; }
    bool sharedOn() const { return m_shared.value("on").toBool(); }
    QString sharedAddress() const { return m_shared.value("address").toString(); }
    bool sharedLan() const { return m_shared.value("lan").toBool(); }
    int lanCount() const { return m_lanCount; }
    bool loading() const { return m_pending > 0; }
    QString error() const { return m_error; }

    Q_INVOKABLE void refresh();
    // The confirm text before a switch to LAN, or empty when the switch is refused (result() says why).
    Q_INVOKABLE QString lanRisk(const QString &id) const;
    Q_INVOKABLE QString sharedLanRisk() const;
    Q_INVOKABLE void setLan(const QString &id, bool lan);
    Q_INVOKABLE void setSharedLan(bool lan);
    Q_INVOKABLE void copyExport(const QString &id);
    Q_INVOKABLE void copyUri(const QString &id);
    Q_INVOKABLE void copyClash(const QString &id);
    Q_INVOKABLE void copyDocker(const QString &id);
    Q_INVOKABLE void createDocker(const QString &id);
    Q_INVOKABLE void rotateShare(const QString &id);

    // Reply bodies -> state; public so tests drive them without a daemon.
    void applySettings(const QJsonObject &settings);
    void applyListeners(const QJsonArray &items, const QJsonArray &groups, const QJsonArray &nodes);
    void applyShare(const QString &id, const QString &exportText);
    QJsonObject listener(const QString &id) const { return m_raw.value(id); }
    // the copy for one docker-access answer: the URL, or dockerPlan() / result() when it is not ready
    void applyDocker(const QString &id, const QJsonObject &assessment);

signals:
    void stateChanged();
    void loadingChanged();
    void errorChanged();
    void copy(const QString &text, const QString &what);
    void result(const QString &text, bool error);
    // needs_entry: the plan to confirm; createDocker(id) carries it out
    void dockerPlan(const QString &id, const QString &text);

private:
    void sync();
    void begin();
    void end();
    void setError(const QString &e);
    void rebuild();
    // the share export's credential line for a listener, cached until the next refresh or rotation
    void withUri(const QString &id, const QString &sharePath, std::function<void(const QUrl &)> then);

    api::ApiClient *m_main;
    api::ApiClient *m_api;
    api::ApiClient *m_pub;  // /sub/<token>: outside /api/v1
    KeyedRowModel *m_services;
    QJsonObject m_settings;
    QVariantMap m_shared;
    QJsonArray m_listeners;
    QHash<QString, QJsonObject> m_raw;
    QHash<QString, QString> m_groupNames;
    QHash<QString, QString> m_nodeNames;
    QHash<QString, QUrl> m_uris;
    QHash<QString, QJsonObject> m_plans;
    int m_lanCount = 0;
    int m_pending = 0;
    QString m_error;
};
