// Explicit opt-in, two synthetic guests, and event-scoped cleanup. Never logs credentials.
const fs = require('fs');
const path = require('path');
const crypto = require('crypto');
const { execFileSync } = require('child_process');
const WebSocket = require('../../../site/node_modules/ws');

if (!process.argv.includes('--allow-production-smoke')) throw new Error('Use --allow-production-smoke to run the isolated publication check.');
const base = 'https://b8i4etrh23.execute-api.sa-east-1.amazonaws.com/prod';
const origin = 'https://mundocolorestore.com';
const actor = 'user-ficticio-admin-001';
const title = 'VALIDACAO TECNICA TEMPORARIA ' + crypto.randomBytes(6).toString('hex');
const secret = fs.readFileSync(path.resolve(__dirname, '../../.jwt'), 'utf8').trim();
const requestIds = new Set(); const clients = []; const guests = []; const messageMinutes = new Set();
let event; let jwt; let cleaned = false;
const rid = () => crypto.randomBytes(16).toString('hex');
const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));
const assert = (condition, message) => { if (!condition) throw new Error(message); };
function aws(args) { return JSON.parse(execFileSync('aws.exe', [...args, '--profile', 'mundocolore', '--region', 'sa-east-1', '--output', 'json'], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'], maxBuffer: 12 * 1024 * 1024 })); }
async function api(method, route, body, credential = jwt, expected = 200) {
  const headers = { Origin: origin, 'Content-Type': 'application/json' }; if (credential) headers.Authorization = 'Bearer ' + credential;
  const response = await fetch(base + route, { method, headers, body: body === undefined ? undefined : JSON.stringify(body), signal: AbortSignal.timeout(20000) });
  const data = await response.json(); assert(response.status === expected, `${method} ${route}: HTTP ${response.status} (expected ${expected}); ${data.message || ''}`); return data;
}
async function connect(guest) {
  const socket = new WebSocket(guest.websocketUrl + '?ticket=' + encodeURIComponent(guest.ticket), { origin });
  const client = { socket, frames: [], timer: undefined }; clients.push(client);
  socket.on('message', raw => { try { const frame = JSON.parse(raw.toString()); client.frames.push(frame); if (frame.message?.createdAt) messageMinutes.add(Math.floor(frame.message.createdAt / 60000)); } catch {} });
  await new Promise((resolve, reject) => { const timeout = setTimeout(() => reject(new Error('WebSocket open timeout')), 15000); socket.once('open', () => { clearTimeout(timeout); resolve(); }); socket.once('error', error => { clearTimeout(timeout); reject(error); }); });
  socket.on('error', () => {}); socket.send(JSON.stringify({ action: 'hello', payload: {} }));
  await waitFrame(client, frame => frame.type === 'presence.ack', 15000);
  let seq = 0; client.timer = setInterval(() => { if (socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify({ action: 'presence', payload: { seq: ++seq, visibilityState: 'visible' } })); }, 12000);
  return client;
}
async function waitFrame(client, predicate, timeout = 25000) {
  const until = Date.now() + timeout;
  while (Date.now() < until) { const frame = client.frames.find(predicate); if (frame) return frame; const error = client.frames.find(frame => frame.type === 'error'); if (error) throw new Error(`WS ${error.status}: ${error.message}`); await sleep(150); }
  throw new Error('WebSocket delivery timeout');
}
function send(client, messageId, text) { client.socket.send(JSON.stringify({ action: 'chat.send', payload: { messageId, text } })); }
async function cleanup() {
  for (const client of clients) { clearInterval(client.timer); client.socket.close(); }
  if (!event) return;
  await sleep(700);
  const table = ['--table-name', 'mundocolore-sorteios'];
  const key = (pk, sk) => ({ pk: { S: pk }, sk: { S: sk } });
  const row = aws(['dynamodb', 'get-item', ...table, '--key', JSON.stringify(key('EVENT#' + event.id, 'META'))]).Item;
  if (!row) { cleaned = true; return; }
  assert(JSON.parse(row.payload.S).title === title, 'Cleanup ownership check failed');
  const keys = new Map();
  const add = value => keys.set(value.pk.S + '\0' + value.sk.S, { pk: value.pk, sk: value.sk });
  function collect(pk) {
    const result = aws(['dynamodb', 'query', ...table, '--key-condition-expression', 'pk = :pk', '--expression-attribute-values', JSON.stringify({ ':pk': { S: pk } })]);
    for (const item of result.Items || []) { add(item); if (pk.endsWith('#PRESENCE')) { const lease = JSON.parse(item.payload.S); if (lease.connectionId) add(key('CONNECTION#' + lease.connectionId, 'META')); } }
  }
  // Outbox first: in-flight deliveries then become harmless no-ops on retry.
  for (const suffix of ['#OUTBOX', '#AUDIT', '#VISITORS', '#PRESENCE', '#BANS', '#CHAT#PUBLIC', '#CHAT#MODERATED', '#CHATCOUNTERS']) collect('EVENT#' + event.id + suffix);
  for (const guest of guests) {
    collect('EVENT#' + event.id + '#CHAT#SELF#' + guest.visitorId);
    collect('REQUEST#CHAT#' + event.id + '#' + guest.visitorId);
    add(key('TOKEN#' + crypto.createHash('sha256').update(guest.visitorToken).digest('hex'), 'META'));
    add(key('TICKET#' + crypto.createHash('sha256').update(guest.ticket).digest('hex'), 'META'));
  }
  for (const minute of messageMinutes) collect('RATE#' + event.id + '#' + minute);
  for (const requestId of requestIds) add(key('REQUEST#ADMIN#' + actor, requestId));
  add(key('PUBLIC#' + event.publicId, 'META'));
  add(key('CATALOG#RAFFLES', 'E#' + String(event.createdAt).padStart(16, '0') + '#' + event.id));
  collect('EVENT#' + event.id);
  const entries = Array.from(keys.values());
  for (let i = 0; i < entries.length; i += 25) {
    let pending = { 'mundocolore-sorteios': entries.slice(i, i + 25).map(Key => ({ DeleteRequest: { Key } })) };
    for (let attempt = 0; Object.keys(pending).length && attempt < 5; attempt++) { const result = aws(['dynamodb', 'batch-write-item', '--request-items', JSON.stringify(pending)]); pending = result.UnprocessedItems || {}; if (Object.keys(pending).length) await sleep(300 * (attempt + 1)); }
    assert(!Object.keys(pending).length, 'Cleanup has unprocessed keys');
  }
  cleaned = true; console.log('CLEANUP: synthetic event and scoped test records removed.');
}

(async () => {
  try {
    assert(aws(['sts', 'get-caller-identity']).Account === '261955339827', 'Unexpected AWS account');
    const role = aws(['dynamodb', 'get-item', '--table-name', 'mundocolore-role', '--key', JSON.stringify({ id: { S: actor } })]).Item;
    assert(role?.active?.BOOL === true && !role?.deactivated_at?.S, 'The existing synthetic administrative role is not active');
    const probe = await fetch(base + '/raffles/deployment-probe'); const serverTime = Date.parse(probe.headers.get('date')) || Date.now(); const seconds = Math.floor(serverTime / 1000);
    const header = Buffer.from(JSON.stringify({ alg: 'HS256', typ: 'JWT' })).toString('base64url'); const claims = Buffer.from(JSON.stringify({ sub: actor, user_id: actor, iat: seconds, exp: seconds + 900 })).toString('base64url');
    jwt = header + '.' + claims + '.' + crypto.createHmac('sha256', secret).update(header + '.' + claims).digest('base64url');
    await api('GET', '/admin/raffles'); console.log('PASS: authenticated administration.');
    const createId = rid(); requestIds.add(createId);
    event = await api('POST', '/admin/raffles', { title, description: 'Synthetic publication test. No real prize or entrants.', winnerCount: 2, durationSeconds: 5, autoContinue: false, closesAt: serverTime + 600000, requestId: createId });
    for (const name of ['TESTE A', 'TESTE B', 'TESTE C']) event = await api('POST', `/admin/raffles/${event.id}/participants`, { sourceType: 'event', name, expectedVersion: event.version });
    const fixed = event.participants[1].id;
    event = await api('PATCH', `/admin/raffles/${event.id}`, { ...event, predefined: [fixed, ''], expectedVersion: event.version });
    event = await api('POST', `/admin/raffles/${event.id}/actions`, { action: 'open', expectedVersion: event.version });
    for (const name of ['VISITANTE TESTE A', 'VISITANTE TESTE B']) guests.push(await api('POST', `/raffles/${event.publicId}/join`, { displayName: name }, ''));
    const first = await connect(guests[0]); const second = await connect(guests[1]); console.log('PASS: anonymous WebSocket connections and presence acknowledgements.');
    const publicMessage = rid(); send(first, publicMessage, 'Mensagem publica de validacao');
    await waitFrame(first, f => f.type === 'chat.message' && f.message.id === publicMessage); await waitFrame(second, f => f.type === 'chat.message' && f.message.id === publicMessage); console.log('PASS: public chat delivery through worker.');
    await api('POST', `/admin/raffles/${event.id}/moderation`, { visitorId: guests[0].visitorId, action: 'mute', reason: 'Synthetic moderation test' });
    const hiddenMessage = rid(); send(first, hiddenMessage, 'Mensagem retida de validacao');
    await waitFrame(first, f => f.type === 'chat.message' && f.message.id === hiddenMessage); await sleep(1600);
    assert(!second.frames.some(f => f.type === 'chat.message' && f.message.id === hiddenMessage), 'Retained message leaked to another guest');
    const chat = await api('GET', `/admin/raffles/${event.id}/chat`); assert(chat.moderatedMessages.items.some(m => m.id === hiddenMessage), 'Admin cannot see retained message');
    const guestSync = await api('GET', `/raffles/${event.publicId}/sync`, undefined, guests[1].visitorToken); assert(!guestSync.publicMessages.items.some(m => m.id === hiddenMessage || m.id === publicMessage), 'Muted author history leaked'); console.log('PASS: shadow moderation, private admin view, and filtered history.');
    await api('POST', `/admin/raffles/${event.id}/moderation`, { visitorId: guests[0].visitorId, action: 'unmute', reason: 'Synthetic moderation completed' });
    const winners = new Set();
    for (let position = 0; position < 2; position++) {
      event = await api('GET', `/admin/raffles/${event.id}`); const requestId = rid(); requestIds.add(requestId);
      event = await api('POST', `/admin/raffles/${event.id}/rounds`, { expectedVersion: event.version, requestId }); const startedVersion = event.version;
      const before = await api('GET', `/raffles/${event.publicId}`, undefined, ''); const pending = before.event.rounds[position]; assert(!pending.winnerId && !pending.winnerName && !before.event.predefined, 'Reserved winner leaked');
      await waitFrame(second, f => f.type === 'sync.required' && f.version > startedVersion, 40000);
      const after = await api('GET', `/raffles/${event.publicId}`, undefined, ''); const round = after.event.rounds[position];
      assert(round.finalized && round.winnerId, 'Worker did not reveal winner'); assert(!winners.has(round.winnerId), 'Winner repeated'); if (position === 0) assert(round.winnerId === fixed, 'Predefined winner ignored'); winners.add(round.winnerId);
    }
    console.log('PASS: worker-timed reveal, predefined first winner, and distinct second winner.');
    await api('POST', `/admin/raffles/${event.id}/moderation`, { visitorId: guests[0].visitorId, action: 'block-token', reason: 'Synthetic access test' });
    await api('GET', `/raffles/${event.publicId}`, undefined, guests[0].visitorToken, 403);
    await api('POST', `/admin/raffles/${event.id}/moderation`, { visitorId: guests[1].visitorId, action: 'block-ip', reason: 'Synthetic IP test in isolated event' });
    await api('GET', `/raffles/${event.publicId}`, undefined, '', 403); console.log('PASS: credential and IP access blocks.');
    console.log('SMOKE: all checks passed.');
  } catch (error) { console.error('SMOKE FAILED: ' + error.message); process.exitCode = 1; }
  finally { try { await cleanup(); } catch (error) { console.error('CLEANUP FAILED: ' + error.message); process.exitCode = 1; } if (!cleaned && event) console.error('Synthetic test event needs cleanup: ' + event.id); }
})().catch(error => { console.error(error.message); process.exitCode = 1; });
