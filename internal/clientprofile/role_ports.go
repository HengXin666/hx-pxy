package clientprofile

import (
	"net"
	"os"
	"path/filepath"
	"strconv"

	"gopkg.in/yaml.v3"
)

// clashPorts are the ports Clash Verge and Clash clients take by default:
// mixed, socks, http, redir, tproxy and the external controllers.
var clashPorts = []int{7890, 7891, 7892, 7893, 7895, 7896, 7897, 7898, 7899, 9090, 9097}

// serviceMixedBase is where the service role looks for a free mixed port
// when the stored one is a Clash port; socks and http follow it.
const serviceMixedBase = 17897

// maxServicePortTries bounds the scan for a free port.
const maxServicePortTries = 64

/*
servicePorts moves every client port that is a Clash port, or one Clash
Verge's verge.yaml names, to a free one from serviceMixedBase up, so the
service role never takes a port the user's Clash expects. Zero stays off.
*/
func (s *Service) servicePorts(ports Ports) Ports {
	reserved := make(map[int]bool, len(clashPorts)+3)
	for _, port := range clashPorts {
		reserved[port] = true
	}
	if s.vergeDetector != nil {
		for _, port := range s.vergeDetector.ConfiguredPorts() {
			reserved[port] = true
		}
	}
	free := s.portFree
	if free == nil {
		free = loopbackPortFree
	}
	next := serviceMixedBase
	pick := func(current int) int {
		if current <= 0 || !reserved[current] {
			return current
		}
		for tries := 0; tries < maxServicePortTries && next <= 65535; tries++ {
			candidate := next
			next++
			if !reserved[candidate] && free(candidate) {
				reserved[candidate] = true
				return candidate
			}
		}
		return current
	}
	ports.Mixed = pick(ports.Mixed)
	ports.Socks = pick(ports.Socks)
	ports.HTTP = pick(ports.HTTP)
	return ports
}

func loopbackPortFree(port int) bool {
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = listener.Close()
	return true
}

// ConfiguredPorts reads the mixed, socks and http ports from Clash Verge's
// verge.yaml; a missing or unreadable file names none.
/*
体检与修复环境逐个后端查系统代理死端口
.agents/notes/implemented/feature/2026-12-30-proxy-stale-check.md
*/
func (d *VergeDetector) ConfiguredPorts() []int {
	directory := d.Directory
	if directory == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return nil
		}
		directory = filepath.Join(home, DefaultVergeDirectory)
	}
	raw, err := readVergeFile(filepath.Join(directory, "verge.yaml"))
	if err != nil {
		return nil
	}
	var settings vergeSettings
	if yaml.Unmarshal(raw, &settings) != nil {
		return nil
	}
	ports := make([]int, 0, 3)
	for _, port := range []*int{settings.MixedPort, settings.SocksPort, settings.HTTPPort} {
		if port != nil && *port > 0 {
			ports = append(ports, *port)
		}
	}
	return ports
}
