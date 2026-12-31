// 被谁使用 on the 出口组 and 节点池 pages: GET /api/v1/client/usage?window=24h -> per Mihomo group and node name
// the consumers that went through it (live first, then the rest of the window), as NodeBoard consumer chips. Server
// groups compile under their own name and pool nodes as hx-node-<fingerprint[:16]>, so the pages look them up by
// those. This machine's daemon only: a remote server's traffic is not in the local ledger.
#pragma once

#include <QHash>
#include <QJsonObject>
#include <QObject>
#include <QStringList>
#include <QVariantList>

namespace api { class ApiClient; }

class UsedBy : public QObject {
    Q_OBJECT
    Q_PROPERTY(int revision READ revision NOTIFY changed)  // bind on it so lookups re-run after a refresh
    Q_PROPERTY(bool available READ available NOTIFY changed)
public:
    explicit UsedBy(api::ApiClient *client, QObject *parent = nullptr);

    int revision() const { return m_revision; }
    bool available() const { return m_available; }

    Q_INVOKABLE void refresh();
    // chips {key, kind, kindLabel, iconName, brand, label, process, user, caller, chainText, live}, at most `limit`
    Q_INVOKABLE QVariantList group(const QString &name, int limit = 6) const;
    Q_INVOKABLE QVariantList node(const QString &fingerprint, int limit = 4) const;
    Q_INVOKABLE int groupCount(const QString &name) const { return int(m_groups.value(name).keys.size()); }
    Q_INVOKABLE int nodeCount(const QString &fingerprint) const { return int(m_nodes.value(nodeName(fingerprint)).keys.size()); }

    // reply body -> state; public so tests drive it without a daemon
    void apply(const QByteArray &body);
    static QString nodeName(const QString &fingerprint);

signals:
    void changed();

private:
    // one group or node: its consumer keys, the `live` ones with traffic through it now first
    struct Flow {
        QStringList keys;
        int live = 0;
    };
    QVariantList chips(const Flow &flow, int limit) const;

    api::ApiClient *m_client;
    QJsonObject m_consumers;       // key -> consumer
    QHash<QString, Flow> m_groups;  // Mihomo group name -> flow
    QHash<QString, Flow> m_nodes;   // Mihomo node name -> flow
    bool m_available = false;
    bool m_busy = false;
    int m_revision = 0;
};
