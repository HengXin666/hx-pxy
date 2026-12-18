#include "ui/speed_chart.h"

#include <QPainter>
#include <QPainterPath>
#include <cmath>

#include "core/format.h"
#include "models/traffic_history.h"

SpeedChart::SpeedChart(QQuickItem *parent) : QQuickPaintedItem(parent) {
    setAntialiasing(true);
    connect(this, &SpeedChart::styleChanged, this, [this] { update(); });
}

void SpeedChart::setHistory(TrafficHistory *h) {
    if (h == m_history) return;
    if (m_history) disconnect(m_history, nullptr, this, nullptr);
    m_history = h;
    if (h) connect(h, &TrafficHistory::updated, this, [this] { update(); });
    emit historyChanged();
    update();
}

qint64 SpeedChart::niceMax(qint64 peak) {
    const double v = qMax<double>(double(peak) * 1.15, 64 * 1024);
    const double mag = std::pow(10.0, std::floor(std::log10(v)));
    for (double m : {1.0, 2.0, 5.0, 10.0})
        if (v <= m * mag) return qint64(m * mag);
    return qint64(10 * mag);
}

namespace {

// Monotone-ish smoothing: cubic segments with control points at the horizontal midpoints (no overshoot below 0).
QPainterPath smoothLine(const QVector<QPointF> &pts) {
    QPainterPath path;
    if (pts.isEmpty()) return path;
    path.moveTo(pts.first());
    for (int i = 1; i < pts.size(); ++i) {
        const QPointF a = pts.at(i - 1), b = pts.at(i);
        const qreal mx = (a.x() + b.x()) / 2;
        path.cubicTo(QPointF(mx, a.y()), QPointF(mx, b.y()), b);
    }
    return path;
}

}  // namespace

void SpeedChart::paint(QPainter *p) {
    p->setRenderHint(QPainter::Antialiasing);
    const qreal w = width(), h = height();
    const qreal labelW = 64, top = 6, bottom = h - 4;
    const qreal left = 0, right = w - labelW;
    if (right <= 10 || bottom - top <= 10) return;

    const qint64 target = m_history ? niceMax(m_history->peak()) : niceMax(0);
    // Ease the axis toward the target so a burst rescales smoothly over a few samples.
    m_shownMax = m_shownMax <= 0 ? target : m_shownMax + (target - m_shownMax) * 0.35;
    if (std::abs(m_shownMax - target) < target * 0.01) m_shownMax = target;
    const qreal maxV = qMax<qreal>(m_shownMax, 1);

    QFont f = p->font();
    f.setPixelSize(11);
    p->setFont(f);
    for (int i = 0; i <= 3; ++i) {
        const qreal y = top + (bottom - top) * i / 3.0;
        p->setPen(QPen(m_gridColor, 1, i == 3 ? Qt::SolidLine : Qt::DashLine));
        p->drawLine(QPointF(left, y), QPointF(right, y));
        p->setPen(m_labelColor);
        const qint64 v = qint64(maxV * (3 - i) / 3.0);
        p->drawText(QRectF(right + 8, y - 8, labelW - 8, 16), Qt::AlignLeft | Qt::AlignVCenter,
                    i == 3 ? QStringLiteral("0") : fmt::speed(v));
    }
    if (!m_history) return;

    const qreal dx = (right - left) / (TrafficHistory::kSeconds - 1);
    const auto series = [&](const QVector<qint64> &vals, const QColor &c) {
        if (vals.size() < 2) return;
        QVector<QPointF> pts;
        pts.reserve(vals.size());
        const qreal x0 = right - dx * (vals.size() - 1);
        for (int i = 0; i < vals.size(); ++i)
            pts << QPointF(x0 + dx * i, bottom - (bottom - top) * qMin<qreal>(vals.at(i) / maxV, 1.0));
        const QPainterPath line = smoothLine(pts);
        QPainterPath area = line;
        area.lineTo(pts.last().x(), bottom);
        area.lineTo(pts.first().x(), bottom);
        area.closeSubpath();
        QLinearGradient g(0, top, 0, bottom);
        QColor c0 = c, c1 = c;
        c0.setAlphaF(0.28);
        c1.setAlphaF(0.02);
        g.setColorAt(0, c0);
        g.setColorAt(1, c1);
        p->fillPath(area, g);
        p->strokePath(line, QPen(c, 2, Qt::SolidLine, Qt::RoundCap, Qt::RoundJoin));
    };
    series(m_history->downs(), m_downColor);
    series(m_history->ups(), m_upColor);
}
