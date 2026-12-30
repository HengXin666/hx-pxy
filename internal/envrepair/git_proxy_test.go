package envrepair

import (
	"strings"
	"testing"
)

func TestGitProxyAtDeadPortIsReported(t *testing.T) {
	facts := Facts{
		Listening: map[int]Listener{7890: {PID: 9}},
		GitConfigs: []File{{Path: "/home/hx/.gitconfig", Content: []byte(
			"[user]\n\tname = hx\n[http \"https://github.com\"]\n\tproxy = http://127.0.0.1:2334\n[https]\n\tproxy = socks5://127.0.0.1:7890\n")}},
	}
	actions := detectGitProxies(facts)
	if len(actions) != 1 {
		t.Fatalf("actions %+v", actions)
	}
	action := actions[0]
	if action.Kind != KindGitProxy || action.Executable() || action.Manual != "git config --global --unset http.https://github.com.proxy" ||
		!strings.Contains(action.Summary, "127.0.0.1:2334") {
		t.Fatalf("action %+v", action)
	}
	states := ProxyStates(facts)
	if len(states) != 2 || states[0].Reader != "git" || states[0].Listening || !states[1].Listening || states[0].Manual == "" {
		t.Fatalf("states %+v", states)
	}
}

func TestGitProxyXDGFileAndRemoteHost(t *testing.T) {
	facts := Facts{GitConfigs: []File{{Path: "/home/hx/.config/git/config", Content: []byte(
		"[http]\n  proxy = http://10.0.0.2:8080\n[http]\nproxy=127.0.0.1:12334\n")}}}
	actions := detectGitProxies(facts)
	if len(actions) != 1 || actions[0].Manual != "git config --file /home/hx/.config/git/config --unset http.proxy" {
		t.Fatalf("actions %+v", actions)
	}
}

func TestUnownedDeadDesktopProxyCarriesItsCommand(t *testing.T) {
	f := newStaleGSettings(t, true)
	f.stores["gsettings"] = manualAt(2334)
	actions := plan(t, f)
	if len(actions) != 1 || actions[0].Executable() || !strings.HasPrefix(actions[0].Manual, "gsettings set org.gnome.system.proxy mode") {
		t.Fatalf("actions %+v", actions)
	}
}
