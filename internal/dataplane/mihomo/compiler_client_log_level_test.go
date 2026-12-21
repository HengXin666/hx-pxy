package mihomo

import (
	"context"
	"fmt"
	"testing"
)

// #91: the subscription profile's top-level log-level must not override the
// system setting performance.log_level.
func TestClientProfileLogLevelFollowsSystemSetting(t *testing.T) {
	for _, level := range []string{"warning", "info", "debug"} {
		t.Run(level, func(t *testing.T) {
			repository := clientTestRepository(t)
			repository.settings = fmt.Sprintf(`{"tun":{"enabled":true,"proxy_group_id":"g1"},"dns":{"enabled":true},"performance":{"log_level":%q}}`, level)
			compiler, err := NewCompiler(repository, plaintextCipher{})
			if err != nil {
				t.Fatal(err)
			}
			profile := clientTestDocument()
			profile.Config["log-level"] = "info"
			compiler.SetClientSource(staticClientSource{document: profile})
			compiled, err := compiler.Compile(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if got := decodeDocument(t, compiled.YAML)["log-level"]; got != level {
				t.Fatalf("log-level = %v, want system setting %q", got, level)
			}
		})
	}
}

func TestClientProfileLogLevelDefaultsToWarning(t *testing.T) {
	compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	profile := clientTestDocument()
	profile.Config["log-level"] = "info"
	compiler.SetClientSource(staticClientSource{document: profile})
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := decodeDocument(t, compiled.YAML)["log-level"]; got != "warning" {
		t.Fatalf("log-level = %v, want default warning", got)
	}
}
