package main

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestSettingsEncryptionRoundTrip(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	t.Setenv("EDGE_SETTINGS_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(key))
	original := map[string]string{"CLOUDFLARE_API_TOKEN": "secret", "PROXMOX_TOKEN_SECRET": "pve-secret"}
	encoded, err := encodeSettings(original)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "secret") {
		t.Fatal("encrypted settings contain plaintext secret")
	}
	decoded, encrypted, err := decodeSettings(encoded)
	if err != nil || !encrypted || decoded["CLOUDFLARE_API_TOKEN"] != "secret" || decoded["PROXMOX_TOKEN_SECRET"] != "pve-secret" {
		t.Fatalf("round trip failed: encrypted=%v decoded=%v err=%v", encrypted, decoded, err)
	}
}

func TestSettingsPlaintextMigrationWhenKeyConfigured(t *testing.T) {
	t.Setenv("EDGE_SETTINGS_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	decoded, encrypted, err := decodeSettings([]byte(`{"CLOUDFLARE_ZONE_ID":"zone"}`))
	if err != nil || encrypted || decoded["CLOUDFLARE_ZONE_ID"] != "zone" {
		t.Fatalf("plaintext compatibility failed: encrypted=%v decoded=%v err=%v", encrypted, decoded, err)
	}
}

func TestSettingsPreviousKeySupportsRotation(t *testing.T) {
	oldKey := base64.StdEncoding.EncodeToString([]byte("12345678901234567890123456789012"))
	newKey := base64.StdEncoding.EncodeToString([]byte("abcdefghijklmnopqrstuvwxyz123456"))
	t.Setenv("EDGE_SETTINGS_ENCRYPTION_KEY", oldKey)
	encoded, err := encodeSettings(map[string]string{"token": "value"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("EDGE_SETTINGS_ENCRYPTION_KEY", newKey)
	t.Setenv("EDGE_SETTINGS_ENCRYPTION_KEY_PREVIOUS", oldKey)
	decoded, encrypted, err := decodeSettings(encoded)
	if err != nil || !encrypted || decoded["token"] != "value" {
		t.Fatalf("previous-key rotation failed: encrypted=%v decoded=%v err=%v", encrypted, decoded, err)
	}
}
