package ssrf

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
)

var (
	ErrBlockedHost       = errors.New("stream URL host is blocked for security (SSRF protection)")
	ErrInvalidURL        = errors.New("stream URL is malformed")
	ErrUnsupportedScheme = errors.New("unsupported stream protocol scheme")
)

var (
	// Metadata IP blocked for all cloud environments
	metadataIP = net.ParseIP("169.254.169.254")

	// IPv4 Link-Local: 169.254.0.0/16
	_, linkLocalNet, _ = net.ParseCIDR("169.254.0.0/16")
	// IPv6 Link-Local: fe80::/10
	_, linkLocalV6Net, _ = net.ParseCIDR("fe80::/10")
	// IPv4 Loopback: 127.0.0.0/8
	_, loopbackNet, _ = net.ParseCIDR("127.0.0.0/8")
)

// Config allows tuning SSRF restrictions (e.g. for development/testing).
type Config struct {
	AllowLoopback bool
}

// DefaultConfig returns SSRF policy, respecting environment flags.
func DefaultConfig() Config {
	allowLoopback := os.Getenv("CERBERUS_ALLOW_LOOPBACK") == "true" ||
		os.Getenv("CERBERUS_ALLOW_LOOPBACK") == "1"
	return Config{
		AllowLoopback: allowLoopback,
	}
}

// ValidateStreamURL validates that the target URL is safe and does not target
// cloud metadata services or loopback interfaces (unless explicitly permitted).
func ValidateStreamURL(rawURL string, cfg ...Config) error {
	c := DefaultConfig()
	if len(cfg) > 0 {
		c = cfg[0]
	}

	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidURL, err)
	}

	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "rtsp", "rtsps", "http", "https":
		// Allowed schemes
	default:
		return fmt.Errorf("%w: %s (must be rtsp, rtsps, http, or https)", ErrUnsupportedScheme, scheme)
	}

	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("%w: missing host", ErrInvalidURL)
	}

	lowerHost := strings.ToLower(host)

	// Block cloud metadata hostnames
	if lowerHost == "metadata.google.internal" ||
		lowerHost == "instance-data" ||
		lowerHost == "169.254.169.254" {
		return fmt.Errorf("%w: cloud metadata service access is prohibited", ErrBlockedHost)
	}

	// Check loopback hostnames
	if !c.AllowLoopback {
		if lowerHost == "localhost" || strings.HasSuffix(lowerHost, ".localhost") {
			return fmt.Errorf("%w: localhost access is prohibited", ErrBlockedHost)
		}
	}

	// If host is a raw IP address
	ip := net.ParseIP(host)
	if ip != nil {
		return checkIP(ip, c)
	}

	return nil
}

func checkIP(ip net.IP, cfg Config) error {
	// Prohibit metadata IP directly
	if ip.Equal(metadataIP) {
		return fmt.Errorf("%w: IP %s is a reserved metadata endpoint", ErrBlockedHost, ip)
	}

	// Prohibit Link-Local
	if linkLocalNet.Contains(ip) || linkLocalV6Net.Contains(ip) {
		return fmt.Errorf("%w: Link-local IP %s is prohibited", ErrBlockedHost, ip)
	}

	// Prohibit Loopback unless allowed by config
	if !cfg.AllowLoopback {
		if ip.IsLoopback() || loopbackNet.Contains(ip) {
			return fmt.Errorf("%w: Loopback IP %s is prohibited", ErrBlockedHost, ip)
		}
	}

	return nil
}
