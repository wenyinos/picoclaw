package onboard

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/term"

	"github.com/sipeed/picoclaw/cmd/picoclaw/internal"
	"github.com/sipeed/picoclaw/cmd/picoclaw/internal/cliui"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/credential"
	"github.com/sipeed/picoclaw/pkg/fileutil"
)

func onboard(encrypt bool, resetWorkspace bool) {
	configPath := internal.GetConfigPath()

	configExists := false
	if _, err := os.Stat(configPath); err == nil {
		configExists = true
		if encrypt {
			// Only ask for confirmation when *both* config and SSH key already exist,
			// indicating a full re-onboard that would reset the config to defaults.
			sshKeyPath, _ := credential.DefaultSSHKeyPath()
			if _, err := os.Stat(sshKeyPath); err == nil {
				// Both exist — confirm a full reset.
				fmt.Printf("Config already exists at %s\n", configPath)
				fmt.Print("Overwrite config with defaults? (y/n): ")
				var response string
				fmt.Scanln(&response)
				if response != "y" {
					fmt.Println("Aborted.")
					return
				}
				configExists = false // user agreed to reset; treat as fresh
			}
			// Config exists but SSH key is missing — keep existing config, only add SSH key.
		}
	}

	var err error
	if encrypt {
		fmt.Println("\nSet up credential encryption")
		fmt.Println("-----------------------------")
		passphrase, pErr := promptPassphrase()
		if pErr != nil {
			fmt.Printf("Error: %v\n", pErr)
			os.Exit(1)
		}
		// Expose the passphrase to credential.PassphraseProvider (which calls
		// os.Getenv by default) so that SaveConfig can encrypt api_keys.
		// This process is a one-shot CLI tool; the env var is never exposed outside
		// the current process and disappears when it exits.
		os.Setenv(credential.PassphraseEnvVar, passphrase)

		if err = setupSSHKey(); err != nil {
			fmt.Printf("Error generating SSH key: %v\n", err)
			os.Exit(1)
		}
	}

	var cfg *config.Config
	if configExists {
		// Preserve the existing config; UpdateConfig re-reads under the write lock
		// and re-encrypts api_keys with the new passphrase.
		if err := config.UpdateConfig(context.Background(), configPath, func(latest *config.Config) error {
			cfg = latest
			return nil
		}); err != nil {
			fmt.Printf("Error saving config: %v\n", err)
			os.Exit(1)
		}
	} else {
		cfg = config.DefaultConfig()
		if err := config.SaveConfig(configPath, cfg); err != nil {
			fmt.Printf("Error saving config: %v\n", err)
			os.Exit(1)
		}
	}

	workspace := cfg.WorkspacePath()
	if resetWorkspace {
		backupDir, err := resetWorkspaceTemplates(workspace)
		if err != nil {
			fmt.Printf("Error resetting workspace templates: %v\n", err)
		} else if backupDir != "" {
			fmt.Printf("Workspace templates reset. Previous files backed up to %s\n", backupDir)
		}
	} else {
		createWorkspaceTemplates(workspace)
	}

	cliui.PrintOnboardComplete(internal.Logo, encrypt, configPath)
}

// promptPassphrase reads the encryption passphrase twice from the terminal
// (with echo disabled) and returns it. Returns an error if the passphrase is
// empty or if the two inputs do not match.
func promptPassphrase() (string, error) {
	fmt.Print("Enter passphrase for credential encryption: ")
	p1, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	if err != nil {
		return "", fmt.Errorf("reading passphrase: %w", err)
	}
	if len(p1) == 0 {
		return "", fmt.Errorf("passphrase must not be empty")
	}

	fmt.Print("Confirm passphrase: ")
	p2, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	if err != nil {
		return "", fmt.Errorf("reading passphrase confirmation: %w", err)
	}

	if string(p1) != string(p2) {
		return "", fmt.Errorf("passphrases do not match")
	}
	return string(p1), nil
}

// setupSSHKey generates the picoclaw-specific SSH key at ~/.ssh/picoclaw_ed25519.key.
// If the key already exists the user is warned and asked to confirm overwrite.
// Answering anything other than "y" keeps the existing key (not an error).
func setupSSHKey() error {
	keyPath, err := credential.DefaultSSHKeyPath()
	if err != nil {
		return fmt.Errorf("cannot determine SSH key path: %w", err)
	}

	if _, err := os.Stat(keyPath); err == nil {
		fmt.Printf("\n⚠️  WARNING: %s already exists.\n", keyPath)
		fmt.Println("    Overwriting will invalidate any credentials previously encrypted with this key.")
		fmt.Print("    Overwrite? (y/n): ")
		var response string
		fmt.Scanln(&response)
		if response != "y" {
			fmt.Println("Keeping existing SSH key.")
			return nil
		}
	}

	if err := credential.GenerateSSHKey(keyPath); err != nil {
		return err
	}
	fmt.Printf("SSH key generated: %s\n", keyPath)
	return nil
}

func createWorkspaceTemplates(workspace string) {
	err := copyEmbeddedToTarget(workspace)
	if err != nil {
		fmt.Printf("Error copying workspace templates: %v\n", err)
	}
}

func copyEmbeddedToTarget(targetDir string) error {
	_, err := copyEmbeddedTemplates(targetDir, false)
	return err
}

func resetWorkspaceTemplates(targetDir string) (string, error) {
	return copyEmbeddedTemplates(targetDir, true)
}

type embeddedTemplateFile struct {
	relPath string
	data    []byte
}

func collectEmbeddedTemplates() ([]embeddedTemplateFile, error) {
	var files []embeddedTemplateFile
	err := fs.WalkDir(embeddedFiles, "workspace", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		relPath, err := filepath.Rel("workspace", path)
		if err != nil {
			return fmt.Errorf("Failed to get relative path for %s: %v", path, err)
		}
		relPath = filepath.ToSlash(relPath)
		if relPath == "AGENTS.md" || relPath == "IDENTITY.md" {
			return nil
		}
		data, err := embeddedFiles.ReadFile(path)
		if err != nil {
			return fmt.Errorf("Failed to read embedded file %s: %w", path, err)
		}
		files = append(files, embeddedTemplateFile{relPath: relPath, data: data})
		return nil
	})
	return files, err
}

func copyEmbeddedTemplates(targetDir string, reset bool) (string, error) {
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", fmt.Errorf("Failed to create target directory: %w", err)
	}

	files, err := collectEmbeddedTemplates()
	if err != nil {
		return "", err
	}

	legacyAgentsPath := filepath.Join(targetDir, "AGENTS.md")
	_, legacyStatErr := os.Stat(legacyAgentsPath)
	hasLegacyAgents := legacyStatErr == nil
	if legacyStatErr != nil && !os.IsNotExist(legacyStatErr) {
		return "", fmt.Errorf("Failed to inspect legacy AGENTS.md: %w", legacyStatErr)
	}

	backupDir := ""
	backupExisting := func(srcPath string) error {
		info, statErr := os.Stat(srcPath)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				return nil
			}
			return statErr
		}
		if info.IsDir() {
			return nil
		}
		if backupDir == "" {
			backupDir = filepath.Join(targetDir, fmt.Sprintf(".onboard-backup-%d", time.Now().UnixNano()))
			if err := os.MkdirAll(backupDir, 0o700); err != nil {
				backupDir = ""
				return err
			}
		}
		relPath, err := filepath.Rel(targetDir, srcPath)
		if err != nil {
			return err
		}
		destPath := filepath.Join(backupDir, relPath)
		if err := os.MkdirAll(filepath.Dir(destPath), 0o700); err != nil {
			return err
		}
		data, err := os.ReadFile(srcPath)
		if err != nil {
			return err
		}
		return os.WriteFile(destPath, data, info.Mode().Perm())
	}

	if reset {
		if hasLegacyAgents {
			if err := backupExisting(legacyAgentsPath); err != nil {
				return backupDir, fmt.Errorf("Failed to back up %s: %w", legacyAgentsPath, err)
			}
		}
		identityPath := filepath.Join(targetDir, "IDENTITY.md")
		if _, statErr := os.Stat(identityPath); statErr == nil {
			if err := backupExisting(identityPath); err != nil {
				return backupDir, fmt.Errorf("Failed to back up %s: %w", identityPath, err)
			}
		}
	}

	for _, file := range files {
		// Keep an existing legacy AGENTS.md definition active unless an
		// explicit reset was requested.
		if !reset && file.relPath == "AGENT.md" && hasLegacyAgents {
			continue
		}
		targetPath := filepath.Join(targetDir, filepath.FromSlash(file.relPath))
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
			return backupDir, fmt.Errorf("Failed to create directory %s: %w", filepath.Dir(targetPath), err)
		}
		if reset {
			if err := backupExisting(targetPath); err != nil {
				return backupDir, fmt.Errorf("Failed to back up %s: %w", targetPath, err)
			}
			if err := fileutil.WriteFileAtomic(targetPath, file.data, 0o644); err != nil {
				return backupDir, fmt.Errorf("Failed to write file %s: %w", targetPath, err)
			}
			continue
		}
		if err := writeNewTemplateFile(targetPath, file.data); err != nil {
			if errors.Is(err, fs.ErrExist) {
				continue
			}
			return backupDir, fmt.Errorf("Failed to write file %s: %w", targetPath, err)
		}
	}

	return backupDir, nil
}

func writeNewTemplateFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	created := true
	defer func() {
		if created {
			_ = f.Close()
			_ = os.Remove(path)
		}
	}()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	created = false
	return nil
}
