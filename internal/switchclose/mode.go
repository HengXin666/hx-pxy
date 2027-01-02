// Package switchclose is the one path every exit change takes to close the
// connections still on the exit it left (issue #254): a user selection in
// either profile, the client's automatic pick and restored selections, a
// residential rotation, a url-test / fallback group moving on its own, and a
// configuration apply that removed nodes. It holds the policy (Mode) and the
// bounded close; the data plane supplies a Controller.
package switchclose

import (
	"fmt"
	"strings"
)

// Mode is how hard a switch closes the connections on the member it left.
type Mode string

const (
	// ModeAll closes every connection that went through the member left.
	ModeAll Mode = "all"
	// ModeSmart closes them all when the member left is dead; while it still
	// answers, long-lived connections (Policy) stay on it and the rest close.
	ModeSmart Mode = "smart"
	// ModeOff closes nothing.
	ModeOff Mode = "off"
)

// DefaultMode is the mode before the owner picks one.
const DefaultMode = ModeSmart

// ParseMode reads a mode as the API and the settings spell it.
func ParseMode(text string) (Mode, error) {
	switch mode := Mode(strings.ToLower(strings.TrimSpace(text))); mode {
	case ModeAll, ModeSmart, ModeOff:
		return mode, nil
	}
	return "", fmt.Errorf("switch close mode %q is not one of all, smart, off", text)
}

// FromLegacy reads the boolean closeOnSwitch of settings written before the
// mode existed: true (the old default, and what most documents hold without
// anyone choosing it) reads as the new default, false as off.
func FromLegacy(enabled bool) Mode {
	if enabled {
		return DefaultMode
	}
	return ModeOff
}

// Resolve is the effective mode of a settings document that may hold either
// field: a valid mode wins, otherwise the legacy boolean decides.
func Resolve(mode Mode, legacy bool) Mode {
	if parsed, err := ParseMode(string(mode)); err == nil {
		return parsed
	}
	return FromLegacy(legacy)
}
