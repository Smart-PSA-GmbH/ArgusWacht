// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

'use strict';
const $ = (id) => document.getElementById(id);
const paths = {
  radio: 'M2 12h4l3-9 5 18 3-9h5',
  phone: 'M7 2h10a2 2 0 0 1 2 2v16a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2zM10 5h4M11 19h2',
  chat: 'M3 4h18v13H9l-6 4zM7 9h10M7 13h7',
  grid: 'M3 3h7v7H3z M14 3h7v7h-7z M3 14h7v7H3z M14 14h7v7h-7z',
  cloud: 'M6 19a5 5 0 0 1-.7-9.95A7 7 0 0 1 19 10a4.5 4.5 0 0 1-1 9z',
  log: 'M8 6h13M8 12h13M8 18h13M3 6h.5M3 12h.5M3 18h.5',
  bell: 'M19 11a7 7 0 0 0-14 0c0 3-1 5-2 6h18c-1-1-2-3-2-6M10 21h4M12 2v2',
  server: 'M3 3h18v7H3zM3 14h18v7H3zM6 6.5h2M6 17.5h2',
  learn: 'M3 19V5M3 19h18M6 14l4-5 4 3 6-7M16 5h4v4',
  history: 'M3 4v5h5M3 9a9 9 0 1 1 0 6M12 7v5l3 2',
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
  server: 'Serverkontakt',
  provider: 'Anbieterstatus',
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
  nginx: 'Nginx',
  apache: 'Apache HTTP Server',
  php: 'PHP',
  java: 'Java',
  javascript: 'JavaScript',
  html: 'HTML',
  native: 'System',
  json: 'Anwendungen',
};
const service = (s) => (Object.hasOwn(serviceNames, s) ? serviceNames[s] : s?.startsWith('unit.') ? s.slice(5) : s || '–');
const statuses = {
  operational: 'In Betrieb',
  degraded: 'Eingeschränkt',
  outage: 'Ausfall gemeldet',
  maintenance: 'Wartung',
  recovered: 'Wieder in Betrieb',
  online: 'Online',
  partial: 'Teilweise',
  missing: 'Fehlt',
  waiting: 'Wartet',
  offline: 'Offline',
  escalated: 'Eskalation',
  disabled: 'Aus',
  error: 'Fehler',
  connecting: 'Verbindet',
  demo: 'Demo',
  unknown: 'Unbekannt',
};
const titles = {
  users: 'Benutzerkonto',
  network: 'Server & Zugänge',
  providers: 'Anbieterstatus',
  spectrum: 'Funkspektrum',
  overview: 'Systemüberwachung',
  learning: 'Lokale Verhaltensanalyse',
  events: 'Ereignisse',
  incidents: 'Sicherheitsvorfälle',
  rules: 'Alarmregeln',
  groupalarm: 'Benachrichtigung',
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
// All requests and state keys use the immutable ID. Resolve names only for display.
const serverNames = new Map();
const serverLabel = (id) => serverNames.get(id) || id;
const serverWithID = (id) => serverNames.has(id) ? serverNames.get(id) + ' (' + id + ')' : id;
const active = (key) => !state.config.disabled.includes(key);
const checked = (host, s) => active(host) && active(host + '/' + s);
const needsPassword = (h) => !state.config.demo && h.ssh_auth === 'password' && !h.password_set;
const needsHostKey = (h) =>
  !state.config.demo && h.ssh_auth === 'password' && h.password_set && !h.fingerprint;
const canTestSSH = (h) =>
  !state.config.demo && h.method === 'ssh' && !!h.fingerprint && !needsPassword(h) && !active(h.name);
const testingSSH = (h) => pendingTests.has(h.name) || h.connection?.state === 'testing';
const empty = (text) => node('div', 'empty', text);
const viewer = () => state?.user?.role === 'viewer';
const owner = () => state?.user?.role === 'owner';
const roleNames = { owner: 'Owner', admin: 'Administrator', viewer: 'Nur lesen' };
const roleRights = {
  owner: 'Du kannst die Zentrale einrichten und Benutzerkonten verwalten.',
  admin: 'Du kannst die Zentrale einrichten. Benutzerkonten verwaltet der Owner.',
  viewer: 'Du kannst Messwerte, Ereignisse und Regeln ansehen und dein eigenes Passwort ändern.',
};
const readPaths = new Set(['/api/state', '/api/spectrum', '/api/providers', '/api/learning', '/api/incidents', '/api/users']);
let leaving = false;
function restartSession(logout = false) {
  if (leaving) return;
  leaving = true;
  document.body.hidden = true;
  for (const dialog of document.querySelectorAll('dialog[open]')) dialog.close();
  $('userForm').reset();
  watchClientRequests(false);
  if (logout) history.replaceState(null, '', '/');
  location.reload();
}
function toast(text) {
  $('toast').textContent = text;
  $('toast').hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => ($('toast').hidden = true), 3500);
}
function route() {
  if (!state) return;
  const p = location.hash.slice(1);
  page = Object.hasOwn(titles, p) ? p : 'overview';
  if ((viewer() && ['network', 'groupalarm'].includes(page)) || (page === 'users' && !state.user)) {
    page = 'overview';
    history.replaceState(null, '', '#overview');
  }
  $('users').hidden = page !== 'users';
  personalAccess.sync();
  accounts.sync();
  $('pageTitle').textContent = titles[page];
  document.title = titles[page] + ' · ArgusWacht';
  $('overview').hidden = page !== 'overview';
  $('groupalarm').hidden = page !== 'groupalarm';
  $('network').hidden = page !== 'network';
  if (!$('updateClients').hasAttribute('aria-busy')) updateRequest?.abort();
  nextUpdateCheck = 0;
  $('providers').hidden = page !== 'providers';
  $('spectrum').hidden = page !== 'spectrum';
  spectrum.sync();
  $('rules').hidden = page !== 'rules';
  $('learning').hidden = page !== 'learning';
  $('incidents').hidden = page !== 'incidents';
  $('events').hidden = page !== 'overview' && page !== 'events';
  $('seeAll').hidden = page !== 'overview';
  document.querySelectorAll('nav a, #userLink').forEach((a) => {
    if (['#network', '#groupalarm'].includes(a.hash)) a.hidden = viewer();
    const active = a.hash === '#' + page;
    a.classList.toggle('active', active);
    if (active) a.setAttribute('aria-current', 'page');
    else a.removeAttribute('aria-current');
  });
  if (page === 'learning') {
    loadLearning();
    loadAI();
    loadGPU();
  } else {
    clearTimeout(aiTimer);
    clearTimeout(gpuTimer);
  }
  if (page === 'providers') loadProviders();
  else if (!$('providerList').hasAttribute('aria-busy')) providerRequest?.abort();
  if (page === 'incidents') loadIncidents();
  else stopIncidents();
  $('clock').hidden = ['learning', 'incidents', 'providers', 'spectrum', 'users'].includes(page);
  lastLogs = '';
  resetFlows();
  resetMobile();
  render();
  window.scrollTo(0, 0);
}
async function apiFetch(path, options = {}) {
  if (leaving) throw Error('Die Sitzung wird beendet.');
  if (viewer()) {
    const method = options.method || 'GET';
    const read = method === 'GET' && readPaths.has(path.split('?')[0]);
    const change = method === 'POST' && path === '/api/users' && JSON.parse(options.body);
    const account = (method === 'POST' && path === '/api/logout') ||
      (change && change.operation === 'password' && change.username === state.user.username);
    const ownAccess = (method === 'GET' && ['/api/v1/tokens', '/api/v1/app/devices'].includes(path)) ||
      (method === 'POST' && ['/api/v1/tokens', '/api/v1/app/invite', '/api/v1/app/revoke'].includes(path)) ||
      (method === 'DELETE' && path.startsWith('/api/v1/tokens/'));
    if (!read && !account && !ownAccess) throw Error('Dein Konto hat nur Leserechte.');
  }
  if (options.method === 'POST' || options.method === 'DELETE') {
    // WebKit can send Origin: null under no-referrer. Keep the path private.
    options = { ...options, mode: 'same-origin', redirect: 'error', referrerPolicy: 'origin' };
  }
  const response = await fetch(path, { cache: 'no-store', ...options });
  if (response.status === 401) {
    restartSession();
    throw Error('Bitte melde dich erneut an.');
  }
  return response;
}
async function request(path, options) {
  const r = await apiFetch(path, options);
  const data = await r.json();
  if (!r.ok) throw Error(data.error || 'Anfrage fehlgeschlagen.');
  if (state && (path === '/api/state' || (path === '/api/users' && !data.reauthenticate)) &&
      (state.user?.username !== data.user?.username || state.user?.role !== data.user?.role)) {
    restartSession();
    throw Error('Die Anmeldung hat sich geändert.');
  }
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
    if (document.body.classList.contains('lost')) requestError('');
    document.body.classList.remove('lost');
    $('connection').textContent = 'Zentrale verbunden';
    $('clock').textContent = 'Aktualisiert um ' + formatTime(Date.now()) + ' Uhr';
    if (!previous) {
      document.body.classList.toggle('viewer', viewer());
      route();
    } else render();
    const pending = previous?.pairing;
    if (pending?.requests && !state.pairing?.requests && pending.revision === state.config.revision) {
      toast(pending.approved ? 'Aufnahme ohne Bestätigung am Client beendet. Kein Server angelegt.'
        : Date.parse(pending.expires) <= Date.now()
          ? 'Die fünf Minuten für neue Clientanfragen sind abgelaufen.'
          : 'Die Zentrale nimmt keine weiteren Clientanfragen an.');
    } else if (page === 'network' && pending?.name && pending.name === accessOpen &&
        state.pairing && !state.pairing.name && pending.revision === state.config.revision) {
      toast(Date.parse(pending.expires) <= Date.now()
        ? 'Die Kopplung ist abgelaufen. Bitte erneut starten.'
        : 'Kopplung ohne Bestätigung beendet.');
    }
  } catch (err) {
    $('error').hidden = false;
    $('error').textContent = serverUpdates.restarting()
      ? 'Während des Updates ist die Zentrale kurz nicht erreichbar. Die Verbindung wird automatisch erneut geprüft.'
      : 'Daten konnten nicht aktualisiert werden. Die Anzeige kann veraltet sein.';
    $('connection').textContent = 'Keine Verbindung';
    document.body.classList.add('lost');
    if (displayedRequest) {
      $('acceptClient').disabled = true;
      requestError('Verbindung zur Zentrale unterbrochen. Bitte vor der Freigabe erneut prüfen.');
    }
  } finally {
    loading = false;
  }
}
const personalAccess = (() => {
  const api = '/api/v1/', form = $('tokenForm');
  let session, qrTimer, secretTimer;
  function hideCode() {
    clearTimeout(qrTimer);
    $('appCodeImage').removeAttribute('src');
    $('appStation').textContent = $('appFingerprint').textContent = '';
    $('appCode').hidden = true;
  }
  function hideToken() {
    clearTimeout(secretTimer);
    $('tokenSecret').hidden = true;
    $('tokenValue').textContent = '';
    $('tokenAdd').disabled = false;
  }
  function reset() {
    session?.abort();
    session = null;
    hideCode();
    hideToken();
    form.reset();
    for (const id of ['appDeviceList', 'appAccessStatus', 'appAlarmHint', 'tokenList', 'tokenStatus']) $(id).replaceChildren();
  }
  const busy = new Set();
  async function run(panel, action) {
    if (!session || busy.has(panel)) return;
    const signal = session.signal;
    const status = $(panel === 'tokens' ? 'tokenStatus' : 'appAccessStatus');
    busy.add(panel);
    status.textContent = 'Wird geladen …';
    async function send(path, method = 'GET', body) {
      const headers = { 'X-Monitor': '1' };
      if (body) headers['Content-Type'] = 'application/json';
      const response = await apiFetch(api + path, { method, headers, body: JSON.stringify(body), signal, mode: 'same-origin', redirect: 'error' });
      const result = response.status === 204 ? {} : await response.json();
      signal.throwIfAborted();
      if (!response.ok) throw Error(result.error || 'Anfrage fehlgeschlagen.');
      return result;
    }
    try {
      const message = await action(send);
      if (!signal.aborted) status.textContent = message || '';
    } catch (error) {
      if (!signal.aborted) status.textContent = error.message;
    } finally {
      if (!signal.aborted) busy.delete(panel);
    }
  }
  function list(tokens, items, receivers = []) {
    const target = $(tokens ? 'tokenList' : 'appDeviceList');
    target.replaceChildren();
    if (!items.length) target.append(node('p', 'minor', tokens ? 'Keine aktiven Tokens.' : 'Keine angemeldeten Geräte.'));
    for (const item of items) {
      const row = node('div', 'accessRow'), info = node('div');
      const scope = tokens ? (item.scope === 'write' ? 'Lesen und schreiben · ' : 'Nur lesen · ') : '';
      info.append(node('strong', '', item.name), node('div', 'minor', scope + (item.expires_at === null ? 'Unbegrenzt' : 'Gültig bis ' + new Date(item.expires_at).toLocaleString('de-DE'))));
      const receiver = receivers.find(d => d.id === item.id);
      if (receiver) info.append(node('div', 'minor', 'Alarmempfang gekoppelt · ' + receiver.name));
      row.append(info, actionButton('Widerrufen', () => {
        const warning = tokens ? '' : ' Der verknüpfte Alarmempfang endet ebenfalls.';
        if (!confirm('Zugang für „' + item.name + '“ jetzt widerrufen?' + warning)) return;
        run(tokens ? 'tokens' : 'app', async send => {
          if (tokens) {
            await send('tokens/' + encodeURIComponent(item.id), 'DELETE');
            hideToken();
          } else {
            await send('app/revoke', 'POST', { id: item.id });
          }
          row.remove();
          await refreshList(tokens, send);
          return 'Zugang widerrufen.';
        });
      }));
      target.append(row);
    }
  }
  async function refreshList(tokens, send) {
    const data = await send(tokens ? 'tokens' : 'app/devices');
    if (tokens) return list(true, data.tokens);
    const alarms = viewer() ? null : await send('mobile').catch(error => {
      if (error.name === 'AbortError') throw error;
      return null;
    });
    $('appAlarmHint').textContent = viewer() ? 'Mit Leserechten meldest du dich ohne lokalen Alarmempfang an.'
      : !alarms ? 'Status der lokalen Alarmierung unbekannt. Die App prüft ihn bei der Anmeldung.'
      : !alarms.enabled ? 'Die lokale Alarmierung ist ausgeschaltet. Du kannst sie später unter „Benachrichtigung“ einschalten und in der App ohne erneuten Scan einrichten.'
      : !alarms.listening ? 'Der lokale Alarmdienst ist gerade nicht erreichbar. Die Anmeldung bleibt möglich.'
      : alarms.devices.length >= 64 ? 'Alle 64 Alarmempfänger sind belegt. Die Anmeldung bleibt möglich.'
      : 'Mit demselben Scan richtest du auch den lokalen Alarmempfang ein. Erlaube dazu Mitteilungen auf deinem Gerät.';
    list(false, data.devices, alarms?.devices);
  }
  $('appDevicesRefresh').onclick = () => run('app', send => {
    hideCode();
    return refreshList(false, send);
  });
  $('tokenRefresh').onclick = () => run('tokens', send => refreshList(true, send));
  $('appInvite').onclick = () => run('app', async send => {
    hideCode();
    const data = await send('app/invite', 'POST', {});
    $('appCodeImage').src = data.qr;
    $('appStation').textContent = data.url;
    $('appFingerprint').textContent = data.pin;
    $('appCode').hidden = false;
    qrTimer = setTimeout(() => {
      hideCode();
      $('appDevicesRefresh').click();
    }, 120000);
    return 'Gültig bis ' + formatTime(data.expires_at) + '. Nach dem Scan die Geräteliste aktualisieren.';
  });
  $('appCodeDismiss').onclick = hideCode;
  $('tokenDismiss').onclick = hideToken;
  $('tokenCopy').onclick = async () => {
    try {
      await navigator.clipboard.writeText($('tokenValue').textContent);
      toast('Token kopiert.');
    } catch {
      $('tokenStatus').textContent = 'Bitte den Tokenwert markieren und kopieren.';
    }
  };
  $('tokenScope').onchange = () => {
    $('tokenScopeHelp').textContent = $('tokenScope').value === 'write'
      ? 'Dieser Zugang kann unter anderem Alarmziele lesen und ändern, Server verwalten und Updates auslösen. Er kann keine Benutzer, App-Anmeldungen oder Tokens verwalten.'
      : 'Lesezugriff auf Übersicht, Vorfälle, Lernen, Funkspektrum und Anbieter. Es gelten die Datenfilter der Rolle „Nur lesen“.';
  };
  $('tokenLifetime').onchange = () => {
    $('tokenDaysLabel').hidden = $('tokenDays').disabled = $('tokenLifetime').value === 'unlimited';
  };
  form.onsubmit = event => {
    event.preventDefault();
    if (!$('tokenSecret').hidden) return;
    const name = $('tokenName').value.trim(), scope = $('tokenScope').value, days = $('tokenLifetime').value === 'unlimited' ? 0 : $('tokenDays').valueAsNumber;
    const duration = days ? 'für ' + days + ' Tage' : 'unbefristet';
    if ((scope === 'write' || !days) && !confirm('„' + name + '“ ' + duration + (scope === 'write' ? ' Schreibzugriff' : ' Lesezugriff') + ' auf die Zentrale geben?')) return;
    run('tokens', async send => {
      const created = await send('tokens', 'POST', { name, scope, days });
      form.reset();
      $('tokenScope').onchange();
      $('tokenLifetime').onchange();
      $('tokenValue').textContent = created.token;
      $('tokenSecret').hidden = false;
      $('tokenAdd').disabled = true;
      secretTimer = setTimeout(hideToken, 120000);
      await refreshList(true, send);
      return 'Token für „' + created.access.name + '“ erstellt. Der Wert wird nach zwei Minuten ausgeblendet.';
    });
  };
  window.addEventListener('pagehide', reset);
  return {
    sync() {
      reset();
      busy.clear();
      if (page !== 'users' || !state.user) return;
      session = new AbortController();
      $('tokenWrite').hidden = $('tokenWrite').disabled = viewer();
      $('tokenScope').onchange();
      $('tokenLifetime').onchange();
      $('tokenRefresh').click();
      $('appDevicesRefresh').click();
    },
  };
})();
const accounts = (() => {
  const dialog = $('userEditor'), form = $('userForm'), list = $('userList');
  const name = $('userName'), role = $('userRole'), current = $('userCurrentPassword');
  const password = $('userPassword'), confirmation = $('userConfirmation');
  const status = $('userStatus'), submit = $('userSubmit');
  let operation, pending;
  const titles = {
    password: 'Eigenes Passwort ändern', create: 'Benutzer hinzufügen',
    role: 'Rolle ändern', reset: 'Passwort zurücksetzen',
  };
  function clearPasswords() {
    current.value = password.value = confirmation.value = '';
  }
  function close() {
    clearPasswords();
    form.reset();
    if (dialog.open) dialog.close();
  }
  function edit(action, user) {
    if (pending || !state.user || (action !== 'password' && !owner())) return;
    operation = action;
    form.reset();
    $('userError').textContent = '';
    $('userTitle').textContent = titles[action];
    submit.textContent = action === 'create' ? 'Benutzer hinzufügen' : 'Speichern';
    const create = action === 'create', hasRole = create || action === 'role';
    name.readOnly = $('userNameHelp').hidden = !create;
    name.value = user?.username || '';
    role.value = action === 'role' ? user.role : 'viewer';
    role.disabled = role.parentElement.hidden = $('userRoleHelp').hidden = !hasRole;
    role.onchange();
    current.disabled = current.parentElement.hidden = action !== 'password';
    confirmation.disabled = confirmation.parentElement.hidden =
      password.disabled = password.parentElement.hidden = $('userPasswordHelp').hidden = action === 'role';
    dialog.showModal();
    (create ? name : hasRole ? role : action === 'password' ? current : password).focus();
  }
  function show(data) {
    if (!owner()) return;
    list.replaceChildren();
    for (const user of data.users) {
      const { username, disabled } = user;
      const row = node('div', 'userRow');
      row.dataset.username = username;
      row.setAttribute('role', 'group');
      row.setAttribute('aria-label', username);
      const details = node('div');
      details.append(node('strong', '', username), node('div', 'minor', roleNames[user.role]));
      row.append(details, node('span', 'status ' + (disabled ? 'disabled' : 'online'), disabled ? 'Gesperrt' : 'Aktiv'));
      if (user.role !== 'owner' && username !== state.user.username) {
        const controls = node('div', 'actions');
        const button = (action, label, confirmText) => {
          const el = actionButton(label, () => {
            if (!confirmText) return edit(action, user);
            if (confirm('Benutzer „' + username + '“ ' + confirmText + '?')) load({ operation: action, username });
          }, action === 'delete' ? 'danger' : 'textAction');
          el.dataset.operation = action;
          controls.append(el);
        };
        button('role', 'Rolle ändern');
        button('reset', 'Passwort zurücksetzen');
        if (disabled) button('enable', 'Entsperren', 'wieder freischalten');
        else button('disable', 'Sperren', 'sperren');
        button('delete', 'Löschen', 'endgültig löschen');
        row.append(controls);
      }
      list.append(row);
    }
  }
  async function load(change) {
    if (pending || !state?.user || page !== 'users') return;
    if (change && (change.operation === 'password' ? change.username !== state.user.username : !owner())) return;
    const controller = new AbortController();
    pending = controller;
    const options = { headers: { 'X-Monitor': '1' }, mode: 'same-origin', redirect: 'error', signal: controller.signal };
    if (change) {
      options.method = 'POST';
      options.headers['Content-Type'] = 'application/json';
      options.body = JSON.stringify(change);
      clearPasswords();
    }
    $('userFields').disabled = $('users').inert = true;
    status.textContent = change ? 'Wird gespeichert …' : 'Kontodaten werden geladen …';
    try {
      const data = await request('/api/users', options);
      if (controller.signal.aborted) return;
      if (data.reauthenticate) return restartSession();
      close();
      show(data);
      status.textContent = change ? 'Änderung gespeichert.' : '';
    } catch (error) {
      if (controller.signal.aborted) return;
      status.textContent = '';
      (dialog.open ? $('userError') : status).textContent = error.message;
    } finally {
      if (pending === controller) {
        pending = null;
        $('userFields').disabled = $('users').inert = false;
      }
    }
  }
  function sync() {
    const user = state.user;
    $('userLink').hidden = $('userLogout').hidden = !user;
    if (user) {
      const identity = user.username + ' · ' + roleNames[user.role];
      $('userLink').textContent = (owner() ? 'Benutzer' : 'Mein Konto') + ' · ' + identity;
      $('userIdentity').textContent = identity;
      $('userRights').textContent = roleRights[user.role];
      $('userAdmin').hidden = !owner();
    }
    if (page === 'users') return load();
    pending?.abort();
    pending = null;
    $('userFields').disabled = $('users').inert = false;
    close();
    list.replaceChildren();
  }
  role.onchange = () => { $('userRoleHelp').textContent = roleRights[role.value] || ''; };
  $('userAdd').onclick = () => edit('create');
  $('ownPassword').onclick = () => edit('password', state.user);
  $('userRefresh').onclick = () => load();
  $('userCancel').onclick = close;
  dialog.oncancel = event => {
    if (pending) event.preventDefault();
    else clearPasswords();
  };
  window.addEventListener('pagehide', close);
  window.addEventListener('pageshow', event => { if (event.persisted && state?.user) restartSession(); });
  form.onsubmit = event => {
    event.preventDefault();
    if (pending || !dialog.open) return;
    const change = { operation, username: name.value };
    const error = $('userError');
    error.textContent = '';
    if (!role.disabled) change.role = role.value;
    if (!password.disabled) {
      const value = password.value;
      if (new TextEncoder().encode(value).length > 1024 || Array.from(value).length < 16) {
        error.textContent = 'Das neue Passwort muss mindestens 16 Zeichen lang sein und darf höchstens 1024 Bytes umfassen.';
        return password.focus();
      }
      if (value !== confirmation.value) {
        error.textContent = 'Die neuen Passwörter stimmen nicht überein.';
        return confirmation.focus();
      }
      change.password = value;
      if (!current.disabled) change.current_password = current.value;
    }
    if (operation === 'reset' && !confirm('Passwort für „' + name.value + '“ zurücksetzen?')) return;
    if (operation === 'role' && !confirm('Rolle für „' + name.value + '“ auf „' + roleNames[role.value] + '“ ändern?')) return;
    load(change);
  };
  $('userLogout').onclick = async () => {
    if (!state?.user || $('userLogout').disabled) return;
    close();
    $('userLogout').disabled = true;
    try {
      const result = await apiFetch('/api/logout', {
        method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Monitor': '1' },
        mode: 'same-origin', redirect: 'error', body: '{}',
      });
      if (!result.ok) throw Error();
      restartSession(true);
    } catch {
      $('userLogout').disabled = false;
      toast('Abmeldung fehlgeschlagen. Bitte erneut versuchen.');
    }
  };
  return { sync };
})();

async function save(patch, revision) {
  if (busy || viewer()) return false;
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
const webSources = ['nginx', 'apache'];
const webTransfer = (h) => h.method === 'ssh'
  ? 'Über SSH gelangen Protokolldaten verschlüsselt zur Zentrale. Sie können personenbezogene Angaben enthalten.'
  : 'Der Client wertet die Dateien vor Ort aus. Bei auffälligen Anfragen meldet er auch die Quell-IP an die Zentrale.';
const webPrivacy = 'Die Zentrale gleicht die Quell-IP bis zu zehn Minuten im Arbeitsspeicher ab. Webereignisse werden ohne IP-Adressen, Benutzernamen und URLs archiviert.';
const sourceEnabled = (h, id) => h.services.includes(id) && checked(h.name, id);
const dockerBroker = (h) => h.running_services?.docker?.includes('mqtt');
function handbookLink(page, title) {
  const link = node('a', 'textAction', title + ' im GitHub-Wiki');
  link.href = 'https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki/' + page;
  link.target = '_blank';
  link.rel = 'noopener noreferrer';
  return link;
}
const managedDocker = (h) => h.managed && h.enrolled && h.platform === 'linux' && h.method === 'collector' &&
  !state.config.demo && !viewer();
const dockerReports = {
  needs_permission: 'Die lokale Erlaubnis fehlt.',
  ready: 'Der Client meldet den Docker-Sammler als bereit.',
  missing_engine: 'Docker Engine fehlt oder ist nicht erreichbar. Installation und Dienst auf dem Client prüfen.',
  starting: 'Der Client startet den Docker-Export.',
  error: 'Der Client meldet einen Fehler. Exportdienst und Leserechte für das Protokoll prüfen.',
  waiting: 'Der Client wartet auf die Aktivierung des Docker-Sammlers.',
};

function dockerGuide() {
  const box = node('div', 'dockerGuide');
  const report = node('div');
  report.setAttribute('role', 'status');
  const permission = node('div', 'dockerPermission');
  permission.hidden = true;
  permission.append(
    'Führe diesen Befehl einmal im aktuellen ArgusWacht-Projektordner des Linux-Clients aus.',
    node('code', '', './install.sh --enable-docker'),
    'Danach startet der Export bei eingeschalteter Quelle automatisch. Das Dienstkonto braucht keine Mitgliedschaft in der Docker-Gruppe.',
  );
  box.append(
    node('div', 'minor', 'Beim Einschalten fordert die Zentrale den integrierten Docker-Sammler automatisch an. Der Linux-Client startet den vorbereiteten Exportdienst und liest dessen Protokoll.'),
    report, permission,
  );
  return box;
}

function showDockerReport(box, h) {
  const client = clientReports.get(h.name);
  const value = client?.docker;
  const report = box.querySelector('[role="status"]');
  const permission = value === 'needs_permission';
  box.querySelector('.dockerPermission').hidden = !permission;
  const message = Object.hasOwn(dockerReports, value) ? dockerReports[value]
    : client?.version ? 'Keine Docker-Rückmeldung. Ältere Clients zuerst unter „Server → Client-Updates“ aktualisieren.'
    : 'Noch keine Docker-Rückmeldung. Den Versionsstand unter „Server → Client-Updates“ prüfen.';
  if (report.textContent !== message) report.textContent = message;
  report.className = ['error', 'missing_engine', 'needs_permission'].includes(value) ? 'danger' : 'minor';
}

function sourceState(h, id) {
  const enabled = sourceEnabled(h, id);
  const native = systemServices.includes(id);
  const input = native ? 'native' : h.applications?.includes(id) ? 'json' : id;
  const optional = (webSources.includes(id) || (id === 'docker' && managedDocker(h))) &&
    !Object.values(h.detected_sources || {}).includes(id);
  const off = h.services.includes(id) ? 'Aus' : optional ? 'Optional · aus' : 'Erkannt · aus';
  if (state.config.demo) return ['demo', enabled ? 'Beispiel' : off];
  if (h.method === 'collector') {
    if (!enabled) return ['disabled', off];
    if (id === 'docker' && managedDocker(h)) {
      const report = clientReports.get(h.name)?.docker;
      if (report === 'needs_permission') return ['partial', 'Freigabe erforderlich'];
      if (report === 'error' || report === 'missing_engine') return ['error', 'Sammler nicht bereit'];
      if (report === 'waiting' || report === 'starting') return ['waiting', 'Aktivierung ausstehend'];
    }
    const info = state.inventory?.hosts?.[h.name]?.sources?.[input];
    const code = info?.status === 'disabled' ? 'waiting' : info?.status || 'waiting';
    const note = code === 'error'
      ? 'Quelle nicht lesbar. Dateipfad, Protokollformat und Leserechte am Server prüfen.'
      : info?.last_seen
      ? 'Letzter Kontakt · ' + new Date(info.last_seen).toLocaleString('de-DE')
      : id === 'docker' && managedDocker(h) ? ''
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
      return ['error', prefix + 'Fehler', enabled ? detail : 'Letzter Lesetest · ' + detail];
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
  const live = notificationsLive();
  const web = webSources.includes(id);
  if (cfg.demo || (!live && !web)) return true;
  return confirm([
    service(id) + ' auf ' + serverWithID(h.name) + ' überwachen?',
    web && webTransfer(h) + ' ' + webPrivacy,
    live && 'Für diesen Server gelten die Alarmregeln. Auffällige Ereignisse können sofort gemeldet werden.',
  ].filter(Boolean).join('\n\n'));
}

async function sourceAction(h, source, operation, button) {
  const enable = operation === 'enable_source';
  if (enable) button.checked = false;
  if (busy || (enable && !confirmSource(h, source))) return;
  const message = !enable ? 'Prüfung angefordert' : source === 'docker' && managedDocker(h)
    ? 'Quelle angefordert. Rückmeldung des Clients beachten.'
    : h.method === 'ssh'
    ? 'Eingeschaltet. Die Zentrale prüft die Leserechte.'
    : 'Eingeschaltet. Der Sammler muss diese Quelle lokal erlauben.';
  await updateSource(h, { operation, source }, button, service(source) + ' · ' + message);
}

async function updateSource(h, change, button, message) {
  if (busy) return;
  busy = button.disabled = true;
  try {
    await request('/api/servers', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Monitor': '1' },
      body: JSON.stringify({ revision: state.config.revision, ...change, server: { name: h.name } }),
    });
    state = await request('/api/state');
    toast(message);
  } catch (err) {
    toast(err.message);
  } finally {
    busy = button.disabled = false;
    render();
    refresh();
  }
}

function unitWatches(h) {
  const box = node('details', 'unitWatches');
  const entries = Object.entries(h.watched_services || {});
  const list = node('ul');
  list.hidden = !entries.length;
  for (const [alias, unit] of entries) {
    const row = node('li');
    const remove = actionButton('Entfernen', () => {
      if (confirm('Ausfallüberwachung für ' + alias + ' auf ' + serverWithID(h.name) + ' entfernen?'))
        updateSource(h, { operation: 'unwatch_service', watch_alias: alias }, remove, 'Ausfallüberwachung entfernt');
    });
    row.dataset.unit = unit;
    const label = node('div', '', unit + ' · ' + alias);
    label.append(node('div', 'minor'));
    row.append(label, remove);
    list.append(row);
  }
  const controls = node('div', 'watchControls');
  const unitLabel = node('label', '', 'Laufender Dienst');
  const select = node('select');
  unitLabel.append(select);
  const aliasLabel = node('label', '', 'Technischer Alias für GroupAlarm');
  const alias = node('input');
  alias.placeholder = 'z. B. leitstelle';
  alias.pattern = '[a-z][a-z0-9_\\-]{0,31}';
  alias.required = true;
  alias.maxLength = 32;
  alias.title = 'Mit einem Kleinbuchstaben beginnen. Danach sind Kleinbuchstaben, Zahlen, Bindestrich und Unterstrich erlaubt.';
  aliasLabel.append(alias);
  const add = actionButton('Dienst überwachen', () => {
    if (!select.value || !alias.reportValidity()) return;
    if (notificationsLive() &&
      !confirm('Ausfälle von ' + alias.value + ' auf ' + serverWithID(h.name) + ' können sofort gemeldet werden. Überwachung einschalten?')) return;
    updateSource(h, { operation: 'watch_service', watch_unit: select.value, watch_alias: alias.value }, add, 'Ausfallüberwachung eingeschaltet');
  }, 'primary');
  controls.append(unitLabel, aliasLabel, add);
  box.append(node('summary', '', 'Zusätzliche Dienste überwachen · ' + entries.length),
    node('p', 'minor', 'Aktive Quellen mit erkanntem Systemdienst werden automatisch überwacht. Für weitere Dienste genügt die Diensteliste. Verwende einen Alias ohne Personenbezug. Er erscheint in Meldungen und im Verlauf.'),
    list, node('div', 'watchHint minor'), controls);
  return box;
}

function updateWatches(box, h, names, current) {
  const key = (unit) => h.platform === 'windows' ? unit.toLowerCase() : unit;
  const watched = new Set(Object.values(h.watched_services || {}).map(key));
  const running = new Map(names.map((unit) => [key(unit), unit]));
  for (const row of box.querySelectorAll('li')) {
    const unit = running.get(key(row.dataset.unit));
    const code = unit && h.detected_sources?.[unit];
    const label = !current ? 'Status unbekannt' : !unit ? 'Fehlt in der aktuellen Diensteliste'
      : code && sourceEnabled(h, code) ? 'Läuft · Überwachung über ' + service(code) : 'Läuft';
    row.querySelector('.minor').textContent = label;
  }
  const available = current ? names.filter((unit) =>
    !watched.has(key(unit)) && !sourceEnabled(h, h.detected_sources?.[unit])) : [];
  const select = box.querySelector('select');
  const signature = JSON.stringify(available);
  if (select.dataset.options !== signature) {
    const selected = select.value;
    select.replaceChildren(new Option('Dienst auswählen', ''), ...available.map((unit) => new Option(unit, unit)));
    if (available.includes(selected)) select.value = selected;
    select.dataset.options = signature;
  }
  const hint = !current ? 'Die Überwachung benötigt eine aktuelle Diensteliste.'
    : watched.size >= 64 ? '64 zusätzliche Dienste eingerichtet.'
    : !available.length ? 'Keine weiteren laufenden Dienste verfügbar.' : '';
  box.querySelector('.watchHint').textContent = hint;
  box.querySelector('.watchControls').hidden = !!hint;
}

function updateOutages(list, outages) {
  list.hidden = !outages.length;
  const stamp = (value) => new Date(value).toLocaleString('de-DE');
  list.replaceChildren(...outages.map((outage) => {
    const item = node('li', outage.escalated ? 'risk' : 'hintTag');
    const stage = outage.escalated ? 'Eskalation' : outage.warned ? 'Warnstufe' : 'Wartezeit';
    const subject = outage.service ? service(outage.service) : 'Serverkontakt';
    item.append(node('strong', '', subject + ' · ' + stage), ' · Ausfall seit ' + stamp(outage.since));
    if (outage.next) {
      const step = outage.warned ? 'Eskalation' : 'Erste Meldung';
      item.append(node('div', '', step + ' frühestens am ' + stamp(outage.next) +
        (outage.service && outage.warned ? ' nach erneuter Dienstabfrage' : '')));
    }
    return item;
  }));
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
  query.setAttribute('aria-label', serverLabel(h.name) + ' · Dienste und Quellen durchsuchen');
  const sources = node('ul', 'sourceList');
  sources.setAttribute('aria-label', serverLabel(h.name) + ' · Überwachungsquellen');
  const other = node('ul', 'otherServices');
  other.tabIndex = 0;
  other.setAttribute('aria-label', serverLabel(h.name) + ' · Dienste ohne Überwachungsquelle');
  const note = node('div', 'minor', 'Weitere Dienste ohne zugeordnete Überwachungsquelle');
  const outages = node('ul', 'outageSummary');
  outages.setAttribute('aria-label', serverLabel(h.name) + ' · Aktuelle Ausfälle');
  panel.append(heading, count, node('div', 'serviceStatus'), outages);
  if (!state.config.demo && !viewer()) panel.append(unitWatches(h));
  panel.append(query, sources, note, other);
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
  if (id === 'mqtt' && dockerBroker(h)) {
    row.dataset.search += ' docker broker mosquitto';
    body.append(node('div', 'minor', 'MQTT-Broker in Docker erkannt. Für Anmeldungen und Topic-Zugriffe braucht ArgusWacht zusätzlich das Brokerprotokoll.'));
  }
  if (webSources.includes(id)) {
    const path = h.platform === 'windows'
      ? 'C:\\ProgramData\\ArgusWacht\\' + id + '\\'
      : '/var/log/' + (id === 'apache' ? 'apache2' : 'nginx') + '/';
    const docker = h.running_services?.docker?.includes(id);
    if (docker) {
      row.dataset.search += ' docker';
      body.append(node('div', 'minor', 'Hinweis aus Docker-Ereignissen · Protokollexport prüfen'));
    }
    body.append(node('div', 'minor', webTransfer(h)));
    const help = node('details', 'sourceHelp');
    help.append(
      node('summary', '', 'Protokolle und Datenschutz'),
      node('p', '', 'Leserechte für access.log und error.log im Ordner ' + path + ' einrichten. Bei Docker beide Dateien auf dem Host bereitstellen.'),
      node('p', '', 'Common oder Combined verwenden. Für mehrere Websites einen festen Alias wie „site=portal“ voranstellen. Keine Namen oder Adressen als Alias verwenden.'),
      node('p', '', 'Nur erforderliche Felder protokollieren. Zugriffsrechte und Löschfristen auch für Originalprotokolle festlegen. ' + webPrivacy),
    );
    if (h.method === 'collector')
      help.append(node('p', '', 'Beim Client „' + id + '“ ausdrücklich auswählen. „auto“ lässt Webprotokolle aus. Der Ausfallalarm braucht zusätzlich „native“ und mindestens eine aktive Systemanmeldung zur Dienstabfrage.'));
    if (h.method === 'ssh' && h.platform === 'linux' && id === 'nginx')
      help.append(node('p', '', 'Das SSH-Konto muss beide Dateien auch nach der Logrotation ohne sudo öffnen können.'),
        handbookLink('Dienste#nginx-leserechte-unter-ubuntu', 'Nginx-Leserechte'));
    body.append(help);
  }
  if (id === 'docker')
    body.append(node('div', 'minor', 'Container-Ereignisse wie Start, Stopp und docker exec'));
  if (id === 'docker' && h.platform === 'windows')
    body.append(node('div', 'minor', 'Der Docker-Export muss fortlaufend nach C:\\ProgramData\\ArgusWacht\\docker.jsonl schreiben.'));
  if (id === 'docker' && managedDocker(h)) {
    body.append(dockerGuide());
  } else if (id === 'docker' && h.platform === 'linux' && !viewer()) {
    const help = node('details', 'sourceHelp');
    const download = node('a', 'textAction', 'systemd-Vorlage herunterladen');
    download.href = '/downloads/arguswacht-docker-events.service';
    download.download = 'arguswacht-docker-events.service';
    help.append(node('summary', '', 'Docker ohne zusätzliche Kontorechte einrichten'),
      node('p', '', 'Ein separater Dienst auf dem Docker-Host schreibt Ereignisse nach /var/log/arguswacht/docker.jsonl. Das Lesekonto braucht nur Lesezugriff auf diese Datei.'),
      download);
    if (h.method === 'ssh')
      help.append(node('p', '', 'Bei SSH ohne Client den Export einmal auf dem Zielserver einrichten. Fehlt die Datei, versucht ArgusWacht dort die Docker-CLI mit den vorhandenen Rechten. Das SSH-Konto dafür nicht in die Docker-Gruppe aufnehmen.'));
    else
      help.append(node('p', '', 'Bei lokaler Docker Engine und gewählter Docker-Quelle richtet der Linux-Dienstassistent den Export ein und startet ihn. Fehlende Hilfspakete wie acl und logrotate installiert er über APT oder DNF. Bei einem vorhandenen Export prüfe, ob arguswacht-docker-events.service läuft.'));
    help.append(handbookLink('Dienste#docker-mit-einem-lesekonto', 'Einrichtung und Logrotation'));
    body.append(help);
  }
  if (id === 'mqtt' && h.method === 'ssh') {
    const path = h.platform === 'linux' ? ' unter /var/log/mosquitto/mosquitto.log' : '';
    body.append(node('div', 'minor', 'Das SSH-Konto muss das Mosquitto-Protokoll' + path + ' auf dem Host lesen können. Für andere Broker den lokalen Sammler mit MQTT-Auditdaten verwenden.'));
  }
  if (id === 'mqtt' && dockerBroker(h))
    body.append(handbookLink('MQTT-Docker-Kubernetes#mqtt-broker-in-docker', 'Brokerprotokoll einrichten'));
  if (id === 'kubernetes' || id === 'keycloak')
    body.append(node('div', 'minor', 'Ein laufender Ereignisexport ist erforderlich.'));
  if (!configured && !h.managed) body.append(node('div', 'minor', 'In policy.json einrichten.'));
  if (!configured && h.managed && h.method === 'collector' && !(id === 'docker' && managedDocker(h)))
    body.append(node('div', 'minor', 'Diese Quelle auch im lokalen Sammler zulassen.'));
  body.append(node('div', 'sourceMessage'));
  row.append(body);
  if (viewer()) return row;
  if (optional && !sourceEnabled(h, id) && !state.config.demo) {
    const probe = actionButton('Leserechte prüfen', () => sourceAction(h, id, 'probe_source', probe));
    probe.setAttribute('aria-label', serverLabel(h.name) + ' · ' + service(id) + ' · Leserechte prüfen');
    row.append(probe);
  }
  const sw = toggle(
    h.name + '/' + id,
    serverLabel(h.name) + ' · ' + service(id) + ' überwachen',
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
function updateServicePanel(panel, h, outages) {
  const data = h.running_services;
  const ssh = h.method === 'ssh';
  const enabled = h.services.some((s) => checked(h.name, s) && (ssh || systemServices.includes(s)));
  const status = panel.querySelector('.serviceStatus');
  const preview = data?.state === 'preview' || data?.state === 'preview_error';
  const names = enabled || preview ? data?.names || [] : [];
  const stamp = (value) => (value ? ' · ' + new Date(value).toLocaleString('de-DE') : '');
  const demo = state.config.demo;
  const problems = preview ? data.state === 'preview_error' : enabled && data && data.state !== 'ok' && data.state !== 'docker';
  let text;
  if (preview || data?.state === 'docker') text = data.message + stamp(data.time);
  else if (!h.collectors.includes('native')) text = 'Die ausgewählten Quellen müssen im lokalen Sammler zugelassen sein.';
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
  updateOutages(panel.querySelector('.outageSummary'), outages);
  if (!demo && !viewer()) updateWatches(panel.querySelector('.unitWatches'), h, names, enabled && data?.state === 'ok');
  const sources = panel.querySelector('.sourceList');
  const signature = JSON.stringify([names, h.detected_sources, data?.docker]);
  if (serviceSnapshots.get(panel) !== signature) {
    serviceSnapshots.set(panel, signature);
    const groups = new Map(h.services.map((id) => [id, []]));
    if (managedDocker(h) && !groups.has('docker')) groups.set('docker', []);
    if (dockerBroker(h) && !groups.has('mqtt')) groups.set('mqtt', []);
    for (const id of webSources) {
      if (!groups.has(id) && (h.managed || data?.docker?.includes(id))) groups.set(id, []);
    }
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
    if (viewer()) continue;
    if (id === 'docker' && managedDocker(h)) showDockerReport(row.querySelector('.dockerGuide'), h);
    const probe = row.querySelector('button');
    const checking = ssh && h.source_status?.[id]?.state === 'checking';
    const manual = webSources.includes(id) || (id === 'docker' && managedDocker(h)) || (id === 'mqtt' && dockerBroker(h));
    if (probe) {
      probe.disabled = !enabled || h.connection?.state !== 'online' || checking || (!configured && !manual && data?.state !== 'ok');
      if (configured) row.querySelector('.switch').disabled = !active(h.name) || !!sshSetup(h) || checking;
    }
    if (!configured) {
      const sw = row.querySelector('.switch');
      sw.disabled = !h.managed || !active(h.name) || demo || (!manual && (!enabled || data?.state !== 'ok')) ||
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
    const outages = (state.outages || []).filter((entry) => entry.host === h.name);
    const badge = row.querySelector('.status');
    badge.className = 'status ' + (outages.length ? 'offline' : code);
    badge.textContent = outages.length ? outages.length + (outages.length === 1 ? ' Ausfall' : ' Ausfälle') : statuses[code] || statuses.unknown;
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
    if (panel) updateServicePanel(panel, h, outages);
  });
}
function servers() {
  if (state.hosts.some((h) => opened.has(h.name) && managedDocker(h))) loadClientUpdates();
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
      node('strong', '', serverLabel(h.name)),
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
    btn.setAttribute('aria-label', serverLabel(h.name) + ' Dienste');
    btn.onclick = () => {
      expanded ? opened.delete(h.name) : opened.add(h.name);
      servers();
      container.querySelectorAll('.machine')[index]?.focus({ preventScroll: true });
    };
    const setup = sshSetup(h);
    const sw = toggle(h.name, serverLabel(h.name) + ' überwachen', !!setup);
    if (setup) sw.title = setup;
    if (h.managed && h.method === 'collector' && !state.config.demo && !h.enrolled) {
      sw.disabled = true;
      sw.title = 'Unter Server zuerst das Zertifikat erstellen';
    }
    row.append(btn);
    if (!viewer()) row.append(sw);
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
const countryNames = Intl.DisplayNames && new Intl.DisplayNames('de', { type: 'region' });
function ipCountry(item) {
  const code = item.ip_country;
  if (typeof code !== 'string' || !/^[A-Z]{2}$/.test(code)) return '';
  const name = countryNames?.of(code) || code;
  return code === 'DE' ? name : name + ' · Ausland';
}
function ipDataDate(edition) {
  const date = /^(\d{4})-(\d{2})-(\d{2})$/.exec(edition);
  return date ? date[3] + '.' + date[2] + '.' + date[1] : edition;
}
function addIPFacts(facts, item) {
  const country = ipCountry(item);
  const asn = Number.isSafeInteger(item.ip_asn) && item.ip_asn > 0 ? 'AS' + item.ip_asn : '';
  const network = item.ip && [item.ip_network, asn, item.ip_prefix && 'Netzblock ' + item.ip_prefix].filter(Boolean).join(' · ');
  if (!country && !network && !item.ip_public) return;
  const origin = node('dd', 'ipOrigin', country || 'Land unbekannt');
  if (item.ip_country_edition) origin.append(node('span', 'minor', 'Datenstand ' + ipDataDate(item.ip_country_edition)));
  if (item.ip_country_current)
    origin.append(node('span', 'minor', 'Nachträglich zugeordnet. Die ursprüngliche Bewertung bleibt erhalten.'));
  if (country)
    origin.append(node('span', 'minor', 'Die Zuordnung zum Netz kann vom Standort der Person abweichen.'));
  facts.append(node('dt', '', 'IP-Herkunft'), origin);
  if (network) {
    const net = node('dd', 'ipOrigin', network);
    const edition = item.ip_network_edition ? ' vom ' + ipDataDate(item.ip_network_edition) : '';
    net.append(node('span', 'minor', 'Aktueller lokaler Datenbestand' + edition + '. Zum Ereigniszeitpunkt kann das Netz abgewichen sein.'));
    facts.append(node('dt', '', 'Netz'), net);
  }
}
function fact(key, value) {
  switch (key) {
    case 'host':
    case 'blocked_by':
      return serverWithID(value);
    case 'time':
    case 'time_utc':
      return new Date(value).toLocaleString('de-DE');
    case 'probability':
      return (100 * value).toFixed(2) + ' %';
    case 'route':
      return Object.hasOwn(routeLabels, value) ? routeLabels[value] : value;
    case 'status':
      return Object.hasOwn(statuses, value) ? statuses[value] : value;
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
      if (value === 'rename') return 'Anzeigename geändert';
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
      { mqtt: 'Topic / Filter', docker: 'Container', kubernetes: 'Ressource', nginx: 'Website', apache: 'Website' }[entry.service] || 'Bereich',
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
    if (k === 'ip') {
      if (entry.ip) facts.append(node('dt', '', v), node('dd', '', entry.ip));
      addIPFacts(facts, entry);
      continue;
    }
    if (entry[k] == null || entry[k] === '' || entry[k]?.length === 0) continue;
    const key = entry.service === 'provider' && (k === 'result' || k === 'action') ? 'status' : k;
    facts.append(node('dt', '', v), node('dd', '', k === 'service' ? service(entry[k]) : fact(key, entry[k])));
  }
  const id = entry.incident_id || entry.payload?.incident_id || entry.event_id;
  const previews = new Map();
  if (!viewer() && entry.payload) previews.set(entry.payload.type, entry.payload);
  if (id && !viewer()) {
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
  const list = $(critical ? 'recentCritical' : 'warnings');
  const matches = entries.filter((e) => kind(e)[0] === level);
  $(critical ? 'violations' : 'warningCount').textContent = matches.length;
  const recent = matches.slice(0, critical ? 8 : 3);
  const signature = JSON.stringify([state.config.revision, recent]);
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
        [serverLabel(e.host) || 'Zentrale', service(e.service || e.source), e.account, e.ip, ipCountry(e)].filter(Boolean).join(' · '),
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
  const signature = JSON.stringify([state.config.revision, entries, q, cat, page]);
  if (signature === lastLogs) return;
  lastLogs = signature;
  if (page === 'overview') {
    notices(entries, 'risk');
    notices(entries, 'hint');
  }
  const results = entries.filter(
    (e) =>
      (cat === 'all' || kind(e)[0] === cat) &&
      (!q || [...Object.values(e), serverLabel(e.host), service(e.service), kind(e)[1], ipCountry(e)].join(' ').toLowerCase().includes(q)),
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
      node('span', '', serverLabel(e.host) || 'Zentrale'),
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
let mobileConfig, mobileRequest;

function resetMobile() {
  mobileRequest?.abort();
  mobileRequest = mobileConfig = null;
  $('mobileAlarms').hidden = true;
  $('mobileAlarms').open = false;
  $('mobileError').hidden = true;
  $('mobileFields').hidden = $('mobileFields').disabled = true;
  $('mobileStatus').textContent = '';
  $('mobileAddress').replaceChildren();
  $('mobileDevices').replaceChildren();
}

function mobileTestButton(id, name, critical) {
  const label = critical ? 'Kritisch testen' : 'Normal testen';
  const button = actionButton(label, () => {
    const message = critical
      ? 'Kritischen Testalarm an „' + name + '“ senden? Je nach Freigabe kann auch bei Stummschaltung ein lauter Ton erklingen.'
      : 'Normale Testmeldung an „' + name + '“ senden? Das Gerät kann einen Ton abspielen und vibrieren.';
    if (confirm(message + '\n\nDer Test geht nur an dieses Gerät. GroupAlarm wird nicht aufgerufen.'))
      loadMobile({ operation: 'test', id, critical });
  }, critical ? 'primary' : 'textAction');
  button.setAttribute('aria-label', label + ' · ' + name);
  return button;
}

function showMobileTest(row, device, ready) {
  const status = device.test_status;
  for (const button of row.querySelectorAll('.mobileTests button'))
    button.disabled = !ready || status === 'pending';
  const result = row.querySelector('.mobileTestResult');
  const kind = device.test_critical ? 'Kritischer Test' : 'Normaler Test';
  const time = Date.parse(device.test_time) > 0 ? ' · ' + new Date(device.test_time).toLocaleString('de-DE') : '';
  const message = status === 'pending' ? 'Warte auf Bestätigung der App.'
    : status === 'received' ? 'Übergabe an das Betriebssystem bestätigt. Ob ein Ton zu hören war und jemand die Meldung bemerkt hat, bitte vor Ort prüfen.'
    : status === 'expired' ? 'Nach 60 Sekunden ohne Bestätigung abgelaufen.' : '';
  const text = message ? kind + time + ' · ' + message : '';
  if (result.textContent !== text) result.textContent = text;
  result.hidden = !message;
  result.className = 'mobileTestResult ' + (status === 'received' ? 'ok' : status === 'expired' ? 'hintTag' : 'info');
}

function showMobileDevices(devices, ready) {
  const list = $('mobileDevices');
  $('mobileEmpty').hidden = !!devices.length;
  $('mobileTestHelp').hidden = !devices.length;
  if (devices.length !== list.children.length || devices.some((d, i) => list.children[i].dataset.id !== d.id)) {
    list.replaceChildren(...devices.map(({ name, id }) => {
      const row = node('li');
      row.dataset.id = id;
      const info = node('div');
      info.append(node('strong', '', name), node('span'));
      const revoke = actionButton('Alarmempfang entfernen', () => {
        if (confirm('Alarmempfang für „' + name + '“ entfernen? Eine bestehende App-Anmeldung bleibt gültig.'))
          loadMobile({ operation: 'revoke', id });
      }, 'danger');
      revoke.setAttribute('aria-label', 'Alarmempfang für ' + name + ' entfernen');
      const tests = node('div', 'actions mobileTests');
      tests.append(mobileTestButton(id, name, true), mobileTestButton(id, name, false));
      const result = node('div', 'mobileTestResult');
      result.setAttribute('role', 'status');
      row.append(info, revoke, tests, result);
      return row;
    }));
  }
  devices.forEach((device, i) => {
    const row = list.children[i];
    row.querySelector('span').textContent = Date.parse(device.last_seen) > 0
      ? 'Letzter Kontakt · ' + new Date(device.last_seen).toLocaleString('de-DE') : 'Warte auf ersten Kontakt';
    showMobileTest(row, device, ready);
  });
}

function showMobile(data) {
  const { address, enabled, listening, revision } = data;
  const ready = enabled && listening && data.addresses?.includes(address);
  const status = $('mobileStatus');
  const configured = ready && data.devices?.length > 0;
  state.local_notifications = !enabled ? 'off' : !ready ? 'unavailable' : configured ? 'ready' : 'waiting';
  const paused = state.config.delivery_mode === 'groupalarm';
  status.className = 'tag ' + (configured && !paused ? 'ok' : enabled && !configured ? 'hintTag' : 'info');
  status.textContent = !enabled ? 'Aus' : !ready ? 'Adresse prüfen'
    : !configured ? 'Kein Gerät' : paused ? 'Nur Gerätetests' : 'Eingerichtet';
  $('mobileWarning').hidden = !paused;
  $('mobileWarning').textContent = 'Bei „Nur GroupAlarm“ sind automatische App-Meldungen ausgeschaltet. Gerätetests bleiben möglich.';
  showNotificationStatus();
  if (flowEditor?.targets) showDeliveryChoice();
  const select = $('mobileAddress');
  const addresses = enabled ? [address] : data.addresses || [];
  const previous = mobileConfig?.revision === revision ? select.value : address;
  if (addresses.length !== select.options.length || addresses.some((a, i) => select.options[i].value !== a)) {
    select.replaceChildren(...addresses.map((a) => new Option(a + ' · Port 9643', a)));
    if (addresses.includes(previous)) select.value = previous;
  }
  select.disabled = enabled || !addresses.length;
  $('mobileEnable').disabled = !enabled && !select.value;
  $('mobileEnable').textContent = enabled ? 'Ausschalten' : 'Einschalten';
  $('mobileEnable').className = enabled ? 'danger' : 'primary';
  $('mobileNetwork').textContent = !addresses.length ? 'Keine private IPv4-Adresse verfügbar. Netzwerkverbindung der Zentrale prüfen.'
    : enabled && !ready ? 'Die Zentrale ist an dieser Adresse nicht erreichbar. Adresse und Port prüfen.'
    : 'TCP-Port 9643 nur im eigenen Netz freigeben. Bei einem Adresswechsel müssen die Geräte erneut gekoppelt werden.';
  $('mobileConnect').hidden = !state.user;
  showMobileDevices(data.devices || [], ready);
  $('mobilePending').hidden = !data.pending;
  $('mobilePending').textContent = data.pending === 1 ? 'Für eine App-Meldung fehlt noch die Empfangsbestätigung.'
    : 'Für ' + data.pending + ' App-Meldungen fehlen noch Empfangsbestätigungen.';
  $('mobileFields').hidden = false;
  $('mobileError').hidden = true;
  mobileConfig = { address, enabled, revision };
}

async function loadMobile(change) {
  if (page !== 'groupalarm' || !state || viewer() || document.hidden) return;
  if (state.config.demo) return resetMobile();
  if (!change && mobileRequest) return;
  if (change && (!mobileConfig || $('mobileFields').disabled)) return;
  mobileRequest?.abort();
  const controller = new AbortController();
  mobileRequest = controller;
  $('mobileAlarms').hidden = false;
  const options = { headers: { 'X-Monitor': '1' }, signal: controller.signal };
  if (change) {
    $('mobileFields').disabled = true;
    options.method = 'POST';
    options.headers['Content-Type'] = 'application/json';
    options.body = JSON.stringify({ revision: mobileConfig.revision, ...change });
  }
  try {
    const data = await request('/api/mobile', options);
    if (mobileRequest !== controller) return;
    showMobile(data);
    $('mobileFields').disabled = false;
  } catch (err) {
    if (mobileRequest !== controller) return;
    $('mobileFields').disabled = true;
    state.local_notifications = 'unavailable';
    showNotificationStatus();
    if (flowEditor?.targets) showDeliveryChoice();
    $('mobileStatus').className = 'tag hintTag';
    $('mobileStatus').textContent = 'Status unbekannt';
    $('mobileError').textContent = 'Der Gerätestatus wird erneut abgefragt. Die Anzeige kann veraltet sein.';
    $('mobileError').hidden = false;
    if (change) toast(err.message);
  } finally {
    if (mobileRequest === controller) mobileRequest = null;
  }
}

$('mobileEnable').onclick = () => {
  if (mobileConfig.enabled) {
    if (confirm('Lokale Alarmierung ausschalten? Offene App-Alarme werden gelöscht. Die Geräte bleiben gekoppelt.'))
      loadMobile({ operation: 'disable' });
    return;
  }
  const address = $('mobileAddress').value;
  if (mobileConfig.address && mobileConfig.address !== address &&
    !confirm('Die Adresse wechseln? Alle bisherigen Geräte verlieren ihren Zugang und müssen neu gekoppelt werden.')) return;
  loadMobile({ operation: 'enable', address });
};
$('mobileAlarms').ontoggle = () => {
  if ($('mobileAlarms').open) loadMobile();
};
document.addEventListener('visibilitychange', () => {
  if (!document.hidden) loadMobile();
});
window.addEventListener('pagehide', resetMobile);

// The browser polls the local snapshot only. The central server schedules external checks.
let providerRequest;
const providerClasses = {
  disabled: 'info', unknown: 'info', operational: 'online',
  degraded: 'hintTag', outage: 'risk', maintenance: 'flow',
};

function providerRules(row, item, revision, demo, saved) {
  const globalRule = code => state.config.rules.find(r => r.code === 'provider_' + code);
  const effective = item.rules || {
    warning: globalRule('unavailable').route,
    alarm: globalRule('escalation').route,
    minutes: globalRule('escalation').threshold,
    recovery: globalRule('recovered').route,
    outage_only: false,
  };
  const { warning, alarm, minutes, recovery, outage_only } = effective;
  const mode = item.rules ? 'Eigene Regeln' : 'Globale Regeln';
  const delivery = value => value === 'local' ? 'nur protokollieren' : routeLabels[value];
  const plan = [
    outage_only ? 'Nur Ausfall' : 'Einschränkung oder Ausfall',
    'Sofort ' + delivery(warning),
    'Ab ' + minutes + ' Min. ' + delivery(alarm),
    'Entwarnung ' + delivery(recovery),
  ].join(' · ');
  row.querySelector('.providerMode').textContent = mode;
  row.querySelector('.providerPlan').textContent = plan;
  row.querySelector('summary').setAttribute('aria-label', item.name + ' · ' + mode + ' · ' + plan);
  const form = row.querySelector('form');
  if (viewer()) {
    form.hidden = true;
    const summary = row.querySelector('summary');
    summary.tabIndex = -1;
    summary.onclick = event => event.preventDefault();
    return;
  }
  const fields = form.elements;
  const submit = form.querySelector('[type="submit"]');
  const status = form.querySelector('.providerEditStatus');
  for (const select of [fields.warning, fields.alarm, fields.recovery]) {
    if (!select.length) {
      for (const [value, title] of Object.entries(routeLabels)) select.append(new Option(title, value));
    }
  }
  form.querySelector('fieldset').disabled = demo;
  form.setAttribute('aria-label', 'Alarmregeln für ' + item.name);
  const supportsOutage = !!item.supports_outage_only;
  fields.trigger.disabled = !supportsOutage;
  row.querySelector('.providerTriggerHelp').hidden = supportsOutage;
  fields.inherit.hidden = !item.rules;
  const signature = JSON.stringify([!!item.rules, warning, alarm, minutes, recovery, outage_only]);
  // Keep the draft and its starting values while the status panel refreshes.
  function restore() {
    fields.trigger.value = outage_only ? 'outage' : 'all';
    fields.warning.value = warning;
    fields.alarm.value = alarm;
    fields.minutes.value = minutes;
    fields.recovery.value = recovery;
    delete form.dataset.original;
    update();
  }
  function update() {
    const dirty = !!form.dataset.original;
    const conflict = dirty && form.dataset.original !== signature;
    fields.discard.hidden = !dirty;
    submit.disabled = !!item.rules && !dirty;
    status.textContent = conflict
      ? 'Die Regeln wurden inzwischen geändert. Vergleiche deinen Entwurf mit dem aktuellen Stand in der Überschrift.'
      : dirty ? 'Noch nicht gespeichert' : '';
  }
  if (saved || !form.dataset.original) restore();
  else update();
  form.oninput = form.onchange = () => {
    form.dataset.original ||= signature;
    update();
  };
  fields.discard.onclick = restore;
  function apply(change) {
    if (demo || $('providerList').hasAttribute('aria-busy')) return;
    if (form.dataset.original && form.dataset.original !== signature &&
        !confirm('Die Regeln für ' + item.name + ' wurden zwischenzeitlich geändert. Den aktuellen Stand überschreiben?')) return;
    if (item.enabled && notificationsLive() &&
        !confirm('Echter Versand ist aktiv. Die neuen Regeln gelten sofort für ' + item.name + '. Änderung speichern?')) return;
    loadProviders({ revision, id: item.id, ...change });
  }
  fields.inherit.onclick = () => {
    if (form.dataset.original && !confirm('Entwurf verwerfen und die globalen Regeln verwenden?')) return;
    apply({ inherit: true });
  };
  form.onsubmit = event => {
    event.preventDefault();
    if (submit.disabled) return;
    apply({
      rules: {
        warning: fields.warning.value,
        alarm: fields.alarm.value,
        minutes: fields.minutes.valueAsNumber,
        recovery: fields.recovery.value,
        outage_only: supportsOutage && fields.trigger.value === 'outage',
      },
    });
  };
}

function providerRow(row, item, revision, demo, saved) {
  row.querySelector('.providerName').textContent = item.name;
  row.querySelector('.providerScope').textContent = item.scope;
  const link = row.querySelector('a');
  link.hidden = true;
  link.removeAttribute('href');
  if (!demo && /^https:\/\//i.test(item.url)) {
    link.href = item.url;
    if (link.protocol === 'https:' && link.hostname && !link.username && !link.password) {
      link.setAttribute('aria-label', item.name + ' · Statusseite in neuem Tab öffnen');
      link.hidden = false;
    }
  }
  const status = !item.enabled ? 'disabled' :
    item.failed || !Object.hasOwn(providerClasses, item.status) ? 'unknown' : item.status;
  const badge = row.querySelector('.tag');
  badge.className = 'tag ' + providerClasses[status];
  badge.textContent = statuses[status];
  const details = row.querySelector('.providerDetails');
  details.textContent = '';
  const times = [];
  if (item.enabled) {
    if (item.failed) details.textContent = 'Abruf fehlgeschlagen. Ob eine Störung vorliegt, ist offen.';
    else if (!item.checked_at) details.textContent = 'Erste Abfrage steht aus';
    else if (item.affected?.length) details.textContent = 'Betroffen · ' + item.affected.join(', ');
    if (item.checked_at) times.push('Abfrage · ' + new Date(item.checked_at).toLocaleString('de-DE'));
    if (item.updated_at && item.updated_at !== item.checked_at)
      times.push('Zuletzt erfolgreich · ' + new Date(item.updated_at).toLocaleString('de-DE'));
  }
  row.querySelector('.providerTime').textContent = times.join('\n');
  providerRules(row, item, revision, demo, saved);
  const control = row.querySelector('.switch');
  if (viewer()) {
    control.parentElement.hidden = true;
    return;
  }
  control.setAttribute('aria-label', item.name + ' · Status abfragen');
  control.checked = item.enabled;
  control.disabled = demo;
  control.onchange = () => {
    const enabled = control.checked;
    control.checked = item.enabled;
    if (demo) return;
    if (enabled && row.querySelector('form').dataset.original &&
        !confirm('Für ' + item.name + ' gibt es ungespeicherte Regeln. Abfrage mit den zuletzt gespeicherten Regeln einschalten?')) return;
    if (enabled && notificationsLive() &&
      !confirm('Auch eine bereits laufende Störung bei ' + item.name + ' kann sofort gemeldet werden. Statusabfrage einschalten?')) return;
    loadProviders({ revision, id: item.id, enabled });
  };
}

function showProviders(data, savedID) {
  const demo = data.demo || state.config.demo;
  const list = $('providerList');
  const active = data.providers.filter(p => p.enabled).length;
  $('providerCount').textContent = active + ' von ' + data.providers.length + ' aktiv';
  $('providerNotice').textContent = demo
    ? 'Demo mit Beispieldaten. Schalter und Regeln sind schreibgeschützt. Es erfolgen keine externen Abfragen.'
    : 'Alle Abfragen sind anfangs ausgeschaltet. Pro aktivierter Quelle ruft die Zentrale alle ' +
      data.interval_seconds / 60 + ' Minuten den öffentlichen Status per HTTPS ab, auch im Vorschaumodus. ' +
      'Der Anbieter sieht dabei die öffentliche IP-Adresse des Anschlusses. Lokale Protokolle und Zugangsdaten bleiben vor Ort.';
  // Keep the focused switch or link in place while the status changes.
  data.providers.forEach((item, index) => {
    if (!list.children[index]) list.append($('providerTemplate').content.cloneNode(true));
    providerRow(list.children[index], item, data.revision, demo, item.id === savedID);
  });
  while (list.children.length > data.providers.length) list.lastElementChild.remove();
  $('providerError').hidden = true;
}

async function loadProviders(change) {
  if (page !== 'providers' || !state || document.hidden) return;
  if (!change && providerRequest && !providerRequest.signal.aborted) return;
  if (change && (viewer() || state.config.demo || $('providerList').getAttribute('aria-busy') === 'true')) return;
  providerRequest?.abort();
  const controller = new AbortController();
  providerRequest = controller;
  const options = { headers: { 'X-Monitor': '1' }, mode: 'same-origin', redirect: 'error', signal: controller.signal };
  $('providerRefresh').disabled = true;
  if (change) {
    options.method = 'POST';
    options.headers['Content-Type'] = 'application/json';
    options.body = JSON.stringify(change);
    $('providerList').setAttribute('aria-busy', 'true');
    $('providerList').querySelectorAll('fieldset, .switch').forEach(el => { el.disabled = true; });
    $('providerCount').textContent = 'Wird gespeichert …';
  }
  try {
    const data = await request('/api/providers', options);
    if (controller.signal.aborted) return;
    showProviders(data, change?.rules || change?.inherit ? change.id : null);
    if (change?.rules) toast('Eigene Alarmregeln gespeichert');
    else if (change?.inherit) toast('Globale Alarmregeln übernommen');
    else if (change) toast(change.enabled ? 'Statusabfrage eingeschaltet' : 'Statusabfrage ausgeschaltet');
  } catch (error) {
    if (controller.signal.aborted) return;
    $('providerCount').textContent = 'Stand unbekannt';
    $('providerError').textContent = change
      ? 'Änderung nicht bestätigt. ' + error.message + ' Bitte den aktuellen Stand erneut abrufen.'
      : 'Der angezeigte Stand kann veraltet sein. Die Zentrale wird automatisch erneut abgefragt.';
    $('providerError').hidden = false;
    if (change) toast($('providerError').textContent);
  } finally {
    if (providerRequest === controller) {
      providerRequest = null;
      $('providerList').removeAttribute('aria-busy');
      if (change) $('providerList').querySelectorAll('fieldset, .switch').forEach(el => { el.disabled = false; });
      $('providerRefresh').disabled = false;
    }
  }
}
$('providerRefresh').onclick = () => loadProviders();
document.addEventListener('visibilitychange', () => loadProviders());
setInterval(loadProviders, 15000);

const spectrum = (() => {
  const plans = {
    eu868: [863000000, 870000000],
    uplink: [380012500, 384987500],
    downlink: [390012500, 394987500],
    tetra: [380012500, 394987500],
    custom: [150000000, 960000000],
  };
  const labels = {
    disabled: ['Pausiert', 'disabled'], waiting: ['Wartet', 'waiting'], offline: ['Messausfall', 'offline'],
    learning: ['Lernphase', 'flow'], clear: ['Unauffällig', 'online'], pending: ['In Prüfung', 'partial'],
    warning: ['Warnung', 'partial'], escalated: ['Eskalation', 'offline'],
  };
  const dialog = $('spectrumEditor'), form = $('bandForm'), f = form.elements;
  const cards = new Map(), list = $('spectrumBands');
  const number = (n, digits = 1) => n.toLocaleString('de-DE', { maximumFractionDigits: digits });
  const mhz = hz => number(hz / 1000000, 6);
  const readonly = () => !view || view.demo || state?.config.demo || viewer();
  const visible = () => page === 'spectrum' && !document.hidden && state;
  const receiver = id => view.nodes.find(n => n.id === id);
  const units = { start_hz: 6, end_hz: 6, step_hz: 3 };
  const parameters = ['name', 'node', 'port', 'profile', 'mode', 'enabled', ...Object.keys(units),
    'threshold_dbm', 'delta_db', 'warn_seconds', 'alarm_seconds'];
  let view, editing, timer, reader, writing = false;

  function rangeText(b) {
    if (b.profile === 'tetra') return '380,0125–384,9875 und 390,0125–394,9875 MHz · 400 Messpunkte';
    if (b.start_hz === b.end_hz) return mhz(b.start_hz) + ' MHz · ein Messpunkt';
    return mhz(b.start_hz) + '–' + mhz(b.end_hz) + ' MHz · ' +
      ((b.end_hz - b.start_hz) / b.step_hz + 1) + ' Messpunkte';
  }

  // Shift decimal digits directly so a fractional hertz cannot be rounded onto the grid.
  function toHz(value, digits) {
    const parts = /^(\d{1,3})(?:[,.](\d+))?$/.exec(value.trim());
    if (!parts || parts[2]?.length > digits) return NaN;
    return Number(parts[1] + (parts[2] || '').padEnd(digits, '0'));
  }

  function draft() {
    const b = { id: editing.id };
    for (const key of parameters) {
      const field = f.namedItem(key);
      if (Object.hasOwn(units, key)) b[key] = toHz(field.value, units[key]);
      else b[key] = field.type === 'checkbox' ? field.checked : field.type === 'number' ? field.valueAsNumber : field.value.trim();
    }
    return b;
  }

  function showPorts() {
    const n = receiver(f.node.value);
    const ports = n?.ports || [];
    const options = $('spectrumPorts');
    if (ports.length !== options.options.length || ports.some((port, i) => port !== options.options[i].value))
      options.replaceChildren(...ports.map(port => new Option(port, port)));
    const text = [
      n?.online ? (ports.length ? 'Erkannt · ' + ports.join(', ') + '.' : 'Kein Meshstick erkannt.') : 'Messstelle nicht verbunden.',
      n?.error,
      f.node.value === 'central' ? '' : 'Am Client einmalig in der Einrichtung oder mit ARGUSWACHT_MESHSTICK=1 freigeben.',
      'USB-Port auswählen oder vorab eintragen.',
    ];
    $('bandPortHelp').textContent = text.filter(Boolean).join(' ');
  }

  function profileDefaults() {
    const profile = f.profile.value;
    const [min, max] = profile === 'custom' ? plans.eu868 : plans[profile];
    $('bandRange').hidden = profile === 'tetra';
    f.start_hz.disabled = f.end_hz.disabled = profile === 'tetra';
    f.start_hz.value = mhz(min);
    f.end_hz.value = mhz(max);
    f.step_hz.value = '25';
    f.step_hz.readOnly = !['eu868', 'custom'].includes(profile);
    f.mode.value = ['uplink', 'downlink', 'tetra'].includes(profile) ? 'adaptive' : 'busy';
  }

  function rangeError(b) {
    if (b.profile === 'tetra') return [];
    const [min, max] = plans[b.profile];
    for (const key of Object.keys(units)) {
      if (!Number.isInteger(b[key])) return [key, 'Zahl mit höchstens ' + units[key] + ' Nachkommastellen eingeben.'];
    }
    const bounds = 'Frequenz zwischen ' + mhz(min) + ' und ' + mhz(max) + ' MHz wählen.';
    if (b.start_hz < min || b.start_hz > max) return ['start_hz', bounds];
    if (b.end_hz < b.start_hz) return ['end_hz', 'Das Ende muss mindestens der Startfrequenz entsprechen.'];
    if (b.end_hz > max) return ['end_hz', bounds];
    if (b.step_hz < 25000 || b.step_hz > 500000) return ['step_hz', 'Schritte von 25 bis 500 kHz wählen.'];
    if (f.step_hz.readOnly && (b.start_hz - min) % 25000)
      return ['start_hz', 'Das 25-kHz-Raster beginnt bei ' + mhz(min) + ' MHz.'];
    if ((b.end_hz - b.start_hz) % b.step_hz) return ['end_hz', 'Die Schrittweite muss genau bis zum Endpunkt führen.'];
    if ((b.end_hz - b.start_hz) / b.step_hz >= 400) return ['end_hz', 'Höchstens 400 Messpunkte pro Band wählen.'];
    return [];
  }

  function validate() {
    const b = draft(), [invalid, issue] = rangeError(b);
    const adaptive = b.mode === 'adaptive';
    $('bandDelta').hidden = !adaptive;
    f.delta_db.disabled = !adaptive;
    if (!adaptive && !(b.delta_db >= 3 && b.delta_db <= 40)) b.delta_db = 12;
    $('bandModeHelp').textContent = adaptive
      ? 'Die ersten 30 Durchläufe bilden die Referenz. In dieser Zeit sollte der Funkbetrieb typisch sein.'
      : 'Der Pegel muss am selben Messpunkt für die gewählte Dauer die Schwelle erreichen.';
    $('bandRangeHelp').textContent = issue || rangeText(b) + ' · ' + number(b.step_hz / 1000, 3) + ' kHz Raster';
    $('bandRangeHelp').classList.toggle('invalid', !!issue);
    for (const key of Object.keys(units)) f.namedItem(key).setCustomValidity(key === invalid ? issue : '');
    f.namedItem('name').setCustomValidity(/^[\p{L}0-9 ._()\-]+$/u.test(b.name) ? '' :
      'Buchstaben, Ziffern, Leerzeichen, Punkte, Klammern, Binde- und Unterstriche verwenden.');
    f.port.required = b.enabled;
    const taken = b.enabled && b.port && view.bands.find(x => x.id !== b.id && x.enabled && x.node === b.node && x.port === b.port);
    const validPort = /^usb-(?:0|[1-9]\d{0,2}|w[0-9a-f]{16})-[1-9]\d{0,2}(?:\.[1-9]\d{0,2}){0,6}$/.test(b.port) &&
      b.port.slice(4).split(/[.-]/).every(part => part.startsWith('w') || Number(part) <= 255);
    f.port.setCustomValidity(b.port && !validPort ? 'USB-Port wie usb-1-2.4 oder usb-w0123456789abcdef-2.4 eingeben.' :
      taken ? 'Dieser Port misst bereits das Band „' + taken.name + '“.' : '');
    f.alarm_seconds.setCustomValidity(b.alarm_seconds <= b.warn_seconds ? 'Der Alarm muss später als die Warnung erfolgen.' : '');
    return b;
  }

  function edit(b) {
    if (writing || readonly()) return;
    editing = { revision: view.revision, id: b?.id || '' };
    form.reset();
    $('bandTitle').textContent = b ? 'Band bearbeiten' : 'Band hinzufügen';
    $('bandError').hidden = true;
    const id = b?.node || 'central';
    f.node.replaceChildren(...view.nodes.map(n => new Option(n.name, n.id)));
    if (!receiver(id)) f.node.add(new Option(id === 'central' ? 'Zentrale' : id, id));
    f.node.value = id;
    f.profile.value = b?.profile || 'eu868';
    profileDefaults();
    const values = b || { threshold_dbm: -85, delta_db: 12, warn_seconds: 60, alarm_seconds: 300, enabled: false };
    for (const key of parameters) {
      if (!(key in values)) continue;
      if (key === 'enabled') f.enabled.checked = values.enabled;
      else if (Object.hasOwn(units, key)) f.namedItem(key).value = number(values[key] / 10 ** units[key], units[key]);
      else f.namedItem(key).value = values[key];
    }
    showPorts();
    validate();
    dialog.showModal();
    dialog.scrollTop = 0;
  }
  $('spectrumAdd').onclick = () => edit();
  $('bandCancel').onclick = $('bandClose').onclick = () => { if (!writing) dialog.close(); };
  dialog.oncancel = e => { if (writing) e.preventDefault(); };
  form.oninput = () => {
    $('bandError').hidden = true;
    validate();
  };
  f.node.onchange = () => {
    f.port.value = '';
    showPorts();
    validate();
  };
  f.profile.onchange = () => { profileDefaults(); validate(); };
  f.mode.onchange = validate;
  form.onsubmit = e => {
    e.preventDefault();
    const band = validate();
    if (form.reportValidity()) change('save', band, editing.revision);
  };

  function change(action, band, revision = view.revision) {
    if (readonly() || writing || !visible()) return;
    if (action === 'delete' && !confirm('Band „' + band.name + '“ mit seiner Referenz löschen?')) return;
    if (action === 'reset' && !confirm('Referenz für „' + band.name + '“ verwerfen und aus 30 neuen Durchläufen lernen?')) return;
    if (action === 'save' && band.enabled && !confirm('Die Messung belegt den Empfangsteil an ' +
      (receiver(band.node)?.name || band.node) + ' · ' + band.port +
      '. Für dieses Band einen eigenen Stick verwenden. Messung einschalten oder aktualisieren?')) return;
    const data = action === 'save'
      ? Object.fromEntries(['id', ...parameters].map(key => [key, band[key]])) : { id: band.id };
    load({ action, revision, band: data });
  }

  const palette = document.createElement('canvas').getContext('2d');
  const gradient = palette.createLinearGradient(0, 0, 101, 0);
  ['#162e55', '#177aaf', '#27d0be', '#f8d570', '#f46943'].forEach((color, i) => gradient.addColorStop(i / 4, color));
  palette.fillStyle = gradient;
  palette.fillRect(0, 0, 101, 1);
  const colors = new Uint32Array(palette.getImageData(0, 0, 101, 1).data.buffer);

  function addSweep(card, b) {
    const { history } = card;
    if (history.width !== b.levels.length) history.width = b.levels.length;
    const ctx = history.getContext('2d');
    ctx.drawImage(history, 0, 1);
    const line = ctx.createImageData(history.width, 1);
    const samples = new Uint32Array(line.data.buffer);
    b.levels.forEach((value, i) => { samples[i] = colors[Math.min(100, Math.round(value + 130))]; });
    ctx.putImageData(line, 0, 0);
    card.at = b.at;
  }

  function draw(card) {
    const { canvas, history, band: b } = card;
    const width = canvas.clientWidth, height = canvas.clientHeight;
    if (!width || !card.at) return;
    const scale = Math.min(window.devicePixelRatio || 1, 2);
    canvas.width = width * scale;
    canvas.height = height * scale;
    const ctx = canvas.getContext('2d');
    ctx.scale(scale, scale);
    const left = 39, right = width - 10, top = 12, bottom = 136;
    const split = b.profile === 'tetra', gap = split ? 14 : 0;
    const span = right - left - gap, count = b.levels.length;
    const x = i => left + span * (i + 0.5) / count + (split && i >= 200 ? gap : 0);
    const y = dbm => top - dbm / 130 * (bottom - top);
    ctx.font = '11px system-ui, sans-serif';
    ctx.fillStyle = '#b6cee4';
    ctx.textAlign = 'right';
    ctx.lineWidth = 1;
    for (let db = 0; db >= -120; db -= 30) {
      ctx.fillText(db, left - 6, y(db) + 4);
      ctx.strokeStyle = '#29445e';
      ctx.beginPath();
      ctx.moveTo(left, y(db));
      ctx.lineTo(right, y(db));
      ctx.stroke();
    }
    ctx.fillText('dBm', left - 6, bottom + 12);
    ctx.imageSmoothingEnabled = false;
    const segments = split ? [plans.uplink, plans.downlink] : [[b.start_hz, b.end_hz]];
    segments.forEach(([start, end], part) => {
      const n = count / segments.length, w = span / segments.length;
      const from = part * n, l = left + part * (w + gap);
      ctx.beginPath();
      ctx.strokeStyle = '#f9b753';
      ctx.setLineDash([5, 4]);
      ctx.moveTo(l, y(b.threshold_dbm));
      ctx.lineTo(l + w, y(b.threshold_dbm));
      ctx.stroke();
      ctx.setLineDash([]);
      ctx.beginPath();
      ctx.strokeStyle = '#60e1e6';
      ctx.lineWidth = 1.6;
      for (let i = from; i < from + n; i++) ctx.lineTo(x(i), y(b.levels[i]));
      ctx.stroke();
      ctx.fillStyle = '#d6e6f4';
      ctx.textAlign = 'center';
      if (split && w < 185) ctx.fillText(part ? 'Downlink' : 'Uplink', l + w / 2, 158);
      else if (n === 1) ctx.fillText(mhz(start) + ' MHz', l + w / 2, 158);
      else {
        ctx.textAlign = 'left';
        ctx.fillText(mhz(start) + ' MHz', l, 158);
        ctx.textAlign = 'right';
        ctx.fillText(mhz(end) + ' MHz', l + w, 158);
      }
      ctx.fillStyle = '#0b192c';
      ctx.fillRect(l, 174, w, 96);
      ctx.drawImage(history, from, 0, n, history.height, l, 174, w, 96);
    });
    ctx.textAlign = 'right';
    ctx.fillStyle = '#b6cee4';
    ctx.fillText('Neu', left - 6, 185);
    ctx.fillText('Älter', left - 6, 269);
    const hz = b.reading.frequency_hz;
    const index = (hz - b.start_hz) / b.step_hz - (split && hz >= plans.downlink[0] ? 200 : 0);
    if (Number.isInteger(index) && index >= 0 && index < count) {
      ctx.beginPath();
      ctx.fillStyle = '#fff';
      ctx.arc(x(index), y(b.levels[index]), 3.3, 0, 2 * Math.PI);
      ctx.fill();
    }
  }

  function makeCard(id) {
    const el = $('spectrumCard').content.firstElementChild.cloneNode(true);
    const canvas = el.querySelector('canvas'), history = document.createElement('canvas');
    history.height = 60;
    const card = { el, canvas, history };
    el.querySelector('.bandActions').onclick = event => {
      const b = card.band;
      switch (event.target.dataset.band) {
        case 'edit': edit(b); break;
        case 'toggle':
          if (!b.port) edit({ ...b, enabled: true });
          else change('save', { ...b, enabled: !b.enabled });
          break;
        case 'reset': change('reset', b); break;
        case 'delete': change('delete', b); break;
      }
    };
    list.append(el);
    cards.set(id, card);
    return card;
  }

  function showBand(b) {
    const card = cards.get(b.id) || makeCard(b.id);
    const field = name => card.el.querySelector('.band' + name);
    const measurement = b.reading, n = receiver(b.node);
    const status = b.enabled ? measurement.status : 'disabled';
    const [label, color] = labels[status] || ['Stand unbekannt', 'info'];
    field('Name').textContent = b.name;
    field('Source').textContent = [n?.name || b.node, b.port || 'Port offen', rangeText(b)].join(' · ');
    field('Status').className = 'bandStatus status ' + color;
    field('Status').textContent = label;
    const titles = { loss: 'Erwarteter Träger fehlt', rise: 'Ungewöhnlicher Pegelanstieg', busy: 'Anhaltende Belegung' };
    const messages = { disabled: 'Messung pausiert', waiting: 'Erster Durchlauf steht aus',
      offline: 'Keine aktuelle Messung', learning: 'Referenz wird gelernt', clear: 'Aktueller Messpunkt' };
    field('Reading').textContent = (messages[status] || titles[measurement.kind] || label) +
      (status === 'learning' ? ' · ' + measurement.learned + '/30' : '') +
      (measurement.seconds > 0 && ['pending', 'warning', 'escalated'].includes(status)
        ? ' · ' + number(measurement.seconds) + ' s' : '');
    field('Reason').textContent = measurement.reason || (status === 'offline' ? n?.error || '' : '');
    field('Plan').textContent = (b.mode === 'adaptive' ? 'Lernend · ' + number(b.delta_db) + ' dB Abweichung' : 'Dauerbelegung') +
      ' · Warnung ab ' + number(b.warn_seconds) + ' s · Alarm ab ' + number(b.alarm_seconds) + ' s';
    field('Time').textContent = b.at ? 'Letzte Messung · ' + new Date(b.at).toLocaleString('de-DE') : '';
    field('Actions').hidden = readonly();
    card.el.querySelector('[data-band="toggle"]').textContent = b.enabled ? 'Pausieren' : b.port ? 'Einschalten' : 'Port zuweisen';
    const key = [b.node, b.port, b.profile, b.start_hz, b.end_hz, b.step_hz].join(':');
    if (card.key !== key || (status === 'disabled' && card.at)) {
      card.key = key;
      card.at = '';
      card.history.width = 0;
    }
    card.band = b;
    const size = b.profile === 'tetra' ? 400 : (b.end_hz - b.start_hz) / b.step_hz + 1;
    const current = ['learning', 'clear', 'pending', 'warning', 'escalated'].includes(status) &&
      b.at && b.levels?.length === size && size > 0 && size <= 400 && b.levels.every(x => Number.isFinite(x) && x >= -130 && x <= 0);
    field('Plot').hidden = !current;
    if (!current) return;
    field('Frequency').textContent = mhz(measurement.frequency_hz) + ' MHz';
    field('Level').textContent = number(measurement.peak_dbm) + ' dBm';
    field('Occupancy').textContent = number(measurement.occupancy) + ' %';
    field('Sweep').textContent = number(b.sweep_ms) + ' ms';
    field('Threshold').textContent = 'Schwelle ' + number(b.threshold_dbm) + ' dBm';
    card.canvas.setAttribute('aria-label', 'Empfangspegel und Wasserfall · ' + rangeText(b) + ' · ' +
      field('Frequency').textContent + ' bei ' + field('Level').textContent);
    if (b.at !== card.at) {
      addSweep(card, b);
      draw(card);
    }
  }

  function show(data) {
    view = data;
    const active = view.bands.filter(b => b.enabled && b.reading.status !== 'disabled').length;
    $('spectrumCount').textContent = active + ' von ' + view.bands.length + ' aktiv';
    const devices = view.nodes.filter(n => n.online && n.ports?.length);
    $('spectrumDevices').textContent = devices.length
      ? 'Erkannt · ' + devices.map(n => n.name + ' (' + n.ports.join(', ') + ')').join(' · ')
      : receiver('central')?.error || 'Kein Meshstick an den verbundenen Messstellen erkannt.';
    const channels = $('spectrumChannels');
    channels.hidden = readonly();
    if (!channels.hidden) {
      channels.querySelector('span').textContent = notificationSummary();
    }
    $('spectrumDemo').hidden = !(view.demo || state.config.demo);
    $('spectrumAdd').hidden = readonly();
    $('spectrumEmpty').hidden = view.bands.length > 0;
    if (viewer()) $('spectrumEmpty').textContent = 'Noch kein Band eingerichtet.';
    $('spectrumError').hidden = true;
    for (const [id, card] of cards) {
      if (!view.bands.some(b => b.id === id)) {
        card.el.remove();
        cards.delete(id);
      }
    }
    view.bands.forEach(showBand);
    if (dialog.open && !writing) {
      showPorts();
      validate();
    }
  }

  async function load(change) {
    if (!visible() || writing || (!change && reader)) return;
    clearTimeout(timer);
    reader?.abort();
    const controller = new AbortController();
    reader = controller;
    writing = !!change;
    const options = { headers: { 'X-Monitor': '1' }, mode: 'same-origin', redirect: 'error', signal: controller.signal };
    $('spectrumRefresh').disabled = true;
    if (change) {
      options.method = 'POST';
      options.headers['Content-Type'] = 'application/json';
      options.body = JSON.stringify(change);
      form.querySelector('fieldset').disabled = true;
      $('bandClose').disabled = list.inert = $('spectrumAdd').disabled = true;
    }
    let delay = 2000;
    const timeout = setTimeout(() => controller.abort(new Error('Die Zentrale antwortet nicht.')), 12000);
    try {
      const data = await request('/api/spectrum', options);
      if (controller.signal.aborted) return;
      if (change) {
        dialog.close();
        toast(change.action === 'reset' ? 'Referenz zurückgesetzt' : change.action === 'delete' ? 'Band gelöscht' : 'Band gespeichert');
      }
      show(data);
      if (!view.bands.some(b => b.enabled)) delay = 5000;
    } catch (error) {
      if (reader !== controller) return;
      delay = 5000;
      const box = $(change && dialog.open ? 'bandError' : 'spectrumError');
      box.textContent = change ? 'Änderung nicht bestätigt. ' + error.message :
        'Messstand nicht abrufbar. Die Anzeige kann veraltet sein. ' + error.message;
      box.hidden = false;
      if (!change) $('spectrumCount').textContent = 'Stand unbekannt';
    } finally {
      clearTimeout(timeout);
      if (controller === reader) {
        writing = false;
        reader = null;
        form.querySelector('fieldset').disabled = false;
        $('bandClose').disabled = list.inert = $('spectrumRefresh').disabled = false;
        $('spectrumAdd').disabled = readonly();
        if (visible()) timer = setTimeout(() => load(), delay);
      }
    }
  }
  function sync() {
    clearTimeout(timer);
    if (!visible()) {
      if (page !== 'spectrum') dialog.close();
      if (!writing) {
        reader?.abort();
        reader = null;
      }
      return;
    }
    cards.forEach(draw);
    load();
  }
  $('spectrumRefresh').onclick = () => load();
  document.addEventListener('visibilitychange', sync);
  window.addEventListener('resize', () => { if (visible()) cards.forEach(draw); });
  return { sync };

})();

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

function notificationsLive() {
  const c = state.config;
  return !c.demo && (c.enabled || c.messenger_enabled || state.local_notifications === 'ready');
}

function notificationSummary() {
  const c = state.config;
  if (c.demo) return 'Beispieldaten · Kein Versand';
  const ready = state.local_notifications === 'ready';
  if (!c.enabled && !c.messenger_enabled) {
    if (ready) return 'App im lokalen Netz';
    if (state.local_notifications === 'waiting') return 'App · Kein Gerät';
    if (state.local_notifications === 'unavailable') return 'App nicht verfügbar';
    return 'Versand aus';
  }
  if (c.delivery_mode === 'groupalarm') return 'Nur GroupAlarm';
  if (!ready) return 'GroupAlarm · App prüfen';
  return c.delivery_mode === 'both' ? 'App + GroupAlarm' : 'GroupAlarm · App als Backup';
}

function showNotificationStatus() {
  $('mode').textContent = $('sendState').textContent = notificationSummary();
  $('mode').classList.toggle('activeDelivery', notificationsLive() &&
    (state.config.delivery_mode === 'groupalarm' || state.local_notifications === 'ready'));
}

function showDeliveryChoice() {
  const mode = $('deliveryMode').value;
  const active = [$('send').checked && 'Alarm', $('messengerSend').checked && 'Messenger'].filter(Boolean);
  const badge = $('groupAlarmStatus');
  const changed = flows.some(f => $(f.toggle).checked !== flowEditor.config[f.enabled] ||
    $(f.input).value.trim() !== flowEditor.targets[f.field]);
  badge.textContent = changed ? 'Nicht gespeichert' : active.join(' + ') || 'Optional · Aus';
  badge.className = 'tag ' + (changed ? 'hintTag' : active.length ? 'ok' : 'info');
  const help = {
    app: 'Die App empfängt Meldungen, solange sie die Zentrale im lokalen Netz erreicht. GroupAlarm bleibt aus.',
    fallback: 'GroupAlarm hat Vorrang. Fehlt ein gewählter Flow oder bleibt die HTTP-Bestätigung aus, springt die App im lokalen Netz ein. Bei einer Zeitüberschreitung kann die Meldung auf beiden Wegen ankommen.',
    both: 'Die Zentrale stellt jede Meldung im lokalen Netz für die App bereit und ruft die gewählten aktiven GroupAlarm-Flows auf.',
    groupalarm: 'Nur aktive GroupAlarm-Flows senden. Bei einem Ausfall gibt es kein App-Backup.',
  };
  $('deliveryHelp').textContent = help[mode];
  const warnings = [];
  if (!state.config.demo) {
    if (mode !== 'groupalarm' && state.local_notifications !== 'ready') {
      warnings.push(state.local_notifications === 'waiting' ? 'Für App-Meldungen zuerst ein Gerät koppeln.'
        : state.local_notifications === 'off' ? 'Für App-Meldungen die lokale Alarmierung einschalten.'
        : 'Lokale Alarmierung ist derzeit nicht verfügbar.');
    }
    if (mode !== 'app' && !active.length) warnings.push('Unter „+ GroupAlarm“ mindestens einen Flow einschalten.');
    if (mode === 'groupalarm' && active.length === 1)
      warnings.push('Regeln nur für den ausgeschalteten Flow lösen keine Benachrichtigung aus.');
  }
  $('deliveryWarning').textContent = warnings.join(' ');
  $('deliveryWarning').hidden = !warnings.length;
}

function flowStatus(message, retry = false) {
  $('flowMessage').textContent = message;
  $('flowStatus').hidden = !message;
  $('reloadFlows').hidden = !retry;
}

function resetFlows() {
  flowEditor = null;
  $('deliveryFields').disabled = true;
  $('delivery').reset();
  $('groupAlarmExtra').open = false;
  $('deliveryHelp').textContent = $('deliveryWarning').textContent = $('groupAlarmStatus').textContent = '';
  $('deliveryWarning').hidden = true;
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
    $('deliveryMode').value = c.delivery_mode;
    $('deliveryMode').disabled = c.demo;
    $('groupAlarmExtra').open = c.enabled || c.messenger_enabled;
    showDeliveryChoice();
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
  local: 'Nur protokollieren',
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
  if (rule.code === 'service_unavailable' || rule.code === 'web_unavailable')
    description.append(node('p', 'minor', 'Für die Dienstabfrage auf Clients „native“ und mindestens eine Quelle für Systemanmeldungen einschalten. Ein Docker-Hinweis allein löst keinen Ausfallalarm aus.'));
  const controls = node('div', 'ruleControls');
  function addControl(field, caption) {
    const label = node('label', '', caption);
    field.setAttribute('aria-label', rule.title + ' · ' + caption);
    label.append(field);
    controls.append(label);
  }
  const unit = rule.threshold_unit || (rule.code.startsWith('web_') ? 'Treffer/Minute' : 'Fehlversuche');
  if (viewer()) {
    change.hidden = true;
    const values = [routeLabels[rule.route]];
    if (rule.threshold != null) values.unshift(rule.threshold + ' ' + unit);
    row.append(description, node('strong', '', values.join(' · ')));
    group.append(row);
    return;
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
    addControl(threshold, unit);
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
  if (threshold) defaults.push((rule.default_threshold ?? rule.threshold) + ' ' + unit);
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
        error = [rule.title + ' · Ganze Zahl', ...bounds, rule.threshold_unit, 'eingeben.'].filter(Boolean).join(' ');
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
      if (rule.code.startsWith('provider_')) {
        const link = node('a', 'textAction', viewer() ? 'Regeln je Anbieter ansehen' : 'Regeln je Anbieter festlegen');
        link.href = '#providers';
        heading.append(link);
      }
      group.append(heading);
      fields.append(group);
      groups.set(rule.group, group);
    }
    addRule(groups.get(rule.group), rule);
  }
  if (!groups.size) fields.append(empty('Keine Alarmregeln verfügbar.'));
  if (!viewer()) updateRules();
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
  if (viewer() || busy || !ruleEditor) return;
  updateRules();
  if ($('saveRules').disabled) return;
  const { changes, revision } = ruleEditor;
  if (notificationsLive()) {
    const active = notificationSummary();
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
  serverUpdates.sync();
  serverNames.clear();
  for (const h of state.hosts) if (h.display_name) serverNames.set(h.name, h.display_name);
  if (!viewer()) updateClientRequests();
  $('mode').hidden = page === 'providers' && !c.demo;
  showNotificationStatus();
  const sources = state.hosts.reduce((sum, h) => sum + h.services.length, 0);
  $('subtitle').textContent = {
    overview:
      'Lokales Netzwerk · ' +
      state.hosts.length +
      ' Server · ' +
      sources +
      (sources === 1 ? ' eingerichtete Quelle' : ' eingerichtete Quellen'),
    network: 'Zugänge einrichten, Prüfverfahren wählen und die Überwachung starten.',
    spectrum: 'Empfangspegel und Belegung an der Zentrale und an gekoppelten Clients.',
    providers: 'Öffentliche Meldungen der Anbieter. Prüfe deinen eigenen Zugang bei Bedarf vor Ort.',
    learning: viewer() ? 'Lernphase und Zugriffsmuster deiner Server.' : 'Prüfe die lokale KI und die Zugriffsmuster deiner Server.',
    events: 'Bis zu 300 Meldungen aus der letzten Stunde. Einträge öffnen für Details.',
    incidents: 'Durchsuche lokale Aufzeichnungen und öffne einen Eintrag für den zeitlichen Verlauf.',
    rules: viewer() ? 'Schwellen und Versandwege für Server und Anbieter.' : 'Schwellen und Versandwege für Server und Anbieter festlegen.',
    users: owner() ? 'Persönliche Zugänge zur Zentrale verwalten.' : 'Deine Rolle und dein Zugang zur Zentrale.',
    groupalarm: 'Meldungen im lokalen Netz empfangen und optional GroupAlarm zuschalten.',
  }[page];
  if (['learning', 'providers', 'spectrum', 'users'].includes(page)) return;
  if (page === 'incidents') return suggestIncidentHosts();
  if (page === 'rules') return renderRules();
  if (page === 'network') {
    accessList();
    loadClientUpdates();
  }
  else if (page === 'groupalarm') {
    form();
    loadMobile();
  }
  else {
    if (page === 'overview') servers();
    logs();
  }
}
$('delivery').oninput = (event) => {
  const { config, targets } = flowEditor;
  const mode = $('deliveryMode');
  if (event.target === mode) {
    if (mode.value === 'app') {
      for (const f of flows) {
        $(f.toggle).checked = false;
        updateFlow(f);
      }
    } else {
      $('groupAlarmExtra').open = true;
    }
  } else if (flows.some(f => event.target === $(f.toggle) || event.target === $(f.input))) {
    if (flows.some(f => $(f.toggle).checked)) {
      if (mode.value === 'app') mode.value = 'fallback';
    } else if (event.target.type === 'checkbox') {
      mode.value = 'app';
    }
  }
  showDeliveryChoice();
  flowEditor.dirty =
    mode.value !== config.delivery_mode ||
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
  const patch = { cooldown: Number($('cooldown').value), delivery_mode: $('deliveryMode').value };
  for (const f of flows) {
    const error = updateFlow(f);
    if (error) {
      $('groupAlarmExtra').open = true;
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
  if (patch.delivery_mode !== 'app' && !patch.enabled && !patch.messenger_enabled) {
    $('groupAlarmExtra').open = true;
    $('result').textContent = 'Mindestens einen GroupAlarm-Flow einschalten oder „Nur App“ wählen.';
    $('deliveryMode').focus();
    return;
  }
  if (sameTrigger(alarm, messenger)) {
    $('groupAlarmExtra').open = true;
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
  if (config.delivery_mode !== patch.delivery_mode) {
    if (patch.delivery_mode === 'app' && !confirm('Beide GroupAlarm-Flows ausschalten? Die gespeicherten URLs bleiben erhalten. Die App kann Meldungen nur im lokalen Netz abrufen.')) return;
    if (patch.delivery_mode === 'groupalarm' && !confirm('Automatische App-Meldungen auch bei Ausfall von GroupAlarm ausschalten?')) return;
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
const optionalSources = [...workloadSources, ...webSources];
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

let sshTemplates;
function sshSetupScript(templates, {account, passwordMode, key, fingerprint}, selected) {
  // Only allow single, validated tokens in the shell template. The SSH
  // password, target address and display name never enter this function.
  if (!/^[a-z_][a-z0-9_.-]{0,31}$/.test(account) || account === 'root')
    throw Error('Neues Dienstkonto eintragen, z. B. svc_monitor. Maximal 32 Zeichen, kein root.');
  if (key && !/^ssh-ed25519 [A-Za-z0-9+/]{68}$/.test(key))
    throw Error('Öffentlichen Anmeldeschlüssel prüfen.');
  if (fingerprint && !/^SHA256:[A-Za-z0-9+/]{43}$/.test(fingerprint))
    throw Error('Beim Fingerabdruck nur den SHA256-Wert eintragen.');
  const paths = {
    nginx: '/var/log/nginx/access.log /var/log/nginx/error.log',
    apache: '/var/log/apache2/access.log /var/log/apache2/error.log',
    mqtt: '/var/log/mosquitto/mosquitto.log',
  };
  const logs = Object.keys(paths).filter((name) => selected.includes(name)).map((name) => paths[name]);
  const checks = [], extras = [];
  if (selected.includes('docker')) {
    if (!templates.checks || !templates.docker) throw Error('Docker-Vorlagen fehlen.');
    checks.push(templates.checks);
    extras.push(templates.docker);
  }
  if (logs.length) {
    checks.push("command -v setfacl >/dev/null || fail 'Auf dem Zielserver zuerst sudo apt install acl ausführen.'");
    extras.push(templates.logs.replace('@LOGS@', logs.join(' ')));
  }
  return templates.account
    .replace('@CHECKS@', () => checks.join('\n'))
    .replace('@EXTRAS@', () => extras.join('\n'))
    .replaceAll('@ACCOUNT@', account)
    .replace('@LOGIN@', passwordMode ? 'password' : 'key')
    .replace('@KEY@', key)
    .replace('@FINGERPRINT@', fingerprint).trimEnd();
}

function linuxSetupPanel(saved) {
  const box = node('details', 'sshSetup');
  const passwordMode = saved ? saved.ssh_auth === 'password' : passwordLogin();
  const key = saved?.public_key || '';
  const options = node('div', 'sshSetupChoices');
  const status = node('div', 'sshSetupStatus');
  status.setAttribute('role', 'status');
  const preview = node('textarea');
  preview.readOnly = true;
  preview.spellcheck = false;
  preview.rows = 7;
  preview.setAttribute('aria-label', 'Skript für das Linux-Dienstkonto');
  const copy = actionButton('Skript kopieren', async () => {
    if (!update()) return;
    const script = preview.value;
    try {
      await navigator.clipboard.writeText(script);
      if (preview.value === script) status.textContent = 'Kopiert. Auf dem Linux-Zielserver ins Terminal einfügen.';
    } catch {
      preview.focus();
      preview.select();
      status.textContent = 'Skript markiert. Mit ⌘C oder Strg+C kopieren.';
    }
  }, 'primary');
  copy.disabled = true;
  const choices = new Map();
  for (const [id, label] of [['docker', 'Docker-Export'], ['nginx', 'Nginx'], ['apache', 'Apache'], ['mqtt', 'Mosquitto']]) {
    const field = node('input');
    field.type = 'checkbox';
    field.onchange = update;
    choices.set(id, field);
    const item = node('label');
    item.append(field, label);
    options.append(item);
  }
  const notes = node('div', 'sshSetupNotes');
  const steps = node('ol');
  steps.append(
    node('li', '', 'Skript prüfen und als Administrator auf dem Linux-Zielserver mit sudo ausführen.'),
    node('li', '', passwordMode
      ? 'Neues Passwort im Terminal verdeckt eingeben und in ArgusWacht verwenden. Die SSH-Passwortanmeldung muss bereits erlaubt sein.'
      : key ? 'Das Skript hinterlegt den öffentlichen Anmeldeschlüssel für dieses Konto.'
        : 'Angezeigten SHA256-Wert hier eintragen, Server speichern und unter „Einrichten“ den Anmeldeschlüssel kopieren. Im wartenden Terminal einfügen.'),
    node('li', '', passwordMode
      ? 'Unter „Einrichten“ den Fingerabdruck mit der Terminalausgabe vergleichen, bestätigen und den SSH-Zugang testen.'
      : 'Unter „Einrichten“ den SSH-Zugang testen. Danach die gewünschten Quellen einschalten.'),
  );
  const suggest = actionButton('svc_monitor einsetzen', () => {
    $('account').value = 'svc_monitor';
    $('account').dispatchEvent(new Event('input'));
  });
  box.append(node('summary', '', 'Neues SSH-Lesekonto einrichten · Linux'),
    node('p', '', 'Für Ubuntu und Debian mit systemd. Das neue Konto darf das gesamte Systemjournal lesen. Bestehende Konten bleiben unverändert.'),
    suggest, steps, node('strong', '', 'Zusätzlich vorbereiten (optional)'), options, notes,
    preview, copy, status);
  function update() {
    const account = saved ? saved.account : $('account').value.trim();
    const fingerprint = saved ? saved.fingerprint || '' : passwordMode ? '' : $('fingerprint').value.trim();
    suggest.hidden = !!account;
    const selected = [...choices].filter(([, input]) => input.checked).map(([id]) => id);
    notes.replaceChildren();
    if (selected.includes('docker'))
      notes.append(node('p', '', 'Installiert und startet einen eigenen Exportdienst mit Root-Rechten und Logrotation. Nur für neue Exporte mit Docker Engine und logrotate. Das Lesekonto erhält keinen Docker-Zugriff.'));
    if (selected.some(id => id !== 'docker'))
      notes.append(node('p', '', 'Benötigt das Paket acl. Nur vorhandene Protokolldateien auf dem Host werden freigegeben. Rechte nach der Logrotation prüfen.'));
    copy.disabled = true;
    preview.hidden = true;
    preview.value = '';
    if (!sshTemplates || !box.open) return false;
    try {
      preview.value = sshSetupScript(sshTemplates, {account, passwordMode, key, fingerprint}, selected);
      preview.hidden = copy.disabled = false;
      status.textContent = 'Neues Konto · ' + account + ' · ' + (passwordMode ? 'Passwort wird im Terminal gesetzt' : 'SSH-Schlüssel');
      return true;
    } catch (error) {
      status.textContent = error.message;
      return false;
    }
  }
  box.ontoggle = async () => {
    if (box.open && !sshTemplates) {
      status.textContent = 'Skript wird geladen …';
      try {
        sshTemplates = await request('/ssh-setup.json');
      } catch {
        status.textContent = 'Skript konnte nicht geladen werden. Zum erneuten Laden schließen und öffnen.';
        return;
      }
    }
    update();
  };
  box.addEventListener('setupchange', update);
  update();
  return box;
}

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
  $('identityFields').disabled = $('identityFields').hidden = !adaptive();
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
  $('webSourceNote').hidden = !webSources.some((id) => $(id + 'Input').checked);
  $('sshAuth').disabled = $('sshAuthLabel').hidden = win();
  $('accountLabel').textContent = win() ? 'Windows-Domänenkonto' : 'Linux-Dienstkonto';
  $('account').placeholder = win() ? 'wache\\svc_monitor' : 'svc_monitor';
  $('accountHelp').textContent = usePassword
    ? 'Das Konto benötigt Passwortanmeldung über SSH und Leserechte im systemd-Journal.'
    : (win()
        ? 'Windows benötigt OpenSSH Server mit cmd.exe und Leserechte für das Sicherheitsprotokoll.'
        : 'Das Konto benötigt SSH-Zugriff und Leserechte im systemd-Journal.') +
      ' Die Zentrale erzeugt einen eigenen Schlüssel für diesen Server.';
  const setup = $('sshSetupSlot');
  setup.replaceChildren();
  if (direct() && !win() && !demo && !viewer()) setup.append(linuxSetupPanel());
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
  for (const row of $('grants').children) accountServices(row, row.querySelector('select').value);
  for (const row of $('identities').children) accountServices(row, row.querySelector('select').value, true);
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
  for (const name of optionalSources)
    $(name + 'Input').checked = !!h?.collectors.includes(name) && (h.method === 'collector' || !webSources.includes(name));
  $('ssoInput').checked = h?.collectors.includes('keycloak') || false;
  $('applications').value = (h?.applications || []).join(', ');
  $('grants').replaceChildren();
  $('identities').replaceChildren();
  serverFields();
  for (const id of h?.identities || []) addAccount(id, true);
  for (const g of h?.allow || []) addAccount(g);
  $('serverEditor').showModal();
  $('serverEditor').scrollTop = 0;
}

function accountServices(row, selected, identity = false) {
  const select = row.querySelector('select'),
    choices = [];
  if (direct() || $('nativeInput').checked)
    choices.push(...(win() ? ['rdp', 'network', 'interactive'] : ['ssh']));
  if (direct() && editing?.method === 'ssh') {
    choices.push(...editing.collectors.filter((id) => id === 'keycloak' || workloadSources.includes(id)));
  } else if (!direct()) {
    if ($('ssoInput').checked) choices.push('keycloak');
    choices.push(...workloadSources.filter((name) => $(name + 'Input').checked), ...apps().filter((id) => !webSources.includes(id)));
  }
  select.replaceChildren();
  if (identity || !choices.length || (selected && !choices.includes(selected)))
    select.append(new Option('Dienst auswählen', ''));
  for (const value of choices) {
    if (!identity || value !== 'docker') select.append(new Option(service(value), value));
  }
  if (choices.includes(selected)) select.value = selected;
  select.onchange();
}

function actionButton(text, action, cls = 'textAction') {
  const el = node('button', cls, text);
  el.type = 'button';
  el.onclick = action;
  return el;
}
function addAccount(g = {}, identity = false) {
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
  const lookup = (name) => row.querySelector('[name="' + name + '"]');
  function hide(name, yes) {
    const input = lookup(name);
    input.disabled = input.parentElement.hidden = yes;
  }
  row.append(
    pair(
      field('Dienst', 'service', '', '', 'select'),
      field(identity ? 'Konto im Protokoll' : 'Freigegebenes Konto', 'user', g.user, win() ? 'WACHE\\dienst' : 'dienst'),
    ),
  );
  const sel = lookup('service');
  sel.required = lookup('user').required = true;
  if (identity) {
    row.append(
      field('Bereich (optional)', 'scope', g.scope, 'wache'),
      field('MQTT-Client-ID', 'client_id', g.client_id, 'sensor-01'),
      field('Gemeinsame Kennung', 'principal', g.principal, 'dienst-41'),
      actionButton('Zuordnung entfernen', () => row.remove()),
    );
    const actor = lookup('principal');
    actor.required = true;
    actor.maxLength = 63;
    actor.pattern = '[a-z0-9][a-z0-9\\-]{0,62}';
    actor.title = 'Kleinbuchstaben, Ziffern und Bindestriche. Mit Buchstabe oder Ziffer beginnen.';
    sel.onchange = () => {
      const kind = sel.value;
      const realm = kind === 'keycloak';
      const native = ['ssh', 'rdp', 'network', 'interactive'].includes(kind);
      lookup('user').placeholder = realm ? 'userId' : native && win() ? 'WACHE\\dienst' : 'dienst';
      lookup('scope').parentElement.firstChild.textContent = realm ? 'Keycloak-Realm-ID' : 'Bereich (optional)';
      lookup('scope').required = realm;
      lookup('client_id').required = kind === 'mqtt';
      hide('scope', !kind || native || workloadSources.includes(kind));
      hide('client_id', kind !== 'mqtt');
    };
    accountServices(row, g.service, true);
    $('identities').append(row);
    return;
  }
  row.append(
    field('Quellnetze (CIDR, durch Komma getrennt)', 'sources', g.sources?.join(', '), '10.40.0.10/32'),
    pair(
      field('Aktion', 'action', g.action, 'login'),
      field('Bereich (optional)', 'scope', g.scope, 'wache'),
    ),
    field('MQTT-Client-ID (optional)', 'client_id', g.client_id, 'sensor-01'),
    field('Gemeinsame Kennung für mehrere Dienste (optional)', 'principal', g.principal, 'dienst-41'),
    actionButton('Freigabe entfernen', () => row.remove()),
  );
  sel.onchange = () => {
    const native = ['ssh', 'rdp', 'network', 'interactive'].includes(sel.value);
    const kind = sel.value,
      docker = kind === 'docker',
      mqtt = kind === 'mqtt',
      kube = kind === 'kubernetes';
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
  accountServices(row, g.service);
  $('grants').append(row);
}
function registration() {
  const r = {
    name: $('alias').value.trim(),
    platform: $('platform').value,
    method: $('method').value,
    collectors: [],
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
    r.collectors.push(...optionalSources.filter((name) => $(name + 'Input').checked));
    if (apps().length) {
      if (apps().some((id) => webSources.includes(id)))
        throw Error('Nginx und Apache bitte über die Schalter für Webprotokolle auswählen.');
      r.collectors.push('json');
      r.applications = apps();
    }
    if (!r.collectors.length) throw Error('Bitte eine Quelle für den Sammler auswählen.');
  }
  r.allow = readAccounts('grants');
  if (adaptive()) r.identities = readAccounts('identities');
  return r;
}

function readAccounts(container) {
  return Array.from($(container).children, (row) => {
    const g = {};
    for (const el of row.querySelectorAll('input,select')) {
      const value =
        g.service === 'mqtt' && ['scope', 'client_id'].includes(el.name) ? el.value : el.value.trim();
      if (el.disabled || !value) continue;
      g[el.name] = el.name === 'sources' ? value.split(/[\s,]+/).filter(Boolean) : value;
    }
    return g;
  });
}

async function changeServer(operation, server, revision = state.config.revision, { password, display_name } = {}) {
  if (busy) throw Error('Eine Änderung wird noch gespeichert.');
  busy = true;
  try {
    const resp = await apiFetch('/api/servers', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Monitor': '1' },
      body: JSON.stringify({ revision, operation, server, password, display_name }),
    });
    if (!resp.ok) throw Error((await resp.json()).error || 'Server konnte nicht gespeichert werden.');
    if (operation === 'enroll') {
      const a = node('a');
      a.href = URL.createObjectURL(await resp.blob());
      a.download = 'identity-' + server.name + '.zip';
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 30000);
    }
    if (operation !== 'rename') accessOpen = operation === 'remove' ? null : server.name;
    accessSignature = lastHosts = '';
    state = await request('/api/state');
    if (location.hash !== '#network') location.hash = 'network';
    else render();
    if (operation === 'rename') {
      toast(display_name ? 'Anzeigename gespeichert' : 'Die Server-ID wird wieder angezeigt.');
      return;
    }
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
function renameServer({ name, display_name = '' }) {
  if (busy) return;
  const revision = state.config.revision;
  const dialog = $('renameServer'), field = $('displayName'), error = $('renameError');
  $('renameID').textContent = name;
  field.placeholder = name;
  field.value = display_name;
  field.oninput = () => {
    error.hidden = true;
    field.removeAttribute('aria-invalid');
  };
  field.oninput();
  $('cancelRename').onclick = () => dialog.close();
  dialog.oncancel = (e) => {
    if ($('saveRename').disabled) e.preventDefault();
  };
  $('renameForm').onsubmit = async (e) => {
    e.preventDefault();
    if ($('saveRename').disabled) return;
    const next = field.value.trim();
    if (next === display_name) return dialog.close();
    try {
      if (next && (!/^[\p{L}\p{Nd} ._()\-]{1,64}$/u.test(next) || !/[\p{L}\p{Nd}]/u.test(next)))
        throw Error('Verwende bis zu 64 Zeichen mit mindestens einem Buchstaben oder einer Ziffer. Leerzeichen, Punkte, Bindestriche, Unterstriche und Klammern sind erlaubt.');
      if (state.config.revision !== revision)
        throw Error('Die Einstellungen haben sich geändert. Bitte öffne „Umbenennen“ erneut.');
      $('saveRename').disabled = $('cancelRename').disabled = field.readOnly = true;
      await changeServer('rename', { name }, revision, { display_name: next });
      dialog.close();
      $('accessList').querySelector('[data-rename="' + CSS.escape(name) + '"]')?.focus({ preventScroll: true });
    } catch (err) {
      error.textContent = err.message;
      error.hidden = false;
      field.setAttribute('aria-invalid', 'true');
      field.focus();
    } finally {
      $('saveRename').disabled = $('cancelRename').disabled = field.readOnly = false;
    }
  };
  dialog.showModal();
  field.select();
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
    toast(serverLabel(name) + ' · ' + result.message);
  } catch (err) {
    toast(err.message);
  } finally {
    pendingTests.delete(name);
    if (page === 'network' || page === 'overview') render();
    refresh();
  }
}

function pairingNumber(p) {
  return p.id && typeof p.code === 'string' && /^\d{8}$/.test(p.code)
    ? p.code.slice(0, 4) + ' ' + p.code.slice(4) : '';
}

let requestEvents, displayedRequest, acceptedClient;
function watchClientRequests(enabled) {
  if (!enabled) {
    requestEvents?.close();
    requestEvents = null;
  } else if (!requestEvents && typeof EventSource === 'function') {
    // The existing status poll also picks up changes if the stream is unavailable.
    try {
      requestEvents = new EventSource('/api/pairing/events');
    } catch {
      return;
    }
    const stream = requestEvents;
    stream.onmessage = ({ data }) => {
      if (stream === requestEvents && data === 'changed') refresh();
    };
    stream.onerror = () => {
      stream.close();
      if (requestEvents === stream) requestEvents = null;
    };
  }
}
window.addEventListener('pagehide', () => watchClientRequests(false));

function requestError(message) {
  $('requestError').textContent = message;
  $('requestError').hidden = !message;
}

function presentClientRequest(p) {
  const dialog = $('clientRequest');
  if (dialog.open) dialog.close();
  displayedRequest = p.id;
  const sources = p.sources?.split(',') || [];
  const facts = $('requestFacts');
  facts.replaceChildren();
  for (const [label, value] of [
    ['Hostname', p.hostname],
    ['Vorgeschlagener Alias', p.name],
    ['Betriebssystem', p.platform === 'linux' ? 'Linux' : p.platform === 'windows' ? 'Windows' : 'Unbekannt'],
    ['Quell-IP', p.peer],
    ['Angefragte Quellen', sources.map((s) => s === 'native' ? 'Systemanmeldungen und Dienste (native)' : service(s)).join(', ')],
    ['Gültig bis', formatTime(p.expires) + ' Uhr'],
  ]) facts.append(node('dt', '', label), node('dd', '', value));
  $('requestCode').textContent = pairingNumber(p);
  $('requestCheck').textContent = p.conflict
    ? 'Der Alias „' + p.name + '“ ist bereits vergeben. Lehne die Anfrage ab. Für denselben Rechner kannst du unter „Server → Einrichten“ die bestehende Kopplung erneuern. Für einen anderen Rechner wähle beim Installieren einen freien Alias mit -name.'
    : 'Vergleiche alle acht Ziffern mit der Anzeige am Client. Nimm die Anfrage nur an, wenn beide Nummern übereinstimmen und du diesen Rechner erwartest.';
  $('requestNext').hidden = !!p.conflict;
  $('requestNext').textContent = 'Bestätige die Aufnahme anschließend im Terminal des Clients. ' +
    (sources.includes('native') ? 'Dann sendet er einmalig die Liste der laufenden Dienste. ' : '') +
    'Die Überwachung bleibt ausgeschaltet.';
  requestError('');
  $('rejectClient').onclick = () => changePairing('cancel', p.name, p.id, $('rejectClient'));
  $('acceptClient').onclick = () => changePairing('confirm', p.name, p.id, $('acceptClient'));
  dialog.showModal();
}

function showAcceptedClient(name) {
  accessOpen = name;
  const focus = () => $('clientPairing')?.focus();
  if (page === 'network') {
    accessList();
    focus();
  } else {
    window.addEventListener('hashchange', focus, { once: true });
    location.hash = 'network';
  }
}

function updateClientRequests() {
  const p = !state.config.demo && state.collector_address && state.pairing;
  const listening = !!p?.requests && p.revision === state.config.revision;
  const pending = listening && !!p.name && !!p.id;
  const approved = pending && p.approved;
  watchClientRequests(listening);
  $('clientRequests').hidden = !p;
  const sw = $('allowClients');
  sw.checked = listening;
  sw.disabled = !!p?.name || (!!p?.requests && !listening);
  const help = approved ? 'Warte auf die Bestätigung am Client ' + p.hostname + '.'
    : pending ? 'Eine Anfrage von ' + p.hostname + ' wartet auf deine Entscheidung.'
    : listening ? 'Bis ' + formatTime(p.expires) + ' Uhr geöffnet. Am Zielrechner „Client“ wählen, ' +
      state.collector_address + ' eingeben und das Feld für den ZIP-Pfad mit Enter überspringen.'
    : p?.name ? 'Schließe zuerst die Kopplung für ' + serverWithID(p.name) + ' ab.'
    : 'Für fünf Minuten kann ein neuer Client die Aufnahme anfragen. Du prüfst die Nummer vor der Freigabe.';
  if ($('requestHelp').textContent !== help) $('requestHelp').textContent = help;

  const dialog = $('clientRequest');
  if (pending && !approved) {
    if (displayedRequest !== p.id) presentClientRequest(p);
    $('acceptClient').disabled = !!p.conflict || !pairingNumber(p) || !p.hostname || !p.sources || !p.peer ||
      !['linux', 'windows'].includes(p.platform) || document.body.classList.contains('lost');
  } else if (displayedRequest) {
    if (dialog.open) dialog.close();
    displayedRequest = null;
    $('requestFacts').replaceChildren();
    $('requestCode').textContent = '';
    $('acceptClient').onclick = $('rejectClient').onclick = null;
  }

  if (approved) acceptedClient = p.name;
  const host = acceptedClient && state.hosts.find((h) => h.name === acceptedClient);
  if (!approved && (!p || !host || active(host.name))) acceptedClient = null;
  $('clientNotice').hidden = !pending && !acceptedClient;
  const action = $('clientNoticeAction');
  if ($('clientNotice').hidden) {
    if (action.onclick) {
      action.onclick = null;
      $('clientNoticeTitle').textContent = $('clientNoticeHelp').textContent = '';
    }
    return;
  }
  $('dismissClientNotice').hidden = pending;
  const title = approved ? 'Jetzt die Aufnahme im Terminal des Clients mit „j“ bestätigen'
    : pending ? 'Neue Clientanfrage von ' + p.hostname : 'Clientanfrage für ' + serverLabel(host.name) + ' angenommen';
  const message = approved ? p.name + ' · Bestätigung bis ' + formatTime(p.expires) + ' Uhr. Erst dann wird der Server angelegt.'
    : pending && p.conflict ? 'Der vorgeschlagene Alias ist bereits vergeben.'
    : pending ? 'Vergleiche die Nummer bis ' + formatTime(p.expires) + ' Uhr.'
    : host.running_services?.state === 'preview' ? 'Diensteliste empfangen. Die Überwachung ist ausgeschaltet.'
    : host.running_services?.state === 'preview_error' ? host.running_services.message
    : 'Der Server wurde angelegt. Die Überwachung bleibt ausgeschaltet.';
  if ($('clientNoticeTitle').textContent !== title) $('clientNoticeTitle').textContent = title;
  if ($('clientNoticeHelp').textContent !== message) $('clientNoticeHelp').textContent = message;
  action.textContent = approved ? 'Aufnahme abbrechen' : pending ? 'Anfrage prüfen' : 'Server öffnen';
  action.onclick = approved ? () => changePairing('cancel', p.name, p.id, action)
    : pending ? () => dialog.showModal() : () => showAcceptedClient(host.name);
}
$('allowClients').onchange = () => {
  const p = state.pairing;
  const sw = $('allowClients');
  sw.checked = !!p?.requests;
  if (!p || p.name) return;
  changePairing(p.requests ? 'cancel' : 'listen', '', p.id, sw);
};
$('reviewLater').onclick = () => $('clientRequest').close();
$('dismissClientNotice').onclick = () => {
  acceptedClient = null;
  $('clientNotice').hidden = true;
};

async function changePairing(operation, name, id, button) {
  const p = state.pairing;
  if (busy || !button.isConnected || button.disabled || !p || state.config.demo || id !== p.id) return;
  if (p.requests && (operation === 'open' || p.revision !== state.config.revision || name !== (p.name || ''))) return;
  if (operation === 'confirm' && (p.conflict || p.approved || !pairingNumber(p) || p.revision !== state.config.revision)) return;
  busy = button.disabled = true;
  try {
    const change = { operation, revision: state.config.revision };
    if (operation !== 'listen') change.name = name;
    if (operation === 'confirm' || operation === 'cancel') change.id = id;
    await request('/api/pairing', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Monitor': '1' },
      body: JSON.stringify(change),
    });
    if (p.requests && operation === 'confirm') {
      acceptedClient = name;
    }
    if (p.requests && operation === 'cancel') {
      if (p.approved) acceptedClient = null;
      state.pairing = {};
      watchClientRequests(false);
    }
    if (p.requests && $('clientRequest').open) $('clientRequest').close();
    state = await request('/api/state');
    render();
    if (p.requests) {
      if (operation === 'cancel') toast(p.approved ? 'Aufnahme abgebrochen.' : name ? 'Clientanfrage abgelehnt.' : 'Neue Clientanfragen ausgeschaltet.');
      else $('clientNoticeTitle').focus();
      return;
    }
    if (page === 'network' && accessOpen === name) $('clientPairing')?.focus({ preventScroll: true });
    if (operation === 'confirm') toast(serverLabel(name) + ' gekoppelt. Dienststatus prüfen und Überwachung einschalten.');
    if (operation === 'cancel') toast('Kopplung abgebrochen.');
  } catch (err) {
    if (p.requests && $('clientRequest').open) requestError(err.message);
    else toast(err.message);
  } finally {
    busy = button.disabled = false;
    if (button === $('allowClients')) updateClientRequests();
    refresh();
  }
}

function pairingCopy(label, value) {
  const box = node('div', 'pairingCopy');
  const code = node('code', '', value);
  const copy = actionButton(label, async () => {
    try {
      await navigator.clipboard.writeText(value);
      toast('In die Zwischenablage kopiert.');
    } catch {
      window.getSelection()?.selectAllChildren(code);
      toast('Bitte den markierten Text manuell kopieren.');
    }
  });
  box.append(code, copy);
  return box;
}

function pairingInstructions(panel, h, address) {
  const win = h.platform === 'windows';
  const sources = ['native', 'json', 'keycloak', win ? 'ipban' : 'fail2ban', ...optionalSources];
  // Copy only the expected public address and fixed source names into shell commands.
  if (!/^[a-z0-9-]+@[a-zA-Z0-9.:\[\]-]+:\d{1,5}#[a-zA-Z0-9_-]{64}$/.test(address) ||
      !address.startsWith(h.name + '@' + state.collector_address + '#') ||
      !h.collectors.length || !h.collectors.every((source) => sources.includes(source))) {
    panel.append(node('p', '', 'Kopplungsadresse oder Quellen ungültig. Kopplung abbrechen und Einstellungen prüfen.'));
    return;
  }
  const program = win ? '.\\monitor.exe install' : './install.sh';
  const command = program + " -pair '" + address + "' -sources '" + h.collectors.join(',') + "'";
  const manual = node('details');
  manual.append(
    node('summary', '', 'Kopplungsadresse für den Installationsassistenten'),
    node('p', '', '„Client“ wählen und die vollständige Adresse bei „Kopplungsadresse“ einfügen. Für die Quellen „' + h.collectors.join(',') + '“ eingeben.'),
    pairingCopy('Adresse kopieren', address),
  );
  panel.append(
    node('p', '', win
      ? 'Auf dem Windows-Server im Programmordner eine PowerShell als Administrator öffnen und diesen Befehl ausführen.'
      : 'Auf dem Linux-Server im ArgusWacht-Projektordner diesen Befehl als normaler Benutzer ausführen.'),
    pairingCopy('Befehl kopieren', command),
    node('p', '', 'Dienstkonto und Installationsordner wählen. Anschließend erscheint die Nummer auf beiden Geräten.'),
    manual,
  );
}

const pairingSnapshots = new WeakMap();
function updatePairing() {
  const panel = $('clientPairing');
  if (!panel) return;
  const h = state.hosts.find((host) => host.name === accessOpen);
  const p = state.pairing;
  const sig = JSON.stringify([p, state.config.revision]);
  if (sig === pairingSnapshots.get(panel)) return;
  pairingSnapshots.set(panel, sig);
  const hadFocus = panel.contains(document.activeElement);
  panel.replaceChildren();
  $('clientZip').hidden = !p.requests && p.name === h.name;
  const button = (operation, label, cls) =>
    actionButton(label, (e) => changePairing(operation, h.name, p.id, e.currentTarget), cls);
  if (p.requests) {
    panel.append(
      node('p', '', 'Schließe zuerst die Aufnahme neuer Clients ab, bevor du diesen Server erneut koppelst.'),
      actionButton(p.approved ? 'Zur offenen Bestätigung' : p.name ? 'Anfrage prüfen' : 'Zur Freigabe für neue Clients', () => {
        if (p.approved) $('clientNoticeTitle').focus();
        else if (p.name) $('clientNoticeAction').click();
        else $('allowClients').focus();
      }),
    );
  } else if (!p.name) {
    panel.append(
      node('strong', '', h.enrolled ? 'Clientzertifikat registriert' : 'Client ohne ZIP-Datei koppeln'),
      node('p', '', h.enrolled
        ? (active(h.name) ? '' : 'Prüfe den Clientdienst und schalte die Überwachung ein. ') +
          'Bei einer neuen Kopplung bleibt das bisherige Zertifikat bis zur Bestätigung gültig.'
        : 'Öffne die Kopplung für fünf Minuten. Vergleiche die Nummer auf dem Zielrechner mit der Nummer hier in der Zentrale.'),
      button('open', h.enrolled ? 'Client neu koppeln' : 'Kopplung starten', h.enrolled ? 'textAction' : 'primary'),
    );
  } else if (p.name !== h.name) {
    panel.append(
      node('p', '', 'Eine Kopplung für ' + serverWithID(p.name) + ' läuft bereits. Schließe sie zuerst ab oder brich sie ab.'),
      actionButton('Zur laufenden Kopplung', () => {
        accessOpen = p.name;
        accessList();
        $('clientPairing')?.focus();
      }),
    );
  } else {
    const actions = node('div', 'actions');
    panel.append(node('div', 'minor', serverWithID(h.name) + ' · Kopplung bis ' + formatTime(p.expires) + ' Uhr'));
    if (p.revision !== state.config.revision) {
      panel.append(node('p', '', 'Die Einstellungen haben sich geändert. Bitte die Kopplung abbrechen und neu starten.'));
    } else if (!p.code) {
      panel.append(node('strong', '', 'Warte auf den Client …'));
      pairingInstructions(panel, h, p.address);
    } else if (pairingNumber(p)) {
      panel.append(
        node('strong', '', 'Nummer mit dem Client vergleichen' + (p.peer ? ' · ' + p.peer : '')),
        node('div', 'pairingCode', pairingNumber(p)),
        node('p', '', 'Bestätige nur, wenn auf dem vorgesehenen Rechner dieselben acht Ziffern stehen. Bei Abweichungen die Kopplung abbrechen.'),
      );
      if (h.enrolled) panel.append(node('p', 'pairingWarning', 'Mit der Bestätigung wird das bisherige Zertifikat ungültig und die Überwachung dieses Servers pausiert.'));
      actions.append(button('confirm', 'Nummer stimmt überein · Koppeln', 'primary'));
    } else {
      panel.append(node('p', '', 'Keine gültige Vergleichsnummer. Bitte die Kopplung abbrechen.'));
    }
    actions.append(button('cancel', 'Kopplung abbrechen'));
    panel.append(actions);
  }
  if (hadFocus) panel.focus({ preventScroll: true });
}

const serverUpdates = (() => {
  const panel = $('serverUpdates'), link = $('serverUpdateLink'), badge = $('serverUpdateState');
  const check = $('serverUpdateCheck'), approve = $('serverUpdateApprove'), error = $('serverUpdateError');
  let status, loading = false, approving = false, next = 0, lastPage;

  function show(message) {
    panel.hidden = false;
    const { current, available, checked, checking, pending, result } = status || {};
    const time = Date.parse(checked);
    const problem = message || status?.error;
    const [label, color] = pending ? ['Update freigegeben', 'partial']
      : checking ? ['Prüfung läuft …', 'flow']
      : problem ? ['Stand prüfen', 'partial']
      : available ? ['Update verfügbar', 'flow']
      : time > 0 ? ['Aktuell', 'online'] : ['Noch nicht geprüft', ''];
    if (badge.textContent !== label) badge.textContent = label;
    badge.className = 'status ' + color;
    $('serverUpdateVersion').textContent = [
      current && 'Installiert ' + current,
      available && (pending ? 'Freigegeben ' : 'Verfügbar ') + available,
    ].filter(Boolean).join(' · ');
    $('serverUpdateHint').textContent = pending
      ? 'Die Zentrale startet für das Update neu. Melde dich anschließend erneut an und prüfe hier die installierte Version.'
      : [time > 0 && 'Zuletzt geprüft am ' + new Date(time).toLocaleString('de-DE'), result].filter(Boolean).join(' · ');
    error.textContent = problem || '';
    error.hidden = !problem;
    check.disabled = !!(checking || pending);
    approve.hidden = !available || !!(problem || checking || pending);
    approve.disabled = false;
    link.hidden = page === 'network' || approve.hidden;
  }

  async function sync(change) {
    if (!state || state.config.demo || !(owner() || state.user?.role === 'admin')) {
      panel.hidden = link.hidden = true;
      return;
    }
    link.hidden = panel.hidden || page === 'network' || approve.hidden;
    if (document.hidden || leaving || loading || next === Infinity) return;
    if (!change && Date.now() < next && !(page === 'network' && lastPage !== page)) return;
    lastPage = page;
    loading = check.disabled = approve.disabled = true;
    approving = change?.operation === 'approve';
    const options = { headers: { 'X-Monitor': '1' }, mode: 'same-origin', redirect: 'error', signal: AbortSignal.timeout?.(20000) };
    if (change) {
      options.method = 'POST';
      options.headers['Content-Type'] = 'application/json';
      options.body = JSON.stringify(change);
      badge.textContent = approving ? 'Freigabe wird gesendet …' : 'Prüfung wird gestartet …';
    }
    try {
      const response = await apiFetch('/api/server-update', options);
      if (response.status === 404 || response.status === 403) {
        panel.hidden = link.hidden = true;
        next = Infinity;
        return;
      }
      const data = await response.json();
      if (!response.ok) {
        show(data.error || 'Der Update-Stand konnte nicht abgerufen werden.');
        next = Date.now() + 10000;
        return;
      }
      status = data;
      show();
      next = Date.now() + (status.checking || status.pending ? 0 : page === 'network' ? 15000 : 60000);
    } catch {
      show(approving
        ? 'Freigabe noch nicht bestätigt. Bitte warte auf den nächsten automatischen Statusabruf.'
        : 'Update-Stand nicht erreichbar. Die Anzeige kann veraltet sein. Der Abruf wird wiederholt.');
      next = 0;
    } finally {
      loading = approving = false;
    }
  }
  check.onclick = () => sync({ operation: 'check' });
  approve.onclick = () => {
    const version = status?.available;
    if (!version || approve.hidden || approve.disabled || document.body.classList.contains('lost')) return;
    if (confirm('ArgusWacht ' + version + ' auf der Zentrale installieren?\n\n' +
        'Beim Neustart sind Überwachung und Alarmversand kurz unterbrochen. Danach musst du dich erneut anmelden.')) {
      sync({ operation: 'approve', version });
    }
  };
  return { sync, restarting: () => approving || status?.pending };
})();

const updateStates = {
  unknown: ['Version fehlt', ''],
  current: ['Aktuell', 'online'],
  available: ['Update verfügbar', 'flow'],
  pending: ['Freigegeben', 'partial', 'Die Freigabe lässt sich bis zum Beginn der Installation zurückziehen.'],
  installing: ['Installation läuft', 'flow'],
  failed: ['Fehlgeschlagen', 'error', 'Dienstprotokoll am Client prüfen. Für einen neuen Versuch ist ein neuerer Build erforderlich.'],
  rollback: ['Zurückgesetzt', 'partial', 'Der Client hat die vorherige Version wiederhergestellt. Für den nächsten Versuch einen neueren Build bereitstellen.'],
  unavailable: ['Kein passendes Paket', ''],
};
const packageStates = {
  waiting: ['Abruf ausstehend', ''],
  loading: ['Paket wird geladen', 'flow'],
  failed: ['Paket nicht verfügbar', 'error', 'Abruf oder Prüfung fehlgeschlagen. Mit „Stand prüfen“ erneut versuchen.'],
  local_missing: ['Lokales Paket fehlt', 'partial', 'Im lokalen Paketverzeichnis fehlt ein gültiges Paket für diese Plattform.'],
};
const catalogHints = {
  official: 'Die Zentrale lädt automatisch die signierten Client-Pakete für ihre eigene Version und prüft sie. Du gibst jedes Update pro Client frei.',
  local: 'Lokale Paketquelle · Die Zentrale verwendet ausschließlich die vor Ort bereitgestellten, signierten Pakete. Du gibst jedes Update pro Client frei.',
  invalid: 'Paketquelle ungültig. Version der Zentrale und Signaturschlüssel prüfen. Der automatische Abruf ist gesperrt.',
};
let updateRequest, updateRevision, updateCatalog, nextUpdateCheck = 0;
let clientReports = new Map();

function setClientReports(clients) {
  clientReports = new Map(clients.map((client) => [client.name, client]));
  if (page === 'overview') updateServerStatus($('servers'));
  if (page === 'network') updateServerStatus($('accessList'));
}

function updateVersion(version, build) {
  if (!version) return '–';
  return version + (build > 0 ? ' · Build ' + build : ' · Basisversion');
}

function showClientUpdates(data) {
  updateCatalog = Object.hasOwn(catalogHints, data.catalog) ? data.catalog : 'invalid';
  setClientReports(data.clients || []);
  const hosts = state.hosts.filter((h) => h.managed && h.method === 'collector');
  const list = $('updateClients');
  const focus = list.querySelector('button:focus')?.dataset.action;
  const rows = [];
  let available = 0, pending = 0, problems = 0;
  for (const host of hosts) {
    const name = host.name, client = clientReports.get(name) || {};
    const status = Object.hasOwn(updateStates, client.status) ? client.status : 'unknown';
    const verified = updateCatalog !== 'invalid' && client.package_status === 'verified';
    const [label, color, hint] = status === 'unavailable' && updateCatalog !== 'invalid' &&
      Object.hasOwn(packageStates, client.package_status) ? packageStates[client.package_status] : updateStates[status];
    const row = node('li');
    const machine = node('div');
    const platform = host.platform === 'linux' ? 'Linux' : 'Windows';
    machine.append(node('strong', '', serverLabel(name)));
    if (host.display_name) machine.append(node('span', 'minor', 'Server-ID · ' + name));
    machine.append(node('span', 'minor', platform + ' · ' + (client.arch?.toUpperCase() || 'Architektur unbekannt')));
    const versions = node('div');
    const build = client.available_build;
    const target = updateVersion(client.available, build);
    const seen = Date.parse(client.last_seen);
    versions.append(
      node('span', '', 'Installiert · ' + updateVersion(client.version, client.build)),
      node('span', '', 'Geprüftes Paket · ' + (verified ? target : '–')),
      node('span', 'minor', 'Letzter Kontakt · ' + (seen > 0 ? new Date(seen).toLocaleString('de-DE') : '–')),
    );
    const actions = node('div');
    actions.append(node('span', 'status ' + color, label));
    const cancel = status === 'pending';
    const approve = verified && data.ready && status === 'available' && client.available && build > (client.build || 0);
    if (host.enrolled && Number.isSafeInteger(build) && build > 0 && (cancel || approve)) {
      const operation = cancel ? 'cancel' : 'approve';
      const title = cancel ? 'Freigabe zurückziehen' : 'Update freigeben';
      const button = actionButton(title, () => {
        if (!button.isConnected || button.disabled || document.body.classList.contains('lost')) return;
        const question = cancel
          ? 'Freigabe für ' + target + ' auf „' + serverWithID(name) + '“ zurückziehen?'
          : target + ' für „' + serverWithID(name) + '“ freigeben?\n\nDer Clientdienst startet beim Update neu. Die Überwachung dieses Rechners ist kurz unterbrochen.';
        if (confirm(question)) loadClientUpdates({ operation, name, build });
      }, cancel ? 'textAction' : 'primary');
      button.dataset.action = operation + '/' + name + '/' + build;
      button.setAttribute('aria-label', title + ' für ' + serverLabel(name));
      actions.append(button);
      if (approve) available++;
    }
    if (cancel || status === 'installing' || client.package_status === 'loading') pending++;
    if (status === 'failed' || status === 'rollback' || ['failed', 'local_missing'].includes(client.package_status)) problems++;
    row.append(machine, versions, actions);
    if (!host.enrolled) row.append(node('p', 'minor', 'Den Client zuerst unter „Einrichten“ koppeln.'));
    else if (status === 'unknown') {
      const instruction = host.platform === 'linux'
        ? 'Bei älteren Linux-Clients mit systemd im Projektordner einmalig git pull und danach ./install.sh --update-client ausführen.'
        : 'Bei älteren Windows-Clients das Programm einmalig direkt auf dem Rechner aktualisieren.';
      row.append(node('p', 'minor', 'Noch keine Versionsmeldung. ' + instruction));
    } else if (hint) row.append(node('p', 'minor', hint));
    rows.push(row);
  }
  const count = [
    hosts.length + (hosts.length === 1 ? ' Client' : ' Clients'),
    available + ' verfügbar', pending && pending + ' in Bearbeitung', problems && problems + ' zu prüfen',
  ].filter(Boolean).join(' · ');
  if ($('updateCount').textContent !== count) $('updateCount').textContent = count;
  $('updateHint').textContent = catalogHints[updateCatalog];
  $('updateHint').classList.toggle('danger', updateCatalog === 'invalid');
  list.replaceChildren(...rows);
  if (focus) list.querySelector('[data-action="' + CSS.escape(focus) + '"]')?.focus({ preventScroll: true });
  $('updateError').hidden = true;
}

async function loadClientUpdates(change) {
  if (!state || viewer() || document.hidden || (page !== 'network' && (change || page !== 'overview'))) return;
  const panel = $('clientUpdates'), list = $('updateClients');
  if (state.config.demo || !state.hosts.some((h) => h.managed && h.method === 'collector')) {
    panel.hidden = true;
    clientReports.clear();
    return;
  }
  if (list.hasAttribute('aria-busy')) return;
  if (!change && updateRevision === state.config.revision &&
      ((updateRequest && !updateRequest.signal.aborted) || Date.now() < nextUpdateCheck)) return;
  updateRequest?.abort();
  const controller = new AbortController();
  updateRequest = controller;
  if (updateRevision !== state.config.revision) clientReports.clear();
  updateRevision = state.config.revision;
  const options = { headers: { 'X-Monitor': '1' }, cache: 'no-store', mode: 'same-origin', redirect: 'error', signal: controller.signal };
  $('refreshUpdates').disabled = true;
  if (change) {
    options.method = 'POST';
    options.headers['Content-Type'] = 'application/json';
    options.body = JSON.stringify(change);
    list.setAttribute('aria-busy', 'true');
    list.querySelectorAll('button').forEach((button) => { button.disabled = true; });
  }
  try {
    const response = await apiFetch('/api/updates', options);
    if (controller.signal.aborted) return;
    if (!change && response.status === 404) {
      panel.hidden = true;
      setClientReports([]);
      nextUpdateCheck = Infinity;
      return;
    }
    const data = await response.json();
    if (controller.signal.aborted) return;
    if (!response.ok) throw Error(data.error || 'Aktuellen Stand prüfen.');
    showClientUpdates(data);
    panel.hidden = false;
    const loading = data.clients?.some((client) => client.package_status === 'loading' ||
      (client.package_status === 'waiting' && client.version) || client.docker === 'starting');
    nextUpdateCheck = Date.now() + (loading ? 3000 : panel.open || page === 'overview' || accessOpen ? 10000 : 30000);
    if (change) toast(change.operation === 'refresh' ? 'Paketprüfung angefordert.'
      : change.operation === 'approve' ? 'Update freigegeben.' : 'Freigabe zurückgezogen.');
  } catch (error) {
    if (controller.signal.aborted) return;
    setClientReports([]);
    panel.hidden = false;
    $('updateCount').textContent = 'Stand unbekannt';
    $('updateError').textContent = change?.operation === 'refresh'
      ? 'Paketprüfung nicht bestätigt. ' + error.message
      : change
      ? 'Änderung nicht bestätigt. ' + error.message
      : 'Der Update-Stand konnte nicht abgerufen werden. Die Anzeige kann veraltet sein.';
    $('updateError').hidden = false;
    list.querySelectorAll('button').forEach((button) => { button.disabled = true; });
    nextUpdateCheck = Date.now() + 10000;
  } finally {
    if (updateRequest === controller) {
      updateRequest = null;
      list.removeAttribute('aria-busy');
      $('refreshUpdates').disabled = false;
    }
  }
}
$('refreshUpdates').onclick = () => {
  nextUpdateCheck = 0;
  const refresh = updateCatalog === 'official' && (owner() || state.user?.role === 'admin');
  loadClientUpdates(refresh ? { operation: 'refresh' } : undefined);
};
$('clientUpdates').ontoggle = () => {
  if (!$('clientUpdates').open) return;
  nextUpdateCheck = 0;
  loadClientUpdates();
};

function accessList() {
  const demo = state.config.demo;
  const list = $('accessList');
  const sig = serverSignature(accessOpen) + '|' + (state.collector_address || '') + '|' + !!state.pairing;
  if (sig === accessSignature) {
    updatePairing();
    return updateServerStatus(list);
  }
  accessSignature = sig;
  list.replaceChildren();
  $('networkHelp').textContent = demo
    ? 'Demo mit Beispieldaten. Es werden keine Server kontaktiert oder Schlüssel ausgegeben. Änderungen gelten bis zum Neustart.'
    : 'Unter „Einrichten“ kannst du einzelne Quellen schalten. Neue und bearbeitete Server starten ausgeschaltet. Beim Umbenennen läuft die Überwachung weiter.';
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
    const heading = node('div', 'serverName');
    heading.append(node('strong', '', serverLabel(h.name)));
    if (h.managed) {
      const rename = actionButton('Umbenennen', () => renameServer(h));
      rename.dataset.rename = h.name;
      rename.setAttribute('aria-label', serverLabel(h.name) + ' umbenennen');
      rename.setAttribute('aria-haspopup', 'dialog');
      heading.append(rename);
    }
    title.append(heading);
    if (h.display_name) title.append(node('small', '', 'Server-ID · ' + h.name));
    title.append(node('small', '', (h.platform === 'windows' ? 'Windows Server' : 'Linux') + ' · ' + method));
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
      details.setAttribute('aria-label', serverLabel(h.name) + (h.managed ? ' einrichten' : ' Systemdienste'));
      actions.append(details);
    }
    const setup = sshSetup(h);
    const sw = toggle(h.name, serverLabel(h.name) + ' aktivieren', !!setup);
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
      const address = state.collector_address;
      const pairing = !demo && h.method === 'collector' && ['linux', 'windows'].includes(h.platform) && address && state.pairing;
      const zip = node(pairing ? 'details' : 'div');
      if (pairing) {
        const panel = node('section');
        panel.id = 'clientPairing';
        panel.tabIndex = -1;
        panel.setAttribute('aria-label', 'Client-Kopplung für ' + serverWithID(h.name));
        panel.setAttribute('aria-live', 'polite');
        info.prepend(panel, zip);
        zip.id = 'clientZip';
        zip.append(node('summary', '', 'Alternativ mit Zertifikat-ZIP einrichten'));
      } else {
        zip.append(node('strong', '', 'Client einrichten'));
        info.append(zip);
      }
      zip.append(
        node(
          'p',
          '',
          demo
            ? 'Im regulären Betrieb kannst du hier ein Zertifikat für diesen Server erstellen.'
            : 'Das Zertifikat-ZIP enthält den privaten Schlüssel für ' + h.name + '. Geschützt auf diesen Rechner übertragen und beim Installieren ungeöffnet auswählen. Eine erneute Ausstellung macht das bisherige Zertifikat ungültig.',
        ),
      );
      if (!demo) {
        zip.append(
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
      if (!demo && !address) {
        zip.append(node('p', '', 'Keine passende Client-Adresse verfügbar. Die Zentrale braucht eine erreichbare Empfangsadresse im Serverzertifikat. Bei 127.0.0.1 können sich nur lokale Prozesse verbinden.'));
      }
      if (address) zip.append(node('strong', '', 'Serveradresse für Clients'), node('code', '', address));
      zip.append(
        node('p', '', 'Auf dem Zielrechner als Administrator installieren. „Client“ wählen und Serveradresse sowie ZIP-Pfad eingeben. Für ein eigenes Dienstkonto die Option 1 wählen.'),
        node('code', '', (h.platform === 'windows' ? '' : 'sudo ') + binary + ' install'),
        node('p', '', '„auto“ lässt Nginx und Apache aus. Für die ausgewählten Quellen diese Kürzel im Installationsdialog angeben.'),
        node('code', '', h.collectors.join(',')),
        node('p', '', (h.platform === 'linux'
          ? 'Bei Installation als Systemdienst startet der Assistent den Client automatisch. '
          : 'Den Dienst wie im Assistenten angegeben starten. ') +
          'Dann hier die Überwachung einschalten und die Quellen prüfen.' +
          (h.platform === 'linux' ? ' Docker kannst du über den Quellenschalter anfordern.' : ' Für Docker muss der Ereignisexport laufen.')),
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
    if (!demo && isSSH && h.platform === 'linux' && h.public_key && !active(h.name))
      info.append(linuxSetupPanel(h));
    const controls = node('div', 'actions');
    if (canTestSSH(h)) {
      info.append(
        node(
          'p',
          '',
          'Der Test prüft einmalig die SSH-Anmeldung und das Systemprotokoll. Die Überwachung bleibt aus. Für Docker, MQTT und Webserver prüfst du die Leserechte anschließend je Quelle.',
        ),
      );
      if (h.platform === 'linux')
        info.append(node('p', '', 'ArgusWacht liest das Systemjournal ohne sudo. Nach Gruppenänderungen eine neue SSH-Verbindung aufbauen.'),
          handbookLink('SSH#systemjournal-unter-ubuntu', 'Journalzugriff unter Ubuntu'));
      controls.append(actionButton('SSH-Zugang testen', () => testSSH(h.name), 'primary sshTest'));
    }
    controls.append(
      actionButton('Server bearbeiten', () => editServer(h)),
      actionButton(
        'Entfernen',
        () => {
          if (
            confirm(
              serverWithID(h.name) +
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
  updatePairing();
  updateServerStatus(list);
}

function closeEditor() {
  $('sshPassword').value = '';
  $('serverEditor').close();
}
for (const el of document.querySelectorAll('.addServer')) el.onclick = () => editServer();
$('cancelServer').onclick = $('discardServer').onclick = closeEditor;
$('serverEditor').oncancel = () => ($('sshPassword').value = '');
$('addIdentity').onclick = () => addAccount({}, true);
$('addGrant').onclick = () => addAccount();
$('detection').onchange = detectionFields;
$('publicSSH').onchange = () => {
  $('fingerprint').value = '';
  serverFields();
};
for (const id of ['account', 'address', 'sshPort', 'fingerprint']) {
  $(id).oninput = () => {
    if (id !== 'fingerprint') {
      $('sshPassword').value = '';
      passwordFields();
    }
    if (id === 'account' || id === 'fingerprint')
      $('sshSetupSlot').firstElementChild?.dispatchEvent(new Event('setupchange'));
  };
}
for (const id of [
  'platform',
  'method',
  'sshAuth',
  'nativeInput',
  'ssoInput',
  'applications',
  ...optionalSources.map((name) => name + 'Input'),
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
      !confirm(
        !adaptive() && editing.identities?.length
          ? 'Diese Änderung löscht die Lernprofile und Kontozuordnungen dieses Servers. Trotzdem speichern?'
          : 'Diese Änderung löscht die Lernprofile dieses Servers. Trotzdem speichern?',
      )
    )
      return;
    const password = passwordLogin() && !state.config.demo ? $('sshPassword').value || undefined : undefined;
    await changeServer(editing ? 'update' : 'create', server, serverRevision, { password });
    closeEditor();
  } catch (err) {
    $('serverError').hidden = false;
    $('serverError').textContent = err.message;
  } finally {
    $('saveServer').disabled = false;
  }
};

const probabilityText = (p) => p.toLocaleString('de-DE', { style: 'percent', maximumSignificantDigits: 3 });
const aiModes = {
  fixed: ['Fest vorgegeben', 'info', 'Die Zentrale verwendet die beim Start gewählte Konfiguration. Das lokale Training ist hier gesperrt.'],
  collecting: ['Lernphase', 'flow', 'Die Zentrale prüft alle 15 Minuten, ob sie den lokalen Transformer trainieren kann. Er startet im Beobachtungsmodus.'],
  shadow: ['Nur Beobachtung', 'flow', 'Öffne ein Ereignis und prüfe die Modellanalyse. Im Beobachtungsmodus bleiben Risikostufe und Versand unverändert.'],
  active: ['Für Hinweise aktiv', 'ok', 'Die KI kann auf ungewöhnliche Abläufe hinweisen. Deine Alarmregeln bestimmen, ob die Zentrale eine Nachricht verschickt.'],
  disabled: ['Pausiert', 'info', 'Training und Auswertung durch die KI sind pausiert. Die Zentrale überwacht deine Systeme weiter nach den Alarmregeln.'],
};
const aiConfirm = {
  activate: 'Modell für Hinweise freigeben? Ungewöhnliche Abläufe können nach deinen Alarmregeln Nachrichten und Alarme auslösen.',
  shadow: 'KI wieder nur beobachten lassen? Die Ergebnisse bleiben lokal und beeinflussen keine Alarme mehr.',
  disable: 'Training und Auswertung durch die KI pausieren? Ein trainiertes Modell bleibt gespeichert.',
  enable: 'Lokale KI fortsetzen? Ein vorhandenes Modell startet zunächst im Beobachtungsmodus.',
  delete: 'Trainiertes Modell endgültig löschen? Die KI bleibt pausiert. Die Sicherheitsvorfälle bleiben erhalten.',
  train: 'Ein neues Modell lokal trainieren? Nach erfolgreicher Prüfung ersetzt es das bisherige Modell und startet im Beobachtungsmodus.',
};
let aiSnapshot, aiTimer, aiReader, aiWriting = false;
function renderAI(data) {
  const { mode, report, busy } = data;
  const [label, color, summary] = aiModes[mode];
  const badge = $('aiMode');
  const title = busy ? 'Training läuft' : label;
  if (badge.textContent !== title) badge.textContent = title;
  badge.className = 'tag ' + (busy ? 'hintTag' : color);
  $('aiSummary').textContent = busy ? 'Die Zentrale bereitet die Sitzungen auf, trainiert und prüft das Modell. Die Überwachung läuft weiter.' : summary;
  $('aiFixed').hidden = mode !== 'fixed';
  $('aiCollection').hidden = mode !== 'collecting';
  if (mode === 'collecting') {
    $('aiCount').textContent = 'Geeignete Sitzungen beim letzten Prüflauf · ' + data.available.toLocaleString('de-DE');
    $('aiProgress').value = Math.min(32, data.available);
    $('aiPatternCount').textContent = 'Unterschiedliche Abläufe · ' + (data.patterns || 0).toLocaleString('de-DE');
    $('aiPatternProgress').value = Math.min(12, data.patterns || 0);
  }
  $('aiResults').hidden = !report;
  if (report) {
    $('aiSeen').textContent = data.seen.toLocaleString('de-DE');
    $('aiScored').textContent = data.scored.toLocaleString('de-DE');
    $('aiFlagged').textContent = data.flagged.toLocaleString('de-DE');
    if (data.version !== aiSnapshot?.version) {
      const loss = (n) => n.toLocaleString('de-DE', { maximumSignificantDigits: 3 });
      const fields = [
        ['Trainiert am', new Date(data.trained_at).toLocaleString('de-DE')],
        ['Modellkennung', data.model_id || '–'],
        ['Sitzungen', report.calibration
          ? report.training + ' im Training · ' + report.selection + ' zur Epochenwahl · ' + report.calibration +
            ' zur Kalibrierung · ' + report.validation + ' zur Abschlussprüfung'
          : report.training + ' im Training · ' + report.validation + ' für Epochenwahl und Kalibrierung (älteres Modell)'],
        ...(report.calibration ? [
          ['Unterschiedliche Abläufe', report.patterns],
          ['Grundlage der Schwelle', report.calibration_unique + ' verschiedene Übergänge mit Vorgeschichte · ' +
            report.calibration_known + ' bewertet · ' + (report.calibration_unseen || 0) + ' ohne Bewertung'],
          ['Kubernetes', data.resource_classes ? 'Getrennte Ressourcenklassen' : 'Nur Aktion und Ergebnis'],
        ] : []),
        ['Modell', report.vocabulary + ' Ereignistypen · ' + report.parameters.toLocaleString('de-DE') + ' Parameter'],
        ['Trainingsdurchläufe', report.epochs],
        ['Vorhersagefehler im Training', loss(report.before) + ' vor dem Training · ' + loss(report.after) + ' danach'],
        ['Vorhersagefehler in der Prüfung', loss(report.validation_loss)],
        ...(report.calibration ? [
          ['Vergleich auf denselben Schritten', loss(report.baseline_loss) + ' ohne Kontext · ' +
            loss(report.transition_loss || 0) + ' mit einem Vorgänger'],
        ] : []),
        ['Geprüfte Schritte', report.known + ' bewertet · ' + report.unseen + ' ohne Bewertung'],
        ...(report.validation_unique ? [
          ['Neue Prüfschritte', report.validation_novel + ' von ' + report.validation_unique +
            ' verschiedenen Übergängen mit Vorgeschichte kamen in keiner der drei vorherigen Gruppen vor'],
        ] : []),
        ['Als auffällig eingestuft', report.flagged + ' von ' + report.known + ' bewerteten Schritten'],
        ['Schwelle für Hinweise', 'Erwartete Wahrscheinlichkeit der Aktion unter ' + probabilityText(report.threshold)],
      ];
      $('aiReport').replaceChildren(...fields.flatMap(([k, v]) => [node('dt', '', k), node('dd', '', v)]));
    }
  }
  const actions = {
    train: mode === 'collecting' || mode === 'shadow',
    activate: mode === 'shadow',
    shadow: mode === 'active',
    enable: mode === 'disabled',
    disable: mode !== 'disabled' && mode !== 'fixed',
    delete: mode === 'disabled' && !!report,
  };
  $('aiActions').hidden = mode === 'fixed';
  for (const button of $('aiActions').children) {
    button.hidden = !actions[button.dataset.ai];
    button.disabled = !!busy;
    if (button.dataset.ai === 'train') {
      button.textContent = report ? 'Neu trainieren' : 'Jetzt prüfen und trainieren';
      button.className = report ? 'textAction' : 'primary';
    }
  }
  const error = $('aiError');
  error.classList.toggle('waiting', mode === 'collecting' && (data.available < 32 || data.patterns < 12));
  if (error.textContent !== (data.error || '')) error.textContent = data.error || '';
  aiSnapshot = data;
}

// Keep model updates separate so a poll never resets a pending profile selection.
async function loadAI(action) {
  if (page !== 'learning' || !state || viewer() || document.hidden || aiWriting) return;
  const headers = { 'X-Monitor': '1' };
  if (action) {
    if (!aiSnapshot || aiSnapshot.busy || !confirm(aiConfirm[action])) return;
    aiWriting = true;
    for (const button of $('aiActions').children) button.disabled = true;
  }
  clearTimeout(aiTimer);
  aiReader?.abort();
  const reader = new AbortController();
  aiReader = reader;
  try {
    const data = await request('/api/learning/ai', action ? {
      method: 'POST',
      headers: { ...headers, 'Content-Type': 'application/json' },
      body: JSON.stringify({ action, version: aiSnapshot.version }),
    } : { headers, signal: reader.signal });
    if (reader.signal.aborted) return;
    renderAI(data);
  } catch (err) {
    if (reader.signal.aborted) return;
    aiSnapshot = null;
    $('aiMode').textContent = 'Stand unbekannt';
    $('aiMode').className = 'tag hintTag';
    $('aiSummary').textContent = 'Der Status wird in Kürze erneut abgerufen.';
    $('aiActions').hidden = $('aiResults').hidden = $('aiCollection').hidden = $('aiFixed').hidden = true;
    $('aiError').classList.remove('waiting');
    $('aiError').textContent = err.message;
  } finally {
    if (action) aiWriting = false;
    if (!reader.signal.aborted && page === 'learning' && !document.hidden && aiSnapshot?.mode !== 'fixed')
      aiTimer = setTimeout(loadAI, !aiSnapshot || aiSnapshot.busy ? 3000 : 15000);
  }
}
for (const button of $('aiActions').children) button.onclick = () => loadAI(button.dataset.ai);
const gpuModes = {
  cpu: ['CPU', 'info'],
  checking: ['GPU wird geprüft', 'flow'],
  gpu: ['GPU bereit', 'ok'],
  fallback: ['CPU übernimmt', 'hintTag'],
};
let gpuSnapshot, gpuReader, gpuTimer, gpuSaving = false;
function renderGPU(data) {
  $('serverGPU').hidden = !data.available;
  gpuSnapshot = data;
  if (!data.available) {
    $('gpuEnabled').checked = false;
    $('gpuEnabled').disabled = $('gpuRetry').disabled = true;
    $('gpuDetails').hidden = true;
    return;
  }
  const [label, color] = gpuModes[data.mode];
  const badge = $('gpuMode');
  if (badge.textContent !== label) badge.textContent = label;
  badge.className = 'tag ' + color;
  $('gpuEnabled').checked = data.enabled;
  $('gpuEnabled').disabled = data.mode === 'checking' && !data.enabled;
  $('gpuReason').textContent = data.reason || '';
  $('gpuDetails').hidden = !data.enabled || data.mode === 'checking';
  $('gpuDevice').textContent = data.device || '';
  $('gpuDevice').hidden = !data.device;
  $('gpuCalls').textContent = 'Vorhersagen auf der GPU · ' + (data.calls || 0).toLocaleString('de-DE');
  $('gpuCalls').hidden = data.mode !== 'gpu' && !data.calls;
  $('gpuRetry').hidden = !data.enabled || data.mode === 'checking';
  $('gpuRetry').disabled = false;
  $('gpuError').textContent = '';
}

// GPU availability belongs to the server and is independent of model training.
async function loadGPU(enabled) {
  if (page !== 'learning' || !state || viewer() || document.hidden || gpuSaving) return;
  const update = typeof enabled === 'boolean';
  if (update) {
    if (!gpuSnapshot?.available || (enabled && gpuSnapshot.mode === 'checking')) return;
    gpuSaving = true;
    $('gpuEnabled').disabled = $('gpuRetry').disabled = true;
  }
  clearTimeout(gpuTimer);
  gpuReader?.abort();
  const reader = new AbortController();
  gpuReader = reader;
  const headers = { 'X-Monitor': '1' };
  try {
    const data = await request('/api/learning/gpu', update ? {
      method: 'POST',
      headers: { ...headers, 'Content-Type': 'application/json' },
      body: JSON.stringify({ enabled, version: gpuSnapshot.version }),
    } : { headers, signal: reader.signal });
    if (!reader.signal.aborted) renderGPU(data);
  } catch (err) {
    if (reader.signal.aborted) return;
    $('serverGPU').hidden = false;
    $('gpuMode').textContent = 'Status unbekannt';
    $('gpuMode').className = 'tag hintTag';
    $('gpuEnabled').checked = !!gpuSnapshot?.enabled;
    $('gpuEnabled').disabled = $('gpuDetails').hidden = true;
    $('gpuReason').textContent = '';
    $('gpuError').textContent = err.message;
    gpuSnapshot = null;
  } finally {
    if (update) gpuSaving = false;
    if (!reader.signal.aborted && page === 'learning' && !document.hidden && gpuSnapshot?.available !== false)
      gpuTimer = setTimeout(loadGPU, !gpuSnapshot || gpuSnapshot.mode === 'checking' ? 2000 : 15000);
  }
}
$('gpuEnabled').onchange = () => loadGPU($('gpuEnabled').checked);
$('gpuRetry').onclick = () => loadGPU(true);
document.addEventListener('visibilitychange', () => {
  if (document.hidden) {
    clearTimeout(aiTimer);
    clearTimeout(gpuTimer);
  } else {
    loadAI();
    loadGPU();
  }
});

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
    $('profileHost').append(new Option(serverWithID(host.name), host.name, false, host.name === previous));
    const row = node('div', 'learningHost');
    const heading = node('div', 'sendSwitch');
    heading.append(
      node('strong', '', serverLabel(host.name)),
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
    bar.setAttribute('aria-label', 'Lernphase auf ' + serverLabel(host.name));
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
  $('aiFixed').textContent = data.model ? 'Modell · ' + data.model : 'Kein Sequenzmodell geladen';
  $('learningSources').replaceChildren(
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
    viewer() ? node('span') : box,
    cell(
      p.user || 'Ohne Konto',
      serverLabel(p.host),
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
        [p.user, p.host, serverLabel(p.host), p.device, p.client_id, service(p.service), p.action, p.scope, p.network, p.period]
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
  if ((operation && viewer()) || $('refreshLearning').disabled) return;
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
      'Stand ' + formatTime(Date.now()) + ' Uhr' + (viewer() ? '' : ' · Beim Aktualisieren wird die Auswahl aufgehoben.');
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
$('refreshLearning').onclick = () => {
  loadLearning();
  loadAI();
  loadGPU();
};
$('approveProfiles').onclick = () => loadLearning('approve');
$('discardProfiles').onclick = () => loadLearning('discard');

// Keep submitted filters separate from the form while the operator edits it.
// Pagination uses the server's receipt order, independently of event times.
let incidentQuery = { level: 'incident' };
let incidentPages = [0];
let incidentOverview;
let incidentNext = 0;
let incidentRequest, historyRequest, historyRow, comparisonRequest;
const incidentItems = new WeakMap();
const feedbackEditors = new WeakMap();
const feedbackPath = '/api/incidents/feedback';
const feedbackLabels = {
  unreviewed: 'Unbewertet',
  legitimate: 'Berechtigter Zugriff',
  incident: 'Bestätigter Sicherheitsvorfall',
  false_positive: 'Fehlalarm',
  maintenance: 'Geplante Wartung',
  unclear: 'Ungeklärt',
};
for (const [value, label] of Object.entries(feedbackLabels))
  $('incidentFeedback').append(new Option(label, value));
const deliveryLabels = {
  pending: 'Ungeklärt', accepted: 'Angenommen', preview: 'Vorschau',
  queued: 'Bereitgestellt', failed: 'Fehlgeschlagen', no_devices: 'Kein Gerät',
};
const incidentResults = {
  web_observation: 'Webprotokoll',
  allowed: 'Freigegeben', failed: 'Fehlversuch', adaptive: 'Verhaltensanalyse',
  observed_allowed: 'Beobachtet und freigegeben', observed_unverified: 'Ausgang ungeklärt',
  ban: 'IP-Sperre', unban: 'IP-Sperre aufgehoben', container_review: 'Containeraktion prüfen',
};
function suggestIncidentHosts() {
  const list = $('incidentHosts');
  if (list.options.length !== state.hosts.length || state.hosts.some(({ name }, i) =>
    list.options[i].value !== name || list.options[i].textContent !== serverLabel(name)))
    list.replaceChildren(...state.hosts.map(({ name }) => new Option(serverLabel(name), name)));
}
function stopIncidents() {
  incidentRequest?.abort();
  historyRequest?.abort();
  closeModelComparison();
}
function incidentPage(filters, before, signal) {
  const query = new URLSearchParams({ limit: '50', ...filters });
  if (before) query.set('before', String(before));
  return request('/api/incidents?' + query, { headers: { 'X-Monitor': '1' }, signal });
}
async function loadFeedbackSummary(signal) {
  const box = $('incidentFeedbackSummary');
  try {
    const data = await request(feedbackPath, { headers: { 'X-Monitor': '1' }, signal });
    if (signal.aborted) return;
    const counts = Object.entries(feedbackLabels).map(([key, label]) => {
      const count = node('span');
      count.append(node('strong', '', data[key].toLocaleString('de-DE')), ' ' + label);
      return count;
    });
    box.replaceChildren(node('strong', '', 'Bewertungen im gesamten Archiv'), ...counts);
  } catch {
    if (!signal.aborted) box.textContent = 'Die Übersicht der Bewertungen ist derzeit nicht verfügbar.';
  }
}
function closeModelComparison() {
  comparisonRequest?.abort();
  $('incidentModels').open = false;
  $('incidentSiteGroups').replaceChildren();
  $('incidentSiteResults').hidden = true;
  $('incidentModelGroups').replaceChildren();
  $('incidentModelResults').hidden = true;
  $('incidentModelStatus').textContent = '';
}
function appendModelRow(rows, headers, heading, cells) {
  const row = node('tr');
  heading.scope = 'row';
  row.append(heading);
  cells.forEach((value, i) => {
    const cell = node('td', '', value);
    cell.dataset.label = headers[i + 1].textContent;
    row.append(cell);
  });
  rows.append(row);
}
function showSiteQuality(site) {
  $('incidentSiteResults').hidden = !site;
  const rows = $('incidentSiteGroups');
  rows.replaceChildren();
  if (!site) return;
  const headers = $('incidentSiteTable').querySelectorAll('thead th');
  const count = (n) => n.toLocaleString('de-DE');
  const ratio = (part, total) => total ? count(part) + ' von ' + count(total) : '–';
  const date = (value) => new Date(value).toLocaleString('de-DE');
  for (const g of site.groups) {
    const heading = node('th', '', g.model_id);
    heading.append(node('small', '', g.mode === 'shadow' ? 'Nur Beobachtung' : 'Für Hinweise aktiv'),
      node('small', '', date(g.first_received) + ' – ' + date(g.last_received)));
    const unknown = count(g.no_verdict) + (g.incidents_without_verdict
      ? ' (davon ' + count(g.incidents_without_verdict) +
        (g.incidents_without_verdict === 1 ? ' bestätigter Vorfall)' : ' bestätigte Vorfälle)') : '');
    appendModelRow(rows, headers, heading, [
      ratio(g.known, g.total), unknown, ratio(g.flagged, g.known), ratio(g.reviewed, g.total),
      ratio(g.confirmed_hits, g.known_incidents), ratio(g.false_hints, g.known_normal),
    ]);
  }
  $('incidentSiteTable').hidden = !rows.childElementCount;
  $('incidentSiteWindow').textContent = 'Jüngste Einträge nach Eingang im gesamten Archiv · ' + count(site.examined) +
    ' ausgewertet (maximal ' + count(site.limit) + '). ' + (rows.childElementCount
      ? 'Gezählt werden Anfragen mit Modellkennung. Die letzte manuelle Bewertung gilt.'
      : 'Für diese Ereignisse liegen keine Anfragen mit lokaler Modellkennung vor.');
}
function showModelComparison(data) {
  showSiteQuality(data.site);
  const headers = $('incidentModelResults').querySelectorAll('thead th');
  const rows = $('incidentModelGroups');
  rows.replaceChildren();
  const count = (value) => value.toLocaleString('de-DE');
  const verdicts = (item) => item.known ? count(item.unusual) + ' von ' + count(item.known) : '–';
  for (const [label, name] of Object.entries(feedbackLabels)) {
    const group = data.groups?.[label];
    if (label === 'unreviewed' || !group?.total) continue;
    appendModelRow(rows, headers, node('th', '', name), [
      count(group.total), verdicts(group.transformer), verdicts(group.frequency),
      verdicts(group.combined), count(group.disagreements),
    ]);
  }
  $('incidentModelResults').hidden = !rows.childElementCount;
  $('incidentHybridWindow').textContent = 'Zuletzt geänderte Bewertungen im gesamten Archiv · ' +
    count(data.reviewed) + ' geprüft (maximal ' + count(data.limit) + ') · ' +
    count(data.hybrid) + ' aus dem Hybridbetrieb';
  $('incidentModelStatus').textContent = 'Stand ' + formatTime(Date.now()) + ' Uhr' +
    (rows.childElementCount ? '' : ' · Keine bewerteten Hybridfälle in den letzten ' + count(data.limit) + ' Bewertungen.');
}
async function loadModelComparison() {
  const panel = $('incidentModels');
  if (page !== 'incidents' || panel.hidden || !panel.open) return;
  comparisonRequest?.abort();
  const controller = new AbortController();
  comparisonRequest = controller;
  const status = $('incidentModelStatus');
  status.textContent = 'Modellvergleich wird geladen …';
  try {
    const data = await request(feedbackPath + '/models', { headers: { 'X-Monitor': '1' }, signal: controller.signal });
    if (!controller.signal.aborted) showModelComparison(data);
  } catch {
    if (controller.signal.aborted) return;
    $('incidentSiteResults').hidden = true;
    $('incidentModelResults').hidden = true;
    status.textContent = 'Modellvergleich konnte nicht geladen werden. Bitte erneut aktualisieren.';
  }
}
$('incidentModels').ontoggle = () => {
  if ($('incidentModels').open) loadModelComparison();
  else closeModelComparison();
};
$('incidentModelRefresh').onclick = loadModelComparison;

function incidentAnalysis(analysis) {
  const box = node('div', 'incidentAnalysis');
  if (!analysis) {
    box.hidden = true;
    return box;
  }
  const score = node('div');
  score.append(node('strong', '', 'Risikowert · ' + analysis.score + ' von 100 Punkten'),
    node('p', 'minor', 'Die Regeln vergeben Punkte. Der Wert ist keine Angriffswahrscheinlichkeit.'));
  for (const factor of analysis.factors || []) {
    const line = node('div', 'incidentFactor');
    line.append(node('span', '', factor.label), node('strong', '', (factor.points > 0 ? '+' : '') + factor.points));
    score.append(line);
  }
  box.append(score);
  if (analysis.models?.length || analysis.explanation || analysis.sequence?.length) {
    const context = node('div');
    context.append(node('strong', '', 'Modellanalyse'));
    if (analysis.explanation) context.append(node('p', '', analysis.explanation));
    if (analysis.sequence?.length) context.append(node('p', 'minor', 'Ablauf · ' + analysis.sequence.join(' → ')));
    if (analysis.models?.some((model) => model.known))
      context.append(node('p', 'minor', 'Die Modelle schätzen, wie wahrscheinlich die nächste Aktion im beobachteten Ablauf war. Die Prozentwerte geben keine Angriffswahrscheinlichkeit an.'));
    for (const model of analysis.models || []) {
      const line = node('div', 'incidentFactor');
      const mode = model.shadow ? ' · Nur Beobachtung' : model.model_id ? ' · Für Hinweise aktiv' : '';
      line.append(node('span', '', model.name + (model.model_id ? ' · ' + model.model_id : '') + mode));
      if (model.known && Number.isFinite(model.probability)) {
        const probability = probabilityText(model.probability);
        line.append(node('strong', model.unusual ? 'hintTag' : '', probability + (model.unusual ? ' · Auffällig' : ' · Unauffällig')));
      } else line.append(node('span', 'minor', 'Keine Vergleichsdaten'));
      context.append(line);
      if (model.shadow && !analysis.explanation)
        context.append(node('p', 'minor', 'Ohne Einfluss auf Risikostufe und Versand.'));
      if (Number.isFinite(model.threshold) && model.threshold > 0)
        context.append(node('p', 'minor', 'Auffällig unter ' + probabilityText(model.threshold)));
      if (model.expected?.length) {
        const alternatives = model.expected.map((x) => x.token + ' (' + probabilityText(x.probability) + ')');
        context.append(node('p', 'minor', 'Wahrscheinlichste nächste Aktionen · ' + alternatives.join(' · ')));
      }
    }
    box.append(context);
  }
  return box;
}

// Keep the operator's draft separate from snapshots arriving via both polls.
function createFeedbackEditor(row) {
  const form = node('form', 'incidentReview');
  const label = node('label', '', 'Manuelle Bewertung');
  const select = node('select');
  const save = node('button', 'primary', 'Bewertung speichern');
  const status = node('span', 'minor');
  const help = node('span', 'minor');
  status.setAttribute('role', 'status');
  select.append(new Option('Bewertung auswählen', ''));
  select.required = true;
  for (const [key, name] of Object.entries(feedbackLabels)) {
    if (key !== 'unreviewed') select.append(new Option(name, key));
  }
  label.append(select);
  form.append(status, label, save, help);
  row.querySelector('.incidentAnalysis').after(form);
  const current = () => incidentItems.get(row).item;
  let draft, savedRevision, saving = false, problem = '';
  function sync() {
    const feedback = current().feedback;
    if (draft && draft.label === feedback?.label) draft = null;
    const conflict = draft && draft.revision !== (feedback?.revision || 0);
    const saved = feedback ? feedbackLabels[feedback.label] + ' · ' + new Date(feedback.updated_at).toLocaleString('de-DE') : 'Unbewertet';
    const value = draft?.label || feedback?.label || '';
    if (select.value !== value) select.value = value;
    help.textContent = value === 'false_positive'
      ? 'Ein Fehlalarm erteilt keine Rechte und bleibt beim nächsten lokalen Training außen vor. Bei regelmäßigen Mustern kann die Versandpause länger dauern. Abweichungen werden neu geprüft. Kritische Ereignisse und Alarmwege bleiben unberührt.'
      : 'Eine Bewertung erteilt keine Zugriffsrechte. Als Vorfall, Fehlalarm, Wartung oder ungeklärt markierte Ereignisse bleiben beim nächsten lokalen Training außen vor.';
    select.disabled = saving;
    save.disabled = saving || !draft || value === feedback?.label;
    save.textContent = saving ? 'Speichert …' : conflict ? 'Änderung bestätigen' : 'Bewertung speichern';
    form.toggleAttribute('data-draft', !!draft || saving);
    form.toggleAttribute('data-saving', saving);
    const note = problem || (conflict ? 'Bewertung wurde inzwischen geändert.' :
      savedRevision && feedback?.revision === savedRevision ? 'Bewertung gespeichert' : '');
    status.className = conflict || problem ? 'minor hintTag' : 'minor';
    status.textContent = [note, draft ? 'Aktueller Stand' : '', saved].filter(Boolean).join(' · ');
  }
  select.onchange = () => {
    const feedback = current().feedback;
    draft = select.value && select.value !== feedback?.label
      ? { label: select.value, revision: feedback?.revision || 0 } : null;
    problem = '';
    savedRevision = null;
    sync();
  };
  form.onsubmit = async (event) => {
    event.preventDefault();
    if (save.disabled || !draft || saving) return;
    const { seq, id, feedback } = current();
    saving = true;
    problem = '';
    sync();
    try {
      const response = await apiFetch(feedbackPath, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-Monitor': '1' },
        body: JSON.stringify({ seq, id, label: draft.label, revision: feedback?.revision || 0 }),
      });
      if (response.status === 409) {
        // The current feedback filter may now exclude this event entirely.
        const data = await incidentPage({ level: 'all', limit: '1' }, seq + 1);
        const latest = data.items[0];
        if (latest?.seq !== seq || latest.id !== id) throw Error();
        updateIncidentRow(row, latest, true);
        problem = 'Nicht gespeichert. Bitte die aktuelle Bewertung prüfen.';
      } else {
        if (!response.ok) throw Error();
        const stored = await response.json();
        draft = null;
        updateIncidentRow(row, { ...current(), feedback: stored });
        savedRevision = stored.revision;
        loadModelComparison();
      }
      loadIncidents(true);
    } catch {
      problem = 'Speichern nicht bestätigt. Bitte aktualisieren und die Bewertung prüfen.';
    } finally {
      saving = false;
      sync();
    }
  };
  feedbackEditors.set(row, sync);
  sync();
}
function deliveryText(value) {
  return value ? (Object.hasOwn(deliveryLabels, value) ? deliveryLabels[value] : 'Unbekannt') : 'Kein Versand';
}
function incidentTitle(item) {
  return state?.config.rules?.find((r) => r.code === item.rule)?.title ||
    item.reason || item.rule ||
    (item.service === 'provider' && fact('status', item.result || item.action)) ||
    (Object.hasOwn(incidentResults, item.result) ? incidentResults[item.result] : item.result) ||
    item.action || 'Ereignis';
}
function incidentRisk(item) {
  const cls = item.risk === 'critical' ? 'risk' : ['medium', 'high'].includes(item.risk) ? 'hintTag' : 'info';
  return node('span', 'tag ' + cls, Object.hasOwn(riskLabels, item.risk) ? riskLabels[item.risk] : 'Unbekannt');
}
function incidentDelivery(item) {
  const delivery = node('span', 'incidentDelivery');
  for (const [name, value] of [['App', item.local_alarm], ['Alarm', item.alarm], ['Messenger', item.messenger]]) {
    if (!value || item.local_alarm && value === 'preview') continue;
    const warning = ['pending', 'failed', 'no_devices'].includes(value);
    delivery.append(node('span', warning ? 'hintTag' : '', name + ' · ' + deliveryText(value)));
  }
  if (!delivery.childElementCount) delivery.textContent = item.suppressed ? 'Wiederholung' : 'Kein Versand';
  return delivery;
}
const patternReasons = {
  pair: 'Im selben Container folgte auf exec_create innerhalb von zwei Sekunden exec_start. Das belegt keinen gemeinsamen Befehl.',
  recurring: 'Das Ereignis passt zeitlich zu einem wiederkehrenden Muster. Der Auslöser bleibt offen.',
  false_positive: 'Nach einer Bewertung als Fehlalarm gilt für das regelmäßige Muster eine längere Versandpause. Abweichungen werden neu geprüft.',
};
function addPatternFacts(facts, item) {
  const pattern = item.pattern;
  if (!pattern || pattern.count < 2) return;
  const since = new Date(pattern.since);
  if (Number.isSafeInteger(pattern.count) && pattern.count > 0 && Number.isFinite(since.getTime())) {
    const count = pattern.count.toLocaleString('de-DE') + (pattern.count === 1 ? ' Ereignis' : ' Ereignisse');
    const interval = Number.isFinite(pattern.interval_seconds) && pattern.interval_seconds > 0
      ? ' · Abstand etwa ' + pattern.interval_seconds.toLocaleString('de-DE') + ' s' : '';
    const pairs = item.service === 'docker' ? ' · Docker-Paare zählen als zwei Ereignisse' : '';
    facts.append(node('dt', '', 'Muster bei der Entscheidung'),
      node('dd', '', count + ' seit ' + since.toLocaleString('de-DE') + interval + pairs));
  }
  if (Object.hasOwn(patternReasons, pattern.reason)) {
    facts.append(node('dt', '', 'Versand gebündelt'), node('dd', '', patternReasons[pattern.reason]));
  } else if (item.suppressed && !pattern.reason) {
    facts.append(node('dt', '', 'Versand unterdrückt'), node('dd', '', 'Sperrzeit für Wiederholungen'));
  }
}
function incidentRow(item) {
  const row = node('details');
  row.name = 'incident';
  const summary = node('summary', 'incidentLine');
  const body = node('div', 'incidentBody');
  const heading = node('div', 'actions');
  heading.append(
    node('strong', '', 'Zeitlicher Verlauf'),
    node('span', 'minor', (item.linked ? 'Verknüpfte Konten auf allen Servern' :
      item.account ? 'Gleicher Server und gleiches Konto' : 'Gleicher Server') + ' · 10 Min. davor und danach'),
    actionButton('Zeitraum in der Liste öffnen', () => openIncidentWindow(item)),
  );
  const groupHelp = node('div', 'actions incidentGroupHelp');
  groupHelp.append(
    actionButton('Original und Wiederholungen anzeigen', () => openRepetitions(item.seq)),
    node('span', 'minor', 'Die folgenden Details und die Bewertung gelten für das Original.'),
  );
  groupHelp.hidden = true;
  body.append(groupHelp, node('dl'), incidentAnalysis(item.analysis), heading, node('div', 'incidentHistory'));
  row.append(summary, body);
  row.ontoggle = () => {
    if (!row.open) {
      if (historyRow === row) {
        historyRequest?.abort();
        historyRow = null;
      }
      return;
    }
    if (!row.isConnected || page !== 'incidents') return;
    if (historyRow && historyRow !== row) historyRow.open = false;
    historyRow = row;
    if (!viewer() && !feedbackEditors.has(row)) createFeedbackEditor(row);
    loadIncidentHistory(row);
  };
  updateIncidentRow(row, item);
  return row;
}
function updateIncidentRow(row, item, individual = false) {
  const title = incidentTitle(item);
  const hostLabel = serverLabel(item.host);
  const old = incidentItems.get(row);
  // History and conflict resolution fetch a single raw event. Only the
  // overview request can replace or remove its current repetition counts.
  if (individual) item = { ...item, repetitions: old.item.repetitions };
  // A slow GET can complete after a newer feedback revision has been saved.
  if (old?.item.feedback?.revision > (item.feedback?.revision || 0))
    item = { ...item, feedback: old.item.feedback };
  if (old && old.title === title && old.hostLabel === hostLabel && JSON.stringify(old.item) === JSON.stringify(item)) return;
  incidentItems.set(row, { item, title, hostLabel });
  feedbackEditors.get(row)?.();
  if (old && JSON.stringify(old.item.analysis) !== JSON.stringify(item.analysis))
    row.querySelector('.incidentAnalysis').replaceWith(incidentAnalysis(item.analysis));
  const stamp = node('time', '', formatTime(item.at));
  stamp.dateTime = item.at;
  stamp.append(node('small', '', new Date(item.at).toLocaleDateString('de-DE')));
  const identity = node('span');
  const web = webSources.includes(item.service);
  identity.append(node('strong', '', hostLabel || '–'), node('small', '', web ? item.scope || 'Webserver' : item.account || 'Ohne Konto'));
  if (item.ip) identity.append(node('small', '', item.ip));
  const country = ipCountry(item);
  if (country) identity.append(node('small', item.ip_country === 'DE' ? '' : 'ipForeign', country));
  const risk = node('span');
  risk.append(incidentRisk(item));
  if (item.analysis) risk.append(node('small', '', item.analysis.score + ' / 100'));
  const detail = node('span', 'incidentSummary');
  detail.append(node('strong', '', title), node('small', '',
    [service(item.service), !web && fact('status', item.action), !web && item.scope].filter(Boolean).join(' · ')));
  const repetitions = item.repetitions;
  if (item.feedback) {
    const verdict = feedbackLabels[item.feedback.label];
    detail.append(node('small', 'incidentVerdict', repetitions?.count ? 'Original · ' + verdict : verdict));
  }
  row.querySelector('.incidentGroupHelp').hidden = !repetitions?.count;
  if (repetitions?.count) {
    const count = repetitions.count.toLocaleString('de-DE') + (repetitions.count === 1 ? ' Wiederholung' : ' Wiederholungen');
    const last = new Date(repetitions.last_at);
    const when = last.toDateString() === new Date(item.at).toDateString() ? formatTime(last) : last.toLocaleString('de-DE');
    detail.append(node('small', 'incidentGroup', count + ' · zuletzt ' + when));
    if (repetitions.false_positives)
      detail.append(node('small', '', repetitions.false_positives.toLocaleString('de-DE') + ' davon als Fehlalarm bewertet'));
  }
  row.querySelector('summary').replaceChildren(stamp, risk, identity, detail, incidentDelivery(item), icon('next'));
  const facts = row.querySelector('dl');
  facts.replaceChildren(node('dt', '', 'Ereigniszeit'), node('dd', '', new Date(item.at).toLocaleString('de-DE')));
  if (item.ip) facts.append(node('dt', '', 'Quelladresse'), node('dd', '', item.ip));
  addIPFacts(facts, item);
  for (const [label, value] of [
    ['Server-ID', hostLabel !== item.host && item.host],
    [web ? 'Website' : 'Bereich', item.scope], ['Ergebnis', web && item.result === 'web_observation' ? incidentResults.web_observation : fact('status', item.result)], ['Regelcode', item.rule],
    ['Begründung', item.reason], ['Versandweg nach Regel', fact('route', item.route)],
    ['App im lokalen Netz', deliveryText(item.local_alarm)],
    ['GroupAlarm · Alarm', deliveryText(item.alarm)], ['GroupAlarm · Messenger', deliveryText(item.messenger)],
    ['Wiederholung unterdrückt', item.suppressed ? 'Ja' : 'Nein'], ['Ereignis-ID', item.id],
  ]) {
    if (value) facts.append(node('dt', '', label), node('dd', '', value));
  }
  addPatternFacts(facts, item);
}
function incidentWindow(item) {
  const at = Date.parse(item.at);
  const filters = {
    level: 'all',
    since: new Date(at - 600000).toISOString(),
    until: new Date(at + 600000).toISOString(),
  };
  if (item.linked) filters.related_to = item.seq;
  else {
    filters.host = item.host;
    if (item.account) filters.account = item.account;
  }
  return filters;
}
async function loadIncidentHistory(row) {
  historyRequest?.abort();
  const controller = new AbortController();
  historyRequest = controller;
  const entry = incidentItems.get(row).item;
  const box = row.querySelector('.incidentHistory');
  if (!box.childNodes.length) box.textContent = 'Verlauf wird geladen …';
  try {
    const data = await incidentPage(incidentWindow(entry), 0, controller.signal);
    if (controller.signal.aborted || row !== historyRow || !row.open) return;
    if (!data.available) throw Error();
    const at = Date.parse(entry.at);
    const currentEntry = data.items.find((item) => item.seq === entry.seq) || entry;
    updateIncidentRow(row, currentEntry, true);
    const related = data.items.filter((item) => item.seq !== entry.seq);
    const distance = (item) => Math.abs(Date.parse(item.at) - at);
    const nearby = related.sort((a, b) => distance(a) - distance(b)).slice(0, 8);
    nearby.push(currentEntry);
    nearby.sort((a, b) => Date.parse(a.at) - Date.parse(b.at) || a.seq - b.seq);
    const list = node('ol');
    for (const item of nearby) {
      const current = item.seq === entry.seq;
      const line = node('li', current ? 'current' : '');
      const time = node('time', '', formatTime(item.at));
      if (new Date(item.at).toDateString() !== new Date(entry.at).toDateString())
        time.append(node('small', '', new Date(item.at).toLocaleDateString('de-DE')));
      time.dateTime = item.at;
      time.title = new Date(item.at).toLocaleString('de-DE');
      line.append(time, incidentRisk(item), node('span', '', [entry.linked && serverLabel(item.host), entry.linked && item.account,
        service(item.service), webSources.includes(item.service) ? item.scope : fact('status', item.action), item.ip, ipCountry(item)].filter(Boolean).join(' · ')),
        node('span', '', (current ? 'Auswahl · ' : '') + incidentTitle(item)));
      list.append(line);
    }
    box.replaceChildren(list);
    if (data.next || related.length > 8)
      box.append(node('p', 'minor', 'Ausschnitt aus den jüngsten Treffern. Öffne den Zeitraum in der Liste, um alle Seiten zu sehen.'));
    else if (!related.length) box.append(node('p', 'minor', 'Keine weiteren passenden Ereignisse in diesem Zeitraum.'));
  } catch {
    if (!controller.signal.aborted) box.textContent = 'Verlauf konnte nicht geladen werden.';
  } finally {
    if (historyRequest === controller) historyRequest = null;
  }
}
function canGroupIncidents() {
  const q = incidentQuery;
  return q.level === 'incident' && !q.feedback && !q.since && !q.until && !q.related_to && !q.repeat_of;
}
function confirmIncidentChange() {
  const rows = $('incidentRows');
  if (rows.querySelector('[data-saving]')) return false;
  return !rows.querySelector('[data-draft]') || confirm('Nicht gespeicherte Bewertungen verwerfen?');
}
$('incidentIndividual').onchange = (event) => {
  if (!confirmIncidentChange()) {
    event.target.checked = !event.target.checked;
    return;
  }
  browseIncidents(true);
};
function openRepetitions(seq) {
  if (!confirmIncidentChange()) return;
  incidentOverview = { query: incidentQuery, pages: incidentPages };
  incidentQuery = { level: 'incident', repeat_of: seq };
  browseIncidents(true);
  focusIncidentResults();
}
$('incidentBack').onclick = () => {
  if (!incidentOverview || !confirmIncidentChange()) return;
  incidentQuery = incidentOverview.query;
  incidentPages = incidentOverview.pages;
  incidentOverview = null;
  browseIncidents(false);
  focusIncidentResults();
};
function showIncidentPage(data, automatic) {
  const rows = $('incidentRows');
  rows.querySelector('.incidentLoading')?.remove();
  const previous = [...rows.querySelectorAll('details')];
  const bySeq = new Map(data.items.map((item) => [item.seq, item]));
  const same = previous.length === data.items.length &&
    previous.every((row, i) => incidentItems.get(row).item.seq === data.items[i].seq);
  // A new event must never move a focused row, close its details or change
  // the cursor attached to the visible page while someone is reading it.
  const reading = rows.contains(document.activeElement) || rows.querySelector('details[open]');
  const defer = !same && ((automatic && reading) || rows.querySelector('[data-draft]'));
  $('incidentChanges').hidden = !defer;
  if (defer || same) {
    for (const row of previous) {
      const item = bySeq.get(incidentItems.get(row).item.seq);
      if (item) updateIncidentRow(row, item);
    }
    if (historyRow?.open && !historyRequest) loadIncidentHistory(historyRow);
    if (defer) return;
  } else {
    historyRequest?.abort();
    historyRow = null;
    rows.replaceChildren(...data.items.map(incidentRow));
  }
  if (!data.items.length && !rows.querySelector('.empty')) rows.replaceChildren(empty('Keine Einträge für diese Auswahl.'));
  incidentNext = data.next || 0;
  $('incidentPrevious').disabled = incidentPages.length === 1;
  $('incidentNext').disabled = !incidentNext;
  const count = data.items.length;
  const text = 'Seite ' + incidentPages.length + ' · ' + count + (count === 1 ? ' Eintrag' : ' Einträge');
  if ($('incidentCount').textContent !== text) $('incidentCount').textContent = text;
  $('incidentUpdated').textContent = 'Nach Eingang, neueste zuerst · Stand ' + formatTime(Date.now()) + ' Uhr';
}
async function loadIncidents(automatic = false) {
  if (!state || page !== 'incidents') return;
  incidentRequest?.abort();
  const controller = new AbortController();
  incidentRequest = controller;
  const store = $('incidentStore');
  try {
    const compact = canGroupIncidents() && !$('incidentIndividual').checked;
    const filters = compact ? { ...incidentQuery, view: 'compact' } : incidentQuery;
    const data = await incidentPage(filters, incidentPages.at(-1), controller.signal);
    if (controller.signal.aborted) return;
    $('incidentError').hidden = true;
    store.className = 'status ' + (data.available ? 'online' : 'disabled');
    store.textContent = data.available ? 'Verfügbar' : 'Inaktiv';
    $('incidentUnavailable').hidden = data.available;
    $('incidentFeedbackSummary').hidden = $('incidentModels').hidden = viewer() || !data.available;
    $('incidentPending').hidden = $('incidentPendingHelp').hidden = $('incidentRetention').hidden =
      $('incidentFilters').hidden = $('incidentResults').hidden = !data.available;
    if (!data.available) {
      closeModelComparison();
      historyRequest?.abort();
      historyRow = null;
      $('incidentRows').replaceChildren();
      $('incidentUnavailable').textContent = state?.config.demo
        ? 'Die Demo speichert keine Sicherheitsvorfälle. Beispieldaten findest du unter Ereignisse.'
        : 'Die Sicherheitsdatenbank ist deaktiviert. Das Live-Protokoll findest du unter Ereignisse.';
      return;
    }
    const { pending, retention } = data;
    $('incidentPendingHelp').hidden = !pending;
    $('incidentPending').textContent = pending === 1 ? '1 Eintrag mit offenem Versand' : pending + ' Einträge mit offenem Versand';
    $('incidentPending').className = 'textAction' + (pending ? ' hintTag' : '');
    $('incidentRetention').textContent = 'Aufbewahrung in Tagen · Normale Ereignisse ' + retention.normal +
      ' · Warnungen ' + retention.warning + ' · Vorfälle ' + retention.incident + ' · Versandbelege ' + retention.receipts;
    showIncidentPage(data, automatic);
    if (!viewer()) await loadFeedbackSummary(controller.signal);
  } catch {
    if (controller.signal.aborted) return;
    store.className = 'status error';
    store.textContent = 'Abfrage fehlgeschlagen';
    $('incidentRows').querySelector('.incidentLoading')?.remove();
    $('incidentError').textContent = 'Die Sicherheitsdatenbank konnte nicht abgefragt werden. Die Anzeige kann veraltet sein.';
    $('incidentError').hidden = false;
  } finally {
    if (incidentRequest === controller) incidentRequest = null;
  }
}
function browseIncidents(reset) {
  if (reset) incidentPages = [0];
  incidentNext = 0;
  historyRequest?.abort();
  historyRow = null;
  $('incidentRows').replaceChildren(node('div', 'empty incidentLoading', 'Einträge werden geladen …'));
  $('incidentNext').disabled = true;
  $('incidentPrevious').disabled = incidentPages.length === 1;
  $('incidentUpdated').textContent = $('incidentCount').textContent = '';
  $('incidentChanges').hidden = true;
  $('incidentView').hidden = !canGroupIncidents();
  $('incidentBack').hidden = !incidentOverview;
  $('incidentHeadingText').textContent = incidentOverview ? 'Original und Wiederholungen' : 'Einträge';
  loadIncidents();
}
function openIncidentWindow(item) {
  const period = incidentWindow(item);
  const local = (iso) => {
    const date = new Date(iso);
    return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
  };
  $('incidentHost').value = period.host || '';
  $('incidentAccount').value = period.account || '';
  $('incidentAccount').setCustomValidity('');
  const link = $('incidentLinkedFilter');
  link.hidden = !item.linked;
  link.dataset.seq = period.related_to || '';
  link.textContent = 'Verknüpfte Konten für ' + item.account + ' · Filter entfernen';
  $('incidentLevel').value = 'all';
  $('incidentFeedback').value = '';
  $('incidentSince').value = local(period.since);
  $('incidentUntil').value = local(period.until);
  $('incidentUntil').setCustomValidity('');
  $('incidentFilters').requestSubmit();
  $('incidentHost').focus({ preventScroll: true });
  $('incidentFilters').scrollIntoView();
}
$('incidentFilters').oninput = () => {
  $('incidentAccount').setCustomValidity('');
  $('incidentUntil').setCustomValidity('');
  $('incidentDraft').hidden = false;
};
$('incidentFilters').onsubmit = (event) => {
  event.preventDefault();
  const since = $('incidentSince').value;
  const until = $('incidentUntil').value;
  if ((since && !Number.isFinite(Date.parse(since))) || (until && !Number.isFinite(Date.parse(until)))) {
    $('incidentUntil').setCustomValidity('Bitte einen gültigen Zeitraum wählen.');
    $('incidentUntil').reportValidity();
    return;
  }
  if (since && until && Date.parse(since) > Date.parse(until)) {
    $('incidentUntil').setCustomValidity('Das Ende muss nach dem Beginn liegen.');
    $('incidentUntil').reportValidity();
    return;
  }
  const filters = { level: $('incidentLevel').value };
  if ($('incidentFeedback').value) filters.feedback = $('incidentFeedback').value;
  const host = $('incidentHost').value.trim(), account = $('incidentAccount').value.trim();
  if (!$('incidentLinkedFilter').hidden) filters.related_to = $('incidentLinkedFilter').dataset.seq;
  if (new TextEncoder().encode(account).length > 512) {
    $('incidentAccount').setCustomValidity('Der Kontoname darf in UTF-8 höchstens 512 Byte lang sein.');
    $('incidentAccount').reportValidity();
    return;
  }
  if (host) {
    const key = host.toLowerCase();
    const match = state?.hosts.find((h) => h.name === key || h.display_name?.toLowerCase() === key);
    filters.host = match?.name || host;
  }
  if (account) filters.account = account;
  if (since) filters.since = new Date(since).toISOString();
  if (until) filters.until = new Date(Date.parse(until) + 59999).toISOString();
  if (!confirmIncidentChange()) {
    $('incidentDraft').hidden = false;
    return;
  }
  incidentQuery = filters;
  incidentOverview = null;
  $('incidentDraft').hidden = true;
  browseIncidents(true);
};
function clearIncidentFilters(level) {
  $('incidentFilters').reset();
  $('incidentLinkedFilter').hidden = true;
  $('incidentAccount').setCustomValidity('');
  $('incidentUntil').setCustomValidity('');
  $('incidentLevel').value = level;
  $('incidentFilters').requestSubmit();
}
$('incidentLinkedFilter').onclick = () => {
  $('incidentLinkedFilter').hidden = true;
  $('incidentFilters').requestSubmit();
};
$('incidentReset').onclick = () => clearIncidentFilters('incident');
$('incidentPending').onclick = () => clearIncidentFilters('pending');
$('aiEvents').onclick = () => {
  clearIncidentFilters('all');
  if ($('incidentDraft').hidden) location.hash = 'incidents';
};
$('incidentRefresh').onclick = () => {
  loadIncidents();
  loadModelComparison();
};
$('incidentChanges').onclick = () => {
  if (!$('incidentRows').querySelector('[data-draft]')) loadIncidents();
  else if (confirmIncidentChange()) browseIncidents(false);
};
function turnIncidentPage(forward) {
  if (!confirmIncidentChange()) return;
  if (forward) incidentPages.push(incidentNext);
  else incidentPages.pop();
  browseIncidents(false);
  focusIncidentResults();
}
function focusIncidentResults() {
  $('incidentHeading').focus({ preventScroll: true });
  $('incidentResults').scrollIntoView();
}
$('incidentPrevious').onclick = () => turnIncidentPage(false);
$('incidentNext').onclick = () => turnIncidentPage(true);
setInterval(() => {
  if (!document.hidden && !incidentRequest) loadIncidents(true);
}, 10000);

window.addEventListener('hashchange', route);
refresh();
setInterval(refresh, 3000);
