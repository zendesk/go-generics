package encryption

import (
	"bytes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
)

// AES256KeyLength is the length in bytes of an AES-256 key, as NewWithKey and
// NewWithKeyring require and DerivePasswordKey returns.
const AES256KeyLength = 32

const (
	// defaultKeyID is the key ID NewWithKey seals under.
	defaultKeyID byte = 1
	// envelopeVersion is the versioned envelope format this package writes.
	envelopeVersion byte = 1
	// envelopeMarker is the first byte of every envelope. Text and JSON never
	// start with 0x00, which is what lets WithPlaintextFallback tell a sealed
	// value from a plaintext one without guessing.
	envelopeMarker byte = 0x00
	// envelopeTag is the second byte of every envelope.
	envelopeTag byte = 'G'
	// envelopeHeaderLength is marker, tag, version and key ID.
	envelopeHeaderLength = 4
)

// ErrInvalidEnvelopeKey is returned when a key is not exactly AES256KeyLength
// bytes.
var ErrInvalidEnvelopeKey = errors.New("invalid key")

// ErrInvalidEnvelopeKeyring is returned when an EnvelopeKeyring lists no keys,
// uses the reserved key ID 0, or names an active key it does not list.
var ErrInvalidEnvelopeKeyring = errors.New("invalid keyring")

// ErrNoActiveEnvelopeKey is returned by Encrypt on an open-only keyring
// (Active 0).
var ErrNoActiveEnvelopeKey = errors.New("keyring has no active key; it can only decrypt")

// ErrUnknownEnvelopeKeyID is returned when an envelope names a key ID that is
// not in the keyring: a key removed too early, a reader rolled out after its
// writer, or a tampered key ID.
var ErrUnknownEnvelopeKeyID = errors.New("unknown key id")

// ErrUnsupportedEnvelopeVersion is returned when an envelope carries a format
// version this release does not read.
var ErrUnsupportedEnvelopeVersion = errors.New("unsupported envelope version")

// ErrEnvelopeAuthenticationFailed is returned when an envelope fails AES-GCM
// authentication: it was corrupted or tampered with, sealed under different
// key material, or presented with associated data other than the value it was
// sealed with (for example, moved to another storage key).
var ErrEnvelopeAuthenticationFailed = errors.New("message authentication failed")

// ErrMalformedEnvelope is returned when a value is not a well-formed envelope
// and no configured fallback (WithUnversionedKeyID, WithPlaintextFallback)
// accepts it.
var ErrMalformedEnvelope = errors.New("malformed ciphertext")

// EnvelopeKeyring holds the raw AES-256 keys an EncryptorDecryptor opens
// envelopes with, by key ID, and names the one it seals new envelopes under.
type EnvelopeKeyring struct {
	// Active is the key ID new values are sealed under. Zero makes the keyring
	// open-only: it decrypts envelopes sealed under any listed key, and
	// Encrypt returns ErrNoActiveEnvelopeKey.
	Active byte
	// Keys maps each key ID (1-255; 0 is reserved) to exactly AES256KeyLength
	// bytes of key material. Use a high-entropy key, such as 32 bytes from
	// crypto/rand held in a secret store.
	Keys map[byte][]byte
}

// keyringAEAD is what an EncryptorDecryptor built by NewWithKey or
// NewWithKeyring keeps in its aesgcm field. Holding the keyring there, rather
// than in new fields, keeps EncryptorDecryptor's fields, size and formatted
// representation exactly as released (fmt output matters: cache.HashAny
// hashes it to build cache keys).
//
// The embedded AEAD is the key for the unversioned format when
// WithUnversionedKeyID is set, and nil otherwise; the envelope code never
// calls it through the cipher.AEAD interface.
type keyringAEAD[T any] struct {
	cipher.AEAD
	keys   map[byte]cipher.AEAD
	active byte
	// legacyDecryptNonce opens the pre-#18 fixed-nonce format with the
	// unversioned key (WithLegacyDecryptNonce).
	legacyDecryptNonce []byte
	// plaintext decodes a value that is not sealed (WithPlaintextFallback).
	plaintext func([]byte) (T, error)
}

// IsVersionedEnvelope reports whether b begins like a versioned envelope. It
// checks only the two marker bytes, not that b is well formed or authentic.
// Use it during a migration to tell values that still need sealing from those
// already sealed.
func IsVersionedEnvelope(b []byte) bool {
	return len(b) >= 2 && b[0] == envelopeMarker && b[1] == envelopeTag
}

// UsesVersionedEnvelope reports whether e was built by NewWithKey or
// NewWithKeyring, and so writes the versioned envelope and accepts associated
// data. It is false for New, NewWithPassword and a nil e.
func UsesVersionedEnvelope[T any](e *EncryptorDecryptor[T]) bool {
	return e != nil && e.keyring() != nil
}

// NewWithKey creates an EncryptorDecryptor from a raw 32-byte key, with no
// PBKDF2 step. It is NewWithKeyring with a keyring holding only key, as the
// active key under key ID 1. List the same key under ID 1 when moving to
// NewWithKeyring, and existing values keep opening.
//
// A key that is already high-entropy gains nothing from password-based key
// derivation, and skipping it means there is no salt or iteration count to
// keep identical on every replica: any process given the same key reads the
// same data.
//
// It writes the versioned envelope, not the format New and NewWithPassword
// write, so it is not a drop-in replacement for them on data already stored;
// see NewWithKeyring and WithUnversionedKeyID for migrating.
func NewWithKey[T any](key []byte, opts ...Option) (*EncryptorDecryptor[T], error) {
	return NewWithKeyring[T](EnvelopeKeyring{Active: defaultKeyID, Keys: map[byte][]byte{defaultKeyID: key}}, opts...)
}

// NewWithKeyring creates an EncryptorDecryptor that seals values in the
// versioned envelope under keyring.Active and opens envelopes sealed under any
// key in keyring.Keys. Each envelope is:
//
//	0x00 'G' version(1) keyID(1) | nonce(12) | AES-256-GCM ciphertext+tag
//
// with a fresh random nonce per value. The 4-byte header and the caller's
// associated data are the GCM additional data, so neither the key ID nor the
// version can be altered, and a value cannot be presented under other
// associated data, without failing authentication.
//
// To rotate keys without making stored values unreadable, change the keyring
// in steps, rolling each one out to every reader before the next:
//
//  1. Add the new key, keeping the old key active.
//  2. Make the new key active. New values are sealed under it; old values
//     still open under the old key.
//  3. Remove the old key once every value sealed under it has expired or been
//     rewritten.
//
// A keyring with Active 0 is open-only. Roll one out first when introducing a
// key to readers that must be able to open values before any process writes
// with it, such as when some replicas still run an older configuration.
//
// Options: WithUnversionedKeyID also opens values in the unversioned format
// (written by NewWithPassword), WithLegacyDecryptNonce together with it opens
// the pre-#18 fixed-nonce format, and WithPlaintextFallback accepts values
// that were never encrypted. WithLegacyNonce is refused, because a keyring
// never writes the fixed-nonce format, and WithAllowLegacyParameters has no
// effect, because no key is derived.
func NewWithKeyring[T any](keyring EnvelopeKeyring, opts ...Option) (*EncryptorDecryptor[T], error) {
	cfg := resolveOptions(opts...)

	if len(keyring.Keys) == 0 {
		return nil, fmt.Errorf("%w: no keys", ErrInvalidEnvelopeKeyring)
	}
	keys := make(map[byte]cipher.AEAD, len(keyring.Keys))
	for id, key := range keyring.Keys {
		if id == 0 {
			return nil, fmt.Errorf("%w: key id 0 is reserved", ErrInvalidEnvelopeKeyring)
		}
		if len(key) != AES256KeyLength {
			// The key material is deliberately left out of the message.
			return nil, fmt.Errorf("%w: key id %d must be exactly %d bytes, got %d", ErrInvalidEnvelopeKey, id, AES256KeyLength, len(key))
		}
		aead, err := newAEAD(key)
		if err != nil {
			return nil, err
		}
		keys[id] = aead
	}
	if keyring.Active != 0 && keys[keyring.Active] == nil {
		return nil, fmt.Errorf("%w: active key id %d is not in the keyring", ErrInvalidEnvelopeKeyring, keyring.Active)
	}

	if err := validateLegacyNonces(cfg); err != nil {
		return nil, err
	}
	if cfg.legacyNonce != nil {
		return nil, fmt.Errorf("%w: WithLegacyNonce writes the fixed-nonce format, which a keyring never writes; use WithLegacyDecryptNonce with WithUnversionedKeyID to read it", ErrIncompatibleEncryptionOptions)
	}

	kr := &keyringAEAD[T]{keys: keys, active: keyring.Active}

	if cfg.unversionedKeyID != nil {
		id := *cfg.unversionedKeyID
		if keys[id] == nil {
			return nil, fmt.Errorf("%w: unversioned key id %d is not in the keyring", ErrInvalidEnvelopeKeyring, id)
		}
		kr.AEAD = keys[id]
		kr.legacyDecryptNonce = bytes.Clone(cfg.legacyDecryptNonce)
	} else if cfg.legacyDecryptNonce != nil {
		return nil, fmt.Errorf("%w: WithLegacyDecryptNonce on a keyring needs WithUnversionedKeyID to name the key", ErrIncompatibleEncryptionOptions)
	}

	if cfg.plaintextDecoder != nil {
		if kr.AEAD != nil {
			// The unversioned format starts with a random nonce, so nothing
			// tells it apart from a plaintext value.
			return nil, fmt.Errorf("%w: WithPlaintextFallback cannot be combined with WithUnversionedKeyID", ErrIncompatibleEncryptionOptions)
		}
		decode, ok := cfg.plaintextDecoder.(func([]byte) (T, error))
		if ok && decode == nil {
			return nil, fmt.Errorf("%w: WithPlaintextFallback needs a decoder", ErrIncompatibleEncryptionOptions)
		}
		if !ok {
			var t T
			return nil, fmt.Errorf("%w: WithPlaintextFallback decoder does not return %T", ErrIncompatibleEncryptionOptions, t)
		}
		kr.plaintext = decode
	}

	return &EncryptorDecryptor[T]{aesgcm: kr}, nil
}

// envelopeAAD is the GCM additional data for an envelope: its header, then
// the caller's associated data. The header has a fixed length, so the
// concatenation is unambiguous.
func envelopeAAD(header, associatedData []byte) []byte {
	aad := make([]byte, 0, len(header)+len(associatedData))
	return append(append(aad, header...), associatedData...)
}

func (kr *keyringAEAD[T]) sealEnvelope(plaintext, associatedData []byte) ([]byte, error) {
	aead := kr.keys[kr.active]
	nonceSize := aead.NonceSize()
	out := make([]byte, envelopeHeaderLength+nonceSize, envelopeHeaderLength+nonceSize+len(plaintext)+aead.Overhead())
	out[0], out[1], out[2], out[3] = envelopeMarker, envelopeTag, envelopeVersion, kr.active
	nonce := out[envelopeHeaderLength:]
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("error generating nonce: %w", err)
	}
	// Seal appends ciphertext+tag after the header and nonce.
	return aead.Seal(out, nonce, plaintext, envelopeAAD(out[:envelopeHeaderLength], associatedData)), nil
}

func (kr *keyringAEAD[T]) openEnvelope(b, associatedData []byte) ([]byte, error) {
	if len(b) < envelopeHeaderLength {
		return nil, fmt.Errorf("%w: envelope header needs %d bytes, got %d", ErrCiphertextTooShort, envelopeHeaderLength, len(b))
	}
	if b[2] != envelopeVersion {
		return nil, fmt.Errorf("%w: %d", ErrUnsupportedEnvelopeVersion, b[2])
	}
	aead := kr.keys[b[3]]
	if aead == nil {
		return nil, fmt.Errorf("%w: %d", ErrUnknownEnvelopeKeyID, b[3])
	}
	nonceSize := aead.NonceSize()
	if minLen := envelopeHeaderLength + nonceSize + aead.Overhead(); len(b) < minLen {
		return nil, fmt.Errorf("%w: expected at least %d bytes, got %d", ErrCiphertextTooShort, minLen, len(b))
	}
	nonce := b[envelopeHeaderLength : envelopeHeaderLength+nonceSize]
	plaintext, err := aead.Open(nil, nonce, b[envelopeHeaderLength+nonceSize:], envelopeAAD(b[:envelopeHeaderLength], associatedData))
	if err != nil {
		return nil, fmt.Errorf("%w: key id %d", ErrEnvelopeAuthenticationFailed, b[3])
	}
	return plaintext, nil
}

// decryptKeyring opens b with a keyring encryptor: an envelope, the
// unversioned format when WithUnversionedKeyID is set, or plaintext when
// WithPlaintextFallback is set. done reports that b was plaintext and value
// and err are final.
func (kr *keyringAEAD[T]) decryptKeyring(b, associatedData []byte) (plain []byte, value T, done bool, err error) {
	switch {
	case IsVersionedEnvelope(b):
		plain, err = kr.openEnvelope(b, associatedData)
		if err != nil && kr.AEAD != nil {
			// A value in the unversioned format starts with a random nonce,
			// which matches the envelope marker about once in 2^16 values. Only
			// an authenticated open in that format is accepted instead.
			if unversioned, unversionedErr := openUnversioned(kr.AEAD, nil, kr.legacyDecryptNonce, b); unversionedErr == nil {
				plain, err = unversioned, nil
			}
		}
		return plain, value, false, err
	case kr.AEAD != nil:
		plain, err = openUnversioned(kr.AEAD, nil, kr.legacyDecryptNonce, b)
		return plain, value, false, err
	case kr.plaintext != nil && (len(b) == 0 || b[0] != envelopeMarker):
		value, err = kr.plaintext(b)
		return nil, value, true, err
	default:
		return nil, value, false, fmt.Errorf("%w: not a versioned envelope", ErrMalformedEnvelope)
	}
}
