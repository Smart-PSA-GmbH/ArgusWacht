// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

'use strict';

const $ = id => document.getElementById(id);
const query = $('query');
const method = $('method');
const group = $('group');
const scope = $('scope');
const count = $('count');
const methods = ['get', 'post', 'put', 'patch', 'delete', 'head', 'options'];
const roles = { owner: 'Owner', admin: 'Administrator', viewer: 'Nur lesen' };
let spec;

function node(tag, text, cls) {
  const item = document.createElement(tag);
  if (text !== undefined) item.textContent = text;
  if (cls) item.className = cls;
  return item;
}

function disclosure(heading, cls, expand) {
  const box = node('details', undefined, cls);
  const title = node('summary');
  title.append(...heading);
  box.append(title);
  box.addEventListener('toggle', () => {
    if (box.open && box.childElementCount === 1) expand(box);
  });
  return box;
}

// Only resolve document-local references. No schema or example triggers a request.
function resolve(value) {
  if (!value?.$ref?.startsWith('#/')) return value;
  let target = spec;
  for (const key of value.$ref.slice(2).split('/')) {
    if (!target || !Object.hasOwn(target, key)) return value;
    target = target[key];
  }
  return target;
}

function kind(field) {
  if (!field) return '';
  if (field.$ref) return field.$ref.split('/').pop();
  if (field.anyOf) return field.anyOf.map(kind).join(' | ');
  if (field.oneOf) return 'Eine Variante';
  if (field.allOf) return 'Alle Bedingungen';
  if (field.type === 'array') return 'Liste · ' + kind(field.items);
  return [field.type, field.format].filter(Boolean).join(' · ');
}

function describe(container, schema) {
  if (schema.description) container.append(node('p', schema.description));
  const hints = [];
  if (schema.enum) hints.push(schema.enum.map(x => JSON.stringify(x)).join(' | '));
  for (const [key, label] of Object.entries({
    const: 'Genau', default: 'Vorgabe', minimum: 'Minimum', maximum: 'Maximum',
    minLength: 'Mindestlänge', maxLength: 'Höchstlänge', pattern: 'Muster',
    minItems: 'Mindestens', maxItems: 'Höchstens', example: 'Beispiel',
  })) {
    if (Object.hasOwn(schema, key)) hints.push(label + ' ' + JSON.stringify(schema[key]));
  }
  if (schema.writeOnly) hints.push('Nur beim Schreiben');
  if (schema.readOnly) hints.push('Nur beim Lesen');
  if (schema.uniqueItems) hints.push('Eindeutige Einträge');
  if (hints.length) container.append(node('code', hints.join(' · '), 'hint'));
}

function field(title, value, required = false) {
  const schema = resolve(value);
  const heading = [node('code', title), node('span', kind(value), 'type')];
  if (required) heading.push(node('span', 'Pflicht', 'required'));
  const children = [];
  for (const [name, property] of Object.entries(schema.properties || {})) {
    children.push([name, property, schema.required?.includes(name)]);
  }
  if (schema.items) children.push(['Eintrag', schema.items]);
  if (schema.additionalProperties && typeof schema.additionalProperties === 'object') {
    children.push(['Je Schlüssel', schema.additionalProperties]);
  }
  for (const option of ['oneOf', 'anyOf', 'allOf']) {
    (schema[option] || []).forEach((item, index) => {
      const fields = item.properties || {};
      const action = fields.operation || fields.action;
      const label = action?.enum?.join(' / ') || item.title || item.required?.join(', ');
      children.push([label || 'Variante ' + (index + 1), item]);
    });
  }
  if (!children.length) {
    const row = node('div', undefined, 'field');
    row.append(...heading);
    describe(row, schema);
    return row;
  }
  return disclosure(heading, 'branch', box => {
    const body = node('div', undefined, 'nested');
    describe(body, schema);
    for (const child of children) body.append(field(...child));
    box.append(body);
  });
}

function content(container, object) {
  for (const [mime, entry] of Object.entries(object.content || {})) {
    if (entry.schema) container.append(field(mime, entry.schema));
    if (entry.example !== undefined) container.append(node('pre', JSON.stringify(entry.example, null, 2)));
  }
}

function detailsFor(box, op) {
  const body = node('div', undefined, 'description');
  const access = (op['x-roles'] || []).map(role => roles[role] || role);
  body.append(node('p', op.description), node('p', access.length ? 'Kontorollen · ' + access.join(' · ') : 'Ohne Anmeldung', 'roles'));
  const scopes = op['x-token-scopes'];
  if (Array.isArray(scopes)) {
    const allowed = scopes.map(item => ({ read: 'Lesen', write: 'Schreiben' })[item] || item);
    const label = allowed.length ? 'REST-Token · ' + allowed.join(' oder ') :
      access.length ? 'Für REST-Token gesperrt' : 'Kein REST-Token erforderlich';
    body.append(node('p', label, 'tokens'));
  }
  if (op.security?.length === 1) {
    if (op.security[0].cookieAuth) body.append(node('p', 'Persönliche Websitzung erforderlich.', 'tokens'));
    if (op.security[0].bearerAuth && !scopes?.length) body.append(node('p', 'Persönliches App-Token erforderlich.', 'tokens'));
  }
  const params = (op.parameters || []).map(resolve);
  if (params.length) {
    body.append(node('h4', 'Parameter'));
    for (const item of params) {
      const location = { header: 'Header', query: 'Abfrage', path: 'Pfad', cookie: 'Cookie' }[item.in] || item.in;
      body.append(field(item.name + ' · ' + location, { ...item.schema, description: item.description }, item.required));
    }
  }
  if (op.requestBody) {
    const input = resolve(op.requestBody);
    body.append(node('h4', 'Anfrage'));
    if (input.description) body.append(node('p', input.description));
    content(body, input);
  }
  body.append(node('h4', 'Antworten'));
  const errors = [];
  for (const [status, response] of Object.entries(op.responses)) {
    const result = resolve(response);
    const line = node('div', undefined, 'response');
    line.append(node('code', status), node('span', result.description));
    for (const [name, header] of Object.entries(result.headers || {})) {
      line.append(node('span', name + ' · ' + resolve(header).description, 'response-header'));
    }
    if (Number(status) >= 400) {
      errors.push(line);
    } else {
      body.append(line);
      content(body, result);
    }
  }
  if (errors.length) {
    body.append(disclosure(['Fehlerantworten'], 'branch', group => {
      const nested = node('div', undefined, 'nested');
      nested.append(...errors);
      if (spec.components?.schemas?.Error) nested.append(field('application/json', { $ref: '#/components/schemas/Error' }));
      group.append(nested);
    }));
  }
  box.append(body);
}

function showCatalog() {
  const sections = new Map(), verbs = new Set();
  for (const [path, item] of Object.entries(spec.paths)) {
    for (const verb of methods) {
      const op = item[verb];
      if (!op) continue;
      const topic = op.tags?.[0] || 'Weitere Endpunkte';
      if (!sections.has(topic)) sections.set(topic, []);
      const name = verb.toUpperCase();
      verbs.add(name);
      const heading = [
        node('span', name, verb === 'get' ? 'get verb' : 'change verb'),
        node('code', path, 'path'), node('span', op.summary, 'title'),
      ];
      const row = disclosure(heading, 'operation', box => detailsFor(box, op));
      const text = [topic, path, name, op.operationId, op.summary, op.description,
        ...(op['x-roles'] || []).map(role => roles[role] || role),
        ...(op.parameters || []).map(param => resolve(param).name),
      ].join(' ').toLowerCase();
      const scopes = op['x-token-scopes'] || [];
      if (scopes.length) scope.hidden = false;
      sections.get(topic).push({ text, name, row, scopes });
    }
  }
  for (const name of [...verbs].sort()) method.add(new Option(name, name));
  const groups = [];
  for (const topic of [...sections.keys()].sort((a, b) => a.localeCompare(b, 'de'))) {
    group.add(new Option(topic, topic));
    const section = node('section', undefined, 'topic');
    const operations = sections.get(topic);
    const list = node('div', undefined, 'endpoints');
    list.append(...operations.map(item => item.row));
    section.append(node('h3', topic), list);
    $('catalog').append(section);
    groups.push({ section, topic, operations });
  }
  function filter() {
    const words = query.value.toLowerCase().trim().split(/\s+/);
    let shown = 0;
    for (const entry of groups) {
      let found = false;
      for (const { text, name, row, scopes } of entry.operations) {
        row.hidden = (method.value && method.value !== name) ||
          (group.value && group.value !== entry.topic) || (scope.value && !scopes.includes(scope.value)) ||
          !words.every(term => text.includes(term));
        if (!row.hidden) {
          found = true;
          shown++;
        }
      }
      entry.section.hidden = !found;
    }
    count.textContent = shown === 0 ? 'Keine passenden Endpunkte' : shown === 1 ? '1 Endpunkt' : shown + ' Endpunkte';
  }
  query.addEventListener('input', filter);
  method.addEventListener('change', filter);
  group.addEventListener('change', filter);
  scope.addEventListener('change', filter);
  $('reset').addEventListener('click', () => {
    query.value = method.value = group.value = scope.value = '';
    filter();
    query.focus();
  });
  $('format').textContent = 'OpenAPI ' + spec.openapi + ' · MIT';
  filter();
}

async function start() {
  try {
    const response = await fetch('./openapi.json', { credentials: 'same-origin', redirect: 'error' });
    if (!response.ok) throw new Error('HTTP ' + response.status);
    spec = await response.json();
    showCatalog();
  } catch {
    count.textContent = 'Die API-Beschreibung konnte nicht geladen werden. Prüfe den Zugriff auf openapi.json und lade die Seite erneut.';
  }
}

start();
