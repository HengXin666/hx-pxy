package api

import "net/http"

// remoteCapabilityEndpoints documents the remote server registry and its
// passthrough (docs/CLIENT_UNIFY.md §6.3).
func remoteCapabilityEndpoints() []CapabilityEndpoint {
	inputFields := []CapabilityField{
		{Name: "name", Type: "string", Required: true, Description: "Unique display name, 1-64 characters.", Example: "tokyo"},
		{Name: "transport", Type: "string", Required: true, Description: "https: reach url directly with the API key. ssh: the daemon runs the system OpenSSH client (`ssh -N -L`, BatchMode, the user's ~/.ssh/config and agent) and talks to the remote's loopback port through it.", Example: "https"},
		{Name: "url", Type: "string", Description: "transport=https only: base URL of the remote daemon, https (plain http only to a loopback host). A path prefix is kept.", Example: "https://pxy.example.com"},
		{Name: "ssh", Type: "object", Description: "transport=ssh only: host (name or ~/.ssh/config alias), port, user, identity_file (absolute or ~/), remote_port (default 19090)."},
		{Name: "api_key", Type: "string", Description: "API key of the remote (POST /api/v1/auth/api-keys there). Write-only: sealed with the master key and read back as api_key_masked. On PUT, omit it to keep the stored key, send \"\" to clear it."},
	}
	connectErrors := []CapabilityError{
		{Status: 502, Code: "remote_unreachable", Meaning: "The remote or its ssh tunnel could not be reached; the message carries the cause (ssh stderr for the ssh transport)."},
		{Status: 502, Code: "remote_tls_error", Meaning: "The remote's certificate was not trusted or the TLS handshake failed."},
		{Status: 502, Code: "remote_unauthorized", Meaning: "The remote refused the stored API key.", Remediation: "PUT a new api_key."},
	}
	return []CapabilityEndpoint{
		{ID: "remote.list", Method: http.MethodGet, Path: RemotesPath, Auth: "api-key", Summary: "List registered remote hx-pxyd servers with api_key_masked and the last test result.", ResponseRef: "items[]: id, name, transport, url | ssh, api_key_masked, created_at, updated_at, last_test."},
		{ID: "remote.create", Method: http.MethodPost, Path: RemotesPath, Auth: "api-key", Summary: "Register a remote hx-pxyd.", Fields: inputFields,
			Example: map[string]any{"name": "tokyo", "transport": "ssh", "ssh": map[string]any{"host": "tokyo", "remote_port": 19090}},
			Errors: []CapabilityError{
				{Status: 422, Code: "validation_failed", Meaning: "A field is missing or malformed (plain http to a non-loopback host, an ssh field starting with '-')."},
				{Status: 409, Code: "conflict", Meaning: "The name is taken."},
			}},
		{ID: "remote.update", Method: http.MethodPut, Path: RemotesPrefix + "<id>", Auth: "api-key", Summary: "Replace a remote; its ssh tunnel and last test are dropped.", Fields: inputFields},
		{ID: "remote.delete", Method: http.MethodDelete, Path: RemotesPrefix + "<id>", Auth: "api-key", Summary: "Remove a remote and close its tunnel."},
		{ID: "remote.test", Method: http.MethodPost, Path: RemotesPrefix + "<id>/test", Auth: "api-key",
			Summary:     "Connect, read the remote's system/info and prove the API key on an authenticated route. Always 200 for a known remote: ok=false carries code unreachable, unauthorized, version_skew (no features in system/info: update the remote) or tls_error.",
			ResponseRef: "ok, code, message, latency_ms, version, profile, features, dataplane {state, running, version}, today {upload_bytes, download_bytes}, tested_at."},
		{ID: "remote.passthrough", Method: "ANY", Path: RemotesPrefix + "<id>/api/<path>", Auth: "api-key",
			Summary: "Forward to the remote's /api/v1/<path> with its API key. Body at most 4 MiB, 30 s per answer except text/event-stream, which streams. Local credentials and forwarding headers are not forwarded; writes do not change this daemon's revision (read the remote's own /events through the passthrough).",
			Errors: append(connectErrors,
				CapabilityError{Status: 403, Code: "remote_auth_write_denied", Meaning: "Writes to the remote's auth/* are not forwarded."},
				CapabilityError{Status: 501, Code: "remote_upgrade_unsupported", Meaning: "WebSocket (remote terminal) passthrough is not available yet."},
				CapabilityError{Status: 504, Code: "remote_timeout", Meaning: "The remote did not finish within 30 s."},
			)},
	}
}
