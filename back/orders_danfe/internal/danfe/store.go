package danfe

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/awserr"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/aws/aws-sdk-go/service/dynamodb/dynamodbattribute"
	"github.com/aws/aws-sdk-go/service/dynamodb/dynamodbiface"
)

var ErrConflict = errors.New("registro já existe ou importação em andamento; aguarde e tente novamente")

type Store interface {
	Atomic(context.Context, []Change) error
	BatchGet(context.Context, string, []Record) ([]Record, error)
	Get(context.Context, string, string, string) (Record, error)
	Put(context.Context, string, Record, bool) error
	BatchPut(context.Context, string, []Record) error
	Page(context.Context, string, string, string, string, int, string) ([]Record, string, error)
	Acquire(context.Context, string, Record, string) error
	Finish(context.Context, string, Record, string) error
}
type DynamoStore struct{ DB dynamodbiface.DynamoDBAPI }

// Revision checks protect reservations and make audit+state changes indivisible.
type Change struct {
	Table       string
	Item        Record
	Create      bool
	Revision    int64
	OperationID string
}

func revision(r Record) int64 {
	switch v := r["revision"].(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	}
	return 0
}
func (s DynamoStore) Atomic(ctx context.Context, changes []Change) error {
	writes := []*dynamodb.TransactWriteItem{}
	metadata := map[string]bool{}
	for _, c := range changes {
		if str(c.Item, "sk") == "META" {
			metadata[c.Table+"|"+str(c.Item, "pk")] = true
		}
	}
	guards := map[string]bool{}
	for _, c := range changes {
		item, e := dynamodbattribute.MarshalMap(c.Item)
		if e != nil {
			return e
		}
		p := &dynamodb.Put{TableName: aws.String(c.Table), Item: item}
		if c.Create {
			p.ConditionExpression = aws.String("attribute_not_exists(pk)")
		} else {
			p.ConditionExpression = aws.String("attribute_exists(pk) AND #r = :r")
			if c.Revision == 0 {
				p.ConditionExpression = aws.String("attribute_exists(pk) AND (attribute_not_exists(#r) OR #r = :r)")
			}
			p.ExpressionAttributeNames = map[string]*string{"#r": aws.String("revision")}
			p.ExpressionAttributeValues = map[string]*dynamodb.AttributeValue{":r": {N: aws.String(strconv.FormatInt(c.Revision, 10))}}
		}
		pk := str(c.Item, "pk")
		if !c.Create && str(c.Item, "sk") == "META" && (strings.HasPrefix(pk, "ORDER#") || strings.HasPrefix(pk, "CLIENT#")) {
			if p.ExpressionAttributeNames == nil {
				p.ExpressionAttributeNames = map[string]*string{}
			}
			p.ExpressionAttributeNames["#lock"] = aws.String("merge_operation_id")
			condition := "attribute_not_exists(#lock)"
			if c.OperationID != "" {
				condition = "#lock = :operation"
				p.ExpressionAttributeValues[":operation"] = &dynamodb.AttributeValue{S: aws.String(c.OperationID)}
			}
			p.ConditionExpression = aws.String("(" + aws.StringValue(p.ConditionExpression) + ") AND " + condition)
			if strings.HasPrefix(pk, "CLIENT#") && c.OperationID == "" {
				p.ConditionExpression = aws.String(aws.StringValue(p.ConditionExpression) + " AND attribute_not_exists(merged_into)")
			}
		}
		writes = append(writes, &dynamodb.TransactWriteItem{Put: p})
		guardKey := c.Table + "|" + pk
		if strings.HasPrefix(pk, "ORDER#") && str(c.Item, "sk") != "META" && !metadata[guardKey] && !guards[guardKey] {
			guards[guardKey] = true
			check := &dynamodb.Update{TableName: aws.String(c.Table), Key: key(pk, "META"), UpdateExpression: aws.String("ADD #revision :one"), ConditionExpression: aws.String("attribute_exists(pk) AND attribute_not_exists(#lock)"), ExpressionAttributeNames: map[string]*string{"#lock": aws.String("merge_operation_id"), "#revision": aws.String("revision")}, ExpressionAttributeValues: map[string]*dynamodb.AttributeValue{":one": {N: aws.String("1")}}}
			if c.OperationID != "" {
				check.ConditionExpression = aws.String("#lock = :operation")
				check.ExpressionAttributeValues[":operation"] = &dynamodb.AttributeValue{S: aws.String(c.OperationID)}
			}
			writes = append(writes, &dynamodb.TransactWriteItem{Update: check})
		}
	}
	if len(writes) > 100 {
		return fmt.Errorf("operação excede o limite transacional")
	}
	_, e := s.DB.TransactWriteItemsWithContext(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: writes})
	if a, ok := e.(*dynamodb.TransactionCanceledException); ok {
		for _, r := range a.CancellationReasons {
			if aws.StringValue(r.Code) == "ConditionalCheckFailed" {
				return ErrConflict
			}
		}
	}
	return conditional(e)
}
func (s DynamoStore) BatchGet(ctx context.Context, table string, keys []Record) ([]Record, error) {
	out := []Record{}
	for start := 0; start < len(keys); start += 100 {
		end := start + 100
		if end > len(keys) {
			end = len(keys)
		}
		kk := []map[string]*dynamodb.AttributeValue{}
		for _, k := range keys[start:end] {
			kk = append(kk, key(str(k, "pk"), str(k, "sk")))
		}
		pending := map[string]*dynamodb.KeysAndAttributes{table: {Keys: kk, ConsistentRead: aws.Bool(true)}}
		for attempt := 0; len(pending) > 0; attempt++ {
			r, e := s.DB.BatchGetItemWithContext(ctx, &dynamodb.BatchGetItemInput{RequestItems: pending})
			if e != nil {
				return nil, e
			}
			var rows []Record
			if e = dynamodbattribute.UnmarshalListOfMaps(r.Responses[table], &rows); e != nil {
				return nil, e
			}
			out = append(out, rows...)
			pending = r.UnprocessedKeys
			if len(pending) > 0 {
				if attempt >= 6 {
					return nil, fmt.Errorf("banco ocupado; tente novamente")
				}
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(time.Duration(attempt+1) * 50 * time.Millisecond):
				}
			}
		}
	}
	return out, nil
}

func (s DynamoStore) BatchPut(ctx context.Context, table string, rows []Record) error {
	for start := 0; start < len(rows); start += 25 {
		end := start + 25
		if end > len(rows) {
			end = len(rows)
		}
		writes := []*dynamodb.WriteRequest{}
		for _, row := range rows[start:end] {
			item, e := dynamodbattribute.MarshalMap(row)
			if e != nil {
				return e
			}
			writes = append(writes, &dynamodb.WriteRequest{PutRequest: &dynamodb.PutRequest{Item: item}})
		}
		pending := map[string][]*dynamodb.WriteRequest{table: writes}
		for attempt := 0; len(pending) > 0; attempt++ {
			result, e := s.DB.BatchWriteItemWithContext(ctx, &dynamodb.BatchWriteItemInput{RequestItems: pending})
			if e != nil {
				return e
			}
			pending = result.UnprocessedItems
			if len(pending) > 0 {
				if attempt >= 6 {
					return fmt.Errorf("banco ocupado; aguarde dois minutos e reenvie o arquivo")
				}
				timer := time.NewTimer(time.Duration(1<<attempt) * 50 * time.Millisecond)
				select {
				case <-ctx.Done():
					timer.Stop()
					return ctx.Err()
				case <-timer.C:
				}
			}
		}
	}
	return nil
}

func key(pk, sk string) map[string]*dynamodb.AttributeValue {
	return map[string]*dynamodb.AttributeValue{"pk": {S: aws.String(pk)}, "sk": {S: aws.String(sk)}}
}
func conditional(err error) error {
	if e, ok := err.(awserr.Error); ok && e.Code() == dynamodb.ErrCodeConditionalCheckFailedException {
		return ErrConflict
	}
	return err
}
func (s DynamoStore) Get(ctx context.Context, table, pk, sk string) (Record, error) {
	k := key(pk, sk)
	if sk == "" {
		k = map[string]*dynamodb.AttributeValue{"id": {S: aws.String(pk)}}
	}
	r, e := s.DB.GetItemWithContext(ctx, &dynamodb.GetItemInput{TableName: aws.String(table), Key: k, ConsistentRead: aws.Bool(true)})
	if e != nil {
		return nil, e
	}
	if len(r.Item) == 0 {
		return nil, nil
	}
	var out Record
	e = dynamodbattribute.UnmarshalMap(r.Item, &out)
	return out, e
}
func (s DynamoStore) Put(ctx context.Context, table string, r Record, create bool) error {
	item, e := dynamodbattribute.MarshalMap(r)
	if e != nil {
		return e
	}
	in := &dynamodb.PutItemInput{TableName: aws.String(table), Item: item}
	if create {
		in.ConditionExpression = aws.String("attribute_not_exists(pk)")
	}
	_, e = s.DB.PutItemWithContext(ctx, in)
	return conditional(e)
}
func (s DynamoStore) Page(ctx context.Context, table, index, pk, prefix string, limit int, cursor string) ([]Record, string, error) {
	pkName, skName := "pk", "sk"
	if index != "" {
		pkName = index + "pk"
		skName = index + "sk"
	}
	if index == "product-id" {
		pkName, skName = "product_id", "id"
	}
	in := &dynamodb.QueryInput{TableName: aws.String(table), KeyConditionExpression: aws.String("#p = :p"), ExpressionAttributeNames: map[string]*string{"#p": aws.String(pkName)}, ExpressionAttributeValues: map[string]*dynamodb.AttributeValue{":p": {S: aws.String(pk)}}, Limit: aws.Int64(int64(limit)), ScanIndexForward: aws.Bool(false)}
	if prefix != "" {
		in.KeyConditionExpression = aws.String("#p = :p AND begins_with(#s, :s)")
		in.ExpressionAttributeNames["#s"] = aws.String(skName)
		in.ExpressionAttributeValues[":s"] = &dynamodb.AttributeValue{S: aws.String(prefix)}
	}
	if index != "" {
		in.IndexName = aws.String(index + "-index")
	} else {
		in.ConsistentRead = aws.Bool(true)
	}
	if cursor != "" {
		b, e := base64.RawURLEncoding.DecodeString(cursor)
		if e != nil {
			return nil, "", fmt.Errorf("cursor inválido")
		}
		if e = json.Unmarshal(b, &in.ExclusiveStartKey); e != nil {
			return nil, "", fmt.Errorf("cursor inválido")
		}
	}
	r, e := s.DB.QueryWithContext(ctx, in)
	if e != nil {
		return nil, "", e
	}
	out := []Record{}
	if e = dynamodbattribute.UnmarshalListOfMaps(r.Items, &out); e != nil {
		return nil, "", e
	}
	next := ""
	if len(r.LastEvaluatedKey) > 0 {
		b, _ := json.Marshal(r.LastEvaluatedKey)
		next = base64.RawURLEncoding.EncodeToString(b)
	}
	return out, next, nil
}
func (s DynamoStore) Acquire(ctx context.Context, table string, r Record, owner string) error {
	r["owner"] = owner
	r["lease_until"] = time.Now().Unix() + 120
	r["status"] = "processing"
	item, e := dynamodbattribute.MarshalMap(r)
	if e != nil {
		return e
	}
	_, e = s.DB.PutItemWithContext(ctx, &dynamodb.PutItemInput{TableName: aws.String(table), Item: item, ConditionExpression: aws.String("attribute_not_exists(pk) OR (#status <> :done AND lease_until < :now)"), ExpressionAttributeNames: map[string]*string{"#status": aws.String("status")}, ExpressionAttributeValues: map[string]*dynamodb.AttributeValue{":done": {S: aws.String("complete")}, ":now": {N: aws.String(strconv.FormatInt(time.Now().Unix(), 10))}}})
	return conditional(e)
}
func (s DynamoStore) Finish(ctx context.Context, table string, r Record, owner string) error {
	delete(r, "lease_until")
	delete(r, "owner")
	r["status"] = "complete"
	item, e := dynamodbattribute.MarshalMap(r)
	if e != nil {
		return e
	}
	_, e = s.DB.PutItemWithContext(ctx, &dynamodb.PutItemInput{TableName: aws.String(table), Item: item, ConditionExpression: aws.String("#owner = :owner"), ExpressionAttributeNames: map[string]*string{"#owner": aws.String("owner")}, ExpressionAttributeValues: map[string]*dynamodb.AttributeValue{":owner": {S: aws.String(owner)}}})
	return conditional(e)
}
func all(ctx context.Context, s Store, table, index, pk, prefix string) ([]Record, error) {
	out := []Record{}
	cursor := ""
	for {
		rows, next, e := s.Page(ctx, table, index, pk, prefix, 200, cursor)
		if e != nil {
			return nil, e
		}
		out = append(out, rows...)
		if next == "" {
			return out, nil
		}
		cursor = next
	}
}
