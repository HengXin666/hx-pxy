package clientprofile

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestEditSeqDeleteAddsAndRemovesKeepingTheRest(t *testing.T) {
	content := "# mine\nprepend:\n  - {name: extra, type: socks5, server: 127.0.0.1, port: 1}\ndelete:\n  - old\n"
	out, changed, err := editSeqDelete(content, []string{"old", "HK 01", "JP 02"}, true)
	if err != nil || changed != 2 {
		t.Fatalf("add: %d %v", changed, err)
	}
	names, err := seqDeleteNames(out)
	if err != nil || !reflect.DeepEqual(names, []string{"old", "HK 01", "JP 02"}) {
		t.Fatalf("delete list %v %v\n%s", names, err, out)
	}
	if !strings.Contains(out, "# mine") || !strings.Contains(out, "extra") {
		t.Fatalf("rest of the layer lost:\n%s", out)
	}
	out, changed, err = editSeqDelete(out, []string{"HK 01", "missing"}, false)
	if err != nil || changed != 1 {
		t.Fatalf("remove: %d %v", changed, err)
	}
	if names, _ := seqDeleteNames(out); !reflect.DeepEqual(names, []string{"old", "JP 02"}) {
		t.Fatalf("after enable %v", names)
	}
	same, changed, _ := editSeqDelete(out, []string{"old"}, true)
	if changed != 0 || same != out {
		t.Fatalf("a no-op must leave the text alone")
	}
	if fresh, changed, err := editSeqDelete("", []string{"a"}, true); err != nil || changed != 1 || !strings.Contains(fresh, "delete:") {
		t.Fatalf("empty layer: %q %d %v", fresh, changed, err)
	}
}

func TestAddToLayerGroupCreatesThenExtendsASelectGroup(t *testing.T) {
	out, changed, err := addToLayerGroup("", "AI 精选", []string{"US 01", "JP 02"})
	if err != nil || changed != 2 {
		t.Fatalf("create: %d %v", changed, err)
	}
	out, changed, err = addToLayerGroup(out, "AI 精选", []string{"JP 02", "SG 03"})
	if err != nil || changed != 1 {
		t.Fatalf("extend: %d %v", changed, err)
	}
	var layer struct {
		Prepend []struct {
			Name    string   `yaml:"name"`
			Type    string   `yaml:"type"`
			Proxies []string `yaml:"proxies"`
		} `yaml:"prepend"`
	}
	if err := yaml.Unmarshal([]byte(out), &layer); err != nil {
		t.Fatal(err)
	}
	if len(layer.Prepend) != 1 || layer.Prepend[0].Type != "select" ||
		!reflect.DeepEqual(layer.Prepend[0].Proxies, []string{"US 01", "JP 02", "SG 03"}) {
		t.Fatalf("groups layer:\n%s", out)
	}
}

func TestCleanNamesTrimsAndDedupes(t *testing.T) {
	if got := cleanNames([]string{" a ", "a", "", "b"}); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("%v", got)
	}
}
