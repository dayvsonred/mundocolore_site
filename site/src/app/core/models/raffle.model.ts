export type RaffleState = 'DRAFT' | 'OPEN' | 'SCHEDULED' | 'DRAWING' | 'WINNER' | 'PAUSED' | 'COMPLETED' | 'CANCELLED';
export interface RaffleParticipant { id: string; name: string; sourceType?: string; sourceId?: string; wonRound?: number; }
export interface RaffleRound { id: string; number: number; startAt: number; revealAt: number; finalized: boolean; winnerId?: string; winnerName?: string; }
export interface RaffleEvent {
  id: string; publicId: string; title: string; description: string; prize: string; initialName: string;
  state: RaffleState; version: number; winnerCount: number; closesAt: number;
  participants: RaffleParticipant[]; rounds: RaffleRound[];
}
export interface RaffleAdminEvent extends RaffleEvent { predefined: string[]; durationSeconds: number; autoContinue: boolean; createdAt: number; }
export interface RaffleCard { id: string; publicId: string; title: string; prize: string; state: RaffleState; participantsCount: number; winnerCount: number; createdAt: number; }
export interface RaffleMessage { id: string; name: string; text: string; createdAt: number; mine?: boolean; moderated?: boolean; visitorId?: string; }
export interface RaffleMessagePage { items: RaffleMessage[]; cursor: string; hasMore: boolean; }
export interface RaffleSync { event: RaffleEvent; publicMessages: RaffleMessagePage; selfMessages: RaffleMessagePage; presence: { count: number; asOf: number }; serverNow: number; }
export interface RaffleJoin { visitorId: string; sessionId: string; visitorToken: string; resumeCredential: string; displayName: string; ticket: string; websocketUrl: string; serverNow: number; onlineUntil: number; }
export interface RafflePresencePerson { identity: string; visitorIds: string[]; name: string; online: boolean; visibilityState: string; connectedAt: number; lastSeen: number; sessions: number; durationSeconds: number; }
export interface RaffleVisitor { id: string; name: string; muted: boolean; blocked: boolean; ip: string; connectedAt: number; }
export interface RafflePresence { people: RafflePresencePerson[]; visitors: RaffleVisitor[]; count: number; asOf: number; }
export type RaffleConnectionState = 'idle' | 'connecting' | 'connected' | 'reconnecting' | 'unconfirmed' | 'blocked' | 'closed' | 'error';
export const RAFFLE_STATE_LABELS: Record<RaffleState, string> = { DRAFT: 'Rascunho', OPEN: 'Inscrições prontas', SCHEDULED: 'Vai começar', DRAWING: 'Sorteando', WINNER: 'Ganhador revelado', PAUSED: 'Pausado', COMPLETED: 'Concluído', CANCELLED: 'Encerrado' };
export function raffleRequestId(): string { const bytes = new Uint8Array(16); crypto.getRandomValues(bytes); return Array.from(bytes, b => b.toString(16).padStart(2, '0')).join(''); }
