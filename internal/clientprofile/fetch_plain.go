package clientprofile

import (
	"errors"
	"strings"
)

// plainFetchError is the download failure a person reads in the add dialog
// and on the profile card: what went wrong and what to do, in plain Chinese,
// with the loader's own words kept at the end for a bug report. The loader
// (internal/subscription) has no typed errors, so the table matches its
// texts; fetch_plain_test.go pins every row against the real loader, so a
// changed text fails a test instead of falling back silently.
/*
订阅下载与转换失败说人话: 原因 + 该怎么办, 原文放括号里
.agents/notes/implemented/feature/2026-12-30-personal-onboarding.md
*/
func plainFetchError(err error) error {
	if err == nil {
		return nil
	}
	raw := err.Error()
	direct := raw
	if head, _, found := strings.Cut(strings.TrimPrefix(raw, "direct: "), "; via "+FetchGroup+": "); found {
		direct = head
	}
	for _, row := range fetchFailureTexts {
		// the direct dial hides a private address behind "network request
		// failed"; the retry through hx-fastest names it
		if strings.Contains(direct, row.match) || row.anywhere && strings.Contains(raw, row.match) {
			return &plainError{text: row.text + " (" + raw + ")", err: err}
		}
	}
	return &plainError{text: "订阅下载失败, 检查链接和网络后再试 (" + raw + ")", err: err}
}

type plainError struct {
	text string
	err  error
}

func (e *plainError) Error() string { return e.text }
func (e *plainError) Unwrap() error { return e.err }

// fetchFailureTexts: first match wins, so the specific HTTP codes come
// before the generic "returned HTTP"; anywhere rows also match the retry.
var fetchFailureTexts = []struct {
	match, text string
	anywhere    bool
}{
	{"restricted address", "订阅地址指向本机或局域网, 为安全起见不下载: 填机场给的公网链接, 本机文件用「导入本地文件」", true},
	{"returned HTTP 401", "订阅服务器拒绝了这个链接 (401): 链接里的令牌失效了, 去机场网站重新复制订阅链接", false},
	{"returned HTTP 403", "订阅服务器拒绝了这个链接 (403): 订阅可能到期或被重置, 去机场网站重新复制订阅链接", false},
	{"returned HTTP 404", "订阅服务器找不到这个链接 (404): 链接可能复制错了或已被重置, 去机场网站重新复制", false},
	{"returned HTTP 429", "订阅服务器说请求太频繁 (429): 过几分钟再更新", false},
	{"returned HTTP 5", "订阅服务器自己出错了 (5xx): 过一会儿再试, 或联系机场", false},
	{"returned HTTP", "订阅服务器没有给出订阅内容: 检查链接是否完整", false},
	{"is empty", "订阅链接能打开, 但内容是空的: 订阅可能到期或流量用完, 去机场网站看看", false},
	{"exceeds", "订阅内容太大 (超过上限), 不像是一份订阅: 检查链接是否正确", false},
	{"timed out", "连接订阅服务器超时: 检查网络; 机场被墙时先导入一份能用的配置, 之后会自动经节点更新", false},
	{"network request failed", "连不上订阅服务器: 检查网络和链接里的域名", false},
	{"redirect limit", "订阅链接跳转太多次, 打不开: 换机场给的另一条订阅链接", false},
	{"userinfo is not allowed", "订阅链接里不能带用户名密码 (user:pass@): 换成机场给的普通订阅链接", false},
	{"fragment is not allowed", "订阅链接末尾带了 # 片段: 去掉 # 及后面的内容再试", false},
}

// errNotSubscription is a download that is neither a Clash document nor a
// node list; its text says what a person should check.
var errNotSubscription = errors.New("这不是一份订阅: 既不是 Clash 配置, 也不是节点链接 (base64 / ss:// vmess:// 等 / sing-box)。" +
	"多半是复制成了机场网页或登录页的地址, 去机场后台找「复制订阅链接」或「Clash 订阅」")
