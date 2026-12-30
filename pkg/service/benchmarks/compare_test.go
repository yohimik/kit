package benchmarks

import (
	"context"
	"testing"

	"github.com/yohimik/kit/pkg/service"
)

const workerName = "worker"

type nameKey struct{}

func serviceContext(parent context.Context) (context.Context, func()) {
	s := service.NewWithContext(parent, service.Options{OverrideSettings: service.Settings{Name: workerName}})
	return s.Context(), s.Stop
}

func namedContext(parent context.Context) (context.Context, func()) {
	return context.WithCancel(context.WithValue(parent, nameKey{}, workerName))
}

var lifetimes = []struct {
	name    string
	start   func(context.Context) (context.Context, func())
	getName func(context.Context) string
}{
	{"Kit", serviceContext, service.GetName},
	{"Context", namedContext, func(ctx context.Context) string { return ctx.Value(nameKey{}).(string) }},
}

func TestEndToEndNamedLifetime(t *testing.T) {
	for _, lifetime := range lifetimes {
		t.Run(lifetime.name, func(t *testing.T) {
			ctx, stop := lifetime.start(t.Context())
			defer stop()
			if ctx.Err() != nil || lifetime.getName(ctx) != workerName {
				t.Fatal("missing active worker")
			}
			stop()
			if ctx.Err() != context.Canceled || t.Context().Err() != nil {
				t.Fatal("wrong cancellation scope")
			}
		})
	}
}

func BenchmarkNamedLifetime(b *testing.B) {
	for _, lifetime := range lifetimes {
		b.Run(lifetime.name, func(b *testing.B) {
			parent := b.Context()
			b.ReportAllocs()
			for b.Loop() {
				ctx, stop := lifetime.start(parent)
				lifetime.getName(ctx)
				stop()
			}
		})
	}
}
