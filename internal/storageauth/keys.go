package storageauth

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"

	"github.com/kewalaka/miniblue/internal/store"
)

// SharedKeyContextKeyPrefix is the store key prefix for ARM-created accounts (data-plane auth).
const SharedKeyContextKeyPrefix = "blob:sharedkeyctx:"

// KeyResolver returns the primary and secondary 64-byte SharedKey secrets for
// an ARM-provisioned storage account, or ok == false when the account has no
// registered ARM keys.
type KeyResolver func(account string) (key1, key2 []byte, ok bool, err error)

// StoreKeyResolver builds a KeyResolver backed by s.
func StoreKeyResolver(s *store.Store) KeyResolver {
	return func(account string) ([]byte, []byte, bool, error) {
		return AccountKeyBytes(s, account)
	}
}

// DeterministicAccountKey returns a stable 64-byte value as base64 (Azure storage key shape).
func DeterministicAccountKey(sub, rg, account, keyID string) string {
	h1 := sha256.Sum256([]byte("miniblue|storage|" + sub + "|" + rg + "|" + account + "|" + keyID))
	h2 := sha256.Sum256([]byte("miniblue|storage|alt|" + sub + "|" + rg + "|" + account + "|" + keyID))
	full := append(h1[:], h2[:]...)
	return base64.StdEncoding.EncodeToString(full)
}

// PersistSharedKeyContext records subscription + resource group for deriving the same keys as listKeys.
func PersistSharedKeyContext(s *store.Store, sub, rg, account string) error {
	return s.Put(SharedKeyContextKeyPrefix+account, sub+"\n"+rg)
}

// DeleteSharedKeyContext removes persisted key context when deleting a storage account.
func DeleteSharedKeyContext(s *store.Store, account string) error {
	_, err := s.Remove(SharedKeyContextKeyPrefix + account)
	return err
}

// SharedKeyContext returns sub and rg if the account was created via ARM.
func SharedKeyContext(s *store.Store, account string) (sub, rg string, ok bool, err error) {
	ctx, ok, err := store.GetAs[string](s, SharedKeyContextKeyPrefix+account)
	if err != nil || !ok {
		return "", "", false, err
	}
	parts := strings.SplitN(ctx, "\n", 2)
	if len(parts) != 2 {
		return "", "", false, nil
	}
	return parts[0], parts[1], true, nil
}

// AccountKeyBytes returns decoded key1 and key2 for HMAC verification.
func AccountKeyBytes(s *store.Store, account string) (key1, key2 []byte, ok bool, err error) {
	sub, rg, ok, err := SharedKeyContext(s, account)
	if err != nil || !ok {
		return nil, nil, false, err
	}
	k1, err := base64.StdEncoding.DecodeString(DeterministicAccountKey(sub, rg, account, "1"))
	if err != nil {
		return nil, nil, false, err
	}
	k2, err := base64.StdEncoding.DecodeString(DeterministicAccountKey(sub, rg, account, "2"))
	if err != nil {
		return nil, nil, false, err
	}
	return k1, k2, true, nil
}
