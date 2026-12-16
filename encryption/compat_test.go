//go:build test
// +build test

package encryption

import (
	"crypto/rand"
	"errors"
	"reflect"
	"sort"
	"testing"
)

// These tests pin behavior released before the keyring envelope was added,
// so that upgrading cannot change it for existing callers.

func methodNames(t reflect.Type) []string {
	names := make([]string, 0, t.NumMethod())
	for i := 0; i < t.NumMethod(); i++ {
		names = append(names, t.Method(i).Name)
	}
	sort.Strings(names)
	return names
}

func TestEncryptorDecryptor_MethodSetAsReleased(t *testing.T) {
	// Adding a method would change which interfaces *EncryptorDecryptor
	// satisfies and could make selectors ambiguous in structs that embed it.
	got := methodNames(reflect.TypeOf(&EncryptorDecryptor[string]{}))
	if want := []string{"Decrypt", "Encrypt"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("method set = %v, want %v", got, want)
	}
}

type countingReader struct {
	reads int
	err   error
}

func (r *countingReader) Read(p []byte) (int, error) {
	r.reads++
	return 0, r.err
}

func TestReleasedConstructors_ValidateBeforeDrawingEntropy(t *testing.T) {
	reader := &countingReader{err: errors.New("entropy unavailable")}
	saved := rand.Reader
	rand.Reader = reader
	defer func() { rand.Reader = saved }()

	cases := []struct {
		name       string
		salt       []byte
		iterations int
		opts       []Option
		wantErr    error
	}{
		{"short salt", []byte("abc"), MinIterations, nil, ErrSaltTooShort},
		{"low iterations", []byte("1234567890abcdef"), MinIterations - 1, nil, ErrIterationsTooLow},
		{"zero iterations", []byte("1234567890abcdef"), 0, nil, ErrIterationsTooLow},
		{"empty salt with legacy parameters", nil, 4096, []Option{WithAllowLegacyParameters()}, ErrSaltTooShort},
		{"bad legacy nonce", []byte("1234567890abcdef"), MinIterations, []Option{WithLegacyNonce([]byte("x"))}, ErrInvalidNonce},
		{"bad legacy decrypt nonce", []byte("1234567890abcdef"), MinIterations, []Option{WithLegacyDecryptNonce([]byte("x"))}, ErrInvalidNonce},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := reader.reads
			if _, err := New[string](tc.salt, tc.iterations, tc.opts...); !errors.Is(err, tc.wantErr) {
				t.Fatalf("New: got %v, want %v", err, tc.wantErr)
			}
			if reader.reads != before {
				t.Fatalf("New drew entropy before rejecting an invalid configuration")
			}
		})
	}

	// A valid configuration still reports the entropy failure.
	if _, err := New[string]([]byte("1234567890abcdef"), MinIterations); err == nil || errors.Is(err, ErrSaltTooShort) {
		t.Fatalf("valid configuration with failing entropy: got %v", err)
	}
	if reader.reads == 0 {
		t.Fatal("valid configuration did not draw entropy")
	}
}

// partial sets a field during GobDecode and then fails, so a decode error
// arrives together with a partly populated value.
type partial struct {
	Field string
}

func (p partial) GobEncode() ([]byte, error) { return []byte(p.Field), nil }

func (p *partial) GobDecode(b []byte) error {
	p.Field = "set before failing"
	return errors.New("decode failed")
}

func TestDecrypt_DecodeErrorKeepsPartialValue(t *testing.T) {
	ed, err := NewWithPassword[partial]([]byte("password"), []byte("1234567890abcdef"), MinIterations)
	if err != nil {
		t.Fatal(err)
	}
	ct, err := ed.Encrypt(partial{Field: "x"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := ed.Decrypt(ct)
	if err == nil {
		t.Fatal("expected the decode error")
	}
	if got.Field != "set before failing" {
		t.Fatalf("Decrypt returned %+v with the error; the released behavior returns the partly decoded value", got)
	}

	keyring, err := NewWithKey[partial](testKey1)
	if err != nil {
		t.Fatal(err)
	}
	ct, err = keyring.Encrypt(partial{Field: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := keyring.Decrypt(ct); err == nil || got.Field != "set before failing" {
		t.Fatalf("keyring Decrypt: %+v, %v", got, err)
	}
}

func TestEncrypt_NilReceiverReportsSerializationError(t *testing.T) {
	var ed *EncryptorDecryptor[chan int]
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Encrypt on a nil receiver panicked: %v", r)
		}
	}()
	if _, err := ed.Encrypt(make(chan int)); err == nil {
		t.Fatal("expected a serialization error")
	}
	if _, err := EncryptWithAssociatedData(ed, make(chan int), []byte("k")); err == nil {
		t.Fatal("expected a serialization error")
	}
}
