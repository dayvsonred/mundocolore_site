package sorteios

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var ErrConflict = errors.New("o registro mudou; atualize a página e tente novamente")

type Problem struct {
	Status  int
	Message string
}

func (p Problem) Error() string                { return p.Message }
func problem(status int, message string) error { return Problem{status, message} }

type Item struct {
	PK        string `dynamodbav:"pk" json:"pk"`
	SK        string `dynamodbav:"sk" json:"sk"`
	Revision  int64  `dynamodbav:"revision" json:"revision"`
	ExpiresAt int64  `dynamodbav:"expiresAt,omitempty" json:"expiresAt,omitempty"`
	Entity    string `dynamodbav:"entity_type" json:"entity_type"`
	Data      string `dynamodbav:"payload" json:"payload"`
}

func record(pk, sk, entity string, revision, expires int64, value any) Item {
	b, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return Item{PK: pk, SK: sk, Entity: entity, Revision: revision, ExpiresAt: expires, Data: string(b)}
}
func decode[T any](item *Item) (T, error) {
	var value T
	if item == nil {
		return value, problem(404, "Registro não encontrado.")
	}
	err := json.Unmarshal([]byte(item.Data), &value)
	return value, err
}
func id() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func digest(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:]) }
func clean(s string, max int) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > max || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", problem(400, fmt.Sprintf("Informe um texto de 1 a %d caracteres, sem caracteres de controle.", max))
	}
	return s, nil
}

type Participant struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	SourceType string      `json:"sourceType"`
	SourceID   string      `json:"sourceId,omitempty"`
	WonRound   int         `json:"wonRound,omitempty"`
	Sources    []SourceRef `json:"sources,omitempty"`
}
type SourceRef struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}
type Round struct {
	ID         string `json:"id"`
	Number     int    `json:"number"`
	StartAt    int64  `json:"startAt"`
	RevealAt   int64  `json:"revealAt"`
	WinnerID   string `json:"winnerId"`
	WinnerName string `json:"winnerName"`
	Finalized  bool   `json:"finalized"`
	Mode       string `json:"mode"`
}
type Event struct {
	ID              string        `json:"id"`
	PublicID        string        `json:"publicId"`
	Title           string        `json:"title"`
	Description     string        `json:"description"`
	Prize           string        `json:"prize"`
	InitialName     string        `json:"initialName"`
	State           string        `json:"state"`
	Version         int64         `json:"version"`
	CreatedAt       int64         `json:"createdAt"`
	ClosesAt        int64         `json:"closesAt"`
	WinnerCount     int           `json:"winnerCount"`
	DurationSeconds int           `json:"durationSeconds"`
	AutoContinue    bool          `json:"autoContinue"`
	Participants    []Participant `json:"participants"`
	Predefined      []string      `json:"predefined"`
	Rounds          []Round       `json:"rounds"`
}

// Public DTOs are deliberately built field by field. Never marshal Event to a public socket.
func (e Event) Public(now int64) map[string]any {
	people := make([]map[string]any, 0, len(e.Participants))
	for _, p := range e.Participants {
		people = append(people, map[string]any{"id": p.ID, "name": p.Name, "wonRound": p.WonRound})
	}
	rounds := make([]map[string]any, 0, len(e.Rounds))
	state := e.State
	for _, r := range e.Rounds {
		out := map[string]any{"id": r.ID, "number": r.Number, "startAt": r.StartAt, "revealAt": r.RevealAt, "finalized": r.Finalized}
		if r.Finalized && now >= r.RevealAt {
			out["winnerId"] = r.WinnerID
			out["winnerName"] = r.WinnerName
		}
		rounds = append(rounds, out)
		if !r.Finalized && e.State == "DRAWING" && now < r.StartAt {
			state = "SCHEDULED"
		}
	}
	return map[string]any{"id": e.PublicID, "publicId": e.PublicID, "title": e.Title, "description": e.Description, "prize": e.Prize, "initialName": e.InitialName, "state": state, "version": e.Version, "winnerCount": e.WinnerCount, "closesAt": e.ClosesAt, "participants": people, "rounds": rounds}
}

type Visitor struct {
	ID            string `json:"id"`
	EventID       string `json:"eventId"`
	Name          string `json:"name"`
	UserID        string `json:"userId,omitempty"`
	AuthExpiresAt int64  `json:"authExpiresAt,omitempty"`
	Muted         bool   `json:"muted"`
	Blocked       bool   `json:"blocked"`
	IP            string `json:"ip"`
	ConnectedAt   int64  `json:"connectedAt"`
	ExpiresAt     int64  `json:"expiresAt"`
}
type Credential struct {
	EventID   string `json:"eventId"`
	VisitorID string `json:"visitorId"`
	ExpiresAt int64  `json:"expiresAt"`
}
type Lease struct {
	ID               string `json:"id"`
	EventID          string `json:"eventId"`
	VisitorID        string `json:"visitorId"`
	IdentityKey      string `json:"identityKey"`
	Name             string `json:"name"`
	ConnectionID     string `json:"connectionId"`
	IP               string `json:"ip"`
	ConnectedAt      int64  `json:"connectedAt"`
	LastSeen         int64  `json:"lastSeen"`
	DisconnectedAt   int64  `json:"disconnectedAt"`
	Visibility       string `json:"visibilityState"`
	Seq              int64  `json:"seq"`
	ConfirmedSeconds int64  `json:"confirmedSeconds"`
	ExpiresAt        int64  `json:"expiresAt"`
}
type Connection struct {
	EventID   string `json:"eventId"`
	VisitorID string `json:"visitorId"`
	SessionID string `json:"sessionId"`
	IP        string `json:"ip"`
	ExpiresAt int64  `json:"expiresAt"`
}
type Ticket struct {
	Connection `json:"connection"`
	ExpiresAt  int64 `json:"expiresAt"`
}
type Message struct {
	ID        string `json:"id"`
	VisitorID string `json:"visitorId"`
	Name      string `json:"name"`
	Text      string `json:"text"`
	CreatedAt int64  `json:"createdAt"`
	Channel   string `json:"-"`
}
type Job struct {
	ID         string   `json:"id"`
	EventID    string   `json:"eventId"`
	Kind       string   `json:"kind"`
	NotBefore  int64    `json:"notBefore"`
	Channel    string   `json:"channel,omitempty"`
	MessageKey string   `json:"messageKey,omitempty"`
	Delivered  []string `json:"delivered,omitempty"`
	Done       bool     `json:"done,omitempty"`
}
type Receipt struct {
	Fingerprint string `json:"fingerprint"`
	Result      any    `json:"result"`
}
type Request struct {
	Path       string            `json:"path"`
	HTTPMethod string            `json:"httpMethod"`
	Headers    map[string]string `json:"headers"`
	Query      map[string]string `json:"queryStringParameters"`
	Body       string            `json:"body"`
	Base64     bool              `json:"isBase64Encoded"`
	Context    struct {
		RouteKey     string `json:"routeKey"`
		ConnectionID string `json:"connectionId"`
		RequestID    string `json:"requestId"`
		Identity     struct {
			SourceIP string `json:"sourceIp"`
		} `json:"identity"`
	} `json:"requestContext"`
}
type Response struct {
	Status  int               `json:"statusCode"`
	Body    string            `json:"body"`
	Headers map[string]string `json:"headers"`
}

func (r Request) Header(key string) string {
	for k, v := range r.Headers {
		if strings.EqualFold(k, key) {
			return v
		}
	}
	return ""
}
func (r Request) Bearer() string {
	parts := strings.Fields(r.Header("Authorization"))
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		return parts[1]
	}
	return ""
}

const retention = 7 * 24 * time.Hour
