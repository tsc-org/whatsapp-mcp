# 13 – (Optional) Daemon mit einer WhatsApp-Verbindung, `serve` als Proxy

**Branch:** `plan/13-daemon` · **Abhängig von:** 12 · **Status:** ⚠️ Nur nach ausdrücklicher Freigabe durch den Nutzer beginnen.

## Kontext
Seit Plan 02 gibt es primary/secondary: Lesen klappt in allen `serve`-Instanzen, **Senden nur im primary** – also in dem Client, der zuerst gestartet wurde. Das ist für die meisten Nutzer ok. Dieser Plan löst den Rest:
- Senden aus jedem Client.
- Nachrichten werden empfangen und gespeichert, auch wenn gerade kein MCP-Client läuft (heute: Lücke wird erst beim nächsten Start per History-Sync teilweise gefüllt).
- Grundlage für Benachrichtigungen (MCP-Notifications „neue Nachricht in freigegebenem Chat“) und für Remote-Clients (Streamable HTTP).

## Design-Skizze (vom Agent zu verfeinern, vor Umsetzung als `docs/plans/13-daemon-design.md` zur Review vorlegen)
- `wamcp daemon` hält Lock + WhatsApp-Verbindung, schreibt in DB, lauscht auf Unix-Socket `<dataDir>/wamcp.sock` (Windows: Named Pipe `\\.\pipe\wamcp`), Rechte `0600`.
- Protokoll: kleines JSON-RPC (nur Schreib-Operationen + Status: `send_text`, `send_file`, `react`, `mark_read`, `status`), Lesen bleibt direkt per DB in jedem Prozess.
- `serve`: wenn Socket erreichbar → Schreib-Tools gehen über Socket; sonst Verhalten wie Plan 02 (fallback primary/secondary). Kein Zwang zum Daemon.
- Autostart: `wamcp daemon install` → launchd-Agent (macOS) / systemd-User-Unit (Linux) / Aufgabenplanung (Windows). `wamcp daemon uninstall`.
- Optional: MCP über Streamable HTTP direkt aus dem Daemon (`127.0.0.1`, Token) für Clients, die das unterstützen.
- Notifications: Daemon publiziert neue Nachrichten an verbundene `serve`-Prozesse, diese senden `notifications/resources/updated` o. ä. (abhängig von Client-Unterstützung prüfen).

## Sicherheitsfragen, die das Design beantworten muss
- Socket-Rechte und Prüfung der Peer-UID (`SO_PEERCRED` / `getpeereid`).
- Policy-Prüfung beim Senden: im Daemon **und** im `serve` (Defense in Depth) – Daemon prüft `CanSend` selbst.
- Rate-Limit muss global im Daemon gelten (nicht pro `serve`).

## Abnahmekriterien (vorläufig)
- [ ] Design-Dokument reviewt und vom Nutzer freigegeben.
- [ ] Zwei Clients gleichzeitig können senden.
- [ ] Ohne laufenden MCP-Client werden Nachrichten gespeichert.
- [ ] Fallback ohne Daemon funktioniert unverändert.
