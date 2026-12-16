[//]: # (## Copyright and license)

[//]: # ()
[//]: # (Copyright 2025 Zendesk, Inc.)

[//]: # ()
[//]: # (Licensed under the Apache License, Version 2.0 &#40;the "License"&#41;; you may not use this file except in compliance with the License.)

[//]: # (You may obtain a copy of the License at)

[//]: # ()
[//]: # (http://www.apache.org/licenses/LICENSE-2.0)

[//]: # ()
[//]: # (Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific language governing permissions and limitations under the License.)

[//]: # ()

[![Tests](https://github.com/zendesk/go-generics/actions/workflows/test_release.yml/badge.svg)](https://github.com/zendesk/zendesk/actions/workflows/test.yml)

# go-generics

Generic functions, data structures, and utilities for go programmers, including:

- [Functions](#functions)
- [Rate](#ratelimiter) / [Concurrency Limiters](#concurrency-limiter)
- [Caches](#caching)
- [Data structures](#data-structures)
- [Succinct Serialization](#succinct-serialization)
- [Encryption](#encryption)

Brought to you by the Zendesk Lockbox team. 

Install: 
```
go get -u github.com/zendesk/go-generics`
```

## Functions

The `functions` package contains dozens of generic functions with custom options support to allow fast-mapping with, or without concurrency,
client side rate limiting, automated retries, and more.

Functions **not** prefixed with `Go` will run serially.

Functions prefixed with `Go` will run concurrently, and may be tuned with the additional options:
- `RateLimitOption`: Limits maximum iterations that may be executed over a specified timeframe
  - e.g. `functions.RateLimitOption(10, time.Second)`
- `RetryOption`: Retries a function if it returns an error with linear progressive backoff (backoff duration * retry number)
  - e.g. `functions.RetryOption(3, time.Millisecond * 500)`
- `RandomOrderOption`: The targeted function will randomly order its execution rather than iterating over elements in the provided order
- `DiscardResultIfErrOption`: Mapping functions will discard results when errors are returned
- `ConcurrencyLimitOption`: limits the concurrency of a concurrent mapping function to protect against open file limits, connection limits, etc. To run serially, set concurrency to 1.

### Comparison:
- `EqualIgnoreOrder[T comparable](slices ...[]T) bool`
- `Contains[T comparable](list []T, item T) bool`
- `ContainsAny[T comparable](A []T, B []T) bool`
- `ContainsAll[T comparable](A[]T, B[]T) bool`
- `ContainsDeepEqual[T any](list []T, item T) bool`

```go
   functions.EqualIgnoreOrder([]int{1, 2, 3}, []int{3, 2, 1}) // true
   functions.Contains([]int{1, 2, 3}, 2) // true
   functions.ContainsAny([]int{1, 2, 3}, []int{4, 5, 6}) // false
   functions.ContainsAll([]int{1, 2, 3}, []int{1, 2}) // true
```

### Iterative
- `Each[T any](items []T, fn func(T))`
- `EachMergeErrs[T any](items []T, fn func(T) error) error`
- `GoEach[T any](items []T, fn func(T), opts ...Option)`
- `GoEachWithErrs[T any](items []T, fn func(T) error, opts ...Option) (errs []error)`
- `GoEachMapWithErrs[K comparable, V any](items map[K]V, fn func(K, V) error, opts ...Option) (errs []error)`

```go
  
  // Iterate over slice
  functions.Each([]int{1, 2, 3}, func(i int) {
    fmt.Println(i)
  })
  
  // iterate over slice, merge errors and return as a single error.
  err := functions.EachMergeErrs([]int{1, 2, 3}, func(i int) error {
    if i == 2 {
        return fmt.Errorf("Error encountered")
    }
    return nil
  })

  // Iterate over slice concurrently, with rate limiting
  errs := functions.GoEachWithErrs([]{1,2,3}, func(i int) error {
	  if i%2 == 0 {
		  return fmt.Errorf("Error encountered")
      }
	  return nil
  }, functions.RateLimitOption(1, time.Second))

  // Iterate over map  with rate limiting
  myMap := map[int]string{1: "one", 2: "two", 3: "three"}
  functions.GoEachMapWithErrs(myMap, func(k int, v string) error {
      if k == 2 {
          return fmt.Errorf("Error encountered")
      }
    return nil
  }, functions.RateLimitOption(1, time.Second))

```

### Filters
- `Find[T interface{}](from []T, filter func(T) bool) (item T, wasFound bool)`
- `Filter[T any](from []T, filter func(T) bool) []T`
- `FilterMap[K comparable, V any](from map[K]V, filter func(k K, v V) bool) map[K]V`

```go 
  // Find the first even number and return it
  firstEven, found := functions.Find([]int{1, 2, 3, 4}, func(i int) bool {
    return i%2 == 0 
  }) // 2, true

  // Find all evens and return them
  evens := functions.Filter([]int{1, 2, 3, 4}, func(i int) bool {
      return i%2 == 0 
  }) // [2, 4]    
	
  // Filter all even keys from the map
  evenValues := functions.FilterMap(map[int]string{1: "one", 2: "two", 3: "three", 4: "four"}, func(k int, v string) bool {
    return k%2 == 0
  }) // {2: "two", 4: "four"}
```


### Mapping

#### From X to Slice
- `Map[T any, Y any](from []T, converter func(T) Y) []Y`
- `MapWithErrs[T any, Y any](from []T, converter func(T) (Y, error)) ([]Y, []error)`
- `MapMergeErrs[T any, Y any](from []T, converter func(T) (Y, error)) ([]Y, error)`
- `GoMap[T any, Y any](items []T, converter func(T) Y, opts ...Option) []Y`
- `GoMapWithErrs[T any, Y any](items []T, f func(T) (Y, error), opts ...Option) (results []Y, errs []error)`
- `GoMapToMany[T any, Y any](items []T, converter func(T) []Y, opts ...Option) (results []Y)`
- `GoMapToManyWithErrs[T any, Y any](items []T, converter func(T) ([]Y, error), opts ...Option) (results []Y, errs []error)`
- `MapToSlice[K comparable, V any, Z any](from map[K]V, converter func(k K, v V) Z) []Z`
- `GoMapToSlice[K comparable, V any, Z any](items map[K]V, converter func(K, V) Z, opts ...Option) []Z`
- `GoMapToSliceWithErrs[K comparable, V any, Z any](items map[K]V, converter func(K, V) (Z, error), opts ...Option) (results []Z, errs []error)`

```go 
  // Double each value in the slice
  doubled := functions.Map([]int{1, 2, 3}, func(i int) int {
      return i * 2
  }) // [2, 4, 6]
  
  // Convert slice of IDs to []Foo via API lookup
  // Discard result if error is returned.
  // Rate limit requests to 10 per second
  results, errs := functions.GoMapWithErrs([]string{"id1", "id2", "id3"}, func(id string) (Foo, error) {
      return api.Lookup(i) // returns (Foo, error)
  }, functions.RateLimitOption(10, time.Second), functions.DiscardResultIfErrOption())
  
  // Convert slice to a larger slice where each item returns 1+ items
  results := functions.GoMapToMany([]int{1, 2, 3}, func(i int) []int {
      return []int{i, i+1}
  }) // [1, 2, 2, 3, 3, 4]
  
  // Convert map[int]string to slice []string
  results := functions.GoMapToSlice(map[int]string{1: "one", 2: "two", 3: "three"}, func(k int, v string) string {
      return fmt.Sprintf("%d: %s", k, v)
  }) // ["1: one", "2: two", "3: three"]

```


#### From X to Map
- `ToMap[T any, K comparable, V any](from []T, converter func(T) (K, V)) map[K]V`
- `GoToMap[T any, K comparable, V any](items []T, f func(T) (K, V), opts ...Option) map[K]V`
- `GoToMapWithErrs[T any, K comparable, V any](items []T, f func(T) (K, V, error), opts ...Option) (results map[K]V, errs []error)`

```go 

  // Convert []int to map[int]string
  functions.ToMap([]int{1, 2, 3}, func(i int) (int, string) {
      return i, fmt.Sprintf("string-%d", i)
  }) // {1: "string-1", 2: "string-2", 3: "string-3"}

```

### Reduce
- `Reduce[T any, Y any](from []T, to Y, reducer func(T, Y) Y) Y`

```go 
  // Reduce to sum of []int
  sum := functions.Reduce([]int{1, 2, 3}, 0, func(i int, sum int) int {
      return sum + i
  }) // 6
```

### Other
- `RunWithRetries[T any](fn func(t T) error, item T, numRetries int, backoffInterval time.Duration) error`
- `Min[T cmp.Ordered](values ...T) T`
- `Max[T cmp.Ordered](values ...T) T`
- `Copy[K comparable, V any](items map[K]V) map[K]V`
- `Convert[T any, Y any](from T, converter func(T) Y) Y`

```go 
  // Run something, and retry if you get an error
  functions.RunWithRetries(func() error {
      return api.Call()
  }, 3, time.Millisecond * 500) // Retry 3 times with 500ms progressive backoff


  // Copy a map
  copied := functions.Copy(map[int]string{1: "one", 2: "two", 3: "three"}) // {1: "one", 2: "two", 3: "three"}
```
  
### Slice
  
- `Intersection[T comparable](a, b []T) []T`
- `Dedupe[T comparable](items []T) []T`
- `DedupeByHash[T comparable](items []T, hashFn func(t T) string) []T`
- `Shuffle[T any](items []T) []T`
- `RemoveNils[T any](from []T) []T`
- `Generalize[T any](from []T) []interface{}`
- `Join[T any](items []T, separator string) string`

```go 
    // Return the intersection of two slices
    intersection := functions.Intersection([]int{1, 2, 3}, []int{2, 3, 4}) // [2, 3]

    // Dedupe a comparable slice
    uniques := functions.Dedupe([]int{1, 2, 2, 3, 3, 3}) // [1, 2, 3]

    // Shuffle as lice
    shuffled := functions.Shuffle([]int{1, 2, 3, 4, 5}) // [?, ?, ?, ?, ?]
```

**Advanced Example**
```go
// Execute an API call concurrently, one for each ID in the list, and return the result, or an error.
// Rate-limit requests to 10 per second.
// Limit max concurrent requests to 5
// If a request returns an error, it will be retried up to 3 times, with a 500 millisecond progressive backoff.

fooIds := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10"}

foos, errs := functions.GoMapWithErrs(fooIds, func(id string) (Foo, error) {
    foo, err := fooAPI.GetFoo(id)
        if err != nil {
            return Foo{}, fmt.Errorf("Error encountered, this will trigger a retry: %w", err)
        }
    return foo, err
}, functions.RateLimitOption(10, time.Second), functions.RetryOption(3, time.Millisecond*500), functions.ConcurrencyLimitOption(5))
```

## Data Structures

The `types` package contains some conspicuously missing go data structures, including:
- `Set`
  - `NewSet[T comparable](items ...T) Set[T]`
  - `NewHashSet[T any](items ...T) Set[T]` 
    - ^^ May be used with any data structure, even non-comparable ones
  - `NewHashSetWithHashFn[T](fn HashFn, items ...T)`
    - You may provide your own custom hash function. `func(t T) string`
- `Stack`

```go

  mySet := datastructures.NewSet(1, 2, 3, 4, 5, 5, 5, 5)
  // {1, 2, 3, 4, 5} (order is not guaranteed)

  // Hash set automatically dedupes non-comparable types
  type foo struct {
    Name string
    Age int
  }
  
  foos := []foo{{"James", 30}, {"Bob", 44}, {"James", 30}}   
  myHashSet := datastructures.NewHashSet(foos...)
  // {{"James", 30}, {"Bob", 44}}
	
  // Hash set with custom hash function (only dedupe by name)
  foos := []foo{{"James", 30}, {"Bob", 44}, {"James", 99}}
  myHashSet := datastructures.NewHashSetWithHashFn(func(f foo) string {
      return f.Name
  }, foos...)
  // {{"James", 30}, {"Bob", 44}} OR  {{"James", 99}, {"Bob", 44}}
	
```

#### Iteration

Both `hashSet` and `comparableSet` now support iterating over the elements in the order they were inserted using the `All` method.

```go
// Iterate over hashSet
set := datastructures.NewHashSet(myObjects...)
for i, v := range set.All() {
    fmt.Println(v)
}

// Iterate over comparableSet
set := datastructures.NewComparableSet(myValues...)
for i, v := range set.All() {
    fmt.Println(v)
}
```

### Future plans
- Add an option to enable synchronization of the datastructures to prevent concurrent modification. Right now these datastructures are not thread safe.

## Caching

The `cache` package contains a generic cache implementation that supports dynamic backends, redis, or in-memory. You may also supply your own backend. 
Additionally, a `fail-through` cache may be supplied, for instance, so the in-memory cache can be checked first, with a fail-through to redis on a
cache miss. 

### Features

- Generic implementation that supports all types.
- Time-to-live for items set in the cache may be configured
- Fail-through cache may be configured to configure multiple levels of caching. If the key is missing from the primary, the secondary will be queried
- Supports transparent encryption / decryption wrapper for configuring an encrypted cache in memory and/or redis.

Future goals / features:
- Sized based capacity
- Custom eviction (LRU, LFU, etc)
  - In memory cache uses LRU based eviction when capacity is reached.

### Cache Examples

Example 1: Simple in-memory cache

```go 
// Basic in memory cache example
type Person struct {
	Name string
	Age int
}
ttl := time.Minute
capacity := uint64(4096)
cash := cache.NewInMemoryCache[string, Person](ttl,
    cache.WithCapacity[string, Person](capacity)
)

// Set a value in the cache
cash.Set(userID, Person{Name: "James", Age: 30})

// Get a value from the cache, or if it doesn't exist, look it up from the DB, set it in the cache, and return it
cash.GetOrSet(userID, func() (V, error) { 
	return db.ReadPerson(userID)
})
```

Example 2: In memory cache with redis fail-through

```go
// In Memory cache with Redis Cache fail-through
type Person struct {
    Name string
    Age int
}

ttl := time.Minute
capacity := uint64(4096)


client, _ := NewRedisClient(redisCfg)
failThrough := cache.NewRedisCache[K, Person](context.Background(), client, ttl)

cash := cache.NewInMemoryCache[string, Person](ttl,
    cache.WithCapacity[string, Person](capacity),
    cache.WithFailThroughCache[string, Person](failThrough),
)

// Set a value in the cache (this will also be set in the fail-through cache)
cash.Set(userID, Person{Name: "James", Age: 30})

// Get a value from the cache, or if it doesn't exist, look it up from the DB, set it in the cache, and return it
// This will also be set in the fail-through cache
cash.GetOrSet(userID, func() (V, error) {
    return db.ReadPerson(userID)
})


// Get a value from the cache, if it is found in the fail-through cache, it will be added to the primary cache as it is returned.
user, wasFound, err := cache.Get(userID)
```

Example 3: Cache with Datadog Metric Tracking

```go 
// In Memory Cache with DataDog metric tracking
import (
    "github.com/DataDog/datadog-go/v5/statsd"
)

type cacheObs[K comparable] struct {
    statsd *statsd.Client
	tags []string
}

func (c *cacheObs[K]) Hit(k K) {
	c.statsd.Incr("foo.cache.hit", c.tags, 1)
}

func (c *cacheObs[K]) Miss(k K) {
    c.statsd.Incr("foo.cache.miss", c.tags, 1)
}

func (c *cacheObs[K]) Get(k K) {
	c.statsd.Incr("foo.cache.get", c.tags, 1)
}

func (c *cacheObs[K]) Set(k K) {
    c.statsd.Incr("foo.cache.set", c.tags, 1)
}

func (c *cacheObs[K]) Delete(k K) {
    c.statsd.Incr("foo.cache.delete", c.tags, 1)
}

func (c *cacheObs[K]) Purge() {
	c.statsd.Incr("foo.cache.purge", c.tags, 1)
}

client, err := statsd.New(fmt.Sprintf("%s:%d", statsdHost, statsdPort), statsd.WithNamespace(fmt.Sprintf("%s.", "foo")))
if err != nil {
    return nil, fmt.Errorf("error initialising statsd client: %w", err)
}

cacheObserver := &cacheObs[K string]{statsd: client, tags: []string{"service:foo"}}

ttl := time.Minute
capacity := uint64(4096)
memoryCache := cache.NewInMemoryCache[string, Person](ttl,
    cache.WithCapacity[string, Person](capacity)
)

cash := cache.NewCache[string, Person](memoryCache, cache.WithObserver[string, Person](cacheObserver))

// Set a value in the cache
cash.Set(userID, Person{Name: "James", Age: 30})

```

### Key prefixing

Two options namespace cache keys. Both prepend their prefix to the hashed key;
when both are supplied the final Redis/in-memory key is
`<backend-prefix><operation-prefix><hash(key)>`.

- `cache.WithPrefix[K, V](prefix)` — **CacheBackendOption**. Stored on the
  backend at construction time. Applied automatically to every Get/Set/Delete/
  GetOrSet. Use this when the entire service is confined to a namespace (e.g.
  a Redis ACL pattern like `service-name:*`).
- `cache.WithKeyPrefix(prefix)` — **OperationOption**. Passed per call. Use
  this for sub-namespacing within a single cache (e.g. partitioning by tenant).

```go
// Backend prefix: every key is prepended with "service-name:" so it matches
// an ACL that restricts this user to service-name:* keys.
redisCache := cache.NewRedisCache[string, Person](ctx, client, ttl,
    cache.WithPrefix[string, Person]("service-name:"))

redisCache.Set("user-123", Person{Name: "James"})
// Redis key: service-name:<hash("user-123")>

// Layer a per-operation prefix on top:
redisCache.Set("user-123", Person{Name: "James"}, cache.WithKeyPrefix("tenant-a:"))
// Redis key: service-name:tenant-a:<hash("user-123")>
```

### Encrypted cache

`EncryptedCache` encrypts values before they reach its backend. Which
constructor you use decides whether stored values outlive the process:

| Constructor | Key | Readable after a restart / by other replicas | Values bound to their storage key |
|---|---|---|---|
| `NewEncryptedCache`, `NewEncryptedCacheWithIterations` | random 2048-byte password per instance | no | no |
| `NewEncryptedCacheWithPassword` | password + salt + iterations (PBKDF2) | yes, if every replica uses the same three | no |
| `NewEncryptedCacheWithKey`, `NewEncryptedCacheWithKeyring` | raw 32-byte key(s) | yes | yes |

`NewEncryptedCache` draws a fresh random password every time it is called, so
a value written to Redis by one pod cannot be read by another pod, or by the
same pod after a restart. Use it only for caches that live in one process.
For a shared or persistent backend, use a key from your secret store:

```go
// key is 32 random bytes from your secret store, the same on every replica.
c, err := cache.NewEncryptedCacheWithKey[string, Session](redisCache, key)
```

> **Existing deployment?** Do not swap this in for `NewEncryptedCacheWithPassword`
> on a backend that already holds values. It writes the versioned envelope, which
> the password constructors and releases before v1.3.0 cannot read, and it reads
> their values only when configured to. Migrate as described under
> [Migrating to a keyring](#migrating-to-a-keyring) (pass the options with
> `cache.WithEncryptionOptions`), and roll every reader out before any writer.

The key and keyring constructors write the versioned envelope described under
[Keys, rotation and associated data](#keys-rotation-and-associated-data), and
bind each value to the key it is stored under (for `RedisCache` and
`InMemoryCache` the exact key, backend and operation prefixes included; a
custom backend can report its key by implementing `cache.StorageKeyer`).
Bytes copied from one key to another fail to decrypt with
`encryption.ErrEnvelopeAuthenticationFailed` instead of being returned as the
other key's value. Because the backend prefix is part of the binding,
changing it makes existing values unreadable. To bind to something else, use
the `encryption` package directly with `encryption.EncryptWithAssociatedData`.

Rotate keys with `NewEncryptedCacheWithKeyring`:

```go
c, err := cache.NewEncryptedCacheWithKeyring[string, Session](redisCache, encryption.EnvelopeKeyring{
    Active: 2,                                     // new values are sealed under key 2
    Keys:   map[byte][]byte{1: oldKey, 2: newKey}, // values under key 1 still read
})
```

To start encrypting a cache whose existing values are plaintext JSON, read
them through `encryption.WithPlaintextFallback` until they have expired or
been rewritten:

```go
c, err := cache.NewEncryptedCacheWithKey[string, Session](redisCache, key,
    cache.WithEncryptionOptions[string, Session](encryption.WithPlaintextFallback(
        func(b []byte) (Session, error) {
            var s Session
            return s, json.Unmarshal(b, &s)
        })))
```

## Concurrency

The `concurrency` package provides a generic distributed locking implementation with support for various backends, including: in-memory, or redis. You may also supply your own backend by implementing the `LockBackend` interface.

### Features

- Generic lock interface that supports multiple backends
- Time-to-live (TTL) support for automatic lock expiration
- Lock refresh functionality to extend lock duration
- LockManager for simplified lock operations with retry logic and exponential backoff
- Thread-safe operations
- Context-aware operations for cancellation support

### Lock Backends

- **MemoryLockBackend**: In-memory locking suitable for single-instance applications
- **RedisLockBackend**: Distributed locking using Redis, suitable for multi-instance applications

### Examples

Example 1: Simple in-memory locking

```go
// Create a memory-based lock backend
backend := concurrency.NewMemoryLockBackend()
manager := concurrency.NewLockManager(backend)

ctx := context.Background()
lockKey := "resource-123"
lockTTL := 30 * time.Second

// Acquire a lock manually
lock, acquired, err := manager.Acquire(ctx, lockKey, lockTTL)
if err != nil {
    return fmt.Errorf("failed to acquire lock: %w", err)
}
if !acquired {
    return fmt.Errorf("lock not available")
}
defer lock.Release(ctx)

// Do work while holding the lock
doSomeWork()
```

Example 2: Redis-based distributed locking

```go
import (
    redsyncredis "github.com/go-redsync/redsync/v4/redis"
    "github.com/go-redsync/redsync/v4/redis/goredis/v9"
    goredislib "github.com/redis/go-redis/v9"
    "github.com/zendesk/go-generics/concurrency"
)

// Create Redis client and lock backend
client := goredislib.NewClient(&goredislib.Options{
    Addr: "localhost:6379",
})
pool := goredis.NewPool(client)
backend := concurrency.NewRedisLockBackend([]redsyncredis.Pool{pool})
manager := concurrency.NewLockManager(backend)

// To scope all locks under a key prefix (e.g. when the Redis user's ACL is
// limited to a prefix such as `service-name:*`), pass concurrency.WithPrefix:
//
//   backend := concurrency.NewRedisLockBackend([]redsyncredis.Pool{pool}, concurrency.WithPrefix("service-name:"))

ctx := context.Background()
lockKey := "distributed-resource-456"
lockTTL := 1 * time.Minute

// Execute function with automatic lock management
err := manager.ExecuteWithLock(ctx, lockKey, lockTTL, 5*time.Second, func() error {
    // This function will only execute if the lock is successfully acquired
    // The lock will be automatically released when the function completes
    return processDistributedTask()
})
if err != nil {
    return fmt.Errorf("failed to execute with lock: %w", err)
}
```

Example 3: Lock with refresh

```go
backend := concurrency.NewMemoryLockBackend()
ctx := context.Background()
lockKey := "long-running-task"
lockTTL := 30 * time.Second

lock, err := backend.ObtainLock(ctx, lockKey, lockTTL)
if err != nil {
    return fmt.Errorf("failed to obtain lock: %w", err)
}
defer lock.Release(ctx)

// Periodically refresh the lock for long-running operations
ticker := time.NewTicker(15 * time.Second)
defer ticker.Stop()

done := make(chan bool)
go func() {
    defer close(done)
    // Simulate long-running work
    time.Sleep(2 * time.Minute)
}()

for {
    select {
    case <-done:
        return // Work completed
    case <-ticker.C:
        if err := lock.Refresh(ctx); err != nil {
            return fmt.Errorf("failed to refresh lock: %w", err)
        }
    }
}
```

Example 4: Custom lock backend

```go
// Implement your own lock backend
type CustomLockBackend struct {
    // your implementation
}

func (c *CustomLockBackend) ObtainLock(ctx context.Context, name string, ttl time.Duration) (concurrency.Lock, error) {
    // your lock acquisition logic
}

// Use with LockManager
backend := &CustomLockBackend{}
manager := concurrency.NewLockManager(backend)
```

### Error Handling

The concurrency package provides specific error types for different lock scenarios:

```go
err := manager.ExecuteWithLock(ctx, "busy-resource", time.Second, 100*time.Millisecond, func() error {
    return nil
})

// Handle different error types
switch {
case errors.Is(err, concurrency.ErrorLockNotAcquired):
    // Lock is held by another process
case errors.Is(err, concurrency.ErrorLockNotReleased):
    // Failed to release lock
case errors.Is(err, concurrency.ErrorLockNotRefreshed):
    // Failed to refresh lock
default:
    var timeoutErr concurrency.LockTimeoutError
    if errors.As(err, &timeoutErr) {
        // Timed out waiting for lock
    }
}
```

## RateLimiter

A generic rate-limiter implementation is provided with support for various backends, including: redis, or in-memory. You may also supply your own backend.

### Features
- Supports "burst" via leaky bucket algorithm.
- Supports "clientID" parameter for custom rate-limiting per client
- Adds fail-open or fail-closed configuration for customization of operation in event of backend failure errors (network timeout, etc)
- Supports custom prefixes, so a single backend may serve many limiters, each with custom client sets.

### Examples

Example 1: Rate limit by client, and return if rate has been exceeded
```go
// Creates a new rate limit that will limit each client to 1 request per second with an allowable max burst of 5 req/sec
type myServer struct {
      limiter *ratelimit.RateLimiter
}

func NewMyServer() *myServer {
      backend := ratelimit.NewMemoryRateLimiterBackend(1, time.Second, 5)
      limiter := ratelimit.NewRateLimiter(ratelimit.FailClosed, backend)
      return &myHandler{limiter: limiter}
}

func serveHTTP(w http.ResponseWriter, r *http.Request) {
      clientID := r.Header.Get("X-Client-ID")
      if !limiter.GetRateForClient(clientID) {
          w.WriteHeader(http.StatusTooManyRequests)
          return
      }
	  
	  // Serve request, available rate for client was decremented
}
```

Multiple rate limiters with shared redis backend and different rate limits
```go
    client, _ := NewRedisClient(redisConfig)
	  
    // Both backends connect to the same redis instance
    readBackend = ratelimit.NewRedisRateLimiterBackend(readsPerSecond, time.Second, readBurstCapacity, client)
    writeBackend = ratelimit.NewRedisRateLimiterBackend(writesPerSecond, time.Second, writeBurstCapacity, client)
    
    // if redis is unavailable, rate limiter fails OPEN, all reads will be accepted
	readLimiter, err := ratelimit.NewRateLimiter(ratelimit.FailClosed, readBackend, ratelimit.WithPrefixOption("reads"))
	

	// if redis is unavailable, rate limiter fails CLOSED, and will not allow any writes
    writeLimiter, err := ratelimit.NewRateLimiter(ratelimit.FailOpen, writeBackend, ratelimit.WithPrefixOption("writes"))
		
	// If we want to dynamically adjust throughput for writes, we can
	writeLimiter.SetThroughput(20, time.Second, 50)
    	
	// If we want to block and wait for available rate
	_ = readLimiter.WaitForRateForClient(ctx, clientID)
	doSomething()
	
	// If we want to wait for available rate, but bail if no rate is available after 5 seconds
	hasRate := readLimiter.WaitForRateWithTimeoutForClient(ctx, clientID, time.Second * 5)
	if !hasRate {
        return fmt.Errorf("Rate limit exceeded")
    }
	doSomething()
}
```

Dynamically adjusted rate limiter. Particularly useful when you want to ratchet up or down throughput based on external load calculations.

```go

    // Calculate throughput based on external factors
    throughputProvider := func() (rate int, overTime time.Duration, burstCapacity int) {
        return throughput, rateDuration, burst
    }

	throughputProviderUpdateInterval := time.Second 

    backend = ratelimit.NewRedisRateLimiterBackend(readsPerSecond, time.Second, readBurstCapacity, client)
    limiter, err := ratelimit.NewRateLimiter(ratelimit.FailClosed, backend, WithThroughputProvider(throughputProvider, throughputProviderUpdateInterval))

	....
```


## Concurrency Limiter

Limits max concurrency of the Run() function based on config:

### Features
- Allows providing of onComplete callback function after the provided function completes

```go
// Limit concurrency to 5 concurrent executions. The provided Run() function will be executed in a goroutine.

limiter := concurrency.NewConcurrencyLimiter(5)

for i := 0; i < 20; i++ {
      limiter.Run(func() {
        fmt.Printf("Run #: %d \n", i)
        time.Sleep(time.Second)
    })
}

// With on-complete callback

for i := 0; i < 20; i++ {
    limiter.Run(func() {
        fmt.Printf("Run #: %d executing \n", i)
        time.Sleep(time.Second)
    }, concurrency.WithOnCompleteCallback(func() {
        fmt.Printf("Callback executed for: %d \n", i)
    }))
}

// Wait for callbacks before existing (example, use WaitGroup or channel to signify completion)
time.Sleep(time.Second * 5)


```

## Succinct Serialization

Simplifies serializing / deserialization of data from various formats. Also allows dynamic type discovery and conversion for 
dynamic use cases.

### Future plans:
- Allow the client to provide custom serializer / deserialization functions via an option.

### Examples
```go
// Deserialize a JSON string into a struct
type Person struct {
    Name string `json: "name"`
    Age int     `json: "age"`
}

// From JSON to Person
input := "{\"name\": \"James\", \"age\": 30}"
person, err := serialize.NewSerializer[Person]().FromJsonString(input).ToT()

// From Person to JSON
json, err := serialize.NewSerializer[Person]().FromT(person).ToJsonString()

// From JSON to []*Person
input = "[{\"name\": \"James\", \"age\": 30}, {\"name\": \"Bob\", \"age\": 44}]"
people, err := serialize.NewSerializer[[]*Person]().FromJsonString(input).ToT()

// From Person to []byte
bytes, err := serialize.NewSerializer[any]().FromT(person).ToBytes()

// From Person to B64String
bytes, err := serialize.NewSerializer[any]().FromT(person).ToB64String()

```

In some instances the same code may need to dynamically serialize or deserialize data from or to a variable type, in these instances, you may use FromDynamicType and ToDynamicType.
If one of these methods is called, reflection or generics may be used to dynamically determine the source or target type.
```go
// Dynamic type example
type Animal struct {
    Type string `json: "type"`
    Age int     `json: "age"`
}

person := Person{Name: "James", Age: 30}

// From any to JSON
jsonStr, err := NewSerializer[any]().FromDynamicType(person).ToJsonString()

//  To dynamic type
var typ T // Animal
input := "{\"type\": \"Gorilla\", \"age\": 2}" // JSON String

// FromDynamicType: detected the input was of type JSON String,
// ToDynamicType:   serialize.Reflect indicates that we should use reflection to determine the type of "typ" and deserialize input into that type
// In this instance, if typ is a struct, `T` will be used to deserialize the input into a struct, if the `typ` is a []byte or string, 
// then normal deserialization will be used to marshal the input into that type
gorilla, err := NewSerializer[T]().FromDynamicType(input).ToDynamicType(serialize.Reflect, typ)
```

## Encryption

### Features 
- Encrypt / decrypt generic types using AES-256-GCM (stdlib `crypto/aes` and
  `cipher.NewGCM`), with a fresh random nonce for every value.
- Raw 32-byte keys (`NewWithKey`), or keys derived from a password with PBKDF2
  (`NewWithPassword`).
- Key rotation with a keyring: values carry a key ID, open under any listed
  key, and new values are sealed under the active one.
- Associated data: bind a ciphertext to its context (for example its storage
  key) so that bytes moved elsewhere fail to decrypt.
- Opt-in migration paths for values written by older releases or stored
  unencrypted.

### Future enhancements
- Support for supplying your own custom encryption backend.

### Choosing a constructor

| Constructor | Key | Survives restarts / shared across replicas | Format |
|---|---|---|---|
| `New` | random 2048-byte password per instance | **no** | unversioned |
| `NewWithPassword` | password + salt + iterations (PBKDF2) | yes, if all three match everywhere | unversioned |
| `NewWithKey` | one raw 32-byte key | yes | versioned envelope |
| `NewWithKeyring` | raw 32-byte keys by key ID | yes | versioned envelope |

`New` draws a random password when it is called and never exposes it, so its
ciphertext can only be decrypted by the same instance: not after a restart,
and not by another replica. Use it only for data that lives no longer than the
process. For anything persisted or shared, use `NewWithKey` / `NewWithKeyring`
with a key from your secret store, or `NewWithPassword` when the secret is a
password. PBKDF2 adds nothing to a key that is already 32 random bytes, and
skipping it leaves no salt or iteration count to keep identical on every
replica.

### Example

Encrypt with a raw key. For new data that is persisted or shared between processes, use this approach.
```go
    type Foo struct {
        Name string
        Age int
    }

    // key is 32 random bytes (encryption.AES256KeyLength), e.g. from your secret store.
    ed, err := encryption.NewWithKey[Foo](key)
    if err != nil {
        return err
    }

    encryptedBytes, err := ed.Encrypt(foo)
    if err != nil {
        return err
    }

    decrypted, err := ed.Decrypt(encryptedBytes)
    if err != nil {
        return err
    }
```

> **Existing deployment?** `NewWithKey` is not a drop-in replacement for
> `NewWithPassword` on data you already store. It writes the versioned envelope,
> which `New`, `NewWithPassword` and releases before v1.3.0 cannot read, and it
> reads data they wrote only with `DerivePasswordKey` + `WithUnversionedKeyID`. Follow
> [Migrating to a keyring](#migrating-to-a-keyring) and roll every reader out
> before any writer.

Encrypt with your own password. The same password, salt and iteration count are needed to decrypt.
```go
    ed, err := encryption.NewWithPassword[Foo]([]byte("password"), salt, encryption.MinIterations)
```

Encrypt with an auto-generated secure password.
```go
    // A random password is generated per instance: do not use this constructor if you intend to
    // persist the encrypted data or read it from another process.
    ed, err := encryption.New[Foo](salt, encryption.MinIterations)
    if err != nil {
        return err
    }

    encryptedBytes, err := ed.Encrypt(foo)
    if err != nil {
        return err
    }

    decryptedFoo, err := ed.Decrypt(encryptedBytes)
    if err != nil {
        return err
    }
```

### Keys, rotation and associated data

`NewWithKey` and `NewWithKeyring` write a versioned envelope:

```
0x00 'G' version(1) keyID(1) | nonce(12) | AES-256-GCM ciphertext+tag
```

The 4-byte header and the caller's associated data are the GCM additional
data, so the version and key ID cannot be changed, and the value cannot be
presented under other associated data, without failing authentication.
`NewWithKey(key)` is a keyring holding `key` as the active key under key
ID 1.

```go
ed, err := encryption.NewWithKeyring[Token](encryption.EnvelopeKeyring{
    Active: 2,
    Keys:   map[byte][]byte{1: oldKey, 2: newKey},
})

// Bind the ciphertext to where it is stored.
sealed, err := encryption.EncryptWithAssociatedData(ed, token, []byte(storageKey))
token, err = encryption.DecryptWithAssociatedData(ed, sealed, []byte(storageKey))
```

Refusals are distinct errors: `ErrEnvelopeAuthenticationFailed` (tampered, wrong key
material, or other associated data, such as a value moved to another key),
`ErrUnknownEnvelopeKeyID` (the key is not in the keyring), `ErrUnsupportedEnvelopeVersion`,
`ErrMalformedEnvelope` (not an envelope) and `ErrCiphertextTooShort`.

To rotate keys, change the keyring in steps and roll each out to every
reader before the next:

1. Add the new key, keeping the old one active.
2. Make the new key active. New values are sealed under it; old values still open.
3. Remove the old key once every value sealed under it has expired or been rewritten.

A keyring with `Active: 0` is open-only: it decrypts but `Encrypt` returns
`ErrNoActiveEnvelopeKey`. Roll one out first when readers must know a key before any
process writes with it.

The unversioned format written by `New` and `NewWithPassword` has no version
marker, so it cannot carry associated data: `encryption.EncryptWithAssociatedData`
and `encryption.DecryptWithAssociatedData` with non-empty associated data return
`ErrAssociatedDataUnsupported` there. They are package functions rather than
methods so that the method set of `EncryptorDecryptor` stays as released.

#### Migrating to a keyring

From `NewWithPassword`: derive the existing key with `DerivePasswordKey`, list it
under its own key ID, and pass `WithUnversionedKeyID` so existing values keep
reading while new values are sealed in the envelope. Add
`WithLegacyDecryptNonce` to also read the pre-#18 fixed-nonce format.
Unversioned values carry no associated data, so they are not bound until
rewritten; drop the option once none remain.

```go
oldKey, err := encryption.DerivePasswordKey(password, salt, iterations)
ed, err := encryption.NewWithKeyring[Foo](
    encryption.EnvelopeKeyring{Active: 2, Keys: map[byte][]byte{1: oldKey, 2: newKey}},
    encryption.WithUnversionedKeyID(1),
)
```

From plaintext: `WithPlaintextFallback(decode)` reads a value that was never
encrypted by passing it to `decode`, instead of failing. A value is plaintext
only if its first byte is not `0x00` (every envelope starts with `0x00`; JSON
and text never do), and a value that starts with `0x00` but is not a valid
envelope is an error, never plaintext. `encryption.IsVersionedEnvelope` tells which
values still need sealing. It cannot be combined with `WithUnversionedKeyID`,
whose values start with random bytes. Remove the option after the migration
so that plaintext is refused.

### Validation and legacy parameters

`New`, `NewWithPassword`, and `NewWithPasswordNonce` reject salts shorter than
`MinSaltLength` (16 bytes) and iteration counts below `MinIterations` (100 000).
New deployments should always meet these minimums.

Existing production systems that persisted data using a shorter salt or a lower
iteration count cannot change those parameters without a coordinated data
re-encryption. For those cases, pass `WithAllowLegacyParameters()` to bypass the
validation at construction time:

```go
ed, err := encryption.NewWithPassword[Foo](
    []byte("password"),
    legacySalt,         // e.g. a 10-byte salt persisted before MinSaltLength existed
    legacyIterations,   // e.g. 4096, below the current MinIterations
    encryption.WithAllowLegacyParameters(),
)
```

When constructing an `EncryptedCache`, forward the option via
`cache.WithEncryptionOptions`:

```go
c, err := cache.NewEncryptedCacheWithPassword[string, string](
    backend,
    []byte("password"),
    legacySalt,
    legacyIterations,
    cache.WithEncryptionOptions[string, string](encryption.WithAllowLegacyParameters()),
)
```

Do not use this option for new data. It exists only to keep already-persisted
ciphertext readable while callers plan a migration to compliant parameters.

### Reading data written by pre-2026-03 releases (`WithLegacyNonce`)

Prior to the AES-GCM nonce-reuse fix, the encryptor stored a single nonce on the
struct and produced ciphertext without a nonce prefix: `[ciphertext|tag]`. The
current version generates a fresh nonce for every call and prepends it:
`[nonce|ciphertext|tag]`. These two wire formats are incompatible — a default
current `Decrypt` will treat the first 12 bytes of legacy ciphertext as a nonce
and fail authentication.

For callers that must read rows written by the old format, pass
`encryption.WithLegacyNonce(nonce)` with the exact 12-byte nonce the data was
originally encrypted with:

```go
ed, err := encryption.NewWithPassword[Foo](
    password,
    legacySalt,
    legacyIterations,
    encryption.WithAllowLegacyParameters(), // if salt/iterations are also legacy
    encryption.WithLegacyNonce(legacyNonce),
)
```

**Not recommended.** `WithLegacyNonce` fixes the AES-GCM nonce for every call,
which reintroduces the exact vulnerability #18 fixed: reusing a nonce under the
same key catastrophically breaks both confidentiality and authenticity. Treat a
legacy-nonce encryptor as read-only whenever possible — decrypt old rows,
re-encrypt them with a default (per-call random nonce) encryptor, and retire
the legacy option. Only continue to *write* with `WithLegacyNonce` when a
migration cannot be scheduled, and keep such writes tightly scoped.

`WithLegacyNonce` is *technically* forwardable through `cache.WithEncryptionOptions`,
but don't do that: encrypted caches are ephemeral and should invalidate and
re-encrypt rather than permanently adopt a fixed-nonce encryptor.

