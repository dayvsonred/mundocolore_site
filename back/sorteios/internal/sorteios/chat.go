package sorteios

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
)

func chatPK(eid, channel string) string { return eventPK(eid) + "#CHAT#" + channel }
func (a *App) countChange(ctx context.Context, pk, sk string, max int64) (Mutation, int64, error) {
	row, err := a.DB.Get(ctx, pk, sk)
	if err != nil {
		return Mutation{}, 0, err
	}
	expected := int64(-1)
	n := int64(1)
	if row != nil {
		expected = row.Revision
		n = expected + 1
	}
	if max > 0 && n > max {
		return Mutation{}, 0, problem(429, "Aguarde um pouco antes de enviar outra mensagem.")
	}
	return Mutation{record(pk, sk, "counter", n, a.ttl(), map[string]int64{"sequence": n}), expected, false}, n, nil
}
func (a *App) sendMessage(ctx context.Context, e Event, v Visitor, messageID, text string) (any, error) {
	if e.State == "COMPLETED" || e.State == "CANCELLED" || a.now() >= e.ClosesAt {
		return nil, problem(410, "O chat foi encerrado.")
	}
	text, err := clean(text, 500)
	if err != nil {
		return nil, err
	}
	fp := digestJSON(map[string]string{"event": e.ID, "text": text})
	actor := "CHAT#" + e.ID + "#" + v.ID
	cached, err := a.receipt(ctx, actor, messageID, fp)
	if err != nil || cached != nil {
		return cached, err
	}
	channel := "PUBLIC"
	if v.Muted {
		channel = "MODERATED"
	}
	for attempt := 0; attempt < 4; attempt++ {
		counter, seq, err := a.countChange(ctx, eventPK(e.ID)+"#CHATCOUNTERS", channel, 0)
		if err != nil {
			return nil, err
		}
		minute := fmt.Sprintf("RATE#%s#%d", e.ID, a.now()/60000)
		visitorLimit, _, err := a.countChange(ctx, minute, v.ID, 6)
		if err != nil {
			return nil, err
		}
		roomLimit, _, err := a.countChange(ctx, minute, "ROOM", 30)
		if err != nil {
			return nil, err
		}
		visitorLimit.Item.ExpiresAt = a.Now().Unix() + 120
		roomLimit.Item.ExpiresAt = a.Now().Unix() + 120
		msg := Message{ID: messageID, VisitorID: v.ID, Name: v.Name, Text: text, CreatedAt: a.now()}
		sk := fmt.Sprintf("M#%012d#%s", seq, messageID)
		ack := map[string]any{"messageId": messageID, "accepted": true, "createdAt": msg.CreatedAt}
		writes := []Mutation{counter, visitorLimit, roomLimit, {record(chatPK(e.ID, channel), sk, "message", 1, a.ttl(), msg), -1, false}, a.receiptMutation(actor, messageID, fp, ack), a.outbox(e.ID, "chat", a.now(), channel, sk)}
		if v.Muted {
			writes = append(writes, Mutation{record(chatPK(e.ID, "SELF#"+v.ID), sk, "message", 1, a.ttl(), msg), -1, false})
		}
		err = a.DB.Write(ctx, writes)
		if err == ErrConflict {
			if cached, re := a.receipt(ctx, actor, messageID, fp); re != nil || cached != nil {
				return cached, re
			}
			continue
		}
		return ack, err
	}
	return nil, ErrConflict
}
func publicMessage(m Message, viewer string, moderated bool, admin bool) map[string]any {
	out := map[string]any{"id": m.ID, "name": m.Name, "text": m.Text, "createdAt": m.CreatedAt, "mine": m.VisitorID == viewer}
	if admin {
		out["visitorId"] = m.VisitorID
		out["moderated"] = moderated
	}
	return out
}
func (a *App) messages(ctx context.Context, eid, channel, cursor, viewer string, isAdmin bool) (map[string]any, error) {
	if cursor == "" {
		counterChannel := channel
		if strings.HasPrefix(channel, "SELF#") {
			counterChannel = "MODERATED"
		}
		counter, err := a.DB.Get(ctx, eventPK(eid)+"#CHATCOUNTERS", counterChannel)
		if err != nil {
			return nil, err
		}
		if counter != nil && counter.Revision > 25 {
			cursor = base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("M#%012d~", counter.Revision-25)))
		}
	}
	page, err := a.DB.Page(ctx, chatPK(eid, channel), "M#", cursor, 25)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	authors := map[string]Visitor{}
	for _, row := range page.Items {
		if row.ExpiresAt <= a.Now().Unix() {
			continue
		}
		m, err := decode[Message](&row)
		if err != nil {
			return nil, err
		}
		author, found := authors[m.VisitorID]
		if !found {
			author, _, err = a.visitor(ctx, eid, m.VisitorID)
			if err != nil {
				return nil, err
			}
			authors[m.VisitorID] = author
		}
		if !isAdmin && m.VisitorID != viewer && (channel != "PUBLIC" || author.Muted) {
			continue
		}
		if !isAdmin && strings.HasPrefix(channel, "SELF#") && m.VisitorID != viewer {
			continue
		}
		out = append(out, publicMessage(m, viewer, channel == "MODERATED" || author.Muted, isAdmin))
	}
	next := cursor
	if len(page.Items) > 0 {
		next = base64.RawURLEncoding.EncodeToString([]byte(page.Items[len(page.Items)-1].SK))
	}
	return map[string]any{"items": out, "cursor": next, "hasMore": page.Cursor != ""}, nil
}
func (a *App) moderate(ctx context.Context, e Event, actor, vid, action, reason string) (any, error) {
	reason, err := clean(reason, 200)
	if err != nil {
		return nil, err
	}
	v, row, err := a.visitor(ctx, e.ID, vid)
	if err != nil {
		return nil, err
	}
	writes := []Mutation{}
	switch action {
	case "mute":
		v.Muted = true
	case "unmute":
		v.Muted = false
	case "block-token":
		v.Blocked = true
	case "unblock-token":
		v.Blocked = false
	case "block-ip", "unblock-ip":
		if v.IP == "" {
			return nil, problem(400, "Esta entrada não tem IP válido.")
		}
		pk := eventPK(e.ID) + "#BANS"
		sk := a.ipKey(v.IP)
		ban, err := a.DB.Get(ctx, pk, sk)
		if err != nil {
			return nil, err
		}
		if action == "block-ip" {
			expected := int64(-1)
			rev := int64(1)
			if ban != nil {
				expected = ban.Revision
				rev = expected + 1
			}
			writes = append(writes, Mutation{record(pk, sk, "ban", rev, a.ttl(), map[string]any{"actor": actor, "reason": reason}), expected, false})
		} else if ban != nil {
			writes = append(writes, Mutation{Item: *ban, Expected: ban.Revision, Delete: true})
		}
	default:
		return nil, problem(400, "Ação de moderação inválida.")
	}
	writes = append(writes, Mutation{record(visitorPK(e.ID), v.ID, "visitor", row.Revision+1, v.ExpiresAt, v), row.Revision, false}, a.outbox(e.ID, "moderation", a.now(), "", ""), Mutation{record(eventPK(e.ID)+"#AUDIT", fmt.Sprintf("%016d#%s", a.now(), id()), "audit", 1, 0, map[string]any{"actor": actor, "action": action, "visitorId": vid, "reason": reason, "at": a.now()}), -1, false})
	err = a.DB.Write(ctx, writes)
	return map[string]bool{"ok": true}, err
}
