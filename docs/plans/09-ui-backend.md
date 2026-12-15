# 09 – `wamcp config`: lokaler Webserver, JSON-API, Pairing im Browser

**Branch:** `plan/09-ui-backend` · **Abhängig von:** 02, 04 · **Parallel mit:** 05–08 · **Aufwand:** ~2 Tage

## Kontext
Der Nutzer will per GUI festlegen, welche Chats die KI sehen darf (Modus „nix außer x“ / „alles außer x“, Senderecht pro Chat – Datenmodell aus Plan 04: `settings`, `chat_rules`, `audit_log`; Chats aus Plan 03: `chats`). Entscheidung: **Web-UI im Binary**. `wamcp config` startet einen lokalen Server und öffnet den Browser. Dieser Plan liefert Server + API + Sicherheit; Plan 10 die Oberfläche (statische Dateien, eingebettet).

Bis Plan 10 fertig ist, liefert der Server unter `/` eine minimale Platzhalterseite.

## Design

### Befehl
```
wamcp config [--no-open] [--port N]
```
- Port Default 0 (zufällig freier Port), Bind **nur** `127.0.0.1`.
- Token: 32 Byte `crypto/rand`, base64url.
- Öffnet `http://127.0.0.1:<port>/auth?t=<token>` im Standardbrowser (`open` / `xdg-open` / `rundll32 url.dll,FileProtocolHandler`; Funktion injizierbar). Gibt die URL auch im Terminal aus.
- Lebensdauer: beendet sich bei Ctrl+C, oder wenn 2 min lang kein Heartbeat kam (`POST /api/heartbeat` alle 20 s aus der UI) **nachdem** mindestens einmal einer kam. Vorher (Browser noch nicht geöffnet) max. 10 min warten.
- Kann laufen, während `wamcp serve` läuft (nur DB-Zugriff, keine WhatsApp-Verbindung) – Ausnahme Pairing, s. u.

### Paket `internal/ui`
```
internal/ui/
  server.go     // New(Deps) http.Handler, Start(ctx, Options)
  auth.go       // Token, Session-Cookie, CSRF
  middleware.go // Host-Check, Security-Header, Logging (stderr)
  api_state.go, api_chats.go, api_settings.go, api_audit.go, api_pair.go
  assets/       // embed.FS, Plan 10 füllt das
```
Abhängigkeiten über Interfaces (`Store`-Teilmenge: ungefilterte Chatliste + Regeln + Settings + Audit; `Pairer`; `LockInfo`).

### Sicherheit (alle Punkte Pflicht, alle getestet)
1. **Bind** `127.0.0.1` (nicht `localhost`, nicht `0.0.0.0`).
2. **Host-Check**: `Host`-Header muss `127.0.0.1:<port>` oder `localhost:<port>` sein, sonst 421 (DNS-Rebinding-Schutz).
3. **Auth**: `GET /auth?t=<token>` vergleicht konstant-zeitlich (`subtle.ConstantTimeCompare`), setzt Cookie `wamcp_session=<zufällige Session-ID>; HttpOnly; SameSite=Strict; Path=/` und leitet auf `/` (ohne Token in URL) um. Token ist danach **verbraucht** (einmalig). Neue Tabs nutzen das Cookie. Ohne gültige Session: alle Routen außer `/auth` → 401 (HTML-Seite: „Bitte `wamcp config` erneut ausführen“).
4. **CSRF**: alle nicht-GET-Requests brauchen Header `X-Wamcp-CSRF: <csrf>` (zufällig pro Session, wird über `GET /api/state` geliefert) **und** `Content-Type: application/json`. `Origin` muss, falls vorhanden, gleich der eigenen Origin sein.
5. **Header**: `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; font-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `X-Frame-Options: DENY`, `Cache-Control: no-store` für `/api/*`.
6. Request-Body-Limit 64 KB, JSON strikt (`DisallowUnknownFields`), Validierung aller Felder.
7. Keine Nachrichteninhalte über die API außer der Vorschau (`last_preview`, 80 Zeichen) – die UI ist für Freigaben, nicht zum Lesen.

### API (JSON, Fehler als `{"error": "…"}` mit passendem Status)
| Methode & Pfad | Zweck |
|----------------|-------|
| `GET /api/state` | `{mode, store_hidden, send_file_dirs, counts:{total, visible, can_send, groups, dms}, connection:{paired, primary_pid?, account?}, version, csrf}` |
| `GET /api/chats?q=&kind=group|dm&filter=all|visible|hidden|listed&archived=0|1&cursor=&limit=` | Liste: `{items:[{id, ref:"c12", name, kind, members, last_ts, last_preview, unread, archived, in_allowlist, in_denylist, can_send, visible}], next_cursor}`; Sortierung: letzte Aktivität. Limit Default 100, max 500. |
| `PATCH /api/chats` | Bulk: `{ids:[…], listed?: bool, can_send?: bool}` – `listed` bezieht sich auf die Liste des **aktuellen** Modus. `can_send=true` setzt automatisch `listed` so, dass der Chat sichtbar ist. Erhöht `policy_version`. Antwort: aktualisierte Items + neue Counts. |
| `PUT /api/settings` | `{mode?, store_hidden?, send_file_dirs?}`; Verzeichnisse müssen existieren, absolut oder `~`; Moduswechsel ändert keine Listen. |
| `POST /api/hidden/purge` | löscht Nachrichten verborgener Chats (`store.PurgeHiddenMessages`), Antwort `{deleted}`. Erwartet `{confirm:"DELETE"}`. |
| `GET /api/audit?cursor=&limit=&chat=` | Einträge mit Chatname. |
| `POST /api/heartbeat` | 204 |
| `GET /api/pair` (SSE) | Pairing-Stream, s. u. |
| `POST /api/pair/start`, `POST /api/pair/cancel` | |

### Pairing im Browser
- Nur möglich, wenn der WhatsApp-Lock (Plan 02, `internal/instance`) frei ist **oder** die bestehende Session ungültig ist. Läuft ein `serve` als primary → `409 {"error":"wamcp is running in <app> (pid N). Pairing is only needed if the session expired."}`.
- `POST /api/pair/start` erwirbt Lock, startet whatsmeow-QR-Flow (Logik mit `cmdPair` teilen → gemeinsame Funktion in `internal/wa/pair.go` mit Callback für QR-Codes und Status; `cmdPair` nutzt sie fürs Terminal).
- `GET /api/pair` (Server-Sent Events): `event: qr` mit `data: <PNG data-URL>` (QR als PNG via `rsc.io/qr` – schon indirekte Dependency – oder `github.com/skip2/go-qrcode`), `event: status` (`waiting|success|failed|timeout`), `event: account`.
- Nach Erfolg: 10 s Kontakte/History synchronisieren lassen (wie `cmdPair`), dann Lock freigeben.

### Integration
- `main.go`: Subcommand `config` (und Alias `ui`).
- `wamcp access` (Plan 04) bleibt als CLI-Alternative.
- Plan 02 `doctor`-Infos in `/api/state.connection` wiederverwenden.

## Schritte (TDD)
1. Middleware-Tests mit `httptest`: falscher Host → 421; ohne Session → 401; `/auth` mit falschem Token → 401; richtiges Token → Cookie + Redirect, zweite Verwendung → 401; POST ohne CSRF → 403; falscher Content-Type → 415; fremde Origin → 403; Header gesetzt; Body > 64 KB → 413.
2. API-Tests gegen echten Store in `t.TempDir()`: Filter/Pagination; PATCH in beiden Modi (inkl. `can_send` macht sichtbar); Settings-Validierung; Moduswechsel behält Listen; `policy_version` steigt; Purge mit/ohne Bestätigung.
3. Lifecycle-Tests mit Fake-Clock: Heartbeat-Timeout beendet; ohne ersten Heartbeat 10 min.
4. Pairing mit Fake-Pairer: Lock belegt → 409; QR-Events kommen per SSE an; Erfolg gibt Lock frei.
5. Browser-Öffnen-Funktion injiziert, Test prüft URL-Form.
6. Manueller Test (im PR beschreiben): `wamcp config` öffnet Browser, Platzhalterseite lädt, `curl` ohne Cookie → 401.

## Abnahmekriterien
- [ ] Alle 7 Sicherheitspunkte haben Tests.
- [ ] `gosec ./internal/ui/...` ohne High-Findings (falls installiert; sonst im PR vermerken).
- [ ] Änderungen über die API wirken ohne Neustart im laufenden `serve` (Integrationstest: Store teilen, Regel per API ändern, `Scoped` sieht sie).
- [ ] Coverage `internal/ui` ≥ 80 %.
- [ ] Definition of Done.

## Nicht-Ziele
Gestaltung/Frontend (Plan 10). Fernzugriff, mehrere Nutzer, HTTPS.
