package security

// IsEphemeralStore reports whether secrets are kept in memory only (not OS-backed).
func IsEphemeralStore(store SecureCredentialStore) bool {
	_, ok := store.(*MemoryStore)
	return ok
}