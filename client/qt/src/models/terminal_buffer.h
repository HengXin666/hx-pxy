// The remote terminal's screen as lines (docs/CLIENT_UNIFY.md §8 U6): PTY output bytes in, one row per line out.
// It is a line-based renderer, not a terminal emulator: carriage return, backspace, tab and the cursor and erase
// sequences a shell's line editor uses (CSI C D G K P @, CSI 2J) are applied to the last line; every other escape
// sequence (colours, OSC titles, bracketed paste, cursor addressing) is dropped. Full-screen programs (vim, top,
// less) do not render. Input split across chunks (a UTF-8 character, an escape sequence) is carried over.
#pragma once

#include <QAbstractListModel>
#include <QStringDecoder>
#include <QStringList>

class TerminalBuffer : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(int count READ count NOTIFY countChanged)
public:
    enum Role { TextRole = Qt::UserRole + 1, NoticeRole };

    explicit TerminalBuffer(int maxLines = 3000, QObject *parent = nullptr);

    int rowCount(const QModelIndex &parent = {}) const override;
    QVariant data(const QModelIndex &index, int role) const override;
    QHash<int, QByteArray> roleNames() const override;

    int count() const { return int(m_lines.size()); }
    QStringList lines() const { return m_lines; }

    void feed(const QByteArray &bytes);
    // A line of the client's own (connection lost, reconnected), shown apart from the shell's output.
    void notice(const QString &text);
    Q_INVOKABLE void clear();

signals:
    void countChanged();

private:
    enum class Parse { Text, Escape, Charset, Csi, Osc, OscEscape };
    void csi(QChar final);
    void put(QChar c);
    void commit(QStringList pending, bool reset);

    int m_max;
    QStringList m_lines{QString()};
    QList<bool> m_notice{false};
    QStringDecoder m_utf8{QStringDecoder::Utf8};
    Parse m_parse = Parse::Text;
    QString m_params;
    // editing state of the feed in progress: the last line and the lines after it
    QStringList m_work;
    bool m_reset = false;
    int m_col = 0;
};
