package backup

// Backup agent modes (GTW-BKP-06).
const (
	AgentModeBackup  = "backup"
	AgentModeRestore = "restore"
)

// AgentReport is the JSON the backup agent writes to its termination message
// (GTW-BKP-06). It carries no secret material: only counts, sizes, digests,
// the wrapped data key, and the name of a failed check.
type AgentReport struct {
	Mode             string `json:"mode"`
	EntryCount       int64  `json:"entry_count"`
	Size             int64  `json:"size,omitempty"`
	SHA256           string `json:"sha256,omitempty"`
	CiphertextSize   int64  `json:"ciphertext_size,omitempty"`
	CiphertextSHA256 string `json:"ciphertext_sha256,omitempty"`
	WrappedKey       string `json:"wrapped_key,omitempty"`
	EntriesWritten   int64  `json:"entries_written,omitempty"`
	// FailedCheck names the check that failed (for example "ciphertext sha256",
	// "gcm tag", "plaintext sha256", "entry count", "vault login"). Empty on
	// success.
	FailedCheck string `json:"failed_check,omitempty"`
	// Error is a short, secret-free description of the failure.
	Error string `json:"error,omitempty"`
}

// AgentExpectation is what the controller tells a restore-mode agent to verify
// before it writes any entry (GTW-BKP-06 step 3).
type AgentExpectation struct {
	CiphertextSize   int64
	CiphertextSHA256 string
	SHA256           string
	EntryCount       int64
	WrappedKey       string
}
