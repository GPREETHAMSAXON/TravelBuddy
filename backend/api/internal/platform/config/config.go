// Package config loads and validates service configuration from environment
// variables. Every setting has one name, one default and one validation rule,
// and the service refuses to start on invalid configuration.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Env is the deployment environment.
type Env string

const (
	EnvLocal      Env = "local"
	EnvStaging    Env = "staging"
	EnvProduction Env = "production"
)

// Config is the complete runtime configuration of the core API.
type Config struct {
	Env      Env
	HTTPAddr string

	DatabaseURL     string
	DBMaxConns      int32
	DBMinConns      int32
	DBConnectWait   time.Duration
	ShutdownTimeout time.Duration

	LogLevel  string // debug | info | warn | error
	LogFormat string // json | text

	// TrustProxy makes the API read the client IP from X-Forwarded-For.
	// Enable only behind a load balancer that sets the header (AWS ALB).
	TrustProxy         bool
	CORSAllowedOrigins []string
	MaxBodyBytes       int64
	RateLimitRPS       float64
	RateLimitBurst     int
	// Sign-in, sign-up, one-time codes and two-factor share a stricter
	// per-IP budget: AuthRateBurst at once, refilled at AuthRateRPS.
	AuthRateRPS   float64
	AuthRateBurst int

	AIServiceURL string

	// MetricsEMF writes CloudWatch metrics to stdout (always on outside
	// local; set METRICS_EMF=true to see them locally).
	MetricsEMF bool

	// DefaultCity is the city slug used when a client names none
	// (the assistant, quick actions). Adding a city needs no code change.
	DefaultCity string

	Auth     AuthConfig
	Media    MediaConfig
	KYC      KYCConfig
	Live     LiveConfig
	Pay      PaymentConfig
	SOS      SOSConfig
	Partners PartnerConfig
	AI       AssistantConfig
}

// AssistantConfig configures the AI assistant (Phase 8).
type AssistantConfig struct {
	// InternalAddr serves the tools the AI service calls back into. It must
	// never be exposed publicly (in AWS the AI service is a sidecar in the
	// same task, so it is only reachable on localhost).
	InternalAddr string
	// InternalToken is shared with the AI service both ways
	// (X-Internal-Token). At least 32 characters outside local.
	InternalToken       string
	PerMinute           int
	DailyMessages       int
	UserDailyCostMicros int64
	DailyBudgetMicros   int64
}

// SOSConfig configures SOS alerts (Phase 7).
type SOSConfig struct {
	// SMSProvider is "log" (local and staging) or "msg91".
	SMSProvider  string
	MSG91AuthKey string // secret
	// DLT-registered MSG91 templates with variables ##name## and ##link##.
	MSG91AlertTemplate    string
	MSG91AllClearTemplate string
}

// PaymentConfig configures payments and payouts (Phase 6).
type PaymentConfig struct {
	// Enabled requires payment before a booking is confirmed. Off, an
	// accepted booking confirms at once (the Phase 5 behaviour).
	Enabled bool
	// Provider is "fake" (in-memory gateway, local and tests only) or
	// "razorpay".
	Provider          string
	KeyID             string // rzp_test_... or rzp_live_...
	KeySecret         string // secret
	WebhookSecret     string // secret
	CommissionPercent int
}

// LiveConfig configures real-time delivery and push (Phase 5).
type LiveConfig struct {
	// ValkeyURL fans live events out across API instances:
	// redis://valkey:6379 locally, rediss://<host>:6379 (TLS) in AWS.
	// Empty locally means one instance with an in-process bus.
	ValkeyURL string
	// PushProvider is "log" (write pushes to the log) or "fcm".
	PushProvider string
	// FCMCredentialsJSON is the Firebase service-account key (secret).
	FCMCredentialsJSON string
	// BackgroundJobs runs the outbox dispatcher and booking timers in this
	// process. Every instance may run them; work is claimed row by row.
	BackgroundJobs bool
}

// KYCConfig configures identity verification (Phase 3).
type KYCConfig struct {
	// Bucket is the private bucket for document images. It shares the S3
	// endpoint and credentials of MediaConfig but never gets a CDN.
	Bucket   string
	Provider string // "stub" (local/staging only) or "manual" (human review only); a vendor later
	// IDHashSecret keys fingerprints of ID numbers (base64, >= 32 bytes).
	// Rotating it breaks duplicate detection for older cases.
	IDHashSecret string
	// APIPublicURL is this API's public base URL, used for the DigiLocker
	// callback.
	APIPublicURL string
	// AppReturnURL is where the browser goes after DigiLocker.
	AppReturnURL string
}

// PartnerConfig lists the partner adapters per vertical (Phase 10).
type PartnerConfig struct {
	Hotels    []string // "stub" (not in production) or partner adapters
	Rentals   []string
	Transport []string // "fares" (our typical-fare table) and partner adapters
	// LinkSecret signs "book with partner" redirect links. Required
	// outside local (>= 32 characters); locally a random one is used.
	LinkSecret string
}

func (p PartnerConfig) validate(env Env) []error {
	var errs []error
	known := map[string][]string{"PARTNER_HOTEL_PROVIDERS": {"stub"}, "PARTNER_RENTAL_PROVIDERS": {"stub"}, "PARTNER_TRANSPORT_PROVIDERS": {"fares"}}
	for name, list := range map[string][]string{"PARTNER_HOTEL_PROVIDERS": p.Hotels, "PARTNER_RENTAL_PROVIDERS": p.Rentals, "PARTNER_TRANSPORT_PROVIDERS": p.Transport} {
		for _, v := range list {
			if !slices.Contains(known[name], v) {
				errs = append(errs, fmt.Errorf("%s: unknown provider %q (known: %s)", name, v, strings.Join(known[name], ", ")))
			}
			if v == "stub" && env == EnvProduction {
				errs = append(errs, fmt.Errorf("%s=stub is not allowed in production: sample offers must never reach travellers", name))
			}
		}
	}
	if env != EnvLocal && len(p.LinkSecret) < 32 {
		errs = append(errs, errors.New("PARTNER_LINK_SECRET must be at least 32 characters outside local"))
	}
	return errs
}

// MediaConfig points at the S3 bucket for photos (Phase 2).
type MediaConfig struct {
	Bucket         string
	Region         string
	Endpoint       string // API-side S3 URL
	PublicEndpoint string // S3 URL in presigned links for the app; empty = Endpoint
	PathStyle      bool
	AccessKeyID    string // local only; in AWS the ECS task role is used
	SecretKey      string
	PublicBaseURL  string // CDN base for processed files; empty = presigned links

	// Content (admin panel): a bucket anyone may read, holding the photos
	// and videos of destinations, hotels, reels and home banners.
	ContentBucket        string
	ContentPublicBaseURL string // base URL of objects in it; empty = <S3_PUBLIC_ENDPOINT or S3_ENDPOINT>/<bucket>
}

// AuthConfig holds identity settings (Phase 1).
type AuthConfig struct {
	// JWTSigningKey is a standard-base64 Ed25519 seed. Required outside
	// local; locally an ephemeral key is generated when it is empty.
	JWTSigningKey string
	JWTKeyID      string
	// JWTPreviousKeys keeps old public keys valid during rotation:
	// "kid1=base64pub,kid2=base64pub".
	JWTPreviousKeys string
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	SessionMaxAge   time.Duration

	// OTPSecret keys the HMAC over one-time codes (base64, >= 32 bytes).
	OTPSecret string

	GoogleClientIDs []string
	// FirebaseProjectID turns on phone sign-in through Firebase Authentication.
	FirebaseProjectID string

	SMSProvider string // "log" (local/staging only) | "msg91" | "firebase" (the app verifies phones; the API sends no SMS codes)
	// MSG91 one-time-code SMS: a DLT template with the variable ##otp##.
	MSG91AuthKey       string
	MSG91OTPTemplateID string
	EmailProvider      string // "log" (local/staging only) | "smtp"
	SMTPHost           string
	SMTPPort           int
	SMTPUsername       string
	SMTPPassword       string
	EmailFrom          string

	// AdminMFARequired makes admin routes need two-factor authentication.
	// Default: on everywhere but local; production refuses to turn it off.
	AdminMFARequired bool

	// Current legal document versions. Sign-up must accept these exactly.
	TermsVersion   string
	PrivacyVersion string
}

// Load reads configuration from the process environment.
func Load() (Config, error) { return LoadFrom(os.LookupEnv) }

// LoadFrom reads configuration through lookup, which makes it testable.
func LoadFrom(lookup func(string) (string, bool)) (Config, error) {
	p := parser{lookup: lookup}

	cfg := Config{
		Env:      Env(p.str("APP_ENV", string(EnvLocal))),
		HTTPAddr: p.str("HTTP_ADDR", ":8080"),

		DatabaseURL:     p.str("DATABASE_URL", ""),
		DBMaxConns:      int32(p.integer("DB_MAX_CONNS", 20)),
		DBMinConns:      int32(p.integer("DB_MIN_CONNS", 2)),
		DBConnectWait:   p.duration("DB_CONNECT_WAIT", 30*time.Second),
		ShutdownTimeout: p.duration("SHUTDOWN_TIMEOUT", 20*time.Second),

		LogLevel:  strings.ToLower(p.str("LOG_LEVEL", "info")),
		LogFormat: strings.ToLower(p.str("LOG_FORMAT", "json")),

		TrustProxy:         p.boolean("TRUST_PROXY", false),
		CORSAllowedOrigins: p.list("CORS_ALLOWED_ORIGINS"),
		MaxBodyBytes:       int64(p.integer("MAX_BODY_BYTES", 1<<20)),
		RateLimitRPS:       p.float("RATE_LIMIT_RPS", 10),
		RateLimitBurst:     p.integer("RATE_LIMIT_BURST", 30),
		AuthRateRPS:        p.float("AUTH_RATE_LIMIT_RPS", 0.2),
		AuthRateBurst:      p.integer("AUTH_RATE_LIMIT_BURST", 10),

		AIServiceURL: p.str("AI_SERVICE_URL", "http://localhost:8090"),
		MetricsEMF:   p.boolean("METRICS_EMF", false),
		DefaultCity:  strings.ToLower(p.str("DEFAULT_CITY", "visakhapatnam")),

		Auth: AuthConfig{
			JWTSigningKey:      p.str("JWT_SIGNING_KEY", ""),
			JWTKeyID:           p.str("JWT_KEY_ID", "k1"),
			JWTPreviousKeys:    p.str("JWT_PREVIOUS_KEYS", ""),
			AccessTokenTTL:     p.duration("ACCESS_TOKEN_TTL", 15*time.Minute),
			RefreshTokenTTL:    p.duration("REFRESH_TOKEN_TTL", 30*24*time.Hour),
			SessionMaxAge:      p.duration("SESSION_MAX_AGE", 90*24*time.Hour),
			OTPSecret:          p.str("OTP_SECRET", ""),
			GoogleClientIDs:    p.list("GOOGLE_CLIENT_IDS"),
			FirebaseProjectID:  p.str("FIREBASE_PROJECT_ID", ""),
			SMSProvider:        strings.ToLower(p.str("SMS_PROVIDER", "log")),
			MSG91AuthKey:       p.str("MSG91_AUTH_KEY", ""),
			MSG91OTPTemplateID: p.str("MSG91_OTP_TEMPLATE_ID", ""),
			EmailProvider:      strings.ToLower(p.str("EMAIL_PROVIDER", "log")),
			SMTPHost:           p.str("SMTP_HOST", ""),
			SMTPPort:           p.integer("SMTP_PORT", 587),
			SMTPUsername:       p.str("SMTP_USERNAME", ""),
			SMTPPassword:       p.str("SMTP_PASSWORD", ""),
			EmailFrom:          p.str("EMAIL_FROM", "TravelBuddy <no-reply@travelbuddy.app>"),
			AdminMFARequired:   p.boolean("ADMIN_MFA_REQUIRED", Env(p.str("APP_ENV", string(EnvLocal))) != EnvLocal),
			TermsVersion:       p.str("TERMS_VERSION", "2026-12-01"),
			PrivacyVersion:     p.str("PRIVACY_VERSION", "2026-12-01"),
		},
	}

	region := p.str("S3_REGION", "ap-south-1")
	cfg.Media = MediaConfig{
		Bucket:         p.str("S3_BUCKET", ""),
		Region:         region,
		Endpoint:       p.str("S3_ENDPOINT", "https://s3."+region+".amazonaws.com"),
		PublicEndpoint: p.str("S3_PUBLIC_ENDPOINT", ""),
		PathStyle:      p.boolean("S3_FORCE_PATH_STYLE", false),
		AccessKeyID:    p.str("S3_ACCESS_KEY_ID", ""),
		SecretKey:      p.str("S3_SECRET_ACCESS_KEY", ""),
		PublicBaseURL:  p.str("MEDIA_PUBLIC_BASE_URL", ""),

		ContentBucket:        p.str("CONTENT_S3_BUCKET", "travelbuddy-content"),
		ContentPublicBaseURL: p.str("CONTENT_PUBLIC_BASE_URL", ""),
	}

	cfg.KYC = KYCConfig{
		Bucket:       p.str("KYC_S3_BUCKET", ""),
		Provider:     strings.ToLower(p.str("KYC_PROVIDER", "stub")),
		IDHashSecret: p.str("KYC_ID_HASH_SECRET", ""),
		APIPublicURL: strings.TrimRight(p.str("API_PUBLIC_URL", "http://localhost:8080"), "/"),
		AppReturnURL: p.str("KYC_APP_RETURN_URL", "travelbuddy://kyc-complete"),
	}

	cfg.Live = LiveConfig{
		ValkeyURL:          p.str("VALKEY_URL", ""),
		PushProvider:       strings.ToLower(p.str("PUSH_PROVIDER", "log")),
		FCMCredentialsJSON: p.str("FCM_CREDENTIALS_JSON", ""),
		BackgroundJobs:     p.boolean("BACKGROUND_JOBS", true),
	}

	cfg.Pay = PaymentConfig{
		Enabled:           p.boolean("PAYMENTS_ENABLED", true),
		Provider:          strings.ToLower(p.str("PAYMENT_PROVIDER", "fake")),
		KeyID:             p.str("RAZORPAY_KEY_ID", ""),
		KeySecret:         p.str("RAZORPAY_KEY_SECRET", ""),
		WebhookSecret:     p.str("RAZORPAY_WEBHOOK_SECRET", ""),
		CommissionPercent: p.integer("COMMISSION_PERCENT", 15),
	}

	cfg.AI = AssistantConfig{
		InternalAddr:        p.str("INTERNAL_HTTP_ADDR", "127.0.0.1:8081"),
		InternalToken:       p.str("AI_INTERNAL_TOKEN", ""),
		PerMinute:           p.integer("ASSISTANT_PER_MINUTE", 6),
		DailyMessages:       p.integer("ASSISTANT_DAILY_MESSAGES", 60),
		UserDailyCostMicros: int64(p.float("ASSISTANT_USER_DAILY_USD", 0.20) * 1e6),
		DailyBudgetMicros:   int64(p.float("ASSISTANT_DAILY_BUDGET_USD", 50) * 1e6),
	}

	cfg.SOS = SOSConfig{
		SMSProvider:           strings.ToLower(p.str("SOS_SMS_PROVIDER", "log")),
		MSG91AuthKey:          p.str("MSG91_AUTH_KEY", ""),
		MSG91AlertTemplate:    p.str("MSG91_SOS_TEMPLATE_ID", ""),
		MSG91AllClearTemplate: p.str("MSG91_SOS_ALL_CLEAR_TEMPLATE_ID", ""),
	}

	cfg.Partners = PartnerConfig{
		Hotels:     lower(p.list("PARTNER_HOTEL_PROVIDERS")),
		Rentals:    lower(p.list("PARTNER_RENTAL_PROVIDERS")),
		Transport:  lower(p.listOr("PARTNER_TRANSPORT_PROVIDERS", []string{"fares"})),
		LinkSecret: p.str("PARTNER_LINK_SECRET", ""),
	}

	if cfg.DatabaseURL == "" {
		cfg.DatabaseURL = p.dbURLFromParts()
	}

	if err := errors.Join(p.errs...); err != nil {
		return Config{}, err
	}
	return cfg, cfg.validate()
}

func (c Config) validate() error {
	var errs []error
	switch c.Env {
	case EnvLocal, EnvStaging, EnvProduction:
	default:
		errs = append(errs, fmt.Errorf("APP_ENV must be local, staging or production, got %q", c.Env))
	}
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL (or DB_HOST, DB_USER, DB_PASSWORD, DB_NAME) is required"))
	} else if u, err := url.Parse(c.DatabaseURL); err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		errs = append(errs, errors.New("DATABASE_URL must be a postgres:// URL"))
	}
	if c.DBMaxConns < 1 || c.DBMinConns < 0 || c.DBMinConns > c.DBMaxConns {
		errs = append(errs, errors.New("DB_MIN_CONNS and DB_MAX_CONNS must satisfy 0 <= min <= max, max >= 1"))
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		errs = append(errs, fmt.Errorf("LOG_LEVEL must be debug, info, warn or error, got %q", c.LogLevel))
	}
	if c.LogFormat != "json" && c.LogFormat != "text" {
		errs = append(errs, fmt.Errorf("LOG_FORMAT must be json or text, got %q", c.LogFormat))
	}
	if c.MaxBodyBytes < 1024 {
		errs = append(errs, errors.New("MAX_BODY_BYTES must be at least 1024"))
	}
	if c.RateLimitRPS <= 0 || c.RateLimitBurst < 1 {
		errs = append(errs, errors.New("RATE_LIMIT_RPS must be > 0 and RATE_LIMIT_BURST >= 1"))
	}
	if c.AuthRateRPS <= 0 || c.AuthRateBurst < 1 {
		errs = append(errs, errors.New("AUTH_RATE_LIMIT_RPS must be > 0 and AUTH_RATE_LIMIT_BURST >= 1"))
	}
	errs = append(errs, c.Auth.validate(c.Env)...)
	errs = append(errs, c.KYC.validate(c.Env, c.Media.Bucket)...)
	errs = append(errs, c.Live.validate(c.Env)...)
	errs = append(errs, c.Pay.validate(c.Env)...)
	errs = append(errs, c.SOS.validate(c.Env)...)
	errs = append(errs, c.Partners.validate(c.Env)...)
	errs = append(errs, c.AI.validate(c.Env)...)
	if c.Media.Bucket == "" {
		errs = append(errs, errors.New("S3_BUCKET is required (photo uploads)"))
	}
	// On AWS S3 production uses the task role; a self-hosted S3 store on the
	// same server (SeaweedFS behind S3_ENDPOINT) has no role, only keys.
	if c.Env == EnvProduction && c.Media.AccessKeyID != "" && strings.Contains(c.Media.Endpoint, ".amazonaws.com") {
		errs = append(errs, errors.New("S3_ACCESS_KEY_ID must not be set in production on AWS S3; use the instance or task role"))
	}
	if c.Env == EnvProduction {
		for _, o := range c.CORSAllowedOrigins {
			if o == "*" {
				errs = append(errs, errors.New("CORS_ALLOWED_ORIGINS must not contain * in production"))
			}
		}
	}
	return errors.Join(errs...)
}

func (a AssistantConfig) validate(env Env) []error {
	var errs []error
	if env != EnvLocal && len(a.InternalToken) < 32 {
		errs = append(errs, errors.New("AI_INTERNAL_TOKEN must be at least 32 characters outside local (shared with the AI service)"))
	}
	if a.InternalAddr == "" {
		errs = append(errs, errors.New("INTERNAL_HTTP_ADDR is required"))
	}
	if a.PerMinute < 1 || a.DailyMessages < 1 || a.UserDailyCostMicros <= 0 || a.DailyBudgetMicros <= 0 {
		errs = append(errs, errors.New("ASSISTANT_PER_MINUTE, ASSISTANT_DAILY_MESSAGES, ASSISTANT_USER_DAILY_USD and ASSISTANT_DAILY_BUDGET_USD must be positive"))
	}
	return errs
}

func (s SOSConfig) validate(env Env) []error {
	var errs []error
	switch s.SMSProvider {
	case "log":
		if env == EnvProduction {
			errs = append(errs, errors.New("SOS_SMS_PROVIDER=log is not allowed in production: SOS alerts must reach people"))
		}
	case "msg91":
		if s.MSG91AuthKey == "" || s.MSG91AlertTemplate == "" || s.MSG91AllClearTemplate == "" {
			errs = append(errs, errors.New("MSG91_AUTH_KEY, MSG91_SOS_TEMPLATE_ID and MSG91_SOS_ALL_CLEAR_TEMPLATE_ID are required when SOS_SMS_PROVIDER=msg91"))
		}
	default:
		errs = append(errs, fmt.Errorf("SOS_SMS_PROVIDER %q must be log or msg91", s.SMSProvider))
	}
	return errs
}

func (p PaymentConfig) validate(env Env) []error {
	var errs []error
	if p.CommissionPercent < 0 || p.CommissionPercent > 50 {
		errs = append(errs, errors.New("COMMISSION_PERCENT must be between 0 and 50"))
	}
	switch p.Provider {
	case "fake":
		if env != EnvLocal {
			errs = append(errs, errors.New("PAYMENT_PROVIDER=fake is only allowed locally (it takes no real money)"))
		}
	case "razorpay":
		if p.KeyID == "" || p.KeySecret == "" || p.WebhookSecret == "" {
			errs = append(errs, errors.New("RAZORPAY_KEY_ID, RAZORPAY_KEY_SECRET and RAZORPAY_WEBHOOK_SECRET are required when PAYMENT_PROVIDER=razorpay"))
		}
		live := strings.HasPrefix(p.KeyID, "rzp_live_")
		if p.KeyID != "" && !live && !strings.HasPrefix(p.KeyID, "rzp_test_") {
			errs = append(errs, errors.New("RAZORPAY_KEY_ID must start with rzp_test_ or rzp_live_"))
		}
		if env == EnvProduction && p.KeyID != "" && !live {
			errs = append(errs, errors.New("production needs live Razorpay keys (rzp_live_)"))
		}
		if env != EnvProduction && live {
			errs = append(errs, errors.New("live Razorpay keys are only allowed in production"))
		}
	default:
		errs = append(errs, fmt.Errorf("PAYMENT_PROVIDER %q must be fake or razorpay", p.Provider))
	}
	if env == EnvProduction && !p.Enabled {
		errs = append(errs, errors.New("PAYMENTS_ENABLED must be true in production"))
	}
	return errs
}

func (l LiveConfig) validate(env Env) []error {
	var errs []error
	if env != EnvLocal && l.ValkeyURL == "" {
		errs = append(errs, errors.New("VALKEY_URL is required outside local (live updates must reach every instance)"))
	}
	if l.ValkeyURL != "" && !strings.HasPrefix(l.ValkeyURL, "redis://") && !strings.HasPrefix(l.ValkeyURL, "rediss://") {
		errs = append(errs, errors.New("VALKEY_URL must start with redis:// or rediss://"))
	}
	switch l.PushProvider {
	case "log":
		if env == EnvProduction {
			errs = append(errs, errors.New("PUSH_PROVIDER=log is not allowed in production"))
		}
	case "fcm":
		if l.FCMCredentialsJSON == "" {
			errs = append(errs, errors.New("FCM_CREDENTIALS_JSON is required when PUSH_PROVIDER=fcm"))
		}
	default:
		errs = append(errs, fmt.Errorf("PUSH_PROVIDER %q must be log or fcm", l.PushProvider))
	}
	return errs
}

func (k KYCConfig) validate(env Env, mediaBucket string) []error {
	var errs []error
	if k.Bucket == "" {
		errs = append(errs, errors.New("KYC_S3_BUCKET is required (identity documents)"))
	} else if k.Bucket == mediaBucket {
		errs = append(errs, errors.New("KYC_S3_BUCKET must differ from S3_BUCKET: identity documents need their own private bucket"))
	}
	switch k.Provider {
	case "stub":
		if env == EnvProduction {
			errs = append(errs, errors.New("KYC_PROVIDER=stub is not allowed in production (it approves test documents)"))
		}
	case "manual": // every case to the human review queue; no DigiLocker
	default:
		errs = append(errs, fmt.Errorf("KYC_PROVIDER %q is not supported yet (use manual or stub)", k.Provider))
	}
	if env != EnvLocal && k.IDHashSecret == "" {
		errs = append(errs, errors.New("KYC_ID_HASH_SECRET is required outside local"))
	}
	if k.IDHashSecret != "" {
		if raw, err := base64.StdEncoding.DecodeString(k.IDHashSecret); err != nil || len(raw) < 32 {
			errs = append(errs, errors.New("KYC_ID_HASH_SECRET must be at least 32 bytes of standard base64"))
		}
	}
	if u, err := url.Parse(k.APIPublicURL); err != nil || u.Host == "" || (u.Scheme != "https" && (env != EnvLocal || u.Scheme != "http")) {
		errs = append(errs, errors.New("API_PUBLIC_URL must be an absolute https URL (http allowed locally)"))
	}
	if u, err := url.Parse(k.AppReturnURL); err != nil || u.Scheme == "" {
		errs = append(errs, errors.New("KYC_APP_RETURN_URL must be an absolute URL, e.g. travelbuddy://kyc-complete"))
	}
	return errs
}

func (a AuthConfig) validate(env Env) []error {
	var errs []error
	if env != EnvLocal {
		if a.JWTSigningKey == "" {
			errs = append(errs, errors.New("JWT_SIGNING_KEY is required outside local"))
		}
		if a.OTPSecret == "" {
			errs = append(errs, errors.New("OTP_SECRET is required outside local"))
		}
	}
	if a.OTPSecret != "" {
		if raw, err := base64.StdEncoding.DecodeString(a.OTPSecret); err != nil || len(raw) < 32 {
			errs = append(errs, errors.New("OTP_SECRET must be at least 32 bytes of standard base64"))
		}
	}
	if a.AccessTokenTTL > time.Hour {
		errs = append(errs, errors.New("ACCESS_TOKEN_TTL must be at most 1h"))
	}
	if a.RefreshTokenTTL > a.SessionMaxAge {
		errs = append(errs, errors.New("REFRESH_TOKEN_TTL must not exceed SESSION_MAX_AGE"))
	}
	if env == EnvProduction && !a.AdminMFARequired {
		errs = append(errs, errors.New("ADMIN_MFA_REQUIRED must be true in production"))
	}
	switch a.SMSProvider {
	case "log":
		if env == EnvProduction {
			errs = append(errs, errors.New("SMS_PROVIDER=log is not allowed in production (it would log one-time codes)"))
		}
	case "msg91":
		if a.MSG91AuthKey == "" || a.MSG91OTPTemplateID == "" {
			errs = append(errs, errors.New("MSG91_AUTH_KEY and MSG91_OTP_TEMPLATE_ID are required when SMS_PROVIDER=msg91"))
		}
	case "firebase":
		if a.FirebaseProjectID == "" {
			errs = append(errs, errors.New("SMS_PROVIDER=firebase needs FIREBASE_PROJECT_ID: phones are verified in the app through Firebase"))
		}
	default:
		errs = append(errs, fmt.Errorf("SMS_PROVIDER %q must be log, msg91 or firebase", a.SMSProvider))
	}
	switch a.EmailProvider {
	case "log":
		if env == EnvProduction {
			errs = append(errs, errors.New("EMAIL_PROVIDER=log is not allowed in production (it would log one-time codes)"))
		}
	case "smtp":
		if a.SMTPHost == "" || a.EmailFrom == "" {
			errs = append(errs, errors.New("EMAIL_PROVIDER=smtp needs SMTP_HOST and EMAIL_FROM"))
		}
	default:
		errs = append(errs, fmt.Errorf("EMAIL_PROVIDER must be log or smtp, got %q", a.EmailProvider))
	}
	if a.TermsVersion == "" || a.PrivacyVersion == "" {
		errs = append(errs, errors.New("TERMS_VERSION and PRIVACY_VERSION must be set"))
	}
	return errs
}

// IsProduction reports whether the service runs in production.
func (c Config) IsProduction() bool { return c.Env == EnvProduction }

type parser struct {
	lookup func(string) (string, bool)
	errs   []error
}

// dbURLFromParts assembles a URL from DB_HOST, DB_USER, DB_PASSWORD... In
// AWS the password arrives on its own from Secrets Manager (RDS rotates it).
func (p *parser) dbURLFromParts() string {
	if p.str("DB_HOST", "") == "" {
		return ""
	}
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(p.str("DB_USER", ""), p.str("DB_PASSWORD", "")),
		Host:     p.str("DB_HOST", "") + ":" + p.str("DB_PORT", "5432"),
		Path:     "/" + p.str("DB_NAME", "travelbuddy"),
		RawQuery: "sslmode=" + url.QueryEscape(p.str("DB_SSLMODE", "require")),
	}
	return u.String()
}

// DatabaseURL resolves only the database address (DATABASE_URL, or the DB_*
// parts). The migrate command uses it so it needs no other settings.
func DatabaseURL() (string, error) {
	p := parser{lookup: os.LookupEnv}
	if v := p.str("DATABASE_URL", ""); v != "" {
		return v, nil
	}
	if v := p.dbURLFromParts(); v != "" {
		return v, nil
	}
	return "", errors.New("DATABASE_URL (or DB_HOST, DB_USER, DB_PASSWORD, DB_NAME) is required")
}

func (p *parser) str(key, def string) string {
	if v, ok := p.lookup(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

func (p *parser) integer(key string, def int) int {
	v := p.str(key, "")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		p.errs = append(p.errs, fmt.Errorf("%s must be an integer, got %q", key, v))
		return def
	}
	return n
}

func (p *parser) float(key string, def float64) float64 {
	v := p.str(key, "")
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		p.errs = append(p.errs, fmt.Errorf("%s must be a number, got %q", key, v))
		return def
	}
	return f
}

func (p *parser) boolean(key string, def bool) bool {
	v := p.str(key, "")
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		p.errs = append(p.errs, fmt.Errorf("%s must be true or false, got %q", key, v))
		return def
	}
	return b
}

func (p *parser) duration(key string, def time.Duration) time.Duration {
	v := p.str(key, "")
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		p.errs = append(p.errs, fmt.Errorf("%s must be a positive duration like 20s, got %q", key, v))
		return def
	}
	return d
}

// listOr is list, with def when the variable is not set at all (set but
// empty means an empty list).
func (p *parser) listOr(key string, def []string) []string {
	if _, ok := p.lookup(key); !ok {
		return def
	}
	return p.list(key)
}

func lower(xs []string) []string {
	for i := range xs {
		xs[i] = strings.ToLower(xs[i])
	}
	return xs
}

func (p *parser) list(key string) []string {
	v := p.str(key, "")
	if v == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(v, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}
