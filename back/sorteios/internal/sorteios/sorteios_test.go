package sorteios

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/golang-jwt/jwt/v5"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

type memoryStore struct {
	mu   sync.Mutex
	rows map[string]Item
}

func memoryKey(pk, sk string) string { return pk + "\x00" + sk }
func (m *memoryStore) Get(_ context.Context, pk, sk string) (*Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rows[memoryKey(pk, sk)]
	if !ok {
		return nil, nil
	}
	return &r, nil
}
func (m *memoryStore) Page(_ context.Context, pk, prefix, cursor string, limit int) (Page, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	after := ""
	if cursor != "" {
		b, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil {
			return Page{}, err
		}
		after = string(b)
	}
	all := []Item{}
	for _, row := range m.rows {
		if row.PK == pk && strings.HasPrefix(row.SK, prefix) && row.SK > after {
			all = append(all, row)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].SK < all[j].SK })
	out := Page{Items: all}
	if len(all) > limit {
		out.Items = all[:limit]
		out.Cursor = base64.RawURLEncoding.EncodeToString([]byte(out.Items[limit-1].SK))
	}
	return out, nil
}
func (m *memoryStore) Write(_ context.Context, changes []Mutation) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	seen := map[string]bool{}
	for _, c := range changes {
		key := memoryKey(c.Item.PK, c.Item.SK)
		if seen[key] {
			return errors.New("duplicate transaction key")
		}
		seen[key] = true
		old, ok := m.rows[key]
		if c.Expected < 0 && ok || c.Expected >= 0 && (!ok || old.Revision != c.Expected) {
			return ErrConflict
		}
	}
	for _, c := range changes {
		key := memoryKey(c.Item.PK, c.Item.SK)
		if c.Delete {
			delete(m.rows, key)
		} else {
			m.rows[key] = c.Item
		}
	}
	return nil
}

type fakeTransport struct {
	mu     sync.Mutex
	sent   map[string][]any
	closed []string
	jobs   []Job
}

func (f *fakeTransport) Send(_ context.Context, cid string, v any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent[cid] = append(f.sent[cid], v)
	return nil
}
func (f *fakeTransport) Close(_ context.Context, cid string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = append(f.closed, cid)
	return nil
}
func (f *fakeTransport) Enqueue(_ context.Context, j Job, _ int32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.jobs = append(f.jobs, j)
	return nil
}
func fixture(t *testing.T) (*App, *memoryStore, *fakeTransport, *time.Time, Event) {
	t.Helper()
	now := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)
	db := &memoryStore{rows: map[string]Item{}}
	transport := &fakeTransport{sent: map[string][]any{}}
	app := &App{DB: db, Transport: transport, Secret: []byte(strings.Repeat("s", 32)), Now: func() time.Time { return now }, Origins: []string{"https://example.test"}, WSURL: "wss://example.test/prod", Lookup: func(_ context.Context, kind, key string) (map[string]any, error) {
		if kind == "role" {
			return map[string]any{"active": key == "admin"}, nil
		}
		return map[string]any{"name": "Nome verificado"}, nil
	}}
	e, err := app.createEvent(context.Background(), EventInput{Title: "Encontro", WinnerCount: 3, DurationSeconds: 5, RequestID: "create-001"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"A", "AB", "Terceiro"} {
		e.Participants = append(e.Participants, Participant{ID: id(), Name: name, SourceType: "event"})
	}
	e.State = "OPEN"
	e, err = app.saveEvent(context.Background(), e, e.Version, "admin", "open")
	if err != nil {
		t.Fatal(err)
	}
	return app, db, transport, &now, e
}
func putVisitor(t *testing.T, a *App, v Visitor) {
	t.Helper()
	if v.ExpiresAt == 0 {
		v.ExpiresAt = a.ttl()
	}
	if err := a.DB.Write(context.Background(), []Mutation{{record(visitorPK(v.EventID), v.ID, "visitor", 1, v.ExpiresAt, v), -1, false}}); err != nil {
		t.Fatal(err)
	}
}
func putLease(t *testing.T, a *App, eid, vid, cid string) {
	t.Helper()
	lease := Lease{ID: cid, EventID: eid, VisitorID: vid, ConnectionID: cid, IdentityKey: "visitor:" + vid, Name: vid, ConnectedAt: a.now(), LastSeen: a.now(), Visibility: "visible", ExpiresAt: a.ttl()}
	if err := a.DB.Write(context.Background(), []Mutation{{record(presencePK(eid), cid, "presence", 1, a.ttl(), lease), -1, false}}); err != nil {
		t.Fatal(err)
	}
}
func TestWinnerIsPrivateUntilRevealAndFinalizesOnce(t *testing.T) {
	a, _, _, now, e := fixture(t)
	ctx := context.Background()
	e.Predefined = []string{e.Participants[1].ID}
	var err error
	e, err = a.saveEvent(ctx, e, e.Version, "admin", "configure")
	if err != nil {
		t.Fatal(err)
	}
	e, err = a.startRound(ctx, e, "admin", "round-001", e.Version)
	if err != nil {
		t.Fatal(err)
	}
	r := e.Rounds[0]
	if r.WinnerID != e.Participants[1].ID {
		t.Fatal("fixed winner ignored")
	}
	b, _ := json.Marshal(e.Public(a.now()))
	for _, field := range []string{"winnerId", "winnerName", "predefined", "sourceId", "mode"} {
		if strings.Contains(string(b), `"`+field+`"`) {
			t.Fatal("private field leaked:", field)
		}
	}
	before, _ := a.finalize(ctx, e.ID, r.ID)
	if before.Rounds[0].Finalized {
		t.Fatal("revealed early")
	}
	*now = time.UnixMilli(r.RevealAt)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := a.finalize(ctx, e.ID, r.ID)
			if err != nil && !errors.Is(err, ErrConflict) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	saved, err := a.event(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !saved.Rounds[0].Finalized || saved.Version != e.Version+1 {
		t.Fatal("finalization was not exactly once")
	}
	wins := 0
	for _, p := range saved.Participants {
		if p.WonRound > 0 {
			wins++
		}
	}
	if wins != 1 {
		t.Fatal("duplicate or missing winner")
	}
	b, _ = json.Marshal(saved.Public(a.now()))
	if !strings.Contains(string(b), `"winnerName":"AB"`) {
		t.Fatal("official winner not published")
	}
}
func TestRoundsRemoveWinnersAndReserveFutureFixedPositions(t *testing.T) {
	a, _, _, now, e := fixture(t)
	ctx := context.Background()
	fixed := e.Participants[2].ID
	e.Predefined = []string{"", "", fixed}
	var err error
	e, err = a.saveEvent(ctx, e, e.Version, "admin", "fixed")
	if err != nil {
		t.Fatal(err)
	}
	winners := map[string]bool{}
	for i := 0; i < 3; i++ {
		e, err = a.startRound(ctx, e, "admin", "round-00"+formatInt(int64(i)), e.Version)
		if err != nil {
			t.Fatal(err)
		}
		r := e.Rounds[len(e.Rounds)-1]
		if winners[r.WinnerID] {
			t.Fatal("winner repeated")
		}
		if i < 2 && r.WinnerID == fixed {
			t.Fatal("future fixed winner consumed early")
		}
		if i == 2 && r.WinnerID != fixed {
			t.Fatal("fixed position lost")
		}
		winners[r.WinnerID] = true
		*now = time.UnixMilli(r.RevealAt)
		e, err = a.finalize(ctx, e.ID, r.ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	if e.State != "COMPLETED" || len(winners) != 3 {
		t.Fatal("event did not complete")
	}
}
func TestRoundRequestIsIdempotentAndRejectsChangedPayload(t *testing.T) {
	a, _, _, _, e := fixture(t)
	ctx := context.Background()
	result, err := a.startRound(ctx, e, "admin", "request-001", e.Version)
	if err != nil {
		t.Fatal(err)
	}
	again, err := a.startRound(ctx, result, "admin", "request-001", e.Version)
	if err != nil || again.Rounds[0].ID != result.Rounds[0].ID {
		t.Fatal("retry changed winner", err)
	}
	_, err = a.startRound(ctx, result, "admin", "request-001", result.Version)
	var p Problem
	if !errors.As(err, &p) || p.Status != 409 {
		t.Fatal("changed payload accepted", err)
	}
}
func TestPresenceDeduplicatesTabsAndUnionsTheirTime(t *testing.T) {
	leases := []Lease{{ID: "a", VisitorID: "v", IdentityKey: "visitor:v", ConnectedAt: 100000, LastSeen: 130000, Visibility: "hidden"}, {ID: "b", VisitorID: "v", IdentityKey: "visitor:v", ConnectedAt: 110000, LastSeen: 140000, Visibility: "visible"}}
	people := aggregate(leases, 140000)
	if len(people) != 1 || !people[0].Online || people[0].Sessions != 2 || people[0].DurationSeconds != 40 || people[0].Visibility != "visible" {
		t.Fatalf("wrong aggregation: %+v", people)
	}
	people = aggregate(leases, 185000)
	if people[0].Online {
		t.Fatal("logical expiry depended on TTL deletion")
	}
}
func TestHeartbeatDoesNotReviveClosedOrExpiredLease(t *testing.T) {
	a, db, _, now, e := fixture(t)
	ctx := context.Background()
	putLease(t, a, e.ID, "v", "cid")
	c := Connection{EventID: e.ID, VisitorID: "v", SessionID: "cid"}
	if err := a.leave(ctx, e.ID, "v", "cid", "cid"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.heartbeat(ctx, c, "cid", 1, "visible"); err == nil {
		t.Fatal("late heartbeat revived closed lease")
	}
	row, _ := db.Get(ctx, presencePK(e.ID), "cid")
	lease, _ := decode[Lease](row)
	lease.DisconnectedAt = 0
	if err := db.Write(ctx, []Mutation{{record(row.PK, row.SK, "presence", row.Revision+1, a.ttl(), lease), row.Revision, false}}); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(46 * time.Second)
	if _, err := a.heartbeat(ctx, c, "cid", 2, "visible"); err == nil {
		t.Fatal("expired lease renewed without rejoin")
	}
}
func TestTicketIsSingleUseAndKeepsCredentialExpiry(t *testing.T) {
	a, _, _, _, e := fixture(t)
	ctx := context.Background()
	r := Request{Body: `{"displayName":"AB"}`, Headers: map[string]string{}}
	r.Context.Identity.SourceIP = "192.0.2.1"
	joined, err := a.join(ctx, e, r)
	if err != nil {
		t.Fatal(err)
	}
	j := joined.(map[string]any)
	connect := Request{Headers: map[string]string{"Origin": "https://example.test"}, Query: map[string]string{"ticket": j["ticket"].(string)}}
	connect.Context.RouteKey = "$connect"
	connect.Context.ConnectionID = "conn-1"
	connect.Context.Identity.SourceIP = "192.0.2.1"
	if err = a.connect(ctx, connect); err != nil {
		t.Fatal(err)
	}
	c, _, err := a.connection(ctx, "conn-1")
	if err != nil || c.ExpiresAt <= a.Now().Unix() {
		t.Fatal("credential expiry lost while serializing ticket", err)
	}
	connect.Context.ConnectionID = "conn-2"
	if err = a.connect(ctx, connect); err == nil {
		t.Fatal("ticket reused")
	}
	connect.Headers["Origin"] = "https://attacker.test"
	if err = a.connect(ctx, connect); err == nil {
		t.Fatal("unexpected websocket origin accepted")
	}
}
func TestCredentialCannotClaimAnotherVisitorOrEvent(t *testing.T) {
	a, _, _, _, e := fixture(t)
	ctx := context.Background()
	r := Request{Body: `{"displayName":"A","userId":"admin"}`}
	r.Context.Identity.SourceIP = "192.0.2.1"
	value, err := a.join(ctx, e, r)
	if err != nil {
		t.Fatal(err)
	}
	joined := value.(map[string]any)
	token := joined["visitorToken"].(string)
	v, err := a.authorizeVisitor(ctx, e.ID, token, "192.0.2.1")
	if err != nil || v.UserID != "" {
		t.Fatal("client userId trusted", err)
	}
	if _, err = a.authorizeVisitor(ctx, "other-event", token, "192.0.2.1"); err == nil {
		t.Fatal("credential crossed event boundary")
	}
	if _, err = a.authorizeVisitor(ctx, e.ID, v.ID, "192.0.2.1"); err == nil {
		t.Fatal("visitor ID accepted as credential")
	}
}
func TestShadowMuteProtectsBothHistoryAndFanout(t *testing.T) {
	a, _, transport, _, e := fixture(t)
	ctx := context.Background()
	sender := Visitor{ID: "sender", EventID: e.ID, Name: "Autor", IP: "192.0.2.1", ExpiresAt: a.ttl()}
	putVisitor(t, a, sender)
	if _, err := a.sendMessage(ctx, e, sender, "message-001", "Antes"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.moderate(ctx, e, "admin", sender.ID, "mute", "Proteção da conversa"); err != nil {
		t.Fatal(err)
	}
	sender, _, _ = a.visitor(ctx, e.ID, sender.ID)
	public, err := a.messages(ctx, e.ID, "PUBLIC", "", "other", false)
	if err != nil || len(public["items"].([]map[string]any)) != 0 {
		t.Fatal("muted history leaked", err)
	}
	own, _ := a.messages(ctx, e.ID, "PUBLIC", "", sender.ID, false)
	if len(own["items"].([]map[string]any)) != 1 {
		t.Fatal("own history disappeared")
	}
	if _, err = a.sendMessage(ctx, e, sender, "message-002", "Mensagem retida"); err != nil {
		t.Fatal(err)
	}
	for _, v := range []Visitor{{ID: "other", EventID: e.ID, Name: "Outro", IP: "192.0.2.2"}, {ID: "administrator", EventID: e.ID, Name: "Admin", UserID: "admin", AuthExpiresAt: a.Now().Add(time.Hour).Unix(), IP: "192.0.2.3"}, {ID: "expired-admin", EventID: e.ID, Name: "Expirado", UserID: "admin", AuthExpiresAt: a.Now().Unix() - 1, IP: "192.0.2.4"}} {
		putVisitor(t, a, v)
		putLease(t, a, e.ID, v.ID, "c-"+v.ID)
	}
	putLease(t, a, e.ID, sender.ID, "c-sender")
	rows, _ := a.all(ctx, eventPK(e.ID)+"#OUTBOX", "")
	var job Job
	for _, row := range rows {
		j, _ := decode[Job](&row)
		if j.Kind == "chat" && j.Channel == "MODERATED" {
			job = j
		}
	}
	if job.ID == "" {
		t.Fatal("outbox missing")
	}
	if err = a.ProcessJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if len(transport.sent["c-other"]) != 0 || len(transport.sent["c-expired-admin"]) != 0 {
		t.Fatal("retained message leaked")
	}
	if len(transport.sent["c-sender"]) != 1 || len(transport.sent["c-administrator"]) != 1 {
		t.Fatal("missing authorized recipients")
	}
	b, _ := json.Marshal(transport.sent["c-sender"])
	if strings.Contains(string(b), "moderated") || strings.Contains(string(b), "muted") {
		t.Fatal("mute flag disclosed to author")
	}
	if err = a.ProcessJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if len(transport.sent["c-sender"]) != 1 {
		t.Fatal("completed delivery repeated")
	}
}
func TestIPBanUsesTrustedNormalizedAddress(t *testing.T) {
	a, _, _, _, e := fixture(t)
	ctx := context.Background()
	v := Visitor{ID: "v", EventID: e.ID, Name: "Pessoa", IP: "192.0.2.5", ExpiresAt: a.ttl()}
	putVisitor(t, a, v)
	if _, err := a.moderate(ctx, e, "admin", v.ID, "block-ip", "Abuso de mensagens"); err != nil {
		t.Fatal(err)
	}
	if err := a.checkVisitor(ctx, v, "::ffff:192.0.2.5"); err == nil {
		t.Fatal("mapped IPv4 bypassed ban")
	}
	if _, err := a.moderate(ctx, e, "admin", v.ID, "unblock-ip", "Revisão administrativa"); err != nil {
		t.Fatal(err)
	}
	if err := a.checkVisitor(ctx, v, "192.0.2.5"); err != nil {
		t.Fatal("unblock failed", err)
	}
}
func TestJWTRequiresExpiryAndBackendRole(t *testing.T) {
	a, _, _, now, _ := fixture(t)
	makeToken := func(method jwt.SigningMethod, claims jwt.MapClaims) string {
		token, _ := jwt.NewWithClaims(method, claims).SignedString(a.Secret)
		return token
	}
	valid := makeToken(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "admin", "exp": now.Add(time.Hour).Unix()})
	if _, err := a.admin(context.Background(), valid); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{makeToken(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "admin"}), makeToken(jwt.SigningMethodHS384, jwt.MapClaims{"sub": "admin", "exp": now.Add(time.Hour).Unix()}), makeToken(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "admin", "exp": now.Add(-time.Hour).Unix()}), makeToken(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "guest", "exp": now.Add(time.Hour).Unix(), "isAdmin": true})} {
		if _, err := a.admin(context.Background(), token); err == nil {
			t.Fatal("invalid JWT or forged role accepted")
		}
	}
}
func TestChatIdempotencyAndLimits(t *testing.T) {
	a, _, _, _, e := fixture(t)
	ctx := context.Background()
	v := Visitor{ID: "v", EventID: e.ID, Name: "Pessoa", ExpiresAt: a.ttl()}
	putVisitor(t, a, v)
	for i := 0; i < 6; i++ {
		if _, err := a.sendMessage(ctx, e, v, "message-00"+formatInt(int64(i)), "Olá"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.sendMessage(ctx, e, v, "message-000", "Olá"); err != nil {
		t.Fatal("idempotent retry charged rate limit", err)
	}
	if _, err := a.sendMessage(ctx, e, v, "message-007", "Mais uma"); err == nil {
		t.Fatal("rate limit absent")
	}
}

func TestCrossSourceLinkDoesNotCreateAnotherChance(t *testing.T) {
	a, _, _, _, e := fixture(t)
	ctx := context.Background()
	initial := len(e.Participants)
	linked, err := a.addParticipant(ctx, e, ParticipantInput{SourceType: "site", SourceID: "site-user", CanonicalID: e.Participants[0].ID, ExpectedVersion: e.Version}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if len(linked.Participants) != initial || len(linked.Participants[0].Sources) != 1 {
		t.Fatal("link duplicated contestant")
	}
	_, err = a.addParticipant(ctx, linked, ParticipantInput{SourceType: "site", SourceID: "site-user", ExpectedVersion: linked.Version}, "admin")
	if err == nil {
		t.Fatal("linked source imported twice")
	}
}
func TestAutomaticRoundsAndTimeClosure(t *testing.T) {
	a, _, _, now, e := fixture(t)
	ctx := context.Background()
	e.AutoContinue = true
	var err error
	e, err = a.saveEvent(ctx, e, e.Version, "admin", "auto")
	if err != nil {
		t.Fatal(err)
	}
	e, err = a.startRound(ctx, e, "admin", "auto-start-001", e.Version)
	if err != nil {
		t.Fatal(err)
	}
	first := e.Rounds[0]
	*now = time.UnixMilli(first.RevealAt)
	e, err = a.finalize(ctx, e.ID, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Rounds) != 2 || !e.Rounds[0].Finalized || e.Rounds[1].StartAt <= a.now() {
		t.Fatal("automatic next round did not schedule a future start")
	}
	*now = time.UnixMilli(e.ClosesAt + 1000)
	e, err = a.refreshEvent(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if e.State != "CANCELLED" {
		t.Fatal("time closure not materialized")
	}
}
func TestHTTPAdminRoutesRequireBackendAuthentication(t *testing.T) {
	a, _, _, _, e := fixture(t)
	req := Request{Path: "/admin/raffles/" + e.ID, HTTPMethod: "GET", Headers: map[string]string{"isAdmin": "true"}}
	raw, _ := json.Marshal(req)
	value, err := a.Handle(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	response := value.(Response)
	if response.Status != 401 {
		t.Fatal("admin HTTP route accepted forged flag", response.Status)
	}
}
func TestPresenceQueryPaginatesTwoHundredPeopleAndDuplicateTabs(t *testing.T) {
	a, _, _, _, e := fixture(t)
	for i := 0; i < 200; i++ {
		vid := "visitor-" + formatInt(int64(i))
		for tab := 0; tab < 20; tab++ {
			putLease(t, a, e.ID, vid, vid+"-tab"+formatInt(int64(tab)))
		}
	}
	people, err := a.presence(context.Background(), e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(people) != 200 {
		t.Fatal("pagination lost or duplicated people", len(people))
	}
	for _, p := range people {
		if p.Sessions != 20 || !p.Online {
			t.Fatal("wrong tab aggregation")
		}
	}
}

func TestPublicMetadataChecksKnownCredentialAndTrustedIPBans(t *testing.T) {
	a, _, _, _, e := fixture(t)
	ctx := context.Background()
	join := Request{Body: `{"displayName":"AB"}`}
	join.Context.Identity.SourceIP = "192.0.2.10"
	value, err := a.join(ctx, e, join)
	if err != nil {
		t.Fatal(err)
	}
	joined := value.(map[string]any)
	vid := joined["visitorId"].(string)
	get := Request{Path: "/raffles/" + e.PublicID, HTTPMethod: "GET", Headers: map[string]string{"X-Forwarded-For": "198.51.100.99"}}
	get.Context.Identity.SourceIP = "192.0.2.10"
	if _, err = a.moderate(ctx, e, "admin", vid, "block-ip", "Bloqueio de teste"); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(get)
	response, _ := a.Handle(ctx, raw)
	if response.(Response).Status != 403 {
		t.Fatal("public IP ban bypassed by forwarded header")
	}
	if _, err = a.moderate(ctx, e, "admin", vid, "unblock-ip", "Revisão de teste"); err != nil {
		t.Fatal(err)
	}
	if _, err = a.moderate(ctx, e, "admin", vid, "block-token", "Bloqueio de código"); err != nil {
		t.Fatal(err)
	}
	get.Headers["Authorization"] = "Bearer " + joined["visitorToken"].(string)
	raw, _ = json.Marshal(get)
	response, _ = a.Handle(ctx, raw)
	if response.(Response).Status != 403 {
		t.Fatal("known blocked credential accepted by public metadata")
	}
}
