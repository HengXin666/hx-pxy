#include "tray/tray_icon_renderer.h"

#include <QFont>
#include <QFontMetricsF>
#include <QPainter>
#include <QPainterPath>
#include <QPixmap>

#include "core/format.h"

namespace tray {

namespace {

// HX-UI chart colours: up = brand indigo, down = teal (chart-2); bright variants on dark panels.
QColor upColor(bool dark) { return dark ? QColor("#8f9cff") : QColor("#4c56d8"); }
QColor downColor(bool dark) { return dark ? QColor("#2fd6c9") : QColor("#00897f"); }
QColor ink(bool dark) { return dark ? QColor("#f4f5f6") : QColor("#0e0f12"); }
QColor halo(bool dark) { return dark ? QColor(0, 0, 0, 150) : QColor(255, 255, 255, 170); }

QFont fitFont(const QString &a, const QString &b, qreal maxW, qreal maxH) {
    QFont f;
    f.setFamilies({"Noto Sans", "DejaVu Sans", "Sans Serif"});
    f.setWeight(QFont::Bold);
    f.setStretch(QFont::SemiCondensed);
    f.setHintingPreference(QFont::PreferFullHinting);
    for (qreal px = maxH; px >= 5; px -= 0.5) {
        f.setPixelSize(qMax(5, int(px)));
        const QFontMetricsF m(f);
        if (qMax(m.horizontalAdvance(a), m.horizontalAdvance(b)) <= maxW && m.capHeight() <= maxH * 0.78) return f;
    }
    return f;
}

void arrow(QPainter &p, const QRectF &r, bool up, const QColor &c) {
    QPainterPath t;
    const qreal w = r.width();
    if (up) {
        t.moveTo(r.left() + w / 2, r.top());
        t.lineTo(r.right(), r.bottom());
        t.lineTo(r.left(), r.bottom());
    } else {
        t.moveTo(r.left(), r.top());
        t.lineTo(r.right(), r.top());
        t.lineTo(r.left() + w / 2, r.bottom());
    }
    t.closeSubpath();
    p.fillPath(t, c);
}

void text(QPainter &p, const QString &s, const QFont &f, qreal right, qreal baseline, const QColor &fg, const QColor &bg,
          qreal haloW) {
    QPainterPath path;
    const QFontMetricsF m(f);
    path.addText(right - m.horizontalAdvance(s), baseline, f, s);
    if (haloW > 0) {
        QPen pen(bg, haloW, Qt::SolidLine, Qt::RoundCap, Qt::RoundJoin);
        p.strokePath(path, pen);
    }
    p.fillPath(path, fg);
}

}  // namespace

QImage renderSpeedIcon(qint64 up, qint64 down, int size, const IconStyle &style, qreal dpr) {
    const int px = qRound(size * dpr);
    QImage img(px, px, QImage::Format_ARGB32_Premultiplied);
    img.fill(Qt::transparent);
    img.setDevicePixelRatio(dpr);
    QPainter p(&img);
    p.setRenderHint(QPainter::Antialiasing);
    p.setRenderHint(QPainter::TextAntialiasing);
    const bool dark = style.darkPanel;
    const qreal s = size;
    const qreal haloW = s >= 24 ? 1.6 : 1.2;

    if (!style.connected) {
        // Disconnected: a hollow ring with a slash, dimmed; no numbers that could be mistaken for live rates.
        QColor c = ink(dark);
        c.setAlphaF(0.75);
        const qreal m = s * 0.18;
        QPen pen(c, qMax(1.5, s * 0.09));
        p.setPen(pen);
        p.drawEllipse(QRectF(m, m, s - 2 * m, s - 2 * m));
        pen.setColor(QColor(dark ? "#fc5855" : "#df2225"));
        p.setPen(pen);
        p.drawLine(QPointF(s * 0.28, s * 0.72), QPointF(s * 0.72, s * 0.28));
        return img;
    }

    const QString a = fmt::compactSpeed(up);
    const QString b = fmt::compactSpeed(down);
    const qreal pad = s >= 32 ? 1.5 : 0.5;
    const qreal arrowW = qMax(3.0, s * 0.2);
    const qreal gap = s >= 32 ? 1.5 : 1.0;
    const qreal lineH = (s - 2 * pad) / 2.0;
    const qreal textW = s - 2 * pad - arrowW - gap;
    const QFont f = fitFont(a, b, textW, lineH);
    const QFontMetricsF m(f);
    const qreal cap = m.capHeight();
    const qreal right = s - pad;

    for (int line = 0; line < 2; ++line) {
        const qreal top = pad + line * lineH;
        const qreal baseline = top + (lineH + cap) / 2.0;
        const qreal ah = qMin(cap, arrowW * 0.9);
        const QRectF ar(pad, baseline - cap / 2 - ah / 2, arrowW, ah);
        const QColor c = line == 0 ? upColor(dark) : downColor(dark);
        arrow(p, ar, line == 0, c);
        text(p, line == 0 ? a : b, f, right, baseline, ink(dark), halo(dark), haloW);
    }
    return img;
}

QIcon speedIcon(qint64 up, qint64 down, const IconStyle &style) {
    QIcon icon;
    for (int s : kSizes) icon.addPixmap(QPixmap::fromImage(renderSpeedIcon(up, down, s, style)));
    return icon;
}

}  // namespace tray
