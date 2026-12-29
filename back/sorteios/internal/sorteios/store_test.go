package sorteios

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"net/http"
	"net/http/httptest"
	"testing"
)

func localDynamo(server *httptest.Server) *dynamodb.Client {
	return dynamodb.NewFromConfig(aws.Config{Region: "sa-east-1", Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{AccessKeyID: "local-test", SecretAccessKey: "local-test"}, nil
	}), Retryer: func() aws.Retryer { return aws.NopRetryer{} }}, func(o *dynamodb.Options) { o.BaseEndpoint = aws.String(server.URL) })
}
func TestSDKQueryWithoutSortPrefixDoesNotSendEmptyKeyCondition(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload["KeyConditionExpression"] != "pk = :pk" {
			t.Error("unexpected condition", payload["KeyConditionExpression"])
		}
		values := payload["ExpressionAttributeValues"].(map[string]any)
		if _, found := values[":prefix"]; found {
			t.Error("empty sort-key expression emitted")
		}
		w.Header().Set("Content-Type", "application/x-amz-json-1.0")
		_, _ = w.Write([]byte(`{"Items":[],"Count":0}`))
	}))
	defer server.Close()
	store := DynamoStore{Client: localDynamo(server), Table: "local-test"}
	if _, err := store.Page(context.Background(), "EVENT#test#PRESENCE", "", "", 100); err != nil {
		t.Fatal(err)
	}
}
func TestSDKTransactionConflictIsMappedToDomainConflict(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-amz-json-1.0")
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"__type":"com.amazonaws.dynamodb.v20120810#TransactionCanceledException","CancellationReasons":[{"Code":"ConditionalCheckFailed","Message":"version changed"}]}`))
	}))
	defer server.Close()
	store := DynamoStore{Client: localDynamo(server), Table: "local-test"}
	err := store.Write(context.Background(), []Mutation{{Item: record("EVENT#test", "META", "event", 2, 0, map[string]bool{"safe": true}), Expected: 1}})
	if !errors.Is(err, ErrConflict) {
		t.Fatal("SDK conflict not translated", err)
	}
}
