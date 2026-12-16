//go:build test
// +build test

package encryption

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"testing"

	"golang.org/x/crypto/pbkdf2"

	"github.com/zendesk/go-generics/serialize"
)

var (
	testKey1 = bytes.Repeat([]byte{0x11}, AES256KeyLength)
	testKey2 = bytes.Repeat([]byte{0x22}, AES256KeyLength)
)

func mustKeyring[T any](t *testing.T, keyring EnvelopeKeyring, opts ...Option) *EncryptorDecryptor[T] {
	t.Helper()
	ed, err := NewWithKeyring[T](keyring, opts...)
	if err != nil {
		t.Fatalf("NewWithKeyring: %v", err)
	}
	return ed
}

func mustSeal[T any](t *testing.T, ed *EncryptorDecryptor[T], value T, aad []byte) []byte {
	t.Helper()
	ct, err := EncryptWithAssociatedData(ed, value, aad)
	if err != nil {
		t.Fatalf("EncryptWithAssociatedData: %v", err)
	}
	return ct
}

func TestNewWithKey_RoundtripAndHeader(t *testing.T) {
	ed, err := NewWithKey[string](testKey1)
	if err != nil {
		t.Fatalf("NewWithKey: %v", err)
	}
	ct, err := ed.Encrypt("hello")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if want := []byte{0x00, 'G', envelopeVersion, defaultKeyID}; !bytes.Equal(ct[:4], want) {
		t.Fatalf("header = %x, want %x", ct[:4], want)
	}
	if !IsVersionedEnvelope(ct) {
		t.Fatal("IsVersionedEnvelope(ciphertext) = false")
	}
	got, err := ed.Decrypt(ct)
	if err != nil || got != "hello" {
		t.Fatalf("Decrypt = %q, %v", got, err)
	}

	// A second instance with the same key reads it: nothing per-instance.
	other, err := NewWithKey[string](bytes.Clone(testKey1))
	if err != nil {
		t.Fatalf("NewWithKey: %v", err)
	}
	if got, err := other.Decrypt(ct); err != nil || got != "hello" {
		t.Fatalf("other instance Decrypt = %q, %v", got, err)
	}

	ct2, _ := ed.Encrypt("hello")
	if bytes.Equal(ct[4:4+NonceLength], ct2[4:4+NonceLength]) {
		t.Fatal("two envelopes reused a nonce")
	}
}

// TestEnvelope_WireFormat opens an envelope by hand with only crypto/aes and
// cipher.NewGCM, which pins the documented layout:
// 0x00 'G' version keyID | nonce | ciphertext+tag, AAD = header || associated data.
func TestEnvelope_WireFormat(t *testing.T) {
	ed := mustKeyring[string](t, EnvelopeKeyring{Active: 7, Keys: map[byte][]byte{7: testKey1}})
	aad := []byte("session:abc")
	ct := mustSeal(t, ed, "pinned", aad)

	block, err := aes.NewCipher(testKey1)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	header := ct[:4]
	if !bytes.Equal(header, []byte{0x00, 'G', 1, 7}) {
		t.Fatalf("header = %x", header)
	}
	plain, err := gcm.Open(nil, ct[4:16], ct[16:], append(bytes.Clone(header), aad...))
	if err != nil {
		t.Fatalf("hand-rolled Open: %v", err)
	}
	result, err := serialize.NewSerializer[wrapper[string]]().FromBytes(plain).ToDynamicType(serialize.Reflect, wrapper[string]{})
	if err != nil {
		t.Fatalf("serialize: %v", err)
	}
	if got := result.(wrapper[string]).T; got != "pinned" {
		t.Fatalf("plaintext = %q", got)
	}
}

func TestEnvelope_AssociatedData(t *testing.T) {
	ed, err := NewWithKey[string](testKey1)
	if err != nil {
		t.Fatal(err)
	}
	ct := mustSeal(t, ed, "alice's token", []byte("upstream:token:alice"))

	if got, err := DecryptWithAssociatedData(ed, ct, []byte("upstream:token:alice")); err != nil || got != "alice's token" {
		t.Fatalf("same associated data: %q, %v", got, err)
	}

	refusals := map[string][]byte{
		"moved to another key": []byte("upstream:token:bob"),
		"no associated data":   nil,
		"prefix of the key":    []byte("upstream:token:"),
	}
	for name, aad := range refusals {
		t.Run(name, func(t *testing.T) {
			if _, err := DecryptWithAssociatedData(ed, ct, aad); !errors.Is(err, ErrEnvelopeAuthenticationFailed) {
				t.Fatalf("got %v, want ErrEnvelopeAuthenticationFailed", err)
			}
		})
	}

	// Sealed without associated data, opening with some must fail too.
	unbound := mustSeal(t, ed, "x", nil)
	if _, err := DecryptWithAssociatedData(ed, unbound, []byte("k")); !errors.Is(err, ErrEnvelopeAuthenticationFailed) {
		t.Fatalf("got %v, want ErrEnvelopeAuthenticationFailed", err)
	}
}

func TestEnvelope_TamperRefusals(t *testing.T) {
	ed := mustKeyring[string](t, EnvelopeKeyring{Active: 1, Keys: map[byte][]byte{1: testKey1, 2: testKey2}})
	aad := []byte("k")
	ct := mustSeal(t, ed, "value", aad)

	tamper := func(i int, b byte) []byte {
		c := bytes.Clone(ct)
		c[i] = b
		return c
	}
	cases := []struct {
		name    string
		input   []byte
		wantErr error
	}{
		{"wrong version", tamper(2, 2), ErrUnsupportedEnvelopeVersion},
		{"version zero", tamper(2, 0), ErrUnsupportedEnvelopeVersion},
		{"unknown key id", tamper(3, 9), ErrUnknownEnvelopeKeyID},
		{"reserved key id 0", tamper(3, 0), ErrUnknownEnvelopeKeyID},
		{"key id swapped to another listed key", tamper(3, 2), ErrEnvelopeAuthenticationFailed},
		{"marker byte", tamper(0, 0x01), ErrMalformedEnvelope},
		{"tag byte", tamper(1, 'X'), ErrMalformedEnvelope},
		{"nonce", tamper(5, ct[5]^1), ErrEnvelopeAuthenticationFailed},
		{"ciphertext body", tamper(len(ct)-1, ct[len(ct)-1]^1), ErrEnvelopeAuthenticationFailed},
		{"truncated header", ct[:3], ErrCiphertextTooShort},
		{"truncated body", ct[:4+NonceLength+15], ErrCiphertextTooShort},
		{"empty", nil, ErrMalformedEnvelope},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DecryptWithAssociatedData(ed, tc.input, aad); !errors.Is(err, tc.wantErr) {
				t.Fatalf("got %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestKeyring_Rotation(t *testing.T) {
	// Before rotation: only key 1.
	before := mustKeyring[string](t, EnvelopeKeyring{Active: 1, Keys: map[byte][]byte{1: testKey1}})
	oldCT := mustSeal(t, before, "old", []byte("k"))

	// Step 1: readers learn key 2 with key 1 still active.
	step1 := mustKeyring[string](t, EnvelopeKeyring{Active: 1, Keys: map[byte][]byte{1: testKey1, 2: testKey2}})
	if ct := mustSeal(t, step1, "x", nil); ct[3] != 1 {
		t.Fatalf("step 1 sealed under key %d, want 1", ct[3])
	}

	// Step 2: key 2 active; old values still open.
	step2 := mustKeyring[string](t, EnvelopeKeyring{Active: 2, Keys: map[byte][]byte{1: testKey1, 2: testKey2}})
	newCT := mustSeal(t, step2, "new", []byte("k"))
	if newCT[3] != 2 {
		t.Fatalf("step 2 sealed under key %d, want 2", newCT[3])
	}
	for _, r := range []*EncryptorDecryptor[string]{step1, step2} {
		if got, err := DecryptWithAssociatedData(r, oldCT, []byte("k")); err != nil || got != "old" {
			t.Fatalf("old value: %q, %v", got, err)
		}
		if got, err := DecryptWithAssociatedData(r, newCT, []byte("k")); err != nil || got != "new" {
			t.Fatalf("new value: %q, %v", got, err)
		}
	}

	// A reader that never got key 2 refuses new values rather than misreading them.
	if _, err := DecryptWithAssociatedData(before, newCT, []byte("k")); !errors.Is(err, ErrUnknownEnvelopeKeyID) {
		t.Fatalf("reader without key 2: got %v, want ErrUnknownEnvelopeKeyID", err)
	}

	// Step 3: key 1 removed; values sealed under it are refused.
	step3 := mustKeyring[string](t, EnvelopeKeyring{Active: 2, Keys: map[byte][]byte{2: testKey2}})
	if _, err := DecryptWithAssociatedData(step3, oldCT, []byte("k")); !errors.Is(err, ErrUnknownEnvelopeKeyID) {
		t.Fatalf("removed key: got %v, want ErrUnknownEnvelopeKeyID", err)
	}
	if got, err := DecryptWithAssociatedData(step3, newCT, []byte("k")); err != nil || got != "new" {
		t.Fatalf("step 3 new value: %q, %v", got, err)
	}
}

func TestKeyring_OpenOnly(t *testing.T) {
	writer := mustKeyring[string](t, EnvelopeKeyring{Active: 1, Keys: map[byte][]byte{1: testKey1}})
	ct := mustSeal(t, writer, "v", nil)

	openOnly := mustKeyring[string](t, EnvelopeKeyring{Keys: map[byte][]byte{1: testKey1}})
	if got, err := openOnly.Decrypt(ct); err != nil || got != "v" {
		t.Fatalf("open-only Decrypt: %q, %v", got, err)
	}
	if _, err := openOnly.Encrypt("v"); !errors.Is(err, ErrNoActiveEnvelopeKey) {
		t.Fatalf("open-only Encrypt: got %v, want ErrNoActiveEnvelopeKey", err)
	}
}

func TestNewWithKeyring_Validation(t *testing.T) {
	decodeString := func(b []byte) (string, error) { return string(b), nil }
	cases := []struct {
		name    string
		keyring EnvelopeKeyring
		opts    []Option
		wantErr error
	}{
		{"no keys", EnvelopeKeyring{}, nil, ErrInvalidEnvelopeKeyring},
		{"key id 0", EnvelopeKeyring{Keys: map[byte][]byte{0: testKey1}}, nil, ErrInvalidEnvelopeKeyring},
		{"short key", EnvelopeKeyring{Keys: map[byte][]byte{1: testKey1[:16]}}, nil, ErrInvalidEnvelopeKey},
		{"long key", EnvelopeKeyring{Keys: map[byte][]byte{1: append(bytes.Clone(testKey1), 0)}}, nil, ErrInvalidEnvelopeKey},
		{"active not listed", EnvelopeKeyring{Active: 2, Keys: map[byte][]byte{1: testKey1}}, nil, ErrInvalidEnvelopeKeyring},
		{"WithLegacyNonce", EnvelopeKeyring{Active: 1, Keys: map[byte][]byte{1: testKey1}}, []Option{WithLegacyNonce([]byte("legacy-none1"))}, ErrIncompatibleEncryptionOptions},
		{"WithLegacyDecryptNonce without unversioned key", EnvelopeKeyring{Active: 1, Keys: map[byte][]byte{1: testKey1}}, []Option{WithLegacyDecryptNonce([]byte("legacy-none1"))}, ErrIncompatibleEncryptionOptions},
		{"WithLegacyDecryptNonce wrong length", EnvelopeKeyring{Active: 1, Keys: map[byte][]byte{1: testKey1}}, []Option{WithUnversionedKeyID(1), WithLegacyDecryptNonce([]byte("short"))}, ErrInvalidNonce},
		{"unversioned key not listed", EnvelopeKeyring{Active: 1, Keys: map[byte][]byte{1: testKey1}}, []Option{WithUnversionedKeyID(2)}, ErrInvalidEnvelopeKeyring},
		{"plaintext with unversioned", EnvelopeKeyring{Active: 1, Keys: map[byte][]byte{1: testKey1}}, []Option{WithUnversionedKeyID(1), WithPlaintextFallback(decodeString)}, ErrIncompatibleEncryptionOptions},
		{"plaintext decoder for another type", EnvelopeKeyring{Active: 1, Keys: map[byte][]byte{1: testKey1}}, []Option{WithPlaintextFallback(func([]byte) (int, error) { return 0, nil })}, ErrIncompatibleEncryptionOptions},
		{"nil plaintext decoder", EnvelopeKeyring{Active: 1, Keys: map[byte][]byte{1: testKey1}}, []Option{WithPlaintextFallback[string](nil)}, ErrIncompatibleEncryptionOptions},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewWithKeyring[string](tc.keyring, tc.opts...); !errors.Is(err, tc.wantErr) {
				t.Fatalf("got %v, want %v", err, tc.wantErr)
			}
		})
	}
	if _, err := NewWithKey[string](testKey1[:31]); !errors.Is(err, ErrInvalidEnvelopeKey) {
		t.Fatalf("NewWithKey short key: got %v, want ErrInvalidEnvelopeKey", err)
	}
}

func TestUnversionedConstructors_RefuseEnvelopeOnlyFeatures(t *testing.T) {
	salt := []byte("1234567890abcdef")
	ed, err := NewWithPassword[string]([]byte("password"), salt, MinIterations)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := EncryptWithAssociatedData(ed, "v", []byte("k")); !errors.Is(err, ErrAssociatedDataUnsupported) {
		t.Fatalf("Encrypt with associated data: got %v", err)
	}
	ct, err := EncryptWithAssociatedData(ed, "v", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecryptWithAssociatedData(ed, ct, []byte("k")); !errors.Is(err, ErrAssociatedDataUnsupported) {
		t.Fatalf("Decrypt with associated data: got %v", err)
	}
	if got, err := DecryptWithAssociatedData(ed, ct, []byte{}); err != nil || got != "v" {
		t.Fatalf("empty associated data is none: %q, %v", got, err)
	}

	for name, opt := range map[string]Option{
		"WithUnversionedKeyID":  WithUnversionedKeyID(1),
		"WithPlaintextFallback": WithPlaintextFallback(func(b []byte) (string, error) { return string(b), nil }),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := NewWithPassword[string]([]byte("password"), salt, MinIterations, opt); !errors.Is(err, ErrIncompatibleEncryptionOptions) {
				t.Fatalf("NewWithPassword: got %v", err)
			}
			if _, err := New[string](salt, MinIterations, opt); !errors.Is(err, ErrIncompatibleEncryptionOptions) {
				t.Fatalf("New: got %v", err)
			}
		})
	}
}

func TestDeriveKey(t *testing.T) {
	password, salt := []byte("password"), []byte("1234567890abcdef")
	key, err := DerivePasswordKey(password, salt, MinIterations)
	if err != nil {
		t.Fatal(err)
	}
	if want := pbkdf2.Key(password, salt, MinIterations, AES256KeyLength, sha256.New); !bytes.Equal(key, want) {
		t.Fatal("DerivePasswordKey differs from the PBKDF2 derivation NewWithPassword uses")
	}
	if _, err := DerivePasswordKey(password, []byte("short"), MinIterations); !errors.Is(err, ErrSaltTooShort) {
		t.Fatalf("short salt: got %v", err)
	}
	if _, err := DerivePasswordKey(password, salt, 4096); !errors.Is(err, ErrIterationsTooLow) {
		t.Fatalf("low iterations: got %v", err)
	}
	if _, err := DerivePasswordKey(password, []byte("saltyvalu2"), 4096, WithAllowLegacyParameters()); err != nil {
		t.Fatalf("legacy parameters: %v", err)
	}
	if _, err := DerivePasswordKey(password, nil, 4096, WithAllowLegacyParameters()); !errors.Is(err, ErrSaltTooShort) {
		t.Fatalf("empty salt with legacy parameters: got %v", err)
	}
}

// TestMigrateFromPasswordToKeyring moves a NewWithPassword store onto a
// keyring: values already written (both the nonce-prefixed format and the
// pre-#18 fixed-nonce format) keep opening, and new writes are envelopes under
// a fresh key.
func TestMigrateFromPasswordToKeyring(t *testing.T) {
	password, salt, iterations := []byte("production-password"), []byte("saltyvalu2"), 4096
	legacyNonce := []byte("legacy-none1")

	old, err := NewWithPassword[string](password, salt, iterations, WithAllowLegacyParameters())
	if err != nil {
		t.Fatal(err)
	}
	prefixed, err := old.Encrypt("nonce-prefixed")
	if err != nil {
		t.Fatal(err)
	}
	fixed := encryptLegacyV0(t, password, salt, legacyNonce, iterations, "fixed-nonce")

	derived, err := DerivePasswordKey(password, salt, iterations, WithAllowLegacyParameters())
	if err != nil {
		t.Fatal(err)
	}
	keyring := EnvelopeKeyring{Active: 2, Keys: map[byte][]byte{1: derived, 2: testKey2}}

	migrating := mustKeyring[string](t, keyring, WithUnversionedKeyID(1), WithLegacyDecryptNonce(legacyNonce))
	for want, ct := range map[string][]byte{"nonce-prefixed": prefixed, "fixed-nonce": fixed} {
		// Unversioned values carry no associated data, so they open whatever is passed.
		if got, err := DecryptWithAssociatedData(migrating, ct, []byte("any-key")); err != nil || got != want {
			t.Fatalf("unversioned %q: %q, %v", want, got, err)
		}
	}
	sealed := mustSeal(t, migrating, "new", []byte("k"))
	if sealed[3] != 2 {
		t.Fatalf("new value sealed under key %d, want 2", sealed[3])
	}
	if got, err := DecryptWithAssociatedData(migrating, sealed, []byte("k")); err != nil || got != "new" {
		t.Fatalf("envelope: %q, %v", got, err)
	}
	if _, err := DecryptWithAssociatedData(migrating, sealed, []byte("other")); !errors.Is(err, ErrEnvelopeAuthenticationFailed) {
		t.Fatalf("moved envelope must not fall back to the unversioned format: got %v", err)
	}
	tampered := bytes.Clone(prefixed)
	tampered[len(tampered)-1] ^= 1
	if _, err := migrating.Decrypt(tampered); err == nil {
		t.Fatal("tampered unversioned value decrypted")
	}

	// Once the option is dropped, unversioned values are refused.
	strict := mustKeyring[string](t, keyring)
	for _, ct := range [][]byte{prefixed, fixed} {
		if _, err := strict.Decrypt(ct); err == nil {
			t.Fatal("keyring without WithUnversionedKeyID opened an unversioned value")
		}
	}
}

func TestPlaintextFallback(t *testing.T) {
	type record struct {
		User string `json:"user"`
	}
	decode := func(b []byte) (record, error) {
		var r record
		err := json.Unmarshal(b, &r)
		return r, err
	}
	keyring := EnvelopeKeyring{Active: 1, Keys: map[byte][]byte{1: testKey1}}
	ed := mustKeyring[record](t, keyring, WithPlaintextFallback(decode))

	legacy := []byte(`{"user":"alice"}`)
	if IsVersionedEnvelope(legacy) {
		t.Fatal("IsVersionedEnvelope(JSON) = true")
	}
	got, err := DecryptWithAssociatedData(ed, legacy, []byte("k"))
	if err != nil || got.User != "alice" {
		t.Fatalf("plaintext: %+v, %v", got, err)
	}

	sealed := mustSeal(t, ed, record{User: "bob"}, []byte("k"))
	if got, err := DecryptWithAssociatedData(ed, sealed, []byte("k")); err != nil || got.User != "bob" {
		t.Fatalf("sealed: %+v, %v", got, err)
	}

	// A value that starts like an envelope is never read as plaintext.
	refusals := map[string]struct {
		input   []byte
		wantErr error
	}{
		"moved envelope":    {sealed, ErrEnvelopeAuthenticationFailed},
		"marker, wrong tag": {append([]byte{0x00, 'X'}, legacy...), ErrMalformedEnvelope},
		"marker only":       {[]byte{0x00}, ErrMalformedEnvelope},
	}
	for name, tc := range refusals {
		t.Run(name, func(t *testing.T) {
			if _, err := DecryptWithAssociatedData(ed, tc.input, []byte("other")); !errors.Is(err, tc.wantErr) {
				t.Fatalf("got %v, want %v", err, tc.wantErr)
			}
		})
	}

	// Decoder errors surface as they are.
	if _, err := ed.Decrypt([]byte("not json")); err == nil {
		t.Fatal("bad plaintext decoded")
	}

	// Without the option, plaintext is refused.
	strict := mustKeyring[record](t, keyring)
	if _, err := strict.Decrypt(legacy); !errors.Is(err, ErrMalformedEnvelope) {
		t.Fatalf("strict: got %v, want ErrMalformedEnvelope", err)
	}
}

// TestUnversionedValueThatLooksLikeAnEnvelope covers an unversioned value
// whose random nonce happens to start with the envelope header (about one in
// 2^16 values): a keyring with WithUnversionedKeyID must still open it.
func TestUnversionedValueThatLooksLikeAnEnvelope(t *testing.T) {
	block, err := aes.NewCipher(testKey1)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := serialize.NewSerializer[wrapper[string]]().FromDynamicType(wrapper[string]{T: "lookalike"}).ToBytes()
	if err != nil {
		t.Fatal(err)
	}
	nonce := []byte{0x00, 'G', envelopeVersion, 1, 5, 6, 7, 8, 9, 10, 11, 12}
	ct := gcm.Seal(bytes.Clone(nonce), nonce, plain, nil)
	if !IsVersionedEnvelope(ct) {
		t.Fatal("test value does not look like an envelope")
	}

	ed := mustKeyring[string](t, EnvelopeKeyring{Active: 1, Keys: map[byte][]byte{1: testKey1}}, WithUnversionedKeyID(1))
	if got, err := ed.Decrypt(ct); err != nil || got != "lookalike" {
		t.Fatalf("Decrypt = %q, %v", got, err)
	}
	strict := mustKeyring[string](t, EnvelopeKeyring{Active: 1, Keys: map[byte][]byte{1: testKey1}})
	if _, err := strict.Decrypt(ct); !errors.Is(err, ErrEnvelopeAuthenticationFailed) {
		t.Fatalf("strict: got %v, want ErrEnvelopeAuthenticationFailed", err)
	}
}
