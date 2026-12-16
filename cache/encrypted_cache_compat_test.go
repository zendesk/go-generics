//go:build test
// +build test

package cache_test

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/zendesk/go-generics/cache"
	"github.com/zendesk/go-generics/encryption"
)

// These tests pin behavior released before the keyring envelope was added,
// so that upgrading cannot change it for existing callers.

func methodNames(v any) []string {
	t := reflect.TypeOf(v)
	names := make([]string, 0, t.NumMethod())
	for i := 0; i < t.NumMethod(); i++ {
		names = append(names, t.Method(i).Name)
	}
	sort.Strings(names)
	return names
}

func TestReleasedCacheTypes_MethodSetsAsReleased(t *testing.T) {
	released := []string{"Delete", "Get", "GetOrSet", "Purge", "Set"}
	redisBackend := cache.NewRedisCache[string, []byte](context.Background(), NewMockClient(), time.Minute)
	memoryBackend := cache.NewInMemoryCache[string, []byte](time.Minute)
	encrypted, err := cache.NewEncryptedCacheWithPassword[string, string](memoryBackend, []byte("password"), []byte(salt), encryption.MinIterations)
	if err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]any{
		"RedisCache":     redisBackend,
		"InMemoryCache":  memoryBackend,
		"EncryptedCache": encrypted,
	} {
		if got := methodNames(v); !reflect.DeepEqual(got, released) {
			t.Errorf("%s method set = %v, want %v", name, got, released)
		}
	}
}

type ownStorageKey struct{}

func (ownStorageKey) StorageKey(key string) string { return "own:" + key }

// embedsBackendAndOwnStorageKey compiled against the released library. A
// StorageKey method on InMemoryCache would make b.StorageKey ambiguous and
// break the build of this file.
type embedsBackendAndOwnStorageKey struct {
	*cache.InMemoryCache[string, []byte]
	ownStorageKey
}

func TestEmbeddingReleasedBackend_SelectorStaysUnambiguous(t *testing.T) {
	inner := cache.NewInMemoryCache[string, []byte](time.Minute).(*cache.InMemoryCache[string, []byte])
	b := embedsBackendAndOwnStorageKey{InMemoryCache: inner}
	if got := b.StorageKey("k"); got != "own:k" {
		t.Fatalf("StorageKey = %q", got)
	}
}

type partialValue struct {
	Field string
}

func (p partialValue) GobEncode() ([]byte, error) { return []byte(p.Field), nil }

func (p *partialValue) GobDecode([]byte) error {
	p.Field = "set before failing"
	return errors.New("decode failed")
}

func TestEncryptedCacheGet_DecodeErrorKeepsPartialValue(t *testing.T) {
	backend := cache.NewInMemoryCache[string, []byte](time.Minute)
	c, err := cache.NewEncryptedCacheWithPassword[string, partialValue](backend, []byte("password"), []byte(salt), encryption.MinIterations)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Set("k", partialValue{Field: "x"}); err != nil {
		t.Fatal(err)
	}
	v, found, err := c.Get("k")
	if err == nil || found {
		t.Fatalf("expected a decode error, got found=%v err=%v", found, err)
	}
	if v.Field != "set before failing" {
		t.Fatalf("Get returned %+v with the error; the released behavior returns the partly decoded value", v)
	}
}
