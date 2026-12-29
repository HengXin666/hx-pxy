package checkup

import (
	"regexp"
	"strings"
)

// Redaction for everything a checkup answers, so an exported report can be
// pasted anywhere: URLs keep scheme and host only, token-like values and
// the home directory are masked.
var (
	urlPattern    = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/\s?#"']+)[^\s"']*`)
	secretPattern = regexp.MustCompile(`(?i)\b(token|key|secret|password|passwd|auth|sig|uuid)=([^&\s"']+)`)
	hexPattern    = regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`)
)

// Redact masks subscription URLs, tokens and home paths in text.
func Redact(text, home string) string {
	if text == "" {
		return text
	}
	text = secretPattern.ReplaceAllString(text, "$1=***")
	text = urlPattern.ReplaceAllStringFunc(text, func(match string) string {
		parts := urlPattern.FindStringSubmatch(match)
		host := parts[2]
		if at := strings.LastIndex(host, "@"); at >= 0 {
			host = "***@" + host[at+1:]
		}
		if len(match) > len(parts[1])+len(parts[2]) {
			return parts[1] + host + "/…"
		}
		return parts[1] + host
	})
	text = hexPattern.ReplaceAllString(text, "***")
	if home != "" && home != "/" {
		text = strings.ReplaceAll(text, home, "~")
	}
	return text
}
