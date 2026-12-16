package encryption

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/pbkdf2"

	"github.com/zendesk/go-generics/serialize"
)

const MinSaltLength = 16
const NonceLength = 12
const MinIterations = 100_000

var ErrSaltTooShort = errors.New("salt too short")

// ErrInvalidNonce is returned when a caller supplies a fixed legacy nonce via
// WithLegacyNonce whose length is not NonceLength. The default (no legacy nonce)
// path generates nonces internally and never returns this error.
var ErrInvalidNonce = errors.New("invalid nonce length")
var ErrIterationsTooLow = errors.New("iterations too low")
var ErrCiphertextTooShort = errors.New("ciphertext too short")

// ErrAssociatedDataUnsupported is returned when associated data is passed to an
// encryptor that writes or reads only the unversioned format (New,
// NewWithPassword). That format has no version marker, so a reader could not
// tell a bound ciphertext from an unbound one. Use NewWithKey or
// NewWithKeyring, whose versioned envelope carries associated data.
var ErrAssociatedDataUnsupported = errors.New("associated data requires the versioned envelope format")

// ErrIncompatibleOptions is returned when a constructor is given options that
// cannot be combined, or that do not apply to that constructor.
var ErrIncompatibleOptions = errors.New("incompatible encryption options")

// EncryptorDecryptor encrypts and decrypts values of type T with AES-256-GCM.
//
// It writes one of two wire formats, chosen by its constructor:
//
//   - The unversioned format, [nonce|ciphertext|tag], written by New and
//     NewWithPassword. It carries no key ID and no associated data.
//   - The versioned envelope, written by NewWithKey and NewWithKeyring. It
//     carries a format version and a key ID, and authenticates both together
//     with any caller-supplied associated data. See NewWithKeyring.
type EncryptorDecryptor[T any] struct {
	// keys holds the versioned-envelope keys by key ID. It is nil for
	// encryptors that use only the unversioned format (New, NewWithPassword).
	keys map[byte]cipher.AEAD
	// active is the key ID new envelopes are sealed under. Zero means no
	// envelope writes: either an unversioned-format encryptor, or an open-only
	// keyring.
	active byte

	// aesgcm is the key for the unversioned format. It is nil when that format
	// is neither written nor read.
	aesgcm cipher.AEAD
	// legacyNonce selects pre-#18 fixed-nonce writes (no nonce prefix).
	// Decrypt can read both the old and new formats during a staged rollout.
	legacyNonce []byte
	// legacyDecryptNonce is only tried after authenticated decryption with the
	// per-message nonce fails; Encrypt always uses a fresh nonce in this mode.
	legacyDecryptNonce []byte

	// plaintext decodes a value that is not sealed, when the caller opted in
	// with WithPlaintextFallback.
	plaintext func([]byte) (T, error)
}

func validateSalt(salt []byte) error {
	if len(salt) < MinSaltLength {
		return fmt.Errorf("%w: must be at least %d bytes, got %d", ErrSaltTooShort, MinSaltLength, len(salt))
	}
	return nil
}

func validateIterations(iterations int) error {
	if iterations < MinIterations {
		return fmt.Errorf("%w: must be at least %d, got %d", ErrIterationsTooLow, MinIterations, iterations)
	}
	return nil
}

// validateParameterSanity enforces the absolute minimum constraints that must
// hold regardless of WithAllowLegacyParameters. pbkdf2.Key does not validate
// its inputs and produces meaningless / trivially-derived keys when iterations
// is non-positive or salt is empty, so these checks are *not* opt-out-able.
func validateParameterSanity(salt []byte, iterations int) error {
	if iterations <= 0 {
		return fmt.Errorf("%w: must be greater than 0, got %d", ErrIterationsTooLow, iterations)
	}
	if len(salt) == 0 {
		return fmt.Errorf("%w: must not be empty", ErrSaltTooShort)
	}
	return nil
}

func validateLegacyNonces(cfg options) error {
	if cfg.legacyNonce != nil && len(cfg.legacyNonce) != NonceLength {
		return fmt.Errorf("%w: must be exactly %d bytes, got %d", ErrInvalidNonce, NonceLength, len(cfg.legacyNonce))
	}
	if cfg.legacyDecryptNonce != nil && len(cfg.legacyDecryptNonce) != NonceLength {
		return fmt.Errorf("%w: must be exactly %d bytes, got %d", ErrInvalidNonce, NonceLength, len(cfg.legacyDecryptNonce))
	}
	if cfg.legacyNonce != nil && cfg.legacyDecryptNonce != nil {
		// Message kept exactly as released; callers may match on it.
		return fmt.Errorf("WithLegacyNonce and WithLegacyDecryptNonce cannot be combined")
	}
	return nil
}

// DeriveKey derives a 32-byte AES-256 key from password with PBKDF2-SHA256,
// exactly as NewWithPassword does, applying the same salt and iteration
// validation (and the same WithAllowLegacyParameters opt-out; other options
// are ignored).
//
// Use it to move data written by NewWithPassword onto a keyring: list the
// derived key under its own key ID and pass WithUnversionedKeyID for that ID,
// so records already written keep reading while new writes use the envelope.
// A key that is already high-entropy (for example 32 bytes from crypto/rand)
// gains nothing from PBKDF2; pass it to NewWithKey or NewWithKeyring directly.
func DeriveKey(password, salt []byte, iterations int, opts ...Option) ([]byte, error) {
	if err := validateDerivationParameters(salt, iterations, resolveOptions(opts...)); err != nil {
		return nil, err
	}
	return pbkdf2.Key(password, salt, iterations, KeyLength, sha256.New), nil
}

func validateDerivationParameters(salt []byte, iterations int, cfg options) error {
	if err := validateParameterSanity(salt, iterations); err != nil {
		return err
	}
	if !cfg.allowLegacyParameters {
		if err := validateIterations(iterations); err != nil {
			return err
		}
		if err := validateSalt(salt); err != nil {
			return err
		}
	}
	return nil
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("error creating new cipher: %w", err)
	}

	aesgcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("error creating new GCM: %w", err)
	}
	return aesgcm, nil
}

// validateUnversioned checks everything New and NewWithPassword accept, in the
// order the released constructors checked it, before any key material or
// entropy is touched. Checks for options added later come last, so a released
// configuration fails with the same error as before.
func validateUnversioned(salt []byte, iterations int, cfg options) error {
	if err := validateDerivationParameters(salt, iterations, cfg); err != nil {
		return err
	}
	if err := validateLegacyNonces(cfg); err != nil {
		return err
	}
	if cfg.unversionedKeyID != nil {
		return fmt.Errorf("%w: WithUnversionedKeyID applies only to NewWithKey and NewWithKeyring", ErrIncompatibleOptions)
	}
	if cfg.plaintextDecoder != nil {
		// The unversioned format starts with a random nonce, so nothing tells
		// it apart from a plaintext value.
		return fmt.Errorf("%w: WithPlaintextFallback requires the versioned envelope (NewWithKey or NewWithKeyring)", ErrIncompatibleOptions)
	}
	return nil
}

// newUnversioned builds an encryptor that writes and reads the unversioned
// format, with the key derived from password. cfg must already be validated.
func newUnversioned[T any](password, salt []byte, iterations int, cfg options) (*EncryptorDecryptor[T], error) {
	aesgcm, err := newAEAD(pbkdf2.Key(password, salt, iterations, KeyLength, sha256.New))
	if err != nil {
		return nil, err
	}

	return &EncryptorDecryptor[T]{aesgcm: aesgcm, legacyNonce: bytes.Clone(cfg.legacyNonce), legacyDecryptNonce: bytes.Clone(cfg.legacyDecryptNonce)}, nil
}

// New creates a new EncryptorDecryptor instance with a random password.
// A fresh random nonce is generated for each Encrypt call and prepended to the ciphertext.
//
// The password is 2048 random bytes drawn when New is called, and it is never
// exposed. Ciphertext from one instance therefore cannot be decrypted by any
// other instance: not after a process restart, and not on another replica.
// Use New only for data that lives no longer than the instance, such as an
// in-process cache. For anything persisted or shared between processes, use
// NewWithKey or NewWithKeyring with a key from your secret store (or
// NewWithPassword when the secret is a password rather than a random key).
//
// Pass WithAllowLegacyParameters to bypass salt-length and iteration-count
// validation; see that option's documentation for when it is appropriate.
// Pass WithLegacyNonce only to read ciphertext written by pre-#18 go-generics;
// see that option's documentation for the security implications.
func New[T any](salt []byte, iterations int, opts ...Option) (*EncryptorDecryptor[T], error) {
	cfg := resolveOptions(opts...)
	if err := validateUnversioned(salt, iterations, cfg); err != nil {
		return nil, err
	}

	password := make([]byte, 2048)
	if _, err := io.ReadFull(rand.Reader, password); err != nil {
		return nil, fmt.Errorf("error generating password: %w", err)
	}

	return newUnversioned[T](password, salt, iterations, cfg)
}

// NewWithPassword creates a new EncryptorDecryptor instance with a specified password. Use this if
// you intend to persist whatever is encrypted and the secret is a password. A fresh random nonce is
// generated for each Encrypt call and prepended to the ciphertext.
//
// The key is derived with PBKDF2, so every process that must read the data needs the same password,
// salt and iteration count. When the secret is already a high-entropy key, NewWithKey and
// NewWithKeyring skip PBKDF2, and their versioned envelope adds key rotation and associated data,
// which this format cannot carry. Switching an existing deployment to them changes what is written;
// see NewWithKeyring and WithUnversionedKeyID for the rollout.
//
// Pass WithAllowLegacyParameters to bypass salt-length and iteration-count
// validation; see that option's documentation for when it is appropriate.
// Pass WithLegacyNonce only to read ciphertext written by pre-#18 go-generics;
// see that option's documentation for the security implications.
func NewWithPassword[T any](password, salt []byte, iterations int, opts ...Option) (*EncryptorDecryptor[T], error) {
	cfg := resolveOptions(opts...)
	if err := validateUnversioned(salt, iterations, cfg); err != nil {
		return nil, err
	}
	return newUnversioned[T](password, salt, iterations, cfg)
}

// Deprecated: NewWithPasswordNonce is replaced by NewWithPassword. Nonces are now generated
// per-Encrypt call and prepended to the ciphertext. The nonce parameter is accepted only for
// API compatibility, is completely ignored, and is not validated (any value, including nil, is
// accepted and unused).
//
// To decrypt ciphertext written by pre-#18 go-generics (fixed-nonce, no prefix wire format),
// callers must pass WithLegacyNonce(theirNonce) explicitly.
func NewWithPasswordNonce[T any](password, _ /*nonce*/, salt []byte, iterations int, opts ...Option) (*EncryptorDecryptor[T], error) {
	return NewWithPassword[T](password, salt, iterations, opts...)
}

// Encrypt encrypts value with no associated data.
func (e *EncryptorDecryptor[T]) Encrypt(value T) ([]byte, error) {
	return e.encrypt(value, nil)
}

// Decrypt decrypts ciphertext written with no associated data.
func (e *EncryptorDecryptor[T]) Decrypt(ciphertext []byte) (T, error) {
	return e.decrypt(ciphertext, nil)
}

// EncryptWithAssociatedData encrypts value with e and binds the result to
// associatedData: DecryptWithAssociatedData succeeds only when given the same
// associatedData. Bind a ciphertext to where it is stored (for example its
// storage key), so that bytes copied to another location fail to decrypt
// instead of being accepted as that location's value. associatedData is
// authenticated, not encrypted, and is not stored in the ciphertext.
//
// It is a function rather than a method so that the method set of
// EncryptorDecryptor stays as released. With empty associatedData it is
// e.Encrypt(value).
//
// Associated data needs the versioned envelope: an encryptor from New or
// NewWithPassword returns ErrAssociatedDataUnsupported when associatedData is
// not empty. An open-only keyring returns ErrNoActiveKey.
func EncryptWithAssociatedData[T any](e *EncryptorDecryptor[T], value T, associatedData []byte) ([]byte, error) {
	return e.encrypt(value, associatedData)
}

// DecryptWithAssociatedData decrypts ciphertext that EncryptWithAssociatedData
// bound to associatedData. It fails with ErrAuthenticationFailed when
// associatedData differs from the value used to encrypt, which is what a
// ciphertext moved to another location looks like. With empty associatedData
// it is e.Decrypt(ciphertext).
//
// Values in the unversioned format carry no associated data. A keyring
// configured with WithUnversionedKeyID still opens them whatever
// associatedData is given, so they are not bound until rewritten; an
// encryptor from New or NewWithPassword returns ErrAssociatedDataUnsupported
// when associatedData is not empty.
func DecryptWithAssociatedData[T any](e *EncryptorDecryptor[T], ciphertext, associatedData []byte) (T, error) {
	return e.decrypt(ciphertext, associatedData)
}

func (e *EncryptorDecryptor[T]) encrypt(value T, associatedData []byte) ([]byte, error) {
	w := wrapper[T]{T: value}

	// Serialize before touching e, as the released Encrypt did, so a value
	// that cannot be serialized reports that error whatever e is.
	plaintext, err := serialize.NewSerializer[wrapper[T]]().FromDynamicType(w).ToBytes()
	if err != nil {
		return nil, err
	}

	if e.keys != nil {
		if e.active == 0 {
			return nil, ErrNoActiveKey
		}
		return e.sealEnvelope(plaintext, associatedData)
	}
	if len(associatedData) > 0 {
		return nil, ErrAssociatedDataUnsupported
	}

	if e.legacyNonce != nil {
		// Legacy wire format: fixed nonce, not prepended. Produces [ciphertext|tag].
		return e.aesgcm.Seal(nil, e.legacyNonce, plaintext, nil), nil
	}

	nonce := make([]byte, e.aesgcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("error generating nonce: %w", err)
	}

	// Seal appends ciphertext+tag to the first argument (nonce), producing [nonce|ciphertext|tag]
	return e.aesgcm.Seal(nonce, nonce, plaintext, nil), nil
}

func (e *EncryptorDecryptor[T]) decrypt(ciphertext, associatedData []byte) (T, error) {
	var t T

	if e.keys == nil && len(associatedData) > 0 {
		return t, ErrAssociatedDataUnsupported
	}

	var decryptedBytes []byte
	var err error
	switch {
	case e.keys == nil:
		decryptedBytes, err = e.openUnversioned(ciphertext)
	case IsEnvelope(ciphertext):
		decryptedBytes, err = e.openEnvelope(ciphertext, associatedData)
		if err != nil && e.aesgcm != nil {
			// A value in the unversioned format starts with a random nonce,
			// which matches the envelope marker about once in 2^16 values. Only
			// an authenticated open in that format is accepted instead.
			if unversioned, unversionedErr := e.openUnversioned(ciphertext); unversionedErr == nil {
				decryptedBytes, err = unversioned, nil
			}
		}
	case e.aesgcm != nil:
		decryptedBytes, err = e.openUnversioned(ciphertext)
	case e.plaintext != nil && (len(ciphertext) == 0 || ciphertext[0] != envelopeMarker):
		return e.plaintext(ciphertext)
	default:
		return t, fmt.Errorf("%w: not a versioned envelope", ErrMalformedCiphertext)
	}
	if err != nil {
		return t, err
	}

	w := wrapper[T]{T: t}

	result, err := serialize.NewSerializer[wrapper[T]]().FromBytes(decryptedBytes).ToDynamicType(serialize.Reflect, w)

	// Convert to wrapper[T]. As released, a deserialization error is returned
	// together with whatever value decoding produced (for example fields a
	// custom GobDecode set before failing).
	converted, ok := result.(wrapper[T])
	if !ok {
		return t, fmt.Errorf("error converting result to type T")
	}

	return converted.T, err
}

// openUnversioned opens the unversioned format, [nonce|ciphertext|tag], and,
// when a legacy nonce is configured, the pre-#18 fixed-nonce [ciphertext|tag].
func (e *EncryptorDecryptor[T]) openUnversioned(ciphertext []byte) ([]byte, error) {
	var decryptedBytes []byte
	var err error
	nonceSize := e.aesgcm.NonceSize()
	if len(ciphertext) >= nonceSize+e.aesgcm.Overhead() {
		decryptedBytes, err = e.aesgcm.Open(nil, ciphertext[:nonceSize], ciphertext[nonceSize:], nil)
	}
	legacyNonce := e.legacyDecryptNonce
	if e.legacyNonce != nil {
		legacyNonce = e.legacyNonce
	}
	if legacyNonce != nil && decryptedBytes == nil && len(ciphertext) >= e.aesgcm.Overhead() {
		decryptedBytes, err = e.aesgcm.Open(nil, legacyNonce, ciphertext, nil)
	}
	if decryptedBytes == nil && err == nil {
		minLen := nonceSize + e.aesgcm.Overhead()
		if legacyNonce != nil {
			minLen = e.aesgcm.Overhead()
		}
		return nil, fmt.Errorf("%w: expected at least %d bytes, got %d", ErrCiphertextTooShort, minLen, len(ciphertext))
	}
	if err != nil {
		return nil, fmt.Errorf("error decrypting ciphertext: %w", err)
	}
	return decryptedBytes, nil
}

type wrapper[T any] struct {
	T T
}
