# 05 – Kompaktes Ausgabeformat, stabile Kurz-Referenzen, Output-Budget

**Branch:** `plan/05-compact-format` · **Abhängig von:** 04 · **Parallel mit:** 09 · **Aufwand:** ~1,5 Tage

## Kontext
Alle Tool-Antworten sind heute `json.MarshalIndent` von Structs. Eine Nachricht kostet so ~75 Tokens, davon ist der Großteil Rauschen (Einrückung, Feldnamen, wiederholte Chat-JID, `is_group` pro Nachricht, RFC3339-Zeitstempel mit Zeitzone, lange Sender-JIDs). Ziel ist **~70–80 % weniger Tokens** bei gleicher Information. Plan 06–08 bauen alle Ausgaben auf diesem Paket auf.

Seit Plan 03 hat jeder Chat `chats.id` (→ `c12`). Nachrichten brauchen ebenfalls eine kurze, stabile Referenz.

## Design

### Nachrichten-Referenz (Migration 004)
- Spalte `messages.ref INTEGER` + `UNIQUE INDEX idx_messages_ref`.
- Backfill: `UPDATE messages SET ref = rowid` (einmalig, vor Index-Anlage; Reihenfolge nach `timestamp` ist nicht nötig).
- Neue Zeilen: Trigger
  ```sql
  CREATE TRIGGER messages_ref AFTER INSERT ON messages WHEN NEW.ref IS NULL
  BEGIN UPDATE messages SET ref = (SELECT COALESCE(MAX(ref),0)+1 FROM messages) WHERE rowid = NEW.rowid; END;
  ```
  (Nicht `rowid` verwenden: `VACUUM` kann rowids neu nummerieren. Der Trigger läuft unter dem SQLite-Schreiblock, also ohne Race.)
- Anzeige: `m<ref>`, z. B. `m4821`. Chats: `c<id>`.
- `store`: `MessageByRef(ctx, ref int64)` auf `Scoped` (gefiltert!). `ResolveChat` kann `c12` bereits (Plan 03).
- Alle Tools, die heute `message_id` + `chat` verlangen (`download_media`), akzeptieren künftig zusätzlich `message: "m4821"` (Plan 06 stellt Parameter um).

### Paket `internal/format`
Reine Funktionen, keine DB, keine Netzwerk-Abhängigkeit. Eingabe sind Store-Typen + `Options`.

```go
type Options struct {
    Loc      *time.Location // Default time.Local
    Now      time.Time      // für "today"/"yesterday", injizierbar
    MaxChars int            // Budget, Default 24000 (~6k Tokens)
    TextMax  int            // max. Zeichen pro Nachricht, Default 500
}
func Messages(groups []ChatMessages, o Options) (out string, truncated bool)
func ChatList(chats []ChatRow, o Options) (string, bool)
func ChatDetail(d Detail, o Options) string
func Contacts(cs []ContactRow, o Options) string
func SearchHits(hits []Hit, o Options) (string, bool)   // Plan 07 nutzt
```

#### Nachrichten
```
# c7 Familie (group) · 3 msgs · Mon 15 Dec
14:03 m4821 Anna: Bin in 10 min da
14:05 m4822 me: ok 👍
14:07 m4823 Papa: [image] Stau auf der A9
--- Tue 16 Dec
08:12 m4830 Anna ↩m4823: Alles gut?
```
Regeln:
- Kopfzeile pro Chat: `# c<id> <Name> (group|dm) · <n> msgs · <Datum erste Nachricht>`.
- Tageswechsel innerhalb eines Chats: `--- <Datum>`.
- Datum: `Mon 15 Dec`; Jahr nur, wenn ≠ aktuelles Jahr (`Mon 15 Dec 2025`). Uhrzeit `HH:MM` 24h in `Loc`.
- Sender: `me` für eigene; in DMs der Kontaktname (kurz: erster Vorname reicht nicht – vollen Anzeigenamen nehmen); in Gruppen Push-/Kontaktname, Fallback `+49…1234` (letzte 4 Ziffern + Länderpräfix, nie komplette Nummer – Datensparsamkeit).
- Antworten/Zitate: `↩m<ref>` wenn bekannt (Spalte kommt in Plan 08; Format hier schon vorsehen, Feld optional).
- Medien: `[image]`, `[video]`, `[audio 0:42]` (Dauer falls bekannt), `[document report.pdf]`, `[sticker]`, `[location Name]`. Bestehende Texte aus `extractTextAndMedia` sind schon so; nicht doppelt präfixen.
- Zeilenumbrüche in Nachrichten → ` ⏎ ` (ein Zeichen + Leerzeichen), damit 1 Nachricht = 1 Zeile.
- Text > `TextMax` Zeichen: rune-sicher kürzen + ` …[+1.2k chars]`. Der Rest ist via `get_message_context` mit `full: true` abrufbar (Plan 06).
- Keine leeren Felder, keine JIDs außer in `get_chat`.

#### Chatliste
```
c7  Familie            group·12  2 unread  14:07 Papa: [image] Stau auf der A9
c12 Anna Müller        dm                  Mon   Anna: Bis morgen!
c40 Projekt Neubau     group·34            12 Nov me: Danke euch
```
- Spalten mit Leerzeichen ausrichten (nur innerhalb einer Antwort, max. Namensbreite 24, längere kürzen mit `…`).
- Zeitangabe relativ zu `Now`: heute → `HH:MM`, diese Woche → Wochentag, sonst `DD Mon`, anderes Jahr → `DD Mon YYYY`.
- Vorschau max. 60 Zeichen.

#### Budget
- Hartes Zeichenbudget `MaxChars`. Werden Zeilen abgeschnitten, endet die Ausgabe mit einer Zeile, die dem LLM sagt, wie es weitergeht, z. B.
  `… truncated (budget). Continue with get_messages chat=c7 before=m4790`.
  Der konkrete Fortsetzungshinweis kommt vom aufrufenden Tool (Callback/Parameter `ContinueHint func(lastShown) string`).
- Bei Nachrichten wird **von alt nach neu** ausgegeben, aber beim Kürzen bleiben die **neuesten** erhalten (ältere fallen weg, Hinweis steht oben: `… 120 older messages omitted, use before=m4700`).
- Budget per Env `WAMCP_MAX_CHARS` überschreibbar (Grenzen 2000–200000).

### Tool-Beschreibungen kürzen
Jedes Tool kostet in jeder Konversation Tokens im System-Prompt. Regeln für alle bestehenden + künftigen Tools:
- Beschreibung: 1 Satz, ≤ 120 Zeichen. Parameter-Beschreibung ≤ 80 Zeichen, keine Beispiel-JIDs.
- Hinweis auf Referenzen einmal zentral in der Server-Instruktion (`server.WithInstructions`, falls in mcp-go v0.32 vorhanden; sonst in `list_chats`-Beschreibung):
  `"Chats are referenced as c<id>, messages as m<id>. Names also work if unique."`
- Test: misst Gesamtgröße von `tools/list` (JSON) und schlägt fehl, wenn > 3500 Zeichen (Wert nach Plan 08 ggf. anpassen, aber bewusst).

### Umstellung bestehender Tools
In diesem Plan werden die **bestehenden** Tools auf `format` umgestellt (Parameter bleiben vorerst gleich, außer `download_media` bekommt optional `message`):
`list_chats`, `get_messages`, `search_contacts`, `get_chat`, Bestätigungen von `send_*` (`"sent m4900 to c12 Anna Müller"`).
JSON-Ausgabe für MCP entfällt komplett (für Skripte gibt es die CLI in Plan 11 mit `--json`).

## Schritte (TDD)
1. Migration 004 + Trigger: Tests für Backfill, neue Inserts bekommen fortlaufende `ref`, Upsert ändert `ref` nicht, `VACUUM` ändert `ref` nicht.
2. Golden-File-Tests für `format`: je ein Fall für DM, Gruppe, Tageswechsel, Jahreswechsel, Medien, Mehrzeiler, Überlänge, Emoji/Umlaute, Budget-Abschnitt (ältere fallen weg), leere Eingabe, Chatliste mit Ausrichtung und langen Namen.
3. Token-Vergleichstest: dieselben 50 Testnachrichten einmal als altes JSON (`MarshalIndent`) und neu formatiert; neue Länge ≤ 30 % der alten (Zeichen als Proxy). Ergebnis im PR angeben.
4. `tools/list`-Größentest.
5. Handler umstellen, bestehende Handler-Tests auf Golden Files umstellen; Leak-Test (Plan 04) muss weiter grün sein.

## Abnahmekriterien
- [ ] Neue Ausgabe ≤ 30 % der Zeichen der alten JSON-Ausgabe (Testnachweis).
- [ ] `m<ref>` stabil über Neustarts und `VACUUM`.
- [ ] Budget greift, Fortsetzungshinweis vorhanden.
- [ ] Keine vollständigen Telefonnummern in Ausgaben außer `get_chat`.
- [ ] Coverage `internal/format` ≥ 90 %.
- [ ] Definition of Done.

## Nicht-Ziele
Keine neuen Tools/Parameter außer `download_media.message` (Plan 06–08).
