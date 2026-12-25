# KNOTIA Core — CAPTCHA & Bot Protection

- Spec: `core/captcha`
- Version: 0.1 (v0.8.89)

KNOTIA can require a CAPTCHA on new registrations and logins using Google
reCAPTCHA (v2 checkbox or v3 score) or Cloudflare Turnstile.

## 1. Settings

Admin settings group **CAPTCHA・ボット対策**:

| Key | Env | Default | Description |
| --- | --- | --- | --- |
| `captcha_provider` | `KNOTIA_CAPTCHA_PROVIDER` | `none` | `none`, `recaptcha` or `turnstile`. |
| `captcha_recaptcha_mode` | `KNOTIA_CAPTCHA_RECAPTCHA_MODE` | `v2` | reCAPTCHA mode: `v2` checkbox or `v3` score. |
| `captcha_site_key` | `KNOTIA_CAPTCHA_SITE_KEY` | `""` | Public site key sent to the browser. |
| `captcha_secret_key` | `KNOTIA_CAPTCHA_SECRET_KEY` | `""` | Server-side secret key (never exposed by APIs). |
| `captcha_min_score` | `KNOTIA_CAPTCHA_MIN_SCORE` | `0.5` | Minimum reCAPTCHA v3 score (`0.1`–`0.9`). |

Saving settings with `captcha_provider` set to `recaptcha` or `turnstile`
requires both `captcha_site_key` and `captcha_secret_key`; otherwise
`400 invalid_input` is returned. A provider configured via environment with
missing keys fails closed with `503 captcha_not_configured`.

## 2. Public discovery

`GET /api/v1/auth/captcha` (public) returns:

```json
{ "enabled": true, "provider": "recaptcha", "site_key": "…", "recaptcha_mode": "v3" }
```

When disabled, `enabled` is `false` and `provider`/`site_key` are empty. The
secret key is never returned.

## 3. Enforcement

When a provider is enabled, the following endpoints require a non-empty
`captcha_token` in the JSON body:

- `POST /api/v1/auth/register` (action `register`)
- `POST /api/v1/auth/login` (action `login`)
- `POST /api/v1/auth/passkeys/login/finish` (action `login`; passkey login)

The two-factor completion endpoint (`POST /api/v1/auth/login/2fa`) does not
repeat CAPTCHA because its challenge is issued only after the password login
step passed CAPTCHA.

Verification calls the provider siteverify endpoint with `secret`, `response`
and `remoteip`:

- **reCAPTCHA v2:** success requires `success: true`.
- **reCAPTCHA v3:** success requires `success: true`, `score >= captcha_min_score`
  and `action` equal to `login` or `register` as appropriate.
- **Turnstile:** success requires `success: true`.

Errors:

| Status | Code | Meaning |
| --- | --- | --- |
| `400` | `captcha_required` | No `captcha_token` supplied while CAPTCHA is enabled. |
| `403` | `captcha_failed` | Provider rejected the token, score too low or action mismatched. |
| `503` | `captcha_not_configured` | Provider enabled but site/secret keys are missing. |
| `503` | `captcha_unavailable` | Siteverify was unreachable, returned non-2xx or malformed JSON (fail closed). |

Password reset request endpoints and admin operations are not CAPTCHA-gated.

## 4. Web client

`web/src/lib/CaptchaWidget.svelte` renders the configured provider inside the
login/registration form:

- reCAPTCHA v2: explicit widget rendered into `.captcha-container` with dark/
  light theme matching the page.
- reCAPTCHA v3: loads `api.js?render=<siteKey>` and executes with the form
  action on mount, setting the token automatically.
- Turnstile: explicit widget via `turnstile.render`.

Missing tokens are blocked client-side with a Japanese error message. Failed
auth responses and switching between login/register reset the widget so a fresh
token is required.
