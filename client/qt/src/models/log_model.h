// Log lines from the `log` event: a capped ring (oldest rows drop off the top), appended in batches at most
// every 120 ms so a log burst costs one model update; pausing holds new lines until resumed.
#pragma once

#include <QAbstractListModel>
#include <QSortFilterProxyModel>
#include <QTimer>
#include <deque>

#include "api/types.h"

class LogModel : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(bool paused READ paused WRITE setPaused NOTIFY pausedChanged)
    Q_PROPERTY(int count READ rowCount NOTIFY countChanged)
    Q_PROPERTY(int held READ held NOTIFY heldChanged)
public:
    enum Role { TimeTextRole = Qt::UserRole + 1, LevelRole, LevelRankRole, SourceRole, MessageRole };

    explicit LogModel(int capacity = 5000, QObject *parent = nullptr);

    int rowCount(const QModelIndex &parent = {}) const override;
    QVariant data(const QModelIndex &index, int role) const override;
    QHash<int, QByteArray> roleNames() const override;

    void push(const api::LogEntry &e);
    void flush();  // apply pending lines now (tests; normally the batch timer does it)
    Q_INVOKABLE void clear();

    bool paused() const { return m_paused; }
    void setPaused(bool p);
    int held() const { return int(m_pending.size()); }
    int capacity() const { return m_cap; }

    static int levelRank(const QString &level);  // debug 0, info 1, warning 2, error 3

signals:
    void pausedChanged();
    void countChanged();
    void heldChanged();

private:
    std::deque<api::LogEntry> m_rows;
    std::deque<api::LogEntry> m_pending;
    QTimer m_batch;
    int m_cap;
    bool m_paused = false;
};

class LogFilter : public QSortFilterProxyModel {
    Q_OBJECT
    Q_PROPERTY(int minLevel READ minLevel WRITE setMinLevel NOTIFY changed)
    Q_PROPERTY(QString text READ text WRITE setText NOTIFY changed)
    Q_PROPERTY(int count READ rowCount NOTIFY countChanged)
public:
    explicit LogFilter(LogModel *src, QObject *parent = nullptr);
    int minLevel() const { return m_min; }
    void setMinLevel(int l);
    QString text() const { return m_text; }
    void setText(const QString &t);

signals:
    void changed();
    void countChanged();

protected:
    bool filterAcceptsRow(int row, const QModelIndex &parent) const override;

private:
    void refilter();
    int m_min = 0;
    QString m_text;
};
