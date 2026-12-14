// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package storage

import (
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// ErrSocketInUse indicates that an agent socket is already accepting connections.
var ErrSocketInUse = errors.New("agent socket is already in use; stop or restart the existing agent")

// ErrInvalidSocketPath indicates that a socket path exists but is not a Unix socket.
var ErrInvalidSocketPath = errors.New("agent socket path is not a Unix socket")

// SocketAgentPath returns the socket agent path.
func (s *FileStorage) SocketAgentPath() string { return socketAgentPath(s) }

// SocketPawPath returns the Paw control socket path.
func (s *FileStorage) SocketPawPath() string { return socketPawPath(s) }

// DefaultPawSocketPath resolves the desktop control endpoint without opening storage.
func DefaultPawSocketPath() (string, error) {
	if runtime.GOOS == "windows" {
		return pawNamedPipe, nil
	}
	root, err := defaultRootPath()
	if err != nil {
		return "", err
	}
	return socketPawPathForRoot(root), nil
}

// LockFilePath returns the lock file path.
func (s *FileStorage) LockFilePath() string { return lockFilePath(s) }

// LogFilePath returns the log file path.
func (s *FileStorage) LogFilePath() string { return logFilePath(s) }

const (
	storageRootName         = "storage"
	vaultBackupSuffix       = ".bck"
	identitiesDirectoryName = "identities"
	identityFileName        = "scrypt.age"
	vaultFileName           = "vault.age"
	itemsDirectoryName      = "items"
	filesDirectoryName      = "files"
	vaultMetadataFileName   = "metadata.json"
	clonePendingFileName    = "clone-pending"
	settingsFileName        = "paw.json"
	lockFileName            = "paw.lock"
	storageLockFileName     = "storage.lock"
	logFileName             = "paw.log"
	socketFileName          = "agent.sock"
	pawSocketFileName       = "paw.sock"
	namedPipe               = `\\.\pipe\paw`
	pawNamedPipe            = `\\.\pipe\paw-control`
)

// storageRootPath returns the directory containing vaults.
func storageRootPath(s *FileStorage) string {
	return filepath.Join(s.Root(), storageRootName)
}

// vaultRootPath returns the directory containing one vault's files.
func vaultRootPath(s *FileStorage, vaultID string) string {
	return filepath.Join(s.Root(), vaultDirectory(vaultID))
}

// vaultDirectory returns the application-relative directory for a validated vault ID.
func vaultDirectory(vaultID string) string {
	return filepath.Join(storageRootName, filesystemID(vaultID))
}

// keyPath returns the encrypted vault key file path.
func keyPath(s *FileStorage, vaultID string) string {
	return filepath.Join(vaultRootPath(s, vaultID), scryptIdentityPath())
}

// scryptIdentityPath returns the password-protected identity path within a vault.
func scryptIdentityPath() string {
	return filepath.Join(identitiesDirectoryName, identityFileName)
}

// vaultPath returns the encrypted vault index file path.
func vaultPath(s *FileStorage, vaultID string) string {
	return filepath.Join(vaultRootPath(s, vaultID), vaultFileName)
}

// vaultMetadataPath returns the plaintext listing metadata path for one vault.
func vaultMetadataPath(s *FileStorage, vaultID string) string {
	return filepath.Join(vaultRootPath(s, vaultID), vaultMetadataFileName)
}

// itemPath returns an encrypted item's file path.
func itemPath(s *FileStorage, vaultID string, itemID, stateHash string) string {
	return filepath.Join(vaultRootPath(s, vaultID), itemRelativePath(itemID, stateHash))
}

// itemRelativePath returns an encrypted item's path relative to its vault root.
func itemRelativePath(itemID, stateHash string) string {
	return filepath.Join(itemsDirectoryName, filesystemID(itemID), stateHash+".age")
}

// attachmentFilename returns the age filename derived from a canonical file ID.
func attachmentFilename(fileID string) string {
	return filesystemID(fileID) + ".age"
}

// filesystemID encodes a canonical Paw ID as lowercase, unpadded Base32.
func filesystemID(id string) string {
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(id)
	if err != nil || len(decoded) != 16 || base64.RawURLEncoding.EncodeToString(decoded) != id {
		return ""
	}
	encoding := base32.StdEncoding.WithPadding(base32.NoPadding)
	return strings.ToLower(encoding.EncodeToString(decoded))
}

// FormatVaultID returns the user-facing form of a canonical Vault ID.
func FormatVaultID(id string) string {
	return filesystemID(id)
}

// idFromFilesystemName decodes a lowercase Base32 filesystem ID to Base64url.
func idFromFilesystemName(name string) (string, bool) {
	encoding := base32.StdEncoding.WithPadding(base32.NoPadding)
	decoded, err := encoding.DecodeString(strings.ToUpper(name))
	if err != nil || len(decoded) != 16 || strings.ToLower(encoding.EncodeToString(decoded)) != name {
		return "", false
	}
	return base64.RawURLEncoding.EncodeToString(decoded), true
}

// isFilesystemVaultID reports whether name is a canonical filesystem ID.
func isFilesystemVaultID(name string) bool {
	_, ok := idFromFilesystemName(name)
	return ok
}

// socketAgentPath returns the platform-specific address used by the agent.
func socketAgentPath(s *FileStorage) string {
	if runtime.GOOS == "windows" {
		return namedPipe
	}
	return filepath.Join(s.Root(), socketFileName)
}

// socketPawPath returns the platform-specific address used by Paw control.
func socketPawPath(s *FileStorage) string {
	return socketPawPathForRoot(s.Root())
}

// socketPawPathForRoot returns the platform-specific Paw control address.
func socketPawPathForRoot(root string) string {
	if runtime.GOOS == "windows" {
		return pawNamedPipe
	}
	return filepath.Join(root, pawSocketFileName)
}

// lockFilePath returns the application lock file path.
func lockFilePath(s *FileStorage) string {
	return filepath.Join(s.Root(), lockFileName)
}

// logFilePath returns the application log file path.
func logFilePath(s *FileStorage) string {
	return filepath.Join(s.Root(), logFileName)
}

// OpenLogFile opens the application log in append mode, or the configured override.
func (s *FileStorage) OpenLogFile(override string) (io.WriteCloser, error) {
	path := logFilePath(s)
	if override != "" {
		path = override
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}

// PrepareAgentSockets locks startup, removes stale Unix sockets, and returns both paths and the lock.
// The caller must close startupLock immediately after binding both listeners.
func (s *FileStorage) PrepareAgentSockets() (sshPath, pawPath string, startupLock *os.File, retErr error) {
	if retErr = secureSocketDirectory(s); retErr != nil {
		return "", "", nil, retErr
	}
	startupLock, retErr = s.acquireStorageLock()
	if retErr != nil {
		return "", "", nil, retErr
	}
	if runtime.GOOS != "windows" {
		for _, socketName := range []string{socketFileName, pawSocketFileName} {
			if retErr = s.prepareUnixSocket(socketName); retErr != nil {
				_ = startupLock.Close()
				return "", "", nil, retErr
			}
		}
	}
	return socketAgentPath(s), socketPawPath(s), startupLock, nil
}

// prepareUnixSocket removes only a confirmed stale Unix socket.
func (s *FileStorage) prepareUnixSocket(socketName string) error {
	path := filepath.Join(s.Root(), socketName)
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("could not inspect socket path %q: %w", path, err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("%w: %q", ErrInvalidSocketPath, path)
	}

	conn, err := net.DialTimeout("unix", path, time.Second)
	if err == nil {
		_ = conn.Close()
		return fmt.Errorf("%w: %q", ErrSocketInUse, path)
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		return fmt.Errorf("could not check socket %q: %w", path, err)
	}
	current, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("could not recheck socket path %q: %w", path, err)
	}
	if !os.SameFile(info, current) || current.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("socket path %q changed during startup", path)
	}
	if err := s.root.Remove(socketName); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// isVaultID reports whether value is a canonical Paw 128-bit Base64url ID.
func isVaultID(value string) bool {
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(value)
	return err == nil && len(decoded) == 16 && base64.RawURLEncoding.EncodeToString(decoded) == value
}
