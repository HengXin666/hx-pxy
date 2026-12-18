// Error codes from the API (`{"error":{"code"}}`) to the Chinese text a toast shows. Logic only looks at codes.
#pragma once

#include <QString>

namespace errtext {

QString forCode(const QString &code, const QString &message);

}  // namespace errtext
