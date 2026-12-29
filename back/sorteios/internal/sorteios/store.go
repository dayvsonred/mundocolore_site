package sorteios

import (
	"context"
	"encoding/base64"
	"errors"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// Expected: -1 creates only; >=0 uses optimistic locking. Delete consumes a ticket atomically.
type Mutation struct {
	Item     Item
	Expected int64
	Delete   bool
}
type Page struct {
	Items  []Item
	Cursor string
}
type Store interface {
	Get(context.Context, string, string) (*Item, error)
	Page(context.Context, string, string, string, int) (Page, error)
	Write(context.Context, []Mutation) error
}
type DynamoStore struct {
	Client *dynamodb.Client
	Table  string
}

func key(pk, sk string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: pk}, "sk": &types.AttributeValueMemberS{Value: sk}}
}
func (d DynamoStore) Get(ctx context.Context, pk, sk string) (*Item, error) {
	out, err := d.Client.GetItem(ctx, &dynamodb.GetItemInput{TableName: aws.String(d.Table), Key: key(pk, sk), ConsistentRead: aws.Bool(true)})
	if err != nil {
		return nil, err
	}
	if len(out.Item) == 0 {
		return nil, nil
	}
	var item Item
	err = attributevalue.UnmarshalMap(out.Item, &item)
	return &item, err
}
func (d DynamoStore) Page(ctx context.Context, pk, prefix, cursor string, limit int) (Page, error) {
	in := &dynamodb.QueryInput{TableName: aws.String(d.Table), ConsistentRead: aws.Bool(true), Limit: aws.Int32(int32(limit)), KeyConditionExpression: aws.String("pk = :pk"), ExpressionAttributeValues: map[string]types.AttributeValue{":pk": &types.AttributeValueMemberS{Value: pk}}}
	if prefix != "" {
		in.KeyConditionExpression = aws.String("pk = :pk AND begins_with(sk, :prefix)")
		in.ExpressionAttributeValues[":prefix"] = &types.AttributeValueMemberS{Value: prefix}
	}
	if cursor != "" {
		b, e := base64.RawURLEncoding.DecodeString(cursor)
		if e != nil || len(b) > 300 {
			return Page{}, problem(400, "Cursor inválido.")
		}
		in.ExclusiveStartKey = key(pk, string(b))
	}
	out, err := d.Client.Query(ctx, in)
	if err != nil {
		return Page{}, err
	}
	p := Page{Items: []Item{}}
	err = attributevalue.UnmarshalListOfMaps(out.Items, &p.Items)
	if v, ok := out.LastEvaluatedKey["sk"].(*types.AttributeValueMemberS); ok {
		p.Cursor = base64.RawURLEncoding.EncodeToString([]byte(v.Value))
	}
	return p, err
}
func (d DynamoStore) Write(ctx context.Context, mutations []Mutation) error {
	if len(mutations) == 0 {
		return nil
	}
	changes := make([]types.TransactWriteItem, 0, len(mutations))
	for _, m := range mutations {
		condition := "attribute_not_exists(pk)"
		var values map[string]types.AttributeValue
		if m.Expected >= 0 {
			condition = "revision = :rev"
			values = map[string]types.AttributeValue{":rev": &types.AttributeValueMemberN{Value: formatInt(m.Expected)}}
		}
		if m.Delete {
			changes = append(changes, types.TransactWriteItem{Delete: &types.Delete{TableName: aws.String(d.Table), Key: key(m.Item.PK, m.Item.SK), ConditionExpression: aws.String(condition), ExpressionAttributeValues: values}})
		} else {
			attrs, err := attributevalue.MarshalMap(m.Item)
			if err != nil {
				return err
			}
			changes = append(changes, types.TransactWriteItem{Put: &types.Put{TableName: aws.String(d.Table), Item: attrs, ConditionExpression: aws.String(condition), ExpressionAttributeValues: values}})
		}
	}
	_, err := d.Client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: changes})
	var cancelled *types.TransactionCanceledException
	if errors.As(err, &cancelled) {
		for _, reason := range cancelled.CancellationReasons {
			if aws.ToString(reason.Code) == "ConditionalCheckFailed" || aws.ToString(reason.Code) == "TransactionConflict" {
				return ErrConflict
			}
		}
	}
	return err
}
