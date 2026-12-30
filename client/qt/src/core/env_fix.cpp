#include "core/env_fix.h"

#include <QJsonArray>
#include <QJsonDocument>
#include <QVariantMap>

#include "api/api_client.h"
#include "core/error_text.h"

namespace {
const QString kBase = QStringLiteral("/envfix");

QDateTime parseTime(const QJsonValue &v) {
    return QDateTime::fromString(v.toString(), Qt::ISODateWithMs);
}

QString localTime(const QDateTime &t) {
    return t.isValid() ? t.toLocalTime().toString(QStringLiteral("yyyy-MM-dd HH:mm:ss")) : QString();
}
}  // namespace

// Why: .agents/notes/implemented/feature/2026-12-29-env-repair.md
EnvFix::EnvFix(api::ApiClient *api, QObject *parent) : QObject(parent), m_api(api) {}

QString EnvFix::kindLabel(const QString &kind) {
    if (kind == QLatin1String("system_proxy")) return QStringLiteral("桌面代理");
    if (kind == QLatin1String("environment_file")) return QStringLiteral("环境变量");
    if (kind == QLatin1String("ip_rule")) return QStringLiteral("ip rule");
    if (kind == QLatin1String("stale_mihomo")) return QStringLiteral("残留 Mihomo");
    if (kind == QLatin1String("foreign_port")) return QStringLiteral("端口被占");
    if (kind == QLatin1String("resolv_conf")) return QStringLiteral("DNS 配置");
    if (kind == QLatin1String("git_proxy")) return QStringLiteral("git 代理");
    return kind;
}

QString EnvFix::privilegeLabel(const QString &privilege) {
    if (privilege == QLatin1String("user")) return QStringLiteral("可修复");
    if (privilege == QLatin1String("net_admin")) return QStringLiteral("可修复 · 网络权限");
    if (privilege == QLatin1String("root")) return QStringLiteral("需 root, 手动执行");
    return QStringLiteral("只报告");
}

QString EnvFix::statusLabel(const QString &status) {
    if (status == QLatin1String("done")) return QStringLiteral("已修复");
    if (status == QLatin1String("gone")) return QStringLiteral("已不存在");
    if (status == QLatin1String("manual")) return QStringLiteral("需手动");
    if (status == QLatin1String("no_privilege")) return QStringLiteral("权限不足");
    if (status == QLatin1String("failed")) return QStringLiteral("失败");
    return status;
}

QList<EnvFix::Action> EnvFix::parsePlan(const QJsonObject &o) {
    QList<Action> out;
    for (const auto &v : o.value("actions").toArray()) {
        const QJsonObject a = v.toObject();
        Action act;
        act.id = a.value("id").toString();
        act.kind = a.value("kind").toString();
        act.privilege = a.value("privilege").toString();
        act.target = a.value("target").toString();
        act.summary = a.value("summary").toString();
        act.manual = a.value("manual").toString();
        act.undoable = a.value("undoable").toBool();
        if (!act.id.isEmpty()) out << act;
    }
    return out;
}

QList<EnvFix::Outcome> EnvFix::parseResults(const QJsonObject &o) {
    QList<Outcome> out;
    for (const auto &v : o.value("results").toArray()) {
        const QJsonObject r = v.toObject();
        out << Outcome{r.value("id").toString(), r.value("status").toString(), r.value("manual").toString(),
                       r.value("error").toString()};
    }
    return out;
}

QList<EnvFix::Backup> EnvFix::parseBackups(const QJsonObject &o) {
    QList<Backup> out;
    for (const auto &v : o.value("backups").toArray()) {
        const QJsonObject b = v.toObject();
        Backup backup;
        backup.id = b.value("id").toString();
        backup.createdAt = parseTime(b.value("createdAt"));
        backup.undoneAt = parseTime(b.value("undoneAt"));
        for (const auto &e : b.value("entries").toArray()) {
            const QJsonObject action = e.toObject().value("action").toObject();
            const QString summary = action.value("summary").toString();
            backup.entries << (summary.isEmpty() ? action.value("target").toString() : summary);
        }
        if (!backup.id.isEmpty()) out << backup;
    }
    return out;
}

QVariantList EnvFix::actions() const {
    QVariantList out;
    for (const auto &a : m_actions)
        out << QVariantMap{{"id", a.id},
                           {"kind", a.kind},
                           {"kindLabel", kindLabel(a.kind)},
                           {"privilege", a.privilege},
                           {"privilegeLabel", privilegeLabel(a.privilege)},
                           {"target", a.target},
                           {"summary", a.summary},
                           {"manual", a.manual},
                           {"undoable", a.undoable},
                           {"runnable", a.runnable()},
                           {"checked", m_checked.contains(a.id)}};
    return out;
}

QVariantList EnvFix::results() const {
    QHash<QString, QString> summaries;
    for (const auto &a : m_actions) summaries.insert(a.id, a.summary);
    QVariantList out;
    for (const auto &r : m_results)
        out << QVariantMap{{"id", r.id},
                           {"summary", summaries.value(r.id, r.id)},
                           {"status", r.status},
                           {"statusLabel", statusLabel(r.status)},
                           {"ok", r.status == QLatin1String("done") || r.status == QLatin1String("gone")},
                           {"manual", r.manual},
                           {"error", r.error}};
    return out;
}

QVariantList EnvFix::backups() const {
    QVariantList out;
    for (const auto &b : m_backups)
        out << QVariantMap{{"id", b.id},
                           {"createdAt", localTime(b.createdAt)},
                           {"entries", b.entries},
                           {"undone", b.undoneAt.isValid()},
                           {"undoneAt", localTime(b.undoneAt)}};
    return out;
}

QStringList EnvFix::selectedIds() const {
    QStringList ids;
    for (const auto &a : m_actions)
        if (a.runnable() && m_checked.contains(a.id)) ids << a.id;
    return ids;
}

void EnvFix::setChecked(const QString &id, bool on) {
    for (const auto &a : m_actions) {
        if (a.id != id) continue;
        if (!a.runnable() || m_checked.contains(id) == on) return;
        if (on)
            m_checked.insert(id);
        else
            m_checked.remove(id);
        emit changed();
        return;
    }
}

bool EnvFix::begin(const QString &what, bool clearMessages) {
    if (!m_busy.isEmpty() || !m_api) return false;
    m_busy = what;
    if (clearMessages) {
        m_error.clear();
        m_notice.clear();
    }
    emit changed();
    return true;
}

void EnvFix::fail(const api::Reply &r) {
    m_busy.clear();
    m_error = errtext::forCode(r.code, r.message);
    emit changed();
}

void EnvFix::preview() {
    if (!begin(QStringLiteral("preview"))) return;
    m_api->get(kBase, this, [this](const api::Reply &r) {
        if (!r.ok()) {
            if (r.status == 404) {
                m_busy.clear();
                m_error = QStringLiteral("这个 hx-pxyd 还没有修复环境, 先更新守护进程");
                emit changed();
                return;
            }
            fail(r);
            return;
        }
        m_actions = parsePlan(r.json().object());
        m_checked.clear();
        for (const auto &a : m_actions)
            if (checkedByDefault(a)) m_checked.insert(a.id);
        m_previewed = true;
        m_applied = false;
        m_results.clear();
        m_backupId.clear();
        m_busy.clear();
        emit changed();
        loadBackups();
    });
}

void EnvFix::apply() {
    const QStringList ids = selectedIds();
    if (ids.isEmpty() || !begin(QStringLiteral("apply"))) return;
    const QJsonDocument body(QJsonObject{{"ids", QJsonArray::fromStringList(ids)}});
    m_api->sendJson("POST", kBase + QStringLiteral("/apply"), body, this, [this](const api::Reply &r) {
        if (!r.ok()) {
            fail(r);
            return;
        }
        const QJsonObject o = r.json().object();
        m_results = parseResults(o);
        m_backupId = o.value("backupId").toString();
        m_applied = true;
        m_checked.clear();
        m_busy.clear();
        emit changed();
        loadBackups();
    }, false);
}

void EnvFix::loadBackups() {
    // keeps the notice or error of the apply / undo that asked for the reload
    if (!begin(QStringLiteral("backups"), false)) return;
    m_api->get(kBase + QStringLiteral("/backups"), this, [this](const api::Reply &r) {
        if (!r.ok()) {
            fail(r);
            return;
        }
        m_backups = parseBackups(r.json().object());
        m_busy.clear();
        emit changed();
    });
}

void EnvFix::undo(const QString &backupId) {
    if (backupId.isEmpty() || !begin(QStringLiteral("undo"))) return;
    const QString path = kBase + QStringLiteral("/backups/") + api::ApiClient::seg(backupId) + QStringLiteral("/undo");
    m_api->sendJson("POST", path, QJsonDocument(QJsonObject{}), this, [this](const api::Reply &r) {
        m_busy.clear();
        if (r.ok()) {
            m_notice = QStringLiteral("已撤销, 原值已写回");
        } else if (r.code == QLatin1String("undo_incomplete")) {
            m_error = QStringLiteral("部分没有写回: ") + r.message;
        } else if (r.status == 404) {
            m_error = QStringLiteral("这份备份已不存在");
        } else {
            m_error = errtext::forCode(r.code, r.message);
        }
        emit changed();
        loadBackups();  // undoneAt, and whatever a partial undo left
    }, false);
}
