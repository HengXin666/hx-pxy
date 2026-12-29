package mihomo

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os/exec"
	"strings"
	"sync"
	"time"
)

/*
Client TUN DNS in systemd-resolved, issue #174.

Mihomo's sing-tun points resolved at the TUN by running `resolvectl domain`,
`default-route` and `dns` on every TUN start, and `resolvectl revert`
(synchronously) on every TUN stop. Each is a polkit request whose subject is
/usr/bin/resolvectl, so the desktop's trust rule for hx-pxy's TUN DNS never
matches and every TUN start asks the user three times; the revert also holds
TUN-off and quit until polkit answers. Mihomo or hx-pxyd themselves cannot be
that subject either: with file capabilities they are not dumpable, and the
same-user polkit agent cannot read which program they are.

With WithTUNLinkDNS, Mihomo runs with an empty PATH, so sing-tun finds no
resolvectl and touches resolved neither way, and once the managed TUN is up
this keeper runs `setpriv --no-new-privs -- hx-pxyd tun-dns hx-pxy-tun`: a
capability-free, dumpable hx-pxyd at its stable path makes the same three
calls (cmd/hx-pxyd/tun_dns.go). resolved forgets the settings when the TUN
link goes away, which replaces the revert.
*/

// tunLinkDNSTimeout bounds one helper run; the user may be answering a card.
const tunLinkDNSTimeout = 2 * time.Minute

type tunLinkDNS struct {
	argv   []string // the helper command; the device name is appended
	device string
	logger *slog.Logger
	run    func(ctx context.Context, argv []string) ([]byte, error)
	index  func(device string) (int, error)

	ctx    context.Context
	cancel context.CancelFunc
	wait   sync.WaitGroup

	mu    sync.Mutex
	busy  bool // a run loop owns the next step
	again bool // kicked while busy
	done  int  // the link index whose DNS is set
}

/*
WithTUNLinkDNS makes this Manager set the client TUN's resolved DNS itself, by
running command (the helper, e.g. setpriv ... hx-pxyd tun-dns) with the TUN
device appended, instead of letting Mihomo run resolvectl.
.agents/notes/implemented/bug-fix/2026-12-29-tun-dns-and-switch-latency.md
*/
func WithTUNLinkDNS(command ...string) ManagerOption {
	return func(manager *Manager) error {
		if len(command) == 0 {
			return errors.New("TUN link DNS helper command is required")
		}
		manager.linkDNS = newTUNLinkDNS(command, managedTUNDevice, manager.logger)
		return nil
	}
}

func newTUNLinkDNS(argv []string, device string, logger *slog.Logger) *tunLinkDNS {
	if logger == nil {
		logger = slog.Default()
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &tunLinkDNS{
		argv: append([]string(nil), argv...), device: device, logger: logger,
		run: func(ctx context.Context, argv []string) ([]byte, error) {
			return exec.CommandContext(ctx, argv[0], argv[1:]...).CombinedOutput()
		},
		index: func(device string) (int, error) {
			link, err := net.InterfaceByName(device)
			if err != nil {
				return 0, err
			}
			return link.Index, nil
		},
		ctx: ctx, cancel: cancel,
	}
}

// kick asks for the TUN DNS to be set; it never blocks, and kicks during a
// run coalesce into one more pass.
func (k *tunLinkDNS) kick() {
	if k == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.ctx.Err() != nil {
		return
	}
	if k.busy {
		k.again = true
		return
	}
	k.busy = true
	k.wait.Add(1)
	go k.loop() // owned by k: ends when no kick is pending, joined by close
}

func (k *tunLinkDNS) loop() {
	defer k.wait.Done()
	for {
		k.step()
		k.mu.Lock()
		if !k.again || k.ctx.Err() != nil {
			k.busy = false
			k.mu.Unlock()
			return
		}
		k.again = false
		k.mu.Unlock()
	}
}

// step runs the helper once for a TUN link it has not set yet.
func (k *tunLinkDNS) step() {
	index, err := k.index(k.device)
	if err != nil {
		return // the TUN is gone again; resolved dropped it with the link
	}
	k.mu.Lock()
	done := k.done == index
	k.mu.Unlock()
	if done {
		return
	}
	ctx, cancel := context.WithTimeout(k.ctx, tunLinkDNSTimeout)
	defer cancel()
	output, err := k.run(ctx, append(append([]string(nil), k.argv...), k.device))
	if err != nil {
		k.logger.Warn("set the TUN DNS in systemd-resolved failed; lookups keep the uplink DNS",
			"component", "dataplane", "device", k.device, "error", err, "output", strings.TrimSpace(string(output)))
		return
	}
	k.mu.Lock()
	k.done = index
	k.mu.Unlock()
	k.logger.Info("TUN DNS set in systemd-resolved", "component", "dataplane", "device", k.device, "index", index)
}

// close cancels a run in progress and waits for it.
func (k *tunLinkDNS) close() {
	if k == nil {
		return
	}
	k.mu.Lock()
	k.cancel()
	k.mu.Unlock()
	k.wait.Wait()
}

// environment is Mihomo's environment with PATH emptied, so sing-tun's
// exec.LookPath("resolvectl") fails and it leaves resolved alone; Mihomo
// runs nothing else from PATH.
func (k *tunLinkDNS) environment(environment []string) []string {
	if k == nil {
		return environment
	}
	out := make([]string, 0, len(environment)+1)
	for _, value := range environment {
		if !strings.HasPrefix(value, "PATH=") {
			out = append(out, value)
		}
	}
	return append(out, "PATH=")
}
