package messaging

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

// fifoBroker is an in-process SNS FIFO topic subscribed to an SQS FIFO queue.
// It preserves order inside a message group and interleaves groups.
// It is not AWS. Live SNS and SQS are not called.
type fifoBroker struct {
	mu         sync.Mutex
	topicQueue map[string]string
	queues     map[string]*fifoQueue
	dlq        map[string]string
	maxReceive int
	publishes  []sns.PublishInput
}

type fifoQueue struct {
	order   []string
	groups  map[string][]*fifoMessage
	visible map[string]*fifoMessage
	next    int
}

type fifoMessage struct {
	id       string
	group    string
	body     string
	receives int
	receipt  string
}

func newFIFOBroker(maxReceive int) *fifoBroker {
	return &fifoBroker{
		topicQueue: map[string]string{},
		queues:     map[string]*fifoQueue{},
		dlq:        map[string]string{},
		maxReceive: maxReceive,
	}
}

func (b *fifoBroker) addQueue(url string) {
	b.queues[url] = &fifoQueue{groups: map[string][]*fifoMessage{}, visible: map[string]*fifoMessage{}}
}

func (b *fifoBroker) subscribe(topicARN, queueURL, dlqURL string) {
	b.topicQueue[topicARN] = queueURL
	b.dlq[queueURL] = dlqURL
	b.addQueue(queueURL)
	b.addQueue(dlqURL)
}

func (b *fifoBroker) Publish(_ context.Context, params *sns.PublishInput, _ ...func(*sns.Options)) (*sns.PublishOutput, error) {
	if params.TopicArn == nil || params.Message == nil || params.MessageGroupId == nil || params.MessageDeduplicationId == nil {
		return nil, errors.New("fifo publish requires topic, message, group id, and deduplication id")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.publishes = append(b.publishes, *params)
	queueURL, ok := b.topicQueue[*params.TopicArn]
	if !ok {
		return nil, errors.New("topic is not subscribed")
	}
	q := b.queues[queueURL]
	group := *params.MessageGroupId
	for _, existing := range q.groups[group] {
		if existing.id == *params.MessageDeduplicationId {
			return &sns.PublishOutput{MessageId: aws.String(existing.id)}, nil
		}
	}
	if _, exists := q.groups[group]; !exists {
		q.order = append(q.order, group)
	}
	q.groups[group] = append(q.groups[group], &fifoMessage{
		id:    *params.MessageDeduplicationId,
		group: group,
		body:  *params.Message,
	})
	return &sns.PublishOutput{MessageId: params.MessageDeduplicationId}, nil
}

func (b *fifoBroker) ReceiveMessage(_ context.Context, params *sqs.ReceiveMessageInput, _ ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error) {
	if params.QueueUrl == nil {
		return nil, errors.New("queue url is required")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	q, ok := b.queues[*params.QueueUrl]
	if !ok {
		return nil, errors.New("unknown queue")
	}
	max := int(params.MaxNumberOfMessages)
	if max <= 0 {
		max = 1
	}
	var out []sqstypes.Message
	if len(q.order) == 0 {
		return &sqs.ReceiveMessageOutput{Messages: out}, nil
	}
	for len(out) < max && b.hasVisible(q) {
		group := q.order[q.next%len(q.order)]
		q.next++
		msg := b.takeVisible(q, group)
		if msg == nil {
			continue
		}
		msg.receives++
		if msg.receives > b.maxReceive {
			b.moveDLQ(*params.QueueUrl, msg)
			continue
		}
		msg.receipt = msg.id + ":" + strconv.Itoa(msg.receives)
		q.visible[msg.receipt] = msg
		out = append(out, sqstypes.Message{
			Body:          aws.String(msg.body),
			MessageId:     aws.String(msg.id),
			ReceiptHandle: aws.String(msg.receipt),
			Attributes: map[string]string{
				string(sqstypes.MessageSystemAttributeNameApproximateReceiveCount): strconv.Itoa(msg.receives),
				string(sqstypes.MessageSystemAttributeNameMessageGroupId):          msg.group,
			},
		})
	}
	return &sqs.ReceiveMessageOutput{Messages: out}, nil
}

func (b *fifoBroker) hasVisible(q *fifoQueue) bool {
	for _, group := range q.order {
		if len(q.groups[group]) > 0 {
			return true
		}
	}
	return false
}

func (b *fifoBroker) takeVisible(q *fifoQueue, group string) *fifoMessage {
	pending := q.groups[group]
	if len(pending) == 0 {
		return nil
	}
	msg := pending[0]
	q.groups[group] = pending[1:]
	return msg
}

func (b *fifoBroker) moveDLQ(source string, msg *fifoMessage) {
	dlqURL := b.dlq[source]
	if dlqURL == "" {
		return
	}
	q := b.queues[dlqURL]
	if _, exists := q.groups[msg.group]; !exists {
		q.order = append(q.order, msg.group)
	}
	msg.receives = 0
	q.groups[msg.group] = append(q.groups[msg.group], msg)
}

func (b *fifoBroker) DeleteMessage(_ context.Context, params *sqs.DeleteMessageInput, _ ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	q := b.queues[*params.QueueUrl]
	delete(q.visible, *params.ReceiptHandle)
	return &sqs.DeleteMessageOutput{}, nil
}

func (b *fifoBroker) ChangeMessageVisibility(_ context.Context, params *sqs.ChangeMessageVisibilityInput, _ ...func(*sqs.Options)) (*sqs.ChangeMessageVisibilityOutput, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	q := b.queues[*params.QueueUrl]
	msg := q.visible[*params.ReceiptHandle]
	if msg == nil {
		return &sqs.ChangeMessageVisibilityOutput{}, nil
	}
	delete(q.visible, *params.ReceiptHandle)
	if msg.receives >= b.maxReceive {
		b.moveDLQ(*params.QueueUrl, msg)
		return &sqs.ChangeMessageVisibilityOutput{}, nil
	}
	q.groups[msg.group] = append([]*fifoMessage{msg}, q.groups[msg.group]...)
	return &sqs.ChangeMessageVisibilityOutput{}, nil
}

func (b *fifoBroker) dlqBodies(source string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	q := b.queues[b.dlq[source]]
	var bodies []string
	for _, group := range q.order {
		for _, msg := range q.groups[group] {
			bodies = append(bodies, msg.body)
		}
	}
	return bodies
}

func testAWS(maxReceive int) (*fifoBroker, Config) {
	broker := newFIFOBroker(maxReceive)
	const (
		auditTopic = "arn:aws:sns:us-east-1:aws:ag-test-audit.fifo"
		alertTopic = "arn:aws:sns:us-east-1:aws:ag-test-alert.fifo"
		auditQueue = "https://sqs.us-east-1.amazonaws.com/aws/ag-test-audit.fifo"
		alertQueue = "https://sqs.us-east-1.amazonaws.com/aws/ag-test-alert.fifo"
		auditDLQ   = "https://sqs.us-east-1.amazonaws.com/aws/ag-test-audit-dlq.fifo"
		alertDLQ   = "https://sqs.us-east-1.amazonaws.com/aws/ag-test-alert-dlq.fifo"
	)
	broker.subscribe(auditTopic, auditQueue, auditDLQ)
	broker.subscribe(alertTopic, alertQueue, alertDLQ)
	return broker, Config{
		Backend: BackendSNS,
		AWS: AWSConfig{
			AuditTopicARN: auditTopic,
			AlertTopicARN: alertTopic,
			AuditQueueURL: auditQueue,
			AlertQueueURL: alertQueue,
			MaxReceive:    maxReceive,
			SNS:           broker,
			SQS:           broker,
		},
	}
}

func TestSNSSetsFIFOKeysAndFanout(t *testing.T) {
	broker, cfg := testAWS(3)
	ctx := context.Background()
	bus, err := Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bus.Close() })

	audit := Event{ID: "a1", Kind: KindAudit, TenantID: "tenant-a", Group: "sess-1", Payload: []byte("audit")}
	alert := Event{ID: "b1", Kind: KindAlert, TenantID: "tenant-a", Group: "sess-1", Payload: []byte("alert")}
	if err := bus.Publish(ctx, audit); err != nil {
		t.Fatal(err)
	}
	if err := bus.Publish(ctx, alert); err != nil {
		t.Fatal(err)
	}
	if err := bus.Publish(ctx, audit); err != nil {
		t.Fatal(err)
	}

	if len(broker.publishes) != 3 {
		t.Fatalf("publishes = %d, want 3 calls; the broker drops the duplicate id", len(broker.publishes))
	}
	if aws.ToString(broker.publishes[0].TopicArn) != cfg.AWS.AuditTopicARN {
		t.Fatalf("audit topic = %s", aws.ToString(broker.publishes[0].TopicArn))
	}
	if aws.ToString(broker.publishes[1].TopicArn) != cfg.AWS.AlertTopicARN {
		t.Fatalf("alert topic = %s", aws.ToString(broker.publishes[1].TopicArn))
	}
	if aws.ToString(broker.publishes[0].MessageGroupId) != "agent-governance.audit.sess-1" {
		t.Fatalf("group = %s", aws.ToString(broker.publishes[0].MessageGroupId))
	}
	if aws.ToString(broker.publishes[0].MessageDeduplicationId) != "a1" {
		t.Fatalf("dedup = %s", aws.ToString(broker.publishes[0].MessageDeduplicationId))
	}
	if _, ok := broker.publishes[0].MessageAttributes["kind"]; !ok {
		t.Fatal("publish is missing the kind attribute")
	}

	got := map[Kind]Event{}
	readCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_ = bus.Consume(readCtx, func(_ context.Context, event Event) error {
		got[event.Kind] = event
		if len(got) == 2 {
			cancel()
		}
		return nil
	})
	if got[KindAudit].ID != "a1" || got[KindAlert].ID != "b1" {
		t.Fatalf("consumed = %+v", got)
	}
}

func TestSQSRedrivesAfterMaxReceive(t *testing.T) {
	broker, cfg := testAWS(3)
	ctx := context.Background()
	bus, err := Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bus.Close() })
	if err := bus.Publish(ctx, Event{ID: "a-bad", Kind: KindAudit, Group: "sess-9", Payload: []byte("nope")}); err != nil {
		t.Fatal(err)
	}
	reads := 0
	readCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_ = bus.Consume(readCtx, func(context.Context, Event) error {
		reads++
		if reads >= 3 {
			cancel()
		}
		return errors.New("handler failed")
	})
	if reads != 3 {
		t.Fatalf("deliveries = %d, want 3", reads)
	}
	bodies := broker.dlqBodies(cfg.AWS.AuditQueueURL)
	if len(bodies) != 1 {
		t.Fatalf("dlq messages = %d, want 1", len(bodies))
	}
}
