# 11 – MCP-Prompts + Read-only-CLI

**Branch:** `plan/11-prompts-cli` · **Abhängig von:** 06, 07 · **Parallel mit:** 10 · **Aufwand:** ~1 Tag

## Kontext
- Upstream-Issue toloco/whasapo#30: MCP-Prompts (Vorlagen, die der Nutzer im Client auswählt, z. B. `/catch_up` in Claude Desktop).
- Upstream-PR toloco/whasapo#32: read-only CLI für Agents, die lieber Shell-Befehle nutzen. Für Claude Code ist das oft **günstiger als MCP**: Tool-Definitionen kosten nichts im System-Prompt, wenn das Tool nicht installiert ist, und Ausgaben lassen sich mit `head`/`grep` weiterverarbeiten.
- Der Upstream-PR öffnet dafür einen kompletten whatsmeow-Client → das darf hier **nicht** passieren (würde mit dem primary-Lock aus Plan 02 kollidieren und ist unnötig). Die CLI arbeitet **nur mit der DB**.

Stand: kompaktes Format (05), Lese-Tools v2 inkl. `catch_up` (06), `search_messages` (07), Zugriffsregeln über `*store.Scoped` (04).

## Teil A – MCP-Prompts
Registrierung mit `s.AddPrompt(mcp.NewPrompt(...), handler)` (mcp-go v0.32 vorhanden). Prompts liefern **fertige Nachrichten mit eingebetteten Daten** (nicht nur eine Anweisung), damit das Modell keine weiteren Tool-Aufrufe für den Standardfall braucht.

| Prompt | Argumente | Inhalt |
|--------|-----------|--------|
| `catch_up` | `chat` (optional) | Ergebnis von `catch_up` (ohne Cursor-Update! `mark=false`, Prompt-Abruf darf keinen Zustand ändern) + Anweisung: „Fasse pro Chat zusammen: Wichtiges, offene Fragen an mich, Termine. Kurz.“ |
| `daily_digest` | `date` (optional, Default heute, timeparse) | Nachrichten aller sichtbaren Chats des Tages (Budget!) + Anweisung für Digest mit Abschnitten „Braucht Antwort“, „Termine & Fristen“, „Sonstiges“. |
| `draft_reply` | `chat` (Pflicht), `intent` (optional) | Letzte 30 Nachrichten des Chats + Anweisung, einen Antwortentwurf im Ton des Nutzers zu schreiben (Stil aus `me`-Nachrichten ableiten) **und nicht zu senden**, sondern zur Bestätigung vorzulegen. |

- Anweisungstexte in Englisch, mit Hinweis „Answer in the language of the conversation.“
- Prompt-Abrufe laufen durch Audit (Tool-Name `prompt:<name>`).
- Leere Daten → Prompt-Text sagt das ehrlich („No new messages since …“).

## Teil B – CLI `wamcp cli`
```
wamcp cli chats    [--query Q] [--kind group|dm] [--since S] [--limit N] [--json]
wamcp cli messages --chat C [--since S] [--until S] [--before mN] [--limit N] [--json]
wamcp cli search   <query…> [--chat C] [--since S] [--limit N] [--json]
wamcp cli context  <mN> [--before N] [--after N] [--json]
wamcp cli catch-up [--chat C] [--mark] [--json]      # Default: --mark aus (CLI ändert keinen Zustand ohne Absicht)
wamcp cli doctor   [--json]                          # = wamcp doctor (Plan 02)
```
- Öffnet nur `store.Open` (DB, read-mostly) – **kein** whatsmeow-Client, keine Netzwerkverbindung, kein Lock.
- Gleiche Policy wie MCP: alles über `store.Scope` (verborgene Chats unsichtbar). Audit mit Tool-Name `cli:<cmd>`.
- Textausgabe = exakt das MCP-Format (`internal/format`), also identisch zu dem, was das LLM über MCP sieht.
- `--json`: stabile, dokumentierte Struktur (kurze Feldnamen: `ref`, `chat`, `ts` als Unix-Sekunden, `from`, `text`, `media`), eine JSON-Zeile pro Datensatz (**JSON Lines**) – leicht mit `jq` zu verarbeiten und streambar.
- Flag-Parsing mit Standardbibliothek `flag` (`flag.NewFlagSet` pro Subcommand), nicht handgerollt. Flags dürfen vor und nach Positionsargumenten stehen (Argumente vorab sortieren oder `--`-Konvention dokumentieren).
- Exit-Codes: 0 ok, 1 Nutzungsfehler, 2 nichts gefunden (nur bei `search`, für Skripte), 3 DB-Fehler.
- Logik **nicht duplizieren**: MCP-Handler und CLI rufen dieselben Funktionen (z. B. `internal/query` oder Methoden in `mcpserver`, die eine `Request`-Struct bekommen und `(text, data, err)` liefern). Der Agent entscheidet die Aufteilung, aber CLI und MCP dürfen nicht auseinanderlaufen – Test, der für dieselbe Eingabe MCP-Text == CLI-Text prüft.

### Doku
README-Abschnitt „CLI für Agents“ mit Beispiel für Claude Code (`CLAUDE.md`-Snippet):
```
WhatsApp: use `wamcp cli` (read-only). Start with `wamcp cli catch-up`, search with `wamcp cli search`.
```

## Schritte (TDD)
1. Prompt-Handler-Tests mit Fixture-DB: Inhalt enthält Daten + Anweisung, `catch_up`-Prompt ändert keinen Cursor, verborgene Chats fehlen, leere Daten.
2. CLI-Parsing-Tests (table-driven): alle Subcommands, Flags vor/nach Argumenten, fehlende Pflichtargumente, ungültige Zeit, Limit-Clamping.
3. Paritätstest MCP ↔ CLI (Textausgabe identisch).
4. JSON-Lines-Golden-Files.
5. Test: CLI öffnet keinen whatsmeow-Client (z. B. Build-Tag/Interface-Injection – im CLI-Pfad wird `wa` nicht importiert; `go list -deps` Prüfung im Test oder Architekturtest).
6. Leak-Test um Prompts erweitern.

## Abnahmekriterien
- [ ] Drei Prompts in Claude Desktop sichtbar (manueller Test, Screenshot im PR).
- [ ] `wamcp cli` läuft parallel zu `wamcp serve` ohne Verbindungskonflikt.
- [ ] MCP- und CLI-Ausgabe identisch.
- [ ] Coverage ≥ 80 % in betroffenen Paketen.
- [ ] Definition of Done.
