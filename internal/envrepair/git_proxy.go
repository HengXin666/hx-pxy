package envrepair

import (
	"bufio"
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
)

// KindGitProxy is a git config proxy at a loopback port nobody listens on.
// The file is the person's own: it is reported with the command that
// removes the key, never changed.
const KindGitProxy Kind = "git_proxy"

// gitProxy is one proxy key of a git config file.
type gitProxy struct {
	file string // absolute path
	key  string // as git config names it: http.proxy, http.https://github.com.proxy
	host string
	port int
}

// parseGitProxies reads the http.proxy / https.proxy keys, including the
// per-URL ones ([http "https://github.com"] proxy = ...), at a loopback
// address.
func parseGitProxies(file File) []gitProxy {
	var found []gitProxy
	section := ""
	scanner := bufio.NewScanner(bytes.NewReader(file.Content))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if strings.HasPrefix(line, "[") {
			section = gitSection(line)
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "proxy") {
			continue
		}
		name := strings.ToLower(section)
		if name != "http" && name != "https" && !strings.HasPrefix(name, "http.") && !strings.HasPrefix(name, "https.") {
			continue
		}
		host, port, ok := proxyLine("http_proxy=" + strings.TrimSpace(value))
		if !ok {
			continue
		}
		found = append(found, gitProxy{file: file.Path, key: section + ".proxy", host: host, port: port})
	}
	return found
}

// gitSection turns `[http "https://github.com"]` into http.https://github.com.
func gitSection(line string) string {
	inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line, "["), "]"))
	name, sub, found := strings.Cut(inner, " ")
	if !found {
		return inner
	}
	return name + "." + strings.Trim(strings.TrimSpace(sub), `"`)
}

// manual is the command that removes the key.
func (p gitProxy) manual() string {
	scope := "--global"
	if filepath.Base(p.file) == "config" {
		scope = "--file " + p.file
	}
	return fmt.Sprintf("git config %s --unset %s", scope, p.key)
}

func (p gitProxy) label() string {
	return fmt.Sprintf("%s 的 %s", displayPath(p.file), p.key)
}

// displayPath shortens a home path for a label; the checkup redacts the
// home directory of everything it answers anyway.
func displayPath(path string) string {
	if strings.HasSuffix(path, "/.gitconfig") {
		return "~/.gitconfig"
	}
	return path
}

/*
一键体检: 常见故障一句话定位, 一个按钮修复
.agents/notes/implemented/feature/2026-12-30-quick-triage.md
*/
func detectGitProxies(f Facts) []Action {
	var actions []Action
	for _, file := range f.GitConfigs {
		for _, proxy := range parseGitProxies(file) {
			if portLive(f, proxy.port) || waitingForUs(f, proxy.port) {
				continue
			}
			actions = append(actions, Action{
				ID: fmt.Sprintf("git_proxy:%s:%s", file.Path, proxy.key), Kind: KindGitProxy, Privilege: PrivilegeReport,
				Target:  proxy.label(),
				Summary: fmt.Sprintf("%s 指向 127.0.0.1:%d, 没有程序在听, git 拉 GitHub 会失败; 是你自己的文件, 只报告, 复制命令自己删", proxy.label(), proxy.port),
				Manual:  proxy.manual(), step: Step{Op: OpNone},
			})
		}
	}
	return actions
}

// gitProxyStates lists the git proxies for the checkup's proxy layer.
func gitProxyStates(f Facts) []ProxyState {
	var states []ProxyState
	for _, file := range f.GitConfigs {
		for _, proxy := range parseGitProxies(file) {
			states = append(states, ProxyState{Backend: "gitconfig", Label: proxy.label(), Reader: "git", Mode: "manual",
				Host: proxy.host, Port: proxy.port, Listening: portLive(f, proxy.port), Owner: portOwner(f, proxy.port), Manual: proxy.manual()})
		}
	}
	return states
}
