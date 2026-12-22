#include "core/client_forwards.h"

#include <QJsonDocument>

#include "api/api_client.h"
#include "api/event_stream.h"
#include "core/error_text.h"
#include "models/forward_rows.h"

using api::ApiClient;
using api::Reply;

/**
 * 端口映射页: 列表与状态只来自守护进程 (GET 一次, 之后 SSE forwards 整表替换), 写带 If-Match
 * .agents/notes/implemented/feature/2026-12-22-client-port-forwards-page.md
 */
ClientForwards::ClientForwards(ApiClient *main, QObject *parent)
    : QObject(parent),
      m_api(main),
      m_stream(new api::EventStream(main, {"forwards"}, this)),
      m_rows(new KeyedRowModel({"id", "name", "target", "identity", "localHost", "localPort", "remoteHost", "remotePort",
                                "enabled", "note", "adoptedUnit", "localAddress", "remoteAddress", "status", "stateText",
                                "healthy", "lastError", "restarts", "detailText", "busy"},
                               this)) {
    connect(m_stream, &api::EventStream::event, this, &ClientForwards::applyEvent);
    connect(m_stream, &api::EventStream::connectedChanged, this, &ClientForwards::liveChanged);
    connect(m_stream, &api::EventStream::failed, this, [this](const QString &code, const QString &) {
        // an older daemon rejects the topic (400 unknown topic): stop retrying; GET /forwards says why
        if (code == QLatin1String("invalid_request") || code == QLatin1String("bad_request") || code == QLatin1String("http_400"))
            m_stream->stop();
    });
}

ClientForwards::~ClientForwards() { m_stream->stop(); }

bool ClientForwards::live() const { return m_stream->connected(); }

void ClientForwards::setActive(bool on) {
    if (on == m_active) return;
    m_active = on;
    emit activeChanged();
    if (on) {
        refresh();
        m_stream->start();
    } else {
        m_stream->stop();
    }
}

void ClientForwards::begin() {
    if (m_pending++ == 0) {
        emit loadingChanged();
    }
}

void ClientForwards::end() {
    if (--m_pending == 0) {
        emit loadingChanged();
    }
}

void ClientForwards::setError(const QString &e) {
    if (e == m_error) return;
    m_error = e;
    emit errorChanged();
}

int ClientForwards::countStatus(const char *status) const {
    int n = 0;
    for (const auto &r : m_rows->rows()) n += r.value("status").toString() == QLatin1String(status);
    return n;
}

void ClientForwards::refresh() {
    begin();
    m_api->get(QStringLiteral("/forwards"), this, [this](const Reply &r) {
        end();
        if (r.status == 404) return setError(QStringLiteral("守护进程版本过旧, 还没有端口映射 (/api/v1/client/forwards)"));
        if (!r.ok()) return setError(errtext::forCode(r.code, r.message));
        setError({});
        applyList(r.json().object());
        scanUnits();
    });
}

void ClientForwards::scanUnits() {
    m_api->sendJson("POST", QStringLiteral("/forwards/import-systemd"), QJsonDocument(QJsonObject{}), this,
                    [this](const Reply &r) {
                        if (r.ok()) applyScan(r.json().object());
                    },
                    false);
}

void ClientForwards::applyEvent(const QByteArray &name, const QByteArray &data) {
    const QJsonObject o = QJsonDocument::fromJson(data).object();
    if (name == "forwards") {
        applyList(o);
        setError({});
    } else if (name == "state") {
        // every stream opens with state; it may only move the revision forward (Backend's stream owns it)
        const quint64 rev = quint64(o.value("revision").toDouble());
        if (rev > m_api->revision()) m_api->setRevision(rev);
    }
}

void ClientForwards::applyList(const QJsonObject &list) {
    m_items.clear();
    for (const auto &v : list.value("forwards").toArray()) m_items << v.toObject();
    QSet<QString> ids;
    for (const auto &item : std::as_const(m_items)) ids.insert(item.value("id").toString());
    m_busy.intersect(ids);
    rebuild();
}

void ClientForwards::applyView(const QJsonObject &view) {
    const QString id = view.value("id").toString();
    for (auto &item : m_items) {
        if (item.value("id").toString() == id) {
            item = view;
            return rebuild();
        }
    }
    m_items << view;
    rebuild();
}

void ClientForwards::rebuild() {
    QList<QVariantMap> rows;
    for (const auto &item : std::as_const(m_items)) {
        QVariantMap row = forwardrows::row(item);
        row.insert("busy", m_busy.contains(row.value("id").toString()));
        rows << row;
    }
    m_rows->replace(rows);
    emit rowsChanged();
}

void ClientForwards::setBusy(const QString &id, bool busy) {
    if (busy) m_busy.insert(id); else m_busy.remove(id);
    m_rows->patch(id, {{"busy", busy}});
}

void ClientForwards::applyScan(const QJsonObject &reply) {
    const forwardrows::Scan s = forwardrows::scan(reply);
    m_adoptUnits = s.units;
    m_adoptNames = s.names;
    m_adoptUnsupported = s.unsupported;
    emit adoptChanged();
}

QString ClientForwards::failure(const Reply &r) {
    if (r.code == QLatin1String("revision_conflict")) refresh();
    return forwardrows::errorText(r.code, r.message);
}

QString ClientForwards::formError(const QVariantMap &form) const { return forwardrows::formError(form); }

QVariantMap ClientForwards::formOf(const QString &id) const {
    const int row = m_rows->rowOf(id);
    return row < 0 ? QVariantMap() : forwardrows::formOf(m_rows->at(row));
}

void ClientForwards::save(const QString &id, const QVariantMap &form) {
    if (const QString e = forwardrows::formError(form); !e.isEmpty()) {
        emit saved(false, e);
        return;
    }
    const bool create = id.isEmpty();
    m_api->sendJson(create ? "POST" : "PUT", create ? QStringLiteral("/forwards") : QStringLiteral("/forwards/") + ApiClient::seg(id),
                    QJsonDocument(forwardrows::body(form)), this, [this, create](const Reply &r) {
                        if (!r.ok()) {
                            emit saved(false, failure(r));
                            return;
                        }
                        applyView(r.json().object());
                        emit saved(true, {});
                        emit result(create ? QStringLiteral("已添加端口映射") : QStringLiteral("已保存"), false);
                    });
}

void ClientForwards::setEnabled(const QString &id, bool on) {
    const int row = m_rows->rowOf(id);
    if (row < 0) return;
    setBusy(id, true);
    m_api->sendJson("PUT", QStringLiteral("/forwards/") + ApiClient::seg(id),
                    QJsonDocument(forwardrows::toggleBody(m_rows->at(row), on)), this, [this, id](const Reply &r) {
                        setBusy(id, false);
                        if (!r.ok()) {
                            rebuild();  // the switch goes back to what the daemon has
                            emit result(failure(r), true);
                            return;
                        }
                        applyView(r.json().object());
                    });
}

void ClientForwards::restart(const QString &id) {
    setBusy(id, true);
    m_api->sendJson("POST", QStringLiteral("/forwards/%1/restart").arg(ApiClient::seg(id)), QJsonDocument(QJsonObject{}), this,
                    [this, id](const Reply &r) {
                        setBusy(id, false);
                        if (!r.ok()) {
                            emit result(failure(r), true);
                            return;
                        }
                        applyView(r.json().object());
                        emit result(QStringLiteral("已重启 ssh"), false);
                    },
                    false);
}

void ClientForwards::remove(const QString &id) {
    setBusy(id, true);
    m_api->del(QStringLiteral("/forwards/") + ApiClient::seg(id), this, [this, id](const Reply &r) {
        setBusy(id, false);
        if (!r.ok() && r.status != 404) {
            emit result(failure(r), true);
            return;
        }
        m_items.removeIf([&id](const QJsonObject &o) { return o.value("id").toString() == id; });
        rebuild();
        emit result(QStringLiteral("已删除"), false);
        scanUnits();  // a deleted adopted forward's unit is offered again
    });
}

void ClientForwards::adopt() {
    if (m_adopting || m_adoptUnits.isEmpty()) return;
    m_adopting = true;
    m_adoptResult.clear();
    emit adoptChanged();
    QJsonArray units;
    for (const QString &u : std::as_const(m_adoptUnits)) units.append(u);
    m_api->sendJson("POST", QStringLiteral("/forwards/adopt-systemd"), QJsonDocument(QJsonObject{{"units", units}}), this,
                    [this](const Reply &r) {
                        m_adopting = false;
                        if (!r.ok()) {
                            m_adoptResult = failure(r);
                            m_adoptResultError = true;
                        } else {
                            const auto summary = forwardrows::adoptSummary(r.json().object().value("results").toArray());
                            m_adoptResult = summary.text;
                            m_adoptResultError = summary.error;
                        }
                        emit adoptChanged();
                        refresh();  // the list (the stream also pushes it) and a fresh scan
                    });
}

void ClientForwards::dismissAdoptResult() {
    if (m_adoptResult.isEmpty()) return;
    m_adoptResult.clear();
    m_adoptResultError = false;
    emit adoptChanged();
}

void ClientForwards::release(const QString &id) {
    setBusy(id, true);
    m_api->sendJson("POST", QStringLiteral("/forwards/%1/release-systemd").arg(ApiClient::seg(id)), QJsonDocument(QJsonObject{}),
                    this, [this, id](const Reply &r) {
                        setBusy(id, false);
                        if (!r.ok()) {
                            emit result(failure(r), true);
                            return;
                        }
                        emit result(QStringLiteral("已交还给 systemd 单元"), false);
                        refresh();
                    });
}
