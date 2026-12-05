package danfe

import (
	"context"
	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/awserr"
	"github.com/aws/aws-sdk-go/aws/request"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/aws/aws-sdk-go/service/dynamodb/dynamodbiface"
	"testing"
)

type queryAPI struct {
	dynamodbiface.DynamoDBAPI
	input *dynamodb.QueryInput
}

func (f *queryAPI) QueryWithContext(_ aws.Context, in *dynamodb.QueryInput, _ ...request.Option) (*dynamodb.QueryOutput, error) {
	f.input = in
	for _, v := range in.ExpressionAttributeValues {
		if v.S != nil && *v.S == "" {
			return nil, awserr.New("ValidationException", "The AttributeValue for a key attribute cannot contain an empty string value", nil)
		}
	}
	return &dynamodb.QueryOutput{}, nil
}
func TestDynamoQueryEmptyPrefixAndItemPrefix(t *testing.T) {
	f := &queryAPI{}
	s := DynamoStore{DB: f}
	if _, _, e := s.Page(context.Background(), "notes", "g1", "INVOICES", "", 50, ""); e != nil {
		t.Fatal(e)
	}
	if aws.StringValue(f.input.KeyConditionExpression) != "#p = :p" || len(f.input.ExpressionAttributeNames) != 1 {
		t.Fatal("empty prefix must not become a sort-key condition")
	}
	if aws.StringValue(f.input.IndexName) != "g1-index" {
		t.Fatal("wrong index")
	}
	if _, _, e := s.Page(context.Background(), "orders", "", "ORDER#1", "ITEM#", 50, ""); e != nil {
		t.Fatal(e)
	}
	if aws.StringValue(f.input.ExpressionAttributeValues[":s"].S) != "ITEM#" || !aws.BoolValue(f.input.ConsistentRead) {
		t.Fatal("item query lost prefix or consistent read")
	}
}
