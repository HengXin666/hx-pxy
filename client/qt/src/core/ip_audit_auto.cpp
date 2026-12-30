// IpAudit's automatic half: the daemon audits every node in the background, deduplicated by exit IP, and builds
// the class groups (docs/CLIENT_API.md §3.12); 设置 shows its switch, cadence, progress and the group sizes
#include <QDateTime>
#include <QJsonArray>
#include <QJsonDocument>
#include <QNetworkAccessManager>
#include <QNetworkReply>

#include "api/api_client.h"
#include "core/ip_audit.h"

namespace {
constexpr int kAutoTimeoutMs = 15000;

QString clock(const QString &iso) {
    const QDateTime at = QDateTime::fromString(iso, Qt::ISODateWithMs);
    return at.isValid() ? at.toLocalTime().toString(QStringLiteral("MM-dd HH:mm")) : QString();
}

QString passText(const QJsonObject &pass) {
    return QStringLiteral("%1 个节点, %2 个出口, 验了 %3 个, 命中缓存 %4 个, %5 个连不上")
        .arg(pass.value("traced").toInt())
        .arg(pass.value("uniqueExits").toInt())
        .arg(pass.value("audited").toInt())
        .arg(pass.value("cacheHits").toInt())
        .arg(pass.value("traceFailed").toInt());
}
}  // namespace

// Why: .agents/notes/implemented/feature/2026-12-30-ip-auto-class.md
QString IpAudit::autoTextFrom(const QJsonObject &status) {
    const QString state = status.value("state").toString();
    if (status.isEmpty()) return QString();
    if (!status.value("auto").toBool()) return QStringLiteral("已关闭; 已有的分类组保留");
    const QJsonObject current = status.value("current").toObject();
    if (state == QLatin1String("paused")) {
        return status.value("pausedFor").toString() == QLatin1String("manual_run")
                   ? QStringLiteral("手动验货进行中, 自动验货先等它")
                   : QStringLiteral("正在测延迟或网速, 自动验货暂停");
    }
    if (state == QLatin1String("running")) {
        return QStringLiteral("正在验货: 已看 %1 / %2 个节点, %3 个出口, 验了 %4 个")
            .arg(current.value("traced").toInt())
            .arg(current.value("nodes").toInt())
            .arg(current.value("uniqueExits").toInt())
            .arg(current.value("audited").toInt());
    }
    const QJsonObject last = status.value("last").toObject();
    QString text = last.isEmpty() ? QStringLiteral("等待第一遍")
                                  : QStringLiteral("上次 %1 跑完: %2").arg(clock(last.value("finishedAt").toString()), passText(last));
    if (const QString next = clock(status.value("nextAt").toString()); !next.isEmpty())
        text += QStringLiteral("; 下次检查 ") + next.right(5);
    if (const QString error = status.value("error").toString(); !error.isEmpty()) text += QStringLiteral("; 出错: ") + error;
    return text;
}

QVariantList IpAudit::classesFrom(const QJsonArray &classes) {
    QVariantList out;
    for (const auto &v : classes) {
        const QJsonObject c = v.toObject();
        out << QVariantMap{{"id", c.value("id").toString()}, {"group", c.value("group").toString()},
                           {"rule", c.value("rule").toString()}, {"count", c.value("count").toInt()}};
    }
    return out;
}

void IpAudit::loadAuto() {
    QNetworkRequest req = m_api->request(QStringLiteral("/ip-audit/auto"));
    req.setTransferTimeout(kAutoTimeoutMs);
    QNetworkReply *reply = m_api->network()->get(req);
    connect(reply, &QNetworkReply::finished, this, [this, reply] {
        reply->deleteLater();
        if (reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt() != 200) return;
        m_auto = QJsonDocument::fromJson(reply->readAll()).object();
        emit autoChanged();
    });
    loadClasses();
}

void IpAudit::loadClasses() {
    QNetworkRequest req = m_api->request(QStringLiteral("/ip-audit/classes"));
    req.setTransferTimeout(kAutoTimeoutMs);
    QNetworkReply *reply = m_api->network()->get(req);
    connect(reply, &QNetworkReply::finished, this, [this, reply] {
        reply->deleteLater();
        if (reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt() != 200) return;
        m_classes = classesFrom(QJsonDocument::fromJson(reply->readAll()).array());
        emit autoChanged();
    });
}

void IpAudit::sendAuto(const QByteArray &verb, const QString &path, const QJsonObject &body) {
    QNetworkRequest req = m_api->request(path);
    req.setHeader(QNetworkRequest::ContentTypeHeader, QByteArrayLiteral("application/json"));
    req.setTransferTimeout(kAutoTimeoutMs);
    QNetworkReply *reply = m_api->network()->sendCustomRequest(req, verb, QJsonDocument(body).toJson(QJsonDocument::Compact));
    connect(reply, &QNetworkReply::finished, this, [this, reply] {
        reply->deleteLater();
        const QByteArray body = reply->readAll();
        const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        if (status == 200 || status == 202) {
            setError({});
            m_auto = QJsonDocument::fromJson(body).object();
        } else {
            setError(errorFrom(reply, body));
        }
        emit autoChanged();
    });
}

void IpAudit::setAuto(bool on) { sendAuto("PUT", QStringLiteral("/ip-audit/auto"), QJsonObject{{"auto", on}}); }

void IpAudit::setAutoHours(int hours) {
    sendAuto("PUT", QStringLiteral("/ip-audit/auto"), QJsonObject{{"everyHours", hours}});
}

void IpAudit::runAutoNow() { sendAuto("POST", QStringLiteral("/ip-audit/auto/run"), {}); }
