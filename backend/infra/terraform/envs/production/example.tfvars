# Copy to production.tfvars (git-ignored) and fill in.
github_repo                     = "GPREETHAMSAXON/TravelBuddy"
acm_certificate_arn             = "arn:aws:acm:ap-south-1:123456789012:certificate/00000000-0000-0000-0000-000000000000"
api_public_url                  = "https://api.travelbuddy.app"
razorpay_key_id                 = "rzp_live_xxxxxxxxxxxxxx"
msg91_otp_template_id           = "<DLT template id>"
msg91_sos_template_id           = "<DLT template id>"
msg91_sos_all_clear_template_id = "<DLT template id>"
smtp_username                   = "<SES SMTP user name>"
alarm_emails                    = ["oncall@travelbuddy.app"]
# create_github_oidc_provider   = false   # only if staging is in the same AWS account
# waf_count_only                = true    # first days after launch
