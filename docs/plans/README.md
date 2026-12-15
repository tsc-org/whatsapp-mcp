# Umsetzungspläne – whatsapp-mcp (`wamcp`)

Jede Datei `NN-*.md` ist ein **in sich geschlossener Arbeitsauftrag** für einen Agent.
Ein Agent bearbeitet genau **einen** Plan, auf einem eigenen Branch, und öffnet am Ende einen PR.
Danach wird der PR von Claude (Opus) reviewt, erst dann wird gemergt.

Gesamtüberblick und Begründungen: [`../PLAN.md`](../PLAN.md).

## Reihenfolge & Abhängigkeiten

```
01 refactor ──┬── 02 reliability
              └── 03 chats-table ── 04 access-policy ── 05 compact-format ──┬── 06 read-tools ──┬── 11 prompts-cli
                                          │                                  ├── 07 search-fts ──┘
                                          │                                  └── 08 write-tools
                          (02 +)          └── 09 ui-backend ── 10 ui-frontend
                                                                                 alle ── 12 release
                                                                                 (optional) 13 daemon
```

| Plan | Titel | Hängt ab von | Parallel möglich mit |
|------|-------|--------------|----------------------|
| [01](01-package-refactor.md) | Code in Pakete aufteilen | – | – |
| [02](02-connection-reliability.md) | Verbindung, Lock, Zweitinstanz, Deps | 01 | 03 |
| [03](03-chats-table-and-annotations.md) | `chats`-Tabelle, JID-Normalisierung, Namensauflösung, Annotations | 01 | 02 |
| [04](04-access-policy.md) | Zugriffsregeln (Allow-/Denylist), Audit-Log | 03 | 02 |
| [05](05-compact-format.md) | Kompaktes Ausgabeformat, Kurz-Referenzen, Budget | 04 | 09 |
| [06](06-read-tools.md) | Lese-Tools v2 (list_chats, get_messages, context, catch_up, get_chat, media) | 05 | 07, 08, 09 |
| [07](07-search-fts.md) | Volltextsuche FTS5 + `search_messages` | 05 | 06, 08, 09 |
| [08](08-write-tools.md) | Schreib-Tools (send_message, send_file, react, mark_read) | 05 | 06, 07, 09 |
| [09](09-ui-backend.md) | `wamcp config`: lokaler Webserver, API, Pairing | 02, 04 | 05–08 |
| [10](10-ui-frontend.md) | Web-Oberfläche | 09 | 05–08 |
| [11](11-prompts-and-cli.md) | MCP-Prompts + Read-only-CLI | 06, 07 | 10 |
| [12](12-release-and-docs.md) | README, Installer, CHANGELOG, Release 1.0.0 | alle außer 13 | – |
| [13](13-daemon-optional.md) | Daemon (optional, nur nach Freigabe) | 12 | – |

**Parallel arbeitende Agents** berühren unterschiedliche Dateien, weil Plan 01 jedes MCP-Tool in eine eigene Datei legt. Konflikte entstehen höchstens in `internal/mcpserver/server.go` (Tool-Registrierung) und `internal/store/migrations.go` (neue Migrationen). Regel: **Migrationen werden nur angehängt; bei Konflikt nach Rebase die eigene Migration mit der nächsten freien Nummer versehen.**

## Briefing-Vorlage für einen Agent

> Du arbeitest im Repo `tsc-org/whatsapp-mcp` (lokal `/Users/louis/Developer/whasapo`).
> Lies zuerst `docs/plans/README.md` (Konventionen) und dann `docs/plans/NN-….md` (dein Auftrag).
> Arbeite ausschließlich den Umfang dieses Plans ab. Erstelle Branch `plan/NN-<slug>` von aktuellem `main`.
> Halte dich an TDD (Test zuerst, rot sehen, dann implementieren).
> Am Ende: alle Prüfbefehle aus „Definition of Done“ grün, PR gegen `main` öffnen, **nicht mergen**.
> Wenn etwas im Plan nicht stimmt oder unklar ist: im PR unter „Abweichungen vom Plan“ dokumentieren, nicht raten.

## Konventionen (gelten für alle Pläne)

### Code
- Go-Version laut `go.mod`. `gofmt`/`goimports` Pflicht.
- Fehler immer mit Kontext wrappen: `fmt.Errorf("load chats: %w", err)`. Keine verschluckten Fehler (`db.Exec` ohne Prüfung ist verboten, außer bewusst idempotente Migration mit Kommentar).
- Funktionen < 50 Zeilen, Dateien < 400 Zeilen (Richtwert), max. 800.
- `context.Context` als erster Parameter in allem, was I/O macht.
- Interfaces werden **beim Verwender** definiert (klein, 1–4 Methoden).
- Keine globalen Variablen außer `version`. Abhängigkeiten per Konstruktor injizieren.
- Logging: nur nach `stderr` (stdout gehört dem MCP-Protokoll!). Präfix `wamcp:`.
- Ausgaben an das LLM (Tool-Antworten) sind **Englisch**. UI-Texte Deutsch/Englisch (siehe Plan 10).

### Tests
- `go test -race ./...` muss grün sein.
- Table-driven Tests. Testnamen beschreiben Verhalten (`TestListChats_HidesChatsOutsideAllowlist`).
- SQLite-Tests gegen echte Datei in `t.TempDir()` (nicht `:memory:`, weil mehrere Verbindungen WAL nutzen).
- Netzwerk/whatsmeow wird über Interfaces gefaked, nie echt angesprochen.
- Golden Files für Textausgaben unter `testdata/*.golden`, Update per `go test ./... -update`.
- Coverage-Ziel: ≥ 80 % für `internal/store`, `internal/policy`, `internal/format`, `internal/mcpserver`, `internal/ui`. `internal/wa` ≥ 60 % (reine Logik testen, Netzwerkteile ausgenommen).

### Datenbank
- Eine SQLite-Datei `session.db` (whatsmeow-Tabellen + unsere Tabellen). Unsere Tabellen gehören ausschließlich `internal/store`.
- Schema-Änderungen nur über nummerierte Migrationen in `internal/store/migrations.go` (eingeführt in Plan 01). Nie bestehende Migrationen ändern.
- WAL-Modus + `busy_timeout(5000)` beibehalten.

### Git & PR
- Branch: `plan/NN-<slug>`, z. B. `plan/04-access-policy`.
- Commits: Conventional Commits (`feat:`, `fix:`, `refactor:`, `test:`, `docs:`, `chore:`).
- PR-Titel: `NN: <Titel des Plans>`. PR-Body: Zusammenfassung, Abweichungen vom Plan, Testplan (Checkliste), Coverage-Ausgabe.
- CHANGELOG: Eintrag unter `## Unreleased`.
- **Nicht mergen.** Review erfolgt durch Claude, Merge erst danach.

### Definition of Done (jeder Plan)
```bash
gofmt -l . | (! grep .)          # keine unformatierten Dateien
go vet ./...
go test -race -count=1 ./...
go test -cover ./internal/...    # Ziele siehe oben
make build && ./bin/wamcp help
```
Plus die plan-spezifischen Abnahmekriterien.
