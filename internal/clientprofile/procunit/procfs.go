package procunit

import (
	"bufio"
	"encoding/hex"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// rescanEvery bounds the walk of every /proc/<pid>/fd: a socket nobody was found holding is retried at
	// most this often, so a burst of short connections costs one walk.
	rescanEvery = 5 * time.Second
	// pidTTL bounds how long a pid's unit is trusted before /proc/<pid>/cgroup is read again (pids are reused).
	pidTTL = time.Minute
	// maxCached bounds both caches; past it they are dropped whole.
	maxCached = 4096
)

// Socket is the local end of one connection: the network ("tcp" / "udp") and the source address Mihomo saw.
type Socket struct {
	Network string
	Source  netip.AddrPort
}

type pidOwner struct {
	owner Owner
	at    time.Time
}

// Resolver maps local sockets to their owners. It holds no goroutine; Owners is called from the traffic sampler.
type Resolver struct {
	root string
	now  func() time.Time

	mu        sync.Mutex
	holders   map[uint64]int // socket inode -> pid, from the last fd walk
	scannedAt time.Time
	pids      map[int]pidOwner
}

// NewResolver reads the proc filesystem at root ("/proc" on a host).
func NewResolver(root string) *Resolver {
	return &Resolver{root: root, now: time.Now, holders: map[uint64]int{}, pids: map[int]pidOwner{}}
}

// Owners resolves each socket; a socket that is not local, or whose holder cannot be read (another user's
// process, gone already), is left out.
func (r *Resolver) Owners(sockets []Socket) map[Socket]Owner {
	out := map[Socket]Owner{}
	if len(sockets) == 0 {
		return out
	}
	tables := map[string]map[netip.AddrPort]uint64{}
	r.mu.Lock()
	defer r.mu.Unlock()
	inodes := map[Socket]uint64{}
	missing := false
	for _, socket := range sockets {
		table, read := tables[socket.Network]
		if !read {
			table = r.readTables(socket.Network)
			tables[socket.Network] = table
		}
		inode, ok := table[netip.AddrPortFrom(socket.Source.Addr().Unmap(), socket.Source.Port())]
		if !ok {
			continue
		}
		inodes[socket] = inode
		if _, known := r.holders[inode]; !known {
			missing = true
		}
	}
	if missing && r.now().Sub(r.scannedAt) >= rescanEvery {
		r.walkFDs()
	}
	for socket, inode := range inodes {
		pid, ok := r.holders[inode]
		if !ok {
			continue
		}
		if owner, ok := r.ownerOf(pid); ok {
			out[socket] = owner
		}
	}
	return out
}

func (r *Resolver) ownerOf(pid int) (Owner, bool) {
	now := r.now()
	if cached, ok := r.pids[pid]; ok && now.Sub(cached.at) < pidTTL {
		return cached.owner, true
	}
	dir := filepath.Join(r.root, strconv.Itoa(pid))
	cgroup, err := os.ReadFile(filepath.Join(dir, "cgroup"))
	if err != nil {
		return Owner{}, false
	}
	owner := FromCgroup(string(cgroup))
	owner.PID = pid
	if comm, err := os.ReadFile(filepath.Join(dir, "comm")); err == nil {
		owner.Process = strings.TrimSpace(string(comm))
	}
	if len(r.pids) >= maxCached {
		r.pids = map[int]pidOwner{}
	}
	r.pids[pid] = pidOwner{owner: owner, at: now}
	return owner, true
}

// readTables maps each local address of the network's sockets (v4 and v6 tables) to its inode.
func (r *Resolver) readTables(network string) map[netip.AddrPort]uint64 {
	out := map[netip.AddrPort]uint64{}
	for _, name := range []string{network, network + "6"} {
		file, err := os.Open(filepath.Join(r.root, "net", name))
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 0, 4096), 1<<20)
		for scanner.Scan() {
			local, inode, ok := parseSocketLine(scanner.Text())
			if ok {
				out[local] = inode
			}
		}
		file.Close()
	}
	return out
}

// parseSocketLine reads " sl local_address rem_address st ... uid timeout inode" of /proc/net/tcp{,6}.
func parseSocketLine(line string) (netip.AddrPort, uint64, bool) {
	fields := strings.Fields(line)
	if len(fields) < 10 || fields[0] == "sl" {
		return netip.AddrPort{}, 0, false
	}
	local, ok := parseHexAddr(fields[1])
	if !ok {
		return netip.AddrPort{}, 0, false
	}
	inode, err := strconv.ParseUint(fields[9], 10, 64)
	if err != nil || inode == 0 {
		return netip.AddrPort{}, 0, false
	}
	return local, inode, true
}

// parseHexAddr reads "0100007F:1F90": the address as 32-bit words in host (little-endian) order, then the port.
func parseHexAddr(value string) (netip.AddrPort, bool) {
	host, portHex, found := strings.Cut(value, ":")
	if !found {
		return netip.AddrPort{}, false
	}
	port, err := strconv.ParseUint(portHex, 16, 16)
	if err != nil {
		return netip.AddrPort{}, false
	}
	raw, err := hex.DecodeString(host)
	if err != nil || (len(raw) != 4 && len(raw) != 16) {
		return netip.AddrPort{}, false
	}
	for word := 0; word < len(raw); word += 4 {
		raw[word], raw[word+1], raw[word+2], raw[word+3] = raw[word+3], raw[word+2], raw[word+1], raw[word]
	}
	addr, ok := netip.AddrFromSlice(raw)
	if !ok {
		return netip.AddrPort{}, false
	}
	return netip.AddrPortFrom(addr.Unmap(), uint16(port)), true
}

// walkFDs rebuilds inode -> pid from every readable /proc/<pid>/fd.
func (r *Resolver) walkFDs() {
	r.scannedAt = r.now()
	holders := map[uint64]int{}
	entries, err := os.ReadDir(r.root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		fdDir := filepath.Join(r.root, entry.Name(), "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil || !strings.HasPrefix(target, "socket:[") {
				continue
			}
			inode, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(target, "socket:["), "]"), 10, 64)
			if err == nil {
				if _, taken := holders[inode]; !taken {
					holders[inode] = pid
				}
			}
		}
		if len(holders) >= maxCached*4 {
			break
		}
	}
	r.holders = holders
}
