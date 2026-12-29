package sorteios

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"strings"
)

func body(r Request, value any) error {
	data := []byte(r.Body)
	if r.Base64 {
		var err error
		data, err = base64.StdEncoding.DecodeString(r.Body)
		if err != nil {
			return problem(400, "Corpo inválido.")
		}
	}
	if len(data) > 8192 {
		return problem(413, "Requisição muito grande.")
	}
	if json.Unmarshal(data, value) != nil {
		return problem(400, "Dados inválidos.")
	}
	return nil
}
func (a *App) response(r Request, status int, value any) Response {
	b, err := json.Marshal(value)
	if err != nil {
		status = 500
		b = []byte(`{"message":"Falha ao preparar resposta."}`)
	}
	headers := map[string]string{"Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store", "Vary": "Origin", "Access-Control-Allow-Headers": "Content-Type,Authorization", "Access-Control-Allow-Methods": "GET,POST,PATCH,DELETE,OPTIONS", "Access-Control-Max-Age": "600"}
	if origin := r.Header("Origin"); a.allowed(origin) {
		headers["Access-Control-Allow-Origin"] = origin
	}
	return Response{status, string(b), headers}
}
func (a *App) Handle(ctx context.Context, raw json.RawMessage) (any, error) {
	var r Request
	if json.Unmarshal(raw, &r) != nil {
		return Response{Status: 400, Body: `{"message":"Requisição inválida."}`}, nil
	}
	var value any
	var err error
	if r.Context.RouteKey != "" {
		value, err = a.websocket(ctx, r)
	} else {
		if origin := r.Header("Origin"); origin != "" && !a.allowed(origin) {
			err = problem(403, "Origem não permitida.")
		} else if r.HTTPMethod == "OPTIONS" {
			return a.response(r, 200, map[string]bool{"ok": true}), nil
		} else {
			value, err = a.http(ctx, r)
		}
	}
	if err != nil {
		status := 500
		message := "Serviço indisponível. Tente novamente."
		var p Problem
		if errors.As(err, &p) {
			status = p.Status
			message = p.Message
		} else if errors.Is(err, ErrConflict) {
			status = 409
			message = ErrConflict.Error()
		} else {
			log.Printf("sorteios request=%s error=%T", r.Context.RequestID, err)
		}
		if r.Context.ConnectionID != "" && r.Context.RouteKey != "$connect" && r.Context.RouteKey != "$disconnect" {
			_ = a.Transport.Send(ctx, r.Context.ConnectionID, map[string]any{"type": "error", "status": status, "message": message})
			if status == 401 || status == 403 || status == 410 {
				_ = a.Transport.Close(ctx, r.Context.ConnectionID)
			}
		}
		return a.response(r, status, map[string]any{"message": message}), nil
	}
	return a.response(r, 200, value), nil
}
func (a *App) http(ctx context.Context, r Request) (any, error) {
	parts := strings.Split(strings.Trim(r.Path, "/"), "/")
	if len(parts) > 0 && parts[0] == "prod" {
		parts = parts[1:]
	}
	if len(parts) >= 2 && parts[0] == "admin" && parts[1] == "raffles" {
		actor, err := a.admin(ctx, r.Bearer())
		if err != nil {
			return nil, err
		}
		return a.adminHTTP(ctx, r, parts[2:], actor)
	}
	if len(parts) < 2 || parts[0] != "raffles" {
		return nil, problem(404, "Rota não encontrada.")
	}
	e, err := a.publicEvent(ctx, parts[1])
	if err != nil {
		return nil, err
	}
	if r.HTTPMethod == "GET" && len(parts) == 2 {
		if err = a.checkIP(ctx, e.ID, r.Context.Identity.SourceIP); err != nil {
			return nil, err
		}
		if r.Bearer() != "" {
			if _, err = a.authorizeVisitor(ctx, e.ID, r.Bearer(), r.Context.Identity.SourceIP); err != nil {
				return nil, err
			}
		}
		{
			e, err = a.refreshEvent(ctx, e.ID)
			if err != nil {
				return nil, err
			}
		}
		return map[string]any{"event": e.Public(a.now()), "websocketUrl": a.WSURL, "serverNow": a.now()}, nil
	}
	if len(parts) != 3 {
		return nil, problem(404, "Rota não encontrada.")
	}
	action := parts[2]
	if action == "join" && r.HTTPMethod == "POST" {
		return a.join(ctx, e, r)
	}
	v, err := a.authorizeVisitor(ctx, e.ID, r.Bearer(), r.Context.Identity.SourceIP)
	if err != nil {
		return nil, err
	}
	switch {
	case action == "tickets" && r.HTTPMethod == "POST":
		return a.ticket(ctx, e, v, r)
	case action == "sync" && r.HTTPMethod == "GET":
		e, err = a.refreshEvent(ctx, e.ID)
		if err != nil {
			return nil, err
		}
		pub, err := a.messages(ctx, e.ID, "PUBLIC", r.Query["publicCursor"], v.ID, false)
		if err != nil {
			return nil, err
		}
		self, err := a.messages(ctx, e.ID, "SELF#"+v.ID, r.Query["selfCursor"], v.ID, false)
		if err != nil {
			return nil, err
		}
		summary, err := a.summary(ctx, e.ID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"event": e.Public(a.now()), "publicMessages": pub, "selfMessages": self, "presence": summary, "serverNow": a.now()}, nil
	case action == "leave" && r.HTTPMethod == "POST":
		var in struct {
			SessionID string `json:"sessionId"`
		}
		if err = body(r, &in); err != nil {
			return nil, err
		}
		err = a.leave(ctx, e.ID, v.ID, in.SessionID, "")
		return map[string]bool{"ok": true}, err
	case action == "me" && r.HTTPMethod == "PATCH":
		var in struct {
			Name string `json:"displayName"`
		}
		if err = body(r, &in); err != nil {
			return nil, err
		}
		name, err := clean(in.Name, 40)
		if err != nil {
			return nil, err
		}
		v, row, err := a.visitor(ctx, e.ID, v.ID)
		if err != nil {
			return nil, err
		}
		v.Name = name
		err = a.DB.Write(ctx, []Mutation{{record(visitorPK(e.ID), v.ID, "visitor", row.Revision+1, v.ExpiresAt, v), row.Revision, false}})
		return map[string]string{"displayName": name}, err
	default:
		return nil, problem(404, "Rota não encontrada.")
	}
}
func (a *App) adminHTTP(ctx context.Context, r Request, path []string, actor string) (any, error) {
	if len(path) == 0 {
		if r.HTTPMethod == "GET" {
			p, err := a.DB.Page(ctx, "CATALOG#RAFFLES", "E#", r.Query["cursor"], 25)
			if err != nil {
				return nil, err
			}
			items := []any{}
			for _, row := range p.Items {
				var v any
				if err = json.Unmarshal([]byte(row.Data), &v); err != nil {
					return nil, err
				}
				items = append(items, v)
			}
			return map[string]any{"items": items, "cursor": p.Cursor}, nil
		}
		if r.HTTPMethod == "POST" {
			var in EventInput
			if err := body(r, &in); err != nil {
				return nil, err
			}
			return a.createEvent(ctx, in, actor)
		}
		return nil, problem(405, "Método não permitido.")
	}
	e, err := a.event(ctx, path[0])
	if err != nil {
		return nil, err
	}
	if len(path) == 1 {
		switch r.HTTPMethod {
		case "GET":
			e, err = a.refreshEvent(ctx, e.ID)
			return e, err
		case "PATCH":
			var in EventInput
			if err = body(r, &in); err != nil {
				return nil, err
			}
			return a.editEvent(ctx, e, in, actor)
		}
	}
	if len(path) < 2 {
		return nil, problem(404, "Rota não encontrada.")
	}
	switch path[1] {
	case "participants":
		if len(path) == 2 && r.HTTPMethod == "POST" {
			var in ParticipantInput
			if err = body(r, &in); err != nil {
				return nil, err
			}
			return a.addParticipant(ctx, e, in, actor)
		}
		if len(path) == 3 && r.HTTPMethod == "DELETE" {
			var in struct {
				ExpectedVersion int64 `json:"expectedVersion"`
			}
			if err = body(r, &in); err != nil {
				return nil, err
			}
			return a.removeParticipant(ctx, e, path[2], in.ExpectedVersion, actor)
		}
	case "rounds":
		if r.HTTPMethod == "POST" {
			var in struct {
				RequestID       string `json:"requestId"`
				ExpectedVersion int64  `json:"expectedVersion"`
			}
			if err = body(r, &in); err != nil {
				return nil, err
			}
			return a.startRound(ctx, e, actor, in.RequestID, in.ExpectedVersion)
		}
	case "actions":
		if r.HTTPMethod == "POST" {
			var in struct {
				Action          string `json:"action"`
				Reason          string `json:"reason"`
				ExpectedVersion int64  `json:"expectedVersion"`
			}
			if err = body(r, &in); err != nil {
				return nil, err
			}
			if in.ExpectedVersion != e.Version {
				return nil, ErrConflict
			}
			switch in.Action {
			case "open":
				if e.State != "DRAFT" {
					return nil, problem(409, "O evento já foi aberto.")
				}
				e.State = "OPEN"
			case "pause":
				if e.State != "OPEN" && e.State != "WINNER" {
					return nil, problem(409, "Pause somente entre rodadas.")
				}
				e.State = "PAUSED"
			case "resume":
				if e.State != "PAUSED" {
					return nil, problem(409, "Evento não está pausado.")
				}
				e.State = "OPEN"
			case "close":
				if e.State == "COMPLETED" || e.State == "CANCELLED" {
					return e, nil
				}
				if _, err = clean(in.Reason, 200); err != nil {
					return nil, problem(400, "Informe o motivo do encerramento.")
				}
				e.State = "CANCELLED"
			default:
				return nil, problem(400, "Ação inválida.")
			}
			return a.saveEvent(ctx, e, e.Version, actor, in.Action+": "+in.Reason)
		}
	case "presence":
		if r.HTTPMethod == "GET" {
			people, err := a.presence(ctx, e.ID)
			if err != nil {
				return nil, err
			}
			rows, err := a.all(ctx, visitorPK(e.ID), "")
			if err != nil {
				return nil, err
			}
			visitors := []map[string]any{}
			for _, row := range rows {
				v, err := decode[Visitor](&row)
				if err != nil {
					return nil, err
				}
				visitors = append(visitors, map[string]any{"id": v.ID, "name": v.Name, "muted": v.Muted, "blocked": v.Blocked, "ip": v.IP, "connectedAt": v.ConnectedAt})
			}
			count := 0
			for _, p := range people {
				if p.Online {
					count++
				}
			}
			return map[string]any{"people": people, "visitors": visitors, "count": count, "asOf": a.now()}, nil
		}
	case "chat":
		if r.HTTPMethod == "GET" {
			pub, err := a.messages(ctx, e.ID, "PUBLIC", r.Query["publicCursor"], "", true)
			if err != nil {
				return nil, err
			}
			mod, err := a.messages(ctx, e.ID, "MODERATED", r.Query["adminCursor"], "", true)
			return map[string]any{"publicMessages": pub, "moderatedMessages": mod}, err
		}
	case "moderation":
		if r.HTTPMethod == "POST" {
			var in struct {
				VisitorID string `json:"visitorId"`
				Action    string `json:"action"`
				Reason    string `json:"reason"`
			}
			if err = body(r, &in); err != nil {
				return nil, err
			}
			return a.moderate(ctx, e, actor, in.VisitorID, in.Action, in.Reason)
		}
	case "audit":
		if r.HTTPMethod == "GET" {
			p, err := a.DB.Page(ctx, eventPK(e.ID)+"#AUDIT", "", r.Query["cursor"], 50)
			if err != nil {
				return nil, err
			}
			items := []any{}
			for _, row := range p.Items {
				var v any
				_ = json.Unmarshal([]byte(row.Data), &v)
				items = append(items, v)
			}
			return map[string]any{"items": items, "cursor": p.Cursor}, nil
		}
	}
	return nil, problem(404, "Rota não encontrada.")
}
func (a *App) websocket(ctx context.Context, r Request) (any, error) {
	cid := r.Context.ConnectionID
	if cid == "" {
		return nil, problem(400, "Conexão ausente.")
	}
	if r.Context.RouteKey == "$connect" {
		return map[string]bool{"ok": true}, a.connect(ctx, r)
	}
	if r.Context.RouteKey == "$disconnect" {
		return map[string]bool{"ok": true}, a.disconnect(ctx, cid)
	}
	c, v, err := a.connection(ctx, cid)
	if err != nil {
		return nil, err
	}
	var in struct {
		Action  string          `json:"action"`
		Payload json.RawMessage `json:"payload"`
	}
	if err = body(r, &in); err != nil {
		return nil, err
	}
	switch in.Action {
	case "hello":
		summary, err := a.summary(ctx, c.EventID)
		if err != nil {
			return nil, err
		}
		err = a.Transport.Send(ctx, cid, map[string]any{"type": "presence.ack", "serverNow": a.now(), "onlineUntil": a.now() + 45000, "presence": summary})
		if err == nil {
			err = a.Transport.Send(ctx, cid, map[string]any{"type": "sync.required", "reason": "hello", "id": id()})
		}
		return map[string]bool{"ok": true}, err
	case "presence":
		var payload struct {
			Seq        int64  `json:"seq"`
			Visibility string `json:"visibilityState"`
		}
		if json.Unmarshal(in.Payload, &payload) != nil {
			return nil, problem(400, "Presença inválida.")
		}
		l, err := a.heartbeat(ctx, c, cid, payload.Seq, payload.Visibility)
		if err != nil {
			return nil, err
		}
		summary, err := a.summary(ctx, c.EventID)
		if err != nil {
			return nil, err
		}
		err = a.Transport.Send(ctx, cid, map[string]any{"type": "presence.ack", "seq": l.Seq, "serverNow": a.now(), "onlineUntil": l.LastSeen + 45000, "presence": summary})
		return map[string]bool{"ok": true}, err
	case "chat.send":
		var payload struct {
			MessageID string `json:"messageId"`
			Text      string `json:"text"`
		}
		if json.Unmarshal(in.Payload, &payload) != nil {
			return nil, problem(400, "Mensagem inválida.")
		}
		e, err := a.event(ctx, c.EventID)
		if err != nil {
			return nil, err
		}
		ack, err := a.sendMessage(ctx, e, v, payload.MessageID, payload.Text)
		if err != nil {
			return nil, err
		}
		err = a.Transport.Send(ctx, cid, map[string]any{"type": "chat.ack", "ack": ack})
		return map[string]bool{"ok": true}, err
	default:
		return nil, problem(400, "Ação desconhecida.")
	}
}
