# Application secrets. Terraform creates the empty secret; the values are
# set once from your terminal so they never enter Terraform state:
#
#   aws secretsmanager put-secret-value --region ap-south-1 \
#     --secret-id travelbuddy-<environment>/app \
#     --secret-string "{\"JWT_SIGNING_KEY\":\"$(openssl rand -base64 32)\",\"OTP_SECRET\":\"$(openssl rand -base64 32)\",\"KYC_ID_HASH_SECRET\":\"$(openssl rand -base64 32)\",\"RAZORPAY_KEY_SECRET\":\"<test key secret>\",\"RAZORPAY_WEBHOOK_SECRET\":\"<webhook secret>\",\"AI_INTERNAL_TOKEN\":\"$(openssl rand -hex 32)\",\"PARTNER_LINK_SECRET\":\"$(openssl rand -hex 32)\"}"
#
# RAZORPAY_KEY_SECRET is the secret of the rzp_test_ key pair (Razorpay
# dashboard, Test Mode, Account & Settings, API Keys); its key ID goes in
# razorpay_key_id. RAZORPAY_WEBHOOK_SECRET is the secret you choose when
# adding the webhook (https://<api>/v1/webhooks/razorpay). Staging takes
# only test keys (rzp_test_), production only live keys (rzp_live_); the API
# refuses to start otherwise.
#
# Production also needs MSG91_AUTH_KEY (sign-in codes and SOS SMS) and
# FCM_CREDENTIALS_JSON (push) from day one.
#
# For real push notifications, add FCM_CREDENTIALS_JSON (the Firebase
# service-account key file's contents) to the same secret, then set
# push_provider = "fcm". Likewise MSG91_AUTH_KEY before setting
# sos_sms_provider = "msg91".
#
# AI_INTERNAL_TOKEN (required, Phase 8) is shared by the API and its AI
# sidecar: openssl rand -hex 32. Add ANTHROPIC_API_KEY before setting
# llm_provider = "anthropic", and VOYAGE_API_KEY before embed_provider =
# "voyage".
#
# PARTNER_LINK_SECRET (required, Phase 10) signs "book with partner"
# links: openssl rand -hex 32. An existing environment must add it to the
# secret (get-secret-value, add the key, put-secret-value) before deploying
# Phase 10, or new tasks will not start. Rotating it only expires open
# offer links (they live 24 hours anyway).
#
# Never rotate KYC_ID_HASH_SECRET casually: fingerprints made with the old
# value stop matching, so duplicate-ID detection misses older cases.

resource "aws_secretsmanager_secret" "app" {
  name                    = "${var.name}/app"
  description             = "TravelBuddy API signing, OTP, ID-fingerprint, Razorpay and assistant secrets"
  recovery_window_in_days = var.environment == "production" ? 30 : 7
}
