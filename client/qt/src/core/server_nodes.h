// 节点 page backend (docs/CLIENT_UNIFY.md §7, U3): the daemon's own node pool through the server routes
// (/api/v1/subscriptions, /api/v1/nodes), next to the Verge-style profiles. Manual nodes are one inline source
// per add: pasted share links / Clash YAML, or an SSH server turned into a Mihomo `type: ssh` proxy.
#pragma once

#include <QObject>
#include <QVariantList>
#include <QVariantMap>

#include "models/server_node_model.h"

namespace api { class ApiClient; }

class ServerNodes : public QObject {
    Q_OBJECT
    Q_PROPERTY(ServerNodeModel *nodes READ nodes CONSTANT)
    Q_PROPERTY(QVariantList sources READ sources NOTIFY sourcesChanged)
    Q_PROPERTY(bool loading READ loading NOTIFY busyChanged)
    Q_PROPERTY(bool checking READ checking NOTIFY busyChanged)
    Q_PROPERTY(QString error READ error NOTIFY errorChanged)
public:
    // `main` is the profile API client; base URL and token are taken from it on every call.
    explicit ServerNodes(api::ApiClient *main, QObject *parent = nullptr);

    ServerNodeModel *nodes() const { return m_nodes; }
    QVariantList sources() const { return m_sources; }
    bool loading() const { return m_loading; }
    bool checking() const { return m_checking; }
    QString error() const { return m_error; }

    Q_INVOKABLE void refresh();
    Q_INVOKABLE void addLinks(const QString &name, const QString &text);
    // keys: name, host, port, user, password, privateKey
    Q_INVOKABLE void addSsh(const QVariantMap &form);
    Q_INVOKABLE void checkAll();
    Q_INVOKABLE void refreshSource(const QString &id);
    Q_INVOKABLE void removeSource(const QString &id);

    // The inline source text for one SSH server: a Clash document (JSON is YAML) with one `type: ssh` proxy.
    // Empty when host or user is missing or the port is out of range.
    static QString sshInline(const QVariantMap &form);

signals:
    void sourcesChanged();
    void busyChanged();
    void errorChanged();
    void added(bool ok, const QString &error);

private:
    void sync();
    void addInline(const QString &name, const QString &text);
    void setError(const QString &e);

    api::ApiClient *m_main;
    api::ApiClient *m_api;
    ServerNodeModel *m_nodes;
    QVariantList m_sources;
    bool m_loading = false;
    bool m_checking = false;
    QString m_error;
};
