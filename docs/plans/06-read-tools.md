# 06 – Lese-Tools v2: list_chats, get_messages, get_message_context, catch_up, get_chat, download_media

**Branch:** `plan/06-read-tools` · **Abhängig von:** 05 · **Parallel mit:** 07, 08, 09 · **Aufwand:** ~2 Tage

## Kontext
Stand nach Plan 05: Tools liefern kompakten Text (`internal/format`), Chats heißen `c<id>`, Nachrichten `m<ref>`. Alle Lesezugriffe aus `internal/mcpserver` laufen über `*store.Scoped` (nur freigegebene Chats, Plan 04). Jeder Aufruf wird über eine Middleware auditiert.

Upstream-Issues, die hier erledigt werden: toloco/whasapo#28 (Pagination + Datumsfilter), #29 (`get_message_context`).

**Leitlinie:** Wenige Tools, gute Defaults, kleine Antworten. Jedes Tool muss mit einem Aufruf das Typische leisten.

## Gemeinsame Bausteine

### Zeitangaben (`internal/timeparse`)
`func Parse(s string, now time.Time, loc *time.Location) (time.Time, error)` akzeptiert:
- RFC3339 (`2026-12-15T14:00:00+01:00`), Datum (`2026-12-15` = Tagesbeginn in `loc`)
- `today`, `yesterday` (Tagesbeginn)
- Relativ: `30m`, `2h`, `3d`, `1w` (= jetzt minus Dauer)
- Wochentage `monday`…`sunday` = letzter solcher Tag (Tagesbeginn), heute zählt nicht
Unbekannt → Fehler mit Liste der erlaubten Formen. Table-driven Tests inkl. Sommerzeitwechsel.

### Cursor
Pagination per Nachrichtenreferenz statt Offset (stabil, auch wenn neue Nachrichten ankommen): `before: "m4700"` / `after: "m4900"`. Für `list_chats`: `cursor` = opaker String (`base64("ts:id")`).

## Tools

### `list_chats`
| Param | Typ | Default | Bedeutung |
|-------|-----|---------|-----------|
| `query` | string | – | Filter auf Name (enthält, case-insensitiv) |
| `kind` | `group`\|`dm` | – | |
| `unread_only` | bool | false | nur `unread > 0` |
| `since` | string | – | nur Chats mit Aktivität seit (timeparse) |
| `limit` | number | 20 | max 100 |
| `cursor` | string | – | aus vorheriger Antwort |
Archivierte Chats standardmäßig ausgeblendet, außer `query` ist gesetzt. Antwort endet bei weiteren Treffern mit `more: cursor=…`.

### `get_messages`
| Param | Typ | Default | Bedeutung |
|-------|-----|---------|-----------|
| `chat` | string | – | `c12`, Name oder JID. **Pflicht, außer `since` ist gesetzt** |
| `since` / `until` | string | – | timeparse |
| `before` / `after` | string | – | `m<ref>` Cursor |
| `from` | string | – | nur Nachrichten dieses Absenders (Name oder `me`) |
| `limit` | number | 30 | max 200 |
Ohne `chat` (nur `since`): chatübergreifend, gruppiert nach Chat, Chats nach letzter Aktivität, Budget gilt gesamt.
Der bisherige Parameter `query` entfällt → Volltextsuche ist `search_messages` (Plan 07). Wird `query` trotzdem übergeben: Fehler `"Use search_messages for text search."` (bis Plan 07 gemergt ist, bleibt die alte LIKE-Suche als Fallback hinter dem Parameter; in Plan 07 entfernen).
Fortsetzungshinweis bei Budget/Limit: `before=m<älteste gezeigte>`.

### `get_message_context` (neu, #29)
| Param | Default | |
|-------|---------|-|
| `message` | – | `m<ref>`, Pflicht |
| `before` | 5 | max 50 |
| `after` | 5 | max 50 |
| `full` | false | Zielnachricht ungekürzt ausgeben |
Ausgabe wie `get_messages`, Zielzeile mit `▶` markiert.

### `catch_up` (neu)
„Was ist neu, seit die KI zuletzt geschaut hat?“ – der größte Hebel gegen wiederholtes Lesen.
- Migration 005: `CREATE TABLE ai_cursors (chat_id INTEGER PRIMARY KEY REFERENCES chats(id) ON DELETE CASCADE, last_ref INTEGER NOT NULL, updated_at INTEGER NOT NULL)`.
- Parameter: `chat` (optional), `per_chat` (Default 20, max 100), `mark` (Default true).
- Ohne Cursor für einen Chat: Startpunkt = letzte 24 h.
- Liefert pro sichtbarem Chat mit neuen Nachrichten einen Block (Format wie `get_messages`); Chats nach Anzahl neuer Nachrichten absteigend. Wenn ein Chat mehr als `per_chat` hat: neueste `per_chat` zeigen + `… 85 earlier new messages, use get_messages chat=c7 after=m4500`.
- Am Ende Übersicht: `3 chats, 41 new messages. Nothing new in 9 other shared chats.`
- `mark=true`: Cursor nur bis zur **zuletzt ausgegebenen** Nachricht vorsetzen (bei Budget-Abschnitt nicht weiter!). Cursor-Update in Transaktion.
- Wenn nichts neu: eine Zeile `Nothing new since <Zeit>.`
- Nachrichten von `me` zählen nicht als „neu“, werden aber zur Einordnung mit angezeigt, wenn zwischen neuen Nachrichten.

### `get_chat`
- Parameter `chat` (Pflicht), `participants` (bool, Default false).
- Ausgabe: Name, Art, Teilnehmerzahl, Beschreibung/Topic (gekürzt 300), Erstellt am, Anzahl gespeicherter Nachrichten, erste/letzte gespeicherte Nachricht, ob Senden erlaubt ist (`send: allowed|not allowed`).
- Mit `participants=true`: Liste `Name (admin)`, max. 256, Telefonnummern gekürzt wie in Plan 05.
- Netzwerkabruf (`GetGroupInfo`) nur wenn verbunden, Ergebnis 1 h in `chats` (`members`, `name`) bzw. neuer Spalte `topic` (Migration 005) cachen; im Secondary-Modus (Plan 02) aus Cache.

### `download_media`
- Parameter: `message` (`m<ref>`, Pflicht). Alte Parameter `message_id` + `chat` entfernen.
- Medien nur aus sichtbaren Chats (Scoped).
- Rückgabe:
  - Bilder/Sticker: als **MCP-Image-Content** (`mcp.NewImageContent`), vorher auf max. 1024 px lange Kante verkleinert und als JPEG (Qualität 80) kodiert (`golang.org/x/image/draw`, WebP-Sticker via `golang.org/x/image/webp` dekodieren). Zusätzlich Textzeile mit Pfad.
  - Andere Typen: Pfad + Größe + MIME als Text.
- Dateien weiterhin im Medienordner; Dateirechte `0600` (heute `0644` – fixen).
- Cache: existiert die Datei schon, nicht neu herunterladen.

### `search_contacts`
Bleibt, Ausgabe kompakt (Plan 05). Liefert nur Kontakte, deren DM sichtbar ist **oder** die noch keinen Chat haben (für neue Unterhaltungen braucht es Senderechte – siehe Plan 08). Max. 10 Treffer.

## Schritte (TDD)
1. `timeparse` vollständig testen.
2. Store-Methoden auf `Scoped` mit Tests: `ListChats(filter)`, `MessagesWindow(chat, since, until, before, after, from, limit)`, `Context(ref, before, after)`, `NewSince(cursors)`, `SetCursor`.
3. Handler-Tests je Tool: Defaults, Grenzen (Limit-Clamping), Fehlermeldungen, Cursor-Fortsetzung liefert nahtlos die nächste Seite (keine Lücke, keine Dopplung), Budget-Hinweis.
4. `catch_up`-Szenarien: erster Aufruf (24 h), zweiter Aufruf ohne neue Nachrichten, Budget-Abschnitt setzt Cursor nur bis zur letzten gezeigten Nachricht, verborgener Chat taucht nicht auf und bekommt keinen Cursor.
5. `download_media`: Bild-Skalierung (Testbild 3000×2000 → 1024×683), WebP-Sticker, Dokument liefert Pfad, Datei aus verborgenem Chat → „not found“.
6. Leak-Test-Fixtures für neue Tools ergänzen (Plan 04 verlangt das).
7. `tools/list`-Größentest anpassen, falls nötig – mit Begründung im PR.

## Abnahmekriterien
- [ ] Typische Fragen brauchen 1 Aufruf: „Was ist neu?“ → `catch_up`; „Was hat Anna heute geschrieben?“ → `get_messages chat=Anna since=today`.
- [ ] Pagination nahtlos (Test).
- [ ] Bilder kommen als Image-Content ≤ 1024 px.
- [ ] Coverage `internal/mcpserver` ≥ 80 %, `internal/timeparse` ≥ 95 %.
- [ ] CHANGELOG mit Breaking Changes (`get_messages.query`, `download_media`-Parameter).
- [ ] Definition of Done.

## Nicht-Ziele
Volltextsuche (07), Senden (08), Prompts (11).
