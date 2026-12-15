# 01 – Code in Pakete aufteilen (reines Refactoring)

**Branch:** `plan/01-package-refactor` · **Abhängig von:** – · **Aufwand:** ~1 Tag

## Kontext
`wamcp` ist ein MCP-Server in Go (whatsmeow für WhatsApp, mcp-go für MCP, modernc SQLite). Aktuell steckt fast alles in zwei Dateien:
- `cmd/wamcp/main.go` (~750 Zeilen): Subcommands `pair`, `serve`, `status`, `update`, `uninstall`, `version`, alle 7 MCP-Tool-Definitionen und Handler, Pfad-Helfer.
- `whatsapp/client.go` (~920 Zeilen): whatsmeow-Wrapper, Event-Handling, SQLite-Schema und -Queries, Medien-Download/-Upload, Namensauflösung.
- `cmd/wamcp/migrate.go`: Migration von `~/.whasapo` → `~/.wamcp` (bleibt).

Alle Folgepläne bauen auf der Paketstruktur aus diesem Plan auf. **Ziel ist ausschließlich Umstrukturierung ohne Verhaltensänderung** – gleiche Tools, gleiche Parameter, gleiche Ausgaben.

## Ziel-Struktur

```
cmd/wamcp/
  main.go            # nur Dispatch + printUsage
  pair.go            # cmdPair
  serve.go           # cmdServe: baut Store, wa.Client, mcpserver zusammen
  status.go          # cmdStatus
  update.go          # cmdUpdate, checkForUpdate, semverGreater
  uninstall.go       # cmdUninstall
  paths.go           # getDBPath, dataDir, platformDataDir, claudeConfigPath
  migrate.go         # unverändert
internal/store/
  store.go           # Store-Typ, Open, Close
  migrations.go      # nummerierte Migrationen über PRAGMA user_version
  messages.go        # Message-Typ, SaveMessage, Messages(query), MediaInfo, MessageCount
  chats.go           # LatestPerChat, FindChatByPushName
internal/wa/
  client.go          # Client, NewClient, Connect, Disconnect, Status (ready/loggedOut/…)
  events.go          # eventHandler
  history.go         # handleHistorySync
  extract.go         # extractTextAndMedia, messageToStored
  media.go           # DownloadMedia, SendFile, extensionFromMime
  send.go            # SendText
  names.go           # Namens-Cache, resolveNameCached, contactName, SearchContacts, GetChatDetail
internal/mcpserver/
  server.go          # New(deps) *server.MCPServer – registriert alle Tools
  deps.go            # Interfaces, die die Handler brauchen
  result.go          # Helfer: textResult, errorResult, connection guard
  tool_send_message.go
  tool_list_chats.go
  tool_get_messages.go
  tool_search_contacts.go
  tool_get_chat.go
  tool_download_media.go
  tool_send_file.go
```

Das alte Paket `whatsapp/` wird vollständig nach `internal/wa` + `internal/store` verschoben und gelöscht. Tests wandern mit.

## Design-Details

### `internal/store`
```go
type Store struct { db *sql.DB }

// Open öffnet (oder erstellt) die Datei mit DSN
// file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)
// und führt Migrationen aus.
func Open(ctx context.Context, path string) (*Store, error)
func (s *Store) Close() error

type Message struct {
    ID, Chat, Sender, PushName, Text string
    Timestamp time.Time
    IsFromMe, IsGroup bool
    MediaType string
    MediaProto []byte // nicht in JSON
}
```
JSON-Tags von `Message` müssen identisch zu heute bleiben (`id`, `chat`, `sender`, `push_name`, `text`, `timestamp`, `is_from_me`, `is_group`, `media_type,omitempty`), damit die Tool-Ausgabe sich nicht ändert. `MediaProto` mit `json:"-"`.

Methoden (Namen verbindlich, damit Folgepläne passen):
- `SaveMessage(ctx, Message) error` – heutiges Upsert aus `storeMessage`.
- `Messages(ctx, MessageQuery) ([]Message, error)` mit `type MessageQuery struct { Chat, Text string; Limit int }` – heutige 4 Varianten aus `GetMessages`, Ergebnis chronologisch aufsteigend.
- `MediaInfo(ctx, chat, id string) (mediaType string, protoBytes []byte, err error)`.
- `MessageCount(ctx, chat string) (int, error)`.
- `LatestPerChat(ctx) ([]ChatSummary, error)` – heutige Query aus `GetChats` (ohne Namen, ohne Gruppen-Ergänzung).
- `FindChatByPushName(ctx, name string) (string, error)` – heutiger Fallback aus `resolveChatFilter`.

**Migrationen** (`migrations.go`):
```go
var migrations = []func(ctx context.Context, tx *sql.Tx) error{
    migrate001Messages, // heutiges initMessageTable inkl. ALTER-Fallbacks + Indizes
}
```
`PRAGMA user_version` hält die zuletzt angewandte Nummer. Jede Migration läuft in einer Transaktion. Migration 001 muss auf (a) leerer DB und (b) bestehender DB mit alter `messages`-Tabelle (mit/ohne Spalten `media_type`, `media_proto`) funktionieren. Die `ALTER TABLE … ADD COLUMN` dürfen nur ausgeführt werden, wenn die Spalte fehlt (per `PRAGMA table_info` prüfen) – keine ignorierten Fehler mehr.

### `internal/wa`
```go
type MessageSink interface {
    SaveMessage(ctx context.Context, m store.Message) error
}
func NewClient(ctx context.Context, dbPath string, sink MessageSink) (*Client, error)
```
- Zustand (ready, loggedOut, disconnectAt, firstConn) unverändert übernehmen.
- `ConnectionError() string` bleibt.
- `GetChats` heißt künftig `Chats(ctx)` und kombiniert `store.LatestPerChat` + Namen + `GetJoinedGroups` wie heute. Dafür bekommt der Client zusätzlich eine kleine Reader-Schnittstelle oder die Kombination wandert in `mcpserver` – **Entscheidung: Kombination in `mcpserver/tool_list_chats.go`**, `wa` liefert nur `JoinedGroups(ctx)` und `ResolveName(ctx, jid)`.
- `GetMessages` inkl. Namensauflösung des Chat-Filters: Namensauflösung in `wa.ResolveChat(ctx, nameOrJID) (jid string, ok bool)` (heutige Logik, Verbesserung kommt in Plan 03), Query in `store.Messages`.

### `internal/mcpserver`
```go
type Deps struct {
    Store  MessageReader   // Interface, von *store.Store erfüllt
    WA     WhatsApp        // Interface, von *wa.Client erfüllt
}
func New(version string, d Deps) *server.MCPServer
```
Interfaces in `deps.go` beim Verwender definieren, nur die Methoden, die Handler wirklich nutzen. Das ermöglicht Handler-Tests mit Fakes.

Jede `tool_*.go` enthält: `func xyzTool() mcp.Tool` (Definition) und `func (h *handlers) xyz(ctx, req) (*mcp.CallToolResult, error)`. `server.go` registriert nur.

Tool-Namen, Beschreibungen und Parameter **1:1** übernehmen.

### `cmd/wamcp`
Keine Logik-Änderung. `cmdServe` verdrahtet: `store.Open` → `wa.NewClient(…, sink=store)` → `mcpserver.New` → `server.ServeStdio`.
`cmdPair` darf weiterhin direkt whatsmeow nutzen (wird in Plan 09 erweitert); doppelten Code (sqlstore öffnen) wenn möglich über `wa` teilen.

## Schritte
1. Branch anlegen. `go test -race ./...` grün als Ausgangspunkt.
2. **Charakterisierungstests zuerst** (rot nicht nötig, sie sollen den Ist-Zustand festnageln):
   - Für jeden der 7 Tool-Handler ein Test, der mit Fakes die heutige Textausgabe prüft (Golden File). Dazu vorübergehend im alten Code testbar machen *oder* direkt nach dem Umzug schreiben und gegen die alte Ausgabe (manuell erzeugt) vergleichen.
   - Migrationstest: alte DB (nur `messages` ohne `media_*`-Spalten) → `store.Open` → Spalten vorhanden, Daten erhalten, `user_version == 1`. Zweites `Open` ist No-op.
3. `internal/store` anlegen, Queries verschieben, bestehende Store-Tests aus `whatsapp/client_test.go` mitnehmen.
4. `internal/wa` anlegen, restlichen Client-Code verschieben, Tests (`extractTextAndMedia`, `contactName`, `truncate`, `extensionFromMime`, `DownloadMedia`-Fehlerfälle) mitnehmen.
5. `internal/mcpserver` mit Handlern + Fakes-Tests.
6. `cmd/wamcp` aufteilen.
7. `whatsapp/` löschen. `grep -rn '"github.com/tsc-org/whatsapp-mcp/whatsapp"'` muss leer sein.
8. CI-Workflow `.github/workflows/test.yml`: `go-version-file: go.mod` statt fest `1.23`.

## Tests (Mindestumfang)
- `internal/store`: Migration leer/alt/idempotent; SaveMessage-Upsert (Text-Update, `media_proto` bleibt bei NULL-Update erhalten); Messages mit Chat/Text/Limit/Kombination; Reihenfolge aufsteigend; MediaInfo not found; LatestPerChat.
- `internal/mcpserver`: jeder Handler mit Fake – Erfolgsfall, fehlende Pflichtparameter, Verbindungsfehler (`ConnectionError` ≠ "") → `IsError`.
- `internal/wa`: bestehende Tests.

## Abnahmekriterien
- [ ] Keine Verhaltensänderung: Tool-Liste (`tools/list`) identisch zu vorher (Test: Namen + Parameter der registrierten Tools vergleichen).
- [ ] Bestehende DB eines Nutzers wird ohne Datenverlust migriert.
- [ ] Coverage: `internal/store` ≥ 80 %, `internal/mcpserver` ≥ 80 %.
- [ ] Keine Datei > 400 Zeilen.
- [ ] Definition of Done aus README.

## Nicht-Ziele
Keine neuen Features, keine Formatänderungen, keine neuen Tools, kein Lock (Plan 02).
