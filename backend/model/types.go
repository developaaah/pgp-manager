package model

import "time"

type SubkeyInfo struct {
	Fingerprint string
	Algorithm   string
	Usage       []string // values: "certify", "sign", "encrypt" (subset)
	CreatedAt   time.Time
	ExpiresAt   *time.Time // nil = no expiry
	IsRevoked   bool
}

type KeyInfo struct {
	Fingerprint   string
	PrimaryUID    string
	Email         string
	CreatedAt     *time.Time
	Expiry        *time.Time
	Status        string // "valid", "expired", "revoked"
	IsPrivate     bool
	AlreadyExists bool
	Subkeys       []SubkeyInfo
}

type EncryptResult struct {
	Armored string
	Error   string
}

type DecryptResult struct {
	Plaintext string
	SignedBy  string
	Error     string
}

type SignResult struct {
	Armored    string
	OutputPath string
	Error      string
}

type VerifyResult struct {
	Valid    bool
	SignedBy string
	UID      string
	Email    string
	Error    string
}

type AppConfig struct {
	Theme                     string
	PassphraseCacheTTLMinutes int
	KeysDir                   string // resolved path — set to change the storage directory
	CustomKeyservers          []string
	StartInTray               bool
	ClipDetectMessages        bool
	ClipDetectPublicKeys      string // "off" | "unknown" | "all"
	ClipDetectPrivateKeys     string // "off" | "unknown" | "all"
	ClipDetectSignatures      bool
	AutoCopyResults           bool
}

type KeyserverEntry struct {
	Label   string
	URL     string
	BuiltIn bool
}

type FileResult struct {
	OutputPath string
	Error      string
}

type KeyserverResult struct {
	Fingerprint string
	UID         string
	Email       string
}

type KeyImportEntry struct {
	Fingerprint string
	UID         string
	Error       string
}

type MultiImportResult struct {
	Entries []KeyImportEntry
}

type ActionResult struct {
	Action string `json:"action"` // "decrypt-text", "encrypt-text", "sign-text", "verify-text", "import-key"
	Output string `json:"output"`
	Error  string `json:"error"`
}
