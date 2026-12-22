// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

'use strict';
const $ = (id) => document.getElementById(id);
const paths = {
  chat: 'M3 4h18v13H9l-6 4zM7 9h10M7 13h7',
  grid: 'M3 3h7v7H3z M14 3h7v7h-7z M3 14h7v7H3z M14 14h7v7h-7z',
  log: 'M8 6h13M8 12h13M8 18h13M3 6h.5M3 12h.5M3 18h.5',
  bell: 'M19 11a7 7 0 0 0-14 0c0 3-1 5-2 6h18c-1-1-2-3-2-6M10 21h4M12 2v2',
  server: 'M3 3h18v7H3zM3 14h18v7H3zM6 6.5h2M6 17.5h2',
  learn: 'M3 19V5M3 19h18M6 14l4-5 4 3 6-7M16 5h4v4',
  shield: 'M12 2 3 6v5c0 5 5 10 9 11 4-1 9-6 9-11V6zM12 8v5M12 16h.01',
  next: 'm9 6 6 6-6 6',
  down: 'm6 9 6 6 6-6',
  close: 'm6 6 12 12M6 18 18 6',
  search: 'M18 10.5a7.5 7.5 0 1 1-15 0 7.5 7.5 0 1 1 15 0zM16 16l5 5',
  pause: 'M7 5h3v14H7zM14 5h3v14h-3z',
  play: 'M6 4v16l13-8z',
  info: 'M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0zM12 11v5m0-9v.3',
  download: 'M4 16v5h16v-5M12 3v12m-5-5 5 5 5-5',
  linux: 'M3 4h18v16H3zM6 9l3 3-3 3M12 15h5',
  windows: 'M3 5l8-1v7H3zm10-1.3 8-1.1V11h-8zM3 13h8v7l-8-1zm10 0h8v8.4l-8-1.1z',
};
const node = (tag, cls, value) => {
  const el = document.createElement(tag);
  if (cls) el.className = cls;
  if (value !== undefined) el.textContent = value;
  return el;
};
function icon(name, size = 17) {
  const ns = 'http://www.w3.org/2000/svg',
    svg = document.createElementNS(ns, 'svg'),
    path = document.createElementNS(ns, 'path');
  Object.entries({
    viewBox: '0 0 24 24',
    width: size,
    height: size,
    fill: name === 'windows' ? 'currentColor' : 'none',
    stroke: 'currentColor',
    'stroke-width': name === 'windows' ? 0 : 1.8,
    'stroke-linejoin': 'round',
    'stroke-linecap': 'round',
    'aria-hidden': true,
  }).forEach(([k, v]) => svg.setAttribute(k, v));
  path.setAttribute('d', paths[name]);
  svg.append(path);
  return svg;
}
document.querySelectorAll('[data-icon]').forEach((x) => x.prepend(icon(x.dataset.icon)));
const serviceNames = {
  ssh: 'SSH',
  rdp: 'RDP',
  interactive: 'Konsole',
  network: 'Netzwerk',
  fail2ban: 'Fail2Ban',
  ipban: 'IPBan',
  keycloak: 'Keycloak',
  mqtt: 'MQTT',
  docker: 'Docker',
  kubernetes: 'Kubernetes',
  php: 'PHP',
  java: 'Java',
  javascript: 'JavaScript',
  html: 'HTML',
  native: 'System',
  json: 'Anwendungen',
};
const service = (s) => (Object.hasOwn(serviceNames, s) ? serviceNames[s] : s || '–');
const statuses = {
  online: 'Online',
  partial: 'Teilweise',
  missing: 'Fehlt',
  waiting: 'Wartet',
  offline: 'Offline',
  disabled: 'Aus',
  error: 'Fehler',
  connecting: 'Verbindet',
  demo: 'Demo',
  unknown: 'Unbekannt',
};
const titles = {
  network: 'Server & Zugänge',
  overview: 'Systemüberwachung',
  learning: 'Lokale Verhaltensanalyse',
  events: 'Ereignisse',
  rules: 'Alarmregeln',
  groupalarm: 'GroupAlarm',
};
const opened = new Set();
const pendingTests = new Set();
let state,
  page,
  lastHosts = '',
  lastLogs = '',
  paused = null,
  busy = false,
  loading = false,
  toastTimer,
  flowEditor = null;
const formatTime = (t) => new Date(t).toLocaleTimeString('de-DE', { hour12: false });
const active = (key) => !state.config.disabled.includes(key);
const checked = (host, s) => active(host) && active(host + '/' + s);
const needsPassword = (h) => !state.config.demo && h.ssh_auth === 'password' && !h.password_set;
const needsHostKey = (h) =>
  !state.config.demo && h.ssh_auth === 'password' && h.password_set && !h.fingerprint;
const canTestSSH = (h) =>
  !state.config.demo && h.method === 'ssh' && !!h.fingerprint && !needsPassword(h) && !active(h.name);
const testingSSH = (h) => pendingTests.has(h.name) || h.connection?.state === 'testing';
const empty = (text) => node('div', 'empty', text);
function toast(text) {
  $('toast').textContent = text;
  $('toast').hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => ($('toast').hidden = true), 3500);
}
function route() {
  const p = location.hash.slice(1);
  page = Object.hasOwn(titles, p) ? p : 'overview';
  $('pageTitle').textContent = titles[page];
  document.title = titles[page] + ' · Smart PSA';
  $('overview').hidden = page !== 'overview';
  $('groupalarm').hidden = page !== 'groupalarm';
  $('network').hidden = page !== 'network';
  $('rules').hidden = page !== 'rules';
  $('learning').hidden = page !== 'learning';
  $('events').hidden = page !== 'overview' && page !== 'events';
  $('seeAll').hidden = page !== 'overview';
  document.querySelectorAll('nav a').forEach((a) => {
    const active = a.hash === '#' + page;
    a.classList.toggle('active', active);
    if (active) a.setAttribute('aria-current', 'page');
    else a.removeAttribute('aria-current');
  });
  if (page === 'learning') loadLearning();
  $('clock').hidden = page === 'learning';
  lastLogs = '';
  resetFlows();
  if (state) render();
  window.scrollTo(0, 0);
}
async function request(path, options) {
  const r = await fetch(path, { cache: 'no-store', ...options });
  const data = await r.json();
  if (!r.ok) throw Error(data.error || 'Anfrage fehlgeschlagen.');
  return data;
}
async function refresh() {
  if (loading || busy) return;
  loading = true;
  try {
    const previous = state;
    const revision = state?.config.revision;
    const next = await request('/api/state');
    if (busy || state !== previous || revision !== state?.config.revision) return;
    state = next;
    $('error').hidden = true;
    document.body.classList.remove('lost');
    $('connection').textContent = 'Zentrale verbunden';
    $('clock').textContent = 'Aktualisiert um ' + formatTime(Date.now()) + ' Uhr';
    render();
  } catch (err) {
    $('error').hidden = false;
    $('error').textContent = 'Daten konnten nicht aktualisiert werden. Die Anzeige kann veraltet sein.';
    $('connection').textContent = 'Keine Verbindung';
    document.body.classList.add('lost');
  } finally {
    loading = false;
  }
}
async function save(patch, revision) {
  if (busy) return false;
  busy = true;
  const editor = flowEditor;
  if (editor) {
    $('deliveryFields').disabled = true;
    $('result').textContent = 'Einstellungen werden gespeichert …';
  }
  try {
    state.config = await request('/api/settings', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Monitor': '1' },
      body: JSON.stringify({ revision, ...patch }),
    });
    lastHosts = '';
    if (editor === flowEditor) flowEditor = null;
    if (patch.rules) ruleEditor = null;
    render();
    toast(state.config.demo ? 'Demo-Einstellungen aktualisiert' : 'Einstellungen gespeichert');
    return true;
  } catch (err) {
    lastHosts = accessSignature = '';
    render();
    toast(err.message);
    if (editor && editor === flowEditor) {
      $('deliveryFields').disabled = false;
      $('result').textContent = err.message;
    }
    return false;
  } finally {
    busy = false;
    refresh();
  }
}
function toggle(key, title, disabled = false, beforeEnable) {
  const el = node('input', 'switch');
  el.type = 'checkbox';
  el.setAttribute('role', 'switch');
  el.setAttribute('aria-label', title);
  el.checked = active(key) && !disabled;
  el.disabled = disabled;
  el.onchange = () => {
    if (busy || (el.checked && beforeEnable && !beforeEnable())) {
      el.checked = active(key);
      return;
    }
    const off = new Set(state.config.disabled);
    if (el.checked) off.delete(key);
    else off.add(key);
    el.disabled = true;
    save({ disabled: [...off] }, state.config.revision);
  };
  return el;
}
function sshSetup(h) {
  if (needsPassword(h))
    return 'SSH-Passwort fehlt. Unter „Server → Einrichten → Server bearbeiten“ speichern.';
  if (needsHostKey(h)) return 'SSH-Serveridentität unter „Server → Einrichten“ prüfen.';
  return '';
}

const systemServices = ['ssh', 'rdp', 'network', 'interactive'];
const sourceEnabled = (h, id) => h.services.includes(id) && checked(h.name, id);
function sourceState(h, id) {
  const enabled = sourceEnabled(h, id);
  const native = systemServices.includes(id);
  const input = native ? 'native' : h.applications?.includes(id) ? 'json' : id;
  const off = h.services.includes(id) ? 'Aus' : 'Erkannt · aus';
  if (state.config.demo) return ['demo', enabled ? 'Beispiel' : off];
  if (h.method === 'collector') {
    if (!enabled) return ['disabled', off];
    const info = state.inventory?.hosts?.[h.name]?.sources?.[input];
    const code = info?.status === 'disabled' ? 'waiting' : info?.status || 'waiting';
    const note = code === 'error'
      ? 'Quelle nicht lesbar. Dateipfad, Protokollformat und Leserechte am Server prüfen.'
      : info?.last_seen
      ? 'Letzter Kontakt · ' + new Date(info.last_seen).toLocaleString('de-DE')
      : 'Der lokale Sammler für ' + service(input) + ' muss auf dem Server laufen.';
    return [code, 'Sammler ' + (statuses[code] || statuses.unknown).toLowerCase(), note];
  }
  const result = h.source_status?.[input];
  const connection = h.connection?.state;
  if (!enabled && (native || connection !== 'online')) return ['disabled', off];
  if (connection === 'error') return ['error', 'SSH-Fehler'];
  if (connection !== 'online') return ['waiting', 'Wartet auf SSH'];
  const prefix = enabled ? '' : 'Aus · ';
  const detail = [result?.message, result?.time && formatTime(result.time)].filter(Boolean).join(' · ');
  switch (result?.state) {
    case 'checking':
      return ['waiting', prefix + 'Prüfung läuft', detail];
    case 'error':
      return ['error', prefix + 'Fehler', detail];
    case 'stale':
      return ['partial', prefix + 'Veraltet', detail];
    case 'ready':
      return ['flow', prefix + 'Lesbar', detail];
    case 'online':
      if (enabled) return ['online', 'Überwacht', detail];
  }
  return enabled ? ['waiting', 'Wartet'] : ['disabled', off];
}

function confirmSource(h, id) {
  const cfg = state.config;
  if (cfg.demo || !(cfg.enabled || cfg.messenger_enabled)) return true;
  return confirm(
    service(id) + ' auf ' + h.name + ' überwachen?\n\n' +
      'Für diesen Server gelten die Alarmregeln. Auffällige Ereignisse können sofort über GroupAlarm gemeldet werden.',
  );
}

async function sourceAction(h, source, operation, button) {
  const enable = operation === 'enable_source';
  if (enable) button.checked = false;
  if (busy || (enable && !confirmSource(h, source))) return;
  busy = button.disabled = true;
  try {
    await request('/api/servers', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Monitor': '1' },
      body: JSON.stringify({ revision: state.config.revision, operation, source, server: { name: h.name } }),
    });
    state = await request('/api/state');
    toast(
      service(source) + ' · ' +
        (!enable ? 'Prüfung angefordert' : h.method === 'ssh'
          ? 'Eingeschaltet. Die Zentrale prüft die Leserechte.'
          : 'Eingeschaltet. Der Sammler muss diese Quelle lokal erlauben.'),
    );
  } catch (err) {
    toast(err.message);
  } finally {
    busy = button.disabled = false;
    render();
    refresh();
  }
}

const serviceQueries = new Map();
function servicePanel(h) {
  const panel = node('section', 'runningServices');
  const heading = node('strong', '', 'Überwachungsquellen');
  const count = node('span', 'minor');
  count.setAttribute('role', 'status');
  const query = node('input');
  query.type = 'search';
  query.value = serviceQueries.get(h.name) || '';
  query.placeholder = 'Dienst oder Quelle suchen …';
  query.setAttribute('aria-label', h.name + ' · Dienste und Quellen durchsuchen');
  const sources = node('ul', 'sourceList');
  sources.setAttribute('aria-label', h.name + ' · Überwachungsquellen');
  const other = node('ul', 'otherServices');
  other.tabIndex = 0;
  other.setAttribute('aria-label', h.name + ' · Dienste ohne Überwachungsquelle');
  const note = node('div', 'minor', 'Weitere Dienste ohne zugeordnete Überwachungsquelle');
  panel.append(heading, count, node('div', 'serviceStatus'), query, sources, note, other);
  query.oninput = () => {
    const term = query.value.trim().toLowerCase();
    if (term) serviceQueries.set(h.name, query.value);
    else serviceQueries.delete(h.name);
    let matches = 0;
    for (const list of [sources, other]) {
      let visible = 0;
      for (const row of list.children) {
        row.hidden = !row.dataset.search.includes(term);
        if (!row.hidden) visible++;
      }
      list.hidden = !visible;
      matches += visible;
    }
    note.hidden = other.hidden;
    count.textContent = term ? matches + ' Treffer' : panel.dataset.count;
  };
  return panel;
}

function sourceRow(h, id, names) {
  const configured = h.services.includes(id);
  const optional = h.method === 'ssh' && !systemServices.includes(id);
  const row = node('li', 'sourceRow');
  row.dataset.source = id;
  row.dataset.search = [service(id), ...names].join(' ').toLowerCase();
  const body = node('div');
  const title = node('div', 'sourceTitle');
  const badge = node('span', 'status');
  badge.setAttribute('role', 'status');
  title.append(node('strong', '', service(id)), badge);
  body.append(title);
  if (names.length) body.append(node('div', 'sourceUnits', names.join(', ')));
  if (id === 'docker')
    body.append(node('div', 'minor', 'Container-Ereignisse wie Start, Stopp und docker exec'));
  if (id === 'docker' && h.platform === 'windows')
    body.append(node('div', 'minor', 'Der Docker-Export muss fortlaufend nach C:\\ProgramData\\SmartPSA\\docker.jsonl schreiben.'));
  if (id === 'docker' && h.platform === 'linux') {
    const help = node('details', 'sourceHelp');
    const download = node('a', 'textAction', 'systemd-Vorlage herunterladen');
    download.href = '/downloads/smart-psa-docker-events.service';
    download.download = 'smart-psa-docker-events.service';
    help.append(node('summary', '', 'Docker ohne zusätzliche Kontorechte einrichten'),
      node('p', '', 'Die IT kann Docker-Ereignisse mit einem eigenen privilegierten Exportdienst nach /var/log/smart-psa/docker.jsonl schreiben. Der Monitor braucht nur Leserechte auf diese Datei. Die Anleitung zur Installation und Logrotation steht in der README.'),
      download);
    if (h.method === 'ssh')
      help.append(node('p', '', 'Fehlt die Exportdatei, versucht die Zentrale die lokale Docker-CLI mit den vorhandenen Rechten. Die Docker-Gruppe gewährt weitreichende Systemrechte.'));
    else
      help.append(node('p', '', 'Bei einer Client-Installation als Systemdienst kann der Assistent den Export vorbereiten. Prüfe, ob smart-psa-docker-events.service läuft. Eine lesbare Datei allein bestätigt keinen laufenden Export.'));
    body.append(help);
  }
  if (id === 'mqtt' && h.method === 'ssh')
    body.append(node('div', 'minor', 'Über SSH wird das Mosquitto-Protokoll gelesen. Für andere Broker den lokalen Sammler mit MQTT-Auditdaten verwenden.'));
  if (id === 'kubernetes' || id === 'keycloak')
    body.append(node('div', 'minor', 'Ein laufender Ereignisexport ist erforderlich.'));
  if (!configured && !h.managed) body.append(node('div', 'minor', 'In policy.json einrichten.'));
  if (!configured && h.managed && h.method === 'collector')
    body.append(node('div', 'minor', 'Diese Quelle auch im lokalen Sammler zulassen.'));
  body.append(node('div', 'sourceMessage'));
  row.append(body);
  if (optional && !sourceEnabled(h, id) && !state.config.demo) {
    const probe = actionButton('Leserechte prüfen', () => sourceAction(h, id, 'probe_source', probe));
    probe.setAttribute('aria-label', h.name + ' · ' + service(id) + ' · Leserechte prüfen');
    row.append(probe);
  }
  const sw = toggle(
    h.name + '/' + id,
    h.name + ' · ' + service(id) + ' überwachen',
    !active(h.name) || !!sshSetup(h),
    !systemServices.includes(id) ? () => confirmSource(h, id) : undefined,
  );
  if (!configured) {
    sw.checked = false;
    sw.onchange = () => sourceAction(h, id, 'enable_source', sw);
  }
  row.append(sw);
  return row;
}

const serviceSnapshots = new WeakMap();
function updateServicePanel(panel, h) {
  const data = h.running_services;
  const ssh = h.method === 'ssh';
  const enabled = h.services.some((s) => checked(h.name, s) && (ssh || systemServices.includes(s)));
  const status = panel.querySelector('.serviceStatus');
  const names = enabled ? data?.names || [] : [];
  const stamp = (value) => (value ? ' · ' + new Date(value).toLocaleString('de-DE') : '');
  const demo = state.config.demo;
  const problems = enabled && data && data.state !== 'ok';
  let text;
  if (!h.collectors.includes('native')) text = 'Die ausgewählten Quellen müssen im lokalen Sammler zugelassen sein.';
  else if (!enabled)
    text = ssh
      ? 'Erkennung pausiert. Server und mindestens eine Quelle einschalten.'
      : 'Erkennung pausiert. Server und mindestens eine Quelle für Systemanmeldungen einschalten.';
  else if (!data) text = demo ? 'Keine Beispieldaten.' : 'Warte auf die erste Abfrage der Systemdienste.';
  else if (problems) {
    text = (data.state === 'error' ? 'Abfrage fehlgeschlagen' : 'Daten veraltet') + stamp(data.time);
    if (data.message) text += ' · ' + data.message;
    if (data.last_success) text += ' · Letzter bekannter Stand' + stamp(data.last_success);
  } else {
    text = (names.length ? 'Letzte Abfrage' : 'Keine laufenden Dienste gemeldet') + stamp(data.time);
    if (!demo) text += ' · Jede Minute';
  }
  status.className = 'serviceStatus ' + (problems ? 'hintTag' : 'minor');
  if (h.collectors.includes('native')) text = 'Laufende Systemdienste · ' + text;
  if (demo && data) text = 'Beispieldaten · ' + text;
  if (status.textContent !== text) status.textContent = text;
  const sources = panel.querySelector('.sourceList');
  const signature = JSON.stringify([names, h.detected_sources]);
  if (serviceSnapshots.get(panel) !== signature) {
    serviceSnapshots.set(panel, signature);
    const groups = new Map(h.services.map((id) => [id, []]));
    const other = panel.querySelector('.otherServices');
    other.replaceChildren();
    for (const name of names) {
      const id = Object.hasOwn(h.detected_sources || {}, name) && h.detected_sources[name];
      if (id) {
        if (!groups.has(id)) groups.set(id, []);
        groups.get(id).push(name);
      } else {
        const row = node('li', '', name);
        row.dataset.search = name.toLowerCase();
        other.append(row);
      }
    }
    const ids = [...groups.keys()].sort((a, b) => Number(sourceEnabled(h, b)) - Number(sourceEnabled(h, a)));
    sources.replaceChildren(...ids.map((id) => sourceRow(h, id, groups.get(id))));
    panel.dataset.count = names.length ? names.length + (names.length === 1 ? ' Dienst erkannt' : ' Dienste erkannt') : '';
    panel.querySelector('input[type="search"]').oninput();
  }
  for (const row of sources.children) {
    const id = row.dataset.source;
    const configured = h.services.includes(id);
    const [code, label, detail] = sourceState(h, id);
    const badge = row.querySelector('.status');
    badge.className = 'status ' + code;
    if (badge.textContent !== label) badge.textContent = label;
    const message = row.querySelector('.sourceMessage');
    if (message.textContent !== (detail || '')) message.textContent = detail || '';
    const probe = row.querySelector('button');
    const checking = ssh && h.source_status?.[id]?.state === 'checking';
    if (probe) {
      probe.disabled = !enabled || h.connection?.state !== 'online' || checking || (!configured && data?.state !== 'ok');
      if (configured) row.querySelector('.switch').disabled = !active(h.name) || !!sshSetup(h) || checking;
    }
    if (!configured) {
      const sw = row.querySelector('.switch');
      sw.disabled = !h.managed || !enabled || demo || data?.state !== 'ok' ||
        (ssh && (checking || h.connection?.state !== 'online'));
    }
  }
}

// Poll status and running services without rebuilding switches and search fields.
function serverSignature(open) {
  const hosts = state.hosts.map(({ connection, running_services, detected_sources, source_status, ...host }) => host);
  return JSON.stringify([open, state.config.demo, state.config.disabled, hosts]);
}
function sshStatus(h) {
  if (state.config.demo) return ['demo', 'Demo · Es wird keine SSH-Verbindung aufgebaut.'];
  const setup = sshSetup(h);
  if (setup) return ['hintTag', setup];
  const c = h.connection;
  if (pendingTests.has(h.name)) return ['', 'SSH-Anmeldung und Leserechte werden geprüft …'];
  if (!active(h.name) && !['tested', 'testing', 'error'].includes(c?.state))
    return ['', 'SSH-Zugang unter „Server → Einrichten“ testen.'];
  if (!c || (active(h.name) && ['tested', 'testing'].includes(c.state)))
    return ['', 'Noch kein SSH-Verbindungsstatus gemeldet.'];
  const stamp = new Date(c.time).toLocaleString('de-DE');
  if (c.state === 'error') return ['error', 'SSH-Fehler · ' + stamp + ' · ' + c.message];
  if (c.state === 'tested')
    return ['ok', 'Zugangstest · ' + stamp + ' · ' + c.message + ' · Überwachung aus'];
  const nativeFailed = h.source_status?.native?.state === 'error';
  return [nativeFailed ? 'error' : c.state === 'online' ? 'ok' : '', c.message + ' · ' + stamp];
}
function updateServerStatus(container) {
  container.querySelectorAll('.server, .accessRow').forEach((row, i) => {
    const h = state.hosts[i];
    const status = state.inventory?.hosts?.[h.name];
    let code = status?.status || 'waiting';
    if (!h.services.some((s) => checked(h.name, s))) code = 'disabled';
    else if (state.config.demo) code = 'demo';
    else if (['error', 'connecting'].includes(h.connection?.state)) code = h.connection.state;
    else if (h.method === 'ssh') {
      const enabled = h.services.filter((s) => sourceEnabled(h, s));
      const states = enabled.map((s) => sourceState(h, s)[0]);
      if (states.every((s) => s === 'online')) code = 'online';
      else if (states.includes('online')) code = 'partial';
      else code = states.includes('error') ? 'error' : 'waiting';
    }
    const badge = row.querySelector('.status');
    badge.className = 'status ' + code;
    badge.textContent = statuses[code] || statuses.unknown;
    if (h.method === 'ssh') {
      const el = row.querySelector('.sshState');
      const [style, text] = sshStatus(h);
      el.className = 'sshState ' + style;
      if (el.textContent !== text) el.textContent = text;
      const test = row.nextElementSibling?.querySelector('.sshTest');
      if (test) {
        test.disabled = testingSSH(h);
        const label = test.disabled ? 'SSH-Zugang wird geprüft …' : 'SSH-Zugang testen';
        if (test.textContent !== label) test.textContent = label;
      }
    }
    const panel = row.nextElementSibling?.querySelector('.runningServices');
    if (panel) updateServicePanel(panel, h);
  });
}
function servers() {
  const container = $('servers');
  const signature = serverSignature(Array.from(opened));
  if (lastHosts === signature) return updateServerStatus(container);
  lastHosts = signature;
  container.replaceChildren();
  $('active').textContent =
    state.hosts.filter((h) => h.services.some((s) => checked(h.name, s))).length +
    ' von ' +
    state.hosts.length +
    ' eingeschaltet';
  if (!state.hosts.length) container.append(empty('Noch keine Server eingerichtet.'));
  for (const [index, h] of state.hosts.entries()) {
    const row = node('div', 'server'),
      btn = node('button', 'machine'),
      expanded = opened.has(h.name);
    const os = node('span', 'os' + (h.platform === 'windows' ? ' win' : ''));
    os.append(icon(h.platform, 20));
    os.title = h.platform;
    const enabled = h.services.filter((s) => checked(h.name, s)).length;
    btn.append(
      os,
      node('strong', '', h.name),
      node(
        'span',
        'meta',
        enabled + (enabled === 1 ? ' Quelle an' : ' Quellen an'),
      ),
      node('span', 'status'),
      icon(expanded ? 'down' : 'next'),
    );
    if (h.method === 'ssh') {
      const detail = node('span', 'sshState');
      detail.id = 'sshState-' + index;
      btn.setAttribute('aria-describedby', detail.id);
      btn.append(detail);
    }
    btn.setAttribute('aria-expanded', expanded);
    btn.setAttribute('aria-label', h.name + ' Dienste');
    btn.onclick = () => {
      expanded ? opened.delete(h.name) : opened.add(h.name);
      servers();
      container.querySelectorAll('.machine')[index]?.focus({ preventScroll: true });
    };
    const setup = sshSetup(h);
    const sw = toggle(h.name, h.name + ' überwachen', !!setup);
    if (setup) sw.title = setup;
    if (h.managed && h.method === 'collector' && !state.config.demo && !h.enrolled) {
      sw.disabled = true;
      sw.title = 'Unter Server zuerst das Zertifikat erstellen';
    }
    row.append(btn, sw);
    container.append(row);
    if (expanded) {
      const body = node('div', 'services');
      body.append(servicePanel(h));
      container.append(body);
    }
  }
  updateServerStatus(container);
}
function kind(entry) {
  if (entry.level === 'ERROR') return ['error', 'Fehler'];
  if (entry.payload || entry.msg.startsWith('GroupAlarm')) return ['flow', 'GroupAlarm'];
  if (entry.suppressed) return ['info', 'Wiederholung'];
  if (entry.risk === 'critical') return ['risk', 'Kritisch'];
  if (entry.risk === 'high' || entry.risk === 'medium') return ['hint', riskLabels[entry.risk]];
  if (entry.previous_failures !== undefined) return ['risk', 'Verstoß'];
  if (entry.review_only || entry.level === 'WARN') return ['hint', 'Prüfhinweis'];
  if (entry.result === 'allowed' || entry.result === 'observed_allowed') return ['ok', 'Freigegeben'];
  if (entry.result === 'failed') return ['info', 'Fehlversuch'];
  if (entry.result === 'ban') return ['info', 'IP-Sperre'];
  if (entry.risk === 'low') return ['info', riskLabels.low];
  return ['info', 'System'];
}
const riskLabels = { low: 'Gering', medium: 'Mittel', high: 'Hoch', critical: 'Kritisch' };
const directoryLabels = { active: 'Aktiv', disabled: 'Deaktiviert', unknown: 'Unbekannt' };
function fact(key, value) {
  switch (key) {
    case 'time':
    case 'time_utc':
      return new Date(value).toLocaleString('de-DE');
    case 'probability':
      return (100 * value).toFixed(2) + ' %';
    case 'route':
      return Object.hasOwn(routeLabels, value) ? routeLabels[value] : value;
    case 'ssh_key':
    case 'ssh_match':
      return typeof value === 'boolean' ? (value ? 'Ja' : 'Nein') : value;
    case 'risk':
      return riskLabels[value] || value;
    case 'directory':
      return directoryLabels[value] || value;
    case 'learned':
      return value ? 'Ja' : 'Nein';
    case 'operation':
      if (value === 'approve') return 'Profile bestätigt';
      if (value === 'discard') return 'Profile gelöscht';
      return value;
    case 'reasons':
      return value.join(' · ');
    default:
      return value;
  }
}
function show(entry) {
  $('detailTitle').textContent = kind(entry)[1];
  const facts = $('facts');
  facts.replaceChildren();
  const labels = {
    host: 'Server',
    time_utc: 'Ereigniszeit',
    service: 'Dienst',
    msg: 'Meldung',
    risk: 'Risiko',
    rule: 'Regelcode',
    route: 'Versandweg nach Regel',
    ssh_key: 'SSH-Benutzerschlüssel',
    sudo_failures: 'sudo-Fehlversuche',
    ssh_match: 'Zuordnung zur SSH-Anmeldung',
    reasons: 'Bewertung',
    learned: 'Profil erkannt',
    directory: 'Verzeichniskonto',
    action: 'Aktion',
    account: 'Konto',
    ip: 'Quelladresse',
    device: 'Gerät',
    scope:
      { mqtt: 'Topic / Filter', docker: 'Container', kubernetes: 'Ressource' }[entry.service] || 'Bereich',
    client_id: 'MQTT-Client-ID',
    result: 'Ergebnis',
    previous_failures: 'Fehlversuche',
    failed_attempts: 'Fehlgeschlagene Anmeldungen',
    protection: 'Schutzdienst',
    model: 'Modell',
    context: 'Kontextlänge',
    operation: 'Vorgang',
    count: 'Anzahl',
    channel: 'Versandweg',
    sequence: 'Abfolge',
    probability: 'Modellwert',
    time: 'Protokolliert',
    event_id: 'Ereignis-ID',
    incident_id: 'Vorgang',
    blocked_by: 'IP-Sperre auf',
    source: 'Quelle',
    status: 'Status',
    error: 'Fehler',
    revision: 'Revision',
  };
  for (const [k, v] of Object.entries(labels)) {
    if (entry[k] == null || entry[k] === '' || entry[k]?.length === 0) continue;
    facts.append(node('dt', '', v), node('dd', '', fact(k, entry[k])));
  }
  const id = entry.incident_id || entry.payload?.incident_id || entry.event_id;
  const previews = new Map();
  if (entry.payload) previews.set(entry.payload.type, entry.payload);
  if (id) {
    for (const { payload } of paused || state.logs) {
      if (payload?.incident_id === id) previews.set(payload.type, payload);
    }
  }
  const output = $('payload');
  output.hidden = !previews.size;
  output.replaceChildren();
  for (const [type, payload] of previews) {
    if (previews.size > 1) output.append(node('strong', '', type));
    output.append(node('pre', '', JSON.stringify(payload, null, 2)));
  }
  $('detail').showModal();
}
const noticeSignatures = new Map();
function notices(entries, level) {
  const critical = level === 'risk';
  const list = $(critical ? 'incidents' : 'warnings');
  const matches = entries.filter((e) => kind(e)[0] === level);
  $(critical ? 'violations' : 'warningCount').textContent = matches.length;
  const recent = matches.slice(0, critical ? 8 : 3);
  const signature = JSON.stringify(recent);
  if (noticeSignatures.get(level) === signature) return;
  noticeSignatures.set(level, signature);
  list.replaceChildren();
  if (!recent.length) {
    list.append(
      empty(
        critical
          ? 'Keine kritischen Ereignisse im aktuellen Protokoll.'
          : 'Keine Prüfhinweise im aktuellen Protokoll.',
      ),
    );
  }
  for (const e of recent) {
    const row = node('button', critical ? 'noticeRow incident' : 'noticeRow warning'),
      sig = node('span', critical ? 'signal' : 'signal hintTag'),
      description = node('span');
    sig.append(icon(critical ? 'shield' : 'info', 19));
    description.append(
      node('strong', '', e.msg),
      node(
        'small',
        '',
        [e.host || 'Zentrale', service(e.service || e.source), e.account, e.ip].filter(Boolean).join(' · '),
      ),
    );
    row.append(sig, description, node('time', '', formatTime(e.time_utc || e.time)));
    row.onclick = () => show(e);
    list.append(row);
  }
}
function logs() {
  const entries = (paused || state.logs).slice().reverse();
  const q = $('query').value.toLowerCase(),
    cat = $('category').value;
  const signature = JSON.stringify([entries, q, cat, page]);
  if (signature === lastLogs) return;
  lastLogs = signature;
  if (page === 'overview') {
    notices(entries, 'risk');
    notices(entries, 'hint');
  }
  const results = entries.filter(
    (e) =>
      (cat === 'all' || kind(e)[0] === cat) &&
      (!q || [...Object.values(e), service(e.service), kind(e)[1]].join(' ').toLowerCase().includes(q)),
  );
  const list = page === 'overview' ? results.slice(0, 7) : results;
  const rows = $('rows');
  rows.replaceChildren();
  for (const e of list) {
    const row = node('button', 'line'),
      [cls, tag] = kind(e);
    const stamp = node('time', '', formatTime(e.time_utc || e.time));
    stamp.title = new Date(e.time_utc || e.time).toLocaleString('de-DE');
    row.append(
      stamp,
      node('span', 'tag ' + (cls === 'hint' ? 'hintTag' : cls), tag),
      node('span', '', e.host || 'Zentrale'),
      node('span', '', service(e.service || e.source)),
      node('span', '', e.msg + (e.status ? ' · ' + statuses[e.status] : '')),
      icon('next', 15),
    );
    row.onclick = () => show(e);
    rows.append(row);
  }
  if (!list.length) rows.append(empty('Keine passenden Ereignisse.'));
  $('shown').textContent =
    (paused ? 'Anzeige pausiert · ' : '') + list.length + ' von ' + results.length + ' Einträgen';
}
const alarmFlow = {
  field: 'endpoint',
  enabled: 'enabled',
  input: 'endpoint',
  toggle: 'send',
  help: 'endpointHelp',
  switchHelp: 'sendHelp',
  status: 'configured',
  clear: 'clear',
  confirm: 'confirm_alarm',
  question: 'Echten Alarmversand über den angegebenen Alarm-Flow aktivieren?',
  remove: 'Gespeichertes Alarmziel entfernen und Alarmversand ausschalten?',
};
const messengerFlow = {
  field: 'messenger_endpoint',
  enabled: 'messenger_enabled',
  input: 'messengerEndpoint',
  toggle: 'messengerSend',
  help: 'messengerHelp',
  switchHelp: 'messengerSendHelp',
  status: 'messengerConfigured',
  clear: 'messengerClear',
  confirm: 'confirm_messenger',
  question: 'Warnungen über den angegebenen Messenger-Flow an den Chatraum senden?',
  remove: 'Messenger-Ziel entfernen und Messenger-Versand ausschalten?',
};
const flows = [alarmFlow, messengerFlow];

function flowStatus(message, retry = false) {
  $('flowMessage').textContent = message;
  $('flowStatus').hidden = !message;
  $('reloadFlows').hidden = !retry;
}

function resetFlows() {
  flowEditor = null;
  $('deliveryFields').disabled = true;
  $('delivery').reset();
  $('result').textContent = '';
  for (const f of flows) {
    $(f.clear).hidden = true;
    $(f.input).value = '';
    $(f.input).removeAttribute('aria-invalid');
    $(f.status).textContent = $(f.help).textContent = $(f.switchHelp).textContent = '';
  }
  flowStatus('');
}

// Load trigger URLs only for the open settings form. A late response must
// never repopulate the fields after navigation or replace an unsaved draft.
async function form() {
  const c = state.config;
  if (flowEditor?.revision === c.revision) return;
  if (flowEditor?.dirty) {
    flowStatus(
      'Die Einstellungen wurden in der Zwischenzeit geändert. Neu laden verwirft deine Eingaben.',
      true,
    );
    return;
  }
  resetFlows();
  $('flowDemo').hidden = !c.demo;
  const editor = { revision: c.revision, config: c };
  flowEditor = editor;
  flowStatus('Flow-Ziele werden geladen …');
  try {
    const targets = await request('/api/groupalarm', { headers: { 'X-Monitor': '1' } });
    if (flowEditor !== editor) return;
    if (targets.revision !== c.revision || flows.some((f) => typeof targets[f.field] !== 'string')) {
      flowStatus('Die Ziele und die übrigen Einstellungen haben einen unterschiedlichen Stand.', true);
      refresh();
      return;
    }
    editor.targets = targets;
    for (const f of flows) {
      $(f.input).value = targets[f.field];
      $(f.toggle).checked = c[f.enabled];
      $(f.clear).hidden = !targets[f.field];
      updateFlow(f);
    }
    $('cooldown').value = c.cooldown;
    $('deliveryFields').disabled = false;
    flowStatus('');
  } catch {
    if (flowEditor === editor) flowStatus('Flow-Ziele konnten nicht geladen werden.', true);
  }
}

$('reloadFlows').onclick = () => {
  resetFlows();
  form();
  refresh();
};

function triggerError(value, relay) {
  if (!value) return '';
  const invalid = relay
    ? 'Vollständigen GroupAlarm-Trigger oder die freigegebene Relay-URL eintragen.'
    : 'Vollständigen HTTPS-Trigger aus dem GroupAlarm-Flow eintragen.';
  try {
    const url = new URL(value);
    if (url.username || url.password || /[#\\\s]/.test(value)) return invalid;
    if (relay && url.origin === new URL(relay).origin) return '';
    const path = /^\/api\/v1\/flows\/trigger\/web\/[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i;
    return url.origin === 'https://app.groupalarm.com' && path.test(url.pathname) ? '' : invalid;
  } catch {
    return invalid;
  }
}

function sameTrigger(a, b) {
  if (!a || !b) return false;
  const alarm = new URL(a);
  const messenger = new URL(b);
  if (alarm.origin !== messenger.origin) return false;
  // A query string cannot turn one stored flow into two different destinations.
  return alarm.hostname === 'app.groupalarm.com'
    ? alarm.pathname.toLowerCase() === messenger.pathname.toLowerCase()
    : alarm.pathname === messenger.pathname;
}

function updateFlow(f) {
  const { config, targets } = flowEditor;
  const value = $(f.input).value.trim();
  const original = targets[f.field];
  const sw = $(f.toggle);
  const error =
    !value && original
      ? 'Gespeicherte URL wieder einfügen oder „' + $(f.clear).textContent.trim() + '“ wählen.'
      : triggerError(value, config.allowed_origin);
  $(f.input).setAttribute('aria-invalid', String(!!error));
  $(f.help).textContent =
    error ||
    (config.allowed_origin
      ? 'Weiteres erlaubtes Ziel · ' + config.allowed_origin
      : 'Nur GroupAlarm-HTTP-Trigger über HTTPS.');
  sw.disabled = config.demo || !value || !!error;
  if (sw.disabled) sw.checked = false;
  const changed = original !== value || sw.checked !== config[f.enabled];
  $(f.status).textContent = changed
    ? 'Nicht gespeichert'
    : sw.checked
      ? 'Aktiv'
      : value
        ? 'Vorschau'
        : 'Kein Ziel';
  $(f.status).className = 'tag ' + (changed ? 'hintTag' : sw.checked ? 'ok' : 'info');
  $(f.switchHelp).textContent = config.demo
    ? 'In der Demo ist der Versand gesperrt.'
    : sw.disabled
      ? 'Für den Versand zuerst eine gültige URL eintragen.'
      : changed
        ? sw.checked
          ? 'Beim Speichern die Aktivierung bestätigen.'
          : 'Für den Versand einschalten. Sonst bleibt der Flow nach dem Speichern in der Vorschau.'
        : sw.checked
          ? 'Der Versand ist eingeschaltet.'
          : 'Für den Versand einschalten und speichern.';
  return error;
}

const routeLabels = {
  local: 'Nur lokal',
  messenger: 'Messenger',
  alarm: 'Alarm',
  both: 'Alarm + Messenger',
};
let ruleEditor;
function addRule(group, rule) {
  const row = node('div', 'alarmRule');
  const description = node('div');
  const change = node('span', 'tag hintTag', 'Geändert');
  description.append(node('strong', '', rule.title), change, node('p', 'minor', rule.description));
  const controls = node('div', 'ruleControls');
  function addControl(field, caption) {
    const label = node('label', '', caption);
    field.setAttribute('aria-label', rule.title + ' · ' + caption);
    label.append(field);
    controls.append(label);
  }
  let threshold;
  if (rule.threshold != null) {
    threshold = node('input');
    threshold.type = 'number';
    threshold.required = true;
    threshold.step = 1;
    if (rule.min != null) threshold.min = rule.min;
    if (rule.max != null) threshold.max = rule.max;
    threshold.value = rule.threshold;
    addControl(threshold, 'Fehlversuche');
  }
  const route = node('select');
  for (const [value, title] of Object.entries(routeLabels)) route.append(new Option(title, value));
  route.value = rule.route;
  addControl(route, 'Versandweg');
  const reset = actionButton('Vorgabe', () => {
    route.value = rule.default_route;
    if (threshold) threshold.value = rule.default_threshold ?? rule.threshold;
    updateRules();
  });
  const defaults = [routeLabels[rule.default_route]];
  if (threshold) defaults.push((rule.default_threshold ?? rule.threshold) + ' Fehlversuche');
  reset.title = 'Auf Vorgabe zurücksetzen · ' + defaults.join(' · ');
  reset.setAttribute('aria-label', rule.title + ' · ' + reset.title);
  controls.append(reset);
  row.append(description, controls);
  group.append(row);
  ruleEditor.rows.set(rule.code, { rule, route, threshold, reset, change });
}
function updateRules() {
  const { rows, revision } = ruleEditor;
  const changes = Object.create(null);
  const warning = rows.get('repeated_login_failures')?.threshold;
  const alarm = rows.get('brute_force')?.threshold;
  const overlap = warning && alarm && warning.valueAsNumber >= alarm.valueAsNumber;
  let error = '';
  for (const [code, { rule, route, threshold, reset, change }] of rows) {
    const patch = { route: route.value };
    if (threshold) {
      patch.threshold = threshold.valueAsNumber;
      const invalid = !threshold.validity.valid || !Number.isInteger(patch.threshold);
      threshold.setAttribute(
        'aria-invalid',
        String(invalid || !!(overlap && (threshold === warning || threshold === alarm))),
      );
      if (invalid && !error) {
        const bounds = [threshold.min && 'ab ' + threshold.min, threshold.max && 'bis ' + threshold.max];
        error = [rule.title + ' · Ganze Zahl', ...bounds, 'eingeben.'].filter(Boolean).join(' ');
      }
    }
    reset.disabled =
      patch.route === rule.default_route &&
      (!threshold || patch.threshold === (rule.default_threshold ?? rule.threshold));
    change.hidden = patch.route === rule.route && (!threshold || patch.threshold === rule.threshold);
    if (!change.hidden) changes[code] = patch;
  }
  if (!error && overlap)
    error = 'Die Warnschwelle für Fehlanmeldungen muss unter der Brute-Force-Schwelle liegen.';
  ruleEditor.changes = changes;
  const count = Object.keys(changes).length;
  ruleEditor.dirty = count > 0;
  const conflict = revision !== state.config.revision;
  $('ruleCount').textContent =
    rows.size + (rows.size === 1 ? ' Regel' : ' Regeln') + ' · ' + count + ' geändert';
  $('ruleResult').textContent = conflict
    ? 'Die Einstellungen wurden zwischenzeitlich geändert. Verwirf den Entwurf, um die aktuellen Regeln zu laden.'
    : error;
  $('saveRules').disabled = !!error || conflict || !count;
  $('discardRules').disabled = !count && !conflict;
}
function renderRules() {
  const { rules, revision } = state.config;
  if (ruleEditor?.revision === revision) return;
  if (ruleEditor?.dirty) return updateRules();
  ruleEditor = { revision, rows: new Map() };
  const fields = $('ruleFields');
  fields.replaceChildren();
  const groups = new Map();
  for (const rule of rules || []) {
    if (!groups.has(rule.group)) {
      const group = node('article', 'card');
      const heading = node('div', 'heading');
      heading.append(node('h2', '', rule.group));
      group.append(heading);
      fields.append(group);
      groups.set(rule.group, group);
    }
    addRule(groups.get(rule.group), rule);
  }
  if (!groups.size) fields.append(empty('Keine Alarmregeln verfügbar.'));
  updateRules();
}
$('ruleFields').oninput = $('ruleFields').onchange = updateRules;
$('discardRules').onclick = () => {
  if (busy || (ruleEditor.dirty && !confirm('Ungespeicherte Änderungen an den Alarmregeln verwerfen?')))
    return;
  ruleEditor = null;
  renderRules();
};
$('ruleForm').onsubmit = async (event) => {
  event.preventDefault();
  if (busy || !ruleEditor) return;
  updateRules();
  if ($('saveRules').disabled) return;
  const { changes, revision } = ruleEditor;
  const c = state.config;
  if (!c.demo && (c.enabled || c.messenger_enabled)) {
    const active = [c.enabled && 'Alarm', c.messenger_enabled && 'Messenger'].filter(Boolean).join(' und ');
    const question =
      'Echter Versand ist aktiv (' +
      active +
      '). Die geänderten Regeln gelten sofort für alle überwachten Server. Künftige Vorfälle können andere oder keine Benachrichtigungen auslösen. Änderungen speichern?';
    if (!confirm(question)) return;
  }
  $('ruleFields').disabled = $('saveRules').disabled = $('discardRules').disabled = true;
  $('ruleResult').textContent = 'Alarmregeln werden gespeichert …';
  const saved = await save({ rules: changes }, revision);
  $('ruleFields').disabled = false;
  if (!saved) {
    updateRules();
    if (!$('ruleResult').textContent)
      $('ruleResult').textContent = 'Speichern fehlgeschlagen. Dein Entwurf bleibt erhalten.';
  }
};

function render() {
  const c = state.config;
  $('mode').hidden = false;
  const channels = [c.enabled ? 'Alarm' : '', c.messenger_enabled ? 'Messenger' : '']
    .filter(Boolean)
    .join(' + ');
  $('mode').textContent = c.demo
    ? 'Beispieldaten · Kein Versand'
    : channels
      ? channels + ' aktiv'
      : 'Vorschaumodus';
  const sources = state.hosts.reduce((sum, h) => sum + h.services.length, 0);
  $('subtitle').textContent = {
    overview:
      'Lokales Netzwerk · ' +
      state.hosts.length +
      ' Server · ' +
      sources +
      (sources === 1 ? ' eingerichtete Quelle' : ' eingerichtete Quellen'),
    network: 'Zugänge einrichten, Prüfverfahren wählen und die Überwachung starten.',
    learning: 'Prüfe, welche Zugriffe auf deinen Servern üblich sind.',
    events: 'Die letzten 300 Meldungen der Zentrale. Einträge öffnen für Details.',
    rules: 'Schwellen und Versandwege für alle überwachten Server festlegen.',
    groupalarm: 'Separate HTTP-Trigger für Alarme und Messenger-Warnungen',
  }[page];
  $('sendState').textContent = channels || 'Vorschau';
  if (page === 'learning') return;
  if (page === 'rules') return renderRules();
  if (page === 'network') accessList();
  else if (page === 'groupalarm') form();
  else {
    if (page === 'overview') servers();
    logs();
  }
}
$('delivery').oninput = () => {
  const { config, targets } = flowEditor;
  flowEditor.dirty =
    Number($('cooldown').value) !== config.cooldown ||
    flows.some(
      (f) => $(f.input).value.trim() !== targets[f.field] || $(f.toggle).checked !== config[f.enabled],
    );
  $('result').textContent = '';
};

for (const f of flows) {
  $(f.input).oninput = () => {
    // A changed target must be deliberately enabled even if the old one was live.
    $(f.toggle).checked =
      $(f.input).value.trim() === flowEditor.targets[f.field] && flowEditor.config[f.enabled];
    updateFlow(f);
  };
  $(f.toggle).onchange = () => updateFlow(f);
  $(f.clear).onclick = () => {
    const warning = flowEditor.dirty ? ' Ungespeicherte Änderungen an diesem Formular werden verworfen.' : '';
    if (confirm(f.remove + warning)) save({ [f.field]: '', [f.enabled]: false }, flowEditor.revision);
  };
}

$('delivery').onsubmit = (event) => {
  event.preventDefault();
  if (busy || !flowEditor?.targets || $('deliveryFields').disabled) return;
  const { config, targets, revision } = flowEditor;
  if (revision !== state.config.revision) {
    $('result').textContent = 'Die Einstellungen haben sich geändert. Bitte neu laden.';
    return;
  }
  const patch = { cooldown: Number($('cooldown').value) };
  for (const f of flows) {
    const error = updateFlow(f);
    if (error) {
      $('result').textContent = error;
      $(f.input).focus();
      return;
    }
    const value = $(f.input).value.trim();
    if (value !== targets[f.field]) patch[f.field] = value;
    patch[f.enabled] = $(f.toggle).checked;
  }
  const alarm = $('endpoint').value.trim(),
    messenger = $('messengerEndpoint').value.trim();
  if (sameTrigger(alarm, messenger)) {
    $('result').textContent = 'Alarm und Messenger benötigen unterschiedliche HTTP-Trigger.';
    $('messengerEndpoint').focus();
    return;
  }
  for (const f of flows) {
    if (patch[f.enabled] && (!config[f.enabled] || f.field in patch)) {
      if (!confirm(f.question)) return;
      if (f.field in patch) patch[f.confirm] = true;
    }
  }
  save(patch, revision);
};
$('close').onclick = () => $('detail').close();
$('pause').onclick = () => {
  if (!state) return;
  paused = paused ? null : state.logs;
  const btn = $('pause');
  btn.replaceChildren(icon(paused ? 'play' : 'pause'));
  btn.classList.toggle('paused', !!paused);
  btn.title = paused ? 'Anzeige fortsetzen' : 'Anzeige pausieren';
  btn.setAttribute('aria-label', btn.title);
  logs();
};
$('query').oninput = $('category').onchange = () => {
  if (state) logs();
};
let serverRevision,
  editing,
  accessOpen,
  accessSignature = '';
const workloadSources = ['mqtt', 'docker', 'kubernetes'];
const actionsByService = {
  mqtt: ['connect', 'subscribe', 'publish'],
  docker: [
    'start',
    'stop',
    'create',
    'destroy',
    'restart',
    'kill',
    'die',
    'oom',
    'pause',
    'unpause',
    'exec_create',
    'exec_start',
    'exec_die',
    'update',
    'rename',
  ],
  kubernetes: ['get', 'list', 'watch', 'create', 'update', 'patch', 'delete', 'deletecollection', 'connect'],
};
const win = () => $('platform').value === 'windows';
const direct = () => $('method').value === 'ssh';
const passwordLogin = () => direct() && !win() && $('sshAuth').value === 'password';
const sameSSHTarget = () =>
  editing?.method === 'ssh' &&
  editing.address === $('address').value.trim() &&
  editing.port === Number($('sshPort').value);
const adaptive = () => $('detection').value === 'adaptive';
const apps = () =>
  $('applications')
    .value.split(/[\s,]+/)
    .filter(Boolean);
function detectionFields() {
  $('sensitivityLabel').hidden = $('adaptiveFields').hidden = $('adaptiveHelp').hidden = !adaptive();
  $('manualHelp').hidden = adaptive();
  $('grantTitle').textContent = adaptive() ? 'Freigaben (optional)' : 'Erlaubte Zugriffe';
  $('resetLearning').hidden = editing?.detection !== 'adaptive';
}
function passwordFields() {
  const field = $('sshPassword');
  const usePassword = passwordLogin();
  const canKeep =
    sameSSHTarget() &&
    (!editing.fingerprint || !!editing.public_ssh === $('publicSSH').checked) &&
    editing.ssh_auth === 'password' &&
    editing.password_set &&
    editing.account === $('account').value.trim();
  field.disabled = $('sshPasswordFields').hidden = !usePassword;
  field.required = usePassword && !state.config.demo && !canKeep;
  if (!usePassword) field.value = '';
  $('sshPasswordHelp').textContent = state.config.demo
    ? 'Nur Testdaten verwenden. Die Demo überträgt und speichert das Passwort nicht.'
    : (canKeep
        ? 'Leer lassen, um das gespeicherte Passwort zu behalten.'
        : 'Passwort für dieses Konto und diesen Server eingeben.') +
      (sameSSHTarget() && editing.fingerprint && !!editing.public_ssh === $('publicSSH').checked
        ? ''
        : ' Nach dem Speichern unter „Einrichten“ die Serveridentität prüfen.');
}
function serverFields() {
  const demo = state.config.demo;
  const usePassword = passwordLogin();
  $('demoMessage').hidden = !demo;
  $('sshFields').disabled = $('sshFields').hidden = !direct();
  $('address').placeholder = $('publicSSH').checked ? 'DNS-Name oder öffentliche IP' : 'DNS-Name oder private IP';
  $('collectorFields').disabled = $('collectorFields').hidden = direct();
  $('sshAuth').disabled = $('sshAuthLabel').hidden = win();
  $('accountLabel').textContent = win() ? 'Windows-Domänenkonto' : 'Linux-Dienstkonto';
  $('account').placeholder = win() ? 'wache\\svc_monitor' : 'svc_monitor';
  $('accountHelp').textContent = usePassword
    ? 'Das Konto benötigt Passwortanmeldung über SSH und Leserechte im systemd-Journal.'
    : (win()
        ? 'Windows benötigt OpenSSH Server mit cmd.exe und Leserechte für das Sicherheitsprotokoll.'
        : 'Das Konto benötigt SSH-Zugriff und Leserechte im systemd-Journal.') +
      ' Die Zentrale erzeugt einen eigenen Schlüssel für diesen Server.';
  passwordFields();
  $('fingerprint').disabled = $('fingerprintLabel').hidden = usePassword;
  $('fingerprintHelp').hidden = $('fingerprintCommand').hidden = usePassword;
  $('fingerprint').required = !demo && !usePassword;
  $('fingerprintHelp').textContent =
    (demo ? 'In der Demo darf das Feld leer bleiben. ' : '') +
    'Direkt am Zielserver prüfen und den SHA256-Wert des Ed25519-Hostschlüssels übernehmen.';
  $('fingerprintCommand').textContent = win()
    ? 'ssh-keygen -lf "%ProgramData%\\ssh\\ssh_host_ed25519_key.pub"'
    : 'ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub';
  $('banTitle').textContent = win() ? 'IPBan' : 'Fail2Ban';
  for (const row of $('grants').children) grantServices(row, row.querySelector('select').value);
}

function editServer(h) {
  if (!state || busy) return;
  editing = h;
  serverRevision = state.config.revision;
  $('serverForm').reset();
  $('editorTitle').textContent = h ? 'Server bearbeiten' : 'Server hinzufügen';
  $('serverError').hidden = true;
  $('alias').disabled = $('platform').disabled = !!h;
  $('alias').value = h?.name || '';
  $('platform').value = h?.platform || 'linux';
  $('method').value = h?.method || 'ssh';
  $('sshAuth').value = h?.ssh_auth === 'password' ? 'password' : 'key';
  $('detection').value = h ? h.detection || 'manual' : 'adaptive';
  $('critical').checked = h?.critical || false;
  $('sensitivity').value = h?.sensitivity || 'normal';
  detectionFields();
  $('address').value = h?.address || '';
  $('publicSSH').checked = !!h?.public_ssh;
  $('sshPort').value = h?.port || 22;
  $('account').value = h?.account || '';
  $('fingerprint').value = h?.fingerprint || '';
  $('nativeInput').checked = !h || h.collectors.includes('native');
  $('banInput').checked = h?.collectors.includes(win() ? 'ipban' : 'fail2ban') || false;
  for (const name of workloadSources) $(name + 'Input').checked = h?.collectors.includes(name) || false;
  $('ssoInput').checked = h?.collectors.includes('keycloak') || false;
  $('applications').value = (h?.applications || []).join(', ');
  $('grants').replaceChildren();
  serverFields();
  for (const g of h?.allow || []) addGrant(g);
  $('serverEditor').showModal();
  $('serverEditor').scrollTop = 0;
}

function grantServices(row, selected) {
  const select = row.querySelector('select'),
    choices = [];
  if (direct() || $('nativeInput').checked)
    choices.push(...(win() ? ['rdp', 'network', 'interactive'] : ['ssh']));
  if (direct() && editing?.method === 'ssh') {
    choices.push(...editing.collectors.filter((id) => id === 'keycloak' || workloadSources.includes(id)));
  } else if (!direct()) {
    if ($('ssoInput').checked) choices.push('keycloak');
    choices.push(...workloadSources.filter((name) => $(name + 'Input').checked), ...apps());
  }
  select.replaceChildren();
  if (!choices.length || (selected && !choices.includes(selected)))
    select.append(new Option('Dienst auswählen', ''));
  for (const value of choices) select.append(new Option(service(value), value));
  if (choices.includes(selected)) select.value = selected;
  select.onchange();
}

function actionButton(text, action, cls = 'textAction') {
  const el = node('button', cls, text);
  el.type = 'button';
  el.onclick = action;
  return el;
}
function addGrant(g = {}) {
  const row = node('div', 'grant');
  function field(caption, name, initial, placeholder, tag = 'input') {
    const label = node('label', '', caption);
    const el = node(tag);
    el.name = name;
    if (tag === 'input') {
      el.value = initial || '';
      el.placeholder = placeholder || '';
    }
    label.append(el);
    return label;
  }
  const pair = (a, b) => {
    const container = node('div', 'pair');
    container.append(a, b);
    return container;
  };
  row.append(
    pair(
      field('Dienst', 'service', '', '', 'select'),
      field('Freigegebenes Konto', 'user', g.user, win() ? 'WACHE\\dienst' : 'dienst'),
    ),
    field('Quellnetze (CIDR, durch Komma getrennt)', 'sources', g.sources?.join(', '), '10.40.0.10/32'),
    pair(
      field('Aktion', 'action', g.action, 'login'),
      field('Bereich (optional)', 'scope', g.scope, 'wache'),
    ),
    field('MQTT-Client-ID (optional)', 'client_id', g.client_id, 'sensor-01'),
    field('Gemeinsame Kennung für mehrere Dienste (optional)', 'principal', g.principal, 'dienst-41'),
    actionButton('Freigabe entfernen', () => row.remove()),
  );
  const lookup = (name) => row.querySelector('[name="' + name + '"]');
  const sel = lookup('service');
  sel.required = lookup('user').required = true;
  sel.onchange = () => {
    const native = ['ssh', 'rdp', 'network', 'interactive'].includes(sel.value);
    const kind = sel.value,
      docker = kind === 'docker',
      mqtt = kind === 'mqtt',
      kube = kind === 'kubernetes';
    function hide(name, yes) {
      const input = lookup(name);
      input.disabled = input.parentElement.hidden = yes;
    }
    hide('sources', docker || kind === 'interactive');
    hide('principal', docker);
    hide('user', docker);
    hide('client_id', !mqtt);
    const src = lookup('sources');
    src.required = native && kind !== 'interactive';
    src.placeholder = native ? '10.40.0.10/32' : 'Optional · leer für alle Netze';
    const old = lookup('action');
    const action = node(Object.hasOwn(actionsByService, kind) ? 'select' : 'input');
    action.name = 'action';
    if (action.tagName === 'SELECT') {
      for (const value of actionsByService[kind]) action.append(new Option(value, value));
      if (actionsByService[kind].includes(old.value)) action.value = old.value;
    } else {
      action.placeholder = 'login';
      action.value = old.value;
    }
    old.replaceWith(action);
    action.required = !native;
    action.parentElement.parentElement.hidden = action.disabled = native;
    const scope = lookup('scope');
    action.onchange = () => {
      const noTopic = mqtt && action.value === 'connect';
      hide('scope', native || noTopic);
      scope.required = docker || kube || (mqtt && !noTopic);
      scope.parentElement.firstChild.textContent = docker
        ? 'Containername'
        : kube
          ? 'Namespace/Ressource/Name/Unterressource'
          : mqtt
            ? action.value === 'subscribe'
              ? 'Exakter Topic-Filter'
              : 'Exaktes Topic'
            : 'Bereich (optional)';
      scope.placeholder = docker
        ? 'leitstelle-api'
        : kube
          ? 'wache/pods/api/exec'
          : mqtt
            ? 'wache/status'
            : 'wache';
    };
    action.onchange();
  };
  grantServices(row, g.service);
  $('grants').append(row);
}
function registration() {
  const r = {
    name: $('alias').value.trim(),
    platform: $('platform').value,
    method: $('method').value,
    collectors: [],
    allow: [],
  };
  if (!editing || editing.detection || adaptive()) r.detection = $('detection').value;
  if (adaptive()) {
    r.sensitivity = $('sensitivity').value;
    r.critical = $('critical').checked;
  }
  if (direct()) {
    r.collectors = editing?.method === 'ssh' ? [...editing.collectors] : ['native'];
    Object.assign(r, {
      address: $('address').value.trim(),
      port: Number($('sshPort').value),
      account: $('account').value.trim(),
    });
    if ($('publicSSH').checked) r.public_ssh = true;
    if (passwordLogin()) {
      r.ssh_auth = 'password';
      if (sameSSHTarget() && editing.fingerprint && !!editing.public_ssh === !!r.public_ssh)
        r.fingerprint = editing.fingerprint;
    } else r.fingerprint = $('fingerprint').value.trim();
  } else {
    if ($('nativeInput').checked) r.collectors.push('native');
    if ($('banInput').checked) r.collectors.push(win() ? 'ipban' : 'fail2ban');
    if ($('ssoInput').checked) r.collectors.push('keycloak');
    r.collectors.push(...workloadSources.filter((name) => $(name + 'Input').checked));
    if (apps().length) {
      r.collectors.push('json');
      r.applications = apps();
    }
    if (!r.collectors.length) throw Error('Bitte eine Quelle für den Sammler auswählen.');
  }
  for (const row of $('grants').children) {
    const g = {};
    for (const el of row.querySelectorAll('input,select')) {
      const value =
        g.service === 'mqtt' && ['scope', 'client_id'].includes(el.name) ? el.value : el.value.trim();
      if (el.disabled || !value) continue;
      g[el.name] = el.name === 'sources' ? value.split(/[\s,]+/).filter(Boolean) : value;
    }
    r.allow.push(g);
  }
  return r;
}

async function changeServer(operation, server, revision = state.config.revision, password) {
  if (busy) throw Error('Eine Änderung wird noch gespeichert.');
  busy = true;
  try {
    const resp = await fetch('/api/servers', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Monitor': '1' },
      body: JSON.stringify({ revision, operation, server, password }),
    });
    if (!resp.ok) throw Error((await resp.json()).error || 'Server konnte nicht gespeichert werden.');
    if (operation === 'enroll') {
      const a = node('a');
      a.href = URL.createObjectURL(await resp.blob());
      a.download = 'identity-' + server.name + '.zip';
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 30000);
    }
    accessOpen = operation === 'remove' ? null : server.name;
    accessSignature = lastHosts = '';
    state = await request('/api/state');
    if (location.hash !== '#network') location.hash = 'network';
    else render();
    toast(
      operation === 'remove'
        ? 'Server entfernt'
        : operation === 'enroll'
          ? 'Zertifikat ausgestellt. ZIP geschützt übertragen.'
          : operation === 'pin'
            ? 'Serveridentität bestätigt. Du kannst den Zugang jetzt testen oder die Überwachung einschalten.'
            : 'Gespeichert · Überwachung ausgeschaltet',
    );
  } finally {
    busy = false;
  }
}
async function identifyServer(h, button) {
  if (busy || !needsHostKey(h)) return;
  const revision = state.config.revision;
  busy = button.disabled = true;
  button.textContent = 'Serveridentität wird abgerufen …';
  try {
    const { fingerprint } = await request('/api/servers', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Monitor': '1' },
      body: JSON.stringify({ revision, operation: 'identify', server: { name: h.name } }),
    });
    if (!button.isConnected || page !== 'network') return;
    if (!fingerprint) throw Error('Der Server hat keinen Fingerabdruck geliefert.');
    if (
      confirm(
        'SSH-Hostschlüssel von ' +
          h.address +
          ' (Port ' +
          h.port +
          ')\n\n' +
          fingerprint +
          '\n\nStimmt der Fingerabdruck mit dem unabhängig am Server geprüften Wert überein? Mit OK bestätigst du diese Serveridentität.',
      )
    ) {
      busy = false;
      await changeServer('pin', { name: h.name, fingerprint }, revision);
    }
  } catch (err) {
    toast(err.message);
  } finally {
    busy = button.disabled = false;
    button.textContent = 'Serveridentität prüfen';
  }
}
async function testSSH(name) {
  const h = state.hosts.find((host) => host.name === name);
  if (busy || !h || !canTestSSH(h) || testingSSH(h)) return;
  const revision = state.config.revision;
  pendingTests.add(name);
  accessList();
  try {
    const result = await request('/api/servers', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Monitor': '1' },
      body: JSON.stringify({ revision, operation: 'test', server: { name } }),
    });
    if (state.config.revision !== revision) return;
    const current = state.hosts.find((host) => host.name === name);
    if (current) current.connection = result;
    toast(name + ' · ' + result.message);
  } catch (err) {
    toast(err.message);
  } finally {
    pendingTests.delete(name);
    if (page === 'network' || page === 'overview') render();
    refresh();
  }
}
function accessList() {
  const demo = state.config.demo;
  const list = $('accessList');
  const sig = serverSignature(accessOpen) + '|' + (state.collector_address || '');
  if (sig === accessSignature) return updateServerStatus(list);
  accessSignature = sig;
  list.replaceChildren();
  $('networkHelp').textContent = demo
    ? 'Demo mit Beispieldaten. Es werden keine Server kontaktiert oder Schlüssel ausgegeben. Änderungen gelten bis zum Neustart.'
    : 'Unter „Einrichten“ kannst du einzelne Quellen schalten. Neue und bearbeitete Server starten ausgeschaltet.';
  if (!state.hosts.length) list.append(empty('Noch keine Server eingerichtet.'));
  for (const h of state.hosts) {
    const row = node('div', 'accessRow');
    const os = node('span', 'os' + (h.platform === 'windows' ? ' win' : ''));
    os.append(icon(h.platform, 20));
    const title = node('div'),
      info = node('div', 'accessInfo'),
      isSSH = h.method === 'ssh';
    const method = isSSH
      ? (h.public_ssh ? 'Öffentliches SSH-Ziel · ' : 'SSH · ') +
        h.address +
        ' · Port ' +
        h.port +
        ' · ' +
        h.account +
        (h.ssh_auth === 'password' ? ' · Passwort' : '')
      : 'Sammler · ' + h.collectors.map(service).join(', ');
    title.append(
      node('strong', '', h.name),
      node('small', '', (h.platform === 'windows' ? 'Windows Server' : 'Linux') + ' · ' + method),
    );
    if (isSSH) title.append(node('span', 'sshState'));
    if (h.detection === 'adaptive') {
      const link = node('a', 'textAction', 'Verhaltensanalyse');
      link.href = '#learning';
      const mode = node('small');
      mode.append(link, h.critical ? ' · Kritisches System' : '');
      title.append(mode);
    } else title.append(node('small', '', 'Manuelle Freigaben'));
    const actions = node('div', 'accessActions');
    actions.append(node('span', 'status'));
    const exp = accessOpen === h.name;
    const native = h.collectors.includes('native');
    if (!h.managed) title.append(node('small', '', 'policy.json'));
    if (h.managed || native) {
      const details = actionButton(exp ? 'Schließen' : h.managed ? 'Einrichten' : 'Systemdienste', () => {
        accessOpen = exp ? null : h.name;
        accessList();
      });
      details.setAttribute('aria-expanded', exp);
      details.setAttribute('aria-label', h.name + (h.managed ? ' einrichten' : ' Systemdienste'));
      actions.append(details);
    }
    const setup = sshSetup(h);
    const sw = toggle(h.name, h.name + ' aktivieren', !!setup);
    if (setup) sw.title = setup;
    if (h.managed && !demo && !isSSH && !h.enrolled && !active(h.name)) sw.disabled = true;
    actions.append(sw);
    row.append(os, title, actions);
    list.append(row);
    if (!exp || (!h.managed && !native)) continue;
    list.append(info);
    info.append(servicePanel(h));
    if (!h.managed) continue;
    if (isSSH && h.ssh_auth === 'password') {
      info.append(node('strong', '', 'SSH mit Benutzername und Passwort'));
      if (demo) {
        info.append(node('p', '', 'Die Demo speichert kein Passwort und ruft keine Serveridentität ab.'));
      } else if (needsPassword(h)) {
        info.append(
          node(
            'p',
            '',
            'Öffne „Server bearbeiten“ und speichere das Passwort des Dienstkontos. Prüfe danach hier die Serveridentität.',
          ),
        );
      } else if (needsHostKey(h)) {
        const check = actionButton('Serveridentität prüfen', () => identifyServer(h, check), 'primary');
        info.append(
          node(
            'p',
            '',
            'Die Zentrale ruft den Hostschlüssel ohne Anmeldung ab. Vergleiche den Fingerabdruck über einen unabhängigen Zugang zum Server. Erst nach Bestätigung kannst du den Zugang testen oder die Überwachung einschalten.',
          ),
          node('code', '', 'ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub'),
          check,
        );
      } else {
        info.append(
          node('p', '', 'Bestätigter SSH-Hostschlüssel · ' + h.fingerprint),
          node(
            'p',
            '',
            'Bei einem Schlüsselwechsel zunächst die Ursache klären. Nach einem bestätigten Wechsel den Server entfernen und neu anlegen. Dabei werden seine Lernprofile gelöscht.',
          ),
        );
      }
    } else if (isSSH) {
      info.append(node('strong', '', 'Öffentlicher SSH-Anmeldeschlüssel der Zentrale'));
      info.append(
        node(
          'p',
          '',
          demo
            ? 'Im regulären Betrieb erscheint hier der öffentliche Schlüssel des Dienstkontos.'
            : 'Der Fingerabdruck prüft den Server. Für die Anmeldung die folgende öffentliche Schlüsselzeile beim Dienstkonto in .ssh/authorized_keys hinterlegen.',
        ),
      );
      if (h.public_key) {
        info.append(node('code', '', h.public_key));
        info.append(actionButton('Anmeldeschlüssel kopieren', async () => {
          try {
            await navigator.clipboard.writeText(h.public_key);
            toast('Öffentlicher Anmeldeschlüssel kopiert');
          } catch {
            toast('Bitte die vollständige Schlüsselzeile markieren und kopieren.');
          }
        }));
      }
      if (h.fingerprint) info.append(node('p', '', 'Geprüfter Hostschlüssel · ' + h.fingerprint));
    } else {
      info.append(node('strong', '', 'Client einrichten'));
      info.append(
        node(
          'p',
          '',
          demo
            ? 'Im regulären Betrieb kannst du hier ein Zertifikat für diesen Server erstellen.'
            : 'Das Zertifikat-ZIP enthält den privaten Schlüssel für ' + h.name + '. Geschützt auf diesen Rechner übertragen und beim Installieren ungeöffnet auswählen. Eine erneute Ausstellung macht das bisherige Zertifikat ungültig.',
        ),
      );
      if (!demo) {
        info.append(
          actionButton(
            h.enrolled ? 'Zertifikat erneuern und herunterladen' : 'Zertifikat erstellen und herunterladen',
            () => {
              if (h.enrolled && !confirm('Bisheriges Zertifikat widerrufen und diesen Server ausschalten?'))
                return;
              changeServer('enroll', { name: h.name }).catch((err) => toast(err.message));
            },
          ),
        );
      }
      const binary = h.platform === 'windows' ? '.\\monitor.exe' : './monitor';
      const address = state.collector_address;
      if (!demo && !address) {
        info.append(node('p', '', 'Keine passende Client-Adresse verfügbar. Die Zentrale braucht eine erreichbare Empfangsadresse im Serverzertifikat. Bei 127.0.0.1 können sich nur lokale Prozesse verbinden.'));
      }
      if (address) info.append(node('strong', '', 'Serveradresse für Clients'), node('code', '', address));
      info.append(
        node('p', '', 'Auf dem Zielrechner als Administrator installieren. „Client“ wählen und Serveradresse sowie ZIP-Pfad eingeben. Für ein eigenes Dienstkonto die Option 1 wählen.'),
        node('code', '', (h.platform === 'windows' ? '' : 'sudo ') + binary + ' install'),
        node('p', '', 'Mit „auto“ stehen alle unterstützten Quellen zur Verfügung. Für eine lokale Begrenzung nur die gewünschten Kürzel angeben. Hier ausgewählt sind ' + h.collectors.join(', ') + '.'),
        node('p', '', 'Den Dienst wie im Assistenten angegeben starten. Dann hier die Überwachung einschalten und die Quellen prüfen. Für Docker muss der Ereignisexport laufen.'),
      );
    }
    info.append(
      node(
        'p',
        '',
        h.detection === 'adaptive'
          ? 'Einzelne Freigaben sind optional. Profile prüfst du unter „Lernen“.'
          : h.allow.length
            ? h.allow.length +
              (h.allow.length === 1 ? ' Freigabe' : ' Freigaben') +
              ' · Vor dem Einschalten die erlaubten Konten und Quellnetze prüfen.'
            : 'Ohne Freigaben gilt jede erfolgreiche Anmeldung als Verstoß.',
      ),
    );
    const controls = node('div', 'actions');
    if (canTestSSH(h)) {
      info.append(
        node(
          'p',
          '',
          'Der Test prüft einmalig die SSH-Anmeldung und die Leserechte für das Systemprotokoll. Die Überwachung bleibt aus.',
        ),
      );
      controls.append(actionButton('SSH-Zugang testen', () => testSSH(h.name), 'primary sshTest'));
    }
    controls.append(
      actionButton('Server bearbeiten', () => editServer(h)),
      actionButton(
        'Entfernen',
        () => {
          if (
            confirm(
              h.name +
                ' aus der Überwachung entfernen? ' +
                (h.detection === 'adaptive' ? 'Die Lernprofile dieses Servers werden gelöscht. ' : '') +
                (h.ssh_auth === 'password'
                  ? 'Das Dienstkonto auf dem Zielserver bleibt bestehen.'
                  : isSSH
                    ? 'Den öffentlichen Schlüssel anschließend auf dem Zielserver entfernen.'
                    : 'Das Sammlerzertifikat wird ungültig.'),
            )
          )
            changeServer('remove', { name: h.name }).catch((err) => toast(err.message));
        },
        'danger',
      ),
    );
    info.append(controls);
  }
  updateServerStatus(list);
}

function closeEditor() {
  $('sshPassword').value = '';
  $('serverEditor').close();
}
for (const el of document.querySelectorAll('.addServer')) el.onclick = () => editServer();
$('cancelServer').onclick = $('discardServer').onclick = closeEditor;
$('serverEditor').oncancel = () => ($('sshPassword').value = '');
$('addGrant').onclick = () => addGrant();
$('detection').onchange = detectionFields;
$('publicSSH').onchange = () => {
  $('fingerprint').value = '';
  serverFields();
};
for (const id of ['account', 'address', 'sshPort']) {
  $(id).oninput = () => {
    $('sshPassword').value = '';
    passwordFields();
  };
}
for (const id of [
  'platform',
  'method',
  'sshAuth',
  'nativeInput',
  'ssoInput',
  'applications',
  ...workloadSources.map((name) => name + 'Input'),
])
  $(id).onchange = serverFields;
$('serverForm').onsubmit = async (e) => {
  e.preventDefault();
  $('serverError').hidden = true;
  $('saveServer').disabled = true;
  try {
    const server = registration();
    if (
      editing?.detection === 'adaptive' &&
      ['detection', 'method', 'address', 'port', 'fingerprint', 'public_ssh'].some(
        (key) => (editing[key] || '') !== (server[key] || ''),
      ) &&
      !confirm('Diese Änderung löscht die Lernprofile dieses Servers. Trotzdem speichern?')
    )
      return;
    const password = passwordLogin() && !state.config.demo ? $('sshPassword').value || undefined : undefined;
    await changeServer(editing ? 'update' : 'create', server, serverRevision, password);
    closeEditor();
  } catch (err) {
    $('serverError').hidden = false;
    $('serverError').textContent = err.message;
  } finally {
    $('saveServer').disabled = false;
  }
};

// A review uses one snapshot. Polling would reorder the rows during selection.
let profiles = [],
  profileOffset = 0;
const pageSize = 25;
const sensitivityLabels = { low: 'niedrig', normal: 'normal', high: 'hoch' };
function learningHosts(data) {
  const list = $('learningHosts');
  const previous = $('profileHost').value;
  $('profileHost').replaceChildren(new Option('Alle Server', ''));
  list.replaceChildren();
  if (!data.hosts?.length) list.append(empty('Für keinen Server ist die Verhaltensanalyse aktiviert.'));
  for (const host of data.hosts || []) {
    $('profileHost').append(new Option(host.name, host.name, false, host.name === previous));
    const row = node('div', 'learningHost');
    const heading = node('div', 'sendSwitch');
    heading.append(
      node('strong', '', host.name),
      node(
        'span',
        'tag ' + (host.days === 30 ? 'ok' : 'flow'),
        host.days === 30
          ? 'Lernphase beendet'
          : host.started
            ? host.days + ' von 30 Tagen'
            : 'Wartet auf Daten',
      ),
    );
    const bar = node('progress');
    bar.max = 30;
    bar.value = host.days;
    bar.setAttribute('aria-label', 'Lernphase auf ' + host.name);
    const details = [
      host.critical ? 'Kritisches System' : '',
      'Empfindlichkeit ' + (sensitivityLabels[host.sensitivity] || 'normal'),
      host.started ? 'seit ' + new Date(host.started).toLocaleDateString('de-DE') : '',
      host.pending + ' zu prüfen',
      host.approved + ' bestätigt',
    ];
    row.append(heading, bar, node('div', 'minor', details.filter(Boolean).join(' · ')));
    list.append(row);
  }
  $('learningSources').replaceChildren(
    node('div', '', data.model ? 'Modell · ' + data.model : 'Kein Sequenzmodell geladen'),
    node(
      'div',
      '',
      data.directory ? 'Kontenverzeichnis eingerichtet' : 'Kein Kontenverzeichnis eingerichtet',
    ),
  );
}
function selectedIDs() {
  return Array.from($('profiles').querySelectorAll('input:checked'), (el) => el.value);
}
function selection() {
  const selected = selectedIDs().length;
  const total = $('profiles').querySelectorAll('input').length;
  $('selectedCount').textContent = selected + ' ausgewählt';
  $('approveProfiles').disabled = $('discardProfiles').disabled = !selected;
  $('selectProfiles').disabled = !total;
  $('selectProfiles').checked = total > 0 && selected === total;
  $('selectProfiles').indeterminate = selected > 0 && selected < total;
}
function profileRow(p) {
  const row = node('label', 'profileRow');
  const box = node('input');
  box.type = 'checkbox';
  box.value = p.id;
  const cell = (main, ...details) => {
    const field = node('span');
    field.append(node('strong', '', main));
    for (const detail of details) if (detail) field.append(node('small', '', detail));
    return field;
  };
  row.append(
    box,
    cell(
      p.user || 'Ohne Konto',
      p.host,
      p.device && 'Gerät · ' + p.device,
      p.client_id && 'Client · ' + p.client_id,
    ),
    cell(service(p.service) + ' · ' + p.action, p.scope),
    cell(p.network || 'Ohne Quellnetz', p.period),
    cell(
      p.count + ' × an ' + p.days + (p.days === 1 ? ' Tag' : ' Tagen'),
      'Zuletzt ' + new Date(p.last).toLocaleString('de-DE', { dateStyle: 'short', timeStyle: 'short' }),
    ),
  );
  return row;
}
function listProfiles(offset = 0) {
  const host = $('profileHost').value;
  const approved = $('profileStatus').value === 'approved';
  const query = $('profileQuery').value.toLowerCase().trim();
  const rows = profiles.filter(
    (p) =>
      !!p.approved === approved &&
      (!host || p.host === host) &&
      (!query ||
        [p.user, p.host, p.device, p.client_id, service(p.service), p.action, p.scope, p.network, p.period]
          .join(' ')
          .toLowerCase()
          .includes(query)),
  );
  profileOffset = Math.min(offset, Math.floor(Math.max(0, rows.length - 1) / pageSize) * pageSize);
  const end = Math.min(profileOffset + pageSize, rows.length);
  $('profiles').replaceChildren(...rows.slice(profileOffset, end).map(profileRow));
  if (!rows.length)
    $('profiles').append(
      empty(
        query || host
          ? 'Keine passenden Profile.'
          : approved
            ? 'Noch keine Profile bestätigt.'
            : 'Keine Profile zur Prüfung offen.',
      ),
    );
  $('profileCount').textContent = rows.length ? profileOffset + 1 + '–' + end + ' von ' + rows.length : '';
  $('previousProfiles').disabled = profileOffset === 0;
  $('nextProfiles').disabled = end === rows.length;
  $('previousProfiles').parentElement.hidden = rows.length <= pageSize;
  $('discardProfiles').textContent = approved ? 'Profile löschen' : 'Verwerfen';
  $('approveProfiles').hidden = approved;
  selection();
}
async function loadLearning(operation) {
  if ($('refreshLearning').disabled) return;
  let options;
  if (operation) {
    const ids = selectedIDs();
    if (!ids.length) return;
    const prompt =
      operation === 'approve'
        ? 'Alle ausgewählten Muster wurden geprüft und sollen als übliches Verhalten gelten?'
        : 'Ausgewählte Profile löschen? Künftige Beobachtungen können erneut zur Prüfung erscheinen.';
    if (!confirm(prompt)) return;
    options = {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Monitor': '1' },
      body: JSON.stringify({ operation, ids }),
    };
  }
  $('refreshLearning').disabled = $('review').inert = true;
  $('learningResult').textContent = 'Lernprofile werden aktualisiert …';
  try {
    const data = await request('/api/learning', options);
    learningHosts(data);
    profiles = data.profiles || [];
    listProfiles(operation ? profileOffset : 0);
    $('review').hidden = !data.hosts?.length;
    $('learningResult').textContent =
      'Stand ' + formatTime(Date.now()) + ' Uhr · Beim Aktualisieren wird die Auswahl aufgehoben.';
    if (operation) toast(operation === 'approve' ? 'Profile bestätigt' : 'Profile gelöscht');
  } catch (err) {
    $('learningResult').textContent = 'Lernprofile konnten nicht aktualisiert werden. ' + err.message;
    $('learningHosts').replaceChildren();
    $('learningSources').replaceChildren();
    $('review').hidden = true;
    if (operation) toast(err.message);
  } finally {
    $('refreshLearning').disabled = $('review').inert = false;
  }
}
$('profiles').onchange = selection;
$('selectProfiles').onchange = () => {
  for (const el of $('profiles').querySelectorAll('input')) el.checked = $('selectProfiles').checked;
  selection();
};
$('profileQuery').oninput = $('profileHost').onchange = $('profileStatus').onchange = () => listProfiles();
function moveProfiles(step) {
  listProfiles(profileOffset + step * pageSize);
  $('selectProfiles').focus({ preventScroll: true });
  $('review').scrollIntoView();
}
$('previousProfiles').onclick = () => moveProfiles(-1);
$('nextProfiles').onclick = () => moveProfiles(1);
$('refreshLearning').onclick = () => loadLearning();
$('approveProfiles').onclick = () => loadLearning('approve');
$('discardProfiles').onclick = () => loadLearning('discard');

window.addEventListener('hashchange', route);
route();
refresh();
setInterval(refresh, 3000);
