#include "models/terminal_buffer.h"

TerminalBuffer::TerminalBuffer(int maxLines, QObject *parent) : QAbstractListModel(parent), m_max(maxLines) {}

int TerminalBuffer::rowCount(const QModelIndex &parent) const { return parent.isValid() ? 0 : count(); }

QVariant TerminalBuffer::data(const QModelIndex &index, int role) const {
    if (!index.isValid() || index.row() >= count()) return {};
    if (role == TextRole || role == Qt::DisplayRole) return m_lines.at(index.row());
    if (role == NoticeRole) return m_notice.at(index.row());
    return {};
}

QHash<int, QByteArray> TerminalBuffer::roleNames() const { return {{TextRole, "text"}, {NoticeRole, "notice"}}; }

static int param(const QString &params, int fallback) {
    bool ok = false;
    const int n = params.section(QLatin1Char(';'), 0, 0).toInt(&ok);
    return ok && n > 0 ? n : fallback;
}

void TerminalBuffer::put(QChar c) {
    QString &line = m_work.last();
    if (m_col > line.size()) line.append(QString(m_col - line.size(), QLatin1Char(' ')));
    if (m_col < line.size()) {
        line[m_col] = c;
    } else {
        line.append(c);
    }
    ++m_col;
}

void TerminalBuffer::csi(QChar final) {
    QString &line = m_work.last();
    const QString params = m_params.startsWith(QLatin1Char('?')) ? QString() : m_params;
    switch (final.unicode()) {
    case 'C': m_col += param(params, 1); break;
    case 'D': m_col = qMax(0, m_col - param(params, 1)); break;
    case 'G': m_col = param(params, 1) - 1; break;
    case 'K': {
        const int mode = params.isEmpty() ? 0 : params.toInt();
        if (mode == 0) line.truncate(m_col);
        else if (mode == 1) line.replace(0, qMin(m_col + 1, int(line.size())), QString(qMin(m_col + 1, int(line.size())), QLatin1Char(' ')));
        else line.clear();
        break;
    }
    case 'P': line.remove(m_col, param(params, 1)); break;
    case '@':
        if (m_col <= line.size()) line.insert(m_col, QString(param(params, 1), QLatin1Char(' ')));
        break;
    case 'J':
        if (params == QLatin1String("2") || params == QLatin1String("3")) {
            m_work = {QString()};
            m_reset = true;
            m_col = 0;
        }
        break;
    default: break;  // colours, cursor addressing, modes: not drawn by a line renderer
    }
}

/**
 * 远程终端: 行式渲染, 只认 shell 行编辑用到的控制序列
 * .agents/notes/implemented/feature/2026-12-20-remote-terminal.md
 */
void TerminalBuffer::feed(const QByteArray &bytes) {
    const QString text = m_utf8.decode(bytes);
    m_work = {m_lines.last()};
    m_reset = false;
    for (const QChar c : text) {
        const ushort u = c.unicode();
        switch (m_parse) {
        case Parse::Text:
            if (u == 0x1b) m_parse = Parse::Escape;
            else if (u == '\n') { m_work.append(QString()); m_col = 0; }
            else if (u == '\r') m_col = 0;
            else if (u == '\b') m_col = qMax(0, m_col - 1);
            else if (u == '\t') m_col = (m_col / 8 + 1) * 8;  // moves the cursor; put() pads past the end
            else if (u >= 0x20 && u != 0x7f) put(c);
            break;
        case Parse::Escape:
            m_params.clear();
            m_parse = u == '[' ? Parse::Csi : u == ']' ? Parse::Osc : (u == '(' || u == ')') ? Parse::Charset : Parse::Text;
            break;
        case Parse::Charset: m_parse = Parse::Text; break;
        case Parse::Csi:
            if (u >= 0x40 && u <= 0x7e) {
                csi(c);
                m_parse = Parse::Text;
            } else if (m_params.size() < 32) {
                m_params.append(c);
            }
            break;
        case Parse::Osc:
            if (u == 0x07) m_parse = Parse::Text;
            else if (u == 0x1b) m_parse = Parse::OscEscape;
            break;
        case Parse::OscEscape: m_parse = u == '\\' ? Parse::Text : Parse::Osc; break;
        }
    }
    commit(m_work, m_reset);
}

void TerminalBuffer::commit(QStringList pending, bool reset) {
    const int before = count();
    if (reset) {
        beginResetModel();
        m_lines = pending;
        m_notice = QList<bool>(pending.size(), false);
        endResetModel();
    } else {
        const int last = before - 1;
        if (m_lines.at(last) != pending.first()) {
            m_lines[last] = pending.first();
            emit dataChanged(index(last), index(last));
        }
        if (pending.size() > 1) {
            beginInsertRows({}, before, before + int(pending.size()) - 2);
            for (int i = 1; i < pending.size(); ++i) {
                m_lines.append(pending.at(i));
                m_notice.append(false);
            }
            endInsertRows();
        }
    }
    if (count() > m_max) {
        const int excess = count() - m_max;
        beginRemoveRows({}, 0, excess - 1);
        m_lines.remove(0, excess);
        m_notice.remove(0, excess);
        endRemoveRows();
    }
    if (count() != before) emit countChanged();
}

void TerminalBuffer::notice(const QString &text) {
    const int before = count();
    const int last = before - 1;
    if (m_lines.at(last).isEmpty()) {
        m_lines[last] = text;
        m_notice[last] = true;
        emit dataChanged(index(last), index(last));
    } else {
        beginInsertRows({}, before, before);
        m_lines.append(text);
        m_notice.append(true);
        endInsertRows();
    }
    beginInsertRows({}, count(), count());
    m_lines.append(QString());
    m_notice.append(false);
    endInsertRows();
    m_col = 0;
    emit countChanged();
}

void TerminalBuffer::clear() {
    beginResetModel();
    m_lines = {QString()};
    m_notice = {false};
    m_col = 0;
    endResetModel();
    emit countChanged();
}
