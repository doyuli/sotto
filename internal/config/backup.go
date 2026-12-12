package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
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
	plain      *Settings
	Format     string          `json:"format"`
	Version    int             `json:"version"`
	Platform   string          `json:"platform"`
	Settings   json.RawMessage `json:"settings,omitempty"`
	Salt       []byte          `json:"salt,omitempty"`
	Ciphertext []byte          `json:"ciphertext,omitempty"`
}

func newBackup(cfg Settings) (BackupFile, error) {
	data, err := json.Marshal(cfg)
	if err != nil {
		return BackupFile{}, fmt.Errorf("encode backup settings: %w", err)
	}
	return BackupFile{Format: backupFormat, Version: backupVersion, Platform: runtime.GOOS, Settings: data}, nil
}

func (f *BackupFile) associatedData() []byte {
	return fmt.Appendf(nil, "%s/v%d/%s", f.Format, f.Version, f.Platform)
}

type backupPayload struct {
	Settings    json.RawMessage   `json:"settings"`
	Credentials map[string]string `json:"credentials,omitempty"`
}

func (f *BackupFile) Encrypted() bool { return len(f.Ciphertext) != 0 }

var ErrBackupUnlock = usermessage.New("密码错误或备份已损坏")

func ValidBackupPassword(password string) bool {
	return utf8.RuneCountInString(strings.TrimSpace(password)) >= BackupPasswordMin
}

// StagePreviousSettings keeps the prior recovery point intact until restore commits.
// If promotion fails the staged file is itself a usable, settings-only backup.
func StagePreviousSettings(dir string, cfg Settings) (string, error) {
	file, err := newBackup(cfg)
	if err != nil {
		return "", err
	}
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
	file, err := newBackup(cfg)
	if err != nil {
		return err
	}
	// A hand-edited setting can load locally but fail stricter restore checks.
	// Check the actual serialized settings before replacing an existing backup.
	if _, err := decodeBackupSettings(file.Settings); err != nil {
		return fmt.Errorf("validate exported settings: %w", err)
	}
	if password != "" {
		if !ValidBackupPassword(password) {
			return usermessage.New(fmt.Sprintf("备份密码至少 %d 个字符", BackupPasswordMin))
		}
		data, err := json.Marshal(backupPayload{Settings: file.Settings, Credentials: credentials})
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
		file.Ciphertext = aead.Seal(nil, nil, data, file.associatedData())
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
	if err := jsonv2.Unmarshal(data, &file); err != nil || file.Format != backupFormat {
		return nil, usermessage.New("请选择有效的 Sotto 备份文件")
	}
	if file.Version != backupVersion || (file.Platform != "windows" && file.Platform != "darwin") {
		return nil, usermessage.New("当前版本不支持此备份格式")
	}
	if file.Encrypted() {
		if len(file.Salt) != 16 || file.Settings != nil {
			return nil, usermessage.New("加密备份格式无效")
		}
	} else {
		if len(file.Salt) != 0 {
			return nil, usermessage.New("备份格式无效")
		}
		cfg, err := decodeBackupSettings(file.Settings)
		if err != nil {
			return nil, fmt.Errorf("decode backup settings: %w", err)
		}
		file.plain = &cfg
	}
	return &file, nil
}

func (f *BackupFile) Decode(password string) (Settings, map[string]string, error) {
	if !f.Encrypted() {
		if f.plain == nil {
			return Settings{}, nil, usermessage.New("备份缺少有效设置")
		}
		return f.plain.Clone(), nil, nil
	}
	aead, err := backupCipher(password, f.Salt)
	if err != nil {
		return Settings{}, nil, err
	}
	data, err := aead.Open(nil, nil, f.Ciphertext, f.associatedData())
	if err != nil {
		return Settings{}, nil, ErrBackupUnlock
	}
	defer clear(data)
	var payload backupPayload
	if err := jsonv2.Unmarshal(data, &payload); err != nil || payload.Settings == nil {
		return Settings{}, nil, usermessage.New("加密备份缺少有效设置")
	}
	cfg, err := decodeBackupSettings(payload.Settings)
	if err != nil {
		return Settings{}, nil, fmt.Errorf("decode encrypted settings: %w", err)
	}
	return cfg, payload.Credentials, nil
}

func decodeBackupSettings(data []byte) (Settings, error) {
	// Check the snapshot before local-file defaults can hide missing preferences.
	var doc map[string]any
	if err := jsonv2.Unmarshal(data, &doc); err != nil {
		return Settings{}, fmt.Errorf("read backup sections: %w", err)
	}
	if doc["schemaVersion"] != float64(schemaVersion) {
		return Settings{}, usermessage.New("不支持此设置版本")
	}
	has := func(value any, fields ...string) bool {
		section, _ := value.(map[string]any)
		for _, field := range fields {
			if section[field] == nil {
				return false
			}
		}
		return true
	}
	translation, _ := doc["translation"].(map[string]any)
	if !has(doc["app"], "openAtLogin", "autoUpdate", "trayClickAction") ||
		!has(doc["appearance"], "theme", "bodyFontSize") ||
		!has(doc["selection"], "showButton", "protectClipboard") ||
		!has(translation, "targetLanguage", "displayMode", "instructions", "copyFormats") ||
		!has(translation["input"], "splitIdentifiers", "stripCommentMarkers", "stripMarkdown", "flattenNewlines") ||
		!has(translation["bubble"], "autoHide") || !has(translation["minimal"], "autoHide") {
		return Settings{}, usermessage.New("偏好设置不完整")
	}
	// Null is a saved unbound shortcut. A missing action would restore a default.
	hotkeys, _ := doc["hotkeys"].(map[string]any)
	for _, action := range []string{"panel", "ocr", "ocrText", "selection", "minimalTranslation", "history"} {
		if _, ok := hotkeys[action]; !ok {
			return Settings{}, usermessage.New("快捷键设置不完整")
		}
	}
	services, _ := doc["services"].([]any)
	ids := make(map[string]bool, len(services))
	for _, value := range services {
		service, _ := value.(map[string]any)
		id, _ := service["id"].(string)
		if !has(service, "enabled", "manual") {
			return Settings{}, usermessage.New("服务配置不完整")
		}
		// Normalization would otherwise pair an imported key with the default URL.
		options, _ := service["options"].(map[string]any)
		if IsOpenAICompatibleID(id) {
			baseURL, _ := options["baseURL"].(string)
			if strings.TrimSpace(baseURL) == "" {
				return Settings{}, usermessage.New("缺少服务地址")
			}
		}
		if (IsOpenAICompatibleID(id) || id == "siliconflow" || id == "zhipu") && options["model"] == nil {
			return Settings{}, usermessage.New("缺少服务模型")
		}
		ids[id] = true
	}
	for _, id := range builtinServiceOrder {
		if !ids[id] {
			return Settings{}, usermessage.New("服务配置不完整")
		}
	}
	history, _ := doc["history"].(map[string]any)
	if !has(history, "enabled", "retentionDays") {
		return Settings{}, usermessage.New("历史记录设置不完整")
	}
	cfg, err := decodeV2(data)
	if err != nil {
		return Settings{}, err
	}
	for _, service := range cfg.Services {
		if err := service.ValidatePrompt(); err != nil {
			return Settings{}, err
		}
	}
	if history["retentionDays"] != float64(cfg.History.RetentionDays) {
		return Settings{}, usermessage.New("历史保留期限无效")
	}
	return cfg, nil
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
