package messaging

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// NATSBus is the JetStream publisher and consumer.
type NATSBus struct {
	nc         *nats.Conn
	js         jetstream.JetStream
	cfg        NATSConfig
	consumer   jetstream.Consumer
	dlqConsume jetstream.Consumer
}

// OpenNATS connects to JetStream and ensures the agent-event stream,
// its durable consumer, and the dead-letter stream.
func OpenNATS(ctx context.Context, cfg NATSConfig) (*NATSBus, error) {
	cfg, err := cfg.withDefaults()
	if err != nil {
		return nil, err
	}
	nc, err := nats.Connect(cfg.URL, nats.Name("agent-governance"), nats.Timeout(2*time.Second))
	if err != nil {
		return nil, err
	}
	js, err := jetstream.New(nc)
	if err != nil {
		nc.Close()
		return nil, err
	}
	bus := &NATSBus{nc: nc, js: js, cfg: cfg}
	if err := bus.ensure(ctx); err != nil {
		nc.Close()
		return nil, err
	}
	return bus, nil
}

func (b *NATSBus) ensure(ctx context.Context) error {
	prefix := b.cfg.Prefix
	_, err := b.js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name: b.cfg.Stream,
		Subjects: []string{
			prefix + ".kill.>",
			prefix + ".approval.>",
			prefix + ".audit.>",
			prefix + ".alert.>",
		},
		Storage:    jetstream.FileStorage,
		Retention:  jetstream.LimitsPolicy,
		MaxAge:     7 * 24 * time.Hour,
		Duplicates: 2 * time.Minute,
	})
	if err != nil {
		return err
	}
	b.consumer, err = b.js.CreateOrUpdateConsumer(ctx, b.cfg.Stream, jetstream.ConsumerConfig{
		Durable:    b.cfg.Durable,
		AckPolicy:  jetstream.AckExplicitPolicy,
		MaxDeliver: b.cfg.MaxDeliver,
		AckWait:    30 * time.Second,
	})
	if err != nil {
		return err
	}
	_, err = b.js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:       b.cfg.DLQStream,
		Subjects:   []string{prefix + ".dlq.>"},
		Storage:    jetstream.FileStorage,
		Retention:  jetstream.LimitsPolicy,
		MaxAge:     14 * 24 * time.Hour,
		Duplicates: 2 * time.Minute,
	})
	if err != nil {
		return err
	}
	b.dlqConsume, err = b.js.CreateOrUpdateConsumer(ctx, b.cfg.DLQStream, jetstream.ConsumerConfig{
		Durable:    b.cfg.Durable + "-dlq",
		AckPolicy:  jetstream.AckExplicitPolicy,
		MaxDeliver: b.cfg.MaxDeliver,
		AckWait:    30 * time.Second,
	})
	return err
}

// Publish stores the event on its subject. The subject is the FIFO ordering key.
func (b *NATSBus) Publish(ctx context.Context, event Event) error {
	subject, body, err := marshalEvent(b.cfg.Prefix, event)
	if err != nil {
		return err
	}
	_, err = b.js.Publish(ctx, subject, body, jetstream.WithMsgID(event.ID))
	return err
}

// Consume reads the durable consumer until ctx is canceled.
// A handler error is a nak. On the last delivery the event is copied to the
// dead-letter subject and the original is acked.
func (b *NATSBus) Consume(ctx context.Context, handler func(context.Context, Event) error) error {
	return b.consume(ctx, b.consumer, handler, true)
}

// ConsumeDLQ reads events that exhausted MaxDeliver.
func (b *NATSBus) ConsumeDLQ(ctx context.Context, handler func(context.Context, Event) error) error {
	return b.consume(ctx, b.dlqConsume, handler, false)
}

func (b *NATSBus) consume(ctx context.Context, cons jetstream.Consumer, handler func(context.Context, Event) error, canDLQ bool) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch, err := cons.Fetch(32, jetstream.FetchContext(ctx))
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return ctx.Err()
			}
			if errors.Is(err, jetstream.ErrNoMessages) {
				continue
			}
			return err
		}
		for msg := range batch.Messages() {
			if err := b.handle(ctx, msg, handler, canDLQ); err != nil {
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
		if err := batch.Error(); err != nil && !errors.Is(err, jetstream.ErrNoMessages) && ctx.Err() == nil {
			return err
		}
	}
}

func (b *NATSBus) handle(ctx context.Context, msg jetstream.Msg, handler func(context.Context, Event) error, canDLQ bool) error {
	event, err := unmarshalEvent(msg.Data())
	if err != nil {
		return msg.Term()
	}
	if herr := handler(ctx, event); herr != nil {
		if canDLQ {
			return b.nakOrDLQ(ctx, msg, event)
		}
		return msg.Nak()
	}
	return ack(msg)
}

func (b *NATSBus) nakOrDLQ(ctx context.Context, msg jetstream.Msg, event Event) error {
	meta, err := msg.Metadata()
	if err != nil {
		return err
	}
	if int(meta.NumDelivered) >= b.cfg.MaxDeliver {
		if err := b.publishDLQ(ctx, event); err != nil {
			_ = msg.Nak()
			return err
		}
		return ack(msg)
	}
	return msg.Nak()
}

func (b *NATSBus) publishDLQ(ctx context.Context, event Event) error {
	group := event.Group
	if group == "" {
		group = event.TenantID
	}
	if group == "" {
		group = "_"
	}
	subject := fmt.Sprintf("%s.dlq.%s.%s", b.cfg.Prefix, event.Kind, group)
	_, body, err := marshalEvent(b.cfg.Prefix, event)
	if err != nil {
		return err
	}
	// marshalEvent builds the live subject. The dead-letter copy keeps that
	// body and is published on the dlq subject, which is a different stream.
	publishCtx := ctx
	if publishCtx.Err() != nil {
		var cancel context.CancelFunc
		publishCtx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
	}
	_, err = b.js.Publish(publishCtx, subject, body, jetstream.WithMsgID(event.ID+":dlq"))
	return err
}

func ack(msg jetstream.Msg) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return msg.DoubleAck(ctx)
}

// Close closes the NATS connection.
func (b *NATSBus) Close() error {
	if b.nc != nil {
		b.nc.Close()
	}
	return nil
}
