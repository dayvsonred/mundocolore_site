package sorteios

import (
	"context"
	"errors"
	"github.com/aws/aws-sdk-go-v2/service/apigatewaymanagementapi/types"
	"sync"
)

func (a *App) visitorAdmin(ctx context.Context, v Visitor) (bool, error) {
	if v.UserID == "" || v.AuthExpiresAt <= a.Now().Unix() {
		return false, nil
	}
	r, err := a.Lookup(ctx, "role", v.UserID)
	if err != nil {
		return false, err
	}
	return r["active"] == true && (r["deactivated_at"] == nil || r["deactivated_at"] == ""), nil
}
func (a *App) QueueOutbox(ctx context.Context, job Job) error {
	delay := int64(0)
	if job.NotBefore > a.now() {
		delay = (job.NotBefore - a.now() + 999) / 1000
	}
	if delay > 900 {
		delay = 900
	}
	return a.Transport.Enqueue(ctx, job, int32(delay))
}

// ProcessJob is at-least-once. Persist recipient progress; clients also deduplicate IDs.
func (a *App) ProcessJob(ctx context.Context, in Job) error {
	row, err := a.DB.Get(ctx, eventPK(in.EventID)+"#OUTBOX", in.ID)
	if err != nil || row == nil {
		return err
	}
	job, err := decode[Job](row)
	if err != nil || job.Done {
		return err
	}
	if job.NotBefore > a.now() {
		return a.QueueOutbox(ctx, job)
	}
	if job.Kind == "reveal" {
		_, err = a.finalize(ctx, job.EventID, job.MessageKey)
		if err != nil {
			return err
		}
		job.Done = true
		return a.DB.Write(ctx, []Mutation{{record(row.PK, row.SK, "outbox", row.Revision+1, row.ExpiresAt, job), row.Revision, false}})
	}
	e, err := a.event(ctx, job.EventID)
	if err != nil {
		return err
	}
	var msg Message
	var sender Visitor
	if job.Kind == "chat" {
		message, er := a.DB.Get(ctx, chatPK(e.ID, job.Channel), job.MessageKey)
		if er != nil {
			return er
		}
		msg, err = decode[Message](message)
		if err != nil {
			return err
		}
		sender, _, err = a.visitor(ctx, e.ID, msg.VisitorID)
		if err != nil {
			return err
		}
	}
	leases, err := a.all(ctx, presencePK(e.ID), "")
	if err != nil {
		return err
	}
	done := map[string]bool{}
	for _, cid := range job.Delivered {
		done[cid] = true
	}
	type delivery struct {
		cid   string
		value any
	}
	targets := []delivery{}
	visitors := map[string]Visitor{}
	adminCache := map[string]bool{}
	for _, row := range leases {
		l, er := decode[Lease](&row)
		if er != nil {
			return er
		}
		if l.ConnectionID == "" || l.DisconnectedAt != 0 || l.LastSeen <= a.now()-45000 || done[l.ConnectionID] {
			continue
		}
		v, found := visitors[l.VisitorID]
		if !found {
			v, _, err = a.visitor(ctx, e.ID, l.VisitorID)
			if err != nil {
				return err
			}
			visitors[l.VisitorID] = v
		}
		ip := l.IP
		if ip == "" {
			ip = v.IP
		}
		if err = a.checkVisitor(ctx, v, ip); err != nil {
			var p Problem
			if !errors.As(err, &p) {
				return err
			}
			_ = a.Transport.Close(ctx, l.ConnectionID)
			_ = a.disconnect(ctx, l.ConnectionID)
			continue
		}
		isAdmin, known := adminCache[v.ID]
		if !known {
			isAdmin, err = a.visitorAdmin(ctx, v)
			if err != nil {
				return err
			}
			adminCache[v.ID] = isAdmin
		}
		if job.Kind == "chat" {
			if (job.Channel == "MODERATED" || sender.Muted) && v.ID != sender.ID && !isAdmin {
				continue
			}
			targets = append(targets, delivery{l.ConnectionID, map[string]any{"type": "chat.message", "id": job.ID, "message": publicMessage(msg, v.ID, job.Channel == "MODERATED" || sender.Muted, isAdmin)}})
		} else {
			targets = append(targets, delivery{l.ConnectionID, map[string]any{"type": "sync.required", "id": job.ID, "reason": job.Kind, "version": e.Version}})
		}
	}
	var mu sync.Mutex
	var first error
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, target := range targets {
		sem <- struct{}{}
		wg.Add(1)
		go func(target delivery) {
			defer wg.Done()
			defer func() { <-sem }()
			err := a.Transport.Send(ctx, target.cid, target.value)
			var gone *types.GoneException
			if errors.As(err, &gone) {
				_ = a.disconnect(ctx, target.cid)
				err = nil
			}
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				job.Delivered = append(job.Delivered, target.cid)
			} else if first == nil {
				first = err
			}
		}(target)
	}
	wg.Wait()
	job.Done = first == nil
	err = a.DB.Write(ctx, []Mutation{{record(row.PK, row.SK, "outbox", row.Revision+1, row.ExpiresAt, job), row.Revision, false}})
	if err == ErrConflict {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	return first
}
