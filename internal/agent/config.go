package agent

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type CheckConfig struct {
	Name           string `json:"name"`
	Kind           string `json:"kind"`
	Target         string `json:"target"`
	Executable     string `json:"executable,omitempty"`
	ExpectedStatus int    `json:"expectedStatus,omitempty"`
}
type Config struct {
	ServerURL       string        `json:"serverURL"`
	ProxyURL        string        `json:"proxyURL,omitempty"`
	Credential      string        `json:"credential"`
	ServerID        string        `json:"serverID"`
	IntervalSeconds int           `json:"intervalSeconds"`
	SpoolDirectory  string        `json:"spoolDirectory"`
	Checks          []CheckConfig `json:"checks"`
}

func Load(path string) (Config, error) {
	var c Config
	b, e := os.ReadFile(path)
	if e != nil {
		return c, e
	}
	e = json.Unmarshal(b, &c)
	if e != nil {
		return c, e
	}
	if c.IntervalSeconds == 0 {
		c.IntervalSeconds = 30
	}
	if c.IntervalSeconds < 10 || c.IntervalSeconds > 60 {
		return c, errors.New("intervalSeconds must be between 10 and 60")
	}
	if len(c.Checks) > 100 {
		return c, errors.New("maximum 100 checks")
	}
	seen := map[string]bool{}
	for _, check := range c.Checks {
		if check.Name == "" || len(check.Name) > 100 || seen[check.Name] || check.Target == "" {
			return c, errors.New("checks require unique names (1–100 characters) and a target")
		}
		seen[check.Name] = true
		switch check.Kind {
		case "service", "systemd", "windows", "process", "http", "tcp", "dns", "caddy", "xray":
		default:
			return c, errors.New("unsupported check kind: " + check.Kind)
		}
	}
	if c.SpoolDirectory == "" {
		c.SpoolDirectory = filepath.Join(filepath.Dir(path), "spool")
	} else if !filepath.IsAbs(c.SpoolDirectory) {
		c.SpoolDirectory = filepath.Join(filepath.Dir(path), c.SpoolDirectory)
	}
	c.ServerURL = strings.TrimRight(c.ServerURL, "/")
	if c.Credential == "" {
		return c, errors.New("enroll this agent first")
	}
	if e = ValidateProxy(c.ProxyURL); e != nil {
		return c, e
	}
	return c, ValidateURL(c.ServerURL)
}

// ValidateProxy accepts an empty value (no configured proxy) or a proxy address.
// Errors never repeat the value, because it can contain a password.
func ValidateProxy(raw string) error {
	if raw == "" {
		return nil
	}
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() == "" || u.Port() == "" || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return errors.New("proxyURL must look like socks5://127.0.0.1:1080 or http://127.0.0.1:8080")
	}
	switch u.Scheme {
	case "http", "https", "socks5", "socks5h":
		return nil
	}
	return errors.New("proxyURL must start with http://, https://, socks5://, or socks5h://")
}
func ValidateURL(raw string) error {
	u, e := url.Parse(raw)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return errors.New("serverURL must be an HTTPS origin")
	}
	if u.Scheme == "https" {
		return nil
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme == "http" && (u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()) {
		return nil
	}
	return errors.New("HTTPS is required except for local development")
}
func Save(path string, c Config) error {
	b, e := json.MarshalIndent(c, "", "  ")
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	temp := path + ".tmp"
	if e = os.WriteFile(temp, b, 0600); e != nil {
		return e
	}
	return os.Rename(temp, path)
}
