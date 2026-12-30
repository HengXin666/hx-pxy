#include "tray/tray_icon_renderer.h"

#include <QFile>
#include <QFont>
#include <QFontMetricsF>
#include <QPainter>
#include <QPainterPath>
#include <QPixmap>

#include "core/format.h"

namespace tray {

// Same colours as the Plasma widget (client/plasmoid main.qml): upload amber, download teal; darker variants
// on light panels so the digits keep contrast. Main.qml's SpeedBar uses the same four.
QColor upColor(bool dark) { return dark ? QColor("#f5a524") : QColor("#92400e"); }
QColor downColor(bool dark) { return dark ? QColor("#2dd4bf") : QColor("#115e59"); }

namespace {

QColor ink(bool dark) { return dark ? QColor("#f4f5f6") : QColor("#0e0f12"); }
QColor halo(bool dark) { return dark ? QColor(0, 0, 0, 150) : QColor(255, 255, 255, 170); }

// One size for both lines, fitted to the wider of the two and a typical-width reference so the
// size stays steady as rates change (a lone "0" would otherwise balloon).
QFont fitFont(const QString &a, const QString &b, const QString &ref, qreal maxW, qreal maxH) {
    QFont f;
    f.setFamilies({"Noto Sans", "DejaVu Sans", "Sans Serif"});
    f.setWeight(QFont::Bold);
    // no setStretch: QPainterPath::addText ignores synthetic stretch while QFontMetricsF counts it,
    // so a "fitted" condensed string would overflow the square
    f.setHintingPreference(QFont::PreferFullHinting);
    for (int px = int(maxH); px >= 5; --px) {
        f.setPixelSize(px);
        const QFontMetricsF m(f);
        const qreal w = qMax(m.horizontalAdvance(ref), qMax(m.horizontalAdvance(a), m.horizontalAdvance(b)));
        if (w <= maxW && m.capHeight() <= maxH * 0.78) return f;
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

    // Small icons drop the decimal (the tooltip has exact rates); 32 px and up show "1.2M".
    const bool tiny = size < 32;
    const QString a = tiny ? fmt::tinySpeed(up) : fmt::compactSpeed(up);
    const QString b = tiny ? fmt::tinySpeed(down) : fmt::compactSpeed(down);
    const QString ref = tiny ? QStringLiteral("88M") : QStringLiteral("8.8M");
    const qreal pad = s >= 32 ? 1.5 : 0.0;
    const qreal arrowW = qMax(3.0, s * (s >= 32 ? 0.2 : 0.16));
    const qreal gap = s >= 32 ? 1.5 : 0.5;
    const qreal lineH = (s - 2 * pad) / 2.0;
    // the halo stroke extends haloW/2 past the glyphs, keep it inside the square
    const qreal textW = s - 2 * pad - arrowW - gap - haloW;
    const QFont f = fitFont(a, b, ref, textW, lineH);
    const QFontMetricsF m(f);
    const qreal cap = m.capHeight();
    const qreal right = s - pad - haloW / 2.0;

    for (int line = 0; line < 2; ++line) {
        const qreal top = pad + line * lineH;
        const qreal baseline = top + (lineH + cap) / 2.0;
        const qreal ah = qMin(cap, arrowW * 0.9);
        const QRectF ar(pad, baseline - cap / 2 - ah / 2, arrowW, ah);
        const QColor c = line == 0 ? upColor(dark) : downColor(dark);
        arrow(p, ar, line == 0, c);
        // digits in the line colour like the widget; an idle rate (< 1 KB/s) is dimmed
        QColor fg = c;
        if ((line == 0 ? up : down) < 1024) fg.setAlphaF(0.6);
        text(p, line == 0 ? a : b, f, right, baseline, fg, halo(dark), haloW);
    }
    return img;
}

QIcon speedIcon(qint64 up, qint64 down, const IconStyle &style) {
    QIcon icon;
    for (int s : kSizes) icon.addPixmap(QPixmap::fromImage(renderSpeedIcon(up, down, s, style)));
    return icon;
}

QIcon appIcon() {
    QIcon icon;
    for (int size : {16, 32, 48, 64, 128, 256, 512}) {
        const QString path = QStringLiteral(":/icons/hx-pxy-%1.png").arg(size);
        if (QFile::exists(path)) icon.addFile(path, QSize(size, size));
    }
    return icon;
}

}  // namespace tray
