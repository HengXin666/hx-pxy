#include "core/site_test.h"

#include <QUrl>

#include "core/app_settings.h"

using sitetest::Outcome;

SiteTester::SiteTester(AppSettings *settings, QObject *parent) : QAbstractListModel(parent), m_settings(settings) {
    QList<SiteItem> items = siteitems::defaults();
    if (m_settings) {
        m_timeoutMs = m_settings->siteTestTimeoutMs();
        const QByteArray stored = m_settings->siteTests();
        bool ok = false;
        if (!stored.isEmpty()) {
            const QList<SiteItem> parsed = siteitems::fromJson(stored, &ok);
            if (ok) items = parsed;
        }
    }
    for (const auto &it : items) m_rows.append(Row{it});
}

SiteTester::~SiteTester() {
    for (SiteProbe *p : std::as_const(m_running)) {
        p->disconnect(this);
        delete p;
    }
}

int SiteTester::rowCount(const QModelIndex &parent) const { return parent.isValid() ? 0 : int(m_rows.size()); }

QVariant SiteTester::data(const QModelIndex &index, int role) const {
    if (!index.isValid() || index.row() >= m_rows.size()) return {};
    const Row &r = m_rows.at(index.row());
    switch (role) {
    case IdRole: return r.item.id;
    case NameRole: return r.item.name;
    case UrlRole: return r.item.url;
    case HostRole: return QUrl(r.item.url).host();
    case BrandRole: return r.item.brand;
    case StateRole: return r.state;
    case DelayRole: return r.delay;
    case HttpStatusRole: return r.httpStatus;
    case ReasonRole: return r.reason;
    case DetailRole: return r.detail;
    case BusyRole: return r.busy;
    case TestedAtRole: return r.at;
    default: return {};
    }
}

QHash<int, QByteArray> SiteTester::roleNames() const {
    return {{IdRole, "itemId"},   {NameRole, "name"},     {UrlRole, "url"},
            {HostRole, "host"},   {BrandRole, "brand"},   {StateRole, "result"},
            {DelayRole, "delay"}, {HttpStatusRole, "httpStatus"}, {ReasonRole, "reason"},
            {DetailRole, "detail"}, {BusyRole, "busy"},   {TestedAtRole, "testedAt"}};
}

int SiteTester::okCount() const {
    int n = 0;
    for (const auto &r : m_rows) n += r.state == QLatin1String("ok");
    return n;
}

int SiteTester::testedCount() const {
    int n = 0;
    for (const auto &r : m_rows) n += r.state != QLatin1String("idle");
    return n;
}

void SiteTester::setTimeoutMs(int ms) {
    ms = qBound(1000, ms, 30000);
    if (ms == m_timeoutMs) return;
    m_timeoutMs = ms;
    if (m_settings) m_settings->setSiteTestTimeoutMs(ms);
    emit timeoutMsChanged();
}

void SiteTester::setViaProxy(bool on) {
    if (on == m_viaProxy) return;
    m_viaProxy = on;
    emit routeChanged();
}

void SiteTester::setProxy(const QString &host, int port, QNetworkProxy::ProxyType type) {
    if (host == m_proxy.hostName() && port == m_proxy.port() && type == m_proxy.type()) return;
    m_proxy = QNetworkProxy(type, host, quint16(qBound(0, port, 65535)));
    emit routeChanged();
}

bool SiteTester::customized() const { return items() != siteitems::defaults(); }

QList<SiteItem> SiteTester::items() const {
    QList<SiteItem> out;
    out.reserve(m_rows.size());
    for (const auto &r : m_rows) out.append(r.item);
    return out;
}

int SiteTester::rowOf(const QString &id) const {
    for (int i = 0; i < m_rows.size(); ++i)
        if (m_rows.at(i).item.id == id) return i;
    return -1;
}

void SiteTester::touch(int row) { emit dataChanged(index(row), index(row)); }

// --- running ---

void SiteTester::test(int row) {
    if (row < 0 || row >= m_rows.size()) return;
    enqueue(row);
    pump();
}

void SiteTester::testAll() {
    for (int i = 0; i < m_rows.size(); ++i) enqueue(i);
    pump();
}

void SiteTester::enqueue(int row) {
    Row &r = m_rows[row];
    if (r.busy) return;  // already queued or in flight
    r.busy = true;
    m_queue.append(r.item.id);
    touch(row);
    emit progressChanged();
}

void SiteTester::pump() {
    if (m_pumping) return;  // onResult of a "noproxy" item calls back in
    m_pumping = true;
    bool inline_ = false;
    while (m_running.size() < m_concurrency && !m_queue.isEmpty()) {
        const QString id = m_queue.takeFirst();
        const int row = rowOf(id);
        if (row < 0) continue;
        const bool noProxy = m_viaProxy && m_proxy.port() == 0;
        if (noProxy) {
            onResult(id, {Outcome::Fail, 0, 0, QStringLiteral("noproxy"), {}});
            inline_ = true;
            continue;
        }
        auto *probe = new SiteProbe(QUrl(m_rows.at(row).item.url),
                                    m_viaProxy ? m_proxy : QNetworkProxy(QNetworkProxy::NoProxy), m_timeoutMs, this);
        m_running.insert(id, probe);
        connect(probe, &SiteProbe::finished, this, [this, id](const sitetest::Result &r) { onResult(id, r); });
        probe->start();
    }
    m_pumping = false;
    if (inline_ && m_running.isEmpty() && m_queue.isEmpty()) emit allFinished();
}

void SiteTester::onResult(const QString &id, const sitetest::Result &res) {
    if (SiteProbe *p = m_running.take(id)) p->deleteLater();
    const int row = rowOf(id);
    if (row >= 0) {
        Row &r = m_rows[row];
        r.busy = false;
        if (res.outcome != Outcome::Canceled) {  // a canceled test keeps the previous result
            r.state = res.outcome == Outcome::Ok ? QStringLiteral("ok")
                    : res.outcome == Outcome::Timeout ? QStringLiteral("timeout") : QStringLiteral("fail");
            r.delay = res.ms;
            r.httpStatus = res.httpStatus;
            r.reason = res.reason;
            r.detail = res.detail;
            r.at = QDateTime::currentDateTime();
            emit resultsChanged();
        }
        touch(row);
    }
    emit progressChanged();
    if (m_pumping) return;
    pump();
    if (m_running.isEmpty() && m_queue.isEmpty()) emit allFinished();
}

void SiteTester::cancel() {
    const QStringList queued = m_queue;
    m_queue.clear();
    for (const QString &id : queued) {
        const int row = rowOf(id);
        if (row < 0) continue;
        m_rows[row].busy = false;
        touch(row);
    }
    const QStringList flying = m_running.keys();
    for (const QString &id : flying) abortRow(id);
    emit progressChanged();
}

void SiteTester::abortRow(const QString &id) {
    m_queue.removeAll(id);
    if (SiteProbe *p = m_running.value(id)) p->cancel();  // reports Canceled through onResult
}

// --- editing ---

bool SiteTester::add(const QString &name, const QString &url, const QString &brand) {
    if (name.trimmed().isEmpty() || !siteitems::validUrl(url)) return false;
    const int row = int(m_rows.size());
    beginInsertRows({}, row, row);
    m_rows.append(Row{{siteitems::newId(), name.trimmed(), url.trimmed(), brand.trimmed()}});
    endInsertRows();
    persist();
    emit countChanged();
    return true;
}

bool SiteTester::update(int row, const QString &name, const QString &url, const QString &brand) {
    if (row < 0 || row >= m_rows.size() || name.trimmed().isEmpty() || !siteitems::validUrl(url)) return false;
    Row &r = m_rows[row];
    const bool urlChanged = r.item.url != url.trimmed();
    r.item.name = name.trimmed();
    r.item.url = url.trimmed();
    r.item.brand = brand.trimmed();
    if (urlChanged) {
        abortRow(r.item.id);
        Row &fresh = m_rows[row];  // abortRow may have touched the row
        fresh.state = QStringLiteral("idle");
        fresh.delay = fresh.httpStatus = 0;
        fresh.reason.clear();
        fresh.detail.clear();
        fresh.busy = false;
        emit resultsChanged();
    }
    touch(row);
    persist();
    emit countChanged();  // customized
    emit progressChanged();
    return true;
}

void SiteTester::remove(int row) {
    if (row < 0 || row >= m_rows.size()) return;
    const QString id = m_rows.at(row).item.id;
    const bool hadResult = m_rows.at(row).state != QLatin1String("idle");
    abortRow(id);
    beginRemoveRows({}, row, row);
    m_rows.removeAt(row);
    endRemoveRows();
    persist();
    emit countChanged();
    emit progressChanged();
    if (hadResult) emit resultsChanged();
}

void SiteTester::move(int from, int to) {
    if (from < 0 || from >= m_rows.size() || to < 0 || to >= m_rows.size() || from == to) return;
    // beginMoveRows wants the destination as the row it is inserted before
    if (!beginMoveRows({}, from, from, {}, to > from ? to + 1 : to)) return;
    m_rows.move(from, to);
    endMoveRows();
    persist();
    emit countChanged();
}

void SiteTester::restoreDefaults() {
    cancel();
    beginResetModel();  // the whole list is replaced: a reset is the honest signal here
    m_rows.clear();
    for (const auto &it : siteitems::defaults()) m_rows.append(Row{it});
    endResetModel();
    if (m_settings) m_settings->setSiteTests({});
    emit countChanged();
    emit resultsChanged();
}

void SiteTester::persist() {
    if (!m_settings) return;
    m_settings->setSiteTests(customized() ? siteitems::toJson(items()) : QByteArray());
}

// --- screenshot ---

void SiteTester::seedDemo() {
    static const QHash<QString, int> ms{{"google", 118}, {"youtube", 142}, {"github", 236}, {"chatgpt", 412},
                                        {"claude", 388}, {"gemini", 167}, {"telegram", 274}, {"x", 309},
                                        {"cloudflare", 96}, {"bilibili", 38}, {"baidu", 27}, {"apple", 154},
                                        {"microsoft", 201}, {"steam", 563}, {"spotify", 245}};
    const QDateTime now = QDateTime::currentDateTime();
    for (int i = 0; i < m_rows.size(); ++i) {
        Row &r = m_rows[i];
        r.at = now;
        r.busy = false;
        if (r.item.id == QLatin1String("netflix")) {
            r.state = QStringLiteral("timeout");
            r.reason = QStringLiteral("timeout");
        } else if (ms.contains(r.item.id)) {
            r.state = QStringLiteral("ok");
            r.delay = ms.value(r.item.id);
            r.httpStatus = 200;
        }
        if (r.item.id == QLatin1String("spotify")) {
            r.state = QStringLiteral("fail");
            r.reason = QStringLiteral("closed");
            r.delay = r.httpStatus = 0;
        }
        if (r.item.id == QLatin1String("steam")) r.busy = true;  // shows the testing state
    }
    if (!m_rows.isEmpty()) emit dataChanged(index(0), index(int(m_rows.size()) - 1));
    emit resultsChanged();
}
