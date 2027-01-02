// 网速结果与自动抽样 (docs/CLIENT_API.md §3.14, #253) for the 节点看板 and 设置:
//   NodeSpeed: the board's 测一下 (POST /speed/test, light by default) and one node's stored results for the
//   history popover (GET /speed/history); speedCell() turns a board row's `speed` into what the row draws.
//   SpeedSampler: the background sampler's switch, 按流量计费, monthly budget and the test traffic this month
//   (GET / PUT /speed/sampler). Parsing and labels are static and unit-tested (tests/test_node_speed.cpp).
#pragma once

#include <QJsonArray>
#include <QJsonObject>
#include <QJsonValue>
#include <QObject>
#include <QPointer>
#include <QTimer>
#include <QVariantList>
#include <QVariantMap>

namespace api {
class ApiClient;
}

class NodeSpeed : public QObject {
    Q_OBJECT
    Q_PROPERTY(QObject *backend READ backend WRITE setBackend NOTIFY changed)
    Q_PROPERTY(QString testing READ testing NOTIFY changed)          // the node 测一下 runs on, empty when idle
    Q_PROPERTY(QString historyNode READ historyNode NOTIFY changed)  // whose results `history` holds
    Q_PROPERTY(QVariantList history READ history NOTIFY changed)     // see historyRows(), newest first
    Q_PROPERTY(bool historyLoading READ historyLoading NOTIFY changed)
    Q_PROPERTY(QString historyError READ historyError NOTIFY changed)
public:
    explicit NodeSpeed(QObject *parent = nullptr);

    QObject *backend() const { return m_backend; }
    void setBackend(QObject *backend);
    void setApi(api::ApiClient *api) { m_api = api; }  // tests
    QString testing() const { return m_testing; }
    QString historyNode() const { return m_historyNode; }
    QVariantList history() const { return m_history; }
    bool historyLoading() const { return m_historyLoading; }
    QString historyError() const { return m_historyError; }

    // one multi-destination test through `node`, stored as manual; light (small per-destination caps) unless full
    Q_INVOKABLE void test(const QString &node, bool full = false);
    Q_INVOKABLE void loadHistory(const QString &node);
    Q_INVOKABLE void clearHistory();

    static QString testPath(const QString &node, bool full);
    static QString historyPath(const QString &node);
    // video band (CLIENT_API §3.5): 4k 1080p 720p low unknown
    static QString videoBandLabel(const QString &band);
    static QString videoBandTone(const QString &band);  // Badge tone
    static QString sourceLabel(const QString &source);  // manual 手动, auto 自动
    // a board row's `speed` (null without a result) → {hasSpeed, speedText, speedMinText, videoBand, videoBandLabel,
    // videoBandTone, speedSource, speedAgo, speedTip, speedValue}
    static QVariantMap speedCell(const QJsonValue &speed, qint64 nowSecs);
    // GET /speed/history results → rows {when, sourceLabel, medianText, minText, videoText, videoBand, videoBandLabel,
    // videoBandTone, totalText, failText, ratio (median / the fastest in the list), destinations [{label, kind, speedText, error}]}
    static QVariantList historyRows(const QJsonArray &results, qint64 nowSecs);
    // the toast after 测一下: the `done` answer in one line
    static QString resultText(const QString &node, const QJsonObject &done);

signals:
    void changed();
    void tested(const QString &node, const QString &text, bool ok);

private:
    QPointer<QObject> m_backend;
    api::ApiClient *m_api = nullptr;
    QString m_testing, m_historyNode, m_historyError;
    QVariantList m_history;
    bool m_historyLoading = false;
    int m_historySeq = 0;
};

class SpeedSampler : public QObject {
    Q_OBJECT
    Q_PROPERTY(QObject *backend READ backend WRITE setBackend NOTIFY changed)
    // polls every 5 s while true (设置 sets it from its visibility)
    Q_PROPERTY(bool active READ active WRITE setActive NOTIFY changed)
    Q_PROPERTY(bool loaded READ loaded NOTIFY changed)
    // see viewOf(): on, metered, monthly, budgetMB, budgetChoices, budgetNote, usedText, usedRatio, trafficText, stateText, ...
    Q_PROPERTY(QVariantMap view READ view NOTIFY changed)
    Q_PROPERTY(bool busy READ busy NOTIFY changed)
    Q_PROPERTY(QString error READ error NOTIFY changed)
public:
    explicit SpeedSampler(QObject *parent = nullptr);

    QObject *backend() const { return m_backend; }
    void setBackend(QObject *backend);
    void setApi(api::ApiClient *api) { m_api = api; }  // tests
    bool active() const { return m_active; }
    void setActive(bool active);
    bool loaded() const { return !m_status.isEmpty(); }
    QVariantMap view() const { return viewOf(m_status, currentSecs()); }
    bool busy() const { return m_busy; }
    QString error() const { return m_error; }

    Q_INVOKABLE void load();
    Q_INVOKABLE void setOn(bool on);
    Q_INVOKABLE void setMetered(bool metered);
    Q_INVOKABLE void setBudgetMB(int mb);
    Q_INVOKABLE void runNow();

    // the budget choices 设置 offers: [{mb, label}]; monthly adds 0 = 按订阅 (1% of the subscription's quota)
    static QVariantList budgetChoices(bool monthly);
    // GET /speed/sampler → what 设置 draws; a daemon before the monthly budget (dailyMB) reads as daily
    static QVariantMap viewOf(const QJsonObject &status, qint64 nowSecs);
    static QString stateText(const QJsonObject &status, qint64 nowSecs);
    void applyStatus(const QJsonObject &status);  // public for tests

signals:
    void changed();

private:
    static qint64 currentSecs();
    void put(const QJsonObject &body);

    QPointer<QObject> m_backend;
    api::ApiClient *m_api = nullptr;
    QTimer m_poll;
    QJsonObject m_status;
    bool m_active = false, m_busy = false;
    QString m_error;
};
