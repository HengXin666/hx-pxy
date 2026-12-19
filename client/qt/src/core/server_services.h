// 中转 page, creating and editing a proxy service (docs/CLIENT_UNIFY.md §7 中转): one call makes a group and its
// listener (POST /api/v1/proxy-services), reuses a residential channel's group, or pins one node; an edit writes
// both back (PUT /api/v1/proxy-services/{group_id}). Loads what the dialog chooses from (subscriptions with their
// source class, nodes, residential channels, groups, listeners, the shared inbound) when it opens. Forms, checks and
// bodies are models/service_form.h; the 中转 page refreshes its rows on saved().
#pragma once

#include <QHash>
#include <QJsonArray>
#include <QJsonObject>
#include <QObject>
#include <QVariantList>

namespace api { class ApiClient; }

class ServerServices : public QObject {
    Q_OBJECT
    Q_PROPERTY(bool loading READ loading NOTIFY loadingChanged)
    Q_PROPERTY(QString error READ error NOTIFY loaded)
    Q_PROPERTY(QVariantList subscriptions READ subscriptions NOTIFY loaded)  // id, name, classText
    Q_PROPERTY(QVariantList channels READ channels NOTIFY loaded)            // id, name, groupId, enabled, detail
    Q_PROPERTY(QVariantList regions READ regions CONSTANT)                   // value, label
    Q_PROPERTY(bool shared READ shared NOTIFY loaded)
    Q_PROPERTY(QString sharedText READ sharedText NOTIFY loaded)
public:
    explicit ServerServices(api::ApiClient *main, QObject *parent = nullptr);

    bool loading() const { return m_pending > 0; }
    QString error() const { return m_error; }
    QVariantList subscriptions() const;
    QVariantList channels() const;
    QVariantList regions() const;
    bool shared() const { return m_shared.value("mode").toString() == QLatin1String("shared"); }
    QString sharedText() const;

    Q_INVOKABLE void load();
    // Nodes to pick from: those whose name contains `filter` (case-insensitive), at most `limit`, plus every id in
    // `keep` (the current selection). id, label (name · latency).
    Q_INVOKABLE QVariantList nodeChoices(const QString &filter, const QStringList &keep, int limit = 60) const;
    Q_INVOKABLE bool canEdit(const QString &listenerId) const;
    Q_INVOKABLE QVariantMap newForm() const;
    Q_INVOKABLE QVariantMap editForm(const QString &listenerId) const;
    // shape, label, detail, limit, regions, maxLatency, strategies, strategyLabels
    Q_INVOKABLE QVariantMap shape(const QVariantMap &form) const;
    Q_INVOKABLE int estimate(const QVariantMap &form) const;
    Q_INVOKABLE QString problem(const QVariantMap &form) const;
    Q_INVOKABLE int port(const QVariantMap &form) const;
    Q_INVOKABLE int publicPort(const QVariantMap &form) const;
    Q_INVOKABLE QString boundAddress(const QVariantMap &form) const;
    Q_INVOKABLE void save(const QVariantMap &form);

    // GET bodies -> state; public so tests drive them without a daemon.
    void applyAll(const QJsonObject &settings, const QJsonArray &subscriptions, const QJsonArray &nodes,
                  const QJsonArray &channels, const QJsonArray &groups, const QJsonArray &listeners);
    // the request save() sends for this form: method, path and body
    QJsonObject request(const QVariantMap &form) const;

signals:
    void loadingChanged();
    void loaded();
    void saved(bool ok, const QString &error);
    void result(const QString &text, bool error);

private:
    void begin();
    void end();

    api::ApiClient *m_main;
    api::ApiClient *m_api;
    QJsonObject m_shared;
    QJsonArray m_subs;
    QJsonArray m_nodes;
    QJsonArray m_channels;
    QHash<QString, QJsonObject> m_groups;
    QHash<QString, QJsonObject> m_listeners;
    QHash<QString, QString> m_classes;
    int m_pending = 0;
    QString m_error;
};
