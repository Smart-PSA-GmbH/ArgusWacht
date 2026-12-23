<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# GitHub-Wiki pflegen

Das [Handbuch](wiki/Home.md) liegt zusammen mit dem Quellcode im Projekt. Änderungen zuerst dort vornehmen. Das GitHub-Wiki hat ein eigenes Git-Repository. Ein Push des Projekts aktualisiert das Wiki daher nicht.

## Lokal prüfen

Im Projektverzeichnis ausführen.

```sh
go test ./tools/wiki
go run ./tools/wiki
```

Der Export schreibt die Seiten nach `bin/wiki/`. Er überträgt keine Daten. [Startseite](wiki/Home.md), [Seitenleiste](wiki/_Sidebar.md) und [Fußzeile](wiki/_Footer.md) sind Teil des Exports. Die bestehenden Anleitungen in `docs/` und `mobile/README.md` werden als eigene Seiten übernommen. Links zu Beispielen und Quellcode zeigen auf den Branch `main`.

Neue Seiten in `docs/wiki/` mit einem kurzen Dateinamen wie `Installation.md` anlegen. Die Seite in der Seitenleiste verlinken. Relative Markdown-Links wie der Verweis auf [einen Sammler pro Server](wiki/Sammler.md#ein-prozess-pro-server) lassen sich im Projekt direkt öffnen. Beim Export werden daraus Wiki-Links. In diesen Ordner gehören ausschließlich öffentliche Unterlagen.

## Einmalig auf GitHub einrichten

1. Im [ArgusWacht-Wiki](https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki) die erste Seite `Home` speichern. Als Inhalt eignet sich die bereits exportierte Datei `bin/wiki/Home.md`.
2. Anschließend das [separate Wiki-Repository klonen](https://docs.github.com/en/communities/documenting-your-project-with-wikis/adding-or-editing-wiki-pages#cloning-wikis-to-your-computer). Der folgende Befehl legt es neben dem Projektordner ab.

```sh
git clone https://github.com/Smart-PSA-GmbH/ArgusWacht.wiki.git ../ArgusWacht.wiki
```

## Seiten aktualisieren und selbst veröffentlichen

Im Projektverzeichnis starten. Vorher mit `git -C ../ArgusWacht.wiki status --short --branch` prüfen, ob lokale Änderungen zu sichern sind. Der Export ersetzt gleichnamige Markdown-Dateien. Direkte Änderungen aus dem GitHub-Wiki zuerst in die Quelldateien im Projekt übernehmen.

```sh
git -C ../ArgusWacht.wiki pull --ff-only
go run ./tools/wiki -out ../ArgusWacht.wiki
git -C ../ArgusWacht.wiki status --short
```

Bei einer Umbenennung oder Löschung die bisherige Seite im Wiki gesondert entfernen. Der Export löscht keine Seiten. Auf dem beim Klonen ausgecheckten Standardbranch die Änderungen prüfen und veröffentlichen.

```sh
git -C ../ArgusWacht.wiki add -- '*.md'
git -C ../ArgusWacht.wiki diff --cached --stat
git -C ../ArgusWacht.wiki diff --cached
git -C ../ArgusWacht.wiki commit -m "docs: update ArgusWacht wiki"
git -C ../ArgusWacht.wiki push
```

Nach der Veröffentlichung [Startseite](https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki), Navigation und einen Link zu einer Flow-Vorlage auf GitHub prüfen.
