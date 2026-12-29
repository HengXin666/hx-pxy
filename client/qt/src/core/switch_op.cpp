#include "core/switch_op.h"

bool SwitchOp::begin(bool target) {
    if (m_pending) return false;
    m_pending = true;
    m_target = target;
    emit changed();
    return true;
}

void SwitchOp::finish() {
    if (!m_pending) return;
    m_pending = false;
    emit changed();
}
