// The last 120 seconds of up/down rates from the `traffic` event, for the speed chart and the tray.
#pragma once

#include <QObject>
#include <QVariantList>
#include <QVector>

#include "api/types.h"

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
    // the split by final hop (CLIENT_API §3.4.1), up+down per class: series, the current rate and the bytes seen
    // since this window opened (sum of the per-second rates); hasSplit is false against an older daemon
    Q_PROPERTY(bool hasSplit READ hasSplit NOTIFY updated)
    Q_PROPERTY(QList<qreal> directSeries READ directSeries NOTIFY updated)
    Q_PROPERTY(QList<qreal> proxySeries READ proxySeries NOTIFY updated)
    Q_PROPERTY(QList<qreal> rejectSeries READ rejectSeries NOTIFY updated)
    Q_PROPERTY(qint64 directRate READ directRate NOTIFY updated)
    Q_PROPERTY(qint64 proxyRate READ proxyRate NOTIFY updated)
    Q_PROPERTY(qint64 rejectRate READ rejectRate NOTIFY updated)
    Q_PROPERTY(qint64 directTotal READ directTotal NOTIFY updated)
    Q_PROPERTY(qint64 proxyTotal READ proxyTotal NOTIFY updated)
    Q_PROPERTY(qint64 rejectTotal READ rejectTotal NOTIFY updated)
    // [{node, group, cls, up, down}] busiest outbounds now
    Q_PROPERTY(QVariantList top READ top NOTIFY updated)
public:
    static constexpr int kSeconds = 120;

    explicit TrafficHistory(QObject *parent = nullptr);

    // Off screen nothing reads the rates but the tray, which samples them on its own timer: unwatched, samples are
    // still kept but `updated` (every binding of the window re-evaluating and laying out its text) waits until
    // something watches again.
    void setWatched(bool on);
    bool watched() const { return m_watched; }

    void push(qint64 up, qint64 down);
    void push(const api::Traffic &t);
    void clear();

    bool hasSplit() const { return m_hasSplit; }
    QList<qreal> directSeries() const { return series(m_direct); }
    QList<qreal> proxySeries() const { return series(m_proxy); }
    QList<qreal> rejectSeries() const { return series(m_reject); }
    qint64 directRate() const { return m_direct.isEmpty() ? 0 : m_direct.last(); }
    qint64 proxyRate() const { return m_proxy.isEmpty() ? 0 : m_proxy.last(); }
    qint64 rejectRate() const { return m_reject.isEmpty() ? 0 : m_reject.last(); }
    qint64 directTotal() const { return m_totals[0]; }
    qint64 proxyTotal() const { return m_totals[1]; }
    qint64 rejectTotal() const { return m_totals[2]; }
    QVariantList top() const { return m_top; }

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
    static void append(QVector<qint64> &v, qint64 x);
    QVector<qint64> m_up, m_down, m_direct, m_proxy, m_reject;
    qint64 m_totals[3] = {0, 0, 0};
    bool m_hasSplit = false;
    bool m_watched = true;
    QVariantList m_top;
};
