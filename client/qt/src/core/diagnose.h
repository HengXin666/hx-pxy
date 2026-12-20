// 诊断: POST /diagnose (docs/CLIENT_API.md §3.7) for one URL, shown stage by stage with the daemon's verdict, so a
// slow page can be pinned on DNS, hx-pxy itself, the node or the target. One diagnosis at a time; the parsing
// is static and unit-tested (tests/test_diagnose.cpp).
#pragma once

#include <QJsonObject>
#include <QList>
#include <QObject>
#include <QPointer>
#include <QStringList>
#include <QVariantList>
#include <QVariantMap>

class QNetworkReply;
namespace api {
class ApiClient;
}

class Diagnose : public QObject {
    Q_OBJECT
    Q_PROPERTY(bool running READ running NOTIFY changed)
    Q_PROPERTY(bool done READ done NOTIFY changed)
    Q_PROPERTY(QString url READ url NOTIFY changed)
    // [{name, label, ms, ok, skipped, detail}] in the order the daemon ran them
    Q_PROPERTY(QVariantList stages READ stages NOTIFY changed)
    Q_PROPERTY(QString verdict READ verdict NOTIFY changed)          // ok | dns_slow | local_slow | ...
    Q_PROPERTY(QString verdictLabel READ verdictLabel NOTIFY changed) // 正常 / DNS 慢 / ...
    Q_PROPERTY(QString summary READ summary NOTIFY changed)          // the daemon's one-line explanation
    Q_PROPERTY(QString route READ route NOTIFY changed)              // "MATCH → 节点选择 → 🇭🇰香港01"
    Q_PROPERTY(QString error READ error NOTIFY changed)
public:
    struct Stage {
        QString name, label, detail;
        int ms = 0;
        bool ok = false, skipped = false;
        bool operator==(const Stage &) const = default;
    };
    struct Result {
        QString url, host, verdict, summary, rule, rulePayload, node;
        QStringList chains;  // Mihomo order: chains[0] is the exit
        int status = 0;
        QList<Stage> stages;
    };

    Diagnose(api::ApiClient *api, QObject *parent = nullptr);
    ~Diagnose() override;

    Q_INVOKABLE void start(const QString &url);
    Q_INVOKABLE void cancel();
    Q_INVOKABLE void reset();

    bool running() const { return !m_reply.isNull(); }
    bool done() const { return !m_result.verdict.isEmpty(); }
    QString url() const { return m_result.url; }
    QVariantList stages() const;
    QString verdict() const { return m_result.verdict; }
    QString verdictLabel() const { return labelForVerdict(m_result.verdict); }
    QString summary() const { return m_result.summary; }
    QString route() const { return routeText(m_result); }
    QString error() const { return m_error; }

    static Result parse(const QJsonObject &o);
    static QString labelForStage(const QString &name);
    static QString labelForVerdict(const QString &verdict);
    // the rule, then the chain from the group the rule picked out to the exit
    static QString routeText(const Result &r);
    // Shows a parsed answer; public for tests.
    void apply(const Result &r);

signals:
    void changed();

private:
    void onFinished();

    api::ApiClient *m_api;
    QPointer<QNetworkReply> m_reply;
    Result m_result;
    QString m_error;
};
