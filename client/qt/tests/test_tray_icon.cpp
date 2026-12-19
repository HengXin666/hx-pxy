// Tray icon rendering: right size, visible ink on both panel kinds, text fits, and speed formatting.
#include <QGuiApplication>
#include <QTest>

#include "core/format.h"
#include "tray/tray_icon_renderer.h"

namespace {

int inkPixels(const QImage &img) {
    int n = 0;
    for (int y = 0; y < img.height(); ++y)
        for (int x = 0; x < img.width(); ++x)
            if (qAlpha(img.pixel(x, y)) > 128) ++n;
    return n;
}

// Mean luminance of opaque pixels: light text on dark panels, dark text on light ones.
double meanLuma(const QImage &img) {
    double sum = 0;
    int n = 0;
    for (int y = 0; y < img.height(); ++y)
        for (int x = 0; x < img.width(); ++x) {
            const QRgb p = img.pixel(x, y);
            if (qAlpha(p) < 200) continue;
            sum += qGray(p);
            ++n;
        }
    return n ? sum / n : -1;
}

}  // namespace

class TestTrayIcon : public QObject {
    Q_OBJECT
private slots:
    void sizes_data() {
        QTest::addColumn<int>("size");
        for (int s : {16, 22, 24, 32, 48}) QTest::newRow(QByteArray::number(s)) << s;
    }
    void sizes() {
        QFETCH(int, size);
        for (bool dark : {true, false}) {
            const QImage img = tray::renderSpeedIcon(1258291, 38797312, size, {dark, true});
            QCOMPARE(img.size(), QSize(size, size));
            const int ink = inkPixels(img);
            QVERIFY2(ink > size * size / 12, qPrintable(QStringLiteral("too little ink: %1").arg(ink)));
            QVERIFY2(ink < size * size * 3 / 4, "icon is a blob");
            // Leave the outermost column mostly clear: text fitted inside the square.
            int edge = 0;
            for (int y = 0; y < size; ++y) edge += qAlpha(img.pixel(size - 1, y)) > 200;
            QVERIFY(edge < size / 2);
        }
    }
    void contrast() {
        const double onDark = meanLuma(tray::renderSpeedIcon(999, 999999, 32, {true, true}));
        const double onLight = meanLuma(tray::renderSpeedIcon(999, 999999, 32, {false, true}));
        // coloured digits (amber / teal) narrow the gap the old white / black ink had; brighter on dark panels still
        QVERIFY2(onDark > onLight + 12, qPrintable(QStringLiteral("%1 vs %2").arg(onDark).arg(onLight)));
    }
    // Widget colours (2026-12-19, 0.2.1): the upload line is amber (red > blue), the download line teal (blue > red).
    void lineColours() {
        for (bool dark : {true, false}) {
            const QImage img = tray::renderSpeedIcon(2 << 20, 3 << 20, 32, {dark, true});
            qint64 r[2] = {0, 0}, b[2] = {0, 0};
            for (int y = 0; y < 32; ++y)
                for (int x = 0; x < 32; ++x) {
                    const QRgb p = img.pixel(x, y);
                    if (qAlpha(p) < 230) continue;
                    r[y >= 16] += qRed(p);
                    b[y >= 16] += qBlue(p);
                }
            QVERIFY2(r[0] > b[0] * 2, "upload line is not amber");
            QVERIFY2(b[1] > r[1] * 2, "download line is not teal");
        }
    }
    void hiDpi() {
        const QImage img = tray::renderSpeedIcon(1, 2, 22, {true, true}, 2.0);
        QCOMPARE(img.size(), QSize(44, 44));
        QCOMPARE(img.devicePixelRatio(), 2.0);
    }
    void offline() {
        const QImage img = tray::renderSpeedIcon(0, 0, 24, {true, false});
        QVERIFY(inkPixels(img) > 20);
    }
    void icon() {
        const QIcon icon = tray::speedIcon(100, 200, {true, true});
        QVERIFY(!icon.isNull());
        QVERIFY(icon.availableSizes().contains(QSize(22, 22)));
        QVERIFY(icon.availableSizes().contains(QSize(32, 32)));
    }
    void compactSpeed() {
        QCOMPARE(fmt::compactSpeed(0), QString("0"));
        QCOMPARE(fmt::compactSpeed(999), QString("999B"));
        QCOMPARE(fmt::compactSpeed(1023), QString("1.0K"));
        QCOMPARE(fmt::compactSpeed(12 * 1024), QString("12K"));
        QCOMPARE(fmt::compactSpeed(1258291), QString("1.2M"));
        QCOMPARE(fmt::compactSpeed(38797312), QString("37M"));
        QCOMPARE(fmt::compactSpeed(1023LL * 1024 * 1024), QString("1.0G"));
        for (qint64 v = 1; v < (1LL << 40); v = v * 3 + 7) QVERIFY(fmt::compactSpeed(v).size() <= 4);
        QCOMPARE(fmt::tinySpeed(0), QString("0"));
        QCOMPARE(fmt::tinySpeed(845), QString("<1K"));
        QCOMPARE(fmt::tinySpeed(1258291), QString("1M"));
        QCOMPARE(fmt::tinySpeed(38797312), QString("37M"));
        QCOMPARE(fmt::bytes(549755813888), QString("512 GB"));
        QCOMPARE(fmt::speed(1536), QString("1.50 KB/s"));
    }
};

QTEST_MAIN(TestTrayIcon)
#include "test_tray_icon.moc"
