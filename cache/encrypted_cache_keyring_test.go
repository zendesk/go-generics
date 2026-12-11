//go:build test
// +build test

package cache_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/zendesk/go-generics/cache"
	"github.com/zendesk/go-generics/encryption"
	"github.com/zendesk/go-generics/internal/test"
)

var (
	cacheKey1 = bytes.Repeat([]byte{0x11}, encryption.KeyLength)
	cacheKey2 = bytes.Repeat([]byte{0x22}, encryption.KeyLength)
)

// plainBackend hides StorageKey, standing in for a custom backend that does
// not implement StorageKeyer.
type plainBackend struct {
	cache.CacheBackendAdapter[string, []byte]
}

func TestEncryptedCacheWithKey_SetGetAcrossInstances(t *testing.T) {
	backend := cache.NewInMemoryCache[string, []byte](10 * time.Second)

	writer, err := cache.NewEncryptedCacheWithKey[string, string](backend, cacheKey1)
	test.CheckErr(err, "Unexpected err", t)
	test.CheckErr(writer.Set("key", "value"), "Unexpected err on Set", t)

	raw, _, err := backend.Get("key")
	test.CheckErr(err, "Unexpected err", t)
	test.CheckOk(encryption.IsEnvelope(raw), "stored value is not an envelope", t)

	// A second instance (another replica, or after a restart) given the same
	// key reads the value.
	reader, err := cache.NewEncryptedCacheWithKey[string, string](backend, bytes.Clone(cacheKey1))
	test.CheckErr(err, "Unexpected err", t)
	value, found, err := reader.Get("key")
	test.CheckErr(err, "Unexpected err on Get", t)
	test.CheckOk(found, "value not found", t)
	test.CheckEqual(value, "value", "value", t)

	value, found, err = reader.GetOrSet("other", func() (string, error) { return "computed", nil })
	test.CheckErr(err, "Unexpected err on GetOrSet", t)
	test.CheckNotOk(found, "GetOrSet reported a hit for a new key", t)
	test.CheckEqual(value, "value", "computed", t)
	value, found, err = writer.Get("other")
	test.CheckErr(err, "Unexpected err on Get", t)
	test.CheckOk(found, "GetOrSet value not found", t)
	test.CheckEqual(value, "value", "computed", t)
}

func TestEncryptedCacheWithKey_RefusesMovedCiphertext(t *testing.T) {
	backend := cache.NewInMemoryCache[string, []byte](10*time.Second, cache.WithPrefix[string, []byte]("ns:"))
	c, err := cache.NewEncryptedCacheWithKey[string, string](backend, cacheKey1)
	test.CheckErr(err, "Unexpected err", t)

	test.CheckErr(c.Set("alice", "alice's token"), "Unexpected err on Set", t)
	raw, _, err := backend.Get("alice")
	test.CheckErr(err, "Unexpected err", t)

	// Someone with write access to the backend copies alice's bytes under bob.
	test.CheckErr(backend.Set("bob", raw), "Unexpected err", t)
	_, found, err := c.Get("bob")
	if !errors.Is(err, encryption.ErrAuthenticationFailed) {
		t.Fatalf("moved ciphertext: got %v, want ErrAuthenticationFailed", err)
	}
	test.CheckNotOk(found, "moved ciphertext reported as found", t)

	// The same key under another operation prefix is another storage key.
	test.CheckErr(backend.Set("alice", raw, cache.WithKeyPrefix("tenant2:")), "Unexpected err", t)
	if _, _, err := c.Get("alice", cache.WithKeyPrefix("tenant2:")); !errors.Is(err, encryption.ErrAuthenticationFailed) {
		t.Fatalf("moved across operation prefix: got %v, want ErrAuthenticationFailed", err)
	}

	// A backend with another prefix stores under another key, so the binding
	// covers the backend prefix too.
	otherNS := cache.NewInMemoryCache[string, []byte](10*time.Second, cache.WithPrefix[string, []byte]("other:"))
	test.CheckErr(otherNS.Set("alice", raw), "Unexpected err", t)
	c2, err := cache.NewEncryptedCacheWithKey[string, string](otherNS, cacheKey1)
	test.CheckErr(err, "Unexpected err", t)
	if _, _, err := c2.Get("alice"); !errors.Is(err, encryption.ErrAuthenticationFailed) {
		t.Fatalf("moved across backend prefix: got %v, want ErrAuthenticationFailed", err)
	}

	// The original still reads.
	value, found, err := c.Get("alice")
	test.CheckErr(err, "Unexpected err on Get", t)
	test.CheckOk(found, "original not found", t)
	test.CheckEqual(value, "value", "alice's token", t)
}

func TestEncryptedCacheWithKey_RedisBackendBindsRedisKey(t *testing.T) {
	client := NewMockClient()
	backend := cache.NewRedisCache[string, []byte](context.Background(), client, time.Minute, cache.WithPrefix[string, []byte]("svc:"))

	keyer, ok := backend.(cache.StorageKeyer[string])
	test.CheckOk(ok, "RedisCache does not implement StorageKeyer", t)
	test.CheckEqual(keyer.StorageKey("k", cache.WithKeyPrefix("op:")), "storage key", "svc:op:"+cache.HashAny("k"), t)

	c, err := cache.NewEncryptedCacheWithKey[string, string](backend, cacheKey1)
	test.CheckErr(err, "Unexpected err", t)
	test.CheckErr(c.Set("alice", "token"), "Unexpected err on Set", t)
	test.CheckEqual(client.setKey, "redis key", "svc:"+cache.HashAny("alice"), t)

	value, _, err := c.Get("alice")
	test.CheckErr(err, "Unexpected err on Get", t)
	test.CheckEqual(value, "value", "token", t)

	// The mock returns the last value set whatever key is read, which is a
	// value moved from alice to bob.
	if _, _, err := c.Get("bob"); !errors.Is(err, encryption.ErrAuthenticationFailed) {
		t.Fatalf("moved ciphertext: got %v, want ErrAuthenticationFailed", err)
	}
}

func TestEncryptedCacheWithKey_BackendWithoutStorageKeyer(t *testing.T) {
	inner := cache.NewInMemoryCache[string, []byte](10 * time.Second)
	backend := plainBackend{inner}
	if _, ok := any(backend).(cache.StorageKeyer[string]); ok {
		t.Fatal("plainBackend must not implement StorageKeyer")
	}

	c, err := cache.NewEncryptedCacheWithKey[string, string](backend, cacheKey1)
	test.CheckErr(err, "Unexpected err", t)
	test.CheckErr(c.Set("alice", "token"), "Unexpected err on Set", t)
	value, _, err := c.Get("alice")
	test.CheckErr(err, "Unexpected err on Get", t)
	test.CheckEqual(value, "value", "token", t)

	raw, _, err := inner.Get("alice")
	test.CheckErr(err, "Unexpected err", t)
	test.CheckErr(inner.Set("bob", raw), "Unexpected err", t)
	if _, _, err := c.Get("bob"); !errors.Is(err, encryption.ErrAuthenticationFailed) {
		t.Fatalf("moved ciphertext: got %v, want ErrAuthenticationFailed", err)
	}
}

func TestEncryptedCacheWithKeyring_Rotation(t *testing.T) {
	backend := cache.NewInMemoryCache[string, []byte](10 * time.Second)
	keyring := func(active byte, ids ...byte) encryption.Keyring {
		keys := map[byte][]byte{}
		for _, id := range ids {
			keys[id] = map[byte][]byte{1: cacheKey1, 2: cacheKey2}[id]
		}
		return encryption.Keyring{Active: active, Keys: keys}
	}

	before, err := cache.NewEncryptedCacheWithKeyring[string, string](backend, keyring(1, 1))
	test.CheckErr(err, "Unexpected err", t)
	test.CheckErr(before.Set("old", "old value"), "Unexpected err on Set", t)

	// An open-only keyring listing both keys reads values sealed under key 1
	// and refuses to write.
	openOnly, err := cache.NewEncryptedCacheWithKeyring[string, string](backend, keyring(0, 1, 2))
	test.CheckErr(err, "Unexpected err", t)
	value, _, err := openOnly.Get("old")
	test.CheckErr(err, "Unexpected err on Get", t)
	test.CheckEqual(value, "value", "old value", t)
	if err := openOnly.Set("x", "y"); !errors.Is(err, encryption.ErrNoActiveKey) {
		t.Fatalf("open-only Set: got %v, want ErrNoActiveKey", err)
	}

	rotated, err := cache.NewEncryptedCacheWithKeyring[string, string](backend, keyring(2, 1, 2))
	test.CheckErr(err, "Unexpected err", t)
	test.CheckErr(rotated.Set("new", "new value"), "Unexpected err on Set", t)
	raw, _, err := backend.Get("new")
	test.CheckErr(err, "Unexpected err", t)
	test.CheckEqual(raw[3], "key id", byte(2), t)
	for k, want := range map[string]string{"old": "old value", "new": "new value"} {
		value, _, err := rotated.Get(k)
		test.CheckErr(err, "Unexpected err on Get", t)
		test.CheckEqual(value, "value", want, t)
	}

	retired, err := cache.NewEncryptedCacheWithKeyring[string, string](backend, keyring(2, 2))
	test.CheckErr(err, "Unexpected err", t)
	if _, _, err := retired.Get("old"); !errors.Is(err, encryption.ErrUnknownKeyID) {
		t.Fatalf("value under removed key: got %v, want ErrUnknownKeyID", err)
	}
}

func TestEncryptedCacheWithKey_WithAssociatedDataFunc(t *testing.T) {
	backend := cache.NewInMemoryCache[string, []byte](10*time.Second, cache.WithPrefix[string, []byte]("v1:"))
	bindWithoutBackendPrefix := cache.WithAssociatedDataFunc[string, string](func(storageKey string) []byte {
		return []byte("app|" + storageKey[len("v1:"):])
	})
	c, err := cache.NewEncryptedCacheWithKey[string, string](backend, cacheKey1, bindWithoutBackendPrefix)
	test.CheckErr(err, "Unexpected err", t)
	test.CheckErr(c.Set("alice", "token"), "Unexpected err on Set", t)
	value, _, err := c.Get("alice")
	test.CheckErr(err, "Unexpected err on Get", t)
	test.CheckEqual(value, "value", "token", t)

	raw, _, err := backend.Get("alice")
	test.CheckErr(err, "Unexpected err", t)
	test.CheckErr(backend.Set("bob", raw), "Unexpected err", t)
	if _, _, err := c.Get("bob"); !errors.Is(err, encryption.ErrAuthenticationFailed) {
		t.Fatalf("moved ciphertext: got %v, want ErrAuthenticationFailed", err)
	}

	// The default binding (the full storage key) does not open a value bound
	// by the custom function.
	defaultBinding, err := cache.NewEncryptedCacheWithKey[string, string](backend, cacheKey1)
	test.CheckErr(err, "Unexpected err", t)
	if _, _, err := defaultBinding.Get("alice"); !errors.Is(err, encryption.ErrAuthenticationFailed) {
		t.Fatalf("default binding: got %v, want ErrAuthenticationFailed", err)
	}

	// Unversioned-format constructors cannot bind and refuse the option.
	_, err = cache.NewEncryptedCacheWithPassword[string, string](backend, []byte("password"), []byte(salt), encryption.MinIterations, bindWithoutBackendPrefix)
	if !errors.Is(err, encryption.ErrAssociatedDataUnsupported) {
		t.Fatalf("NewEncryptedCacheWithPassword: got %v, want ErrAssociatedDataUnsupported", err)
	}
	_, err = cache.NewEncryptedCache[string, string](backend, []byte(salt), encryption.MinIterations, bindWithoutBackendPrefix)
	if !errors.Is(err, encryption.ErrAssociatedDataUnsupported) {
		t.Fatalf("NewEncryptedCache: got %v, want ErrAssociatedDataUnsupported", err)
	}
}

func TestEncryptedCacheWithKey_PlaintextFallback(t *testing.T) {
	type session struct {
		User string `json:"user"`
	}
	backend := cache.NewInMemoryCache[string, []byte](10 * time.Second)
	legacy, _ := json.Marshal(session{User: "alice"})
	test.CheckErr(backend.Set("legacy", legacy), "Unexpected err", t)

	decode := func(b []byte) (session, error) {
		var s session
		return s, json.Unmarshal(b, &s)
	}
	migrating, err := cache.NewEncryptedCacheWithKey[string, session](backend, cacheKey1,
		cache.WithEncryptionOptions[string, session](encryption.WithPlaintextFallback(decode)))
	test.CheckErr(err, "Unexpected err", t)

	value, found, err := migrating.Get("legacy")
	test.CheckErr(err, "Unexpected err reading legacy plaintext", t)
	test.CheckOk(found, "legacy value not found", t)
	test.CheckEqual(value, "value", session{User: "alice"}, t)

	test.CheckErr(migrating.Set("legacy", value), "Unexpected err on Set", t)
	raw, _, err := backend.Get("legacy")
	test.CheckErr(err, "Unexpected err", t)
	test.CheckOk(encryption.IsEnvelope(raw), "rewritten value is not sealed", t)

	// Without the option, plaintext is an error, not a miss.
	test.CheckErr(backend.Set("legacy2", legacy), "Unexpected err", t)
	strict, err := cache.NewEncryptedCacheWithKey[string, session](backend, cacheKey1)
	test.CheckErr(err, "Unexpected err", t)
	if _, _, err := strict.Get("legacy2"); !errors.Is(err, encryption.ErrMalformedCiphertext) {
		t.Fatalf("strict: got %v, want ErrMalformedCiphertext", err)
	}
}

func TestEncryptedCacheWithKey_RejectsBadKey(t *testing.T) {
	backend := cache.NewInMemoryCache[string, []byte](10 * time.Second)
	if _, err := cache.NewEncryptedCacheWithKey[string, string](backend, cacheKey1[:16]); !errors.Is(err, encryption.ErrInvalidKey) {
		t.Fatalf("got %v, want ErrInvalidKey", err)
	}
	if _, err := cache.NewEncryptedCacheWithKeyring[string, string](backend, encryption.Keyring{}); !errors.Is(err, encryption.ErrInvalidKeyring) {
		t.Fatalf("got %v, want ErrInvalidKeyring", err)
	}
}
