// 节点 · 住宅 tab (docs/CLIENT_UNIFY.md §7 节点): residential providers and channels of /api/v1/residential/*.
// Lists with test (provider) and rotate (channel), delete, and the create / edit dialogs of the Web console's
// 住宅代理 page (vendor presets of /residential/presets; secrets are write-only, an empty field keeps them).
#pragma once

#include <QHash>
#include <QJsonArray>
#include <QJsonObject>
#include <QObject>
#include <QVariantList>

#include "models/keyed_row_model.h"

namespace api { class ApiClient; }

class ServerResidential : public QObject {
    Q_OBJECT
    Q_PROPERTY(KeyedRowModel *providers READ providers CONSTANT)
    Q_PROPERTY(KeyedRowModel *channels READ channels CONSTANT)
    Q_PROPERTY(QVariantList presets READ presets NOTIFY choicesChanged)          // vendor, label, verified
    Q_PROPERTY(QStringList workerProtocols READ workerProtocols NOTIFY choicesChanged)
    Q_PROPERTY(QVariantList groupChoices READ groupChoices NOTIFY choicesChanged)  // enabled proxy groups: id, name
    Q_PROPERTY(bool loading READ loading NOTIFY loadingChanged)
    Q_PROPERTY(QString error READ error NOTIFY errorChanged)
public:
    explicit ServerResidential(api::ApiClient *main, QObject *parent = nullptr);

    KeyedRowModel *providers() const { return m_providers; }
    KeyedRowModel *channels() const { return m_channels; }
    bool loading() const { return m_pending > 0; }
    QString error() const { return m_error; }
    QVariantList presets() const;
    QStringList workerProtocols() const;
    QVariantList groupChoices() const;

    Q_INVOKABLE void refresh();
    Q_INVOKABLE void testProvider(const QString &id);
    Q_INVOKABLE void rotateChannel(const QString &id);
    Q_INVOKABLE void removeProvider(const QString &id);
    Q_INVOKABLE void removeChannel(const QString &id);

    // Dialog forms (models/residential_form.h): an empty id is a new one.
    Q_INVOKABLE QVariantMap providerForm(const QString &id) const;
    Q_INVOKABLE QVariantMap applyPreset(const QVariantMap &form, const QString &vendor) const;
    Q_INVOKABLE QStringList protocolChoices(const QString &rotationMode) const;
    Q_INVOKABLE QString providerProblem(const QVariantMap &form) const;
    Q_INVOKABLE void saveProvider(const QVariantMap &form);
    Q_INVOKABLE QVariantMap channelForm(const QString &id) const;
    Q_INVOKABLE QVariantMap withProvider(const QVariantMap &form, const QString &providerId) const;
    Q_INVOKABLE QString channelProblem(const QVariantMap &form) const;
    Q_INVOKABLE void saveChannel(const QVariantMap &form);

    // Reply bodies -> rows; public so tests drive them without a daemon.
    void applyProviders(const QJsonArray &items, const QJsonArray &groups);
    void applyChannels(const QJsonArray &items);
    void applyPresets(const QJsonObject &catalog);

signals:
    void loadingChanged();
    void errorChanged();
    // one line for a toast: the test or rotation result
    void result(const QString &text, bool error);
    void choicesChanged();
    // a dialog's save: kind is "provider" or "channel"; error is the text to show when !ok
    void saved(const QString &kind, bool ok, const QString &error);

private:
    void sync();
    void begin();
    void end();
    void setError(const QString &e);
    void removeAt(KeyedRowModel *model, const QString &path, const QString &id);
    void save(const QString &kind, const QString &path, const QString &id, const QJsonObject &body);

    api::ApiClient *m_main;
    api::ApiClient *m_api;
    KeyedRowModel *m_providers;
    KeyedRowModel *m_channels;
    QHash<QString, QJsonObject> m_rawProviders;
    QHash<QString, QJsonObject> m_rawChannels;
    QJsonArray m_providerOrder;
    QJsonArray m_groups;
    QJsonObject m_catalog;
    int m_pending = 0;
    QString m_error;
};
