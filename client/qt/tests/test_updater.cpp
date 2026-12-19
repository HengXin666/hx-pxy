// AppImage self-update against a fake GitHub Release served from a local QTcpServer:
// newer client release found and installed (stable link + .desktop repointed), checksum mismatch rejected,
// same version reported as latest, client-v tag prefix (server releases and prereleases skipped).
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSignalSpy>
#include <QTcpServer>
#include <QTcpSocket>
#include <QTemporaryDir>
#include <QTest>

#include "update/github.h"
#include "update/installer.h"
#include "update/updater.h"
#include "update/version.h"

using namespace hxpxy;
using namespace hxpxy::update;

namespace {

// Minimal HTTP/1.1: one response per connection, routes by path (query ignored).
class FakeHttp : public QObject {
public:
    QHash<QString, QPair<int, QByteArray>> routes;
    QTcpServer server;

    FakeHttp() {
        server.listen(QHostAddress::LocalHost);
        connect(&server, &QTcpServer::newConnection, this, [this] {
            QTcpSocket *s = server.nextPendingConnection();
            auto *buf = new QByteArray;
            connect(s, &QTcpSocket::readyRead, s, [this, s, buf] {
                *buf += s->readAll();
                if (!buf->contains("\r\n\r\n")) return;
                const QByteArray target = buf->split(' ').value(1);
                const QString path = QString::fromLatin1(target).section(QLatin1Char('?'), 0, 0);
                const auto r = routes.value(path, {404, QByteArray("{}")});
                s->write("HTTP/1.1 " + QByteArray::number(r.first) + " X\r\nContent-Length: " +
                         QByteArray::number(r.second.size()) + "\r\nConnection: close\r\n\r\n" + r.second);
                s->disconnectFromHost();
            });
            connect(s, &QTcpSocket::disconnected, s, [s, buf] {
                delete buf;
                s->deleteLater();
            });
        });
    }
    QString url(const QString &path) const { return QStringLiteral("http://127.0.0.1:%1%2").arg(server.serverPort()).arg(path); }
};

QJsonObject release(const FakeHttp &http, const QString &tag, const QString &version, bool prerelease = false) {
    QJsonArray assets;
    assets.append(QJsonObject{{"name", appImageAssetName(version)},
                              {"browser_download_url", http.url("/dl/" + tag + "/app")},
                              {"size", 11}});
    assets.append(QJsonObject{{"name", "SHA256SUMS"}, {"browser_download_url", http.url("/dl/" + tag + "/sums")}});
    return QJsonObject{{"tag_name", tag}, {"html_url", http.url("/notes/" + tag)}, {"prerelease", prerelease},
                       {"draft", false}, {"assets", assets}};
}

QByteArray sha(const QByteArray &data) { return QCryptographicHash::hash(data, QCryptographicHash::Sha256).toHex(); }

void writeFile(const QString &path, const QByteArray &data) {
    QFile f(path);
    QVERIFY(f.open(QIODevice::WriteOnly));
    f.write(data);
}

QByteArray readFile(const QString &path) {
    QFile f(path);
    return f.open(QIODevice::ReadOnly) ? f.readAll() : QByteArray();
}

} // namespace

class TestUpdater : public QObject {
    Q_OBJECT
    QTemporaryDir m_dir;
    QString m_old;
    QString m_desktop;

    // A fresh install dir: versioned AppImage, the stable symlink and a .desktop pointing at the file.
    void freshInstall() {
        QDir(m_dir.path()).removeRecursively();
        QDir().mkpath(m_dir.path());
        m_old = QDir(m_dir.path()).filePath(appImageAssetName("0.1.0"));
        writeFile(m_old, "old-version");
        QVERIFY(QFile::link(appImageAssetName("0.1.0"), QDir(m_dir.path()).filePath(kStableLinkName)));
        m_desktop = QDir(m_dir.path()).filePath("autostart.desktop");
        writeFile(m_desktop, ("[Desktop Entry]\nExec=" + m_old + " --hidden\n").toUtf8());
    }

    std::unique_ptr<Updater> make(const FakeHttp &http) {
        return std::make_unique<Updater>(UpdaterOptions{"0.1.0", m_old, QUrl(http.url("/releases")), {m_desktop}},
                                         UpdatePrefs{});
    }

private slots:
    void versions() {
        QVERIFY(isNewer("0.2.0", "0.1.0"));
        QVERIFY(isNewer("client-v0.1.1", "0.1.0"));
        QVERIFY(isNewer("0.1.0", "0.1.0-rc.2"));
        QVERIFY(isNewer("0.1.0-rc.10", "0.1.0-rc.2"));
        QVERIFY(!isNewer("0.1.0", "0.1.0"));
        QVERIFY(!isNewer("garbage", "0.1.0"));
        QVERIFY(parseClientTag("client-v1.2.3").has_value());
        QVERIFY(!parseClientTag("v1.2.3").has_value());
        QVERIFY(!parseClientTag("server-v1.2.3").has_value());
        QCOMPARE(versionString(*parseClientTag("client-v1.2.3-rc.1")), QString("1.2.3-rc.1"));
        QCOMPARE(appImageAssetName("1.2.3"), QString("HX-Pxy-1.2.3-x86_64.AppImage"));
        const auto sums = parseSha256Sums(QByteArray(64, 'A') + "  HX-Pxy-1.0.0-x86_64.AppImage\n" +
                                          QByteArray(64, 'b') + " *SHA256SUMS\nnot a line\n");
        QCOMPARE(sums.value("HX-Pxy-1.0.0-x86_64.AppImage"), QByteArray(64, 'a'));
        QCOMPARE(sums.size(), 2);
    }

    void releaseUrls() {
        const QUrl api("https://api.github.com/repos/HengXin666/hx-pxy/releases?per_page=30");
        QCOMPARE(webReleaseUrl(api), QUrl("https://github.com/HengXin666/hx-pxy/releases/latest"));
        QCOMPARE(tagFromReleaseUrl(QUrl("https://github.com/HengXin666/hx-pxy/releases/tag/client-v0.2.0")),
                 QString("client-v0.2.0"));
        qputenv("HX_PXY_UPDATE_URL", "http://127.0.0.1:1/fake");
        QCOMPARE(Updater::defaultReleaseUrl(), QUrl("http://127.0.0.1:1/fake"));
        qunsetenv("HX_PXY_UPDATE_URL");
        QVERIFY(Updater::defaultReleaseUrl().toString().contains("HengXin666/hx-pxy/releases"));
    }

    void newerDetectedAndInstalled() {
        freshInstall();
        FakeHttp http;
        const QByteArray payload = "new-version";
        // a newer *server* release and a newer *prerelease* client must both be ignored
        http.routes["/releases"] = {200, QJsonDocument(QJsonArray{release(http, "v9.9.9", "9.9.9"),
                                                                  release(http, "client-v0.3.0", "0.3.0", true),
                                                                  release(http, "client-v0.2.0", "0.2.0")})
                                             .toJson()};
        http.routes["/dl/client-v0.2.0/app"] = {200, payload};
        http.routes["/dl/client-v0.2.0/sums"] = {200, sha(payload) + "  " + appImageAssetName("0.2.0").toUtf8() + "\n"};
        auto u = make(http);
        QVERIFY(u->supported());
        QSignalSpy installed(u.get(), &Updater::installed);
        u->check();
        QTRY_COMPARE(u->state(), QString("available"));
        QCOMPARE(u->latest(), QString("0.2.0"));
        QVERIFY(u->notesUrl().endsWith("/notes/client-v0.2.0"));
        u->install();
        QTRY_COMPARE(u->state(), QString("ready"));
        const QString neu = QDir(m_dir.path()).filePath(appImageAssetName("0.2.0"));
        QCOMPARE(u->installedPath(), neu);
        QCOMPARE(readFile(neu), payload);
        QVERIFY(QFileInfo(neu).isExecutable());
        QVERIFY(!QFile::exists(m_old));
        QVERIFY(QFile::exists(QDir(m_dir.path()).filePath("." + appImageAssetName("0.1.0") + ".bak")));
        QCOMPARE(QFileInfo(QDir(m_dir.path()).filePath(kStableLinkName)).symLinkTarget(), neu);
        QVERIFY(readFile(m_desktop).contains(("Exec=" + neu + " --hidden").toUtf8()));
        QCOMPARE(installed.size(), 1);
        QSignalSpy restart(u.get(), &Updater::restartRequested);
        u->restart();
        QCOMPARE(restart.value(0).value(0).toString(), neu);
    }

    void checksumMismatchRejected() {
        freshInstall();
        FakeHttp http;
        http.routes["/releases"] = {200, QJsonDocument(QJsonArray{release(http, "client-v0.2.0", "0.2.0")}).toJson()};
        http.routes["/dl/client-v0.2.0/app"] = {200, "tampered"};
        http.routes["/dl/client-v0.2.0/sums"] = {200, sha("genuine") + "  " + appImageAssetName("0.2.0").toUtf8() + "\n"};
        auto u = make(http);
        u->check();
        QTRY_COMPARE(u->state(), QString("available"));
        u->install();
        QTRY_COMPARE(u->state(), QString("error"));
        QVERIFY2(u->message().contains("校验不符"), qPrintable(u->message()));
        QCOMPARE(readFile(m_old), QByteArray("old-version"));
        QVERIFY(!QFile::exists(QDir(m_dir.path()).filePath(appImageAssetName("0.2.0"))));
        QCOMPARE(QDir(m_dir.path()).entryList({"*.part"}, QDir::Files | QDir::Hidden).size(), 0);
        QCOMPARE(QFileInfo(QDir(m_dir.path()).filePath(kStableLinkName)).symLinkTarget(), m_old);
    }

    void sameVersionIsLatest() {
        freshInstall();
        FakeHttp http;
        http.routes["/releases"] = {200, QJsonDocument(QJsonArray{release(http, "v2.0.0", "2.0.0"),
                                                                  release(http, "client-v0.1.0", "0.1.0")})
                                             .toJson()};
        auto u = make(http);
        u->check();
        QTRY_COMPARE(u->state(), QString("latest"));
        QVERIFY(u->message().contains("0.1.0"));
        QVERIFY(u->prefs().lastCheck > 0);
    }

    void tagPrefixHandling() {
        freshInstall();
        FakeHttp http;
        // only server releases: nothing for the client
        http.routes["/releases"] = {200, QJsonDocument(QJsonArray{release(http, "v3.0.0", "3.0.0")}).toJson()};
        auto u = make(http);
        u->check();
        QTRY_COMPARE(u->state(), QString("error"));
        QVERIFY2(u->message().contains("client-v"), qPrintable(u->message()));
        // a releases/latest-shaped object whose tag is a server tag is not offered either
        http.routes["/releases"] = {200, QJsonDocument(release(http, "v3.0.0", "3.0.0")).toJson()};
        u->check();
        QTRY_VERIFY(u->state() == "error" && u->message().contains("v3.0.0"));
        QVERIFY(u->latest().isEmpty());
    }

    void missingAssetIsAnError() {
        freshInstall();
        FakeHttp http;
        QJsonObject rel = release(http, "client-v0.2.0", "0.2.0");
        rel["assets"] = QJsonArray{};
        http.routes["/releases"] = {200, QJsonDocument(QJsonArray{rel}).toJson()};
        auto u = make(http);
        u->check();
        QTRY_COMPARE(u->state(), QString("error"));
        QVERIFY(u->message().contains(appImageAssetName("0.2.0")));
    }

    void notAnAppImageIsUnsupported() {
        Updater u({"0.1.0", QString(), QUrl("http://127.0.0.1:1/"), {}}, {});
        QVERIFY(!u.supported());
        QCOMPARE(u.state(), QString("unsupported"));
    }

    void unversionedNameReplacedInPlace() {
        freshInstall();
        const QString plain = QDir(m_dir.path()).filePath("hx-pxy.AppImage");
        writeFile(plain, "old");
        writeFile(plain + ".part", "new");
        const InstallResult r = installAppImage(plain + ".part", plain, "0.1.0", "0.2.0");
        QVERIFY2(r.error.isEmpty(), qPrintable(r.error));
        QCOMPARE(r.newPath, plain);
        QCOMPARE(readFile(plain), QByteArray("new"));
    }
};

QTEST_GUILESS_MAIN(TestUpdater)
#include "test_updater.moc"
