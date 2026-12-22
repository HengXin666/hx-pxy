// 端口映射 page rows (docs/CLIENT_API.md §3.8): GET /forwards items -> the QVariantMap rows KeyedRowModel shows, the
// POST / PUT bodies of the edit dialog and the enable switch, the error text of the forward codes, and the systemd
// adoption scan and results. Pure functions, testable without a daemon.
#pragma once

#include <QJsonArray>
#include <QJsonObject>
#include <QString>
#include <QStringList>
#include <QVariantMap>

namespace forwardrows {

// GET /forwards item -> id, name, target, identity, localHost, localPort, remoteHost, remotePort, enabled, note,
// adoptedUnit, localAddress, remoteAddress ("127.0.0.1:8787"), status (stopped | starting | running | failed),
// stateText, healthy, lastError, restarts, detailText (the status line under the addresses).
QVariantMap row(const QJsonObject &view);

// status.state -> what the dot says: 运行中 / 连接中 / 失败 / 已关闭.
QString stateText(const QString &state);
// "[::1]:8787" for IPv6 hosts, "host:port" otherwise.
QString hostPort(const QString &host, int port);

// The edit dialog's fields: name, target, identity, localHost, localPort, remotePort, remoteHost, note (strings).
// Why the form cannot be sent, or empty; the daemon validates again.
QString formError(const QVariantMap &form);
// POST / PUT body from the form. `enabled` is left out (create: on, update: unchanged).
QJsonObject body(const QVariantMap &form);
// PUT body that keeps a row as it is and sets enabled: the switch on each row.
QJsonObject toggleBody(const QVariantMap &row, bool enabled);
// The dialog's fields filled from a row (编辑).
QVariantMap formOf(const QVariantMap &row);

// forward_port_taken / too_many_forwards / invalid_request -> Chinese text; the rest via errtext.
QString errorText(const QString &code, const QString &message);

// POST /forwards/import-systemd -> what the adoption banner offers.
struct Scan {
    int actionable = 0;     // the daemon's count: supported and (active or enabled at login)
    QStringList units;      // those units, in the daemon's order: what 一键接管 sends
    QStringList names;      // "vm-fwd-18787 (127.0.0.1:18787 → loli@192.0.2.10)", for the banner text
    int unsupported = 0;    // units hx-pxy cannot reproduce (-R, -D, several -L, ...)
};
Scan scan(const QJsonObject &reply);

// POST /forwards/adopt-systemd results -> the banner's text after 接管; error is true when any unit failed.
struct AdoptSummary {
    int adopted = 0;
    int failed = 0;
    QString text;
    bool error = false;
};
AdoptSummary adoptSummary(const QJsonArray &results);

}  // namespace forwardrows
