package sorteios

import (
	"context"
	"encoding/json"
	"github.com/golang-jwt/jwt/v5"
	"sort"
	"time"
)

func (a *App) join(ctx context.Context, e Event, r Request) (any, error) {
	if a.now() >= e.ClosesAt || e.State == "COMPLETED" || e.State == "CANCELLED" {
		return nil, problem(410, "O evento foi encerrado.")
	}
	var in struct {
		Name   string `json:"displayName"`
		Resume string `json:"resumeCredential"`
	}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	name, err := clean(in.Name, 40)
	if err != nil {
		return nil, err
	}
	token := in.Resume
	var v Visitor
	var old *Item
	if token != "" {
		v, err = a.authorizeVisitor(ctx, e.ID, token, r.Context.Identity.SourceIP)
		if err != nil {
			return nil, err
		}
		_, old, err = a.visitor(ctx, e.ID, v.ID)
		if err != nil {
			return nil, err
		}
	} else {
		token = id() + id()
		v = Visitor{ID: id(), EventID: e.ID, ConnectedAt: a.now(), ExpiresAt: a.ttl()}
	}
	v.Name = name
	v.IP = normalizedIP(r.Context.Identity.SourceIP)
	v.UserID = ""
	v.AuthExpiresAt = 0
	if bearer := r.Bearer(); bearer != "" {
		uid, err := a.user(bearer)
		if err != nil {
			return nil, err
		}
		parsed, _ := jwt.Parse(bearer, func(t *jwt.Token) (any, error) { return a.Secret, nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired(), jwt.WithTimeFunc(a.Now))
		expiration, err := parsed.Claims.GetExpirationTime()
		if err != nil || expiration == nil {
			return nil, problem(401, "Token expirado.")
		}
		v.UserID = uid
		v.AuthExpiresAt = expiration.Unix()
	}
	if err = a.checkVisitor(ctx, v, r.Context.Identity.SourceIP); err != nil {
		return nil, err
	}
	identity := "visitor:" + v.ID
	if v.UserID != "" {
		identity = "user:" + v.UserID
	}
	lease := Lease{ID: id(), EventID: e.ID, VisitorID: v.ID, IdentityKey: identity, Name: v.Name, ConnectedAt: a.now(), LastSeen: a.now(), Visibility: "visible", ExpiresAt: a.ttl()}
	ticket, tm := a.newTicket(v, lease, r.Context.Identity.SourceIP)
	rev := int64(1)
	expected := int64(-1)
	if old != nil {
		rev = old.Revision + 1
		expected = old.Revision
	}
	writes := []Mutation{{record(visitorPK(e.ID), v.ID, "visitor", rev, a.ttl(), v), expected, false}, {record(presencePK(e.ID), lease.ID, "presence", 1, a.ttl(), lease), -1, false}, tm}
	if old == nil {
		writes = append(writes, Mutation{record("TOKEN#"+digest(token), "META", "credential", 1, v.ExpiresAt, Credential{e.ID, v.ID, v.ExpiresAt}), -1, false})
	}
	if err = a.DB.Write(ctx, writes); err != nil {
		return nil, err
	}
	return map[string]any{"visitorId": v.ID, "sessionId": lease.ID, "visitorToken": token, "resumeCredential": token, "displayName": v.Name, "ticket": ticket, "websocketUrl": a.WSURL, "serverNow": a.now(), "onlineUntil": lease.LastSeen + 45000, "heartbeatSeconds": 15}, nil
}
func (a *App) newTicket(v Visitor, l Lease, ip string) (string, Mutation) {
	token := id() + id()
	expires := a.Now().Add(time.Minute).Unix()
	t := Ticket{Connection: Connection{EventID: v.EventID, VisitorID: v.ID, SessionID: l.ID, IP: normalizedIP(ip), ExpiresAt: v.ExpiresAt}, ExpiresAt: expires}
	return token, Mutation{record("TICKET#"+digest(token), "META", "ticket", 1, expires, t), -1, false}
}
func (a *App) ticket(ctx context.Context, e Event, v Visitor, r Request) (any, error) {
	var in struct {
		SessionID string `json:"sessionId"`
	}
	if err := body(r, &in); err != nil {
		return nil, err
	}
	row, err := a.DB.Get(ctx, presencePK(e.ID), in.SessionID)
	if err != nil {
		return nil, err
	}
	l, err := decode[Lease](row)
	if err != nil {
		return nil, err
	}
	if l.VisitorID != v.ID || l.DisconnectedAt != 0 || l.LastSeen <= a.now()-45000 {
		return nil, problem(409, "REJOIN_REQUIRED")
	}
	token, write := a.newTicket(v, l, r.Context.Identity.SourceIP)
	err = a.DB.Write(ctx, []Mutation{write})
	return map[string]any{"ticket": token, "websocketUrl": a.WSURL}, err
}
func (a *App) connect(ctx context.Context, r Request) error {
	if !a.allowed(r.Header("Origin")) {
		return problem(403, "Origem não permitida.")
	}
	token := r.Query["ticket"]
	row, err := a.DB.Get(ctx, "TICKET#"+digest(token), "META")
	if err != nil {
		return err
	}
	t, err := decode[Ticket](row)
	if err != nil || token == "" || t.ExpiresAt <= a.Now().Unix() {
		return problem(401, "Ticket inválido ou expirado.")
	}
	v, _, err := a.visitor(ctx, t.EventID, t.VisitorID)
	if err != nil {
		return err
	}
	if err = a.checkVisitor(ctx, v, r.Context.Identity.SourceIP); err != nil {
		return err
	}
	e, err := a.event(ctx, t.EventID)
	if err != nil {
		return err
	}
	if a.now() >= e.ClosesAt || e.State == "COMPLETED" || e.State == "CANCELLED" {
		return problem(410, "Evento encerrado.")
	}
	old, err := a.DB.Get(ctx, presencePK(e.ID), t.SessionID)
	if err != nil {
		return err
	}
	l, err := decode[Lease](old)
	if err != nil {
		return err
	}
	if l.VisitorID != v.ID || l.DisconnectedAt != 0 || l.LastSeen <= a.now()-45000 {
		return problem(409, "REJOIN_REQUIRED")
	}
	l.ConnectionID = r.Context.ConnectionID
	l.IP = normalizedIP(r.Context.Identity.SourceIP)
	l.LastSeen = a.now()
	c := t.Connection
	c.IP = normalizedIP(r.Context.Identity.SourceIP)
	return a.DB.Write(ctx, []Mutation{{Item: *row, Expected: row.Revision, Delete: true}, {record("CONNECTION#"+r.Context.ConnectionID, "META", "connection", 1, c.ExpiresAt, c), -1, false}, {record(presencePK(e.ID), l.ID, "presence", old.Revision+1, a.ttl(), l), old.Revision, false}})
}
func (a *App) connection(ctx context.Context, cid string) (Connection, Visitor, error) {
	row, err := a.DB.Get(ctx, "CONNECTION#"+cid, "META")
	if err != nil {
		return Connection{}, Visitor{}, err
	}
	c, err := decode[Connection](row)
	if err != nil {
		return c, Visitor{}, problem(401, "Conexão inválida.")
	}
	if c.ExpiresAt <= a.Now().Unix() {
		return c, Visitor{}, problem(401, "Conexão expirada.")
	}
	v, _, err := a.visitor(ctx, c.EventID, c.VisitorID)
	if err != nil {
		return c, v, err
	}
	err = a.checkVisitor(ctx, v, c.IP)
	if err != nil {
		return c, v, err
	}
	leaseRow, err := a.DB.Get(ctx, presencePK(c.EventID), c.SessionID)
	if err != nil {
		return c, v, err
	}
	l, err := decode[Lease](leaseRow)
	if err != nil {
		return c, v, err
	}
	if l.ConnectionID != cid || l.DisconnectedAt != 0 || l.LastSeen <= a.now()-45000 {
		return c, v, problem(409, "REJOIN_REQUIRED")
	}
	return c, v, nil
}
func (a *App) heartbeat(ctx context.Context, c Connection, cid string, seq int64, visibility string) (Lease, error) {
	return a.heartbeatAttempt(ctx, c, cid, seq, visibility, 0)
}
func (a *App) heartbeatAttempt(ctx context.Context, c Connection, cid string, seq int64, visibility string, attempt int) (Lease, error) {
	e, err := a.event(ctx, c.EventID)
	if err != nil {
		return Lease{}, err
	}
	if a.now() >= e.ClosesAt || e.State == "COMPLETED" || e.State == "CANCELLED" {
		return Lease{}, problem(410, "Evento encerrado.")
	}
	if visibility != "visible" && visibility != "hidden" {
		return Lease{}, problem(400, "Visibilidade inválida.")
	}
	row, err := a.DB.Get(ctx, presencePK(c.EventID), c.SessionID)
	if err != nil {
		return Lease{}, err
	}
	l, err := decode[Lease](row)
	if err != nil {
		return l, err
	}
	if l.VisitorID != c.VisitorID || l.DisconnectedAt != 0 || l.ConnectionID != cid || l.LastSeen <= a.now()-45000 {
		return l, problem(409, "REJOIN_REQUIRED")
	}
	if seq <= l.Seq {
		return l, nil
	}
	l.ConfirmedSeconds += (a.now() - l.LastSeen) / 1000
	l.LastSeen = a.now()
	l.Seq = seq
	l.Visibility = visibility
	err = a.DB.Write(ctx, []Mutation{{record(presencePK(c.EventID), l.ID, "presence", row.Revision+1, a.ttl(), l), row.Revision, false}})
	if err == ErrConflict && attempt < 3 {
		return a.heartbeatAttempt(ctx, c, cid, seq, visibility, attempt+1)
	}
	return l, err
}
func (a *App) leave(ctx context.Context, eid, vid, sid, cid string) error {
	row, err := a.DB.Get(ctx, presencePK(eid), sid)
	if err != nil || row == nil {
		return err
	}
	l, err := decode[Lease](row)
	if err != nil {
		return err
	}
	if l.VisitorID != vid {
		return problem(403, "Sessão não pertence a esta entrada.")
	}
	if l.DisconnectedAt != 0 || (cid != "" && l.ConnectionID != cid) {
		return nil
	}
	l.DisconnectedAt = a.now()
	return a.DB.Write(ctx, []Mutation{{record(presencePK(eid), sid, "presence", row.Revision+1, a.ttl(), l), row.Revision, false}})
}
func (a *App) disconnect(ctx context.Context, cid string) error {
	row, err := a.DB.Get(ctx, "CONNECTION#"+cid, "META")
	if err != nil || row == nil {
		return err
	}
	c, err := decode[Connection](row)
	if err != nil {
		return err
	}
	if err = a.leave(ctx, c.EventID, c.VisitorID, c.SessionID, cid); err != nil && err != ErrConflict {
		return err
	}
	err = a.DB.Write(ctx, []Mutation{{Item: *row, Expected: row.Revision, Delete: true}})
	if err == ErrConflict {
		return nil
	}
	return err
}

type PresencePerson struct {
	Identity        string   `json:"identity"`
	VisitorIDs      []string `json:"visitorIds"`
	Name            string   `json:"name"`
	Online          bool     `json:"online"`
	Visibility      string   `json:"visibilityState"`
	ConnectedAt     int64    `json:"connectedAt"`
	LastSeen        int64    `json:"lastSeen"`
	DisconnectedAt  int64    `json:"disconnectedAt"`
	Sessions        int      `json:"sessions"`
	DurationSeconds int64    `json:"durationSeconds"`
}

func aggregate(leases []Lease, now int64) []PresencePerson {
	groups := map[string]*PresencePerson{}
	segments := map[string][][2]int64{}
	for _, l := range leases {
		g := groups[l.IdentityKey]
		if g == nil {
			g = &PresencePerson{Identity: l.IdentityKey, Name: l.Name, ConnectedAt: l.ConnectedAt, Visibility: "hidden", VisitorIDs: []string{}}
			groups[l.IdentityKey] = g
		}
		found := false
		for _, vid := range g.VisitorIDs {
			if vid == l.VisitorID {
				found = true
			}
		}
		if !found {
			g.VisitorIDs = append(g.VisitorIDs, l.VisitorID)
		}
		g.Sessions++
		if l.ConnectedAt < g.ConnectedAt {
			g.ConnectedAt = l.ConnectedAt
		}
		if l.LastSeen > g.LastSeen {
			g.LastSeen = l.LastSeen
		}
		if l.DisconnectedAt > g.DisconnectedAt {
			g.DisconnectedAt = l.DisconnectedAt
		}
		if l.DisconnectedAt == 0 && l.LastSeen > now-45000 {
			g.Online = true
			if l.Visibility == "visible" {
				g.Visibility = "visible"
			}
		}
		segments[l.IdentityKey] = append(segments[l.IdentityKey], [2]int64{l.ConnectedAt, l.LastSeen})
	}
	out := []PresencePerson{}
	for identity, g := range groups {
		ss := segments[identity]
		sort.Slice(ss, func(i, j int) bool { return ss[i][0] < ss[j][0] })
		var start, end, total int64
		for i, v := range ss {
			if i == 0 {
				start = v[0]
				end = v[1]
				continue
			}
			if v[0] > end {
				total += end - start
				start = v[0]
				end = v[1]
			} else if v[1] > end {
				end = v[1]
			}
		}
		total += end - start
		g.DurationSeconds = total / 1000
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
func (a *App) presence(ctx context.Context, eid string) ([]PresencePerson, error) {
	rows, err := a.all(ctx, presencePK(eid), "")
	if err != nil {
		return nil, err
	}
	leases := []Lease{}
	for _, row := range rows {
		l, e := decode[Lease](&row)
		if e != nil {
			return nil, e
		}
		leases = append(leases, l)
	}
	return aggregate(leases, a.now()), nil
}
func (a *App) summary(ctx context.Context, eid string) (any, error) {
	row, err := a.DB.Get(ctx, eventPK(eid), "PRESENCE#SUMMARY")
	if err != nil {
		return nil, err
	}
	var saved struct {
		Count     int   `json:"count"`
		AsOf      int64 `json:"asOf"`
		BusyUntil int64 `json:"busyUntil"`
	}
	expected := int64(-1)
	if row != nil {
		if err = json.Unmarshal([]byte(row.Data), &saved); err != nil {
			return nil, err
		}
		expected = row.Revision
		if saved.AsOf > a.now()-15000 || saved.BusyUntil > a.now() {
			return saved, nil
		}
	}
	saved.BusyUntil = a.now() + 3000
	lock := record(eventPK(eid), "PRESENCE#SUMMARY", "summary", expected+1, a.ttl(), saved)
	if expected < 0 {
		lock.Revision = 1
	}
	if err = a.DB.Write(ctx, []Mutation{{lock, expected, false}}); err == ErrConflict {
		return saved, nil
	} else if err != nil {
		return nil, err
	}
	people, err := a.presence(ctx, eid)
	if err != nil {
		return nil, err
	}
	saved.Count = 0
	for _, p := range people {
		if p.Online {
			saved.Count++
		}
	}
	saved.AsOf = a.now()
	saved.BusyUntil = 0
	err = a.DB.Write(ctx, []Mutation{{record(lock.PK, lock.SK, "summary", lock.Revision+1, a.ttl(), saved), lock.Revision, false}})
	return saved, err
}
