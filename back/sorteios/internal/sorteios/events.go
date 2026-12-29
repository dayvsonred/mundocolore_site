package sorteios

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
)

type EventInput struct {
	Title           string   `json:"title"`
	Description     string   `json:"description"`
	Prize           string   `json:"prize"`
	InitialName     string   `json:"initialName"`
	WinnerCount     int      `json:"winnerCount"`
	DurationSeconds int      `json:"durationSeconds"`
	AutoContinue    bool     `json:"autoContinue"`
	ClosesAt        int64    `json:"closesAt"`
	Predefined      []string `json:"predefined"`
	ExpectedVersion int64    `json:"expectedVersion"`
	RequestID       string   `json:"requestId"`
}

func (a *App) validateEvent(e Event) error {
	if _, err := clean(e.Title, 100); err != nil {
		return err
	}
	if len([]rune(e.Description)) > 1000 || len([]rune(e.Prize)) > 200 || len([]rune(e.InitialName)) > 40 {
		return problem(400, "Descrição, prêmio ou nome inicial muito longo.")
	}
	if e.WinnerCount < 1 || e.WinnerCount > 20 || e.WinnerCount < len(e.Rounds) {
		return problem(400, "Escolha entre 1 e 20 ganhadores, sem remover rodadas já iniciadas.")
	}
	if e.DurationSeconds < 5 || e.DurationSeconds > 30 {
		return problem(400, "A animação deve durar entre 5 e 30 segundos.")
	}
	if e.ClosesAt <= a.now() || e.ClosesAt > a.Now().Add(retention).UnixMilli() {
		return problem(400, "O encerramento deve estar no futuro, em até sete dias.")
	}
	if len(e.Predefined) > e.WinnerCount {
		return problem(400, "Há mais posições pré-definidas do que ganhadores.")
	}
	seen := map[string]bool{}
	for _, pid := range e.Predefined {
		if pid == "" {
			continue
		}
		if seen[pid] {
			return problem(400, "Um participante não pode ocupar duas posições.")
		}
		seen[pid] = true
		found := false
		for _, p := range e.Participants {
			if p.ID == pid {
				found = true
			}
		}
		if !found {
			return problem(400, "O ganhador pré-definido deve ser participante do evento.")
		}
	}
	return nil
}
func catalogKey(e Event) string { return fmt.Sprintf("E#%016d#%s", e.CreatedAt, e.ID) }
func (a *App) saveEvent(ctx context.Context, e Event, expected int64, actor, action string, extra ...Mutation) (Event, error) {
	e.Version = expected + 1
	if expected < 0 {
		e.Version = 1
	}
	summary := map[string]any{"id": e.ID, "publicId": e.PublicID, "title": e.Title, "prize": e.Prize, "state": e.State, "version": e.Version, "createdAt": e.CreatedAt, "participantsCount": len(e.Participants), "winnerCount": e.WinnerCount}
	writes := []Mutation{{record(eventPK(e.ID), "META", "event", e.Version, 0, e), expected, false}, {record("CATALOG#RAFFLES", catalogKey(e), "catalog", e.Version, 0, summary), expected, false}, {record(eventPK(e.ID)+"#AUDIT", fmt.Sprintf("%016d#%s", a.now(), id()), "audit", 1, 0, map[string]any{"actor": actor, "action": action, "at": a.now(), "version": e.Version}), -1, false}, a.outbox(e.ID, "state", a.now(), "", "")}
	writes = append(writes, extra...)
	err := a.DB.Write(ctx, writes)
	return e, err
}
func (a *App) createEvent(ctx context.Context, in EventInput, actor string) (Event, error) {
	if in.DurationSeconds == 0 {
		in.DurationSeconds = 12
	}
	if in.WinnerCount == 0 {
		in.WinnerCount = 1
	}
	if in.ClosesAt == 0 {
		in.ClosesAt = a.now() + 3600000
	}
	e := Event{ID: id(), PublicID: id(), Title: strings.TrimSpace(in.Title), Description: in.Description, Prize: in.Prize, InitialName: in.InitialName, WinnerCount: in.WinnerCount, DurationSeconds: in.DurationSeconds, AutoContinue: in.AutoContinue, ClosesAt: in.ClosesAt, State: "DRAFT", CreatedAt: a.now(), Participants: []Participant{}, Rounds: []Round{}, Predefined: []string{}}
	if err := a.validateEvent(e); err != nil {
		return Event{}, err
	}
	fingerprint := digestJSON(in)
	cached, err := a.receipt(ctx, "ADMIN#"+actor, in.RequestID, fingerprint)
	if err != nil {
		return Event{}, err
	}
	if cached != nil {
		b, _ := json.Marshal(cached)
		err = json.Unmarshal(b, &e)
		return e, err
	}
	e.Version = 1
	receipt := a.receiptMutation("ADMIN#"+actor, in.RequestID, fingerprint, e)
	return a.saveEvent(ctx, e, -1, actor, "create", Mutation{record("PUBLIC#"+e.PublicID, "META", "lookup", 1, 0, map[string]string{"id": e.ID}), -1, false}, receipt)
}
func (a *App) editEvent(ctx context.Context, e Event, in EventInput, actor string) (Event, error) {
	if e.Version != in.ExpectedVersion {
		return Event{}, ErrConflict
	}
	if e.State == "DRAWING" || e.State == "COMPLETED" || e.State == "CANCELLED" {
		return Event{}, problem(409, "Edite somente antes ou entre rodadas.")
	}
	for i := range e.Rounds {
		old := ""
		next := ""
		if i < len(e.Predefined) {
			old = e.Predefined[i]
		}
		if i < len(in.Predefined) {
			next = in.Predefined[i]
		}
		if old != next {
			return Event{}, problem(409, "Uma posição já iniciada não pode ser alterada.")
		}
	}
	e.Title = strings.TrimSpace(in.Title)
	e.Description = in.Description
	e.Prize = in.Prize
	e.InitialName = in.InitialName
	e.WinnerCount = in.WinnerCount
	e.DurationSeconds = in.DurationSeconds
	e.AutoContinue = in.AutoContinue
	e.ClosesAt = in.ClosesAt
	e.Predefined = in.Predefined
	if err := a.validateEvent(e); err != nil {
		return Event{}, err
	}
	return a.saveEvent(ctx, e, in.ExpectedVersion, actor, "edit")
}

type ParticipantInput struct {
	SourceType      string `json:"sourceType"`
	SourceID        string `json:"sourceId"`
	Name            string `json:"name"`
	ExpectedVersion int64  `json:"expectedVersion"`
	CanonicalID     string `json:"canonicalParticipantId"`
}

func (a *App) addParticipant(ctx context.Context, e Event, in ParticipantInput, actor string) (Event, error) {
	if e.Version != in.ExpectedVersion {
		return Event{}, ErrConflict
	}
	if e.State == "DRAWING" || e.State == "COMPLETED" || e.State == "CANCELLED" {
		return Event{}, problem(409, "Participantes só podem mudar antes ou entre rodadas.")
	}
	if len(e.Participants) >= 200 && in.CanonicalID == "" {
		return Event{}, problem(400, "O evento aceita até 200 participantes.")
	}
	if in.SourceType == "" {
		in.SourceType = "event"
	}
	if in.SourceType != "event" && in.SourceType != "site" && in.SourceType != "manual" {
		return Event{}, problem(400, "Origem inválida.")
	}
	if len(in.SourceID) > 100 || len(in.CanonicalID) > 100 {
		return Event{}, problem(400, "Identificador de cadastro inválido.")
	}
	if in.SourceType != "event" {
		if in.SourceID == "" {
			return Event{}, problem(400, "Selecione um cadastro.")
		}
		r, err := a.Lookup(ctx, in.SourceType, in.SourceID)
		if err != nil {
			return Event{}, err
		}
		if len(r) == 0 {
			return Event{}, problem(404, "Cadastro de origem não encontrado.")
		}
		if merged, _ := r["merged_into"].(string); merged != "" {
			return Event{}, problem(409, "Use o cadastro manual de destino da unificação.")
		}
		name, _ := r["name"].(string)
		in.Name = name
		for _, p := range e.Participants {
			if p.SourceType == in.SourceType && p.SourceID == in.SourceID {
				return Event{}, problem(409, "Este cadastro já está inscrito.")
			}
			for _, ref := range p.Sources {
				if ref.Type == in.SourceType && ref.ID == in.SourceID {
					return Event{}, problem(409, "Este cadastro já está vinculado a um participante.")
				}
			}
		}
	}
	if in.CanonicalID != "" {
		if in.SourceType == "event" {
			return Event{}, problem(400, "Selecione uma origem para vincular.")
		}
		for i := range e.Participants {
			if e.Participants[i].ID == in.CanonicalID {
				if len(e.Participants[i].Sources) >= 5 {
					return Event{}, problem(400, "Limite de vínculos atingido.")
				}
				e.Participants[i].Sources = append(e.Participants[i].Sources, SourceRef{Type: in.SourceType, ID: in.SourceID})
				return a.saveEvent(ctx, e, e.Version, actor, "participant.link")
			}
		}
		return Event{}, problem(404, "Participante de destino não encontrado.")
	}
	name, err := clean(in.Name, 40)
	if err != nil {
		return Event{}, err
	}
	e.Participants = append(e.Participants, Participant{ID: id(), Name: name, SourceType: in.SourceType, SourceID: in.SourceID})
	return a.saveEvent(ctx, e, e.Version, actor, "participant.add")
}
func (a *App) removeParticipant(ctx context.Context, e Event, pid string, expected int64, actor string) (Event, error) {
	if e.Version != expected {
		return Event{}, ErrConflict
	}
	if e.State == "DRAWING" || e.State == "COMPLETED" || e.State == "CANCELLED" {
		return Event{}, problem(409, "A lista está bloqueada neste estado.")
	}
	found := false
	next := []Participant{}
	for _, p := range e.Participants {
		if p.ID == pid {
			if p.WonRound > 0 {
				return Event{}, problem(409, "Não é possível remover um ganhador.")
			}
			found = true
			continue
		}
		next = append(next, p)
	}
	if !found {
		return Event{}, problem(404, "Participante não encontrado.")
	}
	for _, v := range e.Predefined {
		if v == pid {
			return Event{}, problem(409, "Remova a pré-definição antes de excluir o participante.")
		}
	}
	e.Participants = next
	return a.saveEvent(ctx, e, e.Version, actor, "participant.remove")
}
func (a *App) schedule(e *Event) error {
	if len(e.Rounds) >= e.WinnerCount {
		return problem(409, "Todas as posições já foram preenchidas.")
	}
	eligible := []Participant{}
	reserved := map[string]bool{}
	for _, r := range e.Rounds {
		reserved[r.WinnerID] = true
	}
	for _, p := range e.Participants {
		if !reserved[p.ID] {
			eligible = append(eligible, p)
		}
	}
	if len(eligible) < e.WinnerCount-len(e.Rounds) {
		return problem(400, "Cadastre participantes suficientes para todas as posições restantes.")
	}
	winner := Participant{}
	mode := "random"
	position := len(e.Rounds)
	if position < len(e.Predefined) && e.Predefined[position] != "" {
		mode = "predefined"
		for _, p := range eligible {
			if p.ID == e.Predefined[position] {
				winner = p
			}
		}
		if winner.ID == "" {
			return problem(409, "O pré-definido desta posição não está elegível.")
		}
	} else {
		// Future fixed winners are reserved for their specified positions.
		future := map[string]bool{}
		for i := position + 1; i < len(e.Predefined); i++ {
			future[e.Predefined[i]] = true
		}
		choices := []Participant{}
		for _, p := range eligible {
			if !future[p.ID] {
				choices = append(choices, p)
			}
		}
		if len(choices) == 0 {
			return problem(409, "Não há participante disponível nesta posição.")
		}
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(choices))))
		if err != nil {
			return err
		}
		winner = choices[n.Int64()]
	}
	start := a.now() + 6000
	reveal := start + int64(e.DurationSeconds)*1000
	if reveal >= e.ClosesAt {
		return problem(409, "Amplie o horário do evento antes da próxima rodada.")
	}
	e.Rounds = append(e.Rounds, Round{ID: id(), Number: position + 1, StartAt: start, RevealAt: reveal, WinnerID: winner.ID, WinnerName: winner.Name, Mode: mode})
	e.State = "DRAWING"
	return nil
}
func (a *App) startRound(ctx context.Context, e Event, actor, requestID string, expected int64) (Event, error) {
	fp := digestJSON(map[string]any{"eventId": e.ID, "expectedVersion": expected, "action": "round"})
	cached, err := a.receipt(ctx, "ADMIN#"+actor, requestID, fp)
	if err != nil {
		return Event{}, err
	}
	if cached != nil {
		var saved Event
		b, _ := json.Marshal(cached)
		err = json.Unmarshal(b, &saved)
		return saved, err
	}
	if expected != e.Version {
		return Event{}, ErrConflict
	}
	if e.State != "OPEN" && e.State != "WINNER" {
		return Event{}, problem(409, "Abra o evento ou aguarde a rodada atual.")
	}
	if err = a.schedule(&e); err != nil {
		return Event{}, err
	}
	e.Version = expected + 1
	r := e.Rounds[len(e.Rounds)-1]
	return a.saveEvent(ctx, e, expected, actor, "round.start", a.outbox(e.ID, "reveal", r.RevealAt, "", r.ID), a.receiptMutation("ADMIN#"+actor, requestID, fp, e))
}
func (a *App) finalize(ctx context.Context, eid, roundID string) (Event, error) {
	for attempt := 0; attempt < 4; attempt++ {
		e, err := a.event(ctx, eid)
		if err != nil {
			return e, err
		}
		if len(e.Rounds) == 0 || e.State != "DRAWING" {
			return e, nil
		}
		i := len(e.Rounds) - 1
		r := &e.Rounds[i]
		if roundID != "" && r.ID != roundID {
			return e, nil
		}
		if r.Finalized || a.now() < r.RevealAt {
			return e, nil
		}
		r.Finalized = true
		for j := range e.Participants {
			if e.Participants[j].ID == r.WinnerID {
				e.Participants[j].WonRound = r.Number
			}
		}
		e.State = "WINNER"
		if len(e.Rounds) >= e.WinnerCount {
			e.State = "COMPLETED"
		}
		extras := []Mutation{}
		if e.AutoContinue && e.State == "WINNER" && a.now() < e.ClosesAt {
			if err = a.schedule(&e); err == nil {
				next := e.Rounds[len(e.Rounds)-1]
				extras = append(extras, a.outbox(e.ID, "reveal", next.RevealAt, "", next.ID))
			}
		}
		saved, err := a.saveEvent(ctx, e, e.Version, "system", "round.reveal", extras...)
		if err == ErrConflict {
			continue
		}
		return saved, err
	}
	return Event{}, ErrConflict
}
func digestJSON(v any) string { b, _ := json.Marshal(v); return digest(string(b)) }

// Materialize time-based closure lazily; no function waits for the event's clock.
func (a *App) refreshEvent(ctx context.Context, eid string) (Event, error) {
	e, err := a.finalize(ctx, eid, "")
	if err != nil {
		return e, err
	}
	if a.now() >= e.ClosesAt && e.State != "COMPLETED" && e.State != "CANCELLED" {
		e.State = "CANCELLED"
		return a.saveEvent(ctx, e, e.Version, "system", "event.expired")
	}
	return e, nil
}
func (a *App) receipt(ctx context.Context, actor, requestID, fp string) (any, error) {
	if len(requestID) < 8 || len(requestID) > 100 {
		return nil, problem(400, "Identificador de operação inválido.")
	}
	row, err := a.DB.Get(ctx, "REQUEST#"+actor, requestID)
	if err != nil || row == nil {
		return nil, err
	}
	r, err := decode[Receipt](row)
	if err == nil && r.Fingerprint != fp {
		return nil, problem(409, "Esta operação já foi usada com outros dados.")
	}
	return r.Result, err
}
func (a *App) receiptMutation(actor, requestID, fp string, result any) Mutation {
	return Mutation{record("REQUEST#"+actor, requestID, "receipt", 1, a.ttl(), Receipt{fp, result}), -1, false}
}
