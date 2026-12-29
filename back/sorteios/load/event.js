// Run only against an explicitly approved test event. This never creates contestants or draws.
import http from 'k6/http';
import ws from 'k6/ws';
import { check, sleep } from 'k6';
import { Counter } from 'k6/metrics';

if (__ENV.RAFFLE_LOAD_APPROVED !== 'yes' || !__ENV.RAFFLE_BASE_URL || !__ENV.RAFFLE_PUBLIC_ID || !__ENV.RAFFLE_ORIGIN) {
  throw new Error('Set RAFFLE_LOAD_APPROVED=yes, RAFFLE_BASE_URL, RAFFLE_PUBLIC_ID and RAFFLE_ORIGIN for a test environment.');
}
const vus = Math.min(200, Math.max(1, Number(__ENV.RAFFLE_VUS || 50)));
export const options = { vus, duration: __ENV.RAFFLE_DURATION || '2m', thresholds: { http_req_failed: ['rate<0.02'], http_req_duration: ['p(95)<2000'] } };
const acks = new Counter('presence_confirmations');
const errors = new Counter('websocket_errors');
let resume = '';
export default function () {
  const origin = __ENV.RAFFLE_ORIGIN;
  const base = `${__ENV.RAFFLE_BASE_URL.replace(/\/$/, '')}/raffles/${encodeURIComponent(__ENV.RAFFLE_PUBLIC_ID)}`;
  sleep(Math.random() * 3);
  const response = http.post(`${base}/join`, JSON.stringify({ displayName: `Carga ${__VU}`, resumeCredential: resume }), { headers: { Origin: origin, 'Content-Type': 'application/json' }, timeout: '15s' });
  if (!check(response, { 'join accepted': r => r.status === 200 })) { sleep(5); return; }
  const joined = response.json(); resume = joined.resumeCredential;
  let seq = 0;
  const handshake = ws.connect(`${joined.websocketUrl}?ticket=${encodeURIComponent(joined.ticket)}`, { headers: { Origin: origin } }, socket => {
    socket.on('open', () => socket.send(JSON.stringify({ action: 'hello', payload: {} })));
    socket.on('message', text => { const message = JSON.parse(text); if (message.type === 'presence.ack') acks.add(1); if (message.type === 'error') { errors.add(1); if ([401, 403, 410].includes(message.status)) socket.close(); } });
    socket.setInterval(() => socket.send(JSON.stringify({ action: 'presence', payload: { seq: ++seq, visibilityState: __VU % 5 === 0 ? 'hidden' : 'visible' } })), 15000);
    if (__VU === 1 && __ENV.RAFFLE_CHAT === 'yes') socket.setInterval(() => socket.send(JSON.stringify({ action: 'chat.send', payload: { messageId: `load-${Date.now()}-${seq}`, text: 'Boa sorte para todos!' } })), 12000);
    socket.setTimeout(() => socket.close(), 60000);
  });
  check(handshake, { 'websocket connected': r => r && r.status === 101 });
  http.post(`${base}/leave`, JSON.stringify({ sessionId: joined.sessionId }), { headers: { Origin: origin, 'Content-Type': 'application/json', Authorization: `Bearer ${joined.visitorToken}` } });
}
