// Package app wires the feature modules together. cmd/api and the
// end-to-end tests both use it, so tests exercise the production wiring.
package app

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"travelbuddy/api/internal/assistant"
	"travelbuddy/api/internal/availability"
	"travelbuddy/api/internal/booking"
	"travelbuddy/api/internal/catalog"
	"travelbuddy/api/internal/engage"
	"travelbuddy/api/internal/identity"
	"travelbuddy/api/internal/matching"
	"travelbuddy/api/internal/media"
	"travelbuddy/api/internal/messaging"
	"travelbuddy/api/internal/notification"
	"travelbuddy/api/internal/panel"
	"travelbuddy/api/internal/partner"
	"travelbuddy/api/internal/payment"
	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/config"
	"travelbuddy/api/internal/platform/health"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/metrics"
	"travelbuddy/api/internal/platform/pubsub"
	"travelbuddy/api/internal/platform/server"
	"travelbuddy/api/internal/privacy"
	"travelbuddy/api/internal/profile"
	"travelbuddy/api/internal/realtime"
	"travelbuddy/api/internal/recommend"
	"travelbuddy/api/internal/review"
	"travelbuddy/api/internal/safety"
	"travelbuddy/api/internal/verification"
)

// RouteOnlyModules builds every module without dependencies, just to list
// routes. Handlers are never called.
func RouteOnlyModules() []server.Module {
	v := auth.NewVerifier(nil, "", "")
	return []server.Module{
		identity.NewModule(nil, v, httpx.NewMemoryLimiter(1, 1)),
		media.NewModule(nil, v),
		profile.NewModule(nil, v),
		availability.NewModule(nil, v),
		verification.NewModule(nil, v),
		catalog.NewModule(nil, v, nil),
		panel.NewModule(nil, v, nil, ""),
		matching.NewModule(nil, v),
		booking.NewModule(nil, nil, nil, v),
		messaging.NewModule(nil, v, nil),
		payment.NewModule(nil, v),
		review.NewModule(nil, v),
		safety.NewModule(nil, v),
		assistant.NewModule(nil, v),
		recommend.NewModule(nil, v),
		partner.NewModule(nil, v),
		privacy.NewModule(nil, v, httpx.NewMemoryLimiter(1, 1)),
		notification.NewInbox(nil, v),
		engage.NewModule(nil, v),
		realtime.NewHub(context.Background(), pubsub.NewLocal(), v, slog.Default()),
	}
}

// Out exposes what main and the tests need beyond the HTTP modules.
type Out struct {
	Engine     *booking.Engine
	Dispatcher *notification.Dispatcher
	Hub        *realtime.Hub
	Checks     map[string]health.Checker // readiness checks besides the database
	Payments   *payment.Service
	Fake       *payment.Fake // the in-memory gateway, when configured
	// MoneyWork runs one round of the payment worker (transfers, refunds,
	// releases) as the background loop would.
	MoneyWork func(ctx context.Context) error
	Safety    *safety.Service
	// Internal serves the assistant's tools on INTERNAL_HTTP_ADDR.
	Internal http.Handler
	Tools    *assistant.Tools
	Indexer  *assistant.Indexer
	// Retention deletes data past its retention period (DPDP).
	Retention *privacy.Retention
	Recs      *recommend.Service
}

// realtimeAdapter lets the dispatcher publish without importing realtime.
type realtimeAdapter struct{ hub *realtime.Hub }

func (r realtimeAdapter) Send(ctx context.Context, to []string, kind string, data any) error {
	return r.hub.Publish(ctx, realtime.Event{To: to, Type: kind, Data: data})
}

// travellerPrefs lets catalog and matching read saved traveller
// preferences without depending on the profile package's types.
type travellerPrefs struct{ svc *profile.Service }

func (t travellerPrefs) TravellerInterests(ctx context.Context, userID string) ([]string, error) {
	p, err := t.svc.Traveller(ctx, userID)
	return p.Preferences.Interests, err
}

func (t travellerPrefs) BuddyPreferences(ctx context.Context, userID string) (matching.Preferences, bool, error) {
	p, err := t.svc.Traveller(ctx, userID)
	if err != nil {
		return matching.Preferences{}, false, err
	}
	pr := p.Preferences
	out := matching.Preferences{Languages: pr.Languages, Interests: pr.Interests, AgeMin: pr.AgeMin, AgeMax: pr.AgeMax}
	if pr.Gender != nil {
		out.Gender = *pr.Gender
	}
	if pr.Background != nil {
		out.Background = *pr.Background
	}
	return out, true, nil
}

// accountsAdapter lets the profile module read account facts without
// depending on the identity package's types.
type accountsAdapter struct{ svc *identity.Service }

func (a accountsAdapter) Account(ctx context.Context, userID string) (profile.Account, error) {
	u, err := a.svc.Me(ctx, userID)
	if err != nil {
		return profile.Account{}, err
	}
	return profile.Account{
		DisplayName:   u.DisplayName,
		EmailVerified: u.EmailVerifiedAt != nil,
		PhoneVerified: u.PhoneVerifiedAt != nil,
	}, nil
}

// Options overrides dependencies in tests.
type Options struct {
	SMS         notification.SMS      // nil = per configuration
	Email       notification.Email    // nil = per configuration
	KYCProvider verification.Provider // nil = per configuration
	// Context bounds background work (outbox dispatcher, booking timers,
	// live connections). Nil: no background work is started.
	Context context.Context
	Bus     pubsub.Bus        // nil = per configuration
	Push    notification.Push // nil = per configuration
	// Gateway replaces the configured payment provider.
	Gateway payment.Provider
	SOSSMS  safety.SMS // nil = per configuration
	Out     *Out       // filled in when non-nil
}

// Modules builds every feature module. Phases add entries here.
func Modules(cfg config.Config, pool *sql.DB, log *slog.Logger, opt Options) ([]server.Module, error) {
	ac := cfg.Auth

	// Access-token keys.
	var signingKey ed25519.PrivateKey
	if ac.JWTSigningKey == "" {
		// Local only (config enforces this): tokens die with the process.
		_, signingKey, _ = ed25519.GenerateKey(nil)
		log.Warn("JWT_SIGNING_KEY not set: using an ephemeral key; tokens are invalid after restart")
	} else {
		k, err := auth.ParsePrivateKey(ac.JWTSigningKey)
		if err != nil {
			return nil, fmt.Errorf("JWT_SIGNING_KEY: %w", err)
		}
		signingKey = k
	}
	verifyKeys := map[string]ed25519.PublicKey{ac.JWTKeyID: signingKey.Public().(ed25519.PublicKey)}
	for _, entry := range strings.Split(ac.JWTPreviousKeys, ",") {
		if entry = strings.TrimSpace(entry); entry == "" {
			continue
		}
		kid, pub, ok := strings.Cut(entry, "=")
		key, err := auth.ParsePublicKey(pub)
		if !ok || err != nil {
			return nil, fmt.Errorf("JWT_PREVIOUS_KEYS entry %q must be kid=base64publickey", kid)
		}
		verifyKeys[kid] = key
	}
	const issuer, audience = "travelbuddy", "travelbuddy-api"
	signer := auth.NewSigner(ac.JWTKeyID, signingKey, issuer, audience, ac.AccessTokenTTL)
	verifier := auth.NewVerifier(verifyKeys, issuer, audience)
	verifier.AdminMFA = ac.AdminMFARequired

	// One-time-code secret.
	otpSecret := make([]byte, 32)
	if ac.OTPSecret == "" {
		_, _ = rand.Read(otpSecret)
		log.Warn("OTP_SECRET not set: using an ephemeral secret; pending codes are invalid after restart")
	} else {
		otpSecret, _ = base64.StdEncoding.DecodeString(ac.OTPSecret) // validated by config
	}

	// Delivery.
	logSender := notification.LogSender{Log: log}
	var email notification.Email = logSender
	if ac.EmailProvider == "smtp" {
		email = notification.SMTPSender{
			Host: ac.SMTPHost, Port: ac.SMTPPort, Username: ac.SMTPUsername,
			Password: ac.SMTPPassword, From: ac.EmailFrom,
		}
	}

	var sms notification.SMS = logSender
	switch ac.SMSProvider {
	case "msg91":
		sms = notification.MSG91OTP{MSG91: notification.MSG91{AuthKey: ac.MSG91AuthKey}, TemplateID: ac.MSG91OTPTemplateID}
	case "firebase":
		sms = appVerifiesPhones{}
	}
	if opt.SMS != nil {
		sms = opt.SMS
	}
	if opt.Email != nil {
		email = opt.Email
	}

	svc := identity.NewService(pool, identity.Config{
		AccessTokenTTL:  ac.AccessTokenTTL,
		RefreshTokenTTL: ac.RefreshTokenTTL,
		SessionMaxAge:   ac.SessionMaxAge,
		OTPSecret:       otpSecret,
		TermsVersion:    ac.TermsVersion,
		PrivacyVersion:  ac.PrivacyVersion,
	}, signer, identity.NewGoogleVerifier(ac.GoogleClientIDs, identity.GoogleCertsURL), sms, email, log)
	svc.UseFirebase(identity.NewFirebaseVerifier(ac.FirebaseProjectID, identity.FirebaseCertsURL))

	// About 12 attempts a minute per IP on password and code endpoints.
	authLimiter := httpx.NewMemoryLimiter(cfg.AuthRateRPS, cfg.AuthRateBurst)

	// Object storage: public photos and private identity documents.
	files, err := Media(cfg, pool, log)
	if err != nil {
		return nil, err
	}

	// The admin panel's photos and videos, readable by anyone.
	contentStore, contentBase, err := ContentStore(cfg, log)
	if err != nil {
		return nil, err
	}

	avail := availability.NewService(pool)
	profiles := profile.NewService(pool, files, accountsAdapter{svc}, avail)
	// Account deletion also erases profiles, contacts, assistant chats and
	// the rest (privacy.EraseInTx), then the profile photo files.
	svc.OnAccountDeleted(privacy.EraseInTx, profiles.DeleteAvatar)

	// Identity verification.
	provider, err := kycProvider(cfg.KYC.Provider, opt.KYCProvider)
	if err != nil {
		return nil, err
	}
	idSecret := make([]byte, 32)
	if cfg.KYC.IDHashSecret == "" {
		_, _ = rand.Read(idSecret)
		log.Warn("KYC_ID_HASH_SECRET not set: duplicate-ID detection only works until restart")
	} else {
		idSecret, _ = base64.StdEncoding.DecodeString(cfg.KYC.IDHashSecret) // validated by config
	}
	kyc := verification.NewService(pool, files, provider, profiles, verification.Config{
		IDHashSecret: idSecret, APIBaseURL: cfg.KYC.APIPublicURL, AppReturnURL: cfg.KYC.AppReturnURL,
	}, log)
	profiles.UseBadges(kyc)

	// Discovery: catalog, buddy matching, wishlist and trip cart.
	prefs := travellerPrefs{profiles}
	places := catalog.NewService(pool, files, prefs)
	places.DefaultCity = cfg.DefaultCity
	matcher := matching.NewService(pool, files, avail, prefs)
	trips := booking.NewTrips(pool, places, matcher)

	// Bookings, chat and live delivery.
	ctx := opt.Context
	if ctx == nil {
		ctx = context.Background()
	}
	checks := map[string]health.Checker{}
	bus := opt.Bus
	if bus == nil {
		if cfg.Live.ValkeyURL != "" {
			v, err := pubsub.NewValkey(cfg.Live.ValkeyURL, log)
			if err != nil {
				return nil, err
			}
			bus = v
			checks["valkey"] = health.CheckFunc(v.Ping)
		} else {
			log.Warn("VALKEY_URL not set: live updates only reach devices connected to this instance")
			bus = pubsub.NewLocal()
		}
	}
	push := opt.Push
	if push == nil {
		switch cfg.Live.PushProvider {
		case "fcm":
			f, err := notification.NewFCM(cfg.Live.FCMCredentialsJSON)
			if err != nil {
				return nil, err
			}
			push = f
		default:
			push = notification.LogPush{Log: log}
		}
	}
	hub := realtime.NewHub(ctx, bus, verifier, log)
	chat := messaging.NewService(pool, files)
	engine := booking.NewEngine(pool, matcher, avail, booking.Config{PaymentsEnabled: cfg.Pay.Enabled})
	views := booking.NewViews(pool, places, files, engine)
	dispatcher := notification.NewDispatcher(pool, push, realtimeAdapter{hub}, chat, log)

	gateway, fake, err := paymentProvider(cfg.Pay, opt.Gateway)
	if err != nil {
		return nil, err
	}
	moneyKick := make(chan struct{}, 1)
	kick := func() {
		select {
		case moneyKick <- struct{}{}:
		default:
		}
		dispatcher.Kick()
	}
	pay := payment.NewService(pool, gateway, engine, payment.Config{CommissionPercent: cfg.Pay.CommissionPercent}, log, kick)
	// Always connected, so a booking paid while payments were on is still
	// refunded and released if they are later turned off.
	engine.UsePayments(pay)
	reviews := review.NewService(pool, files, engine.Now)
	moneyWork := func(ctx context.Context) error {
		n, err := pay.RunOnce(ctx)
		if n > 0 {
			dispatcher.Kick()
		}
		return err
	}

	notices := engage.NewEngine(pool, dispatcher, contentBase, log)
	if opt.Context != nil && cfg.Live.BackgroundJobs {
		go notices.Run(ctx)
		go dispatcher.Run(ctx)
		go runTimers(ctx, engine, dispatcher, log)
		go runMoney(ctx, moneyWork, pay, moneyKick, log)
	}
	if opt.Out != nil {
		*opt.Out = Out{Engine: engine, Dispatcher: dispatcher, Hub: hub, Checks: checks, Payments: pay, Fake: fake, MoneyWork: moneyWork}
	}
	bookings := booking.NewModule(trips, engine, views, verifier)
	bookings.Kick = kick
	payments := payment.NewModule(pay, verifier)
	payments.Respond = bookings.Respond
	payments.Fake = fake
	payments.TestCheckout = cfg.Env != config.EnvProduction && strings.HasPrefix(gateway.KeyID(), "rzp_test_")
	reviewModule := review.NewModule(reviews, verifier)
	reviewModule.Kick = dispatcher.Kick

	sosSMS := opt.SOSSMS
	if sosSMS == nil {
		sosSMS = sosSender(cfg.SOS, log)
	}
	sos := safety.NewService(pool, sosSMS, sosNotifier{dispatcher, hub}, safety.Config{LinkBase: cfg.KYC.APIPublicURL}, log)
	if opt.Context != nil && cfg.Live.BackgroundJobs {
		go runSOS(ctx, sos, log)
	}
	if opt.Out != nil {
		opt.Out.Safety = sos
	}

	retention := privacy.NewRetention(pool, log)
	if opt.Context != nil && cfg.Live.BackgroundJobs {
		go retention.Loop(ctx, 6*time.Hour)
	}
	if opt.Out != nil {
		opt.Out.Retention = retention
	}

	if cfg.Env != config.EnvLocal || cfg.MetricsEMF {
		metrics.Default.Enable("api", string(cfg.Env), os.Stdout)
		if opt.Context != nil {
			go metrics.Default.Run(ctx, time.Minute)
		}
	}

	aiClient := &assistant.AIClient{BaseURL: cfg.AIServiceURL, Token: cfg.AI.InternalToken}
	tools := assistant.NewTools(pool, places, matcher, trips, cfg.AI.InternalToken)
	indexer := assistant.NewIndexer(pool, places, matcher, aiClient)
	chat2 := assistant.NewService(pool, places, aiClient, assistant.Limits{PerMinute: cfg.AI.PerMinute, DailyMessages: cfg.AI.DailyMessages,
		UserDailyCostMicros: cfg.AI.UserDailyCostMicros, DailyBudgetMicros: cfg.AI.DailyBudgetMicros}, log)
	if opt.Context != nil && cfg.Live.BackgroundJobs {
		go runIndexer(ctx, indexer, log)
	}
	if opt.Out != nil {
		opt.Out.Internal, opt.Out.Tools, opt.Out.Indexer = tools.Handler(), tools, indexer
	}

	recs := recommend.NewService(pool, places, log)
	if opt.Context != nil && cfg.Live.BackgroundJobs {
		go runRecommend(ctx, recs, log)
	}
	if opt.Out != nil {
		opt.Out.Recs = recs
	}

	panelModule := panel.NewModule(pool, verifier, contentStore, contentBase)
	panelModule.UseEngage(notices)
	panelModule.UseKYC(panelKYC{kyc})
	panelModule.UseOps(panelOps{ids: svc, trips: engine, safety: sos})

	partners, err := Partners(cfg, pool, places, tools, log)
	if err != nil {
		return nil, err
	}

	return []server.Module{
		identity.NewModule(svc, verifier, authLimiter),
		media.NewModule(files, verifier),
		profile.NewModule(profiles, verifier),
		availability.NewModule(avail, verifier),
		verification.NewModule(kyc, verifier),
		catalog.NewModule(places, verifier, matcher.SearchFunc()),
		panelModule,
		engage.NewModule(pool, verifier),
		matching.NewModule(matcher, verifier),
		bookings,
		messaging.NewModule(chat, verifier, dispatcher),
		payments,
		reviewModule,
		safety.NewModule(sos, verifier),
		assistant.NewModule(chat2, verifier),
		recommend.NewModule(recs, verifier),
		partner.NewModule(partners, verifier),
		privacy.NewModule(pool, verifier, authLimiter),
		notification.NewInbox(pool, verifier),
		hub,
	}, nil
}

// paymentProvider picks the gateway. The fake one gets random secrets: it
// signs its own checkouts and webhooks, so nothing outside can forge them.
func paymentProvider(c config.PaymentConfig, override payment.Provider) (payment.Provider, *payment.Fake, error) {
	if override != nil {
		f, _ := override.(*payment.Fake)
		return override, f, nil
	}
	switch c.Provider {
	case "razorpay":
		return payment.NewRazorpay(c.KeyID, c.KeySecret, c.WebhookSecret), nil, nil
	case "fake":
		f := payment.NewFake(randomSecret(), randomSecret())
		return f, f, nil
	}
	return nil, nil, fmt.Errorf("unknown payment provider %q", c.Provider)
}

func randomSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func kycProvider(name string, override verification.Provider) (verification.Provider, error) {
	if override != nil {
		return override, nil
	}
	switch name {
	case "stub":
		return verification.StubProvider{}, nil
	case "manual":
		return verification.ManualProvider{}, nil
	}
	return nil, fmt.Errorf("KYC_PROVIDER %q is not supported", name)
}

// Media builds the media service with the photo bucket and the private KYC
// bucket. Locally it creates the buckets.
func Media(cfg config.Config, pool *sql.DB, log *slog.Logger) (*media.Media, error) {
	mc := cfg.Media
	creds, err := media.CredentialsFromEnv(mc.AccessKeyID, mc.SecretKey)
	if err != nil {
		return nil, err
	}
	bucket := func(name string) *media.S3 {
		return &media.S3{
			Endpoint: mc.Endpoint, PublicEndpoint: mc.PublicEndpoint, Region: mc.Region,
			Bucket: name, PathStyle: mc.PathStyle, Credentials: creds,
		}
	}
	store, kycStore := bucket(mc.Bucket), bucket(cfg.KYC.Bucket)
	if cfg.Env == config.EnvLocal {
		for _, b := range []*media.S3{store, kycStore} {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := b.EnsureBucket(ctx)
			cancel()
			if err != nil {
				log.Warn("could not create a local S3 bucket; uploads to it will fail", "bucket", b.Bucket, "error", err)
			}
		}
	}
	return media.New(pool, store, kycStore, mc.PublicBaseURL), nil
}

// ContentStore is the public bucket for the admin panel's photos and videos
// (destinations, hotels, reels, home banners), and the base URL its objects
// are served from. Locally it creates the bucket.
func ContentStore(cfg config.Config, log *slog.Logger) (*media.S3, string, error) {
	mc := cfg.Media
	creds, err := media.CredentialsFromEnv(mc.AccessKeyID, mc.SecretKey)
	if err != nil {
		return nil, "", err
	}
	store := &media.S3{
		Endpoint: mc.Endpoint, PublicEndpoint: mc.PublicEndpoint, Region: mc.Region,
		Bucket: mc.ContentBucket, PathStyle: mc.PathStyle, Credentials: creds,
	}
	if cfg.Env == config.EnvLocal {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := store.EnsureBucket(ctx); err != nil {
			log.Warn("could not create the local content bucket; panel uploads will fail", "bucket", store.Bucket, "error", err)
		}
		cancel()
	}
	return store, ContentBaseURL(mc), nil
}

// ContentBaseURL is where objects of the content bucket can be read:
// CONTENT_PUBLIC_BASE_URL, else the bucket's address on the public S3
// endpoint.
func ContentBaseURL(mc config.MediaConfig) string {
	if mc.ContentPublicBaseURL != "" {
		return strings.TrimRight(mc.ContentPublicBaseURL, "/")
	}
	ep := mc.PublicEndpoint
	if ep == "" {
		ep = mc.Endpoint
	}
	ep = strings.TrimRight(ep, "/")
	if mc.PathStyle {
		return ep + "/" + mc.ContentBucket
	}
	scheme, host, ok := strings.Cut(ep, "://")
	if !ok {
		return ep + "/" + mc.ContentBucket
	}
	return scheme + "://" + mc.ContentBucket + "." + host
}

// Purger builds just enough of the verification module to purge old
// identity documents (cmd/admin purge-kyc).
func Purger(cfg config.Config, pool *sql.DB, log *slog.Logger) (*verification.Service, error) {
	files, err := Media(cfg, pool, log)
	if err != nil {
		return nil, err
	}
	return verification.NewService(pool, files, verification.StubProvider{}, nil, verification.Config{}, log), nil
}

// runTimers expires unanswered requests and closes forgotten trips, every
// minute. Each instance may run it: rows are claimed with SKIP LOCKED.
func runTimers(ctx context.Context, e *booking.Engine, d *notification.Dispatcher, log *slog.Logger) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		n1, err1 := e.ExpireRequests(ctx)
		n2, err2 := e.AutoComplete(ctx)
		for _, err := range []error{err1, err2} {
			if err != nil && ctx.Err() == nil {
				log.Error("booking timer failed", "error", err)
			}
		}
		n3, err3 := e.NoShows(ctx)
		if err3 != nil && ctx.Err() == nil {
			log.Error("no-show timer failed", "error", err3)
		}
		if n1+n2+n3 > 0 {
			log.Info("booking timers", "expired", n1, "autoCompleted", n2, "noShows", n3)
			d.Kick()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// runMoney moves money: it creates and releases transfers and issues
// refunds when kicked and every minute (retrying failures), and runs the
// daily reconciliation once a day.
func runMoney(ctx context.Context, work func(context.Context) error, pay *payment.Service, kick <-chan struct{}, log *slog.Logger) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	lastRecon := time.Time{}
	for {
		if err := work(ctx); err != nil && ctx.Err() == nil {
			log.Error("payment worker failed", "error", err)
		}
		if time.Since(lastRecon) > time.Hour {
			lastRecon = time.Now()
			if err := pay.ReconcileDue(ctx); err != nil && ctx.Err() == nil {
				log.Error("reconciliation failed", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-kick:
		case <-t.C:
		}
	}
}

// Partners builds the partner service from configuration. Adapters for
// real partners are added to the switches below.
func Partners(cfg config.Config, pool *sql.DB, places *catalog.Service, fares partner.FareEstimator, log *slog.Logger) (*partner.Service, error) {
	pc := partner.Config{LinkSecret: []byte(cfg.Partners.LinkSecret)}
	if len(pc.LinkSecret) == 0 {
		pc.LinkSecret = []byte(randomSecret()) // local only (config enforces this)
	}
	for _, name := range cfg.Partners.Hotels {
		switch name {
		case "stub":
			pc.Hotels = append(pc.Hotels, partner.Stub{})
		default:
			return nil, fmt.Errorf("unknown hotel provider %q", name)
		}
	}
	for _, name := range cfg.Partners.Rentals {
		switch name {
		case "stub":
			pc.Rentals = append(pc.Rentals, partner.Stub{})
		default:
			return nil, fmt.Errorf("unknown rental provider %q", name)
		}
	}
	for _, name := range cfg.Partners.Transport {
		switch name {
		case "fares":
			pc.Transport = append(pc.Transport, partner.Fares{Table: fares})
		default:
			return nil, fmt.Errorf("unknown transport provider %q", name)
		}
	}
	return partner.NewService(pool, places, pc, log), nil
}

// runRecommend retrains the recommendation model once a day. Instances
// check hourly; an advisory lock keeps two from training at once.
func runRecommend(ctx context.Context, s *recommend.Service, log *slog.Logger) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if err := s.RetrainIfStale(ctx, 24*time.Hour); err != nil && ctx.Err() == nil {
			log.Error("recommendation training failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// sosNotifier lets the safety module push and send live events.
type sosNotifier struct {
	d   *notification.Dispatcher
	hub *realtime.Hub
}

func (n sosNotifier) Push(ctx context.Context, users []string, title, body string, data map[string]string) error {
	link := ""
	if id := data["incidentId"]; id != "" {
		link = "tb://sos/" + id
	}
	return n.d.PushUsers(ctx, users, notification.PushMessage{Title: title, Body: body, Data: data,
		Channel: "safety", Link: link, Actions: []notification.PushAction{{ID: "open", Title: "Open", Link: link}}})
}

func (n sosNotifier) Live(ctx context.Context, users []string, kind string, data any) error {
	return n.hub.Publish(ctx, realtime.Event{To: users, Type: kind, Data: data})
}

// msg91SOS sends SOS alerts through MSG91 templates.
type msg91SOS struct {
	m               notification.MSG91
	alert, allClear string
}

func (s msg91SOS) SendAlert(ctx context.Context, to string, m safety.Message) error {
	tpl := s.alert
	if m.Kind == "all_clear" {
		tpl = s.allClear
	}
	return s.m.SendTemplate(ctx, tpl, to, map[string]string{"name": m.Name, "link": m.Link})
}

func sosSender(c config.SOSConfig, log *slog.Logger) safety.SMS {
	if c.SMSProvider == "msg91" {
		return msg91SOS{m: notification.MSG91{AuthKey: c.MSG91AuthKey}, alert: c.MSG91AlertTemplate, allClear: c.MSG91AllClearTemplate}
	}
	return safety.LogSMS{Log: log}
}

// runSOS keeps alerts moving: it sends whatever is due (retries included),
// sleeping only until the next retry, re-alerts ops about unacknowledged
// incidents and purges old location once an hour.
func runSOS(ctx context.Context, s *safety.Service, log *slog.Logger) {
	lastPurge, lastRemind := time.Time{}, time.Time{}
	for {
		if _, err := s.SendDue(ctx); err != nil && ctx.Err() == nil {
			log.Error("sending SOS alerts failed", "error", err)
		}
		if time.Since(lastRemind) > 30*time.Second {
			lastRemind = time.Now()
			if _, err := s.RemindOps(ctx); err != nil && ctx.Err() == nil {
				log.Error("SOS ops reminder failed", "error", err)
			}
		}
		if time.Since(lastPurge) > time.Hour {
			lastPurge = time.Now()
			if n, err := s.PurgePings(ctx); err != nil && ctx.Err() == nil {
				log.Error("purging old SOS locations failed", "error", err)
			} else if n > 0 {
				log.Info("purged old SOS locations", "pings", n)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(s.NextAlertIn(ctx, 5*time.Second)):
		}
	}
}

// runIndexer keeps the assistant's retrieval index current: soon after
// start (retrying until the AI service is up), then hourly.
func runIndexer(ctx context.Context, ix *assistant.Indexer, log *slog.Logger) {
	wait := 5 * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		st, err := ix.Run(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			log.Warn("assistant index not updated; retrying", "error", err)
			wait = min(wait*2, 10*time.Minute)
			continue
		case st.Embedded > 0 || st.Removed > 0:
			log.Info("assistant index updated", "documents", st.Documents, "embedded", st.Embedded, "removed", st.Removed, "model", st.Model)
		}
		wait = time.Hour
	}
}

// panelKYC lets the admin panel's Approve and Reject buttons use the KYC
// review, the same as the backend console.
type panelKYC struct{ s *verification.Service }

func (k panelKYC) Decide(ctx context.Context, adminID, caseID string, approve bool, reason string) error {
	d := verification.DecisionReject
	if approve {
		d = verification.DecisionApprove
	}
	_, err := k.s.Decide(ctx, adminID, caseID, d, reason)
	return err
}

func (k panelKYC) Revoke(ctx context.Context, adminID, userID, reason string) error {
	return k.s.RevokeBadge(ctx, adminID, userID, verification.BadgeVerifiedBuddy, reason)
}

// panelOps lets the admin panel's people actions use the same services as
// the backend console, so suspensions, trip changes and SOS handling keep
// their rules, refunds, notifications and audit trail.
type panelOps struct {
	ids    *identity.Service
	trips  *booking.Engine
	safety *safety.Service
}

func (o panelOps) SetSuspended(ctx context.Context, r *http.Request, adminID, userID string, suspend bool, reason string) error {
	_, err := o.ids.SetSuspended(ctx, adminID, userID, suspend, reason, identity.MetaOf(r))
	return err
}

func (o panelOps) DeleteAccount(ctx context.Context, r *http.Request, adminID, userID, reason string) error {
	return o.ids.AdminDeleteAccount(ctx, adminID, userID, reason, identity.MetaOf(r))
}

func (o panelOps) AcceptTrip(ctx context.Context, adminID, id, note string) error {
	buddy, err := o.trips.BuddyOf(ctx, id)
	if err != nil {
		return err
	}
	return o.trips.Accept(ctx, buddy, id, note)
}

func (o panelOps) DeclineTrip(ctx context.Context, adminID, id, note string) error {
	return o.trips.AdminDecline(ctx, adminID, id, note)
}

func (o panelOps) CancelTrip(ctx context.Context, adminID, id, note string) error {
	return o.trips.AdminCancel(ctx, adminID, id, note)
}

func (o panelOps) CompleteTrip(ctx context.Context, adminID, id, note string) error {
	return o.trips.AdminComplete(ctx, adminID, id)
}

func (o panelOps) AcknowledgeSOS(ctx context.Context, adminID, id string) error {
	return o.safety.Acknowledge(ctx, adminID, id)
}

func (o panelOps) ResolveSOS(ctx context.Context, adminID, id, note string) error {
	return o.safety.OpsResolve(ctx, adminID, id, "handled", note)
}

// Mailer returns the configured email sender (SMTP, or the log in dev),
// for operator tools such as breach notices.
func Mailer(cfg config.Config, log *slog.Logger) notification.Email {
	ac := cfg.Auth
	if ac.EmailProvider == "smtp" {
		return notification.SMTPSender{
			Host: ac.SMTPHost, Port: ac.SMTPPort, Username: ac.SMTPUsername,
			Password: ac.SMTPPassword, From: ac.EmailFrom,
		}
	}
	return notification.LogSender{Log: log}
}

// appVerifiesPhones is the SMS sender when phones are verified in the app
// through Firebase: the API never texts a code itself.
type appVerifiesPhones struct{}

func (appVerifiesPhones) SendSMS(context.Context, string, string) error {
	return identity.ErrSMSCodesInApp
}
