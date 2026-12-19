#include "models/connection_model.h"

#include "core/format.h"
#include "models/brand_match.h"

ConnectionModel::ConnectionModel(QObject *parent) : QAbstractListModel(parent) {}

int ConnectionModel::rowCount(const QModelIndex &parent) const { return parent.isValid() ? 0 : int(m_rows.size()); }

QString ConnectionModel::ruleText(const api::Connection &c) {
    return c.rulePayload.isEmpty() ? c.rule : c.rule + ' ' + c.rulePayload;
}

QString ConnectionModel::ruleShort(const QString &type) {
    static const QHash<QString, QString> names{
        {"DOMAIN-SUFFIX", "后缀"}, {"DOMAIN", "域名"},      {"DOMAIN-KEYWORD", "关键词"}, {"DOMAIN-REGEX", "正则"},
        {"IP-CIDR", "IP"},         {"IP-CIDR6", "IP"},      {"GEOIP", "GeoIP"},          {"GEOSITE", "GeoSite"},
        {"PROCESS-NAME", "进程"},  {"RULE-SET", "规则集"},  {"MATCH", "兜底"},
    };
    return names.value(type, type);
}

QString ConnectionModel::chainText(const api::Connection &c) {
    // The API lists the chain innermost first (node, then group); people read it group › node.
    QStringList r;
    r.reserve(c.chains.size());
    for (auto it = c.chains.crbegin(); it != c.chains.crend(); ++it) r << *it;
    return r.join(QStringLiteral(" › "));
}

QString ConnectionModel::chainClass(const QStringList &chains) {
    if (chains.isEmpty()) return QStringLiteral("direct");
    const QString hop = chains.first().trimmed().toUpper();
    if (hop == QLatin1String("DIRECT")) return QStringLiteral("direct");
    if (hop.startsWith(QLatin1String("REJECT"))) return QStringLiteral("reject");
    return QStringLiteral("proxy");
}

QVariant ConnectionModel::data(const QModelIndex &index, int role) const {
    if (!index.isValid() || index.row() >= m_rows.size()) return {};
    const auto &c = m_rows.at(index.row());
    switch (role) {
    case IdRole: return c.id;
    case HostRole: return c.host.isEmpty() ? c.destination : c.host;
    case DestinationRole: return c.destination;
    case NetworkRole: return c.network;
    case ProcessRole: return c.process;
    case RuleRole: return ruleText(c);
    case RuleTypeRole: return ruleShort(c.rule);
    case RulePayloadRole: return c.rulePayload;
    case ChainRole: return chainText(c);
    case UploadRole: return c.upload;
    case DownloadRole: return c.download;
    case UpSpeedRole: return c.upSpeed;
    case DownSpeedRole: return c.downSpeed;
    case StartRole: return c.start;
    case UploadTextRole: return fmt::bytes(c.upload);
    case DownloadTextRole: return fmt::bytes(c.download);
    case UpSpeedTextRole: return c.upSpeed > 0 ? fmt::speed(c.upSpeed) : QStringLiteral("-");
    case DownSpeedTextRole: return c.downSpeed > 0 ? fmt::speed(c.downSpeed) : QStringLiteral("-");
    case StartTextRole: return c.start.toLocalTime().toString(QStringLiteral("HH:mm:ss"));
    case ClassRole: return chainClass(c.chains);
    case BrandRole: return brand::forHost(c.host.isEmpty() ? c.destination : c.host);
    default: return {};
    }
}

QHash<int, QByteArray> ConnectionModel::roleNames() const {
    return {{IdRole, "connId"},         {HostRole, "host"},
            {DestinationRole, "destination"}, {NetworkRole, "network"},
            {ProcessRole, "process"},   {RuleRole, "rule"},
            {RuleTypeRole, "ruleType"}, {RulePayloadRole, "rulePayload"},
            {ChainRole, "chain"},       {UploadRole, "upload"},
            {DownloadRole, "download"}, {UpSpeedRole, "upSpeed"},
            {DownSpeedRole, "downSpeed"}, {StartRole, "start"},
            {UploadTextRole, "uploadText"}, {DownloadTextRole, "downloadText"},
            {UpSpeedTextRole, "upSpeedText"}, {DownSpeedTextRole, "downSpeedText"},
            {StartTextRole, "startText"}, {ClassRole, "cls"},
            {BrandRole, "brand"}};
}

void ConnectionModel::reindex(int from) {
    for (int i = from; i < m_rows.size(); ++i) m_index.insert(m_rows.at(i).id, i);
}

void ConnectionModel::apply(const api::ConnectionsSnapshot &snap) {
    const int before = int(m_rows.size());
    QHash<QString, int> incoming;
    incoming.reserve(snap.items.size());
    for (int i = 0; i < snap.items.size(); ++i) incoming.insert(snap.items.at(i).id, i);

    // 1. Remove rows that disappeared, as contiguous ranges from the bottom up.
    bool removed = false;
    for (int row = int(m_rows.size()) - 1; row >= 0;) {
        if (incoming.contains(m_rows.at(row).id)) {
            --row;
            continue;
        }
        int first = row;
        while (first > 0 && !incoming.contains(m_rows.at(first - 1).id)) --first;
        beginRemoveRows({}, first, row);
        for (int i = first; i <= row; ++i) m_index.remove(m_rows.at(i).id);
        m_rows.remove(first, row - first + 1);
        endRemoveRows();
        removed = true;
        row = first - 1;
    }
    if (removed) {
        m_index.clear();
        reindex();
    }

    // 2. Update survivors in place; one dataChanged spanning the changed rows keeps signal traffic per tick O(1).
    int lo = -1, hi = -1;
    for (int row = 0; row < m_rows.size(); ++row) {
        const auto &next = snap.items.at(incoming.value(m_rows.at(row).id));
        if (m_rows.at(row) == next) continue;
        m_rows[row] = next;
        if (lo < 0) lo = row;
        hi = row;
    }
    if (lo >= 0) emit dataChanged(index(lo), index(hi));

    // 3. Append new connections in snapshot order.
    QList<int> fresh;
    for (int i = 0; i < snap.items.size(); ++i)
        if (!m_index.contains(snap.items.at(i).id)) fresh << i;
    if (!fresh.isEmpty()) {
        const int first = int(m_rows.size());
        beginInsertRows({}, first, first + int(fresh.size()) - 1);
        for (int i : fresh) m_rows << snap.items.at(i);
        reindex(first);
        endInsertRows();
    }

    if (m_rows.size() != before) emit countChanged();
    emit applied();
    if (snap.uploadTotal != m_upTotal || snap.downloadTotal != m_downTotal) {
        m_upTotal = snap.uploadTotal;
        m_downTotal = snap.downloadTotal;
        emit totalsChanged();
    }
}

void ConnectionModel::removeId(const QString &id) {
    const auto it = m_index.constFind(id);
    if (it == m_index.cend()) return;
    const int row = it.value();
    beginRemoveRows({}, row, row);
    m_rows.removeAt(row);
    m_index.remove(id);
    endRemoveRows();
    for (int i = row; i < m_rows.size(); ++i) m_index[m_rows.at(i).id] = i;
    emit countChanged();
    emit applied();
}

void ConnectionModel::clear() {
    if (m_rows.isEmpty()) return;
    beginResetModel();
    m_rows.clear();
    m_index.clear();
    endResetModel();
    emit countChanged();
}

QVariantMap ConnectionModel::get(const QString &id) const {
    const auto it = m_index.constFind(id);
    if (it == m_index.cend()) return {};
    const auto &c = m_rows.at(it.value());
    QStringList hops;
    for (auto h = c.chains.crbegin(); h != c.chains.crend(); ++h) hops << *h;
    const QString host = c.host.isEmpty() ? c.destination : c.host;
    return {{"connId", c.id},
            {"host", host},
            {"destination", c.destination},
            {"source", c.source},
            {"network", c.network},
            {"process", c.process},
            {"rule", c.rule},
            {"rulePayload", c.rulePayload},
            {"hops", hops},
            {"cls", chainClass(c.chains)},
            {"upload", c.upload},
            {"download", c.download},
            {"upSpeed", c.upSpeed},
            {"downSpeed", c.downSpeed},
            {"start", c.start.isValid() ? c.start.toMSecsSinceEpoch() : 0},
            {"startText", c.start.toLocalTime().toString(QStringLiteral("yyyy-MM-dd HH:mm:ss"))},
            {"brand", brand::forHost(host)}};
}
