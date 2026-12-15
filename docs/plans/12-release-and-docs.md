# 12 – Release 1.0.0: README, Installer, Client-Setup, CHANGELOG

**Branch:** `plan/12-release` · **Abhängig von:** 01–11 · **Aufwand:** ~1 Tag

## Kontext
Nach Plan 01–11 hat `wamcp`: Paketstruktur, primary/secondary-Instanzen, `doctor`, `chats`-Tabelle mit LID-Normalisierung, Zugriffsregeln (Default „nix außer x“), kompaktes Format, Lese-Tools v2, Volltextsuche, Schreib-Tools mit Pfad-Allowlist und Rate-Limit, Web-UI `wamcp config`, Prompts, CLI. Dieser Plan macht daraus ein veröffentlichungsfähiges Release.

## Aufgaben

### 1. README komplett neu (Englisch)
Struktur:
1. Ein Satz + Hauptmerkmale (Privacy first: per-chat access control · token-efficient · local only).
2. **Quickstart** (3 Schritte): Install → `wamcp pair` → `wamcp config` (Chats freigeben) → Client neu starten.
3. Setup pro Client: Claude Desktop, Claude Code (`claude mcp add whatsapp -- ~/.wamcp/wamcp serve`), andere MCP-Clients. Hinweis: mehrere Clients gleichzeitig sind ok (primary/secondary erklären, 3 Sätze).
4. **Access control**: Modi, Senderechte, `store_hidden`, Audit; Screenshot der UI (`docs/img/config.png`, aus Plan-10-Screenshots).
5. Tools-Tabelle (Name, Zweck, liest/schreibt) + Prompts + Referenzen `c12`/`m4821` erklärt.
6. Token-Effizienz: Vorher/Nachher-Beispiel mit Zahlen aus Plan 05.
7. CLI für Agents (aus Plan 11).
8. Commands-Übersicht (`pair`, `serve`, `config`, `access`, `cli`, `doctor`, `status`, `update`, `uninstall`, `version`).
9. Security model: was lokal bleibt, `send_file`-Allowlist, Rate-Limit, keine neuen Chats, Prompt-Injection-Hinweis („Nachrichten anderer Leute sind fremde Eingaben – Senderechte sparsam vergeben“).
10. Upgrade von whasapo (Migration automatisch; alte Config-Einträge entfernen; `wamcp doctor`).
11. Troubleshooting, Development, Credits (Fork von toloco/whasapo, whatsmeow, mcp-go), License.

### 2. Installer (`install.sh`, `install.ps1`)
- Repo `tsc-org/whatsapp-mcp`, Binary `wamcp`, Verzeichnis `~/.wamcp` (bereits umbenannt – prüfen).
- Nach Install: Pairing anbieten, **dann `wamcp config` öffnen** („Wähle jetzt, welche Chats die KI sehen darf“).
- Claude Desktop: Config-Eintrag `whatsapp` setzen/aktualisieren (bestehende Logik), **alte `whasapo`-Pfade ersetzen**.
- Claude Code: wenn `claude` im PATH, fragen und `claude mcp add --scope user whatsapp -- <bin> serve` ausführen (vorher `claude mcp remove whatsapp` falls vorhanden).
- Checksummen prüfen (Release enthält `*-checksums.txt` – Installer verifiziert SHA-256 vor dem Ausführen). Fehlt heute → ergänzen.
- `shellcheck install.sh` sauber.

### 3. Self-Update
- `cmdUpdate` lädt heute nur das macOS-Asset → für Linux/Windows passendes Asset wählen (`runtime.GOOS/GOARCH`), Archivformat (zip/tar.gz) behandeln, **Checksumme prüfen**. Tests mit `httptest`-Fake-GitHub.
- Windows: laufende `.exe` kann nicht überschrieben werden → `wamcp.exe.old` umbenennen, neue an Stelle schreiben.

### 4. CI / Release
- `release.yml`: `go-version-file: go.mod`; Tests vor Build; Node-Tests + Playwright (Plan 10) als eigener Job (Playwright darf im Release-Job optional sein, im PR-Job Pflicht).
- `govulncheck ./...` als CI-Schritt.
- `Makefile`: `VERSION` aus Git-Tag (`git describe --tags`) statt hartkodiert; Targets `test`, `cover`, `lint` (`go vet` + `staticcheck` falls verfügbar).
- Version `1.0.0` (Breaking Changes gegenüber whasapo 0.7: Default-Zugriff, Tool-Parameter).

### 5. CHANGELOG
`## Unreleased` → `## v1.0.0 – <Datum>`; Abschnitte **Breaking**, **Added**, **Changed**, **Security**, **Fixed**. Breaking-Liste vollständig: Default allowlist, `get_messages.query` entfernt, `download_media`-Parameter, `send_message.message` → `text`, JSON-Ausgabe entfernt (CLI `--json`), Binary/Pfad-Umbenennung.

### 6. Repo-Hygiene
- `.github/ISSUE_TEMPLATE` (Bug: Ausgabe von `wamcp doctor --json` anfordern; Feature).
- `SECURITY.md` (Meldeweg, Scope).
- `docs/PLAN.md` und `docs/plans/` → nach Release in `docs/archive/` verschieben oder Status „erledigt“ vermerken.
- Upstream-Issues toloco/whasapo #27–#30 ggf. mit Hinweis auf den Fork kommentieren (**nur nach Rückfrage beim Nutzer**).

## Abnahmekriterien
- [ ] Frische Installation auf macOS (manuell) und Linux (Docker, im PR dokumentiert): Install → Pair → Config → Claude Desktop/Code sehen Tools.
- [ ] Upgrade von bestehender whasapo-Installation ohne Re-Pairing.
- [ ] `wamcp update` funktioniert auf allen drei Plattformen (Test mit Fake-Server; manuell mind. macOS).
- [ ] Release-Workflow erzeugt Artefakte + Checksummen für macOS universal, Linux amd64/arm64, Windows amd64.
- [ ] Tag `v1.0.0` **nur nach Freigabe durch den Nutzer** pushen.
- [ ] Definition of Done.
