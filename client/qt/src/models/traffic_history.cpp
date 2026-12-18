#include "models/traffic_history.h"

#include <algorithm>

#include "core/format.h"

TrafficHistory::TrafficHistory(QObject *parent) : QObject(parent) {
    m_up.reserve(kSeconds + 1);
    m_down.reserve(kSeconds + 1);
}

void TrafficHistory::push(qint64 up, qint64 down) {
    m_up.append(qMax<qint64>(up, 0));
    m_down.append(qMax<qint64>(down, 0));
    if (m_up.size() > kSeconds) m_up.removeFirst();
    if (m_down.size() > kSeconds) m_down.removeFirst();
    emit updated();
}

void TrafficHistory::clear() {
    m_up.clear();
    m_down.clear();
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
