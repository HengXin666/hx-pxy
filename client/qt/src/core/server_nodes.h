// 节点 page backend (docs/CLIENT_UNIFY.md §7, U3): the daemon's own node pool through the server routes
// (/api/v1/subscriptions, /api/v1/nodes), next to the Verge-style profiles. Manual nodes are one inline source
// per add: pasted share links / Clash YAML, or an SSH server turned into a Mihomo `type: ssh` proxy.
// The pool can hold tens of thousands of nodes, so the page shows one row per source with its counts
// (GET /api/v1/nodes/sources) and lists nodes only for the opened source or a search, a page at a time.
#pragma once

#include <QJsonArray>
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
    // the opened source ("" none) and the search text; `nodes` lists what they select, `listTotal` its full size
    Q_PROPERTY(QString openSource READ openSource NOTIFY listChanged)
    Q_PROPERTY(QString search READ search WRITE setSearch NOTIFY listChanged)
    Q_PROPERTY(int listTotal READ listTotal NOTIFY listChanged)
    // nodes in the whole inventory (retired ones included), -1 when the daemon has no /nodes/sources
    Q_PROPERTY(int inventory READ inventory NOTIFY sourcesChanged)
public:
    // `main` is the profile API client; base URL and token are taken from it on every call.
    explicit ServerNodes(api::ApiClient *main, QObject *parent = nullptr);

    ServerNodeModel *nodes() const { return m_nodes; }
    QVariantList sources() const { return m_sources; }
    bool loading() const { return m_loading; }
    bool checking() const { return m_checking; }
    QString error() const { return m_error; }
    QString openSource() const { return m_open; }
    QString search() const { return m_search; }
    void setSearch(const QString &text);
    int listTotal() const { return m_listTotal; }
    int inventory() const { return m_inventory; }

    static constexpr int kPage = 200;
    // sources rows from GET /api/v1/subscriptions items and GET /api/v1/nodes/sources items (may be empty)
    static QVariantList sourceRows(const QJsonArray &subscriptions, const QJsonArray &counts);

    Q_INVOKABLE void refresh();
    Q_INVOKABLE void addLinks(const QString &name, const QString &text);
    // keys: name, host, port, user, password, privateKey
    Q_INVOKABLE void addSsh(const QVariantMap &form);
    Q_INVOKABLE void checkAll();
    Q_INVOKABLE void refreshSource(const QString &id);
    Q_INVOKABLE void removeSource(const QString &id);
    // opens a source's node list (closing the one open), or closes it when it is the open one
    Q_INVOKABLE void toggleSource(const QString &id);
    // the next page of the open list; no-op while one is loading or when all are loaded
    Q_INVOKABLE void loadMore();

    // The inline source text for one SSH server: a Clash document (JSON is YAML) with one `type: ssh` proxy.
    // Empty when host or user is missing or the port is out of range.
    static QString sshInline(const QVariantMap &form);

signals:
    void sourcesChanged();
    void busyChanged();
    void errorChanged();
    void listChanged();
    void added(bool ok, const QString &error);

private:
    void sync();
    void addInline(const QString &name, const QString &text);
    void setError(const QString &e);
    void loadSources();
    void loadPage(bool reset);

    api::ApiClient *m_main;
    api::ApiClient *m_api;
    ServerNodeModel *m_nodes;
    QVariantList m_sources;
    bool m_loading = false;
    bool m_checking = false;
    QString m_error;
    QJsonArray m_subscriptions, m_counts;
    QString m_open, m_search;
    int m_listTotal = 0;
    int m_inventory = -1;
    int m_seq = 0;          // drops answers for a list that was replaced meanwhile
    bool m_paging = false;
};
