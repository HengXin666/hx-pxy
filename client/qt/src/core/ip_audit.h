// IP 验货: the daemon audits a node's exit through the node (POST /ip-audit/runs, docs/CLIENT_API.md §3.12) and
// keeps a report per node: the type verdict (机房 / 伪家宽 / 住宅 / 移动 / 未知, 原生 / 广播) and the quality grade
// (A-F or 未知) are separate, every finding names its source, the value read and when. One batch at a time; this
// polls it while it runs. Parsing and labels are static and unit-tested (tests/test_ip_audit.cpp)
#pragma once

#include <QJsonObject>
#include <QObject>
#include <QPointer>
#include <QTimer>
#include <QVariantList>
#include <QVariantMap>

class QNetworkReply;
namespace api {
class ApiClient;
}

class IpAudit : public QObject {
    Q_OBJECT
    Q_PROPERTY(bool running READ running NOTIFY runChanged)
    Q_PROPERTY(QString runState READ runState NOTIFY runChanged)  // running | done | canceled | ""
    Q_PROPERTY(int total READ total NOTIFY runChanged)
    Q_PROPERTY(int done READ done NOTIFY runChanged)
    // [{node, state, stateLabel, type, typeLabel, grade}]
    Q_PROPERTY(QVariantList nodes READ nodes NOTIFY runChanged)
    // the shown report, see reportView(); empty until one is loaded
    Q_PROPERTY(QVariantMap report READ report NOTIFY reportChanged)
    Q_PROPERTY(QString reportNode READ reportNode NOTIFY reportChanged)
    Q_PROPERTY(bool loading READ loading NOTIFY reportChanged)
    Q_PROPERTY(QString error READ error NOTIFY errorChanged)
    // the automatic audit (GET /ip-audit/auto) and its class groups (GET /ip-audit/classes), for 设置
    Q_PROPERTY(bool autoOn READ autoOn NOTIFY autoChanged)
    Q_PROPERTY(int autoHours READ autoHours NOTIFY autoChanged)
    Q_PROPERTY(QString autoText READ autoText NOTIFY autoChanged)
    Q_PROPERTY(QVariantList classes READ classes NOTIFY autoChanged)  // [{group, rule, count}]
public:
    IpAudit(api::ApiClient *api, QObject *parent = nullptr);
    ~IpAudit() override;

    Q_INVOKABLE void auditGroup(const QString &group);
    Q_INVOKABLE void auditNode(const QString &node, bool fresh);
    Q_INVOKABLE void cancel();
    Q_INVOKABLE void showReport(const QString &node);
    Q_INVOKABLE void loadAuto();
    Q_INVOKABLE void setAuto(bool on);
    Q_INVOKABLE void setAutoHours(int hours);
    Q_INVOKABLE void runAutoNow();

    bool running() const { return m_runState == QLatin1String("running"); }
    QString runState() const { return m_runState; }
    int total() const { return m_total; }
    int done() const { return m_done; }
    QVariantList nodes() const { return m_nodes; }
    QVariantMap report() const { return m_report; }
    QString reportNode() const { return m_reportNode; }
    bool loading() const { return !m_reportReply.isNull(); }
    QString error() const { return m_error; }
    bool autoOn() const { return m_auto.value("auto").toBool(); }
    int autoHours() const { return m_auto.value("everyHours").toInt(24); }
    QString autoText() const { return autoTextFrom(m_auto); }
    QVariantList classes() const { return m_classes; }

    static QString typeLabel(const QString &type);
    static QString originLabel(const QString &origin);
    static QString confidenceLabel(const QString &confidence);
    static QString gradeTone(const QString &grade);
    static QString axisLabel(const QString &axis);
    static QString skipLabel(const QString &reason);
    static QString accessLabel(const QString &access);
    // The report JSON turned into what the dialog draws: labels, the findings grouped by axis in the daemon's
    // order, each with its source, note, url and local time; unknown values keep a 未知 label, never a guess
    static QVariantMap reportView(const QJsonObject &report);
    static QVariantList runNodes(const QJsonArray &nodes);
    // One line on where the automatic audit stands; counts only, never a guess
    static QString autoTextFrom(const QJsonObject &status);
    static QVariantList classesFrom(const QJsonArray &classes);
    // Shows a parsed run or report; public for tests
    void applyRun(const QJsonObject &run);
    void applyReport(const QString &node, const QJsonObject &report);

signals:
    void runChanged();
    void reportChanged();
    void errorChanged();
    void autoChanged();

private:
    void start(const QJsonObject &body, const QString &show);
    void poll();
    void setError(const QString &message);
    void sendAuto(const QByteArray &verb, const QString &path, const QJsonObject &body);
    void loadClasses();
    QString errorFrom(QNetworkReply *reply, const QByteArray &body) const;

    api::ApiClient *m_api;
    QPointer<QNetworkReply> m_runReply, m_reportReply;
    QTimer m_poll;
    QJsonObject m_auto;
    QVariantList m_classes;
    QString m_runId, m_runState, m_reportNode, m_error, m_follow;
    int m_total = 0, m_done = 0;
    QVariantList m_nodes;
    QVariantMap m_report;
};
