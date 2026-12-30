#pragma once

class QQuickWindow;

// HX_PXY_FRAME_LOG=<file>: log frame pacing of the main window for performance work (#123). Off by default.
// HX_PXY_PERF_TOUR=1 also walks every page twice (first visits, then return visits) and quits; =3 runs the 代理 page
// scenario (search, open the biggest group, scroll, switch nodes) and quits (tests/perf/proxies_7k.sh).
void installFrameLog(QQuickWindow *window);
