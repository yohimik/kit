package example

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yohimik/kit/pkg/config"
)

func TestLoad(t *testing.T) {
	files := map[string]string{
		"app.yaml": `
DISPLAYNAME: " worker "
ports: {HTTP: "80"}
enabled: {cache: "yes"}
env: {PATH: bin}
extra: {nested: [1, 2]}
servers:
  East: {$ref: ./east.json}
  Disabled: null
peers:
  West: {host: localhost}
labels:
  group: {names: "one,two"}
primary: {region: home}
optional: {port: 42}
replicas: {port: 7}
retries: 1,3
`,
		"east.json":  `{"tls":true,"children":{"A":{"$ref":"./child.toml"}}}`,
		"child.toml": "debug = false\nport = 99",
	}
	for name, contents := range files {
		if err := os.WriteFile(name, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	loader := config.NewLoader(config.Options{})
	values, _, err := loader.ReadSettings(t.Context(), "app.yaml", config.Sources{
		Environment: config.EnvBinding{
			OverrideSettings: config.EnvBindingSettings{Prefix: "APP_", Keys: []string{"ports.HTTP"}},
			Dependencies:     config.EnvBindingDependencies{Environ: []string{"APP_PORTS_HTTP=8080"}},
		},
		Flags: config.Overrides{"enabled.cache": false},
	})
	if err != nil {
		t.Fatal(err)
	}
	var dst Config
	if err := loader.Decode(t.Context(), values, "", ConfigFields(&dst)); err != nil {
		t.Fatal(err)
	}
	child := dst.Servers["East"].Children["A"]
	if dst.Name != "worker" || dst.Ports["HTTP"] != 8080 || len(dst.Enabled) != 1 || dst.Enabled["cache"] ||
		dst.Env["PATH"] != "bin" || dst.Extra["nested"] == nil || !dst.Servers["East"].TLS || len(dst.Servers) != 2 ||
		child.Debug == nil || *child.Debug || child.Port != 99 || dst.Peers["West"].Host != "localhost" ||
		!slices.Equal(dst.Labels["group"]["names"], []string{"one", "two"}) || dst.Primary.Region != "home" ||
		dst.Optional.Port != 42 || dst.Replicas[0].Port != 7 || !slices.Equal(dst.Retries, []int{1, 3}) {
		t.Fatalf("decoded %+v", dst)
	}
}

func TestValidation(t *testing.T) {
	for _, test := range []struct {
		key   string
		value any
		path  string
		cause error
	}{
		{"servers", map[string]any{"one": map[string]any{"unknown": 1}}, "app.servers.one.unknown", config.ErrUnknownKey},
		{"ports", map[string]any{"DNS": 1, "dns": 2}, "app.ports", config.ErrFoldCollision},
		{"ports", map[string]any{"bad": 1.5}, "app.ports.bad", nil},
		{"labels", map[string]any{"group": map[string]any{"names": []any{1, []any{}}}}, "app.labels.group.names[1]", nil},
		{"skip", true, "app.skip", config.ErrUnknownKey},
		{"displayName", []any{}, "app.displayName", nil},
		{"internal", true, "app.internal", config.ErrUnknownKey},
	} {
		dst := Config{Ports: map[string]int{"original": 1}}
		err := config.DecodeObject(map[string]any{test.key: test.value}, "app", ConfigFields(&dst))
		if err == nil || !strings.Contains(err.Error(), test.path) || (test.cause != nil && !errors.Is(err, test.cause)) || dst.Ports["original"] != 1 {
			t.Fatalf("path %q, err %v, ports %v", test.path, err, dst.Ports)
		}
	}
}
