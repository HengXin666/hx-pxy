// 节点 · 住宅 tab (docs/CLIENT_UNIFY.md §7 节点): residential providers and channels of /api/v1/residential/*.
// Lists with test (provider) and rotate (channel), and delete; creating and editing stays in the Web console,
// whose forms carry vendor presets and one-time credentials.
#pragma once

#include <QObject>

#include "models/keyed_row_model.h"

namespace api { class ApiClient; }

class ServerResidential : public QObject {
    Q_OBJECT
    Q_PROPERTY(KeyedRowModel *providers READ providers CONSTANT)
    Q_PROPERTY(KeyedRowModel *channels READ channels CONSTANT)
    Q_PROPERTY(bool loading READ loading NOTIFY loadingChanged)
    Q_PROPERTY(QString error READ error NOTIFY errorChanged)
public:
    explicit ServerResidential(api::ApiClient *main, QObject *parent = nullptr);

    KeyedRowModel *providers() const { return m_providers; }
    KeyedRowModel *channels() const { return m_channels; }
    bool loading() const { return m_pending > 0; }
    QString error() const { return m_error; }

    Q_INVOKABLE void refresh();
    Q_INVOKABLE void testProvider(const QString &id);
    Q_INVOKABLE void rotateChannel(const QString &id);
    Q_INVOKABLE void removeProvider(const QString &id);
    Q_INVOKABLE void removeChannel(const QString &id);

    // Reply bodies -> rows; public so tests drive them without a daemon.
    void applyProviders(const QJsonArray &items, const QJsonArray &groups);
    void applyChannels(const QJsonArray &items);

signals:
    void loadingChanged();
    void errorChanged();
    // one line for a toast: the test or rotation result
    void result(const QString &text, bool error);

private:
    void sync();
    void begin();
    void end();
    void setError(const QString &e);
    void removeAt(KeyedRowModel *model, const QString &path, const QString &id);

    api::ApiClient *m_main;
    api::ApiClient *m_api;
    KeyedRowModel *m_providers;
    KeyedRowModel *m_channels;
    int m_pending = 0;
    QString m_error;
};
