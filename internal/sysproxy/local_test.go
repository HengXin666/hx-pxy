package sysproxy

import "testing"

func TestLocalProxyPortAndOff(t *testing.T) {
	gnome := map[string]string{
		"org.gnome.system.proxy mode":       "'manual'",
		"org.gnome.system.proxy.http host":  "'127.0.0.1'",
		"org.gnome.system.proxy.http port":  "7897",
		"org.gnome.system.proxy.https host": "''",
	}
	if port, ok := LocalProxyPort(DesktopGNOME, gnome); !ok || port != 7897 {
		t.Fatalf("gnome: %d %v", port, ok)
	}
	off := ProxyOff(DesktopGNOME, gnome)
	if off["org.gnome.system.proxy mode"] != "'none'" || gnome["org.gnome.system.proxy mode"] != "'manual'" {
		t.Fatalf("off %v, input changed %v", off, gnome)
	}
	remote := map[string]string{"ProxyType": "1", "httpProxy": "http://10.0.0.2 3128"}
	if _, ok := LocalProxyPort(DesktopKDE, remote); ok {
		t.Fatal("a remote proxy is not local")
	}
	if _, ok := LocalProxyPort(DesktopKDE, map[string]string{"ProxyType": "0", "httpProxy": "http://127.0.0.1 7897"}); ok {
		t.Fatal("proxy off is not reported")
	}
}
