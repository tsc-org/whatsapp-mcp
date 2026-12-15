# 07 – Volltextsuche (SQLite FTS5) + Tool `search_messages`

**Branch:** `plan/07-search-fts` · **Abhängig von:** 05 · **Parallel mit:** 06, 08, 09 · **Aufwand:** ~1 Tag

## Kontext
Heute sucht `get_messages(query)` per `LIKE '%x%'` über `push_name` und `text`: kein Ranking, keine Umlaut-Toleranz, Full-Table-Scan, und es liefert ganze Nachrichten (viele Tokens). Plan 06 entfernt `query` aus `get_messages`; dieser Plan liefert den Ersatz.

Verifiziert: `modernc.org/sqlite` (v1.47) unterstützt FTS5 inkl. `tokenize='unicode61 remove_diacritics 2'` („munchen“ findet „München“).

Alle MCP-Lesezugriffe laufen über `*store.Scoped` (Plan 04), Referenzen `c<id>`/`m<ref>` (Plan 05).

## Design

### Migration (nächste freie Nummer, voraussichtlich 006)
```sql
CREATE VIRTUAL TABLE messages_fts USING fts5(
  text, sender_name,
  ref UNINDEXED,
  tokenize = 'unicode61 remove_diacritics 2'
);
-- Backfill
INSERT INTO messages_fts(text, sender_name, ref) SELECT text, push_name, ref FROM messages;
-- Pflege
CREATE TRIGGER messages_fts_ai AFTER INSERT ON messages BEGIN … END;  -- Achtung: ref wird erst im ref-Trigger gesetzt (Plan 05) → FTS-Insert muss nach ref-Vergabe passieren: Trigger AFTER UPDATE OF ref + AFTER INSERT WHEN NEW.ref IS NOT NULL
CREATE TRIGGER messages_fts_au AFTER UPDATE OF text, push_name ON messages BEGIN … END;
CREATE TRIGGER messages_fts_ad AFTER DELETE ON messages BEGIN … END;
```
Der Agent muss die Trigger-Reihenfolge mit dem `ref`-Trigger aus Plan 05 sauber lösen und testen (Insert → genau ein FTS-Eintrag mit korrekter `ref`; Upsert mit Textänderung → FTS aktualisiert, kein Duplikat; `MergeChats` aus Plan 03 ändert nur `chat`, FTS unberührt).
Medien-Platzhalter (`[image]` ohne Caption) nicht indexieren (Text leer lassen), Captions schon.
Backfill bei großen DBs (100k+ Nachrichten) in der Migration ist ok (einmalig, Sekunden) – im PR Laufzeit für 100k Testnachrichten angeben.

### Query-Sicherheit
Nutzereingaben dürfen nie roh in `MATCH` landen (FTS-Syntaxfehler, Operator-Injection):
`func BuildMatch(q string) (string, error)`:
- In Tokens zerlegen (Whitespace), jedes Token als Phrase quoten (`"` verdoppeln).
- Token mit Endung `*` → Präfixsuche (`"abc"*`).
- In Anführungszeichen gesetzte Eingabe `"genaue phrase"` bleibt Phrase.
- `OR` (groß) zwischen Tokens erlaubt, sonst implizites AND.
- Leere Eingabe / nur Sonderzeichen → Fehler.

### Store (`Scoped`)
```go
type SearchQuery struct { Text, Chat, From string; Since, Until time.Time; Limit int }
type Hit struct { Ref int64; ChatID int64; ChatName string; TS time.Time; Sender, Snippet string }
func (s *Scoped) Search(ctx context.Context, q SearchQuery) ([]Hit, error)
```
- Join `messages_fts` → `messages` (über `ref`) → `chats` + Sichtbarkeitsfragment.
- Ranking: `bm25(messages_fts)` gemischt mit Aktualität: `ORDER BY bm25(...) + (strftime('%s','now') - m.timestamp)/86400.0 * 0.05` (Gewicht als Konstante, im Test begründen).
- Snippet: `snippet(messages_fts, 0, '«', '»', '…', 12)`.
- Limit Default 20, max 100.

### Tool `search_messages`
| Param | Default | |
|-------|---------|-|
| `query` | – | Pflicht. Wörter, `"Phrase"`, `präfix*`, `OR` |
| `chat` | – | einschränken |
| `from` | – | Absender (Name oder `me`) |
| `since` / `until` | – | timeparse (Plan 06; falls 06 noch nicht gemergt: Paket aus 06 vorziehen und im PR vermerken) |
| `limit` | 20 | max 100 |
Annotations: readOnly, idempotent.
Ausgabe (`format.SearchHits`):
```
5 hits for "zahnarzt termin"
m4821 c12 Anna Müller · 12 Nov 14:03 Anna: …morgen um 9 beim «Zahnarzt», der «Termin»…
m3310 c7 Familie · 03 Oct 09:12 Papa: …
→ use get_message_context message=m4821 for surrounding messages
```
Beschreibung des Tools (kurz!): `"Full-text search across shared chats. Returns snippets with message ids."`

### Aufräumen
- `get_messages.query`-Fallback aus Plan 06 entfernen (falls 06 schon gemergt) bzw. sicherstellen, dass er nicht existiert.
- Alte LIKE-Indizes `idx_messages_pushname` bleiben (von anderen Queries genutzt?) – prüfen, ungenutzte per Migration droppen.

## Schritte (TDD)
1. `BuildMatch` table-driven: normale Wörter, Umlaute, `"Phrase"`, `abc*`, `OR`, Sonderzeichen `"`/`*`/`(`/`:`/`-`/`NEAR`, leere Eingabe, SQL-Injection-artige Eingaben (`'); DROP TABLE`).
2. Migration + Trigger-Tests (siehe oben), Backfill-Test, Performance-Test (100k Nachrichten, Suche < 50 ms, als Benchmark `BenchmarkSearch`).
3. `Scoped.Search`: Filter chat/from/since/until, Ranking (exakter Treffer jüngerer Nachricht vor älterem), verborgene Chats nie in Ergebnissen, Umlaut-Toleranz.
4. Handler + Golden File; Leak-Test-Fixture ergänzen.

## Abnahmekriterien
- [ ] „munchen“ findet „München“, „zahnarz*“ findet „Zahnarzttermin“.
- [ ] Keine Nutzereingabe erzeugt einen SQL-/FTS-Fehler (Fuzz-Test `FuzzBuildMatch` 30 s grün).
- [ ] Suche < 50 ms bei 100k Nachrichten (Benchmark im PR).
- [ ] Leak-Test grün.
- [ ] Definition of Done.
