package config

import (
	"errors"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Address               string
	DatabasePath          string
	PublicURL             string
	WebDir                string
	SecureCookies         bool
	AuthAttemptsPerMinute int
	TrustedProxies        []netip.Prefix
	SetupToken            string
}

func FromEnvironment() (Config, error) {
	config := Config{
		Address:               value("S2D_ADDRESS", ":8080"),
		DatabasePath:          value("S2D_DATABASE_PATH", "./s2d.db"),
		PublicURL:             strings.TrimRight(value("S2D_PUBLIC_URL", "http://localhost:8080"), "/"),
		WebDir:                value("S2D_WEB_DIR", "./web/dist"),
		SecureCookies:         false,
		AuthAttemptsPerMinute: 20,
	}
	if raw := os.Getenv("S2D_SECURE_COOKIES"); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, errors.New("S2D_SECURE_COOKIES must be true or false")
		}
		config.SecureCookies = parsed
	}
	if raw := os.Getenv("S2D_AUTH_ATTEMPTS_PER_MINUTE"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 10000 {
			return Config{}, errors.New("S2D_AUTH_ATTEMPTS_PER_MINUTE must be between 1 and 10000")
		}
		config.AuthAttemptsPerMinute = parsed
	}
	if raw := strings.TrimSpace(os.Getenv("S2D_TRUSTED_PROXIES")); raw != "" {
		proxies, err := parseTrustedProxies(raw)
		if err != nil {
			return Config{}, err
		}
		config.TrustedProxies = proxies
	}
	config.SetupToken = strings.TrimSpace(os.Getenv("S2D_SETUP_TOKEN"))
	if config.SetupToken != "" && (len(config.SetupToken) < 16 || len(config.SetupToken) > 256) {
		return Config{}, errors.New("S2D_SETUP_TOKEN must be between 16 and 256 characters")
	}
	publicURL, err := url.Parse(config.PublicURL)
	if err != nil || publicURL.Host == "" || (publicURL.Scheme != "http" && publicURL.Scheme != "https") || (publicURL.Path != "" && publicURL.Path != "/") || publicURL.RawQuery != "" || publicURL.Fragment != "" {
		return Config{}, errors.New("S2D_PUBLIC_URL must be an absolute http or https origin without a path, query, or fragment")
	}
	if publicURL.Scheme == "https" {
		if os.Getenv("S2D_SECURE_COOKIES") == "" {
			config.SecureCookies = true
		} else if !config.SecureCookies {
			return Config{}, errors.New("S2D_SECURE_COOKIES must be true for an HTTPS public URL")
		}
	}
	return config, nil
}

// parseTrustedProxies reads a comma-separated list of IP addresses and CIDR
// ranges. A single address trusts only that address.
func parseTrustedProxies(raw string) ([]netip.Prefix, error) {
	var proxies []netip.Prefix
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			address, addressErr := netip.ParseAddr(entry)
			if addressErr != nil || address.Zone() != "" {
				return nil, errors.New("S2D_TRUSTED_PROXIES must be a comma-separated list of IP addresses or CIDR ranges")
			}
			address = address.Unmap()
			prefix = netip.PrefixFrom(address, address.BitLen())
		}
		proxies = append(proxies, prefix.Masked())
	}
	return proxies, nil
}

func value(name, fallback string) string {
	if current := strings.TrimSpace(os.Getenv(name)); current != "" {
		return current
	}
	return fallback
}
