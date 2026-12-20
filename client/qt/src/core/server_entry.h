// 中转 / 入口 page, unified entry (docs/CLIENT_UNIFY.md §7): one port speaking HTTP and SOCKS5 whose username picks
// the exit (/api/v1/entry). Tenants with their pools and usage, the Clash subscription per tenant, the secret (and
// with it the subscription token) reset, creating and editing tenants, and the session slots, where switching a slot releases its binding so the
// next connection gets a new exit.
#pragma once

#include <QHash>
#include <QJsonArray>
#include <QJsonObject>
#include <QObject>

#include "models/keyed_row_model.h"

namespace api { class ApiClient; }

class ServerEntry : public QObject {
    Q_OBJECT
    Q_PROPERTY(KeyedRowModel *tenants READ tenants CONSTANT)
    Q_PROPERTY(KeyedRowModel *slotRows READ slotRows CONSTANT)
    Q_PROPERTY(bool available READ available NOTIFY statusChanged)
    Q_PROPERTY(QString listen READ listen NOTIFY statusChanged)
    Q_PROPERTY(QString statusText READ statusText NOTIFY statusChanged)
    Q_PROPERTY(QString problem READ problem NOTIFY statusChanged)
    Q_PROPERTY(bool loading READ loading NOTIFY loadingChanged)
    Q_PROPERTY(QString error READ error NOTIFY errorChanged)
public:
    explicit ServerEntry(api::ApiClient *main, QObject *parent = nullptr);

    KeyedRowModel *tenants() const { return m_tenants; }
    KeyedRowModel *slotRows() const { return m_slots; }
    bool available() const { return m_available; }
    QString listen() const { return m_status.value("listen").toString(); }
    QString statusText() const;
    QString problem() const;
    bool loading() const { return m_pending > 0; }
    QString error() const { return m_error; }

    Q_INVOKABLE void refresh();
    Q_INVOKABLE void copyClash(const QString &tenantId);
    Q_INVOKABLE void resetSecret(const QString &tenantId);
    Q_INVOKABLE void setEnabled(const QString &tenantId, bool on);
    Q_INVOKABLE void switchSlot(const QString &slotId);
    // 新建 / 编辑租户 (models/relay_rows.h tenantForm): an empty id is a new tenant, whose secret is revealed once
    Q_INVOKABLE QVariantMap tenantForm(const QString &tenantId) const;
    Q_INVOKABLE QString tenantProblem(const QVariantMap &form) const;
    Q_INVOKABLE void saveTenant(const QVariantMap &form);

    // Reply bodies -> state; public so tests drive them without a daemon.
    void applyStatus(int httpStatus, const QJsonObject &status);
    void applyTenants(const QJsonArray &items);
    void applySlots(const QJsonObject &body);
    // PUT answer of resetSecret: the new secret, shown once
    void applyRotated(const QJsonObject &tenant);

signals:
    void statusChanged();
    void loadingChanged();
    void errorChanged();
    void copy(const QString &text, const QString &what);
    void result(const QString &text, bool error);
    // after a reset: the tenant's new secret and ready-to-paste connection strings
    void secretRevealed(const QString &tenant, const QString &secret, const QStringList &examples);
    void tenantSaved(bool ok, const QString &error);

private:
    void sync();
    void begin();
    void end();
    void setError(const QString &e);
    void write(const QByteArray &method, const QString &path, const QJsonObject &body, const QString &done);

    api::ApiClient *m_main;
    api::ApiClient *m_api;
    KeyedRowModel *m_tenants;
    KeyedRowModel *m_slots;
    QJsonObject m_status;
    QHash<QString, QJsonObject> m_raw;
    QHash<QString, QString> m_names;
    bool m_available = true;
    int m_pending = 0;
    QString m_error;
};
