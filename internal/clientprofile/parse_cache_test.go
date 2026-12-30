package clientprofile

import (
	"context"
	"testing"
)

func TestComposedDocumentsDoNotShareTheParsedProfile(t *testing.T) {
	content := []byte("proxies:\n  - {name: a, type: ss, server: 127.0.0.1, port: 1, cipher: aes-128-gcm, password: p}\nrules:\n  - MATCH,DIRECT\n")
	compose := func() Document {
		document, err := Compose(context.Background(), ComposeInput{ProfileName: "p", Content: content})
		if err != nil {
			t.Fatal(err)
		}
		return document
	}
	first := compose()
	first.Config["proxies"].([]any)[0].(map[string]any)["name"] = "edited"
	first.Config["dns"] = map[string]any{"enable": true}
	second := compose()
	if name := second.Config["proxies"].([]any)[0].(map[string]any)["name"]; name != "a" {
		t.Fatalf("second compose sees proxy %v, want a: the edit of the first leaked", name)
	}
	if _, leaked := second.Config["dns"]; leaked {
		t.Fatal("second compose sees the dns key the first caller added")
	}
	copied := second.clone()
	copied.Config["proxies"].([]any)[0].(map[string]any)["name"] = "edited"
	copied.RuleSources[0] = "edited"
	if second.Config["proxies"].([]any)[0].(map[string]any)["name"] != "a" || second.RuleSources[0] == "edited" {
		t.Fatal("clone shares state with its document")
	}
}
