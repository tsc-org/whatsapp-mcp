# whatsapp-mcp – Umsetzungsplan

> **Ausführbare Einzelpläne für Agents: [`docs/plans/`](plans/README.md).** Dieses Dokument ist der Überblick mit Begründungen; bei Widersprüchen gelten die Einzelpläne.

Fork von [toloco/whasapo](https://github.com/toloco/whasapo) (MIT, Go, whatsmeow + mcp-go, SQLite).
Stand Upstream: v0.7.0, 7 Tools, `cmd/whasapo/main.go` (744 Zeilen) + `whatsapp/client.go` (920 Zeilen).

---

## 0. Ausgangslage – Issues & PRs upstream

| # | Typ | Thema | Übernehmen? |
|---|-----|-------|-------------|
| #27 | Issue | Tool-Annotations (`readOnlyHint`, `destructiveHint`) | **Ja, Phase 1** – Clients können Lese-Tools auto-approven |
| #28 | Issue | Pagination (`offset`) + Datumsfilter (`after`/`before`) | **Ja, Phase 2** – als Cursor statt Offset |
| #29 | Issue | `get_message_context` (N Nachrichten um eine ID) | **Ja, Phase 2** |
| #30 | Issue | MCP-Prompts (catch-up, daily-digest) | **Ja, Phase 4** |
| #31 | PR | Reconnect nach `StreamReplaced` + `serve.lock` | **Ja, Phase 1** – kritisch, sonst hängt Server bei 2 Clients |
| #32 | PR | Read-only CLI (`cli chats/search/messages --json`) | **Ja, Phase 4** – billig, nützlich für Claude Code via Bash |
| #33 | PR | Dependabot `golang.org/x/net` | Ja, direkt |

Bekannte Schwachstellen im Code (nicht als Issue erfasst):

- `list_chats` ist **unbegrenzt** → bei 300 Gruppen tausende Tokens pro Aufruf.
- Alle Antworten sind `json.MarshalIndent` → Einrückung, Feldnamen und volle JIDs wiederholen sich in jeder Zeile.
- `resolveChatFilter` nimmt den **ersten** Namenstreffer aus einer Map (zufällige Reihenfolge) → „Anna“ kann mal Chat A, mal Chat B sein.
- Suche per `LIKE '%x%'` → kein Ranking, langsam bei großen DBs.
- Claude Desktop + Claude Code gleichzeitig ⇒ zwei `serve`-Prozesse mit derselben Session ⇒ `StreamReplaced`-Pingpong.

---

## 1. Fork & Umbenennung (Phase 0, ~½ Tag)

1. `gh repo fork toloco/whasapo --org tsc-org --fork-name whatsapp-mcp --clone=false`, Remote umstellen, `upstream` behalten.
2. Modulpfad `github.com/tsc-org/whatsapp-mcp`, Binary **`wamcp`** (kurz, tippbar), `cmd/wamcp/`.
3. Datenverzeichnis `~/.wamcp` (Windows `%LOCALAPPDATA%\wamcp`), Env `WAMCP_DB`.
   **Migration:** existiert `~/.whasapo/session.db` und neues Dir nicht → kopieren (kein Re-Pairing).
4. `repoAPI`, `install.sh`, `install.ps1`, Makefile, CI-Release, README, `store.SetOSInfo("whatsapp-mcp", …)` anpassen.
5. LICENSE: MIT-Hinweis auf Original-Autor behalten, eigenen Copyright-Zeile ergänzen.
6. Hinweis: Name `whatsapp-mcp` ist auf GitHub schon belegt (lharries/whatsapp-mcp, Python). Kein Blocker, aber README sollte klar abgrenzen.

---

## 2. Architektur-Umbau (Phase 1, ~1–2 Tage)

Ziel: Platz schaffen für Policy, GUI und schlankere Tools. `main.go` ist zu groß.

```
cmd/whatsapp-mcp/main.go        # nur Subcommand-Dispatch
internal/wa/                    # whatsmeow-Verbindung, Events, Send/Download
internal/store/                 # SQLite: messages, chats, policy, audit; FTS5
internal/policy/                # Zugriffsregeln (siehe Abschnitt 4)
internal/mcpserver/             # Tool-Definitionen, Handler, Formatter
internal/format/                # kompaktes Text-Ausgabeformat
internal/ui/                    # lokale Web-GUI (embed.FS)
internal/daemon/                # (Phase 5) Single-Connection-Daemon
```

Inhalt Phase 1:
- PR #31 übernehmen (Reconnect + Lockfile).
- Tool-Annotations (#27): `list_chats`, `get_messages`, `search_*`, `get_chat`, `download_media` → `readOnlyHint`; `send_*` → `destructiveHint:false, openWorldHint:true`.
- Neue Tabelle `chats(jid PK, name, is_group, last_ts, unread, archived, muted)` – wird aus Messages, HistorySync-Conversations und `GetJoinedGroups` befüllt. Spart die teure `MAX(timestamp) GROUP BY`-Query und ist Grundlage für GUI.
- Tests: table-driven, `go test -race ./...`, Store-Tests gegen `:memory:`.

---

## 3. Token-Sparen & bessere Tools (Phase 2, ~2–3 Tage)

### 3.1 Ausgabeformat: kompakt statt JSON

Heute (eine Nachricht, ~75 Tokens):
```json
{
  "id": "3A33E76764F99009CBF1",
  "chat": "120363012345678901@g.us",
  "sender": "4917612345678@s.whatsapp.net",
  "push_name": "Anna",
  "text": "Bin in 10 min da",
  "timestamp": "2026-12-15T14:03:11+01:00",
  "is_from_me": false,
  "is_group": true
}
```

Neu (~15 Tokens):
```
# Familie (g:7) · 3 Nachrichten · 15.12.
14:03 Anna: Bin in 10 min da  ^a1
14:05 ich: ok 👍  ^a2
14:07 Papa: [Bild] Stau auf der A9  ^a3
```

Regeln:
- Kopfzeile pro Chat, Datum nur bei Tageswechsel, Uhrzeit HH:MM in lokaler Zeitzone.
- **Kurz-IDs**: Chats `g:7` / `c:12`, Nachrichten `^a1` – Mapping in einer Session-Tabelle, Tools akzeptieren Kurz-ID, JID **oder** Namen.
- Leere Felder weglassen, `is_from_me` → „ich“.
- Lange Texte auf ~500 Zeichen kürzen mit `… [+1.2k, ^a3 ganz lesen]`.
- Optional `format: "json"` für Skripte.
- Erwartete Ersparnis: **70–80 %** bei `get_messages`.

### 3.2 Tool-Set (Ziel: wenige, mächtige Tools – jedes Tool kostet dauerhaft Tokens im System-Prompt)

| Tool | Status | Zweck / Token-Aspekt |
|------|--------|----------------------|
| `list_chats` | ändern | Default `limit=20`, Filter `query`, `type=group|dm`, `unread_only`, `since`. Nur erlaubte Chats. Cursor-Pagination. |
| `get_messages` | ändern | `chat` (Pflicht, außer bei `since`), `since`/`until` (ISO **oder** relativ: `2h`, `today`, `yesterday`), `limit=30`, `before`-Cursor. Ersetzt #28. |
| `search_messages` | **neu** | FTS5-Volltextsuche über alle erlaubten Chats, gerankt, nur Snippets ±60 Zeichen + Kurz-ID. Ersetzt `query` in `get_messages`. |
| `get_message_context` | **neu** (#29) | `message`, `before=5`, `after=5`. Ideal nach `search_messages`. |
| `catch_up` | **neu** | „Was ist neu seit ich zuletzt geschaut habe?“ – pro Chat Cursor `ai_last_seen`. Liefert nur neue Nachrichten, gruppiert, mit Zählern. Größter Hebel gegen wiederholtes Lesen. |
| `get_chat` | behalten | Teilnehmerliste nur auf Wunsch (`participants: true`) – bei 200er-Gruppen sonst teuer. |
| `search_contacts` | behalten | Ergebnis kompakt, max 10. |
| `send_message` | ändern | `reply_to` (Zitat), Name/Kurz-ID als Ziel mit **eindeutiger** Auflösung (bei Mehrdeutigkeit Fehler + Kandidaten, nie raten). Nur bei Policy `write`. |
| `send_file` | behalten | Policy `write` + Pfad-Allowlist (z. B. nur `~/Downloads`, `~/Desktop`) gegen Exfiltration. |
| `download_media` | behalten | Nur erlaubte Chats; Bilder optional direkt als MCP-Image-Content (klein skaliert) statt Pfad. |
| `react` | optional | Emoji-Reaktion, 1 Zeile Output. |
| `mark_read` | optional | Explizit, nicht automatisch. |

Bewusst **nicht**: separates `get_unread`, `get_group_participants`, `list_groups` → in obige Parameter gefaltet.

### 3.3 Weitere Spar-Maßnahmen
- Tool-Beschreibungen auf 1 Satz kürzen, Parameter-Beschreibungen ohne Beispiel-JIDs.
- Hartes Output-Budget pro Aufruf (z. B. 8k Tokens ≈ 32k Zeichen) → danach abschneiden + Cursor-Hinweis.
- Name-Auflösung deterministisch: exakter Treffer > Präfix > enthält, sortiert nach letzter Aktivität.

---

## 4. Zugriffskontrolle pro Chat (Phase 3, ~2 Tage)

### Modell: zwei Modi + Ausnahmen

Globaler Schalter `mode` (Tabelle `settings`):

| Modus | Bedeutung | Ausnahmen-Liste bedeutet |
|-------|-----------|--------------------------|
| `allowlist` – **„nix außer x“** (Default) | Alle Chats verborgen | Diese Chats sind sichtbar |
| `denylist` – **„alles außer x“** | Alle Chats lesbar | Diese Chats sind verborgen |

Tabelle `chat_rules(jid PK, listed BOOL, can_send BOOL, updated_at)`.

- **Senden ist immer explizit pro Chat** (`can_send`), in beiden Modi. „Alles lesbar“ heißt nie „überall darf die KI schreiben“.
- Wechsel zwischen Modi behält beide Listen getrennt (`listed_allow`, `listed_deny`), damit ein Umschalten nichts zerstört.
- Optional: Ausnahmen auch per Muster (z. B. „alle Gruppen“, „alle DMs“, Name enthält „Arbeit“) – Phase 3b, nur wenn nötig.
- Optional `store_hidden = false` → Nachrichten verborgener Chats gar nicht speichern.

Effektiver Zugriff: `visible = (mode == allowlist) ? listed : !listed`; `send = visible && can_send`.

### Durchsetzung
- **Zentral im Store-Layer**, nicht in den Handlern: jede Query joint gegen `chat_policy` (`WHERE effective_access(chat) >= read`). Kein Tool kann es vergessen.
- `send_*` prüft `write`; Fehlermeldung für verborgene Chats ist identisch zu „Chat nicht gefunden“ (kein Leak, dass er existiert).
- `search_contacts` / `get_chat` filtern ebenso; Gruppen-Teilnehmer bleiben sichtbar, aber deren DMs nicht.
- `serve` lädt Policy bei Änderung neu (SQLite `PRAGMA data_version` pollen, alle 2 s) → **kein Neustart** von Claude nötig.
- **Audit-Log** `audit(ts, tool, chat, count, action)`: was hat die KI wann gelesen/gesendet. In der GUI sichtbar.

---

## 5. GUI (Phase 3–4, ~3–4 Tage)

### Technik-Entscheidung
| Option | Pro | Contra |
|--------|-----|--------|
| **Lokale Web-UI im Binary** (`whatsapp-mcp ui`, `embed.FS`, öffnet Browser) | Ein Binary, kein CGO, alle OS, schnell gebaut | Läuft im Browser-Tab |
| Wails / Fyne Desktop-App | „echte“ App | CGO, plattformspezifische Builds, deutlich mehr Aufwand |
| macOS-Menüleiste (systray) | bequem | nur sinnvoll zusätzlich |

**Entscheidung:** Web-UI im Binary. Aufruf `wamcp config` → startet lokalen Server, öffnet Standardbrowser, beendet sich wenn Tab geschlossen (Heartbeat-Timeout) oder per Ctrl+C. Später optional Menüleisten-Icon.

### Funktionen
1. **Chats & Zugriff** (Hauptansicht): oben Modus-Umschalter `Nix außer … / Alles außer …`; darunter Liste aller Chats (Suche, Filter Gruppen/DMs/archiviert) mit Checkbox „sichtbar“ bzw. „verborgen“ (je nach Modus) und separatem Schalter „KI darf senden“; Mehrfachauswahl + Bulk-Aktion; Vorschau letzte Nachricht; Zähler „KI sieht 12 von 340 Chats“.
2. **Einstellungen**: „Nachrichten verborgener Chats nicht speichern“, Pfad-Allowlist für `send_file`.
3. **Aktivität**: Audit-Log (Zeit, Tool, Chat, Anzahl Nachrichten), Filter.
4. **Verbindung**: Status, Pairing per QR im Browser, Re-Pair, Version/Update.

### Sicherheit
- Bind nur `127.0.0.1`, zufälliger Port, zufälliges Token in URL (einmalig) → Session-Cookie `HttpOnly; SameSite=Strict`.
- `Host`-Header prüfen (DNS-Rebinding), CSRF-Token für POST, strikte CSP ohne Inline-Script.
- UI liest/schreibt nur SQLite; braucht keine eigene WhatsApp-Verbindung – außer beim Pairing (dann Lock aus PR #31 respektieren).

### Frontend
Kein Build-Toolchain-Zwang: Vanilla JS + HTMX oder kleines Svelte-Bundle, als Assets embedded. Budget < 80 kB JS.

---

## 6. Prompts, CLI, Daemon (Phase 4–5)

- **MCP-Prompts (#30):** `catch_up(chat?)`, `daily_digest`, `draft_reply(chat)` – nutzen intern dieselben kompakten Queries.
- **CLI (#32):** `whatsapp-mcp cli chats|search|messages|context --json`, respektiert Policy. Für Claude Code oft günstiger als MCP (Tool-Definitionen kosten nichts im Prompt).
- **Daemon (Phase 5, optional aber empfehlenswert):** ein Hintergrundprozess hält die einzige WhatsApp-Verbindung; `serve` wird zum dünnen stdio-Proxy über Unix-Socket. Löst endgültig „Claude Desktop + Claude Code gleichzeitig“ und lässt GUI live Daten sehen. Alternativ MCP Streamable HTTP direkt anbieten.

---

## 7. Reihenfolge & Aufwand

| Phase | Inhalt | Aufwand |
|-------|--------|---------|
| 0 | Fork, Rename, Migration, CI | ½ Tag |
| 1 | Refactor in Pakete, PR #31, Annotations, `chats`-Tabelle | 1–2 Tage |
| 2 | Kompaktformat, Kurz-IDs, neue/geänderte Tools, FTS5 | 2–3 Tage |
| 3 | Policy-Modell + Durchsetzung + Audit | 2 Tage |
| 3b | Web-GUI (Chats & Zugriff, Defaults, Aktivität, Pairing) | 3–4 Tage |
| 4 | Prompts, CLI | 1 Tag |
| 5 | Daemon / Single-Connection | 2–3 Tage |

Jede Phase: TDD, `go test -race -cover ./...` ≥ 80 % für `store`, `policy`, `format`; Go-Review vor Merge; Release-Tag.

---

## 8. Entscheidungen

Getroffen:
- Fork unter **tsc-org/whatsapp-mcp**, Binary `wamcp`.
- Zugriff: zwei Modi „nix außer x“ (Default) / „alles außer x“, Senden immer explizit.
- GUI: Web-UI via `wamcp config`.

Offen:
1. Upstream-Kompatibilität: Änderungen (z. B. Annotations, Format) auch als PRs zurück an toloco schicken?
2. Daemon-Architektur gleich mitplanen oder erst nach Phase 4?
