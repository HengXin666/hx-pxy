#pragma once
// One desktop switch (TUN, system proxy) while its PUT is in flight. A PUT /tun is a full data plane Apply that
// takes 1.5 to 3 s; until it answers the switch shows the state asked for, and more clicks are dropped instead of
// racing it with stale revisions (issue #174).
#include <QObject>

class SwitchOp : public QObject {
    Q_OBJECT
    Q_PROPERTY(bool pending READ pending NOTIFY changed)
    Q_PROPERTY(bool target READ target NOTIFY changed)

public:
    using QObject::QObject;

    bool pending() const { return m_pending; }
    bool target() const { return m_target; }

    // Starts a change to `target`; false while another is in flight.
    bool begin(bool target);
    // The daemon answered (or the request failed): the switch follows the daemon's state again.
    void finish();
    // What the switch shows: the target while pending, else `actual`.
    bool shown(bool actual) const { return m_pending ? m_target : actual; }

signals:
    void changed();

private:
    bool m_pending = false;
    bool m_target = false;
};
