package backup

import (
	"encoding/json"
	"testing"
	"time"
)

func TestBackupFormat_Validate(t *testing.T) {

	now := time.Now().UTC()

	tests := []struct {
		name    string
		bf      *BackupFormat
		wantErr bool
		errMsg  string
	}{
		{
			name: "valid backup format returns no error",
			bf: &BackupFormat{
				Version:    BackupFormatVersion,
				BotName:    "AlitaRobot",
				ChatID:     123,
				Modules:    []string{"admin"},
				Data:       map[string]interface{}{"admin": map[string]interface{}{}},
				ExportedAt: now,
			},
			wantErr: false,
		},
		{
			name: "current format requires every module payload",
			bf: &BackupFormat{
				Version:    BackupFormatVersion,
				BotName:    "AlitaRobot",
				ChatID:     123,
				Modules:    []string{"admin"},
				Data:       make(map[string]interface{}),
				ExportedAt: now,
			},
			wantErr: true,
			errMsg:  "missing data for module: admin",
		},
		{
			name: "legacy format requires every module payload",
			bf: &BackupFormat{
				Version:    legacyFormatVersion,
				BotName:    "AlitaRobot",
				ChatID:     123,
				Modules:    []string{"admin"},
				Data:       make(map[string]interface{}),
				ExportedAt: now,
			},
			wantErr: true,
			errMsg:  "missing data for module: admin",
		},
		{
			name: "empty version returns error",
			bf: &BackupFormat{
				Version:    "",
				BotName:    "AlitaRobot",
				ChatID:     123,
				Modules:    []string{"admin"},
				Data:       make(map[string]interface{}),
				ExportedAt: now,
			},
			wantErr: true,
			errMsg:  "backup version is required",
		},
		{
			name: "empty bot name returns error",
			bf: &BackupFormat{
				Version:    BackupFormatVersion,
				BotName:    "",
				ChatID:     123,
				Modules:    []string{"admin"},
				Data:       make(map[string]interface{}),
				ExportedAt: now,
			},
			wantErr: true,
			errMsg:  "bot name is required",
		},
		{
			name: "zero chat ID returns error",
			bf: &BackupFormat{
				Version:    BackupFormatVersion,
				BotName:    "AlitaRobot",
				ChatID:     0,
				Modules:    []string{"admin"},
				Data:       make(map[string]interface{}),
				ExportedAt: now,
			},
			wantErr: true,
			errMsg:  "chat ID is required",
		},
		{
			name: "empty modules returns error",
			bf: &BackupFormat{
				Version:    BackupFormatVersion,
				BotName:    "AlitaRobot",
				ChatID:     123,
				Modules:    []string{},
				Data:       make(map[string]interface{}),
				ExportedAt: now,
			},
			wantErr: true,
			errMsg:  "at least one module must be specified",
		},
		{
			name: "nil data returns error",
			bf: &BackupFormat{
				Version:    BackupFormatVersion,
				BotName:    "AlitaRobot",
				ChatID:     123,
				Modules:    []string{"admin"},
				Data:       nil,
				ExportedAt: now,
			},
			wantErr: true,
			errMsg:  "data field cannot be nil",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {

			err := tc.bf.Validate()
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if err.Error() != tc.errMsg {
					t.Fatalf("error = %q, want %q", err.Error(), tc.errMsg)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestBackupFormat_IsCompatibleVersion(t *testing.T) {

	tests := []struct {
		name    string
		version string
		want    bool
	}{
		{
			name:    "exact version match returns true",
			version: BackupFormatVersion,
			want:    true,
		},
		{
			name:    "different version returns false",
			version: "2.0",
			want:    false,
		},
		{
			name:    "legacy version remains compatible",
			version: legacyFormatVersion,
			want:    true,
		},
		{
			name:    "unsupported older version returns false",
			version: "0.9",
			want:    false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {

			bf := &BackupFormat{
				Version:    tc.version,
				BotName:    "AlitaRobot",
				ChatID:     123,
				Modules:    []string{"admin"},
				Data:       make(map[string]interface{}),
				ExportedAt: time.Now().UTC(),
			}
			got := bf.IsCompatibleVersion()
			if got != tc.want {
				t.Fatalf("IsCompatibleVersion() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBackupFormatFromJSON(t *testing.T) {

	tests := []struct {
		name    string
		input   string
		wantErr bool
		wantVer string
		wantID  int64
	}{
		{
			name:    "valid JSON parses correctly",
			input:   `{"version":"1.0","bot_name":"AlitaRobot","chat_id":123,"chat_name":"Test","exported_by":456,"modules":["admin"],"data":{"admin":true},"exported_at":"2024-01-01T00:00:00Z"}`,
			wantErr: false,
			wantVer: "1.0",
			wantID:  123,
		},
		{
			name:    "invalid JSON returns error",
			input:   `not json at all`,
			wantErr: true,
		},
		{
			name:    "empty JSON returns error",
			input:   ``,
			wantErr: true,
		},
		{
			name:    "trailing JSON returns error",
			input:   `{"version":"1.0"} {}`,
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {

			bf, err := BackupFormatFromJSON([]byte(tc.input))
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if bf.Version != tc.wantVer {
				t.Fatalf("Version = %q, want %q", bf.Version, tc.wantVer)
			}
			if bf.ChatID != tc.wantID {
				t.Fatalf("ChatID = %d, want %d", bf.ChatID, tc.wantID)
			}
		})
	}

	const largeID = "9007199254740993"
	bf, err := BackupFormatFromJSON([]byte(`{"data":{"warns":[{"user_id":` + largeID + `}]}}`))
	if err != nil {
		t.Fatalf("large nested integer parse: %v", err)
	}
	got := bf.Data["warns"].([]any)[0].(map[string]any)["user_id"]
	if got != json.Number(largeID) {
		t.Fatalf("nested user_id = %v (%T), want exact json.Number(%s)", got, got, largeID)
	}
}
