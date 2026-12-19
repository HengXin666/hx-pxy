// The last 120 seconds of up/down rates from the `traffic` event, for the speed chart and the tray.
#pragma once

#include <QObject>
#include <QVector>

class TrafficHistory : public QObject {
    Q_OBJECT
    Q_PROPERTY(qint64 up READ up NOTIFY updated)
    Q_PROPERTY(qint64 down READ down NOTIFY updated)
    Q_PROPERTY(QString upText READ upText NOTIFY updated)
    Q_PROPERTY(QString downText READ downText NOTIFY updated)
    Q_PROPERTY(qint64 peak READ peak NOTIFY updated)
    // the window as chart series (HX-UI-Qt AreaChart / Sparkline values), oldest first
    Q_PROPERTY(QList<qreal> upSeries READ upSeries NOTIFY updated)
    Q_PROPERTY(QList<qreal> downSeries READ downSeries NOTIFY updated)
public:
    static constexpr int kSeconds = 120;

    explicit TrafficHistory(QObject *parent = nullptr);

    void push(qint64 up, qint64 down);
    void clear();

    qint64 up() const { return m_up.isEmpty() ? 0 : m_up.last(); }
    qint64 down() const { return m_down.isEmpty() ? 0 : m_down.last(); }
    QString upText() const;
    QString downText() const;
    qint64 peak() const;  // largest sample in the window, either direction
    QList<qreal> upSeries() const { return series(m_up); }
    QList<qreal> downSeries() const { return series(m_down); }

    // Oldest first, at most kSeconds samples.
    const QVector<qint64> &ups() const { return m_up; }
    const QVector<qint64> &downs() const { return m_down; }

signals:
    void updated();

private:
    static QList<qreal> series(const QVector<qint64> &v) { return QList<qreal>(v.cbegin(), v.cend()); }
    QVector<qint64> m_up, m_down;
};
