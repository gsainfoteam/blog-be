// Package config loads runtime configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

const (
	defaultPort        = "8080"
	defaultCORSOrigin  = "https://blog.gistory.me"
	defaultRatePerMin  = 30
	maxAllowedRatePerM = 100000
)

type Config struct {
	Port        string
	DatabaseURL string

	// AllowedOrigins is the exact-match CORS origin allowlist.
	AllowedOrigins []string

	// RateLimitPerMinute is the per-IP limit for POST requests. 0 disables it.
	RateLimitPerMinute int

	// TrustProxyHeaders makes the server read the client IP from X-Forwarded-For.
	TrustProxyHeaders bool
	// TrustedProxyCIDRs, when non-empty, restricts header trust to requests whose
	// direct peer is inside one of these ranges.
	TrustedProxyCIDRs []netip.Prefix

	// AutoMigrate applies embedded SQL migrations at startup.
	AutoMigrate bool
}

// Load reads configuration using os.Getenv.
func Load() (Config, error) { return LoadFrom(os.Getenv) }

// LoadFrom reads configuration using the given lookup function (for tests).
func LoadFrom(get func(string) string) (Config, error) {
	var errs []error
	cfg := Config{
		Port:               valueOr(get("PORT"), defaultPort),
		DatabaseURL:        strings.TrimSpace(get("DATABASE_URL")),
		RateLimitPerMinute: defaultRatePerMin,
		TrustProxyHeaders:  true,
		AutoMigrate:        true,
	}
	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}

	cfg.AllowedOrigins = splitList(valueOr(get("CORS_ALLOWED_ORIGINS"), defaultCORSOrigin))
	for i, o := range cfg.AllowedOrigins {
		cfg.AllowedOrigins[i] = strings.TrimRight(o, "/")
	}

	if v := strings.TrimSpace(get("RATE_LIMIT_PER_MINUTE")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > maxAllowedRatePerM {
			errs = append(errs, fmt.Errorf("RATE_LIMIT_PER_MINUTE must be an integer in [0,%d]", maxAllowedRatePerM))
		} else {
			cfg.RateLimitPerMinute = n
		}
	}
	if v := strings.TrimSpace(get("TRUST_PROXY_HEADERS")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, errors.New("TRUST_PROXY_HEADERS must be a boolean"))
		}
		cfg.TrustProxyHeaders = b
	}
	for _, c := range splitList(get("TRUSTED_PROXY_CIDRS")) {
		p, err := parsePrefix(c)
		if err != nil {
			errs = append(errs, fmt.Errorf("TRUSTED_PROXY_CIDRS: %w", err))
			continue
		}
		cfg.TrustedProxyCIDRs = append(cfg.TrustedProxyCIDRs, p)
	}
	if v := strings.TrimSpace(get("AUTO_MIGRATE")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, errors.New("AUTO_MIGRATE must be a boolean"))
		}
		cfg.AutoMigrate = b
	}
	return cfg, errors.Join(errs...)
}

func parsePrefix(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		return netip.ParsePrefix(s)
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(a, a.BitLen()), nil
}

func valueOr(v, def string) string {
	if v = strings.TrimSpace(v); v != "" {
		return v
	}
	return def
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
