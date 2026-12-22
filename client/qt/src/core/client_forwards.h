// 端口映射 page (docs/CLIENT_API.md §3.8): the SSH local forwards (ssh -N -L) this machine's hx-pxyd runs. The list
// and every status come from the daemon: GET /forwards once, then the SSE topic `forwards` (its own EventStream on the
// main ApiClient, open only while the page is on screen) replaces the rows. Writes carry the client revision
// (If-Match) like every other §3 write; restart and the systemd scan do not. Forwards belong to this machine: the
// client API is never routed to a remote, so the page is local only.
#pragma once

#include <QJsonArray>
#include <QJsonObject>
#include <QObject>
#include <QSet>
#include <QStringList>
#include <QVariantMap>

#include "models/keyed_row_model.h"

namespace api {
class ApiClient;
class EventStream;
struct Reply;
}  // namespace api

class ClientForwards : public QObject {
    Q_OBJECT
    Q_PROPERTY(KeyedRowModel *forwards READ forwards CONSTANT)
    // set by the page while it is visible: opens / closes the forwards event stream
    Q_PROPERTY(bool active READ active WRITE setActive NOTIFY activeChanged)
    Q_PROPERTY(bool live READ live NOTIFY liveChanged)
    Q_PROPERTY(bool loading READ loading NOTIFY loadingChanged)
    Q_PROPERTY(QString error READ error NOTIFY errorChanged)
    Q_PROPERTY(int runningCount READ runningCount NOTIFY rowsChanged)
    Q_PROPERTY(int failedCount READ failedCount NOTIFY rowsChanged)
    // systemd user units with an ssh -L that hx-pxyd can take over (POST /forwards/import-systemd)
    Q_PROPERTY(int adoptable READ adoptable NOTIFY adoptChanged)
    Q_PROPERTY(QStringList adoptNames READ adoptNames NOTIFY adoptChanged)
    Q_PROPERTY(int adoptUnsupported READ adoptUnsupported NOTIFY adoptChanged)
    Q_PROPERTY(bool adopting READ adopting NOTIFY adoptChanged)
    // what the last 一键接管 did (failures name the unit, the error and whether it was rolled back)
    Q_PROPERTY(QString adoptResult READ adoptResult NOTIFY adoptChanged)
    Q_PROPERTY(bool adoptResultError READ adoptResultError NOTIFY adoptChanged)
public:
    explicit ClientForwards(api::ApiClient *main, QObject *parent = nullptr);
    ~ClientForwards() override;

    KeyedRowModel *forwards() const { return m_rows; }
    bool active() const { return m_active; }
    void setActive(bool on);
    bool live() const;
    bool loading() const { return m_pending > 0; }
    QString error() const { return m_error; }
    int runningCount() const { return countStatus("running"); }
    int failedCount() const { return countStatus("failed"); }
    int adoptable() const { return m_adoptUnits.size(); }
    QStringList adoptNames() const { return m_adoptNames; }
    int adoptUnsupported() const { return m_adoptUnsupported; }
    bool adopting() const { return m_adopting; }
    QString adoptResult() const { return m_adoptResult; }
    bool adoptResultError() const { return m_adoptResultError; }

    // GET /forwards and the systemd scan.
    Q_INVOKABLE void refresh();
    Q_INVOKABLE QString formError(const QVariantMap &form) const;
    Q_INVOKABLE QVariantMap formOf(const QString &id) const;
    // POST /forwards (id empty) or PUT /forwards/{id}; saved(ok, error) answers the dialog.
    Q_INVOKABLE void save(const QString &id, const QVariantMap &form);
    Q_INVOKABLE void setEnabled(const QString &id, bool on);
    Q_INVOKABLE void restart(const QString &id);
    Q_INVOKABLE void remove(const QString &id);
    // POST /forwards/adopt-systemd with every actionable unit of the last scan.
    Q_INVOKABLE void adopt();
    Q_INVOKABLE void dismissAdoptResult();
    // POST /forwards/{id}/release-systemd: give the port back to the unit it was adopted from.
    Q_INVOKABLE void release(const QString &id);

    // Reply and event bodies -> state; public so tests drive them without a daemon.
    void applyList(const QJsonObject &list);
    void applyView(const QJsonObject &view);
    void applyScan(const QJsonObject &reply);
    void applyEvent(const QByteArray &name, const QByteArray &data);

signals:
    void activeChanged();
    void liveChanged();
    void loadingChanged();
    void errorChanged();
    void rowsChanged();
    void adoptChanged();
    void saved(bool ok, const QString &error);
    void result(const QString &text, bool error);

private:
    void begin();
    void end();
    void setError(const QString &e);
    void rebuild();
    void setBusy(const QString &id, bool busy);
    int countStatus(const char *status) const;
    void scanUnits();
    // On error: a revision conflict refetches (the reply already moved the revision forward); returns the text.
    QString failure(const api::Reply &r);

    api::ApiClient *m_api;
    api::EventStream *m_stream;
    KeyedRowModel *m_rows;
    QList<QJsonObject> m_items;
    QSet<QString> m_busy;
    bool m_active = false;
    int m_pending = 0;
    QString m_error;
    QStringList m_adoptUnits;
    QStringList m_adoptNames;
    int m_adoptUnsupported = 0;
    bool m_adopting = false;
    QString m_adoptResult;
    bool m_adoptResultError = false;
};
