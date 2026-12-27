// Single-instance protocol v2 (#109): a newer or different build takes the UI over, the same build only raises
// the running window, an older build never replaces a newer one, and a v1 peer (no reply) is told apart. The
// handshake runs over a real local socket; the newcomer side runs off the GUI thread, as it blocks.
#include <QFuture>
#include <QLocalServer>
#include <QLocalSocket>
#include <QSignalSpy>
#include <QTest>
#include <QUuid>
#include <QtConcurrent/QtConcurrentRun>
#include <unistd.h>

#include "app/instance_protocol.h"
#include "app/single_instance.h"

using instance::Hello;
using instance::Reply;

namespace {

Hello hello(const QString &version, const QString &build, bool replace = false) {
    return Hello{instance::kProtocol, version, build, 1234, replace};
}

QString uniqueName() { return "hx-pxy-test-" + QUuid::createUuid().toString(QUuid::Id128); }

} // namespace

class TestSingleInstance : public QObject {
    Q_OBJECT
private slots:
    void decision() {
        // same build: raise only
        QCOMPARE(instance::decide("0.3.15", "b1", hello("0.3.15", "b1")), Reply::Show);
        // a newer release takes over
        QCOMPARE(instance::decide("0.3.15", "b1", hello("0.3.16", "b2")), Reply::Handover);
        // a source build of the same version (different build) takes over: the latest launched wins
        QCOMPARE(instance::decide("0.3.15", "b1", hello("0.3.15", "dev")), Reply::Handover);
        // an older build never replaces a newer one...
        QCOMPARE(instance::decide("0.3.15", "b1", hello("0.3.9", "b0")), Reply::Show);
        // ...unless asked to with --replace, which also replaces the same build
        QCOMPARE(instance::decide("0.3.15", "b1", hello("0.3.9", "b0", true)), Reply::Handover);
        QCOMPARE(instance::decide("0.3.15", "b1", hello("0.3.15", "b1", true)), Reply::Handover);
        // a newcomer that could not identify its build is treated as the same
        QCOMPARE(instance::decide("0.3.15", "b1", hello("0.4.0", "")), Reply::Show);
    }

    void versionsAndParsing() {
        QVERIFY(instance::compareVersions("0.3.15", "0.3.9") > 0);
        QCOMPARE(instance::compareVersions("v0.3.15", "0.3.15"), 0);
        QCOMPARE(instance::compareVersions("0.3.15-rc1", "0.3.15"), 0);
        QVERIFY(instance::compareVersions("0.3", "0.3.1") < 0);
        const auto h = instance::parseHello(instance::encodeHello(hello("0.3.16", "b2", true)));
        QVERIFY(h.has_value());
        QCOMPARE(h->version, QString("0.3.16"));
        QCOMPARE(h->build, QString("b2"));
        QCOMPARE(h->pid, qint64(1234));
        QVERIFY(h->replace);
        QVERIFY(!instance::parseHello("show").has_value());
        QVERIFY(!instance::parseHello(R"({"hello":"other","proto":2})").has_value());
        QVERIFY(instance::isClientExecutable("/tmp/.mount_HX-PxyAbc/usr/bin/hx-pxy-client"));
        QVERIFY(instance::isClientExecutable("/home/h/.local/bin/hx-pxy-client (deleted)"));
        QVERIFY(!instance::isClientExecutable("/usr/bin/bash"));
        QVERIFY(!instance::isClientExecutable(""));
        QVERIFY(!instance::buildId(QCoreApplication::applicationFilePath()).isEmpty());
        QCOMPARE(instance::buildId(QCoreApplication::applicationFilePath()),
                 instance::buildId(QCoreApplication::applicationFilePath()));
    }

    void nobodyRunning() {
        SingleInstance newcomer(uniqueName());
        QCOMPARE(newcomer.contact(hello("0.3.16", "b2"), 200).kind, SingleInstance::Contact::NoneRunning);
    }

    void handshakeHandoverAndShow() {
        const QString name = uniqueName();
        SingleInstance running(name);
        QVERIFY(running.listen(hello("0.3.15", "b1")));
        QSignalSpy show(&running, &SingleInstance::showRequested);
        QSignalSpy handover(&running, &SingleInstance::handoverRequested);

        SingleInstance same(name);
        QFuture<SingleInstance::Contact> f = QtConcurrent::run([&] { return same.contact(hello("0.3.15", "b1"), 2000); });
        QTRY_VERIFY(f.isFinished());
        QCOMPARE(f.result().kind, SingleInstance::Contact::Show);
        QCOMPARE(f.result().peerPid, qint64(::getpid()));
        QCOMPARE(show.size(), 1);
        QCOMPARE(handover.size(), 0);

        SingleInstance newer(name);
        f = QtConcurrent::run([&] { return newer.contact(hello("0.3.16", "b2"), 2000); });
        QTRY_VERIFY(f.isFinished());
        QCOMPARE(f.result().kind, SingleInstance::Contact::Handover);
        QCOMPARE(handover.size(), 1);
        QCOMPARE(show.size(), 1);

        // a v1 newcomer writes "show" and expects nothing back
        QLocalSocket v1;
        v1.connectToServer(name);
        QVERIFY(v1.waitForConnected(1000));
        v1.write("show\n");
        v1.flush();
        QTRY_COMPARE(show.size(), 2);
        running.close();
    }

    // A v1 instance listens and raises on any line, but never replies: the newcomer sees NoReply and the peer pid.
    void v1PeerGivesNoReply() {
        const QString name = uniqueName();
        QLocalServer v1;
        QVERIFY(v1.listen(name));
        connect(&v1, &QLocalServer::newConnection, &v1, [&v1] {
            QLocalSocket *c = v1.nextPendingConnection();
            connect(c, &QLocalSocket::readyRead, c, [c] { c->readAll(); });
        });
        SingleInstance newcomer(name);
        QFuture<SingleInstance::Contact> f = QtConcurrent::run([&] { return newcomer.contact(hello("0.3.16", "b2"), 300); });
        QTRY_VERIFY(f.isFinished());
        QCOMPARE(f.result().kind, SingleInstance::Contact::NoReply);
        QCOMPARE(f.result().peerPid, qint64(::getpid()));
        // never signals itself, nor a process that is not an hx-pxy-client
        QVERIFY(!SingleInstance::replaceV1(::getpid(), 100));
        QVERIFY(!SingleInstance::replaceV1(1, 100));
        QVERIFY(SingleInstance::waitGone(0, 10));
    }
    // Two launches in the same instant (XDG autostart and Plasma session restore at login) both see NoneRunning
    // and both listen: the later listen must not take the live socket over, so the earlier stays reachable.
    void simultaneousLaunchKeepsTheFirst() {
        const QString name = uniqueName();
        SingleInstance first(name), second(name);
        QCOMPARE(first.contact(hello("0.3.15", "b1"), 200).kind, SingleInstance::Contact::NoneRunning);
        QCOMPARE(second.contact(hello("0.3.15", "b1"), 200).kind, SingleInstance::Contact::NoneRunning);
        QVERIFY(first.listen(hello("0.3.15", "b1")));
        QVERIFY(!second.listen(hello("0.3.15", "b1")));
        QSignalSpy show(&first, &SingleInstance::showRequested);
        QFuture<SingleInstance::Contact> f = QtConcurrent::run([&] { return second.contact(hello("0.3.15", "b1"), 2000); });
        QTRY_VERIFY(f.isFinished());
        QCOMPARE(f.result().kind, SingleInstance::Contact::Show);
        QCOMPARE(show.size(), 1);
        first.close();
    }

    // A socket file left by a crashed instance (nobody accepts) is still taken over.
    void staleSocketIsTakenOver() {
        const QString name = uniqueName();
        {
            QLocalServer crashed;
            QVERIFY(crashed.listen(name));
            ::close(int(crashed.socketDescriptor())); // the file stays, nobody listens
        }
        SingleInstance newcomer(name);
        QVERIFY(newcomer.listen(hello("0.3.15", "b1")));
        newcomer.close();
    }
};

QTEST_GUILESS_MAIN(TestSingleInstance)
#include "test_single_instance.moc"
