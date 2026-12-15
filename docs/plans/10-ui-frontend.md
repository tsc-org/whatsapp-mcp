# 10 – Web-Oberfläche für Freigaben, Aktivität, Einstellungen, Pairing

**Branch:** `plan/10-ui-frontend` · **Abhängig von:** 09 · **Parallel mit:** 05–08 · **Aufwand:** ~2–3 Tage

## Kontext
`wamcp config` (Plan 09) startet einen lokalen Server auf `127.0.0.1` mit Session-Cookie, CSRF-Header und strikter CSP (`script-src 'self'`, **kein Inline-JS/-CSS**, keine externen Fonts/CDNs). Die API ist in `docs/plans/09-ui-backend.md` beschrieben. Dateien liegen in `internal/ui/assets/` und werden per `embed.FS` ausgeliefert.

Zielgruppe: der Nutzer selbst, technisch versiert, will **schnell 300+ Chats durchgehen** und entscheiden, was die KI sieht. Nutzung: ein paar Mal am Anfang, danach selten.

## Rahmenbedingungen
- **Kein Build-Schritt**: Vanilla JS (ES-Module), handgeschriebenes CSS. Kein Framework, keine npm-Abhängigkeiten zur Laufzeit. Gesamtgröße JS ≤ 60 KB, CSS ≤ 20 KB (unminifiziert ok).
- Keine `innerHTML` mit Daten – nur `textContent`/DOM-API (Chatnamen sind fremde Eingaben!). Ein kleines `h(tag, attrs, …children)`-Helferlein ist erlaubt.
- Sprache: Deutsch und Englisch, Auswahl nach `navigator.language`, Strings in `i18n.js`.
- Light + Dark (`prefers-color-scheme`), beide bewusst gestaltet.
- Responsiv ab 320 px; Hauptnutzung Desktop.
- Barrierefrei: echte `<button>`/`<input type=checkbox>`/`role=switch`, sichtbarer Fokus, Tastatursteuerung, Kontrast AA, `prefers-reduced-motion` respektieren.
- Keine WhatsApp-Logos/-Markenfarben kopieren (eigene Identität, „wamcp“).

## Gestaltung
**Richtung: „Schweizer Kontrollpult“** – nüchtern, typografisch, dichte Information, ein klarer Akzent für „KI sieht das“. Kein Template-Look (keine generischen Card-Grids, keine Gradient-Blobs).
- Typografie: System-Sans für UI (`ui-sans-serif, system-ui`), **Monospace für Referenzen** (`c12`, Zeiten, Zähler) → `ui-monospace, "SF Mono", Menlo`. Keine Webfonts (CSP + Größe).
- Farben als CSS-Custom-Properties im Token-Block oben in `styles.css`:
  - Neutrale Flächen (warmes Off-White / tiefes Graphit im Dark Mode).
  - **Akzent „sichtbar für KI“**: ein kräftiges Signal-Orange/Amber (bewusst kein WhatsApp-Grün) – nur für Sichtbarkeit verwendet, damit die Farbe Bedeutung trägt.
  - **„darf senden“**: zweite, deutlich unterscheidbare Farbe (z. B. Tinte-Blau) + Icon, nie nur Farbe.
  - Verborgen = neutral/gedämpft.
- Rhythmus: dichte Listenzeilen (40 px), großzügiger Kopfbereich mit großer Kennzahl.
- Bewegung: nur kurze Transitions auf `opacity`/`transform` (150–200 ms), z. B. Zähler-Update, Bulk-Leiste einfahren.

## Seiten / Aufbau
Einseitige App mit Tabs (URL-Hash `#chats`, `#activity`, `#settings` – damit Reload den Tab behält).

### Kopfbereich (immer sichtbar)
- Links: `wamcp` Wortmarke + Verbindungsstatus-Punkt (gekoppelt / nicht gekoppelt / läuft in pid N).
- Mitte/rechts: **große Kennzahl** „KI sieht **12** von 340 Chats · darf in **3** senden“.
- Modus-Umschalter als Segmented Control mit Erklärung darunter:
  - **Nur ausgewählte** – „Die KI sieht nur Chats, die du einschaltest.“
  - **Alle außer ausgewählten** – „Die KI sieht alle Chats außer denen, die du ausschließt.“
  - Wechsel erfordert Bestätigungsdialog mit Vorher/Nachher-Zahl („Danach sieht die KI 328 statt 12 Chats“).

### Tab „Chats“ (Hauptansicht)
- Suchfeld (Fokus mit `/`), Filter-Chips: Alle · Gruppen · Einzelchats · Sichtbar · Verborgen · Archiviert.
- Liste (virtuell oder paginiert mit „Mehr laden“ über `next_cursor`; bei 1000 Chats flüssig):
  - Initialen-Avatar (aus Name, Farbe deterministisch aus ID, gedämpft)
  - Name, darunter Art + Mitgliederzahl + letzte Aktivität relativ + Vorschau (eine Zeile, abgeschnitten). **Vorschau-Toggle** im Kopf der Liste („Vorschau anzeigen“, Default an), für Bildschirmfreigaben.
  - Referenz `c12` in Mono, dezent.
  - Rechts: Schalter **„KI sieht“** (im Denylist-Modus intern invertiert, Label bleibt gleich – der Nutzer denkt immer in „sieht / sieht nicht“), daneben Schalter **„darf senden“** (deaktiviert, solange „KI sieht“ aus ist; Einschalten von „senden“ schaltet „sieht“ mit ein – API macht das, UI zeigt es).
- Mehrfachauswahl: Checkbox pro Zeile, Shift-Klick für Bereich, `Strg/Cmd+A` = alle gefilterten. Leiste unten: „12 ausgewählt · Sichtbar machen · Verbergen · Senden erlauben · Senden verbieten“.
- Optimistisches Update mit Rollback bei API-Fehler + Fehlermeldung (Toast, `role=status`).
- Leerer Zustand bei frischer Installation (allowlist, 0 sichtbar): freundlicher Hinweis oben „Die KI sieht noch keinen Chat. Schalte die Chats ein, auf die Claude zugreifen darf.“
- Tastatur: ↑/↓ Zeile, Leertaste = „KI sieht“ umschalten, `s` = „darf senden“, `x` = auswählen.

### Tab „Aktivität“
Zeitleiste aus `/api/audit`: Uhrzeit (Mono) · Tool · Chat (Link → filtert Chats-Tab) · Anzahl · Aktion (gelesen / gesendet / **abgelehnt** hervorgehoben). Gruppiert nach Tag. Filter nach Chat. „Mehr laden“.

### Tab „Einstellungen“
- „Nachrichten verborgener Chats speichern“ (Schalter) + Erklärung (nützlich, wenn du einen Chat später freigibst) + Gefahrenbereich „Gespeicherte Nachrichten verborgener Chats löschen“ (Bestätigung durch Eintippen von `LÖSCHEN`/`DELETE`).
- „Ordner, aus denen die KI Dateien senden darf“ – Liste mit Entfernen, Feld zum Hinzufügen.
- Verbindung: Status, Konto (Nummer maskiert), Button „Neu koppeln“ → Pairing-Dialog: QR groß (aus SSE `event: qr`, aktualisiert sich), Anleitung in 3 Schritten, Status; bei 409 die Meldung der API anzeigen.
- Version, Link zu `wamcp doctor`-Hinweis.

### Heartbeat
`POST /api/heartbeat` alle 20 s; bei `visibilitychange` sofort. Wenn der Server weg ist: Banner „wamcp config wurde beendet – Fenster kann geschlossen werden.“

## Dateien
```
internal/ui/assets/
  index.html     # nur Gerüst, lädt app.js als module, styles.css
  styles.css     # eine Datei; Design-Tokens (Custom Properties) als erster Block oben
  app.js         # Router, State
  api.js         # fetch-Wrapper (CSRF-Header, JSON, Fehler)
  dom.js         # h()-Helfer
  i18n.js
  views/chats.js, views/activity.js, views/settings.js, views/pair.js
```

## Tests
1. **Go**: Asset-Auslieferung (Content-Types, CSP-Header greift auch für Assets, `index.html` ohne Inline-Script → Test sucht nach `<script>` ohne `src` und `style=`-Attributen und schlägt fehl).
2. **JS-Unit-Tests ohne Toolchain**: reine Logik (Bulk-Auswahl mit Shift, Invertierung im Denylist-Modus, relative Zeitformatierung, i18n-Fallback) in `assets/*.js` als exportierte Funktionen; Tests in `internal/ui/assets/test/*.test.mjs` laufen mit `node --test` (Node ≥ 20, nur in CI und lokal, nicht zur Laufzeit). CI-Job ergänzen.
3. **E2E mit Playwright** (`e2e/` Verzeichnis, eigenes `package.json`, nur Dev): Go-Testserver mit Fixture-DB (300 Chats) starten, dann:
   - Auth-Flow (Token-URL → Cookie → Redirect).
   - Chat sichtbar schalten → `/api/state` Zähler steigt.
   - Moduswechsel mit Bestätigung.
   - Bulk-Auswahl Shift-Klick + Aktion.
   - Senden erlauben schaltet Sichtbar mit ein.
   - Tastatursteuerung.
   - Screenshots 320 / 768 / 1024 / 1440 px, Light + Dark (als Artefakt im PR, nicht als harte Vergleichsbasis).
   - axe-core-Check (`@axe-core/playwright`) ohne kritische Verstöße.
4. Performance: 1000 Chats rendern < 100 ms Scripting (Playwright `performance`-Messung, grob).

## Abnahmekriterien
- [ ] Funktioniert unter der CSP aus Plan 09 ohne Konsolenfehler.
- [ ] Keine `innerHTML`-Nutzung mit Daten (grep-Test in CI: `innerHTML` nur in Kommentaren).
- [ ] Light/Dark und 320–1440 px ohne horizontales Scrollen (Screenshots im PR).
- [ ] axe ohne „critical/serious“.
- [ ] Alle Aktionen per Tastatur erreichbar.
- [ ] Definition of Done + `node --test` + Playwright grün.
