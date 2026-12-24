package main

import "testing"

func TestEndToEndSmoke(t *testing.T) {
	if err := run(); err != nil {
		t.Fatal(err)
	}
}
