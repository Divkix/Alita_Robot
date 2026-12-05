package i18n

import (
	"embed"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
)

//go:embed testdata/locales/* testdata/locales/nested/* testdata/badlocales/* testdata/nodefault/*
var testLocaleFS embed.FS

func TestExtractLangCode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		fileName string
		want     string
	}{
		{name: "yml extension", fileName: "en.yml", want: "en"},
		{name: "yaml extension", fileName: "en.yaml", want: "en"},
		{name: "locale with region", fileName: "pt-BR.yml", want: "pt-BR"},
	}

	for _, tc := range tests {

		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := extractLangCode(tc.fileName)
			if got != tc.want {
				t.Fatalf("extractLangCode(%q) = %q, want %q", tc.fileName, got, tc.want)
			}
		})
	}
}

func TestIsYAMLFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		fileName string
		want     bool
	}{
		{name: "yml lowercase", fileName: "en.yml", want: true},
		{name: "yaml lowercase", fileName: "en.yaml", want: true},
		{name: "json extension", fileName: "en.json", want: false},
		{name: "yml uppercase", fileName: "en.YML", want: true},
	}

	for _, tc := range tests {

		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := isYAMLFile(tc.fileName)
			if got != tc.want {
				t.Fatalf("isYAMLFile(%q) = %v, want %v", tc.fileName, got, tc.want)
			}
		})
	}
}

func TestParseYAML(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content []byte
		wantErr bool
	}{
		{
			name:    "valid yaml map",
			content: []byte("key: value\n"),
			wantErr: false,
		},
		{
			name:    "invalid yaml syntax",
			content: []byte("{{{"),
			wantErr: true,
		},
		{
			name:    "list root not a map",
			content: []byte("- item1\n- item2\n"),
			wantErr: true,
		},
		{
			name:    "empty content nil not a map",
			content: []byte(""),
			wantErr: true,
		},
	}

	for _, tc := range tests {

		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseYAML(tc.content)
			if tc.wantErr && err == nil {
				t.Fatalf("parseYAML() = nil, want non-nil error")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("parseYAML() = %v, want nil", err)
			}
		})
	}
}

func TestExtractOrderedValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		params TranslationParams
		want   []any
	}{
		{
			name:   "numbered keys 0 1 2",
			params: TranslationParams{"0": "a", "1": "b", "2": "c"},
			want:   []any{"a", "b", "c"},
		},
		{
			name:   "common keys first second",
			params: TranslationParams{"first": "x", "second": "y"},
			want:   []any{"x", "y"},
		},
		{
			name:   "nil params",
			params: nil,
			want:   nil,
		},
		{
			name:   "gap in numbered keys breaks at 1",
			params: TranslationParams{"0": "a", "2": "c"},
			want:   []any{"a"},
		},
		{
			name:   "numbered keys take priority over common",
			params: TranslationParams{"0": "a", "1": "b", "first": "x"},
			want:   []any{"a", "b"},
		},
	}

	for _, tc := range tests {

		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := extractOrderedValues(tc.params)
			if len(got) != len(tc.want) {
				t.Fatalf("extractOrderedValues() len = %d, want %d; got %v", len(got), len(tc.want), got)
			}
			for i, v := range tc.want {
				if got[i] != v {
					t.Fatalf("extractOrderedValues()[%d] = %v, want %v", i, got[i], v)
				}
			}
		})
	}
}

func newTestTranslator(t *testing.T, yamlContent string) *Translator {
	t.Helper()
	data, err := parseYAML([]byte(yamlContent))
	if err != nil {
		t.Fatalf("parseYAML() error = %v", err)
	}
	lm := &LocaleManager{
		defaultLang: "en",
		localeMaps:  map[string]map[string]any{"en": data},
	}
	return &Translator{
		langCode: "en",
		manager:  lm,
		data:     data,
	}
}

func TestTranslatorGet(t *testing.T) {
	t.Parallel()

	const yamlContent = "language_name: English\n"

	t.Run("existing key returns translated string", func(t *testing.T) {
		t.Parallel()

		tr := newTestTranslator(t, yamlContent)
		result, err := tr.GetString("language_name")
		if err != nil {
			t.Fatalf("GetString(language_name) error = %v", err)
		}
		if result != "English" {
			t.Fatalf("GetString(language_name) = %q, want %q", result, "English")
		}
	})

	t.Run("nonexistent key returns error", func(t *testing.T) {
		t.Parallel()

		tr := newTestTranslator(t, yamlContent)
		_, err := tr.GetString("nonexistent_key_xyz")
		if err == nil {
			t.Fatal("GetString(nonexistent_key) expected error, got nil")
		}
		if !errors.Is(err, ErrKeyNotFound) {
			t.Fatalf("expected ErrKeyNotFound, got: %v", err)
		}
	})
}

// A manager that was never initialized refuses to build translators instead
// of serving the locale maps it happens to hold.
func TestLocaleManagerGetTranslatorRequiresInitialization(t *testing.T) {
	t.Parallel()

	lm := &LocaleManager{
		defaultLang: "en",
		localeMaps:  map[string]map[string]any{"en": {"language_name": "English"}},
	}

	_, err := lm.GetTranslator("en")
	if !errors.Is(err, ErrManagerNotInit) {
		t.Fatalf("GetTranslator() error = %v, want ErrManagerNotInit", err)
	}
}

func newTestLocaleManager() *LocaleManager {
	return &LocaleManager{
		defaultLang: "en",
		localeMaps:  make(map[string]map[string]any),
	}
}

func TestLocaleManagerInitializeLoadsEmbeddedLocales(t *testing.T) {
	t.Parallel()

	cfg := DefaultManagerConfig()
	cfg.Loader.DefaultLanguage = "en"
	cfg.Loader.StrictMode = true

	lm := newTestLocaleManager()
	if err := lm.Initialize(&testLocaleFS, "testdata/locales", cfg); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}

	langs := lm.GetAvailableLanguages()
	langSet := make(map[string]bool, len(langs))
	for _, lang := range langs {
		langSet[lang] = true
	}
	for _, want := range []string{"en", "es"} {
		if !langSet[want] {
			t.Fatalf("Initialize() languages = %v, want %q", langs, want)
		}
	}
	if langSet["ignored"] || langSet["skipped"] {
		t.Fatalf("Initialize() loaded non-locale entries: %v", langs)
	}

	es, err := lm.GetTranslator("es")
	if err != nil {
		t.Fatalf("GetTranslator(es) error = %v", err)
	}
	got, err := es.GetString("hello", TranslationParams{"user": "Ada"})
	if err != nil {
		t.Fatalf("GetString(hello) error = %v", err)
	}
	if got != "Hola, Ada!" {
		t.Fatalf("GetString(hello) = %q, want %q", got, "Hola, Ada!")
	}

	fallback, err := lm.GetTranslator("missing")
	if err != nil {
		t.Fatalf("GetTranslator(missing) error = %v", err)
	}
	if fallback.langCode != "en" {
		t.Fatalf("fallback translator langCode = %q, want %q", fallback.langCode, "en")
	}

	items, err := fallback.GetStringSlice("items")
	if err != nil {
		t.Fatalf("GetStringSlice(items) error = %v", err)
	}
	if len(items) != 2 || items[0] != "one" || items[1] != "two" {
		t.Fatalf("GetStringSlice(items) = %v, want [one two]", items)
	}

	if err := lm.Initialize(&testLocaleFS, "testdata/locales", cfg); err == nil {
		t.Fatal("second Initialize() call returned nil, want already initialized error")
	}
}

func TestLocaleManagerInitializeStrictModeReturnsLoadError(t *testing.T) {
	t.Parallel()

	cfg := DefaultManagerConfig()
	cfg.Loader.DefaultLanguage = "en"
	cfg.Loader.StrictMode = true

	lm := newTestLocaleManager()
	err := lm.Initialize(&testLocaleFS, "testdata/badlocales", cfg)
	if err == nil {
		t.Fatal("Initialize() with invalid locale returned nil error")
	}
	if !strings.Contains(err.Error(), "failed to load locale files") {
		t.Fatalf("Initialize() error = %v, want load failure", err)
	}
}

func TestLocaleManagerInitializeNonStrictStillRequiresDefault(t *testing.T) {
	t.Parallel()

	cfg := DefaultManagerConfig()
	cfg.Loader.DefaultLanguage = "en"
	cfg.Loader.StrictMode = false

	lm := newTestLocaleManager()
	err := lm.Initialize(&testLocaleFS, "testdata/nodefault", cfg)
	if err == nil {
		t.Fatal("Initialize() without default language returned nil error")
	}
	if !errors.Is(err, ErrLocaleNotFound) {
		t.Fatalf("Initialize() error = %v, want ErrLocaleNotFound", err)
	}
}

// The translator MustNewTranslator returns when even English fails to load has
// no manager: its lookups must fail cleanly, not panic.
func TestTranslatorWithoutManagerReturnsErrManagerNotInit(t *testing.T) {
	t.Parallel()

	tr := &Translator{langCode: "en", manager: nil}
	if _, err := tr.GetString("some_key"); !errors.Is(err, ErrManagerNotInit) {
		t.Fatalf("GetString() error = %v, want ErrManagerNotInit", err)
	}
	if _, err := tr.GetStringSlice("some_key"); !errors.Is(err, ErrManagerNotInit) {
		t.Fatalf("GetStringSlice() error = %v, want ErrManagerNotInit", err)
	}
}

func TestTranslator_GetString_UnusedParams(t *testing.T) {
	t.Parallel()

	const yamlContent = "static: \"no placeholders here\"\n"
	tr := newTestTranslator(t, yamlContent)

	result, err := tr.GetString("static", TranslationParams{"extra": "ignored"})
	if err != nil {
		t.Fatalf("GetString(static, extra params) error = %v", err)
	}
	if result != "no placeholders here" {
		t.Fatalf("GetString(static) = %q, want %q", result, "no placeholders here")
	}
}

func TestTranslator_GetString_EmptyKey(t *testing.T) {
	t.Parallel()

	const yamlContent = "some_key: value\n"
	tr := newTestTranslator(t, yamlContent)

	_, err := tr.GetString("")
	if err == nil {
		t.Fatal("GetString(\"\") expected error, got nil")
	}
	if !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("expected ErrKeyNotFound, got: %v", err)
	}
}

// newTestTranslatorPair builds a manager holding en and fr locales so tests can
// exercise String's language resolution and English fallback.
func newTestTranslatorPair(t *testing.T, enYAML, frYAML string) (*Translator, *Translator) {
	t.Helper()
	parse := func(yamlContent string) map[string]any {
		data, err := parseYAML([]byte(yamlContent))
		if err != nil {
			t.Fatalf("parseYAML() error = %v", err)
		}
		return data
	}
	var dummyFS embed.FS
	lm := &LocaleManager{
		defaultLang: "en",
		localeMaps: map[string]map[string]any{
			"en": parse(enYAML),
			"fr": parse(frYAML),
		},
		localeFS: &dummyFS,
	}
	trEn, err := lm.GetTranslator("en")
	if err != nil {
		t.Fatalf("GetTranslator(en) error = %v", err)
	}
	trFr, err := lm.GetTranslator("fr")
	if err != nil {
		t.Fatalf("GetTranslator(fr) error = %v", err)
	}
	return trEn, trFr
}

func TestTranslator_String(t *testing.T) {
	t.Parallel()

	const enYAML = "greet: \"Hello, {user}!\"\nonly_en: \"English only\"\n"
	const frYAML = "greet: \"Bonjour, {user}!\"\nonly_fr: \"Français seulement\"\n"

	t.Run("interpolates params in the translator's language", func(t *testing.T) {
		t.Parallel()
		_, trFr := newTestTranslatorPair(t, enYAML, frYAML)
		if got := trFr.String("greet", TranslationParams{"user": "Alice"}); got != "Bonjour, Alice!" {
			t.Fatalf("String(greet) = %q, want %q", got, "Bonjour, Alice!")
		}
	})

	t.Run("falls back to English for a key missing in the chat language", func(t *testing.T) {
		t.Parallel()
		_, trFr := newTestTranslatorPair(t, enYAML, frYAML)
		if got := trFr.String("only_en"); got != "English only" {
			t.Fatalf("String(only_en) = %q, want %q", got, "English only")
		}
	})

	t.Run("total miss returns the key and logs it once", func(t *testing.T) {
		t.Parallel()
		trEn, trFr := newTestTranslatorPair(t, enYAML, frYAML)

		// reportedMisses is process-global, so the key must be unique per run
		// or a repeated -count=N run would already have it deduped.
		missingKey := fmt.Sprintf("totally_missing_string_key_%d", time.Now().UnixNano())
		hook := &testMissHook{}
		log.AddHook(hook)
		t.Cleanup(func() { log.StandardLogger().ReplaceHooks(make(log.LevelHooks)) })

		if got := trFr.String(missingKey); got != missingKey {
			t.Fatalf("String(%s) = %q, want the key itself", missingKey, got)
		}
		if got := trEn.String(missingKey); got != missingKey {
			t.Fatalf("String(%s) on en = %q, want the key itself", missingKey, got)
		}
		if got := trFr.String(missingKey); got != missingKey {
			t.Fatalf("String(%s) second call = %q, want the key itself", missingKey, got)
		}

		// Parallel tests log unrelated warnings; count only entries naming
		// this run's key.
		var misses int
		for _, entry := range hook.Entries() {
			if strings.Contains(entry.Message, missingKey) {
				misses++
			}
		}
		if misses != 1 {
			t.Fatalf("logged %d miss entries for %s, want 1 (one per key)", misses, missingKey)
		}
	})
}

// testMissHook counts Warn-level entries so the miss test can assert the
// translation module logs a missing key exactly once per language.
type testMissHook struct {
	mu      sync.Mutex
	entries []*log.Entry
}

func (h *testMissHook) Levels() []log.Level { return log.AllLevels }

func (h *testMissHook) Fire(entry *log.Entry) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.entries = append(h.entries, entry)
	return nil
}

func (h *testMissHook) Entries() []*log.Entry {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]*log.Entry(nil), h.entries...)
}

func TestTranslator_GetStringSlice_ExistingAndMissingKeys(t *testing.T) {
	t.Parallel()

	const yamlContent = `
items:
  - one
  - two
`
	tr := newTestTranslator(t, yamlContent)

	items, err := tr.GetStringSlice("items")
	if err != nil {
		t.Fatalf("GetStringSlice(items) error = %v", err)
	}
	if len(items) != 2 || items[0] != "one" || items[1] != "two" {
		t.Fatalf("GetStringSlice(items) = %v, want [one two]", items)
	}

	_, err = tr.GetStringSlice("missing")
	if err == nil {
		t.Fatal("GetStringSlice(missing) error = nil, want ErrKeyNotFound")
	}
	if !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("GetStringSlice(missing) error = %v, want ErrKeyNotFound", err)
	}
}

func TestTranslator_GetStringSlice_FallsBackToDefaultLanguage(t *testing.T) {
	t.Parallel()

	cfg := DefaultManagerConfig()
	cfg.Loader.DefaultLanguage = "en"
	cfg.Loader.StrictMode = true

	lm := newTestLocaleManager()
	if err := lm.Initialize(&testLocaleFS, "testdata/locales", cfg); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	tr, err := lm.GetTranslator("es")
	if err != nil {
		t.Fatalf("GetTranslator(es) error = %v", err)
	}

	items, err := tr.GetStringSlice("items")
	if err != nil {
		t.Fatalf("GetStringSlice(items fallback) error = %v", err)
	}
	if len(items) != 2 || items[0] != "one" || items[1] != "two" {
		t.Fatalf("GetStringSlice(items fallback) = %v, want [one two]", items)
	}
}

// TestTranslator_GetStringSlice_ResultIsCallerOwned keeps callers free to mutate the
// returned slice: the index caches one slice per locale, so sharing it would leak one
// caller's edits into every later translation.
func TestTranslator_GetStringSlice_ResultIsCallerOwned(t *testing.T) {
	t.Parallel()

	const yamlContent = `
items:
  - one
  - two
`
	data, err := parseYAML([]byte(yamlContent))
	if err != nil {
		t.Fatalf("parseYAML() error = %v", err)
	}
	lm := &LocaleManager{defaultLang: "en", localeMaps: map[string]map[string]any{"en": data}}

	for name, tr := range map[string]*Translator{
		"indexed": {langCode: "en", manager: lm, data: data, index: buildLookupIndex(data)},
		"walking": {langCode: "en", manager: lm, data: data},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			first, err := tr.GetStringSlice("items")
			if err != nil {
				t.Fatalf("GetStringSlice(items) error = %v", err)
			}
			first[0] = "mutated"

			second, err := tr.GetStringSlice("items")
			if err != nil {
				t.Fatalf("second GetStringSlice(items) error = %v", err)
			}
			if second[0] != "one" {
				t.Fatalf("GetStringSlice(items)[0] = %q after caller mutation, want %q", second[0], "one")
			}
		})
	}
}

// A '%' inside a substituted value is user text: filling {name} placeholders
// must not hand the result to Sprintf, while %-templates still interpolate.
func TestTranslator_GetString_SubstitutedValuesAreNotFormatStrings(t *testing.T) {
	t.Parallel()

	const yamlContent = "feds_fedstat_reason: \"Banned in <b>{name}</b>: {reason}\"\n" +
		"hello: \"Hello, %s!\"\n" +
		"pair: \"%s and %s\"\n"
	tr := newTestTranslator(t, yamlContent)

	for _, tt := range []struct {
		key    string
		params TranslationParams
		want   string
	}{
		{key: "feds_fedstat_reason", params: TranslationParams{"name": "MyFed", "reason": "50%s off 100%d"}, want: "Banned in <b>MyFed</b>: 50%s off 100%d"},
		{key: "hello", params: TranslationParams{"name": "X"}, want: "Hello, X!"},
		{key: "pair", params: TranslationParams{"0": "a", "1": "b"}, want: "a and b"},
	} {
		got, err := tr.GetString(tt.key, tt.params)
		if err != nil {
			t.Fatalf("GetString(%s) error = %v", tt.key, err)
		}
		if got != tt.want {
			t.Fatalf("GetString(%s) = %q, want %q", tt.key, got, tt.want)
		}
	}
}
