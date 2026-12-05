package db

import (
	"database/sql"
	"database/sql/driver"
	"math"
	"reflect"
	"testing"

	"github.com/divkix/Alita_Robot/alita/db/models"
)

// assertJSONBColumn checks the contract of a JSONB-backed slice type: it reads
// both forms drivers return ([]byte and string), reads NULL as empty, refuses
// other types and malformed JSON, stores an empty value as "[]" so NOT NULL
// columns never get JSON null, and reads back what it stores.
func assertJSONBColumn[T any, P interface {
	*T
	sql.Scanner
	driver.Valuer
}](t *testing.T, stored string, want T) {
	t.Helper()

	for _, raw := range []any{[]byte(stored), stored} {
		var got T
		if err := P(&got).Scan(raw); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Scan(%T %s) = %v, %v; want %v", raw, stored, got, err, want)
		}
	}

	var fromNull T
	if err := P(&fromNull).Scan(nil); err != nil || reflect.ValueOf(fromNull).Len() != 0 {
		t.Fatalf("Scan(nil) = %v, %v; want empty", fromNull, err)
	}
	var rejected T
	if err := P(&rejected).Scan(42); err == nil {
		t.Fatal("Scan(int) error = nil, want a type error")
	}
	if err := P(&rejected).Scan([]byte("not valid json")); err == nil {
		t.Fatal("Scan(invalid JSON) error = nil")
	}

	var empty T
	if v, err := P(&empty).Value(); err != nil || v != "[]" {
		t.Fatalf("Value() of an empty column = %v, %v; want \"[]\"", v, err)
	}
	encoded, err := P(&want).Value()
	if err != nil {
		t.Fatalf("Value() error = %v", err)
	}
	var roundTrip T
	if err := P(&roundTrip).Scan(encoded); err != nil || !reflect.DeepEqual(roundTrip, want) {
		t.Fatalf("Scan(Value()) = %v, %v; want %v", roundTrip, err, want)
	}
}

func TestJSONBColumnTypes(t *testing.T) {
	t.Run("ButtonArray", func(t *testing.T) {
		assertJSONBColumn(t,
			`[{"name":"a","url":"http://a.com"},{"name":"b <&>","url":"https://b.com/?q=a&b=c","btn_sameline":true}]`,
			models.ButtonArray{
				{Name: "a", Url: "http://a.com"},
				{Name: "b <&>", Url: "https://b.com/?q=a&b=c", SameLine: true},
			})
	})
	t.Run("StringArray", func(t *testing.T) {
		assertJSONBColumn(t, `["hello","日本語",""]`, models.StringArray{"hello", "日本語", ""})
	})
	t.Run("Int64Array", func(t *testing.T) {
		assertJSONBColumn(t, `[-9223372036854775808,-100,0,9223372036854775807]`,
			models.Int64Array{math.MinInt64, -100, 0, math.MaxInt64})
	})
}

func TestBlacklistSettingsSlice_Triggers(t *testing.T) {

	tests := []struct {
		name     string
		slice    models.BlacklistSettingsSlice
		wantLen  int
		contains []string
	}{
		{
			name:    "nil slice returns nil triggers",
			slice:   nil,
			wantLen: 0,
		},
		{
			name: "multiple entries returns all words",
			slice: models.BlacklistSettingsSlice{
				{Word: "badword1", Action: "ban"},
				{Word: "badword2", Action: "kick"},
				{Word: "badword3", Action: "warn"},
			},
			wantLen:  3,
			contains: []string{"badword1", "badword2", "badword3"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {

			got := tc.slice.Triggers()

			if len(got) != tc.wantLen {
				t.Fatalf("Triggers() len=%d, want %d; got %v", len(got), tc.wantLen, got)
			}

			gotSet := make(map[string]bool, len(got))
			for _, g := range got {
				gotSet[g] = true
			}
			for _, w := range tc.contains {
				if !gotSet[w] {
					t.Fatalf("Triggers() missing %q; got %v", w, got)
				}
			}
		})
	}
}

func TestBlacklistSettingsSlice_Action(t *testing.T) {

	tests := []struct {
		name       string
		slice      models.BlacklistSettingsSlice
		wantAction string
	}{
		{
			name:       "nil slice returns default warn",
			slice:      nil,
			wantAction: "warn",
		},
		{
			name: "multiple entries returns first action",
			slice: models.BlacklistSettingsSlice{
				{Word: "a", Action: "kick"},
				{Word: "b", Action: "ban"},
			},
			wantAction: "kick",
		},
		{
			name: "empty action field on first entry returns empty string",
			slice: models.BlacklistSettingsSlice{
				{Word: "spam", Action: ""},
			},
			wantAction: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {

			got := tc.slice.Action()
			if got != tc.wantAction {
				t.Fatalf("Action()=%q, want %q", got, tc.wantAction)
			}
		})
	}
}

func TestBlacklistSettingsSlice_Reason(t *testing.T) {

	tests := []struct {
		name       string
		slice      models.BlacklistSettingsSlice
		wantReason string
	}{
		{
			name:       "nil slice returns default format string",
			slice:      nil,
			wantReason: "Blacklisted word: '%s'",
		},
		{
			name:       "empty slice returns default format string",
			slice:      models.BlacklistSettingsSlice{},
			wantReason: "Blacklisted word: '%s'",
		},
		{
			name: "entry with empty reason returns default format string",
			slice: models.BlacklistSettingsSlice{
				{Word: "spam", Reason: ""},
			},
			wantReason: "Blacklisted word: '%s'",
		},
		{
			name: "entry with non-empty reason returns it",
			slice: models.BlacklistSettingsSlice{
				{Word: "spam", Reason: "No spamming allowed"},
			},
			wantReason: "No spamming allowed",
		},
		{
			name: "multiple entries returns first entry reason",
			slice: models.BlacklistSettingsSlice{
				{Word: "a", Reason: "first reason"},
				{Word: "b", Reason: "second reason"},
			},
			wantReason: "first reason",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {

			got := tc.slice.Reason()
			if got != tc.wantReason {
				t.Fatalf("Reason()=%q, want %q", got, tc.wantReason)
			}
		})
	}
}

func TestBlacklistSettingsSlice_Find(t *testing.T) {
	slice := models.BlacklistSettingsSlice{
		{Word: "oldword", Action: "mute", Reason: "old reason"},
		{Word: "newword", Action: "warn", Reason: "new reason"},
	}
	got := slice.Find("NEWWORD")
	if got == nil || got.Action != "warn" || got.Reason != "new reason" {
		t.Fatalf("Find(newword) = %+v, want warn/new reason", got)
	}
	got = slice.Find("oldword")
	if got == nil || got.Action != "mute" {
		t.Fatalf("Find(oldword) = %+v, want mute", got)
	}
	if slice.Find("absent") != nil {
		t.Fatal("Find(absent) returned a row")
	}
	if (models.BlacklistSettingsSlice{}).Find("x") != nil {
		t.Fatal("empty slice Find returned a row")
	}
}
