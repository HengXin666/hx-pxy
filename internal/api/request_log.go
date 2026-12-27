package api

import (
	"log/slog"
	"net/http"
)

// pollPaths are the GET routes desktop widgets read every second or two (the
// KDE panel widget and HX-Island poll the rate, the widget also the version)
// A successful poll is logged at DEBUG so it does not drown the journal;
// any failed poll and every other request stay at INFO
var pollPaths = map[string]bool{
	ClientPrefix + "traffic": true,
	"/api/v1/system/info":    true,
}

/*
桌面小部件每秒轮询的请求成功时按 DEBUG 记, 失败和其他请求仍按 INFO
.agents/notes/implemented/bug-fix/2026-12-28-traffic-identity-cache.md
*/
func serveLogged(next http.Handler, writer http.ResponseWriter, request *http.Request) slog.Level {
	if request.Method != http.MethodGet || !pollPaths[request.URL.Path] {
		next.ServeHTTP(writer, request)
		return slog.LevelInfo
	}
	// statusRecorder (events.go) wraps only these routes, which never stream
	recorder := &statusRecorder{ResponseWriter: writer}
	next.ServeHTTP(recorder, request)
	if recorder.status == 0 || recorder.status < http.StatusBadRequest {
		return slog.LevelDebug
	}
	return slog.LevelInfo
}
