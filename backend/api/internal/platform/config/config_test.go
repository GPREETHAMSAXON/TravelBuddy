package config

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

// Settings required everywhere that most tests are not about.
var baseline = map[string]string{
	"S3_BUCKET":               "test-bucket",
	"KYC_S3_BUCKET":           "test-kyc",
	"KYC_ID_HASH_SECRET":      "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE=",
	"API_PUBLIC_URL":          "https://api.travelbuddy.test",
	"VALKEY_URL":              "rediss://cache.travelbuddy.test:6379",
	"PAYMENT_PROVIDER":        "razorpay",
	"RAZORPAY_KEY_ID":         "rzp_test_abc",
	"RAZORPAY_KEY_SECRET":     "s",
	"RAZORPAY_WEBHOOK_SECRET": "w",
	"AI_INTERNAL_TOKEN":       "0123456789abcdef0123456789abcdef",
	"PARTNER_LINK_SECRET":     "0123456789abcdef0123456789abcdef",
}

// unset removes a baseline setting in one test.
const unset = "<unset>"

func env(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		if v, ok := m[k]; ok {
			return v, v != unset
		}
		v, ok := baseline[k]
		return v, ok
	}
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := LoadFrom(env(map[string]string{
		"DATABASE_URL": "postgres://tb:tb@localhost:5432/travelbuddy",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Env != EnvLocal || cfg.HTTPAddr != ":8080" || cfg.LogFormat != "json" {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
	if cfg.ShutdownTimeout != 20*time.Second || cfg.DBMaxConns != 20 {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
}

const secret32 = "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE="

func TestStagingWithKeys(t *testing.T) {
	_, err := LoadFrom(env(map[string]string{
		"DATABASE_URL": "postgres://x", "APP_ENV": "staging",
		"JWT_SIGNING_KEY": "k", "OTP_SECRET": secret32,
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLoadParsesValues(t *testing.T) {
	cfg, err := LoadFrom(env(map[string]string{
		"APP_ENV":              "staging",
		"DATABASE_URL":         "postgresql://u:p@db/tb",
		"JWT_SIGNING_KEY":      "k",
		"OTP_SECRET":           secret32,
		"TRUST_PROXY":          "true",
		"CORS_ALLOWED_ORIGINS": " https://admin.travelbuddy.app , ,https://x.dev",
		"RATE_LIMIT_RPS":       "2.5",
		"SHUTDOWN_TIMEOUT":     "5s",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cfg.TrustProxy || cfg.RateLimitRPS != 2.5 || cfg.ShutdownTimeout != 5*time.Second {
		t.Errorf("values not parsed: %+v", cfg)
	}
	if len(cfg.CORSAllowedOrigins) != 2 || cfg.CORSAllowedOrigins[0] != "https://admin.travelbuddy.app" {
		t.Errorf("origins not parsed: %v", cfg.CORSAllowedOrigins)
	}
}

func TestDatabaseURLFromParts(t *testing.T) {
	cfg, err := LoadFrom(env(map[string]string{
		"DB_HOST":     "tb.abc.ap-south-1.rds.amazonaws.com",
		"DB_USER":     "travelbuddy",
		"DB_PASSWORD": "p@ss/w:rd?#",
		"DB_NAME":     "travelbuddy",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	u, err := url.Parse(cfg.DatabaseURL)
	if err != nil {
		t.Fatalf("assembled URL does not parse: %v", err)
	}
	pw, _ := u.User.Password()
	if pw != "p@ss/w:rd?#" || u.Host != "tb.abc.ap-south-1.rds.amazonaws.com:5432" ||
		u.Path != "/travelbuddy" || u.Query().Get("sslmode") != "require" {
		t.Fatalf("assembled URL wrong: %s", cfg.DatabaseURL)
	}
}

func TestDatabaseURLWinsOverParts(t *testing.T) {
	cfg, err := LoadFrom(env(map[string]string{
		"DATABASE_URL": "postgres://a@one/db",
		"DB_HOST":      "two",
	}))
	if err != nil || cfg.DatabaseURL != "postgres://a@one/db" {
		t.Fatalf("got %q, %v", cfg.DatabaseURL, err)
	}
}

func TestLoadRejectsInvalid(t *testing.T) {
	cases := map[string]map[string]string{
		"missing db":            {},
		"bad db scheme":         {"DATABASE_URL": "mysql://x"},
		"bad env":               {"DATABASE_URL": "postgres://x", "APP_ENV": "prod"},
		"bad int":               {"DATABASE_URL": "postgres://x", "DB_MAX_CONNS": "ten"},
		"bad duration":          {"DATABASE_URL": "postgres://x", "SHUTDOWN_TIMEOUT": "-1s"},
		"min above max":         {"DATABASE_URL": "postgres://x", "DB_MIN_CONNS": "9", "DB_MAX_CONNS": "3"},
		"wildcard cors in prod": {"DATABASE_URL": "postgres://x", "APP_ENV": "production", "CORS_ALLOWED_ORIGINS": "*"},
		"staging without keys":  {"DATABASE_URL": "postgres://x", "APP_ENV": "staging"},
		"short otp secret":      {"DATABASE_URL": "postgres://x", "OTP_SECRET": "c2hvcnQ="},
		"log sms in production": {"DATABASE_URL": "postgres://x", "APP_ENV": "production", "JWT_SIGNING_KEY": "k", "OTP_SECRET": secret32, "EMAIL_PROVIDER": "smtp", "SMTP_HOST": "h"},
		"smtp without host":     {"DATABASE_URL": "postgres://x", "EMAIL_PROVIDER": "smtp"},
		"no bucket":             {"DATABASE_URL": "postgres://x", "S3_BUCKET": ""},
		"no kyc bucket":         {"DATABASE_URL": "postgres://x", "KYC_S3_BUCKET": ""},
		"kyc bucket shared":     {"DATABASE_URL": "postgres://x", "KYC_S3_BUCKET": "test-bucket"},
		"unknown kyc provider":  {"DATABASE_URL": "postgres://x", "KYC_PROVIDER": "acme"},
		"short id hash secret":  {"DATABASE_URL": "postgres://x", "KYC_ID_HASH_SECRET": "c2hvcnQ="},
		"staging no id secret":  {"DATABASE_URL": "postgres://x", "APP_ENV": "staging", "JWT_SIGNING_KEY": "k", "OTP_SECRET": secret32, "KYC_ID_HASH_SECRET": ""},
		"http api url staging":  {"DATABASE_URL": "postgres://x", "APP_ENV": "staging", "JWT_SIGNING_KEY": "k", "OTP_SECRET": secret32, "API_PUBLIC_URL": "http://api.x"},
		"relative return url":   {"DATABASE_URL": "postgres://x", "KYC_APP_RETURN_URL": "/done"},
	}
	for name, vars := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := LoadFrom(env(vars)); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestLoadReportsAllErrors(t *testing.T) {
	_, err := LoadFrom(env(map[string]string{"LOG_LEVEL": "loud", "APP_ENV": "nope"}))
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"DATABASE_URL", "LOG_LEVEL", "APP_ENV"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestProductionRejectsStubKYC(t *testing.T) {
	_, err := LoadFrom(env(map[string]string{"DATABASE_URL": "postgres://x", "APP_ENV": "production"}))
	if err == nil || !strings.Contains(err.Error(), "KYC_PROVIDER=stub") {
		t.Fatalf("want a KYC_PROVIDER error, got %v", err)
	}
}

func TestKYCDefaults(t *testing.T) {
	cfg, err := LoadFrom(env(map[string]string{"DATABASE_URL": "postgres://x", "API_PUBLIC_URL": "http://localhost:8080/"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.KYC.Provider != "stub" || cfg.KYC.AppReturnURL != "travelbuddy://kyc-complete" || cfg.KYC.APIPublicURL != "http://localhost:8080" {
		t.Fatalf("unexpected KYC defaults: %+v", cfg.KYC)
	}
}

func TestPaymentConfig(t *testing.T) {
	cfg, err := LoadFrom(env(map[string]string{"DATABASE_URL": "postgres://x", "PAYMENT_PROVIDER": unset}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Pay.Provider != "fake" || !cfg.Pay.Enabled || cfg.Pay.CommissionPercent != 15 {
		t.Fatalf("unexpected payment defaults: %+v", cfg.Pay)
	}
	prod := map[string]string{"DATABASE_URL": "postgres://x", "APP_ENV": "production", "JWT_SIGNING_KEY": "k", "OTP_SECRET": secret32}
	for name, c := range map[string]struct {
		env  map[string]string
		want string
	}{
		"fake in staging":   {map[string]string{"DATABASE_URL": "postgres://x", "APP_ENV": "staging", "JWT_SIGNING_KEY": "k", "OTP_SECRET": secret32, "PAYMENT_PROVIDER": "fake"}, "PAYMENT_PROVIDER=fake"},
		"test keys in prod": {prod, "live Razorpay keys"},
		"live keys locally": {map[string]string{"DATABASE_URL": "postgres://x", "RAZORPAY_KEY_ID": "rzp_live_x"}, "only allowed in production"},
		"missing secret":    {map[string]string{"DATABASE_URL": "postgres://x", "RAZORPAY_WEBHOOK_SECRET": unset}, "RAZORPAY_WEBHOOK_SECRET"},
		"bad commission":    {map[string]string{"DATABASE_URL": "postgres://x", "COMMISSION_PERCENT": "60"}, "COMMISSION_PERCENT"},
		"unknown provider":  {map[string]string{"DATABASE_URL": "postgres://x", "PAYMENT_PROVIDER": "paypal"}, "must be fake or razorpay"},
		"disabled in prod":  {map[string]string{"DATABASE_URL": "postgres://x", "APP_ENV": "production", "PAYMENTS_ENABLED": "false"}, "PAYMENTS_ENABLED"},
	} {
		_, err := LoadFrom(env(c.env))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want error mentioning %q, got %v", name, c.want, err)
		}
	}
	_, err = LoadFrom(env(map[string]string{"DATABASE_URL": "postgres://x", "APP_ENV": "staging", "JWT_SIGNING_KEY": "k", "OTP_SECRET": secret32}))
	if err != nil {
		t.Fatalf("staging with test keys: %v", err)
	}
}

func TestSOSConfig(t *testing.T) {
	cfg, err := LoadFrom(env(map[string]string{"DATABASE_URL": "postgres://x"}))
	if err != nil || cfg.SOS.SMSProvider != "log" {
		t.Fatalf("defaults: %+v, %v", cfg.SOS, err)
	}
	for name, c := range map[string]struct {
		env  map[string]string
		want string
	}{
		"log in prod":      {map[string]string{"DATABASE_URL": "postgres://x", "APP_ENV": "production"}, "SOS_SMS_PROVIDER=log"},
		"msg91 no key":     {map[string]string{"DATABASE_URL": "postgres://x", "SOS_SMS_PROVIDER": "msg91"}, "MSG91_AUTH_KEY"},
		"unknown provider": {map[string]string{"DATABASE_URL": "postgres://x", "SOS_SMS_PROVIDER": "pigeon"}, "must be log or msg91"},
	} {
		if _, err := LoadFrom(env(c.env)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want %q, got %v", name, c.want, err)
		}
	}
	if _, err := LoadFrom(env(map[string]string{"DATABASE_URL": "postgres://x", "SOS_SMS_PROVIDER": "msg91", "MSG91_AUTH_KEY": "k",
		"MSG91_SOS_TEMPLATE_ID": "a", "MSG91_SOS_ALL_CLEAR_TEMPLATE_ID": "b"})); err != nil {
		t.Fatal(err)
	}
}

func TestAssistantConfig(t *testing.T) {
	cfg, err := LoadFrom(env(map[string]string{"DATABASE_URL": "postgres://x", "AI_INTERNAL_TOKEN": unset}))
	if err != nil || cfg.AI.PerMinute != 6 || cfg.AI.DailyBudgetMicros != 50_000_000 || cfg.AI.InternalAddr != "127.0.0.1:8081" {
		t.Fatalf("defaults: %+v, %v", cfg.AI, err)
	}
	_, err = LoadFrom(env(map[string]string{"DATABASE_URL": "postgres://x", "APP_ENV": "staging", "JWT_SIGNING_KEY": "k",
		"OTP_SECRET": secret32, "AI_INTERNAL_TOKEN": "short"}))
	if err == nil || !strings.Contains(err.Error(), "AI_INTERNAL_TOKEN") {
		t.Fatalf("short token accepted: %v", err)
	}
}

func TestAdminMFADefaults(t *testing.T) {
	local, _ := LoadFrom(env(map[string]string{"DATABASE_URL": "postgres://x"}))
	staging, err := LoadFrom(env(map[string]string{"DATABASE_URL": "postgres://x", "APP_ENV": "staging", "JWT_SIGNING_KEY": "k", "OTP_SECRET": secret32}))
	if err != nil || local.Auth.AdminMFARequired || !staging.Auth.AdminMFARequired {
		t.Fatalf("local %v, staging %v, %v", local.Auth.AdminMFARequired, staging.Auth.AdminMFARequired, err)
	}
	_, err = LoadFrom(env(map[string]string{"DATABASE_URL": "postgres://x", "APP_ENV": "production", "ADMIN_MFA_REQUIRED": "false"}))
	if err == nil || !strings.Contains(err.Error(), "ADMIN_MFA_REQUIRED") {
		t.Fatalf("production without admin MFA: %v", err)
	}
}

func TestPartnerConfig(t *testing.T) {
	cfg, err := LoadFrom(env(map[string]string{"DATABASE_URL": "postgres://x", "PARTNER_HOTEL_PROVIDERS": "Stub"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Partners.Hotels) != 1 || cfg.Partners.Hotels[0] != "stub" || len(cfg.Partners.Rentals) != 0 ||
		len(cfg.Partners.Transport) != 1 || cfg.Partners.Transport[0] != "fares" {
		t.Fatalf("partners = %+v", cfg.Partners)
	}
	// Set but empty turns transport off.
	if cfg, _ := LoadFrom(env(map[string]string{"DATABASE_URL": "postgres://x", "PARTNER_TRANSPORT_PROVIDERS": ""})); len(cfg.Partners.Transport) != 0 {
		t.Fatalf("transport = %v", cfg.Partners.Transport)
	}
	prod := map[string]string{"DATABASE_URL": "postgres://x", "APP_ENV": "production", "JWT_SIGNING_KEY": "k", "OTP_SECRET": secret32,
		"SOS_SMS_PROVIDER": "msg91", "MSG91_AUTH_KEY": "a", "MSG91_SOS_TEMPLATE_ID": "b", "MSG91_SOS_ALL_CLEAR_TEMPLATE_ID": "c",
		"SMS_PROVIDER": "msg91", "MSG91_OTP_TEMPLATE_ID": "d", "EMAIL_PROVIDER": "smtp", "SMTP_HOST": "h", "EMAIL_FROM": "x@y.z",
		"KYC_PROVIDER": "digilocker", "PUSH_PROVIDER": "fcm", "FCM_CREDENTIALS_JSON": "{}", "PARTNER_RENTAL_PROVIDERS": "stub"}
	for name, c := range map[string]struct {
		env  map[string]string
		want string
	}{
		"stub in production": {prod, "PARTNER_RENTAL_PROVIDERS=stub is not allowed in production"},
		"unknown provider":   {map[string]string{"DATABASE_URL": "postgres://x", "PARTNER_HOTEL_PROVIDERS": "acme"}, `unknown provider "acme"`},
		"short link secret":  {map[string]string{"DATABASE_URL": "postgres://x", "APP_ENV": "staging", "JWT_SIGNING_KEY": "k", "OTP_SECRET": secret32, "PARTNER_LINK_SECRET": "short"}, "PARTNER_LINK_SECRET"},
	} {
		_, err := LoadFrom(env(c.env))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
}

func TestSingleServerProduction(t *testing.T) {
	m := map[string]string{
		"DATABASE_URL": "postgres://x", "APP_ENV": "production", "JWT_SIGNING_KEY": "k", "OTP_SECRET": secret32,
		"RAZORPAY_KEY_ID": "rzp_live_abc", "PAYMENTS_ENABLED": "true", "KYC_PROVIDER": "manual",
		"EMAIL_PROVIDER": "smtp", "SMTP_HOST": "smtp.gmail.com", "EMAIL_FROM": "TravelBuddy <a@b.c>",
		"PUSH_PROVIDER": "fcm", "FCM_CREDENTIALS_JSON": "{}",
		"SMS_PROVIDER": "firebase", "FIREBASE_PROJECT_ID": "travelbuddy-80059",
		"SOS_SMS_PROVIDER": "msg91", "MSG91_AUTH_KEY": "key", "MSG91_SOS_TEMPLATE_ID": "a", "MSG91_SOS_ALL_CLEAR_TEMPLATE_ID": "b",
		"S3_ENDPOINT": "http://seaweedfs:8333", "S3_ACCESS_KEY_ID": "k", "S3_SECRET_ACCESS_KEY": "s",
	}
	if _, err := LoadFrom(env(m)); err != nil {
		t.Fatalf("one-server production refused: %v", err)
	}
	m["S3_ENDPOINT"] = "https://s3.ap-south-1.amazonaws.com"
	if _, err := LoadFrom(env(m)); err == nil || !strings.Contains(err.Error(), "S3_ACCESS_KEY_ID") {
		t.Fatalf("static keys on AWS S3 in production should be refused, got %v", err)
	}
	m["S3_ENDPOINT"] = "http://seaweedfs:8333"
	m["FIREBASE_PROJECT_ID"] = unset
	if _, err := LoadFrom(env(m)); err == nil || !strings.Contains(err.Error(), "SMS_PROVIDER=firebase") {
		t.Fatalf("firebase without a project should be refused, got %v", err)
	}
}
