#include "models/traffic_history.h"

#include <algorithm>

#include "core/format.h"

/**
 * 流量按最终出口拆成 直连 / 代理 / 拒绝, 由守护进程从连接快照算
 * .agents/notes/implemented/feature/2026-12-19-client-traffic-split.md
 */
TrafficHistory::TrafficHistory(QObject *parent) : QObject(parent) {
    m_up.reserve(kSeconds + 1);
    m_down.reserve(kSeconds + 1);
}

void TrafficHistory::append(QVector<qint64> &v, qint64 x) {
    v.append(qMax<qint64>(x, 0));
    if (v.size() > kSeconds) v.removeFirst();
}

void TrafficHistory::push(qint64 up, qint64 down) {
    api::Traffic t;
    t.up = up;
    t.down = down;
    push(t);
}

void TrafficHistory::push(const api::Traffic &t) {
    append(m_up, t.up);
    append(m_down, t.down);
    m_hasSplit = t.hasSplit;
    if (t.hasSplit) {
        const qint64 rates[3] = {t.direct.sum(), t.proxy.sum(), t.reject.sum()};
        append(m_direct, rates[0]);
        append(m_proxy, rates[1]);
        append(m_reject, rates[2]);
        for (int i = 0; i < 3; ++i) m_totals[i] += qMax<qint64>(rates[i], 0);  // one event per second
        m_top.clear();
        for (const auto &e : t.top)
            m_top << QVariantMap{{"node", e.node}, {"group", e.group}, {"cls", e.cls}, {"up", e.up}, {"down", e.down}};
    }
    if (!m_watched) return;
    emit updated();
}

/**
 * 窗口和悬浮窗都不在屏幕上时不发 updated, 样本照记
 * .agents/notes/implemented/bug-fix/2026-12-28-client-hidden-traffic-unwatched.md
 */
void TrafficHistory::setWatched(bool on) {
    if (on == m_watched) return;
    m_watched = on;
    if (!on) return;
    emit updated();  // what was sampled meanwhile shows now
}

void TrafficHistory::clear() {
    m_up.clear();
    m_down.clear();
    m_direct.clear();
    m_proxy.clear();
    m_reject.clear();
    m_totals[0] = m_totals[1] = m_totals[2] = 0;
    m_top.clear();
    emit updated();
}

QString TrafficHistory::upText() const { return fmt::speed(up()); }
QString TrafficHistory::downText() const { return fmt::speed(down()); }

qint64 TrafficHistory::peak() const {
    qint64 p = 0;
    if (!m_up.isEmpty()) p = *std::max_element(m_up.cbegin(), m_up.cend());
    if (!m_down.isEmpty()) p = qMax(p, *std::max_element(m_down.cbegin(), m_down.cend()));
    return p;
}
