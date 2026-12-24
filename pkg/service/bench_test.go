package service_test

import (
	"testing"

	"github.com/yohimik/kit/pkg/service"
)

func BenchmarkService(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		s := service.New(service.Options{OverrideSettings: service.Settings{Name: "worker"}})
		s.Stop()
	}
}

func BenchmarkContextName(b *testing.B) {
	s := service.New(service.Options{OverrideSettings: service.Settings{Name: "worker"}})
	defer s.Stop()
	b.ReportAllocs()
	for b.Loop() {
		service.GetName(s.Context())
	}
}
