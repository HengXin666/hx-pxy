#include "app/instance_protocol.h"

#include <QFileInfo>
#include <QJsonDocument>
#include <QJsonObject>
#include <QStringList>

namespace instance {

QByteArray encodeHello(const Hello &h) {
    return QJsonDocument(QJsonObject{{"hello", "hx-pxy-client"},
                                     {"proto", h.proto},
                                     {"version", h.version},
                                     {"build", h.build},
                                     {"pid", h.pid},
                                     {"replace", h.replace}})
        .toJson(QJsonDocument::Compact);
}

std::optional<Hello> parseHello(const QByteArray &line) {
    const QJsonDocument doc = QJsonDocument::fromJson(line.trimmed());
    if (!doc.isObject()) return std::nullopt;
    const QJsonObject o = doc.object();
    if (o.value("hello").toString() != QLatin1String("hx-pxy-client") || o.value("proto").toInt() < 2) return std::nullopt;
    Hello h;
    h.proto = o.value("proto").toInt();
    h.version = o.value("version").toString();
    h.build = o.value("build").toString();
    h.pid = qint64(o.value("pid").toDouble());
    h.replace = o.value("replace").toBool();
    return h;
}

int compareVersions(const QString &a, const QString &b) {
    const auto parts = [](QString v) {
        if (v.startsWith(QLatin1Char('v'))) v.remove(0, 1);
        v = v.section(QLatin1Char('-'), 0, 0);
        QList<int> out;
        for (const QString &p : v.split(QLatin1Char('.'))) out << p.toInt();
        return out;
    };
    const QList<int> x = parts(a), y = parts(b);
    for (int i = 0; i < qMax(x.size(), y.size()); ++i) {
        const int l = x.value(i), r = y.value(i);
        if (l != r) return l < r ? -1 : 1;
    }
    return 0;
}

Reply decide(const QString &selfVersion, const QString &selfBuild, const Hello &newcomer) {
    if (newcomer.replace) return Reply::Handover;
    if (newcomer.build.isEmpty() || newcomer.build == selfBuild) return Reply::Show;
    return compareVersions(newcomer.version, selfVersion) < 0 ? Reply::Show : Reply::Handover;
}

QString buildId(const QString &executablePath) {
    const QFileInfo fi(executablePath);
    if (!fi.exists()) return {};
    return QStringLiteral("%1-%2").arg(fi.size()).arg(fi.lastModified().toMSecsSinceEpoch());
}

bool isClientExecutable(const QString &exeLinkTarget) {
    QString t = exeLinkTarget;
    if (t.endsWith(QLatin1String(" (deleted)"))) t.chop(10);
    return QFileInfo(t).fileName() == QLatin1String("hx-pxy-client");
}

} // namespace instance
