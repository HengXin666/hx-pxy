// End-to-end Backend against the mock daemon (client/qt/mock/mockserver.go). Skipped unless
// HXPXY_MOCK_URL and HXPXY_MOCK_TOKEN_FILE point at a running mock, e.g.:
//   go run client/qt/mock/mockserver.go -addr 127.0.0.1:19190 -token-file /tmp/mk/tok &
//   HXPXY_MOCK_URL=http://127.0.0.1:19190 HXPXY_MOCK_TOKEN_FILE=/tmp/mk/tok ctest -R backend_live
#include <QSignalSpy>
#include <QTest>

#include "api/api_client.h"
#include "core/backend.h"

class TestBackendLive : public QObject {
    Q_OBJECT
    AppSettings *m_settings = nullptr;
    Backend *m_backend = nullptr;

private slots:
    void initTestCase() {
        const QByteArray url = qgetenv("HXPXY_MOCK_URL");
        const QByteArray tok = qgetenv("HXPXY_MOCK_TOKEN_FILE");
        if (url.isEmpty() || tok.isEmpty()) QSKIP("HXPXY_MOCK_URL / HXPXY_MOCK_TOKEN_FILE not set");
        qputenv("HX_PXY_URL", url);
        qputenv("HX_PXY_CLIENT_TOKEN_FILE", tok);
        qputenv("XDG_CONFIG_HOME", QByteArray("/tmp/hxpxy-test-config"));
        m_settings = new AppSettings(this);
        m_backend = new Backend(m_settings, this);
        m_backend->start();
        QTRY_VERIFY_WITH_TIMEOUT(m_backend->connected() && m_backend->status()->valid(), 5000);
        QTRY_VERIFY_WITH_TIMEOUT(m_backend->groups()->rowCount() > 0, 5000);
        QTRY_VERIFY_WITH_TIMEOUT(m_backend->profiles()->rowCount() > 0, 5000);
    }

    void modeRoundTrip() {
        const QString before = m_backend->status()->mode();
        const QString next = before == "global" ? "rule" : "global";
        m_backend->setMode(next);
        QTRY_COMPARE_WITH_TIMEOUT(m_backend->status()->mode(), next, 3000);
        // global mode shows the hidden GLOBAL group
        QCOMPARE(m_backend->groups()->showGlobal(), next == "global");
        m_backend->setMode("rule");
        QTRY_COMPARE_WITH_TIMEOUT(m_backend->status()->mode(), QString("rule"), 3000);
    }

    void staleRevisionIsRefused() {
        QSignalSpy toast(m_backend, &Backend::toast);
        const quint64 rev = m_backend->status()->revision();
        m_backend->apiClient()->setRevision(rev + 1000);  // pretend we saw a future revision: If-Match mismatches
        m_backend->setSystemProxy(!m_backend->status()->systemProxyEnabled());
        QTRY_VERIFY_WITH_TIMEOUT(toast.count() > 0, 3000);
        QVERIFY(toast.last().at(1).toBool());
        QVERIFY(toast.last().at(0).toString().contains("另一个前端"));
        // the conflict refetches status, which restores the real revision
        QTRY_COMPARE_WITH_TIMEOUT(m_backend->apiClient()->revision(), m_backend->status()->revision(), 3000);
    }

    void selectNode() {
        const auto groups = m_backend->groups()->all();
        const auto it = std::find_if(groups.begin(), groups.end(), [](const api::Group &g) { return g.name == "CLAUDE"; });
        QVERIFY(it != groups.end());
        const QString target = it->all.last().name;
        m_backend->selectNode("CLAUDE", target);
        QTRY_VERIFY_WITH_TIMEOUT(
            [&] {
                for (const auto &g : m_backend->groups()->all())
                    if (g.name == "CLAUDE") return g.now == target;
                return false;
            }(),
            3000);
    }

    void compileErrorIsInline() {
        // let the previous write's reply land first, or this save races it with a stale If-Match (409)
        QTest::qWait(300);
        QSignalSpy saved(m_backend, &Backend::enhancementSaved);
        m_backend->saveEnhancement("global", "merge", "a: 1\nINVALID: true\n");
        QTRY_COMPARE_WITH_TIMEOUT(saved.count(), 1, 3000);
        QCOMPARE(saved[0][2].toBool(), false);
        QVERIFY(saved[0][3].toString().contains("INVALID"));
        QSignalSpy loaded(m_backend, &Backend::enhancementLoaded);
        m_backend->loadEnhancement("global", "merge");
        QTRY_COMPARE_WITH_TIMEOUT(loaded.count(), 1, 3000);
        QVERIFY(!loaded[0][2].toString().contains("INVALID"));  // not saved
    }

    void connectionsOnlyWhenWanted() {
        QCOMPARE(m_backend->connectionModel()->rowCount(), 0);
        m_backend->setWantConnections(true);
        QTRY_VERIFY_WITH_TIMEOUT(m_backend->connectionModel()->rowCount() > 100, 5000);
        const QString id = m_backend->connectionModel()->at(0).id;
        m_backend->closeConnection(id);
        QTRY_VERIFY_WITH_TIMEOUT(m_backend->connectionModel()->rowCount() == 0 ||
                                     m_backend->connectionModel()->at(0).id != id, 3000);
        m_backend->setWantConnections(false);
    }

    void groupDelayTest() {
        m_backend->testGroup("良心云");
        QTRY_VERIFY_WITH_TIMEOUT(m_backend->groups()->index(0).data(GroupModel::TestingRole).toBool(), 1000);
        QTRY_VERIFY_WITH_TIMEOUT(!m_backend->groups()->index(0).data(GroupModel::TestingRole).toBool(), 5000);
    }

    void importVerge() {
        QSignalSpy done(m_backend, &Backend::importFinished);
        m_backend->importVerge("");
        QTRY_COMPARE_WITH_TIMEOUT(done.count(), 1, 3000);
        QVERIFY(done[0][1].toString().isEmpty());
        QCOMPARE(done[0][0].toMap().value("enhancements").toInt(), 11);
    }

    void deleteActiveIsRefused() {
        QSignalSpy toast(m_backend, &Backend::toast);
        m_backend->deleteProfile(m_backend->profiles()->active());
        QTRY_VERIFY_WITH_TIMEOUT(toast.count() > 0, 3000);
        QVERIFY(toast.last().at(1).toBool());
    }

    void logsArrive() {
        QTRY_VERIFY_WITH_TIMEOUT(m_backend->logModel()->rowCount() > 0, 3000);
        QVERIFY(m_backend->traffic()->ups().size() > 0);
    }
};

QTEST_GUILESS_MAIN(TestBackendLive)
#include "test_backend_live.moc"
