//go:build test
// +build test

package cache_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/zendesk/go-generics/cache"
	"github.com/zendesk/go-generics/encryption"
)

// TestReleasedTypes_FormatHashAndSizeAsReleased pins, for every exported
// struct type in cache and encryption that existed in v1.2.5, the fmt
// representation, the cache.HashAny digest and the size of its zero value and
// of a pointer to it, as v1.2.5 produced them (generated from a v1.2.5 build).
//
// cache.HashAny hashes fmt's %v, so a client that uses such a value as a
// cache key stores and finds entries by this digest. Adding a field to one of
// these types (or to a struct they embed, such as the backend config) would
// change the digest and make such entries silently unreachable after an
// upgrade or rollback.
func TestReleasedTypes_FormatHashAndSizeAsReleased(t *testing.T) {
	cases := []struct {
		name   string
		value  any
		size   uintptr
		v      string
		plusV  string
		sharpV string
		hash   string
	}{
		{
			name:   `EncryptorDecryptor[string]`,
			value:  encryption.EncryptorDecryptor[string]{},
			size:   64,
			v:      `{<nil> [] []}`,
			plusV:  `{aesgcm:<nil> legacyNonce:[] legacyDecryptNonce:[]}`,
			sharpV: `encryption.EncryptorDecryptor[string]{aesgcm:cipher.AEAD(nil), legacyNonce:[]uint8(nil), legacyDecryptNonce:[]uint8(nil)}`,
			hash:   `549399ba75d7235e4302b6afe705b4eae18bbc4a5282e6acc80f45346fdb7a74`,
		},
		{
			name:   `*EncryptorDecryptor[string]`,
			value:  &encryption.EncryptorDecryptor[string]{},
			size:   64,
			v:      `&{<nil> [] []}`,
			plusV:  `&{aesgcm:<nil> legacyNonce:[] legacyDecryptNonce:[]}`,
			sharpV: `&encryption.EncryptorDecryptor[string]{aesgcm:cipher.AEAD(nil), legacyNonce:[]uint8(nil), legacyDecryptNonce:[]uint8(nil)}`,
			hash:   `7932b006bc7399831b61ebdf1e175da821e5db9fc13af8664073646cb37e037c`,
		},
		{
			name:   `EncryptedCache[string,string]`,
			value:  cache.EncryptedCache[string, string]{},
			size:   112,
			v:      `{<nil> <nil> {<nil> <nil> 0 false [] }}`,
			plusV:  `{ed:<nil> backend:<nil> cfg:{failThroughCache:<nil> observer:<nil> capacity:0 ignoreCacheSetErrors:false encryptionOpts:[] keyPrefix:}}`,
			sharpV: `cache.EncryptedCache[string,string]{ed:(*encryption.EncryptorDecryptor[string])(nil), backend:cache.CacheBackendAdapter[string,[]uint8](nil), cfg:cache.cacheBackendCfg[string,string]{failThroughCache:cache.CacheBackendAdapter[string,string](nil), observer:cache.CacheObserver[string](nil), capacity:0x0, ignoreCacheSetErrors:false, encryptionOpts:[]encryption.Option(nil), keyPrefix:""}}`,
			hash:   `60a1d37bfeff3e39777b0d599394f512bf5da498de7db9363d3c1f02bd0be99e`,
		},
		{
			name:   `*EncryptedCache[string,string]`,
			value:  &cache.EncryptedCache[string, string]{},
			size:   112,
			v:      `&{<nil> <nil> {<nil> <nil> 0 false [] }}`,
			plusV:  `&{ed:<nil> backend:<nil> cfg:{failThroughCache:<nil> observer:<nil> capacity:0 ignoreCacheSetErrors:false encryptionOpts:[] keyPrefix:}}`,
			sharpV: `&cache.EncryptedCache[string,string]{ed:(*encryption.EncryptorDecryptor[string])(nil), backend:cache.CacheBackendAdapter[string,[]uint8](nil), cfg:cache.cacheBackendCfg[string,string]{failThroughCache:cache.CacheBackendAdapter[string,string](nil), observer:cache.CacheObserver[string](nil), capacity:0x0, ignoreCacheSetErrors:false, encryptionOpts:[]encryption.Option(nil), keyPrefix:""}}`,
			hash:   `c73d9932211cf979d0ad037f5e734a8b197288fc51feb1a10af4b4a1d9686ee4`,
		},
		{
			name:   `InMemoryCache[string,[]byte]`,
			value:  cache.InMemoryCache[string, []byte]{},
			size:   120,
			v:      `{<nil> 0 <nil> {<nil> <nil> 0 false [] }}`,
			plusV:  `{cache:<nil> ttl:0 failThrough:<nil> cfg:{failThroughCache:<nil> observer:<nil> capacity:0 ignoreCacheSetErrors:false encryptionOpts:[] keyPrefix:}}`,
			sharpV: `cache.InMemoryCache[string,[]uint8]{cache:(*ttlcache.Cache[string,[]uint8])(nil), ttl:0, failThrough:cache.CacheBackendAdapter[string,[]uint8](nil), cfg:cache.cacheBackendCfg[string,[]uint8]{failThroughCache:cache.CacheBackendAdapter[string,[]uint8](nil), observer:cache.CacheObserver[string](nil), capacity:0x0, ignoreCacheSetErrors:false, encryptionOpts:[]encryption.Option(nil), keyPrefix:""}}`,
			hash:   `4d5a84f688f0d251b2fbd7a0e21ac3f82e9ff4f4a840f7bacd4969f0db45f2ec`,
		},
		{
			name:   `*InMemoryCache[string,[]byte]`,
			value:  &cache.InMemoryCache[string, []byte]{},
			size:   120,
			v:      `&{<nil> 0 <nil> {<nil> <nil> 0 false [] }}`,
			plusV:  `&{cache:<nil> ttl:0 failThrough:<nil> cfg:{failThroughCache:<nil> observer:<nil> capacity:0 ignoreCacheSetErrors:false encryptionOpts:[] keyPrefix:}}`,
			sharpV: `&cache.InMemoryCache[string,[]uint8]{cache:(*ttlcache.Cache[string,[]uint8])(nil), ttl:0, failThrough:cache.CacheBackendAdapter[string,[]uint8](nil), cfg:cache.cacheBackendCfg[string,[]uint8]{failThroughCache:cache.CacheBackendAdapter[string,[]uint8](nil), observer:cache.CacheObserver[string](nil), capacity:0x0, ignoreCacheSetErrors:false, encryptionOpts:[]encryption.Option(nil), keyPrefix:""}}`,
			hash:   `496dda179ee2662a7b3c015fd6f07a64d179dd3e67ce310ffedf0021754e760e`,
		},
		{
			name:   `RedisCache[string,[]byte]`,
			value:  cache.RedisCache[string, []byte]{},
			size:   128,
			v:      `{<nil> <nil> 0 {<nil> <nil> 0 false [] }}`,
			plusV:  `{client:<nil> ctx:<nil> ttl:0 cfg:{failThroughCache:<nil> observer:<nil> capacity:0 ignoreCacheSetErrors:false encryptionOpts:[] keyPrefix:}}`,
			sharpV: `cache.RedisCache[string,[]uint8]{client:cache.Redis(nil), ctx:context.Context(nil), ttl:0, cfg:cache.cacheBackendCfg[string,[]uint8]{failThroughCache:cache.CacheBackendAdapter[string,[]uint8](nil), observer:cache.CacheObserver[string](nil), capacity:0x0, ignoreCacheSetErrors:false, encryptionOpts:[]encryption.Option(nil), keyPrefix:""}}`,
			hash:   `a5e0656a1e2f7807c085f69fc79576a817f3e0175f20823f49e5a0d1696de632`,
		},
		{
			name:   `*RedisCache[string,[]byte]`,
			value:  &cache.RedisCache[string, []byte]{},
			size:   128,
			v:      `&{<nil> <nil> 0 {<nil> <nil> 0 false [] }}`,
			plusV:  `&{client:<nil> ctx:<nil> ttl:0 cfg:{failThroughCache:<nil> observer:<nil> capacity:0 ignoreCacheSetErrors:false encryptionOpts:[] keyPrefix:}}`,
			sharpV: `&cache.RedisCache[string,[]uint8]{client:cache.Redis(nil), ctx:context.Context(nil), ttl:0, cfg:cache.cacheBackendCfg[string,[]uint8]{failThroughCache:cache.CacheBackendAdapter[string,[]uint8](nil), observer:cache.CacheObserver[string](nil), capacity:0x0, ignoreCacheSetErrors:false, encryptionOpts:[]encryption.Option(nil), keyPrefix:""}}`,
			hash:   `12c8504c9f77d19c26620e3fcef99ab57bcf6e8f9ee2dd95b64f7b94a866beb7`,
		},
		{
			name:   `CacheSetError`,
			value:  cache.CacheSetError{},
			size:   16,
			v:      ``,
			plusV:  ``,
			sharpV: `cache.CacheSetError{Message:""}`,
			hash:   `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855`,
		},
		{
			name:   `*CacheSetError`,
			value:  &cache.CacheSetError{},
			size:   16,
			v:      ``,
			plusV:  ``,
			sharpV: `&cache.CacheSetError{Message:""}`,
			hash:   `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := fmt.Sprintf("%v", tc.value); got != tc.v {
				t.Errorf("%%v = %q, want %q", got, tc.v)
			}
			if got := fmt.Sprintf("%+v", tc.value); got != tc.plusV {
				t.Errorf("%%+v = %q, want %q", got, tc.plusV)
			}
			if got := fmt.Sprintf("%#v", tc.value); got != tc.sharpV {
				t.Errorf("%%#v = %q, want %q", got, tc.sharpV)
			}
			if got := cache.HashAny(tc.value); got != tc.hash {
				t.Errorf("HashAny = %s, want %s", got, tc.hash)
			}
			typ := reflect.TypeOf(tc.value)
			if typ.Kind() == reflect.Pointer {
				typ = typ.Elem()
			}
			// Sizes were recorded on a 64-bit platform.
			if reflect.TypeOf(uintptr(0)).Size() == 8 && typ.Size() != tc.size {
				t.Errorf("size = %d, want %d", typ.Size(), tc.size)
			}
		})
	}
}

// The v1.2.5 digest of a pointer to a zero encryptor, as an independent
// verifier recorded it, so the table above cannot drift with its source.
func TestReleasedTypes_EncryptorPointerKeyDigest(t *testing.T) {
	const v125 = "7932b006bc7399831b61ebdf1e175da821e5db9fc13af8664073646cb37e037c"
	if got := cache.HashAny(&encryption.EncryptorDecryptor[string]{}); got != v125 {
		t.Fatalf("HashAny(&EncryptorDecryptor[string]{}) = %s, want v1.2.5 %s", got, v125)
	}
}
