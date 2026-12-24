package pubsub

import (
	"math/bits"
	"sync"
	"sync/atomic"
)

const (
	shardBits           = 4
	shardCount          = 1 << shardBits
	shardMask           = shardCount - 1
	initialBucketCount  = 8
	bucketGrowthFactor  = 2
	bucketsPerKey       = 2
	shrinkBucketsPerKey = 8
	bucketMaskOffset    = 1
	integerMultiplier   = 0x9e3779b97f4a7c15
	integerRotationBits = 32
)

// Rotate the product so consecutive integers spread across shards and buckets.
func hashInteger(key int) uint64 {
	return bits.RotateLeft64(uint64(key)*integerMultiplier, integerRotationBits)
}

// Each shard serializes its writers. The low hash bits select the shard and
// the following bits address its independently sized power-of-two table.
type eventIndex[K comparable] [shardCount]eventShard[K]

type eventShard[K comparable] struct {
	current  atomic.Pointer[bucketTable[K]]
	mu       sync.Mutex
	keys     int
	bindings handlerBindings
}

type bucketTable[K comparable] []atomic.Pointer[poolEntry[K]]

type poolEntry[K comparable] struct {
	key      K
	hash     uint64
	handlers handlerList
	next     atomic.Pointer[poolEntry[K]]
}

func (table bucketTable[K]) bucket(hash uint64) *atomic.Pointer[poolEntry[K]] {
	return &table[(hash>>shardBits)&uint64(len(table)-bucketMaskOffset)]
}

func (index *eventIndex[K]) lookup(hash uint64, key K) handlerList {
	table := index[hash&shardMask].current.Load()
	if table == nil {
		return nil
	}
	for entry := table.bucket(hash).Load(); entry != nil; entry = entry.next.Load() {
		if entry.key == key {
			return entry.handlers
		}
	}
	return nil
}

func (index *eventIndex[K]) add(hash uint64, key K, handler Handlerx) {
	shard := &index[hash&shardMask]
	shard.mu.Lock()
	defer shard.mu.Unlock()
	table := shard.current.Load()
	if table == nil {
		table = shard.resize(initialBucketCount)
	}
	link := table.bucket(hash)
	for entry := link.Load(); entry != nil; entry = link.Load() {
		if entry.key == key {
			// Only the writer touches the new slot beyond the published prefix.
			entry.replaceHandlers(link, append(entry.handlers, shard.bindings.bind(handler)))
			return
		}
		link = &entry.next
	}
	shard.keys++
	if shard.keys*bucketsPerKey > len(*table) {
		table = shard.resize(len(*table) * bucketGrowthFactor)
	}
	head := table.bucket(hash)
	entry := &poolEntry[K]{key: key, hash: hash, handlers: handlerList{shard.bindings.bind(handler)}}
	entry.next.Store(head.Load())
	head.Store(entry)
}

func (index *eventIndex[K]) remove(hash uint64, key K, handler Handlerx) bool {
	shard := &index[hash&shardMask]
	shard.mu.Lock()
	defer shard.mu.Unlock()
	table := shard.current.Load()
	if table == nil {
		return subscriptionInactive
	}
	link := table.bucket(hash)
	for entry := link.Load(); entry != nil; entry = link.Load() {
		if entry.key != key {
			link = &entry.next
			continue
		}
		position := shard.bindings.remove(entry.handlers, handler)
		if position == missingHandlerIndex {
			return subscriptionInactive
		}
		if len(entry.handlers) > singleHandlerCount {
			entry.replaceHandlers(link, *entry.handlers.withoutHandler(position))
			return subscriptionUpdated
		}
		link.Store(entry.next.Load())
		shard.keys--
		if len(*table) > initialBucketCount && shard.keys*shrinkBucketsPerKey <= len(*table) {
			shard.resize(len(*table) / bucketGrowthFactor)
		}
		return subscriptionUpdated
	}
	return subscriptionInactive
}

func (entry *poolEntry[K]) replaceHandlers(link *atomic.Pointer[poolEntry[K]], handlers handlerList) {
	replacement := &poolEntry[K]{key: entry.key, hash: entry.hash, handlers: handlers}
	replacement.next.Store(entry.next.Load())
	link.Store(replacement)
}

// The shard writer builds fresh chains. Readers already walking the old
// table can finish without locks or observing a partially moved chain.
func (s *eventShard[K]) resize(count int) *bucketTable[K] {
	next := make(bucketTable[K], count)
	if table := s.current.Load(); table != nil {
		for i := range *table {
			for entry := (*table)[i].Load(); entry != nil; entry = entry.next.Load() {
				head := next.bucket(entry.hash)
				moved := &poolEntry[K]{key: entry.key, hash: entry.hash, handlers: entry.handlers}
				moved.next.Store(head.Load())
				head.Store(moved)
			}
		}
	}
	s.current.Store(&next)
	return &next
}
