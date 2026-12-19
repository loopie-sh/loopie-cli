package auth

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"github.com/loopie/cli/pkg/account"
	"github.com/loopie/cli/pkg/config"
)

type AuthResolution struct {
	Secret       string `json:"secret"`
	MaskedSecret string `json:"masked_secret"`
	Source       string `json:"source"`
	IsPresent    bool   `json:"is_present"`
	DeviceStatus string `json:"device_status,omitempty"`
	Email        string `json:"email,omitempty"`
}

func readDotEnvSecret(dirs ...string) string {
	dir := "."
	if len(dirs) > 0 && dirs[0] != "" {
		dir = dirs[0]
	}
	envFiles := []string{
		filepath.Join(dir, "loopie.env"),
		filepath.Join(dir, ".loopie.env"),
		filepath.Join(dir, ".env"),
	}
	for _, f := range envFiles {
		file, err := os.Open(f)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if strings.HasPrefix(line, "#") || !strings.Contains(line, "=") {
				continue
			}
			parts := strings.SplitN(line, "=", 2)
			key := strings.TrimSpace(parts[0])
			val := strings.TrimSpace(parts[1])
			val = strings.Trim(val, `"'`)
			if key == "LOOPIE_ACCESS_SECRET" || key == "LOOPIE_MCP_TOKEN" {
				_ = file.Close()
				return val
			}
		}
		_ = file.Close()
	}
	return ""
}

// ResolveSecret checks these sources in order:
//   1. Explicit --secret flag.
//   2. LOOPIE_ACCESS_SECRET or LOOPIE_MCP_TOKEN in the environment.
//   3. Active account in ~/.loopie/credentials, preferring access_secret.
//   4. Legacy config.json.
func ResolveSecret(explicitSecret string, dirs ...string) AuthResolution {
	if explicitSecret != "" {
		return AuthResolution{
			Secret:       explicitSecret,
			MaskedSecret: MaskSecret(explicitSecret),
			Source:       "flag",
			IsPresent:    true,
		}
	}

	envSec := os.Getenv("LOOPIE_ACCESS_SECRET")
	if envSec == "" {
		envSec = os.Getenv("LOOPIE_MCP_TOKEN")
	}
	if envSec != "" {
		return AuthResolution{
			Secret:       envSec,
			MaskedSecret: MaskSecret(envSec),
			Source:       "environment",
			IsPresent:    true,
		}
	}

	// Prefer AccessSecret for the active account.
	entry, err := account.GetCurrentEntry()
	if err == nil && entry != nil {
		if entry.AccessSecret != "" {
			return AuthResolution{
				Secret:       entry.AccessSecret,
				MaskedSecret: MaskSecret(entry.AccessSecret),
				Source:       "account_access_secret",
				IsPresent:    true,
				Email:        entry.Email,
			}
		}
		if entry.DeviceToken != "" {
			return AuthResolution{
				Secret:       entry.DeviceToken,
				MaskedSecret: MaskSecret(entry.DeviceToken),
				Source:       "account_device_token",
				IsPresent:    true,
				DeviceStatus: entry.DeviceTokenStatus,
				Email:        entry.Email,
			}
		}
	}

	// Fall back to legacy config.json.
	gCfg, err := config.GetGlobalConfig()
	if err == nil && gCfg != nil && gCfg.Secret != "" {
		return AuthResolution{
			Secret:       gCfg.Secret,
			MaskedSecret: MaskSecret(gCfg.Secret),
			Source:       "config",
			IsPresent:    true,
			Email:        gCfg.Email,
		}
	}

	return AuthResolution{
		Secret:       "",
		MaskedSecret: "",
		Source:       "none",
		IsPresent:    false,
	}
}

func ResolveAuth(dirs ...string) AuthResolution {
	return ResolveSecret("", dirs...)
}

// SaveSecretToGlobal updates credentials and the legacy configuration.
func SaveSecretToGlobal(secret string, email string, userId string) error {
	// Keep the legacy file compatible.
	gCfg, err := config.GetGlobalConfig()
	if err != nil {
		return err
	}
	gCfg.Secret = secret
	if email != "" {
		gCfg.Email = email
	}
	if userId != "" {
		gCfg.UserID = userId
	}
	if err := config.SaveGlobalConfig(gCfg); err != nil {
		return err
	}
	// Also save the access secret under the account email, if available.
	if email != "" {
		return account.SaveAccessSecret(email, secret, userId)
	}
	return nil
}

func ClearGlobalSecret() error {
	gCfg, err := config.GetGlobalConfig()
	if err != nil {
		return err
	}
	gCfg.Secret = ""
	gCfg.Email = ""
	gCfg.UserID = ""
	gCfg.LastVerifiedAt = 0
	return config.SaveGlobalConfig(gCfg)
}

// ExtractAndSaveEnvSecret stores credentials from loopie.env by role:
//   - LOOPIE_ACCESS_SECRET sets access_secret.
//   - LOOPIE_MCP_TOKEN sets only the pending device token and selects the account.
func ExtractAndSaveEnvSecret(envStr, email string) {
	var accessSecret, mcpToken string
	for _, line := range strings.Split(envStr, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "LOOPIE_ACCESS_SECRET=") {
			accessSecret = strings.Trim(strings.TrimPrefix(line, "LOOPIE_ACCESS_SECRET="), `"' `)
		} else if strings.HasPrefix(line, "LOOPIE_MCP_TOKEN=") {
			mcpToken = strings.Trim(strings.TrimPrefix(line, "LOOPIE_MCP_TOKEN="), `"' `)
		}
	}
	if accessSecret != "" {
		_ = SaveSecretToGlobal(accessSecret, email, "")
	}
	if mcpToken != "" && email != "" {
		if err := account.SaveDeviceToken(email, mcpToken, ""); err == nil {
			_ = account.SwitchAccount(email)
		}
	}
}
