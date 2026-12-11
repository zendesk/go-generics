package cache

import "github.com/zendesk/go-generics/encryption"

type cacheBackendCfg[K comparable, V any] struct {
	failThroughCache     CacheBackendAdapter[K, V]
	observer             CacheObserver[K]
	capacity             uint64
	ignoreCacheSetErrors bool
	encryptionOpts       []encryption.Option
	keyPrefix            string
	associatedDataFunc   func(storageKey string) []byte
}

type CacheBackendOption[K comparable, V any] func(cfg cacheBackendCfg[K, V]) cacheBackendCfg[K, V]

func setBackendOpts[K comparable, V any](opts ...CacheBackendOption[K, V]) cacheBackendCfg[K, V] {
	cfg := cacheBackendCfg[K, V]{
		capacity: ^uint64(0), // default capacity to maximum size,
	}

	for _, opt := range opts {
		cfg = opt(cfg)
	}

	return cfg
}

// WithFailThroughCache will set a fail-through cache. If the primary cache does not have the value, it will attempt to get it from the fail-through cache, and
// update the primary cache if the value is found.
func WithFailThroughCache[K comparable, V any](failThrough CacheBackendAdapter[K, V]) CacheBackendOption[K, V] {
	return func(cfg cacheBackendCfg[K, V]) cacheBackendCfg[K, V] {
		cfg.failThroughCache = failThrough
		return cfg
	}
}

// WithCapacity will ensure the cache cannot exceed the # of objects as defined here.
func WithCapacity[K comparable, V any](maxObjects uint64) CacheBackendOption[K, V] {
	return func(cfg cacheBackendCfg[K, V]) cacheBackendCfg[K, V] {
		cfg.capacity = maxObjects
		return cfg
	}
}

// IgnoreCacheSetErrors will ignore any errors that occur when setting a value in the cache and will not return an error to the client
func IgnoreCacheSetErrors[K comparable, V any]() CacheBackendOption[K, V] {
	return func(cfg cacheBackendCfg[K, V]) cacheBackendCfg[K, V] {
		cfg.ignoreCacheSetErrors = true
		return cfg
	}
}

// WithEncryptionOptions forwards the given encryption.Option values to the
// underlying EncryptorDecryptor used by NewEncryptedCache* constructors.
// It has no effect on non-encrypted caches.
func WithEncryptionOptions[K comparable, V any](opts ...encryption.Option) CacheBackendOption[K, V] {
	return func(cfg cacheBackendCfg[K, V]) cacheBackendCfg[K, V] {
		cfg.encryptionOpts = append(cfg.encryptionOpts, opts...)
		return cfg
	}
}

// WithAssociatedDataFunc replaces what an EncryptedCache built with
// NewEncryptedCacheWithKey or NewEncryptedCacheWithKeyring binds each value
// to. By default a value is bound to its storage key; with this option it is
// bound to fn(storageKey). Use it to add context to the binding, or to bind
// to less than the full storage key (for example without a backend prefix
// that may change). Values only decrypt when fn returns the same bytes for
// the key they were written under, so fn must be deterministic.
//
// The unversioned-format constructors (NewEncryptedCache,
// NewEncryptedCacheWithIterations, NewEncryptedCacheWithPassword) cannot bind
// values and refuse this option. It has no effect on non-encrypted caches.
func WithAssociatedDataFunc[K comparable, V any](fn func(storageKey string) []byte) CacheBackendOption[K, V] {
	return func(cfg cacheBackendCfg[K, V]) cacheBackendCfg[K, V] {
		cfg.associatedDataFunc = fn
		return cfg
	}
}

// WithPrefix configures a static prefix that the backend prepends to every
// cache key, on every Get/Set/Delete/GetOrSet call. Unlike the per-operation
// WithKeyPrefix (OperationOption), this prefix is stored on the backend and
// does not need to be re-specified by every caller.
//
// When both are used, the final key layout is:
//
//	<backend-prefix><operation-prefix><hash(key)>
//
// Typical use: a Redis ACL namespace (e.g. "ssv2-api:") that must precede every
// key the service writes. Callers can still layer an OperationOption
// WithKeyPrefix on top for sub-namespacing within that namespace.
func WithPrefix[K comparable, V any](prefix string) CacheBackendOption[K, V] {
	return func(cfg cacheBackendCfg[K, V]) cacheBackendCfg[K, V] {
		cfg.keyPrefix = prefix
		return cfg
	}
}

type cacheCfg[K comparable, V any] struct {
	observer CacheObserver[K]
}

type CacheOption[K comparable, V any] func(cfg cacheCfg[K, V]) cacheCfg[K, V]

func WithObserver[K comparable, V any](observer CacheObserver[K]) CacheOption[K, V] {
	return func(cfg cacheCfg[K, V]) cacheCfg[K, V] {
		cfg.observer = observer
		return cfg
	}
}
func setCacheOpts[K comparable, V any](opts ...CacheOption[K, V]) cacheCfg[K, V] {
	cfg := cacheCfg[K, V]{}

	for _, opt := range opts {
		cfg = opt(cfg)
	}

	return cfg
}

// OperationOption configures the behavior of individual cache operations (Get, Set, Delete, etc.).
type OperationOption func(*operationCfg)

type operationCfg struct {
	prefix string
}

// WithKeyPrefix prepends the given prefix to the hashed cache key for this
// operation. Both Redis and in-memory backends hash keys via HashAny; the
// prefix is prepended to that hash.
//
// This is the per-operation counterpart to the cache-constructor WithPrefix
// (CacheBackendOption). Both can be combined: the backend prefix always comes
// first, then the operation prefix, then the hashed key.
func WithKeyPrefix(prefix string) OperationOption {
	return func(cfg *operationCfg) {
		cfg.prefix = prefix
	}
}

func resolveOperationOpts(opts ...OperationOption) operationCfg {
	var cfg operationCfg
	for _, opt := range opts {
		opt(&cfg)
	}
	return cfg
}
