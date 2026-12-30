package mihomo

import (
	"fmt"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// The diagnosis listener (clientprofile/diagnose.go): a loopback mixed
// listener without `proxy`, so the diagnosis request goes through the user's
// rules. The control plane's own dials match clientProcessRule and leave
// DIRECT; the diagnosis request is one of them, so while the listener exists
// that rule spares traffic that entered by it. Added only once a diagnosis
// allocated the port. UDP is on so the leak check's STUN probe (SOCKS5 UDP
// ASSOCIATE) takes the same rules a program's UDP takes under the TUN.

// diagnoseProcessRule is clientProcessRule minus the diagnosis listener.
const diagnoseProcessRule = "AND,((PROCESS-NAME,hx-pxyd),(NOT,((IN-NAME," + clientprofile.DiagnoseListener + ")))),DIRECT"

// addClientDiagnose appends the diagnosis listener, swaps the process rule
// and returns the endpoints with the diagnosis port.
func addClientDiagnose(document map[string]any, client clientprofile.Document, hxEndpoints, endpoints []Endpoint) ([]Endpoint, error) {
	port := client.Ports.Diagnose
	if port <= 0 {
		return endpoints, nil
	}
	if port > 65535 {
		return nil, fmt.Errorf("client diagnosis port %d is out of range", port)
	}
	for _, endpoint := range append(append([]Endpoint{}, hxEndpoints...), endpoints...) {
		if endpoint.Port == port {
			return nil, fmt.Errorf("client diagnosis port %d is already used by %q", port, endpoint.Name)
		}
	}
	listeners := listOf(document["listeners"])
	for _, entry := range listeners {
		if entryName(entry) == clientprofile.DiagnoseListener {
			return nil, clientprofile.NameConflict(fmt.Errorf("profile listener %q uses a name hx-pxy owns", clientprofile.DiagnoseListener))
		}
	}
	document["listeners"] = append(listeners, map[string]any{
		"name": clientprofile.DiagnoseListener, "type": "mixed", "listen": "127.0.0.1", "port": port, "udp": true,
	})
	rules, _ := document["rules"].([]string)
	for index, rule := range rules {
		if rule == clientProcessRule {
			rules[index] = diagnoseProcessRule
		}
	}
	return append(endpoints, Endpoint{
		ID: "client-diagnose", Name: "client diagnosis", Kind: "mixed", BindAddress: "127.0.0.1", Port: port,
	}), nil
}
