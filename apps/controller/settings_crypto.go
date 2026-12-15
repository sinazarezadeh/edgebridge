package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

type settingsEnvelope struct {
	Version    int    `json:"version"`
	Algorithm  string `json:"algorithm"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

func decodeSettingsKey(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("encryption key is not configured")
	}
	if decoded, err := base64.StdEncoding.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded, nil
	}
	if decoded, err := hex.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded, nil
	}
	return nil, errors.New("EDGE_SETTINGS_ENCRYPTION_KEY must be 32 bytes in base64 or hex")
}

func settingsKey() ([]byte, error) {
	return decodeSettingsKey(os.Getenv("EDGE_SETTINGS_ENCRYPTION_KEY"))
}

func encodeSettings(settings map[string]string) ([]byte, error) {
	key, err := settingsKey()
	if err != nil {
		// Local development remains compatible with the original plain JSON
		// format; production installers always provide the encryption key.
		return json.Marshal(settings)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	plain, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	envelope := settingsEnvelope{Version: 1, Algorithm: "AES-256-GCM", Nonce: base64.StdEncoding.EncodeToString(nonce), Ciphertext: base64.StdEncoding.EncodeToString(gcm.Seal(nil, nonce, plain, nil))}
	return json.Marshal(envelope)
}

func decodeSettings(data []byte) (map[string]string, bool, error) {
	var envelope settingsEnvelope
	if err := json.Unmarshal(data, &envelope); err == nil && envelope.Version == 1 && envelope.Ciphertext != "" {
		nonce, err := base64.StdEncoding.DecodeString(envelope.Nonce)
		if err != nil {
			return nil, true, errors.New("invalid encrypted settings nonce")
		}
		ciphertext, err := base64.StdEncoding.DecodeString(envelope.Ciphertext)
		if err != nil {
			return nil, true, errors.New("invalid encrypted settings ciphertext")
		}
		keys := make([][]byte, 0, 2)
		if key, keyErr := settingsKey(); keyErr == nil {
			keys = append(keys, key)
		}
		if previous, keyErr := decodeSettingsKey(os.Getenv("EDGE_SETTINGS_ENCRYPTION_KEY_PREVIOUS")); keyErr == nil {
			keys = append(keys, previous)
		}
		if len(keys) == 0 {
			return nil, true, errors.New("no settings encryption key is configured")
		}
		for _, key := range keys {
			block, blockErr := aes.NewCipher(key)
			if blockErr != nil {
				continue
			}
			gcm, gcmErr := cipher.NewGCM(block)
			if gcmErr != nil || len(nonce) != gcm.NonceSize() {
				continue
			}
			plain, openErr := gcm.Open(nil, nonce, ciphertext, nil)
			if openErr != nil {
				continue
			}
			var settings map[string]string
			if decodeErr := json.Unmarshal(plain, &settings); decodeErr == nil {
				return settings, true, nil
			}
		}
		return nil, true, fmt.Errorf("decrypt settings: no configured key could decrypt the file")
	}
	var settings map[string]string
	if err := json.Unmarshal(data, &settings); err != nil {
		return nil, false, err
	}
	return settings, false, nil
}
