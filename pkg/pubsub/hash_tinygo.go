//go:build tinygo

package pubsub

import "time"

const (
	fnvOffsetBasis = 14695981039346656037
	fnvPrime       = 1099511628211
)

// TinyGo cannot compile hash/maphash against Go 1.27's runtime map package.
// A start-time seed keeps the table layout from being the same in every process.
var poolSeed = uint64(time.Now().UnixNano())

// FNV-1a over the key bytes.
func hashString(key string) uint64 {
	hash := fnvOffsetBasis ^ poolSeed
	for i := range len(key) {
		hash ^= uint64(key[i])
		hash *= fnvPrime
	}
	return hash
}
