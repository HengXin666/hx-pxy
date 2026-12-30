// 一键诊断: POST /checkup (docs/CLIENT_API.md §3.10) checks the whole chain, the daemon out to the remote tunnel, and
// answers it in order with a plain cause and fix for each red link; POST /checkup/repair runs a registered repair
// and checks again. Parsing and the exported report are static and unit-tested (tests/test_checkup.cpp).
#pragma once

#include <QJsonObject>
#include <QList>
#include <QObject>
#include <QPointer>
#include <QVariantList>

class QNetworkReply;
namespace api {
class ApiClient;
}

class Checkup : public QObject {
    Q_OBJECT
    Q_PROPERTY(bool running READ running NOTIFY changed)
    Q_PROPERTY(bool done READ done NOTIFY changed)
    Q_PROPERTY(QString repairing READ repairing NOTIFY changed)  // the action being repaired, or ""
    // [{id, title, status, detail, cause, fix, action, repairable, opensEnvFix, manual}] in chain order; manual is a
    // command to copy for what hx-pxy does not change itself (the person's own files, root, another program)
    Q_PROPERTY(QVariantList checks READ checks NOTIFY changed)
    Q_PROPERTY(QString verdict READ verdict NOTIFY changed)  // ok | warn | fail
    Q_PROPERTY(QString verdictLabel READ verdictLabel NOTIFY changed)
    Q_PROPERTY(QString summary READ summary NOTIFY changed)
    Q_PROPERTY(int durationMs READ durationMs NOTIFY changed)
    Q_PROPERTY(QString error READ error NOTIFY changed)
public:
    struct Check {
        QString id, title, status, detail, cause, fix, action;
        bool repairable = false;
        QString manual;
        bool operator==(const Check &) const = default;
    };
    struct Report {
        QString verdict, summary, first, at;
        int durationMs = 0;
        QList<Check> checks;
    };

    Checkup(api::ApiClient *api, QObject *parent = nullptr);
    ~Checkup() override;

    Q_INVOKABLE void start();
    // open_envfix is the client's own action: it asks for the 修复环境 preview (envFixRequested) and sends nothing
    Q_INVOKABLE void repair(const QString &action);
    Q_INVOKABLE void cancel();
    // the tray's 一键体检: asks the window to show the checkup and run it (openRequested)
    Q_INVOKABLE void requestOpen() { emit openRequested(); }
    // the report as plain text for 导出报告; the daemon already redacted it, the home path is masked again
    Q_INVOKABLE QString reportText() const;

    bool running() const { return !m_reply.isNull(); }
    bool done() const { return !m_report.verdict.isEmpty(); }
    QString repairing() const { return m_repairing; }
    QVariantList checks() const;
    QString verdict() const { return m_report.verdict; }
    QString verdictLabel() const { return labelForVerdict(m_report.verdict); }
    QString summary() const { return m_report.summary; }
    int durationMs() const { return m_report.durationMs; }
    QString error() const { return m_error; }

    static Report parse(const QJsonObject &o);
    static QString labelForVerdict(const QString &verdict);
    static QString labelForStatus(const QString &status);
    static QString formatReport(const Report &r, const QString &homePath);
    static bool opensEnvFix(const QString &action) { return action == QLatin1String("open_envfix"); }
    // Shows a parsed answer; public for tests.
    void apply(const Report &r);

signals:
    void changed();
    // a system-level red link: the system is changed only from the 修复环境 preview, after the person ticks it
    void envFixRequested();
    void openRequested();

private:
    void send(const QString &path, const QByteArray &body);
    void onFinished();

    api::ApiClient *m_api;
    QPointer<QNetworkReply> m_reply;
    Report m_report;
    QString m_repairing, m_error;
};
