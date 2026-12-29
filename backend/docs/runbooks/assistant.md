# AI assistant runbook

The assistant is a sidecar container next to the API in every task. It is **non-essential**: if it fails, the rest of TravelBuddy keeps working, and the app shows the assistant as unavailable.

## Health

```
GET /v1/admin/assistant/stats
```
Per day for the last two weeks: users, messages, spend in USD (compare with `ASSISTANT_DAILY_BUDGET_USD`), failed and blocked replies, median latency, and thumbs up/down. The CloudWatch dashboard shows `AssistantReplies` by status as it happens.

## Common problems

| Symptom | Cause | Action |
| --- | --- | --- |
| Every reply `failed` | Model provider outage, or the API key is wrong or out of credit | Provider status page (Anthropic, Voyage). Logs with stream prefix `ai`. Temporary fallback: `llm_provider = "scripted"` in Terraform and apply. It answers from TravelBuddy data without a model, basic but grounded. |
| "Daily limit reached" for everyone | `ASSISTANT_DAILY_BUDGET_USD` spent | Expected protection. Raise it only after checking the spend isn't abuse: compare `users` and `messages` with previous days, and look for one user with many sessions in `assistant.usage_daily`. |
| One user hitting limits | Per-user caps (`ASSISTANT_PER_MINUTE`, `ASSISTANT_DAILY_MESSAGES`, `ASSISTANT_USER_DAILY_USD`) | Working as designed. |
| A wrong or unsafe answer reported | Model mistake | Find it in `assistant.messages` (the user's session); add the question to `backend/ai/evals/` with the right expectation; fix the prompt or tool; run `python -m evals.run` with the production model before deploying. |
| Prices or places out of date | The retrieval index refreshes hourly from the catalog | Wait an hour after a catalog edit, or redeploy to rebuild at start. |

## Changing the model

Run the eval set with the new model first (`backend/ai`, `LLM_PROVIDER=... python -m evals.run`) and compare grounding, accuracy and refusal scores with the current one. Change `llm_model` in Terraform only if none drop.
