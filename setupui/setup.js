// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

'use strict';

const byId = id => document.getElementById(id);
const pages = ['choice', 'details', 'summary', 'done'];
const platformName = { linux: 'Linux', windows: 'Windows', darwin: 'macOS' };
let config;
let role;

function show(page, title) {
  byId('error').hidden = true;
  byId('reload').hidden = true;
  for (const id of pages) byId(id).hidden = id !== page;
  byId('progress').hidden = page === 'done';
  const step = pages.indexOf(page);
  Array.from(byId('progress').children).forEach((item, i) => {
    if (i === step) item.setAttribute('aria-current', 'step');
    else item.removeAttribute('aria-current');
    item.classList.toggle('complete', i < step);
    item.querySelector('span').textContent = i < step ? '✓' : i + 1;
  });
  document.title = title + ' · ArgusWacht';
  byId('title').textContent = title;
  byId('title').focus();
}

function problem(text, reload = false) {
  byId('error').textContent = text;
  byId('error').hidden = false;
  byId('reload').hidden = !reload;
  byId('error').focus();
}

function showSources() {
  let available = 0;
  for (const source of config.sources || []) {
    const row = document.createElement('label');
    row.className = 'source';
    const input = document.createElement('input');
    input.type = 'checkbox';
    input.value = source.id;
    input.disabled = !source.available || (config.container && source.id === 'native');
    input.checked = !input.disabled && source.id === 'native';
    if (!input.disabled) available++;
    row.append(input, source.label + (input.disabled ? ' · nicht verfügbar' : ''));
    byId('sources').append(row);
  }
  if (config.container && available) {
    byId('sourceHint').textContent =
      'Im Container sind nur eingebundene, lesbare Protokolldateien verfügbar. Für die Systemanmeldungen des Hosts den Client direkt unter Linux installieren.';
    byId('sourceHint').hidden = false;
  }
  if (!available) {
    byId('sourceHint').textContent = config.container
      ? 'Keine Protokolldatei ist lesbar. Die benötigten Protokolle schreibgeschützt in den Container einbinden und diese Seite neu laden. Für Systemanmeldungen den Client direkt auf dem Host installieren.'
      : 'Keine Quelle verfügbar. Bitte prüfe die Leserechte auf diesem Gerät und lade diese Seite neu.';
    byId('sourceHint').hidden = false;
  }
}

async function start() {
  try {
    const response = await fetch('/api/setup', { mode: 'same-origin', cache: 'no-store', redirect: 'error' });
    if (!response.ok) throw new Error();
    config = await response.json();
    if (!config.csrf || !platformName[config.platform]) throw new Error();
    byId('device').textContent = config.container ? 'Docker · Linux' : platformName[config.platform];
    byId('address').value = config.ip || '';
    byId('web').value = config.webPort;
    if (config.container) {
      byId('address').readOnly = true;
      byId('portField').hidden = true;
      byId('web').disabled = true;
      byId('serverHelp').textContent = 'Die Webverwaltung nutzt HTTPS auf Port ' + config.webPort + ' des Docker-Hosts.';
      byId('addressHelp').textContent = 'Diese Adresse ist in ARGUSWACHT_LAN_IP festgelegt. Clients verbinden sich über Port 9443.';
      byId('clientText').textContent = 'Eingebundene Protokolldateien lesen und Ereignisse an eine vorhandene Zentrale übermitteln.';
    } else {
      byId('serverHelp').textContent = 'Clients müssen diese Adresse erreichen können. Sie wird im Zertifikat der Zentrale hinterlegt.';
    }
    if (config.platform === 'darwin') {
      byId('client').disabled = true;
      byId('clientLink').textContent = 'Verfügbar für Linux und Windows';
      byId('roleHint').textContent = 'Unter macOS kannst du eine Zentrale betreiben. Verbinde dort deine Server über SSH oder über eigene Clients.';
    } else if (config.container && (config.role === 'client' || config.role === 'server')) {
      const other = byId(config.role === 'client' ? 'server' : 'client');
      other.disabled = true;
      other.querySelector('.next').textContent = 'In Docker deaktiviert';
      byId('roleHint').textContent = 'Die Rolle dieses Containers ist durch ARGUSWACHT_ROLE vorgegeben.';
    }
    showSources();
    byId('wizard').hidden = false;
    show('choice', 'Willkommen bei ArgusWacht');
  } catch {
    problem('Die Ersteinrichtung ist nicht erreichbar. Prüfe, ob das Gerät bereits eingerichtet ist und der Dienst läuft.', true);
  } finally {
    byId('loading').hidden = true;
  }
}

function choose(nextRole) {
  role = nextRole;
  const server = role === 'server';
  byId('serverForm').disabled = !server;
  byId('clientForm').disabled = server;
  byId('review').disabled = !server && !byId('sources').querySelector('input:enabled');
  show('details', server ? 'Zentrale einrichten' : 'Client verbinden');
}

function selectedSources() {
  return Array.from(byId('sources').querySelectorAll('input:enabled:checked'));
}

function addRow(label, value) {
  const row = document.createElement('div');
  const key = document.createElement('dt');
  const text = document.createElement('dd');
  key.textContent = label;
  text.textContent = value;
  row.append(key, text);
  byId('settings').append(row);
}

function consoleAddress() {
  return config.container
    ? 'https://' + config.ip + ':' + config.webPort
    : 'http://127.0.0.1:' + byId('web').value;
}

function review(event) {
  event.preventDefault();
  const server = role === 'server';
  const address = byId(server ? 'address' : 'target');
  address.value = address.value.trim();
  if (!address.value || /[\s/@?#]/.test(address.value)) {
    problem('Gib eine IP-Adresse oder einen DNS-Namen ein. Bei Bedarf den Port ergänzen, etwa 10.40.0.10:9443.');
    return;
  }
  if (!server) {
    const file = byId('identity').files[0];
    if (!file || !file.size || file.size > 128 * 1024) {
      problem('Wähle die unveränderte ZIP-Datei aus der Zentrale mit höchstens 128 KiB.');
      return;
    }
    if (!selectedSources().length) {
      problem('Wähle mindestens eine verfügbare lokale Quelle.');
      return;
    }
  }

  byId('settings').replaceChildren();
  addRow('Rolle', server ? 'Zentrale' : 'Client');
  addRow(server ? 'Adresse für Clients' : 'Zentrale', address.value);
  if (server) {
    addRow('Webverwaltung', consoleAddress());
    byId('startHint').textContent = 'Die Zentrale startet mit den bisherigen Anmeldedaten. Du kannst anschließend Server hinzufügen und Alarmregeln festlegen.';
  } else {
    addRow('Zertifikat', byId('identity').files[0].name);
    addRow('Quellen', selectedSources().map(input => input.parentElement.textContent).join(', '));
    byId('startHint').textContent = 'Der Client startet direkt nach der Einrichtung. Diese Seite wird danach abgeschaltet. Die weitere Verwaltung erfolgt in der Zentrale.';
  }
  byId('confirm').textContent = server ? 'Zentrale starten' : 'Client starten';
  show('summary', 'Einstellungen prüfen');
}

function complete(result) {
  const server = role === 'server';
  byId('settings').replaceChildren();
  byId('result').textContent = result.message;
  byId('nextSteps').textContent = server
    ? 'Der Start kann einige Sekunden dauern. Öffne anschließend die Webverwaltung und wähle „Server → Server hinzufügen“.'
    : 'Schalte die Überwachung in der Zentrale ein und prüfe unter „Server → Einrichten“ den letzten Kontakt. Entferne danach die ZIP-Kopie mit dem privaten Schlüssel.';
  if (server && result.url) {
    const expected = consoleAddress();
    const url = new URL(result.url, location.href);
    if (url.origin === new URL(expected).origin && !url.username && !url.password) {
      byId('open').href = url.href;
      byId('open').hidden = false;
    }
  }
  byId('details').reset();
  show('done', server ? 'Zentrale eingerichtet' : 'Client eingerichtet');
}

async function save() {
  if (byId('confirm').disabled) return;
  const form = new FormData();
  form.set('role', role);
  if (role === 'server') {
    form.set('server', byId('address').value);
    if (!config.container) form.set('web', byId('web').value);
  } else {
    form.set('server', byId('target').value);
    form.set('sources', selectedSources().map(input => input.value).join(','));
    form.set('identity', byId('identity').files[0]);
  }
  byId('confirm').disabled = byId('edit').disabled = true;
  byId('confirm').textContent = 'Wird eingerichtet …';
  byId('error').hidden = true;
  try {
    const response = await fetch('/api/setup', {
      method: 'POST',
      mode: 'same-origin',
      redirect: 'error',
      headers: { 'X-Argus-Setup': config.csrf },
      body: form,
    });
    const result = await response.json();
    if (!response.ok || result.error) {
      byId('confirm').disabled = byId('edit').disabled = false;
      byId('confirm').textContent = role === 'server' ? 'Zentrale starten' : 'Client starten';
      problem(result.error || 'Die Einrichtung ist fehlgeschlagen. Prüfe deine Angaben.');
      return;
    }
    complete(result);
  } catch {
    problem('Die Bestätigung ist ausgeblieben. Prüfe am Gerät, ob der Dienst bereits gestartet ist, bevor du die Einrichtung wiederholst.', true);
  }
}

byId('server').addEventListener('click', () => choose('server'));
byId('client').addEventListener('click', () => choose('client'));
byId('changeRole').addEventListener('click', () => show('choice', 'Willkommen bei ArgusWacht'));
byId('details').addEventListener('submit', review);
byId('edit').addEventListener('click', () => choose(role));
byId('confirm').addEventListener('click', save);
byId('reload').addEventListener('click', () => location.reload());
start();
