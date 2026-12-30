package board

import (
	"strings"
	"unicode"
)

// regionWords maps the words subscriptions put in node names to an ISO 3166 code. Latin codes only
// match as a whole token ("HK-01", "US|x2"), so "Invite" never reads as India.
var regionWords = []struct {
	code  string
	words []string
}{
	{"HK", []string{"香港", "港", "Hong Kong", "HongKong"}},
	{"TW", []string{"台湾", "臺灣", "台北", "Taiwan"}},
	{"JP", []string{"日本", "东京", "東京", "大阪", "Japan", "Tokyo"}},
	{"SG", []string{"新加坡", "狮城", "Singapore"}},
	{"US", []string{"美国", "美國", "洛杉矶", "圣何塞", "西雅图", "硅谷", "United States", "America"}},
	{"KR", []string{"韩国", "韓國", "首尔", "Korea", "Seoul"}},
	{"GB", []string{"英国", "伦敦", "United Kingdom", "London", "UK"}},
	{"DE", []string{"德国", "法兰克福", "Germany"}},
	{"FR", []string{"法国", "巴黎", "France"}},
	{"NL", []string{"荷兰", "Netherlands"}},
	{"CA", []string{"加拿大", "Canada"}},
	{"AU", []string{"澳大利亚", "澳洲", "Australia"}},
	{"RU", []string{"俄罗斯", "Russia"}},
	{"IN", []string{"印度", "India"}},
	{"TR", []string{"土耳其", "Turkey"}},
	{"BR", []string{"巴西", "Brazil"}},
	{"AR", []string{"阿根廷", "Argentina"}},
	{"VN", []string{"越南", "Vietnam"}},
	{"TH", []string{"泰国", "Thailand"}},
	{"MY", []string{"马来西亚", "Malaysia"}},
	{"PH", []string{"菲律宾", "Philippines"}},
	{"MO", []string{"澳门", "Macau"}},
}

// ambiguousCodes are codes that are also common words in node names: GB is the traffic unit (剩余流量 12 GB),
// IN is English.
var ambiguousCodes = map[string]bool{"GB": true, "IN": true}

// RegionNames is the label of each code the board shows as a facet.
var RegionNames = map[string]string{
	"HK": "香港", "TW": "台湾", "JP": "日本", "SG": "新加坡", "US": "美国", "KR": "韩国", "GB": "英国", "DE": "德国",
	"FR": "法国", "NL": "荷兰", "CA": "加拿大", "AU": "澳大利亚", "RU": "俄罗斯", "IN": "印度", "TR": "土耳其", "BR": "巴西",
	"AR": "阿根廷", "VN": "越南", "TH": "泰国", "MY": "马来西亚", "PH": "菲律宾", "MO": "澳门",
}

// RegionOf reads a node's region from its name: a flag emoji first, then a place word. Empty when the
// name says nothing.
func RegionOf(name string) string {
	if code := flagCode(name); code != "" {
		if code == "UK" {
			return "GB"
		}
		return code
	}
	var tokens map[string]bool // split only when a Latin word is tried
	for _, entry := range regionWords {
		for _, word := range entry.words {
			if isLatin(word) {
				if tokens == nil {
					tokens = latinTokens(name)
				}
				if tokens[strings.ToUpper(word)] {
					return entry.code
				}
				if strings.Contains(word, " ") && strings.Contains(strings.ToUpper(name), strings.ToUpper(word)) {
					return entry.code
				}
				continue
			}
			if strings.Contains(name, word) {
				return entry.code
			}
		}
		if tokens == nil {
			tokens = latinTokens(name)
		}
		if tokens[entry.code] && !ambiguousCodes[entry.code] {
			return entry.code
		}
	}
	return ""
}

// flagCode decodes the first pair of regional indicator symbols (a flag emoji) into its two letters.
func flagCode(name string) string {
	var letters []rune
	for _, r := range name {
		if r >= 0x1F1E6 && r <= 0x1F1FF {
			letters = append(letters, 'A'+(r-0x1F1E6))
			if len(letters) == 2 {
				return string(letters)
			}
			continue
		}
		letters = letters[:0]
	}
	return ""
}

func latinTokens(name string) map[string]bool {
	tokens := map[string]bool{}
	for _, field := range strings.FieldsFunc(name, func(r rune) bool { return r > unicode.MaxASCII || !unicode.IsLetter(r) }) {
		tokens[strings.ToUpper(field)] = true
	}
	return tokens
}

func isLatin(word string) bool {
	for _, r := range word {
		if r > unicode.MaxASCII {
			return false
		}
	}
	return true
}
