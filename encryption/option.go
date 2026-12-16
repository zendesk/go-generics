package encryption

// Option configures an EncryptorDecryptor constructor.
type Option func(*options)

type options struct {
	allowLegacyParameters bool
	legacyNonce           []byte
	legacyDecryptNonce    []byte
	unversionedKeyID      *byte
	// plaintextDecoder holds a func([]byte) (T, error); the constructor
	// checks T against its own.
	plaintextDecoder any
}

func resolveOptions(opts ...Option) options {
	var cfg options
	for _, opt := range opts {
		opt(&cfg)
	}
	return cfg
}

// WithAllowLegacyParameters disables validation of the minimum salt length
// (MinSaltLength) and minimum iteration count (MinIterations).
//
// Use only when an existing production system relies on an already-persisted
// salt or iteration count that pre-dates the current minimums, and rotating
// them requires a coordinated data re-encryption that cannot ship with the
// upgrade. New deployments must not use this option.
func WithAllowLegacyParameters() Option {
	return func(o *options) {
		o.allowLegacyParameters = true
	}
}

// WithLegacyNonce selects the pre-2026-03 ciphertext wire format: the nonce is
// fixed at construction time (the one provided here) and is NOT prepended to
// ciphertext. Encrypt uses that nonce; Decrypt can read both the legacy and
// per-message-nonce formats to support a staged rollout to safe writes.
//
// NOT RECOMMENDED. This exists purely for backwards compatibility with data
// that was encrypted by an older go-generics release (pre-#18), which stored
// ciphertext as [ciphertext|tag] without a nonce prefix. New callers, and any
// caller that can migrate its persisted data, must not use this option — AES-GCM
// is catastrophically broken under nonce reuse (confidentiality AND authenticity
// fail), so a fixed-nonce encryptor should be treated as read-only whenever
// possible. Encrypting many messages under a single key+nonce with this option
// enabled is a security bug; prefer decrypting legacy rows with this option and
// re-encrypting them using a default (per-call random nonce) encryptor.
//
// The nonce must be exactly NonceLength (12) bytes. Passing a different length
// causes the constructor to return ErrInvalidNonce.
func WithLegacyNonce(nonce []byte) Option {
	return func(o *options) {
		o.legacyNonce = nonce
	}
}

// WithLegacyDecryptNonce reads ciphertext written by pre-#18 go-generics while
// keeping Encrypt on the safe, per-message-random-nonce format. Use this for
// migrating persisted ciphertext without continuing to write fixed-nonce data.
// Both formats are authenticated before plaintext is returned.
//
// All readers must support the new format before enabling new writes; older
// versions of go-generics cannot decrypt ciphertext written in this mode.
//
// On NewWithKeyring it needs WithUnversionedKeyID, which names the key the
// fixed-nonce data was written under.
func WithLegacyDecryptNonce(nonce []byte) Option {
	return func(o *options) {
		o.legacyDecryptNonce = nonce
	}
}

// WithUnversionedKeyID lets a keyring (NewWithKey, NewWithKeyring) also open
// values in the unversioned format, [nonce|ciphertext|tag], that New and
// NewWithPassword write, using the key listed under id. New values are always
// sealed in the versioned envelope.
//
// This is the migration path from NewWithPassword to a keyring: derive the
// existing key with DerivePasswordKey, list it under its own ID, and pass that ID
// here. Unversioned values carry no associated data, so they open whatever
// associated data the caller passes; they become bound once rewritten.
// Remove the option once no unversioned value remains. It cannot be combined
// with WithPlaintextFallback, and NewWithKeyring fails if id is not listed.
func WithUnversionedKeyID(id byte) Option {
	return func(o *options) {
		o.unversionedKeyID = &id
	}
}

// WithPlaintextFallback lets a keyring (NewWithKey, NewWithKeyring) read a
// value that was stored without encryption, by passing it to decode, instead
// of failing. It is for migrating a store whose existing values are
// plaintext: writes are sealed, and plaintext values still read until they
// are rewritten or expire. Remove the option afterwards so that a plaintext
// value is refused.
//
// A value is treated as plaintext only if its first byte is not 0x00, the
// first byte of every envelope; a value that starts with 0x00 but is not a
// valid envelope is an error, never plaintext. decode must therefore be for
// an encoding that never starts with 0x00, such as JSON or text. Use
// IsVersionedEnvelope to tell which values still need sealing.
//
// T must be the type the EncryptorDecryptor is constructed for. The option
// cannot be combined with WithUnversionedKeyID, whose values start with
// random bytes, and New and NewWithPassword refuse it for the same reason.
func WithPlaintextFallback[T any](decode func([]byte) (T, error)) Option {
	return func(o *options) {
		o.plaintextDecoder = decode
	}
}
