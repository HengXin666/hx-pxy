// 设置 > 纯净度数据源密钥 (docs/CLIENT_API.md §3.12 `/ip-audit/keys`): which keyed IP-audit sources have a key, and
// write-only setting / clearing. The daemon never returns a key, and this never holds one after sending it.
#pragma once

#include <QJsonObject>
#include <QObject>
#include <QPointer>
#include <QVariantList>

namespace api {
class ApiClient;
}

class IpAuditKeys : public QObject {
    Q_OBJECT
    Q_PROPERTY(QObject *backend READ backend WRITE setBackend NOTIFY changed)
    Q_PROPERTY(bool loaded READ loaded NOTIFY changed)
    Q_PROPERTY(QVariantList sources READ sources NOTIFY changed)  // see rows()
    Q_PROPERTY(bool busy READ busy NOTIFY changed)
    Q_PROPERTY(QString error READ error NOTIFY changed)
public:
    explicit IpAuditKeys(QObject *parent = nullptr);

    QObject *backend() const { return m_backend; }
    void setBackend(QObject *backend);
    void setApi(api::ApiClient *api) { m_api = api; }  // tests
    bool loaded() const { return !m_state.isEmpty(); }
    QVariantList sources() const { return rows(m_state); }
    bool busy() const { return m_busy; }
    QString error() const { return m_error; }

    Q_INVOKABLE void load();
    Q_INVOKABLE void setKey(const QString &id, const QString &key);  // empty keys are ignored
    Q_INVOKABLE void clearKey(const QString &id);

    // GET /ip-audit/keys → [{id, label, hint, set}] in a fixed order; a key the daemon does not list is left out
    static QVariantList rows(const QJsonObject &state);
    void applyState(const QJsonObject &state);  // public for tests

signals:
    void changed();
    void saved(const QString &text);

private:
    void put(const QJsonObject &body, const QString &doneText);

    QPointer<QObject> m_backend;
    api::ApiClient *m_api = nullptr;
    QJsonObject m_state;
    bool m_busy = false;
    QString m_error;
};
