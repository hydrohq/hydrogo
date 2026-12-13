package collections

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"
)

var (
	// ErrEncryptionKeyMissing is returned fail-closed when a schema declares encrypted fields
	// without an active KeyProvider.
	ErrEncryptionKeyMissing = errors.New("collections: encryption key provider is required for encrypted fields")
	// ErrDecryptionFailed reports corrupted ciphertext, tampered AAD, or a missing key version.
	ErrDecryptionFailed = errors.New("collections: failed to decrypt field value")
)

const encryptedValuePrefix = "v1:"
const blindIndexPrefix = "_bidx_"

// KeyProvider supplies AES-256 encryption keys and domain-separated HMAC blind-index keys
// keyed by explicit key version identifier.
type KeyProvider interface {
	ActiveKey() (keyID string, encKey []byte, blindKey []byte, err error)
	KeyByID(keyID string) (encKey []byte, blindKey []byte, ok bool)
}

type derivedKeyMaterial struct {
	encKey   []byte
	blindKey []byte
}

// StaticKeyProvider derives isolated 256-bit encryption and blind-index keys per key ID
// from operator-configured secrets.
type StaticKeyProvider struct {
	activeKeyID string
	keys        map[string]derivedKeyMaterial
}

// NewStaticKeyProvider builds a KeyProvider from a map of keyID -> secret (>= 16 bytes each).
func NewStaticKeyProvider(activeKeyID string, keys map[string]string) (*StaticKeyProvider, error) {
	activeKeyID = strings.TrimSpace(activeKeyID)
	if activeKeyID == "" || strings.ContainsAny(activeKeyID, ":\x00 \t\r\n") {
		return nil, errors.New("collections: valid active key_id is required")
	}
	if len(keys) == 0 {
		return nil, errors.New("collections: at least one encryption key is required")
	}
	derived := make(map[string]derivedKeyMaterial, len(keys))
	for id, secret := range keys {
		cleanID := strings.TrimSpace(id)
		if cleanID == "" || strings.ContainsAny(cleanID, ":\x00 \t\r\n") {
			return nil, fmt.Errorf("collections: invalid key id %q", id)
		}
		if len(secret) < 16 {
			return nil, fmt.Errorf("collections: encryption secret for %q must be at least 16 bytes", cleanID)
		}
		encSum := sha256.Sum256([]byte("hydro:enc:v1:" + secret))
		blindSum := sha256.Sum256([]byte("hydro:bidx:v1:" + secret))
		derived[cleanID] = derivedKeyMaterial{
			encKey:   encSum[:],
			blindKey: blindSum[:],
		}
	}
	if _, ok := derived[activeKeyID]; !ok {
		return nil, fmt.Errorf("collections: active key %q missing from key map", activeKeyID)
	}
	return &StaticKeyProvider{activeKeyID: activeKeyID, keys: derived}, nil
}

func (p *StaticKeyProvider) ActiveKey() (string, []byte, []byte, error) {
	if p == nil {
		return "", nil, nil, ErrEncryptionKeyMissing
	}
	mat, ok := p.keys[p.activeKeyID]
	if !ok {
		return "", nil, nil, ErrEncryptionKeyMissing
	}
	return p.activeKeyID, mat.encKey, mat.blindKey, nil
}

func (p *StaticKeyProvider) KeyByID(keyID string) ([]byte, []byte, bool) {
	if p == nil {
		return nil, nil, false
	}
	mat, ok := p.keys[keyID]
	if !ok {
		return nil, nil, false
	}
	return mat.encKey, mat.blindKey, true
}

// BlindIndexShadowKey returns the hidden JSON property name storing the HMAC blind index for fieldID.
func BlindIndexShadowKey(fieldID string) string {
	return blindIndexPrefix + fieldID
}

// HasEncryptedFields reports whether schema declares any encrypted field.
func HasEncryptedFields(schema Schema) bool {
	for _, field := range schema.Fields {
		if field.Encrypted {
			return true
		}
	}
	return false
}

// IsEncryptedValue reports whether raw carries a v1:<key_id>:<ciphertext> envelope.
func IsEncryptedValue(raw string) bool {
	if !strings.HasPrefix(raw, encryptedValuePrefix) {
		return false
	}
	rest := strings.TrimPrefix(raw, encryptedValuePrefix)
	keyID, ct, ok := strings.Cut(rest, ":")
	return ok && keyID != "" && ct != ""
}

// ParseEncryptedKeyID extracts the <key_id> from a v1:<key_id>:<ciphertext> value.
func ParseEncryptedKeyID(raw string) (string, bool) {
	if !strings.HasPrefix(raw, encryptedValuePrefix) {
		return "", false
	}
	rest := strings.TrimPrefix(raw, encryptedValuePrefix)
	keyID, ct, ok := strings.Cut(rest, ":")
	if !ok || keyID == "" || ct == "" {
		return "", false
	}
	return keyID, true
}

// EncryptFieldValue seals plaintext using AES-256-GCM bound to tenant, collection, and field AAD.
func EncryptFieldValue(provider KeyProvider, tenantID, collectionID, fieldID, plaintext string) (string, error) {
	if provider == nil {
		return "", ErrEncryptionKeyMissing
	}
	if IsEncryptedValue(plaintext) {
		return plaintext, nil
	}
	keyID, encKey, _, err := provider.ActiveKey()
	if err != nil {
		return "", err
	}
	if len(encKey) != 32 {
		return "", ErrEncryptionKeyMissing
	}
	block, err := aes.NewCipher(encKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	aad := fieldAAD(tenantID, collectionID, fieldID)
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), aad)
	return encryptedValuePrefix + keyID + ":" + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// DecryptFieldValue opens a v1:<key_id>:<ciphertext> value and verifies tenant/collection/field AAD.
func DecryptFieldValue(provider KeyProvider, tenantID, collectionID, fieldID, stored string) (string, error) {
	if !IsEncryptedValue(stored) {
		return stored, nil
	}
	if provider == nil {
		return "", ErrEncryptionKeyMissing
	}
	rest := strings.TrimPrefix(stored, encryptedValuePrefix)
	keyID, encoded, ok := strings.Cut(rest, ":")
	if !ok || keyID == "" || encoded == "" {
		return "", ErrDecryptionFailed
	}
	encKey, _, found := provider.KeyByID(keyID)
	if !found || len(encKey) != 32 {
		return "", ErrDecryptionFailed
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return "", ErrDecryptionFailed
	}
	block, err := aes.NewCipher(encKey)
	if err != nil {
		return "", ErrDecryptionFailed
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", ErrDecryptionFailed
	}
	nonceSize := gcm.NonceSize()
	if len(raw) < nonceSize {
		return "", ErrDecryptionFailed
	}
	aad := fieldAAD(tenantID, collectionID, fieldID)
	plaintext, err := gcm.Open(nil, raw[:nonceSize], raw[nonceSize:], aad)
	if err != nil {
		return "", ErrDecryptionFailed
	}
	return string(plaintext), nil
}

// ComputeBlindIndex produces a domain-separated HMAC-SHA256 hex digest scoped by tenant,
// collection, field, and key version.
func ComputeBlindIndex(blindKey []byte, tenantID, collectionID, fieldID, keyID, plaintext string) string {
	mac := hmac.New(sha256.New, blindKey)
	_, _ = mac.Write([]byte(tenantID))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(collectionID))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(fieldID))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(keyID))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(strings.ToLower(strings.TrimSpace(plaintext))))
	return hex.EncodeToString(mac.Sum(nil))
}

func fieldAAD(tenantID, collectionID, fieldID string) []byte {
	return []byte(tenantID + "\x00" + collectionID + "\x00" + fieldID)
}

// EncryptRecordData seals every Encrypted field in data and attaches domain-separated
// _bidx_<field> shadow hashes for BlindIndex fields.
func EncryptRecordData(schema Schema, provider KeyProvider, tenantID string, data map[string]any) (map[string]any, error) {
	if !HasEncryptedFields(schema) || len(data) == 0 {
		return data, nil
	}
	if provider == nil {
		return nil, ErrEncryptionKeyMissing
	}
	keyID, _, blindKey, err := provider.ActiveKey()
	if err != nil {
		return nil, err
	}
	out := maps.Clone(data)
	for _, field := range schema.Fields {
		if !field.Encrypted {
			continue
		}
		shadowKey := BlindIndexShadowKey(field.ID)
		delete(out, shadowKey)
		val, exists := out[field.ID]
		if !exists || val == nil {
			continue
		}
		strVal, ok := val.(string)
		if !ok {
			continue
		}
		if strVal == "" {
			continue
		}
		plaintext := strVal
		if IsEncryptedValue(strVal) {
			decrypted, err := DecryptFieldValue(provider, tenantID, schema.ID, field.ID, strVal)
			if err != nil {
				return nil, err
			}
			plaintext = decrypted
		}
		sealed, err := EncryptFieldValue(provider, tenantID, schema.ID, field.ID, plaintext)
		if err != nil {
			return nil, err
		}
		out[field.ID] = sealed
		if field.BlindIndex && len(blindKey) > 0 {
			out[shadowKey] = ComputeBlindIndex(blindKey, tenantID, schema.ID, field.ID, keyID, plaintext)
		}
	}
	return out, nil
}

// DecryptRecordData opens every Encrypted field in data and strips hidden _bidx_* shadow keys.
func DecryptRecordData(schema Schema, provider KeyProvider, tenantID string, data map[string]any) (map[string]any, error) {
	if !HasEncryptedFields(schema) || len(data) == 0 {
		return data, nil
	}
	out := maps.Clone(data)
	for k := range out {
		if strings.HasPrefix(k, blindIndexPrefix) {
			delete(out, k)
		}
	}
	for _, field := range schema.Fields {
		if !field.Encrypted {
			continue
		}
		val, exists := out[field.ID]
		if !exists || val == nil {
			continue
		}
		strVal, ok := val.(string)
		if !ok || !IsEncryptedValue(strVal) {
			continue
		}
		plain, err := DecryptFieldValue(provider, tenantID, schema.ID, field.ID, strVal)
		if err != nil {
			return nil, err
		}
		out[field.ID] = plain
	}
	return out, nil
}

// RotateRecordData re-encrypts any encrypted field not on activeKeyID and updates blind indexes.
// It returns updated data and rotated=true when any field or blind index changed.
func RotateRecordData(schema Schema, provider KeyProvider, tenantID string, data map[string]any) (map[string]any, bool, error) {
	if !HasEncryptedFields(schema) || len(data) == 0 {
		return data, false, nil
	}
	if provider == nil {
		return nil, false, ErrEncryptionKeyMissing
	}
	activeKeyID, _, blindKey, err := provider.ActiveKey()
	if err != nil {
		return nil, false, err
	}
	out := maps.Clone(data)
	rotated := false
	for _, field := range schema.Fields {
		if !field.Encrypted {
			continue
		}
		val, exists := out[field.ID]
		if !exists || val == nil {
			continue
		}
		strVal, ok := val.(string)
		if !ok || strVal == "" {
			continue
		}
		keyID, isEnc := ParseEncryptedKeyID(strVal)
		shadowKey := BlindIndexShadowKey(field.ID)
		if isEnc && keyID == activeKeyID {
			if !field.BlindIndex {
				continue
			}
			// Ensure blind index matches activeKeyID too
			if _, hasShadow := out[shadowKey]; hasShadow {
				continue
			}
		}
		plaintext := strVal
		if isEnc {
			dec, err := DecryptFieldValue(provider, tenantID, schema.ID, field.ID, strVal)
			if err != nil {
				return nil, false, err
			}
			plaintext = dec
		}
		sealed, err := EncryptFieldValue(provider, tenantID, schema.ID, field.ID, plaintext)
		if err != nil {
			return nil, false, err
		}
		out[field.ID] = sealed
		if field.BlindIndex && len(blindKey) > 0 {
			out[shadowKey] = ComputeBlindIndex(blindKey, tenantID, schema.ID, field.ID, activeKeyID, plaintext)
		} else {
			delete(out, shadowKey)
		}
		rotated = true
	}
	return out, rotated, nil
}
