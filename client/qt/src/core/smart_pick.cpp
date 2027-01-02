#include "core/smart_pick.h"

#include <QHash>
#include <QJsonArray>
#include <QJsonDocument>
#include <QtMath>

#include "api/api_client.h"
#include "core/error_text.h"
#include "core/format.h"

using api::ApiClient;
using api::Reply;

SmartPick::SmartPick(ApiClient *api, QObject *parent) : QObject(parent), m_api(api) {}

QString SmartPick::reasonText(const QString &reason) {
    static const QHash<QString, QString> texts{
        {"disabled", QStringLiteral("未打开")},
        {"waiting", QStringLiteral("等第一轮评估")},
        {"pinned", QStringLiteral("已钉住: 你在组上手选过, 只打分不换")},
        {"no_group", QStringLiteral("当前配置里没有这个用途的选择组")},
        {"no_candidates", QStringLiteral("这个地区没有响应延迟测试的节点")},
        {"keep_best", QStringLiteral("当前节点就是最高分")},
        {"within_margin", QStringLiteral("有更高分的, 但没高出换节点的门槛")},
        {"confirming", QStringLiteral("挑战者确认中, 下一轮仍更好才换")},
        {"switched_better", QStringLiteral("已换到更高分的节点")},
        {"switched_current_gone", QStringLiteral("原节点没响应或不在这个地区, 已换")},
        {"restored_pick", QStringLiteral("数据面重载后放回了上次的选择")},
        {"switch_failed", QStringLiteral("换节点失败")},
        {"autopick", QStringLiteral("智能选配")},
    };
    return texts.value(reason, reason);
}

QString SmartPick::bandText(const QString &band) {
    if (band == QLatin1String("native-residential")) return QStringLiteral("原生住宅");
    if (band == QLatin1String("clean")) return QStringLiteral("干净");
    if (band == QLatin1String("fair")) return QStringLiteral("一般");
    if (band == QLatin1String("polluted")) return QStringLiteral("已污染");
    return QStringLiteral("未验货");
}

QString SmartPick::agoText(const QDateTime &at, const QDateTime &now) {
    if (!at.isValid()) return {};
    const qint64 s = at.secsTo(now);
    if (s < 60) return QStringLiteral("刚刚");
    if (s < 3600) return QStringLiteral("%1 分钟前").arg(s / 60);
    if (s < 86400) return QStringLiteral("%1 小时前").arg(s / 3600);
    return QStringLiteral("%1 天前").arg(s / 86400);
}

namespace {
QDateTime timeOf(const QJsonValue &v) {
    return v.isString() ? QDateTime::fromString(v.toString(), Qt::ISODateWithMs) : QDateTime();
}
}  // namespace

QVariantMap SmartPick::breakdown(const QJsonObject &b, const QJsonObject &weights) {
    const int delay = b.value("delayMs").toInt();
    const bool known = b.value("speedKnown").toBool();
    const auto part = [&](const char *label, const char *key) {
        return QVariantMap{{"label", QString::fromUtf8(label)},
                           {"weight", qRound(weights.value(key).toDouble() * 100)},
                           {"value", b.value(key).toDouble()}};
    };
    return {{"node", b.value("node").toString()},
            {"total", qRound(b.value("total").toDouble())},
            {"delayText", delay > 0 ? QStringLiteral("%1 ms").arg(delay) : QStringLiteral("—")},
            {"speedText", known ? fmt::speed(qint64(b.value("medianBytesPerSec").toDouble())) : QStringLiteral("没测过")},
            {"bandText", bandText(b.value("band").toString())},
            {"parts", QVariantList{part("延迟", "latency"), part("网速", "speed"), part("纯净", "purity")}}};
}

QVariantMap SmartPick::slotRow(const QJsonObject &o, const QDateTime &now) {
    const QJsonObject weights = o.value("_weights").toObject();
    QVariantMap row{{"id", o.value("id").toString()},
                    {"purpose", o.value("purpose").toString()},
                    {"purposeLabel", o.value("purposeLabel").toString()},
                    {"region", o.value("region").toString()},
                    {"regionLabel", o.value("regionLabel").toString()},
                    {"group", o.value("group").toString()},
                    {"enabled", o.value("enabled").toBool()},
                    {"pinned", o.value("pinned").toBool()},
                    {"current", o.value("current").toString()},
                    {"candidates", o.value("candidates").toInt()},
                    {"reason", o.value("reason").toString()},
                    {"reasonText", reasonText(o.value("reason").toString())}};
    const QJsonObject score = o.value("score").toObject(), best = o.value("best").toObject();
    row.insert("hasScore", !score.isEmpty());
    row.insert("score", score.isEmpty() ? QVariantMap{} : breakdown(score, weights));
    // the best node only when it is another node than the current one
    const bool other = !best.isEmpty() && best.value("node").toString() != score.value("node").toString();
    row.insert("hasBest", other);
    row.insert("best", other ? breakdown(best, weights) : QVariantMap{});
    const QJsonObject pending = o.value("pending").toObject();
    const QString pendingNode = pending.value("node").toString();
    row.insert("pendingText", pendingNode.isEmpty() ? QString()
                                                    : QStringLiteral("%1 · 已领先 %2 轮").arg(pendingNode).arg(pending.value("rounds").toInt()));
    const QJsonObject last = o.value("lastSwitch").toObject();
    QString lastText;
    if (!last.isEmpty()) {
        const QString from = last.value("from").toString();
        lastText = (from.isEmpty() ? QString() : from + QStringLiteral(" → ")) + last.value("to").toString();
        const QString why = reasonText(last.value("reason").toString());
        const QString ago = agoText(timeOf(last.value("at")), now);
        if (!why.isEmpty()) lastText += QStringLiteral(" · ") + why;
        if (!ago.isEmpty()) lastText += QStringLiteral(" · ") + ago;
    }
    row.insert("lastSwitchText", lastText);
    row.insert("roundText", agoText(timeOf(o.value("roundAt")), now));
    return row;
}

void SmartPick::apply(const QJsonObject &view, const QDateTime &now) {
    const QJsonObject weights = view.value("weights").toObject();
    const double margin = view.value("switchMargin").toDouble(1.2);
    const int rounds = view.value("confirmRounds").toInt(2);
    const int perRound = view.value("slotsPerRound").toInt(4);
    m_rules = QStringLiteral("延迟 %1% · 网速 %2% · 纯净 %3% · 比当前高 %4% 且连续 %5 轮才换 · 每轮最多评估 %6 个槽")
                  .arg(qRound(weights.value("latency").toDouble() * 100))
                  .arg(qRound(weights.value("speed").toDouble() * 100))
                  .arg(qRound(weights.value("purity").toDouble() * 100))
                  .arg(qRound((margin - 1) * 100))
                  .arg(rounds)
                  .arg(perRound);
    m_nextAt = timeOf(view.value("nextAt"));
    m_purposes.clear();
    m_slotCount = m_enabledCount = 0;
    QHash<QString, int> at;
    for (const auto &v : view.value("slots").toArray()) {
        QJsonObject o = v.toObject();
        o.insert("_weights", weights);
        const QVariantMap row = slotRow(o, now);
        const QString purpose = row.value("purpose").toString();
        if (!at.contains(purpose)) {
            at.insert(purpose, int(m_purposes.size()));
            m_purposes << QVariantMap{{"purpose", purpose},
                                      {"purposeLabel", row.value("purposeLabel")},
                                      {"group", row.value("group")},
                                      {"enabledRegion", QString()},
                                      {"pinned", false},
                                      {"slots", QVariantList{}}};
        }
        QVariantMap p = m_purposes[at.value(purpose)].toMap();
        QVariantList slots = p.value("slots").toList();
        // the any-region slot first, then the regions in the daemon's order
        if (row.value("region").toString() == QLatin1String("any")) slots.prepend(row);
        else slots << row;
        p["slots"] = slots;
        if (row.value("enabled").toBool()) p["enabledRegion"] = row.value("regionLabel");
        if (row.value("pinned").toBool()) p["pinned"] = true;
        if (p.value("group").toString().isEmpty()) p["group"] = row.value("group");
        m_purposes[at.value(purpose)] = p;
        ++m_slotCount;
        if (row.value("enabled").toBool()) ++m_enabledCount;
    }
    m_loaded = true;
    emit changed();
}

QString SmartPick::nextText() const {
    if (!m_nextAt.isValid() || m_enabledCount == 0) return {};
    const qint64 s = QDateTime::currentDateTimeUtc().secsTo(m_nextAt);
    if (s <= 60) return QStringLiteral("下一轮马上开始");
    return QStringLiteral("下一轮约 %1 分钟后").arg((s + 59) / 60);
}

void SmartPick::setError(const QString &e) {
    if (e == m_error) return;
    m_error = e;
    emit stateChanged();
}

void SmartPick::refresh() {
    if (!m_api) return;
    m_loading = true;
    emit stateChanged();
    m_api->get(QStringLiteral("/smart-pick"), this, [this](const Reply &r) {
        m_loading = false;
        if (!r.ok()) {
            emit stateChanged();
            return setError(errtext::forCode(r.code, r.message));
        }
        setError({});
        emit stateChanged();
        apply(r.json().object());
    });
}

void SmartPick::write(const QString &id, const QByteArray &method, const QString &path, const QJsonObject &body,
                      const QString &okText) {
    if (!m_api || !m_busy.isEmpty()) return;
    m_busy = id;
    emit stateChanged();
    // no revisioned state changes here (the daemon takes no If-Match), so a stale revision never blocks a toggle
    m_api->sendJson(method, path, QJsonDocument(body), this,
                    [this, okText](const Reply &r) {
                        m_busy.clear();
                        emit stateChanged();
                        if (!r.ok()) {
                            const QString e = errtext::forCode(r.code, r.message);
                            emit done(e, true);
                        } else {
                            emit done(okText, false);
                        }
                        refresh();  // turning one region on turns the purpose's others off
                    },
                    false);
}

void SmartPick::setEnabled(const QString &id, bool on) {
    write(id, "PUT", QStringLiteral("/smart-pick/slots/%1").arg(ApiClient::seg(id)), QJsonObject{{"enabled", on}},
          on ? QStringLiteral("已打开智能选配, 马上评估一次") : QStringLiteral("已关闭这个槽"));
}

void SmartPick::unpin(const QString &id) {
    write(id, "POST", QStringLiteral("/smart-pick/slots/%1/unpin").arg(ApiClient::seg(id)), QJsonObject{},
          QStringLiteral("已取消钉住, 之后由智能选配来选"));
}
