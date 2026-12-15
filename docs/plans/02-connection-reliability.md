# 02 – Verbindungs-Zuverlässigkeit, Instanz-Lock, Zweitinstanz-Modus, Dependencies

**Branch:** `plan/02-connection-reliability` · **Abhängig von:** 01 · **Parallel mit:** 03 · **Aufwand:** ~1 Tag

## Kontext
`wamcp serve` wird von MCP-Clients (Claude Desktop, Claude Code, …) als stdio-Prozess gestartet. Probleme heute:
1. **Zwei Clients gleichzeitig** (Desktop + Code) starten zwei `serve`-Prozesse mit derselben WhatsApp-Session. WhatsApp erlaubt pro Gerät nur einen Stream → `events.StreamReplaced` → der verdrängte Prozess bleibt dauerhaft „nicht bereit“.
2. Nach `StreamReplaced` gibt es keinen Reconnect (whatsmeow verbindet bei `StreamReplaced` absichtlich nicht automatisch neu).
3. Upstream-PR toloco/whasapo#31 löst das mit einem `O_EXCL`-Lockfile + Reconnect-Schleife. Schwächen: Lockfile bleibt nach Crash liegen (stale), zweiter Prozess beendet sich hart (Claude Code hätte dann gar kein WhatsApp), Reconnect nach `StreamReplaced` kann mit einem fremden Prozess Ping-Pong spielen.
4. Nach der Fork-Migration kann ein **altes `whasapo`** (gleiche Gerätesession, kopiert) noch in einer Client-Config stehen → garantiertes Ping-Pong.

## Ziel
- Genau **ein** Prozess hält die WhatsApp-Verbindung („primary“).
- Weitere `serve`-Prozesse laufen als **„secondary“**: sie bedienen alle Lese-Tools aus der SQLite-DB (die der primary aktuell hält) und lehnen Schreib-Tools mit klarer Meldung ab. Wird der primary beendet, übernimmt ein secondary automatisch.
- Robuster Reconnect mit Ping-Pong-Schutz.
- Dependencies aktualisiert.

## Design

### Lock
- Paket `internal/instance` mit `github.com/gofrs/flock` (OS-Lock, wird bei Prozessende automatisch frei, auch bei Crash; Windows-kompatibel).
- Lockdatei: `<dataDir>/wa.lock`. Inhalt nach Erwerb: `pid\nstarted_at\nversion\n` (nur Info, nicht zur Entscheidung).
- API:
  ```go
  type Lock struct{ … }
  func TryAcquire(path string) (*Lock, bool, error) // nicht blockierend
  func (l *Lock) Release() error
  func Holder(path string) (Info, error)              // liest Infodatei, für Status/UI
  ```
- Wer die WhatsApp-Verbindung öffnet, **muss** den Lock halten: `serve` (primary), `pair`, `status` (nur wenn frei – sonst Status aus Infodatei + DB anzeigen, ohne zu verbinden), später die UI beim Pairing (Plan 09).

### Primary/Secondary in `serve`
```
serve start
  ├─ TryAcquire ok  → primary: wa.Connect, MCP mit allen Tools
  └─ TryAcquire nok → secondary: kein wa.Connect, MCP mit allen Tools,
                       Schreib-Tools + download_media antworten:
                       "Another wamcp instance holds the WhatsApp connection (pid N).
                        Reading works; sending is only possible from that instance."
                       Hintergrund-Goroutine versucht alle 5 s TryAcquire;
                       bei Erfolg: wa.Connect und Umschalten auf primary (atomar).
```
- Umsetzung: `mcpserver.Deps.WA` bekommt einen Wrapper `wa.Switchable`, der intern entweder einen verbundenen Client oder einen `offline`-Stub hält. Handler fragen nur `ConnectionError()`; der Stub liefert die Secondary-Meldung.
- Lese-Pfade dürfen **nicht** von `wa` abhängen, wenn Daten in der DB liegen. Wo heute `wa` für Lesen gebraucht wird (Namen, `GetJoinedGroups`, `GetGroupInfo`), muss im Secondary ein DB-Fallback greifen (Namen aus whatsmeow-Contacts-Tabelle über `Container`, Gruppen aus DB). Ab Plan 03 kommen Namen aus der `chats`-Tabelle; hier reicht: Namen über whatsmeow-Store (Lesen aus DB geht ohne Verbindung), Gruppen ohne Nachrichten dürfen im Secondary fehlen.

### Reconnect / Ping-Pong-Schutz
- `Disconnected`: whatsmeow-AutoReconnect reicht; nur Zustand pflegen (wie heute).
- `StreamReplaced`: Ringpuffer der letzten Replaced-Zeitpunkte.
  - < 3 Ereignisse in 10 min → nach Backoff (5 s, 15 s, 45 s) `WM.Connect()` erneut.
  - ≥ 3 in 10 min → **aufgeben**, Zustand `replaced`. `ConnectionError()` = `"Another app is using this WhatsApp session (possibly an old whasapo install). Remove it from your MCP config, then restart."`
- Reconnect-Goroutine nur einmal gleichzeitig (Mutex/atomic), beendet bei `Disconnect()` (context cancel). Kein `time.Sleep` ohne ctx.
- Zustandsautomat explizit machen: `type State int` (`Connecting`, `Ready`, `Reconnecting`, `Replaced`, `LoggedOut`, `Offline`) statt mehrerer Bools; `ConnectionError()` leitet Meldungen daraus ab. Clock injizierbar für Tests.

### Erkennung alter Installationen
- Neuer Befehl `wamcp doctor` (auch Basis für UI-Statusseite):
  - Lock-Status (primary pid?), DB-Pfad, Größe, Anzahl Nachrichten.
  - Durchsucht bekannte MCP-Configs (Claude Desktop `claude_desktop_config.json`, Claude Code `~/.claude.json` und `~/.claude/settings.json`) nach Einträgen mit `whasapo` im `command` → Warnung mit Datei + Schlüssel.
  - Prüft, ob `~/.whasapo/whasapo` existiert → Hinweis `rm -rf ~/.whasapo` nach erfolgreicher Migration.
  - Exit-Code 0 = ok, 1 = Warnungen.

### Dependencies
- `golang.org/x/net` auf aktuelle Version (ersetzt Dependabot-PR upstream #33), `go mod tidy`.
- whatsmeow auf aktuellen Stand (`go get go.mau.fi/whatsmeow@latest`) – Changelog der Commits grob auf Breaking Changes prüfen, Tests grün.
- mcp-go: aktuell v0.32.0, neueste ist v1.x. **Optional**: Upgrade versuchen; wenn die Anpassungen > ~100 Zeilen sind, verwerfen und im PR unter „Abweichungen“ vermerken. Keine halben Upgrades.

## Schritte (TDD)
1. Tests für `internal/instance`: zweiter `TryAcquire` auf gleicher Datei im selben Prozess über zweites `flock`-Objekt → `false`; nach `Release` → `true`; `Holder` liest Info.
2. Tests Zustandsautomat mit Fake-Clock: Replaced 1×/2× → Reconnect geplant; 3× in 10 min → `Replaced`, keine weiteren Versuche; 3× verteilt über 30 min → weiter Reconnect; `LoggedOut` beendet alles.
3. Tests `ConnectionError()` für jeden Zustand (table-driven).
4. Tests Secondary: `serve`-Verdrahtung mit Fake-Lock „belegt“ → Schreib-Tool liefert Secondary-Fehler, Lese-Tool liefert DB-Daten; Fake-Lock wird frei → Umschalten (über injizierbare Connect-Funktion).
5. Tests `doctor`: Temp-Home mit Config-Dateien, die `whasapo` enthalten → Warnung; ohne → ok. Config-Pfade injizierbar.
6. Implementieren, Deps aktualisieren, `go mod tidy`.

## Abnahmekriterien
- [ ] Zwei `wamcp serve` parallel gestartet (manueller Test, im PR beschreiben): erster primary, zweiter secondary; Lesen in beiden möglich; nach Beenden des ersten wird der zweite innerhalb ~5 s primary.
- [ ] Kill -9 des primary hinterlässt keinen blockierenden Lock.
- [ ] Kein Reconnect-Ping-Pong: Replaced-Grenze greift.
- [ ] `wamcp doctor` findet alte whasapo-Einträge.
- [ ] Coverage `internal/instance` ≥ 80 %, Zustandsautomat ≥ 90 %.
- [ ] Definition of Done.

## Nicht-Ziele
Kein Daemon/Proxy (Plan 13). Keine Weiterleitung von Sendebefehlen vom secondary an den primary.
