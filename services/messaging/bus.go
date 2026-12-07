package messaging

import (
	"context"
	"errors"
	"fmt"
)

const (
	// BackendNATS selects the in-cluster JetStream bus.
	BackendNATS = "nats"
	// BackendSNS selects the AWS SNS/SQS bus.
	BackendSNS = "sns"

	defaultPrefix  = "agent-governance"
	defaultStream  = "AGENT_EVENTS"
	defaultDLQ     = "AGENT_EVENTS_DLQ"
	defaultDurable = "control-plane"
	defaultDeliver = 5
)

// Bus publishes agent events and consumes them until the context ends.
type Bus interface {
	Publish(ctx context.Context, event Event) error
	Consume(ctx context.Context, handler func(context.Context, Event) error) error
	Close() error
}

// Config selects a backend. Empty NATS fields use the chart defaults.
type Config struct {
	Backend string
	NATS    NATSConfig
	AWS     AWSConfig
}

// NATSConfig is the JetStream bus. URL is required.
type NATSConfig struct {
	URL        string
	Prefix     string
	Stream     string
	DLQStream  string
	Durable    string
	MaxDeliver int
}

// Open connects the selected backend.
func Open(ctx context.Context, cfg Config) (Bus, error) {
	switch cfg.Backend {
	case BackendNATS:
		return OpenNATS(ctx, cfg.NATS)
	case BackendSNS:
		return OpenSNS(ctx, cfg.AWS)
	default:
		return nil, fmt.Errorf("unknown messaging backend %q", cfg.Backend)
	}
}

func (c NATSConfig) withDefaults() (NATSConfig, error) {
	if c.URL == "" {
		return NATSConfig{}, errors.New("nats url is required")
	}
	if c.Prefix == "" {
		c.Prefix = defaultPrefix
	}
	if c.Stream == "" {
		c.Stream = defaultStream
	}
	if c.DLQStream == "" {
		c.DLQStream = defaultDLQ
	}
	if c.Durable == "" {
		c.Durable = defaultDurable
	}
	if c.MaxDeliver <= 0 {
		c.MaxDeliver = defaultDeliver
	}
	return c, nil
}
