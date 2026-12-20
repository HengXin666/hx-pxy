package mihomo

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// PortConflict is one endpoint whose port another process held when the
// document was applied. The rest of the data plane comes up without it: a
// client port moves to MovedTo, any other listener is left out until the port
// is free again (the supervisor then applies the configured port again).
type PortConflict struct {
	Endpoint    string `json:"endpoint"`
	BindAddress string `json:"bind_address"`
	Port        int    `json:"port"`
	PID         int    `json:"pid,omitempty"`
	Comm        string `json:"comm,omitempty"`
	MovedTo     int    `json:"moved_to,omitempty"`
}

// maxPortMoves bounds the search for a free port for a moved client port.
const maxPortMoves = 100

// clientPortKeys are the top-level keys applyClientOverrides writes for each
// client endpoint ID.
var clientPortKeys = map[string]string{
	"client-mixed": "mixed-port",
	"client-socks": "socks-port",
	"client-http":  "port",
}

// degradeTakenPortsLocked replaces the old all-or-nothing port check: a port
// another process holds costs only its own endpoint, never the whole Apply.
// Endpoints and ports our running data plane already owns are exempt (a
// same-port bind change releases the old address during the reload). Only a
// taken entry hub port fails, so applyWithoutEntryHubLocked still runs.
func (m *Manager) degradeTakenPortsLocked(compiled Compiled) (Compiled, []PortConflict, error) {
	reserved := m.currentEndpointKeysLocked()
	managedPorts := m.currentManagedPortsLocked()
	ours := func(bindAddress string, port int) bool {
		if _, ok := reserved[endpointKey(bindAddress, port)]; ok {
			return true
		}
		_, ok := managedPorts[port]
		return ok
	}
	degraded, conflicts, err := degradeTakenPorts(compiled, ours)
	for _, conflict := range conflicts {
		m.logger.Warn("Mihomo listener port is held by another process; serving without it",
			"component", "dataplane", "endpoint", conflict.Endpoint, "bind_address", conflict.BindAddress,
			"port", conflict.Port, "owner_pid", conflict.PID, "owner_comm", conflict.Comm, "moved_to", conflict.MovedTo)
	}
	return degraded, conflicts, err
}

// degradeTakenPorts probes every endpoint ours does not exempt and rewrites
// the document around the taken ones. The YAML is edited as a node tree so
// key order and every untouched value stay as compiled; a document with no
// conflict is returned byte for byte.
func degradeTakenPorts(compiled Compiled, ours func(string, int) bool) (Compiled, []PortConflict, error) {
	if ours == nil {
		ours = func(string, int) bool { return false }
	}
	var taken []int
	for index, endpoint := range compiled.Endpoints {
		if ours(endpoint.BindAddress, endpoint.Port) || bindable(endpoint.BindAddress, endpoint.Port) {
			continue
		}
		if endpoint.ID == "entry-hub" {
			address := endpointKey(endpoint.BindAddress, endpoint.Port)
			return compiled, nil, fmt.Errorf("Mihomo listener %s is unavailable: held by another process", address)
		}
		taken = append(taken, index)
	}
	if len(taken) == 0 {
		return compiled, nil, nil
	}
	var document yaml.Node
	if err := yaml.Unmarshal(compiled.YAML, &document); err != nil {
		return compiled, nil, fmt.Errorf("read mihomo configuration: %w", err)
	}
	if document.Kind != yaml.DocumentNode || len(document.Content) == 0 || document.Content[0].Kind != yaml.MappingNode {
		return compiled, nil, fmt.Errorf("mihomo configuration is not a mapping")
	}
	root := document.Content[0]
	used := documentPorts(root, compiled.Endpoints)
	endpoints := append([]Endpoint(nil), compiled.Endpoints...)
	dropped := make(map[int]bool)
	conflicts := make([]PortConflict, 0, len(taken))
	for _, index := range taken {
		endpoint := endpoints[index]
		conflict := PortConflict{Endpoint: endpoint.Name, BindAddress: endpoint.BindAddress, Port: endpoint.Port}
		conflict.PID, conflict.Comm = portOwner(endpoint.Port)
		key, client := clientPortKeys[endpoint.ID]
		moved := 0
		if client {
			moved = nextFreePort(endpoint.BindAddress, endpoint.Port, used, ours)
		}
		switch {
		case moved > 0:
			setMappingInt(root, key, moved)
			used[moved] = true
			endpoints[index].Port = moved
			conflict.MovedTo = moved
		case client:
			deleteMappingKey(root, key)
			dropped[index] = true
		default:
			removeListeners(root, endpoint.BindAddress, endpoint.Port)
			dropped[index] = true
		}
		conflicts = append(conflicts, conflict)
	}
	kept := endpoints[:0]
	for index, endpoint := range endpoints {
		if !dropped[index] {
			kept = append(kept, endpoint)
		}
	}
	encoded, err := yaml.Marshal(&document)
	if err != nil {
		return compiled, nil, fmt.Errorf("encode mihomo configuration: %w", err)
	}
	compiled.YAML = encoded
	compiled.Endpoints = kept
	return compiled, conflicts, nil
}

// bindable reports whether a TCP listener could take the address now.
func bindable(bindAddress string, port int) bool {
	probe, err := net.Listen("tcp", endpointKey(bindAddress, port))
	if err != nil {
		return false
	}
	_ = probe.Close()
	return true
}

// nextFreePort is the first port above port that no other endpoint of the
// document uses and that is free or already ours; 0 when none is within
// maxPortMoves.
func nextFreePort(bindAddress string, port int, used map[int]bool, ours func(string, int) bool) int {
	for candidate := port + 1; candidate <= port+maxPortMoves && candidate <= 65535; candidate++ {
		if used[candidate] {
			continue
		}
		if ours(bindAddress, candidate) || bindable(bindAddress, candidate) {
			return candidate
		}
	}
	return 0
}

// documentPorts is every port the document names: endpoints and top-level
// port keys (redir-port, tproxy-port, ...) a client document may carry.
func documentPorts(root *yaml.Node, endpoints []Endpoint) map[int]bool {
	used := make(map[int]bool, len(endpoints))
	for _, endpoint := range endpoints {
		used[endpoint.Port] = true
	}
	for index := 0; index+1 < len(root.Content); index += 2 {
		key := root.Content[index].Value
		if key != "port" && !strings.HasSuffix(key, "-port") {
			continue
		}
		if value, err := strconv.Atoi(root.Content[index+1].Value); err == nil && value > 0 {
			used[value] = true
		}
	}
	return used
}

func mappingValue(mapping *yaml.Node, key string) *yaml.Node {
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		if mapping.Content[index].Value == key {
			return mapping.Content[index+1]
		}
	}
	return nil
}

func setMappingInt(mapping *yaml.Node, key string, value int) {
	node := mappingValue(mapping, key)
	if node == nil {
		return
	}
	node.Kind, node.Tag, node.Value, node.Content = yaml.ScalarNode, "!!int", strconv.Itoa(value), nil
}

func deleteMappingKey(mapping *yaml.Node, key string) {
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		if mapping.Content[index].Value == key {
			mapping.Content = append(mapping.Content[:index], mapping.Content[index+2:]...)
			return
		}
	}
}

// removeListeners drops every `listeners` entry on the port and bind
// address; an aggregate family shares one socket, so all of it goes.
func removeListeners(root *yaml.Node, bindAddress string, port int) {
	listeners := mappingValue(root, "listeners")
	if listeners == nil || listeners.Kind != yaml.SequenceNode {
		return
	}
	kept := listeners.Content[:0]
	for _, item := range listeners.Content {
		portNode, listenNode := mappingValue(item, "port"), mappingValue(item, "listen")
		samePort := portNode != nil && portNode.Value == strconv.Itoa(port)
		sameAddress := listenNode == nil || strings.TrimSpace(listenNode.Value) == strings.TrimSpace(bindAddress)
		if samePort && sameAddress {
			continue
		}
		kept = append(kept, item)
	}
	listeners.Content = kept
}

// conflictFreedLocked reports whether a port recorded as taken can be bound
// again, so one Apply puts it back on its configured value.
func (m *Manager) conflictFreedLocked() bool {
	for _, conflict := range m.status.Conflicts {
		if bindable(conflict.BindAddress, conflict.Port) {
			return true
		}
	}
	return false
}

// foreignHeldLocked reports whether another process holds a port of the
// accepted document while our Mihomo is not serving it: restarting Mihomo on
// that document would leave the port with the other process.
func (m *Manager) foreignHeldLocked() bool {
	for _, endpoint := range m.lastCompiled.Endpoints {
		if !bindable(endpoint.BindAddress, endpoint.Port) {
			return true
		}
	}
	return false
}

// ownedPIDLocked is the pid whose sockets decide readiness: a Mihomo of ours
// on a platform where socket owners are readable; 0 otherwise, and a dial
// stays the judge.
func (m *Manager) ownedPIDLocked() int {
	if portOwnershipKnown && !m.externalProcess && m.process != nil {
		return m.process.pid
	}
	return 0
}

// endpointServedLocked is the readiness of one port. With a Mihomo of ours
// the socket must be Mihomo's: a dial alone also reaches another process
// listening on the same port, and the data plane would be reported running
// while that port is not ours.
func (m *Manager) endpointServedLocked(bindAddress string, port int) bool {
	if pid := m.ownedPIDLocked(); pid > 0 {
		return portOwnedBy(pid, port)
	}
	connection, err := net.DialTimeout("tcp", probeAddress(bindAddress, port), 250*time.Millisecond)
	if err != nil {
		return false
	}
	_ = connection.Close()
	return true
}
