package config

import (
	"os"
	"testing"
	"time"
)

// Not parallel: it mutates os.Args.
func TestIsCliModeActive(t *testing.T) {
	saveArgs := os.Args
	defer func() { os.Args = saveArgs }()

	for _, tc := range []struct {
		args []string
		want bool
	}{
		{args: nil, want: false},
		{args: []string{"start"}, want: false},
		{args: []string{"--version"}, want: true},
		{args: []string{"-version"}, want: true},
		{args: []string{"-v"}, want: true},
		{args: []string{"--health"}, want: true},
		{args: []string{"-health"}, want: true},
		{args: []string{"run", "--version"}, want: true},
	} {
		os.Args = append([]string{"binary"}, tc.args...)
		if got := isCliModeActive(); got != tc.want {
			t.Errorf("isCliModeActive() with args %v = %v, want %v", tc.args, got, tc.want)
		}
	}
}

// t.Parallel() because t.Setenv() is incompatible with parallel execution.
func TestLoadConfig(t *testing.T) {
	t.Run("ENABLED_LOCALES unset falls back to en", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("ENABLED_LOCALES", "")

		cfg, err := LoadConfig()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(cfg.ValidLangCodes) != 1 || cfg.ValidLangCodes[0] != "en" {
			t.Errorf("ValidLangCodes: got %v, want [en]", cfg.ValidLangCodes)
		}
	})

	t.Run("local cache settings", func(t *testing.T) {
		cases := []struct {
			name, ttl, maxEntries string
			wantTTL, wantMax      int
		}{
			{name: "unset uses defaults", wantTTL: 10, wantMax: 50000},
			{name: "explicit zero disables", ttl: "0", wantTTL: 0, wantMax: 50000},
			{name: "typo falls back to default", ttl: "ten", maxEntries: "lots", wantTTL: 10, wantMax: 50000},
			{name: "explicit values kept", ttl: "30", maxEntries: "1000", wantTTL: 30, wantMax: 1000},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Setenv("BOT_TOKEN", "tk")
				t.Setenv("OWNER_ID", "1")
				t.Setenv("MESSAGE_DUMP", "1")
				t.Setenv("DATABASE_URL", "postgres://localhost/test")
				t.Setenv("REDIS_ADDRESS", "localhost:6379")
				t.Setenv("HTTP_PORT", "8080")
				t.Setenv("CACHE_LOCAL_TTL", tc.ttl)
				t.Setenv("CACHE_LOCAL_MAX_ENTRIES", tc.maxEntries)

				cfg, err := LoadConfig()
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if cfg.CacheLocalTTLSeconds != tc.wantTTL {
					t.Errorf("CacheLocalTTLSeconds: got %d, want %d", cfg.CacheLocalTTLSeconds, tc.wantTTL)
				}
				if cfg.CacheLocalMaxEntries != tc.wantMax {
					t.Errorf("CacheLocalMaxEntries: got %d, want %d", cfg.CacheLocalMaxEntries, tc.wantMax)
				}
			})
		}
	})

	t.Run("out-of-range CACHE_LOCAL_TTL is rejected", func(t *testing.T) {
		t.Setenv("BOT_TOKEN", "tk")
		t.Setenv("OWNER_ID", "1")
		t.Setenv("MESSAGE_DUMP", "1")
		t.Setenv("DATABASE_URL", "postgres://localhost/test")
		t.Setenv("REDIS_ADDRESS", "localhost:6379")
		t.Setenv("HTTP_PORT", "8080")
		t.Setenv("CACHE_LOCAL_TTL", "301")

		if _, err := LoadConfig(); err == nil {
			t.Fatal("LoadConfig() error = nil, want CACHE_LOCAL_TTL range error")
		}
	})

	t.Run("REDIS_TLS_INSECURE_SKIP_VERIFY", func(t *testing.T) {
		for env, want := range map[string]bool{"": false, "true": true} {
			t.Run("env="+env, func(t *testing.T) {
				t.Setenv("BOT_TOKEN", "tk")
				t.Setenv("OWNER_ID", "1")
				t.Setenv("MESSAGE_DUMP", "1")
				t.Setenv("DATABASE_URL", "postgres://localhost/test")
				t.Setenv("REDIS_ADDRESS", "")
				t.Setenv("REDIS_URL", "rediss://:secret@redis.example.com:6380")
				t.Setenv("HTTP_PORT", "8080")
				t.Setenv("REDIS_TLS_INSECURE_SKIP_VERIFY", env)

				cfg, err := LoadConfig()
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if cfg.RedisTLSInsecureSkipVerify != want {
					t.Fatalf("RedisTLSInsecureSkipVerify = %v, want %v", cfg.RedisTLSInsecureSkipVerify, want)
				}
			})
		}
	})

	t.Run("ENABLE_DIGEST", func(t *testing.T) {
		for _, tc := range []struct {
			env  string
			want bool
		}{
			{"", true},
			{"false", false},
		} {
			t.Run("env="+tc.env, func(t *testing.T) {
				setRequiredEnv(t)
				t.Setenv("ENABLE_DIGEST", tc.env)

				cfg, err := LoadConfig()
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if cfg.EnableDigest != tc.want {
					t.Fatalf("EnableDigest = %v, want %v", cfg.EnableDigest, tc.want)
				}
			})
		}
	})

	t.Run("DIGEST_INTERVAL", func(t *testing.T) {
		for _, tc := range []struct {
			env  string
			want time.Duration
		}{
			{"", time.Hour},
			{"30m", 30 * time.Minute},
		} {
			t.Run("env="+tc.env, func(t *testing.T) {
				setRequiredEnv(t)
				t.Setenv("DIGEST_INTERVAL", tc.env)

				cfg, err := LoadConfig()
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if cfg.DigestInterval != tc.want {
					t.Fatalf("DigestInterval = %v, want %v", cfg.DigestInterval, tc.want)
				}
			})
		}
	})
}

// A digest cadence typo fails startup instead of silently running hourly.
func TestDigestConfigRejectsInvalidInterval(t *testing.T) {
	for _, raw := range []string{"soon", "0s", "-5m"} {
		t.Run("env="+raw, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv("DIGEST_INTERVAL", raw)
			if _, err := LoadConfig(); err == nil {
				t.Fatalf("LoadConfig() accepted DIGEST_INTERVAL=%q", raw)
			}
		})
	}
}

func setPanelTestRequiredEnv(t *testing.T) {
	t.Helper()
	t.Setenv("BOT_TOKEN", "tk")
	t.Setenv("OWNER_ID", "1")
	t.Setenv("MESSAGE_DUMP", "1")
	t.Setenv("DATABASE_URL", "postgres://localhost/test")
	t.Setenv("REDIS_ADDRESS", "redis:6379")
	t.Setenv("REDIS_URL", "")
	t.Setenv("HTTP_PORT", "8080")
}

func TestPanelConfigDefaultsDisabled(t *testing.T) {
	setPanelTestRequiredEnv(t)
	t.Setenv("PANEL_ENABLED", "")
	t.Setenv("PANEL_PUBLIC_URL", "")
	t.Setenv("PANEL_MINIAPP_SHORTNAME", "")
	t.Setenv("PANEL_SESSION_MAX_AGE", "")

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.PanelEnabled {
		t.Fatal("PanelEnabled = true with no PANEL_ENABLED, want false")
	}
	if cfg.PanelSessionMaxAge != time.Hour {
		t.Fatalf("PanelSessionMaxAge = %v, want 1h", cfg.PanelSessionMaxAge)
	}
}

func TestPanelConfigEnabled(t *testing.T) {
	setPanelTestRequiredEnv(t)
	t.Setenv("PANEL_ENABLED", "true")
	t.Setenv("PANEL_PUBLIC_URL", "https://panel.example.com/")
	t.Setenv("PANEL_MINIAPP_SHORTNAME", "@alita_panel")
	t.Setenv("PANEL_SESSION_MAX_AGE", "12h")
	t.Setenv("DEBUG", "false")

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cfg.PanelEnabled {
		t.Fatal("PanelEnabled = false, want true")
	}
	if cfg.PanelPublicURL != "https://panel.example.com" {
		t.Fatalf("PanelPublicURL = %q, want the trailing slash trimmed", cfg.PanelPublicURL)
	}
	if cfg.PanelMiniAppShortName != "alita_panel" {
		t.Fatalf("PanelMiniAppShortName = %q, want the leading @ trimmed", cfg.PanelMiniAppShortName)
	}
	if cfg.PanelSessionMaxAge != 12*time.Hour {
		t.Fatalf("PanelSessionMaxAge = %v, want 12h", cfg.PanelSessionMaxAge)
	}
}

func TestPanelConfigValidation(t *testing.T) {
	t.Run("public URL required when enabled", func(t *testing.T) {
		setPanelTestRequiredEnv(t)
		t.Setenv("PANEL_ENABLED", "true")
		t.Setenv("PANEL_PUBLIC_URL", "")
		if _, err := LoadConfig(); err == nil {
			t.Fatal("expected an error for PANEL_ENABLED without PANEL_PUBLIC_URL")
		}
	})

	t.Run("http rejected unless debug", func(t *testing.T) {
		setPanelTestRequiredEnv(t)
		t.Setenv("PANEL_ENABLED", "true")
		t.Setenv("PANEL_PUBLIC_URL", "http://panel.example.com")
		t.Setenv("DEBUG", "false")
		if _, err := LoadConfig(); err == nil {
			t.Fatal("expected an error for a non-HTTPS PANEL_PUBLIC_URL")
		}

		t.Setenv("DEBUG", "true")
		if _, err := LoadConfig(); err != nil {
			t.Fatalf("unexpected error with DEBUG=true: %v", err)
		}
	})

	t.Run("invalid session age fails startup", func(t *testing.T) {
		setPanelTestRequiredEnv(t)
		t.Setenv("PANEL_SESSION_MAX_AGE", "24 hours")
		if _, err := LoadConfig(); err == nil {
			t.Fatal("expected an error for a non-duration PANEL_SESSION_MAX_AGE")
		}
	})

	t.Run("session age above the cap fails startup", func(t *testing.T) {
		setPanelTestRequiredEnv(t)
		t.Setenv("PANEL_SESSION_MAX_AGE", "25h")
		if _, err := LoadConfig(); err == nil {
			t.Fatal("expected an error for PANEL_SESSION_MAX_AGE above 24h")
		}
	})

	t.Run("session age at the cap succeeds", func(t *testing.T) {
		setPanelTestRequiredEnv(t)
		t.Setenv("PANEL_SESSION_MAX_AGE", "24h")
		cfg, err := LoadConfig()
		if err != nil {
			t.Fatalf("unexpected error for PANEL_SESSION_MAX_AGE=24h: %v", err)
		}
		if cfg.PanelSessionMaxAge != MaxPanelSessionMaxAge {
			t.Fatalf("PanelSessionMaxAge = %v, want %v", cfg.PanelSessionMaxAge, MaxPanelSessionMaxAge)
		}
	})
}

func TestPPROFConfigValidation(t *testing.T) {
	t.Run("pprof without a metrics token fails startup", func(t *testing.T) {
		setPanelTestRequiredEnv(t)
		t.Setenv("ENABLE_PPROF", "true")
		t.Setenv("METRICS_AUTH_TOKEN", "")
		if _, err := LoadConfig(); err == nil {
			t.Fatal("expected an error for ENABLE_PPROF=true without METRICS_AUTH_TOKEN")
		}
	})

	t.Run("pprof with a metrics token succeeds", func(t *testing.T) {
		setPanelTestRequiredEnv(t)
		t.Setenv("ENABLE_PPROF", "true")
		t.Setenv("METRICS_AUTH_TOKEN", "pprof-token-9f3a")
		cfg, err := LoadConfig()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !cfg.EnablePPROF {
			t.Fatal("EnablePPROF = false, want true")
		}
	})
}

func TestRedisEnvParsingPure(t *testing.T) {
	tests := []struct {
		name         string
		redisAddr    string
		redisPass    string
		redisURL     string
		wantAddr     string
		wantPassword string
	}{
		{
			name:         "explicit address and password take precedence",
			redisAddr:    "redis.internal:6379",
			redisPass:    "direct-password",
			redisURL:     "redis://:url-password@example.com:6380",
			wantAddr:     "redis.internal:6379",
			wantPassword: "direct-password",
		},
		{
			name:      "explicit address ignores URL credentials",
			redisAddr: "redis.internal:6379",
			redisURL:  "redis://:stale@example.com:6380",
			wantAddr:  "redis.internal:6379",
		},
		{
			name:         "url supplies host and password",
			redisURL:     "redis://:secret@example.com:6380/1",
			wantAddr:     "example.com:6380",
			wantPassword: "secret",
		},
		{
			name:         "url with username supplies its password",
			redisURL:     "redis://user:pass123@host:6380",
			wantAddr:     "host:6380",
			wantPassword: "pass123",
		},
		{
			name:     "url without userinfo has no password",
			redisURL: "redis://host:6380",
			wantAddr: "host:6380",
		},
		{
			name:     "url with username only has no password",
			redisURL: "redis://user@host:6380",
			wantAddr: "host:6380",
		},
		{
			name:     "invalid url returns empty values",
			redisURL: "://bad-url",
		},
		{
			name: "empty env returns empty values",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("REDIS_ADDRESS", tc.redisAddr)
			t.Setenv("REDIS_PASSWORD", tc.redisPass)
			t.Setenv("REDIS_URL", tc.redisURL)

			if got := getRedisAddress(); got != tc.wantAddr {
				t.Fatalf("getRedisAddress() = %q, want %q", got, tc.wantAddr)
			}
			if got := getRedisPassword(); got != tc.wantPassword {
				t.Fatalf("getRedisPassword() = %q, want %q", got, tc.wantPassword)
			}
		})
	}
}
