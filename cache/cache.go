package cache

type Cache[K comparable, V any] interface {
	Get(key K, opts ...OperationOption) (v V, wasFound bool, err error)
	Delete(key K, opts ...OperationOption) error
	Set(key K, value V, opts ...OperationOption) error
	Purge() error
	// Get the value from cache for key K, or setItsValue and return it via func orSet
	GetOrSet(key K, orSet func() (V, error), opts ...OperationOption) (val V, wasFoundInCache bool, err error)
}

// CacheBackendAdapter manges reading/writing/deleting to and from a cache backend. E.G. Memory backend, Redis Backend, etc.
type CacheBackendAdapter[K comparable, V any] interface {
	Get(key K, opts ...OperationOption) (value V, wasFound bool, err error)
	Set(key K, value V, opts ...OperationOption) error
	Delete(key K, opts ...OperationOption) error
	Purge() error // Purges the cache
	// Get the value from cache for key K, or setItsValue and return it via func orSet
	GetOrSet(key K, orSet func() (V, error), opts ...OperationOption) (val V, wasFoundInCache bool, err error)
}

// StorageKeyer may be implemented by a custom backend to report the key a
// value is stored under. An EncryptedCache built with a raw key or keyring
// binds each ciphertext to that key. RedisCache and InMemoryCache do not need
// it: their storage keys (backend prefix included) are resolved internally.
// A backend that implements neither is bound to
// <operation-prefix><hash(key)>. A backend that already has a StorageKey
// method with this signature is called by the keyring constructors only.
type StorageKeyer[K comparable] interface {
	// StorageKey returns the key the backend stores key under for an operation
	// given opts.
	StorageKey(key K, opts ...OperationOption) string
}

type CacheSetError struct {
	Message string
}

func (cse CacheSetError) Error() string {
	return cse.Message
}

// CacheObserver may be provided to track changes within the cache. These may be be used to push metrics, initiate cache purges, invalidations, etc.
type CacheObserver[K comparable] interface {
	Hit(k K)
	Miss(k K)
	Get(k K)
	Set(k K)
	Delete(k K)
	Purge()
}

func NewCache[K comparable, V any](backend CacheBackendAdapter[K, V], opts ...CacheOption[K, V]) Cache[K, V] {
	cfg := setCacheOpts(opts...)

	cash := &cache[K, V]{
		cfg:     cfg,
		backend: backend,
	}

	if cfg.observer != nil {
		cash.observer = cfg.observer
	}

	return cash
}

type cache[K comparable, V any] struct {
	observer CacheObserver[K]
	backend  CacheBackendAdapter[K, V]
	cfg      cacheCfg[K, V]
}

func (c *cache[K, V]) Get(key K, opts ...OperationOption) (V, bool, error) {

	val, fromCache, err := c.backend.Get(key, opts...)
	if c.observer != nil {
		c.observer.Get(key)
		if fromCache {
			c.observer.Hit(key)
		} else {
			c.observer.Miss(key)
		}
	}

	return val, fromCache, err
}

func (c *cache[K, V]) Set(key K, val V, opts ...OperationOption) error {
	if c.observer != nil {
		c.observer.Set(key)
	}

	return c.backend.Set(key, val, opts...)
}

func (c *cache[K, V]) Delete(key K, opts ...OperationOption) error {
	if c.observer != nil {
		c.observer.Delete(key)
	}

	return c.backend.Delete(key, opts...)
}

func (c *cache[K, V]) Purge() error {
	if c.observer != nil {
		c.observer.Purge()
	}

	return c.backend.Purge()
}

func (c *cache[K, V]) GetOrSet(key K, orSet func() (V, error), opts ...OperationOption) (val V, wasFoundInCache bool, err error) {
	v, fromCache, err := c.backend.GetOrSet(key, orSet, opts...)

	if c.observer != nil {
		c.observer.Get(key)
		if fromCache {
			c.observer.Hit(key)
		} else {
			c.observer.Miss(key)
			c.observer.Set(key)
		}
	}

	return v, fromCache, err
}
