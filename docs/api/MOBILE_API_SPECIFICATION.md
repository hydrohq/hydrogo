# Staff Mobile API Specification & Integration Guide

> **Base Path:** `/api/v1/mobile`  
> **Protocol:** HTTPS / JSON REST  
> **Auth Scheme:** `Authorization: Bearer <access_token>`

> **Audience:** This is the HydroGo admin/staff mobile surface. Login accepts a
> core `auth.User` (admin, editor, or viewer), not a public `members.Member`.
> A customer/member mobile application must use a separately approved,
> member-native API contract; it must not reuse this endpoint or token table.

> **Machine-readable contract:**
> [`mobile-v1.openapi.json`](mobile-v1.openapi.json) is checked in CI against
> [`baselines/mobile-v1.openapi.json`](baselines/mobile-v1.openapi.json).

---

## 1. Endpoints & Operations

### 1.1 Login & Device Registration
`POST /api/v1/mobile/auth/login`

**Request Body:**
```json
{
  "email": "user@example.com",
  "password": "secret_password",
  "device_id": "9B8F8B60-705E-4B0A-B39C-7F187CE3FA9E",
  "device_name": "iPhone 16 Pro",
  "platform": "iOS"
}
```

**Response (HTTP 200 OK):**
```json
{
  "access_token": "mat_3489fe0b...",
  "refresh_token": "mrt_a98f12c4...",
  "token_type": "Bearer",
  "expires_in": 900,
  "expires_at": "2026-09-19T01:15:00Z"
}
```

---

### 1.2 Token Refresh (Rotation)
`POST /api/v1/mobile/auth/refresh`

**Request Body:**
```json
{
  "refresh_token": "mrt_a98f12c4..."
}
```

**Response (HTTP 200 OK):**
```json
{
  "access_token": "mat_728b9d31...",
  "refresh_token": "mrt_91f4c78a...",
  "token_type": "Bearer",
  "expires_in": 900,
  "expires_at": "2026-09-19T01:30:00Z"
}
```

---

### 1.3 Active Device List
`GET /api/v1/mobile/auth/devices`

**Response (HTTP 200 OK):**
```json
{
  "devices": [
    {
      "device_id": "9B8F8B60-705E-4B0A-B39C-7F187CE3FA9E",
      "device_name": "iPhone 16 Pro",
      "platform": "iOS",
      "created_at": "2026-09-18T10:00:00Z",
      "last_used_at": "2026-09-19T01:00:00Z",
      "is_current": true
    }
  ]
}
```

---

### 1.4 Single Device Logout / Revocation
`POST /api/v1/mobile/auth/revoke`

**Request Body:**
```json
{
  "device_id": "9B8F8B60-705E-4B0A-B39C-7F187CE3FA9E"
}
```

---

### 1.5 Global Logout
`POST /api/v1/mobile/auth/revoke-all`

---

## 2. Standard Mobile Error Envelope

All mobile errors return a standard JSON structure with HTTP 4xx/5xx status codes:

```json
{
  "error": {
    "code": "DEVICE_REVOKED",
    "message": "The session for this device has been revoked.",
    "request_id": "req-98f1-c42e"
  }
}
```

## 3. Idempotency & Offline Sync

- This authentication surface has no retryable business mutation. Future mobile
  resources such as form submissions require an
  `Idempotency-Key: <UUID>` header before they can be published.
- Cached content payloads include `ETag` and support conditional `If-None-Match` requests to minimize mobile battery and data usage.

---

## 3. Compatibility Auth Routes (`/api/v1/auth/mobile/*`)

Staff mobile clients may use the equivalent `/api/v1/auth/mobile/*` aliases:

- `POST /api/v1/auth/mobile/login` — same request and response as `/api/v1/mobile/auth/login`.
- `POST /api/v1/auth/mobile/refresh` — same request and response as `/api/v1/mobile/auth/refresh`.
- `POST /api/v1/auth/mobile/logout` — bearer token required; optional JSON body `{"device_id": "..."}` revokes that device, otherwise the current device. Returns `204 No Content`.

## 4. Push Device Registration (`/api/v1/push/devices*`)

These routes use the authenticated staff/browser session (core `auth.User`):

- `GET /api/v1/push/config` — public response with `{"public_key": "..."}` for web push.
- `POST /api/v1/push/devices` — register or refresh a push device:
  `{"platform": "fcm|apns|webpush", "token": "...", "device_name": "...", "keys": {...}}`.
  Returns `201` with `{"data": {"device": {...}}}`. APNs device tokens must match
  `^[A-Za-z0-9._-]{16,512}$`.
- `GET /api/v1/push/devices` — returns `{"data": {"devices": [...]}}` for the current staff user.
- `DELETE /api/v1/push/devices/{id}` — removes a registered mobile push device (`204 No Content`).
- `POST /api/v1/push/web/subscription` and `DELETE /api/v1/push/web/subscription` manage browser web-push subscriptions.
- `POST /api/v1/push/mobile/subscription` and `DELETE /api/v1/push/mobile/subscription` manage mobile push subscriptions `{"token": "..."}`.

## 5. Admin Device Management

The browser-session admin API exposes active device sessions for staff:

- `GET /api/v1/admin/account/devices` — list the current user's active sessions.
- `DELETE /api/v1/admin/account/devices/{deviceId}` — revoke one of the current user's sessions.
- `POST /api/v1/admin/account/devices/revoke-all` — revoke all other sessions of the current user.
- `GET /api/v1/admin/users/{id}` — user detail including active devices (where enabled).
- `GET /api/v1/admin/users/{id}/devices` — list a staff user's active sessions.
- `DELETE /api/v1/admin/users/{id}/devices/{deviceId}` — revoke a staff user's device session.

Admin device routes require `admin.users.manage` (or an admin session) and return the
standard flat error envelope `{"code", "message", "request_id"}`.
