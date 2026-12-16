//go:build test
// +build test

package encryption

import (
	"bytes"
	"testing"
)

// Fuzz_Envelope_Decrypt seals value under associatedData, then opens an
// arbitrary mutation of the result: decryption must never panic, and must
// only succeed for the unchanged envelope and associated data.
func Fuzz_Envelope_Decrypt(f *testing.F) {
	f.Add("value", []byte("key"), []byte("key"), 0, byte(0))
	f.Add("", []byte{}, []byte("other"), 3, byte(1))
	f.Add("long value long value", []byte("a"), []byte("a"), 2, byte(0xff))
	f.Add("x", []byte(nil), []byte(nil), -1, byte(0))

	ed, err := NewWithKeyring[string](EnvelopeKeyring{Active: 1, Keys: map[byte][]byte{1: testKey1, 2: testKey2}})
	if err != nil {
		f.Fatal(err)
	}

	f.Fuzz(func(t *testing.T, value string, sealAAD, openAAD []byte, flipAt int, flip byte) {
		ct, err := EncryptWithAssociatedData(ed, value, sealAAD)
		if err != nil {
			t.Fatalf("Encrypt: %v", err)
		}
		mutated := bytes.Clone(ct)
		if flipAt >= 0 {
			mutated[flipAt%len(mutated)] ^= flip
		} else {
			mutated = mutated[:(-flipAt)%len(mutated)]
		}

		got, err := DecryptWithAssociatedData(ed, mutated, openAAD)
		unchanged := bytes.Equal(mutated, ct) && bytes.Equal(sealAAD, openAAD)
		if unchanged && (err != nil || got != value) {
			t.Fatalf("unchanged envelope: %q, %v", got, err)
		}
		if !unchanged && err == nil {
			t.Fatalf("mutated envelope or associated data decrypted to %q", got)
		}
	})
}
