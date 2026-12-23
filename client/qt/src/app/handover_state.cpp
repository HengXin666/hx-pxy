#include "app/handover_state.h"

#include <QDir>
#include <QFile>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSaveFile>
#include <QStandardPaths>

QByteArray HandoverState::toJson() const {
    QJsonObject o{{"page", page},
                  {"hidden", hidden},
                  {"remoteTarget", remoteTarget},
                  {"fromVersion", fromVersion},
                  {"writtenAtMs", writtenAtMs}};
    if (geometry.isValid())
        o.insert("geometry", QJsonObject{{"x", geometry.x()}, {"y", geometry.y()}, {"w", geometry.width()}, {"h", geometry.height()}});
    return QJsonDocument(o).toJson(QJsonDocument::Compact);
}

std::optional<HandoverState> HandoverState::fromJson(const QByteArray &json) {
    const QJsonDocument doc = QJsonDocument::fromJson(json);
    if (!doc.isObject()) return std::nullopt;
    const QJsonObject o = doc.object();
    HandoverState s;
    s.page = o.value("page").toInt();
    s.hidden = o.value("hidden").toBool();
    s.remoteTarget = o.value("remoteTarget").toString();
    s.fromVersion = o.value("fromVersion").toString();
    s.writtenAtMs = qint64(o.value("writtenAtMs").toDouble());
    const QJsonObject g = o.value("geometry").toObject();
    if (g.value("w").toInt() > 0 && g.value("h").toInt() > 0)
        s.geometry = QRect(g.value("x").toInt(), g.value("y").toInt(), g.value("w").toInt(), g.value("h").toInt());
    return s;
}

QString HandoverState::defaultPath() {
    QString dir = qEnvironmentVariable("XDG_RUNTIME_DIR");
    if (dir.isEmpty()) dir = QStandardPaths::writableLocation(QStandardPaths::RuntimeLocation);
    return QDir(dir).filePath(QStringLiteral("hx-pxy-handover.json"));
}

bool HandoverState::save(const QString &path) const {
    QSaveFile f(path);
    if (!f.open(QIODevice::WriteOnly)) return false;
    f.setPermissions(QFile::ReadOwner | QFile::WriteOwner);
    return f.write(toJson()) >= 0 && f.commit();
}

std::optional<HandoverState> HandoverState::take(const QString &path, qint64 nowMs, qint64 maxAgeMs) {
    QFile f(path);
    if (!f.open(QIODevice::ReadOnly)) return std::nullopt;
    const QByteArray body = f.read(64 * 1024);
    f.close();
    QFile::remove(path);
    std::optional<HandoverState> s = fromJson(body);
    if (!s || s->writtenAtMs <= 0 || nowMs - s->writtenAtMs > maxAgeMs || s->writtenAtMs - nowMs > 5000)
        return std::nullopt;
    return s;
}

QStringList restartArguments(const QStringList &args) {
    QStringList out;
    for (int i = 0; i < args.size(); ++i) {
        const QString &a = args.at(i);
        if (a == QLatin1String("--page") || a == QLatin1String("-page")) {
            ++i; // and its value
            continue;
        }
        if (a.startsWith(QLatin1String("--page=")) || a == QLatin1String("--replace")) continue;
        out << a;
    }
    return out;
}
