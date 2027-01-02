#include "core/node_speed.h"

#include <QDateTime>
#include <QJsonDocument>
#include <QUrlQuery>
#include <algorithm>

#include "api/api_client.h"
#include "core/backend.h"
#include "core/error_text.h"
#include "core/format.h"

namespace {
constexpr int kPollMs = 5000;

QString ago(qint64 seconds) {
    if (seconds < 60) return QStringLiteral("刚刚");
    return fmt::duration(seconds) + QStringLiteral("前");
}

qint64 secondsSince(const QString &iso, qint64 nowSecs) {
    const QDateTime at = QDateTime::fromString(iso, Qt::ISODateWithMs);
    return at.isValid() ? qMax<qint64>(0, nowSecs - at.toSecsSinceEpoch()) : -1;
}

QString clock(const QString &iso) {
    const QDateTime at = QDateTime::fromString(iso, Qt::ISODateWithMs);
    return at.isValid() ? at.toLocalTime().toString(QStringLiteral("HH:mm")) : QString();
}

QString rate(double bytesPerSec) {
    return fmt::speed(qint64(bytesPerSec));
}

// budgets are set in decimal MB (the daemon's dailyMB / monthlyMB), so the traffic against them is decimal too
QString decimalBytes(qint64 n) {
    n = qMax<qint64>(0, n);
    const char *unit = "KB";
    double v = double(n) / 1e3;
    if (n >= qint64(1000) * 1000 * 1000) {
        unit = "GB";
        v = double(n) / 1e9;
    } else if (n >= 1000 * 1000) {
        unit = "MB";
        v = double(n) / 1e6;
    }
    QString num = QString::number(v, 'f', v < 10 ? 1 : 0);
    if (num.endsWith(QLatin1String(".0"))) num.chop(2);
    return num + QLatin1Char(' ') + QLatin1String(unit);
}

// a daemon with the monthly budget reports monthlyMB and budget; one before it dailyMB
bool isMonthly(const QJsonObject &status) {
    return status.contains(QLatin1String("monthlyMB")) || status.contains(QLatin1String("budget"));
}

// the first of `keys` the object carries: the monthly fields of a newer daemon, else the daily ones
QJsonValue pick(const QJsonObject &o, std::initializer_list<const char *> keys) {
    for (const char *k : keys)
        if (o.contains(QLatin1String(k))) return o.value(QLatin1String(k));
    return QJsonValue();
}
}  // namespace

// ── NodeSpeed ──

/**
 * 网速结果, 测一下与自动抽样的前端: 看板只读 board 的 speed 字段, 历史按需拉, 抽样状态只在设置页打开时轮询
 * .agents/notes/implemented/feature/2027-01-02-qt-speed-switch.md
 */
NodeSpeed::NodeSpeed(QObject *parent) : QObject(parent) {}

void NodeSpeed::setBackend(QObject *backend) {
    if (m_backend == backend) return;
    m_backend = backend;
    auto *b = qobject_cast<Backend *>(backend);
    m_api = b ? b->apiClient() : nullptr;
    emit changed();
}

QString NodeSpeed::testPath(const QString &node, bool full) {
    QUrlQuery q;
    q.addQueryItem(QStringLiteral("node"), node);
    q.addQueryItem(QStringLiteral("mode"), full ? QStringLiteral("full") : QStringLiteral("light"));
    return QStringLiteral("/speed/test?") + q.toString(QUrl::FullyEncoded);
}

QString NodeSpeed::historyPath(const QString &node) {
    QUrlQuery q;
    q.addQueryItem(QStringLiteral("node"), node);
    return QStringLiteral("/speed/history?") + q.toString(QUrl::FullyEncoded);
}

QString NodeSpeed::videoBandLabel(const QString &band) {
    if (band == QLatin1String("4k")) return QStringLiteral("4K");
    if (band == QLatin1String("1080p")) return QStringLiteral("1080p");
    if (band == QLatin1String("720p")) return QStringLiteral("720p");
    if (band == QLatin1String("low")) return QStringLiteral("低于 720p");
    return QStringLiteral("没测视频");
}

QString NodeSpeed::videoBandTone(const QString &band) {
    if (band == QLatin1String("4k")) return QStringLiteral("success");
    if (band == QLatin1String("1080p")) return QStringLiteral("info");
    if (band == QLatin1String("720p")) return QStringLiteral("warning");
    if (band == QLatin1String("low")) return QStringLiteral("danger");
    return QStringLiteral("neutral");
}

QString NodeSpeed::sourceLabel(const QString &source) {
    return source == QLatin1String("auto") ? QStringLiteral("自动") : QStringLiteral("手动");
}

QVariantMap NodeSpeed::speedCell(const QJsonValue &value, qint64 nowSecs) {
    const QJsonObject s = value.toObject();
    if (!value.isObject() || s.isEmpty())
        return {{"hasSpeed", false}, {"speedText", QString()}, {"videoBand", QString()}, {"speedTip", QStringLiteral("还没测过网速")}};
    const double median = s.value("medianBytesPerSec").toDouble();
    const QString band = s.value("videoBand").toString(QStringLiteral("unknown"));
    const qint64 since = secondsSince(s.value("testedAt").toString(), nowSecs);
    const QString when = since < 0 ? QString() : ago(since);
    const QString source = sourceLabel(s.value("source").toString());
    QString tip = QStringLiteral("中位 %1, 最慢 %2").arg(rate(median), rate(s.value("minBytesPerSec").toDouble()));
    if (band != QLatin1String("unknown"))
        tip += QStringLiteral(", 视频 %1 (最慢视频目的地 %2)").arg(videoBandLabel(band), rate(s.value("videoMinBytesPerSec").toDouble()));
    tip += QStringLiteral("\n%1%2测 · 点开看历史").arg(when, source);
    return {{"hasSpeed", true},
            {"speedText", median > 0 ? rate(median) : QStringLiteral("没测到")},
            {"speedMinText", rate(s.value("minBytesPerSec").toDouble())},
            {"speedValue", median},
            {"videoBand", band},
            {"videoBandLabel", band == QLatin1String("unknown") ? QString() : videoBandLabel(band)},
            {"videoBandTone", videoBandTone(band)},
            {"speedSource", s.value("source").toString()},
            {"speedAgo", when},
            {"speedTip", tip}};
}

QVariantList NodeSpeed::historyRows(const QJsonArray &results, qint64 nowSecs) {
    double fastest = 0;
    for (const auto &r : results) fastest = std::max(fastest, r.toObject().value("medianBytesPerSec").toDouble());
    QVariantList out;
    for (const auto &v : results) {
        const QJsonObject r = v.toObject();
        const double median = r.value("medianBytesPerSec").toDouble();
        const QString band = r.value("videoBand").toString(QStringLiteral("unknown"));
        const qint64 since = secondsSince(r.value("testedAt").toString(), nowSecs);
        QVariantList dests;
        for (const auto &d : r.value("destinations").toArray()) {
            const QJsonObject o = d.toObject();
            const QString error = o.value("error").toString();
            dests << QVariantMap{{"label", o.value("label").toString(o.value("id").toString())},
                                 {"kind", o.value("kind").toString()},
                                 {"speedText", error.isEmpty() ? rate(o.value("avgBytesPerSec").toDouble()) : QString()},
                                 {"error", error}};
        }
        const int failed = r.value("failed").toInt();
        out << QVariantMap{{"when", since < 0 ? QString() : ago(since)},
                           {"source", r.value("source").toString()},
                           {"sourceLabel", sourceLabel(r.value("source").toString())},
                           {"medianText", median > 0 ? rate(median) : QStringLiteral("没测到")},
                           {"minText", rate(r.value("minBytesPerSec").toDouble())},
                           {"videoBand", band},
                           {"videoBandLabel", videoBandLabel(band)},
                           {"videoBandTone", videoBandTone(band)},
                           {"totalText", fmt::bytes(r.value("totalBytes").toInteger())},
                           {"failText", failed > 0 ? QStringLiteral("%1 个目的地失败").arg(failed) : QString()},
                           {"ratio", fastest > 0 ? median / fastest : 0.0},
                           {"destinations", dests}};
    }
    return out;
}

QString NodeSpeed::resultText(const QString &node, const QJsonObject &done) {
    const QJsonObject s = done.value("summary").toObject();
    if (s.value("tested").toInt() == 0) return QStringLiteral("「%1」没测到网速: 目的地都失败了").arg(node);
    QString text = QStringLiteral("「%1」中位 %2, 最慢 %3").arg(node, rate(s.value("medianBytesPerSec").toDouble()),
                                                            rate(s.value("minBytesPerSec").toDouble()));
    const QString band = s.value("videoBand").toString();
    if (!band.isEmpty() && band != QLatin1String("unknown")) text += QStringLiteral(", 视频 ") + videoBandLabel(band);
    // bytesUsed (a daemon with the test traffic ledger) counts failed destinations too
    const qint64 used = done.contains(QLatin1String("bytesUsed")) ? done.value("bytesUsed").toInteger() : s.value("totalBytes").toInteger();
    return text + QStringLiteral(" · 用了 ") + fmt::bytes(used);
}

void NodeSpeed::test(const QString &node, bool full) {
    if (!m_api || node.isEmpty() || !m_testing.isEmpty()) return;
    m_testing = node;
    emit changed();
    m_api->sendJson("POST", testPath(node, full), QJsonDocument(QJsonObject{}), this, [this, node](const api::Reply &r) {
        m_testing.clear();
        emit changed();
        if (!r.ok()) {
            emit tested(node, errtext::forCode(r.code, r.message), false);
            return;
        }
        emit tested(node, resultText(node, r.json().object()), true);
        if (m_historyNode == node) loadHistory(node);
    }, false);
}

void NodeSpeed::loadHistory(const QString &node) {
    if (!m_api || node.isEmpty()) return;
    if (m_historyNode != node) m_history.clear();
    m_historyNode = node;
    m_historyLoading = true;
    m_historyError.clear();
    emit changed();
    const int seq = ++m_historySeq;
    m_api->get(historyPath(node), this, [this, seq](const api::Reply &r) {
        if (seq != m_historySeq) return;  // another node's history replaced this one
        m_historyLoading = false;
        if (!r.ok()) m_historyError = errtext::forCode(r.code, r.message);
        else m_history = historyRows(r.json().object().value("results").toArray(), QDateTime::currentSecsSinceEpoch());
        emit changed();
    });
}

void NodeSpeed::clearHistory() {
    ++m_historySeq;
    m_historyNode.clear();
    m_history.clear();
    m_historyLoading = false;
    m_historyError.clear();
    emit changed();
}

// ── SpeedSampler ──

SpeedSampler::SpeedSampler(QObject *parent) : QObject(parent) {
    m_poll.setInterval(kPollMs);
    connect(&m_poll, &QTimer::timeout, this, &SpeedSampler::load);
}

qint64 SpeedSampler::currentSecs() {
    return QDateTime::currentSecsSinceEpoch();
}

void SpeedSampler::setBackend(QObject *backend) {
    if (m_backend == backend) return;
    m_backend = backend;
    auto *b = qobject_cast<Backend *>(backend);
    m_api = b ? b->apiClient() : nullptr;
    emit changed();
    if (m_active) load();
}

void SpeedSampler::setActive(bool active) {
    if (m_active == active) return;
    m_active = active;
    if (active) {
        m_poll.start();
        load();
    } else {
        m_poll.stop();
    }
    emit changed();
}

QVariantList SpeedSampler::budgetChoices(bool monthly) {
    QVariantList out;
    if (monthly) out << QVariantMap{{"mb", 0}, {"label", QStringLiteral("按订阅")}};
    for (int mb : {100, 300, 1000, 3000})
        out << QVariantMap{{"mb", mb}, {"label", mb >= 1000 ? QStringLiteral("%1 GB").arg(mb / 1000) : QStringLiteral("%1 MB").arg(mb)}};
    return out;
}

QString SpeedSampler::stateText(const QJsonObject &st, qint64 nowSecs) {
    if (st.isEmpty()) return QString();
    const bool monthly = isMonthly(st);
    if (!st.value("auto").toBool()) return QStringLiteral("已关闭; 看板的网速只来自你手动测");
    const QString state = st.value("state").toString();
    QString text;
    if (state == QLatin1String("running")) {
        text = QStringLiteral("正在测「%1」").arg(st.value("current").toString());
    } else if (state == QLatin1String("waiting")) {
        const QString reason = st.value("reason").toString();
        text = reason == QLatin1String("metered")        ? QStringLiteral("已标按流量计费, 自动抽样暂停")
               : reason == QLatin1String("budget")       ? (monthly ? QStringLiteral("本月预算用完, 下个月再测")
                                                                    : QStringLiteral("今天的预算用完, 明天再测"))
               : reason == QLatin1String("user_test")    ? QStringLiteral("你刚测过延迟或网速, 过两分钟再抽")
               : reason == QLatin1String("no_candidate") ? QStringLiteral("延迟最低的节点都有新结果, 过期了再测")
               : reason == QLatin1String("probe_busy")   ? QStringLiteral("测试入口被占, 稍后再抽")
                                                         : QStringLiteral("等待中");
    } else {
        const QJsonObject last = st.value("last").toObject();
        if (last.isEmpty()) {
            text = QStringLiteral("还没抽过");
        } else {
            const qint64 since = secondsSince(last.value("at").toString(), nowSecs);
            text = QStringLiteral("上次%1测了「%2」").arg(since < 0 ? QString() : QStringLiteral(" ") + ago(since) + QStringLiteral(" "),
                                                          last.value("node").toString());
            if (!last.value("error").toString().isEmpty())
                text += QStringLiteral(": 失败");
            else
                text += QStringLiteral(": 中位 ") + rate(last.value("medianBytesPerSec").toDouble());
        }
    }
    if (const QString next = clock(st.value("nextAt").toString()); !next.isEmpty() && state != QLatin1String("running"))
        text += QStringLiteral("; 下次约 ") + next;
    if (const QString error = st.value("error").toString(); !error.isEmpty()) text += QStringLiteral("; 出错: ") + error;
    return text;
}

QVariantMap SpeedSampler::viewOf(const QJsonObject &st, qint64 nowSecs) {
    const bool monthly = isMonthly(st);
    const QJsonObject budget = st.value("budget").toObject();
    const int budgetMB = pick(st, {"monthlyMB", "dailyMB"}).toInt();
    qint64 budgetBytes = monthly ? budget.value("bytes").toInteger() : st.value("dailyBudgetBytes").toInteger();
    if (budgetBytes <= 0) budgetBytes = qint64(budgetMB) * 1000 * 1000;
    const qint64 used = st.value(monthly ? QLatin1String("usedMonthBytes") : QLatin1String("usedTodayBytes")).toInteger();
    const QString period = monthly ? QStringLiteral("本月") : QStringLiteral("今天");
    const QString source = budget.value("source").toString();
    const qint64 quota = budget.value("quotaBytes").toInteger();
    QString note;
    if (source == QLatin1String("subscription"))
        note = QStringLiteral("按订阅额度的 1%: %1").arg(decimalBytes(budgetBytes))
               + (quota > 0 ? QStringLiteral(" (订阅每月 %1)").arg(decimalBytes(quota)) : QString());
    else if (source == QLatin1String("default"))
        note = QStringLiteral("读不到订阅总额, 按 %1").arg(decimalBytes(budgetBytes));
    const QJsonObject traffic = st.value("traffic").toObject();
    QString trafficText;
    if (!traffic.isEmpty())
        trafficText = QStringLiteral("本月所有测速共下载 %1: 自动抽样 %2, 手动测 %3; 今天 %4")
                          .arg(decimalBytes(traffic.value("monthBytes").toInteger()),
                               decimalBytes(traffic.value("autoMonthBytes").toInteger()),
                               decimalBytes(traffic.value("manualMonthBytes").toInteger()),
                               decimalBytes(traffic.value("todayBytes").toInteger()));
    return {{"on", st.value("auto").toBool()},
            {"metered", st.value("metered").toBool()},
            {"monthly", monthly},
            {"period", period},
            {"budgetMB", budgetMB},
            {"budgetChoices", budgetChoices(monthly)},
            {"budgetText", decimalBytes(budgetBytes)},
            {"budgetNote", note},
            {"usedText", QStringLiteral("%1自动抽样用了 %2 / %3").arg(period, decimalBytes(used), decimalBytes(budgetBytes))},
            {"usedRatio", budgetBytes > 0 ? std::min(1.0, double(used) / double(budgetBytes)) : 0.0},
            {"trafficText", trafficText},
            {"state", st.value("state").toString()},
            {"running", st.value("state").toString() == QLatin1String("running")},
            {"stateText", stateText(st, nowSecs)}};
}

void SpeedSampler::applyStatus(const QJsonObject &status) {
    m_status = status;
    m_error.clear();
    emit changed();
}

void SpeedSampler::load() {
    if (!m_api) return;
    m_api->get(QStringLiteral("/speed/sampler"), this, [this](const api::Reply &r) {
        if (!r.ok()) {
            // an older hx-pxyd has no sampler: 设置 hides the section instead of showing an error
            if (r.status != 404) {
                m_error = errtext::forCode(r.code, r.message);
                emit changed();
            }
            return;
        }
        applyStatus(r.json().object());
    });
}

void SpeedSampler::put(const QJsonObject &body) {
    if (!m_api || m_busy) return;
    m_busy = true;
    emit changed();
    m_api->sendJson("PUT", QStringLiteral("/speed/sampler"), QJsonDocument(body), this, [this](const api::Reply &r) {
        m_busy = false;
        if (!r.ok()) {
            m_error = errtext::forCode(r.code, r.message);
            emit changed();
            return;
        }
        applyStatus(r.json().object());
    }, false);
}

void SpeedSampler::setOn(bool on) {
    put(QJsonObject{{"auto", on}});
}

void SpeedSampler::setMetered(bool metered) {
    put(QJsonObject{{"metered", metered}});
}

void SpeedSampler::setBudgetMB(int mb) {
    // the key the daemon reported: monthlyMB from a daemon with a monthly budget, dailyMB from one before
    put(QJsonObject{{isMonthly(m_status) ? QStringLiteral("monthlyMB") : QStringLiteral("dailyMB"), mb}});
}

void SpeedSampler::runNow() {
    if (!m_api) return;
    m_api->sendJson("POST", QStringLiteral("/speed/sampler/run"), QJsonDocument(QJsonObject{}), this, [this](const api::Reply &r) {
        if (r.ok()) applyStatus(r.json().object());
        else {
            m_error = errtext::forCode(r.code, r.message);
            emit changed();
        }
    }, false);
}
