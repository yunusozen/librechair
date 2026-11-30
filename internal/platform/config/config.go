// Package config loads all deploy-specific settings from environment variables.
package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env         string // "development" | "production"
	HTTPAddr    string
	SiteName    string
	SiteURL     string // public base URL, used in emails and QR codes
	DatabaseURL string

	SessionTTL    time.Duration
	SecureCookies bool

	StorageDir string

	MailTransport   string // "smtp" (default) | "cloudflare" (Cloudflare Email Sending REST API over HTTPS)
	MailFrom        string
	SMTPHost        string
	SMTPPort        int
	SMTPUser        string
	SMTPPassword    string
	SMTPTLS         string // "starttls" | "tls" | "none"
	MailLogOnly     bool   // print emails to the log instead of sending (dev)
	AdminNotifyMail []string

	// Announcements to external mailing lists (calls for papers) are sent slowly, under a daily cap,
	// so a large list never exhausts the mail provider's quota needed by account and conference emails.
	AnnounceDailyLimit int // announcements dispatched per UTC day (0 = paused)
	AnnouncePerMinute  int // announcements dispatched per minute

	CloudflareAccountID  string // for MailTransport=cloudflare
	CloudflareEmailToken string // API token with "Email Sending: Edit"

	// Announce* optionally route announcements (throttled mail to external lists) through a
	// different provider than account and conference email. Empty AnnounceMailTransport = same mailer.
	AnnounceMailTransport        string
	AnnounceMailFrom             string
	AnnounceSMTPHost             string
	AnnounceSMTPPort             int
	AnnounceSMTPUser             string
	AnnounceSMTPPassword         string
	AnnounceSMTPTLS              string
	AnnounceCloudflareAccountID  string
	AnnounceCloudflareEmailToken string

	GotenbergURL string // PDF rendering service; empty -> use local Chrome
	ChromePath   string

	AIProvider      string // "anthropic" (default) | "fake" (canned output for development and tests)
	AnthropicAPIKey string
	AIModel         string
	AIEffort        string
	AIMaxPDFMB      int

	RunWorkerInProcess bool // serve also processes background jobs (small installs, dev)
	TrustProxy         bool // honour X-Forwarded-For (only behind a reverse proxy)
}

func (c Config) IsDev() bool { return c.Env != "production" }

// AnnouncementMail returns the config to build the announcement mailer from, and false when
// announcements share the main mailer (ANNOUNCE_MAIL_TRANSPORT unset).
func (c Config) AnnouncementMail() (Config, bool) {
	if c.AnnounceMailTransport == "" {
		return c, false
	}
	a := c
	a.MailTransport = c.AnnounceMailTransport
	a.MailFrom = c.AnnounceMailFrom
	a.SMTPHost, a.SMTPPort, a.SMTPUser = c.AnnounceSMTPHost, c.AnnounceSMTPPort, c.AnnounceSMTPUser
	a.SMTPPassword, a.SMTPTLS = c.AnnounceSMTPPassword, c.AnnounceSMTPTLS
	a.CloudflareAccountID, a.CloudflareEmailToken = c.AnnounceCloudflareAccountID, c.AnnounceCloudflareEmailToken
	return a, true
}

// AIAvailable reports whether AI reviewer assistance can run on this server.
func (c Config) AIAvailable() bool {
	return c.AIProvider == "fake" || (c.AIProvider == "anthropic" && c.AnthropicAPIKey != "")
}

// Load reads .env (if present) and the process environment.
func Load() (Config, error) {
	loadDotEnv(".env")
	c := Config{
		Env:                  get("APP_ENV", "development"),
		HTTPAddr:             get("HTTP_ADDR", ":8080"),
		SiteName:             get("SITE_NAME", "LibreChair"),
		SiteURL:              strings.TrimRight(get("SITE_URL", "http://localhost:5173"), "/"),
		DatabaseURL:          get("DATABASE_URL", "postgres://localhost:5432/librechair?sslmode=disable"),
		SessionTTL:           time.Duration(getInt("SESSION_TTL_HOURS", 24*14)) * time.Hour,
		StorageDir:           get("STORAGE_DIR", "var/storage"),
		MailFrom:             get("MAIL_FROM", "LibreChair <no-reply@localhost>"),
		MailTransport:        get("MAIL_TRANSPORT", "smtp"),
		CloudflareAccountID:  get("CLOUDFLARE_ACCOUNT_ID", ""),
		CloudflareEmailToken: get("CLOUDFLARE_EMAIL_TOKEN", ""),
		SMTPHost:             get("SMTP_HOST", ""),
		SMTPPort:             getInt("SMTP_PORT", 587),
		SMTPUser:             get("SMTP_USER", ""),
		SMTPPassword:         get("SMTP_PASSWORD", ""),
		SMTPTLS:              get("SMTP_TLS", "starttls"),
		GotenbergURL:         get("GOTENBERG_URL", ""),
		ChromePath:           get("CHROME_PATH", ""),
		AIProvider:           get("AI_PROVIDER", "anthropic"),
		AnthropicAPIKey:      get("ANTHROPIC_API_KEY", ""),
		AIMaxPDFMB:           getInt("AI_MAX_PDF_MB", 30),
		AIModel:              get("AI_MODEL", "claude-opus-5-5"),
		AIEffort:             get("AI_EFFORT", "high"),
		RunWorkerInProcess:   getBool("RUN_WORKER_IN_PROCESS", true),
		TrustProxy:           getBool("TRUST_PROXY", false),
		AnnounceDailyLimit:   getInt("MAIL_ANNOUNCE_DAILY_LIMIT", 100),
		AnnouncePerMinute:    getInt("MAIL_ANNOUNCE_PER_MINUTE", 2),
	}
	c.AnnounceMailTransport = get("ANNOUNCE_MAIL_TRANSPORT", "")
	c.AnnounceMailFrom = get("ANNOUNCE_MAIL_FROM", c.MailFrom)
	c.AnnounceSMTPHost = get("ANNOUNCE_SMTP_HOST", "")
	c.AnnounceSMTPPort = getInt("ANNOUNCE_SMTP_PORT", 587)
	c.AnnounceSMTPUser = get("ANNOUNCE_SMTP_USER", "")
	c.AnnounceSMTPPassword = get("ANNOUNCE_SMTP_PASSWORD", "")
	c.AnnounceSMTPTLS = get("ANNOUNCE_SMTP_TLS", "starttls")
	c.AnnounceCloudflareAccountID = get("ANNOUNCE_CLOUDFLARE_ACCOUNT_ID", c.CloudflareAccountID)
	c.AnnounceCloudflareEmailToken = get("ANNOUNCE_CLOUDFLARE_EMAIL_TOKEN", c.CloudflareEmailToken)
	if c.AnnounceMailTransport != "" && c.AnnounceMailTransport != "smtp" && c.AnnounceMailTransport != "cloudflare" {
		return c, fmt.Errorf("ANNOUNCE_MAIL_TRANSPORT must be smtp, cloudflare or empty")
	}
	if c.AnnounceMailTransport == "smtp" && c.AnnounceSMTPHost == "" {
		return c, fmt.Errorf("ANNOUNCE_SMTP_HOST is required when ANNOUNCE_MAIL_TRANSPORT=smtp")
	}
	c.SecureCookies = getBool("SECURE_COOKIES", !c.IsDev())
	mailConfigured := c.SMTPHost != "" || (c.MailTransport == "cloudflare" && c.CloudflareAccountID != "" && c.CloudflareEmailToken != "")
	c.MailLogOnly = getBool("MAIL_LOG_ONLY", !mailConfigured)
	for _, e := range strings.Split(get("ADMIN_NOTIFY_EMAILS", ""), ",") {
		if e = strings.TrimSpace(e); e != "" {
			c.AdminNotifyMail = append(c.AdminNotifyMail, e)
		}
	}
	if !c.IsDev() && c.SiteURL == "" {
		return c, fmt.Errorf("SITE_URL is required in production")
	}
	return c, nil
}

func get(k, def string) string {
	if v, ok := os.LookupEnv(k); ok {
		return v
	}
	return def
}

func getInt(k string, def int) int {
	if v, err := strconv.Atoi(get(k, "")); err == nil {
		return v
	}
	return def
}

func getBool(k string, def bool) bool {
	switch strings.ToLower(get(k, "")) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

// loadDotEnv sets variables from a simple KEY=VALUE file without overriding the real environment.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"'`)
		if _, exists := os.LookupEnv(k); !exists {
			os.Setenv(k, v)
		}
	}
}
