// Package worker exports the Streams/SQS entrypoint without exposing internal domain packages.
package worker

import (
	"context"
	"encoding/json"
	"github.com/aws/aws-lambda-go/events"
	"mundocolore/sorteios/internal/sorteios"
)

type Handler struct{ App *sorteios.App }

func New(ctx context.Context) (*Handler, error) {
	app, err := sorteios.NewAWS(ctx)
	return &Handler{app}, err
}
func (h *Handler) Handle(ctx context.Context, raw json.RawMessage) (any, error) {
	var envelope struct {
		Records []struct {
			Source string `json:"eventSource"`
		} `json:"Records"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, err
	}
	if len(envelope.Records) == 0 {
		return events.SQSEventResponse{}, nil
	}
	if envelope.Records[0].Source == "aws:dynamodb" {
		var batch events.DynamoDBEvent
		if err := json.Unmarshal(raw, &batch); err != nil {
			return nil, err
		}
		response := events.DynamoDBEventResponse{}
		for _, r := range batch.Records {
			if r.EventName != "INSERT" || r.Change.NewImage["entity_type"].String() != "outbox" {
				continue
			}
			var job sorteios.Job
			err := json.Unmarshal([]byte(r.Change.NewImage["payload"].String()), &job)
			if err == nil {
				err = h.App.QueueOutbox(ctx, job)
			}
			if err != nil {
				response.BatchItemFailures = append(response.BatchItemFailures, events.DynamoDBBatchItemFailure{ItemIdentifier: r.Change.SequenceNumber})
			}
		}
		return response, nil
	}
	var batch events.SQSEvent
	if err := json.Unmarshal(raw, &batch); err != nil {
		return nil, err
	}
	response := events.SQSEventResponse{}
	for _, r := range batch.Records {
		var job sorteios.Job
		err := json.Unmarshal([]byte(r.Body), &job)
		if err == nil {
			err = h.App.ProcessJob(ctx, job)
		}
		if err != nil {
			response.BatchItemFailures = append(response.BatchItemFailures, events.SQSBatchItemFailure{ItemIdentifier: r.MessageId})
		}
	}
	return response, nil
}
