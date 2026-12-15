# 03 – `chats`-Tabelle, JID-Normalisierung, deterministische Namensauflösung, Tool-Annotations

**Branch:** `plan/03-chats-table` · **Abhängig von:** 01 · **Parallel mit:** 02 · **Aufwand:** ~1,5 Tage

## Kontext
- Es gibt nur die Tabelle `messages(id, chat, sender, push_name, text, timestamp, is_from_me, is_group, media_type, media_proto)`. Chatliste = `MAX(timestamp) GROUP BY chat` + Live-Abfrage `GetJoinedGroups` übers Netz. Namen liegen nur in einem In-Memory-Cache bzw. whatsmeow-Contacts.
- Die Web-UI (Plan 09/10) und die Zugriffsregeln (Plan 04) brauchen eine **persistente, vollständige Chatliste mit Namen**, auch ohne laufende WhatsApp-Verbindung.
- **LID-Problem:** WhatsApp nutzt zunehmend „LIDs“ (`123…@lid`) statt Telefonnummer-JIDs (`49…@s.whatsapp.net`). Derselbe Einzelchat kann unter beiden JIDs auftauchen. Für Zugriffsregeln ist das ein **Sicherheitsproblem** (Regel auf PN-JID, Nachrichten unter LID → Leck). whatsmeow bietet `Store.LIDs.GetPNForLID` / `GetLIDForPN`.
- `resolveChatFilter` nimmt den ersten Treffer aus einer Go-Map → nicht deterministisch.
- Upstream-Issue toloco/whasapo#27: Tool-Annotations fehlen.

## Ziel
1. Tabelle `chats` als einzige Quelle für Chat-Metadaten.
2. Kanonische Chat-JID für jeden Chat (Einzelchats: PN-JID wenn bekannt, sonst LID; Gruppen: `@g.us`).
3. Deterministische, mehrdeutigkeitsbewusste Namensauflösung.
4. Annotations für alle Tools.
5. `status@broadcast` und Newsletter/Kanäle (`@newsletter`) werden standardmäßig **nicht** gespeichert (spart Tokens, kein Nutzen).

## Design

### Migration 002 – `chats`
```sql
CREATE TABLE chats (
  id          INTEGER PRIMARY KEY AUTOINCREMENT, -- stabile Kurz-ID, Basis für "c12" (Plan 05)
  jid         TEXT NOT NULL UNIQUE,              -- kanonische JID
  kind        TEXT NOT NULL,                      -- 'dm' | 'group'
  name        TEXT NOT NULL DEFAULT '',
  last_ts     INTEGER NOT NULL DEFAULT 0,
  last_preview TEXT NOT NULL DEFAULT '',
  last_sender TEXT NOT NULL DEFAULT '',
  unread      INTEGER NOT NULL DEFAULT 0,         -- best effort
  archived    INTEGER NOT NULL DEFAULT 0,
  members     INTEGER NOT NULL DEFAULT 0,         -- Gruppen: Teilnehmerzahl, sonst 0
  updated_at  INTEGER NOT NULL
);
CREATE INDEX idx_chats_last_ts ON chats(last_ts DESC);
CREATE TABLE chat_aliases (alias_jid TEXT PRIMARY KEY, chat_id INTEGER NOT NULL REFERENCES chats(id));
```
- Backfill in der Migration: aus `messages` je `chat` eine Zeile (kind aus `@g.us`, last_* aus jüngster Nachricht).
- `chat_aliases`: LID ↔ PN-Zuordnungen, damit Abfragen per Alias funktionieren.

### Kanonisierung (`internal/wa/jid.go`)
```go
type LIDResolver interface { GetPNForLID(ctx context.Context, lid types.JID) (types.JID, error) }
func CanonicalChat(ctx context.Context, r LIDResolver, jid types.JID) (canonical types.JID, alias *types.JID)
```
- `@lid` → PN wenn auflösbar (Alias = LID), sonst LID selbst.
- Device-Suffixe entfernen (`jid.ToNonAD()`).
- `status@broadcast`, `@newsletter`, `@broadcast` → `ok=false` (nicht speichern). Konstante `skipServers`.
- Jede Nachricht (live + HistorySync) läuft vor dem Speichern durch `CanonicalChat`. Ebenso Sender-JIDs in Gruppen (Sender kanonisieren, damit Namen stimmen).
- **Merge**: Wird später eine LID→PN-Zuordnung bekannt (Event oder beim nächsten Speichern), müssen bestehende Nachrichten unter der LID auf die PN-JID umgeschrieben und die `chats`-Zeilen zusammengeführt werden (`store.MergeChats(ctx, fromJID, intoJID)` in einer Transaktion; `chats.id` des Ziels bleibt, damit Kurz-IDs stabil bleiben; Regeln aus Plan 04 werden mitgemergt – Plan 04 erweitert `MergeChats` entsprechend).

### Pflege der `chats`-Tabelle
`store.UpsertChat(ctx, ChatUpdate)` mit optionalen Feldern (nur gesetzte Felder überschreiben). Quellen:
| Ereignis | Aktualisiert |
|----------|--------------|
| Nachricht gespeichert | `last_ts/preview/sender` (nur wenn neuer), `unread+1` wenn nicht von mir, `unread=0` wenn von mir |
| `HistorySync` Conversation | `name` (`conv.GetName()`), `unread` (`GetUnreadCount`), `archived` |
| Verbindungsaufbau | `GetJoinedGroups` → alle Gruppen mit Name + `members` (einmal pro Connect, im Hintergrund) |
| `events.Contact`, `events.PushName`, whatsmeow-Contacts | `name` für DMs (Priorität: FullName > PushName > BusinessName > FirstName; gespeicherte Namen nicht durch PushName überschreiben, wenn FullName existiert) |
| `events.MarkChatAsRead` | `unread=0` |
| `events.Archive` | `archived` |
| `events.JoinedGroup`, `events.GroupInfo` (Name-Änderung) | `name`, `members` |

`last_preview`: 80 Zeichen, Zeilenumbrüche → Leerzeichen, **rune-sicher** kürzen (heutiges `truncate` schneidet Bytes – bei Umlauten/Emoji kaputt; fixen und testen).

### Namensauflösung (`store.ResolveChat`)
```go
type ChatMatch struct { ID int64; JID, Name, Kind string; LastTS int64 }
func (s *Store) ResolveChat(ctx context.Context, ref string) ([]ChatMatch, error)
```
Reihenfolge, erste nicht-leere Stufe gewinnt:
1. `ref` enthält `@` → exakte JID oder Alias.
2. `ref` matcht `^c\d+$` → `chats.id` (Kurz-ID, wird in Plan 05 sichtbar; hier schon unterstützen).
3. Exakter Name (case-insensitiv, Unicode-normalisiert via `strings.EqualFold`).
4. Name beginnt mit `ref`.
5. Name enthält `ref`.
6. Telefonnummer: Ziffern aus `ref` sind Präfix/Suffix von `jid`-User.
Innerhalb der Stufe sortiert nach `last_ts DESC`, max. 10.
Aufrufer entscheiden: Lesen mit mehreren Treffern → Fehler mit Kandidatenliste (`"'Anna' is ambiguous: c12 Anna Müller, c40 Anna (Uni). Use the id."`). Nie raten.

`get_messages` (bestehend) nutzt ab jetzt `ResolveChat`; das heutige stille „Name nicht gefunden → als Textsuche verwenden“ entfällt → klare Fehlermeldung `"No chat matches 'x'. Use list_chats to find it."`.

`list_chats` (bestehend) liest ab jetzt **nur** aus `chats` (kein Netzwerkaufruf mehr pro Aufruf). Format bleibt vorerst JSON wie heute (Plan 05 ändert Format, Plan 06 Parameter).

`search_contacts` liest zusätzlich aus `chats` (DMs) – Netzwerk/Store-Contacts bleiben als Ergänzung.

### Annotations (#27)
| Tool | readOnly | destructive | idempotent | openWorld |
|------|---------|-------------|-----------|-----------|
| list_chats, get_messages, search_contacts, get_chat | true | – | true | false |
| download_media | true | – | true | false |
| send_message, send_file | false | false | false | true |
Mit `mcp.WithReadOnlyHintAnnotation` etc. (in mcp-go v0.32 vorhanden). Zusätzlich `mcp.WithTitleAnnotation` mit kurzem Titel.
Test: über `server.ListTools` o. ä. alle Tools iterieren und Annotations prüfen – ein neues Tool ohne Annotation muss den Test brechen.

## Schritte (TDD)
1. Migration-002-Tests: leere DB; DB mit Nachrichten (Backfill korrekt, Gruppen/DM erkannt); idempotent.
2. `CanonicalChat`-Tests mit Fake-Resolver: PN bleibt; LID mit Mapping → PN + Alias; LID ohne Mapping → LID; Device-Suffix entfernt; status/newsletter → skip.
3. `UpsertChat`-Tests: Teilupdates, ältere Nachricht überschreibt `last_*` nicht, unread-Logik, Name-Priorität.
4. `MergeChats`-Tests: Nachrichten umgeschrieben, Ziel-ID bleibt, Alias angelegt, doppelte Nachrichten (gleiche id in beiden) kollidieren nicht (Upsert).
5. `ResolveChat`-Tests: alle 6 Stufen, Sortierung, Mehrdeutigkeit, Umlaute (`"müller"` findet `"Müller"`), Emoji im Namen.
6. Rune-sicheres Kürzen.
7. Event-Handler-Tests (Events direkt in `eventHandler` füttern, Store echt, whatsmeow gefaked).
8. Annotations-Test.
9. Implementieren.

## Abnahmekriterien
- [ ] `list_chats` macht keinen Netzwerkaufruf mehr.
- [ ] Ein DM, der unter LID und PN Nachrichten hat, erscheint genau einmal.
- [ ] Status-Updates werden nicht gespeichert; bestehende `status@broadcast`-Nachrichten löscht Migration 002 (dokumentieren).
- [ ] Mehrdeutige Namen führen zu Fehler mit Kandidaten.
- [ ] Alle Tools haben Annotations (Test).
- [ ] Coverage `internal/store` ≥ 80 %, `internal/wa` ≥ 60 %.
- [ ] Definition of Done.

## Nicht-Ziele
Kein neues Ausgabeformat (05), keine neuen Tool-Parameter (06), keine Zugriffsregeln (04).
