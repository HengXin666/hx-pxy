// Whole-group latency tests that stream, each tile updating the moment its answer lands. URL tests are one
// POST /proxies/delay whose NDJSON lines are the answers, the daemon bounding the concurrency; a daemon without
// client.delay-batch gets one request per member, at most kLatencyConcurrency in flight across every group's
// run (a shared LatencyBudget). 真延迟 is one /real-delay per member, one at a time.
// 优选 is the URL run followed by PUT /groups/{name}, unless the selection moved meanwhile.
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QNetworkAccessManager>
#include <QNetworkReply>
#include <memory>

#include "api/api_client.h"
#include "core/app_settings.h"
#include "core/backend.h"
#include "core/error_text.h"
#include "core/latency_run.h"
#include "models/group_model.h"

using api::ApiClient;
using api::Reply;

/**
 * 代理 / 规则 / 连接页的品牌图标在 C++ 里按名称和主机匹配一次并缓存, 节点过滤改成可解析的语法, 测速并发全局封顶
 * .agents/notes/implemented/feature/2026-12-19-client-c4-proxies-rules-connections.md
 * .agents/notes/implemented/feature/2026-12-19-client-latency-streaming.md
 */
void Backend::testGroupLatency(const QString &group) {
    if (m_prefs->latencyMode() == QLatin1String("real")) testGroupReal(group);
    else testGroup(group);
}

void Backend::testGroup(const QString &group) { startRun(group, RunKind::Url); }
void Backend::bestGroup(const QString &group) { startRun(group, RunKind::Best); }

void Backend::testGroupReal(const QString &group) {
    if (!m_realGroup.isEmpty()) {
        emit toast(errtext::forCode(QStringLiteral("probe_busy"), {}), true);
        return;
    }
    startRun(group, RunKind::Real);
}

void Backend::cancelGroupTest(const QString &group) {
    if (LatencyRun *run = m_runs.value(group)) run->cancel();
}

void Backend::cancelRealTest() {
    if (!m_realGroup.isEmpty()) cancelGroupTest(m_realGroup);
}

void Backend::startRun(const QString &group, RunKind kind) {
    if (m_runs.contains(group)) return;  // the button cancels a running test instead
    const QStringList members = m_groups->testableMembers(group);
    if (members.isEmpty()) return;
    const bool real = kind == RunKind::Real;
    const QString startNow = m_groups->nowOf(group);
    const QJsonDocument body(QJsonObject{{"url", m_settings->latencyUrl()}, {"timeoutMs", m_settings->latencyTimeoutMs()}});
    const QString endpoint = real ? QStringLiteral("/real-delay") : QStringLiteral("/delay");
    auto request = [this, body, endpoint, real](const QString &node, LatencyRun *run, LatencyRun::Done done) {
        m_api->sendJson(
            "POST", "/proxies/" + ApiClient::seg(node) + endpoint, body, run,
            [this, done, real](const Reply &r) {
                if (r.ok()) return done({r.json().object().value("delay").toInt(), false});
                // the daemon went away, or (真延迟) another client's test holds the probe: stop, say why once
                const bool fatal = r.status == 0 || r.code == QLatin1String("dataplane_not_running") ||
                                   (real && r.code == QLatin1String("probe_busy"));
                if (fatal) check(r);
                done({0, fatal});
            },
            false);
    };
    const bool batch = !real && m_daemonInfo.capabilities.contains(QStringLiteral("client.delay-batch"));
    auto *run = batch ? new LatencyRun(group, members, batchRequest(body.object()), this)
                      : new LatencyRun(group, members, real ? 1 : kLatencyConcurrency, request, this);
    if (!real && !batch) {
        if (!m_latencyBudget) m_latencyBudget = new LatencyBudget(kLatencyConcurrency, this);
        run->setBudget(m_latencyBudget);
    }
    m_runs.insert(group, run);
    if (real) {
        m_realGroup = group;
        emit realTestChanged();
    }
    m_groups->setTesting(group, true);
    connect(run, &LatencyRun::result, this, [this, real](const QString &node, int delay) {
        queueDelay(node, delay, real);
    });
    connect(run, &LatencyRun::progressed, this, [this, run] {
        m_groups->setProgress(run->group(), run->progressText(), run->pending());
    });
    connect(run, &LatencyRun::finished, this, [this, run, kind, startNow](bool canceled, bool fatal) {
        const QString group = run->group();
        flushDelays();
        m_runs.remove(group);
        run->deleteLater();
        m_groups->setProgress(group, {}, {});
        m_groups->setTesting(group, false);
        if (kind == RunKind::Real) {
            m_realGroup.clear();
            emit realTestChanged();
        }
        emit groupsReplaced();
        if (kind != RunKind::Best || canceled || fatal) return;
        // fastest live member; ties go to the earlier member (config order), like POST /groups/{name}/best
        QString best;
        int bestDelay = 0;
        const auto &results = run->results();
        for (const QString &m : m_groups->memberNames(group)) {
            const int d = results.value(m, 0);
            if (d > 0 && (bestDelay == 0 || d < bestDelay)) best = m, bestDelay = d;
        }
        if (best.isEmpty()) {
            emit toast(QStringLiteral("「%1」全部超时, 选择未改").arg(group), true);
        } else if (m_groups->nowOf(group) != startNow) {
            emit toast(QStringLiteral("「%1」的选择在测试期间被改动, 未优选").arg(group), true);
        } else {
            if (best != startNow) selectNode(group, best);
            emit toast(QStringLiteral("「%1」已优选 %2 (%3 ms)").arg(group, best).arg(bestDelay), false);
        }
    });
    run->start();
}

// One POST /proxies/delay for the whole run (CLIENT_API §3.3): a line per answer, then {"done":true} or
// {"error":{...}}. The reply is the run's child, so a cancel (the run deleted) aborts it and the daemon stops.
LatencyRun::BatchRequest Backend::batchRequest(QJsonObject body) {
    return [this, body](const QStringList &nodes, LatencyRun *run, LatencyRun::Each each, LatencyRun::End end) mutable {
        body.insert("names", QJsonArray::fromStringList(nodes));
        QNetworkRequest req = m_api->request(QStringLiteral("/proxies/delay"));
        req.setHeader(QNetworkRequest::ContentTypeHeader, QByteArrayLiteral("application/json"));
        req.setRawHeader("Accept", "application/x-ndjson");
        // no line for this long means the stream is stuck: every test ends within its own timeout
        req.setTransferTimeout(body.value("timeoutMs").toInt(5000) + kBatchSilenceMs);
        QNetworkReply *reply = m_api->network()->post(req, QJsonDocument(body).toJson(QJsonDocument::Compact));
        reply->setParent(run);
        auto buffer = std::make_shared<QByteArray>();
        auto ended = std::make_shared<bool>(false);
        const auto stop = [this, ended, end](const api::Reply &r) {
            if (*ended) return;
            *ended = true;
            if (!r.ok()) check(r);
            end(!r.ok());
        };
        connect(reply, &QNetworkReply::readyRead, run, [reply, buffer, each, stop] {
            const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            if (status < 200 || status >= 300) return;  // an error body, read whole on finished
            buffer->append(reply->readAll());
            for (qsizetype nl = buffer->indexOf('\n'); nl >= 0; nl = buffer->indexOf('\n')) {
                const QJsonObject line = QJsonDocument::fromJson(buffer->left(nl)).object();
                buffer->remove(0, nl + 1);
                if (line.contains("name")) {
                    each(line.value("name").toString(), line.value("delay").toInt());
                } else if (line.value("done").toBool()) {
                    stop(api::Reply{200, {}, {}, {}});
                } else if (line.value("error").isObject()) {
                    const QJsonObject e = line.value("error").toObject();
                    stop(api::Reply{503, e.value("code").toString(), e.value("message").toString(), {}});
                }
            }
        });
        connect(reply, &QNetworkReply::finished, run, [reply, stop] {
            api::Reply r;
            r.status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
            r.body = reply->readAll();
            if (r.status != 0 && !r.ok()) {
                api::Reply::parseError(r.body, &r.code, &r.message);
                if (r.code.isEmpty()) r.code = QStringLiteral("http_%1").arg(r.status);
            } else {
                // ended without its last line: the stream was cut
                r.status = 0;
                r.code = QStringLiteral("network");
                r.message = reply->error() != QNetworkReply::NoError ? reply->errorString() : QStringLiteral("测速流提前结束");
            }
            stop(r);
        });
    };
}
