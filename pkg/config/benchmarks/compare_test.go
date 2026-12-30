package benchmarks

import (
	"bytes"
	"context"
	"slices"
	"testing"

	"github.com/knadh/koanf/parsers/json"
	"github.com/knadh/koanf/providers/rawbytes"
	"github.com/knadh/koanf/v2"
	"github.com/spf13/viper"

	"github.com/yohimik/kit/pkg/config"
)

type server struct {
	Host string
	Port int
}

type app struct {
	Name   string
	Debug  bool
	Tags   []string
	Server *server
}

var document = []byte(`{"name":"web","debug":true,"tags":["api","v1"],"server":{"host":"localhost","port":8080}}`)

func loadKit(ctx context.Context, dst *app) error {
	l := config.NewLoader(config.Options{
		Dependencies: config.Dependencies{ReadFile: func(string) ([]byte, error) { return document, nil }},
	})
	tree, err := l.ReadTree(ctx, "app.json")
	if err != nil {
		return err
	}
	return config.DecodeObject(tree.Settings(l, nil), "", config.Fields{
		"name":  config.String(&dst.Name),
		"debug": config.Bool(&dst.Debug),
		"tags":  config.Strings(&dst.Tags),
		"server": config.Object(&dst.Server, func(s *server) config.Fields {
			return config.Fields{"host": config.String(&s.Host), "port": config.Int(&s.Port)}
		}),
	})
}

func loadKoanf(_ context.Context, dst *app) error {
	loader := koanf.New(".")
	if err := loader.Load(rawbytes.Provider(document), json.Parser()); err != nil {
		return err
	}
	return loader.Unmarshal("", dst)
}

func loadViper(_ context.Context, dst *app) error {
	v := viper.New()
	v.SetConfigType("json")
	if err := v.ReadConfig(bytes.NewReader(document)); err != nil {
		return err
	}
	return v.Unmarshal(dst)
}

var loaders = map[string]func(context.Context, *app) error{"Kit": loadKit, "Koanf": loadKoanf, "Viper": loadViper}

func TestEndToEndSameConfig(t *testing.T) {
	for name, load := range loaders {
		var dst app
		if err := load(t.Context(), &dst); err != nil {
			t.Fatal(name, err)
		}
		if dst.Name != "web" || !dst.Debug || !slices.Equal(dst.Tags, []string{"api", "v1"}) ||
			dst.Server == nil || *dst.Server != (server{Host: "localhost", Port: 8080}) {
			t.Errorf("%s: %+v", name, dst)
		}
	}
}

func BenchmarkJSONToStruct(b *testing.B) {
	for name, load := range loaders {
		b.Run(name, func(b *testing.B) {
			ctx := b.Context()
			b.ReportAllocs()
			for b.Loop() {
				var dst app
				if err := load(ctx, &dst); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
