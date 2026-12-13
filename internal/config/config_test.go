package config

import "testing"

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDefaults(t *testing.T) {
	c, err := LoadFrom(env(map[string]string{"DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != "8080" || len(c.AllowedOrigins) != 1 || c.AllowedOrigins[0] != "https://blog.gistory.me" ||
		c.RateLimitPerMinute != 30 || !c.TrustProxyHeaders || !c.AutoMigrate {
		t.Errorf("%+v", c)
	}
}

func TestOverrides(t *testing.T) {
	c, err := LoadFrom(env(map[string]string{
		"DATABASE_URL":          "postgres://x",
		"PORT":                  "9000",
		"CORS_ALLOWED_ORIGINS":  "https://blog.gistory.me/, http://localhost:3000",
		"RATE_LIMIT_PER_MINUTE": "5",
		"TRUST_PROXY_HEADERS":   "false",
		"TRUSTED_PROXY_CIDRS":   "10.0.0.0/8, 127.0.0.1",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != "9000" || len(c.AllowedOrigins) != 2 || c.AllowedOrigins[0] != "https://blog.gistory.me" ||
		c.RateLimitPerMinute != 5 || c.TrustProxyHeaders || len(c.TrustedProxyCIDRs) != 2 {
		t.Errorf("%+v", c)
	}
}

func TestErrors(t *testing.T) {
	for name, m := range map[string]map[string]string{
		"no db":    {},
		"bad rate": {"DATABASE_URL": "x", "RATE_LIMIT_PER_MINUTE": "abc"},
		"neg rate": {"DATABASE_URL": "x", "RATE_LIMIT_PER_MINUTE": "-1"},
		"bad cidr": {"DATABASE_URL": "x", "TRUSTED_PROXY_CIDRS": "nope"},
		"bad bool": {"DATABASE_URL": "x", "TRUST_PROXY_HEADERS": "maybe"},
	} {
		if _, err := LoadFrom(env(m)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}
