# NovaPay Payments API Reference

Version `v2.4` — Base URL: `https://api.novapay.example/v2`

This specification documents authentication, payment intents, idempotency, rate limits, webhook verification, and error handling for NovaPay merchant integrations.

## Authentication

All API requests must be made over HTTPS using Bearer authentication with a short-lived OAuth2 JWT access token.

### Obtaining Access Tokens

Exchange your client credentials at `POST /v2/oauth/token` with grant type `client_credentials`:

- **Access token TTL:** 15 minutes (900 seconds).
- **Refresh strategy:** Clients should proactively refresh tokens when fewer than **120 seconds** remain before expiration.
- **Scopes:** `payments:read`, `payments:write`, `refunds:write`, and `webhooks:manage`.

### Verifying JWTs

Tokens are signed with `RS256` using rotating keys published at `/.well-known/jwks.json`. Services must validate the `iss` (`https://auth.novapay.example`), `aud` (`novapay-api`), and `exp` claims, allowing a maximum clock skew of **30 seconds**.

## Payment Intents and Idempotency

Create a charge via `POST /v2/payment-intents` with `amount` (integer minor units, e.g., `4999` for `$49.99`), `currency` (ISO 4217 lowercase), and `customerId`.

### Idempotency Keys

To safely retry requests after network timeouts without double-charging customers, pass an `Idempotency-Key` header (UUIDv4 recommended):

- NovaPay caches the exact HTTP status code and JSON response body for **24 hours** keyed by `(merchantId, Idempotency-Key)`.
- Reusing the same `Idempotency-Key` with a different request payload returns `409 Conflict` (`IDEMPOTENCY_PAYLOAD_MISMATCH`).
- If the original request is still in flight, concurrent retries receive `425 Too Early` and should retry with exponential backoff.

## Rate Limits

Rate limits are enforced per merchant API client using a sliding window algorithm:

- **Standard tier:** 120 requests per minute (burst up to 30 requests/second).
- **Enterprise tier:** 1,200 requests per minute (burst up to 150 requests/second).
- **Response headers:** Every response includes `X-RateLimit-Limit`, `X-RateLimit-Remaining`, and `X-RateLimit-Reset` (Unix epoch seconds).
- Exceeding the quota returns `429 Too Many Requests` along with a `Retry-After` header in seconds.

## Webhooks and Signature Verification

NovaPay delivers asynchronous lifecycle events (`payment.succeeded`, `payment.failed`, `refund.created`, `dispute.opened`) to merchant HTTPS endpoints.

### Verifying Webhook Signatures

Every webhook includes the `NovaPay-Signature` header formatted as `t=<unix_timestamp>,v1=<hex_hmac>`.

1. Construct the signed payload string as `<timestamp>.<raw_request_body>`.
2. Compute `HMAC-SHA256` using your endpoint's webhook signing secret (`whsec_...`).
3. Compare the computed digest against `v1` using a constant-time comparison function.
4. Reject events whose timestamp `t` differs from current server time by more than **5 minutes (300 seconds)** to prevent replay attacks.

### Delivery Retries

Endpoints must return any `2xx` status within **10 seconds**. Failed deliveries are retried up to **8 times** over 36 hours using exponential backoff with jitter. After 8 consecutive failures, the webhook endpoint is automatically paused and an alert email is sent.

## Error Codes

- `400 INVALID_AMOUNT`: Amount must be a positive integer above the currency minimum ($0.50 USD).
- `401 TOKEN_EXPIRED`: Access token expired; mint a new token via `/v2/oauth/token`.
- `402 CARD_DECLINED`: Issuing bank declined the transaction; do not retry automatically.
- `409 IDEMPOTENCY_PAYLOAD_MISMATCH`: Idempotency key was already used with different parameters.
- `429 RATE_LIMITED`: Wait for `Retry-After` seconds before retrying.
- `503 UPSTREAM_PROCESSOR_UNAVAILABLE`: Temporary card network outage; safe to retry with the same `Idempotency-Key`.
