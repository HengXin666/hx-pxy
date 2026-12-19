// Live connections, updated by diffing each snapshot by id: removed rows are removed, new rows appended,
// changed rows get one dataChanged; the model is never reset per tick, so views keep scroll and delegates.
// See .agents/notes/implemented/feature/2026-12-19-qt-desktop-client.md
#pragma once

#include <QAbstractListModel>
#include <QHash>
#include <QList>
#include <QVariantMap>

#include "api/types.h"

class ConnectionModel : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(int count READ count NOTIFY countChanged)
    Q_PROPERTY(qint64 uploadTotal READ uploadTotal NOTIFY totalsChanged)
    Q_PROPERTY(qint64 downloadTotal READ downloadTotal NOTIFY totalsChanged)
public:
    enum Role {
        IdRole = Qt::UserRole + 1,
        HostRole,
        DestinationRole,
        NetworkRole,
        ProcessRole,
        RuleRole,       // "DOMAIN-SUFFIX google.com"
        RuleTypeRole,
        RulePayloadRole,
        ChainRole,      // group › node, outermost first
        UploadRole,
        DownloadRole,
        UpSpeedRole,
        DownSpeedRole,
        StartRole,
        UploadTextRole,
        DownloadTextRole,
        UpSpeedTextRole,
        DownSpeedTextRole,
        StartTextRole,
        ClassRole,      // direct | proxy | reject, by the final hop (chainClass)
        BrandRole,      // product mark of the host (brand::forHost, cached per host), or ""
    };
    Q_ENUM(Role)

    explicit ConnectionModel(QObject *parent = nullptr);

    int rowCount(const QModelIndex &parent = {}) const override;
    QVariant data(const QModelIndex &index, int role) const override;
    QHash<int, QByteArray> roleNames() const override;

    // Applies a full snapshot as an incremental diff.
    void apply(const api::ConnectionsSnapshot &snap);
    // Optimistic local removal after a successful DELETE; the next snapshot confirms it.
    void removeId(const QString &id);
    void clear();
    // One connection as the detail drawer shows it ({} when it is gone): every field, the chain outermost first
    // as `hops`, `start` in ms since the epoch, `brand`.
    Q_INVOKABLE QVariantMap get(const QString &id) const;

    const api::Connection &at(int row) const { return m_rows.at(row); }
    int count() const { return int(m_rows.size()); }
    qint64 uploadTotal() const { return m_upTotal; }
    qint64 downloadTotal() const { return m_downTotal; }

    static QString ruleText(const api::Connection &c);
    static QString chainText(const api::Connection &c);
    // CLIENT_API §3.4.1: the final hop (chains[0]) DIRECT -> direct, REJECT* -> reject, a node -> proxy
    static QString chainClass(const QStringList &chains);
    static QString ruleShort(const QString &type);  // DOMAIN-SUFFIX -> 后缀, for the narrow table cell

signals:
    void countChanged();
    void totalsChanged();
    void applied();  // after every snapshot (the drawer re-reads its one row)

private:
    void reindex(int from = 0);

    QList<api::Connection> m_rows;
    QHash<QString, int> m_index;  // id -> row
    qint64 m_upTotal = 0, m_downTotal = 0;
};
