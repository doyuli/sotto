package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"sotto/internal/usermessage"
)

const (
	BackupExtension   = "sotto-backup"
	BackupPasswordMin = 6
	backupFormat      = "sotto-settings"
	backupVersion     = 1
	maxBackupSize     = 8 << 20
)

// BackupFile holds the selected document so the file cannot change between
// the password prompt, preview and restore.
type BackupFile struct {
	Format     string          `json:"format"`
	Version    int             `json:"version"`
	Settings   *backupSettings `json:"settings,omitempty"`
	Salt       []byte          `json:"salt,omitempty"`
	Ciphertext []byte          `json:"ciphertext,omitempty"`
}

// A backup replaces live preferences. Require the core sections before
// applying defaults for fields introduced in later app versions.
type backupSettings Settings

func (s *backupSettings) UnmarshalJSON(data []byte) error {
	var core struct{ Services, Hotkeys, History *json.RawMessage }
	if err := json.Unmarshal(data, &core); err != nil {
		return err
	}
	if core.Services == nil || core.Hotkeys == nil || core.History == nil {
		return usermessage.New("备份缺少服务、快捷键或历史偏好")
	}
	cfg := Default()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return err
	}
	*s = backupSettings(cfg)
	return nil
}

type backupPayload struct {
	Settings    *backupSettings   `json:"settings"`
	Credentials map[string]string `json:"credentials,omitempty"`
}

func (f *BackupFile) Encrypted() bool { return len(f.Ciphertext) != 0 }

var ErrBackupUnlock = usermessage.New("备份密码不正确，或文件已损坏")

func ValidBackupPassword(password string) bool {
	return utf8.RuneCountInString(strings.TrimSpace(password)) >= BackupPasswordMin
}

// StagePreviousSettings keeps the prior recovery point intact until restore commits.
// If promotion fails the staged file is itself a usable, settings-only backup.
func StagePreviousSettings(dir string, cfg Settings) (string, error) {
	file := BackupFile{Format: backupFormat, Version: backupVersion, Settings: (*backupSettings)(&cfg)}
	data, err := file.marshal()
	if err != nil {
		return "", err
	}
	return stageFile(dir, "settings-before-restore-*."+BackupExtension, data)
}

func SaveBackup(path string, cfg Settings, credentials map[string]string, password string) error {
	if !strings.EqualFold(filepath.Ext(path), "."+BackupExtension) {
		return usermessage.New("请选择 .sotto-backup 文件")
	}
	file := BackupFile{Format: backupFormat, Version: backupVersion, Settings: (*backupSettings)(&cfg)}
	if password != "" {
		if !ValidBackupPassword(password) {
			return usermessage.New(fmt.Sprintf("备份密码至少需要 %d 个字符", BackupPasswordMin))
		}
		data, err := json.Marshal(backupPayload{Settings: (*backupSettings)(&cfg), Credentials: credentials})
		if err != nil {
			return fmt.Errorf("encode encrypted backup: %w", err)
		}
		defer clear(data)
		file.Salt = make([]byte, 16)
		rand.Read(file.Salt)
		aead, err := backupCipher(password, file.Salt)
		if err != nil {
			return err
		}
		file.Settings = nil
		file.Ciphertext = aead.Seal(nil, nil, data, []byte("sotto-settings/v1"))
	} else if len(credentials) != 0 {
		return usermessage.New("包含服务凭证的备份必须加密")
	}
	data, err := file.marshal()
	if err != nil {
		return err
	}
	return writeSettingsFile(path, data)
}

func (file *BackupFile) marshal() ([]byte, error) {
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode backup file: %w", err)
	}
	if len(data)+1 > maxBackupSize {
		return nil, usermessage.New("备份文件过大")
	}
	return append(data, '\n'), nil
}

func OpenBackup(path string) (*BackupFile, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("stat backup file: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxBackupSize {
		return nil, usermessage.New("请选择有效的 Sotto 备份文件")
	}
	src, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open backup file: %w", err)
	}
	defer src.Close()
	data, err := io.ReadAll(io.LimitReader(src, maxBackupSize+1))
	if err != nil {
		return nil, fmt.Errorf("read backup file: %w", err)
	}
	if len(data) > maxBackupSize {
		return nil, usermessage.New("备份文件过大")
	}
	var file BackupFile
	if err := json.Unmarshal(data, &file); err != nil || file.Format != backupFormat {
		return nil, usermessage.New("文件不是有效的 Sotto 设置备份")
	}
	if file.Version != backupVersion {
		return nil, usermessage.New("当前版本无法恢复此备份格式")
	}
	if file.Encrypted() {
		if len(file.Salt) != 16 || file.Settings != nil {
			return nil, usermessage.New("加密备份格式无效")
		}
	} else if file.Settings == nil || len(file.Salt) != 0 {
		return nil, usermessage.New("备份缺少有效设置")
	}
	return &file, nil
}

func (f *BackupFile) Decode(password string) (Settings, map[string]string, error) {
	if !f.Encrypted() {
		return Normalize(Settings(*f.Settings)), nil, nil
	}
	aead, err := backupCipher(password, f.Salt)
	if err != nil {
		return Settings{}, nil, err
	}
	data, err := aead.Open(nil, nil, f.Ciphertext, []byte("sotto-settings/v1"))
	if err != nil {
		return Settings{}, nil, ErrBackupUnlock
	}
	defer clear(data)
	var payload backupPayload
	if err := json.Unmarshal(data, &payload); err != nil || payload.Settings == nil {
		return Settings{}, nil, usermessage.New("加密备份缺少有效设置")
	}
	return Normalize(Settings(*payload.Settings)), payload.Credentials, nil
}

func backupCipher(password string, salt []byte) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, password, salt, 600_000, 32)
	if err != nil {
		return nil, fmt.Errorf("derive backup key: %w", err)
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("initialize backup encryption: %w", err)
	}
	return cipher.NewGCMWithRandomNonce(block)
}
