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
    // Nice steps in the binary units the labels use (KB/s = 1024 B/s), so the top line reads "10.0 MB/s".
    double v = qMax<double>(double(peak) * 1.05, 64 * 1024);
    double unit = 1;
    while (v >= 1024 * unit) unit *= 1024;
    const double x = v / unit;  // [1, 1024)
    for (double m : {1.0, 2.0, 3.0, 4.0, 6.0, 8.0, 10.0, 15.0, 20.0, 30.0, 40.0, 60.0, 80.0, 100.0, 150.0, 200.0, 300.0,
                     400.0, 600.0, 800.0, 1000.0})
        if (x <= m) return qint64(m * unit);
    return qint64(1024 * unit);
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

    // The axis snaps to a round value so its labels stay readable (no eased in-between scales).
    const qreal maxV = qreal(m_history ? niceMax(m_history->peak()) : niceMax(0));

    QFont f = p->font();
    f.setPixelSize(11);
    p->setFont(f);
    constexpr int kLines = 4;
    for (int i = 0; i <= kLines; ++i) {
        const qreal y = top + (bottom - top) * i / qreal(kLines);
        p->setPen(QPen(m_gridColor, 1, i == kLines ? Qt::SolidLine : Qt::DashLine));
        p->drawLine(QPointF(left, y), QPointF(right, y));
        if (i % 2) continue;  // label every other line: top, middle, zero
        p->setPen(m_labelColor);
        const qint64 v = qint64(maxV * (kLines - i) / kLines);
        p->drawText(QRectF(right + 8, y - 8, labelW - 8, 16), Qt::AlignLeft | Qt::AlignVCenter,
                    i == kLines ? QStringLiteral("0") : fmt::speed(v));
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
