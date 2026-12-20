package sysproxy

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

/*
R13: /status 报事实, 不只报开关 (systemProxy.applied)
docs/RELIABILITY.md R13
*/

// readBackTTL bounds how often Applied shells out: the KDE read-back is five
// kreadconfig6 processes and the GNOME one eight gsettings processes, and
// /status is polled. Five seconds is short enough that a change made in the
// desktop's own settings shows up on the next refresh a person would make.
// Enable and Disable drop the cached answer; the env desktop reads one file
// and is never cached.
const readBackTTL = 5 * time.Second

type readBack struct {
	at      time.Time
	address string
	applied bool
}

// Applied reports whether the desktop's current proxy points at host:port:
// KDE ProxyType 1 with httpProxy and httpsProxy at it, GNOME mode 'manual'
// with the http and https host and port at it, or (env desktop) the
// environment file carrying http_proxy and https_proxy at it. A failed
// read-back is an error and is not cached.
func (s *Service) Applied(ctx context.Context, host string, port int) (bool, error) {
	address := net.JoinHostPort(host, strconv.Itoa(port))
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	cached := s.desktop != DesktopEnv && s.readBack.address == address &&
		!s.readBack.at.IsZero() && now.Sub(s.readBack.at) < readBackTTL
	if cached {
		return s.readBack.applied, nil
	}
	applied, err := s.readApplied(ctx, host, port)
	if err != nil {
		s.readBack = readBack{}
		return false, err
	}
	s.readBack = readBack{at: now, address: address, applied: applied}
	return applied, nil
}

func (s *Service) readApplied(ctx context.Context, host string, port int) (bool, error) {
	switch s.desktop {
	case DesktopKDE:
		values, err := s.readKDE(ctx)
		if err != nil {
			return false, err
		}
		return values["ProxyType"] == "1" && kdePointsAt(values["httpProxy"], host, port) &&
			kdePointsAt(values["httpsProxy"], host, port), nil
	case DesktopGNOME:
		values, err := s.readGNOME(ctx)
		if err != nil {
			return false, err
		}
		portText := strconv.Itoa(port)
		return gvariantText(values["org.gnome.system.proxy mode"]) == "manual" &&
			gvariantText(values["org.gnome.system.proxy.http host"]) == host &&
			gvariantText(values["org.gnome.system.proxy.http port"]) == portText &&
			gvariantText(values["org.gnome.system.proxy.https host"]) == host &&
			gvariantText(values["org.gnome.system.proxy.https port"]) == portText, nil
	default:
		return s.environmentPointsAt(host, port)
	}
}

// kdePointsAt parses a kioslaverc proxy value, "http://host port" as
// kdeProxyValues writes it or "http://host:port" as the KDE dialog may.
func kdePointsAt(value, host string, port int) bool {
	value = strings.TrimSpace(value)
	if _, rest, found := strings.Cut(value, "://"); found {
		value = rest
	}
	gotHost, gotPort, found := strings.Cut(value, " ")
	if !found {
		var err error
		if gotHost, gotPort, err = net.SplitHostPort(value); err != nil {
			return false
		}
	}
	return gotHost == host && strings.TrimSpace(gotPort) == strconv.Itoa(port)
}

// gvariantText strips the quotes gsettings prints around a string and the
// type prefix it prints for some integers ("uint32 7897").
func gvariantText(value string) string {
	value = strings.TrimSpace(value)
	if _, number, found := strings.Cut(value, " "); found && !strings.HasPrefix(value, "'") {
		value = number
	}
	return strings.Trim(value, "'")
}

// environmentPointsAt reads the environment file Enable writes.
func (s *Service) environmentPointsAt(host string, port int) (bool, error) {
	file, err := os.Open(s.config.EnvironmentFile)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read proxy environment file: %w", err)
	}
	defer file.Close()
	want := fmt.Sprintf("http://%s:%d", host, port) // as environmentContents writes it
	values := map[string]string{}
	// The file is ours and small; bound the read anyway.
	scanner := bufio.NewScanner(io.LimitReader(file, 64<<10))
	for scanner.Scan() {
		if key, value, found := strings.Cut(strings.TrimSpace(scanner.Text()), "="); found {
			values[key] = value
		}
	}
	if err := scanner.Err(); err != nil {
		return false, fmt.Errorf("read proxy environment file: %w", err)
	}
	return values["http_proxy"] == want && values["https_proxy"] == want, nil
}
