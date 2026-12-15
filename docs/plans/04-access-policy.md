# 04 – Zugriffsregeln pro Chat (Allowlist/Denylist), Senderechte, Audit-Log

**Branch:** `plan/04-access-policy` · **Abhängig von:** 03 · **Parallel mit:** 02 · **Aufwand:** ~2 Tage

## Kontext
Der Nutzer will festlegen, welche WhatsApp-Chats die KI sehen darf. Zwei Modi:
- **„Nix außer x“** (`allowlist`, **Default**): alle Chats verborgen, nur gelistete sichtbar.
- **„Alles außer x“** (`denylist`): alle Chats sichtbar, nur gelistete verborgen.

Senden ist **immer separat pro Chat** freizugeben – auch im Denylist-Modus darf die KI nicht automatisch überall schreiben.
Konfiguriert wird später über die Web-UI (Plan 09/10); dieser Plan liefert Datenmodell, Durchsetzung und eine minimale CLI zum Testen.

Seit Plan 03 gibt es `chats(id, jid, kind, name, …)` mit kanonischen JIDs und `chat_aliases`.

## Sicherheitsziel
**Kein Codepfad, der Daten an das LLM liefert, darf an der Regel vorbeikommen.** Das wird über Typen erzwungen, nicht über Disziplin:
- `internal/mcpserver` bekommt **keinen** Zugriff mehr auf `*store.Store` oder ungefilterte `wa`-Lesemethoden, sondern nur `*store.Scoped` (gefilterte Sicht) und einen `policy`-geprüften WhatsApp-Wrapper.
- Ein „Leak-Test“ ruft jedes registrierte Tool mit allen sinnvollen Parametern auf und prüft, dass Name, JID und Text eines verborgenen Chats nie in der Ausgabe auftauchen.

## Design

### Migration 003
```sql
CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
-- keys: 'access_mode' ('allowlist'|'denylist'), 'store_hidden' ('1'|'0'),
--       'policy_version' (int, wird bei jeder Regeländerung erhöht)
INSERT INTO settings VALUES ('access_mode','allowlist'),('store_hidden','1'),('policy_version','1');

CREATE TABLE chat_rules (
  chat_id      INTEGER PRIMARY KEY REFERENCES chats(id) ON DELETE CASCADE,
  in_allowlist INTEGER NOT NULL DEFAULT 0,
  in_denylist  INTEGER NOT NULL DEFAULT 0,
  can_send     INTEGER NOT NULL DEFAULT 0,
  updated_at   INTEGER NOT NULL
);

CREATE TABLE audit_log (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  ts        INTEGER NOT NULL,
  tool      TEXT NOT NULL,
  chat_id   INTEGER,          -- NULL bei chatübergreifenden Aufrufen
  items     INTEGER NOT NULL DEFAULT 0,  -- Anzahl gelieferter Nachrichten/Chats
  action    TEXT NOT NULL,    -- 'read' | 'send' | 'denied'
  detail    TEXT NOT NULL DEFAULT ''     -- kurz, KEIN Nachrichteninhalt
);
CREATE INDEX idx_audit_ts ON audit_log(ts DESC);
```
Beide Listen werden getrennt gespeichert, damit ein Moduswechsel keine Auswahl zerstört.

### Paket `internal/policy` (rein, ohne DB)
```go
type Mode string // "allowlist" | "denylist"
type Rule struct { InAllow, InDeny, CanSend bool }
type Access struct { Visible, CanSend bool }
func Evaluate(mode Mode, r Rule) Access
// allowlist: Visible = r.InAllow ; denylist: Visible = !r.InDeny ; CanSend = Visible && r.CanSend
```
Table-driven Test über alle 2×8 Kombinationen.

### Durchsetzung im Store
- `store.Policy(ctx) (Snapshot, error)` lädt Modus + Version.
- SQL-Fragment für Sichtbarkeit (eine Stelle im Code!):
  - allowlist: `c.id IN (SELECT chat_id FROM chat_rules WHERE in_allowlist=1)`
  - denylist: `c.id NOT IN (SELECT chat_id FROM chat_rules WHERE in_denylist=1)`
- `type Scoped struct { s *Store; snap Snapshot }` – `store.Scope(ctx) (*Scoped, error)`.
  **Alle** Lesemethoden, die MCP braucht, existieren nur auf `Scoped` und joinen immer gegen `chats c` + Sichtbarkeitsfragment (auch `Messages`, `MediaInfo`, `MessageCount`, `ResolveChat`, `ListChats`, und alles, was Plan 06/07 hinzufügt). Die ungefilterten Varianten auf `*Store` bleiben für `wa` (Schreiben) und UI (Plan 09) – aber `mcpserver` importiert nur Interfaces, die `*Scoped` erfüllt.
- `Scoped.CanSend(ctx, chatID) (bool, error)`.
- **Verborgene Chats sind „nicht existent“**: `ResolveChat` liefert sie nicht, Fehlermeldungen unterscheiden nicht zwischen „verborgen“ und „gibt es nicht“.
- Gruppen-Teilnehmer: Teilnehmerliste einer sichtbaren Gruppe darf Namen enthalten; ein daraus abgeleiteter DM bleibt verborgen, wenn er es ist.

### Hot Reload
`serve` hält keinen Policy-Cache über Aufrufe hinweg, sondern ruft pro Tool-Aufruf `store.Scope` (1 kleine Query, billig). Damit wirken Änderungen aus der UI sofort, ohne Neustart. (Falls Messung > 2 ms: Cache mit `policy_version`-Check.)

### WhatsApp-Wrapper
Netzwerk-Lesezugriffe (`GetGroupInfo`, Kontakte) laufen über `policy`-geprüfte Methoden, die vorher `Scoped.ResolveChat` bzw. Sichtbarkeit prüfen. `send_*` prüft `CanSend`; bei `false` Fehler `"Sending to this chat is not allowed. The user can enable it with 'wamcp config'."` und Audit `denied`.

### `store_hidden`
Wenn `store_hidden = 0`: `wa` speichert Nachrichten verborgener Chats nicht (Chat-Metadaten in `chats` schon, damit die UI sie anzeigen kann). Umschalten auf `0` löscht **nicht** rückwirkend (UI bietet in Plan 10 einen expliziten „Verlauf verborgener Chats löschen“-Knopf; hier `store.PurgeHiddenMessages(ctx) (int, error)` bereitstellen).
Default `1`, weil sonst beim späteren Freigeben eines Chats kein Verlauf da wäre.

### Leerer Zustand
Frische Installation = allowlist ohne Einträge → KI sieht nichts. Jedes Lese-Tool liefert dann statt „nichts gefunden“:
`"No chats are shared with the AI yet. Ask the user to run 'wamcp config' and select chats."`
(Erkennbar: allowlist-Modus und `COUNT(in_allowlist=1) = 0`.)

### Audit
- Jeder Tool-Aufruf schreibt **eine** Zeile (Middleware um alle Handler in `mcpserver/server.go`, nicht in jedem Handler einzeln). Handler geben über einen Rückgabe-Kontext `chat_id` und `items` zurück.
- Kein Nachrichteninhalt im Audit. `detail` z. B. `"limit=30 since=today"`.
- Retention: beim Start Einträge > 90 Tage löschen, max. 50 000 Zeilen.

### Mini-CLI (bis die UI da ist)
```
wamcp access                       # Modus + Liste anzeigen
wamcp access mode allowlist|denylist
wamcp access allow <chat…>         # zur Allowlist
wamcp access deny <chat…>          # zur Denylist
wamcp access unlist <chat…>        # aus beiden Listen
wamcp access send on|off <chat…>
```
`<chat>` per `ResolveChat` (ungefiltert, Mehrdeutigkeit → Fehler). Jede Änderung erhöht `policy_version`.

### Merge (Ergänzung zu Plan 03)
`MergeChats` übernimmt Regeln: Ergebnis = OR der Flags beider Zeilen (konservativ für Sichtbarkeit wäre AND; **Entscheidung: für `in_denylist` OR, für `in_allowlist` und `can_send` AND**, damit ein Merge nie mehr Zugriff gewährt). Test dazu.

## Schritte (TDD)
1. `policy.Evaluate` table-driven.
2. Migration 003 Tests.
3. `Scoped`-Tests: pro Methode ein Test mit 3 Chats (allow, deny, ungelistet) in beiden Modi.
4. **Leak-Test** in `internal/mcpserver`: Testdaten mit eindeutigem Marker (`"SECRET-HIDDEN-42"` als Name, Text, JID-User eines verborgenen Chats). Alle Tools mit Parametervarianten (leer, Name, JID, `c<ID>`, Suche nach Marker) aufrufen; Ausgabe darf Marker nie enthalten. Test muss neue Tools automatisch einbeziehen (Tool-Liste aus Server iterieren; für jedes Tool ist eine Parameter-Fixture Pflicht, sonst Test-Fail „no leak fixture for tool X“).
5. CanSend/denied + Audit-Tests.
6. Hot-Reload-Test: Regel während laufendem Server ändern → nächster Aufruf respektiert sie.
7. `store_hidden`-Test: verborgene Nachricht wird nicht gespeichert, Chat-Metadaten schon.
8. CLI-Tests (Argument-Parsing, Wirkung).
9. Merge-Regel-Test.

## Abnahmekriterien
- [ ] `mcpserver` importiert `*store.Store` nicht (Test via `go list -deps` oder `grep` im CI-Skript).
- [ ] Leak-Test deckt alle Tools ab und ist grün.
- [ ] Frische Installation: KI sieht nichts, bekommt Hinweis auf `wamcp config`.
- [ ] Moduswechsel behält beide Listen.
- [ ] Audit enthält keine Nachrichtentexte.
- [ ] Coverage `internal/policy` 100 %, `internal/store` ≥ 80 %.
- [ ] CHANGELOG: **Breaking** – Standard ist jetzt „nix außer x“; Upgrade-Hinweis mit `wamcp access mode denylist` für das alte Verhalten.
- [ ] Definition of Done.

## Nicht-Ziele
Keine UI (09/10), keine Muster-Regeln („alle Gruppen“) – höchstens als Bulk-Aktion in der UI.
