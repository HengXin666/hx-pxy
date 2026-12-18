// Live up/down rate chart (last 120 s) painted in C++; repaints only when a traffic sample arrives.
#pragma once

#include <QColor>
#include <QPointer>
#include <QQuickPaintedItem>
#include <QtQml/qqmlregistration.h>

#include "models/traffic_history.h"

class SpeedChart : public QQuickPaintedItem {
    Q_OBJECT
    QML_ELEMENT
    Q_PROPERTY(TrafficHistory *history READ history WRITE setHistory NOTIFY historyChanged)
    Q_PROPERTY(QColor upColor MEMBER m_upColor NOTIFY styleChanged)
    Q_PROPERTY(QColor downColor MEMBER m_downColor NOTIFY styleChanged)
    Q_PROPERTY(QColor gridColor MEMBER m_gridColor NOTIFY styleChanged)
    Q_PROPERTY(QColor labelColor MEMBER m_labelColor NOTIFY styleChanged)
public:
    explicit SpeedChart(QQuickItem *parent = nullptr);

    TrafficHistory *history() const { return m_history; }
    void setHistory(TrafficHistory *h);
    void paint(QPainter *p) override;

    // Rounds a peak up to a "nice" axis maximum (1, 2, 5 x 10^n bytes/s), never below 64 KB/s.
    static qint64 niceMax(qint64 peak);

signals:
    void historyChanged();
    void styleChanged();

private:
    QPointer<TrafficHistory> m_history;
    QColor m_upColor{"#7989ff"}, m_downColor{"#00b9b2"}, m_gridColor{0, 0, 0, 30}, m_labelColor{"#9b9ea6"};
    qreal m_shownMax = 0;  // eased axis maximum so the scale does not jump
};
