# RCONductor – Regeln für Claude Code

## Projekt
ShadowGhost.NET Game RCONductor (kurz RCONductor): selbst gehostetes Webpanel
für RCON-fähige Spieleserver. Lizenz GNU AGPL-3.0.

## Technik
- Panel und Agent: Go, aktuelle stabile Version, CGO aus, statische Binaries,
  amd64 und arm64.
- HTTP mit net/http der Standardbibliothek; WebSocket mit coder/websocket.
- API: api/openapi.yaml ist die einzige Quelle. Server-Stubs mit oapi-codegen,
  Client-Typen mit openapi-typescript. Erst die OpenAPI-Datei erweitern, dann umsetzen.
- Datenbank: database/sql mit sqlc; SQLite über modernc.org/sqlite;
  Migrationen mit goose, eingebettet, je Datenbank ein Satz.
- Oberfläche: React mit TypeScript und Vite, TanStack Router und Query,
  shadcn/ui mit Tailwind, i18next (Englisch). Statisch ins Panel-Binary eingebettet.
- Logging: log/slog. Jedes prüfrelevante Ereignis als JSON-Zeile mit festem
  Ereigniscode (internal/logging). Neue Codes nur ergänzen, nie umbenennen.
- PR title: type(scope): what, English, max. 128 characters, core in the first 50, no IDs.
  IDs in the first line of the PR text.

## Repository-Struktur
- cmd/panel, cmd/agent   Einstiegspunkte
- acceptance/            Abnahmetests (Black-Box, eigenes Modul, SHA256SUMS)
- internal/              gesamter Go-Code, nach Modulen
- web/                   Oberfläche
- api/openapi.yaml       API-Beschreibung
- migrations/sqlite, migrations/postgres
- profiles/              mitgelieferte Spielprofile
- deploy/compose/        Compose-Dateien
- deploy/dockerhub/      Texte für Docker Hub
- scripts/               Hilfsskripte für Prüfung und Release
- docs/user/             Benutzerdokumentation

## Sicherheit (nicht verhandelbar)
- Rechte werden ausschließlich im Backend geprüft und durchgesetzt; Standard ist Ablehnung.
  Die Oberfläche blendet nur aus, was eine Rolle nicht darf; sie entscheidet nie über Rechte.
- Das Panel greift nie auf den Docker-Socket zu, nur der Agent.
- Keine Geheimnisse in Logs (SEC-012). Einzige Ausnahme: einmalige Ausgabe des
  Initialpassworts (AUTH-007).
- Alle Daten von Spieleservern und Agents gelten als Fremddaten (SEC-006).
- Keine Abhängigkeit mit AGPL-inkompatibler Lizenz. Neue Abhängigkeiten nur
  mit kurzer Begründung.

## Kern, Feature-Flags und Fitness Functions
- Kernbereiche (Sicherheitskern): authz, cmd, render, redact, audit, input. Welche Pfade
  zum Kern gehören, legt allein die Klassendatei .github/core-paths.yml fest.
- PR-Größe: Soll höchstens 400 geänderte Zeilen ohne generierte Dateien; darüber setzt
  die CI das Label over-limit mit Warnung, der PR-Text nennt den Grund.
- Unfertiges liegt hinter einem Feature-Flag (Standard aus); das Flag fällt weg, sobald das
  Feature fertig ist, spätestens im Folgerelease.
- Code außerhalb des Kerns nutzt die Kernbereiche nur über ihre Schnittstellen und baut
  sie nicht nach. Fitness Functions in der CI prüfen das. Ihre Ausnahmeliste darf nur
  schrumpfen; neue Einträge sind nicht erlaubt.

## Tests und Prüfung
- Go: go test ./..., Integrationstests mit testcontainers-go.
- Abnahmetests: scripts/acceptance-run.sh; neue trägt make sums-add in acceptance/SHA256SUMS ein. Die Datei
  ist gesperrt: die Prüfsumme eines geänderten oder entfernten Tests trägt der Supervisor ein.
- Oberfläche: Vitest, Abläufe mit Playwright.
- Vor jedem Commit: Lint und Tests der geänderten Pakete (Go mit -race), über den
  Pre-Commit-Hook. Vor jedem Push: scripts/check.sh --no-tests (golangci-lint, ESLint,
  Prettier, generierter Code, ohne Tests), über den Pre-Push-Hook; make check bleibt
  vollständig und manuell; einmal je Klon aktivieren mit git config core.hooksPath .githooks.
- Prüfungen nicht abschwächen: make guard stoppt es; Ausnahme nur mit Trailer "Guard-Allow: <Grund>".
- Tests lokal gezielt:
  - Während eines Teilschritts nur betroffene Tests: go test der geänderten
    Pakete, vitest related, playwright --grep auf die betroffenen Specs.
  - Volle E2E-Suite und Integrationstests lokal nur am Ende eines Schritts
    oder wenn Backend und Oberfläche gemeinsam geändert wurden.
  - Minecraft-Test lokal nie; das macht die CI.
- Fehler zuerst reproduzieren, dann gezielt beheben; keine Komplettläufe als
  Fehlersuche.
- Neue Grenzen und Zeiten sind Einstellungen mit Standard und validiertem Mindestwert;
  kleinere Werte nur über Test-Konstruktor oder Test-Konfiguration, nie per Env in
  Produktion. Zeit in Tests über injizierte Uhr oder testing/synctest, kein echtes Sleep.
  Feste Werte bleiben nur Protokollgrößen, Krypto-Parameter und Feldlängen.
- Definition of Done für Tests: neben dem Normalfall auch Reihenfolge- und
  Nebenläufigkeitsfälle und Missbrauch (große Eingaben, parallele Anfragen, fehlende
  Pflichtfelder), wo die Anforderung sie berührt.

## Sprache
- Code, Kommentare, Commit-Nachrichten und Oberflächentexte: Englisch.
