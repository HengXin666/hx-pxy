package clientprofile

import (
	"encoding/base64"
	"mime"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/HengXin666/hx-pxy/internal/subscription"
)

// fetchedOf turns one download into a Fetched: the body, the usage header,
// and the name and update interval the subscription server suggests.
func fetchedOf(result subscription.FetchResult) Fetched {
	metadata := result.Metadata
	return Fetched{
		Content:     result.Content,
		Usage:       ParseUserInfo(metadata.UserInfo),
		Title:       profileTitle(metadata.ProfileTitle, metadata.ContentDisposition),
		UpdateHours: updateHours(metadata.ProfileUpdateInterval),
	}
}

// profileTitle reads Profile-Title (plain, or "base64:<text>" as Clash
// Verge Rev accepts it), then the Content-Disposition file name without its
// extension.
func profileTitle(title, disposition string) string {
	title = strings.TrimSpace(title)
	if encoded, ok := strings.CutPrefix(title, "base64:"); ok {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
		if err != nil {
			decoded, err = base64.RawStdEncoding.DecodeString(strings.TrimSpace(encoded))
		}
		title = ""
		if err == nil {
			title = strings.TrimSpace(string(decoded))
		}
	}
	if title != "" {
		return clampName(title)
	}
	_, params, err := mime.ParseMediaType(disposition)
	if err != nil {
		return ""
	}
	name := strings.TrimSpace(params["filename"])
	switch strings.ToLower(path.Ext(name)) {
	case ".yaml", ".yml", ".txt", ".json", ".conf":
		name = strings.TrimSuffix(name, path.Ext(name))
	}
	return clampName(strings.TrimSpace(name))
}

// updateHours reads Profile-Update-Interval, a whole number of hours.
func updateHours(header string) int {
	hours, err := strconv.Atoi(strings.TrimSpace(header))
	if err != nil || hours <= 0 || hours > 24*365 {
		return 0
	}
	return hours
}

// hostName is the fallback name of a remote profile: its host without "www.".
func hostName(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return clampName(strings.TrimPrefix(parsed.Hostname(), "www."))
}

// clampName cuts a suggested name to maxProfileNameLength bytes on a rune
// boundary.
func clampName(name string) string {
	if len(name) <= maxProfileNameLength {
		return name
	}
	cut := maxProfileNameLength
	for cut > 0 && !utf8.RuneStart(name[cut]) {
		cut--
	}
	return name[:cut]
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
