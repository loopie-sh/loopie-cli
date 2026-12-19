package account

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/loopie/cli/pkg/config"
)

// AccountEntry keeps access credentials and device tokens separate.
type AccountEntry struct {
	Email                 string `json:"email"`
	UserID                string `json:"user_id,omitempty"`
	DeviceToken           string `json:"device_token,omitempty"`
	DeviceTokenStatus     string `json:"device_token_status,omitempty"`
	AccessSecret          string `json:"access_secret,omitempty"`
	DeviceTokenUpdatedAt  string `json:"device_token_updated_at,omitempty"`
	AccessSecretUpdatedAt string `json:"access_secret_updated_at,omitempty"`
}

// AccountsRegistry stores credentials for multiple accounts.
type AccountsRegistry struct {
	Schema         string                   `json:"$schema,omitempty"`
	Version        string                   `json:"version"`
	CurrentAccount string                   `json:"current_account"`
	Accounts       map[string]*AccountEntry `json:"accounts"`
}

const credentialsFileName = "credentials"
const legacyAccountsFileName = "accounts.json"

const (
	DeviceStatusPendingActivation = "pending_activation"
	DeviceStatusApproved          = "approved"
	DeviceStatusExpired           = "expired"
)

var mu sync.Mutex

func accountsFilePath() string {
	return filepath.Join(config.GetGlobalConfigDir(), credentialsFileName)
}

func accountsLockPath() string {
	return filepath.Join(config.GetGlobalConfigDir(), credentialsFileName+".lock")
}

// Load reads credentials, migrating accounts.json or config.json if necessary.
func Load() (*AccountsRegistry, error) {
	var reg *AccountsRegistry
	err := withFileLock(accountsLockPath(), &mu, func() error {
		var lErr error
		reg, lErr = loadUnlocked()
		return lErr
	})
	return reg, err
}

func loadUnlocked() (*AccountsRegistry, error) {
	credPath := accountsFilePath()
	legacyPath := filepath.Join(config.GetGlobalConfigDir(), legacyAccountsFileName)

	data, err := os.ReadFile(credPath)
	if err != nil {
		if os.IsNotExist(err) {
			// Try the older accounts.json first.
			if legacyData, lErr := os.ReadFile(legacyPath); lErr == nil {
				var reg AccountsRegistry
				if jErr := json.Unmarshal(legacyData, &reg); jErr == nil {
					if reg.Accounts == nil {
						reg.Accounts = make(map[string]*AccountEntry)
					}
					normalizeRegistryEmails(&reg)
					// Write credentials with mode 0600 before removing the legacy file.
					if sErr := saveUnlocked(&reg); sErr == nil {
						_ = os.Remove(legacyPath)
					}
					return &reg, nil
				}
			}

			// Otherwise migrate the single-account config.
			reg := &AccountsRegistry{
				Version:  "1.0.0",
				Accounts: make(map[string]*AccountEntry),
			}
			migrateFromLegacy(reg)
			normalizeRegistryEmails(reg)
			return reg, nil
		}
		return nil, err
	}
	var reg AccountsRegistry
	if err := json.Unmarshal(data, &reg); err != nil {
		return nil, err
	}
	if reg.Accounts == nil {
		reg.Accounts = make(map[string]*AccountEntry)
	}
	normalizeRegistryEmails(&reg)
	return &reg, nil
}

// migrateFromLegacy imports the email and secret from config.json.
func migrateFromLegacy(reg *AccountsRegistry) {
	gCfg, err := config.GetGlobalConfig()
	if err != nil || gCfg == nil || gCfg.Secret == "" || gCfg.Email == "" {
		return
	}
	entry := &AccountEntry{
		Email:                 gCfg.Email,
		UserID:                gCfg.UserID,
		AccessSecret:          gCfg.Secret,
		AccessSecretUpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	reg.Accounts[gCfg.Email] = entry
	reg.CurrentAccount = gCfg.Email
	// Remove the old secret but preserve account metadata.
	gCfg.Secret = ""
	_ = config.SaveGlobalConfig(gCfg)
	// Persist the registry.
	_ = saveUnlocked(reg)
}

// Save locks across processes and atomically renames the temporary file.
func Save(reg *AccountsRegistry) error {
	return withFileLock(accountsLockPath(), &mu, func() error {
		return saveUnlocked(reg)
	})
}

func saveUnlocked(reg *AccountsRegistry) error {
	if reg.Version == "" {
		reg.Version = "1.0.0"
	}
	normalizeRegistryEmails(reg)
	data, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(accountsFilePath(), data, 0600)
}

func normalizeDeviceStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "pending", DeviceStatusPendingActivation:
		return DeviceStatusPendingActivation
	case DeviceStatusApproved:
		return DeviceStatusApproved
	case DeviceStatusExpired:
		return DeviceStatusExpired
	default:
		return strings.TrimSpace(status)
	}
}

func normalizeRegistryEmails(reg *AccountsRegistry) {
	if reg == nil {
		return
	}
	if reg.Accounts == nil {
		reg.Accounts = make(map[string]*AccountEntry)
		return
	}
	normalized := make(map[string]*AccountEntry, len(reg.Accounts))
	for k, v := range reg.Accounts {
		cleanK := strings.ToLower(strings.TrimSpace(k))
		if cleanK == "" {
			continue
		}
		if v != nil {
			v.Email = strings.ToLower(strings.TrimSpace(v.Email))
			if v.Email == "" {
				v.Email = cleanK
			}
			v.DeviceTokenStatus = normalizeDeviceStatus(v.DeviceTokenStatus)
		}
		if existing, ok := normalized[cleanK]; ok && existing != nil && v != nil {
			if v.AccessSecret != "" {
				existing.AccessSecret = v.AccessSecret
				existing.AccessSecretUpdatedAt = v.AccessSecretUpdatedAt
			}
			if v.DeviceToken != "" {
				existing.DeviceToken = v.DeviceToken
				existing.DeviceTokenStatus = normalizeDeviceStatus(v.DeviceTokenStatus)
				existing.DeviceTokenUpdatedAt = v.DeviceTokenUpdatedAt
			}
			if v.UserID != "" {
				existing.UserID = v.UserID
			}
		} else {
			normalized[cleanK] = v
		}
	}
	reg.Accounts = normalized
	if reg.CurrentAccount != "" {
		reg.CurrentAccount = strings.ToLower(strings.TrimSpace(reg.CurrentAccount))
	}
}

// GetCurrentEntry returns the active account.
func GetCurrentEntry() (*AccountEntry, error) {
	reg, err := Load()
	if err != nil {
		return nil, err
	}
	if reg.CurrentAccount == "" || len(reg.Accounts) == 0 {
		return nil, nil
	}
	return reg.Accounts[reg.CurrentAccount], nil
}

// SaveDeviceToken leaves the access secret unchanged.
func SaveDeviceToken(email, token, userID string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	return withFileLock(accountsLockPath(), &mu, func() error {
		reg, err := loadUnlocked()
		if err != nil {
			return err
		}
		entry := reg.Accounts[email]
		if entry == nil {
			entry = &AccountEntry{Email: email}
			reg.Accounts[email] = entry
		}
		entry.DeviceToken = token
		entry.DeviceTokenStatus = DeviceStatusPendingActivation
		entry.DeviceTokenUpdatedAt = time.Now().UTC().Format(time.RFC3339)
		if userID != "" {
			entry.UserID = userID
		}
		if reg.CurrentAccount == "" {
			reg.CurrentAccount = email
		}
		return saveUnlocked(reg)
	})
}

// SetDeviceTokenStatus records whether a device is pending, approved, or expired.
func SetDeviceTokenStatus(email, status string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	status = normalizeDeviceStatus(status)
	return withFileLock(accountsLockPath(), &mu, func() error {
		reg, err := loadUnlocked()
		if err != nil {
			return err
		}
		entry := reg.Accounts[email]
		if entry == nil {
			return &AccountNotFoundError{Email: email}
		}
		entry.DeviceTokenStatus = status
		return saveUnlocked(reg)
	})
}

// SaveAccessSecret leaves the device token unchanged.
func SaveAccessSecret(email, secret, userID string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	return withFileLock(accountsLockPath(), &mu, func() error {
		reg, err := loadUnlocked()
		if err != nil {
			return err
		}
		entry := reg.Accounts[email]
		if entry == nil {
			entry = &AccountEntry{Email: email}
			reg.Accounts[email] = entry
		}
		entry.AccessSecret = secret
		entry.AccessSecretUpdatedAt = time.Now().UTC().Format(time.RFC3339)
		if userID != "" {
			entry.UserID = userID
		}
		if reg.CurrentAccount == "" {
			reg.CurrentAccount = email
		}
		return saveUnlocked(reg)
	})
}

// SwitchAccount selects the active account.
func SwitchAccount(email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	return withFileLock(accountsLockPath(), &mu, func() error {
		reg, err := loadUnlocked()
		if err != nil {
			return err
		}
		if _, ok := reg.Accounts[email]; !ok {
			return &AccountNotFoundError{Email: email}
		}
		reg.CurrentAccount = email
		return saveUnlocked(reg)
	})
}

// RemoveAccount clears only device credentials when deviceOnly is true.
func RemoveAccount(email string, deviceOnly bool) error {
	email = strings.ToLower(strings.TrimSpace(email))
	err := withFileLock(accountsLockPath(), &mu, func() error {
		reg, err := loadUnlocked()
		if err != nil {
			return err
		}
		entry, ok := reg.Accounts[email]
		if !ok {
			return &AccountNotFoundError{Email: email}
		}
		if deviceOnly {
			entry.DeviceToken = ""
			entry.DeviceTokenStatus = ""
			entry.DeviceTokenUpdatedAt = ""
		} else {
			delete(reg.Accounts, email)
			if reg.CurrentAccount == email {
				reg.CurrentAccount = ""
			}
		}
		return saveUnlocked(reg)
	})
	if err == nil && !deviceOnly {
		_ = ClearCachedAppsForAccount(email)
	}
	return err
}

// LogoutCurrent removes the current active account credential and clears CurrentAccount without switching to another account.
func LogoutCurrent() error {
	var removedEmail string
	err := withFileLock(accountsLockPath(), &mu, func() error {
		reg, err := loadUnlocked()
		if err != nil {
			return err
		}
		if reg.CurrentAccount != "" {
			removedEmail = reg.CurrentAccount
			delete(reg.Accounts, reg.CurrentAccount)
			reg.CurrentAccount = ""
		}
		return saveUnlocked(reg)
	})
	if err == nil && removedEmail != "" {
		_ = ClearCachedAppsForAccount(removedEmail)
	}
	return err
}

// ClearAll removes all stored accounts from credentials and cleans up legacy accounts.json if present.
func ClearAll() error {
	err := withFileLock(accountsLockPath(), &mu, func() error {
		reg := &AccountsRegistry{
			Version:        "1.0.0",
			CurrentAccount: "",
			Accounts:       make(map[string]*AccountEntry),
		}
		if err := saveUnlocked(reg); err != nil {
			return err
		}
		legacyPath := filepath.Join(config.GetGlobalConfigDir(), legacyAccountsFileName)
		if err := os.Remove(legacyPath); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	})
	if err == nil {
		_ = ClearCachedApps()
	}
	return err
}

// AccountNotFoundError indicates a missing account.
type AccountNotFoundError struct {
	Email string
}

func (e *AccountNotFoundError) Error() string {
	return "account not found: " + e.Email
}
