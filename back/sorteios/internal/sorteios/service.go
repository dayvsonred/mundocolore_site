package sorteios

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/apigatewaymanagementapi"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/golang-jwt/jwt/v5"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
)

type Transport interface {
	Send(context.Context, string, any) error
	Close(context.Context, string) error
	Enqueue(context.Context, Job, int32) error
}
type App struct {
	DB        Store
	Transport Transport
	Now       func() time.Time
	Secret    []byte
	Origins   []string
	WSURL     string
	Lookup    func(context.Context, string, string) (map[string]any, error)
}
type awsTransport struct {
	WS       *apigatewaymanagementapi.Client
	Queue    *sqs.Client
	QueueURL string
}

func (a awsTransport) Send(ctx context.Context, cid string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(b) > 30000 {
		return problem(413, "Mensagem excedeu o tamanho permitido.")
	}
	_, err = a.WS.PostToConnection(ctx, &apigatewaymanagementapi.PostToConnectionInput{ConnectionId: aws.String(cid), Data: b})
	return err
}
func (a awsTransport) Close(ctx context.Context, cid string) error {
	_, err := a.WS.DeleteConnection(ctx, &apigatewaymanagementapi.DeleteConnectionInput{ConnectionId: aws.String(cid)})
	return err
}
func (a awsTransport) Enqueue(ctx context.Context, job Job, delay int32) error {
	b, err := json.Marshal(job)
	if err != nil {
		return err
	}
	_, err = a.Queue.SendMessage(ctx, &sqs.SendMessageInput{QueueUrl: aws.String(a.QueueURL), MessageBody: aws.String(string(b)), DelaySeconds: delay})
	return err
}
func NewAWS(ctx context.Context) (*App, error) {
	secret := os.Getenv("JWT_SECRET")
	if len(secret) < 32 {
		return nil, errors.New("JWT_SECRET deve ter pelo menos 32 caracteres")
	}
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, err
	}
	db := dynamodb.NewFromConfig(cfg)
	app := &App{DB: DynamoStore{db, env("TABLE_NAME", "mundocolore-sorteios")}, Now: time.Now, Secret: []byte(secret), Origins: strings.Split(env("ALLOWED_ORIGINS", "https://mundocolorestore.com"), ","), WSURL: os.Getenv("WEBSOCKET_URL")}
	ws := apigatewaymanagementapi.NewFromConfig(cfg, func(o *apigatewaymanagementapi.Options) {
		o.BaseEndpoint = aws.String(os.Getenv("WS_MANAGEMENT_ENDPOINT"))
	})
	app.Transport = awsTransport{ws, sqs.NewFromConfig(cfg), os.Getenv("JOBS_QUEUE_URL")}
	app.Lookup = func(ctx context.Context, kind, sourceID string) (map[string]any, error) {
		table := env("ROLE_TABLE_NAME", "mundocolore-role")
		keys := key("", "")
		switch kind {
		case "role":
			table = env("ROLE_TABLE_NAME", "mundocolore-role")
			keys = singleKey("id", sourceID)
		case "site":
			table = env("USERS_TABLE_NAME", "mundocolore-users")
			keys = singleKey("id", sourceID)
		case "manual":
			table = env("MANUAL_CUSTOMERS_TABLE_NAME", "mundocolore-customers-manual")
			keys = key("CLIENT#"+sourceID, "META")
		default:
			return nil, problem(400, "Origem inválida.")
		}
		out, e := db.GetItem(ctx, &dynamodb.GetItemInput{TableName: aws.String(table), Key: keys, ConsistentRead: aws.Bool(true)})
		if e != nil {
			return nil, e
		}
		var value map[string]any
		e = attributevalue.UnmarshalMap(out.Item, &value)
		return value, e
	}
	return app, nil
}
func env(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
func singleKey(name, value string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{name: &types.AttributeValueMemberS{Value: value}}
}
func formatInt(v int64) string { return strconv.FormatInt(v, 10) }
func (a *App) now() int64      { return a.Now().UnixMilli() }
func (a *App) ttl() int64      { return a.Now().Add(retention).Unix() }
func (a *App) allowed(origin string) bool {
	for _, v := range a.Origins {
		if strings.TrimSpace(v) == origin {
			return true
		}
	}
	return false
}
func (a *App) user(token string) (string, error) {
	if len(a.Secret) < 32 {
		return "", problem(503, "Autenticação não configurada.")
	}
	parsed, err := jwt.Parse(token, func(t *jwt.Token) (any, error) { return a.Secret, nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired(), jwt.WithTimeFunc(a.Now))
	if err != nil || !parsed.Valid {
		return "", problem(401, "Entre novamente para continuar.")
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return "", problem(401, "Token inválido.")
	}
	uid, _ := claims["user_id"].(string)
	if uid == "" {
		uid, _ = claims["sub"].(string)
	}
	if uid == "" {
		return "", problem(401, "Token sem usuário.")
	}
	return uid, nil
}
func (a *App) admin(ctx context.Context, token string) (string, error) {
	uid, err := a.user(token)
	if err != nil {
		return "", err
	}
	r, err := a.Lookup(ctx, "role", uid)
	if err != nil {
		return "", err
	}
	if r["active"] != true || (r["deactivated_at"] != nil && r["deactivated_at"] != "") {
		return "", problem(403, "Acesso restrito ao administrador.")
	}
	return uid, nil
}
func eventPK(e string) string    { return "EVENT#" + e }
func visitorPK(e string) string  { return eventPK(e) + "#VISITORS" }
func presencePK(e string) string { return eventPK(e) + "#PRESENCE" }
func (a *App) event(ctx context.Context, eid string) (Event, error) {
	row, err := a.DB.Get(ctx, eventPK(eid), "META")
	if err != nil {
		return Event{}, err
	}
	return decode[Event](row)
}
func (a *App) publicEvent(ctx context.Context, pid string) (Event, error) {
	row, err := a.DB.Get(ctx, "PUBLIC#"+pid, "META")
	if err != nil {
		return Event{}, err
	}
	v, e := decode[struct {
		ID string `json:"id"`
	}](row)
	if e != nil {
		return Event{}, e
	}
	event, e := a.event(ctx, v.ID)
	if e == nil && event.State == "DRAFT" {
		return Event{}, problem(404, "Sorteio ainda não publicado.")
	}
	return event, e
}
func (a *App) visitor(ctx context.Context, eid, vid string) (Visitor, *Item, error) {
	row, err := a.DB.Get(ctx, visitorPK(eid), vid)
	if err != nil {
		return Visitor{}, nil, err
	}
	v, err := decode[Visitor](row)
	return v, row, err
}
func normalizedIP(ip string) string {
	p, err := netip.ParseAddr(ip)
	if err != nil {
		return ""
	}
	return p.Unmap().String()
}
func (a *App) ipKey(ip string) string { return digest(string(a.Secret) + "/ip/" + normalizedIP(ip)) }
func (a *App) authorizeVisitor(ctx context.Context, eid, token, ip string) (Visitor, error) {
	row, err := a.DB.Get(ctx, "TOKEN#"+digest(token), "META")
	if err != nil {
		return Visitor{}, err
	}
	if token == "" || row == nil {
		return Visitor{}, problem(401, "Entre no sorteio novamente.")
	}
	c, err := decode[Credential](row)
	if err != nil {
		return Visitor{}, err
	}
	if c.EventID != eid || c.ExpiresAt <= a.Now().Unix() {
		return Visitor{}, problem(401, "Sua entrada expirou.")
	}
	v, _, err := a.visitor(ctx, eid, c.VisitorID)
	if err != nil {
		return Visitor{}, err
	}
	return v, a.checkVisitor(ctx, v, ip)
}
func (a *App) checkVisitor(ctx context.Context, v Visitor, ip string) error {
	if v.Blocked || v.ExpiresAt <= a.Now().Unix() {
		return problem(403, "Acesso indisponível para esta entrada.")
	}
	if v.UserID != "" && v.AuthExpiresAt <= a.Now().Unix() {
		return problem(401, "A sessão do site expirou. Entre no evento novamente.")
	}
	return a.checkIP(ctx, v.EventID, ip)
}
func (a *App) checkIP(ctx context.Context, eid, ip string) error {
	ban, err := a.DB.Get(ctx, eventPK(eid)+"#BANS", a.ipKey(ip))
	if err != nil {
		return err
	}
	if ban != nil && ban.ExpiresAt > a.Now().Unix() {
		return problem(403, "Acesso indisponível para esta conexão.")
	}
	return nil
}
func (a *App) all(ctx context.Context, pk, prefix string) ([]Item, error) {
	items := []Item{}
	cursor := ""
	for {
		p, err := a.DB.Page(ctx, pk, prefix, cursor, 100)
		if err != nil {
			return nil, err
		}
		items = append(items, p.Items...)
		cursor = p.Cursor
		if cursor == "" {
			return items, nil
		}
	}
}
func (a *App) outbox(eid, kind string, when int64, channel, messageKey string) Mutation {
	j := Job{ID: id(), EventID: eid, Kind: kind, NotBefore: when, Channel: channel, MessageKey: messageKey}
	return Mutation{record(eventPK(eid)+"#OUTBOX", j.ID, "outbox", 1, a.ttl(), j), -1, false}
}
