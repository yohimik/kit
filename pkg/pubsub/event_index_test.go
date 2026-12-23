package pubsub

import (
	"context"
	"slices"
	"testing"
)

func TestIndexCollisionsAndResize(t *testing.T) {
	// Force one chain to exercise replacement and removal away from its head.
	const hash = 0
	var index eventIndex[int]
	shard := &index[hash]
	var calls []int
	record := func(key int) HandlerFunc {
		return func(ctx context.Context) (context.Context, error) {
			calls = append(calls, key)
			return ctx, nil
		}
	}
	keys := make([]HandlerFunc, 64)
	for key := range keys {
		keys[key] = record(key)
		index.add(hash, key, keys[key])
	}
	grown := len(*shard.current.Load())
	if grown <= initialBucketCount || shard.keys != len(keys) {
		t.Fatalf("got %d buckets and %d keys after growth", grown, shard.keys)
	}
	for key, handler := range keys {
		extra := record(key + len(keys))
		index.add(hash, key, extra)
		snapshot := index.lookup(hash, key)
		if !index.remove(hash, key, handler) || !index.remove(hash, key, extra) {
			t.Fatalf("failed to remove handlers for colliding key %d", key)
		}
		if index.lookup(hash, key) != nil {
			t.Fatalf("retained key %d", key)
		}
		calls = nil
		snapshot.trigger(t.Context())
		if !slices.Equal(calls, []int{key, key + len(keys)}) {
			t.Fatalf("snapshot for key %d delivered %v", key, calls)
		}
	}
	if got := len(*shard.current.Load()); got != initialBucketCount || shard.keys != 0 {
		t.Fatalf("got %d buckets and %d keys after removing every key", got, shard.keys)
	}
}

func TestIndexResizeHysteresis(t *testing.T) {
	var index eventIndex[int]
	var handler HandlerFunc = func(ctx context.Context) (context.Context, error) { return ctx, nil }
	shard := &index[0]
	const threshold = initialBucketCount / bucketsPerKey
	for key := range threshold {
		index.add(0, key, handler)
	}
	before := shard.current.Load()
	index.add(0, threshold, handler)
	after := shard.current.Load()
	if before == after {
		t.Fatal("index did not grow at capacity")
	}
	for range 100 {
		if !index.remove(0, threshold, handler) {
			t.Fatal("missing handler at resize boundary")
		}
		index.add(0, threshold, handler)
		if shard.current.Load() != after {
			t.Fatal("resized repeatedly at the growth boundary")
		}
	}
}

type receiver struct{ id int }

func (r *receiver) Handle(ctx context.Context) (context.Context, error) {
	return ctx, nil
}

func TestPoolReleasesHandlerBindings(t *testing.T) {
	var mutable DynamicPool
	var fixed StaticPool
	handler := &receiver{id: 1}
	for _, key := range []any{42, "event", int64(42)} {
		for range 2 {
			fixed.Subscribe(key, handler)
			mutable.Subscribe(key, handler)
		}
		for range 2 {
			if !mutable.Unsubscribe(key, handler) {
				t.Fatal("lost duplicate object registration")
			}
		}
	}
	if mutable.bindings != nil || mutable.integers[hashInteger(42)&shardMask].bindings != nil {
		t.Fatal("retained a removed receiver")
	}
	for i := range mutable.strings {
		if mutable.strings[i].bindings != nil {
			t.Fatal("retained a string registration")
		}
	}
	if len(fixed.bindings) != 6 {
		t.Fatal("lost receiver identity before freeze")
	}
	fixed.Trigger(t.Context(), "missing")
	if fixed.bindings != nil {
		t.Fatal("retained removal metadata after freeze")
	}
}
