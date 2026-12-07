package messaging

import (
	"context"
	"errors"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	snstypes "github.com/aws/aws-sdk-go-v2/service/sns/types"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

// SNSAPI is the subset of the SNS client the bus uses.
// *sns.Client implements it. Tests pass an in-process fake.
type SNSAPI interface {
	Publish(ctx context.Context, params *sns.PublishInput, optFns ...func(*sns.Options)) (*sns.PublishOutput, error)
}

// SQSAPI is the subset of the SQS client the bus uses.
// *sqs.Client implements it. Tests pass an in-process fake.
type SQSAPI interface {
	ReceiveMessage(ctx context.Context, params *sqs.ReceiveMessageInput, optFns ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error)
	DeleteMessage(ctx context.Context, params *sqs.DeleteMessageInput, optFns ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error)
	ChangeMessageVisibility(ctx context.Context, params *sqs.ChangeMessageVisibilityInput, optFns ...func(*sqs.Options)) (*sqs.ChangeMessageVisibilityOutput, error)
}

// AWSConfig is the SNS/SQS bus. Audit events use the audit topic and queue.
// Kill, approval, and alert events use the alert topic and queue.
// Nil clients load the default AWS config, which calls AWS only on Publish
// or Consume. Tests inject clients and do not call AWS.
type AWSConfig struct {
	Prefix        string
	AuditTopicARN string
	AlertTopicARN string
	AuditQueueURL string
	AlertQueueURL string
	MaxReceive    int
	SNS           SNSAPI
	SQS           SQSAPI
}

// SNSBus publishes through SNS and consumes the subscribed SQS queues.
type SNSBus struct {
	cfg AWSConfig
}

// OpenSNS builds the AWS bus. Injected clients are used as-is.
func OpenSNS(ctx context.Context, cfg AWSConfig) (*SNSBus, error) {
	if cfg.AuditTopicARN == "" || cfg.AlertTopicARN == "" {
		return nil, errors.New("audit and alert topic arns are required")
	}
	if cfg.AuditQueueURL == "" || cfg.AlertQueueURL == "" {
		return nil, errors.New("audit and alert queue urls are required")
	}
	if cfg.Prefix == "" {
		cfg.Prefix = defaultPrefix
	}
	if cfg.MaxReceive <= 0 {
		cfg.MaxReceive = defaultDeliver
	}
	if cfg.SNS == nil || cfg.SQS == nil {
		awsCfg, err := config.LoadDefaultConfig(ctx)
		if err != nil {
			return nil, err
		}
		if cfg.SNS == nil {
			cfg.SNS = sns.NewFromConfig(awsCfg)
		}
		if cfg.SQS == nil {
			cfg.SQS = sqs.NewFromConfig(awsCfg)
		}
	}
	return &SNSBus{cfg: cfg}, nil
}

// Publish sends the event to the topic for its kind.
// MessageGroupId is the subject, so FIFO order is per subject.
func (b *SNSBus) Publish(ctx context.Context, event Event) error {
	subject, body, err := marshalEvent(b.cfg.Prefix, event)
	if err != nil {
		return err
	}
	topic := b.cfg.AlertTopicARN
	if event.Kind == KindAudit {
		topic = b.cfg.AuditTopicARN
	}
	_, err = b.cfg.SNS.Publish(ctx, &sns.PublishInput{
		TopicArn:               aws.String(topic),
		Message:                aws.String(string(body)),
		MessageGroupId:         aws.String(subject),
		MessageDeduplicationId: aws.String(event.ID),
		MessageAttributes: map[string]snstypes.MessageAttributeValue{
			"kind": {
				DataType:    aws.String("String"),
				StringValue: aws.String(string(event.Kind)),
			},
		},
	})
	return err
}

// Consume reads the audit and alert queues until ctx is canceled.
// A handler error releases the message. The queue redrive policy moves it
// to the dead-letter queue after MaxReceive deliveries.
func (b *SNSBus) Consume(ctx context.Context, handler func(context.Context, Event) error) error {
	urls := []string{b.cfg.AuditQueueURL}
	if b.cfg.AlertQueueURL != b.cfg.AuditQueueURL {
		urls = append(urls, b.cfg.AlertQueueURL)
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		delivered := 0
		for _, url := range urls {
			n, err := b.drain(ctx, url, handler)
			if err != nil {
				return err
			}
			delivered += n
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
		if delivered == 0 {
			timer := time.NewTimer(15 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
}

func (b *SNSBus) drain(ctx context.Context, url string, handler func(context.Context, Event) error) (int, error) {
	out, err := b.cfg.SQS.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:            aws.String(url),
		MaxNumberOfMessages: 10,
		WaitTimeSeconds:     0,
		MessageSystemAttributeNames: []sqstypes.MessageSystemAttributeName{
			sqstypes.MessageSystemAttributeNameApproximateReceiveCount,
		},
	})
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, err
	}
	for _, msg := range out.Messages {
		event, err := unmarshalEvent([]byte(aws.ToString(msg.Body)))
		if err != nil {
			_, delErr := b.cfg.SQS.DeleteMessage(ctx, &sqs.DeleteMessageInput{
				QueueUrl:      aws.String(url),
				ReceiptHandle: msg.ReceiptHandle,
			})
			if delErr != nil {
				return 0, delErr
			}
			continue
		}
		if herr := handler(ctx, event); herr != nil {
			_, visErr := b.cfg.SQS.ChangeMessageVisibility(ctx, &sqs.ChangeMessageVisibilityInput{
				QueueUrl:          aws.String(url),
				ReceiptHandle:     msg.ReceiptHandle,
				VisibilityTimeout: 0,
			})
			if visErr != nil {
				return 0, visErr
			}
			continue
		}
		if _, err := b.cfg.SQS.DeleteMessage(ctx, &sqs.DeleteMessageInput{
			QueueUrl:      aws.String(url),
			ReceiptHandle: msg.ReceiptHandle,
		}); err != nil {
			return 0, err
		}
	}
	return len(out.Messages), nil
}

// Close releases nothing. AWS clients do not hold a connection pool here.
func (b *SNSBus) Close() error { return nil }
