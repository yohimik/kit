//go:build !tinygo

package pubsub

import "hash/maphash"

var poolSeed = maphash.MakeSeed()

func hashString(key string) uint64 { return maphash.String(poolSeed, key) }
